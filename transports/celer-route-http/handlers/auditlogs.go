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

// AuditLogsHandler exposes the read-only admin audit query surface:
//
//	GET /api/audit-logs      (filters + pagination + total)
//	GET /api/audit-logs/{id} (single row)
//
// Audit rows are append-only; there is intentionally no create/update/delete
// API. Admin-only middleware is applied at route registration.
type AuditLogsHandler struct {
	store configstore.ConfigStore
}

func NewAuditLogsHandler(store configstore.ConfigStore) *AuditLogsHandler {
	return &AuditLogsHandler{store: store}
}

func (h *AuditLogsHandler) RegisterRoutes(r *router.Router, adminMW ...schemas.BifrostHTTPMiddleware) {
	r.GET("/api/audit-logs", lib.ChainMiddlewares(h.list, adminMW...))
	r.GET("/api/audit-logs/{id}", lib.ChainMiddlewares(h.get, adminMW...))
}

func auditLogView(row *tables.TableAuditLog) map[string]any {
	if row == nil {
		return nil
	}
	return map[string]any{
		"id":          row.ID,
		"actor_type":  row.ActorType,
		"actor_id":    row.ActorID,
		"actor_email": row.ActorEmail,
		"action":      row.Action,
		"target_type": row.TargetType,
		"target_id":   row.TargetID,
		"team_id":     row.TeamID,
		"summary":     row.Summary,
		"before_json": row.BeforeJSON,
		"after_json":  row.AfterJSON,
		"request_id":  row.RequestID,
		"ip":          row.IP,
		"created_at":  row.CreatedAt.UTC().Format(time.RFC3339),
	}
}

func parseAuditTimeQuery(ctx *fasthttp.RequestCtx, primary, alias string) (*time.Time, bool) {
	raw := strings.TrimSpace(string(ctx.QueryArgs().Peek(primary)))
	if raw == "" && alias != "" {
		raw = strings.TrimSpace(string(ctx.QueryArgs().Peek(alias)))
	}
	if raw == "" {
		return nil, true
	}
	parsed, err := time.Parse(time.RFC3339, raw)
	if err != nil {
		if parsed2, err2 := time.Parse("2006-01-02", raw); err2 == nil {
			parsed = parsed2
		} else {
			return nil, false
		}
	}
	utc := parsed.UTC()
	return &utc, true
}

func (h *AuditLogsHandler) list(ctx *fasthttp.RequestCtx) {
	if h.store == nil {
		SendError(ctx, fasthttp.StatusServiceUnavailable, "Config store unavailable")
		return
	}
	start, ok := parseAuditTimeQuery(ctx, "start_time", "start")
	if !ok {
		SendError(ctx, fasthttp.StatusBadRequest, "start_time must be RFC3339 or YYYY-MM-DD")
		return
	}
	end, ok := parseAuditTimeQuery(ctx, "end_time", "end")
	if !ok {
		SendError(ctx, fasthttp.StatusBadRequest, "end_time must be RFC3339 or YYYY-MM-DD")
		return
	}
	if start != nil && end != nil && end.Before(*start) {
		SendError(ctx, fasthttp.StatusBadRequest, "end_time must not be before start_time")
		return
	}
	limit := intFromQuery(ctx, "limit", 50)
	offset := intFromQuery(ctx, "offset", 0)
	if limit < 1 {
		limit = 50
	}
	if limit > 200 {
		limit = 200
	}
	if offset < 0 {
		offset = 0
	}
	params := configstore.AuditLogQueryParams{
		Action:     strings.TrimSpace(string(ctx.QueryArgs().Peek("action"))),
		ActorType:  strings.TrimSpace(string(ctx.QueryArgs().Peek("actor_type"))),
		ActorID:    strings.TrimSpace(string(ctx.QueryArgs().Peek("actor_id"))),
		ActorEmail: strings.TrimSpace(string(ctx.QueryArgs().Peek("actor_email"))),
		TargetType: strings.TrimSpace(string(ctx.QueryArgs().Peek("target_type"))),
		TargetID:   strings.TrimSpace(string(ctx.QueryArgs().Peek("target_id"))),
		TeamID:     strings.TrimSpace(string(ctx.QueryArgs().Peek("team_id"))),
		StartTime:  start,
		EndTime:    end,
		Limit:      limit,
		Offset:     offset,
	}
	rows, total, err := h.store.ListAuditLogs(ctx, params)
	if err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to list audit logs: %v", err))
		return
	}
	out := make([]map[string]any, 0, len(rows))
	for i := range rows {
		out = append(out, auditLogView(&rows[i]))
	}
	SendJSON(ctx, map[string]any{
		"audit_logs": out,
		"total":      total,
		"limit":      limit,
		"offset":     offset,
	})
}

func (h *AuditLogsHandler) get(ctx *fasthttp.RequestCtx) {
	if h.store == nil {
		SendError(ctx, fasthttp.StatusServiceUnavailable, "Config store unavailable")
		return
	}
	id := strings.TrimSpace(valueFromUserValue(ctx.UserValue("id")))
	if id == "" {
		SendError(ctx, fasthttp.StatusBadRequest, "id is required")
		return
	}
	row, err := h.store.GetAuditLogByID(ctx, id)
	if err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to load audit log: %v", err))
		return
	}
	if row == nil {
		SendError(ctx, fasthttp.StatusNotFound, "Audit log not found")
		return
	}
	SendJSON(ctx, map[string]any{"audit_log": auditLogView(row)})
}
