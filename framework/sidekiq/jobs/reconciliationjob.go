// Package jobs — reconciliationjob.go runs the Phase 5 cost calibration
// pipeline. It pulls the provider's usage / invoice for a (provider,
// period) pair, compares against the gateway's Σactual from the log store,
// and writes the result into billing_reconciliations + billing_recon_items
// so the admin "gateway-delta" view can surface the per-model breakdown.
//
// Phase 5 only wires the data path end-to-end for the three first-wave
// providers listed in data-model §6.1 (openai / anthropic / deepseek). For
// any other provider the job returns an "unsupported" batch row rather than
// a hard error — the UI surfaces this as the "please upload invoice"
// affordance, the same handler endpoint that handles invoice_upload takes
// the user from there.
//
// Execution model: this job runs on-demand inline via RunReconciliationNow
// (the HTTP POST …/reconciliations/run path), can be registered/enqueued
// explicitly through EnqueueReconciliationNow, and — only when the opt-in
// `reconciliation.schedule.enabled` config is true — is driven by the
// periodic reconciliation_schedule job (see reconciliationschedulejob.go).
// There is no implicit background ticker when the schedule is disabled.
package jobs

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/pin-gou/celer-route/core/schemas"
	"github.com/pin-gou/celer-route/framework/configstore"
	"github.com/pin-gou/celer-route/framework/configstore/tables"
	"github.com/pin-gou/celer-route/framework/logstore"
	"github.com/pin-gou/celer-route/framework/reconciliation"
	"github.com/pin-gou/celer-route/framework/sidekiq"
)

// ReconciliationSourceKind matches the source column on the persisted batch
// — kept here as a local const so the handler side and the job side agree
// without a transitive import.
const (
	ReconciliationSourceUsageAPI = "usage_api"
	ReconciliationSourceInvoice  = "invoice_upload"
	ReconciliationSourceManual   = "manual"
)

// ReconciliationStore is the configstore surface the calibration job needs.
// Splitting it from the full store keeps the test fake trivial and removes
// any temptation for the job to read pricing rules directly — only the
// outer handler should reconcile with the standard_prices book.
type ReconciliationStore interface {
	CreateReconciliation(ctx context.Context, row *tables.TableBillingReconciliation, items []tables.TableBillingReconItem) error
	UpdateReconciliation(ctx context.Context, row *tables.TableBillingReconciliation) error
}

// reconciliationBatchListStore is the optional lookup used to skip an
// already matched/applied batch for the same (provider, period) window.
type reconciliationBatchListStore interface {
	ListReconciliations(ctx context.Context, params configstore.ReconciliationQueryParams) ([]tables.TableBillingReconciliation, int64, error)
}

// reconciliationReuseStore is the optional completion path for a degraded
// pending/error/unsupported usage_api batch. A store that implements it lets
// the job reuse the existing batch id instead of minting a duplicate.
type reconciliationReuseStore interface {
	FindReusableReconciliation(ctx context.Context, provider string, start, end time.Time) (*tables.TableBillingReconciliation, error)
	ListReconciliationItems(ctx context.Context, reconciliationID string) ([]tables.TableBillingReconItem, error)
	ReplaceReconciliationItemsTx(ctx context.Context, batch *tables.TableBillingReconciliation, items []tables.TableBillingReconItem) error
}

// reconciliationAuditWriter is the optional audit sink used by scheduled runs
// to persist a system-actor audit row (never credentials/bill details).
type reconciliationAuditWriter interface {
	CreateAuditLog(ctx context.Context, entry *tables.TableAuditLog) error
}

// ReconciliationLogStore reads the gateway-side Σactual for the period. The
// existing model rankings cover this exact shape (provider × model × cost),
// so the job only needs the log-store rank helper. The interface stays
// narrow to keep the job testable.
type ReconciliationLogStore interface {
	GetModelRankings(ctx context.Context, filters logstore.SearchFilters) (*logstore.ModelRankingResult, error)
}

// UsageAPIClient pulls the provider's ground-truth usage for one
// (provider, period). Legacy seam kept for compatibility; when nil and no
// rich client is configured, first-wave runs capture the gateway side as a
// pending batch that can be completed by invoice upload or manual entry.
type UsageAPIClient interface {
	FetchUsage(ctx context.Context, provider string, periodStart, periodEnd time.Time) ([]UsageRecord, error)
}

