package handlers

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/fasthttp/router"
	"github.com/pin-gou/celer-route/core/schemas"
	"github.com/pin-gou/celer-route/framework/configstore"
	"github.com/pin-gou/celer-route/framework/configstore/tables"
	"github.com/pin-gou/celer-route/framework/logstore"
	"github.com/pin-gou/celer-route/framework/modelcatalog"
	governanceplugin "github.com/pin-gou/celer-route/plugins/governance"
	"github.com/pin-gou/celer-route/transports/celer-route-http/lib"
	"github.com/valyala/fasthttp"
)

// MemberPortalHandler exposes the member-self-service endpoints from
// temp/team/01-identity/api.md §6. The whole surface sits behind
// MemberAuthMiddleware — every handler pulls the user id from
// BifrostContextKeyMemberUserID and never trusts a user_id supplied
// from the request body. Provider keys are NEVER returned from any of
// these handlers; the boundary from data-model.md §5.1 is enforced
// here at the wire layer, not just at the store.
type MemberPortalHandler struct {
	store        configstore.ConfigStore
	logStore     logstore.LogStore
	modelCatalog *modelcatalog.ModelCatalog
}

// SetModelCatalog wires the runtime model catalog used to enrich the member
// model list / setup guide with capability and pricing metadata. Optional: when
// nil, model entries still carry provider/model/team availability without
// metadata.
func (h *MemberPortalHandler) SetModelCatalog(mc *modelcatalog.ModelCatalog) {
	h.modelCatalog = mc
}

// NewMemberPortalHandler builds the handler. store must be non-nil.
// logStore may be nil — when the gateway runs without log persistence,
// the /usage endpoint degrades to counts only (no cost / token histogram).
func NewMemberPortalHandler(store configstore.ConfigStore, logStore logstore.LogStore) *MemberPortalHandler {
	return &MemberPortalHandler{store: store, logStore: logStore}
}

// RegisterRoutes wires the member-only endpoints. The setup-guide
// endpoint deliberately does NOT call out to a real provider — it just
// renders the openai-compatible base URL so the SDK can talk to the
// gateway.
func (h *MemberPortalHandler) RegisterRoutes(r *router.Router, memberMW ...schemas.BifrostHTTPMiddleware) {
	r.GET("/api/member/virtual-keys", lib.ChainMiddlewares(h.listVirtualKeys, memberMW...))
	r.GET("/api/member/virtual-keys/{vk_id}/quota", lib.ChainMiddlewares(h.virtualKeyQuota, memberMW...))
	r.GET("/api/member/usage", lib.ChainMiddlewares(h.usage, memberMW...))
	r.GET("/api/member/setup-guide", lib.ChainMiddlewares(h.setupGuide, memberMW...))
	r.GET("/api/member/models", lib.ChainMiddlewares(h.models, memberMW...))
	r.GET("/api/member/quota", lib.ChainMiddlewares(h.quota, memberMW...))
}

// memberVKTeamName resolves the display name of the team that governs a
// member's virtual key. Precedence follows the row's own data first
// (ScopeTeam, then the owned Team — both are preloaded on GetVirtualKey) and
// falls back to a batched name lookup keyed by team id, which is what the
// list path needs because ListVirtualKeysByUserID loads lightweight rows
// without associations.
func memberVKTeamName(vk *tables.TableVirtualKey, names map[string]string) string {
	if vk.ScopeTeam != nil && vk.ScopeTeam.Name != "" {
		return vk.ScopeTeam.Name
	}
	if vk.Team != nil && vk.Team.Name != "" {
		return vk.Team.Name
	}
	if vk.ScopeTeamID != nil {
		if name := names[*vk.ScopeTeamID]; name != "" {
			return name
		}
	}
	if vk.TeamID != nil {
		if name := names[*vk.TeamID]; name != "" {
			return name
		}
	}
	return ""
}

