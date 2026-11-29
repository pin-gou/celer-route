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

// newOwnedVirtualKeyPlugin builds a plugin whose only VK is owned by user-7 and
// carries a generous budget, so the request is allowed and attribution is the
// only thing under test.
func newOwnedVirtualKeyPlugin(t *testing.T) (*GovernancePlugin, *configstoreTables.TableVirtualKey) {
	t.Helper()
	logger := NewMockLogger()

	budget := buildBudgetWithUsage("owned-vk-budget", 1000.0, 0.0, "1d")
	vk := buildVirtualKeyWithBudget("owned-vk", "sk-bf-owned", "Owned VK", budget)
	ownerID := "user-7"
	vk.UserID = &ownerID

	store, err := NewLocalGovernanceStore(context.Background(), logger, nil, &configstore.GovernanceConfig{
		VirtualKeys: []configstoreTables.TableVirtualKey{*vk},
		Budgets:     []configstoreTables.TableBudget{*budget},
	}, nil)
	require.NoError(t, err)

	return &GovernancePlugin{
		logger:   logger,
		store:    store,
		resolver: NewBudgetResolver(store, nil, logger, nil),
	}, vk
}

// TestEvaluationResolvesUserIDFromVirtualKeyOwner pins the P1-2 contract: a
// request that authenticates with an owned virtual key is attributed to the
// owner, and the identity is published on the context for downstream consumers.
// The fill-in happens inside EvaluateGovernanceRequest, so it covers the LLM,
// MCP and realtime call sites alike.
func TestEvaluationResolvesUserIDFromVirtualKeyOwner(t *testing.T) {
	plugin, _ := newOwnedVirtualKeyPlugin(t)

	t.Run("LLM request inherits the owner", func(t *testing.T) {
		ctx := schemas.NewBifrostContext(context.Background(), schemas.NoDeadline)
		request := &EvaluationRequest{
			VirtualKey: "sk-bf-owned",
			Provider:   schemas.OpenAI,
			Model:      "gpt-4o",
		}

		result, bifrostErr := plugin.EvaluateGovernanceRequest(ctx, request, schemas.ChatCompletionRequest)
		require.Nil(t, bifrostErr)
		require.NotNil(t, result)
		assert.Equal(t, DecisionAllow, result.Decision)
		assert.Equal(t, "user-7", request.UserID, "the VK owner must attribute the request")
		assert.Equal(t, "user-7", bifrost.GetStringFromContext(ctx, schemas.BifrostContextKeyGovernanceUserID),
			"the resolved identity must be published on the context for logging/telemetry")
	})

	t.Run("MCP request inherits the owner", func(t *testing.T) {
		ctx := schemas.NewBifrostContext(context.Background(), schemas.NoDeadline)
		request := &EvaluationRequest{VirtualKey: "sk-bf-owned"}

		result, bifrostErr := plugin.EvaluateGovernanceRequest(ctx, request, schemas.MCPToolExecutionRequest)
		require.Nil(t, bifrostErr)
		require.NotNil(t, result)
		assert.Equal(t, DecisionAllow, result.Decision)
		assert.Equal(t, "user-7", request.UserID)
		assert.Equal(t, "user-7", bifrost.GetStringFromContext(ctx, schemas.BifrostContextKeyGovernanceUserID))
	})

	t.Run("an explicit user id is not overwritten by the owner", func(t *testing.T) {
		ctx := schemas.NewBifrostContext(context.Background(), schemas.NoDeadline)
		request := &EvaluationRequest{
			VirtualKey: "sk-bf-owned",
			Provider:   schemas.OpenAI,
			Model:      "gpt-4o",
			UserID:     "caller-9",
		}

		_, bifrostErr := plugin.EvaluateGovernanceRequest(ctx, request, schemas.ChatCompletionRequest)
		require.Nil(t, bifrostErr)
		assert.Equal(t, "caller-9", request.UserID,
			"an explicitly supplied identity outranks the VK owner")
	})

	t.Run("an unowned virtual key publishes no user identity", func(t *testing.T) {
		logger := NewMockLogger()
		budget := buildBudgetWithUsage("anon-vk-budget", 1000.0, 0.0, "1d")
		vk := buildVirtualKeyWithBudget("anon-vk", "sk-bf-anon", "Anonymous VK", budget)
		store, err := NewLocalGovernanceStore(context.Background(), logger, nil, &configstore.GovernanceConfig{
			VirtualKeys: []configstoreTables.TableVirtualKey{*vk},
			Budgets:     []configstoreTables.TableBudget{*budget},
		}, nil)
		require.NoError(t, err)
		anonPlugin := &GovernancePlugin{logger: logger, store: store, resolver: NewBudgetResolver(store, nil, logger, nil)}

		ctx := schemas.NewBifrostContext(context.Background(), schemas.NoDeadline)
		request := &EvaluationRequest{VirtualKey: "sk-bf-anon", Provider: schemas.OpenAI, Model: "gpt-4o"}
		_, bifrostErr := anonPlugin.EvaluateGovernanceRequest(ctx, request, schemas.ChatCompletionRequest)
		require.Nil(t, bifrostErr)
		assert.Empty(t, request.UserID)
		assert.Empty(t, bifrost.GetStringFromContext(ctx, schemas.BifrostContextKeyGovernanceUserID))
	})
}
