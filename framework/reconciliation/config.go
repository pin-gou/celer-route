// Package reconciliation implements the opt-in provider usage API clients
// (OpenAI, Anthropic, DeepSeek) and the default-disabled schedule metadata
// used by billing reconciliation.
//
// Security boundary (P4c):
//   - Every provider integration defaults to disabled. Absent config behaves
//     exactly like the legacy gateway: capabilities report usage_api
//     unavailable, runs capture the gateway side as a pending batch, and no
//     network request or background ticker is registered.
//   - Credentials are SecretVar values (literal, "env.VAR" or "vault.path")
//     and are never logged, returned by status/capabilities APIs, written to
//     audits, or echoed in error strings. Only credential_source (config /
//     env / vault) and boolean safety metadata are exposed.
//   - Custom base_url overrides are config.json-only and must be https + a
//     public address; production HTTP uses the strict SSRF-safe dialer,
//     TLS >= 1.2, no redirects and no proxy inheritance. Tests inject an
//     HTTP client to reach loopback mock servers without weakening defaults.
//   - Only USD is supported. Non-USD provider responses are rejected with an
//     explicit unsupported-currency error rather than converted.
package reconciliation

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"strings"
	"time"

	"github.com/pin-gou/celer-route/core/network"
	"github.com/pin-gou/celer-route/core/schemas"
)

const (
	ProviderOpenAI    = "openai"
	ProviderAnthropic = "anthropic"
	ProviderDeepSeek  = "deepseek"

	SchedulePeriodPreviousMonth = "previous_month"

	// DefaultScheduleIntervalSeconds is the ticker cadence used when the
	// schedule is enabled without an explicit interval. The job itself is
	// idempotent per (provider, period), so frequent ticks stay cheap.
	DefaultScheduleIntervalSeconds = 6 * 60 * 60
	MinScheduleIntervalSeconds     = 60
	MaxScheduleIntervalSeconds     = 7 * 24 * 60 * 60

	// DefaultHTTPTimeout bounds one provider usage API attempt.
	DefaultHTTPTimeout = 15 * time.Second
	// DefaultMaxRetries is the number of retries after the first attempt for
	// retryable failures (timeout, network, 408, 429, 5xx).
	DefaultMaxRetries = 2
	// MaxResponseBytes caps a provider usage API response body (1 MiB).
	MaxResponseBytes = 1 << 20
)

// SupportedProviders returns the first-wave providers in stable order.
func SupportedProviders() []string {
	return []string{ProviderOpenAI, ProviderAnthropic, ProviderDeepSeek}
}

// Config is the config.json-only `reconciliation` section. It is read at boot
// and never persisted to the config store or serialized by GET /api/config,
// so credentials never round-trip through the admin API or UI.
type Config struct {
	UsageAPI *UsageAPIConfig `json:"usage_api,omitempty"`
	Schedule *ScheduleConfig `json:"schedule,omitempty"`
}

// UsageAPIConfig contains the global usage API switch plus per-provider
// credentials. Both the global flag and the provider flag must be true for a
// provider to be usable; when the global flag is false every provider reports
// disabled regardless of staged fields.
type UsageAPIConfig struct {
	Enabled   bool            `json:"enabled,omitempty"`
	OpenAI    *ProviderConfig `json:"openai,omitempty"`
	Anthropic *ProviderConfig `json:"anthropic,omitempty"`
	DeepSeek  *ProviderConfig `json:"deepseek,omitempty"`
}

// ProviderConfig holds one provider's usage API credentials and optional
// base URL override (tests / proxies to an equivalent public endpoint).
type ProviderConfig struct {
	Enabled bool               `json:"enabled,omitempty"`
	APIKey  *schemas.SecretVar `json:"api_key,omitempty"`
	BaseURL string             `json:"base_url,omitempty"`
}

// ScheduleConfig configures the default-disabled periodic reconciliation job.
type ScheduleConfig struct {
	Enabled         bool   `json:"enabled,omitempty"`
	IntervalSeconds int    `json:"interval_seconds,omitempty"`
	Period          string `json:"period,omitempty"`
}