// resolveTeamNames collects the team ids referenced by the given VKs and
// resolves their names once per id. Names already present on preloaded
// associations are reused, so the detail endpoint (GetVirtualKey preloads
// Team/ScopeTeam) issues no extra queries; the list endpoint pays one GetTeam
// per distinct team at most. Lookup failures degrade to an empty name rather
// than failing the whole list — a deleted team must not hide a member's keys.
//
// Only team ids and names are fetched; provider keys are never touched, so the
// member-portal boundary from data-model.md §5.1 is preserved.
func (h *MemberPortalHandler) resolveTeamNames(ctx context.Context, vks []tables.TableVirtualKey) map[string]string {
	names := make(map[string]string, len(vks))
	missing := make(map[string]struct{}, len(vks))
	for i := range vks {
		vk := &vks[i]
		if vk.ScopeTeam != nil && vk.ScopeTeam.ID != "" && vk.ScopeTeam.Name != "" {
			names[vk.ScopeTeam.ID] = vk.ScopeTeam.Name
		}
		if vk.Team != nil && vk.Team.ID != "" && vk.Team.Name != "" {
			names[vk.Team.ID] = vk.Team.Name
		}
		if vk.ScopeTeamID != nil && *vk.ScopeTeamID != "" {
			missing[*vk.ScopeTeamID] = struct{}{}
		}
		if vk.TeamID != nil && *vk.TeamID != "" {
			missing[*vk.TeamID] = struct{}{}
		}
	}
	for id := range missing {
		if _, ok := names[id]; ok {
			continue
		}
		team, err := h.store.GetTeam(ctx, id)
		if err != nil || team == nil {
			continue
		}
		names[id] = team.Name
	}
	return names
}

// memberVirtualKeyListView renders the shared public field set for one of the
// caller's VKs (never the secret value or provider-key metadata).
func memberVirtualKeyListView(vk *tables.TableVirtualKey, teamNames map[string]string) map[string]any {
	return map[string]any{
		"id":            vk.ID,
		"name":          vk.Name,
		"team_id":       vk.TeamID,
		"scope_team_id": vk.ScopeTeamID,
		"team_name":     memberVKTeamName(vk, teamNames),
		"is_active":     vk.IsActiveValue(),
		"expires_at":    timeOrNil(vk.ExpiresAt),
		"updated_at":    vk.UpdatedAt.UTC().Format(time.RFC3339),
	}
}

// listVirtualKeys handles GET /api/member/virtual-keys. Returns the
// VKs owned by the current member, desensitized (no value / no
// provider key refs). virtual_keys keeps the existing "active, not
// expired" contract; disabled/expired keys are surfaced separately in
// the additive inactive_virtual_keys partition with a readable status so
// members can understand why a key disappeared without re-enabling it here.
func (h *MemberPortalHandler) listVirtualKeys(ctx *fasthttp.RequestCtx) {
	userID, ok := ctx.UserValue(schemas.BifrostContextKeyMemberUserID).(string)
	if !ok || userID == "" {
		SendError(ctx, fasthttp.StatusUnauthorized, "Unauthorized")
		return
	}
	vks, _, err := h.store.ListVirtualKeysByUserID(ctx, userID, 200, 0)
	if err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to list virtual keys: %v", err))
		return
	}
	// Self-service keys carry the team as scope_team_id (TeamID is nil), so the
	// list must report both the governance relation and a resolved team name;
	// otherwise the member cannot tell which team's configuration a key uses.
	teamNames := h.resolveTeamNames(ctx, vks)
	now := time.Now().UTC()
	out := make([]map[string]any, 0, len(vks))
	inactive := make([]map[string]any, 0)
	for i := range vks {
		vk := &vks[i]
		active := vk.IsActiveValue()
		expired := vk.IsExpiredAt(now)
		if !active || expired {
			view := memberVirtualKeyListView(vk, teamNames)
			status := "disabled"
			if active {
				status = "expired"
			}
			view["status"] = status
			inactive = append(inactive, view)
			continue
		}
		out = append(out, memberVirtualKeyListView(vk, teamNames))
	}
	SendJSON(ctx, map[string]any{
		"virtual_keys":          out,
		"count":                 len(out),
		"inactive_virtual_keys": inactive,
	})
}

