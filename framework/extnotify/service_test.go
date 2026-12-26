package extnotify

import (
	"context"
	"errors"
	"net"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pin-gou/celer-route/core/schemas"
	"github.com/pin-gou/celer-route/framework/configstore/tables"
)

func smtpEnabledConfig(adminRecipients ...string) *Config {
	return (&Config{
		SMTP: &SMTPConfig{
			Enabled: true, Host: "smtp.example.com", Port: 2525,
			Username: "bot", Password: schemas.NewSecretVar("SENTINEL_SMTP_PASSWORD"),
			From: "alerts@example.com", TLSMode: SMTPTLSModeStartTLS,
			AdminRecipients: adminRecipients,
		},
		Delivery: &DeliveryConfig{
			MaxAttempts: 2, RetryBackoffInitialSeconds: 30, RetryBackoffMaxSeconds: 120, AttemptTimeoutSeconds: 5,
		},
	}).Normalize()
}

func slackEnabledConfig() *Config {
	return (&Config{
		Slack: &SlackConfig{
			Enabled:    true,
			WebhookURL: schemas.NewSecretVar("https://hooks.slack.com/services/T/B/SENTINEL_SLACK_TOKEN"),
			Channel:    "#alerts",
		},
		Delivery: &DeliveryConfig{
			MaxAttempts: 2, RetryBackoffInitialSeconds: 30, RetryBackoffMaxSeconds: 120, AttemptTimeoutSeconds: 5,
		},
	}).Normalize()
}

func TestFanoutAlertDefaultDisabledZeroSideEffects(t *testing.T) {
	store := newFakeStore()
	enq := &fakeEnqueuer{}
	svc := NewService(store, nil, nil)
	svc.SetEnqueuer(enq)
	svc.FanoutAlert(context.Background(), AlertEventInput{
		EventID: "evt-1", EventType: "alert.budget_threshold", RuleName: "rule", ScopeType: "team", ScopeID: "team-a",
	})
	if len(store.snapshotRows()) != 0 {
		t.Fatalf("disabled channels must create no delivery rows, got %d", len(store.snapshotRows()))
	}
	if enq.calls != 0 {
		t.Fatalf("disabled channels must not enqueue jobs, got %d", enq.calls)
	}
	if store.createCalls != 0 {
		t.Fatalf("disabled channels must not touch delivery store, got %d calls", store.createCalls)
	}
}

