package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"sort"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pin-gou/celer-route/core/schemas"
	"github.com/pin-gou/celer-route/framework/configstore"
	"github.com/pin-gou/celer-route/framework/configstore/tables"
	"github.com/pin-gou/celer-route/framework/extnotify"
	"github.com/pin-gou/celer-route/transports/celer-route-http/lib"
	"github.com/valyala/fasthttp"
)

func channelsTestCtx(method, uri, body string) *fasthttp.RequestCtx {
	var req fasthttp.Request
	req.Header.SetMethod(method)
	req.SetRequestURI(uri)
	if body != "" {
		req.SetBodyString(body)
		req.Header.SetContentType("application/json")
	}
	ctx := &fasthttp.RequestCtx{}
	ctx.Init(&req, &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 12345}, nil)
	ctx.SetUserValue(schemas.IsLocalAdminContextKey, true)
	return ctx
}

func decodeChannelsJSON(t *testing.T, ctx *fasthttp.RequestCtx) map[string]any {
	t.Helper()
	var out map[string]any
	if err := json.Unmarshal(ctx.Response.Body(), &out); err != nil {
		t.Fatalf("decode response %s: %v", ctx.Response.Body(), err)
	}
	return out
}

type channelRoundTripper func(*http.Request) (*http.Response, error)

