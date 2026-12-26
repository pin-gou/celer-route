package configstore

import (
	"context"
	"testing"
	"time"

	"github.com/pin-gou/celer-route/framework/configstore/tables"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDeleteAuditLogsBeforeBatchesAndCutoff(t *testing.T) {
	store := setupRDBTestStore(t)
	ctx := context.Background()
	require.NoError(t, migrationAddAuditLogsTable(ctx, store.DB(), testMigrationLogger))

	base := time.Now().UTC().Add(-72 * time.Hour)
	for i := 0; i < 5; i++ {
		require.NoError(t, store.CreateAuditLog(ctx, &tables.TableAuditLog{
			ID:         "old-" + string(rune('a'+i)),
			ActorType:  tables.AuditActorTypeAdmin,
			ActorID:    "admin",
			Action:     "test.old",
			TargetType: "test",
			Summary:    "old",
			CreatedAt:  base.Add(time.Duration(i) * time.Minute),
		}))
	}
	require.NoError(t, store.CreateAuditLog(ctx, &tables.TableAuditLog{
		ID:         "new-1",
		ActorType:  tables.AuditActorTypeAdmin,
		ActorID:    "admin",
		Action:     "test.new",
		TargetType: "test",
		Summary:    "new",
		CreatedAt:  time.Now().UTC(),
	}))

	cutoff := time.Now().UTC().Add(-24 * time.Hour)

	// First bounded batch deletes only `limit` oldest rows.
	deleted, err := store.DeleteAuditLogsBefore(ctx, cutoff, 2)
	require.NoError(t, err)
	assert.EqualValues(t, 2, deleted)
	rows, total, err := store.ListAuditLogs(ctx, AuditLogQueryParams{Limit: 100})
	require.NoError(t, err)
	assert.EqualValues(t, 4, total, "2 old deleted + 3 old remaining + 1 new")
	assert.Len(t, rows, 4)

	// Loop until drained; new rows older-cutoff must survive.
	for {
		n, err := store.DeleteAuditLogsBefore(ctx, cutoff, 2)
		require.NoError(t, err)
		if n == 0 {
			break
		}
	}
	rows, total, err = store.ListAuditLogs(ctx, AuditLogQueryParams{Limit: 100})
	require.NoError(t, err)
	assert.EqualValues(t, 1, total)
	require.Len(t, rows, 1)
	assert.Equal(t, "new-1", rows[0].ID)

	// Idempotent: nothing left to delete.
	deleted, err = store.DeleteAuditLogsBefore(ctx, cutoff, 100)
	require.NoError(t, err)
	assert.EqualValues(t, 0, deleted)
}

func TestDeleteNotificationsBeforeBatchBatchesAndCutoff(t *testing.T) {
	store := setupRDBTestStore(t)
	ctx := context.Background()
	require.NoError(t, migrationAddNotificationsTable(ctx, store.DB(), testMigrationLogger))

	base := time.Now().UTC().Add(-72 * time.Hour)
	uid := "u1"
	for i := 0; i < 4; i++ {
		require.NoError(t, store.CreateNotification(ctx, &tables.TableNotification{
			ID:        "old-n-" + string(rune('a'+i)),
			Audience:  tables.NotificationAudienceUser,
			UserID:    &uid,
			Kind:      "test.old",
			Title:     "old",
			CreatedAt: base.Add(time.Duration(i) * time.Minute),
		}))
	}
	require.NoError(t, store.CreateNotification(ctx, &tables.TableNotification{
		ID:        "new-n-1",
		Audience:  tables.NotificationAudienceUser,
		UserID:    &uid,
		Kind:      "test.new",
		Title:     "new",
		CreatedAt: time.Now().UTC(),
	}))
	cutoff := time.Now().UTC().Add(-24 * time.Hour)

	deleted, err := store.DeleteNotificationsBeforeBatch(ctx, cutoff, 3)
	require.NoError(t, err)
	assert.EqualValues(t, 3, deleted)
	deleted, err = store.DeleteNotificationsBeforeBatch(ctx, cutoff, 3)
	require.NoError(t, err)
	assert.EqualValues(t, 1, deleted)
	deleted, err = store.DeleteNotificationsBeforeBatch(ctx, cutoff, 3)
	require.NoError(t, err)
	assert.EqualValues(t, 0, deleted)

	rows, total, err := store.ListNotifications(ctx, NotificationListParams{Audience: tables.NotificationAudienceUser, UserID: "u1"})
	require.NoError(t, err)
	assert.EqualValues(t, 1, total)
	require.Len(t, rows, 1)
	assert.Equal(t, "new-n-1", rows[0].ID)
}
