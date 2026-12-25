package handlers

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"path/filepath"
	"testing"
	"time"

	"github.com/pin-gou/celer-route/framework/configstore"
	"github.com/pin-gou/celer-route/framework/configstore/tables"
	"github.com/pin-gou/celer-route/framework/logstore"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/valyala/fasthttp"
)

func newStandardPriceTestStore(t *testing.T) configstore.ConfigStore {
	t.Helper()
	store, err := configstore.NewConfigStore(context.Background(), &configstore.Config{
		Enabled: true,
		Type:    configstore.ConfigStoreTypeSQLite,
		Config:  &configstore.SQLiteConfig{Path: filepath.Join(t.TempDir(), "config.db")},
	}, &mockLogger{})
	require.NoError(t, err)
	return store
}

func newStandardPriceCtx(method, uri, body string) *fasthttp.RequestCtx {
	var req fasthttp.Request
	req.Header.SetMethod(method)
	req.SetRequestURI(uri)
	if body != "" {
		req.SetBodyString(body)
	}
	ctx := &fasthttp.RequestCtx{}
	ctx.Init(&req, &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 12345}, nil)
	return ctx
}

func decodeStandardPriceError(t *testing.T, body []byte) string {
	t.Helper()
	var out struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return string(body)
	}
	return out.Error.Message
}

func floatPtrSP(v float64) *float64 { return &v }

func TestStandardPriceUpsertRejectsReusedExistingID(t *testing.T) {
	store := newStandardPriceTestStore(t)
	ctx := context.Background()
	existing := &tables.TableStandardPrice{
		Provider: "openai", Model: "gpt-4o",
		InputCostPerMillion: 1, OutputCostPerMillion: 2,
		EffectiveFrom: time.Now().UTC().Add(-time.Hour),
	}
	require.NoError(t, store.CreateStandardPrice(ctx, existing))

	h := &StandardPriceHandler{store: store}
	payload := `{"id":"` + existing.ID + `","provider":"openai","model":"gpt-4o","input_cost_per_million":9,"output_cost_per_million":10}`
	reqCtx := newStandardPriceCtx("PUT", "/api/reports/standard-prices", payload)
	h.upsert(reqCtx)

	require.Equal(t, http.StatusConflict, reqCtx.Response.StatusCode(), "reusing an existing id must return 409")
	body := decodeStandardPriceError(t, reqCtx.Response.Body())
	assert.Contains(t, body, "immutable")
	assert.Contains(t, body, "new version")
}

func TestStandardPriceUpsertPersistsCacheReadAndEffectiveFrom(t *testing.T) {
	store := newStandardPriceTestStore(t)
	h := &StandardPriceHandler{store: store}

	future := time.Now().UTC().Add(48 * time.Hour).Truncate(time.Second)
	payload := `{"provider":"OpenAI","model":" gpt-4o ","currency":"USD","input_cost_per_million":1.25,"output_cost_per_million":3.5,"cache_read_cost_per_million":0.42,"effective_from":"` + future.Format(time.RFC3339) + `"}`
	reqCtx := newStandardPriceCtx("PUT", "/api/reports/standard-prices", payload)
	h.upsert(reqCtx)
	require.Equal(t, http.StatusOK, reqCtx.Response.StatusCode(), bodyOrEmpty(reqCtx))

	var created tables.TableStandardPrice
	require.NoError(t, json.Unmarshal(reqCtx.Response.Body(), &created))
	require.NotNil(t, created.CacheReadCostPerMillion)
	assert.InDelta(t, 0.42, *created.CacheReadCostPerMillion, 1e-9)
	assert.Equal(t, "openai", created.Provider)
	assert.Equal(t, "gpt-4o", created.Model)
	assert.WithinDuration(t, future, created.EffectiveFrom, time.Second)

	// Scheduled version: not active before effective_from, active after.
	before, err := store.GetActiveStandardPrice(context.Background(), "openai", "gpt-4o", future.Add(-time.Hour))
	require.NoError(t, err)
	assert.Nil(t, before)
	after, err := store.GetActiveStandardPrice(context.Background(), "openai", "gpt-4o", future.Add(time.Hour))
	require.NoError(t, err)
	require.NotNil(t, after)
	assert.InDelta(t, 1.25, after.InputCostPerMillion, 1e-9)

	// Backfilled historical version is persisted with its explicit effective_from.
	backfill := time.Now().UTC().Add(-72 * time.Hour).Truncate(time.Second)
	histPayload := `{"provider":"openai","model":"gpt-4o","input_cost_per_million":0.5,"output_cost_per_million":1.0,"effective_from":"` + backfill.Format(time.RFC3339) + `"}`
	histCtx := newStandardPriceCtx("PUT", "/api/reports/standard-prices", histPayload)
	h.upsert(histCtx)
	require.Equal(t, http.StatusOK, histCtx.Response.StatusCode(), bodyOrEmpty(histCtx))
	var hist tables.TableStandardPrice
	require.NoError(t, json.Unmarshal(histCtx.Response.Body(), &hist))
	assert.WithinDuration(t, backfill, hist.EffectiveFrom, time.Second)
}

