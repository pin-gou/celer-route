package handlers

import (
	"context"
	"errors"
	"fmt"

	"github.com/fasthttp/router"
	"github.com/pin-gou/celer-route/core/schemas"
	"github.com/pin-gou/celer-route/framework/configstore"
	"github.com/pin-gou/celer-route/framework/configstore/tables"
	"github.com/pin-gou/celer-route/framework/temptoken"
	"github.com/pin-gou/celer-route/transports/celer-route-http/lib"
	"github.com/valyala/fasthttp"
	"gorm.io/gorm"
)

// MemberTeamsHandler exposes member-scoped team self-service endpoints:
//
//   - GET /api/member/teams — teams the caller may still request to join
//     (anything where the caller is not already an active member), exposing
//     only {id, name} so the member never sees admin-only team fields.
//   - DELETE /api/member/teams/{team_id} — the member leaves a team they
//     currently belong to. Mirrors the admin removeTeamMember flow: soft
//     delete the membership status and deactivate their team-scoped VKs in
//     one transaction, then reload those VKs into the in-memory governance
//     snapshot.
//
// Every endpoint sits behind MemberAuthMiddleware and takes the caller's
// user id exclusively from BifrostContextKeyMemberUserID.
type MemberTeamsHandler struct {
	store             configstore.ConfigStore
	governanceManager GovernanceManager
	tempTokens        *temptoken.Service
}

// SetTempTokenService wires the temp-token service so leaving a team revokes
// any member_self_test token bound to the VKs deactivated by the leave.
func (h *MemberTeamsHandler) SetTempTokenService(svc *temptoken.Service) {
	h.tempTokens = svc
}

// NewMemberTeamsHandler builds the handler. store must be non-nil;
// governanceManager may be nil when the governance plugin is absent (the DB
// flags still apply on the next load).
func NewMemberTeamsHandler(store configstore.ConfigStore, governanceManager GovernanceManager) *MemberTeamsHandler {
	return &MemberTeamsHandler{store: store, governanceManager: governanceManager}
}

// RegisterRoutes wires the member team endpoints behind memberMW only.
func (h *MemberTeamsHandler) RegisterRoutes(r *router.Router, memberMW ...schemas.BifrostHTTPMiddleware) {
	r.GET("/api/member/teams", lib.ChainMiddlewares(h.listJoinableTeams, memberMW...))
	r.DELETE("/api/member/teams/{team_id}", lib.ChainMiddlewares(h.leaveTeam, memberMW...))
}

// resolveTeamNamesByIDs resolves display names for the given team ids, one
// GetTeam per distinct id. Lookup failures degrade to an empty name rather
// than failing the caller — a missing/deleted team must not hide a member's
// memberships or virtual keys. Only id + name are fetched; no provider
// credentials are touched.
func resolveTeamNamesByIDs(ctx context.Context, store configstore.ConfigStore, teamIDs []string) map[string]string {
	names := make(map[string]string, len(teamIDs))
	for _, id := range teamIDs {
		if id == "" {
			continue
		}
		if _, ok := names[id]; ok {
			continue
		}
		team, err := store.GetTeam(ctx, id)
		if err != nil || team == nil {
			continue
		}
		names[id] = team.Name
	}
	return names
}

// listJoinableTeams handles GET /api/member/teams. A team is joinable only
// when the caller has no membership row or has a "removed" row (previously
// left or removed, eligible to apply again). Active members are already in the
// team, and "invited" rows are excluded because a join_team request against a
// pending invitation 409s — the member should accept the invitation instead.
// Only id and name are exposed.
func (h *MemberTeamsHandler) listJoinableTeams(ctx *fasthttp.RequestCtx) {
	userID, ok := ctx.UserValue(schemas.BifrostContextKeyMemberUserID).(string)
	if !ok || userID == "" {
		SendError(ctx, fasthttp.StatusUnauthorized, "Unauthorized")
		return
	}

	memberships, err := h.store.GetUserTeamMemberships(ctx, userID)
	if err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to load team memberships: %v", err))
		return
	}
	excluded := make(map[string]struct{}, len(memberships))
	for i := range memberships {
		if memberships[i].Status != tables.TeamMemberStatusRemoved {
			excluded[memberships[i].TeamID] = struct{}{}
		}
	}

	teams, err := h.store.GetTeams(ctx, "")
	if err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to list teams: %v", err))
		return
	}
	out := make([]map[string]any, 0, len(teams))
	for i := range teams {
		if _, skip := excluded[teams[i].ID]; skip {
			continue
		}
		out = append(out, map[string]any{
			"id":   teams[i].ID,
			"name": teams[i].Name,
		})
	}
	SendJSON(ctx, map[string]any{"teams": out})
}

