// Package handlers - alerting.go implements the alert-rule admin API:
// CRUD over alert_rules, paginated alert_events queries, and the budget
// projection endpoint that consumes budget_snapshots. The hot-path soft /
// hard alert emission is wired into plugins/governance/alert_evaluator.go
// and never touches this file.
package handlers

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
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
	"github.com/pin-gou/celer-route/framework/sidekiq"
	"github.com/pin-gou/celer-route/framework/sidekiq/jobs"
	"github.com/pin-gou/celer-route/framework/webhooks"
	"github.com/pin-gou/celer-route/transports/celer-route-http/lib"
	"github.com/valyala/fasthttp"
)

// AlertingHandler implements the admin-side alert rule / event / projection
// surface. It is intentionally a thin wrapper over the configstore +
// dispatcher + sidekiq wiring: no business logic lives here that should
// belong in plugins/governance/alert_evaluator.go.
type AlertingHandler struct {
	store      configstore.ConfigStore
	dispatcher *webhooks.Dispatcher
	sidekiq    *sidekiq.Runner
	rulesCache AlertRulesInvalidator // optional — see InvalidateRules below
	logsStore  logstore.LogStore     // optional — powers delivery-result enrichment
}

// AlertRulesInvalidator is the tiny seam the handlers package depends on
// from the governance plugin: writing to alert_rules must drop the in-
// process cache so the next soft-threshold evaluation repopulates. The
// concrete *governance.AlertRuleCache satisfies this; declaring it here
// (instead of importing plugins/governance) keeps the layering rule
// transports → plugins intact.
type AlertRulesInvalidator interface {
	Invalidate()
}

// NewAlertingHandler builds the handler. dispatcher and sidekiq may be
// nil when the gateway runs without alert delivery / background jobs —
// the handler still serves the read paths and the CRUD endpoints, but
// rule-test and snapshot-now return 503 with a clear error.
func NewAlertingHandler(store configstore.ConfigStore, dispatcher *webhooks.Dispatcher, runner *sidekiq.Runner) *AlertingHandler {
	return &AlertingHandler{store: store, dispatcher: dispatcher, sidekiq: runner}
}

// SetRulesCache wires the alert-rules cache so write-path handlers can
// invalidate it after a successful CRUD. Pass nil to disable (handlers
// silently skip invalidation when no cache is set, so an enterprise-only
// build without alert rules keeps working).
func (h *AlertingHandler) SetRulesCache(c AlertRulesInvalidator) {
	h.rulesCache = c
}

// SetLogsStore wires optional delivery-history enrichment for alert events.
// The log store is consulted through the optional
// ListWebhookDeliveriesByAsyncJobIDs capability so stores that do not
// implement it simply leave events without delivery_results.
func (h *AlertingHandler) SetLogsStore(logsStore logstore.LogStore) {
	if h == nil || h.store == nil || logsStore == nil {
		return
	}
	h.logsStore = logsStore
	lister, ok := logsStore.(interface {
		ListWebhookDeliveriesByAsyncJobIDs(ctx context.Context, asyncJobIDs []string) (map[string][]logstore.WebhookDelivery, error)
	})
	if !ok {
		return
	}
	h.store.SetAlertDeliveryLookup(func(ctx context.Context, asyncJobIDs []string) (map[string][]configstore.AlertDeliveryRecord, error) {
		raw, err := lister.ListWebhookDeliveriesByAsyncJobIDs(ctx, asyncJobIDs)
		if err != nil {
			return nil, err
		}
		out := make(map[string][]configstore.AlertDeliveryRecord, len(raw))
		for jobID, deliveries := range raw {
			records := make([]configstore.AlertDeliveryRecord, 0, len(deliveries))
			for _, d := range deliveries {
				records = append(records, configstore.AlertDeliveryRecord{
					ID:         d.ID,
					WebhookID:  d.WebhookID,
					EndpointID: d.EndpointID,
					AsyncJobID: d.AsyncJobID,
					Event:      string(d.Event),
					AttemptNo:  d.AttemptNo,
					Outcome:    string(d.Outcome),
					StatusCode: d.StatusCode,
					Error:      d.Error,
					CreatedAt:  d.CreatedAt,
				})
			}
			out[jobID] = records
		}
		return out, nil
	})
}

// invalidateRules is the single invalidation point. nil-safe: handlers
// that run before SetRulesCache (e.g. legacy callers) keep working.
func (h *AlertingHandler) invalidateRules() {
	if h.rulesCache != nil {
		h.rulesCache.Invalidate()
	}
}

