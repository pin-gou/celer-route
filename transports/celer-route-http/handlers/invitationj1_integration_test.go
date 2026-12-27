package handlers

import (
	"context"
	"encoding/json"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/pin-gou/celer-route/framework/configstore"
	"github.com/pin-gou/celer-route/framework/configstore/tables"
	"github.com/pin-gou/celer-route/framework/encrypt"
	"github.com/valyala/fasthttp"
)

func invitationListCtx(teamID, rawQuery string) *fasthttp.RequestCtx {
	var req fasthttp.Request
	req.Header.SetMethod(fasthttp.MethodGet)
	uri := "/api/governance/teams/" + teamID + "/invitations"
	if rawQuery != "" {
		uri += "?" + rawQuery
	}
	req.SetRequestURI(uri)
	ctx := &fasthttp.RequestCtx{}
	ctx.Init(&req, &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 12345}, nil)
	ctx.SetUserValue("team_id", teamID)
	return ctx
}

func TestInvitationListEffectiveExpiredStatusAndFilter(t *testing.T) {
	SetLogger(&mockLogger{})
	store := newTestConfigStore(t)
	ctxBg := context.Background()
	now := time.Now().UTC()
	requireNoErr := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatalf("seed: %v", err)
		}
	}
	requireNoErr(store.CreateTeam(ctxBg, &tables.TableTeam{ID: "team-list", Name: "List Team", CreatedAt: now, UpdatedAt: now}))
	mk := func(email, status string, expires time.Time) {
		requireNoErr(store.CreateInvitation(ctxBg, &tables.TableInvitation{
			ID: uuid.NewString(), TeamID: "team-list", Email: email, Token: uuid.NewString(),
			Purpose: tables.InvitationPurposeTeamInvite, RoleInTeam: tables.TeamMemberRoleMember,
			Status: status, CreatedByUserID: "admin", ExpiresAt: expires,
			CreatedAt: now, UpdatedAt: now,
		}))
	}
	mk("future@example.com", tables.InvitationStatusPending, now.Add(time.Hour))
	mk("past@example.com", tables.InvitationStatusPending, now.Add(-time.Hour))
	mk("stored-expired@example.com", tables.InvitationStatusExpired, now.Add(-2*time.Hour))

	h := &InvitationHandler{store: store}

	// status=pending excludes past-expiry pending rows.
	pendingCtx := invitationListCtx("team-list", "status=pending")
	h.listInvitations(pendingCtx)
	if pendingCtx.Response.StatusCode() != fasthttp.StatusOK {
		t.Fatalf("pending list: want 200, got %d (body=%s)", pendingCtx.Response.StatusCode(), pendingCtx.Response.Body())
	}
	var pendingResp struct {
		Invitations []map[string]any `json:"invitations"`
		Total       int64            `json:"total"`
	}
	if err := json.Unmarshal(pendingCtx.Response.Body(), &pendingResp); err != nil {
		t.Fatalf("decode pending: %v", err)
	}
	if pendingResp.Total != 1 || len(pendingResp.Invitations) != 1 || pendingResp.Invitations[0]["status"] != "pending" {
		t.Fatalf("pending filter result unexpected: %+v", pendingResp)
	}

	// status=expired includes both past-expiry pending and stored expired.
	expiredCtx := invitationListCtx("team-list", "status=expired")
	h.listInvitations(expiredCtx)
	if expiredCtx.Response.StatusCode() != fasthttp.StatusOK {
		t.Fatalf("expired list: want 200, got %d (body=%s)", expiredCtx.Response.StatusCode(), expiredCtx.Response.Body())
	}
	var expiredResp struct {
		Invitations []map[string]any `json:"invitations"`
		Total       int64            `json:"total"`
	}
	if err := json.Unmarshal(expiredCtx.Response.Body(), &expiredResp); err != nil {
		t.Fatalf("decode expired: %v", err)
	}
	if expiredResp.Total != 2 || len(expiredResp.Invitations) != 2 {
		t.Fatalf("expired filter total/len got %d/%d, want 2/2", expiredResp.Total, len(expiredResp.Invitations))
	}
	for _, row := range expiredResp.Invitations {
		if row["status"] != "expired" {
			t.Fatalf("effective status must be expired, got %v", row["status"])
		}
	}
}

