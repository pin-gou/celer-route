package handlers

import (
	"net/http"
	"testing"
	"time"

	"github.com/pin-gou/celer-route/framework/configstore/tables"
	"github.com/pin-gou/celer-route/framework/logstore"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestReportsCostSummaryVirtualKeyDimension(t *testing.T) {
	store := &fakeCostReportStore{prices: []*tables.TableStandardPrice{
		standardPriceRow("openai", "gpt-4o", 10, 20),
	}}
	ls := &fakeCostLogStore{buckets: []logstore.CostAllocationBucket{
		{DimensionID: "vk-1", DimensionName: "Key One", Provider: "openai", Model: "gpt-4o",
			Requests: 1, PromptTokens: 1000, CompletionTokens: 500, TotalTokens: 1500, ActualCost: 5},
	}}
	h := &ReportsCostHandler{store: store, logStore: ls}
	ctx := newSummaryCtx("virtual_key_id", "", false)
	h.summary(ctx)

	require.Equal(t, http.StatusOK, ctx.Response.StatusCode())
	assert.Equal(t, logstore.RankingDimensionVirtualKey, ls.gotDimension)
	body := decodeCostReportBody(t, ctx.Response.Body())
	assert.Equal(t, "virtual_key_id", body["dimension"])
	rows := body["rows"].([]any)
	require.Len(t, rows, 1)
	row := rows[0].(map[string]any)
	assert.Equal(t, "vk-1", row["id"])
	assert.Equal(t, "Key One", row["name"])
	assert.InDelta(t, 0.02, row["cost_standard"], 1e-9)
}

func TestReportsCostSummaryProviderDimensionReturnsProviderRows(t *testing.T) {
	store := &fakeCostReportStore{prices: []*tables.TableStandardPrice{
		standardPriceRow("openai", "gpt-4o", 10, 20),
	}}
	ls := &fakeCostLogStore{buckets: []logstore.CostAllocationBucket{
		{DimensionID: "openai", DimensionName: "openai", Provider: "openai", Model: "gpt-4o",
			Requests: 2, PromptTokens: 1000, CompletionTokens: 500, TotalTokens: 1500, ActualCost: 5},
		{DimensionID: "anthropic", DimensionName: "anthropic", Provider: "anthropic", Model: "claude",
			Requests: 1, PromptTokens: 100, CompletionTokens: 50, TotalTokens: 150, ActualCost: 1},
	}}
	h := &ReportsCostHandler{store: store, logStore: ls}
	ctx := newSummaryCtx("provider", "", false)
	h.summary(ctx)

	require.Equal(t, http.StatusOK, ctx.Response.StatusCode())
	assert.Equal(t, logstore.RankingDimensionProvider, ls.gotDimension, "provider dimension must use real provider ranking")
	body := decodeCostReportBody(t, ctx.Response.Body())
	rows := body["rows"].([]any)
	require.Len(t, rows, 2)
	ids := map[string]bool{}
	for _, raw := range rows {
		row := raw.(map[string]any)
		ids[row["id"].(string)] = true
	}
	assert.True(t, ids["openai"], "provider rows must be keyed by provider")
	assert.True(t, ids["anthropic"])
}

func TestReportsCostSummaryResolvesMemberAndTeamNames(t *testing.T) {
	userID := "user-1"
	store := &fakeCostReportStore{
		prices: []*tables.TableStandardPrice{standardPriceRow("openai", "gpt-4o", 10, 20)},
		teams:  map[string]*tables.TableTeam{"team-1": {ID: "team-1", Name: "Team One"}},
		users:  map[string]*tables.TableUser{userID: {ID: userID, DisplayName: "Alice", Email: "alice@example.com"}},
		vks:    map[string]*tables.TableVirtualKey{"vk-1": {ID: "vk-1", Name: "Alice Key"}},
	}
	cases := map[string]struct {
		id   string
		want string
	}{
		"user_id":        {userID, "Alice"},
		"team_id":        {"team-1", "Team One"},
		"virtual_key_id": {"vk-1", "Alice Key"},
	}
	for dim, tc := range cases {
		ls := &fakeCostLogStore{buckets: []logstore.CostAllocationBucket{
			{DimensionID: tc.id, Provider: "openai", Model: "gpt-4o",
				Requests: 1, PromptTokens: 1000, CompletionTokens: 500, TotalTokens: 1500, ActualCost: 5},
		}}
		h := &ReportsCostHandler{store: store, logStore: ls}
		ctx := newSummaryCtx(dim, "", false)
		h.summary(ctx)
		require.Equal(t, http.StatusOK, ctx.Response.StatusCode())
		body := decodeCostReportBody(t, ctx.Response.Body())
		rows := body["rows"].([]any)
		require.Len(t, rows, 1)
		assert.Equal(t, tc.want, rows[0].(map[string]any)["name"], "dimension %s must resolve a readable name", dim)
	}
}

func TestReportsCostDetailsIncludesReadableAttribution(t *testing.T) {
	teamID := "team-1"
	userID := "user-1"
	vkID := "vk-1"
	store := &fakeCostReportStore{
		prices: []*tables.TableStandardPrice{standardPriceRow("openai", "gpt-4o", 10, 20)},
		teams:  map[string]*tables.TableTeam{teamID: {ID: teamID, Name: "Team One"}},
		users:  map[string]*tables.TableUser{userID: {ID: userID, Email: "alice@example.com", DisplayName: "Alice"}},
		vks:    map[string]*tables.TableVirtualKey{vkID: {ID: vkID, Name: "Alice Key"}},
	}
	ls := &fakeCostLogStore{logs: []logstore.Log{
		{ID: "log-1", Timestamp: time.Date(2026, 9, 2, 1, 0, 0, 0, time.UTC), Provider: "openai", Model: "gpt-4o",
			TeamID: &teamID, UserID: &userID, VirtualKeyID: &vkID, Status: "success",
			PromptTokens: 1000, CompletionTokens: 500, TotalTokens: 1500,
			Cost: floatPtrCostReport(5), CostAccuracy: logstore.CostAccuracyGatewayEstimated},
	}}
	h := &ReportsCostHandler{store: store, logStore: ls}
	ctx := newReportsCtx()
	ctx.Request.SetRequestURI("/api/reports/cost/details")
	ctx.QueryArgs().Set("start_time", "2026-09-01T00:00:00Z")
	ctx.QueryArgs().Set("end_time", "2026-09-30T23:59:59Z")
	ctx.QueryArgs().Set("dimension", "provider")
	h.details(ctx)

	require.Equal(t, http.StatusOK, ctx.Response.StatusCode())
	body := decodeCostReportBody(t, ctx.Response.Body())
	rows := body["page"].(map[string]any)["rows"].([]any)
	require.Len(t, rows, 1)
	row := rows[0].(map[string]any)
	assert.Equal(t, "Team One", row["team_name"])
	assert.Equal(t, "Alice", row["user_name"])
	assert.Equal(t, "Alice Key", row["virtual_key_name"])
	assert.InDelta(t, 5.0, row["cost_actual"], 1e-9)
	assert.InDelta(t, 0.02, row["cost_standard"], 1e-9)
	assert.Equal(t, logstore.CostAccuracyGatewayEstimated, row["cost_accuracy"])
}

func TestReportsCostByVKResolvesReadableName(t *testing.T) {
	vkID := "vk-1"
	store := &fakeCostReportStore{
		prices: []*tables.TableStandardPrice{standardPriceRow("openai", "gpt-4o", 10, 20)},
		vks:    map[string]*tables.TableVirtualKey{vkID: {ID: vkID, Name: "Resolved Key"}},
	}
	ls := &fakeCostLogStore{buckets: []logstore.CostAllocationBucket{
		{DimensionID: vkID, Provider: "openai", Model: "gpt-4o",
			Requests: 1, PromptTokens: 1000, CompletionTokens: 500, TotalTokens: 1500, ActualCost: 5},
	}}
	h := &ReportsCostHandler{store: store, logStore: ls}
	ctx := newReportsCtx()
	ctx.Request.SetRequestURI("/api/reports/team/team-A/cost-by-vk")
	ctx.SetUserValue("id", "team-A")
	ctx.QueryArgs().Set("start_time", "2026-09-01T00:00:00Z")
	ctx.QueryArgs().Set("end_time", "2026-09-30T23:59:59Z")
	h.costByVK(ctx)

	require.Equal(t, http.StatusOK, ctx.Response.StatusCode())
	body := decodeCostReportBody(t, ctx.Response.Body())
	rows := body["rows"].([]any)
	require.Len(t, rows, 1)
	row := rows[0].(map[string]any)
	assert.Equal(t, vkID, row["id"])
	assert.Equal(t, "Resolved Key", row["name"])
}
