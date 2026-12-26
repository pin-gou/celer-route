package tables

import (
	"fmt"
	"math"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// TableTeamMemberQuota is the team-scoped member quota introduced for D5
// (team member quota). A row sets an additional spending limit for one
// (team_id, user_id) pair: it applies only when a request is attributed to
// that team AND that member, and it is AND-ed with the member's cross-team
// personal quota, the team budget, and the existing VK/model/provider rules.
//
// Design choice (D5 downgrade path): usage/window state is self-managed on
// this table instead of referencing a governance_budgets row. Reusing
// TableBudget would drag these rows into every budget listing/reset/dump/
// alert/delete path that assumes an owned budget (VK/Team/Customer/ModelConfig/
// ProviderConfig), polluting admin budget views and complicating rollback.
// The governance hot path keeps these rows in its own in-memory map and
// persists usage/reset windows via dedicated dump/reset paths, reusing the
// same rolling-window UTC semantics as TableBudget.WindowStart.
//
// There is intentionally no scope_team_id column added to
// governance_model_configs: personal totals stay global (scope=user) and team
// member quotas remain an independent table so neither semantic changes.
type TableTeamMemberQuota struct {
	ID              string    `gorm:"primaryKey;type:varchar(36)" json:"id"`
	TeamID          string    `gorm:"type:varchar(255);not null;uniqueIndex:idx_team_member_quotas_team_user,priority:1" json:"team_id"`
	UserID          string    `gorm:"type:varchar(255);not null;uniqueIndex:idx_team_member_quotas_team_user,priority:2;index:idx_team_member_quotas_user" json:"user_id"`
	MaxLimit        float64   `gorm:"not null" json:"max_limit"`
	ResetDuration   string    `gorm:"type:varchar(50);not null" json:"reset_duration"`
	CurrentUsage    float64   `gorm:"not null;default:0" json:"current_usage"`
	LastReset       time.Time `gorm:"index;not null" json:"last_reset"`
	CreatedByUserID *string   `gorm:"type:varchar(255)" json:"created_by_user_id,omitempty"`
	CreatedAt       time.Time `gorm:"not null" json:"created_at"`
	UpdatedAt       time.Time `gorm:"not null" json:"updated_at"`
}

// TableName sets the table name.
func (TableTeamMemberQuota) TableName() string { return "team_member_quotas" }

// BeforeSave validates the quota row and fills in defaults/UUID. Validation
// mirrors TableBudget's reset-duration and limit rules so API and direct store
// writes cannot persist an unparseable or non-positive window (which would
// otherwise never reset or always appear reset).
func (q *TableTeamMemberQuota) BeforeSave(tx *gorm.DB) error {
	if q.TeamID == "" {
		return fmt.Errorf("team_member_quota: team_id cannot be empty")
	}
	if q.UserID == "" {
		return fmt.Errorf("team_member_quota: user_id cannot be empty")
	}
	if q.ResetDuration == "" {
		return fmt.Errorf("team_member_quota: reset_duration is required")
	}
	if d, err := ParseDuration(q.ResetDuration); err != nil {
		return fmt.Errorf("team_member_quota: invalid reset_duration format: %s", q.ResetDuration)
	} else if d <= 0 {
		return fmt.Errorf("team_member_quota: reset_duration must be > 0: %s", q.ResetDuration)
	}
	if math.IsNaN(q.MaxLimit) || math.IsInf(q.MaxLimit, 0) || q.MaxLimit < 0 {
		return fmt.Errorf("team_member_quota: max_limit must be a finite non-negative number")
	}
	if q.ID == "" {
		q.ID = uuid.NewString()
	}
	now := time.Now().UTC()
	if q.LastReset.IsZero() {
		q.LastReset = now
	} else {
		q.LastReset = q.LastReset.UTC()
	}
	if q.CreatedAt.IsZero() {
		q.CreatedAt = now
	}
	if q.UpdatedAt.IsZero() {
		q.UpdatedAt = now
	}
	return nil
}

// WindowStart returns the current rolling-window boundary anchored on
// CreatedAt (falling back to LastReset when CreatedAt is unset), matching the
// UTC rolling lattice semantics used by TableBudget.WindowStart. Team member
// quotas are not calendar-aligned: the duration string is always interpreted
// as a rolling window anchored to the row's creation instant, so every node
// derives the same boundary from the persisted row.
func (q *TableTeamMemberQuota) WindowStart(now time.Time) time.Time {
	if q == nil || q.ResetDuration == "" {
		if q == nil {
			return time.Time{}
		}
		return q.LastReset
	}
	duration, err := ParseDuration(q.ResetDuration)
	if err != nil || duration <= 0 {
		return q.LastReset
	}
	anchor := q.CreatedAt
	if anchor.IsZero() {
		anchor = q.LastReset
	}
	return RollingWindowStart(anchor.UTC(), duration, now.UTC())
}

// ResetTarget returns the window boundary that should be persisted when the
// current window has closed, or nil while it is still open. It is the single
// predicate shared by enforcement (skip an expired-but-unswept row) and the
// reset/dump paths.
func (q *TableTeamMemberQuota) ResetTarget(now time.Time) *time.Time {
	if q == nil || q.ResetDuration == "" {
		return nil
	}
	target := q.WindowStart(now)
	if target.After(q.LastReset) {
		return &target
	}
	return nil
}
