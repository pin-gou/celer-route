package handlers

import (
	"context"
	"encoding/json"
	"net"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pin-gou/celer-route/core/schemas"
	"github.com/pin-gou/celer-route/framework/auth"
	"github.com/pin-gou/celer-route/framework/configstore"
	"github.com/pin-gou/celer-route/framework/configstore/tables"
	"github.com/pin-gou/celer-route/framework/encrypt"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/valyala/fasthttp"
)

func newAdminSecurityStore(t *testing.T) configstore.ConfigStore {
	t.Helper()
	store, err := configstore.NewConfigStore(context.Background(), &configstore.Config{
		Enabled: true,
		Type:    configstore.ConfigStoreTypeSQLite,
		Config:  &configstore.SQLiteConfig{Path: filepath.Join(t.TempDir(), "admin-security.db")},
	}, testLogger{})
	require.NoError(t, err)
	require.NotNil(t, store)
	t.Cleanup(func() { _ = store.Close(context.Background()) })
	return store
}

func enableLegacyAdmin(t *testing.T, store configstore.ConfigStore, username, password string) {
	t.Helper()
	hash, err := encrypt.Hash(password)
	require.NoError(t, err)
	require.NoError(t, store.UpdateAuthConfig(context.Background(), &configstore.AuthConfig{
		AdminUserName: schemas.NewSecretVar(username),
		AdminPassword: schemas.NewSecretVar(hash),
		IsEnabled:     true,
	}))
}

func seedAdminAccount(t *testing.T, store configstore.ConfigStore, id, username, role, status, password string) *tables.TableAdminUser {
	t.Helper()
	u := &tables.TableAdminUser{
		ID:          id,
		Username:    username,
		DisplayName: username,
		Role:        role,
		Status:      status,
	}
	require.NoError(t, u.SetPassword(password))
	require.NoError(t, store.CreateAdminUser(context.Background(), u))
	return u
}

func seedAdminSession(t *testing.T, store configstore.ConfigStore, token string, adminUserID *string) *tables.SessionsTable {
	t.Helper()
	now := time.Now().UTC()
	s := &tables.SessionsTable{
		Token: token, ExpiresAt: now.Add(time.Hour), CreatedAt: now, UpdatedAt: now,
		Kind: tables.SessionKindAdmin, UserID: adminUserID,
	}
	require.NoError(t, store.CreateSession(context.Background(), s))
	return s
}

func newFasthttpAdminCtx() *fasthttp.RequestCtx {
	var req fasthttp.Request
	ctx := &fasthttp.RequestCtx{}
	ctx.Init(&req, &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 12345}, nil)
	return ctx
}

func ctxWithAdmin(role, userID, username string, sessionID int, legacy bool) *fasthttp.RequestCtx {
	ctx := newFasthttpAdminCtx()
	ctx.SetUserValue(schemas.IsLocalAdminContextKey, true)
	setAdminPrincipalOnContext(ctx, &adminPrincipal{
		UserID: userID, Username: username, DisplayName: username, Role: role, Legacy: legacy, SessionID: sessionID,
	})
	return ctx
}

func decodeAdminBody(t *testing.T, ctx *fasthttp.RequestCtx) map[string]any {
	t.Helper()
	var out map[string]any
	require.NoError(t, json.Unmarshal(ctx.Response.Body(), &out), "body=%s", ctx.Response.Body())
	return out
}

func newLoginCtx(body any) *fasthttp.RequestCtx {
	ctx := newFasthttpAdminCtx()
	ctx.Request.Header.SetMethod(fasthttp.MethodPost)
	postJSON(ctx, body)
	return ctx
}

// ---------------------------------------------------------------------------
// RBAC matrix
// ---------------------------------------------------------------------------

func TestAdminRBACPermissionMatrix(t *testing.T) {
	type check struct {
		method string
		path   string
		// allowed roles besides platform-admin
		operator, finance, auditor bool
	}
	checks := []check{
		{"GET", "/api/providers", true, true, false},
		{"POST", "/api/providers", true, false, false},
		{"GET", "/api/models", true, true, false},
		{"PUT", "/api/providers/openai/keys/k1", true, false, false},
		{"GET", "/api/governance/teams", true, true, false},
		{"POST", "/api/governance/teams", true, false, false},
		{"GET", "/api/governance/users", true, true, false},
		{"PUT", "/api/governance/users/u1", false, false, false},
		{"GET", "/api/reports/cost/summary", true, true, true},
		{"PUT", "/api/reports/standard-prices", false, true, false},
		{"POST", "/api/reports/reconciliations", false, true, false},
		{"GET", "/api/logs", true, true, true},
		{"POST", "/api/logs/cleanup", true, false, false},
		{"GET", "/api/mcp-logs", true, true, true},
		{"POST", "/api/alert-rules", true, false, false},
		{"GET", "/api/audit-logs", true, true, true},
		{"GET", "/api/audit-logs/export.csv", true, true, true},
		{"POST", "/api/audit-logs/export.csv", false, false, false},
		{"POST", "/api/config", false, false, false},
		{"PUT", "/api/config", false, false, false},
		{"GET", "/api/config", true, true, false},
		{"GET", "/api/admin-users", false, false, false},
		{"POST", "/api/admin-users", false, false, false},
		{"GET", "/api/session/me", true, true, true},
		{"POST", "/api/session/2fa/setup", true, true, true},
		{"GET", "/api/sessions", true, true, true},
		{"POST", "/api/sessions/1/revoke", true, true, true},
		{"GET", "/api/unknown-admin-endpoint", false, false, false},
		{"POST", "/api/unknown-admin-endpoint", false, false, false},
	}
	args := map[string]struct {
		role              string
		operator, finance bool
		auditor           bool
	}{
		"platform-admin": {tables.AdminRolePlatformAdmin, true, true, true},
		"operator":       {tables.AdminRoleOperator, true, true, true},
		"finance":        {tables.AdminRoleFinance, true, true, true},
		"auditor":        {tables.AdminRoleAuditor, true, true, true},
	}
	_ = args
	roles := []string{tables.AdminRolePlatformAdmin, tables.AdminRoleOperator, tables.AdminRoleFinance, tables.AdminRoleAuditor}
	for _, c := range checks {
		for _, role := range roles {
			want := false
			switch role {
			case tables.AdminRolePlatformAdmin:
				want = true
			case tables.AdminRoleOperator:
				want = c.operator
			case tables.AdminRoleFinance:
				want = c.finance
			case tables.AdminRoleAuditor:
				want = c.auditor
			}
			got := adminRequestAllowed(role, c.method, c.path)
			if got != want {
				t.Errorf("role=%s %s %s: got %v want %v", role, c.method, c.path, got, want)
			}
		}
	}
	// Auditor must never get write access on any mapped domain.
	for _, domain := range allAdminDomains {
		if domain == adminDomainSelf || domain == adminDomainSessions {
			continue
		}
		if adminRoleAllowsDomain(tables.AdminRoleAuditor, domain, true) {
			t.Errorf("auditor unexpectedly allowed write on domain %s", domain)
		}
	}
	// Permission list exposed to UI mirrors decisions.
	perms := adminPermissionsForRole(tables.AdminRoleAuditor)
	assert.Contains(t, perms, "observability:read")
	assert.NotContains(t, perms, "observability:write")
	assert.NotContains(t, perms, "admin-users:read")
	assert.NotContains(t, perms, "infrastructure:read")
}

