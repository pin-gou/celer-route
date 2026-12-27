package handlers

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/pin-gou/celer-route/core/schemas"
	"github.com/pin-gou/celer-route/framework/configstore"
	"github.com/pin-gou/celer-route/framework/configstore/tables"
	"github.com/pin-gou/celer-route/framework/extnotify"
	"github.com/valyala/fasthttp"
)

type handlerFakeEnqueuer struct {
	calls int32
}

func (e *handlerFakeEnqueuer) EnqueuePartitioned(context.Context, string, string, string, string, string) error {
	atomic.AddInt32(&e.calls, 1)
	return nil
}

func adminInvitationCtx(teamID, invID, method, uri, body string) *fasthttp.RequestCtx {
	ctx := channelsTestCtx(method, uri, body)
	if teamID != "" {
		ctx.SetUserValue("team_id", teamID)
	}
	if invID != "" {
		ctx.SetUserValue("inv_id", invID)
	}
	return ctx
}

func decodeBodyMap(t *testing.T, ctx *fasthttp.RequestCtx) map[string]any {
	t.Helper()
	var out map[string]any
	if err := json.Unmarshal(ctx.Response.Body(), &out); err != nil {
		t.Fatalf("decode response %s: %v", ctx.Response.Body(), err)
	}
	return out
}

func transactionalTestConfig(baseURL string) *extnotify.Config {
	return (&extnotify.Config{
		SMTP: &extnotify.SMTPConfig{
			Enabled: true, Host: "smtp.example.com", Port: 587, From: "alerts@example.com",
			Username:        "bot",
			Password:        schemas.NewSecretVar("SENTINEL_SMTP_PASSWORD"),
			AdminRecipients: []string{"alert-admin@example.com"},
		},
		PublicBaseURL: baseURL,
	}).Normalize()
}

func listDeliveryRows(t *testing.T, store configstore.ConfigStore, params configstore.ExternalNotificationDeliveriesQueryParams) []tables.TableExternalNotificationDelivery {
	t.Helper()
	rows, _, err := store.ListExternalNotificationDeliveries(context.Background(), params)
	if err != nil {
		t.Fatalf("list deliveries: %v", err)
	}
	return rows
}

