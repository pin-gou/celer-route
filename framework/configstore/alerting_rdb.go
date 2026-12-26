package configstore

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/pin-gou/celer-route/framework/configstore/tables"
	"gorm.io/gorm"
)

// AlertRulesQueryParams filters the alert-rules list endpoint. Empty fields
// mean "no filter on this dimension"; status / scope_type / metric can each
// narrow independently so the admin UI can answer "all disabled rules" or
// "all spend_rate rules" without round-tripping through the table scan.
type AlertRulesQueryParams struct {
	ScopeType string
	ScopeID   string
	Metric    string
	Status    string
	Severity  string
	Search    string
	Limit     int
	Offset    int
}

// AlertEventsQueryParams filters the alert-events list endpoint. As with
// AlertRulesQueryParams, empty fields are open-ended.
type AlertEventsQueryParams struct {
	RuleID    string
	ScopeType string
	ScopeID   string
	Event     string
	Status    string
	// State is an additive recovery-state filter: "firing" matches rows with
	// resolved_at IS NULL, "resolved" matches rows with resolved_at set.
	State string
	// Severity filters snapshot severity (info/warning/critical).
	Severity string
	// Acknowledged filters acknowledgement state: true/acknowledged vs
	// false/unacknowledged. Blank disables the filter.
	Acknowledged string
	StartTime    *time.Time
	EndTime      *time.Time
	Limit        int
	Offset       int
}

// AlertDeliveryRecord is the configstore-neutral delivery-history row used to
// enrich alert events with real delivery outcomes. The transport layer maps
// logstore.WebhookDelivery rows onto this type so configstore does not import
// the logstore package.
type AlertDeliveryRecord struct {
	ID         string
	WebhookID  string
	EndpointID string
	AsyncJobID string
	Event      string
	AttemptNo  int
	Outcome    string
	StatusCode int
	Error      string
	CreatedAt  time.Time
}

// AlertDeliveryLookupFunc resolves delivery history rows keyed by the alert
// event id (webhook_deliveries.async_job_id). Returning nil/empty is valid:
// the event simply has no delivery results yet.
type AlertDeliveryLookupFunc func(ctx context.Context, asyncJobIDs []string) (map[string][]AlertDeliveryRecord, error)

// CreateAlertRule persists a new alert rule. The id is minted server-side
// if missing so callers do not need to know about the uuid machinery; the
// BeforeSave hook normalises string fields and rejects the disabled
// cache_miss_rate metric, so most validation happens before the database.
func (s *RDBConfigStore) CreateAlertRule(ctx context.Context, rule *tables.TableAlertRule) error {
	if rule == nil {
		return errors.New("alert rule is required")
	}
	if strings.TrimSpace(rule.ID) == "" {
		rule.ID = uuid.NewString()
	}
	now := time.Now().UTC()
	rule.CreatedAt = now
	rule.UpdatedAt = now
	return s.DB().WithContext(ctx).Create(rule).Error
}

// GetAlertRuleByID returns the alert rule with the given id, or (nil, nil)
// when no row exists. Soft-deletes are not modelled: deletion is hard, so a
// missing row after a delete is the expected terminal state.
func (s *RDBConfigStore) GetAlertRuleByID(ctx context.Context, id string) (*tables.TableAlertRule, error) {
	var rule tables.TableAlertRule
	if err := s.DB().WithContext(ctx).Where("id = ?", id).First(&rule).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	enriched := []tables.TableAlertRule{rule}
	s.enrichAlertRules(ctx, enriched)
	return &enriched[0], nil
}

// ListAlertRules returns one page of rules filtered by params, along with
// the total match count for pagination UIs. A scope + metric filter pair
// matches the API examples in 02-alerting/api.md §1.
func (s *RDBConfigStore) ListAlertRules(ctx context.Context, params AlertRulesQueryParams) ([]tables.TableAlertRule, int64, error) {
	query := s.DB().WithContext(ctx).Model(&tables.TableAlertRule{})
	if params.ScopeType != "" {
		query = query.Where("scope_type = ?", params.ScopeType)
	}
	if params.ScopeID != "" {
		query = query.Where("scope_id = ?", params.ScopeID)
	}
	if params.Metric != "" {
		query = query.Where("metric = ?", params.Metric)
	}
	if params.Status != "" {
		query = query.Where("status = ?", params.Status)
	}
	if sev := strings.ToLower(strings.TrimSpace(params.Severity)); sev != "" {
		query = query.Where("severity = ?", sev)
	}
	if params.Search != "" {
		needle := "%" + strings.ToLower(params.Search) + "%"
		query = query.Where("LOWER(name) LIKE ?", needle)
	}
	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	if params.Limit <= 0 {
		params.Limit = 50
	}
	if params.Offset < 0 {
		params.Offset = 0
	}
	var rules []tables.TableAlertRule
	if err := query.Order("created_at DESC, id ASC").Offset(params.Offset).Limit(params.Limit).Find(&rules).Error; err != nil {
		return nil, 0, err
	}
	s.enrichAlertRules(ctx, rules)
	return rules, total, nil
}

