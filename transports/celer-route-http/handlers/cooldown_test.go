package handlers

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/pin-gou/celer-route/core/schemas"
	"github.com/pin-gou/celer-route/plugins/providercooldown"
	"github.com/valyala/fasthttp"
)

// newCooldownCtx builds a fasthttp.RequestCtx with optional user values set,
// mimicking what the router does for path params.
func newCooldownCtx(userValues map[string]string) *fasthttp.RequestCtx {
	ctx := &fasthttp.RequestCtx{}
	for k, v := range userValues {
		ctx.SetUserValue(k, v)
	}
	return ctx
}

// newCooldownHandlerWithPlugin builds a CooldownHandler whose resolver always
// returns the given plugin instance. Optional keyName resolvers are forwarded.
func newCooldownHandlerWithPlugin(p *providercooldown.CooldownPlugin, keyNameResolvers ...KeyNameResolver) *CooldownHandler {
	return NewCooldownHandler(func() *providercooldown.CooldownPlugin { return p }, keyNameResolvers...)
}

// -----------------------------------------------------------------------------
// getState (GET /api/plugins/provider-cooldown/state)
// -----------------------------------------------------------------------------

func TestGetCooldownState_PluginNotLoaded(t *testing.T) {
	h := NewCooldownHandler(func() *providercooldown.CooldownPlugin { return nil })
	ctx := newCooldownCtx(nil)
	h.getState(ctx)

	if got := ctx.Response.StatusCode(); got != fasthttp.StatusBadRequest {
		t.Fatalf("expected 400 when plugin not loaded, got %d", got)
	}
	if !strings.Contains(string(ctx.Response.Body()), "provider-cooldown plugin is not loaded") {
		t.Fatalf("expected plugin-not-loaded message, got %s", ctx.Response.Body())
	}
}

func TestGetCooldownState_Empty(t *testing.T) {
	plugin := providercooldown.NewPlugin(nil)
	defer plugin.Cleanup()
	h := newCooldownHandlerWithPlugin(plugin)

	ctx := newCooldownCtx(nil)
	h.getState(ctx)

	if got := ctx.Response.StatusCode(); got != fasthttp.StatusOK {
		t.Fatalf("expected 200, got %d body=%s", got, ctx.Response.Body())
	}
	body := string(ctx.Response.Body())
	if !strings.Contains(body, `"count":0`) {
		t.Fatalf("expected count:0 in body, got %s", body)
	}
	if !strings.Contains(body, `"entries":[]`) {
		t.Fatalf("expected empty entries array in body, got %s", body)
	}
}

func TestGetCooldownState_WithEntries(t *testing.T) {
	plugin := providercooldown.NewPlugin(nil)
	defer plugin.Cleanup()
	plugin.State.Mark(schemas.OpenAI, "key-a")
	plugin.State.Mark(schemas.Anthropic, "key-b")

	h := newCooldownHandlerWithPlugin(plugin, func(provider schemas.ModelProvider, keyID string) string {
		switch keyID {
		case "key-a":
			return "prod-openai-key"
		case "key-b":
			return "prod-anthropic-key"
		}
		return ""
	})
	ctx := newCooldownCtx(nil)
	h.getState(ctx)

	if got := ctx.Response.StatusCode(); got != fasthttp.StatusOK {
		t.Fatalf("expected 200, got %d body=%s", got, ctx.Response.Body())
	}
	body := string(ctx.Response.Body())
	if !strings.Contains(body, `"count":2`) {
		t.Fatalf("expected count:2, got %s", body)
	}
	for _, want := range []string{
		`"provider":"openai"`, `"key_id":"key-a"`, `"key_name":"prod-openai-key"`,
		`"provider":"anthropic"`, `"key_id":"key-b"`, `"key_name":"prod-anthropic-key"`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("expected %s in body, got %s", want, body)
		}
	}
}

// TestGetCooldownState_KeyNameOmittedWithoutResolver pins that entries carry
// no key_name field when no KeyNameResolver is wired (backward compatibility).
func TestGetCooldownState_KeyNameOmittedWithoutResolver(t *testing.T) {
	plugin := providercooldown.NewPlugin(nil)
	defer plugin.Cleanup()
	plugin.State.Mark(schemas.OpenAI, "key-a")

	h := newCooldownHandlerWithPlugin(plugin)
	ctx := newCooldownCtx(nil)
	h.getState(ctx)

	if got := ctx.Response.StatusCode(); got != fasthttp.StatusOK {
		t.Fatalf("expected 200, got %d body=%s", got, ctx.Response.Body())
	}
	body := string(ctx.Response.Body())
	if strings.Contains(body, `"key_name"`) {
		t.Fatalf("expected no key_name field without a resolver, got %s", body)
	}
}

