// Package handlers - reports_standard_prices.go implements the admin API for
// the standard_prices price book (Phase 4 cost-allocation D7/D11): list /
// create / delete individual price-book rows, sync from the actual-side
// datasheet so the team ledger never silently goes to zero for a freshly
// shipped model, and the preview endpoint that lets an admin see what a
// rate change would do to last month's costs before committing.
//
// Reads (GET) are admin-only via the auth middleware applied at the router
// level — see transports/celer-route-http/server/server.go. Writes (PUT /
// DELETE) are admin-only too; team owners / members must not see or touch
// the price book (team ledger always reports whatever book the admin has
// configured).
package handlers

import (
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/bytedance/sonic"
	"github.com/fasthttp/router"
	"github.com/google/uuid"
	"github.com/pin-gou/celer-route/core/schemas"
	"github.com/pin-gou/celer-route/framework/configstore"
	"github.com/pin-gou/celer-route/framework/configstore/tables"
	"github.com/pin-gou/celer-route/framework/logstore"
	"github.com/pin-gou/celer-route/framework/modelcatalog/datasheet"
	"github.com/pin-gou/celer-route/transports/celer-route-http/lib"
	"github.com/valyala/fasthttp"
)

// StandardPriceHandler exposes the standard_prices price-book admin API.
// Sync / preview require the actual-side pricing store so we can derive
// the team ledger from the existing datasheet; when the store is nil the
// handler degrades to read + write only. The log store is optional and only
// powers the preview impact estimate (affected logs / current vs proposed
// cost); without it the preview still returns the rate comparison.
type StandardPriceHandler struct {
	store    configstore.ConfigStore
	logStore logstore.LogStore
}

// NewStandardPriceHandler builds the handler. logStore may be nil — preview
// then reports the proposed vs active rates with computed=false instead of
// failing. The config store carries both the standard price book and the
// actual-side datasheet pricing.
func NewStandardPriceHandler(store configstore.ConfigStore, logStore logstore.LogStore) *StandardPriceHandler {
	return &StandardPriceHandler{store: store, logStore: logStore}
}

// RegisterRoutes mounts the standard_prices + team_pricing_profiles admin
// surface. All routes are admin-gated via the auth middleware applied at
// the router level.
func (h *StandardPriceHandler) RegisterRoutes(r *router.Router, middlewares ...schemas.BifrostHTTPMiddleware) {
	r.GET("/api/reports/standard-prices", lib.ChainMiddlewares(h.list, middlewares...))
	r.PUT("/api/reports/standard-prices", lib.ChainMiddlewares(h.upsert, middlewares...))
	r.DELETE("/api/reports/standard-prices/{id}", lib.ChainMiddlewares(h.delete, middlewares...))
	r.POST("/api/reports/standard-prices/sync", lib.ChainMiddlewares(h.sync, middlewares...))
	r.GET("/api/reports/standard-prices/preview", lib.ChainMiddlewares(h.preview, middlewares...))
	r.GET("/api/reports/team-pricing-profiles", lib.ChainMiddlewares(h.listProfiles, middlewares...))
	r.PUT("/api/reports/team-pricing-profiles/{team_id}", lib.ChainMiddlewares(h.upsertProfile, middlewares...))
	r.DELETE("/api/reports/team-pricing-profiles/{team_id}", lib.ChainMiddlewares(h.deleteProfile, middlewares...))
}

// standardPriceRequest is the caller-editable shape. The id is server-minted
// on insert; effective_from defaults to "now" so an admin can omit it for a
// plain "open the new rate immediately" call.
type standardPriceRequest struct {
	ID                   string     `json:"id,omitempty"`
	Provider             string     `json:"provider"`
	Model                string     `json:"model"`
	Currency             string     `json:"currency,omitempty"`
	InputCostPerMillion  float64    `json:"input_cost_per_million"`
	OutputCostPerMillion float64    `json:"output_cost_per_million"`
	CacheReadCostPerMil  *float64   `json:"cache_read_cost_per_million,omitempty"`
	CostPerRequest       *float64   `json:"cost_per_request,omitempty"`
	FXRate               float64    `json:"fx_rate,omitempty"`
	EffectiveFrom        *time.Time `json:"effective_from,omitempty"`
	// Reason is an optional operator rationale captured in the persistent
	// audit summary/after map only (standard_prices has no reason column;
	// adding one would require a migration and is intentionally out of scope).
	Reason string `json:"reason,omitempty"`
}

