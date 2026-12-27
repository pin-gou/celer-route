package configstore

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/pin-gou/celer-route/framework/configstore/tables"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func seedJ3Invitation(t *testing.T, store *RDBConfigStore, teamID, email, purpose, status string, expires, created time.Time) *tables.TableInvitation {
	t.Helper()
	role := tables.TeamMemberRoleMember
	if purpose == tables.InvitationPurposePasswordReset {
		role = ""
	}
	inv := &tables.TableInvitation{
		ID: uuid.NewString(), TeamID: teamID, Email: email, Token: "SENTINEL-TOKEN-" + uuid.NewString(),
		Purpose: purpose, RoleInTeam: role, Status: status, CreatedByUserID: "creator",
		ExpiresAt: expires, CreatedAt: created, UpdatedAt: created,
	}
	require.NoError(t, store.CreateInvitation(context.Background(), inv))
	return inv
}

func TestListExpiringTeamInvitationsWindowPurposeStatusAndKeyset(t *testing.T) {
	store := newPhase2TestStore(t)
	ctx := context.Background()
	now := time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)
	cutoff := now.Add(48 * time.Hour)
	base := now.Add(-time.Hour)

	inside1 := seedJ3Invitation(t, store, "team-1", "in1@example.com", tables.InvitationPurposeTeamInvite, tables.InvitationStatusPending, now.Add(24*time.Hour), base)
	inside2 := seedJ3Invitation(t, store, "team-2", "in2@example.com", tables.InvitationPurposeTeamInvite, tables.InvitationStatusPending, cutoff, base.Add(time.Second)) // cutoff is inclusive
	// Legacy empty-purpose pending row is treated as team_invite.
	legacy := seedJ3Invitation(t, store, "team-1", "legacy@example.com", "", tables.InvitationStatusPending, now.Add(time.Hour), base.Add(2*time.Second))

	// Excluded by window or status/purpose.
	seedJ3Invitation(t, store, "team-1", "at-now@example.com", tables.InvitationPurposeTeamInvite, tables.InvitationStatusPending, now, base)
	seedJ3Invitation(t, store, "team-1", "past@example.com", tables.InvitationPurposeTeamInvite, tables.InvitationStatusPending, now.Add(-time.Hour), base)
	seedJ3Invitation(t, store, "team-1", "far@example.com", tables.InvitationPurposeTeamInvite, tables.InvitationStatusPending, cutoff.Add(time.Second), base)
	seedJ3Invitation(t, store, "team-1", "accepted@example.com", tables.InvitationPurposeTeamInvite, tables.InvitationStatusAccepted, now.Add(time.Hour), base)
	seedJ3Invitation(t, store, "team-1", "declined@example.com", tables.InvitationPurposeTeamInvite, tables.InvitationStatusDeclined, now.Add(time.Hour), base)
	seedJ3Invitation(t, store, "team-1", "revoked@example.com", tables.InvitationPurposeTeamInvite, tables.InvitationStatusRevoked, now.Add(time.Hour), base)
	seedJ3Invitation(t, store, "team-1", "stored-expired@example.com", tables.InvitationPurposeTeamInvite, tables.InvitationStatusExpired, now.Add(time.Hour), base)
	seedJ3Invitation(t, store, "", "reset@example.com", tables.InvitationPurposePasswordReset, tables.InvitationStatusPending, now.Add(time.Hour), base)

	want := map[string]bool{inside1.ID: true, inside2.ID: true, legacy.ID: true}
	got := map[string]bool{}
	afterID := ""
	scanned := 0
	for {
		rows, err := store.ListExpiringTeamInvitations(ctx, now, cutoff, afterID, 1)
		require.NoError(t, err)
		if len(rows) == 0 {
			break
		}
		require.Len(t, rows, 1, "batch size 1 keyset paging")
		row := rows[0]
		assert.Empty(t, row.Token, "expiry scan must not select token material")
		assert.NotEmpty(t, row.ID)
		got[row.ID] = true
		if row.ID <= afterID {
			t.Fatalf("keyset cursor did not advance: prev=%q cur=%q", afterID, row.ID)
		}
		afterID = row.ID
		scanned++
		if scanned > 10 {
			t.Fatal("keyset loop did not terminate")
		}
	}
	assert.Equal(t, want, got)

	// Degenerate cutoff before now yields an empty page.
	rows, err := store.ListExpiringTeamInvitations(ctx, now, now.Add(-time.Second), "", 10)
	require.NoError(t, err)
	assert.Empty(t, rows)
}

