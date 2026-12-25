package handlers

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/pin-gou/celer-route/core/schemas"
	"github.com/pin-gou/celer-route/framework/configstore"
	"github.com/pin-gou/celer-route/framework/configstore/tables"
	"github.com/pin-gou/celer-route/framework/logstore"
	"github.com/pin-gou/celer-route/framework/sidekiq"
	"github.com/pin-gou/celer-route/framework/webhooks"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/valyala/fasthttp"
)

// TestComputeBudgetProjectionStableZeroRate covers the "no projection"
// case: when the rate is non-positive (spend flat or refunding), the
// projection is reported as low risk and HoursToExhaust stays nil so
// the UI does not surface "will exhaust in -3 hours".
func TestComputeBudgetProjectionStableZeroRate(t *testing.T) {
	now := time.Now().UTC()
	samples := []tables.TableBudgetSnapshot{
		{BudgetID: "b1", UsedAmount: 10, MaxAmount: 100, SampledAt: now.Add(-2 * time.Hour)},
		{BudgetID: "b1", UsedAmount: 10, MaxAmount: 100, SampledAt: now.Add(-1 * time.Hour)},
		{BudgetID: "b1", UsedAmount: 10, MaxAmount: 100, SampledAt: now},
	}
	proj := computeBudgetProjection(samples)
	assert.Equal(t, "low", proj.Risk)
	assert.Nil(t, proj.HoursToExhaust, "no hours-to-exhaust when rate <= 0")
}

// TestComputeBudgetProjectionFastExhaust covers the high-risk case:
// the spend rate projects exhaustion within 24 hours, so the
// classification lands on "high" even though the current usage is
// still under 50%.
func TestComputeBudgetProjectionFastExhaust(t *testing.T) {
	now := time.Now().UTC()
	samples := []tables.TableBudgetSnapshot{
		{BudgetID: "b1", UsedAmount: 10, MaxAmount: 100, SampledAt: now.Add(-2 * time.Hour)},
		{BudgetID: "b1", UsedAmount: 30, MaxAmount: 100, SampledAt: now.Add(-1 * time.Hour)},
		{BudgetID: "b1", UsedAmount: 50, MaxAmount: 100, SampledAt: now},
	}
	proj := computeBudgetProjection(samples)
	assert.Equal(t, "high", proj.Risk)
	require.NotNil(t, proj.HoursToExhaust)
	assert.Less(t, *proj.HoursToExhaust, 24.0, "should exhaust within 24h")
}

// TestComputeBudgetProjectionZeroRateHighUsage guards K6②: a flat or
// refunding rate must not hide a budget that is already nearly spent. The
// risk classification still comes from the usage percent, so 95% usage with
// rate <= 0 is high risk rather than "low".
func TestComputeBudgetProjectionZeroRateHighUsage(t *testing.T) {
	now := time.Now().UTC()
	samples := []tables.TableBudgetSnapshot{
		{BudgetID: "b1", UsedAmount: 95, MaxAmount: 100, SampledAt: now.Add(-2 * time.Hour)},
		{BudgetID: "b1", UsedAmount: 95, MaxAmount: 100, SampledAt: now.Add(-1 * time.Hour)},
		{BudgetID: "b1", UsedAmount: 95, MaxAmount: 100, SampledAt: now},
	}
	proj := computeBudgetProjection(samples)
	assert.Equal(t, "high", proj.Risk, "95% usage must stay high risk even with zero rate")
	assert.Nil(t, proj.HoursToExhaust, "no hours-to-exhaust when rate <= 0")
}

// TestComputeBudgetProjectionZeroRateMediumUsage covers the medium bucket
// (>= 75% usage) on the non-positive-rate path.
func TestComputeBudgetProjectionZeroRateMediumUsage(t *testing.T) {
	now := time.Now().UTC()
	samples := []tables.TableBudgetSnapshot{
		{BudgetID: "b1", UsedAmount: 80, MaxAmount: 100, SampledAt: now.Add(-2 * time.Hour)},
		{BudgetID: "b1", UsedAmount: 80, MaxAmount: 100, SampledAt: now},
	}
	proj := computeBudgetProjection(samples)
	assert.Equal(t, "medium", proj.Risk, "80% usage must be medium risk even with zero rate")
	assert.Nil(t, proj.HoursToExhaust)
}

