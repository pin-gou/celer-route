package handlers

import (
	"context"
	"encoding/json"
	"github.com/pin-gou/celer-route/core/schemas"
	"github.com/pin-gou/celer-route/framework/configstore/tables"
	"github.com/pin-gou/celer-route/framework/logstore"
	"github.com/pin-gou/celer-route/framework/reconciliation"
	"github.com/valyala/fasthttp"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type fakeReconP4CStore struct {
	*fakeReconciliationStore
	audits []tables.TableAuditLog
}

func (f *fakeReconP4CStore) CreateAuditLog(_ context.Context, entry *tables.TableAuditLog) error {
	if entry == nil {
		return nil
	}
	f.audits = append(f.audits, *entry)
	return nil
}

func newTestReconciliationClient(t *testing.T, provider, serverURL, key string) *reconciliation.Client {
	t.Helper()
	pc := &reconciliation.ProviderConfig{
		Enabled: true,
		APIKey:  schemas.NewSecretVar(key),
		BaseURL: serverURL,
	}
	u := &reconciliation.UsageAPIConfig{Enabled: true}
	switch provider {
	case reconciliation.ProviderOpenAI:
		u.OpenAI = pc
	case reconciliation.ProviderAnthropic:
		u.Anthropic = pc
	case reconciliation.ProviderDeepSeek:
		u.DeepSeek = pc
	}
	client := reconciliation.NewClient((&reconciliation.Config{UsageAPI: u}).Normalize(), nil)
	return client
}

func TestReconciliationCapabilitiesDefaultAndConfiguredAdditiveStatus(t *testing.T) {
	// Default (no config-backed client): legacy fields unchanged + additive status.
	h := NewReportsReconciliationHandler(&fakeReconciliationStore{}, nil, nil, nil, nil)
	ctx := dispatchReconRoute(t, h, fasthttp.MethodGet, "/api/reports/reconciliations/capabilities", nil, "")
	if ctx.Response.StatusCode() != http.StatusOK {
		t.Fatalf("status = %d", ctx.Response.StatusCode())
	}
	body := decodeReportsJSON(t, ctx)
	if body["usage_api_available"] != false {
		t.Fatalf("usage_api_available = %#v", body["usage_api_available"])
	}
	if got, _ := body["configured_usage_api_providers"].([]any); len(got) != 0 {
		t.Fatalf("configured_usage_api_providers = %#v, want empty", got)
	}
	clients, ok := body["usage_api_clients"].([]any)
	if !ok || len(clients) != 3 {
		t.Fatalf("usage_api_clients = %#v", body["usage_api_clients"])
	}
	schedule, _ := body["schedule"].(map[string]any)
	if schedule == nil || schedule["enabled"] != false || schedule["default_disabled"] != true {
		t.Fatalf("schedule = %#v, want disabled default", schedule)
	}

	// Configured client: only the enabled provider is available; secret never
	// appears in capabilities.
	const sentinel = "SENTINEL_OPENAI_RECON_KEY"
	cfg := (&reconciliation.Config{UsageAPI: &reconciliation.UsageAPIConfig{
		Enabled: true,
		OpenAI:  &reconciliation.ProviderConfig{Enabled: true, APIKey: schemas.NewSecretVar(sentinel)},
	}}).Normalize()
	client := reconciliation.NewClient(cfg, nil)
	store := &fakeReconciliationStore{}
	h2 := NewReportsReconciliationHandler(store, nil, nil, nil, nil)
	h2.SetUsageClient(client)
	ctx = dispatchReconRoute(t, h2, fasthttp.MethodGet, "/api/reports/reconciliations/capabilities", nil, "")
	if ctx.Response.StatusCode() != http.StatusOK {
		t.Fatalf("status = %d", ctx.Response.StatusCode())
	}
	raw := string(ctx.Response.Body())
	if strings.Contains(raw, sentinel) {
		t.Fatalf("capabilities leaked secret: %s", raw)
	}
	body = decodeReportsJSON(t, ctx)
	if body["usage_api_available"] != true {
		t.Fatalf("usage_api_available = %#v, want true", body["usage_api_available"])
	}
	if body["recommended_source"] != tables.ReconciliationSourceUsageAPI {
		t.Fatalf("recommended_source = %#v", body["recommended_source"])
	}
	configured, _ := body["configured_usage_api_providers"].([]any)
	if len(configured) != 1 || configured[0] != reconciliation.ProviderOpenAI {
		t.Fatalf("configured_usage_api_providers = %#v", configured)
	}
	clients, _ = body["usage_api_clients"].([]any)
	if len(clients) != 3 {
		t.Fatalf("usage_api_clients = %#v", clients)
	}
	byProvider := map[string]map[string]any{}
	for _, rawClient := range clients {
		entry, _ := rawClient.(map[string]any)
		byProvider[entry["provider"].(string)] = entry
	}
	if byProvider["openai"]["status"] != "enabled" || byProvider["openai"]["credential_source"] != "config" {
		t.Fatalf("openai client status = %#v", byProvider["openai"])
	}
	if byProvider["anthropic"]["status"] != "disabled" && byProvider["anthropic"]["status"] != "not_configured" {
		t.Fatalf("anthropic client status = %#v", byProvider["anthropic"])
	}
}

func TestReconciliationRunWithRealClientCreatesBatchAndAudit(t *testing.T) {
	const sentinel = "SENTINEL_OPENAI_REAL_KEY"
	var gotAuth string
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		_, _ = w.Write([]byte(`{"data":[{"results":[{"amount":{"value":12,"currency":"usd"},"model":"gpt-4o"}]}]}`))
	}))
	defer srv.Close()
	client := newTestReconciliationClient(t, reconciliation.ProviderOpenAI, srv.URL, sentinel)
	httpClient := srv.Client()
	httpClient.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	client.SetHTTPClient(httpClient)
	client.SetRetryBackoff(0)

	base := &fakeReconciliationStore{}
	store := &fakeReconP4CStore{fakeReconciliationStore: base}
	ls := &fakeReconLogStore{rankings: []logstore.ModelRankingWithTrend{
		{ModelRankingEntry: logstore.ModelRankingEntry{Model: "gpt-4o", TotalRequests: 10, TotalTokens: 1000, TotalCost: 10}},
	}}
	h := NewReportsReconciliationHandler(store, ls, nil, nil, nil)
	h.SetUsageClient(client)
	ctx := newReportsCtx()
	ctx.Request.Header.SetMethod("POST")
	ctx.Request.SetBody([]byte(`{"provider":"openai","period":"2026-09"}`))
	h.run(ctx)
	if ctx.Response.StatusCode() != http.StatusOK {
		t.Fatalf("status = %d: %s", ctx.Response.StatusCode(), ctx.Response.Body())
	}
	if gotAuth != "Bearer "+sentinel {
		t.Fatalf("Authorization header not sent as expected")
	}
	raw := string(ctx.Response.Body())
	if strings.Contains(raw, sentinel) {
		t.Fatalf("run response leaked secret: %s", raw)
	}
	body := decodeReportsJSON(t, ctx)
	if body["status"] != tables.ReconciliationStatusMatched {
		t.Fatalf("status = %#v, want matched", body["status"])
	}
	if body["usage_api_configured"] != true {
		t.Fatalf("usage_api_configured = %#v", body["usage_api_configured"])
	}
	if body["requires_invoice_upload"] != false {
		t.Fatalf("requires_invoice_upload = %#v", body["requires_invoice_upload"])
	}
	if len(base.createCalls) != 1 {
		t.Fatalf("createCalls = %d, want 1", len(base.createCalls))
	}
	batch := base.createCalls[0]
	if batch.Source != tables.ReconciliationSourceUsageAPI || batch.Status != tables.ReconciliationStatusMatched {
		t.Fatalf("batch = %+v", batch)
	}
	if batch.ProviderCost != 12 || batch.GatewayCost != 10 || batch.Delta != 2 {
		t.Fatalf("totals = %+v", batch)
	}
	if len(store.audits) != 1 {
		t.Fatalf("audits = %d, want 1", len(store.audits))
	}
	audit := store.audits[0]
	if audit.Action != "reconciliation.run" || audit.ActorType != tables.AuditActorTypeAdmin || audit.TargetType != "billing_reconciliation" {
		t.Fatalf("audit row = %+v", audit)
	}
	if audit.TargetID == nil || *audit.TargetID != batch.ID {
		t.Fatalf("audit target id = %v, want %s", audit.TargetID, batch.ID)
	}
	auditText := audit.Summary
	if audit.AfterJSON != nil {
		auditText += *audit.AfterJSON
	}
	if strings.Contains(auditText, sentinel) {
		t.Fatalf("audit leaked secret: %s", auditText)
	}
}

