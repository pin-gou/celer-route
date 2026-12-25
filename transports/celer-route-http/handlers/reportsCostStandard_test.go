package handlers

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/pin-gou/celer-route/framework/configstore/tables"
	"github.com/pin-gou/celer-route/framework/logstore"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/valyala/fasthttp"
)

// fakeCostReportStore implements the narrow CostReportStore slice. It honors
// effective_from ≤ at for exact/wildcard rows so tests can pin the window-end
// pricing cutoff and exact → wildcard fallback.
type fakeCostReportStore struct {
	prices   []*tables.TableStandardPrice
	profiles map[string]*tables.TableTeamPricingProfile
	teams    map[string]*tables.TableTeam
	users    map[string]*tables.TableUser
	vks      map[string]*tables.TableVirtualKey

	priceCalls   []fakePriceCall
	profileCalls []string
}

type fakePriceCall struct {
	provider string
	model    string
	at       time.Time
}

func (s *fakeCostReportStore) GetActiveStandardPrice(_ context.Context, provider, model string, at time.Time) (*tables.TableStandardPrice, error) {
	s.priceCalls = append(s.priceCalls, fakePriceCall{provider: provider, model: model, at: at})
	var best *tables.TableStandardPrice
	for _, row := range s.prices {
		if row.Provider != provider || row.Model != model {
			continue
		}
		if !row.EffectiveFrom.IsZero() && row.EffectiveFrom.After(at) {
			continue
		}
		if best == nil || row.EffectiveFrom.After(best.EffectiveFrom) {
			best = row
		}
	}
	return best, nil
}

func (s *fakeCostReportStore) GetTeamPricingProfile(_ context.Context, teamID string) (*tables.TableTeamPricingProfile, error) {
	s.profileCalls = append(s.profileCalls, teamID)
	return s.profiles[teamID], nil
}

func (s *fakeCostReportStore) GetTeam(_ context.Context, id string) (*tables.TableTeam, error) {
	if s.teams == nil {
		return nil, nil
	}
	return s.teams[id], nil
}

func (s *fakeCostReportStore) GetUserByID(_ context.Context, id string) (*tables.TableUser, error) {
	if s.users == nil {
		return nil, nil
	}
	return s.users[id], nil
}

func (s *fakeCostReportStore) GetVirtualKey(_ context.Context, id string) (*tables.TableVirtualKey, error) {
	if s.vks == nil {
		return nil, nil
	}
	return s.vks[id], nil
}

// fakeCostLogStore implements the cost-report log store methods used by
// ReportsCostHandler. Other methods panic on the embedded nil interface, which
// catches any unexpected dependency the report grows.
type fakeCostLogStore struct {
	logstore.LogStore

	buckets     []logstore.CostAllocationBucket
	timeBuckets []logstore.CostAllocationBucket
	logs        []logstore.Log

	gotFilters     logstore.SearchFilters
	gotDimension   logstore.RankingDimension
	gotTimeFilters logstore.SearchFilters
	gotTimeDim     logstore.RankingDimension
	gotBucketSize  int64
}

func (s *fakeCostLogStore) GetCostAllocationBuckets(_ context.Context, filters logstore.SearchFilters, dimension logstore.RankingDimension) (*logstore.CostAllocationResult, error) {
	s.gotFilters = filters
	s.gotDimension = dimension
	return &logstore.CostAllocationResult{Buckets: s.buckets, Dimension: dimension}, nil
}

func (s *fakeCostLogStore) GetCostAllocationBucketsByTime(_ context.Context, filters logstore.SearchFilters, dimension logstore.RankingDimension, bucketSizeSeconds int64) (*logstore.CostAllocationResult, error) {
	s.gotTimeFilters = filters
	s.gotTimeDim = dimension
	s.gotBucketSize = bucketSizeSeconds
	return &logstore.CostAllocationResult{Buckets: s.timeBuckets, Dimension: dimension}, nil
}

func (s *fakeCostLogStore) SearchLogs(_ context.Context, _ logstore.SearchFilters, _ logstore.PaginationOptions) (*logstore.SearchResult, error) {
	return &logstore.SearchResult{
		Logs:       s.logs,
		Pagination: logstore.PaginationOptions{TotalCount: int64(len(s.logs))},
	}, nil
}

func floatPtrCostReport(v float64) *float64 { return &v }

