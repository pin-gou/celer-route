package handlers

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/fasthttp/router"
	"github.com/pin-gou/celer-route/core/schemas"
	"github.com/pin-gou/celer-route/framework/configstore"
	"github.com/pin-gou/celer-route/framework/configstore/tables"
	"github.com/valyala/fasthttp"
)

// unsafeTeamKeysStore is a hermetic ConfigStore exposing only GetVirtualKeys,
// which is the single call the audit endpoint makes. Rows are returned verbatim
// so the test can seed exactly the ownership/governance shapes that matter.
type unsafeTeamKeysStore struct {
	configstore.ConfigStore
	rows  []tables.TableVirtualKey
	calls int
}

func (s *unsafeTeamKeysStore) GetVirtualKeys(_ context.Context) ([]tables.TableVirtualKey, error) {
	s.calls++
	return s.rows, nil
}

func (s *unsafeTeamKeysStore) GetAuthConfig(_ context.Context) (*configstore.AuthConfig, error) {
	return &configstore.AuthConfig{
		AdminUserName: schemas.NewSecretVar("admin"),
		AdminPassword: schemas.NewSecretVar("hashed"),
		IsEnabled:     true,
	}, nil
}

func (s *unsafeTeamKeysStore) GetClientConfig(_ context.Context) (*configstore.ClientConfig, error) {
	return &configstore.ClientConfig{}, nil
}

func (s *unsafeTeamKeysStore) GetSession(_ context.Context, token string) (*tables.SessionsTable, error) {
	if token == "member-session-token" {
		return &tables.SessionsTable{
			Token:     token,
			Kind:      tables.SessionKindMember,
			ExpiresAt: time.Now().Add(time.Hour),
		}, nil
	}
	return nil, nil
}

type unsafeTeamKeysResponse struct {
	VirtualKeys []struct {
		VirtualKeyID      string   `json:"virtual_key_id"`
		Name              string   `json:"name"`
		Owner             string   `json:"owner"`
		TeamID            string   `json:"team_id"`
		TeamName          string   `json:"team_name"`
		AffectedProviders []string `json:"affected_providers"`
		CreatedAt         string   `json:"created_at"`
		UpdatedAt         string   `json:"updated_at"`
	} `json:"virtual_keys"`
	Count      int    `json:"count"`
	TotalCount int    `json:"total_count"`
	Limit      int    `json:"limit"`
	Offset     int    `json:"offset"`
	Note       string `json:"note"`
}

func unsafeTeamKeysCtx(t *testing.T, query string) *fasthttp.RequestCtx {
	t.Helper()
	ctx := newTestRequestCtx("")
	path := "/api/governance/virtual-keys/unsafe-team-keys"
	if query != "" {
		path += "?" + query
	}
	ctx.Request.SetRequestURI(path)
	return ctx
}

func decodeUnsafeTeamKeys(t *testing.T, ctx *fasthttp.RequestCtx) unsafeTeamKeysResponse {
	t.Helper()
	if ctx.Response.StatusCode() != fasthttp.StatusOK {
		t.Fatalf("want 200, got %d (body=%s)", ctx.Response.StatusCode(), ctx.Response.Body())
	}
	var resp unsafeTeamKeysResponse
	if err := json.Unmarshal(ctx.Response.Body(), &resp); err != nil {
		t.Fatalf("decode response: %v (body=%s)", err, ctx.Response.Body())
	}
	return resp
}

