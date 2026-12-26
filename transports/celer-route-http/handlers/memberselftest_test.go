package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/pin-gou/celer-route/core/schemas"
	"github.com/pin-gou/celer-route/framework/configstore"
	"github.com/pin-gou/celer-route/framework/configstore/tables"
	"github.com/pin-gou/celer-route/framework/encrypt"
	"github.com/pin-gou/celer-route/framework/temptoken"
	"github.com/valyala/fasthttp"
)

const selfTestVKSecret = "bfvk-SENTINEL-VK-SECRET-MUST-NOT-LEAK"

type recordingLogger struct {
	mockLogger
	mu    sync.Mutex
	lines []string
}

func (l *recordingLogger) record(format string, args ...any) {
	l.mu.Lock()
	defer l.mu.Unlock()
	// Keep it simple: store the raw format+args rendered by %v via a small formatter.
	l.lines = append(l.lines, format+" "+strings.TrimSpace(joinArgs(args...)))
}

func joinArgs(args ...any) string {
	parts := make([]string, 0, len(args))
	for _, a := range args {
		switch v := a.(type) {
		case string:
			parts = append(parts, v)
		default:
			b, _ := json.Marshal(v)
			parts = append(parts, string(b))
		}
	}
	return strings.Join(parts, " ")
}

func (l *recordingLogger) Debug(format string, args ...any) { l.record(format, args...) }
func (l *recordingLogger) Info(format string, args ...any)  { l.record(format, args...) }
func (l *recordingLogger) Warn(format string, args ...any)  { l.record(format, args...) }
func (l *recordingLogger) Error(format string, args ...any) { l.record(format, args...) }

func (l *recordingLogger) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return strings.Join(l.lines, "\n")
}

type fakeSelfTestClient struct {
	calls           int
	gotReq          *schemas.BifrostChatRequest
	gotVK           string
	contentDisabled bool
	resp            *schemas.BifrostChatResponse
	berr            *schemas.BifrostError
}

func (f *fakeSelfTestClient) ChatCompletionRequest(ctx *schemas.BifrostContext, req *schemas.BifrostChatRequest) (*schemas.BifrostChatResponse, *schemas.BifrostError) {
	f.calls++
	f.gotReq = req
	if v, ok := ctx.Value(schemas.BifrostContextKeyVirtualKey).(string); ok {
		f.gotVK = v
	}
	if v, ok := ctx.Value(schemas.BifrostContextKeyDisableContentLogging).(bool); ok {
		f.contentDisabled = v
	}
	return f.resp, f.berr
}

func newSelfTestService(t *testing.T, store configstore.ConfigStore) *temptoken.Service {
	t.Helper()
	svc := temptoken.NewService(store, temptoken.NewRegistry())
	if err := RegisterTempTokenScopes(svc); err != nil {
		t.Fatalf("register temp token scopes: %v", err)
	}
	return svc
}

