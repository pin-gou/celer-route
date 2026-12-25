package logstore

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func costAllocLog(id, teamID, teamName, provider, model, status string, ts time.Time, prompt, completion, cached, total int, cost float64) *Log {
	return &Log{
		ID:               id,
		Timestamp:        ts,
		Object:           "chat.completion",
		Provider:         provider,
		Model:            model,
		Status:           status,
		TeamID:           optionalString(teamID),
		TeamName:         optionalString(teamName),
		PromptTokens:     prompt,
		CompletionTokens: completion,
		CachedReadTokens: cached,
		TotalTokens:      total,
		Cost:             optionalFloat(cost),
	}
}

func optionalString(v string) *string {
	if v == "" {
		return nil
	}
	return &v
}

func optionalFloat(v float64) *float64 {
	return &v
}

func bucketKey(b CostAllocationBucket) string {
	return b.DimensionID + "|" + b.Provider + "|" + b.Model
}

func TestGetCostAllocationBucketsGroupsAndFilters(t *testing.T) {
	store := newTestSQLiteStore(t)
	ctx := context.Background()
	start := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	end := start.Add(24 * time.Hour)

	logs := []*Log{
		costAllocLog("l1", "team-a", "Team A", "openai", "gpt-4o", "success", start.Add(time.Hour), 1000, 100, 400, 1100, 0.5),
		costAllocLog("l2", "team-a", "Team A", "openai", "gpt-4o", "error", start.Add(2*time.Hour), 300, 30, 0, 330, 0.2),
		costAllocLog("l3", "team-a", "Team A", "openai", "gpt-4o-mini", "success", start.Add(3*time.Hour), 200, 20, 100, 220, 0.1),
		costAllocLog("l4", "team-b", "Team B", "anthropic", "claude", "success", start.Add(4*time.Hour), 500, 50, 0, 550, 1.0),
		// Unassigned team collapses into the synthetic bucket.
		costAllocLog("l5", "", "", "openai", "gpt-4o", "success", start.Add(5*time.Hour), 10, 5, 0, 15, 0.01),
		// Outside the window and processing rows must be excluded.
		costAllocLog("l6", "team-a", "Team A", "openai", "gpt-4o", "success", start.Add(-time.Hour), 999, 999, 0, 1998, 9.0),
		costAllocLog("l7", "team-a", "Team A", "openai", "gpt-4o", "processing", start.Add(6*time.Hour), 777, 77, 0, 854, 7.0),
	}
	for _, l := range logs {
		require.NoError(t, store.Create(ctx, l), "Create(%s)", l.ID)
	}

	window := SearchFilters{StartTime: &start, EndTime: &end}
	res, err := store.GetCostAllocationBuckets(ctx, window, RankingDimensionTeam)
	require.NoError(t, err)
	require.NotNil(t, res)
	assert.Equal(t, RankingDimensionTeam, res.Dimension)

	byKey := make(map[string]CostAllocationBucket)
	for _, b := range res.Buckets {
		byKey[bucketKey(b)] = b
	}
	require.Len(t, byKey, 4)

	teamAGPT4o := byKey["team-a|openai|gpt-4o"]
	assert.Equal(t, "Team A", teamAGPT4o.DimensionName)
	assert.Equal(t, int64(2), teamAGPT4o.Requests)
	assert.Equal(t, int64(1300), teamAGPT4o.PromptTokens)
	assert.Equal(t, int64(130), teamAGPT4o.CompletionTokens)
	assert.Equal(t, int64(400), teamAGPT4o.CachedReadTokens)
	assert.Equal(t, int64(1430), teamAGPT4o.TotalTokens)
	assert.InDelta(t, 0.7, teamAGPT4o.ActualCost, 1e-9)

	teamAMini := byKey["team-a|openai|gpt-4o-mini"]
	assert.Equal(t, int64(1), teamAMini.Requests)
	assert.Equal(t, int64(200), teamAMini.PromptTokens)
	assert.Equal(t, int64(20), teamAMini.CompletionTokens)
	assert.Equal(t, int64(100), teamAMini.CachedReadTokens)
	assert.InDelta(t, 0.1, teamAMini.ActualCost, 1e-9)

	unassigned := byKey["unassigned|openai|gpt-4o"]
	assert.Equal(t, "Unassigned", unassigned.DimensionName)
	assert.Equal(t, int64(1), unassigned.Requests)
	assert.InDelta(t, 0.01, unassigned.ActualCost, 1e-9)

	// Team filter narrows to team-a only.
	teamFilter := window
	teamFilter.TeamIDs = []string{"team-a"}
	filtered, err := store.GetCostAllocationBuckets(ctx, teamFilter, RankingDimensionTeam)
	require.NoError(t, err)
	for _, b := range filtered.Buckets {
		assert.Equal(t, "team-a", b.DimensionID)
	}
	assert.Len(t, filtered.Buckets, 2)
}