// UsageRecord is one line item from a provider usage API / invoice CSV.
// Model + tokens + cost are the minimum needed to build a recon_item row;
// billing requests and price-deltas are derived downstream.
type UsageRecord struct {
	Model            string
	ProviderRequests int64
	ProviderTokens   int64
	ProviderCost     float64
}

// ReconciliationJob is the sidekiq handler for one calibration batch.
// usageClient is the legacy seam; richClient is the P4c usage API client
// returning normalized USD records plus classified errors.
type ReconciliationJob struct {
	store       ReconciliationStore
	logStore    ReconciliationLogStore
	usageClient UsageAPIClient
	richClient  reconciliation.UsageClient
	logger      schemas.Logger
	// skipPending makes a scheduled run skip an existing pending batch
	// (success/in-progress dedupe). Manual run leaves it reusable so a
	// gateway-only pending batch can be completed once credentials exist.
	skipPending bool
}

// NewReconciliationJob constructs the handler with the dependencies it
// needs. usageClient may be nil — the handler treats that as "we don't have
// a usage API for this provider yet" and writes a pending/unsupported batch.
func NewReconciliationJob(store ReconciliationStore, logStore ReconciliationLogStore, usageClient UsageAPIClient) *ReconciliationJob {
	return &ReconciliationJob{store: store, logStore: logStore, usageClient: usageClient}
}

// NewReconciliationJobWithUsageClient constructs a job backed by the rich
// P4c usage API client (framework/reconciliation).
func NewReconciliationJobWithUsageClient(store ReconciliationStore, logStore ReconciliationLogStore, client reconciliation.UsageClient, logger schemas.Logger) *ReconciliationJob {
	return &ReconciliationJob{
		store:      store,
		logStore:   logStore,
		richClient: client,
		logger:     logger,
	}
}

// Kind is the sidekiq kind string. Handlers reference this when calling
// EnqueueReconciliationNow.
func (j *ReconciliationJob) Kind() string { return "reconciliation" }

// Handle runs the calibration for one batch. The job metadata (set by the
// transport layer when enqueueing) carries the (provider, period_start,
// period_end) triple.
func (j *ReconciliationJob) Handle(ctx context.Context, job tables.TableSidekiqJob, progress sidekiq.ProgressFunc) (string, error) {
	if j.store == nil || j.logStore == nil {
		return "", fmt.Errorf("reconciliation job: missing store/logStore")
	}
	var meta struct {
		Provider    string    `json:"provider"`
		PeriodStart time.Time `json:"period_start"`
		PeriodEnd   time.Time `json:"period_end"`
	}
	if err := json.Unmarshal([]byte(job.Metadata), &meta); err != nil {
		return "", fmt.Errorf("reconciliation job: decode metadata: %w", err)
	}
	if meta.Provider == "" || meta.PeriodStart.IsZero() || meta.PeriodEnd.IsZero() {
		return "", fmt.Errorf("reconciliation job: provider/period_start/period_end required")
	}
	provider := strings.ToLower(strings.TrimSpace(meta.Provider))
	start := meta.PeriodStart.UTC()
	end := meta.PeriodEnd.UTC()
	// The gateway side is computable for every provider, so capture it even on
	// the degraded paths below: an operator who later uploads an invoice gets
	// a batch that already carries Σgateway instead of having to re-run.
	gatewayBuckets, err := j.fetchGatewayBuckets(ctx, provider, start, end)
	if err != nil {
		return "", fmt.Errorf("reconciliation job: fetch gateway buckets: %w", err)
	}

	if !tables.IsReconciliationUsageAPISupported(provider) {
		// data-model §6.1: only the first-wave providers expose a usage API.
		// Everything else (Azure / Vertex / Bedrock / …) must go through
		// invoice_upload — record the attempt so the UI can point at it.
		return j.persistDegraded(ctx, provider, start, end,
			tables.ReconciliationStatusUnsupported,
			"provider has no usage API in the first wave; please upload an invoice CSV via POST /api/reports/reconciliations",
			gatewayBuckets)
	}

	if j.richClient != nil {
		if !j.richClient.SupportsProvider(provider) {
			// Configured client covers other providers, but this one has no
			// usable credentials: keep the existing pending semantics.
			return j.persistDegraded(ctx, provider, start, end,
				tables.ReconciliationStatusPending,
				fmt.Sprintf("usage API credentials are not configured for provider %q; gateway side captured — upload an invoice CSV, enter provider costs manually, or configure reconciliation.usage_api credentials to complete the calibration", provider),
				gatewayBuckets)
		}
		return j.handleRich(ctx, provider, start, end, gatewayBuckets, progress)
	}

	if j.usageClient == nil {
		// First-wave provider, but this build has no usage client wired (no
		// provider org/admin credential configured). The run itself succeeded
		// and the gateway side is captured, so the batch stays pending rather
		// than unsupported — the operator only needs to supply the provider
		// side.
		return j.persistDegraded(ctx, provider, start, end,
			tables.ReconciliationStatusPending,
			"usage API client not configured in this build; gateway side captured — upload an invoice CSV, enter provider costs manually, or configure provider usage credentials to complete the calibration",
			gatewayBuckets)
	}
	usage, err := j.usageClient.FetchUsage(ctx, provider, start, end)
	if err != nil {
		return "", fmt.Errorf("reconciliation job: fetch usage: %w", err)
	}
	return j.persistResolved(ctx, provider, start, end, nil, gatewayBuckets, usage, "", progress)
}

