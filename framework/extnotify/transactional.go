package extnotify

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"
	"unicode"

	"github.com/google/uuid"
	"github.com/pin-gou/celer-route/framework/configstore"
	"github.com/pin-gou/celer-route/framework/configstore/tables"
)

// Transactional (account lifecycle) email event types.
//
// These reuse the external_notification_deliveries queue and the
// external_notification_delivery sidekiq drain job. Unlike alert emails, the
// sole recipient is always the invitation row's normalized email; request
// callers can never choose recipients or CCs, and delivery rows never store
// tokens, full links, subjects or bodies. The token/link/template are rendered
// only in-memory inside the worker from the current invitation row.
const (
	EventInvitationTeamInvite    = "invitation.team_invite"
	EventInvitationPasswordReset = "invitation.password_reset"
	// EventInvitationReminder is reserved for the follow-up expiry reminder
	// pipeline (J3); templates reuse the team invitation path.
	EventInvitationReminder = "invitation.reminder"
)

// TransactionalEventTypes returns the canonical transactional event set.
func TransactionalEventTypes() []string {
	return []string{
		EventInvitationTeamInvite,
		EventInvitationPasswordReset,
		EventInvitationReminder,
	}
}

// IsTransactionalEventType reports whether eventType is a transactional email
// event handled by the invitation renderer instead of the alert templates.
func IsTransactionalEventType(eventType string) bool {
	switch strings.TrimSpace(eventType) {
	case EventInvitationTeamInvite, EventInvitationPasswordReset, EventInvitationReminder:
		return true
	default:
		return false
	}
}

// EventTypeForInvitationPurpose maps an invitation purpose to its email event.
func EventTypeForInvitationPurpose(purpose string) string {
	switch strings.TrimSpace(purpose) {
	case tables.InvitationPurposePasswordReset:
		return EventInvitationPasswordReset
	default:
		return EventInvitationTeamInvite
	}
}

// TransactionalDeliveryStatus is the sanitized delivery state returned to
// handlers and status APIs. It never carries token, link, subject, body or
// credentials. Status is one of queued/sent/failed/disabled/not_configured or
// not_sent (enabled channel with no delivery row yet).
type TransactionalDeliveryStatus struct {
	EventType   string     `json:"event_type,omitempty"`
	Status      string     `json:"status"`
	Reason      string     `json:"reason,omitempty"`
	DeliveryID  string     `json:"delivery_id,omitempty"`
	Attempts    int        `json:"attempts,omitempty"`
	LastError   string     `json:"last_error,omitempty"`
	NextRetryAt *time.Time `json:"next_retry_at,omitempty"`
	SentAt      *time.Time `json:"sent_at,omitempty"`
	UpdatedAt   *time.Time `json:"updated_at,omitempty"`
}

// queuedDeliverySuperseder cancels older queued deliveries for the same
// transactional event/invitation before a newer one is enqueued, avoiding
// duplicate emails after a resend rotates the token. Implemented by
// RDBConfigStore and test fakes; optional so narrow test stores keep working.
type queuedDeliverySuperseder interface {
	SupersedeQueuedExternalNotificationDeliveries(ctx context.Context, eventType, eventID string, now time.Time) (int64, error)
}

// auditLogWriter is the narrow persistent-audit surface used for terminal
// transactional email outcomes. Implemented by RDBConfigStore and test fakes.
type auditLogWriter interface {
	CreateAuditLog(ctx context.Context, entry *tables.TableAuditLog) error
}

// TransactionalStatus returns the sanitized transactional email readiness
// view for channel status APIs.
func (s *Service) TransactionalStatus() TransactionalStatus {
	if s == nil {
		return (&Config{}).Normalize().TransactionalStatus()
	}
	return s.config.TransactionalStatus()
}

