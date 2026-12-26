package handlers

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/pin-gou/celer-route/core/schemas"
	"github.com/pin-gou/celer-route/framework/configstore/tables"
	governanceplugin "github.com/pin-gou/celer-route/plugins/governance"
	"github.com/valyala/fasthttp"
)

// Member model catalog (P3): GET /api/member/models and the additive setup-guide
// extension. Effective models are derived from the same team template + team
// model-policy rules as member key creation and /v1/models narrowing, so a model
// that appears here is a model the member's VK can actually request (subject to
// provider-key availability). Provider keys/ids/config are never exposed.

type memberModelTeamRef struct {
	TeamID   string `json:"team_id"`
	TeamName string `json:"team_name"`
}

type memberModelCapabilities struct {
	Modality            string   `json:"modality,omitempty"`
	InputModalities     []string `json:"input_modalities,omitempty"`
	OutputModalities    []string `json:"output_modalities,omitempty"`
	SupportedParameters []string `json:"supported_parameters,omitempty"`
	Tools               bool     `json:"tools,omitempty"`
	ToolChoice          bool     `json:"tool_choice,omitempty"`
	Vision              bool     `json:"vision,omitempty"`
}

type memberModelPricing struct {
	Currency                string `json:"currency"`
	Basis                   string `json:"basis"`
	InputPerToken           string `json:"input_per_token,omitempty"`
	OutputPerToken          string `json:"output_per_token,omitempty"`
	InputCacheReadPerToken  string `json:"input_cache_read_per_token,omitempty"`
	InputCacheWritePerToken string `json:"input_cache_write_per_token,omitempty"`
	RequestPerCall          string `json:"request_per_call,omitempty"`
}

type memberModelEntry struct {
	ID                  string                   `json:"id"`
	Model               string                   `json:"model"`
	Provider            string                   `json:"provider"`
	ProviderDisplayName string                   `json:"provider_display_name"`
	Teams               []memberModelTeamRef     `json:"teams"`
	ContextLength       *int                     `json:"context_length,omitempty"`
	MaxInputTokens      *int                     `json:"max_input_tokens,omitempty"`
	MaxOutputTokens     *int                     `json:"max_output_tokens,omitempty"`
	IsDeprecated        bool                     `json:"is_deprecated,omitempty"`
	Capabilities        *memberModelCapabilities `json:"capabilities,omitempty"`
	Pricing             *memberModelPricing      `json:"pricing,omitempty"`
}

type memberModelTeamSummary struct {
	TeamID            string `json:"team_id"`
	TeamName          string `json:"team_name"`
	SharedConfigReady bool   `json:"shared_config_ready"`
	ProviderCount     int    `json:"provider_count"`
	ModelCount        int    `json:"model_count"`
}

func providerDisplayName(provider string) string {
	p := strings.ToLower(strings.TrimSpace(provider))
	if p == "" {
		return ""
	}
	displayNames := map[string]string{
		"openai": "OpenAI", "anthropic": "Anthropic", "azure": "Azure OpenAI",
		"gemini": "Google Gemini", "vertex": "Vertex AI", "bedrock": "AWS Bedrock",
		"cohere": "Cohere", "deepseek": "DeepSeek", "groq": "Groq",
		"mistral": "Mistral AI", "ollama": "Ollama", "openrouter": "OpenRouter",
		"perplexity": "Perplexity", "xai": "xAI", "fireworks": "Fireworks AI",
		"together": "Together AI", "alibaba": "Alibaba Cloud", "zhipu": "Zhipu AI",
		"moonshot": "Moonshot", "minimax": "MiniMax", "volcengine": "Volcengine",
		"siliconflow": "SiliconFlow", "nvidia": "NVIDIA", "replicate": "Replicate",
		"huggingface": "HuggingFace", "cerebras": "Cerebras", "sgl": "SGLang",
		"vllm": "vLLM", "elevenlabs": "ElevenLabs", "runway": "Runway", "runware": "Runware",
	}
	if name, ok := displayNames[p]; ok {
		return name
	}
	return p
}

