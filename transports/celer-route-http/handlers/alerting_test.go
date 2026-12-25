package handlers

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	"github.com/pin-gou/celer-route/framework/configstore"
	"github.com/pin-gou/celer-route/framework/configstore/tables"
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
// updating a rule with spend_rate / error_rate / cache_miss_rate returns 422
// with a readable message and no internal phase code.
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

	for _, metric := range []string{
		tables.AlertMetricSpendRate,
		tables.AlertMetricErrorRate,
		tables.AlertMetricCacheMissRate,
	} {
		t.Run("create_"+metric, func(t *testing.T) {
			body := `{"name":"r","scope_type":"global","metric":"` + metric + `","threshold":5,"comparison":"gte","cooldown_minutes":60,"status":"enabled"}`
			reqCtx := newWebhookRequestCtx(body, nil)
			h.createAlertRule(reqCtx)
			assert.Equal(t, fasthttp.StatusUnprocessableEntity, reqCtx.Response.StatusCode(), "body: %s", reqCtx.Response.Body())
			var payload map[string]any
			require.NoError(t, json.Unmarshal(reqCtx.Response.Body(), &payload))
			errField, _ := payload["error"].(map[string]any)
			message, _ := errField["message"].(string)
			assert.Contains(t, message, "not available", "message should explain metric unavailable: %s", message)
			assert.NotContains(t, message, "P1", "message must not leak internal phase code")
		})

		t.Run("update_"+metric, func(t *testing.T) {
			body := `{"name":"r","scope_type":"global","metric":"` + metric + `","threshold":5,"comparison":"gte","cooldown_minutes":60,"status":"enabled"}`
			reqCtx := newWebhookRequestCtx(body, map[string]string{"id": existing.ID})
			h.updateAlertRule(reqCtx)
			assert.Equal(t, fasthttp.StatusUnprocessableEntity, reqCtx.Response.StatusCode(), "body: %s", reqCtx.Response.Body())
			var payload map[string]any
			require.NoError(t, json.Unmarshal(reqCtx.Response.Body(), &payload))
			errField, _ := payload["error"].(map[string]any)
			message, _ := errField["message"].(string)
			assert.Contains(t, message, "not available", "message should explain metric unavailable: %s", message)
			assert.NotContains(t, message, "P1", "message must not leak internal phase code")
		})
	}
}
