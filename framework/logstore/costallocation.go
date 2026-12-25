package logstore

import (
	"context"
	"database/sql"
	"fmt"
	"time"
)

// GetCostAllocationBuckets aggregates usage and actual cost by
// (dimension id, provider, model) over the filtered log window. It exists for
// the cost-allocation reports: they need the prompt/completion/cache token
// split and the provider/model pair to re-price each bucket against
// standard_prices, none of which GetDimensionRankings exposes.
//
// This reader intentionally stays on the raw logs table: mv_logs_hourly has no
// *_name columns (so readable dimension names would disappear) and its hourly
// rollup rounds window boundaries, which would make the report's actual total
// disagree with the raw-side totals on the same page. All other aggregate
// readers keep using the matview where eligible.
func (s *RDBLogStore) GetCostAllocationBuckets(ctx context.Context, filters SearchFilters, dimension RankingDimension) (*CostAllocationResult, error) {
	return s.getCostAllocationBuckets(ctx, filters, dimension, 0)
}

// GetCostAllocationBucketsByTime is GetCostAllocationBuckets with each row
// further split by bucketSizeSeconds-wide time buckets for the trend report.
// Every returned bucket carries a non-nil BucketTimestamp.
func (s *RDBLogStore) GetCostAllocationBucketsByTime(ctx context.Context, filters SearchFilters, dimension RankingDimension, bucketSizeSeconds int64) (*CostAllocationResult, error) {
	if bucketSizeSeconds <= 0 {
		bucketSizeSeconds = 3600
	}
	return s.getCostAllocationBuckets(ctx, filters, dimension, bucketSizeSeconds)
}

func (s *RDBLogStore) getCostAllocationBuckets(ctx context.Context, filters SearchFilters, dimension RankingDimension, bucketSizeSeconds int64) (*CostAllocationResult, error) {
	idCol, nameCol, ok := DimensionColumnDef(dimension)
	if !ok {
		return nil, fmt.Errorf("invalid ranking dimension: %s", dimension)
	}

	// Mirror GetDimensionRankings' single-owner attribution: rollup
	// dimensions collapse owner-less traffic into the synthetic "unassigned"
	// bucket so per-dimension spend is additive; the other dimensions simply
	// require a non-empty value.
	bucketed := isBucketedDimension(idCol)
	groupExpr := idCol
	if bucketed {
		groupExpr = bucketedIDExpr(idCol)
	}
	nameExpr := "'' AS dimension_name"
	if nameCol != "" {
		nameExpr = fmt.Sprintf("MAX(%s) AS dimension_name", nameCol)
	}

	bucketSelect := "0 AS bucket_timestamp,"
	groupCols := fmt.Sprintf("%s, provider, model", groupExpr)
	if bucketSizeSeconds > 0 {
		bucketExpr := unixBucketExpr(s.db.Dialector.Name(), bucketSizeSeconds)
		bucketSelect = fmt.Sprintf("%s AS bucket_timestamp,", bucketExpr)
		groupCols = fmt.Sprintf("bucket_timestamp, %s, provider, model", groupExpr)
	}

	query := s.ScopedDB(ctx).Model(&Log{})
	query = s.applyFilters(query, filters)
	query = query.Where("status IN ?", terminalLogStatuses)
	if !bucketed {
		query = query.Where(fmt.Sprintf("%s IS NOT NULL AND %s != ''", idCol, idCol))
	}

	selectClause := fmt.Sprintf(`
		%s
		%s AS dimension_id,
		%s,
		provider,
		model,
		COUNT(*) AS requests,
		COALESCE(SUM(prompt_tokens), 0) AS prompt_tokens,
		COALESCE(SUM(completion_tokens), 0) AS completion_tokens,
		COALESCE(SUM(cached_read_tokens), 0) AS cached_read_tokens,
		COALESCE(SUM(total_tokens), 0) AS total_tokens,
		COALESCE(SUM(cost), 0) AS actual_cost
	`, bucketSelect, groupExpr, nameExpr)

	var results []struct {
		BucketTimestamp  sql.NullInt64   `gorm:"column:bucket_timestamp"`
		DimensionID      string          `gorm:"column:dimension_id"`
		DimensionName    string          `gorm:"column:dimension_name"`
		Provider         string          `gorm:"column:provider"`
		Model            string          `gorm:"column:model"`
		Requests         int64           `gorm:"column:requests"`
		PromptTokens     int64           `gorm:"column:prompt_tokens"`
		CompletionTokens int64           `gorm:"column:completion_tokens"`
		CachedReadTokens int64           `gorm:"column:cached_read_tokens"`
		TotalTokens      int64           `gorm:"column:total_tokens"`
		ActualCost       sql.NullFloat64 `gorm:"column:actual_cost"`
	}
	if err := query.Select(selectClause).Group(groupCols).Find(&results).Error; err != nil {
		return nil, fmt.Errorf("failed to get cost allocation buckets for %s: %w", dimension, err)
	}

	buckets := make([]CostAllocationBucket, 0, len(results))
	for _, r := range results {
		name := r.DimensionName
		if bucketed && r.DimensionID == unassignedDimensionID {
			name = unassignedDimensionName
		}
		bucket := CostAllocationBucket{
			DimensionID:      r.DimensionID,
			DimensionName:    name,
			Provider:         r.Provider,
			Model:            r.Model,
			Requests:         r.Requests,
			PromptTokens:     r.PromptTokens,
			CompletionTokens: r.CompletionTokens,
			CachedReadTokens: r.CachedReadTokens,
			TotalTokens:      r.TotalTokens,
			ActualCost:       r.ActualCost.Float64,
		}
		if bucketSizeSeconds > 0 {
			ts := time.Unix(r.BucketTimestamp.Int64, 0).UTC()
			bucket.BucketTimestamp = &ts
		}
		buckets = append(buckets, bucket)
	}

	return &CostAllocationResult{Buckets: buckets, Dimension: dimension}, nil
}
