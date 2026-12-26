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
	"github.com/pin-gou/celer-route/framework/auth"
	"github.com/pin-gou/celer-route/framework/configstore"
	"github.com/pin-gou/celer-route/framework/configstore/tables"
	"github.com/pin-gou/celer-route/transports/celer-route-http/lib"
	"github.com/valyala/fasthttp"
)

// AdminUsersHandler exposes platform-admin-only management for admin_users.
//
//	GET    /api/admin-users
//	POST   /api/admin-users
//	PUT    /api/admin-users/{id}
//	POST   /api/admin-users/{id}/reset-password
//	DELETE /api/admin-users/{id}
type AdminUsersHandler struct {
	store configstore.ConfigStore
}

func NewAdminUsersHandler(store configstore.ConfigStore) *AdminUsersHandler {
	return &AdminUsersHandler{store: store}
}

func (h *AdminUsersHandler) RegisterRoutes(r *router.Router, adminMW ...schemas.BifrostHTTPMiddleware) {
	r.GET("/api/admin-users", lib.ChainMiddlewares(h.list, adminMW...))
	r.POST("/api/admin-users", lib.ChainMiddlewares(h.create, adminMW...))
	r.PUT("/api/admin-users/{id}", lib.ChainMiddlewares(h.update, adminMW...))
	r.POST("/api/admin-users/{id}/reset-password", lib.ChainMiddlewares(h.resetPassword, adminMW...))
	r.DELETE("/api/admin-users/{id}", lib.ChainMiddlewares(h.delete, adminMW...))
}

func adminUserView(u *tables.TableAdminUser) map[string]any {
	if u == nil {
		return nil
	}
	var lastLogin any
	if u.LastLoginAt != nil {
		lastLogin = u.LastLoginAt.UTC().Format(time.RFC3339)
	}
	return map[string]any{
		"id":            u.ID,
		"username":      u.Username,
		"display_name":  u.DisplayName,
		"role":          u.Role,
		"status":        u.Status,
		"totp_enabled":  u.TOTPEnabled,
		"last_login_at": lastLogin,
		"created_at":    u.CreatedAt.UTC().Format(time.RFC3339),
		"updated_at":    u.UpdatedAt.UTC().Format(time.RFC3339),
	}
}

func adminUserSafeSnapshot(u *tables.TableAdminUser) map[string]any {
	if u == nil {
		return nil
	}
	return map[string]any{
		"username":     u.Username,
		"display_name": u.DisplayName,
		"role":         u.Role,
		"status":       u.Status,
		"totp_enabled": u.TOTPEnabled,
	}
}

func (h *AdminUsersHandler) list(ctx *fasthttp.RequestCtx) {
	if h.store == nil {
		SendError(ctx, fasthttp.StatusServiceUnavailable, "Config store unavailable")
		return
	}
	limit := intFromQuery(ctx, "limit", 50)
	offset := intFromQuery(ctx, "offset", 0)
	if limit < 1 {
		limit = 50
	}
	if limit > 200 {
		limit = 200
	}
	if offset < 0 {
		offset = 0
	}
	role := strings.TrimSpace(string(ctx.QueryArgs().Peek("role")))
	if role != "" && !tables.AdminRoleValid(role) {
		SendError(ctx, fasthttp.StatusBadRequest, "Invalid role")
		return
	}
	status := strings.TrimSpace(string(ctx.QueryArgs().Peek("status")))
	if status != "" && !tables.AdminStatusValid(status) {
		SendError(ctx, fasthttp.StatusBadRequest, "Invalid status")
		return
	}
	users, total, err := h.store.ListAdminUsers(ctx, configstore.AdminUserQueryParams{
		Search: strings.TrimSpace(string(ctx.QueryArgs().Peek("search"))),
		Role:   role,
		Status: status,
		Limit:  limit,
		Offset: offset,
	})
	if err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to list admin users: %v", err))
		return
	}
	out := make([]map[string]any, 0, len(users))
	for i := range users {
		out = append(out, adminUserView(&users[i]))
	}
	SendJSON(ctx, map[string]any{
		"admin_users": out,
		"total":       total,
		"limit":       limit,
		"offset":      offset,
	})
}