// RegisterRoutes mounts the alert rule + event + projection endpoints.
// All routes are admin-gated via the auth middleware applied at the
// router level — see transports/celer-route-http/server/server.go.
func (h *AlertingHandler) RegisterRoutes(r *router.Router, middlewares ...schemas.BifrostHTTPMiddleware) {
	r.GET("/api/alert-rules", lib.ChainMiddlewares(h.listAlertRules, middlewares...))
	r.POST("/api/alert-rules", lib.ChainMiddlewares(h.createAlertRule, middlewares...))
	r.GET("/api/alert-rules/{id}", lib.ChainMiddlewares(h.getAlertRule, middlewares...))
	r.PUT("/api/alert-rules/{id}", lib.ChainMiddlewares(h.updateAlertRule, middlewares...))
	r.DELETE("/api/alert-rules/{id}", lib.ChainMiddlewares(h.deleteAlertRule, middlewares...))
	r.POST("/api/alert-rules/{id}/test", lib.ChainMiddlewares(h.testAlertRule, middlewares...))
	r.GET("/api/alert-events", lib.ChainMiddlewares(h.listAlertEvents, middlewares...))
	r.GET("/api/alert-events/{id}", lib.ChainMiddlewares(h.getAlertEvent, middlewares...))
	r.POST("/api/alert-events/{id}/ack", lib.ChainMiddlewares(h.ackAlertEvent, middlewares...))
	r.POST("/api/alert-events/{id}/silence", lib.ChainMiddlewares(h.silenceAlertEvent, middlewares...))
	r.GET("/api/governance/budgets/{id}/projection", lib.ChainMiddlewares(h.budgetProjection, middlewares...))
	r.POST("/api/alert-rules/snapshot-budgets", lib.ChainMiddlewares(h.snapshotBudgetsNow, middlewares...))
}

// alertRuleRequest is the caller-editable shape for create + update. The
// id is server-minted on create; comparison defaults to gte and status to
// enabled when blank. The metric field is validated server-side (see
// tables.AlertMetricDisabledReason) so metrics without an evaluator return
// 422 even if the UI somehow sends them.
type alertRuleRequest struct {
	Name            string                `json:"name"`
	ScopeType       string                `json:"scope_type"`
	ScopeID         string                `json:"scope_id"`
	Metric          string                `json:"metric"`
	Severity        string                `json:"severity"`
	Threshold       float64               `json:"threshold"`
	Comparison      string                `json:"comparison"`
	CooldownMinutes int                   `json:"cooldown_minutes"`
	Status          string                `json:"status"`
	Channels        []tables.AlertChannel `json:"channels"`
}

func (r *alertRuleRequest) toTable(id string) *tables.TableAlertRule {
	return &tables.TableAlertRule{
		ID:              id,
		Name:            r.Name,
		ScopeType:       r.ScopeType,
		ScopeID:         r.ScopeID,
		Metric:          r.Metric,
		Severity:        r.Severity,
		Threshold:       r.Threshold,
		Comparison:      r.Comparison,
		CooldownMinutes: r.CooldownMinutes,
		Status:          r.Status,
		Channels:        r.Channels,
	}
}

func (h *AlertingHandler) createAlertRule(ctx *fasthttp.RequestCtx) {
	if h.store == nil {
		SendError(ctx, fasthttp.StatusServiceUnavailable, "Config store unavailable")
		return
	}
	var req alertRuleRequest
	if err := sonic.Unmarshal(ctx.PostBody(), &req); err != nil {
		SendError(ctx, fasthttp.StatusBadRequest, "Invalid request payload")
		return
	}
	if reason := tables.AlertMetricDisabledReason(req.Metric); reason != "" {
		SendError(ctx, fasthttp.StatusUnprocessableEntity, reason)
		return
	}
	severity, sevErr := tables.NormalizeAlertSeverity(req.Severity)
	if sevErr != nil {
		SendError(ctx, fasthttp.StatusBadRequest, sevErr.Error())
		return
	}
	req.Severity = severity
	rule := req.toTable(uuid.NewString())
	actor := auditAdminActor(ctx, h.store)
	if strings.TrimSpace(actor) != "" {
		creator := strings.TrimSpace(actor)
		rule.CreatedByUserID = &creator
	}
	if err := h.store.CreateAlertRule(ctx, rule); err != nil {
		SendError(ctx, fasthttp.StatusBadRequest, "Failed to create alert rule: "+err.Error())
		return
	}
	h.invalidateRules()
	logAudit("alert_rule.create", auditActorAdmin, actor, auditOutcomeOK, "alert_rule_id", rule.ID, "metric", rule.Metric, "severity", rule.Severity)
	persistAuditEvent(ctx, h.store, auditEvent{
		ActorType:  auditActorAdmin,
		ActorID:    actor,
		Action:     "alert_rule.create",
		TargetType: "alert_rule",
		TargetID:   rule.ID,
		Summary:    fmt.Sprintf("created alert rule %s (%s)", rule.Name, rule.Metric),
		After:      map[string]any{"alert_rule_id": rule.ID, "name": rule.Name, "metric": rule.Metric, "severity": rule.Severity, "created_by_user_id": rule.CreatedByUserID, "threshold": rule.Threshold, "comparison": rule.Comparison, "enabled": rule.Status == tables.AlertStatusEnabled, "scope_type": rule.ScopeType, "scope_id": rule.ScopeID},
	})
	SendJSON(ctx, rule)
}

