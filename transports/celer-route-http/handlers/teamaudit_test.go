package handlers

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/fasthttp/router"
	"github.com/pin-gou/celer-route/framework/configstore/tables"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/valyala/fasthttp"
)

func seedTeamAuditFixture(t *testing.T) (*TeamWorkspaceHandler, *router.Router) {
	t.Helper()
	store, h := seedTeamWorkspaceFixture(t)
	ctx := context.Background()
	now := time.Now().UTC()
	rows := []*tables.TableAuditLog{
		{
			ID: "audit-team-a", ActorType: tables.AuditActorTypeMember, ActorID: "u-owner",
			ActorEmail: strPtrForTest("owner@example.com"), Action: "invitation.create",
			TargetType: "invitation", TargetID: strPtrForTest("inv-1"), TeamID: strPtrForTest("team-a"),
			Summary: "team-a action", CreatedAt: now.Add(-3 * time.Minute),
		},
		{
			ID: "audit-team-a-2", ActorType: tables.AuditActorTypeAdmin, ActorID: "admin",
			Action: "virtual_key.rotate", TargetType: "virtual_key", TargetID: strPtrForTest("vk-1"),
			TeamID: strPtrForTest("team-a"), Summary: "team-a admin action", CreatedAt: now.Add(-2 * time.Minute),
		},
		{
			ID: "audit-team-b", ActorType: tables.AuditActorTypeMember, ActorID: "u-other",
			Action: "invitation.create", TargetType: "invitation", TargetID: strPtrForTest("inv-b"),
			TeamID: strPtrForTest("team-b"), Summary: "team-b secret", CreatedAt: now.Add(-1 * time.Minute),
		},
		{
			ID: "audit-global", ActorType: tables.AuditActorTypeAdmin, ActorID: "admin",
			Action: "provider_key.rotate", TargetType: "provider_key", TargetID: strPtrForTest("key-1"),
			Summary: "global action", CreatedAt: now,
		},
	}
	for _, row := range rows {
		require.NoError(t, store.CreateAuditLog(ctx, row))
	}
	return h, router.New()
}

func teamAuditCtx(userID, teamID, query string, id string) *fasthttp.RequestCtx {
	uri := "/api/member/teams/" + teamID + "/audit-logs"
	if query != "" {
		uri += "?" + query
	}
	ctx := teamWorkspaceCtx(userID, teamID, fasthttp.MethodGet, uri, "")
	if id != "" {
		ctx.SetUserValue("id", id)
	}
	return ctx
}

func decodeTeamAuditList(t *testing.T, ctx *fasthttp.RequestCtx) (map[string]any, []map[string]any) {
	t.Helper()
	var resp struct {
		Total     int64            `json:"total"`
		AuditLogs []map[string]any `json:"audit_logs"`
	}
	require.NoError(t, json.Unmarshal(ctx.Response.Body(), &resp), "body=%s", ctx.Response.Body())
	meta := map[string]any{"total": resp.Total}
	return meta, resp.AuditLogs
}

