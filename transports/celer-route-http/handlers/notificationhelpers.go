package handlers

import (
	"context"
	"fmt"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/pin-gou/celer-route/framework/configstore"
	"github.com/pin-gou/celer-route/framework/configstore/tables"
)

// In-app notification service helpers (P2b / D4).
//
// Hard constraints:
//   - Notification rows never carry credentials, tokens, passwords or request
//     payloads. Event callers build title/body from fixed templates and safe
//     identifiers only; scrubNotificationText is a defensive last line that
//     redacts secret-looking assignments/prefixes and truncates length.
//   - link is restricted to fixed internal relative paths (starts with "/",
//     no protocol-relative "//", no scheme, no query/fragment). Invalid links
//     are dropped rather than persisted.
//   - Writes are best-effort: failures (or a test store without notification
//     methods) are logged and swallowed so business operations never fail or
//     roll back because a notification could not be persisted.
const (
	notificationTitleMaxLen = 255
	notificationBodyMaxLen  = 2000

	notificationKindKeyRequestSubmitted   = "key_request.submitted"
	notificationKindKeyRequestApproved    = "key_request.approved"
	notificationKindKeyRequestRejected    = "key_request.rejected"
	notificationKindKeyRequestCancelled   = "key_request.cancelled"
	notificationKindInvitationReceived    = "invitation.received"
	notificationKindInvitationAccepted    = "invitation.accepted"
	notificationKindInvitationDeclined    = "invitation.declined"
	notificationKindTeamRoleChanged       = "team.role_changed"
	notificationKindTeamMemberRemoved     = "team.member_removed"
	notificationKindTeamMemberLeft        = "team.member_left"
	notificationKindQuotaUpdated          = "quota.updated"
	notificationKindQuotaDeleted          = "quota.deleted"
	notificationKindVirtualKeyExpiring    = "virtual_key.expiring"
	notificationKindAlertTriggered        = "alert.triggered"
	defaultAdminNotificationsWorkspaceURL = "/workspace/governance/teams"
	memberInvitationInboxLink             = "/member/invitations"
)

var (
	notificationSecretAssignmentPattern = regexp.MustCompile(`(?i)\b(password|passwd|pwd|token|secret|api[_-]?key|apikey|authorization|session|cookie|credential|credentials)\b\s*[:=]\s*"?[^\s",;]+"?`)
	notificationSecretPrefixPattern     = regexp.MustCompile(`(?i)\b(?:sk-[A-Za-z0-9_\-]{3,}|bf_[A-Za-z0-9_\-]{3,}|vkey_[A-Za-z0-9_\-]{3,}|bearer\s+[A-Za-z0-9._\-]+)`)
	notificationSensitiveWordPattern    = regexp.MustCompile(`(?i)\b(password|passwd|pwd|token|secret|api[_-]?key|apikey|authorization|bearer)\b`)
)

type notificationEvent struct {
	Audience string
	UserID   string
	TeamID   string
	Kind     string
	Title    string
	Body     string
	Link     string
	TargetID string
}

// truncateNotificationString trims on a UTF-8 boundary so stored text stays
// valid.
func truncateNotificationString(v string, max int) string {
	if max <= 0 || len(v) <= max {
		return v
	}
	cut := max
	for cut > 0 && (v[cut]&0xC0) == 0x80 {
		cut--
	}
	return v[:cut]
}

// isSafeInternalNotificationLink accepts only fixed internal relative paths:
// must start with "/", must not be protocol-relative ("//"), must not contain
// a scheme (http://, https://, javascript:, data:, etc.), query/fragment, or
// whitespace/control characters.
func isSafeInternalNotificationLink(raw string) bool {
	link := strings.TrimSpace(raw)
	if link == "" {
		return false
	}
	if !strings.HasPrefix(link, "/") || strings.HasPrefix(link, "//") {
		return false
	}
	if len(link) > 500 {
		return false
	}
	for _, r := range link {
		if r <= 0x20 || r == 0x7f || r == '\\' {
			return false
		}
	}
	lower := strings.ToLower(link)
	for _, bad := range []string{"://", "javascript:", "data:", "vbscript:", "token=", "session=", "password=", "secret="} {
		if strings.Contains(lower, bad) {
			return false
		}
	}
	if strings.ContainsAny(link, "?#") {
		return false
	}
	if _, err := url.ParseRequestURI(link); err != nil {
		return false
	}
	return true
}

