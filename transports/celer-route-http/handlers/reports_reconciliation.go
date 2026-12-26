// Package handlers - reports_reconciliation.go implements the Phase 5 账单
// 校准 (billing reconciliation) admin API. A reconciliation batch pairs the
// gateway's Σactual (datasheet prices × observed usage, read from the log
// store) against the provider's Σactual (pulled from a usage API or an
// uploaded invoice), so an operator can see whether the cost side still
// tracks the supplier bill.
//
// Ground-truth channels (03-cost-allocation data-model §6.1):
//
//   - usage_api   — first wave is openai / anthropic / deepseek. Any other
//     provider returns "please upload an invoice" instead.
//   - invoice_upload — the fallback for Azure / Vertex / Bedrock / everything
//     else: POST a CSV to this same collection.
//
// Two invariants drive the write paths:
//
//  1. Calibration only ever touches the **cost side** (the datasheet used to
//     compute logs.cost). standard_prices — the team ledger — is never
//     modified, so a calibration can't silently re-price a customer.
//  2. Applying a batch is one-way: a batch that is already `applied` refuses
//     to run again (409), because the correction is a multiplicative delta on
//     the datasheet and a second pass would compound it.
package handlers

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/bytedance/sonic"
	"github.com/fasthttp/router"
	"github.com/pin-gou/celer-route/core/schemas"
	"github.com/pin-gou/celer-route/framework/configstore"
	"github.com/pin-gou/celer-route/framework/configstore/tables"
	"github.com/pin-gou/celer-route/framework/logstore"
	"github.com/pin-gou/celer-route/framework/modelcatalog/datasheet"
	"github.com/pin-gou/celer-route/framework/reconciliation"
	"github.com/pin-gou/celer-route/framework/sidekiq/jobs"
	"github.com/pin-gou/celer-route/transports/celer-route-http/lib"
	"github.com/valyala/fasthttp"
	"gorm.io/gorm"
)

// datasheetChatMode is the primary datasheet mode for a text model. The
// preview prefers it when several modes exist for the same (provider, model)
// — the correction ratio is the same for all of them, so picking "chat"
// keeps the before/after numbers comparable across batches.
const datasheetChatMode = "chat"

// maxReasonableRatio is the sanity ceiling for provider/gateway cost ratio
// (M-4). A ratio beyond 5× almost always means the wrong invoice was
// uploaded (mismatched period/provider) or the usage API returned garbage —
// applying it would scale every datasheet row by a nonsense factor. The
// preview refuses to apply in that case and leaves the datasheet untouched.
const maxReasonableRatio = 5.0

// maxInvoiceUploadBytes caps the raw invoice CSV upload at 10 MB (H-3).
// The gateway's default body cap is far larger (100 MB); a malformed
// multipart upload should not drag that whole budget into memory.
const maxInvoiceUploadBytes = 10 << 20

// maxInvoiceUploadRows caps a single invoice at 50k data rows. Supplier
// invoices for a month of a provider fit comfortably under this; anything
// beyond it is either a multi-month dump or a botched export.
const maxInvoiceUploadRows = 50_000

// ReconciliationStore is the narrow configstore surface this handler needs.
// Declared as an interface so tests can drive the handler without a DB.
type ReconciliationStore interface {
	ListReconciliations(ctx context.Context, params configstore.ReconciliationQueryParams) ([]tables.TableBillingReconciliation, int64, error)
	GetReconciliationByID(ctx context.Context, id string) (*tables.TableBillingReconciliation, error)
	ListReconciliationItems(ctx context.Context, reconciliationID string) ([]tables.TableBillingReconItem, error)
	CreateReconciliation(ctx context.Context, row *tables.TableBillingReconciliation, items []tables.TableBillingReconItem) error
	UpdateReconciliation(ctx context.Context, row *tables.TableBillingReconciliation) error
	FindReusableReconciliation(ctx context.Context, provider string, start, end time.Time) (*tables.TableBillingReconciliation, error)
	ReplaceReconciliationItemsTx(ctx context.Context, batch *tables.TableBillingReconciliation, items []tables.TableBillingReconItem) error
	// ApplyReconciliationTx commits the corrected datasheet rows and the
	// batch's `applied` flip in one transaction (H-2). correctedRows are the
	// full, already-scaled datasheet rows; the store performs no pricing
	// arithmetic of its own.
	ApplyReconciliationTx(ctx context.Context, row *tables.TableBillingReconciliation, correctedRows []tables.TableModelPricing) error
}

// ReconciliationDatasheetStore is the cost-side slice used by preview/apply.
// Kept separate from ReconciliationStore so a build without a datasheet
// (read-only deployments) still serves list/run/detail.
type ReconciliationDatasheetStore interface {
	GetModelPrices(ctx context.Context) ([]tables.TableModelPricing, error)
	UpsertModelPrices(ctx context.Context, pricing *tables.TableModelPricing, tx ...*gorm.DB) error
}

// PricingReloader is the narrow slice of ModelCatalog apply needs so a
// calibration lands in the hot-path pricing cache without re-reading it from
// disk on every request. A nil reloader is tolerated: the response reports
// that the cache was not reloaded instead of failing the committed apply.
type PricingReloader interface {
	ReloadPricing(ctx context.Context) error
}

// ReportsReconciliationHandler serves /api/reports/reconciliations*. The
// store is required; the log store, datasheet store and pricing reloader are
// optional and degrade to empty/annotated responses.
type ReportsReconciliationHandler struct {
	store     ReconciliationStore
	logStore  logstore.LogStore
	datasheet ReconciliationDatasheetStore
	usage     jobs.UsageAPIClient
	// usageAPI is the P4c rich provider usage API client. Nil (or all
	// providers disabled) preserves the legacy degraded behavior.
	usageAPI *reconciliation.Client
	reloader PricingReloader
}

// NewReportsReconciliationHandler builds the handler. logStore supplies the
// gateway-side Σactual; usage may be nil (Phase 5 ships the data path, the
// per-provider usage clients land as they are credentialed) — the run
// endpoint then records the gateway half as a pending batch. pricingReloader
// may be nil in deployments without a ModelCatalog.
func NewReportsReconciliationHandler(
	store ReconciliationStore,
	logStore logstore.LogStore,
	datasheetStore ReconciliationDatasheetStore,
	usage jobs.UsageAPIClient,
	pricingReloader PricingReloader,
) *ReportsReconciliationHandler {
	return &ReportsReconciliationHandler{
		store:     store,
		logStore:  logStore,
		datasheet: datasheetStore,
		usage:     usage,
		reloader:  pricingReloader,
	}
}

// SetUsageClient wires the opt-in provider usage API client. Called by the
// server with the config.json-backed client; tests may leave it nil.
func (h *ReportsReconciliationHandler) SetUsageClient(client *reconciliation.Client) {
	if h != nil {
		h.usageAPI = client
	}
}

func (h *ReportsReconciliationHandler) usageClientStatus() reconciliation.Status {
	if h != nil && h.usageAPI != nil {
		return h.usageAPI.Status()
	}
	// Legacy path (no config-backed client): synthesize additive status
	// metadata while keeping usage_api_available driven by the legacy seam.
	st := reconciliation.Status{
		GlobalEnabled:   h != nil && h.usage != nil,
		DefaultDisabled: true,
		ConfigSource:    "config.json",
		ConfigEditable:  false,
		Currency:        datasheet.PricingCurrency,
		Providers:       make([]reconciliation.ProviderStatus, 0, 3),
		Schedule: reconciliation.ScheduleStatus{
			Enabled:         false,
			Period:          reconciliation.SchedulePeriodPreviousMonth,
			IntervalSeconds: reconciliation.DefaultScheduleIntervalSeconds,
			DefaultDisabled: true,
		},
	}
	for _, provider := range reconciliation.SupportedProviders() {
		ps := reconciliation.ProviderStatus{
			Provider: provider,
			Status:   "disabled",
		}
		if h != nil && h.usage != nil {
			ps.Enabled = true
			ps.Configured = true
			ps.Status = "enabled"
			st.EnabledProviders = append(st.EnabledProviders, provider)
		}
		st.Providers = append(st.Providers, ps)
	}
	return st
}

