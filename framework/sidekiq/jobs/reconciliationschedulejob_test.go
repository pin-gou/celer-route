package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pin-gou/celer-route/framework/configstore"
	"github.com/pin-gou/celer-route/framework/configstore/tables"
	"github.com/pin-gou/celer-route/framework/logstore"
	"github.com/pin-gou/celer-route/framework/reconciliation"
	"github.com/pin-gou/celer-route/framework/sidekiq"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type fakeRichUsageClient struct {
	mu        sync.Mutex
	providers []string
	results   map[string]*reconciliation.Result
	errs      map[string]error
	calls     map[string]int
}

func (f *fakeRichUsageClient) FetchUsage(_ context.Context, provider string, _, _ time.Time) (*reconciliation.Result, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.calls == nil {
		f.calls = map[string]int{}
	}
	f.calls[provider]++
	if err := f.errs[provider]; err != nil {
		return nil, err
	}
	res := f.results[provider]
	if res == nil {
		return &reconciliation.Result{Provider: provider, Currency: "USD"}, nil
	}
	return res, nil
}

func (f *fakeRichUsageClient) SupportsProvider(provider string) bool {
	for _, p := range f.providers {
		if p == provider {
			return true
		}
	}
	return false
}

func (f *fakeRichUsageClient) EnabledProviders() []string {
	return append([]string(nil), f.providers...)
}

func (f *fakeRichUsageClient) callCount(provider string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls[provider]
}

func newReconciliationSQLiteStore(t *testing.T) configstore.ConfigStore {
	t.Helper()
	store, err := configstore.NewConfigStore(context.Background(), &configstore.Config{
		Enabled: true,
		Type:    configstore.ConfigStoreTypeSQLite,
		Config:  &configstore.SQLiteConfig{Path: filepath.Join(t.TempDir(), "config.db")},
	}, noopJobLogger{})
	require.NoError(t, err)
	t.Cleanup(func() { _ = store.Close(context.Background()) })
	return store
}

func TestReconciliationScheduleDisabledDoesNothing(t *testing.T) {
	store := newReconciliationSQLiteStore(t)
	client := &fakeRichUsageClient{providers: []string{reconciliation.ProviderOpenAI}}
	job := NewReconciliationScheduleJob(store, &fakeLogStore{}, client, reconciliation.ScheduleConfig{Enabled: false}, noopJobLogger{})
	meta, err := job.Handle(context.Background(), tables.TableSidekiqJob{}, nil)
	require.NoError(t, err)
	var out map[string]any
	require.NoError(t, json.Unmarshal([]byte(meta), &out))
	assert.Equal(t, false, out["enabled"])
	assert.Equal(t, "schedule_disabled", out["skipped"])
	assert.Equal(t, 0, client.callCount(reconciliation.ProviderOpenAI))
	rows, _, err := store.ListReconciliations(context.Background(), configstore.ReconciliationQueryParams{})
	require.NoError(t, err)
	assert.Empty(t, rows)
}