func (h *AlertingHandler) updateAlertRule(ctx *fasthttp.RequestCtx) {
	if h.store == nil {
		SendError(ctx, fasthttp.StatusServiceUnavailable, "Config store unavailable")
		return
	}
	id, ok := ctx.UserValue("id").(string)
	if !ok || id == "" {
		SendError(ctx, fasthttp.StatusBadRequest, "Invalid rule id")
		return
	}
	existing, err := h.store.GetAlertRuleByID(ctx, id)
	if err != nil || existing == nil {
		SendError(ctx, fasthttp.StatusNotFound, "Alert rule not found")
		return
	}
	var req alertRuleRequest
	if err := sonic.Unmarshal(ctx.PostBody(), &req); err != nil {
		SendError(ctx, fasthttp.StatusBadRequest, "Invalid request payload")
		return
	}
	if reason := tables.AlertMetricDisabledReason(req.Metric); reason != "" {
		SendError(ctx, fasthttp.StatusUnprocessableEntity, reason)
		return
	}
	if strings.TrimSpace(req.Severity) == "" {
		req.Severity = existing.EffectiveSeverity()
	}
	severity, sevErr := tables.NormalizeAlertSeverity(req.Severity)
	if sevErr != nil {
		SendError(ctx, fasthttp.StatusBadRequest, sevErr.Error())
		return
	}
	req.Severity = severity
	merged := req.toTable(id)
	merged.ID = existing.ID
	merged.CreatedAt = existing.CreatedAt
	merged.CreatedByUserID = existing.CreatedByUserID
	if err := h.store.UpdateAlertRule(ctx, merged); err != nil {
		SendError(ctx, fasthttp.StatusBadRequest, "Failed to update alert rule: "+err.Error())
		return
	}
	h.invalidateRules()
	actor := auditAdminActor(ctx, h.store)
	logAudit("alert_rule.update", auditActorAdmin, actor, auditOutcomeOK, "alert_rule_id", merged.ID, "metric", merged.Metric, "severity", merged.Severity)
	persistAuditEvent(ctx, h.store, auditEvent{
		ActorType:  auditActorAdmin,
		ActorID:    actor,
		Action:     "alert_rule.update",
		TargetType: "alert_rule",
		TargetID:   merged.ID,
		Summary:    fmt.Sprintf("updated alert rule %s", merged.Name),
		Before:     map[string]any{"alert_rule_id": existing.ID, "name": existing.Name, "metric": existing.Metric, "severity": existing.EffectiveSeverity(), "threshold": existing.Threshold, "comparison": existing.Comparison, "enabled": existing.Status == tables.AlertStatusEnabled, "scope_type": existing.ScopeType, "scope_id": existing.ScopeID},
		After:      map[string]any{"alert_rule_id": merged.ID, "name": merged.Name, "metric": merged.Metric, "severity": merged.Severity, "threshold": merged.Threshold, "comparison": merged.Comparison, "enabled": merged.Status == tables.AlertStatusEnabled, "scope_type": merged.ScopeType, "scope_id": merged.ScopeID},
	})
	SendJSON(ctx, merged)
}

func (h *AlertingHandler) deleteAlertRule(ctx *fasthttp.RequestCtx) {
	if h.store == nil {
		SendError(ctx, fasthttp.StatusServiceUnavailable, "Config store unavailable")
		return
	}
	id, ok := ctx.UserValue("id").(string)
	if !ok || id == "" {
		SendError(ctx, fasthttp.StatusBadRequest, "Invalid rule id")
		return
	}
	if err := h.store.DeleteAlertRule(ctx, id); err != nil {
		if errors.Is(err, configstore.ErrNotFound) {
			SendError(ctx, fasthttp.StatusNotFound, "Alert rule not found")
			return
		}
		SendError(ctx, fasthttp.StatusInternalServerError, "Failed to delete alert rule: "+err.Error())
		return
	}
	h.invalidateRules()
	actor := auditAdminActor(ctx, h.store)
	logAudit("alert_rule.delete", auditActorAdmin, actor, auditOutcomeOK, "alert_rule_id", id)
	persistAuditEvent(ctx, h.store, auditEvent{
		ActorType:  auditActorAdmin,
		ActorID:    actor,
		Action:     "alert_rule.delete",
		TargetType: "alert_rule",
		TargetID:   id,
		Summary:    fmt.Sprintf("deleted alert rule %s", id),
		After:      map[string]any{"alert_rule_id": id},
	})
	SendJSON(ctx, map[string]any{"deleted": id})
}

func (h *AlertingHandler) listAlertRules(ctx *fasthttp.RequestCtx) {
	if h.store == nil {
		SendError(ctx, fasthttp.StatusServiceUnavailable, "Config store unavailable")
		return
	}
	severityRaw := string(ctx.QueryArgs().Peek("severity"))
	severity := ""
	if strings.TrimSpace(severityRaw) != "" {
		norm, err := tables.NormalizeAlertSeverity(severityRaw)
		if err != nil {
			SendError(ctx, fasthttp.StatusBadRequest, err.Error())
			return
		}
		severity = norm
	}
	params := configstore.AlertRulesQueryParams{
		ScopeType: string(ctx.QueryArgs().Peek("scope_type")),
		ScopeID:   string(ctx.QueryArgs().Peek("scope_id")),
		Metric:    string(ctx.QueryArgs().Peek("metric")),
		Status:    string(ctx.QueryArgs().Peek("status")),
		Severity:  severity,
		Search:    string(ctx.QueryArgs().Peek("search")),
		Limit:     parseIntDefault(string(ctx.QueryArgs().Peek("limit")), 50),
		Offset:    parseIntDefault(string(ctx.QueryArgs().Peek("offset")), 0),
	}
	rules, total, err := h.store.ListAlertRules(ctx, params)
	if err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, "Failed to list alert rules: "+err.Error())
		return
	}
	SendJSON(ctx, map[string]any{
		"rules":  rules,
		"total":  total,
		"limit":  params.Limit,
		"offset": params.Offset,
	})
}

