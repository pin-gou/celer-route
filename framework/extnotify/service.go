package extnotify

import (
	"context"
	"crypto/tls"
	"errors"
	"net"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/pin-gou/celer-route/core/schemas"
	"github.com/pin-gou/celer-route/framework/configstore"
	"github.com/pin-gou/celer-route/framework/configstore/tables"
)

// DeliveryJobKind is the sidekiq job kind that drains due external
// notification deliveries.
const DeliveryJobKind = "external_notification_delivery"

// DeliveryPartitionKey serializes drain jobs across the cluster so the same
// delivery row is never processed concurrently by two nodes.
const DeliveryPartitionKey = "external_notification_delivery"

// Store is the narrow configstore surface the delivery service needs. The
// full configstore.ConfigStore / RDBConfigStore satisfies it.
type Store interface {
	CreateExternalNotificationDelivery(ctx context.Context, delivery *tables.TableExternalNotificationDelivery) error
	UpdateExternalNotificationDelivery(ctx context.Context, delivery *tables.TableExternalNotificationDelivery) error
	ListDueExternalNotificationDeliveries(ctx context.Context, now time.Time, limit int) ([]tables.TableExternalNotificationDelivery, error)
	ListExternalNotificationDeliveries(ctx context.Context, params configstore.ExternalNotificationDeliveriesQueryParams) ([]tables.TableExternalNotificationDelivery, int64, error)
	ListExternalNotificationDeliveriesByEventIDs(ctx context.Context, eventIDs []string) (map[string][]tables.TableExternalNotificationDelivery, error)
	ListTeamMembers(ctx context.Context, teamID string) ([]tables.TableTeamMember, error)
	GetUserByID(ctx context.Context, id string) (*tables.TableUser, error)
	GetTeam(ctx context.Context, id string) (*tables.TableTeam, error)
	GetInvitationByID(ctx context.Context, id string) (*tables.TableInvitation, error)
}

// DispatchEnqueuer matches the sidekiq Runner's EnqueuePartitioned method.
type DispatchEnqueuer interface {
	EnqueuePartitioned(ctx context.Context, id, kind, partitioningKey, metadata, createdBy string) error
}

// Service owns external notification fanout, test sends, and the async
// delivery drain. It never performs network I/O on the fanout path.
type Service struct {
	store    Store
	config   *Config
	logger   schemas.Logger
	now      func() time.Time
	enqueuer DispatchEnqueuer

	smtpDial    func(ctx context.Context, network, addr string) (net.Conn, error)
	smtpTLS     func(host string) *tls.Config
	slackClient *http.Client
}

// NewService builds a service. cfg may be nil (all channels disabled).
func NewService(store Store, cfg *Config, logger schemas.Logger) *Service {
	normalized := cfg.Normalize()
	return &Service{
		store:    store,
		config:   normalized,
		logger:   logger,
		now:      func() time.Time { return time.Now().UTC() },
		smtpDial: defaultSMTPDialContext(),
		smtpTLS: func(host string) *tls.Config {
			return &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12}
		},
		slackClient: NewDefaultSlackHTTPClient(),
	}
}

// SetEnqueuer wires the sidekiq runner used to schedule drain jobs.
func (s *Service) SetEnqueuer(enqueuer DispatchEnqueuer) {
	if s != nil {
		s.enqueuer = enqueuer
	}
}

// SetSMTPTransport overrides the SMTP dialer/TLS factory. Production leaves
// the strict defaults; tests inject a loopback mock server dialer and a test
// root CA pool.
func (s *Service) SetSMTPTransport(dial func(ctx context.Context, network, addr string) (net.Conn, error), tlsForHost func(host string) *tls.Config) {
	if s == nil {
		return
	}
	if dial != nil {
		s.smtpDial = dial
	}
	if tlsForHost != nil {
		s.smtpTLS = tlsForHost
	}
}

// SetSlackHTTPClient overrides the Slack HTTP client (tests inject a client
// with a test root CA / fake transport).
func (s *Service) SetSlackHTTPClient(client *http.Client) {
	if s != nil && client != nil {
		s.slackClient = client
	}
}

