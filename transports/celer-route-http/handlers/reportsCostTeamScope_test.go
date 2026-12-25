package handlers

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/pin-gou/celer-route/framework/logstore"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// teamScopeRankingStore is a logstore.LogStore test double that only services
// GetDimensionRankings. Every other method is inherited from the embedded nil
// interface and panics if called — the report handlers under test never reach
// them, so a panic here means production code grew an unexpected dependency on
// the log store.
//
// The double emulates the store's semantics for the one filter under test:
// when filters.TeamIDs is non-empty it returns only the ranking rows whose
// team belongs to that set, dropping "Unassigned" (team-less) traffic exactly
// like the real SQL rollup does. Without the filter it returns every row,
// which is what the pre-fix handler produced.
type teamScopeRankingStore struct {
	logstore.LogStore

	rows         []teamScopeRankingRow
	gotFilters   logstore.SearchFilters
	gotDimension logstore.RankingDimension
}

type teamScopeRankingRow struct {
	userID   string
	userName string
	teamID   string
	requests int64
	cost     float64
}

func (s *teamScopeRankingStore) teamAllowed(filters logstore.SearchFilters, teamID string) bool {
	if len(filters.TeamIDs) == 0 {
		return true
	}
	for _, id := range filters.TeamIDs {
		if id == teamID {
			return true
		}
	}
	return false
}

func (s *teamScopeRankingStore) GetDimensionRankings(_ context.Context, filters logstore.SearchFilters, dimension logstore.RankingDimension) (*logstore.DimensionRankingResult, error) {
	s.gotFilters = filters
	result := &logstore.DimensionRankingResult{Dimension: dimension}
	for _, row := range s.rows {
		if !s.teamAllowed(filters, row.teamID) {
			continue
		}
		result.Rankings = append(result.Rankings, logstore.DimensionRankingWithTrend{
			DimensionRankingEntry: logstore.DimensionRankingEntry{
				ID:            row.userID,
				Name:          row.userName,
				TotalRequests: row.requests,
				TotalCost:     row.cost,
			},
		})
	}
	return result, nil
}

func (s *teamScopeRankingStore) GetCostAllocationBuckets(_ context.Context, filters logstore.SearchFilters, dimension logstore.RankingDimension) (*logstore.CostAllocationResult, error) {
	s.gotFilters = filters
	s.gotDimension = dimension
	result := &logstore.CostAllocationResult{Dimension: dimension}
	for _, row := range s.rows {
		if !s.teamAllowed(filters, row.teamID) {
			continue
		}
		id := row.userID
		name := row.userName
		if dimension == logstore.RankingDimensionTeam {
			id = row.teamID
			name = row.teamID
		}
		if dimension == logstore.RankingDimensionVirtualKey {
			id = "vk-" + row.userID
			name = "VK " + row.userName
		}
		result.Buckets = append(result.Buckets, logstore.CostAllocationBucket{
			DimensionID:   id,
			DimensionName: name,
			Provider:      "openai",
			Model:         "gpt-4o",
			Requests:      row.requests,
			TotalTokens:   row.requests * 10,
			ActualCost:    row.cost,
		})
	}
	return result, nil
}

func (s *teamScopeRankingStore) GetCostAllocationBucketsByTime(ctx context.Context, filters logstore.SearchFilters, dimension logstore.RankingDimension, _ int64) (*logstore.CostAllocationResult, error) {
	return s.GetCostAllocationBuckets(ctx, filters, dimension)
}

// newTeamScopeStore returns a store with one user in team-A, one in team-B and
// one user without a team (the real ranker labels that bucket "Unassigned").
func newTeamScopeStore() *teamScopeRankingStore {
	return &teamScopeRankingStore{rows: []teamScopeRankingRow{
		{userID: "user-a", userName: "Alice", teamID: "team-A", requests: 10, cost: 1.5},
		{userID: "user-b", userName: "Bob", teamID: "team-B", requests: 20, cost: 3.0},
		{userID: "Unassigned", userName: "Unassigned", teamID: "", requests: 5, cost: 0.5},
	}}
}

