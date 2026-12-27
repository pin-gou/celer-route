package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pin-gou/celer-route/framework/configstore/tables"
	"github.com/pin-gou/celer-route/framework/extnotify"
	"github.com/pin-gou/celer-route/framework/sidekiq"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type fakeInvitationExpiryStore struct {
	mu            sync.Mutex
	invitations   []tables.TableInvitation
	users         map[string]*tables.TableUser
	notifications []tables.TableNotification
	deliveries    map[string][]tables.TableExternalNotificationDelivery

	listErr           error
	createErr         error
	getUserErr        error
	existsErr         error
	listDeliveriesErr error
	listCalls         []string
}

func newFakeInvitationExpiryStore() *fakeInvitationExpiryStore {
	return &fakeInvitationExpiryStore{
		users:      map[string]*tables.TableUser{},
		deliveries: map[string][]tables.TableExternalNotificationDelivery{},
	}
}

func (f *fakeInvitationExpiryStore) ListExpiringTeamInvitations(_ context.Context, now, cutoff time.Time, afterID string, limit int) ([]tables.TableInvitation, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.listCalls = append(f.listCalls, afterID)
	if f.listErr != nil {
		return nil, f.listErr
	}
	out := make([]tables.TableInvitation, 0)
	for _, inv := range f.invitations {
		purpose := inv.EffectivePurpose()
		if purpose != tables.InvitationPurposeTeamInvite {
			continue
		}
		if inv.Status != tables.InvitationStatusPending {
			continue
		}
		exp := inv.ExpiresAt.UTC()
		if !exp.After(now) || exp.After(cutoff) {
			continue
		}
		if afterID != "" && inv.ID <= afterID {
			continue
		}
		row := inv
		row.Token = "" // mirror the configstore projection that omits token
		out = append(out, row)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (f *fakeInvitationExpiryStore) GetUserByEmail(_ context.Context, email string) (*tables.TableUser, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.getUserErr != nil {
		return nil, f.getUserErr
	}
	u := f.users[strings.ToLower(strings.TrimSpace(email))]
	if u == nil {
		return nil, nil
	}
	cp := *u
	return &cp, nil
}

func (f *fakeInvitationExpiryStore) CreateNotification(_ context.Context, n *tables.TableNotification) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.createErr != nil {
		return f.createErr
	}
	cp := *n
	f.notifications = append(f.notifications, cp)
	return nil
}

func (f *fakeInvitationExpiryStore) NotificationTargetExists(_ context.Context, kind, audience, userID, targetID string) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.existsErr != nil {
		return false, f.existsErr
	}
	for _, n := range f.notifications {
		if n.Kind == kind && n.Audience == audience && n.TargetID != nil && *n.TargetID == targetID {
			if audience != tables.NotificationAudienceUser || (n.UserID != nil && *n.UserID == userID) {
				return true, nil
			}
		}
	}
	return false, nil
}

func (f *fakeInvitationExpiryStore) ListExternalNotificationDeliveriesByEventIDs(_ context.Context, eventIDs []string) (map[string][]tables.TableExternalNotificationDelivery, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.listDeliveriesErr != nil {
		return nil, f.listDeliveriesErr
	}
	out := map[string][]tables.TableExternalNotificationDelivery{}
	for _, id := range eventIDs {
		out[id] = append(out[id], f.deliveries[id]...)
	}
	return out, nil
}

func (f *fakeInvitationExpiryStore) snapshotNotifications() []tables.TableNotification {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]tables.TableNotification(nil), f.notifications...)
}

type fakeInvitationReminderMailer struct {
	store            *fakeInvitationExpiryStore
	status           string
	reason           string
	enqueueCalls     []string
	transactionCalls int
	onEnqueue        func(invitationID string)
}

func (m *fakeInvitationReminderMailer) TransactionalStatus() extnotify.TransactionalStatus {
	m.transactionCalls++
	status := m.status
	if status == "" {
		status = "disabled"
	}
	return extnotify.TransactionalStatus{Channel: extnotify.ChannelSMTP, Status: status, Reason: m.reason}
}

