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

func TestMigrationAddNotificationsTableIdempotentAndRollback(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	require.NoError(t, err)
	ctx := context.Background()

	require.NoError(t, migrationAddNotificationsTable(ctx, db, testMigrationLogger))
	require.True(t, db.Migrator().HasTable(&tables.TableNotification{}))
	for _, idx := range []string{
		"idx_notifications_user_read_created",
		"idx_notifications_team_created",
		"idx_notifications_kind_created",
		"idx_notifications_audience_read_created",
	} {
		assert.True(t, db.Migrator().HasIndex(&tables.TableNotification{}, idx), "index %s should exist", idx)
	}

	// Second run must be a no-op and keep existing rows.
	uid := "user-1"
	require.NoError(t, db.WithContext(ctx).Create(&tables.TableNotification{
		ID:        "notif-1",
		Audience:  tables.NotificationAudienceUser,
		UserID:    &uid,
		Kind:      "test.kind",
		Title:     "seed",
		CreatedAt: time.Now().UTC(),
	}).Error)
	require.NoError(t, migrationAddNotificationsTable(ctx, db, testMigrationLogger))
	var count int64
	require.NoError(t, db.Model(&tables.TableNotification{}).Count(&count).Error)
	assert.Equal(t, int64(1), count)

	// Rollback drops the table and the migration is re-applicable.
	rb := migrator.New(db, migrator.DefaultOptions, []*migrator.Migration{notificationsTableMigration(ctx, testMigrationLogger)})
	require.NoError(t, rb.RollbackMigration(notificationsTableMigration(ctx, testMigrationLogger)))
	assert.False(t, db.Migrator().HasTable(&tables.TableNotification{}))
	require.NoError(t, migrationAddNotificationsTable(ctx, db, testMigrationLogger))
	assert.True(t, db.Migrator().HasTable(&tables.TableNotification{}))
}