// leaveTeam handles DELETE /api/member/teams/{team_id}. The caller is
// always taken from the member session; the path only names the team.
//
// Error mapping:
//   - missing session → 401
//   - unknown team → 404
//   - no membership row → 404
//   - membership is not active (invited / removed) → 409
//   - active owner is the last active owner → 409 (same guard/message as the
//     admin removeTeamMember path, so a team cannot be left ownerless)
//
// On success the membership row is soft-deleted (status='removed') and every
// VK owned by the caller and scoped to this team is deactivated in the same
// transaction. After commit each disabled VK is reloaded through the
// governance manager so the in-memory snapshot stops accepting it immediately.
func (h *MemberTeamsHandler) leaveTeam(ctx *fasthttp.RequestCtx) {
	userID, ok := ctx.UserValue(schemas.BifrostContextKeyMemberUserID).(string)
	if !ok || userID == "" {
		SendError(ctx, fasthttp.StatusUnauthorized, "Unauthorized")
		return
	}
	teamID, _ := ctx.UserValue("team_id").(string)
	if teamID == "" {
		SendError(ctx, fasthttp.StatusBadRequest, "team_id is required")
		return
	}

	if _, err := h.store.GetTeam(ctx, teamID); err != nil {
		if errors.Is(err, configstore.ErrNotFound) {
			SendError(ctx, fasthttp.StatusNotFound, "Team not found")
			return
		}
		SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to load team: %v", err))
		return
	}

	member, err := h.store.GetTeamMembership(ctx, teamID, userID)
	if err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to load team member: %v", err))
		return
	}
	if member == nil {
		SendError(ctx, fasthttp.StatusNotFound, "Team member not found")
		return
	}
	if member.Status != tables.TeamMemberStatusActive {
		SendError(ctx, fasthttp.StatusConflict, fmt.Sprintf("not an active member of this team (status=%s)", member.Status))
		return
	}

	var disabled []string
	err = h.store.ExecuteTransaction(ctx, func(tx *gorm.DB) error {
		// The last active owner cannot self-leave: removing them would leave
		// the team ownerless, mirroring removeTeamMember's invariant. Check
		// inside the transaction before any mutation so a rejected leave leaves
		// membership + team-scoped VKs untouched.
		if member.Status == tables.TeamMemberStatusActive && member.RoleInTeam == tables.TeamMemberRoleOwner {
			owners, cerr := h.store.CountActiveTeamOwners(ctx, teamID, tx)
			if cerr != nil {
				return cerr
			}
			if owners <= 1 {
				return configstore.ErrLastTeamOwner
			}
		}
		if err := h.store.UpdateTeamMemberStatus(ctx, teamID, userID, tables.TeamMemberStatusRemoved, tx); err != nil {
			return err
		}
		ids, err := h.store.DeactivateTeamMemberScopedVirtualKeys(ctx, teamID, userID, tx)
		if err != nil {
			return err
		}
		disabled = ids
		return nil
	})
	if err != nil {
		switch {
		case errors.Is(err, configstore.ErrLastTeamOwner):
			SendError(ctx, fasthttp.StatusConflict, "Cannot remove the last active team owner; promote another member to owner first")
		case errors.Is(err, configstore.ErrNotFound):
			SendError(ctx, fasthttp.StatusNotFound, "Team member not found")
		default:
			SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to leave team: %v", err))
		}
		return
	}

	// The DB flags are authoritative, but governance evaluates against an
	// in-memory snapshot. Reload each deactivated VK now; a reload failure is
	// non-fatal because the writes already committed and the next config load
	// will pick the flags up.
	if h.governanceManager != nil {
		for _, vkID := range disabled {
			if _, err := h.governanceManager.ReloadVirtualKey(ctx, vkID); err != nil {
				logger.Warn("Failed to reload deactivated virtual key %s after member %s left team %s: %v", vkID, userID, teamID, err)
			}
		}
	}
	reloadTeamMemberQuota(ctx, h.governanceManager, teamID, userID, "member left team")
	revokeMemberSelfTestTokens(ctx, h.tempTokens, disabled)
	notifyTeamMemberLeftBestEffort(ctx, h.store, teamID, userID)
	logAudit("team_member.leave", auditActorMember, userID, auditOutcomeOK,
		"team_id", teamID, "disabled_virtual_keys", fmt.Sprintf("%d", len(disabled)))
	persistAuditEvent(ctx, h.store, auditEvent{
		ActorType:  auditActorMember,
		ActorID:    userID,
		Action:     "team_member.leave",
		TargetType: "team_member",
		TargetID:   userID,
		TeamID:     teamID,
		Summary:    fmt.Sprintf("member left team and deactivated %d team-scoped virtual key(s)", len(disabled)),
		Before:     map[string]any{"status": tables.TeamMemberStatusActive, "role_in_team": member.RoleInTeam},
		After:      map[string]any{"status": tables.TeamMemberStatusRemoved, "user_id": userID, "team_id": teamID, "disabled_virtual_keys": disabled, "count": len(disabled)},
	})

	SendJSON(ctx, map[string]any{
		"message":               "Left team",
		"disabled_virtual_keys": disabled,
	})
}
