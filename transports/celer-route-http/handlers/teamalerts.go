package handlers

import (
	"fmt"
	"strings"
	"time"

	"github.com/fasthttp/router"
	"github.com/pin-gou/celer-route/core/schemas"
	"github.com/pin-gou/celer-route/framework/configstore"
	"github.com/pin-gou/celer-route/framework/configstore/tables"
	"github.com/pin-gou/celer-route/transports/celer-route-http/lib"
	"github.com/valyala/fasthttp"
)

// Team-scoped alerting center (P4b1):
//
//	GET  /api/member/teams/{team_id}/alert-events
//	GET  /api/member/teams/{team_id}/alert-events/{id}
//	POST /api/member/teams/{team_id}/alert-events/{id}/ack
//	POST /api/member/teams/{team_id}/alert-events/{id}/silence
//	GET  /api/member/teams/{team_id}/alert-rules
//
// Authorization follows D1/D2: active owner/admin allowed, ordinary members
// 403, non-members/cross-team/unknown teams folded to 404. Team events are
// strictly scope_type=team AND scope_id=team_id; cross-team event ids fold to
// 404. Rules are read-only in this phase (admin retains rule CRUD/channels).

func (h *TeamWorkspaceHandler) registerTeamAlertRoutes(r *router.Router, memberMW ...schemas.BifrostHTTPMiddleware) {
	r.GET("/api/member/teams/{team_id}/alert-events", lib.ChainMiddlewares(h.listTeamAlertEvents, memberMW...))
	r.GET("/api/member/teams/{team_id}/alert-events/{id}", lib.ChainMiddlewares(h.getTeamAlertEvent, memberMW...))
	r.POST("/api/member/teams/{team_id}/alert-events/{id}/ack", lib.ChainMiddlewares(h.ackTeamAlertEvent, memberMW...))
	r.POST("/api/member/teams/{team_id}/alert-events/{id}/silence", lib.ChainMiddlewares(h.silenceTeamAlertEvent, memberMW...))
	r.GET("/api/member/teams/{team_id}/alert-rules", lib.ChainMiddlewares(h.listTeamAlertRules, memberMW...))
}

func teamAlertEventView(ev *tables.TableAlertEvent) map[string]any {
	if ev == nil {
		return nil
	}
	// Team-safe projection: keep operational fields, omit admin webhook
	// endpoint channel/delivery metadata (endpoint ids/names/attempt details).
	return map[string]any{
		"id":                      ev.ID,
		"rule_id":                 ev.RuleID,
		"rule_name":               ev.RuleName,
		"rule_deleted":            ev.RuleDeleted,
		"metric":                  ev.Metric,
		"scope_type":              ev.ScopeType,
		"scope_id":                ev.ScopeID,
		"scope_name":              ev.ScopeName,
		"event":                   ev.Event,
		"severity":                ev.Severity,
		"metric_value":            ev.MetricValue,
		"threshold":               ev.Threshold,
		"message":                 ev.Message,
		"delivery_status":         ev.DeliveryStatus,
		"delivery_summary":        ev.DeliverySummary,
		"triggered_at":            ev.TriggeredAt,
		"resolved_at":             ev.ResolvedAt,
		"acknowledged_at":         ev.AcknowledgedAt,
		"acknowledged_by_user_id": ev.AcknowledgedByUserID,
		"acknowledged_by_type":    ev.AcknowledgedByType,
		"silenced_until":          ev.SilencedUntil,
		"created_at":              ev.CreatedAt,
	}
}

func teamAlertRuleView(rule *tables.TableAlertRule) map[string]any {
	if rule == nil {
		return nil
	}
	// Read-only team projection: omit webhook channel metadata.
	return map[string]any{
		"id":                          rule.ID,
		"name":                        rule.Name,
		"scope_type":                  rule.ScopeType,
		"scope_id":                    rule.ScopeID,
		"scope_name":                  rule.ScopeName,
		"metric":                      rule.Metric,
		"severity":                    rule.EffectiveSeverity(),
		"threshold":                   rule.Threshold,
		"comparison":                  rule.Comparison,
		"cooldown_minutes":            rule.CooldownMinutes,
		"status":                      rule.Status,
		"created_by_user_id":          rule.CreatedByUserID,
		"created_at":                  rule.CreatedAt,
		"updated_at":                  rule.UpdatedAt,
		"last_triggered_at":           rule.LastTriggeredAt,
		"last_event_id":               rule.LastEventID,
		"last_event_delivery_status":  rule.LastEventDeliveryStatus,
		"last_event_delivery_summary": rule.LastEventDeliverySummary,
		"last_event_resolved_at":      rule.LastEventResolvedAt,
		"cooldown_until":              rule.CooldownUntil,
	}
}

