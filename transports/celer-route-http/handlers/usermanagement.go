package handlers

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/fasthttp/router"
	"github.com/google/uuid"
	"github.com/pin-gou/celer-route/core/schemas"
	"github.com/pin-gou/celer-route/framework/configstore"
	"github.com/pin-gou/celer-route/framework/configstore/tables"
	"github.com/pin-gou/celer-route/framework/extnotify"
	"github.com/pin-gou/celer-route/transports/celer-route-http/lib"
	"github.com/valyala/fasthttp"
)

// UserManagementHandler exposes the admin-side user CRUD endpoints
// (list / get / update / delete) plus the offboarding helper that
// disables every active VK owned by the targeted user. Routes match
// temp/team/01-identity/api.md §2.
//
// Phase 2 intentionally does NOT expose a "create user" admin endpoint —
// the only legitimate way to onboard a user is via the invitation flow
// (handlers/invitations.go). Manual creation would skip the email-based
// audit trail and would let admin bypass the user-invite state machine.
type UserManagementHandler struct {
	store         configstore.ConfigStore
	notifications *extnotify.Service
}

// SetNotificationService wires the external notification service used to queue
// transactional password-reset emails. Nil keeps transactional email disabled.
func (h *UserManagementHandler) SetNotificationService(svc *extnotify.Service) {
	if h != nil {
		h.notifications = svc
	}
}

// NewUserManagementHandler builds the handler. store must be non-nil.
func NewUserManagementHandler(store configstore.ConfigStore) *UserManagementHandler {
	return &UserManagementHandler{store: store}
}

// RegisterRoutes wires the user-management surface. disable-vks and the
// reset-password-token helper are also admin-only — they share the
// governance middleware chain. delete also cascades offboard so a
// single call replaces the "disable user + disable VKs" sequence that
// flows.md §4 documents.
func (h *UserManagementHandler) RegisterRoutes(r *router.Router, adminMW ...schemas.BifrostHTTPMiddleware) {
	r.GET("/api/governance/users", lib.ChainMiddlewares(h.listUsers, adminMW...))
	r.GET("/api/governance/users/{user_id}", lib.ChainMiddlewares(h.getUser, adminMW...))
	r.PUT("/api/governance/users/{user_id}", lib.ChainMiddlewares(h.updateUser, adminMW...))
	r.POST("/api/governance/users/{user_id}/disable", lib.ChainMiddlewares(h.disableUser, adminMW...))
	r.POST("/api/governance/users/{user_id}/disable-vks", lib.ChainMiddlewares(h.disableVks, adminMW...))
	r.POST("/api/governance/users/{user_id}/reset-password-token", lib.ChainMiddlewares(h.resetPasswordToken, adminMW...))
	r.DELETE("/api/governance/users/{user_id}", lib.ChainMiddlewares(h.deleteUser, adminMW...))
}

// listUsers handles GET /api/governance/users. Supports status / role
// filtering + pagination. We never expose password_hash (it's tagged
// json:"-" on the model) so even an unfiltered list cannot leak it.
func (h *UserManagementHandler) listUsers(ctx *fasthttp.RequestCtx) {
	status := string(ctx.QueryArgs().Peek("status"))
	role := string(ctx.QueryArgs().Peek("role"))
	search := strings.TrimSpace(string(ctx.QueryArgs().Peek("search")))
	if len(search) > 200 {
		search = search[:200]
	}
	limit := intFromQuery(ctx, "limit", 50)
	offset := intFromQuery(ctx, "offset", 0)
	if limit > 500 {
		limit = 500
	}
	if limit < 1 {
		limit = 50
	}
	rows, total, err := h.store.ListUsers(ctx, status, role, search, limit, offset)
	if err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to list users: %v", err))
		return
	}
	out := make([]map[string]any, 0, len(rows))
	for i := range rows {
		out = append(out, memberUserView(&rows[i]))
	}
	SendJSON(ctx, map[string]any{
		"users":  out,
		"total":  total,
		"limit":  limit,
		"offset": offset,
	})
}