// virtualKeyQuota handles GET /api/member/virtual-keys/:vk_id/quota.
// Scoped to "the current member owns this VK"; 404 if not yours so the
// endpoint doesn't leak the existence of someone else's VK id. We
// return a lightweight view that calls out ownership + lifetime; the
// full budget-vs-usage breakdown is the same numbers the public
// /api/governance/virtual-keys/quota endpoint returns for the same VK,
// so the UI can fetch that path on demand when it needs the math.
func (h *MemberPortalHandler) virtualKeyQuota(ctx *fasthttp.RequestCtx) {
	userID, ok := ctx.UserValue(schemas.BifrostContextKeyMemberUserID).(string)
	if !ok || userID == "" {
		SendError(ctx, fasthttp.StatusUnauthorized, "Unauthorized")
		return
	}
	vkID := ctx.UserValue("vk_id").(string)
	if vkID == "" {
		SendError(ctx, fasthttp.StatusBadRequest, "vk_id is required")
		return
	}
	vk, err := h.store.GetVirtualKey(ctx, vkID)
	if err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to load virtual key: %v", err))
		return
	}
	if vk == nil || vk.UserID == nil || *vk.UserID != userID {
		// Collapse "missing" and "not yours" into 404 to avoid leaking
		// the existence of someone else's VK id.
		SendError(ctx, fasthttp.StatusNotFound, "Virtual key not found")
		return
	}
	teamNames := h.resolveTeamNames(ctx, []tables.TableVirtualKey{*vk})
	SendJSON(ctx, map[string]any{
		"virtual_key_id": vk.ID,
		"name":           vk.Name,
		"is_active":      vk.IsActiveValue(),
		"team_id":        vk.TeamID,
		"scope_team_id":  vk.ScopeTeamID,
		"team_name":      memberVKTeamName(vk, teamNames),
		"expires_at":     timeOrNil(vk.ExpiresAt),
	})
}

// usage handles GET /api/member/usage. Returns the current month's cost
// and token histograms for the member's own virtual keys. The handler
// fetches the member's VKs from the config store, then queries the log
// store filtered by those VK IDs — so a member can never see another
// member's usage, and the data comes from the same source the admin
// /api/logs/histogram uses (no separate aggregation pipeline).
//
// When the log store is nil (gateway running without log persistence),
// the handler degrades to just the user profile + VK count; the UI
// renders an empty state instead of erroring.
func (h *MemberPortalHandler) usage(ctx *fasthttp.RequestCtx) {
	userID, ok := ctx.UserValue(schemas.BifrostContextKeyMemberUserID).(string)
	if !ok || userID == "" {
		SendError(ctx, fasthttp.StatusUnauthorized, "Unauthorized")
		return
	}
	user, err := h.store.GetUserByID(ctx, userID)
	if err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to load user: %v", err))
		return
	}
	if user == nil {
		SendError(ctx, fasthttp.StatusUnauthorized, "Unauthorized")
		return
	}

	// Get the member's VKs — we filter the log query by these IDs so
	// the member never sees traffic from VKs they don't own.
	vks, vkCount, err := h.store.ListVirtualKeysByUserID(ctx, userID, 100, 0)
	if err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to list virtual keys: %v", err))
		return
	}

	// Build the "current calendar month" window for the histogram.
	now := time.Now().UTC()
	monthStart := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
	filters := logstore.SearchFilters{
		StartTime: &monthStart,
		EndTime:   &now,
	}
	vkIDs := make([]string, 0, len(vks))
	for _, vk := range vks {
		vkIDs = append(vkIDs, vk.ID)
	}
	filters.VirtualKeyIDs = vkIDs

	usage := map[string]any{
		"vk_count":     vkCount,
		"period_start": monthStart.Format(time.RFC3339),
		"period_end":   now.Format(time.RFC3339),
	}

	if h.logStore != nil && len(vkIDs) > 0 {
		bucket := calculateBucketSize(&monthStart, &now)

		// Cost histogram: total cost per bucket with model breakdown.
		costHist, err := h.logStore.GetCostHistogram(ctx, filters, bucket)
		if err == nil && costHist != nil {
			totalCost := 0.0
			for _, b := range costHist.Buckets {
				totalCost += b.TotalCost
			}
			usage["total_cost"] = totalCost
			usage["cost_buckets"] = costHist.Buckets
			usage["bucket_size_seconds"] = costHist.BucketSizeSeconds
			usage["models"] = costHist.Models
		}

		// Token histogram: prompt / completion / total per bucket.
		tokenHist, err := h.logStore.GetTokenHistogram(ctx, filters, bucket)
		if err == nil && tokenHist != nil {
			var prompt, completion, total int64
			for _, b := range tokenHist.Buckets {
				prompt += b.PromptTokens
				completion += b.CompletionTokens
				total += b.TotalTokens
			}
			usage["prompt_tokens"] = prompt
			usage["completion_tokens"] = completion
			usage["total_tokens"] = total
			usage["token_buckets"] = tokenHist.Buckets
		}

		// Request count histogram.
		reqHist, err := h.logStore.GetHistogram(ctx, filters, bucket)
		if err == nil && reqHist != nil {
			var requestCount int64
			for _, b := range reqHist.Buckets {
				requestCount += b.Count
			}
			usage["request_count"] = requestCount
		}
	}

	SendJSON(ctx, map[string]any{
		"user_id":       user.ID,
		"email":         user.Email,
		"last_login_at": timeOrNil(user.LastLoginAt),
		"usage":         usage,
	})
}

