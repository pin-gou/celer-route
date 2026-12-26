package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"time"

	bifrost "github.com/pin-gou/celer-route/core"
	"github.com/pin-gou/celer-route/core/schemas"
	"github.com/pin-gou/celer-route/framework/configstore/tables"
	"github.com/pin-gou/celer-route/framework/logstore"
	"github.com/pin-gou/celer-route/framework/sidekiq"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type fakeAlertMetricStore struct {
	ids          []string
	allErr       error
	budgets      map[string]*tables.TableBudget
	budgetErr    map[string]error
	snapshots    map[string][]tables.TableBudgetSnapshot
	snapshotErr  map[string]error
	modelConfigs map[string]*tables.TableModelConfig
}

func (f *fakeAlertMetricStore) AllBudgetIDs(context.Context) ([]string, error) {
	if f.allErr != nil {
		return nil, f.allErr
	}
	return append([]string(nil), f.ids...), nil
}

func (f *fakeAlertMetricStore) GetBudgetByID(_ context.Context, id string) (*tables.TableBudget, error) {
	if err := f.budgetErr[id]; err != nil {
		return nil, err
	}
	if b, ok := f.budgets[id]; ok {
		cp := *b
		return &cp, nil
	}
	return nil, errors.New("budget not found")
}

func (f *fakeAlertMetricStore) ListBudgetSnapshotsForBudget(_ context.Context, budgetID string, _ int) ([]tables.TableBudgetSnapshot, error) {
	if err := f.snapshotErr[budgetID]; err != nil {
		return nil, err
	}
	return append([]tables.TableBudgetSnapshot(nil), f.snapshots[budgetID]...), nil
}

func (f *fakeAlertMetricStore) GetModelConfigByID(_ context.Context, id string) (*tables.TableModelConfig, error) {
	if mc, ok := f.modelConfigs[id]; ok {
		cp := *mc
		return &cp, nil
	}
	return nil, errors.New("model config not found")
}

type fakeAlertMetricEvaluator struct {
	mu sync.Mutex

	spendCalls []struct {
		budgetID string
		rate     float64
	}

	errorRules           []*tables.TableAlertRule
	rateLimitRules       []*tables.TableAlertRule
	latencyRules         []*tables.TableAlertRule
	errorCalls           int
	rateLimitCalls       int
	latencyCalls         int
	observedValues       map[string]float64
	observedAvailability map[string]bool
	observedErrs         map[string]error
}

func newFakeAlertMetricEvaluator() *fakeAlertMetricEvaluator {
	return &fakeAlertMetricEvaluator{
		observedValues:       map[string]float64{},
		observedAvailability: map[string]bool{},
		observedErrs:         map[string]error{},
	}
}

func (f *fakeAlertMetricEvaluator) EvaluateSpendRate(_ context.Context, budget *tables.TableBudget, ratePerHour float64) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.spendCalls = append(f.spendCalls, struct {
		budgetID string
		rate     float64
	}{budget.ID, ratePerHour})
	return 1
}

func (f *fakeAlertMetricEvaluator) EvaluateErrorRate(ctx context.Context, observe func(context.Context, *tables.TableAlertRule) (float64, bool, error)) int {
	f.mu.Lock()
	f.errorCalls++
	f.mu.Unlock()
	return f.evaluateObserved(ctx, f.errorRules, observe)
}

func (f *fakeAlertMetricEvaluator) EvaluateRateLimitRate(ctx context.Context, observe func(context.Context, *tables.TableAlertRule) (float64, bool, error)) int {
	f.mu.Lock()
	f.rateLimitCalls++
	f.mu.Unlock()
	return f.evaluateObserved(ctx, f.rateLimitRules, observe)
}

func (f *fakeAlertMetricEvaluator) EvaluateLatencyP95(ctx context.Context, observe func(context.Context, *tables.TableAlertRule) (float64, bool, error)) int {
	f.mu.Lock()
	f.latencyCalls++
	f.mu.Unlock()
	return f.evaluateObserved(ctx, f.latencyRules, observe)
}

func (f *fakeAlertMetricEvaluator) evaluateObserved(ctx context.Context, rules []*tables.TableAlertRule, observe func(context.Context, *tables.TableAlertRule) (float64, bool, error)) int {
	matched := 0
	for _, rule := range rules {
		v, ok, err := observe(ctx, rule)
		f.mu.Lock()
		f.observedValues[rule.ID] = v
		f.observedAvailability[rule.ID] = ok
		f.observedErrs[rule.ID] = err
		f.mu.Unlock()
		if err == nil && ok {
			matched++
		}
	}
	return matched
}