// getUser handles GET /api/governance/users/:user_id. Returns the user
// record + their team memberships + their VKs (id + name only — VK
// values and provider key details are intentionally omitted to keep the
// "admin sees no Provider Key metadata in the user detail" contract
// from temp/team/01-identity/data-model.md §5.1).
func (h *UserManagementHandler) getUser(ctx *fasthttp.RequestCtx) {
	userID := ctx.UserValue("user_id").(string)
	if userID == "" {
		SendError(ctx, fasthttp.StatusBadRequest, "user_id is required")
		return
	}
	user, err := h.store.GetUserByID(ctx, userID)
	if err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to load user: %v", err))
		return
	}
	if user == nil {
		SendError(ctx, fasthttp.StatusNotFound, "User not found")
		return
	}
	memberships, err := h.store.GetUserTeamMemberships(ctx, userID)
	if err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to load team memberships: %v", err))
		return
	}

	// List VKs the user owns. We pull a lightweight summary (no provider
	// configs / no provider key details) so the boundary from data-model
	// §5.1 — "member-side views never expose Provider Key metadata" — is
	// preserved even when admin reads the user-detail page.
	vks, _, err := h.store.ListVirtualKeysByUserID(ctx, userID, 200, 0)

	// Resolve team names once so the detail page shows readable team names
	// instead of raw team ids. Lookup failures fall back to the id in the UI.
	teamIDs := make([]string, 0, len(memberships)+len(vks))
	for i := range memberships {
		teamIDs = append(teamIDs, memberships[i].TeamID)
	}
	for i := range vks {
		if vks[i].TeamID != nil && *vks[i].TeamID != "" {
			teamIDs = append(teamIDs, *vks[i].TeamID)
		}
	}
	teamNames := resolveTeamNamesByIDs(ctx, h.store, teamIDs)

	membershipViews := make([]map[string]any, 0, len(memberships))
	for i := range memberships {
		m := memberships[i]
		membershipViews = append(membershipViews, map[string]any{
			"team_id":      m.TeamID,
			"team_name":    teamNames[m.TeamID],
			"role_in_team": m.RoleInTeam,
			"status":       m.Status,
			"joined_at":    m.JoinedAt.UTC().Format(time.RFC3339),
		})
	}

	vkViews := make([]map[string]any, 0, len(vks))
	if err == nil {
		for i := range vks {
			vk := &vks[i]
			teamName := ""
			if vk.TeamID != nil {
				teamName = teamNames[*vk.TeamID]
			}
			vkViews = append(vkViews, map[string]any{
				"id":         vk.ID,
				"name":       vk.Name,
				"is_active":  vk.IsActiveValue(),
				"team_id":    vk.TeamID,
				"team_name":  teamName,
				"updated_at": vk.UpdatedAt.UTC().Format(time.RFC3339),
			})
		}
	}
	SendJSON(ctx, map[string]any{
		"user":         memberUserView(user),
		"memberships":  membershipViews,
		"virtual_keys": vkViews,
	})
}

