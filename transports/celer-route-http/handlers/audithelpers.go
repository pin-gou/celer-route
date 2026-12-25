package handlers

import (
	"fmt"
	"strings"
	"time"

	"github.com/pin-gou/celer-route/core/schemas"
	"github.com/pin-gou/celer-route/framework/configstore"
	"github.com/valyala/fasthttp"
)

// Structured security-audit log helpers (goal 5 / S5).
//
// This is deliberately process-log only: no audit table, migration, or audit
// API is added. Each line has a stable key=value shape that operators can
// grep/parse:
//
//	event=<action> actor_type=admin|member actor_id=<id> outcome=<success|failure> at=<UTC RFC3339> <target fields>
//
// Callers must never pass credentials, virtual-key plaintext, invite/reset
// tokens, or passwords as field values. Target identifiers and safe status
// strings only.
const (
	auditActorAdmin  = "admin"
	auditActorMember = "member"
	auditOutcomeOK   = "success"
	auditOutcomeFail = "failure"
)

func auditToken(v string) string {
	v = strings.TrimSpace(v)
	if v == "" || strings.ContainsAny(v, " \t\r\n=") {
		return "unknown"
	}
	return v
}

func auditActorValue(v string) string {
	v = strings.TrimSpace(v)
	if v == "" {
		v = "unknown"
	}
	return fmt.Sprintf("%q", v)
}

// formatAuditEvent renders one line with the common prefix plus ordered
// key/value pairs. Values are quoted with %q so identifiers containing quotes
// or newlines cannot forge extra fields.
func formatAuditEvent(event, actorType, actorID, outcome string, fields ...string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "event=%s actor_type=%s actor_id=%s outcome=%s at=%s",
		auditToken(event), auditToken(actorType), auditActorValue(actorID),
		auditToken(outcome), time.Now().UTC().Format(time.RFC3339))
	for i := 0; i+1 < len(fields); i += 2 {
		key := auditToken(fields[i])
		if key == "unknown" {
			continue
		}
		fmt.Fprintf(&b, " %s=%q", key, fields[i+1])
	}
	return b.String()
}

// logAudit emits a structured audit line through the process logger. Nil-safe
// so handler unit tests that do not install a logger do not panic.
func logAudit(event, actorType, actorID, outcome string, fields ...string) {
	if logger == nil {
		return
	}
	logger.Info("%s", formatAuditEvent(event, actorType, actorID, outcome, fields...))
}

// logAuditWarn is the same structured line at Warn level, used when the
// security action itself succeeded but a follow-up step failed.
func logAuditWarn(event, actorType, actorID, outcome string, fields ...string) {
	if logger == nil {
		return
	}
	logger.Warn("%s", formatAuditEvent(event, actorType, actorID, outcome, fields...))
}

// adminActorFromStore resolves the configured admin username when the request
// carries the admin auth marker. Returns "" when unavailable so logAudit emits
// actor_id="unknown" rather than a forged default.
func adminActorFromStore(ctx *fasthttp.RequestCtx, store configstore.ConfigStore) string {
	if ctx == nil || store == nil {
		return ""
	}
	if isAdmin, ok := ctx.UserValue(schemas.IsLocalAdminContextKey).(bool); !ok || !isAdmin {
		return ""
	}
	cfg, err := store.GetAuthConfig(ctx)
	if err != nil || cfg == nil || cfg.AdminUserName == nil {
		return ""
	}
	return cfg.AdminUserName.GetValue()
}
