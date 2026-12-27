package handlers

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/fasthttp/router"
	"github.com/pin-gou/celer-route/core/schemas"
	"github.com/pin-gou/celer-route/framework/configstore"
	"github.com/pin-gou/celer-route/framework/configstore/tables"
	"github.com/pin-gou/celer-route/framework/extnotify"
	"github.com/pin-gou/celer-route/transports/celer-route-http/lib"
	"github.com/valyala/fasthttp"
)

// InvitationHandler exposes the admin-side invitation CRUD endpoints
// (POST/GET/revoke) plus the public accept / get-by-token pair. Routes
// follow the path layout in temp/team/01-identity/api.md §4.
//
// Two distinct auth boundaries in this handler:
//   - /api/governance/teams/:id/invitations + /revoke require an admin
//     session and are mounted under the standard governance middleware.
//   - /api/invitations/:token (public get + accept) intentionally do
//     NOT require any session — the token is the proof of authorization.
type InvitationHandler struct {
	store configstore.ConfigStore
	// governanceManager, when non-nil, lets offboarding evict the member's
	// deactivated VKs from the governance plugin's in-memory store immediately.
	// Nil on deployments without the governance plugin (the DB flags still
	// apply on the next load).
	governanceManager GovernanceManager
	publicLimiter     *PublicRateLimiter
	notifications     *extnotify.Service
}

// SetNotificationService wires the external notification service used to queue
// transactional invitation emails. Nil keeps transactional email disabled.
func (h *InvitationHandler) SetNotificationService(svc *extnotify.Service) {
	if h != nil {
		h.notifications = svc
	}
}

// NewInvitationHandler builds the handler. store must be non-nil.
// governanceManager may be nil when the governance plugin is not loaded.
func NewInvitationHandler(store configstore.ConfigStore, governanceManager GovernanceManager) *InvitationHandler {
	return &InvitationHandler{
		store:             store,
		governanceManager: governanceManager,
		publicLimiter:     NewPublicRateLimiter(PublicRateLimiterOptions{}),
	}
}

// SetPublicRateLimiter swaps the in-memory public-endpoint limiter (tests/tuning).
func (h *InvitationHandler) SetPublicRateLimiter(l *PublicRateLimiter) {
	h.publicLimiter = l
}

func (h *InvitationHandler) limiter() *PublicRateLimiter {
	if h == nil {
		return nil
	}
	return h.publicLimiter
}

// RegisterRoutes wires the four invitation endpoints onto the supplied
// router. admin-facing routes get the governance middleware chain; the
// public token endpoints are deliberately NOT chained with any auth so
// the invitee can land on the accept page without a pre-existing
// session.
func (h *InvitationHandler) RegisterRoutes(r *router.Router, adminMW ...schemas.BifrostHTTPMiddleware) {
	r.POST("/api/governance/teams/{team_id}/invitations", lib.ChainMiddlewares(h.createInvitation, adminMW...))
	r.POST("/api/governance/teams/{team_id}/invitations/batch", lib.ChainMiddlewares(h.batchCreateInvitations, adminMW...))
	r.GET("/api/governance/teams/{team_id}/invitations", lib.ChainMiddlewares(h.listInvitations, adminMW...))
	r.POST("/api/governance/teams/{team_id}/invitations/{inv_id}/revoke", lib.ChainMiddlewares(h.revokeInvitation, adminMW...))
	r.POST("/api/governance/teams/{team_id}/invitations/{inv_id}/resend", lib.ChainMiddlewares(h.resendInvitation, adminMW...))
	// Batch C-D: team members listing, used by the /workspace/governance/teams/[id]
	// detail page. The store-side ListTeamMembers already returns rows
	// filtered by status (admin/user-management/spec §5.3); this handler is
	// a thin pass-through that resolves user display info alongside the
	// membership row.
	r.GET("/api/governance/teams/{team_id}/members", lib.ChainMiddlewares(h.listTeamMembers, adminMW...))
	// Member lifecycle: role change and offboarding. Offboarding is a soft
	// delete (status='removed') plus deactivating the member's team-scoped VKs;
	// the membership row is never deleted so historical usage keeps its owner.
	r.PUT("/api/governance/teams/{team_id}/members/{user_id}", lib.ChainMiddlewares(h.updateTeamMemberRole, adminMW...))
	r.DELETE("/api/governance/teams/{team_id}/members/{user_id}", lib.ChainMiddlewares(h.removeTeamMember, adminMW...))

	// Public token endpoints are mounted explicitly here without any auth
	// middleware: the token is the proof of authorization. Member inbox
	// routes (/api/member/invitations*) live in RegisterMemberRoutes and are
	// always gated by MemberAuthMiddleware.
	r.GET("/api/invitations/{token}", h.getInvitationByToken)
	r.POST("/api/invitations/{token}/accept", h.acceptInvitation)
	r.POST("/api/invitations/{token}/decline", h.declineInvitation)
}