// TestBudgetProjectionEndpointNoSnapshotsCarriesReasonCode pins the
// additive, localizable reason contract on the no-snapshot fallback.
func TestBudgetProjectionEndpointNoSnapshotsCarriesReasonCode(t *testing.T) {
	store := newAlertingHandlerTestStore(t)
	budget := &tables.TableBudget{
		ID:            "b-no-snap",
		MaxLimit:      100,
		ResetDuration: "1d",
		LastReset:     time.Now().UTC().Add(-time.Hour),
		CurrentUsage:  30,
	}
	require.NoError(t, store.DB().Create(budget).Error)

	h := NewAlertingHandler(store, nil, nil)
	reqCtx := newAlertingRequestCtx(fasthttp.MethodGet, "/", "", map[string]string{"id": budget.ID})
	h.budgetProjection(reqCtx)
	require.Equal(t, fasthttp.StatusOK, reqCtx.Response.StatusCode(), "body: %s", reqCtx.Response.Body())
	payload := decodeJSONResponse(t, reqCtx)
	assert.Equal(t, false, payload["has_projection"])
	assert.Equal(t, "low", payload["risk_level"])
	assert.Equal(t, "no_snapshots", payload["reason_code"])
	assert.NotEmpty(t, payload["reason"])
	assert.Contains(t, payload, "risk_thresholds")
}

// TestSnapshotBudgetsNowReturnsJobID guards K8/R6: the handler used to
// return only {"status":"queued"} even though its doc comment promised a
// job id the UI could poll. The response must carry the real sidekiq job id
// and that row must exist.
func TestSnapshotBudgetsNowReturnsJobID(t *testing.T) {
	store := newAlertingHandlerTestStore(t)
	ctx := context.Background()
	runner := sidekiq.New(store, testLogger{}, 1, "")
	t.Cleanup(runner.Shutdown)

	h := NewAlertingHandler(store, nil, runner)
	reqCtx := newAlertingRequestCtx(fasthttp.MethodPost, "/api/alert-rules/snapshot-budgets", "", nil)
	h.snapshotBudgetsNow(reqCtx)
	require.Equal(t, fasthttp.StatusOK, reqCtx.Response.StatusCode(), "body: %s", reqCtx.Response.Body())
	payload := decodeJSONResponse(t, reqCtx)
	assert.Equal(t, "queued", payload["status"])
	jobID, _ := payload["job_id"].(string)
	require.NotEmpty(t, jobID, "snapshot-budgets response must include job_id")
	assert.Equal(t, "budget_snapshot", payload["kind"])

	job, err := store.GetSidekiqJob(ctx, jobID)
	require.NoError(t, err)
	require.NotNil(t, job, "enqueued job row must exist for job_id %s", jobID)
	assert.Equal(t, "budget_snapshot", job.Kind)
}

// TestComputeBudgetProjectionTooFewSamples: with < 2 samples we cannot
// fit a line, so the function falls back to the simple percentage
// classifier. The risk must reflect the latest sample's usage, not
// the threshold buckets.
func TestComputeBudgetProjectionTooFewSamples(t *testing.T) {
	now := time.Now().UTC()
	samples := []tables.TableBudgetSnapshot{
		{BudgetID: "b1", UsedAmount: 95, MaxAmount: 100, SampledAt: now},
	}
	proj := computeBudgetProjection(samples)
	assert.Equal(t, "high", proj.Risk, "95% usage → high even without enough samples")
}

// TestComputeBudgetProjectionEmpty: with no samples at all we get a
// zero-rate / low-risk projection. The handler's fallback path covers
// this in the API layer.
func TestComputeBudgetProjectionEmpty(t *testing.T) {
	proj := computeBudgetProjection(nil)
	assert.Equal(t, "low", proj.Risk)
}

// TestRiskLevelDirect covers the threshold buckets so a future edit to
// the buckets (e.g. 75 → 70) surfaces here rather than in a UI test.
func TestRiskLevelDirect(t *testing.T) {
	cases := []struct {
		percent, hours float64
		want           string
	}{
		{95, 0, "high"},
		{80, 0, "medium"},
		{50, 0, "low"},
		{50, 12, "high"},   // 12h to exhaust → high
		{50, 48, "medium"}, // 48h → medium
		{50, 100, "low"},   // 100h → low
	}
	for _, c := range cases {
		got := riskLevel(c.percent, c.hours)
		assert.Equal(t, c.want, got, "percent=%.0f hours=%.0f", c.percent, c.hours)
	}
}

