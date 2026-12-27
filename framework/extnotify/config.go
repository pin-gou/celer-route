// Package extnotify implements the opt-in external notification channels
// (SMTP email and Slack incoming webhook) for alert events.
//
// Security boundary (P4b2 / D8):
//   - Every channel defaults to disabled. A nil/absent config behaves exactly
//     like today's gateway: no delivery rows, no network calls.
//   - Credentials (SMTP password, Slack webhook URL) are SecretVar values and
//     are never logged, returned by status APIs, written to audit rows, or
//     echoed in error strings.
//   - Slack outbound requests use the strict SSRF-safe dialer (loopback,
//     private, CGNAT, link-local/metadata blocked unconditionally) and require
//     https. There is intentionally no allow_private_network knob.
//   - SMTP uses TLS with certificate verification on by default (starttls or
//     implicit TLS); there is intentionally no insecure_skip_verify knob.
//   - Delivery is asynchronous via sidekiq with bounded attempts and
//     exponential backoff; the request hot path never performs network I/O.
package extnotify

import (
	"errors"
	"fmt"
	"net"
	"net/mail"
	"net/url"
	"strings"

	"github.com/pin-gou/celer-route/core/network"
	"github.com/pin-gou/celer-route/core/schemas"
)

const (
	ChannelSMTP  = "smtp"
	ChannelSlack = "slack"

	SMTPTLSModeStartTLS = "starttls"
	SMTPTLSModeImplicit = "implicit"

	defaultMaxAttempts          = 3
	defaultRetryBackoffInitialS = 30
	defaultRetryBackoffMaxS     = 300
	defaultAttemptTimeoutS      = 10
)

// Config is the top-level `notifications` section of config.json. It is
// config.json-only (not persisted or editable through the HTTP API) so secret
// values never need to round-trip through the admin UI or DB.
type Config struct {
	SMTP     *SMTPConfig     `json:"smtp,omitempty"`
	Slack    *SlackConfig    `json:"slack,omitempty"`
	Delivery *DeliveryConfig `json:"delivery,omitempty"`
	// RetentionDays controls the optional sidekiq cleanup job for in-app
	// notifications. 0 (default) keeps all notifications; only an explicit
	// value > 0 enables deletion of rows older than the cutoff.
	RetentionDays int `json:"retention_days,omitempty"`
	// PublicBaseURL is the absolute http(s) origin (and optional path prefix)
	// used to build links in transactional emails (team invitations and
	// password resets). It is never derived from request Host headers. When
	// empty, transactional email is reported as not_configured and handlers
	// fall back to returning the copyable link; alert email delivery is
	// unaffected.
	PublicBaseURL string `json:"public_base_url,omitempty"`
	// TransactionalEnabled optionally toggles transactional email independent
	// of alert email. nil means "enabled whenever SMTP is enabled"; false
	// disables transactional email while leaving alert email usable.
	TransactionalEnabled *bool `json:"transactional_enabled,omitempty"`
}

// SMTPConfig configures the SMTP email channel. All fields are optional while
// Enabled is false; enabling requires host/port/from to validate.
type SMTPConfig struct {
	Enabled         bool               `json:"enabled,omitempty"`
	Host            string             `json:"host,omitempty"`
	Port            int                `json:"port,omitempty"`
	Username        string             `json:"username,omitempty"`
	Password        *schemas.SecretVar `json:"password,omitempty"`
	From            string             `json:"from,omitempty"`
	ReplyTo         string             `json:"reply_to,omitempty"`
	TLSMode         string             `json:"tls_mode,omitempty"`
	AdminRecipients []string           `json:"admin_recipients,omitempty"`
}

// SlackConfig configures the Slack incoming-webhook channel. Only incoming
// webhooks are supported (no bot token) to keep the permission surface small.
type SlackConfig struct {
	Enabled    bool               `json:"enabled,omitempty"`
	WebhookURL *schemas.SecretVar `json:"webhook_url,omitempty"`
	Channel    string             `json:"channel,omitempty"`
	Username   string             `json:"username,omitempty"`
}

// DeliveryConfig bounds asynchronous delivery attempts and timeouts.
type DeliveryConfig struct {
	MaxAttempts                int `json:"max_attempts,omitempty"`
	RetryBackoffInitialSeconds int `json:"retry_backoff_initial_seconds,omitempty"`
	RetryBackoffMaxSeconds     int `json:"retry_backoff_max_seconds,omitempty"`
	AttemptTimeoutSeconds      int `json:"attempt_timeout_seconds,omitempty"`
}

