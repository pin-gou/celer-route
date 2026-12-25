// Package handlers - reports_cost.go implements the Phase 4 team cost
// allocation report endpoints (US12 cache savings card, US13 monthly team
// split, member-level breakdown). Every endpoint follows the same pattern:
// accept time window + dimension, read the log store's cost-allocation
// buckets, then re-price usage through the standard_prices book (applying the
// team_pricing_profiles override when one exists) so the team ledger is
// independent of the actual-side datasheet.
//
// Response compatibility: `cost` keeps its existing meaning (actual cost from
// logs). Additive fields expose the two ledgers explicitly — `cost_standard`
// (standard price book × effective team margin) and `cost_billed` (the team's
// effective bill: standard×margin for standard-mode teams, actual for
// mode=actual profiles or price_mode=actual). Pricing uses the standard price
// row in force at the window end (`effective_from <= end`, exact row then the
// provider's `*` wildcard), mirroring gateway-delta; `pricing_as_of` states
// that cutoff.
//
// team_owner / member scoped responses NEVER include cost_actual or delta —
// those are admin-only reconciliation numbers (see temp/team/03-cost-allocation
// data-model §7). The role of this file is to keep the filtering honest so
// the team view can never leak the gateway's actual cost.
package handlers

import (
	"context"
	"encoding/csv"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/fasthttp/router"
	"github.com/pin-gou/celer-route/core/schemas"
	"github.com/pin-gou/celer-route/framework/configstore/tables"
	"github.com/pin-gou/celer-route/framework/logstore"
	"github.com/pin-gou/celer-route/framework/modelcatalog/datasheet"
	"github.com/pin-gou/celer-route/transports/celer-route-http/lib"
	"github.com/valyala/fasthttp"
)

// CostReportStore is the narrow slice of the config store the cost reports
// need: the active standard_prices row at a point in time and the per-team
// pricing profile override. Both are optional at runtime (nil store → the
// report falls back to actual cost), which keeps the handler unit-testable
// without standing up a full config store.
type CostReportStore interface {
	GetActiveStandardPrice(ctx context.Context, provider, model string, at time.Time) (*tables.TableStandardPrice, error)
	GetTeamPricingProfile(ctx context.Context, teamID string) (*tables.TableTeamPricingProfile, error)
}

// ReportsCostHandler serves the cost-allocation report endpoints. We hold the
// standard-price/profile lookup + log manager; both are optional so the
// handler degrades gracefully when the gateway runs without a log store (in
// which case every endpoint returns an empty page rather than 500).
type ReportsCostHandler struct {
	store    CostReportStore
	logStore logstore.LogStore
}

// NewReportsCostHandler builds the handler. logStore may be nil — handlers
// return empty rows with a clear error rather than 500ing when the gateway
// is configured without log persistence.
func NewReportsCostHandler(store CostReportStore, logStore logstore.LogStore) *ReportsCostHandler {
	return &ReportsCostHandler{store: store, logStore: logStore}
}

// RegisterRoutes mounts the cost-allocation report endpoints. All routes
// are admin-gated via the auth middleware applied at the router level.
func (h *ReportsCostHandler) RegisterRoutes(r *router.Router, middlewares ...schemas.BifrostHTTPMiddleware) {
	r.GET("/api/reports/cost/summary", lib.ChainMiddlewares(h.summary, middlewares...))
	r.GET("/api/reports/cost/export", lib.ChainMiddlewares(h.export, middlewares...))
	r.GET("/api/reports/cost/trend", lib.ChainMiddlewares(h.trend, middlewares...))
	r.GET("/api/reports/cost/details", lib.ChainMiddlewares(h.details, middlewares...))
	r.GET("/api/reports/cost/forecast", lib.ChainMiddlewares(h.forecast, middlewares...))
	r.GET("/api/reports/team/{id}/cost-by-member", lib.ChainMiddlewares(h.costByMember, middlewares...))
	r.GET("/api/reports/team/{id}/cost-by-vk", lib.ChainMiddlewares(h.costByVK, middlewares...))
}

// summaryResponse is the team-facing JSON shape. The total block may carry
// cost_actual / delta when include_actual=true; team rows never do.
type summaryResponse struct {
	Dimension   string           `json:"dimension"`
	Period      map[string]any   `json:"period"`
	PriceMode   string           `json:"price_mode"`
	PricingAsOf string           `json:"pricing_as_of"`
	Currency    string           `json:"currency"`
	Total       map[string]any   `json:"total"`
	Rows        []map[string]any `json:"rows"`
	Note        string           `json:"note,omitempty"`
}

