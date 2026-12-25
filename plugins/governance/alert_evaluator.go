package governance

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/pin-gou/celer-route/core/schemas"
	configstoreTables "github.com/pin-gou/celer-route/framework/configstore/tables"
	"github.com/pin-gou/celer-route/framework/webhooks"
)

// AlertEvaluator runs after EvaluateGovernanceRequest to evaluate alert
// rules against the budgets it just consulted. Soft thresholds (below 100%)
// are evaluated inline on the request hot path; hard blocks (>= 100%) defer
// to EnqueueBudgetExceeded so the 402 response is never gated on alert I/O.
//
// The evaluator never returns an error to the caller: any failure is logged
// at warn and swallowed. This is the "失败绝不阻断" contract from
// temp/team/02-alerting/data-model.md §7, and it matches the webhook
// dispatcher's own behaviour for queue / delivery failures.
//
// rules is the in-process TTL cache in front of ListAlertRulesForScope —
// see alertrulecache.go for the rationale (G6/C-4).
type AlertEvaluator struct {
	store      AlertEvaluatorStore
	rules      *AlertRuleCache
	logger     schemas.Logger
	dispatcher *webhooks.Dispatcher
	now        func() time.Time

	// Hard-threshold (402) notifications have no alert rule to borrow a
	// cooldown from, so they use an in-process TTL map keyed by
	// (scope_type, scope_id, budget_id). It mirrors the 60-minute default
	// rule cooldown without adding a config field or a database table.
	budgetExceededMu       sync.Mutex
	budgetExceededAt       map[string]time.Time
	budgetExceededPrunedAt time.Time
}

// budgetExceededCooldown is the default hard-threshold dedupe window. It
// matches TableAlertRule's default 60-minute cooldown so a sustained 402
// storm produces one notification per window instead of one per request.
const budgetExceededCooldown = 60 * time.Minute

// AlertEvaluatorStore is the subset of configstore + dispatcher glue the
// evaluator needs. Splitting it from configstore.ConfigStore keeps the
// interface narrow: the resolver / tracker / engine in main.go can use the
// full ConfigStore without dragging alert wiring into them.
type AlertEvaluatorStore interface {
	// ListAlertRulesForScope returns every enabled rule for the given
	// (scope_type, scope_id), including global rules.
	ListAlertRulesForScope(ctx context.Context, scopeType, scopeID string) ([]configstoreTables.TableAlertRule, error)
	// LatestAlertEventForRule powers the cooldown check.
	LatestAlertEventForRule(ctx context.Context, ruleID, scopeType, scopeID string, since time.Time) (*configstoreTables.TableAlertEvent, error)
	// CreateAlertEvent persists the new event row.
	CreateAlertEvent(ctx context.Context, event *configstoreTables.TableAlertEvent) error
	// UpdateAlertEventDeliveryStatus flips an event row from pending to
	// delivered/skipped after the enqueue attempt.
	UpdateAlertEventDeliveryStatus(ctx context.Context, id, status string) error
	// MarkAlertEventsResolved stamps resolved_at on unresolved events for the
	// (rule, scope) pair when the metric falls back below the threshold.
	MarkAlertEventsResolved(ctx context.Context, ruleID, scopeType, scopeID string, resolvedAt time.Time) (int64, error)
}

// NewAlertEvaluator builds a stopped evaluator. dispatcher may be nil when
// delivery is not configured; the evaluator still records events but skips
// the webhook enqueue, matching the dispatcher's nil-tolerant pattern.
//
// rules may be nil for legacy callers (the cache will be created lazily
// on first use); production code wires a shared cache via SetRulesCache
// so write-path handlers can invalidate it.
func NewAlertEvaluator(store AlertEvaluatorStore, logger schemas.Logger, dispatcher *webhooks.Dispatcher) *AlertEvaluator {
	return &AlertEvaluator{
		store:      store,
		rules:      NewAlertRuleCache(60 * time.Second),
		logger:     logger,
		dispatcher: dispatcher,
		now:        func() time.Time { return time.Now().UTC() },
	}
}

// SetRulesCache replaces the in-process cache used on the hot path. Pass
// the same instance the write-path handlers invalidate so a rule CRUD
// immediately affects the next soft-threshold evaluation. The default
// cache created by NewAlertEvaluator is fine when no write-path handler
// can reach the evaluator (e.g. tests).
func (e *AlertEvaluator) SetRulesCache(cache *AlertRuleCache) {
	if e == nil || cache == nil {
		return
	}
	e.rules = cache
}

