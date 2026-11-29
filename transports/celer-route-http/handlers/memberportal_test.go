package handlers

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/pin-gou/celer-route/core/schemas"
	"github.com/pin-gou/celer-route/framework/configstore"
	"github.com/pin-gou/celer-route/framework/configstore/tables"
	"github.com/valyala/fasthttp"
)

// fakeMemberPortalStore is a hermetic store for the member-portal quota
// endpoint. Only the user-scoped model-config lookup is exercised; the
// embedded nil interface keeps every other method unimplemented on purpose so
// an accidental call fails loudly instead of silently returning zero values.
type fakeMemberPortalStore struct {
	configstore.ConfigStore
	modelConfigs []tables.TableModelConfig
	virtualKeys  []tables.TableVirtualKey
	teams        map[string]tables.TableTeam
	// teamLookups counts GetTeam calls so the list-path batching can be pinned
	// (one lookup per distinct team id, never per key).
	teamLookups int
}

func (f *fakeMemberPortalStore) GetModelConfigsByScopeAndScopeIDs(_ context.Context, scope string, scopeIDs []string) ([]tables.TableModelConfig, error) {
	wanted := make(map[string]bool, len(scopeIDs))
	for _, id := range scopeIDs {
		wanted[id] = true
	}
	var out []tables.TableModelConfig
	for _, mc := range f.modelConfigs {
		if mc.Scope != scope || mc.ScopeID == nil || !wanted[*mc.ScopeID] {
			continue
		}
		out = append(out, mc)
	}
	return out, nil
}

func (f *fakeMemberPortalStore) ListVirtualKeysByUserID(_ context.Context, userID string, _, _ int) ([]tables.TableVirtualKey, int64, error) {
	var out []tables.TableVirtualKey
	for _, vk := range f.virtualKeys {
		if vk.UserID != nil && *vk.UserID == userID {
			out = append(out, vk)
		}
	}
	return out, int64(len(out)), nil
}

func (f *fakeMemberPortalStore) GetTeam(_ context.Context, id string) (*tables.TableTeam, error) {
	f.teamLookups++
	if team, ok := f.teams[id]; ok {
		return &team, nil
	}
	return nil, nil
}

func (f *fakeMemberPortalStore) GetVirtualKey(_ context.Context, id string) (*tables.TableVirtualKey, error) {
	for i := range f.virtualKeys {
		if f.virtualKeys[i].ID == id {
			return &f.virtualKeys[i], nil
		}
	}
	return nil, nil
}

type memberQuotaResponse struct {
	UserID string `json:"user_id"`
	Scopes []struct {
		ModelConfigID string  `json:"model_config_id"`
		ModelName     string  `json:"model_name"`
		Provider      *string `json:"provider"`
		Budgets       []struct {
			ID            string  `json:"id"`
			MaxLimit      float64 `json:"max_limit"`
			ResetDuration string  `json:"reset_duration"`
			CurrentUsage  float64 `json:"current_usage"`
		} `json:"budgets"`
	} `json:"scopes"`
	Note string `json:"note"`
}

func newMemberQuotaCtx(userID string) *fasthttp.RequestCtx {
	ctx := &fasthttp.RequestCtx{}
	if userID != "" {
		ctx.SetUserValue(schemas.BifrostContextKeyMemberUserID, userID)
	}
	return ctx
}

// TestMemberQuotaRequiresSession pins that the endpoint refuses anonymous
// callers — identity is the whole authorization model here, so a missing
// session must never fall through to a user id from the request.
func TestMemberQuotaRequiresSession(t *testing.T) {
	h := &MemberPortalHandler{store: &fakeMemberPortalStore{}}
	ctx := newMemberQuotaCtx("")
	h.quota(ctx)

	if ctx.Response.StatusCode() != fasthttp.StatusUnauthorized {
		t.Fatalf("want 401, got %d (body=%s)", ctx.Response.StatusCode(), ctx.Response.Body())
	}
}

