package configstore

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/pin-gou/celer-route/framework/configstore/tables"
	"gorm.io/gorm"
)

// ============================================================================
// Admin users (P5a)
// ============================================================================

func (s *RDBConfigStore) GetAdminUserByID(ctx context.Context, id string) (*tables.TableAdminUser, error) {
	if strings.TrimSpace(id) == "" {
		return nil, nil
	}
	var user tables.TableAdminUser
	if err := s.DB().WithContext(ctx).First(&user, "id = ?", id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &user, nil
}

func (s *RDBConfigStore) GetAdminUserByUsername(ctx context.Context, username string) (*tables.TableAdminUser, error) {
	norm := tables.NormalizeAdminUsername(username)
	if norm == "" {
		return nil, nil
	}
	var user tables.TableAdminUser
	if err := s.DB().WithContext(ctx).First(&user, "username = ?", norm).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &user, nil
}

func (s *RDBConfigStore) ListAdminUsers(ctx context.Context, params AdminUserQueryParams) ([]tables.TableAdminUser, int64, error) {
	q := s.DB().WithContext(ctx).Model(&tables.TableAdminUser{})
	if params.Status != "" {
		q = q.Where("status = ?", params.Status)
	}
	if params.Role != "" {
		q = q.Where("role = ?", params.Role)
	}
	if term := strings.ToLower(strings.TrimSpace(params.Search)); term != "" {
		like := "%" + term + "%"
		q = q.Where("(LOWER(username) LIKE ? OR LOWER(display_name) LIKE ?)", like, like)
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, s.parseGormError(err)
	}
	limit := params.Limit
	if limit <= 0 {
		limit = 50
	}
	if limit > 200 {
		limit = 200
	}
	offset := params.Offset
	if offset < 0 {
		offset = 0
	}
	var rows []tables.TableAdminUser
	if err := q.Order("created_at DESC").Order("id DESC").Limit(limit).Offset(offset).Find(&rows).Error; err != nil {
		return nil, 0, s.parseGormError(err)
	}
	return rows, total, nil
}

func (s *RDBConfigStore) CreateAdminUser(ctx context.Context, user *tables.TableAdminUser) error {
	if user == nil {
		return errors.New("admin user is required")
	}
	if err := s.DB().WithContext(ctx).Create(user).Error; err != nil {
		return s.parseGormError(err)
	}
	return nil
}

func (s *RDBConfigStore) UpdateAdminUser(ctx context.Context, user *tables.TableAdminUser) error {
	if user == nil || strings.TrimSpace(user.ID) == "" {
		return ErrNotFound
	}
	if err := s.DB().WithContext(ctx).Save(user).Error; err != nil {
		return s.parseGormError(err)
	}
	return nil
}

func (s *RDBConfigStore) UpdateAdminUserLastLoginAt(ctx context.Context, id string, at time.Time) error {
	return s.DB().WithContext(ctx).Model(&tables.TableAdminUser{}).
		Where("id = ?", id).
		Update("last_login_at", at).Error
}

func countActivePlatformAdminsExcludingTx(tx *gorm.DB, excludeID string) (int64, error) {
	q := tx.Model(&tables.TableAdminUser{}).
		Where("role = ? AND status = ?", tables.AdminRolePlatformAdmin, tables.AdminStatusActive)
	if excludeID != "" {
		q = q.Where("id <> ?", excludeID)
	}
	var count int64
	if err := q.Count(&count).Error; err != nil {
		return 0, err
	}
	return count, nil
}

func deleteAdminSessionsByAdminUserIDTx(tx *gorm.DB, adminUserID string) error {
	if strings.TrimSpace(adminUserID) == "" {
		return nil
	}
	return tx.Where("kind = ? AND user_id = ?", tables.SessionKindAdmin, adminUserID).
		Delete(&tables.SessionsTable{}).Error
}

func (s *RDBConfigStore) UpdateAdminUserWithPlatformAdminGuard(ctx context.Context, user *tables.TableAdminUser) error {
	if user == nil || strings.TrimSpace(user.ID) == "" {
		return ErrNotFound
	}
	return s.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var existing tables.TableAdminUser
		if err := tx.First(&existing, "id = ?", user.ID).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrNotFound
			}
			return err
		}
		wasActivePlatformAdmin := existing.Role == tables.AdminRolePlatformAdmin && existing.Status == tables.AdminStatusActive
		isActivePlatformAdmin := user.Role == tables.AdminRolePlatformAdmin && user.Status == tables.AdminStatusActive
		if wasActivePlatformAdmin && !isActivePlatformAdmin {
			remaining, err := countActivePlatformAdminsExcludingTx(tx, user.ID)
			if err != nil {
				return err
			}
			if remaining == 0 {
				return ErrLastPlatformAdmin
			}
		}
		if err := tx.Save(user).Error; err != nil {
			return s.parseGormError(err)
		}
		if user.Status == tables.AdminStatusDisabled {
			if err := deleteAdminSessionsByAdminUserIDTx(tx, user.ID); err != nil {
				return err
			}
		}
		return nil
	})
}