func (h *AdminUsersHandler) create(ctx *fasthttp.RequestCtx) {
	if h.store == nil {
		SendError(ctx, fasthttp.StatusServiceUnavailable, "Config store unavailable")
		return
	}
	payload := struct {
		Username    string `json:"username"`
		Email       string `json:"email"`
		DisplayName string `json:"display_name"`
		Password    string `json:"password"`
		Role        string `json:"role"`
		Status      string `json:"status"`
	}{}
	if err := json.Unmarshal(ctx.PostBody(), &payload); err != nil {
		SendError(ctx, fasthttp.StatusBadRequest, "Invalid request payload")
		return
	}
	identifier := payload.Username
	if strings.TrimSpace(identifier) == "" {
		identifier = payload.Email
	}
	username := tables.NormalizeAdminUsername(identifier)
	if username == "" {
		SendError(ctx, fasthttp.StatusBadRequest, "username or email is required")
		return
	}
	if strings.ContainsAny(username, " \t\r\n") || len(username) > 320 {
		SendError(ctx, fasthttp.StatusBadRequest, "username is invalid")
		return
	}
	role := strings.TrimSpace(payload.Role)
	if role == "" {
		SendError(ctx, fasthttp.StatusBadRequest, "role is required")
		return
	}
	if !tables.AdminRoleValid(role) {
		SendError(ctx, fasthttp.StatusBadRequest, "role must be one of platform-admin, operator, finance, auditor")
		return
	}
	status := strings.TrimSpace(payload.Status)
	if status == "" {
		status = tables.AdminStatusActive
	}
	if !tables.AdminStatusValid(status) {
		SendError(ctx, fasthttp.StatusBadRequest, "status must be one of active, disabled")
		return
	}
	if failures := auth.GetPasswordPolicyFailures(payload.Password); len(failures) > 0 {
		SendError(ctx, fasthttp.StatusBadRequest, "Password does not satisfy policy: "+strings.Join(failures, ", "))
		return
	}
	existing, err := h.store.GetAdminUserByUsername(ctx, username)
	if err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, "Failed to check existing administrator account")
		return
	}
	if existing != nil {
		SendError(ctx, fasthttp.StatusConflict, "Administrator account already exists")
		return
	}
	user := &tables.TableAdminUser{
		ID:          uuid.NewString(),
		Username:    username,
		DisplayName: strings.TrimSpace(payload.DisplayName),
		Role:        role,
		Status:      status,
	}
	if err := user.SetPassword(payload.Password); err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, "Failed to hash password")
		return
	}
	if err := h.store.CreateAdminUser(ctx, user); err != nil {
		if errors.Is(err, configstore.ErrAlreadyExists) {
			SendError(ctx, fasthttp.StatusConflict, "Administrator account already exists")
			return
		}
		SendError(ctx, fasthttp.StatusInternalServerError, "Failed to create administrator account")
		return
	}
	actorID, usernameActor, actorRole, _ := auditAdminActorIdentity(ctx, h.store)
	persistAuditEvent(ctx, h.store, auditEvent{
		ActorType:  tables.AuditActorTypeAdmin,
		ActorID:    actorID,
		ActorEmail: usernameActor,
		Action:     "admin_user.create",
		TargetType: "admin_user",
		TargetID:   user.ID,
		Summary:    "created administrator account",
		After: map[string]any{
			"username":     user.Username,
			"display_name": user.DisplayName,
			"role":         user.Role,
			"status":       user.Status,
			"actor_role":   actorRole,
		},
	})
	SendJSONWithStatus(ctx, map[string]any{
		"message":    "Administrator account created",
		"admin_user": adminUserView(user),
	}, fasthttp.StatusCreated)
}