// TestMemberQuotaEmptyWhenNoneConfigured pins the no-quota shape the UI keys
// its empty state off: scopes must be an empty array, never null or an error.
func TestMemberQuotaEmptyWhenNoneConfigured(t *testing.T) {
	h := &MemberPortalHandler{store: &fakeMemberPortalStore{}}
	ctx := newMemberQuotaCtx("u-1")
	h.quota(ctx)

	if ctx.Response.StatusCode() != fasthttp.StatusOK {
		t.Fatalf("want 200, got %d (body=%s)", ctx.Response.StatusCode(), ctx.Response.Body())
	}
	var resp memberQuotaResponse
	if err := json.Unmarshal(ctx.Response.Body(), &resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if resp.UserID != "u-1" {
		t.Fatalf("want user_id u-1, got %q", resp.UserID)
	}
	if resp.Scopes == nil || len(resp.Scopes) != 0 {
		t.Fatalf("want empty scopes array, got %v", resp.Scopes)
	}
	if resp.Note != memberQuotaNote {
		t.Fatalf("want inference-only note, got %q", resp.Note)
	}
}

// TestMemberQuotaReturnsOwnBudget pins the happy path — the member's wildcard
// budget comes back with its persisted usage (the handler runs without a log
// store here, so it must degrade to current_usage instead of failing) and a
// member never sees another member's scope.
func TestMemberQuotaReturnsOwnBudget(t *testing.T) {
	store := &fakeMemberPortalStore{
		modelConfigs: []tables.TableModelConfig{
			{
				ID:        "mc-u1",
				ModelName: tables.ModelConfigAllModels,
				Scope:     tables.ModelConfigScopeUser,
				ScopeID:   schemas.Ptr("u-1"),
				Budgets: []tables.TableBudget{{
					ID:            "b-u1",
					MaxLimit:      10,
					ResetDuration: "1M",
					CurrentUsage:  2.5,
				}},
			},
			{
				ID:        "mc-u2",
				ModelName: tables.ModelConfigAllModels,
				Scope:     tables.ModelConfigScopeUser,
				ScopeID:   schemas.Ptr("u-2"),
				Budgets: []tables.TableBudget{{
					ID:            "b-u2",
					MaxLimit:      999,
					ResetDuration: "1M",
				}},
			},
		},
	}
	h := &MemberPortalHandler{store: store}
	ctx := newMemberQuotaCtx("u-1")
	h.quota(ctx)

	if ctx.Response.StatusCode() != fasthttp.StatusOK {
		t.Fatalf("want 200, got %d (body=%s)", ctx.Response.StatusCode(), ctx.Response.Body())
	}
	var resp memberQuotaResponse
	if err := json.Unmarshal(ctx.Response.Body(), &resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if len(resp.Scopes) != 1 {
		t.Fatalf("want exactly one scope, got %d", len(resp.Scopes))
	}
	scope := resp.Scopes[0]
	if scope.ModelConfigID != "mc-u1" {
		t.Fatalf("leaked another member's scope: %q", scope.ModelConfigID)
	}
	if scope.ModelName != tables.ModelConfigAllModels {
		t.Fatalf("want wildcard model, got %q", scope.ModelName)
	}
	if len(scope.Budgets) != 1 {
		t.Fatalf("want one budget, got %d", len(scope.Budgets))
	}
	if scope.Budgets[0].MaxLimit != 10 || scope.Budgets[0].CurrentUsage != 2.5 {
		t.Fatalf("unexpected budget: %+v", scope.Budgets[0])
	}
}

// memberListVKResponse mirrors the list wire shape for the team fields the
// member portal renders. Pointers keep nil (absent/null) distinct from "".
type memberListVKResponse struct {
	VirtualKeys []struct {
		ID          string  `json:"id"`
		Name        string  `json:"name"`
		TeamID      *string `json:"team_id"`
		ScopeTeamID *string `json:"scope_team_id"`
		TeamName    string  `json:"team_name"`
	} `json:"virtual_keys"`
	Count int `json:"count"`
}

// TestMemberListVirtualKeysReturnsScopeTeamForSelfServiceKey pins the shape
// P3b's self-service keys need: ownership is the member (TeamID nil) while the
// governance team lives in scope_team_id, and the list must name that team so
// the member portal is not left guessing.
func TestMemberListVirtualKeysReturnsScopeTeamForSelfServiceKey(t *testing.T) {
	store := &fakeMemberPortalStore{
		virtualKeys: []tables.TableVirtualKey{{
			ID:          "vk-scope",
			Name:        "member-key",
			UserID:      schemas.Ptr("u-1"),
			ScopeTeamID: schemas.Ptr("team-a"),
			Value:       *schemas.NewSecretVar("bfvk-secret-scope"),
			ProviderConfigs: []tables.TableVirtualKeyProviderConfig{{
				Provider: "openai",
				Keys:     []tables.TableKey{{KeyID: "key-1", Name: "team-prod-key"}},
			}},
		}},
		teams: map[string]tables.TableTeam{
			"team-a": {ID: "team-a", Name: "Alpha Team"},
		},
	}
	h := &MemberPortalHandler{store: store}
	ctx := newMemberQuotaCtx("u-1")
	h.listVirtualKeys(ctx)

	if ctx.Response.StatusCode() != fasthttp.StatusOK {
		t.Fatalf("want 200, got %d (body=%s)", ctx.Response.StatusCode(), ctx.Response.Body())
	}
	var resp memberListVKResponse
	if err := json.Unmarshal(ctx.Response.Body(), &resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if resp.Count != 1 || len(resp.VirtualKeys) != 1 {
		t.Fatalf("want exactly one key, got count=%d len=%d", resp.Count, len(resp.VirtualKeys))
	}
	got := resp.VirtualKeys[0]
	if got.TeamID != nil {
		t.Fatalf("self-service key must not report team_id, got %q", *got.TeamID)
	}
	if got.ScopeTeamID == nil || *got.ScopeTeamID != "team-a" {
		t.Fatalf("want scope_team_id team-a, got %v", got.ScopeTeamID)
	}
	if got.TeamName != "Alpha Team" {
		t.Fatalf("want team_name Alpha Team, got %q", got.TeamName)
	}
	if store.teamLookups != 1 {
		t.Fatalf("want one batched team lookup, got %d", store.teamLookups)
	}
}

// TestMemberListVirtualKeysReturnsTeamNameForTeamOwnedKey covers the legacy
// shape where the key is owned by the team itself (TeamID set, no scope).
// The name must still be resolved so both shapes render identically.
func TestMemberListVirtualKeysReturnsTeamNameForTeamOwnedKey(t *testing.T) {
	store := &fakeMemberPortalStore{
		virtualKeys: []tables.TableVirtualKey{{
			ID:     "vk-team",
			Name:   "legacy-team-key",
			UserID: schemas.Ptr("u-1"),
			TeamID: schemas.Ptr("team-b"),
			Value:  *schemas.NewSecretVar("bfvk-secret-team"),
		}},
		teams: map[string]tables.TableTeam{
			"team-b": {ID: "team-b", Name: "Beta Team"},
		},
	}
	h := &MemberPortalHandler{store: store}
	ctx := newMemberQuotaCtx("u-1")
	h.listVirtualKeys(ctx)

	if ctx.Response.StatusCode() != fasthttp.StatusOK {
		t.Fatalf("want 200, got %d (body=%s)", ctx.Response.StatusCode(), ctx.Response.Body())
	}
	var resp memberListVKResponse
	if err := json.Unmarshal(ctx.Response.Body(), &resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if len(resp.VirtualKeys) != 1 {
		t.Fatalf("want exactly one key, got %d", len(resp.VirtualKeys))
	}
	got := resp.VirtualKeys[0]
	if got.TeamID == nil || *got.TeamID != "team-b" {
		t.Fatalf("want team_id team-b, got %v", got.TeamID)
	}
	if got.ScopeTeamID != nil {
		t.Fatalf("legacy team-owned key must not report scope_team_id, got %q", *got.ScopeTeamID)
	}
	if got.TeamName != "Beta Team" {
		t.Fatalf("want team_name Beta Team, got %q", got.TeamName)
	}
}

// TestMemberListVirtualKeysOmitsSecrets pins the member boundary: the list may
// expose ids and names, never the key value or any provider-key metadata even
// when the stored row carries them.
func TestMemberListVirtualKeysOmitsSecrets(t *testing.T) {
	const secret = "bfvk-must-not-leak"
	store := &fakeMemberPortalStore{
		virtualKeys: []tables.TableVirtualKey{{
			ID:          "vk-scope",
			Name:        "member-key",
			UserID:      schemas.Ptr("u-1"),
			ScopeTeamID: schemas.Ptr("team-a"),
			Value:       *schemas.NewSecretVar(secret),
			ProviderConfigs: []tables.TableVirtualKeyProviderConfig{{
				Provider: "openai",
				Keys:     []tables.TableKey{{KeyID: "key-1", Name: "team-prod-key"}},
			}},
			MCPConfigs: []tables.TableVirtualKeyMCPConfig{{MCPClientName: "team-mcp"}},
		}},
		teams: map[string]tables.TableTeam{
			"team-a": {ID: "team-a", Name: "Alpha Team"},
		},
	}
	h := &MemberPortalHandler{store: store}
	ctx := newMemberQuotaCtx("u-1")
	h.listVirtualKeys(ctx)

	body := ctx.Response.Body()
	if strings.Contains(string(body), secret) {
		t.Fatalf("response leaked the virtual key value: %s", body)
	}
	var raw struct {
		VirtualKeys []map[string]any `json:"virtual_keys"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if len(raw.VirtualKeys) != 1 {
		t.Fatalf("want one key, got %d", len(raw.VirtualKeys))
	}
	for _, forbidden := range []string{"value", "value_hash", "provider_configs", "mcp_configs", "keys", "rate_limit", "budgets"} {
		if _, ok := raw.VirtualKeys[0][forbidden]; ok {
			t.Fatalf("response must not expose %q (body=%s)", forbidden, body)
		}
	}
}

// TestMemberVirtualKeyQuotaReturnsScopeTeam keeps the single-key quota shape
// aligned with the list: same team fields, same secret-free boundary.
func TestMemberVirtualKeyQuotaReturnsScopeTeam(t *testing.T) {
	store := &fakeMemberPortalStore{
		virtualKeys: []tables.TableVirtualKey{{
			ID:          "vk-scope",
			Name:        "member-key",
			UserID:      schemas.Ptr("u-1"),
			ScopeTeamID: schemas.Ptr("team-a"),
			Value:       *schemas.NewSecretVar("bfvk-secret-scope"),
		}},
		teams: map[string]tables.TableTeam{
			"team-a": {ID: "team-a", Name: "Alpha Team"},
		},
	}
	h := &MemberPortalHandler{store: store}
	ctx := newMemberQuotaCtx("u-1")
	ctx.SetUserValue("vk_id", "vk-scope")
	h.virtualKeyQuota(ctx)

	if ctx.Response.StatusCode() != fasthttp.StatusOK {
		t.Fatalf("want 200, got %d (body=%s)", ctx.Response.StatusCode(), ctx.Response.Body())
	}
	var resp struct {
		VirtualKeyID string  `json:"virtual_key_id"`
		ScopeTeamID  *string `json:"scope_team_id"`
		TeamName     string  `json:"team_name"`
	}
	if err := json.Unmarshal(ctx.Response.Body(), &resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if resp.VirtualKeyID != "vk-scope" {
		t.Fatalf("want vk-scope, got %q", resp.VirtualKeyID)
	}
	if resp.ScopeTeamID == nil || *resp.ScopeTeamID != "team-a" {
		t.Fatalf("want scope_team_id team-a, got %v", resp.ScopeTeamID)
	}
	if resp.TeamName != "Alpha Team" {
		t.Fatalf("want team_name Alpha Team, got %q", resp.TeamName)
	}
	if strings.Contains(string(ctx.Response.Body()), "bfvk-secret-scope") {
		t.Fatalf("quota response leaked the virtual key value: %s", ctx.Response.Body())
	}
}
