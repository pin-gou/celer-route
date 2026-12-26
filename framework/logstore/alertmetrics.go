package logstore

import (
	"context"
	"database/sql"
	"fmt"
	"strconv"
)

// AlertMetricLogExtras is the read-only metric surface the background alert
// metric job needs beyond GetStats. Keeping it a narrow optional interface lets
// older test doubles that only implement GetStats keep compiling while the
// concrete RDB/Hybrid stores satisfy it for rate_limit_rate and latency_p95_ms.
type AlertMetricLogExtras interface {
	GetLatencyPercentile(ctx context.Context, filters SearchFilters, percentile float64) (float64, bool, error)
	CountErrorStatusCode(ctx context.Context, filters SearchFilters, statusCode int) (int64, error)
}

// GetLatencyPercentile returns one latency percentile (0 < percentile < 1)
// over terminal rows matching filters with a non-null latency. It deliberately
// queries the raw logs table instead of GetLatencyHistogram because the
// dashboard bucket fast-path only stores summed latency (p95 would be zero).
// The alert metric job only calls this for the short rolling window.
func (s *RDBLogStore) GetLatencyPercentile(ctx context.Context, filters SearchFilters, percentile float64) (float64, bool, error) {
	if percentile <= 0 || percentile >= 1 {
		return 0, false, fmt.Errorf("latency percentile must be between 0 and 1, got %v", percentile)
	}
	if s == nil || s.db == nil {
		return 0, false, fmt.Errorf("logstore not initialized")
	}
	baseQuery := s.ScopedDB(ctx).Model(&Log{})
	baseQuery = s.applyFilters(baseQuery, filters)
	baseQuery = baseQuery.Where("status IN ?", terminalLogStatuses)
	baseQuery = baseQuery.Where("latency IS NOT NULL")

	dialect := s.db.Dialector.Name()
	switch dialect {
	case "postgres":
		var row struct {
			Value sql.NullFloat64 `gorm:"column:value"`
		}
		selectClause := fmt.Sprintf("percentile_cont(%g) WITHIN GROUP (ORDER BY latency) AS value", percentile)
		if err := baseQuery.Select(selectClause).Scan(&row).Error; err != nil {
			return 0, false, fmt.Errorf("latency percentile: %w", err)
		}
		if !row.Value.Valid {
			return 0, false, nil
		}
		return row.Value.Float64, true, nil
	case "clickhouse":
		var row struct {
			Value sql.NullFloat64 `gorm:"column:value"`
		}
		selectClause := fmt.Sprintf("quantile(%g)(latency) AS value", percentile)
		if err := baseQuery.Select(selectClause).Scan(&row).Error; err != nil {
			return 0, false, fmt.Errorf("latency percentile: %w", err)
		}
		if !row.Value.Valid {
			return 0, false, nil
		}
		return row.Value.Float64, true, nil
	default:
		var latencies []float64
		if err := baseQuery.Order("latency ASC").Pluck("latency", &latencies).Error; err != nil {
			return 0, false, fmt.Errorf("latency percentile: %w", err)
		}
		if len(latencies) == 0 {
			return 0, false, nil
		}
		return computePercentile(latencies, percentile), true, nil
	}
}

// CountErrorStatusCode counts terminal rows matching filters whose serialized
// error_details has status_code == statusCode. Used by the 429/rate-limit rate
// alert metric. Dialect-specific JSON extraction keeps SQLite, PostgreSQL,
// MySQL and ClickHouse consistent without adding a logstore column/index.
func (s *RDBLogStore) CountErrorStatusCode(ctx context.Context, filters SearchFilters, statusCode int) (int64, error) {
	if s == nil || s.db == nil {
		return 0, fmt.Errorf("logstore not initialized")
	}
	if statusCode <= 0 {
		return 0, fmt.Errorf("status code must be positive")
	}
	baseQuery := s.ScopedDB(ctx).Model(&Log{})
	baseQuery = s.applyFilters(baseQuery, filters)
	baseQuery = baseQuery.Where("status IN ?", terminalLogStatuses)

	codeText := strconv.Itoa(statusCode)
	switch s.db.Dialector.Name() {
	case "postgres":
		baseQuery = baseQuery.Where(
			"error_details IS NOT NULL AND error_details <> '' AND (error_details::json->>'status_code') = ?",
			codeText,
		)
	case "clickhouse":
		baseQuery = baseQuery.Where(
			"error_details IS NOT NULL AND error_details != '' AND isValidJSON(error_details) AND JSONExtractString(error_details, 'status_code') = ?",
			codeText,
		)
	case "mysql":
		baseQuery = baseQuery.Where(
			"error_details IS NOT NULL AND error_details <> '' AND JSON_VALID(error_details) AND JSON_UNQUOTE(JSON_EXTRACT(error_details, '$.status_code')) = ?",
			codeText,
		)
	default:
		baseQuery = baseQuery.Where(
			"error_details IS NOT NULL AND error_details <> '' AND json_valid(error_details) AND CAST(json_extract(error_details, '$.status_code') AS TEXT) = ?",
			codeText,
		)
	}
	var count int64
	if err := baseQuery.Count(&count).Error; err != nil {
		return 0, fmt.Errorf("count error status %d: %w", statusCode, err)
	}
	return count, nil
}

// GetLatencyPercentile delegates to the wrapped store when it supports the
// optional alert metric extras.
func (h *HybridLogStore) GetLatencyPercentile(ctx context.Context, filters SearchFilters, percentile float64) (float64, bool, error) {
	type provider interface {
		GetLatencyPercentile(context.Context, SearchFilters, float64) (float64, bool, error)
	}
	p, ok := h.inner.(provider)
	if !ok {
		return 0, false, fmt.Errorf("inner log store does not support latency percentiles")
	}
	return p.GetLatencyPercentile(ctx, filters, percentile)
}

// CountErrorStatusCode delegates to the wrapped store when it supports the
// optional alert metric extras.
func (h *HybridLogStore) CountErrorStatusCode(ctx context.Context, filters SearchFilters, statusCode int) (int64, error) {
	type provider interface {
		CountErrorStatusCode(context.Context, SearchFilters, int) (int64, error)
	}
	p, ok := h.inner.(provider)
	if !ok {
		return 0, fmt.Errorf("inner log store does not support error status-code counts")
	}
	return p.CountErrorStatusCode(ctx, filters, statusCode)
}