func (h *AdminUsersHandler) update(ctx *fasthttp.RequestCtx) {
	if h.store == nil {
		SendError(ctx, fasthttp.StatusServiceUnavailable, "Config store unavailable")
		return
	}
	id := strings.TrimSpace(valueFromUserValue(ctx.UserValue("id")))
	if id == "" {
		SendError(ctx, fasthttp.StatusBadRequest, "id is required")
		return
	}
	payload := struct {
		DisplayName *string `json:"display_name"`
		Role        *string `json:"role"`
		Status      *string `json:"status"`
	}{}
	if err := json.Unmarshal(ctx.PostBody(), &payload); err != nil {
		SendError(ctx, fasthttp.StatusBadRequest, "Invalid request payload")
		return
	}
	if payload.DisplayName == nil && payload.Role == nil && payload.Status == nil {
		SendError(ctx, fasthttp.StatusBadRequest, "No updatable fields supplied")
		return
	}
	existing, err := h.store.GetAdminUserByID(ctx, id)
	if err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, "Failed to load administrator account")
		return
	}
	if existing == nil {
		SendError(ctx, fasthttp.StatusNotFound, "Administrator account not found")
		return
	}
	before := adminUserSafeSnapshot(existing)
	if payload.DisplayName != nil {
		existing.DisplayName = strings.TrimSpace(*payload.DisplayName)
	}
	if payload.Role != nil {
		role := strings.TrimSpace(*payload.Role)
		if !tables.AdminRoleValid(role) {
			SendError(ctx, fasthttp.StatusBadRequest, "role must be one of platform-admin, operator, finance, auditor")
			return
		}
		existing.Role = role
	}
	if payload.Status != nil {
		status := strings.TrimSpace(*payload.Status)
		if !tables.AdminStatusValid(status) {
			SendError(ctx, fasthttp.StatusBadRequest, "status must be one of active, disabled")
			return
		}
		existing.Status = status
	}
	if err := h.store.UpdateAdminUserWithPlatformAdminGuard(ctx, existing); err != nil {
		switch {
		case errors.Is(err, configstore.ErrLastPlatformAdmin):
			SendError(ctx, fasthttp.StatusConflict, "Cannot disable or demote the last active platform-admin")
			return
		case errors.Is(err, configstore.ErrNotFound):
			SendError(ctx, fasthttp.StatusNotFound, "Administrator account not found")
			return
		default:
			SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to update administrator account: %v", err))
			return
		}
	}
	actorID, usernameActor, actorRole, _ := auditAdminActorIdentity(ctx, h.store)
	after := adminUserSafeSnapshot(existing)
	after["actor_role"] = actorRole
	persistAuditEvent(ctx, h.store, auditEvent{
		ActorType:  tables.AuditActorTypeAdmin,
		ActorID:    actorID,
		ActorEmail: usernameActor,
		Action:     "admin_user.update",
		TargetType: "admin_user",
		TargetID:   existing.ID,
		Summary:    "updated administrator account",
		Before:     before,
		After:      after,
	})
	SendJSON(ctx, map[string]any{
		"message":    "Administrator account updated",
		"admin_user": adminUserView(existing),
	})
}

