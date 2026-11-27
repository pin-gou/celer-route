package handlers

import (
	"context"
	"encoding/json"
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
