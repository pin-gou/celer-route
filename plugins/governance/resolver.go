// Package governance provides the budget evaluation and decision engine
package governance

import (
	"context"
	"fmt"
	"time"

	"github.com/pin-gou/celer-route/core/schemas"
	configstoreTables "github.com/pin-gou/celer-route/framework/configstore/tables"
	"github.com/pin-gou/celer-route/framework/modelcatalog"
)

// Decision represents the result of governance evaluation
type Decision string

const (
	DecisionAllow              Decision = "allow"
	DecisionVirtualKeyNotFound Decision = "virtual_key_not_found"
	DecisionVirtualKeyBlocked  Decision = "virtual_key_blocked"
	DecisionRateLimited        Decision = "rate_limited"
	DecisionBudgetExceeded     Decision = "budget_exceeded"
	DecisionTokenLimited       Decision = "token_limited"
	DecisionRequestLimited     Decision = "request_limited"
	DecisionModelBlocked       Decision = "model_blocked"
	DecisionProviderBlocked    Decision = "provider_blocked"
	DecisionMCPToolBlocked     Decision = "mcp_tool_blocked"
)

// EvaluationRequest contains the context for evaluating a request
type EvaluationRequest struct {
	VirtualKey string                `json:"virtual_key"` // Virtual key value
	Provider   schemas.ModelProvider `json:"provider"`
	Model      string                `json:"model"`
	UserID     string                `json:"user_id,omitempty"` // User ID for user-level governance
}

// EvaluationResult contains the complete result of governance evaluation
type EvaluationResult struct {
	Decision      Decision                           `json:"decision"`
	Reason        string                             `json:"reason"`
	VirtualKey    *configstoreTables.TableVirtualKey `json:"virtual_key,omitempty"`
	RateLimitInfo *configstoreTables.TableRateLimit  `json:"rate_limit_info,omitempty"`
	BudgetInfo    []*configstoreTables.TableBudget   `json:"budget_info,omitempty"` // All budgets in hierarchy
	UsageInfo     *UsageInfo                         `json:"usage_info,omitempty"`
}

// UsageInfo represents current usage levels for rate limits and budgets
type UsageInfo struct {
	// Rate limit usage
	TokensUsedMinute   int64 `json:"tokens_used_minute"`
	TokensUsedHour     int64 `json:"tokens_used_hour"`
	TokensUsedDay      int64 `json:"tokens_used_day"`
	RequestsUsedMinute int64 `json:"requests_used_minute"`
	RequestsUsedHour   int64 `json:"requests_used_hour"`
	RequestsUsedDay    int64 `json:"requests_used_day"`

	// Budget usage
	VKBudgetUsage       int64 `json:"vk_budget_usage"`
	TeamBudgetUsage     int64 `json:"team_budget_usage"`
	CustomerBudgetUsage int64 `json:"customer_budget_usage"`
}

// populateBudgetInfo fills result.BudgetInfo with the deduped union of every
// source slice, leaving existing entries intact. Used at every resolver return
// site so the alert consumers (EvaluateSoftThresholds and the
// DecisionBudgetExceeded handler in main.go) always see the budgets that drove
// the decision — without it, the BudgetInfo field has no producer and both
// alerting paths are silently dead.
//
// When the resolver cannot reach the in-memory store (no LocalGovernanceStore
// concrete type), it falls back to the caller's pre-collected rows (rare; the
// production wiring always exposes LocalGovernanceStore). The merge is stable:
// source order is preserved and within each source the budget order is the
// same the store returned.
func (r *BudgetResolver) populateBudgetInfo(result *EvaluationResult, sources ...[]*configstoreTables.TableBudget) {
	if result == nil || len(sources) == 0 {
		return
	}
	seen := make(map[string]bool, len(sources[0]))
	for _, existing := range result.BudgetInfo {
		if existing != nil {
			seen[existing.ID] = true
		}
	}
	for _, source := range sources {
		for _, b := range source {
			if b == nil || seen[b.ID] {
				continue
			}
			seen[b.ID] = true
			result.BudgetInfo = append(result.BudgetInfo, b)
		}
	}
}

// budgetsForVKHierarchy walks the same in-memory hierarchy CheckVirtualKeyBudget
// walks and returns the flat deduped slice of live budget rows. Goes through
// the concrete LocalGovernanceStore when available; returns nil otherwise
// (callers must not assume presence — they only feed the alert consumers).
func (r *BudgetResolver) budgetsForVKHierarchy(ctx context.Context, vk *configstoreTables.TableVirtualKey, provider schemas.ModelProvider) []*configstoreTables.TableBudget {
	if vk == nil {
		return nil
	}
	if local, ok := r.store.(*LocalGovernanceStore); ok {
		return local.CollectBudgetsForVK(ctx, vk, provider)
	}
	return nil
}