func TestReconciliationSchedulePreviousMonthPartialFailureIdempotentAudit(t *testing.T) {
	store := newReconciliationSQLiteStore(t)
	const secret = "SENTINEL_ANTHROPIC_ADMIN_KEY"
	client := &fakeRichUsageClient{
		providers: []string{reconciliation.ProviderAnthropic, reconciliation.ProviderOpenAI},
		results: map[string]*reconciliation.Result{
			reconciliation.ProviderOpenAI: {
				Provider:     reconciliation.ProviderOpenAI,
				Currency:     "USD",
				TotalCostUSD: 12,
				Records: []reconciliation.UsageRecord{
					{Model: "gpt-4o", ProviderRequests: 10, ProviderTokens: 1200, ProviderCost: 12},
				},
				Summary: "provider=openai currency=USD records=1 total_usd=12.000000",
			},
		},
		errs: map[string]error{
			reconciliation.ProviderAnthropic: errors.New("Authorization: Bearer " + secret + " rejected (status 401)"),
		},
	}
	logStore := &fakeLogStore{
		rankings: []logstore.ModelRankingWithTrend{
			{ModelRankingEntry: logstore.ModelRankingEntry{Model: "gpt-4o", TotalRequests: 10, TotalTokens: 1000, TotalCost: 10}},
		},
	}
	sched := reconciliation.ScheduleConfig{Enabled: true, Period: reconciliation.SchedulePeriodPreviousMonth, IntervalSeconds: 3600}
	job := NewReconciliationScheduleJob(store, logStore, client, sched, noopJobLogger{})
	// January 15, 2027 => previous complete UTC month = Dec 2026.
	now := time.Date(2027, 1, 15, 12, 0, 0, 0, time.UTC)
	job.SetNow(func() time.Time { return now })

	meta, err := job.Handle(context.Background(), tables.TableSidekiqJob{}, nil)
	require.NoError(t, err)
	var out map[string]any
	require.NoError(t, json.Unmarshal([]byte(meta), &out))
	assert.Equal(t, true, out["partial_success"])
	assert.Equal(t, "partial", out["status"])
	assert.Equal(t, float64(1), out["succeeded"])
	assert.Equal(t, float64(1), out["failed"])
	assert.Equal(t, float64(0), out["skipped"])
	assert.Equal(t, 1, client.callCount(reconciliation.ProviderOpenAI))
	assert.Equal(t, 1, client.callCount(reconciliation.ProviderAnthropic))
	assert.NotContains(t, meta, secret)

	start := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	end := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	openaiRows, _, err := store.ListReconciliations(context.Background(), configstore.ReconciliationQueryParams{Provider: "openai"})
	require.NoError(t, err)
	require.Len(t, openaiRows, 1)
	assert.Equal(t, tables.ReconciliationStatusMatched, openaiRows[0].Status)
	assert.Equal(t, start, openaiRows[0].PeriodStart.UTC())
	assert.Equal(t, end, openaiRows[0].PeriodEnd.UTC())
	assert.InDelta(t, 10, openaiRows[0].GatewayCost, 1e-9)
	assert.InDelta(t, 12, openaiRows[0].ProviderCost, 1e-9)
	assert.InDelta(t, 2, openaiRows[0].Delta, 1e-9)
	openaiID := openaiRows[0].ID

	anthropicRows, _, err := store.ListReconciliations(context.Background(), configstore.ReconciliationQueryParams{Provider: "anthropic"})
	require.NoError(t, err)
	require.Len(t, anthropicRows, 1)
	assert.Equal(t, tables.ReconciliationStatusError, anthropicRows[0].Status)
	require.NotNil(t, anthropicRows[0].Notes)
	assert.Contains(t, *anthropicRows[0].Notes, "usage API request failed")
	assert.NotContains(t, *anthropicRows[0].Notes, secret)
	anthropicID := anthropicRows[0].ID

	// System actor audit rows exist with no credential/raw bill leak.
	audits, _, err := store.ListAuditLogs(context.Background(), configstore.AuditLogQueryParams{Action: "reconciliation.schedule_run"})
	require.NoError(t, err)
	require.Len(t, audits, 2)
	for _, row := range audits {
		assert.Equal(t, tables.AuditActorTypeSystem, row.ActorType)
		assert.Equal(t, "system", row.ActorID)
		assert.Equal(t, "billing_reconciliation", row.TargetType)
		joined := row.Summary
		if row.AfterJSON != nil {
			joined += *row.AfterJSON
		}
		if row.BeforeJSON != nil {
			joined += *row.BeforeJSON
		}
		assert.NotContains(t, joined, secret)
		assert.NotContains(t, strings.ToLower(joined), "bearer")
	}

	// Idempotent rerun: matched openai batch is skipped without another API
	// call or duplicate batch; failed anthropic batch is reused in place.
	meta2, err := job.Handle(context.Background(), tables.TableSidekiqJob{}, nil)
	require.NoError(t, err)
	var out2 map[string]any
	require.NoError(t, json.Unmarshal([]byte(meta2), &out2))
	assert.Equal(t, float64(0), out2["succeeded"])
	assert.Equal(t, float64(1), out2["skipped"])
	assert.Equal(t, float64(1), out2["failed"])
	assert.Equal(t, true, out2["partial_success"])
	assert.Equal(t, 1, client.callCount(reconciliation.ProviderOpenAI))
	assert.Equal(t, 2, client.callCount(reconciliation.ProviderAnthropic))

	openaiRows2, _, err := store.ListReconciliations(context.Background(), configstore.ReconciliationQueryParams{Provider: "openai"})
	require.NoError(t, err)
	require.Len(t, openaiRows2, 1)
	assert.Equal(t, openaiID, openaiRows2[0].ID)
	anthropicRows2, _, err := store.ListReconciliations(context.Background(), configstore.ReconciliationQueryParams{Provider: "anthropic"})
	require.NoError(t, err)
	require.Len(t, anthropicRows2, 1)
	assert.Equal(t, anthropicID, anthropicRows2[0].ID)

	// Audit count grows by one per provider attempt (4 total).
	audits2, _, err := store.ListAuditLogs(context.Background(), configstore.AuditLogQueryParams{Action: "reconciliation.schedule_run"})
	require.NoError(t, err)
	assert.Len(t, audits2, 4)
}

