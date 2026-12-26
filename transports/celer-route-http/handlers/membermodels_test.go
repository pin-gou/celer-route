package handlers

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pin-gou/celer-route/core/schemas"
	"github.com/pin-gou/celer-route/framework/configstore/tables"
	"github.com/pin-gou/celer-route/framework/modelcatalog"
	"github.com/pin-gou/celer-route/framework/modelcatalog/datasheet"
	"github.com/valyala/fasthttp"
)

func memberModelsCatalog(t *testing.T) *modelcatalog.ModelCatalog {
	t.Helper()
	dir := t.TempDir()
	pricingPath := filepath.Join(dir, "pricing.json")
	pricingJSON := []byte(`{
		"gpt-4o": {
			"provider": "openai",
			"mode": "chat",
			"base_model": "gpt-4o",
			"max_input_tokens": 128000,
			"max_output_tokens": 16384,
			"input_cost_per_token": 0.0000025,
			"output_cost_per_token": 0.00001,
			"architecture": {
				"modality": "text+image->text",
				"input_modalities": ["text", "image"],
				"output_modalities": ["text"]
			}
		},
		"gpt-4o-mini": {
			"provider": "openai",
			"mode": "chat",
			"base_model": "gpt-4o-mini",
			"max_input_tokens": 128000,
			"max_output_tokens": 16384,
			"input_cost_per_token": 0.00000015,
			"output_cost_per_token": 0.0000006
		},
		"claude-sonnet-4": {
			"provider": "anthropic",
			"mode": "chat",
			"base_model": "claude-sonnet-4",
			"max_input_tokens": 200000,
			"max_output_tokens": 64000,
			"input_cost_per_token": 0.000003,
			"output_cost_per_token": 0.000015
		},
		"claude-2": {
			"provider": "anthropic",
			"mode": "chat",
			"base_model": "claude-2",
			"max_input_tokens": 100000,
			"max_output_tokens": 4096,
			"input_cost_per_token": 0.000008,
			"output_cost_per_token": 0.000024
		}
	}`)
	if err := os.WriteFile(pricingPath, pricingJSON, 0o600); err != nil {
		t.Fatalf("write pricing: %v", err)
	}
	paramsPath := filepath.Join(dir, "params.json")
	paramsJSON := []byte(`{
		"gpt-4o": {"mode": "chat", "model_parameters": [{"id": "temperature"}, {"id": "tools"}, {"id": "tool_choice"}]},
		"claude-sonnet-4": {"mode": "chat", "model_parameters": [{"id": "temperature"}, {"id": "tools"}]}
	}`)
	if err := os.WriteFile(paramsPath, paramsJSON, 0o600); err != nil {
		t.Fatalf("write params: %v", err)
	}
	ds := datasheet.New(nil, nil, datasheet.Config{
		URL:                "file://" + pricingPath,
		ModelParametersURL: "file://" + paramsPath,
	})
	if err := ds.LoadFromURLIntoMemory(t.Context()); err != nil {
		t.Fatalf("load pricing: %v", err)
	}
	if err := ds.LoadModelParamsFromURLIntoMemory(t.Context()); err != nil {
		t.Fatalf("load params: %v", err)
	}
	mc := modelcatalog.NewTestCatalogWithDatasheet(ds)
	mc.ReplaceKeyConfig(map[schemas.ModelProvider][]schemas.Key{
		schemas.OpenAI:    {{ID: "k-openai", Value: *schemas.NewSecretVar("sk-test-openai"), Models: []string{"gpt-4o", "gpt-4o-mini"}}},
		schemas.Anthropic: {{ID: "k-anthropic", Value: *schemas.NewSecretVar("sk-test-anthropic"), Models: []string{"claude-sonnet-4", "claude-2"}}},
	})
	return mc
}

