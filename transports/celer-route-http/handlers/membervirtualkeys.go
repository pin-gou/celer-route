package handlers

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/fasthttp/router"
	"github.com/google/uuid"
	"github.com/pin-gou/celer-route/core/schemas"
	"github.com/pin-gou/celer-route/framework/configstore"
	"github.com/pin-gou/celer-route/framework/configstore/tables"
	"github.com/pin-gou/celer-route/framework/temptoken"
	"github.com/pin-gou/celer-route/plugins/governance"
	"github.com/pin-gou/celer-route/transports/celer-route-http/lib"
	"github.com/valyala/fasthttp"
	"gorm.io/gorm"
)

// MemberVirtualKeyHandler serves the member self-service creation endpoint.
//
// Team administrators express a "team package" by maintaining a team-owned
// virtual key (TeamID set) whose provider configs carry the team's purchased
// provider keys. A member never edits that key; they create their own VK scoped
// to the team, and the handler derives its provider configs from the team-owned
// template:
//
//   - ownership: UserID = caller, ScopeTeamID = team, TeamID = nil
//   - provider configs: copied provider / allowed_models / blacklisted_models /
//     keys from every team-owned VK, then narrowed by TableTeamModelPolicy
//   - no budgets/rate limits copied: budgets and rate limits configured on a
//     team template VK or its provider configs are intentionally NOT inherited
//     by member-derived keys; team budgets/rate limits apply at the team level
//     and member quota lives in the user-scoped model config (P2)
//
// The identity always comes from the member session
// (BifrostContextKeyMemberUserID); a user_id in the body is never trusted.
type MemberVirtualKeyHandler struct {
	store             configstore.ConfigStore
	governanceManager GovernanceManager
	tempTokens        *temptoken.Service

	// nameSuffix produces the random half of a generated VK name. Tests override
	// it to exercise the collision-retry loop deterministically.
	nameSuffix func() string
}

// SetTempTokenService wires the temp-token service so rotating/disabling a key
// immediately revokes any short-lived member_self_test token bound to it.
func (h *MemberVirtualKeyHandler) SetTempTokenService(svc *temptoken.Service) {
	h.tempTokens = svc
}

// NewMemberVirtualKeyHandler wires the handler. governanceManager may be nil
// when the governance plugin is not loaded; the created key is then returned
// straight from the config store instead of being reloaded into memory.
func NewMemberVirtualKeyHandler(store configstore.ConfigStore, governanceManager GovernanceManager) *MemberVirtualKeyHandler {
	return &MemberVirtualKeyHandler{store: store, governanceManager: governanceManager}
}

// RegisterRoutes wires the member virtual-key endpoints behind the member
// middleware. GET on /api/member/virtual-keys is owned by MemberPortalHandler.
func (h *MemberVirtualKeyHandler) RegisterRoutes(r *router.Router, memberMW ...schemas.BifrostHTTPMiddleware) {
	r.POST("/api/member/virtual-keys", lib.ChainMiddlewares(h.createVirtualKey, memberMW...))
	r.POST("/api/member/virtual-keys/{vk_id}/rotate", lib.ChainMiddlewares(h.rotateVirtualKey, memberMW...))
	r.POST("/api/member/virtual-keys/{vk_id}/disable", lib.ChainMiddlewares(h.disableVirtualKey, memberMW...))
}

// memberCreateVirtualKeyRequest is the body for the member endpoint. Only
// routing hints live here — identity is never accepted from the client.
type memberCreateVirtualKeyRequest struct {
	Name      *string `json:"name,omitempty"`
	TeamID    *string `json:"team_id,omitempty"`
	ExpiresAt *string `json:"expires_at,omitempty"`
}