func (r *standardPriceRequest) toTable() *tables.TableStandardPrice {
	row := &tables.TableStandardPrice{
		Provider:                strings.ToLower(strings.TrimSpace(r.Provider)),
		Model:                   strings.TrimSpace(r.Model),
		InputCostPerMillion:     r.InputCostPerMillion,
		OutputCostPerMillion:    r.OutputCostPerMillion,
		CacheReadCostPerMillion: r.CacheReadCostPerMil,
		CostPerRequest:          r.CostPerRequest,
		FXRate:                  r.FXRate,
	}
	if r.Currency != "" {
		row.Currency = strings.ToUpper(strings.TrimSpace(r.Currency))
	}
	if r.EffectiveFrom != nil {
		row.EffectiveFrom = r.EffectiveFrom.UTC()
	}
	return row
}

// list handles GET /api/reports/standard-prices. Supports provider / model
// filters; default limit 100, max 500 to keep the admin table snappy.
func (h *StandardPriceHandler) list(ctx *fasthttp.RequestCtx) {
	if h.store == nil {
		SendError(ctx, fasthttp.StatusServiceUnavailable, "config store unavailable")
		return
	}
	params := configstore.StandardPriceQueryParams{
		Provider: string(ctx.QueryArgs().Peek("provider")),
		Model:    string(ctx.QueryArgs().Peek("model")),
	}
	if v, ok := parseQueryInt(ctx, "limit"); ok {
		params.Limit = v
	}
	if v, ok := parseQueryInt(ctx, "offset"); ok {
		params.Offset = v
	}
	rows, total, err := h.store.ListStandardPrices(ctx, params)
	if err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, "failed to list standard prices: "+err.Error())
		return
	}
	SendJSON(ctx, map[string]any{
		"rows":                 rows,
		"total":                total,
		"log_store_configured": h.logStore != nil,
	})
}