func (j *ReconciliationJob) handleRich(
	ctx context.Context,
	provider string,
	start, end time.Time,
	gatewayBuckets []gatewayModelTotal,
	progress sidekiq.ProgressFunc,
) (string, error) {
	skipBatch, reusable, err := j.findExistingBatch(ctx, provider, start, end)
	if err != nil {
		return "", fmt.Errorf("reconciliation job: lookup existing batch: %w", err)
	}
	if skipBatch != nil {
		// Idempotent: an already matched/applied batch (or, for schedules, a
		// pending/in-progress one) must not be recreated and must not trigger
		// another provider API call.
		out, _ := json.Marshal(map[string]any{
			"id":            skipBatch.ID,
			"provider":      provider,
			"status":        skipBatch.Status,
			"source":        skipBatch.Source,
			"skipped":       true,
			"reused":        true,
			"reason":        "existing reconciliation batch for this provider and period",
			"gateway_cost":  skipBatch.GatewayCost,
			"provider_cost": skipBatch.ProviderCost,
			"delta":         skipBatch.Delta,
			"period_start":  start,
			"period_end":    end,
		})
		return string(out), nil
	}

	res, fetchErr := j.richClient.FetchUsage(ctx, provider, start, end)
	if fetchErr != nil {
		sanitized := reconciliation.SanitizeErrorText(fetchErr.Error())
		return j.persistRichFailure(ctx, provider, start, end, reusable, gatewayBuckets, sanitized)
	}
	if res == nil {
		return j.persistRichFailure(ctx, provider, start, end, reusable, gatewayBuckets, "usage API returned an empty result")
	}
	if res.Currency != "" && !strings.EqualFold(strings.TrimSpace(res.Currency), "USD") {
		return j.persistRichFailure(ctx, provider, start, end, reusable, gatewayBuckets,
			fmt.Sprintf("usage API returned unsupported currency %q; only USD is supported", res.Currency))
	}
	records := make([]UsageRecord, 0, len(res.Records))
	for _, rec := range res.Records {
		if math.IsNaN(rec.ProviderCost) || math.IsInf(rec.ProviderCost, 0) || rec.ProviderCost < 0 {
			return j.persistRichFailure(ctx, provider, start, end, reusable, gatewayBuckets, "usage API returned an invalid cost amount")
		}
		records = append(records, UsageRecord{
			Model:            rec.Model,
			ProviderRequests: rec.ProviderRequests,
			ProviderTokens:   rec.ProviderTokens,
			ProviderCost:     rec.ProviderCost,
		})
	}
	return j.persistResolved(ctx, provider, start, end, reusable, gatewayBuckets, records, res.Summary, progress)
}