// -----------------------------------------------------------------------------
// clearKey (DELETE /api/plugins/provider-cooldown/state/{provider}/{keyId})
// -----------------------------------------------------------------------------

func TestClearCooldownKey_OK(t *testing.T) {
	plugin := providercooldown.NewPlugin(nil)
	defer plugin.Cleanup()
	plugin.State.Mark(schemas.OpenAI, "key-a")

	h := newCooldownHandlerWithPlugin(plugin)
	ctx := newCooldownCtx(map[string]string{"provider": "openai", "keyId": "key-a"})
	h.clearKey(ctx)

	if got := ctx.Response.StatusCode(); got != fasthttp.StatusOK {
		t.Fatalf("expected 200, got %d body=%s", got, ctx.Response.Body())
	}
	if plugin.State.IsCoolingDown(schemas.OpenAI, "key-a") {
		t.Fatal("key must no longer be cooling down after clear")
	}
}

func TestClearCooldownKey_NotFound(t *testing.T) {
	plugin := providercooldown.NewPlugin(nil)
	defer plugin.Cleanup()

	h := newCooldownHandlerWithPlugin(plugin)
	ctx := newCooldownCtx(map[string]string{"provider": "openai", "keyId": "no-such-key"})
	h.clearKey(ctx)

	if got := ctx.Response.StatusCode(); got != fasthttp.StatusNotFound {
		t.Fatalf("expected 404 for non-existent entry, got %d", got)
	}
}

func TestClearCooldownKey_PluginNotLoaded(t *testing.T) {
	h := NewCooldownHandler(func() *providercooldown.CooldownPlugin { return nil })
	ctx := newCooldownCtx(map[string]string{"provider": "openai", "keyId": "key-a"})
	h.clearKey(ctx)

	if got := ctx.Response.StatusCode(); got != fasthttp.StatusBadRequest {
		t.Fatalf("expected 400 when plugin not loaded, got %d", got)
	}
}

func TestClearCooldownKey_MissingProvider(t *testing.T) {
	plugin := providercooldown.NewPlugin(nil)
	defer plugin.Cleanup()
	h := newCooldownHandlerWithPlugin(plugin)

	ctx := newCooldownCtx(map[string]string{"keyId": "key-a"})
	h.clearKey(ctx)

	if got := ctx.Response.StatusCode(); got != fasthttp.StatusBadRequest {
		t.Fatalf("expected 400 for missing provider, got %d", got)
	}
}

func TestClearCooldownKey_MissingKeyID(t *testing.T) {
	plugin := providercooldown.NewPlugin(nil)
	defer plugin.Cleanup()
	h := newCooldownHandlerWithPlugin(plugin)

	ctx := newCooldownCtx(map[string]string{"provider": "openai"})
	h.clearKey(ctx)

	if got := ctx.Response.StatusCode(); got != fasthttp.StatusBadRequest {
		t.Fatalf("expected 400 for missing keyId, got %d", got)
	}
}

// TestClearCooldownKey_ResolverHonorsReload verifies the resolver pattern:
// a new plugin instance (post-reload) with fresh state returns 404 for a key
// that was cooled down under the OLD instance. This pins the behavior that
// the handler never holds a stale pointer.
func TestClearCooldownKey_ResolverHonorsReload(t *testing.T) {
	oldPlugin := providercooldown.NewPlugin(nil)
	defer oldPlugin.Cleanup()
	oldPlugin.State.Mark(schemas.OpenAI, "key-a")

	newPlugin := providercooldown.NewPlugin(nil)
	defer newPlugin.Cleanup()
	// newPlugin has a fresh (empty) State — simulates reload.

	// Resolver returns the NEW plugin (what the transport would do).
	h := newCooldownHandlerWithPlugin(newPlugin)
	ctx := newCooldownCtx(map[string]string{"provider": "openai", "keyId": "key-a"})
	h.clearKey(ctx)

	if got := ctx.Response.StatusCode(); got != fasthttp.StatusNotFound {
		t.Fatalf("expected 404 because the new plugin's state is empty, got %d", got)
	}
	// The OLD plugin's state is untouched.
	if !oldPlugin.State.IsCoolingDown(schemas.OpenAI, "key-a") {
		t.Fatal("old plugin state should be unaffected by operations on the new instance")
	}
}

// -----------------------------------------------------------------------------
// getStats (GET /api/plugins/provider-cooldown/stats) — by_kind + per_provider
// -----------------------------------------------------------------------------