// TestSafePercentZeroMax covers the degenerate case where the budget
// has no max (zero or negative) — the helper returns 0 to avoid NaN
// propagating into the JSON response.
func TestSafePercentZeroMax(t *testing.T) {
	assert.Equal(t, 0.0, safePercent(50, 0))
	assert.Equal(t, 0.0, safePercent(50, -10))
	assert.Equal(t, 75.0, safePercent(75, 100))
}

// newAlertingHandlerTestStore builds a real sqlite-backed configstore so the
// handler tests exercise the full create/update validation path (table hook +
// handler 422 gate) rather than a mock.
func newAlertingHandlerTestStore(t *testing.T) configstore.ConfigStore {
	t.Helper()
	store, err := configstore.NewConfigStore(context.Background(), &configstore.Config{
		Enabled: true,
		Type:    configstore.ConfigStoreTypeSQLite,
		Config:  &configstore.SQLiteConfig{Path: filepath.Join(t.TempDir(), "alerting.db")},
	}, testLogger{})
	require.NoError(t, err)
	t.Cleanup(func() { _ = store.Close(context.Background()) })
	return store
}

// TestAlertRuleHandlerRejectsUnavailableMetrics verifies that creating or
// updating a rule with cache_miss_rate returns 422 with a readable message
// and no internal phase code, while spend_rate / error_rate are accepted now
// that their background evaluators exist.
func TestAlertRuleHandlerRejectsUnavailableMetrics(t *testing.T) {
	store := newAlertingHandlerTestStore(t)
	h := NewAlertingHandler(store, nil, nil)
	ctx := context.Background()

	// Seed a valid rule first so update has a target.
	existing := &tables.TableAlertRule{
		Name:            "base",
		ScopeType:       tables.AlertScopeGlobal,
		Metric:          tables.AlertMetricBudgetUsagePercent,
		Threshold:       80,
		Comparison:      tables.AlertComparisonGTE,
		CooldownMinutes: 60,
		Status:          tables.AlertStatusEnabled,
	}
	require.NoError(t, store.CreateAlertRule(ctx, existing))

	bodyFor := func(metric string) string {
		return `{"name":"r","scope_type":"global","metric":"` + metric + `","threshold":5,"comparison":"gte","cooldown_minutes":60,"status":"enabled"}`
	}

	// cache_miss_rate stays gated with 422.
	for _, op := range []string{"create", "update"} {
		t.Run(op+"_cache_miss_rate", func(t *testing.T) {
			reqCtx := newWebhookRequestCtx(bodyFor(tables.AlertMetricCacheMissRate), map[string]string{"id": existing.ID})
			if op == "create" {
				h.createAlertRule(reqCtx)
			} else {
				h.updateAlertRule(reqCtx)
			}
			assert.Equal(t, fasthttp.StatusUnprocessableEntity, reqCtx.Response.StatusCode(), "body: %s", reqCtx.Response.Body())
			var payload map[string]any
			require.NoError(t, json.Unmarshal(reqCtx.Response.Body(), &payload))
			errField, _ := payload["error"].(map[string]any)
			message, _ := errField["message"].(string)
			assert.Contains(t, message, "not available", "message should explain metric unavailable: %s", message)
			assert.NotContains(t, message, "P1", "message must not leak internal phase code")
		})
	}

	// spend_rate / error_rate now persist via create and update.
	for _, metric := range []string{tables.AlertMetricSpendRate, tables.AlertMetricErrorRate} {
		t.Run("create_"+metric, func(t *testing.T) {
			reqCtx := newWebhookRequestCtx(bodyFor(metric), nil)
			h.createAlertRule(reqCtx)
			assert.EqualValues(t, fasthttp.StatusOK, reqCtx.Response.StatusCode(), "body: %s", reqCtx.Response.Body())
			payload := decodeJSONResponse(t, reqCtx)
			assert.Equal(t, metric, payload["metric"])
		})
		t.Run("update_"+metric, func(t *testing.T) {
			reqCtx := newWebhookRequestCtx(bodyFor(metric), map[string]string{"id": existing.ID})
			h.updateAlertRule(reqCtx)
			assert.EqualValues(t, fasthttp.StatusOK, reqCtx.Response.StatusCode(), "body: %s", reqCtx.Response.Body())
			payload := decodeJSONResponse(t, reqCtx)
			assert.Equal(t, metric, payload["metric"])
		})
	}

	// A user-scope rule is accepted by the handler (no enum drift).
	t.Run("create_user_scope_spend_rate", func(t *testing.T) {
		body := `{"name":"user spend","scope_type":"user","scope_id":"u-1","metric":"spend_rate","threshold":5,"comparison":"gte","cooldown_minutes":60,"status":"enabled"}`
		reqCtx := newWebhookRequestCtx(body, nil)
		h.createAlertRule(reqCtx)
		assert.EqualValues(t, fasthttp.StatusOK, reqCtx.Response.StatusCode(), "body: %s", reqCtx.Response.Body())
		payload := decodeJSONResponse(t, reqCtx)
		assert.Equal(t, "user", payload["scope_type"])
		assert.Equal(t, "u-1", payload["scope_id"])
	})
}