// updateUser handles PUT /api/governance/users/:user_id. We allow
// display_name / role / status edits; email is intentionally NOT
// editable (changing email mid-lifecycle would break the
// invitation-by-email contract).
func (h *UserManagementHandler) updateUser(ctx *fasthttp.RequestCtx) {
	userID := ctx.UserValue("user_id").(string)
	if userID == "" {
		SendError(ctx, fasthttp.StatusBadRequest, "user_id is required")
		return
	}
	user, err := h.store.GetUserByID(ctx, userID)
	if err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to load user: %v", err))
		return
	}
	if user == nil {
		SendError(ctx, fasthttp.StatusNotFound, "User not found")
		return
	}
	oldRole := user.Role
	oldStatus := user.Status
	payload := struct {
		DisplayName *string `json:"display_name,omitempty"`
		Role        *string `json:"role,omitempty"`
		Status      *string `json:"status,omitempty"`
	}{}
	if err := json.Unmarshal(ctx.PostBody(), &payload); err != nil {
		SendError(ctx, fasthttp.StatusBadRequest, "Invalid request payload")
		return
	}
	if payload.DisplayName != nil {
		user.DisplayName = strings.TrimSpace(*payload.DisplayName)
	}
	if payload.Role != nil {
		switch *payload.Role {
		case tables.UserRoleAdmin, tables.UserRoleMember:
			user.Role = *payload.Role
		default:
			SendError(ctx, fasthttp.StatusBadRequest, "role must be admin or member")
			return
		}
	}
	wasDisabled := user.Status == tables.UserStatusDisabled
	if payload.Status != nil {
		switch *payload.Status {
		case tables.UserStatusPending, tables.UserStatusActive, tables.UserStatusDisabled:
			user.Status = *payload.Status
		default:
			SendError(ctx, fasthttp.StatusBadRequest, "status must be pending/active/disabled")
			return
		}
	}
	user.UpdatedAt = time.Now().UTC()
	// Flipping status to disabled uses the same atomic path as the disable
	// endpoint so the status flip and member-session revocation land together.
	if payload.Status != nil && *payload.Status == tables.UserStatusDisabled {
		if err := h.store.DisableUserAndRevokeSessions(ctx, user); err != nil {
			if errors.Is(err, configstore.ErrNotFound) {
				SendError(ctx, fasthttp.StatusNotFound, "User not found")
				return
			}
			SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to disable user: %v", err))
			return
		}
	} else {
		if err := h.store.UpdateUser(ctx, user); err != nil {
			SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to update user: %v", err))
			return
		}
		// Re-enabling must never resurrect old cookies. Disabling already
		// deletes member sessions, but accounts disabled before that fix (or
		// by another path) could still carry legacy rows — sweep them again
		// when flipping disabled -> active.
		if wasDisabled && payload.Status != nil && *payload.Status == tables.UserStatusActive {
			if err := h.store.DeleteMemberSessionsByUserID(ctx, user.ID); err != nil {
				SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to revoke member sessions: %v", err))
				return
			}
		}
	}
	actor := h.adminUserIDFromContext(ctx)
	if oldRole != user.Role {
		logAudit("user.role_change", auditActorAdmin, actor, auditOutcomeOK,
			"user_id", user.ID, "role", user.Role, "previous_role", oldRole)
		persistAuditEvent(ctx, h.store, auditEvent{
			ActorType:  auditActorAdmin,
			ActorID:    actor,
			Action:     "user.role_change",
			TargetType: "user",
			TargetID:   user.ID,
			Summary:    fmt.Sprintf("changed user role from %s to %s", oldRole, user.Role),
			Before:     map[string]any{"role": oldRole},
			After:      map[string]any{"role": user.Role, "user_id": user.ID, "email": user.Email},
		})
	}
	if payload.Status != nil && oldStatus != user.Status {
		logAudit("user.status_change", auditActorAdmin, actor, auditOutcomeOK,
			"user_id", user.ID, "status", user.Status, "previous_status", oldStatus)
		persistAuditEvent(ctx, h.store, auditEvent{
			ActorType:  auditActorAdmin,
			ActorID:    actor,
			Action:     "user.status_change",
			TargetType: "user",
			TargetID:   user.ID,
			Summary:    fmt.Sprintf("changed user status from %s to %s", oldStatus, user.Status),
			Before:     map[string]any{"status": oldStatus},
			After:      map[string]any{"status": user.Status, "user_id": user.ID, "email": user.Email},
		})
	}
	SendJSON(ctx, map[string]any{"user": memberUserView(user)})
}

