package configstore

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/pin-gou/celer-route/framework/configstore/tables"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// newAlertingTestStore builds an in-memory sqlite-backed RDBConfigStore
// with the alert + budget tables pre-migrated. Each test gets a fresh
// schema so package-level globals cannot leak between tests.
func newAlertingTestStore(t *testing.T) *RDBConfigStore {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	require.NoError(t, err, "create test database")
	require.NoError(t, db.AutoMigrate(
		&tables.TableAlertRule{},
		&tables.TableAlertEvent{},
		&tables.TableBudgetSnapshot{},
		&tables.TableBudget{},
		&tables.TableWebhookEndpoint{},
	), "migrate alerting tables")
	s := &RDBConfigStore{logger: nil}
	s.db.Store(db)
	s.migrateOnFreshFn = func(ctx context.Context, fn func(context.Context, *gorm.DB) error) error {
		return fn(ctx, s.DB())
	}
	return s
}

// TestAlertRuleCreateRoundtrip exercises Create + Get + List + Update +
// Delete so a regression in any layer (validator, channel serialisation,
// soft delete) shows up immediately rather than in a downstream caller.
func TestAlertRuleCreateRoundtrip(t *testing.T) {
	store := newAlertingTestStore(t)
	ctx := context.Background()
	rule := &tables.TableAlertRule{
		Name:            "team 80%",
		ScopeType:       tables.AlertScopeTeam,
		ScopeID:         "t1",
		Metric:          tables.AlertMetricBudgetUsagePercent,
		Comparison:      tables.AlertComparisonGTE,
		Threshold:       80,
		CooldownMinutes: 30,
		Status:          tables.AlertStatusEnabled,
		Channels: []tables.AlertChannel{
			{Type: tables.AlertChannelTypeWebhook, WebhookID: "wh_1"},
		},
	}
	require.NoError(t, store.CreateAlertRule(ctx, rule))
	assert.NotEmpty(t, rule.ID, "CreateAlertRule should mint an id")
	assert.LessOrEqual(t, len(rule.ID), 36, "alert rule id must fit varchar(36) on Postgres")
	assert.False(t, rule.CreatedAt.IsZero(), "CreatedAt should be stamped")
	assert.Equal(t, rule.UpdatedAt, rule.CreatedAt, "UpdatedAt starts equal to CreatedAt")

	got, err := store.GetAlertRuleByID(ctx, rule.ID)
	require.NoError(t, err)
	require.NotNil(t, got)
	assert.Equal(t, "team 80%", got.Name)
	assert.Len(t, got.Channels, 1, "Channels should round-trip from JSON column")
	assert.Equal(t, "wh_1", got.Channels[0].WebhookID)

	// Update flips status, changes channels.
	got.Status = tables.AlertStatusDisabled
	got.Threshold = 90
	require.NoError(t, store.UpdateAlertRule(ctx, got))
	got2, err := store.GetAlertRuleByID(ctx, rule.ID)
	require.NoError(t, err)
	assert.Equal(t, tables.AlertStatusDisabled, got2.Status)
	assert.Equal(t, 90.0, got2.Threshold)

	// List with scope filter returns the row.
	rules, total, err := store.ListAlertRules(ctx, AlertRulesQueryParams{
		ScopeType: tables.AlertScopeTeam,
		ScopeID:   "t1",
		Limit:     10,
	})
	require.NoError(t, err)
	assert.Equal(t, int64(1), total)
	assert.Len(t, rules, 1)

	// Delete + Get returns (nil, nil).
	require.NoError(t, store.DeleteAlertRule(ctx, rule.ID))
	gone, err := store.GetAlertRuleByID(ctx, rule.ID)
	require.NoError(t, err)
	assert.Nil(t, gone)
}

// TestAlertRuleCreateRejectsUnavailableMetrics locks in the store-layer block
// for the metric that still has no evaluator (cache_miss_rate). A regression
// in the table hook would otherwise let a config import smuggle in a rule
// that is accepted but can never fire.
func TestAlertRuleCreateRejectsUnavailableMetrics(t *testing.T) {
	store := newAlertingTestStore(t)
	ctx := context.Background()
	rule := &tables.TableAlertRule{
		Name:            "unavailable",
		ScopeType:       tables.AlertScopeGlobal,
		Metric:          tables.AlertMetricCacheMissRate,
		Comparison:      tables.AlertComparisonGTE,
		Threshold:       10,
		CooldownMinutes: 60,
		Status:          tables.AlertStatusEnabled,
	}
	err := store.CreateAlertRule(ctx, rule)
	require.Error(t, err, "cache_miss_rate must be rejected at create time")
	assert.Contains(t, err.Error(), "not available", "error should explain the metric is unavailable: %v", err)
	assert.NotContains(t, err.Error(), "P1", "error must not leak internal phase codes: %v", err)
}

func TestAlertRuleSeverityDefaultsAndValidation(t *testing.T) {
	store := newAlertingTestStore(t)
	ctx := context.Background()
	rule := &tables.TableAlertRule{
		Name:            "severity default",
		ScopeType:       tables.AlertScopeGlobal,
		Metric:          tables.AlertMetricBudgetUsagePercent,
		Comparison:      tables.AlertComparisonGTE,
		Threshold:       80,
		CooldownMinutes: 60,
		Status:          tables.AlertStatusEnabled,
	}
	require.NoError(t, store.CreateAlertRule(ctx, rule))
	got, err := store.GetAlertRuleByID(ctx, rule.ID)
	require.NoError(t, err)
	require.NotNil(t, got)
	assert.Equal(t, tables.AlertSeverityWarning, got.Severity)

	rule.ID = ""
	rule.Name = "bad severity"
	rule.Severity = "urgent"
	err = store.CreateAlertRule(ctx, rule)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "severity")
}

