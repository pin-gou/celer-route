package jobs

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/pin-gou/celer-route/core/schemas"
	"github.com/pin-gou/celer-route/framework/configstore/tables"
	"github.com/pin-gou/celer-route/framework/logstore"
	"github.com/pin-gou/celer-route/framework/sidekiq"
)

// AlertMetricJobKind is the sidekiq kind for the periodic alert metric
// evaluator (spend_rate from budget_snapshots, error_rate from the log store).
const AlertMetricJobKind = "alert_metric"

// AlertMetricSnapshotLimit caps how many trailing budget_snapshots the
// spend_rate evaluator reads per budget (matches the projection window).
const AlertMetricSnapshotLimit = 200

// AlertMetricJobInterval is the cadence at which the server enqueues the
// alert_metric job. It is a code constant (no config field/env var).
const AlertMetricJobInterval = time.Minute

// AlertMetricStore is the narrow configstore subset the metric job needs.
type AlertMetricStore interface {
	AllBudgetIDs(ctx context.Context) ([]string, error)
	GetBudgetByID(ctx context.Context, id string) (*tables.TableBudget, error)
	ListBudgetSnapshotsForBudget(ctx context.Context, budgetID string, limit int) ([]tables.TableBudgetSnapshot, error)
	GetModelConfigByID(ctx context.Context, id string) (*tables.TableModelConfig, error)
}

// ErrorRateLogStore is the read-only logstore subset used for error_rate.
// It is satisfied by logstore.LogStore; keeping it narrow makes nil-safety
// and fakes trivial.
type ErrorRateLogStore interface {
	GetStats(ctx context.Context, filters logstore.SearchFilters) (*logstore.SearchStats, error)
}

// AlertMetricLogStoreExtras is the optional read-only capability needed for
// rate_limit_rate (count status_code=429) and latency_p95_ms (raw latency
// percentile). Keeping it optional lets stores/fakes that only implement
// GetStats continue to compile; those metrics are skipped with a warning.
type AlertMetricLogStoreExtras interface {
	GetLatencyPercentile(ctx context.Context, filters logstore.SearchFilters, percentile float64) (float64, bool, error)
	CountErrorStatusCode(ctx context.Context, filters logstore.SearchFilters, statusCode int) (int64, error)
}

// AlertMetricEvaluator is implemented by governance.AlertEvaluator. The
// observer callback reports the window metric value for one rule's scope and
// whether the data source had enough traffic to evaluate.
type AlertMetricEvaluator interface {
	EvaluateSpendRate(ctx context.Context, budget *tables.TableBudget, ratePerHour float64) int
	EvaluateErrorRate(ctx context.Context, observe func(ctx context.Context, rule *tables.TableAlertRule) (float64, bool, error)) int
	EvaluateRateLimitRate(ctx context.Context, observe func(ctx context.Context, rule *tables.TableAlertRule) (float64, bool, error)) int
	EvaluateLatencyP95(ctx context.Context, observe func(ctx context.Context, rule *tables.TableAlertRule) (float64, bool, error)) int
}

// AlertMetricJob evaluates alert rules whose metrics cannot be sampled on the
// request hot path: spend_rate (from hourly budget_snapshots) and error_rate
// (from the rolling logstore window). It is idempotent: repeated ticks
// re-observe the same data, while the AlertEvaluator cooldown owns dedupe.
type AlertMetricJob struct {
	store     AlertMetricStore
	logsStore ErrorRateLogStore
	evaluator AlertMetricEvaluator
	logger    schemas.Logger
	now       func() time.Time
}

// NewAlertMetricJob builds the job. logsStore, evaluator and logger may be
// nil: the job degrades safely (spend_rate still runs when evaluator exists;
// error_rate is skipped when either log store or evaluator is missing).
func NewAlertMetricJob(store AlertMetricStore, logsStore ErrorRateLogStore, evaluator AlertMetricEvaluator, logger schemas.Logger) *AlertMetricJob {
	return &AlertMetricJob{
		store:     store,
		logsStore: logsStore,
		evaluator: evaluator,
		logger:    logger,
		now:       func() time.Time { return time.Now().UTC() },
	}
}