type fakeErrorRateLogStore struct {
	mu          sync.Mutex
	calls       []logstore.SearchFilters
	statsFunc   func(filters logstore.SearchFilters) (*logstore.SearchStats, error)
	latencyFunc func(filters logstore.SearchFilters, percentile float64) (float64, bool, error)
	countFunc   func(filters logstore.SearchFilters, statusCode int) (int64, error)
}

func (f *fakeErrorRateLogStore) GetStats(_ context.Context, filters logstore.SearchFilters) (*logstore.SearchStats, error) {
	f.mu.Lock()
	f.calls = append(f.calls, filters)
	f.mu.Unlock()
	if f.statsFunc != nil {
		return f.statsFunc(filters)
	}
	n := int64(10)
	return &logstore.SearchStats{TotalRequests: n, CacheHitRateTotalRequests: &n}, nil
}

func (f *fakeErrorRateLogStore) GetLatencyPercentile(_ context.Context, filters logstore.SearchFilters, percentile float64) (float64, bool, error) {
	if f.latencyFunc != nil {
		return f.latencyFunc(filters, percentile)
	}
	return 0, false, nil
}

func (f *fakeErrorRateLogStore) CountErrorStatusCode(_ context.Context, filters logstore.SearchFilters, statusCode int) (int64, error) {
	if f.countFunc != nil {
		return f.countFunc(filters, statusCode)
	}
	return 0, nil
}

func containsString(vals []string, want string) bool {
	for _, v := range vals {
		if v == want {
			return true
		}
	}
	return false
}

// TestComputeSpendRatePerHour covers the pure rate computation and its
// safety cases: empty, single sample, zero-width window.
func TestComputeSpendRatePerHour(t *testing.T) {
	t0 := time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)
	if _, ok := ComputeSpendRatePerHour(nil); ok {
		t.Fatal("empty snapshots must not produce a rate")
	}
	if _, ok := ComputeSpendRatePerHour([]tables.TableBudgetSnapshot{{BudgetID: "b", UsedAmount: 5, SampledAt: t0}}); ok {
		t.Fatal("single snapshot must not produce a rate")
	}
	if _, ok := ComputeSpendRatePerHour([]tables.TableBudgetSnapshot{
		{BudgetID: "b", UsedAmount: 5, SampledAt: t0},
		{BudgetID: "b", UsedAmount: 10, SampledAt: t0},
	}); ok {
		t.Fatal("zero-width window must not produce a rate")
	}
	rate, ok := ComputeSpendRatePerHour([]tables.TableBudgetSnapshot{
		{BudgetID: "b", UsedAmount: 10, SampledAt: t0},
		{BudgetID: "b", UsedAmount: 35, SampledAt: t0.Add(2 * time.Hour)},
	})
	require.True(t, ok)
	assert.InDelta(t, 12.5, rate, 0.0001, "$25 over 2h = $12.5/h actual spend rate")

	// A refund / decrease yields a negative rate rather than being dropped.
	neg, ok := ComputeSpendRatePerHour([]tables.TableBudgetSnapshot{
		{BudgetID: "b", UsedAmount: 30, SampledAt: t0},
		{BudgetID: "b", UsedAmount: 10, SampledAt: t0.Add(time.Hour)},
	})
	require.True(t, ok)
	assert.InDelta(t, -20.0, neg, 0.0001)
}

