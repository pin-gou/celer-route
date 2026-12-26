package handlers

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"strings"
	"sync"
	"time"

	"github.com/fasthttp/router"
	"github.com/google/uuid"
	"github.com/pin-gou/celer-route/core/schemas"
	"github.com/pin-gou/celer-route/framework/auth"
	"github.com/pin-gou/celer-route/framework/configstore"
	"github.com/pin-gou/celer-route/framework/configstore/tables"
	"github.com/pin-gou/celer-route/framework/encrypt"
	"github.com/pin-gou/celer-route/transports/celer-route-http/lib"
	"github.com/valyala/fasthttp"
)

const (
	adminSessionLifetime = 30 * 24 * time.Hour
	totpChallengeTTL     = 5 * time.Minute
)

type totpChallenge struct {
	AdminUserID string
	Username    string
	ExpiresAt   time.Time
}

// SessionHandler manages HTTP requests for session operations
type SessionHandler struct {
	configStore   configstore.ConfigStore
	wsTicketStore *WSTicketStore
	limiter       *LoginRateLimiter
	now           func() time.Time
	totpMu        sync.Mutex
	totpChallenges map[string]totpChallenge
}

// NewSessionHandler creates a new session handler instance
func NewSessionHandler(configStore configstore.ConfigStore, wsTicketStore *WSTicketStore) *SessionHandler {
	return &SessionHandler{
		configStore:    configStore,
		wsTicketStore:  wsTicketStore,
		limiter:        NewLoginRateLimiter(LoginLimiterOptions{}),
		now:            time.Now,
		totpChallenges: map[string]totpChallenge{},
	}
}

// SetLoginRateLimiter swaps the login failure limiter (tests / tuning).
func (h *SessionHandler) SetLoginRateLimiter(l *LoginRateLimiter) {
	h.limiter = l
}

// SetClock swaps the clock used by TOTP/challenge logic (tests).
func (h *SessionHandler) SetClock(now func() time.Time) {
	if now != nil {
		h.now = now
	}
}

func (h *SessionHandler) currentTime() time.Time {
	if h.now != nil {
		return h.now()
	}
	return time.Now()
}

// RegisterRoutes registers the session-related routes
func (h *SessionHandler) RegisterRoutes(r *router.Router, middlewares ...schemas.BifrostHTTPMiddleware) {
	r.POST("/api/session/login", lib.ChainMiddlewares(h.login, middlewares...))
	r.POST("/api/session/login/2fa", lib.ChainMiddlewares(h.login2FA, middlewares...))
	r.POST("/api/session/logout", lib.ChainMiddlewares(h.logout, middlewares...))
	r.GET("/api/session/is-auth-enabled", lib.ChainMiddlewares(h.isAuthEnabled, middlewares...))
	r.GET("/api/session/me", lib.ChainMiddlewares(h.me, middlewares...))
	r.POST("/api/session/password", lib.ChainMiddlewares(h.changePassword, middlewares...))
	r.POST("/api/session/2fa/setup", lib.ChainMiddlewares(h.totpSetup, middlewares...))
	r.POST("/api/session/2fa/enable", lib.ChainMiddlewares(h.totpEnable, middlewares...))
	r.POST("/api/session/2fa/disable", lib.ChainMiddlewares(h.totpDisable, middlewares...))
	r.POST("/api/session/ws-ticket", lib.ChainMiddlewares(h.issueWSTicket, middlewares...))
}

func (h *SessionHandler) logSecurity(event string, args ...any) {
	if logger == nil {
		return
	}
	logger.Warn("security: "+event+" "+formatLogKV(args...))
}

func formatLogKV(args ...any) string {
	parts := make([]string, 0, len(args)/2)
	for i := 0; i+1 < len(args); i += 2 {
		parts = append(parts, fmt.Sprintf("%v=%v", args[i], args[i+1]))
	}
	return strings.Join(parts, " ")
}

func (h *SessionHandler) issueAdminSession(ctx *fasthttp.RequestCtx, adminUserID *string) (string, error) {
	now := h.currentTime()
	token := uuid.New().String()
	session := &tables.SessionsTable{
		Token:     token,
		ExpiresAt: now.Add(adminSessionLifetime),
		CreatedAt: now,
		UpdatedAt: now,
		Kind:      tables.SessionKindAdmin,
		UserID:    adminUserID,
	}
	if err := h.configStore.CreateSession(ctx, session); err != nil {
		return "", err
	}
	cookie := fasthttp.AcquireCookie()
	defer fasthttp.ReleaseCookie(cookie)
	cookie.SetKey("token")
	cookie.SetValue(token)
	cookie.SetExpire(session.ExpiresAt)
	cookie.SetPath("/")
	cookie.SetHTTPOnly(true)
	cookie.SetSameSite(fasthttp.CookieSameSiteLaxMode)
	if isHTTPSRequest(ctx) {
		cookie.SetSecure(true)
	}
	ctx.Response.Header.SetCookie(cookie)
	return token, nil
}

