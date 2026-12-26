package governance

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/pin-gou/celer-route/core/schemas"
	"github.com/pin-gou/celer-route/framework/configstore/tables"
	"github.com/pin-gou/celer-route/framework/extnotify"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakeAlertStore is the minimal AlertEvaluatorStore used by the unit
// tests. It records the calls and lets the test pin what the evaluator
// "sees" without standing up a real database.
type fakeAlertStore struct {
	mu sync.Mutex

	rules []tables.TableAlertRule
	// events keyed by id, with the latest triggered_at per (rule, scope).
	events       map[string]*tables.TableAlertEvent
	modelConfigs map[string]*tables.TableModelConfig

	createCalls  int
	updateCalls  int
	resolveCalls int
	resolveRows  int64
	// listCallsScope records (scopeType, scopeID) for each ListAlertRulesForScope
	// call, so cache tests can assert "the DB was hit exactly once for this
	// scope across N hot-path evaluations".
	listCallsScope []string
	// P4b1: audit/notification/team directory side effects.
	audits        []tables.TableAuditLog
	notifications []tables.TableNotification
	teamMembers   map[string][]tables.TableTeamMember
}

func newFakeAlertStore() *fakeAlertStore {
	return &fakeAlertStore{
		events: map[string]*tables.TableAlertEvent{},
	}
}

func (f *fakeAlertStore) ListAlertRulesForScope(_ context.Context, scopeType, scopeID string) ([]tables.TableAlertRule, error) {
	f.mu.Lock()
	f.listCallsScope = append(f.listCallsScope, scopeType+"\x00"+scopeID)
	defer f.mu.Unlock()
	var out []tables.TableAlertRule
	for _, r := range f.rules {
		if r.Status != tables.AlertStatusEnabled {
			continue
		}
		if r.ScopeType == tables.AlertScopeGlobal {
			out = append(out, r)
			continue
		}
		if r.ScopeType == scopeType && r.ScopeID == scopeID {
			out = append(out, r)
		}
	}
	return out, nil
}

func (f *fakeAlertStore) GetModelConfigByID(_ context.Context, id string) (*tables.TableModelConfig, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if mc, ok := f.modelConfigs[id]; ok {
		cp := *mc
		return &cp, nil
	}
	return nil, errors.New("model config not found")
}

func (f *fakeAlertStore) ListEnabledAlertRulesByMetric(_ context.Context, metric string) ([]tables.TableAlertRule, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []tables.TableAlertRule
	for _, r := range f.rules {
		if r.Status != tables.AlertStatusEnabled || r.Metric != metric {
			continue
		}
		out = append(out, r)
	}
	return out, nil
}

func (f *fakeAlertStore) LatestAlertEventForRule(_ context.Context, ruleID, scopeType, scopeID string, since time.Time) (*tables.TableAlertEvent, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var latest *tables.TableAlertEvent
	for _, e := range f.events {
		if e.RuleID != ruleID || e.ScopeType != scopeType || e.ScopeID != scopeID {
			continue
		}
		if e.TriggeredAt.Before(since) {
			continue
		}
		if latest == nil || e.TriggeredAt.After(latest.TriggeredAt) {
			latest = e
		}
	}
	return latest, nil
}

func (f *fakeAlertStore) CreateAlertEvent(_ context.Context, e *tables.TableAlertEvent) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.createCalls++
	if e.ID == "" {
		e.ID = "evt-" + time.Now().UTC().Format("150405.000000")
	}
	cp := *e
	f.events[e.ID] = &cp
	return nil
}

func (f *fakeAlertStore) UpdateAlertEventDeliveryStatus(_ context.Context, id, status string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.updateCalls++
	if e, ok := f.events[id]; ok {
		e.DeliveryStatus = status
	}
	return nil
}

func (f *fakeAlertStore) CreateNotification(_ context.Context, n *tables.TableNotification) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if n.ID == "" {
		n.ID = "notif-" + time.Now().UTC().Format("150405.000000")
	}
	f.notifications = append(f.notifications, *n)
	return nil
}

func (f *fakeAlertStore) ListTeamMembers(_ context.Context, teamID string) ([]tables.TableTeamMember, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]tables.TableTeamMember(nil), f.teamMembers[teamID]...), nil
}

func (f *fakeAlertStore) CreateAuditLog(_ context.Context, entry *tables.TableAuditLog) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.audits = append(f.audits, *entry)
	return nil
}

func (f *fakeAlertStore) ActiveAlertEventSilence(_ context.Context, ruleID, scopeType, scopeID string, now time.Time) (*time.Time, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var latest *time.Time
	for _, e := range f.events {
		if e.RuleID != ruleID || e.ScopeType != scopeType || e.ScopeID != scopeID || e.SilencedUntil == nil {
			continue
		}
		if !e.SilencedUntil.After(now) {
			continue
		}
		if latest == nil || e.SilencedUntil.After(*latest) {
			t := *e.SilencedUntil
			latest = &t
		}
	}
	return latest, nil
}

func (f *fakeAlertStore) MarkAlertEventsResolved(_ context.Context, ruleID, scopeType, scopeID string, resolvedAt time.Time) (int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.resolveCalls++
	var n int64
	for _, e := range f.events {
		if e.RuleID != ruleID || e.ScopeType != scopeType || e.ScopeID != scopeID {
			continue
		}
		if e.ResolvedAt != nil {
			continue
		}
		t := resolvedAt
		e.ResolvedAt = &t
		n++
	}
	f.resolveRows += n
	return n, nil
}

// noopLogger keeps the test output clean. The real Logger interface has
// more methods; we embed the no-op default and only override what the
// evaluator actually calls (Debug / Warn / Info).
type noopLogger struct{ schemas.Logger }

func (noopLogger) Debug(_ string, _ ...any) {}
func (noopLogger) Info(_ string, _ ...any)  {}
func (noopLogger) Warn(_ string, _ ...any)  {}
func (noopLogger) Error(_ string, _ ...any) {}

