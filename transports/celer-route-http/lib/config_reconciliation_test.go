package lib

import (
	"strings"
	"testing"

	"github.com/pin-gou/celer-route/core/schemas"
	"github.com/pin-gou/celer-route/framework/reconciliation"
)

func TestLoadReconciliationConfigDefaultsDisabled(t *testing.T) {
	cfg := &Config{}
	if err := loadReconciliationConfig(cfg, &ConfigData{}); err != nil {
		t.Fatalf("load defaults: %v", err)
	}
	if cfg.Reconciliation == nil || cfg.Reconciliation.UsageAPIEnabled() || cfg.Reconciliation.ScheduleEnabled() {
		t.Fatalf("default reconciliation config must be all disabled: %+v", cfg.Reconciliation)
	}
}

func TestLoadReconciliationConfigRejectsInvalidEnabledWithoutLeakingSecret(t *testing.T) {
	const sentinel = "SENTINEL_LOAD_RECONFIG_KEY"
	cfg := &Config{}
	data := &ConfigData{Reconciliation: &reconciliation.Config{
		UsageAPI: &reconciliation.UsageAPIConfig{
			Enabled: true,
			OpenAI:  &reconciliation.ProviderConfig{Enabled: true, APIKey: schemas.NewSecretVar(sentinel), BaseURL: "http://127.0.0.1:8080"},
		},
	}}
	err := loadReconciliationConfig(cfg, data)
	if err == nil {
		t.Fatal("expected invalid base_url to fail startup validation")
	}
	if !strings.Contains(err.Error(), "invalid reconciliation configuration") {
		t.Fatalf("error = %v", err)
	}
	if strings.Contains(err.Error(), sentinel) {
		t.Fatalf("error leaked secret: %v", err)
	}
}

func TestLoadReconciliationConfigValidEnabled(t *testing.T) {
	const sentinel = "SENTINEL_LOAD_RECONFIG_VALID"
	cfg := &Config{}
	data := &ConfigData{Reconciliation: &reconciliation.Config{
		UsageAPI: &reconciliation.UsageAPIConfig{
			Enabled: true,
			OpenAI:  &reconciliation.ProviderConfig{Enabled: true, APIKey: schemas.NewSecretVar(sentinel)},
		},
		Schedule: &reconciliation.ScheduleConfig{Enabled: true, IntervalSeconds: 3600},
	}}
	if err := loadReconciliationConfig(cfg, data); err != nil {
		t.Fatalf("load valid config: %v", err)
	}
	if cfg.Reconciliation == nil || !cfg.Reconciliation.UsageAPIEnabled() || !cfg.Reconciliation.ScheduleEnabled() {
		t.Fatalf("config not enabled: %+v", cfg.Reconciliation)
	}
	// ConfigData JSON unmarshal recognizes the new top-level section.
	var parsed ConfigData
	if err := parsed.UnmarshalJSON([]byte(`{"reconciliation":{"usage_api":{"enabled":false,"openai":{"enabled":false,"api_key":"env.X"}}}}`)); err != nil {
		t.Fatalf("unmarshal reconciliation section: %v", err)
	}
	if parsed.Reconciliation == nil || parsed.Reconciliation.UsageAPI == nil || parsed.Reconciliation.UsageAPI.OpenAI == nil {
		t.Fatalf("reconciliation section not parsed: %+v", parsed.Reconciliation)
	}
}