// TestAlertRuleCreateAcceptsSpendAndErrorRateAndListsByMetric pins the Phase 7
// opening: spend_rate / error_rate persist and the background evaluator query
// returns only enabled rules for the requested metric.
func TestAlertRuleCreateAcceptsSpendAndErrorRateAndListsByMetric(t *testing.T) {
	store := newAlertingTestStore(t)
	ctx := context.Background()
	for _, metric := range []string{tables.AlertMetricSpendRate, tables.AlertMetricErrorRate} {
		rule := &tables.TableAlertRule{
			Name:            "metric " + metric,
			ScopeType:       tables.AlertScopeGlobal,
			Metric:          metric,
			Comparison:      tables.AlertComparisonGTE,
			Threshold:       10,
			CooldownMinutes: 60,
			Status:          tables.AlertStatusEnabled,
		}
		require.NoError(t, store.CreateAlertRule(ctx, rule))
	}
	// A disabled spend_rate rule must not be returned.
	disabled := &tables.TableAlertRule{
		Name:            "disabled spend",
		ScopeType:       tables.AlertScopeGlobal,
		Metric:          tables.AlertMetricSpendRate,
		Comparison:      tables.AlertComparisonGTE,
		Threshold:       20,
		CooldownMinutes: 60,
		Status:          tables.AlertStatusDisabled,
	}
	require.NoError(t, store.CreateAlertRule(ctx, disabled))

	spendRules, err := store.ListEnabledAlertRulesByMetric(ctx, tables.AlertMetricSpendRate)
	require.NoError(t, err)
	require.Len(t, spendRules, 1)
	assert.Equal(t, "metric spend_rate", spendRules[0].Name)
	assert.Equal(t, tables.AlertStatusEnabled, spendRules[0].Status)

	errorRules, err := store.ListEnabledAlertRulesByMetric(ctx, tables.AlertMetricErrorRate)
	require.NoError(t, err)
	require.Len(t, errorRules, 1)
	assert.Equal(t, "metric error_rate", errorRules[0].Name)
}

// TestListAlertRulesForScopeMixed covers the AlertEvaluator lookup:
// a team-scoped rule + a global rule must both surface for the team
// scope, while a different team's rule must not.
func TestListAlertRulesForScopeMixed(t *testing.T) {
	store := newAlertingTestStore(t)
	ctx := context.Background()
	mk := func(name, scopeType, scopeID string) {
		err := store.CreateAlertRule(ctx, &tables.TableAlertRule{
			Name:            name,
			ScopeType:       scopeType,
			ScopeID:         scopeID,
			Metric:          tables.AlertMetricBudgetUsagePercent,
			Comparison:      tables.AlertComparisonGTE,
			Threshold:       80,
			CooldownMinutes: 60,
			Status:          tables.AlertStatusEnabled,
		})
		require.NoError(t, err)
	}
	mk("global", tables.AlertScopeGlobal, "")
	mk("team A", tables.AlertScopeTeam, "tA")
	mk("team B", tables.AlertScopeTeam, "tB")
	mk("disabled team A", tables.AlertScopeTeam, "tA")
	// flip the last one off
	rules, _, _ := store.ListAlertRules(ctx, AlertRulesQueryParams{ScopeType: tables.AlertScopeTeam, ScopeID: "tA"})
	require.Len(t, rules, 2)
	for i := range rules {
		if rules[i].Name == "disabled team A" {
			rules[i].Status = tables.AlertStatusDisabled
			require.NoError(t, store.UpdateAlertRule(ctx, &rules[i]))
		}
	}
	matched, err := store.ListAlertRulesForScope(ctx, tables.AlertScopeTeam, "tA")
	require.NoError(t, err)
	require.Len(t, matched, 2, "expected global + team A enabled rules")
	names := []string{matched[0].Name, matched[1].Name}
	assert.Contains(t, names, "global")
	assert.Contains(t, names, "team A")
}

// TestAlertEventRoundtrip + cooldown lookup. Verifies CreateAlertEvent
// stamps the missing fields and LatestAlertEventForRule honors the
// "since" filter so the cooldown window is correct.
func TestAlertEventRoundtripAndCooldown(t *testing.T) {
	store := newAlertingTestStore(t)
	ctx := context.Background()
	e1 := &tables.TableAlertEvent{
		RuleID:      "r1",
		ScopeType:   tables.AlertScopeTeam,
		ScopeID:     "t1",
		Event:       string(tables.WebhookEventAlertBudgetThreshold),
		MetricValue: 81.0,
		Threshold:   80,
		Message:     "first",
		TriggeredAt: time.Now().Add(-2 * time.Minute),
	}
	require.NoError(t, store.CreateAlertEvent(ctx, e1))
	require.NotEmpty(t, e1.ID)

	e2 := &tables.TableAlertEvent{
		RuleID:      "r1",
		ScopeType:   tables.AlertScopeTeam,
		ScopeID:     "t1",
		Event:       string(tables.WebhookEventAlertBudgetThreshold),
		MetricValue: 85.0,
		Threshold:   80,
		Message:     "second",
		TriggeredAt: time.Now().Add(-30 * time.Second),
	}
	require.NoError(t, store.CreateAlertEvent(ctx, e2))

	// since = 1 minute ago → only e2 is in-window.
	latest, err := store.LatestAlertEventForRule(ctx, "r1", tables.AlertScopeTeam, "t1", time.Now().Add(-1*time.Minute))
	require.NoError(t, err)
	require.NotNil(t, latest)
	assert.Equal(t, "second", latest.Message)
	assert.Equal(t, e2.ID, latest.ID)

	// since = 5 minutes ago → both events qualify; Latest picks the
	// most-recent trigger (e2 by timestamp).
	latest5, err := store.LatestAlertEventForRule(ctx, "r1", tables.AlertScopeTeam, "t1", time.Now().Add(-5*time.Minute))
	require.NoError(t, err)
	require.NotNil(t, latest5)
	assert.Equal(t, e2.ID, latest5.ID)

	// missing rule/scope returns (nil, nil).
	none, err := store.LatestAlertEventForRule(ctx, "ghost", tables.AlertScopeTeam, "t1", time.Now().Add(-time.Minute))
	require.NoError(t, err)
	assert.Nil(t, none)
}