func (h *SessionHandler) hasActiveAdminUsers(ctx *fasthttp.RequestCtx) bool {
	if h.configStore == nil {
		return false
	}
	users, total, err := listAdminUsersSafe(h.configStore, ctx, configstore.AdminUserQueryParams{
		Status: tables.AdminStatusActive,
		Limit:  1,
	})
	if err != nil {
		return false
	}
	return total > 0 || len(users) > 0
}

func (h *SessionHandler) isAuthEnabledValue(ctx *fasthttp.RequestCtx) (enabled bool, authConfig *configstore.AuthConfig) {
	if h.configStore == nil {
		return false, nil
	}
	cfg, err := h.configStore.GetAuthConfig(ctx)
	if err != nil {
		return false, nil
	}
	if cfg != nil && cfg.IsEnabled {
		return true, cfg
	}
	if cfg == nil && h.hasActiveAdminUsers(ctx) {
		return true, cfg
	}
	return false, cfg
}

// isAuthEnabled handles GET /api/session/is-auth-enabled - Check if auth is enabled
func (h *SessionHandler) isAuthEnabled(ctx *fasthttp.RequestCtx) {
	if h.configStore == nil {
		SendJSON(ctx, map[string]any{
			"is_auth_enabled": false,
			"has_valid_token": false,
			"auth_type":       "none",
		})
		return
	}
	authConfig, err := h.configStore.GetAuthConfig(ctx)
	if err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to get auth config: %v", err))
		return
	}
	enabled := false
	if authConfig != nil && authConfig.IsEnabled {
		enabled = true
	} else if authConfig == nil && h.hasActiveAdminUsers(ctx) {
		enabled = true
	}
	if !enabled && authConfig == nil {
		SendJSON(ctx, map[string]any{
			"is_auth_enabled": false,
			"has_valid_token": false,
			"auth_type":       "none",
		})
		return
	}
	// Check if the header has a token and is valid (Authorization header or cookie)
	token := ""
	if authHeader := string(ctx.Request.Header.Peek("Authorization")); strings.HasPrefix(authHeader, "Bearer ") {
		token = strings.TrimPrefix(authHeader, "Bearer ")
	}
	if token == "" {
		token = string(ctx.Request.Header.Cookie("token"))
	}
	hasValidToken := false
	role := ""
	username := ""
	if token != "" {
		principal, _, ok := resolveAdminSession(ctx, h.configStore, token, legacyAdminUsername(authConfig))
		if ok {
			hasValidToken = true
			role = principal.Role
			username = principal.Username
		}
	}
	resp := map[string]any{
		"is_auth_enabled": enabled,
		"has_valid_token": hasValidToken,
		"auth_type":       dashboardAuthType(enabled),
	}
	if hasValidToken {
		resp["role"] = role
		resp["username"] = username
		resp["permissions"] = adminPermissionsForRole(role)
	}
	SendJSON(ctx, resp)
}

func legacyAdminUsername(cfg *configstore.AuthConfig) string {
	if cfg == nil || cfg.AdminUserName == nil {
		return ""
	}
	return strings.TrimSpace(cfg.AdminUserName.GetValue())
}

// dashboardAuthType reports the dashboard session auth mode for frontend flows.
func dashboardAuthType(isEnabled bool) string {
	if isEnabled {
		return "password"
	}
	return "none"
}