// findExistingBatch returns a batch to skip (matched/applied, or pending when
// skipPending is set) and/or a reusable degraded batch (pending/error/unsupported).
func (j *ReconciliationJob) findExistingBatch(ctx context.Context, provider string, start, end time.Time) (*tables.TableBillingReconciliation, *tables.TableBillingReconciliation, error) {
	var matches []tables.TableBillingReconciliation
	if lister, ok := j.store.(reconciliationBatchListStore); ok {
		rows, _, err := lister.ListReconciliations(ctx, configstore.ReconciliationQueryParams{
			Provider:    provider,
			Source:      tables.ReconciliationSourceUsageAPI,
			PeriodStart: start,
			PeriodEnd:   end,
			Limit:       50,
		})
		if err != nil {
			return nil, nil, err
		}
		for _, row := range rows {
			if !strings.EqualFold(row.Provider, provider) {
				continue
			}
			if !row.PeriodStart.UTC().Equal(start) || !row.PeriodEnd.UTC().Equal(end) {
				continue
			}
			if row.Source != tables.ReconciliationSourceUsageAPI {
				continue
			}
			matches = append(matches, row)
		}
	}
	for i := range matches {
		row := matches[i]
		switch row.Status {
		case tables.ReconciliationStatusMatched, tables.ReconciliationStatusApplied:
			return &row, nil, nil
		case tables.ReconciliationStatusPending:
			if j.skipPending {
				return &row, nil, nil
			}
		}
	}
	if reuseStore, ok := j.store.(reconciliationReuseStore); ok {
		reusable, err := reuseStore.FindReusableReconciliation(ctx, provider, start, end)
		if err != nil {
			return nil, nil, err
		}
		if reusable != nil {
			if j.skipPending && reusable.Status == tables.ReconciliationStatusPending {
				return reusable, nil, nil
			}
			return nil, reusable, nil
		}
	}
	for i := range matches {
		row := matches[i]
		switch row.Status {
		case tables.ReconciliationStatusPending, tables.ReconciliationStatusError, tables.ReconciliationStatusUnsupported:
			if j.skipPending && row.Status == tables.ReconciliationStatusPending {
				return &row, nil, nil
			}
			return nil, &row, nil
		}
	}
	return nil, nil, nil
}

// persistRichFailure writes (or completes) and status=error batch carrying
// the captured gateway side and a sanitized error summary. The batch remains
// reusable by invoice/manual upload or a manual run retry.
func (j *ReconciliationJob) persistRichFailure(
	ctx context.Context,
	provider string,
	start, end time.Time,
	reusable *tables.TableBillingReconciliation,
	gatewayBuckets []gatewayModelTotal,
	errorSummary string,
) (string, error) {
	gatewayByModel := make(map[string]gatewayModelTotal, len(gatewayBuckets))
	for _, b := range gatewayBuckets {
		gatewayByModel[b.Model] = b
	}
	var existingItems []tables.TableBillingReconItem
	if reusable != nil {
		if reuseStore, ok := j.store.(reconciliationReuseStore); ok {
			items, err := reuseStore.ListReconciliationItems(ctx, reusable.ID)
			if err != nil {
				return "", fmt.Errorf("reconciliation job: list existing items: %w", err)
			}
			existingItems = items
			for _, old := range existingItems {
				if old.GatewayRequests != 0 || old.GatewayTokens != 0 || old.GatewayCost != 0 {
					gatewayByModel[old.Model] = gatewayModelTotal{
						Model:  old.Model,
						Count:  old.GatewayRequests,
						Tokens: old.GatewayTokens,
						Cost:   old.GatewayCost,
					}
				}
			}
		}
	}
	row := reusable
	if row == nil {
		row = &tables.TableBillingReconciliation{
			Provider:    provider,
			PeriodStart: start,
			PeriodEnd:   end,
		}
	}
	row.Source = ReconciliationSourceUsageAPI
	row.Status = tables.ReconciliationStatusError
	row.ProviderCost = 0
	row.GatewayCost = 0
	row.Delta = 0
	note := "usage API request failed: " + errorSummary
	if len(note) > 500 {
		note = note[:500]
	}
	row.Notes = &note

	items := make([]tables.TableBillingReconItem, 0, len(gatewayByModel))
	for model, g := range gatewayByModel {
		items = append(items, tables.TableBillingReconItem{
			Model:           model,
			GatewayRequests: g.Count,
			GatewayTokens:   g.Tokens,
			GatewayCost:     g.Cost,
		})
		row.GatewayCost += g.Cost
	}
	row.Delta = -row.GatewayCost

	reused := reusable != nil
	if reused {
		if reuseStore, ok := j.store.(reconciliationReuseStore); ok {
			if err := reuseStore.ReplaceReconciliationItemsTx(ctx, row, items); err != nil {
				return "", fmt.Errorf("reconciliation job: persist failed batch: %w", err)
			}
		} else {
			return "", fmt.Errorf("reconciliation job: store cannot persist failed batch reuse")
		}
	} else if err := j.store.CreateReconciliation(ctx, row, items); err != nil {
		return "", fmt.Errorf("reconciliation job: persist failed batch: %w", err)
	}
	out, _ := json.Marshal(map[string]any{
		"id":               row.ID,
		"provider":         provider,
		"status":           row.Status,
		"source":           row.Source,
		"gateway_cost":     row.GatewayCost,
		"provider_cost":    row.ProviderCost,
		"delta":            row.Delta,
		"note":             note,
		"error_summary":    errorSummary,
		"requires_invoice": true,
		"reused":           reused,
		"period_start":     start,
		"period_end":       end,
	})
	return string(out), nil
}