// Rules returns the cache the evaluator is using. Callers that mutate
// alert rules (createAlertRule / updateAlertRule / deleteAlertRule /
// config reload) call Invalidate() on it so the next EvaluateSoftThresholds
// re-fetches.
func (e *AlertEvaluator) Rules() *AlertRuleCache {
	if e == nil {
		return nil
	}
	return e.rules
}

// EvaluateSoftThresholds inspects every budget in the result against the
// enabled rules whose scope matches the budget's owner. Rules whose
// comparison fires are recorded as alert_events and their channels are
// enqueued inline (soft threshold = no blocking).
//
// It returns silently on any error path. The hot path budget for the inline
// branch is "DB read of N rules + at most 1 event insert + at most K webhook
// queue inserts", expected to land well under 10ms for typical rule counts.
func (e *AlertEvaluator) EvaluateSoftThresholds(ctx context.Context, result *EvaluationResult) {
	if e == nil || result == nil || len(result.BudgetInfo) == 0 {
		return
	}
	for _, budget := range result.BudgetInfo {
		if budget == nil {
			continue
		}
		owners := budgetsToAlertScopes(budget)
		for _, owner := range owners {
			e.evaluateOne(ctx, owner.ScopeType, owner.ScopeID, budget)
		}
	}
}

// EnqueueBudgetExceeded is the async emission for the 100% hard block. It
// reads the budget, computes the scope, fans out to every webhook endpoint
// subscribed to budget.exceeded, and returns. The dispatcher is what does
// the actual delivery; this method never blocks the caller.
func (e *AlertEvaluator) EnqueueBudgetExceeded(ctx context.Context, budget *configstoreTables.TableBudget) {
	if e == nil || budget == nil || e.dispatcher == nil {
		return
	}
	// M-2: resolve the subscribers from the dispatcher's in-memory registry.
	//
	// This used to go through a subscribedEndpoints stub that returned an
	// empty list unconditionally, on the reasoning that the dispatcher filters
	// endpoints anyway — but the guard below treats an empty list as "nobody to
	// notify" and returns before the dispatcher is ever called, so that filter
	// never ran and budget.exceeded was delivered to no one. That is the only
	// signal an operator gets when a hard block starts answering 402, so the
	// failure was silent in exactly the case it exists for.
	//
	// EndpointIDsForEvent shares subscribesTo and the Disabled check with the
	// enqueue path, so discovery and delivery cannot disagree about who wants
	// this event. It reads memory, not the database, keeping the 402 path free
	// of a store round-trip. An empty result now genuinely means "no endpoint
	// subscribes".
	endpointIDs := e.dispatcher.EndpointIDsForEvent(configstoreTables.WebhookEventBudgetExceeded)
	if len(endpointIDs) == 0 {
		return
	}
	scopeType := scopeTypeForBudget(budget)
	scopeID := scopeIDForBudget(budget)
	key := budgetExceededKey(scopeType, scopeID, budget.ID)
	now := e.now()
	allowed, expiresAt := e.reserveBudgetExceeded(key, now)
	if !allowed {
		return
	}
	max := budget.EffectiveMaxLimit()
	queued := e.dispatcher.EnqueueBudgetExceeded(ctx, scopeType, scopeID, budget.CurrentUsage, max, endpointIDs)
	if queued == 0 {
		// Nothing was queued (transient insert failure, for example) — release
		// the dedupe slot so the next 402 can retry instead of being silenced
		// for the whole cooldown window.
		e.releaseBudgetExceeded(key, expiresAt)
		return
	}
	e.logger.Debug("alert: budget.exceeded queued to %d endpoint(s) for budget %s", queued, budget.ID)
}

func budgetExceededKey(scopeType, scopeID, budgetID string) string {
	return scopeType + "\x00" + scopeID + "\x00" + budgetID
}