func sanitizeNotificationLink(raw string) *string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil
	}
	if !isSafeInternalNotificationLink(trimmed) {
		if logger != nil {
			logger.Warn("notifications: dropping unsafe link %q", truncateNotificationString(trimmed, 120))
		}
		return nil
	}
	cp := trimmed
	return &cp
}

// scrubNotificationText defensively rejects secret-looking content and
// sensitive keywords. Event callers already avoid user content; if a future
// caller accidentally passes one of these patterns the whole field collapses
// to "[redacted]" so no adjacent value (e.g. "my password is X") can survive.
func scrubNotificationText(v string, max int) string {
	out := strings.TrimSpace(v)
	if out == "" {
		return ""
	}
	if notificationSecretAssignmentPattern.MatchString(out) ||
		notificationSecretPrefixPattern.MatchString(out) ||
		notificationSensitiveWordPattern.MatchString(out) {
		return "[redacted]"
	}
	return truncateNotificationString(out, max)
}

func notificationStringPtrOrNil(s string) *string {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	cp := s
	return &cp
}

// sanitizeNotificationLabel strips control characters/CRLF, collapses
// whitespace, scrubs secret-looking words and truncates a user-controlled
// label (team name, display name) before it is embedded in a notification
// template. Returns "" when the value cannot be shown safely.
func sanitizeNotificationLabel(raw string, max int) string {
	if max <= 0 {
		max = 120
	}
	var b strings.Builder
	for _, r := range raw {
		if r < 0x20 || r == 0x7f {
			b.WriteRune(' ')
			continue
		}
		b.WriteRune(r)
	}
	cleaned := strings.Join(strings.Fields(b.String()), " ")
	if cleaned == "" {
		return ""
	}
	cleaned = scrubNotificationText(cleaned, max)
	if cleaned == "[redacted]" {
		return ""
	}
	return cleaned
}

func sanitizeInvitationRoleLabel(role string) string {
	switch strings.TrimSpace(role) {
	case tables.TeamMemberRoleOwner, tables.TeamMemberRoleAdmin, tables.TeamMemberRoleMember:
		return strings.TrimSpace(role)
	default:
		return tables.TeamMemberRoleMember
	}
}

// buildNotificationRow normalizes one event into a persistable table row.
// It returns nil when the event cannot form a valid row (missing user scope
// for a member notification, empty title/kind). Invalid links are dropped.
func buildNotificationRow(ev notificationEvent, now time.Time) *tables.TableNotification {
	if now.IsZero() {
		now = time.Now().UTC()
	} else {
		now = now.UTC()
	}
	audience := strings.TrimSpace(ev.Audience)
	if audience == "" {
		audience = tables.NotificationAudienceUser
	}
	userID := strings.TrimSpace(ev.UserID)
	switch audience {
	case tables.NotificationAudienceUser:
		if userID == "" {
			return nil
		}
	case tables.NotificationAudienceAdmin:
		userID = ""
	default:
		return nil
	}
	kind := truncateNotificationString(strings.TrimSpace(ev.Kind), 64)
	if kind == "" {
		return nil
	}
	title := scrubNotificationText(ev.Title, notificationTitleMaxLen)
	if title == "" {
		return nil
	}
	body := scrubNotificationText(ev.Body, notificationBodyMaxLen)
	return &tables.TableNotification{
		Audience:  audience,
		UserID:    notificationStringPtrOrNil(userID),
		TeamID:    notificationStringPtrOrNil(ev.TeamID),
		Kind:      kind,
		Title:     title,
		Body:      body,
		Link:      sanitizeNotificationLink(ev.Link),
		TargetID:  notificationStringPtrOrNil(ev.TargetID),
		CreatedAt: now,
	}
}

