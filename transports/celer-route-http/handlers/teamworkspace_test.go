package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/pin-gou/celer-route/core/schemas"
	"github.com/pin-gou/celer-route/framework/configstore"
	"github.com/pin-gou/celer-route/framework/configstore/tables"
	"github.com/valyala/fasthttp"
)

func teamWorkspaceCtx(userID, teamID, method, uri, body string) *fasthttp.RequestCtx {
	var req fasthttp.Request
	req.Header.SetMethod(method)
	req.SetRequestURI(uri)
	if body != "" {
		req.SetBodyString(body)
		req.Header.SetContentType("application/json")
	}
	ctx := &fasthttp.RequestCtx{}
	ctx.Init(&req, &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 12345}, nil)
	if userID != "" {
		ctx.SetUserValue(schemas.BifrostContextKeyMemberUserID, userID)
	}
	if teamID != "" {
		ctx.SetUserValue("team_id", teamID)
	}
	return ctx
}

func seedTeamWorkspaceFixture(t *testing.T) (configstore.ConfigStore, *TeamWorkspaceHandler) {
	t.Helper()
	SetLogger(&mockLogger{})
	store := newTestConfigStore(t)
	ctx := context.Background()
	now := time.Now().UTC().Add(-time.Hour)
	for _, u := range []*tables.TableUser{
		{ID: "u-owner", Email: "owner@example.com", DisplayName: "Owner", Status: tables.UserStatusActive, Role: tables.UserRoleMember, CreatedAt: now, UpdatedAt: now},
		{ID: "u-admin", Email: "admin@example.com", DisplayName: "Admin", Status: tables.UserStatusActive, Role: tables.UserRoleMember, CreatedAt: now, UpdatedAt: now},
		{ID: "u-member", Email: "member@example.com", DisplayName: "Member", Status: tables.UserStatusActive, Role: tables.UserRoleMember, CreatedAt: now, UpdatedAt: now},
		{ID: "u-other", Email: "other@example.com", DisplayName: "Other", Status: tables.UserStatusActive, Role: tables.UserRoleMember, CreatedAt: now, UpdatedAt: now},
		{ID: "u-new", Email: "new@example.com", DisplayName: "New", Status: tables.UserStatusActive, Role: tables.UserRoleMember, CreatedAt: now, UpdatedAt: now},
	} {
		if err := store.CreateUser(ctx, u); err != nil {
			t.Fatalf("create user %s: %v", u.ID, err)
		}
	}
	for _, team := range []*tables.TableTeam{
		{ID: "team-a", Name: "Team A", CreatedAt: now, UpdatedAt: now},
		{ID: "team-b", Name: "Team B", CreatedAt: now, UpdatedAt: now},
		{ID: "team-solo", Name: "Solo Team", CreatedAt: now, UpdatedAt: now},
	} {
		if err := store.CreateTeam(ctx, team); err != nil {
			t.Fatalf("create team %s: %v", team.ID, err)
		}
	}
	members := []*tables.TableTeamMember{
		{ID: "m-1", TeamID: "team-a", UserID: "u-owner", RoleInTeam: tables.TeamMemberRoleOwner, Status: tables.TeamMemberStatusActive, JoinedAt: now, CreatedAt: now, UpdatedAt: now},
		{ID: "m-2", TeamID: "team-a", UserID: "u-admin", RoleInTeam: tables.TeamMemberRoleAdmin, Status: tables.TeamMemberStatusActive, JoinedAt: now, CreatedAt: now, UpdatedAt: now},
		{ID: "m-3", TeamID: "team-a", UserID: "u-member", RoleInTeam: tables.TeamMemberRoleMember, Status: tables.TeamMemberStatusActive, JoinedAt: now, CreatedAt: now, UpdatedAt: now},
		{ID: "m-4", TeamID: "team-b", UserID: "u-other", RoleInTeam: tables.TeamMemberRoleOwner, Status: tables.TeamMemberStatusActive, JoinedAt: now, CreatedAt: now, UpdatedAt: now},
		{ID: "m-5", TeamID: "team-solo", UserID: "u-owner", RoleInTeam: tables.TeamMemberRoleOwner, Status: tables.TeamMemberStatusActive, JoinedAt: now, CreatedAt: now, UpdatedAt: now},
	}
	for _, m := range members {
		if err := store.CreateTeamMember(ctx, m); err != nil {
			t.Fatalf("create membership %s: %v", m.ID, err)
		}
	}
	return store, NewTeamWorkspaceHandler(store, nil)
}