// TestBudgetSnapshotCreateAndLatest covers the projection endpoint's
// data source: writes sample, reads back latest, lists by budget id.
func TestBudgetSnapshotCreateAndLatest(t *testing.T) {
	store := newAlertingTestStore(t)
	ctx := context.Background()
	for i, used := range []float64{1, 5, 12} {
		err := store.CreateBudgetSnapshot(ctx, &tables.TableBudgetSnapshot{
			BudgetID:   "b1",
			UsedAmount: used,
			MaxAmount:  100,
			SampledAt:  time.Now().Add(time.Duration(i) * time.Minute),
		})
		require.NoError(t, err)
	}
	latest, err := store.LatestBudgetSnapshot(ctx, "b1")
	require.NoError(t, err)
	require.NotNil(t, latest)
	assert.Equal(t, 12.0, latest.UsedAmount)

	all, err := store.ListBudgetSnapshotsForBudget(ctx, "b1", 100)
	require.NoError(t, err)
	assert.Len(t, all, 3)
}

// TestBudgetSnapshotUniqueIndex: writing two snapshots for the same
// (budget_id, sampled_at) must fail at the database layer. This guards
// against a future refactor that accidentally drops the index.
func TestBudgetSnapshotUniqueIndex(t *testing.T) {
	store := newAlertingTestStore(t)
	ctx := context.Background()
	t0 := time.Now().UTC().Truncate(time.Second)
	require.NoError(t, store.CreateBudgetSnapshot(ctx, &tables.TableBudgetSnapshot{
		BudgetID: "b1", UsedAmount: 5, MaxAmount: 100, SampledAt: t0,
	}))
	err := store.CreateBudgetSnapshot(ctx, &tables.TableBudgetSnapshot{
		BudgetID: "b1", UsedAmount: 7, MaxAmount: 100, SampledAt: t0,
	})
	require.Error(t, err, "duplicate (budget_id, sampled_at) must be rejected")
}

// TestBudgetSnapshotListReturnsLatestN guards K6①: once a budget has more
// than N snapshots, the projection must read the newest N samples, not the
// earliest N from when the budget was created. The returned slice stays
// oldest-first so the linear fit can keep using first/last directly.
func TestBudgetSnapshotListReturnsLatestN(t *testing.T) {
	store := newAlertingTestStore(t)
	ctx := context.Background()
	base := time.Now().UTC().Add(-time.Duration(205) * time.Minute).Truncate(time.Second)
	const total = 205
	for i := 0; i < total; i++ {
		require.NoError(t, store.CreateBudgetSnapshot(ctx, &tables.TableBudgetSnapshot{
			BudgetID:   "b-many",
			UsedAmount: float64(i),
			MaxAmount:  1000,
			SampledAt:  base.Add(time.Duration(i) * time.Minute),
		}))
	}

	samples, err := store.ListBudgetSnapshotsForBudget(ctx, "b-many", 200)
	require.NoError(t, err)
	require.Len(t, samples, 200)
	assert.Equal(t, float64(total-200), samples[0].UsedAmount, "oldest 5 snapshots must be dropped")
	assert.Equal(t, float64(total-1), samples[len(samples)-1].UsedAmount, "newest snapshot must be last")
	for i := 1; i < len(samples); i++ {
		assert.False(t, samples[i].SampledAt.Before(samples[i-1].SampledAt), "samples must stay oldest-first")
	}
}

// TestBudgetSnapshotListFiltersCurrentWindow guards K6③: when a budget
// resets, snapshots from the previous window must not be folded into the
// slope/ETA. Here a 1d rolling budget has two samples in its current window
// and one from the previous window.
func TestBudgetSnapshotListFiltersCurrentWindow(t *testing.T) {
	store := newAlertingTestStore(t)
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Second)
	anchor := now.Add(-30 * time.Hour) // current 1d window starts at now-6h
	budget := &tables.TableBudget{
		ID:            "b-window",
		MaxLimit:      100,
		ResetDuration: "1d",
		LastReset:     anchor,
		CurrentUsage:  40,
		CreatedAt:     anchor,
		UpdatedAt:     anchor,
	}
	require.NoError(t, store.DB().Create(budget).Error)

	for _, s := range []struct {
		at   time.Time
		used float64
	}{
		{now.Add(-10 * time.Hour), 10}, // previous window
		{now.Add(-5 * time.Hour), 25},  // current window
		{now.Add(-1 * time.Hour), 40},  // current window
	} {
		require.NoError(t, store.CreateBudgetSnapshot(ctx, &tables.TableBudgetSnapshot{
			BudgetID: "b-window", UsedAmount: s.used, MaxAmount: 100, SampledAt: s.at,
		}))
	}

	samples, err := store.ListBudgetSnapshotsForBudget(ctx, "b-window", 200)
	require.NoError(t, err)
	require.Len(t, samples, 2, "only snapshots in the current window may survive")
	assert.Equal(t, 25.0, samples[0].UsedAmount)
	assert.Equal(t, 40.0, samples[1].UsedAmount)
	windowStart := budget.WindowStart(now)
	for _, sample := range samples {
		assert.False(t, sample.SampledAt.Before(windowStart), "sample %v predates window start %v", sample.SampledAt, windowStart)
	}
}