func TestTransactionalEmailDefaultDisabledInvitationAndPasswordReset(t *testing.T) {
	store, _ := seedTeamWorkspaceFixture(t)
	rec := &auditRecordingLogger{}
	prevLogger := logger
	SetLogger(rec)
	t.Cleanup(func() { SetLogger(prevLogger) })

	svc := extnotify.NewService(store, nil, rec)
	enq := &handlerFakeEnqueuer{}
	svc.SetEnqueuer(enq)
	var dialCalls int32
	svc.SetSMTPTransport(func(context.Context, string, string) (net.Conn, error) {
		atomic.AddInt32(&dialCalls, 1)
		return nil, fmt.Errorf("should not dial")
	}, nil)

	h := NewInvitationHandler(store, nil)
	h.SetNotificationService(svc)

	ctx := adminInvitationCtx("team-a", "", fasthttp.MethodPost, "/api/governance/teams/team-a/invitations",
		`{"email":"disabled-invite@example.com","role":"member"}`)
	h.createInvitation(ctx)
	if ctx.Response.StatusCode() != fasthttp.StatusCreated {
		t.Fatalf("create invitation: want 201 got %d body=%s", ctx.Response.StatusCode(), ctx.Response.Body())
	}
	resp := decodeBodyMap(t, ctx)
	if resp["email_status"] != "disabled" {
		t.Fatalf("expected disabled email_status, got %v body=%s", resp["email_status"], ctx.Response.Body())
	}
	invView := resp["invitation"].(map[string]any)
	if invView["email_status"] != "disabled" {
		t.Fatalf("invitation view missing disabled email_status: %v", invView)
	}
	if resp["token"] == "" || resp["link"] == nil {
		t.Fatalf("copy fallback token/link must remain: %v", resp)
	}

	// List also reports disabled and writes no delivery rows.
	listCtx := invitationListCtx("team-a", "")
	h.listInvitations(listCtx)
	listResp := decodeBodyMap(t, listCtx)
	listRows := listResp["invitations"].([]any)
	if len(listRows) != 1 || listRows[0].(map[string]any)["email_status"] != "disabled" {
		t.Fatalf("list should include disabled email status: %s", listCtx.Response.Body())
	}
	if rows := listDeliveryRows(t, store, configstore.ExternalNotificationDeliveriesQueryParams{}); len(rows) != 0 {
		t.Fatalf("disabled email must create no delivery rows, got %+v", rows)
	}
	if atomic.LoadInt32(&enq.calls) != 0 || atomic.LoadInt32(&dialCalls) != 0 {
		t.Fatalf("disabled email must not enqueue or dial: enq=%d dial=%d", enq.calls, dialCalls)
	}

	// Admin password reset token reports disabled and creates no delivery row.
	um := NewUserManagementHandler(store)
	um.SetNotificationService(svc)
	uc := channelsTestCtx(fasthttp.MethodPost, "/api/governance/users/u-admin/reset-password-token", "")
	uc.SetUserValue("user_id", "u-admin")
	um.resetPasswordToken(uc)
	if uc.Response.StatusCode() != fasthttp.StatusCreated {
		t.Fatalf("reset token: want 201 got %d body=%s", uc.Response.StatusCode(), uc.Response.Body())
	}
	uresp := decodeBodyMap(t, uc)
	if uresp["email_status"] != "disabled" {
		t.Fatalf("reset token expected disabled email_status: %s", uc.Response.Body())
	}
	if uresp["token"] == "" || !strings.HasPrefix(fmt.Sprint(uresp["link"]), "/reset-password/") {
		t.Fatalf("reset token copy fallback must remain: %v", uresp)
	}
	if rows := listDeliveryRows(t, store, configstore.ExternalNotificationDeliveriesQueryParams{}); len(rows) != 0 {
		t.Fatalf("disabled reset email must create no delivery rows, got %+v", rows)
	}
	auditRows, _, err := store.ListAuditLogs(context.Background(), configstore.AuditLogQueryParams{Action: "invitation.email.sent"})
	if err != nil || len(auditRows) != 0 {
		t.Fatalf("no email audit should be written when disabled: %+v err=%v", auditRows, err)
	}
}