// login handles POST /api/session/login - Login a user (legacy AuthConfig or admin_users)
func (h *SessionHandler) login(ctx *fasthttp.RequestCtx) {
	if h.configStore == nil {
		SendError(ctx, fasthttp.StatusForbidden, "Authentication is not enabled")
		return
	}
	payload := struct {
		Username string `json:"username"`
		Email    string `json:"email"`
		Password string `json:"password"`
		TOTPCode string `json:"totp_code"`
		BackupCode string `json:"backup_code"`
	}{}
	if err := json.Unmarshal(ctx.PostBody(), &payload); err != nil {
		SendError(ctx, fasthttp.StatusBadRequest, "Invalid request payload")
		return
	}

	authConfig, err := h.configStore.GetAuthConfig(ctx)
	if err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to get auth config: %v", err))
		return
	}
	legacyEnabled := authConfig != nil && authConfig.IsEnabled
	legacyUsername := ""
	if legacyEnabled {
		legacyUsername = legacyAdminUsername(authConfig)
	}

	rawUsername := strings.TrimSpace(payload.Username)
	if rawUsername == "" {
		rawUsername = strings.TrimSpace(payload.Email)
	}
	identifier := tables.NormalizeAdminUsername(rawUsername)
	limiterKey := loginLimiterKey("admin", identifier, ctx)
	if allowed, retryAfter := h.limiter.Allowed(limiterKey); !allowed {
		if retryAfter > 0 {
			ctx.Response.Header.Set("Retry-After", fmt.Sprintf("%d", int(retryAfter.Seconds()+0.999)))
		}
		h.logSecurity("admin login rate limited", "username", identifier, "ip", loginClientIP(ctx))
		SendError(ctx, fasthttp.StatusTooManyRequests, "Too many failed login attempts. Please try again later.")
		return
	}
	if identifier == "" || payload.Password == "" {
		SendError(ctx, fasthttp.StatusUnauthorized, "Invalid username or password")
		return
	}

	// 1) Legacy single-admin AuthConfig credentials (treated as platform-admin).
	if legacyEnabled && legacyUsername != "" && rawUsername == legacyUsername {
		compare, cmpErr := encrypt.CompareHash(authConfig.AdminPassword.GetValue(), payload.Password)
		if cmpErr == nil && compare {
			token, err := h.issueAdminSession(ctx, nil)
			if err != nil {
				SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to create session: %v", err))
				return
			}
			h.limiter.Reset(limiterKey)
			h.logSecurity("admin login succeeded", "actor", "legacy:"+legacyUsername, "ip", loginClientIP(ctx), "session_token", maskToken(token))
			SendJSON(ctx, map[string]any{
				"message": "Login successful",
				"role":    tables.AdminRolePlatformAdmin,
				"legacy":  true,
			})
			return
		}
	}

	// 2) admin_users accounts.
	adminUser, err := getAdminUserByUsernameSafe(h.configStore, ctx, identifier)
	if err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, "Failed to look up administrator account")
		return
	}
	if adminUser != nil && adminUser.IsActive() && adminUser.PasswordHash != "" {
		ok, verifyErr := adminUser.VerifyPassword(payload.Password)
		if verifyErr != nil {
			SendError(ctx, fasthttp.StatusInternalServerError, "Failed to verify credentials")
			return
		}
		if ok {
			if adminUser.TOTPEnabled {
				code := strings.TrimSpace(payload.TOTPCode)
				if code == "" {
					code = strings.TrimSpace(payload.BackupCode)
				}
				if code == "" {
					h.limiter.Reset(limiterKey)
					challengeToken := h.issueTOTPChallenge(adminUser.ID, adminUser.Username)
					h.logSecurity("admin login totp challenge issued", "username", adminUser.Username, "ip", loginClientIP(ctx))
					SendJSON(ctx, map[string]any{
						"totp_required":   true,
						"challenge_token": challengeToken,
					})
					return
				}
				verified, vErr := h.verifySecondFactor(ctx, adminUser, code)
				if vErr != nil {
					SendError(ctx, fasthttp.StatusInternalServerError, "Failed to verify two-factor authentication")
					return
				}
				if !verified {
					h.limiter.RecordFailure(limiterKey)
					h.logSecurity("admin login two-factor failed", "username", adminUser.Username, "ip", loginClientIP(ctx))
					persistAuditEvent(ctx, h.configStore, auditEvent{
						ActorType: tables.AuditActorTypeAdmin, ActorID: adminUser.ID, ActorEmail: adminUser.Username,
						Action: "admin_user.login_2fa_failed", TargetType: "admin_user", TargetID: adminUser.ID,
						Summary: "admin two-factor login failed", After: map[string]any{"outcome": "failure", "role": adminUser.Role},
					})
					SendError(ctx, fasthttp.StatusUnauthorized, "Invalid username, password or two-factor code")
					return
				}
				if err := h.completeAdminUserLogin(ctx, adminUser, limiterKey, "2fa"); err != nil {
					SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to create session: %v", err))
					return
				}
				return
			}
			if err := h.completeAdminUserLogin(ctx, adminUser, limiterKey, "password"); err != nil {
				SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to create session: %v", err))
				return
			}
			return
		}
	}

	// Unified failure path: do not distinguish missing/inactive/wrong password.
	if adminUser == nil {
		dummyPasswordCompare(payload.Password)
	}
	h.limiter.RecordFailure(limiterKey)
	h.logSecurity("admin login failed", "username", identifier, "ip", loginClientIP(ctx))
	if !legacyEnabled && !h.hasActiveAdminUsers(ctx) {
		SendError(ctx, fasthttp.StatusForbidden, "Authentication is not enabled")
		return
	}
	SendError(ctx, fasthttp.StatusUnauthorized, "Invalid username or password")
}

func (h *SessionHandler) completeAdminUserLogin(ctx *fasthttp.RequestCtx, adminUser *tables.TableAdminUser, limiterKey, source string) error {
	userID := adminUser.ID
	if _, err := h.issueAdminSession(ctx, &userID); err != nil {
		return err
	}
	h.limiter.Reset(limiterKey)
	if err := h.configStore.UpdateAdminUserLastLoginAt(ctx, adminUser.ID, h.currentTime()); err != nil {
		if logger != nil {
			logger.Warn("failed to update admin last_login_at: %v", err)
		}
	}
	adminUser.LastLoginAt = func() *time.Time { t := h.currentTime(); return &t }()
	h.logSecurity("admin login succeeded", "actor", adminUser.Username, "role", adminUser.Role, "source", source, "ip", loginClientIP(ctx))
	persistAuditEvent(ctx, h.configStore, auditEvent{
		ActorType: tables.AuditActorTypeAdmin, ActorID: adminUser.ID, ActorEmail: adminUser.Username,
		Action: "admin_user.login", TargetType: "admin_user", TargetID: adminUser.ID,
		Summary: "admin logged in (" + source + ")", After: map[string]any{"outcome": "success", "role": adminUser.Role, "source": source},
	})
	SendJSON(ctx, map[string]any{
		"message": "Login successful",
		"role":    adminUser.Role,
		"user":    adminUserSessionView(adminUser),
	})
	return nil
}

