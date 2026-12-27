package handlers

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/pin-gou/celer-route/core/schemas"
	"github.com/pin-gou/celer-route/framework/configstore"
	"github.com/pin-gou/celer-route/framework/configstore/tables"
	"github.com/pin-gou/celer-route/framework/encrypt"
	"github.com/valyala/fasthttp"
)

const memberInboxOldPassword = "Old-Password-1!"

func memberInvitationRequestCtx(userID, invID, method, uri, body string) *fasthttp.RequestCtx {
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
	if invID != "" {
		ctx.SetUserValue("id", invID)
	}
	return ctx
}

func seedMemberInboxStore(t *testing.T) (configstore.ConfigStore, string) {
	t.Helper()
	SetLogger(&mockLogger{})
	store := newTestConfigStore(t)
	ctx := context.Background()
	now := time.Now().UTC()
	for _, team := range []*tables.TableTeam{
		{ID: "team-a", Name: "Alpha Team", CreatedAt: now, UpdatedAt: now},
		{ID: "team-b", Name: "Beta Team", CreatedAt: now, UpdatedAt: now},
		{ID: "team-c", Name: "Gamma Team", CreatedAt: now, UpdatedAt: now},
		{ID: "team-d", Name: "Delta Team", CreatedAt: now, UpdatedAt: now},
	} {
		if err := store.CreateTeam(ctx, team); err != nil {
			t.Fatalf("create team %s: %v", team.ID, err)
		}
	}
	oldHash, err := encrypt.Hash(memberInboxOldPassword)
	if err != nil {
		t.Fatalf("hash old password: %v", err)
	}
	users := []*tables.TableUser{
		{ID: "u-owner", Email: "owner@example.com", DisplayName: "Owner Name", Status: tables.UserStatusActive, Role: tables.UserRoleMember, CreatedAt: now, UpdatedAt: now},
		{ID: "u-admin", Email: "admin@example.com", DisplayName: "Admin Name", Status: tables.UserStatusActive, Role: tables.UserRoleMember, CreatedAt: now, UpdatedAt: now},
		{ID: "u-alice", Email: "Alice@Example.com", DisplayName: "Alice", Status: tables.UserStatusActive, Role: tables.UserRoleMember, PasswordHash: &oldHash, CreatedAt: now, UpdatedAt: now},
		{ID: "u-bob", Email: "bob@example.com", DisplayName: "Bob", Status: tables.UserStatusActive, Role: tables.UserRoleMember, CreatedAt: now, UpdatedAt: now},
		{ID: "u-disabled", Email: "disabled@example.com", DisplayName: "Disabled", Status: tables.UserStatusDisabled, Role: tables.UserRoleMember, CreatedAt: now, UpdatedAt: now},
	}
	for _, u := range users {
		if err := store.CreateUser(ctx, u); err != nil {
			t.Fatalf("create user %s: %v", u.ID, err)
		}
	}
	members := []*tables.TableTeamMember{
		{ID: "m-a-owner", TeamID: "team-a", UserID: "u-owner", RoleInTeam: tables.TeamMemberRoleOwner, Status: tables.TeamMemberStatusActive, JoinedAt: now, CreatedAt: now, UpdatedAt: now},
		{ID: "m-a-admin", TeamID: "team-a", UserID: "u-admin", RoleInTeam: tables.TeamMemberRoleAdmin, Status: tables.TeamMemberStatusActive, JoinedAt: now, CreatedAt: now, UpdatedAt: now},
		{ID: "m-a-alice", TeamID: "team-a", UserID: "u-alice", RoleInTeam: tables.TeamMemberRoleMember, Status: tables.TeamMemberStatusActive, JoinedAt: now, CreatedAt: now, UpdatedAt: now},
		// Alice is the sole active owner of team-b for the last-owner guard test.
		{ID: "m-b-alice", TeamID: "team-b", UserID: "u-alice", RoleInTeam: tables.TeamMemberRoleOwner, Status: tables.TeamMemberStatusActive, JoinedAt: now, CreatedAt: now, UpdatedAt: now},
	}
	for _, m := range members {
		if err := store.CreateTeamMember(ctx, m); err != nil {
			t.Fatalf("create membership %s: %v", m.ID, err)
		}
	}
	return store, oldHash
}

func seedMemberInboxInvitation(t *testing.T, store configstore.ConfigStore, inv *tables.TableInvitation) *tables.TableInvitation {
	t.Helper()
	now := time.Now().UTC()
	if inv.ID == "" {
		inv.ID = uuid.NewString()
	}
	if inv.Token == "" {
		inv.Token = uuid.NewString()
	}
	if inv.Purpose == "" {
		inv.Purpose = tables.InvitationPurposeTeamInvite
	}
	if inv.Purpose == tables.InvitationPurposeTeamInvite && inv.RoleInTeam == "" {
		inv.RoleInTeam = tables.TeamMemberRoleMember
	}
	if inv.Status == "" {
		inv.Status = tables.InvitationStatusPending
	}
	if inv.ExpiresAt.IsZero() {
		inv.ExpiresAt = now.Add(tables.DefaultInvitationTTL)
	}
	if inv.CreatedAt.IsZero() {
		inv.CreatedAt = now
	}
	if inv.UpdatedAt.IsZero() {
		inv.UpdatedAt = now
	}
	if err := store.CreateInvitation(context.Background(), inv); err != nil {
		t.Fatalf("create invitation %s: %v", inv.ID, err)
	}
	return inv
}

func findMemberNotification(store configstore.ConfigStore, userID, kind, targetID string) *tables.TableNotification {
	rows, _, err := store.ListNotifications(context.Background(), configstore.NotificationListParams{
		Audience: tables.NotificationAudienceUser,
		UserID:   userID,
		Kind:     kind,
		Limit:    200,
	})
	if err != nil {
		return nil
	}
	for i := range rows {
		row := rows[i]
		if targetID == "" || (row.TargetID != nil && *row.TargetID == targetID) {
			cp := row
			return &cp
		}
	}
	return nil
}

func countMemberNotifications(store configstore.ConfigStore, userID, kind string) int {
	rows, _, err := store.ListNotifications(context.Background(), configstore.NotificationListParams{
		Audience: tables.NotificationAudienceUser,
		UserID:   userID,
		Kind:     kind,
		Limit:    200,
	})
	if err != nil {
		return -1
	}
	return len(rows)
}