// TestBudgetSnapshotListRespectsLastResetBoundary covers the manual-reset
// case: even if the rolling lattice window opened earlier, a LastReset that
// moved forward starts a fresh usage period, so samples before it belong to
// the old period and must not pollute the fit.
func TestBudgetSnapshotListRespectsLastResetBoundary(t *testing.T) {
	store := newAlertingTestStore(t)
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Second)
	anchor := now.Add(-30 * time.Hour)
	lastReset := now.Add(-2 * time.Hour) // after the lattice window start (now-6h)
	budget := &tables.TableBudget{
		ID:            "b-reset",
		MaxLimit:      100,
		ResetDuration: "1d",
		LastReset:     lastReset,
		CurrentUsage:  15,
		CreatedAt:     anchor,
		UpdatedAt:     anchor,
	}
	require.NoError(t, store.DB().Create(budget).Error)

	for _, s := range []struct {
		at   time.Time
		used float64
	}{
		{now.Add(-5 * time.Hour), 90}, // same lattice window but before LastReset
		{now.Add(-1 * time.Hour), 15}, // current reset period
	} {
		require.NoError(t, store.CreateBudgetSnapshot(ctx, &tables.TableBudgetSnapshot{
			BudgetID: "b-reset", UsedAmount: s.used, MaxAmount: 100, SampledAt: s.at,
		}))
	}

	samples, err := store.ListBudgetSnapshotsForBudget(ctx, "b-reset", 200)
	require.NoError(t, err)
	require.Len(t, samples, 1)
	assert.Equal(t, 15.0, samples[0].UsedAmount)
}

// TestBudgetSnapshotListFiltersCurrentWindowAcrossTimeZones guards the local
// runtime timezone edge: budgets created on a host whose local zone is not UTC
// carry LastReset/CreatedAt in that zone, while snapshot SampledAt is stamped
// in UTC. SQLite compares the stored timestamp text, so the window boundary
// must be normalised to UTC or every in-window sample is filtered out and the
// projection/spend_rate evaluator sees zero snapshots.
func TestBudgetSnapshotListFiltersCurrentWindowAcrossTimeZones(t *testing.T) {
	store := newAlertingTestStore(t)
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Second)
	localZone := time.FixedZone("CST", 8*3600)
	anchorLocal := now.Add(-30 * time.Hour).In(localZone) // current 1d window starts at now-6h
	budget := &tables.TableBudget{
		ID:            "b-window-tz",
		MaxLimit:      100,
		ResetDuration: "1d",
		LastReset:     anchorLocal,
		CurrentUsage:  40,
		CreatedAt:     anchorLocal,
		UpdatedAt:     anchorLocal,
	}
	require.NoError(t, store.DB().Create(budget).Error)

	for _, s := range []struct {
		at   time.Time
		used float64
	}{
		{now.Add(-10 * time.Hour), 10}, // previous window
		{now.Add(-1 * time.Hour), 40},  // current window
	} {
		require.NoError(t, store.CreateBudgetSnapshot(ctx, &tables.TableBudgetSnapshot{
			BudgetID: "b-window-tz", UsedAmount: s.used, MaxAmount: 100, SampledAt: s.at,
		}))
	}

	samples, err := store.ListBudgetSnapshotsForBudget(ctx, "b-window-tz", 200)
	require.NoError(t, err)
	require.Len(t, samples, 1, "in-window snapshot must survive regardless of host timezone")
	assert.Equal(t, 40.0, samples[0].UsedAmount)
}

// TestAlertEventDeliveryStatusUpdate is a quick smoke test for the
// enqueue → status update path the AlertEvaluator uses to flip an event
// from pending to delivered/failed after the dispatcher decides.
func TestAlertEventDeliveryStatusUpdate(t *testing.T) {
	store := newAlertingTestStore(t)
	ctx := context.Background()
	e := &tables.TableAlertEvent{
		RuleID: "r1", ScopeType: tables.AlertScopeTeam, ScopeID: "t1",
		Event:       string(tables.WebhookEventAlertBudgetThreshold),
		TriggeredAt: time.Now().UTC(),
	}
	require.NoError(t, store.CreateAlertEvent(ctx, e))
	require.NoError(t, store.UpdateAlertEventDeliveryStatus(ctx, e.ID, tables.AlertEventDeliveryStatusDelivered))
	got, err := store.GetAlertEventByID(ctx, e.ID)
	require.NoError(t, err)
	require.NotNil(t, got)
	assert.Equal(t, tables.AlertEventDeliveryStatusDelivered, got.DeliveryStatus)
}