// UpdateAlertRule saves an existing alert rule. Same as UpdateUser: full
// Save so the admin can edit threshold + cooldown + channels + status in
// one call without per-column plumbing.
func (s *RDBConfigStore) UpdateAlertRule(ctx context.Context, rule *tables.TableAlertRule) error {
	if rule == nil {
		return errors.New("alert rule is required")
	}
	rule.UpdatedAt = time.Now().UTC()
	return s.DB().WithContext(ctx).Save(rule).Error
}

// DeleteAlertRule hard-deletes the rule. alert_events rows keep the
// rule_id but no FK reference is enforced (GORM soft-deps here) — the UI
// shows "(deleted rule)" for orphans.
func (s *RDBConfigStore) DeleteAlertRule(ctx context.Context, id string) error {
	res := s.DB().WithContext(ctx).Where("id = ?", id).Delete(&tables.TableAlertRule{})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

// ListAlertRulesForScope returns every enabled rule that matches the given
// (scope_type, scope_id) pair, including global rules. The AlertEvaluator
// calls this on every soft-threshold fire — the result is small (typically
// zero rows for most requests) and the query is indexed on (scope_type,
// scope_id) so it stays cheap.
func (s *RDBConfigStore) ListAlertRulesForScope(ctx context.Context, scopeType, scopeID string) ([]tables.TableAlertRule, error) {
	q := s.DB().WithContext(ctx).Model(&tables.TableAlertRule{}).
		Where("status = ?", tables.AlertStatusEnabled)
	if scopeType == "" || scopeType == tables.AlertScopeGlobal {
		q = q.Where("scope_type = ?", tables.AlertScopeGlobal)
	} else {
		q = q.Where(
			"(scope_type = ? AND scope_id = ?) OR scope_type = ?",
			scopeType, scopeID, tables.AlertScopeGlobal,
		)
	}
	var rules []tables.TableAlertRule
	if err := q.Order("created_at ASC").Find(&rules).Error; err != nil {
		return nil, err
	}
	return rules, nil
}

// CreateAlertEvent records a soft-threshold alert firing. The id is minted
// server-side; the caller supplies everything else (rule_id, scope_type/id,
// metric value, threshold, message). Used inline by the AlertEvaluator on
// soft-threshold fires.
func (s *RDBConfigStore) CreateAlertEvent(ctx context.Context, event *tables.TableAlertEvent) error {
	if event == nil {
		return errors.New("alert event is required")
	}
	if strings.TrimSpace(event.ID) == "" {
		event.ID = uuid.NewString()
	}
	now := time.Now().UTC()
	if event.TriggeredAt.IsZero() {
		event.TriggeredAt = now
	}
	event.CreatedAt = now
	return s.DB().WithContext(ctx).Create(event).Error
}

// UpdateAlertEventDeliveryStatus marks the recorded event state once the
// webhook enqueue returns. Used by the AlertEvaluator's inline path after
// EnqueueAlertEvent completes so the API list reflects "delivered/skipped"
// promptly. Skipped means no subscribed endpoint was available for delivery;
// cooldown-suppressed hits no longer write a row at all.
//
// We use UpdateColumn (not Update / Save) so GORM skips the row's
// BeforeSave hook. Update / Save would load a freshly-zeroed struct
// (because we only model the column to update) and the validator would
// reject the write on RuleID being empty — a status flip must not
// revalidate immutable fields.
func (s *RDBConfigStore) UpdateAlertEventDeliveryStatus(ctx context.Context, id, status string) error {
	if id == "" || status == "" {
		return errors.New("alert event id and status are required")
	}
	res := s.DB().WithContext(ctx).Model(&tables.TableAlertEvent{}).
		Where("id = ?", id).
		UpdateColumn("delivery_status", status)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

// AcknowledgeAlertEvent stamps acknowledgement metadata on an event the first
// time it is acknowledged. Already-acknowledged rows keep their original
// actor/timestamp and return (false, nil) so handlers can stay idempotent.
// Ack only affects UI/notification annotation; it never changes firing state,
// cooldown or resolved_at recovery.
func (s *RDBConfigStore) AcknowledgeAlertEvent(ctx context.Context, id, byUserID, byType string, acknowledgedAt time.Time) (bool, error) {
	if strings.TrimSpace(id) == "" {
		return false, errors.New("alert event id is required")
	}
	byType = strings.ToLower(strings.TrimSpace(byType))
	switch byType {
	case tables.AlertAckActorAdmin, tables.AlertAckActorMember:
	default:
		return false, fmt.Errorf("alert event acknowledged_by_type %q is not supported", byType)
	}
	byUserID = strings.TrimSpace(byUserID)
	if byUserID == "" {
		return false, errors.New("alert event acknowledged_by_user_id is required")
	}
	if acknowledgedAt.IsZero() {
		acknowledgedAt = time.Now().UTC()
	} else {
		acknowledgedAt = acknowledgedAt.UTC()
	}
	res := s.DB().WithContext(ctx).Session(&gorm.Session{SkipHooks: true}).
		Model(&tables.TableAlertEvent{}).
		Where("id = ? AND acknowledged_at IS NULL", id).
		Updates(map[string]any{
			"acknowledged_at":         acknowledgedAt,
			"acknowledged_by_user_id": byUserID,
			"acknowledged_by_type":    byType,
		})
	if res.Error != nil {
		return false, res.Error
	}
	if res.RowsAffected > 0 {
		return true, nil
	}
	return false, nil
}

// SilenceAlertEvent sets the event-level silence expiry. Silence only affects
// notification delivery/UI annotation and never changes evaluation, cooldown
// or resolved_at recovery. Returns false when the row does not exist.
func (s *RDBConfigStore) SilenceAlertEvent(ctx context.Context, id string, silencedUntil time.Time) (bool, error) {
	if strings.TrimSpace(id) == "" {
		return false, errors.New("alert event id is required")
	}
	if silencedUntil.IsZero() {
		return false, errors.New("silenced_until is required")
	}
	silencedUntil = silencedUntil.UTC()
	res := s.DB().WithContext(ctx).Model(&tables.TableAlertEvent{}).
		Where("id = ?", id).
		UpdateColumn("silenced_until", silencedUntil)
	if res.Error != nil {
		return false, res.Error
	}
	if res.RowsAffected > 0 {
		return true, nil
	}
	var count int64
	if err := s.DB().WithContext(ctx).Model(&tables.TableAlertEvent{}).Where("id = ?", id).Count(&count).Error; err != nil {
		return false, err
	}
	return count > 0, nil
}

// ActiveAlertEventSilence returns the latest future silence deadline across
// events for a (rule, scope) pair, or (nil, nil) when none is active. The
// evaluator uses it to suppress notification/webhook delivery for new firings
// while still recording events and applying normal cooldown/recovery rules.
func (s *RDBConfigStore) ActiveAlertEventSilence(ctx context.Context, ruleID, scopeType, scopeID string, now time.Time) (*time.Time, error) {
	if strings.TrimSpace(ruleID) == "" || strings.TrimSpace(scopeType) == "" {
		return nil, errors.New("rule id and scope type are required")
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	var event tables.TableAlertEvent
	err := s.DB().WithContext(ctx).
		Where("rule_id = ? AND scope_type = ? AND scope_id = ? AND silenced_until > ?",
			ruleID, strings.ToLower(strings.TrimSpace(scopeType)), scopeID, now.UTC()).
		Order("silenced_until DESC, id DESC").
		First(&event).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return event.SilencedUntil, nil
}

// GetAlertEventByID returns a single event by id, or (nil, nil) for not-found.
// MarkAlertEventsResolved stamps resolved_at on every unresolved event for a
// (rule_id, scope_type, scope_id) tuple. Only rows with resolved_at IS NULL are
// touched, so an already-resolved event is never overwritten.
func (s *RDBConfigStore) MarkAlertEventsResolved(ctx context.Context, ruleID, scopeType, scopeID string, resolvedAt time.Time) (int64, error) {
	if strings.TrimSpace(ruleID) == "" || strings.TrimSpace(scopeType) == "" {
		return 0, errors.New("rule id and scope type are required")
	}
	if resolvedAt.IsZero() {
		resolvedAt = time.Now().UTC()
	}
	res := s.DB().WithContext(ctx).Model(&tables.TableAlertEvent{}).
		Where("rule_id = ? AND scope_type = ? AND scope_id = ? AND resolved_at IS NULL",
			ruleID, strings.ToLower(strings.TrimSpace(scopeType)), scopeID).
		UpdateColumn("resolved_at", resolvedAt)
	return res.RowsAffected, res.Error
}

// SetAlertDeliveryLookup wires the delivery-history resolver used by event
// listing/detail enrichment. Pass nil to disable delivery summaries.
func (s *RDBConfigStore) SetAlertDeliveryLookup(lookup AlertDeliveryLookupFunc) {
	s.alertDeliveryLookup = lookup
}

func (s *RDBConfigStore) GetAlertEventByID(ctx context.Context, id string) (*tables.TableAlertEvent, error) {
	var event tables.TableAlertEvent
	if err := s.DB().WithContext(ctx).Where("id = ?", id).First(&event).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	enriched := []tables.TableAlertEvent{event}
	s.enrichAlertEvents(ctx, enriched)
	return &enriched[0], nil
}

// enrichAlertEvents populates the additive read-only fields on alert events:
// rule name / channel summary / orphan flag, readable scope name, and (when a
// delivery lookup is wired) the real webhook_deliveries outcome summary. Every
// enrichment step is best-effort: an optional lookup table that is missing or
// unreadable must never turn the event list into a 500.
func (s *RDBConfigStore) enrichAlertEvents(ctx context.Context, events []tables.TableAlertEvent) {
	if len(events) == 0 {
		return
	}
	db := s.DB().WithContext(ctx)

	ruleIDSet := make(map[string]struct{})
	eventIDs := make([]string, 0, len(events))
	for i := range events {
		if events[i].RuleID != "" {
			ruleIDSet[events[i].RuleID] = struct{}{}
		}
		if events[i].ID != "" {
			eventIDs = append(eventIDs, events[i].ID)
		}
	}
	ruleIDs := make([]string, 0, len(ruleIDSet))
	for id := range ruleIDSet {
		ruleIDs = append(ruleIDs, id)
	}

	rulesByID := make(map[string]*tables.TableAlertRule, len(ruleIDs))
	if len(ruleIDs) > 0 {
		var rules []tables.TableAlertRule
		if err := db.Model(&tables.TableAlertRule{}).Where("id IN ?", ruleIDs).Find(&rules).Error; err == nil {
			for i := range rules {
				rulesByID[rules[i].ID] = &rules[i]
			}
		}
	}

	endpointIDSet := make(map[string]struct{})
	for _, rule := range rulesByID {
		for _, ch := range rule.Channels {
			if ch.WebhookID != "" {
				endpointIDSet[ch.WebhookID] = struct{}{}
			}
		}
	}

	var deliveriesByEvent map[string][]AlertDeliveryRecord
	if s.alertDeliveryLookup != nil && len(eventIDs) > 0 {
		if recs, err := s.alertDeliveryLookup(ctx, eventIDs); err == nil {
			deliveriesByEvent = recs
			for _, list := range recs {
				for _, rec := range list {
					if rec.EndpointID != "" {
						endpointIDSet[rec.EndpointID] = struct{}{}
					}
				}
			}
		}
	}

	endpointNames := make(map[string]string, len(endpointIDSet))
	endpointDisabled := make(map[string]bool, len(endpointIDSet))
	if len(endpointIDSet) > 0 {
		endpointIDs := make([]string, 0, len(endpointIDSet))
		for id := range endpointIDSet {
			endpointIDs = append(endpointIDs, id)
		}
		var rows []struct {
			ID       string `gorm:"column:id"`
			Name     string `gorm:"column:name"`
			Disabled bool   `gorm:"column:disabled"`
		}
		if err := db.Model(&tables.TableWebhookEndpoint{}).
			Select("id, name, disabled").
			Where("id IN ?", endpointIDs).
			Scan(&rows).Error; err == nil {
			for _, row := range rows {
				endpointNames[row.ID] = row.Name
				endpointDisabled[row.ID] = row.Disabled
			}
		}
	}

	scopeNames := resolveAlertScopeNames(db, events)

	// Best-effort external notification delivery enrichment. The table is
	// additive (P4b2); a missing/unreadable table must never break event lists.
	externalByEvent := make(map[string][]tables.AlertEventExternalDelivery)
	if len(eventIDs) > 0 {
		var extRows []tables.TableExternalNotificationDelivery
		if err := db.Model(&tables.TableExternalNotificationDelivery{}).
			Where("event_id IN ?", eventIDs).
			Order("created_at ASC").
			Order("id ASC").
			Find(&extRows).Error; err == nil {
			for i := range extRows {
				row := extRows[i]
				if row.EventID == nil {
					continue
				}
				key := *row.EventID
				externalByEvent[key] = append(externalByEvent[key], tables.AlertEventExternalDelivery{
					ID:        row.ID,
					Channel:   row.Channel,
					Recipient: row.Recipient,
					Status:    row.Status,
					Attempts:  row.Attempts,
					LastError: row.LastError,
					SentAt:    row.SentAt,
					UpdatedAt: row.UpdatedAt,
				})
			}
		}
	}

	for i := range events {
		ev := &events[i]
		if rule, ok := rulesByID[ev.RuleID]; ok {
			ev.RuleName = rule.Name
			ev.Metric = rule.Metric
			ev.RuleDeleted = false
			if len(rule.Channels) > 0 {
				channels := make([]tables.AlertEventChannelSummary, 0, len(rule.Channels))
				for _, ch := range rule.Channels {
					channels = append(channels, tables.AlertEventChannelSummary{
						Type:      ch.Type,
						WebhookID: ch.WebhookID,
						Name:      endpointNames[ch.WebhookID],
						Disabled:  endpointDisabled[ch.WebhookID],
					})
				}
				ev.Channels = channels
			} else {
				ev.Channels = nil
			}
		} else {
			ev.RuleName = ""
			ev.RuleDeleted = ev.RuleID != ""
			ev.Channels = nil
		}

		if ev.ScopeID != "" {
			ev.ScopeName = scopeNames[ev.ScopeType+"\x00"+ev.ScopeID]
		}
		if ext, ok := externalByEvent[ev.ID]; ok && len(ext) > 0 {
			ev.ExternalDeliveries = ext
		} else {
			ev.ExternalDeliveries = nil
		}

		records := deliveriesByEvent[ev.ID]
		if len(records) == 0 {
			ev.DeliveryResults = nil
			ev.DeliverySummary = ""
			continue
		}
		runs := make(map[string][]AlertDeliveryRecord)
		runOrder := make([]string, 0)
		for _, rec := range records {
			key := rec.WebhookID
			if key == "" {
				key = rec.EndpointID
			}
			if _, exists := runs[key]; !exists {
				runOrder = append(runOrder, key)
			}
			runs[key] = append(runs[key], rec)
		}
		results := make([]tables.AlertEventDeliveryResult, 0, len(runOrder))
		for _, key := range runOrder {
			attempts := runs[key]
			sort.SliceStable(attempts, func(a, b int) bool {
				if attempts[a].CreatedAt.Equal(attempts[b].CreatedAt) {
					return attempts[a].AttemptNo < attempts[b].AttemptNo
				}
				return attempts[a].CreatedAt.Before(attempts[b].CreatedAt)
			})
			last := attempts[len(attempts)-1]
			results = append(results, tables.AlertEventDeliveryResult{
				WebhookID:     key,
				EndpointID:    last.EndpointID,
				EndpointName:  endpointNames[last.EndpointID],
				Event:         last.Event,
				Attempts:      len(attempts),
				Outcome:       last.Outcome,
				Status:        alertDeliveryStatusForOutcome(last.Outcome),
				StatusCode:    last.StatusCode,
				Error:         last.Error,
				LastAttemptAt: last.CreatedAt,
			})
		}
		ev.DeliveryResults = results
		ev.DeliverySummary = aggregateDeliverySummary(results)
	}
}

func alertDeliveryStatusForOutcome(outcome string) string {
	switch outcome {
	case "delivered":
		return "delivered"
	case "retryable_failure":
		return "retrying"
	case "exhausted":
		return "exhausted"
	case "permanent_failure":
		return "failed"
	default:
		return outcome
	}
}

func aggregateDeliverySummary(results []tables.AlertEventDeliveryResult) string {
	if len(results) == 0 {
		return ""
	}
	// Worst-outcome precedence so a partial failure is never reported as a
	// clean delivery: retrying > exhausted > failed > delivered.
	rank := map[string]int{"delivered": 1, "failed": 2, "exhausted": 3, "retrying": 4}
	summary := ""
	best := 0
	for _, r := range results {
		rScore := rank[r.Status]
		if rScore == 0 {
			// Unknown statuses outrank delivered so they stay visible.
			rScore = 2
		}
		if summary == "" || rScore > best {
			summary = r.Status
			best = rScore
		}
	}
	return summary
}

func resolveAlertScopeNames(db *gorm.DB, events []tables.TableAlertEvent) map[string]string {
	idsByType := make(map[string]map[string]struct{})
	for _, ev := range events {
		if ev.ScopeID == "" || ev.ScopeType == tables.AlertScopeGlobal {
			continue
		}
		if idsByType[ev.ScopeType] == nil {
			idsByType[ev.ScopeType] = make(map[string]struct{})
		}
		idsByType[ev.ScopeType][ev.ScopeID] = struct{}{}
	}
	return resolveAlertScopeNamesForPairs(db, idsByType)
}

// enrichAlertRules attaches the additive read-only rule summary fields used
// by the admin list and detail views: readable scope name, the latest alert
// event (with its delivery status + real delivery summary), and whether the
// rule is currently inside its cooldown window. Every lookup is best-effort
// so missing optional tables never break the rule list.
func (s *RDBConfigStore) enrichAlertRules(ctx context.Context, rules []tables.TableAlertRule) {
	if len(rules) == 0 {
		return
	}
	db := s.DB().WithContext(ctx)

	idsByType := make(map[string]map[string]struct{})
	ruleIDs := make([]string, 0, len(rules))
	for _, rule := range rules {
		if rule.ScopeID != "" && rule.ScopeType != tables.AlertScopeGlobal {
			if idsByType[rule.ScopeType] == nil {
				idsByType[rule.ScopeType] = make(map[string]struct{})
			}
			idsByType[rule.ScopeType][rule.ScopeID] = struct{}{}
		}
		if rule.ID != "" {
			ruleIDs = append(ruleIDs, rule.ID)
		}
	}
	scopeNames := resolveAlertScopeNamesForPairs(db, idsByType)

	latestByRule := make(map[string]int)
	lastRealTriggerByRule := make(map[string]time.Time)
	var latestEvents []tables.TableAlertEvent
	if len(ruleIDs) > 0 {
		var events []tables.TableAlertEvent
		if err := db.Model(&tables.TableAlertEvent{}).
			Where("rule_id IN ?", ruleIDs).
			Order("triggered_at DESC, id DESC").
			Find(&events).Error; err == nil {
			for _, ev := range events {
				if _, exists := latestByRule[ev.RuleID]; !exists {
					latestByRule[ev.RuleID] = len(latestEvents)
					latestEvents = append(latestEvents, ev)
				}
				if _, exists := lastRealTriggerByRule[ev.RuleID]; !exists &&
					ev.DeliveryStatus != tables.AlertEventDeliveryStatusSkipped {
					lastRealTriggerByRule[ev.RuleID] = ev.TriggeredAt
				}
			}
			if len(latestEvents) > 0 {
				s.enrichAlertEvents(ctx, latestEvents)
			}
		}
	}

	now := time.Now().UTC()
	for i := range rules {
		rule := &rules[i]
		if rule.ScopeID != "" {
			rule.ScopeName = scopeNames[rule.ScopeType+"\x00"+rule.ScopeID]
		}
		idx, ok := latestByRule[rule.ID]
		if !ok || idx >= len(latestEvents) {
			continue
		}
		ev := &latestEvents[idx]
		triggeredAt := ev.TriggeredAt
		rule.LastTriggeredAt = &triggeredAt
		rule.LastEventID = ev.ID
		rule.LastEventDeliveryStatus = ev.DeliveryStatus
		rule.LastEventDeliverySummary = ev.DeliverySummary
		rule.LastEventResolvedAt = ev.ResolvedAt

		// Cooldown matches the evaluator's LatestAlertEventForRule semantics:
		// only real (non-skipped) events advance the cooldown window.
		if realTriggerAt, ok := lastRealTriggerByRule[rule.ID]; ok {
			until := realTriggerAt.Add(rule.CooldownDuration())
			if until.After(now) {
				rule.CooldownUntil = &until
			}
		}
	}
}

func resolveAlertScopeNamesForPairs(db *gorm.DB, idsByType map[string]map[string]struct{}) map[string]string {
	out := make(map[string]string)
	for scopeType, idSet := range idsByType {
		ids := make([]string, 0, len(idSet))
		for id := range idSet {
			ids = append(ids, id)
		}
		switch scopeType {
		case tables.AlertScopeTeam:
			var rows []struct {
				ID   string `gorm:"column:id"`
				Name string `gorm:"column:name"`
			}
			if err := db.Table("governance_teams").Select("id, name").Where("id IN ?", ids).Scan(&rows).Error; err == nil {
				for _, row := range rows {
					out[scopeType+"\x00"+row.ID] = row.Name
				}
			}
		case tables.AlertScopeVirtualKey:
			var rows []struct {
				ID   string `gorm:"column:id"`
				Name string `gorm:"column:name"`
			}
			if err := db.Table("governance_virtual_keys").Select("id, name").Where("id IN ?", ids).Scan(&rows).Error; err == nil {
				for _, row := range rows {
					out[scopeType+"\x00"+row.ID] = row.Name
				}
			}
		case tables.AlertScopeCustomer:
			var rows []struct {
				ID   string `gorm:"column:id"`
				Name string `gorm:"column:name"`
			}
			if err := db.Table("governance_customers").Select("id, name").Where("id IN ?", ids).Scan(&rows).Error; err == nil {
				for _, row := range rows {
					out[scopeType+"\x00"+row.ID] = row.Name
				}
			}
		case tables.AlertScopeUser:
			var rows []struct {
				ID          string `gorm:"column:id"`
				DisplayName string `gorm:"column:display_name"`
				Email       string `gorm:"column:email"`
			}
			if err := db.Table("users").Select("id, display_name, email").Where("id IN ?", ids).Scan(&rows).Error; err == nil {
				for _, row := range rows {
					name := row.DisplayName
					if name == "" {
						name = row.Email
					}
					out[scopeType+"\x00"+row.ID] = name
				}
			}
		case tables.AlertScopeModel:
			var rows []struct {
				ID        string `gorm:"column:id"`
				ModelName string `gorm:"column:model_name"`
			}
			if err := db.Table("governance_model_configs").Select("id, model_name").Where("id IN ?", ids).Scan(&rows).Error; err == nil {
				for _, row := range rows {
					out[scopeType+"\x00"+row.ID] = row.ModelName
				}
			}
		}
	}
	return out
}

// ListAlertEvents returns one page of events plus the total match count.
// The list endpoint filters by rule/scope/event/status/time-window; the
// time-window is supplied as StartTime/EndTime so callers (UI) can pass
// a Date.now() range without needing to convert to a string.
func (s *RDBConfigStore) ListAlertEvents(ctx context.Context, params AlertEventsQueryParams) ([]tables.TableAlertEvent, int64, error) {
	query := s.DB().WithContext(ctx).Model(&tables.TableAlertEvent{})
	if params.RuleID != "" {
		query = query.Where("rule_id = ?", params.RuleID)
	}
	if params.ScopeType != "" {
		query = query.Where("scope_type = ?", params.ScopeType)
	}
	if params.ScopeID != "" {
		query = query.Where("scope_id = ?", params.ScopeID)
	}
	if params.Event != "" {
		query = query.Where("event = ?", params.Event)
	}
	if params.Status != "" {
		query = query.Where("delivery_status = ?", params.Status)
	}
	if sev := strings.ToLower(strings.TrimSpace(params.Severity)); sev != "" {
		query = query.Where("severity = ?", sev)
	}
	switch strings.ToLower(strings.TrimSpace(params.State)) {
	case "firing":
		query = query.Where("resolved_at IS NULL")
	case "resolved":
		query = query.Where("resolved_at IS NOT NULL")
	}
	switch strings.ToLower(strings.TrimSpace(params.Acknowledged)) {
	case "true", "1", "ack", "acked", "acknowledged":
		query = query.Where("acknowledged_at IS NOT NULL")
	case "false", "0", "unack", "unacked", "unacknowledged":
		query = query.Where("acknowledged_at IS NULL")
	}
	if params.StartTime != nil {
		query = query.Where("triggered_at >= ?", *params.StartTime)
	}
	if params.EndTime != nil {
		query = query.Where("triggered_at < ?", *params.EndTime)
	}
	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	if params.Limit <= 0 {
		params.Limit = 50
	}
	if params.Offset < 0 {
		params.Offset = 0
	}
	var events []tables.TableAlertEvent
	if err := query.Order("triggered_at DESC, id DESC").Offset(params.Offset).Limit(params.Limit).Find(&events).Error; err != nil {
		return nil, 0, err
	}
	s.enrichAlertEvents(ctx, events)
	return events, total, nil
}

// LatestAlertEventForRule returns the most-recent REAL firing event for a
// (rule_id, scope_type, scope_id) tuple — used by the cooldown check on the
// inline path so we avoid a second write when one is already in the cooldown
// window. delivery_status=skipped rows are excluded because the cooldown must
// only be advanced by real trigger events: legacy skipped rows must never
// keep suppressing future firings. Returns (nil, nil) when no event has fired
// yet.
func (s *RDBConfigStore) LatestAlertEventForRule(ctx context.Context, ruleID, scopeType, scopeID string, since time.Time) (*tables.TableAlertEvent, error) {
	var event tables.TableAlertEvent
	err := s.DB().WithContext(ctx).
		Where("rule_id = ? AND scope_type = ? AND scope_id = ? AND triggered_at >= ? AND (delivery_status <> ? OR silenced_until IS NOT NULL)",
			ruleID, scopeType, scopeID, since, tables.AlertEventDeliveryStatusSkipped).
		Order("triggered_at DESC, id DESC").
		First(&event).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &event, nil
}

// CreateBudgetSnapshot persists one periodic usage sample. The id is
// auto-increment so the caller does not need to mint one. The
// (budget_id, sampled_at) unique index prevents accidental duplicate
// writes if two jobs race on the same budget.
func (s *RDBConfigStore) CreateBudgetSnapshot(ctx context.Context, snap *tables.TableBudgetSnapshot) error {
	if snap == nil {
		return errors.New("budget snapshot is required")
	}
	if snap.SampledAt.IsZero() {
		snap.SampledAt = time.Now().UTC()
	}
	// Store SampledAt in UTC so window filtering compares uniform timestamp
	// text on SQLite (where offset-bearing strings sort lexicographically).
	snap.SampledAt = snap.SampledAt.UTC()
	if snap.BudgetID == "" {
		return errors.New("budget snapshot budget_id is required")
	}
	return s.DB().WithContext(ctx).Create(snap).Error
}

// ListBudgetSnapshotsForBudget returns up to limit snapshots for the
// given budget, oldest-first, so the projection endpoint can fit a line
// through the trailing window. It selects the NEWEST `limit` rows (then
// reverses them in memory) so a budget with thousands of old samples is
// still projected from recent data rather than the earliest 200 rows.
//
// When the budget row is present, samples older than the current reset
// window are excluded: crossing a daily/monthly reset would otherwise mix
// the old period's high usage with the new period's zeroed usage and
// produce a negative slope or a bogus ETA. When the budget or its window
// cannot be resolved (e.g. a config-sourced budget not yet persisted), it
// conservatively falls back to the newest rows without window filtering.
func (s *RDBConfigStore) ListBudgetSnapshotsForBudget(ctx context.Context, budgetID string, limit int) ([]tables.TableBudgetSnapshot, error) {
	if limit <= 0 {
		limit = 200
	}
	query := s.DB().WithContext(ctx).Where("budget_id = ?", budgetID)
	if windowStart, ok := s.currentBudgetWindowStart(ctx, budgetID, time.Now().UTC()); ok {
		query = query.Where("sampled_at >= ?", windowStart)
	}
	var out []tables.TableBudgetSnapshot
	if err := query.
		Order("sampled_at DESC, id DESC").
		Limit(limit).
		Find(&out).Error; err != nil {
		return nil, err
	}
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out, nil
}

// currentBudgetWindowStart resolves the boundary of the budget's current
// reset period at now. It returns false when the budget row is missing or
// has no usable boundary so callers can fall back to unfiltered samples.
func (s *RDBConfigStore) currentBudgetWindowStart(ctx context.Context, budgetID string, now time.Time) (time.Time, bool) {
	budget, err := s.GetBudgetByID(ctx, budgetID)
	if err != nil || budget == nil {
		return time.Time{}, false
	}
	windowStart := budget.WindowStart(now)
	if budget.LastReset.After(windowStart) {
		windowStart = budget.LastReset
	}
	if windowStart.IsZero() {
		return time.Time{}, false
	}
	// Budget timestamps inherit the host local zone (e.g. time.Now() at
	// create/reset), while snapshots are stored in UTC. SQLite compares the
	// timestamp text, so a non-UTC boundary would filter out every in-window
	// sample. Normalise the comparison boundary to UTC.
	return windowStart.UTC(), true
}

// LatestBudgetSnapshot returns the most-recent sample for a budget, or
// (nil, nil) when none exists. Used by the projection endpoint as the
// "current state" term.
func (s *RDBConfigStore) LatestBudgetSnapshot(ctx context.Context, budgetID string) (*tables.TableBudgetSnapshot, error) {
	var snap tables.TableBudgetSnapshot
	err := s.DB().WithContext(ctx).
		Where("budget_id = ?", budgetID).
		Order("sampled_at DESC, id DESC").
		First(&snap).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &snap, nil
}

// AllBudgetIDs returns the set of budget ids present in the budgets table.
// Used by the periodic sampler so we don't have to maintain a "list of
// budgets to sample" separately.
func (s *RDBConfigStore) AllBudgetIDs(ctx context.Context) ([]string, error) {
	var ids []string
	if err := s.DB().WithContext(ctx).
		Model(&tables.TableBudget{}).
		Where("id IS NOT NULL AND id <> ''").
		Distinct("id").
		Pluck("id", &ids).Error; err != nil {
		return nil, fmt.Errorf("list budget ids: %w", err)
	}
	return ids, nil
}

// GetBudgetByID exposes the budget row the sampler needs (current usage
// and effective max). The existing resolver uses an in-memory view, so the
// sampler goes around it and reads the durable row.
func (s *RDBConfigStore) GetBudgetByID(ctx context.Context, id string) (*tables.TableBudget, error) {
	var b tables.TableBudget
	if err := s.DB().WithContext(ctx).Where("id = ?", id).First(&b).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return &b, nil
}

// ListEnabledAlertRulesByMetric returns every enabled rule for metric ordered
// by creation time. Used by background metric evaluators (error_rate today)
// that must inspect rules across all scopes rather than one (scope_type,
// scope_id) pair at a time.
func (s *RDBConfigStore) ListEnabledAlertRulesByMetric(ctx context.Context, metric string) ([]tables.TableAlertRule, error) {
	var rules []tables.TableAlertRule
	err := s.DB().WithContext(ctx).
		Where("metric = ? AND status = ?", strings.ToLower(strings.TrimSpace(metric)), tables.AlertStatusEnabled).
		Order("created_at ASC").
		Find(&rules).Error
	if err != nil {
		return nil, err
	}
	return rules, nil
}
