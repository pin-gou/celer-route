package extnotify

import (
	"context"
	"crypto/tls"
	"encoding/base64"
	"errors"
	"net"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pin-gou/celer-route/core/schemas"
	"github.com/pin-gou/celer-route/framework/configstore/tables"
)

func transactionalConfig(baseURL string) *Config {
	return (&Config{
		SMTP: &SMTPConfig{
			Enabled: true, Host: "smtp.example.com", Port: 2525,
			Username: "bot", Password: schemas.NewSecretVar("SENTINEL_SMTP_PASSWORD"),
			From: "alerts@example.com", TLSMode: SMTPTLSModeStartTLS,
			// Alert recipients must never be used for transactional emails.
			AdminRecipients: []string{"alert-admin@example.com", "other-admin@example.com"},
		},
		PublicBaseURL: baseURL,
		Delivery: &DeliveryConfig{
			MaxAttempts: 2, RetryBackoffInitialSeconds: 30, RetryBackoffMaxSeconds: 120, AttemptTimeoutSeconds: 5,
		},
	}).Normalize()
}

func seedInvitation(store *fakeStore, inv *tables.TableInvitation) {
	store.mu.Lock()
	defer store.mu.Unlock()
	cp := *inv
	store.invitations[inv.ID] = &cp
}

func pendingTeamInvite(id, token string) *tables.TableInvitation {
	now := time.Now().UTC()
	return &tables.TableInvitation{
		ID: id, TeamID: "team-a", Email: "Invitee@Example.com", Token: token,
		Purpose: tables.InvitationPurposeTeamInvite, RoleInTeam: tables.TeamMemberRoleAdmin,
		Status: tables.InvitationStatusPending, CreatedByUserID: "u-inviter",
		ExpiresAt: now.Add(24 * time.Hour), CreatedAt: now, UpdatedAt: now,
	}
}

func pendingPasswordReset(id, token string) *tables.TableInvitation {
	now := time.Now().UTC()
	return &tables.TableInvitation{
		ID: id, Email: "reset@example.com", Token: token,
		Purpose:   tables.InvitationPurposePasswordReset,
		Status:    tables.InvitationStatusPending,
		ExpiresAt: now.Add(24 * time.Hour), CreatedAt: now, UpdatedAt: now,
	}
}

func decodeMockSMTPMessage(t *testing.T, raw string) (headers, body string) {
	t.Helper()
	parts := strings.SplitN(raw, "\r\n\r\n", 2)
	if len(parts) != 2 {
		t.Fatalf("malformed smtp message: %q", raw)
	}
	var b strings.Builder
	for _, line := range strings.Split(parts[1], "\r\n") {
		b.WriteString(strings.TrimSpace(line))
	}
	decoded, err := base64.StdEncoding.DecodeString(b.String())
	if err != nil {
		t.Fatalf("decode smtp body: %v", err)
	}
	return parts[0], string(decoded)
}