// upsert handles PUT /api/reports/standard-prices. Editing the rate never
// overwrites history — every save is a new (provider, model, effective_from)
// row, so reports can pick the right snapshot for any past window. Reusing an
// existing row id (the old "edit in place" UI sent the original id back) is
// rejected with 409: rows are immutable and callers must create a new version.
func (h *StandardPriceHandler) upsert(ctx *fasthttp.RequestCtx) {
	if h.store == nil {
		SendError(ctx, fasthttp.StatusServiceUnavailable, "config store unavailable")
		return
	}
	var req standardPriceRequest
	if err := sonic.Unmarshal(ctx.PostBody(), &req); err != nil {
		SendError(ctx, fasthttp.StatusBadRequest, "invalid request payload: "+err.Error())
		return
	}
	if id := strings.TrimSpace(req.ID); id != "" {
		existing, err := h.store.GetStandardPriceByID(ctx, id)
		if err != nil && !errors.Is(err, configstore.ErrNotFound) {
			SendError(ctx, fasthttp.StatusInternalServerError, "failed to check standard price id: "+err.Error())
			return
		}
		if existing != nil {
			SendError(ctx, fasthttp.StatusConflict, "standard price rows are immutable; create a new version instead of reusing an existing id")
			return
		}
	}
	row := req.toTable()
	if row.Currency != "" && row.Currency != "USD" {
		SendError(ctx, fasthttp.StatusBadRequest, "standard price currency must be USD")
		return
	}
	if row.EffectiveFrom.IsZero() {
		row.EffectiveFrom = time.Now().UTC()
	} else {
		row.EffectiveFrom = row.EffectiveFrom.UTC()
	}
	conflict, err := h.store.FindStandardPriceVersion(ctx, row.Provider, row.Model, row.EffectiveFrom)
	if err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, "failed to check standard price version: "+err.Error())
		return
	}
	if conflict != nil {
		SendError(ctx, fasthttp.StatusConflict, fmt.Sprintf(
			"a standard price version for %s/%s with effective_from %s already exists; rows are immutable, create a new version with a different effective_from",
			row.Provider, row.Model, row.EffectiveFrom.Format(time.RFC3339)))
		return
	}
	if row.ID == "" {
		row.ID = uuid.NewString()
	}
	if err := h.store.CreateStandardPrice(ctx, row); err != nil {
		SendError(ctx, fasthttp.StatusBadRequest, "failed to save standard price: "+err.Error())
		return
	}
	actor := auditAdminActor(ctx, h.store)
	reason := strings.TrimSpace(req.Reason)
	logAudit("standard_price.create", auditActorAdmin, actor, auditOutcomeOK, "price_id", row.ID, "provider", row.Provider, "model", row.Model)
	summary := fmt.Sprintf("created standard price version for %s/%s", row.Provider, row.Model)
	if reason != "" {
		summary += " reason: " + reason
	}
	after := map[string]any{"price_id": row.ID, "provider": row.Provider, "model": row.Model}
	if reason != "" {
		after["reason"] = reason
	}
	after["effective_from"] = row.EffectiveFrom.UTC().Format(time.RFC3339)
	persistAuditEvent(ctx, h.store, auditEvent{
		ActorType:  auditActorAdmin,
		ActorID:    actor,
		Action:     "standard_price.create",
		TargetType: "standard_price",
		TargetID:   row.ID,
		Summary:    summary,
		After:      after,
	})
	SendJSON(ctx, row)
}

// delete handles DELETE /api/reports/standard-prices/:id. Active and
// historical rows are immutable: deleting them would silently change how
// historical report windows are re-priced. Only scheduled future versions may
// be removed; everything else must be superseded by creating a new version.
func (h *StandardPriceHandler) delete(ctx *fasthttp.RequestCtx) {
	if h.store == nil {
		SendError(ctx, fasthttp.StatusServiceUnavailable, "config store unavailable")
		return
	}
	id := ctx.UserValue("id").(string)
	if id == "" {
		SendError(ctx, fasthttp.StatusBadRequest, "id is required")
		return
	}
	row, err := h.store.GetStandardPriceByID(ctx, id)
	if err != nil {
		if errors.Is(err, configstore.ErrNotFound) {
			SendError(ctx, fasthttp.StatusNotFound, "standard price not found")
			return
		}
		SendError(ctx, fasthttp.StatusInternalServerError, "failed to load standard price: "+err.Error())
		return
	}
	if !row.EffectiveFrom.After(time.Now().UTC()) {
		SendError(ctx, fasthttp.StatusConflict, "active or historical standard price rows are immutable; create a new version to change future pricing")
		return
	}
	if err := h.store.DeleteStandardPrice(ctx, id); err != nil {
		if errors.Is(err, configstore.ErrNotFound) {
			SendError(ctx, fasthttp.StatusNotFound, "standard price not found")
			return
		}
		SendError(ctx, fasthttp.StatusInternalServerError, "failed to delete standard price: "+err.Error())
		return
	}
	actor := auditAdminActor(ctx, h.store)
	reason := strings.TrimSpace(string(ctx.QueryArgs().Peek("reason")))
	logAudit("standard_price.delete", auditActorAdmin, actor, auditOutcomeOK, "price_id", id, "provider", row.Provider, "model", row.Model)
	summary := fmt.Sprintf("deleted future standard price version for %s/%s", row.Provider, row.Model)
	if reason != "" {
		summary += " reason: " + reason
	}
	after := map[string]any{"price_id": id, "provider": row.Provider, "model": row.Model}
	if reason != "" {
		after["reason"] = reason
	}
	persistAuditEvent(ctx, h.store, auditEvent{
		ActorType:  auditActorAdmin,
		ActorID:    actor,
		Action:     "standard_price.delete",
		TargetType: "standard_price",
		TargetID:   id,
		Summary:    summary,
		After:      after,
	})
	SendJSON(ctx, map[string]any{"ok": true})
}