// RegisterRoutes mounts the reconciliation surface. All admin-only via the
// router-level auth middleware.
func (h *ReportsReconciliationHandler) RegisterRoutes(r *router.Router, middlewares ...schemas.BifrostHTTPMiddleware) {
	r.GET("/api/reports/reconciliations", lib.ChainMiddlewares(h.list, middlewares...))
	r.GET("/api/reports/reconciliations/capabilities", lib.ChainMiddlewares(h.capabilities, middlewares...))
	r.POST("/api/reports/reconciliations", lib.ChainMiddlewares(h.upload, middlewares...))
	r.POST("/api/reports/reconciliations/run", lib.ChainMiddlewares(h.run, middlewares...))
	r.POST("/api/reports/reconciliations/manual", lib.ChainMiddlewares(h.manual, middlewares...))
	r.GET("/api/reports/reconciliations/{id}", lib.ChainMiddlewares(h.detail, middlewares...))
	r.GET("/api/reports/reconciliations/{id}/export", lib.ChainMiddlewares(h.export, middlewares...))
	r.POST("/api/reports/reconciliations/{id}/preview", lib.ChainMiddlewares(h.preview, middlewares...))
	r.POST("/api/reports/reconciliations/{id}/apply", lib.ChainMiddlewares(h.apply, middlewares...))
}

// capabilities reports which provider-side ground-truth channels this build
// can actually use. It is derived from runtime wiring (whether a usage API
// client was injected), never from a config flag: with no usage client the UI
// can hide the run affordance and steer the operator to invoice upload or
// manual entry instead of handing them an empty pending batch.
func (h *ReportsReconciliationHandler) capabilities(ctx *fasthttp.RequestCtx) {
	status := h.usageClientStatus()
	legacyUsageAvailable := h.usage != nil && (h.usageAPI == nil || !h.usageAPI.HasEnabledProviders())
	usageAvailable := len(status.EnabledProviders) > 0 || legacyUsageAvailable
	providers := []string{
		tables.ReconciliationProviderOpenAI,
		tables.ReconciliationProviderAnthropic,
		tables.ReconciliationProviderDeepSeek,
	}
	configuredProviders := append([]string(nil), status.EnabledProviders...)
	if legacyUsageAvailable && len(configuredProviders) == 0 {
		configuredProviders = append(configuredProviders, providers...)
	}
	recommendedSources := []string{
		tables.ReconciliationSourceInvoice,
		tables.ReconciliationSourceManual,
	}
	recommendedSource := tables.ReconciliationSourceInvoice
	note := "usage API client is not configured in this build; upload an invoice CSV or enter provider costs manually (source=manual) to complete a reconciliation"
	if usageAvailable {
		recommendedSource = tables.ReconciliationSourceUsageAPI
		recommendedSources = append([]string{tables.ReconciliationSourceUsageAPI}, recommendedSources...)
		note = "usage API client is configured for the first-wave providers; invoice upload and manual entry remain available as fallbacks"
	}
	SendJSON(ctx, map[string]any{
		"usage_api_available":            usageAvailable,
		"usage_api_providers":            providers,
		"configured_usage_api_providers": configuredProviders,
		"usage_api_clients":              status.Providers,
		"usage_api_global_enabled":       status.GlobalEnabled,
		"usage_api_config_source":        status.ConfigSource,
		"usage_api_config_editable":      status.ConfigEditable,
		"usage_api_default_disabled":     status.DefaultDisabled,
		"schedule":                       status.Schedule,
		"invoice_upload_supported":       true,
		"manual_supported":               true,
		"recommended_source":             recommendedSource,
		"recommended_sources":            recommendedSources,
		"currency":                       datasheet.PricingCurrency,
		"note":                           note,
	})
}

// reconciliationRunRequest is the POST …/run body. `period` is a calendar
// month ("2026-09") or an RFC3339 / YYYY-MM-DD range via period_start +
// period_end. Exactly one of the two forms is required.
type reconciliationRunRequest struct {
	Provider    string `json:"provider"`
	Period      string `json:"period,omitempty"`
	PeriodStart string `json:"period_start,omitempty"`
	PeriodEnd   string `json:"period_end,omitempty"`
	// Reason is an optional operator rationale recorded in the audit trail.
	Reason string `json:"reason,omitempty"`
}

func (h *ReportsReconciliationHandler) list(ctx *fasthttp.RequestCtx) {
	params := configstore.ReconciliationQueryParams{
		Provider: string(ctx.QueryArgs().Peek("provider")),
		Status:   string(ctx.QueryArgs().Peek("status")),
		Source:   string(ctx.QueryArgs().Peek("source")),
	}
	if v, ok := parseQueryInt(ctx, "limit"); ok {
		params.Limit = v
	}
	if v, ok := parseQueryInt(ctx, "offset"); ok {
		params.Offset = v
	}
	if params.Limit <= 0 || params.Limit > 500 {
		params.Limit = 100
	}
	if start, ok := parseQueryTime(ctx, "period_start"); ok {
		params.PeriodStart = start
	}
	if end, ok := parseQueryTime(ctx, "period_end"); ok {
		params.PeriodEnd = end
	}
	rows, total, err := h.store.ListReconciliations(ctx, params)
	if err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, "list reconciliations: "+err.Error())
		return
	}
	SendJSON(ctx, map[string]any{
		"reconciliations": rows,
		"total":           total,
		"limit":           params.Limit,
		"offset":          params.Offset,
		"currency":        datasheet.PricingCurrency,
	})
}