func TestConfigTransactionalDefaultsAndPublicBaseURLValidation(t *testing.T) {
	// Default/nil config: disabled.
	if st := (&Config{}).Normalize().TransactionalStatus(); st.Status != "disabled" || st.Reason != "smtp_disabled" {
		t.Fatalf("default transactional status = %+v", st)
	}
	if (&Config{}).Normalize().TransactionalReady() || (&Config{}).Normalize().TransactionalMailEnabled() {
		t.Fatal("default transactional must be disabled")
	}

	// SMTP enabled but no base URL: alerts stay valid, transactional is not_configured.
	cfgNoBase := (&Config{SMTP: &SMTPConfig{Enabled: true, Host: "smtp.example.com", Port: 587, From: "a@example.com"}}).Normalize()
	if err := cfgNoBase.Validate(); err != nil {
		t.Fatalf("SMTP without public_base_url must stay valid for alert email: %v", err)
	}
	st := cfgNoBase.TransactionalStatus()
	if !st.Enabled || st.Configured || st.Status != "not_configured" || st.Reason != "public_base_url_missing" {
		t.Fatalf("missing base URL status = %+v", st)
	}

	// Explicit transactional_enabled=false disables transactional only.
	f := false
	cfgOff := (&Config{
		SMTP:                 &SMTPConfig{Enabled: true, Host: "smtp.example.com", Port: 587, From: "a@example.com"},
		PublicBaseURL:        "https://portal.example.com",
		TransactionalEnabled: &f,
	}).Normalize()
	if err := cfgOff.Validate(); err != nil {
		t.Fatalf("valid config rejected: %v", err)
	}
	if cfgOff.TransactionalStatus().Status != "disabled" || cfgOff.TransactionalStatus().Reason != "transactional_disabled" {
		t.Fatalf("transactional_enabled=false status = %+v", cfgOff.TransactionalStatus())
	}

	// Valid base URLs normalize trailing slashes and optional path prefixes.
	for raw, want := range map[string]string{
		"https://portal.example.com/":         "https://portal.example.com",
		"https://portal.example.com/base/":    "https://portal.example.com/base",
		" http://localhost:3000/gateway/ ":    "http://localhost:3000/gateway",
		"https://portal.example.com:8443/app": "https://portal.example.com:8443/app",
	} {
		got, err := CanonicalPublicBaseURL(raw)
		if err != nil || got != want {
			t.Fatalf("CanonicalPublicBaseURL(%q) = %q, %v; want %q", raw, got, err, want)
		}
	}
	cfg := transactionalConfig("https://portal.example.com/base/")
	if err := cfg.Validate(); err != nil {
		t.Fatalf("valid base URL rejected: %v", err)
	}
	if cfg.PublicBaseURL != "https://portal.example.com/base" {
		t.Fatalf("normalized base URL = %q", cfg.PublicBaseURL)
	}
	st = cfg.TransactionalStatus()
	if !st.Configured || st.Status != "enabled" || st.PublicBaseURLHost != "portal.example.com" || !st.PublicBaseURLConfigured {
		t.Fatalf("valid transactional status = %+v", st)
	}

	// Invalid base URLs fail validation without echoing the value or secrets.
	bad := []string{
		"ftp://portal.example.com",
		"javascript:alert(1)",
		"//portal.example.com",
		"https://user:pass@portal.example.com",
		"https://portal.example.com/?token=SENTINEL",
		"https://portal.example.com/#frag",
		"https://portal.example.com/../evil",
		"https://portal.example.com/%2e%2e/evil",
		"https://portal.example.com//evil",
		"https://portal.example.com\\evil",
		"https://portal.example.com/evil\r\nX-Injected: 1",
		"https://portal.example.com/evil token",
		"https:///missing-host",
	}
	for _, raw := range bad {
		c := (&Config{
			SMTP:          &SMTPConfig{Enabled: true, Host: "smtp.example.com", Port: 587, From: "a@example.com", Password: schemas.NewSecretVar("SENTINEL_SMTP_PASSWORD")},
			PublicBaseURL: raw,
		}).Normalize()
		err := c.Validate()
		if err == nil {
			t.Fatalf("bad public_base_url %q should fail validation", raw)
		}
		if strings.Contains(strings.ToLower(err.Error()), "sentinel") || strings.Contains(err.Error(), raw) {
			t.Fatalf("validation error echoed secret/base URL: %v", err)
		}
	}
}