func TestStandardPriceUpsertRejectsNonUSD(t *testing.T) {
	store := newStandardPriceTestStore(t)
	h := &StandardPriceHandler{store: store}
	payload := `{"provider":"openai","model":"gpt-4o","currency":"EUR","input_cost_per_million":1,"output_cost_per_million":2}`
	reqCtx := newStandardPriceCtx("PUT", "/api/reports/standard-prices", payload)
	h.upsert(reqCtx)
	require.Equal(t, http.StatusBadRequest, reqCtx.Response.StatusCode(), bodyOrEmpty(reqCtx))
	assert.Contains(t, decodeStandardPriceError(t, reqCtx.Response.Body()), "USD")
}

func TestStandardPriceUpsertRejectsDuplicateProviderModelEffectiveFrom(t *testing.T) {
	store := newStandardPriceTestStore(t)
	ctx := context.Background()
	eff := time.Now().UTC().Add(-time.Hour).Truncate(time.Second)
	first := &tables.TableStandardPrice{
		Provider: "openai", Model: "gpt-4o",
		InputCostPerMillion: 1, OutputCostPerMillion: 2,
		EffectiveFrom: eff,
	}
	require.NoError(t, store.CreateStandardPrice(ctx, first))

	h := &StandardPriceHandler{store: store}
	payload := `{"provider":"openai","model":"gpt-4o","input_cost_per_million":5,"output_cost_per_million":6,"effective_from":"` + eff.Format(time.RFC3339) + `"}`
	reqCtx := newStandardPriceCtx("PUT", "/api/reports/standard-prices", payload)
	h.upsert(reqCtx)
	require.Equal(t, http.StatusConflict, reqCtx.Response.StatusCode(), "same (provider, model, effective_from) must conflict")
	assert.Contains(t, decodeStandardPriceError(t, reqCtx.Response.Body()), "effective_from")
}

func TestStandardPriceDeleteRejectsActiveAndHistoricalRows(t *testing.T) {
	store := newStandardPriceTestStore(t)
	ctx := context.Background()
	active := &tables.TableStandardPrice{
		Provider: "openai", Model: "gpt-4o", InputCostPerMillion: 1, OutputCostPerMillion: 2,
		EffectiveFrom: time.Now().UTC().Add(-time.Hour),
	}
	require.NoError(t, store.CreateStandardPrice(ctx, active))

	h := &StandardPriceHandler{store: store}
	reqCtx := newStandardPriceCtx("DELETE", "/api/reports/standard-prices/"+active.ID, "")
	reqCtx.SetUserValue("id", active.ID)
	h.delete(reqCtx)
	require.Equal(t, http.StatusConflict, reqCtx.Response.StatusCode(), "active/history rows must not be hard-deleted")
	msg := decodeStandardPriceError(t, reqCtx.Response.Body())
	assert.Contains(t, msg, "immutable")
	assert.Contains(t, msg, "new version")

	// Row must still exist.
	got, err := store.GetStandardPriceByID(ctx, active.ID)
	require.NoError(t, err)
	require.NotNil(t, got)
}

func TestStandardPriceDeleteAllowsFutureRow(t *testing.T) {
	store := newStandardPriceTestStore(t)
	ctx := context.Background()
	future := &tables.TableStandardPrice{
		Provider: "openai", Model: "gpt-4o", InputCostPerMillion: 1, OutputCostPerMillion: 2,
		EffectiveFrom: time.Now().UTC().Add(24 * time.Hour),
	}
	require.NoError(t, store.CreateStandardPrice(ctx, future))

	h := &StandardPriceHandler{store: store}
	reqCtx := newStandardPriceCtx("DELETE", "/api/reports/standard-prices/"+future.ID, "")
	reqCtx.SetUserValue("id", future.ID)
	h.delete(reqCtx)
	require.Equal(t, http.StatusOK, reqCtx.Response.StatusCode(), bodyOrEmpty(reqCtx))

	_, err := store.GetStandardPriceByID(ctx, future.ID)
	assert.ErrorIs(t, err, configstore.ErrNotFound)
}