// Normalize applies safe defaults. A nil Config becomes an all-disabled
// config; per-channel disabled flags remain false.
func (c *Config) Normalize() *Config {
	if c == nil {
		c = &Config{}
	}
	if c.Delivery == nil {
		c.Delivery = &DeliveryConfig{}
	}
	d := c.Delivery
	if d.MaxAttempts <= 0 {
		d.MaxAttempts = defaultMaxAttempts
	}
	if d.MaxAttempts > 10 {
		d.MaxAttempts = 10
	}
	if d.RetryBackoffInitialSeconds <= 0 {
		d.RetryBackoffInitialSeconds = defaultRetryBackoffInitialS
	}
	if d.RetryBackoffMaxSeconds <= 0 {
		d.RetryBackoffMaxSeconds = defaultRetryBackoffMaxS
	}
	if d.RetryBackoffMaxSeconds < d.RetryBackoffInitialSeconds {
		d.RetryBackoffMaxSeconds = d.RetryBackoffInitialSeconds
	}
	if d.AttemptTimeoutSeconds <= 0 {
		d.AttemptTimeoutSeconds = defaultAttemptTimeoutS
	}
	if d.AttemptTimeoutSeconds > 120 {
		d.AttemptTimeoutSeconds = 120
	}
	if c.SMTP != nil {
		if strings.TrimSpace(c.SMTP.TLSMode) == "" {
			c.SMTP.TLSMode = SMTPTLSModeStartTLS
		} else {
			c.SMTP.TLSMode = strings.ToLower(strings.TrimSpace(c.SMTP.TLSMode))
		}
	}
	// Normalize a non-empty public base URL by trimming surrounding spaces
	// and trailing slashes; Validate rejects malformed values at startup.
	if raw := strings.TrimSpace(c.PublicBaseURL); raw != "" {
		c.PublicBaseURL = strings.TrimRight(raw, "/")
	}
	return c
}

// Enabled reports whether any external channel is enabled.
func (c *Config) Enabled() bool {
	if c == nil {
		return false
	}
	return (c.SMTP != nil && c.SMTP.Enabled) || (c.Slack != nil && c.Slack.Enabled)
}

// SMTPEnabled reports whether the SMTP channel is enabled.
func (c *Config) SMTPEnabled() bool { return c != nil && c.SMTP != nil && c.SMTP.Enabled }

// SlackEnabled reports whether the Slack channel is enabled.
func (c *Config) SlackEnabled() bool { return c != nil && c.Slack != nil && c.Slack.Enabled }

// TransactionalMailEnabled reports whether transactional emails (invitations /
// password resets) are enabled. SMTP must be enabled; transactional_enabled
// defaults to true when omitted and can be explicitly set to false to keep
// SMTP for alert email only.
func (c *Config) TransactionalMailEnabled() bool {
	if c == nil || !c.SMTPEnabled() {
		return false
	}
	if c.TransactionalEnabled != nil && !*c.TransactionalEnabled {
		return false
	}
	return true
}

// TransactionalStatus describes the sanitized transactional-email readiness
// state exposed by the admin status endpoint. It never contains credential
// values, env var names, path details or base-URL query strings.
type TransactionalStatus struct {
	Channel                 string `json:"channel"`
	Enabled                 bool   `json:"enabled"`
	Configured              bool   `json:"configured"`
	Status                  string `json:"status"`
	PublicBaseURLConfigured bool   `json:"public_base_url_configured"`
	PublicBaseURLHost       string `json:"public_base_url_host,omitempty"`
	Reason                  string `json:"reason,omitempty"`
	// EventTypes is intentionally excluded from JSON: the status payload keeps
	// only fixed readiness metadata, and delivery event types are visible in
	// delivery history instead.
	EventTypes []string `json:"-"`
}

// TransactionalStatus computes the safe readiness view. Status is one of
// disabled / not_configured / enabled. Reason (when not enabled) is a fixed
// machine-readable code (smtp_disabled, transactional_disabled,
// smtp_not_configured, public_base_url_missing, public_base_url_invalid).
func (c *Config) TransactionalStatus() TransactionalStatus {
	st := TransactionalStatus{
		Channel:    ChannelSMTP,
		EventTypes: TransactionalEventTypes(),
	}
	if c == nil || c.SMTP == nil || !c.SMTP.Enabled {
		st.Status = "disabled"
		st.Reason = "smtp_disabled"
		return st
	}
	if c.TransactionalEnabled != nil && !*c.TransactionalEnabled {
		st.Status = "disabled"
		st.Reason = "transactional_disabled"
		return st
	}
	st.Enabled = true
	if c.SMTP.ValidateFields() != nil {
		st.Status = "not_configured"
		st.Reason = "smtp_not_configured"
		return st
	}
	canonical, err := CanonicalPublicBaseURL(c.PublicBaseURL)
	if strings.TrimSpace(c.PublicBaseURL) == "" {
		st.Status = "not_configured"
		st.Reason = "public_base_url_missing"
		return st
	}
	if err != nil {
		st.Status = "not_configured"
		st.Reason = "public_base_url_invalid"
		return st
	}
	st.Configured = true
	st.Status = "enabled"
	st.PublicBaseURLConfigured = true
	if parsed, perr := url.Parse(canonical); perr == nil {
		st.PublicBaseURLHost = parsed.Host
	}
	return st
}