func TestRenderTransactionalEmailTemplatesSanitizeAndWhitelistLinks(t *testing.T) {
	now := time.Now().UTC()
	base := "https://portal.example.com/gateway/"
	token := "tok-abc-123"
	teamInvite, err := RenderTransactionalEmail(TransactionalInput{
		EventType:   EventInvitationTeamInvite,
		BaseURL:     base,
		Token:       token,
		TeamName:    "Evil Team\r\nBcc: evil@example.com password=SENTINEL_PW sk-SENTINELKEY123",
		InviterName: "Owner\r\nX-Injected: 1",
		Role:        "admin",
		ExpiresAt:   now.Add(time.Hour),
	})
	if err != nil {
		t.Fatalf("render team invite: %v", err)
	}
	if strings.ContainsAny(teamInvite.Subject, "\r\n") {
		t.Fatalf("subject must be single line: %q", teamInvite.Subject)
	}
	if strings.Contains(strings.ToLower(teamInvite.Body+teamInvite.Subject), "sentinel") {
		t.Fatalf("secret-looking user text leaked: subj=%q body=%q", teamInvite.Subject, teamInvite.Body)
	}
	if strings.Contains(teamInvite.Body, "\r") || strings.Contains(teamInvite.Body, "\nX-Injected:") || strings.Contains(teamInvite.Body, "\nBcc:") {
		t.Fatalf("header/newline injection not neutralized: %q", teamInvite.Body)
	}
	wantLink := "https://portal.example.com/gateway/invite/" + token
	if teamInvite.Link != wantLink || !strings.Contains(teamInvite.Body, wantLink) {
		t.Fatalf("expected whitelisted invite link %q; got link=%q body=%q", wantLink, teamInvite.Link, teamInvite.Body)
	}
	if !strings.Contains(teamInvite.Body, "admin") {
		t.Fatalf("role missing from body: %q", teamInvite.Body)
	}

	resetEmail, err := RenderTransactionalEmail(TransactionalInput{
		EventType: EventInvitationPasswordReset,
		BaseURL:   "https://portal.example.com",
		Token:     token,
		ExpiresAt: now.Add(time.Hour),
	})
	if err != nil {
		t.Fatalf("render password reset: %v", err)
	}
	if strings.ContainsAny(resetEmail.Subject, "\r\n") {
		t.Fatalf("reset subject must be single line")
	}
	if !strings.Contains(resetEmail.Body, "https://portal.example.com/reset-password/"+token) {
		t.Fatalf("expected reset link in body: %q", resetEmail.Body)
	}
	if strings.Contains(resetEmail.Body, "/invite/") {
		t.Fatalf("reset email must not contain invite link")
	}

	// Bad tokens / events / base URLs / injected links are rejected.
	if _, err := TransactionalInternalPath(EventInvitationTeamInvite, "../evil"); err == nil {
		t.Fatal("path traversal token must be rejected")
	}
	if _, err := TransactionalInternalPath(EventInvitationTeamInvite, "tok\r\nX: y"); err == nil {
		t.Fatal("control chars in token must be rejected")
	}
	if _, err := RenderTransactionalEmail(TransactionalInput{EventType: "alert.budget_threshold", BaseURL: "https://portal.example.com", Token: token}); err == nil {
		t.Fatal("non-transactional event must be rejected")
	}
	if _, err := RenderTransactionalEmail(TransactionalInput{EventType: EventInvitationTeamInvite, BaseURL: "javascript:alert(1)", Token: token}); err == nil {
		t.Fatal("bad scheme must be rejected")
	}
	if err := ValidateTransactionalLink("https://portal.example.com", EventInvitationTeamInvite, "https://evil.example/invite/"+token); err == nil {
		t.Fatal("link with different host must be rejected")
	}
	if err := ValidateTransactionalLink("https://portal.example.com/base", EventInvitationPasswordReset, "https://portal.example.com/reset-password/"+token); err == nil {
		t.Fatal("link outside base URL path must be rejected")
	}
	if err := ValidateTransactionalLink("https://portal.example.com", EventInvitationPasswordReset, "https://portal.example.com/invite/"+token); err == nil {
		t.Fatal("password reset link with invite path must be rejected")
	}
	if err := ValidateTransactionalLink("https://portal.example.com", EventInvitationTeamInvite, "https://portal.example.com/invite/"+token+"?token=extra"); err == nil {
		t.Fatal("link with query must be rejected")
	}
}

func TestTransactionalEnqueueDefaultDisabledZeroSideEffects(t *testing.T) {
	store := newFakeStore()
	enq := &fakeEnqueuer{}
	svc := NewService(store, nil, nil)
	svc.SetEnqueuer(enq)
	seedInvitation(store, pendingTeamInvite("inv-disabled", "tok-disabled"))
	var dialCalls int32
	svc.SetSMTPTransport(func(context.Context, string, string) (net.Conn, error) {
		atomic.AddInt32(&dialCalls, 1)
		return nil, errors.New("should not dial")
	}, nil)
	st := svc.EnqueueInvitationEmail(context.Background(), EventInvitationTeamInvite, "inv-disabled")
	if st.Status != "disabled" || st.Reason != "smtp_disabled" {
		t.Fatalf("disabled enqueue result = %+v", st)
	}
	if len(store.snapshotRows()) != 0 || enq.calls != 0 || store.createCalls != 0 {
		t.Fatalf("disabled must create no rows/jobs: rows=%d enq=%d", len(store.snapshotRows()), enq.calls)
	}
	summary, err := svc.ProcessDue(context.Background(), 10)
	if err != nil || summary.Processed != 0 || atomic.LoadInt32(&dialCalls) != 0 {
		t.Fatalf("disabled process must not dial: summary=%+v err=%v dials=%d", summary, err, dialCalls)
	}

	// SMTP enabled without public_base_url -> not_configured, still zero rows.
	cfgNoBase := transactionalConfig("")
	svcNoBase := NewService(store, cfgNoBase, nil)
	svcNoBase.SetEnqueuer(enq)
	st = svcNoBase.EnqueueInvitationEmail(context.Background(), EventInvitationTeamInvite, "inv-disabled")
	if st.Status != "not_configured" || st.Reason != "public_base_url_missing" {
		t.Fatalf("missing base URL enqueue result = %+v", st)
	}
	if len(store.snapshotRows()) != 0 || enq.calls != 0 {
		t.Fatalf("not_configured must create no rows/jobs")
	}
}