func seedMemberModelsFixture() *fakeMemberPortalStore {
	const leakSecret = "sk-team-provider-secret-must-not-leak"
	openAIProviderConfig := tables.TableVirtualKeyProviderConfig{
		Provider:          "openai",
		AllowedModels:     schemas.WhiteList{"gpt-4o", "gpt-4o-mini"},
		BlacklistedModels: schemas.BlackList{},
		Keys: []tables.TableKey{{
			ID: 1, Name: "team-prod-key", KeyID: "key-secret-id", Value: *schemas.NewSecretVar(leakSecret),
		}},
	}
	anthropicProviderConfig := tables.TableVirtualKeyProviderConfig{
		Provider:          "anthropic",
		AllowedModels:     schemas.WhiteList{"*"},
		BlacklistedModels: schemas.BlackList{},
		Keys: []tables.TableKey{{
			ID: 2, Name: "team-anthropic-key", KeyID: "key-2", Value: *schemas.NewSecretVar("sk-anthropic-secret"),
		}},
	}
	return &fakeMemberPortalStore{
		memberships: []tables.TableTeamMember{
			{TeamID: "team-a", UserID: "u-1", Status: tables.TeamMemberStatusActive},
			{TeamID: "team-b", UserID: "u-1", Status: tables.TeamMemberStatusActive},
			{TeamID: "team-c", UserID: "u-1", Status: tables.TeamMemberStatusInvited},
			{TeamID: "team-d", UserID: "u-1", Status: tables.TeamMemberStatusActive},
		},
		teams: map[string]tables.TableTeam{
			"team-a": {ID: "team-a", Name: "Alpha Team"},
			"team-b": {ID: "team-b", Name: "Beta Team"},
			"team-c": {ID: "team-c", Name: "Gamma Team"},
			"team-d": {ID: "team-d", Name: "Delta Team"},
		},
		teamVKs: []tables.TableVirtualKey{
			{ID: "vk-team-a", Name: "Team A Shared", IsActive: schemas.Ptr(true), TeamID: schemas.Ptr("team-a"),
				ProviderConfigs: []tables.TableVirtualKeyProviderConfig{openAIProviderConfig, anthropicProviderConfig}},
			{ID: "vk-team-b-legacy", Name: "Legacy Team B Shared", IsActive: schemas.Ptr(true), TeamID: schemas.Ptr("team-b"),
				ProviderConfigs: []tables.TableVirtualKeyProviderConfig{{Provider: "openai", AllowedModels: schemas.WhiteList{"*"}, AllowAllKeys: true}}},
			{ID: "vk-team-c", Name: "Team C Shared", IsActive: schemas.Ptr(true), TeamID: schemas.Ptr("team-c"),
				ProviderConfigs: []tables.TableVirtualKeyProviderConfig{{Provider: "openai", AllowedModels: schemas.WhiteList{"*"}, Keys: []tables.TableKey{{ID: 3, KeyID: "key-3"}}}}},
			{ID: "vk-team-d", Name: "Team D Shared", IsActive: schemas.Ptr(true), TeamID: schemas.Ptr("team-d"),
				ProviderConfigs: []tables.TableVirtualKeyProviderConfig{openAIProviderConfig}},
		},
		teamPolicies: []tables.TableTeamModelPolicy{
			{TeamID: "team-a", Provider: "openai", AllowedModels: []string{"gpt-4o", "gpt-4o-mini"}, BlacklistedModels: []string{"gpt-4o-mini"}},
			{TeamID: "team-a", Provider: "anthropic", AllowedModels: []string{"*"}, BlacklistedModels: []string{"claude-2"}},
			{TeamID: "team-d", Provider: "openai", AllowedModels: []string{"gpt-4o"}, BlacklistedModels: []string{}},
		},
	}
}