func (h *SessionHandler) issueTOTPChallenge(adminUserID, username string) string {
	token := uuid.New().String()
	now := h.currentTime()
	h.totpMu.Lock()
	defer h.totpMu.Unlock()
	if h.totpChallenges == nil {
		h.totpChallenges = map[string]totpChallenge{}
	}
	for k, c := range h.totpChallenges {
		if !c.ExpiresAt.After(now) {
			delete(h.totpChallenges, k)
		}
	}
	h.totpChallenges[token] = totpChallenge{
		AdminUserID: adminUserID,
		Username:    username,
		ExpiresAt:   now.Add(totpChallengeTTL),
	}
	return token
}

func (h *SessionHandler) getTOTPChallenge(token string) (totpChallenge, bool) {
	h.totpMu.Lock()
	defer h.totpMu.Unlock()
	c, ok := h.totpChallenges[token]
	if !ok {
		return totpChallenge{}, false
	}
	if !c.ExpiresAt.After(h.currentTime()) {
		delete(h.totpChallenges, token)
		return totpChallenge{}, false
	}
	return c, true
}

func (h *SessionHandler) deleteTOTPChallenge(token string) {
	h.totpMu.Lock()
	defer h.totpMu.Unlock()
	delete(h.totpChallenges, token)
}

// login2FA handles POST /api/session/login/2fa — completes a TOTP challenge
// issued by /api/session/login without creating a session until the second
// factor verifies.
func (h *SessionHandler) login2FA(ctx *fasthttp.RequestCtx) {
	if h.configStore == nil {
		SendError(ctx, fasthttp.StatusForbidden, "Authentication is not enabled")
		return
	}
	payload := struct {
		ChallengeToken string `json:"challenge_token"`
		Code           string `json:"code"`
		TOTPCode       string `json:"totp_code"`
		BackupCode     string `json:"backup_code"`
	}{}
	if err := json.Unmarshal(ctx.PostBody(), &payload); err != nil {
		SendError(ctx, fasthttp.StatusBadRequest, "Invalid request payload")
		return
	}
	challengeToken := strings.TrimSpace(payload.ChallengeToken)
	if challengeToken == "" {
		SendError(ctx, fasthttp.StatusBadRequest, "challenge_token is required")
		return
	}
	challenge, ok := h.getTOTPChallenge(challengeToken)
	if !ok {
		SendError(ctx, fasthttp.StatusUnauthorized, "Invalid or expired authentication challenge")
		return
	}
	limiterKey := loginLimiterKey("admin", challenge.Username, ctx)
	if allowed, retryAfter := h.limiter.Allowed(limiterKey); !allowed {
		if retryAfter > 0 {
			ctx.Response.Header.Set("Retry-After", fmt.Sprintf("%d", int(retryAfter.Seconds()+0.999)))
		}
		h.logSecurity("admin 2fa login rate limited", "username", challenge.Username, "ip", loginClientIP(ctx))
		SendError(ctx, fasthttp.StatusTooManyRequests, "Too many failed login attempts. Please try again later.")
		return
	}
	code := strings.TrimSpace(payload.Code)
	if code == "" {
		code = strings.TrimSpace(payload.TOTPCode)
	}
	if code == "" {
		code = strings.TrimSpace(payload.BackupCode)
	}
	if code == "" {
		SendError(ctx, fasthttp.StatusBadRequest, "code is required")
		return
	}
	adminUser, err := getAdminUserByIDSafe(h.configStore, ctx, challenge.AdminUserID)
	if err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, "Failed to load administrator account")
		return
	}
	if adminUser == nil || !adminUser.IsActive() || !adminUser.TOTPEnabled || adminUser.TOTPSecret == "" {
		h.deleteTOTPChallenge(challengeToken)
		h.limiter.RecordFailure(limiterKey)
		h.logSecurity("admin 2fa login failed", "username", challenge.Username, "ip", loginClientIP(ctx))
		SendError(ctx, fasthttp.StatusUnauthorized, "Invalid two-factor code")
		return
	}
	verified, vErr := h.verifySecondFactor(ctx, adminUser, code)
	if vErr != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, "Failed to verify two-factor authentication")
		return
	}
	if !verified {
		h.limiter.RecordFailure(limiterKey)
		h.logSecurity("admin 2fa login failed", "username", adminUser.Username, "ip", loginClientIP(ctx))
		persistAuditEvent(ctx, h.configStore, auditEvent{
			ActorType: tables.AuditActorTypeAdmin, ActorID: adminUser.ID, ActorEmail: adminUser.Username,
			Action: "admin_user.login_2fa_failed", TargetType: "admin_user", TargetID: adminUser.ID,
			Summary: "admin two-factor login failed", After: map[string]any{"outcome": "failure", "role": adminUser.Role},
		})
		SendError(ctx, fasthttp.StatusUnauthorized, "Invalid two-factor code")
		return
	}
	h.deleteTOTPChallenge(challengeToken)
	if err := h.completeAdminUserLogin(ctx, adminUser, limiterKey, "2fa"); err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to create session: %v", err))
		return
	}
}