func (h *ReportsCostHandler) summary(ctx *fasthttp.RequestCtx) {
	start, end, ok := parseReportWindow(ctx)
	if !ok {
		return
	}
	dim := logstore.HistogramDimension(string(ctx.QueryArgs().Peek("dimension")))
	rankingDim, ok := rankingFromHistogram(dim)
	if !ok {
		SendError(ctx, fasthttp.StatusBadRequest, fmt.Sprintf("invalid dimension %q; want provider|team_id|customer_id|user_id|virtual_key_id|business_unit_id|app|user_agent", dim))
		return
	}
	includeActual, _ := parseQueryBool(ctx, "include_actual")
	priceMode := parsePriceMode(ctx)
	rows := h.allocationRows(ctx, start, end, rankingDim, nil, "", priceMode)
	h.resolveAllocationNames(ctx, rankingDim, rows)
	total := buildTotal(rows, includeActual)
	perRowActual := dim != "team_id"
	projected := projectRows(rows, includeActual, perRowActual)
	resp := summaryResponse{
		Dimension:   string(dim),
		Period:      map[string]any{"start": start, "end": end},
		PriceMode:   priceMode,
		PricingAsOf: end.UTC().Format(time.RFC3339),
		Currency:    datasheet.PricingCurrency,
		Total:       total,
		Rows:        projected,
	}
	if dim == "team_id" {
		// Team rows intentionally drop cost_actual / delta to keep the team
		// ledger on the standard book; reconciliation numbers live in
		// gateway-delta only.
		for i := range resp.Rows {
			delete(resp.Rows[i], "cost_actual")
			delete(resp.Rows[i], "delta")
		}
	}
	if h.logStore == nil {
		resp.Note = "log store not configured"
	}
	SendJSON(ctx, resp)
}

// export streams the admin cost-allocation summary as CSV using the same
// window / dimension / price_mode calculation as summary. The route is
// admin-gated, so the flat CSV carries the explicit standard, actual, billed
// and delta columns for offline accounting. Team-row sensitive-field trimming
// stays a JSON/team-view concern; this is an admin-only export.
func (h *ReportsCostHandler) export(ctx *fasthttp.RequestCtx) {
	start, end, ok := parseReportWindow(ctx)
	if !ok {
		return
	}
	dim := logstore.HistogramDimension(string(ctx.QueryArgs().Peek("dimension")))
	rankingDim, ok := rankingFromHistogram(dim)
	if !ok {
		SendError(ctx, fasthttp.StatusBadRequest, fmt.Sprintf("invalid dimension %q; want provider|team_id|customer_id|user_id|virtual_key_id|business_unit_id|app|user_agent", dim))
		return
	}
	if h.logStore == nil {
		SendError(ctx, fasthttp.StatusServiceUnavailable, "log store not configured")
		return
	}
	priceMode := parsePriceMode(ctx)
	rows := h.allocationRows(ctx, start, end, rankingDim, nil, "", priceMode)
	h.resolveAllocationNames(ctx, rankingDim, rows)

	var totalRequests, totalTokens int64
	var totalActual, totalStandard, totalBilled float64
	for _, r := range rows {
		totalRequests += r.Requests
		totalTokens += r.Tokens
		totalActual += r.ActualCost
		totalStandard += r.StandardCost
		totalBilled += r.BilledCost
	}

	ctx.Response.Header.Set("Content-Type", "text/csv; charset=utf-8")
	ctx.Response.Header.Set("Content-Disposition",
		fmt.Sprintf("attachment; filename=cost-%s-%s.csv", dim, time.Now().UTC().Format("20060102")))
	w := csv.NewWriter(ctx)
	_ = w.Write([]string{
		"dimension", "dimension_id", "name", "requests", "tokens",
		"cost_standard", "cost_actual", "cost_billed", "delta", "share_pct",
	})
	for _, r := range rows {
		share := 0.0
		if totalActual > 0 {
			share = r.ActualCost / totalActual * 100
		}
		_ = w.Write([]string{
			string(dim),
			r.ID,
			r.Name,
			strconv.FormatInt(r.Requests, 10),
			strconv.FormatInt(r.Tokens, 10),
			strconv.FormatFloat(r.StandardCost, 'f', 10, 64),
			strconv.FormatFloat(r.ActualCost, 'f', 10, 64),
			strconv.FormatFloat(r.BilledCost, 'f', 10, 64),
			strconv.FormatFloat(r.ActualCost-r.StandardCost, 'f', 10, 64),
			strconv.FormatFloat(share, 'f', 4, 64),
		})
	}
	_ = w.Write([]string{
		"total", "", "",
		strconv.FormatInt(totalRequests, 10),
		strconv.FormatInt(totalTokens, 10),
		strconv.FormatFloat(totalStandard, 'f', 10, 64),
		strconv.FormatFloat(totalActual, 'f', 10, 64),
		strconv.FormatFloat(totalBilled, 'f', 10, 64),
		strconv.FormatFloat(totalActual-totalStandard, 'f', 10, 64),
		"",
	})
	w.Flush()
}

