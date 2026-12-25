package handlers

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/pin-gou/celer-route/framework/configstore"
	"github.com/pin-gou/celer-route/framework/configstore/tables"
	"github.com/pin-gou/celer-route/framework/logstore"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/valyala/fasthttp"
)

func parseCSVBody(t *testing.T, body []byte) [][]string {
	t.Helper()
	reader := csv.NewReader(bytes.NewReader(body))
	reader.FieldsPerRecord = -1
	records, err := reader.ReadAll()
	require.NoError(t, err, "response must be valid CSV")
	return records
}

func TestReportsCostExportCSV(t *testing.T) {
	store := &fakeCostReportStore{
		prices: []*tables.TableStandardPrice{standardPriceRow("openai", "gpt-4o", 10, 20)},
		teams:  map[string]*tables.TableTeam{"team-1": {ID: "team-1", Name: "Team One"}},
	}
	ls := &fakeCostLogStore{buckets: []logstore.CostAllocationBucket{
		{DimensionID: "team-1", Provider: "openai", Model: "gpt-4o",
			Requests: 2, PromptTokens: 1000, CompletionTokens: 500, TotalTokens: 1500, ActualCost: 5},
	}}
	h := &ReportsCostHandler{store: store, logStore: ls}
	ctx := newReportsCtx()
	ctx.Request.SetRequestURI("/api/reports/cost/export")
	ctx.QueryArgs().Set("start_time", "2026-09-01T00:00:00Z")
	ctx.QueryArgs().Set("end_time", "2026-09-30T23:59:59Z")
	ctx.QueryArgs().Set("dimension", "team_id")
	ctx.QueryArgs().Set("price_mode", "standard")
	h.export(ctx)

	require.Equal(t, http.StatusOK, ctx.Response.StatusCode())
	assert.Contains(t, string(ctx.Response.Header.ContentType()), "text/csv")
	assert.Contains(t, string(ctx.Response.Header.Peek("Content-Disposition")), "cost-team_id-")

	records := parseCSVBody(t, ctx.Response.Body())
	require.GreaterOrEqual(t, len(records), 3)
	assert.Equal(t, []string{
		"dimension", "dimension_id", "name", "requests", "tokens",
		"cost_standard", "cost_actual", "cost_billed", "delta", "share_pct",
	}, records[0])
	dataRow := records[1]
	assert.Equal(t, "team_id", dataRow[0])
	assert.Equal(t, "team-1", dataRow[1])
	assert.Equal(t, "Team One", dataRow[2])
	assert.Equal(t, "2", dataRow[3])
	assert.Equal(t, "1500", dataRow[4])
	assert.Equal(t, "0.0200000000", dataRow[5], "standard cost re-priced from the price book")
	assert.Equal(t, "5.0000000000", dataRow[6], "actual cost from logs")
	assert.Equal(t, "0.0200000000", dataRow[7], "billed follows standard profile")
	assert.Equal(t, "4.9800000000", dataRow[8], "delta = actual - standard")
	totalRow := records[2]
	assert.Equal(t, "total", totalRow[0])
}

func TestReportsCostExportDegradesAndValidates(t *testing.T) {
	h := &ReportsCostHandler{}
	ctx := newReportsCtx()
	ctx.Request.SetRequestURI("/api/reports/cost/export")
	ctx.QueryArgs().Set("dimension", "team_id")
	h.export(ctx)
	assert.Equal(t, http.StatusServiceUnavailable, ctx.Response.StatusCode(), "no log store => 503 like gateway-delta export")

	ctx = newReportsCtx()
	ctx.Request.SetRequestURI("/api/reports/cost/export")
	ctx.QueryArgs().Set("dimension", "bogus")
	h.export(ctx)
	assert.Equal(t, http.StatusBadRequest, ctx.Response.StatusCode())
}

func TestReportsCostSummaryNotesMissingLogStore(t *testing.T) {
	h := &ReportsCostHandler{}
	ctx := newReportsCtx()
	ctx.Request.SetRequestURI("/api/reports/cost/summary")
	ctx.QueryArgs().Set("dimension", "team_id")
	h.summary(ctx)
	require.Equal(t, http.StatusOK, ctx.Response.StatusCode())
	body := decodeCostReportBody(t, ctx.Response.Body())
	assert.Equal(t, "log store not configured", body["note"])
}