func TestTransactionalEnqueueAndSendTeamInviteOnlyInvitationRecipient(t *testing.T) {
	store := newFakeStore()
	store.teams["team-a"] = &tables.TableTeam{ID: "team-a", Name: "Team Alpha"}
	store.users["u-inviter"] = &tables.TableUser{ID: "u-inviter", DisplayName: "Inviter Name", Email: "inviter@example.com"}
	seedInvitation(store, pendingTeamInvite("inv-team-1", "tok-team-1"))
	enq := &fakeEnqueuer{}

	cfg := transactionalConfig("https://portal.example.com/base/")
	svc := NewService(store, cfg, nil)
	svc.SetEnqueuer(enq)
	cert := newSMTPTestCert(t, "smtp.example.com")
	srv := startMockSMTP(t, cert.cert, mockSMTPConfig{})
	svc.SetSMTPTransport(smtpTestDialer(srv), smtpTestTLS(cert.pool))
	now := time.Now().UTC()
	svc.SetNow(func() time.Time { return now })

	st := svc.EnqueueInvitationEmail(context.Background(), EventInvitationTeamInvite, "inv-team-1")
	if st.Status != tables.ExternalNotificationStatusQueued || st.DeliveryID == "" || st.EventType != EventInvitationTeamInvite {
		t.Fatalf("unexpected enqueue status: %+v", st)
	}
	if enq.calls != 1 {
		t.Fatalf("expected one drain enqueue, got %d", enq.calls)
	}
	rows := store.snapshotRows()
	if len(rows) != 1 {
		t.Fatalf("expected 1 queued row, got %d", len(rows))
	}
	row := rows[0]
	if row.Recipient != "invitee@example.com" {
		t.Fatalf("recipient must be normalized invitation email only, got %q", row.Recipient)
	}
	if strings.Contains(row.Recipient, "alert-admin") || strings.Contains(row.Recipient, "owner@") {
		t.Fatalf("transactional recipient must not use admin_recipients: %q", row.Recipient)
	}
	if row.EventID == nil || *row.EventID != "inv-team-1" || row.TeamID == nil || *row.TeamID != "team-a" {
		t.Fatalf("row missing invitation/team reference: %+v", row)
	}
	if row.Subject != "" || row.Body != "" || row.Link != nil {
		t.Fatalf("transactional delivery row must not store subject/body/link: %+v", row)
	}
	serialized := row.Subject + row.Body + row.LastError + row.Recipient
	if strings.Contains(serialized, "tok-team-1") {
		t.Fatalf("delivery row must not store token")
	}

	summary, err := svc.ProcessDue(context.Background(), 10)
	if err != nil || summary.Sent != 1 {
		t.Fatalf("process due: summary=%+v err=%v", summary, err)
	}
	msgs := srv.captured()
	if len(msgs) != 1 {
		t.Fatalf("expected exactly 1 email, got %d", len(msgs))
	}
	headers, body := decodeMockSMTPMessage(t, msgs[0])
	if !strings.Contains(headers, "To: invitee@example.com") {
		t.Fatalf("email To header should be invitation email: %q", headers)
	}
	if strings.Contains(headers, "\nBcc:") || strings.Contains(headers, "\nCc:") {
		t.Fatalf("unexpected cc/bcc header: %q", headers)
	}
	if !strings.Contains(body, "https://portal.example.com/base/invite/tok-team-1") {
		t.Fatalf("expected invite link in body: %q", body)
	}
	if !strings.Contains(body, "Team Alpha") || !strings.Contains(body, "Inviter Name") {
		t.Fatalf("expected team/inviter names in body: %q", body)
	}
	got := store.snapshotRows()[0]
	if got.Status != tables.ExternalNotificationStatusSent || got.Attempts != 1 || got.SentAt == nil {
		t.Fatalf("unexpected sent row: %+v", got)
	}
	if got.Subject != "" || got.Body != "" || got.Link != nil {
		t.Fatalf("sent transactional row must stay free of rendered email content: %+v", got)
	}
	if strings.Contains(got.LastError, "tok-team-1") {
		t.Fatalf("last_error must not contain token")
	}

	// Terminal sent writes exactly one system audit row without token/link/body/credentials.
	audits := store.snapshotAuditRows()
	if len(audits) != 1 {
		t.Fatalf("expected 1 sent audit row, got %d", len(audits))
	}
	a := audits[0]
	if a.Action != "invitation.email.sent" || a.ActorType != tables.AuditActorTypeSystem || a.TargetType != "invitation" || a.TargetID == nil || *a.TargetID != "inv-team-1" {
		t.Fatalf("unexpected audit row: %+v", a)
	}
	auditText := a.Summary
	if a.AfterJSON != nil {
		auditText += " " + *a.AfterJSON
	}
	for _, bad := range []string{"tok-team-1", "invitee@example.com", "SENTINEL", "portal.example.com", "password", "Team Alpha"} {
		if strings.Contains(auditText, bad) {
			t.Fatalf("audit leaked %q: %s", bad, auditText)
		}
	}
	if !strings.Contains(*a.AfterJSON, `"purpose":"team_invite"`) || !strings.Contains(*a.AfterJSON, `"attempts":1`) {
		t.Fatalf("audit after missing safe fields: %s", *a.AfterJSON)
	}
}