// run triggers one calibration. It executes the job inline (rather than
// enqueueing) so the response carries the freshly written batch — an
// operator triggering a recalibration by hand needs the delta, not a queue
// receipt.
func (h *ReportsReconciliationHandler) run(ctx *fasthttp.RequestCtx) {
	var req reconciliationRunRequest
	if err := sonic.Unmarshal(ctx.PostBody(), &req); err != nil {
		SendError(ctx, fasthttp.StatusBadRequest, "invalid JSON body: "+err.Error())
		return
	}
	provider := strings.ToLower(strings.TrimSpace(req.Provider))
	if provider == "" {
		SendError(ctx, fasthttp.StatusBadRequest, "provider is required")
		return
	}
	start, end, ok := h.parseRunPeriod(ctx, req)
	if !ok {
		return
	}
	if h.logStore == nil {
		SendError(ctx, fasthttp.StatusServiceUnavailable, "log store not configured; cannot compute the gateway side")
		return
	}

	var richClient reconciliation.UsageClient
	if h.usageAPI != nil && h.usageAPI.HasEnabledProviders() {
		richClient = h.usageAPI
	}
	jobCtx := context.Background()
	metaJSON, err := jobs.RunReconciliationNowWithUsage(jobCtx, h.store, h.logStore, h.usage, richClient, provider, start, end)
	if err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, "run reconciliation: "+err.Error())
		return
	}
	meta := map[string]any{}
	_ = json.Unmarshal([]byte(metaJSON), &meta)
	batchID, _ := meta["id"].(string)
	batch, _ := h.store.GetReconciliationByID(ctx, batchID)

	status, _ := meta["status"].(string)
	usageConfigured := false
	switch {
	case richClient != nil:
		usageConfigured = richClient.SupportsProvider(provider)
	case h.usage != nil:
		usageConfigured = true
	}
	errorSummary, _ := meta["error_summary"].(string)
	if errorSummary != "" {
		errorSummary = reconciliation.SanitizeErrorText(errorSummary)
	}
	reused, _ := meta["reused"].(bool)
	skipped, _ := meta["skipped"].(bool)
	resp := map[string]any{
		"id":                      batchID,
		"provider":                provider,
		"period":                  map[string]any{"start": start, "end": end},
		"status":                  status,
		"source":                  tables.ReconciliationSourceUsageAPI,
		"result":                  meta,
		"currency":                datasheet.PricingCurrency,
		"reconciliation":          batch,
		"usage_api_configured":    usageConfigured,
		"requires_invoice_upload": false,
		"reused":                  reused,
		"skipped":                 skipped,
	}
	switch {
	case status == tables.ReconciliationStatusUnsupported:
		// The whole point of the first-wave list: an operator asking for a
		// provider we can't pull from must be told to upload the invoice,
		// not handed a silent empty batch.
		resp["requires_invoice_upload"] = true
		resp["message"] = fmt.Sprintf(
			"provider %q has no usage API in the first wave; upload an invoice CSV via POST /api/reports/reconciliations or enter provider costs manually via POST /api/reports/reconciliations/manual",
			provider)
	case status == tables.ReconciliationStatusError && errorSummary != "":
		// Real client failure: the gateway side is captured as an error batch
		// with a sanitized summary that can be retried (run again) or
		// completed via invoice/manual upload.
		resp["requires_invoice_upload"] = true
		resp["error_summary"] = errorSummary
		resp["message"] = "usage API request failed: " + errorSummary + "; gateway side was captured — retry the run or upload an invoice CSV / enter provider costs manually to complete the calibration"
	case !usageConfigured:
		// First-wave provider, but this build has no usage client wired: the
		// gateway half is captured as a pending batch. Say so explicitly so
		// the operator knows to complete it via invoice/manual instead of
		// mistaking the pending row for a finished calibration.
		resp["requires_invoice_upload"] = true
		if richClient != nil {
			resp["message"] = fmt.Sprintf("usage API credentials are not configured for provider %q; the gateway side was captured — upload an invoice CSV, enter provider costs manually, or configure reconciliation.usage_api credentials to complete the calibration", provider)
		} else {
			resp["message"] = "usage API client is not configured in this build; the gateway side was captured — upload an invoice CSV or enter provider costs manually to complete the calibration"
		}
	}

	// Audit the manual/API run trigger (credentials and raw provider bill
	// details are never included). Scheduled runs write their own
	// system-actor audit rows inside the sidekiq job.
	if h.store != nil {
		if writer, ok := any(h.store).(auditLogStore); ok && writer != nil {
			fullStore := auditStoreFrom(h.store)
			actor := ""
			if fullStore != nil {
				actor = auditAdminActor(ctx, fullStore)
			}
			outcome := auditOutcomeOK
			if status == tables.ReconciliationStatusError || status == tables.ReconciliationStatusUnsupported {
				outcome = auditOutcomeFail
			}
			logAudit("reconciliation.run", auditActorAdmin, actor, outcome,
				"provider", provider, "status", status, "reconciliation_id", batchID)
			runReason := strings.TrimSpace(req.Reason)
			runSummary := fmt.Sprintf("ran reconciliation for %s (%s): %s", provider, start.UTC().Format("2006-01"), status)
			if runReason != "" {
				runSummary += " reason: " + runReason
			}
			runAfter := map[string]any{
				"provider":          provider,
				"status":            status,
				"source":            tables.ReconciliationSourceUsageAPI,
				"reconciliation_id": batchID,
				"outcome":           outcome,
				"period_start":      start.UTC().Format(time.RFC3339),
				"period_end":        end.UTC().Format(time.RFC3339),
			}
			if runReason != "" {
				runAfter["reason"] = runReason
			}
			persistAuditEvent(ctx, writer, auditEvent{
				ActorType:  auditActorAdmin,
				ActorID:    actor,
				Action:     "reconciliation.run",
				TargetType: "billing_reconciliation",
				TargetID:   batchID,
				Summary:    runSummary,
				Before: map[string]any{
					"provider":     provider,
					"period_start": start.UTC().Format(time.RFC3339),
					"period_end":   end.UTC().Format(time.RFC3339),
				},
				After: runAfter,
			})
		}
	}
	SendJSON(ctx, resp)
}

// parseRunPeriod resolves the run body's period into a half-open UTC window.
// `period: "2026-09"` means [2026-09-01, 2026-10-01); the explicit
// period_start/period_end pair wins when both are present.
func (h *ReportsReconciliationHandler) parseRunPeriod(ctx *fasthttp.RequestCtx, req reconciliationRunRequest) (time.Time, time.Time, bool) {
	if strings.TrimSpace(req.PeriodStart) != "" || strings.TrimSpace(req.PeriodEnd) != "" {
		if strings.TrimSpace(req.PeriodStart) == "" || strings.TrimSpace(req.PeriodEnd) == "" {
			SendError(ctx, fasthttp.StatusBadRequest, "period_start and period_end must be provided together")
			return time.Time{}, time.Time{}, false
		}
		start, err := parseReportTime(req.PeriodStart)
		if err != nil {
			SendError(ctx, fasthttp.StatusBadRequest, "invalid period_start: "+err.Error())
			return time.Time{}, time.Time{}, false
		}
		end, err := parseReportTime(req.PeriodEnd)
		if err != nil {
			SendError(ctx, fasthttp.StatusBadRequest, "invalid period_end: "+err.Error())
			return time.Time{}, time.Time{}, false
		}
		if !start.Before(end) {
			SendError(ctx, fasthttp.StatusBadRequest, "period_start must be before period_end")
			return time.Time{}, time.Time{}, false
		}
		return start.UTC(), end.UTC(), true
	}
	period := strings.TrimSpace(req.Period)
	if period == "" {
		SendError(ctx, fasthttp.StatusBadRequest, "period (YYYY-MM) or period_start + period_end is required")
		return time.Time{}, time.Time{}, false
	}
	month, err := time.Parse("2006-01", period)
	if err != nil {
		SendError(ctx, fasthttp.StatusBadRequest, "invalid period %q; want YYYY-MM or period_start + period_end")
		return time.Time{}, time.Time{}, false
	}
	start := time.Date(month.Year(), month.Month(), 1, 0, 0, 0, 0, time.UTC)
	return start, start.AddDate(0, 1, 0), true
}

func (h *ReportsReconciliationHandler) detail(ctx *fasthttp.RequestCtx) {
	id, ok := reconciliationIDFromCtx(ctx)
	if !ok {
		return
	}
	batch, err := h.store.GetReconciliationByID(ctx, id)
	if err != nil {
		writeReconciliationLookupError(ctx, err)
		return
	}
	items, err := h.store.ListReconciliationItems(ctx, id)
	if err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, "list reconciliation items: "+err.Error())
		return
	}
	SendJSON(ctx, map[string]any{
		"reconciliation": batch,
		"items":          items,
		"currency":       datasheet.PricingCurrency,
	})
}

