package configstore

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/pin-gou/celer-route/framework/configstore/tables"
	"gorm.io/gorm"
)

// ExternalNotificationDeliveriesQueryParams filters the admin delivery
// history listing. Empty fields disable the corresponding filter.
type ExternalNotificationDeliveriesQueryParams struct {
	Channel   string
	Status    string
	EventType string
	EventID   string
	Limit     int
	Offset    int
}

// CreateExternalNotificationDelivery inserts one delivery row. BeforeSave
// fills defaults/IDs and validates channel/status.
func (s *RDBConfigStore) CreateExternalNotificationDelivery(ctx context.Context, delivery *tables.TableExternalNotificationDelivery) error {
	if delivery == nil {
		return errors.New("external notification delivery is required")
	}
	if err := s.DB().WithContext(ctx).Create(delivery).Error; err != nil {
		return s.parseGormError(err)
	}
	return nil
}

// UpdateExternalNotificationDelivery persists the mutable delivery state
// (status, attempts, last_error, next_retry_at, sent_at).
func (s *RDBConfigStore) UpdateExternalNotificationDelivery(ctx context.Context, delivery *tables.TableExternalNotificationDelivery) error {
	if delivery == nil || strings.TrimSpace(delivery.ID) == "" {
		return errors.New("external notification delivery id is required")
	}
	if err := s.DB().WithContext(ctx).Save(delivery).Error; err != nil {
		return s.parseGormError(err)
	}
	return nil
}

// SupersedeQueuedExternalNotificationDeliveries cancels older queued rows for
// the same transactional event + invitation before a newer delivery is
// queued (for example after a resend rotates the token). Rows are marked
// disabled without touching sent/failed history, preventing duplicate emails.
func (s *RDBConfigStore) SupersedeQueuedExternalNotificationDeliveries(ctx context.Context, eventType, eventID string, now time.Time) (int64, error) {
	eventType = strings.TrimSpace(eventType)
	eventID = strings.TrimSpace(eventID)
	if eventType == "" || eventID == "" {
		return 0, nil
	}
	if now.IsZero() {
		now = time.Now().UTC()
	} else {
		now = now.UTC()
	}
	res := s.DB().WithContext(ctx).Model(&tables.TableExternalNotificationDelivery{}).
		Where("status = ? AND event_type = ? AND event_id = ?",
			tables.ExternalNotificationStatusQueued, eventType, eventID).
		UpdateColumns(map[string]any{
			"status":        tables.ExternalNotificationStatusDisabled,
			"last_error":    "superseded by newer delivery",
			"next_retry_at": nil,
			"updated_at":    now,
		})
	if res.Error != nil {
		return 0, s.parseGormError(res.Error)
	}
	return res.RowsAffected, nil
}

// GetExternalNotificationDeliveryByID returns the row or (nil, nil) when
// missing.
func (s *RDBConfigStore) GetExternalNotificationDeliveryByID(ctx context.Context, id string) (*tables.TableExternalNotificationDelivery, error) {
	if strings.TrimSpace(id) == "" {
		return nil, nil
	}
	var row tables.TableExternalNotificationDelivery
	if err := s.DB().WithContext(ctx).Where("id = ?", id).First(&row).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, s.parseGormError(err)
	}
	return &row, nil
}

// ListDueExternalNotificationDeliveries returns queued rows whose retry time
// has elapsed (or is unset), oldest first, bounded by limit. The sidekiq
// delivery job uses this with a partitioned key so only one drain runs at a
// time across the cluster.
func (s *RDBConfigStore) ListDueExternalNotificationDeliveries(ctx context.Context, now time.Time, limit int) ([]tables.TableExternalNotificationDelivery, error) {
	if now.IsZero() {
		now = time.Now().UTC()
	} else {
		now = now.UTC()
	}
	if limit <= 0 {
		limit = 50
	}
	if limit > 500 {
		limit = 500
	}
	var rows []tables.TableExternalNotificationDelivery
	err := s.DB().WithContext(ctx).
		Where("status = ?", tables.ExternalNotificationStatusQueued).
		Where("next_retry_at IS NULL OR next_retry_at <= ?", now).
		Order("created_at ASC").
		Order("id ASC").
		Limit(limit).
		Find(&rows).Error
	if err != nil {
		return nil, s.parseGormError(err)
	}
	return rows, nil
}

// ListExternalNotificationDeliveries returns one filtered page of delivery
// history newest-first along with total count.
func (s *RDBConfigStore) ListExternalNotificationDeliveries(ctx context.Context, params ExternalNotificationDeliveriesQueryParams) ([]tables.TableExternalNotificationDelivery, int64, error) {
	q := s.DB().WithContext(ctx).Model(&tables.TableExternalNotificationDelivery{})
	if channel := strings.ToLower(strings.TrimSpace(params.Channel)); channel != "" {
		q = q.Where("channel = ?", channel)
	}
	if status := strings.ToLower(strings.TrimSpace(params.Status)); status != "" {
		q = q.Where("status = ?", status)
	}
	if eventType := strings.TrimSpace(params.EventType); eventType != "" {
		q = q.Where("event_type = ?", eventType)
	}
	if eventID := strings.TrimSpace(params.EventID); eventID != "" {
		q = q.Where("event_id = ?", eventID)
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
	var rows []tables.TableExternalNotificationDelivery
	if err := q.Order("created_at DESC").Order("id DESC").Limit(limit).Offset(offset).Find(&rows).Error; err != nil {
		return nil, 0, s.parseGormError(err)
	}
	return rows, total, nil
}

// ListExternalNotificationDeliveriesByEventIDs returns delivery rows grouped
// by event_id (oldest-first within each event) for alert-event detail
// enrichment.
func (s *RDBConfigStore) ListExternalNotificationDeliveriesByEventIDs(ctx context.Context, eventIDs []string) (map[string][]tables.TableExternalNotificationDelivery, error) {
	out := make(map[string][]tables.TableExternalNotificationDelivery)
	if len(eventIDs) == 0 {
		return out, nil
	}
	var rows []tables.TableExternalNotificationDelivery
	if err := s.DB().WithContext(ctx).
		Where("event_id IN ?", eventIDs).
		Order("created_at ASC").
		Order("id ASC").
		Find(&rows).Error; err != nil {
		return nil, s.parseGormError(err)
	}
	for i := range rows {
		if rows[i].EventID == nil {
			continue
		}
		key := *rows[i].EventID
		out[key] = append(out[key], rows[i])
	}
	return out, nil
}