func memberModelPricingFromModel(info *schemas.Model) *memberModelPricing {
	if info == nil || info.Pricing == nil {
		return nil
	}
	p := info.Pricing
	pricing := &memberModelPricing{Currency: "USD", Basis: "catalog_per_token"}
	if p.Prompt != nil {
		pricing.InputPerToken = *p.Prompt
	}
	if p.Completion != nil {
		pricing.OutputPerToken = *p.Completion
	}
	if p.InputCacheRead != nil {
		pricing.InputCacheReadPerToken = *p.InputCacheRead
	}
	if p.InputCacheWrite != nil {
		pricing.InputCacheWritePerToken = *p.InputCacheWrite
	}
	if p.Request != nil {
		pricing.RequestPerCall = *p.Request
	}
	if pricing.InputPerToken == "" && pricing.OutputPerToken == "" && pricing.InputCacheReadPerToken == "" &&
		pricing.InputCacheWritePerToken == "" && pricing.RequestPerCall == "" {
		return nil
	}
	return pricing
}

func memberModelCapabilitiesFromModel(info *schemas.Model) *memberModelCapabilities {
	if info == nil {
		return nil
	}
	caps := &memberModelCapabilities{}
	hasAny := false
	if info.Architecture != nil {
		if info.Architecture.Modality != nil && *info.Architecture.Modality != "" {
			caps.Modality = *info.Architecture.Modality
			hasAny = true
		}
		if len(info.Architecture.InputModalities) > 0 {
			caps.InputModalities = slices.Clone(info.Architecture.InputModalities)
			hasAny = true
			for _, m := range caps.InputModalities {
				if strings.EqualFold(strings.TrimSpace(m), "image") {
					caps.Vision = true
				}
			}
		}
		if len(info.Architecture.OutputModalities) > 0 {
			caps.OutputModalities = slices.Clone(info.Architecture.OutputModalities)
			hasAny = true
		}
	}
	if len(info.SupportedParameters) > 0 {
		caps.SupportedParameters = slices.Clone(info.SupportedParameters)
		hasAny = true
		for _, param := range caps.SupportedParameters {
			switch strings.ToLower(strings.TrimSpace(param)) {
			case "tools":
				caps.Tools = true
			case "tool_choice":
				caps.ToolChoice = true
			}
		}
	}
	if !hasAny {
		return nil
	}
	return caps
}

func memberModelWireID(provider, model string) string {
	provider = strings.ToLower(strings.TrimSpace(provider))
	model = strings.TrimSpace(model)
	if provider == "" {
		return model
	}
	if strings.HasPrefix(strings.ToLower(model), provider+"/") {
		return model
	}
	return provider + "/" + model
}