func (h *MemberVirtualKeyHandler) createVirtualKey(ctx *fasthttp.RequestCtx) {
	userID, ok := ctx.UserValue(schemas.BifrostContextKeyMemberUserID).(string)
	if !ok || userID == "" {
		SendError(ctx, fasthttp.StatusUnauthorized, "Unauthorized")
		return
	}

	var req memberCreateVirtualKeyRequest
	if body := ctx.PostBody(); len(strings.TrimSpace(string(body))) > 0 {
		if err := json.Unmarshal(body, &req); err != nil {
			SendError(ctx, fasthttp.StatusBadRequest, "Invalid JSON")
			return
		}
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

	teamID, apiErr := h.resolveMemberTeam(ctx, userID, req.TeamID)
	if apiErr != nil {
		SendError(ctx, apiErr.status, apiErr.message)
		return
	}

	var expiresAt *time.Time
	if req.ExpiresAt != nil && strings.TrimSpace(*req.ExpiresAt) != "" {
		parsed, err := time.Parse(time.RFC3339, *req.ExpiresAt)
		if err != nil {
			SendError(ctx, fasthttp.StatusBadRequest, "expires_at must be an RFC3339 timestamp")
			return
		}
		if !parsed.After(time.Now().UTC()) {
			SendError(ctx, fasthttp.StatusBadRequest, "expires_at must be a future timestamp")
			return
		}
		expiresAt = &parsed
	}

	// Load the team-owned template key(s). These carry the provider configs the
	// team actually purchased; without one there is nothing legitimate to grant.
	teamVKs, _, err := h.store.GetVirtualKeysPaginated(ctx, configstore.VirtualKeyQueryParams{TeamID: teamID, Limit: 1000})
	if err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to load the team's shared configuration: %v", err))
		return
	}
	now := time.Now().UTC()
	active := activeTeamTemplateVKs(teamVKs, now)
	if len(active) == 0 {
		SendError(ctx, fasthttp.StatusConflict, "team has no shared provider configuration yet; ask an administrator to attach the team's provider keys first")
		return
	}

	policies, err := h.store.ListTeamModelPolicies(ctx, teamID)
	if err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to load the team's model policies: %v", err))
		return
	}
	providerConfigs := usableMemberProviderConfigs(deriveMemberProviderConfigs(active, policies))
	if len(providerConfigs) == 0 {
		SendError(ctx, fasthttp.StatusConflict, "team has no usable shared provider configuration yet; ask an administrator to add explicit provider keys to the team's shared key")
		return
	}

	explicitName := ""
	if req.Name != nil {
		explicitName = strings.TrimSpace(*req.Name)
	}

	const maxNameAttempts = 3
	var vk *tables.TableVirtualKey
	for attempt := 0; attempt < maxNameAttempts; attempt++ {
		name := explicitName
		if name == "" {
			name = h.generatedVirtualKeyName(user.Email)
		}
		candidate := &tables.TableVirtualKey{
			ID:              uuid.NewString(),
			Name:            name,
			Value:           *schemas.NewSecretVar(governance.GenerateVirtualKey()),
			Description:     "Member key issued from the team's shared provider configuration",
			UserID:          &userID,
			ScopeTeamID:     &teamID,
			IsActive:        schemas.Ptr(true),
			ExpiresAt:       expiresAt,
			CreatedByUserID: &userID,
		}
		err := h.store.ExecuteTransaction(ctx, func(tx *gorm.DB) error {
			if err := h.store.CreateVirtualKey(ctx, candidate, tx); err != nil {
				return err
			}
			for i := range providerConfigs {
				pc := providerConfigs[i]
				pc.VirtualKeyID = candidate.ID
				if err := h.store.CreateVirtualKeyProviderConfig(ctx, &pc, tx); err != nil {
					return err
				}
			}
			return nil
		})
		if err == nil {
			vk = candidate
			break
		}
		// Only an auto-generated name is retried: an explicit duplicate is the
		// caller's mistake and must surface, not be silently renamed.
		if explicitName == "" && isAlreadyExistsError(err) {
			continue
		}
		if isAlreadyExistsError(err) {
			SendError(ctx, fasthttp.StatusConflict, "A virtual key with this name already exists")
			return
		}
		SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to create virtual key: %v", err))
		return
	}
	if vk == nil {
		SendError(ctx, fasthttp.StatusConflict, "Could not allocate a unique virtual key name; please retry")
		return
	}

	loaded := vk
	if h.governanceManager != nil {
		if preloaded, err := h.governanceManager.ReloadVirtualKey(ctx, vk.ID); err == nil && preloaded != nil {
			loaded = preloaded
		}
	}
	if loaded == vk {
		if stored, err := h.store.GetVirtualKey(ctx, vk.ID); err == nil && stored != nil {
			loaded = stored
		}
	}

	// The 201 response is intentionally narrowed to the one-time secret view:
	// members must receive the plaintext value once, but never the team's
	// provider key metadata (provider_configs[].keys), MCP configs or internal
	// fields that the full TableVirtualKey carries for administrators. The
	// governance reload above still runs and the response reflects the created
	// row; only the serialized shape is trimmed.
	teamName := memberVKTeamName(loaded, nil)
	if teamName == "" {
		teamName = memberVKTeamName(vk, nil)
	}
	if teamName == "" {
		if team, err := h.store.GetTeam(ctx, teamID); err == nil && team != nil {
			teamName = team.Name
		}
	}

	SendJSONWithStatus(ctx, map[string]any{
		"virtual_key": memberVirtualKeySecretView(vk, teamName),
		"message":     "Virtual key created successfully",
	}, fasthttp.StatusCreated)
}