func TestTransactionalPasswordResetEmail(t *testing.T) {
	store := newFakeStore()
	seedInvitation(store, pendingPasswordReset("inv-reset-1", "tok-reset-1"))
	svc := NewService(store, transactionalConfig("https://portal.example.com"), nil)
	cert := newSMTPTestCert(t, "smtp.example.com")
	srv := startMockSMTP(t, cert.cert, mockSMTPConfig{})
	svc.SetSMTPTransport(smtpTestDialer(srv), smtpTestTLS(cert.pool))

	st := svc.EnqueueInvitationEmail(context.Background(), EventInvitationPasswordReset, "inv-reset-1")
	if st.Status != tables.ExternalNotificationStatusQueued || st.EventType != EventInvitationPasswordReset {
		t.Fatalf("unexpected reset enqueue: %+v", st)
	}
	summary, err := svc.ProcessDue(context.Background(), 10)
	if err != nil || summary.Sent != 1 {
		t.Fatalf("reset process due: %+v err=%v", summary, err)
	}
	msgs := srv.captured()
	if len(msgs) != 1 {
		t.Fatalf("expected 1 reset email, got %d", len(msgs))
	}
	headers, body := decodeMockSMTPMessage(t, msgs[0])
	if !strings.Contains(headers, "To: reset@example.com") {
		t.Fatalf("reset To header: %q", headers)
	}
	if !strings.Contains(body, "https://portal.example.com/reset-password/tok-reset-1") {
		t.Fatalf("expected reset link: %q", body)
	}
	if strings.Contains(body, "/invite/") {
		t.Fatalf("reset body must not contain invite link")
	}
	audits := store.snapshotAuditRows()
	if len(audits) != 1 || audits[0].Action != "invitation.email.sent" {
		t.Fatalf("expected reset sent audit: %+v", audits)
	}
	if audits[0].AfterJSON != nil && !strings.Contains(*audits[0].AfterJSON, `"purpose":"password_reset"`) {
		t.Fatalf("reset audit purpose missing: %s", *audits[0].AfterJSON)
	}
}

func TestTransactionalResendSupersedesAndNeverSendsStaleToken(t *testing.T) {
	store := newFakeStore()
	store.teams["team-a"] = &tables.TableTeam{ID: "team-a", Name: "Team A"}
	seedInvitation(store, pendingTeamInvite("inv-resend", "tok-old-1"))
	cfg := transactionalConfig("https://portal.example.com")
	svc := NewService(store, cfg, nil)
	cert := newSMTPTestCert(t, "smtp.example.com")
	srv := startMockSMTP(t, cert.cert, mockSMTPConfig{})
	svc.SetSMTPTransport(smtpTestDialer(srv), smtpTestTLS(cert.pool))

	first := svc.EnqueueInvitationEmail(context.Background(), EventInvitationTeamInvite, "inv-resend")
	if first.Status != tables.ExternalNotificationStatusQueued {
		t.Fatalf("first enqueue: %+v", first)
	}
	// Rotate the invitation token and enqueue again (resend).
	store.mu.Lock()
	store.invitations["inv-resend"].Token = "tok-new-2"
	store.mu.Unlock()
	second := svc.EnqueueInvitationEmail(context.Background(), EventInvitationTeamInvite, "inv-resend")
	if second.Status != tables.ExternalNotificationStatusQueued || second.DeliveryID == first.DeliveryID {
		t.Fatalf("second enqueue: first=%+v second=%+v", first, second)
	}
	rows := store.snapshotRows()
	if len(rows) != 2 {
		t.Fatalf("expected 2 rows, got %d", len(rows))
	}
	var oldRow, newRow tables.TableExternalNotificationDelivery
	for _, r := range rows {
		if r.ID == first.DeliveryID {
			oldRow = r
		}
		if r.ID == second.DeliveryID {
			newRow = r
		}
	}
	if oldRow.Status != tables.ExternalNotificationStatusDisabled || !strings.Contains(oldRow.LastError, "superseded") {
		t.Fatalf("old queued row must be superseded/disabled: %+v", oldRow)
	}
	if newRow.Status != tables.ExternalNotificationStatusQueued {
		t.Fatalf("new row should be queued: %+v", newRow)
	}
	summary, err := svc.ProcessDue(context.Background(), 10)
	if err != nil || summary.Sent != 1 || summary.Disabled != 0 {
		t.Fatalf("only new row should send: summary=%+v err=%v", summary, err)
	}
	msgs := srv.captured()
	if len(msgs) != 1 {
		t.Fatalf("expected exactly 1 email after resend, got %d", len(msgs))
	}
	_, body := decodeMockSMTPMessage(t, msgs[0])
	if !strings.Contains(body, "/invite/tok-new-2") || strings.Contains(body, "tok-old-1") {
		t.Fatalf("email must contain only rotated token: %q", body)
	}
}

