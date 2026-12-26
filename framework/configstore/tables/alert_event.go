package tables

import (
	"errors"
	"strings"
	"time"

	"gorm.io/gorm"
)

// AlertEventDeliveryStatus mirrors the webhook delivery outcomes so an event
// row can answer "did this fire arrive at its target" without joining the
// delivery history table. "skipped" means the firing was recorded but no
// subscribed endpoint was available for delivery; cooldown-suppressed hits
// write no row at all.
const (
	AlertEventDeliveryStatusPending   = "pending"
	AlertEventDeliveryStatusDelivered = "delivered"
	AlertEventDeliveryStatusFailed    = "failed"
	AlertEventDeliveryStatusSkipped   = "skipped"
)

// Alert event acknowledgement actor types. Mirrors audit actor types but is
// kept local to the event model so callers validate against a closed set.
const (
	AlertAckActorAdmin  = "admin"
	AlertAckActorMember = "member"
)

// AlertEventMaxSilenceDuration bounds the silence window an operator or team
// owner may set on an event. Values above this are rejected by the API.
const AlertEventMaxSilenceDuration = 7 * 24 * time.Hour

// TableAlertEvent is one rule firing: a snapshot of the metric value at
// trigger time plus the scope/type pair copied off the rule so background
// queries (filter by scope_type / scope_id without a rule join) stay cheap.
//
// webhook_delivery_id is nullable: a soft-threshold event written via the
// inline path has no per-channel delivery row at insert time (those are
// produced lazily by the webhook enqueue + delivery worker).
// AlertEventChannelSummary is the read-only channel view attached to an
// alert event at query time. It mirrors the rule's current webhook channels
// plus the resolved endpoint name/disabled flag so the admin UI can render
// "notified whom" without a second round-trip.
type AlertEventChannelSummary struct {
	Type      string `json:"type"`
	WebhookID string `json:"webhook_id,omitempty"`
	Name      string `json:"name,omitempty"`
	Disabled  bool   `json:"disabled,omitempty"`
}

// AlertEventDeliveryResult summarises one delivery run (grouped by the
// webhook-delivery history's WebhookID, i.e. one queued job) for an event.
// Status is the human-facing outcome bucket: delivered / retrying / failed /
// exhausted. Outcome keeps the raw attempt outcome of the last attempt.
type AlertEventDeliveryResult struct {
	WebhookID     string    `json:"webhook_id"`
	EndpointID    string    `json:"endpoint_id"`
	EndpointName  string    `json:"endpoint_name,omitempty"`
	Event         string    `json:"event,omitempty"`
	Attempts      int       `json:"attempts"`
	Outcome       string    `json:"outcome"`
	Status        string    `json:"status"`
	StatusCode    int       `json:"status_code,omitempty"`
	Error         string    `json:"error,omitempty"`
	LastAttemptAt time.Time `json:"last_attempt_at"`
}

// AlertEventExternalDelivery is the admin-only safe projection of an
// external SMTP/Slack delivery row linked to an alert event. It omits the
// rendered body and never contains credentials or URLs.
type AlertEventExternalDelivery struct {
	ID        string     `json:"id"`
	Channel   string     `json:"channel"`
	Recipient string     `json:"recipient,omitempty"`
	Status    string     `json:"status"`
	Attempts  int        `json:"attempts"`
	LastError string     `json:"last_error,omitempty"`
	SentAt    *time.Time `json:"sent_at,omitempty"`
	UpdatedAt time.Time  `json:"updated_at"`
}

