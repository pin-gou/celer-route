package handlers

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/fasthttp/router"
	"github.com/pin-gou/celer-route/core/schemas"
	"github.com/pin-gou/celer-route/framework/configstore/tables"
	"github.com/valyala/fasthttp"
)

func seedActiveMember(t *testing.T, store *fakeMemberConfigStore, id, email, password string) *tables.TableUser {
	t.Helper()
	u := &tables.TableUser{
		ID:          id,
		Email:       email,
		DisplayName: "Original Name",
		Role:        tables.UserRoleMember,
		Status:      tables.UserStatusActive,
	}
	if err := u.SetPassword(password); err != nil {
		t.Fatalf("SetPassword: %v", err)
	}
	store.seedUser(t, u)
	return u
}

func memberAccountCtx(userID string) *fasthttp.RequestCtx {
	ctx := newMemberCtx()
	if userID != "" {
		ctx.SetUserValue(schemas.BifrostContextKeyMemberUserID, userID)
	}
	return ctx
}

func seedMemberSession(t *testing.T, store *fakeMemberConfigStore, token, kind string, userID *string) {
	t.Helper()
	now := time.Now()
	if err := store.CreateSession(nil, &tables.SessionsTable{
		Token:     token,
		ExpiresAt: now.Add(time.Hour),
		CreatedAt: now,
		UpdatedAt: now,
		Kind:      kind,
		UserID:    userID,
	}); err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
}

// -----------------------------------------------------------------------------
// PUT /api/member/me
// -----------------------------------------------------------------------------

func TestMemberAccountUpdateProfileTrimsAndIgnoresPrivilegedFields(t *testing.T) {
	store := newFakeMemberConfigStore()
	user := seedActiveMember(t, store, "user-1", "alice@example.com", "OldPass123")

	h := NewMemberAccountHandler(store)
	ctx := memberAccountCtx("user-1")
	postJSON(ctx, map[string]any{
		"display_name": "  New Display Name  ",
		"email":        "evil@example.com",
		"role":         tables.UserRoleAdmin,
		"status":       tables.UserStatusDisabled,
	})
	h.updateProfile(ctx)

	if ctx.Response.StatusCode() != fasthttp.StatusOK {
		t.Fatalf("want 200, got %d body=%s", ctx.Response.StatusCode(), ctx.Response.Body())
	}
	var payload struct {
		User map[string]any `json:"user"`
	}
	if err := json.Unmarshal(ctx.Response.Body(), &payload); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if payload.User["display_name"] != "New Display Name" {
		t.Fatalf("display_name = %v, want trimmed value", payload.User["display_name"])
	}
	if _, leaked := payload.User["password_hash"]; leaked {
		t.Fatalf("password_hash leaked: %v", payload.User)
	}
	if user.Email != "alice@example.com" {
		t.Fatalf("email must not change, got %q", user.Email)
	}
	if user.Role != tables.UserRoleMember {
		t.Fatalf("role must not change, got %q", user.Role)
	}
	if user.Status != tables.UserStatusActive {
		t.Fatalf("status must not change, got %q", user.Status)
	}
}

func TestMemberAccountUpdateProfileRejectsEmptyName(t *testing.T) {
	store := newFakeMemberConfigStore()
	user := seedActiveMember(t, store, "user-1", "alice@example.com", "OldPass123")

	h := NewMemberAccountHandler(store)
	for _, body := range []map[string]any{
		{"display_name": ""},
		{"display_name": "   "},
		{},
	} {
		ctx := memberAccountCtx("user-1")
		postJSON(ctx, body)
		h.updateProfile(ctx)
		if ctx.Response.StatusCode() != fasthttp.StatusBadRequest {
			t.Fatalf("body %v: want 400, got %d body=%s", body, ctx.Response.StatusCode(), ctx.Response.Body())
		}
	}
	if user.DisplayName != "Original Name" {
		t.Fatalf("display_name must stay unchanged, got %q", user.DisplayName)
	}
}

func TestMemberAccountUpdateProfileRequiresSession(t *testing.T) {
	store := newFakeMemberConfigStore()
	h := NewMemberAccountHandler(store)
	ctx := memberAccountCtx("")
	postJSON(ctx, map[string]any{"display_name": "New"})
	h.updateProfile(ctx)
	if ctx.Response.StatusCode() != fasthttp.StatusUnauthorized {
		t.Fatalf("want 401, got %d", ctx.Response.StatusCode())
	}
}