func (h *SessionHandler) verifySecondFactor(ctx *fasthttp.RequestCtx, adminUser *tables.TableAdminUser, code string) (bool, error) {
	if adminUser == nil || adminUser.TOTPSecret == "" {
		return false, nil
	}
	code = strings.TrimSpace(code)
	if code == "" {
		return false, nil
	}
	if auth.ValidateTOTP(adminUser.TOTPSecret, code, h.currentTime()) {
		return true, nil
	}
	hashes, err := parseBackupCodeHashes(adminUser.TOTPBackupCodesHash)
	if err != nil {
		return false, err
	}
	remaining, matched := auth.VerifyAndConsumeBackupCode(hashes, code)
	if !matched {
		return false, nil
	}
	raw, err := json.Marshal(remaining)
	if err != nil {
		return false, err
	}
	adminUser.TOTPBackupCodesHash = string(raw)
	if err := h.configStore.UpdateAdminUser(ctx, adminUser); err != nil {
		return false, err
	}
	return true, nil
}

func parseBackupCodeHashes(raw string) ([]string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	var hashes []string
	if err := json.Unmarshal([]byte(raw), &hashes); err != nil {
		return nil, fmt.Errorf("parse backup codes: %w", err)
	}
	return hashes, nil
}

func adminUserSessionView(u *tables.TableAdminUser) map[string]any {
	if u == nil {
		return nil
	}
	var lastLogin any
	if u.LastLoginAt != nil {
		lastLogin = u.LastLoginAt.UTC().Format(time.RFC3339)
	}
	return map[string]any{
		"id":           u.ID,
		"username":     u.Username,
		"display_name": u.DisplayName,
		"role":         u.Role,
		"status":       u.Status,
		"totp_enabled": u.TOTPEnabled,
		"last_login_at": lastLogin,
	}
}

// me handles GET /api/session/me — returns the authenticated admin identity,
// role and additive permission list used by the UI for navigation hiding.
func (h *SessionHandler) me(ctx *fasthttp.RequestCtx) {
	p := currentAdminPrincipal(ctx)
	if p == nil {
		SendError(ctx, fasthttp.StatusUnauthorized, "Unauthorized")
		return
	}
	resp := map[string]any{
		"authenticated":     true,
		"id":                p.UserID,
		"username":          p.Username,
		"display_name":      p.DisplayName,
		"role":              p.Role,
		"permissions":       adminPermissionsForRole(p.Role),
		"legacy_admin":      p.Legacy,
		"auth_bypassed":     p.AuthBypassed,
		"is_platform_admin": p.Role == tables.AdminRolePlatformAdmin,
		"totp_enabled":      false,
		"totp_available":    !p.Legacy && !p.AuthBypassed && p.UserID != "",
	}
	if h.configStore != nil {
		if cfg, err := h.configStore.GetAuthConfig(ctx); err == nil {
			resp["auth_enabled"] = cfg != nil && cfg.IsEnabled
		}
	}
	if p.UserID != "" {
		user, err := getAdminUserByIDSafe(h.configStore, ctx, p.UserID)
		if err != nil {
			SendError(ctx, fasthttp.StatusInternalServerError, "Failed to load administrator account")
			return
		}
		if user == nil || !user.IsActive() {
			SendError(ctx, fasthttp.StatusUnauthorized, "Unauthorized")
			return
		}
		resp["display_name"] = user.DisplayName
		resp["totp_enabled"] = user.TOTPEnabled
		resp["role"] = user.Role
		resp["permissions"] = adminPermissionsForRole(user.Role)
		resp["is_platform_admin"] = user.Role == tables.AdminRolePlatformAdmin
	}
	if p.AuthBypassed {
		resp["auth_enabled"] = false
	}
	SendJSON(ctx, resp)
}