func TestStandardPriceDeleteMissingReturns404(t *testing.T) {
	store := newStandardPriceTestStore(t)
	h := &StandardPriceHandler{store: store}
	reqCtx := newStandardPriceCtx("DELETE", "/api/reports/standard-prices/missing", "")
	reqCtx.SetUserValue("id", "missing")
	h.delete(reqCtx)
	require.Equal(t, http.StatusNotFound, reqCtx.Response.StatusCode())
}

func seedStandardPriceSyncPricing(t *testing.T, store configstore.ConfigStore) {
	t.Helper()
	in1, out1 := 0.000001, 0.000002
	in2, out2 := 0.000003, 0.000006
	in3, out3 := 0.0000005, 0.0000015
	rows := []tables.TableModelPricing{
		{Provider: "openai", Model: "gpt-4o", Mode: "responses", InputCostPerToken: &in2, OutputCostPerToken: &out2},
		{Provider: "openai", Model: "gpt-4o", Mode: "chat", InputCostPerToken: &in1, OutputCostPerToken: &out1},
		{Provider: "anthropic", Model: "claude", Mode: "chat", InputCostPerToken: &in3, OutputCostPerToken: &out3},
	}
	require.NoError(t, store.UpsertModelPricesBatch(context.Background(), rows))
}

func TestStandardPriceSyncDeduplicatesModesAndSkipsExistingActive(t *testing.T) {
	store := newStandardPriceTestStore(t)
	ctx := context.Background()
	seedStandardPriceSyncPricing(t, store)
	existing := &tables.TableStandardPrice{
		Provider: "openai", Model: "gpt-4o", InputCostPerMillion: 99, OutputCostPerMillion: 99,
		EffectiveFrom: time.Now().UTC().Add(-time.Hour),
	}
	require.NoError(t, store.CreateStandardPrice(ctx, existing))

	h := &StandardPriceHandler{store: store}
	reqCtx := newStandardPriceCtx("POST", "/api/reports/standard-prices/sync?multiplier=2", "")
	h.sync(reqCtx)
	require.Equal(t, http.StatusOK, reqCtx.Response.StatusCode(), bodyOrEmpty(reqCtx))

	var resp map[string]any
	require.NoError(t, json.Unmarshal(reqCtx.Response.Body(), &resp))
	assert.EqualValues(t, 1, resp["created"], "only anthropic/claude should be created")
	assert.EqualValues(t, 1, resp["skipped"], "existing openai/gpt-4o active version must be skipped")
	assert.EqualValues(t, 1, resp["proposed"], "one proposed new row after dedupe and skip")

	// Existing active row untouched (Sync must never overwrite versions).
	active, err := store.GetActiveStandardPrice(ctx, "openai", "gpt-4o", time.Now().UTC())
	require.NoError(t, err)
	require.NotNil(t, active)
	assert.Equal(t, existing.ID, active.ID)
	assert.InDelta(t, 99.0, active.InputCostPerMillion, 1e-9)

	// Only one openai/gpt-4o row exists despite the datasheet having two modes.
	rows, total, err := store.ListStandardPrices(ctx, configstore.StandardPriceQueryParams{Provider: "openai", Model: "gpt-4o"})
	require.NoError(t, err)
	assert.EqualValues(t, 1, total)
	require.Len(t, rows, 1)

	// Anthropic row applied the multiplier and chose the only mode.
	anth, err := store.GetActiveStandardPrice(ctx, "anthropic", "claude", time.Now().UTC())
	require.NoError(t, err)
	require.NotNil(t, anth)
	// 0.5 USD/M input × 2 = 1.0 USD/M; 1.5 × 2 = 3.0 USD/M.
	assert.InDelta(t, 1.0, anth.InputCostPerMillion, 1e-9)
	assert.InDelta(t, 3.0, anth.OutputCostPerMillion, 1e-9)

	// Calling sync again is idempotent.
	second := newStandardPriceCtx("POST", "/api/reports/standard-prices/sync?multiplier=2", "")
	h.sync(second)
	require.Equal(t, http.StatusOK, second.Response.StatusCode(), bodyOrEmpty(second))
	var resp2 map[string]any
	require.NoError(t, json.Unmarshal(second.Response.Body(), &resp2))
	assert.EqualValues(t, 0, resp2["created"])
	assert.EqualValues(t, 2, resp2["skipped"])
	assert.EqualValues(t, 0, resp2["proposed"])
}