// persistNotificationBestEffort writes one notification; failures and panics
// are logged and swallowed.
func persistNotificationBestEffort(ctx context.Context, store configstore.ConfigStore, ev notificationEvent) {
	if store == nil {
		return
	}
	defer func() {
		if r := recover(); r != nil {
			if logger != nil {
				logger.Warn("notifications: failed to persist %s notification: %v", ev.Kind, r)
			}
		}
	}()
	row := buildNotificationRow(ev, time.Now().UTC())
	if row == nil {
		if logger != nil {
			logger.Warn("notifications: skipped invalid %s notification", ev.Kind)
		}
		return
	}
	if err := store.CreateNotification(ctx, row); err != nil {
		if logger != nil {
			logger.Warn("notifications: failed to persist %s notification: %v", row.Kind, err)
		}
	}
}

// persistNotificationsBestEffort writes a fan-out batch; failures and panics
// are logged and swallowed.
func persistNotificationsBestEffort(ctx context.Context, store configstore.ConfigStore, events []notificationEvent) {
	if store == nil || len(events) == 0 {
		return
	}
	defer func() {
		if r := recover(); r != nil {
			if logger != nil {
				logger.Warn("notifications: failed to persist notification batch: %v", r)
			}
		}
	}()
	now := time.Now().UTC()
	rows := make([]tables.TableNotification, 0, len(events))
	for _, ev := range events {
		if row := buildNotificationRow(ev, now); row != nil {
			rows = append(rows, *row)
		}
	}
	if len(rows) == 0 {
		return
	}
	if err := store.CreateNotifications(ctx, rows); err != nil {
		if logger != nil {
			logger.Warn("notifications: failed to persist %d notification(s): %v", len(rows), err)
		}
	}
}

// teamManagerUserIDs resolves active team owners/admins for a team. Removal,
// invitation, and request events fan out to this set. Lookup failures degrade
// to an empty list (best-effort).
func teamManagerUserIDs(ctx context.Context, store configstore.ConfigStore, teamID, excludeUserID string) []string {
	if store == nil || strings.TrimSpace(teamID) == "" {
		return nil
	}
	var members []tables.TableTeamMember
	func() {
		defer func() {
			if r := recover(); r != nil {
				if logger != nil {
					logger.Warn("notifications: failed to list team managers for team %s: %v", teamID, r)
				}
				members = nil
			}
		}()
		rows, err := store.ListTeamMembers(ctx, teamID)
		if err != nil {
			if logger != nil {
				logger.Warn("notifications: failed to list team managers for team %s: %v", teamID, err)
			}
			return
		}
		members = rows
	}()
	seen := make(map[string]struct{})
	out := make([]string, 0, len(members))
	for i := range members {
		m := members[i]
		if m.Status != tables.TeamMemberStatusActive {
			continue
		}
		if m.RoleInTeam != tables.TeamMemberRoleOwner && m.RoleInTeam != tables.TeamMemberRoleAdmin {
			continue
		}
		userID := strings.TrimSpace(m.UserID)
		if userID == "" || userID == excludeUserID {
			continue
		}
		if _, ok := seen[userID]; ok {
			continue
		}
		seen[userID] = struct{}{}
		out = append(out, userID)
	}
	sort.Strings(out)
	return out
}

func userExistsBestEffort(ctx context.Context, store configstore.ConfigStore, userID string) bool {
	if store == nil || strings.TrimSpace(userID) == "" {
		return false
	}
	exists := false
	func() {
		defer func() {
			if r := recover(); r != nil {
				if logger != nil {
					logger.Warn("notifications: failed to resolve user %s: %v", userID, r)
				}
				exists = false
			}
		}()
		user, err := store.GetUserByID(ctx, userID)
		if err != nil {
			if logger != nil {
				logger.Warn("notifications: failed to resolve user %s: %v", userID, err)
			}
			return
		}
		exists = user != nil
	}()
	return exists
}

func teamWorkspaceNotificationLink(teamID string) string {
	if strings.TrimSpace(teamID) == "" {
		return "/member/home"
	}
	return "/member/teams/" + url.PathEscape(teamID)
}

func adminTeamWorkspaceNotificationLink(teamID string) string {
	if strings.TrimSpace(teamID) == "" {
		return defaultAdminNotificationsWorkspaceURL
	}
	return "/workspace/governance/teams/" + url.PathEscape(teamID)
}

