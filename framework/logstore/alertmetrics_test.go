package logstore

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newAlertMetricsTestStore(t *testing.T) *RDBLogStore {
	t.Helper()
	store := newErrorPatternsStore(t)
	// Close the shared in-memory DB after this test to avoid leaking state
	// across repeated test names.
	if sqlDB, err := store.db.DB(); err == nil {
		t.Cleanup(func() { _ = sqlDB.Close() })
	}
	return store
}

func TestCountErrorStatusCodeAndLatencyPercentile(t *testing.T) {
	store := newAlertMetricsTestStore(t)
	ctx := context.Background()
	now := time.Now().UTC()
	start := now.Add(-5 * time.Minute)

	l1, l2, l3, l4 := 100.0, 200.0, 300.0, 400.0
	seed := []*Log{
		{ID: "am-ok-1", Timestamp: now.Add(-4 * time.Minute), Status: "success", TeamID: ptrStr("t1"), Latency: &l1},
		{ID: "am-ok-2", Timestamp: now.Add(-3 * time.Minute), Status: "success", TeamID: ptrStr("t1"), Latency: &l2},
		{ID: "am-ok-3", Timestamp: now.Add(-2 * time.Minute), Status: "success", TeamID: ptrStr("t1"), Latency: &l3},
		{ID: "am-429", Timestamp: now.Add(-1 * time.Minute), Status: "error", TeamID: ptrStr("t1"), Latency: &l4,
			ErrorDetails: `{"status_code":429,"error":{"type":"rate_limit_error","message":"too many"}}`},
		{ID: "am-500", Timestamp: now.Add(-90 * time.Second), Status: "error", TeamID: ptrStr("t1"),
			ErrorDetails: `{"status_code":500,"error":{"type":"server_error","message":"boom"}}`},
		{ID: "am-429-other", Timestamp: now.Add(-30 * time.Second), Status: "error", TeamID: ptrStr("t2"),
			ErrorDetails: `{"status_code":429,"error":{"type":"rate_limit_error","message":"too many"}}`},
		{ID: "am-old", Timestamp: now.Add(-30 * time.Minute), Status: "error", TeamID: ptrStr("t1"),
			ErrorDetails: `{"status_code":429,"error":{"type":"rate_limit_error","message":"old"}}`},
	}
	for _, entry := range seed {
		require.NoError(t, store.db.Omit(stripPayloadOmitColumns...).Create(entry).Error)
	}

	filters := SearchFilters{StartTime: &start, EndTime: &now, TeamIDs: []string{"t1"}}
	n, err := store.CountErrorStatusCode(ctx, filters, 429)
	require.NoError(t, err)
	assert.EqualValues(t, 1, n, "only t1 + in-window 429 row counts")
	allFilters := SearchFilters{StartTime: &start, EndTime: &now}
	n, err = store.CountErrorStatusCode(ctx, allFilters, 429)
	require.NoError(t, err)
	assert.EqualValues(t, 2, n, "t2 row is inside the window without the team filter; old row is out of window")

	p95, ok, err := store.GetLatencyPercentile(ctx, filters, 0.95)
	require.NoError(t, err)
	require.True(t, ok)
	// Latencies in t1 window: 100, 200, 300, 400 (the 429 error row has 400;
	// the 500 row has no latency) => p95 = 385.
	assert.InDelta(t, 385.0, p95, 0.01)

	_, ok, err = store.GetLatencyPercentile(ctx, SearchFilters{TeamIDs: []string{"missing"}}, 0.95)
	require.NoError(t, err)
	assert.False(t, ok)
}