// TestAlertEvaluatorFiresOnSoftThreshold covers the happy path: a rule
// configured to fire at 80% sees a budget at 81% and emits exactly one
// event, marks it pending (no dispatcher), and increments the call
// counters on the fake store.
func TestAlertEvaluatorFiresOnSoftThreshold(t *testing.T) {
	store := newFakeAlertStore()
	store.rules = []tables.TableAlertRule{
		{
			ID:              "rule-1",
			Name:            "team 80%",
			ScopeType:       tables.AlertScopeTeam,
			ScopeID:         "t1",
			Metric:          tables.AlertMetricBudgetUsagePercent,
			Comparison:      tables.AlertComparisonGTE,
			Threshold:       80,
			CooldownMinutes: 60,
			Status:          tables.AlertStatusEnabled,
			Channels: []tables.AlertChannel{
				{Type: tables.AlertChannelTypeWebhook, WebhookID: "wh_1"},
			},
		},
	}
	eval := NewAlertEvaluator(store, noopLogger{}, nil)
	teamID := "t1"
	result := &EvaluationResult{
		Decision: DecisionAllow,
		BudgetInfo: []*tables.TableBudget{
			{
				ID:           "budget-1",
				TeamID:       &teamID,
				MaxLimit:     100,
				CurrentUsage: 81,
			},
		},
	}
	eval.EvaluateSoftThresholds(context.Background(), result)
	assert.Equal(t, 1, store.createCalls, "exactly one event should be created")
	require.Len(t, store.events, 1)
	for _, ev := range store.events {
		assert.InDelta(t, 81.0, ev.MetricValue, 0.0001, "percent metric must record the percentage value")
		assert.Contains(t, ev.Message, "%", "percent message must carry the percent unit")
	}
}

// TestAlertEvaluatorCooldownHitWritesNoEvent pins the K2 fix: a cooldown
// suppression must not write any event row (the old implementation wrote a
// "skipped" row on every request, flooding the table and refreshing
// triggered_at so the cooldown never expired under sustained traffic).
func TestAlertEvaluatorCooldownHitWritesNoEvent(t *testing.T) {
	store := newFakeAlertStore()
	store.rules = []tables.TableAlertRule{
		{
			ID:              "rule-1",
			Name:            "team 80%",
			ScopeType:       tables.AlertScopeTeam,
			ScopeID:         "t1",
			Metric:          tables.AlertMetricBudgetUsagePercent,
			Comparison:      tables.AlertComparisonGTE,
			Threshold:       80,
			CooldownMinutes: 60,
			Status:          tables.AlertStatusEnabled,
		},
	}
	teamID := "t1"
	// Pre-seed an event from 30 seconds ago so the cooldown is in effect.
	now := time.Now().UTC()
	store.events["recent"] = &tables.TableAlertEvent{
		ID:          "recent",
		RuleID:      "rule-1",
		ScopeType:   tables.AlertScopeTeam,
		ScopeID:     "t1",
		TriggeredAt: now.Add(-30 * time.Second),
	}
	eval := NewAlertEvaluator(store, noopLogger{}, nil)
	eval.now = func() time.Time { return now }
	result := &EvaluationResult{
		Decision: DecisionAllow,
		BudgetInfo: []*tables.TableBudget{
			{ID: "budget-1", TeamID: &teamID, MaxLimit: 100, CurrentUsage: 81},
		},
	}
	eval.EvaluateSoftThresholds(context.Background(), result)
	assert.Equal(t, 0, store.createCalls, "cooldown suppression must not write any alert event")
	assert.Len(t, store.events, 1, "only the pre-seeded event should exist")
}

// TestAlertEvaluatorCooldownExpiresUnderContinuousTraffic pins the second half
// of K2: while requests keep hitting the same rule, the cooldown must expire
// based on the last REAL firing, not on suppressed attempts. Pre-fix, each
// suppressed request wrote a skipped event whose triggered_at refreshed the
// cooldown window forever.
func TestAlertEvaluatorCooldownExpiresUnderContinuousTraffic(t *testing.T) {
	store := newFakeAlertStore()
	store.rules = []tables.TableAlertRule{
		{
			ID:              "rule-1",
			Name:            "team 80%",
			ScopeType:       tables.AlertScopeTeam,
			ScopeID:         "t1",
			Metric:          tables.AlertMetricBudgetUsagePercent,
			Comparison:      tables.AlertComparisonGTE,
			Threshold:       80,
			CooldownMinutes: 60,
			Status:          tables.AlertStatusEnabled,
		},
	}
	teamID := "t1"
	now := time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)
	eval := NewAlertEvaluator(store, noopLogger{}, nil)
	eval.now = func() time.Time { return now }
	result := &EvaluationResult{
		Decision: DecisionAllow,
		BudgetInfo: []*tables.TableBudget{
			{ID: "budget-1", TeamID: &teamID, MaxLimit: 100, CurrentUsage: 85},
		},
	}

	// t0: fires.
	eval.EvaluateSoftThresholds(context.Background(), result)
	assert.Equal(t, 1, store.createCalls)

	// t0 + 30m: suppressed inside the 60m cooldown window, zero writes.
	now = now.Add(30 * time.Minute)
	eval.EvaluateSoftThresholds(context.Background(), result)
	assert.Equal(t, 1, store.createCalls, "suppressed firing inside cooldown must not write")

	// t0 + 70m: the real firing at t0 is now older than the 60m cooldown, so
	// sustained traffic must trigger again.
	now = now.Add(40 * time.Minute)
	eval.EvaluateSoftThresholds(context.Background(), result)
	assert.Equal(t, 2, store.createCalls, "cooldown must expire based on the last real firing")
}

