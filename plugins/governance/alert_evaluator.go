package governance

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/pin-gou/celer-route/core/schemas"
	configstoreTables "github.com/pin-gou/celer-route/framework/configstore/tables"
	"github.com/pin-gou/celer-route/framework/extnotify"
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
	store            AlertEvaluatorStore
	rules            *AlertRuleCache
	logger           schemas.Logger
	dispatcher       *webhooks.Dispatcher
	externalNotifier AlertExternalNotifier
	now              func() time.Time

	// Hard-threshold (402) notifications have no alert rule to borrow a
	// cooldown from, so they use an in-process TTL map keyed by
	// (scope_type, scope_id, budget_id). It mirrors the 60-minute default
	// rule cooldown without adding a config field or a database table.
	budgetExceededMu       sync.Mutex
	budgetExceededAt       map[string]time.Time
	budgetExceededPrunedAt time.Time

	// Model config lookup cache keyed by model_config_id. A budget only
	// stores ModelConfigID, so mapping a user-scoped model-config budget to
	// AlertScopeUser needs one lookup; caching keeps it off the hot path (same
	// TTL philosophy as the rule cache). Missing configs are cached too so a
	// deleted owner does not cause a DB read per request.
	modelConfigMu sync.Mutex
	modelConfigs  map[string]cachedModelConfig
}

// alertModelConfigCacheTTL bounds how long a model-config scope resolution is
// cached before re-reading from the store.
const alertModelConfigCacheTTL = 60 * time.Second

type cachedModelConfig struct {
	mc      *configstoreTables.TableModelConfig
	expires time.Time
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
	// ActiveAlertEventSilence returns the newest future silence deadline for a
	// (rule, scope) pair, or nil when no silence is active.
	ActiveAlertEventSilence(ctx context.Context, ruleID, scopeType, scopeID string, now time.Time) (*time.Time, error)
	// MarkAlertEventsResolved stamps resolved_at on unresolved events for the
	// (rule, scope) pair when the metric falls back below the threshold.
	MarkAlertEventsResolved(ctx context.Context, ruleID, scopeType, scopeID string, resolvedAt time.Time) (int64, error)
	// GetModelConfigByID resolves a budget's owning model config so the
	// evaluator can map a user-scoped model-config budget to AlertScopeUser.
	GetModelConfigByID(ctx context.Context, id string) (*configstoreTables.TableModelConfig, error)
	// ListEnabledAlertRulesByMetric enumerates enabled rules for one metric
	// across all scopes for background evaluators such as error_rate.
	ListEnabledAlertRulesByMetric(ctx context.Context, metric string) ([]configstoreTables.TableAlertRule, error)
}

// AlertExternalNotifier receives firing alert events for opt-in external
// channel fanout (SMTP/Slack). It must be asynchronous/non-network on the
// request path; extnotify.Service implements it by queuing durable rows and
// scheduling a sidekiq drain job.
type AlertExternalNotifier interface {
	FanoutAlert(ctx context.Context, input extnotify.AlertEventInput)
}

// SetExternalNotifier wires the external notification service. Nil disables
// external fanout (default: no SMTP/Slack config).
func (e *AlertEvaluator) SetExternalNotifier(n AlertExternalNotifier) {
	if e != nil {
		e.externalNotifier = n
	}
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
		owners := e.alertScopesForBudget(ctx, budget)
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
	mctx := alertMetricContext{max: budget.EffectiveMaxLimit()}
	for i := range rules {
		rule := &rules[i]
		spec, value, ok := metricObservationFor(rule, budget)
		if !ok {
			continue
		}
		e.evaluateRuleValue(ctx, rule, scopeType, scopeID, value, spec, mctx)
	}
}