func (h *ReportsCostHandler) trend(ctx *fasthttp.RequestCtx) {
	start, end, ok := parseReportWindow(ctx)
	if !ok {
		return
	}
	dim := logstore.HistogramDimension(string(ctx.QueryArgs().Peek("dimension")))
	rankingDim, ok := rankingDimFromHistogram(dim)
	if !ok {
		SendError(ctx, fasthttp.StatusBadRequest, "invalid dimension")
		return
	}
	priceMode := parsePriceMode(ctx)
	pricingAsOf := end.UTC().Format(time.RFC3339)
	if h.logStore == nil {
		SendJSON(ctx, map[string]any{
			"dimension":     dim,
			"period":        map[string]any{"start": start, "end": end},
			"price_mode":    priceMode,
			"pricing_as_of": pricingAsOf,
			"cost_standard": 0.0,
			"cost_billed":   0.0,
			"series":        []any{},
			"currency":      datasheet.PricingCurrency,
		})
		return
	}
	filters := logstore.SearchFilters{StartTime: &start, EndTime: &end}
	bucketSize := calculateBucketSize(&start, &end)
	result, err := h.logStore.GetCostAllocationBucketsByTime(ctx, filters, rankingDim, bucketSize)
	if err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, "trend query failed: "+err.Error())
		return
	}
	pricer := newCostPricer(h.store, ctx, end)

	type trendBucket struct {
		Timestamp    time.Time
		TotalCost    float64
		CostStandard float64
		CostBilled   float64
		ByDimension  map[string]float64
	}
	buckets := make(map[int64]*trendBucket)
	dimSet := make(map[string]struct{})
	var totalStandard, totalBilled float64
	if result != nil {
		for _, b := range result.Buckets {
			if b.BucketTimestamp == nil {
				continue
			}
			ts := b.BucketTimestamp.Unix()
			tb, exists := buckets[ts]
			if !exists {
				tb = &trendBucket{Timestamp: time.Unix(ts, 0).UTC(), ByDimension: make(map[string]float64)}
				buckets[ts] = tb
			}
			profileTeamID := ""
			if dim == logstore.DimensionTeam {
				profileTeamID = b.DimensionID
			}
			std, billed := pricer.charge(b.Provider, b.Model, profileTeamID, priceMode,
				b.PromptTokens, b.CompletionTokens, b.CachedReadTokens, b.ActualCost)
			tb.TotalCost += b.ActualCost
			tb.CostStandard += std
			tb.CostBilled += billed
			tb.ByDimension[b.DimensionID] += b.ActualCost
			totalStandard += std
			totalBilled += billed
			dimSet[b.DimensionID] = struct{}{}
		}
	}

	timestamps := trendBucketTimestamps(start, end, bucketSize)
	seriesBuckets := make([]map[string]any, 0, len(timestamps))
	for _, ts := range timestamps {
		tb, exists := buckets[ts]
		if !exists {
			tb = &trendBucket{Timestamp: time.Unix(ts, 0).UTC(), ByDimension: make(map[string]float64)}
		}
		seriesBuckets = append(seriesBuckets, map[string]any{
			"timestamp":     tb.Timestamp,
			"total_cost":    tb.TotalCost,
			"cost_standard": tb.CostStandard,
			"cost_billed":   tb.CostBilled,
			"by_dimension":  tb.ByDimension,
		})
	}
	dimValues := make([]string, 0, len(dimSet))
	for v := range dimSet {
		dimValues = append(dimValues, v)
	}
	sort.Strings(dimValues)

	SendJSON(ctx, map[string]any{
		"dimension":     dim,
		"period":        map[string]any{"start": start, "end": end},
		"price_mode":    priceMode,
		"pricing_as_of": pricingAsOf,
		"cost_standard": totalStandard,
		"cost_billed":   totalBilled,
		"currency":      datasheet.PricingCurrency,
		"series": map[string]any{
			"buckets":             seriesBuckets,
			"bucket_size_seconds": bucketSize,
			"dimension":           dim,
			"dimension_values":    dimValues,
		},
	})
}