func TestReconciliationExportCSV(t *testing.T) {
	notes := "applied calibration"
	batch := &tables.TableBillingReconciliation{
		ID: "recon-1", Provider: "openai",
		PeriodStart: time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC),
		PeriodEnd:   time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC),
		Source:      tables.ReconciliationSourceInvoice,
		Status:      tables.ReconciliationStatusMatched,
		GatewayCost: 100, ProviderCost: 110, Delta: 10, Notes: &notes,
	}
	tokenDelta := 5.0
	priceDelta := 10.0
	store := &fakeReconciliationStore{
		batch: batch,
		items: []tables.TableBillingReconItem{{
			ID: 1, ReconciliationID: "recon-1", Model: "gpt-4o",
			GatewayRequests: 10, GatewayTokens: 2000, GatewayCost: 100,
			ProviderRequests: 10, ProviderTokens: 2100, ProviderCost: 110,
			TokenDeltaPct: &tokenDelta, PriceDeltaPct: &priceDelta,
		}},
	}
	h := NewReportsReconciliationHandler(store, nil, nil, nil, nil)
	ctx := dispatchReconRoute(t, h, fasthttp.MethodGet, "/api/reports/reconciliations/recon-1/export", nil, "")

	require.Equal(t, http.StatusOK, ctx.Response.StatusCode())
	assert.Contains(t, string(ctx.Response.Header.ContentType()), "text/csv")
	assert.Contains(t, string(ctx.Response.Header.Peek("Content-Disposition")), "reconciliation-recon-1-")
	records := parseCSVBody(t, ctx.Response.Body())
	require.Len(t, records, 3)
	assert.Equal(t, "section", records[0][0])
	assert.Equal(t, "batch", records[1][0])
	assert.Equal(t, "recon-1", records[1][1])
	assert.Equal(t, "openai", records[1][2])
	assert.Equal(t, "invoice_upload", records[1][6])
	assert.Equal(t, "matched", records[1][7])
	assert.Equal(t, "item", records[2][0])
	assert.Equal(t, "gpt-4o", records[2][3])
}

func TestReconciliationExportNotFound(t *testing.T) {
	store := &fakeReconciliationStore{lookupErr: configstore.ErrNotFound}
	h := NewReportsReconciliationHandler(store, nil, nil, nil, nil)
	ctx := newReportsCtx()
	ctx.Request.SetRequestURI("/api/reports/reconciliations/missing/export")
	ctx.SetUserValue("id", "missing")
	h.export(ctx)
	assert.Equal(t, http.StatusNotFound, ctx.Response.StatusCode())
}

type fakeIdleKeysStore struct {
	configstore.ConfigStore
	rows      []tables.TableVirtualKey
	total     int64
	gotLimit  int
	gotOffset int
	gotFilter configstore.IdleVirtualKeyFilter
	gotThresh time.Time
	teams     map[string]*tables.TableTeam
	users     map[string]*tables.TableUser
}

func (f *fakeIdleKeysStore) ListIdleVirtualKeys(_ context.Context, threshold time.Time, limit, offset int, filter configstore.IdleVirtualKeyFilter) ([]tables.TableVirtualKey, int64, error) {
	f.gotThresh = threshold
	f.gotLimit = limit
	f.gotOffset = offset
	f.gotFilter = filter
	return f.rows, f.total, nil
}

func (f *fakeIdleKeysStore) GetTeam(_ context.Context, id string) (*tables.TableTeam, error) {
	return f.teams[id], nil
}

func (f *fakeIdleKeysStore) GetUserByID(_ context.Context, id string) (*tables.TableUser, error) {
	return f.users[id], nil
}

func TestIdleKeysHandlerSearchActiveAndAttribution(t *testing.T) {
	teamID := "team-1"
	userID := "user-1"
	store := &fakeIdleKeysStore{
		total: 42,
		rows: []tables.TableVirtualKey{{
			ID: "vk-1", Name: "Idle Key", TeamID: &teamID, UserID: &userID,
		}},
		teams: map[string]*tables.TableTeam{teamID: {ID: teamID, Name: "Team One"}},
		users: map[string]*tables.TableUser{userID: {ID: userID, DisplayName: "Alice"}},
	}
	h := NewIdleKeysHandler(store)
	ctx := newReportsCtx()
	ctx.Request.SetRequestURI("/api/reports/idle-keys")
	ctx.QueryArgs().Set("idle_days", "45")
	ctx.QueryArgs().Set("limit", "25")
	ctx.QueryArgs().Set("offset", "25")
	ctx.QueryArgs().Set("search", "idle")
	ctx.QueryArgs().Set("only_active", "true")
	h.listIdle(ctx)

	require.Equal(t, http.StatusOK, ctx.Response.StatusCode())
	assert.Equal(t, "idle", store.gotFilter.Search)
	assert.True(t, store.gotFilter.OnlyActive)
	assert.Equal(t, 25, store.gotLimit)
	assert.Equal(t, 25, store.gotOffset)

	var body map[string]any
	require.NoError(t, json.Unmarshal(ctx.Response.Body(), &body))
	assert.EqualValues(t, 42, body["total"])
	assert.Equal(t, "idle", body["search"])
	assert.Equal(t, true, body["only_active"])
	rows := body["rows"].([]any)
	require.Len(t, rows, 1)
	row := rows[0].(map[string]any)
	assert.Equal(t, "Team One", row["team_name"])
	assert.Equal(t, "Alice", row["user_name"])
}

type fakeBudgetsStore struct {
	configstore.ConfigStore
	budgets      []tables.TableBudget
	teams        map[string]*tables.TableTeam
	customers    map[string]*tables.TableCustomer
	vks          map[string]*tables.TableVirtualKey
	modelConfigs map[string]*tables.TableModelConfig
}