// TestGetStats_IncludesByKindAndPerProvider pins the JSON shape after the
// per-kind breakdown landed: top-level mark/suppressed/active counters are
// preserved for backward compatibility, and by_kind + per_provider carry
// the same counters split by CooldownKind (and per provider).
func TestGetStats_IncludesByKindAndPerProvider(t *testing.T) {
	plugin := providercooldown.NewPlugin(nil)
	defer plugin.Cleanup()
	// Two rate_limit marks on openai + one quota mark on anthropic + one
	// unclassified mark on openai. Plus one suppression of each (we get
	// them by feeding the filter a 4-key list where 3 are cooled).
	plugin.State.MarkWithTTL(schemas.OpenAI, "k-rl-1", "", 60_000_000_000, providercooldown.CooldownKindRateLimit, schemas.CooldownScopeKey)
	plugin.State.MarkWithTTL(schemas.OpenAI, "k-rl-2", "", 60_000_000_000, providercooldown.CooldownKindRateLimit, schemas.CooldownScopeKey)
	plugin.State.MarkWithTTL(schemas.Anthropic, "k-q-1", "", 60_000_000_000, providercooldown.CooldownKindQuota, schemas.CooldownScopeKey)
	plugin.State.Mark(schemas.OpenAI, "k-unclass") // unclassified

	// Run AsFilter once so suppressions are attributed.
	keys := []schemas.Key{
		{ID: "k-rl-1"}, {ID: "k-rl-2"}, {ID: "k-q-1"}, {ID: "k-unclass"}, {ID: "cold"},
	}
	filter := plugin.State.AsFilter(nil)
	if _, err := filter(nil, schemas.OpenAI, "gpt-4o", keys); err != nil {
		t.Fatalf("filter openai: %v", err)
	}
	if _, err := filter(nil, schemas.Anthropic, "claude-3", []schemas.Key{{ID: "k-q-1"}, {ID: "a-cold"}}); err != nil {
		t.Fatalf("filter anthropic: %v", err)
	}

	h := newCooldownHandlerWithPlugin(plugin)
	ctx := newCooldownCtx(nil)
	h.getStats(ctx)

	if got := ctx.Response.StatusCode(); got != fasthttp.StatusOK {
		t.Fatalf("expected 200, got %d body=%s", got, ctx.Response.Body())
	}
	body := string(ctx.Response.Body())

	// Legacy top-level fields (backward compatibility).
	for _, want := range []string{
		`"plugin":"provider-cooldown"`,
		`"mark_count":4`,
		`"suppressed_count":4`, // 3 from openai filter (rl-1, rl-2, unclass) + 1 from anthropic (q-1)
		`"current_active_count":4`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("expected %s in body, got %s", want, body)
		}
	}

	// by_kind counters — only classified marks contribute.
	for _, want := range []string{
		`"by_kind":{"rate_limit":{"mark_count":2,"suppressed_count":2}`,
		`"quota":{"mark_count":1,"suppressed_count":1}`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("expected %s in body, got %s", want, body)
		}
	}

	// per_provider — both providers should appear with their kind buckets.
	if !strings.Contains(body, `"per_provider":{`) {
		t.Fatalf("expected per_provider block, got %s", body)
	}
	for _, want := range []string{
		`"openai":{`,
		`"rate_limit":{"mark_count":2,"suppressed_count":2`,
		`"quota":{"mark_count":0,"suppressed_count":0`,
		`"anthropic":{`,
		`"rate_limit":{"mark_count":0,"suppressed_count":0`,
		`"quota":{"mark_count":1,"suppressed_count":1`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("expected %s in body, got %s", want, body)
		}
	}
}

// TestGetState_IncludesReason pins that each active entry carries a `reason`
// field equal to the CooldownKind that triggered the mark ("rate_limit" or
// "quota"). Unclassified legacy marks leave reason empty (omitempty).
func TestGetState_IncludesReason(t *testing.T) {
	plugin := providercooldown.NewPlugin(nil)
	defer plugin.Cleanup()
	plugin.State.MarkWithTTL(schemas.OpenAI, "rl-key", "", 60_000_000_000, providercooldown.CooldownKindRateLimit, schemas.CooldownScopeKey)
	plugin.State.MarkWithTTL(schemas.Anthropic, "q-key", "", 60_000_000_000, providercooldown.CooldownKindQuota, schemas.CooldownScopeKey)
	plugin.State.Mark(schemas.OpenAI, "u-key") // unclassified → reason omitted

	h := newCooldownHandlerWithPlugin(plugin)
	ctx := newCooldownCtx(nil)
	h.getState(ctx)

	if got := ctx.Response.StatusCode(); got != fasthttp.StatusOK {
		t.Fatalf("expected 200, got %d", got)
	}
	body := string(ctx.Response.Body())
	for _, want := range []string{
		`"key_id":"rl-key"`, `"reason":"rate_limit"`,
		`"key_id":"q-key"`, `"reason":"quota"`,
		`"key_id":"u-key"`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("expected %s in body, got %s", want, body)
		}
	}
	// Unclassified must NOT carry a reason field. We assert by checking the
	// entry's surrounding JSON doesn't include "reason" inside its object
	// — keep it loose to avoid over-asserting on JSON formatting.
	idx := strings.Index(body, `"key_id":"u-key"`)
	if idx >= 0 {
		// Slice the next ~120 chars; that covers the rest of the entry.
		rest := body[idx : idx+minInt(len(body)-idx, 120)]
		if strings.Contains(rest, `"reason"`) {
			t.Fatalf("unclassified entry should not carry reason, got %s", rest)
		}
	}
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// TestGetStats_PluginNotLoaded keeps the original error path alive.
func TestGetStats_PluginNotLoaded(t *testing.T) {
	h := NewCooldownHandler(func() *providercooldown.CooldownPlugin { return nil })
	ctx := newCooldownCtx(nil)
	h.getStats(ctx)
	if got := ctx.Response.StatusCode(); got != fasthttp.StatusBadRequest {
		t.Fatalf("expected 400 when plugin not loaded, got %d", got)
	}
}