func standardPriceRow(provider, model string, input, output float64) *tables.TableStandardPrice {
	return &tables.TableStandardPrice{
		Provider:             provider,
		Model:                model,
		InputCostPerMillion:  input,
		OutputCostPerMillion: output,
	}
}

func newSummaryCtx(dimension, priceMode string, includeActual bool) *fasthttp.RequestCtx {
	ctx := newReportsCtx()
	ctx.Request.SetRequestURI("/api/reports/cost/summary")
	ctx.QueryArgs().Set("start_time", "2026-09-01T00:00:00Z")
	ctx.QueryArgs().Set("end_time", "2026-09-30T23:59:59Z")
	ctx.QueryArgs().Set("dimension", dimension)
	if priceMode != "" {
		ctx.QueryArgs().Set("price_mode", priceMode)
	}
	if includeActual {
		ctx.QueryArgs().Set("include_actual", "true")
	}
	return ctx
}

func decodeCostReportBody(t *testing.T, body []byte) map[string]any {
	t.Helper()
	var out map[string]any
	require.NoError(t, json.Unmarshal(body, &out), "response body must be valid JSON")
	return out
}

func TestReportsCostSummaryUsesStandardBook(t *testing.T) {
	store := &fakeCostReportStore{prices: []*tables.TableStandardPrice{
		standardPriceRow("openai", "gpt-4o", 10, 20),
	}}
	ls := &fakeCostLogStore{buckets: []logstore.CostAllocationBucket{
		{DimensionID: "team-1", DimensionName: "Team One", Provider: "openai", Model: "gpt-4o",
			Requests: 2, PromptTokens: 1000, CompletionTokens: 500, TotalTokens: 1500, ActualCost: 5},
	}}
	h := &ReportsCostHandler{store: store, logStore: ls}
	ctx := newSummaryCtx("team_id", "", true)
	h.summary(ctx)

	require.Equal(t, http.StatusOK, ctx.Response.StatusCode())
	body := decodeCostReportBody(t, ctx.Response.Body())
	assert.Equal(t, "standard", body["price_mode"])
	assert.Equal(t, "2026-09-30T23:59:59Z", body["pricing_as_of"])

	// 1000*10e-6 + 500*20e-6 = 0.02
	total := body["total"].(map[string]any)
	assert.InDelta(t, 5.0, total["cost"], 1e-9, "cost keeps actual semantics")
	assert.InDelta(t, 0.02, total["cost_standard"], 1e-9)
	assert.InDelta(t, 0.02, total["cost_billed"], 1e-9)
	assert.InDelta(t, 5.0, total["cost_actual"], 1e-9)
	assert.InDelta(t, 5.0-0.02, total["delta"], 1e-9)

	rows := body["rows"].([]any)
	require.Len(t, rows, 1)
	row := rows[0].(map[string]any)
	assert.InDelta(t, 5.0, row["cost"], 1e-9)
	assert.InDelta(t, 0.02, row["cost_standard"], 1e-9)
	assert.InDelta(t, 0.02, row["cost_billed"], 1e-9)
	assert.NotContains(t, row, "cost_actual", "team rows must not leak actual")
	assert.NotContains(t, row, "delta", "team rows must not leak delta")

	// Handler asked the store for the row active at the window end.
	require.NotEmpty(t, store.priceCalls)
	assert.Equal(t, time.Date(2026, 9, 30, 23, 59, 59, 0, time.UTC), store.priceCalls[0].at)
}

func TestReportsCostSummaryPriceModeActual(t *testing.T) {
	store := &fakeCostReportStore{prices: []*tables.TableStandardPrice{
		standardPriceRow("openai", "gpt-4o", 10, 20),
	}}
	ls := &fakeCostLogStore{buckets: []logstore.CostAllocationBucket{
		{DimensionID: "u1", DimensionName: "User One", Provider: "openai", Model: "gpt-4o",
			Requests: 1, PromptTokens: 1000, CompletionTokens: 500, TotalTokens: 1500, ActualCost: 5},
	}}
	h := &ReportsCostHandler{store: store, logStore: ls}
	ctx := newSummaryCtx("user_id", "actual", false)
	h.summary(ctx)

	require.Equal(t, http.StatusOK, ctx.Response.StatusCode())
	body := decodeCostReportBody(t, ctx.Response.Body())
	assert.Equal(t, "actual", body["price_mode"])
	total := body["total"].(map[string]any)
	assert.InDelta(t, 0.02, total["cost_standard"], 1e-9, "standard view stays available")
	assert.InDelta(t, 5.0, total["cost_billed"], 1e-9, "price_mode=actual bills actual cost")
	assert.NotContains(t, body["total"], "cost_actual", "include_actual not requested")
	row := body["rows"].([]any)[0].(map[string]any)
	assert.InDelta(t, 0.02, row["cost_standard"], 1e-9)
	assert.InDelta(t, 5.0, row["cost_billed"], 1e-9)
}

