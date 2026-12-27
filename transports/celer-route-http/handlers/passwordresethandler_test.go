package handlers

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/pin-gou/celer-route/framework/configstore/tables"
	"github.com/pin-gou/celer-route/framework/encrypt"
	"github.com/valyala/fasthttp"
)

func usablePasswordReset(token, email string) *tables.TableInvitation {
	now := time.Now().UTC()
	return &tables.TableInvitation{
		ID:         "pr-" + email,
		TeamID:     "",
		Email:      email,
		Token:      token,
		Purpose:    tables.InvitationPurposePasswordReset,
		RoleInTeam: "",
		Status:     tables.InvitationStatusPending,
		ExpiresAt:  now.Add(tables.DefaultInvitationTTL),
		CreatedAt:  now,
		UpdatedAt:  now,
	}
}

func TestPasswordResetAdminTokenDoesNotRequireTeamMembership(t *testing.T) {
	base := newFakeMemberConfigStore()
	user := seedActiveMember(t, base, "u-orphan", "orphan@example.com", "OldPassword1!")
	base.memberships = nil // no team memberships at all
	store := &adminFakeMemberStore{fakeMemberConfigStore: base}
	h := NewUserManagementHandler(store)

	ctx := &fasthttp.RequestCtx{}
	ctx.SetUserValue("user_id", user.ID)
	h.resetPasswordToken(ctx)
	if ctx.Response.StatusCode() != fasthttp.StatusCreated {
		t.Fatalf("orphan reset token: want 201, got %d (body=%s)", ctx.Response.StatusCode(), ctx.Response.Body())
	}
	var resp struct {
		Token   string `json:"token"`
		Link    string `json:"link"`
		Purpose string `json:"purpose"`
	}
	if err := json.Unmarshal(ctx.Response.Body(), &resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if resp.Token == "" {
		t.Fatalf("token missing")
	}
	if resp.Link != "/reset-password/"+resp.Token {
		t.Fatalf("link got %q, want /reset-password/%s", resp.Link, resp.Token)
	}
	if resp.Purpose != tables.InvitationPurposePasswordReset {
		t.Fatalf("purpose got %q", resp.Purpose)
	}
	if len(base.invitations) != 1 {
		t.Fatalf("want 1 invitation row, got %d", len(base.invitations))
	}
	inv := base.invitations[0]
	if inv.Purpose != tables.InvitationPurposePasswordReset || inv.TeamID != "" || inv.RoleInTeam != "" {
		t.Fatalf("reset invitation must be purpose=password_reset with no team/role, got %+v", inv)
	}
}

func TestPasswordResetHandlerAcceptDeclineAndPurposeBoundary(t *testing.T) {
	store := newFakeInvitationStore()
	oldHash, _ := encrypt.Hash("OldPassword1!")
	user := &tables.TableUser{
		ID: "u-reset", Email: "reset@example.com", DisplayName: "Reset",
		PasswordHash: &oldHash, Status: tables.UserStatusActive, Role: tables.UserRoleAdmin,
	}
	store.seedUser(user)
	store.seedMembership(activeMember("team-1", user.ID, tables.TeamMemberRoleOwner))
	seedFakeMemberSession(store, "reset-member-session", user.ID, time.Now().UTC().Add(time.Hour))
	adminUID := user.ID
	store.seedSession(&tables.SessionsTable{
		Token: "reset-admin-session", Kind: tables.SessionKindAdmin,
		UserID:    &adminUID,
		ExpiresAt: time.Now().UTC().Add(time.Hour),
	})
	store.seedInvitation(usablePasswordReset("tok-reset-ok", user.Email))
	store.seedInvitation(usablePasswordReset("tok-reset-decline", "other-reset@example.com"))
	store.seedInvitation(usableInvitation("tok-team-purpose", "team-1", "team@example.com"))

	h := NewPasswordResetHandler(store)

	// GET lookup exposes only status/expiry (no email/team).
	getCtx := invitationLookupCtx("tok-reset-ok")
	h.getPasswordReset(getCtx)
	if getCtx.Response.StatusCode() != fasthttp.StatusOK {
		t.Fatalf("lookup: want 200, got %d (body=%s)", getCtx.Response.StatusCode(), getCtx.Response.Body())
	}
	if strings.Contains(string(getCtx.Response.Body()), user.Email) {
		t.Fatalf("public reset lookup must not expose email: %s", getCtx.Response.Body())
	}

	// Team invite token is rejected on reset lookup/accept/decline.
	teamLookup := invitationLookupCtx("tok-team-purpose")
	h.getPasswordReset(teamLookup)
	if teamLookup.Response.StatusCode() != fasthttp.StatusNotFound {
		t.Fatalf("team token lookup: want 404, got %d", teamLookup.Response.StatusCode())
	}
	teamAccept := acceptCtx("tok-team-purpose", map[string]any{"password": "StrongPassword1!"})
	h.acceptPasswordReset(teamAccept)
	if teamAccept.Response.StatusCode() != fasthttp.StatusGone {
		t.Fatalf("team token reset accept: want 410, got %d", teamAccept.Response.StatusCode())
	}
	teamDecline := invitationLookupCtx("tok-team-purpose")
	h.declinePasswordReset(teamDecline)
	if teamDecline.Response.StatusCode() != fasthttp.StatusGone {
		t.Fatalf("team token reset decline: want 410, got %d", teamDecline.Response.StatusCode())
	}
	if got := store.invitationByToken("tok-team-purpose"); got == nil || got.Status != tables.InvitationStatusPending {
		t.Fatalf("team invitation must stay untouched")
	}

	// Weak password rejected; token stays pending and hash unchanged.
	weak := acceptCtx("tok-reset-ok", map[string]any{"password": "weak"})
	h.acceptPasswordReset(weak)
	if weak.Response.StatusCode() != fasthttp.StatusBadRequest {
		t.Fatalf("weak password: want 400, got %d (body=%s)", weak.Response.StatusCode(), weak.Response.Body())
	}
	if got := store.invitationByToken("tok-reset-ok"); got == nil || got.Status != tables.InvitationStatusPending {
		t.Fatalf("invitation must stay pending after policy rejection")
	}

	// Successful reset: password changes, role/team untouched, member sessions revoked.
	sentinelPassword := "SentinelResetPass1!"
	okCtx := acceptCtx("tok-reset-ok", map[string]any{"password": sentinelPassword})
	h.acceptPasswordReset(okCtx)
	if okCtx.Response.StatusCode() != fasthttp.StatusOK {
		t.Fatalf("reset accept: want 200, got %d (body=%s)", okCtx.Response.StatusCode(), okCtx.Response.Body())
	}
	gotUser := store.userByID(user.ID)
	if gotUser.PasswordHash == nil || *gotUser.PasswordHash == oldHash {
		t.Fatalf("password hash must change")
	}
	if ok, _ := encrypt.CompareHash(*gotUser.PasswordHash, sentinelPassword); !ok {
		t.Fatalf("new password does not verify")
	}
	if gotUser.Status != tables.UserStatusActive || gotUser.Role != tables.UserRoleAdmin {
		t.Fatalf("status/role must be preserved, got %q/%q", gotUser.Status, gotUser.Role)
	}
	member := store.membership("team-1", user.ID)
	if member == nil || member.RoleInTeam != tables.TeamMemberRoleOwner || member.Status != tables.TeamMemberStatusActive {
		t.Fatalf("password reset must not touch team_members, got %+v", member)
	}
	if store.sessionByToken("reset-member-session") != nil {
		t.Fatalf("target member session must be revoked")
	}
	if store.sessionByToken("reset-admin-session") == nil {
		t.Fatalf("admin session must remain")
	}

	// Audit: action present, no password/token leaked.
	rows := store.auditLogsForAction("user.password_reset_accept")
	if len(rows) == 0 {
		t.Fatalf("expected user.password_reset_accept audit row")
	}
	last := rows[len(rows)-1]
	if last.ActorType != tables.AuditActorTypeMember || last.ActorID != user.ID {
		t.Fatalf("unexpected audit actor: %+v", last)
	}
	joined := last.Summary
	if last.AfterJSON != nil {
		joined += " " + *last.AfterJSON
	}
	for _, sentinel := range []string{sentinelPassword, "tok-reset-ok", "OldPassword1!", "TeamPassword1!"} {
		if strings.Contains(joined, sentinel) {
			t.Fatalf("audit leaked sentinel %q: %s", sentinel, joined)
		}
	}

	// Decline flow.
	decl := invitationLookupCtx("tok-reset-decline")
	h.declinePasswordReset(decl)
	if decl.Response.StatusCode() != fasthttp.StatusOK {
		t.Fatalf("decline: want 200, got %d (body=%s)", decl.Response.StatusCode(), decl.Response.Body())
	}
	if got := store.invitationByToken("tok-reset-decline"); got == nil || got.Status != tables.InvitationStatusDeclined {
		t.Fatalf("reset invitation must be declined, got %+v", got)
	}
	decl2 := invitationLookupCtx("tok-reset-decline")
	h.declinePasswordReset(decl2)
	if decl2.Response.StatusCode() != fasthttp.StatusGone {
		t.Fatalf("repeat decline: want 410, got %d", decl2.Response.StatusCode())
	}
}

func TestPasswordResetHandlerDisabledUser409(t *testing.T) {
	store := newFakeInvitationStore()
	oldHash := "$2a$10$disabledhash"
	user := &tables.TableUser{
		ID: "u-disabled-reset", Email: "disabled@example.com", DisplayName: "Disabled",
		PasswordHash: &oldHash, Status: tables.UserStatusDisabled, Role: tables.UserRoleMember,
	}
	store.seedUser(user)
	store.seedInvitation(usablePasswordReset("tok-reset-disabled", user.Email))
	h := NewPasswordResetHandler(store)
	ctx := acceptCtx("tok-reset-disabled", map[string]any{"password": "StrongPassword1!"})
	h.acceptPasswordReset(ctx)
	if ctx.Response.StatusCode() != fasthttp.StatusConflict {
		t.Fatalf("want 409, got %d (body=%s)", ctx.Response.StatusCode(), ctx.Response.Body())
	}
	got := store.userByID(user.ID)
	if got.Status != tables.UserStatusDisabled || got.PasswordHash == nil || *got.PasswordHash != oldHash {
		t.Fatalf("disabled user must not be activated or overwritten: %+v", got)
	}
	if inv := store.invitationByToken("tok-reset-disabled"); inv == nil || inv.Status != tables.InvitationStatusPending {
		t.Fatalf("invitation must stay pending")
	}
}
