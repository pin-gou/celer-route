package lib

import (
	"encoding/json"
	"testing"
)

func TestAuditRetentionConfigDefaultsDisabledAndValidates(t *testing.T) {
	// Absent audit section => retention 0 (disabled, keep everything).
	cfg := &Config{}
	if err := loadAuditConfig(cfg, &ConfigData{}); err != nil {
		t.Fatalf("absent audit config should not fail: %v", err)
	}
	if cfg.Audit == nil {
		t.Fatal("expected normalized audit config")
	}
	if cfg.AuditRetentionDays() != 0 {
		t.Fatalf("default audit retention should be 0, got %d", cfg.AuditRetentionDays())
	}
	if cfg.NotificationRetentionDays() != 0 {
		t.Fatalf("default notification retention should be 0, got %d", cfg.NotificationRetentionDays())
	}

	// Parse config.json shape with explicit retention.
	var cd ConfigData
	raw := `{"audit":{"retention_days":30},"notifications":{"retention_days":14}}`
	if err := json.Unmarshal([]byte(raw), &cd); err != nil {
		t.Fatalf("unmarshal config data: %v", err)
	}
	if err := loadAuditConfig(cfg, &cd); err != nil {
		t.Fatalf("valid audit config rejected: %v", err)
	}
	if cfg.AuditRetentionDays() != 30 {
		t.Fatalf("audit retention = %d, want 30", cfg.AuditRetentionDays())
	}
	if err := loadNotificationsConfig(cfg, &cd); err != nil {
		t.Fatalf("valid notifications retention rejected: %v", err)
	}
	if cfg.NotificationRetentionDays() != 14 {
		t.Fatalf("notification retention = %d, want 14", cfg.NotificationRetentionDays())
	}
	// Negative retention is rejected at startup.
	var bad ConfigData
	if err := json.Unmarshal([]byte(`{"audit":{"retention_days":-1}}`), &bad); err != nil {
		t.Fatal(err)
	}
	if err := loadAuditConfig(&Config{}, &bad); err == nil {
		t.Fatal("negative audit retention_days must fail")
	}
	var badNotif ConfigData
	if err := json.Unmarshal([]byte(`{"notifications":{"retention_days":-2}}`), &badNotif); err != nil {
		t.Fatal(err)
	}
	if err := loadNotificationsConfig(&Config{}, &badNotif); err == nil {
		t.Fatal("negative notifications retention_days must fail")
	}
}
