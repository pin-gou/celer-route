package governance

import (
	"context"
	"path/filepath"
	"sync"
	"testing"
	"time"

	bifrost "github.com/pin-gou/celer-route/core"
	"github.com/pin-gou/celer-route/core/schemas"
	"github.com/pin-gou/celer-route/framework/configstore"
	configstoreTables "github.com/pin-gou/celer-route/framework/configstore/tables"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func newSQLiteConfigStoreForQuotaTest(t *testing.T) configstore.ConfigStore {
	t.Helper()
	ctx := context.Background()
	store, err := configstore.NewConfigStore(ctx, &configstore.Config{
		Enabled: true,
		Type:    configstore.ConfigStoreTypeSQLite,
		Config:  &configstore.SQLiteConfig{Path: filepath.Join(t.TempDir(), "quota.db")},
	}, NewMockLogger())
	require.NoError(t, err)
	t.Cleanup(func() { _ = store.Close(ctx) })
	return store
}

func seedQuotaTeamAndMember(t *testing.T, store configstore.ConfigStore, teamID, userID, status string) {
	t.Helper()
	ctx := context.Background()
	now := time.Now().UTC()
	if _, err := store.GetTeam(ctx, teamID); err != nil {
		require.NoError(t, store.CreateTeam(ctx, &configstoreTables.TableTeam{
			ID: teamID, Name: teamID, CreatedAt: now, UpdatedAt: now,
		}))
	}
	require.NoError(t, store.CreateUser(ctx, &configstoreTables.TableUser{
		ID: userID, Email: userID + "@example.com", DisplayName: userID,
		Status: configstoreTables.UserStatusActive, Role: configstoreTables.UserRoleMember,
		CreatedAt: now, UpdatedAt: now,
	}))
	require.NoError(t, store.CreateTeamMember(ctx, &configstoreTables.TableTeamMember{
		ID: teamID + "-" + userID, TeamID: teamID, UserID: userID,
		RoleInTeam: configstoreTables.TeamMemberRoleMember, Status: status,
		JoinedAt: now, CreatedAt: now, UpdatedAt: now,
	}))
}

func newQuotaTestPlugin(store *LocalGovernanceStore) *GovernancePlugin {
	logger := NewMockLogger()
	return &GovernancePlugin{
		logger:   logger,
		store:    store,
		resolver: NewBudgetResolver(store, nil, logger, nil),
	}
}

func memberVKForTeam(id, value, teamID, userID string) *configstoreTables.TableVirtualKey {
	vk := buildVirtualKey(id, value, "Member VK", true)
	vk.UserID = bifrost.Ptr(userID)
	vk.ScopeTeamID = bifrost.Ptr(teamID)
	vk.ProviderConfigs = []configstoreTables.TableVirtualKeyProviderConfig{
		buildProviderConfig("openai", []string{"*"}),
	}
	return vk
}

func TestTeamMemberQuotaEnforcedAndAttributedToTeamUser(t *testing.T) {
	ctx := context.Background()
	teamA := buildTeam("team-a", "Team A", nil)
	teamB := buildTeam("team-b", "Team B", nil)
	vkA := memberVKForTeam("vk-a", "sk-bf-member-a", "team-a", "user-1")
	vkB := memberVKForTeam("vk-b", "sk-bf-member-b", "team-b", "user-1")

	store, err := NewLocalGovernanceStore(ctx, NewMockLogger(), nil, &configstore.GovernanceConfig{
		VirtualKeys: []configstoreTables.TableVirtualKey{*vkA, *vkB},
		Teams:       []configstoreTables.TableTeam{*teamA, *teamB},
	}, nil)
	require.NoError(t, err)

	now := time.Now().UTC()
	store.UpsertTeamMemberQuotaInMemory(ctx, &configstoreTables.TableTeamMemberQuota{
		ID: "quota-a", TeamID: "team-a", UserID: "user-1",
		MaxLimit: 10, ResetDuration: "1d", CreatedAt: now, LastReset: now,
	})
	plugin := newQuotaTestPlugin(store)

	evaluate := func(vkValue string) (*EvaluationResult, *schemas.BifrostError) {
		return plugin.EvaluateGovernanceRequest(schemas.NewBifrostContext(ctx, schemas.NoDeadline), &EvaluationRequest{
			VirtualKey: vkValue, Provider: schemas.OpenAI, Model: "gpt-4o",
		}, schemas.ChatCompletionRequest)
	}

	// Under limit -> allowed.
	res, berr := evaluate("sk-bf-member-a")
	require.Nil(t, berr)
	assert.Equal(t, DecisionAllow, res.Decision)

	// Other team has no quota -> unaffected by team-a usage.
	require.NoError(t, store.UpdateTeamMemberQuotaUsageInMemory(ctx, "team-a", "user-1", 10))
	require.NoError(t, store.UpdateTeamMemberQuotaUsageInMemory(ctx, "team-b", "user-1", 999))

	// team-a quota exhausted -> 402 budget exceeded, same semantics as budgets.
	res, berr = evaluate("sk-bf-member-a")
	require.NotNil(t, berr)
	assert.Equal(t, DecisionBudgetExceeded, res.Decision)
	require.NotNil(t, berr.StatusCode)
	assert.Equal(t, 402, *berr.StatusCode)
	assert.Contains(t, berr.Error.Message, "budget exceeded")

	// Team-b quota is a separate row; bumping it only affects team-b. Remove
	// team-b quota in memory to prove team-a still owns its own counter.
	store.DeleteTeamMemberQuotaInMemory(ctx, "team-b", "user-1")
	res, berr = evaluate("sk-bf-member-b")
	require.Nil(t, berr)
	assert.Equal(t, DecisionAllow, res.Decision)

	// Deleting team-a quota returns to original behavior immediately.
	store.DeleteTeamMemberQuotaInMemory(ctx, "team-a", "user-1")
	res, berr = evaluate("sk-bf-member-a")
	require.Nil(t, berr)
	assert.Equal(t, DecisionAllow, res.Decision)
}

func TestTeamMemberQuotaNoRowAndNoUserAttributionUnchanged(t *testing.T) {
	ctx := context.Background()
	team := buildTeam("team-a", "Team A", nil)
	vk := memberVKForTeam("vk-a", "sk-bf-member-a", "team-a", "user-1")

	store, err := NewLocalGovernanceStore(ctx, NewMockLogger(), nil, &configstore.GovernanceConfig{
		VirtualKeys: []configstoreTables.TableVirtualKey{*vk},
		Teams:       []configstoreTables.TableTeam{*team},
	}, nil)
	require.NoError(t, err)
	plugin := newQuotaTestPlugin(store)

	// No quota row configured -> original behavior.
	res, berr := plugin.EvaluateGovernanceRequest(schemas.NewBifrostContext(ctx, schemas.NoDeadline), &EvaluationRequest{
		VirtualKey: "sk-bf-member-a", Provider: schemas.OpenAI, Model: "gpt-4o",
	}, schemas.ChatCompletionRequest)
	require.Nil(t, berr)
	assert.Equal(t, DecisionAllow, res.Decision)

	// Even if a quota exists, a VK without UserID has no member attribution and
	// must not be metered by a team-member quota.
	anonymousVK := buildVirtualKey("vk-anon", "sk-bf-anon", "Team VK", true)
	anonymousVK.TeamID = bifrost.Ptr("team-a")
	anonymousVK.ProviderConfigs = []configstoreTables.TableVirtualKeyProviderConfig{
		buildProviderConfig("openai", []string{"*"}),
	}
	store.storeVirtualKey("sk-bf-anon", anonymousVK)
	store.UpsertTeamMemberQuotaInMemory(ctx, &configstoreTables.TableTeamMemberQuota{
		ID: "quota-a", TeamID: "team-a", UserID: "user-1",
		MaxLimit: 1, ResetDuration: "1d", CurrentUsage: 100, CreatedAt: time.Now().UTC(), LastReset: time.Now().UTC(),
	})
	res, berr = plugin.EvaluateGovernanceRequest(schemas.NewBifrostContext(ctx, schemas.NoDeadline), &EvaluationRequest{
		VirtualKey: "sk-bf-anon", Provider: schemas.OpenAI, Model: "gpt-4o",
	}, schemas.ChatCompletionRequest)
	require.Nil(t, berr)
	assert.Equal(t, DecisionAllow, res.Decision)
}

func TestTeamMemberQuotaAndedWithPersonalQuota(t *testing.T) {
	ctx := context.Background()
	team := buildTeam("team-a", "Team A", nil)
	vk := memberVKForTeam("vk-a", "sk-bf-member-a", "team-a", "user-1")

	personalBudget := buildBudgetWithUsage("personal-budget", 5, 5, "1d") // exhausted
	scopeID := "user-1"
	mc := &configstoreTables.TableModelConfig{
		ID:        "user-quota-mc",
		ModelName: configstoreTables.ModelConfigAllModels,
		Scope:     configstoreTables.ModelConfigScopeUser,
		ScopeID:   &scopeID,
		Budgets:   []configstoreTables.TableBudget{*personalBudget},
	}
	personalBudget.ModelConfigID = &mc.ID

	store, err := NewLocalGovernanceStore(ctx, NewMockLogger(), nil, &configstore.GovernanceConfig{
		VirtualKeys:  []configstoreTables.TableVirtualKey{*vk},
		Teams:        []configstoreTables.TableTeam{*team},
		ModelConfigs: []configstoreTables.TableModelConfig{*mc},
		Budgets:      []configstoreTables.TableBudget{*personalBudget},
	}, nil)
	require.NoError(t, err)
	store.UpsertTeamMemberQuotaInMemory(ctx, &configstoreTables.TableTeamMemberQuota{
		ID: "quota-a", TeamID: "team-a", UserID: "user-1",
		MaxLimit: 100, ResetDuration: "1d", CurrentUsage: 0,
		CreatedAt: time.Now().UTC(), LastReset: time.Now().UTC(),
	})
	plugin := newQuotaTestPlugin(store)

	// Personal total exhausted while team member quota has room -> rejected.
	res, berr := plugin.EvaluateGovernanceRequest(schemas.NewBifrostContext(ctx, schemas.NoDeadline), &EvaluationRequest{
		VirtualKey: "sk-bf-member-a", Provider: schemas.OpenAI, Model: "gpt-4o",
	}, schemas.ChatCompletionRequest)
	require.NotNil(t, berr, "personal total exhaustion must still reject")
	assert.Equal(t, DecisionBudgetExceeded, res.Decision)

	// With personal total reset and team quota exhausted -> rejected by team step.
	store.ResetBudgetUsageInMemory(ctx, "personal-budget")
	require.NoError(t, store.UpdateTeamMemberQuotaUsageInMemory(ctx, "team-a", "user-1", 100))
	res, berr = plugin.EvaluateGovernanceRequest(schemas.NewBifrostContext(ctx, schemas.NoDeadline), &EvaluationRequest{
		VirtualKey: "sk-bf-member-a", Provider: schemas.OpenAI, Model: "gpt-4o",
	}, schemas.ChatCompletionRequest)
	require.NotNil(t, berr)
	assert.Equal(t, DecisionBudgetExceeded, res.Decision)
	assert.Contains(t, berr.Error.Message, "budget exceeded")
}

func TestTeamMemberQuotaUsageTrackerAttribution(t *testing.T) {
	ctx := context.Background()
	teamA := buildTeam("team-a", "Team A", nil)
	teamB := buildTeam("team-b", "Team B", nil)
	vkA := memberVKForTeam("vk-a", "sk-bf-member-a", "team-a", "user-1")
	store, err := NewLocalGovernanceStore(ctx, NewMockLogger(), nil, &configstore.GovernanceConfig{
		VirtualKeys: []configstoreTables.TableVirtualKey{*vkA},
		Teams:       []configstoreTables.TableTeam{*teamA, *teamB},
	}, nil)
	require.NoError(t, err)
	now := time.Now().UTC()
	store.UpsertTeamMemberQuotaInMemory(ctx, &configstoreTables.TableTeamMemberQuota{
		ID: "quota-a", TeamID: "team-a", UserID: "user-1", MaxLimit: 100, ResetDuration: "1d",
		CreatedAt: now, LastReset: now,
	})
	store.UpsertTeamMemberQuotaInMemory(ctx, &configstoreTables.TableTeamMemberQuota{
		ID: "quota-b", TeamID: "team-b", UserID: "user-1", MaxLimit: 100, ResetDuration: "1d",
		CreatedAt: now, LastReset: now,
	})

	logger := NewMockLogger()
	resolver := NewBudgetResolver(store, nil, logger, nil)
	tracker := NewUsageTracker(ctx, store, resolver, nil, logger)
	t.Cleanup(func() { _ = tracker.Cleanup() })

	tracker.UpdateUsage(ctx, &UsageUpdate{
		VirtualKey: "sk-bf-member-a", Provider: schemas.OpenAI, Model: "gpt-4o",
		Success: true, Cost: 3.5, UserID: "user-1",
	})
	gotA := store.GetTeamMemberQuota("team-a", "user-1")
	require.NotNil(t, gotA)
	assert.Equal(t, 3.5, gotA.CurrentUsage)
	gotB := store.GetTeamMemberQuota("team-b", "user-1")
	require.NotNil(t, gotB)
	assert.Equal(t, 0.0, gotB.CurrentUsage, "other team quota must be untouched")

	// MCP / model-less requests are not metered by team member quotas.
	tracker.UpdateUsage(ctx, &UsageUpdate{
		VirtualKey: "sk-bf-member-a", Success: true, Cost: 2, UserID: "user-1",
	})
	gotA = store.GetTeamMemberQuota("team-a", "user-1")
	require.NotNil(t, gotA)
	assert.Equal(t, 3.5, gotA.CurrentUsage)
}

func TestTeamMemberQuotaResetWindowAndPersistence(t *testing.T) {
	ctx := context.Background()
	cfg := newSQLiteConfigStoreForQuotaTest(t)
	seedQuotaTeamAndMember(t, cfg, "team-a", "user-1", configstoreTables.TeamMemberStatusActive)

	anchor := time.Now().UTC().Add(-2 * time.Hour)
	require.NoError(t, cfg.CreateTeamMemberQuota(ctx, &configstoreTables.TableTeamMemberQuota{
		ID: "quota-a", TeamID: "team-a", UserID: "user-1",
		MaxLimit: 1, ResetDuration: "1h", CurrentUsage: 5,
		CreatedAt: anchor, LastReset: anchor, UpdatedAt: anchor,
	}))

	store, err := NewLocalGovernanceStore(ctx, NewMockLogger(), cfg, nil, nil)
	require.NoError(t, err)
	require.NotNil(t, store.GetTeamMemberQuota("team-a", "user-1"), "active membership quota should load")

	// Window elapsed: CheckTeamMemberQuota skips expired (permissive until sweep),
	// and bumping usage rolls the counter into the new window.
	decision, err := store.CheckTeamMemberQuota(ctx, "team-a", "user-1", &EvaluationRequest{}, nil)
	require.NoError(t, err)
	assert.Equal(t, DecisionAllow, decision)
	require.NoError(t, store.UpdateTeamMemberQuotaUsageInMemory(ctx, "team-a", "user-1", 2))
	got := store.GetTeamMemberQuota("team-a", "user-1")
	require.NotNil(t, got)
	assert.Equal(t, 2.0, got.CurrentUsage, "rollover must clear prior window usage before adding cost")
	assert.True(t, got.LastReset.After(anchor), "window boundary must advance deterministically")

	require.NoError(t, store.DumpTeamMemberQuotas(ctx))
	persisted, err := cfg.GetTeamMemberQuota(ctx, "team-a", "user-1")
	require.NoError(t, err)
	require.NotNil(t, persisted)
	assert.Equal(t, 2.0, persisted.CurrentUsage)
	assert.True(t, persisted.LastReset.Equal(got.LastReset))

	// Ticker reset path persists a zeroed counter + new boundary. Simulate an
	// elapsed window by rewinding the in-memory + DB boundary to the anchor.
	stale := *got
	stale.CurrentUsage = 9
	stale.LastReset = anchor
	store.teamMemberQuotas.Store(teamMemberQuotaKey("team-a", "user-1"), &stale)
	_ = stale
	require.NoError(t, cfg.(*configstore.RDBConfigStore).DB().
		Session(&gorm.Session{SkipHooks: true}).
		Model(&configstoreTables.TableTeamMemberQuota{}).
		Where("id = ?", "quota-a").
		Updates(map[string]any{"current_usage": 9, "last_reset": anchor}).Error)
	reset := store.ResetExpiredTeamMemberQuotasInMemory(ctx)
	require.Len(t, reset, 1)
	require.NoError(t, store.ResetExpiredTeamMemberQuotas(ctx, reset))
	persisted, err = cfg.GetTeamMemberQuota(ctx, "team-a", "user-1")
	require.NoError(t, err)
	assert.Equal(t, 0.0, persisted.CurrentUsage)
	assert.True(t, persisted.LastReset.After(anchor))
}

func TestTeamMemberQuotaLoadSkipsInactiveMembersAndDeletedTeams(t *testing.T) {
	ctx := context.Background()
	cfg := newSQLiteConfigStoreForQuotaTest(t)
	seedQuotaTeamAndMember(t, cfg, "team-a", "user-removed", configstoreTables.TeamMemberStatusRemoved)
	seedQuotaTeamAndMember(t, cfg, "team-a", "user-active", configstoreTables.TeamMemberStatusActive)

	now := time.Now().UTC()
	for _, q := range []*configstoreTables.TableTeamMemberQuota{
		{ID: "q-removed", TeamID: "team-a", UserID: "user-removed", MaxLimit: 10, ResetDuration: "1d", CreatedAt: now, LastReset: now, UpdatedAt: now},
		{ID: "q-active", TeamID: "team-a", UserID: "user-active", MaxLimit: 20, ResetDuration: "1d", CreatedAt: now, LastReset: now, UpdatedAt: now},
	} {
		require.NoError(t, cfg.CreateTeamMemberQuota(ctx, q))
	}

	store, err := NewLocalGovernanceStore(ctx, NewMockLogger(), cfg, nil, nil)
	require.NoError(t, err)
	assert.Nil(t, store.GetTeamMemberQuota("team-a", "user-removed"), "removed member quota must not be effective")
	assert.NotNil(t, store.GetTeamMemberQuota("team-a", "user-active"), "active member quota should load")

	// Making the membership active again + reloading installs the retained row.
	require.NoError(t, cfg.UpdateTeamMemberStatus(ctx, "team-a", "user-removed", configstoreTables.TeamMemberStatusActive))
	reloaded, err := cfg.GetTeamMemberQuota(ctx, "team-a", "user-removed")
	require.NoError(t, err)
	store.UpsertTeamMemberQuotaInMemory(ctx, reloaded)
	assert.NotNil(t, store.GetTeamMemberQuota("team-a", "user-removed"))

	// Team deletion evicts every quota for the team from the hot path.
	store.DeleteTeamInMemory(ctx, "team-a")
	assert.Nil(t, store.GetTeamMemberQuota("team-a", "user-active"))
}

func TestTeamMemberQuotaConcurrentBumpNoLostIncrements(t *testing.T) {
	ctx := context.Background()
	store := newStandaloneStore(t)
	now := time.Now().UTC()
	store.UpsertTeamMemberQuotaInMemory(ctx, &configstoreTables.TableTeamMemberQuota{
		ID: "quota-a", TeamID: "team-a", UserID: "user-1", MaxLimit: 1_000_000, ResetDuration: "24h",
		CreatedAt: now, LastReset: now,
	})

	const goroutines = 256
	const perGoroutine = 50
	const cost = 1.0
	expected := float64(goroutines * perGoroutine)
	var wg sync.WaitGroup
	wg.Add(goroutines)
	for i := 0; i < goroutines; i++ {
		go func() {
			defer wg.Done()
			for j := 0; j < perGoroutine; j++ {
				assert.NoError(t, store.UpdateTeamMemberQuotaUsageInMemory(ctx, "team-a", "user-1", cost))
			}
		}()
	}
	wg.Wait()

	got := store.GetTeamMemberQuota("team-a", "user-1")
	require.NotNil(t, got)
	assert.Equal(t, expected, got.CurrentUsage, "concurrent increments must not be dropped")
}