func TestTeamWorkspaceAuthorizationMatrix(t *testing.T) {
	_, h := seedTeamWorkspaceFixture(t)

	cases := []struct {
		name       string
		userID     string
		teamID     string
		wantStatus int
	}{
		{"owner overview", "u-owner", "team-a", fasthttp.StatusOK},
		{"admin overview", "u-admin", "team-a", fasthttp.StatusOK},
		{"member overview forbidden", "u-member", "team-a", fasthttp.StatusForbidden},
		{"non-member overview folded 404", "u-new", "team-a", fasthttp.StatusNotFound},
		{"cross-team owner folded 404", "u-other", "team-a", fasthttp.StatusNotFound},
		{"unknown team folded 404", "u-owner", "team-missing", fasthttp.StatusNotFound},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctx := teamWorkspaceCtx(tc.userID, tc.teamID, fasthttp.MethodGet, "/api/member/teams/"+tc.teamID+"/overview", "")
			h.overview(ctx)
			if ctx.Response.StatusCode() != tc.wantStatus {
				t.Fatalf("overview: want %d, got %d (body=%s)", tc.wantStatus, ctx.Response.StatusCode(), ctx.Response.Body())
			}
		})
	}

	// Member attempting a write gets 403; non-member/cross-team gets 404.
	ctx := teamWorkspaceCtx("u-member", "team-a", fasthttp.MethodPut, "/api/member/teams/team-a/members/u-new", `{"role_in_team":"admin"}`)
	ctx.SetUserValue("user_id", "u-new")
	ctx.SetUserValue("req_id", "")
	h.updateMemberRole(ctx)
	if ctx.Response.StatusCode() != fasthttp.StatusForbidden {
		t.Fatalf("member role write: want 403, got %d", ctx.Response.StatusCode())
	}

	ctx = teamWorkspaceCtx("u-other", "team-a", fasthttp.MethodPut, "/api/member/teams/team-a/members/u-member", `{"role_in_team":"admin"}`)
	ctx.SetUserValue("user_id", "u-member")
	h.updateMemberRole(ctx)
	if ctx.Response.StatusCode() != fasthttp.StatusNotFound {
		t.Fatalf("cross-team role write: want 404, got %d", ctx.Response.StatusCode())
	}

	// Missing session is 401.
	ctx = teamWorkspaceCtx("", "team-a", fasthttp.MethodGet, "/api/member/teams/team-a/overview", "")
	h.overview(ctx)
	if ctx.Response.StatusCode() != fasthttp.StatusUnauthorized {
		t.Fatalf("missing session: want 401, got %d", ctx.Response.StatusCode())
	}
}

