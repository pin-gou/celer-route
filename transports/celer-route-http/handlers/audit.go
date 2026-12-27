package handlers

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/pin-gou/celer-route/core/schemas"
	"github.com/pin-gou/celer-route/framework/configstore"
	"github.com/pin-gou/celer-route/framework/configstore/tables"
	"github.com/valyala/fasthttp"
)

// auditLogStore is the narrow write surface persistAuditEvent needs. Any
// configstore.ConfigStore satisfies it, and test fakes can implement just
// CreateAuditLog without the full store interface.
type auditLogStore interface {
	CreateAuditLog(ctx context.Context, entry *tables.TableAuditLog) error
}

// auditUserLookup is the optional user lookup used to enrich member actor
// rows with the actor's email snapshot.
type auditUserLookup interface {
	GetUserByID(ctx context.Context, id string) (*tables.TableUser, error)
}

// Persistent audit trail helpers.
//
// The process-log helpers in audithelpers.go remain the operator-grep backup;
// persistAuditEvent is the best-effort DB write that backs GET /api/audit-logs.
// Hard constraints:
//   - before/after are whitelisted field maps; credentials/tokens/passwords and
//     request payloads are never accepted, even if a caller tries to pass them.
//   - every string field is length-bounded.
//   - a write failure (or an unimplemented test store) must never break the
//     business operation; it is logged and swallowed.
const (
	auditSummaryMaxLen = 500
	auditValueMaxLen   = 1024
	auditJSONMaxBytes  = 8192
	maxAuditMapFields  = 24
)

// auditEvent is the typed input for one persistent audit row.
type auditEvent struct {
	ActorType  string
	ActorID    string
	ActorEmail string
	Action     string
	TargetType string
	TargetID   string
	TeamID     string
	Summary    string
	Before     map[string]any
	After      map[string]any
}

// auditAllowedFields is the action-level whitelist for before_json/after_json.
// Only these keys can ever be serialized. It deliberately includes identifiers
// and safe state labels, never secret-bearing fields.
var auditAllowedFields = map[string]struct{}{
	"role":                      {},
	"role_in_team":              {},
	"previous_role":             {},
	"status":                    {},
	"previous_status":           {},
	"purpose":                   {},
	"existing_account":          {},
	"accepted_via":              {},
	"cancelled_key_request_ids": {},
	"is_active":                 {},
	"disabled_reason":           {},
	"email":                     {},
	"display_name":              {},
	"name":                      {},
	"kind":                      {},
	"provider":                  {},
	"model":                     {},
	"virtual_key_id":            {},
	"vk_id":                     {},
	"user_id":                   {},
	"team_id":                   {},
	"invitation_id":             {},
	"key_request_id":            {},
	"budget_id":                 {},
	"alert_rule_id":             {},
	"alert_event_id":            {},
	"severity":                  {},
	"created_by_user_id":        {},
	"acknowledged_at":           {},
	"acknowledged_by_user_id":   {},
	"acknowledged_by_type":      {},
	"silenced_until":            {},
	"price_id":                  {},
	"reconciliation_id":         {},
	"provider_key_id":           {},
	"key_id":                    {},
	"refresh_status":            {},
	"disabled_virtual_keys":     {},
	"count":                     {},
	"succeeded":                 {},
	"failed":                    {},
	"member_quota_applied":      {},
	"enabled":                   {},
	"metric":                    {},
	"threshold":                 {},
	"comparison":                {},
	"cooldown_minutes":          {},
	"scope_type":                {},
	"scope_id":                  {},
	"decision_note":             {},
	"budget_limit":              {},
	"max_limit":                 {},
	"quota_id":                  {},
	"current_usage":             {},
	"reset_duration":            {},
	"ratio":                     {},
	"mode":                      {},
	"margin_multiplier":         {},
	"allowed_models":            {},
	"blacklisted_models":        {},
	"reason":                    {},
	"outcome":                   {},
	"status_code":               {},
	"channel":                   {},
	"source":                    {},
	"period_start":              {},
	"period_end":                {},
	"trigger":                   {},
	"username":                  {},
	"actor_role":                {},
	"totp_enabled":              {},
	"admin_user_id":             {},
	"revoked_count":             {},
	"session_kind":              {},
	"session_id":                {},
	"password_generated":        {},
	"legacy":                    {},
	"attempts":                  {},
	"event_type":                {},
	"delivery_id":               {},
	"last_error":                {},
}

func truncateAuditString(v string, max int) string {
	if max <= 0 || len(v) <= max {
		return v
	}
	// Trim on a UTF-8 boundary so stored text stays valid.
	cut := max
	for cut > 0 && (v[cut]&0xC0) == 0x80 {
		cut--
	}
	return v[:cut]
}