// TestAlertEvaluatorAmountMetricUsesCurrentUsage pins S3: budget_usage_amount
// compares rule.Threshold against the monetary CurrentUsage value, not against
// the 0-100 percentage of max. A rule at $500 must fire at $600 usage and stay
// quiet at $400, even when the percentage would tell a different story.
func TestAlertEvaluatorAmountMetricUsesCurrentUsage(t *testing.T) {
	store := newFakeAlertStore()
	store.rules = []tables.TableAlertRule{
		{
			ID:              "rule-amount",
			Name:            "amount 500",
			ScopeType:       tables.AlertScopeTeam,
			ScopeID:         "t1",
			Metric:          tables.AlertMetricBudgetUsageAmount,
			Comparison:      tables.AlertComparisonGTE,
			Threshold:       500,
			CooldownMinutes: 60,
			Status:          tables.AlertStatusEnabled,
		},
	}
	teamID := "t1"
	eval := NewAlertEvaluator(store, noopLogger{}, nil)

	// $400 usage (20% of $2000) is below the $500 threshold → no event.
	below := &EvaluationResult{
		Decision: DecisionAllow,
		BudgetInfo: []*tables.TableBudget{
			{ID: "budget-1", TeamID: &teamID, MaxLimit: 2000, CurrentUsage: 400},
		},
	}
	eval.EvaluateSoftThresholds(context.Background(), below)
	assert.Equal(t, 0, store.createCalls, "amount metric must not fire below the monetary threshold")

	// $600 usage (30% of $2000) is above the $500 threshold → fires with the
	// monetary value, not 30.
	above := &EvaluationResult{
		Decision: DecisionAllow,
		BudgetInfo: []*tables.TableBudget{
			{ID: "budget-1", TeamID: &teamID, MaxLimit: 2000, CurrentUsage: 600},
		},
	}
	eval.EvaluateSoftThresholds(context.Background(), above)
	assert.Equal(t, 1, store.createCalls, "amount metric must fire above the monetary threshold")
	require.Len(t, store.events, 1)
	for _, ev := range store.events {
		assert.InDelta(t, 600.0, ev.MetricValue, 0.0001, "event metric_value must be the monetary amount")
		assert.Equal(t, string(tables.WebhookEventAlertBudgetThreshold), ev.Event)
		assert.Contains(t, ev.Message, "$", "amount message must carry the currency unit")
	}
}

// TestAlertEvaluatorDisabledRuleSkipped ensures a disabled rule never
// produces an event even if its threshold matches.
func TestAlertEvaluatorDisabledRuleSkipped(t *testing.T) {
	store := newFakeAlertStore()
	store.rules = []tables.TableAlertRule{
		{
			ID:              "rule-1",
			ScopeType:       tables.AlertScopeTeam,
			ScopeID:         "t1",
			Metric:          tables.AlertMetricBudgetUsagePercent,
			Comparison:      tables.AlertComparisonGTE,
			Threshold:       80,
			CooldownMinutes: 60,
			Status:          tables.AlertStatusDisabled,
		},
	}
	teamID := "t1"
	eval := NewAlertEvaluator(store, noopLogger{}, nil)
	result := &EvaluationResult{
		Decision: DecisionAllow,
		BudgetInfo: []*tables.TableBudget{
			{ID: "budget-1", TeamID: &teamID, MaxLimit: 100, CurrentUsage: 99},
		},
	}
	eval.EvaluateSoftThresholds(context.Background(), result)
	assert.Equal(t, 0, store.createCalls)
}

// TestAlertEvaluatorIgnoresErrorRateAndCacheMissRules locks in the
// inline-path whitelist: only budget_usage_* metrics are evaluated inline;
// spend_rate / error_rate are evaluated by the background alert_metric job
// and cache_miss_rate stays disabled, so none should match inline.
func TestAlertEvaluatorIgnoresErrorRateAndCacheMissRules(t *testing.T) {
	store := newFakeAlertStore()
	store.rules = []tables.TableAlertRule{
		{
			ID:        "rule-err",
			ScopeType: tables.AlertScopeTeam, ScopeID: "t1",
			Metric:     tables.AlertMetricErrorRate,
			Comparison: tables.AlertComparisonGTE, Threshold: 5,
			CooldownMinutes: 60, Status: tables.AlertStatusEnabled,
		},
		{
			ID:        "rule-spend",
			ScopeType: tables.AlertScopeTeam, ScopeID: "t1",
			Metric:     tables.AlertMetricSpendRate,
			Comparison: tables.AlertComparisonGTE, Threshold: 5,
			CooldownMinutes: 60, Status: tables.AlertStatusEnabled,
		},
		{
			ID:        "rule-cache",
			ScopeType: tables.AlertScopeTeam, ScopeID: "t1",
			Metric:     tables.AlertMetricCacheMissRate,
			Comparison: tables.AlertComparisonGTE, Threshold: 5,
			CooldownMinutes: 60, Status: tables.AlertStatusEnabled,
		},
	}
	teamID := "t1"
	eval := NewAlertEvaluator(store, noopLogger{}, nil)
	result := &EvaluationResult{
		Decision: DecisionAllow,
		BudgetInfo: []*tables.TableBudget{
			{ID: "budget-1", TeamID: &teamID, MaxLimit: 100, CurrentUsage: 99},
		},
	}
	eval.EvaluateSoftThresholds(context.Background(), result)
	assert.Equal(t, 0, store.createCalls, "non-budget metrics should not fire inline")
}

// TestAlertEvaluatorEmptyBudgetInfoShortcircuits: the evaluator should
// not query rules when there are no budgets to evaluate. Returning
// early keeps the hot path latency flat when the budget check passed
// without consulting any budget rows.
func TestAlertEvaluatorEmptyBudgetInfoShortcircuits(t *testing.T) {
	store := newFakeAlertStore()
	eval := NewAlertEvaluator(store, noopLogger{}, nil)
	eval.EvaluateSoftThresholds(context.Background(), &EvaluationResult{
		Decision:   DecisionAllow,
		BudgetInfo: nil,
	})
	// We assert no panics; the fake doesn't count List calls but the
	// absence of panic + create is enough.
	assert.Equal(t, 0, store.createCalls)
}

// ── AlertRuleCache tests (G6/C-4) ─────────────────────────────────────

