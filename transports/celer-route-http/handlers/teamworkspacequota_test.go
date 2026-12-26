package handlers

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/pin-gou/celer-route/framework/configstore"
	"github.com/pin-gou/celer-route/framework/configstore/tables"
	"github.com/valyala/fasthttp"
)

type quotaReloadRecorder struct {
	GovernanceManager
	reloads []string
}

func (r *quotaReloadRecorder) ReloadTeamMemberQuota(_ context.Context, teamID, userID string) error {
	r.reloads = append(r.reloads, teamID+"/"+userID)
	return nil
}

func (r *quotaReloadRecorder) has(teamID, userID string) bool {
	want := teamID + "/" + userID
	for _, got := range r.reloads {
		if got == want {
			return true
		}
	}
	return false
}

func TestTeamWorkspaceQuotaCRUDPermissionsAndAudit(t *testing.T) {
	store, _ := seedTeamWorkspaceFixture(t)
	manager := &quotaReloadRecorder{}
	h := NewTeamWorkspaceHandler(store, manager)
	ctx := context.Background()

	// Validation errors.
	for _, body := range []string{
		`{}`,
		`{"max_limit":0,"reset_duration":"1d"}`,
		`{"max_limit":25,"reset_duration":"not-a-duration"}`,
		`{"max_limit":25,"reset_duration":""}`,
	} {
		c := teamWorkspaceCtx("u-owner", "team-a", fasthttp.MethodPut, "/api/member/teams/team-a/quotas/u-member", body)
		c.SetUserValue("user_id", "u-member")
		h.upsertMemberQuota(c)
		if c.Response.StatusCode() != fasthttp.StatusBadRequest {
			t.Fatalf("invalid body %s: want 400, got %d (body=%s)", body, c.Response.StatusCode(), c.Response.Body())
		}
	}

	// Target must be an active member of this team; non-member (even in another
	// team) folds to 404.
	nonMember := teamWorkspaceCtx("u-owner", "team-a", fasthttp.MethodPut, "/api/member/teams/team-a/quotas/u-other", `{"max_limit":25,"reset_duration":"1d"}`)
	nonMember.SetUserValue("user_id", "u-other")
	h.upsertMemberQuota(nonMember)
	if nonMember.Response.StatusCode() != fasthttp.StatusNotFound {
		t.Fatalf("non-member target: want 404, got %d (body=%s)", nonMember.Response.StatusCode(), nonMember.Response.Body())
	}

	// Owner creates a quota.
	put := teamWorkspaceCtx("u-owner", "team-a", fasthttp.MethodPut, "/api/member/teams/team-a/quotas/u-member", `{"max_limit":25,"reset_duration":"1d"}`)
	put.SetUserValue("user_id", "u-member")
	h.upsertMemberQuota(put)
	if put.Response.StatusCode() != fasthttp.StatusOK {
		t.Fatalf("owner create quota: want 200, got %d (body=%s)", put.Response.StatusCode(), put.Response.Body())
	}
	if !manager.has("team-a", "u-member") {
		t.Fatalf("expected governance reload after quota upsert, got %v", manager.reloads)
	}
	var putResp struct {
		Quota map[string]any `json:"quota"`
	}
	if err := json.Unmarshal(put.Response.Body(), &putResp); err != nil {
		t.Fatalf("decode put: %v", err)
	}
	if putResp.Quota["email"] != "member@example.com" || putResp.Quota["max_limit"] != 25.0 {
		t.Fatalf("unexpected quota view: %+v", putResp.Quota)
	}
	row, err := store.GetTeamMemberQuota(ctx, "team-a", "u-member")
	if err != nil || row == nil || row.MaxLimit != 25 || row.ResetDuration != "1d" || row.CreatedByUserID == nil || *row.CreatedByUserID != "u-owner" {
		t.Fatalf("quota not persisted correctly: %+v err=%v", row, err)
	}

	// Admin can update (overwrite) quota; runtime usage is preserved across the edit.
	require := func(err error) {
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
	}
	lastReset := row.LastReset
	require(store.UpdateTeamMemberQuotaUsage(ctx, row.ID, 12.5, lastReset))
	putAdmin := teamWorkspaceCtx("u-admin", "team-a", fasthttp.MethodPut, "/api/member/teams/team-a/quotas/u-member", `{"max_limit":40,"reset_duration":"1M"}`)
	putAdmin.SetUserValue("user_id", "u-member")
	h.upsertMemberQuota(putAdmin)
	if putAdmin.Response.StatusCode() != fasthttp.StatusOK {
		t.Fatalf("admin update quota: want 200, got %d (body=%s)", putAdmin.Response.StatusCode(), putAdmin.Response.Body())
	}
	row, _ = store.GetTeamMemberQuota(ctx, "team-a", "u-member")
	if row.MaxLimit != 40 || row.ResetDuration != "1M" || row.CurrentUsage != 12.5 {
		t.Fatalf("admin update should preserve usage: %+v", row)
	}

	// List returns team-scoped rows joined with safe user fields.
	list := teamWorkspaceCtx("u-admin", "team-a", fasthttp.MethodGet, "/api/member/teams/team-a/quotas", "")
	h.listMemberQuotas(list)
	if list.Response.StatusCode() != fasthttp.StatusOK {
		t.Fatalf("admin list quotas: want 200, got %d (body=%s)", list.Response.StatusCode(), list.Response.Body())
	}
	var listResp struct {
		Quotas []map[string]any `json:"quotas"`
		Total  int              `json:"total"`
	}
	if err := json.Unmarshal(list.Response.Body(), &listResp); err != nil {
		t.Fatalf("decode list: %v", err)
	}
	if listResp.Total != 1 || len(listResp.Quotas) != 1 || listResp.Quotas[0]["user_id"] != "u-member" || listResp.Quotas[0]["display_name"] != "Member" {
		t.Fatalf("unexpected list response: %+v", listResp)
	}

	// Team member (non-manager) -> 403 for list/put/delete.
	for _, call := range []struct {
		method string
		fn     func(*fasthttp.RequestCtx)
	}{
		{fasthttp.MethodGet, h.listMemberQuotas},
		{fasthttp.MethodPut, h.upsertMemberQuota},
		{fasthttp.MethodDelete, h.deleteMemberQuota},
	} {
		c := teamWorkspaceCtx("u-member", "team-a", call.method, "/api/member/teams/team-a/quotas/u-member", `{"max_limit":5,"reset_duration":"1d"}`)
		c.SetUserValue("user_id", "u-member")
		call.fn(c)
		if c.Response.StatusCode() != fasthttp.StatusForbidden {
			t.Fatalf("member %s quota: want 403, got %d (body=%s)", call.method, c.Response.StatusCode(), c.Response.Body())
		}
	}

	// Cross-team caller gets 404 folded.
	for _, call := range []struct {
		method string
		fn     func(*fasthttp.RequestCtx)
	}{
		{fasthttp.MethodGet, h.listMemberQuotas},
		{fasthttp.MethodPut, h.upsertMemberQuota},
		{fasthttp.MethodDelete, h.deleteMemberQuota},
	} {
		c := teamWorkspaceCtx("u-other", "team-a", call.method, "/api/member/teams/team-a/quotas/u-member", `{"max_limit":5,"reset_duration":"1d"}`)
		c.SetUserValue("user_id", "u-member")
		call.fn(c)
		if c.Response.StatusCode() != fasthttp.StatusNotFound {
			t.Fatalf("cross-team %s quota: want 404, got %d (body=%s)", call.method, c.Response.StatusCode(), c.Response.Body())
		}
	}

	// Removed target member cannot be assigned a NEW quota (404), but an existing
	// historical quota can still be deleted by the team owner.
	if err := store.UpdateTeamMemberStatus(ctx, "team-a", "u-member", tables.TeamMemberStatusRemoved); err != nil {
		t.Fatalf("mark removed: %v", err)
	}
	putRemoved := teamWorkspaceCtx("u-owner", "team-a", fasthttp.MethodPut, "/api/member/teams/team-a/quotas/u-member", `{"max_limit":5,"reset_duration":"1d"}`)
	putRemoved.SetUserValue("user_id", "u-member")
	h.upsertMemberQuota(putRemoved)
	if putRemoved.Response.StatusCode() != fasthttp.StatusNotFound {
		t.Fatalf("removed target put: want 404, got %d", putRemoved.Response.StatusCode())
	}

	// Audit trail has upsert row with actor/team and no secret sentinels.
	rows, total, err := store.ListAuditLogs(ctx, configstore.AuditLogQueryParams{Action: "team_member_quota.upsert", TeamID: "team-a"})
	if err != nil || total != 2 {
		t.Fatalf("expected two quota upsert audit rows, total=%d err=%v", total, err)
	}
	if rows[0].ActorType != tables.AuditActorTypeMember || rows[0].TeamID == nil || *rows[0].TeamID != "team-a" || rows[0].TargetID == nil || *rows[0].TargetID != "u-member" {
		t.Fatalf("unexpected upsert audit row: %+v", rows[0])
	}
	if rows[0].AfterJSON == nil || !strings.Contains(*rows[0].AfterJSON, "max_limit") {
		t.Fatalf("expected whitelisted after_json, got %v", rows[0].AfterJSON)
	}

	// Delete: missing -> 404; existing -> 200, row removed, reload called, audit written.
	delMissing := teamWorkspaceCtx("u-owner", "team-a", fasthttp.MethodDelete, "/api/member/teams/team-a/quotas/u-owner", "")
	delMissing.SetUserValue("user_id", "u-owner")
	h.deleteMemberQuota(delMissing)
	if delMissing.Response.StatusCode() != fasthttp.StatusNotFound {
		t.Fatalf("delete missing quota: want 404, got %d", delMissing.Response.StatusCode())
	}
	del := teamWorkspaceCtx("u-owner", "team-a", fasthttp.MethodDelete, "/api/member/teams/team-a/quotas/u-member", "")
	del.SetUserValue("user_id", "u-member")
	h.deleteMemberQuota(del)
	if del.Response.StatusCode() != fasthttp.StatusOK {
		t.Fatalf("owner delete quota: want 200, got %d (body=%s)", del.Response.StatusCode(), del.Response.Body())
	}
	if got, _ := store.GetTeamMemberQuota(ctx, "team-a", "u-member"); got != nil {
		t.Fatalf("quota should be deleted, got %+v", got)
	}
	delRows, delTotal, err := store.ListAuditLogs(ctx, configstore.AuditLogQueryParams{Action: "team_member_quota.delete", TeamID: "team-a"})
	if err != nil || delTotal != 1 || len(delRows) != 1 {
		t.Fatalf("expected quota delete audit row, total=%d err=%v", delTotal, err)
	}
	if !manager.has("team-a", "u-member") {
		t.Fatalf("expected reload on delete")
	}
}