func (f channelRoundTripper) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestNotificationChannelsDefaultDisabledStatusTestAndDeliveries(t *testing.T) {
	store, _ := seedTeamWorkspaceFixture(t)
	rec := &auditRecordingLogger{}
	prevLogger := logger
	SetLogger(rec)
	t.Cleanup(func() { SetLogger(prevLogger) })

	var dialCalls int32
	svc := extnotify.NewService(store, nil, rec)
	svc.SetSMTPTransport(func(context.Context, string, string) (net.Conn, error) {
		atomic.AddInt32(&dialCalls, 1)
		return nil, errors.New("should not dial")
	}, nil)
	h := NewNotificationChannelsHandler(store, svc)

	// Default disabled status.
	ctx := channelsTestCtx(fasthttp.MethodGet, "/api/notifications/channels/status", "")
	h.channelsStatus(ctx)
	if ctx.Response.StatusCode() != fasthttp.StatusOK {
		t.Fatalf("status: want 200 got %d body=%s", ctx.Response.StatusCode(), ctx.Response.Body())
	}
	resp := decodeChannelsJSON(t, ctx)
	if resp["config_editable"] != false || resp["default_disabled"] != true || resp["config_source"] != "config.json" {
		t.Fatalf("unexpected status metadata: %s", ctx.Response.Body())
	}
	channels := resp["channels"].(map[string]any)
	for _, ch := range []string{"smtp", "slack"} {
		c := channels[ch].(map[string]any)
		if c["enabled"] != false || c["configured"] != false || c["status"] != "disabled" {
			t.Fatalf("channel %s must default disabled: %v", ch, c)
		}
	}
	rawStatus := strings.ToLower(string(ctx.Response.Body()))
	for _, bad := range []string{"password", "webhook_url", "sentinel"} {
		if strings.Contains(rawStatus, bad) {
			t.Fatalf("status leaked %q: %s", bad, ctx.Response.Body())
		}
	}

	// Test send on disabled channel: explicit disabled, no network, audit row.
	ctx = channelsTestCtx(fasthttp.MethodPost, "/api/notifications/channels/test", `{"channel":"smtp"}`)
	h.testChannel(ctx)
	if ctx.Response.StatusCode() != fasthttp.StatusOK {
		t.Fatalf("test smtp: want 200 got %d body=%s", ctx.Response.StatusCode(), ctx.Response.Body())
	}
	if atomic.LoadInt32(&dialCalls) != 0 {
		t.Fatalf("disabled channel must not dial SMTP")
	}
	res := decodeChannelsJSON(t, ctx)
	if res["status"] != "disabled" || res["ok"] != false || !strings.Contains(fmt.Sprint(res["error"]), "disabled") {
		t.Fatalf("expected explicit disabled result: %s", ctx.Response.Body())
	}
	auditRows, _, err := store.ListAuditLogs(context.Background(), configstore.AuditLogQueryParams{Action: "notification_channel.test"})
	if err != nil {
		t.Fatal(err)
	}
	if len(auditRows) != 1 || auditRows[0].TargetID == nil || *auditRows[0].TargetID != "smtp" {
		t.Fatalf("expected 1 test audit row, got %+v", auditRows)
	}

	// Invalid channel -> 400.
	ctx = channelsTestCtx(fasthttp.MethodPost, "/api/notifications/channels/test", `{"channel":"pager"}`)
	h.testChannel(ctx)
	if ctx.Response.StatusCode() != fasthttp.StatusBadRequest {
		t.Fatalf("invalid channel: want 400 got %d", ctx.Response.StatusCode())
	}

	// Seed a delivery row with a secret-looking error to verify list sanitization.
	if err := store.CreateExternalNotificationDelivery(context.Background(), &tables.TableExternalNotificationDelivery{
		Channel: tables.ExternalNotificationChannelSlack, EventType: "test", Recipient: "slack",
		Status: tables.ExternalNotificationStatusFailed, Attempts: 2,
		LastError: "Post https://hooks.slack.com/services/T/B/SENTINEL_SLACK_TOKEN failed password=SENTINEL_PW sk-SENTINELKEY123",
	}); err != nil {
		t.Fatal(err)
	}
	ctx = channelsTestCtx(fasthttp.MethodGet, "/api/notifications/deliveries?channel=slack&status=failed", "")
	h.listDeliveries(ctx)
	if ctx.Response.StatusCode() != fasthttp.StatusOK {
		t.Fatalf("deliveries: want 200 got %d body=%s", ctx.Response.StatusCode(), ctx.Response.Body())
	}
	resp = decodeChannelsJSON(t, ctx)
	if resp["total"].(float64) != 1 {
		t.Fatalf("expected 1 filtered delivery: %s", ctx.Response.Body())
	}
	item := resp["deliveries"].([]any)[0].(map[string]any)
	if strings.Contains(strings.ToLower(string(ctx.Response.Body())), "sentinel") {
		t.Fatalf("deliveries leaked secret sentinel: %s", ctx.Response.Body())
	}
	if _, hasBody := item["body"]; hasBody {
		t.Fatalf("delivery list must not expose rendered body: %v", item)
	}
	if item["attempts"].(float64) != 2 || item["last_error"] == "" {
		t.Fatalf("unexpected delivery item: %+v", item)
	}

	// Invalid filters -> 400.
	ctx = channelsTestCtx(fasthttp.MethodGet, "/api/notifications/deliveries?channel=pager", "")
	h.listDeliveries(ctx)
	if ctx.Response.StatusCode() != fasthttp.StatusBadRequest {
		t.Fatalf("invalid channel filter: want 400 got %d", ctx.Response.StatusCode())
	}
	ctx = channelsTestCtx(fasthttp.MethodGet, "/api/notifications/deliveries?status=unknown", "")
	h.listDeliveries(ctx)
	if ctx.Response.StatusCode() != fasthttp.StatusBadRequest {
		t.Fatalf("invalid status filter: want 400 got %d", ctx.Response.StatusCode())
	}

	// No credential in logs/audit responses.
	joined := strings.ToLower(strings.Join(rec.infos, "\n") + "\n" + string(ctx.Response.Body()))
	for _, bad := range []string{"sentinel_slack_token", "sentinel_pw", "sentinelkey123"} {
		if strings.Contains(joined, bad) {
			t.Fatalf("log leaked %q: %s", bad, joined)
		}
	}
}

