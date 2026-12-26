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
	"github.com/pin-gou/celer-route/framework/configstore"
	"github.com/pin-gou/celer-route/framework/configstore/tables"
	"github.com/pin-gou/celer-route/framework/logstore"
	"github.com/pin-gou/celer-route/framework/modelcatalog/datasheet"
	"github.com/pin-gou/celer-route/transports/celer-route-http/lib"
	"github.com/valyala/fasthttp"
)

// Team-scoped read-only billing endpoints (P4a):
//
//	GET /api/member/teams/{team_id}/billing/summary
//	GET /api/member/teams/{team_id}/billing/trend
//	GET /api/member/teams/{team_id}/billing/details
//	GET /api/member/teams/{team_id}/billing/by-member
//	GET /api/member/teams/{team_id}/billing/by-vk
//	GET /api/member/teams/{team_id}/billing/by-provider
//	GET /api/member/teams/{team_id}/billing/by-model
//	GET /api/member/teams/{team_id}/billing/forecast
//	GET /api/member/teams/{team_id}/billing/statement
//	GET /api/member/teams/{team_id}/billing/statement.csv
//
// Every endpoint runs behind the same D1/D2 team-workspace gate as the rest of
// /api/member/teams/{team_id}/... (only member sessions; active owner/admin
// allowed; ordinary members 403; non-members/cross-team/unknown team folded to
// 404). The team id comes ONLY from the already-authorized path resolution —
// query/body team_id is never consulted — and every log query receives
// SearchFilters.TeamIDs = [access.teamID] so isolation is enforced in SQL, not
// by filtering results in memory. Pricing reuses the admin cost report's
// standard_prices + team_pricing_profiles pricer so the ledger stays on the
// same formula. No payload fields or provider-key metadata are ever mapped into
// a response or CSV cell.

// memberBillingLogStore is the narrow slice of logstore.LogStore the team
// billing endpoints need. The concrete logstore satisfies it; tests can use a
// fake that implements only these methods.
type memberBillingLogStore interface {
	SearchLogs(ctx context.Context, filters logstore.SearchFilters, pagination logstore.PaginationOptions) (*logstore.SearchResult, error)
	GetCostAllocationBuckets(ctx context.Context, filters logstore.SearchFilters, dimension logstore.RankingDimension) (*logstore.CostAllocationResult, error)
	GetCostAllocationBucketsByTime(ctx context.Context, filters logstore.SearchFilters, dimension logstore.RankingDimension, bucketSizeSeconds int64) (*logstore.CostAllocationResult, error)
}

func (h *TeamWorkspaceHandler) memberBillingLogs() (memberBillingLogStore, bool) {
	if h.logStore == nil {
		return nil, false
	}
	logs, ok := h.logStore.(memberBillingLogStore)
	return logs, ok
}

type teamBillingPricing struct {
	mode       string
	margin     float64
	configured bool
}

func (p teamBillingPricing) profileView(teamID string) map[string]any {
	return map[string]any{
		"team_id":           teamID,
		"mode":              p.mode,
		"margin_multiplier": p.margin,
		"configured":        p.configured,
	}
}

// resolveTeamBillingPricing reads the team's pricing profile (read-only). A
// missing profile means standard price book × 1.0, mirroring the admin report.
func resolveTeamBillingPricing(ctx context.Context, store configstore.ConfigStore, teamID string) (teamBillingPricing, error) {
	out := teamBillingPricing{mode: tables.TeamPricingModeStandard, margin: 1.0}
	if store == nil {
		return out, nil
	}
	profile, err := store.GetTeamPricingProfile(ctx, teamID)
	if err != nil {
		return out, err
	}
	if profile == nil {
		return out, nil
	}
	out.configured = true
	if profile.Mode != "" {
		out.mode = profile.Mode
	}
	if profile.MarginMultiplier >= 1.0 {
		out.margin = profile.MarginMultiplier
	}
	return out, nil
}

func teamBillingBasis() map[string]any {
	return map[string]any{
		"currency":          datasheet.PricingCurrency,
		"budget_deduction":  "actual",
		"team_billing":      "standard_price_book_x_pricing_profile_margin",
		"delta":             "cost_actual - cost_standard",
		"pricing_cutoff":    "window end (standard_prices.effective_from <= end)",
		"period_timezone":   "UTC",
		"fallback_no_price": "actual cost (priced with the team profile margin for standard-mode teams)",
	}
}

type teamPricedBucket struct {
	bucket   logstore.CostAllocationBucket
	standard float64
	billed   float64
	unpriced bool
}

// priceTeamBuckets runs the team-scoped cost-allocation query and re-prices
// every bucket through the shared costPricer. The TeamIDs filter is always
// supplied by the caller-derived team id and cannot be influenced by query
// parameters.
func priceTeamBuckets(
	ctx context.Context,
	logs memberBillingLogStore,
	store CostReportStore,
	teamID string,
	start, end time.Time,
	dim logstore.RankingDimension,
) ([]teamPricedBucket, error) {
	filters := logstore.SearchFilters{
		TeamIDs:   []string{teamID},
		StartTime: &start,
		EndTime:   &end,
	}
	result, err := logs.GetCostAllocationBuckets(ctx, filters, dim)
	if err != nil {
		return nil, err
	}
	if result == nil {
		return nil, nil
	}
	pricer := newCostPricer(store, ctx, end)
	out := make([]teamPricedBucket, 0, len(result.Buckets))
	for _, b := range result.Buckets {
		price := pricer.activePrice(b.Provider, b.Model)
		std, billed := pricer.charge(b.Provider, b.Model, teamID, tables.TeamPricingModeStandard,
			b.PromptTokens, b.CompletionTokens, b.CachedReadTokens, b.ActualCost)
		out = append(out, teamPricedBucket{
			bucket:   b,
			standard: std,
			billed:   billed,
			unpriced: price == nil,
		})
	}
	return out, nil
}

type teamBillingAggRow struct {
	ID               string
	Name             string
	Provider         string
	Model            string
	Requests         int64
	Tokens           int64
	PromptTokens     int64
	CompletionTokens int64
	Actual           float64
	Standard         float64
	Billed           float64
	UnpricedRequests int64
}

