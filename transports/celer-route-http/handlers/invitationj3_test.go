package handlers

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/pin-gou/celer-route/framework/configstore"
	"github.com/pin-gou/celer-route/framework/configstore/tables"
	"github.com/valyala/fasthttp"
)

func j3HandlerCtx(method, uri, body string) *fasthttp.RequestCtx {
	var req fasthttp.Request
	req.Header.SetMethod(method)
	req.SetRequestURI(uri)
	if body != "" {
		req.SetBodyString(body)
		req.Header.SetContentType("application/json")
	}
	ctx := &fasthttp.RequestCtx{}
	ctx.Init(&req, &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 12345}, nil)
	return ctx
}

func TestInvitationEffectiveStatusResendableAndExpiredPendingResend(t *testing.T) {
	SetLogger(&mockLogger{})
	store := newTestConfigStore(t)
	ctxBg := context.Background()
	now := time.Now().UTC()
	if err := store.CreateTeam(ctxBg, &tables.TableTeam{ID: "team-eff", Name: "Effective Team", CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatalf("create team: %v", err)
	}
	mk := func(id, email, status string, expires time.Time) *tables.TableInvitation {
		inv := &tables.TableInvitation{
			ID: id, TeamID: "team-eff", Email: email, Token: "tok-" + id,
			Purpose: tables.InvitationPurposeTeamInvite, RoleInTeam: tables.TeamMemberRoleMember,
			Status: status, CreatedByUserID: "admin", ExpiresAt: expires,
			CreatedAt: now, UpdatedAt: now,
		}
		if err := store.CreateInvitation(ctxBg, inv); err != nil {
			t.Fatalf("create invitation %s: %v", id, err)
		}
		return inv
	}
	mk("inv-future", "future@example.com", tables.InvitationStatusPending, now.Add(time.Hour))
	expiredPending := mk("inv-past-pending", "past@example.com", tables.InvitationStatusPending, now.Add(-time.Hour))
	mk("inv-stored-expired", "stored@example.com", tables.InvitationStatusExpired, now.Add(-2*time.Hour))
	mk("inv-accepted", "accepted@example.com", tables.InvitationStatusAccepted, now.Add(time.Hour))

	h := &InvitationHandler{store: store}

	// pending filter excludes effective-expired rows; expired filter returns both.
	pendingCtx := invitationListCtx("team-eff", "status=pending")
	h.listInvitations(pendingCtx)
	if pendingCtx.Response.StatusCode() != fasthttp.StatusOK {
		t.Fatalf("pending list: %d %s", pendingCtx.Response.StatusCode(), pendingCtx.Response.Body())
	}
	var pendingResp struct {
		Invitations []map[string]any `json:"invitations"`
		Total       int              `json:"total"`
	}
	if err := json.Unmarshal(pendingCtx.Response.Body(), &pendingResp); err != nil {
		t.Fatal(err)
	}
	if pendingResp.Total != 1 || pendingResp.Invitations[0]["id"] != "inv-future" || pendingResp.Invitations[0]["resendable"] != true {
		t.Fatalf("pending filter unexpected: %+v", pendingResp)
	}

	expiredCtx := invitationListCtx("team-eff", "status=expired")
	h.listInvitations(expiredCtx)
	var expiredResp struct {
		Invitations []map[string]any `json:"invitations"`
		Total       int              `json:"total"`
	}
	if err := json.Unmarshal(expiredCtx.Response.Body(), &expiredResp); err != nil {
		t.Fatal(err)
	}
	if expiredResp.Total != 2 {
		t.Fatalf("expired total got %d, want 2", expiredResp.Total)
	}
	byID := map[string]map[string]any{}
	for _, row := range expiredResp.Invitations {
		byID[row["id"].(string)] = row
		if row["status"] != "expired" {
			t.Fatalf("effective status must be expired: %+v", row)
		}
	}
	if byID["inv-past-pending"]["resendable"] != true {
		t.Fatalf("expired-but-underlying-pending invite must remain resendable: %+v", byID["inv-past-pending"])
	}
	if byID["inv-stored-expired"]["resendable"] != false {
		t.Fatalf("persisted expired terminal invite must not be resendable: %+v", byID["inv-stored-expired"])
	}

	// Accepted terminal is not resendable.
	allCtx := invitationListCtx("team-eff", "")
	h.listInvitations(allCtx)
	var allResp struct {
		Invitations []map[string]any `json:"invitations"`
	}
	if err := json.Unmarshal(allCtx.Response.Body(), &allResp); err != nil {
		t.Fatal(err)
	}
	for _, row := range allResp.Invitations {
		if row["id"] == "inv-accepted" && row["resendable"] != false {
			t.Fatalf("accepted invite must not be resendable: %+v", row)
		}
	}

	// Expired pending invitation resend rotates token + extends expiry.
	resendCtx := j3HandlerCtx(fasthttp.MethodPost, "/api/governance/teams/team-eff/invitations/inv-past-pending/resend", "")
	resendCtx.SetUserValue("team_id", "team-eff")
	resendCtx.SetUserValue("inv_id", expiredPending.ID)
	h.resendInvitation(resendCtx)
	if resendCtx.Response.StatusCode() != fasthttp.StatusOK {
		t.Fatalf("resend expired pending: want 200, got %d (%s)", resendCtx.Response.StatusCode(), resendCtx.Response.Body())
	}
	var resendResp struct {
		Token     string `json:"token"`
		ExpiresAt string `json:"expires_at"`
	}
	if err := json.Unmarshal(resendCtx.Response.Body(), &resendResp); err != nil {
		t.Fatal(err)
	}
	if resendResp.Token == "" || resendResp.Token == expiredPending.Token {
		t.Fatalf("resend must rotate token: old=%q new=%q", expiredPending.Token, resendResp.Token)
	}
	exp, err := time.Parse(time.RFC3339, resendResp.ExpiresAt)
	if err != nil || !exp.After(time.Now().UTC()) {
		t.Fatalf("resend must extend expiry into the future: %q err=%v", resendResp.ExpiresAt, err)
	}
	reloaded, err := store.GetInvitationByID(ctxBg, expiredPending.ID)
	if err != nil || reloaded == nil || reloaded.Status != tables.InvitationStatusPending || !reloaded.IsUsable(time.Now().UTC()) {
		t.Fatalf("reloaded invitation after resend: %+v err=%v", reloaded, err)
	}

	// Persisted expired terminal cannot be resent.
	terminalCtx := j3HandlerCtx(fasthttp.MethodPost, "/api/governance/teams/team-eff/invitations/inv-stored-expired/resend", "")
	terminalCtx.SetUserValue("team_id", "team-eff")
	terminalCtx.SetUserValue("inv_id", "inv-stored-expired")
	h.resendInvitation(terminalCtx)
	if terminalCtx.Response.StatusCode() != fasthttp.StatusConflict {
		t.Fatalf("resend persisted expired: want 409, got %d", terminalCtx.Response.StatusCode())
	}
}

func seedJ3BatchFixture(t *testing.T) (configstore.ConfigStore, *InvitationHandler, *TeamWorkspaceHandler) {
	t.Helper()
	SetLogger(&mockLogger{})
	store, teamHandler := seedTeamWorkspaceFixture(t)
	ctx := context.Background()
	now := time.Now().UTC().Add(-time.Hour)
	// An existing active user who is NOT in team-a: batch invite should write
	// invitation.received in-app notification (not an email row when SMTP is off).
	if err := store.CreateUser(ctx, &tables.TableUser{
		ID: "u-outside", Email: "outside@example.com", DisplayName: "Outside User",
		Status: tables.UserStatusActive, Role: tables.UserRoleMember, CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		t.Fatalf("create outside user: %v", err)
	}
	return store, &InvitationHandler{store: store}, teamHandler
}

type j3BatchResp struct {
	Results   []map[string]any `json:"results"`
	Total     int              `json:"total"`
	Succeeded int              `json:"succeeded"`
	Failed    int              `json:"failed"`
}

func decodeJ3BatchResp(t *testing.T, ctx *fasthttp.RequestCtx) j3BatchResp {
	t.Helper()
	var out j3BatchResp
	if err := json.Unmarshal(ctx.Response.Body(), &out); err != nil {
		t.Fatalf("decode batch response: %v body=%s", err, ctx.Response.Body())
	}
	return out
}

func TestTeamWorkspaceBatchInvitePartialFailurePermissionsAndAudit(t *testing.T) {
	store, h := seedTeamWorkspaceFixture(t)
	ctxBg := context.Background()
	now := time.Now().UTC()
	if err := store.CreateUser(ctxBg, &tables.TableUser{
		ID: "u-outside-batch", Email: "outside@example.com", DisplayName: "Outside User",
		Status: tables.UserStatusActive, Role: tables.UserRoleMember, CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		t.Fatalf("create outside user: %v", err)
	}
	// Seed an older pending invite for new1: creating a new invite must revoke it.
	oldInv := &tables.TableInvitation{
		ID: "old-pending-new1", TeamID: "team-a", Email: "new1@example.com", Token: "old-token-new1",
		Purpose: tables.InvitationPurposeTeamInvite, RoleInTeam: tables.TeamMemberRoleMember,
		Status: tables.InvitationStatusPending, CreatedByUserID: "u-owner",
		ExpiresAt: now.Add(2 * time.Hour), CreatedAt: now.Add(-time.Hour), UpdatedAt: now.Add(-time.Hour),
	}
	if err := store.CreateInvitation(ctxBg, oldInv); err != nil {
		t.Fatalf("seed old pending: %v", err)
	}

	body := `{"invitees":[
		{"email":"new1@example.com","role":"member"},
		{"email":"owner@example.com","role":"member"},
		{"email":"bad-email","role":"member"},
		{"email":"NEW1@example.com","role":"admin"},
		{"email":"outside@example.com","role":"admin"},
		{"email":"new2@example.com","role":"bogus"}
	]}`
	ctx := teamWorkspaceCtx("u-owner", "team-a", fasthttp.MethodPost, "/api/member/teams/team-a/invitations/batch", body)
	h.batchCreateInvitations(ctx)
	if ctx.Response.StatusCode() != fasthttp.StatusOK {
		t.Fatalf("owner batch: want 200, got %d (%s)", ctx.Response.StatusCode(), ctx.Response.Body())
	}
	resp := decodeJ3BatchResp(t, ctx)
	if resp.Total != 6 || resp.Succeeded != 2 || resp.Failed != 4 {
		t.Fatalf("batch summary unexpected: total=%d succeeded=%d failed=%d body=%s", resp.Total, resp.Succeeded, resp.Failed, ctx.Response.Body())
	}
	requireResult := func(i int, ok bool, email, code string, status int) map[string]any {
		t.Helper()
		r := resp.Results[i]
		if r["ok"] != ok || r["email"] != email {
			t.Fatalf("result[%d] unexpected: %+v", i, r)
		}
		if !ok {
			if r["code"] != code || int(r["status_code"].(float64)) != status || r["reason"] == "" {
				t.Fatalf("result[%d] failure fields unexpected: %+v", i, r)
			}
		}
		return r
	}
	r0 := requireResult(0, true, "new1@example.com", "", 0)
	r1 := requireResult(1, false, "owner@example.com", "already_member", fasthttp.StatusConflict)
	requireResult(2, false, "bad-email", "invalid_email", fasthttp.StatusBadRequest)
	requireResult(3, false, "new1@example.com", "duplicate_email", fasthttp.StatusBadRequest)
	r4 := requireResult(4, true, "outside@example.com", "", 0)
	requireResult(5, false, "new2@example.com", "invalid_role", fasthttp.StatusBadRequest)
	if r0["token"] == "" || r0["link"] != "/invite/"+fmt.Sprint(r0["token"]) || r0["email_status"] != "disabled" {
		t.Fatalf("success result missing token/link/email status: %+v", r0)
	}
	if r1["email"] != "owner@example.com" {
		t.Fatalf("unexpected r1: %+v", r1)
	}
	token0, _ := r0["token"].(string)
	token4, _ := r4["token"].(string)
	if token0 == "" || token4 == "" {
		t.Fatalf("successful invitations must return manual-fallback tokens")
	}

	// Old pending invitation for new1 was revoked by the shared create transaction.
	oldAfter, err := store.GetInvitationByID(ctxBg, oldInv.ID)
	if err != nil || oldAfter == nil || oldAfter.Status != tables.InvitationStatusRevoked {
		t.Fatalf("old pending invite must be revoked: %+v err=%v", oldAfter, err)
	}

	// Successful invite for existing active user writes invitation.received notification; no token.
	rows, _, err := store.ListNotifications(ctxBg, configstore.NotificationListParams{
		Audience: tables.NotificationAudienceUser, UserID: "u-outside-batch", Kind: notificationKindInvitationReceived, Limit: 20,
	})
	if err != nil || len(rows) != 1 {
		t.Fatalf("expected 1 invitation.received notification for outside user, got %d err=%v", len(rows), err)
	}
	if rows[0].Body == "" || strings.Contains(rows[0].Title+rows[0].Body, token4) {
		t.Fatalf("notification must not contain token: %+v", rows[0])
	}

	// Audit: batch summary + per-invitation create rows; tokens never persisted.
	batchRows, batchTotal, err := store.ListAuditLogs(ctxBg, configstore.AuditLogQueryParams{Action: "invitation.batch_create"})
	if err != nil || batchTotal != 1 {
		t.Fatalf("expected 1 batch audit row, got %d err=%v", batchTotal, err)
	}
	if batchRows[0].AfterJSON == nil || !strings.Contains(*batchRows[0].AfterJSON, `"succeeded":2`) || !strings.Contains(*batchRows[0].AfterJSON, `"failed":4`) {
		t.Fatalf("batch audit after missing counts: %v", batchRows[0].AfterJSON)
	}
	createRows, createTotal, err := store.ListAuditLogs(ctxBg, configstore.AuditLogQueryParams{Action: "invitation.create", TeamID: "team-a"})
	if err != nil || createTotal < 2 {
		t.Fatalf("expected per-invitation create audit rows, got %d err=%v", createTotal, err)
	}
	for _, row := range append(batchRows, createRows...) {
		var text string
		if row.AfterJSON != nil {
			text = *row.AfterJSON
		}
		if strings.Contains(row.Summary+text, token0) || strings.Contains(row.Summary+text, token4) {
			t.Fatalf("audit must never contain invitation token: %s %s", row.Summary, text)
		}
	}

	// Team admin cannot invite owner, but valid member invitees still succeed.
	adminCtx := teamWorkspaceCtx("u-admin", "team-a", fasthttp.MethodPost, "/api/member/teams/team-a/invitations/batch",
		`{"invitees":[{"email":"ownerinvite@example.com","role":"owner"},{"email":"memberok@example.com","role":"member"}]}`)
	h.batchCreateInvitations(adminCtx)
	adminResp := decodeJ3BatchResp(t, adminCtx)
	if adminResp.Succeeded != 1 || adminResp.Failed != 1 || adminResp.Results[0]["code"] != "forbidden_role" || int(adminResp.Results[0]["status_code"].(float64)) != fasthttp.StatusForbidden {
		t.Fatalf("team admin owner-forbidden batch unexpected: %s", adminCtx.Response.Body())
	}

	// Owner can invite owner.
	ownerCtx := teamWorkspaceCtx("u-owner", "team-a", fasthttp.MethodPost, "/api/member/teams/team-a/invitations/batch",
		`{"emails":["owner2@example.com"],"role":"owner"}`)
	h.batchCreateInvitations(ownerCtx)
	ownerResp := decodeJ3BatchResp(t, ownerCtx)
	if ownerResp.Succeeded != 1 || ownerResp.Results[0]["role"] != "owner" {
		t.Fatalf("owner role invite unexpected: %s", ownerCtx.Response.Body())
	}

	// Authorization folding: plain member 403, non-member/cross-team/unknown 404.
	memberCtx := teamWorkspaceCtx("u-member", "team-a", fasthttp.MethodPost, "/api/member/teams/team-a/invitations/batch", `{"emails":["m@example.com"]}`)
	h.batchCreateInvitations(memberCtx)
	if memberCtx.Response.StatusCode() != fasthttp.StatusForbidden {
		t.Fatalf("member batch: want 403, got %d", memberCtx.Response.StatusCode())
	}
	for _, tc := range []struct{ user, team string }{{"u-other", "team-a"}, {"u-new", "team-a"}, {"u-owner", "team-missing"}} {
		c := teamWorkspaceCtx(tc.user, tc.team, fasthttp.MethodPost, "/api/member/teams/"+tc.team+"/invitations/batch", `{"emails":["m@example.com"]}`)
		h.batchCreateInvitations(c)
		if c.Response.StatusCode() != fasthttp.StatusNotFound {
			t.Fatalf("folded batch caller %s/%s: want 404, got %d (%s)", tc.user, tc.team, c.Response.StatusCode(), c.Response.Body())
		}
	}

	// Empty and over-limit payloads are rejected 400 before any creation.
	emptyCtx := teamWorkspaceCtx("u-owner", "team-a", fasthttp.MethodPost, "/api/member/teams/team-a/invitations/batch", `{}`)
	h.batchCreateInvitations(emptyCtx)
	if emptyCtx.Response.StatusCode() != fasthttp.StatusBadRequest {
		t.Fatalf("empty batch: want 400, got %d", emptyCtx.Response.StatusCode())
	}
	var b strings.Builder
	b.WriteString(`{"invitees":[`)
	for i := 0; i < maxBatchInvitationItems+1; i++ {
		if i > 0 {
			b.WriteString(",")
		}
		fmt.Fprintf(&b, `{"email":"many%d@example.com"}`, i)
	}
	b.WriteString(`]}`)
	manyCtx := teamWorkspaceCtx("u-owner", "team-a", fasthttp.MethodPost, "/api/member/teams/team-a/invitations/batch", b.String())
	h.batchCreateInvitations(manyCtx)
	if manyCtx.Response.StatusCode() != fasthttp.StatusBadRequest {
		t.Fatalf("over-limit batch: want 400, got %d", manyCtx.Response.StatusCode())
	}
}

func TestAdminBatchInviteUnknownTeamOwnerAllowedAndEmailsForm(t *testing.T) {
	store, _, _ := seedJ3BatchFixture(t)
	h := &InvitationHandler{store: store}

	missing := j3HandlerCtx(fasthttp.MethodPost, "/api/governance/teams/team-missing/invitations/batch", `{"emails":["x@example.com"]}`)
	missing.SetUserValue("team_id", "team-missing")
	h.batchCreateInvitations(missing)
	if missing.Response.StatusCode() != fasthttp.StatusNotFound {
		t.Fatalf("admin batch unknown team: want 404, got %d", missing.Response.StatusCode())
	}

	okCtx := j3HandlerCtx(fasthttp.MethodPost, "/api/governance/teams/team-a/invitations/batch",
		`{"emails":["adminowner@example.com","member@example.com"],"role":"owner"}`)
	okCtx.SetUserValue("team_id", "team-a")
	h.batchCreateInvitations(okCtx)
	if okCtx.Response.StatusCode() != fasthttp.StatusOK {
		t.Fatalf("admin batch: want 200, got %d (%s)", okCtx.Response.StatusCode(), okCtx.Response.Body())
	}
	resp := decodeJ3BatchResp(t, okCtx)
	if resp.Total != 2 || resp.Succeeded != 1 || resp.Failed != 1 {
		t.Fatalf("admin batch expected owner success + active member failure: %s", okCtx.Response.Body())
	}
	if resp.Results[0]["ok"] != true || resp.Results[0]["role"] != "owner" {
		t.Fatalf("admin owner invite should succeed: %+v", resp.Results[0])
	}
	if resp.Results[1]["ok"] != false || resp.Results[1]["code"] != "already_member" {
		t.Fatalf("active member should fail per-item: %+v", resp.Results[1])
	}
	// Inviter audit actor is admin type (creator id may be empty without legacy admin flag).
	rows, total, err := store.ListAuditLogs(context.Background(), configstore.AuditLogQueryParams{Action: "invitation.batch_create"})
	if err != nil || total != 1 || rows[0].ActorType != auditActorAdmin {
		t.Fatalf("admin batch audit unexpected: total=%d err=%v rows=%+v", total, err, rows)
	}
}

func TestAdminUsersSearchEndpoint(t *testing.T) {
	store, _, _ := seedJ3BatchFixture(t)
	ctxBg := context.Background()
	now := time.Now().UTC()
	for _, u := range []*tables.TableUser{
		{ID: "u-search-1", Email: "needle@example.com", DisplayName: "Needle One", Status: tables.UserStatusActive, Role: tables.UserRoleMember, CreatedAt: now, UpdatedAt: now},
		{ID: "u-search-2", Email: "scan2@example.com", DisplayName: "Needle Display", Status: tables.UserStatusActive, Role: tables.UserRoleMember, CreatedAt: now, UpdatedAt: now},
		{ID: "u-search-3", Email: "needle-disabled@example.com", DisplayName: "Needle Disabled", Status: tables.UserStatusDisabled, Role: tables.UserRoleMember, CreatedAt: now, UpdatedAt: now},
	} {
		if err := store.CreateUser(ctxBg, u); err != nil {
			t.Fatalf("seed user: %v", err)
		}
	}
	h := &UserManagementHandler{store: store}
	ctx := j3HandlerCtx(fasthttp.MethodGet, "/api/governance/users?search=NEEDLE&status=active&limit=10", "")
	h.listUsers(ctx)
	if ctx.Response.StatusCode() != fasthttp.StatusOK {
		t.Fatalf("list users search: want 200, got %d (%s)", ctx.Response.StatusCode(), ctx.Response.Body())
	}
	var out struct {
		Users []map[string]any `json:"users"`
		Total int              `json:"total"`
	}
	if err := json.Unmarshal(ctx.Response.Body(), &out); err != nil {
		t.Fatal(err)
	}
	if out.Total != 2 || len(out.Users) != 2 {
		t.Fatalf("search result unexpected: total=%d users=%+v", out.Total, out.Users)
	}
	for _, user := range out.Users {
		if _, exists := user["password_hash"]; exists {
			t.Fatalf("user search response must never expose password_hash: %+v", user)
		}
		if user["status"] != "active" {
			t.Fatalf("status filter not applied: %+v", user)
		}
	}
}

func TestTeamOverviewOnboardingPipelineAggregatesAndAuthorization(t *testing.T) {
	store, h := seedTeamWorkspaceFixture(t)
	ctxBg := context.Background()
	now := time.Now().UTC()
	base := now.Add(-time.Hour)
	mkInv := func(id, teamID, email, purpose, status string, expires time.Time) {
		role := tables.TeamMemberRoleMember
		if purpose == tables.InvitationPurposePasswordReset {
			role = ""
		}
		if err := store.CreateInvitation(ctxBg, &tables.TableInvitation{
			ID: id, TeamID: teamID, Email: email, Token: "SENTINEL-TOKEN-" + id,
			Purpose: purpose, RoleInTeam: role, Status: status,
			CreatedByUserID: "u-owner", ExpiresAt: expires, CreatedAt: base, UpdatedAt: base,
		}); err != nil {
			t.Fatalf("seed invitation %s: %v", id, err)
		}
	}
	mkInv("inv-soon", "team-a", "soon@example.com", tables.InvitationPurposeTeamInvite, tables.InvitationStatusPending, now.Add(10*time.Hour))
	mkInv("inv-later", "team-a", "later@example.com", tables.InvitationPurposeTeamInvite, tables.InvitationStatusPending, now.Add(5*24*time.Hour))
	mkInv("inv-past-pending", "team-a", "past@example.com", tables.InvitationPurposeTeamInvite, tables.InvitationStatusPending, now.Add(-time.Minute))
	mkInv("inv-stored-expired", "team-a", "stored@example.com", tables.InvitationPurposeTeamInvite, tables.InvitationStatusExpired, now.Add(-time.Hour))
	// Excluded: other team + password reset.
	mkInv("inv-other-team", "team-b", "other@example.com", tables.InvitationPurposeTeamInvite, tables.InvitationStatusPending, now.Add(time.Hour))
	mkInv("inv-reset", "", "reset@example.com", tables.InvitationPurposePasswordReset, tables.InvitationStatusPending, now.Add(time.Hour))
	// Pending join_team request for team-a (counted) and team-b (excluded).
	for _, req := range []*tables.TableKeyRequest{
		{ID: "kr-join-a", UserID: "u-new", TeamID: "team-a", Kind: tables.KeyRequestKindJoinTeam, Purpose: "join", Status: tables.KeyRequestStatusPending, CreatedAt: now, UpdatedAt: now},
		{ID: "kr-join-b", UserID: "u-new", TeamID: "team-b", Kind: tables.KeyRequestKindJoinTeam, Purpose: "join", Status: tables.KeyRequestStatusPending, CreatedAt: now, UpdatedAt: now},
		{ID: "kr-extend-a", UserID: "u-member", TeamID: "team-a", Kind: tables.KeyRequestKindExtendQuota, Purpose: "quota", Status: tables.KeyRequestStatusPending, CreatedAt: now, UpdatedAt: now},
	} {
		if err := store.CreateKeyRequest(ctxBg, req); err != nil {
			t.Fatalf("seed key request %s: %v", req.ID, err)
		}
	}

	ctx := teamWorkspaceCtx("u-owner", "team-a", fasthttp.MethodGet, "/api/member/teams/team-a/overview", "")
	h.overview(ctx)
	if ctx.Response.StatusCode() != fasthttp.StatusOK {
		t.Fatalf("overview: want 200, got %d (%s)", ctx.Response.StatusCode(), ctx.Response.Body())
	}
	var out struct {
		Overview map[string]any `json:"overview"`
	}
	if err := json.Unmarshal(ctx.Response.Body(), &out); err != nil {
		t.Fatal(err)
	}
	pipe, ok := out.Overview["onboarding_pipeline"].(map[string]any)
	if !ok {
		t.Fatalf("onboarding_pipeline missing: %+v", out.Overview)
	}
	assertNum := func(key string, want float64) {
		t.Helper()
		if got := pipe[key]; got != want {
			t.Fatalf("onboarding_pipeline.%s = %v, want %v", key, got, want)
		}
	}
	assertNum("active_members", 3)
	assertNum("pending_invitations", 2)
	assertNum("expiring_soon_invitations", 1)
	assertNum("expiring_window_hours", 48)
	assertNum("expired_invitations", 2)
	assertNum("pending_join_requests", 1)

	// Pipeline response is aggregate-only: no tokens/emails/links anywhere in it.
	rawPipe, _ := json.Marshal(pipe)
	for _, bad := range []string{"SENTINEL", "soon@example.com", "/invite/", "token", "link"} {
		if strings.Contains(string(rawPipe), bad) {
			t.Fatalf("onboarding pipeline leaked %q: %s", bad, rawPipe)
		}
	}

	// Member 403; non-member/cross-team/unknown 404 folding.
	for _, tc := range []struct {
		user, team string
		want       int
	}{
		{"u-member", "team-a", fasthttp.StatusForbidden},
		{"u-new", "team-a", fasthttp.StatusNotFound},
		{"u-other", "team-a", fasthttp.StatusNotFound},
		{"u-owner", "team-missing", fasthttp.StatusNotFound},
	} {
		c := teamWorkspaceCtx(tc.user, tc.team, fasthttp.MethodGet, "/api/member/teams/"+tc.team+"/overview", "")
		h.overview(c)
		if c.Response.StatusCode() != tc.want {
			t.Fatalf("overview %s/%s: want %d, got %d", tc.user, tc.team, tc.want, c.Response.StatusCode())
		}
	}
}

func TestAcceptInvitationResponseAddsOnboardingTeamNameAndRole(t *testing.T) {
	SetLogger(&mockLogger{})
	store := newFakeInvitationStore()
	store.seedTeam(&tables.TableTeam{ID: "team-onboard", Name: "Onboarding Team"})
	inv := usableInvitation("tok-onboard", "team-onboard", "newbie@example.com")
	inv.RoleInTeam = tables.TeamMemberRoleAdmin
	store.seedInvitation(inv)
	h := &InvitationHandler{store: store}
	ctx := acceptCtx(inv.Token, map[string]any{"password": "Strong-Password-1!", "display_name": "Newbie"})
	h.acceptInvitation(ctx)
	if ctx.Response.StatusCode() != fasthttp.StatusCreated {
		t.Fatalf("accept: want 201, got %d (%s)", ctx.Response.StatusCode(), ctx.Response.Body())
	}
	var resp struct {
		TeamID     string `json:"team_id"`
		TeamName   string `json:"team_name"`
		RoleInTeam string `json:"role_in_team"`
	}
	if err := json.Unmarshal(ctx.Response.Body(), &resp); err != nil {
		t.Fatal(err)
	}
	if resp.TeamID != "team-onboard" || resp.TeamName != "Onboarding Team" || resp.RoleInTeam != tables.TeamMemberRoleAdmin {
		t.Fatalf("accept response onboarding fields unexpected: %+v", resp)
	}
}
