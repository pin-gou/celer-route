package handlers

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/fasthttp/router"
	"github.com/google/uuid"
	"github.com/pin-gou/celer-route/core/schemas"
	"github.com/pin-gou/celer-route/framework/configstore"
	"github.com/pin-gou/celer-route/framework/configstore/tables"
	"github.com/pin-gou/celer-route/framework/extnotify"
	"github.com/pin-gou/celer-route/framework/logstore"
	"github.com/pin-gou/celer-route/framework/temptoken"
	"github.com/pin-gou/celer-route/transports/celer-route-http/lib"
	"github.com/valyala/fasthttp"
)

// TeamWorkspaceHandler exposes team-scoped management endpoints for team
// owners/admins under /api/member/teams/{team_id}/... .
//
// Authorization rules (D1/D2):
//   - Caller identity comes ONLY from the member session context
//     (BifrostContextKeyMemberUserID). Request body/query user_id is ignored.
//   - Unknown team / non-member / invited / removed / cross-team caller -> 404
//     folded as "Team not found" (no topology probe oracle).
//   - Active member with role_in_team=member executing owner/admin actions -> 403.
//   - Active owner/admin allowed; additional owner-vs-admin restrictions:
//     admin cannot touch owners, cannot grant owner, can only remove members.
//   - extend_quota key requests remain platform-admin-only (403 here).
//   - Shared template VKs/provider keys are read-only safe summaries only.
type TeamWorkspaceHandler struct {
	store             configstore.ConfigStore
	governanceManager GovernanceManager
	// logStore powers the additive team health summary on the overview endpoint.
	// Nil (e.g. gateway without log persistence) omits the health payload.
	logStore      memberLogsStore
	tempTokens    *temptoken.Service
	notifications *extnotify.Service
}

// SetNotificationService wires the external notification service used to queue
// transactional invitation emails. Nil keeps transactional email disabled.
func (h *TeamWorkspaceHandler) SetNotificationService(svc *extnotify.Service) {
	if h != nil {
		h.notifications = svc
	}
}

// SetLogStore wires the log store used for the additive team health overview.
func (h *TeamWorkspaceHandler) SetLogStore(store logstore.LogStore) {
	if store != nil {
		h.logStore = store
	}
}

// SetTempTokenService wires the temp-token service so removing a member can
// revoke any member_self_test token bound to their deactivated team-scoped VKs.
func (h *TeamWorkspaceHandler) SetTempTokenService(svc *temptoken.Service) {
	h.tempTokens = svc
}

type teamWorkspaceAccess struct {
	userID     string
	teamID     string
	role       string
	team       *tables.TableTeam
	membership *tables.TableTeamMember
}

func NewTeamWorkspaceHandler(store configstore.ConfigStore, governanceManager GovernanceManager) *TeamWorkspaceHandler {
	return &TeamWorkspaceHandler{store: store, governanceManager: governanceManager}
}

func (h *TeamWorkspaceHandler) RegisterRoutes(r *router.Router, memberMW ...schemas.BifrostHTTPMiddleware) {
	r.GET("/api/member/teams/{team_id}/overview", lib.ChainMiddlewares(h.overview, memberMW...))
	r.GET("/api/member/teams/{team_id}/members", lib.ChainMiddlewares(h.listMembers, memberMW...))
	r.PUT("/api/member/teams/{team_id}/members/{user_id}", lib.ChainMiddlewares(h.updateMemberRole, memberMW...))
	r.DELETE("/api/member/teams/{team_id}/members/{user_id}", lib.ChainMiddlewares(h.removeMember, memberMW...))
	r.GET("/api/member/teams/{team_id}/invitations", lib.ChainMiddlewares(h.listInvitations, memberMW...))
	r.POST("/api/member/teams/{team_id}/invitations", lib.ChainMiddlewares(h.createInvitation, memberMW...))
	r.POST("/api/member/teams/{team_id}/invitations/batch", lib.ChainMiddlewares(h.batchCreateInvitations, memberMW...))
	r.POST("/api/member/teams/{team_id}/invitations/{inv_id}/resend", lib.ChainMiddlewares(h.resendInvitation, memberMW...))
	r.POST("/api/member/teams/{team_id}/invitations/{inv_id}/revoke", lib.ChainMiddlewares(h.revokeInvitation, memberMW...))
	r.GET("/api/member/teams/{team_id}/key-requests", lib.ChainMiddlewares(h.listKeyRequests, memberMW...))
	r.POST("/api/member/teams/{team_id}/key-requests/{req_id}/approve", lib.ChainMiddlewares(h.approveKeyRequest, memberMW...))
	r.POST("/api/member/teams/{team_id}/key-requests/{req_id}/reject", lib.ChainMiddlewares(h.rejectKeyRequest, memberMW...))
	r.GET("/api/member/teams/{team_id}/model-policies", lib.ChainMiddlewares(h.listModelPolicies, memberMW...))
	r.GET("/api/member/teams/{team_id}/model-policies/{provider}", lib.ChainMiddlewares(h.getModelPolicy, memberMW...))
	r.PUT("/api/member/teams/{team_id}/model-policies/{provider}", lib.ChainMiddlewares(h.upsertModelPolicy, memberMW...))
	r.DELETE("/api/member/teams/{team_id}/model-policies/{provider}", lib.ChainMiddlewares(h.deleteModelPolicy, memberMW...))
	r.GET("/api/member/teams/{team_id}/quotas", lib.ChainMiddlewares(h.listMemberQuotas, memberMW...))
	r.PUT("/api/member/teams/{team_id}/quotas/{user_id}", lib.ChainMiddlewares(h.upsertMemberQuota, memberMW...))
	r.DELETE("/api/member/teams/{team_id}/quotas/{user_id}", lib.ChainMiddlewares(h.deleteMemberQuota, memberMW...))
	// P4a read-only team billing + monthly statement endpoints (owner/admin).
	h.registerTeamBillingRoutes(r, memberMW...)
	// P4b1 team alert center (events read/ack/silence + read-only rules).
	h.registerTeamAlertRoutes(r, memberMW...)
	// P5b team read-only audit log view (owner/admin, forced team scope).
	h.registerTeamAuditRoutes(r, memberMW...)
}

func teamIDFromWorkspaceCtx(ctx *fasthttp.RequestCtx) string {
	raw := valueFromUserValue(ctx.UserValue("team_id"))
	if raw == "" {
		return ""
	}
	if unescaped, err := url.PathUnescape(raw); err == nil {
		raw = unescaped
	}
	return strings.TrimSpace(raw)
}