// memberVirtualKeyPublicView renders the basic member-facing fields of a VK
// without its secret value. Disable responses use this shape so the plaintext
// never leaks through TableVirtualKey.MarshalJSON (which serializes Value).
func memberVirtualKeyPublicView(vk *tables.TableVirtualKey, teamName string) map[string]any {
	return map[string]any{
		"id":            vk.ID,
		"name":          vk.Name,
		"team_id":       vk.TeamID,
		"scope_team_id": vk.ScopeTeamID,
		"team_name":     teamName,
		"is_active":     vk.IsActiveValue(),
		"expires_at":    vk.ExpiresAt,
		"updated_at":    vk.UpdatedAt.UTC().Format(time.RFC3339),
	}
}

// memberVirtualKeySecretView is the one-time reveal shape returned by creation
// and rotation: newly generated plaintext value plus basic identifying fields,
// without provider key metadata or internal table columns.
func memberVirtualKeySecretView(vk *tables.TableVirtualKey, teamName string) map[string]any {
	view := memberVirtualKeyPublicView(vk, teamName)
	view["value"] = vk.Value.GetValue()
	return view
}

// loadOwnedMemberVirtualKey returns the VK when it exists and is owned by the
// caller. Missing and foreign keys collapse to the same 404 so the endpoint
// never reveals whether another member's VK id exists.
func (h *MemberVirtualKeyHandler) loadOwnedMemberVirtualKey(ctx *fasthttp.RequestCtx, userID, vkID string) (*tables.TableVirtualKey, int, string) {
	vk, err := h.store.GetVirtualKey(ctx, vkID)
	if err != nil {
		if errors.Is(err, configstore.ErrNotFound) {
			return nil, fasthttp.StatusNotFound, "Virtual key not found"
		}
		return nil, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to load virtual key: %v", err)
	}
	if vk == nil || vk.UserID == nil || *vk.UserID != userID {
		return nil, fasthttp.StatusNotFound, "Virtual key not found"
	}
	return vk, 0, ""
}

