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
	"github.com/pin-gou/celer-route/framework/sidekiq"
)

// fakeBudgetSnapshotStore is a tiny in-memory BudgetSnapshotStore that lets
// the sampler tests assert on persisted rows and inject per-budget failures.
type fakeBudgetSnapshotStore struct {
	ids          []string
	budgets      map[string]*tables.TableBudget
	getBudgetErr map[string]error
	createErr    map[string]error
	allErr       error

	created []tables.TableBudgetSnapshot
}

func (f *fakeBudgetSnapshotStore) AllBudgetIDs(context.Context) ([]string, error) {
	if f.allErr != nil {
		return nil, f.allErr
	}
	return append([]string(nil), f.ids...), nil
}

func (f *fakeBudgetSnapshotStore) GetBudgetByID(_ context.Context, id string) (*tables.TableBudget, error) {
	if err := f.getBudgetErr[id]; err != nil {
		return nil, err
	}
	if b, ok := f.budgets[id]; ok {
		copy := *b
		return &copy, nil
	}
	return nil, errors.New("budget not found")
}

func (f *fakeBudgetSnapshotStore) CreateBudgetSnapshot(_ context.Context, snap *tables.TableBudgetSnapshot) error {
	if err := f.createErr[snap.BudgetID]; err != nil {
		return err
	}
	f.created = append(f.created, *snap)
	return nil
}

// TestBudgetSnapshotJobSamplesAllBudgets pins the happy path: one snapshot
// per budget with the live usage/max copied over and the reset-window
// metadata stamped so the projection can filter by current window later.
func TestBudgetSnapshotJobSamplesAllBudgets(t *testing.T) {
	now := time.Now().UTC()
	lastReset := now.Add(-3 * time.Hour)
	createdAt := now.Add(-30 * time.Hour)
	store := &fakeBudgetSnapshotStore{
		ids: []string{"b1", "b2"},
		budgets: map[string]*tables.TableBudget{
			"b1": {ID: "b1", MaxLimit: 100, CurrentUsage: 25, ResetDuration: "1d", LastReset: lastReset, CreatedAt: createdAt},
			"b2": {ID: "b2", MaxLimit: 50, CurrentUsage: 10, ResetDuration: "1d", LastReset: lastReset, CreatedAt: createdAt},
		},
	}
	job := NewBudgetSnapshotJob(store)
	meta, err := job.Handle(context.Background(), tables.TableSidekiqJob{}, nil)
	if err != nil {
		t.Fatalf("Handle returned error: %v", err)
	}
	if len(store.created) != 2 {
		t.Fatalf("created %d snapshots, want 2", len(store.created))
	}
	byBudget := map[string]tables.TableBudgetSnapshot{}
	for _, snap := range store.created {
		byBudget[snap.BudgetID] = snap
	}
	b1 := byBudget["b1"]
	if b1.UsedAmount != 25 || b1.MaxAmount != 100 {
		t.Errorf("b1 amounts = %v/%v, want 25/100", b1.UsedAmount, b1.MaxAmount)
	}
	if b1.StartedAt == nil || !b1.StartedAt.Equal(lastReset) {
		t.Errorf("b1 StartedAt = %v, want %v", b1.StartedAt, lastReset)
	}
	if b1.WindowStart == nil || b1.WindowStart.IsZero() {
		t.Error("b1 WindowStart must be stamped")
	}
	if b1.SampledAt.IsZero() {
		t.Error("b1 SampledAt must be stamped")
	}

	var counts map[string]int
	if err := json.Unmarshal([]byte(meta), &counts); err != nil {
		t.Fatalf("metadata is not valid json: %v (%s)", err, meta)
	}
	if counts["sampled_budgets"] != 2 || counts["total_budgets"] != 2 {
		t.Errorf("metadata counts = %v, want sampled=2 total=2", counts)
	}
}

// TestBudgetSnapshotJobSkipsIndividualFailures pins the failure isolation:
// a budget that cannot be loaded or whose snapshot write fails must not
// abort the tick for the remaining budgets.
func TestBudgetSnapshotJobSkipsIndividualFailures(t *testing.T) {
	now := time.Now().UTC()
	store := &fakeBudgetSnapshotStore{
		ids: []string{"b1", "b2", "b3"},
		budgets: map[string]*tables.TableBudget{
			"b1": {ID: "b1", MaxLimit: 100, ResetDuration: "1d", LastReset: now.Add(-time.Hour)},
			"b2": {ID: "b2", MaxLimit: 100, ResetDuration: "1d", LastReset: now.Add(-time.Hour)},
			"b3": {ID: "b3", MaxLimit: 100, CurrentUsage: 7, ResetDuration: "1d", LastReset: now.Add(-time.Hour)},
		},
		getBudgetErr: map[string]error{"b1": errors.New("load boom")},
		createErr:    map[string]error{"b2": errors.New("write boom")},
	}
	job := NewBudgetSnapshotJob(store)
	meta, err := job.Handle(context.Background(), tables.TableSidekiqJob{}, nil)
	if err != nil {
		t.Fatalf("Handle returned error: %v", err)
	}
	if len(store.created) != 1 || store.created[0].BudgetID != "b3" {
		t.Fatalf("created = %+v, want only b3", store.created)
	}
	var counts map[string]int
	if err := json.Unmarshal([]byte(meta), &counts); err != nil {
		t.Fatalf("metadata is not valid json: %v (%s)", err, meta)
	}
	if counts["sampled_budgets"] != 1 || counts["total_budgets"] != 3 {
		t.Errorf("metadata counts = %v, want sampled=1 total=3", counts)
	}
}