func (s *RDBConfigStore) DeleteAdminUser(ctx context.Context, id string) error {
	if strings.TrimSpace(id) == "" {
		return ErrNotFound
	}
	return s.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var existing tables.TableAdminUser
		if err := tx.First(&existing, "id = ?", id).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrNotFound
			}
			return err
		}
		if existing.Role == tables.AdminRolePlatformAdmin && existing.Status == tables.AdminStatusActive {
			remaining, err := countActivePlatformAdminsExcludingTx(tx, existing.ID)
			if err != nil {
				return err
			}
			if remaining == 0 {
				return ErrLastPlatformAdmin
			}
		}
		if err := deleteAdminSessionsByAdminUserIDTx(tx, existing.ID); err != nil {
			return err
		}
		if err := tx.Delete(&tables.TableAdminUser{}, "id = ?", id).Error; err != nil {
			return s.parseGormError(err)
		}
		return nil
	})
}

func (s *RDBConfigStore) DeleteAdminSessionsByAdminUserID(ctx context.Context, adminUserID string) error {
	if strings.TrimSpace(adminUserID) == "" {
		return nil
	}
	return deleteAdminSessionsByAdminUserIDTx(s.DB().WithContext(ctx), adminUserID)
}

// ============================================================================
// Session management (P5a)
// ============================================================================

func (s *RDBConfigStore) GetSessionByID(ctx context.Context, id int) (*tables.SessionsTable, error) {
	if id <= 0 {
		return nil, nil
	}
	var session tables.SessionsTable
	if err := s.DB().WithContext(ctx).First(&session, "id = ?", id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &session, nil
}

func (s *RDBConfigStore) DeleteSessionByID(ctx context.Context, id int) (bool, error) {
	if id <= 0 {
		return false, nil
	}
	res := s.DB().WithContext(ctx).Where("id = ?", id).Delete(&tables.SessionsTable{})
	if res.Error != nil {
		return false, res.Error
	}
	return res.RowsAffected > 0, nil
}

func (s *RDBConfigStore) ListSessions(ctx context.Context, params SessionsQueryParams) ([]tables.SessionsTable, int64, error) {
	q := s.DB().WithContext(ctx).Model(&tables.SessionsTable{})
	if params.Kind != "" {
		q = q.Where("kind = ?", params.Kind)
	}
	if params.UserID != "" {
		q = q.Where("user_id = ?", params.UserID)
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, s.parseGormError(err)
	}
	limit := params.Limit
	if limit <= 0 {
		limit = 100
	}
	if limit > 500 {
		limit = 500
	}
	offset := params.Offset
	if offset < 0 {
		offset = 0
	}
	var rows []tables.SessionsTable
	if err := q.Order("created_at DESC").Order("id DESC").Limit(limit).Offset(offset).Find(&rows).Error; err != nil {
		return nil, 0, s.parseGormError(err)
	}
	return rows, total, nil
}

func (s *RDBConfigStore) RevokeAdminSessionsExcept(ctx context.Context, adminUserID *string, keepSessionID int) (int64, error) {
	q := s.DB().WithContext(ctx).Where("kind = ?", tables.SessionKindAdmin)
	if adminUserID == nil {
		q = q.Where("user_id IS NULL")
	} else {
		if strings.TrimSpace(*adminUserID) == "" {
			return 0, nil
		}
		q = q.Where("user_id = ?", *adminUserID)
	}
	if keepSessionID > 0 {
		q = q.Where("id <> ?", keepSessionID)
	}
	res := q.Delete(&tables.SessionsTable{})
	if res.Error != nil {
		return 0, res.Error
	}
	return res.RowsAffected, nil
}