func TestFanoutAlertRecipientsDedupeActiveOnlyAndNoSecrets(t *testing.T) {
	store := newFakeStore()
	store.teams["team-a"] = &tables.TableTeam{ID: "team-a", Name: "Team A"}
	store.users = map[string]*tables.TableUser{
		"u-owner":    {ID: "u-owner", Email: "owner@example.com", Status: tables.UserStatusActive},
		"u-admin":    {ID: "u-admin", Email: "admin@example.com", Status: tables.UserStatusActive},
		"u-shared":   {ID: "u-shared", Email: "shared@example.com", Status: tables.UserStatusActive},
		"u-member":   {ID: "u-member", Email: "member@example.com", Status: tables.UserStatusActive},
		"u-removed":  {ID: "u-removed", Email: "removed@example.com", Status: tables.UserStatusActive},
		"u-disabled": {ID: "u-disabled", Email: "disabled@example.com", Status: tables.UserStatusDisabled},
		"u-pending":  {ID: "u-pending", Email: "pending@example.com", Status: tables.UserStatusPending},
	}
	store.teamMembers["team-a"] = []tables.TableTeamMember{
		{TeamID: "team-a", UserID: "u-owner", RoleInTeam: tables.TeamMemberRoleOwner, Status: tables.TeamMemberStatusActive},
		{TeamID: "team-a", UserID: "u-admin", RoleInTeam: tables.TeamMemberRoleAdmin, Status: tables.TeamMemberStatusActive},
		{TeamID: "team-a", UserID: "u-shared", RoleInTeam: tables.TeamMemberRoleOwner, Status: tables.TeamMemberStatusActive},
		{TeamID: "team-a", UserID: "u-member", RoleInTeam: tables.TeamMemberRoleMember, Status: tables.TeamMemberStatusActive},
		{TeamID: "team-a", UserID: "u-removed", RoleInTeam: tables.TeamMemberRoleOwner, Status: tables.TeamMemberStatusRemoved},
		{TeamID: "team-a", UserID: "u-disabled", RoleInTeam: tables.TeamMemberRoleOwner, Status: tables.TeamMemberStatusActive},
		{TeamID: "team-a", UserID: "u-pending", RoleInTeam: tables.TeamMemberRoleAdmin, Status: tables.TeamMemberStatusActive},
	}
	cfg := smtpEnabledConfig("admin@example.com", "shared@example.com")
	cfg.Slack = slackEnabledConfig().Slack
	svc := NewService(store, cfg, nil)
	enq := &fakeEnqueuer{}
	svc.SetEnqueuer(enq)
	now := time.Now().UTC()
	svc.SetNow(func() time.Time { return now })
	svc.FanoutAlert(context.Background(), AlertEventInput{
		EventID: "evt-1", EventType: "alert.budget_threshold", RuleName: "Budget alert",
		ScopeType: "team", ScopeID: "team-a", Severity: "critical",
		Metric: "budget_usage_percent", MetricValue: 95, Threshold: 90, TriggeredAt: now,
	})
	rows := store.snapshotRows()
	var smtpRecipients []string
	var slackRows []tables.TableExternalNotificationDelivery
	for _, row := range rows {
		switch row.Channel {
		case ChannelSMTP:
			smtpRecipients = append(smtpRecipients, row.Recipient)
			if row.EventID == nil || *row.EventID != "evt-1" {
				t.Fatalf("missing event id on row: %+v", row)
			}
			if row.Status != tables.ExternalNotificationStatusQueued {
				t.Fatalf("expected queued row, got %+v", row)
			}
			if strings.Contains(row.Body+row.Subject, "SENTINEL") {
				t.Fatalf("delivery content leaked secret sentinel: %q", row.Body)
			}
			if row.Link == nil || *row.Link != "/member/teams/team-a" {
				t.Fatalf("unexpected internal link: %+v", row.Link)
			}
			if !strings.Contains(row.Body, "Team A") {
				t.Fatalf("expected team name in email body: %q", row.Body)
			}
		case ChannelSlack:
			slackRows = append(slackRows, row)
		}
	}
	wantRecipients := "admin@example.com,owner@example.com,shared@example.com"
	if strings.Join(smtpRecipients, ",") != wantRecipients {
		t.Fatalf("smtp recipients = %v, want %s", smtpRecipients, wantRecipients)
	}
	if len(slackRows) != 1 || slackRows[0].Recipient != "#alerts" {
		t.Fatalf("expected one slack row for #alerts, got %+v", slackRows)
	}
	if strings.Contains(slackRows[0].Body, "SENTINEL") || strings.Contains(slackRows[0].Body, "hooks.slack.com") {
		t.Fatalf("slack body leaked credential/url: %q", slackRows[0].Body)
	}
	if enq.calls != 1 {
		t.Fatalf("expected one drain enqueue, got %d", enq.calls)
	}
}

func TestFanoutAlertSilencedSuppressesAllChannels(t *testing.T) {
	store := newFakeStore()
	cfg := smtpEnabledConfig("admin@example.com")
	cfg.Slack = slackEnabledConfig().Slack
	svc := NewService(store, cfg, nil)
	enq := &fakeEnqueuer{}
	svc.SetEnqueuer(enq)
	now := time.Now().UTC()
	svc.SetNow(func() time.Time { return now })
	until := now.Add(time.Hour)
	svc.FanoutAlert(context.Background(), AlertEventInput{
		EventID: "evt-silenced", EventType: "alert.budget_threshold", RuleName: "rule",
		ScopeType: "global", SilencedUntil: &until,
	})
	if len(store.snapshotRows()) != 0 || enq.calls != 0 {
		t.Fatalf("silenced alert must not create rows or enqueue: rows=%d enq=%d", len(store.snapshotRows()), enq.calls)
	}
}