// export streams one reconciliation batch (overview row + per-model items) as
// CSV for offline accounting / audit. Admin-only via the router middleware.
func (h *ReportsReconciliationHandler) export(ctx *fasthttp.RequestCtx) {
	id, ok := reconciliationIDFromCtx(ctx)
	if !ok {
		return
	}
	batch, err := h.store.GetReconciliationByID(ctx, id)
	if err != nil {
		writeReconciliationLookupError(ctx, err)
		return
	}
	items, err := h.store.ListReconciliationItems(ctx, id)
	if err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, "list reconciliation items: "+err.Error())
		return
	}
	ctx.Response.Header.Set("Content-Type", "text/csv; charset=utf-8")
	ctx.Response.Header.Set("Content-Disposition",
		fmt.Sprintf("attachment; filename=reconciliation-%s-%s.csv", batch.ID, time.Now().UTC().Format("20060102")))
	w := csv.NewWriter(ctx)
	_ = w.Write([]string{
		"section", "reconciliation_id", "provider", "model", "period_start", "period_end",
		"source", "status", "gateway_cost", "provider_cost", "delta",
		"gateway_requests", "gateway_tokens", "provider_requests", "provider_tokens",
		"token_delta_pct", "price_delta_pct", "notes",
	})
	_ = w.Write([]string{
		"batch",
		batch.ID,
		batch.Provider,
		"",
		batch.PeriodStart.UTC().Format(time.RFC3339),
		batch.PeriodEnd.UTC().Format(time.RFC3339),
		batch.Source,
		batch.Status,
		strconv.FormatFloat(batch.GatewayCost, 'f', 10, 64),
		strconv.FormatFloat(batch.ProviderCost, 'f', 10, 64),
		strconv.FormatFloat(batch.Delta, 'f', 10, 64),
		"", "", "", "", "", "",
		func() string {
			if batch.Notes == nil {
				return ""
			}
			return *batch.Notes
		}(),
	})
	for i := range items {
		it := items[i]
		_ = w.Write([]string{
			"item",
			batch.ID,
			batch.Provider,
			it.Model,
			"", "", "", "",
			strconv.FormatFloat(it.GatewayCost, 'f', 10, 64),
			strconv.FormatFloat(it.ProviderCost, 'f', 10, 64),
			strconv.FormatFloat(it.ProviderCost-it.GatewayCost, 'f', 10, 64),
			strconv.FormatInt(it.GatewayRequests, 10),
			strconv.FormatInt(it.GatewayTokens, 10),
			strconv.FormatInt(it.ProviderRequests, 10),
			strconv.FormatInt(it.ProviderTokens, 10),
			optionalFloatCell(it.TokenDeltaPct),
			optionalFloatCell(it.PriceDeltaPct),
			"",
		})
	}
	w.Flush()
}

func optionalFloatCell(v *float64) string {
	if v == nil {
		return ""
	}
	return strconv.FormatFloat(*v, 'f', 4, 64)
}

// upload accepts a supplier invoice CSV as the ground-truth side of a batch.
// This is the only path for providers outside the first wave (Azure / Vertex
// / Bedrock / …).
//
// CSV shape: a header row plus one row per (model, requests, tokens, cost).
// Header aliases are accepted for the cost column (`cost`, `cost_usd`,
// `amount`, `usd`) because every supplier exports a slightly different name.
func (h *ReportsReconciliationHandler) upload(ctx *fasthttp.RequestCtx) {
	provider := strings.ToLower(strings.TrimSpace(string(ctx.QueryArgs().Peek("provider"))))
	period := strings.TrimSpace(string(ctx.QueryArgs().Peek("period")))
	if form, err := ctx.MultipartForm(); err == nil && form != nil {
		if v := firstFormValue(form.Value["provider"]); v != "" {
			provider = strings.ToLower(strings.TrimSpace(v))
		}
		if v := firstFormValue(form.Value["period"]); v != "" {
			period = strings.TrimSpace(v)
		}
	}
	if provider == "" {
		SendError(ctx, fasthttp.StatusBadRequest, "provider is required (form field or ?provider=)")
		return
	}
	fileHeader, err := ctx.FormFile("file")
	if err != nil {
		SendError(ctx, fasthttp.StatusBadRequest, "file is required for invoice upload")
		return
	}
	f, err := fileHeader.Open()
	if err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, "open upload")
		return
	}
	defer f.Close()
	// H-3: bound the upload — 10 MB raw bytes, 50k data rows. io.LimitReader
	// reads one byte past the cap so we can distinguish "over the limit"
	// from "exactly the limit"; the size check below then rejects.
	body, err := io.ReadAll(io.LimitReader(f, maxInvoiceUploadBytes+1))
	if err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, "read upload")
		return
	}
	if len(body) > maxInvoiceUploadBytes {
		SendError(ctx, fasthttp.StatusRequestEntityTooLarge, fmt.Sprintf("invoice CSV exceeds the %d MB size limit", maxInvoiceUploadBytes/(1<<20)))
		return
	}
	records, err := parseInvoiceCSV(body)
	if err != nil {
		SendError(ctx, fasthttp.StatusBadRequest, "invalid invoice CSV: "+err.Error())
		return
	}
	if len(records) == 0 {
		SendError(ctx, fasthttp.StatusBadRequest, "invoice CSV has no data rows")
		return
	}
	if len(records) > maxInvoiceUploadRows {
		SendError(ctx, fasthttp.StatusRequestEntityTooLarge, fmt.Sprintf("invoice CSV exceeds the %d data-row limit", maxInvoiceUploadRows))
		return
	}

	start, end, ok := h.periodForUpload(ctx, period)
	if !ok {
		return
	}

	row, items, matched, reused, err := h.persistProviderBatch(ctx, provider, tables.ReconciliationSourceInvoice, start, end, records)
	if err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, "persist reconciliation: "+err.Error())
		return
	}
	SendJSONWithStatus(ctx, map[string]any{
		"reconciliation":    row,
		"reconciliation_id": row.ID,
		"reused":            reused,
		"items":             items,
		"matched_models":    matched,
		"rows":              len(records),
		"currency":          datasheet.PricingCurrency,
	}, fasthttp.StatusCreated)
}

// reconciliationManualRequest is the JSON body for POST
// /api/reports/reconciliations/manual. It accepts the same period forms as
// run (YYYY-MM or period_start + period_end), with the period optional like
// the invoice upload path (missing period = current UTC calendar month).
type reconciliationManualRequest struct {
	Provider    string                     `json:"provider"`
	Period      string                     `json:"period,omitempty"`
	PeriodStart string                     `json:"period_start,omitempty"`
	PeriodEnd   string                     `json:"period_end,omitempty"`
	Items       []reconciliationManualItem `json:"items"`
}

type reconciliationManualItem struct {
	Model            string  `json:"model"`
	ProviderRequests int64   `json:"provider_requests,omitempty"`
	ProviderTokens   int64   `json:"provider_tokens,omitempty"`
	ProviderCost     float64 `json:"provider_cost"`
}

// manual accepts operator-entered provider-side totals as an alternative to
// an invoice CSV. It shares the upload path's gateway matching, percentage
// deltas, period-reuse and status logic; only the source tag differs.
func (h *ReportsReconciliationHandler) manual(ctx *fasthttp.RequestCtx) {
	body := ctx.PostBody()
	if len(body) > maxInvoiceUploadBytes {
		SendError(ctx, fasthttp.StatusRequestEntityTooLarge,
			fmt.Sprintf("manual reconciliation payload exceeds the %d MB size limit", maxInvoiceUploadBytes/(1<<20)))
		return
	}
	var req reconciliationManualRequest
	if err := sonic.Unmarshal(body, &req); err != nil {
		SendError(ctx, fasthttp.StatusBadRequest, "invalid JSON body: "+err.Error())
		return
	}
	provider := strings.ToLower(strings.TrimSpace(req.Provider))
	if provider == "" {
		SendError(ctx, fasthttp.StatusBadRequest, "provider is required")
		return
	}
	start, end, ok := h.parseManualPeriod(ctx, req)
	if !ok {
		return
	}
	if len(req.Items) == 0 {
		SendError(ctx, fasthttp.StatusBadRequest, "items is required and must contain at least one row")
		return
	}
	if len(req.Items) > maxInvoiceUploadRows {
		SendError(ctx, fasthttp.StatusRequestEntityTooLarge,
			fmt.Sprintf("manual reconciliation exceeds the %d data-row limit", maxInvoiceUploadRows))
		return
	}
	records := make([]invoiceRecord, 0, len(req.Items))
	for i, item := range req.Items {
		model := strings.TrimSpace(item.Model)
		if model == "" {
			SendError(ctx, fasthttp.StatusBadRequest, fmt.Sprintf("items[%d]: model is required", i))
			return
		}
		if item.ProviderRequests < 0 {
			SendError(ctx, fasthttp.StatusBadRequest, fmt.Sprintf("items[%d]: provider_requests must be non-negative", i))
			return
		}
		if item.ProviderTokens < 0 {
			SendError(ctx, fasthttp.StatusBadRequest, fmt.Sprintf("items[%d]: provider_tokens must be non-negative", i))
			return
		}
		if item.ProviderCost < 0 || math.IsNaN(item.ProviderCost) || math.IsInf(item.ProviderCost, 0) {
			SendError(ctx, fasthttp.StatusBadRequest, fmt.Sprintf("items[%d]: provider_cost must be a non-negative number", i))
			return
		}
		records = append(records, invoiceRecord{
			Model:    model,
			Requests: item.ProviderRequests,
			Tokens:   item.ProviderTokens,
			Cost:     item.ProviderCost,
		})
	}
	row, items, matched, reused, err := h.persistProviderBatch(ctx, provider, tables.ReconciliationSourceManual, start, end, records)
	if err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, "persist reconciliation: "+err.Error())
		return
	}
	SendJSONWithStatus(ctx, map[string]any{
		"reconciliation":    row,
		"reconciliation_id": row.ID,
		"reused":            reused,
		"items":             items,
		"matched_models":    matched,
		"rows":              len(records),
		"source":            tables.ReconciliationSourceManual,
		"currency":          datasheet.PricingCurrency,
	}, fasthttp.StatusCreated)
}

