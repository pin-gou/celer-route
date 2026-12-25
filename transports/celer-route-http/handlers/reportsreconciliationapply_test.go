package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/pin-gou/celer-route/framework/configstore/tables"
	"github.com/valyala/fasthttp"
)

// fakePricingReloader records ReloadPricing calls so handler tests can pin
// that apply refreshes the runtime pricing cache (or reports why it didn't).
type fakePricingReloader struct {
	calls int
	err   error
}

func (f *fakePricingReloader) ReloadPricing(context.Context) error {
	f.calls++
	return f.err
}

func decodeReportsJSON(t *testing.T, ctx *fasthttp.RequestCtx) map[string]any {
	t.Helper()
	var body map[string]any
	if err := json.Unmarshal(ctx.Response.Body(), &body); err != nil {
		t.Fatalf("body is not JSON: %v (%s)", err, ctx.Response.Body())
	}
	return body
}

// TestReconciliationApplyReloadsPricingCacheAndReportsImpact pins the P0-S2
// contract: a committed apply refreshes the runtime pricing cache and returns
// the impact/effect guidance an operator needs instead of just a row count.
func TestReconciliationApplyReloadsPricingCacheAndReportsImpact(t *testing.T) {
	store := &fakeReconciliationStore{}
	datasheet := twoModelReconSetup(store)
	reloader := &fakePricingReloader{}
	h := NewReportsReconciliationHandler(store, nil, datasheet, nil, reloader)
	ctx := newReportsCtx()
	ctx.SetUserValue("id", "recon-h2")
	h.apply(ctx)

	if ctx.Response.StatusCode() != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", ctx.Response.StatusCode(), ctx.Response.Body())
	}
	if reloader.calls != 1 {
		t.Fatalf("ReloadPricing calls = %d, want 1", reloader.calls)
	}
	body := decodeReportsJSON(t, ctx)
	if got := body["datasheet_rows_written"]; got != float64(2) {
		t.Errorf("datasheet_rows_written = %#v, want 2", got)
	}
	changed, ok := body["changed_rows"].([]any)
	if !ok || len(changed) != 2 {
		t.Fatalf("changed_rows = %#v, want 2 rows", body["changed_rows"])
	}
	first, ok := changed[0].(map[string]any)
	if !ok {
		t.Fatalf("changed_rows[0] is not an object: %#v", changed[0])
	}
	for _, key := range []string{"provider", "model", "mode", "input_cost_per_token_before", "input_cost_per_token_after", "output_cost_per_token_before", "output_cost_per_token_after"} {
		if _, ok := first[key]; !ok {
			t.Errorf("changed_rows[0] missing %q: %#v", key, first)
		}
	}
	if _, ok := body["logs_affected_estimate"]; !ok {
		t.Errorf("response missing logs_affected_estimate: %#v", body)
	}
	if got, ok := body["requires_cost_recalc"].(bool); !ok || !got {
		t.Errorf("requires_cost_recalc = %#v, want true", body["requires_cost_recalc"])
	}
	if got, ok := body["pricing_cache_reloaded"].(bool); !ok || !got {
		t.Errorf("pricing_cache_reloaded = %#v, want true", body["pricing_cache_reloaded"])
	}
	if got, ok := body["pricing_cache_reload_error"].(string); !ok || got != "" {
		t.Errorf("pricing_cache_reload_error = %#v, want empty string", body["pricing_cache_reload_error"])
	}
	if got, ok := body["sync_overwrite_protected"].(bool); !ok || !got {
		t.Errorf("sync_overwrite_protected = %#v, want true", body["sync_overwrite_protected"])
	}
	if got, ok := body["standard_prices_modified"].(bool); !ok || got {
		t.Errorf("standard_prices_modified = %#v, want false", body["standard_prices_modified"])
	}
	note, _ := body["note"].(string)
	for _, want := range []string{"standard_prices", "cost-recalc", "actual-cost"} {
		if !strings.Contains(note, want) {
			t.Errorf("note %q must mention %q", note, want)
		}
	}
	if store.persistedStatus != tables.ReconciliationStatusApplied {
		t.Errorf("persisted status = %q, want applied", store.persistedStatus)
	}
}

