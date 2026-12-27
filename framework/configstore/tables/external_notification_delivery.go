package tables

import (
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// External notification channels (P4b2).
const (
	ExternalNotificationChannelSMTP  = "smtp"
	ExternalNotificationChannelSlack = "slack"
)

// External notification delivery states. A row is created queued by the
// fanout path, processed asynchronously by a sidekiq job, and ends in sent,
// failed (attempts exhausted / permanent error) or disabled (channel disabled
// before a queued row was attempted or a test send against a disabled channel).
const (
	ExternalNotificationStatusQueued   = "queued"
	ExternalNotificationStatusSent     = "sent"
	ExternalNotificationStatusFailed   = "failed"
	ExternalNotificationStatusDisabled = "disabled"
)

// ValidExternalNotificationChannels is the canonical channel set.
var ValidExternalNotificationChannels = []string{
	ExternalNotificationChannelSMTP,
	ExternalNotificationChannelSlack,
}

// ValidExternalNotificationStatuses is the canonical delivery status set.
var ValidExternalNotificationStatuses = []string{
	ExternalNotificationStatusQueued,
	ExternalNotificationStatusSent,
	ExternalNotificationStatusFailed,
	ExternalNotificationStatusDisabled,
}

// IsValidExternalNotificationChannel reports whether channel is supported.
func IsValidExternalNotificationChannel(channel string) bool {
	switch channel {
	case ExternalNotificationChannelSMTP, ExternalNotificationChannelSlack:
		return true
	default:
		return false
	}
}

// IsValidExternalNotificationStatus reports whether status is supported.
func IsValidExternalNotificationStatus(status string) bool {
	switch status {
	case ExternalNotificationStatusQueued, ExternalNotificationStatusSent,
		ExternalNotificationStatusFailed, ExternalNotificationStatusDisabled:
		return true
	default:
		return false
	}
}

// TableExternalNotificationDelivery is the durable history/queue row for an
// external notification (SMTP email or Slack message).
//
// It intentionally never stores credentials, tokens or full webhook URLs:
// recipient is an email address (smtp) or a non-secret channel label (slack),
// and subject/body/link are pre-rendered safe templates with no payloads or
// secrets. last_error is truncated and sanitized before persistence.
type TableExternalNotificationDelivery struct {
	ID          string     `gorm:"primaryKey;type:varchar(36)" json:"id"`
	Channel     string     `gorm:"type:varchar(16);not null;index:idx_ext_notif_deliveries_channel_created,priority:1" json:"channel"`
	EventType   string     `gorm:"type:varchar(64);not null;default:'';index:idx_ext_notif_deliveries_event_created,priority:1" json:"event_type"`
	EventID     *string    `gorm:"type:varchar(36);index:idx_ext_notif_deliveries_event_id" json:"event_id,omitempty"`
	TeamID      *string    `gorm:"type:varchar(255)" json:"team_id,omitempty"`
	Recipient   string     `gorm:"type:varchar(320);not null;default:''" json:"recipient"`
	Subject     string     `gorm:"type:varchar(500)" json:"subject,omitempty"`
	Body        string     `gorm:"type:text" json:"-"`
	Link        *string    `gorm:"type:varchar(500)" json:"link,omitempty"`
	Status      string     `gorm:"type:varchar(16);not null;default:'queued';index:idx_ext_notif_deliveries_status_retry,priority:1" json:"status"`
	Attempts    int        `gorm:"not null;default:0" json:"attempts"`
	LastError   string     `gorm:"type:text" json:"last_error,omitempty"`
	NextRetryAt *time.Time `gorm:"index:idx_ext_notif_deliveries_status_retry,priority:2" json:"next_retry_at,omitempty"`
	SentAt      *time.Time `json:"sent_at,omitempty"`
	CreatedAt   time.Time  `gorm:"index:idx_ext_notif_deliveries_channel_created,priority:2;index:idx_ext_notif_deliveries_event_created,priority:2" json:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at"`
}

// TableName sets the table name.
func (TableExternalNotificationDelivery) TableName() string {
	return "external_notification_deliveries"
}

// BeforeSave defaults/normalizes fields and rejects invalid channel/status.
func (d *TableExternalNotificationDelivery) BeforeSave(tx *gorm.DB) error {
	if d == nil {
		return fmt.Errorf("external notification delivery is nil")
	}
	d.Channel = strings.ToLower(strings.TrimSpace(d.Channel))
	if !IsValidExternalNotificationChannel(d.Channel) {
		return fmt.Errorf("external notification delivery: invalid channel %q", d.Channel)
	}
	if strings.TrimSpace(d.Status) == "" {
		d.Status = ExternalNotificationStatusQueued
	}
	d.Status = strings.ToLower(strings.TrimSpace(d.Status))
	if !IsValidExternalNotificationStatus(d.Status) {
		return fmt.Errorf("external notification delivery: invalid status %q", d.Status)
	}
	d.EventType = strings.TrimSpace(d.EventType)
	if len(d.EventType) > 64 {
		d.EventType = d.EventType[:64]
	}
	d.Recipient = strings.TrimSpace(d.Recipient)
	if d.EventID != nil {
		v := strings.TrimSpace(*d.EventID)
		if v == "" {
			d.EventID = nil
		} else {
			d.EventID = &v
		}
	}
	if d.TeamID != nil {
		v := strings.TrimSpace(*d.TeamID)
		if v == "" {
			d.TeamID = nil
		} else {
			d.TeamID = &v
		}
	}
	if d.Link != nil {
		v := strings.TrimSpace(*d.Link)
		if v == "" {
			d.Link = nil
		} else {
			d.Link = &v
		}
	}
	// Transactional invitation/reset rows never persist rendered email content
	// or links/tokens; clear defensively even if a caller populated them.
	if strings.HasPrefix(strings.ToLower(d.EventType), "invitation.") {
		d.Subject = ""
		d.Body = ""
		d.Link = nil
	}
	if d.ID == "" {
		d.ID = uuid.NewString()
	}
	now := time.Now().UTC()
	if d.CreatedAt.IsZero() {
		d.CreatedAt = now
	} else {
		d.CreatedAt = d.CreatedAt.UTC()
	}
	d.UpdatedAt = now
	if d.NextRetryAt != nil {
		t := d.NextRetryAt.UTC()
		d.NextRetryAt = &t
	}
	if d.SentAt != nil {
		t := d.SentAt.UTC()
		d.SentAt = &t
	}
	return nil
}