// memberQuotaNote is shipped with the /api/member/quota response and echoed by
// both UIs. Member quotas are user-scoped model configs, which the governance
// resolver only enforces when request.Model != "" (EvaluateUserRequest). MCP
// tool calls carry no model, so they are deliberately not metered by this
// quota — admins must not read "quota set" as "everything is capped".
const memberQuotaNote = "member quotas apply to LLM inference requests only; MCP tool calls are not metered by this quota"

// memberTeamMemberQuotaNote explains the two quota layers shipped with the
// member quota response: the personal cross-team total and the team-scoped
// member quota. Kept additive so existing `note` semantics do not change.
const memberTeamMemberQuotaNote = "personal quota is a cross-team total; a team member quota applies only within its team and is enforced alongside personal quota and the team budget; both apply to LLM inference requests only"

// memberQuotaScope is one user-scoped model config (normally the wildcard
// model_name="*" / provider=null row that expresses the member's total quota),
// with each budget's live usage breakdown attached.
type memberQuotaScope struct {
	ModelConfigID string                 `json:"model_config_id"`
	ModelName     string                 `json:"model_name"`
	Provider      *string                `json:"provider"`
	Budgets       []quotaBudget          `json:"budgets"`
	RateLimit     *tables.TableRateLimit `json:"rate_limit,omitempty"`
}

// memberTeamQuotaBudget is the read-only team waterline exposed to a member.
// Only the fields needed to render the shared budget are returned — never the
// team's provider key metadata.
type memberTeamQuotaBudget struct {
	ID            string    `json:"id"`
	MaxLimit      float64   `json:"max_limit"`
	CurrentUsage  float64   `json:"current_usage"`
	ResetDuration string    `json:"reset_duration"`
	LastReset     time.Time `json:"last_reset"`
}

// memberTeamQuotaScope is one active team the member belongs to, with the
// team-level shared budgets and optional rate limit preloaded by GetTeam.
type memberTeamQuotaScope struct {
	TeamID    string                  `json:"team_id"`
	TeamName  string                  `json:"team_name"`
	Budgets   []memberTeamQuotaBudget `json:"budgets"`
	RateLimit *tables.TableRateLimit  `json:"rate_limit,omitempty"`
}

// memberTeamMemberQuotaView is the member-facing read-only view of a team
// member quota (D5) for the caller's own (team_id, user_id) row. Only active
// teams the caller currently belongs to are included; no provider key or other
// members' data is exposed.
type memberTeamMemberQuotaView struct {
	QuotaID       string    `json:"quota_id"`
	TeamID        string    `json:"team_id"`
	TeamName      string    `json:"team_name"`
	MaxLimit      float64   `json:"max_limit"`
	CurrentUsage  float64   `json:"current_usage"`
	ResetDuration string    `json:"reset_duration"`
	LastReset     time.Time `json:"last_reset"`
	UpdatedAt     time.Time `json:"updated_at"`
}

