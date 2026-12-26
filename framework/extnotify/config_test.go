package extnotify

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/pin-gou/celer-route/core/schemas"
	"github.com/pin-gou/celer-route/framework/configstore/tables"
)

func TestConfigDefaultsDisabledAndValidation(t *testing.T) {
	var nilCfg *Config
	norm := nilCfg.Normalize()
	if norm.Enabled() || norm.SMTPEnabled() || norm.SlackEnabled() {
		t.Fatal("nil config must be all disabled")
	}
	if norm.Delivery.MaxAttempts != 3 || norm.Delivery.AttemptTimeoutSeconds != 10 {
		t.Fatalf("unexpected delivery defaults: %+v", norm.Delivery)
	}
	if err := norm.Validate(); err != nil {
		t.Fatalf("disabled config should validate: %v", err)
	}
	// Disabled channels may leave every field empty.
	emptyDisabled := &Config{SMTP: &SMTPConfig{Enabled: false}, Slack: &SlackConfig{Enabled: false}}
	if err := emptyDisabled.Normalize().Validate(); err != nil {
		t.Fatalf("disabled channels with empty fields must be allowed: %v", err)
	}

	// Enabled SMTP requires host/port/from and validates email/TLS mode.
	badSMTP := []*SMTPConfig{
		{Enabled: true, Port: 587, From: "a@example.com"},
		{Enabled: true, Host: "smtp.example.com", From: "a@example.com"},
		{Enabled: true, Host: "smtp.example.com", Port: 70000, From: "a@example.com"},
		{Enabled: true, Host: "smtp.example.com", Port: 587, From: "not-an-email"},
		{Enabled: true, Host: "smtp.example.com", Port: 587, From: "a@example.com", ReplyTo: "bad"},
		{Enabled: true, Host: "smtp.example.com", Port: 587, From: "a@example.com", TLSMode: "none"},
		{Enabled: true, Host: "127.0.0.1", Port: 587, From: "a@example.com"},
		{Enabled: true, Host: "169.254.169.254", Port: 587, From: "a@example.com"},
		{Enabled: true, Host: "localhost", Port: 587, From: "a@example.com"},
		{Enabled: true, Host: "smtp.example.com", Port: 587, From: "a@example.com", AdminRecipients: []string{"bad"}},
		{Enabled: true, Host: "smtp.example.com", Port: 587, From: "a@example.com", Username: "u", Password: schemas.NewSecretVar("")},
	}
	for i, cfg := range badSMTP {
		if err := (&Config{SMTP: cfg}).Normalize().Validate(); err == nil {
			t.Fatalf("bad SMTP case %d should fail validation: %+v", i, cfg)
		}
	}

	// Enabled Slack requires https public webhook URL.
	badSlack := []string{
		"",
		"http://hooks.slack.com/services/T/B/X",
		"https://",
		"https://hooks.slack.com/",
		"https://user:pass@hooks.slack.com/services/T/B/X",
		"https://127.0.0.1/services/T/B/X",
		"https://[::1]/services/T/B/X",
		"https://10.0.0.1/services/T/B/X",
		"https://100.64.1.2/services/T/B/X",
		"https://169.254.169.254/latest/meta-data",
		"https://localhost/hook",
		"https://metadata.google.internal/computeMetadata/v1",
	}
	for _, raw := range badSlack {
		cfg := &Config{Slack: &SlackConfig{Enabled: true, WebhookURL: schemas.NewSecretVar(raw)}}
		if err := cfg.Normalize().Validate(); err == nil {
			t.Fatalf("bad Slack URL should fail validation: %q", raw)
		}
	}
	good := &Config{
		SMTP: &SMTPConfig{
			Enabled: true, Host: "smtp.example.com", Port: 587, From: "alerts@example.com",
			ReplyTo: "ops@example.com", Username: "user", Password: schemas.NewSecretVar("secret"),
			AdminRecipients: []string{"Admin@Example.com", "admin@example.com"},
		},
		Slack: &SlackConfig{Enabled: true, WebhookURL: schemas.NewSecretVar("https://hooks.slack.com/services/T/B/X"), Channel: "#alerts"},
	}
	if err := good.Normalize().Validate(); err != nil {
		t.Fatalf("valid config rejected: %v", err)
	}
	if good.SMTP.TLSMode != SMTPTLSModeStartTLS {
		t.Fatalf("default tls mode should be starttls, got %q", good.SMTP.TLSMode)
	}
}

