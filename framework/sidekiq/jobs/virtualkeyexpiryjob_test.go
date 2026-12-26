package jobs

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pin-gou/celer-route/framework/configstore/tables"
	"github.com/pin-gou/celer-route/framework/sidekiq"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type fakeVirtualKeyExpiryStore struct {
	mu            sync.Mutex
	vks           []tables.TableVirtualKey
	memberships   map[string][]tables.TableTeamMember
	notifications []tables.TableNotification

	listCalls []struct {
		afterID string
		limit   int
		listErr error
	}
	createErr error
	existsErr error
	listErr   error
}

func (f *fakeVirtualKeyExpiryStore) ListExpiringVirtualKeys(_ context.Context, cutoff time.Time, afterID string, limit int) ([]tables.TableVirtualKey, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.listCalls = append(f.listCalls, struct {
		afterID string
		limit   int
		listErr error
	}{afterID, limit, f.listErr})
	if f.listErr != nil {
		return nil, f.listErr
	}
	out := make([]tables.TableVirtualKey, 0)
	for _, vk := range f.vks {
		if vk.IsActive != nil && !*vk.IsActive {
			continue
		}
		if vk.ExpiresAt == nil || vk.ExpiresAt.After(cutoff) {
			continue
		}
		if afterID != "" && vk.ID <= afterID {
			continue
		}
		out = append(out, vk)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (f *fakeVirtualKeyExpiryStore) ListTeamMembers(_ context.Context, teamID string) ([]tables.TableTeamMember, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]tables.TableTeamMember(nil), f.memberships[teamID]...), nil
}

func (f *fakeVirtualKeyExpiryStore) CreateNotification(_ context.Context, n *tables.TableNotification) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.createErr != nil {
		return f.createErr
	}
	cp := *n
	f.notifications = append(f.notifications, cp)
	return nil
}

func (f *fakeVirtualKeyExpiryStore) NotificationTargetExists(_ context.Context, kind, audience, userID, targetID string) (bool, error) {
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

func (f *fakeVirtualKeyExpiryStore) snapshot() []tables.TableNotification {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]tables.TableNotification(nil), f.notifications...)
}

func strp(s string) *string        { return &s }
func boolp(b bool) *bool           { return &b }
func timep(t time.Time) *time.Time { return &t }

