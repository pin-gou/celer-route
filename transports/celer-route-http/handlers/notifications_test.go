package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/pin-gou/celer-route/core/schemas"
	"github.com/pin-gou/celer-route/framework/configstore"
	"github.com/pin-gou/celer-route/framework/configstore/tables"
	"github.com/valyala/fasthttp"
)

func notificationTestCtx(userID, method, uri, body string) *fasthttp.RequestCtx {
	var req fasthttp.Request
	req.Header.SetMethod(method)
	req.SetRequestURI(uri)
	if body != "" {
		req.SetBodyString(body)
		req.Header.SetContentType("application/json")
	}
	ctx := &fasthttp.RequestCtx{}
	ctx.Init(&req, &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 12345}, nil)
	if userID != "" {
		ctx.SetUserValue(schemas.BifrostContextKeyMemberUserID, userID)
	}
	return ctx
}

func decodeNotificationJSON(t *testing.T, ctx *fasthttp.RequestCtx) map[string]any {
	t.Helper()
	var out map[string]any
	if err := json.Unmarshal(ctx.Response.Body(), &out); err != nil {
		t.Fatalf("decode response %s: %v", ctx.Response.Body(), err)
	}
	return out
}

func seedNotificationRow(t *testing.T, store configstore.ConfigStore, row *tables.TableNotification) {
	t.Helper()
	if err := store.CreateNotification(context.Background(), row); err != nil {
		t.Fatalf("create notification: %v", err)
	}
}

func listMemberNotifs(t *testing.T, store configstore.ConfigStore, userID string) []tables.TableNotification {
	t.Helper()
	rows, _, err := store.ListNotifications(context.Background(), configstore.NotificationListParams{
		Audience: tables.NotificationAudienceUser,
		UserID:   userID,
		Limit:    200,
	})
	if err != nil {
		t.Fatalf("list notifications for %s: %v", userID, err)
	}
	return rows
}

func listAdminNotifs(t *testing.T, store configstore.ConfigStore) []tables.TableNotification {
	t.Helper()
	rows, _, err := store.ListNotifications(context.Background(), configstore.NotificationListParams{
		Audience: tables.NotificationAudienceAdmin,
		Limit:    200,
	})
	if err != nil {
		t.Fatalf("list admin notifications: %v", err)
	}
	return rows
}