func TestTeamWorkspaceRoleRestrictionsAndLastOwnerGuard(t *testing.T) {
	store, h := seedTeamWorkspaceFixture(t)
	ctx := context.Background()

	// Team admin may change member -> admin, but cannot touch owners or grant owner.
	roleCtx := teamWorkspaceCtx("u-admin", "team-a", fasthttp.MethodPut, "/api/member/teams/team-a/members/u-member", `{"role_in_team":"admin"}`)
	roleCtx.SetUserValue("user_id", "u-member")
	h.updateMemberRole(roleCtx)
	if roleCtx.Response.StatusCode() != fasthttp.StatusOK {
		t.Fatalf("admin promote member->admin: want 200, got %d (body=%s)", roleCtx.Response.StatusCode(), roleCtx.Response.Body())
	}
	roleCtx = teamWorkspaceCtx("u-admin", "team-a", fasthttp.MethodPut, "/api/member/teams/team-a/members/u-member", `{"role_in_team":"owner"}`)
	roleCtx.SetUserValue("user_id", "u-member")
	h.updateMemberRole(roleCtx)
	if roleCtx.Response.StatusCode() != fasthttp.StatusForbidden {
		t.Fatalf("admin grant owner: want 403, got %d", roleCtx.Response.StatusCode())
	}
	roleCtx = teamWorkspaceCtx("u-admin", "team-a", fasthttp.MethodPut, "/api/member/teams/team-a/members/u-owner", `{"role_in_team":"member"}`)
	roleCtx.SetUserValue("user_id", "u-owner")
	h.updateMemberRole(roleCtx)
	if roleCtx.Response.StatusCode() != fasthttp.StatusForbidden {
		t.Fatalf("admin modify owner: want 403, got %d", roleCtx.Response.StatusCode())
	}

	// Owner can change roles (including granting owner).
	roleCtx = teamWorkspaceCtx("u-owner", "team-a", fasthttp.MethodPut, "/api/member/teams/team-a/members/u-member", `{"role_in_team":"owner"}`)
	roleCtx.SetUserValue("user_id", "u-member")
	h.updateMemberRole(roleCtx)
	if roleCtx.Response.StatusCode() != fasthttp.StatusOK {
		t.Fatalf("owner grant owner: want 200, got %d (body=%s)", roleCtx.Response.StatusCode(), roleCtx.Response.Body())
	}
	// Invariant: request body user_id cannot override path target / session actor.
	if m, _ := store.GetTeamMembership(ctx, "team-a", "u-admin"); m == nil || m.RoleInTeam != tables.TeamMemberRoleAdmin {
		t.Fatalf("unexpected admin membership after owner action: %+v", m)
	}

	// Last active owner cannot be demoted on solo team (u-owner is sole owner there).
	soloCtx := teamWorkspaceCtx("u-owner", "team-solo", fasthttp.MethodPut, "/api/member/teams/team-solo/members/u-owner", `{"role_in_team":"member","user_id":"u-other"}`)
	soloCtx.SetUserValue("user_id", "u-owner")
	h.updateMemberRole(soloCtx)
	if soloCtx.Response.StatusCode() != fasthttp.StatusConflict {
		t.Fatalf("last owner demote: want 409, got %d (body=%s)", soloCtx.Response.StatusCode(), soloCtx.Response.Body())
	}
	if m, _ := store.GetTeamMembership(ctx, "team-solo", "u-owner"); m == nil || m.RoleInTeam != tables.TeamMemberRoleOwner {
		t.Fatalf("last owner role must remain owner")
	}

	// Last active owner cannot be removed.
	removeCtx := teamWorkspaceCtx("u-owner", "team-solo", fasthttp.MethodDelete, "/api/member/teams/team-solo/members/u-owner", "")
	removeCtx.SetUserValue("user_id", "u-owner")
	h.removeMember(removeCtx)
	if removeCtx.Response.StatusCode() != fasthttp.StatusConflict {
		t.Fatalf("last owner remove: want 409, got %d (body=%s)", removeCtx.Response.StatusCode(), removeCtx.Response.Body())
	}
	// Team admin can only remove regular members, not admins/owners.
	removeCtx = teamWorkspaceCtx("u-admin", "team-a", fasthttp.MethodDelete, "/api/member/teams/team-a/members/u-owner", "")
	removeCtx.SetUserValue("user_id", "u-owner")
	h.removeMember(removeCtx)
	if removeCtx.Response.StatusCode() != fasthttp.StatusForbidden {
		t.Fatalf("admin remove owner: want 403, got %d", removeCtx.Response.StatusCode())
	}
}

