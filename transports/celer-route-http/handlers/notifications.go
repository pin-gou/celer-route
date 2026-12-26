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

// NotificationsHandler exposes the in-app notification center (P2b / D4):
//
// Member session routes (memberMW):
//
//	GET  /api/member/notifications
//	GET  /api/member/notifications/unread-count
//	POST /api/member/notifications/{id}/read
//	POST /api/member/notifications/read-all
//
// Admin routes (adminMW):
//
//	GET  /api/notifications
//	GET  /api/notifications/unread-count
//	POST /api/notifications/{id}/read
//	POST /api/notifications/read-all
//
// Member SQL always hardcodes audience='user' AND user_id=<session user>;
// admin SQL filters audience='admin'. Foreign/other-user/admin rows and
// missing ids collapse to 404 on read.
type NotificationsHandler struct {
	store configstore.ConfigStore
}

func NewNotificationsHandler(store configstore.ConfigStore) *NotificationsHandler {
	return &NotificationsHandler{store: store}
}

func (h *NotificationsHandler) RegisterRoutes(r *router.Router, adminMW []schemas.BifrostHTTPMiddleware, memberMW ...schemas.BifrostHTTPMiddleware) {
	h.RegisterAdminRoutes(r, adminMW...)
	h.RegisterMemberRoutes(r, memberMW...)
}

func (h *NotificationsHandler) RegisterMemberRoutes(r *router.Router, memberMW ...schemas.BifrostHTTPMiddleware) {
	r.GET("/api/member/notifications", lib.ChainMiddlewares(h.memberList, memberMW...))
	r.GET("/api/member/notifications/unread-count", lib.ChainMiddlewares(h.memberUnreadCount, memberMW...))
	r.POST("/api/member/notifications/{id}/read", lib.ChainMiddlewares(h.memberMarkRead, memberMW...))
	r.POST("/api/member/notifications/read-all", lib.ChainMiddlewares(h.memberMarkAllRead, memberMW...))
}

func (h *NotificationsHandler) RegisterAdminRoutes(r *router.Router, adminMW ...schemas.BifrostHTTPMiddleware) {
	r.GET("/api/notifications", lib.ChainMiddlewares(h.adminList, adminMW...))
	r.GET("/api/notifications/unread-count", lib.ChainMiddlewares(h.adminUnreadCount, adminMW...))
	r.POST("/api/notifications/{id}/read", lib.ChainMiddlewares(h.adminMarkRead, adminMW...))
	r.POST("/api/notifications/read-all", lib.ChainMiddlewares(h.adminMarkAllRead, adminMW...))
}

func notificationView(row *tables.TableNotification) map[string]any {
	if row == nil {
		return nil
	}
	var readAt any
	isRead := false
	if row.ReadAt != nil {
		isRead = true
		readAt = row.ReadAt.UTC().Format(time.RFC3339)
	}
	return map[string]any{
		"id":         row.ID,
		"audience":   row.Audience,
		"user_id":    row.UserID,
		"team_id":    row.TeamID,
		"kind":       row.Kind,
		"title":      row.Title,
		"body":       row.Body,
		"link":       row.Link,
		"target_id":  row.TargetID,
		"read_at":    readAt,
		"is_read":    isRead,
		"created_at": row.CreatedAt.UTC().Format(time.RFC3339),
	}
}

func parseNotificationListParams(ctx *fasthttp.RequestCtx, audience, userID string) configstore.NotificationListParams {
	limit := intFromQuery(ctx, "limit", 50)
	if limit < 1 {
		limit = 50
	}
	if limit > 200 {
		limit = 200
	}
	offset := intFromQuery(ctx, "offset", 0)
	if offset < 0 {
		offset = 0
	}
	unread := strings.ToLower(strings.TrimSpace(string(ctx.QueryArgs().Peek("unread_only"))))
	return configstore.NotificationListParams{
		Audience:   audience,
		UserID:     userID,
		UnreadOnly: unread == "true" || unread == "1" || unread == "yes",
		Limit:      limit,
		Offset:     offset,
	}
}

func memberNotificationUserID(ctx *fasthttp.RequestCtx) (string, bool) {
	userID, _ := ctx.UserValue(schemas.BifrostContextKeyMemberUserID).(string)
	userID = strings.TrimSpace(userID)
	if userID == "" {
		SendError(ctx, fasthttp.StatusUnauthorized, "Unauthorized")
		return "", false
	}
	return userID, true
}

