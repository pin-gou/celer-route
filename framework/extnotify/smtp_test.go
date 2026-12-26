package extnotify

import (
	"context"
	"crypto/tls"
	"encoding/base64"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/pin-gou/celer-route/core/schemas"
)

func TestSendSMTPStartTLSAndImplicitTLSSuccessWithHeaderInjectionGuard(t *testing.T) {
	cert := newSMTPTestCert(t, "smtp.example.com")
	for _, mode := range []string{SMTPTLSModeStartTLS, SMTPTLSModeImplicit} {
		t.Run(mode, func(t *testing.T) {
			srv := startMockSMTP(t, cert.cert, mockSMTPConfig{implicit: mode == SMTPTLSModeImplicit})
			cfg := &SMTPConfig{
				Enabled: true, Host: "smtp.example.com", Port: 2525,
				Username: "bot", Password: schemas.NewSecretVar("SENTINEL_SMTP_PASSWORD"),
				From: "alerts@example.com", ReplyTo: "ops@example.com", TLSMode: mode,
			}
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			err := SendSMTP(ctx, cfg, smtpTestDialer(srv), smtpTestTLS(cert.pool),
				"admin@example.com", "Alert\r\nBcc: evil@example.com", "Line one\nLine two", time.Now().UTC())
			if err != nil {
				t.Fatalf("SendSMTP failed: %v", err)
			}
			msgs := srv.captured()
			if len(msgs) != 1 {
				t.Fatalf("expected 1 captured message, got %d", len(msgs))
			}
			msg := msgs[0]
			parts := strings.SplitN(msg, "\r\n\r\n", 2)
			if len(parts) != 2 {
				t.Fatalf("message missing header/body separator: %q", msg)
			}
			headers := parts[0]
			for _, line := range strings.Split(headers, "\r\n") {
				if strings.HasPrefix(strings.ToLower(line), "bcc:") {
					t.Fatalf("header injection occurred: %q", headers)
				}
			}
			if !strings.HasPrefix(headers, "From: alerts@example.com\r\nTo: admin@example.com\r\nReply-To: ops@example.com\r\n") {
				t.Fatalf("expected sanitized headers, got: %q", headers)
			}
			if strings.Contains(headers, "SENTINEL_SMTP_PASSWORD") {
				t.Fatalf("password leaked in message headers")
			}
			decoded, err := base64.StdEncoding.DecodeString(strings.ReplaceAll(parts[1], "\r\n", ""))
			if err != nil {
				t.Fatalf("decode body: %v", err)
			}
			if !strings.Contains(string(decoded), "Line one\nLine two") {
				t.Fatalf("unexpected body: %q", decoded)
			}
			auths := srv.capturedAuths()
			if len(auths) != 1 || auths[0] != "\x00bot\x00SENTINEL_SMTP_PASSWORD" {
				t.Fatalf("expected AUTH PLAIN sent over TLS, got %q", auths)
			}
		})
	}
}

func TestSendSMTPTLSVerificationFailureIsPermanent(t *testing.T) {
	cert := newSMTPTestCert(t, "smtp.example.com")
	srv := startMockSMTP(t, cert.cert, mockSMTPConfig{})
	cfg := &SMTPConfig{
		Enabled: true, Host: "smtp.example.com", Port: 2525,
		From: "alerts@example.com", TLSMode: SMTPTLSModeStartTLS,
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	// No root CA pool: system roots do not trust the test cert, so verification fails.
	err := SendSMTP(ctx, cfg, smtpTestDialer(srv), smtpTestTLS(nil),
		"admin@example.com", "test", "body", time.Now().UTC())
	if err == nil {
		t.Fatal("expected TLS verification failure")
	}
	var se *SendError
	if !errors.As(err, &se) {
		t.Fatalf("expected *SendError, got %T: %v", err, err)
	}
	if se.Retryable {
		t.Fatalf("TLS verification failure must be permanent: %+v", se)
	}
	if !strings.Contains(se.Message, "TLS") {
		t.Fatalf("expected TLS error text, got %q", se.Message)
	}
	if len(srv.captured()) != 0 {
		t.Fatal("no message should be delivered when TLS verification fails")
	}
}

func TestSendSMTPAuthFailureErrorSanitized(t *testing.T) {
	cert := newSMTPTestCert(t, "smtp.example.com")
	srv := startMockSMTP(t, cert.cert, mockSMTPConfig{authFail: true, echoPass: "SENTINEL_SMTP_PASSWORD"})
	cfg := &SMTPConfig{
		Enabled: true, Host: "smtp.example.com", Port: 2525,
		Username: "bot", Password: schemas.NewSecretVar("SENTINEL_SMTP_PASSWORD"),
		From: "alerts@example.com", TLSMode: SMTPTLSModeStartTLS,
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	err := SendSMTP(ctx, cfg, smtpTestDialer(srv), smtpTestTLS(cert.pool),
		"admin@example.com", "test", "body", time.Now().UTC())
	if err == nil {
		t.Fatal("expected auth failure")
	}
	var se *SendError
	if !errors.As(err, &se) || se.Retryable {
		t.Fatalf("535 auth failure should be permanent SendError: %v", err)
	}
	if strings.Contains(se.Message, "SENTINEL_SMTP_PASSWORD") || strings.Contains(se.Message, "password=") {
		t.Fatalf("auth error leaked credentials: %q", se.Message)
	}
}

func TestSMTPConfigRejectsLoopbackAndMetadataHosts(t *testing.T) {
	for _, host := range []string{"127.0.0.1", "10.0.0.1", "100.64.1.1", "169.254.169.254", "localhost", "metadata.google.internal"} {
		cfg := &SMTPConfig{Enabled: true, Host: host, Port: 25, From: "a@example.com"}
		if err := cfg.ValidateFields(); err == nil {
			t.Fatalf("host %q must be rejected by strict SSRF policy", host)
		}
	}
}

func TestSMTPInsecureSkipVerifyIsRefusedAtSendTime(t *testing.T) {
	cert := newSMTPTestCert(t, "smtp.example.com")
	srv := startMockSMTP(t, cert.cert, mockSMTPConfig{})
	cfg := &SMTPConfig{Enabled: true, Host: "smtp.example.com", Port: 2525, From: "alerts@example.com"}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	err := SendSMTP(ctx, cfg, smtpTestDialer(srv), func(host string) *tls.Config {
		return &tls.Config{ServerName: host, InsecureSkipVerify: true}
	}, "admin@example.com", "test", "body", time.Now().UTC())
	if err == nil || !strings.Contains(err.Error(), "must not be disabled") {
		t.Fatalf("expected refusal of InsecureSkipVerify, got: %v", err)
	}
}