func TestNotificationsHandlerMemberAdminIsolationAndReadState(t *testing.T) {
	store, _ := seedTeamWorkspaceFixture(t)
	h := NewNotificationsHandler(store)

	seedNotificationRow(t, store, &tables.TableNotification{
		ID: "n-m1", Audience: tables.NotificationAudienceUser, UserID: strPtrTest("u-member"), TeamID: strPtrTest("team-a"),
		Kind: "key_request.approved", Title: "member one", Link: strPtrTest("/member/requests"), CreatedAt: time.Now().UTC().Add(-2 * time.Minute),
	})
	seedNotificationRow(t, store, &tables.TableNotification{
		ID: "n-m2", Audience: tables.NotificationAudienceUser, UserID: strPtrTest("u-member"), TeamID: strPtrTest("team-a"),
		Kind: "quota.updated", Title: "member two", Link: strPtrTest("/member/usage"), CreatedAt: time.Now().UTC().Add(-time.Minute),
	})
	seedNotificationRow(t, store, &tables.TableNotification{
		ID: "n-o1", Audience: tables.NotificationAudienceUser, UserID: strPtrTest("u-owner"),
		Kind: "key_request.submitted", Title: "owner one", CreatedAt: time.Now().UTC().Add(-time.Minute),
	})
	seedNotificationRow(t, store, &tables.TableNotification{
		ID: "n-admin1", Audience: tables.NotificationAudienceAdmin, Kind: "alert.triggered",
		Title: "admin one", Link: strPtrTest("/workspace/alerting"), CreatedAt: time.Now().UTC(),
	})

	// Member list only returns caller's audience=user rows.
	ctx := notificationTestCtx("u-member", fasthttp.MethodGet, "/api/member/notifications", "")
	h.memberList(ctx)
	if ctx.Response.StatusCode() != fasthttp.StatusOK {
		t.Fatalf("member list: want 200 got %d body=%s", ctx.Response.StatusCode(), ctx.Response.Body())
	}
	resp := decodeNotificationJSON(t, ctx)
	items, _ := resp["items"].([]any)
	if len(items) != 2 {
		t.Fatalf("member list must contain exactly u-member's 2 rows, got %d: %s", len(items), ctx.Response.Body())
	}
	if resp["total"].(float64) != 2 || resp["unread_count"].(float64) != 2 {
		t.Fatalf("unexpected counts: %s", ctx.Response.Body())
	}
	for _, raw := range items {
		item := raw.(map[string]any)
		if item["user_id"] != "u-member" || item["audience"] != tables.NotificationAudienceUser {
			t.Fatalf("member list leaked another scope: %v", item)
		}
		if _, ok := item["read_at"]; !ok {
			t.Fatalf("read_at must be present (null when unread): %v", item)
		}
		if _, ok := item["created_at"]; !ok {
			t.Fatalf("created_at missing: %v", item)
		}
	}

	// unread_only filter.
	ctx = notificationTestCtx("u-member", fasthttp.MethodGet, "/api/member/notifications?unread_only=true&limit=1&offset=0", "")
	h.memberList(ctx)
	resp = decodeNotificationJSON(t, ctx)
	if resp["total"].(float64) != 2 || len(resp["items"].([]any)) != 1 {
		t.Fatalf("unread_only/pagination mismatch: %s", ctx.Response.Body())
	}

	// Lightweight unread count endpoint.
	ctx = notificationTestCtx("u-member", fasthttp.MethodGet, "/api/member/notifications/unread-count", "")
	h.memberUnreadCount(ctx)
	if ctx.Response.StatusCode() != fasthttp.StatusOK || decodeNotificationJSON(t, ctx)["unread_count"].(float64) != 2 {
		t.Fatalf("member unread count mismatch: %s", ctx.Response.Body())
	}

	// Mark read: own succeeds; other user/admin/missing uniformly 404.
	ctx = notificationTestCtx("u-member", fasthttp.MethodPost, "/api/member/notifications/n-m1/read", "")
	ctx.SetUserValue("id", "n-m1")
	h.memberMarkRead(ctx)
	if ctx.Response.StatusCode() != fasthttp.StatusOK {
		t.Fatalf("mark own read: want 200 got %d body=%s", ctx.Response.StatusCode(), ctx.Response.Body())
	}
	for _, id := range []string{"n-o1", "n-admin1", "does-not-exist"} {
		ctx = notificationTestCtx("u-member", fasthttp.MethodPost, "/api/member/notifications/"+id+"/read", "")
		ctx.SetUserValue("id", id)
		h.memberMarkRead(ctx)
		if ctx.Response.StatusCode() != fasthttp.StatusNotFound {
			t.Fatalf("mark %s read: want 404 got %d", id, ctx.Response.StatusCode())
		}
	}
	ctx = notificationTestCtx("u-member", fasthttp.MethodGet, "/api/member/notifications/unread-count", "")
	h.memberUnreadCount(ctx)
	if decodeNotificationJSON(t, ctx)["unread_count"].(float64) != 1 {
		t.Fatalf("unread count after single read: %s", ctx.Response.Body())
	}

	// Mark-all only touches the caller's unread rows.
	ctx = notificationTestCtx("u-member", fasthttp.MethodPost, "/api/member/notifications/read-all", "")
	h.memberMarkAllRead(ctx)
	if ctx.Response.StatusCode() != fasthttp.StatusOK {
		t.Fatalf("member read-all: %d body=%s", ctx.Response.StatusCode(), ctx.Response.Body())
	}
	if decodeNotificationJSON(t, ctx)["updated"].(float64) != 1 {
		t.Fatalf("member read-all updated count mismatch: %s", ctx.Response.Body())
	}
	ownerRows := listMemberNotifs(t, store, "u-owner")
	if len(ownerRows) != 1 || ownerRows[0].ReadAt != nil {
		t.Fatalf("other user's notification must remain unread: %+v", ownerRows)
	}

	// Missing session is 401.
	ctx = notificationTestCtx("", fasthttp.MethodGet, "/api/member/notifications", "")
	h.memberList(ctx)
	if ctx.Response.StatusCode() != fasthttp.StatusUnauthorized {
		t.Fatalf("missing member session: want 401 got %d", ctx.Response.StatusCode())
	}

	// Admin list only returns audience=admin rows; admin cannot mark member rows.
	adminNotifs := NewNotificationsHandler(store)
	ctx = notificationTestCtx("", fasthttp.MethodGet, "/api/notifications", "")
	adminNotifs.adminList(ctx)
	if ctx.Response.StatusCode() != fasthttp.StatusOK {
		t.Fatalf("admin list: %d body=%s", ctx.Response.StatusCode(), ctx.Response.Body())
	}
	resp = decodeNotificationJSON(t, ctx)
	if resp["total"].(float64) != 1 || resp["unread_count"].(float64) != 1 {
		t.Fatalf("admin list leaked/miscounted: %s", ctx.Response.Body())
	}
	adminItem := resp["items"].([]any)[0].(map[string]any)
	if adminItem["id"] != "n-admin1" || adminItem["audience"] != tables.NotificationAudienceAdmin {
		t.Fatalf("admin list returned wrong row: %v", adminItem)
	}
	ctx = notificationTestCtx("", fasthttp.MethodGet, "/api/notifications/unread-count", "")
	adminNotifs.adminUnreadCount(ctx)
	if decodeNotificationJSON(t, ctx)["unread_count"].(float64) != 1 {
		t.Fatalf("admin unread count mismatch: %s", ctx.Response.Body())
	}
	ctx = notificationTestCtx("", fasthttp.MethodPost, "/api/notifications/n-m1/read", "")
	ctx.SetUserValue("id", "n-m1")
	adminNotifs.adminMarkRead(ctx)
	if ctx.Response.StatusCode() != fasthttp.StatusNotFound {
		t.Fatalf("admin marking member row: want 404 got %d", ctx.Response.StatusCode())
	}
	ctx = notificationTestCtx("", fasthttp.MethodPost, "/api/notifications/n-admin1/read", "")
	ctx.SetUserValue("id", "n-admin1")
	adminNotifs.adminMarkRead(ctx)
	if ctx.Response.StatusCode() != fasthttp.StatusOK {
		t.Fatalf("admin mark own row: want 200 got %d", ctx.Response.StatusCode())
	}
	ctx = notificationTestCtx("", fasthttp.MethodPost, "/api/notifications/read-all", "")
	adminNotifs.adminMarkAllRead(ctx)
	if ctx.Response.StatusCode() != fasthttp.StatusOK {
		t.Fatalf("admin read-all: %d", ctx.Response.StatusCode())
	}
	if len(listMemberNotifs(t, store, "u-member")) != 2 {
		t.Fatalf("admin read-all must not touch member rows")
	}
}