func TestTransactionalEmailEnabledEnqueueStatusAndSupersede(t *testing.T) {
	store, _ := seedTeamWorkspaceFixture(t)
	rec := &auditRecordingLogger{}
	prevLogger := logger
	SetLogger(rec)
	t.Cleanup(func() { SetLogger(prevLogger) })

	cfg := transactionalTestConfig("https://portal.example.com/base/")
	svc := extnotify.NewService(store, cfg, rec)
	enq := &handlerFakeEnqueuer{}
	svc.SetEnqueuer(enq)
	var dialCalls int32
	svc.SetSMTPTransport(func(context.Context, string, string) (net.Conn, error) {
		atomic.AddInt32(&dialCalls, 1)
		return nil, fmt.Errorf("enqueue path must not dial")
	}, nil)

	// Team workspace create queues one transactional row.
	twh := NewTeamWorkspaceHandler(store, nil)
	twh.SetNotificationService(svc)
	ctx := teamWorkspaceCtx("u-owner", "team-a", fasthttp.MethodPost, "/api/member/teams/team-a/invitations",
		`{"email":"invitee@example.com","role":"admin"}`)
	twh.createInvitation(ctx)
	if ctx.Response.StatusCode() != fasthttp.StatusCreated {
		t.Fatalf("create: want 201 got %d body=%s", ctx.Response.StatusCode(), ctx.Response.Body())
	}
	bodyStr := string(ctx.Response.Body())
	for _, bad := range []string{"SENTINEL_SMTP_PASSWORD", "portal.example.com", "alert-admin@example.com"} {
		if strings.Contains(bodyStr, bad) {
			t.Fatalf("create response leaked %q: %s", bad, bodyStr)
		}
	}
	resp := decodeBodyMap(t, ctx)
	if resp["email_status"] != "queued" {
		t.Fatalf("expected queued email_status: %s", bodyStr)
	}
	delivery := resp["email_delivery"].(map[string]any)
	if delivery["status"] != "queued" || delivery["event_type"] != extnotify.EventInvitationTeamInvite || delivery["delivery_id"] == "" {
		t.Fatalf("unexpected email_delivery: %v", delivery)
	}
	inv := resp["invitation"].(map[string]any)
	invID := fmt.Sprint(inv["id"])
	if inv["email_status"] != "queued" {
		t.Fatalf("invitation view email_status missing: %v", inv)
	}
	if resp["token"] == "" || !strings.HasPrefix(fmt.Sprint(resp["link"]), "/invite/") {
		t.Fatalf("existing token/link fields must remain: %v", resp)
	}
	if atomic.LoadInt32(&enq.calls) != 1 || atomic.LoadInt32(&dialCalls) != 0 {
		t.Fatalf("enqueue should schedule one async job without SMTP dial: enq=%d dial=%d", enq.calls, dialCalls)
	}
	rows := listDeliveryRows(t, store, configstore.ExternalNotificationDeliveriesQueryParams{EventID: invID})
	if len(rows) != 1 {
		t.Fatalf("expected 1 delivery row, got %d", len(rows))
	}
	row := rows[0]
	if row.Recipient != "invitee@example.com" || row.Channel != "smtp" || row.EventType != extnotify.EventInvitationTeamInvite {
		t.Fatalf("unexpected delivery row: %+v", row)
	}
	if row.Subject != "" || row.Body != "" || row.Link != nil {
		t.Fatalf("delivery row must not store subject/body/link: %+v", row)
	}
	if strings.Contains(row.Subject+row.Body+row.LastError+row.Recipient, fmt.Sprint(inv["token"])) {
		t.Fatalf("delivery row must not contain invitation token")
	}

	// List shows queued status for the invitation.
	listCtx := teamWorkspaceCtx("u-owner", "team-a", fasthttp.MethodGet, "/api/member/teams/team-a/invitations", "")
	twh.listInvitations(listCtx)
	listResp := decodeBodyMap(t, listCtx)
	listRows := listResp["invitations"].([]any)
	if len(listRows) != 1 || listRows[0].(map[string]any)["email_status"] != "queued" {
		t.Fatalf("list should include queued email status: %s", listCtx.Response.Body())
	}

	// Resend supersedes the old queued row and queues a new one with the rotated token.
	resendCtx := teamWorkspaceCtx("u-owner", "team-a", fasthttp.MethodPost, "/api/member/teams/team-a/invitations/"+invID+"/resend", "")
	resendCtx.SetUserValue("inv_id", invID)
	twh.resendInvitation(resendCtx)
	if resendCtx.Response.StatusCode() != fasthttp.StatusOK {
		t.Fatalf("resend: want 200 got %d body=%s", resendCtx.Response.StatusCode(), resendCtx.Response.Body())
	}
	rresp := decodeBodyMap(t, resendCtx)
	if rresp["email_status"] != "queued" {
		t.Fatalf("resend expected queued: %s", resendCtx.Response.Body())
	}
	rDelivery := rresp["email_delivery"].(map[string]any)
	if rDelivery["delivery_id"] == delivery["delivery_id"] {
		t.Fatalf("resend should create a new delivery row: %v", rDelivery)
	}
	rows = listDeliveryRows(t, store, configstore.ExternalNotificationDeliveriesQueryParams{EventID: invID})
	if len(rows) != 2 {
		t.Fatalf("expected 2 delivery rows after resend, got %d", len(rows))
	}
	var supersededCount, queuedCount int
	for _, r := range rows {
		if r.Status == tables.ExternalNotificationStatusDisabled && strings.Contains(r.LastError, "superseded") {
			supersededCount++
		}
		if r.Status == tables.ExternalNotificationStatusQueued {
			queuedCount++
		}
		if strings.Contains(r.Subject+r.Body+r.LastError+r.Recipient, fmt.Sprint(rresp["token"])) {
			t.Fatalf("delivery row leaked new token")
		}
	}
	if supersededCount != 1 || queuedCount != 1 {
		t.Fatalf("expected one superseded + one queued row, got superseded=%d queued=%d rows=%+v", supersededCount, queuedCount, rows)
	}
	if atomic.LoadInt32(&enq.calls) != 2 {
		t.Fatalf("expected 2 async enqueues (create+resend), got %d", enq.calls)
	}

	// Admin password reset queues a password_reset delivery row with purpose isolation.
	um := NewUserManagementHandler(store)
	um.SetNotificationService(svc)
	uc := channelsTestCtx(fasthttp.MethodPost, "/api/governance/users/u-admin/reset-password-token", "")
	uc.SetUserValue("user_id", "u-admin")
	um.resetPasswordToken(uc)
	if uc.Response.StatusCode() != fasthttp.StatusCreated {
		t.Fatalf("reset token: want 201 got %d body=%s", uc.Response.StatusCode(), uc.Response.Body())
	}
	ubody := string(uc.Response.Body())
	for _, bad := range []string{"SENTINEL_SMTP_PASSWORD", "portal.example.com", "alert-admin@example.com"} {
		if strings.Contains(ubody, bad) {
			t.Fatalf("reset response leaked %q: %s", bad, ubody)
		}
	}
	uresp := decodeBodyMap(t, uc)
	if uresp["email_status"] != "queued" {
		t.Fatalf("reset expected queued: %s", ubody)
	}
	udelivery := uresp["email_delivery"].(map[string]any)
	if udelivery["event_type"] != extnotify.EventInvitationPasswordReset || udelivery["delivery_id"] == "" {
		t.Fatalf("unexpected reset email_delivery: %v", udelivery)
	}
	resetRows := listDeliveryRows(t, store, configstore.ExternalNotificationDeliveriesQueryParams{EventType: extnotify.EventInvitationPasswordReset})
	if len(resetRows) != 1 {
		t.Fatalf("expected 1 reset delivery row, got %d", len(resetRows))
	}
	if resetRows[0].Recipient != "admin@example.com" || resetRows[0].TeamID != nil {
		t.Fatalf("unexpected reset recipient/team: %+v", resetRows[0])
	}
	if resetRows[0].Subject != "" || resetRows[0].Body != "" || resetRows[0].Link != nil {
		t.Fatalf("reset row must not store content: %+v", resetRows[0])
	}
	if strings.Contains(resetRows[0].Subject+resetRows[0].Body+resetRows[0].LastError+resetRows[0].Recipient, fmt.Sprint(uresp["token"])) {
		t.Fatalf("reset delivery row leaked token")
	}
	if atomic.LoadInt32(&dialCalls) != 0 {
		t.Fatalf("handler enqueue path must never dial SMTP")
	}
	// No SMTP credential/token in process logs.
	logs := strings.ToLower(strings.Join(rec.infos, "\n") + strings.Join(rec.warns, "\n"))
	for _, bad := range []string{"sentinel_smtp_password", fmt.Sprint(inv["token"])} {
		if strings.Contains(logs, strings.ToLower(bad)) {
			t.Fatalf("process log leaked %q", bad)
		}
	}

	// Delivery history API can distinguish transactional event types and does
	// not expose subject/link/body/token for transactional rows.
	nc := NewNotificationChannelsHandler(store, svc)
	histCtx := channelsTestCtx(fasthttp.MethodGet, "/api/notifications/deliveries?event_type=invitation.team_invite", "")
	nc.listDeliveries(histCtx)
	if histCtx.Response.StatusCode() != fasthttp.StatusOK {
		t.Fatalf("deliveries: want 200 got %d body=%s", histCtx.Response.StatusCode(), histCtx.Response.Body())
	}
	hresp := decodeBodyMap(t, histCtx)
	items := hresp["deliveries"].([]any)
	if len(items) != 2 {
		t.Fatalf("expected 2 invitation.team_invite deliveries, got %d body=%s", len(items), histCtx.Response.Body())
	}
	for _, raw := range items {
		item := raw.(map[string]any)
		if item["transactional"] != true {
			t.Fatalf("expected transactional marker: %v", item)
		}
		for _, forbidden := range []string{"subject", "body", "link"} {
			if _, exists := item[forbidden]; exists {
				t.Fatalf("transactional delivery history leaked %q: %v", forbidden, item)
			}
		}
	}
	if strings.Contains(string(histCtx.Response.Body()), fmt.Sprint(inv["token"])) ||
		strings.Contains(string(histCtx.Response.Body()), fmt.Sprint(rresp["token"])) {
		t.Fatalf("delivery history leaked invitation token: %s", histCtx.Response.Body())
	}
}

