package handlers

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/pin-gou/celer-route/core/schemas"
	"github.com/pin-gou/celer-route/framework/configstore"
	"github.com/pin-gou/celer-route/framework/configstore/tables"
	"github.com/pin-gou/celer-route/framework/logstore"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/valyala/fasthttp"
)

func seedTeamBillingFixture(t *testing.T) (configstore.ConfigStore, *TeamWorkspaceHandler, logstore.LogStore) {
	t.Helper()
	store, h := seedTeamWorkspaceFixture(t)
	ls := newMemberLogsSQLiteStore(t)
	h.SetLogStore(ls)
	return store, h, ls
}

func billingPtr[T any](v T) *T { return &v }

func seedBillingStandardPrice(t *testing.T, store configstore.ConfigStore, provider, model string, input, output float64, effectiveFrom time.Time) {
	t.Helper()
	row := &tables.TableStandardPrice{
		Provider:             provider,
		Model:                model,
		Currency:             "USD",
		InputCostPerMillion:  input,
		OutputCostPerMillion: output,
		EffectiveFrom:        effectiveFrom,
	}
	require.NoError(t, store.CreateStandardPrice(context.Background(), row))
}

func seedBillingProfile(t *testing.T, store configstore.ConfigStore, teamID, mode string, margin float64) {
	t.Helper()
	require.NoError(t, store.UpsertTeamPricingProfile(context.Background(), &tables.TableTeamPricingProfile{
		TeamID:           teamID,
		Mode:             mode,
		MarginMultiplier: margin,
	}))
}

func seedBillingLog(t *testing.T, ls logstore.LogStore, log *logstore.Log) {
	t.Helper()
	if log.Object == "" {
		log.Object = "chat.completion"
	}
	if log.Status == "" {
		log.Status = "success"
	}
	if log.CreatedAt.IsZero() {
		log.CreatedAt = log.Timestamp
	}
	require.NoError(t, ls.Create(context.Background(), log))
}

func newBillingLog(id, teamID, teamName, userID, userName, vkID, vkName, provider, model string, ts time.Time, prompt, completion, cached int, cost float64) *logstore.Log {
	log := &logstore.Log{
		ID:               id,
		Timestamp:        ts,
		Object:           "chat.completion",
		Provider:         provider,
		Model:            model,
		Status:           "success",
		PromptTokens:     prompt,
		CompletionTokens: completion,
		CachedReadTokens: cached,
		TotalTokens:      prompt + completion + cached,
		Cost:             billingPtr(cost),
		CostAccuracy:     logstore.CostAccuracyProviderReported,
	}
	if teamID != "" {
		log.TeamID = billingPtr(teamID)
		log.TeamName = billingPtr(teamName)
	}
	if userID != "" {
		log.UserID = billingPtr(userID)
		if userName != "" {
			log.UserName = billingPtr(userName)
		}
	}
	if vkID != "" {
		log.VirtualKeyID = billingPtr(vkID)
		log.VirtualKeyName = billingPtr(vkName)
	}
	return log
}

func billingCtx(t *testing.T, userID, teamID, uri string) *fasthttp.RequestCtx {
	t.Helper()
	ctx := teamWorkspaceCtx(userID, teamID, fasthttp.MethodGet, uri, "")
	return ctx
}

func decodeBillingBody(t *testing.T, ctx *fasthttp.RequestCtx) map[string]any {
	t.Helper()
	var out map[string]any
	require.NoError(t, json.Unmarshal(ctx.Response.Body(), &out), "body=%s", ctx.Response.Body())
	return out
}

func TestTeamBillingAuthorizationMatrix(t *testing.T) {
	_, h, _ := seedTeamBillingFixture(t)

	endpoints := []struct {
		name string
		call func(*fasthttp.RequestCtx)
	}{
		{"summary", h.billingSummary},
		{"trend", h.billingTrend},
		{"details", h.billingDetails},
		{"by-member", h.billingByMember},
		{"by-vk", h.billingByVK},
		{"by-provider", h.billingByProvider},
		{"by-model", h.billingByModel},
		{"forecast", h.billingForecast},
		{"statement", h.billingStatement},
		{"statement.csv", h.billingStatementCSV},
	}

	cases := []struct {
		name       string
		userID     string
		teamID     string
		wantStatus int
	}{
		{"owner allowed", "u-owner", "team-a", fasthttp.StatusOK},
		{"admin allowed", "u-admin", "team-a", fasthttp.StatusOK},
		{"member forbidden", "u-member", "team-a", fasthttp.StatusForbidden},
		{"non-member folded 404", "u-new", "team-a", fasthttp.StatusNotFound},
		{"cross-team folded 404", "u-other", "team-a", fasthttp.StatusNotFound},
		{"unknown team folded 404", "u-owner", "team-missing", fasthttp.StatusNotFound},
	}
	for _, ep := range endpoints {
		for _, tc := range cases {
			t.Run(ep.name+"/"+tc.name, func(t *testing.T) {
				ctx := billingCtx(t, tc.userID, tc.teamID, "/api/member/teams/"+tc.teamID+"/billing")
				ep.call(ctx)
				assert.Equal(t, tc.wantStatus, ctx.Response.StatusCode(), "body=%s", ctx.Response.Body())
			})
		}
	}

	ctx := billingCtx(t, "", "team-a", "/api/member/teams/team-a/billing/summary")
	h.billingSummary(ctx)
	assert.Equal(t, fasthttp.StatusUnauthorized, ctx.Response.StatusCode())
}