// parseManualPeriod resolves the optional period for a manual submission.
// Explicit period_start/period_end wins, then YYYY-MM, then the current UTC
// calendar month (matching the invoice upload default).
func (h *ReportsReconciliationHandler) parseManualPeriod(ctx *fasthttp.RequestCtx, req reconciliationManualRequest) (time.Time, time.Time, bool) {
	if strings.TrimSpace(req.PeriodStart) != "" || strings.TrimSpace(req.PeriodEnd) != "" {
		if strings.TrimSpace(req.PeriodStart) == "" || strings.TrimSpace(req.PeriodEnd) == "" {
			SendError(ctx, fasthttp.StatusBadRequest, "period_start and period_end must be provided together")
			return time.Time{}, time.Time{}, false
		}
		start, err := parseReportTime(req.PeriodStart)
		if err != nil {
			SendError(ctx, fasthttp.StatusBadRequest, "invalid period_start: "+err.Error())
			return time.Time{}, time.Time{}, false
		}
		end, err := parseReportTime(req.PeriodEnd)
		if err != nil {
			SendError(ctx, fasthttp.StatusBadRequest, "invalid period_end: "+err.Error())
			return time.Time{}, time.Time{}, false
		}
		if !start.Before(end) {
			SendError(ctx, fasthttp.StatusBadRequest, "period_start must be before period_end")
			return time.Time{}, time.Time{}, false
		}
		return start.UTC(), end.UTC(), true
	}
	period := strings.TrimSpace(req.Period)
	if period == "" {
		now := time.Now().UTC()
		start := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
		return start, start.AddDate(0, 1, 0), true
	}
	month, err := time.Parse("2006-01", period)
	if err != nil {
		SendError(ctx, fasthttp.StatusBadRequest, "invalid period "+strconv.Quote(period)+"; want YYYY-MM or period_start + period_end")
		return time.Time{}, time.Time{}, false
	}
	start := time.Date(month.Year(), month.Month(), 1, 0, 0, 0, 0, time.UTC)
	return start, start.AddDate(0, 1, 0), true
}

// persistProviderBatch is the shared write path for invoice upload and manual
// entry. It prefers completing an existing degraded usage_api batch for the
// exact (provider, period) window (preserving its id and stored gateway-side
// data) rather than minting a duplicate batch; when none exists it creates a
// new batch. The caller supplies the provider-side records; gateway fields,
// percentage deltas, totals and status are derived here identically for both
// sources.
func (h *ReportsReconciliationHandler) persistProviderBatch(
	ctx *fasthttp.RequestCtx,
	provider, source string,
	start, end time.Time,
	records []invoiceRecord,
) (*tables.TableBillingReconciliation, []tables.TableBillingReconItem, int, bool, error) {
	if h.store == nil {
		return nil, nil, 0, false, errors.New("reconciliation store not configured")
	}
	var existing *tables.TableBillingReconciliation
	var existingItems []tables.TableBillingReconItem
	reusable, err := h.store.FindReusableReconciliation(ctx, provider, start, end)
	if err != nil {
		return nil, nil, 0, false, err
	}
	if reusable != nil {
		existing = reusable
		existingItems, err = h.store.ListReconciliationItems(ctx, reusable.ID)
		if err != nil {
			return nil, nil, 0, false, err
		}
	}

	// Recompute the gateway side when a log store is available so a fresh
	// batch and a reused batch compare against the same source of truth, then
	// overlay the stored gateway data from the reusable batch: the pending
	// batch's captured gateway side must never be lost or zeroed by a later
	// upload.
	gatewayByModel, err := h.gatewayByModel(ctx, provider, start, end)
	if err != nil {
		return nil, nil, 0, false, fmt.Errorf("read gateway side: %w", err)
	}
	for _, old := range existingItems {
		if old.GatewayRequests != 0 || old.GatewayTokens != 0 || old.GatewayCost != 0 {
			gatewayByModel[old.Model] = gatewayModel{
				Count:  old.GatewayRequests,
				Tokens: old.GatewayTokens,
				Cost:   old.GatewayCost,
			}
		}
	}

	row := existing
	if row == nil {
		row = &tables.TableBillingReconciliation{
			Provider:    provider,
			PeriodStart: start,
			PeriodEnd:   end,
		}
	}
	row.Source = source
	row.ProviderCost = 0
	row.GatewayCost = 0
	row.Delta = 0
	row.Notes = nil

	items := make([]tables.TableBillingReconItem, 0, len(records)+len(existingItems))
	seen := make(map[string]bool, len(records))
	var matched int
	for _, rec := range records {
		item := tables.TableBillingReconItem{
			Model:            rec.Model,
			ProviderRequests: rec.Requests,
			ProviderTokens:   rec.Tokens,
			ProviderCost:     rec.Cost,
		}
		if g, ok := gatewayByModel[rec.Model]; ok {
			item.GatewayRequests = g.Count
			item.GatewayTokens = g.Tokens
			item.GatewayCost = g.Cost
			matched++
		}
		if item.GatewayTokens > 0 && item.ProviderTokens > 0 {
			d := (float64(item.ProviderTokens-item.GatewayTokens) / float64(item.GatewayTokens)) * 100
			item.TokenDeltaPct = &d
		}
		if item.GatewayCost > 0 && item.ProviderCost > 0 {
			d := ((item.ProviderCost - item.GatewayCost) / item.GatewayCost) * 100
			item.PriceDeltaPct = &d
		}
		row.ProviderCost += item.ProviderCost
		row.GatewayCost += item.GatewayCost
		seen[rec.Model] = true
		items = append(items, item)
	}
	// Keep gateway-only models from the reusable pending batch so their
	// gateway spend remains visible instead of vanishing when the invoice
	// covers only a subset of models.
	for _, old := range existingItems {
		if seen[old.Model] {
			continue
		}
		item := tables.TableBillingReconItem{
			Model:           old.Model,
			GatewayRequests: old.GatewayRequests,
			GatewayTokens:   old.GatewayTokens,
			GatewayCost:     old.GatewayCost,
		}
		row.GatewayCost += item.GatewayCost
		seen[old.Model] = true
		items = append(items, item)
	}
	row.Delta = row.ProviderCost - row.GatewayCost
	if matched == 0 {
		// Nothing on the provider side matched a gateway model: the batch is
		// recorded but flagged, because applying it would be meaningless.
		row.Status = tables.ReconciliationStatusError
		notes := fmt.Sprintf("no %s row matched a gateway model in this period; check the model column and the period", providerSourceLabel(source))
		row.Notes = &notes
	} else {
		row.Status = tables.ReconciliationStatusMatched
		if existing != nil {
			note := fmt.Sprintf("provider side supplied via %s; gateway side preserved from existing %s batch", source, tables.ReconciliationSourceUsageAPI)
			row.Notes = &note
		}
	}

	reused := existing != nil
	if reused {
		if err := h.store.ReplaceReconciliationItemsTx(ctx, row, items); err != nil {
			return nil, nil, 0, false, err
		}
		return row, items, matched, true, nil
	}
	if err := h.store.CreateReconciliation(ctx, row, items); err != nil {
		return nil, nil, 0, false, err
	}
	return row, items, matched, false, nil
}