// Normalize applies safe defaults without changing enabled flags.
func (c *Config) Normalize() *Config {
	if c == nil {
		c = &Config{}
	}
	if c.UsageAPI == nil {
		c.UsageAPI = &UsageAPIConfig{}
	}
	if c.UsageAPI.OpenAI != nil {
		c.UsageAPI.OpenAI.BaseURL = strings.TrimSpace(c.UsageAPI.OpenAI.BaseURL)
	}
	if c.UsageAPI.Anthropic != nil {
		c.UsageAPI.Anthropic.BaseURL = strings.TrimSpace(c.UsageAPI.Anthropic.BaseURL)
	}
	if c.UsageAPI.DeepSeek != nil {
		c.UsageAPI.DeepSeek.BaseURL = strings.TrimSpace(c.UsageAPI.DeepSeek.BaseURL)
	}
	if c.Schedule == nil {
		c.Schedule = &ScheduleConfig{}
	}
	s := c.Schedule
	if strings.TrimSpace(s.Period) == "" {
		s.Period = SchedulePeriodPreviousMonth
	} else {
		s.Period = strings.ToLower(strings.TrimSpace(s.Period))
	}
	if s.IntervalSeconds == 0 {
		s.IntervalSeconds = DefaultScheduleIntervalSeconds
	}
	return c
}

// UsageAPIEnabled reports whether the global usage API switch is on.
func (c *Config) UsageAPIEnabled() bool {
	return c != nil && c.UsageAPI != nil && c.UsageAPI.Enabled
}

// ScheduleEnabled reports whether the periodic schedule is enabled.
func (c *Config) ScheduleEnabled() bool {
	return c != nil && c.Schedule != nil && c.Schedule.Enabled
}

// ScheduleInterval returns the normalized ticker interval.
func (c *Config) ScheduleInterval() time.Duration {
	if c == nil || c.Schedule == nil || c.Schedule.IntervalSeconds <= 0 {
		return time.Duration(DefaultScheduleIntervalSeconds) * time.Second
	}
	return time.Duration(c.Schedule.IntervalSeconds) * time.Second
}

// ProviderConfigFor returns the provider block (normalized) or nil.
func (u *UsageAPIConfig) ProviderConfigFor(provider string) *ProviderConfig {
	if u == nil {
		return nil
	}
	switch strings.ToLower(strings.TrimSpace(provider)) {
	case ProviderOpenAI:
		return u.OpenAI
	case ProviderAnthropic:
		return u.Anthropic
	case ProviderDeepSeek:
		return u.DeepSeek
	}
	return nil
}

// Validate rejects invalid enabled configurations. Disabled providers allow
// staged/partial fields so operators can prepare config before activation.
// Error messages never include credential values or full URLs.
func (c *Config) Validate() error {
	if c == nil {
		return nil
	}
	cfg := c.Normalize()
	if cfg.UsageAPI != nil && cfg.UsageAPI.Enabled {
		enabledProviders := 0
		for _, provider := range SupportedProviders() {
			p := cfg.UsageAPI.ProviderConfigFor(provider)
			if p == nil || !p.Enabled {
				continue
			}
			enabledProviders++
			if err := p.ValidateFields(); err != nil {
				return fmt.Errorf("reconciliation.usage_api.%s: %w", provider, err)
			}
		}
		if enabledProviders == 0 {
			return errors.New("reconciliation.usage_api: enabled requires at least one provider to be enabled")
		}
	}
	if cfg.Schedule != nil && cfg.Schedule.Enabled {
		if !cfg.UsageAPI.Enabled {
			return errors.New("reconciliation.schedule: usage_api must be enabled when schedule is enabled")
		}
		if _, err := cfg.enabledProviderList(); err != nil {
			return fmt.Errorf("reconciliation.schedule: %w", err)
		}
		if cfg.Schedule.IntervalSeconds < MinScheduleIntervalSeconds || cfg.Schedule.IntervalSeconds > MaxScheduleIntervalSeconds {
			return fmt.Errorf("reconciliation.schedule: interval_seconds must be between %d and %d", MinScheduleIntervalSeconds, MaxScheduleIntervalSeconds)
		}
		if cfg.Schedule.Period != SchedulePeriodPreviousMonth {
			return fmt.Errorf("reconciliation.schedule: period must be %q", SchedulePeriodPreviousMonth)
		}
	}
	return nil
}

func (c *Config) enabledProviderList() ([]string, error) {
	out := make([]string, 0, 3)
	for _, provider := range SupportedProviders() {
		p := c.UsageAPI.ProviderConfigFor(provider)
		if p == nil || !p.Enabled {
			continue
		}
		if err := p.ValidateFields(); err != nil {
			return nil, fmt.Errorf("%s: %w", provider, err)
		}
		out = append(out, provider)
	}
	if len(out) == 0 {
		return nil, errors.New("no provider usage API is enabled")
	}
	return out, nil
}