// Kind is the sidekiq kind string used at enqueue and Register time.
func (j *AlertMetricJob) Kind() string { return AlertMetricJobKind }

func (j *AlertMetricJob) warn(format string, args ...any) {
	if j != nil && j.logger != nil {
		j.logger.Warn(format, args...)
	}
}

// ComputeSpendRatePerHour fits the trailing-window spend rate ($/hour) from
// oldest-first budget snapshots using the same earliest/latest slope as the
// budget projection. Returns ok=false when there are fewer than two samples or
// the window has zero duration — callers must skip evaluation in that case
// rather than firing or resolving a rule on missing data.
func ComputeSpendRatePerHour(samples []tables.TableBudgetSnapshot) (float64, bool) {
	if len(samples) < 2 {
		return 0, false
	}
	first := samples[0]
	last := samples[len(samples)-1]
	dt := last.SampledAt.Sub(first.SampledAt).Hours()
	if dt <= 0 {
		return 0, false
	}
	return (last.UsedAmount - first.UsedAmount) / dt, true
}

// Handle satisfies sidekiq.HandlerFunc. It samples every budget's trailing
// snapshots for spend_rate and queries the log store for each enabled
// error_rate rule; single-budget / single-rule failures are isolated.
func (j *AlertMetricJob) Handle(ctx context.Context, _ tables.TableSidekiqJob, _ sidekiq.ProgressFunc) (string, error) {
	if j == nil || j.store == nil {
		return "", fmt.Errorf("alert metric job: store is nil")
	}
	ids, err := j.store.AllBudgetIDs(ctx)
	if err != nil {
		return "", fmt.Errorf("alert metric job: list budgets: %w", err)
	}

	spendBudgets := 0
	spendEvaluated := 0
	for _, id := range ids {
		budget, err := j.store.GetBudgetByID(ctx, id)
		if err != nil || budget == nil {
			j.warn("alert metric job: load budget %s failed: %v", id, err)
			continue
		}
		samples, err := j.store.ListBudgetSnapshotsForBudget(ctx, id, AlertMetricSnapshotLimit)
		if err != nil {
			j.warn("alert metric job: list snapshots for budget %s failed: %v", id, err)
			continue
		}
		rate, ok := ComputeSpendRatePerHour(samples)
		if !ok {
			continue
		}
		spendBudgets++
		if j.evaluator == nil {
			continue
		}
		j.evaluator.EvaluateSpendRate(ctx, budget, rate)
		spendEvaluated++
	}

	errorRateMatched := 0
	rateLimitRateMatched := 0
	latencyP95Matched := 0
	if j.evaluator == nil {
		// Nothing to evaluate against.
	} else if j.logsStore == nil {
		j.warn("alert metric job: log metric skipped: log store is nil")
	} else {
		windowEnd := j.now()
		windowStart := windowEnd.Add(-tables.AlertMetricRollingWindow)
		errorRateMatched = j.evaluator.EvaluateErrorRate(ctx, func(ctx context.Context, rule *tables.TableAlertRule) (float64, bool, error) {
			return j.observeErrorRate(ctx, rule, windowStart, windowEnd)
		})
		extras, ok := j.logsStore.(AlertMetricLogStoreExtras)
		if !ok {
			j.warn("alert metric job: rate_limit_rate and latency_p95_ms skipped: log store lacks extended metric methods")
		} else {
			rateLimitRateMatched = j.evaluator.EvaluateRateLimitRate(ctx, func(ctx context.Context, rule *tables.TableAlertRule) (float64, bool, error) {
				return j.observeRateLimitRate(ctx, rule, extras, windowStart, windowEnd)
			})
			latencyP95Matched = j.evaluator.EvaluateLatencyP95(ctx, func(ctx context.Context, rule *tables.TableAlertRule) (float64, bool, error) {
				return j.observeLatencyP95(ctx, rule, extras, windowStart, windowEnd)
			})
		}
	}

	metadata, _ := json.Marshal(map[string]int{
		"total_budgets":           len(ids),
		"spend_rate_budgets":      spendBudgets,
		"spend_rate_evaluated":    spendEvaluated,
		"error_rate_matched":      errorRateMatched,
		"rate_limit_rate_matched": rateLimitRateMatched,
		"latency_p95_matched":     latencyP95Matched,
	})
	return string(metadata), nil
}