// TestLatestAlertEventForRuleIgnoresSkippedEvents pins the K2 store contract:
// cooldown is advanced only by real firing events. A skipped row must never be
// returned as the "latest firing", otherwise legacy skipped rows would keep
// suppressing future firings.
func TestLatestAlertEventForRuleIgnoresSkippedEvents(t *testing.T) {
	store := newAlertingTestStore(t)
	ctx := context.Background()
	now := time.Now().UTC()

	skipped := &tables.TableAlertEvent{
		RuleID:         "r1",
		ScopeType:      tables.AlertScopeTeam,
		ScopeID:        "t1",
		Event:          string(tables.WebhookEventAlertBudgetThreshold),
		MetricValue:    81,
		Threshold:      80,
		Message:        "suppressed",
		DeliveryStatus: tables.AlertEventDeliveryStatusSkipped,
		TriggeredAt:    now.Add(-30 * time.Second),
	}
	require.NoError(t, store.CreateAlertEvent(ctx, skipped))

	// Only-skipped in window → no real firing found.
	latest, err := store.LatestAlertEventForRule(ctx, "r1", tables.AlertScopeTeam, "t1", now.Add(-time.Minute))
	require.NoError(t, err)
	assert.Nil(t, latest, "skipped events must not advance the cooldown")

	// A real firing is still returned even when a newer skipped row exists.
	real := &tables.TableAlertEvent{
		RuleID:         "r1",
		ScopeType:      tables.AlertScopeTeam,
		ScopeID:        "t1",
		Event:          string(tables.WebhookEventAlertBudgetThreshold),
		MetricValue:    85,
		Threshold:      80,
		Message:        "real",
		DeliveryStatus: tables.AlertEventDeliveryStatusDelivered,
		TriggeredAt:    now.Add(-2 * time.Minute),
	}
	require.NoError(t, store.CreateAlertEvent(ctx, real))

	latest, err = store.LatestAlertEventForRule(ctx, "r1", tables.AlertScopeTeam, "t1", now.Add(-5*time.Minute))
	require.NoError(t, err)
	require.NotNil(t, latest)
	assert.Equal(t, real.ID, latest.ID, "latest real firing must be returned, not the skipped row")
}

// _ ensures unused imports don't sneak in via future refactors.
var _ = gorm.ErrRecordNotFound

// TestAlertEventStateFilterAndCombinedFilters pins the additive state filter
// and its combination with event/status/time-window filters.
func TestAlertEventStateFilterAndCombinedFilters(t *testing.T) {
	store := newAlertingTestStore(t)
	ctx := context.Background()
	t0 := time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)

	create := func(triggered time.Time, delivery string, resolved *time.Time, event string) *tables.TableAlertEvent {
		ev := &tables.TableAlertEvent{
			RuleID:         "r1",
			ScopeType:      tables.AlertScopeTeam,
			ScopeID:        "t1",
			Event:          event,
			MetricValue:    85,
			Threshold:      80,
			Message:        "m",
			DeliveryStatus: delivery,
			TriggeredAt:    triggered,
			ResolvedAt:     resolved,
		}
		require.NoError(t, store.CreateAlertEvent(ctx, ev))
		return ev
	}
	resolvedAt := t0.Add(30 * time.Minute)
	firing := create(t0.Add(time.Minute), tables.AlertEventDeliveryStatusDelivered, nil, string(tables.WebhookEventAlertBudgetThreshold))
	create(t0.Add(10*time.Minute), tables.AlertEventDeliveryStatusFailed, &resolvedAt, string(tables.WebhookEventAlertBudgetThreshold))
	create(t0.Add(20*time.Minute), tables.AlertEventDeliveryStatusDelivered, nil, string(tables.WebhookEventAlertSpendRate))

	got, total, err := store.ListAlertEvents(ctx, AlertEventsQueryParams{State: "firing"})
	require.NoError(t, err)
	assert.Equal(t, int64(2), total)
	assert.Len(t, got, 2)
	for _, ev := range got {
		assert.Nil(t, ev.ResolvedAt)
	}

	got, total, err = store.ListAlertEvents(ctx, AlertEventsQueryParams{State: "resolved"})
	require.NoError(t, err)
	assert.Equal(t, int64(1), total)
	require.Len(t, got, 1)
	assert.Equal(t, tables.AlertEventDeliveryStatusFailed, got[0].DeliveryStatus)

	// Combined: firing + budget_threshold + delivered + time window.
	got, total, err = store.ListAlertEvents(ctx, AlertEventsQueryParams{
		State:     "firing",
		Event:     string(tables.WebhookEventAlertBudgetThreshold),
		Status:    tables.AlertEventDeliveryStatusDelivered,
		StartTime: ptrTime(t0),
		EndTime:   ptrTime(t0.Add(5 * time.Minute)),
	})
	require.NoError(t, err)
	assert.Equal(t, int64(1), total)
	require.Len(t, got, 1)
	assert.Equal(t, firing.ID, got[0].ID)
}

func ptrTime(t time.Time) *time.Time { return &t }