// rotateVirtualKey handles POST /api/member/virtual-keys/{vk_id}/rotate.
// Only the member who owns the key may rotate it; the new plaintext value is
// returned exactly once in this response. An inactive or expired key cannot be
// rotated because the member has no way to re-enable or extend it here — they
// should create a fresh key instead.
func (h *MemberVirtualKeyHandler) rotateVirtualKey(ctx *fasthttp.RequestCtx) {
	userID, ok := ctx.UserValue(schemas.BifrostContextKeyMemberUserID).(string)
	if !ok || userID == "" {
		SendError(ctx, fasthttp.StatusUnauthorized, "Unauthorized")
		return
	}
	vkID, _ := ctx.UserValue("vk_id").(string)
	if strings.TrimSpace(vkID) == "" {
		logAudit("member_vk.rotate", auditActorMember, userID, auditOutcomeFail, "reason", "vk_id_required")
		SendError(ctx, fasthttp.StatusBadRequest, "vk_id is required")
		return
	}

	vk, status, msg := h.loadOwnedMemberVirtualKey(ctx, userID, vkID)
	if status != 0 {
		logAudit("member_vk.rotate", auditActorMember, userID, auditOutcomeFail,
			"vk_id", vkID, "reason", "not_found_or_forbidden")
		SendError(ctx, status, msg)
		return
	}
	if !vk.IsActiveValue() || vk.IsExpiredAt(time.Now().UTC()) {
		logAudit("member_vk.rotate", auditActorMember, userID, auditOutcomeFail,
			"vk_id", vkID, "reason", "inactive_or_expired")
		SendError(ctx, fasthttp.StatusConflict, "virtual key is inactive or expired; create a new key instead")
		return
	}

	oldValue := vk.Value.GetValue()
	newValue := governance.GenerateVirtualKey()
	for newValue == oldValue {
		newValue = governance.GenerateVirtualKey()
	}
	vk.Value = *schemas.NewSecretVar(newValue)
	if err := h.store.UpdateVirtualKey(ctx, vk); err != nil {
		logAudit("member_vk.rotate", auditActorMember, userID, auditOutcomeFail,
			"vk_id", vkID, "reason", "update_failed")
		SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to rotate virtual key: %v", err))
		return
	}

	// The DB write already committed the new secret. A reload failure must be
	// non-fatal here: returning an error would drop the only chance to hand the
	// plaintext value back to the member. Log it; the next config load picks up
	// the persisted value.
	if h.governanceManager != nil {
		if _, err := h.governanceManager.ReloadVirtualKey(ctx, vk.ID); err != nil {
			logger.Warn("Failed to reload rotated virtual key %s into governance snapshot: %v", vk.ID, err)
		}
	}

	revokeMemberSelfTestTokens(ctx, h.tempTokens, []string{vk.ID})
	logAudit("member_vk.rotate", auditActorMember, userID, auditOutcomeOK, "vk_id", vk.ID)
	persistAuditEvent(ctx, h.store, auditEvent{
		ActorType:  auditActorMember,
		ActorID:    userID,
		Action:     "member_vk.rotate",
		TargetType: "virtual_key",
		TargetID:   vk.ID,
		TeamID:     memberVKAuditTeamID(vk),
		Summary:    fmt.Sprintf("rotated member virtual key %s", vk.Name),
		After:      map[string]any{"vk_id": vk.ID, "name": vk.Name, "is_active": vk.IsActiveValue()},
	})
	SendJSON(ctx, map[string]any{
		"message":     "Virtual key rotated successfully",
		"virtual_key": memberVirtualKeySecretView(vk, memberVKTeamName(vk, nil)),
	})
}

// disableVirtualKey handles POST /api/member/virtual-keys/{vk_id}/disable.
// Only the owner may disable it; already-disabled keys return success
// idempotently with the current state (never the secret value).
func (h *MemberVirtualKeyHandler) disableVirtualKey(ctx *fasthttp.RequestCtx) {
	userID, ok := ctx.UserValue(schemas.BifrostContextKeyMemberUserID).(string)
	if !ok || userID == "" {
		SendError(ctx, fasthttp.StatusUnauthorized, "Unauthorized")
		return
	}
	vkID, _ := ctx.UserValue("vk_id").(string)
	if strings.TrimSpace(vkID) == "" {
		logAudit("member_vk.disable", auditActorMember, userID, auditOutcomeFail, "reason", "vk_id_required")
		SendError(ctx, fasthttp.StatusBadRequest, "vk_id is required")
		return
	}

	vk, status, msg := h.loadOwnedMemberVirtualKey(ctx, userID, vkID)
	if status != 0 {
		logAudit("member_vk.disable", auditActorMember, userID, auditOutcomeFail,
			"vk_id", vkID, "reason", "not_found_or_forbidden")
		SendError(ctx, status, msg)
		return
	}

	teamName := memberVKTeamName(vk, nil)
	if !vk.IsActiveValue() {
		revokeMemberSelfTestTokens(ctx, h.tempTokens, []string{vk.ID})
		logAudit("member_vk.disable", auditActorMember, userID, auditOutcomeOK,
			"vk_id", vk.ID, "state", "already_disabled")
		SendJSON(ctx, map[string]any{
			"message":     "Virtual key is already disabled",
			"virtual_key": memberVirtualKeyPublicView(vk, teamName),
		})
		return
	}

	vk.IsActive = schemas.Ptr(false)
	if err := h.store.UpdateVirtualKey(ctx, vk); err != nil {
		logAudit("member_vk.disable", auditActorMember, userID, auditOutcomeFail,
			"vk_id", vk.ID, "reason", "update_failed")
		SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to disable virtual key: %v", err))
		return
	}

	// Non-fatal reload mirrors the rotation and leave-team paths: the DB flag
	// is authoritative and the next config load will enforce it.
	if h.governanceManager != nil {
		if _, err := h.governanceManager.ReloadVirtualKey(ctx, vk.ID); err != nil {
			logger.Warn("Failed to reload disabled virtual key %s into governance snapshot: %v", vk.ID, err)
		}
	}

	revokeMemberSelfTestTokens(ctx, h.tempTokens, []string{vk.ID})
	logAudit("member_vk.disable", auditActorMember, userID, auditOutcomeOK, "vk_id", vk.ID)
	persistAuditEvent(ctx, h.store, auditEvent{
		ActorType:  auditActorMember,
		ActorID:    userID,
		Action:     "member_vk.disable",
		TargetType: "virtual_key",
		TargetID:   vk.ID,
		TeamID:     memberVKAuditTeamID(vk),
		Summary:    fmt.Sprintf("disabled member virtual key %s", vk.Name),
		Before:     map[string]any{"is_active": true},
		After:      map[string]any{"vk_id": vk.ID, "name": vk.Name, "is_active": false},
	})
	SendJSON(ctx, map[string]any{
		"message":     "Virtual key disabled successfully",
		"virtual_key": memberVirtualKeyPublicView(vk, teamName),
	})
}