// -----------------------------------------------------------------------------
// POST /api/member/me/password
// -----------------------------------------------------------------------------

func TestMemberAccountChangePasswordRevokesOwnSessionsOnly(t *testing.T) {
	store := newFakeMemberConfigStore()
	user := seedActiveMember(t, store, "user-1", "alice@example.com", "OldPass123")
	seedActiveMember(t, store, "user-2", "bob@example.com", "BobPass123")

	seedMemberSession(t, store, "u1-random-1", tables.SessionKindMember, &user.ID)
	seedMemberSession(t, store, "u1-random-2", tables.SessionKindMember, &user.ID)
	seedMemberSession(t, store, "u2-random-1", tables.SessionKindMember, strPtr("user-2"))
	seedMemberSession(t, store, "u1-admin-random", tables.SessionKindAdmin, &user.ID)

	h := NewMemberAccountHandler(store)
	ctx := memberAccountCtx("user-1")
	ctx.Request.Header.SetCookie(MemberSessionCookieName, encodeMemberToken("user-1", "u1-random-1"))
	postJSON(ctx, map[string]string{
		"current_password": "OldPass123",
		"new_password":     "NewPass4567!",
	})
	h.changePassword(ctx)

	if ctx.Response.StatusCode() != fasthttp.StatusOK {
		t.Fatalf("want 200, got %d body=%s", ctx.Response.StatusCode(), ctx.Response.Body())
	}
	if cleared := responseCookieValue(t, ctx, MemberSessionCookieName); cleared != "" {
		t.Fatalf("expected cleared member cookie, got %q", cleared)
	}

	// Old password no longer verifies; new one does.
	if ok, err := user.VerifyPassword("OldPass123"); err != nil || ok {
		t.Fatalf("old password must stop working, got ok=%v err=%v", ok, err)
	}
	if ok, err := user.VerifyPassword("NewPass4567!"); err != nil || !ok {
		t.Fatalf("new password must verify, got ok=%v err=%v", ok, err)
	}

	// Only user-1's member sessions are gone.
	for _, token := range []string{"u1-random-1", "u1-random-2"} {
		sess, _ := store.GetSession(nil, token)
		if sess != nil {
			t.Fatalf("session %s should have been revoked", token)
		}
	}
	for _, token := range []string{"u2-random-1", "u1-admin-random"} {
		sess, _ := store.GetSession(nil, token)
		if sess == nil {
			t.Fatalf("session %s must remain", token)
		}
	}
}

func TestMemberAccountChangePasswordRejectsWrongCurrentPassword(t *testing.T) {
	store := newFakeMemberConfigStore()
	user := seedActiveMember(t, store, "user-1", "alice@example.com", "OldPass123")
	seedMemberSession(t, store, "u1-random-1", tables.SessionKindMember, &user.ID)

	h := NewMemberAccountHandler(store)
	ctx := memberAccountCtx("user-1")
	postJSON(ctx, map[string]string{
		"current_password": "WrongPassword",
		"new_password":     "NewPass4567!",
	})
	h.changePassword(ctx)

	if ctx.Response.StatusCode() != fasthttp.StatusBadRequest {
		t.Fatalf("want 400 for wrong current password, got %d body=%s", ctx.Response.StatusCode(), ctx.Response.Body())
	}
	if ok, _ := user.VerifyPassword("OldPass123"); !ok {
		t.Fatalf("password must remain unchanged")
	}
	if sess, _ := store.GetSession(nil, "u1-random-1"); sess == nil {
		t.Fatalf("session must not be revoked when current password is wrong")
	}
}

func TestMemberAccountChangePasswordValidation(t *testing.T) {
	store := newFakeMemberConfigStore()
	user := seedActiveMember(t, store, "user-1", "alice@example.com", "OldPass123")
	seedMemberSession(t, store, "u1-random-1", tables.SessionKindMember, &user.ID)

	h := NewMemberAccountHandler(store)
	cases := []map[string]string{
		{"current_password": "", "new_password": "NewPass4567!"},
		{"current_password": "OldPass123", "new_password": ""},
		{"current_password": "OldPass123", "new_password": "short"},
		{"current_password": "OldPass123", "new_password": "        "},
		{"current_password": "OldPass123", "new_password": "abcd1234"},
		{"current_password": "OldPass123", "new_password": "lowercase12!"},
		{"current_password": "OldPass123", "new_password": "NoSpecialChars1"},
	}
	for _, body := range cases {
		ctx := memberAccountCtx("user-1")
		postJSON(ctx, body)
		h.changePassword(ctx)
		if ctx.Response.StatusCode() != fasthttp.StatusBadRequest {
			t.Fatalf("body %v: want 400, got %d body=%s", body, ctx.Response.StatusCode(), ctx.Response.Body())
		}
	}
	if ok, _ := user.VerifyPassword("OldPass123"); !ok {
		t.Fatalf("password must remain unchanged after invalid requests")
	}
	if sess, _ := store.GetSession(nil, "u1-random-1"); sess == nil {
		t.Fatalf("session must not be revoked after invalid requests")
	}
}