func (m *fakeInvitationReminderMailer) EnqueueInvitationEmail(_ context.Context, eventType, invitationID string) extnotify.TransactionalDeliveryStatus {
	m.enqueueCalls = append(m.enqueueCalls, eventType+":"+invitationID)
	if m.onEnqueue != nil {
		m.onEnqueue(invitationID)
	}
	return extnotify.TransactionalDeliveryStatus{EventType: eventType, Status: tables.ExternalNotificationStatusQueued}
}

func j3Invitation(id, teamID, email, role, status string, expires time.Time) tables.TableInvitation {
	return tables.TableInvitation{
		ID: id, TeamID: teamID, Email: email, Token: "SENTINEL-TOKEN-" + id,
		Purpose: tables.InvitationPurposeTeamInvite, RoleInTeam: role, Status: status,
		CreatedByUserID: "creator", ExpiresAt: expires, CreatedAt: expires.Add(-48 * time.Hour), UpdatedAt: expires.Add(-48 * time.Hour),
	}
}

func TestInvitationExpiryJobWindowBoundaryActiveUserAndDedupe(t *testing.T) {
	now := time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)
	cutoff := now.Add(InvitationExpiryWindow)
	store := newFakeInvitationExpiryStore()
	store.users["alice@example.com"] = &tables.TableUser{ID: "u-alice", Email: "alice@example.com", Status: tables.UserStatusActive}
	store.users["bob@example.com"] = &tables.TableUser{ID: "u-bob", Email: "bob@example.com", Status: tables.UserStatusActive}
	store.users["disabled@example.com"] = &tables.TableUser{ID: "u-disabled", Email: "disabled@example.com", Status: tables.UserStatusDisabled}
	store.users["pending@example.com"] = &tables.TableUser{ID: "u-pending", Email: "pending@example.com", Status: tables.UserStatusPending}

	store.invitations = []tables.TableInvitation{
		j3Invitation("inv-a-1", "team-a", "alice@example.com", tables.TeamMemberRoleAdmin, tables.InvitationStatusPending, now.Add(24*time.Hour)),
		j3Invitation("inv-b-cutoff", "team-b", "bob@example.com", tables.TeamMemberRoleOwner, tables.InvitationStatusPending, cutoff),
		j3Invitation("inv-new", "team-a", "new@example.com", tables.TeamMemberRoleMember, tables.InvitationStatusPending, now.Add(2*time.Hour)),
		j3Invitation("inv-disabled", "team-a", "disabled@example.com", tables.TeamMemberRoleMember, tables.InvitationStatusPending, now.Add(2*time.Hour)),
		j3Invitation("inv-pending", "team-a", "pending@example.com", tables.TeamMemberRoleMember, tables.InvitationStatusPending, now.Add(2*time.Hour)),
		// Excluded rows: boundaries, terminal statuses and password reset.
		j3Invitation("inv-at-now", "team-a", "alice@example.com", tables.TeamMemberRoleMember, tables.InvitationStatusPending, now),
		j3Invitation("inv-past", "team-a", "alice@example.com", tables.TeamMemberRoleMember, tables.InvitationStatusPending, now.Add(-time.Hour)),
		j3Invitation("inv-far", "team-a", "alice@example.com", tables.TeamMemberRoleMember, tables.InvitationStatusPending, cutoff.Add(time.Second)),
		j3Invitation("inv-accepted", "team-a", "alice@example.com", tables.TeamMemberRoleMember, tables.InvitationStatusAccepted, now.Add(time.Hour)),
		j3Invitation("inv-declined", "team-a", "alice@example.com", tables.TeamMemberRoleMember, tables.InvitationStatusDeclined, now.Add(time.Hour)),
		j3Invitation("inv-revoked", "team-a", "alice@example.com", tables.TeamMemberRoleMember, tables.InvitationStatusRevoked, now.Add(time.Hour)),
		j3Invitation("inv-expired", "team-a", "alice@example.com", tables.TeamMemberRoleMember, tables.InvitationStatusExpired, now.Add(time.Hour)),
		{ID: "inv-reset", TeamID: "", Email: "alice@example.com", Token: "SENTINEL-RESET", Purpose: tables.InvitationPurposePasswordReset, RoleInTeam: "", Status: tables.InvitationStatusPending, ExpiresAt: now.Add(time.Hour), CreatedAt: now, UpdatedAt: now},
	}
	mailer := &fakeInvitationReminderMailer{store: store, status: "disabled", reason: "smtp_disabled"}
	job := NewInvitationExpiryJob(store, mailer, nil)
	job.now = func() time.Time { return now }
	job.batchSize = 1 // force keyset paging across several batches

	meta, err := job.Handle(context.Background(), tables.TableSidekiqJob{}, func(string) error { return nil })
	require.NoError(t, err)
	var parsed map[string]any
	require.NoError(t, json.Unmarshal([]byte(meta), &parsed))
	assert.Equal(t, float64(5), parsed["scanned"])
	assert.Equal(t, float64(2), parsed["notified"])
	assert.Equal(t, float64(3), parsed["skipped"], "new/disabled/pending accounts get no in-app notification")
	assert.Equal(t, false, parsed["mail_enabled"])
	assert.GreaterOrEqual(t, len(store.listCalls), 5)

	notes := store.snapshotNotifications()
	require.Len(t, notes, 2)
	byTarget := map[string]tables.TableNotification{}
	for _, n := range notes {
		require.NotNil(t, n.TargetID)
		byTarget[*n.TargetID] = n
		assert.Equal(t, InvitationExpiryNotificationKind, n.Kind)
		assert.Equal(t, tables.NotificationAudienceUser, n.Audience)
		require.NotNil(t, n.Link)
		assert.Equal(t, InvitationExpiryLink, *n.Link)
		text := n.Title + " " + n.Body
		assert.NotContains(t, text, "SENTINEL")
		assert.NotContains(t, text, "token")
		assert.NotContains(t, text, "password")
	}
	assert.Equal(t, "u-alice", *byTarget["inv-a-1"].UserID)
	assert.Equal(t, "u-bob", *byTarget["inv-b-cutoff"].UserID)
	assert.Equal(t, "team-b", *byTarget["inv-b-cutoff"].TeamID)
	assert.Contains(t, byTarget["inv-a-1"].Body, "admin")

	// SMTP disabled: no mailer call at all, zero delivery rows.
	assert.Empty(t, mailer.enqueueCalls)

	// Second tick must not create duplicate notifications.
	meta2, err := job.Handle(context.Background(), tables.TableSidekiqJob{}, nil)
	require.NoError(t, err)
	var parsed2 map[string]any
	require.NoError(t, json.Unmarshal([]byte(meta2), &parsed2))
	assert.Equal(t, float64(0), parsed2["notified"])
	assert.Equal(t, float64(2), parsed2["deduped"])
	assert.Len(t, store.snapshotNotifications(), 2)
}

