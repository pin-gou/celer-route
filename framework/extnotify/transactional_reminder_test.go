package extnotify

import (
	"context"
	"errors"
	"net"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pin-gou/celer-route/framework/configstore/tables"
)

func TestTransactionalReminderMockSMTPLinkAndNoTokenPersisted(t *testing.T) {
	store := newFakeStore()
	store.teams["team-a"] = &tables.TableTeam{ID: "team-a", Name: "Team Alpha"}
	store.users["u-inviter"] = &tables.TableUser{ID: "u-inviter", DisplayName: "Inviter Name", Email: "inviter@example.com"}
	inv := pendingTeamInvite("inv-rem-1", "tok-rem-SENTINEL-1")
	inv.ExpiresAt = time.Now().UTC().Add(12 * time.Hour)
	seedInvitation(store, inv)
	enq := &fakeEnqueuer{}

	cfg := transactionalConfig("https://portal.example.com/base/")
	svc := NewService(store, cfg, nil)
	svc.SetEnqueuer(enq)
	cert := newSMTPTestCert(t, "smtp.example.com")
	srv := startMockSMTP(t, cert.cert, mockSMTPConfig{})
	svc.SetSMTPTransport(smtpTestDialer(srv), smtpTestTLS(cert.pool))
	now := time.Now().UTC()
	svc.SetNow(func() time.Time { return now })

	st := svc.EnqueueInvitationEmail(context.Background(), EventInvitationReminder, "inv-rem-1")
	if st.Status != tables.ExternalNotificationStatusQueued || st.EventType != EventInvitationReminder || st.DeliveryID == "" {
		t.Fatalf("unexpected reminder enqueue status: %+v", st)
	}
	if enq.calls != 1 {
		t.Fatalf("expected one drain enqueue, got %d", enq.calls)
	}
	rows := store.snapshotRows()
	if len(rows) != 1 {
		t.Fatalf("expected 1 queued reminder row, got %d", len(rows))
	}
	row := rows[0]
	if row.EventType != EventInvitationReminder || row.Channel != ChannelSMTP {
		t.Fatalf("unexpected reminder row: %+v", row)
	}
	if row.Recipient != "invitee@example.com" {
		t.Fatalf("reminder recipient must be the invitation email only, got %q", row.Recipient)
	}
	if row.Subject != "" || row.Body != "" || row.Link != nil {
		t.Fatalf("reminder delivery row must not persist subject/body/link: %+v", row)
	}
	if strings.Contains(row.Recipient+row.Subject+row.Body+row.LastError, "SENTINEL") {
		t.Fatalf("reminder row must not contain token material: %+v", row)
	}

	summary, err := svc.ProcessDue(context.Background(), 10)
	if err != nil || summary.Sent != 1 {
		t.Fatalf("process reminder: summary=%+v err=%v", summary, err)
	}
	msgs := srv.captured()
	if len(msgs) != 1 {
		t.Fatalf("expected exactly 1 reminder email, got %d", len(msgs))
	}
	headers, body := decodeMockSMTPMessage(t, msgs[0])
	if !strings.Contains(headers, "To: invitee@example.com") {
		t.Fatalf("unexpected reminder To header: %q", headers)
	}
	if !strings.Contains(strings.ToLower(headers), "subject:") || !strings.Contains(headers, "Reminder") {
		t.Fatalf("reminder subject should indicate reminder: %q", headers)
	}
	wantLink := "https://portal.example.com/base/invite/tok-rem-SENTINEL-1"
	if !strings.Contains(body, wantLink) {
		t.Fatalf("expected reminder invite link %q in body: %q", wantLink, body)
	}
	if !strings.Contains(body, "Team Alpha") || !strings.Contains(body, "Inviter Name") {
		t.Fatalf("expected team/inviter names in reminder body: %q", body)
	}
	got := store.snapshotRows()[0]
	if got.Status != tables.ExternalNotificationStatusSent || got.Attempts != 1 || got.Subject != "" || got.Body != "" || got.Link != nil {
		t.Fatalf("sent reminder row must stay free of rendered content: %+v", got)
	}
	if strings.Contains(got.LastError, "SENTINEL") {
		t.Fatalf("last_error must not contain token: %q", got.LastError)
	}

	audits := store.snapshotAuditRows()
	if len(audits) != 1 {
		t.Fatalf("expected 1 reminder sent audit row, got %d", len(audits))
	}
	a := audits[0]
	if a.Action != "invitation.email.sent" || a.TargetType != "invitation" || a.TargetID == nil || *a.TargetID != "inv-rem-1" {
		t.Fatalf("unexpected reminder audit row: %+v", a)
	}
	auditText := a.Summary
	if a.AfterJSON != nil {
		auditText += " " + *a.AfterJSON
	}
	for _, bad := range []string{"tok-rem-SENTINEL-1", "SENTINEL", "invitee@example.com", "portal.example.com", "Team Alpha", "Inviter Name", "password"} {
		if strings.Contains(auditText, bad) {
			t.Fatalf("reminder audit leaked %q: %s", bad, auditText)
		}
	}
	if a.AfterJSON == nil || !strings.Contains(*a.AfterJSON, `"event_type":"invitation.reminder"`) || !strings.Contains(*a.AfterJSON, `"purpose":"team_invite"`) {
		t.Fatalf("reminder audit after missing safe fields: %v", a.AfterJSON)
	}
}