func TestVirtualKeyExpiryJobScanRecipientsDedupeAndBatching(t *testing.T) {
	now := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)
	store := &fakeVirtualKeyExpiryStore{
		memberships: map[string][]tables.TableTeamMember{
			"team-a": {
				{TeamID: "team-a", UserID: "u-owner", RoleInTeam: tables.TeamMemberRoleOwner, Status: tables.TeamMemberStatusActive},
				{TeamID: "team-a", UserID: "u-admin", RoleInTeam: tables.TeamMemberRoleAdmin, Status: tables.TeamMemberStatusActive},
				{TeamID: "team-a", UserID: "u-member", RoleInTeam: tables.TeamMemberRoleMember, Status: tables.TeamMemberStatusActive},
				{TeamID: "team-a", UserID: "u-removed", RoleInTeam: tables.TeamMemberRoleOwner, Status: tables.TeamMemberStatusRemoved},
			},
		},
		vks: []tables.TableVirtualKey{
			{ID: "vk-1", Name: "SecretNameSENTINEL", UserID: strp("u-1"), ScopeTeamID: strp("team-a"), IsActive: boolp(true), ExpiresAt: timep(now.Add(3 * 24 * time.Hour))},
			{ID: "vk-2", Name: "TeamTemplate", TeamID: strp("team-a"), IsActive: boolp(true), ExpiresAt: timep(now.Add(2 * 24 * time.Hour))},
			{ID: "vk-3", Name: "AlreadyExpired", UserID: strp("u-2"), IsActive: boolp(true), ExpiresAt: timep(now.Add(-time.Hour))},
			{ID: "vk-4", Name: "FarFuture", UserID: strp("u-1"), IsActive: boolp(true), ExpiresAt: timep(now.Add(30 * 24 * time.Hour))},
			{ID: "vk-5", Name: "Disabled", UserID: strp("u-1"), IsActive: boolp(false), ExpiresAt: timep(now.Add(time.Hour))},
			{ID: "vk-6", Name: "NoExpiry", UserID: strp("u-1"), IsActive: boolp(true)},
			// Team-owned legacy key with expired timestamp + no user -> team managers.
			{ID: "vk-7", Name: "LegacyTeamKey", TeamID: strp("team-a"), ExpiresAt: timep(now.Add(-2 * time.Hour))},
		},
	}
	job := NewVirtualKeyExpiryJob(store, nil)
	job.now = func() time.Time { return now }
	job.batchSize = 2 // force multiple keyset pages

	meta, err := job.Handle(context.Background(), tables.TableSidekiqJob{}, func(string) error { return nil })
	require.NoError(t, err)
	require.NotEmpty(t, meta)
	var parsed map[string]any
	require.NoError(t, json.Unmarshal([]byte(meta), &parsed))
	assert.Equal(t, float64(4), parsed["scanned"])
	assert.Equal(t, float64(6), parsed["notified"])
	assert.Equal(t, float64(0), parsed["deduped"])

	notes := store.snapshot()
	require.Len(t, notes, 6)
	byKey := map[string][]tables.TableNotification{}
	for _, n := range notes {
		require.NotNil(t, n.TargetID)
		require.NotNil(t, n.UserID)
		require.NotNil(t, n.Link)
		assert.Equal(t, VirtualKeyExpiryNotificationKind, n.Kind)
		assert.Equal(t, tables.NotificationAudienceUser, n.Audience)
		assert.True(t, strings.HasPrefix(*n.Link, "/"))
		assert.NotContains(t, n.Title, "SecretNameSENTINEL")
		assert.NotContains(t, n.Body, "SecretNameSENTINEL")
		assert.NotContains(t, strings.ToLower(n.Title+n.Body), "password")
		assert.NotContains(t, strings.ToLower(n.Title+n.Body), "token")
		byKey[*n.TargetID] = append(byKey[*n.TargetID], n)
	}
	// Member VK -> owning member only.
	require.Len(t, byKey["vk-1"], 1)
	assert.Equal(t, "u-1", *byKey["vk-1"][0].UserID)
	assert.Equal(t, "/member/keys", *byKey["vk-1"][0].Link)
	assert.Equal(t, "team-a", *byKey["vk-1"][0].TeamID)
	// Team-owned VK -> active owner + admin only (not member/removed), deduped.
	require.Len(t, byKey["vk-2"], 2)
	var teamRecipients []string
	for _, n := range byKey["vk-2"] {
		teamRecipients = append(teamRecipients, *n.UserID)
	}
	sort.Strings(teamRecipients)
	assert.Equal(t, []string{"u-admin", "u-owner"}, teamRecipients)
	for _, n := range byKey["vk-2"] {
		assert.Equal(t, "/member/teams/team-a", *n.Link)
	}
	// Already-expired member key is included.
	require.Len(t, byKey["vk-3"], 1)
	assert.Equal(t, "u-2", *byKey["vk-3"][0].UserID)
	assert.Equal(t, "Virtual key expired", byKey["vk-3"][0].Title)
	// Legacy team key without is_active still counts as active (nil default) and expires.
	require.Len(t, byKey["vk-7"], 2)
	// Keyset pagination was used with the configured batch size.
	require.GreaterOrEqual(t, len(store.listCalls), 3)
	assert.Equal(t, 2, store.listCalls[0].limit)
	for i, call := range store.listCalls {
		if i > 0 {
			assert.NotEmpty(t, call.afterID)
		}
	}

	// Second run dedupes everything: no new rows, all skipped as deduped.
	meta2, err := job.Handle(context.Background(), tables.TableSidekiqJob{}, nil)
	require.NoError(t, err)
	var parsed2 map[string]any
	require.NoError(t, json.Unmarshal([]byte(meta2), &parsed2))
	assert.Equal(t, float64(0), parsed2["notified"])
	assert.Equal(t, float64(6), parsed2["deduped"])
	assert.Len(t, store.snapshot(), 6)
}

func TestVirtualKeyExpiryJobBestEffortAndListError(t *testing.T) {
	now := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)
	store := &fakeVirtualKeyExpiryStore{
		vks: []tables.TableVirtualKey{
			{ID: "vk-1", UserID: strp("u-1"), IsActive: boolp(true), ExpiresAt: timep(now.Add(time.Hour))},
		},
	}
	job := NewVirtualKeyExpiryJob(store, nil)
	job.now = func() time.Time { return now }

	// Per-row create failure is logged/counted, not returned as job failure.
	store.createErr = fmt.Errorf("insert failed")
	meta, err := job.Handle(context.Background(), tables.TableSidekiqJob{}, nil)
	require.NoError(t, err)
	var parsed map[string]any
	require.NoError(t, json.Unmarshal([]byte(meta), &parsed))
	assert.Equal(t, float64(1), parsed["failed"])
	assert.Equal(t, float64(0), parsed["notified"])

	// List failure fails the tick so sidekiq can retry.
	store.createErr = nil
	store.listErr = fmt.Errorf("db down")
	_, err = job.Handle(context.Background(), tables.TableSidekiqJob{}, nil)
	require.Error(t, err)

	// Enqueue helper validates runner/job.
	_, err = EnqueueVirtualKeyExpiryNow(nil, job)
	require.Error(t, err)
	_, err = EnqueueVirtualKeyExpiryNow(sidekiq.New(nil, nil, 1, ""), nil)
	require.Error(t, err)
}