func TestTeamWorkspaceInvitationIsolationAndAudit(t *testing.T) {
	store, h := seedTeamWorkspaceFixture(t)
	ctx := context.Background()

	createCtx := teamWorkspaceCtx("u-owner", "team-a", fasthttp.MethodPost, "/api/member/teams/team-a/invitations", `{"email":"invitee@example.com","role":"member"}`)
	h.createInvitation(createCtx)
	if createCtx.Response.StatusCode() != fasthttp.StatusCreated {
		t.Fatalf("create invitation: want 201, got %d (body=%s)", createCtx.Response.StatusCode(), createCtx.Response.Body())
	}
	var createResp struct {
		Invitation map[string]any `json:"invitation"`
		Token      string         `json:"token"`
	}
	if err := json.Unmarshal(createCtx.Response.Body(), &createResp); err != nil {
		t.Fatalf("decode create response: %v", err)
	}
	invID, _ := createResp.Invitation["id"].(string)
	if invID == "" || createResp.Token == "" {
		t.Fatalf("unexpected create response: %s", createCtx.Response.Body())
	}

	// Team admin cannot invite owner.
	adminInvite := teamWorkspaceCtx("u-admin", "team-a", fasthttp.MethodPost, "/api/member/teams/team-a/invitations", `{"email":"x@example.com","role":"owner"}`)
	h.createInvitation(adminInvite)
	if adminInvite.Response.StatusCode() != fasthttp.StatusForbidden {
		t.Fatalf("admin invite owner: want 403, got %d", adminInvite.Response.StatusCode())
	}

	// Team B cannot see, resend, or revoke team A's invitation.
	listB := teamWorkspaceCtx("u-other", "team-b", fasthttp.MethodGet, "/api/member/teams/team-b/invitations", "")
	h.listInvitations(listB)
	if listB.Response.StatusCode() != fasthttp.StatusOK {
		t.Fatalf("list team B invitations: want 200, got %d", listB.Response.StatusCode())
	}
	var listResp struct {
		Invitations []map[string]any `json:"invitations"`
	}
	if err := json.Unmarshal(listB.Response.Body(), &listResp); err != nil {
		t.Fatalf("decode list: %v", err)
	}
	if len(listResp.Invitations) != 0 {
		t.Fatalf("team B must not see team A invitations: %v", listResp.Invitations)
	}
	resendB := teamWorkspaceCtx("u-other", "team-b", fasthttp.MethodPost, "/api/member/teams/team-b/invitations/"+invID+"/resend", "")
	resendB.SetUserValue("inv_id", invID)
	h.resendInvitation(resendB)
	if resendB.Response.StatusCode() != fasthttp.StatusNotFound {
		t.Fatalf("cross-team resend: want 404, got %d", resendB.Response.StatusCode())
	}
	revokeB := teamWorkspaceCtx("u-other", "team-b", fasthttp.MethodPost, "/api/member/teams/team-b/invitations/"+invID+"/revoke", "")
	revokeB.SetUserValue("inv_id", invID)
	h.revokeInvitation(revokeB)
	if revokeB.Response.StatusCode() != fasthttp.StatusNotFound {
		t.Fatalf("cross-team revoke: want 404, got %d", revokeB.Response.StatusCode())
	}
	// Invitation is still pending in team A.
	inv, err := store.GetInvitationByID(ctx, invID)
	if err != nil || inv == nil || inv.TeamID != "team-a" || inv.Status != tables.InvitationStatusPending {
		t.Fatalf("invitation mutated across teams: %+v err=%v", inv, err)
	}

	// Team A owner can revoke and it is persisted + audited (no token in audit).
	revokeA := teamWorkspaceCtx("u-owner", "team-a", fasthttp.MethodPost, "/api/member/teams/team-a/invitations/"+invID+"/revoke", "")
	revokeA.SetUserValue("inv_id", invID)
	h.revokeInvitation(revokeA)
	if revokeA.Response.StatusCode() != fasthttp.StatusOK {
		t.Fatalf("owner revoke: want 200, got %d (body=%s)", revokeA.Response.StatusCode(), revokeA.Response.Body())
	}
	inv, _ = store.GetInvitationByID(ctx, invID)
	if inv == nil || inv.Status != tables.InvitationStatusRevoked {
		t.Fatalf("invitation should be revoked")
	}

	rows, total, err := store.ListAuditLogs(ctx, configstore.AuditLogQueryParams{TeamID: "team-a", Action: "invitation.revoke"})
	if err != nil {
		t.Fatalf("list audit logs: %v", err)
	}
	if total != 1 || len(rows) != 1 {
		t.Fatalf("expected one audit row for invitation.revoke, total=%d rows=%d", total, len(rows))
	}
	row := rows[0]
	if row.ActorType != tables.AuditActorTypeMember || row.ActorID != "u-owner" || row.TeamID == nil || *row.TeamID != "team-a" {
		t.Fatalf("unexpected audit actor/team: %+v", row)
	}
	if row.ActorEmail == nil || *row.ActorEmail != "owner@example.com" {
		t.Fatalf("audit actor email should be snapshotted, got %v", row.ActorEmail)
	}
	if row.AfterJSON != nil && strings.Contains(*row.AfterJSON, createResp.Token) {
		t.Fatalf("audit after_json must not contain invitation token")
	}
}