func (h *AlertingHandler) getAlertRule(ctx *fasthttp.RequestCtx) {
	if h.store == nil {
		SendError(ctx, fasthttp.StatusServiceUnavailable, "Config store unavailable")
		return
	}
	id, ok := ctx.UserValue("id").(string)
	if !ok || id == "" {
		SendError(ctx, fasthttp.StatusBadRequest, "Invalid rule id")
		return
	}
	rule, err := h.store.GetAlertRuleByID(ctx, id)
	if err != nil || rule == nil {
		SendError(ctx, fasthttp.StatusNotFound, "Alert rule not found")
		return
	}
	// Best-effort recent events (last 10) for the rule list view.
	recent, _, _ := h.store.ListAlertEvents(ctx, configstore.AlertEventsQueryParams{
		RuleID: rule.ID,
		Limit:  10,
	})
	SendJSON(ctx, map[string]any{
		"rule":          rule,
		"recent_events": recent,
	})
}

// testAlertRule fires a synthetic alert_event through the configured
// channels so admins can verify webhook wiring without waiting for a real
// budget fire. Returns one entry per channel with the real delivery result
// (delivered/failed/disabled/not_subscribed/endpoint_not_found) plus a
// summary — never a fake success for a channel that was skipped.
func (h *AlertingHandler) testAlertRule(ctx *fasthttp.RequestCtx) {
	if h.store == nil || h.dispatcher == nil {
		SendError(ctx, fasthttp.StatusServiceUnavailable, "Alert delivery not configured")
		return
	}
	id, ok := ctx.UserValue("id").(string)
	if !ok || id == "" {
		SendError(ctx, fasthttp.StatusBadRequest, "Invalid rule id")
		return
	}
	rule, err := h.store.GetAlertRuleByID(ctx, id)
	if err != nil || rule == nil {
		SendError(ctx, fasthttp.StatusNotFound, "Alert rule not found")
		return
	}
	now := time.Now().UTC()
	eventType := testEventForMetric(rule.Metric)
	// Plain UUID (36 chars) so the id fits alert_events.id varchar(36) on
	// Postgres and stays a valid uuid for lookups.
	event := &tables.TableAlertEvent{
		ID:             uuid.NewString(),
		RuleID:         rule.ID,
		ScopeType:      rule.ScopeType,
		ScopeID:        rule.ScopeID,
		Event:          string(eventType),
		Severity:       rule.EffectiveSeverity(),
		MetricValue:    rule.Threshold,
		Threshold:      rule.Threshold,
		Message:        fmt.Sprintf("Test event for rule %q (no real threshold breach)", rule.Name),
		DeliveryStatus: tables.AlertEventDeliveryStatusPending,
		TriggeredAt:    now,
	}
	channels := make([]map[string]any, 0, len(rule.Channels))
	delivered, failed, skipped := 0, 0, 0
	foundEndpoint := false
	for _, ch := range rule.Channels {
		if ch.Type != tables.AlertChannelTypeWebhook || ch.WebhookID == "" {
			continue
		}
		endpoint, ok := endpointByIDFromDispatcher(h.dispatcher, ch.WebhookID)
		if !ok {
			skipped++
			channels = append(channels, map[string]any{
				"webhook_id": ch.WebhookID,
				"status":     "endpoint_not_found",
				"error":      "webhook endpoint not found",
			})
			continue
		}
		foundEndpoint = true
		if endpoint.Disabled {
			skipped++
			channels = append(channels, map[string]any{
				"webhook_id": ch.WebhookID,
				"status":     "disabled",
				"error":      "webhook endpoint is disabled",
			})
			continue
		}
		if !slices.Contains(endpoint.Events, eventType) {
			skipped++
			channels = append(channels, map[string]any{
				"webhook_id": ch.WebhookID,
				"status":     "not_subscribed",
				"error":      fmt.Sprintf("webhook endpoint is not subscribed to %s", eventType),
			})
			continue
		}
		statusCode, err := h.dispatcher.DeliverTest(ctx, endpoint, eventType)
		out := map[string]any{
			"webhook_id":  ch.WebhookID,
			"status_code": statusCode,
		}
		if err != nil {
			out["error"] = err.Error()
			out["status"] = "failed"
			failed++
		} else {
			out["status"] = "delivered"
			delivered++
		}
		channels = append(channels, out)
	}
	warning := ""
	if len(channels) == 0 {
		warning = "rule has no webhook channels to test"
	} else if failed > 0 || skipped > 0 {
		warning = fmt.Sprintf("%d of %d channel(s) were not delivered", failed+skipped, len(channels))
	}
	if foundEndpoint {
		switch {
		case failed > 0:
			event.DeliveryStatus = tables.AlertEventDeliveryStatusFailed
		case delivered > 0:
			event.DeliveryStatus = tables.AlertEventDeliveryStatusDelivered
		default:
			event.DeliveryStatus = tables.AlertEventDeliveryStatusSkipped
		}
		// Also drop a real event row so the API list reflects the test fire.
		if err := h.store.CreateAlertEvent(ctx, event); err != nil {
			// Don't fail the test delivery — the webhook enqueue already
			// happened. Surface the persistence failure in the response so the
			// admin is not misled into thinking the audit row exists.
			if warning != "" {
				warning += "; "
			}
			warning += "test event row not persisted: " + err.Error()
		} else {
			notifyAdminBestEffort(ctx, h.store, "", notificationKindAlertTriggered,
				"Test alert triggered",
				"A test alert event was fired from the alerting center.",
				"/workspace/alerting", event.ID)
		}
	}
	resp := map[string]any{
		"event_id": event.ID,
		"channels": channels,
		"summary": map[string]any{
			"total":     len(channels),
			"delivered": delivered,
			"failed":    failed,
			"skipped":   skipped,
			"ok":        len(channels) > 0 && delivered == len(channels),
		},
	}
	if warning != "" {
		resp["warning"] = warning
	}
	actor := auditAdminActor(ctx, h.store)
	persistAuditEvent(ctx, h.store, auditEvent{
		ActorType: auditActorAdmin, ActorID: actor, Action: "alert_rule.test",
		TargetType: "alert_rule", TargetID: rule.ID,
		Summary: fmt.Sprintf("fired test event for alert rule %s (%d channel(s))", rule.Name, len(channels)),
		After:   map[string]any{"alert_rule_id": rule.ID, "alert_event_id": event.ID, "metric": rule.Metric, "severity": rule.Severity, "count": len(channels), "outcome": auditOutcomeOK},
	})
	SendJSON(ctx, resp)
}