// alertRuleLogFilters builds the shared scope/time-window logstore filters for
// one rule. Model-scope rules use scope_id = model_config_id and resolve the
// config's model name/provider. Errors are reported so callers can skip the
// rule without firing/resolving on missing data.
func (j *AlertMetricJob) alertRuleLogFilters(ctx context.Context, rule *tables.TableAlertRule, windowStart, windowEnd time.Time) (logstore.SearchFilters, error) {
	filters := logstore.SearchFilters{
		StartTime: &windowStart,
		EndTime:   &windowEnd,
	}
	switch rule.ScopeType {
	case tables.AlertScopeGlobal, "":
		// no scope filter
	case tables.AlertScopeTeam:
		filters.TeamIDs = []string{rule.ScopeID}
	case tables.AlertScopeVirtualKey:
		filters.VirtualKeyIDs = []string{rule.ScopeID}
	case tables.AlertScopeCustomer:
		filters.CustomerIDs = []string{rule.ScopeID}
	case tables.AlertScopeUser:
		filters.UserIDs = []string{rule.ScopeID}
	case tables.AlertScopeModel:
		if strings.TrimSpace(rule.ScopeID) == "" {
			return filters, fmt.Errorf("model scope rule %s has empty scope_id", rule.ID)
		}
		mc, err := j.store.GetModelConfigByID(ctx, rule.ScopeID)
		if err != nil || mc == nil {
			if err == nil {
				err = fmt.Errorf("not found")
			}
			return filters, fmt.Errorf("resolve model config %s: %w", rule.ScopeID, err)
		}
		// A wildcard model config ("*") covers every model, so only narrow
		// by provider when one is set; filtering by the literal "*" would
		// never match a real log row.
		if mc.ModelName != tables.ModelConfigAllModels {
			filters.Models = []string{mc.ModelName}
		}
		if mc.Provider != nil && strings.TrimSpace(*mc.Provider) != "" {
			filters.Providers = []string{*mc.Provider}
		}
	default:
		return filters, fmt.Errorf("unsupported log metric scope_type %q", rule.ScopeType)
	}
	return filters, nil
}

// observeErrorRate computes error requests / completed requests * 100 for one
// rule's scope over [windowStart, windowEnd]. Returns available=false when
// there is no completed traffic (or the model config is missing) so the
// evaluator neither fires nor resolves on missing data.
func (j *AlertMetricJob) observeErrorRate(ctx context.Context, rule *tables.TableAlertRule, windowStart, windowEnd time.Time) (float64, bool, error) {
	if j == nil || rule == nil {
		return 0, false, nil
	}
	if j.logsStore == nil {
		return 0, false, fmt.Errorf("log store is nil")
	}
	filters, err := j.alertRuleLogFilters(ctx, rule, windowStart, windowEnd)
	if err != nil {
		return 0, false, err
	}
	stats, err := j.logsStore.GetStats(ctx, filters)
	if err != nil {
		return 0, false, fmt.Errorf("error_rate stats for rule %s: %w", rule.ID, err)
	}
	var completed int64
	if stats != nil && stats.CacheHitRateTotalRequests != nil {
		completed = *stats.CacheHitRateTotalRequests
	}
	if completed <= 0 {
		return 0, false, nil
	}

	errorFilters := filters
	errorFilters.Status = []string{"error"}
	errorStats, err := j.logsStore.GetStats(ctx, errorFilters)
	if err != nil {
		return 0, false, fmt.Errorf("error_rate error-count for rule %s: %w", rule.ID, err)
	}
	var errorsCount int64
	if errorStats != nil {
		errorsCount = errorStats.TotalRequests
	}
	return float64(errorsCount) / float64(completed) * 100, true, nil
}

