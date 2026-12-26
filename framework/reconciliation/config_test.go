package reconciliation

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/pin-gou/celer-route/core/schemas"
)

func TestConfigDefaultsAllDisabled(t *testing.T) {
	var nilCfg *Config
	norm := nilCfg.Normalize()
	if norm.UsageAPIEnabled() || norm.ScheduleEnabled() {
		t.Fatal("nil config must be all disabled")
	}
	if norm.Schedule.Period != SchedulePeriodPreviousMonth {
		t.Fatalf("default schedule period = %q", norm.Schedule.Period)
	}
	if norm.ScheduleInterval() <= 0 {
		t.Fatalf("default schedule interval must be positive")
	}
	if err := norm.Validate(); err != nil {
		t.Fatalf("disabled config should validate: %v", err)
	}
	client := NewClient(nil, nil)
	st := client.Status()
	if st.GlobalEnabled || len(st.EnabledProviders) != 0 {
		t.Fatalf("nil config must not enable providers: %+v", st)
	}
	for _, p := range st.Providers {
		if p.Enabled || p.Configured || p.Status != "disabled" {
			t.Fatalf("provider %s must default disabled: %+v", p.Provider, p)
		}
	}
	if st.Schedule.Enabled || !st.Schedule.DefaultDisabled {
		t.Fatalf("schedule must default disabled: %+v", st.Schedule)
	}
	if client.SupportsProvider(ProviderOpenAI) {
		t.Fatal("disabled client must not support openai")
	}
}

func TestConfigValidationRejectsBadEnabledConfigWithoutEchoingSecret(t *testing.T) {
	secret := "SENTINEL_RECON_SECRET_KEY"
	bad := []struct {
		name string
		cfg  *Config
	}{
		{
			name: "global enabled without providers",
			cfg:  &Config{UsageAPI: &UsageAPIConfig{Enabled: true}},
		},
		{
			name: "provider enabled missing key",
			cfg: &Config{UsageAPI: &UsageAPIConfig{
				Enabled: true,
				OpenAI:  &ProviderConfig{Enabled: true},
			}},
		},
		{
			name: "provider enabled unresolved env key",
			cfg: &Config{UsageAPI: &UsageAPIConfig{
				Enabled: true,
				OpenAI:  &ProviderConfig{Enabled: true, APIKey: schemas.NewSecretVar("env.RECON_TEST_MISSING_KEY")},
			}},
		},
		{
			name: "http base url",
			cfg: &Config{UsageAPI: &UsageAPIConfig{
				Enabled: true,
				OpenAI:  &ProviderConfig{Enabled: true, APIKey: schemas.NewSecretVar(secret), BaseURL: "http://api.openai.com"},
			}},
		},
		{
			name: "loopback base url",
			cfg: &Config{UsageAPI: &UsageAPIConfig{
				Enabled: true,
				OpenAI:  &ProviderConfig{Enabled: true, APIKey: schemas.NewSecretVar(secret), BaseURL: "https://127.0.0.1/v1"},
			}},
		},
		{
			name: "metadata base url",
			cfg: &Config{UsageAPI: &UsageAPIConfig{
				Enabled: true,
				OpenAI:  &ProviderConfig{Enabled: true, APIKey: schemas.NewSecretVar(secret), BaseURL: "https://169.254.169.254/latest"},
			}},
		},
		{
			name: "userinfo base url",
			cfg: &Config{UsageAPI: &UsageAPIConfig{
				Enabled: true,
				OpenAI:  &ProviderConfig{Enabled: true, APIKey: schemas.NewSecretVar(secret), BaseURL: "https://user:pass@api.openai.com"},
			}},
		},
		{
			name: "schedule enabled without usage api",
			cfg:  &Config{Schedule: &ScheduleConfig{Enabled: true}},
		},
		{
			name: "schedule interval too small",
			cfg: &Config{
				UsageAPI: &UsageAPIConfig{Enabled: true, OpenAI: &ProviderConfig{Enabled: true, APIKey: schemas.NewSecretVar(secret)}},
				Schedule: &ScheduleConfig{Enabled: true, IntervalSeconds: 5},
			},
		},
		{
			name: "schedule bad period",
			cfg: &Config{
				UsageAPI: &UsageAPIConfig{Enabled: true, OpenAI: &ProviderConfig{Enabled: true, APIKey: schemas.NewSecretVar(secret)}},
				Schedule: &ScheduleConfig{Enabled: true, IntervalSeconds: 3600, Period: "current_month"},
			},
		},
	}
	for _, tc := range bad {
		err := tc.cfg.Normalize().Validate()
		if err == nil {
			t.Fatalf("%s: expected validation error", tc.name)
		}
		if strings.Contains(err.Error(), secret) {
			t.Fatalf("%s: validation error leaked secret: %s", tc.name, err)
		}
	}

	// Disabled channels/providers allow staged junk without validating.
	staged := &Config{UsageAPI: &UsageAPIConfig{OpenAI: &ProviderConfig{Enabled: true, BaseURL: "http://127.0.0.1"}}}
	if err := staged.Normalize().Validate(); err != nil {
		t.Fatalf("disabled global switch should allow staged config: %v", err)
	}

	good := &Config{
		UsageAPI: &UsageAPIConfig{
			Enabled: true,
			OpenAI:  &ProviderConfig{Enabled: true, APIKey: schemas.NewSecretVar(secret), BaseURL: "https://api.openai.com"},
		},
		Schedule: &ScheduleConfig{Enabled: true, IntervalSeconds: 3600, Period: SchedulePeriodPreviousMonth},
	}
	if err := good.Normalize().Validate(); err != nil {
		t.Fatalf("valid config rejected: %v", err)
	}
}

