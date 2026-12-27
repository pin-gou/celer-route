package handlers

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/fasthttp/router"
	"github.com/pin-gou/celer-route/core/schemas"
	"github.com/pin-gou/celer-route/framework/configstore"
	"github.com/pin-gou/celer-route/framework/configstore/tables"
	"github.com/pin-gou/celer-route/transports/celer-route-http/lib"
	"github.com/valyala/fasthttp"
)

// Member invitation inbox (J4). These endpoints let an already-authenticated
// member see team invitations addressed to their own email and accept/decline
// them without leaving the portal or proving a password again.
//
// Security boundaries:
//   - Every route sits behind MemberAuthMiddleware. Identity comes ONLY from
//     BifrostContextKeyMemberUserID; the handler re-loads the user and requires
//     status=active + a non-empty email.
//   - Invitations are matched by normalized (user.email, invitation.email) and
//     purpose=team_invite. Cross-email, wrong-purpose and missing ids all fold
//     to the same 404 so the inbox cannot probe other users' invitations.
//   - The response projection never contains token / link / email / raw
//     creator identifiers.
//   - Accept delegates to the shared AcceptTeamInvitation service from J1 with
//     SessionUserID set: an active account is confirmed by the member session,
//     its password hash and existing sessions are preserved, membership upsert
//     + last-owner guard + join_team cancellation + audit/notification reuse
//     the same state machine as the public token flow.

// RegisterMemberRoutes wires the member invitation inbox endpoints behind
// memberMW only (admin middleware is intentionally not chained).
func (h *InvitationHandler) RegisterMemberRoutes(r *router.Router, memberMW ...schemas.BifrostHTTPMiddleware) {
	r.GET("/api/member/invitations", lib.ChainMiddlewares(h.memberListInvitations, memberMW...))
	r.POST("/api/member/invitations/{id}/accept", lib.ChainMiddlewares(h.memberAcceptInvitation, memberMW...))
	r.POST("/api/member/invitations/{id}/decline", lib.ChainMiddlewares(h.memberDeclineInvitation, memberMW...))
}

// memberInvitationActor resolves the authenticated active member from the
// session context, writing an error response when the session/user is not
// usable. Middleware already enforces this for HTTP routes; the re-check keeps
// direct handler invocations safe and refuses disabled users / empty email.
func memberInvitationActor(ctx *fasthttp.RequestCtx, store configstore.ConfigStore) (*tables.TableUser, bool) {
	if store == nil {
		SendError(ctx, fasthttp.StatusServiceUnavailable, "Config store unavailable")
		return nil, false
	}
	userID, _ := ctx.UserValue(schemas.BifrostContextKeyMemberUserID).(string)
	userID = strings.TrimSpace(userID)
	if userID == "" {
		SendError(ctx, fasthttp.StatusUnauthorized, "Unauthorized")
		return nil, false
	}
	user, err := store.GetUserByID(ctx, userID)
	if err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to load user: %v", err))
		return nil, false
	}
	if user == nil || !user.IsActive() || strings.TrimSpace(user.Email) == "" {
		SendError(ctx, fasthttp.StatusUnauthorized, "Unauthorized")
		return nil, false
	}
	return user, true
}

func normalizedMemberEmail(raw string) string {
	return strings.ToLower(strings.TrimSpace(raw))
}

// loadOwnedMemberTeamInvitation loads an invitation by id and folds missing,
// cross-email, wrong-purpose rows into one 404. It does not mutate anything.
func loadOwnedMemberTeamInvitation(ctx *fasthttp.RequestCtx, store configstore.ConfigStore, id string, actor *tables.TableUser) (*tables.TableInvitation, bool) {
	id = strings.TrimSpace(id)
	if id == "" {
		SendError(ctx, fasthttp.StatusBadRequest, "invitation id is required")
		return nil, false
	}
	inv, err := store.GetInvitationByID(ctx, id)
	if err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to load invitation: %v", err))
		return nil, false
	}
	if inv == nil ||
		inv.EffectivePurpose() != tables.InvitationPurposeTeamInvite ||
		normalizedMemberEmail(inv.Email) == "" ||
		normalizedMemberEmail(inv.Email) != normalizedMemberEmail(actor.Email) {
		SendError(ctx, fasthttp.StatusNotFound, "Invitation not found")
		return nil, false
	}
	return inv, true
}