func TestReportsCostSummaryIncludeActualNonTeamRow(t *testing.T) {
	store := &fakeCostReportStore{prices: []*tables.TableStandardPrice{
		standardPriceRow("openai", "gpt-4o", 10, 20),
	}}
	ls := &fakeCostLogStore{buckets: []logstore.CostAllocationBucket{
		{DimensionID: "u1", DimensionName: "User One", Provider: "openai", Model: "gpt-4o",
			Requests: 1, PromptTokens: 1000, CompletionTokens: 500, TotalTokens: 1500, ActualCost: 5},
	}}
	h := &ReportsCostHandler{store: store, logStore: ls}
	ctx := newSummaryCtx("user_id", "", true)
	h.summary(ctx)

	require.Equal(t, http.StatusOK, ctx.Response.StatusCode())
	body := decodeCostReportBody(t, ctx.Response.Body())
	row := body["rows"].([]any)[0].(map[string]any)
	assert.InDelta(t, 5.0, row["cost_actual"], 1e-9)
	assert.InDelta(t, 5.0-0.02, row["delta"], 1e-9)
}

func TestReportsCostSummaryAppliesTeamMargin(t *testing.T) {
	store := &fakeCostReportStore{
		prices: []*tables.TableStandardPrice{standardPriceRow("openai", "gpt-4o", 10, 20)},
		profiles: map[string]*tables.TableTeamPricingProfile{
			"team-1": {TeamID: "team-1", Mode: tables.TeamPricingModeStandard, MarginMultiplier: 1.5},
		},
	}
	ls := &fakeCostLogStore{buckets: []logstore.CostAllocationBucket{
		{DimensionID: "team-1", DimensionName: "Team One", Provider: "openai", Model: "gpt-4o",
			Requests: 1, PromptTokens: 1000, CompletionTokens: 500, TotalTokens: 1500, ActualCost: 5},
	}}
	h := &ReportsCostHandler{store: store, logStore: ls}
	ctx := newSummaryCtx("team_id", "", false)
	h.summary(ctx)

	require.Equal(t, http.StatusOK, ctx.Response.StatusCode())
	body := decodeCostReportBody(t, ctx.Response.Body())
	row := body["rows"].([]any)[0].(map[string]any)
	assert.InDelta(t, 0.02*1.5, row["cost_standard"], 1e-9)
	assert.InDelta(t, 0.02*1.5, row["cost_billed"], 1e-9, "standard-mode team bills standard×margin")
	total := body["total"].(map[string]any)
	assert.InDelta(t, 0.03, total["cost_standard"], 1e-9)
	assert.InDelta(t, 0.03, total["cost_billed"], 1e-9)
}

func TestReportsCostSummaryTeamProfileActualMode(t *testing.T) {
	store := &fakeCostReportStore{
		prices: []*tables.TableStandardPrice{standardPriceRow("openai", "gpt-4o", 10, 20)},
		profiles: map[string]*tables.TableTeamPricingProfile{
			"team-actual": {TeamID: "team-actual", Mode: tables.TeamPricingModeActual, MarginMultiplier: 1.5},
		},
	}
	ls := &fakeCostLogStore{buckets: []logstore.CostAllocationBucket{
		{DimensionID: "team-actual", DimensionName: "BYO Team", Provider: "openai", Model: "gpt-4o",
			Requests: 1, PromptTokens: 1000, CompletionTokens: 500, TotalTokens: 1500, ActualCost: 5},
	}}
	h := &ReportsCostHandler{store: store, logStore: ls}
	ctx := newSummaryCtx("team_id", "", false)
	h.summary(ctx)

	require.Equal(t, http.StatusOK, ctx.Response.StatusCode())
	body := decodeCostReportBody(t, ctx.Response.Body())
	row := body["rows"].([]any)[0].(map[string]any)
	assert.InDelta(t, 0.02, row["cost_standard"], 1e-9, "mode=actual applies no margin to the standard view")
	assert.InDelta(t, 5.0, row["cost_billed"], 1e-9, "mode=actual bills actual cost")
}

