package handlers

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/fasthttp/router"
	"github.com/pin-gou/celer-route/core/schemas"
	"github.com/pin-gou/celer-route/framework/auth"
	"github.com/pin-gou/celer-route/framework/configstore"
	"github.com/pin-gou/celer-route/framework/configstore/tables"
	"github.com/pin-gou/celer-route/transports/celer-route-http/lib"
	"github.com/valyala/fasthttp"
)

const memberDisplayNameMaxRunes = 100

// MemberAccountHandler exposes member self-service account endpoints:
// updating the profile display name, changing the password, and signing out
// of every device. All three routes sit behind MemberAuthMiddleware only (no
// admin AuthMiddleware), matching the rest of /api/member/*.
type MemberAccountHandler struct {
	store configstore.ConfigStore
}

// NewMemberAccountHandler builds the handler. store must be non-nil.
func NewMemberAccountHandler(store configstore.ConfigStore) *MemberAccountHandler {
	return &MemberAccountHandler{store: store}
}

// RegisterRoutes wires the member account endpoints onto the router. The
// server passes MemberAuthMiddleware so every route is member-session gated.
func (h *MemberAccountHandler) RegisterRoutes(r *router.Router, memberMW ...schemas.BifrostHTTPMiddleware) {
	r.PUT("/api/member/me", lib.ChainMiddlewares(h.updateProfile, memberMW...))
	r.POST("/api/member/me/password", lib.ChainMiddlewares(h.changePassword, memberMW...))
	r.POST("/api/member/me/logout-all", lib.ChainMiddlewares(h.logoutAll, memberMW...))
}

// memberAccountUserID reads the authenticated member user id placed on the
// context by MemberAuthMiddleware. Handlers must never trust a user id from
// the request body — identity comes only from the validated session.
func memberAccountUserID(ctx *fasthttp.RequestCtx) string {
	raw, ok := ctx.UserValue(schemas.BifrostContextKeyMemberUserID).(string)
	if !ok || raw == "" {
		return ""
	}
	return raw
}

// updateProfile handles PUT /api/member/me. Only display_name is editable;
// email / role / status are intentionally ignored if supplied in the body so
// a member can never escalate their own privileges.
func (h *MemberAccountHandler) updateProfile(ctx *fasthttp.RequestCtx) {
	if h.store == nil {
		SendError(ctx, fasthttp.StatusServiceUnavailable, "Member account management is not available")
		return
	}
	userID := memberAccountUserID(ctx)
	if userID == "" {
		SendError(ctx, fasthttp.StatusUnauthorized, "Unauthorized")
		return
	}
	payload := struct {
		DisplayName string `json:"display_name"`
	}{}
	if err := json.Unmarshal(ctx.PostBody(), &payload); err != nil {
		SendError(ctx, fasthttp.StatusBadRequest, "Invalid request payload")
		return
	}
	displayName := strings.TrimSpace(payload.DisplayName)
	if displayName == "" {
		SendError(ctx, fasthttp.StatusBadRequest, "display_name is required")
		return
	}
	if utf8.RuneCountInString(displayName) > memberDisplayNameMaxRunes {
		SendError(ctx, fasthttp.StatusBadRequest, fmt.Sprintf("display_name must be at most %d characters", memberDisplayNameMaxRunes))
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
	user.DisplayName = displayName
	user.UpdatedAt = time.Now().UTC()
	if err := h.store.UpdateUser(ctx, user); err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to update user: %v", err))
		return
	}
	SendJSON(ctx, map[string]any{"user": memberUserView(user)})
}