// -----------------------------------------------------------------------------
// getLearnedLimits (GET /api/plugins/provider-cooldown/learned-limits)
// -----------------------------------------------------------------------------

func TestGetCooldownLearnedLimits_PluginNotLoaded(t *testing.T) {
	h := NewCooldownHandler(func() *providercooldown.CooldownPlugin { return nil })
	ctx := newCooldownCtx(nil)
	h.getLearnedLimits(ctx)

	if got := ctx.Response.StatusCode(); got != fasthttp.StatusBadRequest {
		t.Fatalf("expected 400 when plugin not loaded, got %d", got)
	}
	if !strings.Contains(string(ctx.Response.Body()), "provider-cooldown plugin is not loaded") {
		t.Fatalf("expected plugin-not-loaded message, got %s", ctx.Response.Body())
	}
}

func TestGetCooldownLearnedLimits_Empty(t *testing.T) {
	plugin := providercooldown.NewPlugin(nil)
	defer plugin.Cleanup()
	h := newCooldownHandlerWithPlugin(plugin)

	ctx := newCooldownCtx(nil)
	h.getLearnedLimits(ctx)

	if got := ctx.Response.StatusCode(); got != fasthttp.StatusOK {
		t.Fatalf("expected 200, got %d body=%s", got, ctx.Response.Body())
	}
	body := string(ctx.Response.Body())
	if !strings.Contains(body, `"count":0`) {
		t.Fatalf("expected count:0 in body, got %s", body)
	}
	if !strings.Contains(body, `"limits":[]`) {
		t.Fatalf("expected empty limits array in body, got %s", body)
	}
}

// TestGetCooldownLearnedLimits_WithSamples pins the read-only report: the
// learned estimate, its bounds, the sample count and the confidence band are
// all published, and no key material leaks into the response.
func TestGetCooldownLearnedLimits_WithSamples(t *testing.T) {
	plugin := providercooldown.NewPlugin(nil)
	defer plugin.Cleanup()
	if err := plugin.Init(map[string]any{
		"learning": map[string]any{
			"enabled":        true,
			"window_seconds": 60,
			"min_samples":    1,
			"max_samples":    50,
		},
	}); err != nil {
		t.Fatalf("Init returned an error: %v", err)
	}

	// A successful request burns 1200 real tokens in the learner's window.
	usageCtx := schemas.NewBifrostContext(nil, time.Time{})
	resp := &schemas.BifrostResponse{
		ChatResponse: &schemas.BifrostChatResponse{
			Usage: &schemas.BifrostLLMUsage{TotalTokens: 1200},
			ExtraFields: schemas.BifrostResponseExtraFields{
				RequestType: schemas.ChatCompletionRequest,
				RoutingInfo: schemas.RoutingInfo{Provider: schemas.OpenAI, Model: "gpt-4o"},
			},
		},
	}
	if _, _, err := plugin.PostLLMHook(usageCtx, resp, nil); err != nil {
		t.Fatalf("PostLLMHook returned an error: %v", err)
	}

	// Then the provider refuses the next attempt.
	status := 429
	rateLimitType := "rate_limit_error"
	rateErr := &schemas.BifrostError{
		StatusCode: &status,
		Error: &schemas.ErrorField{
			Message: "Rate limit reached for requests",
			Type:    &rateLimitType,
		},
	}
	markerCtx := schemas.NewBifrostContext(nil, time.Time{})
	plugin.State.AsMarker(nil)(markerCtx, schemas.OpenAI, "secret-key-id", "secret-key-name", "gpt-4o", rateErr)

	h := newCooldownHandlerWithPlugin(plugin)
	ctx := newCooldownCtx(nil)
	h.getLearnedLimits(ctx)

	if got := ctx.Response.StatusCode(); got != fasthttp.StatusOK {
		t.Fatalf("expected 200, got %d body=%s", got, ctx.Response.Body())
	}
	body := string(ctx.Response.Body())
	for _, want := range []string{
		// Every rejection is reported at both learning levels: the aggregate
		// (provider_model) entry and the credential that hit it (key_model).
		`"count":2`,
		`"scope":"provider_model"`,
		`"scope":"key_model"`,
		`"key_name":"secret-key-name"`,
		`"window_seconds":60`,
		`"provider":"openai"`,
		`"model":"gpt-4o"`,
		`"sample_count":1`,
		`"estimated_token_limit":1200`,
		`"lower_bound":1200`,
		`"upper_bound":1200`,
		`"confidence":"low"`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("expected %s in body, got %s", want, body)
		}
	}
	// No key material may leak through the report. The credential's display
	// name is a label the operator wrote, and it is required to attribute a
	// per-key suggestion; the credential ID stays internal.
	for _, forbidden := range []string{"secret-key-id", `"key_id"`} {
		if strings.Contains(body, forbidden) {
			t.Fatalf("report must not contain %q, got %s", forbidden, body)
		}
	}
}