// resolveTeamWorkspaceAccess performs the D1/D2 membership gate and writes the
// appropriate error response (401/404/500) on failure.
func (h *TeamWorkspaceHandler) resolveTeamWorkspaceAccess(ctx *fasthttp.RequestCtx) (*teamWorkspaceAccess, bool) {
	return resolveTeamWorkspaceAccessFor(ctx, h.store)
}

// resolveTeamWorkspaceAccessFor is the shared D1/D2 team scope gate used by the
// team workspace and member team logs handlers. Caller identity comes only from
// the member session; non-member/cross-team/unknown team all fold to 404.
func resolveTeamWorkspaceAccessFor(ctx *fasthttp.RequestCtx, store configstore.ConfigStore) (*teamWorkspaceAccess, bool) {
	userID, _ := ctx.UserValue(schemas.BifrostContextKeyMemberUserID).(string)
	userID = strings.TrimSpace(userID)
	if userID == "" {
		SendError(ctx, fasthttp.StatusUnauthorized, "Unauthorized")
		return nil, false
	}
	if store == nil {
		SendError(ctx, fasthttp.StatusServiceUnavailable, "Config store unavailable")
		return nil, false
	}
	teamID := teamIDFromWorkspaceCtx(ctx)
	if teamID == "" {
		SendError(ctx, fasthttp.StatusNotFound, "Team not found")
		return nil, false
	}
	team, err := store.GetTeam(ctx, teamID)
	if err != nil {
		if errors.Is(err, configstore.ErrNotFound) {
			SendError(ctx, fasthttp.StatusNotFound, "Team not found")
			return nil, false
		}
		SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to load team: %v", err))
		return nil, false
	}
	membership, err := store.GetTeamMembership(ctx, teamID, userID)
	if err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to load team membership: %v", err))
		return nil, false
	}
	if membership == nil || membership.Status != tables.TeamMemberStatusActive {
		// Fold missing membership, non-active rows, and cross-team callers into
		// the same 404 as an unknown team so the route cannot probe topology.
		SendError(ctx, fasthttp.StatusNotFound, "Team not found")
		return nil, false
	}
	return &teamWorkspaceAccess{
		userID:     userID,
		teamID:     teamID,
		role:       membership.RoleInTeam,
		team:       team,
		membership: membership,
	}, true
}

func requireTeamManager(ctx *fasthttp.RequestCtx, access *teamWorkspaceAccess) bool {
	if access == nil {
		SendError(ctx, fasthttp.StatusNotFound, "Team not found")
		return false
	}
	if access.role != tables.TeamMemberRoleOwner && access.role != tables.TeamMemberRoleAdmin {
		SendError(ctx, fasthttp.StatusForbidden, "Forbidden: team owner or admin role required")
		return false
	}
	return true
}

