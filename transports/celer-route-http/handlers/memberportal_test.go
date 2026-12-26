package handlers

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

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
	memberships  []tables.TableTeamMember
	teamVKs          []tables.TableVirtualKey
	teamPolicies     []tables.TableTeamModelPolicy
	teamMemberQuotas []tables.TableTeamMemberQuota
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

func (f *fakeMemberPortalStore) GetUserTeamMemberships(_ context.Context, userID string) ([]tables.TableTeamMember, error) {
	var out []tables.TableTeamMember
	for _, m := range f.memberships {
		if m.UserID == userID {
			out = append(out, m)
		}
	}
	return out, nil
}

func (f *fakeMemberPortalStore) GetVirtualKeysPaginated(_ context.Context, params configstore.VirtualKeyQueryParams) ([]tables.TableVirtualKey, int64, error) {
	var out []tables.TableVirtualKey
	for i := range f.teamVKs {
		vk := f.teamVKs[i]
		if params.TeamID != "" && (vk.TeamID == nil || *vk.TeamID != params.TeamID) {
			continue
		}
		out = append(out, vk)
	}
	return out, int64(len(out)), nil
}

func (f *fakeMemberPortalStore) ListTeamModelPolicies(_ context.Context, teamID string) ([]tables.TableTeamModelPolicy, error) {
	var out []tables.TableTeamModelPolicy
	for _, p := range f.teamPolicies {
		if p.TeamID == teamID {
			out = append(out, p)
		}
	}
	return out, nil
}