// ValidateFields validates one provider block regardless of the global
// switch. Used by startup validation and status derivation.
func (p *ProviderConfig) ValidateFields() error {
	if p == nil {
		return errors.New("not configured")
	}
	if p.APIKey == nil || strings.TrimSpace(p.APIKey.GetValue()) == "" {
		return errors.New("api_key is required when enabled (and any env/vault reference must resolve)")
	}
	if strings.ContainsAny(p.APIKey.GetValue(), "\r\n") {
		return errors.New("api_key must not contain line breaks")
	}
	if strings.TrimSpace(p.BaseURL) != "" {
		if err := ValidateBaseURL(p.BaseURL); err != nil {
			return err
		}
	}
	return nil
}

// ValidateBaseURL enforces the SSRF-safe base_url override policy at
// configuration time: https only, no userinfo/query/fragment, public host
// (literal loopback/private/CGNAT/link-local/metadata rejected; DNS is
// re-validated at dial time). Errors never echo the raw URL.
func ValidateBaseURL(raw string) error {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	parsed, err := url.Parse(raw)
	if err != nil {
		return errors.New("base_url must be a valid https URL")
	}
	if parsed.Scheme != "https" {
		return errors.New("base_url must use https")
	}
	if parsed.User != nil {
		return errors.New("base_url must not contain userinfo")
	}
	if parsed.RawQuery != "" || parsed.Fragment != "" {
		return errors.New("base_url must not contain query or fragment")
	}
	host := parsed.Hostname()
	if host == "" {
		return errors.New("base_url must include a host")
	}
	if err := validatePublicHost(host); err != nil {
		return err
	}
	return nil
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

// ProviderStatus is the credential-free runtime status of one provider
// client. It never contains credential values, env var names, or base URLs.
type ProviderStatus struct {
	Provider         string `json:"provider"`
	Enabled          bool   `json:"enabled"`
	Configured       bool   `json:"configured"`
	Status           string `json:"status"` // disabled | not_configured | enabled
	CredentialSource string `json:"credential_source,omitempty"`
	CustomBaseURL    bool   `json:"custom_base_url,omitempty"`
	Detail           string `json:"detail,omitempty"`
}

// ScheduleProviderResult is one provider's outcome in a scheduled run
// (credential-free; error summaries are pre-sanitized).
type ScheduleProviderResult struct {
	Provider         string `json:"provider"`
	Status           string `json:"status"`
	ReconciliationID string `json:"reconciliation_id,omitempty"`
	Skipped          bool   `json:"skipped,omitempty"`
	ErrorSummary     string `json:"error_summary,omitempty"`
}

// ScheduleRunSummary is the safe last-run metadata exposed by capabilities.
type ScheduleRunSummary struct {
	PeriodStart    time.Time                `json:"period_start"`
	PeriodEnd      time.Time                `json:"period_end"`
	StartedAt      time.Time                `json:"started_at"`
	CompletedAt    time.Time                `json:"completed_at"`
	Status         string                   `json:"status"` // completed | partial | failed
	Succeeded      int                      `json:"succeeded"`
	Failed         int                      `json:"failed"`
	Skipped        int                      `json:"skipped"`
	Results        []ScheduleProviderResult `json:"results,omitempty"`
	PartialSuccess bool                     `json:"partial_success,omitempty"`
}

// ScheduleStatus is the config + last-run status exposed by capabilities.
type ScheduleStatus struct {
	Enabled         bool                `json:"enabled"`
	Period          string              `json:"period"`
	IntervalSeconds int                 `json:"interval_seconds"`
	DefaultDisabled bool                `json:"default_disabled"`
	LastRun         *ScheduleRunSummary `json:"last_run,omitempty"`
}

// Status is the credential-free runtime status returned to capabilities.
type Status struct {
	GlobalEnabled    bool             `json:"global_enabled"`
	DefaultDisabled  bool             `json:"default_disabled"`
	ConfigSource     string           `json:"config_source"`
	ConfigEditable   bool             `json:"config_editable"`
	Currency         string           `json:"currency"`
	Providers        []ProviderStatus `json:"providers"`
	EnabledProviders []string         `json:"enabled_providers"`
	Schedule         ScheduleStatus   `json:"schedule"`
}