func TestMemberInvitationListOnlyOwnedTeamInvitesNoToken(t *testing.T) {
	store, _ := seedMemberInboxStore(t)
	now := time.Now().UTC()

	pendingInv := seedMemberInboxInvitation(t, store, &tables.TableInvitation{
		ID:              "inv-alice-pending",
		TeamID:          "team-a",
		Email:           "alice@example.com",
		Token:           "TOKEN-SENTINEL-PENDING",
		RoleInTeam:      tables.TeamMemberRoleAdmin,
		CreatedByUserID: "u-owner",
		ExpiresAt:       now.Add(2 * time.Hour),
		CreatedAt:       now.Add(-3 * time.Minute),
	})
	expiredPending := seedMemberInboxInvitation(t, store, &tables.TableInvitation{
		ID:              "inv-alice-expired-pending",
		TeamID:          "team-b",
		Email:           "ALICE@example.com",
		Token:           "TOKEN-SENTINEL-EXPIRED",
		RoleInTeam:      tables.TeamMemberRoleMember,
		CreatedByUserID: "admin-username",
		Status:          tables.InvitationStatusPending,
		ExpiresAt:       now.Add(-time.Hour),
		CreatedAt:       now.Add(-4 * time.Minute),
	})
	acceptedInv := seedMemberInboxInvitation(t, store, &tables.TableInvitation{
		ID:              "inv-alice-accepted",
		TeamID:          "team-c",
		Email:           "alice@example.com",
		Token:           "TOKEN-SENTINEL-ACCEPTED",
		RoleInTeam:      tables.TeamMemberRoleMember,
		Status:          tables.InvitationStatusAccepted,
		CreatedByUserID: "u-owner",
		CreatedAt:       now.Add(-5 * time.Minute),
	})
	declinedInv := seedMemberInboxInvitation(t, store, &tables.TableInvitation{
		ID:              "inv-alice-declined",
		TeamID:          "team-d",
		Email:           "alice@example.com",
		Token:           "TOKEN-SENTINEL-DECLINED",
		RoleInTeam:      tables.TeamMemberRoleMember,
		Status:          tables.InvitationStatusDeclined,
		CreatedByUserID: "u-owner",
		CreatedAt:       now.Add(-6 * time.Minute),
	})
	missingTeamInv := seedMemberInboxInvitation(t, store, &tables.TableInvitation{
		ID:              "inv-alice-missing-team",
		TeamID:          "team-missing",
		Email:           "alice@example.com",
		Token:           "TOKEN-SENTINEL-MISSING",
		RoleInTeam:      tables.TeamMemberRoleMember,
		Status:          tables.InvitationStatusRevoked,
		CreatedByUserID: "mystery-creator",
		CreatedAt:       now.Add(-7 * time.Minute),
	})
	// Other user's invitation must never be visible to Alice.
	seedMemberInboxInvitation(t, store, &tables.TableInvitation{
		ID:              "inv-bob",
		TeamID:          "team-a",
		Email:           "bob@example.com",
		Token:           "TOKEN-SENTINEL-BOB",
		RoleInTeam:      tables.TeamMemberRoleMember,
		CreatedByUserID: "u-owner",
		ExpiresAt:       now.Add(2 * time.Hour),
	})
	// Password-reset row with Alice's email must never appear in the team inbox.
	seedMemberInboxInvitation(t, store, &tables.TableInvitation{
		ID:              "inv-alice-reset",
		TeamID:          "",
		Email:           "alice@example.com",
		Token:           "TOKEN-SENTINEL-RESET",
		Purpose:         tables.InvitationPurposePasswordReset,
		RoleInTeam:      "",
		CreatedByUserID: "admin-username",
		ExpiresAt:       now.Add(2 * time.Hour),
	})

	// Configure admin username + a secret password sentinel to prove the
	// inviter resolution returns only the username, never admin credentials.
	if err := store.UpdateAuthConfig(context.Background(), &configstore.AuthConfig{
		AdminUserName: &schemas.SecretVar{Val: "admin-username"},
		AdminPassword: &schemas.SecretVar{Val: "ADMIN-PASSWORD-SENTINEL"},
		IsEnabled:     true,
	}); err != nil {
		t.Fatalf("update auth config: %v", err)
	}

	h := NewInvitationHandler(store, nil)
	ctx := memberInvitationRequestCtx("u-alice", "", fasthttp.MethodGet, "/api/member/invitations", "")
	h.memberListInvitations(ctx)
	if ctx.Response.StatusCode() != fasthttp.StatusOK {
		t.Fatalf("list default: want 200, got %d (body=%s)", ctx.Response.StatusCode(), ctx.Response.Body())
	}
	body := string(ctx.Response.Body())
	var resp struct {
		Invitations  []map[string]any `json:"invitations"`
		Total        int64            `json:"total"`
		PendingCount int64            `json:"pending_count"`
		Limit        int              `json:"limit"`
		Offset       int              `json:"offset"`
	}
	if err := json.Unmarshal(ctx.Response.Body(), &resp); err != nil {
		t.Fatalf("decode list: %v (body=%s)", err, body)
	}
	if resp.Total != 1 || resp.PendingCount != 1 || len(resp.Invitations) != 1 {
		t.Fatalf("default pending list unexpected: %+v", resp)
	}
	row := resp.Invitations[0]
	if row["id"] != pendingInv.ID || row["team_id"] != "team-a" || row["team_name"] != "Alpha Team" {
		t.Fatalf("pending row identity mismatch: %+v", row)
	}
	if row["role_in_team"] != tables.TeamMemberRoleAdmin || row["status"] != tables.InvitationStatusPending {
		t.Fatalf("pending row role/status mismatch: %+v", row)
	}
	if row["actionable"] != true || row["can_accept"] != true || row["can_decline"] != true {
		t.Fatalf("pending row must be actionable: %+v", row)
	}
	if _, ok := row["created_at"]; !ok {
		t.Fatalf("created_at missing: %+v", row)
	}
	if _, ok := row["expires_at"]; !ok {
		t.Fatalf("expires_at missing: %+v", row)
	}
	inviter, _ := row["inviter"].(map[string]any)
	if inviter == nil || inviter["display_name"] != "Owner Name" || inviter["kind"] != "member" {
		t.Fatalf("inviter projection mismatch: %+v", row["inviter"])
	}
	for _, forbidden := range []string{"token", "link", "email", "created_by_user_id"} {
		if _, exists := row[forbidden]; exists {
			t.Fatalf("member inbox projection must not expose %q: %+v", forbidden, row)
		}
	}
	for _, sentinel := range []string{
		"TOKEN-SENTINEL-PENDING", "TOKEN-SENTINEL-EXPIRED", "TOKEN-SENTINEL-ACCEPTED",
		"TOKEN-SENTINEL-DECLINED", "TOKEN-SENTINEL-MISSING", "TOKEN-SENTINEL-BOB",
		"TOKEN-SENTINEL-RESET", "ADMIN-PASSWORD-SENTINEL", "inv-bob", "inv-alice-reset",
	} {
		if strings.Contains(body, sentinel) {
			t.Fatalf("default list leaked sentinel %q: %s", sentinel, body)
		}
	}

	// Effective expired pending rows surface as status=expired and are not
	// actionable; pending_count still reflects usable pending rows only.
	expCtx := memberInvitationRequestCtx("u-alice", "", fasthttp.MethodGet, "/api/member/invitations?status=expired", "")
	h.memberListInvitations(expCtx)
	if expCtx.Response.StatusCode() != fasthttp.StatusOK {
		t.Fatalf("expired list: want 200, got %d (body=%s)", expCtx.Response.StatusCode(), expCtx.Response.Body())
	}
	if err := json.Unmarshal(expCtx.Response.Body(), &resp); err != nil {
		t.Fatalf("decode expired list: %v", err)
	}
	if resp.Total != 1 || resp.PendingCount != 1 || len(resp.Invitations) != 1 {
		t.Fatalf("expired list counts unexpected: %+v", resp)
	}
	if resp.Invitations[0]["id"] != expiredPending.ID || resp.Invitations[0]["status"] != tables.InvitationStatusExpired {
		t.Fatalf("expired row mismatch: %+v", resp.Invitations[0])
	}
	if resp.Invitations[0]["actionable"] != false {
		t.Fatalf("expired pending row must not be actionable: %+v", resp.Invitations[0])
	}
	expInviter, _ := resp.Invitations[0]["inviter"].(map[string]any)
	if expInviter == nil || expInviter["display_name"] != "admin-username" || expInviter["kind"] != "admin" {
		t.Fatalf("admin inviter projection mismatch: %+v", expInviter)
	}
	if strings.Contains(string(expCtx.Response.Body()), "ADMIN-PASSWORD-SENTINEL") {
		t.Fatalf("admin password sentinel leaked into list response")
	}

	// status=all returns every team_invite row for Alice, including terminal
	// and missing-team rows, but never Bob's or the password-reset row.
	allCtx := memberInvitationRequestCtx("u-alice", "", fasthttp.MethodGet, "/api/member/invitations?status=all", "")
	h.memberListInvitations(allCtx)
	if allCtx.Response.StatusCode() != fasthttp.StatusOK {
		t.Fatalf("all list: want 200, got %d (body=%s)", allCtx.Response.StatusCode(), allCtx.Response.Body())
	}
	if err := json.Unmarshal(allCtx.Response.Body(), &resp); err != nil {
		t.Fatalf("decode all list: %v", err)
	}
	if resp.Total != 5 || resp.PendingCount != 1 || len(resp.Invitations) != 5 {
		t.Fatalf("all list counts unexpected: %+v", resp)
	}
	seenIDs := map[string]map[string]any{}
	for _, item := range resp.Invitations {
		seenIDs[item["id"].(string)] = item
	}
	for _, id := range []string{pendingInv.ID, expiredPending.ID, acceptedInv.ID, declinedInv.ID, missingTeamInv.ID} {
		if _, ok := seenIDs[id]; !ok {
			t.Fatalf("all list missing owned invitation %s", id)
		}
	}
	if _, ok := seenIDs["inv-bob"]; ok {
		t.Fatalf("all list leaked Bob's invitation")
	}
	if _, ok := seenIDs["inv-alice-reset"]; ok {
		t.Fatalf("all list leaked password-reset invitation")
	}
	missingRow := seenIDs[missingTeamInv.ID]
	if missingRow["team_name"] != "" {
		t.Fatalf("missing team must degrade to empty team_name, got %v", missingRow["team_name"])
	}
	unknownInviter, _ := missingRow["inviter"].(map[string]any)
	if unknownInviter == nil || unknownInviter["display_name"] != "" || unknownInviter["kind"] != "unknown" {
		t.Fatalf("unresolvable inviter must degrade safely, got %+v", missingRow["inviter"])
	}

	// Pagination bounds.
	pageCtx := memberInvitationRequestCtx("u-alice", "", fasthttp.MethodGet, "/api/member/invitations?status=all&limit=2&offset=0", "")
	h.memberListInvitations(pageCtx)
	if err := json.Unmarshal(pageCtx.Response.Body(), &resp); err != nil {
		t.Fatalf("decode paginated list: %v", err)
	}
	if resp.Total != 5 || len(resp.Invitations) != 2 || resp.Limit != 2 || resp.Offset != 0 {
		t.Fatalf("pagination mismatch: total=%d len=%d limit=%d offset=%d", resp.Total, len(resp.Invitations), resp.Limit, resp.Offset)
	}

	// Invalid status filter -> 400.
	badCtx := memberInvitationRequestCtx("u-alice", "", fasthttp.MethodGet, "/api/member/invitations?status=bogus", "")
	h.memberListInvitations(badCtx)
	if badCtx.Response.StatusCode() != fasthttp.StatusBadRequest {
		t.Fatalf("invalid status: want 400, got %d", badCtx.Response.StatusCode())
	}

	// Missing session -> 401.
	anonCtx := memberInvitationRequestCtx("", "", fasthttp.MethodGet, "/api/member/invitations", "")
	h.memberListInvitations(anonCtx)
	if anonCtx.Response.StatusCode() != fasthttp.StatusUnauthorized {
		t.Fatalf("anonymous list: want 401, got %d", anonCtx.Response.StatusCode())
	}

	// Disabled session user -> 401 even when bypassing middleware.
	disabledCtx := memberInvitationRequestCtx("u-disabled", "", fasthttp.MethodGet, "/api/member/invitations", "")
	h.memberListInvitations(disabledCtx)
	if disabledCtx.Response.StatusCode() != fasthttp.StatusUnauthorized {
		t.Fatalf("disabled list: want 401, got %d", disabledCtx.Response.StatusCode())
	}
}