// TestAlertMetricJobSpendRateEvaluatesBudgetsWithEnoughSnapshots pins the
// spend_rate pass: only budgets with a computable rate from >=2 snapshots are
// handed to the evaluator, and per-budget errors are isolated.
func TestAlertMetricJobSpendRateEvaluatesBudgetsWithEnoughSnapshots(t *testing.T) {
	t0 := time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)
	store := &fakeAlertMetricStore{
		ids: []string{"b1", "b2", "b3", "b-bad", "b-err"},
		budgets: map[string]*tables.TableBudget{
			"b1":    {ID: "b1", MaxLimit: 100},
			"b2":    {ID: "b2", MaxLimit: 100},
			"b3":    {ID: "b3", MaxLimit: 100},
			"b-bad": {ID: "b-bad", MaxLimit: 100},
			"b-err": {ID: "b-err", MaxLimit: 100},
		},
		budgetErr:   map[string]error{"b-bad": errors.New("load boom")},
		snapshotErr: map[string]error{"b-err": errors.New("snap boom")},
		snapshots: map[string][]tables.TableBudgetSnapshot{
			"b1": {
				{BudgetID: "b1", UsedAmount: 10, SampledAt: t0},
				{BudgetID: "b1", UsedAmount: 20, SampledAt: t0.Add(time.Hour)},
			},
			"b2": {
				{BudgetID: "b2", UsedAmount: 10, SampledAt: t0},
			},
			"b3": {
				{BudgetID: "b3", UsedAmount: 10, SampledAt: t0},
				{BudgetID: "b3", UsedAmount: 20, SampledAt: t0},
			},
		},
	}
	eval := newFakeAlertMetricEvaluator()
	job := NewAlertMetricJob(store, &fakeErrorRateLogStore{}, eval, nil)
	meta, err := job.Handle(context.Background(), tables.TableSidekiqJob{}, nil)
	require.NoError(t, err)

	require.Len(t, eval.spendCalls, 1, "only b1 has a computable spend rate")
	assert.Equal(t, "b1", eval.spendCalls[0].budgetID)
	assert.InDelta(t, 10.0, eval.spendCalls[0].rate, 0.0001)

	var counts map[string]int
	require.NoError(t, json.Unmarshal([]byte(meta), &counts))
	assert.Equal(t, 5, counts["total_budgets"])
	assert.Equal(t, 1, counts["spend_rate_budgets"])
	assert.Equal(t, 1, counts["spend_rate_evaluated"])
}

// TestAlertMetricJobErrorRateObservesScopedLogStats pins the error_rate pass:
// the observer maps each rule scope to the right logstore filter and computes
// error requests / completed requests * 100.
func TestAlertMetricJobErrorRateObservesScopedLogStats(t *testing.T) {
	mcID := "mc-1"
	modelName := "gpt-x"
	provider := "openai"
	store := &fakeAlertMetricStore{
		ids: []string{},
		modelConfigs: map[string]*tables.TableModelConfig{
			mcID:             {ID: mcID, Scope: tables.ModelConfigScopeGlobal, ModelName: modelName, Provider: &provider},
			"mc-wildcard-mc": {ID: "mc-wildcard-mc", Scope: tables.ModelConfigScopeUser, ModelName: tables.ModelConfigAllModels},
		},
	}
	logs := &fakeErrorRateLogStore{}
	logs.statsFunc = func(filters logstore.SearchFilters) (*logstore.SearchStats, error) {
		total, errs := int64(200), int64(10) // global: 5%
		switch {
		case containsString(filters.TeamIDs, "t-bad"):
			total, errs = 100, 20 // 20%
		case containsString(filters.UserIDs, "u1"):
			total, errs = 50, 5 // 10%
		case containsString(filters.Models, modelName) && containsString(filters.Providers, provider):
			total, errs = 40, 10 // 25%
		}
		if containsString(filters.Status, "error") {
			return &logstore.SearchStats{TotalRequests: errs}, nil
		}
		return &logstore.SearchStats{TotalRequests: total + 7, CacheHitRateTotalRequests: &total}, nil
	}
	eval := newFakeAlertMetricEvaluator()
	eval.errorRules = []*tables.TableAlertRule{
		{ID: "r-global", ScopeType: tables.AlertScopeGlobal, ScopeID: "", Metric: tables.AlertMetricErrorRate, Status: tables.AlertStatusEnabled},
		{ID: "r-team", ScopeType: tables.AlertScopeTeam, ScopeID: "t-bad", Metric: tables.AlertMetricErrorRate, Status: tables.AlertStatusEnabled},
		{ID: "r-user", ScopeType: tables.AlertScopeUser, ScopeID: "u1", Metric: tables.AlertMetricErrorRate, Status: tables.AlertStatusEnabled},
		{ID: "r-model", ScopeType: tables.AlertScopeModel, ScopeID: mcID, Metric: tables.AlertMetricErrorRate, Status: tables.AlertStatusEnabled},
		{ID: "r-model-wild", ScopeType: tables.AlertScopeModel, ScopeID: "mc-wildcard-mc", Metric: tables.AlertMetricErrorRate, Status: tables.AlertStatusEnabled},
	}
	job := NewAlertMetricJob(store, logs, eval, nil)
	meta, err := job.Handle(context.Background(), tables.TableSidekiqJob{}, nil)
	require.NoError(t, err)

	assert.InDelta(t, 5.0, eval.observedValues["r-global"], 0.0001)
	assert.InDelta(t, 20.0, eval.observedValues["r-team"], 0.0001)
	assert.InDelta(t, 10.0, eval.observedValues["r-user"], 0.0001)
	assert.InDelta(t, 25.0, eval.observedValues["r-model"], 0.0001)
	assert.InDelta(t, 5.0, eval.observedValues["r-model-wild"], 0.0001, "wildcard model config must not filter by literal *")
	for id := range eval.observedValues {
		assert.True(t, eval.observedAvailability[id], "rule %s should be available", id)
		assert.NoError(t, eval.observedErrs[id])
	}
	// Window bounds are stamped on every logstore query.
	for _, call := range logs.calls {
		require.NotNil(t, call.StartTime)
		require.NotNil(t, call.EndTime)
		assert.Equal(t, tables.AlertErrorRateWindow, call.EndTime.Sub(*call.StartTime))
	}
	var counts map[string]int
	require.NoError(t, json.Unmarshal([]byte(meta), &counts))
	assert.Equal(t, 5, counts["error_rate_matched"])
}

