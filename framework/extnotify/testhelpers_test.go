package extnotify

import (
	"bufio"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"errors"
	"fmt"
	"math/big"
	"net"
	"net/http"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pin-gou/celer-route/framework/configstore"
	"github.com/pin-gou/celer-route/framework/configstore/tables"
)

type fakeStore struct {
	mu          sync.Mutex
	rows        []*tables.TableExternalNotificationDelivery
	teamMembers map[string][]tables.TableTeamMember
	users       map[string]*tables.TableUser
	teams       map[string]*tables.TableTeam
	invitations map[string]*tables.TableInvitation
	auditRows   []*tables.TableAuditLog
	createCalls int
	updateCalls int
}

func newFakeStore() *fakeStore {
	return &fakeStore{
		teamMembers: map[string][]tables.TableTeamMember{},
		users:       map[string]*tables.TableUser{},
		teams:       map[string]*tables.TableTeam{},
		invitations: map[string]*tables.TableInvitation{},
	}
}

func (s *fakeStore) CreateExternalNotificationDelivery(_ context.Context, d *tables.TableExternalNotificationDelivery) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.createCalls++
	if d.ID == "" {
		d.ID = fmt.Sprintf("row-%d", s.createCalls)
	}
	if d.Status == "" {
		d.Status = tables.ExternalNotificationStatusQueued
	}
	now := time.Now().UTC()
	if d.CreatedAt.IsZero() {
		d.CreatedAt = now
	}
	d.UpdatedAt = now
	cp := *d
	s.rows = append(s.rows, &cp)
	return nil
}

func (s *fakeStore) UpdateExternalNotificationDelivery(_ context.Context, d *tables.TableExternalNotificationDelivery) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.updateCalls++
	for i := range s.rows {
		if s.rows[i].ID == d.ID {
			cp := *d
			cp.UpdatedAt = time.Now().UTC()
			s.rows[i] = &cp
			return nil
		}
	}
	return errors.New("not found")
}

func (s *fakeStore) ListDueExternalNotificationDeliveries(_ context.Context, now time.Time, limit int) ([]tables.TableExternalNotificationDelivery, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]tables.TableExternalNotificationDelivery, 0)
	for _, r := range s.rows {
		if r.Status != tables.ExternalNotificationStatusQueued {
			continue
		}
		if r.NextRetryAt != nil && r.NextRetryAt.After(now) {
			continue
		}
		out = append(out, *r)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].ID < out[j].ID
		}
		return out[i].CreatedAt.Before(out[j].CreatedAt)
	})
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (s *fakeStore) ListExternalNotificationDeliveries(_ context.Context, params configstore.ExternalNotificationDeliveriesQueryParams) ([]tables.TableExternalNotificationDelivery, int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	filtered := make([]tables.TableExternalNotificationDelivery, 0)
	for _, r := range s.rows {
		if params.Channel != "" && r.Channel != params.Channel {
			continue
		}
		if params.Status != "" && r.Status != params.Status {
			continue
		}
		if params.EventType != "" && r.EventType != params.EventType {
			continue
		}
		if params.EventID != "" && (r.EventID == nil || *r.EventID != params.EventID) {
			continue
		}
		filtered = append(filtered, *r)
	}
	sort.Slice(filtered, func(i, j int) bool {
		return filtered[i].CreatedAt.After(filtered[j].CreatedAt)
	})
	total := int64(len(filtered))
	offset := params.Offset
	if offset < 0 {
		offset = 0
	}
	if offset > len(filtered) {
		offset = len(filtered)
	}
	filtered = filtered[offset:]
	if params.Limit > 0 && len(filtered) > params.Limit {
		filtered = filtered[:params.Limit]
	}
	return filtered, total, nil
}

func (s *fakeStore) ListExternalNotificationDeliveriesByEventIDs(_ context.Context, eventIDs []string) (map[string][]tables.TableExternalNotificationDelivery, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := map[string][]tables.TableExternalNotificationDelivery{}
	allowed := map[string]bool{}
	for _, id := range eventIDs {
		allowed[id] = true
	}
	for _, r := range s.rows {
		if r.EventID != nil && allowed[*r.EventID] {
			out[*r.EventID] = append(out[*r.EventID], *r)
		}
	}
	return out, nil
}