func (f *fakeBudgetsStore) GetBudgets(context.Context) ([]tables.TableBudget, error) {
	return f.budgets, nil
}

func (f *fakeBudgetsStore) GetTeam(_ context.Context, id string) (*tables.TableTeam, error) {
	return f.teams[id], nil
}

func (f *fakeBudgetsStore) GetCustomer(_ context.Context, id string) (*tables.TableCustomer, error) {
	return f.customers[id], nil
}

func (f *fakeBudgetsStore) GetVirtualKey(_ context.Context, id string) (*tables.TableVirtualKey, error) {
	return f.vks[id], nil
}

func (f *fakeBudgetsStore) GetModelConfigByID(_ context.Context, id string) (*tables.TableModelConfig, error) {
	return f.modelConfigs[id], nil
}

func TestGovernanceGetBudgetsEnrichesOwnerAttribution(t *testing.T) {
	teamID := "team-1"
	vkID := "vk-1"
	store := &fakeBudgetsStore{
		budgets: []tables.TableBudget{
			{ID: "budget-team", MaxLimit: 100, ResetDuration: "1d", TeamID: &teamID},
			{ID: "budget-vk", MaxLimit: 50, ResetDuration: "1d", VirtualKeyID: &vkID},
			{ID: "budget-free", MaxLimit: 10, ResetDuration: "1d"},
		},
		teams: map[string]*tables.TableTeam{teamID: {ID: teamID, Name: "Team One"}},
		vks:   map[string]*tables.TableVirtualKey{vkID: {ID: vkID, Name: "Key One"}},
	}
	h := &GovernanceHandler{configStore: store}
	ctx := newReportsCtx()
	ctx.Request.SetRequestURI("/api/governance/budgets")
	h.getBudgets(ctx)

	require.Equal(t, http.StatusOK, ctx.Response.StatusCode())
	var body map[string]any
	require.NoError(t, json.Unmarshal(ctx.Response.Body(), &body))
	assert.EqualValues(t, 3, body["count"])
	budgets := body["budgets"].([]any)
	require.Len(t, budgets, 3)

	teamBudget := budgets[0].(map[string]any)
	assert.Equal(t, "team", teamBudget["owner_type"])
	assert.Equal(t, teamID, teamBudget["owner_id"])
	assert.Equal(t, "Team One", teamBudget["owner_name"])
	assert.Equal(t, "team", teamBudget["scope"])
	assert.EqualValues(t, 100, teamBudget["max_limit"], "original budget fields remain on the wire")

	vkBudget := budgets[1].(map[string]any)
	assert.Equal(t, "virtual_key", vkBudget["owner_type"])
	assert.Equal(t, "Key One", vkBudget["owner_name"])

	freeBudget := budgets[2].(map[string]any)
	assert.Equal(t, "unassigned", freeBudget["owner_type"])
	assert.Equal(t, "unassigned", freeBudget["scope"])
	_, hasOwnerID := freeBudget["owner_id"]
	assert.False(t, hasOwnerID, "unassigned budget omits owner_id")
}

type fakeStandardPriceListStore struct {
	configstore.ConfigStore
}

func (f *fakeStandardPriceListStore) ListStandardPrices(context.Context, configstore.StandardPriceQueryParams) ([]tables.TableStandardPrice, int64, error) {
	return nil, 0, nil
}

func TestStandardPriceListReportsLogStoreConfigured(t *testing.T) {
	ctx := newReportsCtx()
	h := &StandardPriceHandler{store: &fakeStandardPriceListStore{}}
	h.list(ctx)
	require.Equal(t, http.StatusOK, ctx.Response.StatusCode())
	var body map[string]any
	require.NoError(t, json.Unmarshal(ctx.Response.Body(), &body))
	assert.Equal(t, false, body["log_store_configured"])

	ctx = newReportsCtx()
	h = &StandardPriceHandler{store: &fakeStandardPriceListStore{}, logStore: &fakeCostLogStore{}}
	h.list(ctx)
	require.Equal(t, http.StatusOK, ctx.Response.StatusCode())
	body = map[string]any{}
	require.NoError(t, json.Unmarshal(ctx.Response.Body(), &body))
	assert.Equal(t, true, body["log_store_configured"])
}

func TestGatewayDeltaExportRejectsInvalidAccuracyAndMissingLogStore(t *testing.T) {
	h := NewReportsGatewayDeltaHandler(nil, nil)
	ctx := newReportsCtx()
	ctx.Request.SetRequestURI("/api/reports/gateway-delta/export")
	ctx.QueryArgs().Set("accuracy", "bogus")
	h.gatewayDeltaExport(ctx)
	assert.Equal(t, http.StatusBadRequest, ctx.Response.StatusCode())

	ctx = newReportsCtx()
	ctx.Request.SetRequestURI("/api/reports/gateway-delta/export")
	ctx.QueryArgs().Set("accuracy", "all")
	h.gatewayDeltaExport(ctx)
	assert.Equal(t, http.StatusServiceUnavailable, ctx.Response.StatusCode())
}
