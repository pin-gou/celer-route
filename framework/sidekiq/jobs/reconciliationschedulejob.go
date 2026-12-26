package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/pin-gou/celer-route/core/schemas"
	"github.com/pin-gou/celer-route/framework/configstore/tables"
	"github.com/pin-gou/celer-route/framework/reconciliation"
	"github.com/pin-gou/celer-route/framework/sidekiq"
)

const (
	// ReconciliationScheduleJobKind is the default-disabled sidekiq kind that
	// runs the monthly reconciliation for the previous complete UTC month.
	ReconciliationScheduleJobKind = "reconciliation_schedule"
	// ReconciliationSchedulePartitionKey serializes schedule jobs across the
	// cluster so providers are processed serially one job at a time.
	ReconciliationSchedulePartitionKey = "reconciliation_schedule"
)

// ReconciliationScheduleJob runs the previous complete UTC calendar month's
// reconciliation for every provider with a configured usage API client.
// It is only registered/ticked by the server when reconciliation.schedule
// is enabled, and is idempotent per (provider, period): matched/applied (and
// pending) batches are skipped without calling the provider API.
type ReconciliationScheduleJob struct {
	store    ReconciliationStore
	logStore ReconciliationLogStore
	client   reconciliation.UsageClient
	schedule reconciliation.ScheduleConfig
	logger   schemas.Logger
	now      func() time.Time
}

// NewReconciliationScheduleJob builds the schedule handler.
func NewReconciliationScheduleJob(store ReconciliationStore, logStore ReconciliationLogStore, client reconciliation.UsageClient, schedule reconciliation.ScheduleConfig, logger schemas.Logger) *ReconciliationScheduleJob {
	return &ReconciliationScheduleJob{
		store:    store,
		logStore: logStore,
		client:   client,
		schedule: schedule,
		logger:   logger,
		now:      func() time.Time { return time.Now().UTC() },
	}
}

// SetNow overrides the clock (tests).
func (j *ReconciliationScheduleJob) SetNow(fn func() time.Time) {
	if j != nil && fn != nil {
		j.now = fn
	}
}

// Kind is the sidekiq kind string.
func (j *ReconciliationScheduleJob) Kind() string { return ReconciliationScheduleJobKind }

// PreviousMonthPeriod returns [first day of previous month, first day of
// current month) in UTC for now.
func PreviousMonthPeriod(now time.Time) (time.Time, time.Time) {
	now = now.UTC()
	currentMonth := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
	return currentMonth.AddDate(0, -1, 0), currentMonth
}