func (s *fakeStore) ListTeamMembers(_ context.Context, teamID string) ([]tables.TableTeamMember, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]tables.TableTeamMember{}, s.teamMembers[teamID]...), nil
}

func (s *fakeStore) GetUserByID(_ context.Context, id string) (*tables.TableUser, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.users[id], nil
}

func (s *fakeStore) GetTeam(_ context.Context, id string) (*tables.TableTeam, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.teams[id], nil
}

func (s *fakeStore) GetInvitationByID(_ context.Context, id string) (*tables.TableInvitation, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	inv, ok := s.invitations[id]
	if !ok {
		return nil, nil
	}
	cp := *inv
	return &cp, nil
}

func (s *fakeStore) SupersedeQueuedExternalNotificationDeliveries(_ context.Context, eventType, eventID string, now time.Time) (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var n int64
	for i := range s.rows {
		r := s.rows[i]
		if r.Status != tables.ExternalNotificationStatusQueued || r.EventType != eventType {
			continue
		}
		if r.EventID == nil || *r.EventID != eventID {
			continue
		}
		r.Status = tables.ExternalNotificationStatusDisabled
		r.LastError = "superseded by newer delivery"
		r.NextRetryAt = nil
		if now.IsZero() {
			r.UpdatedAt = time.Now().UTC()
		} else {
			r.UpdatedAt = now.UTC()
		}
		n++
	}
	return n, nil
}

func (s *fakeStore) CreateAuditLog(_ context.Context, entry *tables.TableAuditLog) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if entry == nil {
		return errors.New("audit entry is nil")
	}
	cp := *entry
	if cp.ID == "" {
		cp.ID = fmt.Sprintf("audit-%d", len(s.auditRows)+1)
	}
	s.auditRows = append(s.auditRows, &cp)
	return nil
}

func (s *fakeStore) snapshotAuditRows() []tables.TableAuditLog {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]tables.TableAuditLog, 0, len(s.auditRows))
	for _, r := range s.auditRows {
		out = append(out, *r)
	}
	return out
}

func (s *fakeStore) snapshotRows() []tables.TableExternalNotificationDelivery {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]tables.TableExternalNotificationDelivery, 0, len(s.rows))
	for _, r := range s.rows {
		out = append(out, *r)
	}
	return out
}

type fakeEnqueuer struct {
	mu    sync.Mutex
	calls int
	err   error
}

