package reconciliation

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pin-gou/celer-route/core/schemas"
)

type reconcileTestLogger struct {
	lines []string
}

type reconcileTestLogBuilder struct{}

func (reconcileTestLogBuilder) Str(string, string) schemas.LogEventBuilder {
	return reconcileTestLogBuilder{}
}
func (reconcileTestLogBuilder) Int(string, int) schemas.LogEventBuilder {
	return reconcileTestLogBuilder{}
}
func (reconcileTestLogBuilder) Int64(string, int64) schemas.LogEventBuilder {
	return reconcileTestLogBuilder{}
}
func (reconcileTestLogBuilder) Send() {}

func (l *reconcileTestLogger) Debug(msg string, args ...any) {
	l.lines = append(l.lines, fmt.Sprintf(msg, args...))
}
func (l *reconcileTestLogger) Info(msg string, args ...any) {
	l.lines = append(l.lines, fmt.Sprintf(msg, args...))
}
func (l *reconcileTestLogger) Warn(msg string, args ...any) {
	l.lines = append(l.lines, fmt.Sprintf(msg, args...))
}
func (l *reconcileTestLogger) Error(msg string, args ...any) {
	l.lines = append(l.lines, fmt.Sprintf(msg, args...))
}
func (l *reconcileTestLogger) Fatal(msg string, args ...any) {
	l.lines = append(l.lines, fmt.Sprintf(msg, args...))
}
func (l *reconcileTestLogger) SetLevel(schemas.LogLevel)              {}
func (l *reconcileTestLogger) SetOutputType(schemas.LoggerOutputType) {}
func (l *reconcileTestLogger) LogHTTPRequest(schemas.LogLevel, string) schemas.LogEventBuilder {
	return reconcileTestLogBuilder{}
}

func testServerClient(srv *httptest.Server) *http.Client {
	c := srv.Client()
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return c
}

func newTestClient(t *testing.T, provider, baseURL, key string, logger schemas.Logger) *Client {
	t.Helper()
	pc := &ProviderConfig{Enabled: true, APIKey: schemas.NewSecretVar(key), BaseURL: baseURL}
	u := &UsageAPIConfig{Enabled: true}
	switch provider {
	case ProviderOpenAI:
		u.OpenAI = pc
	case ProviderAnthropic:
		u.Anthropic = pc
	case ProviderDeepSeek:
		u.DeepSeek = pc
	}
	c := NewClient((&Config{UsageAPI: u}).Normalize(), logger)
	c.SetRetryBackoff(0)
	return c
}

