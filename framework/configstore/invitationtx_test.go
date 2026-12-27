package configstore

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/pin-gou/celer-route/framework/configstore/tables"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// seedInvitationTxTest inserts one usable pending invitation and returns it.
func seedInvitationTxTest(t *testing.T, store *RDBConfigStore, token, teamID, email string) *tables.TableInvitation {
	t.Helper()
	now := time.Now().UTC()
	inv := &tables.TableInvitation{
		ID:              uuid.New().String(),
		TeamID:          teamID,
		Email:           email,
		Token:           token,
		RoleInTeam:      tables.TeamMemberRoleMember,
		Status:          tables.InvitationStatusPending,
		CreatedByUserID: "admin",
		ExpiresAt:       now.Add(tables.DefaultInvitationTTL),
		CreatedAt:       now,
		UpdatedAt:       now,
	}
	require.NoError(t, store.CreateInvitation(context.Background(), inv))
	return inv
}

// injectCreateFailureOn registers a GORM callback that aborts any INSERT
// against the named table, simulating the mid-flight DB failure the C-3 fix
// has to survive. Returns a cleanup func so the callback can't leak into
// other tests in the package.
//
// The callback is anchored before gorm:create so the abort happens while the
// enclosing transaction is still open and therefore still rollback-able.
func injectCreateFailureOn(t *testing.T, store *RDBConfigStore, table, callbackName string) func() {
	t.Helper()
	cb := store.DB().Callback().Create()
	require.NoError(t, cb.Before("gorm:create").Register(callbackName, func(tx *gorm.DB) {
		if tx.Statement != nil && tx.Statement.Table == table {
			_ = tx.AddError(errors.New("injected failure on " + table))
		}
	}))
	return func() { _ = cb.Remove(callbackName) }
}

// injectUpdateFailureOn is the UPDATE-side counterpart of
// injectCreateFailureOn, used to fail the final "burn the token" step.
func injectUpdateFailureOn(t *testing.T, store *RDBConfigStore, table, callbackName string) func() {
	t.Helper()
	cb := store.DB().Callback().Update()
	require.NoError(t, cb.Before("gorm:update").Register(callbackName, func(tx *gorm.DB) {
		if tx.Statement != nil && tx.Statement.Table == table {
			_ = tx.AddError(errors.New("injected failure on " + table))
		}
	}))
	return func() { _ = cb.Remove(callbackName) }
}

// TestAcceptInvitationTxHappyPath is the positive control: all three
// mutations land in one commit and the returned copies reflect them.
func TestAcceptInvitationTxHappyPath(t *testing.T) {
	store := newPhase2TestStore(t)
	ctx := context.Background()
	seedInvitationTxTest(t, store, "tok-tx-ok", "team-1", "Alice@Example.com")

	out, err := store.AcceptInvitationTx(ctx, AcceptInvitationInput{
		Token:        "tok-tx-ok",
		PasswordHash: "$2a$10$abcdefghijklmnopqrstuv",
		DisplayName:  "Alice",
		Now:          time.Now().UTC(),
	})
	require.NoError(t, err)
	require.NotNil(t, out)

	assert.Equal(t, tables.UserStatusActive, out.User.Status)
	assert.Equal(t, "alice@example.com", out.User.Email, "email must be normalized")
	assert.Equal(t, "Alice", out.User.DisplayName)
	require.NotNil(t, out.User.PasswordHash)
	assert.Equal(t, tables.TeamMemberStatusActive, out.TeamMember.Status)
	assert.Equal(t, "team-1", out.TeamMember.TeamID)
	assert.Equal(t, tables.InvitationStatusAccepted, out.Invitation.Status)

	// Persisted state matches the returned copies.
	gotUser, err := store.GetUserByEmail(ctx, "alice@example.com")
	require.NoError(t, err)
	require.NotNil(t, gotUser)
	assert.Equal(t, out.User.ID, gotUser.ID)

	gotMember, err := store.GetTeamMembership(ctx, "team-1", out.User.ID)
	require.NoError(t, err)
	require.NotNil(t, gotMember)
	assert.Equal(t, tables.TeamMemberStatusActive, gotMember.Status)
}