func TestMemberInvitationAcceptActiveAccountPreservesPasswordSessionAndReacts(t *testing.T) {
	store, oldHash := seedMemberInboxStore(t)
	ctxBg := context.Background()
	now := time.Now().UTC()

	aliceID := "u-alice"
	sessionRandom := "alice-member-session-random"
	if err := store.CreateSession(ctxBg, &tables.SessionsTable{
		Token:     sessionRandom,
		ExpiresAt: now.Add(time.Hour),
		CreatedAt: now,
		UpdatedAt: now,
		Kind:      tables.SessionKindMember,
		UserID:    &aliceID,
	}); err != nil {
		t.Fatalf("seed session: %v", err)
	}
	inv := seedMemberInboxInvitation(t, store, &tables.TableInvitation{
		ID:              "inv-accept-upgrade",
		TeamID:          "team-a",
		Email:           "alice@example.com",
		Token:           "ACCEPT-TOKEN-SENTINEL",
		RoleInTeam:      tables.TeamMemberRoleAdmin,
		CreatedByUserID: "u-owner",
	})
	joinReq := &tables.TableKeyRequest{
		ID: "kr-inbox-join", UserID: "u-alice", TeamID: "team-a",
		Kind: tables.KeyRequestKindJoinTeam, Purpose: "join", Status: tables.KeyRequestStatusPending,
		CreatedAt: now, UpdatedAt: now,
	}
	if err := store.CreateKeyRequest(ctxBg, joinReq); err != nil {
		t.Fatalf("seed join request: %v", err)
	}

	rec := &recordingGovernanceManager{}
	h := NewInvitationHandler(store, rec)
	ctx := memberInvitationRequestCtx("u-alice", inv.ID, fasthttp.MethodPost, "/api/member/invitations/"+inv.ID+"/accept", "")
	h.memberAcceptInvitation(ctx)
	if ctx.Response.StatusCode() != fasthttp.StatusCreated {
		t.Fatalf("member accept: want 201, got %d (body=%s)", ctx.Response.StatusCode(), ctx.Response.Body())
	}
	var resp map[string]any
	if err := json.Unmarshal(ctx.Response.Body(), &resp); err != nil {
		t.Fatalf("decode accept response: %v (body=%s)", err, ctx.Response.Body())
	}
	if resp["accepted_via"] != "member_session" || resp["existing_account"] != true {
		t.Fatalf("accept response mismatch: %+v", resp)
	}
	if resp["team_id"] != "team-a" || resp["team_name"] != "Alpha Team" || resp["role_in_team"] != tables.TeamMemberRoleAdmin {
		t.Fatalf("accept response team/role mismatch: %+v", resp)
	}
	if strings.Contains(string(ctx.Response.Body()), inv.Token) {
		t.Fatalf("accept response leaked invitation token")
	}

	u, err := store.GetUserByID(ctxBg, aliceID)
	if err != nil || u == nil || u.PasswordHash == nil || *u.PasswordHash != oldHash {
		t.Fatalf("active account password hash must remain unchanged: %+v err=%v", u, err)
	}
	if strings.Contains(strings.ToLower(string(ctx.Response.Body())), strings.ToLower(memberInboxOldPassword)) {
		t.Fatalf("accept response leaked password")
	}
	sess, err := store.GetSession(ctxBg, sessionRandom)
	if err != nil || sess == nil || sess.ExpiresAt.Before(now) {
		t.Fatalf("existing member session must remain valid: %+v err=%v", sess, err)
	}
	member, err := store.GetTeamMembership(ctxBg, "team-a", aliceID)
	if err != nil || member == nil || member.Status != tables.TeamMemberStatusActive || member.RoleInTeam != tables.TeamMemberRoleAdmin {
		t.Fatalf("membership role must be upgraded to active admin: %+v err=%v", member, err)
	}
	req, err := store.GetKeyRequestByID(ctxBg, joinReq.ID)
	if err != nil || req == nil || req.Status != tables.KeyRequestStatusCancelled {
		t.Fatalf("pending join_team request must be cancelled: %+v err=%v", req, err)
	}
	if len(rec.quotaReloaded) != 1 || rec.quotaReloaded[0] != "team-a/u-alice" {
		t.Fatalf("ReloadTeamMemberQuota must be called, got %v", rec.quotaReloaded)
	}
	// Managers get invitation.accepted + auto-cancelled join request notices.
	for _, manager := range []string{"u-owner", "u-admin"} {
		acceptedNote := findMemberNotification(store, manager, notificationKindInvitationAccepted, inv.ID)
		if acceptedNote == nil {
			t.Fatalf("manager %s missing invitation.accepted notification", manager)
		}
		if acceptedNote.Link == nil || *acceptedNote.Link != "/member/teams/team-a" {
			t.Fatalf("manager %s accepted notification link unexpected: %+v", manager, acceptedNote.Link)
		}
		if findMemberNotification(store, manager, notificationKindKeyRequestCancelled, joinReq.ID) == nil {
			t.Fatalf("manager %s missing auto-cancelled join request notification", manager)
		}
	}

	auditRows, _, err := store.ListAuditLogs(ctxBg, configstore.AuditLogQueryParams{Action: "invitation.accept", TargetID: inv.ID})
	if err != nil || len(auditRows) == 0 {
		t.Fatalf("expected invitation.accept audit rows, err=%v rows=%d", err, len(auditRows))
	}
	foundOK := false
	for i := range auditRows {
		row := auditRows[i]
		if row.ActorType == tables.AuditActorTypeMember && row.ActorID == aliceID && row.TeamID != nil && *row.TeamID == "team-a" {
			foundOK = true
			joined := row.Summary
			if row.AfterJSON != nil {
				joined += " " + *row.AfterJSON
			}
			for _, want := range []string{`"accepted_via":"member_session"`, `"cancelled_key_request_ids"`, joinReq.ID} {
				if !strings.Contains(joined, want) {
					t.Fatalf("audit row missing %q: %s", want, joined)
				}
			}
			for _, sentinel := range []string{inv.Token, memberInboxOldPassword, "password", "ACCEPT-TOKEN-SENTINEL"} {
				if strings.Contains(joined, sentinel) {
					t.Fatalf("audit row leaked sentinel %q: %s", sentinel, joined)
				}
			}
		}
	}
	if !foundOK {
		t.Fatalf("invitation.accept success audit row with member actor missing: %+v", auditRows)
	}

	// Repeat accept is rejected explicitly (410) and creates no duplicate
	// notifications/memberships.
	acceptedBefore := countMemberNotifications(store, "u-owner", notificationKindInvitationAccepted)
	repeatCtx := memberInvitationRequestCtx("u-alice", inv.ID, fasthttp.MethodPost, "/api/member/invitations/"+inv.ID+"/accept", "")
	h.memberAcceptInvitation(repeatCtx)
	if repeatCtx.Response.StatusCode() != fasthttp.StatusGone {
		t.Fatalf("repeat accept: want 410, got %d (body=%s)", repeatCtx.Response.StatusCode(), repeatCtx.Response.Body())
	}
	if got := countMemberNotifications(store, "u-owner", notificationKindInvitationAccepted); got != acceptedBefore {
		t.Fatalf("repeat accept must not duplicate manager notifications: before=%d after=%d", acceptedBefore, got)
	}
}

