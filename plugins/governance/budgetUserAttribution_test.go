//go:build budgetguard

// This file is a deliberately RED test: it pins an invariant that the current
// production code violates, so it is isolated behind the `budgetguard` build
// tag and never runs in the default suite.
//
// The invariant: a request must be budget-checked no matter who it is
// attributed to. plugins/governance/main.go:1026 computes
//
//	skipVKBudgetLimit := evaluationRequest.UserID != "" || skipBudgetsAndRateLimits
//
// so as soon as EvaluationRequest.UserID is non-empty, Step 1 — the VK
// evaluation that owns the ProviderConfig → VK → Team → Customer budget
// hierarchy via checkBudgetHierarchy — skips rate limits and budgets entirely.
// In OSS today PreLLMHook hard-codes UserID: "" so nothing trips it, but the
// team-shared-quota work (P1) starts flowing a VK's user_id into
// EvaluationRequest, which would silently turn that skip on.
//
// P1-4 fixes main.go:1026 (an attributed user must not disable the VK/hierarchy
// budget check). When it lands, delete the `//go:build budgetguard` line above
// and this test must pass in the default suite — that is the whole point of
// the tag: today's failure is the guard, tomorrow's pass is the fix.
//
// Run it with:
//
//	go test -tags budgetguard -run TestBudgetGuard ./plugins/governance/...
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

// TestBudgetGuard_AttributedUserCannotBypassVKBudget is the red guard.
//
// The two subtests send byte-identical requests except for UserID. The
// anonymous baseline must be rejected today (it is what the OSS request path
// does), and the attributed variant must be rejected too — otherwise pulling
// user attribution into the gateway hands every attributed request an
// unmetered pass through the VK's budget.
//
// Today the attributed subtest fails with Decision = allow, which is exactly
// the regression this file exists to catch.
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
			"user attribution must not disable the VK/hierarchy budget check: "+
				"main.go's skipVKBudgetLimit currently turns UserID != \"\" into a full skip of "+
				"the ProviderConfig → VK → Team → Customer budget hierarchy")
		require.NotNil(t, bifrostErr,
			"expected the request to be rejected with budget exceeded, but it was allowed — "+
				"user-1 got an unmetered pass because EvaluationRequest.UserID was non-empty")
		require.NotNil(t, bifrostErr.StatusCode)
		assert.Equal(t, 402, *bifrostErr.StatusCode)
		assert.Contains(t, bifrostErr.Error.Message, "budget exceeded")
	})
}