// evaluateRuleValue is the single trigger/cooldown/delivery/recovery path
// shared by the inline budget metrics and the background spend_rate /
// error_rate evaluators. It fires (respecting cooldown with zero writes when
// suppressed) when ShouldFire is true, and resolves unresolved firing events
// for the (rule, scope) pair when the metric falls back below threshold.
func (e *AlertEvaluator) evaluateRuleValue(
	ctx context.Context,
	rule *configstoreTables.TableAlertRule,
	scopeType, scopeID string,
	value float64,
	spec alertMetricSpec,
	mctx alertMetricContext,
) bool {
	if !rule.ShouldFire(value) {
		// Recovery lifecycle (S5): the metric no longer breaches this rule, so
		// any unresolved firing event for this (rule, scope) pair is marked
		// resolved. The store only touches rows with resolved_at IS NULL, so
		// repeated below-threshold evaluations are no-ops and never overwrite
		// an earlier resolved_at. Resolution never enqueues a webhook.
		if resolved, err := e.store.MarkAlertEventsResolved(ctx, rule.ID, scopeType, scopeID, e.now()); err != nil {
			e.logger.Warn("alert: resolve events for rule %s failed: %v", rule.ID, err)
		} else if resolved > 0 {
			e.persistSystemAudit(ctx, scopeType, scopeID, "alert_event.resolve", "alert_rule", rule.ID,
				fmt.Sprintf("resolved %d alert event(s) for rule %s", resolved, rule.ID),
				map[string]any{
					"alert_rule_id": rule.ID,
					"scope_type":    scopeType,
					"scope_id":      scopeID,
					"count":         resolved,
				})
		}
		return false
	}
	e.fireAndEnqueue(ctx, rule, scopeType, scopeID, value, spec, mctx)
	return true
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
	spec alertMetricSpec,
	mctx alertMetricContext,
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

	var activeSilence *time.Time
	if until, err := e.store.ActiveAlertEventSilence(ctx, rule.ID, scopeType, scopeID, now); err != nil {
		e.logger.Warn("alert: active silence lookup for rule %s failed: %v", rule.ID, err)
	} else if until != nil && until.After(now) {
		activeSilence = until
	}
	deliveryStatus := configstoreTables.AlertEventDeliveryStatusPending
	if activeSilence != nil {
		deliveryStatus = configstoreTables.AlertEventDeliveryStatusSkipped
	}
	event := &configstoreTables.TableAlertEvent{
		RuleID:         rule.ID,
		ScopeType:      scopeType,
		ScopeID:        scopeID,
		Event:          spec.event,
		Severity:       rule.EffectiveSeverity(),
		MetricValue:    value,
		Threshold:      rule.Threshold,
		Message:        spec.message(rule, value, mctx),
		DeliveryStatus: deliveryStatus,
		TriggeredAt:    now,
		SilencedUntil:  activeSilence,
	}
	if err := e.store.CreateAlertEvent(ctx, event); err != nil {
		e.logger.Warn("alert: write event for rule %s failed: %v", rule.ID, err)
		return
	}
	e.persistSystemAudit(ctx, scopeType, scopeID, "alert_event.trigger", "alert_event", event.ID,
		fmt.Sprintf("alert event triggered for rule %s", rule.ID),
		func() map[string]any {
			m := map[string]any{
				"alert_rule_id":  rule.ID,
				"alert_event_id": event.ID,
				"severity":       event.Severity,
				"metric":         rule.Metric,
				"scope_type":     scopeType,
				"scope_id":       scopeID,
				"threshold":      rule.Threshold,
				"metric_value":   value,
			}
			if activeSilence != nil {
				m["silenced_until"] = activeSilence.UTC().Format(time.RFC3339)
			}
			return m
		}())
	if activeSilence != nil {
		// Silenced: event is recorded (and advances cooldown because it carries
		// silenced_until), but notification delivery is skipped. Evaluation and
		// resolved_at recovery semantics are unchanged.
		return
	}
	e.persistAdminNotification(ctx, rule, event)
	e.fanoutExternal(ctx, rule, event)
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

// fanoutExternal queues opt-in SMTP/Slack deliveries for a firing alert. It is
// independent from the existing webhook channel path (rules without webhook
// channels still fan out) and is best-effort: panics/failures never affect
// alert persistence or the request path. Silenced firings never reach here
// (fireAndEnqueue returns early above).
func (e *AlertEvaluator) fanoutExternal(ctx context.Context, rule *configstoreTables.TableAlertRule, event *configstoreTables.TableAlertEvent) {
	if e == nil || e.externalNotifier == nil || rule == nil || event == nil {
		return
	}
	defer func() {
		if r := recover(); r != nil && e.logger != nil {
			e.logger.Warn("alert: external notification fanout for event %s panicked: %v", event.ID, r)
		}
	}()
	severity := strings.TrimSpace(event.Severity)
	if severity == "" {
		severity = rule.EffectiveSeverity()
	}
	input := extnotify.AlertEventInput{
		EventID:       event.ID,
		EventType:     event.Event,
		RuleID:        rule.ID,
		RuleName:      rule.Name,
		ScopeType:     event.ScopeType,
		ScopeID:       event.ScopeID,
		Severity:      severity,
		Metric:        rule.Metric,
		MetricValue:   event.MetricValue,
		Threshold:     event.Threshold,
		TriggeredAt:   event.TriggeredAt,
		SilencedUntil: event.SilencedUntil,
	}
	e.externalNotifier.FanoutAlert(ctx, input)
}

// alertNotificationWriter is an optional capability of the config store used
// by the evaluator to write admin-audience in-app notifications for fired
// alerts. Keeping it an optional assertion means test fakes that only
// implement AlertEvaluatorStore continue to work unchanged.
type alertNotificationWriter interface {
	CreateNotification(ctx context.Context, notification *configstoreTables.TableNotification) error
}

// alertTeamDirectory is an optional capability used to fan out team-scoped
// alert notifications to the team's active owners/admins.
type alertTeamDirectory interface {
	ListTeamMembers(ctx context.Context, teamID string) ([]configstoreTables.TableTeamMember, error)
}

// alertAuditWriter is an optional capability of the config store used to write
// best-effort persistent audit rows for background trigger/recovery actions.
type alertAuditWriter interface {
	CreateAuditLog(ctx context.Context, entry *configstoreTables.TableAuditLog) error
}

// persistSystemAudit writes one best-effort audit row for a system-driven
// alert lifecycle write. Credentials/payloads are never included.
func (e *AlertEvaluator) persistSystemAudit(ctx context.Context, scopeType, scopeID, action, targetType, targetID, summary string, after map[string]any) {
	if e == nil || e.store == nil {
		return
	}
	writer, ok := e.store.(alertAuditWriter)
	if !ok {
		return
	}
	defer func() {
		if r := recover(); r != nil && e.logger != nil {
			e.logger.Warn("alert: write audit event %s panicked: %v", action, r)
		}
	}()
	var teamIDPtr *string
	if scopeType == configstoreTables.AlertScopeTeam && strings.TrimSpace(scopeID) != "" {
		tid := strings.TrimSpace(scopeID)
		teamIDPtr = &tid
	}
	var afterJSON *string
	if len(after) > 0 {
		if raw, err := json.Marshal(after); err == nil && len(raw) <= 8192 {
			s := string(raw)
			afterJSON = &s
		}
	}
	row := &configstoreTables.TableAuditLog{
		ID:         uuid.NewString(),
		ActorType:  configstoreTables.AuditActorTypeSystem,
		ActorID:    "system",
		Action:     action,
		TargetType: targetType,
		TargetID:   &targetID,
		TeamID:     teamIDPtr,
		Summary:    summary,
		AfterJSON:  afterJSON,
		CreatedAt:  time.Now().UTC(),
	}
	if err := writer.CreateAuditLog(ctx, row); err != nil && e.logger != nil {
		e.logger.Warn("alert: write audit event %s failed: %v", action, err)
	}
}

// persistAdminNotification writes an admin-audience in-app notification for a
// fired alert event, plus member-audience notifications to active team
// owner/admins for team-scoped rules. Best-effort: failures are logged and
// never propagate to the request hot path. Title/body use fixed text + the
// fixed event enum only (never rule name, message, payload or credentials).
func (e *AlertEvaluator) persistAdminNotification(ctx context.Context, rule *configstoreTables.TableAlertRule, event *configstoreTables.TableAlertEvent) {
	if e == nil || e.store == nil || rule == nil || event == nil {
		return
	}
	if event.SilencedUntil != nil && event.SilencedUntil.After(e.now()) {
		return
	}
	writer, ok := e.store.(alertNotificationWriter)
	if !ok {
		return
	}
	defer func() {
		if r := recover(); r != nil {
			if e.logger != nil {
				e.logger.Warn("alert: write in-app notification for event %s panicked: %v", event.ID, r)
			}
		}
	}()
	var teamID *string
	if rule.ScopeType == configstoreTables.AlertScopeTeam && strings.TrimSpace(rule.ScopeID) != "" {
		tid := strings.TrimSpace(rule.ScopeID)
		teamID = &tid
	}
	kind := strings.TrimSpace(event.Event)
	if kind == "" {
		kind = "alert.triggered"
	}
	if len(kind) > 64 {
		kind = kind[:64]
	}
	link := "/workspace/alerting"
	target := event.ID
	row := &configstoreTables.TableNotification{
		ID:        uuid.NewString(),
		Audience:  configstoreTables.NotificationAudienceAdmin,
		TeamID:    teamID,
		Kind:      kind,
		Title:     "Alert triggered",
		Body:      fmt.Sprintf("An alert rule triggered (%s). Open the alerting center for details.", kind),
		Link:      &link,
		TargetID:  &target,
		CreatedAt: event.TriggeredAt.UTC(),
	}
	if err := writer.CreateNotification(ctx, row); err != nil && e.logger != nil {
		e.logger.Warn("alert: write in-app notification for event %s failed: %v", event.ID, err)
	}
	if teamID == nil {
		return
	}
	dir, ok := e.store.(alertTeamDirectory)
	if !ok {
		return
	}
	members, err := dir.ListTeamMembers(ctx, *teamID)
	if err != nil {
		if e.logger != nil {
			e.logger.Warn("alert: list team managers for %s failed: %v", *teamID, err)
		}
		return
	}
	seen := make(map[string]struct{})
	memberLink := "/member/teams/" + url.PathEscape(*teamID)
	for i := range members {
		m := members[i]
		if m.Status != configstoreTables.TeamMemberStatusActive {
			continue
		}
		if m.RoleInTeam != configstoreTables.TeamMemberRoleOwner && m.RoleInTeam != configstoreTables.TeamMemberRoleAdmin {
			continue
		}
		uid := strings.TrimSpace(m.UserID)
		if uid == "" {
			continue
		}
		if _, dup := seen[uid]; dup {
			continue
		}
		seen[uid] = struct{}{}
		uidCopy := uid
		memberLinkCopy := memberLink
		targetCopy := event.ID
		memberRow := &configstoreTables.TableNotification{
			ID:        uuid.NewString(),
			Audience:  configstoreTables.NotificationAudienceUser,
			UserID:    &uidCopy,
			TeamID:    teamID,
			Kind:      kind,
			Title:     "Team alert triggered",
			Body:      fmt.Sprintf("A team alert rule triggered (%s). Open the team workspace alerts tab for details.", kind),
			Link:      &memberLinkCopy,
			TargetID:  &targetCopy,
			CreatedAt: event.TriggeredAt.UTC(),
		}
		if err := writer.CreateNotification(ctx, memberRow); err != nil && e.logger != nil {
			e.logger.Warn("alert: write team in-app notification for event %s user %s failed: %v", event.ID, uid, err)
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

// budgetsToAlertScopes turns a budget row into the (scope_type, scope_id)
// pairs it can match. A VK-owned budget matches team and VK scopes (a team
// admin's rule and the VK's owner rule both apply); a customer-owned budget
// matches customer + global.
//
// Model-config budgets always emit AlertScopeModel with scope_id =
// model_config_id (the TableBudget.ModelConfigID convention, matching existing
// rule data). When the resolved model config is user-scoped (member quota,
// typically ModelName="*"), the budget also fans out to AlertScopeUser with
// scope_id = the model config's scope_id (the user_id) so user-scoped rules
// can fire without a new alert→user mapping table.
func budgetsToAlertScopes(budget *configstoreTables.TableBudget, modelConfig *configstoreTables.TableModelConfig) []alertScope {
	out := make([]alertScope, 0, 4)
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
		if modelConfig != nil &&
			strings.EqualFold(strings.TrimSpace(modelConfig.Scope), configstoreTables.ModelConfigScopeUser) &&
			modelConfig.ScopeID != nil {
			if userID := strings.TrimSpace(*modelConfig.ScopeID); userID != "" {
				out = append(out, alertScope{configstoreTables.AlertScopeUser, userID})
			}
		}
	}
	if len(out) == 0 {
		out = append(out, alertScope{configstoreTables.AlertScopeGlobal, ""})
	}
	return out
}

// alertMetricContext carries per-evaluation context used to render a
// human-readable event message (e.g. the budget's effective max).
type alertMetricContext struct {
	max float64
}

// alertMetricSpec is the single source of truth for how one metric is
// messaged and turned into a webhook event.
type alertMetricSpec struct {
	event   string
	message func(rule *configstoreTables.TableAlertRule, value float64, mctx alertMetricContext) string
}

// alertBudgetMetricSpec is the inline-path spec: it additionally knows how to
// observe the metric from a live budget row.
type alertBudgetMetricSpec struct {
	alertMetricSpec
	value func(budget *configstoreTables.TableBudget, max float64) (float64, bool)
}

var budgetUsagePercentSpec = alertBudgetMetricSpec{
	alertMetricSpec: alertMetricSpec{
		event: string(configstoreTables.WebhookEventAlertBudgetThreshold),
		message: func(rule *configstoreTables.TableAlertRule, value float64, mctx alertMetricContext) string {
			return fmt.Sprintf("%s fired: %.2f%% of $%.4f (threshold %.2f%%)", rule.Name, value, mctx.max, rule.Threshold)
		},
	},
	value: func(budget *configstoreTables.TableBudget, max float64) (float64, bool) {
		if max <= 0 {
			return 0, false
		}
		return budget.CurrentUsage / max * 100, true
	},
}

var budgetUsageAmountSpec = alertBudgetMetricSpec{
	alertMetricSpec: alertMetricSpec{
		event: string(configstoreTables.WebhookEventAlertBudgetThreshold),
		message: func(rule *configstoreTables.TableAlertRule, value float64, mctx alertMetricContext) string {
			return fmt.Sprintf("%s fired: $%.2f used of $%.2f (threshold $%.2f)", rule.Name, value, mctx.max, rule.Threshold)
		},
	},
	value: func(budget *configstoreTables.TableBudget, _ float64) (float64, bool) {
		return budget.CurrentUsage, true
	},
}

// spendRateSpec observes dollars per hour (actual spend口径, derived from
// budget_snapshots by the background alert_metric job).
var spendRateSpec = alertMetricSpec{
	event: string(configstoreTables.WebhookEventAlertSpendRate),
	message: func(rule *configstoreTables.TableAlertRule, value float64, _ alertMetricContext) string {
		return fmt.Sprintf("%s fired: spend rate $%.2f/h (threshold $%.2f/h)", rule.Name, value, rule.Threshold)
	},
}

// errorRateSpec observes error percentage (error requests / completed
// requests over AlertErrorRateWindow, computed by the background job).
var errorRateSpec = alertMetricSpec{
	event: string(configstoreTables.WebhookEventAlertErrorRate),
	message: func(rule *configstoreTables.TableAlertRule, value float64, _ alertMetricContext) string {
		return fmt.Sprintf("%s fired: error rate %.2f%% over the last %.0f minutes (threshold %.2f%%)",
			rule.Name, value, configstoreTables.AlertErrorRateWindow.Minutes(), rule.Threshold)
	},
}

// rateLimitRateSpec observes the percentage of 429/rate-limited requests over
// the shared rolling window (computed by the background job).
var rateLimitRateSpec = alertMetricSpec{
	event: string(configstoreTables.WebhookEventAlertRateLimitRate),
	message: func(rule *configstoreTables.TableAlertRule, value float64, _ alertMetricContext) string {
		return fmt.Sprintf("%s fired: rate limit rate %.2f%% over the last %.0f minutes (threshold %.2f%%)",
			rule.Name, value, configstoreTables.AlertMetricRollingWindow.Minutes(), rule.Threshold)
	},
}

// latencyP95Spec observes request latency p95 in milliseconds over the shared
// rolling window (computed by the background job).
var latencyP95Spec = alertMetricSpec{
	event: string(configstoreTables.WebhookEventAlertLatencyP95),
	message: func(rule *configstoreTables.TableAlertRule, value float64, _ alertMetricContext) string {
		return fmt.Sprintf("%s fired: latency p95 %.1f ms over the last %.0f minutes (threshold %.1f ms)",
			rule.Name, value, configstoreTables.AlertMetricRollingWindow.Minutes(), rule.Threshold)
	},
}

// alertMetricSpecFor returns the spec for every metric with an evaluator.
// spend_rate / error_rate / rate_limit_rate / latency_p95_ms have specs here
// (for messages/events) but are NOT observed on the inline path —
// metricObservationFor only handles the budget metrics.
func alertMetricSpecFor(metric string) (alertMetricSpec, bool) {
	switch metric {
	case configstoreTables.AlertMetricBudgetUsagePercent:
		return budgetUsagePercentSpec.alertMetricSpec, true
	case configstoreTables.AlertMetricBudgetUsageAmount:
		return budgetUsageAmountSpec.alertMetricSpec, true
	case configstoreTables.AlertMetricSpendRate:
		return spendRateSpec, true
	case configstoreTables.AlertMetricErrorRate:
		return errorRateSpec, true
	case configstoreTables.AlertMetricRateLimitRate:
		return rateLimitRateSpec, true
	case configstoreTables.AlertMetricLatencyP95Ms:
		return latencyP95Spec, true
	default:
		return alertMetricSpec{}, false
	}
}

// metricObservationFor resolves the inline budget metric's spec, observed
// value and unit from a budget. Both ruleMetricMatches and evaluateOne go
// through here so availability and semantics cannot diverge.
func metricObservationFor(rule *configstoreTables.TableAlertRule, budget *configstoreTables.TableBudget) (alertMetricSpec, float64, bool) {
	var spec alertBudgetMetricSpec
	switch rule.Metric {
	case configstoreTables.AlertMetricBudgetUsagePercent:
		spec = budgetUsagePercentSpec
	case configstoreTables.AlertMetricBudgetUsageAmount:
		spec = budgetUsageAmountSpec
	default:
		return alertMetricSpec{}, 0, false
	}
	value, ok := spec.value(budget, budget.EffectiveMaxLimit())
	if !ok {
		return alertMetricSpec{}, 0, false
	}
	return spec.alertMetricSpec, value, true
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
	return string(configstoreTables.WebhookEventAlertBudgetThreshold)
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

// lookupModelConfig resolves a budget's owning model config through the
// in-process TTL cache. Failures (including not-found) are cached as nil for
// one TTL window so hot-path evaluations degrade to model-scope-only without
// hammering the store.
func (e *AlertEvaluator) lookupModelConfig(ctx context.Context, id string) *configstoreTables.TableModelConfig {
	if e == nil || e.store == nil || id == "" {
		return nil
	}
	now := e.now()
	e.modelConfigMu.Lock()
	if entry, ok := e.modelConfigs[id]; ok && now.Before(entry.expires) {
		mc := entry.mc
		e.modelConfigMu.Unlock()
		return mc
	}
	e.modelConfigMu.Unlock()

	mc, err := e.store.GetModelConfigByID(ctx, id)
	if err != nil {
		e.logger.Debug("alert: model config %s lookup failed: %v", id, err)
		mc = nil
	}

	e.modelConfigMu.Lock()
	if e.modelConfigs == nil {
		e.modelConfigs = make(map[string]cachedModelConfig)
	}
	e.modelConfigs[id] = cachedModelConfig{mc: mc, expires: now.Add(alertModelConfigCacheTTL)}
	e.modelConfigMu.Unlock()
	return mc
}

func (e *AlertEvaluator) alertScopesForBudget(ctx context.Context, budget *configstoreTables.TableBudget) []alertScope {
	var mc *configstoreTables.TableModelConfig
	if budget != nil && budget.ModelConfigID != nil && *budget.ModelConfigID != "" {
		mc = e.lookupModelConfig(ctx, *budget.ModelConfigID)
	}
	return budgetsToAlertScopes(budget, mc)
}

// EvaluateSpendRate is the background metric entry point for spend_rate rules.
// It evaluates every enabled spend_rate rule matching the budget's scopes
// against the observed $/hour rate, reusing the unified
// trigger/cooldown/delivery/recovery chain. Returns the number of rules whose
// threshold matched.
func (e *AlertEvaluator) EvaluateSpendRate(ctx context.Context, budget *configstoreTables.TableBudget, ratePerHour float64) int {
	if e == nil || budget == nil {
		return 0
	}
	matched := 0
	mctx := alertMetricContext{max: budget.EffectiveMaxLimit()}
	for _, scope := range e.alertScopesForBudget(ctx, budget) {
		rules, err := e.rules.Get(ctx, e.store, scope.ScopeType, scope.ScopeID)
		if err != nil {
			e.logger.Warn("alert: list rules for %s/%s failed: %v", scope.ScopeType, scope.ScopeID, err)
			continue
		}
		for i := range rules {
			rule := &rules[i]
			if rule.Metric != configstoreTables.AlertMetricSpendRate {
				continue
			}
			if e.evaluateRuleValue(ctx, rule, scope.ScopeType, scope.ScopeID, ratePerHour, spendRateSpec, mctx) {
				matched++
			}
		}
	}
	return matched
}

// EvaluateErrorRate is the background metric entry point for error_rate rules.
// It enumerates enabled error_rate rules across all scopes and asks observe
// for each rule's window error rate (percent). A nil/error/unavailable
// observation is skipped without creating or resolving events; an observed
// value goes through the unified trigger/cooldown/delivery/recovery chain.
func (e *AlertEvaluator) EvaluateErrorRate(ctx context.Context, observe func(ctx context.Context, rule *configstoreTables.TableAlertRule) (float64, bool, error)) int {
	return e.evaluateObservedMetric(ctx, configstoreTables.AlertMetricErrorRate, errorRateSpec, observe)
}

// EvaluateRateLimitRate is the background metric entry point for
// rate_limit_rate rules (429/rate-limited request percentage).
func (e *AlertEvaluator) EvaluateRateLimitRate(ctx context.Context, observe func(ctx context.Context, rule *configstoreTables.TableAlertRule) (float64, bool, error)) int {
	return e.evaluateObservedMetric(ctx, configstoreTables.AlertMetricRateLimitRate, rateLimitRateSpec, observe)
}

// EvaluateLatencyP95 is the background metric entry point for latency_p95_ms
// rules.
func (e *AlertEvaluator) EvaluateLatencyP95(ctx context.Context, observe func(ctx context.Context, rule *configstoreTables.TableAlertRule) (float64, bool, error)) int {
	return e.evaluateObservedMetric(ctx, configstoreTables.AlertMetricLatencyP95Ms, latencyP95Spec, observe)
}

// evaluateObservedMetric enumerates enabled rules for one logstore-backed
// metric, asks observe for each rule's rolling window value, and routes
// available observations through the unified trigger/cooldown/recovery chain.
func (e *AlertEvaluator) evaluateObservedMetric(
	ctx context.Context,
	metric string,
	spec alertMetricSpec,
	observe func(ctx context.Context, rule *configstoreTables.TableAlertRule) (float64, bool, error),
) int {
	if e == nil || observe == nil {
		return 0
	}
	rules, err := e.store.ListEnabledAlertRulesByMetric(ctx, metric)
	if err != nil {
		e.logger.Warn("alert: list %s rules failed: %v", metric, err)
		return 0
	}
	matched := 0
	for i := range rules {
		rule := &rules[i]
		if rule.Status != configstoreTables.AlertStatusEnabled {
			continue
		}
		value, available, err := observe(ctx, rule)
		if err != nil {
			e.logger.Warn("alert: %s observation for rule %s failed: %v", metric, rule.ID, err)
			continue
		}
		if !available {
			continue
		}
		if e.evaluateRuleValue(ctx, rule, rule.ScopeType, rule.ScopeID, value, spec, alertMetricContext{}) {
			matched++
		}
	}
	return matched
}