// SetNow overrides the clock (tests).
func (s *Service) SetNow(fn func() time.Time) {
	if s != nil && fn != nil {
		s.now = fn
	}
}

// Config returns the normalized config.
func (s *Service) Config() *Config {
	if s == nil {
		return (&Config{}).Normalize()
	}
	return s.config
}

func (s *Service) warn(format string, args ...any) {
	if s != nil && s.logger != nil {
		s.logger.Warn(format, args...)
	}
}

func (s *Service) debug(format string, args ...any) {
	if s != nil && s.logger != nil {
		s.logger.Debug(format, args...)
	}
}

// DeliverySummary is the credential-free last-delivery view returned by the
// channel status endpoint.
type DeliverySummary struct {
	ID          string     `json:"id"`
	Channel     string     `json:"channel"`
	EventType   string     `json:"event_type"`
	Status      string     `json:"status"`
	Attempts    int        `json:"attempts"`
	LastError   string     `json:"last_error,omitempty"`
	NextRetryAt *time.Time `json:"next_retry_at,omitempty"`
	SentAt      *time.Time `json:"sent_at,omitempty"`
	UpdatedAt   time.Time  `json:"updated_at"`
}

// ChannelStatus is the sanitized status of one external channel. It never
// contains credential values, env var names, or full webhook URLs.
type ChannelStatus struct {
	Channel          string           `json:"channel"`
	Enabled          bool             `json:"enabled"`
	Configured       bool             `json:"configured"`
	Status           string           `json:"status"`
	CredentialSource string           `json:"credential_source,omitempty"`
	LastDelivery     *DeliverySummary `json:"last_delivery,omitempty"`

	// SMTP-only safe metadata.
	TLSMode              string `json:"tls_mode,omitempty"`
	FromConfigured       bool   `json:"from_configured,omitempty"`
	UsernameConfigured   bool   `json:"username_configured,omitempty"`
	PasswordConfigured   bool   `json:"password_configured,omitempty"`
	AdminRecipientsCount int    `json:"admin_recipients_count,omitempty"`

	// Slack-only safe metadata.
	WebhookURLConfigured bool `json:"webhook_url_configured,omitempty"`
	ChannelConfigured    bool `json:"channel_configured,omitempty"`
	SlackUsernameSet     bool `json:"slack_username_set,omitempty"`
}

// StatusResponse is the payload of GET /api/notifications/channels/status.
type StatusResponse struct {
	ConfigSource    string                   `json:"config_source"`
	ConfigEditable  bool                     `json:"config_editable"`
	DefaultDisabled bool                     `json:"default_disabled"`
	Channels        map[string]ChannelStatus `json:"channels"`
	// Transactional reports readiness of account-lifecycle emails over SMTP
	// (invitation + password reset). Additive; contains no credentials or
	// base-URL path/query.
	Transactional TransactionalStatus `json:"transactional"`
}

func channelStatusFromConfig(cfg *Config, channel string) ChannelStatus {
	status := ChannelStatus{Channel: channel}
	switch channel {
	case ChannelSMTP:
		smtp := cfg.SMTP
		if smtp != nil {
			status.Enabled = smtp.Enabled
			status.Configured = smtp.ValidateFields() == nil
			status.CredentialSource = CredentialSource(smtp.Password)
			status.TLSMode = strings.ToLower(strings.TrimSpace(smtp.TLSMode))
			if status.TLSMode == "" {
				status.TLSMode = SMTPTLSModeStartTLS
			}
			status.FromConfigured = strings.TrimSpace(smtp.From) != ""
			status.UsernameConfigured = strings.TrimSpace(smtp.Username) != ""
			status.PasswordConfigured = smtp.Password != nil && smtp.Password.GetValue() != ""
			seen := make(map[string]struct{})
			for _, r := range smtp.AdminRecipients {
				if email, err := normalizeEmailAddress(r); err == nil {
					seen[email] = struct{}{}
				}
			}
			status.AdminRecipientsCount = len(seen)
		}
	case ChannelSlack:
		slack := cfg.Slack
		if slack != nil {
			status.Enabled = slack.Enabled
			status.Configured = slack.ValidateFields() == nil
			status.CredentialSource = CredentialSource(slack.WebhookURL)
			status.WebhookURLConfigured = slack.WebhookURL != nil && slack.WebhookURL.GetValue() != ""
			status.ChannelConfigured = strings.TrimSpace(slack.Channel) != ""
			status.SlackUsernameSet = strings.TrimSpace(slack.Username) != ""
		}
	}
	switch {
	case !status.Enabled:
		status.Status = "disabled"
	case !status.Configured:
		status.Status = "not_configured"
	default:
		status.Status = "enabled"
	}
	return status
}