// disableUser handles POST /api/governance/users/:user_id/disable. This
// flips status to 'disabled' but leaves VKs intact; admin can then
// separately call /disable-vks if they want to revoke the user's VKs
// too. Splitting the two actions lets admin stage an offboarding
// (disable first, then disable-vks after a grace period) without
// building a state machine into a single endpoint.
func (h *UserManagementHandler) disableUser(ctx *fasthttp.RequestCtx) {
	userID := ctx.UserValue("user_id").(string)
	if userID == "" {
		SendError(ctx, fasthttp.StatusBadRequest, "user_id is required")
		return
	}
	user, err := h.store.GetUserByID(ctx, userID)
	if err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to load user: %v", err))
		return
	}
	if user == nil {
		SendError(ctx, fasthttp.StatusNotFound, "User not found")
		return
	}
	user.Status = tables.UserStatusDisabled
	user.UpdatedAt = time.Now().UTC()
	actor := h.adminUserIDFromContext(ctx)
	// Status flip and member-session revocation are one atomic transaction:
	// disabling must invalidate existing member cookies immediately, and
	// re-enabling later must not resurrect them (the rows are already gone).
	if err := h.store.DisableUserAndRevokeSessions(ctx, user); err != nil {
		if errors.Is(err, configstore.ErrNotFound) {
			logAudit("user.disable", auditActorAdmin, actor, auditOutcomeFail, "user_id", userID, "reason", "not_found")
			SendError(ctx, fasthttp.StatusNotFound, "User not found")
			return
		}
		logAudit("user.disable", auditActorAdmin, actor, auditOutcomeFail, "user_id", userID, "reason", "update_failed")
		SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to disable user: %v", err))
		return
	}
	logAudit("user.disable", auditActorAdmin, actor, auditOutcomeOK, "user_id", user.ID)
	persistAuditEvent(ctx, h.store, auditEvent{
		ActorType:  auditActorAdmin,
		ActorID:    actor,
		Action:     "user.disable",
		TargetType: "user",
		TargetID:   user.ID,
		Summary:    fmt.Sprintf("disabled user %s", user.Email),
		Before:     map[string]any{"status": tables.UserStatusActive},
		After:      map[string]any{"status": tables.UserStatusDisabled, "user_id": user.ID, "email": user.Email},
	})
	SendJSON(ctx, map[string]any{"user": memberUserView(user)})
}

// disableVks handles POST /api/governance/users/:user_id/disable-vks.
// This is the offboarding step from flows.md §4. Provider keys are NOT
// touched — admin retains centralized control over the Provider Key
// pool, matching the boundary spelled out in data-model.md §5.1.
func (h *UserManagementHandler) disableVks(ctx *fasthttp.RequestCtx) {
	userID := ctx.UserValue("user_id").(string)
	if userID == "" {
		SendError(ctx, fasthttp.StatusBadRequest, "user_id is required")
		return
	}
	ids, err := h.store.DisableUserVKeys(ctx, userID)
	if err != nil {
		logAudit("user.disable_vks", auditActorAdmin, h.adminUserIDFromContext(ctx), auditOutcomeFail,
			"user_id", userID, "reason", "update_failed")
		SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to disable VKs: %v", err))
		return
	}
	actor := h.adminUserIDFromContext(ctx)
	logAudit("user.disable_vks", auditActorAdmin, actor, auditOutcomeOK,
		"user_id", userID, "disabled_count", fmt.Sprintf("%d", len(ids)))
	persistAuditEvent(ctx, h.store, auditEvent{
		ActorType: auditActorAdmin, ActorID: actor, Action: "user.disable_vks",
		TargetType: "user", TargetID: userID,
		Summary: fmt.Sprintf("disabled %d virtual key(s) owned by user", len(ids)),
		After:   map[string]any{"user_id": userID, "disabled_virtual_keys": ids, "count": len(ids)},
	})
	SendJSON(ctx, map[string]any{
		"disabled_virtual_key_ids": ids,
		"count":                    len(ids),
		"message":                  "All VKs owned by this user have been disabled",
	})
}

