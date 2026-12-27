package handlers

import (
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/fasthttp/router"
	"github.com/pin-gou/celer-route/framework/configstore"
	"github.com/pin-gou/celer-route/framework/configstore/tables"
	"github.com/valyala/fasthttp"
)

// PasswordResetHandler exposes the public password-reset token surface:
//
//	GET  /api/password-resets/{token}          lookup status/expiry
//	POST /api/password-resets/{token}/accept   set a new password
//	POST /api/password-resets/{token}/decline  decline the token
//
// Token rows live in the invitations table with purpose=password_reset and no
// team binding. Team invitation tokens are never accepted here and reset
// tokens are never accepted by the team invitation endpoints.
type PasswordResetHandler struct {
	store         configstore.ConfigStore
	publicLimiter *PublicRateLimiter
}

func NewPasswordResetHandler(store configstore.ConfigStore) *PasswordResetHandler {
	return &PasswordResetHandler{
		store:         store,
		publicLimiter: NewPublicRateLimiter(PublicRateLimiterOptions{}),
	}
}

func (h *PasswordResetHandler) SetPublicRateLimiter(l *PublicRateLimiter) {
	h.publicLimiter = l
}

func (h *PasswordResetHandler) limiter() *PublicRateLimiter {
	if h == nil {
		return nil
	}
	return h.publicLimiter
}

func (h *PasswordResetHandler) RegisterRoutes(r *router.Router) {
	r.GET("/api/password-resets/{token}", h.getPasswordReset)
	r.POST("/api/password-resets/{token}/accept", h.acceptPasswordReset)
	r.POST("/api/password-resets/{token}/decline", h.declinePasswordReset)
}

func (h *PasswordResetHandler) getPasswordReset(ctx *fasthttp.RequestCtx) {
	if !allowPublicRequest(ctx, h.limiter(), "password_reset.get") {
		return
	}
	token := ctx.UserValue("token").(string)
	if token == "" {
		SendError(ctx, fasthttp.StatusBadRequest, "token is required")
		return
	}
	inv, err := h.store.GetInvitationByToken(ctx, token)
	if err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to load password reset: %v", err))
		return
	}
	if inv == nil || inv.EffectivePurpose() != tables.InvitationPurposePasswordReset {
		SendError(ctx, fasthttp.StatusNotFound, "Password reset not found")
		return
	}
	now := time.Now().UTC()
	if inv.Status == tables.InvitationStatusPending && !inv.IsUsable(now) {
		inv.Status = tables.InvitationStatusExpired
		inv.UpdatedAt = now
		_ = h.store.UpdateInvitation(ctx, inv)
	}
	SendJSON(ctx, map[string]any{
		"password_reset": map[string]any{
			"status":     inv.EffectiveStatus(now),
			"expires_at": inv.ExpiresAt.UTC().Format(time.RFC3339),
		},
		"usable": inv.IsUsable(now),
	})
}