func TestGetCostAllocationBucketsProviderDimensionAndRawPath(t *testing.T) {
	store := newTestSQLiteStore(t)
	// Even when the matview path is marked ready, this reader must stay on the
	// raw logs table: mv_logs_hourly has no dimension-name columns and would
	// also round window boundaries.
	store.matViewsReady.Store(true)

	ctx := context.Background()
	start := time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC)
	end := start.Add(24 * time.Hour)
	require.NoError(t, store.Create(ctx, costAllocLog("p1", "", "", "openai", "gpt-4o", "success", start.Add(time.Hour), 100, 10, 0, 110, 0.2)))
	require.NoError(t, store.Create(ctx, costAllocLog("p2", "", "", "openai", "gpt-4o", "success", start.Add(2*time.Hour), 200, 20, 0, 220, 0.3)))
	require.NoError(t, store.Create(ctx, costAllocLog("p3", "", "", "anthropic", "claude", "success", start.Add(3*time.Hour), 300, 30, 0, 330, 0.4)))

	res, err := store.GetCostAllocationBuckets(ctx, SearchFilters{StartTime: &start, EndTime: &end}, RankingDimensionProvider)
	require.NoError(t, err)
	byKey := make(map[string]CostAllocationBucket)
	for _, b := range res.Buckets {
		byKey[bucketKey(b)] = b
	}
	openai := byKey["openai|openai|gpt-4o"]
	assert.Equal(t, "openai", openai.DimensionName)
	assert.Equal(t, int64(2), openai.Requests)
	assert.InDelta(t, 0.5, openai.ActualCost, 1e-9)
	anthropic := byKey["anthropic|anthropic|claude"]
	assert.Equal(t, int64(1), anthropic.Requests)
	assert.Equal(t, "anthropic", anthropic.DimensionName)
}

func TestGetCostAllocationBucketsByTime(t *testing.T) {
	store := newTestSQLiteStore(t)
	ctx := context.Background()
	start := time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC)
	end := start.Add(3 * time.Hour)
	require.NoError(t, store.Create(ctx, costAllocLog("tb1", "team-a", "Team A", "openai", "gpt-4o", "success", start.Add(10*time.Minute), 100, 10, 0, 110, 0.1)))
	require.NoError(t, store.Create(ctx, costAllocLog("tb2", "team-a", "Team A", "openai", "gpt-4o", "success", start.Add(70*time.Minute), 200, 20, 0, 220, 0.2)))

	res, err := store.GetCostAllocationBucketsByTime(ctx, SearchFilters{StartTime: &start, EndTime: &end}, RankingDimensionTeam, 3600)
	require.NoError(t, err)
	require.Len(t, res.Buckets, 2)
	for _, b := range res.Buckets {
		require.NotNil(t, b.BucketTimestamp)
		assert.Equal(t, "team-a", b.DimensionID)
		assert.Equal(t, "openai", b.Provider)
		assert.Equal(t, "gpt-4o", b.Model)
	}
	require.NotEqual(t, res.Buckets[0].BucketTimestamp.Unix(), res.Buckets[1].BucketTimestamp.Unix())

	// Invalid dimension is rejected like GetDimensionRankings.
	if _, err := store.GetCostAllocationBuckets(ctx, SearchFilters{}, RankingDimension("bogus")); err == nil {
		t.Fatal("expected error for invalid dimension")
	}
}