func TestNotificationChannelsStatusTransactionalRedaction(t *testing.T) {
	store, _ := seedTeamWorkspaceFixture(t)

	// Default disabled status includes safe transactional readiness metadata.
	disabledSvc := extnotify.NewService(store, nil, nil)
	disabledHandler := NewNotificationChannelsHandler(store, disabledSvc)
	dctx := channelsTestCtx(fasthttp.MethodGet, "/api/notifications/channels/status", "")
	disabledHandler.channelsStatus(dctx)
	dresp := decodeBodyMap(t, dctx)
	dtr := dresp["transactional"].(map[string]any)
	if dtr["status"] != "disabled" || dtr["enabled"] != false || dtr["configured"] != false || dtr["reason"] != "smtp_disabled" {
		t.Fatalf("default transactional status unexpected: %v", dtr)
	}

	// SMTP enabled without public_base_url -> not_configured (alert email still valid).
	noBaseCfg := transactionalTestConfig("")
	noBaseSvc := extnotify.NewService(store, noBaseCfg, nil)
	if noBaseSvc.Config().SMTPEnabled() != true {
		t.Fatal("smtp should still be enabled without public_base_url")
	}
	if noBaseSvc.TransactionalStatus().Status != "not_configured" || noBaseSvc.TransactionalStatus().Reason != "public_base_url_missing" {
		t.Fatalf("missing base URL status: %+v", noBaseSvc.TransactionalStatus())
	}

	cfg := transactionalTestConfig("https://portal.example.com/private-prefix")
	svc := extnotify.NewService(store, cfg, nil)
	h := NewNotificationChannelsHandler(store, svc)
	ctx := channelsTestCtx(fasthttp.MethodGet, "/api/notifications/channels/status", "")
	h.channelsStatus(ctx)
	if ctx.Response.StatusCode() != fasthttp.StatusOK {
		t.Fatalf("status: %d body=%s", ctx.Response.StatusCode(), ctx.Response.Body())
	}
	body := string(ctx.Response.Body())
	for _, bad := range []string{"SENTINEL", "private-prefix", "SENTINEL_SMTP_PASSWORD", "password_reset"} {
		if strings.Contains(strings.ToLower(body), strings.ToLower(bad)) {
			t.Fatalf("status leaked %q: %s", bad, body)
		}
	}
	resp := decodeBodyMap(t, ctx)
	tr := resp["transactional"].(map[string]any)
	if tr["status"] != "enabled" || tr["configured"] != true || tr["public_base_url_host"] != "portal.example.com" || tr["public_base_url_configured"] != true {
		t.Fatalf("unexpected transactional status payload: %v", tr)
	}
}

func TestTransactionalEmailAuditActionsChecklistAndForbiddenFields(t *testing.T) {
	src, err := filepath.Abs(filepath.Join("..", "..", "..", "framework", "extnotify", "transactional.go"))
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(src)
	if err != nil {
		t.Fatalf("read transactional.go: %v", err)
	}
	s := string(raw)
	for _, want := range []string{`"invitation.email.sent"`, `"invitation.email.failed"`, "CreateAuditLog", "AuditActorTypeSystem"} {
		if !strings.Contains(s, want) {
			t.Fatalf("transactional.go missing %q", want)
		}
	}
	// Forbidden audit whitelist fields remain absent.
	for _, forbidden := range []string{"link", "subject", "body", "recipient", "email_body", "email_subject", "base_url", "invitation_token"} {
		if _, exists := auditAllowedFields[forbidden]; exists {
			t.Fatalf("audit whitelist must not allow %q", forbidden)
		}
	}
	for _, safe := range []string{"attempts", "event_type", "delivery_id", "last_error"} {
		if _, exists := auditAllowedFields[safe]; !exists {
			t.Fatalf("audit whitelist missing safe field %q", safe)
		}
	}
}