// TransactionalReady reports whether transactional email can be queued and
// sent right now. It requires enabled SMTP, valid SMTP fields, transactional
// enabled and a valid public_base_url.
func (c *Config) TransactionalReady() bool {
	return c.TransactionalStatus().Status == "enabled"
}

// Validate rejects invalid configuration when a channel is enabled. Disabled
// channels are allowed to be empty (or partially filled) so operators can
// stage a config without activating it. Error messages never include secret
// values or full URLs.
func (c *Config) Validate() error {
	if c == nil {
		return nil
	}
	if c.RetentionDays < 0 {
		return errors.New("notifications.retention_days must be >= 0")
	}
	if strings.TrimSpace(c.PublicBaseURL) != "" {
		if _, err := CanonicalPublicBaseURL(c.PublicBaseURL); err != nil {
			return fmt.Errorf("notifications.public_base_url: %w", err)
		}
	}
	if c.SMTP != nil && c.SMTP.Enabled {
		if err := c.SMTP.ValidateFields(); err != nil {
			return fmt.Errorf("notifications.smtp: %w", err)
		}
	}
	if c.Slack != nil && c.Slack.Enabled {
		if err := c.Slack.ValidateFields(); err != nil {
			return fmt.Errorf("notifications.slack: %w", err)
		}
	}
	return nil
}

// ValidateFields validates the SMTP fields regardless of the Enabled flag.
// It is also used to compute the "configured" status bit.
func (cfg *SMTPConfig) ValidateFields() error {
	if cfg == nil {
		return errors.New("not configured")
	}
	host := strings.TrimSpace(cfg.Host)
	if host == "" {
		return errors.New("host is required when enabled")
	}
	if err := validateSMTPHost(host); err != nil {
		return err
	}
	if cfg.Port <= 0 || cfg.Port > 65535 {
		return errors.New("port must be between 1 and 65535")
	}
	if _, err := normalizeEmailAddress(cfg.From); err != nil {
		return errors.New("from must be a valid email address")
	}
	if strings.TrimSpace(cfg.ReplyTo) != "" {
		if _, err := normalizeEmailAddress(cfg.ReplyTo); err != nil {
			return errors.New("reply_to must be a valid email address")
		}
	}
	mode := strings.ToLower(strings.TrimSpace(cfg.TLSMode))
	if mode == "" {
		mode = SMTPTLSModeStartTLS
	}
	if mode != SMTPTLSModeStartTLS && mode != SMTPTLSModeImplicit {
		return errors.New("tls_mode must be starttls or implicit")
	}
	if strings.ContainsAny(cfg.Username, "\r\n") {
		return errors.New("username must not contain line breaks")
	}
	if strings.TrimSpace(cfg.Username) != "" {
		if cfg.Password == nil || cfg.Password.GetValue() == "" {
			return errors.New("password is required when username is set (and any env/vault reference must resolve)")
		}
	}
	for i, raw := range cfg.AdminRecipients {
		if _, err := normalizeEmailAddress(raw); err != nil {
			return fmt.Errorf("admin_recipients[%d] must be a valid email address", i)
		}
	}
	return nil
}

// ValidateFields validates the Slack fields regardless of the Enabled flag.
func (cfg *SlackConfig) ValidateFields() error {
	if cfg == nil {
		return errors.New("not configured")
	}
	if cfg.WebhookURL == nil || cfg.WebhookURL.GetValue() == "" {
		return errors.New("webhook_url is required when enabled (and any env/vault reference must resolve)")
	}
	if err := ValidateSlackWebhookURL(cfg.WebhookURL.GetValue()); err != nil {
		return err
	}
	for name, value := range map[string]string{"channel": cfg.Channel, "username": cfg.Username} {
		if strings.ContainsAny(value, "\r\n\t") {
			return fmt.Errorf("%s must not contain control characters", name)
		}
		if len(value) > 120 {
			return fmt.Errorf("%s is too long", name)
		}
	}
	return nil
}