// Handle runs one scheduled reconciliation pass. Individual provider failures
// are captured as error batches (with sanitized summaries) and never abort
// other providers or fail the sidekiq job unless the context is canceled.
func (j *ReconciliationScheduleJob) Handle(ctx context.Context, job tables.TableSidekiqJob, progress sidekiq.ProgressFunc) (string, error) {
	if j == nil || j.store == nil || j.logStore == nil {
		return "", errors.New("reconciliation schedule job: missing store/logStore")
	}
	if !j.schedule.Enabled {
		meta, _ := json.Marshal(map[string]any{"enabled": false, "skipped": "schedule_disabled"})
		return string(meta), nil
	}
	if j.client == nil {
		meta, _ := json.Marshal(map[string]any{"enabled": true, "skipped": "usage_client_not_configured"})
		return string(meta), nil
	}

	now := j.now().UTC()
	periodStart, periodEnd := PreviousMonthPeriod(now)
	if strings.TrimSpace(job.Metadata) != "" {
		var meta struct {
			PeriodStart *time.Time `json:"period_start"`
			PeriodEnd   *time.Time `json:"period_end"`
		}
		if err := json.Unmarshal([]byte(job.Metadata), &meta); err == nil {
			if meta.PeriodStart != nil && meta.PeriodEnd != nil && meta.PeriodStart.Before(*meta.PeriodEnd) {
				periodStart = meta.PeriodStart.UTC()
				periodEnd = meta.PeriodEnd.UTC()
			}
		}
	}

	providers := j.client.EnabledProviders()
	sort.Strings(providers)
	summary := reconciliation.ScheduleRunSummary{
		PeriodStart: periodStart,
		PeriodEnd:   periodEnd,
		StartedAt:   now,
		Status:      "completed",
	}
	if len(providers) == 0 {
		summary.CompletedAt = j.now().UTC()
		j.recordSummary(summary)
		encoded, _ := json.Marshal(map[string]any{
			"enabled":      true,
			"skipped":      "no_enabled_providers",
			"period_start": periodStart,
			"period_end":   periodEnd,
			"completed":    true,
		})
		return string(encoded), nil
	}

	for _, provider := range providers {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		result := j.runProvider(ctx, provider, periodStart, periodEnd)
		summary.Results = append(summary.Results, result)
		switch {
		case result.Skipped:
			summary.Skipped++
		case result.Status == tables.ReconciliationStatusError || result.Status == tables.ReconciliationStatusUnsupported:
			summary.Failed++
		default:
			summary.Succeeded++
		}
		j.writeSystemAudit(ctx, provider, periodStart, periodEnd, result)
		if progress != nil {
			snapshot, _ := json.Marshal(map[string]any{
				"provider":     provider,
				"status":       result.Status,
				"skipped":      result.Skipped,
				"processed":    len(summary.Results),
				"total":        len(providers),
				"period_start": periodStart,
				"period_end":   periodEnd,
			})
			if perr := progress(string(snapshot)); perr != nil && ctx.Err() != nil {
				return "", ctx.Err()
			}
		}
	}

	summary.CompletedAt = j.now().UTC()
	switch {
	case summary.Failed > 0 && summary.Succeeded == 0 && summary.Skipped == 0:
		summary.Status = "failed"
	case summary.Failed > 0:
		summary.Status = "partial"
		summary.PartialSuccess = true
	default:
		summary.Status = "completed"
	}
	j.recordSummary(summary)

	if j.logger != nil {
		j.logger.Info("reconciliation schedule run period=%s..%s status=%s succeeded=%d failed=%d skipped=%d",
			periodStart.Format(time.RFC3339), periodEnd.Format(time.RFC3339),
			summary.Status, summary.Succeeded, summary.Failed, summary.Skipped)
	}

	encoded, _ := json.Marshal(map[string]any{
		"enabled":         true,
		"completed":       true,
		"status":          summary.Status,
		"partial_success": summary.PartialSuccess,
		"period_start":    periodStart,
		"period_end":      periodEnd,
		"providers":       providers,
		"results":         summary.Results,
		"succeeded":       summary.Succeeded,
		"failed":          summary.Failed,
		"skipped":         summary.Skipped,
	})
	return string(encoded), nil
}

func (j *ReconciliationScheduleJob) runProvider(ctx context.Context, provider string, start, end time.Time) reconciliation.ScheduleProviderResult {
	result := reconciliation.ScheduleProviderResult{Provider: provider}
	job := NewReconciliationJobWithUsageClient(j.store, j.logStore, j.client, j.logger)
	job.skipPending = true
	meta, _ := json.Marshal(map[string]any{
		"provider":     provider,
		"period_start": start,
		"period_end":   end,
	})
	raw, err := job.Handle(ctx, tables.TableSidekiqJob{Metadata: string(meta)}, nil)
	if err != nil {
		result.Status = tables.ReconciliationStatusError
		result.ErrorSummary = reconciliation.SanitizeErrorText(err.Error())
		return result
	}
	var parsed map[string]any
	if err := json.Unmarshal([]byte(raw), &parsed); err != nil {
		result.Status = tables.ReconciliationStatusError
		result.ErrorSummary = "reconciliation schedule job returned invalid metadata"
		return result
	}
	if v, ok := parsed["status"].(string); ok {
		result.Status = v
	}
	if v, ok := parsed["id"].(string); ok {
		result.ReconciliationID = v
	}
	if v, ok := parsed["skipped"].(bool); ok {
		result.Skipped = v
	}
	if v, ok := parsed["error_summary"].(string); ok {
		result.ErrorSummary = reconciliation.SanitizeErrorText(v)
	}
	if result.Status == "" {
		result.Status = tables.ReconciliationStatusError
	}
	return result
}

func (j *ReconciliationScheduleJob) recordSummary(summary reconciliation.ScheduleRunSummary) {
	if recorder, ok := j.client.(interface {
		RecordScheduleRun(reconciliation.ScheduleRunSummary)
	}); ok {
		recorder.RecordScheduleRun(summary)
	}
}