func TestMemberAccountChangePasswordRequiresSession(t *testing.T) {
	store := newFakeMemberConfigStore()
	h := NewMemberAccountHandler(store)
	ctx := memberAccountCtx("")
	postJSON(ctx, map[string]string{"current_password": "x", "new_password": "NewPass4567!"})
	h.changePassword(ctx)
	if ctx.Response.StatusCode() != fasthttp.StatusUnauthorized {
		t.Fatalf("want 401, got %d", ctx.Response.StatusCode())
	}
}

// -----------------------------------------------------------------------------
// POST /api/member/me/logout-all
// -----------------------------------------------------------------------------

func TestMemberAccountLogoutAllRevokesOwnSessionsOnly(t *testing.T) {
	store := newFakeMemberConfigStore()
	u1 := seedActiveMember(t, store, "user-1", "alice@example.com", "OldPass123")
	seedActiveMember(t, store, "user-2", "bob@example.com", "BobPass123")

	seedMemberSession(t, store, "u1-random-1", tables.SessionKindMember, &u1.ID)
	seedMemberSession(t, store, "u1-random-2", tables.SessionKindMember, &u1.ID)
	seedMemberSession(t, store, "u2-random-1", tables.SessionKindMember, strPtr("user-2"))
	seedMemberSession(t, store, "u1-admin-random", tables.SessionKindAdmin, &u1.ID)
	seedMemberSession(t, store, "u1-legacy-member", tables.SessionKindMember, nil)

	h := NewMemberAccountHandler(store)
	ctx := memberAccountCtx("user-1")
	ctx.Request.Header.SetCookie(MemberSessionCookieName, encodeMemberToken("user-1", "u1-random-1"))
	h.logoutAll(ctx)

	if ctx.Response.StatusCode() != fasthttp.StatusOK {
		t.Fatalf("want 200, got %d body=%s", ctx.Response.StatusCode(), ctx.Response.Body())
	}
	if cleared := responseCookieValue(t, ctx, MemberSessionCookieName); cleared != "" {
		t.Fatalf("expected cleared member cookie, got %q", cleared)
	}
	for _, token := range []string{"u1-random-1", "u1-random-2"} {
		if sess, _ := store.GetSession(nil, token); sess != nil {
			t.Fatalf("session %s should have been revoked", token)
		}
	}
	for _, token := range []string{"u2-random-1", "u1-admin-random", "u1-legacy-member"} {
		if sess, _ := store.GetSession(nil, token); sess == nil {
			t.Fatalf("session %s must remain", token)
		}
	}
}

func TestMemberAccountLogoutAllRequiresSession(t *testing.T) {
	store := newFakeMemberConfigStore()
	h := NewMemberAccountHandler(store)
	ctx := memberAccountCtx("")
	h.logoutAll(ctx)
	if ctx.Response.StatusCode() != fasthttp.StatusUnauthorized {
		t.Fatalf("want 401, got %d", ctx.Response.StatusCode())
	}
}

// -----------------------------------------------------------------------------
// Route wiring + auth boundary
// -----------------------------------------------------------------------------

func strPtr(v string) *string { return &v }