// testEventForMetric picks the right webhook event for the test row. The
// rule's metric maps to the alert.* event family; budget.exceeded is
// reserved for the 402 path and never used for a manual test.
func testEventForMetric(metric string) tables.WebhookEvent {
	switch metric {
	case tables.AlertMetricSpendRate:
		return tables.WebhookEventAlertSpendRate
	case tables.AlertMetricErrorRate:
		return tables.WebhookEventAlertErrorRate
	case tables.AlertMetricRateLimitRate:
		return tables.WebhookEventAlertRateLimitRate
	case tables.AlertMetricLatencyP95Ms:
		return tables.WebhookEventAlertLatencyP95
	default:
		return tables.WebhookEventAlertBudgetThreshold
	}
}

// endpointByIDFromDispatcher pulls a webhook endpoint through the
// dispatcher's resolver so the test delivery path uses the same in-memory
// view the live queue does. We expose a thin wrapper on Dispatcher
// (framework/webhooks.WebhookEndpointByID) so this handler can look up
// the endpoint without reaching into unexported fields.
func endpointByIDFromDispatcher(d *webhooks.Dispatcher, id string) (*tables.TableWebhookEndpoint, bool) {
	return d.WebhookEndpointByID(id)
}

func (h *AlertingHandler) listAlertEvents(ctx *fasthttp.RequestCtx) {
	if h.store == nil {
		SendError(ctx, fasthttp.StatusServiceUnavailable, "Config store unavailable")
		return
	}
	args := ctx.QueryArgs()
	state := strings.ToLower(strings.TrimSpace(string(args.Peek("state"))))
	if state != "" && state != "firing" && state != "resolved" {
		SendError(ctx, fasthttp.StatusBadRequest, "Invalid state parameter: must be firing or resolved")
		return
	}
	severityRaw := string(args.Peek("severity"))
	severity := ""
	if strings.TrimSpace(severityRaw) != "" {
		norm, err := tables.NormalizeAlertSeverity(severityRaw)
		if err != nil {
			SendError(ctx, fasthttp.StatusBadRequest, err.Error())
			return
		}
		severity = norm
	}
	ackRaw := strings.ToLower(strings.TrimSpace(string(args.Peek("acknowledged"))))
	acknowledged := ""
	if ackRaw != "" {
		switch ackRaw {
		case "true", "1", "ack", "acked", "acknowledged":
			acknowledged = "true"
		case "false", "0", "unack", "unacked", "unacknowledged":
			acknowledged = "false"
		default:
			SendError(ctx, fasthttp.StatusBadRequest, "Invalid acknowledged parameter: must be true or false")
			return
		}
	}
	params := configstore.AlertEventsQueryParams{
		RuleID:       string(args.Peek("rule_id")),
		ScopeType:    string(args.Peek("scope_type")),
		ScopeID:      string(args.Peek("scope_id")),
		Event:        string(args.Peek("event")),
		Status:       string(args.Peek("status")),
		State:        state,
		Severity:     severity,
		Acknowledged: acknowledged,
		Limit:        parseIntDefault(string(args.Peek("limit")), 50),
		Offset:       parseIntDefault(string(args.Peek("offset")), 0),
	}
	if startStr := string(args.Peek("start_time")); startStr != "" {
		if t, err := time.Parse(time.RFC3339, startStr); err == nil {
			params.StartTime = &t
		}
	}
	if endStr := string(args.Peek("end_time")); endStr != "" {
		if t, err := time.Parse(time.RFC3339, endStr); err == nil {
			params.EndTime = &t
		}
	}
	events, total, err := h.store.ListAlertEvents(ctx, params)
	if err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, "Failed to list alert events: "+err.Error())
		return
	}
	SendJSON(ctx, map[string]any{
		"events": events,
		"total":  total,
		"limit":  params.Limit,
		"offset": params.Offset,
	})
}

func (h *AlertingHandler) getAlertEvent(ctx *fasthttp.RequestCtx) {
	if h.store == nil {
		SendError(ctx, fasthttp.StatusServiceUnavailable, "Config store unavailable")
		return
	}
	id, ok := ctx.UserValue("id").(string)
	if !ok || id == "" {
		SendError(ctx, fasthttp.StatusBadRequest, "Invalid event id")
		return
	}
	event, err := h.store.GetAlertEventByID(ctx, id)
	if err != nil || event == nil {
		SendError(ctx, fasthttp.StatusNotFound, "Alert event not found")
		return
	}
	SendJSON(ctx, event)
}