func TestReportsCostSummaryWildcardAndNoPriceFallback(t *testing.T) {
	t.Run("wildcard row prices unknown model", func(t *testing.T) {
		store := &fakeCostReportStore{prices: []*tables.TableStandardPrice{
			standardPriceRow("openai", standardPriceWildcardModel, 1, 2),
		}}
		ls := &fakeCostLogStore{buckets: []logstore.CostAllocationBucket{
			{DimensionID: "u1", Provider: "openai", Model: "gpt-unlisted",
				Requests: 1, PromptTokens: 1_000_000, CompletionTokens: 500_000, TotalTokens: 1_500_000, ActualCost: 0.7},
		}}
		h := &ReportsCostHandler{store: store, logStore: ls}
		ctx := newSummaryCtx("user_id", "", false)
		h.summary(ctx)

		require.Equal(t, http.StatusOK, ctx.Response.StatusCode())
		row := decodeCostReportBody(t, ctx.Response.Body())["rows"].([]any)[0].(map[string]any)
		// 1e6*1e-6 + 5e5*2e-6 = 1 + 1 = 2
		assert.InDelta(t, 2.0, row["cost_standard"], 1e-9)
		assert.InDelta(t, 2.0, row["cost_billed"], 1e-9)
	})

	t.Run("no price row falls back to actual", func(t *testing.T) {
		ls := &fakeCostLogStore{buckets: []logstore.CostAllocationBucket{
			{DimensionID: "u1", Provider: "anthropic", Model: "claude",
				Requests: 1, PromptTokens: 1000, CompletionTokens: 500, TotalTokens: 1500, ActualCost: 7.5},
		}}
		h := &ReportsCostHandler{store: &fakeCostReportStore{}, logStore: ls}
		ctx := newSummaryCtx("user_id", "", false)
		h.summary(ctx)

		require.Equal(t, http.StatusOK, ctx.Response.StatusCode())
		row := decodeCostReportBody(t, ctx.Response.Body())["rows"].([]any)[0].(map[string]any)
		assert.InDelta(t, 7.5, row["cost_standard"], 1e-9)
		assert.InDelta(t, 7.5, row["cost_billed"], 1e-9)
	})

	t.Run("nil store degrades to actual", func(t *testing.T) {
		ls := &fakeCostLogStore{buckets: []logstore.CostAllocationBucket{
			{DimensionID: "team-1", Provider: "openai", Model: "gpt-4o",
				Requests: 1, PromptTokens: 100, CompletionTokens: 10, TotalTokens: 110, ActualCost: 3},
		}}
		h := &ReportsCostHandler{logStore: ls}
		ctx := newSummaryCtx("team_id", "", false)
		h.summary(ctx)

		require.Equal(t, http.StatusOK, ctx.Response.StatusCode())
		total := decodeCostReportBody(t, ctx.Response.Body())["total"].(map[string]any)
		assert.InDelta(t, 3.0, total["cost"], 1e-9)
		assert.InDelta(t, 3.0, total["cost_standard"], 1e-9)
		assert.InDelta(t, 3.0, total["cost_billed"], 1e-9)
	})
}

func TestReportsCostSummaryPicksPriceEffectiveAtWindowEnd(t *testing.T) {
	end := time.Date(2026, 9, 30, 23, 59, 59, 0, time.UTC)
	future := standardPriceRow("openai", "gpt-4o", 100, 200)
	future.EffectiveFrom = end.Add(time.Hour)
	active := standardPriceRow("openai", "gpt-4o", 10, 20)
	active.EffectiveFrom = end.Add(-24 * time.Hour)
	store := &fakeCostReportStore{prices: []*tables.TableStandardPrice{future, active}}
	ls := &fakeCostLogStore{buckets: []logstore.CostAllocationBucket{
		{DimensionID: "u1", Provider: "openai", Model: "gpt-4o",
			Requests: 1, PromptTokens: 1000, CompletionTokens: 500, TotalTokens: 1500, ActualCost: 5},
	}}
	h := &ReportsCostHandler{store: store, logStore: ls}
	ctx := newSummaryCtx("user_id", "", false)
	h.summary(ctx)

	require.Equal(t, http.StatusOK, ctx.Response.StatusCode())
	row := decodeCostReportBody(t, ctx.Response.Body())["rows"].([]any)[0].(map[string]any)
	assert.InDelta(t, 0.02, row["cost_standard"], 1e-9, "future effective_from row must not be used")
}

