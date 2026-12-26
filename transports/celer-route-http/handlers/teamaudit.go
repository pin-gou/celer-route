package handlers

import (
	"fmt"
	"strings"

	"github.com/fasthttp/router"
	"github.com/pin-gou/celer-route/core/schemas"
	"github.com/pin-gou/celer-route/transports/celer-route-http/lib"
	"github.com/valyala/fasthttp"
)

// Team-scoped read-only audit log endpoints (P5b):
//
//	GET /api/member/teams/{team_id}/audit-logs
//	GET /api/member/teams/{team_id}/audit-logs/{id}
//
// Authorization reuses the D1/D2 team workspace gate: active owner/admin can
// read; ordinary members get 403; non-members / cross-team callers / unknown
// teams fold to 404. Queries force team_id = the authorized path team_id
// (client-supplied team_id is ignored) and detail rows from another team fold
// to 404.

func (h *TeamWorkspaceHandler) registerTeamAuditRoutes(r *router.Router, memberMW ...schemas.BifrostHTTPMiddleware) {
	r.GET("/api/member/teams/{team_id}/audit-logs", lib.ChainMiddlewares(h.teamAuditList, memberMW...))
	r.GET("/api/member/teams/{team_id}/audit-logs/{id}", lib.ChainMiddlewares(h.teamAuditGet, memberMW...))
}

func (h *TeamWorkspaceHandler) teamAuditList(ctx *fasthttp.RequestCtx) {
	access, ok := h.resolveTeamWorkspaceAccess(ctx)
	if !ok {
		return
	}
	if !requireTeamManager(ctx, access) {
		return
	}
	if h.store == nil {
		SendError(ctx, fasthttp.StatusServiceUnavailable, "Config store unavailable")
		return
	}
	params, limit, offset, ok := parseAuditLogListQuery(ctx)
	if !ok {
		return
	}
	// Force team scope from the authorized path; never trust query team_id.
	params.TeamID = access.teamID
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

func (h *TeamWorkspaceHandler) teamAuditGet(ctx *fasthttp.RequestCtx) {
	access, ok := h.resolveTeamWorkspaceAccess(ctx)
	if !ok {
		return
	}
	if !requireTeamManager(ctx, access) {
		return
	}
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
	if row == nil || row.TeamID == nil || strings.TrimSpace(*row.TeamID) != access.teamID {
		SendError(ctx, fasthttp.StatusNotFound, "Audit log not found")
		return
	}
	SendJSON(ctx, map[string]any{"audit_log": auditLogView(row)})
}
