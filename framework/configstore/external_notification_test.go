package configstore

import (
	"context"
	"slices"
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

func TestMigrationAddExternalNotificationDeliveriesTableIdempotentAndRollback(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	require.NoError(t, err)
	ctx := context.Background()

	found := false
	for _, step := range configstoreMigrationSteps {
		if slices.Contains(step.IDs, "add_external_notification_deliveries_table") {
			found = true
			break
		}
	}
	require.True(t, found, "migration must be registered in configstoreMigrationSteps")

	require.NoError(t, migrationAddExternalNotificationDeliveriesTable(ctx, db, testMigrationLogger))
	require.True(t, db.Migrator().HasTable(&tables.TableExternalNotificationDelivery{}))
	for _, idx := range []string{
		"idx_ext_notif_deliveries_channel_created",
		"idx_ext_notif_deliveries_event_created",
		"idx_ext_notif_deliveries_event_id",
		"idx_ext_notif_deliveries_status_retry",
	} {
		assert.True(t, db.Migrator().HasIndex(&tables.TableExternalNotificationDelivery{}, idx), "index %s should exist", idx)
	}

	seed := &tables.TableExternalNotificationDelivery{
		Channel:   tables.ExternalNotificationChannelSlack,
		EventType: "alert.error_rate",
		Recipient: "slack",
		Status:    tables.ExternalNotificationStatusQueued,
	}
	require.NoError(t, db.WithContext(ctx).Create(seed).Error)

	// Second run is a no-op and keeps rows.
	require.NoError(t, migrationAddExternalNotificationDeliveriesTable(ctx, db, testMigrationLogger))
	var count int64
	require.NoError(t, db.Model(&tables.TableExternalNotificationDelivery{}).Count(&count).Error)
	assert.Equal(t, int64(1), count)

	// Rollback drops the table and the migration is re-applicable.
	rb := migrator.New(db, migrator.DefaultOptions, []*migrator.Migration{externalNotificationDeliveriesTableMigration(ctx, testMigrationLogger)})
	require.NoError(t, rb.RollbackMigration(externalNotificationDeliveriesTableMigration(ctx, testMigrationLogger)))
	assert.False(t, db.Migrator().HasTable(&tables.TableExternalNotificationDelivery{}))
	require.NoError(t, migrationAddExternalNotificationDeliveriesTable(ctx, db, testMigrationLogger))
	assert.True(t, db.Migrator().HasTable(&tables.TableExternalNotificationDelivery{}))
}

func TestExternalNotificationDeliveryStoreQueueAndHistory(t *testing.T) {
	store := setupRDBTestStore(t)
	ctx := context.Background()
	require.NoError(t, migrationAddExternalNotificationDeliveriesTable(ctx, store.DB(), testMigrationLogger))

	now := time.Now().UTC()
	eventID := "evt-1"
	teamID := "team-a"
	backoff := now.Add(time.Minute)
	rows := []*tables.TableExternalNotificationDelivery{
		{Channel: tables.ExternalNotificationChannelSMTP, EventType: "alert.budget_threshold", EventID: &eventID, TeamID: &teamID, Recipient: "owner@example.com", Subject: "subj", Body: "body", Status: tables.ExternalNotificationStatusQueued, CreatedAt: now.Add(-3 * time.Minute)},
		{Channel: tables.ExternalNotificationChannelSlack, EventType: "alert.error_rate", Recipient: "slack", Body: "text", Status: tables.ExternalNotificationStatusQueued, NextRetryAt: &backoff, CreatedAt: now.Add(-2 * time.Minute)},
		{Channel: tables.ExternalNotificationChannelSMTP, EventType: "test", Recipient: "admin@example.com", Subject: "test", Body: "test body", Status: tables.ExternalNotificationStatusFailed, LastError: "smtp connection failed", Attempts: 3, CreatedAt: now.Add(-time.Minute)},
		{Channel: tables.ExternalNotificationChannelSlack, EventType: "test", Recipient: "slack", Body: "test", Status: tables.ExternalNotificationStatusDisabled, LastError: "channel disabled", CreatedAt: now},
	}
	for _, row := range rows {
		require.NoError(t, store.CreateExternalNotificationDelivery(ctx, row))
		require.NotEmpty(t, row.ID)
	}

	// Due queue excludes the delayed retry and non-queued rows.
	due, err := store.ListDueExternalNotificationDeliveries(ctx, now, 10)
	require.NoError(t, err)
	require.Len(t, due, 1)
	assert.Equal(t, rows[0].ID, due[0].ID)

	// Once the retry time arrives, the delayed row becomes due.
	due, err = store.ListDueExternalNotificationDeliveries(ctx, backoff.Add(time.Second), 10)
	require.NoError(t, err)
	require.Len(t, due, 2)

	// Update persists mutable state.
	dueRow := due[1]
	dueRow.Status = tables.ExternalNotificationStatusSent
	dueRow.Attempts = 1
	dueRow.LastError = ""
	dueRow.NextRetryAt = nil
	sentAt := now
	dueRow.SentAt = &sentAt
	require.NoError(t, store.UpdateExternalNotificationDelivery(ctx, &dueRow))
	got, err := store.GetExternalNotificationDeliveryByID(ctx, dueRow.ID)
	require.NoError(t, err)
	require.NotNil(t, got)
	assert.Equal(t, tables.ExternalNotificationStatusSent, got.Status)
	assert.Equal(t, 1, got.Attempts)
	require.NotNil(t, got.SentAt)

	// Filtered history + pagination.
	list, total, err := store.ListExternalNotificationDeliveries(ctx, ExternalNotificationDeliveriesQueryParams{Channel: tables.ExternalNotificationChannelSMTP})
	require.NoError(t, err)
	assert.EqualValues(t, 2, total)
	require.Len(t, list, 2)
	list, total, err = store.ListExternalNotificationDeliveries(ctx, ExternalNotificationDeliveriesQueryParams{Status: tables.ExternalNotificationStatusFailed})
	require.NoError(t, err)
	assert.EqualValues(t, 1, total)
	assert.Equal(t, rows[2].ID, list[0].ID)
	list, total, err = store.ListExternalNotificationDeliveries(ctx, ExternalNotificationDeliveriesQueryParams{EventType: "alert.budget_threshold", EventID: eventID})
	require.NoError(t, err)
	assert.EqualValues(t, 1, total)
	require.Len(t, list, 1)
	list, total, err = store.ListExternalNotificationDeliveries(ctx, ExternalNotificationDeliveriesQueryParams{Limit: 1, Offset: 1})
	require.NoError(t, err)
	assert.EqualValues(t, 4, total)
	require.Len(t, list, 1)

	byEvent, err := store.ListExternalNotificationDeliveriesByEventIDs(ctx, []string{eventID})
	require.NoError(t, err)
	require.Len(t, byEvent[eventID], 1)
	assert.Equal(t, rows[0].ID, byEvent[eventID][0].ID)

	// SupersedeQueuedExternalNotificationDeliveries disables only queued rows
	// for the matching transactional event/invitation; sent rows are untouched.
	invID := "inv-supersede"
	badLink := "https://portal.example.com/invite/SENTINEL_TOKEN"
	txOld := &tables.TableExternalNotificationDelivery{
		Channel: tables.ExternalNotificationChannelSMTP, EventType: "invitation.team_invite", EventID: &invID,
		Recipient: "invitee@example.com", Status: tables.ExternalNotificationStatusQueued, CreatedAt: now,
		Subject: "should be cleared", Body: "body with SENTINEL_TOKEN", Link: &badLink,
	}
	txSent := &tables.TableExternalNotificationDelivery{
		Channel: tables.ExternalNotificationChannelSMTP, EventType: "invitation.team_invite", EventID: &invID,
		Recipient: "invitee@example.com", Status: tables.ExternalNotificationStatusSent, CreatedAt: now,
	}
	txOther := &tables.TableExternalNotificationDelivery{
		Channel: tables.ExternalNotificationChannelSMTP, EventType: "invitation.password_reset", EventID: &invID,
		Recipient: "invitee@example.com", Status: tables.ExternalNotificationStatusQueued, CreatedAt: now,
	}
	for _, r := range []*tables.TableExternalNotificationDelivery{txOld, txSent, txOther} {
		require.NoError(t, store.CreateExternalNotificationDelivery(ctx, r))
	}
	assert.Empty(t, txOld.Subject)
	assert.Empty(t, txOld.Body)
	assert.Nil(t, txOld.Link)
	n, err := store.SupersedeQueuedExternalNotificationDeliveries(ctx, "invitation.team_invite", invID, now.Add(time.Minute))
	require.NoError(t, err)
	assert.EqualValues(t, 1, n)
	gotOld, err := store.GetExternalNotificationDeliveryByID(ctx, txOld.ID)
	require.NoError(t, err)
	require.NotNil(t, gotOld)
	assert.Equal(t, tables.ExternalNotificationStatusDisabled, gotOld.Status)
	assert.Contains(t, gotOld.LastError, "superseded")
	assert.Nil(t, gotOld.NextRetryAt)
	gotSent, _ := store.GetExternalNotificationDeliveryByID(ctx, txSent.ID)
	assert.Equal(t, tables.ExternalNotificationStatusSent, gotSent.Status)
	gotOther, _ := store.GetExternalNotificationDeliveryByID(ctx, txOther.ID)
	assert.Equal(t, tables.ExternalNotificationStatusQueued, gotOther.Status)

	// BeforeSave validates channel/status.
	badChannel := &tables.TableExternalNotificationDelivery{Channel: "pager", EventType: "test", Recipient: "x"}
	require.Error(t, store.CreateExternalNotificationDelivery(ctx, badChannel))
	badStatus := &tables.TableExternalNotificationDelivery{Channel: tables.ExternalNotificationChannelSlack, EventType: "test", Recipient: "x", Status: "banana"}
	require.Error(t, store.CreateExternalNotificationDelivery(ctx, badStatus))
}