// ---------------------------------------------------------------------------
// AuthMiddleware session resolution + RBAC enforcement
// ---------------------------------------------------------------------------

func runAdminRequest(am *AuthMiddleware, method, path, token string) (int, bool) {
	ctx := newFasthttpAdminCtx()
	ctx.Request.Header.SetMethod(method)
	ctx.Request.SetRequestURI(path)
	if token != "" {
		ctx.Request.Header.SetCookie("token", token)
	}
	nextCalled := false
	next := func(ctx *fasthttp.RequestCtx) {
		nextCalled = true
		ctx.SetStatusCode(fasthttp.StatusOK)
	}
	am.APIMiddleware()(next)(ctx)
	return ctx.Response.StatusCode(), nextCalled
}

func TestAuthMiddlewareAdminRolesAndLegacyCompatibility(t *testing.T) {
	SetLogger(&mockLogger{})
	store := newAdminSecurityStore(t)
	enableLegacyAdmin(t, store, "admin", "AdminPass123!")
	platform := seedAdminAccount(t, store, "p1", "platform@example.com", tables.AdminRolePlatformAdmin, tables.AdminStatusActive, "AdminPass123!")
	operator := seedAdminAccount(t, store, "o1", "operator@example.com", tables.AdminRoleOperator, tables.AdminStatusActive, "AdminPass123!")
	finance := seedAdminAccount(t, store, "f1", "finance@example.com", tables.AdminRoleFinance, tables.AdminStatusActive, "AdminPass123!")
	auditor := seedAdminAccount(t, store, "a1", "auditor@example.com", tables.AdminRoleAuditor, tables.AdminStatusActive, "AdminPass123!")

	seedAdminSession(t, store, "legacy-token", nil)
	seedAdminSession(t, store, "platform-token", &platform.ID)
	seedAdminSession(t, store, "operator-token", &operator.ID)
	seedAdminSession(t, store, "finance-token", &finance.ID)
	seedAdminSession(t, store, "auditor-token", &auditor.ID)

	am := &AuthMiddleware{store: store}
	am.UpdateAuthConfig(&configstore.AuthConfig{
		AdminUserName: schemas.NewSecretVar("admin"),
		AdminPassword: schemas.NewSecretVar("unused"),
		IsEnabled:     true,
	})

	// Legacy session behaves as platform-admin on everything.
	for _, tc := range []struct{ method, path string }{
		{"GET", "/api/admin-users"},
		{"POST", "/api/admin-users"},
		{"PUT", "/api/config"},
		{"POST", "/api/reports/standard-prices"},
	} {
		status, next := runAdminRequest(am, tc.method, tc.path, "legacy-token")
		assert.Equal(t, fasthttp.StatusOK, status, "legacy %s %s", tc.method, tc.path)
		assert.True(t, next)
	}

	// Operator: infra/governance/observability/alerting RW; finance/users/security/audit read-only; admin-users denied.
	opCases := []struct {
		method, path string
		wantStatus   int
		wantNext     bool
	}{
		{"GET", "/api/providers", 200, true},
		{"POST", "/api/providers", 200, true},
		{"PUT", "/api/providers/openai", 200, true},
		{"POST", "/api/mcp/client", 200, true},
		{"POST", "/api/alert-rules", 200, true},
		{"GET", "/api/governance/teams", 200, true},
		{"PUT", "/api/reports/standard-prices", 403, false},
		{"POST", "/api/reports/reconciliations", 403, false},
		{"GET", "/api/reports/cost/summary", 200, true},
		{"PUT", "/api/governance/users/u1", 403, false},
		{"GET", "/api/governance/users", 200, true},
		{"PUT", "/api/config", 403, false},
		{"GET", "/api/config", 200, true},
		{"GET", "/api/admin-users", 403, false},
		{"POST", "/api/admin-users", 403, false},
		{"GET", "/api/audit-logs", 200, true},
		{"GET", "/api/audit-logs/export.csv", 200, true},
		{"POST", "/api/logs/cleanup", 200, true},
		{"GET", "/api/unknown", 403, false},
	}
	for _, tc := range opCases {
		status, next := runAdminRequest(am, tc.method, tc.path, "operator-token")
		assert.Equal(t, tc.wantStatus, status, "operator %s %s", tc.method, tc.path)
		assert.Equal(t, tc.wantNext, next, "operator %s %s next", tc.method, tc.path)
	}

	// Finance: finance RW; infra/users/security read-only; admin-users denied; auditor-style writes denied.
	finCases := []struct {
		method, path string
		wantStatus   int
	}{
		{"PUT", "/api/reports/standard-prices", 200},
		{"POST", "/api/reports/reconciliations", 200},
		{"PUT", "/api/reports/team-pricing-profiles/t1", 200},
		{"GET", "/api/reports/cost/summary", 200},
		{"GET", "/api/providers", 200},
		{"POST", "/api/providers", 403},
		{"PUT", "/api/config", 403},
		{"POST", "/api/admin-users", 403},
		{"GET", "/api/audit-logs", 200},
		{"GET", "/api/audit-logs/export.csv", 200},
	}
	for _, tc := range finCases {
		status, _ := runAdminRequest(am, tc.method, tc.path, "finance-token")
		assert.Equal(t, tc.wantStatus, status, "finance %s %s", tc.method, tc.path)
	}

	// Auditor: every write denied across domains, reads allowed.
	audCases := []struct {
		method, path string
		wantStatus   int
	}{
		{"GET", "/api/logs", 200},
		{"GET", "/api/reports/cost/summary", 200},
		{"GET", "/api/audit-logs", 200},
		{"GET", "/api/audit-logs/export.csv", 200},
		{"GET", "/api/alert-rules", 200},
		{"GET", "/api/providers", 403},
		{"POST", "/api/providers", 403},
		{"POST", "/api/alert-rules", 403},
		{"POST", "/api/logs/cleanup", 403},
		{"PUT", "/api/reports/standard-prices", 403},
		{"POST", "/api/reports/reconciliations", 403},
		{"PUT", "/api/config", 403},
		{"POST", "/api/admin-users", 403},
		{"GET", "/api/admin-users", 403},
		{"POST", "/api/session/2fa/setup", 200}, // self-service allowed
	}
	for _, tc := range audCases {
		status, _ := runAdminRequest(am, tc.method, tc.path, "auditor-token")
		assert.Equal(t, tc.wantStatus, status, "auditor %s %s", tc.method, tc.path)
	}

	// Disabled admin user: immediately rejected on an existing session.
	operator.Status = tables.AdminStatusDisabled
	require.NoError(t, store.UpdateAdminUserWithPlatformAdminGuard(context.Background(), operator))
	status, next := runAdminRequest(am, "GET", "/api/providers", "operator-token")
	assert.Equal(t, fasthttp.StatusUnauthorized, status)
	assert.False(t, next)
	// Re-enable; session was revoked so still 401.
	operator.Status = tables.AdminStatusActive
	require.NoError(t, store.UpdateAdminUser(context.Background(), operator))
	status, _ = runAdminRequest(am, "GET", "/api/providers", "operator-token")
	assert.Equal(t, fasthttp.StatusUnauthorized, status)

	// Revoking a session immediately invalidates the token.
	status, _ = runAdminRequest(am, "GET", "/api/audit-logs", "auditor-token")
	require.Equal(t, fasthttp.StatusOK, status)
	require.NoError(t, store.DeleteSession(context.Background(), "auditor-token"))
	status, _ = runAdminRequest(am, "GET", "/api/audit-logs", "auditor-token")
	assert.Equal(t, fasthttp.StatusUnauthorized, status)
}