func TestTeamBillingSummaryStandardMarginAndDelta(t *testing.T) {
	store, h, ls := seedTeamBillingFixture(t)
	base := time.Date(2026, 11, 15, 12, 0, 0, 0, time.UTC)
	windowEnd := time.Date(2026, 11, 30, 23, 59, 59, 0, time.UTC)
	seedBillingStandardPrice(t, store, "openai", "gpt-4o", 10, 20, base.Add(-48*time.Hour))
	// A future version must not be selected for a window ending before it.
	seedBillingStandardPrice(t, store, "openai", "gpt-4o", 100, 200, windowEnd.Add(time.Hour))
	seedBillingProfile(t, store, "team-a", tables.TeamPricingModeStandard, 1.5)
	seedBillingLog(t, ls, newBillingLog("log-1", "team-a", "Team A", "u-member", "Member", "vk-a", "Team A Key", "openai", "gpt-4o", base, 1000, 500, 0, 5.0))

	ctx := billingCtx(t, "u-owner", "team-a", "/api/member/teams/team-a/billing/summary")
	ctx.QueryArgs().Set("start_time", "2026-11-01T00:00:00Z")
	ctx.QueryArgs().Set("end_time", "2026-11-30T23:59:59Z")
	h.billingSummary(ctx)

	require.Equal(t, fasthttp.StatusOK, ctx.Response.StatusCode(), "body=%s", ctx.Response.Body())
	body := decodeBillingBody(t, ctx)
	assert.Equal(t, "team-a", body["team_id"])
	assert.Equal(t, "USD", body["currency"])
	assert.Equal(t, "standard", body["price_mode"])
	assert.Equal(t, "2026-11-30T23:59:59Z", body["pricing_as_of"])
	assert.Equal(t, true, body["available"])

	profile := body["pricing_profile"].(map[string]any)
	assert.Equal(t, "standard", profile["mode"])
	assert.InDelta(t, 1.5, profile["margin_multiplier"], 1e-9)
	assert.Equal(t, true, profile["configured"])

	total := body["total"].(map[string]any)
	assert.InDelta(t, int64(1), total["requests"], 0)
	assert.InDelta(t, int64(1500), total["tokens"], 0)
	assert.InDelta(t, int64(1000), total["prompt_tokens"], 0)
	assert.InDelta(t, int64(500), total["completion_tokens"], 0)
	// 1000*10e-6 + 500*20e-6 = 0.02; standard × 1.5 = 0.03.
	assert.InDelta(t, 0.03, total["cost_standard"], 1e-9)
	assert.InDelta(t, 0.03, total["cost_billed"], 1e-9)
	assert.InDelta(t, 5.0, total["cost_actual"], 1e-9)
	assert.InDelta(t, 5.0-0.03, total["delta"], 1e-9)
	assert.Equal(t, false, body["standard_price_fallback"])
	assert.InDelta(t, int64(0), body["unpriced_requests"], 0)

	basis := body["billing_basis"].(map[string]any)
	assert.Equal(t, "actual", basis["budget_deduction"])
	assert.Equal(t, "USD", basis["currency"])
}

func TestTeamBillingSummaryActualModeProfile(t *testing.T) {
	store, h, ls := seedTeamBillingFixture(t)
	base := time.Date(2026, 11, 15, 12, 0, 0, 0, time.UTC)
	seedBillingStandardPrice(t, store, "openai", "gpt-4o", 10, 20, base.Add(-48*time.Hour))
	seedBillingProfile(t, store, "team-a", tables.TeamPricingModeActual, 1.5)
	seedBillingLog(t, ls, newBillingLog("log-1", "team-a", "Team A", "u-member", "Member", "", "", "openai", "gpt-4o", base, 1000, 500, 0, 5.0))

	ctx := billingCtx(t, "u-owner", "team-a", "/api/member/teams/team-a/billing/summary")
	ctx.QueryArgs().Set("start_time", "2026-11-01T00:00:00Z")
	ctx.QueryArgs().Set("end_time", "2026-11-30T23:59:59Z")
	h.billingSummary(ctx)

	require.Equal(t, fasthttp.StatusOK, ctx.Response.StatusCode(), "body=%s", ctx.Response.Body())
	body := decodeBillingBody(t, ctx)
	assert.Equal(t, "actual", body["price_mode"])
	profile := body["pricing_profile"].(map[string]any)
	assert.Equal(t, "actual", profile["mode"])
	total := body["total"].(map[string]any)
	// mode=actual does not apply margin to the standard view, and bills actual.
	assert.InDelta(t, 0.02, total["cost_standard"], 1e-9)
	assert.InDelta(t, 5.0, total["cost_billed"], 1e-9)
	assert.InDelta(t, 5.0, total["cost_actual"], 1e-9)
	assert.InDelta(t, 4.98, total["delta"], 1e-9)
}

