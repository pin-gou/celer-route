package providercooldown

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/pin-gou/celer-route/core/schemas"
)

// The capacity gate's lifetime interceptions, surfaced under stats.capacity.
//
// mark_count / suppressed_count (cooldown.go) count what the cooldown RULES
// did AFTER an upstream 429. The gate acts BEFORE the request is sent, so none
// of its work shows up there — the two halves of the mechanism were
// indistinguishable on the stats surface, and the only way to see that the
// gate was saving anyone was to read the log.
//
// The contract pinned here:
//   - an interception increments MarkCount and the dimension counter(s) that
//     were actually over their threshold (tokens and/or requests);
//   - an allowed request increments AllowedCount but never MarkCount;
//   - a rejected request is not accounted again (it never reached upstream);
//   - the counter is per provider, so one provider's rejections never show up
//     under another's name.

// newInterceptStatsPlugin builds a plugin whose gate is ready to be driven by
// recordUsage / PreProviderHook below. The fake clock is shared by the gate
// and the state so recording and checking always agree on the second.
func newInterceptStatsPlugin(t *testing.T, cfg *CapacityConfig) (*CooldownPlugin, *fakeClock) {
	t.Helper()
	clk := newFakeClock()
	return newCapacityTestPlugin(t, clk, cfg), clk
}

func TestCapacityInterceptionIsCountedPerDimension(t *testing.T) {
	p, _ := newInterceptStatsPlugin(t, &CapacityConfig{
		Enabled:       true,
		TokenLimit:    1000,
		Headroom:      0.9,
		WindowSeconds: 60,
		Action:        CapacityActionFallback,
	})
	provider := schemas.OpenAI
	model := "gpt-4o"

	// Below the threshold: allowed, and the allow counter moves.
	recordUsage(t, p, provider, model, 899)
	ctx := capacityCtx(provider, schemas.Key{ID: "key-1"})
	_, sc, err := p.PreProviderHook(ctx, capacityReq(provider, model))
	if err != nil {
		t.Fatalf("PreProviderHook: %v", err)
	}
	if sc != nil {
		t.Fatalf("must not short-circuit below the threshold, got %+v", sc)
	}
	stats := p.Stats()
	if stats.Capacity.MarkCount != 0 {
		t.Fatalf("no interception yet, capacity.mark_count = %d, want 0", stats.Capacity.MarkCount)
	}
	if stats.Capacity.AllowedCount != 1 {
		t.Fatalf("capacity.allowed_count = %d, want 1", stats.Capacity.AllowedCount)
	}

	// Cross the threshold, then intercept once.
	recordUsage(t, p, provider, model, 1)
	ctx2 := capacityCtx(provider, schemas.Key{ID: "key-1"})
	_, sc2, err := p.PreProviderHook(ctx2, capacityReq(provider, model))
	if err != nil {
		t.Fatalf("PreProviderHook: %v", err)
	}
	if sc2 == nil {
		t.Fatal("expected the gate to short-circuit once the budget is spent")
	}

	stats = p.Stats()
	if got, want := stats.Capacity.MarkCount, uint64(1); got != want {
		t.Fatalf("capacity.mark_count after one interception = %d, want %d", got, want)
	}
	if got, want := stats.Capacity.TokenMarkCount, uint64(1); got != want {
		t.Fatalf("capacity.token_mark_count = %d, want %d (the token budget was the one that tripped)", got, want)
	}
	if got, want := stats.Capacity.RequestMarkCount, uint64(0); got != want {
		t.Fatalf("capacity.request_mark_count = %d, want %d (no request budget configured)", got, want)
	}
	if got, want := stats.Capacity.AllowedCount, uint64(1); got != want {
		t.Fatalf("capacity.allowed_count = %d, want %d", got, want)
	}

	// A second interception keeps accumulating: the number is a lifetime
	// counter, not a snapshot.
	ctx3 := capacityCtx(provider, schemas.Key{ID: "key-1"})
	if _, sc3, _ := p.PreProviderHook(ctx3, capacityReq(provider, model)); sc3 == nil {
		t.Fatal("expected the gate to still short-circuit")
	}
	if got, want := p.Stats().Capacity.MarkCount, uint64(2); got != want {
		t.Fatalf("capacity.mark_count = %d, want %d", got, want)
	}
}

func TestCapacityInterceptionCountsBothDimensions(t *testing.T) {
	p, _ := newInterceptStatsPlugin(t, &CapacityConfig{
		Enabled:       true,
		TokenLimit:    1000,
		RequestLimit:  3,
		Headroom:      1,
		WindowSeconds: 60,
		Action:        CapacityActionFallback,
	})
	provider := schemas.Anthropic
	model := "claude-sonnet-4"

	// Three requests at max headroom = the request budget is spent; the
	// token budget stays far below its threshold.
	recordUsage(t, p, provider, model, 10)
	recordUsage(t, p, provider, model, 10)
	recordUsage(t, p, provider, model, 10)

	ctx := capacityCtx(provider, schemas.Key{ID: "key-1"})
	_, sc, err := p.PreProviderHook(ctx, capacityReq(provider, model))
	if err != nil {
		t.Fatalf("PreProviderHook: %v", err)
	}
	if sc == nil {
		t.Fatal("expected the request budget to short-circuit")
	}
	stats := p.Stats()
	if got, want := stats.Capacity.RequestMarkCount, uint64(1); got != want {
		t.Fatalf("capacity.request_mark_count = %d, want %d", got, want)
	}
	if got, want := stats.Capacity.TokenMarkCount, uint64(0); got != want {
		t.Fatalf("capacity.token_mark_count = %d, want %d (tokens were far under budget)", got, want)
	}
}