// ---------------------------------------------------------------------------
// Login compatibility + admin_users login + unified errors
// ---------------------------------------------------------------------------

func TestAdminLoginLegacyAndAdminUsers(t *testing.T) {
	SetLogger(&mockLogger{})
	store := newAdminSecurityStore(t)
	enableLegacyAdmin(t, store, "admin", "AdminPass123!")
	operator := seedAdminAccount(t, store, "o1", "operator@example.com", tables.AdminRoleOperator, tables.AdminStatusActive, "OperatorPass123!")
	disabled := seedAdminAccount(t, store, "d1", "disabled@example.com", tables.AdminRoleAuditor, tables.AdminStatusDisabled, "DisabledPass123!")

	h := NewSessionHandler(store, nil)

	// Legacy login still works and creates a legacy admin session (user_id NULL).
	ctx := newLoginCtx(map[string]string{"username": "admin", "password": "AdminPass123!"})
	h.login(ctx)
	require.Equal(t, fasthttp.StatusOK, ctx.Response.StatusCode(), string(ctx.Response.Body()))
	token := responseCookieValue(t, ctx, "token")
	require.NotEmpty(t, token)
	sess, err := store.GetSession(context.Background(), token)
	require.NoError(t, err)
	require.NotNil(t, sess)
	assert.Equal(t, tables.SessionKindAdmin, sess.Kind)
	assert.Nil(t, sess.UserID)
	body := decodeAdminBody(t, ctx)
	assert.Equal(t, tables.AdminRolePlatformAdmin, body["role"])

	// admin_users login creates an admin session tied to admin_users.id.
	ctx = newLoginCtx(map[string]string{"username": "OPERATOR@example.com", "password": "OperatorPass123!"})
	h.login(ctx)
	require.Equal(t, fasthttp.StatusOK, ctx.Response.StatusCode(), string(ctx.Response.Body()))
	token = responseCookieValue(t, ctx, "token")
	sess, err = store.GetSession(context.Background(), token)
	require.NoError(t, err)
	require.NotNil(t, sess)
	require.NotNil(t, sess.UserID)
	assert.Equal(t, operator.ID, *sess.UserID)

	// Unified 401 for wrong password / unknown user / disabled account.
	cases := []map[string]string{
		{"username": "operator@example.com", "password": "wrong-password"},
		{"username": "nobody@example.com", "password": "whatever"},
		{"username": "disabled@example.com", "password": "DisabledPass123!"},
	}
	messages := make([]string, 0, len(cases))
	for _, payload := range cases {
		ctx := newLoginCtx(payload)
		h.login(ctx)
		assert.Equal(t, fasthttp.StatusUnauthorized, ctx.Response.StatusCode())
		body := decodeAdminBody(t, ctx)
		errObj, _ := body["error"].(map[string]any)
		msg, _ := errObj["message"].(string)
		messages = append(messages, msg)
	}
	for _, msg := range messages[1:] {
		assert.Equal(t, messages[0], msg, "failure message must not enumerate account state")
	}
	_ = disabled

	// admin_users-only deployment (no legacy AuthConfig) can still log in.
	store2 := newAdminSecurityStore(t)
	seedAdminAccount(t, store2, "p1", "onlyadmin@example.com", tables.AdminRolePlatformAdmin, tables.AdminStatusActive, "OnlyAdminPass123!")
	h2 := NewSessionHandler(store2, nil)
	statusCtx := newFasthttpAdminCtx()
	h2.isAuthEnabled(statusCtx)
	body = decodeAdminBody(t, statusCtx)
	assert.Equal(t, true, body["is_auth_enabled"])
	ctx = newLoginCtx(map[string]string{"username": "onlyadmin@example.com", "password": "OnlyAdminPass123!"})
	h2.login(ctx)
	assert.Equal(t, fasthttp.StatusOK, ctx.Response.StatusCode(), string(ctx.Response.Body()))
}

// ---------------------------------------------------------------------------
// Rate limiting
// ---------------------------------------------------------------------------

func TestLoginRateLimiterUnit(t *testing.T) {
	now := time.Unix(100000, 0)
	lim := NewLoginRateLimiter(LoginLimiterOptions{
		Window: 15 * time.Minute, MaxFailures: 5, LockDuration: 15 * time.Minute, MaxLockDuration: time.Hour,
		Now: func() time.Time { return now },
	})
	key := "admin|bob|1.2.3.4"
	for i := 0; i < 5; i++ {
		allowed, _ := lim.Allowed(key)
		require.True(t, allowed, "attempt %d should be allowed", i)
		lim.RecordFailure(key)
	}
	allowed, retry := lim.Allowed(key)
	assert.False(t, allowed)
	assert.Greater(t, retry, time.Duration(0))
	now = now.Add(15*time.Minute + time.Second)
	allowed, _ = lim.Allowed(key)
	assert.True(t, allowed, "lock must expire after LockDuration")
	// Second lockout backs off exponentially.
	for i := 0; i < 5; i++ {
		lim.RecordFailure(key)
	}
	allowed, retry = lim.Allowed(key)
	assert.False(t, allowed)
	assert.GreaterOrEqual(t, retry, 30*time.Minute)

	// Reset clears state.
	lim.Reset(key)
	allowed, _ = lim.Allowed(key)
	assert.True(t, allowed)
}

