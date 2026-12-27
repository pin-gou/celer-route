package handlers

import (
	"context"
	"strings"
	"time"

	"github.com/pin-gou/celer-route/framework/configstore"
	"github.com/pin-gou/celer-route/framework/configstore/tables"
	"github.com/pin-gou/celer-route/framework/extnotify"
)

// Transactional email helpers shared by invitation + password-reset handlers.
//
// Invariants:
//   - Recipient is always derived from the invitation row's normalized email;
//     callers cannot supply recipients or CCs.
//   - Delivery rows contain no token, full link, subject or body.
//   - Adding email status fields to responses is additive and safe:
//     no credentials, base-URL path/query, token or rendered email content.

func transactionalEventTypeForInvitation(inv *tables.TableInvitation) string {
	if inv == nil {
		return ""
	}
	switch inv.EffectivePurpose() {
	case tables.InvitationPurposePasswordReset:
		return extnotify.EventInvitationPasswordReset
	default:
		return extnotify.EventInvitationTeamInvite
	}
}

func enqueueInvitationEmailBestEffort(ctx context.Context, svc *extnotify.Service, inv *tables.TableInvitation) extnotify.TransactionalDeliveryStatus {
	eventType := transactionalEventTypeForInvitation(inv)
	if inv == nil {
		return extnotify.TransactionalDeliveryStatus{Status: "disabled", Reason: "invitation_missing"}
	}
	if svc == nil {
		return extnotify.TransactionalDeliveryStatus{
			EventType: eventType,
			Status:    "disabled",
			Reason:    "smtp_disabled",
		}
	}
	st := svc.EnqueueInvitationEmail(ctx, eventType, inv.ID)
	if st.EventType == "" {
		st.EventType = eventType
	}
	return st
}

// loadLatestInvitationDeliveryRows fetches latest transactional delivery rows
// for the supplied invitations in a single store query (no N+1). It is
// best-effort: missing/failed lookups degrade to no rows rather than failing
// the invitation response.
func loadLatestInvitationDeliveryRows(ctx context.Context, store configstore.ConfigStore, invitations []*tables.TableInvitation) map[string]*tables.TableExternalNotificationDelivery {
	out := make(map[string]*tables.TableExternalNotificationDelivery)
	if store == nil || len(invitations) == 0 {
		return out
	}
	ids := make([]string, 0, len(invitations))
	eventTypeByID := make(map[string]string, len(invitations))
	for _, inv := range invitations {
		if inv == nil || strings.TrimSpace(inv.ID) == "" {
			continue
		}
		ids = append(ids, inv.ID)
		eventTypeByID[inv.ID] = transactionalEventTypeForInvitation(inv)
	}
	if len(ids) == 0 {
		return out
	}
	grouped, err := store.ListExternalNotificationDeliveriesByEventIDs(ctx, ids)
	if err != nil {
		if logger != nil {
			logger.Warn("transactional email: list delivery status for invitations failed: %v", err)
		}
		return out
	}
	for eventID, group := range grouped {
		expected := eventTypeByID[eventID]
		var latest *tables.TableExternalNotificationDelivery
		for i := range group {
			row := group[i]
			if !extnotify.IsTransactionalEventType(row.EventType) {
				continue
			}
			if expected != "" && expected != extnotify.EventInvitationReminder {
				if row.EventType != expected && !(expected == extnotify.EventInvitationTeamInvite && row.EventType == extnotify.EventInvitationReminder) {
					continue
				}
			}
			newer := latest == nil || row.CreatedAt.After(latest.CreatedAt) ||
				(row.CreatedAt.Equal(latest.CreatedAt) && row.UpdatedAt.After(latest.UpdatedAt))
			if !newer && latest != nil && row.CreatedAt.Equal(latest.CreatedAt) &&
				row.UpdatedAt.Equal(latest.UpdatedAt) &&
				latest.Status == tables.ExternalNotificationStatusDisabled &&
				row.Status != tables.ExternalNotificationStatusDisabled {
				// Tie-break same-timestamp rows toward the active delivery so a
				// freshly resend-queued row is never shadowed by its superseded row.
				newer = true
			}
			if newer {
				cp := row
				latest = &cp
			}
		}
		if latest != nil {
			out[eventID] = latest
		}
	}
	return out
}