// persistResolved merges provider usage records with gateway buckets and
// persists the batch (creating a fresh row or completing the reusable one).
func (j *ReconciliationJob) persistResolved(
	ctx context.Context,
	provider string,
	start, end time.Time,
	reusable *tables.TableBillingReconciliation,
	gatewayBuckets []gatewayModelTotal,
	usage []UsageRecord,
	summary string,
	progress sidekiq.ProgressFunc,
) (string, error) {
	gatewayByModel := make(map[string]gatewayModelTotal, len(gatewayBuckets))
	for _, b := range gatewayBuckets {
		gatewayByModel[b.Model] = b
	}
	var existingItems []tables.TableBillingReconItem
	if reusable != nil {
		if reuseStore, ok := j.store.(reconciliationReuseStore); ok {
			items, err := reuseStore.ListReconciliationItems(ctx, reusable.ID)
			if err != nil {
				return "", fmt.Errorf("reconciliation job: list existing items: %w", err)
			}
			existingItems = items
			// Preserve the gateway-side data already captured in a reusable
			// pending/error batch instead of zeroing it.
			for _, old := range existingItems {
				if old.GatewayRequests != 0 || old.GatewayTokens != 0 || old.GatewayCost != 0 {
					gatewayByModel[old.Model] = gatewayModelTotal{
						Model:  old.Model,
						Count:  old.GatewayRequests,
						Tokens: old.GatewayTokens,
						Cost:   old.GatewayCost,
					}
				}
			}
		}
	}
	usageByModel := make(map[string]UsageRecord, len(usage))
	for _, u := range usage {
		if existing, ok := usageByModel[u.Model]; ok {
			existing.ProviderRequests += u.ProviderRequests
			existing.ProviderTokens += u.ProviderTokens
			existing.ProviderCost += u.ProviderCost
			usageByModel[u.Model] = existing
			continue
		}
		usageByModel[u.Model] = u
	}
	models := make(map[string]struct{}, len(gatewayByModel)+len(usageByModel))
	for k := range gatewayByModel {
		models[k] = struct{}{}
	}
	for k := range usageByModel {
		models[k] = struct{}{}
	}
	row := reusable
	if row == nil {
		row = &tables.TableBillingReconciliation{
			Provider:    provider,
			PeriodStart: start,
			PeriodEnd:   end,
		}
	}
	row.Source = ReconciliationSourceUsageAPI
	row.Notes = nil
	var items []tables.TableBillingReconItem
	var gatewayTotal, providerTotal float64
	var matched int
	for model := range models {
		var gReq, gTok int64
		var gCost float64
		if gb, ok := gatewayByModel[model]; ok {
			gReq, gTok, gCost = gb.Count, gb.Tokens, gb.Cost
		}
		var pReq, pTok int64
		var pCost float64
		if u, ok := usageByModel[model]; ok {
			pReq, pTok, pCost = u.ProviderRequests, u.ProviderTokens, u.ProviderCost
		}
		var tokenDeltaPct, priceDeltaPct *float64
		if gTok > 0 && pTok > 0 {
			d := ((float64(pTok - gTok)) / float64(gTok)) * 100
			tokenDeltaPct = &d
		}
		if gCost > 0 && pCost > 0 {
			d := ((float64(pCost - gCost)) / float64(gCost)) * 100
			priceDeltaPct = &d
		}
		items = append(items, tables.TableBillingReconItem{
			Model:            model,
			GatewayRequests:  gReq,
			GatewayTokens:    gTok,
			GatewayCost:      gCost,
			ProviderRequests: pReq,
			ProviderTokens:   pTok,
			ProviderCost:     pCost,
			TokenDeltaPct:    tokenDeltaPct,
			PriceDeltaPct:    priceDeltaPct,
		})
		gatewayTotal += gCost
		providerTotal += pCost
		matched++
	}
	row.GatewayCost = gatewayTotal
	row.ProviderCost = providerTotal
	row.Delta = providerTotal - gatewayTotal
	// Nothing on either side means the window is empty — that is an error, not
	// a match, because there is no evidence to calibrate against. Anything
	// with at least one compared model is "matched": the per-model
	// token_delta_pct / price_delta_pct columns carry the magnitude, and the
	// admin decides whether to apply it.
	if matched == 0 {
		row.Status = tables.ReconciliationStatusError
		notes := "no gateway usage and no provider usage in this period; nothing to calibrate"
		row.Notes = &notes
	} else {
		row.Status = tables.ReconciliationStatusMatched
	}
	reused := reusable != nil
	if reused {
		if reuseStore, ok := j.store.(reconciliationReuseStore); ok {
			if err := reuseStore.ReplaceReconciliationItemsTx(ctx, row, items); err != nil {
				return "", fmt.Errorf("reconciliation job: persist batch: %w", err)
			}
		} else {
			return "", fmt.Errorf("reconciliation job: store cannot persist reused batch")
		}
	} else if err := j.store.CreateReconciliation(ctx, row, items); err != nil {
		return "", fmt.Errorf("reconciliation job: persist batch: %w", err)
	}
	finalMeta := map[string]any{
		"id":             row.ID,
		"provider":       provider,
		"status":         row.Status,
		"source":         row.Source,
		"matched_models": matched,
		"gateway_cost":   gatewayTotal,
		"provider_cost":  providerTotal,
		"delta":          row.Delta,
		"reused":         reused,
		"period_start":   start,
		"period_end":     end,
	}
	if strings.TrimSpace(summary) != "" {
		finalMeta["summary"] = summary
	}
	encoded, _ := json.Marshal(finalMeta)
	if progress != nil {
		_ = progress(string(encoded))
	}
	return string(encoded), nil
}