func unsafeTeamKeysFixture() (*unsafeTeamKeysStore, []tables.TableVirtualKey) {
	now := time.Now().UTC()
	rows := []tables.TableVirtualKey{
		{
			// Team-owned key with the unsafe flag on two providers.
			ID: "vk-team", Name: "team-shared", TeamID: schemas.Ptr("team-1"),
			Team: &tables.TableTeam{ID: "team-1", Name: "Team One"},
			ProviderConfigs: []tables.TableVirtualKeyProviderConfig{
				{
					Provider: "openai", AllowAllKeys: true,
					Keys: []tables.TableKey{
						{KeyID: "key-secret-marker", Name: "secret-key-name", Value: *schemas.NewSecretVar("sk-secret-marker")},
					},
				},
				{Provider: "anthropic", AllowAllKeys: true},
			},
			CreatedAt: now, UpdatedAt: now,
		},
		{
			// Member-owned key governed by a team (P3b shape).
			ID: "vk-member", Name: "member-key", UserID: schemas.Ptr("user-1"), ScopeTeamID: schemas.Ptr("team-1"),
			ScopeTeam: &tables.TableTeam{ID: "team-1", Name: "Team One"},
			ProviderConfigs: []tables.TableVirtualKeyProviderConfig{
				{Provider: "openai", AllowAllKeys: true},
			},
			CreatedAt: now, UpdatedAt: now,
		},
		{
			// No team anywhere: allow_all_keys is fine here (global key).
			ID: "vk-global", Name: "global-key",
			ProviderConfigs: []tables.TableVirtualKeyProviderConfig{
				{Provider: "openai", AllowAllKeys: true},
			},
			CreatedAt: now, UpdatedAt: now,
		},
		{
			// Team-owned but every provider lists explicit keys: safe.
			ID: "vk-safe", Name: "team-safe", TeamID: schemas.Ptr("team-1"),
			Team: &tables.TableTeam{ID: "team-1", Name: "Team One"},
			ProviderConfigs: []tables.TableVirtualKeyProviderConfig{
				{Provider: "openai", AllowAllKeys: false},
			},
			CreatedAt: now, UpdatedAt: now,
		},
		{
			// Another team, unsafe: proves the team_id filter.
			ID: "vk-team-2", Name: "team-two-shared", TeamID: schemas.Ptr("team-2"),
			Team: &tables.TableTeam{ID: "team-2", Name: "Team Two"},
			ProviderConfigs: []tables.TableVirtualKeyProviderConfig{
				{Provider: "gemini", AllowAllKeys: true},
			},
			CreatedAt: now, UpdatedAt: now,
		},
	}
	return &unsafeTeamKeysStore{rows: rows}, rows
}

// A team-owned VK and a team-scoped member VK both surface, with the owning /
// governing team id resolved and affected providers listed in a stable order.
// A non-team VK and a fully-explicit team VK must not appear.
func TestUnsafeTeamVirtualKeys_ListsTeamGovernedAllowAllKeys(t *testing.T) {
	store, _ := unsafeTeamKeysFixture()
	h := &GovernanceHandler{configStore: store}

	ctx := unsafeTeamKeysCtx(t, "")
	h.getUnsafeTeamVirtualKeys(ctx)
	resp := decodeUnsafeTeamKeys(t, ctx)

	if store.calls != 1 {
		t.Fatalf("expected exactly one GetVirtualKeys call, got %d", store.calls)
	}
	if resp.TotalCount != 3 {
		t.Fatalf("expected 3 unsafe keys (2 in team-1, 1 in team-2), got %d: %+v", resp.TotalCount, resp.VirtualKeys)
	}
	byID := map[string]int{}
	for i, vk := range resp.VirtualKeys {
		byID[vk.VirtualKeyID] = i
		// created_at / updated_at must be RFC3339 strings, not zero values.
		if _, err := time.Parse(time.RFC3339, vk.CreatedAt); err != nil {
			t.Fatalf("%s created_at is not RFC3339: %q", vk.VirtualKeyID, vk.CreatedAt)
		}
	}
	if _, ok := byID["vk-global"]; ok {
		t.Fatalf("a VK with no team affiliation must not be reported")
	}
	if _, ok := byID["vk-safe"]; ok {
		t.Fatalf("a team VK with only explicit keys must not be reported")
	}

	teamKey := resp.VirtualKeys[byID["vk-team"]]
	if teamKey.Owner != "team" || teamKey.TeamID != "team-1" || teamKey.TeamName != "Team One" {
		t.Fatalf("team-owned row resolved wrong: %+v", teamKey)
	}
	if len(teamKey.AffectedProviders) != 2 || teamKey.AffectedProviders[0] != "anthropic" || teamKey.AffectedProviders[1] != "openai" {
		t.Fatalf("affected_providers got %v, want [anthropic openai]", teamKey.AffectedProviders)
	}

	memberKey := resp.VirtualKeys[byID["vk-member"]]
	if memberKey.Owner != "user" || memberKey.TeamID != "team-1" || memberKey.TeamName != "Team One" {
		t.Fatalf("team-scoped member row resolved wrong: %+v", memberKey)
	}
	if len(memberKey.AffectedProviders) != 1 || memberKey.AffectedProviders[0] != "openai" {
		t.Fatalf("member affected_providers got %v, want [openai]", memberKey.AffectedProviders)
	}
	if resp.Note == "" {
		t.Fatalf("response must carry a remediation note")
	}
}