func providerSourceLabel(source string) string {
	if source == tables.ReconciliationSourceManual {
		return "manual"
	}
	return "invoice"
}

// previewCorrection is the dry-run answer: which datasheet rows would move,
// by how much, and how many historical log rows the change implies. It
// applies nothing.
type previewCorrection struct {
	ReconciliationID string                `json:"reconciliation_id"`
	DryRun           bool                  `json:"dry_run"`
	CanApply         bool                  `json:"can_apply"`
	BlockedReason    string                `json:"blocked_reason,omitempty"`
	CorrectionRatio  float64               `json:"correction_ratio"`
	Changes          []datasheetCorrection `json:"datasheet_changes"`
	LogsAffected     int64                 `json:"logs_affected"`
	Note             string                `json:"note,omitempty"`
}

// datasheetCorrection is one (provider, model, mode) row's before/after. The
// costs are per-token (the datasheet's unit), not per-million.
type datasheetCorrection struct {
	Provider      string  `json:"provider"`
	Model         string  `json:"model"`
	Mode          string  `json:"mode"`
	InputBefore   float64 `json:"input_cost_per_token_before"`
	InputAfter    float64 `json:"input_cost_per_token_after"`
	OutputBefore  float64 `json:"output_cost_per_token_before"`
	OutputAfter   float64 `json:"output_cost_per_token_after"`
	GatewayCost   float64 `json:"gateway_cost"`
	ProviderCost  float64 `json:"provider_cost"`
	PriceDeltaPct float64 `json:"price_delta_pct"`
}

func (h *ReportsReconciliationHandler) preview(ctx *fasthttp.RequestCtx) {
	id, ok := reconciliationIDFromCtx(ctx)
	if !ok {
		return
	}
	plan, err := h.plan(ctx, id)
	if err != nil {
		writeReconciliationLookupError(ctx, err)
		return
	}
	plan.DryRun = true
	plan.Note = correctionNote()
	SendJSON(ctx, plan)
}

// apply commits a batch: it scales the datasheet rates for every affected
// (provider, model) by the batch's implied correction ratio, marks the batch
// `applied`, and records the pre-change rates in the batch notes.
//
// The historical log rows are NOT rewritten here. Re-pricing a month of
// logs belongs to the existing cost-recalc job (plugins/logging), which
// already reads the datasheet and updates logs.cost; folding that work into
// a request handler would mean paging millions of rows inline. The response
// says so explicitly, and the batch note keeps the original rates so a
// repeated calibration can't compound.
func (h *ReportsReconciliationHandler) apply(ctx *fasthttp.RequestCtx) {
	id, ok := reconciliationIDFromCtx(ctx)
	if !ok {
		return
	}
	applyReason := ""
	if body := strings.TrimSpace(string(ctx.PostBody())); body != "" {
		var payload struct {
			Reason string `json:"reason"`
		}
		if err := sonic.Unmarshal([]byte(body), &payload); err != nil {
			SendError(ctx, fasthttp.StatusBadRequest, "invalid request payload: "+err.Error())
			return
		}
		applyReason = strings.TrimSpace(payload.Reason)
	}
	plan, err := h.plan(ctx, id)
	if err != nil {
		writeReconciliationLookupError(ctx, err)
		return
	}
	if !plan.CanApply {
		SendError(ctx, fasthttp.StatusConflict, plan.BlockedReason)
		return
	}
	if h.datasheet == nil {
		SendError(ctx, fasthttp.StatusServiceUnavailable, "datasheet not configured; cannot apply calibration")
		return
	}
	batch, err := h.store.GetReconciliationByID(ctx, id)
	if err != nil {
		writeReconciliationLookupError(ctx, err)
		return
	}

	// Stage every corrected row first, then commit the whole batch in one
	// transaction (H-2). UpsertModelPrices takes the full row, so we start
	// from the current one and only move the two text cost columns.
	//
	// Staging-then-committing matters because the correction is
	// multiplicative: a per-row write that fails halfway leaves the earlier
	// rows permanently re-priced while the batch still reads `matched`, so the
	// operator's retry scales them a second time and the price book silently
	// compounds. The same trap applies if the final status flip fails after
	// every row landed — the `applied` guard never engages.
	rows, err := h.datasheet.GetModelPrices(ctx)
	if err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, "load datasheet: "+err.Error())
		return
	}
	index := indexDatasheet(rows)
	corrected := make([]tables.TableModelPricing, 0, len(plan.Changes))
	changedRows := make([]datasheetCorrection, 0, len(plan.Changes))
	for _, change := range plan.Changes {
		row, ok := index[datasheetKey{provider: change.Provider, model: change.Model, mode: change.Mode}]
		if !ok {
			continue
		}
		in := change.InputAfter
		out := change.OutputAfter
		row.InputCostPerToken = &in
		row.OutputCostPerToken = &out
		corrected = append(corrected, row)
		changedRows = append(changedRows, change)
	}
	changed := len(corrected)

	// Snapshot the pre-change rates into the batch so the audit trail carries
	// what the correction was applied on top of.
	snapshot := appliedSnapshot{
		AppliedAt: time.Now().UTC(),
		Ratio:     plan.CorrectionRatio,
		Changes:   plan.Changes,
	}
	snapshotJSON, _ := json.Marshal(snapshot)
	note := "applied calibration: datasheet scaled by " +
		strconv.FormatFloat(plan.CorrectionRatio, 'f', 6, 64) +
		"; historical log costs are re-priced by the cost-recalc job. snapshot=" + string(snapshotJSON)
	batch.Status = tables.ReconciliationStatusApplied
	batch.Notes = &note
	batch.Delta = batch.ProviderCost - batch.GatewayCost

	if err := h.store.ApplyReconciliationTx(ctx, batch, corrected); err != nil {
		if errors.Is(err, configstore.ErrReconciliationAlreadyApplied) {
			SendError(ctx, fasthttp.StatusConflict, "batch is already applied; re-applying would compound the correction")
			return
		}
		SendError(ctx, fasthttp.StatusInternalServerError, "apply calibration: "+err.Error())
		return
	}

	// Refresh the runtime pricing cache so the corrected datasheet rows take
	// effect on the next request/cost-recalc without waiting for a restart or
	// the 24h sync. A reload failure must NOT be reported as an apply failure:
	// the database commit already succeeded, and the response surfaces the
	// exact reload status/error so the operator knows the cache is stale.
	pricingCacheReloaded := false
	pricingCacheReloadError := ""
	switch {
	case h.reloader == nil:
		pricingCacheReloadError = "pricing cache reloader not configured"
	default:
		if reloadErr := h.reloader.ReloadPricing(ctx); reloadErr != nil {
			pricingCacheReloadError = reloadErr.Error()
		} else {
			pricingCacheReloaded = true
		}
	}

	applyNote := correctionNote() + fmt.Sprintf(" applied %d datasheet row(s).", changed)
	if pricingCacheReloaded {
		applyNote += " Runtime pricing cache reloaded."
	} else if pricingCacheReloadError != "" {
		applyNote += " Runtime pricing cache NOT reloaded: " + pricingCacheReloadError
	}

	plan.DryRun = false
	plan.CanApply = false
	plan.BlockedReason = ""
	plan.Note = applyNote
	auditStore := auditStoreFrom(h.store)
	if auditStore != nil {
		actor := auditAdminActor(ctx, auditStore)
		logAudit("reconciliation.apply", auditActorAdmin, actor, auditOutcomeOK,
			"reconciliation_id", batch.ID, "provider", batch.Provider, "rows", fmt.Sprintf("%d", changed))
		applySummary := fmt.Sprintf("applied reconciliation batch for %s (%d datasheet rows)", batch.Provider, changed)
		if applyReason != "" {
			applySummary += " reason: " + applyReason
		}
		applyAfter := map[string]any{
			"status":            batch.Status,
			"reconciliation_id": batch.ID,
			"provider":          batch.Provider,
			"ratio":             plan.CorrectionRatio,
			"count":             changed,
			"source":            batch.Source,
			"period_start":      batch.PeriodStart.UTC().Format(time.RFC3339),
			"period_end":        batch.PeriodEnd.UTC().Format(time.RFC3339),
		}
		if applyReason != "" {
			applyAfter["reason"] = applyReason
		}
		persistAuditEvent(ctx, auditStore, auditEvent{
			ActorType:  auditActorAdmin,
			ActorID:    actor,
			Action:     "reconciliation.apply",
			TargetType: "billing_reconciliation",
			TargetID:   batch.ID,
			Summary:    applySummary,
			Before:     map[string]any{"status": "matched"},
			After:      applyAfter,
		})
	}
	SendJSON(ctx, map[string]any{
		"reconciliation":             batch,
		"datasheet_rows_written":     changed,
		"changed_rows":               changedRows,
		"logs_affected_estimate":     plan.LogsAffected,
		"requires_cost_recalc":       changed > 0,
		"pricing_cache_reloaded":     pricingCacheReloaded,
		"pricing_cache_reload_error": pricingCacheReloadError,
		"sync_overwrite_protected":   changed > 0,
		"standard_prices_modified":   false,
		"note":                       applyNote,
		"result":                     plan,
	})
}