// memberTeamProviderAccess is one derived provider constraint for a team. It
// deliberately exposes only provider/model ACL fields — no provider keys, key
// ids, names, or values ever leave the handler.
type memberTeamProviderAccess struct {
	Provider          string   `json:"provider"`
	AllowedModels     []string `json:"allowed_models"`
	BlacklistedModels []string `json:"blacklisted_models"`
}

// memberTeamAccess is one active team's usable model constraints in the setup
// guide. shared_config_ready mirrors the member-VK creation precheck: there is
// an active template and the derived provider configs contain at least one
// explicit provider key.
type memberTeamAccess struct {
	TeamID            string                     `json:"team_id"`
	TeamName          string                     `json:"team_name"`
	SharedConfigReady bool                       `json:"shared_config_ready"`
	Providers         []memberTeamProviderAccess `json:"providers"`
}

// activeMemberships filters the membership rows down to active teams.
func activeMemberships(memberships []tables.TableTeamMember) []tables.TableTeamMember {
	out := make([]tables.TableTeamMember, 0, len(memberships))
	for i := range memberships {
		if memberships[i].Status == tables.TeamMemberStatusActive {
			out = append(out, memberships[i])
		}
	}
	return out
}

// quota handles GET /api/member/quota. It returns the current member's own
// user-scoped model configs and their budget waterline, sourced from the same
// request logs the admin quota endpoint uses. Identity comes exclusively from
// the member session (BifrostContextKeyMemberUserID) — a user_id in the query
// string or body is ignored, so a member cannot read another member's quota.
//
// When the log store is absent the budgets still render from their persisted
// current_usage instead of failing; a log query error degrades the same way
// rather than turning the whole endpoint into a 500.
func (h *MemberPortalHandler) quota(ctx *fasthttp.RequestCtx) {
	userID, ok := ctx.UserValue(schemas.BifrostContextKeyMemberUserID).(string)
	if !ok || userID == "" {
		SendError(ctx, fasthttp.StatusUnauthorized, "Unauthorized")
		return
	}
	modelConfigs, err := h.store.GetModelConfigsByScopeAndScopeIDs(ctx, tables.ModelConfigScopeUser, []string{userID})
	if err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to load member quota: %v", err))
		return
	}

	var load modelRankingsLoader
	if h.logStore != nil {
		logStore := h.logStore
		load = func(ctx context.Context, filters *logstore.SearchFilters) (*logstore.ModelRankingResult, error) {
			return logStore.GetModelRankings(ctx, *filters)
		}
	}

	now := time.Now().UTC()
	scopes := make([]memberQuotaScope, 0, len(modelConfigs))
	for i := range modelConfigs {
		mc := &modelConfigs[i]
		budgets, err := buildQuotaBudgetsWithUsage(ctx, load, "", userID, mc.Budgets, now)
		if err != nil {
			// Degrade to persisted usage rather than failing the entire view: the
			// member still needs to see the configured limit even if the log
			// aggregate is temporarily unavailable.
			budgets = make([]quotaBudget, 0, len(mc.Budgets))
			for _, b := range mc.Budgets {
				budgets = append(budgets, quotaBudget{TableBudget: b, Models: []quotaModelSpend{}})
			}
		}
		scopes = append(scopes, memberQuotaScope{
			ModelConfigID: mc.ID,
			ModelName:     mc.ModelName,
			Provider:      mc.Provider,
			Budgets:       budgets,
			RateLimit:     mc.RateLimit,
		})
	}

	memberships, err := h.store.GetUserTeamMemberships(ctx, userID)
	if err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to load team memberships: %v", err))
		return
	}
	teamScopes := make([]memberTeamQuotaScope, 0)
	activeTeamNames := make(map[string]string)
	activeTeamOrder := make([]string, 0)
	for _, m := range activeMemberships(memberships) {
		team, err := h.store.GetTeam(ctx, m.TeamID)
		if err != nil {
			if errors.Is(err, configstore.ErrNotFound) {
				continue
			}
			SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to load team quota: %v", err))
			return
		}
		if team == nil {
			continue
		}
		activeTeamNames[team.ID] = team.Name
		activeTeamOrder = append(activeTeamOrder, team.ID)
		budgets := make([]memberTeamQuotaBudget, 0, len(team.Budgets))
		for _, b := range team.Budgets {
			budgets = append(budgets, memberTeamQuotaBudget{
				ID:            b.ID,
				MaxLimit:      b.MaxLimit,
				CurrentUsage:  b.CurrentUsage,
				ResetDuration: b.ResetDuration,
				LastReset:     b.LastReset,
			})
		}
		teamScopes = append(teamScopes, memberTeamQuotaScope{
			TeamID:    team.ID,
			TeamName:  team.Name,
			Budgets:   budgets,
			RateLimit: team.RateLimit,
		})
	}

	// D5 team member quotas for the caller only, restricted to active teams the
	// caller currently belongs to. Cross-team rows or non-active memberships are
	// dropped server-side so the response cannot leak topology or stale quotas.
	quotaRows, err := h.store.ListTeamMemberQuotasByUser(ctx, userID)
	if err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to load team member quotas: %v", err))
		return
	}
	quotaByTeam := make(map[string]tables.TableTeamMemberQuota, len(quotaRows))
	for _, q := range quotaRows {
		if q.UserID != userID || q.TeamID == "" {
			continue
		}
		if _, active := activeTeamNames[q.TeamID]; !active {
			continue
		}
		quotaByTeam[q.TeamID] = q
	}
	teamMemberQuotas := make([]memberTeamMemberQuotaView, 0, len(quotaByTeam))
	for _, teamID := range activeTeamOrder {
		q, ok := quotaByTeam[teamID]
		if !ok {
			continue
		}
		teamMemberQuotas = append(teamMemberQuotas, memberTeamMemberQuotaView{
			QuotaID:       q.ID,
			TeamID:        q.TeamID,
			TeamName:      activeTeamNames[q.TeamID],
			MaxLimit:      q.MaxLimit,
			CurrentUsage:  q.CurrentUsage,
			ResetDuration: q.ResetDuration,
			LastReset:     q.LastReset,
			UpdatedAt:     q.UpdatedAt,
		})
	}

	SendJSON(ctx, map[string]any{
		"user_id":                userID,
		"scopes":                 scopes,
		"team_scopes":            teamScopes,
		"team_member_quotas":     teamMemberQuotas,
		"team_member_quota_note": memberTeamMemberQuotaNote,
		"note":                   memberQuotaNote,
	})
}