// EnqueueInvitationEmail validates the current invitation, cancels older
// queued rows for the same event + invitation, inserts one queued delivery
// row (without token/link/body) and wakes the async drain job. It never does
// network I/O and never fails the caller's business request: errors are
// reported as safe status values.
func (s *Service) EnqueueInvitationEmail(ctx context.Context, eventType, invitationID string) TransactionalDeliveryStatus {
	eventType = strings.TrimSpace(eventType)
	invitationID = strings.TrimSpace(invitationID)
	result := TransactionalDeliveryStatus{EventType: eventType}
	if s == nil || s.config == nil || s.store == nil {
		result.Status = "disabled"
		result.Reason = "smtp_disabled"
		return result
	}
	chanStatus := s.config.TransactionalStatus()
	if chanStatus.Status != "enabled" {
		result.Status = chanStatus.Status
		result.Reason = chanStatus.Reason
		return result
	}
	if !IsTransactionalEventType(eventType) {
		result.Status = "disabled"
		result.Reason = "unsupported_event"
		result.LastError = "unsupported transactional email event"
		return result
	}
	if invitationID == "" {
		result.Status = "disabled"
		result.Reason = "invitation_missing"
		result.LastError = "invitation reference is required"
		return result
	}
	inv, err := s.store.GetInvitationByID(ctx, invitationID)
	if err != nil {
		s.warn("extnotify: load invitation %s for transactional email failed: %v", invitationID, err)
		result.Status = "failed"
		result.LastError = "failed to load invitation"
		return result
	}
	if inv == nil {
		result.Status = "disabled"
		result.Reason = "invitation_missing"
		result.LastError = "invitation no longer exists"
		return result
	}
	now := s.now()
	if !transactionalEventMatchesInvitation(eventType, inv) {
		result.Status = "disabled"
		result.Reason = "purpose_mismatch"
		result.LastError = "invitation purpose does not match this email event"
		return result
	}
	if !inv.IsUsable(now) {
		result.Status = "disabled"
		result.Reason = "invitation_not_usable"
		result.LastError = "invitation is no longer pending or has expired"
		return result
	}
	recipient, err := normalizeEmailAddress(inv.Email)
	if err != nil {
		result.Status = "disabled"
		result.Reason = "invalid_recipient"
		result.LastError = "invitation email is invalid"
		return result
	}
	if _, err := TransactionalInternalPath(eventType, inv.Token); err != nil {
		result.Status = "disabled"
		result.Reason = "invalid_token"
		result.LastError = "invitation token is invalid"
		return result
	}

	if sup, ok := s.store.(queuedDeliverySuperseder); ok {
		if _, serr := sup.SupersedeQueuedExternalNotificationDeliveries(ctx, eventType, inv.ID, now); serr != nil {
			s.warn("extnotify: supersede queued transactional deliveries for invitation %s failed: %v", inv.ID, serr)
		}
	}

	row := s.buildTransactionalQueuedRow(eventType, inv, recipient, now)
	if err := s.store.CreateExternalNotificationDelivery(ctx, row); err != nil {
		s.warn("extnotify: enqueue transactional email for invitation %s failed: %v", inv.ID, err)
		result.Status = "failed"
		result.LastError = "failed to queue email delivery"
		return result
	}
	s.EnqueueDispatch(ctx)
	result.Status = tables.ExternalNotificationStatusQueued
	result.DeliveryID = row.ID
	result.UpdatedAt = &row.UpdatedAt
	return result
}

func (s *Service) buildTransactionalQueuedRow(eventType string, inv *tables.TableInvitation, recipient string, now time.Time) *tables.TableExternalNotificationDelivery {
	row := &tables.TableExternalNotificationDelivery{
		ID:        uuid.NewString(),
		Channel:   ChannelSMTP,
		EventType: eventType,
		Recipient: recipient,
		Status:    tables.ExternalNotificationStatusQueued,
		CreatedAt: now,
	}
	id := inv.ID
	row.EventID = &id
	if strings.TrimSpace(inv.TeamID) != "" {
		teamID := strings.TrimSpace(inv.TeamID)
		row.TeamID = &teamID
	}
	// Deliberately no Subject/Body/Link: transactional rows never persist
	// tokens, full links or rendered email bodies.
	return row
}

func transactionalEventMatchesInvitation(eventType string, inv *tables.TableInvitation) bool {
	if inv == nil {
		return false
	}
	purpose := inv.EffectivePurpose()
	switch eventType {
	case EventInvitationTeamInvite, EventInvitationReminder:
		return purpose == tables.InvitationPurposeTeamInvite
	case EventInvitationPasswordReset:
		return purpose == tables.InvitationPurposePasswordReset
	default:
		return false
	}
}