// TestAlertRuleCacheServesFromMemoryWithinTTL asserts the hot path pays
// exactly one DB read per (scope_type, scope_id) per TTL window. Without
// the cache the same scope would be hit N times for N requests, which
// the 5-15ms latency budget can't absorb.
func TestAlertRuleCacheServesFromMemoryWithinTTL(t *testing.T) {
	store := newFakeAlertStore()
	store.rules = []tables.TableAlertRule{
		{ID: "r1", Name: "team-soft", ScopeType: "team", ScopeID: "t-1",
			Status: tables.AlertStatusEnabled, Metric: tables.AlertMetricBudgetUsagePercent, Threshold: 80, Comparison: tables.AlertComparisonGTE, CooldownMinutes: 60},
	}
	cache := NewAlertRuleCache(time.Minute)

	// First Get → store hit (count = 1).
	if _, err := cache.Get(context.Background(), store, "team", "t-1"); err != nil {
		t.Fatalf("first Get: %v", err)
	}
	// Nine more Gets → zero DB hits; cache is still warm.
	for i := 0; i < 9; i++ {
		if _, err := cache.Get(context.Background(), store, "team", "t-1"); err != nil {
			t.Fatalf("subsequent Get %d: %v", i, err)
		}
	}
	store.mu.Lock()
	defer store.mu.Unlock()
	if len(store.listCallsScope) != 1 {
		t.Errorf("store.ListAlertRulesForScope call count = %d, want 1 (only the first Get should hit the DB)", len(store.listCallsScope))
	}
}

// TestAlertRuleCacheInvalidateDropsAllEntries covers the write-path
// invalidation contract: after SetRulesCache / Invalidate, the next Get
// repopulates from the store. Without this, a freshly created rule
// wouldn't fire until its key's TTL elapsed.
func TestAlertRuleCacheInvalidateDropsAllEntries(t *testing.T) {
	store := newFakeAlertStore()
	store.rules = []tables.TableAlertRule{
		{ID: "r1", ScopeType: "team", ScopeID: "t-1", Status: tables.AlertStatusEnabled},
	}
	cache := NewAlertRuleCache(time.Minute)
	// Warm cache.
	if _, err := cache.Get(context.Background(), store, "team", "t-1"); err != nil {
		t.Fatalf("warm Get: %v", err)
	}
	if cache.Len() != 1 {
		t.Fatalf("cache.Len() = %d, want 1 after warm", cache.Len())
	}
	// Simulate a write-path handler calling Invalidate().
	cache.Invalidate()
	if cache.Len() != 0 {
		t.Fatalf("cache.Len() = %d, want 0 after Invalidate", cache.Len())
	}
	// Next Get must hit the store again.
	if _, err := cache.Get(context.Background(), store, "team", "t-1"); err != nil {
		t.Fatalf("post-invalidate Get: %v", err)
	}
	store.mu.Lock()
	defer store.mu.Unlock()
	if len(store.listCallsScope) != 2 {
		t.Errorf("store call count = %d, want 2 (warm + post-invalidate)", len(store.listCallsScope))
	}
}

// TestAlertRuleCacheScopeIsolation pins the cache key contract: a team
// scope and the global scope must live in distinct entries even when the
// underlying store returns the same union of rules. ListAlertRulesForScope
// always folds global rules into the result for any non-global scope; the
// cache must keep each call site separate so InvalidateScope() can target
// one without flushing the other.
func TestAlertRuleCacheScopeIsolation(t *testing.T) {
	store := newFakeAlertStore()
	// Two distinct rules; one global, one for a team. The fake returns
	// the union (global + matching scope) for any query.
	store.rules = []tables.TableAlertRule{
		{ID: "g1", ScopeType: tables.AlertScopeGlobal, ScopeID: "", Status: tables.AlertStatusEnabled},
		{ID: "t1", ScopeType: "team", ScopeID: "t-1", Status: tables.AlertStatusEnabled},
	}
	cache := NewAlertRuleCache(time.Minute)
	globalRules, err := cache.Get(context.Background(), store, tables.AlertScopeGlobal, "")
	if err != nil {
		t.Fatalf("global Get: %v", err)
	}
	teamRules, err := cache.Get(context.Background(), store, "team", "t-1")
	if err != nil {
		t.Fatalf("team Get: %v", err)
	}
	// global scope: just g1 (no team rule applies to "global").
	if len(globalRules) != 1 || globalRules[0].ID != "g1" {
		t.Errorf("global rules = %+v, want only g1", globalRules)
	}
	// team scope: union of global + matching team rule.
	if len(teamRules) != 2 {
		t.Errorf("team rules count = %d, want 2 (g1 + t1)", len(teamRules))
	}
	// Keys must be two distinct entries — no cross-contamination under
	// the cache's internal keying (the test for that is the Len/Keys
	// counts below, not the rule contents).
	keys := cache.Keys()
	if len(keys) != 2 {
		t.Errorf("cache keys = %v, want 2 distinct scope entries", keys)
	}
	// InvalidateScope(team) must drop only the team entry; global survives.
	cache.InvalidateScope("team", "t-1")
	if cache.Len() != 1 {
		t.Errorf("cache.Len() after InvalidateScope(team) = %d, want 1", cache.Len())
	}
	// And the surviving entry's rules must still be the global-only set
	// (no team rule leaks across the invalidation).
	got, err := cache.Get(context.Background(), store, tables.AlertScopeGlobal, "")
	if err != nil {
		t.Fatalf("survivor Get: %v", err)
	}
	if len(got) != 1 || got[0].ID != "g1" {
		t.Errorf("survivor rules = %+v, want only g1", got)
	}
}