func deliverySummaryFromRow(row *tables.TableExternalNotificationDelivery) *DeliverySummary {
	if row == nil {
		return nil
	}
	return &DeliverySummary{
		ID:          row.ID,
		Channel:     row.Channel,
		EventType:   row.EventType,
		Status:      row.Status,
		Attempts:    row.Attempts,
		LastError:   sanitizeStoredError(row.LastError),
		NextRetryAt: row.NextRetryAt,
		SentAt:      row.SentAt,
		UpdatedAt:   row.UpdatedAt,
	}
}

// Status builds the sanitized channel status view plus recent delivery summary.
func (s *Service) Status(ctx context.Context) StatusResponse {
	cfg := s.Config()
	resp := StatusResponse{
		ConfigSource:    "config.json",
		ConfigEditable:  false,
		DefaultDisabled: true,
		Channels: map[string]ChannelStatus{
			ChannelSMTP:  channelStatusFromConfig(cfg, ChannelSMTP),
			ChannelSlack: channelStatusFromConfig(cfg, ChannelSlack),
		},
		Transactional: cfg.TransactionalStatus(),
	}
	if s != nil && s.store != nil {
		for _, ch := range []string{ChannelSMTP, ChannelSlack} {
			rows, _, err := s.store.ListExternalNotificationDeliveries(ctx, configstore.ExternalNotificationDeliveriesQueryParams{
				Channel: ch,
				Limit:   1,
			})
			if err != nil {
				s.debug("extnotify: status last-delivery lookup for %s failed: %v", ch, err)
				continue
			}
			if len(rows) > 0 {
				cs := resp.Channels[ch]
				cs.LastDelivery = deliverySummaryFromRow(&rows[0])
				resp.Channels[ch] = cs
			}
		}
	}
	return resp
}

// FanoutAlert creates queued SMTP/Slack delivery rows for a firing alert and
// schedules the async drain. It performs no network I/O and is best-effort:
// disabled channels are skipped with zero side effects, and database errors
// are logged and swallowed by callers.
func (s *Service) FanoutAlert(ctx context.Context, input AlertEventInput) {
	if s == nil || s.store == nil || s.config == nil {
		return
	}
	if !s.config.Enabled() {
		return
	}
	if input.IsSilenced(s.now()) {
		return
	}
	now := s.now()
	teamName := ""
	teamID := ""
	if input.ScopeType == tables.AlertScopeTeam && strings.TrimSpace(input.ScopeID) != "" {
		teamID = strings.TrimSpace(input.ScopeID)
		if team, err := s.store.GetTeam(ctx, teamID); err == nil && team != nil {
			teamName = team.Name
		}
	}
	link := AlertLink(input)
	if !IsSafeInternalLink(link) {
		link = "/workspace/alerting"
	}
	created := 0

	if s.config.SMTPEnabled() {
		cfg := s.config.SMTP
		if cfg != nil && cfg.ValidateFields() == nil {
			recipients := s.resolveAlertRecipients(ctx, input, cfg)
			if len(recipients) > 0 {
				subject, body := RenderAlertEmail(input, teamName)
				for _, recipient := range recipients {
					row := s.buildQueuedRow(ChannelSMTP, input, teamID, recipient, subject, body, link, now)
					if err := s.store.CreateExternalNotificationDelivery(ctx, row); err != nil {
						s.warn("extnotify: enqueue smtp delivery for event %s failed: %v", input.EventID, err)
						continue
					}
					created++
				}
			}
		}
	}

	if s.config.SlackEnabled() {
		cfg := s.config.Slack
		if cfg != nil && cfg.ValidateFields() == nil {
			recipient := strings.TrimSpace(cfg.Channel)
			if recipient == "" {
				recipient = ChannelSlack
			}
			subject := "celer-route alert notification"
			body := RenderAlertSlack(input, teamName)
			row := s.buildQueuedRow(ChannelSlack, input, teamID, recipient, subject, body, link, now)
			if err := s.store.CreateExternalNotificationDelivery(ctx, row); err != nil {
				s.warn("extnotify: enqueue slack delivery for event %s failed: %v", input.EventID, err)
			} else {
				created++
			}
		}
	}

	if created > 0 {
		s.EnqueueDispatch(ctx)
	}
}