// resolveInvitationInviterView resolves the readable inviter label for the
// member inbox. Member-created invitations resolve to the creator's display
// name (falling back to their email); admin-created invitations resolve to
// the configured admin username when it matches the stored creator token,
// otherwise both degrade to an empty label + kind=unknown. Never returns
// credentials or any other admin config.
func resolveInvitationInviterView(ctx context.Context, store configstore.ConfigStore, creatorID string) map[string]any {
	fallback := map[string]any{"display_name": "", "kind": "unknown"}
	creatorID = strings.TrimSpace(creatorID)
	if creatorID == "" || store == nil {
		return fallback
	}
	if user, err := store.GetUserByID(ctx, creatorID); err == nil && user != nil {
		name := sanitizeNotificationLabel(user.DisplayName, 120)
		if name == "" {
			name = sanitizeNotificationLabel(user.Email, 120)
		}
		return map[string]any{"display_name": name, "kind": "member"}
	}
	if adminName, ok := resolveAdminUsernameForCreator(ctx, store, creatorID); ok {
		return map[string]any{"display_name": adminName, "kind": "admin"}
	}
	return fallback
}

func resolveAdminUsernameForCreator(ctx context.Context, store configstore.ConfigStore, creatorID string) (name string, ok bool) {
	if store == nil {
		return "", false
	}
	defer func() {
		if r := recover(); r != nil {
			name, ok = "", false
		}
	}()
	cfg, err := store.GetAuthConfig(ctx)
	if err != nil || cfg == nil || cfg.AdminUserName == nil {
		return "", false
	}
	raw := strings.TrimSpace(cfg.AdminUserName.GetValue())
	if raw == "" || !strings.EqualFold(raw, creatorID) {
		return "", false
	}
	label := sanitizeNotificationLabel(raw, 120)
	if label == "" {
		return "", false
	}
	return label, true
}

func memberInvitationView(inv *tables.TableInvitation, teamName string, inviter map[string]any, now time.Time) map[string]any {
	if inv == nil {
		return nil
	}
	usable := inv.IsUsable(now)
	if inviter == nil {
		inviter = map[string]any{"display_name": "", "kind": "unknown"}
	}
	return map[string]any{
		"id":           inv.ID,
		"team_id":      inv.TeamID,
		"team_name":    teamName,
		"role_in_team": inv.RoleInTeam,
		"inviter":      inviter,
		"status":       inv.EffectiveStatus(now),
		"actionable":   usable,
		"can_accept":   usable,
		"can_decline":  usable,
		"created_at":   inv.CreatedAt.UTC().Format(time.RFC3339),
		"expires_at":   inv.ExpiresAt.UTC().Format(time.RFC3339),
	}
}

// memberListInvitations handles GET /api/member/invitations. Default status
// is pending (actionable only); status=all returns every team_invite for the
// caller's email including terminal/effective-expired rows. Password-reset
// invitations and other users' invitations are never returned.
func (h *InvitationHandler) memberListInvitations(ctx *fasthttp.RequestCtx) {
	actor, ok := memberInvitationActor(ctx, h.store)
	if !ok {
		return
	}
	statusRaw := strings.ToLower(strings.TrimSpace(string(ctx.QueryArgs().Peek("status"))))
	status := tables.InvitationStatusPending
	switch statusRaw {
	case "", tables.InvitationStatusPending:
		status = tables.InvitationStatusPending
	case "all":
		status = ""
	case tables.InvitationStatusAccepted, tables.InvitationStatusDeclined, tables.InvitationStatusExpired, tables.InvitationStatusRevoked:
		status = statusRaw
	default:
		SendError(ctx, fasthttp.StatusBadRequest, "status must be pending, accepted, declined, expired, revoked, or all")
		return
	}
	limit := intFromQuery(ctx, "limit", 50)
	if limit < 1 {
		limit = 50
	}
	if limit > 200 {
		limit = 200
	}
	offset := intFromQuery(ctx, "offset", 0)
	if offset < 0 {
		offset = 0
	}

	rows, total, pendingCount, err := h.store.ListTeamInvitationsByEmail(ctx, actor.Email, status, limit, offset)
	if err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to list invitations: %v", err))
		return
	}
	now := time.Now().UTC()
	teamIDs := make([]string, 0, len(rows))
	seenTeam := make(map[string]struct{}, len(rows))
	for i := range rows {
		tid := rows[i].TeamID
		if _, seen := seenTeam[tid]; seen {
			continue
		}
		seenTeam[tid] = struct{}{}
		teamIDs = append(teamIDs, tid)
	}
	teamNames := resolveTeamNamesByIDs(ctx, h.store, teamIDs)
	inviters := make(map[string]map[string]any)
	out := make([]map[string]any, 0, len(rows))
	for i := range rows {
		inv := &rows[i]
		inviter, cached := inviters[inv.CreatedByUserID]
		if !cached {
			inviter = resolveInvitationInviterView(ctx, h.store, inv.CreatedByUserID)
			inviters[inv.CreatedByUserID] = inviter
		}
		out = append(out, memberInvitationView(inv, teamNames[inv.TeamID], inviter, now))
	}
	SendJSON(ctx, map[string]any{
		"invitations":   out,
		"total":         total,
		"pending_count": pendingCount,
		"limit":         limit,
		"offset":        offset,
	})
}