// TransactionalInternalPath builds the fixed internal path for a transactional
// email link. Only the whitelisted /invite/<token> and /reset-password/<token>
// paths are allowed; anything else is rejected.
func TransactionalInternalPath(eventType, token string) (string, error) {
	token = strings.TrimSpace(token)
	if token == "" || len(token) > 300 || token == "." || token == ".." || strings.Contains(token, "..") {
		return "", errors.New("invalid invitation token")
	}
	for _, r := range token {
		if r > unicode.MaxASCII || !(unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-' || r == '_' || r == '.') {
			return "", errors.New("invalid invitation token")
		}
	}
	escaped := url.PathEscape(token)
	var path string
	switch eventType {
	case EventInvitationTeamInvite, EventInvitationReminder:
		path = "/invite/" + escaped
	case EventInvitationPasswordReset:
		path = "/reset-password/" + escaped
	default:
		return "", errors.New("unsupported transactional email event")
	}
	if !IsSafeInternalLink(path) {
		return "", errors.New("unsafe transactional link path")
	}
	return path, nil
}

// TransactionalInput is the safe snapshot used to render a transactional email.
// All user-controlled fields are sanitized during rendering.
type TransactionalInput struct {
	EventType   string
	BaseURL     string
	Token       string
	TeamName    string
	InviterName string
	Role        string
	ExpiresAt   time.Time
}

// TransactionalEmail is the rendered email. It exists only in memory inside
// the delivery worker and must never be persisted or logged.
type TransactionalEmail struct {
	Subject string
	Body    string
	Link    string
	Path    string
}

// RenderTransactionalEmail renders a safe plain-text transactional email. The
// link is built only from the validated public base URL and a whitelisted
// internal path. User-controlled fields are sanitized against control
// characters/header injection/secret-looking content.
func RenderTransactionalEmail(in TransactionalInput) (TransactionalEmail, error) {
	canonicalBase, err := CanonicalPublicBaseURL(in.BaseURL)
	if err != nil {
		return TransactionalEmail{}, errors.New("invalid public base URL")
	}
	path, err := TransactionalInternalPath(in.EventType, in.Token)
	if err != nil {
		return TransactionalEmail{}, err
	}
	link := canonicalBase + path
	if err := ValidateTransactionalLink(in.BaseURL, in.EventType, link); err != nil {
		return TransactionalEmail{}, err
	}

	switch in.EventType {
	case EventInvitationTeamInvite:
		team := SanitizeUserText(in.TeamName, 160)
		if team == "" {
			team = "your team"
		}
		inviter := SanitizeUserText(in.InviterName, 160)
		if inviter == "" {
			inviter = "A team administrator"
		}
		role := strings.ToLower(strings.TrimSpace(in.Role))
		switch role {
		case tables.TeamMemberRoleOwner, tables.TeamMemberRoleAdmin, tables.TeamMemberRoleMember:
		default:
			role = tables.TeamMemberRoleMember
		}
		role = SanitizeUserText(role, 32)
		subject := SanitizeUserText(fmt.Sprintf("[celer-route] Invitation to join %s", team), 300)
		lines := []string{
			fmt.Sprintf("%s invited you to join the team \"%s\" on celer-route as %s.", inviter, team, role),
			"",
			"Accept the invitation using this link:",
			link,
		}
		if !in.ExpiresAt.IsZero() {
			lines = append(lines, "", fmt.Sprintf("This invitation expires at %s.", in.ExpiresAt.UTC().Format(time.RFC3339)))
		}
		lines = append(lines, "", "If you were not expecting this invitation, you can ignore this email.", "", "This is an automated message from celer-route.")
		return TransactionalEmail{Subject: subject, Body: strings.Join(lines, "\n"), Link: link, Path: path}, nil

	case EventInvitationReminder:
		team := SanitizeUserText(in.TeamName, 160)
		if team == "" {
			team = "your team"
		}
		inviter := SanitizeUserText(in.InviterName, 160)
		if inviter == "" {
			inviter = "A team administrator"
		}
		role := strings.ToLower(strings.TrimSpace(in.Role))
		switch role {
		case tables.TeamMemberRoleOwner, tables.TeamMemberRoleAdmin, tables.TeamMemberRoleMember:
		default:
			role = tables.TeamMemberRoleMember
		}
		role = SanitizeUserText(role, 32)
		subject := SanitizeUserText(fmt.Sprintf("[celer-route] Reminder: invitation to join %s", team), 300)
		lines := []string{
			fmt.Sprintf("This is a reminder that %s invited you to join the team \"%s\" on celer-route as %s.", inviter, team, role),
			"",
			"Accept the invitation using this link:",
			link,
		}
		if !in.ExpiresAt.IsZero() {
			lines = append(lines, "", fmt.Sprintf("This invitation expires at %s.", in.ExpiresAt.UTC().Format(time.RFC3339)))
		}
		lines = append(lines, "", "If you were not expecting this invitation, you can ignore this email.", "", "This is an automated message from celer-route.")
		return TransactionalEmail{Subject: subject, Body: strings.Join(lines, "\n"), Link: link, Path: path}, nil

	case EventInvitationPasswordReset:
		subject := "[celer-route] Reset your password"
		lines := []string{
			"A celer-route administrator requested a password reset for your account.",
			"",
			"Set a new password using this link:",
			link,
		}
		if !in.ExpiresAt.IsZero() {
			lines = append(lines, "", fmt.Sprintf("This password reset link expires at %s.", in.ExpiresAt.UTC().Format(time.RFC3339)))
		}
		lines = append(lines, "", "If you did not request a password reset, you can ignore this email.", "", "This is an automated message from celer-route.")
		return TransactionalEmail{Subject: subject, Body: strings.Join(lines, "\n"), Link: link, Path: path}, nil

	default:
		return TransactionalEmail{}, errors.New("unsupported transactional email event")
	}
}