// TestAlertScopeNameResolutionAllScopes covers V2/R7: events and rules expose
// readable names for every scope type (team / virtual key / customer / user /
// model), falling back gracefully when the lookup row is missing.
func TestAlertScopeNameResolutionAllScopes(t *testing.T) {
	store := newAlertingTestStore(t)
	ctx := context.Background()
	stmts := []string{
		"CREATE TABLE governance_teams (id varchar(255) PRIMARY KEY, name varchar(255))",
		"CREATE TABLE governance_virtual_keys (id varchar(255) PRIMARY KEY, name varchar(255))",
		"CREATE TABLE governance_customers (id varchar(255) PRIMARY KEY, name varchar(255))",
		"CREATE TABLE users (id varchar(255) PRIMARY KEY, display_name varchar(255), email varchar(255))",
		"CREATE TABLE governance_model_configs (id varchar(255) PRIMARY KEY, model_name varchar(255))",
		"INSERT INTO governance_teams (id, name) VALUES ('t1', 'Team One')",
		"INSERT INTO governance_virtual_keys (id, name) VALUES ('vk1', 'Key One')",
		"INSERT INTO governance_customers (id, name) VALUES ('c1', 'Customer One')",
		"INSERT INTO users (id, display_name, email) VALUES ('u1', 'User One', 'u1@example.com')",
		"INSERT INTO governance_model_configs (id, model_name) VALUES ('mc1', 'gpt-test')",
	}
	for _, stmt := range stmts {
		require.NoError(t, store.DB().Exec(stmt).Error)
	}

	scopes := []struct {
		scopeType string
		scopeID   string
		wantName  string
	}{
		{tables.AlertScopeTeam, "t1", "Team One"},
		{tables.AlertScopeVirtualKey, "vk1", "Key One"},
		{tables.AlertScopeCustomer, "c1", "Customer One"},
		{tables.AlertScopeUser, "u1", "User One"},
		{tables.AlertScopeModel, "mc1", "gpt-test"},
	}
	for _, s := range scopes {
		rule := &tables.TableAlertRule{
			Name:            "rule " + s.scopeType,
			ScopeType:       s.scopeType,
			ScopeID:         s.scopeID,
			Metric:          tables.AlertMetricBudgetUsagePercent,
			Comparison:      tables.AlertComparisonGTE,
			Threshold:       80,
			CooldownMinutes: 60,
			Status:          tables.AlertStatusEnabled,
		}
		require.NoError(t, store.CreateAlertRule(ctx, rule))
		require.NoError(t, store.CreateAlertEvent(ctx, &tables.TableAlertEvent{
			RuleID:      rule.ID,
			ScopeType:   s.scopeType,
			ScopeID:     s.scopeID,
			Event:       string(tables.WebhookEventAlertBudgetThreshold),
			MetricValue: 85,
			Threshold:   80,
			TriggeredAt: time.Now().UTC(),
		}))
	}

	events, _, err := store.ListAlertEvents(ctx, AlertEventsQueryParams{Limit: 50})
	require.NoError(t, err)
	eventNames := map[string]string{}
	for _, ev := range events {
		eventNames[ev.ScopeType] = ev.ScopeName
	}
	rules, _, err := store.ListAlertRules(ctx, AlertRulesQueryParams{Limit: 50})
	require.NoError(t, err)
	ruleNames := map[string]string{}
	for _, rule := range rules {
		ruleNames[rule.ScopeType] = rule.ScopeName
	}
	for _, s := range scopes {
		assert.Equal(t, s.wantName, eventNames[s.scopeType], "event scope_name for %s", s.scopeType)
		assert.Equal(t, s.wantName, ruleNames[s.scopeType], "rule scope_name for %s", s.scopeType)
	}
}

// TestAlertEventReadableFieldsAndOrphan covers rule_name/channels/scope_name
// enrichment and ensures events survive rule deletion as readable orphans.
func TestAlertEventReadableFieldsAndOrphan(t *testing.T) {
	store := newAlertingTestStore(t)
	ctx := context.Background()

	require.NoError(t, store.DB().Exec("CREATE TABLE governance_teams (id varchar(255) PRIMARY KEY, name varchar(255))").Error)
	require.NoError(t, store.DB().Exec("INSERT INTO governance_teams (id, name) VALUES ('t1', 'Team Alpha')").Error)
	require.NoError(t, store.CreateWebhookEndpoint(ctx, &tables.TableWebhookEndpoint{
		ID:     "wh_1",
		Name:   "Ops Hook",
		URL:    "https://93.184.216.34/hook",
		Events: []tables.WebhookEvent{tables.WebhookEventAlertBudgetThreshold},
	}))

	rule := &tables.TableAlertRule{
		Name:            "Team budget 80%",
		ScopeType:       tables.AlertScopeTeam,
		ScopeID:         "t1",
		Metric:          tables.AlertMetricBudgetUsagePercent,
		Comparison:      tables.AlertComparisonGTE,
		Threshold:       80,
		CooldownMinutes: 60,
		Status:          tables.AlertStatusEnabled,
		Channels: []tables.AlertChannel{
			{Type: tables.AlertChannelTypeWebhook, WebhookID: "wh_1"},
			{Type: tables.AlertChannelTypeWebhook, WebhookID: "wh_2"},
		},
	}
	require.NoError(t, store.CreateAlertRule(ctx, rule))
	ev := &tables.TableAlertEvent{
		RuleID:      rule.ID,
		ScopeType:   tables.AlertScopeTeam,
		ScopeID:     "t1",
		Event:       string(tables.WebhookEventAlertBudgetThreshold),
		MetricValue: 85,
		Threshold:   80,
		TriggeredAt: time.Now().UTC(),
	}
	require.NoError(t, store.CreateAlertEvent(ctx, ev))

	got, total, err := store.ListAlertEvents(ctx, AlertEventsQueryParams{RuleID: rule.ID})
	require.NoError(t, err)
	assert.Equal(t, int64(1), total)
	require.Len(t, got, 1)
	assert.Equal(t, rule.Name, got[0].RuleName)
	assert.False(t, got[0].RuleDeleted)
	assert.Equal(t, "Team Alpha", got[0].ScopeName)
	require.Len(t, got[0].Channels, 2)
	assert.Equal(t, "wh_1", got[0].Channels[0].WebhookID)
	assert.Equal(t, "Ops Hook", got[0].Channels[0].Name)

	require.NoError(t, store.DeleteAlertRule(ctx, rule.ID))
	got, total, err = store.ListAlertEvents(ctx, AlertEventsQueryParams{RuleID: rule.ID})
	require.NoError(t, err)
	assert.Equal(t, int64(1), total, "events must remain queryable after rule deletion")
	require.Len(t, got, 1)
	assert.True(t, got[0].RuleDeleted)
	assert.Empty(t, got[0].RuleName)
	assert.Empty(t, got[0].Channels)

	detail, err := store.GetAlertEventByID(ctx, ev.ID)
	require.NoError(t, err)
	require.NotNil(t, detail)
	assert.True(t, detail.RuleDeleted)
	assert.Empty(t, detail.RuleName)
}