func TestMemberInvitationAcceptLastActiveOwnerGuard409(t *testing.T) {
	store, _ := seedMemberInboxStore(t)
	inv := seedMemberInboxInvitation(t, store, &tables.TableInvitation{
		ID:              "inv-demote-sole-owner",
		TeamID:          "team-b",
		Email:           "alice@example.com",
		Token:           "OWNER-GUARD-TOKEN-SENTINEL",
		RoleInTeam:      tables.TeamMemberRoleMember,
		CreatedByUserID: "u-owner",
	})
	h := NewInvitationHandler(store, nil)
	ctx := memberInvitationRequestCtx("u-alice", inv.ID, fasthttp.MethodPost, "/api/member/invitations/"+inv.ID+"/accept", "")
	h.memberAcceptInvitation(ctx)
	if ctx.Response.StatusCode() != fasthttp.StatusConflict {
		t.Fatalf("last active owner demotion invite: want 409, got %d (body=%s)", ctx.Response.StatusCode(), ctx.Response.Body())
	}
	stored, err := store.GetInvitationByID(context.Background(), inv.ID)
	if err != nil || stored == nil || stored.Status != tables.InvitationStatusPending {
		t.Fatalf("rejected accept must leave invitation pending: %+v err=%v", stored, err)
	}
	member, err := store.GetTeamMembership(context.Background(), "team-b", "u-alice")
	if err != nil || member == nil || member.RoleInTeam != tables.TeamMemberRoleOwner || member.Status != tables.TeamMemberStatusActive {
		t.Fatalf("last active owner must remain owner: %+v err=%v", member, err)
	}
	rows, _, err := store.ListAuditLogs(context.Background(), configstore.AuditLogQueryParams{Action: "invitation.accept", TargetID: inv.ID})
	if err != nil || len(rows) == 0 {
		t.Fatalf("expected failed accept audit row, err=%v rows=%d", err, len(rows))
	}
	joined := rows[0].Summary
	if rows[0].AfterJSON != nil {
		joined += " " + *rows[0].AfterJSON
	}
	if !strings.Contains(joined, "last_team_owner") {
		t.Fatalf("audit row must record last_team_owner reason: %s", joined)
	}
	for _, sentinel := range []string{inv.Token, "OWNER-GUARD-TOKEN-SENTINEL"} {
		if strings.Contains(joined, sentinel) {
			t.Fatalf("failed accept audit leaked token sentinel: %s", joined)
		}
	}
}

