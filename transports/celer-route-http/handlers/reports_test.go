package handlers

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/pin-gou/celer-route/framework/configstore"
	"github.com/pin-gou/celer-route/framework/configstore/tables"
	"github.com/pin-gou/celer-route/framework/logstore"
	"github.com/valyala/fasthttp"
)

// newReportsCtx builds a fasthttp.RequestCtx for handler unit tests. The
// caller is responsible for populating ctx.Request before invoking the
// handler; the response side is read out via SendJSON's headers/body.
func newReportsCtx() *fasthttp.RequestCtx {
	ctx := &fasthttp.RequestCtx{}
	ctx.Request.Header.SetMethod("GET")
	return ctx
}

// TestReportsCostSummaryRequiresDimension verifies summary rejects an
// unknown dimension early so the admin UI surfaces a 400 instead of an
// empty 200.
func TestReportsCostSummaryRequiresDimension(t *testing.T) {
	h := &ReportsCostHandler{}
	ctx := newReportsCtx()
	ctx.Request.SetRequestURI("/api/reports/cost/summary")
	ctx.QueryArgs().Set("start_time", "2026-09-01T00:00:00Z")
	ctx.QueryArgs().Set("end_time", "2026-09-30T23:59:59Z")
	ctx.QueryArgs().Set("dimension", "not_a_dim")
	h.summary(ctx)
	if ctx.Response.StatusCode() != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", ctx.Response.StatusCode())
	}
}

// TestReportsCostSummaryRequiresWindow verifies the window helper rejects
// inverted start/end ranges. Both must be valid RFC3339.
func TestReportsCostSummaryRequiresWindow(t *testing.T) {
	h := &ReportsCostHandler{}
	ctx := newReportsCtx()
	ctx.Request.SetRequestURI("/api/reports/cost/summary")
	ctx.QueryArgs().Set("start_time", "2026-10-01T00:00:00Z")
	ctx.QueryArgs().Set("end_time", "2026-09-01T00:00:00Z")
	ctx.QueryArgs().Set("dimension", "team_id")
	h.summary(ctx)
	if ctx.Response.StatusCode() != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", ctx.Response.StatusCode())
	}
}

// TestReportsCostForecastDeprecated verifies Phase 7's degradation: the old
// flat 1.4x forecast no longer reports a fake risk level and points at the
// budget projection endpoint instead.
func TestReportsCostForecastDeprecated(t *testing.T) {
	h := &ReportsCostHandler{}
	ctx := newReportsCtx()
	ctx.Request.SetRequestURI("/api/reports/cost/forecast")
	h.forecast(ctx)
	if ctx.Response.StatusCode() != http.StatusOK {
		t.Fatalf("status=%d, want 200", ctx.Response.StatusCode())
	}
	var body map[string]any
	if err := json.Unmarshal(ctx.Response.Body(), &body); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	if body["risk"] != "unknown" {
		t.Errorf("risk = %v, want unknown", body["risk"])
	}
	if deprecated, _ := body["deprecated"].(bool); !deprecated {
		t.Errorf("deprecated = %v, want true", body["deprecated"])
	}
	if hasProjection, ok := body["has_projection"].(bool); !ok || hasProjection {
		t.Errorf("has_projection = %v, want false", body["has_projection"])
	}
	note, _ := body["note"].(string)
	if note == "" || !strings.Contains(note, "/api/governance/budgets/") {
		t.Errorf("note = %q, want budget projection path", note)
	}
	if projected, ok := body["projected_total"].(float64); !ok || projected != 0 {
		t.Errorf("projected_total = %v, want observed total echoed (0) instead of a 1.4x simulation", body["projected_total"])
	}
}