// appliedSnapshot is the audit payload stored in the batch notes on apply.
type appliedSnapshot struct {
	AppliedAt time.Time             `json:"applied_at"`
	Ratio     float64               `json:"ratio"`
	Changes   []datasheetCorrection `json:"changes"`
}

// plan builds the correction plan shared by preview and apply. It returns
// ErrNotFound for an unknown batch id, and sets CanApply=false with a reason
// when the batch can't be applied (already applied / no price signal).
func (h *ReportsReconciliationHandler) plan(ctx *fasthttp.RequestCtx, id string) (*previewCorrection, error) {
	batch, err := h.store.GetReconciliationByID(ctx, id)
	if err != nil {
		return nil, err
	}
	items, err := h.store.ListReconciliationItems(ctx, id)
	if err != nil {
		return nil, err
	}
	plan := &previewCorrection{
		ReconciliationID: id,
		Changes:          []datasheetCorrection{},
	}
	if batch.Status == tables.ReconciliationStatusApplied {
		plan.BlockedReason = "batch is already applied; re-applying would compound the correction"
		return plan, nil
	}
	if batch.GatewayCost <= 0 {
		plan.BlockedReason = "batch has no gateway cost; nothing to correct against"
		return plan, nil
	}
	if h.datasheet == nil {
		plan.BlockedReason = "datasheet not configured; cannot compute a correction"
		return plan, nil
	}
	if batch.ProviderCost <= 0 {
		plan.BlockedReason = "batch has no provider cost yet; upload an invoice or configure a usage API before applying"
		return plan, nil
	}

	ratio := batch.ProviderCost / batch.GatewayCost
	if ratio > maxReasonableRatio {
		// M-4: refuse a wildly-off calibration instead of scaling every
		// datasheet row by a nonsense factor. CanApply stays false and
		// the datasheet is untouched — the operator must re-check the
		// invoice period/provider before retrying.
		plan.BlockedReason = fmt.Sprintf("provider/gateway cost ratio %.2f exceeds the %.1fx sanity ceiling; refusing to apply a correction this large — verify the invoice period and provider first", ratio, maxReasonableRatio)
		return plan, nil
	}
	plan.CorrectionRatio = ratio

	rows, err := h.datasheet.GetModelPrices(ctx)
	if err != nil {
		return nil, err
	}
	index := indexDatasheet(rows)

	for _, item := range items {
		row, ok := index[datasheetKey{provider: batch.Provider, model: item.Model, mode: datasheetChatMode}]
		if !ok {
			// Fall back to any mode for this model — the delta is a scale
			// factor and applies the same way to embeddings / batch rows.
			for key, candidate := range index {
				if key.provider == strings.ToLower(batch.Provider) && key.model == item.Model {
					row, ok = candidate, true
					break
				}
			}
		}
		if !ok {
			continue
		}
		var inBefore, outBefore float64
		if row.InputCostPerToken != nil {
			inBefore = *row.InputCostPerToken
		}
		if row.OutputCostPerToken != nil {
			outBefore = *row.OutputCostPerToken
		}
		deltaPct := 0.0
		if item.PriceDeltaPct != nil {
			deltaPct = *item.PriceDeltaPct
		}
		plan.Changes = append(plan.Changes, datasheetCorrection{
			// Lower-case the provider: the batch normalizes to lower case and
			// apply() looks the correction back up in indexDatasheet, whose
			// keys are lower-cased. Emitting the datasheet's original casing
			// ("OpenAI") would make apply silently skip the row.
			Provider:      strings.ToLower(strings.TrimSpace(row.Provider)),
			Model:         row.Model,
			Mode:          row.Mode,
			InputBefore:   inBefore,
			InputAfter:    inBefore * ratio,
			OutputBefore:  outBefore,
			OutputAfter:   outBefore * ratio,
			GatewayCost:   item.GatewayCost,
			ProviderCost:  item.ProviderCost,
			PriceDeltaPct: deltaPct,
		})
	}
	if len(plan.Changes) == 0 {
		plan.BlockedReason = "no datasheet row matches this batch's models; nothing to correct"
		return plan, nil
	}
	plan.CanApply = true
	plan.LogsAffected = h.countLogsAffected(ctx, batch, items)
	return plan, nil
}

// countLogsAffected reports how many historical log rows the correction
// implies. It is an estimate for the preview ("this touches ~N rows"), read
// from the log store's own aggregate so it costs one query rather than a
// scan.
func (h *ReportsReconciliationHandler) countLogsAffected(ctx *fasthttp.RequestCtx, batch *tables.TableBillingReconciliation, items []tables.TableBillingReconItem) int64 {
	if h.logStore == nil {
		return 0
	}
	models := make([]string, 0, len(items))
	for _, item := range items {
		if strings.TrimSpace(item.Model) != "" {
			models = append(models, item.Model)
		}
	}
	start, end := batch.PeriodStart, batch.PeriodEnd
	stats, err := h.logStore.GetStats(ctx, logstore.SearchFilters{
		Providers: []string{batch.Provider},
		Models:    models,
		StartTime: &start,
		EndTime:   &end,
	})
	if err != nil || stats == nil {
		return 0
	}
	return stats.TotalRequests
}