func TestReconciliationRunRealClientErrorSanitizedFeedback(t *testing.T) {
	const sentinel = "SENTINEL_OPENAI_FAIL_KEY"
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte("bad key " + sentinel))
	}))
	defer srv.Close()
	client := newTestReconciliationClient(t, reconciliation.ProviderOpenAI, srv.URL, sentinel)
	httpClient := srv.Client()
	httpClient.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	client.SetHTTPClient(httpClient)
	client.SetRetryBackoff(0)
	client.SetMaxRetries(0)

	base := &fakeReconciliationStore{}
	store := &fakeReconP4CStore{fakeReconciliationStore: base}
	ls := &fakeReconLogStore{rankings: []logstore.ModelRankingWithTrend{
		{ModelRankingEntry: logstore.ModelRankingEntry{Model: "gpt-4o", TotalRequests: 5, TotalTokens: 500, TotalCost: 4}},
	}}
	h := NewReportsReconciliationHandler(store, ls, nil, nil, nil)
	h.SetUsageClient(client)
	ctx := newReportsCtx()
	ctx.Request.Header.SetMethod("POST")
	ctx.Request.SetBody([]byte(`{"provider":"openai","period":"2026-09"}`))
	h.run(ctx)
	if ctx.Response.StatusCode() != http.StatusOK {
		t.Fatalf("status = %d: %s", ctx.Response.StatusCode(), ctx.Response.Body())
	}
	raw := string(ctx.Response.Body())
	if strings.Contains(raw, sentinel) || strings.Contains(strings.ToLower(raw), "bad key") {
		t.Fatalf("error response leaked provider body/secret: %s", raw)
	}
	body := decodeReportsJSON(t, ctx)
	if body["status"] != tables.ReconciliationStatusError {
		t.Fatalf("status = %#v, want error", body["status"])
	}
	if body["requires_invoice_upload"] != true {
		t.Fatalf("requires_invoice_upload = %#v, want true", body["requires_invoice_upload"])
	}
	msg, _ := body["message"].(string)
	if !strings.Contains(strings.ToLower(msg), "invoice") || !strings.Contains(strings.ToLower(msg), "usage api request failed") {
		t.Fatalf("message = %q", msg)
	}
	if len(base.createCalls) != 1 {
		t.Fatalf("createCalls = %d, want 1", len(base.createCalls))
	}
	if base.createCalls[0].Status != tables.ReconciliationStatusError {
		t.Fatalf("batch status = %q", base.createCalls[0].Status)
	}
	if base.createCalls[0].Notes != nil && strings.Contains(*base.createCalls[0].Notes, sentinel) {
		t.Fatalf("batch notes leaked secret: %s", *base.createCalls[0].Notes)
	}
	if len(store.audits) != 1 {
		t.Fatalf("audits = %d, want 1", len(store.audits))
	}
	var after map[string]any
	if store.audits[0].AfterJSON != nil {
		_ = json.Unmarshal([]byte(*store.audits[0].AfterJSON), &after)
	}
	if after["outcome"] != "failure" {
		t.Fatalf("audit after = %#v", after)
	}
}