func seedSelfTestStore(t *testing.T) configstore.ConfigStore {
	t.Helper()
	store := newTestConfigStore(t)
	ctx := context.Background()
	now := time.Now().UTC().Add(-time.Hour)
	for _, u := range []*tables.TableUser{
		{ID: "u-1", Email: "one@example.com", DisplayName: "Member One", Status: tables.UserStatusActive, Role: tables.UserRoleMember, CreatedAt: now, UpdatedAt: now},
		{ID: "u-2", Email: "two@example.com", DisplayName: "Member Two", Status: tables.UserStatusActive, Role: tables.UserRoleMember, CreatedAt: now, UpdatedAt: now},
	} {
		if err := store.CreateUser(ctx, u); err != nil {
			t.Fatalf("create user: %v", err)
		}
	}
	if err := store.CreateTeam(ctx, &tables.TableTeam{ID: "team-a", Name: "Team A", CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatalf("create team: %v", err)
	}
	if err := store.CreateTeamMember(ctx, &tables.TableTeamMember{
		ID: "m-1", TeamID: "team-a", UserID: "u-1", RoleInTeam: tables.TeamMemberRoleOwner,
		Status: tables.TeamMemberStatusActive, JoinedAt: now, CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		t.Fatalf("create membership: %v", err)
	}
	expiredAt := time.Now().UTC().Add(-time.Minute)
	for _, vk := range []*tables.TableVirtualKey{
		{ID: "vk-good", Name: "Good Key", Value: *schemas.NewSecretVar(selfTestVKSecret), UserID: schemas.Ptr("u-1"), ScopeTeamID: schemas.Ptr("team-a"), IsActive: schemas.Ptr(true), CreatedAt: now, UpdatedAt: now},
		{ID: "vk-other", Name: "Other Key", Value: *schemas.NewSecretVar("bfvk-other-secret"), UserID: schemas.Ptr("u-2"), IsActive: schemas.Ptr(true), CreatedAt: now, UpdatedAt: now},
		{ID: "vk-inactive", Name: "Inactive Key", Value: *schemas.NewSecretVar("bfvk-inactive-secret"), UserID: schemas.Ptr("u-1"), IsActive: schemas.Ptr(false), CreatedAt: now, UpdatedAt: now},
		{ID: "vk-expired", Name: "Expired Key", Value: *schemas.NewSecretVar("bfvk-expired-secret"), UserID: schemas.Ptr("u-1"), IsActive: schemas.Ptr(true), ExpiresAt: &expiredAt, CreatedAt: now, UpdatedAt: now},
	} {
		if err := store.CreateVirtualKey(ctx, vk); err != nil {
			t.Fatalf("create virtual key %s: %v", vk.ID, err)
		}
	}
	return store
}

type issuedSelfTestToken struct {
	Token        string `json:"token"`
	ExpiresAt    string `json:"expires_at"`
	TTLSeconds   int    `json:"ttl_seconds"`
	Scope        string `json:"scope"`
	VirtualKeyID string `json:"virtual_key_id"`
	Header       string `json:"header"`
	Endpoint     string `json:"endpoint"`
}

func issueSelfTestToken(t *testing.T, h *MemberSelfTestHandler, userID, vkID string) issuedSelfTestToken {
	t.Helper()
	ctx := memberLogsCtx(userID, fasthttp.MethodPost, "/api/member/virtual-keys/"+vkID+"/self-test-token", "")
	ctx.SetUserValue("vk_id", vkID)
	h.issueToken(ctx)
	if ctx.Response.StatusCode() != fasthttp.StatusOK {
		t.Fatalf("issue token: want 200, got %d body=%s", ctx.Response.StatusCode(), ctx.Response.Body())
	}
	var resp issuedSelfTestToken
	if err := json.Unmarshal(ctx.Response.Body(), &resp); err != nil {
		t.Fatalf("decode issue response: %v", err)
	}
	if resp.Token == "" || resp.Scope != temptoken.MemberSelfTestScopeName || resp.VirtualKeyID != vkID {
		t.Fatalf("unexpected issue response: %+v", resp)
	}
	if resp.TTLSeconds <= 0 || resp.TTLSeconds > 60 {
		t.Fatalf("unexpected TTL: %d", resp.TTLSeconds)
	}
	return resp
}

func executeSelfTestWithToken(t *testing.T, h *MemberSelfTestHandler, svc *temptoken.Service, vkID, token, body string) *fasthttp.RequestCtx {
	t.Helper()
	ctx := memberLogsCtx("", fasthttp.MethodPost, "/api/member/self-test/"+vkID, body)
	ctx.SetUserValue("id", vkID)
	ctx.Request.Header.Set("X-Bifrost-Temp-Token", token)
	mw := memberSelfTestTempTokenMiddleware(svc)
	mw(func(c *fasthttp.RequestCtx) {
		h.executeSelfTest(c)
	})(ctx)
	return ctx
}

func TestSelfTestHappyPathNoSecretLeakAndSingleUse(t *testing.T) {
	store := seedSelfTestStore(t)
	svc := newSelfTestService(t, store)
	client := &fakeSelfTestClient{
		resp: &schemas.BifrostChatResponse{
			Model:       "gpt-4o",
			ExtraFields: schemas.BifrostResponseExtraFields{Provider: schemas.OpenAI},
		},
	}
	h := NewMemberSelfTestHandler(store, svc, client, nil)
	log := &recordingLogger{}
	SetLogger(log)
	t.Cleanup(func() { SetLogger(&mockLogger{}) })

	issued := issueSelfTestToken(t, h, "u-1", "vk-good")
	if issued.TTLSeconds != 60 || issued.Header != "X-Bifrost-Temp-Token" || !strings.HasSuffix(issued.Endpoint, "/vk-good") {
		t.Fatalf("unexpected issued metadata: %+v", issued)
	}
	if issued.Token == selfTestVKSecret {
		t.Fatal("temp token must not be the VK value")
	}
	// Temp token row is bound to VK ID and does not carry the VK plaintext.
	row, err := store.GetTempTokenByHash(context.Background(), encrypt.HashSHA256(issued.Token))
	if err != nil || row == nil {
		t.Fatalf("temp token row lookup: %v %v", row, err)
	}
	if row.Scope != temptoken.MemberSelfTestScopeName || row.ResourceID != "vk-good" {
		t.Fatalf("unexpected temp token binding: %+v", row)
	}
	if row.Token == selfTestVKSecret || row.TokenHash == issued.Token {
		t.Fatal("temp token row stored secret plaintext or unhashed lookup")
	}

	ctx := executeSelfTestWithToken(t, h, svc, "vk-good", issued.Token, `{"model":"openai/gpt-4o"}`)
	if ctx.Response.StatusCode() != fasthttp.StatusOK {
		t.Fatalf("self-test: want 200, got %d body=%s", ctx.Response.StatusCode(), ctx.Response.Body())
	}
	respBody := string(ctx.Response.Body())
	for _, forbidden := range []string{selfTestVKSecret, issued.Token, "SENTINEL_UPSTREAM"} {
		if strings.Contains(respBody, forbidden) {
			t.Fatalf("self-test response leaked %q: %s", forbidden, respBody)
		}
	}
	var result selfTestResult
	if err := json.Unmarshal(ctx.Response.Body(), &result); err != nil {
		t.Fatalf("decode result: %v body=%s", err, ctx.Response.Body())
	}
	if !result.OK || result.Status != "success" || result.StatusCode != 200 || result.Model != "gpt-4o" || result.Provider != "openai" {
		t.Fatalf("unexpected result: %+v", result)
	}
	if result.RequestID == "" || result.LatencyMS < 0 || result.Error != nil {
		t.Fatalf("unexpected result metadata: %+v", result)
	}
	if client.calls != 1 || client.gotVK != selfTestVKSecret {
		t.Fatalf("expected server-side VK value passed to gateway once, calls=%d", client.calls)
	}
	if !client.contentDisabled {
		t.Fatal("self-test must disable content logging")
	}
	if client.gotReq == nil || client.gotReq.Provider != schemas.OpenAI || client.gotReq.Model != "gpt-4o" {
		t.Fatalf("unexpected probe request: %+v", client.gotReq)
	}
	if client.gotReq.Params == nil || client.gotReq.Params.MaxCompletionTokens == nil || *client.gotReq.Params.MaxCompletionTokens > 16 {
		t.Fatalf("self-test must use a minimal fixed request: %+v", client.gotReq.Params)
	}
	if len(client.gotReq.Input) != 1 || client.gotReq.Input[0].Role != schemas.ChatMessageRoleUser ||
		client.gotReq.Input[0].Content == nil || client.gotReq.Input[0].Content.ContentStr == nil || *client.gotReq.Input[0].Content.ContentStr != "ping" {
		t.Fatalf("self-test prompt must be fixed: %+v", client.gotReq.Input)
	}

	// Token is single-use: repeating the call fails at middleware and never re-invokes inference.
	repeat := executeSelfTestWithToken(t, h, svc, "vk-good", issued.Token, `{"model":"openai/gpt-4o"}`)
	if repeat.Response.StatusCode() != fasthttp.StatusUnauthorized {
		t.Fatalf("reused token: want 401, got %d body=%s", repeat.Response.StatusCode(), repeat.Response.Body())
	}
	if client.calls != 1 {
		t.Fatalf("reused token invoked inference %d times", client.calls)
	}
	if row2, _ := store.GetTempTokenByHash(context.Background(), encrypt.HashSHA256(issued.Token)); row2 != nil {
		t.Fatalf("temp token row still present after use: %+v", row2)
	}

	// Audit + process logs record the issue/use actions without token or VK value.
	rows, _, err := store.ListAuditLogs(context.Background(), configstore.AuditLogQueryParams{})
	if err != nil {
		t.Fatalf("list audit logs: %v", err)
	}
	auditBlob := ""
	actions := map[string]bool{}
	for _, r := range rows {
		actions[r.Action] = true
		auditBlob += r.Summary + " " + derefAudit(r.BeforeJSON) + " " + derefAudit(r.AfterJSON)
	}
	if !actions["virtual_key.self_test_token_issue"] || !actions["virtual_key.self_test"] {
		t.Fatalf("missing audit actions: %v", actions)
	}
	if strings.Contains(auditBlob, issued.Token) || strings.Contains(auditBlob, selfTestVKSecret) {
		t.Fatalf("audit leaked token/VK secret: %s", auditBlob)
	}
	if strings.Contains(log.String(), issued.Token) || strings.Contains(log.String(), selfTestVKSecret) {
		t.Fatalf("process log leaked token/VK secret: %s", log.String())
	}
}

func derefAudit(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func TestSelfTestErrorIsSummarizedWithoutUpstreamBody(t *testing.T) {
	store := seedSelfTestStore(t)
	svc := newSelfTestService(t, store)
	client := &fakeSelfTestClient{
		berr: &schemas.BifrostError{
			StatusCode: schemas.Ptr(fasthttp.StatusPaymentRequired),
			Type:       schemas.Ptr("budget_exceeded"),
			Error:      &schemas.ErrorField{Message: "SENTINEL_UPSTREAM provider echoed " + selfTestVKSecret},
		},
	}
	h := NewMemberSelfTestHandler(store, svc, client, nil)
	issued := issueSelfTestToken(t, h, "u-1", "vk-good")
	ctx := executeSelfTestWithToken(t, h, svc, "vk-good", issued.Token, `{"model":"openai/gpt-4o"}`)
	if ctx.Response.StatusCode() != fasthttp.StatusOK {
		t.Fatalf("self-test error summary: want 200, got %d body=%s", ctx.Response.StatusCode(), ctx.Response.Body())
	}
	body := string(ctx.Response.Body())
	for _, forbidden := range []string{"SENTINEL_UPSTREAM", selfTestVKSecret, issued.Token} {
		if strings.Contains(body, forbidden) {
			t.Fatalf("self-test error leaked %q: %s", forbidden, body)
		}
	}
	var result selfTestResult
	if err := json.Unmarshal(ctx.Response.Body(), &result); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if result.OK || result.Status != "error" || result.StatusCode != 402 || result.Error == nil {
		t.Fatalf("unexpected error result: %+v", result)
	}
	if result.Error.Category != "budget_exceeded" || result.Error.StatusCode != 402 || result.Error.Message == "" {
		t.Fatalf("unexpected safe error summary: %+v", result.Error)
	}
	if client.calls != 1 {
		t.Fatalf("expected one probe call, got %d", client.calls)
	}
	// Audit fail row carries no upstream body / secret.
	rows, _, err := store.ListAuditLogs(context.Background(), configstore.AuditLogQueryParams{})
	if err != nil {
		t.Fatalf("list audit: %v", err)
	}
	blob := ""
	foundFailAction := false
	for _, r := range rows {
		if r.Action == "virtual_key.self_test_fail" {
			foundFailAction = true
		}
		blob += r.Action + " " + r.Summary + " " + derefAudit(r.AfterJSON)
	}
	if !foundFailAction || strings.Contains(blob, "SENTINEL_UPSTREAM") || strings.Contains(blob, selfTestVKSecret) {
		t.Fatalf("unexpected audit state: %s", blob)
	}
}

func TestSelfTestIssueOwnershipActiveAndTTL(t *testing.T) {
	store := seedSelfTestStore(t)
	svc := newSelfTestService(t, store)
	h := NewMemberSelfTestHandler(store, svc, &fakeSelfTestClient{}, nil)

	// Foreign VK folds to 404.
	foreign := memberLogsCtx("u-1", fasthttp.MethodPost, "/api/member/virtual-keys/vk-other/self-test-token", "")
	foreign.SetUserValue("vk_id", "vk-other")
	h.issueToken(foreign)
	if foreign.Response.StatusCode() != fasthttp.StatusNotFound {
		t.Fatalf("foreign VK: want 404, got %d", foreign.Response.StatusCode())
	}
	// Missing VK folds to 404.
	missing := memberLogsCtx("u-1", fasthttp.MethodPost, "/api/member/virtual-keys/missing/self-test-token", "")
	missing.SetUserValue("vk_id", "missing")
	h.issueToken(missing)
	if missing.Response.StatusCode() != fasthttp.StatusNotFound {
		t.Fatalf("missing VK: want 404, got %d", missing.Response.StatusCode())
	}
	// Inactive and expired own VKs reject with 409.
	for _, vkID := range []string{"vk-inactive", "vk-expired"} {
		c := memberLogsCtx("u-1", fasthttp.MethodPost, "/api/member/virtual-keys/"+vkID+"/self-test-token", "")
		c.SetUserValue("vk_id", vkID)
		h.issueToken(c)
		if c.Response.StatusCode() != fasthttp.StatusConflict {
			t.Fatalf("%s: want 409, got %d body=%s", vkID, c.Response.StatusCode(), c.Response.Body())
		}
	}
	// Anonymous session -> 401.
	anon := memberLogsCtx("", fasthttp.MethodPost, "/api/member/virtual-keys/vk-good/self-test-token", "")
	anon.SetUserValue("vk_id", "vk-good")
	h.issueToken(anon)
	if anon.Response.StatusCode() != fasthttp.StatusUnauthorized {
		t.Fatalf("anon issue: want 401, got %d", anon.Response.StatusCode())
	}
	// Scope TTL cap: minting beyond MaxTTL (5m) is rejected.
	if _, err := svc.Mint(context.Background(), temptoken.MemberSelfTestScopeName, "vk-good", 6*time.Minute); !errors.Is(err, temptoken.ErrTTLExceedsMax) {
		t.Fatalf("want ErrTTLExceedsMax for 6m, got %v", err)
	}
}

func TestSelfTestTempTokenExpiryScopeAndRevocation(t *testing.T) {
	store := seedSelfTestStore(t)
	svc := newSelfTestService(t, store)
	client := &fakeSelfTestClient{resp: &schemas.BifrostChatResponse{Model: "gpt-4o"}}
	h := NewMemberSelfTestHandler(store, svc, client, nil)

	issued := issueSelfTestToken(t, h, "u-1", "vk-good")
	// Wrong path/resource and wrong method are rejected without consuming the token.
	wrongPath := executeSelfTestWithToken(t, h, svc, "vk-other", issued.Token, `{"model":"openai/gpt-4o"}`)
	if wrongPath.Response.StatusCode() != fasthttp.StatusUnauthorized {
		t.Fatalf("wrong resource path: want 401, got %d", wrongPath.Response.StatusCode())
	}
	wrongMethod := memberLogsCtx("", fasthttp.MethodGet, "/api/member/self-test/vk-good", "")
	wrongMethod.SetUserValue("id", "vk-good")
	wrongMethod.Request.Header.Set("X-Bifrost-Temp-Token", issued.Token)
	mw := memberSelfTestTempTokenMiddleware(svc)
	mw(func(c *fasthttp.RequestCtx) { t.Fatal("wrong method must not reach handler") })(wrongMethod)
	if wrongMethod.Response.StatusCode() != fasthttp.StatusUnauthorized {
		t.Fatalf("wrong method: want 401, got %d", wrongMethod.Response.StatusCode())
	}
	// Expired token row is rejected.
	expiredPlain := "expired-self-test-plaintext"
	if err := store.CreateTempToken(context.Background(), &tables.TempToken{
		ID: uuid.NewString(), Token: expiredPlain, Scope: temptoken.MemberSelfTestScopeName,
		ResourceID: "vk-good", ExpiresAt: time.Now().UTC().Add(-time.Minute),
	}); err != nil {
		t.Fatalf("create expired temp token: %v", err)
	}
	expiredCtx := executeSelfTestWithToken(t, h, svc, "vk-good", expiredPlain, `{"model":"openai/gpt-4o"}`)
	if expiredCtx.Response.StatusCode() != fasthttp.StatusUnauthorized {
		t.Fatalf("expired token: want 401, got %d", expiredCtx.Response.StatusCode())
	}
	if client.calls != 0 {
		t.Fatalf("rejected tokens must not invoke inference")
	}
	// Disabling the VK through the member handler revokes the bound temp token.
	vkHandler := NewMemberVirtualKeyHandler(store, nil)
	vkHandler.SetTempTokenService(svc)
	disableCtx := memberLogsCtx("u-1", fasthttp.MethodPost, "/api/member/virtual-keys/vk-good/disable", "")
	disableCtx.SetUserValue("vk_id", "vk-good")
	vkHandler.disableVirtualKey(disableCtx)
	if disableCtx.Response.StatusCode() != fasthttp.StatusOK {
		t.Fatalf("disable VK: want 200, got %d body=%s", disableCtx.Response.StatusCode(), disableCtx.Response.Body())
	}
	afterDisable := executeSelfTestWithToken(t, h, svc, "vk-good", issued.Token, `{"model":"openai/gpt-4o"}`)
	if afterDisable.Response.StatusCode() != fasthttp.StatusUnauthorized {
		t.Fatalf("token after disable: want 401, got %d", afterDisable.Response.StatusCode())
	}
	if client.calls != 0 {
		t.Fatalf("revoked token must not invoke inference")
	}

	// A token minted for an existing active VK whose VK becomes disabled after
	// issue is rejected by the execute handler and consumed (no inference call).
	otherStore := seedSelfTestStore(t)
	otherSvc := newSelfTestService(t, otherStore)
	otherClient := &fakeSelfTestClient{resp: &schemas.BifrostChatResponse{Model: "gpt-4o"}}
	otherH := NewMemberSelfTestHandler(otherStore, otherSvc, otherClient, nil)
	issued2 := issueSelfTestToken(t, otherH, "u-1", "vk-good")
	vk, _ := otherStore.GetVirtualKey(context.Background(), "vk-good")
	vk.IsActive = schemas.Ptr(false)
	if err := otherStore.UpdateVirtualKey(context.Background(), vk); err != nil {
		t.Fatalf("deactivate VK: %v", err)
	}
	inactiveExec := executeSelfTestWithToken(t, otherH, otherSvc, "vk-good", issued2.Token, `{"model":"openai/gpt-4o"}`)
	if inactiveExec.Response.StatusCode() != fasthttp.StatusNotFound {
		t.Fatalf("inactive VK execute: want 404, got %d body=%s", inactiveExec.Response.StatusCode(), inactiveExec.Response.Body())
	}
	if otherClient.calls != 0 {
		t.Fatalf("inactive VK must not invoke inference")
	}
	if row, _ := otherStore.GetTempTokenByHash(context.Background(), encrypt.HashSHA256(issued2.Token)); row != nil {
		t.Fatal("token should be consumed after inactive VK rejection")
	}

	// A token from a different scope is rejected even if its route pattern matches.
	customStore := seedSelfTestStore(t)
	customSvc := newSelfTestService(t, customStore)
	otherScope := temptoken.Scope{
		Name:             "other_scope",
		AllowedRoutes:    []temptoken.RoutePattern{{Method: "POST", Path: "/api/member/self-test/{id}"}},
		ResourceIDInPath: "{id}",
		MaxTTL:           5 * time.Minute,
	}
	if err := customSvc.Registry().Register(otherScope); err != nil {
		t.Fatalf("register other scope: %v", err)
	}
	otherToken, err := customSvc.Mint(context.Background(), "other_scope", "vk-good", time.Minute)
	if err != nil {
		t.Fatalf("mint other scope token: %v", err)
	}
	foreignScopeCtx := executeSelfTestWithToken(t, NewMemberSelfTestHandler(customStore, customSvc, &fakeSelfTestClient{}, nil), customSvc, "vk-good", otherToken, `{"model":"openai/gpt-4o"}`)
	if foreignScopeCtx.Response.StatusCode() != fasthttp.StatusUnauthorized {
		t.Fatalf("foreign scope: want 401, got %d", foreignScopeCtx.Response.StatusCode())
	}

	// revokeMemberSelfTestTokens deletes tokens bound to the given VKs.
	revokeStore := seedSelfTestStore(t)
	revokeSvc := newSelfTestService(t, revokeStore)
	revokeH := NewMemberSelfTestHandler(revokeStore, revokeSvc, &fakeSelfTestClient{}, nil)
	revToken := issueSelfTestToken(t, revokeH, "u-1", "vk-good")
	revokeMemberSelfTestTokens(context.Background(), revokeSvc, []string{"vk-good"})
	if row, _ := revokeStore.GetTempTokenByHash(context.Background(), encrypt.HashSHA256(revToken.Token)); row != nil {
		t.Fatal("revoke helper left token row behind")
	}
}