func TestReconciliationScheduleMultiNodeDedupeAndPartition(t *testing.T) {
	store := newReconciliationSQLiteStore(t)
	client := &fakeRichUsageClient{providers: []string{reconciliation.ProviderOpenAI}}
	sched := reconciliation.ScheduleConfig{Enabled: true, Period: reconciliation.SchedulePeriodPreviousMonth, IntervalSeconds: 3600}
	job := NewReconciliationScheduleJob(store, &fakeLogStore{}, client, sched, noopJobLogger{})

	runnerA := sidekiq.New(store, noopJobLogger{}, 1, "node-a")
	runnerB := sidekiq.New(store, noopJobLogger{}, 1, "node-b")
	t.Cleanup(func() {
		runnerA.Shutdown()
		runnerB.Shutdown()
	})
	start, end := PreviousMonthPeriod(time.Date(2027, 1, 15, 0, 0, 0, 0, time.UTC))
	idA, err := EnqueueReconciliationScheduleNow(context.Background(), runnerA, job, start, end)
	require.NoError(t, err)
	idB, err := EnqueueReconciliationScheduleNow(context.Background(), runnerB, job, start, end)
	require.Error(t, err, "second node enqueue for the same period must be deduped by deterministic job id")
	assert.Equal(t, idA, idB)
	row, err := store.GetSidekiqJob(context.Background(), idA)
	require.NoError(t, err)
	require.NotNil(t, row)
	assert.Equal(t, ReconciliationScheduleJobKind, row.Kind)
	assert.Equal(t, ReconciliationSchedulePartitionKey, row.PartitioningKey)
	assert.Equal(t, "reconciliation-schedule-2026-12", idA)
}

func TestReconciliationScheduleNoProvidersNoOp(t *testing.T) {
	store := newReconciliationSQLiteStore(t)
	client := &fakeRichUsageClient{providers: nil}
	job := NewReconciliationScheduleJob(store, &fakeLogStore{}, client, reconciliation.ScheduleConfig{Enabled: true, IntervalSeconds: 3600, Period: reconciliation.SchedulePeriodPreviousMonth}, noopJobLogger{})
	meta, err := job.Handle(context.Background(), tables.TableSidekiqJob{}, nil)
	require.NoError(t, err)
	var out map[string]any
	require.NoError(t, json.Unmarshal([]byte(meta), &out))
	assert.Equal(t, "no_enabled_providers", out["skipped"])
}