func sanitizeAuditMap(in map[string]any) map[string]any {
	if len(in) == 0 {
		return nil
	}
	out := make(map[string]any, len(in))
	count := 0
	for k, v := range in {
		if _, ok := auditAllowedFields[k]; !ok {
			continue
		}
		if count >= maxAuditMapFields {
			break
		}
		switch val := v.(type) {
		case nil:
			continue
		case string:
			out[k] = truncateAuditString(val, auditValueMaxLen)
		case bool, float64, float32, int, int32, int64, uint, uint32, uint64:
			out[k] = val
		case *string:
			if val == nil {
				continue
			}
			out[k] = truncateAuditString(*val, auditValueMaxLen)
		case []string:
			items := make([]string, 0, len(val))
			for _, s := range val {
				if len(items) >= 100 {
					break
				}
				items = append(items, truncateAuditString(s, auditValueMaxLen))
			}
			out[k] = items
		default:
			// Structs/maps are never passed through wholesale; callers must
			// supply an explicit whitelisted projection.
			continue
		}
		count++
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func marshalAuditMap(in map[string]any) *string {
	clean := sanitizeAuditMap(in)
	if len(clean) == 0 {
		return nil
	}
	raw, err := json.Marshal(clean)
	if err != nil {
		return nil
	}
	if len(raw) > auditJSONMaxBytes {
		return nil
	}
	s := string(raw)
	return &s
}

func auditRequestID(ctx *fasthttp.RequestCtx) string {
	if ctx == nil {
		return ""
	}
	if id := strings.TrimSpace(string(ctx.Request.Header.Peek("x-request-id"))); id != "" {
		return truncateAuditString(id, 255)
	}
	return uuid.NewString()
}

func auditClientIP(ctx *fasthttp.RequestCtx) string {
	if ctx == nil {
		return ""
	}
	if ip := ctx.RemoteIP(); ip != nil {
		if s := ip.String(); s != "" && s != "<nil>" {
			return truncateAuditString(s, 64)
		}
	}
	addr := strings.TrimSpace(ctx.RemoteAddr().String())
	if addr == "" {
		return ""
	}
	if host, _, err := net.SplitHostPort(addr); err == nil {
		return truncateAuditString(host, 64)
	}
	return truncateAuditString(addr, 64)
}

func auditActorEmail(ctx *fasthttp.RequestCtx, store auditLogStore, actorType, actorID string) string {
	if actorType != auditActorMember || actorID == "" || store == nil {
		return ""
	}
	lookup, ok := store.(auditUserLookup)
	if !ok {
		return ""
	}
	user, err := lookup.GetUserByID(ctx, actorID)
	if err != nil || user == nil || strings.TrimSpace(user.Email) == "" {
		return ""
	}
	return truncateAuditString(strings.ToLower(strings.TrimSpace(user.Email)), 320)
}

func stringPtrOrNil(s string) *string {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	cp := s
	return &cp
}

// buildAuditLogRow converts an auditEvent into the persisted table row. It is
// split out from persistAuditEvent so unit tests can assert the sanitization
// and truncation rules directly.
func buildAuditLogRow(ctx *fasthttp.RequestCtx, store auditLogStore, ev auditEvent) *tables.TableAuditLog {
	now := time.Now().UTC()
	actorType := strings.TrimSpace(ev.ActorType)
	if actorType == "" {
		actorType = tables.AuditActorTypeSystem
	}
	actorID := strings.TrimSpace(ev.ActorID)
	if actorID == "" && actorType == tables.AuditActorTypeSystem {
		actorID = "system"
	}
	email := strings.TrimSpace(ev.ActorEmail)
	if email == "" {
		email = auditActorEmail(ctx, store, actorType, actorID)
	}
	row := &tables.TableAuditLog{
		ID:         uuid.NewString(),
		ActorType:  truncateAuditString(actorType, 20),
		ActorID:    truncateAuditString(actorID, 255),
		ActorEmail: stringPtrOrNil(email),
		Action:     truncateAuditString(strings.TrimSpace(ev.Action), 100),
		TargetType: truncateAuditString(strings.TrimSpace(ev.TargetType), 50),
		TargetID:   stringPtrOrNil(ev.TargetID),
		TeamID:     stringPtrOrNil(ev.TeamID),
		Summary:    truncateAuditString(strings.TrimSpace(ev.Summary), auditSummaryMaxLen),
		BeforeJSON: marshalAuditMap(ev.Before),
		AfterJSON:  marshalAuditMap(ev.After),
		RequestID:  stringPtrOrNil(auditRequestID(ctx)),
		IP:         stringPtrOrNil(auditClientIP(ctx)),
		CreatedAt:  now,
	}
	return row
}

// auditStoreFrom returns the store as a ConfigStore when it implements the full
// interface (RDBConfigStore does), otherwise nil. Used by handlers whose store
// field is a narrow interface for testability.
func auditStoreFrom(v any) configstore.ConfigStore {
	if s, ok := v.(configstore.ConfigStore); ok {
		return s
	}
	return nil
}

// persistAuditEvent writes one audit row best-effort. Failures are logged and
// never propagated to the caller; business handlers therefore stay unchanged
// when the audit store is unavailable.
func persistAuditEvent(ctx *fasthttp.RequestCtx, store auditLogStore, ev auditEvent) {
	if store == nil {
		return
	}
	defer func() {
		if r := recover(); r != nil {
			if logger != nil {
				logger.Warn("audit: failed to persist audit event %s: %v", ev.Action, r)
			}
		}
	}()
	row := buildAuditLogRow(ctx, store, ev)
	if row.Action == "" {
		return
	}
	if err := store.CreateAuditLog(ctx, row); err != nil {
		if logger != nil {
			logger.Warn("audit: failed to persist audit event %s: %v", row.Action, err)
		}
	}
}

// memberActorEmail is a small helper for response-side callers that already
// resolved the user row.
func memberActorEmail(user *tables.TableUser) string {
	if user == nil {
		return ""
	}
	return strings.ToLower(strings.TrimSpace(user.Email))
}

func memberVKAuditTeamID(vk *tables.TableVirtualKey) string {
	if vk == nil {
		return ""
	}
	if vk.TeamID != nil && strings.TrimSpace(*vk.TeamID) != "" {
		return *vk.TeamID
	}
	if vk.ScopeTeamID != nil && strings.TrimSpace(*vk.ScopeTeamID) != "" {
		return *vk.ScopeTeamID
	}
	return ""
}

// auditFailMessage formats a short human-readable failure field for process
// logs without accidentally embedding credentials.
func auditFailMessage(err error) string {
	if err == nil {
		return ""
	}
	return truncateAuditString(fmt.Sprintf("%v", err), 200)
}

// auditMemberActor returns the member session user id from the request
// context, or "" when the middleware did not run.
func auditMemberActor(ctx *fasthttp.RequestCtx) string {
	if ctx == nil {
		return ""
	}
	id, _ := ctx.UserValue(schemas.BifrostContextKeyMemberUserID).(string)
	return strings.TrimSpace(id)
}

// auditRequestActor resolves the acting principal for handlers that serve both
// admin and member-session routes. Member session wins when present (team
// workspace routes are member-only); otherwise resolves the admin username.
func auditRequestActor(ctx *fasthttp.RequestCtx, store configstore.ConfigStore) (actorType, actorID string) {
	if memberID := auditMemberActor(ctx); memberID != "" {
		return auditActorMember, memberID
	}
	return auditActorAdmin, auditAdminActor(ctx, store)
}

// auditAdminActor resolves the admin operator name from the request context
// (admin_users principal when present) or falls back to the legacy AuthConfig
// admin username.
func auditAdminActor(ctx *fasthttp.RequestCtx, store configstore.ConfigStore) (actor string) {
	if ctx == nil {
		return ""
	}
	if p := currentAdminPrincipal(ctx); p != nil && strings.TrimSpace(p.Username) != "" {
		return strings.TrimSpace(p.Username)
	}
	if store == nil {
		return ""
	}
	defer func() {
		if recover() != nil {
			actor = ""
		}
	}()
	if isAdmin, ok := ctx.UserValue(schemas.IsLocalAdminContextKey).(bool); !ok || !isAdmin {
		return ""
	}
	cfg, err := store.GetAuthConfig(ctx)
	if err != nil || cfg == nil || cfg.AdminUserName == nil {
		return ""
	}
	return strings.TrimSpace(cfg.AdminUserName.GetValue())
}

// auditAdminActorIdentity returns the acting admin's stable ID (admin user ID
// when present, else username), display username and role for audit rows.
func auditAdminActorIdentity(ctx *fasthttp.RequestCtx, store configstore.ConfigStore) (actorID, username, role string, legacy bool) {
	if p := currentAdminPrincipal(ctx); p != nil {
		actorID = p.UserID
		if actorID == "" {
			actorID = p.Username
		}
		username = p.Username
		role = p.Role
		legacy = p.Legacy
		return
	}
	username = auditAdminActor(ctx, store)
	actorID = username
	role = tables.AdminRolePlatformAdmin
	legacy = true
	return
}
