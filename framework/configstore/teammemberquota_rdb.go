package configstore

import (
	"context"
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/google/uuid"
	"github.com/pin-gou/celer-route/framework/configstore/tables"
	"gorm.io/gorm"
)

// GetTeamMemberQuotas returns every team_member_quotas row ordered by
// creation time. Used by the governance store on startup to hydrate its
// in-memory quota index in a single query.
func (s *RDBConfigStore) GetTeamMemberQuotas(ctx context.Context) ([]tables.TableTeamMemberQuota, error) {
	var rows []tables.TableTeamMemberQuota
	if err := s.DB().WithContext(ctx).Order("created_at ASC").Find(&rows).Error; err != nil {
		return nil, s.parseGormError(err)
	}
	return rows, nil
}

// GetTeamMemberQuota returns the quota row for a (team_id, user_id) pair, or
// (nil, nil) when none exists (no quota configured = original behavior).
func (s *RDBConfigStore) GetTeamMemberQuota(ctx context.Context, teamID, userID string) (*tables.TableTeamMemberQuota, error) {
	var row tables.TableTeamMemberQuota
	if err := s.DB().WithContext(ctx).
		Where("team_id = ? AND user_id = ?", teamID, userID).
		First(&row).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, s.parseGormError(err)
	}
	return &row, nil
}

// ListTeamMemberQuotasByTeam returns every quota row belonging to one team.
func (s *RDBConfigStore) ListTeamMemberQuotasByTeam(ctx context.Context, teamID string) ([]tables.TableTeamMemberQuota, error) {
	var rows []tables.TableTeamMemberQuota
	if err := s.DB().WithContext(ctx).
		Where("team_id = ?", teamID).
		Order("created_at ASC").
		Find(&rows).Error; err != nil {
		return nil, s.parseGormError(err)
	}
	return rows, nil
}

// ListTeamMemberQuotasByUser returns every quota row for one user across
// teams. Callers must still filter to active teams/memberships before
// exposing anything to the member.
func (s *RDBConfigStore) ListTeamMemberQuotasByUser(ctx context.Context, userID string) ([]tables.TableTeamMemberQuota, error) {
	var rows []tables.TableTeamMemberQuota
	if err := s.DB().WithContext(ctx).
		Where("user_id = ?", userID).
		Order("created_at ASC").
		Find(&rows).Error; err != nil {
		return nil, s.parseGormError(err)
	}
	return rows, nil
}

// CreateTeamMemberQuota inserts a new quota row. The unique index on
// (team_id, user_id) enforces at most one quota per member per team; a
// duplicate maps to ErrAlreadyExists via parseGormError.
func (s *RDBConfigStore) CreateTeamMemberQuota(ctx context.Context, quota *tables.TableTeamMemberQuota, tx ...*gorm.DB) error {
	if quota == nil {
		return errors.New("team member quota is required")
	}
	db := s.DB()
	if len(tx) > 0 && tx[0] != nil {
		db = tx[0]
	}
	if err := db.WithContext(ctx).Create(quota).Error; err != nil {
		return s.parseGormError(err)
	}
	return nil
}