func (s *Service) buildQueuedRow(channel string, input AlertEventInput, teamID, recipient, subject, body, link string, now time.Time) *tables.TableExternalNotificationDelivery {
	row := &tables.TableExternalNotificationDelivery{
		ID:        uuid.NewString(),
		Channel:   channel,
		EventType: input.EventType,
		Recipient: recipient,
		Subject:   subject,
		Body:      body,
		Status:    tables.ExternalNotificationStatusQueued,
		CreatedAt: now,
	}
	if strings.TrimSpace(input.EventID) != "" {
		id := input.EventID
		row.EventID = &id
	}
	if teamID != "" {
		tid := teamID
		row.TeamID = &tid
	}
	if IsSafeInternalLink(link) {
		l := link
		row.Link = &l
	}
	return row
}

func (s *Service) resolveAlertRecipients(ctx context.Context, input AlertEventInput, cfg *SMTPConfig) []string {
	raw := append([]string{}, cfg.AdminRecipients...)
	if input.ScopeType == tables.AlertScopeTeam && strings.TrimSpace(input.ScopeID) != "" {
		members, err := s.store.ListTeamMembers(ctx, strings.TrimSpace(input.ScopeID))
		if err != nil {
			s.warn("extnotify: list team members for team %s failed: %v", input.ScopeID, err)
		} else {
			for i := range members {
				m := members[i]
				if m.Status != tables.TeamMemberStatusActive {
					continue
				}
				if m.RoleInTeam != tables.TeamMemberRoleOwner && m.RoleInTeam != tables.TeamMemberRoleAdmin {
					continue
				}
				uid := strings.TrimSpace(m.UserID)
				if uid == "" {
					continue
				}
				user, err := s.store.GetUserByID(ctx, uid)
				if err != nil || user == nil {
					continue
				}
				if user.Status != tables.UserStatusActive {
					continue
				}
				if strings.TrimSpace(user.Email) == "" {
					continue
				}
				raw = append(raw, user.Email)
			}
		}
	}
	return sanitizeRecipientList(raw)
}

// EnqueueDispatch schedules one drain job. Best-effort; errors are logged.
func (s *Service) EnqueueDispatch(ctx context.Context) {
	if s == nil || s.enqueuer == nil {
		return
	}
	id := uuid.NewString()
	if err := s.enqueuer.EnqueuePartitioned(ctx, id, DeliveryJobKind, DeliveryPartitionKey, "{}", ""); err != nil {
		s.warn("extnotify: enqueue delivery drain job failed: %v", err)
	}
}

// ProcessSummary reports one drain pass for job metadata/tests.
type ProcessSummary struct {
	Processed int `json:"processed"`
	Sent      int `json:"sent"`
	Failed    int `json:"failed"`
	Retried   int `json:"retried"`
	Disabled  int `json:"disabled"`
}

// ProcessDue drains up to limit due queued deliveries. Each attempt uses the
// configured timeout, records the sanitized outcome, and schedules a bounded
// exponential retry on retryable failures. Calls are serialized by the
// sidekiq partition key in production.
func (s *Service) ProcessDue(ctx context.Context, limit int) (ProcessSummary, error) {
	var summary ProcessSummary
	if s == nil || s.store == nil || s.config == nil {
		return summary, nil
	}
	if limit <= 0 {
		limit = 50
	}
	rows, err := s.store.ListDueExternalNotificationDeliveries(ctx, s.now(), limit)
	if err != nil {
		return summary, err
	}
	for i := range rows {
		if ctx.Err() != nil {
			break
		}
		row := rows[i]
		s.processOne(ctx, &row, &summary)
		summary.Processed++
	}
	return summary, nil
}