// budgetsForModelConfig returns the live budget rows owned by one model
// config, mirroring the model-scope enforcement path. Returns nil when the
// store does not expose the LocalGovernanceStore shape.
func (r *BudgetResolver) budgetsForModelConfig(ctx context.Context, mc *configstoreTables.TableModelConfig) []*configstoreTables.TableBudget {
	if mc == nil {
		return nil
	}
	if local, ok := r.store.(*LocalGovernanceStore); ok {
		return local.CollectBudgetsForModelConfig(ctx, mc)
	}
	return nil
}

// BudgetResolver provides decision logic for the new hierarchical governance system
type BudgetResolver struct {
	store                   GovernanceStore
	logger                  schemas.Logger
	modelCatalog            *modelcatalog.ModelCatalog
	governanceInMemoryStore InMemoryStore
}

// NewBudgetResolver creates a new budget-based governance resolver
func NewBudgetResolver(store GovernanceStore, modelCatalog *modelcatalog.ModelCatalog, logger schemas.Logger, governanceInMemoryStore InMemoryStore) *BudgetResolver {
	return &BudgetResolver{
		store:                   store,
		logger:                  logger,
		modelCatalog:            modelCatalog,
		governanceInMemoryStore: governanceInMemoryStore,
	}
}

// EvaluateModelAndProviderRequest evaluates provider-level and model-level rate limits and budgets
// This applies even when virtual keys are disabled or not present
func (r *BudgetResolver) EvaluateModelAndProviderRequest(ctx *schemas.BifrostContext, provider schemas.ModelProvider, model string) *EvaluationResult {
	// Create evaluation request for the checks
	request := &EvaluationRequest{
		Provider: provider,
		Model:    model,
	}
	// 1. Check provider-level rate limits FIRST (before model-level checks)
	if provider != "" {
		if decision, err := r.store.CheckProviderRateLimit(ctx, request, nil, nil); err != nil || isRateLimitViolation(decision) {
			result := &EvaluationResult{
				Decision: decision,
				Reason:   fmt.Sprintf("Provider-level rate limit check failed: %s", reasonFromErr(err, decision)),
			}
			r.attachGlobalBudgetInfo(ctx, result, provider, model)
			return result
		}
		// 2. Check provider-level budgets FIRST (before model-level checks)
		if decision, err := r.store.CheckProviderBudget(ctx, request, nil); err != nil || isBudgetViolation(decision) {
			result := &EvaluationResult{
				Decision: decision,
				Reason:   fmt.Sprintf("Provider-level budget exceeded: %s", reasonFromErr(err, decision)),
			}
			r.attachGlobalBudgetInfo(ctx, result, provider, model)
			return result
		}
	}
	// 3. Check model-level rate limits (after provider-level checks)
	if model != "" {
		if decision, err := r.store.CheckModelRateLimit(ctx, request, nil, nil); err != nil || isRateLimitViolation(decision) {
			result := &EvaluationResult{
				Decision: decision,
				Reason:   fmt.Sprintf("Model-level rate limit check failed: %s", reasonFromErr(err, decision)),
			}
			r.attachGlobalBudgetInfo(ctx, result, provider, model)
			return result
		}

		// 4. Check model-level budgets (after provider-level checks)
		if decision, err := r.store.CheckModelBudget(ctx, request, nil); err != nil || isBudgetViolation(decision) {
			result := &EvaluationResult{
				Decision: decision,
				Reason:   fmt.Sprintf("Model-level budget exceeded: %s", reasonFromErr(err, decision)),
			}
			r.attachGlobalBudgetInfo(ctx, result, provider, model)
			return result
		}
	}
	// All provider-level and model-level checks passed
	result := &EvaluationResult{
		Decision: DecisionAllow,
		Reason:   "Request allowed by governance policy (provider-level and model-level checks passed)",
	}
	r.attachGlobalBudgetInfo(ctx, result, provider, model)
	return result
}