func TestStandardPriceSyncDryRunDoesNotWrite(t *testing.T) {
	store := newStandardPriceTestStore(t)
	ctx := context.Background()
	seedStandardPriceSyncPricing(t, store)

	h := &StandardPriceHandler{store: store}
	reqCtx := newStandardPriceCtx("POST", "/api/reports/standard-prices/sync?multiplier=1.5&dry_run=true", "")
	h.sync(reqCtx)
	require.Equal(t, http.StatusOK, reqCtx.Response.StatusCode(), bodyOrEmpty(reqCtx))

	var resp map[string]any
	require.NoError(t, json.Unmarshal(reqCtx.Response.Body(), &resp))
	assert.Equal(t, true, resp["dry_run"])
	assert.EqualValues(t, 0, resp["created"])
	assert.EqualValues(t, 2, resp["proposed"], "deduped pairs: openai/gpt-4o and anthropic/claude")
	assert.EqualValues(t, 0, resp["skipped"])

	_, total, err := store.ListStandardPrices(ctx, configstore.StandardPriceQueryParams{})
	require.NoError(t, err)
	assert.EqualValues(t, 0, total, "dry run must not write to the price book")

	items, ok := resp["items"].([]any)
	require.True(t, ok, "sync response must include per-model items")
	assert.Len(t, items, 2)
	first := items[0].(map[string]any)
	assert.Equal(t, "create", first["action"])

	// Execution after preview writes the same two rows.
	applyCtx := newStandardPriceCtx("POST", "/api/reports/standard-prices/sync?multiplier=1.5", "")
	h.sync(applyCtx)
	require.Equal(t, http.StatusOK, applyCtx.Response.StatusCode(), bodyOrEmpty(applyCtx))
	var applied map[string]any
	require.NoError(t, json.Unmarshal(applyCtx.Response.Body(), &applied))
	assert.EqualValues(t, 2, applied["created"])
	_, total, err = store.ListStandardPrices(ctx, configstore.StandardPriceQueryParams{})
	require.NoError(t, err)
	assert.EqualValues(t, 2, total)
}

func TestTeamPricingProfileUpsertValidation(t *testing.T) {
	store := newStandardPriceTestStore(t)
	h := &StandardPriceHandler{store: store}

	cases := []struct {
		name       string
		body       string
		wantStatus int
		wantMsg    string
	}{
		{name: "invalid mode", body: `{"mode":"cheap","margin_multiplier":1.2}`, wantStatus: http.StatusBadRequest, wantMsg: "mode"},
		{name: "margin below 1", body: `{"mode":"standard","margin_multiplier":0.9}`, wantStatus: http.StatusBadRequest, wantMsg: "margin_multiplier"},
		{name: "valid standard", body: `{"mode":"standard","margin_multiplier":1.25}`, wantStatus: http.StatusOK, wantMsg: ""},
		{name: "valid actual", body: `{"mode":"actual","margin_multiplier":1}`, wantStatus: http.StatusOK, wantMsg: ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctx := newStandardPriceCtx("PUT", "/api/reports/team-pricing-profiles/team-1", tc.body)
			ctx.SetUserValue("team_id", "team-1")
			h.upsertProfile(ctx)
			require.Equal(t, tc.wantStatus, ctx.Response.StatusCode(), bodyOrEmpty(ctx))
			if tc.wantMsg != "" {
				assert.Contains(t, decodeStandardPriceError(t, ctx.Response.Body()), tc.wantMsg)
			}
		})
	}

	got, err := store.GetTeamPricingProfile(context.Background(), "team-1")
	require.NoError(t, err)
	require.NotNil(t, got)
	assert.Equal(t, tables.TeamPricingModeActual, got.Mode)

	// Read API returns the profile.
	listCtx := newStandardPriceCtx("GET", "/api/reports/team-pricing-profiles", "")
	h.listProfiles(listCtx)
	require.Equal(t, http.StatusOK, listCtx.Response.StatusCode())
	var resp struct {
		Rows []tables.TableTeamPricingProfile `json:"rows"`
	}
	require.NoError(t, json.Unmarshal(listCtx.Response.Body(), &resp))
	require.Len(t, resp.Rows, 1)
	assert.Equal(t, "team-1", resp.Rows[0].TeamID)

	// DELETE resets to default (404 on second delete).
	delCtx := newStandardPriceCtx("DELETE", "/api/reports/team-pricing-profiles/team-1", "")
	delCtx.SetUserValue("team_id", "team-1")
	h.deleteProfile(delCtx)
	require.Equal(t, http.StatusOK, delCtx.Response.StatusCode(), bodyOrEmpty(delCtx))
	delCtx2 := newStandardPriceCtx("DELETE", "/api/reports/team-pricing-profiles/team-1", "")
	delCtx2.SetUserValue("team_id", "team-1")
	h.deleteProfile(delCtx2)
	require.Equal(t, http.StatusNotFound, delCtx2.Response.StatusCode())
}