func TestMemberModelsNarrowedByTeamPolicyAndEnriched(t *testing.T) {
	store := seedMemberModelsFixture()
	h := &MemberPortalHandler{store: store}
	h.SetModelCatalog(memberModelsCatalog(t))

	ctx := newMemberQuotaCtx("u-1")
	h.models(ctx)
	if ctx.Response.StatusCode() != fasthttp.StatusOK {
		t.Fatalf("want 200, got %d body=%s", ctx.Response.StatusCode(), ctx.Response.Body())
	}
	body := string(ctx.Response.Body())
	for _, forbidden := range []string{
		"sk-team-provider-secret-must-not-leak", "sk-anthropic-secret", "key-secret-id",
		"team-prod-key", "team-anthropic-key", "provider_configs", "key_id",
	} {
		if strings.Contains(body, forbidden) {
			t.Fatalf("member models leaked provider key metadata %q: %s", forbidden, body)
		}
	}
	var resp struct {
		Models []memberModelEntry       `json:"models"`
		Total  int                      `json:"total"`
		Teams  []memberModelTeamSummary `json:"teams"`
	}
	if err := json.Unmarshal(ctx.Response.Body(), &resp); err != nil {
		t.Fatalf("decode: %v body=%s", err, ctx.Response.Body())
	}
	if resp.Total != len(resp.Models) {
		t.Fatalf("total mismatch: %d vs %d", resp.Total, len(resp.Models))
	}
	byID := map[string]memberModelEntry{}
	for _, m := range resp.Models {
		byID[m.ID] = m
	}
	// Effective set: gpt-4o (team-a + team-d, deduped), claude-sonnet-4 (team-a wildcard minus claude-2).
	// gpt-4o-mini is blacklisted by policy; team-b not ready; team-c invited.
	if _, ok := byID["openai/gpt-4o-mini"]; ok {
		t.Fatalf("policy-blacklisted gpt-4o-mini leaked: %+v", resp.Models)
	}
	if _, ok := byID["anthropic/claude-2"]; ok {
		t.Fatalf("policy-blacklisted claude-2 leaked: %+v", resp.Models)
	}
	if len(resp.Models) != 2 {
		t.Fatalf("want 2 effective models, got %d: %+v", len(resp.Models), resp.Models)
	}
	gpt, ok := byID["openai/gpt-4o"]
	if !ok {
		t.Fatalf("missing openai/gpt-4o: %+v", resp.Models)
	}
	if gpt.ProviderDisplayName != "OpenAI" || len(gpt.Teams) != 2 {
		t.Fatalf("unexpected gpt-4o entry: %+v", gpt)
	}
	if gpt.ContextLength == nil || *gpt.ContextLength != 128000 || gpt.MaxOutputTokens == nil || *gpt.MaxOutputTokens != 16384 {
		t.Fatalf("missing context/token metadata: %+v", gpt)
	}
	if gpt.Pricing == nil || gpt.Pricing.Currency != "USD" || gpt.Pricing.Basis != "catalog_per_token" ||
		gpt.Pricing.InputPerToken != "0.0000025000" || gpt.Pricing.OutputPerToken != "0.0000100000" {
		t.Fatalf("unexpected pricing metadata: %+v", gpt.Pricing)
	}
	if gpt.Capabilities == nil || !gpt.Capabilities.Tools || !gpt.Capabilities.ToolChoice || !gpt.Capabilities.Vision {
		t.Fatalf("unexpected capabilities: %+v", gpt.Capabilities)
	}
	claude, ok := byID["anthropic/claude-sonnet-4"]
	if !ok {
		t.Fatalf("missing wildcard-enumerated anthropic/claude-sonnet-4: %+v", resp.Models)
	}
	if claude.ProviderDisplayName != "Anthropic" || claude.ContextLength == nil || *claude.ContextLength != 200000 {
		t.Fatalf("unexpected claude entry: %+v", claude)
	}
	if len(claude.Teams) != 1 || claude.Teams[0].TeamID != "team-a" {
		t.Fatalf("unexpected claude teams: %+v", claude.Teams)
	}
	teamByName := map[string]memberModelTeamSummary{}
	for _, team := range resp.Teams {
		teamByName[team.TeamID] = team
	}
	if !teamByName["team-a"].SharedConfigReady || teamByName["team-a"].ModelCount != 2 {
		t.Fatalf("unexpected team-a summary: %+v", teamByName["team-a"])
	}
	if teamByName["team-b"].SharedConfigReady || teamByName["team-b"].ModelCount != 0 {
		t.Fatalf("team-b legacy must not be ready: %+v", teamByName["team-b"])
	}
	if _, ok := teamByName["team-c"]; ok {
		t.Fatalf("invited team leaked: %+v", resp.Teams)
	}

	// No session -> 401.
	anon := newMemberQuotaCtx("")
	h.models(anon)
	if anon.Response.StatusCode() != fasthttp.StatusUnauthorized {
		t.Fatalf("anon models: want 401, got %d", anon.Response.StatusCode())
	}
}