func TestReconciliationRunWithRichClientReusesPendingAndSkipsMatched(t *testing.T) {
	store := newReconciliationSQLiteStore(t)
	logStore := &fakeLogStore{
		rankings: []logstore.ModelRankingWithTrend{
			{ModelRankingEntry: logstore.ModelRankingEntry{Model: "gpt-4o", TotalRequests: 10, TotalTokens: 1000, TotalCost: 10}},
		},
	}
	// Seed a degraded pending batch (gateway captured, no provider side).
	start := time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)
	end := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	pending := &tables.TableBillingReconciliation{
		Provider: "openai", PeriodStart: start, PeriodEnd: end,
		Source: tables.ReconciliationSourceUsageAPI, Status: tables.ReconciliationStatusPending,
		GatewayCost: 10, Delta: -10,
	}
	items := []tables.TableBillingReconItem{{Model: "gpt-4o", GatewayRequests: 10, GatewayTokens: 1000, GatewayCost: 10}}
	require.NoError(t, store.CreateReconciliation(context.Background(), pending, items))

	client := &fakeRichUsageClient{
		providers: []string{reconciliation.ProviderOpenAI},
		results: map[string]*reconciliation.Result{
			reconciliation.ProviderOpenAI: {
				Provider: "openai", Currency: "USD", TotalCostUSD: 12,
				Records: []reconciliation.UsageRecord{{Model: "gpt-4o", ProviderRequests: 10, ProviderTokens: 1200, ProviderCost: 12}},
			},
		},
	}
	metaJSON, err := RunReconciliationNowWithUsage(context.Background(), store, logStore, nil, client, "openai", start, end)
	require.NoError(t, err)
	var meta map[string]any
	require.NoError(t, json.Unmarshal([]byte(metaJSON), &meta))
	assert.Equal(t, pending.ID, meta["id"])
	assert.Equal(t, tables.ReconciliationStatusMatched, meta["status"])
	assert.Equal(t, true, meta["reused"])
	assert.Equal(t, 1, client.callCount("openai"))

	rows, _, err := store.ListReconciliations(context.Background(), configstore.ReconciliationQueryParams{Provider: "openai"})
	require.NoError(t, err)
	require.Len(t, rows, 1, "run must complete the pending batch in place, not mint a duplicate")
	assert.Equal(t, pending.ID, rows[0].ID)
	assert.InDelta(t, 12, rows[0].ProviderCost, 1e-9)
	assert.InDelta(t, 10, rows[0].GatewayCost, 1e-9)
	assert.InDelta(t, 2, rows[0].Delta, 1e-9)

	// Rerun: existing matched batch is skipped without calling the client.
	metaJSON, err = RunReconciliationNowWithUsage(context.Background(), store, logStore, nil, client, "openai", start, end)
	require.NoError(t, err)
	var meta2 map[string]any
	require.NoError(t, json.Unmarshal([]byte(metaJSON), &meta2))
	assert.Equal(t, true, meta2["skipped"])
	assert.Equal(t, 1, client.callCount("openai"))
	rows, _, err = store.ListReconciliations(context.Background(), configstore.ReconciliationQueryParams{Provider: "openai"})
	require.NoError(t, err)
	require.Len(t, rows, 1)
}

func TestReconciliationRunRichClientErrorWritesReusableErrorBatch(t *testing.T) {
	store := newReconciliationSQLiteStore(t)
	const secret = "SENTINEL_OPENAI_ADMIN_KEY"
	logStore := &fakeLogStore{
		rankings: []logstore.ModelRankingWithTrend{
			{ModelRankingEntry: logstore.ModelRankingEntry{Model: "gpt-4o", TotalRequests: 5, TotalTokens: 500, TotalCost: 4}},
		},
	}
	client := &fakeRichUsageClient{
		providers: []string{reconciliation.ProviderOpenAI},
		errs:      map[string]error{reconciliation.ProviderOpenAI: errors.New("usage API failed; api_key=" + secret)},
	}
	start := time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)
	end := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	metaJSON, err := RunReconciliationNowWithUsage(context.Background(), store, logStore, nil, client, "openai", start, end)
	require.NoError(t, err)
	var meta map[string]any
	require.NoError(t, json.Unmarshal([]byte(metaJSON), &meta))
	assert.Equal(t, tables.ReconciliationStatusError, meta["status"])
	assert.Equal(t, true, meta["requires_invoice"])
	assert.NotContains(t, metaJSON, secret)
	rows, _, err := store.ListReconciliations(context.Background(), configstore.ReconciliationQueryParams{Provider: "openai"})
	require.NoError(t, err)
	require.Len(t, rows, 1)
	assert.Equal(t, tables.ReconciliationStatusError, rows[0].Status)
	assert.InDelta(t, 4, rows[0].GatewayCost, 1e-9)
	assert.InDelta(t, -4, rows[0].Delta, 1e-9)
	require.NotNil(t, rows[0].Notes)
	assert.NotContains(t, *rows[0].Notes, secret)
	// Reusable by invoice/manual fallback.
	reusable, err := store.FindReusableReconciliation(context.Background(), "openai", start, end)
	require.NoError(t, err)
	require.NotNil(t, reusable)
	assert.Equal(t, rows[0].ID, reusable.ID)
}