// TestAcceptInvitationTxRollsBackOnMembershipFailure is the C-3 regression
// pin at the store layer. It injects a hard failure on the team_members
// INSERT and asserts that the user row written one step earlier is rolled
// back rather than left behind as an orphan.
//
// Pre-fix behaviour this replaces: three independent statements, so the user
// row survived with status=active and a set password while belonging to no
// team, and the invitation stayed pending — a retry then created a second
// membership.
func TestAcceptInvitationTxRollsBackOnMembershipFailure(t *testing.T) {
	store := newPhase2TestStore(t)
	ctx := context.Background()
	seedInvitationTxTest(t, store, "tok-tx-rollback", "team-1", "bob@example.com")

	cleanup := injectCreateFailureOn(t, store, "team_members", "fail_team_members")
	defer cleanup()

	out, err := store.AcceptInvitationTx(ctx, AcceptInvitationInput{
		Token:        "tok-tx-rollback",
		PasswordHash: "$2a$10$abcdefghijklmnopqrstuv",
		DisplayName:  "Bob",
		Now:          time.Now().UTC(),
	})
	require.Error(t, err, "the injected failure must surface to the caller")
	// Assert the SURFACED error is the injected one. Without this the
	// rollback assertions below could pass vacuously — e.g. if the call
	// bailed out earlier for an unrelated schema reason, nothing would have
	// been written and the "rolled back" counts would be zero anyway.
	assert.Contains(t, err.Error(), "injected failure on team_members")
	assert.Nil(t, out)

	// Load-bearing: no orphan user row.
	var userCount int64
	require.NoError(t, store.DB().WithContext(ctx).Model(&tables.TableUser{}).
		Where("email = ?", "bob@example.com").Count(&userCount).Error)
	assert.Zero(t, userCount, "user row must be rolled back when the membership write fails")

	var memberCount int64
	require.NoError(t, store.DB().WithContext(ctx).Model(&tables.TableTeamMember{}).Count(&memberCount).Error)
	assert.Zero(t, memberCount)

	// The invitation must still be pending so the invitee can retry once the
	// underlying DB problem is resolved.
	inv, err := store.GetInvitationByToken(ctx, "tok-tx-rollback")
	require.NoError(t, err)
	require.NotNil(t, inv)
	assert.Equal(t, tables.InvitationStatusPending, inv.Status)
	assert.Nil(t, inv.AcceptedAt)
}