func TestFanoutAlertOnlyEnabledChannelCreatesRows(t *testing.T) {
	store := newFakeStore()
	svc := NewService(store, slackEnabledConfig(), nil)
	enq := &fakeEnqueuer{}
	svc.SetEnqueuer(enq)
	svc.FanoutAlert(context.Background(), AlertEventInput{
		EventID: "evt-2", EventType: "alert.error_rate", RuleName: "rule", ScopeType: "global",
	})
	rows := store.snapshotRows()
	if len(rows) != 1 || rows[0].Channel != ChannelSlack {
		t.Fatalf("expected only a slack row, got %+v", rows)
	}
}

func TestProcessDueRetryBoundStateTransitionsAndDisabledNoNetwork(t *testing.T) {
	store := newFakeStore()
	var calls int32
	status := int32(500)
	client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		atomic.AddInt32(&calls, 1)
		s := int(atomic.LoadInt32(&status))
		return &http.Response{StatusCode: s, Body: http.NoBody, Header: make(http.Header), Request: r}, nil
	})}
	svc := NewService(store, slackEnabledConfig(), nil)
	svc.SetSlackHTTPClient(client)
	now := time.Now().UTC()
	svc.SetNow(func() time.Time { return now })
	svc.FanoutAlert(context.Background(), AlertEventInput{
		EventID: "evt-retry", EventType: "alert.budget_threshold", RuleName: "rule", ScopeType: "global",
	})
	if len(store.snapshotRows()) != 1 {
		t.Fatalf("expected 1 queued row")
	}

	// Attempt 1 fails retryable -> queued with next_retry_at and sanitized error.
	summary, err := svc.ProcessDue(context.Background(), 10)
	if err != nil {
		t.Fatal(err)
	}
	if summary.Retried != 1 {
		t.Fatalf("expected retried=1, got %+v", summary)
	}
	row := store.snapshotRows()[0]
	if row.Status != tables.ExternalNotificationStatusQueued || row.Attempts != 1 || row.NextRetryAt == nil {
		t.Fatalf("unexpected state after first failure: %+v", row)
	}
	if !row.NextRetryAt.After(now) {
		t.Fatalf("next_retry_at must be in the future: %+v", row.NextRetryAt)
	}
	if strings.Contains(row.LastError, "SENTINEL_SLACK_TOKEN") || strings.Contains(row.LastError, "hooks.slack.com") {
		t.Fatalf("stored error leaked url/token: %q", row.LastError)
	}
	// Not due yet: second pass does nothing.
	summary, _ = svc.ProcessDue(context.Background(), 10)
	if summary.Processed != 0 {
		t.Fatalf("row should not be due yet: %+v", summary)
	}
	// Advance past backoff: attempt 2 hits max attempts -> failed, no next retry.
	now = now.Add(time.Hour)
	summary, _ = svc.ProcessDue(context.Background(), 10)
	if summary.Failed != 1 {
		t.Fatalf("expected failed=1, got %+v", summary)
	}
	row = store.snapshotRows()[0]
	if row.Status != tables.ExternalNotificationStatusFailed || row.Attempts != 2 || row.NextRetryAt != nil {
		t.Fatalf("unexpected final failed state: %+v", row)
	}

	// Success path.
	var okCalls int32
	client2 := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		atomic.AddInt32(&okCalls, 1)
		return &http.Response{StatusCode: 200, Body: http.NoBody, Header: make(http.Header), Request: r}, nil
	})}
	store2 := newFakeStore()
	svc2 := NewService(store2, slackEnabledConfig(), nil)
	svc2.SetSlackHTTPClient(client2)
	svc2.SetNow(func() time.Time { return now })
	svc2.FanoutAlert(context.Background(), AlertEventInput{EventID: "evt-ok", EventType: "alert.error_rate", ScopeType: "global"})
	summary, _ = svc2.ProcessDue(context.Background(), 10)
	if summary.Sent != 1 {
		t.Fatalf("expected sent=1, got %+v", summary)
	}
	sentRow := store2.snapshotRows()[0]
	if sentRow.Status != tables.ExternalNotificationStatusSent || sentRow.Attempts != 1 || sentRow.SentAt == nil || sentRow.LastError != "" {
		t.Fatalf("unexpected sent row: %+v", sentRow)
	}
	if atomic.LoadInt32(&okCalls) != 1 {
		t.Fatalf("expected one slack request, got %d", okCalls)
	}

	// Channel disabled before a queued row is attempted -> disabled, zero network.
	store3 := newFakeStore()
	_ = store3.CreateExternalNotificationDelivery(context.Background(), &tables.TableExternalNotificationDelivery{
		Channel: ChannelSlack, EventType: "alert.error_rate", Recipient: "slack",
		Body:   "text",
		Status: tables.ExternalNotificationStatusQueued,
	})
	var netCalls int32
	svc3 := NewService(store3, nil, nil)
	svc3.SetSlackHTTPClient(&http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		atomic.AddInt32(&netCalls, 1)
		return &http.Response{StatusCode: 200, Body: http.NoBody, Header: make(http.Header)}, nil
	})})
	summary, _ = svc3.ProcessDue(context.Background(), 10)
	if summary.Disabled != 1 || atomic.LoadInt32(&netCalls) != 0 {
		t.Fatalf("disabled channel must mark disabled with zero network calls: summary=%+v calls=%d", summary, netCalls)
	}
	disRow := store3.snapshotRows()[0]
	if disRow.Status != tables.ExternalNotificationStatusDisabled || disRow.LastError == "" || disRow.NextRetryAt != nil {
		t.Fatalf("unexpected disabled row: %+v", disRow)
	}
}