// observeRateLimitRate computes 429/rate-limited requests / completed requests
// * 100 over the same rolling window and scope filters as error_rate.
func (j *AlertMetricJob) observeRateLimitRate(ctx context.Context, rule *tables.TableAlertRule, extras AlertMetricLogStoreExtras, windowStart, windowEnd time.Time) (float64, bool, error) {
	if j == nil || rule == nil {
		return 0, false, nil
	}
	if j.logsStore == nil {
		return 0, false, fmt.Errorf("log store is nil")
	}
	if extras == nil {
		return 0, false, fmt.Errorf("log store lacks rate_limit_rate support")
	}
	filters, err := j.alertRuleLogFilters(ctx, rule, windowStart, windowEnd)
	if err != nil {
		return 0, false, err
	}
	stats, err := j.logsStore.GetStats(ctx, filters)
	if err != nil {
		return 0, false, fmt.Errorf("rate_limit_rate stats for rule %s: %w", rule.ID, err)
	}
	var completed int64
	if stats != nil && stats.CacheHitRateTotalRequests != nil {
		completed = *stats.CacheHitRateTotalRequests
	}
	if completed <= 0 {
		return 0, false, nil
	}
	errorFilters := filters
	errorFilters.Status = []string{"error"}
	limited, err := extras.CountErrorStatusCode(ctx, errorFilters, 429)
	if err != nil {
		return 0, false, fmt.Errorf("rate_limit_rate 429-count for rule %s: %w", rule.ID, err)
	}
	return float64(limited) / float64(completed) * 100, true, nil
}

// observeLatencyP95 returns the rolling-window request latency p95 in
// milliseconds for one rule's scope. Rows without latency are ignored.
func (j *AlertMetricJob) observeLatencyP95(ctx context.Context, rule *tables.TableAlertRule, extras AlertMetricLogStoreExtras, windowStart, windowEnd time.Time) (float64, bool, error) {
	if j == nil || rule == nil {
		return 0, false, nil
	}
	if j.logsStore == nil {
		return 0, false, fmt.Errorf("log store is nil")
	}
	if extras == nil {
		return 0, false, fmt.Errorf("log store lacks latency_p95_ms support")
	}
	filters, err := j.alertRuleLogFilters(ctx, rule, windowStart, windowEnd)
	if err != nil {
		return 0, false, err
	}
	p95, ok, err := extras.GetLatencyPercentile(ctx, filters, 0.95)
	if err != nil {
		return 0, false, fmt.Errorf("latency_p95_ms for rule %s: %w", rule.ID, err)
	}
	if !ok {
		return 0, false, nil
	}
	return p95, true, nil
}

// EnqueueAlertMetricNow schedules one alert_metric tick on the next available
// sidekiq slot and returns the durable job id. Mirrors EnqueueBudgetSnapshotNow.
func EnqueueAlertMetricNow(r *sidekiq.Runner, job *AlertMetricJob) (string, error) {
	if r == nil {
		return "", fmt.Errorf("sidekiq runner is required")
	}
	if job == nil {
		return "", fmt.Errorf("alert metric job is required")
	}
	id := "alert_metric-" + uuid.NewString()
	r.Register(job.Kind(), job.Handle)
	if err := r.Enqueue(context.Background(), id, job.Kind(), "{}", ""); err != nil {
		return "", err
	}
	return id, nil
}
