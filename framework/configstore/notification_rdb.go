package configstore

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/pin-gou/celer-route/framework/configstore/tables"
	"gorm.io/gorm"
)

func normalizeNotificationScope(audience, userID string) (string, string, bool) {
	audience = strings.TrimSpace(audience)
	userID = strings.TrimSpace(userID)
	switch audience {
	case tables.NotificationAudienceUser:
		if userID == "" {
			return "", "", false
		}
		return audience, userID, true
	case tables.NotificationAudienceAdmin:
		return audience, "", true
	default:
		return "", "", false
	}
}

func (s *RDBConfigStore) scopedNotifications(db *gorm.DB, audience, userID string) (*gorm.DB, bool) {
	audience, userID, ok := normalizeNotificationScope(audience, userID)
	if !ok {
		return nil, false
	}
	q := db.Model(&tables.TableNotification{}).Where("audience = ?", audience)
	// Member-facing SQL hardcodes audience='user' AND user_id=<session user>;
	// admin queries filter audience='admin'. Never allow a member scope to
	// match an admin row or another member's row.
	if audience == tables.NotificationAudienceUser {
		q = q.Where("user_id = ?", userID)
	}
	return q, true
}

// CreateNotification inserts one notification row. BeforeSave fills ID,
// CreatedAt, defaults and validates audience/user invariants.
func (s *RDBConfigStore) CreateNotification(ctx context.Context, notification *tables.TableNotification) error {
	if notification == nil {
		return errors.New("notification is required")
	}
	if err := s.DB().WithContext(ctx).Create(notification).Error; err != nil {
		return s.parseGormError(err)
	}
	return nil
}

// CreateNotifications inserts a batch of notifications. Each row is inserted
// through the same hook so validation/defaults are identical to single writes;
// the batch is wrapped in a transaction so a partial fan-out cannot strand
// half of a team notification set.
func (s *RDBConfigStore) CreateNotifications(ctx context.Context, notifications []tables.TableNotification) error {
	if len(notifications) == 0 {
		return nil
	}
	return s.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		for i := range notifications {
			row := notifications[i]
			if err := tx.Create(&row).Error; err != nil {
				return s.parseGormError(err)
			}
			notifications[i] = row
		}
		return nil
	})
}

