package configstore

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/pin-gou/celer-route/framework/configstore/tables"
	"github.com/pin-gou/celer-route/framework/migrator"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestMigrationAddInvitationPurposeColumnDefaultIdempotentRollback(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	require.NoError(t, err)
	ctx := context.Background()

	require.NoError(t, db.AutoMigrate(&tables.TableInvitation{}))
	require.NoError(t, db.Migrator().DropColumn(&tables.TableInvitation{}, "purpose"))
	now := time.Now().UTC()
	require.NoError(t, db.Exec(`INSERT INTO invitations
		(id, team_id, email, token, role_in_team, status, created_by_user_id, expires_at, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		"legacy-inv", "team-1", "legacy@example.com", "tok-legacy", "member", "pending", "admin", now.Add(time.Hour), now, now).Error)

	require.NoError(t, migrationAddInvitationPurposeColumn(ctx, db, testMigrationLogger))
	assert.True(t, db.Migrator().HasColumn(&tables.TableInvitation{}, "purpose"))
	var got tables.TableInvitation
	require.NoError(t, db.Where("id = ?", "legacy-inv").First(&got).Error)
	assert.Equal(t, tables.InvitationPurposeTeamInvite, got.Purpose, "legacy rows must default to team_invite")

	// Idempotent re-run keeps rows intact.
	require.NoError(t, migrationAddInvitationPurposeColumn(ctx, db, testMigrationLogger))
	var count int64
	require.NoError(t, db.Model(&tables.TableInvitation{}).Count(&count).Error)
	assert.Equal(t, int64(1), count)

	// Rollback drops only the additive column; user rows survive and re-apply works.
	rb := migrator.New(db, migrator.DefaultOptions, []*migrator.Migration{invitationPurposeColumnMigration(ctx, testMigrationLogger)})
	require.NoError(t, rb.RollbackMigration(invitationPurposeColumnMigration(ctx, testMigrationLogger)))
	assert.False(t, db.Migrator().HasColumn(&tables.TableInvitation{}, "purpose"))
	require.NoError(t, db.Table("invitations").Count(&count).Error)
	assert.Equal(t, int64(1), count)

	require.NoError(t, migrationAddInvitationPurposeColumn(ctx, db, testMigrationLogger))
	assert.True(t, db.Migrator().HasColumn(&tables.TableInvitation{}, "purpose"))
}

func TestCreateInvitationSupersedesPendingSameTeamEmail(t *testing.T) {
	store := newPhase2TestStore(t)
	ctx := context.Background()
	now := time.Now().UTC()

	mkInv := func(team, email, role string) *tables.TableInvitation {
		return &tables.TableInvitation{
			ID: uuid.NewString(), TeamID: team, Email: email, Token: uuid.NewString(),
			Purpose: tables.InvitationPurposeTeamInvite, RoleInTeam: role,
			Status: tables.InvitationStatusPending, CreatedByUserID: "admin",
			ExpiresAt: now.Add(tables.DefaultInvitationTTL), CreatedAt: now, UpdatedAt: now,
		}
	}
	first := mkInv("team-1", "same@example.com", tables.TeamMemberRoleMember)
	require.NoError(t, store.CreateInvitation(ctx, first))
	otherEmail := mkInv("team-1", "other@example.com", tables.TeamMemberRoleMember)
	require.NoError(t, store.CreateInvitation(ctx, otherEmail))
	otherTeam := mkInv("team-2", "same@example.com", tables.TeamMemberRoleMember)
	require.NoError(t, store.CreateInvitation(ctx, otherTeam))

	second := mkInv("team-1", "SAME@example.com", tables.TeamMemberRoleAdmin)
	require.NoError(t, store.CreateInvitation(ctx, second))

	gotFirst, err := store.GetInvitationByID(ctx, first.ID)
	require.NoError(t, err)
	require.NotNil(t, gotFirst)
	assert.Equal(t, tables.InvitationStatusRevoked, gotFirst.Status, "older pending invite must be revoked")
	gotSecond, err := store.GetInvitationByID(ctx, second.ID)
	require.NoError(t, err)
	require.NotNil(t, gotSecond)
	assert.Equal(t, tables.InvitationStatusPending, gotSecond.Status)

	gotOther, _ := store.GetInvitationByID(ctx, otherEmail.ID)
	assert.Equal(t, tables.InvitationStatusPending, gotOther.Status)
	gotOtherTeam, _ := store.GetInvitationByID(ctx, otherTeam.ID)
	assert.Equal(t, tables.InvitationStatusPending, gotOtherTeam.Status)

	// A password-reset token for the same email never revokes a team invite.
	reset := &tables.TableInvitation{
		ID: uuid.NewString(), TeamID: "", Email: "same@example.com", Token: uuid.NewString(),
		Purpose: tables.InvitationPurposePasswordReset, RoleInTeam: "",
		Status: tables.InvitationStatusPending, CreatedByUserID: "admin",
		ExpiresAt: now.Add(tables.DefaultInvitationTTL), CreatedAt: now, UpdatedAt: now,
	}
	require.NoError(t, store.CreateInvitation(ctx, reset))
	gotSecond, _ = store.GetInvitationByID(ctx, second.ID)
	assert.Equal(t, tables.InvitationStatusPending, gotSecond.Status)
}

func TestListInvitationsEffectiveStatusAndFilters(t *testing.T) {
	store := newPhase2TestStore(t)
	ctx := context.Background()
	now := time.Now().UTC()

	mk := func(email, status string, expires time.Time) *tables.TableInvitation {
		inv := &tables.TableInvitation{
			ID: uuid.NewString(), TeamID: "team-9", Email: email, Token: uuid.NewString(),
			Purpose: tables.InvitationPurposeTeamInvite, RoleInTeam: tables.TeamMemberRoleMember,
			Status: status, CreatedByUserID: "admin", ExpiresAt: expires,
			CreatedAt: now, UpdatedAt: now,
		}
		require.NoError(t, store.CreateInvitation(ctx, inv))
		return inv
	}
	futurePending := mk("future@example.com", tables.InvitationStatusPending, now.Add(time.Hour))
	pastPending := mk("past@example.com", tables.InvitationStatusPending, now.Add(-time.Hour))
	persistedExpired := mk("expired@example.com", tables.InvitationStatusExpired, now.Add(-2*time.Hour))
	accepted := mk("accepted@example.com", tables.InvitationStatusAccepted, now.Add(time.Hour))

	pendingRows, pendingTotal, err := store.ListInvitations(ctx, "team-9", tables.InvitationStatusPending, 50, 0)
	require.NoError(t, err)
	assert.EqualValues(t, 1, pendingTotal, "pending filter must exclude past-expiry rows")
	require.Len(t, pendingRows, 1)
	assert.Equal(t, futurePending.ID, pendingRows[0].ID)

	expiredRows, expiredTotal, err := store.ListInvitations(ctx, "team-9", tables.InvitationStatusExpired, 50, 0)
	require.NoError(t, err)
	assert.EqualValues(t, 2, expiredTotal, "expired filter must include pending-past-expiry and stored expired")
	expiredIDs := map[string]bool{}
	for _, row := range expiredRows {
		expiredIDs[row.ID] = true
		assert.Equal(t, tables.InvitationStatusExpired, row.Status)
	}
	assert.True(t, expiredIDs[pastPending.ID])
	assert.True(t, expiredIDs[persistedExpired.ID])

	allRows, allTotal, err := store.ListInvitations(ctx, "team-9", "", 50, 0)
	require.NoError(t, err)
	assert.EqualValues(t, 4, allTotal)
	statusByID := map[string]string{}
	for _, row := range allRows {
		statusByID[row.ID] = row.Status
	}
	assert.Equal(t, tables.InvitationStatusExpired, statusByID[pastPending.ID], "past pending is surfaced as expired")
	assert.Equal(t, tables.InvitationStatusPending, statusByID[futurePending.ID])
	assert.Equal(t, tables.InvitationStatusAccepted, statusByID[accepted.ID])
}

func TestPasswordResetTxDisjointFromTeamMembership(t *testing.T) {
	store := newPhase2TestStore(t)
	ctx := context.Background()
	now := time.Now().UTC()
	oldHash := "$2a$10$oldoldoldoldoldoldoldoldold"
	user := &tables.TableUser{
		ID: uuid.NewString(), Email: "orphan@example.com", DisplayName: "Orphan",
		PasswordHash: &oldHash, Status: tables.UserStatusActive, Role: tables.UserRoleAdmin,
		CreatedAt: now, UpdatedAt: now,
	}
	require.NoError(t, store.CreateUser(ctx, user))
	seedSession(t, store, "orphan-member", tables.SessionKindMember, sessionStrPtr(user.ID))
	seedSession(t, store, "orphan-admin", tables.SessionKindAdmin, sessionStrPtr(user.ID))

	resetInv := &tables.TableInvitation{
		ID: uuid.NewString(), TeamID: "", Email: user.Email, Token: "tok-reset-orphan",
		Purpose: tables.InvitationPurposePasswordReset, RoleInTeam: "",
		Status: tables.InvitationStatusPending, CreatedByUserID: "admin",
		ExpiresAt: now.Add(tables.DefaultInvitationTTL), CreatedAt: now, UpdatedAt: now,
	}
	require.NoError(t, store.CreateInvitation(ctx, resetInv))

	// Reset token cannot be used on the team-invite path.
	_, err := store.AcceptInvitationTx(ctx, AcceptInvitationInput{Token: "tok-reset-orphan", PasswordHash: "$2a$10$new", Now: now})
	require.ErrorIs(t, err, ErrInvitationNotUsable)

	// Orphan user (no team membership) can accept a reset token.
	out, err := store.AcceptPasswordResetTx(ctx, AcceptPasswordResetInput{Token: "tok-reset-orphan", PasswordHash: "$2a$10$newnewnew", Now: now})
	require.NoError(t, err)
	require.NotNil(t, out)
	assert.Equal(t, tables.UserStatusActive, out.User.Status)
	assert.Equal(t, tables.UserRoleAdmin, out.User.Role)
	require.NotNil(t, out.User.PasswordHash)
	assert.Equal(t, "$2a$10$newnewnew", *out.User.PasswordHash)
	var memberCount int64
	require.NoError(t, store.DB().Model(&tables.TableTeamMember{}).Where("user_id = ?", user.ID).Count(&memberCount).Error)
	assert.Zero(t, memberCount, "password reset must never create/touch team_members")

	memberSess, _ := store.GetSession(ctx, "orphan-member")
	assert.Nil(t, memberSess, "member session must be revoked on password reset")
	adminSess, _ := store.GetSession(ctx, "orphan-admin")
	assert.NotNil(t, adminSess, "admin session must remain")

	// Team invite token cannot be used on the password-reset path.
	seedInvitationTxTest(t, store, "tok-team-only", "team-1", "teamonly@example.com")
	_, err = store.AcceptPasswordResetTx(ctx, AcceptPasswordResetInput{Token: "tok-team-only", PasswordHash: "$2a$10$new", Now: now})
	require.ErrorIs(t, err, ErrInvitationNotUsable)
}

func TestPasswordResetPendingAndDisabledSemantics(t *testing.T) {
	store := newPhase2TestStore(t)
	ctx := context.Background()
	now := time.Now().UTC()

	mkReset := func(email, token string) {
		require.NoError(t, store.CreateInvitation(ctx, &tables.TableInvitation{
			ID: uuid.NewString(), TeamID: "", Email: email, Token: token,
			Purpose: tables.InvitationPurposePasswordReset, RoleInTeam: "",
			Status: tables.InvitationStatusPending, ExpiresAt: now.Add(tables.DefaultInvitationTTL),
			CreatedAt: now, UpdatedAt: now,
		}))
	}

	pendingUser := &tables.TableUser{
		ID: uuid.NewString(), Email: "pending@example.com", DisplayName: "Pending",
		Status: tables.UserStatusPending, Role: tables.UserRoleMember, CreatedAt: now, UpdatedAt: now,
	}
	require.NoError(t, store.CreateUser(ctx, pendingUser))
	mkReset(pendingUser.Email, "tok-reset-pending")
	out, err := store.AcceptPasswordResetTx(ctx, AcceptPasswordResetInput{Token: "tok-reset-pending", PasswordHash: "$2a$10$pendingnew", Now: now})
	require.NoError(t, err)
	assert.Equal(t, tables.UserStatusActive, out.User.Status)

	disabledHash := "$2a$10$disabledhash"
	disabledUser := &tables.TableUser{
		ID: uuid.NewString(), Email: "disabled@example.com", DisplayName: "Disabled",
		PasswordHash: &disabledHash, Status: tables.UserStatusDisabled, Role: tables.UserRoleMember,
		CreatedAt: now, UpdatedAt: now,
	}
	require.NoError(t, store.CreateUser(ctx, disabledUser))
	mkReset(disabledUser.Email, "tok-reset-disabled")
	_, err = store.AcceptPasswordResetTx(ctx, AcceptPasswordResetInput{Token: "tok-reset-disabled", PasswordHash: "$2a$10$wouldoverwrite", Now: now})
	require.ErrorIs(t, err, ErrUserDisabled)
	got, _ := store.GetUserByID(ctx, disabledUser.ID)
	require.NotNil(t, got)
	require.NotNil(t, got.PasswordHash)
	assert.Equal(t, disabledHash, *got.PasswordHash)
	assert.Equal(t, tables.UserStatusDisabled, got.Status)
	inv, _ := store.GetInvitationByToken(ctx, "tok-reset-disabled")
	require.NotNil(t, inv)
	assert.Equal(t, tables.InvitationStatusPending, inv.Status)
}

func TestDeclinePasswordResetPurposeBoundary(t *testing.T) {
	store := newPhase2TestStore(t)
	ctx := context.Background()
	now := time.Now().UTC()
	require.NoError(t, store.CreateInvitation(ctx, &tables.TableInvitation{
		ID: uuid.NewString(), TeamID: "", Email: "reset@example.com", Token: "tok-reset-decline",
		Purpose: tables.InvitationPurposePasswordReset, RoleInTeam: "",
		Status: tables.InvitationStatusPending, ExpiresAt: now.Add(tables.DefaultInvitationTTL),
		CreatedAt: now, UpdatedAt: now,
	}))
	declined, err := store.DeclinePasswordReset(ctx, "tok-reset-decline", now)
	require.NoError(t, err)
	assert.Equal(t, tables.InvitationStatusDeclined, declined.Status)

	seedInvitationTxTest(t, store, "tok-team-decline", "team-1", "teamdecline@example.com")
	_, err = store.DeclinePasswordReset(ctx, "tok-team-decline", now)
	require.ErrorIs(t, err, ErrInvitationNotUsable)
	// Team invite must remain usable after a wrong-purpose decline attempt.
	teamInv, _ := store.GetInvitationByToken(ctx, "tok-team-decline")
	require.NotNil(t, teamInv)
	assert.Equal(t, tables.InvitationStatusPending, teamInv.Status)
}

func TestCreateKeyRequestRejectsDuplicatePendingJoin(t *testing.T) {
	store := newPhase2TestStore(t)
	ctx := context.Background()
	now := time.Now().UTC()
	req := &tables.TableKeyRequest{
		ID: uuid.NewString(), UserID: "user-1", TeamID: "team-1",
		Kind: tables.KeyRequestKindJoinTeam, Purpose: "join", Status: tables.KeyRequestStatusPending,
		CreatedAt: now, UpdatedAt: now,
	}
	require.NoError(t, store.CreateKeyRequest(ctx, req))
	dup := &tables.TableKeyRequest{
		ID: uuid.NewString(), UserID: "user-1", TeamID: "team-1",
		Kind: tables.KeyRequestKindJoinTeam, Purpose: "join again", Status: tables.KeyRequestStatusPending,
		CreatedAt: now, UpdatedAt: now,
	}
	require.ErrorIs(t, store.CreateKeyRequest(ctx, dup), ErrPendingJoinRequestExists)

	otherTeam := &tables.TableKeyRequest{
		ID: uuid.NewString(), UserID: "user-1", TeamID: "team-2",
		Kind: tables.KeyRequestKindJoinTeam, Purpose: "join other", Status: tables.KeyRequestStatusPending,
		CreatedAt: now, UpdatedAt: now,
	}
	require.NoError(t, store.CreateKeyRequest(ctx, otherTeam))
}