func TestNotificationLinkValidationAndSecretScrubbing(t *testing.T) {
	safe := []string{
		"/member/requests",
		"/member/invitations",
		"/member/teams/team-a",
		"/member/keys",
		"/member/usage",
		"/workspace/alerting",
		"/workspace/governance/key-requests",
	}
	for _, link := range safe {
		if !isSafeInternalNotificationLink(link) {
			t.Fatalf("expected safe link %q", link)
		}
	}
	unsafe := []string{
		"",
		"member/requests",
		"https://evil.example/phish",
		"http://evil.example/x",
		"//evil.example/x",
		"javascript:alert(1)",
		"data:text/html,<script>alert(1)</script>",
		"vbscript:msgbox(1)",
		"/member/requests?token=SENTINEL",
		"/member/requests?x=1",
		"/member/requests#frag",
		"/\\evil.example",
		"/member requests",
		"/member/requests\nX-Injected: 1",
	}
	for _, link := range unsafe {
		if isSafeInternalNotificationLink(link) {
			t.Fatalf("expected unsafe link to be rejected: %q", link)
		}
		if got := sanitizeNotificationLink(link); got != nil {
			t.Fatalf("sanitizeNotificationLink(%q) = %q, want nil", link, *got)
		}
	}

	now := time.Now().UTC()
	row := buildNotificationRow(notificationEvent{
		Audience: tables.NotificationAudienceUser,
		UserID:   "u-1",
		Kind:     "test.kind",
		Title:    "password=SENTINEL_PW token=SENTINEL_TOKEN",
		Body:     "sk-SENTINELKEY123 secret=SENTINEL_SECRET api_key=SENTINEL_APIKEY",
		Link:     "https://evil.example/x",
	}, now)
	if row == nil {
		t.Fatal("expected row to be built with sanitized content")
	}
	if row.Link != nil {
		t.Fatalf("unsafe link must be dropped, got %q", *row.Link)
	}
	combined := strings.ToLower(row.Title + " " + row.Body)
	for _, sentinel := range []string{"sentinel_pw", "sentinel_token", "sentinelkey123", "sentinel_secret", "sentinel_apikey", "password", "token", "secret"} {
		if strings.Contains(combined, sentinel) {
			t.Fatalf("sanitized notification still contains %q: title=%q body=%q", sentinel, row.Title, row.Body)
		}
	}
	// Valid link is preserved and overlong text is truncated on a UTF-8 boundary.
	row = buildNotificationRow(notificationEvent{
		Audience: tables.NotificationAudienceUser,
		UserID:   "u-1",
		Kind:     "test.kind",
		Title:    strings.Repeat("a", 400),
		Body:     strings.Repeat("b", 5000),
		Link:     "/member/requests",
	}, now)
	if row == nil || row.Link == nil || *row.Link != "/member/requests" {
		t.Fatalf("valid link not preserved: %+v", row)
	}
	if len(row.Title) > notificationTitleMaxLen || len(row.Body) > notificationBodyMaxLen {
		t.Fatalf("notification text not truncated: title=%d body=%d", len(row.Title), len(row.Body))
	}
	// A bare sensitive keyword or adjacent value collapses the whole field.
	row = buildNotificationRow(notificationEvent{
		Audience: tables.NotificationAudienceUser,
		UserID:   "u-1",
		Kind:     "test.kind",
		Title:    "my password is SENTINEL_ADJACENT",
		Body:     "the secret value SENTINEL_BODY must not leak",
	}, now)
	if row == nil {
		t.Fatal("expected redacted row")
	}
	if strings.Contains(strings.ToLower(row.Title+row.Body), "sentinel") {
		t.Fatalf("adjacent sentinel leaked: title=%q body=%q", row.Title, row.Body)
	}

	// Persisted row never contains the sentinel values.
	store, _ := seedTeamWorkspaceFixture(t)
	persistNotificationBestEffort(context.Background(), store, notificationEvent{
		Audience: tables.NotificationAudienceUser,
		UserID:   "u-member",
		Kind:     "test.sentinel",
		Title:    "token=SENTINEL_TOKEN",
		Body:     "password=SENTINEL_PW with sk-SENTINELKEY123",
		Link:     "javascript:alert(1)",
	})
	rows := listMemberNotifs(t, store, "u-member")
	if len(rows) != 1 {
		t.Fatalf("expected 1 persisted notification, got %d", len(rows))
	}
	if strings.Contains(strings.ToLower(rows[0].Title+rows[0].Body), "sentinel") {
		t.Fatalf("sentinel leaked into stored notification: %+v", rows[0])
	}
	if rows[0].Link != nil {
		t.Fatalf("unsafe link persisted: %q", *rows[0].Link)
	}
}