// buildMemberModels aggregates effective model entries across the caller's
// active teams from the already-computed team_access view. Only teams whose
// shared template is ready contribute models; explicit allowlists and wildcard
// provider configs are both filtered through TeamPolicyAllowsModel + blacklist
// (the same predicate governance and /v1/models use).
func (h *MemberPortalHandler) buildMemberModels(ctx context.Context, teamAccess []memberTeamAccess) ([]memberModelEntry, []memberModelTeamSummary, error) {
	entries := make(map[string]*memberModelEntry)
	teamModels := make(map[string]map[string]struct{})
	teams := make([]memberModelTeamSummary, 0, len(teamAccess))

	for _, team := range teamAccess {
		teamModels[team.TeamID] = make(map[string]struct{})
		teams = append(teams, memberModelTeamSummary{
			TeamID:            team.TeamID,
			TeamName:          team.TeamName,
			SharedConfigReady: team.SharedConfigReady,
			ProviderCount:     len(team.Providers),
		})
		if !team.SharedConfigReady {
			continue
		}
		policies, err := h.store.ListTeamModelPolicies(ctx, team.TeamID)
		if err != nil {
			return nil, nil, err
		}
		policyByProvider := make(map[string]*tables.TableTeamModelPolicy, len(policies))
		for i := range policies {
			policy := policies[i]
			policyByProvider[strings.ToLower(strings.TrimSpace(policy.Provider))] = &policy
		}
		for _, providerAccess := range team.Providers {
			provider := strings.TrimSpace(providerAccess.Provider)
			if provider == "" {
				continue
			}
			policy := policyByProvider[strings.ToLower(provider)]
			blacklist := schemas.BlackList(providerAccess.BlacklistedModels)
			if blacklist.IsBlocked("*") {
				continue
			}
			var candidates []string
			allowed := providerAccess.AllowedModels
			if len(allowed) == 1 && allowed[0] == "*" {
				if h.modelCatalog != nil {
					candidates = h.modelCatalog.GetModelsForProvider(schemas.ModelProvider(provider))
				}
			} else {
				candidates = allowed
			}
			for _, model := range candidates {
				model = strings.TrimSpace(model)
				if model == "" || blacklist.IsBlocked(model) {
					continue
				}
				if policy != nil && !governanceplugin.TeamPolicyAllowsModel(policy, model) {
					continue
				}
				providerKey := strings.ToLower(provider)
				modelKey := providerKey + "\x00" + model
				entry, ok := entries[modelKey]
				if !ok {
					entry = &memberModelEntry{
						ID:                  memberModelWireID(provider, model),
						Model:               model,
						Provider:            providerKey,
						ProviderDisplayName: providerDisplayName(providerKey),
						Teams:               []memberModelTeamRef{},
					}
					if h.modelCatalog != nil {
						if info := h.modelCatalog.GetModelInfo(schemas.ModelProvider(providerKey), model); info != nil {
							entry.ContextLength = info.ContextLength
							entry.MaxInputTokens = info.MaxInputTokens
							entry.MaxOutputTokens = info.MaxOutputTokens
							entry.IsDeprecated = info.IsDeprecated
							entry.Capabilities = memberModelCapabilitiesFromModel(info)
							entry.Pricing = memberModelPricingFromModel(info)
						}
					}
					entries[modelKey] = entry
				}
				alreadyTeam := false
				for _, ref := range entry.Teams {
					if ref.TeamID == team.TeamID {
						alreadyTeam = true
						break
					}
				}
				if !alreadyTeam {
					entry.Teams = append(entry.Teams, memberModelTeamRef{TeamID: team.TeamID, TeamName: team.TeamName})
				}
				teamModels[team.TeamID][modelKey] = struct{}{}
			}
		}
	}

	models := make([]memberModelEntry, 0, len(entries))
	for _, entry := range entries {
		sort.Slice(entry.Teams, func(i, j int) bool { return entry.Teams[i].TeamID < entry.Teams[j].TeamID })
		models = append(models, *entry)
	}
	sort.Slice(models, func(i, j int) bool {
		if models[i].Provider != models[j].Provider {
			return models[i].Provider < models[j].Provider
		}
		return models[i].Model < models[j].Model
	})
	for i := range teams {
		teams[i].ModelCount = len(teamModels[teams[i].TeamID])
	}
	return models, teams, nil
}

func (h *MemberPortalHandler) models(ctx *fasthttp.RequestCtx) {
	userID, ok := ctx.UserValue(schemas.BifrostContextKeyMemberUserID).(string)
	if !ok || userID == "" {
		SendError(ctx, fasthttp.StatusUnauthorized, "Unauthorized")
		return
	}
	memberships, err := h.store.GetUserTeamMemberships(ctx, userID)
	if err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to load team memberships: %v", err))
		return
	}
	teamAccess, err := h.buildTeamAccess(ctx, memberships)
	if err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to load team access: %v", err))
		return
	}
	models, teams, err := h.buildMemberModels(ctx, teamAccess)
	if err != nil {
		SendError(ctx, fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to load member models: %v", err))
		return
	}
	SendJSON(ctx, map[string]any{
		"models":            models,
		"total":             len(models),
		"teams":             teams,
		"pricing_note":      memberModelPricingNote,
		"availability_note": memberModelAvailabilityNote,
	})
}

const memberModelPricingNote = "pricing is catalog list price in USD per token (basis=catalog_per_token); request logs/costs in this portal are gateway actual cost (basis=actual)"

const memberModelAvailabilityNote = "models are narrowed by each active team's shared provider configuration and team model policy; a model listed here is requestable with a member key derived from that team when the team's shared config is ready"