func TestTeamWorkspaceKeyRequestApproveAndExtendQuotaDenied(t *testing.T) {
	store, h := seedTeamWorkspaceFixture(t)
	ctx := context.Background()
	now := time.Now().UTC()

	// join_team request for u-new on team-a.
	join := &tables.TableKeyRequest{
		ID: "kr-join", UserID: "u-new", TeamID: "team-a", Kind: tables.KeyRequestKindJoinTeam,
		Purpose: "join", Status: tables.KeyRequestStatusPending, CreatedAt: now, UpdatedAt: now,
	}
	if err := store.CreateKeyRequest(ctx, join); err != nil {
		t.Fatalf("create join request: %v", err)
	}
	extend := &tables.TableKeyRequest{
		ID: "kr-extend", UserID: "u-member", TeamID: "team-a", Kind: tables.KeyRequestKindExtendQuota,
		Purpose: "more quota", Status: tables.KeyRequestStatusPending, CreatedAt: now, UpdatedAt: now,
	}
	if err := store.CreateKeyRequest(ctx, extend); err != nil {
		t.Fatalf("create extend request: %v", err)
	}

	// Team B list / approve cannot touch team A requests.
	listB := teamWorkspaceCtx("u-other", "team-b", fasthttp.MethodGet, "/api/member/teams/team-b/key-requests?status=pending", "")
	h.listKeyRequests(listB)
	if listB.Response.StatusCode() != fasthttp.StatusOK {
		t.Fatalf("list team B key requests: want 200, got %d", listB.Response.StatusCode())
	}
	var listResp struct {
		KeyRequests []map[string]any `json:"key_requests"`
	}
	_ = json.Unmarshal(listB.Response.Body(), &listResp)
	if len(listResp.KeyRequests) != 0 {
		t.Fatalf("team B must not see team A key requests: %v", listResp.KeyRequests)
	}
	crossApprove := teamWorkspaceCtx("u-other", "team-b", fasthttp.MethodPost, "/api/member/teams/team-b/key-requests/kr-join/approve", "")
	crossApprove.SetUserValue("req_id", "kr-join")
	h.approveKeyRequest(crossApprove)
	if crossApprove.Response.StatusCode() != fasthttp.StatusNotFound {
		t.Fatalf("cross-team approve: want 404, got %d", crossApprove.Response.StatusCode())
	}

	// Team owner cannot approve or reject extend_quota; request stays pending.
	for _, action := range []string{"approve", "reject"} {
		extCtx := teamWorkspaceCtx("u-owner", "team-a", fasthttp.MethodPost, "/api/member/teams/team-a/key-requests/kr-extend/"+action, `{"decision_note":"no"}`)
		extCtx.SetUserValue("req_id", "kr-extend")
		if action == "approve" {
			h.approveKeyRequest(extCtx)
		} else {
			h.rejectKeyRequest(extCtx)
		}
		if extCtx.Response.StatusCode() != fasthttp.StatusForbidden {
			t.Fatalf("%s extend_quota: want 403, got %d (body=%s)", action, extCtx.Response.StatusCode(), extCtx.Response.Body())
		}
		if !strings.Contains(strings.ToLower(string(extCtx.Response.Body())), "extend_quota") {
			t.Fatalf("%s extend_quota error should explain admin-only boundary: %s", action, extCtx.Response.Body())
		}
		got, _ := store.GetKeyRequestByID(ctx, "kr-extend")
		if got == nil || got.Status != tables.KeyRequestStatusPending {
			t.Fatalf("extend_quota must remain pending after forbidden %s", action)
		}
	}

	// Team owner approves join_team => membership created as active member.
	approve := teamWorkspaceCtx("u-admin", "team-a", fasthttp.MethodPost, "/api/member/teams/team-a/key-requests/kr-join/approve", "")
	approve.SetUserValue("req_id", "kr-join")
	h.approveKeyRequest(approve)
	if approve.Response.StatusCode() != fasthttp.StatusOK {
		t.Fatalf("approve join_team: want 200, got %d (body=%s)", approve.Response.StatusCode(), approve.Response.Body())
	}
	m, err := store.GetTeamMembership(ctx, "team-a", "u-new")
	if err != nil || m == nil || m.Status != tables.TeamMemberStatusActive || m.RoleInTeam != tables.TeamMemberRoleMember {
		t.Fatalf("join_team approval must create active member: %+v err=%v", m, err)
	}
	if issued, _ := store.GetKeyRequestByID(ctx, "kr-join"); issued == nil || issued.Status != tables.KeyRequestStatusApproved || issued.ApprovedByUserID == nil || *issued.ApprovedByUserID != "u-admin" {
		t.Fatalf("approved request should stamp member approver: %+v", issued)
	}
	if rows, total, err := store.ListAuditLogs(ctx, configstore.AuditLogQueryParams{Action: "key_request.approve", TeamID: "team-a"}); err != nil || total != 1 || len(rows) != 1 {
		t.Fatalf("expected key_request.approve audit row: total=%d err=%v", total, err)
	}

	// Team member cannot list/approve (403).
	memberCtx := teamWorkspaceCtx("u-member", "team-a", fasthttp.MethodGet, "/api/member/teams/team-a/key-requests", "")
	h.listKeyRequests(memberCtx)
	if memberCtx.Response.StatusCode() != fasthttp.StatusForbidden {
		t.Fatalf("member list key requests: want 403, got %d", memberCtx.Response.StatusCode())
	}
}