// fetchGatewayBuckets calls the log store's per-model cost ranking
// narrowed to provider + period. The result is a flat per-model list which
// is exactly the shape the reconciliation item rows need.
func (j *ReconciliationJob) fetchGatewayBuckets(ctx context.Context, provider string, start, end time.Time) ([]gatewayModelTotal, error) {
	filters := logstore.SearchFilters{
		Providers: []string{provider},
		StartTime: &start,
		EndTime:   &end,
	}
	res, err := j.logStore.GetModelRankings(ctx, filters)
	if err != nil {
		return nil, err
	}
	if res == nil {
		return nil, nil
	}
	out := make([]gatewayModelTotal, 0, len(res.Rankings))
	for _, m := range res.Rankings {
		out = append(out, gatewayModelTotal{
			Model:  m.Model,
			Count:  m.TotalRequests,
			Tokens: m.TotalTokens,
			Cost:   m.TotalCost,
		})
	}
	return out, nil
}

// gatewayModelTotal is the trimmed view of a log-store ranking entry.
// Keeping it local to this file avoids leaking the logstore type into the
// recon job's public signature.
type gatewayModelTotal struct {
	Model  string
	Count  int64
	Tokens int64
	Cost   float64
}

// EnqueueReconciliationNow optionally registers and enqueues the job on a
// sidekiq runner. It is not wired to a ticker; the default operator path is
// the synchronous RunReconciliationNow call behind POST …/reconciliations/run.
func EnqueueReconciliationNow(r *sidekiq.Runner, store ReconciliationStore, logStore ReconciliationLogStore, usageClient UsageAPIClient, provider string, start, end time.Time) error {
	if r == nil {
		return fmt.Errorf("sidekiq runner is required")
	}
	id := "reconciliation-" + uuid.NewString()
	meta, _ := json.Marshal(map[string]any{
		"provider":     provider,
		"period_start": start,
		"period_end":   end,
	})
	job := NewReconciliationJob(store, logStore, usageClient)
	r.Register(job.Kind(), job.Handle)
	return r.Enqueue(context.Background(), id, job.Kind(), string(meta), "")
}