// attachGlobalBudgetInfo populates BudgetInfo with the model-scope budgets
// applicable to (provider, model) — the global-scope rows that the
// EvaluateModelAndProviderRequest enforcement path consulted. Used by both
// the violation and allow paths of that single method so the alert consumers
// always have a populated BudgetInfo regardless of decision.
//
// Mirrors collectModelConfigsFor's exact scope/provider filter so we cannot
// disagree with the enforcement path about which rows are "applicable".
func (r *BudgetResolver) attachGlobalBudgetInfo(ctx context.Context, result *EvaluationResult, provider schemas.ModelProvider, model string) {
	if result == nil {
		return
	}
	local, ok := r.store.(*LocalGovernanceStore)
	if !ok {
		return
	}
	var providerStr *string
	if provider != "" {
		p := string(provider)
		providerStr = &p
	}
	mcs := local.collectModelConfigsFor(ctx, configstoreTables.ModelConfigScopeGlobal, "", model, providerStr)
	if len(mcs) == 0 {
		return
	}
	r.populateBudgetInfo(result, local.CollectBudgetsForModelConfigs(ctx, mcs))
}

func (r *BudgetResolver) EvaluateCustomerRequest(ctx *schemas.BifrostContext, customerID string, request *EvaluationRequest) *EvaluationResult {
	// Skip if no customerID
	if customerID == "" {
		return &EvaluationResult{
			Decision: DecisionAllow,
			Reason:   "No customer ID provided, skipping customer-level checks",
		}
	}
	// Check customer-level rate limits
	if decision, err := r.store.CheckCustomerRateLimit(ctx, customerID, request, nil, nil); err != nil || isRateLimitViolation(decision) {
		result := &EvaluationResult{
			Decision: decision,
			Reason:   fmt.Sprintf("Customer-level rate limit exceeded: %s", reasonFromErr(err, decision)),
		}
		r.populateBudgetInfo(result, r.budgetsForCustomer(ctx, customerID))
		return result
	}

	// Check customer-level budget
	if decision, err := r.store.CheckCustomerBudget(ctx, customerID, request, nil); err != nil || isBudgetViolation(decision) {
		result := &EvaluationResult{
			Decision: decision,
			Reason:   fmt.Sprintf("Customer-level budget exceeded: %s", reasonFromErr(err, decision)),
		}
		r.populateBudgetInfo(result, r.budgetsForCustomer(ctx, customerID))
		return result
	}

	result := &EvaluationResult{
		Decision: DecisionAllow,
		Reason:   "Customer-level checks passed",
	}
	r.populateBudgetInfo(result, r.budgetsForCustomer(ctx, customerID))
	return result
}

// budgetsForCustomer returns the live customer-owned budgets via the local
// in-memory store. Returns nil when the store shape doesn't expose the local
// collectors (callers treat nil as "no info to populate").
func (r *BudgetResolver) budgetsForCustomer(ctx context.Context, customerID string) []*configstoreTables.TableBudget {
	if customerID == "" {
		return nil
	}
	if local, ok := r.store.(*LocalGovernanceStore); ok {
		return local.CollectCustomerBudgets(ctx, customerID)
	}
	return nil
}

func (r *BudgetResolver) EvaluateTeamRequest(ctx *schemas.BifrostContext, teamID string, request *EvaluationRequest) *EvaluationResult {
	// Skip if no teamID
	if teamID == "" {
		return &EvaluationResult{
			Decision: DecisionAllow,
			Reason:   "No team ID provided, skipping team-level checks",
		}
	}
	// Check team-level rate limits
	if decision, err := r.store.CheckTeamRateLimit(ctx, teamID, request, nil, nil); err != nil || isRateLimitViolation(decision) {
		result := &EvaluationResult{
			Decision: decision,
			Reason:   fmt.Sprintf("Team-level rate limit exceeded: %s", reasonFromErr(err, decision)),
		}
		r.populateBudgetInfo(result, r.budgetsForTeam(ctx, teamID))
		return result
	}

	// Check team-level budget
	if decision, err := r.store.CheckTeamBudget(ctx, teamID, request, nil); err != nil || isBudgetViolation(decision) {
		result := &EvaluationResult{
			Decision: decision,
			Reason:   fmt.Sprintf("Team-level budget exceeded: %s", reasonFromErr(err, decision)),
		}
		r.populateBudgetInfo(result, r.budgetsForTeam(ctx, teamID))
		return result
	}

	result := &EvaluationResult{
		Decision: DecisionAllow,
		Reason:   "Team-level checks passed",
	}
	r.populateBudgetInfo(result, r.budgetsForTeam(ctx, teamID))
	return result
}

// budgetsForTeam returns the live team-owned budgets via the local in-memory
// store. Returns nil when the store shape doesn't expose the local collectors.
func (r *BudgetResolver) budgetsForTeam(ctx context.Context, teamID string) []*configstoreTables.TableBudget {
	if teamID == "" {
		return nil
	}
	if local, ok := r.store.(*LocalGovernanceStore); ok {
		return local.CollectTeamBudgets(ctx, teamID)
	}
	return nil
}