func TestAdminLoginRateLimitAndReset(t *testing.T) {
	SetLogger(&mockLogger{})
	store := newAdminSecurityStore(t)
	enableLegacyAdmin(t, store, "admin", "AdminPass123!")
	now := time.Unix(200000, 0)
	lim := NewLoginRateLimiter(LoginLimiterOptions{Now: func() time.Time { return now }})
	h := NewSessionHandler(store, nil)
	h.SetLoginRateLimiter(lim)

	failFive := func(username string) *fasthttp.RequestCtx {
		var last *fasthttp.RequestCtx
		for i := 0; i < 5; i++ {
			ctx := newLoginCtx(map[string]string{"username": username, "password": "wrong"})
			h.login(ctx)
			assert.Equal(t, fasthttp.StatusUnauthorized, ctx.Response.StatusCode(), "attempt %d", i+1)
			last = ctx
		}
		return last
	}
	failFive("admin")
	locked := newLoginCtx(map[string]string{"username": "admin", "password": "AdminPass123!"})
	h.login(locked)
	assert.Equal(t, fasthttp.StatusTooManyRequests, locked.Response.StatusCode())
	assert.NotEmpty(t, locked.Response.Header.Peek("Retry-After"))

	// Unknown username behaves identically (no account enumeration).
	_ = failFive("ghost@example.com")
	ghostLocked := newLoginCtx(map[string]string{"username": "ghost@example.com", "password": "x"})
	h.login(ghostLocked)
	assert.Equal(t, fasthttp.StatusTooManyRequests, ghostLocked.Response.StatusCode())

	// Success clears the failure counter.
	h2 := NewSessionHandler(store, nil)
	h2.SetLoginRateLimiter(NewLoginRateLimiter(LoginLimiterOptions{Now: func() time.Time { return now }}))
	for i := 0; i < 4; i++ {
		ctx := newLoginCtx(map[string]string{"username": "admin", "password": "wrong"})
		h2.login(ctx)
	}
	ok := newLoginCtx(map[string]string{"username": "admin", "password": "AdminPass123!"})
	h2.login(ok)
	require.Equal(t, fasthttp.StatusOK, ok.Response.StatusCode())
	after := newLoginCtx(map[string]string{"username": "admin", "password": "wrong"})
	h2.login(after)
	assert.Equal(t, fasthttp.StatusUnauthorized, after.Response.StatusCode())
}

func TestMemberLoginRateLimitAndReset(t *testing.T) {
	SetLogger(&mockLogger{})
	store := newAdminSecurityStore(t)
	u := &tables.TableUser{ID: "u1", Email: "member@example.com", Status: tables.UserStatusActive, Role: tables.UserRoleMember}
	require.NoError(t, u.SetPassword("MemberPass123!"))
	require.NoError(t, store.CreateUser(context.Background(), u))

	now := time.Unix(300000, 0)
	lim := NewLoginRateLimiter(LoginLimiterOptions{Now: func() time.Time { return now }})
	h := NewMemberSessionHandler(store)
	h.SetLoginRateLimiter(lim)

	for i := 0; i < 5; i++ {
		ctx := newFasthttpAdminCtx()
		postJSON(ctx, map[string]string{"email": "member@example.com", "password": "wrong"})
		h.login(ctx)
		require.Equal(t, fasthttp.StatusUnauthorized, ctx.Response.StatusCode())
	}
	ctx := newFasthttpAdminCtx()
	postJSON(ctx, map[string]string{"email": "member@example.com", "password": "MemberPass123!"})
	h.login(ctx)
	assert.Equal(t, fasthttp.StatusTooManyRequests, ctx.Response.StatusCode())
	assert.NotEmpty(t, ctx.Response.Header.Peek("Retry-After"))

	// Reset on success.
	now = now.Add(16 * time.Minute)
	ctx = newFasthttpAdminCtx()
	postJSON(ctx, map[string]string{"email": "member@example.com", "password": "MemberPass123!"})
	h.login(ctx)
	require.Equal(t, fasthttp.StatusOK, ctx.Response.StatusCode())
	ctx = newFasthttpAdminCtx()
	postJSON(ctx, map[string]string{"email": "member@example.com", "password": "wrong"})
	h.login(ctx)
	assert.Equal(t, fasthttp.StatusUnauthorized, ctx.Response.StatusCode())
}

// ---------------------------------------------------------------------------
// Admin users management API
// ---------------------------------------------------------------------------

