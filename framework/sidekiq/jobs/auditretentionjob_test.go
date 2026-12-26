package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/pin-gou/celer-route/core/schemas"
	"github.com/pin-gou/celer-route/framework/configstore/tables"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type fakeRetentionStore struct {
	mu                sync.Mutex
	auditTimes        []time.Time
	notificationTimes []time.Time
	auditDeleteCalls  int
	notifDeleteCalls  int
	auditLimits       []int
	auditErr          error
	notificationErr   error
}

func (f *fakeRetentionStore) DeleteAuditLogsBefore(_ context.Context, before time.Time, limit int) (int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.auditDeleteCalls++
	f.auditLimits = append(f.auditLimits, limit)
	if f.auditErr != nil {
		return 0, f.auditErr
	}
	return f.deleteOldLocked(&f.auditTimes, before, limit), nil
}

func (f *fakeRetentionStore) DeleteNotificationsBeforeBatch(_ context.Context, before time.Time, limit int) (int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.notifDeleteCalls++
	if f.notificationErr != nil {
		return 0, f.notificationErr
	}
	return f.deleteOldLocked(&f.notificationTimes, before, limit), nil
}

func (f *fakeRetentionStore) deleteOldLocked(times *[]time.Time, before time.Time, limit int) int64 {
	if limit <= 0 {
		limit = 500
	}
	kept := make([]time.Time, 0, len(*times))
	var removed int64
	for _, ts := range *times {
		if ts.Before(before) && removed < int64(limit) {
			removed++
			continue
		}
		kept = append(kept, ts)
	}
	*times = kept
	return removed
}

func TestAuditRetentionJobDisabledHasZeroSideEffects(t *testing.T) {
	store := &fakeRetentionStore{
		auditTimes:        []time.Time{time.Now().Add(-1000 * time.Hour)},
		notificationTimes: []time.Time{time.Now().Add(-1000 * time.Hour)},
	}
	job := NewAuditRetentionJob(store, nil, 0, 0)
	assert.False(t, job.Enabled())
	meta, err := job.Handle(context.Background(), tables.TableSidekiqJob{}, nil)
	require.NoError(t, err)
	assert.Equal(t, 0, store.auditDeleteCalls)
	assert.Equal(t, 0, store.notifDeleteCalls)
	var parsed map[string]any
	require.NoError(t, json.Unmarshal([]byte(meta), &parsed))
	assert.Equal(t, true, parsed["skipped"])
	if _, err := EnqueueAuditRetentionCleanupNow(nil, job); err == nil {
		t.Fatal("enqueue with disabled job/nil runner should fail")
	}
}

func TestAuditRetentionJobDeletesOldRowsInBatchesAndIsIdempotent(t *testing.T) {
	now := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)
	old := now.Add(-40 * 24 * time.Hour)
	recent := now.Add(-5 * 24 * time.Hour)
	store := &fakeRetentionStore{
		auditTimes:        []time.Time{old, old.Add(time.Hour), old.Add(2 * time.Hour), old.Add(3 * time.Hour), old.Add(4 * time.Hour), recent},
		notificationTimes: []time.Time{old, old.Add(time.Hour), recent},
	}
	job := NewAuditRetentionJob(store, nil, 30, 14)
	job.now = func() time.Time { return now }
	job.batchSize = 2
	require.True(t, job.Enabled())

	meta, err := job.Handle(context.Background(), tables.TableSidekiqJob{}, func(string) error { return nil })
	require.NoError(t, err)
	var parsed map[string]any
	require.NoError(t, json.Unmarshal([]byte(meta), &parsed))
	assert.Equal(t, float64(5), parsed["audit_deleted"])
	assert.Equal(t, float64(2), parsed["notifications_deleted"])
	assert.Equal(t, true, parsed["completed"])
	assert.Len(t, store.auditTimes, 1, "recent audit row must survive")
	assert.True(t, store.auditTimes[0].Equal(recent))
	assert.Len(t, store.notificationTimes, 1, "recent notification must survive")
	assert.True(t, store.notificationTimes[0].Equal(recent))
	// 5 old rows at batchSize 2 => 3 batches (2,2,1), then no extra call needed since 1 < batchSize.
	assert.GreaterOrEqual(t, len(store.auditLimits), 3)
	for _, lim := range store.auditLimits {
		assert.Equal(t, 2, lim)
	}

	// Idempotent second run deletes nothing.
	store.auditDeleteCalls = 0
	store.notifDeleteCalls = 0
	meta2, err := job.Handle(context.Background(), tables.TableSidekiqJob{}, nil)
	require.NoError(t, err)
	var parsed2 map[string]any
	require.NoError(t, json.Unmarshal([]byte(meta2), &parsed2))
	assert.Equal(t, float64(0), parsed2["audit_deleted"])
	assert.Equal(t, float64(0), parsed2["notifications_deleted"])
}

func TestAuditRetentionJobFailureLogsWarnAndDoesNotPanic(t *testing.T) {
	now := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)
	store := &fakeRetentionStore{
		auditTimes:        []time.Time{now.Add(-100 * 24 * time.Hour)},
		notificationTimes: []time.Time{now.Add(-100 * 24 * time.Hour)},
		auditErr:          errors.New("audit delete boom"),
	}
	rec := &recordingJobLogger{}
	job := NewAuditRetentionJob(store, rec, 30, 0)
	job.now = func() time.Time { return now }
	meta, err := job.Handle(context.Background(), tables.TableSidekiqJob{}, nil)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "audit delete boom")
	var parsed map[string]any
	require.NoError(t, json.Unmarshal([]byte(meta), &parsed))
	assert.Equal(t, false, parsed["completed"])
	assert.NotEmpty(t, rec.warns)
}

type recordingJobLogger struct {
	warns []string
}

func (l *recordingJobLogger) Debug(string, ...any) {}
func (l *recordingJobLogger) Info(string, ...any)  {}
func (l *recordingJobLogger) Warn(format string, args ...any) {
	l.warns = append(l.warns, format)
}
func (l *recordingJobLogger) Error(string, ...any)                   {}
func (l *recordingJobLogger) Fatal(string, ...any)                   {}
func (l *recordingJobLogger) SetLevel(schemas.LogLevel)              {}
func (l *recordingJobLogger) SetOutputType(schemas.LoggerOutputType) {}
func (l *recordingJobLogger) LogHTTPRequest(schemas.LogLevel, string) schemas.LogEventBuilder {
	return schemas.NoopLogEvent
}