// UpdateTeamMemberQuota updates the operator-configurable fields
// (max_limit, reset_duration, updated_at) of a quota row. current_usage and
// last_reset are runtime-owned and deliberately preserved so an admin edit
// racing with the governance dump cannot rewind live accounting. Returns
// ErrNotFound when the pair does not exist.
func (s *RDBConfigStore) UpdateTeamMemberQuota(ctx context.Context, quota *tables.TableTeamMemberQuota, tx ...*gorm.DB) error {
	if quota == nil {
		return errors.New("team member quota is required")
	}
	db := s.DB()
	if len(tx) > 0 && tx[0] != nil {
		db = tx[0]
	}
	res := db.WithContext(ctx).
		Session(&gorm.Session{SkipHooks: true}).
		Model(&tables.TableTeamMemberQuota{}).
		Where("team_id = ? AND user_id = ?", quota.TeamID, quota.UserID).
		Updates(map[string]any{
			"max_limit":      quota.MaxLimit,
			"reset_duration": quota.ResetDuration,
			"updated_at":     time.Now().UTC(),
		})
	if res.Error != nil {
		return s.parseGormError(res.Error)
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

// UpsertTeamMemberQuotaConfig creates or updates the quota configuration for
// one (team_id, user_id) pair inside a transaction. On update it preserves the
// existing runtime fields (current_usage, last_reset, created_at,
// created_by_user_id) and updates only max_limit/reset_duration. Returns the
// persisted row (with preserved runtime fields).
func (s *RDBConfigStore) UpsertTeamMemberQuotaConfig(ctx context.Context, quota *tables.TableTeamMemberQuota) (*tables.TableTeamMemberQuota, error) {
	if quota == nil {
		return nil, errors.New("team member quota is required")
	}
	if quota.TeamID == "" || quota.UserID == "" {
		return nil, errors.New("team member quota: team_id and user_id are required")
	}
	// Validate with the same rules used for creates before opening the
	// transaction so invalid config is rejected before any write.
	if quota.ResetDuration == "" {
		return nil, fmt.Errorf("team member quota: reset_duration is required")
	}
	if d, err := tables.ParseDuration(quota.ResetDuration); err != nil || d <= 0 {
		return nil, fmt.Errorf("team member quota: invalid reset_duration: %s", quota.ResetDuration)
	}
	if math.IsNaN(quota.MaxLimit) || math.IsInf(quota.MaxLimit, 0) || quota.MaxLimit < 0 {
		return nil, fmt.Errorf("team member quota: max_limit must be a finite non-negative number")
	}

	now := time.Now().UTC()
	// Concurrent first-writers can both observe "row missing" and race on the
	// unique (team_id, user_id) index. Retry the transaction on that conflict so
	// the loser converges onto the update branch instead of surfacing 500.
	for attempt := 0; attempt < 3; attempt++ {
		var result *tables.TableTeamMemberQuota
		err := s.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
			var existing tables.TableTeamMemberQuota
			err := dbForUpdate(tx).
				Where("team_id = ? AND user_id = ?", quota.TeamID, quota.UserID).
				First(&existing).Error
			switch {
			case err == nil:
				res := tx.Session(&gorm.Session{SkipHooks: true}).
					Model(&tables.TableTeamMemberQuota{}).
					Where("id = ?", existing.ID).
					Updates(map[string]any{
						"max_limit":      quota.MaxLimit,
						"reset_duration": quota.ResetDuration,
						"updated_at":     now,
					})
				if res.Error != nil {
					return s.parseGormError(res.Error)
				}
				existing.MaxLimit = quota.MaxLimit
				existing.ResetDuration = quota.ResetDuration
				existing.UpdatedAt = now
				result = &existing
				return nil
			case errors.Is(err, gorm.ErrRecordNotFound):
				if quota.ID == "" {
					quota.ID = uuid.NewString()
				}
				if quota.CreatedAt.IsZero() {
					quota.CreatedAt = now
				}
				if quota.LastReset.IsZero() {
					quota.LastReset = now
				}
				quota.UpdatedAt = now
				if err := tx.Create(quota).Error; err != nil {
					return s.parseGormError(err)
				}
				result = quota
				return nil
			default:
				return fmt.Errorf("failed to query existing team member quota: %w", err)
			}
		})
		if err == nil {
			return result, nil
		}
		if errors.Is(err, ErrAlreadyExists) && attempt < 2 {
			continue
		}
		return nil, err
	}
	return nil, fmt.Errorf("failed to upsert team member quota after retries")
}

// UpdateTeamMemberQuotaUsage persists runtime usage/window state for one
// quota row. The last_reset forward-only guard mirrors governance budget
// persistence: a stale snapshot cannot rewind a boundary a reset already
// advanced. Returns ErrNotFound when the row (or a row matching the guard)
// does not exist.
func (s *RDBConfigStore) UpdateTeamMemberQuotaUsage(ctx context.Context, id string, currentUsage float64, lastReset time.Time, tx ...*gorm.DB) error {
	db := s.DB()
	if len(tx) > 0 && tx[0] != nil {
		db = tx[0]
	}
	res := db.WithContext(ctx).
		Session(&gorm.Session{SkipHooks: true}).
		Model(&tables.TableTeamMemberQuota{}).
		Where("id = ? AND last_reset <= ?", id, lastReset.UTC()).
		Updates(map[string]any{
			"current_usage": currentUsage,
			"last_reset":    lastReset.UTC(),
		})
	if res.Error != nil {
		return s.parseGormError(res.Error)
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

// DeleteTeamMemberQuota removes the quota row for (team_id, user_id). Returns
// ErrNotFound when no row matched so the API can fold to 404.
func (s *RDBConfigStore) DeleteTeamMemberQuota(ctx context.Context, teamID, userID string) error {
	res := s.DB().WithContext(ctx).
		Delete(&tables.TableTeamMemberQuota{}, "team_id = ? AND user_id = ?", teamID, userID)
	if res.Error != nil {
		return s.parseGormError(res.Error)
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}