func TestReportsCostByMemberAppliesTeamProfile(t *testing.T) {
	store := &fakeCostReportStore{
		prices: []*tables.TableStandardPrice{standardPriceRow("openai", "gpt-4o", 10, 20)},
		profiles: map[string]*tables.TableTeamPricingProfile{
			"team-A": {TeamID: "team-A", Mode: tables.TeamPricingModeStandard, MarginMultiplier: 2.0},
		},
	}
	ls := &fakeCostLogStore{buckets: []logstore.CostAllocationBucket{
		{DimensionID: "user-a", DimensionName: "Alice", Provider: "openai", Model: "gpt-4o",
			Requests: 1, PromptTokens: 1000, CompletionTokens: 500, TotalTokens: 1500, ActualCost: 5},
	}}
	h := &ReportsCostHandler{store: store, logStore: ls}
	ctx := newReportsCtx()
	ctx.Request.SetRequestURI("/api/reports/team/team-A/cost-by-member")
	ctx.SetUserValue("id", "team-A")
	ctx.QueryArgs().Set("start_time", "2026-09-01T00:00:00Z")
	ctx.QueryArgs().Set("end_time", "2026-09-30T23:59:59Z")
	h.costByMember(ctx)

	require.Equal(t, http.StatusOK, ctx.Response.StatusCode())
	assert.Equal(t, []string{"team-A"}, ls.gotFilters.TeamIDs)
	assert.Equal(t, logstore.RankingDimensionUser, ls.gotDimension)
	body := decodeCostReportBody(t, ctx.Response.Body())
	assert.Equal(t, "2026-09-30T23:59:59Z", body["pricing_as_of"])
	row := body["rows"].([]any)[0].(map[string]any)
	assert.InDelta(t, 0.02*2, row["cost_standard"], 1e-9)
	assert.InDelta(t, 0.02*2, row["cost_billed"], 1e-9)
	assert.NotContains(t, row, "cost_actual")
}

func TestReportsCostByVKAppliesTeamProfileAndTeamFilter(t *testing.T) {
	store := &fakeCostReportStore{
		prices: []*tables.TableStandardPrice{standardPriceRow("openai", "gpt-4o", 10, 20)},
		profiles: map[string]*tables.TableTeamPricingProfile{
			"team-A": {TeamID: "team-A", Mode: tables.TeamPricingModeStandard, MarginMultiplier: 1.5},
		},
	}
	ls := &fakeCostLogStore{buckets: []logstore.CostAllocationBucket{
		{DimensionID: "vk-a1", DimensionName: "Key A1", Provider: "openai", Model: "gpt-4o",
			Requests: 1, PromptTokens: 1000, CompletionTokens: 500, TotalTokens: 1500, ActualCost: 5},
		{DimensionID: "vk-a2", DimensionName: "Key A2", Provider: "openai", Model: "gpt-4o",
			Requests: 1, PromptTokens: 1000, CompletionTokens: 500, TotalTokens: 1500, ActualCost: 1},
		{DimensionID: "vk-b1", DimensionName: "Key B1", Provider: "openai", Model: "gpt-4o",
			Requests: 1, PromptTokens: 1000, CompletionTokens: 500, TotalTokens: 1500, ActualCost: 2},
	}}
	h := &ReportsCostHandler{store: store, logStore: ls}
	ctx := newReportsCtx()
	ctx.Request.SetRequestURI("/api/reports/team/team-A/cost-by-vk")
	ctx.SetUserValue("id", "team-A")
	ctx.QueryArgs().Set("start_time", "2026-09-01T00:00:00Z")
	ctx.QueryArgs().Set("end_time", "2026-09-30T23:59:59Z")
	h.costByVK(ctx)

	require.Equal(t, http.StatusOK, ctx.Response.StatusCode())
	assert.Equal(t, []string{"team-A"}, ls.gotFilters.TeamIDs, "cost-by-vk must filter by team at query time")
	assert.Equal(t, logstore.RankingDimensionVirtualKey, ls.gotDimension, "cost-by-vk must read the VK dimension")
	body := decodeCostReportBody(t, ctx.Response.Body())
	rows := body["rows"].([]any)
	require.Len(t, rows, 3)
	byID := map[string]map[string]any{}
	for _, raw := range rows {
		row := raw.(map[string]any)
		byID[row["id"].(string)] = row
	}
	rowA1 := byID["vk-a1"]
	require.NotNil(t, rowA1)
	assert.InDelta(t, 0.03, rowA1["cost_standard"], 1e-9)
	assert.InDelta(t, 0.03, rowA1["cost_billed"], 1e-9)
	assert.NotContains(t, rowA1, "cost_actual")
}