// EvaluateTeamMemberQuotaRequest enforces the D5 team-scoped member quota for
// one (team, member) pair. It is AND-ed with the personal user-scope total and
// the team budget: a request must satisfy all of them. No quota row (or no
// team/member attribution) returns DecisionAllow so existing deployments are
// unaffected.
func (r *BudgetResolver) EvaluateTeamMemberQuotaRequest(ctx *schemas.BifrostContext, teamID, userID string, request *EvaluationRequest) *EvaluationResult {
	if teamID == "" || userID == "" {
		return &EvaluationResult{
			Decision: DecisionAllow,
			Reason:   "No team/member attribution provided, skipping team member quota checks",
		}
	}
	if decision, err := r.store.CheckTeamMemberQuota(ctx, teamID, userID, request, nil); err != nil || isBudgetViolation(decision) {
		return &EvaluationResult{
			Decision: decision,
			Reason:   fmt.Sprintf("Team member quota budget exceeded: %s", reasonFromErr(err, decision)),
		}
	}
	return &EvaluationResult{
		Decision: DecisionAllow,
		Reason:   "Team member quota checks passed",
	}
}

// EvaluateUserRequest evaluates user-level rate limits and budgets
// This runs after provider/model checks but before VK checks
// Returns DecisionAllow if userID is empty or user has no governance configured
func (r *BudgetResolver) EvaluateUserRequest(ctx *schemas.BifrostContext, userID string, request *EvaluationRequest) *EvaluationResult {
	// Skip if no userID (anonymous request or user governance not configured)
	if userID == "" {
		return &EvaluationResult{
			Decision: DecisionAllow,
			Reason:   "No user ID provided, skipping user-level checks",
		}
	}

	// Check user-level rate limits
	if decision, err := r.store.CheckUserRateLimit(ctx, userID, request, nil, nil); err != nil || isRateLimitViolation(decision) {
		result := &EvaluationResult{
			Decision: decision,
			Reason:   fmt.Sprintf("User-level rate limit exceeded: %s", reasonFromErr(err, decision)),
		}
		r.attachScopedModelBudgetInfo(ctx, result, request, configstoreTables.ModelConfigScopeUser, userID)
		return result
	}

	// Check user-level budget
	if decision, err := r.store.CheckUserBudget(ctx, userID, request, nil); err != nil || isBudgetViolation(decision) {
		result := &EvaluationResult{
			Decision: decision,
			Reason:   fmt.Sprintf("User-level budget exceeded: %s", reasonFromErr(err, decision)),
		}
		r.attachScopedModelBudgetInfo(ctx, result, request, configstoreTables.ModelConfigScopeUser, userID)
		return result
	}

	// Check per-user-scoped model config rate limits and budgets. Mirrors the
	// VK-scoped block in EvaluateVirtualKeyRequest. Gated on model being present —
	// MCP tool execution (no model) is excluded naturally by this guard.
	if request.Model != "" {
		if decision, err := r.store.CheckScopedModelRateLimit(ctx, configstoreTables.ModelConfigScopeUser, userID, request, nil, nil); err != nil || isRateLimitViolation(decision) {
			result := &EvaluationResult{
				Decision: decision,
				Reason:   fmt.Sprintf("User-level model rate limit exceeded: %s", reasonFromErr(err, decision)),
			}
			r.attachScopedModelBudgetInfo(ctx, result, request, configstoreTables.ModelConfigScopeUser, userID)
			return result
		}
		if decision, err := r.store.CheckScopedModelBudget(ctx, configstoreTables.ModelConfigScopeUser, userID, request, nil); err != nil || isBudgetViolation(decision) {
			result := &EvaluationResult{
				Decision: decision,
				Reason:   fmt.Sprintf("User-level model budget exceeded: %s", reasonFromErr(err, decision)),
			}
			r.attachScopedModelBudgetInfo(ctx, result, request, configstoreTables.ModelConfigScopeUser, userID)
			return result
		}
	}

	result := &EvaluationResult{
		Decision: DecisionAllow,
		Reason:   "User-level checks passed",
	}
	r.attachScopedModelBudgetInfo(ctx, result, request, configstoreTables.ModelConfigScopeUser, userID)
	return result
}