// ValidateTransactionalLink double-checks that a rendered transactional link
// is an absolute http/https URL with no userinfo/query/fragment, matches the
// configured public base URL's scheme/host/base path, and ends with the
// whitelisted invitation/reset path. It rejects arbitrary injected links.
func ValidateTransactionalLink(baseURL, eventType, link string) error {
	if link == "" || strings.ContainsAny(link, "\r\n\t") || strings.Contains(link, "\\") {
		return errors.New("invalid transactional link")
	}
	canonicalBase, err := CanonicalPublicBaseURL(baseURL)
	if err != nil {
		return errors.New("invalid public base URL")
	}
	baseParsed, err := url.Parse(canonicalBase)
	if err != nil {
		return errors.New("invalid public base URL")
	}
	parsed, err := url.Parse(link)
	if err != nil {
		return errors.New("invalid transactional link")
	}
	scheme := strings.ToLower(parsed.Scheme)
	if scheme != "http" && scheme != "https" {
		return errors.New("invalid transactional link scheme")
	}
	if !strings.EqualFold(parsed.Scheme, baseParsed.Scheme) || !strings.EqualFold(parsed.Host, baseParsed.Host) {
		return errors.New("transactional link host does not match public base URL")
	}
	if parsed.User != nil || parsed.RawQuery != "" || parsed.ForceQuery || parsed.Fragment != "" {
		return errors.New("invalid transactional link")
	}
	path := parsed.EscapedPath()
	basePath := strings.TrimRight(baseParsed.EscapedPath(), "/")
	if basePath != "" && !strings.HasPrefix(path, basePath+"/") {
		return errors.New("transactional link path is outside public base URL")
	}
	relative := strings.TrimPrefix(path, basePath)
	var prefix string
	switch eventType {
	case EventInvitationTeamInvite, EventInvitationReminder:
		prefix = "/invite/"
	case EventInvitationPasswordReset:
		prefix = "/reset-password/"
	default:
		return errors.New("unsupported transactional email event")
	}
	if !strings.HasPrefix(relative, prefix) {
		return errors.New("transactional link path is not allowed")
	}
	rest := strings.TrimPrefix(relative, prefix)
	if rest == "" || strings.Contains(rest, "/") || strings.Contains(rest, "..") {
		return errors.New("transactional link path is not allowed")
	}
	return nil
}