// changePassword handles POST /api/session/password for admin_users accounts.
func (h *SessionHandler) changePassword(ctx *fasthttp.RequestCtx) {
	p := currentAdminPrincipal(ctx)
	if p == nil {
		SendError(ctx, fasthttp.StatusUnauthorized, "Unauthorized")
		return
	}
	if h.configStore == nil {
		SendError(ctx, fasthttp.StatusServiceUnavailable, "Config store unavailable")
		return
	}
	if p.Legacy || p.UserID == "" {
		SendError(ctx, fasthttp.StatusConflict, "Legacy configuration admin credentials must be changed from the Security settings page (PUT /api/config).")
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
	if payload.CurrentPassword == "" || payload.NewPassword == "" {
		SendError(ctx, fasthttp.StatusBadRequest, "current_password and new_password are required")
		return
	}
	user, err := getAdminUserByIDSafe(h.configStore, ctx, p.UserID)
	if err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, "Failed to load administrator account")
		return
	}
	if user == nil || !user.IsActive() {
		SendError(ctx, fasthttp.StatusUnauthorized, "Unauthorized")
		return
	}
	ok, err := user.VerifyPassword(payload.CurrentPassword)
	if err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, "Failed to verify current password")
		return
	}
	if !ok {
		SendError(ctx, fasthttp.StatusUnauthorized, "Current password is incorrect")
		return
	}
	if failures := auth.GetPasswordPolicyFailures(payload.NewPassword); len(failures) > 0 {
		SendError(ctx, fasthttp.StatusBadRequest, "Password does not satisfy policy: "+strings.Join(failures, ", "))
		return
	}
	if err := user.SetPassword(payload.NewPassword); err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, "Failed to hash password")
		return
	}
	if err := h.configStore.UpdateAdminUser(ctx, user); err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to update password: %v", err))
		return
	}
	revoked, revErr := h.configStore.RevokeAdminSessionsExcept(ctx, &user.ID, p.SessionID)
	if revErr != nil && logger != nil {
		logger.Warn("failed to revoke other admin sessions after password change: %v", revErr)
	}
	persistAuditEvent(ctx, h.configStore, auditEvent{
		ActorType: tables.AuditActorTypeAdmin, ActorID: user.ID, ActorEmail: user.Username,
		Action: "admin_user.password_changed", TargetType: "admin_user", TargetID: user.ID,
		Summary: "admin changed own password", After: map[string]any{"actor_role": user.Role, "revoked_count": revoked},
	})
	h.logSecurity("admin password changed", "actor", user.Username, "role", user.Role)
	SendJSON(ctx, map[string]any{"message": "Password updated; other sessions were revoked", "revoked_count": revoked})
}

// totpSetup handles POST /api/session/2fa/setup.
func (h *SessionHandler) totpSetup(ctx *fasthttp.RequestCtx) {
	p := currentAdminPrincipal(ctx)
	if p == nil {
		SendError(ctx, fasthttp.StatusUnauthorized, "Unauthorized")
		return
	}
	if h.configStore == nil {
		SendError(ctx, fasthttp.StatusServiceUnavailable, "Config store unavailable")
		return
	}
	if p.Legacy || p.AuthBypassed || p.UserID == "" {
		SendError(ctx, fasthttp.StatusConflict, "Two-factor authentication is only available for accounts in admin_users. Create an administrator account and sign in with it first.")
		return
	}
	user, err := getAdminUserByIDSafe(h.configStore, ctx, p.UserID)
	if err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, "Failed to load administrator account")
		return
	}
	if user == nil || !user.IsActive() {
		SendError(ctx, fasthttp.StatusUnauthorized, "Unauthorized")
		return
	}
	if user.TOTPEnabled {
		SendError(ctx, fasthttp.StatusConflict, "Two-factor authentication is already enabled; disable it before setting up again.")
		return
	}
	secret, err := auth.GenerateTOTPSecret()
	if err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, "Failed to generate two-factor secret")
		return
	}
	user.TOTPSecret = secret
	user.TOTPEnabled = false
	user.TOTPBackupCodesHash = ""
	if err := h.configStore.UpdateAdminUser(ctx, user); err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to store two-factor secret: %v", err))
		return
	}
	otpauth := auth.BuildOTPAuthURI(auth.TOTPIssuer, user.Username, secret)
	persistAuditEvent(ctx, h.configStore, auditEvent{
		ActorType: tables.AuditActorTypeAdmin, ActorID: user.ID, ActorEmail: user.Username,
		Action: "admin_user.2fa_setup", TargetType: "admin_user", TargetID: user.ID,
		Summary: "admin started two-factor setup", After: map[string]any{"actor_role": user.Role, "totp_enabled": false},
	})
	h.logSecurity("admin 2fa setup started", "actor", user.Username, "role", user.Role)
	SendJSON(ctx, map[string]any{
		"secret":       secret,
		"otpauth_uri":  otpauth,
		"issuer":       auth.TOTPIssuer,
		"account":      user.Username,
		"digits":       auth.TOTPDigits,
		"period":       auth.TOTPPeriod,
		"algorithm":    "SHA1",
	})
}