func TestTeamBillingSummaryWildcardAndNoPriceFallback(t *testing.T) {
	t.Run("wildcard price row", func(t *testing.T) {
		store, h, ls := seedTeamBillingFixture(t)
		base := time.Date(2026, 11, 15, 12, 0, 0, 0, time.UTC)
		seedBillingStandardPrice(t, store, "openai", standardPriceWildcardModel, 1, 2, base.Add(-48*time.Hour))
		seedBillingLog(t, ls, newBillingLog("log-1", "team-a", "Team A", "u-member", "Member", "", "", "openai", "gpt-unlisted", base, 1_000_000, 500_000, 0, 0.7))

		ctx := billingCtx(t, "u-owner", "team-a", "/api/member/teams/team-a/billing/summary")
		ctx.QueryArgs().Set("start_time", "2026-11-01T00:00:00Z")
		ctx.QueryArgs().Set("end_time", "2026-11-30T23:59:59Z")
		h.billingSummary(ctx)
		require.Equal(t, fasthttp.StatusOK, ctx.Response.StatusCode(), "body=%s", ctx.Response.Body())
		body := decodeBillingBody(t, ctx)
		total := body["total"].(map[string]any)
		// 1e6*1e-6 + 5e5*2e-6 = 2.0
		assert.InDelta(t, 2.0, total["cost_standard"], 1e-9)
		assert.InDelta(t, 2.0, total["cost_billed"], 1e-9)
		assert.InDelta(t, 0.7, total["cost_actual"], 1e-9)
		assert.Equal(t, false, body["standard_price_fallback"])
	})

	t.Run("no price row falls back to actual", func(t *testing.T) {
		store, h, ls := seedTeamBillingFixture(t)
		base := time.Date(2026, 11, 15, 12, 0, 0, 0, time.UTC)
		_ = store
		seedBillingLog(t, ls, newBillingLog("log-1", "team-a", "Team A", "u-member", "Member", "", "", "anthropic", "claude", base, 1000, 500, 0, 7.5))

		ctx := billingCtx(t, "u-admin", "team-a", "/api/member/teams/team-a/billing/summary")
		ctx.QueryArgs().Set("start_time", "2026-11-01T00:00:00Z")
		ctx.QueryArgs().Set("end_time", "2026-11-30T23:59:59Z")
		h.billingSummary(ctx)
		require.Equal(t, fasthttp.StatusOK, ctx.Response.StatusCode(), "body=%s", ctx.Response.Body())
		body := decodeBillingBody(t, ctx)
		total := body["total"].(map[string]any)
		assert.InDelta(t, 7.5, total["cost_standard"], 1e-9)
		assert.InDelta(t, 7.5, total["cost_billed"], 1e-9)
		assert.InDelta(t, 0.0, total["delta"], 1e-9)
		assert.Equal(t, true, body["standard_price_fallback"])
		assert.InDelta(t, int64(1), body["unpriced_requests"], 0)
		assert.NotEmpty(t, body["note"])
	})

	t.Run("empty data window", func(t *testing.T) {
		_, h, _ := seedTeamBillingFixture(t)
		ctx := billingCtx(t, "u-owner", "team-a", "/api/member/teams/team-a/billing/summary")
		ctx.QueryArgs().Set("start_time", "2026-11-01T00:00:00Z")
		ctx.QueryArgs().Set("end_time", "2026-11-30T23:59:59Z")
		h.billingSummary(ctx)
		require.Equal(t, fasthttp.StatusOK, ctx.Response.StatusCode(), "body=%s", ctx.Response.Body())
		body := decodeBillingBody(t, ctx)
		total := body["total"].(map[string]any)
		assert.InDelta(t, int64(0), total["requests"], 0)
		assert.InDelta(t, 0.0, total["cost_actual"], 1e-9)
		assert.Equal(t, true, body["available"])
	})
}