type standardPriceSyncRequest struct {
	Multiplier *float64 `json:"multiplier,omitempty"`
	DryRun     *bool    `json:"dry_run,omitempty"`
	// Reason is an optional operator rationale recorded in the audit trail.
	Reason string `json:"reason,omitempty"`
}

type standardPriceSyncItem struct {
	Provider                string   `json:"provider"`
	Model                   string   `json:"model"`
	Action                  string   `json:"action"`
	Reason                  string   `json:"reason,omitempty"`
	InputCostPerMillion     float64  `json:"input_cost_per_million"`
	OutputCostPerMillion    float64  `json:"output_cost_per_million"`
	CacheReadCostPerMillion *float64 `json:"cache_read_cost_per_million,omitempty"`
	CostPerRequest          *float64 `json:"cost_per_request,omitempty"`
}

type standardPriceSyncCandidate struct {
	row  tables.TableStandardPrice
	mode string
	rank int
}

// standardPriceSyncModeRank orders competing datasheet modes for the same
// (provider, model) pair deterministically — chat wins over responses over
// embedding, then lexicographic mode name, so a sync never depends on DB row
// order.
func standardPriceSyncModeRank(mode string) int {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "chat":
		return 0
	case "responses":
		return 1
	case "embedding":
		return 2
	default:
		return 3
	}
}

func standardPriceSyncCandidateBetter(next, current standardPriceSyncCandidate) bool {
	if next.rank != current.rank {
		return next.rank < current.rank
	}
	return next.mode < current.mode
}