func (h *TeamWorkspaceHandler) listTeamAlertEvents(ctx *fasthttp.RequestCtx) {
	access, ok := h.resolveTeamWorkspaceAccess(ctx)
	if !ok {
		return
	}
	if !requireTeamManager(ctx, access) {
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
	limit := intFromQuery(ctx, "limit", 50)
	offset := intFromQuery(ctx, "offset", 0)
	if limit > 200 {
		limit = 200
	}
	if limit < 1 {
		limit = 50
	}
	if offset < 0 {
		offset = 0
	}
	params := configstore.AlertEventsQueryParams{
		RuleID:       string(args.Peek("rule_id")),
		ScopeType:    tables.AlertScopeTeam,
		ScopeID:      access.teamID,
		Event:        string(args.Peek("event")),
		Status:       string(args.Peek("status")),
		State:        state,
		Severity:     severity,
		Acknowledged: acknowledged,
		Limit:        limit,
		Offset:       offset,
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
	rows, total, err := h.store.ListAlertEvents(ctx, params)
	if err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to list alert events: %v", err))
		return
	}
	out := make([]map[string]any, 0, len(rows))
	for i := range rows {
		out = append(out, teamAlertEventView(&rows[i]))
	}
	SendJSON(ctx, map[string]any{"events": out, "total": total, "limit": limit, "offset": offset})
}

func (h *TeamWorkspaceHandler) loadTeamAlertEvent(ctx *fasthttp.RequestCtx, access *teamWorkspaceAccess) (*tables.TableAlertEvent, string, bool) {
	id := strings.TrimSpace(valueFromUserValue(ctx.UserValue("id")))
	if id == "" {
		SendError(ctx, fasthttp.StatusNotFound, "Alert event not found")
		return nil, "", false
	}
	event, err := h.store.GetAlertEventByID(ctx, id)
	if err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to load alert event: %v", err))
		return nil, "", false
	}
	if event == nil || event.ScopeType != tables.AlertScopeTeam || event.ScopeID != access.teamID {
		// Cross-team or unknown event ids fold to 404 (no topology oracle).
		SendError(ctx, fasthttp.StatusNotFound, "Alert event not found")
		return nil, "", false
	}
	return event, id, true
}

func (h *TeamWorkspaceHandler) getTeamAlertEvent(ctx *fasthttp.RequestCtx) {
	access, ok := h.resolveTeamWorkspaceAccess(ctx)
	if !ok {
		return
	}
	if !requireTeamManager(ctx, access) {
		return
	}
	event, _, ok := h.loadTeamAlertEvent(ctx, access)
	if !ok {
		return
	}
	SendJSON(ctx, teamAlertEventView(event))
}

func (h *TeamWorkspaceHandler) ackTeamAlertEvent(ctx *fasthttp.RequestCtx) {
	access, ok := h.resolveTeamWorkspaceAccess(ctx)
	if !ok {
		return
	}
	if !requireTeamManager(ctx, access) {
		return
	}
	event, id, ok := h.loadTeamAlertEvent(ctx, access)
	if !ok {
		return
	}
	changed, err := h.store.AcknowledgeAlertEvent(ctx, id, access.userID, tables.AlertAckActorMember, time.Now().UTC())
	if err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to acknowledge alert event: %v", err))
		return
	}
	updated, err := h.store.GetAlertEventByID(ctx, id)
	if err != nil || updated == nil || updated.ScopeType != tables.AlertScopeTeam || updated.ScopeID != access.teamID {
		SendError(ctx, fasthttp.StatusInternalServerError, "Failed to reload alert event")
		return
	}
	if changed {
		logAudit("alert_event.ack", auditActorMember, access.userID, auditOutcomeOK,
			"team_id", access.teamID, "alert_event_id", id)
		persistAuditEvent(ctx, h.store, auditEvent{
			ActorType:  auditActorMember,
			ActorID:    access.userID,
			Action:     "alert_event.ack",
			TargetType: "alert_event",
			TargetID:   id,
			TeamID:     access.teamID,
			Summary:    fmt.Sprintf("acknowledged team alert event %s", id),
			Before:     map[string]any{"acknowledged_at": formatTimePtr(event.AcknowledgedAt)},
			After:      map[string]any{"alert_event_id": id, "acknowledged_at": formatTimePtr(updated.AcknowledgedAt), "acknowledged_by_user_id": updated.AcknowledgedByUserID, "acknowledged_by_type": updated.AcknowledgedByType, "severity": updated.Severity, "team_id": access.teamID},
		})
	}
	SendJSON(ctx, teamAlertEventView(updated))
}

