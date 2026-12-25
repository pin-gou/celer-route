package handlers

import (
	"testing"
	"time"

	"github.com/pin-gou/celer-route/framework/configstore/tables"
	"github.com/valyala/fasthttp"
)

func seedUserMemberSession(t *testing.T, store *fakeMemberConfigStore, token, kind string, userID *string) {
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

func assertSessionExists(t *testing.T, store *fakeMemberConfigStore, token string, wantPresent bool) {
	t.Helper()
	sess, _ := store.GetSession(nil, token)
	if wantPresent && sess == nil {
		t.Fatalf("session %s must remain", token)
	}
	if !wantPresent && sess != nil {
		t.Fatalf("session %s must be revoked", token)
	}
}

// TestDisableUserRevokesMemberSessionsAndReactivationDoesNotRevive pins both
// halves of K2:
//  1. disabling a user revokes their member sessions atomically (admin,
//     other-user and legacy user_id=NULL sessions untouched);
//  2. re-enabling the account flips status back to active but does NOT
//     resurrect the old cookies, because those session rows are already gone.
func TestDisableUserRevokesMemberSessionsAndReactivationDoesNotRevive(t *testing.T) {
	store := newFakeMemberConfigStore()
	user := seedActiveMember(t, store, "user-1", "alice@example.com", "OldPass123")
	seedActiveMember(t, store, "user-2", "bob@example.com", "BobPass123")

	seedUserMemberSession(t, store, "u1-member-1", tables.SessionKindMember, &user.ID)
	seedUserMemberSession(t, store, "u1-member-2", tables.SessionKindMember, &user.ID)
	seedUserMemberSession(t, store, "u2-member", tables.SessionKindMember, strPtr("user-2"))
	seedUserMemberSession(t, store, "u1-admin", tables.SessionKindAdmin, &user.ID)
	seedUserMemberSession(t, store, "u1-legacy", tables.SessionKindMember, nil)

	h := NewUserManagementHandler(store)
	ctx := &fasthttp.RequestCtx{}
	ctx.SetUserValue("user_id", "user-1")
	h.disableUser(ctx)
	if ctx.Response.StatusCode() != fasthttp.StatusOK {
		t.Fatalf("disableUser: want 200, got %d body=%s", ctx.Response.StatusCode(), ctx.Response.Body())
	}
	if store.disableRevokeCalls != 1 {
		t.Fatalf("disableUser must use the atomic DisableUserAndRevokeSessions store method, calls=%d", store.disableRevokeCalls)
	}
	if user.Status != tables.UserStatusDisabled {
		t.Fatalf("user must be disabled, got %q", user.Status)
	}
	assertSessionExists(t, store, "u1-member-1", false)
	assertSessionExists(t, store, "u1-member-2", false)
	assertSessionExists(t, store, "u2-member", true)
	assertSessionExists(t, store, "u1-admin", true)
	assertSessionExists(t, store, "u1-legacy", true)

	// Re-enable: status flips back, but old session rows must NOT revive.
	ctx = &fasthttp.RequestCtx{}
	ctx.SetUserValue("user_id", "user-1")
	postJSON(ctx, map[string]any{"status": tables.UserStatusActive})
	h.updateUser(ctx)
	if ctx.Response.StatusCode() != fasthttp.StatusOK {
		t.Fatalf("updateUser reactivate: want 200, got %d body=%s", ctx.Response.StatusCode(), ctx.Response.Body())
	}
	if user.Status != tables.UserStatusActive {
		t.Fatalf("user must be active again, got %q", user.Status)
	}
	assertSessionExists(t, store, "u1-member-1", false)
	assertSessionExists(t, store, "u1-member-2", false)
	assertSessionExists(t, store, "u1-admin", true)
}

// TestUpdateUserStatusDisabledRevokesMemberSessions pins that the generic
// PUT /api/governance/users/:id path applies the same revocation semantics as
// POST .../disable when the payload flips status to disabled, while preserving
// other field edits in the same request.
func TestUpdateUserStatusDisabledRevokesMemberSessions(t *testing.T) {
	store := newFakeMemberConfigStore()
	user := seedActiveMember(t, store, "user-1", "alice@example.com", "OldPass123")
	seedUserMemberSession(t, store, "u1-member-1", tables.SessionKindMember, &user.ID)
	seedUserMemberSession(t, store, "u1-admin", tables.SessionKindAdmin, &user.ID)

	h := NewUserManagementHandler(store)
	ctx := &fasthttp.RequestCtx{}
	ctx.SetUserValue("user_id", "user-1")
	postJSON(ctx, map[string]any{
		"status":       tables.UserStatusDisabled,
		"display_name": "Disabled Alice",
	})
	h.updateUser(ctx)

	if ctx.Response.StatusCode() != fasthttp.StatusOK {
		t.Fatalf("updateUser: want 200, got %d body=%s", ctx.Response.StatusCode(), ctx.Response.Body())
	}
	if user.Status != tables.UserStatusDisabled {
		t.Fatalf("user must be disabled, got %q", user.Status)
	}
	if user.DisplayName != "Disabled Alice" {
		t.Fatalf("display_name edit must be applied, got %q", user.DisplayName)
	}
	assertSessionExists(t, store, "u1-member-1", false)
	assertSessionExists(t, store, "u1-admin", true)
}

// TestResetPasswordTokenRejectsDisabledUser pins that admins cannot mint a
// reset token for a disabled account: it would otherwise be accepted and
// silently reactivate the user. The handler returns 409 and creates no invite.
func TestResetPasswordTokenRejectsDisabledUser(t *testing.T) {
	store := newFakeMemberConfigStore()
	user := seedActiveMember(t, store, "user-1", "alice@example.com", "OldPass123")
	user.Status = tables.UserStatusDisabled
	store.memberships = []tables.TableTeamMember{{
		ID:         "m-1",
		TeamID:     "team-1",
		UserID:     user.ID,
		RoleInTeam: tables.TeamMemberRoleMember,
		Status:     tables.TeamMemberStatusActive,
	}}

	h := NewUserManagementHandler(store)
	ctx := &fasthttp.RequestCtx{}
	ctx.SetUserValue("user_id", "user-1")
	h.resetPasswordToken(ctx)

	if ctx.Response.StatusCode() != fasthttp.StatusConflict {
		t.Fatalf("want 409, got %d body=%s", ctx.Response.StatusCode(), ctx.Response.Body())
	}
	if len(store.invitations) != 0 {
		t.Fatalf("disabled user reset must not create an invitation, got %d", len(store.invitations))
	}
	if user.Status != tables.UserStatusDisabled {
		t.Fatalf("user must stay disabled, got %q", user.Status)
	}
}

// TestUpdateUserReenableSweepsPreexistingMemberSessions covers accounts that
// were already disabled before the atomic disable fix (or disabled through a
// legacy path): flipping disabled -> active must not resurrect any stale
// member session rows that still exist for the user.
func TestUpdateUserReenableSweepsPreexistingMemberSessions(t *testing.T) {
	store := newFakeMemberConfigStore()
	user := seedActiveMember(t, store, "user-1", "alice@example.com", "OldPass123")
	user.Status = tables.UserStatusDisabled
	seedUserMemberSession(t, store, "u1-legacy-member-session", tables.SessionKindMember, &user.ID)
	seedUserMemberSession(t, store, "u1-admin", tables.SessionKindAdmin, &user.ID)

	h := NewUserManagementHandler(store)
	ctx := &fasthttp.RequestCtx{}
	ctx.SetUserValue("user_id", "user-1")
	postJSON(ctx, map[string]any{"status": tables.UserStatusActive})
	h.updateUser(ctx)

	if ctx.Response.StatusCode() != fasthttp.StatusOK {
		t.Fatalf("updateUser: want 200, got %d body=%s", ctx.Response.StatusCode(), ctx.Response.Body())
	}
	if user.Status != tables.UserStatusActive {
		t.Fatalf("user must be active, got %q", user.Status)
	}
	assertSessionExists(t, store, "u1-legacy-member-session", false)
	assertSessionExists(t, store, "u1-admin", true)
}
