package handlers

import (
	"context"
	"encoding/json"
	"net"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pin-gou/celer-route/core/schemas"
	"github.com/pin-gou/celer-route/framework/configstore"
	"github.com/pin-gou/celer-route/framework/configstore/tables"
	"github.com/pin-gou/celer-route/framework/logstore"
	"github.com/valyala/fasthttp"
)

func newMemberLogsSQLiteStore(t *testing.T) logstore.LogStore {
	t.Helper()
	SetLogger(&mockLogger{})
	ls, err := logstore.NewLogStore(context.Background(), &logstore.Config{
		Enabled: true,
		Type:    logstore.LogStoreTypeSQLite,
		Config:  &logstore.SQLiteConfig{Path: filepath.Join(t.TempDir(), "logs.db")},
	}, &mockLogger{})
	if err != nil {
		t.Fatalf("new log store: %v", err)
	}
	t.Cleanup(func() { _ = ls.Close(context.Background()) })
	return ls
}

func memberLogsCtx(userID, method, uri, body string) *fasthttp.RequestCtx {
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

func memberLogsTeamCtx(userID, teamID, method, uri string) *fasthttp.RequestCtx {
	ctx := memberLogsCtx(userID, method, uri, "")
	ctx.SetUserValue("team_id", teamID)
	return ctx
}

func seedMemberLogsFixture(t *testing.T) (configstore.ConfigStore, logstore.LogStore) {
	t.Helper()
	SetLogger(&mockLogger{})
	store := newTestConfigStore(t)
	ctxb := context.Background()
	now := time.Now().UTC().Add(-time.Hour)
	for _, u := range []*tables.TableUser{
		{ID: "u-1", Email: "one@example.com", DisplayName: "Member One", Status: tables.UserStatusActive, Role: tables.UserRoleMember, CreatedAt: now, UpdatedAt: now},
		{ID: "u-2", Email: "two@example.com", DisplayName: "Member Two", Status: tables.UserStatusActive, Role: tables.UserRoleMember, CreatedAt: now, UpdatedAt: now},
		{ID: "u-owner", Email: "owner@example.com", DisplayName: "Owner", Status: tables.UserStatusActive, Role: tables.UserRoleMember, CreatedAt: now, UpdatedAt: now},
		{ID: "u-admin", Email: "admin@example.com", DisplayName: "Admin", Status: tables.UserStatusActive, Role: tables.UserRoleMember, CreatedAt: now, UpdatedAt: now},
		{ID: "u-other", Email: "other@example.com", DisplayName: "Other", Status: tables.UserStatusActive, Role: tables.UserRoleMember, CreatedAt: now, UpdatedAt: now},
		{ID: "u-new", Email: "new@example.com", DisplayName: "New", Status: tables.UserStatusActive, Role: tables.UserRoleMember, CreatedAt: now, UpdatedAt: now},
	} {
		if err := store.CreateUser(ctxb, u); err != nil {
			t.Fatalf("create user %s: %v", u.ID, err)
		}
	}
	for _, team := range []*tables.TableTeam{
		{ID: "team-a", Name: "Team A", CreatedAt: now, UpdatedAt: now},
		{ID: "team-b", Name: "Team B", CreatedAt: now, UpdatedAt: now},
	} {
		if err := store.CreateTeam(ctxb, team); err != nil {
			t.Fatalf("create team %s: %v", team.ID, err)
		}
	}
	for _, m := range []*tables.TableTeamMember{
		{ID: "m-owner", TeamID: "team-a", UserID: "u-owner", RoleInTeam: tables.TeamMemberRoleOwner, Status: tables.TeamMemberStatusActive, JoinedAt: now, CreatedAt: now, UpdatedAt: now},
		{ID: "m-admin", TeamID: "team-a", UserID: "u-admin", RoleInTeam: tables.TeamMemberRoleAdmin, Status: tables.TeamMemberStatusActive, JoinedAt: now, CreatedAt: now, UpdatedAt: now},
		{ID: "m-one", TeamID: "team-a", UserID: "u-1", RoleInTeam: tables.TeamMemberRoleMember, Status: tables.TeamMemberStatusActive, JoinedAt: now, CreatedAt: now, UpdatedAt: now},
		{ID: "m-two", TeamID: "team-a", UserID: "u-2", RoleInTeam: tables.TeamMemberRoleMember, Status: tables.TeamMemberStatusActive, JoinedAt: now, CreatedAt: now, UpdatedAt: now},
		{ID: "m-other", TeamID: "team-b", UserID: "u-other", RoleInTeam: tables.TeamMemberRoleOwner, Status: tables.TeamMemberStatusActive, JoinedAt: now, CreatedAt: now, UpdatedAt: now},
	} {
		if err := store.CreateTeamMember(ctxb, m); err != nil {
			t.Fatalf("create membership %s: %v", m.ID, err)
		}
	}

	ls := newMemberLogsSQLiteStore(t)
	base := time.Now().UTC()

	errDetails, _ := json.Marshal(&schemas.BifrostError{
		StatusCode: schemas.Ptr(fasthttp.StatusPaymentRequired),
		Type:       schemas.Ptr("SENTINEL_ERROR_TYPE"),
		Error:      &schemas.ErrorField{Message: "SENTINEL_ERROR_PROMPT provider key sk-secret"},
	})
	meta := `{"secret":"SENTINEL_METADATA"}`
	rows := []*logstore.Log{
		{
			ID: "log-own-ok", Timestamp: base.Add(-30 * time.Minute), CreatedAt: base.Add(-30 * time.Minute),
			Object: "chat.completion", Provider: "openai", Model: "gpt-4o", Status: "success",
			UserID: schemas.Ptr("u-1"), TeamID: schemas.Ptr("team-a"), TeamName: schemas.Ptr("Team A"),
			VirtualKeyID: schemas.Ptr("vk-1"), VirtualKeyName: schemas.Ptr("My Key"),
			Latency: schemas.Ptr(123.0), Cost: schemas.Ptr(0.0123),
			PromptTokens: 10, CompletionTokens: 5, TotalTokens: 15, Stream: true,
			SelectedKeyID: "provider-key-id-SENTINEL", SelectedKeyName: "provider-key-name-SENTINEL",
			AttemptTrail:  `[{"key_id":"SENTINEL_ATTEMPT"}]`,
			InputHistory:  `[{"role":"user","content":"SENTINEL_PROMPT_TEXT"}]`,
			OutputMessage: `{"role":"assistant","content":"SENTINEL_OUTPUT_TEXT"}`,
			Tools:         `[{"name":"SENTINEL_TOOL"}]`,
			RawRequest:    "SENTINEL_RAW_REQUEST",
			RawResponse:   "SENTINEL_RAW_RESPONSE",
			Metadata:      &meta,
			ContentHidden: true,
			CostAccuracy:  "provider_reported",
		},
		{
			ID: "log-own-err", Timestamp: base.Add(-2 * time.Hour), CreatedAt: base.Add(-2 * time.Hour),
			Object: "chat.completion", Provider: "anthropic", Model: "claude-sonnet-4", Status: "error",
			UserID: schemas.Ptr("u-1"), TeamID: schemas.Ptr("team-a"), TeamName: schemas.Ptr("Team A"),
			VirtualKeyID: schemas.Ptr("vk-1"), VirtualKeyName: schemas.Ptr("My Key"),
			Latency: schemas.Ptr(456.0), Cost: schemas.Ptr(0.0),
			PromptTokens: 4, CompletionTokens: 0, TotalTokens: 4,
			ErrorDetails: string(errDetails), PayloadStripped: true,
		},
		{
			ID: "log-own-old", Timestamp: base.Add(-48 * time.Hour), CreatedAt: base.Add(-48 * time.Hour),
			Object: "chat.completion", Provider: "openai", Model: "gpt-4o-mini", Status: "success",
			UserID: schemas.Ptr("u-1"), TeamID: schemas.Ptr("team-a"), TeamName: schemas.Ptr("Team A"),
			VirtualKeyID: schemas.Ptr("vk-1"), VirtualKeyName: schemas.Ptr("My Key"),
			Latency: schemas.Ptr(10.0), Cost: schemas.Ptr(0.001),
			PromptTokens: 2, CompletionTokens: 3, TotalTokens: 5,
		},
		{
			ID: "log-other-member", Timestamp: base.Add(-45 * time.Minute), CreatedAt: base.Add(-45 * time.Minute),
			Object: "chat.completion", Provider: "openai", Model: "gpt-4o", Status: "success",
			UserID: schemas.Ptr("u-2"), TeamID: schemas.Ptr("team-a"), TeamName: schemas.Ptr("Team A"),
			VirtualKeyID: schemas.Ptr("vk-2"), VirtualKeyName: schemas.Ptr("Other Key"),
			Latency: schemas.Ptr(200.0), Cost: schemas.Ptr(0.02),
			PromptTokens: 20, CompletionTokens: 10, TotalTokens: 30,
		},
		{
			ID: "log-null-user", Timestamp: base.Add(-50 * time.Minute), CreatedAt: base.Add(-50 * time.Minute),
			Object: "chat.completion", Provider: "openai", Model: "gpt-4o", Status: "success",
			TeamID: schemas.Ptr("team-a"), TeamName: schemas.Ptr("Team A"),
			Latency: schemas.Ptr(50.0), Cost: schemas.Ptr(0.003),
			PromptTokens: 1, CompletionTokens: 1, TotalTokens: 2,
		},
		{
			ID: "log-team-b", Timestamp: base.Add(-40 * time.Minute), CreatedAt: base.Add(-40 * time.Minute),
			Object: "chat.completion", Provider: "openai", Model: "gpt-4o", Status: "success",
			UserID: schemas.Ptr("u-other"), TeamID: schemas.Ptr("team-b"), TeamName: schemas.Ptr("Team B"),
			Latency: schemas.Ptr(80.0), Cost: schemas.Ptr(0.004),
			PromptTokens: 3, CompletionTokens: 2, TotalTokens: 5,
		},
	}
	for _, row := range rows {
		if err := ls.Create(context.Background(), row); err != nil {
			t.Fatalf("create log %s: %v", row.ID, err)
		}
	}
	return store, ls
}

type memberLogsListResp struct {
	Logs   []map[string]any `json:"logs"`
	Total  int64            `json:"total"`
	Limit  int              `json:"limit"`
	Offset int              `json:"offset"`
}

func decodeMemberLogsList(t *testing.T, ctx *fasthttp.RequestCtx) memberLogsListResp {
	t.Helper()
	if ctx.Response.StatusCode() != fasthttp.StatusOK {
		t.Fatalf("want 200, got %d body=%s", ctx.Response.StatusCode(), ctx.Response.Body())
	}
	var resp memberLogsListResp
	if err := json.Unmarshal(ctx.Response.Body(), &resp); err != nil {
		t.Fatalf("decode: %v body=%s", err, ctx.Response.Body())
	}
	return resp
}

func TestMemberLogsProjectionWhitelistAndSentinel(t *testing.T) {
	store, ls := seedMemberLogsFixture(t)
	h := NewMemberLogsHandler(store, ls)

	ctx := memberLogsCtx("u-1", fasthttp.MethodGet, "/api/member/logs", "")
	h.memberList(ctx)
	resp := decodeMemberLogsList(t, ctx)
	if resp.Total != 3 || len(resp.Logs) != 3 {
		t.Fatalf("want only own 3 logs, got total=%d len=%d body=%s", resp.Total, len(resp.Logs), ctx.Response.Body())
	}
	body := string(ctx.Response.Body())
	for _, forbidden := range []string{
		"log-other-member", "log-null-user", "log-team-b",
		"SENTINEL_PROMPT_TEXT", "SENTINEL_OUTPUT_TEXT", "SENTINEL_RAW_REQUEST", "SENTINEL_RAW_RESPONSE",
		"SENTINEL_TOOL", "SENTINEL_METADATA", "SENTINEL_ERROR_PROMPT", "SENTINEL_ERROR_TYPE",
		"SENTINEL_ATTEMPT", "provider-key-id-SENTINEL", "provider-key-name-SENTINEL", "sk-secret",
		"input_history", "output_message", "raw_request", "raw_response", "selected_key_id",
		"selected_key_name", "attempt_trail", "metadata", "tools", "error_details",
	} {
		if strings.Contains(body, forbidden) {
			t.Fatalf("member log response leaked forbidden value/key %q: %s", forbidden, body)
		}
	}
	// Safe fields are present on the success row, including the hidden row.
	var okRow map[string]any
	for _, row := range resp.Logs {
		if row["id"] == "log-own-ok" {
			okRow = row
		}
	}
	if okRow == nil {
		t.Fatalf("missing log-own-ok in response: %s", body)
	}
	if okRow["request_id"] != "log-own-ok" || okRow["provider"] != "openai" || okRow["model"] != "gpt-4o" {
		t.Fatalf("unexpected safe fields: %v", okRow)
	}
	if okRow["status"] != "success" || okRow["latency_ms"].(float64) != 123 {
		t.Fatalf("unexpected status/latency: %v", okRow)
	}
	if okRow["prompt_tokens"].(float64) != 10 || okRow["completion_tokens"].(float64) != 5 || okRow["total_tokens"].(float64) != 15 {
		t.Fatalf("unexpected tokens: %v", okRow)
	}
	if okRow["content_hidden"] != true {
		t.Fatalf("expected content_hidden true: %v", okRow)
	}
	// Error row is reduced to a status-code category + generic message.
	var errRow map[string]any
	for _, row := range resp.Logs {
		if row["id"] == "log-own-err" {
			errRow = row
		}
	}
	if errRow == nil {
		t.Fatalf("missing log-own-err: %s", body)
	}
	errObj, _ := errRow["error"].(map[string]any)
	if errObj == nil || errObj["status_code"].(float64) != 402 || errObj["category"] != "budget_exceeded" {
		t.Fatalf("unexpected error projection: %v", errRow["error"])
	}
	if errRow["payload_stripped"] != true {
		t.Fatalf("expected payload_stripped true: %v", errRow)
	}
}

func TestMemberLogsFiltersAndDetailScope(t *testing.T) {
	store, ls := seedMemberLogsFixture(t)
	h := NewMemberLogsHandler(store, ls)

	// Query-param filters are applied in SQL.
	cases := []struct {
		name string
		uri  string
		want []string
	}{
		{"status error", "/api/member/logs?status=error", []string{"log-own-err"}},
		{"error alias", "/api/member/logs?error=true", []string{"log-own-err"}},
		{"provider", "/api/member/logs?provider=anthropic", []string{"log-own-err"}},
		{"model", "/api/member/logs?model=gpt-4o-mini", []string{"log-own-old"}},
		{"request id", "/api/member/logs?request_id=log-own-ok", []string{"log-own-ok"}},
		{"virtual key", "/api/member/logs?virtual_key_id=vk-1&status=error", []string{"log-own-err"}},
		{"time window", "/api/member/logs?start_time=" + time.Now().UTC().Add(-24*time.Hour).Format(time.RFC3339), []string{"log-own-ok", "log-own-err"}},
		{"injected user_ids ignored", "/api/member/logs?user_ids=u-2&status=error", []string{"log-own-err"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctx := memberLogsCtx("u-1", fasthttp.MethodGet, tc.uri, "")
			h.memberList(ctx)
			resp := decodeMemberLogsList(t, ctx)
			if resp.Total != int64(len(tc.want)) {
				t.Fatalf("want %d logs, got %d body=%s", len(tc.want), resp.Total, ctx.Response.Body())
			}
			for i, wantID := range tc.want {
				if resp.Logs[i]["id"] != wantID {
					t.Fatalf("row %d: want %s, got %v", i, wantID, resp.Logs[i]["id"])
				}
			}
		})
	}

	// Pagination clamps and total reflect the filtered set.
	ctx := memberLogsCtx("u-1", fasthttp.MethodGet, "/api/member/logs?limit=1&offset=1", "")
	h.memberList(ctx)
	resp := decodeMemberLogsList(t, ctx)
	if len(resp.Logs) != 1 || resp.Total != 3 || resp.Limit != 1 || resp.Offset != 1 {
		t.Fatalf("unexpected pagination: %+v", resp)
	}

	// Detail: own row works; other user's and null-user rows are 404, never leaked.
	detail := func(id string) *fasthttp.RequestCtx {
		c := memberLogsCtx("u-1", fasthttp.MethodGet, "/api/member/logs/"+id, "")
		c.SetUserValue("log_id", id)
		h.memberDetail(c)
		return c
	}
	own := detail("log-own-ok")
	if own.Response.StatusCode() != fasthttp.StatusOK {
		t.Fatalf("own detail: want 200, got %d %s", own.Response.StatusCode(), own.Response.Body())
	}
	if strings.Contains(string(own.Response.Body()), "SENTINEL_") || strings.Contains(string(own.Response.Body()), "provider-key-id") {
		t.Fatalf("detail leaked sentinel: %s", own.Response.Body())
	}
	for _, id := range []string{"log-other-member", "log-null-user", "log-team-b", "missing"} {
		c := detail(id)
		if c.Response.StatusCode() != fasthttp.StatusNotFound {
			t.Fatalf("detail %s: want 404, got %d %s", id, c.Response.StatusCode(), c.Response.Body())
		}
	}
}

func TestTeamLogsAuthorizationAndScope(t *testing.T) {
	store, ls := seedMemberLogsFixture(t)
	h := NewMemberLogsHandler(store, ls)

	callList := func(userID, teamID string) *fasthttp.RequestCtx {
		c := memberLogsTeamCtx(userID, teamID, fasthttp.MethodGet, "/api/member/teams/"+teamID+"/logs")
		h.teamList(c)
		return c
	}
	// owner/admin can read team-a logs: team-a has 5 rows (own 3 + other member + null user).
	for _, uid := range []string{"u-owner", "u-admin"} {
		c := callList(uid, "team-a")
		resp := decodeMemberLogsList(t, c)
		if resp.Total != 5 || len(resp.Logs) != 5 {
			t.Fatalf("%s: want 5 team-a logs, got total=%d len=%d body=%s", uid, resp.Total, len(resp.Logs), c.Response.Body())
		}
		body := string(c.Response.Body())
		if strings.Contains(body, "log-team-b") || strings.Contains(body, "Team B") {
			t.Fatalf("%s: team-a logs leaked team-b row: %s", uid, body)
		}
		if strings.Contains(body, "SENTINEL_") || strings.Contains(body, "provider-key") {
			t.Fatalf("%s: team logs leaked sentinel: %s", uid, body)
		}
		// Team view resolves member attribution display name.
		if !strings.Contains(body, "Member Two") {
			t.Fatalf("%s: expected member display name in team logs: %s", uid, body)
		}
	}
	// Ordinary member 403; non-member/cross-team/unknown 404.
	for _, tc := range []struct {
		user, team string
		want       int
	}{
		{"u-1", "team-a", fasthttp.StatusForbidden},
		{"u-new", "team-a", fasthttp.StatusNotFound},
		{"u-other", "team-a", fasthttp.StatusNotFound},
		{"u-owner", "team-missing", fasthttp.StatusNotFound},
	} {
		c := callList(tc.user, tc.team)
		if c.Response.StatusCode() != tc.want {
			t.Fatalf("list %s/%s: want %d, got %d %s", tc.user, tc.team, tc.want, c.Response.StatusCode(), c.Response.Body())
		}
	}

	// Team detail: owner can read team member row; member 403; cross-team 404;
	// another team's log id folds to 404 under team scope.
	callDetail := func(userID, teamID, logID string) *fasthttp.RequestCtx {
		c := memberLogsTeamCtx(userID, teamID, fasthttp.MethodGet, "/api/member/teams/"+teamID+"/logs/"+logID)
		c.SetUserValue("log_id", logID)
		h.teamDetail(c)
		return c
	}
	if c := callDetail("u-owner", "team-a", "log-other-member"); c.Response.StatusCode() != fasthttp.StatusOK {
		t.Fatalf("owner team detail: want 200, got %d %s", c.Response.StatusCode(), c.Response.Body())
	} else if !strings.Contains(string(c.Response.Body()), "Member Two") {
		t.Fatalf("expected user display name in team detail: %s", c.Response.Body())
	}
	for _, tc := range []struct {
		user, team, log string
		want            int
	}{
		{"u-1", "team-a", "log-other-member", fasthttp.StatusForbidden},
		{"u-other", "team-a", "log-other-member", fasthttp.StatusNotFound},
		{"u-owner", "team-a", "log-team-b", fasthttp.StatusNotFound},
		{"u-owner", "team-a", "missing", fasthttp.StatusNotFound},
	} {
		c := callDetail(tc.user, tc.team, tc.log)
		if c.Response.StatusCode() != tc.want {
			t.Fatalf("detail %s/%s/%s: want %d, got %d %s", tc.user, tc.team, tc.log, tc.want, c.Response.StatusCode(), c.Response.Body())
		}
	}
}

func TestTeamOverviewHealthSummaryScopedToTeam(t *testing.T) {
	store, ls := seedMemberLogsFixture(t)
	h := NewTeamWorkspaceHandler(store, nil)
	h.SetLogStore(ls)

	ctx := teamWorkspaceCtx("u-owner", "team-a", fasthttp.MethodGet, "/api/member/teams/team-a/overview", "")
	h.overview(ctx)
	if ctx.Response.StatusCode() != fasthttp.StatusOK {
		t.Fatalf("overview: want 200, got %d %s", ctx.Response.StatusCode(), ctx.Response.Body())
	}
	var resp struct {
		Overview struct {
			Health map[string]any `json:"health"`
		} `json:"overview"`
	}
	if err := json.Unmarshal(ctx.Response.Body(), &resp); err != nil {
		t.Fatalf("decode: %v body=%s", err, ctx.Response.Body())
	}
	health := resp.Overview.Health
	if health == nil {
		t.Fatalf("expected additive health summary: %s", ctx.Response.Body())
	}
	if health["available"] != true {
		t.Fatalf("health not available: %v", health)
	}
	if health["total_requests"].(float64) != 5 {
		// 7-day window covers all 5 team-a rows (the 48h-old row is inside 7d).
		t.Fatalf("unexpected total_requests: %v body=%s", health["total_requests"], ctx.Response.Body())
	}
	if health["total_tokens"].(float64) != 56 || health["error_rate"].(float64) != 20 {
		t.Fatalf("unexpected health aggregates: %v", health)
	}
	if daily, ok := health["daily"].([]any); !ok || len(daily) != 7 {
		t.Fatalf("expected 7 daily buckets, got %v", health["daily"])
	}
	body := string(ctx.Response.Body())
	if strings.Contains(body, "log-team-b") || strings.Contains(body, "SENTINEL_") {
		t.Fatalf("overview leaked foreign/sentinel data: %s", body)
	}
	// Member 403 and cross-team 404 remain enforced with health wired.
	if c := teamWorkspaceCtx("u-1", "team-a", fasthttp.MethodGet, "/api/member/teams/team-a/overview", ""); true {
		h.overview(c)
		if c.Response.StatusCode() != fasthttp.StatusForbidden {
			t.Fatalf("member overview: want 403, got %d", c.Response.StatusCode())
		}
	}
	if c := teamWorkspaceCtx("u-other", "team-a", fasthttp.MethodGet, "/api/member/teams/team-a/overview", ""); true {
		h.overview(c)
		if c.Response.StatusCode() != fasthttp.StatusNotFound {
			t.Fatalf("cross-team overview: want 404, got %d", c.Response.StatusCode())
		}
	}
}