func TestAdminUsersCRUDPolicyGuardAndAudit(t *testing.T) {
	SetLogger(&mockLogger{})
	store := newAdminSecurityStore(t)
	platformCtx := func() *fasthttp.RequestCtx {
		return ctxWithAdmin(tables.AdminRolePlatformAdmin, "bootstrap", "root", 0, true)
	}
	h := NewAdminUsersHandler(store)

	// Weak password rejected.
	ctx := platformCtx()
	postJSON(ctx, map[string]any{"username": "ops@example.com", "password": "weak", "role": "operator"})
	h.create(ctx)
	assert.Equal(t, fasthttp.StatusBadRequest, ctx.Response.StatusCode())

	// Missing role rejected.
	ctx = platformCtx()
	postJSON(ctx, map[string]any{"username": "ops@example.com", "password": "StrongPass123!", "role": ""})
	h.create(ctx)
	assert.Equal(t, fasthttp.StatusBadRequest, ctx.Response.StatusCode())

	// Create first platform admin and an operator.
	create := func(username, role, password string) *fasthttp.RequestCtx {
		ctx := platformCtx()
		postJSON(ctx, map[string]any{"username": username, "display_name": strings.ToUpper(username[:1]) + username[1:], "password": password, "role": role})
		h.create(ctx)
		return ctx
	}
	ctx = create("Root@Example.com", tables.AdminRolePlatformAdmin, "RootPass123!")
	require.Equal(t, fasthttp.StatusCreated, ctx.Response.StatusCode(), string(ctx.Response.Body()))
	rootView := decodeAdminBody(t, ctx)["admin_user"].(map[string]any)
	rootID := rootView["id"].(string)
	assert.Equal(t, "root@example.com", rootView["username"])
	assert.NotContains(t, string(ctx.Response.Body()), "password")
	assert.NotContains(t, string(ctx.Response.Body()), "hash")

	ctx = create("ops@example.com", tables.AdminRoleOperator, "OpsPass12345!")
	require.Equal(t, fasthttp.StatusCreated, ctx.Response.StatusCode())
	opsID := decodeAdminBody(t, ctx)["admin_user"].(map[string]any)["id"].(string)

	// Duplicate username rejected.
	ctx = create("ROOT@example.com", tables.AdminRoleOperator, "OtherPass12345!")
	assert.Equal(t, fasthttp.StatusConflict, ctx.Response.StatusCode())

	// Last platform-admin cannot be demoted/disabled/deleted.
	ctx = platformCtx()
	postJSON(ctx, map[string]any{"status": "disabled"})
	ctx.SetUserValue("id", rootID)
	h.update(ctx)
	assert.Equal(t, fasthttp.StatusConflict, ctx.Response.StatusCode())
	ctx = platformCtx()
	ctx.SetUserValue("id", rootID)
	h.delete(ctx)
	assert.Equal(t, fasthttp.StatusConflict, ctx.Response.StatusCode())

	// Promote ops to platform-admin then demote root (two platform admins exist).
	ctx = platformCtx()
	ctx.SetUserValue("id", opsID)
	postJSON(ctx, map[string]any{"role": "platform-admin"})
	h.update(ctx)
	require.Equal(t, fasthttp.StatusOK, ctx.Response.StatusCode(), string(ctx.Response.Body()))
	ctx = platformCtx()
	ctx.SetUserValue("id", rootID)
	postJSON(ctx, map[string]any{"role": "operator"})
	h.update(ctx)
	require.Equal(t, fasthttp.StatusOK, ctx.Response.StatusCode(), string(ctx.Response.Body()))
	// Now ops is the last platform admin.
	ctx = platformCtx()
	ctx.SetUserValue("id", opsID)
	h.delete(ctx)
	assert.Equal(t, fasthttp.StatusConflict, ctx.Response.StatusCode())

	// List never exposes hashes or secrets.
	ctx = platformCtx()
	ctx.Request.SetRequestURI("/api/admin-users")
	h.list(ctx)
	require.Equal(t, fasthttp.StatusOK, ctx.Response.StatusCode())
	listBody := string(ctx.Response.Body())
	assert.NotContains(t, listBody, "password")
	assert.NotContains(t, listBody, "totp_secret")
	total := decodeAdminBody(t, ctx)["total"].(float64)
	assert.EqualValues(t, 2, total)

	// Reset password: generated temporary password satisfies policy and revokes sessions.
	seedAdminSession(t, store, "ops-session-1", &opsID)
	ctx = platformCtx()
	ctx.SetUserValue("id", opsID)
	postJSON(ctx, map[string]any{"generate": true})
	h.resetPassword(ctx)
	require.Equal(t, fasthttp.StatusOK, ctx.Response.StatusCode(), string(ctx.Response.Body()))
	tempPwd, _ := decodeAdminBody(t, ctx)["temporary_password"].(string)
	require.NotEmpty(t, tempPwd)
	assert.Empty(t, auth.GetPasswordPolicyFailures(tempPwd))
	sess, err := store.GetSession(context.Background(), "ops-session-1")
	require.NoError(t, err)
	assert.Nil(t, sess, "reset password must revoke that admin's sessions")
	ops, err := store.GetAdminUserByID(context.Background(), opsID)
	require.NoError(t, err)
	ok, err := ops.VerifyPassword(tempPwd)
	require.NoError(t, err)
	assert.True(t, ok)

	// Reset with explicit weak password rejected; strong password accepted.
	ctx = platformCtx()
	ctx.SetUserValue("id", opsID)
	postJSON(ctx, map[string]any{"password": "weak"})
	h.resetPassword(ctx)
	assert.Equal(t, fasthttp.StatusBadRequest, ctx.Response.StatusCode())
	ctx = platformCtx()
	ctx.SetUserValue("id", opsID)
	postJSON(ctx, map[string]any{"password": "NewOpsPass12345!"})
	h.resetPassword(ctx)
	assert.Equal(t, fasthttp.StatusOK, ctx.Response.StatusCode())

	// Delete a non-last admin succeeds and revokes sessions.
	seedAdminSession(t, store, "ops-session-2", &opsID)
	// Ensure root is platform-admin again so ops isn't last.
	ctx = platformCtx()
	ctx.SetUserValue("id", rootID)
	postJSON(ctx, map[string]any{"role": "platform-admin"})
	h.update(ctx)
	require.Equal(t, fasthttp.StatusOK, ctx.Response.StatusCode())
	ctx = platformCtx()
	ctx.SetUserValue("id", opsID)
	h.delete(ctx)
	require.Equal(t, fasthttp.StatusOK, ctx.Response.StatusCode())
	gone, err := store.GetAdminUserByID(context.Background(), opsID)
	require.NoError(t, err)
	assert.Nil(t, gone)
	sess, err = store.GetSession(context.Background(), "ops-session-2")
	require.NoError(t, err)
	assert.Nil(t, sess)

	// Audit entries exist and never contain the passwords used.
	rows, _, err := store.ListAuditLogs(context.Background(), configstore.AuditLogQueryParams{Limit: 100})
	require.NoError(t, err)
	joined := ""
	for i := range rows {
		joined += rows[i].Action + "|" + rows[i].Summary + "|"
		if rows[i].BeforeJSON != nil {
			joined += *rows[i].BeforeJSON
		}
		if rows[i].AfterJSON != nil {
			joined += *rows[i].AfterJSON
		}
		joined += "\n"
	}
	assert.Contains(t, joined, "admin_user.create")
	assert.Contains(t, joined, "admin_user.reset_password")
	for _, secret := range []string{"RootPass123!", "OpsPass12345!", "NewOpsPass12345!", tempPwd} {
		assert.NotContains(t, joined, secret, "audit must never contain passwords")
	}
}

// ---------------------------------------------------------------------------
// TOTP setup/enable/disable/login 2FA
// ---------------------------------------------------------------------------