// processTransactionalOne handles one due transactional delivery row. It
// re-reads the invitation row and validates purpose/pending/unexpired before
// rendering a fresh link with the current token, so stale or terminal
// invitations never receive a link.
func (s *Service) processTransactionalOne(ctx context.Context, row *tables.TableExternalNotificationDelivery, summary *ProcessSummary, now time.Time) {
	markDisabled := func(reason string) {
		row.Status = tables.ExternalNotificationStatusDisabled
		row.LastError = reason
		row.NextRetryAt = nil
		// Never persist any rendered email material on transactional rows.
		row.Subject = ""
		row.Body = ""
		row.Link = nil
		if err := s.store.UpdateExternalNotificationDelivery(ctx, row); err != nil {
			s.warn("extnotify: mark transactional delivery %s disabled failed: %v", row.ID, err)
		}
		summary.Disabled++
	}

	chanStatus := s.config.TransactionalStatus()
	if chanStatus.Status != "enabled" {
		markDisabled("transactional email channel is disabled or not configured")
		return
	}
	invitationID := ""
	if row.EventID != nil {
		invitationID = strings.TrimSpace(*row.EventID)
	}
	if invitationID == "" {
		markDisabled("delivery has no invitation reference")
		return
	}
	inv, err := s.store.GetInvitationByID(ctx, invitationID)
	if err != nil {
		s.warn("extnotify: load invitation %s for delivery %s failed: %v", invitationID, row.ID, err)
		markDisabled("failed to load invitation")
		return
	}
	if inv == nil {
		markDisabled("invitation no longer exists")
		return
	}
	if !transactionalEventMatchesInvitation(row.EventType, inv) {
		markDisabled("invitation purpose does not match this email event")
		return
	}
	if !inv.IsUsable(now) {
		markDisabled("invitation is no longer pending or has expired")
		return
	}
	recipient, err := normalizeEmailAddress(inv.Email)
	if err != nil {
		markDisabled("invitation email is invalid")
		return
	}
	if strings.TrimSpace(row.Recipient) != recipient {
		markDisabled("recipient does not match invitation email")
		return
	}

	teamName := ""
	inviterName := ""
	if inv.EffectivePurpose() == tables.InvitationPurposeTeamInvite {
		team, terr := s.store.GetTeam(ctx, inv.TeamID)
		if terr != nil || team == nil {
			markDisabled("team no longer exists")
			return
		}
		teamName = team.Name
	}
	if uid := strings.TrimSpace(inv.CreatedByUserID); uid != "" {
		if user, uerr := s.store.GetUserByID(ctx, uid); uerr == nil && user != nil {
			inviterName = strings.TrimSpace(user.DisplayName)
			if inviterName == "" {
				inviterName = strings.TrimSpace(user.Email)
			}
		}
	}
	if inviterName == "" {
		inviterName = "A team administrator"
	}

	rendered, err := RenderTransactionalEmail(TransactionalInput{
		EventType:   row.EventType,
		BaseURL:     s.config.PublicBaseURL,
		Token:       inv.Token,
		TeamName:    teamName,
		InviterName: inviterName,
		Role:        inv.RoleInTeam,
		ExpiresAt:   inv.ExpiresAt,
	})
	if err != nil {
		markDisabled("failed to render invitation email")
		return
	}

	// Keep the row free of rendered material even in memory before persist.
	row.Subject = ""
	row.Body = ""
	row.Link = nil

	cfg := s.config.SMTP
	attempts := row.Attempts + 1
	timeout := time.Duration(s.config.Delivery.AttemptTimeoutSeconds) * time.Second
	if timeout <= 0 {
		timeout = defaultAttemptTimeoutS * time.Second
	}
	attemptCtx, cancel := context.WithTimeout(ctx, timeout)
	sendErr := SendSMTP(attemptCtx, cfg, s.smtpDial, s.smtpTLS, recipient, rendered.Subject, rendered.Body, now)
	cancel()
	row.Attempts = attempts

	if sendErr == nil {
		row.Status = tables.ExternalNotificationStatusSent
		row.LastError = ""
		row.SentAt = &now
		row.NextRetryAt = nil
		if uerr := s.store.UpdateExternalNotificationDelivery(ctx, row); uerr != nil {
			s.warn("extnotify: update sent transactional delivery %s failed: %v", row.ID, uerr)
		}
		summary.Sent++
		s.writeTransactionalAudit(ctx, row, inv, "invitation.email.sent", attempts, "")
		return
	}

	msg := s.sanitizeTransactionalDeliveryError(sendErr, inv.Token, rendered.Link)
	retryable := true
	var se *SendError
	if errors.As(sendErr, &se) {
		retryable = se.Retryable
	}
	maxAttempts := s.config.Delivery.MaxAttempts
	if maxAttempts <= 0 {
		maxAttempts = defaultMaxAttempts
	}
	row.LastError = msg
	if retryable && attempts < maxAttempts {
		next := now.Add(s.retryBackoff(attempts))
		row.Status = tables.ExternalNotificationStatusQueued
		row.NextRetryAt = &next
		summary.Retried++
	} else {
		row.Status = tables.ExternalNotificationStatusFailed
		row.NextRetryAt = nil
		summary.Failed++
	}
	if uerr := s.store.UpdateExternalNotificationDelivery(ctx, row); uerr != nil {
		s.warn("extnotify: update transactional delivery %s failed: %v", row.ID, uerr)
	}
	if row.Status == tables.ExternalNotificationStatusFailed {
		s.writeTransactionalAudit(ctx, row, inv, "invitation.email.failed", attempts, msg)
	}
	s.warn("extnotify: transactional delivery %s (%s) attempt %d ended as %s", row.ID, row.EventType, attempts, row.Status)
}