// attachScopedModelBudgetInfo populates BudgetInfo with the live budgets owned
// by the model configs that match (scope, scopeID, provider, model) — the
// same set CheckScopedModelBudget walks. Used by both the violation and
// allow paths of the user-scoped and VK-scoped evaluations so the alert
// consumers always have a populated BudgetInfo regardless of decision.
func (r *BudgetResolver) attachScopedModelBudgetInfo(ctx context.Context, result *EvaluationResult, request *EvaluationRequest, scope, scopeID string) {
	if result == nil || request == nil || request.Model == "" {
		return
	}
	local, ok := r.store.(*LocalGovernanceStore)
	if !ok {
		return
	}
	var providerStr *string
	if request.Provider != "" {
		p := string(request.Provider)
		providerStr = &p
	}
	mcs := local.collectModelConfigsFor(ctx, scope, scopeID, request.Model, providerStr)
	if len(mcs) == 0 {
		return
	}
	r.populateBudgetInfo(result, local.CollectBudgetsForModelConfigs(ctx, mcs))
}

// EvaluateVirtualKeyRequest evaluates virtual key-specific checks including validation, filtering, rate limits, and budgets
// skipRateLimitsAndBudgets evaluates to true when we want to skip rate limits and budgets. This is used when user auth is present (user governance handles limits).
func (r *BudgetResolver) EvaluateVirtualKeyRequest(ctx *schemas.BifrostContext, virtualKeyValue string, provider schemas.ModelProvider, model string, requestType schemas.RequestType, skipRateLimitsAndBudgets bool) *EvaluationResult {
	// 1. Validate virtual key exists and is active
	vk, exists := r.store.GetVirtualKey(ctx, virtualKeyValue)
	if !exists {
		return &EvaluationResult{
			Decision: DecisionVirtualKeyNotFound,
			Reason:   "Virtual key not found",
		}
	}
	// Set virtual key id and name in context
	ctx.SetValue(schemas.BifrostContextKeyGovernanceVirtualKeyID, vk.ID)
	ctx.SetValue(schemas.BifrostContextKeyGovernanceVirtualKeyName, vk.Name)
	// Team attribution: the preloaded owner relation when present (unchanged
	// behavior), else a governing team inherited through ScopeTeamID. A
	// member-owned VK has no gorm Team relation, so its team metadata is
	// resolved from the in-memory cache — never the DB, this is the hot path.
	teamID := vk.EffectiveTeamID()
	if vk.Team != nil {
		ctx.SetValue(schemas.BifrostContextKeyGovernanceTeamID, vk.Team.ID)
		ctx.SetValue(schemas.BifrostContextKeyGovernanceTeamName, vk.Team.Name)
		if vk.Team.Customer != nil {
			ctx.SetValue(schemas.BifrostContextKeyGovernanceCustomerID, vk.Team.Customer.ID)
			ctx.SetValue(schemas.BifrostContextKeyGovernanceCustomerName, vk.Team.Customer.Name)
		}
	} else if teamID != nil {
		ctx.SetValue(schemas.BifrostContextKeyGovernanceTeamID, *teamID)
		if team := effectiveTeamForVK(r.store, vk); team != nil {
			stampTeamScopeCtx(ctx, r.store, team)
		}
	}
	if vk.Customer != nil {
		ctx.SetValue(schemas.BifrostContextKeyGovernanceCustomerID, vk.Customer.ID)
		ctx.SetValue(schemas.BifrostContextKeyGovernanceCustomerName, vk.Customer.Name)
	}
	if !vk.IsActiveValue() {
		return &EvaluationResult{
			Decision: DecisionVirtualKeyBlocked,
			Reason:   "Virtual key is inactive",
		}
	}
	if vk.IsExpiredAt(time.Now().UTC()) {
		return &EvaluationResult{
			Decision: DecisionVirtualKeyBlocked,
			Reason:   "Virtual key has expired",
		}
	}
	// 2. Check provider filtering
	if requestType != schemas.MCPToolExecutionRequest && requestType != schemas.ListModelsRequest && !r.isProviderAllowed(vk, provider) {
		return &EvaluationResult{
			Decision:   DecisionProviderBlocked,
			Reason:     fmt.Sprintf("Provider '%s' is not allowed for this virtual key", provider),
			VirtualKey: vk,
		}
	}
	// 3. Check model filtering. Most request types always carry a model and are always checked.
	// Passthrough forwards raw provider routes where a model may or may not be resolvable for some request types.
	isPassthrough := requestType == schemas.PassthroughRequest || requestType == schemas.PassthroughStreamRequest
	if (IsModelRequiredForRequest(requestType) || (isPassthrough && model != "")) && !r.isModelAllowed(vk, provider, model) {
		return &EvaluationResult{
			Decision:   DecisionModelBlocked,
			Reason:     fmt.Sprintf("Model '%s' is not allowed for this virtual key", model),
			VirtualKey: vk,
		}
	}

	evaluationRequest := &EvaluationRequest{
		VirtualKey: virtualKeyValue,
		Provider:   provider,
		Model:      model,
	}

	// 4. Check rate limits hierarchy (VK level)
	if !skipRateLimitsAndBudgets {
		if rateLimitResult := r.checkRateLimitHierarchy(ctx, vk, evaluationRequest); rateLimitResult != nil {
			// Rate-limit results carry the VK's applicable budgets as a
			// convenience for alert correlation; the alert loop ignores them
			// when decision is rate-limited, but it costs nothing to populate
			// and keeps the field from ever being nil between sibling paths.
			r.populateBudgetInfo(rateLimitResult, r.budgetsForVKHierarchy(ctx, vk, evaluationRequest.Provider))
			return rateLimitResult
		}

		// 5. Check budget hierarchy (VK → Team → Customer)
		if budgetResult := r.checkBudgetHierarchy(ctx, vk, evaluationRequest); budgetResult != nil {
			return budgetResult
		}

		// 6. Check per-VK-scoped model config rate limits and budgets. These aggregate with
		// the global model checks already enforced in EvaluateModelAndProviderRequest — the
		// request must satisfy both (most-restrictive wins). Gated on a model being present,
		// mirroring the global model checks.
		if model != "" {
			if decision, err := r.store.CheckScopedModelRateLimit(ctx, configstoreTables.ModelConfigScopeVirtualKey, vk.ID, evaluationRequest, nil, nil); err != nil || isRateLimitViolation(decision) {
				result := &EvaluationResult{
					Decision:   decision,
					Reason:     fmt.Sprintf("Model-level rate limit check failed (virtual key scope): %s", reasonFromErr(err, decision)),
					VirtualKey: vk,
				}
				r.attachScopedModelBudgetInfo(ctx, result, evaluationRequest, configstoreTables.ModelConfigScopeVirtualKey, vk.ID)
				return result
			}
			if decision, err := r.store.CheckScopedModelBudget(ctx, configstoreTables.ModelConfigScopeVirtualKey, vk.ID, evaluationRequest, nil); err != nil || isBudgetViolation(decision) {
				result := &EvaluationResult{
					Decision:   decision,
					Reason:     fmt.Sprintf("Model-level budget exceeded (virtual key scope): %s", reasonFromErr(err, decision)),
					VirtualKey: vk,
				}
				r.attachScopedModelBudgetInfo(ctx, result, evaluationRequest, configstoreTables.ModelConfigScopeVirtualKey, vk.ID)
				return result
			}
		}
	}

	// Find the provider config that matches the request's provider and apply key filtering
	for _, pc := range vk.ProviderConfigs {
		if schemas.ModelProvider(pc.Provider) == provider {
			if !pc.AllowAllKeys {
				// Restrict to specific keys (empty slice = no keys allowed)
				includeOnlyKeys := make([]string, 0, len(pc.Keys))
				for _, dbKey := range pc.Keys {
					includeOnlyKeys = append(includeOnlyKeys, dbKey.KeyID)
				}
				ctx.SetValue(schemas.BifrostContextKeyGovernanceIncludeOnlyKeys, includeOnlyKeys)
			}
			break
		}
	}

	// All checks passed. BudgetInfo carries the VK hierarchy budgets so
	// EvaluateSoftThresholds can match them against alert rules on the happy
	// path — soft-threshold alerts are only useful when there are budgets to
	// compare against, and the field has to be set before EvaluateSoftThresholds
	// runs in main.go.
	result := &EvaluationResult{
		Decision:   DecisionAllow,
		Reason:     "Request allowed by governance policy",
		VirtualKey: vk,
	}
	r.populateBudgetInfo(result, r.budgetsForVKHierarchy(ctx, vk, provider))
	return result
}