// TestAlertRuleHandlersCRUDListFiltersAndDelete covers the admin CRUD
// contract end to end: create, filter by search/scope/metric/status, fetch
// the {rule, recent_events} wrapper, update and delete (then 404).
func TestAlertRuleHandlersCRUDListFiltersAndDelete(t *testing.T) {
	store := newAlertingHandlerTestStore(t)
	h := NewAlertingHandler(store, nil, nil)

	create := func(name, scopeType, scopeID, metric, status string, threshold float64) string {
		body := fmt.Sprintf(
			`{"name":%q,"scope_type":%q,"scope_id":%q,"metric":%q,"threshold":%v,"comparison":"gte","cooldown_minutes":60,"status":%q,"channels":[{"type":"webhook","webhook_id":"wh-test"}]}`,
			name, scopeType, scopeID, metric, threshold, status,
		)
		reqCtx := newWebhookRequestCtx(body, nil)
		h.createAlertRule(reqCtx)
		require.EqualValues(t, fasthttp.StatusOK, reqCtx.Response.StatusCode(), "body: %s", reqCtx.Response.Body())
		payload := decodeJSONResponse(t, reqCtx)
		id, _ := payload["id"].(string)
		require.NotEmpty(t, id)
		return id
	}

	teamRuleID := create("Team Alpha budget", tables.AlertScopeTeam, "team-1", tables.AlertMetricBudgetUsageAmount, tables.AlertStatusEnabled, 500)
	errorRuleID := create("Global error spike", tables.AlertScopeGlobal, "", tables.AlertMetricErrorRate, tables.AlertStatusDisabled, 10)

	listRules := func(query string) ([]any, int64) {
		reqCtx := newAlertingRequestCtx(http.MethodGet, "/api/alert-rules"+query, "", nil)
		h.listAlertRules(reqCtx)
		require.Equal(t, fasthttp.StatusOK, reqCtx.Response.StatusCode(), "body: %s", reqCtx.Response.Body())
		payload := decodeJSONResponse(t, reqCtx)
		rules, _ := payload["rules"].([]any)
		total, _ := payload["total"].(float64)
		return rules, int64(total)
	}

	rules, total := listRules("?search=Alpha")
	require.Equal(t, int64(1), total)
	require.Len(t, rules, 1)
	assert.Equal(t, teamRuleID, rules[0].(map[string]any)["id"])

	rules, total = listRules("?scope_type=team&scope_id=team-1")
	require.Equal(t, int64(1), total)
	require.Len(t, rules, 1)
	assert.Equal(t, teamRuleID, rules[0].(map[string]any)["id"])

	rules, total = listRules("?metric=error_rate&status=disabled")
	require.Equal(t, int64(1), total)
	require.Len(t, rules, 1)
	assert.Equal(t, errorRuleID, rules[0].(map[string]any)["id"])

	// Detail response is the {rule, recent_events} wrapper.
	detailCtx := newAlertingRequestCtx(http.MethodGet, "/api/alert-rules/"+teamRuleID, "", map[string]string{"id": teamRuleID})
	h.getAlertRule(detailCtx)
	require.Equal(t, fasthttp.StatusOK, detailCtx.Response.StatusCode())
	detail := decodeJSONResponse(t, detailCtx)
	ruleObj, ok := detail["rule"].(map[string]any)
	require.True(t, ok, "detail must wrap rule under rule key")
	assert.Equal(t, "Team Alpha budget", ruleObj["name"])
	assert.Contains(t, detail, "recent_events")

	// Update persists new threshold/status.
	updateBody := fmt.Sprintf(
		`{"name":"Team Alpha budget","scope_type":"team","scope_id":"team-1","metric":"budget_usage_amount","threshold":750,"comparison":"gte","cooldown_minutes":60,"status":"disabled","channels":[{"type":"webhook","webhook_id":"wh-test"}]}`,
	)
	updateCtx := newWebhookRequestCtx(updateBody, map[string]string{"id": teamRuleID})
	h.updateAlertRule(updateCtx)
	require.EqualValues(t, fasthttp.StatusOK, updateCtx.Response.StatusCode(), "body: %s", updateCtx.Response.Body())
	updated := decodeJSONResponse(t, updateCtx)
	assert.EqualValues(t, 750, updated["threshold"])
	assert.Equal(t, tables.AlertStatusDisabled, updated["status"])

	// Delete removes the row and a subsequent GET returns 404.
	deleteCtx := newAlertingRequestCtx(http.MethodDelete, "/api/alert-rules/"+teamRuleID, "", map[string]string{"id": teamRuleID})
	h.deleteAlertRule(deleteCtx)
	require.Equal(t, fasthttp.StatusOK, deleteCtx.Response.StatusCode(), "body: %s", deleteCtx.Response.Body())
	missingCtx := newAlertingRequestCtx(http.MethodGet, "/api/alert-rules/"+teamRuleID, "", map[string]string{"id": teamRuleID})
	h.getAlertRule(missingCtx)
	assert.Equal(t, fasthttp.StatusNotFound, missingCtx.Response.StatusCode())

	_, total = listRules("?scope_type=team&scope_id=team-1")
	assert.Equal(t, int64(0), total)
}

