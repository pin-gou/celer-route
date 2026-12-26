package handlers

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/pin-gou/celer-route/framework/configstore/tables"
	"github.com/valyala/fasthttp"
)

// TestMemberQuotaReturnsOwnTeamMemberQuotasForActiveTeamsOnly pins the D5
// member read-only view: only the caller's own quota rows for teams where the
// caller is currently an active member are returned; foreign users and
// invited/removed/foreign teams never leak, and no provider key metadata is
// present.
func TestMemberQuotaReturnsOwnTeamMemberQuotasForActiveTeamsOnly(t *testing.T) {
	now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	store := &fakeMemberPortalStore{
		memberships: []tables.TableTeamMember{
			{TeamID: "team-a", UserID: "u-1", Status: tables.TeamMemberStatusActive},
			{TeamID: "team-b", UserID: "u-1", Status: tables.TeamMemberStatusInvited},
			{TeamID: "team-c", UserID: "u-1", Status: tables.TeamMemberStatusRemoved},
			{TeamID: "team-d", UserID: "u-2", Status: tables.TeamMemberStatusActive},
		},
		teams: map[string]tables.TableTeam{
			"team-a": {ID: "team-a", Name: "Alpha Team"},
			"team-b": {ID: "team-b", Name: "Beta Team"},
			"team-c": {ID: "team-c", Name: "Gamma Team"},
			"team-d": {ID: "team-d", Name: "Delta Team"},
		},
		teamMemberQuotas: []tables.TableTeamMemberQuota{
			{ID: "q-a", TeamID: "team-a", UserID: "u-1", MaxLimit: 25, CurrentUsage: 7.5, ResetDuration: "1d", LastReset: now, UpdatedAt: now},
			{ID: "q-b", TeamID: "team-b", UserID: "u-1", MaxLimit: 99, CurrentUsage: 0, ResetDuration: "1d", LastReset: now, UpdatedAt: now},
			{ID: "q-c", TeamID: "team-c", UserID: "u-1", MaxLimit: 88, CurrentUsage: 0, ResetDuration: "1d", LastReset: now, UpdatedAt: now},
			{ID: "q-other", TeamID: "team-a", UserID: "u-2", MaxLimit: 77, CurrentUsage: 0, ResetDuration: "1d", LastReset: now, UpdatedAt: now},
		},
	}
	h := &MemberPortalHandler{store: store}
	ctx := newMemberQuotaCtx("u-1")
	h.quota(ctx)

	if ctx.Response.StatusCode() != fasthttp.StatusOK {
		t.Fatalf("want 200, got %d (body=%s)", ctx.Response.StatusCode(), ctx.Response.Body())
	}
	var resp struct {
		UserID           string `json:"user_id"`
		TeamMemberQuotas []struct {
			QuotaID       string  `json:"quota_id"`
			TeamID        string  `json:"team_id"`
			TeamName      string  `json:"team_name"`
			MaxLimit      float64 `json:"max_limit"`
			CurrentUsage  float64 `json:"current_usage"`
			ResetDuration string  `json:"reset_duration"`
		} `json:"team_member_quotas"`
		TeamMemberQuotaNote string `json:"team_member_quota_note"`
		Note                string `json:"note"`
	}
	if err := json.Unmarshal(ctx.Response.Body(), &resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if resp.UserID != "u-1" {
		t.Fatalf("unexpected user_id: %q", resp.UserID)
	}
	if resp.TeamMemberQuotas == nil || len(resp.TeamMemberQuotas) != 1 {
		t.Fatalf("want exactly one own active-team quota, got %+v (body=%s)", resp.TeamMemberQuotas, ctx.Response.Body())
	}
	q := resp.TeamMemberQuotas[0]
	if q.QuotaID != "q-a" || q.TeamID != "team-a" || q.TeamName != "Alpha Team" || q.MaxLimit != 25 || q.CurrentUsage != 7.5 || q.ResetDuration != "1d" {
		t.Fatalf("unexpected quota view: %+v", q)
	}
	if resp.TeamMemberQuotaNote == "" || resp.Note != memberQuotaNote {
		t.Fatalf("expected both notes, got team_note=%q note=%q", resp.TeamMemberQuotaNote, resp.Note)
	}
	body := string(ctx.Response.Body())
	for _, forbidden := range []string{"q-b", "q-c", "q-other", "Beta Team", "Gamma Team", "Delta Team", "u-2"} {
		if strings.Contains(body, forbidden) {
			t.Fatalf("response leaked non-active/foreign/other-user data %q: %s", forbidden, body)
		}
	}
	for _, sensitive := range []string{"provider_config", "api_key", "secret", "password"} {
		if strings.Contains(strings.ToLower(body), sensitive) {
			t.Fatalf("response unexpectedly contains %q: %s", sensitive, body)
		}
	}
}