// TestReconciliationApplyReportsPricingCacheReloadFailure pins that a cache
// refresh failure does NOT turn the committed apply into a failed response;
// the response instead carries pricing_cache_reloaded=false and the error.
func TestReconciliationApplyReportsPricingCacheReloadFailure(t *testing.T) {
	store := &fakeReconciliationStore{}
	datasheet := twoModelReconSetup(store)
	reloader := &fakePricingReloader{err: errors.New("cache reload boom")}
	h := NewReportsReconciliationHandler(store, nil, datasheet, nil, reloader)
	ctx := newReportsCtx()
	ctx.SetUserValue("id", "recon-h2")
	h.apply(ctx)

	if ctx.Response.StatusCode() != http.StatusOK {
		t.Fatalf("status = %d, want 200 even when cache reload fails: %s", ctx.Response.StatusCode(), ctx.Response.Body())
	}
	if reloader.calls != 1 {
		t.Fatalf("ReloadPricing calls = %d, want 1", reloader.calls)
	}
	if store.persistedStatus != tables.ReconciliationStatusApplied {
		t.Errorf("persisted status = %q, want applied", store.persistedStatus)
	}
	body := decodeReportsJSON(t, ctx)
	if got, ok := body["pricing_cache_reloaded"].(bool); !ok || got {
		t.Errorf("pricing_cache_reloaded = %#v, want false", body["pricing_cache_reloaded"])
	}
	errMsg, _ := body["pricing_cache_reload_error"].(string)
	if !strings.Contains(errMsg, "cache reload boom") {
		t.Errorf("pricing_cache_reload_error = %q, want reload error", errMsg)
	}
	if got := body["datasheet_rows_written"]; got != float64(2) {
		t.Errorf("datasheet_rows_written = %#v, want 2", got)
	}
}

// TestReconciliationApplyHandlesNilReloader pins nil-safety for deployments
// without a ModelCatalog: apply still commits, but doesn't claim the cache
// was refreshed.
func TestReconciliationApplyHandlesNilReloader(t *testing.T) {
	store := &fakeReconciliationStore{}
	datasheet := twoModelReconSetup(store)
	h := NewReportsReconciliationHandler(store, nil, datasheet, nil, nil)
	ctx := newReportsCtx()
	ctx.SetUserValue("id", "recon-h2")
	h.apply(ctx)

	if ctx.Response.StatusCode() != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", ctx.Response.StatusCode(), ctx.Response.Body())
	}
	body := decodeReportsJSON(t, ctx)
	if got, ok := body["pricing_cache_reloaded"].(bool); !ok || got {
		t.Errorf("pricing_cache_reloaded = %#v, want false", body["pricing_cache_reloaded"])
	}
	errMsg, _ := body["pricing_cache_reload_error"].(string)
	if !strings.Contains(errMsg, "not configured") {
		t.Errorf("pricing_cache_reload_error = %q, want not-configured message", errMsg)
	}
}

// TestReconciliationPreviewNoteClarifiesScope pins the wording contract on
// preview: actual-side datasheet only, standard_prices untouched, historical
// logs recalculated by cost-recalc.
func TestReconciliationPreviewNoteClarifiesScope(t *testing.T) {
	store := &fakeReconciliationStore{}
	datasheet := twoModelReconSetup(store)
	h := NewReportsReconciliationHandler(store, nil, datasheet, nil, nil)
	ctx := newReportsCtx()
	ctx.SetUserValue("id", "recon-h2")
	h.preview(ctx)

	if ctx.Response.StatusCode() != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", ctx.Response.StatusCode(), ctx.Response.Body())
	}
	body := decodeReportsJSON(t, ctx)
	note, _ := body["note"].(string)
	for _, want := range []string{"actual-cost", "standard_prices", "cost-recalc", "additional_attributes"} {
		if !strings.Contains(note, want) {
			t.Errorf("preview note %q must mention %q", note, want)
		}
	}
}