// reserveBudgetExceeded records a hard-threshold notification slot for key
// if the previous one has expired. Safe for concurrent callers. Expired
// entries are swept on the same cadence as the cooldown so the map stays
// bounded by the number of budgets that exceeded within one window.
func (e *AlertEvaluator) reserveBudgetExceeded(key string, now time.Time) (bool, time.Time) {
	e.budgetExceededMu.Lock()
	defer e.budgetExceededMu.Unlock()
	if e.budgetExceededAt == nil {
		e.budgetExceededAt = make(map[string]time.Time)
	}
	if e.budgetExceededPrunedAt.IsZero() || now.Sub(e.budgetExceededPrunedAt) >= budgetExceededCooldown {
		for k, expiry := range e.budgetExceededAt {
			if !now.Before(expiry) {
				delete(e.budgetExceededAt, k)
			}
		}
		e.budgetExceededPrunedAt = now
	}
	if expiry, ok := e.budgetExceededAt[key]; ok && now.Before(expiry) {
		return false, expiry
	}
	expiry := now.Add(budgetExceededCooldown)
	e.budgetExceededAt[key] = expiry
	return true, expiry
}

// releaseBudgetExceeded rolls back reserveBudgetExceeded when the enqueue
// produced no deliveries. It only deletes its own reservation so a concurrent
// later reservation cannot be cleared.
func (e *AlertEvaluator) releaseBudgetExceeded(key string, expiresAt time.Time) {
	e.budgetExceededMu.Lock()
	defer e.budgetExceededMu.Unlock()
	if expiry, ok := e.budgetExceededAt[key]; ok && expiry.Equal(expiresAt) {
		delete(e.budgetExceededAt, key)
	}
}

// evaluateOne fans a single (scope, budget) pair through the rule matcher.
func (e *AlertEvaluator) evaluateOne(ctx context.Context, scopeType, scopeID string, budget *configstoreTables.TableBudget) {
	// G6/C-4: route the rule lookup through the in-process TTL cache so the
	// hot path doesn't hit the DB on every request. evaluateOne is called
	// once per (budget × scope) pair, and most pairs hit the same scope
	// repeatedly — the cache cuts N × M sync reads down to roughly N+M
	// per TTL window. The cache is invalidated by the write-path handlers
	// (createAlertRule / updateAlertRule / deleteAlertRule / config reload).
	rules, err := e.rules.Get(ctx, e.store, scopeType, scopeID)
	if err != nil {
		e.logger.Warn("alert: list rules for %s/%s failed: %v", scopeType, scopeID, err)
		return
	}
	max := budget.EffectiveMaxLimit()
	for i := range rules {
		rule := &rules[i]
		spec, value, ok := metricObservationFor(rule, budget)
		if !ok {
			continue
		}
		if !rule.ShouldFire(value) {
			// Recovery lifecycle (S5): the metric no longer breaches this
			// rule, so any unresolved firing event for this (rule, scope)
			// pair is marked resolved. The store only touches rows with
			// resolved_at IS NULL, so repeated below-threshold evaluations are
			// no-ops and never overwrite an earlier resolved_at. Resolution
			// never enqueues a webhook.
			if _, err := e.store.MarkAlertEventsResolved(ctx, rule.ID, scopeType, scopeID, e.now()); err != nil {
				e.logger.Warn("alert: resolve events for rule %s failed: %v", rule.ID, err)
			}
			continue
		}
		e.fireAndEnqueue(ctx, rule, scopeType, scopeID, value, max, spec)
	}
}