// memberAcceptInvitation handles POST /api/member/invitations/{id}/accept.
// The invitation must belong to the authenticated member's normalized email;
// acceptance delegates to AcceptTeamInvitation with SessionUserID so active
// accounts are confirmed by the session without touching password or sessions.
func (h *InvitationHandler) memberAcceptInvitation(ctx *fasthttp.RequestCtx) {
	actor, ok := memberInvitationActor(ctx, h.store)
	if !ok {
		return
	}
	invID := valueFromUserValue(ctx.UserValue("id"))
	inv, ok := loadOwnedMemberTeamInvitation(ctx, h.store, invID, actor)
	if !ok {
		return
	}

	result, err := AcceptTeamInvitation(ctx, h.store, TeamInvitationAcceptRequest{
		Token:         inv.Token,
		SessionUserID: actor.ID,
	})
	if err != nil {
		var policyErr *PasswordPolicyError
		switch {
		case errors.Is(err, ErrTeamInvitationNotFound),
			errors.Is(err, ErrTeamInvitationNotUsable):
			logAudit("invitation.accept", auditActorMember, actor.ID, auditOutcomeFail,
				"invitation_id", inv.ID, "reason", "not_usable")
			persistAuditEvent(ctx, h.store, auditEvent{
				ActorType: auditActorMember, ActorID: actor.ID, Action: "invitation.accept",
				TargetType: "invitation", TargetID: inv.ID, TeamID: inv.TeamID,
				Summary: "invitation acceptance rejected: not usable",
				After:   map[string]any{"invitation_id": inv.ID, "team_id": inv.TeamID, "purpose": inv.EffectivePurpose(), "outcome": auditOutcomeFail, "reason": "not_usable"},
			})
			SendError(ctx, fasthttp.StatusGone, "Invitation is no longer valid")
		case errors.Is(err, ErrTeamInvitationUserDisabled):
			logAudit("invitation.accept", auditActorMember, actor.ID, auditOutcomeFail,
				"invitation_id", inv.ID, "reason", "user_disabled")
			persistAuditEvent(ctx, h.store, auditEvent{
				ActorType: auditActorMember, ActorID: actor.ID, Action: "invitation.accept",
				TargetType: "invitation", TargetID: inv.ID, TeamID: inv.TeamID,
				Summary: "invitation acceptance rejected: user disabled",
				After:   map[string]any{"invitation_id": inv.ID, "team_id": inv.TeamID, "purpose": inv.EffectivePurpose(), "outcome": auditOutcomeFail, "reason": "user_disabled"},
			})
			SendError(ctx, fasthttp.StatusConflict, "User account is disabled")
		case errors.Is(err, ErrTeamInvitationPasswordRequired),
			errors.Is(err, ErrTeamInvitationPasswordNotAllowed),
			errors.Is(err, ErrTeamInvitationExistingAccountRequired),
			errors.Is(err, ErrTeamInvitationCurrentPasswordIncorrect):
			logAudit("invitation.accept", auditActorMember, actor.ID, auditOutcomeFail,
				"invitation_id", inv.ID, "reason", "verification_required")
			persistAuditEvent(ctx, h.store, auditEvent{
				ActorType: auditActorMember, ActorID: actor.ID, Action: "invitation.accept",
				TargetType: "invitation", TargetID: inv.ID, TeamID: inv.TeamID,
				Summary: "invitation acceptance rejected: verification required",
				After:   map[string]any{"invitation_id": inv.ID, "team_id": inv.TeamID, "purpose": inv.EffectivePurpose(), "outcome": auditOutcomeFail, "reason": "verification_required"},
			})
			SendError(ctx, fasthttp.StatusBadRequest, "Could not verify invitation ownership for this member session")
		case errors.As(err, &policyErr):
			SendError(ctx, fasthttp.StatusBadRequest, policyErr.Error())
		case errors.Is(err, configstore.ErrLastTeamOwner):
			logAudit("invitation.accept", auditActorMember, actor.ID, auditOutcomeFail,
				"invitation_id", inv.ID, "reason", "last_team_owner")
			persistAuditEvent(ctx, h.store, auditEvent{
				ActorType: auditActorMember, ActorID: actor.ID, Action: "invitation.accept",
				TargetType: "invitation", TargetID: inv.ID, TeamID: inv.TeamID,
				Summary: "invitation acceptance rejected: last active team owner",
				After:   map[string]any{"invitation_id": inv.ID, "team_id": inv.TeamID, "purpose": inv.EffectivePurpose(), "outcome": auditOutcomeFail, "reason": "last_team_owner"},
			})
			SendError(ctx, fasthttp.StatusConflict, "Cannot demote the last active team owner; promote another member to owner first")
		default:
			logAudit("invitation.accept", auditActorMember, actor.ID, auditOutcomeFail,
				"invitation_id", inv.ID, "reason", "accept_failed")
			persistAuditEvent(ctx, h.store, auditEvent{
				ActorType: auditActorMember, ActorID: actor.ID, Action: "invitation.accept",
				TargetType: "invitation", TargetID: inv.ID, TeamID: inv.TeamID,
				Summary: "invitation acceptance failed",
				After:   map[string]any{"invitation_id": inv.ID, "team_id": inv.TeamID, "purpose": inv.EffectivePurpose(), "outcome": auditOutcomeFail, "reason": "accept_failed"},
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
		"invitation_id", result.Invitation.ID, "team_id", result.Invitation.TeamID, "role", result.Invitation.RoleInTeam,
		"accepted_via", result.AcceptedVia)
	persistAuditEvent(ctx, h.store, auditEvent{
		ActorType: auditActorMember, ActorID: result.User.ID, Action: "invitation.accept",
		TargetType: "invitation", TargetID: result.Invitation.ID, TeamID: result.Invitation.TeamID,
		Summary: fmt.Sprintf("accepted invitation for team %s as %s via member inbox", result.Invitation.TeamID, result.Invitation.RoleInTeam),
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
	reloadTeamMemberQuota(ctx, h.governanceManager, result.Invitation.TeamID, result.User.ID, "accepting invitation from member inbox")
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

// memberDeclineInvitation handles POST /api/member/invitations/{id}/decline.
// Ownership folds missing/cross-email/wrong-purpose rows to 404; non-usable
// (expired, accepted, declined, revoked) rows map to 410 via the shared store
// transaction. Notifications reuse the existing invitation.declined fan-out.
func (h *InvitationHandler) memberDeclineInvitation(ctx *fasthttp.RequestCtx) {
	actor, ok := memberInvitationActor(ctx, h.store)
	if !ok {
		return
	}
	invID := valueFromUserValue(ctx.UserValue("id"))
	inv, ok := loadOwnedMemberTeamInvitation(ctx, h.store, invID, actor)
	if !ok {
		return
	}
	declined, err := h.store.DeclineInvitation(ctx, inv.Token, time.Now().UTC())
	if err != nil {
		switch {
		case errors.Is(err, configstore.ErrInvitationNotFound),
			errors.Is(err, configstore.ErrInvitationNotUsable):
			logAudit("invitation.decline", auditActorMember, actor.ID, auditOutcomeFail,
				"invitation_id", inv.ID, "reason", "not_usable")
			persistAuditEvent(ctx, h.store, auditEvent{
				ActorType: auditActorMember, ActorID: actor.ID, Action: "invitation.decline",
				TargetType: "invitation", TargetID: inv.ID, TeamID: inv.TeamID,
				Summary: "invitation decline rejected: not usable",
				After:   map[string]any{"invitation_id": inv.ID, "team_id": inv.TeamID, "purpose": inv.EffectivePurpose(), "outcome": auditOutcomeFail, "reason": "not_usable"},
			})
			SendError(ctx, fasthttp.StatusGone, "Invitation is no longer valid")
		default:
			logAudit("invitation.decline", auditActorMember, actor.ID, auditOutcomeFail,
				"invitation_id", inv.ID, "reason", "decline_failed")
			SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to decline invitation: %v", err))
		}
		return
	}
	if declined == nil {
		declined = inv
	}
	logAudit("invitation.decline", auditActorMember, actor.ID, auditOutcomeOK,
		"invitation_id", declined.ID, "team_id", declined.TeamID)
	persistAuditEvent(ctx, h.store, auditEvent{
		ActorType: auditActorMember, ActorID: actor.ID, Action: "invitation.decline",
		TargetType: "invitation", TargetID: declined.ID, TeamID: declined.TeamID,
		Summary: fmt.Sprintf("declined invitation for team %s via member inbox", declined.TeamID),
		After:   map[string]any{"invitation_id": declined.ID, "team_id": declined.TeamID, "status": tables.InvitationStatusDeclined, "purpose": declined.EffectivePurpose()},
	})
	notifyInvitationDeclinedBestEffort(ctx, h.store, declined)
	SendJSON(ctx, map[string]any{
		"message": "Invitation declined",
		"team_id": declined.TeamID,
		"status":  tables.InvitationStatusDeclined,
	})
}