// TestBudgetSnapshotJobErrors covers the store-level failure paths: a nil
// store and AllBudgetIDs failure both fail the job with a clear error.
func TestBudgetSnapshotJobErrors(t *testing.T) {
	if _, err := NewBudgetSnapshotJob(nil).Handle(context.Background(), tables.TableSidekiqJob{}, nil); err == nil {
		t.Error("nil store must fail the job")
	}
	job := NewBudgetSnapshotJob(&fakeBudgetSnapshotStore{allErr: errors.New("db down")})
	if _, err := job.Handle(context.Background(), tables.TableSidekiqJob{}, nil); err == nil {
		t.Error("AllBudgetIDs error must fail the job")
	}
}

// fakeSidekiqStore is the minimal sidekiq.Store fake needed to enqueue a job
// without spawning a claimable run (ClaimSidekiqJob always returns false).
type fakeSidekiqStore struct {
	mu   sync.Mutex
	jobs map[string]tables.TableSidekiqJob
}

func newFakeSidekiqStore() *fakeSidekiqStore {
	return &fakeSidekiqStore{jobs: map[string]tables.TableSidekiqJob{}}
}

func (f *fakeSidekiqStore) CreateSidekiqJob(_ context.Context, job *tables.TableSidekiqJob) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.jobs[job.ID] = *job
	return nil
}

func (f *fakeSidekiqStore) GetSidekiqJob(_ context.Context, id string) (*tables.TableSidekiqJob, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	job, ok := f.jobs[id]
	if !ok {
		return nil, nil
	}
	return &job, nil
}

func (f *fakeSidekiqStore) ClaimSidekiqJob(context.Context, string, string, time.Time) (bool, error) {
	return false, nil
}

func (f *fakeSidekiqStore) ClaimPartitionedSidekiqJob(context.Context, string, string, time.Time, string, time.Time) (bool, error) {
	return false, nil
}

func (f *fakeSidekiqStore) HeartbeatSidekiqJob(context.Context, string, string) (bool, error) {
	return false, nil
}

func (f *fakeSidekiqStore) UpdateSidekiqJobProgress(context.Context, string, string, string) error {
	return nil
}

func (f *fakeSidekiqStore) CompleteSidekiqJob(context.Context, string, string, string) error {
	return nil
}

func (f *fakeSidekiqStore) FailSidekiqJob(context.Context, string, string, string, string) error {
	return nil
}

func (f *fakeSidekiqStore) CancelSidekiqJob(context.Context, string) (bool, error) {
	return false, nil
}

func (f *fakeSidekiqStore) FinalizeCancelledSidekiqJob(context.Context, string, string, string) error {
	return nil
}

func (f *fakeSidekiqStore) ListClaimableSidekiqJobs(context.Context, time.Time) ([]tables.TableSidekiqJob, error) {
	return nil, nil
}

// TestEnqueueBudgetSnapshotNowReturnsJobID pins the K8/R6 contract: the
// enqueue helper must return the durable sidekiq job id so the HTTP handler
// can hand it back to the UI for polling, and repeated triggers must mint
// distinct ids.
func TestEnqueueBudgetSnapshotNowReturnsJobID(t *testing.T) {
	store := newFakeSidekiqStore()
	runner := sidekiq.New(store, bifrost.NewDefaultLogger(schemas.LogLevelError), 1, "")
	t.Cleanup(runner.Shutdown)

	id, err := EnqueueBudgetSnapshotNow(runner, &fakeBudgetSnapshotStore{})
	if err != nil {
		t.Fatalf("enqueue: %v", err)
	}
	if id == "" {
		t.Fatal("enqueue must return a non-empty job id")
	}
	job, err := store.GetSidekiqJob(context.Background(), id)
	if err != nil {
		t.Fatalf("get job: %v", err)
	}
	if job == nil {
		t.Fatalf("job %s was not persisted", id)
	}
	if job.Kind != "budget_snapshot" {
		t.Errorf("job kind = %q, want budget_snapshot", job.Kind)
	}
	if job.Status != tables.SidekiqStatusPending {
		t.Errorf("job status = %q, want pending", job.Status)
	}

	second, err := EnqueueBudgetSnapshotNow(runner, &fakeBudgetSnapshotStore{})
	if err != nil {
		t.Fatalf("second enqueue: %v", err)
	}
	if second == id {
		t.Errorf("repeated enqueue reused job id %s", id)
	}

	if _, err := EnqueueBudgetSnapshotNow(nil, &fakeBudgetSnapshotStore{}); err == nil {
		t.Error("nil runner must return an error")
	}
}