func TestNotificationChannelsTestSendFailureSanitizedAndAuditClean(t *testing.T) {
	store, _ := seedTeamWorkspaceFixture(t)
	rec := &auditRecordingLogger{}
	prevLogger := logger
	SetLogger(rec)
	t.Cleanup(func() { SetLogger(prevLogger) })

	cfg := (&extnotify.Config{
		SMTP: &extnotify.SMTPConfig{
			Enabled: true, Host: "smtp.example.com", Port: 587,
			Username: "bot", Password: schemas.NewSecretVar("SENTINEL_SMTP_PASSWORD"),
			From: "alerts@example.com", AdminRecipients: []string{"admin@example.com"},
		},
	}).Normalize()
	svc := extnotify.NewService(store, cfg, rec)
	svc.SetSMTPTransport(func(context.Context, string, string) (net.Conn, error) {
		return nil, errors.New("dial failed password=SENTINEL_SMTP_PASSWORD")
	}, nil)
	h := NewNotificationChannelsHandler(store, svc)

	// Status shows enabled + configured + credential source=config without secret.
	ctx := channelsTestCtx(fasthttp.MethodGet, "/api/notifications/channels/status", "")
	h.channelsStatus(ctx)
	if strings.Contains(string(ctx.Response.Body()), "SENTINEL_SMTP_PASSWORD") {
		t.Fatalf("status leaked password: %s", ctx.Response.Body())
	}
	resp := decodeChannelsJSON(t, ctx)
	smtp := resp["channels"].(map[string]any)["smtp"].(map[string]any)
	if smtp["enabled"] != true || smtp["configured"] != true || smtp["status"] != "enabled" || smtp["credential_source"] != "config" {
		t.Fatalf("unexpected enabled smtp status: %v", smtp)
	}

	// Real failing test send returns failed + sanitized error.
	ctx = channelsTestCtx(fasthttp.MethodPost, "/api/notifications/channels/test", `{"channel":"smtp"}`)
	h.testChannel(ctx)
	if ctx.Response.StatusCode() != fasthttp.StatusOK {
		t.Fatalf("test send: %d body=%s", ctx.Response.StatusCode(), ctx.Response.Body())
	}
	res := decodeChannelsJSON(t, ctx)
	if res["status"] != "failed" || res["ok"] != false || res["error"] == "" {
		t.Fatalf("expected real failure result: %s", ctx.Response.Body())
	}
	if strings.Contains(strings.ToLower(string(ctx.Response.Body())), "sentinel") {
		t.Fatalf("test send leaked secret: %s", ctx.Response.Body())
	}

	// Audit row + process log carry no credentials.
	auditRows, _, err := store.ListAuditLogs(context.Background(), configstore.AuditLogQueryParams{Action: "notification_channel.test"})
	if err != nil || len(auditRows) != 1 {
		t.Fatalf("expected audit row: rows=%d err=%v", len(auditRows), err)
	}
	auditText := ""
	if auditRows[0].AfterJSON != nil {
		auditText = *auditRows[0].AfterJSON
	}
	if strings.Contains(strings.ToLower(auditText+auditRows[0].Summary), "sentinel") {
		t.Fatalf("audit leaked secret: %+v", auditRows[0])
	}
	lines := strings.ToLower(strings.Join(rec.infos, "\n") + strings.Join(rec.warns, "\n"))
	if strings.Contains(lines, "sentinel") {
		t.Fatalf("process log leaked secret: %s", lines)
	}

	// Delivery history row failed and sanitized; status last_delivery works.
	rows, _, err := store.ListExternalNotificationDeliveries(context.Background(), configstore.ExternalNotificationDeliveriesQueryParams{Channel: "smtp"})
	if err != nil || len(rows) != 1 || rows[0].Status != tables.ExternalNotificationStatusFailed {
		t.Fatalf("expected failed delivery row: %+v err=%v", rows, err)
	}
	if strings.Contains(strings.ToLower(rows[0].LastError), "sentinel") {
		t.Fatalf("stored delivery error leaked: %q", rows[0].LastError)
	}
	ctx = channelsTestCtx(fasthttp.MethodGet, "/api/notifications/channels/status", "")
	h.channelsStatus(ctx)
	if strings.Contains(strings.ToLower(string(ctx.Response.Body())), "sentinel") {
		t.Fatalf("status last_delivery leaked: %s", ctx.Response.Body())
	}
}