func newAlertingRequestCtx(method, uri, body string, pathParams map[string]string) *fasthttp.RequestCtx {
	var req fasthttp.Request
	req.Header.SetMethod(method)
	if uri == "" {
		uri = "/"
	}
	req.SetRequestURI(uri)
	req.SetBodyString(body)
	ctx := &fasthttp.RequestCtx{}
	ctx.Init(&req, &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 12345}, nil)
	for key, value := range pathParams {
		ctx.SetUserValue(key, value)
	}
	return ctx
}

type alertingTestResolver struct {
	endpoints map[string]*tables.TableWebhookEndpoint
}

func (r *alertingTestResolver) WebhookEndpointByID(id string) (*tables.TableWebhookEndpoint, bool) {
	ep, ok := r.endpoints[id]
	return ep, ok
}

func (r *alertingTestResolver) WebhookEndpoints() []*tables.TableWebhookEndpoint {
	out := make([]*tables.TableWebhookEndpoint, 0, len(r.endpoints))
	for _, ep := range r.endpoints {
		out = append(out, ep)
	}
	return out
}

type alertingTestDispatcherLogStore struct{}

func (alertingTestDispatcherLogStore) FindAsyncJobByID(context.Context, string) (*logstore.AsyncJob, error) {
	return nil, nil
}

func (alertingTestDispatcherLogStore) CreateWebhookDelivery(context.Context, *logstore.WebhookDelivery) error {
	return nil
}

