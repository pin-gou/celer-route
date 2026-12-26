package extnotify

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/base64"
	"errors"
	"fmt"
	"mime"
	"net"
	"net/smtp"
	"net/textproto"
	"sort"
	"strconv"
	"strings"
	"time"
)

// SendError is a classified, already-sanitized delivery failure. Retryable
// failures are rescheduled until the configured attempt budget is exhausted;
// permanent failures move straight to status=failed.
type SendError struct {
	Message   string
	Retryable bool
}

func (e *SendError) Error() string { return e.Message }

func permanentSMTPError(format string, args ...any) *SendError {
	return &SendError{Message: fmt.Sprintf(format, args...), Retryable: false}
}

func retryableSMTPError(format string, args ...any) *SendError {
	return &SendError{Message: fmt.Sprintf(format, args...), Retryable: true}
}

// tlsPlainAuth implements AUTH PLAIN without net/smtp's built-in check that
// relies on Client.tls being set by StartTLS. We only invoke it after an
// explicit TLS handshake (STARTTLS or implicit TLS), so credentials are never
// sent in cleartext.
type tlsPlainAuth struct {
	username string
	password string
	host     string
}

func (a *tlsPlainAuth) Start(server *smtp.ServerInfo) (string, []byte, error) {
	if server.Name != a.host {
		return "", nil, errors.New("wrong host name")
	}
	return "PLAIN", []byte("\x00" + a.username + "\x00" + a.password), nil
}

func (a *tlsPlainAuth) Next(_ []byte, more bool) ([]byte, error) {
	if more {
		return nil, errors.New("unexpected server challenge")
	}
	return nil, nil
}

// DefaultSMTPDialContext is the strict production dialer: every resolved IP
// must be public, blocking loopback/private/CGNAT/link-local/metadata targets
// and DNS rebinding. Per-attempt bounds come from the caller's context.
func DefaultSMTPDialContext() func(ctx context.Context, network, addr string) (net.Conn, error) {
	return networkSSRFDialContext()
}

// defaultSMTPDialContext is swapped in tests to reach an in-process mock SMTP
// server on loopback without weakening production defaults.
var defaultSMTPDialContext = DefaultSMTPDialContext

// SendSMTP delivers one plain-text email through the configured SMTP server.
// TLS certificate verification is mandatory; there is no insecure-skip knob.
func SendSMTP(
	ctx context.Context,
	cfg *SMTPConfig,
	dial func(ctx context.Context, network, addr string) (net.Conn, error),
	tlsForHost func(host string) *tls.Config,
	recipient, subject, body string,
	now time.Time,
) error {
	if cfg == nil {
		return &SendError{Message: "smtp channel is not configured", Retryable: false}
	}
	if err := cfg.ValidateFields(); err != nil {
		return &SendError{Message: "smtp channel configuration is invalid: " + err.Error(), Retryable: false}
	}
	toAddr, err := normalizeEmailAddress(recipient)
	if err != nil {
		return permanentSMTPError("invalid recipient email address")
	}
	msg, err := buildSMTPMessage(cfg, toAddr, subject, body, now)
	if err != nil {
		return permanentSMTPError("failed to render smtp message")
	}
	if dial == nil {
		dial = defaultSMTPDialContext()
	}
	if tlsForHost == nil {
		tlsForHost = func(host string) *tls.Config {
			return &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12}
		}
	}
	password := ""
	if cfg.Password != nil {
		password = cfg.Password.GetValue()
	}
	sanitize := func(err error) string {
		msg := "smtp delivery failed"
		if err != nil {
			msg = err.Error()
		}
		if password != "" {
			msg = strings.ReplaceAll(msg, password, "[redacted]")
		}
		msg = strings.ReplaceAll(msg, "\r", " ")
		msg = strings.ReplaceAll(msg, "\n", " ")
		if len(msg) > 300 {
			msg = msg[:300]
		}
		return msg
	}

	addr := net.JoinHostPort(cfg.Host, strconv.Itoa(cfg.Port))
	conn, err := dial(ctx, "tcp", addr)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
			return retryableSMTPError("smtp connection timed out")
		}
		if isSSRFBlockedErr(err) {
			return permanentSMTPError("smtp connection blocked by SSRF policy (non-public address)")
		}
		return retryableSMTPError("smtp connection failed: %s", sanitize(err))
	}
	defer conn.Close()
	if deadline, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(deadline)
	}
	// Cancel-aware close so a stuck SMTP command does not outlive the attempt
	// timeout.
	stopClose := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stopClose()

	mode := strings.ToLower(strings.TrimSpace(cfg.TLSMode))
	if mode == "" {
		mode = SMTPTLSModeStartTLS
	}
	tlsConf := tlsForHost(cfg.Host)
	if tlsConf == nil {
		tlsConf = &tls.Config{ServerName: cfg.Host, MinVersion: tls.VersionTLS12}
	}
	if tlsConf.ServerName == "" {
		tlsConf.ServerName = cfg.Host
	}
	if tlsConf.MinVersion == 0 {
		tlsConf.MinVersion = tls.VersionTLS12
	}
	if tlsConf.InsecureSkipVerify {
		_ = conn.Close()
		return permanentSMTPError("smtp TLS certificate verification must not be disabled")
	}

	if mode == SMTPTLSModeImplicit {
		tlsConn := tls.Client(conn, tlsConf)
		if err := tlsConn.HandshakeContext(ctx); err != nil {
			return permanentSMTPError("smtp TLS handshake/verification failed: %s", sanitize(err))
		}
		conn = tlsConn
	}

	client, err := smtp.NewClient(conn, cfg.Host)
	if err != nil {
		return classifySMTPStageError("smtp handshake failed", err, sanitize)
	}
	defer func() { _ = client.Close() }()

	if mode == SMTPTLSModeStartTLS {
		ok, _ := client.Extension("STARTTLS")
		if !ok {
			return permanentSMTPError("smtp server does not support STARTTLS (refusing plaintext delivery)")
		}
		if err := client.StartTLS(tlsConf); err != nil {
			return permanentSMTPError("smtp STARTTLS handshake/verification failed: %s", sanitize(err))
		}
	}

	if strings.TrimSpace(cfg.Username) != "" {
		if err := client.Auth(&tlsPlainAuth{username: cfg.Username, password: password, host: cfg.Host}); err != nil {
			return classifySMTPStageError("smtp authentication failed", err, sanitize)
		}
	}

	fromAddr, _ := normalizeEmailAddress(cfg.From)
	if err := client.Mail(fromAddr); err != nil {
		return classifySMTPStageError("smtp MAIL FROM failed", err, sanitize)
	}
	if err := client.Rcpt(toAddr); err != nil {
		return classifySMTPStageError("smtp RCPT TO failed", err, sanitize)
	}
	wc, err := client.Data()
	if err != nil {
		return classifySMTPStageError("smtp DATA failed", err, sanitize)
	}
	if _, err := wc.Write(msg); err != nil {
		_ = wc.Close()
		return classifySMTPStageError("smtp message write failed", err, sanitize)
	}
	if err := wc.Close(); err != nil {
		return classifySMTPStageError("smtp message send failed", err, sanitize)
	}
	_ = client.Quit()
	return nil
}