func (h *ReportsCostHandler) details(ctx *fasthttp.RequestCtx) {
	start, end, ok := parseReportWindow(ctx)
	if !ok {
		return
	}
	dim := string(ctx.QueryArgs().Peek("dimension"))
	id := string(ctx.QueryArgs().Peek("dimension_id"))
	limit := 100
	if v, ok := parseQueryInt(ctx, "limit"); ok && v > 0 {
		limit = v
	}
	if limit > 1000 {
		limit = 1000
	}
	offset := 0
	if v, ok := parseQueryInt(ctx, "offset"); ok && v >= 0 {
		offset = v
	}
	priceMode := parsePriceMode(ctx)
	pricingAsOf := end.UTC().Format(time.RFC3339)

	if h.logStore == nil {
		SendJSON(ctx, map[string]any{
			"dimension":     dim,
			"dimension_id":  id,
			"period":        map[string]any{"start": start, "end": end},
			"price_mode":    priceMode,
			"pricing_as_of": pricingAsOf,
			"currency":      datasheet.PricingCurrency,
			"page": map[string]any{
				"rows":  []any{},
				"total": int64(0),
				"limit": limit,
				"note":  "log store not configured",
			},
		})
		return
	}

	// Build filters from the dimension + dimension_id. The dimension
	// maps to a SearchFilters field: team → TeamIDs, user → UserIDs,
	// virtual_key → VirtualKeyIDs, provider → Providers, model → Models.
	// An unrecognized dimension returns an empty page (not a 400) so
	// the UI can render "no data" without erroring.
	filters := logstore.SearchFilters{StartTime: &start, EndTime: &end}
	switch strings.ToLower(dim) {
	case "team":
		if id != "" {
			filters.TeamIDs = []string{id}
		}
	case "user", "member":
		if id != "" {
			filters.UserIDs = []string{id}
		}
	case "virtual_key", "virtual_key_id", "vk":
		if id != "" {
			filters.VirtualKeyIDs = []string{id}
		}
	case "provider":
		if id != "" {
			filters.Providers = []string{id}
		}
	case "model":
		if id != "" {
			filters.Models = []string{id}
		}
	case "app", "apps":
		if id != "" && id != "Other" {
			filters.Apps = []string{id}
		}
	case "user_agent", "user_agents":
		if id != "" && id != "Other" {
			filters.UserAgents = []string{id}
		}
	default:
		// Unknown dimension — return empty page with the filter info
		// so the UI knows what it asked for.
		SendJSON(ctx, map[string]any{
			"dimension":     dim,
			"dimension_id":  id,
			"period":        map[string]any{"start": start, "end": end},
			"price_mode":    priceMode,
			"pricing_as_of": pricingAsOf,
			"currency":      datasheet.PricingCurrency,
			"page": map[string]any{
				"rows":  []any{},
				"total": int64(0),
				"limit": limit,
				"note":  "unsupported dimension: " + dim,
			},
		})
		return
	}

	pagination := logstore.PaginationOptions{Limit: limit, Offset: offset}
	result, err := h.logStore.SearchLogs(ctx, filters, pagination)
	if err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, "details query failed: "+err.Error())
		return
	}

	pricer := newCostPricer(h.store, ctx, end)
	names := newCostNameResolver(h.store, ctx)
	rows := make([]map[string]any, 0, len(result.Logs))
	for i := range result.Logs {
		log := result.Logs[i]
		actual := 0.0
		if log.Cost != nil {
			actual = *log.Cost
		}
		teamID := ""
		if log.TeamID != nil {
			teamID = *log.TeamID
		}
		std, billed := pricer.charge(log.Provider, log.Model, teamID, priceMode,
			int64(log.PromptTokens), int64(log.CompletionTokens), int64(log.CachedReadTokens), actual)
		row := map[string]any{
			"id":                log.ID,
			"timestamp":         log.Timestamp.UTC().Format(time.RFC3339),
			"provider":          log.Provider,
			"model":             log.Model,
			"virtual_key_id":    strOrNil(log.VirtualKeyID),
			"virtual_key_name":  names.virtualKey(log.VirtualKeyName, log.VirtualKeyID),
			"status":            log.Status,
			"prompt_tokens":     log.PromptTokens,
			"completion_tokens": log.CompletionTokens,
			"total_tokens":      log.TotalTokens,
			"cost":              float64OrNil(log.Cost),
			"cost_actual":       actual,
			"cost_standard":     std,
			"cost_billed":       billed,
			"cost_accuracy":     log.CostAccuracy,
			"latency_ms":        float64OrNil(log.Latency),
			"team_id":           strOrNil(log.TeamID),
			"team_name":         names.team(log.TeamName, log.TeamID),
			"user_id":           strOrNil(log.UserID),
			"user_name":         names.user(log.UserName, log.UserID),
			"customer_id":       strOrNil(log.CustomerID),
		}
		rows = append(rows, row)
	}

	SendJSON(ctx, map[string]any{
		"dimension":     dim,
		"dimension_id":  id,
		"period":        map[string]any{"start": start, "end": end},
		"price_mode":    priceMode,
		"pricing_as_of": pricingAsOf,
		"currency":      datasheet.PricingCurrency,
		"page": map[string]any{
			"rows":  rows,
			"total": result.Pagination.TotalCount,
			"limit": limit,
		},
	})
}

func (h *ReportsCostHandler) forecast(ctx *fasthttp.RequestCtx) {
	start, end, ok := parseReportWindow(ctx)
	if !ok {
		return
	}
	priceMode := parsePriceMode(ctx)
	rows := h.allocationRows(ctx, start, end, logstore.RankingDimensionTeam, nil, "", priceMode)
	total := 0.0
	for _, r := range rows {
		total += r.ActualCost
	}
	// This endpoint is a deprecated stub from Phase 4. It used to apply a flat
	// 1.4× multiplier and report a fake low/medium/high risk level; that gave
	// operators a second, unrelated projection next to the budget-snapshot
	// forecast. Phase 7 degrades it explicitly and points callers at the real
	// per-budget projection endpoint instead of inventing a number.
	SendJSON(ctx, map[string]any{
		"period":         map[string]any{"start": start, "end": end},
		"observed_total": total,
		// Keep projected_total in the wire shape for additive compatibility,
		// but echo the observed total instead of inventing a 1.4× forecast.
		"projected_total":     total,
		"deprecated":          true,
		"has_projection":      false,
		"projection_endpoint": "/api/governance/budgets/{id}/projection",
		"risk":                "unknown",
		"currency":            datasheet.PricingCurrency,
		"note":                "cost/forecast is deprecated and no longer simulates spend; use /api/governance/budgets/{id}/projection (or the budget-forecast report) for the snapshot-based projection and risk level",
	})
}