// TestAlertRuleTestSendReportsRealPerChannelResults pins K4: the /test
// endpoint must report each channel's real outcome (delivered/failed/
// disabled/not_subscribed/endpoint_not_found), never fake success, and the
// persisted test event id must fit varchar(36).
func TestAlertRuleTestSendReportsRealPerChannelResults(t *testing.T) {
	store := newAlertingHandlerTestStore(t)
	ctx := context.Background()

	okReceiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	defer okReceiver.Close()
	failReceiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte("boom"))
	}))
	defer failReceiver.Close()

	secret := schemas.SecretVar{Val: "whsec_MfKQ9r8GKYqrTwjUPD8ILPZIo2LaLaSw"}
	mkEndpoint := func(id, url string, events []tables.WebhookEvent, disabled bool) *tables.TableWebhookEndpoint {
		return &tables.TableWebhookEndpoint{
			ID:                  id,
			Name:                id,
			URL:                 url,
			AllowPrivateNetwork: true,
			Events:              events,
			Disabled:            disabled,
			Secret:              nil,
		}
	}
	// Sign() needs a valid whsec_ secret, so attach one through the public
	// SecretVar type on the delivery endpoints below.
	resolver := &alertingTestResolver{endpoints: map[string]*tables.TableWebhookEndpoint{
		"ep-ok":       mkEndpoint("ep-ok", okReceiver.URL, []tables.WebhookEvent{tables.WebhookEventAlertBudgetThreshold}, false),
		"ep-fail":     mkEndpoint("ep-fail", failReceiver.URL, []tables.WebhookEvent{tables.WebhookEventAlertBudgetThreshold}, false),
		"ep-disabled": mkEndpoint("ep-disabled", okReceiver.URL, []tables.WebhookEvent{tables.WebhookEventAlertBudgetThreshold}, true),
		"ep-unsub":    mkEndpoint("ep-unsub", okReceiver.URL, []tables.WebhookEvent{tables.WebhookEventAsyncJobCompleted}, false),
	}}
	for _, ep := range resolver.endpoints {
		ep.Secret = &secret
	}
	dispatcher := webhooks.NewDispatcher(ctx, "", time.Hour, store, alertingTestDispatcherLogStore{}, resolver, testLogger{})
	t.Cleanup(dispatcher.Stop)
	h := NewAlertingHandler(store, dispatcher, nil)

	rule := &tables.TableAlertRule{
		Name:            "test-send rule",
		ScopeType:       tables.AlertScopeGlobal,
		Metric:          tables.AlertMetricBudgetUsagePercent,
		Comparison:      tables.AlertComparisonGTE,
		Threshold:       80,
		CooldownMinutes: 60,
		Status:          tables.AlertStatusEnabled,
		Channels: []tables.AlertChannel{
			{Type: tables.AlertChannelTypeWebhook, WebhookID: "ep-ok"},
			{Type: tables.AlertChannelTypeWebhook, WebhookID: "ep-fail"},
			{Type: tables.AlertChannelTypeWebhook, WebhookID: "ep-disabled"},
			{Type: tables.AlertChannelTypeWebhook, WebhookID: "ep-unsub"},
			{Type: tables.AlertChannelTypeWebhook, WebhookID: "ep-missing"},
		},
	}
	require.NoError(t, store.CreateAlertRule(ctx, rule))

	reqCtx := newAlertingRequestCtx(http.MethodPost, "/api/alert-rules/"+rule.ID+"/test", "", map[string]string{"id": rule.ID})
	h.testAlertRule(reqCtx)
	require.Equal(t, fasthttp.StatusOK, reqCtx.Response.StatusCode(), "body: %s", reqCtx.Response.Body())
	payload := decodeJSONResponse(t, reqCtx)

	eventID, _ := payload["event_id"].(string)
	require.NotEmpty(t, eventID)
	assert.LessOrEqual(t, len(eventID), 36, "test event id must fit varchar(36)")
	_, err := uuid.Parse(eventID)
	assert.NoError(t, err, "test event id should be a valid uuid")

	rawChannels, ok := payload["channels"].([]any)
	require.True(t, ok)
	byWebhook := map[string]map[string]any{}
	for _, raw := range rawChannels {
		ch := raw.(map[string]any)
		byWebhook[ch["webhook_id"].(string)] = ch
	}
	assert.Equal(t, "delivered", byWebhook["ep-ok"]["status"])
	assert.EqualValues(t, http.StatusNoContent, byWebhook["ep-ok"]["status_code"])
	assert.Equal(t, "failed", byWebhook["ep-fail"]["status"])
	assert.NotEmpty(t, byWebhook["ep-fail"]["error"])
	assert.Equal(t, "disabled", byWebhook["ep-disabled"]["status"])
	assert.Equal(t, "not_subscribed", byWebhook["ep-unsub"]["status"])
	assert.Equal(t, "endpoint_not_found", byWebhook["ep-missing"]["status"])
	assert.NotEmpty(t, payload["warning"], "partial channel failure should surface a warning")
	assert.NotNil(t, payload["summary"], "response should include an aggregate summary")

	persisted, err := store.GetAlertEventByID(ctx, eventID)
	require.NoError(t, err)
	require.NotNil(t, persisted, "test event must persist with a varchar(36)-safe id")
	assert.Equal(t, rule.ID, persisted.RuleID)
}