func (h *TeamWorkspaceHandler) overview(ctx *fasthttp.RequestCtx) {
	access, ok := h.resolveTeamWorkspaceAccess(ctx)
	if !ok {
		return
	}
	if !requireTeamManager(ctx, access) {
		return
	}
	team := access.team
	members, err := h.store.ListTeamMembers(ctx, access.teamID)
	if err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to list team members: %v", err))
		return
	}
	activeCount, invitedCount := 0, 0
	for _, m := range members {
		switch m.Status {
		case tables.TeamMemberStatusActive:
			activeCount++
		case tables.TeamMemberStatusInvited:
			invitedCount++
		}
	}

	budgets := make([]map[string]any, 0, len(team.Budgets))
	for i := range team.Budgets {
		b := team.Budgets[i]
		budgets = append(budgets, map[string]any{
			"id":             b.ID,
			"max_limit":      b.MaxLimit,
			"current_usage":  b.CurrentUsage,
			"reset_duration": b.ResetDuration,
			"last_reset":     b.LastReset.UTC().Format(time.RFC3339),
			"effective_max":  b.EffectiveMaxLimit(),
		})
	}

	policies, err := h.store.ListTeamModelPolicies(ctx, access.teamID)
	if err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to list team model policies: %v", err))
		return
	}
	policyRows := make([]teamModelPolicyPayload, 0, len(policies))
	restrictedProviders := 0
	for i := range policies {
		policyRows = append(policyRows, teamModelPolicyToPayload(&policies[i]))
		if !policies[i].IsUnrestricted() {
			restrictedProviders++
		}
	}

	now := time.Now().UTC()
	teamVKs, _, err := h.store.GetVirtualKeysPaginated(ctx, configstore.VirtualKeyQueryParams{TeamID: access.teamID, Limit: 1000})
	if err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to list team shared keys: %v", err))
		return
	}
	sharedKeys := make([]map[string]any, 0, len(teamVKs))
	for i := range teamVKs {
		vk := &teamVKs[i]
		active := vk.IsActiveValue()
		status := "active"
		if !active {
			status = "disabled"
		} else if vk.IsExpiredAt(now) {
			status = "expired"
		}
		// Safe view only — never provider_configs/keys/value/config_hash.
		sharedKeys = append(sharedKeys, map[string]any{
			"id":         vk.ID,
			"name":       vk.Name,
			"is_active":  active,
			"status":     status,
			"expires_at": timeOrNil(vk.ExpiresAt),
		})
	}

	// Lightweight key-governance summary (P5b): team-scoped member VKs
	// (scope_team_id) plus team-owned template VKs whose expires_at is within
	// the next 7 days or already in the past. Safe fields only — never
	// provider_configs/keys/value/config_hash. Best-effort: a query failure
	// degrades to an empty list instead of failing the overview.
	expiringRefs := make([]map[string]any, 0)
	expiryWindow := now.Add(7 * 24 * time.Hour)
	seenExpiring := make(map[string]struct{})
	considerExpiring := func(list []tables.TableVirtualKey, ownerType string) {
		for i := range list {
			vk := &list[i]
			if _, ok := seenExpiring[vk.ID]; ok {
				continue
			}
			if vk.ExpiresAt == nil {
				continue
			}
			exp := vk.ExpiresAt.UTC()
			expired := !exp.After(now)
			expiringSoon := !expired && !exp.After(expiryWindow)
			if !expired && !expiringSoon {
				continue
			}
			status := "expiring_soon"
			if !vk.IsActiveValue() {
				status = "disabled"
			} else if expired || vk.IsExpiredAt(now) {
				status = "expired"
			}
			seenExpiring[vk.ID] = struct{}{}
			expiringRefs = append(expiringRefs, map[string]any{
				"id":         vk.ID,
				"name":       vk.Name,
				"owner_type": ownerType,
				"status":     status,
				"expires_at": exp.UTC().Format(time.RFC3339),
			})
		}
	}
	considerExpiring(teamVKs, "team")
	if scopedVKs, _, serr := h.store.GetVirtualKeysPaginated(ctx, configstore.VirtualKeyQueryParams{ScopeTeamID: access.teamID, Limit: 1000, Export: true}); serr != nil {
		if logger != nil {
			logger.Warn("team overview expiring keys: failed to list scope_team_id virtual keys for team %s: %v", access.teamID, serr)
		}
	} else {
		considerExpiring(scopedVKs, "member")
	}
	// Deterministic ordering: soonest expiry first, then id.
	sort.Slice(expiringRefs, func(i, j int) bool {
		ei, _ := expiringRefs[i]["expires_at"].(string)
		ej, _ := expiringRefs[j]["expires_at"].(string)
		if ei != ej {
			return ei < ej
		}
		idI, _ := expiringRefs[i]["id"].(string)
		idJ, _ := expiringRefs[j]["id"].(string)
		return idI < idJ
	})

	profileView := map[string]any{
		"team_id":           access.teamID,
		"mode":              tables.TeamPricingModeStandard,
		"margin_multiplier": 1.0,
		"configured":        false,
	}
	if profile, perr := h.store.GetTeamPricingProfile(ctx, access.teamID); perr == nil && profile != nil {
		profileView = map[string]any{
			"team_id":           profile.TeamID,
			"mode":              profile.Mode,
			"margin_multiplier": profile.MarginMultiplier,
			"configured":        true,
		}
	} else if perr != nil && !errors.Is(perr, configstore.ErrNotFound) {
		SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to load team pricing profile: %v", perr))
		return
	}

	// Onboarding pipeline aggregate (J3): safe counts only (never tokens,
	// links, emails or provider metadata). Query failures degrade to zero
	// counts with a warning so the overview keeps rendering.
	const teamOnboardingExpiringWindow = 48 * time.Hour
	pendingInvitations, expiringSoonInvitations, expiredInvitations, invCountErr := h.store.GetTeamInvitationCounts(
		ctx, access.teamID, now, now.Add(teamOnboardingExpiringWindow))
	if invCountErr != nil {
		if logger != nil {
			logger.Warn("team overview onboarding pipeline: count invitations for team %s failed: %v", access.teamID, invCountErr)
		}
		pendingInvitations, expiringSoonInvitations, expiredInvitations = 0, 0, 0
	}
	var pendingJoinRequests int64
	if _, total, kerr := h.store.ListKeyRequests(ctx, tables.KeyRequestStatusPending, tables.KeyRequestKindJoinTeam, "", access.teamID, 1, 0); kerr != nil {
		if logger != nil {
			logger.Warn("team overview onboarding pipeline: count pending join requests for team %s failed: %v", access.teamID, kerr)
		}
	} else {
		pendingJoinRequests = total
	}
	onboardingPipeline := map[string]any{
		"active_members":            activeCount,
		"pending_invitations":       pendingInvitations,
		"expiring_soon_invitations": expiringSoonInvitations,
		"expiring_window_hours":     int(teamOnboardingExpiringWindow / time.Hour),
		"expired_invitations":       expiredInvitations,
		"pending_join_requests":     pendingJoinRequests,
	}

	description := ""
	if team.ParsedConfig != nil {
		if d, ok := team.ParsedConfig["description"].(string); ok {
			description = d
		}
	}
	overview := map[string]any{
		"id":                  team.ID,
		"name":                team.Name,
		"description":         description,
		"my_role":             access.role,
		"member_count":        activeCount,
		"invited_count":       invitedCount,
		"onboarding_pipeline": onboardingPipeline,
		"budgets":             budgets,
		"rate_limit":          team.RateLimit,
		"model_policies":      policyRows,
		"model_policy_summary": map[string]any{
			"policy_count":              len(policyRows),
			"restricted_provider_count": restrictedProviders,
		},
		"shared_template_virtual_keys":      sharedKeys,
		"expiring_virtual_keys":             expiringRefs,
		"expiring_virtual_keys_window_days": 7,
		"team_pricing_profile":              profileView,
	}
	// Additive health summary (P3): strictly team-scoped aggregates from the
	// existing logstore. Degrades gracefully when logs are unavailable.
	if h.logStore != nil {
		if health, herr := buildTeamLogHealth(ctx, h.logStore, access.teamID, 7, now); herr == nil && health != nil {
			overview["health"] = health
		} else if herr != nil && logger != nil {
			logger.Warn("team overview health: failed to aggregate logs for team %s: %v", access.teamID, herr)
			overview["health"] = map[string]any{"available": false}
		}
	}
	SendJSON(ctx, map[string]any{"overview": overview})
}

func (h *TeamWorkspaceHandler) listMembers(ctx *fasthttp.RequestCtx) {
	access, ok := h.resolveTeamWorkspaceAccess(ctx)
	if !ok {
		return
	}
	if !requireTeamManager(ctx, access) {
		return
	}
	rows, err := h.store.ListTeamMembers(ctx, access.teamID)
	if err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to list team members: %v", err))
		return
	}
	out := make([]map[string]any, 0, len(rows))
	for i := range rows {
		m := rows[i]
		view := teamMemberView(&m)
		if user, uerr := h.store.GetUserByID(ctx, m.UserID); uerr == nil && user != nil {
			view["email"] = user.Email
			view["display_name"] = user.DisplayName
			view["user_status"] = user.Status
		}
		out = append(out, view)
	}
	SendJSON(ctx, map[string]any{"members": out, "total": len(out)})
}

