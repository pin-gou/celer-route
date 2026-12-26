package tables

import (
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// Notification audiences (D4, plan option A). Every notification row belongs
// to exactly one audience:
//   - "user": a member notification; user_id is required. Member APIs always
//     hardcode audience='user' AND user_id=<session user>.
//   - "admin": an administrator notification; user_id is intentionally nil
//     (single admin account model today). Admin APIs query audience='admin'.
const (
	NotificationAudienceUser  = "user"
	NotificationAudienceAdmin = "admin"
)

// TableNotification is the in-app notification store (D4). It lives in the
// configstore alongside audit_logs (control-plane, low volume), not in the
// request log store. Title/body/link are built by the server from fixed
// templates and must never contain credentials, tokens, passwords or request
// payloads.
//
// TargetID is an additive dedupe handle (e.g. a virtual_key_id for expiry
// reminders). It is never rendered to clients as a secret; the API only
// exposes it as an opaque identifier.
type TableNotification struct {
	ID        string     `gorm:"primaryKey;type:varchar(36)" json:"id"`
	Audience  string     `gorm:"type:varchar(32);not null;default:'user';index:idx_notifications_audience_read_created,priority:1" json:"audience"`
	UserID    *string    `gorm:"type:varchar(255);index:idx_notifications_user_read_created,priority:1" json:"user_id,omitempty"`
	TeamID    *string    `gorm:"type:varchar(255);index:idx_notifications_team_created,priority:1" json:"team_id,omitempty"`
	Kind      string     `gorm:"type:varchar(64);not null;index:idx_notifications_kind_created,priority:1" json:"kind"`
	Title     string     `gorm:"type:varchar(255);not null" json:"title"`
	Body      string     `gorm:"type:text" json:"body"`
	Link      *string    `gorm:"type:varchar(500)" json:"link,omitempty"`
	TargetID  *string    `gorm:"type:varchar(255)" json:"target_id,omitempty"`
	ReadAt    *time.Time `gorm:"index:idx_notifications_user_read_created,priority:2;index:idx_notifications_audience_read_created,priority:2" json:"read_at,omitempty"`
	CreatedAt time.Time  `gorm:"not null;index:idx_notifications_user_read_created,priority:3;index:idx_notifications_team_created,priority:2;index:idx_notifications_kind_created,priority:2;index:idx_notifications_audience_read_created,priority:3" json:"created_at"`
}

// TableName sets the table name.
func (TableNotification) TableName() string { return "notifications" }

// BeforeSave validates audience/user_id invariants and fills UUID/timestamps.
// Audience defaults to "user" so a direct store write never accidentally
// produces an unreadable row; member rows must carry a user_id.
func (n *TableNotification) BeforeSave(tx *gorm.DB) error {
	if n == nil {
		return fmt.Errorf("notification is nil")
	}
	audience := strings.TrimSpace(n.Audience)
	if audience == "" {
		audience = NotificationAudienceUser
	}
	switch audience {
	case NotificationAudienceUser:
		if n.UserID == nil || strings.TrimSpace(*n.UserID) == "" {
			return fmt.Errorf("notification: user_id is required for audience=user")
		}
	case NotificationAudienceAdmin:
		// Admin rows are addressed by audience only; user_id stays nil.
	default:
		return fmt.Errorf("notification: invalid audience %q", audience)
	}
	n.Audience = audience
	if n.UserID != nil {
		if v := strings.TrimSpace(*n.UserID); v == "" {
			n.UserID = nil
		} else {
			n.UserID = &v
		}
	}
	if audience == NotificationAudienceAdmin {
		n.UserID = nil
	}
	n.Kind = strings.TrimSpace(n.Kind)
	if n.Kind == "" {
		return fmt.Errorf("notification: kind is required")
	}
	n.Title = strings.TrimSpace(n.Title)
	if n.Title == "" {
		return fmt.Errorf("notification: title is required")
	}
	if n.TeamID != nil {
		if v := strings.TrimSpace(*n.TeamID); v == "" {
			n.TeamID = nil
		} else {
			n.TeamID = &v
		}
	}
	if n.Link != nil {
		if v := strings.TrimSpace(*n.Link); v == "" {
			n.Link = nil
		} else {
			n.Link = &v
		}
	}
	if n.TargetID != nil {
		if v := strings.TrimSpace(*n.TargetID); v == "" {
			n.TargetID = nil
		} else {
			n.TargetID = &v
		}
	}
	if n.ID == "" {
		n.ID = uuid.NewString()
	}
	if n.CreatedAt.IsZero() {
		n.CreatedAt = time.Now().UTC()
	} else {
		n.CreatedAt = n.CreatedAt.UTC()
	}
	if n.ReadAt != nil {
		utc := n.ReadAt.UTC()
		n.ReadAt = &utc
	}
	return nil
}
