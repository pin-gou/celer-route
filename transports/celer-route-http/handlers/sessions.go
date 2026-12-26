package handlers

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/fasthttp/router"
	"github.com/pin-gou/celer-route/core/schemas"
	"github.com/pin-gou/celer-route/framework/configstore"
	"github.com/pin-gou/celer-route/framework/configstore/tables"
	"github.com/pin-gou/celer-route/transports/celer-route-http/lib"
	"github.com/valyala/fasthttp"
)

// SessionsHandler exposes session listing and revocation. Platform-admin can
// view/revoke every admin and member session; other admin roles can only see
// and revoke their own admin sessions (ownership enforced here, route RBAC
// allows the self-service domain for every authenticated admin).
//
//	GET    /api/sessions
//	DELETE /api/sessions/{id}
//	POST   /api/sessions/{id}/revoke
//	POST   /api/sessions/revoke-others
type SessionsHandler struct {
	store configstore.ConfigStore
}

func NewSessionsHandler(store configstore.ConfigStore) *SessionsHandler {
	return &SessionsHandler{store: store}
}

func (h *SessionsHandler) RegisterRoutes(r *router.Router, adminMW ...schemas.BifrostHTTPMiddleware) {
	r.GET("/api/sessions", lib.ChainMiddlewares(h.list, adminMW...))
	r.DELETE("/api/sessions/{id}", lib.ChainMiddlewares(h.revoke, adminMW...))
	r.POST("/api/sessions/{id}/revoke", lib.ChainMiddlewares(h.revoke, adminMW...))
	r.POST("/api/sessions/revoke-others", lib.ChainMiddlewares(h.revokeOthers, adminMW...))
}

func (h *SessionsHandler) actorResolver(ctx *fasthttp.RequestCtx) func(s *tables.SessionsTable) (actorType, actor string) {
	adminCache := map[string]*tables.TableAdminUser{}
	memberCache := map[string]*tables.TableUser{}
	var legacyLoaded bool
	legacyName := ""
	return func(s *tables.SessionsTable) (string, string) {
		if s.Kind == tables.SessionKindMember {
			if s.UserID == nil || strings.TrimSpace(*s.UserID) == "" {
				return "member", "unknown-member"
			}
			id := *s.UserID
			if _, ok := memberCache[id]; !ok {
				u, err := h.store.GetUserByID(ctx, id)
				if err == nil {
					memberCache[id] = u
				} else {
					memberCache[id] = nil
				}
			}
			if u := memberCache[id]; u != nil && u.Email != "" {
				return "member", u.Email
			}
			return "member", "unknown-member"
		}
		if s.UserID != nil && strings.TrimSpace(*s.UserID) != "" {
			id := *s.UserID
			if _, ok := adminCache[id]; !ok {
				u, err := getAdminUserByIDSafe(h.store, ctx, id)
				if err == nil {
					adminCache[id] = u
				} else {
					adminCache[id] = nil
				}
			}
			if u := adminCache[id]; u != nil {
				return "admin_user", u.Username
			}
			return "admin_user", "unknown-admin"
		}
		if !legacyLoaded {
			legacyLoaded = true
			if cfg, err := h.store.GetAuthConfig(ctx); err == nil {
				legacyName = legacyAdminUsername(cfg)
			}
		}
		if legacyName == "" {
			legacyName = "admin"
		}
		return "legacy_admin", legacyName
	}
}

func (h *SessionsHandler) list(ctx *fasthttp.RequestCtx) {
	if h.store == nil {
		SendError(ctx, fasthttp.StatusServiceUnavailable, "Config store unavailable")
		return
	}
	p := currentAdminPrincipal(ctx)
	if p == nil {
		SendError(ctx, fasthttp.StatusUnauthorized, "Unauthorized")
		return
	}
	kind := strings.TrimSpace(string(ctx.QueryArgs().Peek("kind")))
	if kind != "" && kind != tables.SessionKindAdmin && kind != tables.SessionKindMember {
		SendError(ctx, fasthttp.StatusBadRequest, "kind must be admin or member")
		return
	}
	limit := intFromQuery(ctx, "limit", 100)
	offset := intFromQuery(ctx, "offset", 0)
	if limit < 1 {
		limit = 100
	}
	if limit > 500 {
		limit = 500
	}
	if offset < 0 {
		offset = 0
	}
	params := configstore.SessionsQueryParams{Kind: kind, Limit: limit, Offset: offset}
	if p.Role != tables.AdminRolePlatformAdmin {
		// Non-platform admins only ever see their own admin sessions.
		if p.UserID == "" {
			SendError(ctx, fasthttp.StatusForbidden, "Session listing requires a platform-admin or admin_users account")
			return
		}
		params.Kind = tables.SessionKindAdmin
		params.UserID = p.UserID
	}
	rows, total, err := listSessionsSafe(h.store, ctx, params)
	if err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to list sessions: %v", err))
		return
	}
	resolve := h.actorResolver(ctx)
	now := time.Now()
	out := make([]map[string]any, 0, len(rows))
	for i := range rows {
		s := &rows[i]
		actorType, actor := resolve(s)
		var userID any
		if s.UserID != nil && strings.TrimSpace(*s.UserID) != "" {
			userID = *s.UserID
		}
		view := map[string]any{
			"id":           s.ID,
			"kind":         s.Kind,
			"actor_type":   actorType,
			"actor":        actor,
			"user_id":      userID,
			"token_masked": maskToken(s.Token),
			"created_at":   s.CreatedAt.UTC().Format(time.RFC3339),
			"expires_at":   s.ExpiresAt.UTC().Format(time.RFC3339),
			"current":      p.SessionID != 0 && s.ID == p.SessionID,
			"expired":      s.ExpiresAt.Before(now),
		}
		out = append(out, view)
	}
	SendJSON(ctx, map[string]any{
		"sessions": out,
		"total":    total,
		"limit":    limit,
		"offset":   offset,
		"scope":    sessionScopeLabel(p),
	})
}

