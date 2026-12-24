package configstore

import (
	"context"
	"testing"
	"time"

	"github.com/pin-gou/celer-route/core/schemas"
	"github.com/pin-gou/celer-route/framework/configstore/tables"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// TestUpdateTeamMemberRoleAndStatus pins the two targeted column updates the
// member-management handlers rely on. They bypass BeforeSave, so this test also
// documents the resulting contract: only the requested column changes, the row
// survives status='removed', and a missing pair reports ErrNotFound.
func TestUpdateTeamMemberRoleAndStatus(t *testing.T) {
	store := newPhase2TestStore(t)
	ctx := context.Background()
	now := time.Now().UTC()
	require.NoError(t, store.CreateTeamMember(ctx, &tables.TableTeamMember{
		ID:         "m-1",
		TeamID:     "team-1",
		UserID:     "user-1",
		RoleInTeam: tables.TeamMemberRoleMember,
		Status:     tables.TeamMemberStatusActive,
		JoinedAt:   now,
		CreatedAt:  now,
		UpdatedAt:  now,
	}))

	require.NoError(t, store.UpdateTeamMemberRole(ctx, "team-1", "user-1", tables.TeamMemberRoleAdmin))
	got, err := store.GetTeamMembership(ctx, "team-1", "user-1")
	require.NoError(t, err)
	require.NotNil(t, got)
	assert.Equal(t, tables.TeamMemberRoleAdmin, got.RoleInTeam)
	assert.Equal(t, tables.TeamMemberStatusActive, got.Status, "role update must not touch status")

	require.NoError(t, store.UpdateTeamMemberStatus(ctx, "team-1", "user-1", tables.TeamMemberStatusRemoved))
	got, err = store.GetTeamMembership(ctx, "team-1", "user-1")
	require.NoError(t, err)
	require.NotNil(t, got, "offboarding is a soft delete; the row must survive")
	assert.Equal(t, tables.TeamMemberStatusRemoved, got.Status)
	assert.Equal(t, tables.TeamMemberRoleAdmin, got.RoleInTeam, "status update must not touch role")

	var count int64
	require.NoError(t, store.DB().WithContext(ctx).Model(&tables.TableTeamMember{}).Count(&count).Error)
	assert.EqualValues(t, 1, count)

	assert.ErrorIs(t, store.UpdateTeamMemberRole(ctx, "team-1", "ghost", tables.TeamMemberRoleMember), ErrNotFound)
	assert.ErrorIs(t, store.UpdateTeamMemberStatus(ctx, "team-1", "ghost", tables.TeamMemberStatusRemoved), ErrNotFound)
}

// TestCountActiveTeamOwners pins that the last-owner guard's query counts only
// active owner memberships: invited/removed owners and admins/members do not
// keep a team from tripping the guard.
func TestCountActiveTeamOwners(t *testing.T) {
	store := newPhase2TestStore(t)
	ctx := context.Background()
	now := time.Now().UTC()
	seed := func(id, teamID, userID, role, status string) {
		t.Helper()
		require.NoError(t, store.CreateTeamMember(ctx, &tables.TableTeamMember{
			ID: id, TeamID: teamID, UserID: userID, RoleInTeam: role, Status: status,
			JoinedAt: now, CreatedAt: now, UpdatedAt: now,
		}))
	}
	seed("m-owner-active", "team-1", "u-owner-1", tables.TeamMemberRoleOwner, tables.TeamMemberStatusActive)
	seed("m-owner-invited", "team-1", "u-owner-2", tables.TeamMemberRoleOwner, tables.TeamMemberStatusInvited)
	seed("m-owner-removed", "team-1", "u-owner-3", tables.TeamMemberRoleOwner, tables.TeamMemberStatusRemoved)
	seed("m-admin-active", "team-1", "u-admin", tables.TeamMemberRoleAdmin, tables.TeamMemberStatusActive)
	seed("m-member-active", "team-1", "u-member", tables.TeamMemberRoleMember, tables.TeamMemberStatusActive)
	seed("m-owner-other-team", "team-2", "u-owner-1", tables.TeamMemberRoleOwner, tables.TeamMemberStatusActive)

	count, err := store.CountActiveTeamOwners(ctx, "team-1")
	require.NoError(t, err)
	assert.EqualValues(t, 1, count)

	// Inside a transaction the same helper must use the supplied tx.
	require.NoError(t, store.ExecuteTransaction(ctx, func(tx *gorm.DB) error {
		n, err := store.CountActiveTeamOwners(ctx, "team-1", tx)
		require.NoError(t, err)
		assert.EqualValues(t, 1, n)
		return nil
	}))
}

// TestDeactivateTeamMemberScopedVirtualKeys locks the offboarding side effect's
// scope: only VKs owned by the member AND governed by the leaving team are
// disabled. Other teams' keys for the same member and the team's own shared
// keys stay active.
func TestDeactivateTeamMemberScopedVirtualKeys(t *testing.T) {
	store := newPhase2TestStore(t)
	ctx := context.Background()

	active := func(b bool) *bool { return &b }
	seed := func(vk *tables.TableVirtualKey) {
		t.Helper()
		vk.IsActive = active(true)
		require.NoError(t, store.CreateVirtualKey(ctx, vk))
	}
	seed(&tables.TableVirtualKey{
		ID: "vk-a", Name: "vk-a", Value: *schemas.NewSecretVar("bfvk-a"),
		UserID: schemas.Ptr("user-1"), ScopeTeamID: schemas.Ptr("team-1"),
	})
	seed(&tables.TableVirtualKey{
		ID: "vk-b", Name: "vk-b", Value: *schemas.NewSecretVar("bfvk-b"),
		UserID: schemas.Ptr("user-1"), ScopeTeamID: schemas.Ptr("team-1"),
	})
	seed(&tables.TableVirtualKey{
		ID: "vk-other-team", Name: "vk-other-team", Value: *schemas.NewSecretVar("bfvk-c"),
		UserID: schemas.Ptr("user-1"), ScopeTeamID: schemas.Ptr("team-2"),
	})
	seed(&tables.TableVirtualKey{
		ID: "vk-team-owned", Name: "vk-team-owned", Value: *schemas.NewSecretVar("bfvk-d"),
		TeamID: schemas.Ptr("team-1"),
	})
	seed(&tables.TableVirtualKey{
		ID: "vk-other-member", Name: "vk-other-member", Value: *schemas.NewSecretVar("bfvk-e"),
		UserID: schemas.Ptr("user-2"), ScopeTeamID: schemas.Ptr("team-1"),
	})

	ids, err := store.DeactivateTeamMemberScopedVirtualKeys(ctx, "team-1", "user-1")
	require.NoError(t, err)
	assert.Equal(t, []string{"vk-a", "vk-b"}, ids, "returned ids must be sorted and scoped")

	expectActive := map[string]bool{
		"vk-a": false, "vk-b": false,
		"vk-other-team": true, "vk-team-owned": true, "vk-other-member": true,
	}
	for id, wantActive := range expectActive {
		vk, err := store.GetVirtualKey(ctx, id)
		require.NoError(t, err)
		require.NotNil(t, vk)
		assert.Equal(t, wantActive, vk.IsActiveValue(), "unexpected is_active for %s", id)
	}

	// Idempotent: a second pass returns the same ids and leaves the flags false.
	ids, err = store.DeactivateTeamMemberScopedVirtualKeys(ctx, "team-1", "user-1")
	require.NoError(t, err)
	assert.Equal(t, []string{"vk-a", "vk-b"}, ids)

	// No matching keys is an empty, non-nil result rather than an error.
	ids, err = store.DeactivateTeamMemberScopedVirtualKeys(ctx, "team-absent", "user-1")
	require.NoError(t, err)
	assert.Empty(t, ids)
}

// TestRestoreTeamMemberForJoin pins the in-place rejoin restore: the historical
// removed row survives (same id, count unchanged) and is rewritten to
// status=active, role=member, joined_at=the supplied approval time and a fresh
// updated_at. A missing pair returns ErrNotFound, and the tx form participates
// in a caller-owned transaction.
func TestRestoreTeamMemberForJoin(t *testing.T) {
	store := newPhase2TestStore(t)
	ctx := context.Background()
	old := time.Now().UTC().Add(-72 * time.Hour)
	require.NoError(t, store.CreateTeamMember(ctx, &tables.TableTeamMember{
		ID:         "m-hist",
		TeamID:     "team-1",
		UserID:     "user-1",
		RoleInTeam: tables.TeamMemberRoleOwner,
		Status:     tables.TeamMemberStatusRemoved,
		JoinedAt:   old,
		CreatedAt:  old,
		UpdatedAt:  old,
	}))

	now := time.Now().UTC()
	require.NoError(t, store.RestoreTeamMemberForJoin(ctx, "team-1", "user-1", now))
	got, err := store.GetTeamMembership(ctx, "team-1", "user-1")
	require.NoError(t, err)
	require.NotNil(t, got)
	assert.Equal(t, "m-hist", got.ID, "restore must update the historical row in place")
	assert.Equal(t, tables.TeamMemberStatusActive, got.Status)
	assert.Equal(t, tables.TeamMemberRoleMember, got.RoleInTeam, "rejoin role is fixed to member")
	assert.WithinDuration(t, now, got.JoinedAt, time.Second)
	assert.True(t, got.UpdatedAt.After(old), "updated_at must be bumped")

	var count int64
	require.NoError(t, store.DB().WithContext(ctx).Model(&tables.TableTeamMember{}).Count(&count).Error)
	assert.EqualValues(t, 1, count, "restore must not create a second row")

	assert.ErrorIs(t, store.RestoreTeamMemberForJoin(ctx, "team-1", "ghost", now), ErrNotFound)

	require.NoError(t, store.ExecuteTransaction(ctx, func(tx *gorm.DB) error {
		return store.RestoreTeamMemberForJoin(ctx, "team-1", "user-1", now, tx)
	}))
}

// TestJoinTeamRestoreAndKeyRequestUpdateTxIsAtomic pins the approval
// transaction contract: restoring the membership and flipping key_requests to
// approved share one transaction, so a failure rolls both back and a commit
// persists both.
func TestJoinTeamRestoreAndKeyRequestUpdateTxIsAtomic(t *testing.T) {
	store := newPhase2TestStore(t)
	ctx := context.Background()
	now := time.Now().UTC()
	require.NoError(t, store.CreateTeamMember(ctx, &tables.TableTeamMember{
		ID: "m-1", TeamID: "team-1", UserID: "user-1",
		RoleInTeam: tables.TeamMemberRoleMember, Status: tables.TeamMemberStatusRemoved,
		JoinedAt: now.Add(-time.Hour), CreatedAt: now.Add(-time.Hour), UpdatedAt: now.Add(-time.Hour),
	}))
	req := &tables.TableKeyRequest{
		ID: "kr-1", UserID: "user-1", TeamID: "team-1",
		Kind: tables.KeyRequestKindJoinTeam, Purpose: "rejoin",
		Status: tables.KeyRequestStatusPending, CreatedAt: now, UpdatedAt: now,
	}
	require.NoError(t, store.CreateKeyRequest(ctx, req))

	err := store.ExecuteTransaction(ctx, func(tx *gorm.DB) error {
		if err := store.RestoreTeamMemberForJoin(ctx, "team-1", "user-1", now, tx); err != nil {
			return err
		}
		req.MarkApproved("admin", "", now)
		if err := store.UpdateKeyRequest(ctx, req, tx); err != nil {
			return err
		}
		return assert.AnError
	})
	require.ErrorIs(t, err, assert.AnError)
	member, err := store.GetTeamMembership(ctx, "team-1", "user-1")
	require.NoError(t, err)
	require.NotNil(t, member)
	assert.Equal(t, tables.TeamMemberStatusRemoved, member.Status, "restore must roll back with the transaction")
	gotReq, err := store.GetKeyRequestByID(ctx, "kr-1")
	require.NoError(t, err)
	require.NotNil(t, gotReq)
	assert.Equal(t, tables.KeyRequestStatusPending, gotReq.Status, "key request update must roll back with the transaction")

	require.NoError(t, store.ExecuteTransaction(ctx, func(tx *gorm.DB) error {
		if err := store.RestoreTeamMemberForJoin(ctx, "team-1", "user-1", now, tx); err != nil {
			return err
		}
		req.MarkApproved("admin", "", now)
		return store.UpdateKeyRequest(ctx, req, tx)
	}))
	member, err = store.GetTeamMembership(ctx, "team-1", "user-1")
	require.NoError(t, err)
	assert.Equal(t, tables.TeamMemberStatusActive, member.Status)
	gotReq, err = store.GetKeyRequestByID(ctx, "kr-1")
	require.NoError(t, err)
	assert.Equal(t, tables.KeyRequestStatusApproved, gotReq.Status)
}

// TestRemoveTeamMemberTxIsAtomic pins the handler's transaction strategy: the
// status flip and the key deactivation commit together or not at all. A failure
// injected after the status update must leave the membership active.
func TestRemoveTeamMemberTxIsAtomic(t *testing.T) {
	store := newPhase2TestStore(t)
	ctx := context.Background()
	now := time.Now().UTC()
	require.NoError(t, store.CreateTeamMember(ctx, &tables.TableTeamMember{
		ID: "m-1", TeamID: "team-1", UserID: "user-1",
		RoleInTeam: tables.TeamMemberRoleMember, Status: tables.TeamMemberStatusActive,
		JoinedAt: now, CreatedAt: now, UpdatedAt: now,
	}))
	require.NoError(t, store.CreateVirtualKey(ctx, &tables.TableVirtualKey{
		ID: "vk-a", Name: "vk-a", Value: *schemas.NewSecretVar("bfvk-a"),
		UserID: schemas.Ptr("user-1"), ScopeTeamID: schemas.Ptr("team-1"), IsActive: schemas.Ptr(true),
	}))

	err := store.ExecuteTransaction(ctx, func(tx *gorm.DB) error {
		if err := store.UpdateTeamMemberStatus(ctx, "team-1", "user-1", tables.TeamMemberStatusRemoved, tx); err != nil {
			return err
		}
		if _, err := store.DeactivateTeamMemberScopedVirtualKeys(ctx, "team-1", "user-1", tx); err != nil {
			return err
		}
		return assert.AnError
	})
	require.ErrorIs(t, err, assert.AnError)

	member, err := store.GetTeamMembership(ctx, "team-1", "user-1")
	require.NoError(t, err)
	require.NotNil(t, member)
	assert.Equal(t, tables.TeamMemberStatusActive, member.Status, "status flip must roll back with the transaction")

	vk, err := store.GetVirtualKey(ctx, "vk-a")
	require.NoError(t, err)
	require.NotNil(t, vk)
	assert.True(t, vk.IsActiveValue(), "key deactivation must roll back with the transaction")
}