func TestInvitationExpiryJobEmailReminderEnabledQueuesOncePerInvitation(t *testing.T) {
	now := time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)
	store := newFakeInvitationExpiryStore()
	store.users["alice@example.com"] = &tables.TableUser{ID: "u-alice", Email: "alice@example.com", Status: tables.UserStatusActive}
	store.invitations = []tables.TableInvitation{
		j3Invitation("inv-a", "team-a", "alice@example.com", tables.TeamMemberRoleAdmin, tables.InvitationStatusPending, now.Add(3*time.Hour)),
		j3Invitation("inv-new", "team-b", "new@example.com", tables.TeamMemberRoleMember, tables.InvitationStatusPending, now.Add(5*time.Hour)),
		j3Invitation("inv-already-reminded", "team-c", "carol@example.com", tables.TeamMemberRoleMember, tables.InvitationStatusPending, now.Add(6*time.Hour)),
	}
	// Pre-seed an existing reminder delivery row for one invitation (previous tick).
	eventID := "inv-already-reminded"
	store.deliveries[eventID] = []tables.TableExternalNotificationDelivery{{
		ID: "del-prev", EventType: extnotify.EventInvitationReminder, EventID: &eventID,
		Status: tables.ExternalNotificationStatusSent,
	}}
	mailer := &fakeInvitationReminderMailer{store: store, status: "enabled"}
	mailer.onEnqueue = func(invitationID string) {
		id := invitationID
		store.mu.Lock()
		store.deliveries[id] = append(store.deliveries[id], tables.TableExternalNotificationDelivery{
			ID: "del-" + id, Channel: extnotify.ChannelSMTP, EventType: extnotify.EventInvitationReminder,
			EventID: &id, Status: tables.ExternalNotificationStatusQueued,
		})
		store.mu.Unlock()
	}
	job := NewInvitationExpiryJob(store, mailer, nil)
	job.now = func() time.Time { return now }
	job.batchSize = 2

	meta, err := job.Handle(context.Background(), tables.TableSidekiqJob{}, nil)
	require.NoError(t, err)
	var parsed map[string]any
	require.NoError(t, json.Unmarshal([]byte(meta), &parsed))
	assert.Equal(t, true, parsed["mail_enabled"])
	assert.Equal(t, float64(3), parsed["scanned"])
	assert.Equal(t, float64(2), parsed["email_queued"])
	assert.Equal(t, float64(1), parsed["email_deduped"])
	assert.ElementsMatch(t, []string{
		extnotify.EventInvitationReminder + ":inv-a",
		extnotify.EventInvitationReminder + ":inv-new",
	}, mailer.enqueueCalls)

	// Existing active user still receives the in-app notification; new email does not.
	notes := store.snapshotNotifications()
	require.Len(t, notes, 1)
	assert.Equal(t, "u-alice", *notes[0].UserID)

	// Second tick: both reminders now exist in delivery history, so no new mailer call.
	meta2, err := job.Handle(context.Background(), tables.TableSidekiqJob{}, nil)
	require.NoError(t, err)
	var parsed2 map[string]any
	require.NoError(t, json.Unmarshal([]byte(meta2), &parsed2))
	assert.Equal(t, float64(0), parsed2["email_queued"])
	assert.Equal(t, float64(3), parsed2["email_deduped"])
	assert.Len(t, mailer.enqueueCalls, 2)
	assert.Len(t, store.snapshotNotifications(), 1)
}