type teamBillingKey struct {
	ID       string
	Name     string
	Provider string
	Model    string
}

func aggregateTeamPricedBuckets(
	priced []teamPricedBucket,
	keyFn func(b logstore.CostAllocationBucket) teamBillingKey,
) ([]teamBillingAggRow, float64, int64) {
	byKey := make(map[string]*teamBillingAggRow)
	var totalActual float64
	var totalUnpriced int64
	for _, p := range priced {
		k := keyFn(p.bucket)
		key := k.ID + "\x00" + k.Provider + "\x00" + k.Model
		row, exists := byKey[key]
		if !exists {
			row = &teamBillingAggRow{
				ID:       k.ID,
				Name:     k.Name,
				Provider: k.Provider,
				Model:    k.Model,
			}
			byKey[key] = row
		}
		if row.Name == "" && k.Name != "" {
			row.Name = k.Name
		}
		row.Requests += p.bucket.Requests
		row.Tokens += p.bucket.TotalTokens
		row.PromptTokens += p.bucket.PromptTokens
		row.CompletionTokens += p.bucket.CompletionTokens
		row.Actual += p.bucket.ActualCost
		row.Standard += p.standard
		row.Billed += p.billed
		if p.unpriced {
			row.UnpricedRequests += p.bucket.Requests
			totalUnpriced += p.bucket.Requests
		}
		totalActual += p.bucket.ActualCost
	}
	rows := make([]teamBillingAggRow, 0, len(byKey))
	for _, row := range byKey {
		rows = append(rows, *row)
	}
	sort.SliceStable(rows, func(i, j int) bool {
		if rows[i].Requests != rows[j].Requests {
			return rows[i].Requests > rows[j].Requests
		}
		if rows[i].ID != rows[j].ID {
			return rows[i].ID < rows[j].ID
		}
		return rows[i].Provider+"\x00"+rows[i].Model < rows[j].Provider+"\x00"+rows[j].Model
	})
	return rows, totalActual, totalUnpriced
}

func resolveTeamBillingRowNames(ctx context.Context, store configstore.ConfigStore, dim logstore.RankingDimension, rows []teamBillingAggRow) {
	if len(rows) == 0 || store == nil {
		return
	}
	names := newCostNameResolver(store, ctx)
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
		case logstore.RankingDimensionUser:
			resolved = names.user(nil, &id)
		case logstore.RankingDimensionVirtualKey:
			resolved = names.virtualKey(nil, &id)
		case logstore.RankingDimensionTeam:
			resolved = names.team(nil, &id)
		}
		if name, ok := resolved.(string); ok {
			rows[i].Name = name
		} else if rows[i].Name == "" {
			rows[i].Name = rows[i].ID
		}
	}
}

func teamBillingRowJSON(r teamBillingAggRow, totalActual float64, kind string) map[string]any {
	share := 0.0
	if totalActual > 0 {
		share = r.Actual / totalActual * 100
	}
	row := map[string]any{
		"id":                r.ID,
		"name":              r.Name,
		"requests":          r.Requests,
		"tokens":            r.Tokens,
		"prompt_tokens":     r.PromptTokens,
		"completion_tokens": r.CompletionTokens,
		"cost":              r.Actual,
		"cost_standard":     r.Standard,
		"cost_billed":       r.Billed,
		"cost_actual":       r.Actual,
		"delta":             r.Actual - r.Standard,
		"share_pct":         share,
	}
	switch kind {
	case "member":
		row["user_id"] = r.ID
	case "vk":
		row["virtual_key_id"] = r.ID
	}
	if r.Provider != "" {
		row["provider"] = r.Provider
	}
	if r.Model != "" {
		row["model"] = r.Model
	}
	if r.UnpricedRequests > 0 {
		row["unpriced_requests"] = r.UnpricedRequests
	}
	return row
}

func teamBillingRowsJSON(rows []teamBillingAggRow, totalActual float64, kind string) []map[string]any {
	out := make([]map[string]any, 0, len(rows))
	for _, r := range rows {
		out = append(out, teamBillingRowJSON(r, totalActual, kind))
	}
	return out
}

func teamBillingTotalsMap(priced []teamPricedBucket) (map[string]any, int64) {
	var requests, tokens, promptTokens, completionTokens int64
	var actual, standard, billed float64
	var unpriced int64
	for _, p := range priced {
		requests += p.bucket.Requests
		tokens += p.bucket.TotalTokens
		promptTokens += p.bucket.PromptTokens
		completionTokens += p.bucket.CompletionTokens
		actual += p.bucket.ActualCost
		standard += p.standard
		billed += p.billed
		if p.unpriced {
			unpriced += p.bucket.Requests
		}
	}
	total := map[string]any{
		"requests":          requests,
		"tokens":            tokens,
		"prompt_tokens":     promptTokens,
		"completion_tokens": completionTokens,
		"cost":              actual,
		"cost_standard":     standard,
		"cost_billed":       billed,
		"cost_actual":       actual,
		"delta":             actual - standard,
	}
	return total, unpriced
}

// RegisterTeamBillingRoutes mounts the team-scoped billing endpoints. It is
// called from TeamWorkspaceHandler.RegisterRoutes so the same member auth
// middleware wraps every route.
func (h *TeamWorkspaceHandler) registerTeamBillingRoutes(r *router.Router, memberMW ...schemas.BifrostHTTPMiddleware) {
	r.GET("/api/member/teams/{team_id}/billing/summary", lib.ChainMiddlewares(h.billingSummary, memberMW...))
	r.GET("/api/member/teams/{team_id}/billing/trend", lib.ChainMiddlewares(h.billingTrend, memberMW...))
	r.GET("/api/member/teams/{team_id}/billing/details", lib.ChainMiddlewares(h.billingDetails, memberMW...))
	r.GET("/api/member/teams/{team_id}/billing/by-member", lib.ChainMiddlewares(h.billingByMember, memberMW...))
	r.GET("/api/member/teams/{team_id}/billing/by-vk", lib.ChainMiddlewares(h.billingByVK, memberMW...))
	r.GET("/api/member/teams/{team_id}/billing/by-provider", lib.ChainMiddlewares(h.billingByProvider, memberMW...))
	r.GET("/api/member/teams/{team_id}/billing/by-model", lib.ChainMiddlewares(h.billingByModel, memberMW...))
	r.GET("/api/member/teams/{team_id}/billing/forecast", lib.ChainMiddlewares(h.billingForecast, memberMW...))
	r.GET("/api/member/teams/{team_id}/billing/statement", lib.ChainMiddlewares(h.billingStatement, memberMW...))
	r.GET("/api/member/teams/{team_id}/billing/statement.csv", lib.ChainMiddlewares(h.billingStatementCSV, memberMW...))
}