// TestMarkAlertEventsResolved updates only unresolved rows for the matching
// rule+scope and is idempotent on subsequent calls.
func TestMarkAlertEventsResolved(t *testing.T) {
	store := newAlertingTestStore(t)
	ctx := context.Background()
	base := time.Now().UTC().Add(-time.Hour)
	create := func(scopeID string, resolved *time.Time) *tables.TableAlertEvent {
		ev := &tables.TableAlertEvent{
			RuleID:      "r1",
			ScopeType:   tables.AlertScopeTeam,
			ScopeID:     scopeID,
			Event:       string(tables.WebhookEventAlertBudgetThreshold),
			TriggeredAt: base,
			ResolvedAt:  resolved,
		}
		require.NoError(t, store.CreateAlertEvent(ctx, ev))
		return ev
	}
	e1 := create("t1", nil)
	already := base.Add(-time.Minute)
	e2 := create("t1", &already)
	eOther := create("t2", nil)

	resolvedAt := time.Now().UTC()
	n, err := store.MarkAlertEventsResolved(ctx, "r1", tables.AlertScopeTeam, "t1", resolvedAt)
	require.NoError(t, err)
	assert.Equal(t, int64(1), n)

	got1, err := store.GetAlertEventByID(ctx, e1.ID)
	require.NoError(t, err)
	require.NotNil(t, got1.ResolvedAt)
	assert.WithinDuration(t, resolvedAt, *got1.ResolvedAt, time.Second)

	got2, err := store.GetAlertEventByID(ctx, e2.ID)
	require.NoError(t, err)
	assert.Equal(t, already, *got2.ResolvedAt, "existing resolved_at must not be overwritten")

	gotOther, err := store.GetAlertEventByID(ctx, eOther.ID)
	require.NoError(t, err)
	assert.Nil(t, gotOther.ResolvedAt, "other scopes must stay unresolved")

	// Second call updates nothing and keeps the timestamp.
	later := resolvedAt.Add(time.Hour)
	n, err = store.MarkAlertEventsResolved(ctx, "r1", tables.AlertScopeTeam, "t1", later)
	require.NoError(t, err)
	assert.Equal(t, int64(0), n)
	got1Again, err := store.GetAlertEventByID(ctx, e1.ID)
	require.NoError(t, err)
	assert.Equal(t, *got1.ResolvedAt, *got1Again.ResolvedAt)
}

// TestAlertEventDeliveryResultSummaries pins the webhook_deliveries join via
// the injected lookup callback: attempts are grouped per delivery run and
// summarised as delivered/retrying/failed/exhausted.
func TestAlertEventDeliveryResultSummaries(t *testing.T) {
	store := newAlertingTestStore(t)
	ctx := context.Background()
	t0 := time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)

	mkEvent := func() *tables.TableAlertEvent {
		ev := &tables.TableAlertEvent{
			RuleID:      "r1",
			ScopeType:   tables.AlertScopeTeam,
			ScopeID:     "t1",
			Event:       string(tables.WebhookEventAlertBudgetThreshold),
			TriggeredAt: t0,
		}
		require.NoError(t, store.CreateAlertEvent(ctx, ev))
		return ev
	}
	deliveredEvent := mkEvent()
	exhaustedEvent := mkEvent()

	requested := map[string]bool{}
	store.SetAlertDeliveryLookup(func(_ context.Context, ids []string) (map[string][]AlertDeliveryRecord, error) {
		for _, id := range ids {
			requested[id] = true
		}
		return map[string][]AlertDeliveryRecord{
			deliveredEvent.ID: {
				{ID: "d1", WebhookID: "run-1", EndpointID: "ep1", AsyncJobID: deliveredEvent.ID, Event: string(tables.WebhookEventAlertBudgetThreshold), AttemptNo: 1, Outcome: "retryable_failure", StatusCode: 503, Error: "receiver responded 503", CreatedAt: t0.Add(time.Second)},
				{ID: "d2", WebhookID: "run-1", EndpointID: "ep1", AsyncJobID: deliveredEvent.ID, Event: string(tables.WebhookEventAlertBudgetThreshold), AttemptNo: 2, Outcome: "delivered", StatusCode: 200, CreatedAt: t0.Add(2 * time.Second)},
			},
			exhaustedEvent.ID: {
				{ID: "d3", WebhookID: "run-2", EndpointID: "ep2", AsyncJobID: exhaustedEvent.ID, Event: string(tables.WebhookEventAlertBudgetThreshold), AttemptNo: 5, Outcome: "exhausted", StatusCode: 500, Error: "receiver responded 500", CreatedAt: t0.Add(3 * time.Second)},
			},
		}, nil
	})

	got, err := store.GetAlertEventByID(ctx, deliveredEvent.ID)
	require.NoError(t, err)
	require.NotNil(t, got)
	assert.Equal(t, "delivered", got.DeliverySummary)
	require.Len(t, got.DeliveryResults, 1)
	assert.Equal(t, "run-1", got.DeliveryResults[0].WebhookID)
	assert.Equal(t, 2, got.DeliveryResults[0].Attempts)
	assert.Equal(t, "delivered", got.DeliveryResults[0].Status)
	assert.Equal(t, 200, got.DeliveryResults[0].StatusCode)

	gotExhausted, err := store.GetAlertEventByID(ctx, exhaustedEvent.ID)
	require.NoError(t, err)
	require.NotNil(t, gotExhausted)
	assert.Equal(t, "exhausted", gotExhausted.DeliverySummary)
	require.Len(t, gotExhausted.DeliveryResults, 1)
	assert.Equal(t, "exhausted", gotExhausted.DeliveryResults[0].Status)
	assert.Equal(t, "receiver responded 500", gotExhausted.DeliveryResults[0].Error)
	assert.Equal(t, map[string]bool{deliveredEvent.ID: true, exhaustedEvent.ID: true}, requested)
}

