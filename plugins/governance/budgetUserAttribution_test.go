// These tests pin the invariant that a request must be budget-checked no matter
// who it is attributed to.
//
// The defect they were written against: plugins/governance/main.go computed
//
//	skipVKBudgetLimit := evaluationRequest.UserID != "" || skipBudgetsAndRateLimits
//
// so as soon as EvaluationRequest.UserID was non-empty, Step 1 — the VK
// evaluation — skipped its budget/rate-limit work. What that actually disabled:
//
//  1. the VK's own budget (the quota an admin sets on a member's key),
//  2. ProviderConfig-level budgets,
//  3. VK / ProviderConfig-level rate limits,
//  4. VK-scoped model config budgets and rate limits.
//
// Team- and Customer-level budgets were never affected: main.go's Step 2
// (EvaluateCustomerRequest) and Step 3 (EvaluateTeamRequest) re-check them
// independently of UserID. The skip was still a real hole, because member
// quotas are typically configured at the VK level.
//
// The original version of this file was isolated behind a `budgetguard` build
// tag so the default suite stayed green while the defect existed. The tag is
// gone and the fix has landed.
package governance

import (
	"context"
	"testing"

	"github.com/pin-gou/celer-route/core/schemas"
	"github.com/pin-gou/celer-route/framework/configstore"
	configstoreTables "github.com/pin-gou/celer-route/framework/configstore/tables"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// newBudgetGuardPlugin builds a plugin whose VK carries an exhausted budget and
// is attached to team-1. The VK also carries a permissive provider config so
// the identity/provider/model checks pass and the only thing that can decide
// the request is the budget hierarchy.
func newBudgetGuardPlugin(t *testing.T) *GovernancePlugin {
	t.Helper()
	logger := NewMockLogger()

	vkBudget := buildBudgetWithUsage("guard-vk-budget", 10.0, 10.0, "1d") // at limit → exceeded
	teamBudget := buildBudgetWithUsage("guard-team-budget", 1000.0, 0.0, "1d")
	team := buildTeam("team-1", "Team 1", teamBudget)

	vk := buildVirtualKeyWithBudget("guard-vk", "sk-bf-guard", "Guard VK", vkBudget)
	vk.TeamID = &team.ID
	vk.Team = team

	store, err := NewLocalGovernanceStore(context.Background(), logger, nil, &configstore.GovernanceConfig{
		VirtualKeys: []configstoreTables.TableVirtualKey{*vk},
		Budgets:     []configstoreTables.TableBudget{*vkBudget, *teamBudget},
		Teams:       []configstoreTables.TableTeam{*team},
	}, nil)
	require.NoError(t, err)

	return &GovernancePlugin{
		logger:   logger,
		store:    store,
		resolver: NewBudgetResolver(store, nil, logger, nil),
	}
}

// TestBudgetGuard_AttributedUserCannotBypassVKBudget is the regression guard.
//
// The two subtests send byte-identical requests except for UserID. The
// anonymous baseline is what the OSS request path used to do, and the
// attributed variant must behave identically — otherwise pulling user
// attribution into the gateway hands every attributed request an unmetered
// pass through the VK's budget.
func TestBudgetGuard_AttributedUserCannotBypassVKBudget(t *testing.T) {
	plugin := newBudgetGuardPlugin(t)

	evaluate := func(userID string) (*EvaluationResult, *schemas.BifrostError) {
		ctx := schemas.NewBifrostContext(context.Background(), schemas.NoDeadline)
		return plugin.EvaluateGovernanceRequest(ctx, &EvaluationRequest{
			VirtualKey: "sk-bf-guard",
			Provider:   schemas.OpenAI,
			Model:      "gpt-4o",
			UserID:     userID,
		}, schemas.ChatCompletionRequest)
	}

	t.Run("anonymous request is budget-blocked (baseline)", func(t *testing.T) {
		result, bifrostErr := evaluate("")
		require.NotNil(t, bifrostErr, "an over-limit VK must reject an anonymous request")
		require.NotNil(t, result)
		assert.Equal(t, DecisionBudgetExceeded, result.Decision)
		require.NotNil(t, bifrostErr.StatusCode)
		assert.Equal(t, 402, *bifrostErr.StatusCode)
		assert.Contains(t, bifrostErr.Error.Message, "budget exceeded")
	})

	t.Run("attributed request is budget-blocked (the invariant under test)", func(t *testing.T) {
		result, bifrostErr := evaluate("user-1")
		require.NotNil(t, result)
		assert.Equal(t, DecisionBudgetExceeded, result.Decision,
			"user attribution must not disable the VK-level budget check: "+
				"skipVKBudgetLimit must not be derived from EvaluationRequest.UserID, because "+
				"that skip drops the VK's own budget, ProviderConfig budgets, VK/ProviderConfig "+
				"rate limits, and VK-scoped model config budgets/rate limits")
		require.NotNil(t, bifrostErr,
			"expected the request to be rejected with budget exceeded, but it was allowed — "+
				"user-1 got an unmetered pass because EvaluationRequest.UserID was non-empty")
		require.NotNil(t, bifrostErr.StatusCode)
		assert.Equal(t, 402, *bifrostErr.StatusCode)
		assert.Contains(t, bifrostErr.Error.Message, "budget exceeded")
	})
}

// TestBudgetGuard_AnonymousAndAttributedRequestsAreEquivalent asserts the two
// request shapes are indistinguishable to enforcement: same decision, same
// status code, same reason. This is the contract the fix establishes — user
// attribution changes who gets billed, never whether the quota applies.
func TestBudgetGuard_AnonymousAndAttributedRequestsAreEquivalent(t *testing.T) {
	plugin := newBudgetGuardPlugin(t)

	evaluate := func(userID string) (*EvaluationResult, *schemas.BifrostError) {
		ctx := schemas.NewBifrostContext(context.Background(), schemas.NoDeadline)
		return plugin.EvaluateGovernanceRequest(ctx, &EvaluationRequest{
			VirtualKey: "sk-bf-guard",
			Provider:   schemas.OpenAI,
			Model:      "gpt-4o",
			UserID:     userID,
		}, schemas.ChatCompletionRequest)
	}

	anonymousResult, anonymousErr := evaluate("")
	attributedResult, attributedErr := evaluate("user-1")

	require.NotNil(t, anonymousResult)
	require.NotNil(t, attributedResult)
	require.NotNil(t, anonymousErr)
	require.NotNil(t, attributedErr)

	assert.Equal(t, anonymousResult.Decision, attributedResult.Decision,
		"attribution must not change the enforcement decision")
	assert.Equal(t, anonymousResult.Reason, attributedResult.Reason,
		"attribution must not change the rejection reason")
	require.NotNil(t, anonymousErr.StatusCode)
	require.NotNil(t, attributedErr.StatusCode)
	assert.Equal(t, *anonymousErr.StatusCode, *attributedErr.StatusCode,
		"attribution must not change the HTTP status")
}
