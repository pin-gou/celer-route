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

func TestMigrationAddAuditLogsTableIdempotentAndRollback(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	require.NoError(t, err)
	ctx := context.Background()

	require.NoError(t, migrationAddAuditLogsTable(ctx, db, testMigrationLogger))
	require.True(t, db.Migrator().HasTable(&tables.TableAuditLog{}))
	for _, idx := range []string{
		"idx_audit_logs_team_created",
		"idx_audit_logs_actor_created",
		"idx_audit_logs_action_created",
		"idx_audit_logs_target_created",
		"idx_audit_logs_created_at",
	} {
		assert.True(t, db.Migrator().HasIndex(&tables.TableAuditLog{}, idx), "index %s should exist", idx)
	}

	// Second run must be a no-op and keep existing rows.
	require.NoError(t, db.WithContext(ctx).Create(&tables.TableAuditLog{
		ID:         "audit-1",
		ActorType:  tables.AuditActorTypeAdmin,
		ActorID:    "admin",
		Action:     "test.action",
		TargetType: "test",
		Summary:    "seed",
		CreatedAt:  time.Now().UTC(),
	}).Error)
	require.NoError(t, migrationAddAuditLogsTable(ctx, db, testMigrationLogger))
	var count int64
	require.NoError(t, db.Model(&tables.TableAuditLog{}).Count(&count).Error)
	assert.Equal(t, int64(1), count)

	// Rollback drops the table and the migration is re-applicable.
	rb := migrator.New(db, migrator.DefaultOptions, []*migrator.Migration{auditLogsTableMigration(ctx, testMigrationLogger)})
	require.NoError(t, rb.RollbackMigration(auditLogsTableMigration(ctx, testMigrationLogger)))
	assert.False(t, db.Migrator().HasTable(&tables.TableAuditLog{}))
	require.NoError(t, migrationAddAuditLogsTable(ctx, db, testMigrationLogger))
	assert.True(t, db.Migrator().HasTable(&tables.TableAuditLog{}))
}

func TestAuditLogStoreCreateGetListFilters(t *testing.T) {
	store := setupRDBTestStore(t)
	ctx := context.Background()
	require.NoError(t, migrationAddAuditLogsTable(ctx, store.DB(), testMigrationLogger))

	base := time.Now().UTC().Add(-hour)
	entries := []*tables.TableAuditLog{
		{
			ID: "a1", ActorType: tables.AuditActorTypeMember, ActorID: "u1",
			Action: "invitation.create", TargetType: "invitation", TargetID: strPtr("inv-1"),
			TeamID: strPtr("team-a"), Summary: "one", CreatedAt: base,
		},
		{
			ID: "a2", ActorType: tables.AuditActorTypeAdmin, ActorID: "admin",
			ActorEmail: strPtr("Admin@Example.com"),
			Action:     "virtual_key.rotate", TargetType: "virtual_key", TargetID: strPtr("vk-1"),
			Summary: "two", CreatedAt: base.Add(2 * time.Hour),
		},
		{
			ID: "a3", ActorType: tables.AuditActorTypeMember, ActorID: "u1",
			Action: "key_request.approve", TargetType: "key_request", TargetID: strPtr("kr-1"),
			TeamID: strPtr("team-a"), Summary: "three", CreatedAt: base.Add(4 * time.Hour),
		},
	}
	for _, entry := range entries {
		require.NoError(t, store.CreateAuditLog(ctx, entry))
	}

	got, err := store.GetAuditLogByID(ctx, "a2")
	require.NoError(t, err)
	require.NotNil(t, got)
	assert.Equal(t, "virtual_key.rotate", got.Action)
	missing, err := store.GetAuditLogByID(ctx, "nope")
	require.NoError(t, err)
	assert.Nil(t, missing)

	rows, total, err := store.ListAuditLogs(ctx, AuditLogQueryParams{TeamID: "team-a"})
	require.NoError(t, err)
	assert.EqualValues(t, 2, total)
	require.Len(t, rows, 2)
	assert.Equal(t, "a3", rows[0].ID, "newest first")

	rows, total, err = store.ListAuditLogs(ctx, AuditLogQueryParams{Action: "invitation.create"})
	require.NoError(t, err)
	assert.EqualValues(t, 1, total)
	require.Len(t, rows, 1)
	assert.Equal(t, "a1", rows[0].ID)

	rows, total, err = store.ListAuditLogs(ctx, AuditLogQueryParams{ActorEmail: "admin@example.com"})
	require.NoError(t, err)
	assert.EqualValues(t, 1, total)
	require.Len(t, rows, 1)
	assert.Equal(t, "a2", rows[0].ID)

	start := base.Add(time.Hour)
	end := base.Add(3 * time.Hour)
	rows, total, err = store.ListAuditLogs(ctx, AuditLogQueryParams{StartTime: &start, EndTime: &end})
	require.NoError(t, err)
	assert.EqualValues(t, 1, total)
	require.Len(t, rows, 1)
	assert.Equal(t, "a2", rows[0].ID)

	rows, total, err = store.ListAuditLogs(ctx, AuditLogQueryParams{Limit: 1, Offset: 1})
	require.NoError(t, err)
	assert.EqualValues(t, 3, total)
	require.Len(t, rows, 1)
	assert.Equal(t, "a2", rows[0].ID)

	rows, total, err = store.ListAuditLogs(ctx, AuditLogQueryParams{TargetType: "key_request", TargetID: "kr-1"})
	require.NoError(t, err)
	assert.EqualValues(t, 1, total)
	require.Len(t, rows, 1)
	assert.Equal(t, "a3", rows[0].ID)
}

const hour = time.Hour