func TestMemberSetupGuideAdditiveExtensions(t *testing.T) {
	store := seedMemberModelsFixture()
	h := &MemberPortalHandler{store: store}
	h.SetModelCatalog(memberModelsCatalog(t))

	ctx := newMemberQuotaCtx("u-1")
	h.setupGuide(ctx)
	if ctx.Response.StatusCode() != fasthttp.StatusOK {
		t.Fatalf("want 200, got %d body=%s", ctx.Response.StatusCode(), ctx.Response.Body())
	}
	body := string(ctx.Response.Body())
	for _, forbidden := range []string{
		"sk-team-provider-secret-must-not-leak", "sk-anthropic-secret", "key-secret-id", "team-prod-key",
	} {
		if strings.Contains(body, forbidden) {
			t.Fatalf("setup-guide leaked provider secret %q: %s", forbidden, body)
		}
	}
	var resp struct {
		BaseURL        string             `json:"base_url"`
		Docs           string             `json:"docs"`
		TeamAccess     []map[string]any   `json:"team_access"`
		Models         []memberModelEntry `json:"models"`
		ModelNaming    map[string]any     `json:"model_naming"`
		ErrorCodes     []map[string]any   `json:"error_codes"`
		ClientConfigs  []map[string]any   `json:"client_configs"`
		ExampleRequest string             `json:"example_request"`
	}
	if err := json.Unmarshal(ctx.Response.Body(), &resp); err != nil {
		t.Fatalf("decode: %v body=%s", err, ctx.Response.Body())
	}
	if resp.BaseURL == "" || resp.Docs == "" || resp.TeamAccess == nil || resp.ExampleRequest == "" {
		t.Fatalf("existing setup-guide fields missing: %s", body)
	}
	if len(resp.Models) != 2 {
		t.Fatalf("setup-guide models mismatch: %+v", resp.Models)
	}
	if resp.ModelNaming["format"] != "provider/model" {
		t.Fatalf("unexpected model_naming: %+v", resp.ModelNaming)
	}
	statuses := map[int]bool{}
	for _, ec := range resp.ErrorCodes {
		if s, ok := ec["status"].(float64); ok {
			statuses[int(s)] = true
		}
	}
	for _, want := range []int{401, 402, 403, 429, 500} {
		if !statuses[want] {
			t.Fatalf("missing error code %d in %+v", want, resp.ErrorCodes)
		}
	}
	if len(resp.ClientConfigs) < 4 {
		t.Fatalf("expected client snippets, got %+v", resp.ClientConfigs)
	}
	snippetBlob := ""
	for _, cc := range resp.ClientConfigs {
		snippetBlob += cc["snippet"].(string)
	}
	if !strings.Contains(snippetBlob, "<your_vk_value>") || !strings.Contains(snippetBlob, "<provider/model>") {
		t.Fatalf("snippets must use placeholders: %s", snippetBlob)
	}
	if !strings.Contains(resp.ExampleRequest, resp.BaseURL) {
		t.Fatalf("example_request should use base_url %q: %q", resp.BaseURL, resp.ExampleRequest)
	}
}
