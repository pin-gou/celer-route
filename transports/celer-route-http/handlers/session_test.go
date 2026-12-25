package handlers

import (
	"context"
	"crypto/tls"
	"net"
	"strings"
	"sync"
	"testing"

	"github.com/pin-gou/celer-route/core/schemas"
	"github.com/pin-gou/celer-route/framework/configstore"
	"github.com/pin-gou/celer-route/framework/configstore/tables"
	"github.com/pin-gou/celer-route/framework/encrypt"
	"github.com/valyala/fasthttp"
)

// sessionTestStore is a minimal ConfigStore that serves the admin auth config
// and in-memory sessions needed by SessionHandler tests.
type sessionTestStore struct {
	configstore.ConfigStore

	mu       sync.Mutex
	auth     *configstore.AuthConfig
	sessions map[string]*tables.SessionsTable
}

func newSessionTestStore(t *testing.T, username, password string) *sessionTestStore {
	t.Helper()
	hash, err := encrypt.Hash(password)
	if err != nil {
		t.Fatalf("encrypt.Hash: %v", err)
	}
	return &sessionTestStore{
		auth: &configstore.AuthConfig{
			AdminUserName: schemas.NewSecretVar(username),
			AdminPassword: schemas.NewSecretVar(hash),
			IsEnabled:     true,
		},
		sessions: map[string]*tables.SessionsTable{},
	}
}

func (s *sessionTestStore) GetAuthConfig(_ context.Context) (*configstore.AuthConfig, error) {
	return s.auth, nil
}

func (s *sessionTestStore) CreateSession(_ context.Context, session *tables.SessionsTable) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sessions[session.Token] = session
	return nil
}

func (s *sessionTestStore) DeleteSession(_ context.Context, token string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.sessions, token)
	return nil
}

// newHTTPSCookieTestCtx builds a fasthttp request context for cookie tests.
// directTLS=true attaches a *tls.Conn as the underlying connection so
// ctx.IsTLS() reports true without needing a real handshake; xfp sets the
// reverse-proxy X-Forwarded-Proto header when non-empty.
func newHTTPSCookieTestCtx(t *testing.T, method, uri string, body []byte, directTLS bool, xfp string) *fasthttp.RequestCtx {
	t.Helper()
	var req fasthttp.Request
	req.Header.SetMethod(method)
	req.SetRequestURI(uri)
	if body != nil {
		req.SetBody(body)
		req.Header.SetContentType("application/json")
	}

	ctx := &fasthttp.RequestCtx{}
	if directTLS {
		clientConn, serverConn := net.Pipe()
		t.Cleanup(func() {
			_ = clientConn.Close()
			_ = serverConn.Close()
		})
		tlsConn := tls.Client(clientConn, &tls.Config{InsecureSkipVerify: true})
		ctx.Init2(tlsConn, nil, true)
		req.CopyTo(&ctx.Request)
	} else {
		ctx.Init(&req, nil, nil)
	}
	if xfp != "" {
		ctx.Request.Header.Set("X-Forwarded-Proto", xfp)
	}
	return ctx
}

func setCookieHeader(t *testing.T, ctx *fasthttp.RequestCtx, name string) string {
	t.Helper()
	raw := string(ctx.Response.Header.PeekCookie(name))
	if raw == "" {
		t.Fatalf("expected Set-Cookie for %s, got headers=%v", name, ctx.Response.Header.Cookies())
	}
	return strings.ToLower(raw)
}

func TestSessionCookiesSetSecureForProxyHTTPSAndDirectTLS(t *testing.T) {
	cases := []struct {
		name       string
		directTLS  bool
		xfp        string
		wantSecure bool
	}{
		{name: "plain http", wantSecure: false},
		{name: "forwarded https", xfp: "https", wantSecure: true},
		{name: "direct tls", directTLS: true, wantSecure: true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			store := newSessionTestStore(t, "admin", "AdminPass123!")
			h := NewSessionHandler(store, nil)

			loginCtx := newHTTPSCookieTestCtx(t, fasthttp.MethodPost, "/api/session/login", []byte(`{"username":"admin","password":"AdminPass123!"}`), tc.directTLS, tc.xfp)
			h.login(loginCtx)
			if loginCtx.Response.StatusCode() != fasthttp.StatusOK {
				t.Fatalf("login: want 200, got %d body=%s", loginCtx.Response.StatusCode(), loginCtx.Response.Body())
			}
			loginCookie := setCookieHeader(t, loginCtx, "token")
			if got := strings.Contains(loginCookie, "; secure"); got != tc.wantSecure {
				t.Fatalf("login Set-Cookie secure=%v want %v: %s", got, tc.wantSecure, loginCookie)
			}
			if !strings.Contains(loginCookie, "httponly") || !strings.Contains(loginCookie, "path=/") || !strings.Contains(loginCookie, "samesite=lax") {
				t.Fatalf("login cookie attributes changed unexpectedly: %s", loginCookie)
			}

			logoutCtx := newHTTPSCookieTestCtx(t, fasthttp.MethodPost, "/api/session/logout", nil, tc.directTLS, tc.xfp)
			h.logout(logoutCtx)
			if logoutCtx.Response.StatusCode() != fasthttp.StatusOK {
				t.Fatalf("logout: want 200, got %d body=%s", logoutCtx.Response.StatusCode(), logoutCtx.Response.Body())
			}
			logoutCookie := setCookieHeader(t, logoutCtx, "token")
			if got := strings.Contains(logoutCookie, "; secure"); got != tc.wantSecure {
				t.Fatalf("logout Set-Cookie secure=%v want %v: %s", got, tc.wantSecure, logoutCookie)
			}
		})
	}
}

func TestIsHTTPSRequest(t *testing.T) {
	cases := []struct {
		name      string
		directTLS bool
		xfp       string
		want      bool
	}{
		{name: "plain http", want: false},
		{name: "forwarded https", xfp: "https", want: true},
		{name: "forwarded http", xfp: "http", want: false},
		{name: "direct tls", directTLS: true, want: true},
		{name: "direct tls with http forwarded header trusts tls", directTLS: true, xfp: "http", want: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctx := newHTTPSCookieTestCtx(t, fasthttp.MethodGet, "/", nil, tc.directTLS, tc.xfp)
			if got := isHTTPSRequest(ctx); got != tc.want {
				t.Fatalf("isHTTPSRequest() = %v, want %v", got, tc.want)
			}
		})
	}
	if isHTTPSRequest(nil) {
		t.Fatal("isHTTPSRequest(nil) must be false")
	}
}