// ListNotifications returns notifications scoped to the caller's audience,
// newest first, with total count. Member scope requires user_id and hardcodes
// audience='user'; admin scope filters audience='admin'.
func (s *RDBConfigStore) ListNotifications(ctx context.Context, params NotificationListParams) ([]tables.TableNotification, int64, error) {
	audience, userID, ok := normalizeNotificationScope(params.Audience, params.UserID)
	if !ok {
		return []tables.TableNotification{}, 0, nil
	}
	q := s.DB().WithContext(ctx).Model(&tables.TableNotification{}).Where("audience = ?", audience)
	if audience == tables.NotificationAudienceUser {
		q = q.Where("user_id = ?", userID)
	}
	if params.Kind != "" {
		q = q.Where("kind = ?", params.Kind)
	}
	if params.TeamID != "" {
		q = q.Where("team_id = ?", params.TeamID)
	}
	if params.UnreadOnly {
		q = q.Where("read_at IS NULL")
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
	var rows []tables.TableNotification
	if err := q.Order("created_at DESC").Order("id DESC").Limit(limit).Offset(offset).Find(&rows).Error; err != nil {
		return nil, 0, s.parseGormError(err)
	}
	return rows, total, nil
}

// CountUnreadNotifications counts unread rows inside the caller's scope.
// Missing/invalid scope returns 0 (handlers validate session first).
func (s *RDBConfigStore) CountUnreadNotifications(ctx context.Context, audience, userID string) (int64, error) {
	q, ok := s.scopedNotifications(s.DB().WithContext(ctx), audience, userID)
	if !ok {
		return 0, nil
	}
	var count int64
	if err := q.Where("read_at IS NULL").Count(&count).Error; err != nil {
		return 0, s.parseGormError(err)
	}
	return count, nil
}

// MarkNotificationRead marks one row read within the caller's scope. Rows
// outside the scope (other user's row, admin row for a member) or missing rows
// return (false, nil) so handlers fold them to 404. Already-read rows return
// (true, nil) idempotently and keep their original read_at.
func (s *RDBConfigStore) MarkNotificationRead(ctx context.Context, id, audience, userID string, readAt time.Time) (bool, error) {
	if strings.TrimSpace(id) == "" {
		return false, nil
	}
	q, ok := s.scopedNotifications(s.DB().WithContext(ctx).Session(&gorm.Session{SkipHooks: true}), audience, userID)
	if !ok {
		return false, nil
	}
	if readAt.IsZero() {
		readAt = time.Now().UTC()
	} else {
		readAt = readAt.UTC()
	}
	res := q.Where("id = ? AND read_at IS NULL", id).UpdateColumn("read_at", readAt)
	if res.Error != nil {
		return false, s.parseGormError(res.Error)
	}
	if res.RowsAffected > 0 {
		return true, nil
	}
	// Either missing, out of scope, or already read. Re-check existence within
	// the same scoped query so already-read rows stay idempotent while foreign
	// ids still collapse to not-found.
	check, ok := s.scopedNotifications(s.DB().WithContext(ctx), audience, userID)
	if !ok {
		return false, nil
	}
	var count int64
	if err := check.Where("id = ?", id).Count(&count).Error; err != nil {
		return false, s.parseGormError(err)
	}
	return count > 0, nil
}

// MarkAllNotificationsRead marks every unread row inside the caller's scope.
func (s *RDBConfigStore) MarkAllNotificationsRead(ctx context.Context, audience, userID string, readAt time.Time) (int64, error) {
	q, ok := s.scopedNotifications(s.DB().WithContext(ctx).Session(&gorm.Session{SkipHooks: true}), audience, userID)
	if !ok {
		return 0, nil
	}
	if readAt.IsZero() {
		readAt = time.Now().UTC()
	} else {
		readAt = readAt.UTC()
	}
	res := q.Where("read_at IS NULL").UpdateColumn("read_at", readAt)
	if res.Error != nil {
		return 0, s.parseGormError(res.Error)
	}
	return res.RowsAffected, nil
}

// NotificationTargetExists reports whether a notification with the same
// (kind, audience, user scope, target_id) already exists. Used by background
// reminders to dedupe repeated ticks.
func (s *RDBConfigStore) NotificationTargetExists(ctx context.Context, kind, audience, userID, targetID string) (bool, error) {
	if strings.TrimSpace(kind) == "" || strings.TrimSpace(targetID) == "" {
		return false, nil
	}
	q, ok := s.scopedNotifications(s.DB().WithContext(ctx), audience, userID)
	if !ok {
		return false, nil
	}
	var count int64
	if err := q.Where("kind = ? AND target_id = ?", kind, targetID).Count(&count).Error; err != nil {
		return false, s.parseGormError(err)
	}
	return count > 0, nil
}

// ListExpiringVirtualKeys returns active VKs (is_active = true or NULL, since
// NULL is the column default meaning active) with expires_at set and
// <= cutoff, keyset-paginated by id ascending. Only safe metadata columns are
// selected so secret values never enter the reminder job's memory.
func (s *RDBConfigStore) ListExpiringVirtualKeys(ctx context.Context, cutoff time.Time, afterID string, limit int) ([]tables.TableVirtualKey, error) {
	if limit <= 0 {
		limit = 200
	}
	if limit > 1000 {
		limit = 1000
	}
	q := s.DB().WithContext(ctx).
		Model(&tables.TableVirtualKey{}).
		Select("id", "user_id", "team_id", "scope_team_id", "name", "is_active", "expires_at").
		Where("(is_active = ? OR is_active IS NULL)", true).
		Where("expires_at IS NOT NULL AND expires_at <= ?", cutoff.UTC())
	if strings.TrimSpace(afterID) != "" {
		q = q.Where("id > ?", strings.TrimSpace(afterID))
	}
	var rows []tables.TableVirtualKey
	if err := q.Order("id ASC").Limit(limit).Find(&rows).Error; err != nil {
		return nil, s.parseGormError(err)
	}
	return rows, nil
}

// DeleteNotificationsByTeamBefore deletes team-scoped notifications older than
// before (retention helper reserved for a future cleanup job).
func (s *RDBConfigStore) DeleteNotificationsByTeamBefore(ctx context.Context, teamID string, before time.Time) (int64, error) {
	if strings.TrimSpace(teamID) == "" {
		return 0, nil
	}
	res := s.DB().WithContext(ctx).
		Where("team_id = ? AND created_at < ?", teamID, before.UTC()).
		Delete(&tables.TableNotification{})
	if res.Error != nil {
		return 0, s.parseGormError(res.Error)
	}
	return res.RowsAffected, nil
}

// DeleteNotificationsBefore deletes all notifications older than before
// (retention helper reserved for a future cleanup job).
func (s *RDBConfigStore) DeleteNotificationsBefore(ctx context.Context, before time.Time) (int64, error) {
	res := s.DB().WithContext(ctx).
		Where("created_at < ?", before.UTC()).
		Delete(&tables.TableNotification{})
	if res.Error != nil {
		return 0, s.parseGormError(res.Error)
	}
	return res.RowsAffected, nil
}

// DeleteNotificationsBeforeBatch deletes at most `limit` notifications older
// than before. Selecting ids first keeps the SQL portable across SQLite and
// PostgreSQL and bounds each transaction for the retention cleanup job.
func (s *RDBConfigStore) DeleteNotificationsBeforeBatch(ctx context.Context, before time.Time, limit int) (int64, error) {
	if limit <= 0 {
		limit = 500
	}
	if limit > 5000 {
		limit = 5000
	}
	var ids []string
	q := s.DB().WithContext(ctx).Model(&tables.TableNotification{}).
		Where("created_at < ?", before.UTC()).
		Order("created_at ASC").
		Order("id ASC").
		Limit(limit)
	if err := q.Pluck("id", &ids).Error; err != nil {
		return 0, s.parseGormError(err)
	}
	if len(ids) == 0 {
		return 0, nil
	}
	res := s.DB().WithContext(ctx).Where("id IN ?", ids).Delete(&tables.TableNotification{})
	if res.Error != nil {
		return 0, s.parseGormError(res.Error)
	}
	return res.RowsAffected, nil
}