func TestCapacityInterceptionIsPerProvider(t *testing.T) {
	p, _ := newInterceptStatsPlugin(t, &CapacityConfig{
		Enabled:       true,
		TokenLimit:    1000,
		Headroom:      0.9,
		WindowSeconds: 60,
		Action:        CapacityActionFallback,
	})
	// Only openai spends its budget.
	recordUsage(t, p, schemas.OpenAI, "gpt-4o", 1000)
	recordUsage(t, p, schemas.Anthropic, "claude", 10)

	if _, sc, _ := p.PreProviderHook(capacityCtx(schemas.OpenAI, schemas.Key{ID: "k"}), capacityReq(schemas.OpenAI, "gpt-4o")); sc == nil {
		t.Fatal("expected openai to short-circuit")
	}
	stats := p.Stats()
	if got, want := stats.Capacity.MarkCount, uint64(1); got != want {
		t.Fatalf("capacity.mark_count = %d, want %d", got, want)
	}
	if got, want := stats.Capacity.PerProvider["openai"].MarkCount, uint64(1); got != want {
		t.Fatalf("per_provider[openai].mark_count = %d, want %d", got, want)
	}
	if row, ok := stats.Capacity.PerProvider["anthropic"]; ok && row.MarkCount != 0 {
		t.Fatalf("anthropic was never intercepted, got mark_count %d", row.MarkCount)
	}

	// A health check on the other provider still passes: it never spent its
	// budget.
	if _, sc, _ := p.PreProviderHook(capacityCtx(schemas.Anthropic, schemas.Key{ID: "k"}), capacityReq(schemas.Anthropic, "claude")); sc != nil {
		t.Fatal("anthropic must not be gated by openai's usage")
	}
}

// A rejected request never reaches upstream, so it must not be recorded as
// usage again — that would let the rejection extend the very window that
// rejected it. This already held before the counters existed (see
// TestCapacityGateDoesNotCountRejectedRequests); the assertion here is that
// the counter does not change that.
func TestCapacityInterceptionDoesNotRecordRejectedRequests(t *testing.T) {
	p, _ := newInterceptStatsPlugin(t, &CapacityConfig{
		Enabled:       true,
		TokenLimit:    1000,
		Headroom:      0.9,
		WindowSeconds: 60,
		Action:        CapacityActionFallback,
	})
	provider := schemas.OpenAI
	model := "gpt-4o"
	recordUsage(t, p, provider, model, 1000)

	for i := 0; i < 3; i++ {
		ctx := capacityCtx(provider, schemas.Key{ID: "key-1"})
		_, sc, err := p.PreProviderHook(ctx, capacityReq(provider, model))
		if err != nil || sc == nil {
			t.Fatalf("iteration %d: expected a short-circuit, got sc=%v err=%v", i, sc, err)
		}
	}
	if got, want := p.Stats().Capacity.MarkCount, uint64(3); got != want {
		t.Fatalf("capacity.mark_count = %d, want %d (one per refused request)", got, want)
	}
}

// The counters must survive serialization: the UI reads snake_case JSON.
func TestCapacityStatsJSONShape(t *testing.T) {
	s := NewCooldownState(time.Minute)
	s.capacityMark(schemas.OpenAI, true, false)
	s.capacityMark(schemas.OpenAI, false, true)
	s.capacityAllow(schemas.OpenAI)
	s.capacityAllow(schemas.OpenAI)

	raw, err := json.Marshal(s.Stats().Capacity)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var wire map[string]any
	if err := json.Unmarshal(raw, &wire); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if got := wire["mark_count"]; got != float64(2) {
		t.Fatalf("mark_count = %v, want 2 (one refusal per capacityMark call)", got)
	}
	if got := wire["token_mark_count"]; got != float64(1) {
		t.Fatalf("token_mark_count = %v, want 1", got)
	}
	if got := wire["request_mark_count"]; got != float64(1) {
		t.Fatalf("request_mark_count = %v, want 1", got)
	}
	if got := wire["allowed_count"]; got != float64(2) {
		t.Fatalf("allowed_count = %v, want 2", got)
	}
	perProvider, ok := wire["per_provider"].(map[string]any)
	if !ok {
		t.Fatalf("per_provider missing from %s", raw)
	}
	row, ok := perProvider["openai"].(map[string]any)
	if !ok {
		t.Fatalf("per_provider.openai missing from %s", raw)
	}
	if got := row["mark_count"]; got != float64(2) {
		t.Fatalf("per_provider.openai.mark_count = %v, want 2", got)
	}
}

// An empty state still emits the capacity block, with zeros — the UI shows
// "0 interceptions" only when the plugin really reports zero, never because
// the field was absent.
func TestCapacityStatsEmptyStateIsZero(t *testing.T) {
	s := NewCooldownState(time.Minute)
	stats := s.Stats()
	if stats.Capacity.MarkCount != 0 || stats.Capacity.AllowedCount != 0 {
		t.Fatalf("fresh state must report zero capacity counters, got %+v", stats.Capacity)
	}
	raw, err := json.Marshal(stats.Capacity)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var wire map[string]any
	if err := json.Unmarshal(raw, &wire); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	for _, field := range []string{"mark_count", "token_mark_count", "request_mark_count", "allowed_count", "per_provider"} {
		if _, ok := wire[field]; !ok {
			t.Fatalf("field %q must always be present, got %s", field, raw)
		}
	}
}