// createInvitation handles POST /api/governance/teams/:id/invitations.
// Admin-only: it generates a fresh token, sets expires_at=now+7d, and
// returns the link so the admin can copy it manually. Email is
// normalized to lower-case + trimmed to keep the unique index happy.
func (h *InvitationHandler) createInvitation(ctx *fasthttp.RequestCtx) {
	teamID := ctx.UserValue("team_id").(string)
	if teamID == "" {
		SendError(ctx, fasthttp.StatusBadRequest, "team_id is required")
		return
	}
	payload := struct {
		Email      string `json:"email"`
		Role       string `json:"role"`
		TTLSeconds int    `json:"ttl_seconds,omitempty"` // optional override; default 7d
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
	// TTL override; default to 7d when the caller omits the field. We
	// deliberately cap at 30d so a typo doesn't mint a forever token.
	ttl := tables.DefaultInvitationTTL
	if payload.TTLSeconds > 0 {
		ttl = time.Duration(payload.TTLSeconds) * time.Second
		if ttl > 30*24*time.Hour {
			ttl = 30 * 24 * time.Hour
		}
	}
	creatorID := h.adminUserIDFromContext(ctx)

	inv, err := createInvitationRecord(ctx, h.store, teamID, email, role, creatorID, ttl)
	if err != nil {
		status, msg := invitationCreateErrorResponse(err)
		logAudit("invitation.create", auditActorAdmin, creatorID, auditOutcomeFail,
			"team_id", teamID, "reason", "create_failed")
		SendError(ctx, status, msg)
		return
	}
	logAudit("invitation.create", auditActorAdmin, creatorID, auditOutcomeOK,
		"team_id", teamID, "invitation_id", inv.ID, "role", inv.RoleInTeam)
	persistAuditEvent(ctx, h.store, auditEvent{
		ActorType:  auditActorAdmin,
		ActorID:    creatorID,
		Action:     "invitation.create",
		TargetType: "invitation",
		TargetID:   inv.ID,
		TeamID:     teamID,
		Summary:    fmt.Sprintf("created invitation for %s as %s", inv.Email, inv.RoleInTeam),
		After:      map[string]any{"team_id": teamID, "invitation_id": inv.ID, "email": inv.Email, "role_in_team": inv.RoleInTeam, "status": inv.Status, "purpose": inv.Purpose},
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

// batchCreateInvitations handles POST /api/governance/teams/:id/invitations/batch.
// Additive batch endpoint: accepts up to 50 invitees and returns per-item
// results (partial failure never rolls back earlier successes). Single-item
// creation keeps its existing 201 endpoint.
func (h *InvitationHandler) batchCreateInvitations(ctx *fasthttp.RequestCtx) {
	teamID := ctx.UserValue("team_id").(string)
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
	items, ttl, errMsg := parseBatchInvitationPayload(ctx.PostBody())
	if errMsg != "" {
		SendError(ctx, fasthttp.StatusBadRequest, errMsg)
		return
	}
	creatorID := h.adminUserIDFromContext(ctx)
	out := processInvitationBatch(batchInvitationOptions{
		TeamID:     teamID,
		ActorType:  auditActorAdmin,
		ActorID:    creatorID,
		TTL:        ttl,
		Items:      items,
		NotifySvc:  h.notifications,
		Store:      h.store,
		PersistCtx: ctx,
	})
	SendJSON(ctx, out)
}

// listInvitations handles GET /api/governance/teams/:id/invitations.
// Status filter is optional; limit/offset are clamped so a missing query
// string doesn't fan out to the entire history.
func (h *InvitationHandler) listInvitations(ctx *fasthttp.RequestCtx) {
	teamID := ctx.UserValue("team_id").(string)
	if teamID == "" {
		SendError(ctx, fasthttp.StatusBadRequest, "team_id is required")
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
	rows, total, err := h.store.ListInvitations(ctx, teamID, status, limit, offset)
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
	SendJSON(ctx, map[string]any{
		"invitations": out,
		"total":       total,
		"limit":       limit,
		"offset":      offset,
	})
}

// revokeInvitation handles POST .../invitations/:inv_id/revoke. We mark
// the row as revoked rather than deleting it so the audit trail survives
// (admin can still see "this link was revoked on date X").
func (h *InvitationHandler) revokeInvitation(ctx *fasthttp.RequestCtx) {
	invID := ctx.UserValue("inv_id").(string)
	if invID == "" {
		SendError(ctx, fasthttp.StatusBadRequest, "invitation id is required")
		return
	}
	actor := h.adminUserIDFromContext(ctx)
	inv, err := revokeInvitationRecord(ctx, h.store, "", invID, false)
	if err != nil {
		switch {
		case errors.Is(err, errTeamManagementInvitationNotFound):
			SendError(ctx, fasthttp.StatusNotFound, "Invitation not found")
		case errors.Is(err, errTeamManagementInvitationNotReady):
			SendError(ctx, fasthttp.StatusConflict, "Only pending invitations can be revoked")
		default:
			logAudit("invitation.revoke", auditActorAdmin, actor, auditOutcomeFail,
				"invitation_id", invID, "reason", "update_failed")
			SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to revoke invitation: %v", err))
		}
		return
	}
	logAudit("invitation.revoke", auditActorAdmin, actor, auditOutcomeOK,
		"team_id", inv.TeamID, "invitation_id", inv.ID)
	persistAuditEvent(ctx, h.store, auditEvent{
		ActorType:  auditActorAdmin,
		ActorID:    actor,
		Action:     "invitation.revoke",
		TargetType: "invitation",
		TargetID:   inv.ID,
		TeamID:     inv.TeamID,
		Summary:    fmt.Sprintf("revoked invitation for %s", inv.Email),
		Before:     map[string]any{"status": tables.InvitationStatusPending},
		After:      map[string]any{"status": inv.Status, "role_in_team": inv.RoleInTeam, "invitation_id": inv.ID, "team_id": inv.TeamID, "purpose": inv.Purpose},
	})
	deliveries := loadLatestInvitationDeliveryRows(ctx, h.store, []*tables.TableInvitation{inv})
	SendJSON(ctx, map[string]any{"invitation": attachInvitationEmailDelivery(invitationView(inv), inv, deliveries[inv.ID], h.notifications)})
}

// resendInvitation handles
// POST /api/governance/teams/{team_id}/invitations/{inv_id}/resend.
//
// Only pending invitations can be resent. The store rotates the token, resets
// expires_at to now+7d, keeps status pending, and bumps updated_at inside one
// locked transaction, so the old link stops working immediately. Non-pending
// invitations return 409 Conflict; an unknown invitation/team pair is 404.
func (h *InvitationHandler) resendInvitation(ctx *fasthttp.RequestCtx) {
	teamID := ctx.UserValue("team_id").(string)
	invID := ctx.UserValue("inv_id").(string)
	if teamID == "" || invID == "" {
		SendError(ctx, fasthttp.StatusBadRequest, "team_id and invitation id are required")
		return
	}
	inv, err := h.store.RotateInvitationToken(ctx, teamID, invID, time.Now().UTC())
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
	actor := h.adminUserIDFromContext(ctx)
	logAudit("invitation.resend", auditActorAdmin, actor, auditOutcomeOK,
		"team_id", teamID, "invitation_id", inv.ID)
	persistAuditEvent(ctx, h.store, auditEvent{
		ActorType:  auditActorAdmin,
		ActorID:    actor,
		Action:     "invitation.resend",
		TargetType: "invitation",
		TargetID:   inv.ID,
		TeamID:     teamID,
		Summary:    fmt.Sprintf("resent invitation for %s", inv.Email),
		After:      map[string]any{"team_id": teamID, "invitation_id": inv.ID, "role_in_team": inv.RoleInTeam, "status": inv.Status, "purpose": inv.Purpose},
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

// listTeamMembers handles GET /api/governance/teams/:team_id/members.
// Returns every membership row joined with the underlying TableUser so
// the admin team-detail UI can show display_name / email / status
// without an N+1 fetch. The store-level ListTeamMembers already filters
// out removed-status rows (rdb.go), so the on-wire list only contains
// invited + active members.
//
// We deliberately do NOT surface password_hash (TableUser.PasswordHash
// is `json:"-"`), team-policy IDs, or provider-key metadata — the team
// detail view is admin-scoped but should still observe the data-model.md
// §5.1 "member-side views never expose Provider Key metadata" rule.
func (h *InvitationHandler) listTeamMembers(ctx *fasthttp.RequestCtx) {
	teamID := ctx.UserValue("team_id").(string)
	if teamID == "" {
		SendError(ctx, fasthttp.StatusBadRequest, "team_id is required")
		return
	}
	rows, err := h.store.ListTeamMembers(ctx, teamID)
	if err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to list team members: %v", err))
		return
	}
	out := make([]map[string]any, 0, len(rows))
	for i := range rows {
		m := rows[i]
		view := map[string]any{
			"id":           m.ID,
			"team_id":      m.TeamID,
			"user_id":      m.UserID,
			"role_in_team": m.RoleInTeam,
			"status":       m.Status,
			"joined_at":    m.JoinedAt.UTC().Format(time.RFC3339),
		}
		// Resolve the user row best-effort: a member that exists in
		// team_members but was hard-deleted from TableUser should still
		// appear in the list (so admin sees a "missing user" gap) rather
		// than vanishing silently.
		if user, uerr := h.store.GetUserByID(ctx, m.UserID); uerr == nil && user != nil {
			view["email"] = user.Email
			view["display_name"] = user.DisplayName
			view["user_status"] = user.Status
		}
		out = append(out, view)
	}
	SendJSON(ctx, map[string]any{
		"members": out,
		"total":   len(out),
	})
}

// updateTeamMemberRole handles
// PUT /api/governance/teams/{team_id}/members/{user_id}.
//
// owner/admin/member are all accepted. role_in_team is currently a descriptive
// label — the admin gate (adminMW) is global and never consults it — so
// demoting the last team admin is allowed. The one invariant we do enforce is
// that a team never loses its last active owner: demoting that owner returns
// 409 and the check runs inside the same transaction as the update.
func (h *InvitationHandler) updateTeamMemberRole(ctx *fasthttp.RequestCtx) {
	teamID, userID := ctx.UserValue("team_id").(string), ctx.UserValue("user_id").(string)
	if teamID == "" || userID == "" {
		SendError(ctx, fasthttp.StatusBadRequest, "team_id and user_id are required")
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

	member, oldRole, err := updateTeamMemberRoleRecord(ctx, h.store, teamID, userID, role)
	if err != nil {
		switch {
		case errors.Is(err, errTeamManagementTeamNotFound):
			SendError(ctx, fasthttp.StatusNotFound, "Team not found")
		case errors.Is(err, errTeamManagementMemberNotFound):
			SendError(ctx, fasthttp.StatusNotFound, "Team member not found")
		case errors.Is(err, configstore.ErrLastTeamOwner):
			SendError(ctx, fasthttp.StatusConflict, "Cannot demote the last active team owner; promote another member to owner first")
		default:
			SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to update team member role: %v", err))
		}
		return
	}
	if oldRole != role {
		actor := h.adminUserIDFromContext(ctx)
		logAudit("team_member.role_change", auditActorAdmin, actor, auditOutcomeOK,
			"team_id", teamID, "user_id", userID, "role", role, "previous_role", oldRole)
		persistAuditEvent(ctx, h.store, auditEvent{
			ActorType:  auditActorAdmin,
			ActorID:    actor,
			Action:     "team_member.role_change",
			TargetType: "team_member",
			TargetID:   userID,
			TeamID:     teamID,
			Summary:    fmt.Sprintf("changed team member role from %s to %s", oldRole, role),
			Before:     map[string]any{"role_in_team": oldRole},
			After:      map[string]any{"role_in_team": role, "user_id": userID, "team_id": teamID},
		})
		notifyTeamRoleChangedBestEffort(ctx, h.store, teamID, userID, oldRole, role)
	}

	SendJSON(ctx, map[string]any{
		"message": "Team member role updated",
		"member":  teamMemberView(member),
	})
}

// removeTeamMember handles
// DELETE /api/governance/teams/{team_id}/members/{user_id}.
//
// Offboarding is a soft delete: the membership row flips to status='removed'
// and stays in the table so historical usage / cost rows keep their owner. The
// member's VKs scoped to this team are deactivated in the same transaction so
// they can no longer spend the team's shared quota; the member's user-scoped
// model configs (their personal quota) are deliberately left untouched because
// quota follows the person, not the team, and the person may belong to other
// teams.
//
// DELETE is idempotent: an already-removed member returns 200 with an empty
// disabled_virtual_keys list instead of 404/409, so a retried request after a
// transient network failure is not an error. A user that never belonged to the
// team is a 404 — there is no state to converge to.
func (h *InvitationHandler) removeTeamMember(ctx *fasthttp.RequestCtx) {
	teamID, userID := ctx.UserValue("team_id").(string), ctx.UserValue("user_id").(string)
	if teamID == "" || userID == "" {
		SendError(ctx, fasthttp.StatusBadRequest, "team_id and user_id are required")
		return
	}

	disabled, alreadyRemoved, err := removeTeamMemberRecord(ctx, h.store, teamID, userID)
	if err != nil {
		switch {
		case errors.Is(err, errTeamManagementTeamNotFound):
			SendError(ctx, fasthttp.StatusNotFound, "Team not found")
		case errors.Is(err, errTeamManagementMemberNotFound):
			SendError(ctx, fasthttp.StatusNotFound, "Team member not found")
		case errors.Is(err, configstore.ErrLastTeamOwner):
			SendError(ctx, fasthttp.StatusConflict, "Cannot remove the last active team owner; promote another member to owner first")
		default:
			SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to remove team member: %v", err))
		}
		return
	}
	if alreadyRemoved {
		SendJSON(ctx, map[string]any{
			"message":               "Team member was already removed",
			"disabled_virtual_keys": []string{},
		})
		return
	}

	actor := h.adminUserIDFromContext(ctx)
	logAudit("team_member.remove", auditActorAdmin, actor, auditOutcomeOK,
		"team_id", teamID, "user_id", userID, "disabled_virtual_keys", fmt.Sprintf("%d", len(disabled)))
	reloadTeamMemberQuota(ctx, h.governanceManager, teamID, userID, "removing team member")
	persistAuditEvent(ctx, h.store, auditEvent{
		ActorType:  auditActorAdmin,
		ActorID:    actor,
		Action:     "team_member.remove",
		TargetType: "team_member",
		TargetID:   userID,
		TeamID:     teamID,
		Summary:    fmt.Sprintf("removed team member and deactivated %d team-scoped virtual key(s)", len(disabled)),
		Before:     map[string]any{"status": tables.TeamMemberStatusActive},
		After:      map[string]any{"status": tables.TeamMemberStatusRemoved, "user_id": userID, "team_id": teamID, "disabled_virtual_keys": disabled, "count": len(disabled)},
	})
	notifyTeamMemberRemovedBestEffort(ctx, h.store, teamID, userID)
	reloadDeactivatedVirtualKeys(ctx, h.governanceManager, disabled, fmt.Sprintf("removing team member %s from team %s", userID, teamID))

	SendJSON(ctx, map[string]any{
		"message":               "Team member removed",
		"disabled_virtual_keys": disabled,
	})
}

// teamMemberView is the admin-facing JSON shape for one membership row. It
// mirrors the entries listTeamMembers emits so the role-update response can be
// dropped straight into the member table.
func teamMemberView(m *tables.TableTeamMember) map[string]any {
	if m == nil {
		return nil
	}
	return map[string]any{
		"id":           m.ID,
		"team_id":      m.TeamID,
		"user_id":      m.UserID,
		"role_in_team": m.RoleInTeam,
		"status":       m.Status,
		"joined_at":    m.JoinedAt.UTC().Format(time.RFC3339),
	}
}

// getInvitationByToken handles GET /api/invitations/:token. Returns
// enough context for the accept page to render (team name, role, expiry)
// without leaking any admin-only fields. Token collisions are protected
// by the unique index on invitations.token.
func (h *InvitationHandler) getInvitationByToken(ctx *fasthttp.RequestCtx) {
	if !allowPublicRequest(ctx, h.limiter(), "invitation.get") {
		return
	}
	token := ctx.UserValue("token").(string)
	if token == "" {
		SendError(ctx, fasthttp.StatusBadRequest, "token is required")
		return
	}
	inv, err := h.store.GetInvitationByToken(ctx, token)
	if err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to load invitation: %v", err))
		return
	}
	// Password-reset tokens are not team invitations: collapse them into the
	// same not-found response as an unknown token (no purpose oracle).
	if inv == nil || inv.EffectivePurpose() != tables.InvitationPurposeTeamInvite {
		SendError(ctx, fasthttp.StatusNotFound, "Invitation not found")
		return
	}
	now := time.Now().UTC()
	if inv.Status == tables.InvitationStatusPending && !inv.IsUsable(now) {
		// Auto-expire on read so a stale row doesn't linger until the
		// next housekeeping job. Mark + persist so subsequent calls get
		// the right status.
		inv.Status = tables.InvitationStatusExpired
		inv.UpdatedAt = now
		_ = h.store.UpdateInvitation(ctx, inv)
	}
	// Resolve the team name best-effort so the public accept page can show
	// which team the invitee is joining without leaking admin-only fields.
	// A missing/deleted team must not turn a readable invite into a 500.
	teamName := ""
	if team, terr := h.store.GetTeam(ctx, inv.TeamID); terr == nil && team != nil {
		teamName = team.Name
	}
	// Additive account hint visible only to the holder of the token: lets the
	// accept page branch between setting a new password (new/pending account)
	// and proving ownership of an already-active account. No email/status/id is
	// exposed beyond these booleans.
	existingAccount := false
	requiresCurrentPassword := false
	if user, uerr := h.store.GetUserByEmail(ctx, inv.Email); uerr == nil && user != nil {
		existingAccount = true
		requiresCurrentPassword = user.Status == tables.UserStatusActive
	}
	SendJSON(ctx, map[string]any{
		"invitation": publicInvitationView(inv, teamName, existingAccount, requiresCurrentPassword),
		"usable":     inv.IsUsable(now),
	})
}

// acceptInvitation handles POST /api/invitations/:token/accept. The
// invitee posts a new password; we either find or create the matching
// TableUser row, hash the password, flip status to active, create the
// team_members row, and stamp accepted_at on the invitation. Single
// atomic transaction so a mid-flight failure can't leave a half-accepted
// invite.
//
// Phase 2 intentionally does NOT auto-issue a VK — admin reads the new
// membership row on the next page load and presses the "issue VK"
// button. That keeps the "admin owns VK lifecycle" guarantee intact.
func (h *InvitationHandler) acceptInvitation(ctx *fasthttp.RequestCtx) {
	if !allowPublicRequest(ctx, h.limiter(), "invitation.accept") {
		return
	}
	token := ctx.UserValue("token").(string)
	if token == "" {
		SendError(ctx, fasthttp.StatusBadRequest, "token is required")
		return
	}
	payload := struct {
		Password        string `json:"password"`
		CurrentPassword string `json:"current_password"`
		DisplayName     string `json:"display_name,omitempty"`
	}{}
	if len(ctx.PostBody()) > 0 {
		if err := json.Unmarshal(ctx.PostBody(), &payload); err != nil {
			SendError(ctx, fasthttp.StatusBadRequest, "Invalid request payload")
			return
		}
	}

	// Best-effort audit metadata (the service re-reads/re-validates under lock).
	var invForAudit *tables.TableInvitation
	if inv, ierr := h.store.GetInvitationByToken(ctx, token); ierr == nil {
		invForAudit = inv
	}
	invID, teamID := "", ""
	if invForAudit != nil {
		invID, teamID = invForAudit.ID, invForAudit.TeamID
	}

	result, err := AcceptTeamInvitation(ctx, h.store, TeamInvitationAcceptRequest{
		Token:           token,
		Password:        payload.Password,
		CurrentPassword: payload.CurrentPassword,
		DisplayName:     payload.DisplayName,
		SessionUserID:   memberSessionUserIDFromRequest(ctx, h.store),
	})
	if err != nil {
		var policyErr *PasswordPolicyError
		switch {
		case errors.Is(err, ErrTeamInvitationNotFound),
			errors.Is(err, ErrTeamInvitationNotUsable):
			logAudit("invitation.accept", auditActorMember, "", auditOutcomeFail,
				"invitation_id", invID, "reason", "not_usable")
			persistAuditEvent(ctx, h.store, auditEvent{
				ActorType: auditActorMember, Action: "invitation.accept",
				TargetType: "invitation", TargetID: invID, TeamID: teamID,
				Summary: "invitation acceptance rejected: not usable",
				After:   map[string]any{"invitation_id": invID, "team_id": teamID, "outcome": auditOutcomeFail, "reason": "not_usable"},
			})
			SendError(ctx, fasthttp.StatusGone, "Invitation is no longer valid")
		case errors.Is(err, ErrTeamInvitationUserDisabled):
			logAudit("invitation.accept", auditActorMember, "", auditOutcomeFail,
				"invitation_id", invID, "reason", "user_disabled")
			persistAuditEvent(ctx, h.store, auditEvent{
				ActorType: auditActorMember, Action: "invitation.accept",
				TargetType: "invitation", TargetID: invID, TeamID: teamID,
				Summary: "invitation acceptance rejected: user disabled",
				After:   map[string]any{"invitation_id": invID, "team_id": teamID, "outcome": auditOutcomeFail, "reason": "user_disabled"},
			})
			SendError(ctx, fasthttp.StatusConflict, "User account is disabled; ask an administrator to re-enable the account before accepting a password reset")
		case errors.Is(err, ErrTeamInvitationPasswordRequired):
			SendError(ctx, fasthttp.StatusBadRequest, "password is required")
		case errors.As(err, &policyErr):
			SendError(ctx, fasthttp.StatusBadRequest, policyErr.Error())
		case errors.Is(err, ErrTeamInvitationPasswordNotAllowed):
			logAudit("invitation.accept", auditActorMember, "", auditOutcomeFail,
				"invitation_id", invID, "reason", "password_overwrite_blocked")
			persistAuditEvent(ctx, h.store, auditEvent{
				ActorType: auditActorMember, Action: "invitation.accept",
				TargetType: "invitation", TargetID: invID, TeamID: teamID,
				Summary: "invitation acceptance rejected: existing account cannot set a password",
				After:   map[string]any{"invitation_id": invID, "team_id": teamID, "outcome": auditOutcomeFail, "reason": "password_overwrite_blocked"},
			})
			SendError(ctx, fasthttp.StatusBadRequest, "Existing account cannot set a new password via a team invitation; sign in or provide current_password")
		case errors.Is(err, ErrTeamInvitationExistingAccountRequired):
			logAudit("invitation.accept", auditActorMember, "", auditOutcomeFail,
				"invitation_id", invID, "reason", "existing_account_verification_required")
			persistAuditEvent(ctx, h.store, auditEvent{
				ActorType: auditActorMember, Action: "invitation.accept",
				TargetType: "invitation", TargetID: invID, TeamID: teamID,
				Summary: "invitation acceptance rejected: existing account verification required",
				After:   map[string]any{"invitation_id": invID, "team_id": teamID, "outcome": auditOutcomeFail, "reason": "existing_account_verification_required"},
			})
			SendError(ctx, fasthttp.StatusBadRequest, "Current password is required to accept this invitation for an existing account")
		case errors.Is(err, ErrTeamInvitationCurrentPasswordIncorrect):
			logAudit("invitation.accept", auditActorMember, "", auditOutcomeFail,
				"invitation_id", invID, "reason", "current_password_incorrect")
			persistAuditEvent(ctx, h.store, auditEvent{
				ActorType: auditActorMember, Action: "invitation.accept",
				TargetType: "invitation", TargetID: invID, TeamID: teamID,
				Summary: "invitation acceptance rejected: current password incorrect",
				After:   map[string]any{"invitation_id": invID, "team_id": teamID, "outcome": auditOutcomeFail, "reason": "current_password_incorrect"},
			})
			SendError(ctx, fasthttp.StatusBadRequest, "Current password is incorrect")
		case errors.Is(err, configstore.ErrLastTeamOwner):
			logAudit("invitation.accept", auditActorMember, "", auditOutcomeFail,
				"invitation_id", invID, "reason", "last_team_owner")
			persistAuditEvent(ctx, h.store, auditEvent{
				ActorType: auditActorMember, Action: "invitation.accept",
				TargetType: "invitation", TargetID: invID, TeamID: teamID,
				Summary: "invitation acceptance rejected: last active team owner",
				After:   map[string]any{"invitation_id": invID, "team_id": teamID, "outcome": auditOutcomeFail, "reason": "last_team_owner"},
			})
			SendError(ctx, fasthttp.StatusConflict, "Cannot demote the last active team owner; promote another member to owner first")
		default:
			logAudit("invitation.accept", auditActorMember, "", auditOutcomeFail,
				"invitation_id", invID, "reason", "accept_failed")
			persistAuditEvent(ctx, h.store, auditEvent{
				ActorType: auditActorMember, Action: "invitation.accept",
				TargetType: "invitation", TargetID: invID, TeamID: teamID,
				Summary: "invitation acceptance failed",
				After:   map[string]any{"invitation_id": invID, "team_id": teamID, "outcome": auditOutcomeFail, "reason": "accept_failed"},
			})
			SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to accept invitation: %v", err))
		}
		return
	}

	cancelledIDs := make([]string, 0, len(result.CancelledKeyRequests))
	for _, req := range result.CancelledKeyRequests {
		if req != nil {
			cancelledIDs = append(cancelledIDs, req.ID)
			notifyJoinRequestAutoCancelledBestEffort(ctx, h.store, req)
		}
	}
	logAudit("invitation.accept", auditActorMember, result.User.ID, auditOutcomeOK,
		"invitation_id", result.Invitation.ID, "team_id", result.Invitation.TeamID, "role", result.Invitation.RoleInTeam)
	persistAuditEvent(ctx, h.store, auditEvent{
		ActorType: auditActorMember, ActorID: result.User.ID, Action: "invitation.accept",
		TargetType: "invitation", TargetID: result.Invitation.ID, TeamID: result.Invitation.TeamID,
		Summary: fmt.Sprintf("accepted invitation for team %s as %s", result.Invitation.TeamID, result.Invitation.RoleInTeam),
		After: map[string]any{
			"invitation_id":             result.Invitation.ID,
			"team_id":                   result.Invitation.TeamID,
			"user_id":                   result.User.ID,
			"role_in_team":              result.Invitation.RoleInTeam,
			"status":                    result.Invitation.Status,
			"purpose":                   result.Invitation.EffectivePurpose(),
			"existing_account":          result.ExistingAccount,
			"accepted_via":              result.AcceptedVia,
			"cancelled_key_request_ids": cancelledIDs,
		},
	})
	// A membership created/reactivated by accepting an invitation may have a
	// retained team member quota (D5) from a prior tenure; refresh it now so it
	// applies immediately (no-op when no quota row exists).
	reloadTeamMemberQuota(ctx, h.governanceManager, result.Invitation.TeamID, result.User.ID, "accepting invitation")
	notifyInvitationAcceptedBestEffort(ctx, h.store, result.Invitation.TeamID, result.Invitation.ID, result.User.ID)
	teamName := ""
	if team, terr := h.store.GetTeam(ctx, result.Invitation.TeamID); terr == nil && team != nil {
		teamName = team.Name
	}
	SendJSONWithStatus(ctx, map[string]any{
		"message":          "Invitation accepted",
		"user":             memberUserView(result.User),
		"team_id":          result.Invitation.TeamID,
		"team_name":        teamName,
		"role_in_team":     result.Invitation.RoleInTeam,
		"existing_account": result.ExistingAccount,
		"accepted_via":     result.AcceptedVia,
	}, fasthttp.StatusCreated)
}

// memberSessionUserIDFromRequest resolves the member session cookie/Bearer
// token to its owning user id, rejecting wrong-kind/expired/mismatched rows.
// It returns "" when there is no valid member session; callers treat that as
// an unauthenticated request.
func memberSessionUserIDFromRequest(ctx *fasthttp.RequestCtx, store configstore.ConfigStore) string {
	if ctx == nil || store == nil {
		return ""
	}
	token := extractMemberToken(ctx)
	if token == "" {
		return ""
	}
	random := memberRandomSessionToken(token)
	userID, _ := decodeMemberTokenToUserID(token)
	if random == "" || userID == "" {
		return ""
	}
	session, err := store.GetSession(ctx, random)
	if err != nil || session == nil || session.ExpiresAt.Before(time.Now()) {
		return ""
	}
	if session.Kind != tables.SessionKindMember {
		return ""
	}
	// Require the session row to be bound to the same user encoded in the
	// token (legacy user_id=NULL sessions cannot authorize the existing-account
	// shortcut).
	if session.UserID == nil || *session.UserID != userID {
		return ""
	}
	return userID
}

// declineInvitation handles POST /api/invitations/:token/decline. Public
// (unauthenticated) like GET/accept: the token is the proof of authorization.
// Only a usable pending invitation can be declined (200); unknown, expired, or
// already-terminal tokens all map to 410 Gone so token validity is not an
// oracle, and a repeat decline can never overwrite a terminal state.
func (h *InvitationHandler) declineInvitation(ctx *fasthttp.RequestCtx) {
	if !allowPublicRequest(ctx, h.limiter(), "invitation.decline") {
		return
	}
	token := ctx.UserValue("token").(string)
	if token == "" {
		SendError(ctx, fasthttp.StatusBadRequest, "token is required")
		return
	}
	inv, err := h.store.DeclineInvitation(ctx, token, time.Now().UTC())
	if err != nil {
		switch {
		case errors.Is(err, configstore.ErrInvitationNotFound),
			errors.Is(err, configstore.ErrInvitationNotUsable):
			logAudit("invitation.decline", auditActorMember, "", auditOutcomeFail, "reason", "not_usable")
			SendError(ctx, fasthttp.StatusGone, "Invitation is no longer valid")
		default:
			logAudit("invitation.decline", auditActorMember, "", auditOutcomeFail, "reason", "decline_failed")
			SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to decline invitation: %v", err))
		}
		return
	}
	invID, teamID := "", ""
	if inv != nil {
		invID, teamID = inv.ID, inv.TeamID
	}
	logAudit("invitation.decline", auditActorMember, "", auditOutcomeOK,
		"invitation_id", invID, "team_id", teamID)
	persistAuditEvent(ctx, h.store, auditEvent{
		ActorType: auditActorMember, Action: "invitation.decline",
		TargetType: "invitation", TargetID: invID, TeamID: teamID,
		Summary: fmt.Sprintf("declined invitation for team %s", teamID),
		After:   map[string]any{"invitation_id": invID, "team_id": teamID, "status": tables.InvitationStatusDeclined},
	})
	notifyInvitationDeclinedBestEffort(ctx, h.store, inv)
	SendJSON(ctx, map[string]any{"message": "Invitation declined"})
}

// invitationView is the admin-facing JSON shape. We expose token here
// because the admin needs to copy the link. The accept page fetches the
// public view (no token) by re-reading with the token in the path.
func invitationView(i *tables.TableInvitation) map[string]any {
	if i == nil {
		return nil
	}
	rawStatus := i.OriginalStatus
	if rawStatus == "" {
		rawStatus = i.Status
	}
	resendable := rawStatus == tables.InvitationStatusPending
	return map[string]any{
		"id":                 i.ID,
		"team_id":            i.TeamID,
		"email":              i.Email,
		"token":              i.Token,
		"purpose":            i.EffectivePurpose(),
		"role_in_team":       i.RoleInTeam,
		"status":             i.EffectiveStatus(time.Now().UTC()),
		"resendable":         resendable,
		"created_by_user_id": i.CreatedByUserID,
		"expires_at":         i.ExpiresAt.UTC().Format(time.RFC3339),
		"accepted_at":        timeOrNil(i.AcceptedAt),
		"created_at":         i.CreatedAt.UTC().Format(time.RFC3339),
		"updated_at":         i.UpdatedAt.UTC().Format(time.RFC3339),
	}
}

// publicInvitationView is the JSON shape returned by GET /api/invitations/:token
// — token and creator id are deliberately omitted so a link that's
// already been shared cannot be re-fetched to learn who created it.
// team_name is resolved by the caller from ConfigStore.GetTeam so the accept
// page can render a human-readable team heading.
func publicInvitationView(i *tables.TableInvitation, teamName string, existingAccount, requiresCurrentPassword bool) map[string]any {
	if i == nil {
		return nil
	}
	return map[string]any{
		"team_id":                   i.TeamID,
		"team_name":                 teamName,
		"role_in_team":              i.RoleInTeam,
		"status":                    i.EffectiveStatus(time.Now().UTC()),
		"expires_at":                i.ExpiresAt.UTC().Format(time.RFC3339),
		"existing_account":          existingAccount,
		"requires_current_password": requiresCurrentPassword,
	}
}

// adminUserIDFromContext returns the canonical admin identifier for the
// current request. The legacy admin auth path doesn't store a UUID for
// the admin (it just sets IsLocalAdminContextKey = true), so we read
// AuthConfig.AdminUserName's literal value when the request is flagged
// as an admin request — that gives audit rows the actor name. When the
// auth middleware hasn't populated the flag (a route bypassed the
// chain, or the handler is mounted off an admin route that was never
// guarded) we return an empty string and the row records the absence —
// we never default to "system".
func (h *InvitationHandler) adminUserIDFromContext(ctx *fasthttp.RequestCtx) string {
	v, ok := ctx.UserValue(schemas.IsLocalAdminContextKey).(bool)
	if !ok || !v {
		return ""
	}
	cfg, err := h.store.GetAuthConfig(ctx)
	if err != nil || cfg == nil || cfg.AdminUserName == nil {
		return ""
	}
	return cfg.AdminUserName.GetValue()
}

// intFromQuery reads a positive integer query param, returning def when
// missing / unparseable. Used by the list endpoints to bound pagination.
func intFromQuery(ctx *fasthttp.RequestCtx, key string, def int) int {
	raw := string(ctx.QueryArgs().Peek(key))
	if raw == "" {
		return def
	}
	var v int
	if _, err := fmt.Sscanf(raw, "%d", &v); err != nil {
		return def
	}
	return v
}

func timeOrNil(t *time.Time) any {
	if t == nil {
		return nil
	}
	return t.UTC().Format(time.RFC3339)
}