func TestTeamWorkspaceModelPolicyCRUD(t *testing.T) {
	store, h := seedTeamWorkspaceFixture(t)
	ctx := context.Background()

	putCtx := teamWorkspaceCtx("u-owner", "team-a", fasthttp.MethodPut, "/api/member/teams/team-a/model-policies/openai", `{"allowed_models":["gpt-4o"],"blacklisted_models":[]}`)
	putCtx.SetUserValue("provider", "openai")
	h.upsertModelPolicy(putCtx)
	if putCtx.Response.StatusCode() != fasthttp.StatusOK {
		t.Fatalf("owner upsert model policy: want 200, got %d (body=%s)", putCtx.Response.StatusCode(), putCtx.Response.Body())
	}
	row, err := store.GetTeamModelPolicy(ctx, "team-a", "openai")
	if err != nil || row == nil || len(row.AllowedModels) != 1 || row.AllowedModels[0] != "gpt-4o" {
		t.Fatalf("policy not persisted: %+v err=%v", row, err)
	}
	if rows, total, err := store.ListAuditLogs(ctx, configstore.AuditLogQueryParams{Action: "team_model_policy.upsert", TeamID: "team-a"}); err != nil || total != 1 || len(rows) != 1 {
		t.Fatalf("expected model policy audit row: total=%d err=%v", total, err)
	}

	// Member cannot write or read model policies (403).
	memberCtx := teamWorkspaceCtx("u-member", "team-a", fasthttp.MethodGet, "/api/member/teams/team-a/model-policies", "")
	h.listModelPolicies(memberCtx)
	if memberCtx.Response.StatusCode() != fasthttp.StatusForbidden {
		t.Fatalf("member list model policies: want 403, got %d", memberCtx.Response.StatusCode())
	}

	delCtx := teamWorkspaceCtx("u-admin", "team-a", fasthttp.MethodDelete, "/api/member/teams/team-a/model-policies/openai", "")
	delCtx.SetUserValue("provider", "openai")
	h.deleteModelPolicy(delCtx)
	if delCtx.Response.StatusCode() != fasthttp.StatusNoContent {
		t.Fatalf("admin delete model policy: want 204, got %d (body=%s)", delCtx.Response.StatusCode(), delCtx.Response.Body())
	}
	if row, _ := store.GetTeamModelPolicy(ctx, "team-a", "openai"); row != nil {
		t.Fatalf("policy should be deleted")
	}
}

