package configstore

import (
	"context"
	"testing"
	"time"

	"github.com/pin-gou/celer-route/framework/configstore/tables"
	"github.com/pin-gou/celer-route/framework/migrator"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestMigrationAddAlertEventOperationalColumnsLegacyDefaultsIdempotentRollback(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	require.NoError(t, err)
	ctx := context.Background()

	// Build the pre-P4b1 alert tables and strip the additive columns to mimic
	// an existing production database.
	require.NoError(t, db.AutoMigrate(&tables.TableAlertRule{}, &tables.TableAlertEvent{}))
	for _, field := range []string{"severity", "created_by_user_id"} {
		require.NoError(t, db.Migrator().DropColumn(&tables.TableAlertRule{}, field))
	}
	for _, field := range []string{"severity", "acknowledged_at", "acknowledged_by_user_id", "acknowledged_by_type", "silenced_until"} {
		require.NoError(t, db.Migrator().DropColumn(&tables.TableAlertEvent{}, field))
	}
	now := time.Now().UTC()
	require.NoError(t, db.Exec(`INSERT INTO alert_rules
		(id, name, scope_type, scope_id, metric, threshold, comparison, cooldown_minutes, status, channels_json, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		"legacy-rule", "legacy", "global", "", "budget_usage_percent", 80, "gte", 60, "enabled", "[]", now, now).Error)
	require.NoError(t, db.Exec(`INSERT INTO alert_events
		(id, rule_id, scope_type, scope_id, event, metric_value, threshold, message, delivery_status, triggered_at, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		"legacy-event", "legacy-rule", "global", "", "alert.budget_threshold", 85, 80, "legacy", "delivered", now, now).Error)

	require.NoError(t, migrationAddAlertEventOperationalColumns(ctx, db, testMigrationLogger))
	for _, field := range []string{"severity", "created_by_user_id"} {
		assert.True(t, db.Migrator().HasColumn(&tables.TableAlertRule{}, field), "alert_rules.%s should exist", field)
	}
	for _, field := range []string{"severity", "acknowledged_at", "acknowledged_by_user_id", "acknowledged_by_type", "silenced_until"} {
		assert.True(t, db.Migrator().HasColumn(&tables.TableAlertEvent{}, field), "alert_events.%s should exist", field)
	}

	var rule tables.TableAlertRule
	require.NoError(t, db.Where("id = ?", "legacy-rule").First(&rule).Error)
	assert.Equal(t, tables.AlertSeverityWarning, rule.Severity, "legacy rule must default to warning")
	assert.Nil(t, rule.CreatedByUserID)
	var ev tables.TableAlertEvent
	require.NoError(t, db.Where("id = ?", "legacy-event").First(&ev).Error)
	assert.Equal(t, tables.AlertSeverityWarning, ev.Severity, "legacy event must default to warning")
	assert.Nil(t, ev.AcknowledgedAt)
	assert.Nil(t, ev.AcknowledgedByUserID)
	assert.Empty(t, ev.AcknowledgedByType)
	assert.Nil(t, ev.SilencedUntil)

	// Idempotent re-run keeps the legacy rows intact.
	require.NoError(t, migrationAddAlertEventOperationalColumns(ctx, db, testMigrationLogger))
	var ruleCount int64
	require.NoError(t, db.Model(&tables.TableAlertRule{}).Count(&ruleCount).Error)
	assert.Equal(t, int64(1), ruleCount)

	// Rollback drops only the additive columns; rows remain readable.
	rb := migrator.New(db, migrator.DefaultOptions, []*migrator.Migration{alertEventOperationalColumnsMigration(ctx, testMigrationLogger)})
	require.NoError(t, rb.RollbackMigration(alertEventOperationalColumnsMigration(ctx, testMigrationLogger)))
	assert.False(t, db.Migrator().HasColumn(&tables.TableAlertRule{}, "severity"))
	assert.False(t, db.Migrator().HasColumn(&tables.TableAlertEvent{}, "silenced_until"))
	var rawCount int64
	require.NoError(t, db.Table("alert_events").Count(&rawCount).Error)
	assert.Equal(t, int64(1), rawCount)

	// Re-applicable after rollback.
	require.NoError(t, migrationAddAlertEventOperationalColumns(ctx, db, testMigrationLogger))
	assert.True(t, db.Migrator().HasColumn(&tables.TableAlertRule{}, "severity"))
}

func TestAlertRuleAndEventSeverityAckSilenceStore(t *testing.T) {
	store := newAlertingTestStore(t)
	ctx := context.Background()
	now := time.Now().UTC()

	mkRule := func(name, severity, scopeType, scopeID string) *tables.TableAlertRule {
		r := &tables.TableAlertRule{
			Name:            name,
			ScopeType:       scopeType,
			ScopeID:         scopeID,
			Metric:          tables.AlertMetricBudgetUsagePercent,
			Severity:        severity,
			Threshold:       80,
			Comparison:      tables.AlertComparisonGTE,
			CooldownMinutes: 60,
			Status:          tables.AlertStatusEnabled,
		}
		require.NoError(t, store.CreateAlertRule(ctx, r))
		return r
	}
	critical := mkRule("critical", tables.AlertSeverityCritical, tables.AlertScopeTeam, "team-a")
	info := mkRule("info", tables.AlertSeverityInfo, tables.AlertScopeTeam, "team-a")
	defaulted := mkRule("defaulted", "", tables.AlertScopeTeam, "team-b")
	assert.Equal(t, tables.AlertSeverityWarning, defaulted.Severity, "blank severity must default to warning")

	rules, total, err := store.ListAlertRules(ctx, AlertRulesQueryParams{ScopeType: tables.AlertScopeTeam, ScopeID: "team-a", Severity: "critical"})
	require.NoError(t, err)
	assert.EqualValues(t, 1, total)
	require.Len(t, rules, 1)
	assert.Equal(t, critical.ID, rules[0].ID)

	mkEvent := func(id, ruleID, scopeType, scopeID, severity string, ack *time.Time, silenced *time.Time) *tables.TableAlertEvent {
		ev := &tables.TableAlertEvent{
			ID:             id,
			RuleID:         ruleID,
			ScopeType:      scopeType,
			ScopeID:        scopeID,
			Event:          string(tables.WebhookEventAlertBudgetThreshold),
			Severity:       severity,
			MetricValue:    85,
			Threshold:      80,
			Message:        "m",
			TriggeredAt:    now.Add(-time.Minute),
			AcknowledgedAt: ack,
			SilencedUntil:  silenced,
		}
		require.NoError(t, store.CreateAlertEvent(ctx, ev))
		return ev
	}
	silenceUntil := now.Add(2 * time.Hour)
	evCritical := mkEvent("ev-critical", critical.ID, tables.AlertScopeTeam, "team-a", tables.AlertSeverityCritical, nil, &silenceUntil)
	mkEvent("ev-info", info.ID, tables.AlertScopeTeam, "team-a", tables.AlertSeverityInfo, nil, nil)
	mkEvent("ev-warning", info.ID, tables.AlertScopeTeam, "team-a", "", nil, nil)
	mkEvent("ev-other-team", critical.ID, tables.AlertScopeTeam, "team-b", tables.AlertSeverityCritical, nil, nil)

	// Default severity snapshot for blank event severity.
	gotWarn, err := store.GetAlertEventByID(ctx, "ev-warning")
	require.NoError(t, err)
	require.NotNil(t, gotWarn)
	assert.Equal(t, tables.AlertSeverityWarning, gotWarn.Severity)

	// Severity filter is exact.
	rows, total, err := store.ListAlertEvents(ctx, AlertEventsQueryParams{ScopeType: tables.AlertScopeTeam, ScopeID: "team-a", Severity: "critical"})
	require.NoError(t, err)
	assert.EqualValues(t, 1, total)
	require.Len(t, rows, 1)
	assert.Equal(t, evCritical.ID, rows[0].ID)

	// Ack is idempotent and preserves the first actor/time.
	ackAt := now.Add(-30 * time.Second)
	changed, err := store.AcknowledgeAlertEvent(ctx, evCritical.ID, "u-owner", tables.AlertAckActorMember, ackAt)
	require.NoError(t, err)
	assert.True(t, changed)
	changed, err = store.AcknowledgeAlertEvent(ctx, evCritical.ID, "admin", tables.AlertAckActorAdmin, now)
	require.NoError(t, err)
	assert.False(t, changed, "second ack must be a no-op")
	gotAck, err := store.GetAlertEventByID(ctx, evCritical.ID)
	require.NoError(t, err)
	require.NotNil(t, gotAck.AcknowledgedAt)
	assert.Equal(t, "u-owner", *gotAck.AcknowledgedByUserID)
	assert.Equal(t, tables.AlertAckActorMember, gotAck.AcknowledgedByType)
	assert.WithinDuration(t, ackAt, *gotAck.AcknowledgedAt, time.Second)

	// Acknowledged filter.
	acked, total, err := store.ListAlertEvents(ctx, AlertEventsQueryParams{ScopeType: tables.AlertScopeTeam, ScopeID: "team-a", Acknowledged: "true"})
	require.NoError(t, err)
	assert.EqualValues(t, 1, total)
	require.Len(t, acked, 1)
	assert.Equal(t, evCritical.ID, acked[0].ID)
	unacked, total, err := store.ListAlertEvents(ctx, AlertEventsQueryParams{ScopeType: tables.AlertScopeTeam, ScopeID: "team-a", Acknowledged: "false"})
	require.NoError(t, err)
	assert.EqualValues(t, 2, total)
	assert.Len(t, unacked, 2)

	// Active silence is scoped to (rule, scope) and ignores expired deadlines.
	active, err := store.ActiveAlertEventSilence(ctx, critical.ID, tables.AlertScopeTeam, "team-a", now)
	require.NoError(t, err)
	require.NotNil(t, active)
	assert.WithinDuration(t, silenceUntil, *active, time.Second)
	crossTeam, err := store.ActiveAlertEventSilence(ctx, critical.ID, tables.AlertScopeTeam, "team-b", now)
	require.NoError(t, err)
	assert.Nil(t, crossTeam)
	expired, err := store.ActiveAlertEventSilence(ctx, critical.ID, tables.AlertScopeTeam, "team-a", silenceUntil.Add(time.Minute))
	require.NoError(t, err)
	assert.Nil(t, expired)

	// Silence update + resolution coexist without clobbering each other.
	newSilence := now.Add(4 * time.Hour)
	found, err := store.SilenceAlertEvent(ctx, evCritical.ID, newSilence)
	require.NoError(t, err)
	assert.True(t, found)
	found, err = store.SilenceAlertEvent(ctx, "missing-event", newSilence)
	require.NoError(t, err)
	assert.False(t, found)
	resolvedAt := now.Add(time.Minute)
	n, err := store.MarkAlertEventsResolved(ctx, critical.ID, tables.AlertScopeTeam, "team-a", resolvedAt)
	require.NoError(t, err)
	assert.EqualValues(t, 1, n)
	gotFinal, err := store.GetAlertEventByID(ctx, evCritical.ID)
	require.NoError(t, err)
	require.NotNil(t, gotFinal.SilencedUntil)
	assert.WithinDuration(t, newSilence, *gotFinal.SilencedUntil, time.Second)
	require.NotNil(t, gotFinal.ResolvedAt)
	assert.WithinDuration(t, resolvedAt, *gotFinal.ResolvedAt, time.Second)

	// A silenced skipped firing must still advance cooldown (LatestAlertEventForRule),
	// while legacy skipped rows without silence remain excluded.
	skippedSilenced := &tables.TableAlertEvent{
		ID:             "ev-skipped-silenced",
		RuleID:         critical.ID,
		ScopeType:      tables.AlertScopeTeam,
		ScopeID:        "team-a",
		Event:          string(tables.WebhookEventAlertBudgetThreshold),
		DeliveryStatus: tables.AlertEventDeliveryStatusSkipped,
		TriggeredAt:    now,
		SilencedUntil:  &silenceUntil,
		MetricValue:    85,
		Threshold:      80,
	}
	require.NoError(t, store.CreateAlertEvent(ctx, skippedSilenced))
	latest, err := store.LatestAlertEventForRule(ctx, critical.ID, tables.AlertScopeTeam, "team-a", now.Add(-time.Minute))
	require.NoError(t, err)
	require.NotNil(t, latest)
	assert.Equal(t, "ev-skipped-silenced", latest.ID)
}

func TestAcknowledgeAlertEventRejectsInvalidActor(t *testing.T) {
	store := newAlertingTestStore(t)
	ctx := context.Background()
	_, err := store.AcknowledgeAlertEvent(ctx, "missing", "u1", "bogus", time.Now())
	require.Error(t, err)
}