func TestInvitationAcceptCancelsPendingJoinRequestEndToEnd(t *testing.T) {
	SetLogger(&mockLogger{})
	store := newTestConfigStore(t)
	ctxBg := context.Background()
	now := time.Now().UTC()
	if err := store.CreateTeam(ctxBg, &tables.TableTeam{ID: "team-join", Name: "Join Team", CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatalf("create team: %v", err)
	}
	user := &tables.TableUser{
		ID: "u-joiner", Email: "joiner@example.com", DisplayName: "Joiner",
		Status: tables.UserStatusPending, Role: tables.UserRoleMember, CreatedAt: now, UpdatedAt: now,
	}
	if err := store.CreateUser(ctxBg, user); err != nil {
		t.Fatalf("create user: %v", err)
	}
	joinReq := &tables.TableKeyRequest{
		ID: "kr-join-1", UserID: user.ID, TeamID: "team-join",
		Kind: tables.KeyRequestKindJoinTeam, Purpose: "join", Status: tables.KeyRequestStatusPending,
		CreatedAt: now, UpdatedAt: now,
	}
	if err := store.CreateKeyRequest(ctxBg, joinReq); err != nil {
		t.Fatalf("create key request: %v", err)
	}
	inv := &tables.TableInvitation{
		ID: "inv-join-1", TeamID: "team-join", Email: user.Email, Token: "tok-join-accept",
		Purpose: tables.InvitationPurposeTeamInvite, RoleInTeam: tables.TeamMemberRoleMember,
		Status: tables.InvitationStatusPending, ExpiresAt: now.Add(tables.DefaultInvitationTTL),
		CreatedAt: now, UpdatedAt: now,
	}
	if err := store.CreateInvitation(ctxBg, inv); err != nil {
		t.Fatalf("create invitation: %v", err)
	}

	h := NewInvitationHandler(store, nil)
	ctx := teamWorkspaceCtx("", "", fasthttp.MethodPost, "/api/invitations/tok-join-accept/accept",
		`{"password":"StrongPassword1!"}`)
	ctx.SetUserValue("token", "tok-join-accept")
	h.acceptInvitation(ctx)
	if ctx.Response.StatusCode() != fasthttp.StatusCreated {
		t.Fatalf("accept: want 201, got %d (body=%s)", ctx.Response.StatusCode(), ctx.Response.Body())
	}
	gotReq, err := store.GetKeyRequestByID(ctxBg, joinReq.ID)
	if err != nil || gotReq == nil {
		t.Fatalf("load key request: %v %+v", err, gotReq)
	}
	if gotReq.Status != tables.KeyRequestStatusCancelled {
		t.Fatalf("pending join_team request must be cancelled, got %q", gotReq.Status)
	}
	// Approval queue no longer shows it as pending.
	rows, total, err := store.ListKeyRequests(ctxBg, tables.KeyRequestStatusPending, tables.KeyRequestKindJoinTeam, user.ID, "team-join", 10, 0)
	if err != nil {
		t.Fatalf("list pending: %v", err)
	}
	if total != 0 || len(rows) != 0 {
		t.Fatalf("cancelled join request must leave pending queue, total=%d rows=%d", total, len(rows))
	}
	auditRows, auditTotal, err := store.ListAuditLogs(ctxBg, configstore.AuditLogQueryParams{Action: "invitation.accept"})
	if err != nil || auditTotal == 0 {
		t.Fatalf("audit rows: %v total=%d", err, auditTotal)
	}
	if auditRows[0].AfterJSON == nil ||
		!strings.Contains(*auditRows[0].AfterJSON, `"cancelled_key_request_ids"`) ||
		!strings.Contains(*auditRows[0].AfterJSON, joinReq.ID) {
		t.Fatalf("audit after_json should record cancelled request id, got %v", auditRows[0].AfterJSON)
	}
}

func TestTeamWorkspaceCreateInvitationUnknownTeam404(t *testing.T) {
	store, h := seedTeamWorkspaceFixture(t)
	_ = store
	ctx := teamWorkspaceCtx("u-owner", "team-missing", fasthttp.MethodPost, "/api/member/teams/team-missing/invitations",
		`{"email":"new@example.com","role":"member"}`)
	h.createInvitation(ctx)
	if ctx.Response.StatusCode() != fasthttp.StatusNotFound {
		t.Fatalf("team workspace create invitation unknown team: want 404, got %d (body=%s)", ctx.Response.StatusCode(), ctx.Response.Body())
	}
	// Cross-team create is folded into the same 404.
	cross := teamWorkspaceCtx("u-other", "team-a", fasthttp.MethodPost, "/api/member/teams/team-a/invitations",
		`{"email":"new@example.com","role":"member"}`)
	h.createInvitation(cross)
	if cross.Response.StatusCode() != fasthttp.StatusNotFound {
		t.Fatalf("team workspace cross-team create invitation: want 404, got %d (body=%s)", cross.Response.StatusCode(), cross.Response.Body())
	}
}

func TestAcceptInvitationLastActiveOwnerGuardMapsTo409(t *testing.T) {
	store := newFakeInvitationStore()
	oldHash, _ := encrypt.Hash("Old-Password-1!")
	owner := &tables.TableUser{
		ID: "u-owner-inv", Email: "owner-inv@example.com", DisplayName: "Owner",
		Role: tables.UserRoleMember, Status: tables.UserStatusActive, PasswordHash: &oldHash,
	}
	store.seedUser(owner)
	store.seedMembership(activeMember("team-owner", owner.ID, tables.TeamMemberRoleOwner))
	inv := usableInvitation("tok-owner-demote", "team-owner", owner.Email)
	inv.RoleInTeam = tables.TeamMemberRoleMember
	store.seedInvitation(inv)

	h := &InvitationHandler{store: store}
	ctx := acceptCtx("tok-owner-demote", map[string]any{"current_password": "Old-Password-1!"})
	h.acceptInvitation(ctx)
	if ctx.Response.StatusCode() != fasthttp.StatusConflict {
		t.Fatalf("last owner invite demote: want 409, got %d (body=%s)", ctx.Response.StatusCode(), ctx.Response.Body())
	}
	member := store.membership("team-owner", owner.ID)
	if member == nil || member.RoleInTeam != tables.TeamMemberRoleOwner {
		t.Fatalf("last owner role must remain owner, got %+v", member)
	}
	if got := store.invitationByToken("tok-owner-demote"); got == nil || got.Status != tables.InvitationStatusPending {
		t.Fatalf("invitation must stay pending after guard rejection")
	}
}