// gatewayByModel reads the gateway side for one (provider, window). Mirrors
// the reconciliation job's fetchGatewayBuckets so the invoice path and the
// usage-API path compare against exactly the same numbers.
func (h *ReportsReconciliationHandler) gatewayByModel(ctx *fasthttp.RequestCtx, provider string, start, end time.Time) (map[string]gatewayModel, error) {
	if h.logStore == nil {
		return map[string]gatewayModel{}, nil
	}
	uncapped := 0
	res, err := h.logStore.GetModelRankings(ctx, logstore.SearchFilters{
		Providers:    []string{provider},
		StartTime:    &start,
		EndTime:      &end,
		RankingLimit: &uncapped,
	})
	if err != nil {
		return nil, err
	}
	out := make(map[string]gatewayModel)
	if res == nil {
		return out, nil
	}
	for _, m := range res.Rankings {
		out[m.Model] = gatewayModel{Count: m.TotalRequests, Tokens: m.TotalTokens, Cost: m.TotalCost}
	}
	return out, nil
}

type gatewayModel struct {
	Count  int64
	Tokens int64
	Cost   float64
}

// periodForUpload resolves the period for an invoice upload. It accepts the
// `period` form field / query param (YYYY-MM) or falls back to the current
// calendar month, because an admin uploading last month's invoice usually
// omits it.
func (h *ReportsReconciliationHandler) periodForUpload(ctx *fasthttp.RequestCtx, period string) (time.Time, time.Time, bool) {
	if period != "" {
		month, err := time.Parse("2006-01", period)
		if err != nil {
			SendError(ctx, fasthttp.StatusBadRequest, "invalid period %q; want YYYY-MM")
			return time.Time{}, time.Time{}, false
		}
		start := time.Date(month.Year(), month.Month(), 1, 0, 0, 0, 0, time.UTC)
		return start, start.AddDate(0, 1, 0), true
	}
	now := time.Now().UTC()
	start := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
	return start, start.AddDate(0, 1, 0), true
}

// invoiceRecord is one parsed CSV data row.
type invoiceRecord struct {
	Model    string
	Requests int64
	Tokens   int64
	Cost     float64
}

// parseInvoiceCSV reads a supplier invoice. The header row is required; the
// model column is mandatory and the rest default to 0 when absent. Aliases
// are accepted for the cost and token columns because every supplier names
// them differently.
func parseInvoiceCSV(body []byte) ([]invoiceRecord, error) {
	reader := csv.NewReader(strings.NewReader(string(body)))
	reader.TrimLeadingSpace = true
	reader.FieldsPerRecord = -1
	rows, err := reader.ReadAll()
	if err != nil {
		return nil, err
	}
	if len(rows) < 2 {
		return nil, errors.New("expected a header row and at least one data row")
	}
	header := make([]string, len(rows[0]))
	for i, h := range rows[0] {
		header[i] = normalizeCSVHeader(h)
	}
	modelCol := indexOfHeader(header, "model", "model_name", "modelname")
	if modelCol < 0 {
		return nil, errors.New("header must contain a `model` column")
	}
	requestsCol := indexOfHeader(header, "requests", "request_count", "calls", "count")
	tokensCol := indexOfHeader(header, "tokens", "total_tokens", "token_count", "usage_tokens")
	costCol := indexOfHeader(header, "cost", "cost_usd", "amount", "usd", "total_cost")

	out := make([]invoiceRecord, 0, len(rows)-1)
	for i, r := range rows[1:] {
		if len(r) == 0 {
			continue
		}
		rec := invoiceRecord{}
		if modelCol < len(r) {
			rec.Model = strings.TrimSpace(r[modelCol])
		}
		if rec.Model == "" {
			continue
		}
		rec.Requests = parseCSVInt(cellAt(r, requestsCol))
		rec.Tokens = parseCSVInt(cellAt(r, tokensCol))
		cost, err := parseCSVFloat(cellAt(r, costCol))
		if err != nil {
			return nil, fmt.Errorf("row %d: invalid cost %q", i+2, cellAt(r, costCol))
		}
		rec.Cost = cost
		out = append(out, rec)
	}
	return out, nil
}

func normalizeCSVHeader(h string) string {
	h = strings.TrimSpace(strings.ToLower(h))
	h = strings.TrimPrefix(h, "\ufeff")
	return strings.ReplaceAll(h, " ", "_")
}

func indexOfHeader(header []string, names ...string) int {
	for i, h := range header {
		for _, name := range names {
			if h == name {
				return i
			}
		}
	}
	return -1
}

func cellAt(row []string, idx int) string {
	if idx < 0 || idx >= len(row) {
		return ""
	}
	return strings.TrimSpace(row[idx])
}

func parseCSVInt(v string) int64 {
	if v == "" {
		return 0
	}
	if n, err := strconv.ParseInt(v, 10, 64); err == nil {
		return n
	}
	if f, err := strconv.ParseFloat(v, 64); err == nil {
		return int64(f)
	}
	return 0
}

func parseCSVFloat(v string) (float64, error) {
	v = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(v), "$"))
	v = strings.ReplaceAll(v, ",", "")
	if v == "" {
		return 0, nil
	}
	return strconv.ParseFloat(v, 64)
}

// datasheetKey identifies one datasheet row in the in-memory index.
type datasheetKey struct {
	provider string
	model    string
	mode     string
}

// indexDatasheet keys the datasheet rows for the preview/apply pass. Provider
// and model are lower-cased because reconciliation rows normalize on write
// (TableBillingReconciliation.BeforeSave) while the datasheet preserves
// whatever casing the sync wrote.
func indexDatasheet(rows []tables.TableModelPricing) map[datasheetKey]tables.TableModelPricing {
	out := make(map[datasheetKey]tables.TableModelPricing, len(rows))
	for _, r := range rows {
		out[datasheetKey{
			provider: strings.ToLower(strings.TrimSpace(r.Provider)),
			model:    strings.TrimSpace(r.Model),
			mode:     r.Mode,
		}] = r
	}
	return out
}

// correctionNote documents the deliberate scope decisions on the apply path
// so the operator isn't surprised by any of them.
func correctionNote() string {
	return "calibration only touches the actual-cost side (datasheet); standard_prices — the team ledger — is never modified. " +
		"Historical logs are re-priced by the cost-recalc job on its next run, not inline by this endpoint. " +
		"Calibration ratios are saved in additional_attributes so the 24h datasheet sync reapplies them to updated upstream base rates instead of overwriting the calibration; the runtime pricing cache is reloaded after apply."
}

// writeReconciliationLookupError maps the configstore's sentinel errors to
// status codes. A missing batch is a 404, everything else a 500.
func writeReconciliationLookupError(ctx *fasthttp.RequestCtx, err error) {
	if errors.Is(err, configstore.ErrNotFound) {
		SendError(ctx, fasthttp.StatusNotFound, "reconciliation not found")
		return
	}
	SendError(ctx, fasthttp.StatusInternalServerError, err.Error())
}

// firstFormValue returns the first non-empty entry of a multipart value
// slice, or "".
func firstFormValue(values []string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

// parseReportTime parses RFC3339 or YYYY-MM-DD without writing to the
// response — the caller decides how to report the failure (reports_cost.go's
// parseQueryTime writes the 400 inline, which is right for query params but
// wrong for a JSON body where the field name belongs in the message).
func parseReportTime(raw string) (time.Time, error) {
	raw = strings.TrimSpace(raw)
	if t, err := time.Parse(time.RFC3339, raw); err == nil {
		return t, nil
	}
	if t, err := time.Parse("2006-01-02", raw); err == nil {
		return t, nil
	}
	return time.Time{}, fmt.Errorf("%q is not RFC3339 or YYYY-MM-DD", raw)
}

// reconciliationIDFromCtx reads the {id} path param. The router guarantees it
// is present for these routes, but a defensive type-assert keeps a malformed
// request from panicking the handler goroutine.
func reconciliationIDFromCtx(ctx *fasthttp.RequestCtx) (string, bool) {
	v, _ := ctx.UserValue("id").(string)
	if strings.TrimSpace(v) == "" {
		SendError(ctx, fasthttp.StatusBadRequest, "reconciliation id is required")
		return "", false
	}
	return v, true
}