func TestOpenAIAdapterParsesCostsAndDoesNotLeakKey(t *testing.T) {
	const key = "SENTINEL_OPENAI_ADMIN_KEY"
	var gotPath, gotAuth, gotStart, gotEnd string
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotAuth = r.Header.Get("Authorization")
		gotStart = r.URL.Query().Get("start_time")
		gotEnd = r.URL.Query().Get("end_time")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"object":"page",
			"data":[
				{"object":"bucket","start_time":1,"end_time":2,"results":[
					{"object":"organization.costs.result","amount":{"value":12.5,"currency":"usd"},"model":"gpt-4o"},
					{"object":"organization.costs.result","amount":{"value":"2.5","currency":"USD"},"line_item":"gpt-4o-mini"}
				]}
			]
		}`))
	}))
	defer srv.Close()

	logger := &reconcileTestLogger{}
	c := newTestClient(t, ProviderOpenAI, srv.URL, key, logger)
	c.SetHTTPClient(testServerClient(srv))
	start := time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)
	end := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	res, err := c.FetchUsage(context.Background(), ProviderOpenAI, start, end)
	if err != nil {
		t.Fatalf("fetch: %v", err)
	}
	if gotPath != "/v1/organization/costs" {
		t.Errorf("path = %q", gotPath)
	}
	if gotAuth != "Bearer "+key {
		t.Errorf("Authorization header not sent as expected")
	}
	if gotStart != fmt.Sprintf("%d", start.Unix()) || gotEnd != fmt.Sprintf("%d", end.Unix()) {
		t.Errorf("period query = %s..%s", gotStart, gotEnd)
	}
	if res.Currency != "USD" || res.TotalCostUSD != 15 {
		t.Fatalf("result totals = %+v", res)
	}
	if len(res.Records) != 2 {
		t.Fatalf("records = %+v", res.Records)
	}
	byModel := map[string]UsageRecord{}
	for _, r := range res.Records {
		byModel[r.Model] = r
	}
	if byModel["gpt-4o"].ProviderCost != 12.5 || byModel["gpt-4o-mini"].ProviderCost != 2.5 {
		t.Fatalf("records = %+v", res.Records)
	}
	if strings.Contains(res.Summary, key) {
		t.Fatalf("summary leaked key: %s", res.Summary)
	}
	for _, line := range logger.lines {
		if strings.Contains(line, key) {
			t.Fatalf("logger leaked key: %s", line)
		}
	}
}

func TestAnthropicAdapterParsesOfficialShape(t *testing.T) {
	const key = "SENTINEL_ANTHROPIC_ADMIN_KEY"
	var gotPath, gotKey, gotVersion, gotStart, gotEnd string
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotKey = r.Header.Get("x-api-key")
		gotVersion = r.Header.Get("anthropic-version")
		gotStart = r.URL.Query().Get("starting_at")
		gotEnd = r.URL.Query().Get("ending_at")
		_, _ = w.Write([]byte(`{
			"data":[{
				"starting_at":"2026-09-01T00:00:00Z",
				"ending_at":"2026-10-01T00:00:00Z",
				"results":[
					{"amount":"10.25","currency":"USD","model":"claude-3-5-sonnet","input_tokens":1000,"output_tokens":200}
				]
			}],
			"has_more":false
		}`))
	}))
	defer srv.Close()

	c := newTestClient(t, ProviderAnthropic, srv.URL, key, nil)
	c.SetHTTPClient(testServerClient(srv))
	start := time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)
	end := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	res, err := c.FetchUsage(context.Background(), ProviderAnthropic, start, end)
	if err != nil {
		t.Fatalf("fetch: %v", err)
	}
	if gotPath != "/v1/organizations/cost_report" || gotKey != key || gotVersion != "2023-06-01" {
		t.Fatalf("request path/headers = %q %q %q", gotPath, gotKey, gotVersion)
	}
	if gotStart != start.Format(time.RFC3339) || gotEnd != end.Format(time.RFC3339) {
		t.Fatalf("period query = %s..%s", gotStart, gotEnd)
	}
	if res.TotalCostUSD != 10.25 || len(res.Records) != 1 {
		t.Fatalf("result = %+v", res)
	}
	rec := res.Records[0]
	if rec.Model != "claude-3-5-sonnet" || rec.ProviderTokens != 1200 || rec.ProviderCost != 10.25 {
		t.Fatalf("record = %+v", rec)
	}
}

func TestDeepSeekAdapterParsesGenericLines(t *testing.T) {
	const key = "SENTINEL_DEEPSEEK_KEY"
	var gotPath, gotAuth, gotStartDate, gotEndDate string
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotAuth = r.Header.Get("Authorization")
		gotStartDate = r.URL.Query().Get("start_date")
		gotEndDate = r.URL.Query().Get("end_date")
		_, _ = w.Write([]byte(`{
			"currency":"USD",
			"lines":[
				{"model":"deepseek-chat","requests":5,"tokens":900,"cost_usd":1.2},
				{"model":"deepseek-reasoner","num_model_requests":2,"total_tokens":300,"amount":0.8}
			]
		}`))
	}))
	defer srv.Close()

	c := newTestClient(t, ProviderDeepSeek, srv.URL, key, nil)
	c.SetHTTPClient(testServerClient(srv))
	start := time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)
	end := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	res, err := c.FetchUsage(context.Background(), ProviderDeepSeek, start, end)
	if err != nil {
		t.Fatalf("fetch: %v", err)
	}
	if gotPath != "/v1/billing/usage" || gotAuth != "Bearer "+key {
		t.Fatalf("path/auth = %q", gotPath)
	}
	if gotStartDate != "2026-09-01" || gotEndDate != "2026-09-30" {
		t.Fatalf("date query = %s..%s", gotStartDate, gotEndDate)
	}
	if res.TotalCostUSD != 2.0 || len(res.Records) != 2 {
		t.Fatalf("result = %+v", res)
	}
}

func TestNonUSDCurrencyIsRejected(t *testing.T) {
	cases := []struct {
		name string
		body string
	}{
		{
			name: "openai amount currency",
			body: `{"data":[{"results":[{"amount":{"value":1.2,"currency":"eur"},"model":"gpt-4o"}]}]}`,
		},
		{
			name: "anthropic amount currency",
			body: `{"data":[{"results":[{"amount":"1.2","currency":"GBP","model":"claude"}]}]}`,
		},
		{
			name: "envelope currency",
			body: `{"currency":"JPY","lines":[{"model":"deepseek-chat","cost_usd":1}]}`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_, _ = w.Write([]byte(tc.body))
			}))
			defer srv.Close()
			c := newTestClient(t, ProviderOpenAI, srv.URL, "SENTINEL_KEY", nil)
			c.SetHTTPClient(testServerClient(srv))
			_, err := c.FetchUsage(context.Background(), ProviderOpenAI, time.Now().UTC(), time.Now().UTC().Add(time.Hour))
			if err == nil {
				t.Fatal("expected unsupported currency error")
			}
			var apiErr *APIError
			if !errors.As(err, &apiErr) || apiErr.Kind != ErrorKindCurrency {
				t.Fatalf("error = %v, want APIError currency", err)
			}
			if !strings.Contains(strings.ToLower(apiErr.Error()), "only usd") {
				t.Fatalf("error must explain USD-only: %v", apiErr)
			}
			if strings.Contains(apiErr.Error(), "SENTINEL_KEY") {
				t.Fatalf("error leaked key: %v", apiErr)
			}
		})
	}
}

func TestHTTPErrorClassificationRetriesAndNoSecretLeak(t *testing.T) {
	const key = "SENTINEL_RETRY_KEY"
	var calls int32
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := atomic.AddInt32(&calls, 1)
		switch r.URL.Path {
		case "/v1/organization/costs":
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte("server exploded for " + key))
		default:
			_ = n
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte("bad key " + key))
		}
	}))
	defer srv.Close()

	logger := &reconcileTestLogger{}
	c := newTestClient(t, ProviderOpenAI, srv.URL, key, logger)
	c.SetHTTPClient(testServerClient(srv))
	c.SetMaxRetries(2)

	_, err := c.FetchUsage(context.Background(), ProviderOpenAI, time.Now().UTC(), time.Now().UTC().Add(time.Hour))
	if err == nil {
		t.Fatal("expected 5xx error")
	}
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.Kind != ErrorKindServer || apiErr.StatusCode != 500 || !apiErr.Retryable {
		t.Fatalf("error = %#v", err)
	}
	if got := atomic.LoadInt32(&calls); got != 3 {
		t.Fatalf("5xx attempts = %d, want 3 (1 + 2 retries)", got)
	}
	if strings.Contains(err.Error(), key) || strings.Contains(err.Error(), "server exploded") {
		t.Fatalf("error leaked response body/key: %v", err)
	}
	for _, line := range logger.lines {
		if strings.Contains(line, key) || strings.Contains(line, "Bearer") {
			t.Fatalf("logger leaked credentials: %s", line)
		}
	}

	// 4xx auth error is permanent and not retried.
	c2 := newTestClient(t, ProviderOpenAI, srv.URL, key, nil)
	c2.SetHTTPClient(testServerClient(srv))
	c2.SetMaxRetries(2)
	atomic.StoreInt32(&calls, 0)
	// Use a custom server path returning 401 via base URL path trick: point
	// base URL at a server whose handler checks method? Simpler: new server.
	srv401 := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&calls, 1)
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte("bad key " + key))
	}))
	defer srv401.Close()
	c2 = newTestClient(t, ProviderOpenAI, srv401.URL, key, nil)
	c2.SetHTTPClient(testServerClient(srv401))
	c2.SetMaxRetries(2)
	_, err = c2.FetchUsage(context.Background(), ProviderOpenAI, time.Now().UTC(), time.Now().UTC().Add(time.Hour))
	if !errors.As(err, &apiErr) || apiErr.Kind != ErrorKindAuth || apiErr.Retryable {
		t.Fatalf("auth error = %#v", err)
	}
	if got := atomic.LoadInt32(&calls); got != 1 {
		t.Fatalf("4xx auth attempts = %d, want 1", got)
	}
	if strings.Contains(err.Error(), key) {
		t.Fatalf("auth error leaked key: %v", err)
	}

	// 404 and 400 classify as permanent not_found / invalid_request.
	for _, tc := range []struct {
		status int
		kind   ErrorKind
	}{
		{http.StatusNotFound, ErrorKindNotFound},
		{http.StatusBadRequest, ErrorKindInvalidRequest},
	} {
		var n int32
		ts := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			atomic.AddInt32(&n, 1)
			w.WriteHeader(tc.status)
		}))
		cc := newTestClient(t, ProviderOpenAI, ts.URL, key, nil)
		cc.SetHTTPClient(testServerClient(ts))
		cc.SetMaxRetries(2)
		_, e := cc.FetchUsage(context.Background(), ProviderOpenAI, time.Now().UTC(), time.Now().UTC().Add(time.Hour))
		var ae *APIError
		if !errors.As(e, &ae) || ae.Kind != tc.kind || ae.Retryable || ae.StatusCode != tc.status {
			t.Fatalf("status %d classified as %#v", tc.status, e)
		}
		if atomic.LoadInt32(&n) != 1 {
			t.Fatalf("status %d retried %d times", tc.status, n)
		}
		ts.Close()
	}
}

func TestRetryThenSuccess(t *testing.T) {
	var calls int32
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if atomic.AddInt32(&calls, 1) == 1 {
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		_, _ = w.Write([]byte(`{"currency":"USD","lines":[{"model":"gpt-4o","cost_usd":3.5}]}`))
	}))
	defer srv.Close()
	c := newTestClient(t, ProviderOpenAI, srv.URL, "SENTINEL_KEY", nil)
	c.SetHTTPClient(testServerClient(srv))
	c.SetMaxRetries(2)
	res, err := c.FetchUsage(context.Background(), ProviderOpenAI, time.Now().UTC(), time.Now().UTC().Add(time.Hour))
	if err != nil {
		t.Fatalf("fetch: %v", err)
	}
	if res.TotalCostUSD != 3.5 || atomic.LoadInt32(&calls) != 2 {
		t.Fatalf("result=%+v calls=%d", res, calls)
	}
}

func TestTimeoutAndResponseLimitAndRedirectAndSSRF(t *testing.T) {
	// Timeout
	slow := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(150 * time.Millisecond)
		_, _ = w.Write([]byte(`{}`))
	}))
	defer slow.Close()
	c := newTestClient(t, ProviderOpenAI, slow.URL, "SENTINEL_KEY", nil)
	c.SetHTTPClient(testServerClient(slow))
	c.SetRequestTimeout(20 * time.Millisecond)
	c.SetMaxRetries(0)
	_, err := c.FetchUsage(context.Background(), ProviderOpenAI, time.Now().UTC(), time.Now().UTC().Add(time.Hour))
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.Kind != ErrorKindTimeout {
		t.Fatalf("timeout error = %#v", err)
	}

	// Response too large
	big := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"currency":"USD","lines":[{"model":"gpt-4o","cost_usd":1}],"pad":"` + strings.Repeat("x", 200) + `"}`))
	}))
	defer big.Close()
	c = newTestClient(t, ProviderOpenAI, big.URL, "SENTINEL_KEY", nil)
	c.SetHTTPClient(testServerClient(big))
	c.SetMaxResponseBytes(100)
	_, err = c.FetchUsage(context.Background(), ProviderOpenAI, time.Now().UTC(), time.Now().UTC().Add(time.Hour))
	if !errors.As(err, &apiErr) || apiErr.Kind != ErrorKindResponse || !strings.Contains(apiErr.Error(), "exceeds") {
		t.Fatalf("size error = %#v", err)
	}

	// Redirect refused
	redirect := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "https://example.com/elsewhere", http.StatusFound)
	}))
	defer redirect.Close()
	c = newTestClient(t, ProviderOpenAI, redirect.URL, "SENTINEL_KEY", nil)
	c.SetHTTPClient(testServerClient(redirect))
	_, err = c.FetchUsage(context.Background(), ProviderOpenAI, time.Now().UTC(), time.Now().UTC().Add(time.Hour))
	if !errors.As(err, &apiErr) || apiErr.Kind != ErrorKindRedirect {
		t.Fatalf("redirect error = %#v", err)
	}

	// SSRF: production default client blocks loopback even if base_url is
	// staged to a loopback address (production config validation rejects it
	// earlier; dial-time block is defense in depth).
	ssrfClient := NewClient((&Config{UsageAPI: &UsageAPIConfig{
		Enabled: true,
		OpenAI:  &ProviderConfig{Enabled: true, APIKey: schemas.NewSecretVar("SENTINEL_KEY"), BaseURL: "https://127.0.0.1:443"},
	}}).Normalize(), nil)
	ssrfClient.SetMaxRetries(0)
	_, err = ssrfClient.FetchUsage(context.Background(), ProviderOpenAI, time.Now().UTC(), time.Now().UTC().Add(time.Hour))
	if !errors.As(err, &apiErr) || apiErr.Kind != ErrorKindSSRF {
		t.Fatalf("ssrf error = %#v", err)
	}
}