func (h *AdminUsersHandler) resetPassword(ctx *fasthttp.RequestCtx) {
	if h.store == nil {
		SendError(ctx, fasthttp.StatusServiceUnavailable, "Config store unavailable")
		return
	}
	id := strings.TrimSpace(valueFromUserValue(ctx.UserValue("id")))
	if id == "" {
		SendError(ctx, fasthttp.StatusBadRequest, "id is required")
		return
	}
	payload := struct {
		Password string `json:"password"`
		Generate bool   `json:"generate"`
	}{}
	if len(ctx.PostBody()) > 0 {
		if err := json.Unmarshal(ctx.PostBody(), &payload); err != nil {
			SendError(ctx, fasthttp.StatusBadRequest, "Invalid request payload")
			return
		}
	}
	existing, err := h.store.GetAdminUserByID(ctx, id)
	if err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, "Failed to load administrator account")
		return
	}
	if existing == nil {
		SendError(ctx, fasthttp.StatusNotFound, "Administrator account not found")
		return
	}
	newPassword := strings.TrimSpace(payload.Password)
	generated := false
	if newPassword == "" || payload.Generate {
		pwd, genErr := generatePolicyCompliantPassword()
		if genErr != nil {
			SendError(ctx, fasthttp.StatusInternalServerError, "Failed to generate temporary password")
			return
		}
		newPassword = pwd
		generated = true
	} else if failures := auth.GetPasswordPolicyFailures(newPassword); len(failures) > 0 {
		SendError(ctx, fasthttp.StatusBadRequest, "Password does not satisfy policy: "+strings.Join(failures, ", "))
		return
	}
	if err := existing.SetPassword(newPassword); err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, "Failed to hash password")
		return
	}
	if err := h.store.UpdateAdminUser(ctx, existing); err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to reset password: %v", err))
		return
	}
	revokedErr := deleteAdminSessionsByAdminUserIDSafe(h.store, ctx, existing.ID)
	if revokedErr != nil && logger != nil {
		logger.Warn("failed to revoke admin sessions after password reset: %v", revokedErr)
	}
	actorID, usernameActor, actorRole, _ := auditAdminActorIdentity(ctx, h.store)
	persistAuditEvent(ctx, h.store, auditEvent{
		ActorType:  tables.AuditActorTypeAdmin,
		ActorID:    actorID,
		ActorEmail: usernameActor,
		Action:     "admin_user.reset_password",
		TargetType: "admin_user",
		TargetID:   existing.ID,
		Summary:    "reset administrator password",
		Before:     adminUserSafeSnapshot(existing),
		After: map[string]any{
			"username":           existing.Username,
			"role":               existing.Role,
			"status":             existing.Status,
			"password_generated": generated,
			"actor_role":         actorRole,
		},
	})
	resp := map[string]any{
		"message": "Administrator password reset; sessions revoked",
		"revoked": revokedErr == nil,
	}
	if generated {
		resp["temporary_password"] = newPassword
	}
	SendJSON(ctx, resp)
}

func (h *AdminUsersHandler) delete(ctx *fasthttp.RequestCtx) {
	if h.store == nil {
		SendError(ctx, fasthttp.StatusServiceUnavailable, "Config store unavailable")
		return
	}
	id := strings.TrimSpace(valueFromUserValue(ctx.UserValue("id")))
	if id == "" {
		SendError(ctx, fasthttp.StatusBadRequest, "id is required")
		return
	}
	existing, err := h.store.GetAdminUserByID(ctx, id)
	if err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, "Failed to load administrator account")
		return
	}
	if existing == nil {
		SendError(ctx, fasthttp.StatusNotFound, "Administrator account not found")
		return
	}
	if err := h.store.DeleteAdminUser(ctx, id); err != nil {
		switch {
		case errors.Is(err, configstore.ErrLastPlatformAdmin):
			SendError(ctx, fasthttp.StatusConflict, "Cannot delete the last active platform-admin")
			return
		case errors.Is(err, configstore.ErrNotFound):
			SendError(ctx, fasthttp.StatusNotFound, "Administrator account not found")
			return
		default:
			SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to delete administrator account: %v", err))
			return
		}
	}
	actorID, usernameActor, actorRole, _ := auditAdminActorIdentity(ctx, h.store)
	persistAuditEvent(ctx, h.store, auditEvent{
		ActorType:  tables.AuditActorTypeAdmin,
		ActorID:    actorID,
		ActorEmail: usernameActor,
		Action:     "admin_user.delete",
		TargetType: "admin_user",
		TargetID:   existing.ID,
		Summary:    "deleted administrator account",
		Before:     adminUserSafeSnapshot(existing),
		After: map[string]any{
			"username":   existing.Username,
			"actor_role": actorRole,
		},
	})
	SendJSON(ctx, map[string]any{"message": "Administrator account deleted"})
}