func sessionScopeLabel(p *adminPrincipal) string {
	if p.Role == tables.AdminRolePlatformAdmin {
		return "all"
	}
	return "self"
}

func clearAdminSessionCookie(ctx *fasthttp.RequestCtx) {
	cookie := fasthttp.AcquireCookie()
	defer fasthttp.ReleaseCookie(cookie)
	cookie.SetKey("token")
	cookie.SetValue("")
	cookie.SetExpire(time.Now().Add(-time.Hour * 24))
	cookie.SetPath("/")
	cookie.SetHTTPOnly(true)
	cookie.SetSameSite(fasthttp.CookieSameSiteLaxMode)
	if isHTTPSRequest(ctx) {
		cookie.SetSecure(true)
	}
	ctx.Response.Header.SetCookie(cookie)
}

func (h *SessionsHandler) revoke(ctx *fasthttp.RequestCtx) {
	if h.store == nil {
		SendError(ctx, fasthttp.StatusServiceUnavailable, "Config store unavailable")
		return
	}
	p := currentAdminPrincipal(ctx)
	if p == nil {
		SendError(ctx, fasthttp.StatusUnauthorized, "Unauthorized")
		return
	}
	rawID := strings.TrimSpace(valueFromUserValue(ctx.UserValue("id")))
	id, err := strconv.Atoi(rawID)
	if err != nil || id <= 0 {
		SendError(ctx, fasthttp.StatusBadRequest, "id must be a positive integer")
		return
	}
	session, err := getSessionByIDSafe(h.store, ctx, id)
	if err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, "Failed to load session")
		return
	}
	if session == nil {
		SendError(ctx, fasthttp.StatusNotFound, "Session not found")
		return
	}
	if p.Role != tables.AdminRolePlatformAdmin {
		if session.Kind != tables.SessionKindAdmin || session.UserID == nil || *session.UserID == "" || *session.UserID != p.UserID {
			SendError(ctx, fasthttp.StatusForbidden, "Forbidden: you can only revoke your own sessions")
			return
		}
	}
	deleted, err := deleteSessionByIDSafe(h.store, ctx, id)
	if err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, "Failed to revoke session")
		return
	}
	if !deleted {
		SendError(ctx, fasthttp.StatusNotFound, "Session not found")
		return
	}
	isCurrent := p.SessionID != 0 && session.ID == p.SessionID
	if isCurrent {
		clearAdminSessionCookie(ctx)
	}
	actorID, usernameActor, actorRole, _ := auditAdminActorIdentity(ctx, h.store)
	after := map[string]any{
		"session_kind": session.Kind,
		"actor_role":   actorRole,
		"session_id":   session.ID,
	}
	if session.UserID != nil && strings.TrimSpace(*session.UserID) != "" {
		after["user_id"] = *session.UserID
	}
	persistAuditEvent(ctx, h.store, auditEvent{
		ActorType:  tables.AuditActorTypeAdmin,
		ActorID:    actorID,
		ActorEmail: usernameActor,
		Action:     "session.revoke",
		TargetType: "session",
		TargetID:   strconv.Itoa(session.ID),
		Summary:    "revoked session",
		After:      after,
	})
	SendJSON(ctx, map[string]any{
		"message":      "Session revoked",
		"current":      isCurrent,
		"session_kind": session.Kind,
	})
}

func (h *SessionsHandler) revokeOthers(ctx *fasthttp.RequestCtx) {
	if h.store == nil {
		SendError(ctx, fasthttp.StatusServiceUnavailable, "Config store unavailable")
		return
	}
	p := currentAdminPrincipal(ctx)
	if p == nil {
		SendError(ctx, fasthttp.StatusUnauthorized, "Unauthorized")
		return
	}
	if p.AuthBypassed {
		SendError(ctx, fasthttp.StatusBadRequest, "Session revocation is not applicable when authentication is disabled")
		return
	}
	var owner *string
	if !p.Legacy {
		if p.UserID == "" {
			SendError(ctx, fasthttp.StatusForbidden, "Cannot resolve admin account for session revocation")
			return
		}
		owner = &p.UserID
	}
	revoked, err := revokeAdminSessionsExceptSafe(h.store, ctx, owner, p.SessionID)
	if err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, "Failed to revoke other sessions")
		return
	}
	actorID, usernameActor, actorRole, _ := auditAdminActorIdentity(ctx, h.store)
	persistAuditEvent(ctx, h.store, auditEvent{
		ActorType:  tables.AuditActorTypeAdmin,
		ActorID:    actorID,
		ActorEmail: usernameActor,
		Action:     "session.revoke_others",
		TargetType: "session",
		TargetID:   "self",
		Summary:    "revoked all other admin sessions",
		After: map[string]any{
			"revoked_count": revoked,
			"actor_role":    actorRole,
			"legacy":        p.Legacy,
		},
	})
	SendJSON(ctx, map[string]any{
		"message":       "Other sessions revoked",
		"revoked_count": revoked,
	})
}