func (h *ReportsCostHandler) costByMember(ctx *fasthttp.RequestCtx) {
	teamID := ctx.UserValue("id").(string)
	if teamID == "" {
		SendError(ctx, fasthttp.StatusBadRequest, "team id is required")
		return
	}
	start, end, ok := parseReportWindow(ctx)
	if !ok {
		return
	}
	priceMode := parsePriceMode(ctx)
	rows := h.allocationRows(ctx, start, end, logstore.RankingDimensionUser, []string{teamID}, teamID, priceMode)
	h.resolveAllocationNames(ctx, logstore.RankingDimensionUser, rows)
	out := make([]map[string]any, 0, len(rows))
	for _, r := range rows {
		out = append(out, allocationRowMap(r))
	}
	SendJSON(ctx, map[string]any{
		"team_id":       teamID,
		"period":        map[string]any{"start": start, "end": end},
		"price_mode":    priceMode,
		"pricing_as_of": end.UTC().Format(time.RFC3339),
		"rows":          out,
		"currency":      datasheet.PricingCurrency,
		"note":          "rows are filtered by user_id and scoped to team_id=" + teamID + " (the team filter is applied to the underlying log query, so members of other teams and unassigned traffic are excluded)",
	})
}

func (h *ReportsCostHandler) costByVK(ctx *fasthttp.RequestCtx) {
	teamID := ctx.UserValue("id").(string)
	if teamID == "" {
		SendError(ctx, fasthttp.StatusBadRequest, "team id is required")
		return
	}
	start, end, ok := parseReportWindow(ctx)
	if !ok {
		return
	}
	priceMode := parsePriceMode(ctx)
	// Read real virtual-key buckets scoped to this team at query time. The
	// old implementation read the gateway-wide team rollup and picked the
	// single team row in memory, which returned the team itself instead of
	// its virtual keys.
	rows := h.allocationRows(ctx, start, end, logstore.RankingDimensionVirtualKey, []string{teamID}, teamID, priceMode)
	h.resolveAllocationNames(ctx, logstore.RankingDimensionVirtualKey, rows)
	out := make([]map[string]any, 0, len(rows))
	for _, r := range rows {
		out = append(out, allocationRowMap(r))
	}
	SendJSON(ctx, map[string]any{
		"team_id":       teamID,
		"period":        map[string]any{"start": start, "end": end},
		"price_mode":    priceMode,
		"pricing_as_of": end.UTC().Format(time.RFC3339),
		"rows":          out,
		"currency":      datasheet.PricingCurrency,
	})
}

// resolveAllocationNames fills a readable display name for grouped rows whose
// log-store bucket did not carry one (member rows in particular have no
// logs.user_name column populated). Safe when the store does not implement the
// optional attribution slice or the lookup fails — the UI falls back to the id.
func (h *ReportsCostHandler) resolveAllocationNames(ctx *fasthttp.RequestCtx, dim logstore.RankingDimension, rows []costAllocationRow) {
	names := newCostNameResolver(h.store, ctx)
	if names == nil {
		return
	}
	for i := range rows {
		if strings.TrimSpace(rows[i].Name) != "" || strings.TrimSpace(rows[i].ID) == "" {
			continue
		}
		id := rows[i].ID
		var resolved any
		switch dim {
		case logstore.RankingDimensionTeam:
			resolved = names.team(nil, &id)
		case logstore.RankingDimensionUser:
			resolved = names.user(nil, &id)
		case logstore.RankingDimensionVirtualKey:
			resolved = names.virtualKey(nil, &id)
		}
		if name, ok := resolved.(string); ok {
			rows[i].Name = name
		}
	}
}

// costAllocationRow is the handler-side rollup of the log store's
// (dimension, provider, model) buckets after re-pricing.
type costAllocationRow struct {
	ID           string
	Name         string
	Requests     int64
	Tokens       int64
	ActualCost   float64
	StandardCost float64
	BilledCost   float64
}