func (s *Service) processOne(ctx context.Context, row *tables.TableExternalNotificationDelivery, summary *ProcessSummary) {
	now := s.now()
	if IsTransactionalEventType(row.EventType) {
		s.processTransactionalOne(ctx, row, summary, now)
		return
	}
	timeout := time.Duration(s.config.Delivery.AttemptTimeoutSeconds) * time.Second
	if timeout <= 0 {
		timeout = defaultAttemptTimeoutS * time.Second
	}

	send := func(attemptCtx context.Context) error {
		switch row.Channel {
		case ChannelSMTP:
			cfg := s.config.SMTP
			if cfg == nil || !cfg.Enabled || cfg.ValidateFields() != nil {
				return &SendError{Message: "smtp channel is disabled or not configured", Retryable: false}
			}
			return SendSMTP(attemptCtx, cfg, s.smtpDial, s.smtpTLS, row.Recipient, row.Subject, row.Body, now)
		case ChannelSlack:
			cfg := s.config.Slack
			if cfg == nil || !cfg.Enabled || cfg.ValidateFields() != nil {
				return &SendError{Message: "slack channel is disabled or not configured", Retryable: false}
			}
			return SendSlack(attemptCtx, cfg, s.slackClient, row.Body)
		default:
			return &SendError{Message: "unsupported notification channel", Retryable: false}
		}
	}

	// Channel disabled/not configured before attempt: record disabled with no
	// network call and no retry.
	channelReady := false
	switch row.Channel {
	case ChannelSMTP:
		channelReady = s.config.SMTPEnabled() && s.config.SMTP != nil && s.config.SMTP.ValidateFields() == nil
	case ChannelSlack:
		channelReady = s.config.SlackEnabled() && s.config.Slack != nil && s.config.Slack.ValidateFields() == nil
	}
	if !channelReady {
		row.Status = tables.ExternalNotificationStatusDisabled
		row.LastError = "channel is disabled or not configured"
		row.NextRetryAt = nil
		if err := s.store.UpdateExternalNotificationDelivery(ctx, row); err != nil {
			s.warn("extnotify: mark delivery %s disabled failed: %v", row.ID, err)
		}
		summary.Disabled++
		return
	}

	attempts := row.Attempts + 1
	attemptCtx, cancel := context.WithTimeout(ctx, timeout)
	err := send(attemptCtx)
	cancel()
	row.Attempts = attempts

	if err == nil {
		row.Status = tables.ExternalNotificationStatusSent
		row.LastError = ""
		row.SentAt = &now
		row.NextRetryAt = nil
		if uerr := s.store.UpdateExternalNotificationDelivery(ctx, row); uerr != nil {
			s.warn("extnotify: update sent delivery %s failed: %v", row.ID, uerr)
		}
		summary.Sent++
		return
	}

	msg := s.sanitizeDeliveryError(err)
	retryable := true
	var se *SendError
	if errors.As(err, &se) {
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
		s.warn("extnotify: update failed delivery %s failed: %v", row.ID, uerr)
	}
	s.warn("extnotify: delivery %s (%s) attempt %d ended as %s: %s", row.ID, row.Channel, attempts, row.Status, msg)
}

func (s *Service) retryBackoff(attempts int) time.Duration {
	initial := time.Duration(s.config.Delivery.RetryBackoffInitialSeconds) * time.Second
	maxBackoff := time.Duration(s.config.Delivery.RetryBackoffMaxSeconds) * time.Second
	if initial <= 0 {
		initial = defaultRetryBackoffInitialS * time.Second
	}
	if maxBackoff <= 0 {
		maxBackoff = defaultRetryBackoffMaxS * time.Second
	}
	if maxBackoff < initial {
		maxBackoff = initial
	}
	d := initial
	for i := 1; i < attempts && d < maxBackoff; i++ {
		if d > maxBackoff/2 {
			d = maxBackoff
			break
		}
		d *= 2
	}
	if d > maxBackoff {
		d = maxBackoff
	}
	return d
}