func TestAuditSanitizationDropsSecretsAndTruncates(t *testing.T) {
	ctx := teamWorkspaceCtx("u-owner", "team-a", fasthttp.MethodPost, "/api/member/teams/team-a/invitations", "")
	ctx.Request.Header.Set("x-request-id", "req-test-123")
	row := buildAuditLogRow(ctx, nil, auditEvent{
		ActorType:  auditActorMember,
		ActorID:    "u-owner",
		Action:     "test.security",
		TargetType: "virtual_key",
		TargetID:   "vk-1",
		TeamID:     "team-a",
		Summary:    strings.Repeat("s", 1000),
		Before: map[string]any{
			"password":      "SENTINEL_PASSWORD",
			"token":         "SENTINEL_TOKEN",
			"value":         "SENTINEL_VK_VALUE",
			"provider_key":  "SENTINEL_PROVIDER_KEY",
			"api_key":       "SENTINEL_API_KEY",
			"password_hash": "SENTINEL_HASH",
			"secret":        "SENTINEL_SECRET",
			"role_in_team":  "member",
		},
		After: map[string]any{
			"is_active":       false,
			"disabled_reason": "offboarded",
			"token":           "SENTINEL_TOKEN_2",
		},
	})
	if row.RequestID == nil || *row.RequestID != "req-test-123" {
		t.Fatalf("request_id should come from x-request-id header, got %v", row.RequestID)
	}
	if row.IP == nil || *row.IP != "127.0.0.1" {
		t.Fatalf("ip should be remote peer IP, got %v", row.IP)
	}
	if len(row.Summary) != auditSummaryMaxLen {
		t.Fatalf("summary should truncate to %d, got %d", auditSummaryMaxLen, len(row.Summary))
	}
	if row.BeforeJSON == nil || row.AfterJSON == nil {
		t.Fatalf("expected sanitized before/after JSON")
	}
	joined := *row.BeforeJSON + *row.AfterJSON
	for _, sentinel := range []string{
		"SENTINEL_PASSWORD", "SENTINEL_TOKEN", "SENTINEL_VK_VALUE", "SENTINEL_PROVIDER_KEY",
		"SENTINEL_API_KEY", "SENTINEL_HASH", "SENTINEL_SECRET",
	} {
		if strings.Contains(joined, sentinel) {
			t.Fatalf("audit JSON leaked sentinel %q: %s", sentinel, joined)
		}
	}
	if !strings.Contains(*row.BeforeJSON, "role_in_team") || !strings.Contains(*row.AfterJSON, "is_active") {
		t.Fatalf("whitelisted fields should survive: before=%s after=%s", *row.BeforeJSON, *row.AfterJSON)
	}
}