// setupGuide handles GET /api/member/setup-guide. Returns the openai-
// compatible base URL plus an SDK example; never includes provider
// credentials of any kind.
func (h *MemberPortalHandler) setupGuide(ctx *fasthttp.RequestCtx) {
	userID, ok := ctx.UserValue(schemas.BifrostContextKeyMemberUserID).(string)
	if !ok || userID == "" {
		SendError(ctx, fasthttp.StatusUnauthorized, "Unauthorized")
		return
	}
	host := string(ctx.Request.Host())
	scheme := "http"
	if string(ctx.Request.Header.Peek("X-Forwarded-Proto")) == "https" {
		scheme = "https"
	}
	base := scheme + "://" + strings.TrimSpace(host)
	vks, _, err := h.store.ListVirtualKeysByUserID(ctx, userID, 50, 0)
	if err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to list virtual keys: %v", err))
		return
	}
	keys := make([]map[string]any, 0, len(vks))
	for _, vk := range vks {
		if !vk.IsActiveValue() || vk.IsExpiredAt(time.Now().UTC()) {
			continue
		}
		keys = append(keys, map[string]any{
			"id":   vk.ID,
			"name": vk.Name,
		})
	}
	memberships, err := h.store.GetUserTeamMemberships(ctx, userID)
	if err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to load team memberships: %v", err))
		return
	}
	teamAccess, err := h.buildTeamAccess(ctx, memberships)
	if err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to load team access: %v", err))
		return
	}
	models, teams, err := h.buildMemberModels(ctx, teamAccess)
	if err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to load member models: %v", err))
		return
	}
	baseURL := base + "/v1"
	SendJSON(ctx, map[string]any{
		"base_url":        baseURL,
		"compatible_with": "openai",
		"available_keys":  keys,
		"example_request": fmt.Sprintf("curl %s/chat/completions -H 'Authorization: Bearer <your_vk_value>' -H 'Content-Type: application/json' -d '{\"model\":\"<provider/model>\",\"messages\":[{\"role\":\"user\",\"content\":\"hello\"}]}'", baseURL),
		"docs":            memberDocsURL,
		"team_access":     teamAccess,
		// Additive P3 fields (existing consumers keep working).
		"models":         models,
		"teams":          teams,
		"model_naming":   memberModelNamingInfo(),
		"error_codes":    memberSetupGuideErrorCodes(),
		"client_configs": memberSetupGuideClientConfigs(baseURL, base),
		"pricing_note":   memberModelPricingNote,
		"models_note":    memberModelAvailabilityNote,
	})
}