func teamBillingPeriod(start, end time.Time) map[string]any {
	return map[string]any{
		"start": start.UTC().Format(time.RFC3339),
		"end":   end.UTC().Format(time.RFC3339),
	}
}

func (h *TeamWorkspaceHandler) billingSummary(ctx *fasthttp.RequestCtx) {
	access, ok := h.resolveTeamWorkspaceAccess(ctx)
	if !ok {
		return
	}
	if !requireTeamManager(ctx, access) {
		return
	}
	start, end, ok := parseReportWindow(ctx)
	if !ok {
		return
	}
	pricing, err := resolveTeamBillingPricing(ctx, h.store, access.teamID)
	if err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to load team pricing profile: %v", err))
		return
	}
	pricingAsOf := end.UTC().Format(time.RFC3339)
	base := map[string]any{
		"team_id":             access.teamID,
		"team_name":           access.team.Name,
		"period":              teamBillingPeriod(start, end),
		"currency":            datasheet.PricingCurrency,
		"price_mode":          pricing.mode,
		"pricing_as_of":       pricingAsOf,
		"pricing_profile":     pricing.profileView(access.teamID),
		"billing_basis":       teamBillingBasis(),
		"standard_price_book": true,
	}
	logs, logsOK := h.memberBillingLogs()
	if !logsOK {
		base["available"] = false
		base["total"] = map[string]any{
			"requests": 0, "tokens": 0, "prompt_tokens": 0, "completion_tokens": 0,
			"cost": 0.0, "cost_standard": 0.0, "cost_billed": 0.0, "cost_actual": 0.0, "delta": 0.0,
		}
		base["unpriced_requests"] = int64(0)
		base["standard_price_fallback"] = false
		base["note"] = "log store not configured"
		SendJSON(ctx, base)
		return
	}
	priced, err := priceTeamBuckets(ctx, logs, h.store, access.teamID, start, end, logstore.RankingDimensionTeam)
	if err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, "billing summary query failed: "+err.Error())
		return
	}
	total, unpriced := teamBillingTotalsMap(priced)
	base["available"] = true
	base["total"] = total
	base["unpriced_requests"] = unpriced
	base["standard_price_fallback"] = unpriced > 0
	if unpriced > 0 {
		base["note"] = "Some usage had no standard price row and fell back to the gateway actual cost (team pricing profile still applies)."
	}
	SendJSON(ctx, base)
}

func (h *TeamWorkspaceHandler) billingTrend(ctx *fasthttp.RequestCtx) {
	access, ok := h.resolveTeamWorkspaceAccess(ctx)
	if !ok {
		return
	}
	if !requireTeamManager(ctx, access) {
		return
	}
	start, end, ok := parseReportWindow(ctx)
	if !ok {
		return
	}
	pricing, err := resolveTeamBillingPricing(ctx, h.store, access.teamID)
	if err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to load team pricing profile: %v", err))
		return
	}
	pricingAsOf := end.UTC().Format(time.RFC3339)
	base := map[string]any{
		"team_id":         access.teamID,
		"team_name":       access.team.Name,
		"period":          teamBillingPeriod(start, end),
		"currency":        datasheet.PricingCurrency,
		"price_mode":      pricing.mode,
		"pricing_as_of":   pricingAsOf,
		"pricing_profile": pricing.profileView(access.teamID),
		"billing_basis":   teamBillingBasis(),
	}
	logs, logsOK := h.memberBillingLogs()
	if !logsOK {
		base["available"] = false
		base["cost_standard"] = 0.0
		base["cost_billed"] = 0.0
		base["cost_actual"] = 0.0
		base["delta"] = 0.0
		base["series"] = map[string]any{"buckets": []any{}, "bucket_size_seconds": 0}
		base["note"] = "log store not configured"
		SendJSON(ctx, base)
		return
	}
	bucketSize := calculateBucketSize(&start, &end)
	filters := logstore.SearchFilters{TeamIDs: []string{access.teamID}, StartTime: &start, EndTime: &end}
	result, err := logs.GetCostAllocationBucketsByTime(ctx, filters, logstore.RankingDimensionProvider, bucketSize)
	if err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, "billing trend query failed: "+err.Error())
		return
	}
	pricer := newCostPricer(h.store, ctx, end)

	type trendBucket struct {
		Timestamp        time.Time
		Requests         int64
		Tokens           int64
		PromptTokens     int64
		CompletionTokens int64
		Actual           float64
		Standard         float64
		Billed           float64
	}
	buckets := make(map[int64]*trendBucket)
	var totalActual, totalStandard, totalBilled float64
	if result != nil {
		for _, b := range result.Buckets {
			if b.BucketTimestamp == nil {
				continue
			}
			ts := b.BucketTimestamp.Unix()
			tb, exists := buckets[ts]
			if !exists {
				tb = &trendBucket{Timestamp: time.Unix(ts, 0).UTC()}
				buckets[ts] = tb
			}
			std, billed := pricer.charge(b.Provider, b.Model, access.teamID, tables.TeamPricingModeStandard,
				b.PromptTokens, b.CompletionTokens, b.CachedReadTokens, b.ActualCost)
			tb.Requests += b.Requests
			tb.Tokens += b.TotalTokens
			tb.PromptTokens += b.PromptTokens
			tb.CompletionTokens += b.CompletionTokens
			tb.Actual += b.ActualCost
			tb.Standard += std
			tb.Billed += billed
			totalActual += b.ActualCost
			totalStandard += std
			totalBilled += billed
		}
	}
	timestamps := trendBucketTimestamps(start, end, bucketSize)
	seriesBuckets := make([]map[string]any, 0, len(timestamps))
	for _, ts := range timestamps {
		tb, exists := buckets[ts]
		if !exists {
			tb = &trendBucket{Timestamp: time.Unix(ts, 0).UTC()}
		}
		seriesBuckets = append(seriesBuckets, map[string]any{
			"timestamp":         tb.Timestamp.UTC().Format(time.RFC3339),
			"requests":          tb.Requests,
			"tokens":            tb.Tokens,
			"prompt_tokens":     tb.PromptTokens,
			"completion_tokens": tb.CompletionTokens,
			"cost_actual":       tb.Actual,
			"cost_standard":     tb.Standard,
			"cost_billed":       tb.Billed,
			"delta":             tb.Actual - tb.Standard,
		})
	}
	base["available"] = true
	base["cost_actual"] = totalActual
	base["cost_standard"] = totalStandard
	base["cost_billed"] = totalBilled
	base["delta"] = totalActual - totalStandard
	base["series"] = map[string]any{
		"buckets":             seriesBuckets,
		"bucket_size_seconds": bucketSize,
		"dimension":           "provider",
	}
	SendJSON(ctx, base)
}