// TestAlertEventHandlersStateOrphanAndDeliveryResults covers list/detail
// additive contract: state filter, time window, orphan readability and
// delivery result summary from logstore webhook_deliveries.
func TestAlertEventHandlersStateOrphanAndDeliveryResults(t *testing.T) {
	store := newAlertingHandlerTestStore(t)
	ctx := context.Background()
	logsStore, err := logstore.NewLogStore(ctx, &logstore.Config{
		Enabled: true,
		Type:    logstore.LogStoreTypeSQLite,
		Config:  &logstore.SQLiteConfig{Path: filepath.Join(t.TempDir(), "logs.db")},
	}, testLogger{})
	require.NoError(t, err)
	t.Cleanup(func() { _ = logsStore.Close(context.Background()) })

	rule := &tables.TableAlertRule{
		Name:            "event handler rule",
		ScopeType:       tables.AlertScopeGlobal,
		Metric:          tables.AlertMetricBudgetUsagePercent,
		Comparison:      tables.AlertComparisonGTE,
		Threshold:       80,
		CooldownMinutes: 60,
		Status:          tables.AlertStatusEnabled,
		Channels: []tables.AlertChannel{
			{Type: tables.AlertChannelTypeWebhook, WebhookID: "ep-1"},
		},
	}
	require.NoError(t, store.CreateAlertRule(ctx, rule))
	t0 := time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)
	firing := &tables.TableAlertEvent{
		RuleID:      rule.ID,
		ScopeType:   tables.AlertScopeGlobal,
		Event:       string(tables.WebhookEventAlertBudgetThreshold),
		MetricValue: 85,
		Threshold:   80,
		Message:     "firing",
		TriggeredAt: t0,
	}
	require.NoError(t, store.CreateAlertEvent(ctx, firing))
	resolvedAt := t0.Add(10 * time.Minute)
	resolved := &tables.TableAlertEvent{
		RuleID:      rule.ID,
		ScopeType:   tables.AlertScopeGlobal,
		Event:       string(tables.WebhookEventAlertBudgetThreshold),
		MetricValue: 50,
		Threshold:   80,
		Message:     "resolved",
		TriggeredAt: t0.Add(20 * time.Minute),
		ResolvedAt:  &resolvedAt,
	}
	require.NoError(t, store.CreateAlertEvent(ctx, resolved))

	require.NoError(t, logsStore.CreateWebhookDelivery(ctx, &logstore.WebhookDelivery{
		ID:         "d1",
		WebhookID:  "run-1",
		EndpointID: "ep-1",
		AsyncJobID: firing.ID,
		Event:      tables.WebhookEventAlertBudgetThreshold,
		AttemptNo:  1,
		Outcome:    logstore.WebhookDeliveryOutcomeDelivered,
		StatusCode: 204,
		CreatedAt:  t0.Add(time.Second),
	}))

	h := NewAlertingHandler(store, nil, nil)
	h.SetLogsStore(logsStore)

	// Invalid state is rejected.
	badCtx := newAlertingRequestCtx(http.MethodGet, "/api/alert-events?state=whatever", "", nil)
	h.listAlertEvents(badCtx)
	assert.Equal(t, fasthttp.StatusBadRequest, badCtx.Response.StatusCode())

	// state=firing returns only the unresolved event with readable fields.
	listCtx := newAlertingRequestCtx(http.MethodGet, "/api/alert-events?state=firing", "", nil)
	h.listAlertEvents(listCtx)
	require.Equal(t, fasthttp.StatusOK, listCtx.Response.StatusCode(), "body: %s", listCtx.Response.Body())
	payload := decodeJSONResponse(t, listCtx)
	events, ok := payload["events"].([]any)
	require.True(t, ok)
	require.Len(t, events, 1)
	ev := events[0].(map[string]any)
	assert.Equal(t, firing.ID, ev["id"])
	assert.Equal(t, rule.Name, ev["rule_name"])
	assert.Equal(t, "delivered", ev["delivery_summary"])
	results, ok := ev["delivery_results"].([]any)
	require.True(t, ok)
	require.Len(t, results, 1)
	assert.Equal(t, "delivered", results[0].(map[string]any)["status"])

	// state=resolved returns the resolved event.
	resolvedCtx := newAlertingRequestCtx(http.MethodGet, "/api/alert-events?state=resolved", "", nil)
	h.listAlertEvents(resolvedCtx)
	require.Equal(t, fasthttp.StatusOK, resolvedCtx.Response.StatusCode())
	payload = decodeJSONResponse(t, resolvedCtx)
	events = payload["events"].([]any)
	require.Len(t, events, 1)
	assert.Equal(t, resolved.ID, events[0].(map[string]any)["id"])

	// Time window filters.
	windowCtx := newAlertingRequestCtx(http.MethodGet, "/api/alert-events?start_time=2026-12-25T00:15:00Z&end_time=2026-12-25T00:30:00Z", "", nil)
	h.listAlertEvents(windowCtx)
	require.Equal(t, fasthttp.StatusOK, windowCtx.Response.StatusCode())
	payload = decodeJSONResponse(t, windowCtx)
	events = payload["events"].([]any)
	require.Len(t, events, 1)
	assert.Equal(t, resolved.ID, events[0].(map[string]any)["id"])

	// Detail remains readable after rule deletion and is marked as orphan.
	require.NoError(t, store.DeleteAlertRule(ctx, rule.ID))
	detailCtx := newAlertingRequestCtx(http.MethodGet, "/api/alert-events/"+firing.ID, "", map[string]string{"id": firing.ID})
	h.getAlertEvent(detailCtx)
	require.Equal(t, fasthttp.StatusOK, detailCtx.Response.StatusCode(), "body: %s", detailCtx.Response.Body())
	detail := decodeJSONResponse(t, detailCtx)
	assert.Equal(t, true, detail["rule_deleted"])
	assert.Empty(t, detail["rule_name"])
	assert.Equal(t, "delivered", detail["delivery_summary"])
}