func TestSecretVarEnvReferenceAndStatusRedaction(t *testing.T) {
	const secret = "SENTINEL_RECON_ENV_KEY"
	t.Setenv("RECON_TEST_OPENAI_API_KEY", secret)
	cfg := (&Config{
		UsageAPI: &UsageAPIConfig{
			Enabled: true,
			OpenAI: &ProviderConfig{
				Enabled: true,
				APIKey:  schemas.NewSecretVar("env.RECON_TEST_OPENAI_API_KEY"),
			},
			Anthropic: &ProviderConfig{Enabled: true, APIKey: schemas.NewSecretVar("")},
			DeepSeek:  &ProviderConfig{Enabled: false, APIKey: schemas.NewSecretVar(secret)},
		},
	}).Normalize()
	// Anthropic is intentionally enabled with an unresolved key here to pin
	// runtime not_configured status; startup Validate rejects this config.
	if err := cfg.Validate(); err == nil {
		t.Fatal("expected startup validation to reject unresolved enabled provider key")
	}
	client := NewClient(cfg, nil)
	st := client.Status()
	if !client.SupportsProvider(ProviderOpenAI) || client.SupportsProvider(ProviderAnthropic) {
		t.Fatalf("unexpected provider support: %+v", st.Providers)
	}
	if got := client.EnabledProviders(); len(got) != 1 || got[0] != ProviderOpenAI {
		t.Fatalf("enabled providers = %v", got)
	}
	byName := map[string]ProviderStatus{}
	for _, p := range st.Providers {
		byName[p.Provider] = p
	}
	if p := byName[ProviderOpenAI]; p.Status != "enabled" || p.CredentialSource != "env" || !p.Configured {
		t.Fatalf("openai status = %+v", p)
	}
	if p := byName[ProviderAnthropic]; p.Status != "not_configured" || p.CredentialSource != "" {
		t.Fatalf("anthropic status = %+v", p)
	}
	if p := byName[ProviderDeepSeek]; p.Status != "disabled" || p.Enabled {
		t.Fatalf("deepseek status = %+v", p)
	}
	raw, _ := json.Marshal(st)
	for _, bad := range []string{secret, "RECON_TEST_OPENAI_API_KEY"} {
		if strings.Contains(string(raw), bad) {
			t.Fatalf("status leaked %q: %s", bad, raw)
		}
	}
	// FetchUsage error for an unconfigured provider must not leak any secret.
	_, err := client.FetchUsage(t.Context(), ProviderAnthropic, time.Now().UTC(), time.Now().UTC().AddDate(0, 1, 0))
	if err == nil {
		t.Fatal("expected not_configured error")
	}
	if strings.Contains(err.Error(), secret) {
		t.Fatalf("error leaked secret: %v", err)
	}
}