// totpEnable handles POST /api/session/2fa/enable.
func (h *SessionHandler) totpEnable(ctx *fasthttp.RequestCtx) {
	p := currentAdminPrincipal(ctx)
	if p == nil {
		SendError(ctx, fasthttp.StatusUnauthorized, "Unauthorized")
		return
	}
	if h.configStore == nil {
		SendError(ctx, fasthttp.StatusServiceUnavailable, "Config store unavailable")
		return
	}
	if p.Legacy || p.AuthBypassed || p.UserID == "" {
		SendError(ctx, fasthttp.StatusConflict, "Two-factor authentication is only available for accounts in admin_users.")
		return
	}
	payload := struct {
		Code string `json:"code"`
	}{}
	if err := json.Unmarshal(ctx.PostBody(), &payload); err != nil {
		SendError(ctx, fasthttp.StatusBadRequest, "Invalid request payload")
		return
	}
	user, err := getAdminUserByIDSafe(h.configStore, ctx, p.UserID)
	if err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, "Failed to load administrator account")
		return
	}
	if user == nil || !user.IsActive() {
		SendError(ctx, fasthttp.StatusUnauthorized, "Unauthorized")
		return
	}
	if user.TOTPSecret == "" {
		SendError(ctx, fasthttp.StatusBadRequest, "Two-factor setup has not been started")
		return
	}
	if user.TOTPEnabled {
		SendError(ctx, fasthttp.StatusConflict, "Two-factor authentication is already enabled")
		return
	}
	if !auth.ValidateTOTP(user.TOTPSecret, payload.Code, h.currentTime()) {
		SendError(ctx, fasthttp.StatusBadRequest, "Invalid authentication code")
		return
	}
	plainCodes, hashes, err := auth.GenerateBackupCodes(8)
	if err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, "Failed to generate backup codes")
		return
	}
	raw, err := json.Marshal(hashes)
	if err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, "Failed to store backup codes")
		return
	}
	user.TOTPEnabled = true
	user.TOTPBackupCodesHash = string(raw)
	if err := h.configStore.UpdateAdminUser(ctx, user); err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to enable two-factor authentication: %v", err))
		return
	}
	persistAuditEvent(ctx, h.configStore, auditEvent{
		ActorType: tables.AuditActorTypeAdmin, ActorID: user.ID, ActorEmail: user.Username,
		Action: "admin_user.2fa_enabled", TargetType: "admin_user", TargetID: user.ID,
		Summary: "admin enabled two-factor authentication", After: map[string]any{"actor_role": user.Role, "totp_enabled": true},
	})
	h.logSecurity("admin 2fa enabled", "actor", user.Username, "role", user.Role)
	SendJSON(ctx, map[string]any{
		"message":      "Two-factor authentication enabled",
		"enabled":      true,
		"backup_codes": plainCodes,
	})
}

// totpDisable handles POST /api/session/2fa/disable — requires password plus a
// current TOTP or one-time backup code.
func (h *SessionHandler) totpDisable(ctx *fasthttp.RequestCtx) {
	p := currentAdminPrincipal(ctx)
	if p == nil {
		SendError(ctx, fasthttp.StatusUnauthorized, "Unauthorized")
		return
	}
	if h.configStore == nil {
		SendError(ctx, fasthttp.StatusServiceUnavailable, "Config store unavailable")
		return
	}
	if p.Legacy || p.AuthBypassed || p.UserID == "" {
		SendError(ctx, fasthttp.StatusConflict, "Two-factor authentication is only available for accounts in admin_users.")
		return
	}
	payload := struct {
		Password string `json:"password"`
		Code     string `json:"code"`
		TOTPCode string `json:"totp_code"`
	}{}
	if err := json.Unmarshal(ctx.PostBody(), &payload); err != nil {
		SendError(ctx, fasthttp.StatusBadRequest, "Invalid request payload")
		return
	}
	user, err := getAdminUserByIDSafe(h.configStore, ctx, p.UserID)
	if err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, "Failed to load administrator account")
		return
	}
	if user == nil || !user.IsActive() {
		SendError(ctx, fasthttp.StatusUnauthorized, "Unauthorized")
		return
	}
	if !user.TOTPEnabled {
		SendError(ctx, fasthttp.StatusConflict, "Two-factor authentication is not enabled")
		return
	}
	ok, err := user.VerifyPassword(payload.Password)
	if err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, "Failed to verify password")
		return
	}
	if !ok {
		SendError(ctx, fasthttp.StatusUnauthorized, "Invalid password")
		return
	}
	code := strings.TrimSpace(payload.Code)
	if code == "" {
		code = strings.TrimSpace(payload.TOTPCode)
	}
	verified, vErr := h.verifySecondFactor(ctx, user, code)
	if vErr != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, "Failed to verify two-factor code")
		return
	}
	if !verified {
		SendError(ctx, fasthttp.StatusUnauthorized, "Invalid two-factor code")
		return
	}
	// Clear all TOTP state (verifySecondFactor may have rewritten backup hashes).
	user.TOTPEnabled = false
	user.TOTPSecret = ""
	user.TOTPBackupCodesHash = ""
	if err := h.configStore.UpdateAdminUser(ctx, user); err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to disable two-factor authentication: %v", err))
		return
	}
	persistAuditEvent(ctx, h.configStore, auditEvent{
		ActorType: tables.AuditActorTypeAdmin, ActorID: user.ID, ActorEmail: user.Username,
		Action: "admin_user.2fa_disabled", TargetType: "admin_user", TargetID: user.ID,
		Summary: "admin disabled two-factor authentication", After: map[string]any{"actor_role": user.Role, "totp_enabled": false},
	})
	h.logSecurity("admin 2fa disabled", "actor", user.Username, "role", user.Role)
	SendJSON(ctx, map[string]any{"message": "Two-factor authentication disabled", "enabled": false})
}