// TestMemberAccountRoutesRequireMemberSession pins that all three account
// routes are registered behind MemberAuthMiddleware only: anonymous callers
// get 401, an admin cookie (or an admin-kind session row whose random half
// is presented through the member cookie shape) gets 401, while a real member
// session is admitted.
func TestMemberAccountRoutesRequireMemberSession(t *testing.T) {
	store := newFakeMemberConfigStore()
	user := seedActiveMember(t, store, "user-1", "alice@example.com", "OldPass123")
	seedMemberSession(t, store, "u1-random", tables.SessionKindMember, &user.ID)
	// A forged member cookie pointing at an admin-kind session row must be
	// rejected by the kind check in MemberAuthMiddleware.
	seedMemberSession(t, store, "admin-random", tables.SessionKindAdmin, &user.ID)

	mw, err := InitMemberAuthMiddleware(store)
	if err != nil {
		t.Fatalf("InitMemberAuthMiddleware: %v", err)
	}
	r := router.New()
	NewMemberAccountHandler(store).RegisterRoutes(r, mw.APIMiddleware())

	routes := []struct {
		method string
		path   string
	}{
		{fasthttp.MethodPut, "/api/member/me"},
		{fasthttp.MethodPost, "/api/member/me/password"},
		{fasthttp.MethodPost, "/api/member/me/logout-all"},
	}
	memberCookie := encodeMemberToken("user-1", "u1-random")
	adminKindCookie := encodeMemberToken("user-1", "admin-random")

	for _, rt := range routes {
		handler, _ := r.Lookup(rt.method, rt.path, &fasthttp.RequestCtx{})
		if handler == nil {
			t.Fatalf("%s %s is not registered", rt.method, rt.path)
		}

		// Anonymous → 401.
		ctx := &fasthttp.RequestCtx{}
		ctx.Request.Header.SetMethod(rt.method)
		ctx.Request.SetRequestURI(rt.path)
		handler(ctx)
		if ctx.Response.StatusCode() != fasthttp.StatusUnauthorized {
			t.Fatalf("%s %s anonymous: want 401, got %d", rt.method, rt.path, ctx.Response.StatusCode())
		}

		// Admin cookie (token=) → 401.
		ctx = &fasthttp.RequestCtx{}
		ctx.Request.Header.SetMethod(rt.method)
		ctx.Request.SetRequestURI(rt.path)
		ctx.Request.Header.SetCookie("token", "admin-session")
		handler(ctx)
		if ctx.Response.StatusCode() != fasthttp.StatusUnauthorized {
			t.Fatalf("%s %s admin cookie: want 401, got %d", rt.method, rt.path, ctx.Response.StatusCode())
		}

		// Admin-kind session presented via member cookie shape → 401.
		ctx = &fasthttp.RequestCtx{}
		ctx.Request.Header.SetMethod(rt.method)
		ctx.Request.SetRequestURI(rt.path)
		ctx.Request.Header.SetCookie(MemberSessionCookieName, adminKindCookie)
		handler(ctx)
		if ctx.Response.StatusCode() != fasthttp.StatusUnauthorized {
			t.Fatalf("%s %s admin-kind session: want 401, got %d", rt.method, rt.path, ctx.Response.StatusCode())
		}

		// Valid member session reaches the handler (empty body → 400 for the
		// two JSON endpoints, 200 for logout-all; either proves admission).
		ctx = &fasthttp.RequestCtx{}
		ctx.Request.Header.SetMethod(rt.method)
		ctx.Request.SetRequestURI(rt.path)
		ctx.Request.Header.SetCookie(MemberSessionCookieName, memberCookie)
		if rt.method == fasthttp.MethodPut || rt.path == "/api/member/me/password" {
			ctx.Request.SetBodyString(`{}`)
		}
		handler(ctx)
		if ctx.Response.StatusCode() == fasthttp.StatusUnauthorized && rt.path != "/api/member/me/logout-all" {
			t.Fatalf("%s %s valid member session: unexpectedly rejected", rt.method, rt.path)
		}
		if rt.path == "/api/member/me/logout-all" && ctx.Response.StatusCode() != fasthttp.StatusOK {
			t.Fatalf("POST %s valid member session: want 200, got %d body=%s", rt.path, ctx.Response.StatusCode(), ctx.Response.Body())
		}
	}

	// Middleware chain excludes admin middleware: marker test confirms only
	// the supplied member middleware wraps the routes.
	memberMarker := markerMiddleware("X-Test-Member-MW", "1", true)
	r2 := router.New()
	NewMemberAccountHandler(store).RegisterRoutes(r2, memberMarker)
	for _, rt := range routes {
		ctx := &fasthttp.RequestCtx{}
		handler, _ := r2.Lookup(rt.method, rt.path, ctx)
		handler(ctx)
		if string(ctx.Response.Header.Peek("X-Test-Member-MW")) != "1" {
			t.Fatalf("%s %s did not run member middleware", rt.method, rt.path)
		}
		if len(ctx.Response.Header.Peek("X-Test-Admin-MW")) != 0 {
			t.Fatalf("%s %s unexpectedly ran admin middleware", rt.method, rt.path)
		}
	}
}