func (h *NotificationsHandler) list(ctx *fasthttp.RequestCtx, audience, userID string) {
	if h.store == nil {
		SendError(ctx, fasthttp.StatusServiceUnavailable, "Config store unavailable")
		return
	}
	params := parseNotificationListParams(ctx, audience, userID)
	rows, total, err := h.store.ListNotifications(ctx, params)
	if err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to list notifications: %v", err))
		return
	}
	unread, err := h.store.CountUnreadNotifications(ctx, audience, userID)
	if err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to count unread notifications: %v", err))
		return
	}
	items := make([]map[string]any, 0, len(rows))
	for i := range rows {
		items = append(items, notificationView(&rows[i]))
	}
	SendJSON(ctx, map[string]any{
		"items":        items,
		"total":        total,
		"unread_count": unread,
		"limit":        params.Limit,
		"offset":       params.Offset,
	})
}

func (h *NotificationsHandler) unreadCount(ctx *fasthttp.RequestCtx, audience, userID string) {
	if h.store == nil {
		SendError(ctx, fasthttp.StatusServiceUnavailable, "Config store unavailable")
		return
	}
	count, err := h.store.CountUnreadNotifications(ctx, audience, userID)
	if err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to count unread notifications: %v", err))
		return
	}
	SendJSON(ctx, map[string]any{"unread_count": count})
}

func (h *NotificationsHandler) markRead(ctx *fasthttp.RequestCtx, audience, userID string) {
	if h.store == nil {
		SendError(ctx, fasthttp.StatusServiceUnavailable, "Config store unavailable")
		return
	}
	id := strings.TrimSpace(valueFromUserValue(ctx.UserValue("id")))
	if id == "" {
		SendError(ctx, fasthttp.StatusBadRequest, "id is required")
		return
	}
	ok, err := h.store.MarkNotificationRead(ctx, id, audience, userID, time.Now().UTC())
	if err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to mark notification as read: %v", err))
		return
	}
	if !ok {
		SendError(ctx, fasthttp.StatusNotFound, "Notification not found")
		return
	}
	SendJSON(ctx, map[string]any{"message": "Notification marked as read"})
}

func (h *NotificationsHandler) markAllRead(ctx *fasthttp.RequestCtx, audience, userID string) {
	if h.store == nil {
		SendError(ctx, fasthttp.StatusServiceUnavailable, "Config store unavailable")
		return
	}
	updated, err := h.store.MarkAllNotificationsRead(ctx, audience, userID, time.Now().UTC())
	if err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to mark notifications as read: %v", err))
		return
	}
	SendJSON(ctx, map[string]any{
		"message": "All notifications marked as read",
		"updated": updated,
	})
}

func (h *NotificationsHandler) memberList(ctx *fasthttp.RequestCtx) {
	userID, ok := memberNotificationUserID(ctx)
	if !ok {
		return
	}
	h.list(ctx, tables.NotificationAudienceUser, userID)
}

func (h *NotificationsHandler) memberUnreadCount(ctx *fasthttp.RequestCtx) {
	userID, ok := memberNotificationUserID(ctx)
	if !ok {
		return
	}
	h.unreadCount(ctx, tables.NotificationAudienceUser, userID)
}

func (h *NotificationsHandler) memberMarkRead(ctx *fasthttp.RequestCtx) {
	userID, ok := memberNotificationUserID(ctx)
	if !ok {
		return
	}
	h.markRead(ctx, tables.NotificationAudienceUser, userID)
}

func (h *NotificationsHandler) memberMarkAllRead(ctx *fasthttp.RequestCtx) {
	userID, ok := memberNotificationUserID(ctx)
	if !ok {
		return
	}
	h.markAllRead(ctx, tables.NotificationAudienceUser, userID)
}

func (h *NotificationsHandler) adminList(ctx *fasthttp.RequestCtx) {
	h.list(ctx, tables.NotificationAudienceAdmin, "")
}

func (h *NotificationsHandler) adminUnreadCount(ctx *fasthttp.RequestCtx) {
	h.unreadCount(ctx, tables.NotificationAudienceAdmin, "")
}

func (h *NotificationsHandler) adminMarkRead(ctx *fasthttp.RequestCtx) {
	h.markRead(ctx, tables.NotificationAudienceAdmin, "")
}

func (h *NotificationsHandler) adminMarkAllRead(ctx *fasthttp.RequestCtx) {
	h.markAllRead(ctx, tables.NotificationAudienceAdmin, "")
}