func TestParseUsageResponseRejectsInvalidJSONAndNegativeCost(t *testing.T) {
	if _, err := parseUsageResponse(ProviderOpenAI, []byte("not json")); err == nil {
		t.Fatal("invalid JSON must error")
	}
	var apiErr *APIError
	_, err := parseUsageResponse(ProviderOpenAI, []byte(`{"currency":"USD","lines":[{"model":"gpt-4o","cost_usd":-2}]}`))
	if !errors.As(err, &apiErr) || apiErr.Kind != ErrorKindResponse {
		t.Fatalf("negative cost error = %#v", err)
	}
	// duplicate model lines aggregate deterministically
	res, err := parseUsageResponse(ProviderOpenAI, []byte(`{"currency":"USD","lines":[{"model":"gpt-4o","requests":2,"tokens":10,"cost_usd":1.5},{"model":"gpt-4o","requests":3,"tokens":20,"cost_usd":2.5}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Records) != 1 || res.Records[0].ProviderCost != 4 || res.Records[0].ProviderRequests != 5 || res.Records[0].ProviderTokens != 30 {
		t.Fatalf("aggregated = %+v", res.Records)
	}
	raw, _ := json.Marshal(res)
	if strings.Contains(string(raw), "SENTINEL") {
		t.Fatal("unexpected sentinel")
	}
}