// notifyTeamManagersBestEffort fans out one notification to every active
// owner/admin of a team (optionally excluding one user id).
func notifyTeamManagersBestEffort(ctx context.Context, store configstore.ConfigStore, teamID, excludeUserID, kind, title, body, link, targetID string) {
	recipients := teamManagerUserIDs(ctx, store, teamID, excludeUserID)
	if len(recipients) == 0 {
		return
	}
	events := make([]notificationEvent, 0, len(recipients))
	for _, uid := range recipients {
		events = append(events, notificationEvent{
			Audience: tables.NotificationAudienceUser,
			UserID:   uid,
			TeamID:   teamID,
			Kind:     kind,
			Title:    title,
			Body:     body,
			Link:     link,
			TargetID: targetID,
		})
	}
	persistNotificationsBestEffort(ctx, store, events)
}

func notifyAdminBestEffort(ctx context.Context, store configstore.ConfigStore, teamID, kind, title, body, link, targetID string) {
	persistNotificationBestEffort(ctx, store, notificationEvent{
		Audience: tables.NotificationAudienceAdmin,
		TeamID:   teamID,
		Kind:     kind,
		Title:    title,
		Body:     body,
		Link:     link,
		TargetID: targetID,
	})
}

func notifyMemberBestEffort(ctx context.Context, store configstore.ConfigStore, userID, teamID, kind, title, body, link, targetID string) {
	if strings.TrimSpace(userID) == "" {
		return
	}
	persistNotificationBestEffort(ctx, store, notificationEvent{
		Audience: tables.NotificationAudienceUser,
		UserID:   userID,
		TeamID:   teamID,
		Kind:     kind,
		Title:    title,
		Body:     body,
		Link:     link,
		TargetID: targetID,
	})
}

func notifyMemberIfExistsBestEffort(ctx context.Context, store configstore.ConfigStore, userID, teamID, kind, title, body, link, targetID string) {
	if !userExistsBestEffort(ctx, store, userID) {
		return
	}
	notifyMemberBestEffort(ctx, store, userID, teamID, kind, title, body, link, targetID)
}

// notifyKeyRequestSubmittedBestEffort implements the submit-side routing:
// join_team/add_vk fan out to the team's active owner/admin; extend_quota is
// platform-admin-owned and writes an admin-audience notification instead.
func notifyKeyRequestSubmittedBestEffort(ctx context.Context, store configstore.ConfigStore, req *tables.TableKeyRequest) {
	if req == nil || store == nil {
		return
	}
	switch req.Kind {
	case tables.KeyRequestKindJoinTeam:
		notifyTeamManagersBestEffort(ctx, store, req.TeamID, req.UserID, notificationKindKeyRequestSubmitted,
			"New join request",
			"A member submitted a request to join the team.",
			teamWorkspaceNotificationLink(req.TeamID), req.ID)
	case tables.KeyRequestKindAddVK:
		notifyTeamManagersBestEffort(ctx, store, req.TeamID, req.UserID, notificationKindKeyRequestSubmitted,
			"New virtual key request",
			"A member submitted a request for a new virtual key.",
			teamWorkspaceNotificationLink(req.TeamID), req.ID)
	case tables.KeyRequestKindExtendQuota:
		// extend_quota is decided by platform administrators; the team's
		// owner/admin can still see the pending request in their workspace, so
		// notify both the team managers and the admin audience.
		notifyTeamManagersBestEffort(ctx, store, req.TeamID, req.UserID, notificationKindKeyRequestSubmitted,
			"New quota extension request",
			"A member submitted a quota extension request that requires platform administrator review.",
			teamWorkspaceNotificationLink(req.TeamID), req.ID)
		notifyAdminBestEffort(ctx, store, req.TeamID, notificationKindKeyRequestSubmitted,
			"New quota extension request",
			"A member submitted a quota extension request that requires platform administrator review.",
			"/workspace/governance/key-requests", req.ID)
	}
}