func TestAuditLogsHandlerListFilterAndGet(t *testing.T) {
	store, h := seedTeamWorkspaceFixture(t)
	ctx := context.Background()
	if err := store.CreateAuditLog(ctx, &tables.TableAuditLog{
		ID: "audit-1", ActorType: tables.AuditActorTypeMember, ActorID: "u-owner",
		ActorEmail: strPtrForTest("owner@example.com"), Action: "invitation.create",
		TargetType: "invitation", TargetID: strPtrForTest("inv-1"), TeamID: strPtrForTest("team-a"),
		Summary: "created", CreatedAt: time.Now().UTC(),
	}); err != nil {
		t.Fatalf("seed audit: %v", err)
	}
	if err := store.CreateAuditLog(ctx, &tables.TableAuditLog{
		ID: "audit-2", ActorType: tables.AuditActorTypeAdmin, ActorID: "admin",
		Action: "virtual_key.rotate", TargetType: "virtual_key", TargetID: strPtrForTest("vk-1"),
		Summary: "rotated", CreatedAt: time.Now().UTC().Add(time.Minute),
	}); err != nil {
		t.Fatalf("seed audit 2: %v", err)
	}
	ah := NewAuditLogsHandler(store)

	listCtx := teamWorkspaceCtx("", "", fasthttp.MethodGet, "/api/audit-logs?action=invitation.create&team_id=team-a&limit=10", "")
	ah.list(listCtx)
	if listCtx.Response.StatusCode() != fasthttp.StatusOK {
		t.Fatalf("audit list: want 200, got %d (body=%s)", listCtx.Response.StatusCode(), listCtx.Response.Body())
	}
	var listResp struct {
		AuditLogs []map[string]any `json:"audit_logs"`
		Total     int64            `json:"total"`
		Limit     int              `json:"limit"`
		Offset    int              `json:"offset"`
	}
	if err := json.Unmarshal(listCtx.Response.Body(), &listResp); err != nil {
		t.Fatalf("decode audit list: %v", err)
	}
	if listResp.Total != 1 || len(listResp.AuditLogs) != 1 {
		t.Fatalf("filtered audit list unexpected: %+v", listResp)
	}
	if listResp.AuditLogs[0]["id"] != "audit-1" || listResp.AuditLogs[0]["actor_email"] != "owner@example.com" {
		t.Fatalf("unexpected audit row: %v", listResp.AuditLogs[0])
	}

	badCtx := teamWorkspaceCtx("", "", fasthttp.MethodGet, "/api/audit-logs?start_time=not-a-time", "")
	ah.list(badCtx)
	if badCtx.Response.StatusCode() != fasthttp.StatusBadRequest {
		t.Fatalf("invalid time filter: want 400, got %d", badCtx.Response.StatusCode())
	}

	getCtx := teamWorkspaceCtx("", "", fasthttp.MethodGet, "/api/audit-logs/audit-2", "")
	getCtx.SetUserValue("id", "audit-2")
	ah.get(getCtx)
	if getCtx.Response.StatusCode() != fasthttp.StatusOK {
		t.Fatalf("audit get: want 200, got %d", getCtx.Response.StatusCode())
	}
	getMissing := teamWorkspaceCtx("", "", fasthttp.MethodGet, "/api/audit-logs/missing", "")
	getMissing.SetUserValue("id", "missing")
	ah.get(getMissing)
	if getMissing.Response.StatusCode() != fasthttp.StatusNotFound {
		t.Fatalf("missing audit get: want 404, got %d", getMissing.Response.StatusCode())
	}
	_ = h
}

func strPtrForTest(v string) *string { return &v }

type failingAuditStore struct {
	configstore.ConfigStore
}

func (failingAuditStore) CreateAuditLog(context.Context, *tables.TableAuditLog) error {
	return errors.New("audit db unavailable")
}

func TestPersistAuditEventIsBestEffortAndToleratesMissingContext(t *testing.T) {
	prev := logger
	rec := &auditRecordingLogger{}
	SetLogger(rec)
	t.Cleanup(func() { SetLogger(prev) })

	// Missing request context / nil store must never panic.
	persistAuditEvent(nil, nil, auditEvent{Action: "test.noop", TargetType: "test"})
	row := buildAuditLogRow(nil, nil, auditEvent{Action: "test.noctx", TargetType: "test", Summary: "no ctx"})
	if row.RequestID != nil || row.IP != nil {
		t.Fatalf("nil ctx should leave request_id/ip empty, got req=%v ip=%v", row.RequestID, row.IP)
	}

	// Store write failure is logged as a warning and returned as a no-op.
	ctx := teamWorkspaceCtx("u-owner", "team-a", fasthttp.MethodPost, "/api/member/teams/team-a/invitations", "")
	persistAuditEvent(ctx, failingAuditStore{}, auditEvent{
		ActorType:  auditActorAdmin,
		ActorID:    "admin",
		Action:     "test.fail",
		TargetType: "test",
		Summary:    "should warn",
	})
	found := false
	for _, line := range rec.warns {
		if strings.Contains(line, "failed to persist audit event test.fail") {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected persist failure warning log, got %v", rec.warns)
	}
}