func transactionalTimestamp(t *time.Time) any {
	if t == nil {
		return nil
	}
	return t.UTC().Format(time.RFC3339)
}

func emailDeliveryMapFromStatus(st extnotify.TransactionalDeliveryStatus) map[string]any {
	m := map[string]any{
		"event_type": st.EventType,
		"status":     st.Status,
	}
	if st.Reason != "" {
		m["reason"] = st.Reason
	}
	if st.DeliveryID != "" {
		m["delivery_id"] = st.DeliveryID
	}
	if st.Attempts > 0 {
		m["attempts"] = st.Attempts
	}
	if st.LastError != "" {
		m["last_error"] = extnotify.SanitizeErrorText(st.LastError)
	}
	if st.NextRetryAt != nil {
		m["next_retry_at"] = transactionalTimestamp(st.NextRetryAt)
	}
	if st.SentAt != nil {
		m["sent_at"] = transactionalTimestamp(st.SentAt)
	}
	if st.UpdatedAt != nil {
		m["updated_at"] = transactionalTimestamp(st.UpdatedAt)
	}
	return m
}

func emailDeliveryMapFromRow(row *tables.TableExternalNotificationDelivery) map[string]any {
	if row == nil {
		return nil
	}
	m := map[string]any{
		"event_type":    row.EventType,
		"status":        row.Status,
		"delivery_id":   row.ID,
		"attempts":      row.Attempts,
		"next_retry_at": transactionalTimestamp(row.NextRetryAt),
		"sent_at":       transactionalTimestamp(row.SentAt),
		"updated_at":    row.UpdatedAt.UTC().Format(time.RFC3339),
	}
	if errText := extnotify.SanitizeErrorText(row.LastError); errText != "" {
		m["last_error"] = errText
		if strings.Contains(strings.ToLower(row.LastError), "superseded by newer") {
			m["reason"] = "superseded"
		}
	}
	return m
}

func invitationEmailDeliveryFields(inv *tables.TableInvitation, row *tables.TableExternalNotificationDelivery, svc *extnotify.Service) (string, map[string]any) {
	eventType := transactionalEventTypeForInvitation(inv)
	if row != nil {
		fields := emailDeliveryMapFromRow(row)
		return row.Status, fields
	}
	chanStatus := extnotify.TransactionalStatus{Channel: extnotify.ChannelSMTP, Status: "disabled", Reason: "smtp_disabled"}
	if svc != nil {
		chanStatus = svc.TransactionalStatus()
	}
	if chanStatus.Status != "enabled" {
		st := extnotify.TransactionalDeliveryStatus{
			EventType: eventType,
			Status:    chanStatus.Status,
			Reason:    chanStatus.Reason,
		}
		return st.Status, emailDeliveryMapFromStatus(st)
	}
	// Enabled channel but no delivery row (e.g. invitation created before
	// transactional email was enabled): do not claim queued/sent.
	st := extnotify.TransactionalDeliveryStatus{
		EventType: eventType,
		Status:    "not_sent",
		Reason:    "no_delivery_record",
	}
	return st.Status, emailDeliveryMapFromStatus(st)
}

// attachInvitationEmailDelivery adds additive email_status/email_delivery
// fields to an invitation view from the latest delivery row.
func attachInvitationEmailDelivery(view map[string]any, inv *tables.TableInvitation, row *tables.TableExternalNotificationDelivery, svc *extnotify.Service) map[string]any {
	if view == nil {
		return nil
	}
	status, fields := invitationEmailDeliveryFields(inv, row, svc)
	view["email_status"] = status
	view["email_delivery"] = fields
	return view
}

// attachInvitationEmailStatus adds additive email_status/email_delivery
// fields to an invitation view from an enqueue result.
func attachInvitationEmailStatus(view map[string]any, inv *tables.TableInvitation, status extnotify.TransactionalDeliveryStatus) map[string]any {
	if view == nil {
		return nil
	}
	if status.EventType == "" {
		status.EventType = transactionalEventTypeForInvitation(inv)
	}
	view["email_status"] = status.Status
	view["email_delivery"] = emailDeliveryMapFromStatus(status)
	return view
}