// sync handles POST /api/reports/standard-prices/sync. Derives new
// standard-price rows from the actual-side datasheet with a configurable
// multiplier (default 1.0) so the team ledger never silently zeros out a
// freshly shipped model. Multiple datasheet modes for the same (provider,
// model) are deduplicated deterministically, pairs that already have an
// active version are skipped, and dry_run still returns the full preview
// summary without writing anything.
func (h *StandardPriceHandler) sync(ctx *fasthttp.RequestCtx) {
	if h.store == nil {
		SendError(ctx, fasthttp.StatusServiceUnavailable, "config store unavailable")
		return
	}
	multiplier := 1.0
	if v, ok := parseQueryFloat(ctx, "multiplier"); ok {
		multiplier = v
	}
	dryRun := false
	if v, ok := parseQueryBool(ctx, "dry_run"); ok {
		dryRun = v
	}
	syncReason := ""
	if body := strings.TrimSpace(string(ctx.PostBody())); body != "" {
		var bodyReq standardPriceSyncRequest
		if err := sonic.Unmarshal([]byte(body), &bodyReq); err != nil {
			SendError(ctx, fasthttp.StatusBadRequest, "invalid request payload: "+err.Error())
			return
		}
		if bodyReq.Multiplier != nil {
			multiplier = *bodyReq.Multiplier
		}
		if bodyReq.DryRun != nil {
			dryRun = *bodyReq.DryRun
		}
		syncReason = strings.TrimSpace(bodyReq.Reason)
	}
	if multiplier <= 0 {
		SendError(ctx, fasthttp.StatusBadRequest, "multiplier must be > 0")
		return
	}
	pricing, err := h.store.GetModelPrices(ctx)
	if err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, "failed to load actual-side pricing: "+err.Error())
		return
	}
	now := time.Now().UTC()
	resolveCandidate := func(p tables.TableModelPricing) (standardPriceSyncCandidate, bool) {
		if p.InputCostPerToken == nil && p.OutputCostPerToken == nil {
			return standardPriceSyncCandidate{}, false
		}
		provider := strings.ToLower(strings.TrimSpace(p.Provider))
		model := strings.TrimSpace(p.Model)
		if provider == "" || model == "" {
			return standardPriceSyncCandidate{}, false
		}
		// Some upstream datasheet entries (notably OpenRouter) use -1 as a
		// sentinel for "not priced". Filter those out so the team ledger
		// never inherits a negative rate.
		input := 0.0
		if p.InputCostPerToken != nil && *p.InputCostPerToken >= 0 {
			input = *p.InputCostPerToken * 1_000_000 * multiplier
		}
		output := 0.0
		if p.OutputCostPerToken != nil && *p.OutputCostPerToken >= 0 {
			output = *p.OutputCostPerToken * 1_000_000 * multiplier
		}
		cacheRead := (*float64)(nil)
		if p.CacheReadInputTokenCost != nil && *p.CacheReadInputTokenCost >= 0 {
			v := *p.CacheReadInputTokenCost * 1_000_000 * multiplier
			cacheRead = &v
		}
		costPerRequest := (*float64)(nil)
		if p.CostPerRequest != nil && *p.CostPerRequest >= 0 {
			v := *p.CostPerRequest * multiplier
			costPerRequest = &v
		}
		mode := strings.ToLower(strings.TrimSpace(p.Mode))
		return standardPriceSyncCandidate{
			row: tables.TableStandardPrice{
				Provider:                provider,
				Model:                   model,
				Currency:                "USD",
				InputCostPerMillion:     input,
				OutputCostPerMillion:    output,
				CacheReadCostPerMillion: cacheRead,
				CostPerRequest:          costPerRequest,
				FXRate:                  1.0,
				EffectiveFrom:           now,
			},
			mode: mode,
			rank: standardPriceSyncModeRank(mode),
		}, true
	}

	chosen := make(map[string]standardPriceSyncCandidate)
	for i := range pricing {
		cand, ok := resolveCandidate(pricing[i])
		if !ok {
			continue
		}
		key := cand.row.Provider + "\x00" + cand.row.Model
		if current, exists := chosen[key]; !exists || standardPriceSyncCandidateBetter(cand, current) {
			chosen[key] = cand
		}
	}
	ordered := make([]standardPriceSyncCandidate, 0, len(chosen))
	for _, cand := range chosen {
		ordered = append(ordered, cand)
	}
	sort.Slice(ordered, func(i, j int) bool {
		if ordered[i].row.Provider != ordered[j].row.Provider {
			return ordered[i].row.Provider < ordered[j].row.Provider
		}
		return ordered[i].row.Model < ordered[j].row.Model
	})

	activeRows, err := h.store.ListActiveStandardPrices(ctx, now)
	if err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, "failed to load existing standard prices: "+err.Error())
		return
	}
	existingActive := make(map[string]bool, len(activeRows))
	for i := range activeRows {
		existingActive[activeRows[i].Provider+"\x00"+activeRows[i].Model] = true
	}

	rowsToCreate := make([]tables.TableStandardPrice, 0, len(ordered))
	items := make([]standardPriceSyncItem, 0, len(ordered))
	for _, cand := range ordered {
		key := cand.row.Provider + "\x00" + cand.row.Model
		item := standardPriceSyncItem{
			Provider:                cand.row.Provider,
			Model:                   cand.row.Model,
			Action:                  "create",
			InputCostPerMillion:     cand.row.InputCostPerMillion,
			OutputCostPerMillion:    cand.row.OutputCostPerMillion,
			CacheReadCostPerMillion: cand.row.CacheReadCostPerMillion,
			CostPerRequest:          cand.row.CostPerRequest,
		}
		if existingActive[key] {
			item.Action = "skip"
			item.Reason = "active_version_exists"
			items = append(items, item)
			continue
		}
		rowsToCreate = append(rowsToCreate, cand.row)
		items = append(items, item)
	}
	created := 0
	if !dryRun && len(rowsToCreate) > 0 {
		if err := h.store.BulkCreateStandardPrices(ctx, rowsToCreate); err != nil {
			SendError(ctx, fasthttp.StatusInternalServerError, "failed to sync standard prices: "+err.Error())
			return
		}
		created = len(rowsToCreate)
	}
	if !dryRun {
		actor := auditAdminActor(ctx, h.store)
		summary := fmt.Sprintf("synced standard prices (created=%d skipped=%d)", created, len(ordered)-len(rowsToCreate))
		if syncReason != "" {
			summary += " reason: " + syncReason
		}
		after := map[string]any{"count": created}
		if syncReason != "" {
			after["reason"] = syncReason
		}
		persistAuditEvent(ctx, h.store, auditEvent{
			ActorType:  auditActorAdmin,
			ActorID:    actor,
			Action:     "standard_price.sync",
			TargetType: "standard_price",
			Summary:    summary,
			After:      after,
		})
	}
	SendJSON(ctx, map[string]any{
		"created":    created,
		"proposed":   len(rowsToCreate),
		"skipped":    len(ordered) - len(rowsToCreate),
		"dry_run":    dryRun,
		"multiplier": multiplier,
		"as_of":      now,
		"items":      items,
	})
}