// team_id filters on the effective team (owner id or scope id), not just one
// column, so a member VK governed by the team is included.
func TestUnsafeTeamVirtualKeys_TeamFilter(t *testing.T) {
	store, _ := unsafeTeamKeysFixture()
	h := &GovernanceHandler{configStore: store}

	ctx := unsafeTeamKeysCtx(t, "team_id=team-2")
	h.getUnsafeTeamVirtualKeys(ctx)
	resp := decodeUnsafeTeamKeys(t, ctx)

	if resp.TotalCount != 1 || len(resp.VirtualKeys) != 1 || resp.VirtualKeys[0].VirtualKeyID != "vk-team-2" {
		t.Fatalf("team_id=team-2 should isolate vk-team-2, got %+v", resp.VirtualKeys)
	}

	ctx = unsafeTeamKeysCtx(t, "team_id=team-1")
	h.getUnsafeTeamVirtualKeys(ctx)
	resp = decodeUnsafeTeamKeys(t, ctx)
	if resp.TotalCount != 2 {
		t.Fatalf("team_id=team-1 should report the owned and the member key, got %d", resp.TotalCount)
	}
	for _, vk := range resp.VirtualKeys {
		if vk.TeamID != "team-1" {
			t.Fatalf("filter leaked a row from %q", vk.TeamID)
		}
	}
}

// Pagination is applied after the safety filter, so total_count counts unsafe
// keys and count is the page size.
func TestUnsafeTeamVirtualKeys_Pagination(t *testing.T) {
	store, _ := unsafeTeamKeysFixture()
	h := &GovernanceHandler{configStore: store}

	ctx := unsafeTeamKeysCtx(t, "limit=1&offset=1")
	h.getUnsafeTeamVirtualKeys(ctx)
	resp := decodeUnsafeTeamKeys(t, ctx)

	if resp.TotalCount != 3 {
		t.Fatalf("total_count got %d, want 3", resp.TotalCount)
	}
	if resp.Count != 1 || len(resp.VirtualKeys) != 1 {
		t.Fatalf("page size got %d (len %d), want 1", resp.Count, len(resp.VirtualKeys))
	}
	if resp.Limit != 1 || resp.Offset != 1 {
		t.Fatalf("echoed pagination got limit=%d offset=%d", resp.Limit, resp.Offset)
	}

	ctx = unsafeTeamKeysCtx(t, "limit=5&offset=99")
	h.getUnsafeTeamVirtualKeys(ctx)
	resp = decodeUnsafeTeamKeys(t, ctx)
	if resp.Count != 0 || len(resp.VirtualKeys) != 0 {
		t.Fatalf("an out-of-range offset must yield an empty page, got %+v", resp.VirtualKeys)
	}
	if resp.TotalCount != 3 {
		t.Fatalf("total_count must stay stable at 3, got %d", resp.TotalCount)
	}
}