// allocationRows reads the dimension's cost-allocation buckets and re-prices
// each (provider, model) slice through the standard price book at the window
// end, applying the team pricing profile:
//
//   - fixedTeamProfileID is used for team-scoped endpoints (cost-by-member /
//     cost-by-vk) where every row belongs to that one team;
//   - otherwise, for the team dimension, each row uses its own dimension id
//     as the team id (summary/trend/forecast);
//   - other dimensions have no single team owner, so the default
//     standard×1.0 profile applies.
func (h *ReportsCostHandler) allocationRows(
	ctx *fasthttp.RequestCtx,
	start, end time.Time,
	dim logstore.RankingDimension,
	teamIDs []string,
	fixedTeamProfileID string,
	priceMode string,
) []costAllocationRow {
	if h.logStore == nil {
		return []costAllocationRow{}
	}
	filters := logstore.SearchFilters{StartTime: &start, EndTime: &end}
	if len(teamIDs) > 0 {
		filters.TeamIDs = teamIDs
	}
	result, err := h.logStore.GetCostAllocationBuckets(ctx, filters, dim)
	if err != nil || result == nil {
		return []costAllocationRow{}
	}

	pricer := newCostPricer(h.store, ctx, end)
	byID := make(map[string]*costAllocationRow)
	for _, b := range result.Buckets {
		row, exists := byID[b.DimensionID]
		if !exists {
			row = &costAllocationRow{ID: b.DimensionID}
			byID[b.DimensionID] = row
		}
		row.Requests += b.Requests
		row.Tokens += b.TotalTokens
		row.ActualCost += b.ActualCost
		if b.DimensionName != "" && (row.Name == "" || b.DimensionName > row.Name) {
			row.Name = b.DimensionName
		}
		profileTeamID := fixedTeamProfileID
		if profileTeamID == "" && dim == logstore.RankingDimensionTeam {
			profileTeamID = b.DimensionID
		}
		std, billed := pricer.charge(b.Provider, b.Model, profileTeamID, priceMode,
			b.PromptTokens, b.CompletionTokens, b.CachedReadTokens, b.ActualCost)
		row.StandardCost += std
		row.BilledCost += billed
	}

	rows := make([]costAllocationRow, 0, len(byID))
	for _, row := range byID {
		rows = append(rows, *row)
	}
	sort.SliceStable(rows, func(i, j int) bool {
		if rows[i].Requests != rows[j].Requests {
			return rows[i].Requests > rows[j].Requests
		}
		return rows[i].ID < rows[j].ID
	})
	return rows
}

// costPricer resolves and memoizes standard_prices rows and team pricing
// profiles for one report pass. `at` is the window end so every row is priced
// at the rate in force when the report is run (same convention as
// gateway-delta).
type costPricer struct {
	store       CostReportStore
	ctx         context.Context
	at          time.Time
	priceMemo   map[string]*tables.TableStandardPrice
	priceSeen   map[string]bool
	profileMemo map[string]*tables.TableTeamPricingProfile
	profileSeen map[string]bool
}

func newCostPricer(store CostReportStore, ctx context.Context, at time.Time) *costPricer {
	return &costPricer{
		store:       store,
		ctx:         ctx,
		at:          at,
		priceMemo:   make(map[string]*tables.TableStandardPrice),
		priceSeen:   make(map[string]bool),
		profileMemo: make(map[string]*tables.TableTeamPricingProfile),
		profileSeen: make(map[string]bool),
	}
}

// lookupPrice reads one active price-book row (memoized, including misses).
func (p *costPricer) lookupPrice(provider, model string) *tables.TableStandardPrice {
	if p == nil || p.store == nil || provider == "" || model == "" {
		return nil
	}
	key := provider + "\x00" + model
	if p.priceSeen[key] {
		return p.priceMemo[key]
	}
	row, err := p.store.GetActiveStandardPrice(p.ctx, provider, model, p.at)
	if err != nil {
		row = nil
	}
	p.priceSeen[key] = true
	p.priceMemo[key] = row
	return row
}

// activePrice resolves the exact (provider, model) row first, then the
// provider's `*` default row.
func (p *costPricer) activePrice(provider, model string) *tables.TableStandardPrice {
	row := p.lookupPrice(provider, model)
	if row == nil {
		row = p.lookupPrice(provider, standardPriceWildcardModel)
	}
	return row
}

// profile returns the team's pricing profile or nil (default standard×1.0).
func (p *costPricer) profile(teamID string) *tables.TableTeamPricingProfile {
	if p == nil || p.store == nil || teamID == "" {
		return nil
	}
	if p.profileSeen[teamID] {
		return p.profileMemo[teamID]
	}
	row, err := p.store.GetTeamPricingProfile(p.ctx, teamID)
	if err != nil {
		row = nil
	}
	p.profileSeen[teamID] = true
	p.profileMemo[teamID] = row
	return row
}

// charge returns (cost_standard, cost_billed) for one usage slice.
func (p *costPricer) charge(
	provider, model, teamID, priceMode string,
	promptTokens, completionTokens, cachedReadTokens int64,
	actual float64,
) (standard, billed float64) {
	price := p.activePrice(provider, model)
	profile := p.profile(teamID)
	usage := &schemas.BifrostLLMUsage{
		PromptTokens:     int(promptTokens),
		CompletionTokens: int(completionTokens),
		TotalTokens:      int(promptTokens + completionTokens),
	}
	if cachedReadTokens > 0 {
		usage.PromptTokensDetails = &schemas.ChatPromptTokensDetails{
			CachedReadTokens: int(cachedReadTokens),
		}
	}
	standard = datasheet.StandardCostWithFallback(price, usage, actual) * datasheet.EffectiveMargin(profile)
	billed = datasheet.TeamCharge(price, usage, profile, actual)
	if priceMode == "actual" {
		billed = actual
	}
	return standard, billed
}

func allocationRowMap(r costAllocationRow) map[string]any {
	return map[string]any{
		"id":            r.ID,
		"name":          r.Name,
		"requests":      r.Requests,
		"tokens":        r.Tokens,
		"cost":          r.ActualCost,
		"cost_standard": r.StandardCost,
		"cost_billed":   r.BilledCost,
	}
}