// persistDegraded writes a batch for the two paths where the provider side
// cannot be fetched (unsupported provider / no usage client wired). The
// gateway side and its per-model items are still persisted so a later invoice
// upload lands on a batch that already carries Σgateway, and the note tells
// the operator exactly which affordance to use next.
//
// Delta is set to −Σgateway: with no provider figure the whole gateway spend
// is unaccounted for, which is the conservative reading (the batch shows as a
// loss until the provider side arrives rather than as a break-even).
func (j *ReconciliationJob) persistDegraded(
	ctx context.Context,
	provider string,
	periodStart, periodEnd time.Time,
	status string,
	note string,
	gatewayBuckets []gatewayModelTotal,
) (string, error) {
	row := &tables.TableBillingReconciliation{
		Provider:    provider,
		PeriodStart: periodStart,
		PeriodEnd:   periodEnd,
		Source:      ReconciliationSourceUsageAPI,
		Status:      status,
		Notes:       &note,
	}
	items := make([]tables.TableBillingReconItem, 0, len(gatewayBuckets))
	for _, b := range gatewayBuckets {
		items = append(items, tables.TableBillingReconItem{
			Model:           b.Model,
			GatewayRequests: b.Count,
			GatewayTokens:   b.Tokens,
			GatewayCost:     b.Cost,
		})
		row.GatewayCost += b.Cost
	}
	row.Delta = -row.GatewayCost
	if err := j.store.CreateReconciliation(ctx, row, items); err != nil {
		return "", fmt.Errorf("reconciliation job: persist %s batch: %w", status, err)
	}
	out, _ := json.Marshal(map[string]any{
		"id":               row.ID,
		"provider":         provider,
		"status":           status,
		"source":           row.Source,
		"gateway_cost":     row.GatewayCost,
		"provider_cost":    row.ProviderCost,
		"delta":            row.Delta,
		"note":             note,
		"requires_invoice": status == tables.ReconciliationStatusUnsupported,
		"period_start":     periodStart,
		"period_end":       periodEnd,
	})
	return string(out), nil
}

// RunReconciliationNow executes one calibration batch inline and returns the
// job's metadata JSON. The HTTP handler uses this instead of Enqueue so the
// POST …/reconciliations/run response can carry the freshly written batch
// (id, status, delta, note) — an operator triggering a calibration by hand
// needs the result, not a queue receipt. The Enqueue helper above stays for
// callers that explicitly register the job with a sidekiq runner; there is no
// implicit scheduler.
func RunReconciliationNow(ctx context.Context, store ReconciliationStore, logStore ReconciliationLogStore, usageClient UsageAPIClient, provider string, start, end time.Time) (string, error) {
	if store == nil || logStore == nil {
		return "", fmt.Errorf("reconciliation requires a config store and a log store")
	}
	meta, err := json.Marshal(map[string]any{
		"provider":     provider,
		"period_start": start,
		"period_end":   end,
	})
	if err != nil {
		return "", fmt.Errorf("reconciliation: encode metadata: %w", err)
	}
	job := NewReconciliationJob(store, logStore, usageClient)
	return job.Handle(ctx, tables.TableSidekiqJob{Metadata: string(meta)}, nil)
}

// RunReconciliationNowWithUsage executes one calibration inline using the
// rich usage API client when provided (falling back to the legacy seam).
func RunReconciliationNowWithUsage(ctx context.Context, store ReconciliationStore, logStore ReconciliationLogStore, legacy UsageAPIClient, rich reconciliation.UsageClient, provider string, start, end time.Time) (string, error) {
	if store == nil || logStore == nil {
		return "", fmt.Errorf("reconciliation requires a config store and a log store")
	}
	meta, err := json.Marshal(map[string]any{
		"provider":     provider,
		"period_start": start,
		"period_end":   end,
	})
	if err != nil {
		return "", fmt.Errorf("reconciliation: encode metadata: %w", err)
	}
	job := NewReconciliationJob(store, logStore, legacy)
	if rich != nil {
		job.richClient = rich
	}
	return job.Handle(ctx, tables.TableSidekiqJob{Metadata: string(meta)}, nil)
}