// ValidateSlackWebhookURL enforces the SSRF-safe URL policy at configuration
// time: https only, no userinfo, public host (literal private/loopback/
// link-local/metadata addresses rejected; DNS is re-validated at dial time).
// Errors never echo the URL or its token path.
func ValidateSlackWebhookURL(raw string) error {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return errors.New("webhook_url is required when enabled")
	}
	parsed, err := url.Parse(raw)
	if err != nil {
		return errors.New("webhook_url must be a valid https URL")
	}
	if parsed.Scheme != "https" {
		return errors.New("webhook_url must use https")
	}
	if parsed.User != nil {
		return errors.New("webhook_url must not contain userinfo")
	}
	host := parsed.Hostname()
	if host == "" {
		return errors.New("webhook_url must include a host")
	}
	if parsed.Path == "" || parsed.Path == "/" {
		return errors.New("webhook_url must include a path")
	}
	if err := validatePublicHost(host); err != nil {
		return err
	}
	return nil
}

func validateSMTPHost(host string) error {
	if strings.ContainsAny(host, " \t\r\n") || strings.Contains(host, "://") || strings.ContainsAny(host, "/@") {
		return errors.New("host must be a bare hostname or IP address (no scheme, path or port)")
	}
	return validatePublicHost(host)
}

func validatePublicHost(host string) error {
	h := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(host), "."))
	if h == "" {
		return errors.New("host is required")
	}
	if h == "localhost" || strings.HasSuffix(h, ".localhost") ||
		h == "metadata.google.internal" || h == "metadata" {
		return errors.New("host must be a public address (loopback/private/link-local/metadata targets are blocked)")
	}
	ipHost := strings.TrimPrefix(strings.TrimSuffix(h, "]"), "[")
	if ip := net.ParseIP(ipHost); ip != nil {
		if !network.IsPublicIP(ip) {
			return errors.New("host must be a public address (loopback/private/link-local/metadata targets are blocked)")
		}
	}
	return nil
}

// CanonicalPublicBaseURL validates and normalizes the configured public base
// URL used for transactional email links. It accepts only absolute http/https
// URLs with a host, rejects userinfo, query, fragment, control characters,
// backslashes and dot-segment/path-traversal attempts, and strips trailing
// slashes. Errors never echo the input value.
func CanonicalPublicBaseURL(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", errors.New("public_base_url is required for transactional email")
	}
	for _, r := range trimmed {
		if r <= 0x20 || r == 0x7f || r == '\\' {
			return "", errors.New("public_base_url must not contain whitespace, control characters or backslashes")
		}
	}
	parsed, err := url.Parse(trimmed)
	if err != nil {
		return "", errors.New("public_base_url must be a valid absolute http or https URL")
	}
	scheme := strings.ToLower(parsed.Scheme)
	if scheme != "http" && scheme != "https" {
		return "", errors.New("public_base_url must use http or https")
	}
	if parsed.User != nil {
		return "", errors.New("public_base_url must not contain userinfo")
	}
	if parsed.Host == "" || parsed.Hostname() == "" {
		return "", errors.New("public_base_url must include a host")
	}
	if parsed.RawQuery != "" || parsed.ForceQuery || parsed.Fragment != "" {
		return "", errors.New("public_base_url must not contain query or fragment")
	}
	escapedPath := strings.ToLower(parsed.EscapedPath())
	if strings.Contains(escapedPath, "..") || strings.Contains(escapedPath, "%2e") || strings.Contains(escapedPath, "//") {
		return "", errors.New("public_base_url must not contain path traversal or repeated slashes")
	}
	path := strings.TrimRight(parsed.Path, "/")
	if strings.HasSuffix(path, "/") {
		path = strings.TrimRight(path, "/")
	}
	// Rebuild without query/fragment/userinfo so callers get a canonical value.
	canonical := &url.URL{
		Scheme: scheme,
		Host:   parsed.Host,
		Path:   path,
	}
	out := strings.TrimRight(canonical.String(), "/")
	if out == "" || strings.HasSuffix(out, ":") {
		return "", errors.New("public_base_url must be a valid absolute http or https URL")
	}
	return out, nil
}

func normalizeEmailAddress(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if s == "" || len(s) > 320 || strings.ContainsAny(s, "\r\n\t") {
		return "", errors.New("invalid email address")
	}
	addr, err := mail.ParseAddress(s)
	if err != nil {
		return "", err
	}
	if addr.Name != "" || !strings.EqualFold(addr.Address, s) {
		return "", errors.New("email address must be a bare address")
	}
	at := strings.LastIndex(addr.Address, "@")
	if at <= 0 || at == len(addr.Address)-1 {
		return "", errors.New("invalid email address")
	}
	return strings.ToLower(addr.Address), nil
}

// CredentialSource reports where a SecretVar credential comes from without
// revealing its value or environment variable name: "env", "vault", "config",
// or "" when unset.
func CredentialSource(s *schemas.SecretVar) string {
	if s == nil {
		return ""
	}
	switch s.Type() {
	case schemas.SecretTypeEnv:
		return "env"
	case schemas.SecretTypeVault:
		return "vault"
	default:
		if s.GetValue() != "" {
			return "config"
		}
		return ""
	}
}