type memberAPIError struct {
	status  int
	message string
}

// resolveMemberTeam picks the team the new key should inherit. A body-supplied
// team_id must be one the caller is an active member of; otherwise the single
// active membership is used. Zero or multiple memberships are ambiguous and must
// be resolved by the caller (join a team / name one).
func (h *MemberVirtualKeyHandler) resolveMemberTeam(ctx *fasthttp.RequestCtx, userID string, requested *string) (string, *memberAPIError) {
	memberships, err := h.store.GetUserTeamMemberships(ctx, userID)
	if err != nil {
		return "", &memberAPIError{fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to load team memberships: %v", err)}
	}
	active := make([]tables.TableTeamMember, 0, len(memberships))
	for _, m := range memberships {
		if m.Status == tables.TeamMemberStatusActive {
			active = append(active, m)
		}
	}

	if requested != nil && strings.TrimSpace(*requested) != "" {
		teamID := strings.TrimSpace(*requested)
		for _, m := range active {
			if m.TeamID == teamID {
				return teamID, nil
			}
		}
		return "", &memberAPIError{fasthttp.StatusForbidden, "you are not an active member of the requested team"}
	}

	switch len(active) {
	case 0:
		return "", &memberAPIError{fasthttp.StatusBadRequest, "you are not an active member of any team"}
	case 1:
		return active[0].TeamID, nil
	default:
		return "", &memberAPIError{fasthttp.StatusBadRequest, "you belong to multiple teams; specify team_id"}
	}
}

// generatedVirtualKeyName builds "<email-local-part>-<8 random hex chars>".
func (h *MemberVirtualKeyHandler) generatedVirtualKeyName(email string) string {
	prefix := email
	if at := strings.IndexByte(prefix, '@'); at >= 0 {
		prefix = prefix[:at]
	}
	prefix = sanitizeVirtualKeyNamePrefix(prefix)
	if prefix == "" {
		prefix = "member"
	}
	return prefix + "-" + h.randomNameSuffix()
}

func (h *MemberVirtualKeyHandler) randomNameSuffix() string {
	if h.nameSuffix != nil {
		return h.nameSuffix()
	}
	buf := make([]byte, 4)
	if _, err := rand.Read(buf); err != nil {
		// crypto/rand failing is exceptional; fall back to a time-derived suffix
		// rather than failing key creation outright.
		return fmt.Sprintf("%08x", time.Now().UnixNano()&0xffffffff)
	}
	return hex.EncodeToString(buf)
}

func sanitizeVirtualKeyNamePrefix(raw string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(raw) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
		case r == '-' || r == '_' || r == '.':
			b.WriteByte('-')
		}
	}
	return strings.Trim(b.String(), "-")
}

func isAlreadyExistsError(err error) bool {
	return err != nil && strings.Contains(err.Error(), configstore.ErrAlreadyExists.Error())
}