// TestSendResult is the real outcome of a channel test send.
type TestSendResult struct {
	Channel        string   `json:"channel"`
	Status         string   `json:"status"` // sent | failed | disabled | not_configured
	OK             bool     `json:"ok"`
	Error          string   `json:"error,omitempty"`
	DeliveryIDs    []string `json:"delivery_ids,omitempty"`
	RecipientCount int      `json:"recipient_count,omitempty"`
}

// SendTest performs a real test send for one channel. Disabled or
// unconfigured channels return explicit disabled/not_configured without any
// network call (never a fake success). Outcomes are recorded in delivery
// history when a store is available; errors are sanitized.
func (s *Service) SendTest(ctx context.Context, channel string) TestSendResult {
	channel = strings.ToLower(strings.TrimSpace(channel))
	result := TestSendResult{Channel: channel}
	if s == nil || s.config == nil {
		result.Status = "disabled"
		result.Error = "notification channels are disabled"
		return result
	}
	now := s.now()
	timeout := time.Duration(s.config.Delivery.AttemptTimeoutSeconds) * time.Second
	if timeout <= 0 {
		timeout = defaultAttemptTimeoutS * time.Second
	}

	record := func(recipient, subject, body, status, lastErr string, attempts int) string {
		id := uuid.NewString()
		if s.store == nil {
			return id
		}
		row := &tables.TableExternalNotificationDelivery{
			ID:        id,
			Channel:   channel,
			EventType: "test",
			Recipient: recipient,
			Subject:   subject,
			Body:      body,
			Status:    status,
			Attempts:  attempts,
			LastError: lastErr,
			CreatedAt: now,
		}
		if status == tables.ExternalNotificationStatusSent {
			sentAt := now
			row.SentAt = &sentAt
		}
		if err := s.store.CreateExternalNotificationDelivery(ctx, row); err != nil {
			s.warn("extnotify: record test delivery for %s failed: %v", channel, err)
		}
		return id
	}

	switch channel {
	case ChannelSMTP:
		cfg := s.config.SMTP
		if cfg == nil || !cfg.Enabled {
			id := record("", "smtp test", "", tables.ExternalNotificationStatusDisabled, "smtp channel is disabled", 0)
			result.Status = "disabled"
			result.Error = "smtp channel is disabled"
			result.DeliveryIDs = []string{id}
			return result
		}
		if err := cfg.ValidateFields(); err != nil {
			msg := "smtp channel is not configured: " + err.Error()
			id := record("", "smtp test", "", tables.ExternalNotificationStatusDisabled, msg, 0)
			result.Status = "not_configured"
			result.Error = msg
			result.DeliveryIDs = []string{id}
			return result
		}
		recipients := sanitizeRecipientList(cfg.AdminRecipients)
		if len(recipients) == 0 {
			msg := "smtp.admin_recipients is not configured; cannot send test email"
			id := record("", "smtp test", "", tables.ExternalNotificationStatusDisabled, msg, 0)
			result.Status = "not_configured"
			result.Error = msg
			result.DeliveryIDs = []string{id}
			return result
		}
		subject := "celer-route SMTP test notification"
		body := "This is a test notification from celer-route. No credentials are included."
		result.RecipientCount = len(recipients)
		var firstErr string
		sentCount := 0
		for _, recipient := range recipients {
			attemptCtx, cancel := context.WithTimeout(ctx, timeout)
			err := SendSMTP(attemptCtx, cfg, s.smtpDial, s.smtpTLS, recipient, subject, body, now)
			cancel()
			if err == nil {
				id := record(recipient, subject, body, tables.ExternalNotificationStatusSent, "", 1)
				result.DeliveryIDs = append(result.DeliveryIDs, id)
				sentCount++
				continue
			}
			msg := s.sanitizeDeliveryError(err)
			id := record(recipient, subject, body, tables.ExternalNotificationStatusFailed, msg, 1)
			result.DeliveryIDs = append(result.DeliveryIDs, id)
			if firstErr == "" {
				firstErr = msg
			}
		}
		if sentCount == len(recipients) {
			result.Status = "sent"
			result.OK = true
		} else {
			result.Status = "failed"
			result.Error = firstErr
		}
		return result

	case ChannelSlack:
		cfg := s.config.Slack
		if cfg == nil || !cfg.Enabled {
			id := record("", "slack test", "", tables.ExternalNotificationStatusDisabled, "slack channel is disabled", 0)
			result.Status = "disabled"
			result.Error = "slack channel is disabled"
			result.DeliveryIDs = []string{id}
			return result
		}
		if err := cfg.ValidateFields(); err != nil {
			msg := "slack channel is not configured: " + err.Error()
			id := record("", "slack test", "", tables.ExternalNotificationStatusDisabled, msg, 0)
			result.Status = "not_configured"
			result.Error = msg
			result.DeliveryIDs = []string{id}
			return result
		}
		recipient := strings.TrimSpace(cfg.Channel)
		if recipient == "" {
			recipient = ChannelSlack
		}
		body := "celer-route Slack test notification (no credentials included)."
		attemptCtx, cancel := context.WithTimeout(ctx, timeout)
		err := SendSlack(attemptCtx, cfg, s.slackClient, body)
		cancel()
		if err == nil {
			id := record(recipient, "slack test", body, tables.ExternalNotificationStatusSent, "", 1)
			result.DeliveryIDs = []string{id}
			result.Status = "sent"
			result.OK = true
			return result
		}
		msg := s.sanitizeDeliveryError(err)
		id := record(recipient, "slack test", body, tables.ExternalNotificationStatusFailed, msg, 1)
		result.DeliveryIDs = []string{id}
		result.Status = "failed"
		result.Error = msg
		return result

	default:
		result.Status = "failed"
		result.Error = "unsupported notification channel"
		return result
	}
}