func classifySMTPStageError(prefix string, err error, sanitize func(error) string) *SendError {
	if err == nil {
		return nil
	}
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		return retryableSMTPError("%s: timed out", prefix)
	}
	var tpErr *textproto.Error
	if errors.As(err, &tpErr) {
		if tpErr.Code >= 400 && tpErr.Code < 500 {
			return retryableSMTPError("%s: server temporary error %d", prefix, tpErr.Code)
		}
		return permanentSMTPError("%s: server error %d", prefix, tpErr.Code)
	}
	if isTimeoutErr(err) {
		return retryableSMTPError("%s: timed out", prefix)
	}
	return retryableSMTPError("%s: %s", prefix, sanitize(err))
}

func isTimeoutErr(err error) bool {
	var netErr net.Error
	return errors.As(err, &netErr) && netErr.Timeout()
}

// buildSMTPMessage renders headers with sanitized single-line values and a
// base64-encoded UTF-8 body. Base64 avoids body-based header/dot injection and
// ensures CRLF normalization cannot be bypassed.
func buildSMTPMessage(cfg *SMTPConfig, recipient, subject, body string, now time.Time) ([]byte, error) {
	fromAddr, err := normalizeEmailAddress(cfg.From)
	if err != nil {
		return nil, err
	}
	toAddr, err := normalizeEmailAddress(recipient)
	if err != nil {
		return nil, err
	}
	safeSubject := SanitizeUserText(subject, 300)
	if safeSubject == "" {
		safeSubject = "celer-route notification"
	}
	encodedSubject := mime.QEncoding.Encode("utf-8", safeSubject)
	if strings.ContainsAny(encodedSubject, "\r\n") {
		return nil, errors.New("subject contains line breaks")
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	headers := make([]string, 0, 9)
	headers = append(headers, "From: "+fromAddr)
	headers = append(headers, "To: "+toAddr)
	if strings.TrimSpace(cfg.ReplyTo) != "" {
		replyTo, err := normalizeEmailAddress(cfg.ReplyTo)
		if err != nil {
			return nil, err
		}
		headers = append(headers, "Reply-To: "+replyTo)
	}
	headers = append(headers, "Subject: "+encodedSubject)
	headers = append(headers, "Date: "+now.UTC().Format(time.RFC1123Z))
	headers = append(headers, "MIME-Version: 1.0")
	headers = append(headers, "Content-Type: text/plain; charset=UTF-8")
	headers = append(headers, "Content-Transfer-Encoding: base64")
	for _, h := range headers {
		if strings.ContainsAny(h, "\r\n") {
			return nil, errors.New("header contains line breaks")
		}
	}

	safeBody := normalizeBody(body)
	encoded := base64.StdEncoding.EncodeToString([]byte(safeBody))
	var buf bytes.Buffer
	buf.WriteString(strings.Join(headers, "\r\n"))
	buf.WriteString("\r\n\r\n")
	for len(encoded) > 76 {
		buf.WriteString(encoded[:76])
		buf.WriteString("\r\n")
		encoded = encoded[76:]
	}
	buf.WriteString(encoded)
	buf.WriteString("\r\n")
	return buf.Bytes(), nil
}

func normalizeBody(body string) string {
	body = strings.ReplaceAll(body, "\r\n", "\n")
	body = strings.ReplaceAll(body, "\r", "\n")
	var b strings.Builder
	for _, r := range body {
		if r == '\n' || r == '\t' || r >= 0x20 && r != 0x7f {
			b.WriteRune(r)
		}
	}
	out := b.String()
	if len(out) > 8000 {
		out = out[:8000]
	}
	return out
}

// sanitizeRecipientList validates/dedupes a set of recipient addresses and
// returns them sorted/lowercased. Invalid addresses are dropped.
func sanitizeRecipientList(raw []string) []string {
	seen := make(map[string]struct{}, len(raw))
	out := make([]string, 0, len(raw))
	for _, item := range raw {
		addr, err := normalizeEmailAddress(item)
		if err != nil {
			continue
		}
		if _, dup := seen[addr]; dup {
			continue
		}
		seen[addr] = struct{}{}
		out = append(out, addr)
	}
	sort.Strings(out)
	return out
}