// TestAlertEvaluatorResolvesEventWhenMetricFallsBelowThreshold pins S5: a
// firing event gets resolved_at written when the metric falls back below the
// threshold, is not overwritten on repeated below-threshold evaluations, and
// a later breach after the cooldown produces a fresh unresolved event.
func TestAlertEvaluatorResolvesEventWhenMetricFallsBelowThreshold(t *testing.T) {
	store := newFakeAlertStore()
	store.rules = []tables.TableAlertRule{
		{
			ID:              "rule-1",
			Name:            "team 80%",
			ScopeType:       tables.AlertScopeTeam,
			ScopeID:         "t1",
			Metric:          tables.AlertMetricBudgetUsagePercent,
			Comparison:      tables.AlertComparisonGTE,
			Threshold:       80,
			CooldownMinutes: 60,
			Status:          tables.AlertStatusEnabled,
		},
	}
	teamID := "t1"
	now := time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)
	eval := NewAlertEvaluator(store, noopLogger{}, nil)
	eval.now = func() time.Time { return now }
	evalResult := func(usage float64) *EvaluationResult {
		return &EvaluationResult{
			Decision:   DecisionAllow,
			BudgetInfo: []*tables.TableBudget{{ID: "budget-1", TeamID: &teamID, MaxLimit: 100, CurrentUsage: usage}},
		}
	}

	// t0: breach → one unresolved event.
	eval.EvaluateSoftThresholds(context.Background(), evalResult(85))
	require.Equal(t, 1, store.createCalls)
	require.Len(t, store.events, 1)
	var first *tables.TableAlertEvent
	for _, ev := range store.events {
		first = ev
	}
	require.NotNil(t, first)
	assert.Nil(t, first.ResolvedAt)

	// t0+5m: metric falls below threshold → the event is resolved at that time.
	now = now.Add(5 * time.Minute)
	eval.EvaluateSoftThresholds(context.Background(), evalResult(40))
	require.NotNil(t, first.ResolvedAt, "metric fallback must stamp resolved_at")
	assert.Equal(t, now, *first.ResolvedAt)
	assert.Equal(t, int64(1), store.resolveRows)

	// t0+6m: still below threshold → no duplicate resolve write / no overwrite.
	resolved := *first.ResolvedAt
	now = now.Add(time.Minute)
	eval.EvaluateSoftThresholds(context.Background(), evalResult(30))
	assert.Equal(t, resolved, *first.ResolvedAt, "already resolved event must not be overwritten")
	assert.Equal(t, int64(1), store.resolveRows, "resolving again when nothing is firing must update zero rows")
	assert.Equal(t, 1, store.createCalls)

	// t0+2h (past cooldown): breach again → a new unresolved event.
	now = now.Add(2 * time.Hour)
	eval.EvaluateSoftThresholds(context.Background(), evalResult(92))
	assert.Equal(t, 2, store.createCalls, "a new breach after recovery and cooldown must create a new event")
	assert.Equal(t, resolved, *first.ResolvedAt, "the earlier resolved_at must stay intact")
	var unresolved int
	for _, ev := range store.events {
		if ev.ResolvedAt == nil {
			unresolved++
		}
	}
	assert.Equal(t, 1, unresolved, "only the new event should be unresolved")
}

// TestAlertEvaluatorResolvePreservesExistingResolvedAt ensures an already
// resolved event is never stamped again even when the rule sits below its
// threshold for many evaluations.
func TestAlertEvaluatorResolvePreservesExistingResolvedAt(t *testing.T) {
	store := newFakeAlertStore()
	store.rules = []tables.TableAlertRule{
		{
			ID:              "rule-1",
			Name:            "team 80%",
			ScopeType:       tables.AlertScopeTeam,
			ScopeID:         "t1",
			Metric:          tables.AlertMetricBudgetUsagePercent,
			Comparison:      tables.AlertComparisonGTE,
			Threshold:       80,
			CooldownMinutes: 60,
			Status:          tables.AlertStatusEnabled,
		},
	}
	oldResolved := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	store.events["already-resolved"] = &tables.TableAlertEvent{
		ID:          "already-resolved",
		RuleID:      "rule-1",
		ScopeType:   tables.AlertScopeTeam,
		ScopeID:     "t1",
		TriggeredAt: oldResolved.Add(-time.Hour),
		ResolvedAt:  &oldResolved,
	}
	teamID := "t1"
	eval := NewAlertEvaluator(store, noopLogger{}, nil)
	eval.now = func() time.Time { return oldResolved.Add(24 * time.Hour) }
	eval.EvaluateSoftThresholds(context.Background(), &EvaluationResult{
		Decision:   DecisionAllow,
		BudgetInfo: []*tables.TableBudget{{ID: "budget-1", TeamID: &teamID, MaxLimit: 100, CurrentUsage: 10}},
	})
	assert.Equal(t, oldResolved, *store.events["already-resolved"].ResolvedAt)
	assert.Equal(t, int64(0), store.resolveRows, "already-resolved rows must not be updated")
	assert.Equal(t, 0, store.createCalls)
}

// TestBudgetsToAlertScopesUserAndModel pins R7 scope mapping:
//   - model scope uses scope_id = model_config_id (consistent with
//     TableBudget.ModelConfigID and the existing model-scope alert analytics);
//   - a budget owned by a user-scope model config additionally fans out to
//     AlertScopeUser with scope_id = the model config's scope_id (the user_id).
func TestBudgetsToAlertScopesUserAndModel(t *testing.T) {
	mcID := "mc-1"
	budget := &tables.TableBudget{ID: "b-1", ModelConfigID: &mcID}
	scopeID := "user-1"
	mc := &tables.TableModelConfig{
		ID:        mcID,
		Scope:     tables.ModelConfigScopeUser,
		ScopeID:   &scopeID,
		ModelName: tables.ModelConfigAllModels,
	}
	scopes := budgetsToAlertScopes(budget, mc)
	assert.Contains(t, scopes, alertScope{tables.AlertScopeModel, mcID})
	assert.Contains(t, scopes, alertScope{tables.AlertScopeUser, "user-1"})

	// Without the model config the model scope still uses the model_config_id
	// and no user scope is emitted.
	onlyModel := budgetsToAlertScopes(budget, nil)
	assert.Contains(t, onlyModel, alertScope{tables.AlertScopeModel, mcID})
	for _, s := range onlyModel {
		assert.NotEqual(t, tables.AlertScopeUser, s.ScopeType)
	}
}