// memberDocsURL is the public documentation site members can open without
// access to the source repository.
const memberDocsURL = "https://pin-gou.github.io/celer-route/"

func memberModelNamingInfo() map[string]any {
	return map[string]any{
		"format":      "provider/model",
		"description": "Prefix every model id with its provider name when calling the gateway (the model list returns ready-to-use ids in this format).",
		"examples":    []string{"openai/gpt-4o", "anthropic/claude-sonnet-4", "gemini/gemini-2.5-pro"},
	}
}

func memberSetupGuideErrorCodes() []map[string]any {
	return []map[string]any{
		{"status": 401, "code": "invalid_key", "meaning": "Virtual key is missing, invalid, disabled or expired"},
		{"status": 402, "code": "budget_exceeded", "meaning": "Personal quota, team member quota or team budget exceeded"},
		{"status": 403, "code": "policy_blocked", "meaning": "Model/provider blocked by the team model policy or virtual key allowlist, or the key is disabled"},
		{"status": 429, "code": "rate_limited", "meaning": "Rate limit exceeded; retry after the indicated window"},
		{"status": 500, "code": "upstream_error", "meaning": "Upstream provider returned a 5xx error or the request failed; check My logs for the request id"},
	}
}

// memberSetupGuideClientConfigs returns copy-paste snippets for common clients.
// Every snippet uses placeholders only — never a real key value.
func memberSetupGuideClientConfigs(baseURL, rootURL string) []map[string]any {
	return []map[string]any{
		{
			"id":       "curl",
			"label":    "curl",
			"language": "bash",
			"snippet":  fmt.Sprintf("curl %s/chat/completions \\\n  -H 'Authorization: Bearer <your_vk_value>' \\\n  -H 'Content-Type: application/json' \\\n  -d '{\"model\":\"<provider/model>\",\"messages\":[{\"role\":\"user\",\"content\":\"hello\"}]}'", baseURL),
		},
		{
			"id":       "openai_python",
			"label":    "OpenAI SDK (Python)",
			"language": "python",
			"snippet": fmt.Sprintf(`from openai import OpenAI

client = OpenAI(
    base_url="%s",
    api_key="<your_vk_value>",
)

resp = client.chat.completions.create(
    model="<provider/model>",
    messages=[{"role": "user", "content": "hello"}],
)
print(resp.choices[0].message.content)`, baseURL),
		},
		{
			"id":       "openai_typescript",
			"label":    "OpenAI SDK (TypeScript)",
			"language": "typescript",
			"snippet": fmt.Sprintf(`import OpenAI from "openai";

const client = new OpenAI({
  baseURL: "%s",
  apiKey: "<your_vk_value>",
});

const resp = await client.chat.completions.create({
  model: "<provider/model>",
  messages: [{ role: "user", content: "hello" }],
});
console.log(resp.choices[0]?.message?.content);`, baseURL),
		},
		{
			"id":       "claude_code",
			"label":    "Claude Code (environment variables)",
			"language": "bash",
			"snippet": fmt.Sprintf(`export ANTHROPIC_BASE_URL="%s"
export ANTHROPIC_AUTH_TOKEN="<your_vk_value>"
# Pick a model allowed by your team, e.g. <provider/model>`, rootURL),
		},
		{
			"id":       "cursor",
			"label":    "Cursor (OpenAI override)",
			"language": "text",
			"snippet": fmt.Sprintf(`API Base URL: %s
API Key: <your_vk_value>
Model: <provider/model>`, baseURL),
		},
	}
}

