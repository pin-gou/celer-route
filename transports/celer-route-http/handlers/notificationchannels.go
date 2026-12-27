package handlers

import (
	"fmt"
	"strings"
	"time"

	"github.com/bytedance/sonic"
	"github.com/fasthttp/router"
	"github.com/pin-gou/celer-route/core/schemas"
	"github.com/pin-gou/celer-route/framework/configstore"
	"github.com/pin-gou/celer-route/framework/configstore/tables"
	"github.com/pin-gou/celer-route/framework/extnotify"
	"github.com/pin-gou/celer-route/transports/celer-route-http/lib"
	"github.com/valyala/fasthttp"
)

// NotificationChannelsHandler exposes the admin external-channel surface
// (P4b2):
//
//	GET  /api/notifications/channels/status
//	POST /api/notifications/channels/test
//	GET  /api/notifications/deliveries
//
// All routes are admin-gated. Status/responses never include credentials,
// env var names, or full webhook URLs. Config is config.json-only (read-only
// from the API); the test endpoint performs a real delivery attempt.
type NotificationChannelsHandler struct {
	store   configstore.ConfigStore
	service *extnotify.Service
}

func NewNotificationChannelsHandler(store configstore.ConfigStore, service *extnotify.Service) *NotificationChannelsHandler {
	if service == nil {
		service = extnotify.NewService(store, nil, logger)
	}
	return &NotificationChannelsHandler{store: store, service: service}
}

func (h *NotificationChannelsHandler) RegisterRoutes(r *router.Router, middlewares ...schemas.BifrostHTTPMiddleware) {
	r.GET("/api/notifications/channels/status", lib.ChainMiddlewares(h.channelsStatus, middlewares...))
	r.POST("/api/notifications/channels/test", lib.ChainMiddlewares(h.testChannel, middlewares...))
	r.GET("/api/notifications/deliveries", lib.ChainMiddlewares(h.listDeliveries, middlewares...))
}

func (h *NotificationChannelsHandler) channelsStatus(ctx *fasthttp.RequestCtx) {
	status := h.service.Status(ctx)
	SendJSON(ctx, status)
}

func (h *NotificationChannelsHandler) testChannel(ctx *fasthttp.RequestCtx) {
	var req struct {
		Channel string `json:"channel"`
	}
	if err := sonic.Unmarshal(ctx.PostBody(), &req); err != nil {
		SendError(ctx, fasthttp.StatusBadRequest, "Invalid request payload")
		return
	}
	channel := strings.ToLower(strings.TrimSpace(req.Channel))
	if channel == "" {
		SendError(ctx, fasthttp.StatusBadRequest, "channel is required")
		return
	}
	if !tables.IsValidExternalNotificationChannel(channel) {
		SendError(ctx, fasthttp.StatusBadRequest, "channel must be smtp or slack")
		return
	}
	result := h.service.SendTest(ctx, channel)
	actor := auditAdminActor(ctx, h.store)
	outcome := auditOutcomeFail
	if result.OK {
		outcome = auditOutcomeOK
	}
	logAudit("notification_channel.test", auditActorAdmin, actor, outcome, "channel", channel, "status", result.Status)
	persistAuditEvent(ctx, h.store, auditEvent{
		ActorType:  auditActorAdmin,
		ActorID:    actor,
		Action:     "notification_channel.test",
		TargetType: "notification_channel",
		TargetID:   channel,
		Summary:    fmt.Sprintf("tested notification channel %s", channel),
		After: map[string]any{
			"channel": channel,
			"status":  result.Status,
			"outcome": outcome,
		},
	})
	SendJSON(ctx, result)
}

func externalNotificationDeliveryView(row *tables.TableExternalNotificationDelivery) map[string]any {
	if row == nil {
		return nil
	}
	var nextRetryAt, sentAt any
	if row.NextRetryAt != nil {
		nextRetryAt = row.NextRetryAt.UTC().Format(time.RFC3339)
	}
	if row.SentAt != nil {
		sentAt = row.SentAt.UTC().Format(time.RFC3339)
	}
	transactional := extnotify.IsTransactionalEventType(row.EventType)
	out := map[string]any{
		"id":            row.ID,
		"channel":       row.Channel,
		"event_type":    row.EventType,
		"event_id":      row.EventID,
		"team_id":       row.TeamID,
		"recipient":     row.Recipient,
		"status":        row.Status,
		"attempts":      row.Attempts,
		"last_error":    extnotify.SanitizeErrorText(row.LastError),
		"next_retry_at": nextRetryAt,
		"sent_at":       sentAt,
		"created_at":    row.CreatedAt.UTC().Format(time.RFC3339),
		"updated_at":    row.UpdatedAt.UTC().Format(time.RFC3339),
		// Transactional rows never persist subject/body/link/token; expose the
		// classification so delivery history can distinguish event families
		// without leaking email content. Subject/link are only surfaced for
		// alert/test rows whose templates are safe summaries.
		"transactional": transactional,
	}
	if !transactional {
		out["subject"] = row.Subject
		out["link"] = row.Link
	}
	return out
}

func (h *NotificationChannelsHandler) listDeliveries(ctx *fasthttp.RequestCtx) {
	if h.store == nil {
		SendError(ctx, fasthttp.StatusServiceUnavailable, "Config store unavailable")
		return
	}
	args := ctx.QueryArgs()
	channel := strings.ToLower(strings.TrimSpace(string(args.Peek("channel"))))
	if channel != "" && !tables.IsValidExternalNotificationChannel(channel) {
		SendError(ctx, fasthttp.StatusBadRequest, "Invalid channel parameter: must be smtp or slack")
		return
	}
	status := strings.ToLower(strings.TrimSpace(string(args.Peek("status"))))
	if status != "" && !tables.IsValidExternalNotificationStatus(status) {
		SendError(ctx, fasthttp.StatusBadRequest, "Invalid status parameter: must be queued, sent, failed or disabled")
		return
	}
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
	// Keep event_type filtering open for known families (alert.* events evolve
	// over time); only trim and bound length here.
	eventType := strings.TrimSpace(string(args.Peek("event_type")))
	if len(eventType) > 64 {
		eventType = eventType[:64]
	}
	params := configstore.ExternalNotificationDeliveriesQueryParams{
		Channel:   channel,
		Status:    status,
		EventType: eventType,
		EventID:   strings.TrimSpace(string(args.Peek("event_id"))),
		Limit:     limit,
		Offset:    offset,
	}
	rows, total, err := h.store.ListExternalNotificationDeliveries(ctx, params)
	if err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to list notification deliveries: %v", err))
		return
	}
	items := make([]map[string]any, 0, len(rows))
	for i := range rows {
		items = append(items, externalNotificationDeliveryView(&rows[i]))
	}
	SendJSON(ctx, map[string]any{
		"deliveries": items,
		"total":      total,
		"limit":      limit,
		"offset":     offset,
	})
}
