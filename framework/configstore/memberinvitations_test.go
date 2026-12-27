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

func TestListTeamInvitationsByEmailScopesPurposeStatusAndPendingCount(t *testing.T) {
	store := newPhase2TestStore(t)
	ctx := context.Background()
	now := time.Now().UTC()

	mk := func(teamID, email, purpose, status string, expires time.Time, created time.Time) *tables.TableInvitation {
		role := tables.TeamMemberRoleMember
		if purpose == tables.InvitationPurposePasswordReset {
			role = ""
		}
		inv := &tables.TableInvitation{
			ID: uuid.NewString(), TeamID: teamID, Email: email, Token: uuid.NewString(),
			Purpose: purpose, RoleInTeam: role, Status: status, CreatedByUserID: "admin",
			ExpiresAt: expires, CreatedAt: created, UpdatedAt: created,
		}
		require.NoError(t, store.CreateInvitation(ctx, inv))
		return inv
	}
	pending := mk("team-1", "Alice@Example.com", tables.InvitationPurposeTeamInvite, tables.InvitationStatusPending, now.Add(2*time.Hour), now.Add(-1*time.Minute))
	expiredPending := mk("team-2", "alice@example.com", tables.InvitationPurposeTeamInvite, tables.InvitationStatusPending, now.Add(-time.Hour), now.Add(-2*time.Minute))
	accepted := mk("team-3", "alice@example.com", tables.InvitationPurposeTeamInvite, tables.InvitationStatusAccepted, now.Add(time.Hour), now.Add(-3*time.Minute))
	declined := mk("team-4", "alice@example.com", tables.InvitationPurposeTeamInvite, tables.InvitationStatusDeclined, now.Add(time.Hour), now.Add(-4*time.Minute))
	reset := mk("", "alice@example.com", tables.InvitationPurposePasswordReset, tables.InvitationStatusPending, now.Add(time.Hour), now.Add(-5*time.Minute))
	other := mk("team-1", "bob@example.com", tables.InvitationPurposeTeamInvite, tables.InvitationStatusPending, now.Add(time.Hour), now.Add(-6*time.Minute))

	pendingRows, pendingTotal, pendingCount, err := store.ListTeamInvitationsByEmail(ctx, " ALICE@EXAMPLE.COM ", tables.InvitationStatusPending, 50, 0)
	require.NoError(t, err)
	assert.EqualValues(t, 1, pendingTotal)
	assert.EqualValues(t, 1, pendingCount)
	require.Len(t, pendingRows, 1)
	assert.Equal(t, pending.ID, pendingRows[0].ID)

	expiredRows, expiredTotal, expiredCount, err := store.ListTeamInvitationsByEmail(ctx, "alice@example.com", tables.InvitationStatusExpired, 50, 0)
	require.NoError(t, err)
	assert.EqualValues(t, 1, expiredTotal)
	assert.EqualValues(t, 1, expiredCount, "pending_count is independent of the status filter")
	require.Len(t, expiredRows, 1)
	assert.Equal(t, expiredPending.ID, expiredRows[0].ID)
	assert.Equal(t, tables.InvitationStatusExpired, expiredRows[0].Status)
	assert.Equal(t, tables.InvitationStatusPending, expiredRows[0].OriginalStatus)

	allRows, allTotal, allPending, err := store.ListTeamInvitationsByEmail(ctx, "alice@example.com", "", 50, 0)
	require.NoError(t, err)
	assert.EqualValues(t, 4, allTotal, "only matching team_invite rows for this email")
	assert.EqualValues(t, 1, allPending)
	require.Len(t, allRows, 4)
	gotIDs := map[string]bool{}
	for _, row := range allRows {
		gotIDs[row.ID] = true
	}
	assert.True(t, gotIDs[pending.ID])
	assert.True(t, gotIDs[expiredPending.ID])
	assert.True(t, gotIDs[accepted.ID])
	assert.True(t, gotIDs[declined.ID])

	pageRows, pageTotal, pagePending, err := store.ListTeamInvitationsByEmail(ctx, "alice@example.com", "", 2, 0)
	require.NoError(t, err)
	assert.EqualValues(t, 4, pageTotal)
	assert.EqualValues(t, 1, pagePending)
	assert.Len(t, pageRows, 2)
	page2Rows, _, _, err := store.ListTeamInvitationsByEmail(ctx, "alice@example.com", "", 2, 2)
	require.NoError(t, err)
	assert.Len(t, page2Rows, 2)
	assert.NotEqual(t, pageRows[0].ID, page2Rows[0].ID)

	// Other-user and password-reset rows are excluded even by id-targeted data.
	for _, row := range allRows {
		assert.NotEqual(t, reset.ID, row.ID)
		assert.NotEqual(t, other.ID, row.ID)
	}

	// Empty email returns empty safely.
	emptyRows, emptyTotal, emptyPending, err := store.ListTeamInvitationsByEmail(ctx, "   ", "", 50, 0)
	require.NoError(t, err)
	assert.Empty(t, emptyRows)
	assert.EqualValues(t, 0, emptyTotal)
	assert.EqualValues(t, 0, emptyPending)
}