func TestReportsCostDetailsAppliesLogTeamProfile(t *testing.T) {
	teamA := "team-A"
	teamB := "team-B"
	store := &fakeCostReportStore{
		prices: []*tables.TableStandardPrice{standardPriceRow("openai", "gpt-4o", 10, 20)},
		profiles: map[string]*tables.TableTeamPricingProfile{
			"team-A": {TeamID: "team-A", Mode: tables.TeamPricingModeStandard, MarginMultiplier: 2.0},
		},
	}
	ls := &fakeCostLogStore{logs: []logstore.Log{
		{ID: "log-a", Timestamp: time.Date(2026, 9, 2, 1, 0, 0, 0, time.UTC), Provider: "openai", Model: "gpt-4o",
			TeamID: &teamA, Status: "success", PromptTokens: 1000, CompletionTokens: 500, TotalTokens: 1500,
			Cost: floatPtrCostReport(5), CostAccuracy: logstore.CostAccuracyProviderReported},
		{ID: "log-b", Timestamp: time.Date(2026, 9, 2, 2, 0, 0, 0, time.UTC), Provider: "openai", Model: "gpt-4o",
			TeamID: &teamB, Status: "success", PromptTokens: 1000, CompletionTokens: 500, TotalTokens: 1500,
			Cost: floatPtrCostReport(1)},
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
	assert.Equal(t, "2026-09-30T23:59:59Z", body["pricing_as_of"])
	rows := body["page"].(map[string]any)["rows"].([]any)
	require.Len(t, rows, 2)
	rowA := rows[0].(map[string]any)
	assert.InDelta(t, 5.0, rowA["cost_actual"], 1e-9)
	assert.InDelta(t, 0.02*2, rowA["cost_standard"], 1e-9)
	assert.InDelta(t, 0.02*2, rowA["cost_billed"], 1e-9)
	assert.Equal(t, logstore.CostAccuracyProviderReported, rowA["cost_accuracy"])
	rowB := rows[1].(map[string]any)
	assert.InDelta(t, 0.02, rowB["cost_standard"], 1e-9)
	assert.InDelta(t, 0.02, rowB["cost_billed"], 1e-9)
}

func TestReportsCostTrendReturnsStandardAndBilledFields(t *testing.T) {
	start := time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)
	end := time.Date(2026, 9, 2, 1, 0, 0, 0, time.UTC) // 25h → hourly buckets
	bucketTS := time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)
	store := &fakeCostReportStore{
		prices: []*tables.TableStandardPrice{standardPriceRow("openai", "gpt-4o", 10, 20)},
		profiles: map[string]*tables.TableTeamPricingProfile{
			"team-1": {TeamID: "team-1", Mode: tables.TeamPricingModeStandard, MarginMultiplier: 2.0},
		},
	}
	ls := &fakeCostLogStore{timeBuckets: []logstore.CostAllocationBucket{
		{BucketTimestamp: &bucketTS, DimensionID: "team-1", DimensionName: "Team One",
			Provider: "openai", Model: "gpt-4o",
			Requests: 1, PromptTokens: 1000, CompletionTokens: 500, TotalTokens: 1500, ActualCost: 5},
	}}
	h := &ReportsCostHandler{store: store, logStore: ls}
	ctx := newReportsCtx()
	ctx.Request.SetRequestURI("/api/reports/cost/trend")
	ctx.QueryArgs().Set("start_time", start.Format(time.RFC3339))
	ctx.QueryArgs().Set("end_time", end.Format(time.RFC3339))
	ctx.QueryArgs().Set("dimension", "team_id")
	h.trend(ctx)

	require.Equal(t, http.StatusOK, ctx.Response.StatusCode())
	body := decodeCostReportBody(t, ctx.Response.Body())
	assert.Equal(t, "2026-09-02T01:00:00Z", body["pricing_as_of"])
	assert.InDelta(t, 0.02*2, body["cost_standard"], 1e-9)
	assert.InDelta(t, 0.02*2, body["cost_billed"], 1e-9)
	assert.Equal(t, logstore.RankingDimensionTeam, ls.gotTimeDim)
	assert.Equal(t, int64(3600), ls.gotBucketSize)
	series := body["series"].(map[string]any)
	require.NotEmpty(t, series["buckets"])
}