func (h *TeamWorkspaceHandler) updateMemberRole(ctx *fasthttp.RequestCtx) {
	access, ok := h.resolveTeamWorkspaceAccess(ctx)
	if !ok {
		return
	}
	if !requireTeamManager(ctx, access) {
		return
	}
	userID := strings.TrimSpace(valueFromUserValue(ctx.UserValue("user_id")))
	if userID == "" {
		SendError(ctx, fasthttp.StatusNotFound, "Team member not found")
		return
	}
	payload := struct {
		RoleInTeam string `json:"role_in_team"`
	}{}
	if err := json.Unmarshal(ctx.PostBody(), &payload); err != nil {
		SendError(ctx, fasthttp.StatusBadRequest, "Invalid request payload")
		return
	}
	role := strings.TrimSpace(payload.RoleInTeam)
	switch role {
	case tables.TeamMemberRoleOwner, tables.TeamMemberRoleAdmin, tables.TeamMemberRoleMember:
	default:
		SendError(ctx, fasthttp.StatusBadRequest, "role_in_team must be owner, admin or member")
		return
	}
	target, err := h.store.GetTeamMembership(ctx, access.teamID, userID)
	if err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to load team member: %v", err))
		return
	}
	if target == nil || target.Status == tables.TeamMemberStatusRemoved {
		SendError(ctx, fasthttp.StatusNotFound, "Team member not found")
		return
	}
	if access.role == tables.TeamMemberRoleAdmin {
		if target.RoleInTeam == tables.TeamMemberRoleOwner {
			SendError(ctx, fasthttp.StatusForbidden, "Forbidden: team admins cannot modify team owners")
			return
		}
		if role == tables.TeamMemberRoleOwner {
			SendError(ctx, fasthttp.StatusForbidden, "Forbidden: team admins cannot grant the owner role")
			return
		}
	}

	member, oldRole, err := updateTeamMemberRoleRecord(ctx, h.store, access.teamID, userID, role)
	if err != nil {
		switch {
		case errors.Is(err, errTeamManagementTeamNotFound), errors.Is(err, errTeamManagementMemberNotFound):
			SendError(ctx, fasthttp.StatusNotFound, "Team member not found")
		case errors.Is(err, configstore.ErrLastTeamOwner):
			SendError(ctx, fasthttp.StatusConflict, "Cannot demote the last active team owner; promote another member to owner first")
		default:
			SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to update team member role: %v", err))
		}
		return
	}
	if oldRole != role {
		logAudit("team_member.role_change", auditActorMember, access.userID, auditOutcomeOK,
			"team_id", access.teamID, "user_id", userID, "role", role, "previous_role", oldRole)
		persistAuditEvent(ctx, h.store, auditEvent{
			ActorType:  auditActorMember,
			ActorID:    access.userID,
			Action:     "team_member.role_change",
			TargetType: "team_member",
			TargetID:   userID,
			TeamID:     access.teamID,
			Summary:    fmt.Sprintf("changed team member role from %s to %s", oldRole, role),
			Before:     map[string]any{"role_in_team": oldRole},
			After:      map[string]any{"role_in_team": role, "user_id": userID, "team_id": access.teamID},
		})
		notifyTeamRoleChangedBestEffort(ctx, h.store, access.teamID, userID, oldRole, role)
	}
	SendJSON(ctx, map[string]any{"message": "Team member role updated", "member": teamMemberView(member)})
}

func (h *TeamWorkspaceHandler) removeMember(ctx *fasthttp.RequestCtx) {
	access, ok := h.resolveTeamWorkspaceAccess(ctx)
	if !ok {
		return
	}
	if !requireTeamManager(ctx, access) {
		return
	}
	userID := strings.TrimSpace(valueFromUserValue(ctx.UserValue("user_id")))
	if userID == "" {
		SendError(ctx, fasthttp.StatusNotFound, "Team member not found")
		return
	}
	target, err := h.store.GetTeamMembership(ctx, access.teamID, userID)
	if err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to load team member: %v", err))
		return
	}
	if target == nil {
		SendError(ctx, fasthttp.StatusNotFound, "Team member not found")
		return
	}
	if target.Status == tables.TeamMemberStatusRemoved {
		SendJSON(ctx, map[string]any{"message": "Team member was already removed", "disabled_virtual_keys": []string{}})
		return
	}
	if access.role == tables.TeamMemberRoleAdmin {
		if target.RoleInTeam == tables.TeamMemberRoleOwner || target.RoleInTeam == tables.TeamMemberRoleAdmin {
			SendError(ctx, fasthttp.StatusForbidden, "Forbidden: team admins can only remove regular members")
			return
		}
	}
	disabled, alreadyRemoved, err := removeTeamMemberRecord(ctx, h.store, access.teamID, userID)
	if err != nil {
		switch {
		case errors.Is(err, errTeamManagementTeamNotFound), errors.Is(err, errTeamManagementMemberNotFound):
			SendError(ctx, fasthttp.StatusNotFound, "Team member not found")
		case errors.Is(err, configstore.ErrLastTeamOwner):
			SendError(ctx, fasthttp.StatusConflict, "Cannot remove the last active team owner; promote another member to owner first")
		default:
			SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to remove team member: %v", err))
		}
		return
	}
	if alreadyRemoved {
		SendJSON(ctx, map[string]any{"message": "Team member was already removed", "disabled_virtual_keys": []string{}})
		return
	}
	logAudit("team_member.remove", auditActorMember, access.userID, auditOutcomeOK,
		"team_id", access.teamID, "user_id", userID, "disabled_virtual_keys", fmt.Sprintf("%d", len(disabled)))
	persistAuditEvent(ctx, h.store, auditEvent{
		ActorType:  auditActorMember,
		ActorID:    access.userID,
		Action:     "team_member.remove",
		TargetType: "team_member",
		TargetID:   userID,
		TeamID:     access.teamID,
		Summary:    fmt.Sprintf("removed team member and deactivated %d team-scoped virtual key(s)", len(disabled)),
		Before:     map[string]any{"status": tables.TeamMemberStatusActive, "role_in_team": target.RoleInTeam},
		After:      map[string]any{"status": tables.TeamMemberStatusRemoved, "user_id": userID, "team_id": access.teamID, "disabled_virtual_keys": disabled, "count": len(disabled)},
	})
	notifyTeamMemberRemovedBestEffort(ctx, h.store, access.teamID, userID)
	revokeMemberSelfTestTokens(ctx, h.tempTokens, disabled)
	reloadDeactivatedVirtualKeys(ctx, h.governanceManager, disabled, fmt.Sprintf("removing team member %s from team %s", userID, access.teamID))
	// Evict any team member quota (D5) for the removed member from the hot path.
	reloadTeamMemberQuota(ctx, h.governanceManager, access.teamID, userID, "removing team member")
	SendJSON(ctx, map[string]any{"message": "Team member removed", "disabled_virtual_keys": disabled})
}

func (h *TeamWorkspaceHandler) listInvitations(ctx *fasthttp.RequestCtx) {
	access, ok := h.resolveTeamWorkspaceAccess(ctx)
	if !ok {
		return
	}
	if !requireTeamManager(ctx, access) {
		return
	}
	status := string(ctx.QueryArgs().Peek("status"))
	limit := intFromQuery(ctx, "limit", 50)
	offset := intFromQuery(ctx, "offset", 0)
	if limit > 500 {
		limit = 500
	}
	if limit < 1 {
		limit = 50
	}
	if offset < 0 {
		offset = 0
	}
	rows, total, err := h.store.ListInvitations(ctx, access.teamID, status, limit, offset)
	if err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to list invitations: %v", err))
		return
	}
	invPtrs := make([]*tables.TableInvitation, 0, len(rows))
	for i := range rows {
		invPtrs = append(invPtrs, &rows[i])
	}
	deliveries := loadLatestInvitationDeliveryRows(ctx, h.store, invPtrs)
	out := make([]map[string]any, 0, len(rows))
	for i := range rows {
		inv := &rows[i]
		out = append(out, attachInvitationEmailDelivery(invitationView(inv), inv, deliveries[inv.ID], h.notifications))
	}
	SendJSON(ctx, map[string]any{"invitations": out, "total": total, "limit": limit, "offset": offset})
}