// activeTeamTemplateVKs keeps the team-owned VKs that are currently usable as
// a member-key template: active and not expired. Shared by member key creation
// and the member setup-guide team visibility so both agree on what "the team has
// a live shared configuration" means.
func activeTeamTemplateVKs(teamVKs []tables.TableVirtualKey, now time.Time) []tables.TableVirtualKey {
	active := make([]tables.TableVirtualKey, 0, len(teamVKs))
	for i := range teamVKs {
		if !teamVKs[i].IsActiveValue() || teamVKs[i].IsExpiredAt(now) {
			continue
		}
		active = append(active, teamVKs[i])
	}
	return active
}

// providerConfigHasExplicitKeys reports whether a derived provider config
// carries at least one explicit provider key. Legacy templates with
// allow_all_keys=true derive to AllowAllKeys=false with an empty Keys slice and
// are deny-all, so callers use this to keep them out of the usable set.
func providerConfigHasExplicitKeys(pc *tables.TableVirtualKeyProviderConfig) bool {
	return pc != nil && len(pc.Keys) > 0
}

// usableMemberProviderConfigs drops derived provider configs that carry no
// explicit provider keys (legacy allow_all_keys templates derive to a deny-all
// entry). Member key creation and the setup-guide shared_config_ready precheck
// both use this so they agree on what "the team can issue working keys" means.
func usableMemberProviderConfigs(configs []tables.TableVirtualKeyProviderConfig) []tables.TableVirtualKeyProviderConfig {
	out := make([]tables.TableVirtualKeyProviderConfig, 0, len(configs))
	for i := range configs {
		if !providerConfigHasExplicitKeys(&configs[i]) {
			continue
		}
		out = append(out, configs[i])
	}
	return out
}

// deriveMemberProviderConfigs turns the team-owned templates into the provider
// configs for a member key.
//
// Multiple team-owned VKs are merged per provider: keys and allowed models are
// unioned (the team bought all of them), blacklists are unioned (restrictions are
// additive), and an unrestricted allowlist wins. The team model policy is then
// applied as the upper bound — allowed models are intersected, blacklisted models
// are unioned — so the result never exceeds what the team is allowed to use.
//
// allow_all_keys is always false on the result: a member key must stay on the
// keys the team explicitly purchased (decision 7). A legacy template that still
// carries allow_all_keys=true therefore yields a deny-all provider entry until an
// administrator lists the keys, rather than silently widening to the global pool.
//
// Budgets and rate limits on the template VK or its provider configs are
// intentionally not copied onto the derived configs (R10): team budget/rate-limit
// limits take effect at the team level, and copying them onto every member key
// would duplicate enforcement. Admin-facing copy makes this explicit.
func deriveMemberProviderConfigs(teamVKs []tables.TableVirtualKey, policies []tables.TableTeamModelPolicy) []tables.TableVirtualKeyProviderConfig {
	byProvider := map[string]*tables.TableVirtualKeyProviderConfig{}
	for i := range teamVKs {
		for j := range teamVKs[i].ProviderConfigs {
			src := &teamVKs[i].ProviderConfigs[j]
			provider := strings.ToLower(strings.TrimSpace(src.Provider))
			if provider == "" {
				continue
			}
			dst, ok := byProvider[provider]
			if !ok {
				cloned := tables.TableVirtualKeyProviderConfig{
					Provider:          src.Provider,
					Weight:            cloneFloat64Ptr(src.Weight),
					AllowedModels:     schemaWhiteList(src.AllowedModels),
					BlacklistedModels: schemaBlackList(src.BlacklistedModels),
					AllowAllKeys:      false,
					Keys:              cloneKeys(src.Keys),
				}
				byProvider[provider] = &cloned
				continue
			}
			dst.AllowedModels = unionWhiteList(dst.AllowedModels, src.AllowedModels)
			dst.BlacklistedModels = unionBlackList(dst.BlacklistedModels, src.BlacklistedModels)
			dst.Keys = unionKeys(dst.Keys, src.Keys)
			if dst.Weight == nil && src.Weight != nil {
				dst.Weight = cloneFloat64Ptr(src.Weight)
			}
		}
	}

	policyByProvider := make(map[string]tables.TableTeamModelPolicy, len(policies))
	for i := range policies {
		policyByProvider[strings.ToLower(strings.TrimSpace(policies[i].Provider))] = policies[i]
	}

	providers := make([]string, 0, len(byProvider))
	for provider := range byProvider {
		providers = append(providers, provider)
	}
	sort.Strings(providers)

	out := make([]tables.TableVirtualKeyProviderConfig, 0, len(providers))
	for _, provider := range providers {
		pc := *byProvider[provider]
		if policy, ok := policyByProvider[provider]; ok && !policy.IsUnrestricted() {
			if len(policy.AllowedModels) > 0 {
				pc.AllowedModels = intersectWhiteList(pc.AllowedModels, policy.AllowedModels)
			}
			pc.BlacklistedModels = unionBlackList(pc.BlacklistedModels, policy.BlacklistedModels)
		}
		out = append(out, pc)
	}
	return out
}