func TestMemberInvitationAcceptOwnershipFoldingTerminalAndDisabled(t *testing.T) {
	store, _ := seedMemberInboxStore(t)
	ctxBg := context.Background()
	now := time.Now().UTC()
	h := NewInvitationHandler(store, nil)

	// Bob's invitation: Alice must get 404 (folded) and mutate nothing.
	bobInv := seedMemberInboxInvitation(t, store, &tables.TableInvitation{
		ID:         "inv-bob-accept",
		TeamID:     "team-c",
		Email:      "bob@example.com",
		Token:      "BOB-TOKEN-SENTINEL",
		RoleInTeam: tables.TeamMemberRoleMember,
	})
	crossCtx := memberInvitationRequestCtx("u-alice", bobInv.ID, fasthttp.MethodPost, "/api/member/invitations/"+bobInv.ID+"/accept", "")
	h.memberAcceptInvitation(crossCtx)
	if crossCtx.Response.StatusCode() != fasthttp.StatusNotFound {
		t.Fatalf("cross-email accept: want 404, got %d (body=%s)", crossCtx.Response.StatusCode(), crossCtx.Response.Body())
	}
	if strings.Contains(string(crossCtx.Response.Body()), "BOB-TOKEN-SENTINEL") {
		t.Fatalf("404 response leaked token")
	}
	if got, _ := store.GetInvitationByID(ctxBg, bobInv.ID); got == nil || got.Status != tables.InvitationStatusPending {
		t.Fatalf("cross-email accept must not mutate Bob's invitation: %+v", got)
	}
	if m, _ := store.GetTeamMembership(ctxBg, "team-c", "u-bob"); m != nil {
		t.Fatalf("cross-email accept must not create membership for Bob: %+v", m)
	}

	// Nonexistent id and password_reset id both fold to 404.
	missingCtx := memberInvitationRequestCtx("u-alice", "inv-does-not-exist", fasthttp.MethodPost, "/api/member/invitations/inv-does-not-exist/accept", "")
	h.memberAcceptInvitation(missingCtx)
	if missingCtx.Response.StatusCode() != fasthttp.StatusNotFound {
		t.Fatalf("missing invitation: want 404, got %d", missingCtx.Response.StatusCode())
	}
	resetID := "inv-reset-purpose"
	seedMemberInboxInvitation(t, store, &tables.TableInvitation{
		ID: resetID, TeamID: "", Email: "alice@example.com", Token: "RESET-TOKEN-SENTINEL",
		Purpose: tables.InvitationPurposePasswordReset, RoleInTeam: "", ExpiresAt: now.Add(time.Hour),
	})
	resetCtx := memberInvitationRequestCtx("u-alice", resetID, fasthttp.MethodPost, "/api/member/invitations/"+resetID+"/accept", "")
	h.memberAcceptInvitation(resetCtx)
	if resetCtx.Response.StatusCode() != fasthttp.StatusNotFound {
		t.Fatalf("password_reset invitation in member accept: want 404, got %d", resetCtx.Response.StatusCode())
	}

	// Expired pending invitation -> 410.
	expiredInv := seedMemberInboxInvitation(t, store, &tables.TableInvitation{
		ID: "inv-alice-expired-accept", TeamID: "team-c", Email: "alice@example.com", Token: "EXPIRED-TOKEN-SENTINEL",
		RoleInTeam: tables.TeamMemberRoleMember, Status: tables.InvitationStatusPending, ExpiresAt: now.Add(-time.Minute),
	})
	expCtx := memberInvitationRequestCtx("u-alice", expiredInv.ID, fasthttp.MethodPost, "/api/member/invitations/"+expiredInv.ID+"/accept", "")
	h.memberAcceptInvitation(expCtx)
	if expCtx.Response.StatusCode() != fasthttp.StatusGone {
		t.Fatalf("expired accept: want 410, got %d (body=%s)", expCtx.Response.StatusCode(), expCtx.Response.Body())
	}
	if m, _ := store.GetTeamMembership(ctxBg, "team-c", "u-alice"); m != nil {
		t.Fatalf("expired accept must not create membership: %+v", m)
	}

	// Already accepted invitation -> 410.
	acceptedInv := seedMemberInboxInvitation(t, store, &tables.TableInvitation{
		ID: "inv-alice-already-accepted", TeamID: "team-d", Email: "alice@example.com", Token: "ALREADY-ACCEPTED-TOKEN-SENTINEL",
		RoleInTeam: tables.TeamMemberRoleMember, Status: tables.InvitationStatusAccepted,
	})
	againCtx := memberInvitationRequestCtx("u-alice", acceptedInv.ID, fasthttp.MethodPost, "/api/member/invitations/"+acceptedInv.ID+"/accept", "")
	h.memberAcceptInvitation(againCtx)
	if againCtx.Response.StatusCode() != fasthttp.StatusGone {
		t.Fatalf("already accepted accept: want 410, got %d", againCtx.Response.StatusCode())
	}

	// Disabled session user rejected before any invitation lookup.
	disabledInv := seedMemberInboxInvitation(t, store, &tables.TableInvitation{
		ID: "inv-disabled-user", TeamID: "team-c", Email: "disabled@example.com", Token: "DISABLED-TOKEN-SENTINEL",
		RoleInTeam: tables.TeamMemberRoleMember,
	})
	disabledCtx := memberInvitationRequestCtx("u-disabled", disabledInv.ID, fasthttp.MethodPost, "/api/member/invitations/"+disabledInv.ID+"/accept", "")
	h.memberAcceptInvitation(disabledCtx)
	if disabledCtx.Response.StatusCode() != fasthttp.StatusUnauthorized {
		t.Fatalf("disabled user accept: want 401, got %d (body=%s)", disabledCtx.Response.StatusCode(), disabledCtx.Response.Body())
	}
	if got, _ := store.GetInvitationByID(ctxBg, disabledInv.ID); got == nil || got.Status != tables.InvitationStatusPending {
		t.Fatalf("disabled user accept must not mutate invitation: %+v", got)
	}
}