// isModelAllowed checks if the requested model is allowed for this VK.
// Blacklisted models win over allowed models (same semantics as provider-key enforcement).
// Two-pass: blacklist scan across all matching configs first, then allowlist scan.
// Team ACL (D6 / Phase 6) is the upper bound: when a team policy exists for this
// provider, both VK allow AND team allow must hold (intersection).
func (r *BudgetResolver) isModelAllowed(vk *configstoreTables.TableVirtualKey, provider schemas.ModelProvider, model string) bool {
	// Empty ProviderConfigs means no models are allowed (deny-by-default)
	if len(vk.ProviderConfigs) == 0 {
		return false
	}

	// Resolve the team ACL for this provider up-front; nil = "inherit global",
	// in which case the VK allowlist is the only constraint. EffectiveTeamID
	// covers a member-owned VK inheriting its team through ScopeTeamID.
	var teamPolicy *configstoreTables.TableTeamModelPolicy
	if teamID := vk.EffectiveTeamID(); teamID != nil {
		if tp, _ := r.getTeamModelPolicy(*teamID, string(provider)); tp != nil {
			teamPolicy = tp
		}
	}

	// Pass 1: blacklist check. VK and team blacklists both block (union semantics).
	// Blacklists always win — applied before any allowlist scan.
	if teamPolicy != nil && schemas.BlackList(teamPolicy.BlacklistedModels).IsBlocked(model) {
		return false
	}
	for _, pc := range vk.ProviderConfigs {
		if pc.Provider == string(provider) && pc.BlacklistedModels.IsBlocked(model) {
			return false
		}
	}

	// Pass 2: allowlist check — model is allowed if any matching config permits it
	// AND the team policy (when set) also permits it (intersection / D6).
	for _, pc := range vk.ProviderConfigs {
		if pc.Provider != string(provider) {
			continue
		}
		vkAllows := false
		if r.modelCatalog != nil && r.governanceInMemoryStore != nil {
			providerConfig, ok := r.governanceInMemoryStore.GetConfiguredProviders()[provider]
			providerConfigPtr := &providerConfig
			if !ok {
				providerConfigPtr = nil
			}
			vkAllows = r.modelCatalog.IsModelAllowedForProvider(provider, model, providerConfigPtr, pc.AllowedModels)
		} else {
			vkAllows = pc.AllowedModels.IsAllowed(model)
		}
		if !vkAllows {
			continue
		}
		// VK allows — gate on team ACL (intersection / D6). An empty/unrestricted
		// team policy is a no-op here (VK allow alone suffices). Delegates to the
		// shared predicate so this per-request gate and the GET /v1/models listing
		// filter can never disagree about what a team may use.
		if TeamPolicyAllowsModel(teamPolicy, model) {
			return true
		}
	}

	return false
}