func (h *TeamWorkspaceHandler) silenceTeamAlertEvent(ctx *fasthttp.RequestCtx) {
	access, ok := h.resolveTeamWorkspaceAccess(ctx)
	if !ok {
		return
	}
	if !requireTeamManager(ctx, access) {
		return
	}
	event, id, ok := h.loadTeamAlertEvent(ctx, access)
	if !ok {
		return
	}
	until, err := parseAlertEventSilenceUntil(ctx.PostBody(), time.Now().UTC())
	if err != nil {
		SendError(ctx, fasthttp.StatusBadRequest, err.Error())
		return
	}
	found, err := h.store.SilenceAlertEvent(ctx, id, until)
	if err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to silence alert event: %v", err))
		return
	}
	if !found {
		SendError(ctx, fasthttp.StatusNotFound, "Alert event not found")
		return
	}
	updated, err := h.store.GetAlertEventByID(ctx, id)
	if err != nil || updated == nil || updated.ScopeType != tables.AlertScopeTeam || updated.ScopeID != access.teamID {
		SendError(ctx, fasthttp.StatusInternalServerError, "Failed to reload alert event")
		return
	}
	logAudit("alert_event.silence", auditActorMember, access.userID, auditOutcomeOK,
		"team_id", access.teamID, "alert_event_id", id, "silenced_until", until.Format(time.RFC3339))
	persistAuditEvent(ctx, h.store, auditEvent{
		ActorType:  auditActorMember,
		ActorID:    access.userID,
		Action:     "alert_event.silence",
		TargetType: "alert_event",
		TargetID:   id,
		TeamID:     access.teamID,
		Summary:    fmt.Sprintf("silenced team alert event %s until %s", id, until.Format(time.RFC3339)),
		Before:     map[string]any{"silenced_until": formatTimePtr(event.SilencedUntil)},
		After:      map[string]any{"alert_event_id": id, "silenced_until": formatTimePtr(updated.SilencedUntil), "severity": updated.Severity, "team_id": access.teamID},
	})
	SendJSON(ctx, teamAlertEventView(updated))
}

func (h *TeamWorkspaceHandler) listTeamAlertRules(ctx *fasthttp.RequestCtx) {
	access, ok := h.resolveTeamWorkspaceAccess(ctx)
	if !ok {
		return
	}
	if !requireTeamManager(ctx, access) {
		return
	}
	args := ctx.QueryArgs()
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
	limit := intFromQuery(ctx, "limit", 50)
	offset := intFromQuery(ctx, "offset", 0)
	if limit > 200 {
		limit = 200
	}
	if limit < 1 {
		limit = 50
	}
	if offset < 0 {
		offset = 0
	}
	params := configstore.AlertRulesQueryParams{
		ScopeType: tables.AlertScopeTeam,
		ScopeID:   access.teamID,
		Metric:    string(args.Peek("metric")),
		Status:    string(args.Peek("status")),
		Severity:  severity,
		Search:    string(args.Peek("search")),
		Limit:     limit,
		Offset:    offset,
	}
	rows, total, err := h.store.ListAlertRules(ctx, params)
	if err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to list alert rules: %v", err))
		return
	}
	out := make([]map[string]any, 0, len(rows))
	for i := range rows {
		out = append(out, teamAlertRuleView(&rows[i]))
	}
	SendJSON(ctx, map[string]any{"rules": out, "total": total, "limit": limit, "offset": offset})
}
