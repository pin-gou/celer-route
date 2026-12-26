package tables

import "time"

// Audit actor types. Aligned with the process audit log helpers in
// transports/celer-route-http/handlers/audithelpers.go.
const (
	AuditActorTypeAdmin  = "admin"
	AuditActorTypeMember = "member"
	AuditActorTypeSystem = "system"
)

// TableAuditLog is the persistent, append-only audit trail. It is a config
// store table (low write volume, admin/team control-plane actions), not a
// request log table; request payloads and credentials are never stored here.
//
// before_json/after_json intentionally use text columns and are populated
// only from whitelisted diff maps (see handlers/audit.go). Keeping them as
// text avoids JSONB/JSON dialect divergence between SQLite and PostgreSQL.
type TableAuditLog struct {
	ID         string    `gorm:"primaryKey;type:varchar(36)" json:"id"`
	ActorType  string    `gorm:"type:varchar(20);not null;index:idx_audit_logs_actor_created,priority:1" json:"actor_type"`
	ActorID    string    `gorm:"type:varchar(255);not null;index:idx_audit_logs_actor_created,priority:2" json:"actor_id"`
	ActorEmail *string   `gorm:"type:varchar(320)" json:"actor_email,omitempty"`
	Action     string    `gorm:"type:varchar(100);not null;index:idx_audit_logs_action_created,priority:1" json:"action"`
	TargetType string    `gorm:"type:varchar(50);not null;index:idx_audit_logs_target_created,priority:1" json:"target_type"`
	TargetID   *string   `gorm:"type:varchar(255);index:idx_audit_logs_target_created,priority:2" json:"target_id,omitempty"`
	TeamID     *string   `gorm:"type:varchar(255);index:idx_audit_logs_team_created,priority:1" json:"team_id,omitempty"`
	Summary    string    `gorm:"type:varchar(500)" json:"summary"`
	BeforeJSON *string   `gorm:"column:before_json;type:text" json:"before_json,omitempty"`
	AfterJSON  *string   `gorm:"column:after_json;type:text" json:"after_json,omitempty"`
	RequestID  *string   `gorm:"type:varchar(255)" json:"request_id,omitempty"`
	IP         *string   `gorm:"type:varchar(64)" json:"ip,omitempty"`
	CreatedAt  time.Time `gorm:"index:idx_audit_logs_created_at;not null" json:"created_at"`
}

// TableName sets the table name.
func (TableAuditLog) TableName() string { return "audit_logs" }