// costByMemberIDs decodes a cost-by-member response body and returns the row
// ids in order.
func costByMemberIDs(t *testing.T, bodyBytes []byte) []string {
	t.Helper()
	var body struct {
		Rows []map[string]any `json:"rows"`
		Note string           `json:"note"`
	}
	require.NoError(t, json.Unmarshal(bodyBytes, &body), "response body must be valid JSON")
	ids := make([]string, 0, len(body.Rows))
	for _, row := range body.Rows {
		if id, ok := row["id"].(string); ok {
			ids = append(ids, id)
		}
	}
	return ids
}

// TestReportsCostByMemberScopesToTeam pins the regression where the
// cost-by-member endpoint read the {id} path parameter but never forwarded it
// to the log query, so every team's report returned the gateway-wide user
// ranking. Both assertions matter: the query must carry the team filter, and
// the response must not leak other teams' users or the team-less bucket.
func TestReportsCostByMemberScopesToTeam(t *testing.T) {
	store := newTeamScopeStore()
	h := &ReportsCostHandler{logStore: store}
	ctx := newReportsCtx()
	ctx.Request.SetRequestURI("/api/reports/team/team-A/cost-by-member")
	ctx.SetUserValue("id", "team-A")
	ctx.QueryArgs().Set("start_time", "2026-09-01T00:00:00Z")
	ctx.QueryArgs().Set("end_time", "2026-09-30T23:59:59Z")

	h.costByMember(ctx)

	require.Equal(t, http.StatusOK, ctx.Response.StatusCode())
	assert.Equal(t, []string{"team-A"}, store.gotFilters.TeamIDs,
		"the {id} path parameter must be forwarded to the log query as TeamIDs")

	ids := costByMemberIDs(t, ctx.Response.Body())
	assert.Contains(t, ids, "user-a", "team-A's own member must be listed")
	assert.NotContains(t, ids, "user-b", "members of other teams must not leak into the report")
	assert.NotContains(t, ids, "Unassigned", "team-less traffic must not be counted as a team member")
}

// TestReportsCostSummaryStaysGatewayWide guards the other side of the
// dimensionTotals signature change: summary passes nil, so adding the team
// filter must not silently scope the gateway-wide cost summary.
func TestReportsCostSummaryStaysGatewayWide(t *testing.T) {
	store := newTeamScopeStore()
	h := &ReportsCostHandler{logStore: store}
	ctx := newReportsCtx()
	ctx.Request.SetRequestURI("/api/reports/cost/summary")
	ctx.QueryArgs().Set("start_time", "2026-09-01T00:00:00Z")
	ctx.QueryArgs().Set("end_time", "2026-09-30T23:59:59Z")
	ctx.QueryArgs().Set("dimension", "user_id")

	h.summary(ctx)

	require.Equal(t, http.StatusOK, ctx.Response.StatusCode())
	assert.Empty(t, store.gotFilters.TeamIDs,
		"summary is a gateway-wide rollup and must not carry a team filter")
}

// TestReportsCostByVKScopesTeamAndReadsVKDimension pins the Phase 7 fix:
// cost-by-vk must forward the team filter to the log query and read the real
// virtual_key dimension, so the response contains this team's VK rows (not the
// single team rollup row).
func TestReportsCostByVKScopesTeamAndReadsVKDimension(t *testing.T) {
	store := newTeamScopeStore()
	h := &ReportsCostHandler{logStore: store}
	ctx := newReportsCtx()
	ctx.Request.SetRequestURI("/api/reports/team/team-A/cost-by-vk")
	ctx.SetUserValue("id", "team-A")
	ctx.QueryArgs().Set("start_time", "2026-09-01T00:00:00Z")
	ctx.QueryArgs().Set("end_time", "2026-09-30T23:59:59Z")

	h.costByVK(ctx)

	require.Equal(t, http.StatusOK, ctx.Response.StatusCode())
	assert.Equal(t, []string{"team-A"}, store.gotFilters.TeamIDs,
		"cost-by-vk must forward the team filter to the log query")
	assert.Equal(t, logstore.RankingDimensionVirtualKey, store.gotDimension,
		"cost-by-vk must read virtual-key rows")

	ids := costByMemberIDs(t, ctx.Response.Body())
	assert.Contains(t, ids, "vk-user-a", "team-A's VK rows must be listed")
	assert.NotContains(t, ids, "vk-user-b", "other teams' VK rows must not leak")
	assert.NotContains(t, ids, "vk-Unassigned", "team-less traffic must not be listed")
}