// ackAlertEvent marks an event acknowledged by the admin operator. Ack is an
// operational annotation only; firing/cooldown/recovery semantics are unchanged.
func (h *AlertingHandler) ackAlertEvent(ctx *fasthttp.RequestCtx) {
	if h.store == nil {
		SendError(ctx, fasthttp.StatusServiceUnavailable, "Config store unavailable")
		return
	}
	id, ok := ctx.UserValue("id").(string)
	if !ok || id == "" {
		SendError(ctx, fasthttp.StatusBadRequest, "Invalid event id")
		return
	}
	event, err := h.store.GetAlertEventByID(ctx, id)
	if err != nil || event == nil {
		SendError(ctx, fasthttp.StatusNotFound, "Alert event not found")
		return
	}
	actor := strings.TrimSpace(auditAdminActor(ctx, h.store))
	if actor == "" {
		actor = "admin"
	}
	changed, err := h.store.AcknowledgeAlertEvent(ctx, id, actor, tables.AlertAckActorAdmin, time.Now().UTC())
	if err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, "Failed to acknowledge alert event: "+err.Error())
		return
	}
	updated, err := h.store.GetAlertEventByID(ctx, id)
	if err != nil || updated == nil {
		SendError(ctx, fasthttp.StatusInternalServerError, "Failed to reload alert event")
		return
	}
	if changed {
		logAudit("alert_event.ack", auditActorAdmin, actor, auditOutcomeOK, "alert_event_id", id)
		persistAuditEvent(ctx, h.store, auditEvent{
			ActorType:  auditActorAdmin,
			ActorID:    actor,
			Action:     "alert_event.ack",
			TargetType: "alert_event",
			TargetID:   id,
			TeamID:     auditTeamIDForAlertScope(updated),
			Summary:    fmt.Sprintf("acknowledged alert event %s", id),
			Before:     map[string]any{"acknowledged_at": formatTimePtr(event.AcknowledgedAt)},
			After:      map[string]any{"alert_event_id": id, "acknowledged_at": formatTimePtr(updated.AcknowledgedAt), "acknowledged_by_user_id": updated.AcknowledgedByUserID, "acknowledged_by_type": updated.AcknowledgedByType, "severity": updated.Severity},
		})
	}
	SendJSON(ctx, updated)
}

// silenceAlertEvent sets an event-level silence deadline. Silence suppresses
// notification/webhook delivery for later firings of the same (rule, scope)
// while active, without changing alert evaluation, cooldown or recovery.
func (h *AlertingHandler) silenceAlertEvent(ctx *fasthttp.RequestCtx) {
	if h.store == nil {
		SendError(ctx, fasthttp.StatusServiceUnavailable, "Config store unavailable")
		return
	}
	id, ok := ctx.UserValue("id").(string)
	if !ok || id == "" {
		SendError(ctx, fasthttp.StatusBadRequest, "Invalid event id")
		return
	}
	event, err := h.store.GetAlertEventByID(ctx, id)
	if err != nil || event == nil {
		SendError(ctx, fasthttp.StatusNotFound, "Alert event not found")
		return
	}
	until, err := parseAlertEventSilenceUntil(ctx.PostBody(), time.Now().UTC())
	if err != nil {
		SendError(ctx, fasthttp.StatusBadRequest, err.Error())
		return
	}
	found, err := h.store.SilenceAlertEvent(ctx, id, until)
	if err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, "Failed to silence alert event: "+err.Error())
		return
	}
	if !found {
		SendError(ctx, fasthttp.StatusNotFound, "Alert event not found")
		return
	}
	updated, err := h.store.GetAlertEventByID(ctx, id)
	if err != nil || updated == nil {
		SendError(ctx, fasthttp.StatusInternalServerError, "Failed to reload alert event")
		return
	}
	actor := strings.TrimSpace(auditAdminActor(ctx, h.store))
	if actor == "" {
		actor = "admin"
	}
	logAudit("alert_event.silence", auditActorAdmin, actor, auditOutcomeOK, "alert_event_id", id, "silenced_until", until.Format(time.RFC3339))
	persistAuditEvent(ctx, h.store, auditEvent{
		ActorType:  auditActorAdmin,
		ActorID:    actor,
		Action:     "alert_event.silence",
		TargetType: "alert_event",
		TargetID:   id,
		TeamID:     auditTeamIDForAlertScope(updated),
		Summary:    fmt.Sprintf("silenced alert event %s until %s", id, until.Format(time.RFC3339)),
		Before:     map[string]any{"silenced_until": formatTimePtr(event.SilencedUntil)},
		After:      map[string]any{"alert_event_id": id, "silenced_until": formatTimePtr(updated.SilencedUntil), "severity": updated.Severity},
	})
	SendJSON(ctx, updated)
}

// Risk classification thresholds, shared by riskLevel and the additive
// `risk_thresholds` block in the projection response so the documented and
// computed rules cannot drift apart.
const (
	budgetRiskHighUsagePercent     = 90.0
	budgetRiskMediumUsagePercent   = 75.0
	budgetRiskHighHoursToExhaust   = 24.0
	budgetRiskMediumHoursToExhaust = 72.0
)