func TestGetTeamInvitationCountsEffectiveSemantics(t *testing.T) {
	store := newPhase2TestStore(t)
	ctx := context.Background()
	now := time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)
	cutoff := now.Add(48 * time.Hour)
	base := now.Add(-time.Hour)

	// Usable pending: one expiring soon, one later than window.
	seedJ3Invitation(t, store, "team-1", "soon@example.com", tables.InvitationPurposeTeamInvite, tables.InvitationStatusPending, now.Add(12*time.Hour), base)
	seedJ3Invitation(t, store, "team-1", "later@example.com", tables.InvitationPurposeTeamInvite, tables.InvitationStatusPending, now.Add(72*time.Hour), base)
	// Effective expired: stored expired + past-expiry pending.
	seedJ3Invitation(t, store, "team-1", "stored-exp@example.com", tables.InvitationPurposeTeamInvite, tables.InvitationStatusExpired, now.Add(-time.Hour), base)
	seedJ3Invitation(t, store, "team-1", "past-pending@example.com", tables.InvitationPurposeTeamInvite, tables.InvitationStatusPending, now.Add(-time.Minute), base)
	// Terminal accepted/declined/revoked are not pending or expired.
	seedJ3Invitation(t, store, "team-1", "accepted@example.com", tables.InvitationPurposeTeamInvite, tables.InvitationStatusAccepted, now.Add(time.Hour), base)
	// Other team and password_reset rows are excluded.
	seedJ3Invitation(t, store, "team-2", "other@example.com", tables.InvitationPurposeTeamInvite, tables.InvitationStatusPending, now.Add(time.Hour), base)
	seedJ3Invitation(t, store, "", "reset@example.com", tables.InvitationPurposePasswordReset, tables.InvitationStatusPending, now.Add(time.Hour), base)

	pending, expiringSoon, expired, err := store.GetTeamInvitationCounts(ctx, "team-1", now, cutoff)
	require.NoError(t, err)
	assert.EqualValues(t, 2, pending)
	assert.EqualValues(t, 1, expiringSoon)
	assert.EqualValues(t, 2, expired)

	pending, expiringSoon, expired, err = store.GetTeamInvitationCounts(ctx, "missing", now, cutoff)
	require.NoError(t, err)
	assert.Zero(t, pending)
	assert.Zero(t, expiringSoon)
	assert.Zero(t, expired)
}

func TestListUsersSearchIsCaseInsensitiveLiteralAndFilterable(t *testing.T) {
	store := newPhase2TestStore(t)
	ctx := context.Background()
	now := time.Now().UTC()
	seedUser := func(id, email, display, status, role string) {
		require.NoError(t, store.CreateUser(ctx, &tables.TableUser{
			ID: id, Email: email, DisplayName: display, Status: status, Role: role, CreatedAt: now, UpdatedAt: now,
		}))
	}
	seedUser("u-1", "alice@example.com", "Alice Ops", tables.UserStatusActive, tables.UserRoleMember)
	seedUser("u-2", "bob@example.com", "Bob 100%_literal", tables.UserStatusActive, tables.UserRoleAdmin)
	seedUser("u-3", "alice-disabled@example.com", "Alice Disabled", tables.UserStatusDisabled, tables.UserRoleMember)

	rows, total, err := store.ListUsers(ctx, "", "", "  ALICE ", 10, 0)
	require.NoError(t, err)
	assert.EqualValues(t, 2, total)
	assert.Len(t, rows, 2)

	rows, total, err = store.ListUsers(ctx, tables.UserStatusActive, "", "alice", 10, 0)
	require.NoError(t, err)
	assert.EqualValues(t, 1, total)
	require.Len(t, rows, 1)
	assert.Equal(t, "u-1", rows[0].ID)

	// Display name search + literal wildcard matching: '%' must not match everything.
	rows, total, err = store.ListUsers(ctx, "", "", "100%_", 10, 0)
	require.NoError(t, err)
	assert.EqualValues(t, 1, total)
	require.Len(t, rows, 1)
	assert.Equal(t, "u-2", rows[0].ID)

	rows, total, err = store.ListUsers(ctx, "", tables.UserRoleAdmin, "bob", 10, 0)
	require.NoError(t, err)
	assert.EqualValues(t, 1, total)
	assert.Equal(t, "u-2", rows[0].ID)

	rows, total, err = store.ListUsers(ctx, "", "", "%", 10, 0)
	require.NoError(t, err)
	assert.EqualValues(t, 1, total, "'%' must be treated literally, matching only u-2's display name")
	assert.Len(t, rows, 1)
}