func (e *fakeEnqueuer) EnqueuePartitioned(_ context.Context, _, _, _, _, _ string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.calls++
	return e.err
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// --- mock SMTP server -------------------------------------------------------

type smtpTestCert struct {
	pool     *x509.CertPool
	cert     tls.Certificate
	serverCA *x509.Certificate
	caKey    *ecdsa.PrivateKey
}

func newSMTPTestCert(t *testing.T, hosts ...string) smtpTestCert {
	t.Helper()
	caKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	caTemplate := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "celer-route test CA"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(time.Hour),
		IsCA:                  true,
		BasicConstraintsValid: true,
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageDigitalSignature,
	}
	caDER, err := x509.CreateCertificate(rand.Reader, caTemplate, caTemplate, &caKey.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	caCert, err := x509.ParseCertificate(caDER)
	if err != nil {
		t.Fatal(err)
	}
	serverKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	serverTemplate := &x509.Certificate{
		SerialNumber: big.NewInt(2),
		Subject:      pkix.Name{CommonName: hosts[0]},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		DNSNames:     hosts,
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	serverDER, err := x509.CreateCertificate(rand.Reader, serverTemplate, caCert, &serverKey.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	pool.AddCert(caCert)
	return smtpTestCert{
		pool: pool,
		cert: tls.Certificate{Certificate: [][]byte{serverDER, caDER}, PrivateKey: serverKey},
	}
}

type mockSMTPConfig struct {
	implicit   bool
	authFail   bool
	echoPass   string
	rejectRcpt bool
}

type mockSMTPServer struct {
	listener net.Listener
	cert     tls.Certificate
	cfg      mockSMTPConfig

	mu       sync.Mutex
	messages []string
	auths    []string
}

func startMockSMTP(t *testing.T, cert tls.Certificate, cfg mockSMTPConfig) *mockSMTPServer {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := &mockSMTPServer{listener: ln, cert: cert, cfg: cfg}
	go srv.serve()
	t.Cleanup(func() { _ = ln.Close() })
	return srv
}

func (s *mockSMTPServer) serve() {
	for {
		conn, err := s.listener.Accept()
		if err != nil {
			return
		}
		go s.handle(conn)
	}
}

func (s *mockSMTPServer) handle(conn net.Conn) {
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
	tlsActive := false
	if s.cfg.implicit {
		tlsConn := tls.Server(conn, &tls.Config{Certificates: []tls.Certificate{s.cert}, MinVersion: tls.VersionTLS12})
		if err := tlsConn.Handshake(); err != nil {
			return
		}
		conn = tlsConn
		tlsActive = true
	}
	writeLine := func(line string) {
		_, _ = conn.Write([]byte(line + "\r\n"))
	}
	writeLine("220 mock.smtp ESMTP ready")
	reader := bufio.NewReader(conn)
	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			return
		}
		line = strings.TrimRight(line, "\r\n")
		upper := strings.ToUpper(line)
		switch {
		case strings.HasPrefix(upper, "EHLO"):
			if !tlsActive && !s.cfg.implicit {
				writeLine("250-mock.smtp")
				writeLine("250-STARTTLS")
				writeLine("250 AUTH PLAIN")
			} else {
				writeLine("250-mock.smtp")
				writeLine("250 AUTH PLAIN")
			}
		case upper == "STARTTLS":
			writeLine("220 ready to start TLS")
			tlsConn := tls.Server(conn, &tls.Config{Certificates: []tls.Certificate{s.cert}, MinVersion: tls.VersionTLS12})
			if err := tlsConn.Handshake(); err != nil {
				return
			}
			conn = tlsConn
			reader = bufio.NewReader(conn)
			tlsActive = true
		case strings.HasPrefix(upper, "AUTH PLAIN"):
			parts := strings.Fields(line)
			if len(parts) >= 3 {
				if raw, err := base64.StdEncoding.DecodeString(parts[2]); err == nil {
					s.mu.Lock()
					s.auths = append(s.auths, string(raw))
					s.mu.Unlock()
				}
			}
			if s.cfg.authFail {
				msg := "535 5.7.8 authentication credentials invalid"
				if s.cfg.echoPass != "" {
					msg = "535 5.7.8 authentication failed password=" + s.cfg.echoPass
				}
				writeLine(msg)
			} else {
				writeLine("235 2.7.0 authentication successful")
			}
		case strings.HasPrefix(upper, "MAIL FROM"):
			writeLine("250 ok")
		case strings.HasPrefix(upper, "RCPT TO"):
			if s.cfg.rejectRcpt {
				writeLine("550 5.1.1 mailbox unavailable")
			} else {
				writeLine("250 ok")
			}
		case upper == "DATA":
			writeLine("354 end data with <CR><LF>.<CR><LF>")
			var msg strings.Builder
			for {
				dataLine, err := reader.ReadString('\n')
				if err != nil {
					return
				}
				if dataLine == ".\r\n" || dataLine == ".\n" {
					break
				}
				msg.WriteString(dataLine)
			}
			s.mu.Lock()
			s.messages = append(s.messages, msg.String())
			s.mu.Unlock()
			writeLine("250 queued")
		case upper == "QUIT":
			writeLine("221 bye")
			return
		default:
			writeLine("250 ok")
		}
	}
}

func (s *mockSMTPServer) captured() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string{}, s.messages...)
}

func (s *mockSMTPServer) capturedAuths() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string{}, s.auths...)
}

func smtpTestDialer(srv *mockSMTPServer) func(ctx context.Context, network, addr string) (net.Conn, error) {
	return func(ctx context.Context, network, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, srv.listener.Addr().String())
	}
}

func smtpTestTLS(pool *x509.CertPool) func(host string) *tls.Config {
	return func(host string) *tls.Config {
		return &tls.Config{ServerName: host, RootCAs: pool, MinVersion: tls.VersionTLS12}
	}
}