func (h *PasswordResetHandler) acceptPasswordReset(ctx *fasthttp.RequestCtx) {
	if !allowPublicRequest(ctx, h.limiter(), "password_reset.accept") {
		return
	}
	token := ctx.UserValue("token").(string)
	if token == "" {
		SendError(ctx, fasthttp.StatusBadRequest, "token is required")
		return
	}
	payload := struct {
		Password string `json:"password"`
	}{}
	if len(ctx.PostBody()) > 0 {
		if err := json.Unmarshal(ctx.PostBody(), &payload); err != nil {
			SendError(ctx, fasthttp.StatusBadRequest, "Invalid request payload")
			return
		}
	}

	var invForAudit *tables.TableInvitation
	if inv, ierr := h.store.GetInvitationByToken(ctx, token); ierr == nil {
		invForAudit = inv
	}
	invID, targetUserID := "", ""
	if invForAudit != nil && invForAudit.EffectivePurpose() == tables.InvitationPurposePasswordReset {
		invID = invForAudit.ID
		if u, uerr := h.store.GetUserByEmail(ctx, invForAudit.Email); uerr == nil && u != nil {
			targetUserID = u.ID
		}
	}

	out, err := AcceptPasswordReset(ctx, h.store, token, payload.Password)
	if err != nil {
		var policyErr *PasswordPolicyError
		switch {
		case errors.Is(err, ErrPasswordResetNotUsable):
			logAudit("user.password_reset_accept", auditActorMember, targetUserID, auditOutcomeFail,
				"invitation_id", invID, "reason", "not_usable")
			persistAuditEvent(ctx, h.store, auditEvent{
				ActorType: auditActorMember, ActorID: targetUserID, Action: "user.password_reset_accept",
				TargetType: "user", TargetID: targetUserID,
				Summary: "password reset acceptance rejected: not usable",
				After:   map[string]any{"user_id": targetUserID, "invitation_id": invID, "purpose": tables.InvitationPurposePasswordReset, "outcome": auditOutcomeFail, "reason": "not_usable"},
			})
			SendError(ctx, fasthttp.StatusGone, "Password reset is no longer valid")
		case errors.Is(err, ErrPasswordResetPasswordRequired):
			SendError(ctx, fasthttp.StatusBadRequest, "password is required")
		case errors.As(err, &policyErr):
			SendError(ctx, fasthttp.StatusBadRequest, policyErr.Error())
		case errors.Is(err, configstore.ErrUserDisabled):
			logAudit("user.password_reset_accept", auditActorMember, targetUserID, auditOutcomeFail,
				"invitation_id", invID, "reason", "user_disabled")
			persistAuditEvent(ctx, h.store, auditEvent{
				ActorType: auditActorMember, ActorID: targetUserID, Action: "user.password_reset_accept",
				TargetType: "user", TargetID: targetUserID,
				Summary: "password reset acceptance rejected: user disabled",
				After:   map[string]any{"user_id": targetUserID, "invitation_id": invID, "purpose": tables.InvitationPurposePasswordReset, "outcome": auditOutcomeFail, "reason": "user_disabled"},
			})
			SendError(ctx, fasthttp.StatusConflict, "User account is disabled; ask an administrator to re-enable the account before accepting a password reset")
		default:
			logAudit("user.password_reset_accept", auditActorMember, targetUserID, auditOutcomeFail,
				"invitation_id", invID, "reason", "accept_failed")
			persistAuditEvent(ctx, h.store, auditEvent{
				ActorType: auditActorMember, ActorID: targetUserID, Action: "user.password_reset_accept",
				TargetType: "user", TargetID: targetUserID,
				Summary: "password reset acceptance failed",
				After:   map[string]any{"user_id": targetUserID, "invitation_id": invID, "purpose": tables.InvitationPurposePasswordReset, "outcome": auditOutcomeFail, "reason": "accept_failed"},
			})
			SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to accept password reset: %v", err))
		}
		return
	}

	// Old member sessions are revoked inside the transaction; clear any stale
	// cookie in the browser too so the user is guided to sign in fresh.
	MemberClearCookie(ctx)
	logAudit("user.password_reset_accept", auditActorMember, out.User.ID, auditOutcomeOK,
		"invitation_id", out.Invitation.ID, "user_id", out.User.ID, "status", out.User.Status)
	persistAuditEvent(ctx, h.store, auditEvent{
		ActorType: auditActorMember, ActorID: out.User.ID, Action: "user.password_reset_accept",
		TargetType: "user", TargetID: out.User.ID,
		Summary: "accepted password reset and revoked existing member sessions",
		After: map[string]any{
			"user_id":       out.User.ID,
			"invitation_id": out.Invitation.ID,
			"status":        out.User.Status,
			"purpose":       out.Invitation.EffectivePurpose(),
			"outcome":       auditOutcomeOK,
		},
	})
	SendJSON(ctx, map[string]any{
		"message": "Password reset accepted",
		"user":    memberUserView(out.User),
	})
}

func (h *PasswordResetHandler) declinePasswordReset(ctx *fasthttp.RequestCtx) {
	if !allowPublicRequest(ctx, h.limiter(), "password_reset.decline") {
		return
	}
	token := ctx.UserValue("token").(string)
	if token == "" {
		SendError(ctx, fasthttp.StatusBadRequest, "token is required")
		return
	}
	inv, err := h.store.DeclinePasswordReset(ctx, token, time.Now().UTC())
	if err != nil {
		switch {
		case errors.Is(err, configstore.ErrInvitationNotFound),
			errors.Is(err, configstore.ErrInvitationNotUsable):
			logAudit("user.password_reset_decline", auditActorMember, "", auditOutcomeFail, "reason", "not_usable")
			persistAuditEvent(ctx, h.store, auditEvent{
				ActorType: auditActorMember, Action: "user.password_reset_decline",
				TargetType: "invitation",
				Summary:    "password reset decline rejected: not usable",
				After:      map[string]any{"purpose": tables.InvitationPurposePasswordReset, "outcome": auditOutcomeFail, "reason": "not_usable"},
			})
			SendError(ctx, fasthttp.StatusGone, "Password reset is no longer valid")
		default:
			logAudit("user.password_reset_decline", auditActorMember, "", auditOutcomeFail, "reason", "decline_failed")
			SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to decline password reset: %v", err))
		}
		return
	}
	invID := ""
	if inv != nil {
		invID = inv.ID
	}
	logAudit("user.password_reset_decline", auditActorMember, "", auditOutcomeOK, "invitation_id", invID)
	persistAuditEvent(ctx, h.store, auditEvent{
		ActorType: auditActorMember, Action: "user.password_reset_decline",
		TargetType: "invitation", TargetID: invID,
		Summary: "declined password reset token",
		After:   map[string]any{"invitation_id": invID, "purpose": tables.InvitationPurposePasswordReset, "status": tables.InvitationStatusDeclined, "outcome": auditOutcomeOK},
	})
	SendJSON(ctx, map[string]any{"message": "Password reset declined"})
}
