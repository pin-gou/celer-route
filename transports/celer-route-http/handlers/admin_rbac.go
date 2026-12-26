package handlers

import (
	"strings"

	"github.com/pin-gou/celer-route/framework/configstore/tables"
	"github.com/valyala/fasthttp"
)

// Fasthttp user-value keys carrying the authenticated admin principal through
// the request chain. Prefixed to avoid collisions with router path params.
const (
	adminCtxKeyUserID       = "celer-route.admin.user_id"
	adminCtxKeyUsername     = "celer-route.admin.username"
	adminCtxKeyDisplayName  = "celer-route.admin.display_name"
	adminCtxKeyRole         = "celer-route.admin.role"
	adminCtxKeyLegacy       = "celer-route.admin.legacy"
	adminCtxKeyAuthBypassed = "celer-route.admin.auth_bypassed"
	adminCtxKeySessionID    = "celer-route.admin.session_id"
)

// adminPrincipal is the authenticated dashboard-admin identity resolved by
// AuthMiddleware. Legacy AuthConfig credentials and auth-disabled mode are
// represented as Legacy + platform-admin.
type adminPrincipal struct {
	UserID       string
	Username     string
	DisplayName  string
	Role         string
	Legacy       bool
	AuthBypassed bool
	SessionID    int
}

// setAdminPrincipalOnContext stores the resolved principal in fasthttp user
// values so handlers and RBAC can read it without touching core context keys.
func setAdminPrincipalOnContext(ctx *fasthttp.RequestCtx, p *adminPrincipal) {
	if ctx == nil || p == nil {
		return
	}
	ctx.SetUserValue(adminCtxKeyUserID, p.UserID)
	ctx.SetUserValue(adminCtxKeyUsername, p.Username)
	ctx.SetUserValue(adminCtxKeyDisplayName, p.DisplayName)
	ctx.SetUserValue(adminCtxKeyRole, p.Role)
	ctx.SetUserValue(adminCtxKeyLegacy, p.Legacy)
	ctx.SetUserValue(adminCtxKeyAuthBypassed, p.AuthBypassed)
	ctx.SetUserValue(adminCtxKeySessionID, p.SessionID)
}

// currentAdminPrincipal reads the principal previously stored by
// AuthMiddleware. Returns nil when no admin session resolved.
func currentAdminPrincipal(ctx *fasthttp.RequestCtx) *adminPrincipal {
	if ctx == nil {
		return nil
	}
	role, _ := ctx.UserValue(adminCtxKeyRole).(string)
	username, _ := ctx.UserValue(adminCtxKeyUsername).(string)
	if role == "" && username == "" {
		return nil
	}
	userID, _ := ctx.UserValue(adminCtxKeyUserID).(string)
	displayName, _ := ctx.UserValue(adminCtxKeyDisplayName).(string)
	legacy, _ := ctx.UserValue(adminCtxKeyLegacy).(bool)
	authBypassed, _ := ctx.UserValue(adminCtxKeyAuthBypassed).(bool)
	sessionID, _ := ctx.UserValue(adminCtxKeySessionID).(int)
	if role == "" {
		role = tables.AdminRolePlatformAdmin
	}
	return &adminPrincipal{
		UserID:       userID,
		Username:     username,
		DisplayName:  displayName,
		Role:         role,
		Legacy:       legacy,
		AuthBypassed: authBypassed,
		SessionID:    sessionID,
	}
}

// RBAC resource domains. Permissions are modeled as `<domain>:read` and
// `<domain>:write` — read covers GET/HEAD/OPTIONS, write covers
// POST/PUT/PATCH/DELETE.
const (
	adminDomainInfrastructure = "infrastructure"
	adminDomainGovernance     = "governance"
	adminDomainUsers          = "users"
	adminDomainFinance        = "finance"
	adminDomainObservability  = "observability"
	adminDomainAlerting       = "alerting"
	adminDomainSecurity       = "security"
	adminDomainAudit          = "audit"
	adminDomainAdminUsers     = "admin-users"
	adminDomainSessions       = "sessions"
	adminDomainSelf           = "session"
)

var allAdminDomains = []string{
	adminDomainInfrastructure,
	adminDomainGovernance,
	adminDomainUsers,
	adminDomainFinance,
	adminDomainObservability,
	adminDomainAlerting,
	adminDomainSecurity,
	adminDomainAudit,
	adminDomainAdminUsers,
	adminDomainSessions,
	adminDomainSelf,
}