// fireAndEnqueue records the event row and (best-effort) enqueues webhook
// deliveries for every channel on the rule that resolves to a subscribed
// endpoint. The whole body is wrapped in defensive logging: a single rule
// that fails its enqueue must not leak back into the caller.
func (e *AlertEvaluator) fireAndEnqueue(
	ctx context.Context,
	rule *configstoreTables.TableAlertRule,
	scopeType, scopeID string,
	value float64,
	max float64,
	spec alertMetricSpec,
) {
	now := e.now()
	cooldownStart := now.Add(-rule.CooldownDuration())
	last, err := e.store.LatestAlertEventForRule(ctx, rule.ID, scopeType, scopeID, cooldownStart)
	if err != nil {
		e.logger.Warn("alert: cooldown lookup for rule %s failed: %v", rule.ID, err)
	} else if last != nil {
		// Suppressed by cooldown: return without writing anything. The
		// cooldown is advanced only by real firing events (the store query
		// excludes skipped rows), so suppressed traffic must not refresh
		// triggered_at or flood alert_events.
		return
	}

	event := &configstoreTables.TableAlertEvent{
		RuleID:         rule.ID,
		ScopeType:      scopeType,
		ScopeID:        scopeID,
		Event:          spec.event,
		MetricValue:    value,
		Threshold:      rule.Threshold,
		Message:        spec.message(rule, max, value),
		DeliveryStatus: configstoreTables.AlertEventDeliveryStatusPending,
		TriggeredAt:    now,
	}
	if err := e.store.CreateAlertEvent(ctx, event); err != nil {
		e.logger.Warn("alert: write event for rule %s failed: %v", rule.ID, err)
		return
	}
	if e.dispatcher == nil || len(rule.Channels) == 0 {
		return
	}
	endpointIDs := e.resolveChannelEndpoints(ctx, rule)
	if len(endpointIDs) == 0 {
		if err := e.store.UpdateAlertEventDeliveryStatus(ctx, event.ID, configstoreTables.AlertEventDeliveryStatusSkipped); err != nil {
			e.logger.Warn("alert: mark event %s delivery as skipped failed: %v", event.ID, err)
		}
		return
	}
	queued := e.dispatcher.EnqueueAlertEvent(ctx, rule, event, endpointIDs)
	if queued > 0 {
		if err := e.store.UpdateAlertEventDeliveryStatus(ctx, event.ID, configstoreTables.AlertEventDeliveryStatusDelivered); err != nil {
			e.logger.Warn("alert: mark event %s delivery as delivered failed: %v", event.ID, err)
		}
	} else {
		if err := e.store.UpdateAlertEventDeliveryStatus(ctx, event.ID, configstoreTables.AlertEventDeliveryStatusFailed); err != nil {
			e.logger.Warn("alert: mark event %s delivery as failed failed: %v", event.ID, err)
		}
	}
}

// resolveChannelEndpoints collects every endpoint id the rule's webhook
// channels reference. The dispatcher's EnqueueAlertEvent already filters
// missing / disabled / unsubscribed endpoints, so this function does not
// pre-check.
func (e *AlertEvaluator) resolveChannelEndpoints(_ context.Context, rule *configstoreTables.TableAlertRule) []string {
	ids := make([]string, 0, len(rule.Channels))
	for _, ch := range rule.Channels {
		if ch.Type == configstoreTables.AlertChannelTypeWebhook && ch.WebhookID != "" {
			ids = append(ids, ch.WebhookID)
		}
	}
	return ids
}

// budgetsToAlertScopes turns a budget row into the (scope_type, scope_id)
// pairs it can match. A VK-owned budget matches team and VK scopes (a team
// admin's rule and the VK's owner rule both apply); a customer-owned
// budget matches customer + global.
type alertScope struct {
	ScopeType string
	ScopeID   string
}

func budgetsToAlertScopes(budget *configstoreTables.TableBudget) []alertScope {
	out := make([]alertScope, 0, 3)
	if budget.VirtualKeyID != nil && *budget.VirtualKeyID != "" {
		out = append(out, alertScope{configstoreTables.AlertScopeVirtualKey, *budget.VirtualKeyID})
	}
	if budget.TeamID != nil && *budget.TeamID != "" {
		out = append(out, alertScope{configstoreTables.AlertScopeTeam, *budget.TeamID})
	}
	if budget.CustomerID != nil && *budget.CustomerID != "" {
		out = append(out, alertScope{configstoreTables.AlertScopeCustomer, *budget.CustomerID})
	}
	if budget.ProviderConfigID != nil {
		// Provider-config budgets don't map 1:1 to a scope type the UI
		// exposes; they fold into the global bucket for alerting purposes.
		out = append(out, alertScope{configstoreTables.AlertScopeGlobal, ""})
	}
	if budget.ModelConfigID != nil && *budget.ModelConfigID != "" {
		out = append(out, alertScope{configstoreTables.AlertScopeModel, *budget.ModelConfigID})
	}
	if len(out) == 0 {
		out = append(out, alertScope{configstoreTables.AlertScopeGlobal, ""})
	}
	return out
}

// alertMetricSpec is the single source of truth for how one metric is
// observed, compared, messaged and turned into a webhook event. Keeping the
// value computation, unit-aware message and event name in one place stops
// ruleMetricMatches / ShouldFire / eventForMetric from drifting apart.
type alertMetricSpec struct {
	event   string
	value   func(budget *configstoreTables.TableBudget, max float64) (float64, bool)
	message func(rule *configstoreTables.TableAlertRule, max, value float64) string
}