func TestTeamAuditLogsPermissionMatrixAndScopeIsolation(t *testing.T) {
	h, _ := seedTeamAuditFixture(t)

	// Owner/admin can read their team's rows only.
	for _, user := range []string{"u-owner", "u-admin"} {
		ctx := teamAuditCtx(user, "team-a", "team_id=team-b", "")
		h.teamAuditList(ctx)
		require.Equal(t, fasthttp.StatusOK, ctx.Response.StatusCode(), "body=%s", ctx.Response.Body())
		meta, rows := decodeTeamAuditList(t, ctx)
		assert.EqualValues(t, 2, meta["total"])
		require.Len(t, rows, 2)
		for _, row := range rows {
			assert.Equal(t, "team-a", row["team_id"], "client team_id filter must be ignored and forced to path team")
			assert.NotEqual(t, "audit-team-b", row["id"])
			assert.NotEqual(t, "audit-global", row["id"])
		}
		// Newest first within the team.
		assert.Equal(t, "audit-team-a-2", rows[0]["id"])
	}

	// Ordinary member gets 403.
	memberCtx := teamAuditCtx("u-member", "team-a", "", "")
	h.teamAuditList(memberCtx)
	assert.Equal(t, fasthttp.StatusForbidden, memberCtx.Response.StatusCode())

	// Non-member, cross-team and unknown team all fold to 404.
	for _, tc := range []struct {
		name, userID, teamID string
	}{
		{"non-member", "u-new", "team-a"},
		{"cross-team", "u-other", "team-a"},
		{"unknown team", "u-owner", "team-missing"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := teamAuditCtx(tc.userID, tc.teamID, "", "")
			h.teamAuditList(ctx)
			assert.Equal(t, fasthttp.StatusNotFound, ctx.Response.StatusCode())
		})
	}

	// Missing session is 401.
	noSession := teamAuditCtx("", "team-a", "", "")
	h.teamAuditList(noSession)
	assert.Equal(t, fasthttp.StatusUnauthorized, noSession.Response.StatusCode())

	// Detail: in-team row allowed for owner/admin; cross-team, global and missing are 404; member is 403.
	okCtx := teamAuditCtx("u-owner", "team-a", "", "audit-team-a")
	h.teamAuditGet(okCtx)
	require.Equal(t, fasthttp.StatusOK, okCtx.Response.StatusCode(), "body=%s", okCtx.Response.Body())

	adminDetail := teamAuditCtx("u-admin", "team-a", "", "audit-team-a-2")
	h.teamAuditGet(adminDetail)
	assert.Equal(t, fasthttp.StatusOK, adminDetail.Response.StatusCode())

	for _, id := range []string{"audit-team-b", "audit-global", "missing-id"} {
		ctx := teamAuditCtx("u-owner", "team-a", "", id)
		h.teamAuditGet(ctx)
		assert.Equal(t, fasthttp.StatusNotFound, ctx.Response.StatusCode(), "detail id=%s should fold to 404", id)
	}
	memberDetail := teamAuditCtx("u-member", "team-a", "", "audit-team-a")
	h.teamAuditGet(memberDetail)
	assert.Equal(t, fasthttp.StatusForbidden, memberDetail.Response.StatusCode())
}

func TestTeamAuditLogsFiltersActionActorAndTime(t *testing.T) {
	h, _ := seedTeamAuditFixture(t)

	ctx := teamAuditCtx("u-owner", "team-a", "action=virtual_key.rotate", "")
	h.teamAuditList(ctx)
	require.Equal(t, fasthttp.StatusOK, ctx.Response.StatusCode())
	meta, rows := decodeTeamAuditList(t, ctx)
	assert.EqualValues(t, 1, meta["total"])
	require.Len(t, rows, 1)
	assert.Equal(t, "audit-team-a-2", rows[0]["id"])

	ctx = teamAuditCtx("u-owner", "team-a", "actor_email=owner@example.com", "")
	h.teamAuditList(ctx)
	require.Equal(t, fasthttp.StatusOK, ctx.Response.StatusCode())
	meta, rows = decodeTeamAuditList(t, ctx)
	assert.EqualValues(t, 1, meta["total"])
	assert.Equal(t, "audit-team-a", rows[0]["id"])

	// Malformed time returns 400.
	bad := teamAuditCtx("u-owner", "team-a", "start_time=not-a-time", "")
	h.teamAuditList(bad)
	assert.Equal(t, fasthttp.StatusBadRequest, bad.Response.StatusCode())
}

func TestTeamAuditLogsRegisterRoutes(t *testing.T) {
	h, r := seedTeamAuditFixture(t)
	memberMW := func(next fasthttp.RequestHandler) fasthttp.RequestHandler { return next }
	h.registerTeamAuditRoutes(r, memberMW)
	// Smoke: both routes are registered without panicking (static path + detail wildcard).
	assert.NotNil(t, r)
}