func (h *TeamWorkspaceHandler) billingDetails(ctx *fasthttp.RequestCtx) {
	access, ok := h.resolveTeamWorkspaceAccess(ctx)
	if !ok {
		return
	}
	if !requireTeamManager(ctx, access) {
		return
	}
	start, end, ok := parseReportWindow(ctx)
	if !ok {
		return
	}
	pricing, err := resolveTeamBillingPricing(ctx, h.store, access.teamID)
	if err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to load team pricing profile: %v", err))
		return
	}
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
	base := map[string]any{
		"team_id":         access.teamID,
		"team_name":       access.team.Name,
		"period":          teamBillingPeriod(start, end),
		"currency":        datasheet.PricingCurrency,
		"price_mode":      pricing.mode,
		"pricing_as_of":   end.UTC().Format(time.RFC3339),
		"pricing_profile": pricing.profileView(access.teamID),
		"billing_basis":   teamBillingBasis(),
	}
	logs, logsOK := h.memberBillingLogs()
	if !logsOK {
		base["available"] = false
		base["page"] = map[string]any{
			"rows":   []any{},
			"total":  int64(0),
			"limit":  limit,
			"offset": offset,
			"note":   "log store not configured",
		}
		SendJSON(ctx, base)
		return
	}
	// Team scope is forced first; caller filters below can only narrow within
	// the team. Query parameters like team_id/team_ids are never read.
	filters := logstore.SearchFilters{
		TeamIDs:   []string{access.teamID},
		StartTime: &start,
		EndTime:   &end,
	}
	if uid := strings.TrimSpace(string(ctx.QueryArgs().Peek("user_id"))); uid != "" {
		filters.UserIDs = []string{uid}
	}
	if v := strings.TrimSpace(string(ctx.QueryArgs().Peek("provider"))); v != "" {
		filters.Providers = []string{v}
	}
	if v := strings.TrimSpace(string(ctx.QueryArgs().Peek("model"))); v != "" {
		filters.Models = []string{v}
	}
	if v := strings.TrimSpace(string(ctx.QueryArgs().Peek("virtual_key_id"))); v != "" {
		filters.VirtualKeyIDs = []string{v}
	}
	if v := strings.TrimSpace(string(ctx.QueryArgs().Peek("status"))); v != "" {
		filters.Status = []string{v}
	}
	pagination := logstore.PaginationOptions{Limit: limit, Offset: offset}
	result, err := logs.SearchLogs(ctx, filters, pagination)
	if err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, "billing details query failed: "+err.Error())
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
		std, billed := pricer.charge(log.Provider, log.Model, access.teamID, tables.TeamPricingModeStandard,
			int64(log.PromptTokens), int64(log.CompletionTokens), int64(log.CachedReadTokens), actual)
		// Explicit whitelist DTO: never include payload fields, selected key
		// metadata, attempt trail, routing/plugin logs or metadata.
		row := map[string]any{
			"id":                log.ID,
			"request_id":        log.ID,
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
			"cost_standard":     std,
			"cost_billed":       billed,
			"cost_actual":       actual,
			"delta":             actual - std,
			"cost_accuracy":     log.CostAccuracy,
			"latency_ms":        float64OrNil(log.Latency),
			"team_id":           access.teamID,
			"team_name":         access.team.Name,
			"user_id":           strOrNil(log.UserID),
			"user_name":         names.user(log.UserName, log.UserID),
		}
		rows = append(rows, row)
	}
	base["available"] = true
	base["page"] = map[string]any{
		"rows":   rows,
		"total":  result.Pagination.TotalCount,
		"limit":  limit,
		"offset": offset,
	}
	SendJSON(ctx, base)
}

func (h *TeamWorkspaceHandler) billingByMember(ctx *fasthttp.RequestCtx) {
	h.billingBreakdown(ctx, "member")
}

func (h *TeamWorkspaceHandler) billingByVK(ctx *fasthttp.RequestCtx) {
	h.billingBreakdown(ctx, "vk")
}

func (h *TeamWorkspaceHandler) billingByProvider(ctx *fasthttp.RequestCtx) {
	h.billingBreakdown(ctx, "provider")
}

func (h *TeamWorkspaceHandler) billingByModel(ctx *fasthttp.RequestCtx) {
	h.billingBreakdown(ctx, "model")
}