func (h *TeamWorkspaceHandler) createInvitation(ctx *fasthttp.RequestCtx) {
	access, ok := h.resolveTeamWorkspaceAccess(ctx)
	if !ok {
		return
	}
	if !requireTeamManager(ctx, access) {
		return
	}
	payload := struct {
		Email      string `json:"email"`
		Role       string `json:"role"`
		TTLSeconds int    `json:"ttl_seconds,omitempty"`
	}{}
	if err := json.Unmarshal(ctx.PostBody(), &payload); err != nil {
		SendError(ctx, fasthttp.StatusBadRequest, "Invalid request payload")
		return
	}
	email, emailErr := normalizeInvitationEmail(payload.Email)
	if emailErr != nil {
		SendError(ctx, fasthttp.StatusBadRequest, "Valid email is required")
		return
	}
	role := payload.Role
	if role == "" {
		role = tables.TeamMemberRoleMember
	}
	switch role {
	case tables.TeamMemberRoleOwner, tables.TeamMemberRoleAdmin, tables.TeamMemberRoleMember:
	default:
		SendError(ctx, fasthttp.StatusBadRequest, "role must be owner, admin or member")
		return
	}
	if access.role == tables.TeamMemberRoleAdmin && role == tables.TeamMemberRoleOwner {
		SendError(ctx, fasthttp.StatusForbidden, "Forbidden: team admins cannot invite team owners")
		return
	}
	ttl := tables.DefaultInvitationTTL
	if payload.TTLSeconds > 0 {
		ttl = time.Duration(payload.TTLSeconds) * time.Second
		if ttl > 30*24*time.Hour {
			ttl = 30 * 24 * time.Hour
		}
	}
	inv, err := createInvitationRecord(ctx, h.store, access.teamID, email, role, access.userID, ttl)
	if err != nil {
		status, msg := invitationCreateErrorResponse(err)
		logAudit("invitation.create", auditActorMember, access.userID, auditOutcomeFail,
			"team_id", access.teamID, "reason", "create_failed")
		SendError(ctx, status, msg)
		return
	}
	logAudit("invitation.create", auditActorMember, access.userID, auditOutcomeOK,
		"team_id", access.teamID, "invitation_id", inv.ID, "role", inv.RoleInTeam)
	persistAuditEvent(ctx, h.store, auditEvent{
		ActorType:  auditActorMember,
		ActorID:    access.userID,
		Action:     "invitation.create",
		TargetType: "invitation",
		TargetID:   inv.ID,
		TeamID:     access.teamID,
		Summary:    fmt.Sprintf("created invitation for %s as %s", inv.Email, inv.RoleInTeam),
		After:      map[string]any{"team_id": access.teamID, "invitation_id": inv.ID, "email": inv.Email, "role_in_team": inv.RoleInTeam, "status": inv.Status, "purpose": inv.Purpose},
	})
	emailStatus := enqueueInvitationEmailBestEffort(ctx, h.notifications, inv)
	notifyInvitationReceivedBestEffort(ctx, h.store, inv)
	invView := attachInvitationEmailStatus(invitationView(inv), inv, emailStatus)
	SendJSONWithStatus(ctx, map[string]any{
		"invitation":     invView,
		"link":           "/invite/" + inv.Token,
		"token":          inv.Token,
		"email_status":   emailStatus.Status,
		"email_delivery": emailDeliveryMapFromStatus(emailStatus),
	}, fasthttp.StatusCreated)
}

// batchCreateInvitations handles POST
// /api/member/teams/{team_id}/invitations/batch. Uses the same D1/D2 gates as
// single create: non-member/cross-team/unknown team fold to 404, plain members
// get 403, and team admins cannot invite owners (per-item 403 failure so other
// valid invitees still succeed).
func (h *TeamWorkspaceHandler) batchCreateInvitations(ctx *fasthttp.RequestCtx) {
	access, ok := h.resolveTeamWorkspaceAccess(ctx)
	if !ok {
		return
	}
	if !requireTeamManager(ctx, access) {
		return
	}
	items, ttl, errMsg := parseBatchInvitationPayload(ctx.PostBody())
	if errMsg != "" {
		SendError(ctx, fasthttp.StatusBadRequest, errMsg)
		return
	}
	var checkRole func(role string) (int, string, string)
	if access.role == tables.TeamMemberRoleAdmin {
		checkRole = func(role string) (int, string, string) {
			if role == tables.TeamMemberRoleOwner {
				return fasthttp.StatusForbidden, "forbidden_role", "Forbidden: team admins cannot invite team owners"
			}
			return 0, "", ""
		}
	}
	out := processInvitationBatch(batchInvitationOptions{
		TeamID:     access.teamID,
		ActorType:  auditActorMember,
		ActorID:    access.userID,
		TTL:        ttl,
		Items:      items,
		CheckRole:  checkRole,
		NotifySvc:  h.notifications,
		Store:      h.store,
		PersistCtx: ctx,
	})
	SendJSON(ctx, out)
}

func (h *TeamWorkspaceHandler) resendInvitation(ctx *fasthttp.RequestCtx) {
	access, ok := h.resolveTeamWorkspaceAccess(ctx)
	if !ok {
		return
	}
	if !requireTeamManager(ctx, access) {
		return
	}
	invID := strings.TrimSpace(valueFromUserValue(ctx.UserValue("inv_id")))
	if invID == "" {
		SendError(ctx, fasthttp.StatusBadRequest, "invitation id is required")
		return
	}
	inv, err := h.store.RotateInvitationToken(ctx, access.teamID, invID, time.Now().UTC())
	if err != nil {
		switch {
		case errors.Is(err, configstore.ErrInvitationNotFound):
			SendError(ctx, fasthttp.StatusNotFound, "Invitation not found")
		case errors.Is(err, configstore.ErrInvitationNotUsable):
			SendError(ctx, fasthttp.StatusConflict, "Only pending invitations can be resent")
		default:
			SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to resend invitation: %v", err))
		}
		return
	}
	logAudit("invitation.resend", auditActorMember, access.userID, auditOutcomeOK,
		"team_id", access.teamID, "invitation_id", inv.ID)
	persistAuditEvent(ctx, h.store, auditEvent{
		ActorType:  auditActorMember,
		ActorID:    access.userID,
		Action:     "invitation.resend",
		TargetType: "invitation",
		TargetID:   inv.ID,
		TeamID:     access.teamID,
		Summary:    fmt.Sprintf("resent invitation for %s", inv.Email),
		After:      map[string]any{"team_id": access.teamID, "invitation_id": inv.ID, "role_in_team": inv.RoleInTeam, "status": inv.Status, "purpose": inv.Purpose},
	})
	emailStatus := enqueueInvitationEmailBestEffort(ctx, h.notifications, inv)
	notifyInvitationReceivedBestEffort(ctx, h.store, inv)
	SendJSON(ctx, map[string]any{
		"token":          inv.Token,
		"link":           "/invite/" + inv.Token,
		"expires_at":     inv.ExpiresAt.UTC().Format(time.RFC3339),
		"email_status":   emailStatus.Status,
		"email_delivery": emailDeliveryMapFromStatus(emailStatus),
	})
}