func (s *Service) sanitizeTransactionalDeliveryError(err error, extraSecrets ...string) string {
	if err == nil {
		return ""
	}
	msg := err.Error()
	secrets := []string{}
	if s != nil && s.config != nil {
		if s.config.SMTP != nil && s.config.SMTP.Password != nil {
			secrets = append(secrets, s.config.SMTP.Password.GetValue())
		}
	}
	for _, secret := range extraSecrets {
		if secret != "" {
			secrets = append(secrets, secret)
		}
	}
	msg = SanitizeErrorText(msg, secrets...)
	if msg == "" {
		return "delivery failed"
	}
	return msg
}

// writeTransactionalAudit writes a single persistent audit row for a terminal
// transactional email outcome (sent/failed). Retries never emit audit rows.
// The summary/after payload contain only safe metadata (purpose, channel,
// attempts, event type, delivery id, sanitized error) — never token, link,
// subject, body or SMTP credentials.
func (s *Service) writeTransactionalAudit(ctx context.Context, row *tables.TableExternalNotificationDelivery, inv *tables.TableInvitation, action string, attempts int, safeErr string) {
	if s == nil || s.store == nil || row == nil {
		return
	}
	writer, ok := s.store.(auditLogWriter)
	if !ok {
		return
	}
	invID := ""
	if row.EventID != nil {
		invID = strings.TrimSpace(*row.EventID)
	}
	if invID == "" && inv != nil {
		invID = inv.ID
	}
	purpose := ""
	if inv != nil {
		purpose = inv.EffectivePurpose()
	}
	safeErr = SanitizeErrorText(safeErr)
	summary := fmt.Sprintf("transactional email %s (purpose=%s, channel=%s, attempts=%d)", strings.TrimPrefix(action, "invitation.email."), purpose, ChannelSMTP, attempts)
	if action == "invitation.email.failed" && safeErr != "" {
		summary += ": " + safeErr
	}
	if len(summary) > 500 {
		summary = summary[:500]
	}
	after := map[string]any{
		"purpose":     purpose,
		"channel":     ChannelSMTP,
		"attempts":    attempts,
		"event_type":  row.EventType,
		"delivery_id": row.ID,
	}
	if safeErr != "" {
		after["last_error"] = safeErr
	}
	raw, err := json.Marshal(after)
	if err != nil {
		return
	}
	afterJSON := string(raw)
	now := s.now()
	entry := &tables.TableAuditLog{
		ID:         uuid.NewString(),
		ActorType:  tables.AuditActorTypeSystem,
		ActorID:    "system",
		Action:     action,
		TargetType: "invitation",
		Summary:    summary,
		AfterJSON:  &afterJSON,
		CreatedAt:  now,
	}
	if invID != "" {
		id := invID
		entry.TargetID = &id
	}
	if row.TeamID != nil && strings.TrimSpace(*row.TeamID) != "" {
		tid := strings.TrimSpace(*row.TeamID)
		entry.TeamID = &tid
	}
	if err := writer.CreateAuditLog(ctx, entry); err != nil {
		s.warn("extnotify: persist transactional email audit %s failed: %v", action, err)
	}
}

var (
	_ queuedDeliverySuperseder = (*configstore.RDBConfigStore)(nil)
	_ auditLogWriter           = (*configstore.RDBConfigStore)(nil)
)