// TestAlertEventUUIDIDRoundtrip guards the varchar(36) contract the rule
// test-send endpoint relies on: a plain UUID event id fits and round-trips
// through sqlite (and therefore Postgres' varchar(36) column).
func TestAlertEventUUIDIDRoundtrip(t *testing.T) {
	store := newAlertingTestStore(t)
	ctx := context.Background()
	id := uuid.NewString()
	assert.Len(t, id, 36)
	ev := &tables.TableAlertEvent{
		ID:          id,
		RuleID:      "r1",
		ScopeType:   tables.AlertScopeGlobal,
		Event:       string(tables.WebhookEventAlertBudgetThreshold),
		TriggeredAt: time.Now().UTC(),
	}
	require.NoError(t, store.CreateAlertEvent(ctx, ev))
	got, err := store.GetAlertEventByID(ctx, id)
	require.NoError(t, err)
	require.NotNil(t, got)
	assert.Equal(t, id, got.ID)
}

// TestAlertRuleReadableSummaryAndCooldown covers the additive rule-list /
// rule-detail fields: readable scope name, latest event (delivery status +
// real delivery summary), metric carried onto events, and cooldown computed
// from the newest non-skipped firing event.
func TestAlertRuleReadableSummaryAndCooldown(t *testing.T) {
	store := newAlertingTestStore(t)
	ctx := context.Background()
	require.NoError(t, store.DB().Exec("CREATE TABLE governance_teams (id varchar(255) PRIMARY KEY, name varchar(255))").Error)
	require.NoError(t, store.DB().Exec("INSERT INTO governance_teams (id, name) VALUES ('t-summary', 'Summary Team')").Error)

	rule := &tables.TableAlertRule{
		Name:            "Team 80%",
		ScopeType:       tables.AlertScopeTeam,
		ScopeID:         "t-summary",
		Metric:          tables.AlertMetricBudgetUsagePercent,
		Comparison:      tables.AlertComparisonGTE,
		Threshold:       80,
		CooldownMinutes: 60,
		Status:          tables.AlertStatusEnabled,
		Channels:        []tables.AlertChannel{{Type: tables.AlertChannelTypeWebhook, WebhookID: "wh_1"}},
	}
	require.NoError(t, store.CreateAlertRule(ctx, rule))

	now := time.Now().UTC()
	delivered := &tables.TableAlertEvent{
		RuleID:         rule.ID,
		ScopeType:      tables.AlertScopeTeam,
		ScopeID:        "t-summary",
		Event:          string(tables.WebhookEventAlertBudgetThreshold),
		MetricValue:    85,
		Threshold:      80,
		DeliveryStatus: tables.AlertEventDeliveryStatusDelivered,
		TriggeredAt:    now.Add(-10 * time.Minute),
	}
	require.NoError(t, store.CreateAlertEvent(ctx, delivered))
	skipped := &tables.TableAlertEvent{
		RuleID:         rule.ID,
		ScopeType:      tables.AlertScopeTeam,
		ScopeID:        "t-summary",
		Event:          string(tables.WebhookEventAlertBudgetThreshold),
		MetricValue:    90,
		Threshold:      80,
		DeliveryStatus: tables.AlertEventDeliveryStatusSkipped,
		TriggeredAt:    now.Add(-1 * time.Minute),
	}
	require.NoError(t, store.CreateAlertEvent(ctx, skipped))

	store.SetAlertDeliveryLookup(func(_ context.Context, ids []string) (map[string][]AlertDeliveryRecord, error) {
		out := map[string][]AlertDeliveryRecord{}
		for _, id := range ids {
			if id == delivered.ID {
				out[id] = []AlertDeliveryRecord{{
					ID: "d1", WebhookID: "run-1", EndpointID: "wh_1", AsyncJobID: id,
					AttemptNo: 1, Outcome: "delivered", StatusCode: 204, CreatedAt: now,
				}}
			}
		}
		return out, nil
	})

	got, err := store.GetAlertRuleByID(ctx, rule.ID)
	require.NoError(t, err)
	require.NotNil(t, got)
	assert.Equal(t, "Summary Team", got.ScopeName)
	require.NotNil(t, got.LastTriggeredAt)
	assert.Equal(t, skipped.ID, got.LastEventID, "latest event should be the most recent trigger")
	assert.Equal(t, tables.AlertEventDeliveryStatusSkipped, got.LastEventDeliveryStatus)
	require.NotNil(t, got.CooldownUntil, "cooldown is driven by the newest non-skipped firing event")
	assert.True(t, got.CooldownUntil.After(now))

	// Delivery summary falls back to the newest real-delivery-enriched event
	// when the latest row is skipped.
	ev, err := store.GetAlertEventByID(ctx, delivered.ID)
	require.NoError(t, err)
	require.NotNil(t, ev)
	assert.Equal(t, tables.AlertMetricBudgetUsagePercent, ev.Metric)
	assert.Equal(t, "delivered", ev.DeliverySummary)

	rules, total, err := store.ListAlertRules(ctx, AlertRulesQueryParams{ScopeType: tables.AlertScopeTeam, ScopeID: "t-summary"})
	require.NoError(t, err)
	assert.Equal(t, int64(1), total)
	require.Len(t, rules, 1)
	assert.Equal(t, "Summary Team", rules[0].ScopeName)
	assert.NotNil(t, rules[0].CooldownUntil)
}