// Stable, localizable reason codes returned alongside the legacy English
// `reason` string when the projection cannot be computed.
const (
	budgetProjectionReasonNoSnapshots        = "no_snapshots"
	budgetProjectionReasonNoWindowSnapshots  = "no_window_snapshots"
	budgetProjectionReasonInsufficientSample = "insufficient_samples"
	budgetProjectionReasonNonPositiveRate    = "non_positive_rate"
)

// Human-readable fallback messages paired with the reason codes above. The
// UI localizes by reason_code; these strings keep old API consumers working.
const (
	budgetProjectionMessageNoSnapshots        = "no budget snapshots available yet; projection will populate after the first hourly sample or a manual sample"
	budgetProjectionMessageNoWindowSnapshots  = "no budget snapshots in the current budget window yet; the next hourly sample or a manual sample will populate the projection"
	budgetProjectionMessageInsufficientSample = "at least two snapshots in the current budget window are required to project a spending rate"
	budgetProjectionMessageNonPositiveRate    = "spending rate is flat or decreasing in the current budget window; no exhaustion time is projected"
)

func budgetRiskThresholds() map[string]any {
	return map[string]any{
		"high_usage_percent":         budgetRiskHighUsagePercent,
		"medium_usage_percent":       budgetRiskMediumUsagePercent,
		"high_hours_to_exhaustion":   budgetRiskHighHoursToExhaust,
		"medium_hours_to_exhaustion": budgetRiskMediumHoursToExhaust,
	}
}

// budgetProjection fits a line through the trailing budget_snapshots and
// reports the predicted time to exhaustion + risk level. It only consumes
// snapshots from the budget's current reset window and takes the newest
// rows, so stale history and reset boundaries cannot skew the fit. With
// < 2 current-window samples it degrades to the simple "used / max"
// percentage so the endpoint is always meaningful; with no snapshots at
// all it returns used + max only, plus a localizable reason_code.
func (h *AlertingHandler) budgetProjection(ctx *fasthttp.RequestCtx) {
	if h.store == nil {
		SendError(ctx, fasthttp.StatusServiceUnavailable, "Config store unavailable")
		return
	}
	id, ok := ctx.UserValue("id").(string)
	if !ok || id == "" {
		SendError(ctx, fasthttp.StatusBadRequest, "Invalid budget id")
		return
	}
	latest, err := h.store.LatestBudgetSnapshot(ctx, id)
	if err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, "Failed to load latest snapshot: "+err.Error())
		return
	}
	// Best-effort live budget row: needed for the no-snapshot fallback and
	// as the fallback when every stored snapshot predates the current window.
	budget, budgetErr := h.store.GetBudgetByID(ctx, id)
	if budgetErr != nil {
		budget = nil
	}
	if latest == nil {
		if budget == nil {
			SendError(ctx, fasthttp.StatusNotFound, "Budget not found")
			return
		}
		percent := safePercent(budget.CurrentUsage, budget.EffectiveMaxLimit())
		SendJSON(ctx, map[string]any{
			"budget_id":       budget.ID,
			"used_amount":     budget.CurrentUsage,
			"max_amount":      budget.EffectiveMaxLimit(),
			"usage_percent":   percent,
			"risk_level":      riskLevel(percent, 0),
			"has_projection":  false,
			"reason":          budgetProjectionMessageNoSnapshots,
			"reason_code":     budgetProjectionReasonNoSnapshots,
			"risk_thresholds": budgetRiskThresholds(),
		})
		return
	}
	samples, err := h.store.ListBudgetSnapshotsForBudget(ctx, id, 200)
	if err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, "Failed to load snapshots: "+err.Error())
		return
	}
	if len(samples) == 0 {
		// Snapshots exist but all of them belong to a previous reset window.
		// Prefer the live budget row (current usage) over stale snapshot values.
		used, max := latest.UsedAmount, latest.MaxAmount
		usedAt := latest.SampledAt
		if budget != nil {
			used, max = budget.CurrentUsage, budget.EffectiveMaxLimit()
		}
		percent := safePercent(used, max)
		SendJSON(ctx, map[string]any{
			"budget_id":       id,
			"used_amount":     used,
			"max_amount":      max,
			"usage_percent":   percent,
			"sampled_at":      usedAt,
			"sample_count":    0,
			"risk_level":      riskLevel(percent, 0),
			"has_projection":  false,
			"reason":          budgetProjectionMessageNoWindowSnapshots,
			"reason_code":     budgetProjectionReasonNoWindowSnapshots,
			"risk_thresholds": budgetRiskThresholds(),
		})
		return
	}
	latestSample := samples[len(samples)-1]
	projection := computeBudgetProjection(samples)
	percent := safePercent(latestSample.UsedAmount, latestSample.MaxAmount)
	resp := map[string]any{
		"budget_id":       id,
		"used_amount":     latestSample.UsedAmount,
		"max_amount":      latestSample.MaxAmount,
		"usage_percent":   percent,
		"sampled_at":      latestSample.SampledAt,
		"sample_count":    len(samples),
		"projection":      projection,
		"risk_level":      projection.Risk,
		"has_projection":  projection.RatePerHour > 0,
		"risk_thresholds": budgetRiskThresholds(),
	}
	switch {
	case len(samples) < 2:
		resp["reason"] = budgetProjectionMessageInsufficientSample
		resp["reason_code"] = budgetProjectionReasonInsufficientSample
	case projection.RatePerHour <= 0:
		resp["reason"] = budgetProjectionMessageNonPositiveRate
		resp["reason_code"] = budgetProjectionReasonNonPositiveRate
	}
	SendJSON(ctx, resp)
}

