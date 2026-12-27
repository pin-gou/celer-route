package handlers

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/pin-gou/celer-route/framework/configstore"
	"github.com/pin-gou/celer-route/framework/configstore/tables"
	"github.com/pin-gou/celer-route/framework/extnotify"
	"github.com/valyala/fasthttp"
)

// Batch team invitation creation (J3). Both the platform-admin surface and
// the team owner/admin workspace share this processing helper so per-item
// validation, owner-role restrictions, old-pending revocation, email enqueue,
// in-app notification, and audit semantics stay identical to single create.
//
// Design notes:
//   - Per-item results are always returned; one bad invitee never rolls back
//     invites that were already created.
//   - Tokens/links are returned only in the success result for manual fallback
//     and are never written to logs, audit rows, notifications, or delivery
//     rows.
//   - Failure results only carry sanitized fixed reasons (never raw internal
//     errors).

const maxBatchInvitationItems = 50

type batchInvitationItem struct {
	Email string `json:"email"`
	Role  string `json:"role,omitempty"`
}

type batchInvitationPayload struct {
	Invitees   []batchInvitationItem `json:"invitees,omitempty"`
	Emails     []string              `json:"emails,omitempty"`
	Role       string                `json:"role,omitempty"`
	TTLSeconds int                   `json:"ttl_seconds,omitempty"`
}

type batchInvitationOptions struct {
	TeamID     string
	ActorType  string
	ActorID    string
	TTL        time.Duration
	Items      []batchInvitationItem
	CheckRole  func(role string) (status int, code, reason string)
	NotifySvc  *extnotify.Service
	Store      configstore.ConfigStore
	PersistCtx *fasthttp.RequestCtx
}

func parseBatchInvitationPayload(body []byte) ([]batchInvitationItem, time.Duration, string) {
	payload := batchInvitationPayload{}
	if len(body) > 0 {
		if err := json.Unmarshal(body, &payload); err != nil {
			return nil, 0, "Invalid request payload"
		}
	}
	defaultRole := strings.TrimSpace(payload.Role)
	if defaultRole == "" {
		defaultRole = tables.TeamMemberRoleMember
	}
	items := make([]batchInvitationItem, 0, len(payload.Invitees)+len(payload.Emails))
	if len(payload.Invitees) > 0 {
		for _, item := range payload.Invitees {
			role := strings.TrimSpace(item.Role)
			if role == "" {
				role = defaultRole
			}
			items = append(items, batchInvitationItem{Email: item.Email, Role: role})
		}
	} else {
		for _, email := range payload.Emails {
			items = append(items, batchInvitationItem{Email: email, Role: defaultRole})
		}
	}
	if len(items) == 0 {
		return nil, 0, "At least one invitee email is required"
	}
	if len(items) > maxBatchInvitationItems {
		return nil, 0, fmt.Sprintf("A batch can contain at most %d invitees", maxBatchInvitationItems)
	}
	ttl := tables.DefaultInvitationTTL
	if payload.TTLSeconds > 0 {
		ttl = time.Duration(payload.TTLSeconds) * time.Second
		if ttl > 30*24*time.Hour {
			ttl = 30 * 24 * time.Hour
		}
	}
	return items, ttl, ""
}

func batchResultEmail(raw string) string {
	trimmed := strings.ToLower(strings.TrimSpace(raw))
	if len(trimmed) > invitationEmailMaxLen {
		trimmed = trimmed[:invitationEmailMaxLen]
	}
	return trimmed
}

func batchInvitationFailure(email, role string, status int, code, reason string) map[string]any {
	return map[string]any{
		"ok":          false,
		"email":       email,
		"role":        role,
		"status_code": status,
		"code":        code,
		"reason":      reason,
	}
}

func invitationBatchErrorCode(err error) (int, string, string) {
	switch {
	case errors.Is(err, errTeamManagementTeamNotFound):
		return fasthttp.StatusNotFound, "team_not_found", "Team not found"
	case errors.Is(err, errTeamManagementMemberAlreadyActive):
		return fasthttp.StatusConflict, "already_member", err.Error()
	case errors.Is(err, errInvalidInvitationEmailAddress):
		return fasthttp.StatusBadRequest, "invalid_email", "Valid email is required"
	default:
		return fasthttp.StatusInternalServerError, "create_failed", "Failed to create invitation"
	}
}