// TestAlertEvaluatorUserAndModelScopeRulesFire pins the end-to-end R7 path:
// a user-scoped model-config budget drives both a user-scoped rule (scope_id
// = user_id) and a model-scoped rule (scope_id = model_config_id) on the
// inline soft-threshold path.
func TestAlertEvaluatorUserAndModelScopeRulesFire(t *testing.T) {
	store := newFakeAlertStore()
	mcID := "mc-1"
	userID := "user-1"
	store.modelConfigs = map[string]*tables.TableModelConfig{
		mcID: {ID: mcID, Scope: tables.ModelConfigScopeUser, ScopeID: &userID, ModelName: tables.ModelConfigAllModels},
	}
	store.rules = []tables.TableAlertRule{
		{
			ID: "rule-user", Name: "user 80%",
			ScopeType: tables.AlertScopeUser, ScopeID: userID,
			Metric: tables.AlertMetricBudgetUsagePercent, Comparison: tables.AlertComparisonGTE,
			Threshold: 80, CooldownMinutes: 60, Status: tables.AlertStatusEnabled,
		},
		{
			ID: "rule-model", Name: "model $50",
			ScopeType: tables.AlertScopeModel, ScopeID: mcID,
			Metric: tables.AlertMetricBudgetUsageAmount, Comparison: tables.AlertComparisonGTE,
			Threshold: 50, CooldownMinutes: 60, Status: tables.AlertStatusEnabled,
		},
	}
	eval := NewAlertEvaluator(store, noopLogger{}, nil)
	eval.EvaluateSoftThresholds(context.Background(), &EvaluationResult{
		Decision: DecisionAllow,
		BudgetInfo: []*tables.TableBudget{
			{ID: "budget-1", ModelConfigID: &mcID, MaxLimit: 100, CurrentUsage: 85},
		},
	})
	require.Equal(t, 2, store.createCalls, "both user-scope and model-scope rules should fire")
	gotScopes := map[string]bool{}
	for _, ev := range store.events {
		gotScopes[ev.ScopeType+"/"+ev.ScopeID] = true
	}
	assert.True(t, gotScopes[tables.AlertScopeUser+"/"+userID], "user-scope rule must fire with user_id")
	assert.True(t, gotScopes[tables.AlertScopeModel+"/"+mcID], "model-scope rule must fire with model_config_id")
}

// TestAlertEvaluatorRateLimitAndLatencyMetrics covers the P4b1 metric paths:
// severity snapshots copy onto events, threshold/recovery/cooldown semantics
// match error_rate, and unavailable observations skip without resolving.
func TestAlertEvaluatorRateLimitAndLatencyMetrics(t *testing.T) {
	store := newFakeAlertStore()
	store.rules = []tables.TableAlertRule{
		{
			ID: "rule-rl", Name: "429 spike",
			ScopeType: tables.AlertScopeGlobal,
			Metric:    tables.AlertMetricRateLimitRate, Severity: tables.AlertSeverityCritical,
			Comparison: tables.AlertComparisonGTE, Threshold: 10, CooldownMinutes: 60, Status: tables.AlertStatusEnabled,
		},
		{
			ID: "rule-lat", Name: "slow p95",
			ScopeType: tables.AlertScopeGlobal,
			Metric:    tables.AlertMetricLatencyP95Ms, Severity: tables.AlertSeverityInfo,
			Comparison: tables.AlertComparisonGTE, Threshold: 1500, CooldownMinutes: 60, Status: tables.AlertStatusEnabled,
		},
	}
	now := time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)
	eval := NewAlertEvaluator(store, noopLogger{}, nil)
	eval.now = func() time.Time { return now }

	matched := eval.EvaluateRateLimitRate(context.Background(), func(_ context.Context, _ *tables.TableAlertRule) (float64, bool, error) {
		return 25, true, nil
	})
	require.Equal(t, 1, matched)
	require.Equal(t, 1, store.createCalls)
	var rlEvent *tables.TableAlertEvent
	for _, ev := range store.events {
		if ev.RuleID == "rule-rl" {
			rlEvent = ev
		}
	}
	require.NotNil(t, rlEvent)
	assert.Equal(t, string(tables.WebhookEventAlertRateLimitRate), rlEvent.Event)
	assert.Equal(t, tables.AlertSeverityCritical, rlEvent.Severity)
	assert.InDelta(t, 25.0, rlEvent.MetricValue, 0.0001)
	assert.Contains(t, rlEvent.Message, "%")

	matched = eval.EvaluateLatencyP95(context.Background(), func(_ context.Context, _ *tables.TableAlertRule) (float64, bool, error) {
		return 2200, true, nil
	})
	require.Equal(t, 1, matched)
	require.Equal(t, 2, store.createCalls)
	var latEvent *tables.TableAlertEvent
	for _, ev := range store.events {
		if ev.RuleID == "rule-lat" {
			latEvent = ev
		}
	}
	require.NotNil(t, latEvent)
	assert.Equal(t, string(tables.WebhookEventAlertLatencyP95), latEvent.Event)
	assert.Equal(t, tables.AlertSeverityInfo, latEvent.Severity)
	assert.InDelta(t, 2200.0, latEvent.MetricValue, 0.0001)
	assert.Contains(t, latEvent.Message, "ms")

	// Cooldown suppresses writes for both metrics.
	now = now.Add(30 * time.Second)
	eval.EvaluateRateLimitRate(context.Background(), func(_ context.Context, _ *tables.TableAlertRule) (float64, bool, error) {
		return 30, true, nil
	})
	eval.EvaluateLatencyP95(context.Background(), func(_ context.Context, _ *tables.TableAlertRule) (float64, bool, error) {
		return 2500, true, nil
	})
	assert.Equal(t, 2, store.createCalls)

	// Unavailable skips without resolving.
	eval.EvaluateRateLimitRate(context.Background(), func(_ context.Context, _ *tables.TableAlertRule) (float64, bool, error) {
		return 0, false, nil
	})
	assert.EqualValues(t, 0, store.resolveRows)

	// Recovery resolves.
	now = now.Add(10 * time.Minute)
	eval.EvaluateRateLimitRate(context.Background(), func(_ context.Context, _ *tables.TableAlertRule) (float64, bool, error) {
		return 1, true, nil
	})
	require.NotNil(t, rlEvent.ResolvedAt)
	assert.Contains(t, func() []string {
		var actions []string
		for _, a := range store.audits {
			actions = append(actions, a.Action)
		}
		return actions
	}(), "alert_event.trigger")
	assert.Contains(t, func() []string {
		var actions []string
		for _, a := range store.audits {
			actions = append(actions, a.Action)
		}
		return actions
	}(), "alert_event.resolve")
}