// TestAlertRuleHandlersAdditiveSummary verifies the list/detail responses
// expose the additive scope_name / last_event_* / cooldown_until fields the
// admin UI renders without extra round-trips.
func TestAlertRuleHandlersAdditiveSummary(t *testing.T) {
	store := newAlertingHandlerTestStore(t)
	ctx := context.Background()
	require.NoError(t, store.DB().Create(&tables.TableTeam{ID: "t-h", Name: "Handler Team"}).Error)

	rule := &tables.TableAlertRule{
		Name:            "Handler summary",
		ScopeType:       tables.AlertScopeTeam,
		ScopeID:         "t-h",
		Metric:          tables.AlertMetricBudgetUsagePercent,
		Comparison:      tables.AlertComparisonGTE,
		Threshold:       80,
		CooldownMinutes: 60,
		Status:          tables.AlertStatusEnabled,
	}
	require.NoError(t, store.CreateAlertRule(ctx, rule))
	ev := &tables.TableAlertEvent{
		RuleID:      rule.ID,
		ScopeType:   tables.AlertScopeTeam,
		ScopeID:     "t-h",
		Event:       string(tables.WebhookEventAlertBudgetThreshold),
		MetricValue: 85,
		Threshold:   80,
		TriggeredAt: time.Now().UTC(),
	}
	require.NoError(t, store.CreateAlertEvent(ctx, ev))
	require.NoError(t, store.UpdateAlertEventDeliveryStatus(ctx, ev.ID, tables.AlertEventDeliveryStatusDelivered))

	h := NewAlertingHandler(store, nil, nil)

	listCtx := newAlertingRequestCtx(http.MethodGet, "/api/alert-rules", "", nil)
	h.listAlertRules(listCtx)
	require.Equal(t, fasthttp.StatusOK, listCtx.Response.StatusCode(), "body: %s", listCtx.Response.Body())
	listPayload := decodeJSONResponse(t, listCtx)
	rules, ok := listPayload["rules"].([]any)
	require.True(t, ok)
	require.Len(t, rules, 1)
	row := rules[0].(map[string]any)
	assert.Equal(t, "Handler Team", row["scope_name"])
	assert.Equal(t, ev.ID, row["last_event_id"])
	assert.Equal(t, tables.AlertEventDeliveryStatusDelivered, row["last_event_delivery_status"])
	assert.NotEmpty(t, row["last_triggered_at"])
	assert.NotEmpty(t, row["cooldown_until"])

	detailCtx := newAlertingRequestCtx(http.MethodGet, "/api/alert-rules/"+rule.ID, "", map[string]string{"id": rule.ID})
	h.getAlertRule(detailCtx)
	require.Equal(t, fasthttp.StatusOK, detailCtx.Response.StatusCode(), "body: %s", detailCtx.Response.Body())
	detailPayload := decodeJSONResponse(t, detailCtx)
	ruleObj := detailPayload["rule"].(map[string]any)
	assert.Equal(t, "Handler Team", ruleObj["scope_name"])
	assert.Equal(t, ev.ID, ruleObj["last_event_id"])
	recent := detailPayload["recent_events"].([]any)
	require.Len(t, recent, 1)
	assert.Equal(t, tables.AlertMetricBudgetUsagePercent, recent[0].(map[string]any)["metric"])
}