// TestAlertMetricJobRateLimitAndLatencyP95 pins the P4b1 metrics: 429 ratio
// over completed requests and latency p95 ms use the same scope filters and
// rolling window, and an unavailable observation is skipped.
func TestAlertMetricJobRateLimitAndLatencyP95(t *testing.T) {
	store := &fakeAlertMetricStore{ids: []string{}}
	logs := &fakeErrorRateLogStore{}
	logs.statsFunc = func(filters logstore.SearchFilters) (*logstore.SearchStats, error) {
		completed := int64(200)
		return &logstore.SearchStats{TotalRequests: completed + 3, CacheHitRateTotalRequests: &completed}, nil
	}
	logs.countFunc = func(filters logstore.SearchFilters, statusCode int) (int64, error) {
		if statusCode != 429 {
			t.Fatalf("expected 429 count, got %d", statusCode)
		}
		if !containsString(filters.Status, "error") {
			t.Fatalf("expected status=error filter for 429 count")
		}
		if containsString(filters.TeamIDs, "t-bad") {
			return 50, nil // 25%
		}
		return 10, nil // 5%
	}
	logs.latencyFunc = func(filters logstore.SearchFilters, percentile float64) (float64, bool, error) {
		assert.InDelta(t, 0.95, percentile, 0.0001)
		if containsString(filters.TeamIDs, "t-slow") {
			return 2500, true, nil
		}
		return 0, false, nil
	}
	eval := newFakeAlertMetricEvaluator()
	eval.rateLimitRules = []*tables.TableAlertRule{
		{ID: "rl-global", ScopeType: tables.AlertScopeGlobal, Metric: tables.AlertMetricRateLimitRate, Status: tables.AlertStatusEnabled},
		{ID: "rl-team", ScopeType: tables.AlertScopeTeam, ScopeID: "t-bad", Metric: tables.AlertMetricRateLimitRate, Status: tables.AlertStatusEnabled},
	}
	eval.latencyRules = []*tables.TableAlertRule{
		{ID: "lat-slow", ScopeType: tables.AlertScopeTeam, ScopeID: "t-slow", Metric: tables.AlertMetricLatencyP95Ms, Status: tables.AlertStatusEnabled},
		{ID: "lat-none", ScopeType: tables.AlertScopeTeam, ScopeID: "t-fast", Metric: tables.AlertMetricLatencyP95Ms, Status: tables.AlertStatusEnabled},
	}
	job := NewAlertMetricJob(store, logs, eval, nil)
	meta, err := job.Handle(context.Background(), tables.TableSidekiqJob{}, nil)
	require.NoError(t, err)

	assert.InDelta(t, 5.0, eval.observedValues["rl-global"], 0.0001)
	assert.InDelta(t, 25.0, eval.observedValues["rl-team"], 0.0001)
	assert.True(t, eval.observedAvailability["rl-global"])
	assert.True(t, eval.observedAvailability["rl-team"])
	assert.InDelta(t, 2500.0, eval.observedValues["lat-slow"], 0.0001)
	assert.True(t, eval.observedAvailability["lat-slow"])
	assert.False(t, eval.observedAvailability["lat-none"], "no latency rows must be unavailable")

	var counts map[string]int
	require.NoError(t, json.Unmarshal([]byte(meta), &counts))
	assert.Equal(t, 2, counts["rate_limit_rate_matched"])
	assert.Equal(t, 1, counts["latency_p95_matched"])
}

