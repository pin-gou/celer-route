package lib

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestLoadNotificationsConfigDefaultsDisabledAndSecretEnvRef(t *testing.T) {
	// Absent notifications section => all channels disabled with delivery defaults.
	config := &Config{}
	if err := loadNotificationsConfig(config, &ConfigData{}); err != nil {
		t.Fatalf("absent notifications config should not fail: %v", err)
	}
	if config.Notifications == nil || config.Notifications.Enabled() {
		t.Fatalf("absent notifications config must default disabled: %+v", config.Notifications)
	}
	if config.Notifications.Delivery.MaxAttempts != 3 {
		t.Fatalf("expected default delivery tuning, got %+v", config.Notifications.Delivery)
	}

	// Enabled channel with env-reference secret parses and validates.
	t.Setenv("EXTNOTIFY_LIB_TEST_PASSWORD", "SENTINEL_LIB_PASSWORD")
	var cd ConfigData
	raw := `{"notifications":{"smtp":{"enabled":true,"host":"smtp.example.com","port":587,"username":"bot","password":"env.EXTNOTIFY_LIB_TEST_PASSWORD","from":"alerts@example.com"}}}`
	if err := json.Unmarshal([]byte(raw), &cd); err != nil {
		t.Fatalf("unmarshal config data: %v", err)
	}
	config = &Config{}
	if err := loadNotificationsConfig(config, &cd); err != nil {
		t.Fatalf("valid env-notifications config rejected: %v", err)
	}
	if !config.Notifications.SMTPEnabled() {
		t.Fatal("expected smtp enabled")
	}
	if config.Notifications.SMTP.Password.GetValue() != "SENTINEL_LIB_PASSWORD" {
		t.Fatal("env secret reference did not resolve")
	}
	// Config.Notifications is json:"-" so it is never serialized accidentally.
	serialized, _ := json.Marshal(config)
	if strings.Contains(string(serialized), "SENTINEL_LIB_PASSWORD") {
		t.Fatalf("config serialization leaked secret: %s", serialized)
	}

	// Enabled invalid config fails clearly without echoing secrets.
	var bad ConfigData
	badRaw := `{"notifications":{"smtp":{"enabled":true,"port":587,"from":"alerts@example.com","password":"SENTINEL_LITERAL_PW"}}}`
	if err := json.Unmarshal([]byte(badRaw), &bad); err != nil {
		t.Fatalf("unmarshal bad config data: %v", err)
	}
	err := loadNotificationsConfig(&Config{}, &bad)
	if err == nil {
		t.Fatal("enabled smtp without host must fail")
	}
	if strings.Contains(err.Error(), "SENTINEL_LITERAL_PW") {
		t.Fatalf("startup error leaked password: %v", err)
	}

	var badSlack ConfigData
	badSlackRaw := `{"notifications":{"slack":{"enabled":true,"webhook_url":"http://127.0.0.1/SENTINEL_TOKEN"}}}`
	if err := json.Unmarshal([]byte(badSlackRaw), &badSlack); err != nil {
		t.Fatalf("unmarshal bad slack config: %v", err)
	}
	err = loadNotificationsConfig(&Config{}, &badSlack)
	if err == nil {
		t.Fatal("enabled slack with http/private URL must fail")
	}
	if strings.Contains(err.Error(), "SENTINEL_TOKEN") || strings.Contains(err.Error(), "127.0.0.1") {
		t.Fatalf("startup error leaked webhook URL/token: %v", err)
	}
	// Disabled channel with invalid-looking field is tolerated (staged config).
	var disabledBad ConfigData
	if err := json.Unmarshal([]byte(`{"notifications":{"slack":{"enabled":false,"webhook_url":"http://127.0.0.1/x"}}}`), &disabledBad); err != nil {
		t.Fatal(err)
	}
	if err := loadNotificationsConfig(&Config{}, &disabledBad); err != nil {
		t.Fatalf("disabled channel should not fail startup: %v", err)
	}

	// Transactional email config: valid normalized base URL + explicit toggle.
	var txd ConfigData
	txRaw := `{"notifications":{"smtp":{"enabled":true,"host":"smtp.example.com","port":587,"from":"alerts@example.com","password":"SENTINEL_TX_PASSWORD"},"public_base_url":"https://portal.example.com/base/","transactional_enabled":false}}`
	if err := json.Unmarshal([]byte(txRaw), &txd); err != nil {
		t.Fatal(err)
	}
	txConfig := &Config{}
	if err := loadNotificationsConfig(txConfig, &txd); err != nil {
		t.Fatalf("valid transactional config rejected: %v", err)
	}
	if txConfig.Notifications.PublicBaseURL != "https://portal.example.com/base" {
		t.Fatalf("base URL not normalized: %q", txConfig.Notifications.PublicBaseURL)
	}
	if txConfig.Notifications.TransactionalStatus().Status != "disabled" ||
		txConfig.Notifications.TransactionalStatus().Reason != "transactional_disabled" {
		t.Fatalf("expected transactional_enabled=false to disable transactional: %+v", txConfig.Notifications.TransactionalStatus())
	}

	// Invalid public_base_url fails startup without echoing the URL or secret.
	var badBase ConfigData
	badBaseRaw := `{"notifications":{"smtp":{"enabled":true,"host":"smtp.example.com","port":587,"from":"alerts@example.com","password":"SENTINEL_TX_PASSWORD"},"public_base_url":"https://user:SENTINEL_BASE_PASSWORD@portal.example.com/?token=SENTINEL_TX"}}`
	if err := json.Unmarshal([]byte(badBaseRaw), &badBase); err != nil {
		t.Fatal(err)
	}
	err = loadNotificationsConfig(&Config{}, &badBase)
	if err == nil {
		t.Fatal("invalid public_base_url must fail startup")
	}
	for _, bad := range []string{"SENTINEL_TX_PASSWORD", "SENTINEL_BASE_PASSWORD", "SENTINEL_TX", "portal.example.com"} {
		if strings.Contains(err.Error(), bad) {
			t.Fatalf("startup error leaked %q: %v", bad, err)
		}
	}
}