func TestInvitationExpiryJobSMTPDisabledAndLookupFailureSafety(t *testing.T) {
	now := time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)
	store := newFakeInvitationExpiryStore()
	store.invitations = []tables.TableInvitation{
		j3Invitation("inv-1", "team-a", "new@example.com", tables.TeamMemberRoleMember, tables.InvitationStatusPending, now.Add(time.Hour)),
	}

	// nil mailer => zero mail side effects.
	job := NewInvitationExpiryJob(store, nil, nil)
	job.now = func() time.Time { return now }
	meta, err := job.Handle(context.Background(), tables.TableSidekiqJob{}, nil)
	require.NoError(t, err)
	assert.Contains(t, meta, `"mail_enabled":false`)
	assert.Empty(t, store.deliveries)

	// Mailer disabled => no enqueue calls/delivery rows.
	mailer := &fakeInvitationReminderMailer{store: store, status: "disabled", reason: "transactional_disabled"}
	job = NewInvitationExpiryJob(store, mailer, nil)
	job.now = func() time.Time { return now }
	_, err = job.Handle(context.Background(), tables.TableSidekiqJob{}, nil)
	require.NoError(t, err)
	assert.Empty(t, mailer.enqueueCalls)
	assert.Empty(t, store.deliveries)

	// Enabled mailer but delivery lookup fails: skip email rather than risk duplicate sends.
	store.listDeliveriesErr = errors.New("boom")
	mailer = &fakeInvitationReminderMailer{store: store, status: "enabled"}
	job = NewInvitationExpiryJob(store, mailer, nil)
	job.now = func() time.Time { return now }
	meta, err = job.Handle(context.Background(), tables.TableSidekiqJob{}, nil)
	require.NoError(t, err)
	var parsed map[string]any
	require.NoError(t, json.Unmarshal([]byte(meta), &parsed))
	assert.Equal(t, float64(0), parsed["email_queued"])
	assert.Empty(t, mailer.enqueueCalls)
	assert.GreaterOrEqual(t, parsed["failed"].(float64), float64(1))
}