type TableAlertEvent struct {
	ID                   string     `gorm:"primaryKey;type:varchar(36)" json:"id"`
	RuleID               string     `gorm:"type:varchar(36);not null;index:idx_alert_events_rule" json:"rule_id"`
	ScopeType            string     `gorm:"type:varchar(32);not null;index:idx_alert_events_scope" json:"scope_type"`
	ScopeID              string     `gorm:"type:varchar(255);not null;default:'';index:idx_alert_events_scope" json:"scope_id"`
	Event                string     `gorm:"type:varchar(64);not null;index:idx_alert_events_event" json:"event"`
	Severity             string     `gorm:"type:varchar(20);not null;default:'warning'" json:"severity"`
	MetricValue          float64    `gorm:"type:decimal(20,6);not null" json:"metric_value"`
	Threshold            float64    `gorm:"type:decimal(20,6);not null" json:"threshold"`
	Message              string     `gorm:"type:text" json:"message"`
	DeliveryStatus       string     `gorm:"type:varchar(16);not null;default:'pending'" json:"delivery_status"`
	WebhookDeliveryID    string     `gorm:"type:varchar(36);null;index" json:"webhook_delivery_id,omitempty"`
	TriggeredAt          time.Time  `gorm:"index;not null" json:"triggered_at"`
	ResolvedAt           *time.Time `json:"resolved_at,omitempty"`
	AcknowledgedAt       *time.Time `json:"acknowledged_at,omitempty"`
	AcknowledgedByUserID *string    `gorm:"type:varchar(255)" json:"acknowledged_by_user_id,omitempty"`
	AcknowledgedByType   string     `gorm:"type:varchar(20)" json:"acknowledged_by_type,omitempty"`
	SilencedUntil        *time.Time `json:"silenced_until,omitempty"`
	CreatedAt            time.Time  `gorm:"not null" json:"created_at"`

	// Additive, read-only fields populated by the query layer. They are never
	// persisted: rule_name/rule_deleted/channels resolve the current rule row
	// (missing rule = orphan), scope_name resolves the scope target's display
	// name when the backing table is available, and delivery_results/
	// delivery_summary join webhook_deliveries by async_job_id=event.id.
	RuleName           string                       `gorm:"-" json:"rule_name,omitempty"`
	RuleDeleted        bool                         `gorm:"-" json:"rule_deleted,omitempty"`
	Metric             string                       `gorm:"-" json:"metric,omitempty"`
	ScopeName          string                       `gorm:"-" json:"scope_name,omitempty"`
	Channels           []AlertEventChannelSummary   `gorm:"-" json:"channels,omitempty"`
	DeliveryResults    []AlertEventDeliveryResult   `gorm:"-" json:"delivery_results,omitempty"`
	DeliverySummary    string                       `gorm:"-" json:"delivery_summary,omitempty"`
	ExternalDeliveries []AlertEventExternalDelivery `gorm:"-" json:"external_deliveries,omitempty"`
}

// TableName sets the backing table.
func (TableAlertEvent) TableName() string { return "alert_events" }

// BeforeSave normalises string fields and refuses nonsense statuses so the
// row never lands in a "neither fish nor fowl" delivery state. The trigger
// timestamp and audit fields are stamped by the caller; we never overwrite
// them here because the in-memory struct may carry values the database
// cannot reconstruct (e.g. triggered_at before Now() on a backfill).
func (e *TableAlertEvent) BeforeSave(_ *gorm.DB) error {
	e.RuleID = strings.TrimSpace(e.RuleID)
	e.ScopeType = strings.ToLower(strings.TrimSpace(e.ScopeType))
	e.Event = strings.ToLower(strings.TrimSpace(e.Event))
	if e.DeliveryStatus == "" {
		e.DeliveryStatus = AlertEventDeliveryStatusPending
	}
	if e.RuleID == "" {
		return errors.New("alert event rule_id cannot be empty")
	}
	if e.Event == "" {
		return errors.New("alert event name cannot be empty")
	}
	switch e.DeliveryStatus {
	case AlertEventDeliveryStatusPending,
		AlertEventDeliveryStatusDelivered,
		AlertEventDeliveryStatusFailed,
		AlertEventDeliveryStatusSkipped:
	default:
		return errors.New("alert event delivery_status is not one of pending/delivered/failed/skipped")
	}
	severity, err := NormalizeAlertSeverity(e.Severity)
	if err != nil {
		return err
	}
	e.Severity = severity
	e.AcknowledgedByType = strings.ToLower(strings.TrimSpace(e.AcknowledgedByType))
	switch e.AcknowledgedByType {
	case "", AlertAckActorAdmin, AlertAckActorMember:
	default:
		return errors.New("alert event acknowledged_by_type is not one of admin/member")
	}
	if e.AcknowledgedByUserID != nil {
		if v := strings.TrimSpace(*e.AcknowledgedByUserID); v == "" {
			e.AcknowledgedByUserID = nil
		} else {
			e.AcknowledgedByUserID = &v
		}
	}
	return nil
}

// IsAcknowledged reports whether the event has an acknowledgement timestamp.
func (e *TableAlertEvent) IsAcknowledged() bool {
	return e != nil && e.AcknowledgedAt != nil
}