func (h *TeamWorkspaceHandler) billingBreakdown(ctx *fasthttp.RequestCtx, kind string) {
	access, ok := h.resolveTeamWorkspaceAccess(ctx)
	if !ok {
		return
	}
	if !requireTeamManager(ctx, access) {
		return
	}
	start, end, ok := parseReportWindow(ctx)
	if !ok {
		return
	}
	pricing, err := resolveTeamBillingPricing(ctx, h.store, access.teamID)
	if err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to load team pricing profile: %v", err))
		return
	}
	dim := logstore.RankingDimensionUser
	switch kind {
	case "vk":
		dim = logstore.RankingDimensionVirtualKey
	case "provider", "model":
		dim = logstore.RankingDimensionProvider
	}
	base := map[string]any{
		"team_id":         access.teamID,
		"team_name":       access.team.Name,
		"period":          teamBillingPeriod(start, end),
		"currency":        datasheet.PricingCurrency,
		"price_mode":      pricing.mode,
		"pricing_as_of":   end.UTC().Format(time.RFC3339),
		"pricing_profile": pricing.profileView(access.teamID),
		"billing_basis":   teamBillingBasis(),
	}
	logs, logsOK := h.memberBillingLogs()
	if !logsOK {
		base["available"] = false
		base["rows"] = []any{}
		base["total"] = map[string]any{
			"requests": 0, "tokens": 0, "prompt_tokens": 0, "completion_tokens": 0,
			"cost": 0.0, "cost_standard": 0.0, "cost_billed": 0.0, "cost_actual": 0.0, "delta": 0.0,
		}
		base["unpriced_requests"] = int64(0)
		base["standard_price_fallback"] = false
		base["note"] = "log store not configured"
		SendJSON(ctx, base)
		return
	}
	priced, err := priceTeamBuckets(ctx, logs, h.store, access.teamID, start, end, dim)
	if err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("billing %s query failed: %s", kind, err.Error()))
		return
	}
	var keyFn func(b logstore.CostAllocationBucket) teamBillingKey
	switch kind {
	case "vk":
		keyFn = func(b logstore.CostAllocationBucket) teamBillingKey {
			return teamBillingKey{ID: b.DimensionID, Name: b.DimensionName}
		}
	case "provider":
		keyFn = func(b logstore.CostAllocationBucket) teamBillingKey {
			return teamBillingKey{ID: b.DimensionID, Name: b.DimensionName}
		}
	case "model":
		keyFn = func(b logstore.CostAllocationBucket) teamBillingKey {
			id := b.Provider + "/" + b.Model
			return teamBillingKey{ID: id, Name: id, Provider: b.Provider, Model: b.Model}
		}
	default:
		keyFn = func(b logstore.CostAllocationBucket) teamBillingKey {
			return teamBillingKey{ID: b.DimensionID, Name: b.DimensionName}
		}
	}
	rows, totalActual, unpriced := aggregateTeamPricedBuckets(priced, keyFn)
	if kind == "member" || kind == "vk" {
		resolveTeamBillingRowNames(ctx, h.store, dim, rows)
	}
	for i := range rows {
		if strings.TrimSpace(rows[i].Name) == "" {
			rows[i].Name = rows[i].ID
		}
	}
	total, _ := teamBillingTotalsMap(priced)
	base["available"] = true
	base["total"] = total
	base["rows"] = teamBillingRowsJSON(rows, totalActual, kind)
	base["unpriced_requests"] = unpriced
	base["standard_price_fallback"] = unpriced > 0
	if unpriced > 0 {
		base["note"] = "Some usage had no standard price row and fell back to the gateway actual cost (team pricing profile still applies)."
	}
	SendJSON(ctx, base)
}

// ---------------------------------------------------------------------------
// Forecast: reuse budget_snapshots projection rules for team budgets and
// report member-quota waterlines (which have no snapshot history).
// ---------------------------------------------------------------------------