func TestInvitationExpiryJobRowFailureDoesNotAbortOthersAndListErrorSurfaces(t *testing.T) {
	now := time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)
	store := newFakeInvitationExpiryStore()
	store.users["alice@example.com"] = &tables.TableUser{ID: "u-alice", Email: "alice@example.com", Status: tables.UserStatusActive}
	store.users["bob@example.com"] = &tables.TableUser{ID: "u-bob", Email: "bob@example.com", Status: tables.UserStatusActive}
	store.invitations = []tables.TableInvitation{
		j3Invitation("inv-a", "team-a", "alice@example.com", tables.TeamMemberRoleMember, tables.InvitationStatusPending, now.Add(time.Hour)),
		j3Invitation("inv-b", "team-a", "bob@example.com", tables.TeamMemberRoleMember, tables.InvitationStatusPending, now.Add(time.Hour)),
	}
	// Any user lookup error is logged/counted; other rows still proceed.
	store.getUserErr = errors.New("db glitch")
	job := NewInvitationExpiryJob(store, nil, nil)
	job.now = func() time.Time { return now }
	meta, err := job.Handle(context.Background(), tables.TableSidekiqJob{}, nil)
	require.NoError(t, err)
	var parsed map[string]any
	require.NoError(t, json.Unmarshal([]byte(meta), &parsed))
	assert.Equal(t, float64(2), parsed["scanned"])
	assert.GreaterOrEqual(t, parsed["failed"].(float64), float64(2))
	assert.Equal(t, float64(0), parsed["notified"])

	// Restore user lookup, then force a notification create failure: tick still completes.
	store.getUserErr = nil
	store.createErr = errors.New("insert failed")
	meta, err = job.Handle(context.Background(), tables.TableSidekiqJob{}, nil)
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal([]byte(meta), &parsed))
	assert.Equal(t, float64(0), parsed["notified"])
	assert.GreaterOrEqual(t, parsed["failed"].(float64), float64(2))

	// List failure aborts Handle with error (runner records failure; ticker logs warning).
	store.listErr = errors.New("list failed")
	_, err = job.Handle(context.Background(), tables.TableSidekiqJob{}, nil)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "list failed")

	// Nil store is an error but never panics.
	var nilJob *InvitationExpiryJob
	_, err = nilJob.Handle(context.Background(), tables.TableSidekiqJob{}, nil)
	require.Error(t, err)
}

func TestInvitationExpiryJobIDAndEnqueueRegistration(t *testing.T) {
	day1 := time.Date(2026, 12, 27, 1, 0, 0, 0, time.UTC)
	day2 := time.Date(2026, 12, 27, 23, 0, 0, 0, time.UTC)
	nextDay := time.Date(2026, 12, 28, 0, 0, 0, 0, time.UTC)
	assert.Equal(t, "invitation-expiry-2026-12-27", InvitationExpiryJobID(day1))
	assert.Equal(t, InvitationExpiryJobID(day1), InvitationExpiryJobID(day2))
	assert.NotEqual(t, InvitationExpiryJobID(day1), InvitationExpiryJobID(nextDay))

	if _, err := EnqueueInvitationExpiryNow(context.Background(), nil, nil, day1); err == nil {
		t.Fatal("nil runner/job must error")
	}
	job := NewInvitationExpiryJob(newFakeInvitationExpiryStore(), nil, nil)
	if _, err := EnqueueInvitationExpiryNow(context.Background(), nil, job, day1); err == nil {
		t.Fatal("nil runner must error")
	}
	if _, err := EnqueueInvitationExpiryNow(context.Background(), sidekiq.New(nil, nil, 1, ""), nil, day1); err == nil {
		t.Fatal("nil job must error")
	}

	// Deterministic job id + partition key dedupe two nodes on the same day.
	sqliteStore := newReconciliationSQLiteStore(t)
	runnerA := sidekiq.New(sqliteStore, noopJobLogger{}, 1, "node-a")
	runnerB := sidekiq.New(sqliteStore, noopJobLogger{}, 1, "node-b")
	t.Cleanup(func() {
		runnerA.Shutdown()
		runnerB.Shutdown()
	})
	idA, err := EnqueueInvitationExpiryNow(context.Background(), runnerA, job, day1)
	require.NoError(t, err)
	idB, err := EnqueueInvitationExpiryNow(context.Background(), runnerB, job, day1)
	require.Error(t, err, "second node enqueue on the same day must dedupe by deterministic id")
	assert.Equal(t, idA, idB)
	row, err := sqliteStore.GetSidekiqJob(context.Background(), idA)
	require.NoError(t, err)
	require.NotNil(t, row)
	assert.Equal(t, InvitationExpiryJobKind, row.Kind)
	assert.Equal(t, InvitationExpiryPartitionKey, row.PartitioningKey)
	assert.Equal(t, "invitation-expiry-2026-12-27", idA)
	assert.Equal(t, InvitationExpiryJobKind, job.Kind())
}