func (h *TeamWorkspaceHandler) revokeInvitation(ctx *fasthttp.RequestCtx) {
	access, ok := h.resolveTeamWorkspaceAccess(ctx)
	if !ok {
		return
	}
	if !requireTeamManager(ctx, access) {
		return
	}
	invID := strings.TrimSpace(valueFromUserValue(ctx.UserValue("inv_id")))
	if invID == "" {
		SendError(ctx, fasthttp.StatusBadRequest, "invitation id is required")
		return
	}
	inv, err := revokeInvitationRecord(ctx, h.store, access.teamID, invID, true)
	if err != nil {
		switch {
		case errors.Is(err, errTeamManagementInvitationNotFound):
			SendError(ctx, fasthttp.StatusNotFound, "Invitation not found")
		case errors.Is(err, errTeamManagementInvitationNotReady):
			SendError(ctx, fasthttp.StatusConflict, "Only pending invitations can be revoked")
		default:
			SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to revoke invitation: %v", err))
		}
		return
	}
	logAudit("invitation.revoke", auditActorMember, access.userID, auditOutcomeOK,
		"team_id", access.teamID, "invitation_id", inv.ID)
	persistAuditEvent(ctx, h.store, auditEvent{
		ActorType:  auditActorMember,
		ActorID:    access.userID,
		Action:     "invitation.revoke",
		TargetType: "invitation",
		TargetID:   inv.ID,
		TeamID:     access.teamID,
		Summary:    fmt.Sprintf("revoked invitation for %s", inv.Email),
		Before:     map[string]any{"status": tables.InvitationStatusPending},
		After:      map[string]any{"status": inv.Status, "role_in_team": inv.RoleInTeam, "invitation_id": inv.ID, "team_id": access.teamID, "purpose": inv.Purpose},
	})
	deliveries := loadLatestInvitationDeliveryRows(ctx, h.store, []*tables.TableInvitation{inv})
	SendJSON(ctx, map[string]any{"invitation": attachInvitationEmailDelivery(invitationView(inv), inv, deliveries[inv.ID], h.notifications)})
}

func (h *TeamWorkspaceHandler) listKeyRequests(ctx *fasthttp.RequestCtx) {
	access, ok := h.resolveTeamWorkspaceAccess(ctx)
	if !ok {
		return
	}
	if !requireTeamManager(ctx, access) {
		return
	}
	status := string(ctx.QueryArgs().Peek("status"))
	kind, kindOK := parseKeyRequestKindFilter(ctx)
	if !kindOK {
		SendError(ctx, fasthttp.StatusBadRequest, "kind must be join_team, extend_quota, or add_vk")
		return
	}
	limit := intFromQuery(ctx, "limit", 50)
	offset := intFromQuery(ctx, "offset", 0)
	if limit > 200 {
		limit = 200
	}
	if limit < 1 {
		limit = 50
	}
	if offset < 0 {
		offset = 0
	}
	rows, total, err := h.store.ListKeyRequests(ctx, status, kind, "", access.teamID, limit, offset)
	if err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to list key requests: %v", err))
		return
	}
	kr := &KeyRequestHandler{store: h.store, governanceManager: h.governanceManager}
	teamNames := kr.resolveTeamNames(ctx, rows)
	vkNames := kr.resolveVirtualKeyNames(ctx, rows)
	out := make([]map[string]any, 0, len(rows))
	for i := range rows {
		view := keyRequestView(&rows[i], teamNames[rows[i].TeamID], virtualKeyNameOf(&rows[i], vkNames))
		if user, uerr := h.store.GetUserByID(ctx, rows[i].UserID); uerr == nil && user != nil {
			view["requester_email"] = user.Email
			view["requester_display_name"] = user.DisplayName
		}
		out = append(out, view)
	}
	SendJSON(ctx, map[string]any{"key_requests": out, "total": total, "limit": limit, "offset": offset})
}

func (h *TeamWorkspaceHandler) approveKeyRequest(ctx *fasthttp.RequestCtx) {
	access, ok := h.resolveTeamWorkspaceAccess(ctx)
	if !ok {
		return
	}
	if !requireTeamManager(ctx, access) {
		return
	}
	reqID := strings.TrimSpace(valueFromUserValue(ctx.UserValue("req_id")))
	if reqID == "" {
		SendError(ctx, fasthttp.StatusBadRequest, "request id is required")
		return
	}
	req, err := h.store.GetKeyRequestByID(ctx, reqID)
	if err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to load key request: %v", err))
		return
	}
	if req == nil || req.TeamID != access.teamID {
		SendError(ctx, fasthttp.StatusNotFound, "Key request not found")
		return
	}
	if req.Kind == tables.KeyRequestKindExtendQuota {
		SendError(ctx, fasthttp.StatusForbidden, "Forbidden: extend_quota requests affect a member's cross-team quota and can only be decided by platform administrators")
		return
	}
	payload := keyRequestApprovePayload{}
	if len(ctx.PostBody()) > 0 {
		if err := json.Unmarshal(ctx.PostBody(), &payload); err != nil {
			SendError(ctx, fasthttp.StatusBadRequest, "Invalid request payload")
			return
		}
	}
	memberQuotaApplied, status, errMsg := applyKeyRequestApproval(ctx, h.store, h.governanceManager, req, access.userID, payload)
	if status != 0 {
		SendError(ctx, status, errMsg)
		return
	}
	logAudit("key_request.approve", auditActorMember, access.userID, auditOutcomeOK,
		"team_id", access.teamID, "key_request_id", req.ID, "kind", req.Kind)
	persistAuditEvent(ctx, h.store, auditEvent{
		ActorType:  auditActorMember,
		ActorID:    access.userID,
		Action:     "key_request.approve",
		TargetType: "key_request",
		TargetID:   req.ID,
		TeamID:     access.teamID,
		Summary:    fmt.Sprintf("approved %s request for user %s", req.Kind, req.UserID),
		Before:     map[string]any{"status": tables.KeyRequestStatusPending},
		After:      map[string]any{"status": req.Status, "kind": req.Kind, "user_id": req.UserID, "team_id": access.teamID, "key_request_id": req.ID, "decision_note": payload.DecisionNote, "virtual_key_id": payload.VirtualKeyID},
	})
	notifyKeyRequestDecisionBestEffort(ctx, h.store, req, true, memberQuotaApplied)
	kr := &KeyRequestHandler{store: h.store, governanceManager: h.governanceManager}
	SendJSON(ctx, map[string]any{
		"key_request":          kr.viewForRequest(ctx, req),
		"message":              "Key request approved",
		"member_quota_applied": memberQuotaApplied,
	})
}