func TestAdminTOTPFlowAndLogin(t *testing.T) {
	SetLogger(&mockLogger{})
	store := newAdminSecurityStore(t)
	enableLegacyAdmin(t, store, "admin", "AdminPass123!")
	admin := seedAdminAccount(t, store, "a1", "totp@example.com", tables.AdminRolePlatformAdmin, tables.AdminStatusActive, "TotpPass123!")
	h := NewSessionHandler(store, nil)
	fixedNow := time.Unix(1700000100, 0).UTC()
	h.SetClock(func() time.Time { return fixedNow })

	// Legacy admin cannot enable TOTP.
	legacyCtx := ctxWithAdmin(tables.AdminRolePlatformAdmin, "", "admin", 0, true)
	h.totpSetup(legacyCtx)
	assert.Equal(t, fasthttp.StatusConflict, legacyCtx.Response.StatusCode())

	// Setup returns secret + otpauth URI once.
	userCtx := func(sessionID int) *fasthttp.RequestCtx {
		return ctxWithAdmin(tables.AdminRolePlatformAdmin, admin.ID, admin.Username, sessionID, false)
	}
	ctx := userCtx(10)
	h.totpSetup(ctx)
	require.Equal(t, fasthttp.StatusOK, ctx.Response.StatusCode(), string(ctx.Response.Body()))
	setup := decodeAdminBody(t, ctx)
	secret, _ := setup["secret"].(string)
	require.NotEmpty(t, secret)
	uri, _ := setup["otpauth_uri"].(string)
	assert.Contains(t, uri, "otpauth://totp/")
	assert.Contains(t, uri, "secret="+secret)

	// Wrong code cannot enable.
	wrongCode := "000000"
	if wrongCode == mustTOTP(t, secret, fixedNow) {
		wrongCode = "111111"
	}
	ctx = userCtx(10)
	postJSON(ctx, map[string]any{"code": wrongCode})
	h.totpEnable(ctx)
	assert.Equal(t, fasthttp.StatusBadRequest, ctx.Response.StatusCode())

	// Correct code enables and returns backup codes once.
	ctx = userCtx(10)
	postJSON(ctx, map[string]any{"code": mustTOTP(t, secret, fixedNow)})
	h.totpEnable(ctx)
	require.Equal(t, fasthttp.StatusOK, ctx.Response.StatusCode(), string(ctx.Response.Body()))
	enableBody := decodeAdminBody(t, ctx)
	backupCodesRaw, _ := enableBody["backup_codes"].([]any)
	require.Len(t, backupCodesRaw, 8)
	backupCodes := make([]string, 0, len(backupCodesRaw))
	for _, c := range backupCodesRaw {
		backupCodes = append(backupCodes, c.(string))
	}
	loaded, err := store.GetAdminUserByID(context.Background(), admin.ID)
	require.NoError(t, err)
	assert.True(t, loaded.TOTPEnabled)
	assert.NotContains(t, loaded.TOTPBackupCodesHash, backupCodes[0], "backup codes must be stored hashed")
	assert.Equal(t, secret, loaded.TOTPSecret)

	// Login now returns totp_required challenge and does not mint a session.
	loginCtx := newLoginCtx(map[string]string{"username": admin.Username, "password": "TotpPass123!"})
	h.login(loginCtx)
	require.Equal(t, fasthttp.StatusOK, loginCtx.Response.StatusCode(), string(loginCtx.Response.Body()))
	loginBody := decodeAdminBody(t, loginCtx)
	assert.Equal(t, true, loginBody["totp_required"])
	challengeToken, _ := loginBody["challenge_token"].(string)
	require.NotEmpty(t, challengeToken)
	assert.Empty(t, responseCookieValue(t, loginCtx, "token"), "no session cookie before 2FA")
	_, total, err := store.ListSessions(context.Background(), configstore.SessionsQueryParams{})
	require.NoError(t, err)
	assert.EqualValues(t, 0, total, "no session row before 2FA completes")

	// Wrong TOTP rejected.
	ctx2 := newFasthttpAdminCtx()
	ctx2.Request.Header.SetMethod(fasthttp.MethodPost)
	postJSON(ctx2, map[string]string{"challenge_token": challengeToken, "code": wrongCode})
	h.login2FA(ctx2)
	assert.Equal(t, fasthttp.StatusUnauthorized, ctx2.Response.StatusCode())

	// Correct TOTP creates a session; challenge is single-use.
	ctx2 = newFasthttpAdminCtx()
	ctx2.Request.Header.SetMethod(fasthttp.MethodPost)
	postJSON(ctx2, map[string]string{"challenge_token": challengeToken, "code": mustTOTP(t, secret, fixedNow)})
	h.login2FA(ctx2)
	require.Equal(t, fasthttp.StatusOK, ctx2.Response.StatusCode(), string(ctx2.Response.Body()))
	token := responseCookieValue(t, ctx2, "token")
	require.NotEmpty(t, token)
	sess, err := store.GetSession(context.Background(), token)
	require.NoError(t, err)
	require.NotNil(t, sess)
	require.NotNil(t, sess.UserID)
	assert.Equal(t, admin.ID, *sess.UserID)
	// Reusing challenge fails.
	ctx3 := newFasthttpAdminCtx()
	ctx3.Request.Header.SetMethod(fasthttp.MethodPost)
	postJSON(ctx3, map[string]string{"challenge_token": challengeToken, "code": mustTOTP(t, secret, fixedNow)})
	h.login2FA(ctx3)
	assert.Equal(t, fasthttp.StatusUnauthorized, ctx3.Response.StatusCode())

	// Backup code login works exactly once.
	loginCtx = newLoginCtx(map[string]string{"username": admin.Username, "password": "TotpPass123!"})
	h.login(loginCtx)
	require.Equal(t, fasthttp.StatusOK, loginCtx.Response.StatusCode())
	challengeToken = decodeAdminBody(t, loginCtx)["challenge_token"].(string)
	ctx4 := newFasthttpAdminCtx()
	ctx4.Request.Header.SetMethod(fasthttp.MethodPost)
	postJSON(ctx4, map[string]string{"challenge_token": challengeToken, "code": backupCodes[0]})
	h.login2FA(ctx4)
	require.Equal(t, fasthttp.StatusOK, ctx4.Response.StatusCode(), string(ctx4.Response.Body()))
	// Same backup code cannot be reused.
	loginCtx = newLoginCtx(map[string]string{"username": admin.Username, "password": "TotpPass123!"})
	h.login(loginCtx)
	challengeToken = decodeAdminBody(t, loginCtx)["challenge_token"].(string)
	ctx5 := newFasthttpAdminCtx()
	ctx5.Request.Header.SetMethod(fasthttp.MethodPost)
	postJSON(ctx5, map[string]string{"challenge_token": challengeToken, "code": backupCodes[0]})
	h.login2FA(ctx5)
	assert.Equal(t, fasthttp.StatusUnauthorized, ctx5.Response.StatusCode())

	// Disable requires password + valid TOTP.
	ctx = userCtx(10)
	postJSON(ctx, map[string]any{"password": "wrong", "code": mustTOTP(t, secret, fixedNow)})
	h.totpDisable(ctx)
	assert.Equal(t, fasthttp.StatusUnauthorized, ctx.Response.StatusCode())
	ctx = userCtx(10)
	postJSON(ctx, map[string]any{"password": "TotpPass123!", "code": wrongCode})
	h.totpDisable(ctx)
	assert.Equal(t, fasthttp.StatusUnauthorized, ctx.Response.StatusCode())
	ctx = userCtx(10)
	postJSON(ctx, map[string]any{"password": "TotpPass123!", "code": mustTOTP(t, secret, fixedNow)})
	h.totpDisable(ctx)
	require.Equal(t, fasthttp.StatusOK, ctx.Response.StatusCode(), string(ctx.Response.Body()))
	loaded, err = store.GetAdminUserByID(context.Background(), admin.ID)
	require.NoError(t, err)
	assert.False(t, loaded.TOTPEnabled)
	assert.Empty(t, loaded.TOTPSecret)
	assert.Empty(t, loaded.TOTPBackupCodesHash)

	// Audit rows never leak the secret or backup codes.
	rows, _, err := store.ListAuditLogs(context.Background(), configstore.AuditLogQueryParams{Limit: 100})
	require.NoError(t, err)
	dump := ""
	for i := range rows {
		dump += rows[i].Action + "|" + rows[i].Summary + "|"
		if rows[i].BeforeJSON != nil {
			dump += *rows[i].BeforeJSON
		}
		if rows[i].AfterJSON != nil {
			dump += *rows[i].AfterJSON
		}
		dump += "\n"
	}
	assert.Contains(t, dump, "admin_user.2fa_enabled")
	assert.Contains(t, dump, "admin_user.2fa_disabled")
	assert.NotContains(t, dump, secret)
	for _, code := range backupCodes {
		assert.NotContains(t, dump, code)
	}
}