// notifyKeyRequestDecisionBestEffort notifies the applicant of an approve or
// reject decision (shared by admin and team-workspace paths). When an
// extend_quota approval actually applied a quota, a separate quota.updated
// notification is also written.
func notifyKeyRequestDecisionBestEffort(ctx context.Context, store configstore.ConfigStore, req *tables.TableKeyRequest, approved, memberQuotaApplied bool) {
	if req == nil || store == nil {
		return
	}
	if approved {
		body := "Your request was approved."
		if memberQuotaApplied {
			body = "Your quota extension request was approved and your quota was updated."
		}
		notifyMemberBestEffort(ctx, store, req.UserID, req.TeamID, notificationKindKeyRequestApproved,
			"Request approved", body, "/member/requests", req.ID)
		if memberQuotaApplied {
			notifyMemberBestEffort(ctx, store, req.UserID, req.TeamID, notificationKindQuotaUpdated,
				"Quota updated",
				"Your personal quota was updated after the approved request.",
				"/member/usage", req.ID)
		}
		return
	}
	notifyMemberBestEffort(ctx, store, req.UserID, req.TeamID, notificationKindKeyRequestRejected,
		"Request rejected",
		"Your request was rejected. Open your requests page for details.",
		"/member/requests", req.ID)
}

func notifyKeyRequestCancelledBestEffort(ctx context.Context, store configstore.ConfigStore, req *tables.TableKeyRequest) {
	if req == nil || store == nil {
		return
	}
	notifyTeamManagersBestEffort(ctx, store, req.TeamID, req.UserID, notificationKindKeyRequestCancelled,
		"Request withdrawn",
		"A member withdrew a pending team request.",
		teamWorkspaceNotificationLink(req.TeamID), req.ID)
}

func notifyJoinRequestAutoCancelledBestEffort(ctx context.Context, store configstore.ConfigStore, req *tables.TableKeyRequest) {
	if req == nil || store == nil {
		return
	}
	notifyTeamManagersBestEffort(ctx, store, req.TeamID, req.UserID, notificationKindKeyRequestCancelled,
		"Join request closed",
		"A pending join request was closed because the invitation was accepted.",
		teamWorkspaceNotificationLink(req.TeamID), req.ID)
}

// notifyInvitationReceivedBestEffort writes one in-app inbox notification for
// an existing ACTIVE user whose normalized email matches a newly created or
// resent team_invite. New addresses, disabled/pending accounts and
// password_reset rows never receive an in-app invitation notification. The
// notification never carries the invitation token or any link beyond the
// fixed member inbox path; resend dedupes on (kind, user, target_id=invite id)
// so repeated resends of the same invitation row do not spam the inbox.
func notifyInvitationReceivedBestEffort(ctx context.Context, store configstore.ConfigStore, inv *tables.TableInvitation) {
	if store == nil || inv == nil || inv.EffectivePurpose() != tables.InvitationPurposeTeamInvite {
		return
	}
	defer func() {
		if r := recover(); r != nil {
			if logger != nil {
				logger.Warn("notifications: failed to persist %s notification: %v", notificationKindInvitationReceived, r)
			}
		}
	}()
	email := strings.ToLower(strings.TrimSpace(inv.Email))
	if email == "" || strings.TrimSpace(inv.ID) == "" {
		return
	}
	user, err := store.GetUserByEmail(ctx, email)
	if err != nil {
		if logger != nil {
			logger.Warn("notifications: failed to resolve invitee %s: %v", email, err)
		}
		return
	}
	if user == nil || user.Status != tables.UserStatusActive || strings.TrimSpace(user.ID) == "" {
		return
	}
	exists, err := store.NotificationTargetExists(ctx, notificationKindInvitationReceived, tables.NotificationAudienceUser, user.ID, inv.ID)
	if err != nil {
		if logger != nil {
			logger.Warn("notifications: dedupe check for %s failed: %v", notificationKindInvitationReceived, err)
		}
		return
	}
	if exists {
		return
	}
	teamName := ""
	teamID := strings.TrimSpace(inv.TeamID)
	if teamID != "" {
		if team, terr := store.GetTeam(ctx, teamID); terr == nil && team != nil {
			teamName = sanitizeNotificationLabel(team.Name, 120)
		}
	}
	role := sanitizeInvitationRoleLabel(inv.RoleInTeam)
	body := fmt.Sprintf("You were invited to join a team as %s. Open your invitations to accept or decline.", role)
	if teamName != "" {
		body = fmt.Sprintf("You were invited to join the team \"%s\" as %s. Open your invitations to accept or decline.", teamName, role)
	}
	persistNotificationBestEffort(ctx, store, notificationEvent{
		Audience: tables.NotificationAudienceUser,
		UserID:   user.ID,
		TeamID:   teamID,
		Kind:     notificationKindInvitationReceived,
		Title:    "Team invitation received",
		Body:     body,
		Link:     memberInvitationInboxLink,
		TargetID: inv.ID,
	})
}