func processInvitationBatch(opts batchInvitationOptions) map[string]any {
	results := make([]map[string]any, 0, len(opts.Items))
	seen := make(map[string]struct{}, len(opts.Items))
	succeeded, failed := 0, 0

	for _, item := range opts.Items {
		email, emailErr := normalizeInvitationEmail(item.Email)
		role := strings.TrimSpace(item.Role)
		if role == "" {
			role = tables.TeamMemberRoleMember
		}
		if emailErr != nil {
			failed++
			results = append(results, batchInvitationFailure(batchResultEmail(item.Email), role, fasthttp.StatusBadRequest, "invalid_email", "Valid email is required"))
			continue
		}
		if _, dup := seen[email]; dup {
			failed++
			results = append(results, batchInvitationFailure(email, role, fasthttp.StatusBadRequest, "duplicate_email", "Duplicate email in batch"))
			continue
		}
		seen[email] = struct{}{}
		switch role {
		case tables.TeamMemberRoleOwner, tables.TeamMemberRoleAdmin, tables.TeamMemberRoleMember:
		default:
			failed++
			results = append(results, batchInvitationFailure(email, role, fasthttp.StatusBadRequest, "invalid_role", "role must be owner, admin or member"))
			continue
		}
		if opts.CheckRole != nil {
			if status, code, reason := opts.CheckRole(role); status != 0 {
				failed++
				results = append(results, batchInvitationFailure(email, role, status, code, reason))
				continue
			}
		}
		inv, err := createInvitationRecord(opts.PersistCtx, opts.Store, opts.TeamID, email, role, opts.ActorID, opts.TTL)
		if err != nil {
			status, code, reason := invitationBatchErrorCode(err)
			if status >= fasthttp.StatusInternalServerError && logger != nil {
				logger.Warn("invitation batch create failed for %s: %v", email, err)
			}
			logAudit("invitation.create", opts.ActorType, opts.ActorID, auditOutcomeFail,
				"team_id", opts.TeamID, "reason", code)
			failed++
			results = append(results, batchInvitationFailure(email, role, status, code, reason))
			continue
		}
		logAudit("invitation.create", opts.ActorType, opts.ActorID, auditOutcomeOK,
			"team_id", opts.TeamID, "invitation_id", inv.ID, "role", inv.RoleInTeam)
		persistAuditEvent(opts.PersistCtx, opts.Store, auditEvent{
			ActorType:  opts.ActorType,
			ActorID:    opts.ActorID,
			Action:     "invitation.create",
			TargetType: "invitation",
			TargetID:   inv.ID,
			TeamID:     opts.TeamID,
			Summary:    fmt.Sprintf("created invitation for %s as %s", inv.Email, inv.RoleInTeam),
			After: map[string]any{
				"team_id":       opts.TeamID,
				"invitation_id": inv.ID,
				"email":         inv.Email,
				"role_in_team":  inv.RoleInTeam,
				"status":        inv.Status,
				"purpose":       inv.Purpose,
			},
		})
		emailStatus := enqueueInvitationEmailBestEffort(opts.PersistCtx, opts.NotifySvc, inv)
		notifyInvitationReceivedBestEffort(opts.PersistCtx, opts.Store, inv)
		invView := attachInvitationEmailStatus(invitationView(inv), inv, emailStatus)
		succeeded++
		results = append(results, map[string]any{
			"ok":             true,
			"email":          inv.Email,
			"role":           inv.RoleInTeam,
			"status_code":    fasthttp.StatusCreated,
			"invitation":     invView,
			"invitation_id":  inv.ID,
			"token":          inv.Token,
			"link":           "/invite/" + inv.Token,
			"email_status":   emailStatus.Status,
			"email_delivery": emailDeliveryMapFromStatus(emailStatus),
		})
	}

	total := len(opts.Items)
	outcome := auditOutcomeOK
	if succeeded == 0 {
		outcome = auditOutcomeFail
	}
	logAudit("invitation.batch_create", opts.ActorType, opts.ActorID, outcome,
		"team_id", opts.TeamID, "count", fmt.Sprintf("%d", total),
		"succeeded", fmt.Sprintf("%d", succeeded), "failed", fmt.Sprintf("%d", failed))
	persistAuditEvent(opts.PersistCtx, opts.Store, auditEvent{
		ActorType:  opts.ActorType,
		ActorID:    opts.ActorID,
		Action:     "invitation.batch_create",
		TargetType: "team",
		TargetID:   opts.TeamID,
		TeamID:     opts.TeamID,
		Summary:    fmt.Sprintf("batch invitation create: %d succeeded, %d failed (total %d)", succeeded, failed, total),
		After: map[string]any{
			"team_id":   opts.TeamID,
			"count":     total,
			"succeeded": succeeded,
			"failed":    failed,
		},
	})
	return map[string]any{
		"results":   results,
		"total":     total,
		"succeeded": succeeded,
		"failed":    failed,
	}
}