// buildTeamAccess derives the per-team provider/model constraints for the
// setup guide from the same template-VK + team-policy rules used when a member
// creates a key. Provider keys are never copied into the response: only the
// provider name and the effective allowed/blacklisted model lists are exposed.
func (h *MemberPortalHandler) buildTeamAccess(ctx context.Context, memberships []tables.TableTeamMember) ([]memberTeamAccess, error) {
	now := time.Now().UTC()
	out := make([]memberTeamAccess, 0)
	for _, m := range activeMemberships(memberships) {
		team, err := h.store.GetTeam(ctx, m.TeamID)
		if err != nil {
			if errors.Is(err, configstore.ErrNotFound) {
				continue
			}
			return nil, err
		}
		if team == nil {
			continue
		}
		teamVKs, _, err := h.store.GetVirtualKeysPaginated(ctx, configstore.VirtualKeyQueryParams{TeamID: m.TeamID, Limit: 1000})
		if err != nil {
			return nil, err
		}
		active := activeTeamTemplateVKs(teamVKs, now)
		policies, err := h.store.ListTeamModelPolicies(ctx, m.TeamID)
		if err != nil {
			return nil, err
		}
		derived := usableMemberProviderConfigs(deriveMemberProviderConfigs(active, policies))
		policyByProvider := make(map[string]tables.TableTeamModelPolicy, len(policies))
		for i := range policies {
			policyByProvider[strings.ToLower(strings.TrimSpace(policies[i].Provider))] = policies[i]
		}
		providers := make([]memberTeamProviderAccess, 0, len(derived))
		for i := range derived {
			pc := &derived[i]
			policy, hasPolicy := policyByProvider[strings.ToLower(strings.TrimSpace(pc.Provider))]
			var policyPtr *tables.TableTeamModelPolicy
			if hasPolicy {
				policyPtr = &policy
			}
			allowed := effectiveMemberAllowedModels(pc, policyPtr)
			blacklisted := append([]string(nil), pc.BlacklistedModels...)
			if blacklisted == nil {
				blacklisted = []string{}
			}
			providers = append(providers, memberTeamProviderAccess{
				Provider:          pc.Provider,
				AllowedModels:     allowed,
				BlacklistedModels: blacklisted,
			})
		}
		out = append(out, memberTeamAccess{
			TeamID:            team.ID,
			TeamName:          team.Name,
			SharedConfigReady: len(active) > 0 && len(providers) > 0,
			Providers:         providers,
		})
	}
	return out, nil
}

// effectiveMemberAllowedModels narrows a derived provider allowlist with the
// team policy predicate (TeamPolicyAllowsModel) and the blacklist so the list
// the member sees matches what the resolver would permit: blacklist wins over
// any allowlist, and ["*"] on the blacklist denies every model.
func effectiveMemberAllowedModels(pc *tables.TableVirtualKeyProviderConfig, policy *tables.TableTeamModelPolicy) []string {
	if pc == nil || len(pc.AllowedModels) == 0 {
		return []string{}
	}
	if schemas.BlackList(pc.BlacklistedModels).IsBlocked("*") {
		return []string{}
	}
	if containsWildcard(pc.AllowedModels) {
		return []string{"*"}
	}
	out := make([]string, 0, len(pc.AllowedModels))
	for _, model := range pc.AllowedModels {
		if schemas.BlackList(pc.BlacklistedModels).IsBlocked(model) {
			continue
		}
		if policy != nil && !governanceplugin.TeamPolicyAllowsModel(policy, model) {
			continue
		}
		out = append(out, model)
	}
	sort.Strings(out)
	return out
}