func TestSendTestRealOutcomesDisabledNotConfiguredSanitized(t *testing.T) {
	// Disabled: no network, explicit disabled status.
	store := newFakeStore()
	var dialCalls int32
	svc := NewService(store, nil, nil)
	svc.SetSMTPTransport(func(ctx context.Context, network, addr string) (net.Conn, error) {
		atomic.AddInt32(&dialCalls, 1)
		return nil, errors.New("should not dial")
	}, nil)
	res := svc.SendTest(context.Background(), ChannelSMTP)
	if res.Status != "disabled" || res.OK || atomic.LoadInt32(&dialCalls) != 0 {
		t.Fatalf("disabled smtp test must return disabled without dialing: %+v calls=%d", res, dialCalls)
	}
	rows := store.snapshotRows()
	if len(rows) != 1 || rows[0].Status != tables.ExternalNotificationStatusDisabled || rows[0].EventType != "test" {
		t.Fatalf("expected disabled test delivery row, got %+v", rows)
	}

	// Enabled SMTP with no admin_recipients -> not_configured, no network.
	store2 := newFakeStore()
	cfgNoTo := smtpEnabledConfig()
	svc2 := NewService(store2, cfgNoTo, nil)
	svc2.SetSMTPTransport(func(ctx context.Context, network, addr string) (net.Conn, error) {
		atomic.AddInt32(&dialCalls, 1)
		return nil, errors.New("should not dial")
	}, nil)
	res = svc2.SendTest(context.Background(), ChannelSMTP)
	if res.Status != "not_configured" || res.OK || !strings.Contains(res.Error, "admin_recipients") {
		t.Fatalf("expected not_configured smtp test: %+v", res)
	}

	// Enabled Slack failing -> status failed, sanitized error, delivery row failed.
	store3 := newFakeStore()
	svc3 := NewService(store3, slackEnabledConfig(), nil)
	svc3.SetSlackHTTPClient(&http.Client{Transport: &staticRoundTripper{status: 500}})
	res = svc3.SendTest(context.Background(), ChannelSlack)
	if res.Status != "failed" || res.OK {
		t.Fatalf("expected failed slack test: %+v", res)
	}
	assertNoSlackLeak(t, res.Error)
	rows3 := store3.snapshotRows()
	if len(rows3) != 1 || rows3[0].Status != tables.ExternalNotificationStatusFailed || rows3[0].Attempts != 1 {
		t.Fatalf("expected failed test row: %+v", rows3)
	}
	assertNoSlackLeak(t, rows3[0].LastError)

	// Enabled Slack success.
	store4 := newFakeStore()
	svc4 := NewService(store4, slackEnabledConfig(), nil)
	svc4.SetSlackHTTPClient(&http.Client{Transport: &staticRoundTripper{status: 200}})
	res = svc4.SendTest(context.Background(), ChannelSlack)
	if res.Status != "sent" || !res.OK || len(res.DeliveryIDs) != 1 {
		t.Fatalf("expected sent slack test: %+v", res)
	}
	if store4.snapshotRows()[0].Status != tables.ExternalNotificationStatusSent {
		t.Fatalf("expected sent row")
	}

	// Enabled SMTP success through mock TLS server.
	cert := newSMTPTestCert(t, "smtp.example.com")
	srv := startMockSMTP(t, cert.cert, mockSMTPConfig{authFail: true, echoPass: "SENTINEL_SMTP_PASSWORD"})
	store5 := newFakeStore()
	svc5 := NewService(store5, smtpEnabledConfig("admin@example.com"), nil)
	svc5.SetSMTPTransport(smtpTestDialer(srv), smtpTestTLS(cert.pool))
	res = svc5.SendTest(context.Background(), ChannelSMTP)
	if res.Status != "failed" || res.OK || strings.Contains(res.Error, "SENTINEL_SMTP_PASSWORD") {
		t.Fatalf("expected sanitized failed smtp test: %+v", res)
	}
}