// -----------------------------------------------------------------------------
// getCapacityUsage (GET /api/plugins/provider-cooldown/capacity-usage)
// -----------------------------------------------------------------------------

func TestGetCooldownCapacityUsage_PluginNotLoaded(t *testing.T) {
	h := NewCooldownHandler(func() *providercooldown.CooldownPlugin { return nil })
	ctx := newCooldownCtx(nil)
	h.getCapacityUsage(ctx)

	if got := ctx.Response.StatusCode(); got != fasthttp.StatusBadRequest {
		t.Fatalf("expected 400 when plugin not loaded, got %d", got)
	}
	if !strings.Contains(string(ctx.Response.Body()), "provider-cooldown plugin is not loaded") {
		t.Fatalf("expected plugin-not-loaded message, got %s", ctx.Response.Body())
	}
}

// TestGetCooldownCapacityUsage_Empty pins that a loaded plugin with no traffic
// returns 200 with entries as an empty array, never null: the monitoring UI
// iterates the field unconditionally.
func TestGetCooldownCapacityUsage_Empty(t *testing.T) {
	plugin := providercooldown.NewPlugin(nil)
	defer plugin.Cleanup()
	h := newCooldownHandlerWithPlugin(plugin)

	ctx := newCooldownCtx(nil)
	h.getCapacityUsage(ctx)

	if got := ctx.Response.StatusCode(); got != fasthttp.StatusOK {
		t.Fatalf("expected 200, got %d body=%s", got, ctx.Response.Body())
	}
	body := string(ctx.Response.Body())
	for _, want := range []string{
		`"plugin":"provider-cooldown"`,
		`"count":0`,
		`"entries":[]`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("expected %s in body, got %s", want, body)
		}
	}
}

// TestGetCooldownCapacityUsage_WithUsage pins the response shape once the gate
// has accounted a real request: usage, limits, thresholds, headroom, window,
// scope and source all round-trip through the HTTP response.
func TestGetCooldownCapacityUsage_WithUsage(t *testing.T) {
	plugin := providercooldown.NewPlugin(nil)
	defer plugin.Cleanup()
	if err := plugin.Init(map[string]any{
		"capacity": map[string]any{
			"enabled":        true,
			"token_limit":    1000,
			"request_limit":  100,
			"window_seconds": 60,
			"headroom":       0.9,
			"scope":          "provider_model",
		},
	}); err != nil {
		t.Fatalf("Init returned an error: %v", err)
	}

	// One successful request burns 900 real tokens, exactly the threshold
	// (1000 * 0.9), so the gate reports a Retry-After of a full window.
	usageCtx := schemas.NewBifrostContext(nil, time.Time{})
	resp := &schemas.BifrostResponse{
		ChatResponse: &schemas.BifrostChatResponse{
			Usage: &schemas.BifrostLLMUsage{TotalTokens: 900},
			ExtraFields: schemas.BifrostResponseExtraFields{
				RequestType: schemas.ChatCompletionRequest,
				RoutingInfo: schemas.RoutingInfo{Provider: schemas.OpenAI, Model: "gpt-4o"},
			},
		},
	}
	if _, _, err := plugin.PostLLMHook(usageCtx, resp, nil); err != nil {
		t.Fatalf("PostLLMHook returned an error: %v", err)
	}

	h := newCooldownHandlerWithPlugin(plugin)
	ctx := newCooldownCtx(nil)
	h.getCapacityUsage(ctx)

	if got := ctx.Response.StatusCode(); got != fasthttp.StatusOK {
		t.Fatalf("expected 200, got %d body=%s", got, ctx.Response.Body())
	}
	body := string(ctx.Response.Body())
	for _, want := range []string{
		`"count":1`,
		`"provider":"openai"`,
		`"model":"gpt-4o"`,
		`"scope":"provider_model"`,
		`"window_seconds":60`,
		`"used_tokens":900`,
		`"used_requests":1`,
		`"token_limit":1000`,
		`"request_limit":100`,
		`"headroom":0.9`,
		`"threshold_tokens":900`,
		`"threshold_requests":90`,
		// The exact value depends on which wall-clock second the snapshot
		// lands in (59 or 60), so only presence is pinned here; the precise
		// semantics are covered deterministically by the plugin's fake-clock
		// tests.
		`"retry_after_seconds":`,
		`"source":"default"`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("expected %s in body, got %s", want, body)
		}
	}
}