func (f *fakeMemberPortalStore) ListTeamMemberQuotasByUser(_ context.Context, userID string) ([]tables.TableTeamMemberQuota, error) {
	var out []tables.TableTeamMemberQuota
	for _, q := range f.teamMemberQuotas {
		if q.UserID == userID {
			out = append(out, q)
		}
	}
	return out, nil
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
	TeamScopes []struct {
		TeamID   string `json:"team_id"`
		TeamName string `json:"team_name"`
		Budgets  []struct {
			ID            string    `json:"id"`
			MaxLimit      float64   `json:"max_limit"`
			CurrentUsage  float64   `json:"current_usage"`
			ResetDuration string    `json:"reset_duration"`
			LastReset     time.Time `json:"last_reset"`
		} `json:"budgets"`
		RateLimit *struct {
			ID string `json:"id"`
		} `json:"rate_limit"`
	} `json:"team_scopes"`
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
	if resp.TeamScopes == nil || len(resp.TeamScopes) != 0 {
		t.Fatalf("want empty team_scopes array, got %v", resp.TeamScopes)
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

// TestMemberQuotaReturnsTeamScopesForActiveTeamsOnly pins the read-only team
// budget waterline: only active memberships are returned, with the team's
// preloaded budgets and rate limit, and invited/removed teams never leak.
func TestMemberQuotaReturnsTeamScopesForActiveTeamsOnly(t *testing.T) {
	lastReset := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	store := &fakeMemberPortalStore{
		memberships: []tables.TableTeamMember{
			{TeamID: "team-a", UserID: "u-1", Status: tables.TeamMemberStatusActive},
			{TeamID: "team-b", UserID: "u-1", Status: tables.TeamMemberStatusInvited},
			{TeamID: "team-c", UserID: "u-1", Status: tables.TeamMemberStatusRemoved},
			{TeamID: "team-d", UserID: "u-2", Status: tables.TeamMemberStatusActive},
		},
		teams: map[string]tables.TableTeam{
			"team-a": {
				ID:   "team-a",
				Name: "Alpha Team",
				Budgets: []tables.TableBudget{{
					ID:            "b-a",
					MaxLimit:      100,
					CurrentUsage:  25,
					ResetDuration: "1M",
					LastReset:     lastReset,
				}},
				RateLimit: &tables.TableRateLimit{ID: "rl-a"},
			},
			"team-b": {ID: "team-b", Name: "Beta Team", Budgets: []tables.TableBudget{{ID: "b-b", MaxLimit: 999}}},
			"team-c": {ID: "team-c", Name: "Gamma Team", Budgets: []tables.TableBudget{{ID: "b-c", MaxLimit: 999}}},
			"team-d": {ID: "team-d", Name: "Delta Team", Budgets: []tables.TableBudget{{ID: "b-d", MaxLimit: 999}}},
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
	if len(resp.TeamScopes) != 1 {
		t.Fatalf("want one active team scope, got %d (body=%s)", len(resp.TeamScopes), ctx.Response.Body())
	}
	scope := resp.TeamScopes[0]
	if scope.TeamID != "team-a" || scope.TeamName != "Alpha Team" {
		t.Fatalf("unexpected team scope identity: %+v", scope)
	}
	if len(scope.Budgets) != 1 {
		t.Fatalf("want one team budget, got %d", len(scope.Budgets))
	}
	budget := scope.Budgets[0]
	if budget.ID != "b-a" || budget.MaxLimit != 100 || budget.CurrentUsage != 25 || budget.ResetDuration != "1M" || !budget.LastReset.Equal(lastReset) {
		t.Fatalf("unexpected team budget: %+v", budget)
	}
	if scope.RateLimit == nil || scope.RateLimit.ID != "rl-a" {
		t.Fatalf("want preloaded team rate limit, got %+v", scope.RateLimit)
	}
	body := string(ctx.Response.Body())
	for _, forbidden := range []string{"team-b", "team-c", "team-d", "b-b", "b-c", "b-d", "Beta Team", "Gamma Team", "Delta Team"} {
		if strings.Contains(body, forbidden) {
			t.Fatalf("response leaked non-active/foreign team data %q: %s", forbidden, body)
		}
	}
}

// memberSetupGuideResponse mirrors the additive setup-guide wire fields used
// by the member portal.
type memberSetupGuideProvider struct {
	Provider          string   `json:"provider"`
	AllowedModels     []string `json:"allowed_models"`
	BlacklistedModels []string `json:"blacklisted_models"`
}

type memberSetupGuideResponse struct {
	BaseURL    string `json:"base_url"`
	Docs       string `json:"docs"`
	TeamAccess []struct {
		TeamID            string                     `json:"team_id"`
		TeamName          string                     `json:"team_name"`
		SharedConfigReady bool                       `json:"shared_config_ready"`
		Providers         []memberSetupGuideProvider `json:"providers"`
	} `json:"team_access"`
}

// TestMemberSetupGuideTeamAccess pins the team model visibility contract:
// active teams expose effective provider/model constraints derived from the
// template VK + team policies (intersection with blacklist priority), provider
// key secrets/ids never appear in the response, legacy keyless templates are
// marked not ready, non-active teams are omitted, and docs point at the public
// documentation site.
func TestMemberSetupGuideTeamAccess(t *testing.T) {
	const leakSecret = "sk-team-provider-secret-must-not-leak"
	store := &fakeMemberPortalStore{
		memberships: []tables.TableTeamMember{
			{TeamID: "team-a", UserID: "u-1", Status: tables.TeamMemberStatusActive},
			{TeamID: "team-b", UserID: "u-1", Status: tables.TeamMemberStatusActive},
			{TeamID: "team-c", UserID: "u-1", Status: tables.TeamMemberStatusInvited},
		},
		teams: map[string]tables.TableTeam{
			"team-a": {ID: "team-a", Name: "Alpha Team"},
			"team-b": {ID: "team-b", Name: "Beta Team"},
			"team-c": {ID: "team-c", Name: "Gamma Team"},
		},
		teamVKs: []tables.TableVirtualKey{
			{
				ID:       "vk-team-a",
				Name:     "Team A Shared",
				IsActive: schemas.Ptr(true),
				TeamID:   schemas.Ptr("team-a"),
				ProviderConfigs: []tables.TableVirtualKeyProviderConfig{
					{
						Provider:          "openai",
						AllowedModels:     schemas.WhiteList{"gpt-4o", "gpt-4o-mini", "gpt-3.5-turbo"},
						BlacklistedModels: schemas.BlackList{},
						Keys: []tables.TableKey{{
							ID:    1,
							Name:  "team-prod-key",
							KeyID: "key-1",
							Value: *schemas.NewSecretVar(leakSecret),
						}},
					},
					{
						Provider:          "anthropic",
						AllowedModels:     schemas.WhiteList{"*"},
						BlacklistedModels: schemas.BlackList{},
						Keys: []tables.TableKey{{
							ID:    2,
							Name:  "team-anthropic-key",
							KeyID: "key-2",
							Value: *schemas.NewSecretVar("sk-anthropic-secret"),
						}},
					},
				},
			},
			{
				ID:       "vk-team-b-legacy",
				Name:     "Legacy Team B Shared",
				IsActive: schemas.Ptr(true),
				TeamID:   schemas.Ptr("team-b"),
				ProviderConfigs: []tables.TableVirtualKeyProviderConfig{{
					Provider:          "openai",
					AllowedModels:     schemas.WhiteList{"*"},
					BlacklistedModels: schemas.BlackList{},
					AllowAllKeys:      true,
					Keys:              nil,
				}},
			},
			{
				ID:       "vk-team-c",
				Name:     "Team C Shared",
				IsActive: schemas.Ptr(true),
				TeamID:   schemas.Ptr("team-c"),
				ProviderConfigs: []tables.TableVirtualKeyProviderConfig{{
					Provider:      "openai",
					AllowedModels: schemas.WhiteList{"*"},
					Keys:          []tables.TableKey{{ID: 3, KeyID: "key-3"}},
				}},
			},
		},
		teamPolicies: []tables.TableTeamModelPolicy{
			{
				TeamID:            "team-a",
				Provider:          "openai",
				AllowedModels:     []string{"gpt-4o", "gpt-4o-mini", "o1"},
				BlacklistedModels: []string{"gpt-4o-mini"},
			},
			{
				TeamID:            "team-a",
				Provider:          "anthropic",
				AllowedModels:     []string{"*"},
				BlacklistedModels: []string{"claude-2"},
			},
		},
	}
	h := &MemberPortalHandler{store: store}
	ctx := newMemberQuotaCtx("u-1")
	h.setupGuide(ctx)

	if ctx.Response.StatusCode() != fasthttp.StatusOK {
		t.Fatalf("want 200, got %d (body=%s)", ctx.Response.StatusCode(), ctx.Response.Body())
	}
	body := ctx.Response.Body()
	for _, forbidden := range []string{leakSecret, "sk-anthropic-secret", "team-prod-key", "team-anthropic-key", "provider_configs", "key_id", "key-1", "key-2"} {
		if strings.Contains(string(body), forbidden) {
			t.Fatalf("setup-guide leaked provider key metadata %q: %s", forbidden, body)
		}
	}
	var resp memberSetupGuideResponse
	if err := json.Unmarshal(body, &resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if resp.Docs != memberDocsURL {
		t.Fatalf("want docs %q, got %q", memberDocsURL, resp.Docs)
	}
	if strings.Contains(resp.Docs, "github.com/pin-gou/celer-route") {
		t.Fatalf("docs must point at the public docs site, got %q", resp.Docs)
	}
	if len(resp.TeamAccess) != 2 {
		t.Fatalf("want two active teams, got %d (body=%s)", len(resp.TeamAccess), body)
	}
	teamA, teamB := resp.TeamAccess[0], resp.TeamAccess[1]
	if teamA.TeamID != "team-a" || teamA.TeamName != "Alpha Team" {
		t.Fatalf("unexpected first team: %+v", teamA)
	}
	if !teamA.SharedConfigReady {
		t.Fatalf("team-a should be ready: %+v", teamA)
	}
	if len(teamA.Providers) != 2 {
		t.Fatalf("want two providers for team-a, got %d", len(teamA.Providers))
	}
	providers := map[string]memberSetupGuideProvider{}
	for _, p := range teamA.Providers {
		providers[p.Provider] = p
	}
	openai, ok := providers["openai"]
	if !ok {
		t.Fatalf("missing openai provider: %+v", teamA.Providers)
	}
	if len(openai.AllowedModels) != 1 || openai.AllowedModels[0] != "gpt-4o" {
		t.Fatalf("want policy intersection minus blacklist [gpt-4o], got %v", openai.AllowedModels)
	}
	if len(openai.BlacklistedModels) != 1 || openai.BlacklistedModels[0] != "gpt-4o-mini" {
		t.Fatalf("want blacklist [gpt-4o-mini], got %v", openai.BlacklistedModels)
	}
	anthropic, ok := providers["anthropic"]
	if !ok {
		t.Fatalf("missing anthropic provider: %+v", teamA.Providers)
	}
	if len(anthropic.AllowedModels) != 1 || anthropic.AllowedModels[0] != "*" {
		t.Fatalf("wildcard allowlist should stay readable: %+v", anthropic)
	}
	if len(anthropic.BlacklistedModels) != 1 || anthropic.BlacklistedModels[0] != "claude-2" {
		t.Fatalf("want anthropic blacklist [claude-2], got %v", anthropic.BlacklistedModels)
	}
	if teamB.TeamID != "team-b" || teamB.SharedConfigReady {
		t.Fatalf("legacy keyless template must not be ready: %+v", teamB)
	}
	if teamB.Providers == nil || len(teamB.Providers) != 0 {
		t.Fatalf("legacy keyless template should expose no usable providers, got %v", teamB.Providers)
	}
	if strings.Contains(string(body), "team-c") || strings.Contains(string(body), "Gamma Team") {
		t.Fatalf("invited team leaked into team_access: %s", body)
	}
}

// TestMemberSetupGuideTeamAccessEmptyWhenNoTeams pins the empty array shape.
func TestMemberSetupGuideTeamAccessEmptyWhenNoTeams(t *testing.T) {
	h := &MemberPortalHandler{store: &fakeMemberPortalStore{}}
	ctx := newMemberQuotaCtx("u-1")
	h.setupGuide(ctx)

	if ctx.Response.StatusCode() != fasthttp.StatusOK {
		t.Fatalf("want 200, got %d (body=%s)", ctx.Response.StatusCode(), ctx.Response.Body())
	}
	var resp memberSetupGuideResponse
	if err := json.Unmarshal(ctx.Response.Body(), &resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if resp.TeamAccess == nil || len(resp.TeamAccess) != 0 {
		t.Fatalf("want empty team_access array, got %v", resp.TeamAccess)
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
	InactiveVirtualKeys []map[string]any `json:"inactive_virtual_keys"`
	Count               int              `json:"count"`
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
	if resp.InactiveVirtualKeys == nil {
		t.Fatal("inactive_virtual_keys must be an empty array, not null")
	}
	if len(resp.InactiveVirtualKeys) != 0 {
		t.Fatalf("want no inactive keys, got %v", resp.InactiveVirtualKeys)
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

// TestMemberListVirtualKeysSplitsInactiveKeys pins the additive inactive
// partition: virtual_keys stays active-only (unchanged contract), inactive
// disabled/expired keys of the caller surface separately with a readable status,
// other members' keys never appear, and no secret/provider metadata leaks.
func TestMemberListVirtualKeysSplitsInactiveKeys(t *testing.T) {
	const disabledSecret = "bfvk-disabled-must-not-leak"
	const expiredSecret = "bfvk-expired-must-not-leak"
	const foreignSecret = "bfvk-foreign-must-not-leak"
	past := time.Now().UTC().Add(-time.Hour)
	store := &fakeMemberPortalStore{
		virtualKeys: []tables.TableVirtualKey{
			{
				ID:     "vk-active",
				Name:   "active-key",
				UserID: schemas.Ptr("u-1"),
				Value:  *schemas.NewSecretVar("bfvk-active"),
			},
			{
				ID:          "vk-disabled",
				Name:        "disabled-key",
				UserID:      schemas.Ptr("u-1"),
				ScopeTeamID: schemas.Ptr("team-a"),
				IsActive:    schemas.Ptr(false),
				Value:       *schemas.NewSecretVar(disabledSecret),
				ProviderConfigs: []tables.TableVirtualKeyProviderConfig{{
					Provider: "openai",
					Keys:     []tables.TableKey{{KeyID: "key-1", Name: "team-prod-key"}},
				}},
			},
			{
				ID:          "vk-expired",
				Name:        "expired-key",
				UserID:      schemas.Ptr("u-1"),
				ScopeTeamID: schemas.Ptr("team-a"),
				IsActive:    schemas.Ptr(true),
				ExpiresAt:   &past,
				Value:       *schemas.NewSecretVar(expiredSecret),
			},
			{
				ID:       "vk-foreign",
				Name:     "foreign-key",
				UserID:   schemas.Ptr("u-2"),
				IsActive: schemas.Ptr(false),
				Value:    *schemas.NewSecretVar(foreignSecret),
			},
		},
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
	body := ctx.Response.Body()
	for _, forbidden := range []string{disabledSecret, expiredSecret, foreignSecret, "team-prod-key", "vk-foreign"} {
		if strings.Contains(string(body), forbidden) {
			t.Fatalf("response must not leak %q: %s", forbidden, body)
		}
	}
	var resp struct {
		VirtualKeys []struct {
			ID string `json:"id"`
		} `json:"virtual_keys"`
		Count               int              `json:"count"`
		InactiveVirtualKeys []map[string]any `json:"inactive_virtual_keys"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if resp.Count != 1 || len(resp.VirtualKeys) != 1 || resp.VirtualKeys[0].ID != "vk-active" {
		t.Fatalf("active list must stay active-only, got count=%d keys=%v", resp.Count, resp.VirtualKeys)
	}
	if len(resp.InactiveVirtualKeys) != 2 {
		t.Fatalf("want two inactive keys, got %v", resp.InactiveVirtualKeys)
	}
	byID := map[string]map[string]any{}
	for _, raw := range resp.InactiveVirtualKeys {
		id, _ := raw["id"].(string)
		byID[id] = raw
		for _, forbidden := range []string{"value", "value_hash", "provider_configs", "mcp_configs", "keys", "rate_limit", "budgets"} {
			if _, ok := raw[forbidden]; ok {
				t.Fatalf("inactive key must not expose %q: %v", forbidden, raw)
			}
		}
	}
	disabled := byID["vk-disabled"]
	if disabled == nil || disabled["status"] != "disabled" || disabled["is_active"] != false {
		t.Fatalf("want disabled status for vk-disabled, got %v", disabled)
	}
	if disabled["team_name"] != "Alpha Team" {
		t.Fatalf("want team_name Alpha Team, got %v", disabled["team_name"])
	}
	expired := byID["vk-expired"]
	if expired == nil || expired["status"] != "expired" || expired["is_active"] != true {
		t.Fatalf("want expired status for vk-expired, got %v", expired)
	}
	if expired["expires_at"] == nil {
		t.Fatalf("expired key must carry expires_at, got %v", expired)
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