func TestMemberInvitationDeclineStateOwnershipNotificationsAndAudit(t *testing.T) {
	store, _ := seedMemberInboxStore(t)
	ctxBg := context.Background()
	now := time.Now().UTC()
	h := NewInvitationHandler(store, nil)

	inv := seedMemberInboxInvitation(t, store, &tables.TableInvitation{
		ID: "inv-alice-decline", TeamID: "team-a", Email: "alice@example.com", Token: "DECLINE-TOKEN-SENTINEL",
		RoleInTeam: tables.TeamMemberRoleMember, CreatedByUserID: "u-owner",
	})
	ctx := memberInvitationRequestCtx("u-alice", inv.ID, fasthttp.MethodPost, "/api/member/invitations/"+inv.ID+"/decline", "")
	h.memberDeclineInvitation(ctx)
	if ctx.Response.StatusCode() != fasthttp.StatusOK {
		t.Fatalf("member decline: want 200, got %d (body=%s)", ctx.Response.StatusCode(), ctx.Response.Body())
	}
	if strings.Contains(string(ctx.Response.Body()), "DECLINE-TOKEN-SENTINEL") {
		t.Fatalf("decline response leaked token")
	}
	stored, err := store.GetInvitationByID(ctxBg, inv.ID)
	if err != nil || stored == nil || stored.Status != tables.InvitationStatusDeclined {
		t.Fatalf("invitation must be declined: %+v err=%v", stored, err)
	}
	// Creator/manager fans out invitation.declined.
	for _, recipient := range []string{"u-owner", "u-admin"} {
		note := findMemberNotification(store, recipient, notificationKindInvitationDeclined, inv.ID)
		if note == nil {
			t.Fatalf("recipient %s missing invitation.declined notification", recipient)
		}
		if note.Link == nil || *note.Link != "/member/teams/team-a" {
			t.Fatalf("declined notification link unexpected for %s: %+v", recipient, note.Link)
		}
	}
	rows, _, err := store.ListAuditLogs(ctxBg, configstore.AuditLogQueryParams{Action: "invitation.decline", TargetID: inv.ID})
	if err != nil || len(rows) == 0 {
		t.Fatalf("expected invitation.decline audit rows, err=%v rows=%d", err, len(rows))
	}
	foundAudit := false
	for i := range rows {
		row := rows[i]
		if row.ActorType == tables.AuditActorTypeMember && row.ActorID == "u-alice" {
			foundAudit = true
			joined := row.Summary
			if row.AfterJSON != nil {
				joined += " " + *row.AfterJSON
			}
			if strings.Contains(joined, "DECLINE-TOKEN-SENTINEL") || strings.Contains(joined, "token") {
				t.Fatalf("decline audit leaked token: %s", joined)
			}
		}
	}
	if !foundAudit {
		t.Fatalf("invitation.decline audit with member actor missing: %+v", rows)
	}

	// Repeat decline -> 410.
	repeatCtx := memberInvitationRequestCtx("u-alice", inv.ID, fasthttp.MethodPost, "/api/member/invitations/"+inv.ID+"/decline", "")
	h.memberDeclineInvitation(repeatCtx)
	if repeatCtx.Response.StatusCode() != fasthttp.StatusGone {
		t.Fatalf("repeat decline: want 410, got %d (body=%s)", repeatCtx.Response.StatusCode(), repeatCtx.Response.Body())
	}

	// Expired pending decline -> 410.
	expiredInv := seedMemberInboxInvitation(t, store, &tables.TableInvitation{
		ID: "inv-alice-expired-decline", TeamID: "team-d", Email: "alice@example.com", Token: "EXPIRED-DECLINE-TOKEN-SENTINEL",
		RoleInTeam: tables.TeamMemberRoleMember, Status: tables.InvitationStatusPending, ExpiresAt: now.Add(-time.Minute),
	})
	expCtx := memberInvitationRequestCtx("u-alice", expiredInv.ID, fasthttp.MethodPost, "/api/member/invitations/"+expiredInv.ID+"/decline", "")
	h.memberDeclineInvitation(expCtx)
	if expCtx.Response.StatusCode() != fasthttp.StatusGone {
		t.Fatalf("expired decline: want 410, got %d", expCtx.Response.StatusCode())
	}

	// Cross-email / missing / password_reset id -> 404 folded; bob's invitation unchanged.
	bobInv := seedMemberInboxInvitation(t, store, &tables.TableInvitation{
		ID: "inv-bob-decline", TeamID: "team-c", Email: "bob@example.com", Token: "BOB-DECLINE-TOKEN-SENTINEL",
		RoleInTeam: tables.TeamMemberRoleMember,
	})
	crossCtx := memberInvitationRequestCtx("u-alice", bobInv.ID, fasthttp.MethodPost, "/api/member/invitations/"+bobInv.ID+"/decline", "")
	h.memberDeclineInvitation(crossCtx)
	if crossCtx.Response.StatusCode() != fasthttp.StatusNotFound {
		t.Fatalf("cross-email decline: want 404, got %d (body=%s)", crossCtx.Response.StatusCode(), crossCtx.Response.Body())
	}
	if got, _ := store.GetInvitationByID(ctxBg, bobInv.ID); got == nil || got.Status != tables.InvitationStatusPending {
		t.Fatalf("cross-email decline must not mutate Bob's invitation: %+v", got)
	}
	missingCtx := memberInvitationRequestCtx("u-alice", "inv-missing-decline", fasthttp.MethodPost, "/api/member/invitations/inv-missing-decline/decline", "")
	h.memberDeclineInvitation(missingCtx)
	if missingCtx.Response.StatusCode() != fasthttp.StatusNotFound {
		t.Fatalf("missing decline: want 404, got %d", missingCtx.Response.StatusCode())
	}
	resetID := "inv-reset-decline"
	seedMemberInboxInvitation(t, store, &tables.TableInvitation{
		ID: resetID, TeamID: "", Email: "alice@example.com", Token: "RESET-DECLINE-TOKEN-SENTINEL",
		Purpose: tables.InvitationPurposePasswordReset, RoleInTeam: "", ExpiresAt: now.Add(time.Hour),
	})
	resetCtx := memberInvitationRequestCtx("u-alice", resetID, fasthttp.MethodPost, "/api/member/invitations/"+resetID+"/decline", "")
	h.memberDeclineInvitation(resetCtx)
	if resetCtx.Response.StatusCode() != fasthttp.StatusNotFound {
		t.Fatalf("password_reset invitation in member decline: want 404, got %d", resetCtx.Response.StatusCode())
	}
}