func TestSendTestSMTPWithMockSuccess(t *testing.T) {
	cert := newSMTPTestCert(t, "smtp.example.com")
	srv := startMockSMTP(t, cert.cert, mockSMTPConfig{})
	store := newFakeStore()
	svc := NewService(store, smtpEnabledConfig("admin@example.com", "second@example.com"), nil)
	svc.SetSMTPTransport(smtpTestDialer(srv), smtpTestTLS(cert.pool))
	res := svc.SendTest(context.Background(), ChannelSMTP)
	if res.Status != "sent" || !res.OK || res.RecipientCount != 2 {
		t.Fatalf("expected sent smtp test to 2 recipients: %+v", res)
	}
	if len(srv.captured()) != 2 {
		t.Fatalf("expected 2 messages, got %d", len(srv.captured()))
	}
	rows := store.snapshotRows()
	if len(rows) != 2 {
		t.Fatalf("expected 2 delivery rows, got %d", len(rows))
	}
	for _, row := range rows {
		if row.Status != tables.ExternalNotificationStatusSent || row.Attempts != 1 {
			t.Fatalf("unexpected sent row: %+v", row)
		}
	}
}

func TestStatusLastDeliverySanitized(t *testing.T) {
	store := newFakeStore()
	cfg := slackEnabledConfig()
	svc := NewService(store, cfg, nil)
	svc.SetSlackHTTPClient(&http.Client{Transport: &staticRoundTripper{status: 500}})
	svc.SendTest(context.Background(), ChannelSlack)
	status := svc.Status(context.Background())
	st := status.Channels[ChannelSlack]
	if st.LastDelivery == nil || st.LastDelivery.Status != tables.ExternalNotificationStatusFailed {
		t.Fatalf("expected last failed delivery in status: %+v", st.LastDelivery)
	}
	assertNoSlackLeak(t, st.LastDelivery.LastError)
}