// TestAlertMetricJobSafeDegrade covers missing data sources and bad scopes:
// nil log store skips error_rate, nil evaluator skips both passes, a missing
// model config or zero traffic marks the observation unavailable without
// failing the job.
func TestAlertMetricJobSafeDegrade(t *testing.T) {
	store := &fakeAlertMetricStore{ids: []string{"b1"}, budgets: map[string]*tables.TableBudget{}}

	// nil logs store: spend rate still runs, error_rate is skipped safely.
	eval := newFakeAlertMetricEvaluator()
	job := NewAlertMetricJob(store, nil, eval, nil)
	_, err := job.Handle(context.Background(), tables.TableSidekiqJob{}, nil)
	require.NoError(t, err)
	assert.Equal(t, 0, eval.errorCalls, "nil log store must skip error_rate")

	// nil evaluator: both metric passes are skipped safely.
	job = NewAlertMetricJob(store, &fakeErrorRateLogStore{}, nil, nil)
	_, err = job.Handle(context.Background(), tables.TableSidekiqJob{}, nil)
	require.NoError(t, err)

	// Missing model config -> observer returns an error (skipped by evaluator),
	// unknown scope -> error; zero traffic -> unavailable.
	logs := &fakeErrorRateLogStore{statsFunc: func(filters logstore.SearchFilters) (*logstore.SearchStats, error) {
		zero := int64(0)
		return &logstore.SearchStats{CacheHitRateTotalRequests: &zero}, nil
	}}
	eval = newFakeAlertMetricEvaluator()
	eval.errorRules = []*tables.TableAlertRule{
		{ID: "r-missing-mc", ScopeType: tables.AlertScopeModel, ScopeID: "missing", Status: tables.AlertStatusEnabled},
		{ID: "r-zero", ScopeType: tables.AlertScopeGlobal, Status: tables.AlertStatusEnabled},
	}
	job = NewAlertMetricJob(&fakeAlertMetricStore{ids: []string{}}, logs, eval, nil)
	_, err = job.Handle(context.Background(), tables.TableSidekiqJob{}, nil)
	require.NoError(t, err)
	assert.Error(t, eval.observedErrs["r-missing-mc"])
	assert.False(t, eval.observedAvailability["r-zero"], "zero traffic should be treated as unavailable")
}

// TestAlertMetricJobStoreErrors covers hard store failures.
func TestAlertMetricJobStoreErrors(t *testing.T) {
	if _, err := NewAlertMetricJob(nil, nil, nil, nil).Handle(context.Background(), tables.TableSidekiqJob{}, nil); err == nil {
		t.Fatal("nil store must fail the job")
	}
	job := NewAlertMetricJob(&fakeAlertMetricStore{allErr: errors.New("db down")}, nil, nil, nil)
	if _, err := job.Handle(context.Background(), tables.TableSidekiqJob{}, nil); err == nil {
		t.Fatal("AllBudgetIDs error must fail the job")
	}
}

// TestEnqueueAlertMetricNowReturnsJobID pins the sidekiq registration/enqueue
// contract (durable job id, distinct ids per tick, kind = alert_metric).
func TestEnqueueAlertMetricNowReturnsJobID(t *testing.T) {
	store := newFakeSidekiqStore()
	runner := sidekiq.New(store, bifrost.NewDefaultLogger(schemas.LogLevelError), 1, "")
	t.Cleanup(runner.Shutdown)

	job := NewAlertMetricJob(&fakeAlertMetricStore{}, nil, nil, nil)
	id, err := EnqueueAlertMetricNow(runner, job)
	require.NoError(t, err)
	require.NotEmpty(t, id)
	row, err := store.GetSidekiqJob(context.Background(), id)
	require.NoError(t, err)
	require.NotNil(t, row)
	assert.Equal(t, AlertMetricJobKind, row.Kind)
	assert.Equal(t, tables.SidekiqStatusPending, row.Status)

	second, err := EnqueueAlertMetricNow(runner, job)
	require.NoError(t, err)
	assert.NotEqual(t, id, second)

	if _, err := EnqueueAlertMetricNow(nil, job); err == nil {
		t.Error("nil runner must return an error")
	}
	if _, err := EnqueueAlertMetricNow(runner, nil); err == nil {
		t.Error("nil job must return an error")
	}
}