// snapshotBudgetsNow enqueues a budget snapshot tick for the admin who
// clicks "Sample now" on the alerting UI. The sidekiq job handles the
// persistence; the handler returns the real job id and status so the UI
// can poll for completion.
func (h *AlertingHandler) snapshotBudgetsNow(ctx *fasthttp.RequestCtx) {
	if h.store == nil || h.sidekiq == nil {
		SendError(ctx, fasthttp.StatusServiceUnavailable, "Background jobs are not configured")
		return
	}
	jobID, err := jobs.EnqueueBudgetSnapshotNow(h.sidekiq, h.store)
	if err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, "Failed to enqueue snapshot job: "+err.Error())
		return
	}
	SendJSON(ctx, map[string]any{
		"status": "queued",
		"job_id": jobID,
		"kind":   "budget_snapshot",
	})
}

// BudgetProjection is the result of fitting a line through the trailing
// budget snapshots. The risk classification is shared with riskLevel:
//
//	high:   >= 90% usage OR exhaustion within 24h
//	medium: >= 75% usage OR exhaustion within 72h
//	low:    otherwise
//
// A zero or negative rate means there is no exhaustion projection (the
// budget is flat or going backwards / refunding), but the risk level still
// reflects the current usage percent so a nearly-spent budget is never
// reported as low risk just because its rate is flat.
type BudgetProjection struct {
	RatePerHour    float64    `json:"rate_per_hour"`
	PredictedUsage float64    `json:"predicted_used_at_exhaustion"`
	HoursToExhaust *float64   `json:"hours_to_exhaustion,omitempty"`
	WindowEndsAt   *time.Time `json:"window_ends_at,omitempty"`
	Risk           string     `json:"risk_level"`
}

func computeBudgetProjection(samples []tables.TableBudgetSnapshot) BudgetProjection {
	if len(samples) < 2 {
		return BudgetProjection{Risk: riskLevel(safePercent(samplesLastUsed(samples), samplesLastMax(samples)), 0)}
	}
	// Linear fit on the trailing samples: simplest possible projection.
	// We use the earliest and latest sample to compute the slope so a
	// noisy middle does not skew the rate.
	first := samples[0]
	last := samples[len(samples)-1]
	dt := last.SampledAt.Sub(first.SampledAt).Hours()
	if dt <= 0 {
		return BudgetProjection{Risk: riskLevel(safePercent(last.UsedAmount, last.MaxAmount), 0)}
	}
	rate := (last.UsedAmount - first.UsedAmount) / dt
	if rate <= 0 {
		// No exhaustion projection when usage is flat or declining, but the
		// current usage percent still drives the risk level (K6②).
		return BudgetProjection{Risk: riskLevel(safePercent(last.UsedAmount, last.MaxAmount), 0)}
	}
	remaining := last.MaxAmount - last.UsedAmount
	if remaining <= 0 {
		hours := 0.0
		return BudgetProjection{
			RatePerHour:    rate,
			PredictedUsage: last.UsedAmount,
			HoursToExhaust: &hours,
			Risk:           "high",
		}
	}
	hours := remaining / rate
	exhaustsAt := last.SampledAt.Add(time.Duration(hours * float64(time.Hour)))
	risk := riskLevel(safePercent(last.UsedAmount, last.MaxAmount), hours)
	return BudgetProjection{
		RatePerHour:    rate,
		PredictedUsage: last.UsedAmount,
		HoursToExhaust: &hours,
		WindowEndsAt:   &exhaustsAt,
		Risk:           risk,
	}
}

func samplesLastUsed(samples []tables.TableBudgetSnapshot) float64 {
	if len(samples) == 0 {
		return 0
	}
	return samples[len(samples)-1].UsedAmount
}

func samplesLastMax(samples []tables.TableBudgetSnapshot) float64 {
	if len(samples) == 0 {
		return 0
	}
	return samples[len(samples)-1].MaxAmount
}

func safePercent(used, max float64) float64 {
	if max <= 0 {
		return 0
	}
	return used / max * 100
}

// riskLevel classifies the budget's exhaustion risk given the current
// usage percent and the projected hours-to-exhaustion. hours == 0 means
// "no projection" — the function falls back to the percentage buckets
// used by the simple-projection path. Thresholds are the same constants
// advertised in the projection response's `risk_thresholds`:
//
//	high:   >= 90% usage OR projection <= 24h
//	medium: >= 75% usage OR projection <= 72h
//	low:    otherwise
func riskLevel(percent, hoursToExhaust float64) string {
	if percent >= budgetRiskHighUsagePercent || (hoursToExhaust > 0 && hoursToExhaust <= budgetRiskHighHoursToExhaust) {
		return "high"
	}
	if percent >= budgetRiskMediumUsagePercent || (hoursToExhaust > 0 && hoursToExhaust <= budgetRiskMediumHoursToExhaust) {
		return "medium"
	}
	return "low"
}

func parseIntDefault(raw string, fallback int) int {
	if raw == "" {
		return fallback
	}
	v, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil || v < 0 {
		return fallback
	}
	return v
}

// Compile-time guard: alert_rule.go's package compiles alongside this
// file, and Go would otherwise reject an unused-import warning if a future
// edit stops referencing net/http.
var _ = http.StatusOK