func TestNotificationStoreIsolationReadStateAndRetention(t *testing.T) {
	store := setupRDBTestStore(t)
	ctx := context.Background()
	require.NoError(t, migrationAddNotificationsTable(ctx, store.DB(), testMigrationLogger))

	base := time.Now().UTC().Add(-2 * time.Hour)
	seed := []*tables.TableNotification{
		{ID: "n-u1-a", Audience: tables.NotificationAudienceUser, UserID: strPtr("u1"), TeamID: strPtr("team-a"), Kind: "key_request.approved", Title: "for u1 a", Link: strPtr("/member/requests"), TargetID: strPtr("kr-1"), CreatedAt: base},
		{ID: "n-u1-b", Audience: tables.NotificationAudienceUser, UserID: strPtr("u1"), TeamID: strPtr("team-a"), Kind: "quota.updated", Title: "for u1 b", CreatedAt: base.Add(time.Minute)},
		{ID: "n-u2-a", Audience: tables.NotificationAudienceUser, UserID: strPtr("u2"), TeamID: strPtr("team-b"), Kind: "key_request.approved", Title: "for u2", CreatedAt: base.Add(2 * time.Minute)},
		{ID: "n-admin-a", Audience: tables.NotificationAudienceAdmin, Kind: "alert.triggered", Title: "for admin", CreatedAt: base.Add(3 * time.Minute)},
	}
	for _, row := range seed {
		require.NoError(t, store.CreateNotification(ctx, row))
	}
	// Audience defaults to user and ID/CreatedAt are filled by BeforeSave.
	defaultAudience := &tables.TableNotification{UserID: strPtr("u1"), Kind: "test.default", Title: "default audience"}
	require.NoError(t, store.CreateNotification(ctx, defaultAudience))
	assert.Equal(t, tables.NotificationAudienceUser, defaultAudience.Audience)
	assert.NotEmpty(t, defaultAudience.ID)
	assert.False(t, defaultAudience.CreatedAt.IsZero())

	// Member list is hardcoded to audience='user' AND user_id=<caller>.
	rows, total, err := store.ListNotifications(ctx, NotificationListParams{Audience: tables.NotificationAudienceUser, UserID: "u1"})
	require.NoError(t, err)
	assert.EqualValues(t, 3, total)
	require.Len(t, rows, 3)
	for _, row := range rows {
		assert.Equal(t, tables.NotificationAudienceUser, row.Audience)
		require.NotNil(t, row.UserID)
		assert.Equal(t, "u1", *row.UserID)
	}
	assert.Equal(t, defaultAudience.ID, rows[0].ID, "newest first")

	// Unread-only + pagination.
	rows, total, err = store.ListNotifications(ctx, NotificationListParams{Audience: tables.NotificationAudienceUser, UserID: "u1", UnreadOnly: true, Limit: 1, Offset: 0})
	require.NoError(t, err)
	assert.EqualValues(t, 3, total)
	require.Len(t, rows, 1)

	// Empty user scope never falls back to all users.
	rows, total, err = store.ListNotifications(ctx, NotificationListParams{Audience: tables.NotificationAudienceUser})
	require.NoError(t, err)
	assert.Zero(t, total)
	assert.Empty(t, rows)

	// Unread count per scope.
	unread, err := store.CountUnreadNotifications(ctx, tables.NotificationAudienceUser, "u1")
	require.NoError(t, err)
	assert.EqualValues(t, 3, unread)
	unread, err = store.CountUnreadNotifications(ctx, tables.NotificationAudienceAdmin, "")
	require.NoError(t, err)
	assert.EqualValues(t, 1, unread)

	// Mark-read rejects other user's row, admin row, and missing ids.
	readAt := time.Now().UTC()
	ok, err := store.MarkNotificationRead(ctx, "n-u2-a", tables.NotificationAudienceUser, "u1", readAt)
	require.NoError(t, err)
	assert.False(t, ok)
	ok, err = store.MarkNotificationRead(ctx, "n-admin-a", tables.NotificationAudienceUser, "u1", readAt)
	require.NoError(t, err)
	assert.False(t, ok)
	ok, err = store.MarkNotificationRead(ctx, "missing", tables.NotificationAudienceUser, "u1", readAt)
	require.NoError(t, err)
	assert.False(t, ok)
	// Own row succeeds and is idempotent.
	ok, err = store.MarkNotificationRead(ctx, "n-u1-a", tables.NotificationAudienceUser, "u1", readAt)
	require.NoError(t, err)
	assert.True(t, ok)
	firstRead := readAt.Add(time.Hour)
	ok, err = store.MarkNotificationRead(ctx, "n-u1-a", tables.NotificationAudienceUser, "u1", firstRead)
	require.NoError(t, err)
	assert.True(t, ok)
	got, _, err := store.ListNotifications(ctx, NotificationListParams{Audience: tables.NotificationAudienceUser, UserID: "u1", TeamID: "team-a"})
	require.NoError(t, err)
	require.Len(t, got, 2)
	var readRow *tables.TableNotification
	for i := range got {
		if got[i].ID == "n-u1-a" {
			readRow = &got[i]
		}
	}
	require.NotNil(t, readRow)
	require.NotNil(t, readRow.ReadAt)
	assert.True(t, readRow.ReadAt.Truncate(time.Second).Equal(readAt.Truncate(time.Second)), "already-read rows keep original read_at")

	// Mark-all only touches caller's unread rows.
	updated, err := store.MarkAllNotificationsRead(ctx, tables.NotificationAudienceUser, "u1", firstRead)
	require.NoError(t, err)
	assert.EqualValues(t, 2, updated)
	unread, err = store.CountUnreadNotifications(ctx, tables.NotificationAudienceUser, "u1")
	require.NoError(t, err)
	assert.Zero(t, unread)
	unread, err = store.CountUnreadNotifications(ctx, tables.NotificationAudienceUser, "u2")
	require.NoError(t, err)
	assert.EqualValues(t, 1, unread, "other user's rows remain unread")

	// Admin list only returns audience='admin' rows and can mark its own rows.
	adminRows, adminTotal, err := store.ListNotifications(ctx, NotificationListParams{Audience: tables.NotificationAudienceAdmin})
	require.NoError(t, err)
	assert.EqualValues(t, 1, adminTotal)
	require.Len(t, adminRows, 1)
	assert.Equal(t, "n-admin-a", adminRows[0].ID)
	ok, err = store.MarkNotificationRead(ctx, "n-admin-a", tables.NotificationAudienceAdmin, "", readAt)
	require.NoError(t, err)
	assert.True(t, ok)
	unread, err = store.CountUnreadNotifications(ctx, tables.NotificationAudienceAdmin, "")
	require.NoError(t, err)
	assert.Zero(t, unread)
	// Member cannot mark admin row even by passing the id as admin audience via member route.
	ok, err = store.MarkNotificationRead(ctx, "n-u1-b", tables.NotificationAudienceAdmin, "", readAt)
	require.NoError(t, err)
	assert.False(t, ok)

	// Dedupe target lookup is scoped per audience/user.
	exists, err := store.NotificationTargetExists(ctx, "key_request.approved", tables.NotificationAudienceUser, "u1", "kr-1")
	require.NoError(t, err)
	assert.True(t, exists)
	exists, err = store.NotificationTargetExists(ctx, "key_request.approved", tables.NotificationAudienceUser, "u2", "kr-1")
	require.NoError(t, err)
	assert.False(t, exists)

	// Batch create fan-out in one call.
	batch := []tables.TableNotification{
		{Audience: tables.NotificationAudienceUser, UserID: strPtr("u1"), TeamID: strPtr("team-a"), Kind: "batch", Title: "b1", CreatedAt: base},
		{Audience: tables.NotificationAudienceUser, UserID: strPtr("u1"), TeamID: strPtr("team-a"), Kind: "batch", Title: "b2", CreatedAt: base},
	}
	require.NoError(t, store.CreateNotifications(ctx, batch))
	assert.NotEmpty(t, batch[0].ID)
	assert.NotEmpty(t, batch[1].ID)
	assert.NotEqual(t, batch[0].ID, batch[1].ID)

	// Retention helpers delete only rows older than the cutoff.
	deleted, err := store.DeleteNotificationsByTeamBefore(ctx, "team-a", base.Add(30*time.Minute))
	require.NoError(t, err)
	assert.EqualValues(t, 4, deleted)
	deleted, err = store.DeleteNotificationsBefore(ctx, base.Add(90*time.Minute))
	require.NoError(t, err)
	assert.GreaterOrEqual(t, deleted, int64(1))
}

func TestNotificationBeforeSaveValidation(t *testing.T) {
	ctx := context.Background()
	store := setupRDBTestStore(t)
	require.NoError(t, migrationAddNotificationsTable(ctx, store.DB(), testMigrationLogger))

	// Member row requires user_id.
	require.Error(t, store.CreateNotification(ctx, &tables.TableNotification{
		Audience: tables.NotificationAudienceUser,
		Kind:     "test",
		Title:    "missing user",
	}))
	// Invalid audience rejected.
	require.Error(t, store.CreateNotification(ctx, &tables.TableNotification{
		Audience: "guest",
		Kind:     "test",
		Title:    "bad audience",
	}))
	// Admin rows force user_id nil.
	adminRow := &tables.TableNotification{
		Audience: tables.NotificationAudienceAdmin,
		UserID:   strPtr("should-be-cleared"),
		Kind:     "test.admin",
		Title:    "admin",
	}
	require.NoError(t, store.CreateNotification(ctx, adminRow))
	assert.Nil(t, adminRow.UserID)
}