func (h *TeamWorkspaceHandler) rejectKeyRequest(ctx *fasthttp.RequestCtx) {
	access, ok := h.resolveTeamWorkspaceAccess(ctx)
	if !ok {
		return
	}
	if !requireTeamManager(ctx, access) {
		return
	}
	reqID := strings.TrimSpace(valueFromUserValue(ctx.UserValue("req_id")))
	if reqID == "" {
		SendError(ctx, fasthttp.StatusBadRequest, "request id is required")
		return
	}
	req, err := h.store.GetKeyRequestByID(ctx, reqID)
	if err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to load key request: %v", err))
		return
	}
	if req == nil || req.TeamID != access.teamID {
		SendError(ctx, fasthttp.StatusNotFound, "Key request not found")
		return
	}
	if req.Kind == tables.KeyRequestKindExtendQuota {
		SendError(ctx, fasthttp.StatusForbidden, "Forbidden: extend_quota requests affect a member's cross-team quota and can only be decided by platform administrators")
		return
	}
	payload := struct {
		DecisionNote string `json:"decision_note"`
	}{}
	if len(ctx.PostBody()) > 0 {
		if err := json.Unmarshal(ctx.PostBody(), &payload); err != nil {
			SendError(ctx, fasthttp.StatusBadRequest, "Invalid request payload")
			return
		}
	}
	reason := strings.TrimSpace(payload.DecisionNote)
	if reason == "" {
		SendError(ctx, fasthttp.StatusBadRequest, "decision_note is required for rejection")
		return
	}
	if req.IsTerminal() {
		SendError(ctx, fasthttp.StatusConflict, "Key request already decided")
		return
	}
	if err := rejectKeyRequestRecord(ctx, h.store, req, access.userID, reason); err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to update key request: %v", err))
		return
	}
	logAudit("key_request.reject", auditActorMember, access.userID, auditOutcomeOK,
		"team_id", access.teamID, "key_request_id", req.ID, "kind", req.Kind)
	persistAuditEvent(ctx, h.store, auditEvent{
		ActorType:  auditActorMember,
		ActorID:    access.userID,
		Action:     "key_request.reject",
		TargetType: "key_request",
		TargetID:   req.ID,
		TeamID:     access.teamID,
		Summary:    fmt.Sprintf("rejected %s request for user %s", req.Kind, req.UserID),
		Before:     map[string]any{"status": tables.KeyRequestStatusPending},
		After:      map[string]any{"status": req.Status, "kind": req.Kind, "user_id": req.UserID, "team_id": access.teamID, "key_request_id": req.ID, "decision_note": reason},
	})
	notifyKeyRequestDecisionBestEffort(ctx, h.store, req, false, false)
	kr := &KeyRequestHandler{store: h.store, governanceManager: h.governanceManager}
	SendJSON(ctx, map[string]any{
		"key_request": kr.viewForRequest(ctx, req),
		"message":     "Key request rejected",
	})
}

func (h *TeamWorkspaceHandler) modelPolicyHandler() *TeamModelPoliciesHandler {
	return &TeamModelPoliciesHandler{configStore: h.store}
}

func (h *TeamWorkspaceHandler) listModelPolicies(ctx *fasthttp.RequestCtx) {
	access, ok := h.resolveTeamWorkspaceAccess(ctx)
	if !ok {
		return
	}
	if !requireTeamManager(ctx, access) {
		return
	}
	h.modelPolicyHandler().ListTeamModelPolicies(ctx)
}

func (h *TeamWorkspaceHandler) getModelPolicy(ctx *fasthttp.RequestCtx) {
	access, ok := h.resolveTeamWorkspaceAccess(ctx)
	if !ok {
		return
	}
	if !requireTeamManager(ctx, access) {
		return
	}
	h.modelPolicyHandler().GetTeamModelPolicy(ctx)
}

func (h *TeamWorkspaceHandler) upsertModelPolicy(ctx *fasthttp.RequestCtx) {
	access, ok := h.resolveTeamWorkspaceAccess(ctx)
	if !ok {
		return
	}
	if !requireTeamManager(ctx, access) {
		return
	}
	h.modelPolicyHandler().UpsertTeamModelPolicy(ctx)
}

func (h *TeamWorkspaceHandler) deleteModelPolicy(ctx *fasthttp.RequestCtx) {
	access, ok := h.resolveTeamWorkspaceAccess(ctx)
	if !ok {
		return
	}
	if !requireTeamManager(ctx, access) {
		return
	}
	h.modelPolicyHandler().DeleteTeamModelPolicy(ctx)
}

// teamMemberQuotaView renders one team member quota row for the team
// workspace. It joins safe user display fields (email/display_name) and the
// membership status, and never exposes provider key or credential metadata.
func (h *TeamWorkspaceHandler) teamMemberQuotaView(ctx *fasthttp.RequestCtx, q *tables.TableTeamMemberQuota) map[string]any {
	if q == nil {
		return nil
	}
	view := map[string]any{
		"id":                 q.ID,
		"team_id":            q.TeamID,
		"user_id":            q.UserID,
		"max_limit":          q.MaxLimit,
		"current_usage":      q.CurrentUsage,
		"reset_duration":     q.ResetDuration,
		"last_reset":         q.LastReset.UTC().Format(time.RFC3339),
		"created_by_user_id": q.CreatedByUserID,
		"created_at":         q.CreatedAt.UTC().Format(time.RFC3339),
		"updated_at":         q.UpdatedAt.UTC().Format(time.RFC3339),
	}
	if user, err := h.store.GetUserByID(ctx, q.UserID); err == nil && user != nil {
		view["email"] = user.Email
		view["display_name"] = user.DisplayName
	}
	if member, err := h.store.GetTeamMembership(ctx, q.TeamID, q.UserID); err == nil && member != nil {
		view["member_status"] = member.Status
	} else {
		view["member_status"] = "unknown"
	}
	return view
}

func (h *TeamWorkspaceHandler) listMemberQuotas(ctx *fasthttp.RequestCtx) {
	access, ok := h.resolveTeamWorkspaceAccess(ctx)
	if !ok {
		return
	}
	if !requireTeamManager(ctx, access) {
		return
	}
	rows, err := h.store.ListTeamMemberQuotasByTeam(ctx, access.teamID)
	if err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to list team member quotas: %v", err))
		return
	}
	out := make([]map[string]any, 0, len(rows))
	for i := range rows {
		out = append(out, h.teamMemberQuotaView(ctx, &rows[i]))
	}
	SendJSON(ctx, map[string]any{"quotas": out, "total": len(out)})
}