func buildTeamBillingForecast(ctx context.Context, store configstore.ConfigStore, team *tables.TableTeam, now time.Time) map[string]any {
	now = now.UTC()
	payload := map[string]any{
		"team_id":         team.ID,
		"team_name":       team.Name,
		"generated_at":    now.Format(time.RFC3339),
		"currency":        datasheet.PricingCurrency,
		"risk_thresholds": budgetRiskThresholds(),
		"budget_basis":    "actual",
		"available":       false,
		"degraded":        false,
		"budgets":         []map[string]any{},
		"member_quotas":   []map[string]any{},
	}
	budgets := team.Budgets
	budgetRows := make([]map[string]any, 0, len(budgets))
	degraded := false
	for i := range budgets {
		b := budgets[i]
		effectiveMax := b.EffectiveMaxLimit()
		percent := safePercent(b.CurrentUsage, effectiveMax)
		row := map[string]any{
			"budget_id":      b.ID,
			"max_limit":      b.MaxLimit,
			"current_usage":  b.CurrentUsage,
			"effective_max":  effectiveMax,
			"reset_duration": b.ResetDuration,
			"last_reset":     b.LastReset.UTC().Format(time.RFC3339),
			"usage_percent":  percent,
			"risk_level":     riskLevel(percent, 0),
			"has_projection": false,
		}
		if store == nil {
			row["reason_code"] = "unavailable"
			row["reason"] = budgetProjectionMessageNoSnapshots
			degraded = true
		} else {
			latest, lerr := store.LatestBudgetSnapshot(ctx, b.ID)
			if lerr != nil {
				row["reason_code"] = "unavailable"
				row["reason"] = budgetProjectionMessageNoSnapshots
				degraded = true
				if logger != nil {
					logger.Warn("team billing forecast: failed to load latest snapshot for budget %s: %v", b.ID, lerr)
				}
			} else if latest == nil {
				row["reason_code"] = budgetProjectionReasonNoSnapshots
				row["reason"] = budgetProjectionMessageNoSnapshots
			} else {
				samples, serr := store.ListBudgetSnapshotsForBudget(ctx, b.ID, 200)
				if serr != nil {
					row["reason_code"] = "unavailable"
					row["reason"] = budgetProjectionMessageNoSnapshots
					degraded = true
					if logger != nil {
						logger.Warn("team billing forecast: failed to list snapshots for budget %s: %v", b.ID, serr)
					}
				} else if len(samples) == 0 {
					// Snapshots exist but predate the current reset window: prefer
					// the live budget row over stale snapshot values (same fallback
					// rule as the admin budget projection endpoint).
					row["used_amount"] = b.CurrentUsage
					row["max_amount"] = effectiveMax
					row["usage_percent"] = percent
					row["risk_level"] = riskLevel(percent, 0)
					row["sampled_at"] = latest.SampledAt.UTC().Format(time.RFC3339)
					row["sample_count"] = 0
					row["reason_code"] = budgetProjectionReasonNoWindowSnapshots
					row["reason"] = budgetProjectionMessageNoWindowSnapshots
				} else {
					latestSample := samples[len(samples)-1]
					projection := computeBudgetProjection(samples)
					pct := safePercent(latestSample.UsedAmount, latestSample.MaxAmount)
					row["used_amount"] = latestSample.UsedAmount
					row["max_amount"] = latestSample.MaxAmount
					row["usage_percent"] = pct
					row["sampled_at"] = latestSample.SampledAt.UTC().Format(time.RFC3339)
					row["sample_count"] = len(samples)
					row["projection"] = projection
					row["risk_level"] = projection.Risk
					row["has_projection"] = projection.RatePerHour > 0
					switch {
					case len(samples) < 2:
						row["reason_code"] = budgetProjectionReasonInsufficientSample
						row["reason"] = budgetProjectionMessageInsufficientSample
					case projection.RatePerHour <= 0:
						row["reason_code"] = budgetProjectionReasonNonPositiveRate
						row["reason"] = budgetProjectionMessageNonPositiveRate
					}
				}
			}
		}
		budgetRows = append(budgetRows, row)
	}

	quotaRows := make([]map[string]any, 0)
	if store != nil {
		quotas, qerr := store.ListTeamMemberQuotasByTeam(ctx, team.ID)
		if qerr != nil {
			degraded = true
			if logger != nil {
				logger.Warn("team billing forecast: failed to load member quotas for team %s: %v", team.ID, qerr)
			}
		} else {
			for i := range quotas {
				q := quotas[i]
				percent := safePercent(q.CurrentUsage, q.MaxLimit)
				row := map[string]any{
					"id":             q.ID,
					"user_id":        q.UserID,
					"max_limit":      q.MaxLimit,
					"current_usage":  q.CurrentUsage,
					"reset_duration": q.ResetDuration,
					"last_reset":     q.LastReset.UTC().Format(time.RFC3339),
					"usage_percent":  percent,
					"risk_level":     riskLevel(percent, 0),
					"has_projection": false,
					"reason_code":    budgetProjectionReasonNoSnapshots,
					"reason":         "member quotas do not have budget_snapshots; risk is based on current usage percent",
				}
				if user, uerr := store.GetUserByID(ctx, q.UserID); uerr == nil && user != nil {
					row["email"] = user.Email
					if user.DisplayName != "" {
						row["display_name"] = user.DisplayName
					}
				}
				if member, merr := store.GetTeamMembership(ctx, team.ID, q.UserID); merr == nil && member != nil {
					row["member_status"] = member.Status
				} else {
					row["member_status"] = "unknown"
				}
				quotaRows = append(quotaRows, row)
			}
		}
	}

	available := len(budgetRows) > 0 || len(quotaRows) > 0
	payload["available"] = available
	payload["degraded"] = degraded
	payload["budgets"] = budgetRows
	payload["member_quotas"] = quotaRows
	switch {
	case !available:
		payload["reason_code"] = "no_budgets"
		payload["note"] = "no team budget or member quota is configured for this team; nothing to forecast"
	case degraded:
		payload["note"] = "some budget snapshots or member quotas could not be loaded; waterline values are shown without a projection where unavailable"
	}
	return payload
}

func (h *TeamWorkspaceHandler) billingForecast(ctx *fasthttp.RequestCtx) {
	access, ok := h.resolveTeamWorkspaceAccess(ctx)
	if !ok {
		return
	}
	if !requireTeamManager(ctx, access) {
		return
	}
	SendJSON(ctx, buildTeamBillingForecast(ctx, h.store, access.team, time.Now().UTC()))
}

// ---------------------------------------------------------------------------
// Monthly statement (UTC) + CSV export.
// ---------------------------------------------------------------------------

// parseUTCMonth turns "YYYY-MM" into the inclusive UTC month window
// [first day 00:00:00Z, last day 23:59:59Z]. Invalid formats return false.
func parseUTCMonth(raw string) (string, time.Time, time.Time, bool) {
	raw = strings.TrimSpace(raw)
	if len(raw) != 7 || raw[4] != '-' {
		return "", time.Time{}, time.Time{}, false
	}
	start, err := time.Parse("2006-01", raw)
	if err != nil {
		return "", time.Time{}, time.Time{}, false
	}
	start = start.UTC()
	end := start.AddDate(0, 1, 0).Add(-time.Second)
	return raw, start, end, true
}

func previousUTCMonth(now time.Time) (string, time.Time, time.Time) {
	now = now.UTC()
	firstThisMonth := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
	start := firstThisMonth.AddDate(0, -1, 0)
	end := start.AddDate(0, 1, 0).Add(-time.Second)
	return start.Format("2006-01"), start, end
}

// parseStatementMonthPeriod reads ?month=YYYY-MM, defaulting to the previous
// complete UTC month when absent. Writes a 400 and returns false on a malformed
// value.
func parseStatementMonthPeriod(ctx *fasthttp.RequestCtx, now time.Time) (string, time.Time, time.Time, bool) {
	raw := strings.TrimSpace(string(ctx.QueryArgs().Peek("month")))
	if raw == "" {
		month, start, end := previousUTCMonth(now)
		return month, start, end, true
	}
	month, start, end, ok := parseUTCMonth(raw)
	if !ok {
		SendError(ctx, fasthttp.StatusBadRequest, "invalid month (YYYY-MM expected, UTC)")
		return "", time.Time{}, time.Time{}, false
	}
	return month, start, end, true
}

func hasReportWindowParams(ctx *fasthttp.RequestCtx) bool {
	for _, name := range []string{"start_time", "end_time", "start", "end"} {
		if strings.TrimSpace(string(ctx.QueryArgs().Peek(name))) != "" {
			return true
		}
	}
	return false
}