// getTeamModelPolicy fetches the per-team ACL row for a provider, going through
// the in-memory cache on LocalGovernanceStore when available. Returns (nil,
// nil) when the cache does not surface a row — the "inherit global" case.
//
// We avoid going through the existing GovernanceStore interface because the
// hot path here is one allow/deny decision per request and team ACL is
// overwhelmingly rare; a sync.Map lookup keeps the common (no-policy) case
// to a single pointer read.
//
// The store path is used as a fallback so a cluster where the local cache is
// empty (e.g. immediately after restart, before the first reload completes)
// still returns a correct answer without an extra handler route.
func (r *BudgetResolver) getTeamModelPolicy(teamID, provider string) (*configstoreTables.TableTeamModelPolicy, error) {
	if local, ok := r.store.(*LocalGovernanceStore); ok {
		return local.GetTeamModelPolicy(teamID, provider), nil
	}
	return nil, nil
}

// isProviderAllowed checks if the requested provider is allowed for this VK
func (r *BudgetResolver) isProviderAllowed(vk *configstoreTables.TableVirtualKey, provider schemas.ModelProvider) bool {
	// Empty ProviderConfigs means no providers are allowed (deny-by-default)
	if len(vk.ProviderConfigs) == 0 {
		return false
	}

	for _, pc := range vk.ProviderConfigs {
		if pc.Provider == string(provider) {
			return true
		}
	}

	return false
}

// checkRateLimitHierarchy checks provider-level rate limits first, then VK rate limits using flexible approach
func (r *BudgetResolver) checkRateLimitHierarchy(ctx context.Context, vk *configstoreTables.TableVirtualKey, request *EvaluationRequest) *EvaluationResult {
	if decision, err := r.store.CheckVirtualKeyRateLimit(ctx, vk, request, nil, nil); err != nil || isRateLimitViolation(decision) {
		// Check provider-level first (matching check order), then VK-level.
		// Resolve by ID from the canonical rate-limit map because embedded
		// references can intentionally remain stale after request-time resets.
		var rateLimitInfo *configstoreTables.TableRateLimit
		for _, pc := range vk.ProviderConfigs {
			if pc.Provider == string(request.Provider) && pc.RateLimitID != nil {
				rateLimitInfo = r.store.LoadRateLimit(ctx, *pc.RateLimitID)
				break
			}
		}
		if rateLimitInfo == nil && vk.RateLimitID != nil {
			rateLimitInfo = r.store.LoadRateLimit(ctx, *vk.RateLimitID)
		}
		return &EvaluationResult{
			Decision:      decision,
			Reason:        fmt.Sprintf("Rate limit check failed: %s", reasonFromErr(err, decision)),
			VirtualKey:    vk,
			RateLimitInfo: rateLimitInfo,
		}
	}

	return nil // No rate limit violations
}

