package configstore

import (
	"context"
	"errors"
	"testing"
	"time"

	bifrost "github.com/pin-gou/celer-route/core"
	"github.com/pin-gou/celer-route/core/schemas"
	"github.com/pin-gou/celer-route/framework/configstore/tables"
	"github.com/pin-gou/celer-route/framework/encrypt"
	"github.com/pin-gou/celer-route/framework/migrator"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestMigrationAddAdminUsersTableIdempotentAndRollback(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	require.NoError(t, err)
	ctx := context.Background()

	require.NoError(t, migrationAddAdminUsersTable(ctx, db, testMigrationLogger))
	require.True(t, db.Migrator().HasTable(&tables.TableAdminUser{}))
	for _, idx := range []string{
		"idx_admin_users_username_unique",
		"idx_admin_users_role",
		"idx_admin_users_status",
		"idx_admin_users_created_at",
		"idx_admin_users_updated_at",
	} {
		assert.True(t, db.Migrator().HasIndex(&tables.TableAdminUser{}, idx), "index %s should exist", idx)
	}

	// Second run is a no-op and preserves rows.
	require.NoError(t, db.WithContext(ctx).Create(&tables.TableAdminUser{
		ID:           "admin-1",
		Username:     "root",
		PasswordHash: "hash",
		Role:         tables.AdminRolePlatformAdmin,
		Status:       tables.AdminStatusActive,
		CreatedAt:    time.Now().UTC(),
		UpdatedAt:    time.Now().UTC(),
	}).Error)
	require.NoError(t, migrationAddAdminUsersTable(ctx, db, testMigrationLogger))
	var count int64
	require.NoError(t, db.Model(&tables.TableAdminUser{}).Count(&count).Error)
	assert.EqualValues(t, 1, count)

	rb := migrator.New(db, migrator.DefaultOptions, []*migrator.Migration{adminUsersTableMigration(ctx, testMigrationLogger)})
	require.NoError(t, rb.RollbackMigration(adminUsersTableMigration(ctx, testMigrationLogger)))
	assert.False(t, db.Migrator().HasTable(&tables.TableAdminUser{}))
	require.NoError(t, migrationAddAdminUsersTable(ctx, db, testMigrationLogger))
	assert.True(t, db.Migrator().HasTable(&tables.TableAdminUser{}))
}

func newAdminUserTestStore(t *testing.T) *RDBConfigStore {
	t.Helper()
	store := setupRDBTestStore(t)
	require.NoError(t, store.DB().AutoMigrate(&tables.SessionsTable{}))
	return store
}

func mustAdminUser(t *testing.T, store *RDBConfigStore, id, username, role, status string) *tables.TableAdminUser {
	t.Helper()
	u := &tables.TableAdminUser{
		ID:          id,
		Username:    username,
		DisplayName: username,
		Role:        role,
		Status:      status,
	}
	require.NoError(t, u.SetPassword("AdminPass123!"))
	require.NoError(t, store.CreateAdminUser(context.Background(), u))
	return u
}

func TestAdminUserCRUDNormalizesAndDetectsDuplicates(t *testing.T) {
	store := newAdminUserTestStore(t)
	ctx := context.Background()

	u := mustAdminUser(t, store, "a1", "  Admin@Example.COM ", tables.AdminRolePlatformAdmin, tables.AdminStatusActive)
	got, err := store.GetAdminUserByUsername(ctx, "ADMIN@example.com")
	require.NoError(t, err)
	require.NotNil(t, got)
	assert.Equal(t, "admin@example.com", got.Username, "username must be normalized lowercase")
	assert.Equal(t, u.ID, got.ID)

	dup := &tables.TableAdminUser{ID: "a2", Username: "ADMIN@EXAMPLE.COM", PasswordHash: "x", Role: tables.AdminRoleOperator, Status: tables.AdminStatusActive}
	err = store.CreateAdminUser(ctx, dup)
	require.Error(t, err)
	assert.True(t, errors.Is(err, ErrAlreadyExists), "duplicate username must map to ErrAlreadyExists, got %v", err)

	users, total, err := store.ListAdminUsers(ctx, AdminUserQueryParams{Search: "admin", Status: tables.AdminStatusActive})
	require.NoError(t, err)
	assert.EqualValues(t, 1, total)
	require.Len(t, users, 1)

	u.DisplayName = "Root Admin"
	u.Role = tables.AdminRoleOperator
	require.NoError(t, store.UpdateAdminUser(ctx, u))
	got, err = store.GetAdminUserByID(ctx, "a1")
	require.NoError(t, err)
	assert.Equal(t, "Root Admin", got.DisplayName)
	assert.Equal(t, tables.AdminRoleOperator, got.Role)

	missing, err := store.GetAdminUserByID(ctx, "nope")
	require.NoError(t, err)
	assert.Nil(t, missing)
}

func TestAdminUserTOTPSecretEncryptedAtRest(t *testing.T) {
	prevLogger := bifrost.NewDefaultLogger(schemas.LogLevelError)
	prevAllow := encrypt.AllowPlaintextStorage()
	encrypt.Init(testEncryptionKey, prevLogger)
	defer func() {
		encrypt.SetAllowPlaintextStorage(prevAllow)
		encrypt.Init(testEncryptionKey, prevLogger)
	}()

	store := newAdminUserTestStore(t)
	ctx := context.Background()
	u := mustAdminUser(t, store, "totp-1", "totp-admin", tables.AdminRolePlatformAdmin, tables.AdminStatusActive)
	const secret = "JBSWY3DPEHPK3PXP"
	u.TOTPSecret = secret
	u.TOTPEnabled = false
	require.NoError(t, store.UpdateAdminUser(ctx, u))

	var raw string
	require.NoError(t, store.DB().Table("admin_users").Select("totp_secret_encrypted").Where("id = ?", u.ID).Scan(&raw).Error)
	require.NotEmpty(t, raw)
	assert.NotEqual(t, secret, raw, "TOTP secret must be encrypted at rest")
	assert.Contains(t, raw, "")

	loaded, err := store.GetAdminUserByID(ctx, u.ID)
	require.NoError(t, err)
	require.NotNil(t, loaded)
	assert.Equal(t, secret, loaded.TOTPSecret, "AfterFind must decrypt the TOTP secret")
}

func TestAdminUserLastPlatformAdminGuardAndSessionRevocation(t *testing.T) {
	store := newAdminUserTestStore(t)
	ctx := context.Background()
	one := mustAdminUser(t, store, "p1", "p1", tables.AdminRolePlatformAdmin, tables.AdminStatusActive)

	// Seed an admin session for p1.
	now := time.Now().UTC()
	require.NoError(t, store.CreateSession(ctx, &tables.SessionsTable{
		Token: "p1-token", ExpiresAt: now.Add(time.Hour), CreatedAt: now, UpdatedAt: now,
		Kind: tables.SessionKindAdmin, UserID: strPtr("p1"),
	}))

	// Cannot demote/disable/delete the only active platform-admin.
	one.Role = tables.AdminRoleOperator
	err := store.UpdateAdminUserWithPlatformAdminGuard(ctx, one)
	require.ErrorIs(t, err, ErrLastPlatformAdmin)
	one.Role = tables.AdminRolePlatformAdmin
	one.Status = tables.AdminStatusDisabled
	err = store.UpdateAdminUserWithPlatformAdminGuard(ctx, one)
	require.ErrorIs(t, err, ErrLastPlatformAdmin)
	err = store.DeleteAdminUser(ctx, "p1")
	require.ErrorIs(t, err, ErrLastPlatformAdmin)

	// Disabling with another active platform-admin succeeds and revokes sessions.
	two := mustAdminUser(t, store, "p2", "p2", tables.AdminRolePlatformAdmin, tables.AdminStatusActive)
	one.Status = tables.AdminStatusDisabled
	require.NoError(t, store.UpdateAdminUserWithPlatformAdminGuard(ctx, one))
	sess, err := store.GetSession(ctx, "p1-token")
	require.NoError(t, err)
	assert.Nil(t, sess, "disabling admin user must revoke its admin sessions")

	// Now p2 is the last active platform-admin again.
	err = store.DeleteAdminUser(ctx, "p2")
	require.ErrorIs(t, err, ErrLastPlatformAdmin)
	_ = two
}

func TestSessionListDeleteAndRevokeHelpers(t *testing.T) {
	store := newAdminUserTestStore(t)
	ctx := context.Background()
	now := time.Now().UTC()
	seed := func(token, kind string, userID *string) *tables.SessionsTable {
		s := &tables.SessionsTable{
			Token: token, ExpiresAt: now.Add(time.Hour), CreatedAt: now.Add(time.Duration(len(token)) * time.Second), UpdatedAt: now,
			Kind: kind, UserID: userID,
		}
		require.NoError(t, store.CreateSession(ctx, s))
		return s
	}
	seed("admin-u1-a", tables.SessionKindAdmin, strPtr("u1"))
	seed("admin-u1-b", tables.SessionKindAdmin, strPtr("u1"))
	seed("admin-legacy", tables.SessionKindAdmin, nil)
	seed("member-u2", tables.SessionKindMember, strPtr("u2"))

	rows, total, err := store.ListSessions(ctx, SessionsQueryParams{Kind: tables.SessionKindAdmin, UserID: "u1"})
	require.NoError(t, err)
	assert.EqualValues(t, 2, total)
	assert.Len(t, rows, 2)

	rows, total, err = store.ListSessions(ctx, SessionsQueryParams{})
	require.NoError(t, err)
	assert.EqualValues(t, 4, total)
	assert.Len(t, rows, 4)

	byID, err := store.GetSessionByID(ctx, rows[0].ID)
	require.NoError(t, err)
	require.NotNil(t, byID)
	deleted, err := store.DeleteSessionByID(ctx, byID.ID)
	require.NoError(t, err)
	assert.True(t, deleted)
	deleted, err = store.DeleteSessionByID(ctx, byID.ID)
	require.NoError(t, err)
	assert.False(t, deleted)

	// Revoke other sessions for u1, keeping one.
	keepRows, _, err := store.ListSessions(ctx, SessionsQueryParams{Kind: tables.SessionKindAdmin, UserID: "u1"})
	require.NoError(t, err)
	require.NotEmpty(t, keepRows)
	keepID := keepRows[0].ID
	revoked, err := store.RevokeAdminSessionsExcept(ctx, strPtr("u1"), keepID)
	require.NoError(t, err)
	assert.EqualValues(t, len(keepRows)-1, revoked)
	remain, _, err := store.ListSessions(ctx, SessionsQueryParams{Kind: tables.SessionKindAdmin, UserID: "u1"})
	require.NoError(t, err)
	assert.Len(t, remain, 1)
	assert.Equal(t, keepID, remain[0].ID)
	// Member session untouched.
	_, total, err = store.ListSessions(ctx, SessionsQueryParams{Kind: tables.SessionKindMember})
	require.NoError(t, err)
	assert.EqualValues(t, 1, total)
	// Legacy admin revoke (nil owner) deletes only user_id IS NULL admin rows.
	seed("admin-legacy-2", tables.SessionKindAdmin, nil)
	revoked, err = store.RevokeAdminSessionsExcept(ctx, nil, 0)
	require.NoError(t, err)
	assert.EqualValues(t, 1, revoked)
}

var _ = bifrost.NewDefaultLogger