// -----------------------------------------------------------------------------
// Model field in state + ?model= query param for clearKey
// -----------------------------------------------------------------------------

func TestGetCooldownState_IncludesModelField(t *testing.T) {
	plugin := providercooldown.NewPlugin(nil)
	defer plugin.Cleanup()
	plugin.State.MarkWithTTL(schemas.OpenAI, "key-a", "gpt-4o", time.Minute, providercooldown.CooldownKindQuota, schemas.CooldownScopeModel)

	h := newCooldownHandlerWithPlugin(plugin)
	ctx := newCooldownCtx(nil)
	h.getState(ctx)

	if got := ctx.Response.StatusCode(); got != fasthttp.StatusOK {
		t.Fatalf("expected 200, got %d body=%s", got, ctx.Response.Body())
	}
	body := string(ctx.Response.Body())
	if !strings.Contains(body, `"model":"gpt-4o"`) {
		t.Fatalf("expected model field in state response, got %s", body)
	}
	if !strings.Contains(body, `"key_id":"key-a"`) {
		t.Fatalf("expected key_id in state response, got %s", body)
	}
}

func TestClearCooldownKey_WithModelQuery(t *testing.T) {
	plugin := providercooldown.NewPlugin(nil)
	defer plugin.Cleanup()
	plugin.State.MarkWithTTL(schemas.OpenAI, "key-a", "gpt-4o", time.Minute, providercooldown.CooldownKindQuota, schemas.CooldownScopeModel)

	h := newCooldownHandlerWithPlugin(plugin)
	ctx := newCooldownCtx(map[string]string{"provider": "openai", "keyId": "key-a"})
	ctx.URI().SetQueryString("model=gpt-4o")
	h.clearKey(ctx)

	if got := ctx.Response.StatusCode(); got != fasthttp.StatusOK {
		t.Fatalf("expected 200, got %d body=%s", got, ctx.Response.Body())
	}
	body := string(ctx.Response.Body())
	if !strings.Contains(body, `"model":"gpt-4o"`) {
		t.Fatalf("expected model field in clear response, got %s", body)
	}
	if plugin.State.IsCoolingDownForModel(schemas.OpenAI, "key-a", "gpt-4o") {
		t.Fatal("model-granularity entry must be cleared after ?model= delete")
	}
}

func TestClearCooldownKey_WithoutModelLeavesModelEntry(t *testing.T) {
	plugin := providercooldown.NewPlugin(nil)
	defer plugin.Cleanup()
	plugin.State.MarkWithTTL(schemas.OpenAI, "key-a", "gpt-4o", time.Minute, providercooldown.CooldownKindQuota, schemas.CooldownScopeModel)

	h := newCooldownHandlerWithPlugin(plugin)
	// No query param — must clear key-granularity only. Since the entry is
	// model-granularity (key-a/gpt-4o), the clear must NOT affect it.
	ctx := newCooldownCtx(map[string]string{"provider": "openai", "keyId": "key-a"})
	h.clearKey(ctx)

	// The model-granularity entry must survive.
	if !plugin.State.IsCoolingDownForModel(schemas.OpenAI, "key-a", "gpt-4o") {
		t.Fatal("model-granularity entry must survive a key-granularity clear")
	}
}