func TestTeamBillingScopeIsolationNamesAndNoKeyMetadata(t *testing.T) {
	store, h, ls := seedTeamBillingFixture(t)
	ctxb := context.Background()
	base := time.Date(2026, 11, 15, 12, 0, 0, 0, time.UTC)
	now := base
	// Acquire ids and readable names for team-scoped virtual keys.
	for _, vk := range []*tables.TableVirtualKey{
		{ID: "vk-a", Name: "Team A Key", Value: *schemas.NewSecretVar("bfvk-team-a-secret"), TeamID: schemas.Ptr("team-a"), IsActive: schemas.Ptr(true), CreatedAt: now, UpdatedAt: now},
		{ID: "vk-b", Name: "Team B Key", Value: *schemas.NewSecretVar("bfvk-team-b-secret"), TeamID: schemas.Ptr("team-b"), IsActive: schemas.Ptr(true), CreatedAt: now, UpdatedAt: now},
	} {
		require.NoError(t, store.CreateVirtualKey(ctxb, vk))
	}
	seedBillingStandardPrice(t, store, "openai", "gpt-4o", 10, 20, base.Add(-48*time.Hour))
	seedBillingStandardPrice(t, store, "anthropic", "claude", 10, 20, base.Add(-48*time.Hour))
	seedBillingProfile(t, store, "team-a", tables.TeamPricingModeStandard, 1.0)

	secretLog := newBillingLog("log-a1", "team-a", "Team A", "u-member", "", "vk-a", "", "openai", "gpt-4o", base, 1000, 500, 0, 0.3)
	secretLog.SelectedKeyID = "provider-key-id-SENTINEL"
	secretLog.SelectedKeyName = "provider-key-name-SENTINEL"
	secretLog.AttemptTrail = `[{"key_id":"SENTINEL_ATTEMPT"}]`
	secretLog.InputHistory = `[{"role":"user","content":"SENTINEL_PROMPT"}]`
	secretLog.OutputMessage = `{"role":"assistant","content":"SENTINEL_OUTPUT"}`
	secretLog.RawRequest = "SENTINEL_RAW_REQUEST"
	secretLog.RawResponse = "SENTINEL_RAW_RESPONSE"
	seedBillingLog(t, ls, secretLog)
	seedBillingLog(t, ls, newBillingLog("log-a2", "team-a", "Team A", "u-owner", "", "vk-a", "", "anthropic", "claude", base.Add(-time.Hour), 500, 250, 0, 0.2))
	seedBillingLog(t, ls, newBillingLog("log-b1", "team-b", "Team B", "u-other", "", "vk-b", "", "google", "gemini", base, 999, 999, 0, 9.9))

	// Summary only counts team-a traffic.
	summaryCtx := billingCtx(t, "u-owner", "team-a", "/api/member/teams/team-a/billing/summary")
	summaryCtx.QueryArgs().Set("start_time", "2026-11-01T00:00:00Z")
	summaryCtx.QueryArgs().Set("end_time", "2026-11-30T23:59:59Z")
	summaryCtx.QueryArgs().Set("team_id", "team-b")
	summaryCtx.QueryArgs().Set("team_ids", "team-b")
	h.billingSummary(summaryCtx)
	require.Equal(t, fasthttp.StatusOK, summaryCtx.Response.StatusCode(), "body=%s", summaryCtx.Response.Body())
	summary := decodeBillingBody(t, summaryCtx)
	assert.InDelta(t, int64(2), summary["total"].(map[string]any)["requests"], 0)
	assert.InDelta(t, 0.5, summary["total"].(map[string]any)["cost_actual"], 1e-9)
	assert.NotContains(t, string(summaryCtx.Response.Body()), "9.9")

	// by-member: readable names, only team-a members.
	memberCtx := billingCtx(t, "u-owner", "team-a", "/api/member/teams/team-a/billing/by-member")
	memberCtx.QueryArgs().Set("start_time", "2026-11-01T00:00:00Z")
	memberCtx.QueryArgs().Set("end_time", "2026-11-30T23:59:59Z")
	h.billingByMember(memberCtx)
	require.Equal(t, fasthttp.StatusOK, memberCtx.Response.StatusCode(), "body=%s", memberCtx.Response.Body())
	memberBody := decodeBillingBody(t, memberCtx)
	memberRows := memberBody["rows"].([]any)
	require.Len(t, memberRows, 2)
	names := map[string]string{}
	for _, raw := range memberRows {
		row := raw.(map[string]any)
		names[row["id"].(string)] = row["name"].(string)
	}
	assert.Equal(t, "Member", names["u-member"])
	assert.Equal(t, "Owner", names["u-owner"])
	assert.NotContains(t, names, "u-other")

	// by-vk: only team-a VK rows with readable name; no provider key metadata.
	vkCtx := billingCtx(t, "u-owner", "team-a", "/api/member/teams/team-a/billing/by-vk")
	vkCtx.QueryArgs().Set("start_time", "2026-11-01T00:00:00Z")
	vkCtx.QueryArgs().Set("end_time", "2026-11-30T23:59:59Z")
	h.billingByVK(vkCtx)
	require.Equal(t, fasthttp.StatusOK, vkCtx.Response.StatusCode(), "body=%s", vkCtx.Response.Body())
	vkBody := decodeBillingBody(t, vkCtx)
	vkRows := vkBody["rows"].([]any)
	require.Len(t, vkRows, 1)
	assert.Equal(t, "vk-a", vkRows[0].(map[string]any)["id"])
	assert.Equal(t, "Team A Key", vkRows[0].(map[string]any)["name"])
	assert.NotContains(t, string(vkCtx.Response.Body()), "Team B Key")
	assert.NotContains(t, string(vkCtx.Response.Body()), "bfvk-team-a-secret")

	// by-provider and by-model exclude team-b's google/gemini rows.
	providerCtx := billingCtx(t, "u-owner", "team-a", "/api/member/teams/team-a/billing/by-provider")
	providerCtx.QueryArgs().Set("start_time", "2026-11-01T00:00:00Z")
	providerCtx.QueryArgs().Set("end_time", "2026-11-30T23:59:59Z")
	h.billingByProvider(providerCtx)
	require.Equal(t, fasthttp.StatusOK, providerCtx.Response.StatusCode(), "body=%s", providerCtx.Response.Body())
	assert.NotContains(t, string(providerCtx.Response.Body()), "google")

	modelCtx := billingCtx(t, "u-owner", "team-a", "/api/member/teams/team-a/billing/by-model")
	modelCtx.QueryArgs().Set("start_time", "2026-11-01T00:00:00Z")
	modelCtx.QueryArgs().Set("end_time", "2026-11-30T23:59:59Z")
	h.billingByModel(modelCtx)
	require.Equal(t, fasthttp.StatusOK, modelCtx.Response.StatusCode(), "body=%s", modelCtx.Response.Body())
	modelBody := decodeBillingBody(t, modelCtx)
	modelRows := modelBody["rows"].([]any)
	require.Len(t, modelRows, 2)
	ids := []string{}
	for _, raw := range modelRows {
		row := raw.(map[string]any)
		ids = append(ids, row["id"].(string))
		assert.Contains(t, row, "provider")
		assert.Contains(t, row, "model")
	}
	assert.ElementsMatch(t, []string{"openai/gpt-4o", "anthropic/claude"}, ids)
	assert.NotContains(t, string(modelCtx.Response.Body()), "gemini")

	// Details: SQL team scope, readable attribution, pagination, injections ignored,
	// and no payload / provider-key sentinel leakage.
	detailsCtx := billingCtx(t, "u-owner", "team-a", "/api/member/teams/team-a/billing/details")
	detailsCtx.QueryArgs().Set("start_time", "2026-11-01T00:00:00Z")
	detailsCtx.QueryArgs().Set("end_time", "2026-11-30T23:59:59Z")
	detailsCtx.QueryArgs().Set("team_id", "team-b")
	detailsCtx.QueryArgs().Set("team_ids", "team-b")
	h.billingDetails(detailsCtx)
	require.Equal(t, fasthttp.StatusOK, detailsCtx.Response.StatusCode(), "body=%s", detailsCtx.Response.Body())
	detailsRaw := string(detailsCtx.Response.Body())
	for _, sentinel := range []string{"SENTINEL", "provider-key-id", "provider-key-name", "bfvk-team"} {
		assert.NotContains(t, detailsRaw, sentinel)
	}
	details := decodeBillingBody(t, detailsCtx)
	page := details["page"].(map[string]any)
	assert.InDelta(t, int64(2), page["total"], 0)
	rows := page["rows"].([]any)
	require.Len(t, rows, 2)
	for _, raw := range rows {
		row := raw.(map[string]any)
		assert.Equal(t, "team-a", row["team_id"])
		assert.Equal(t, "Team A Key", row["virtual_key_name"])
		assert.NotEmpty(t, row["user_name"])
		assert.NotContains(t, row, "selected_key_id")
		assert.NotContains(t, row, "selected_key_name")
	}
	assert.NotContains(t, detailsRaw, "Team B")

	// Caller-supplied member filter can only narrow inside team-a.
	narrowCtx := billingCtx(t, "u-owner", "team-a", "/api/member/teams/team-a/billing/details")
	narrowCtx.QueryArgs().Set("start_time", "2026-11-01T00:00:00Z")
	narrowCtx.QueryArgs().Set("end_time", "2026-11-30T23:59:59Z")
	narrowCtx.QueryArgs().Set("user_id", "u-other")
	h.billingDetails(narrowCtx)
	require.Equal(t, fasthttp.StatusOK, narrowCtx.Response.StatusCode())
	narrowBody := decodeBillingBody(t, narrowCtx)
	assert.InDelta(t, int64(0), narrowBody["page"].(map[string]any)["total"], 0)

	// Pagination.
	pageCtx := billingCtx(t, "u-owner", "team-a", "/api/member/teams/team-a/billing/details")
	pageCtx.QueryArgs().Set("start_time", "2026-11-01T00:00:00Z")
	pageCtx.QueryArgs().Set("end_time", "2026-11-30T23:59:59Z")
	pageCtx.QueryArgs().Set("limit", "1")
	pageCtx.QueryArgs().Set("offset", "1")
	h.billingDetails(pageCtx)
	require.Equal(t, fasthttp.StatusOK, pageCtx.Response.StatusCode())
	pageBody := decodeBillingBody(t, pageCtx)
	p := pageBody["page"].(map[string]any)
	assert.InDelta(t, int64(2), p["total"], 0)
	assert.Len(t, p["rows"].([]any), 1)
	assert.InDelta(t, int64(1), p["offset"], 0)

	// Trend is also team-scoped and carries actual/standard/billed.
	trendCtx := billingCtx(t, "u-owner", "team-a", "/api/member/teams/team-a/billing/trend")
	trendCtx.QueryArgs().Set("start_time", "2026-11-01T00:00:00Z")
	trendCtx.QueryArgs().Set("end_time", "2026-11-30T23:59:59Z")
	h.billingTrend(trendCtx)
	require.Equal(t, fasthttp.StatusOK, trendCtx.Response.StatusCode(), "body=%s", trendCtx.Response.Body())
	trend := decodeBillingBody(t, trendCtx)
	assert.InDelta(t, 0.5, trend["cost_actual"], 1e-9)
	assert.NotContains(t, string(trendCtx.Response.Body()), "9.9")
}