func TestSecretVarEnvAndVaultReferencesAndStatusRedaction(t *testing.T) {
	t.Setenv("EXTNOTIFY_TEST_SMTP_PASSWORD", "SENTINEL_SMTP_PASSWORD")
	t.Setenv("EXTNOTIFY_TEST_SLACK_URL", "https://hooks.slack.com/services/T000/B000/SENTINEL_SLACK_TOKEN")
	cfg := (&Config{
		SMTP: &SMTPConfig{
			Enabled: true, Host: "smtp.example.com", Port: 587, From: "alerts@example.com",
			Username: "bot", Password: schemas.NewSecretVar("env.EXTNOTIFY_TEST_SMTP_PASSWORD"),
			AdminRecipients: []string{"admin@example.com"},
		},
		Slack: &SlackConfig{
			Enabled: true, WebhookURL: schemas.NewSecretVar("env.EXTNOTIFY_TEST_SLACK_URL"),
		},
	}).Normalize()
	if err := cfg.Validate(); err != nil {
		t.Fatalf("env-referenced secrets should validate: %v", err)
	}
	svc := NewService(newFakeStore(), cfg, nil)
	status := svc.Status(context.Background())
	smtp := status.Channels[ChannelSMTP]
	slack := status.Channels[ChannelSlack]
	if smtp.Status != "enabled" || !smtp.Configured || smtp.CredentialSource != "env" {
		t.Fatalf("unexpected smtp status: %+v", smtp)
	}
	if slack.Status != "enabled" || !slack.Configured || slack.CredentialSource != "env" {
		t.Fatalf("unexpected slack status: %+v", slack)
	}
	if status.ConfigEditable || !status.DefaultDisabled || status.ConfigSource != "config.json" {
		t.Fatalf("unexpected status metadata: %+v", status)
	}
	// Status struct must not carry the secret values or env variable names.
	joined := strings.ToLower(strings.Join([]string{
		smtp.CredentialSource, slack.CredentialSource, smtp.TLSMode,
	}, " "))
	for _, sentinel := range []string{"sentinel_smtp_password", "sentinel_slack_token", "extnotify_test"} {
		if strings.Contains(joined, sentinel) {
			t.Fatalf("status leaked %q: %s", sentinel, joined)
		}
	}

	// Vault reference type is reported as source=vault without exposing path.
	// SecretVar with vault type can be constructed via JSON unmarshal (no vault lookup needed for source).
	var v schemas.SecretVar
	if err := v.UnmarshalJSON([]byte(`{"type":"vault","ref":"vault.secret/data/smtp"}`)); err == nil {
		if got := CredentialSource(&v); got != "vault" {
			t.Fatalf("vault secret source = %q, want vault", got)
		}
	}

	// Disabled default views.
	disabled := NewService(newFakeStore(), nil, nil).Status(context.Background())
	for _, ch := range []string{ChannelSMTP, ChannelSlack} {
		st := disabled.Channels[ch]
		if st.Enabled || st.Configured || st.Status != "disabled" || st.CredentialSource != "" {
			t.Fatalf("default status for %s must be disabled: %+v", ch, st)
		}
	}
}

func TestTemplateSanitizationHeaderInjectionAndLinks(t *testing.T) {
	input := AlertEventInput{
		EventID:     "evt-1",
		EventType:   "alert.budget_threshold",
		RuleName:    "Team budget\r\nBcc: evil@example.com password=SENTINEL_PW sk-SENTINELKEY123",
		ScopeType:   "team",
		ScopeID:     "team-a",
		Severity:    "critical",
		Metric:      "budget_usage_percent",
		MetricValue: 95,
		Threshold:   90,
	}
	subject, body := RenderAlertEmail(input, "Evil Team\r\nX-Injected: 1")
	if strings.ContainsAny(subject, "\r\n") {
		t.Fatalf("subject must be single-line: %q", subject)
	}
	if strings.Contains(strings.ToLower(subject+body), "sentinel") {
		t.Fatalf("secret-looking rule name leaked: subject=%q body=%q", subject, body)
	}
	if strings.Contains(body, "\r") || strings.Contains(body, "\nX-Injected:") {
		t.Fatalf("team name newline injection not neutralized: %q", body)
	}
	if !strings.Contains(body, "/member/teams/team-a") {
		t.Fatalf("expected internal team link in body: %q", body)
	}
	slackText := RenderAlertSlack(input, "Team A")
	if strings.Contains(slackText, "\r") || strings.Contains(strings.ToLower(slackText), "sentinel") {
		t.Fatalf("slack text leaked/injected: %q", slackText)
	}

	// Unsafe links are rejected and replaced by an internal default.
	for _, bad := range []string{
		"https://evil.example/x",
		"/member/teams/team?token=SENTINEL",
		"/member/teams/team#frag",
		"javascript:alert(1)",
		"//evil.example/x",
		"/x\nY",
	} {
		if IsSafeInternalLink(bad) {
			t.Fatalf("expected unsafe link rejected: %q", bad)
		}
	}
	for _, ok := range []string{"/workspace/alerting", "/workspace/alerting/events/evt-1", "/member/teams/team-a"} {
		if !IsSafeInternalLink(ok) {
			t.Fatalf("expected safe link accepted: %q", ok)
		}
	}
}

func TestSanitizeUserTextStripsControlCharsAndSecretAssignments(t *testing.T) {
	cases := map[string]string{
		"hello\r\nworld":              "hello world",
		"a\t\tb   c":                  "a b c",
		"api_key=SENTINEL":            "[redacted]",
		"token: SENTINEL":             "[redacted]",
		"prefix sk-SENTINELKEY123 ok": "[redacted]",
	}
	for in, want := range cases {
		if got := SanitizeUserText(in, 200); got != want {
			t.Fatalf("SanitizeUserText(%q) = %q, want %q", in, got, want)
		}
	}
	// Long text truncates on a UTF-8 boundary.
	long := strings.Repeat("界", 100)
	got := SanitizeUserText(long, 10)
	if len(got) > 10 || !strings.HasPrefix(long, got) {
		t.Fatalf("truncation broke UTF-8 boundary: %q (len %d)", got, len(got))
	}
}

func TestAlertEventInputSilenceAndDisabledStatusEnum(t *testing.T) {
	now := time.Now().UTC()
	until := now.Add(time.Hour)
	in := AlertEventInput{SilencedUntil: &until}
	if !in.IsSilenced(now) {
		t.Fatal("active silence must suppress")
	}
	past := now.Add(-time.Hour)
	in.SilencedUntil = &past
	if in.IsSilenced(now) {
		t.Fatal("expired silence must not suppress")
	}
	for _, ch := range []string{ChannelSMTP, ChannelSlack} {
		if !tables.IsValidExternalNotificationChannel(ch) {
			t.Fatalf("channel %s must be valid", ch)
		}
	}
}