func TestTransactionalWorkerReadsLatestTokenEvenIfQueuedRowSurvives(t *testing.T) {
	store := newFakeStore()
	store.teams["team-a"] = &tables.TableTeam{ID: "team-a", Name: "Team A"}
	seedInvitation(store, pendingTeamInvite("inv-latest", "tok-old-1"))
	svc := NewService(store, transactionalConfig("https://portal.example.com"), nil)
	cert := newSMTPTestCert(t, "smtp.example.com")
	srv := startMockSMTP(t, cert.cert, mockSMTPConfig{})
	svc.SetSMTPTransport(smtpTestDialer(srv), smtpTestTLS(cert.pool))
	st := svc.EnqueueInvitationEmail(context.Background(), EventInvitationTeamInvite, "inv-latest")
	if st.Status != tables.ExternalNotificationStatusQueued {
		t.Fatalf("enqueue: %+v", st)
	}
	// Simulate token rotation without superseding the queued row.
	store.mu.Lock()
	store.invitations["inv-latest"].Token = "tok-latest-9"
	store.mu.Unlock()
	summary, err := svc.ProcessDue(context.Background(), 10)
	if err != nil || summary.Sent != 1 {
		t.Fatalf("process: %+v err=%v", summary, err)
	}
	_, body := decodeMockSMTPMessage(t, srv.captured()[0])
	if !strings.Contains(body, "/invite/tok-latest-9") || strings.Contains(body, "tok-old-1") {
		t.Fatalf("worker must read latest token and never send stale link: %q", body)
	}
}

func TestTransactionalWorkerSkipsTerminalAndMismatchedInvitations(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*tables.TableInvitation)
		event  string
	}{
		{"accepted", func(inv *tables.TableInvitation) { inv.Status = tables.InvitationStatusAccepted }, EventInvitationTeamInvite},
		{"revoked", func(inv *tables.TableInvitation) { inv.Status = tables.InvitationStatusRevoked }, EventInvitationTeamInvite},
		{"declined", func(inv *tables.TableInvitation) { inv.Status = tables.InvitationStatusDeclined }, EventInvitationTeamInvite},
		{"expired clock", func(inv *tables.TableInvitation) { inv.ExpiresAt = time.Now().UTC().Add(-time.Hour) }, EventInvitationTeamInvite},
		{"purpose mismatch", func(inv *tables.TableInvitation) {
			inv.Purpose = tables.InvitationPurposePasswordReset
			inv.TeamID = ""
			inv.RoleInTeam = ""
		}, EventInvitationTeamInvite},
		{"recipient tampered", func(inv *tables.TableInvitation) { inv.Email = "other@example.com" }, EventInvitationTeamInvite},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			store := newFakeStore()
			store.teams["team-a"] = &tables.TableTeam{ID: "team-a", Name: "Team A"}
			inv := pendingTeamInvite("inv-skip", "tok-skip")
			seedInvitation(store, inv)
			svc := NewService(store, transactionalConfig("https://portal.example.com"), nil)
			var dialCalls int32
			svc.SetSMTPTransport(func(context.Context, string, string) (net.Conn, error) {
				atomic.AddInt32(&dialCalls, 1)
				return nil, errors.New("should not dial")
			}, nil)
			st := svc.EnqueueInvitationEmail(context.Background(), tc.event, "inv-skip")
			if st.Status != tables.ExternalNotificationStatusQueued {
				t.Fatalf("enqueue before mutation: %+v", st)
			}
			// Mutate the current invitation row before the worker runs.
			store.mu.Lock()
			cur := store.invitations["inv-skip"]
			tc.mutate(cur)
			store.mu.Unlock()
			summary, err := svc.ProcessDue(context.Background(), 10)
			if err != nil || summary.Disabled != 1 || summary.Sent != 0 {
				t.Fatalf("expected disabled skip: summary=%+v err=%v", summary, err)
			}
			if atomic.LoadInt32(&dialCalls) != 0 {
				t.Fatalf("terminal/mismatched invitation must not dial SMTP")
			}
			row := store.snapshotRows()[0]
			if row.Status != tables.ExternalNotificationStatusDisabled || row.LastError == "" {
				t.Fatalf("expected disabled row, got %+v", row)
			}
			if len(store.snapshotAuditRows()) != 0 {
				t.Fatalf("disabled skip must not emit sent/failed audit rows")
			}
		})
	}
}