func TestTeamBillingStatementMonthAndUTCBoundaries(t *testing.T) {
	store, h, ls := seedTeamBillingFixture(t)
	seedBillingStandardPrice(t, store, "openai", "gpt-4o", 10, 20, time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	seedBillingProfile(t, store, "team-a", tables.TeamPricingModeStandard, 2.0)

	// Boundary rows: Nov month must include exactly 2026-11-01T00:00:00Z and
	// 2026-11-30T23:59:59Z, excluding October and December edges.
	logs := []time.Time{
		time.Date(2026, 10, 31, 23, 59, 59, 0, time.UTC),
		time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC),
		time.Date(2026, 11, 30, 23, 59, 59, 0, time.UTC),
		time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC),
	}
	for i, ts := range logs {
		seedBillingLog(t, ls, newBillingLog(
			"boundary-"+ts.Format("20060102-150405"),
			"team-a", "Team A", "u-member", "Member", "", "",
			"openai", "gpt-4o", ts, 1000, 500, 0, float64(i+1),
		))
	}

	for _, bad := range []string{"2026-1", "2026-13", "not-a-month", "2026/11"} {
		ctx := billingCtx(t, "u-owner", "team-a", "/api/member/teams/team-a/billing/statement")
		ctx.QueryArgs().Set("month", bad)
		h.billingStatement(ctx)
		assert.Equal(t, fasthttp.StatusBadRequest, ctx.Response.StatusCode(), "month=%q body=%s", bad, ctx.Response.Body())
	}

	ctx := billingCtx(t, "u-owner", "team-a", "/api/member/teams/team-a/billing/statement")
	ctx.QueryArgs().Set("month", "2026-11")
	h.billingStatement(ctx)
	require.Equal(t, fasthttp.StatusOK, ctx.Response.StatusCode(), "body=%s", ctx.Response.Body())
	body := decodeBillingBody(t, ctx)
	assert.Equal(t, "2026-11", body["month"])
	period := body["period"].(map[string]any)
	assert.Equal(t, "2026-11-01T00:00:00Z", period["start"])
	assert.Equal(t, "2026-11-30T23:59:59Z", period["end"])
	assert.Equal(t, "2026-11-30T23:59:59Z", body["pricing_as_of"])
	assert.NotEmpty(t, body["generated_at"])

	// Only the two November rows are included (actual 2 + 3 = 5).
	total := body["total"].(map[string]any)
	assert.InDelta(t, int64(2), total["requests"], 0)
	assert.InDelta(t, 5.0, total["cost_actual"], 1e-9)
	// Standard 0.02 × margin 2 = 0.04 per row → 0.08 total; billed equals standard.
	assert.InDelta(t, 0.08, total["cost_standard"], 1e-9)
	assert.InDelta(t, 0.08, total["cost_billed"], 1e-9)
	assert.InDelta(t, 5.0-0.08, total["delta"], 1e-9)

	profile := body["pricing_profile"].(map[string]any)
	assert.Equal(t, "standard", profile["mode"])
	assert.InDelta(t, 2.0, profile["margin_multiplier"], 1e-9)
	assert.Equal(t, true, profile["configured"])
	basis := body["billing_basis"].(map[string]any)
	assert.Equal(t, "actual", basis["budget_deduction"])
	assert.Equal(t, "USD", basis["currency"])
	assert.Contains(t, body, "budget_watermarks")

	// Summary consistency across statement breakdowns.
	require.Len(t, body["by_member"].([]any), 1)
	require.Len(t, body["by_provider"].([]any), 1)
	require.Len(t, body["by_model"].([]any), 1)
	assert.InDelta(t, 5.0, body["by_member"].([]any)[0].(map[string]any)["cost_actual"], 1e-9)
	assert.InDelta(t, 5.0, body["by_provider"].([]any)[0].(map[string]any)["cost_actual"], 1e-9)
	assert.InDelta(t, 5.0, body["by_model"].([]any)[0].(map[string]any)["cost_actual"], 1e-9)

	// Default statement month is the previous complete UTC month.
	defCtx := billingCtx(t, "u-owner", "team-a", "/api/member/teams/team-a/billing/statement")
	h.billingStatement(defCtx)
	require.Equal(t, fasthttp.StatusOK, defCtx.Response.StatusCode())
	defBody := decodeBillingBody(t, defCtx)
	wantMonth, _, _ := previousUTCMonth(time.Now().UTC())
	assert.Equal(t, wantMonth, defBody["month"])
}