func TestInvitationReceivedNotificationForActiveUserDedupeAndSanitization(t *testing.T) {
	SetLogger(&mockLogger{})
	store := newTestConfigStore(t)
	ctxBg := context.Background()
	now := time.Now().UTC()
	for _, team := range []*tables.TableTeam{
		{ID: "team-a", Name: "Team A", CreatedAt: now, UpdatedAt: now},
		{ID: "team-evil", Name: "Evil token=SENTINEL_TEAM_NAME", CreatedAt: now, UpdatedAt: now},
	} {
		if err := store.CreateTeam(ctxBg, team); err != nil {
			t.Fatalf("create team: %v", err)
		}
	}
	users := []*tables.TableUser{
		{ID: "u-owner", Email: "owner@example.com", DisplayName: "Owner", Status: tables.UserStatusActive, Role: tables.UserRoleMember, CreatedAt: now, UpdatedAt: now},
		{ID: "u-active1", Email: "active1@example.com", DisplayName: "Active One", Status: tables.UserStatusActive, Role: tables.UserRoleMember, CreatedAt: now, UpdatedAt: now},
		{ID: "u-active2", Email: "active2@example.com", DisplayName: "Active Two", Status: tables.UserStatusActive, Role: tables.UserRoleMember, CreatedAt: now, UpdatedAt: now},
		{ID: "u-evil", Email: "evil@example.com", DisplayName: "Evil Invitee", Status: tables.UserStatusActive, Role: tables.UserRoleMember, CreatedAt: now, UpdatedAt: now},
		{ID: "u-reset", Email: "reset@example.com", DisplayName: "Reset User", Status: tables.UserStatusActive, Role: tables.UserRoleMember, CreatedAt: now, UpdatedAt: now},
		{ID: "u-disabled", Email: "disabled@example.com", DisplayName: "Disabled", Status: tables.UserStatusDisabled, Role: tables.UserRoleMember, CreatedAt: now, UpdatedAt: now},
		{ID: "u-pending", Email: "pending@example.com", DisplayName: "Pending", Status: tables.UserStatusPending, Role: tables.UserRoleMember, CreatedAt: now, UpdatedAt: now},
	}
	for _, u := range users {
		if err := store.CreateUser(ctxBg, u); err != nil {
			t.Fatalf("create user %s: %v", u.ID, err)
		}
	}
	if err := store.CreateTeamMember(ctxBg, &tables.TableTeamMember{
		ID: "m-owner", TeamID: "team-a", UserID: "u-owner", RoleInTeam: tables.TeamMemberRoleOwner,
		Status: tables.TeamMemberStatusActive, JoinedAt: now, CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		t.Fatalf("create owner membership: %v", err)
	}

	// Admin create -> active existing account gets one inbox notification.
	invHandler := NewInvitationHandler(store, nil)
	createCtx := newTestRequestCtx(`{"email":"Active1@Example.com","role":"admin"}`)
	createCtx.SetUserValue("team_id", "team-a")
	invHandler.createInvitation(createCtx)
	if createCtx.Response.StatusCode() != fasthttp.StatusCreated {
		t.Fatalf("admin create invitation: want 201, got %d (body=%s)", createCtx.Response.StatusCode(), createCtx.Response.Body())
	}
	var created struct {
		Invitation map[string]any `json:"invitation"`
		Token      string         `json:"token"`
	}
	if err := json.Unmarshal(createCtx.Response.Body(), &created); err != nil {
		t.Fatalf("decode create response: %v", err)
	}
	invID := created.Invitation["id"].(string)
	note := findMemberNotification(store, "u-active1", notificationKindInvitationReceived, invID)
	if note == nil {
		t.Fatalf("active invitee missing invitation.received notification")
	}
	if note.Audience != tables.NotificationAudienceUser || note.UserID == nil || *note.UserID != "u-active1" {
		t.Fatalf("notification audience/user mismatch: %+v", note)
	}
	if note.TeamID == nil || *note.TeamID != "team-a" {
		t.Fatalf("notification team mismatch: %+v", note.TeamID)
	}
	if note.Link == nil || *note.Link != "/member/invitations" {
		t.Fatalf("notification link must be fixed /member/invitations, got %+v", note.Link)
	}
	if note.TargetID == nil || *note.TargetID != invID {
		t.Fatalf("notification target_id must be invitation id, got %+v", note.TargetID)
	}
	joined := strings.ToLower(note.Title + " " + note.Body)
	if strings.Contains(joined, strings.ToLower(created.Token)) || strings.Contains(joined, "token") || strings.Contains(joined, "password") {
		t.Fatalf("received notification leaked token/password wording: %+v", note)
	}
	if !strings.Contains(note.Body, "Team A") || !strings.Contains(note.Body, "admin") {
		t.Fatalf("received notification body should include sanitized team/role: %q", note.Body)
	}
	if rows := listAdminNotifs(t, store); len(rows) != 0 {
		t.Fatalf("invitation.received must not write admin-audience notification: %+v", rows)
	}

	// Resending the same invitation must not create a duplicate notification.
	resendCtx := newTestRequestCtx("")
	resendCtx.SetUserValue("team_id", "team-a")
	resendCtx.SetUserValue("inv_id", invID)
	invHandler.resendInvitation(resendCtx)
	if resendCtx.Response.StatusCode() != fasthttp.StatusOK {
		t.Fatalf("admin resend: want 200, got %d (body=%s)", resendCtx.Response.StatusCode(), resendCtx.Response.Body())
	}
	if got := countMemberNotifications(store, "u-active1", notificationKindInvitationReceived); got != 1 {
		t.Fatalf("resend must dedupe invitation.received notification, got %d", got)
	}

	// Team owner create + resend path also notifies active existing accounts.
	workspace := NewTeamWorkspaceHandler(store, nil)
	wsCtx := teamWorkspaceCtx("u-owner", "team-a", fasthttp.MethodPost, "/api/member/teams/team-a/invitations", `{"email":"active2@example.com","role":"member"}`)
	workspace.createInvitation(wsCtx)
	if wsCtx.Response.StatusCode() != fasthttp.StatusCreated {
		t.Fatalf("workspace create invitation: want 201, got %d (body=%s)", wsCtx.Response.StatusCode(), wsCtx.Response.Body())
	}
	var wsCreated struct {
		Invitation map[string]any `json:"invitation"`
	}
	if err := json.Unmarshal(wsCtx.Response.Body(), &wsCreated); err != nil {
		t.Fatalf("decode workspace create: %v", err)
	}
	wsInvID := wsCreated.Invitation["id"].(string)
	if findMemberNotification(store, "u-active2", notificationKindInvitationReceived, wsInvID) == nil {
		t.Fatalf("workspace-created invitation must notify active invitee")
	}
	wsResend := teamWorkspaceCtx("u-owner", "team-a", fasthttp.MethodPost, "/api/member/teams/team-a/invitations/"+wsInvID+"/resend", "")
	wsResend.SetUserValue("inv_id", wsInvID)
	workspace.resendInvitation(wsResend)
	if wsResend.Response.StatusCode() != fasthttp.StatusOK {
		t.Fatalf("workspace resend: want 200, got %d (body=%s)", wsResend.Response.StatusCode(), wsResend.Response.Body())
	}
	if got := countMemberNotifications(store, "u-active2", notificationKindInvitationReceived); got != 1 {
		t.Fatalf("workspace resend must dedupe invitation.received notification, got %d", got)
	}

	// New address, disabled user and pending user receive no in-app invitation.
	for _, email := range []string{"brand-new@example.com", "disabled@example.com", "pending@example.com"} {
		ctx := newTestRequestCtx(fmt.Sprintf(`{"email":%q,"role":"member"}`, email))
		ctx.SetUserValue("team_id", "team-a")
		invHandler.createInvitation(ctx)
		if ctx.Response.StatusCode() != fasthttp.StatusCreated {
			t.Fatalf("create invitation for %s: want 201, got %d (body=%s)", email, ctx.Response.StatusCode(), ctx.Response.Body())
		}
	}
	for _, tc := range []struct {
		userID string
		want   int
	}{
		{"u-active1", 1},
		{"u-active2", 1},
		{"u-disabled", 0},
		{"u-pending", 0},
	} {
		if got := countMemberNotifications(store, tc.userID, notificationKindInvitationReceived); got != tc.want {
			t.Fatalf("user %s invitation.received count: want %d, got %d", tc.userID, tc.want, got)
		}
	}

	// Password-reset tokens never produce invitation.received notifications.
	um := NewUserManagementHandler(store)
	resetCtx := newTestRequestCtx("")
	resetCtx.SetUserValue("user_id", "u-reset")
	um.resetPasswordToken(resetCtx)
	if resetCtx.Response.StatusCode() != fasthttp.StatusCreated {
		t.Fatalf("reset password token: want 201, got %d (body=%s)", resetCtx.Response.StatusCode(), resetCtx.Response.Body())
	}
	if got := countMemberNotifications(store, "u-reset", notificationKindInvitationReceived); got != 0 {
		t.Fatalf("password reset must not create invitation.received notification, got %d", got)
	}

	// Malicious team name is scrubbed/omitted from notification body.
	evilCtx := newTestRequestCtx(`{"email":"evil@example.com","role":"member"}`)
	evilCtx.SetUserValue("team_id", "team-evil")
	invHandler.createInvitation(evilCtx)
	if evilCtx.Response.StatusCode() != fasthttp.StatusCreated {
		t.Fatalf("evil team invitation create: want 201, got %d (body=%s)", evilCtx.Response.StatusCode(), evilCtx.Response.Body())
	}
	var evilCreated struct {
		Invitation map[string]any `json:"invitation"`
	}
	if err := json.Unmarshal(evilCtx.Response.Body(), &evilCreated); err != nil {
		t.Fatalf("decode evil create: %v", err)
	}
	evilNote := findMemberNotification(store, "u-evil", notificationKindInvitationReceived, evilCreated.Invitation["id"].(string))
	if evilNote == nil {
		t.Fatalf("evil-team invitee missing notification")
	}
	evilText := strings.ToLower(evilNote.Title + " " + evilNote.Body)
	for _, sentinel := range []string{"sentinel_team_name", "token", "password"} {
		if strings.Contains(evilText, sentinel) {
			t.Fatalf("notification leaked sanitized sentinel %q: %+v", sentinel, evilNote)
		}
	}
	if evilNote.Link == nil || *evilNote.Link != "/member/invitations" {
		t.Fatalf("evil-team notification link mismatch: %+v", evilNote.Link)
	}
}