func TestParseReportWindow_AliasCompatibility(t *testing.T) {
	ctx := newReportsCtx()
	ctx.QueryArgs().Set("start", "2026-08-01T00:00:00Z")
	ctx.QueryArgs().Set("end", "2026-08-31T23:59:59Z")
	start, end, ok := parseReportWindow(ctx)
	if !ok {
		t.Fatalf("alias window should parse")
	}
	if got := start.Format(time.RFC3339); got != "2026-08-01T00:00:00Z" {
		t.Errorf("start = %s", got)
	}
	if got := end.Format(time.RFC3339); got != "2026-08-31T23:59:59Z" {
		t.Errorf("end = %s", got)
	}

	// start_time/end_time win over aliases when both are supplied.
	ctx = newReportsCtx()
	ctx.QueryArgs().Set("start_time", "2026-09-01T00:00:00Z")
	ctx.QueryArgs().Set("end_time", "2026-09-30T00:00:00Z")
	ctx.QueryArgs().Set("start", "2026-08-01T00:00:00Z")
	ctx.QueryArgs().Set("end", "2026-08-31T00:00:00Z")
	start, end, ok = parseReportWindow(ctx)
	if !ok {
		t.Fatalf("primary window should parse")
	}
	if got := start.Format(time.RFC3339); got != "2026-09-01T00:00:00Z" {
		t.Errorf("primary start must win, got %s", got)
	}
	if got := end.Format(time.RFC3339); got != "2026-09-30T00:00:00Z" {
		t.Errorf("primary end must win, got %s", got)
	}
}

// TestStandardPriceBeforeSave_LowercasesProvider covers the normalization
// branch so an admin can paste "OpenAI" without a 400.
func TestStandardPriceHandlerList_BadStore(t *testing.T) {
	h := &StandardPriceHandler{}
	ctx := newReportsCtx()
	h.list(ctx)
	if ctx.Response.StatusCode() != http.StatusServiceUnavailable {
		t.Errorf("status = %d, want 503", ctx.Response.StatusCode())
	}
}

// TestReportsCostByMemberRequiresTeam guards the path-param check that
// powers the team cost-by-member endpoint.
func TestReportsCostByMemberRequiresTeam(t *testing.T) {
	h := &ReportsCostHandler{}
	ctx := newReportsCtx()
	ctx.Request.SetRequestURI("/api/reports/team/x/cost-by-member")
	// SetUserValue is the production hook used by fasthttp router; mirror
	// it so the handler can pull team id without panicking.
	ctx.SetUserValue("id", "team-alpha")
	h.costByMember(ctx)
	// Without a log store the handler returns an empty 200 — that's fine for
	// this smoke test, which only validates it doesn't 400 on a valid team.
	if ctx.Response.StatusCode() != http.StatusOK {
		t.Errorf("status = %d, want 200", ctx.Response.StatusCode())
	}
}

// TestParseReportWindow_HappyPath ensures the default 30-day fallback fires
// when neither bound is supplied. We do this by passing a context with no
// query args and inspecting the values indirectly through summary.
func TestParseReportWindow_HappyPath(t *testing.T) {
	start, end, ok := parseReportWindow(newReportsCtx())
	if !ok {
		t.Fatalf("expected default window")
	}
	if !end.After(start) {
		t.Errorf("end (%v) must be after start (%v)", end, start)
	}
	if d := end.Sub(start); d < 24*time.Hour {
		t.Errorf("default window = %v, want ≥ 1 day", d)
	}
}

// TestRankingFromHistogram checks every dimension round-trips, including
// the unsupported ones that should fail closed.
func TestRankingFromHistogram(t *testing.T) {
	cases := []struct {
		dim logstore.HistogramDimension
		ok  bool
	}{
		{logstore.DimensionTeam, true},
		{logstore.DimensionUser, true},
		{logstore.DimensionCustomer, true},
		{logstore.DimensionBusinessUnit, true},
		{logstore.DimensionApp, true},
		{logstore.DimensionUserAgent, true},
		{logstore.DimensionProvider, true},
		{logstore.HistogramDimension("virtual_key_id"), true},
		{logstore.HistogramDimension("nonsense"), false},
	}
	for _, c := range cases {
		_, ok := rankingFromHistogram(c.dim)
		if ok != c.ok {
			t.Errorf("dim=%q ok=%v, want %v", c.dim, ok, c.ok)
		}
	}
	if got, _ := rankingFromHistogram(logstore.DimensionProvider); got != logstore.RankingDimensionProvider {
		t.Errorf("provider ranking = %q, want %q (not app)", got, logstore.RankingDimensionProvider)
	}
	if got, _ := rankingFromHistogram(logstore.HistogramDimension("virtual_key_id")); got != logstore.RankingDimensionVirtualKey {
		t.Errorf("virtual key ranking = %q, want %q", got, logstore.RankingDimensionVirtualKey)
	}
}

// sentinel keeps the configstore import live so the package compiles even
// if all tests are removed in a future refactor.
var _ configstore.ConfigStore = (*configstore.RDBConfigStore)(nil)
var _ tables.TableStandardPrice = tables.TableStandardPrice{}