// changePassword handles POST /api/member/me/password. It verifies the
// current password with bcrypt, stores the new hash, revokes every member
// session owned by this user, and clears the cookie so the caller is forced
// to sign in again with the new password.
//
// Legacy member sessions minted before sessions.user_id existed cannot be
// matched by DeleteMemberSessionsByUserID (their user_id is NULL); they
// remain valid until their 30-day lifetime expires. The current browser's
// cookie is cleared immediately regardless.
func (h *MemberAccountHandler) changePassword(ctx *fasthttp.RequestCtx) {
	if h.store == nil {
		SendError(ctx, fasthttp.StatusServiceUnavailable, "Member account management is not available")
		return
	}
	userID := memberAccountUserID(ctx)
	if userID == "" {
		SendError(ctx, fasthttp.StatusUnauthorized, "Unauthorized")
		return
	}
	payload := struct {
		CurrentPassword string `json:"current_password"`
		NewPassword     string `json:"new_password"`
	}{}
	if err := json.Unmarshal(ctx.PostBody(), &payload); err != nil {
		SendError(ctx, fasthttp.StatusBadRequest, "Invalid request payload")
		return
	}
	if strings.TrimSpace(payload.CurrentPassword) == "" {
		SendError(ctx, fasthttp.StatusBadRequest, "current_password is required")
		return
	}
	if strings.TrimSpace(payload.NewPassword) == "" {
		SendError(ctx, fasthttp.StatusBadRequest, "new_password is required")
		return
	}
	if failures := auth.GetPasswordPolicyFailures(payload.NewPassword); len(failures) > 0 {
		SendError(ctx, fasthttp.StatusBadRequest, fmt.Sprintf("new_password must include %s", strings.Join(failures, ", ")))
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
	ok, err := user.VerifyPassword(payload.CurrentPassword)
	if err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, "Failed to verify password")
		return
	}
	if !ok {
		// 400 rather than 401: the session is still valid, only the supplied
		// current password is wrong, and the SPA's global 401 handler would
		// otherwise bounce the member back to the login screen.
		logAudit("member.password_change", auditActorMember, user.ID, auditOutcomeFail, "reason", "current_password_incorrect")
		persistAuditEvent(ctx, h.store, auditEvent{
			ActorType: auditActorMember, ActorID: user.ID, Action: "member.password_change",
			TargetType: "user", TargetID: user.ID, Summary: "member password change rejected: current password incorrect",
			After: map[string]any{"user_id": user.ID, "outcome": auditOutcomeFail, "reason": "current_password_incorrect"},
		})
		SendError(ctx, fasthttp.StatusBadRequest, "Current password is incorrect")
		return
	}
	if err := user.SetPassword(payload.NewPassword); err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to hash password: %v", err))
		return
	}

	// Revoke sessions before persisting the new hash: if revocation fails we
	// abort with the old password still intact so the member can retry. If
	// the subsequent user update fails the sessions are gone but the old
	// password still works — safe on both failure edges.
	if err := h.store.DeleteMemberSessionsByUserID(ctx, user.ID); err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to revoke member sessions: %v", err))
		return
	}
	user.UpdatedAt = time.Now().UTC()
	if err := h.store.UpdateUser(ctx, user); err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to update password: %v", err))
		return
	}

	MemberClearCookie(ctx)
	logAudit("member.password_change", auditActorMember, user.ID, auditOutcomeOK)
	persistAuditEvent(ctx, h.store, auditEvent{
		ActorType: auditActorMember, ActorID: user.ID, Action: "member.password_change",
		TargetType: "user", TargetID: user.ID, Summary: "member changed password and revoked existing member sessions",
		After: map[string]any{"user_id": user.ID, "outcome": auditOutcomeOK, "revoked_count": 0, "session_kind": tables.SessionKindMember},
	})
	SendJSON(ctx, map[string]any{"message": "Password changed successfully"})
}

// logoutAll handles POST /api/member/me/logout-all. It revokes every
// member-kind session owned by the caller and clears the browser cookie.
func (h *MemberAccountHandler) logoutAll(ctx *fasthttp.RequestCtx) {
	if h.store == nil {
		SendError(ctx, fasthttp.StatusServiceUnavailable, "Member account management is not available")
		return
	}
	userID := memberAccountUserID(ctx)
	if userID == "" {
		SendError(ctx, fasthttp.StatusUnauthorized, "Unauthorized")
		return
	}
	if err := h.store.DeleteMemberSessionsByUserID(ctx, userID); err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to revoke member sessions: %v", err))
		return
	}
	MemberClearCookie(ctx)
	logAudit("member.logout_all", auditActorMember, userID, auditOutcomeOK)
	persistAuditEvent(ctx, h.store, auditEvent{
		ActorType: auditActorMember, ActorID: userID, Action: "member.logout_all",
		TargetType: "user", TargetID: userID, Summary: "member signed out of all devices (revoked member sessions)",
		After: map[string]any{"user_id": userID, "outcome": auditOutcomeOK, "session_kind": tables.SessionKindMember},
	})
	SendJSON(ctx, map[string]any{"message": "Signed out of all devices"})
}