type standardPricePreviewImpact struct {
	LogsAffected     int64   `json:"logs_affected"`
	Requests         int64   `json:"requests"`
	PromptTokens     int64   `json:"prompt_tokens"`
	CompletionTokens int64   `json:"completion_tokens"`
	CachedReadTokens int64   `json:"cached_read_tokens"`
	CurrentCost      float64 `json:"current_cost"`
	ProposedCost     float64 `json:"proposed_cost"`
	Delta            float64 `json:"delta"`
	Computed         bool    `json:"computed"`
}

func usageFromCostBucket(b logstore.CostAllocationBucket) *schemas.BifrostLLMUsage {
	usage := &schemas.BifrostLLMUsage{
		PromptTokens:     int(b.PromptTokens),
		CompletionTokens: int(b.CompletionTokens),
		TotalTokens:      int(b.PromptTokens + b.CompletionTokens),
	}
	if b.CachedReadTokens > 0 {
		usage.PromptTokensDetails = &schemas.ChatPromptTokensDetails{
			CachedReadTokens: int(b.CachedReadTokens),
		}
	}
	return usage
}

// preview handles GET /api/reports/standard-prices/preview. It combines the
// proposed rate with the log-aggregated usage for (provider, model) over the
// lookback window (default 30 days) so an admin can see affected requests and
// current vs proposed cost before committing a new version. The old
// proposed/active_row/window fields are preserved.
func (h *StandardPriceHandler) preview(ctx *fasthttp.RequestCtx) {
	if h.store == nil {
		SendError(ctx, fasthttp.StatusServiceUnavailable, "config store unavailable")
		return
	}
	provider := strings.ToLower(strings.TrimSpace(string(ctx.QueryArgs().Peek("provider"))))
	model := strings.TrimSpace(string(ctx.QueryArgs().Peek("model")))
	if provider == "" || model == "" {
		SendError(ctx, fasthttp.StatusBadRequest, "provider and model are required")
		return
	}
	inputRate, ok1 := parseQueryFloat(ctx, "input_cost_per_million")
	outputRate, ok2 := parseQueryFloat(ctx, "output_cost_per_million")
	if !ok1 || !ok2 {
		SendError(ctx, fasthttp.StatusBadRequest, "input_cost_per_million and output_cost_per_million are required")
		return
	}
	var cacheReadRate *float64
	if v, ok := parseQueryFloat(ctx, "cache_read_cost_per_million"); ok {
		cacheReadRate = &v
	}
	var costPerRequest *float64
	if v, ok := parseQueryFloat(ctx, "cost_per_request"); ok {
		costPerRequest = &v
	}
	window := 30 * 24 * time.Hour
	if v, ok := parseQueryInt(ctx, "lookback_days"); ok && v > 0 {
		window = time.Duration(v) * 24 * time.Hour
	}
	end := time.Now().UTC()
	start := end.Add(-window)

	active, _ := h.store.GetActiveStandardPrice(ctx, provider, model, end)
	impact := standardPricePreviewImpact{}
	proposedPrice := &tables.TableStandardPrice{
		Provider:                provider,
		Model:                   model,
		Currency:                datasheet.PricingCurrency,
		InputCostPerMillion:     inputRate,
		OutputCostPerMillion:    outputRate,
		CacheReadCostPerMillion: cacheReadRate,
		CostPerRequest:          costPerRequest,
		FXRate:                  1.0,
	}
	previewNote := "preview surfaces the proposed vs active rates; log store not configured so cost impact cannot be computed"
	if h.logStore != nil {
		filters := logstore.SearchFilters{
			StartTime: &start,
			EndTime:   &end,
			Providers: []string{provider},
			Models:    []string{model},
		}
		result, err := h.logStore.GetCostAllocationBuckets(ctx, filters, logstore.RankingDimensionProvider)
		if err != nil {
			SendError(ctx, fasthttp.StatusInternalServerError, "failed to aggregate usage for preview: "+err.Error())
			return
		}
		currentPrice := active
		if currentPrice == nil {
			if wildcard, err := h.store.GetActiveStandardPrice(ctx, provider, standardPriceWildcardModel, end); err == nil {
				currentPrice = wildcard
			}
		}
		if result != nil {
			for _, b := range result.Buckets {
				if b.Provider != provider || b.Model != model {
					continue
				}
				usage := usageFromCostBucket(b)
				impact.Requests += b.Requests
				impact.LogsAffected += b.Requests
				impact.PromptTokens += b.PromptTokens
				impact.CompletionTokens += b.CompletionTokens
				impact.CachedReadTokens += b.CachedReadTokens
				impact.CurrentCost += datasheet.StandardCostWithFallback(currentPrice, usage, b.ActualCost)
				impact.ProposedCost += datasheet.StandardCost(proposedPrice, usage)
			}
		}
		impact.Delta = impact.ProposedCost - impact.CurrentCost
		impact.Computed = true
		previewNote = "cost impact is computed from log-aggregated usage in the lookback window; current cost uses the active standard price (falling back to actual cost when unpriced)"
	}
	SendJSON(ctx, map[string]any{
		"provider":     provider,
		"model":        model,
		"currency":     datasheet.PricingCurrency,
		"proposed":     map[string]float64{"input": inputRate, "output": outputRate},
		"active_row":   active,
		"window":       map[string]any{"start": start, "end": end},
		"impact":       impact,
		"preview_note": previewNote,
	})
}