// TestAcceptInvitationTxRollsBackOnInvitationBurnFailure covers the last step
// failing: neither the user nor the membership may survive, otherwise a retry
// duplicates the membership row.
func TestAcceptInvitationTxRollsBackOnInvitationBurnFailure(t *testing.T) {
	store := newPhase2TestStore(t)
	ctx := context.Background()
	seedInvitationTxTest(t, store, "tok-tx-burn", "team-1", "carol@example.com")

	cleanup := injectUpdateFailureOn(t, store, "invitations", "fail_invitations")
	defer cleanup()

	out, err := store.AcceptInvitationTx(ctx, AcceptInvitationInput{
		Token:        "tok-tx-burn",
		PasswordHash: "$2a$10$abcdefghijklmnopqrstuv",
		Now:          time.Now().UTC(),
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "injected failure on invitations")
	assert.Nil(t, out)

	var userCount int64
	require.NoError(t, store.DB().WithContext(ctx).Model(&tables.TableUser{}).Count(&userCount).Error)
	assert.Zero(t, userCount, "user must be rolled back when the token burn fails")

	var memberCount int64
	require.NoError(t, store.DB().WithContext(ctx).Model(&tables.TableTeamMember{}).Count(&memberCount).Error)
	assert.Zero(t, memberCount, "membership must be rolled back when the token burn fails")
}

// TestAcceptInvitationTxSingleUse pins that a spent token cannot be accepted
// twice — the second call returns ErrInvitationNotUsable and creates no
// additional membership row.
func TestAcceptInvitationTxSingleUse(t *testing.T) {
	store := newPhase2TestStore(t)
	ctx := context.Background()
	seedInvitationTxTest(t, store, "tok-tx-once", "team-1", "dave@example.com")

	in := AcceptInvitationInput{
		Token:        "tok-tx-once",
		PasswordHash: "$2a$10$abcdefghijklmnopqrstuv",
		Now:          time.Now().UTC(),
	}
	first, err := store.AcceptInvitationTx(ctx, in)
	require.NoError(t, err)
	require.NotNil(t, first)

	_, err = store.AcceptInvitationTx(ctx, in)
	require.ErrorIs(t, err, ErrInvitationNotUsable, "a spent token must be refused")

	var memberCount int64
	require.NoError(t, store.DB().WithContext(ctx).Model(&tables.TableTeamMember{}).
		Where("user_id = ?", first.User.ID).Count(&memberCount).Error)
	assert.EqualValues(t, 1, memberCount, "double-accept must not create a second membership")
}

// TestAcceptInvitationTxUnknownToken confirms the not-found sentinel so the
// handler can map it to 410 rather than 500.
func TestAcceptInvitationTxUnknownToken(t *testing.T) {
	store := newPhase2TestStore(t)
	ctx := context.Background()

	_, err := store.AcceptInvitationTx(ctx, AcceptInvitationInput{
		Token:        "tok-never-issued",
		PasswordHash: "$2a$10$abcdefghijklmnopqrstuv",
		Now:          time.Now().UTC(),
	})
	require.ErrorIs(t, err, ErrInvitationNotFound)
}

// TestAcceptInvitationTxExpiredToken covers the expiry branch separately from
// the unknown-token branch — same HTTP mapping, different sentinel.
func TestAcceptInvitationTxExpiredToken(t *testing.T) {
	store := newPhase2TestStore(t)
	ctx := context.Background()
	inv := seedInvitationTxTest(t, store, "tok-tx-expired", "team-1", "erin@example.com")

	inv.ExpiresAt = time.Now().UTC().Add(-time.Hour)
	inv.UpdatedAt = time.Now().UTC()
	require.NoError(t, store.UpdateInvitation(ctx, inv))

	_, err := store.AcceptInvitationTx(ctx, AcceptInvitationInput{
		Token:        "tok-tx-expired",
		PasswordHash: "$2a$10$abcdefghijklmnopqrstuv",
		Now:          time.Now().UTC(),
	})
	require.ErrorIs(t, err, ErrInvitationNotUsable)

	var userCount int64
	require.NoError(t, store.DB().WithContext(ctx).Model(&tables.TableUser{}).Count(&userCount).Error)
	assert.Zero(t, userCount, "an expired token must not provision a user")
}

// TestAcceptInvitationTxReactivatesRemovedMember covers the upsert branch: a
// previously-removed member accepting a fresh invitation is promoted back to
// active on the SAME row, not duplicated.
func TestAcceptInvitationTxReactivatesRemovedMember(t *testing.T) {
	store := newPhase2TestStore(t)
	ctx := context.Background()
	now := time.Now().UTC()

	// Pre-existing user + removed membership.
	user := &tables.TableUser{
		ID:          uuid.New().String(),
		Email:       "frank@example.com",
		DisplayName: "Frank",
		Status:      tables.UserStatusPending,
		Role:        tables.UserRoleMember,
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	require.NoError(t, store.CreateUser(ctx, user))
	require.NoError(t, store.CreateTeamMember(ctx, &tables.TableTeamMember{
		ID:         uuid.New().String(),
		TeamID:     "team-1",
		UserID:     user.ID,
		RoleInTeam: tables.TeamMemberRoleMember,
		Status:     tables.TeamMemberStatusRemoved,
		JoinedAt:   now,
		CreatedAt:  now,
		UpdatedAt:  now,
	}))
	seedInvitationTxTest(t, store, "tok-tx-reactivate", "team-1", "frank@example.com")

	out, err := store.AcceptInvitationTx(ctx, AcceptInvitationInput{
		Token:        "tok-tx-reactivate",
		PasswordHash: "$2a$10$abcdefghijklmnopqrstuv",
		Now:          time.Now().UTC(),
	})
	require.NoError(t, err)
	require.NotNil(t, out)

	assert.Equal(t, user.ID, out.User.ID, "must reuse the existing user row, not create a new one")
	assert.Equal(t, tables.UserStatusActive, out.User.Status)
	assert.Equal(t, tables.TeamMemberStatusActive, out.TeamMember.Status)

	var memberCount int64
	require.NoError(t, store.DB().WithContext(ctx).Model(&tables.TableTeamMember{}).
		Where("team_id = ? AND user_id = ?", "team-1", user.ID).Count(&memberCount).Error)
	assert.EqualValues(t, 1, memberCount, "reactivation must not duplicate the membership row")
}

// TestAcceptInvitationTxRejectsEmptyHash guards the invariant that keeps
// bcrypt out of the transaction: the caller must supply a hash.
func TestAcceptInvitationTxRejectsEmptyHash(t *testing.T) {
	store := newPhase2TestStore(t)
	ctx := context.Background()
	seedInvitationTxTest(t, store, "tok-tx-nohash", "team-1", "gina@example.com")

	_, err := store.AcceptInvitationTx(ctx, AcceptInvitationInput{
		Token: "tok-tx-nohash",
		Now:   time.Now().UTC(),
	})
	require.Error(t, err)

	// The invitation must be untouched — validation happens before the tx.
	inv, err := store.GetInvitationByToken(ctx, "tok-tx-nohash")
	require.NoError(t, err)
	require.NotNil(t, inv)
	assert.Equal(t, tables.InvitationStatusPending, inv.Status)
}

// TestAcceptInvitationTxRejectsDisabledUser pins that a disabled account can
// never be silently re-activated by accepting an invitation or reset token:
// the transaction must fail with ErrUserDisabled and leave the user, membership,
// password hash, and invitation untouched.
func TestAcceptInvitationTxRejectsDisabledUser(t *testing.T) {
	store := newPhase2TestStore(t)
	ctx := context.Background()
	now := time.Now().UTC()

	oldHash := "$2a$10$oldoldoldoldoldoldoldoldold"
	user := &tables.TableUser{
		ID:           uuid.New().String(),
		Email:        "disabled@example.com",
		DisplayName:  "Disabled",
		PasswordHash: &oldHash,
		Status:       tables.UserStatusDisabled,
		Role:         tables.UserRoleMember,
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	require.NoError(t, store.CreateUser(ctx, user))
	require.NoError(t, store.CreateTeamMember(ctx, &tables.TableTeamMember{
		ID:         uuid.New().String(),
		TeamID:     "team-1",
		UserID:     user.ID,
		RoleInTeam: tables.TeamMemberRoleMember,
		Status:     tables.TeamMemberStatusRemoved,
		JoinedAt:   now,
		CreatedAt:  now,
		UpdatedAt:  now,
	}))
	seedInvitationTxTest(t, store, "tok-tx-disabled", "team-1", "disabled@example.com")

	out, err := store.AcceptInvitationTx(ctx, AcceptInvitationInput{
		Token:        "tok-tx-disabled",
		PasswordHash: "$2a$10$newnewnewnewnewnewnewnewnew",
		Now:          time.Now().UTC(),
	})
	require.ErrorIs(t, err, ErrUserDisabled)
	assert.Nil(t, out)

	gotUser, err := store.GetUserByID(ctx, user.ID)
	require.NoError(t, err)
	require.NotNil(t, gotUser)
	assert.Equal(t, tables.UserStatusDisabled, gotUser.Status, "disabled status must not be flipped to active")
	require.NotNil(t, gotUser.PasswordHash)
	assert.Equal(t, oldHash, *gotUser.PasswordHash, "password hash must not be rewritten")

	gotMember, err := store.GetTeamMembership(ctx, "team-1", user.ID)
	require.NoError(t, err)
	require.NotNil(t, gotMember)
	assert.Equal(t, tables.TeamMemberStatusRemoved, gotMember.Status, "membership must not be activated")

	inv, err := store.GetInvitationByToken(ctx, "tok-tx-disabled")
	require.NoError(t, err)
	require.NotNil(t, inv)
	assert.Equal(t, tables.InvitationStatusPending, inv.Status, "invitation must not be burned")
	assert.Nil(t, inv.AcceptedAt)
}

// TestAcceptPasswordResetTxRevokesTargetMemberSessions pins the reset-password
// session revocation boundary: accepting a password_reset token removes only
// the target user's member sessions inside the same transaction; admin
// sessions, other users' member sessions, and legacy user_id=NULL member rows
// survive. Team memberships/roles are never touched.
func TestAcceptPasswordResetTxRevokesTargetMemberSessions(t *testing.T) {
	store := newPhase2TestStore(t)
	ctx := context.Background()
	now := time.Now().UTC()

	oldHash := "$2a$10$oldoldoldoldoldoldoldoldold"
	target := &tables.TableUser{
		ID:           uuid.New().String(),
		Email:        "target@example.com",
		DisplayName:  "Target",
		PasswordHash: &oldHash,
		Status:       tables.UserStatusActive,
		Role:         tables.UserRoleAdmin,
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	require.NoError(t, store.CreateUser(ctx, target))
	require.NoError(t, store.CreateTeamMember(ctx, &tables.TableTeamMember{
		ID: uuid.New().String(), TeamID: "team-1", UserID: target.ID,
		RoleInTeam: tables.TeamMemberRoleOwner, Status: tables.TeamMemberStatusActive,
		JoinedAt: now, CreatedAt: now, UpdatedAt: now,
	}))
	inv := &tables.TableInvitation{
		ID: uuid.New().String(), TeamID: "", Email: target.Email,
		Token: "tok-tx-reset", Purpose: tables.InvitationPurposePasswordReset,
		RoleInTeam: "", Status: tables.InvitationStatusPending,
		CreatedByUserID: "admin", ExpiresAt: now.Add(tables.DefaultInvitationTTL),
		CreatedAt: now, UpdatedAt: now,
	}
	require.NoError(t, store.CreateInvitation(ctx, inv))

	u1 := target.ID
	u2 := "user-2"
	seedSession(t, store, "target-member-1", tables.SessionKindMember, sessionStrPtr(u1))
	seedSession(t, store, "target-member-2", tables.SessionKindMember, sessionStrPtr(u1))
	seedSession(t, store, "other-member", tables.SessionKindMember, sessionStrPtr(u2))
	seedSession(t, store, "target-admin", tables.SessionKindAdmin, sessionStrPtr(u1))
	seedSession(t, store, "legacy-member", tables.SessionKindMember, nil)

	out, err := store.AcceptPasswordResetTx(ctx, AcceptPasswordResetInput{
		Token:        "tok-tx-reset",
		PasswordHash: "$2a$10$newnewnewnewnewnewnewnewnew",
		Now:          time.Now().UTC(),
	})
	require.NoError(t, err)
	require.NotNil(t, out)
	require.NotNil(t, out.User.PasswordHash)
	assert.Equal(t, "$2a$10$newnewnewnewnewnewnewnewnew", *out.User.PasswordHash)
	assert.Equal(t, tables.UserRoleAdmin, out.User.Role, "role must be preserved")
	assert.Equal(t, tables.UserStatusActive, out.User.Status)
	assert.Equal(t, tables.InvitationStatusAccepted, out.Invitation.Status)

	gotMember, err := store.GetTeamMembership(ctx, "team-1", target.ID)
	require.NoError(t, err)
	require.NotNil(t, gotMember)
	assert.Equal(t, tables.TeamMemberRoleOwner, gotMember.RoleInTeam, "password reset must not touch team_members")
	assert.Equal(t, tables.TeamMemberStatusActive, gotMember.Status)

	assertSessionNil := func(token string) {
		t.Helper()
		sess, err := store.GetSession(ctx, token)
		require.NoError(t, err)
		assert.Nilf(t, sess, "session %s should have been revoked", token)
	}
	assertSessionPresent := func(token string) {
		t.Helper()
		sess, err := store.GetSession(ctx, token)
		require.NoError(t, err)
		assert.NotNilf(t, sess, "session %s must remain", token)
	}
	assertSessionNil("target-member-1")
	assertSessionNil("target-member-2")
	assertSessionPresent("other-member")
	assertSessionPresent("target-admin")
	assertSessionPresent("legacy-member")
}

func TestAcceptInvitationTxExistingActivePreservesPasswordAndSessions(t *testing.T) {
	store := newPhase2TestStore(t)
	ctx := context.Background()
	now := time.Now().UTC()

	oldHash := "$2a$10$oldoldoldoldoldoldoldoldold"
	target := &tables.TableUser{
		ID: uuid.New().String(), Email: "active@example.com", DisplayName: "Active",
		PasswordHash: &oldHash, Status: tables.UserStatusActive, Role: tables.UserRoleMember,
		CreatedAt: now, UpdatedAt: now,
	}
	require.NoError(t, store.CreateUser(ctx, target))
	seedSession(t, store, "active-member", tables.SessionKindMember, sessionStrPtr(target.ID))
	seedInvitationTxTest(t, store, "tok-active", "team-1", "active@example.com")

	// Unconfirmed attempt or an attempt to set a new password is rejected.
	_, err := store.AcceptInvitationTx(ctx, AcceptInvitationInput{
		Token: "tok-active", PasswordHash: "$2a$10$evilnewnewnewnewnewnewnew",
		Now: now,
	})
	require.ErrorIs(t, err, ErrExistingAccountVerificationRequired)
	_, err = store.AcceptInvitationTx(ctx, AcceptInvitationInput{
		Token: "tok-active", PasswordHash: "", ExistingAccountConfirmed: true, Now: now,
	})
	require.NoError(t, err)

	gotUser, err := store.GetUserByID(ctx, target.ID)
	require.NoError(t, err)
	require.NotNil(t, gotUser)
	require.NotNil(t, gotUser.PasswordHash)
	assert.Equal(t, oldHash, *gotUser.PasswordHash, "active account password must not be overwritten")
	assert.Equal(t, tables.UserStatusActive, gotUser.Status)
	sess, err := store.GetSession(ctx, "active-member")
	require.NoError(t, err)
	assert.NotNil(t, sess, "existing active account session must remain valid")

	gotMember, err := store.GetTeamMembership(ctx, "team-1", target.ID)
	require.NoError(t, err)
	require.NotNil(t, gotMember)
	assert.Equal(t, tables.TeamMemberStatusActive, gotMember.Status)
}

func TestAcceptInvitationTxCancelsPendingJoinRequestAndGuardsLastOwner(t *testing.T) {
	store := newPhase2TestStore(t)
	ctx := context.Background()
	now := time.Now().UTC()

	// Owner user invited to team-1 with role member would demote the sole
	// active owner: the same-transaction guard must reject with ErrLastTeamOwner.
	owner := &tables.TableUser{
		ID: uuid.New().String(), Email: "owner@example.com", DisplayName: "Owner",
		Status: tables.UserStatusActive, Role: tables.UserRoleMember,
		CreatedAt: now, UpdatedAt: now,
	}
	require.NoError(t, store.CreateUser(ctx, owner))
	require.NoError(t, store.CreateTeamMember(ctx, &tables.TableTeamMember{
		ID: uuid.New().String(), TeamID: "team-1", UserID: owner.ID,
		RoleInTeam: tables.TeamMemberRoleOwner, Status: tables.TeamMemberStatusActive,
		JoinedAt: now, CreatedAt: now, UpdatedAt: now,
	}))
	inv := seedInvitationTxTest(t, store, "tok-demote-owner", "team-1", owner.Email)
	inv.RoleInTeam = tables.TeamMemberRoleMember
	require.NoError(t, store.UpdateInvitation(ctx, inv))
	pendingReq := &tables.TableKeyRequest{
		ID: uuid.New().String(), UserID: owner.ID, TeamID: "team-1",
		Kind: tables.KeyRequestKindJoinTeam, Purpose: "please", Status: tables.KeyRequestStatusPending,
		CreatedAt: now, UpdatedAt: now,
	}
	require.NoError(t, store.CreateKeyRequest(ctx, pendingReq))

	_, err := store.AcceptInvitationTx(ctx, AcceptInvitationInput{
		Token: "tok-demote-owner", ExistingAccountConfirmed: true, Now: now,
	})
	require.ErrorIs(t, err, ErrLastTeamOwner)
	// Rollback: membership stays owner, invitation stays pending, join request stays pending.
	gotOwner, _ := store.GetTeamMembership(ctx, "team-1", owner.ID)
	require.NotNil(t, gotOwner)
	assert.Equal(t, tables.TeamMemberRoleOwner, gotOwner.RoleInTeam)
	gotInv, _ := store.GetInvitationByToken(ctx, "tok-demote-owner")
	require.NotNil(t, gotInv)
	assert.Equal(t, tables.InvitationStatusPending, gotInv.Status)
	gotReq, _ := store.GetKeyRequestByID(ctx, pendingReq.ID)
	require.NotNil(t, gotReq)
	assert.Equal(t, tables.KeyRequestStatusPending, gotReq.Status)

	// Now invite a fresh non-member; pending join_team request is cancelled
	// in the same transaction.
	inv2 := seedInvitationTxTest(t, store, "tok-fresh", "team-2", "fresh@example.com")
	_ = inv2
	// Seed a user+join request for team-2? Use an existing pending user so no
	// password hash is needed? Use new email with hash path and pre-create
	// user by email requires knowing generated ID; instead invite existing
	// active user and create pending join request.
	fresh := &tables.TableUser{
		ID: uuid.New().String(), Email: "joiner@example.com", DisplayName: "Joiner",
		Status: tables.UserStatusActive, Role: tables.UserRoleMember,
		CreatedAt: now, UpdatedAt: now,
	}
	require.NoError(t, store.CreateUser(ctx, fresh))
	inv3 := seedInvitationTxTest(t, store, "tok-joiner", "team-2", fresh.Email)
	_ = inv3
	joinReq := &tables.TableKeyRequest{
		ID: uuid.New().String(), UserID: fresh.ID, TeamID: "team-2",
		Kind: tables.KeyRequestKindJoinTeam, Purpose: "join", Status: tables.KeyRequestStatusPending,
		CreatedAt: now, UpdatedAt: now,
	}
	require.NoError(t, store.CreateKeyRequest(ctx, joinReq))
	otherKind := &tables.TableKeyRequest{
		ID: uuid.New().String(), UserID: fresh.ID, TeamID: "team-2",
		Kind: tables.KeyRequestKindAddVK, Purpose: "vk", Status: tables.KeyRequestStatusPending,
		CreatedAt: now, UpdatedAt: now,
	}
	require.NoError(t, store.CreateKeyRequest(ctx, otherKind))

	out, err := store.AcceptInvitationTx(ctx, AcceptInvitationInput{
		Token: "tok-joiner", ExistingAccountConfirmed: true, Now: now,
	})
	require.NoError(t, err)
	require.NotNil(t, out)
	require.Len(t, out.CancelledKeyRequests, 1)
	assert.Equal(t, joinReq.ID, out.CancelledKeyRequests[0].ID)
	cancelled, err := store.GetKeyRequestByID(ctx, joinReq.ID)
	require.NoError(t, err)
	require.NotNil(t, cancelled)
	assert.Equal(t, tables.KeyRequestStatusCancelled, cancelled.Status)
	untouched, err := store.GetKeyRequestByID(ctx, otherKind.ID)
	require.NoError(t, err)
	require.NotNil(t, untouched)
	assert.Equal(t, tables.KeyRequestStatusPending, untouched.Status)
}

// TestDisableUserAndRevokeSessions pins the atomic offboarding operation:
// the status flip to disabled and deletion of the user's member sessions land
// together, while admin/other-user/legacy sessions are untouched.
func TestDisableUserAndRevokeSessions(t *testing.T) {
	store := newPhase2TestStore(t)
	ctx := context.Background()
	now := time.Now().UTC()

	user := &tables.TableUser{
		ID:          uuid.New().String(),
		Email:       "offboard@example.com",
		DisplayName: "Offboard",
		Status:      tables.UserStatusActive,
		Role:        tables.UserRoleMember,
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	require.NoError(t, store.CreateUser(ctx, user))

	seedSession(t, store, "offboard-member", tables.SessionKindMember, sessionStrPtr(user.ID))
	seedSession(t, store, "other-member", tables.SessionKindMember, sessionStrPtr("user-2"))
	seedSession(t, store, "offboard-admin", tables.SessionKindAdmin, sessionStrPtr(user.ID))
	seedSession(t, store, "legacy-member", tables.SessionKindMember, nil)

	user.Status = tables.UserStatusDisabled
	user.UpdatedAt = time.Now().UTC()
	require.NoError(t, store.DisableUserAndRevokeSessions(ctx, user))

	got, err := store.GetUserByID(ctx, user.ID)
	require.NoError(t, err)
	require.NotNil(t, got)
	assert.Equal(t, tables.UserStatusDisabled, got.Status)

	assertSessionGone := func(token string, wantGone bool) {
		t.Helper()
		sess, err := store.GetSession(ctx, token)
		require.NoError(t, err)
		if wantGone {
			assert.Nilf(t, sess, "session %s should have been revoked", token)
		} else {
			assert.NotNilf(t, sess, "session %s must remain", token)
		}
	}
	assertSessionGone("offboard-member", true)
	assertSessionGone("other-member", false)
	assertSessionGone("offboard-admin", false)
	assertSessionGone("legacy-member", false)
}