// TestGetStats_IncludesPerProviderModel pins the per_provider_model nested
// shape returned by GET stats for model-granularity (scope=model) events.
func TestGetStats_IncludesPerProviderModel(t *testing.T) {
	plugin := providercooldown.NewPlugin(nil)
	defer plugin.Cleanup()
	plugin.State.MarkWithTTL(schemas.OpenAI, "key-a", "gpt-4o", 60_000_000_000, providercooldown.CooldownKindQuota, schemas.CooldownScopeModel)
	plugin.State.MarkWithTTL(schemas.OpenAI, "key-b", "claude-3", 60_000_000_000, providercooldown.CooldownKindRateLimit, schemas.CooldownScopeModel)

	// One model-granularity suppression on gpt-4o.
	filter := plugin.State.AsFilter(nil)
	_, err := filter(nil, schemas.OpenAI, "gpt-4o", []schemas.Key{{ID: "key-a"}})
	if err != nil {
		t.Fatalf("filter error: %v", err)
	}

	h := newCooldownHandlerWithPlugin(plugin)
	ctx := newCooldownCtx(nil)
	h.getStats(ctx)

	if got := ctx.Response.StatusCode(); got != fasthttp.StatusOK {
		t.Fatalf("expected 200, got %d body=%s", got, ctx.Response.Body())
	}
	body := string(ctx.Response.Body())
	// Nested provider → model shape.
	if !strings.Contains(body, `"per_provider_model":{"openai":{`) && !strings.Contains(body, `"per_provider_model": {"openai":{`) {
		t.Fatalf("expected per_provider_model.openai nested shape, got %s", body)
	}
	if !strings.Contains(body, `"gpt-4o"`) {
		t.Fatalf("expected gpt-4o model key in per_provider_model, got %s", body)
	}
	if !strings.Contains(body, `"claude-3"`) {
		t.Fatalf("expected claude-3 model key in per_provider_model, got %s", body)
	}
}

// -----------------------------------------------------------------------------
// getStats — per_key
// -----------------------------------------------------------------------------

// TestGetStats_IncludesPerKey pins the per-key block: keys are
// "<provider>::<keyID>" and each row carries the mark / suppressed / success
// counters plus the two timestamps and the remaining cooldown.
func TestGetStats_IncludesPerKey(t *testing.T) {
	plugin := providercooldown.NewPlugin(nil)
	defer plugin.Cleanup()

	// k-a: marked once, then suppressed once.
	plugin.State.MarkWithTTL(schemas.OpenAI, "k-a", "", time.Minute, providercooldown.CooldownKindRateLimit, schemas.CooldownScopeKey)
	filter := plugin.State.AsFilter(nil)
	if _, err := filter(nil, schemas.OpenAI, "gpt-4o", []schemas.Key{{ID: "k-a"}, {ID: "k-cold"}}); err != nil {
		t.Fatalf("filter: %v", err)
	}

	// k-b: served one successful request.
	successCtx := schemas.NewBifrostContext(nil, time.Time{})
	successCtx.SetValue(schemas.BifrostContextKeyAttemptTrail, []schemas.KeyAttemptRecord{
		{Attempt: 1, KeyID: "k-b", KeyName: "k-b"},
	})
	successResp := &schemas.BifrostResponse{
		ChatResponse: &schemas.BifrostChatResponse{
			ExtraFields: schemas.BifrostResponseExtraFields{
				RequestType: schemas.ChatCompletionRequest,
				RoutingInfo: schemas.RoutingInfo{Provider: schemas.OpenAI, Model: "gpt-4o"},
			},
		},
	}
	if _, _, err := plugin.PostLLMHook(successCtx, successResp, nil); err != nil {
		t.Fatalf("PostLLMHook: %v", err)
	}

	h := newCooldownHandlerWithPlugin(plugin)
	ctx := newCooldownCtx(nil)
	h.getStats(ctx)

	if got := ctx.Response.StatusCode(); got != fasthttp.StatusOK {
		t.Fatalf("expected 200, got %d body=%s", got, ctx.Response.Body())
	}
	body := string(ctx.Response.Body())
	for _, want := range []string{
		`"per_key":{`,
		`"openai::k-a":{`,
		`"mark_count":1,"suppressed_count":1,"success_count":0`,
		`"openai::k-b":{`,
		`"mark_count":0,"suppressed_count":0,"success_count":1`,
		`"last_mark_at":`,
		`"last_success_at":`,
		`"cooldown_remaining":`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("expected %s in body, got %s", want, body)
		}
	}
	// The key that never cooled down and never served a request must not
	// appear at all — per_key is sparse, not a full cross-product.
	if strings.Contains(body, `"openai::k-cold"`) {
		t.Fatalf("untouched key must not appear in per_key, got %s", body)
	}
}

// TestGetStats_PerKeyAlwaysPresent pins that per_key is emitted as an empty
// object (never null) when no traffic has been observed, so clients can
// iterate it unconditionally.
func TestGetStats_PerKeyAlwaysPresent(t *testing.T) {
	plugin := providercooldown.NewPlugin(nil)
	defer plugin.Cleanup()

	h := newCooldownHandlerWithPlugin(plugin)
	ctx := newCooldownCtx(nil)
	h.getStats(ctx)

	if got := ctx.Response.StatusCode(); got != fasthttp.StatusOK {
		t.Fatalf("expected 200, got %d body=%s", got, ctx.Response.Body())
	}
	if body := string(ctx.Response.Body()); !strings.Contains(body, `"per_key":{}`) {
		t.Fatalf("expected an empty per_key object, got %s", body)
	}
}