// listProfiles handles GET /api/reports/team-pricing-profiles.
func (h *StandardPriceHandler) listProfiles(ctx *fasthttp.RequestCtx) {
	if h.store == nil {
		SendError(ctx, fasthttp.StatusServiceUnavailable, "config store unavailable")
		return
	}
	rows, err := h.store.ListTeamPricingProfiles(ctx)
	if err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, "failed to list team pricing profiles: "+err.Error())
		return
	}
	SendJSON(ctx, map[string]any{"rows": rows})
}

// upsertProfile handles PUT /api/reports/team-pricing-profiles/:team_id.
func (h *StandardPriceHandler) upsertProfile(ctx *fasthttp.RequestCtx) {
	if h.store == nil {
		SendError(ctx, fasthttp.StatusServiceUnavailable, "config store unavailable")
		return
	}
	teamID := ctx.UserValue("team_id").(string)
	if teamID == "" {
		SendError(ctx, fasthttp.StatusBadRequest, "team_id is required")
		return
	}
	var req struct {
		Mode             string  `json:"mode"`
		MarginMultiplier float64 `json:"margin_multiplier"`
	}
	if err := sonic.Unmarshal(ctx.PostBody(), &req); err != nil {
		SendError(ctx, fasthttp.StatusBadRequest, "invalid request payload: "+err.Error())
		return
	}
	mode := strings.ToLower(strings.TrimSpace(req.Mode))
	if mode == "" {
		mode = tables.TeamPricingModeStandard
	}
	switch mode {
	case tables.TeamPricingModeStandard, tables.TeamPricingModeActual:
	default:
		SendError(ctx, fasthttp.StatusBadRequest, "mode must be one of standard/actual")
		return
	}
	if req.MarginMultiplier < 1.0 {
		SendError(ctx, fasthttp.StatusBadRequest, "margin_multiplier must be >= 1.0")
		return
	}
	row := &tables.TableTeamPricingProfile{
		TeamID:           teamID,
		Mode:             mode,
		MarginMultiplier: req.MarginMultiplier,
	}
	if err := h.store.UpsertTeamPricingProfile(ctx, row); err != nil {
		SendError(ctx, fasthttp.StatusBadRequest, "failed to upsert team pricing profile: "+err.Error())
		return
	}
	actor := auditAdminActor(ctx, h.store)
	persistAuditEvent(ctx, h.store, auditEvent{
		ActorType:  auditActorAdmin,
		ActorID:    actor,
		Action:     "team_pricing_profile.upsert",
		TargetType: "team_pricing_profile",
		TargetID:   teamID,
		TeamID:     teamID,
		Summary:    fmt.Sprintf("updated team pricing profile (mode=%s)", mode),
		After:      map[string]any{"team_id": teamID, "mode": mode, "margin_multiplier": req.MarginMultiplier},
	})
	SendJSON(ctx, row)
}