func TestNotificationChannelsSlackTestSendSuccessAndFailure(t *testing.T) {
	store, _ := seedTeamWorkspaceFixture(t)
	var gotReq *http.Request
	cfg := (&extnotify.Config{Slack: &extnotify.SlackConfig{
		Enabled: true, WebhookURL: schemas.NewSecretVar("https://hooks.slack.com/services/T/B/SENTINEL_TOKEN"),
	}}).Normalize()
	svc := extnotify.NewService(store, cfg, nil)
	svc.SetSlackHTTPClient(&http.Client{Transport: channelRoundTripper(func(r *http.Request) (*http.Response, error) {
		gotReq = r
		body, _ := io.ReadAll(r.Body)
		if !strings.Contains(string(body), "test notification") {
			return nil, errors.New("unexpected body")
		}
		return &http.Response{StatusCode: 200, Body: http.NoBody, Header: make(http.Header)}, nil
	})})
	h := NewNotificationChannelsHandler(store, svc)
	ctx := channelsTestCtx(fasthttp.MethodPost, "/api/notifications/channels/test", `{"channel":"slack"}`)
	h.testChannel(ctx)
	res := decodeChannelsJSON(t, ctx)
	if res["status"] != "sent" || res["ok"] != true {
		t.Fatalf("expected slack test success: %s", ctx.Response.Body())
	}
	if gotReq == nil || gotReq.URL.Host != "hooks.slack.com" {
		t.Fatalf("expected real HTTP request to webhook host")
	}

	// Failure: 500 -> failed with sanitized error and no URL/token.
	svc.SetSlackHTTPClient(&http.Client{Transport: channelRoundTripper(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 500, Body: http.NoBody, Header: make(http.Header)}, nil
	})})
	ctx = channelsTestCtx(fasthttp.MethodPost, "/api/notifications/channels/test", `{"channel":"slack"}`)
	h.testChannel(ctx)
	res = decodeChannelsJSON(t, ctx)
	if res["status"] != "failed" || res["ok"] != false {
		t.Fatalf("expected slack test failure: %s", ctx.Response.Body())
	}
	if strings.Contains(strings.ToLower(string(ctx.Response.Body())), "sentinel_token") ||
		strings.Contains(strings.ToLower(string(ctx.Response.Body())), "hooks.slack.com") {
		t.Fatalf("failure leaked URL/token: %s", ctx.Response.Body())
	}
}

func TestGetConfigNeverExposesNotificationChannelSecrets(t *testing.T) {
	store, _ := seedTeamWorkspaceFixture(t)
	cfg := (&extnotify.Config{
		SMTP: &extnotify.SMTPConfig{
			Enabled: true, Host: "smtp.example.com", Port: 587, From: "alerts@example.com",
			Username: "bot", Password: schemas.NewSecretVar("SENTINEL_SMTP_PASSWORD"),
		},
		Slack: &extnotify.SlackConfig{
			Enabled: true, WebhookURL: schemas.NewSecretVar("https://hooks.slack.com/services/T/B/SENTINEL_SLACK_TOKEN"),
		},
	}).Normalize()
	config := &lib.Config{
		ClientConfig:  &configstore.ClientConfig{},
		ConfigStore:   store,
		Notifications: cfg,
	}
	h := NewConfigHandler(storageEncryptionStubConfigManager{}, config)
	status, _, body := runGetConfigForTest(t, h, false)
	if status != fasthttp.StatusOK {
		t.Fatalf("GET /api/config: want 200 got %d body=%s", status, body)
	}
	lower := strings.ToLower(body)
	for _, bad := range []string{"sentinel_smtp_password", "sentinel_slack_token", "webhook_url", "smtp_password"} {
		if strings.Contains(lower, bad) {
			t.Fatalf("GET /api/config leaked %q: %s", bad, body)
		}
	}
}