func TestNotificationEventSourcesKeyRequests(t *testing.T) {
	store, workspace := seedTeamWorkspaceFixture(t)
	ctxBg := context.Background()
	kr := &KeyRequestHandler{store: store}

	submit := func(userID, kind, teamID, purpose string, extra string) string {
		body := `{"kind":"` + kind + `","purpose":"` + purpose + `","team_id":"` + teamID + `"`
		if extra != "" {
			body += "," + extra
		}
		body += "}"
		ctx := notificationTestCtx(userID, fasthttp.MethodPost, "/api/member/key-requests", body)
		kr.submit(ctx)
		if ctx.Response.StatusCode() != fasthttp.StatusCreated {
			t.Fatalf("submit %s by %s: want 201 got %d body=%s", kind, userID, ctx.Response.StatusCode(), ctx.Response.Body())
		}
		resp := decodeNotificationJSON(t, ctx)
		req := resp["key_request"].(map[string]any)
		return req["id"].(string)
	}

	// join_team -> active team owner/admin notified (applicant excluded anyway).
	joinID := submit("u-new", tables.KeyRequestKindJoinTeam, "team-a", "need access SENTINEL_PURPOSE password=SENTINEL_PW", "")
	for _, manager := range []string{"u-owner", "u-admin"} {
		rows := listMemberNotifs(t, store, manager)
		if len(rows) != 1 {
			t.Fatalf("manager %s should get 1 join_team submit notification, got %d", manager, len(rows))
		}
		n := rows[0]
		if n.Kind != notificationKindKeyRequestSubmitted || n.TeamID == nil || *n.TeamID != "team-a" {
			t.Fatalf("unexpected manager notification: %+v", n)
		}
		if n.Link == nil || *n.Link != "/member/teams/team-a" {
			t.Fatalf("manager link mismatch: %+v", n.Link)
		}
		if strings.Contains(strings.ToLower(n.Title+n.Body), "sentinel") || strings.Contains(strings.ToLower(n.Title+n.Body), "password") {
			t.Fatalf("request purpose sentinel leaked into notification: %+v", n)
		}
	}
	if rows := listMemberNotifs(t, store, "u-member"); len(rows) != 0 {
		t.Fatalf("non-manager member should not be notified of join_team submit: %+v", rows)
	}
	if rows := listAdminNotifs(t, store); len(rows) != 0 {
		t.Fatalf("join_team submit must not create admin notification: %+v", rows)
	}

	// add_vk -> team owner/admin notified as well.
	_ = submit("u-member", tables.KeyRequestKindAddVK, "team-a", "need new key", "")
	if rows := listMemberNotifs(t, store, "u-owner"); len(rows) != 2 {
		t.Fatalf("owner should have 2 submit notifications after add_vk, got %d", len(rows))
	}

	// extend_quota -> admin-audience notification plus team manager notice.
	extendID := submit("u-member", tables.KeyRequestKindExtendQuota, "team-a", "raise quota", `"budget_limit":25,"reset_duration":"1d"`)
	adminRows := listAdminNotifs(t, store)
	if len(adminRows) != 1 {
		t.Fatalf("extend_quota submit should create 1 admin notification, got %d", len(adminRows))
	}
	if adminRows[0].Kind != notificationKindKeyRequestSubmitted || adminRows[0].TeamID == nil || *adminRows[0].TeamID != "team-a" {
		t.Fatalf("unexpected admin notification: %+v", adminRows[0])
	}
	if adminRows[0].Link == nil || *adminRows[0].Link != "/workspace/governance/key-requests" {
		t.Fatalf("admin link mismatch: %+v", adminRows[0].Link)
	}
	if rows := listMemberNotifs(t, store, "u-owner"); len(rows) != 3 {
		t.Fatalf("extend_quota submit should notify team managers too, owner now %d", len(rows))
	}

	// Admin approve join_team -> applicant notified, link /member/requests.
	approveCtx := notificationTestCtx("", fasthttp.MethodPost, "/api/governance/key-requests/"+joinID+"/approve", "{}")
	approveCtx.SetUserValue("req_id", joinID)
	kr.approve(approveCtx)
	if approveCtx.Response.StatusCode() != fasthttp.StatusOK {
		t.Fatalf("admin approve join: %d body=%s", approveCtx.Response.StatusCode(), approveCtx.Response.Body())
	}
	joinedRows := listMemberNotifs(t, store, "u-new")
	if len(joinedRows) != 1 {
		t.Fatalf("approved applicant should get 1 notification, got %d", len(joinedRows))
	}
	if joinedRows[0].Kind != notificationKindKeyRequestApproved || joinedRows[0].Link == nil || *joinedRows[0].Link != "/member/requests" {
		t.Fatalf("unexpected approval notification: %+v", joinedRows[0])
	}
	if joinedRows[0].TeamID == nil || *joinedRows[0].TeamID != "team-a" {
		t.Fatalf("approval notification should carry team_id: %+v", joinedRows[0].TeamID)
	}

	// Admin reject add_vk with sensitive decision note -> applicant notified, note not leaked.
	addID := submit("u-member", tables.KeyRequestKindAddVK, "team-a", "another key", "")
	rejectCtx := notificationTestCtx("", fasthttp.MethodPost, "/api/governance/key-requests/"+addID+"/reject", `{"decision_note":"SENTINEL_NOTE password=SENTINEL_PW"}`)
	rejectCtx.SetUserValue("req_id", addID)
	kr.reject(rejectCtx)
	if rejectCtx.Response.StatusCode() != fasthttp.StatusOK {
		t.Fatalf("admin reject add_vk: %d body=%s", rejectCtx.Response.StatusCode(), rejectCtx.Response.Body())
	}
	foundRejected := false
	for _, n := range listMemberNotifs(t, store, "u-member") {
		if n.Kind == notificationKindKeyRequestRejected {
			foundRejected = true
			if n.Link == nil || *n.Link != "/member/requests" {
				t.Fatalf("rejection link mismatch: %+v", n.Link)
			}
			if strings.Contains(strings.ToLower(n.Title+n.Body), "sentinel") || strings.Contains(strings.ToLower(n.Title+n.Body), "password") {
				t.Fatalf("decision note leaked into rejection notification: %+v", n)
			}
		}
	}
	if !foundRejected {
		t.Fatal("rejected applicant notification missing")
	}

	// Admin approve extend_quota with grant -> applicant gets approval + quota.updated.
	extApproveCtx := notificationTestCtx("", fasthttp.MethodPost, "/api/governance/key-requests/"+extendID+"/approve", `{"budget_limit":25,"reset_duration":"1d"}`)
	extApproveCtx.SetUserValue("req_id", extendID)
	kr.approve(extApproveCtx)
	if extApproveCtx.Response.StatusCode() != fasthttp.StatusOK {
		t.Fatalf("admin approve extend_quota: %d body=%s", extApproveCtx.Response.StatusCode(), extApproveCtx.Response.Body())
	}
	if decodeNotificationJSON(t, extApproveCtx)["member_quota_applied"] != true {
		t.Fatalf("expected member_quota_applied=true: %s", extApproveCtx.Response.Body())
	}
	foundExtApproved, foundQuotaUpdated := false, false
	for _, n := range listMemberNotifs(t, store, "u-member") {
		if n.Kind == notificationKindKeyRequestApproved && n.Link != nil && *n.Link == "/member/requests" {
			foundExtApproved = true
		}
		if n.Kind == notificationKindQuotaUpdated && n.Link != nil && *n.Link == "/member/usage" {
			foundQuotaUpdated = true
		}
	}
	if !foundExtApproved || !foundQuotaUpdated {
		t.Fatalf("extend_quota approval notifications missing: approved=%v quotaUpdated=%v", foundExtApproved, foundQuotaUpdated)
	}

	// Team workspace approve/reject paths notify the applicant too.
	wsAddID := submit("u-member", tables.KeyRequestKindAddVK, "team-a", "workspace approve key", "")
	wsApproveCtx := teamWorkspaceCtx("u-owner", "team-a", fasthttp.MethodPost, "/api/member/teams/team-a/key-requests/"+wsAddID+"/approve", "{}")
	wsApproveCtx.SetUserValue("req_id", wsAddID)
	workspace.approveKeyRequest(wsApproveCtx)
	if wsApproveCtx.Response.StatusCode() != fasthttp.StatusOK {
		t.Fatalf("workspace approve: %d body=%s", wsApproveCtx.Response.StatusCode(), wsApproveCtx.Response.Body())
	}
	wsRejectID := submit("u-member", tables.KeyRequestKindAddVK, "team-a", "workspace reject key", "")
	wsRejectCtx := teamWorkspaceCtx("u-owner", "team-a", fasthttp.MethodPost, "/api/member/teams/team-a/key-requests/"+wsRejectID+"/reject", `{"decision_note":"not needed SENTINEL_WS_NOTE"}`)
	wsRejectCtx.SetUserValue("req_id", wsRejectID)
	workspace.rejectKeyRequest(wsRejectCtx)
	if wsRejectCtx.Response.StatusCode() != fasthttp.StatusOK {
		t.Fatalf("workspace reject: %d body=%s", wsRejectCtx.Response.StatusCode(), wsRejectCtx.Response.Body())
	}
	approvedCount, rejectedCount := 0, 0
	for _, n := range listMemberNotifs(t, store, "u-member") {
		if n.Kind == notificationKindKeyRequestApproved {
			approvedCount++
		}
		if n.Kind == notificationKindKeyRequestRejected {
			rejectedCount++
			if strings.Contains(strings.ToLower(n.Title+n.Body), "sentinel") {
				t.Fatalf("workspace rejection note leaked: %+v", n)
			}
		}
	}
	if approvedCount < 2 || rejectedCount < 2 {
		t.Fatalf("workspace decision notifications missing: approved=%d rejected=%d", approvedCount, rejectedCount)
	}

	// Member cancel withdraws pending request -> team managers notified.
	cancelID := submit("u-member", tables.KeyRequestKindAddVK, "team-a", "will cancel", "")
	cancelCtx := notificationTestCtx("u-member", fasthttp.MethodPost, "/api/member/key-requests/"+cancelID+"/cancel", "")
	cancelCtx.SetUserValue("req_id", cancelID)
	kr.cancel(cancelCtx)
	if cancelCtx.Response.StatusCode() != fasthttp.StatusOK {
		t.Fatalf("member cancel: %d body=%s", cancelCtx.Response.StatusCode(), cancelCtx.Response.Body())
	}
	foundCancelled := false
	for _, n := range listMemberNotifs(t, store, "u-owner") {
		if n.Kind == notificationKindKeyRequestCancelled && n.TeamID != nil && *n.TeamID == "team-a" {
			foundCancelled = true
		}
	}
	if !foundCancelled {
		t.Fatal("team manager notification for cancelled request missing")
	}

	// Request count sanity: business rows persisted despite notifications.
	if req, err := store.GetKeyRequestByID(ctxBg, joinID); err != nil || req == nil || req.Status != tables.KeyRequestStatusApproved {
		t.Fatalf("business approval row not persisted: %+v err=%v", req, err)
	}
}

