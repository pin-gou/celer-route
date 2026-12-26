package handlers

import (
	"encoding/csv"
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

// maxAuditExportRows bounds a single CSV export so a broad filter cannot pull
// an unbounded result set. Rows are fetched in bounded pages of
// auditExportBatchSize; when the filtered total exceeds the cap the response
// sets X-Audit-Export-Truncated: true.
const (
	maxAuditExportRows     = 10000
	auditExportBatchSize   = 500
	auditCSVFilenamePrefix = "audit-logs"
)

// AuditLogsHandler exposes the read-only admin audit query surface:
//
//	GET /api/audit-logs              (filters + pagination + total)
//	GET /api/audit-logs/export.csv   (filtered CSV export, bounded rows)
//	GET /api/audit-logs/{id}         (single row)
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
	// Register the static export path before the {id} wildcard so it is never
	// captured as an audit row id.
	r.GET("/api/audit-logs/export.csv", lib.ChainMiddlewares(h.exportCSV, adminMW...))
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

// parseAuditLogListQuery parses the shared admin filter set. It writes a 400
// response and returns ok=false on malformed time windows.
func parseAuditLogListQuery(ctx *fasthttp.RequestCtx) (configstore.AuditLogQueryParams, int, int, bool) {
	start, ok := parseAuditTimeQuery(ctx, "start_time", "start")
	if !ok {
		SendError(ctx, fasthttp.StatusBadRequest, "start_time must be RFC3339 or YYYY-MM-DD")
		return configstore.AuditLogQueryParams{}, 0, 0, false
	}
	end, ok := parseAuditTimeQuery(ctx, "end_time", "end")
	if !ok {
		SendError(ctx, fasthttp.StatusBadRequest, "end_time must be RFC3339 or YYYY-MM-DD")
		return configstore.AuditLogQueryParams{}, 0, 0, false
	}
	if start != nil && end != nil && end.Before(*start) {
		SendError(ctx, fasthttp.StatusBadRequest, "end_time must not be before start_time")
		return configstore.AuditLogQueryParams{}, 0, 0, false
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
	return params, limit, offset, true
}

func (h *AuditLogsHandler) list(ctx *fasthttp.RequestCtx) {
	if h.store == nil {
		SendError(ctx, fasthttp.StatusServiceUnavailable, "Config store unavailable")
		return
	}
	params, limit, offset, ok := parseAuditLogListQuery(ctx)
	if !ok {
		return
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

func auditOptionalString(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

// exportCSV streams audit rows matching the same filters as the admin list as
// CSV. Only the existing audit whitelist fields are exported — no additional
// columns are read or emitted, so credentials/tokens/payloads can never enter
// the export. Cells are formula-injection hardened via csvSafeCell and the
// total is capped at maxAuditExportRows.
func (h *AuditLogsHandler) exportCSV(ctx *fasthttp.RequestCtx) {
	if h.store == nil {
		SendError(ctx, fasthttp.StatusServiceUnavailable, "Config store unavailable")
		return
	}
	params, _, _, ok := parseAuditLogListQuery(ctx)
	if !ok {
		return
	}
	params.Offset = 0
	firstLimit := auditExportBatchSize
	if firstLimit > maxAuditExportRows {
		firstLimit = maxAuditExportRows
	}
	params.Limit = firstLimit
	firstRows, total, err := h.store.ListAuditLogs(ctx, params)
	if err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to export audit logs: %v", err))
		return
	}

	ctx.Response.Header.Set("Content-Type", "text/csv; charset=utf-8")
	ctx.Response.Header.Set("Content-Disposition",
		fmt.Sprintf("attachment; filename=\"%s-%s.csv\"", auditCSVFilenamePrefix, time.Now().UTC().Format("20060102")))
	if total > int64(maxAuditExportRows) {
		ctx.Response.Header.Set("X-Audit-Export-Truncated", "true")
	}

	w := csv.NewWriter(ctx)
	writeSafeCSVRow(w, []string{
		"id", "created_at", "actor_type", "actor_id", "actor_email",
		"action", "target_type", "target_id", "team_id",
		"summary", "before_json", "after_json", "request_id", "ip",
	})

	writeRows := func(rows []tables.TableAuditLog, budget int) int {
		written := 0
		for i := range rows {
			if written >= budget {
				break
			}
			row := &rows[i]
			writeSafeCSVRow(w, []string{
				row.ID,
				row.CreatedAt.UTC().Format(time.RFC3339),
				row.ActorType,
				row.ActorID,
				auditOptionalString(row.ActorEmail),
				row.Action,
				row.TargetType,
				auditOptionalString(row.TargetID),
				auditOptionalString(row.TeamID),
				row.Summary,
				auditOptionalString(row.BeforeJSON),
				auditOptionalString(row.AfterJSON),
				auditOptionalString(row.RequestID),
				auditOptionalString(row.IP),
			})
			written++
		}
		return written
	}

	written := writeRows(firstRows, maxAuditExportRows)
	offset := len(firstRows)
	for written < maxAuditExportRows && len(firstRows) >= firstLimit {
		if err := ctx.Err(); err != nil {
			break
		}
		remaining := maxAuditExportRows - written
		batchLimit := auditExportBatchSize
		if batchLimit > remaining {
			batchLimit = remaining
		}
		params.Limit = batchLimit
		params.Offset = offset
		rows, _, err := h.store.ListAuditLogs(ctx, params)
		if err != nil {
			if logger != nil {
				logger.Warn("audit export: failed to fetch batch at offset %d: %v", offset, err)
			}
			break
		}
		if len(rows) == 0 {
			break
		}
		written += writeRows(rows, remaining)
		offset += len(rows)
		if len(rows) < batchLimit {
			break
		}
	}
	w.Flush()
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
