package configstore

import (
	"context"
	"testing"
	"time"

	"github.com/pin-gou/celer-route/framework/configstore/tables"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// newSessionTestStore brings up an in-memory SQLite store with the sessions
// table auto-migrated (the shared RDB test helper predates SessionsTable).
func newSessionTestStore(t *testing.T) *RDBConfigStore {
	t.Helper()
	store := setupRDBTestStore(t)
	require.NoError(t, store.DB().AutoMigrate(&tables.SessionsTable{}))
	return store
}

func sessionStrPtr(v string) *string { return &v }

func seedSession(t *testing.T, store *RDBConfigStore, token, kind string, userID *string) {
	t.Helper()
	now := time.Now().UTC()
	require.NoError(t, store.CreateSession(context.Background(), &tables.SessionsTable{
		Token:     token,
		ExpiresAt: now.Add(time.Hour),
		CreatedAt: now,
		UpdatedAt: now,
		Kind:      kind,
		UserID:    userID,
	}))
}

// TestDeleteMemberSessionsByUserIDOnlyRemovesOwnMemberRows pins the revocation
// scope: only kind='member' rows whose user_id matches are deleted. Other
// members, admin-kind rows (even if they carry the same user_id), and legacy
// member rows with user_id NULL must survive.
func TestDeleteMemberSessionsByUserIDOnlyRemovesOwnMemberRows(t *testing.T) {
	store := newSessionTestStore(t)
	ctx := context.Background()

	seedSession(t, store, "u1-member-1", tables.SessionKindMember, sessionStrPtr("user-1"))
	seedSession(t, store, "u1-member-2", tables.SessionKindMember, sessionStrPtr("user-1"))
	seedSession(t, store, "u2-member-1", tables.SessionKindMember, sessionStrPtr("user-2"))
	seedSession(t, store, "u1-admin", tables.SessionKindAdmin, sessionStrPtr("user-1"))
	seedSession(t, store, "u1-legacy-member", tables.SessionKindMember, nil)

	require.NoError(t, store.DeleteMemberSessionsByUserID(ctx, "user-1"))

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

	assertSessionGone("u1-member-1", true)
	assertSessionGone("u1-member-2", true)
	assertSessionGone("u2-member-1", false)
	assertSessionGone("u1-admin", false)
	assertSessionGone("u1-legacy-member", false)

	// Calling again (or with an empty user id) is a safe no-op.
	require.NoError(t, store.DeleteMemberSessionsByUserID(ctx, "user-1"))
	require.NoError(t, store.DeleteMemberSessionsByUserID(ctx, ""))
}

// TestDeleteSessionStillWorksForLogout pins that the existing single-session
// delete path is unaffected by the new bulk method.
func TestDeleteSessionStillWorksForLogout(t *testing.T) {
	store := newSessionTestStore(t)
	ctx := context.Background()
	seedSession(t, store, "single-token", tables.SessionKindMember, sessionStrPtr("user-1"))

	require.NoError(t, store.DeleteSession(ctx, "single-token"))
	sess, err := store.GetSession(ctx, "single-token")
	require.NoError(t, err)
	assert.Nil(t, sess)
}