func TestTransactionalFailureRetryExhaustionAuditOnceAndSanitized(t *testing.T) {
	store := newFakeStore()
	store.teams["team-a"] = &tables.TableTeam{ID: "team-a", Name: "Team A"}
	seedInvitation(store, pendingTeamInvite("inv-fail", "tok-secret-xyz"))
	cfg := transactionalConfig("https://portal.example.com")
	svc := NewService(store, cfg, nil)
	now := time.Now().UTC()
	svc.SetNow(func() time.Time { return now })
	var dialCalls int32
	// Retryable failure first; server echoes password sentinel to exercise sanitization.
	cert := newSMTPTestCert(t, "smtp.example.com")
	srv := startMockSMTP(t, cert.cert, mockSMTPConfig{authFail: true, echoPass: "SENTINEL_SMTP_PASSWORD"})
	svc.SetSMTPTransport(func(ctx context.Context, network, addr string) (net.Conn, error) {
		atomic.AddInt32(&dialCalls, 1)
		return (&net.Dialer{}).DialContext(ctx, network, srv.listener.Addr().String())
	}, func(host string) *tls.Config {
		return &tls.Config{ServerName: host, RootCAs: cert.pool, MinVersion: tls.VersionTLS12}
	})

	st := svc.EnqueueInvitationEmail(context.Background(), EventInvitationTeamInvite, "inv-fail")
	if st.Status != tables.ExternalNotificationStatusQueued {
		t.Fatalf("enqueue: %+v", st)
	}
	// Attempt 1: auth error is permanent SMTP 5xx -> failed immediately, one audit.
	summary, err := svc.ProcessDue(context.Background(), 10)
	if err != nil || summary.Failed != 1 || summary.Retried != 0 {
		t.Fatalf("expected permanent failure: summary=%+v err=%v", summary, err)
	}
	row := store.snapshotRows()[0]
	if row.Status != tables.ExternalNotificationStatusFailed || row.Attempts != 1 {
		t.Fatalf("unexpected failed row: %+v", row)
	}
	if strings.Contains(strings.ToLower(row.LastError), "sentinel") || strings.Contains(row.LastError, "tok-secret-xyz") {
		t.Fatalf("last_error leaked secret/token: %q", row.LastError)
	}
	if len(store.snapshotAuditRows()) != 1 {
		t.Fatalf("expected exactly 1 failed audit row, got %d", len(store.snapshotAuditRows()))
	}
	audit := store.snapshotAuditRows()[0]
	if audit.Action != "invitation.email.failed" || audit.ActorType != tables.AuditActorTypeSystem {
		t.Fatalf("unexpected failed audit: %+v", audit)
	}
	auditText := audit.Summary
	if audit.AfterJSON != nil {
		auditText += " " + *audit.AfterJSON
	}
	if strings.Contains(auditText, "tok-secret-xyz") || strings.Contains(strings.ToLower(auditText), "sentinel") || strings.Contains(auditText, "portal.example.com") {
		t.Fatalf("failed audit leaked sensitive content: %s", auditText)
	}

	// Retry exhaustion path: retryable dial timeout/connection error with max_attempts=2.
	store2 := newFakeStore()
	store2.teams["team-a"] = &tables.TableTeam{ID: "team-a", Name: "Team A"}
	seedInvitation(store2, pendingTeamInvite("inv-retry", "tok-retry-1"))
	svc2 := NewService(store2, transactionalConfig("https://portal.example.com"), nil)
	now2 := time.Now().UTC()
	svc2.SetNow(func() time.Time { return now2 })
	var dials2 int32
	svc2.SetSMTPTransport(func(context.Context, string, string) (net.Conn, error) {
		atomic.AddInt32(&dials2, 1)
		return nil, errors.New("connection refused")
	}, nil)
	st = svc2.EnqueueInvitationEmail(context.Background(), EventInvitationTeamInvite, "inv-retry")
	if st.Status != tables.ExternalNotificationStatusQueued {
		t.Fatalf("retry enqueue: %+v", st)
	}
	summary, _ = svc2.ProcessDue(context.Background(), 10)
	if summary.Retried != 1 || len(store2.snapshotAuditRows()) != 0 {
		t.Fatalf("first retryable failure must retry with no audit yet: summary=%+v audits=%d", summary, len(store2.snapshotAuditRows()))
	}
	now2 = now2.Add(time.Hour)
	summary, _ = svc2.ProcessDue(context.Background(), 10)
	if summary.Failed != 1 || len(store2.snapshotAuditRows()) != 1 {
		t.Fatalf("second failure should exhaust and audit once: summary=%+v audits=%d", summary, len(store2.snapshotAuditRows()))
	}
	if atomic.LoadInt32(&dials2) != 2 {
		t.Fatalf("expected 2 dial attempts, got %d", dials2)
	}
	failedRow := store2.snapshotRows()[0]
	if failedRow.Status != tables.ExternalNotificationStatusFailed || failedRow.Attempts != 2 || failedRow.NextRetryAt != nil {
		t.Fatalf("unexpected exhausted row: %+v", failedRow)
	}
	if len(store2.snapshotAuditRows()) != 1 || store2.snapshotAuditRows()[0].Action != "invitation.email.failed" {
		t.Fatalf("expected single failed audit: %+v", store2.snapshotAuditRows())
	}

	// Timeout path: dialer returns DeadlineExceeded; bounded attempt fails without panic.
	store3 := newFakeStore()
	store3.teams["team-a"] = &tables.TableTeam{ID: "team-a", Name: "Team A"}
	seedInvitation(store3, pendingTeamInvite("inv-timeout", "tok-timeout"))
	cfgTimeout := transactionalConfig("https://portal.example.com")
	cfgTimeout.Delivery.MaxAttempts = 1
	cfgTimeout.Delivery.AttemptTimeoutSeconds = 1
	svc3 := NewService(store3, cfgTimeout, nil)
	svc3.SetSMTPTransport(func(ctx context.Context, _, _ string) (net.Conn, error) {
		return nil, context.DeadlineExceeded
	}, nil)
	_ = svc3.EnqueueInvitationEmail(context.Background(), EventInvitationTeamInvite, "inv-timeout")
	summary, err = svc3.ProcessDue(context.Background(), 10)
	if err != nil || summary.Failed != 1 {
		t.Fatalf("timeout should fail bounded: summary=%+v err=%v", summary, err)
	}
	if !strings.Contains(store3.snapshotRows()[0].LastError, "tim") {
		t.Fatalf("expected timeout error summary, got %q", store3.snapshotRows()[0].LastError)
	}
}