func TestReconciliationRunPeriodAndUnsupportedWithRichClient(t *testing.T) {
	// Rich client configured for openai, but run for azure (unsupported) must
	// keep the legacy unsupported batch behavior.
	cfg := (&reconciliation.Config{UsageAPI: &reconciliation.UsageAPIConfig{
		Enabled: true,
		OpenAI:  &reconciliation.ProviderConfig{Enabled: true, APIKey: schemas.NewSecretVar("SENTINEL")},
	}}).Normalize()
	client := reconciliation.NewClient(cfg, nil)
	store := &fakeReconP4CStore{fakeReconciliationStore: &fakeReconciliationStore{}}
	ls := &fakeReconLogStore{rankings: []logstore.ModelRankingWithTrend{
		{ModelRankingEntry: logstore.ModelRankingEntry{Model: "gpt-4o", TotalRequests: 1, TotalTokens: 10, TotalCost: 1}},
	}}
	h := NewReportsReconciliationHandler(store, ls, nil, nil, nil)
	h.SetUsageClient(client)
	ctx := newReportsCtx()
	ctx.Request.Header.SetMethod("POST")
	ctx.Request.SetBody([]byte(`{"provider":"azure","period":"2026-09"}`))
	h.run(ctx)
	if ctx.Response.StatusCode() != http.StatusOK {
		t.Fatalf("status = %d: %s", ctx.Response.StatusCode(), ctx.Response.Body())
	}
	body := decodeReportsJSON(t, ctx)
	if body["status"] != tables.ReconciliationStatusUnsupported {
		t.Fatalf("status = %#v, want unsupported", body["status"])
	}
	if body["requires_invoice_upload"] != true {
		t.Fatalf("requires_invoice_upload = %#v", body["requires_invoice_upload"])
	}
	// Provider is a first-wave provider but not configured in the rich client:
	// pending batch (existing semantics) rather than 500/unsupported.
	ctx = newReportsCtx()
	ctx.Request.Header.SetMethod("POST")
	ctx.Request.SetBody([]byte(`{"provider":"anthropic","period":"2026-09"}`))
	h.run(ctx)
	if ctx.Response.StatusCode() != http.StatusOK {
		t.Fatalf("status = %d: %s", ctx.Response.StatusCode(), ctx.Response.Body())
	}
	body = decodeReportsJSON(t, ctx)
	if body["status"] != tables.ReconciliationStatusPending {
		t.Fatalf("anthropic status = %#v, want pending", body["status"])
	}
	if body["usage_api_configured"] != false {
		t.Fatalf("usage_api_configured = %#v, want false", body["usage_api_configured"])
	}
}
