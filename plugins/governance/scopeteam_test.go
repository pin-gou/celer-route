package governance

import (
	"context"
	"testing"

	bifrost "github.com/pin-gou/celer-route/core"
	"github.com/pin-gou/celer-route/core/schemas"
	"github.com/pin-gou/celer-route/framework/configstore"
	configstoreTables "github.com/pin-gou/celer-route/framework/configstore/tables"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// newScopeTeamMemberVK builds a member-owned virtual key that inherits its
// governance from teamID through scope_team_id. The gorm Team relation is
// deliberately left nil: that is exactly the shape a member VK has after being
// loaded from the database, because gorm joins on team_id, not scope_team_id.
func newScopeTeamMemberVK(id, value, teamID string) *configstoreTables.TableVirtualKey {
	vk := buildVirtualKey(id, value, "Member VK", true)
	vk.UserID = bifrost.Ptr("member-1")
	vk.ScopeTeamID = bifrost.Ptr(teamID)
	vk.ProviderConfigs = []configstoreTables.TableVirtualKeyProviderConfig{
		buildProviderConfig("openai", []string{"*"}),
	}
	return vk
}

// TestScopeTeamMemberVKInheritsTeamBudgetsAndRateLimits is invariant #1: a
// member-owned VK carrying scope_team_id must be charged against the team's
// budgets/rate limits (and the team's customer) even though it owns no team.
func TestScopeTeamMemberVKInheritsTeamBudgetsAndRateLimits(t *testing.T) {
	teamBudget := buildBudgetWithUsage("team-budget", 100.0, 0.0, "1d")
	customerBudget := buildBudgetWithUsage("customer-budget", 500.0, 0.0, "1d")
	teamRL := buildRateLimitWithUsage("team-rl", 1000, 0, 1000, 0)
	customerRL := buildRateLimitWithUsage("customer-rl", 1000, 0, 1000, 0)

	team := buildTeam("team1", "Team 1", teamBudget)
	team.RateLimitID = &teamRL.ID
	team.RateLimit = teamRL
	customer := buildCustomer("customer1", "Customer 1", customerBudget)
	customer.RateLimitID = &customerRL.ID
	customer.RateLimit = customerRL
	team.CustomerID = &customer.ID
	team.Customer = customer

	vk := newScopeTeamMemberVK("vk-member", "sk-bf-member", team.ID)

	store, err := NewLocalGovernanceStore(context.Background(), NewMockLogger(), nil, &configstore.GovernanceConfig{
		VirtualKeys: []configstoreTables.TableVirtualKey{*vk},
		Teams:       []configstoreTables.TableTeam{*team},
		Customers:   []configstoreTables.TableCustomer{*customer},
		Budgets:     []configstoreTables.TableBudget{*teamBudget, *customerBudget},
		RateLimits:  []configstoreTables.TableRateLimit{*teamRL, *customerRL},
	}, nil)
	require.NoError(t, err)

	ctx := context.Background()
	stored, ok := store.GetVirtualKey(ctx, "sk-bf-member")
	require.True(t, ok)
	require.Nil(t, stored.Team, "scope-team VK must not carry a gorm Team relation")
	require.NotNil(t, stored.UserID)
	require.Nil(t, stored.TeamID)

	entityBudgets := store.collectBudgetsFromHierarchy(ctx, stored, schemas.OpenAI)
	require.Len(t, entityBudgets["Team"], 1, "team budget must be collected for a scope-team VK")
	assert.Equal(t, "team-budget", entityBudgets["Team"][0].ID)
	require.Len(t, entityBudgets["Customer"], 1, "team's customer budget must be collected too")
	assert.Equal(t, "customer-budget", entityBudgets["Customer"][0].ID)

	entityRateLimits := store.collectRateLimitsFromHierarchy(ctx, stored, schemas.OpenAI)
	require.Len(t, entityRateLimits["Team"], 1, "team rate limit must be collected for a scope-team VK")
	assert.Equal(t, "team-rl", entityRateLimits["Team"][0].ID)
	require.Len(t, entityRateLimits["Customer"], 1)

	verify := func(t *testing.T) {
		t.Helper()
		decision, err := store.CheckVirtualKeyBudget(ctx, stored, &EvaluationRequest{Provider: schemas.OpenAI}, nil)
		require.Error(t, err, "team budget is exhausted; the member VK must be rejected")
		assert.Equal(t, DecisionBudgetExceeded, decision)
		assert.Contains(t, err.Error(), "Team budget exceeded")
	}

	// Under limit → allowed.
	_, err = store.CheckVirtualKeyBudget(ctx, stored, &EvaluationRequest{Provider: schemas.OpenAI}, nil)
	require.NoError(t, err, "team budget has room; the member VK must pass")

	// Consuming the team's whole budget through the VK update path must trip the
	// same hierarchy the request path reads.
	require.NoError(t, store.UpdateVirtualKeyBudgetUsageInMemory(ctx, stored, schemas.OpenAI, 100.0))
	verify(t)

	// Rate-limit counterpart.
	require.NoError(t, store.UpdateVirtualKeyRateLimitUsageInMemory(ctx, stored, schemas.OpenAI, 1000, true, false))
	decision, err := store.CheckVirtualKeyRateLimit(ctx, stored, &EvaluationRequest{Provider: schemas.OpenAI}, nil, nil)
	require.Error(t, err)
	assert.Equal(t, DecisionTokenLimited, decision)
	assert.Contains(t, err.Error(), "Team")
}

// TestScopeTeamMemberVKTeamBudgetEnforcedByResolvers is invariant #2: both the
// team step (EvaluateTeamRequest) and the full pipeline reject a member VK whose
// inherited team budget is exhausted.
func TestScopeTeamMemberVKTeamBudgetEnforcedByResolvers(t *testing.T) {
	teamBudget := buildBudgetWithUsage("team-budget", 50.0, 100.0, "1d") // already exceeded
	team := buildTeam("team1", "Team 1", teamBudget)
	vk := newScopeTeamMemberVK("vk-member", "sk-bf-member", team.ID)

	logger := NewMockLogger()
	store, err := NewLocalGovernanceStore(context.Background(), logger, nil, &configstore.GovernanceConfig{
		VirtualKeys: []configstoreTables.TableVirtualKey{*vk},
		Teams:       []configstoreTables.TableTeam{*team},
		Budgets:     []configstoreTables.TableBudget{*teamBudget},
	}, nil)
	require.NoError(t, err)

	p := &GovernancePlugin{
		logger:   logger,
		store:    store,
		resolver: NewBudgetResolver(store, nil, logger, nil),
	}

	stored, ok := store.GetVirtualKey(context.Background(), "sk-bf-member")
	require.True(t, ok)
	teamID := stored.EffectiveTeamID()
	require.NotNil(t, teamID)
	require.Equal(t, "team1", *teamID)

	t.Run("team step evaluates the inherited team", func(t *testing.T) {
		ctx := schemas.NewBifrostContext(context.Background(), schemas.NoDeadline)
		result := p.resolver.EvaluateTeamRequest(ctx, *teamID, &EvaluationRequest{Provider: schemas.OpenAI})
		require.NotNil(t, result)
		assert.Equal(t, DecisionBudgetExceeded, result.Decision)
		assert.Contains(t, result.Reason, "Team-level budget exceeded")
	})

	t.Run("full governance pipeline rejects the request", func(t *testing.T) {
		ctx := schemas.NewBifrostContext(context.Background(), schemas.NoDeadline)
		result, bifrostErr := p.EvaluateGovernanceRequest(ctx, &EvaluationRequest{
			VirtualKey: "sk-bf-member",
			Provider:   schemas.OpenAI,
			Model:      "gpt-4o",
		}, schemas.ChatCompletionRequest)
		require.NotNil(t, bifrostErr, "an over-budget decision must surface an error")
		require.NotNil(t, bifrostErr.StatusCode)
		assert.Equal(t, 402, *bifrostErr.StatusCode)
		require.NotNil(t, result)
		assert.Equal(t, DecisionBudgetExceeded, result.Decision)
	})
}

// TestScopeTeamMemberVKInheritsTeamModelPolicy is invariant #3: the team ACL is
// an upper bound even when the VK allowlist permits the model.
func TestScopeTeamMemberVKInheritsTeamModelPolicy(t *testing.T) {
	logger := NewMockLogger()
	store, err := NewLocalGovernanceStore(context.Background(), logger, nil, &configstore.GovernanceConfig{}, nil)
	require.NoError(t, err)
	store.UpsertTeamModelPolicy(&configstoreTables.TableTeamModelPolicy{
		TeamID:        "team1",
		Provider:      "openai",
		AllowedModels: []string{"gpt-4o"},
	})
	resolver := NewBudgetResolver(store, nil, logger, nil)

	vk := buildVirtualKey("vk-member", "sk-bf-member", "Member VK", true)
	vk.UserID = bifrost.Ptr("member-1")
	vk.ScopeTeamID = bifrost.Ptr("team1")
	vk.ProviderConfigs = []configstoreTables.TableVirtualKeyProviderConfig{
		buildProviderConfig("openai", []string{"gpt-4o", "o1"}),
	}

	assert.True(t, resolver.isModelAllowed(vk, schemas.OpenAI, "gpt-4o"),
		"model allowed by both VK and inherited team policy")
	assert.False(t, resolver.isModelAllowed(vk, schemas.OpenAI, "o1"),
		"VK allows o1 but the inherited team policy does not — intersection must block")
}

// TestScopeTeamMemberVKStampsTeamContext is invariant #4: logs.team_id comes
// from the governance context, so a member VK must publish its scope team (and
// the team's customer) exactly like a team-owned VK.
func TestScopeTeamMemberVKStampsTeamContext(t *testing.T) {
	customer := buildCustomer("customer1", "Customer 1", nil)
	team := buildTeam("team1", "Team 1", nil)
	team.CustomerID = &customer.ID
	team.Customer = customer
	vk := newScopeTeamMemberVK("vk-member", "sk-bf-member", team.ID)

	logger := NewMockLogger()
	store, err := NewLocalGovernanceStore(context.Background(), logger, nil, &configstore.GovernanceConfig{
		VirtualKeys: []configstoreTables.TableVirtualKey{*vk},
		Teams:       []configstoreTables.TableTeam{*team},
		Customers:   []configstoreTables.TableCustomer{*customer},
	}, nil)
	require.NoError(t, err)

	assertScopeTeam := func(t *testing.T, ctx *schemas.BifrostContext) {
		t.Helper()
		teamID, _ := ctx.Value(schemas.BifrostContextKeyGovernanceTeamID).(string)
		teamName, _ := ctx.Value(schemas.BifrostContextKeyGovernanceTeamName).(string)
		customerID, _ := ctx.Value(schemas.BifrostContextKeyGovernanceCustomerID).(string)
		customerName, _ := ctx.Value(schemas.BifrostContextKeyGovernanceCustomerName).(string)
		assert.Equal(t, "team1", teamID)
		assert.Equal(t, "Team 1", teamName)
		assert.Equal(t, "customer1", customerID)
		assert.Equal(t, "Customer 1", customerName)
	}

	t.Run("EvaluateVirtualKeyRequest", func(t *testing.T) {
		ctx := schemas.NewBifrostContext(context.Background(), schemas.NoDeadline)
		resolver := NewBudgetResolver(store, nil, logger, nil)
		result := resolver.EvaluateVirtualKeyRequest(ctx, "sk-bf-member", schemas.OpenAI, "gpt-4o", schemas.ChatCompletionRequest, true)
		require.Equal(t, DecisionAllow, result.Decision)
		assertScopeTeam(t, ctx)
	})

	t.Run("stampGovernanceCtxFromVK", func(t *testing.T) {
		stored, ok := store.GetVirtualKey(context.Background(), "sk-bf-member")
		require.True(t, ok)
		ctx := schemas.NewBifrostContext(context.Background(), schemas.NoDeadline)
		stampGovernanceCtxFromVK(ctx, store, stored)
		assertScopeTeam(t, ctx)
	})
}

// TestScopeTeamTeamIDWinsOverScopeTeamID is invariant #5: when both columns are
// present the owned team governs, preserving the pre-P3a semantics.
func TestScopeTeamTeamIDWinsOverScopeTeamID(t *testing.T) {
	ownedBudget := buildBudgetWithUsage("owned-team-budget", 100.0, 0.0, "1d")
	scopeBudget := buildBudgetWithUsage("scope-team-budget", 100.0, 0.0, "1d")

	ownedTeam := buildTeam("team-owned", "Owned Team", ownedBudget)
	scopeTeam := buildTeam("team-scope", "Scope Team", scopeBudget)

	vk := buildVirtualKey("vk-both", "sk-bf-both", "Both Teams VK", true)
	vk.TeamID = &ownedTeam.ID
	vk.ScopeTeamID = &scopeTeam.ID
	vk.Team = ownedTeam
	vk.ProviderConfigs = []configstoreTables.TableVirtualKeyProviderConfig{
		buildProviderConfig("openai", []string{"gpt-4o"}),
	}

	logger := NewMockLogger()
	store, err := NewLocalGovernanceStore(context.Background(), logger, nil, &configstore.GovernanceConfig{
		VirtualKeys: []configstoreTables.TableVirtualKey{*vk},
		Teams:       []configstoreTables.TableTeam{*ownedTeam, *scopeTeam},
		Budgets:     []configstoreTables.TableBudget{*ownedBudget, *scopeBudget},
	}, nil)
	require.NoError(t, err)
	// The scope team's ACL denies gpt-4o; the owned team has no policy. TeamID
	// must win, so the model stays allowed.
	store.UpsertTeamModelPolicy(&configstoreTables.TableTeamModelPolicy{
		TeamID:        "team-scope",
		Provider:      "openai",
		AllowedModels: []string{"gpt-4o-mini"},
	})

	stored, ok := store.GetVirtualKey(context.Background(), "sk-bf-both")
	require.True(t, ok)
	require.Equal(t, "team-owned", *stored.EffectiveTeamID())

	entityBudgets := store.collectBudgetsFromHierarchy(context.Background(), stored, schemas.OpenAI)
	require.Len(t, entityBudgets["Team"], 1)
	assert.Equal(t, "owned-team-budget", entityBudgets["Team"][0].ID,
		"the owned team's budget governs, not the scope team's")

	resolver := NewBudgetResolver(store, nil, logger, nil)
	assert.True(t, resolver.isModelAllowed(stored, schemas.OpenAI, "gpt-4o"),
		"the owned team has no policy; the scope team's deny must not apply")

	ctx := schemas.NewBifrostContext(context.Background(), schemas.NoDeadline)
	resolver.EvaluateVirtualKeyRequest(ctx, "sk-bf-both", schemas.OpenAI, "gpt-4o", schemas.ChatCompletionRequest, true)
	teamID, _ := ctx.Value(schemas.BifrostContextKeyGovernanceTeamID).(string)
	assert.Equal(t, "team-owned", teamID)
}

// TestScopeTeamMemberVKWithoutScopeTeamIsUnchanged is invariant #6: a member VK
// with no scope_team_id behaves exactly as it did before P3a — no inherited
// budgets, rate limits, model policy or team attribution.
func TestScopeTeamMemberVKWithoutScopeTeamIsUnchanged(t *testing.T) {
	teamBudget := buildBudgetWithUsage("team-budget", 10.0, 100.0, "1d") // exhausted
	team := buildTeam("team1", "Team 1", teamBudget)
	teamRL := buildRateLimitWithUsage("team-rl", 10, 100, 10, 100)
	team.RateLimitID = &teamRL.ID
	team.RateLimit = teamRL

	vk := buildVirtualKey("vk-member", "sk-bf-member", "Member VK", true)
	vk.UserID = bifrost.Ptr("member-1")
	vk.ProviderConfigs = []configstoreTables.TableVirtualKeyProviderConfig{
		buildProviderConfig("openai", []string{"gpt-4o"}),
	}

	logger := NewMockLogger()
	store, err := NewLocalGovernanceStore(context.Background(), logger, nil, &configstore.GovernanceConfig{
		VirtualKeys: []configstoreTables.TableVirtualKey{*vk},
		Teams:       []configstoreTables.TableTeam{*team},
		Budgets:     []configstoreTables.TableBudget{*teamBudget},
		RateLimits:  []configstoreTables.TableRateLimit{*teamRL},
	}, nil)
	require.NoError(t, err)
	store.UpsertTeamModelPolicy(&configstoreTables.TableTeamModelPolicy{
		TeamID:        "team1",
		Provider:      "openai",
		AllowedModels: []string{"gpt-4o-mini"},
	})

	stored, ok := store.GetVirtualKey(context.Background(), "sk-bf-member")
	require.True(t, ok)
	require.Nil(t, stored.EffectiveTeamID())

	entityBudgets := store.collectBudgetsFromHierarchy(context.Background(), stored, schemas.OpenAI)
	assert.Empty(t, entityBudgets["Team"], "no scope team means no inherited team budget")
	entityRateLimits := store.collectRateLimitsFromHierarchy(context.Background(), stored, schemas.OpenAI)
	assert.Empty(t, entityRateLimits["Team"], "no scope team means no inherited team rate limit")

	resolver := NewBudgetResolver(store, nil, logger, nil)
	assert.True(t, resolver.isModelAllowed(stored, schemas.OpenAI, "gpt-4o"),
		"the team ACL must not apply to a member VK with no scope team")

	ctx := schemas.NewBifrostContext(context.Background(), schemas.NoDeadline)
	resolver.EvaluateVirtualKeyRequest(ctx, "sk-bf-member", schemas.OpenAI, "gpt-4o", schemas.ChatCompletionRequest, true)
	teamID, _ := ctx.Value(schemas.BifrostContextKeyGovernanceTeamID).(string)
	assert.Empty(t, teamID, "no scope team means no team attribution")

	p := &GovernancePlugin{logger: logger, store: store, resolver: resolver}
	result, bifrostErr := p.EvaluateGovernanceRequest(ctx, &EvaluationRequest{
		VirtualKey: "sk-bf-member",
		Provider:   schemas.OpenAI,
		Model:      "gpt-4o",
	}, schemas.ChatCompletionRequest)
	require.Nil(t, bifrostErr)
	require.NotNil(t, result)
	assert.Equal(t, DecisionAllow, result.Decision,
		"an exhausted team budget must not leak onto a member VK with no scope team")
}

// TestScopeTeamTeamOwnedVKBehaviourUnchanged is invariant #7: the pre-P3a
// team-owned VK path still inherits budgets, ACL and attribution.
func TestScopeTeamTeamOwnedVKBehaviourUnchanged(t *testing.T) {
	teamBudget := buildBudgetWithUsage("team-budget", 50.0, 100.0, "1d") // exhausted
	team := buildTeam("team1", "Team 1", teamBudget)

	vkBudget := buildBudgetWithUsage("vk-budget", 1000.0, 0.0, "1d")
	vk := buildVirtualKeyWithBudget("vk-team", "sk-bf-team", "Team VK", vkBudget)
	vk.TeamID = &team.ID
	vk.Team = team

	logger := NewMockLogger()
	store, err := NewLocalGovernanceStore(context.Background(), logger, nil, &configstore.GovernanceConfig{
		VirtualKeys: []configstoreTables.TableVirtualKey{*vk},
		Teams:       []configstoreTables.TableTeam{*team},
		Budgets:     []configstoreTables.TableBudget{*teamBudget, *vkBudget},
	}, nil)
	require.NoError(t, err)

	stored, ok := store.GetVirtualKey(context.Background(), "sk-bf-team")
	require.True(t, ok)
	require.NotNil(t, stored.TeamID)
	require.Nil(t, stored.ScopeTeamID)
	require.Equal(t, "team1", *stored.EffectiveTeamID())

	entityBudgets := store.collectBudgetsFromHierarchy(context.Background(), stored, schemas.OpenAI)
	require.Len(t, entityBudgets["Team"], 1)
	assert.Equal(t, "team-budget", entityBudgets["Team"][0].ID)

	ctx := schemas.NewBifrostContext(context.Background(), schemas.NoDeadline)
	resolver := NewBudgetResolver(store, nil, logger, nil)
	result := resolver.EvaluateVirtualKeyRequest(ctx, "sk-bf-team", schemas.OpenAI, "gpt-4o", schemas.ChatCompletionRequest, false)
	require.NotNil(t, result)
	assert.Equal(t, DecisionBudgetExceeded, result.Decision,
		"the exhausted team budget still blocks a team-owned VK through the VK hierarchy")

	teamID, _ := ctx.Value(schemas.BifrostContextKeyGovernanceTeamID).(string)
	assert.Equal(t, "team1", teamID)
}

// TestScopeTeamBuildScopeChain is invariant #8: routing rules scoped to a team
// (and its customer) must match a member VK's request.
func TestScopeTeamBuildScopeChain(t *testing.T) {
	vk := newScopeTeamMemberVK("vk-member", "sk-bf-member", "team1")

	t.Run("team level is present with the scope team id", func(t *testing.T) {
		chain := buildScopeChain(vk, "")
		names := make(map[string]string, len(chain))
		for _, level := range chain {
			names[level.ScopeName] = level.ScopeID
		}
		assert.Equal(t, "team1", names["team"])
		assert.Equal(t, "vk-member", names["virtual_key"])
		assert.Equal(t, "", names["global"])
	})

	t.Run("customer level is resolved from the in-memory team", func(t *testing.T) {
		chain := buildScopeChainWithTeamCustomer(vk, "", "customer1")
		names := make(map[string]string, len(chain))
		for _, level := range chain {
			names[level.ScopeName] = level.ScopeID
		}
		assert.Equal(t, "team1", names["team"])
		assert.Equal(t, "customer1", names["customer"])
	})

	t.Run("team-owned VK keeps its preloaded customer relation", func(t *testing.T) {
		customer := buildCustomer("customer-owned", "Owned Customer", nil)
		team := buildTeam("team-owned", "Owned Team", nil)
		team.Customer = customer
		owned := buildVirtualKey("vk-owned", "sk-bf-owned", "Owned VK", true)
		owned.TeamID = &team.ID
		owned.Team = team

		chain := buildScopeChainWithTeamCustomer(owned, "", "ignored-customer")
		names := make(map[string]string, len(chain))
		for _, level := range chain {
			names[level.ScopeName] = level.ScopeID
		}
		assert.Equal(t, "team-owned", names["team"])
		assert.Equal(t, "customer-owned", names["customer"],
			"the extra id must not override the preloaded relation")
	})
}

// TestScopeTeamMemberVKEndToEndGovernanceAndAttribution is the full-pipeline
// counterpart to the unit invariants above: a member-owned VK (UserID +
// ScopeTeamID) must be blocked by the inherited team budget, publish both
// identities on the context (the exact keys the logging plugin persists into
// logs.user_id / logs.team_id), and be metered by the member's user-scoped
// model config.
func TestScopeTeamMemberVKEndToEndGovernanceAndAttribution(t *testing.T) {
	t.Run("inherited team budget blocks and both identities are stamped", func(t *testing.T) {
		teamBudget := buildBudgetWithUsage("team-budget", 100.0, 100.0, "1d") // exhausted
		team := buildTeam("team1", "Team 1", teamBudget)
		vk := newScopeTeamMemberVK("vk-member", "sk-bf-member", team.ID)

		logger := NewMockLogger()
		store, err := NewLocalGovernanceStore(context.Background(), logger, nil, &configstore.GovernanceConfig{
			VirtualKeys: []configstoreTables.TableVirtualKey{*vk},
			Teams:       []configstoreTables.TableTeam{*team},
			Budgets:     []configstoreTables.TableBudget{*teamBudget},
		}, nil)
		require.NoError(t, err)

		plugin := &GovernancePlugin{logger: logger, store: store, resolver: NewBudgetResolver(store, nil, logger, nil)}
		ctx := schemas.NewBifrostContext(context.Background(), schemas.NoDeadline)
		result, bifrostErr := plugin.EvaluateGovernanceRequest(ctx, &EvaluationRequest{
			VirtualKey: "sk-bf-member",
			Provider:   schemas.OpenAI,
			Model:      "gpt-4o",
		}, schemas.ChatCompletionRequest)

		require.NotNil(t, bifrostErr, "an exhausted inherited team budget must block")
		require.NotNil(t, result)
		assert.Equal(t, DecisionBudgetExceeded, result.Decision)
		assert.Contains(t, bifrostErr.Error.Message, "Team")

		// These are the exact context keys plugins/logging reads when it writes
		// logs.user_id and logs.team_id.
		assert.Equal(t, "member-1", bifrost.GetStringFromContext(ctx, schemas.BifrostContextKeyGovernanceUserID),
			"logs.user_id attribution")
		assert.Equal(t, "team1", bifrost.GetStringFromContext(ctx, schemas.BifrostContextKeyGovernanceTeamID),
			"logs.team_id attribution")
	})

	t.Run("user-scoped model config quota blocks the member VK", func(t *testing.T) {
		teamBudget := buildBudgetWithUsage("team-budget", 1000.0, 0.0, "1d")
		team := buildTeam("team1", "Team 1", teamBudget)
		vk := newScopeTeamMemberVK("vk-member", "sk-bf-member", team.ID)

		// P2 member quota: a user-scoped model config with the member's own budget.
		userBudget := buildBudgetWithUsage("user-budget", 10.0, 10.0, "1d") // exhausted
		userConfig := buildModelConfig("mc-user", "gpt-4o", nil, userBudget, nil)
		userConfig.Scope = configstoreTables.ModelConfigScopeUser
		userConfig.ScopeID = vk.UserID

		logger := NewMockLogger()
		store, err := NewLocalGovernanceStore(context.Background(), logger, nil, &configstore.GovernanceConfig{
			VirtualKeys:  []configstoreTables.TableVirtualKey{*vk},
			Teams:        []configstoreTables.TableTeam{*team},
			Budgets:      []configstoreTables.TableBudget{*teamBudget, *userBudget},
			ModelConfigs: []configstoreTables.TableModelConfig{*userConfig},
		}, nil)
		require.NoError(t, err)

		plugin := &GovernancePlugin{logger: logger, store: store, resolver: NewBudgetResolver(store, nil, logger, nil)}
		ctx := schemas.NewBifrostContext(context.Background(), schemas.NoDeadline)
		result, bifrostErr := plugin.EvaluateGovernanceRequest(ctx, &EvaluationRequest{
			VirtualKey: "sk-bf-member",
			Provider:   schemas.OpenAI,
			Model:      "gpt-4o",
		}, schemas.ChatCompletionRequest)

		require.NotNil(t, bifrostErr, "the exhausted member quota must block")
		require.NotNil(t, result)
		assert.Equal(t, DecisionBudgetExceeded, result.Decision)
		assert.Contains(t, bifrostErr.Error.Message, "User")

		assert.Equal(t, "member-1", bifrost.GetStringFromContext(ctx, schemas.BifrostContextKeyGovernanceUserID))
		assert.Equal(t, "team1", bifrost.GetStringFromContext(ctx, schemas.BifrostContextKeyGovernanceTeamID))
	})
}