func mustTOTP(t *testing.T, secret string, at time.Time) string {
	t.Helper()
	code, err := auth.GenerateTOTP(secret, at)
	require.NoError(t, err)
	return code
}

// ---------------------------------------------------------------------------
// Session management API
// ---------------------------------------------------------------------------

func TestSessionsAPIListMaskScopeAndRevoke(t *testing.T) {
	SetLogger(&mockLogger{})
	store := newAdminSecurityStore(t)
	enableLegacyAdmin(t, store, "admin", "AdminPass123!")
	platform := seedAdminAccount(t, store, "p1", "platform@example.com", tables.AdminRolePlatformAdmin, tables.AdminStatusActive, "AdminPass123!")
	operator := seedAdminAccount(t, store, "o1", "operator@example.com", tables.AdminRoleOperator, tables.AdminStatusActive, "AdminPass123!")
	member := &tables.TableUser{ID: "m1", Email: "member@example.com", Status: tables.UserStatusActive, Role: tables.UserRoleMember}
	require.NoError(t, store.CreateUser(context.Background(), member))

	now := time.Now().UTC()
	seedMember := &tables.SessionsTable{
		Token: "member-random-token-abcdef", ExpiresAt: now.Add(time.Hour), CreatedAt: now, UpdatedAt: now,
		Kind: tables.SessionKindMember, UserID: &member.ID,
	}
	require.NoError(t, store.CreateSession(context.Background(), seedMember))
	platformA := seedAdminSession(t, store, "platform-token-aaaa", &platform.ID)
	platformB := seedAdminSession(t, store, "platform-token-bbbb", &platform.ID)
	operatorSess := seedAdminSession(t, store, "operator-token-cccc", &operator.ID)
	legacySess := seedAdminSession(t, store, "legacy-token-dddd", nil)

	h := NewSessionsHandler(store)

	// Platform admin sees all sessions (admin + member), tokens masked.
	ctx := ctxWithAdmin(tables.AdminRolePlatformAdmin, platform.ID, platform.Username, platformA.ID, false)
	ctx.Request.SetRequestURI("/api/sessions")
	h.list(ctx)
	require.Equal(t, fasthttp.StatusOK, ctx.Response.StatusCode(), string(ctx.Response.Body()))
	raw := string(ctx.Response.Body())
	assert.NotContains(t, raw, "member-random-token-abcdef")
	assert.NotContains(t, raw, "platform-token-aaaa")
	body := decodeAdminBody(t, ctx)
	sessions, _ := body["sessions"].([]any)
	require.Len(t, sessions, 5)
	assert.EqualValues(t, 5, body["total"])
	foundCurrent := false
	foundMember := false
	for _, item := range sessions {
		s := item.(map[string]any)
		if s["kind"] == tables.SessionKindMember {
			foundMember = true
			assert.Equal(t, "member@example.com", s["actor"])
		}
		if int(s["id"].(float64)) == platformA.ID {
			assert.Equal(t, true, s["current"])
			foundCurrent = true
		}
		assert.NotContains(t, s, "token")
	}
	assert.True(t, foundCurrent)
	assert.True(t, foundMember)

	// Operator (non-platform) only sees own admin sessions.
	ctx = ctxWithAdmin(tables.AdminRoleOperator, operator.ID, operator.Username, operatorSess.ID, false)
	ctx.Request.SetRequestURI("/api/sessions")
	h.list(ctx)
	require.Equal(t, fasthttp.StatusOK, ctx.Response.StatusCode())
	body = decodeAdminBody(t, ctx)
	sessions = body["sessions"].([]any)
	require.Len(t, sessions, 1)
	assert.Equal(t, "self", body["scope"])
	assert.Equal(t, "operator@example.com", sessions[0].(map[string]any)["actor"])

	// Operator cannot revoke another admin's or a member's session.
	ctx = ctxWithAdmin(tables.AdminRoleOperator, operator.ID, operator.Username, operatorSess.ID, false)
	ctx.SetUserValue("id", "1") // placeholder; replaced below with real IDs
	targetPlatformID := platformB.ID
	ctx.SetUserValue("id", intToStr(targetPlatformID))
	h.revoke(ctx)
	assert.Equal(t, fasthttp.StatusForbidden, ctx.Response.StatusCode())
	still, err := store.GetSessionByID(context.Background(), targetPlatformID)
	require.NoError(t, err)
	assert.NotNil(t, still)

	ctx = ctxWithAdmin(tables.AdminRoleOperator, operator.ID, operator.Username, operatorSess.ID, false)
	ctx.SetUserValue("id", intToStr(seedMember.ID))
	h.revoke(ctx)
	assert.Equal(t, fasthttp.StatusForbidden, ctx.Response.StatusCode())

	// Operator can revoke own session.
	ctx = ctxWithAdmin(tables.AdminRoleOperator, operator.ID, operator.Username, operatorSess.ID, false)
	ctx.SetUserValue("id", intToStr(operatorSess.ID))
	h.revoke(ctx)
	require.Equal(t, fasthttp.StatusOK, ctx.Response.StatusCode(), string(ctx.Response.Body()))
	gone, err := store.GetSessionByID(context.Background(), operatorSess.ID)
	require.NoError(t, err)
	assert.Nil(t, gone)

	// Platform admin can force-revoke member and legacy sessions.
	for _, target := range []int{seedMember.ID, legacySess.ID} {
		ctx = ctxWithAdmin(tables.AdminRolePlatformAdmin, platform.ID, platform.Username, platformA.ID, false)
		ctx.SetUserValue("id", intToStr(target))
		h.revoke(ctx)
		require.Equal(t, fasthttp.StatusOK, ctx.Response.StatusCode(), string(ctx.Response.Body()))
		gone, err := store.GetSessionByID(context.Background(), target)
		require.NoError(t, err)
		assert.Nil(t, gone)
	}

	// Missing session -> 404.
	ctx = ctxWithAdmin(tables.AdminRolePlatformAdmin, platform.ID, platform.Username, platformA.ID, false)
	ctx.SetUserValue("id", "999999")
	h.revoke(ctx)
	assert.Equal(t, fasthttp.StatusNotFound, ctx.Response.StatusCode())

	// Revoke others keeps current session, deletes other sessions of same admin.
	ctx = ctxWithAdmin(tables.AdminRolePlatformAdmin, platform.ID, platform.Username, platformA.ID, false)
	h.revokeOthers(ctx)
	require.Equal(t, fasthttp.StatusOK, ctx.Response.StatusCode(), string(ctx.Response.Body()))
	kept, err := store.GetSessionByID(context.Background(), platformA.ID)
	require.NoError(t, err)
	assert.NotNil(t, kept)
	other, err := store.GetSessionByID(context.Background(), platformB.ID)
	require.NoError(t, err)
	assert.Nil(t, other)
	revoked := decodeAdminBody(t, ctx)["revoked_count"].(float64)
	assert.EqualValues(t, 1, revoked)

	// Audit records session revocations.
	rows, _, err := store.ListAuditLogs(context.Background(), configstore.AuditLogQueryParams{Action: "session.revoke"})
	require.NoError(t, err)
	assert.NotEmpty(t, rows)
}