func (h *TeamWorkspaceHandler) billingStatement(ctx *fasthttp.RequestCtx) {
	access, ok := h.resolveTeamWorkspaceAccess(ctx)
	if !ok {
		return
	}
	if !requireTeamManager(ctx, access) {
		return
	}
	now := time.Now().UTC()
	month, start, end, ok := parseStatementMonthPeriod(ctx, now)
	if !ok {
		return
	}
	pricing, err := resolveTeamBillingPricing(ctx, h.store, access.teamID)
	if err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to load team pricing profile: %v", err))
		return
	}
	base := map[string]any{
		"team_id":           access.teamID,
		"team_name":         access.team.Name,
		"month":             month,
		"period":            teamBillingPeriod(start, end),
		"currency":          datasheet.PricingCurrency,
		"price_mode":        pricing.mode,
		"pricing_as_of":     end.UTC().Format(time.RFC3339),
		"pricing_profile":   pricing.profileView(access.teamID),
		"generated_at":      now.Format(time.RFC3339),
		"billing_basis":     teamBillingBasis(),
		"budget_watermarks": buildTeamBillingForecast(ctx, h.store, access.team, now),
	}
	logs, logsOK := h.memberBillingLogs()
	if !logsOK {
		base["available"] = false
		base["total"] = map[string]any{
			"requests": 0, "tokens": 0, "prompt_tokens": 0, "completion_tokens": 0,
			"cost": 0.0, "cost_standard": 0.0, "cost_billed": 0.0, "cost_actual": 0.0, "delta": 0.0,
		}
		base["unpriced_requests"] = int64(0)
		base["standard_price_fallback"] = false
		base["by_member"] = []any{}
		base["by_provider"] = []any{}
		base["by_model"] = []any{}
		base["note"] = "log store not configured"
		SendJSON(ctx, base)
		return
	}
	providerPriced, err := priceTeamBuckets(ctx, logs, h.store, access.teamID, start, end, logstore.RankingDimensionProvider)
	if err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, "statement query failed: "+err.Error())
		return
	}
	memberPriced, err := priceTeamBuckets(ctx, logs, h.store, access.teamID, start, end, logstore.RankingDimensionUser)
	if err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, "statement member query failed: "+err.Error())
		return
	}

	byProvider, providerTotalActual, _ := aggregateTeamPricedBuckets(providerPriced, func(b logstore.CostAllocationBucket) teamBillingKey {
		return teamBillingKey{ID: b.DimensionID, Name: b.DimensionName}
	})
	for i := range byProvider {
		if strings.TrimSpace(byProvider[i].Name) == "" {
			byProvider[i].Name = byProvider[i].ID
		}
	}
	byModel, _, _ := aggregateTeamPricedBuckets(providerPriced, func(b logstore.CostAllocationBucket) teamBillingKey {
		id := b.Provider + "/" + b.Model
		return teamBillingKey{ID: id, Name: id, Provider: b.Provider, Model: b.Model}
	})
	byMember, memberTotalActual, _ := aggregateTeamPricedBuckets(memberPriced, func(b logstore.CostAllocationBucket) teamBillingKey {
		return teamBillingKey{ID: b.DimensionID, Name: b.DimensionName}
	})
	resolveTeamBillingRowNames(ctx, h.store, logstore.RankingDimensionUser, byMember)
	for i := range byMember {
		if strings.TrimSpace(byMember[i].Name) == "" {
			byMember[i].Name = byMember[i].ID
		}
	}
	total, unpriced := teamBillingTotalsMap(providerPriced)

	base["available"] = true
	base["total"] = total
	base["unpriced_requests"] = unpriced
	base["standard_price_fallback"] = unpriced > 0
	base["by_member"] = teamBillingRowsJSON(byMember, memberTotalActual, "member")
	base["by_provider"] = teamBillingRowsJSON(byProvider, providerTotalActual, "provider")
	base["by_model"] = teamBillingRowsJSON(byModel, providerTotalActual, "model")
	if unpriced > 0 {
		base["note"] = "Some usage had no standard price row and fell back to the gateway actual cost (team pricing profile still applies)."
	}
	SendJSON(ctx, base)
}

// csvSafeCell prefixes spreadsheet-formula leading characters with an
// apostrophe so CSV exports cannot trigger formula execution (= + - @ and
// tab/CR). It also checks after leading whitespace.
func csvSafeCell(cell string) string {
	if cell == "" {
		return cell
	}
	check := cell
	trimmed := strings.TrimLeft(cell, " \t\r\n")
	if trimmed != "" {
		check = trimmed
	}
	switch check[0] {
	case '=', '+', '-', '@', '\t', '\r':
		return "'" + cell
	}
	return cell
}

func writeSafeCSVRow(w *csv.Writer, fields []string) {
	safe := make([]string, len(fields))
	for i, f := range fields {
		safe[i] = csvSafeCell(f)
	}
	_ = w.Write(safe)
}

func formatCostCell(v float64) string {
	return strconv.FormatFloat(v, 'f', 10, 64)
}