func TestNotificationEventSourcesTeamLifecycleInvitationsQuotas(t *testing.T) {
	store, workspace := seedTeamWorkspaceFixture(t)
	ctxBg := context.Background()

	// Invitation accept notifies active team owner/admin.
	invHandler := NewInvitationHandler(store, nil)
	inv, err := createInvitationRecord(ctxBg, store, "team-a", "invitee@example.com", tables.TeamMemberRoleMember, "u-owner", tables.DefaultInvitationTTL)
	if err != nil {
		t.Fatalf("create invitation: %v", err)
	}
	acceptCtx := notificationTestCtx("", fasthttp.MethodPost, "/api/invitations/"+inv.Token+"/accept", `{"password":"StrongPass123!","display_name":"Invitee"}`)
	acceptCtx.SetUserValue("token", inv.Token)
	invHandler.acceptInvitation(acceptCtx)
	if acceptCtx.Response.StatusCode() != fasthttp.StatusCreated {
		t.Fatalf("accept invitation: %d body=%s", acceptCtx.Response.StatusCode(), acceptCtx.Response.Body())
	}
	for _, manager := range []string{"u-owner", "u-admin"} {
		found := false
		for _, n := range listMemberNotifs(t, store, manager) {
			if n.Kind == notificationKindInvitationAccepted && n.TeamID != nil && *n.TeamID == "team-a" && n.Link != nil && *n.Link == "/member/teams/team-a" {
				found = true
			}
		}
		if !found {
			t.Fatalf("manager %s missing invitation.accepted notification", manager)
		}
	}

	// Invitation decline notifies creator/team owner; admin-created decline notifies admin audience.
	declineInv, err := createInvitationRecord(ctxBg, store, "team-a", "decline@example.com", tables.TeamMemberRoleMember, "u-owner", tables.DefaultInvitationTTL)
	if err != nil {
		t.Fatalf("create decline invitation: %v", err)
	}
	declineCtx := notificationTestCtx("", fasthttp.MethodPost, "/api/invitations/"+declineInv.Token+"/decline", "")
	declineCtx.SetUserValue("token", declineInv.Token)
	invHandler.declineInvitation(declineCtx)
	if declineCtx.Response.StatusCode() != fasthttp.StatusOK {
		t.Fatalf("decline invitation: %d body=%s", declineCtx.Response.StatusCode(), declineCtx.Response.Body())
	}
	ownerDeclined := false
	for _, n := range listMemberNotifs(t, store, "u-owner") {
		if n.Kind == notificationKindInvitationDeclined && n.TargetID != nil && *n.TargetID == declineInv.ID {
			ownerDeclined = true
		}
	}
	if !ownerDeclined {
		t.Fatal("team owner/creator missing invitation.declined notification")
	}
	now := time.Now().UTC()
	adminInv := &tables.TableInvitation{
		ID: "inv-admin-decline", TeamID: "team-a", Email: "admindecline@example.com", Token: "tok-admin-decline",
		RoleInTeam: tables.TeamMemberRoleMember, Status: tables.InvitationStatusPending,
		CreatedByUserID: "admin-username", ExpiresAt: now.Add(time.Hour), CreatedAt: now, UpdatedAt: now,
	}
	if err := store.CreateInvitation(ctxBg, adminInv); err != nil {
		t.Fatalf("create admin invitation: %v", err)
	}
	adminDeclineCtx := notificationTestCtx("", fasthttp.MethodPost, "/api/invitations/"+adminInv.Token+"/decline", "")
	adminDeclineCtx.SetUserValue("token", adminInv.Token)
	invHandler.declineInvitation(adminDeclineCtx)
	if adminDeclineCtx.Response.StatusCode() != fasthttp.StatusOK {
		t.Fatalf("decline admin invitation: %d body=%s", adminDeclineCtx.Response.StatusCode(), adminDeclineCtx.Response.Body())
	}
	foundAdminDeclined := false
	for _, n := range listAdminNotifs(t, store) {
		if n.Kind == notificationKindInvitationDeclined && n.TargetID != nil && *n.TargetID == adminInv.ID {
			foundAdminDeclined = true
		}
	}
	if !foundAdminDeclined {
		t.Fatal("admin creator missing invitation.declined notification")
	}

	// Role change via team workspace and admin both notify the target user.
	roleCtx := teamWorkspaceCtx("u-owner", "team-a", fasthttp.MethodPut, "/api/member/teams/team-a/members/u-member", `{"role_in_team":"admin"}`)
	roleCtx.SetUserValue("user_id", "u-member")
	workspace.updateMemberRole(roleCtx)
	if roleCtx.Response.StatusCode() != fasthttp.StatusOK {
		t.Fatalf("workspace role change: %d body=%s", roleCtx.Response.StatusCode(), roleCtx.Response.Body())
	}
	roleCtx2 := notificationTestCtx("", fasthttp.MethodPut, "/api/governance/teams/team-a/members/u-member", `{"role_in_team":"member"}`)
	roleCtx2.SetUserValue("team_id", "team-a")
	roleCtx2.SetUserValue("user_id", "u-member")
	invHandler.updateTeamMemberRole(roleCtx2)
	if roleCtx2.Response.StatusCode() != fasthttp.StatusOK {
		t.Fatalf("admin role change: %d body=%s", roleCtx2.Response.StatusCode(), roleCtx2.Response.Body())
	}
	roleNotifs := 0
	for _, n := range listMemberNotifs(t, store, "u-member") {
		if n.Kind == notificationKindTeamRoleChanged && n.TeamID != nil && *n.TeamID == "team-a" && n.Link != nil && *n.Link == "/member/home" {
			roleNotifs++
		}
	}
	if roleNotifs < 2 {
		t.Fatalf("expected role change notifications from both surfaces, got %d", roleNotifs)
	}

	// Remove via admin and workspace notifies target (still-existing user).
	adminRemoveCtx := notificationTestCtx("", fasthttp.MethodDelete, "/api/governance/teams/team-a/members/u-member", "")
	adminRemoveCtx.SetUserValue("team_id", "team-a")
	adminRemoveCtx.SetUserValue("user_id", "u-member")
	invHandler.removeTeamMember(adminRemoveCtx)
	if adminRemoveCtx.Response.StatusCode() != fasthttp.StatusOK {
		t.Fatalf("admin remove member: %d body=%s", adminRemoveCtx.Response.StatusCode(), adminRemoveCtx.Response.Body())
	}
	removedNotified := false
	for _, n := range listMemberNotifs(t, store, "u-member") {
		if n.Kind == notificationKindTeamMemberRemoved && n.TeamID != nil && *n.TeamID == "team-a" {
			removedNotified = true
		}
	}
	if !removedNotified {
		t.Fatal("admin remove did not notify removed user")
	}

	// Member self-leave notifies active team owner/admin (a fresh member so
	// the fixture's manager set stays intact).
	leaver := &tables.TableUser{ID: "u-leaver", Email: "leaver@example.com", DisplayName: "Leaver", Status: tables.UserStatusActive, Role: tables.UserRoleMember, CreatedAt: now, UpdatedAt: now}
	if err := store.CreateUser(ctxBg, leaver); err != nil {
		t.Fatalf("create leaver user: %v", err)
	}
	if err := store.CreateTeamMember(ctxBg, &tables.TableTeamMember{
		ID: "m-leaver", TeamID: "team-a", UserID: "u-leaver", RoleInTeam: tables.TeamMemberRoleMember,
		Status: tables.TeamMemberStatusActive, JoinedAt: now, CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		t.Fatalf("create leaver membership: %v", err)
	}
	memberTeams := NewMemberTeamsHandler(store, nil)
	leaveCtx := notificationTestCtx("u-leaver", fasthttp.MethodDelete, "/api/member/teams/team-a", "")
	leaveCtx.SetUserValue("team_id", "team-a")
	memberTeams.leaveTeam(leaveCtx)
	if leaveCtx.Response.StatusCode() != fasthttp.StatusOK {
		t.Fatalf("member leave team: %d body=%s", leaveCtx.Response.StatusCode(), leaveCtx.Response.Body())
	}
	foundLeft := false
	for _, n := range listMemberNotifs(t, store, "u-owner") {
		if n.Kind == notificationKindTeamMemberLeft && n.TeamID != nil && *n.TeamID == "team-a" {
			foundLeft = true
		}
	}
	if !foundLeft {
		t.Fatal("team owner missing team.member_left notification")
	}

	// Workspace remove notifies target user as well.
	wsRemoveCtx := teamWorkspaceCtx("u-owner", "team-a", fasthttp.MethodDelete, "/api/member/teams/team-a/members/u-admin", "")
	wsRemoveCtx.SetUserValue("user_id", "u-admin")
	workspace.removeMember(wsRemoveCtx)
	if wsRemoveCtx.Response.StatusCode() != fasthttp.StatusOK {
		t.Fatalf("workspace remove member: %d body=%s", wsRemoveCtx.Response.StatusCode(), wsRemoveCtx.Response.Body())
	}
	foundAdminRemoved := false
	for _, n := range listMemberNotifs(t, store, "u-admin") {
		if n.Kind == notificationKindTeamMemberRemoved && n.TeamID != nil && *n.TeamID == "team-a" {
			foundAdminRemoved = true
		}
	}
	if !foundAdminRemoved {
		t.Fatal("workspace remove did not notify removed user")
	}

	// Team-scoped quota upsert/delete notifies the target active member.
	quotaTarget := &tables.TableUser{ID: "u-quota", Email: "quota@example.com", DisplayName: "Quota", Status: tables.UserStatusActive, Role: tables.UserRoleMember, CreatedAt: now, UpdatedAt: now}
	if err := store.CreateUser(ctxBg, quotaTarget); err != nil {
		t.Fatalf("create quota target: %v", err)
	}
	if err := store.CreateTeamMember(ctxBg, &tables.TableTeamMember{
		ID: "m-quota", TeamID: "team-a", UserID: "u-quota", RoleInTeam: tables.TeamMemberRoleMember,
		Status: tables.TeamMemberStatusActive, JoinedAt: now, CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		t.Fatalf("create quota membership: %v", err)
	}
	upsertCtx := teamWorkspaceCtx("u-owner", "team-a", fasthttp.MethodPut, "/api/member/teams/team-a/quotas/u-quota", `{"max_limit":50,"reset_duration":"1d"}`)
	upsertCtx.SetUserValue("user_id", "u-quota")
	workspace.upsertMemberQuota(upsertCtx)
	if upsertCtx.Response.StatusCode() != fasthttp.StatusOK {
		t.Fatalf("upsert quota: %d body=%s", upsertCtx.Response.StatusCode(), upsertCtx.Response.Body())
	}
	deleteCtx := teamWorkspaceCtx("u-owner", "team-a", fasthttp.MethodDelete, "/api/member/teams/team-a/quotas/u-quota", "")
	deleteCtx.SetUserValue("user_id", "u-quota")
	workspace.deleteMemberQuota(deleteCtx)
	if deleteCtx.Response.StatusCode() != fasthttp.StatusOK {
		t.Fatalf("delete quota: %d body=%s", deleteCtx.Response.StatusCode(), deleteCtx.Response.Body())
	}
	foundQuotaUpdated, foundQuotaDeleted := false, false
	for _, n := range listMemberNotifs(t, store, "u-quota") {
		if n.Kind == notificationKindQuotaUpdated && n.TeamID != nil && *n.TeamID == "team-a" && n.Link != nil && *n.Link == "/member/usage" {
			foundQuotaUpdated = true
		}
		if n.Kind == notificationKindQuotaDeleted && n.TeamID != nil && *n.TeamID == "team-a" {
			foundQuotaDeleted = true
		}
	}
	if !foundQuotaUpdated || !foundQuotaDeleted {
		t.Fatalf("quota notifications missing: updated=%v deleted=%v", foundQuotaUpdated, foundQuotaDeleted)
	}
}

type failingNotificationStore struct {
	configstore.ConfigStore
	fail bool
}

func (s *failingNotificationStore) CreateNotification(context.Context, *tables.TableNotification) error {
	if s.fail {
		panic("simulated notification store panic")
	}
	return errors.New("simulated notification write failure")
}

func (s *failingNotificationStore) CreateNotifications(context.Context, []tables.TableNotification) error {
	if s.fail {
		panic("simulated notification store panic")
	}
	return errors.New("simulated notification write failure")
}

func TestNotificationWriteFailureDoesNotBreakBusiness(t *testing.T) {
	SetLogger(&mockLogger{})
	baseStore, _ := seedTeamWorkspaceFixture(t)
	for _, panicMode := range []bool{false, true} {
		store := &failingNotificationStore{ConfigStore: baseStore, fail: panicMode}
		kr := &KeyRequestHandler{store: store}
		// Use a distinct team per iteration: duplicate pending join_team
		// requests for the same user+team are now rejected with 409.
		teamID := "team-a"
		if panicMode {
			teamID = "team-b"
		}
		body := `{"kind":"join_team","purpose":"still works","team_id":"` + teamID + `"}`
		ctx := notificationTestCtx("u-new", fasthttp.MethodPost, "/api/member/key-requests", body)
		kr.submit(ctx)
		if ctx.Response.StatusCode() != fasthttp.StatusCreated {
			t.Fatalf("panicMode=%v: submit must succeed despite notification failure, got %d body=%s", panicMode, ctx.Response.StatusCode(), ctx.Response.Body())
		}
		resp := decodeNotificationJSON(t, ctx)
		req := resp["key_request"].(map[string]any)
		id := req["id"].(string)
		got, err := baseStore.GetKeyRequestByID(context.Background(), id)
		if err != nil || got == nil || got.Status != tables.KeyRequestStatusPending {
			t.Fatalf("panicMode=%v: business row missing after notification failure: %+v err=%v", panicMode, got, err)
		}
	}
}

func strPtrTest(s string) *string { return &s }