// resetPasswordToken handles POST /api/governance/users/:user_id/reset-password-token.
// Password resets are account-scoped and independent of team membership: an
// orphan user (no teams) can still receive a reset link, and the row is stored
// with purpose=password_reset (no team_id / role_in_team). The link points to
// the dedicated /reset-password/{token} accept page. When transactional email
// is configured the service queues an async email to the user's normalized
// email address; the response additive email_status/email_delivery fields
// report the delivery state. The token/link remain in the response as a
// manual copy fallback (never logged, audited or persisted on delivery rows).
func (h *UserManagementHandler) resetPasswordToken(ctx *fasthttp.RequestCtx) {
	userID := ctx.UserValue("user_id").(string)
	if userID == "" {
		SendError(ctx, fasthttp.StatusBadRequest, "user_id is required")
		return
	}
	user, err := h.store.GetUserByID(ctx, userID)
	if err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to load user: %v", err))
		return
	}
	if user == nil {
		SendError(ctx, fasthttp.StatusNotFound, "User not found")
		return
	}
	actor := h.adminUserIDFromContext(ctx)
	if user.Status == tables.UserStatusDisabled {
		logAudit("user.reset_password_token", auditActorAdmin, actor, auditOutcomeFail,
			"user_id", userID, "reason", "user_disabled")
		SendError(ctx, fasthttp.StatusConflict, "User account is disabled; re-enable the user before issuing a password reset token")
		return
	}
	now := time.Now().UTC()
	creator := actor
	inv := &tables.TableInvitation{
		ID:              uuid.New().String(),
		TeamID:          "",
		Email:           user.Email,
		Token:           uuid.New().String(),
		Purpose:         tables.InvitationPurposePasswordReset,
		RoleInTeam:      "",
		Status:          tables.InvitationStatusPending,
		CreatedByUserID: creator,
		ExpiresAt:       now.Add(tables.DefaultInvitationTTL),
		CreatedAt:       now,
		UpdatedAt:       now,
	}
	if err := h.store.CreateInvitation(ctx, inv); err != nil {
		logAudit("user.reset_password_token", auditActorAdmin, actor, auditOutcomeFail,
			"user_id", userID, "reason", "create_failed")
		SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to create reset token: %v", err))
		return
	}
	logAudit("user.reset_password_token", auditActorAdmin, actor, auditOutcomeOK,
		"user_id", userID, "invitation_id", inv.ID, "purpose", inv.Purpose)
	persistAuditEvent(ctx, h.store, auditEvent{
		ActorType:  auditActorAdmin,
		ActorID:    actor,
		Action:     "user.reset_password_token",
		TargetType: "user",
		TargetID:   userID,
		Summary:    fmt.Sprintf("issued password reset token for %s", user.Email),
		After:      map[string]any{"user_id": userID, "invitation_id": inv.ID, "purpose": inv.Purpose, "status": inv.Status},
	})
	emailStatus := enqueueInvitationEmailBestEffort(ctx, h.notifications, inv)
	SendJSONWithStatus(ctx, map[string]any{
		"token":          inv.Token,
		"link":           "/reset-password/" + inv.Token,
		"expires_at":     inv.ExpiresAt.UTC().Format(time.RFC3339),
		"purpose":        inv.Purpose,
		"message":        "Password reset token issued; share the link with the user if email delivery is not configured",
		"email_status":   emailStatus.Status,
		"email_delivery": emailDeliveryMapFromStatus(emailStatus),
	}, fasthttp.StatusCreated)
}

// deleteUser handles DELETE /api/governance/users/:user_id. We cascade
// disable VKs as part of the delete so the offboarding contract from
// flows.md §4 holds even when admin chooses the "drop the row" path.
// Hard-delete is intended for test data + accidental duplicates; real
// offboardings should prefer disable + disable-vks so audit history
// survives.
func (h *UserManagementHandler) deleteUser(ctx *fasthttp.RequestCtx) {
	userID := ctx.UserValue("user_id").(string)
	if userID == "" {
		SendError(ctx, fasthttp.StatusBadRequest, "user_id is required")
		return
	}
	if _, err := h.store.DisableUserVKeys(ctx, userID); err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to disable VKs: %v", err))
		return
	}
	if err := h.store.DeleteUser(ctx, userID); err != nil {
		logAudit("user.delete", auditActorAdmin, h.adminUserIDFromContext(ctx), auditOutcomeFail,
			"user_id", userID, "reason", "delete_failed")
		SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to delete user: %v", err))
		return
	}
	actor := h.adminUserIDFromContext(ctx)
	logAudit("user.delete", auditActorAdmin, actor, auditOutcomeOK, "user_id", userID)
	persistAuditEvent(ctx, h.store, auditEvent{
		ActorType: auditActorAdmin, ActorID: actor, Action: "user.delete",
		TargetType: "user", TargetID: userID,
		Summary: fmt.Sprintf("deleted user %s after disabling owned virtual keys", userID),
		After:   map[string]any{"user_id": userID, "outcome": auditOutcomeOK},
	})
	SendJSON(ctx, map[string]any{"deleted": userID})
}

// adminUserIDFromContext returns the canonical admin identifier for the
// current request. Same semantics as invitations.go / keyrequests.go:
// resolve AuthConfig.AdminUserName when the IsLocalAdminContextKey
// flag is set.
func (h *UserManagementHandler) adminUserIDFromContext(ctx *fasthttp.RequestCtx) string {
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