func TestAlertExternalDeliveryFanoutAndEventEnrichmentIntegration(t *testing.T) {
	store, _ := seedTeamWorkspaceFixture(t)
	ctx := context.Background()
	// Disabled config: zero rows/no side effects.
	disabled := extnotify.NewService(store, nil, nil)
	disabled.FanoutAlert(ctx, extnotify.AlertEventInput{
		EventID: "evt-disabled", EventType: "alert.budget_threshold", RuleName: "rule", ScopeType: "team", ScopeID: "team-a",
	})
	rows, _, err := store.ListExternalNotificationDeliveries(ctx, configstore.ExternalNotificationDeliveriesQueryParams{})
	if err != nil || len(rows) != 0 {
		t.Fatalf("disabled fanout must create no rows: rows=%d err=%v", len(rows), err)
	}

	cfg := (&extnotify.Config{SMTP: &extnotify.SMTPConfig{
		Enabled: true, Host: "smtp.example.com", Port: 587, From: "alerts@example.com",
		Password:        schemas.NewSecretVar("SENTINEL_SMTP_PASSWORD"),
		AdminRecipients: []string{"admin@example.com"},
	}}).Normalize()
	svc := extnotify.NewService(store, cfg, nil)
	now := time.Now().UTC()
	svc.FanoutAlert(ctx, extnotify.AlertEventInput{
		EventID: "evt-team-alert", EventType: "alert.budget_threshold", RuleName: "Team budget",
		ScopeType: "team", ScopeID: "team-a", Severity: "critical",
		Metric: "budget_usage_percent", MetricValue: 95, Threshold: 90, TriggeredAt: now,
	})
	rows, _, err = store.ListExternalNotificationDeliveries(ctx, configstore.ExternalNotificationDeliveriesQueryParams{Channel: "smtp"})
	if err != nil {
		t.Fatal(err)
	}
	var recipients []string
	for _, r := range rows {
		recipients = append(recipients, r.Recipient)
		if strings.Contains(r.Body+r.LastError, "SENTINEL") {
			t.Fatalf("delivery content leaked secret sentinel")
		}
	}
	// admin@example.com (config + u-admin dedup) + owner@example.com (active owner); member excluded.
	sort.Strings(recipients)
	if strings.Join(recipients, ",") != "admin@example.com,owner@example.com" {
		t.Fatalf("unexpected fanout recipients: %v", recipients)
	}

	// Alert event detail enrichment includes external deliveries.
	ev := &tables.TableAlertEvent{
		ID: "evt-team-alert", RuleID: "rule-1", ScopeType: tables.AlertScopeTeam, ScopeID: "team-a",
		Event: "alert.budget_threshold", Severity: tables.AlertSeverityCritical,
		MetricValue: 95, Threshold: 90, DeliveryStatus: tables.AlertEventDeliveryStatusDelivered,
		TriggeredAt: now, CreatedAt: now,
	}
	if err := store.CreateAlertEvent(ctx, ev); err != nil {
		t.Fatal(err)
	}
	gotEvent, err := store.GetAlertEventByID(ctx, "evt-team-alert")
	if err != nil || gotEvent == nil {
		t.Fatalf("load event: %v", err)
	}
	if len(gotEvent.ExternalDeliveries) != 2 {
		t.Fatalf("expected 2 enriched external deliveries, got %d", len(gotEvent.ExternalDeliveries))
	}
	for _, d := range gotEvent.ExternalDeliveries {
		if d.Channel != "smtp" || d.Status != tables.ExternalNotificationStatusQueued {
			t.Fatalf("unexpected enriched delivery: %+v", d)
		}
	}
}