func intToStr(n int) string {
	b, _ := json.Marshal(n)
	return string(b)
}

func TestAdminSessionMeAndChangePassword(t *testing.T) {
	SetLogger(&mockLogger{})
	store := newAdminSecurityStore(t)
	enableLegacyAdmin(t, store, "admin", "AdminPass123!")
	admin := seedAdminAccount(t, store, "p1", "self@example.com", tables.AdminRoleOperator, tables.AdminStatusActive, "SelfPass12345!")
	current := seedAdminSession(t, store, "self-current", &admin.ID)
	other := seedAdminSession(t, store, "self-other", &admin.ID)
	h := NewSessionHandler(store, nil)

	// /me exposes role + additive permissions; admin_users account has TOTP available.
	ctx := ctxWithAdmin(tables.AdminRoleOperator, admin.ID, admin.Username, current.ID, false)
	h.me(ctx)
	require.Equal(t, fasthttp.StatusOK, ctx.Response.StatusCode(), string(ctx.Response.Body()))
	body := decodeAdminBody(t, ctx)
	assert.Equal(t, tables.AdminRoleOperator, body["role"])
	assert.Equal(t, false, body["is_platform_admin"])
	assert.Equal(t, true, body["totp_available"])
	perms := body["permissions"].([]any)
	assert.NotContains(t, perms, any("admin-users:write"))

	// Legacy admin /me marks TOTP unavailable.
	ctx = ctxWithAdmin(tables.AdminRolePlatformAdmin, "", "admin", 1, true)
	h.me(ctx)
	require.Equal(t, fasthttp.StatusOK, ctx.Response.StatusCode())
	body = decodeAdminBody(t, ctx)
	assert.Equal(t, true, body["legacy_admin"])
	assert.Equal(t, false, body["totp_available"])
	assert.Equal(t, true, body["is_platform_admin"])

	// Legacy admin cannot change password through this endpoint.
	ctx = ctxWithAdmin(tables.AdminRolePlatformAdmin, "", "admin", 1, true)
	postJSON(ctx, map[string]string{"current_password": "AdminPass123!", "new_password": "NewAdminPass123!"})
	h.changePassword(ctx)
	assert.Equal(t, fasthttp.StatusConflict, ctx.Response.StatusCode())

	// Wrong current password rejected.
	ctx = ctxWithAdmin(tables.AdminRoleOperator, admin.ID, admin.Username, current.ID, false)
	postJSON(ctx, map[string]string{"current_password": "wrong", "new_password": "NewSelfPass123!"})
	h.changePassword(ctx)
	assert.Equal(t, fasthttp.StatusUnauthorized, ctx.Response.StatusCode())

	// Weak new password rejected.
	ctx = ctxWithAdmin(tables.AdminRoleOperator, admin.ID, admin.Username, current.ID, false)
	postJSON(ctx, map[string]string{"current_password": "SelfPass12345!", "new_password": "weak"})
	h.changePassword(ctx)
	assert.Equal(t, fasthttp.StatusBadRequest, ctx.Response.StatusCode())

	// Valid change revokes other sessions, keeps current, and rotates the password.
	ctx = ctxWithAdmin(tables.AdminRoleOperator, admin.ID, admin.Username, current.ID, false)
	postJSON(ctx, map[string]string{"current_password": "SelfPass12345!", "new_password": "NewSelfPass123!"})
	h.changePassword(ctx)
	require.Equal(t, fasthttp.StatusOK, ctx.Response.StatusCode(), string(ctx.Response.Body()))
	kept, err := store.GetSessionByID(context.Background(), current.ID)
	require.NoError(t, err)
	assert.NotNil(t, kept)
	gone, err := store.GetSessionByID(context.Background(), other.ID)
	require.NoError(t, err)
	assert.Nil(t, gone)
	loaded, err := store.GetAdminUserByID(context.Background(), admin.ID)
	require.NoError(t, err)
	oldOK, err := loaded.VerifyPassword("SelfPass12345!")
	require.NoError(t, err)
	assert.False(t, oldOK)
	newOK, err := loaded.VerifyPassword("NewSelfPass123!")
	require.NoError(t, err)
	assert.True(t, newOK)
}