func TestTransactionalReminderDisabledZeroRowsAndWorkerSkipsTerminal(t *testing.T) {
	store := newFakeStore()
	store.teams["team-a"] = &tables.TableTeam{ID: "team-a", Name: "Team A"}
	seedInvitation(store, pendingTeamInvite("inv-rem-off", "tok-off"))

	// SMTP disabled => disabled result, zero delivery rows, zero network.
	svc := NewService(store, nil, nil)
	var dialCalls int32
	svc.SetSMTPTransport(func(context.Context, string, string) (net.Conn, error) {
		atomic.AddInt32(&dialCalls, 1)
		return nil, errors.New("should not dial")
	}, nil)
	st := svc.EnqueueInvitationEmail(context.Background(), EventInvitationReminder, "inv-rem-off")
	if st.Status != "disabled" || st.Reason != "smtp_disabled" {
		t.Fatalf("disabled reminder enqueue = %+v", st)
	}
	if len(store.snapshotRows()) != 0 || atomic.LoadInt32(&dialCalls) != 0 {
		t.Fatalf("disabled reminder must not create rows or dial")
	}

	// SMTP enabled but transactional_enabled=false => zero rows/network.
	cfg := transactionalConfig("https://portal.example.com")
	f := false
	cfg.TransactionalEnabled = &f
	svcOff := NewService(store, cfg, nil)
	st = svcOff.EnqueueInvitationEmail(context.Background(), EventInvitationReminder, "inv-rem-off")
	if st.Status != "disabled" || st.Reason != "transactional_disabled" {
		t.Fatalf("transactional-disabled reminder enqueue = %+v", st)
	}
	if len(store.snapshotRows()) != 0 {
		t.Fatalf("transactional-disabled reminder must not create rows")
	}

	// Reminder queued before expiry/revocation is skipped by the worker with no network/audit.
	cases := []struct {
		name   string
		mutate func(*tables.TableInvitation)
	}{
		{"expired after queue", func(inv *tables.TableInvitation) { inv.ExpiresAt = time.Now().UTC().Add(-time.Minute) }},
		{"accepted after queue", func(inv *tables.TableInvitation) { inv.Status = tables.InvitationStatusAccepted }},
		{"revoked after queue", func(inv *tables.TableInvitation) { inv.Status = tables.InvitationStatusRevoked }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := newFakeStore()
			s.teams["team-a"] = &tables.TableTeam{ID: "team-a", Name: "Team A"}
			seedInvitation(s, pendingTeamInvite("inv-rem-skip", "tok-skip"))
			svc := NewService(s, transactionalConfig("https://portal.example.com"), nil)
			var calls int32
			svc.SetSMTPTransport(func(context.Context, string, string) (net.Conn, error) {
				atomic.AddInt32(&calls, 1)
				return nil, errors.New("should not dial")
			}, nil)
			st := svc.EnqueueInvitationEmail(context.Background(), EventInvitationReminder, "inv-rem-skip")
			if st.Status != tables.ExternalNotificationStatusQueued {
				t.Fatalf("enqueue reminder: %+v", st)
			}
			s.mu.Lock()
			tc.mutate(s.invitations["inv-rem-skip"])
			s.mu.Unlock()
			summary, err := svc.ProcessDue(context.Background(), 10)
			if err != nil || summary.Disabled != 1 || summary.Sent != 0 {
				t.Fatalf("expected disabled skip: summary=%+v err=%v", summary, err)
			}
			if atomic.LoadInt32(&calls) != 0 {
				t.Fatalf("expired/terminal reminder must not dial SMTP")
			}
			if len(s.snapshotAuditRows()) != 0 {
				t.Fatalf("skipped reminder must not emit audit rows")
			}
		})
	}
}