// resolveAdminDomain maps a request path to its RBAC domain. matched=false
// means an unknown admin endpoint: RBAC then defaults closed for every role
// except platform-admin (which has full access).
func resolveAdminDomain(path string) (domain string, matched bool) {
	hasPrefix := func(prefix string) bool { return path == prefix || strings.HasPrefix(path, prefix+"/") }

	switch {
	case hasPrefix("/api/admin-users"):
		return adminDomainAdminUsers, true
	case hasPrefix("/api/sessions"):
		return adminDomainSessions, true
	case hasPrefix("/api/session"):
		return adminDomainSelf, true
	case hasPrefix("/api/audit-logs"):
		return adminDomainAudit, true
	case hasPrefix("/api/governance/pricing-overrides"):
		return adminDomainFinance, true
	case hasPrefix("/api/governance/users"):
		return adminDomainUsers, true
	case hasPrefix("/api/governance/providers"),
		hasPrefix("/api/governance/routing-rules"),
		hasPrefix("/api/governance/complexity-analyzer-config"):
		return adminDomainInfrastructure, true
	case hasPrefix("/api/governance"):
		return adminDomainGovernance, true
	case hasPrefix("/api/reports"), hasPrefix("/api/pricing"):
		return adminDomainFinance, true
	case hasPrefix("/api/providers"),
		hasPrefix("/api/models"),
		hasPrefix("/api/routing-rules"),
		hasPrefix("/api/context"),
		hasPrefix("/api/plugins"),
		hasPrefix("/api/cooldown"),
		hasPrefix("/api/catalog"),
		hasPrefix("/api/compression"),
		hasPrefix("/api/skills"),
		hasPrefix("/api/prompt-repo"),
		hasPrefix("/api/keys"):
		return adminDomainInfrastructure, true
	case hasPrefix("/api/mcp-logs"):
		return adminDomainObservability, true
	case hasPrefix("/api/mcp"):
		return adminDomainInfrastructure, true
	case hasPrefix("/api/logs"), hasPrefix("/api/cache"):
		return adminDomainObservability, true
	case hasPrefix("/api/alert-rules"),
		hasPrefix("/api/alert-events"),
		hasPrefix("/api/webhooks"),
		hasPrefix("/api/notifications"):
		return adminDomainAlerting, true
	case hasPrefix("/api/config"),
		hasPrefix("/api/proxy-config"),
		hasPrefix("/api/feature-flags"),
		hasPrefix("/api/oauth"),
		hasPrefix("/api/oauth2"),
		hasPrefix("/api/scim"):
		return adminDomainSecurity, true
	default:
		return "", false
	}
}

func adminMethodIsWrite(method string) bool {
	switch strings.ToUpper(method) {
	case fasthttp.MethodGet, fasthttp.MethodHead, fasthttp.MethodOptions:
		return false
	default:
		return true
	}
}

// adminRoleAllowsDomain reports whether role may perform read/write in the
// given domain. Self-service endpoints (/api/session/*, /api/sessions/*) are
// allowed for every authenticated admin; the session handlers enforce
// ownership (non-platform-admin can only manage their own sessions).
func adminRoleAllowsDomain(role, domain string, write bool) bool {
	if role == tables.AdminRolePlatformAdmin {
		return true
	}
	if domain == adminDomainSelf || domain == adminDomainSessions {
		return true
	}
	switch role {
	case tables.AdminRoleOperator:
		switch domain {
		case adminDomainInfrastructure, adminDomainGovernance, adminDomainObservability, adminDomainAlerting:
			return true
		case adminDomainFinance, adminDomainUsers, adminDomainSecurity, adminDomainAudit:
			return !write
		default:
			return false
		}
	case tables.AdminRoleFinance:
		switch domain {
		case adminDomainFinance:
			return true
		case adminDomainInfrastructure, adminDomainGovernance, adminDomainUsers, adminDomainObservability, adminDomainAlerting, adminDomainSecurity, adminDomainAudit:
			return !write
		default:
			return false
		}
	case tables.AdminRoleAuditor:
		// Auditor is read-only over logs/reports/audit/alerting only.
		switch domain {
		case adminDomainObservability, adminDomainFinance, adminDomainAudit, adminDomainAlerting:
			return !write
		default:
			return false
		}
	}
	return false
}

// adminRequestAllowed is the single centralized RBAC decision for admin API
// routes. Unknown endpoints default closed for every non-platform-admin role.
func adminRequestAllowed(role, method, path string) bool {
	if role == tables.AdminRolePlatformAdmin {
		return true
	}
	if !tables.AdminRoleValid(role) {
		return false
	}
	domain, matched := resolveAdminDomain(path)
	if !matched {
		return false
	}
	write := adminMethodIsWrite(method)
	return adminRoleAllowsDomain(role, domain, write)
}

// adminPermissionsForRole returns the additive permission list surfaced by
// GET /api/session/me for UI navigation hiding. Backend RBAC remains
// authoritative.
func adminPermissionsForRole(role string) []string {
	if !tables.AdminRoleValid(role) {
		return []string{}
	}
	perms := make([]string, 0, len(allAdminDomains)*2)
	for _, domain := range allAdminDomains {
		if adminRoleAllowsDomain(role, domain, false) {
			perms = append(perms, domain+":read")
		}
		if adminRoleAllowsDomain(role, domain, true) {
			perms = append(perms, domain+":write")
		}
	}
	return perms
}

// adminRoleAllowsRead is a convenience for frontend-facing helper responses.
func adminRoleAllowsRead(role, domain string) bool {
	return adminRoleAllowsDomain(role, domain, false)
}