func TestTeamWorkspaceQuotaLifecycleReloads(t *testing.T) {
	store, _ := seedTeamWorkspaceFixture(t)
	manager := &quotaReloadRecorder{}
	h := NewTeamWorkspaceHandler(store, manager)
	ctx := context.Background()
	now := time.Now().UTC()

	// Removing a member reloads their (now inactive) quota so governance evicts
	// the cached row; the DB row survives as history.
	if _, err := store.UpsertTeamMemberQuotaConfig(ctx, &tables.TableTeamMemberQuota{
		TeamID: "team-a", UserID: "u-member", MaxLimit: 10, ResetDuration: "1d", CreatedAt: now, LastReset: now,
	}); err != nil {
		t.Fatalf("seed quota: %v", err)
	}
	rm := teamWorkspaceCtx("u-owner", "team-a", fasthttp.MethodDelete, "/api/member/teams/team-a/members/u-member", "")
	rm.SetUserValue("user_id", "u-member")
	h.removeMember(rm)
	if rm.Response.StatusCode() != fasthttp.StatusOK {
		t.Fatalf("remove member: want 200, got %d (body=%s)", rm.Response.StatusCode(), rm.Response.Body())
	}
	if !manager.has("team-a", "u-member") {
		t.Fatalf("expected quota reload on remove member, got %v", manager.reloads)
	}
	if row, _ := store.GetTeamMemberQuota(ctx, "team-a", "u-member"); row == nil {
		t.Fatalf("quota history row must be retained after member removal")
	}

	// Approving join_team reloads a retained quota so it becomes effective when
	// the membership is active again.
	if err := store.CreateKeyRequest(ctx, &tables.TableKeyRequest{
		ID: "kr-join-quota", UserID: "u-member", TeamID: "team-a", Kind: tables.KeyRequestKindJoinTeam,
		Purpose: "rejoin", Status: tables.KeyRequestStatusPending, CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		t.Fatalf("create join request: %v", err)
	}
	approve := teamWorkspaceCtx("u-owner", "team-a", fasthttp.MethodPost, "/api/member/teams/team-a/key-requests/kr-join-quota/approve", "")
	approve.SetUserValue("req_id", "kr-join-quota")
	h.approveKeyRequest(approve)
	if approve.Response.StatusCode() != fasthttp.StatusOK {
		t.Fatalf("approve join: want 200, got %d (body=%s)", approve.Response.StatusCode(), approve.Response.Body())
	}
	if !manager.has("team-a", "u-member") {
		t.Fatalf("expected quota reload on join_team approval")
	}
}