// -----------------------------------------------------------------------------
// getStats — capacity (the gate's own counters)
// -----------------------------------------------------------------------------

// TestGetStats_CapacityAlwaysPresent pins that the capacity block is emitted
// on a fresh process with zeros — the UI renders "0 interceptions" only when
// the plugin really reports zero, so an absent field would be ambiguous.
func TestGetStats_CapacityAlwaysPresent(t *testing.T) {
	plugin := providercooldown.NewPlugin(nil)
	defer plugin.Cleanup()

	h := newCooldownHandlerWithPlugin(plugin)
	ctx := newCooldownCtx(nil)
	h.getStats(ctx)

	if got := ctx.Response.StatusCode(); got != fasthttp.StatusOK {
		t.Fatalf("expected 200, got %d body=%s", got, ctx.Response.Body())
	}
	var resp cooldownStatsResponse
	if err := json.Unmarshal(ctx.Response.Body(), &resp); err != nil {
		t.Fatalf("unmarshal stats: %v body=%s", err, ctx.Response.Body())
	}
	if resp.Capacity.MarkCount != 0 || resp.Capacity.AllowedCount != 0 {
		t.Fatalf("fresh plugin must report zero capacity counters, got %+v", resp.Capacity)
	}
	if resp.Capacity.PerProvider == nil {
		t.Fatalf("capacity.per_provider must be an empty object, got null: %s", ctx.Response.Body())
	}
}

// TestGetStats_IncludesCapacityInterceptions drives one REAL gate refusal
// through the plugin hooks and asserts the handler surfaces it under
// capacity.per_provider[provider], with the provider-keyed map rewritten to
// string keys. This is the wire contract the provider detail page reads.
func TestGetStats_IncludesCapacityInterceptions(t *testing.T) {
	plugin := providercooldown.NewPlugin(nil)
	defer plugin.Cleanup()
	if err := plugin.Init(map[string]any{
		"capacity": map[string]any{
			"enabled":        true,
			"token_limit":    100,
			"headroom":       1.0,
			"window_seconds": 60,
		},
	}); err != nil {
		t.Fatalf("Init: %v", err)
	}

	// Spend the budget: one terminal request carrying 100 tokens.
	resp := &schemas.BifrostResponse{
		ChatResponse: &schemas.BifrostChatResponse{
			Usage: &schemas.BifrostLLMUsage{TotalTokens: 100},
			ExtraFields: schemas.BifrostResponseExtraFields{
				RequestType: schemas.ChatCompletionRequest,
				RoutingInfo: schemas.RoutingInfo{Provider: schemas.OpenAI, Model: "gpt-4o"},
			},
		},
	}
	recordCtx := schemas.NewBifrostContext(nil, time.Time{})
	if _, _, err := plugin.PostLLMHook(recordCtx, resp, nil); err != nil {
		t.Fatalf("PostLLMHook: %v", err)
	}

	// The next attempt must be refused by the gate.
	hookCtx := schemas.NewBifrostContext(nil, time.Time{})
	hookCtx.SetValue(schemas.BifrostContextKeyProviderKeys, map[schemas.ModelProvider][]schemas.Key{
		schemas.OpenAI: {{ID: "key-1"}},
	})
	req := &schemas.BifrostRequest{ChatRequest: &schemas.BifrostChatRequest{Provider: schemas.OpenAI, Model: "gpt-4o"}}
	if _, sc, err := plugin.PreProviderHook(hookCtx, req); err != nil || sc == nil {
		t.Fatalf("expected a capacity short-circuit, got sc=%v err=%v", sc, err)
	}

	h := newCooldownHandlerWithPlugin(plugin)
	ctx := newCooldownCtx(nil)
	h.getStats(ctx)

	var stats cooldownStatsResponse
	if err := json.Unmarshal(ctx.Response.Body(), &stats); err != nil {
		t.Fatalf("unmarshal stats: %v body=%s", err, ctx.Response.Body())
	}
	if got, want := stats.Capacity.MarkCount, uint64(1); got != want {
		t.Fatalf("capacity.mark_count = %d, want %d (body=%s)", got, want, ctx.Response.Body())
	}
	if got, want := stats.Capacity.TokenMarkCount, uint64(1); got != want {
		t.Fatalf("capacity.token_mark_count = %d, want %d", got, want)
	}
	row, ok := stats.Capacity.PerProvider["openai"]
	if !ok {
		t.Fatalf("capacity.per_provider has no openai row: %s", ctx.Response.Body())
	}
	if row.MarkCount != 1 {
		t.Fatalf("capacity.per_provider.openai.mark_count = %d, want 1", row.MarkCount)
	}
}