func (h *TeamWorkspaceHandler) billingStatementCSV(ctx *fasthttp.RequestCtx) {
	access, ok := h.resolveTeamWorkspaceAccess(ctx)
	if !ok {
		return
	}
	if !requireTeamManager(ctx, access) {
		return
	}
	now := time.Now().UTC()
	var month string
	var start, end time.Time
	var okPeriod bool
	if strings.TrimSpace(string(ctx.QueryArgs().Peek("month"))) != "" {
		month, start, end, okPeriod = parseStatementMonthPeriod(ctx, now)
	} else if hasReportWindowParams(ctx) {
		start, end, okPeriod = parseReportWindow(ctx)
		if okPeriod {
			month = ""
		}
	} else {
		month, start, end = previousUTCMonth(now)
		okPeriod = true
	}
	if !okPeriod {
		return
	}
	pricing, err := resolveTeamBillingPricing(ctx, h.store, access.teamID)
	if err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to load team pricing profile: %v", err))
		return
	}
	logs, logsOK := h.memberBillingLogs()
	if !logsOK {
		SendError(ctx, fasthttp.StatusServiceUnavailable, "log store not configured")
		return
	}
	providerPriced, err := priceTeamBuckets(ctx, logs, h.store, access.teamID, start, end, logstore.RankingDimensionProvider)
	if err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, "statement query failed: "+err.Error())
		return
	}
	memberPriced, err := priceTeamBuckets(ctx, logs, h.store, access.teamID, start, end, logstore.RankingDimensionUser)
	if err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, "statement member query failed: "+err.Error())
		return
	}
	byProvider, _, _ := aggregateTeamPricedBuckets(providerPriced, func(b logstore.CostAllocationBucket) teamBillingKey {
		return teamBillingKey{ID: b.DimensionID, Name: b.DimensionName}
	})
	for i := range byProvider {
		if strings.TrimSpace(byProvider[i].Name) == "" {
			byProvider[i].Name = byProvider[i].ID
		}
	}
	byModel, _, _ := aggregateTeamPricedBuckets(providerPriced, func(b logstore.CostAllocationBucket) teamBillingKey {
		id := b.Provider + "/" + b.Model
		return teamBillingKey{ID: id, Name: id, Provider: b.Provider, Model: b.Model}
	})
	byMember, _, _ := aggregateTeamPricedBuckets(memberPriced, func(b logstore.CostAllocationBucket) teamBillingKey {
		return teamBillingKey{ID: b.DimensionID, Name: b.DimensionName}
	})
	resolveTeamBillingRowNames(ctx, h.store, logstore.RankingDimensionUser, byMember)
	for i := range byMember {
		if strings.TrimSpace(byMember[i].Name) == "" {
			byMember[i].Name = byMember[i].ID
		}
	}
	total, _ := teamBillingTotalsMap(providerPriced)
	forecast := buildTeamBillingForecast(ctx, h.store, access.team, now)

	label := month
	if label == "" {
		label = start.UTC().Format("20060102") + "-" + end.UTC().Format("20060102")
	}
	ctx.Response.Header.Set("Content-Type", "text/csv; charset=utf-8")
	ctx.Response.Header.Set("Content-Disposition", fmt.Sprintf("attachment; filename=\"team-billing-statement-%s.csv\"", label))
	w := csv.NewWriter(ctx)
	periodStart := start.UTC().Format(time.RFC3339)
	periodEnd := end.UTC().Format(time.RFC3339)
	writeSafeCSVRow(w, []string{
		"section", "id", "name", "member", "provider", "model",
		"requests", "tokens", "prompt_tokens", "completion_tokens",
		"cost_standard", "cost_actual", "cost_billed", "delta",
		"used_amount", "max_amount", "usage_percent", "risk_level",
		"currency", "pricing_mode", "margin_multiplier", "period_start", "period_end",
	})
	mode := pricing.mode
	margin := strconv.FormatFloat(pricing.margin, 'f', 4, 64)
	baseFields := func() []string {
		return []string{"", "", "", "", "", "", "", "", "", "", "", "", "", "", "", "", "", "", datasheet.PricingCurrency, mode, margin, periodStart, periodEnd}
	}
	writeRow := func(section, id, name, member, provider, model string,
		requests, tokens, prompt, completion int64,
		standard, actual, billed float64,
		used, max, usagePct float64, risk string) {
		fields := baseFields()
		fields[0] = section
		fields[1] = id
		fields[2] = name
		fields[3] = member
		fields[4] = provider
		fields[5] = model
		fields[6] = strconv.FormatInt(requests, 10)
		fields[7] = strconv.FormatInt(tokens, 10)
		fields[8] = strconv.FormatInt(prompt, 10)
		fields[9] = strconv.FormatInt(completion, 10)
		fields[10] = formatCostCell(standard)
		fields[11] = formatCostCell(actual)
		fields[12] = formatCostCell(billed)
		fields[13] = formatCostCell(actual - standard)
		if used != 0 || max != 0 || usagePct != 0 {
			fields[14] = formatCostCell(used)
			fields[15] = formatCostCell(max)
			fields[16] = strconv.FormatFloat(usagePct, 'f', 2, 64)
		}
		fields[17] = risk
		writeSafeCSVRow(w, fields)
	}

	requests, _ := total["requests"].(int64)
	tokens, _ := total["tokens"].(int64)
	prompt, _ := total["prompt_tokens"].(int64)
	completion, _ := total["completion_tokens"].(int64)
	std, _ := total["cost_standard"].(float64)
	act, _ := total["cost_actual"].(float64)
	billed, _ := total["cost_billed"].(float64)
	writeRow("summary", access.teamID, access.team.Name, "", "", "", requests, tokens, prompt, completion, std, act, billed, 0, 0, 0, "")
	for _, r := range byMember {
		writeRow("member", r.ID, r.Name, r.Name, "", "", r.Requests, r.Tokens, r.PromptTokens, r.CompletionTokens, r.Standard, r.Actual, r.Billed, 0, 0, 0, "")
	}
	for _, r := range byProvider {
		writeRow("provider", r.ID, r.Name, "", r.Provider, "", r.Requests, r.Tokens, r.PromptTokens, r.CompletionTokens, r.Standard, r.Actual, r.Billed, 0, 0, 0, "")
	}
	for _, r := range byModel {
		writeRow("model", r.ID, r.Name, "", r.Provider, r.Model, r.Requests, r.Tokens, r.PromptTokens, r.CompletionTokens, r.Standard, r.Actual, r.Billed, 0, 0, 0, "")
	}
	if budgetRows, ok := forecast["budgets"].([]map[string]any); ok {
		for _, b := range budgetRows {
			id, _ := b["budget_id"].(string)
			used, _ := b["current_usage"].(float64)
			max, _ := b["effective_max"].(float64)
			pct, _ := b["usage_percent"].(float64)
			risk, _ := b["risk_level"].(string)
			reset, _ := b["reset_duration"].(string)
			writeRow("budget", id, reset, "", "", "", 0, 0, 0, 0, 0, 0, 0, used, max, pct, risk)
		}
	}
	if quotaRows, ok := forecast["member_quotas"].([]map[string]any); ok {
		for _, q := range quotaRows {
			id, _ := q["user_id"].(string)
			name, _ := q["display_name"].(string)
			if name == "" {
				name, _ = q["email"].(string)
			}
			used, _ := q["current_usage"].(float64)
			max, _ := q["max_limit"].(float64)
			pct, _ := q["usage_percent"].(float64)
			risk, _ := q["risk_level"].(string)
			writeRow("member_quota", id, name, "", "", "", 0, 0, 0, 0, 0, 0, 0, used, max, pct, risk)
		}
	}
	w.Flush()
}