func buildTotal(rows []costAllocationRow, includeActual bool) map[string]any {
	var totalActual, totalStandard, totalBilled float64
	for _, r := range rows {
		totalActual += r.ActualCost
		totalStandard += r.StandardCost
		totalBilled += r.BilledCost
	}
	out := map[string]any{
		"cost":          totalActual,
		"cost_standard": totalStandard,
		"cost_billed":   totalBilled,
	}
	if includeActual {
		out["cost_actual"] = totalActual
		out["delta"] = totalActual - totalStandard
	}
	return out
}

// strOrNil dereferences a *string for JSON serialization; nil pointer → nil
// (omitted by encoding/json when the map value is nil).
func strOrNil(s *string) any {
	if s == nil {
		return nil
	}
	return *s
}

// float64OrNil dereferences a *float64 for JSON serialization.
func float64OrNil(f *float64) any {
	if f == nil {
		return nil
	}
	return *f
}

func projectRows(rows []costAllocationRow, includeActual, perRowActual bool) []map[string]any {
	out := make([]map[string]any, 0, len(rows))
	totalCost := 0.0
	for _, r := range rows {
		totalCost += r.ActualCost
	}
	for _, r := range rows {
		row := allocationRowMap(r)
		if includeActual && perRowActual {
			row["cost_actual"] = r.ActualCost
			row["delta"] = r.ActualCost - r.StandardCost
		}
		if totalCost > 0 {
			row["share_pct"] = r.ActualCost / totalCost * 100
		}
		out = append(out, row)
	}
	return out
}

// parsePriceMode reads price_mode; anything other than "actual" resolves to
// the default "standard" billing mode.
func parsePriceMode(ctx *fasthttp.RequestCtx) string {
	if string(ctx.QueryArgs().Peek("price_mode")) == "actual" {
		return "actual"
	}
	return "standard"
}

// trendBucketTimestamps mirrors logstore.generateBucketTimestamps so the
// trend series includes zero-filled buckets across the full window.
func trendBucketTimestamps(start, end time.Time, bucketSizeSeconds int64) []int64 {
	if bucketSizeSeconds <= 0 {
		return nil
	}
	startUnix := start.Unix()
	endUnix := end.Unix()
	alignedStart := (startUnix / bucketSizeSeconds) * bucketSizeSeconds
	var timestamps []int64
	for ts := alignedStart; ts <= endUnix; ts += bucketSizeSeconds {
		timestamps = append(timestamps, ts)
	}
	return timestamps
}

// costAttributionStore is the optional slice of the config store used to turn
// log attribution ids into readable names. ConfigStore implements it; test
// fakes may not, in which case the resolver degrades to nil-safe no-ops.
type costAttributionStore interface {
	GetTeam(ctx context.Context, id string) (*tables.TableTeam, error)
	GetUserByID(ctx context.Context, id string) (*tables.TableUser, error)
	GetVirtualKey(ctx context.Context, id string) (*tables.TableVirtualKey, error)
}

// costNameResolver memoizes per-request name lookups for the distinct team /
// user / virtual-key ids referenced by a cost details page.
type costNameResolver struct {
	store costAttributionStore
	ctx   context.Context

	teams    map[string]string
	users    map[string]string
	vks      map[string]string
	teamSeen map[string]bool
	userSeen map[string]bool
	vkSeen   map[string]bool
}

func newCostNameResolver(store CostReportStore, ctx context.Context) *costNameResolver {
	attr, ok := store.(costAttributionStore)
	if !ok || attr == nil {
		return nil
	}
	return &costNameResolver{
		store:    attr,
		ctx:      ctx,
		teams:    make(map[string]string),
		users:    make(map[string]string),
		vks:      make(map[string]string),
		teamSeen: make(map[string]bool),
		userSeen: make(map[string]bool),
		vkSeen:   make(map[string]bool),
	}
}

func (r *costNameResolver) team(known, id *string) any {
	if known != nil && strings.TrimSpace(*known) != "" {
		return *known
	}
	if r == nil || id == nil || strings.TrimSpace(*id) == "" {
		return nil
	}
	key := *id
	if !r.teamSeen[key] {
		r.teamSeen[key] = true
		if row, err := r.store.GetTeam(r.ctx, key); err == nil && row != nil {
			r.teams[key] = row.Name
		}
	}
	return nilIfEmpty(r.teams[key])
}

func (r *costNameResolver) user(known, id *string) any {
	if known != nil && strings.TrimSpace(*known) != "" {
		return *known
	}
	if r == nil || id == nil || strings.TrimSpace(*id) == "" {
		return nil
	}
	key := *id
	if !r.userSeen[key] {
		r.userSeen[key] = true
		if row, err := r.store.GetUserByID(r.ctx, key); err == nil && row != nil {
			name := row.DisplayName
			if strings.TrimSpace(name) == "" {
				name = row.Email
			}
			r.users[key] = name
		}
	}
	return nilIfEmpty(r.users[key])
}