func TestTransactionalChannelDisabledMidwayMarksDisabledNoNetwork(t *testing.T) {
	store := newFakeStore()
	store.teams["team-a"] = &tables.TableTeam{ID: "team-a", Name: "Team A"}
	seedInvitation(store, pendingTeamInvite("inv-mid", "tok-mid"))
	cfg := transactionalConfig("https://portal.example.com")
	svc := NewService(store, cfg, nil)
	var dialCalls int32
	svc.SetSMTPTransport(func(context.Context, string, string) (net.Conn, error) {
		atomic.AddInt32(&dialCalls, 1)
		return nil, errors.New("should not dial")
	}, nil)
	st := svc.EnqueueInvitationEmail(context.Background(), EventInvitationTeamInvite, "inv-mid")
	if st.Status != tables.ExternalNotificationStatusQueued {
		t.Fatalf("enqueue: %+v", st)
	}
	// Disable SMTP after the row was queued.
	cfg.SMTP.Enabled = false
	summary, err := svc.ProcessDue(context.Background(), 10)
	if err != nil || summary.Disabled != 1 || summary.Sent != 0 {
		t.Fatalf("expected disabled skip: summary=%+v err=%v", summary, err)
	}
	if atomic.LoadInt32(&dialCalls) != 0 {
		t.Fatalf("disabled channel must not dial")
	}
	row := store.snapshotRows()[0]
	if row.Status != tables.ExternalNotificationStatusDisabled || row.NextRetryAt != nil {
		t.Fatalf("expected disabled row: %+v", row)
	}
}

func TestTransactionalStatusAPIRedaction(t *testing.T) {
	cfg := transactionalConfig("https://portal.example.com/private-base")
	cfg.SMTP.Password = schemas.NewSecretVar("SENTINEL_SMTP_PASSWORD")
	svc := NewService(newFakeStore(), cfg, nil)
	status := svc.Status(context.Background())
	st := status.Transactional
	if st.Status != "enabled" || !st.Configured || st.PublicBaseURLHost != "portal.example.com" {
		t.Fatalf("unexpected transactional status: %+v", st)
	}
	joined := st.Channel + st.Status + st.PublicBaseURLHost + st.Reason
	for _, bad := range []string{"SENTINEL", "private-base", "password", "secretpath"} {
		if strings.Contains(strings.ToLower(joined), strings.ToLower(bad)) {
			t.Fatalf("transactional status leaked %q: %s", bad, joined)
		}
	}
}