// logout handles POST /api/session/logout - Logout a user
func (h *SessionHandler) logout(ctx *fasthttp.RequestCtx) {
	if h.configStore == nil {
		SendError(ctx, fasthttp.StatusForbidden, "Authentication is not enabled")
		return
	}
	// Get token from Authorization header
	token := string(ctx.Request.Header.Peek("Authorization"))
	token = strings.TrimPrefix(token, "Bearer ")

	// If no token in header, try to get from cookie
	if token == "" {
		token = string(ctx.Request.Header.Cookie("token"))
	}

	// clear token from cookies
	cookie := fasthttp.AcquireCookie()
	defer fasthttp.ReleaseCookie(cookie)
	cookie.SetKey("token")
	cookie.SetValue("")
	cookie.SetExpire(time.Now().Add(-time.Hour * 24 * 30))
	cookie.SetPath("/")
	cookie.SetHTTPOnly(true)
	cookie.SetSameSite(fasthttp.CookieSameSiteLaxMode)
	// Set Secure for both proxied HTTPS and direct TLS connections.
	if isHTTPSRequest(ctx) {
		cookie.SetSecure(true)
	}
	ctx.Response.Header.SetCookie(cookie)

	// delete session from database if token exists
	if token != "" {
		err := h.configStore.DeleteSession(ctx, token)
		if err != nil && !errors.Is(err, configstore.ErrNotFound) {
			loggerError("failed to delete session during logout: %v", err)
			SendError(ctx, fasthttp.StatusInternalServerError, "Failed to invalidate session. Please try again.")
			return
		}
	}

	SendJSON(ctx, map[string]any{
		"message": "Logout successful",
	})
}

func loggerError(format string, args ...any) {
	if logger != nil {
		logger.Error(format, args...)
	}
}

// issueWSTicket handles POST /api/session/ws-ticket - Issue a short-lived ticket for WebSocket auth.
// The caller must already be authenticated (via cookie or Authorization header).
// Returns a one-time-use ticket that the frontend passes as ?ticket= when opening the WebSocket.
func (h *SessionHandler) issueWSTicket(ctx *fasthttp.RequestCtx) {
	if h.wsTicketStore == nil {
		SendError(ctx, fasthttp.StatusServiceUnavailable, "WebSocket tickets are not available")
		return
	}
	sessionToken, ok := ctx.UserValue(schemas.BifrostContextKeySessionToken).(string)
	if !ok {
		SendError(ctx, fasthttp.StatusUnauthorized, "Unauthorized")
		return
	}
	if sessionToken == "" {
		// This is the case where auth is not configured or not enabled
		sessionToken = "dummy-session"
	}
	ticket, err := h.wsTicketStore.Issue(sessionToken)
	if err != nil {
		loggerError("failed to issue WS ticket: %v", err)
		SendError(ctx, fasthttp.StatusInternalServerError, "Failed to issue WebSocket ticket")
		return
	}
	SendJSON(ctx, map[string]any{
		"ticket": ticket,
	})
}

// generatePolicyCompliantPassword returns a random 20-char password meeting
// the shared password policy (upper/lower/digit/special).
func generatePolicyCompliantPassword() (string, error) {
	const (
		upper   = "ABCDEFGHJKLMNPQRSTUVWXYZ"
		lower   = "abcdefghijkmnopqrstuvwxyz"
		digits  = "23456789"
		special = "!@#$%^&*-_=+"
	)
	randChar := func(set string) (byte, error) {
		n := big.NewInt(int64(len(set)))
		idx, err := rand.Int(rand.Reader, n)
		if err != nil {
			return 0, err
		}
		return set[idx.Int64()], nil
	}
	for attempt := 0; attempt < 10; attempt++ {
		chars := make([]byte, 0, 20)
		for _, set := range []string{upper, lower, digits, special} {
			ch, err := randChar(set)
			if err != nil {
				return "", err
			}
			chars = append(chars, ch)
		}
		all := upper + lower + digits + special
		for len(chars) < 20 {
			ch, err := randChar(all)
			if err != nil {
				return "", err
			}
			chars = append(chars, ch)
		}
		// Fisher-Yates shuffle
		for i := len(chars) - 1; i > 0; i-- {
			jBig, err := rand.Int(rand.Reader, big.NewInt(int64(i+1)))
			if err != nil {
				return "", err
			}
			j := int(jBig.Int64())
			chars[i], chars[j] = chars[j], chars[i]
		}
		pwd := string(chars)
		if len(auth.GetPasswordPolicyFailures(pwd)) == 0 {
			return pwd, nil
		}
	}
	return "", fmt.Errorf("failed to generate policy-compliant password")
}

func maskToken(token string) string {
	token = strings.TrimSpace(token)
	if token == "" {
		return ""
	}
	if len(token) <= 8 {
		return "****"
	}
	return token[:4] + "..." + token[len(token)-4:]
}