func TestTeamBillingStatementCSVEscapesAndHidesSecrets(t *testing.T) {
	store, h, ls := seedTeamBillingFixture(t)
	ctxb := context.Background()
	base := time.Date(2026, 11, 15, 12, 0, 0, 0, time.UTC)
	now := base
	require.NoError(t, store.CreateUser(ctxb, &tables.TableUser{
		ID: "u-evil", Email: "evil@example.com", DisplayName: "=SUM(1,1)", Status: tables.UserStatusActive, Role: tables.UserRoleMember, CreatedAt: now, UpdatedAt: now,
	}))
	require.NoError(t, store.CreateTeamMember(ctxb, &tables.TableTeamMember{
		ID: "m-evil", TeamID: "team-a", UserID: "u-evil", RoleInTeam: tables.TeamMemberRoleMember, Status: tables.TeamMemberStatusActive, JoinedAt: now, CreatedAt: now, UpdatedAt: now,
	}))
	seedBillingStandardPrice(t, store, "openai", "gpt-4o", 10, 20, base.Add(-48*time.Hour))
	seedBillingProfile(t, store, "team-a", tables.TeamPricingModeStandard, 1.0)
	log := newBillingLog("log-evil", "team-a", "Team A", "u-evil", "", "", "", "openai", "gpt-4o", base, 1000, 500, 0, 1.0)
	log.SelectedKeyID = "sk-SENTINEL-PROVIDER-KEY"
	log.SelectedKeyName = "SENTINEL_KEY_NAME"
	log.InputHistory = "SENTINEL_PROMPT"
	log.RawRequest = "SENTINEL_RAW"
	seedBillingLog(t, ls, log)

	// Formula-leading cells are prefixed for every dangerous leading character.
	for _, raw := range []string{"=1+1", "+cmd", "-cmd", "@SUM(A1)", " \t=evil"} {
		assert.True(t, strings.HasPrefix(csvSafeCell(raw), "'"), "raw=%q", raw)
	}
	assert.Equal(t, "plain", csvSafeCell("plain"))

	ctx := billingCtx(t, "u-owner", "team-a", "/api/member/teams/team-a/billing/statement.csv")
	ctx.QueryArgs().Set("month", "2026-11")
	h.billingStatementCSV(ctx)
	require.Equal(t, fasthttp.StatusOK, ctx.Response.StatusCode(), "body=%s", ctx.Response.Body())
	assert.Equal(t, "text/csv; charset=utf-8", string(ctx.Response.Header.ContentType()))
	disp := string(ctx.Response.Header.Peek("Content-Disposition"))
	assert.Contains(t, disp, "attachment;")
	assert.Contains(t, disp, "team-billing-statement-2026-11.csv")
	body := string(ctx.Response.Body())
	for _, sentinel := range []string{"SENTINEL", "sk-SENTINEL", "ProviderKey"} {
		assert.NotContains(t, body, sentinel)
	}
	assert.Contains(t, body, "'=SUM(1,1)")
	assert.NotContains(t, body, ",=SUM(1,1)")

	records, err := csv.NewReader(strings.NewReader(body)).ReadAll()
	require.NoError(t, err)
	require.NotEmpty(t, records)
	header := records[0]
	assert.Equal(t, "section", header[0])
	assert.Contains(t, header, "cost_standard")
	assert.Contains(t, header, "cost_actual")
	assert.Contains(t, header, "cost_billed")
	assert.Contains(t, header, "delta")
	seenSections := map[string]bool{}
	for _, rec := range records[1:] {
		seenSections[rec[0]] = true
		if rec[0] == "member" && rec[1] == "u-evil" {
			assert.Equal(t, "'=SUM(1,1)", rec[2])
		}
	}
	assert.True(t, seenSections["summary"])
	assert.True(t, seenSections["member"])
	assert.True(t, seenSections["provider"])
	assert.True(t, seenSections["model"])

	// CSV supports explicit start_time/end_time and rejects malformed month.
	windowCtx := billingCtx(t, "u-owner", "team-a", "/api/member/teams/team-a/billing/statement.csv")
	windowCtx.QueryArgs().Set("start_time", "2026-11-01T00:00:00Z")
	windowCtx.QueryArgs().Set("end_time", "2026-11-30T23:59:59Z")
	h.billingStatementCSV(windowCtx)
	require.Equal(t, fasthttp.StatusOK, windowCtx.Response.StatusCode())
	assert.Contains(t, string(windowCtx.Response.Body()), "u-evil")

	badCtx := billingCtx(t, "u-owner", "team-a", "/api/member/teams/team-a/billing/statement.csv")
	badCtx.QueryArgs().Set("month", "2026-13")
	h.billingStatementCSV(badCtx)
	assert.Equal(t, fasthttp.StatusBadRequest, badCtx.Response.StatusCode())
}