// TestAlertEvaluatorSilenceSuppressesDeliveryAndTeamNotification pins event
// silence semantics: an active silence for (rule, scope) still records events
// and advances cooldown, but suppresses webhook delivery and in-app
// notifications. Team-scoped triggers notify active owner/admin audience.
func TestAlertEvaluatorSilenceSuppressesDeliveryAndTeamNotification(t *testing.T) {
	store := newFakeAlertStore()
	store.rules = []tables.TableAlertRule{
		{
			ID: "rule-team", Name: "team 80%",
			ScopeType: tables.AlertScopeTeam, ScopeID: "team-a",
			Metric: tables.AlertMetricBudgetUsagePercent, Severity: tables.AlertSeverityWarning,
			Comparison: tables.AlertComparisonGTE, Threshold: 80,
			CooldownMinutes: 60, Status: tables.AlertStatusEnabled,
		},
	}
	store.teamMembers = map[string][]tables.TableTeamMember{
		"team-a": {
			{UserID: "u-owner", RoleInTeam: tables.TeamMemberRoleOwner, Status: tables.TeamMemberStatusActive},
			{UserID: "u-admin", RoleInTeam: tables.TeamMemberRoleAdmin, Status: tables.TeamMemberStatusActive},
			{UserID: "u-member", RoleInTeam: tables.TeamMemberRoleMember, Status: tables.TeamMemberStatusActive},
		},
	}
	teamID := "team-a"
	now := time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)
	eval := NewAlertEvaluator(store, noopLogger{}, nil)
	eval.now = func() time.Time { return now }
	result := &EvaluationResult{
		Decision: DecisionAllow,
		BudgetInfo: []*tables.TableBudget{
			{ID: "budget-1", TeamID: &teamID, MaxLimit: 100, CurrentUsage: 85},
		},
	}

	// First firing creates an event and writes admin + team manager notifications.
	eval.EvaluateSoftThresholds(context.Background(), result)
	require.Equal(t, 1, store.createCalls)
	require.Len(t, store.notifications, 3, "1 admin + 2 team owner/admin notifications")
	var firstID string
	for id, ev := range store.events {
		firstID = id
		assert.Nil(t, ev.SilencedUntil)
	}
	assert.NotEmpty(t, firstID)

	// Silence that event for 2h.
	silenceUntil := now.Add(2 * time.Hour)
	store.events[firstID].SilencedUntil = &silenceUntil
	store.notifications = nil

	// Past cooldown, still silenced: event recorded as skipped with inherited
	// silence, no notifications, and cooldown advances.
	now = now.Add(90 * time.Minute)
	eval.EvaluateSoftThresholds(context.Background(), result)
	assert.Equal(t, 2, store.createCalls)
	assert.Empty(t, store.notifications, "silenced firing must not notify")
	var silencedEvent *tables.TableAlertEvent
	for _, ev := range store.events {
		if ev.ID != firstID {
			silencedEvent = ev
		}
	}
	require.NotNil(t, silencedEvent)
	assert.Equal(t, tables.AlertEventDeliveryStatusSkipped, silencedEvent.DeliveryStatus)
	require.NotNil(t, silencedEvent.SilencedUntil)
	now = now.Add(10 * time.Second)
	eval.EvaluateSoftThresholds(context.Background(), result)
	assert.Equal(t, 2, store.createCalls, "silenced skipped event must still hold cooldown")

	// After silence expires and cooldown passes, notifications resume.
	now = silenceUntil.Add(2 * time.Hour)
	eval.EvaluateSoftThresholds(context.Background(), result)
	assert.Equal(t, 3, store.createCalls)
	assert.Len(t, store.notifications, 3)
}

// TestAlertEvaluatorSpendRateFiresCooldownAndResolves pins the spend_rate
// background metric path: it fires with the $/hour observed value, honours
// cooldown with zero writes, and resolves when the observed rate falls back
// below threshold.
func TestAlertEvaluatorSpendRateFiresCooldownAndResolves(t *testing.T) {
	store := newFakeAlertStore()
	store.rules = []tables.TableAlertRule{
		{
			ID: "rule-spend", Name: "spend fast",
			ScopeType: tables.AlertScopeGlobal,
			Metric:    tables.AlertMetricSpendRate, Comparison: tables.AlertComparisonGTE,
			Threshold: 10, CooldownMinutes: 60, Status: tables.AlertStatusEnabled,
		},
	}
	teamID := "t1"
	now := time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)
	eval := NewAlertEvaluator(store, noopLogger{}, nil)
	eval.now = func() time.Time { return now }
	budget := &tables.TableBudget{ID: "budget-1", TeamID: &teamID, MaxLimit: 100, CurrentUsage: 60}

	// $12/hour > $10/hour threshold -> fires once.
	eval.EvaluateSpendRate(context.Background(), budget, 12)
	require.Equal(t, 1, store.createCalls)
	var first *tables.TableAlertEvent
	for _, ev := range store.events {
		first = ev
	}
	require.NotNil(t, first)
	assert.Equal(t, string(tables.WebhookEventAlertSpendRate), first.Event)
	assert.InDelta(t, 12.0, first.MetricValue, 0.0001)
	assert.Contains(t, first.Message, "$")
	assert.Contains(t, first.Message, "/h")

	// Inside cooldown -> suppressed with zero extra writes.
	now = now.Add(30 * time.Minute)
	eval.EvaluateSpendRate(context.Background(), budget, 15)
	assert.Equal(t, 1, store.createCalls, "cooldown suppression must not write")

	// Rate falls below threshold -> unresolved firing event is resolved.
	now = now.Add(10 * time.Minute)
	eval.EvaluateSpendRate(context.Background(), budget, 4)
	assert.Equal(t, int64(1), store.resolveRows, "falling back below threshold must resolve the firing event")
	require.NotNil(t, first.ResolvedAt)

	// Past cooldown, breach again creates a fresh unresolved event.
	now = now.Add(2 * time.Hour)
	eval.EvaluateSpendRate(context.Background(), budget, 11)
	assert.Equal(t, 2, store.createCalls)
}

