package configstore

import (
	"context"
	"errors"
	"sync"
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

func TestMigrationAddTeamMemberQuotasTableIdempotentAndRollback(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	require.NoError(t, err)
	ctx := context.Background()

	require.NoError(t, migrationAddTeamMemberQuotasTable(ctx, db, testMigrationLogger))
	require.True(t, db.Migrator().HasTable(&tables.TableTeamMemberQuota{}))
	for _, idx := range []string{
		"idx_team_member_quotas_team_user",
		"idx_team_member_quotas_user",
	} {
		assert.True(t, db.Migrator().HasIndex(&tables.TableTeamMemberQuota{}, idx), "index %s should exist", idx)
	}

	// Second run is a no-op and keeps existing rows.
	require.NoError(t, db.WithContext(ctx).Create(&tables.TableTeamMemberQuota{
		ID:            "quota-1",
		TeamID:        "team-a",
		UserID:        "user-1",
		MaxLimit:      50,
		ResetDuration: "1d",
		LastReset:     time.Now().UTC(),
		CreatedAt:     time.Now().UTC(),
		UpdatedAt:     time.Now().UTC(),
	}).Error)
	require.NoError(t, migrationAddTeamMemberQuotasTable(ctx, db, testMigrationLogger))
	var count int64
	require.NoError(t, db.Model(&tables.TableTeamMemberQuota{}).Count(&count).Error)
	assert.Equal(t, int64(1), count)

	// Rollback drops the table and the migration is re-applicable.
	rb := migrator.New(db, migrator.DefaultOptions, []*migrator.Migration{teamMemberQuotasTableMigration(ctx, testMigrationLogger)})
	require.NoError(t, rb.RollbackMigration(teamMemberQuotasTableMigration(ctx, testMigrationLogger)))
	assert.False(t, db.Migrator().HasTable(&tables.TableTeamMemberQuota{}))
	require.NoError(t, migrationAddTeamMemberQuotasTable(ctx, db, testMigrationLogger))
	assert.True(t, db.Migrator().HasTable(&tables.TableTeamMemberQuota{}))
}

func TestTeamMemberQuotaStoreCRUDAndUniqueConstraint(t *testing.T) {
	store := setupRDBTestStore(t)
	ctx := context.Background()
	require.NoError(t, migrationAddTeamMemberQuotasTable(ctx, store.DB(), testMigrationLogger))

	now := time.Now().UTC().Truncate(time.Second)
	creator := "owner-1"
	q1 := &tables.TableTeamMemberQuota{
		TeamID: "team-a", UserID: "user-1", MaxLimit: 100, ResetDuration: "1d",
		LastReset: now, CreatedByUserID: &creator, CreatedAt: now, UpdatedAt: now,
	}
	require.NoError(t, store.CreateTeamMemberQuota(ctx, q1))
	require.NotEmpty(t, q1.ID)

	got, err := store.GetTeamMemberQuota(ctx, "team-a", "user-1")
	require.NoError(t, err)
	require.NotNil(t, got)
	assert.Equal(t, q1.ID, got.ID)
	assert.Equal(t, 100.0, got.MaxLimit)

	missing, err := store.GetTeamMemberQuota(ctx, "team-a", "user-2")
	require.NoError(t, err)
	assert.Nil(t, missing)

	// Unique (team_id, user_id) constraint rejects a duplicate pair.
	dup := &tables.TableTeamMemberQuota{
		TeamID: "team-a", UserID: "user-1", MaxLimit: 200, ResetDuration: "1M",
		LastReset: now, CreatedAt: now, UpdatedAt: now,
	}
	err = store.CreateTeamMemberQuota(ctx, dup)
	require.Error(t, err)
	assert.True(t, errors.Is(err, ErrAlreadyExists), "expected unique conflict to map to ErrAlreadyExists, got %v", err)

	// Second team for same user + another user in team-a for list filtering.
	require.NoError(t, store.CreateTeamMemberQuota(ctx, &tables.TableTeamMemberQuota{
		TeamID: "team-b", UserID: "user-1", MaxLimit: 10, ResetDuration: "1h",
		LastReset: now, CreatedAt: now.Add(time.Second), UpdatedAt: now,
	}))
	require.NoError(t, store.CreateTeamMemberQuota(ctx, &tables.TableTeamMemberQuota{
		TeamID: "team-a", UserID: "user-3", MaxLimit: 30, ResetDuration: "1h",
		LastReset: now, CreatedAt: now.Add(2 * time.Second), UpdatedAt: now,
	}))

	byTeam, err := store.ListTeamMemberQuotasByTeam(ctx, "team-a")
	require.NoError(t, err)
	require.Len(t, byTeam, 2)
	byUser, err := store.ListTeamMemberQuotasByUser(ctx, "user-1")
	require.NoError(t, err)
	require.Len(t, byUser, 2)
	all, err := store.GetTeamMemberQuotas(ctx)
	require.NoError(t, err)
	require.Len(t, all, 3)

	// Config update preserves runtime usage/last_reset and created_by.
	require.NoError(t, store.DB().Session(&gorm.Session{SkipHooks: true}).Model(&tables.TableTeamMemberQuota{}).Where("id = ?", q1.ID).Updates(map[string]any{
		"current_usage": 42.5,
		"last_reset":    now.Add(-time.Hour),
	}).Error)
	updated := *got
	updated.MaxLimit = 250
	updated.ResetDuration = "7d"
	require.NoError(t, store.UpdateTeamMemberQuota(ctx, &updated))
	after, err := store.GetTeamMemberQuota(ctx, "team-a", "user-1")
	require.NoError(t, err)
	assert.Equal(t, 250.0, after.MaxLimit)
	assert.Equal(t, "7d", after.ResetDuration)
	assert.Equal(t, 42.5, after.CurrentUsage, "config update must preserve runtime usage")
	assert.True(t, after.LastReset.Equal(now.Add(-time.Hour)), "config update must preserve last_reset")
	assert.Equal(t, q1.ID, after.ID)

	// Delete folds missing to ErrNotFound, then row is gone.
	require.NoError(t, store.DeleteTeamMemberQuota(ctx, "team-b", "user-1"))
	err = store.DeleteTeamMemberQuota(ctx, "team-b", "user-1")
	assert.True(t, errors.Is(err, ErrNotFound))
	gone, err := store.GetTeamMemberQuota(ctx, "team-b", "user-1")
	require.NoError(t, err)
	assert.Nil(t, gone)
}

func TestTeamMemberQuotaUpsertAndUsageGuard(t *testing.T) {
	store := setupRDBTestStore(t)
	ctx := context.Background()
	require.NoError(t, migrationAddTeamMemberQuotasTable(ctx, store.DB(), testMigrationLogger))

	now := time.Now().UTC().Truncate(time.Second)
	creator := "owner-1"
	created, err := store.UpsertTeamMemberQuotaConfig(ctx, &tables.TableTeamMemberQuota{
		TeamID: "team-a", UserID: "user-1", MaxLimit: 50, ResetDuration: "1d",
		CreatedByUserID: &creator, CreatedAt: now, LastReset: now,
	})
	require.NoError(t, err)
	require.NotNil(t, created)
	firstID := created.ID

	// Runtime usage lands on the row.
	newReset := now.Add(24 * time.Hour)
	require.NoError(t, store.UpdateTeamMemberQuotaUsage(ctx, firstID, 17.25, newReset))
	// A stale boundary cannot rewind.
	err = store.UpdateTeamMemberQuotaUsage(ctx, firstID, 1.0, now)
	assert.True(t, errors.Is(err, ErrNotFound), "stale usage write should be rejected by boundary guard, got %v", err)

	// Upsert again updates config but preserves ID/runtime state/creator.
	second, err := store.UpsertTeamMemberQuotaConfig(ctx, &tables.TableTeamMemberQuota{
		TeamID: "team-a", UserID: "user-1", MaxLimit: 75, ResetDuration: "1M",
	})
	require.NoError(t, err)
	require.NotNil(t, second)
	assert.Equal(t, firstID, second.ID)
	assert.Equal(t, 75.0, second.MaxLimit)
	assert.Equal(t, "1M", second.ResetDuration)
	assert.Equal(t, 17.25, second.CurrentUsage)
	assert.True(t, second.LastReset.Equal(newReset))
	require.NotNil(t, second.CreatedByUserID)
	assert.Equal(t, "owner-1", *second.CreatedByUserID)

	// Invalid config rejected before writing.
	_, err = store.UpsertTeamMemberQuotaConfig(ctx, &tables.TableTeamMemberQuota{
		TeamID: "team-a", UserID: "user-2", MaxLimit: 10, ResetDuration: "not-a-duration",
	})
	require.Error(t, err)
}

func TestTeamMemberQuotaConcurrentConfigUpsertConverges(t *testing.T) {
	store := setupRDBTestStore(t)
	// SQLite :memory: is per-connection; pin the pool to one connection so the
	// goroutines share the migrated schema.
	sqlDB, err := store.DB().DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	ctx := context.Background()
	require.NoError(t, migrationAddTeamMemberQuotasTable(ctx, store.DB(), testMigrationLogger))

	const workers = 8
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(limit float64) {
			defer wg.Done()
			_, err := store.UpsertTeamMemberQuotaConfig(ctx, &tables.TableTeamMemberQuota{
				TeamID: "team-a", UserID: "user-1", MaxLimit: limit, ResetDuration: "1d",
			})
			if err != nil {
				errs <- err
			}
		}(float64(10 + i))
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent upsert failed: %v", err)
	}
	rows, err := store.ListTeamMemberQuotasByTeam(ctx, "team-a")
	require.NoError(t, err)
	require.Len(t, rows, 1, "concurrent upserts must converge to one row per (team, user)")
}