// The response is a whitelist view: no provider key values, key names, or
// provider-config metadata (config_hash/mcp_configs/keys) may leak through.
func TestUnsafeTeamVirtualKeys_ResponseOmitsProviderKeyMetadata(t *testing.T) {
	store, _ := unsafeTeamKeysFixture()
	h := &GovernanceHandler{configStore: store}

	ctx := unsafeTeamKeysCtx(t, "")
	h.getUnsafeTeamVirtualKeys(ctx)
	if ctx.Response.StatusCode() != fasthttp.StatusOK {
		t.Fatalf("want 200, got %d", ctx.Response.StatusCode())
	}

	body := string(ctx.Response.Body())
	for _, forbidden := range []string{
		"sk-secret-marker", "secret-key-name", "key-secret-marker",
		`"provider_configs"`, `"mcp_configs"`, `"config_hash"`, `"keys"`, `"key_id"`, `"value"`,
	} {
		if strings.Contains(body, forbidden) {
			t.Fatalf("response leaked %q: %s", forbidden, body)
		}
	}

	var raw struct {
		VirtualKeys []map[string]any `json:"virtual_keys"`
	}
	if err := json.Unmarshal(ctx.Response.Body(), &raw); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if len(raw.VirtualKeys) == 0 {
		t.Fatal("expected at least one unsafe row")
	}
	allowedFields := map[string]bool{
		"virtual_key_id": true, "name": true, "owner": true, "team_id": true,
		"team_name": true, "affected_providers": true, "created_at": true, "updated_at": true,
	}
	for _, row := range raw.VirtualKeys {
		if len(row) != len(allowedFields) {
			t.Fatalf("row has unexpected field set: %+v", row)
		}
		for field := range row {
			if !allowedFields[field] {
				t.Fatalf("row leaked unexpected field %q: %+v", field, row)
			}
		}
	}
}

// The audit endpoint is an admin route: a member-kind session must be rejected
// by the admin auth middleware before the handler runs.
func TestUnsafeTeamVirtualKeys_RejectsMemberSession(t *testing.T) {
	store, _ := unsafeTeamKeysFixture()
	am, err := InitAuthMiddleware(store, nil, nil, "")
	if err != nil {
		t.Fatalf("InitAuthMiddleware: %v", err)
	}
	r := router.New()
	h := &GovernanceHandler{configStore: store}
	h.RegisterRoutes(r, am.APIMiddleware())

	ctx := unsafeTeamKeysCtx(t, "")
	ctx.Request.Header.SetCookie("token", "member-session-token")
	handler, _ := r.Lookup(fasthttp.MethodGet, "/api/governance/virtual-keys/unsafe-team-keys", ctx)
	if handler == nil {
		t.Fatal("unsafe-team-keys route not registered")
	}
	handler(ctx)

	if ctx.Response.StatusCode() != fasthttp.StatusUnauthorized {
		t.Fatalf("member session should get 401, got %d (body=%s)", ctx.Response.StatusCode(), ctx.Response.Body())
	}
	if store.calls != 0 {
		t.Fatalf("handler must not run for a member session; GetVirtualKeys calls = %d", store.calls)
	}
}

// The audit route is a sibling of /virtual-keys/{vk_id}; registering it after
// the parameterised route would shadow it. Pin that it is registered exactly
// once under the static path.
func TestUnsafeTeamVirtualKeys_RouteRegistered(t *testing.T) {
	r := router.New()
	h := &GovernanceHandler{}
	h.RegisterRoutes(r)

	if got := countRegisteredRoute(r, fasthttp.MethodGet, "/api/governance/virtual-keys/unsafe-team-keys"); got != 1 {
		t.Fatalf("unsafe-team-keys registrations = %d, want 1", got)
	}
	ctx := &fasthttp.RequestCtx{}
	handler, _ := r.Lookup(fasthttp.MethodGet, "/api/governance/virtual-keys/unsafe-team-keys", ctx)
	if handler == nil {
		t.Fatalf("static audit route is not reachable")
	}
}