// writeSystemAudit writes a best-effort system-actor audit row for one
// scheduled provider attempt. It never stores credentials or raw provider
// bill data.
func (j *ReconciliationScheduleJob) writeSystemAudit(
	ctx context.Context,
	provider string,
	periodStart, periodEnd time.Time,
	result reconciliation.ScheduleProviderResult,
) {
	writer, ok := any(j.store).(reconciliationAuditWriter)
	if !ok {
		return
	}
	outcome := "success"
	if result.Skipped {
		outcome = "skipped"
	} else if result.Status == tables.ReconciliationStatusError || result.Status == tables.ReconciliationStatusUnsupported {
		outcome = "failure"
	}
	after := map[string]any{
		"provider":          provider,
		"status":            result.Status,
		"source":            tables.ReconciliationSourceUsageAPI,
		"reconciliation_id": result.ReconciliationID,
		"outcome":           outcome,
	}
	if result.ErrorSummary != "" {
		after["reason"] = result.ErrorSummary
	}
	before := map[string]any{
		"period_start": periodStart.UTC().Format(time.RFC3339),
		"period_end":   periodEnd.UTC().Format(time.RFC3339),
		"trigger":      "schedule",
	}
	afterRaw, _ := json.Marshal(trimAuditMap(after))
	beforeRaw, _ := json.Marshal(trimAuditMap(before))
	summary := fmt.Sprintf("scheduled reconciliation for %s (%s): %s",
		provider, periodStart.UTC().Format("2006-01"), result.Status)
	if result.ErrorSummary != "" {
		summary += " - " + result.ErrorSummary
	}
	if len(summary) > 500 {
		summary = summary[:500]
	}
	row := &tables.TableAuditLog{
		ID:         uuid.NewString(),
		ActorType:  tables.AuditActorTypeSystem,
		ActorID:    "system",
		Action:     "reconciliation.schedule_run",
		TargetType: "billing_reconciliation",
		TargetID:   stringPtrOrNil(result.ReconciliationID),
		Summary:    summary,
		BeforeJSON: stringPtrOrNil(string(beforeRaw)),
		AfterJSON:  stringPtrOrNil(string(afterRaw)),
		CreatedAt:  j.now().UTC(),
	}
	if err := writer.CreateAuditLog(ctx, row); err != nil && j.logger != nil {
		j.logger.Warn("reconciliation schedule: failed to persist audit event for provider %s: %v", provider, err)
	}
}

func trimAuditMap(in map[string]any) map[string]any {
	out := make(map[string]any, len(in))
	for k, v := range in {
		switch val := v.(type) {
		case string:
			if len(val) > 500 {
				val = val[:500]
			}
			if val != "" {
				out[k] = val
			}
		default:
			out[k] = val
		}
	}
	return out
}

func stringPtrOrNil(s string) *string {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	cp := s
	return &cp
}

// ReconciliationScheduleJobID returns the deterministic sidekiq job id for a
// period. Multiple nodes ticking for the same month race to insert this id;
// only one wins, giving cluster-wide dedupe in addition to the sidekiq claim
// and partition-key serialization.
func ReconciliationScheduleJobID(periodStart time.Time) string {
	return "reconciliation-schedule-" + periodStart.UTC().Format("2006-01")
}

// EnqueueReconciliationScheduleNow registers and enqueues one schedule job for
// the period. It is partitioned under ReconciliationSchedulePartitionKey so
// jobs run serially across the cluster.
func EnqueueReconciliationScheduleNow(ctx context.Context, runner *sidekiq.Runner, job *ReconciliationScheduleJob, periodStart, periodEnd time.Time) (string, error) {
	if runner == nil {
		return "", errors.New("sidekiq runner is required")
	}
	if job == nil {
		return "", errors.New("reconciliation schedule job is required")
	}
	id := ReconciliationScheduleJobID(periodStart)
	meta, _ := json.Marshal(map[string]any{
		"period_start": periodStart.UTC(),
		"period_end":   periodEnd.UTC(),
	})
	runner.Register(job.Kind(), job.Handle)
	if err := runner.EnqueuePartitioned(ctx, id, job.Kind(), ReconciliationSchedulePartitionKey, string(meta), ""); err != nil {
		return id, err
	}
	return id, nil
}