// checkBudgetHierarchy checks the budget hierarchy atomically (VK → Team → Customer)
func (r *BudgetResolver) checkBudgetHierarchy(ctx context.Context, vk *configstoreTables.TableVirtualKey, request *EvaluationRequest) *EvaluationResult {
	// Use atomic budget checking to prevent race conditions
	if decision, err := r.store.CheckVirtualKeyBudget(ctx, vk, request, nil); err != nil || isBudgetViolation(decision) {
		r.logger.Debug(fmt.Sprintf("Atomic budget exceeded for VK %s: %s", vk.ID, reasonFromErr(err, decision)))
		result := &EvaluationResult{
			Decision:   decision,
			Reason:     fmt.Sprintf("Budget exceeded: %s", reasonFromErr(err, decision)),
			VirtualKey: vk,
		}
		// Without this populate, BudgetInfo stays nil on the 402 path and the
		// EnqueueBudgetExceeded loop in main.go has nothing to enqueue (M-2).
		r.populateBudgetInfo(result, r.budgetsForVKHierarchy(ctx, vk, request.Provider))
		return result
	}
	return nil // No budget violations
}

// Helper methods for provider config validation (used by TransportInterceptor)

// isProviderBudgetViolated checks if a provider config's budget is violated
func (r *BudgetResolver) isProviderBudgetViolated(ctx context.Context, vk *configstoreTables.TableVirtualKey, config configstoreTables.TableVirtualKeyProviderConfig) bool {
	request := &EvaluationRequest{Provider: schemas.ModelProvider(config.Provider)}

	// 1. Check global provider-level budget first
	if _, err := r.store.CheckProviderBudget(ctx, request, nil); err != nil {
		r.logger.Debug(fmt.Sprintf("Global provider budget exceeded for provider %s: %s", config.Provider, err.Error()))
		return true
	}

	// 2. Check VK-level provider config budget
	if len(config.Budgets) == 0 {
		return false
	}
	if _, err := r.store.CheckVirtualKeyBudget(ctx, vk, request, nil); err != nil {
		r.logger.Debug(fmt.Sprintf("VK provider config budget exceeded for VK %s: %s", vk.ID, err.Error()))
		return true
	}
	return false
}

// isProviderRateLimitViolated checks if a provider config's rate limit is violated
func (r *BudgetResolver) isProviderRateLimitViolated(ctx context.Context, vk *configstoreTables.TableVirtualKey, config configstoreTables.TableVirtualKeyProviderConfig) bool {
	request := &EvaluationRequest{Provider: schemas.ModelProvider(config.Provider)}

	// 1. Check global provider-level rate limit first
	if decision, err := r.store.CheckProviderRateLimit(ctx, request, nil, nil); err != nil || isRateLimitViolation(decision) {
		r.logger.Debug(fmt.Sprintf("Global provider rate limit exceeded for provider %s", config.Provider))
		return true
	}

	// 2. Check VK-level provider config rate limit
	if config.RateLimitID == nil {
		return false
	}
	decision, err := r.store.CheckVirtualKeyRateLimit(ctx, vk, request, nil, nil)
	if err != nil || isRateLimitViolation(decision) {
		r.logger.Debug(fmt.Sprintf("VK provider config rate limit exceeded for VK %s, provider %s", vk.ID, config.Provider))
		return true
	}
	return false
}

// isRateLimitViolation returns true if the decision indicates a rate limit violation
func isRateLimitViolation(decision Decision) bool {
	return decision == DecisionRateLimited || decision == DecisionTokenLimited || decision == DecisionRequestLimited
}

// isBudgetViolation returns true if the decision indicates a budget violation.
func isBudgetViolation(decision Decision) bool {
	return decision == DecisionBudgetExceeded
}

// reasonFromErr yields a non-nil-safe reason string. When the store returns a
// non-allow decision without an accompanying error, err.Error() would panic —
// fall back to a generic phrase that still names the decision.
func reasonFromErr(err error, decision Decision) string {
	if err != nil {
		return err.Error()
	}
	return fmt.Sprintf("policy violation (%s)", decision)
}
