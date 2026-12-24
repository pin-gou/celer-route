package configstore

import (
	"context"
	"testing"
	"time"

	"github.com/pin-gou/celer-route/framework/configstore/tables"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRotateInvitationTokenHappyPath(t *testing.T) {
	store := newPhase2TestStore(t)
	ctx := context.Background()
	inv := seedInvitationTxTest(t, store, "tok-rotate-old", "team-1", "alice@example.com")

	now := time.Now().UTC()
	rotated, err := store.RotateInvitationToken(ctx, "team-1", inv.ID, now)
	require.NoError(t, err)
	require.NotNil(t, rotated)

	assert.NotEqual(t, "tok-rotate-old", rotated.Token, "token must rotate")
	assert.Equal(t, tables.InvitationStatusPending, rotated.Status)
	assert.WithinDuration(t, now.Add(tables.DefaultInvitationTTL), rotated.ExpiresAt, 2*time.Second)
	assert.Equal(t, inv.ID, rotated.ID)

	// Old token no longer resolves; new token does.
	old, err := store.GetInvitationByToken(ctx, "tok-rotate-old")
	require.NoError(t, err)
	assert.Nil(t, old, "old token must stop working after rotation")
	got, err := store.GetInvitationByToken(ctx, rotated.Token)
	require.NoError(t, err)
	require.NotNil(t, got)
	assert.Equal(t, tables.InvitationStatusPending, got.Status)
}

func TestRotateInvitationTokenRotatesExpiredPending(t *testing.T) {
	store := newPhase2TestStore(t)
	ctx := context.Background()
	inv := seedInvitationTxTest(t, store, "tok-rotate-expired", "team-1", "bob@example.com")
	inv.ExpiresAt = time.Now().UTC().Add(-time.Hour)
	require.NoError(t, store.UpdateInvitation(ctx, inv))

	now := time.Now().UTC()
	rotated, err := store.RotateInvitationToken(ctx, "team-1", inv.ID, now)
	require.NoError(t, err)
	assert.Equal(t, tables.InvitationStatusPending, rotated.Status)
	assert.True(t, rotated.IsUsable(now), "rotated invitation must be usable again")
	assert.True(t, rotated.ExpiresAt.After(now))
}

func TestRotateInvitationTokenRejectsNonPending(t *testing.T) {
	cases := []struct {
		name   string
		status string
	}{
		{"accepted", tables.InvitationStatusAccepted},
		{"revoked", tables.InvitationStatusRevoked},
		{"declined", tables.InvitationStatusDeclined},
		{"expired", tables.InvitationStatusExpired},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			store := newPhase2TestStore(t)
			ctx := context.Background()
			inv := seedInvitationTxTest(t, store, "tok-rotate-"+tc.status, "team-1", tc.name+"@example.com")
			inv.Status = tc.status
			require.NoError(t, store.UpdateInvitation(ctx, inv))

			_, err := store.RotateInvitationToken(ctx, "team-1", inv.ID, time.Now().UTC())
			require.ErrorIs(t, err, ErrInvitationNotUsable)

			got, err := store.GetInvitationByID(ctx, inv.ID)
			require.NoError(t, err)
			require.NotNil(t, got)
			assert.Equal(t, tc.status, got.Status, "rejected rotation must not change the row")
			assert.Equal(t, "tok-rotate-"+tc.status, got.Token)
		})
	}
}

func TestRotateInvitationTokenNotFound(t *testing.T) {
	store := newPhase2TestStore(t)
	ctx := context.Background()
	inv := seedInvitationTxTest(t, store, "tok-rotate-team", "team-1", "carol@example.com")

	_, err := store.RotateInvitationToken(ctx, "team-other", inv.ID, time.Now().UTC())
	require.ErrorIs(t, err, ErrInvitationNotFound)

	_, err = store.RotateInvitationToken(ctx, "team-1", "missing-id", time.Now().UTC())
	require.ErrorIs(t, err, ErrInvitationNotFound)
}

func TestDeclineInvitationHappyPath(t *testing.T) {
	store := newPhase2TestStore(t)
	ctx := context.Background()
	seedInvitationTxTest(t, store, "tok-decline-ok", "team-1", "dave@example.com")

	now := time.Now().UTC()
	declined, err := store.DeclineInvitation(ctx, "tok-decline-ok", now)
	require.NoError(t, err)
	require.NotNil(t, declined)
	assert.Equal(t, tables.InvitationStatusDeclined, declined.Status)
	assert.WithinDuration(t, now, declined.UpdatedAt, 2*time.Second)

	got, err := store.GetInvitationByToken(ctx, "tok-decline-ok")
	require.NoError(t, err)
	require.NotNil(t, got)
	assert.Equal(t, tables.InvitationStatusDeclined, got.Status)
}

func TestDeclineInvitationRejectsTerminalAndExpired(t *testing.T) {
	cases := []struct {
		name      string
		status    string
		expiresAt time.Time
	}{
		{"accepted", tables.InvitationStatusAccepted, time.Now().UTC().Add(time.Hour)},
		{"revoked", tables.InvitationStatusRevoked, time.Now().UTC().Add(time.Hour)},
		{"declined", tables.InvitationStatusDeclined, time.Now().UTC().Add(time.Hour)},
		{"expired status", tables.InvitationStatusExpired, time.Now().UTC().Add(time.Hour)},
		{"pending but expired", tables.InvitationStatusPending, time.Now().UTC().Add(-time.Hour)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			store := newPhase2TestStore(t)
			ctx := context.Background()
			token := "tok-decline-" + tc.status + tc.name
			inv := seedInvitationTxTest(t, store, token, "team-1", "erin@example.com")
			inv.Status = tc.status
			inv.ExpiresAt = tc.expiresAt
			require.NoError(t, store.UpdateInvitation(ctx, inv))

			_, err := store.DeclineInvitation(ctx, token, time.Now().UTC())
			require.ErrorIs(t, err, ErrInvitationNotUsable)

			got, err := store.GetInvitationByToken(ctx, token)
			require.NoError(t, err)
			require.NotNil(t, got)
			assert.Equal(t, tc.status, got.Status, "rejected decline must not overwrite the status")
		})
	}
}

func TestDeclineInvitationUnknownToken(t *testing.T) {
	store := newPhase2TestStore(t)
	ctx := context.Background()
	_, err := store.DeclineInvitation(ctx, "tok-decline-missing", time.Now().UTC())
	require.ErrorIs(t, err, ErrInvitationNotFound)
}