func (s *Service) sanitizeDeliveryError(err error) string {
	if err == nil {
		return ""
	}
	msg := err.Error()
	secrets := []string{}
	if s != nil && s.config != nil {
		if s.config.SMTP != nil && s.config.SMTP.Password != nil {
			secrets = append(secrets, s.config.SMTP.Password.GetValue())
		}
		if s.config.Slack != nil && s.config.Slack.WebhookURL != nil {
			secrets = append(secrets, s.config.Slack.WebhookURL.GetValue())
		}
	}
	msg = SanitizeErrorText(msg, secrets...)
	if msg == "" {
		return "delivery failed"
	}
	return msg
}

// SanitizeErrorText removes secret values, URL credentials/tokens and line
// breaks from an error string and truncates it. Use before persisting or
// returning any delivery error.
func SanitizeErrorText(msg string, secrets ...string) string {
	for _, secret := range secrets {
		if secret == "" {
			continue
		}
		msg = strings.ReplaceAll(msg, secret, "[redacted]")
	}
	// Remove any embedded URL (which for Slack contains the webhook token),
	// including quoted URL.Error renderings.
	msg = errorURLPattern.ReplaceAllString(msg, "[redacted-url]")
	// Defensively redact secret-looking assignments/prefixes even if a caller
	// passed an already-untrusted error string.
	msg = secretAssignmentPattern.ReplaceAllString(msg, "[redacted]")
	msg = secretPrefixPattern.ReplaceAllString(msg, "[redacted]")
	msg = strings.ReplaceAll(msg, "\r", " ")
	msg = strings.ReplaceAll(msg, "\n", " ")
	if len(msg) > 400 {
		msg = msg[:400]
	}
	return strings.TrimSpace(msg)
}

func sanitizeStoredError(msg string) string {
	if msg == "" {
		return ""
	}
	return SanitizeErrorText(msg)
}

// SortRecipients is a helper for deterministic recipient lists.
func SortRecipients(in []string) []string {
	out := append([]string{}, in...)
	sort.Strings(out)
	return out
}

var _ Store = (*configstore.RDBConfigStore)(nil)