func TestTeamBillingForecastBudgetAndMemberQuota(t *testing.T) {
	store, h, _ := seedTeamBillingFixture(t)
	ctxb := context.Background()
	now := time.Now().UTC().Truncate(time.Second)
	base := now.Add(-10 * time.Hour)

	// No budgets / quotas degrades explicitly.
	noDataCtx := billingCtx(t, "u-owner", "team-a", "/api/member/teams/team-a/forecast")
	h.billingForecast(noDataCtx)
	require.Equal(t, fasthttp.StatusOK, noDataCtx.Response.StatusCode(), "body=%s", noDataCtx.Response.Body())
	noData := decodeBillingBody(t, noDataCtx)
	assert.Equal(t, false, noData["available"])
	assert.Equal(t, "no_budgets", noData["reason_code"])
	assert.NotEmpty(t, noData["note"])

	// Team budget with two snapshots → projected exhaustion.
	teamID := "team-a"
	require.NoError(t, store.CreateBudget(ctxb, &tables.TableBudget{
		ID: "budget-team-a", TeamID: &teamID, MaxLimit: 100, CurrentUsage: 40,
		ResetDuration: "1M", LastReset: now.Add(-11 * time.Hour), CreatedAt: now.Add(-12 * time.Hour), UpdatedAt: base,
	}))
	require.NoError(t, store.CreateBudgetSnapshot(ctxb, &tables.TableBudgetSnapshot{
		BudgetID: "budget-team-a", UsedAmount: 10, MaxAmount: 100, SampledAt: base,
	}))
	require.NoError(t, store.CreateBudgetSnapshot(ctxb, &tables.TableBudgetSnapshot{
		BudgetID: "budget-team-a", UsedAmount: 40, MaxAmount: 100, SampledAt: now,
	}))
	// A second budget without snapshots falls back to current usage.
	require.NoError(t, store.CreateBudget(ctxb, &tables.TableBudget{
		ID: "budget-team-a-nosnap", TeamID: &teamID, MaxLimit: 100, CurrentUsage: 80,
		ResetDuration: "1M", LastReset: now.Add(-time.Hour), CreatedAt: now.Add(-time.Hour), UpdatedAt: base,
	}))
	// Member quota in team-a, and a cross-team quota that must not leak.
	if _, err := store.UpsertTeamMemberQuotaConfig(ctxb, &tables.TableTeamMemberQuota{
		TeamID: "team-a", UserID: "u-member", MaxLimit: 10, CurrentUsage: 9,
		ResetDuration: "1M", LastReset: base,
	}); err != nil {
		t.Fatalf("seed team-a quota: %v", err)
	}
	if _, err := store.UpsertTeamMemberQuotaConfig(ctxb, &tables.TableTeamMemberQuota{
		TeamID: "team-b", UserID: "u-other", MaxLimit: 100, CurrentUsage: 99,
		ResetDuration: "1M", LastReset: base,
	}); err != nil {
		t.Fatalf("seed team-b quota: %v", err)
	}

	ctx := billingCtx(t, "u-owner", "team-a", "/api/member/teams/team-a/forecast")
	h.billingForecast(ctx)
	require.Equal(t, fasthttp.StatusOK, ctx.Response.StatusCode(), "body=%s", ctx.Response.Body())
	body := decodeBillingBody(t, ctx)
	assert.Equal(t, true, body["available"])
	assert.Equal(t, "USD", body["currency"])
	assert.Equal(t, "actual", body["budget_basis"])

	budgets := body["budgets"].([]any)
	require.Len(t, budgets, 2)
	byID := map[string]map[string]any{}
	for _, raw := range budgets {
		b := raw.(map[string]any)
		byID[b["budget_id"].(string)] = b
	}
	projected := byID["budget-team-a"]
	require.NotNil(t, projected)
	assert.Equal(t, true, projected["has_projection"])
	assert.Equal(t, "high", projected["risk_level"])
	proj := projected["projection"].(map[string]any)
	assert.InDelta(t, 3.0, proj["rate_per_hour"], 1e-6)
	assert.InDelta(t, 20.0, proj["hours_to_exhaustion"], 1e-6)

	noSnap := byID["budget-team-a-nosnap"]
	require.NotNil(t, noSnap)
	assert.Equal(t, false, noSnap["has_projection"])
	assert.Equal(t, "no_snapshots", noSnap["reason_code"])
	assert.Equal(t, "medium", noSnap["risk_level"])

	quotas := body["member_quotas"].([]any)
	require.Len(t, quotas, 1)
	quota := quotas[0].(map[string]any)
	assert.Equal(t, "u-member", quota["user_id"])
	assert.Equal(t, "Member", quota["display_name"])
	assert.Equal(t, "active", quota["member_status"])
	assert.InDelta(t, 90.0, quota["usage_percent"], 1e-9)
	assert.Equal(t, "high", quota["risk_level"])
	assert.Equal(t, false, quota["has_projection"])
	assert.Equal(t, "no_snapshots", quota["reason_code"])
	assert.NotContains(t, string(ctx.Response.Body()), "u-other")
}