func cloneFloat64Ptr(v *float64) *float64 {
	if v == nil {
		return nil
	}
	c := *v
	return &c
}

func cloneKeys(keys []tables.TableKey) []tables.TableKey {
	if len(keys) == 0 {
		return nil
	}
	out := make([]tables.TableKey, len(keys))
	copy(out, keys)
	return out
}

func schemaWhiteList(in []string) schemas.WhiteList {
	if in == nil {
		return nil
	}
	return append(schemas.WhiteList(nil), in...)
}

func schemaBlackList(in []string) schemas.BlackList {
	if in == nil {
		return nil
	}
	return append(schemas.BlackList(nil), in...)
}

// unionWhiteList unions two allowlists. Either side being ["*"] yields ["*"];
// an empty side contributes nothing.
func unionWhiteList(a, b []string) schemas.WhiteList {
	if containsWildcard(a) || containsWildcard(b) {
		return schemas.WhiteList{"*"}
	}
	seen := make(map[string]struct{}, len(a)+len(b))
	out := make(schemas.WhiteList, 0, len(a)+len(b))
	for _, list := range [][]string{a, b} {
		for _, m := range list {
			if _, ok := seen[m]; ok {
				continue
			}
			seen[m] = struct{}{}
			out = append(out, m)
		}
	}
	sort.Strings(out)
	return out
}

// unionBlackList unions two blocklists. ["*"] stays ["*"] and dominates.
func unionBlackList(a, b []string) schemas.BlackList {
	if containsWildcard(a) || containsWildcard(b) {
		return schemas.BlackList{"*"}
	}
	seen := make(map[string]struct{}, len(a)+len(b))
	out := make(schemas.BlackList, 0, len(a)+len(b))
	for _, list := range [][]string{a, b} {
		for _, m := range list {
			if _, ok := seen[m]; ok {
				continue
			}
			seen[m] = struct{}{}
			out = append(out, m)
		}
	}
	sort.Strings(out)
	return out
}

// intersectWhiteList keeps the models allowed by both sides. An empty allowlist
// means "nothing allowed", so intersecting with empty stays empty. ["*"] on
// either side defers to the other side.
func intersectWhiteList(allowed, bound []string) schemas.WhiteList {
	if len(bound) == 0 {
		return nil
	}
	if containsWildcard(bound) {
		return append(schemas.WhiteList(nil), allowed...)
	}
	if containsWildcard(allowed) {
		return append(schemas.WhiteList(nil), bound...)
	}
	if len(allowed) == 0 {
		return nil
	}
	boundSet := make(map[string]struct{}, len(bound))
	for _, m := range bound {
		boundSet[m] = struct{}{}
	}
	out := make(schemas.WhiteList, 0, len(allowed))
	for _, m := range allowed {
		if _, ok := boundSet[m]; ok {
			out = append(out, m)
		}
	}
	sort.Strings(out)
	return out
}

func containsWildcard(models []string) bool {
	for _, m := range models {
		if m == "*" {
			return true
		}
	}
	return false
}

func unionKeys(a, b []tables.TableKey) []tables.TableKey {
	seen := make(map[string]struct{}, len(a)+len(b))
	out := make([]tables.TableKey, 0, len(a)+len(b))
	for _, list := range [][]tables.TableKey{a, b} {
		for _, k := range list {
			identity := k.KeyID
			if identity == "" {
				identity = fmt.Sprintf("db:%d", k.ID)
			}
			if _, ok := seen[identity]; ok {
				continue
			}
			seen[identity] = struct{}{}
			out = append(out, k)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].ID != out[j].ID {
			return out[i].ID < out[j].ID
		}
		return out[i].KeyID < out[j].KeyID
	})
	return out
}