// deleteProfile handles DELETE /api/reports/team-pricing-profiles/:team_id
// (L-1). Removes the team's custom pricing profile and falls back to the
// shared standard_prices book. 404 when the team has no profile row.
func (h *StandardPriceHandler) deleteProfile(ctx *fasthttp.RequestCtx) {
	if h.store == nil {
		SendError(ctx, fasthttp.StatusServiceUnavailable, "config store unavailable")
		return
	}
	teamID := ctx.UserValue("team_id").(string)
	if teamID == "" {
		SendError(ctx, fasthttp.StatusBadRequest, "team_id is required")
		return
	}
	if err := h.store.DeleteTeamPricingProfile(ctx, teamID); err != nil {
		if errors.Is(err, configstore.ErrNotFound) {
			SendError(ctx, fasthttp.StatusNotFound, "team pricing profile not found")
			return
		}
		SendError(ctx, fasthttp.StatusInternalServerError, "failed to delete team pricing profile: "+err.Error())
		return
	}
	actor := auditAdminActor(ctx, h.store)
	persistAuditEvent(ctx, h.store, auditEvent{
		ActorType:  auditActorAdmin,
		ActorID:    actor,
		Action:     "team_pricing_profile.delete",
		TargetType: "team_pricing_profile",
		TargetID:   teamID,
		TeamID:     teamID,
		Summary:    "deleted team pricing profile; reverted to default standard x1.0",
		After:      map[string]any{"team_id": teamID},
	})
	SendJSON(ctx, map[string]any{"ok": true})
}

// parseQueryInt reads a query parameter as int; returns (0, false) when the
// param is absent or malformed. Shared with alerting.go so the parsing
// pattern stays consistent across handlers.
func parseQueryInt(ctx *fasthttp.RequestCtx, name string) (int, bool) {
	raw := string(ctx.QueryArgs().Peek(name))
	if raw == "" {
		return 0, false
	}
	v, err := strconv.Atoi(raw)
	if err != nil {
		return 0, false
	}
	return v, true
}

// parseQueryFloat reads a query parameter as float64.
func parseQueryFloat(ctx *fasthttp.RequestCtx, name string) (float64, bool) {
	raw := string(ctx.QueryArgs().Peek(name))
	if raw == "" {
		return 0, false
	}
	v, err := strconv.ParseFloat(raw, 64)
	if err != nil {
		return 0, false
	}
	return v, true
}