var budgetUsagePercentSpec = alertMetricSpec{
	event: string(configstoreTables.WebhookEventAlertBudgetThreshold),
	value: func(budget *configstoreTables.TableBudget, max float64) (float64, bool) {
		if max <= 0 {
			return 0, false
		}
		return budget.CurrentUsage / max * 100, true
	},
	message: func(rule *configstoreTables.TableAlertRule, max, value float64) string {
		return fmt.Sprintf("%s fired: %.2f%% of $%.4f (threshold %.2f%%)", rule.Name, value, max, rule.Threshold)
	},
}

var budgetUsageAmountSpec = alertMetricSpec{
	event: string(configstoreTables.WebhookEventAlertBudgetThreshold),
	value: func(budget *configstoreTables.TableBudget, _ float64) (float64, bool) {
		return budget.CurrentUsage, true
	},
	message: func(rule *configstoreTables.TableAlertRule, max, value float64) string {
		return fmt.Sprintf("%s fired: $%.2f used of $%.2f (threshold $%.2f)", rule.Name, value, max, rule.Threshold)
	},
}

// alertMetricSpecFor returns the evaluator spec for metrics the inline path
// can compute without an extra store round-trip. spend_rate / error_rate /
// cache_miss_rate are rejected at write time and have no inline spec yet.
func alertMetricSpecFor(metric string) (alertMetricSpec, bool) {
	switch metric {
	case configstoreTables.AlertMetricBudgetUsagePercent:
		return budgetUsagePercentSpec, true
	case configstoreTables.AlertMetricBudgetUsageAmount:
		return budgetUsageAmountSpec, true
	default:
		return alertMetricSpec{}, false
	}
}

// metricObservationFor resolves the metric's spec, observed value and unit
// from a budget. Both ruleMetricMatches and evaluateOne go through here so
// availability and semantics cannot diverge.
func metricObservationFor(rule *configstoreTables.TableAlertRule, budget *configstoreTables.TableBudget) (alertMetricSpec, float64, bool) {
	spec, ok := alertMetricSpecFor(rule.Metric)
	if !ok {
		return alertMetricSpec{}, 0, false
	}
	value, ok := spec.value(budget, budget.EffectiveMaxLimit())
	if !ok {
		return alertMetricSpec{}, 0, false
	}
	return spec, value, true
}

// ruleMetricMatches limits evaluation to the metrics the inline path can
// compute without an extra store round-trip.
func ruleMetricMatches(rule *configstoreTables.TableAlertRule, _ string, budget *configstoreTables.TableBudget) bool {
	_, _, ok := metricObservationFor(rule, budget)
	return ok
}

// eventForMetric maps the rule's metric to the webhook event the dispatch
// will fire. Centralised so the inline path and the async job agree.
func eventForMetric(metric string) string {
	if spec, ok := alertMetricSpecFor(metric); ok {
		return spec.event
	}
	switch metric {
	case configstoreTables.AlertMetricSpendRate:
		return string(configstoreTables.WebhookEventAlertSpendRate)
	case configstoreTables.AlertMetricErrorRate:
		return string(configstoreTables.WebhookEventAlertErrorRate)
	default:
		return string(configstoreTables.WebhookEventAlertBudgetThreshold)
	}
}

// scopeTypeForBudget / scopeIDForBudget reduce a budget to the (type, id)
// pair the budget.exceeded event reports. Mirrors budgetsToAlertScopes
// but with a stable preference order so two events for the same budget
// do not disagree about which scope they announced.
func scopeTypeForBudget(b *configstoreTables.TableBudget) string {
	switch {
	case b.VirtualKeyID != nil && *b.VirtualKeyID != "":
		return configstoreTables.AlertScopeVirtualKey
	case b.TeamID != nil && *b.TeamID != "":
		return configstoreTables.AlertScopeTeam
	case b.CustomerID != nil && *b.CustomerID != "":
		return configstoreTables.AlertScopeCustomer
	default:
		return configstoreTables.AlertScopeGlobal
	}
}

func scopeIDForBudget(b *configstoreTables.TableBudget) string {
	switch {
	case b.VirtualKeyID != nil && *b.VirtualKeyID != "":
		return *b.VirtualKeyID
	case b.TeamID != nil && *b.TeamID != "":
		return *b.TeamID
	case b.CustomerID != nil && *b.CustomerID != "":
		return *b.CustomerID
	default:
		return ""
	}
}