func notifyInvitationAcceptedBestEffort(ctx context.Context, store configstore.ConfigStore, teamID, invitationID, acceptedUserID string) {
	notifyTeamManagersBestEffort(ctx, store, teamID, acceptedUserID, notificationKindInvitationAccepted,
		"Invitation accepted",
		"An invitation to join the team was accepted.",
		teamWorkspaceNotificationLink(teamID), invitationID)
}

func notifyInvitationDeclinedBestEffort(ctx context.Context, store configstore.ConfigStore, inv *tables.TableInvitation) {
	if inv == nil || store == nil {
		return
	}
	recipients := map[string]struct{}{}
	for _, uid := range teamManagerUserIDs(ctx, store, inv.TeamID, "") {
		recipients[uid] = struct{}{}
	}
	creatorID := strings.TrimSpace(inv.CreatedByUserID)
	creatorIsUser := false
	if creatorID != "" && userExistsBestEffort(ctx, store, creatorID) {
		creatorIsUser = true
		recipients[creatorID] = struct{}{}
	}
	if len(recipients) > 0 {
		ids := make([]string, 0, len(recipients))
		for uid := range recipients {
			ids = append(ids, uid)
		}
		sort.Strings(ids)
		events := make([]notificationEvent, 0, len(ids))
		for _, uid := range ids {
			events = append(events, notificationEvent{
				Audience: tables.NotificationAudienceUser,
				UserID:   uid,
				TeamID:   inv.TeamID,
				Kind:     notificationKindInvitationDeclined,
				Title:    "Invitation declined",
				Body:     "An invitation to join the team was declined.",
				Link:     teamWorkspaceNotificationLink(inv.TeamID),
				TargetID: inv.ID,
			})
		}
		persistNotificationsBestEffort(ctx, store, events)
	}
	if creatorID != "" && !creatorIsUser {
		// Admin-created invitation: the creator id is the admin username, not a
		// member user id. Notify the admin audience instead.
		notifyAdminBestEffort(ctx, store, inv.TeamID, notificationKindInvitationDeclined,
			"Invitation declined",
			"An invitation to join the team was declined.",
			adminTeamWorkspaceNotificationLink(inv.TeamID), inv.ID)
	}
}

func notifyTeamRoleChangedBestEffort(ctx context.Context, store configstore.ConfigStore, teamID, userID, oldRole, newRole string) {
	if oldRole == newRole {
		return
	}
	notifyMemberIfExistsBestEffort(ctx, store, userID, teamID, notificationKindTeamRoleChanged,
		"Team role updated",
		fmt.Sprintf("Your role in the team changed from %s to %s.", oldRole, newRole),
		"/member/home", userID)
}

func notifyTeamMemberRemovedBestEffort(ctx context.Context, store configstore.ConfigStore, teamID, userID string) {
	notifyMemberIfExistsBestEffort(ctx, store, userID, teamID, notificationKindTeamMemberRemoved,
		"Removed from team",
		"You were removed from a team.",
		"/member/home", userID)
}

func notifyTeamMemberLeftBestEffort(ctx context.Context, store configstore.ConfigStore, teamID, userID string) {
	notifyTeamManagersBestEffort(ctx, store, teamID, userID, notificationKindTeamMemberLeft,
		"Team member left",
		"A member left the team.",
		teamWorkspaceNotificationLink(teamID), userID)
}

func notifyTeamMemberQuotaUpdatedBestEffort(ctx context.Context, store configstore.ConfigStore, teamID, userID, quotaID string) {
	notifyMemberIfExistsBestEffort(ctx, store, userID, teamID, notificationKindQuotaUpdated,
		"Team quota updated",
		"Your team-scoped quota was updated.",
		"/member/usage", quotaID)
}

func notifyTeamMemberQuotaDeletedBestEffort(ctx context.Context, store configstore.ConfigStore, teamID, userID, quotaID string) {
	notifyMemberIfExistsBestEffort(ctx, store, userID, teamID, notificationKindQuotaDeleted,
		"Team quota removed",
		"Your team-scoped quota was removed; default limits now apply.",
		"/member/usage", quotaID)
}