func (r *costNameResolver) virtualKey(known, id *string) any {
	if known != nil && strings.TrimSpace(*known) != "" {
		return *known
	}
	if r == nil || id == nil || strings.TrimSpace(*id) == "" {
		return nil
	}
	key := *id
	if !r.vkSeen[key] {
		r.vkSeen[key] = true
		if row, err := r.store.GetVirtualKey(r.ctx, key); err == nil && row != nil {
			r.vks[key] = row.Name
		}
	}
	return nilIfEmpty(r.vks[key])
}

func nilIfEmpty(s string) any {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	return s
}

// rankingFromHistogram maps the report-style histogram dimension string
// ("team_id") to the underlying ranking dimension ("team") the log store
// uses. Returns false when the dimension isn't supported. Provider and
// virtual-key dimensions map to their real grouping columns (never a
// fallback to app).
func rankingFromHistogram(dim logstore.HistogramDimension) (logstore.RankingDimension, bool) {
	switch dim {
	case logstore.DimensionProvider:
		return logstore.RankingDimensionProvider, true
	case logstore.DimensionTeam:
		return logstore.RankingDimensionTeam, true
	case logstore.DimensionCustomer:
		return logstore.RankingDimensionCustomer, true
	case logstore.DimensionUser:
		return logstore.RankingDimensionUser, true
	case logstore.HistogramDimension("virtual_key_id"), logstore.HistogramDimension("virtual_key"), logstore.HistogramDimension("vk"):
		return logstore.RankingDimensionVirtualKey, true
	case logstore.DimensionBusinessUnit:
		return logstore.RankingDimensionBusinessUnit, true
	case logstore.DimensionApp:
		return logstore.RankingDimensionApp, true
	case logstore.DimensionUserAgent:
		return logstore.RankingDimensionUserAgent, true
	}
	return "", false
}

// rankingDimFromHistogram keeps the named helper for trend/readers that group
// by the dimension itself; the mapping is identical to rankingFromHistogram.
func rankingDimFromHistogram(dim logstore.HistogramDimension) (logstore.RankingDimension, bool) {
	return rankingFromHistogram(dim)
}

// parseReportWindow reads start_time / end_time from query params (with
// additive start / end aliases) and falls back to a 30-day window when both
// bounds are missing. start_time / end_time always win when both are present.
// Returns false and writes a 400 when either value is malformed.
func parseReportWindow(ctx *fasthttp.RequestCtx) (time.Time, time.Time, bool) {
	now := time.Now().UTC()
	start, hasStart, valid := lookupQueryTime(ctx, "start_time", "start")
	if !valid {
		return time.Time{}, time.Time{}, false
	}
	end, hasEnd, valid := lookupQueryTime(ctx, "end_time", "end")
	if !valid {
		return time.Time{}, time.Time{}, false
	}
	switch {
	case hasStart && hasEnd:
		// both provided; keep them
	case hasStart && !hasEnd:
		end = now
	case !hasStart && hasEnd:
		start = end.Add(-30 * 24 * time.Hour)
	default:
		end = now
		start = now.Add(-30 * 24 * time.Hour)
	}
	if !start.Before(end) {
		SendError(ctx, fasthttp.StatusBadRequest, "start_time must be before end_time")
		return time.Time{}, time.Time{}, false
	}
	return start.UTC(), end.UTC(), true
}

// lookupQueryTime parses primary first, falling back to alias only when the
// primary param is absent. A malformed supplied value writes a 400 and marks
// the result invalid so callers stop instead of silently using a default.
func lookupQueryTime(ctx *fasthttp.RequestCtx, primary, alias string) (time.Time, bool, bool) {
	name := primary
	raw := strings.TrimSpace(string(ctx.QueryArgs().Peek(name)))
	if raw == "" {
		name = alias
		raw = strings.TrimSpace(string(ctx.QueryArgs().Peek(name)))
	}
	if raw == "" {
		return time.Time{}, false, true
	}
	if t, err := time.Parse(time.RFC3339, raw); err == nil {
		return t, true, true
	}
	if t, err := time.Parse("2006-01-02", raw); err == nil {
		return t, true, true
	}
	SendError(ctx, fasthttp.StatusBadRequest, "invalid "+name+" (RFC3339 or YYYY-MM-DD expected)")
	return time.Time{}, false, false
}

func parseQueryTime(ctx *fasthttp.RequestCtx, name string) (time.Time, bool) {
	raw := strings.TrimSpace(string(ctx.QueryArgs().Peek(name)))
	if raw == "" {
		return time.Time{}, false
	}
	if t, err := time.Parse(time.RFC3339, raw); err == nil {
		return t, true
	}
	if t, err := time.Parse("2006-01-02", raw); err == nil {
		return t, true
	}
	SendError(ctx, fasthttp.StatusBadRequest, "invalid "+name+" (RFC3339 or YYYY-MM-DD expected)")
	return time.Time{}, false
}

func parseQueryBool(ctx *fasthttp.RequestCtx, name string) (bool, bool) {
	raw := strings.ToLower(strings.TrimSpace(string(ctx.QueryArgs().Peek(name))))
	switch raw {
	case "":
		return false, false
	case "1", "true", "yes", "y":
		return true, true
	case "0", "false", "no", "n":
		return false, true
	}
	return false, false
}