type fakeStandardPricePreviewLogStore struct {
	logstore.LogStore
	buckets        []logstore.CostAllocationBucket
	gotFilters     logstore.SearchFilters
	gotDimension   logstore.RankingDimension
}

func (f *fakeStandardPricePreviewLogStore) GetCostAllocationBuckets(_ context.Context, filters logstore.SearchFilters, dimension logstore.RankingDimension) (*logstore.CostAllocationResult, error) {
	f.gotFilters = filters
	f.gotDimension = dimension
	return &logstore.CostAllocationResult{Buckets: f.buckets, Dimension: dimension}, nil
}

func TestStandardPricePreviewComputesImpactFromLogUsage(t *testing.T) {
	store := newStandardPriceTestStore(t)
	ctx := context.Background()
	active := &tables.TableStandardPrice{
		Provider: "openai", Model: "gpt-4o",
		InputCostPerMillion: 1, OutputCostPerMillion: 2,
		EffectiveFrom: time.Now().UTC().Add(-time.Hour),
	}
	require.NoError(t, store.CreateStandardPrice(ctx, active))

	ls := &fakeStandardPricePreviewLogStore{buckets: []logstore.CostAllocationBucket{
		{DimensionID: "openai", Provider: "openai", Model: "gpt-4o", Requests: 3,
			PromptTokens: 1_000_000, CompletionTokens: 500_000, TotalTokens: 1_500_000, ActualCost: 5},
		{DimensionID: "openai", Provider: "openai", Model: "other-model", Requests: 99,
			PromptTokens: 1_000_000, TotalTokens: 1_000_000, ActualCost: 50},
	}}
	h := &StandardPriceHandler{store: store, logStore: ls}
	reqCtx := newStandardPriceCtx("GET", "/api/reports/standard-prices/preview?provider=openai&model=gpt-4o&input_cost_per_million=2&output_cost_per_million=4&lookback_days=7", "")
	h.preview(reqCtx)
	require.Equal(t, http.StatusOK, reqCtx.Response.StatusCode(), bodyOrEmpty(reqCtx))

	assert.Equal(t, []string{"openai"}, ls.gotFilters.Providers)
	assert.Equal(t, []string{"gpt-4o"}, ls.gotFilters.Models)
	assert.NotNil(t, ls.gotFilters.StartTime)
	assert.NotNil(t, ls.gotFilters.EndTime)
	assert.InDelta(t, 7*24*time.Hour, ls.gotFilters.EndTime.Sub(*ls.gotFilters.StartTime), float64(time.Second))

	var resp map[string]any
	require.NoError(t, json.Unmarshal(reqCtx.Response.Body(), &resp))
	assert.Equal(t, "openai", resp["provider"])
	assert.NotNil(t, resp["active_row"])
	impact, ok := resp["impact"].(map[string]any)
	require.True(t, ok, "preview must include impact")
	assert.Equal(t, true, impact["computed"])
	assert.EqualValues(t, 3, impact["logs_affected"])
	assert.EqualValues(t, 3, impact["requests"])
	// current: 1e6*1e-6 + 5e5*2e-6 = 1 + 1 = 2; proposed: 1e6*2e-6 + 5e5*4e-6 = 2 + 2 = 4.
	assert.InDelta(t, 2.0, impact["current_cost"], 1e-9)
	assert.InDelta(t, 4.0, impact["proposed_cost"], 1e-9)
	assert.InDelta(t, 2.0, impact["delta"], 1e-9)
}

func TestStandardPricePreviewWithoutLogStoreDegradesGracefully(t *testing.T) {
	store := newStandardPriceTestStore(t)
	h := &StandardPriceHandler{store: store}
	reqCtx := newStandardPriceCtx("GET", "/api/reports/standard-prices/preview?provider=openai&model=gpt-4o&input_cost_per_million=2&output_cost_per_million=4", "")
	h.preview(reqCtx)
	require.Equal(t, http.StatusOK, reqCtx.Response.StatusCode(), bodyOrEmpty(reqCtx))
	var resp map[string]any
	require.NoError(t, json.Unmarshal(reqCtx.Response.Body(), &resp))
	impact, ok := resp["impact"].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, false, impact["computed"])
}

func bodyOrEmpty(ctx *fasthttp.RequestCtx) string {
	return string(ctx.Response.Body())
}