func (h *TeamWorkspaceHandler) upsertMemberQuota(ctx *fasthttp.RequestCtx) {
	access, ok := h.resolveTeamWorkspaceAccess(ctx)
	if !ok {
		return
	}
	if !requireTeamManager(ctx, access) {
		return
	}
	userID := strings.TrimSpace(valueFromUserValue(ctx.UserValue("user_id")))
	if userID == "" {
		SendError(ctx, fasthttp.StatusNotFound, "Team member not found")
		return
	}
	payload := struct {
		MaxLimit      *float64 `json:"max_limit"`
		ResetDuration string   `json:"reset_duration"`
	}{}
	if err := json.Unmarshal(ctx.PostBody(), &payload); err != nil {
		SendError(ctx, fasthttp.StatusBadRequest, "Invalid request payload")
		return
	}
	if payload.MaxLimit == nil {
		SendError(ctx, fasthttp.StatusBadRequest, "max_limit is required")
		return
	}
	resetDuration := strings.TrimSpace(payload.ResetDuration)
	probe := tables.TableBudget{MaxLimit: *payload.MaxLimit, ResetDuration: resetDuration}
	if err := validateBudget(&probe); err != nil {
		SendError(ctx, fasthttp.StatusBadRequest, fmt.Sprintf("Invalid team member quota: %v", err))
		return
	}
	target, err := h.store.GetTeamMembership(ctx, access.teamID, userID)
	if err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to load team member: %v", err))
		return
	}
	if target == nil || target.Status != tables.TeamMemberStatusActive {
		// Fold missing/non-active target into the same 404 as other member routes.
		SendError(ctx, fasthttp.StatusNotFound, "Team member not found")
		return
	}
	before, err := h.store.GetTeamMemberQuota(ctx, access.teamID, userID)
	if err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to load team member quota: %v", err))
		return
	}
	now := time.Now().UTC()
	creator := access.userID
	desired := &tables.TableTeamMemberQuota{
		ID:              uuid.NewString(),
		TeamID:          access.teamID,
		UserID:          userID,
		MaxLimit:        *payload.MaxLimit,
		ResetDuration:   resetDuration,
		LastReset:       now,
		CreatedByUserID: &creator,
		CreatedAt:       now,
		UpdatedAt:       now,
	}
	upserted, err := h.store.UpsertTeamMemberQuotaConfig(ctx, desired)
	if err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to save team member quota: %v", err))
		return
	}
	reloadTeamMemberQuota(ctx, h.governanceManager, access.teamID, userID, "upserting team member quota")

	beforeView := map[string]any{"status": "absent"}
	if before != nil {
		beforeView = map[string]any{
			"max_limit":      before.MaxLimit,
			"reset_duration": before.ResetDuration,
			"quota_id":       before.ID,
		}
	}
	afterView := map[string]any{
		"user_id":        userID,
		"team_id":        access.teamID,
		"quota_id":       upserted.ID,
		"max_limit":      upserted.MaxLimit,
		"reset_duration": upserted.ResetDuration,
		"status":         "active",
	}
	logAudit("team_member_quota.upsert", auditActorMember, access.userID, auditOutcomeOK,
		"team_id", access.teamID, "user_id", userID, "max_limit", fmt.Sprintf("%.2f", upserted.MaxLimit), "reset_duration", upserted.ResetDuration)
	persistAuditEvent(ctx, h.store, auditEvent{
		ActorType:  auditActorMember,
		ActorID:    access.userID,
		Action:     "team_member_quota.upsert",
		TargetType: "team_member_quota",
		TargetID:   userID,
		TeamID:     access.teamID,
		Summary:    fmt.Sprintf("set team member quota for user %s (%s / %s)", userID, formatUSDAmountAudit(upserted.MaxLimit), upserted.ResetDuration),
		Before:     beforeView,
		After:      afterView,
	})
	notifyTeamMemberQuotaUpdatedBestEffort(ctx, h.store, access.teamID, userID, upserted.ID)
	SendJSON(ctx, map[string]any{
		"message": "Team member quota updated",
		"quota":   h.teamMemberQuotaView(ctx, upserted),
	})
}

func formatUSDAmountAudit(limit float64) string {
	return fmt.Sprintf("$%.2f", limit)
}

func (h *TeamWorkspaceHandler) deleteMemberQuota(ctx *fasthttp.RequestCtx) {
	access, ok := h.resolveTeamWorkspaceAccess(ctx)
	if !ok {
		return
	}
	if !requireTeamManager(ctx, access) {
		return
	}
	userID := strings.TrimSpace(valueFromUserValue(ctx.UserValue("user_id")))
	if userID == "" {
		SendError(ctx, fasthttp.StatusNotFound, "Team member quota not found")
		return
	}
	before, err := h.store.GetTeamMemberQuota(ctx, access.teamID, userID)
	if err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to load team member quota: %v", err))
		return
	}
	if before == nil {
		SendError(ctx, fasthttp.StatusNotFound, "Team member quota not found")
		return
	}
	if err := h.store.DeleteTeamMemberQuota(ctx, access.teamID, userID); err != nil {
		if errors.Is(err, configstore.ErrNotFound) {
			SendError(ctx, fasthttp.StatusNotFound, "Team member quota not found")
			return
		}
		SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to delete team member quota: %v", err))
		return
	}
	reloadTeamMemberQuota(ctx, h.governanceManager, access.teamID, userID, "deleting team member quota")
	beforeView := map[string]any{
		"max_limit":      before.MaxLimit,
		"reset_duration": before.ResetDuration,
		"quota_id":       before.ID,
	}
	afterView := map[string]any{
		"user_id":  userID,
		"team_id":  access.teamID,
		"quota_id": before.ID,
		"status":   "deleted",
	}
	logAudit("team_member_quota.delete", auditActorMember, access.userID, auditOutcomeOK,
		"team_id", access.teamID, "user_id", userID)
	persistAuditEvent(ctx, h.store, auditEvent{
		ActorType:  auditActorMember,
		ActorID:    access.userID,
		Action:     "team_member_quota.delete",
		TargetType: "team_member_quota",
		TargetID:   userID,
		TeamID:     access.teamID,
		Summary:    fmt.Sprintf("deleted team member quota for user %s", userID),
		Before:     beforeView,
		After:      afterView,
	})
	notifyTeamMemberQuotaDeletedBestEffort(ctx, h.store, access.teamID, userID, before.ID)
	SendJSON(ctx, map[string]any{"message": "Team member quota deleted"})
}