// TestAlertEvaluatorErrorRateFiresResolvesAndSkipsUnavailable pins the
// error_rate background metric path: threshold breach fires with a percent
// value, recovery resolves, and an unavailable data source is skipped
// without creating or resolving anything.
func TestAlertEvaluatorErrorRateFiresResolvesAndSkipsUnavailable(t *testing.T) {
	store := newFakeAlertStore()
	store.rules = []tables.TableAlertRule{
		{
			ID: "rule-err", Name: "error spike",
			ScopeType: tables.AlertScopeGlobal,
			Metric:    tables.AlertMetricErrorRate, Comparison: tables.AlertComparisonGTE,
			Threshold: 5, CooldownMinutes: 60, Status: tables.AlertStatusEnabled,
		},
	}
	now := time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)
	eval := NewAlertEvaluator(store, noopLogger{}, nil)
	eval.now = func() time.Time { return now }

	// 8% > 5% -> fires.
	matched := eval.EvaluateErrorRate(context.Background(), func(_ context.Context, _ *tables.TableAlertRule) (float64, bool, error) {
		return 8, true, nil
	})
	require.Equal(t, 1, matched)
	require.Equal(t, 1, store.createCalls)
	var first *tables.TableAlertEvent
	for _, ev := range store.events {
		first = ev
	}
	require.NotNil(t, first)
	assert.Equal(t, string(tables.WebhookEventAlertErrorRate), first.Event)
	assert.InDelta(t, 8.0, first.MetricValue, 0.0001)
	assert.Contains(t, first.Message, "%")

	// Same window inside cooldown -> no new event.
	now = now.Add(30 * time.Second)
	eval.EvaluateErrorRate(context.Background(), func(_ context.Context, _ *tables.TableAlertRule) (float64, bool, error) {
		return 9, true, nil
	})
	assert.Equal(t, 1, store.createCalls)

	// Data source missing (available=false) -> skip, do not resolve.
	now = now.Add(10 * time.Minute)
	eval.EvaluateErrorRate(context.Background(), func(_ context.Context, _ *tables.TableAlertRule) (float64, bool, error) {
		return 0, false, nil
	})
	assert.Equal(t, int64(0), store.resolveRows, "unavailable data source must not resolve firing events")

	// Observer error -> skip safely, still unresolved.
	eval.EvaluateErrorRate(context.Background(), func(_ context.Context, _ *tables.TableAlertRule) (float64, bool, error) {
		return 0, false, errors.New("logstore down")
	})
	assert.Equal(t, int64(0), store.resolveRows)

	// Error rate falls below threshold -> resolves.
	now = now.Add(10 * time.Minute)
	eval.EvaluateErrorRate(context.Background(), func(_ context.Context, _ *tables.TableAlertRule) (float64, bool, error) {
		return 1, true, nil
	})
	assert.Equal(t, int64(1), store.resolveRows)
	require.NotNil(t, first.ResolvedAt)
}

type recordingExternalNotifier struct {
	mu     sync.Mutex
	inputs []extnotify.AlertEventInput
}

func (n *recordingExternalNotifier) FanoutAlert(_ context.Context, in extnotify.AlertEventInput) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.inputs = append(n.inputs, in)
}

func (n *recordingExternalNotifier) snapshot() []extnotify.AlertEventInput {
	n.mu.Lock()
	defer n.mu.Unlock()
	return append([]extnotify.AlertEventInput(nil), n.inputs...)
}

// TestAlertEvaluatorExternalFanoutRespectsSilenceAndDoesNotDependOnWebhookChannels
// pins the P4b2 hook: firing alert events call the external notifier even when
// the rule has no webhook channels, the input carries the safe fields only, and
// an active event-level silence suppresses external fanout without affecting
// event/cooldown semantics.
func TestAlertEvaluatorExternalFanoutRespectsSilenceAndDoesNotDependOnWebhookChannels(t *testing.T) {
	store := newFakeAlertStore()
	store.rules = []tables.TableAlertRule{
		{
			ID: "rule-team", Name: "team budget",
			ScopeType: tables.AlertScopeTeam, ScopeID: "team-a",
			Metric: tables.AlertMetricBudgetUsagePercent, Severity: tables.AlertSeverityCritical,
			Comparison: tables.AlertComparisonGTE, Threshold: 80,
			CooldownMinutes: 60, Status: tables.AlertStatusEnabled,
		},
	}
	teamID := "team-a"
	now := time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)
	eval := NewAlertEvaluator(store, noopLogger{}, nil)
	eval.now = func() time.Time { return now }
	notifier := &recordingExternalNotifier{}
	eval.SetExternalNotifier(notifier)
	result := &EvaluationResult{
		Decision: DecisionAllow,
		BudgetInfo: []*tables.TableBudget{
			{ID: "budget-1", TeamID: &teamID, MaxLimit: 100, CurrentUsage: 85},
		},
	}

	eval.EvaluateSoftThresholds(context.Background(), result)
	inputs := notifier.snapshot()
	require.Len(t, inputs, 1, "firing event must fan out to external channels even with no webhook channels")
	assert.Equal(t, "team-a", inputs[0].ScopeID)
	assert.Equal(t, tables.AlertScopeTeam, inputs[0].ScopeType)
	assert.Equal(t, tables.AlertSeverityCritical, inputs[0].Severity)
	assert.Equal(t, "team budget", inputs[0].RuleName)
	assert.NotEmpty(t, inputs[0].EventID)
	assert.Nil(t, inputs[0].SilencedUntil)

	// Silence the first event: later firings inside the silence window record
	// events but must not call the external notifier.
	var firstID string
	for id := range store.events {
		firstID = id
	}
	require.NotEmpty(t, firstID)
	until := now.Add(2 * time.Hour)
	store.events[firstID].SilencedUntil = &until
	now = now.Add(90 * time.Minute)
	eval.EvaluateSoftThresholds(context.Background(), result)
	assert.Equal(t, 2, store.createCalls)
	assert.Len(t, notifier.snapshot(), 1, "silenced firing must not fan out externally")

	// After silence and cooldown expire, fanout resumes.
	now = until.Add(2 * time.Hour)
	eval.EvaluateSoftThresholds(context.Background(), result)
	assert.Equal(t, 3, store.createCalls)
	require.Len(t, notifier.snapshot(), 2)
}
