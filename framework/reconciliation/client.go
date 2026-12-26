package reconciliation

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/pin-gou/celer-route/core/network"
	"github.com/pin-gou/celer-route/core/schemas"
)

// UsageRecord is one model-level provider usage line.
type UsageRecord struct {
	Model            string
	ProviderRequests int64
	ProviderTokens   int64
	ProviderCost     float64
}

// Result is the normalized provider-side bill for one period. Only USD is
// supported; Currency is always "USD". Summary is a compact, credential-free
// description safe to persist in notes/audit metadata.
type Result struct {
	Provider     string
	Currency     string
	TotalCostUSD float64
	Records      []UsageRecord
	Summary      string
}

// UsageClient is the rich usage API client seam consumed by the
// reconciliation job and handler. It returns normalized per-model USD records
// plus safe metadata and typed classified errors.
type UsageClient interface {
	FetchUsage(ctx context.Context, provider string, periodStart, periodEnd time.Time) (*Result, error)
	SupportsProvider(provider string) bool
	EnabledProviders() []string
}

// ErrorKind classifies a provider usage API failure.
type ErrorKind string

const (
	ErrorKindNotConfigured  ErrorKind = "not_configured"
	ErrorKindAuth           ErrorKind = "auth"
	ErrorKindNotFound       ErrorKind = "not_found"
	ErrorKindInvalidRequest ErrorKind = "invalid_request"
	ErrorKindRateLimit      ErrorKind = "rate_limit"
	ErrorKindServer         ErrorKind = "server"
	ErrorKindTimeout        ErrorKind = "timeout"
	ErrorKindNetwork        ErrorKind = "network"
	ErrorKindSSRF           ErrorKind = "ssrf_blocked"
	ErrorKindRedirect       ErrorKind = "redirect"
	ErrorKindResponse       ErrorKind = "invalid_response"
	ErrorKindCurrency       ErrorKind = "unsupported_currency"
)

// APIError is an already-sanitized provider usage API failure. It never
// carries credential values, full URLs, or raw response bodies.
type APIError struct {
	Provider   string
	Kind       ErrorKind
	StatusCode int
	Retryable  bool
	Message    string
}

func (e *APIError) Error() string {
	if e == nil {
		return "usage API error"
	}
	if e.StatusCode > 0 {
		return e.Message + fmt.Sprintf(" (status %d)", e.StatusCode)
	}
	return e.Message
}

func newAPIError(provider string, kind ErrorKind, status int, retryable bool, format string, args ...any) *APIError {
	return &APIError{
		Provider:   provider,
		Kind:       kind,
		StatusCode: status,
		Retryable:  retryable,
		Message:    fmt.Sprintf("provider %s usage API: %s", provider, fmt.Sprintf(format, args...)),
	}
}

// SanitizeErrorText removes control characters, masks common secret shapes
// and optional explicit secrets, and truncates to a safe bound. Used before
// persisting error summaries in batch notes or audit metadata.
func SanitizeErrorText(raw string, secrets ...string) string {
	msg := strings.TrimSpace(raw)
	for _, secret := range secrets {
		if secret != "" {
			msg = strings.ReplaceAll(msg, secret, "[redacted]")
		}
	}
	msg = maskSensitivePatterns(msg)
	msg = strings.ReplaceAll(msg, "\r", " ")
	msg = strings.ReplaceAll(msg, "\n", " ")
	msg = strings.Join(strings.Fields(msg), " ")
	if len(msg) > 300 {
		msg = msg[:300]
	}
	return msg
}

func maskSensitivePatterns(msg string) string {
	maskFrom := func(marker string, consumeMarker bool) {
		for {
			lower := strings.ToLower(msg)
			idx := strings.Index(lower, marker)
			if idx < 0 {
				return
			}
			tokenStart := idx + len(marker)
			// Skip separator whitespace/colon/=/quotes immediately after the marker.
			for tokenStart < len(msg) && (msg[tokenStart] == ' ' || msg[tokenStart] == '\t' || msg[tokenStart] == ':' || msg[tokenStart] == '=' || msg[tokenStart] == '"') {
				tokenStart++
			}
			end := tokenStart
			for end < len(msg) && msg[end] != ' ' && msg[end] != '\t' && msg[end] != '"' && msg[end] != ',' && msg[end] != ';' && msg[end] != ')' {
				end++
			}
			prefixEnd := idx + len(marker)
			if consumeMarker {
				prefixEnd = idx
			}
			replacement := msg[:prefixEnd] + "[redacted]"
			if end > tokenStart {
				replacement += msg[end:]
			} else if tokenStart > prefixEnd {
				replacement += msg[tokenStart:]
			}
			if replacement == msg {
				return
			}
			msg = replacement
		}
	}
	maskFrom("bearer ", true)
	maskFrom("authorization:", false)
	maskFrom("api_key=", false)
	maskFrom("apikey=", false)
	maskFrom("\"api_key\"", false)
	// Common OpenAI-like key prefixes.
	for {
		idx := strings.Index(msg, "sk-")
		if idx < 0 {
			break
		}
		end := idx + 3
		for end < len(msg) && (isAlphaNum(msg[end]) || msg[end] == '-' || msg[end] == '_') {
			end++
		}
		if end <= idx+3 {
			break
		}
		msg = msg[:idx] + "[redacted]" + msg[end:]
	}
	return msg
}

func isAlphaNum(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9')
}

// Client is the multi-provider usage API client. It is safe for concurrent
// use; configuration is immutable after construction and runtime schedule
// status is guarded by a mutex.
type Client struct {
	cfg              *Config
	logger           schemas.Logger
	httpClient       *http.Client
	timeout          time.Duration
	maxRetries       int
	retryBackoff     time.Duration
	maxResponseBytes int64
	now              func() time.Time

	adapters map[string]*providerAdapter

	runtimeMu    sync.RWMutex
	lastSchedule *ScheduleRunSummary
}

// NewClient builds a client from the config.json `reconciliation` section.
// cfg may be nil (all disabled). It does not perform network I/O.
func NewClient(cfg *Config, logger schemas.Logger) *Client {
	normalized := cfg.Normalize()
	c := &Client{
		cfg:              normalized,
		logger:           logger,
		httpClient:       NewDefaultHTTPClient(),
		timeout:          DefaultHTTPTimeout,
		maxRetries:       DefaultMaxRetries,
		retryBackoff:     200 * time.Millisecond,
		maxResponseBytes: MaxResponseBytes,
		now:              func() time.Time { return time.Now().UTC() },
		adapters:         make(map[string]*providerAdapter),
	}
	c.adapters[ProviderOpenAI] = newAdapter(ProviderOpenAI)
	c.adapters[ProviderAnthropic] = newAdapter(ProviderAnthropic)
	c.adapters[ProviderDeepSeek] = newAdapter(ProviderDeepSeek)
	return c
}

// NewDefaultHTTPClient builds the production HTTP client: strict SSRF dialer
// (loopback/private/CGNAT/link-local/metadata blocked), TLS >= 1.2 with
// certificate verification, no proxy env inheritance and redirects refused.
func NewDefaultHTTPClient() *http.Client {
	return &http.Client{
		Transport: &http.Transport{
			Proxy:           nil,
			DialContext:     network.SSRFSafeDialContext(0),
			TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12},
			MaxIdleConns:    4,
			IdleConnTimeout: 30 * time.Second,
		},
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

// SetHTTPClient overrides the HTTP client. Production leaves the strict
// default; tests inject httptest's client to reach loopback mock servers.
func (c *Client) SetHTTPClient(client *http.Client) {
	if c != nil && client != nil {
		c.httpClient = client
	}
}

// SetRequestTimeout overrides the per-attempt timeout (tests).
func (c *Client) SetRequestTimeout(d time.Duration) {
	if c != nil && d > 0 {
		c.timeout = d
	}
}

// SetMaxRetries overrides the retry budget (tests).
func (c *Client) SetMaxRetries(n int) {
	if c != nil && n >= 0 {
		c.maxRetries = n
	}
}

// SetRetryBackoff overrides the retry backoff (tests).
func (c *Client) SetRetryBackoff(d time.Duration) {
	if c != nil && d >= 0 {
		c.retryBackoff = d
	}
}

// SetMaxResponseBytes overrides the response body cap (tests).
func (c *Client) SetMaxResponseBytes(n int64) {
	if c != nil && n > 0 {
		c.maxResponseBytes = n
	}
}

// SetNow overrides the clock (tests).
func (c *Client) SetNow(fn func() time.Time) {
	if c != nil && fn != nil {
		c.now = fn
	}
}

// Config returns the normalized config.
func (c *Client) Config() *Config {
	if c == nil {
		return (&Config{}).Normalize()
	}
	return c.cfg
}

func (c *Client) providerStatus(provider string) ProviderStatus {
	p := ProviderStatus{Provider: provider, Status: "disabled"}
	if c == nil || c.cfg == nil {
		return p
	}
	global := c.cfg.UsageAPIEnabled()
	pc := c.cfg.UsageAPI.ProviderConfigFor(provider)
	if pc == nil {
		if global {
			p.Status = "not_configured"
			p.Detail = "provider credentials are not configured"
		}
		return p
	}
	p.CredentialSource = CredentialSource(pc.APIKey)
	p.CustomBaseURL = strings.TrimSpace(pc.BaseURL) != ""
	if !global || !pc.Enabled {
		return p
	}
	p.Enabled = true
	key := ""
	if pc.APIKey != nil {
		key = strings.TrimSpace(pc.APIKey.GetValue())
	}
	if key == "" || strings.ContainsAny(key, "\r\n") {
		p.Status = "not_configured"
		p.Detail = "api_key is required when enabled (and any env/vault reference must resolve)"
		return p
	}
	p.Status = "enabled"
	p.Configured = true
	return p
}

// Status returns the credential-free client status, including schedule config
// and the latest in-memory schedule run metadata.
func (c *Client) Status() Status {
	cfg := c.Config()
	providers := make([]ProviderStatus, 0, 3)
	enabled := make([]string, 0, 3)
	for _, name := range SupportedProviders() {
		st := c.providerStatus(name)
		providers = append(providers, st)
		if st.Status == "enabled" && st.Configured {
			enabled = append(enabled, name)
		}
	}
	sched := cfg.Schedule
	schedule := ScheduleStatus{
		Enabled:         sched != nil && sched.Enabled,
		Period:          SchedulePeriodPreviousMonth,
		IntervalSeconds: int(cfg.ScheduleInterval().Seconds()),
		DefaultDisabled: true,
	}
	if sched != nil && strings.TrimSpace(sched.Period) != "" {
		schedule.Period = sched.Period
	}
	c.runtimeMu.RLock()
	if c.lastSchedule != nil {
		cp := *c.lastSchedule
		cp.Results = append([]ScheduleProviderResult(nil), c.lastSchedule.Results...)
		schedule.LastRun = &cp
	}
	c.runtimeMu.RUnlock()
	return Status{
		GlobalEnabled:    cfg.UsageAPIEnabled(),
		DefaultDisabled:  true,
		ConfigSource:     "config.json",
		ConfigEditable:   false,
		Currency:         "USD",
		Providers:        providers,
		EnabledProviders: enabled,
		Schedule:         schedule,
	}
}

// SupportsProvider reports whether the provider has a usable usage API client
// (global + provider enabled and credential resolved).
func (c *Client) SupportsProvider(provider string) bool {
	if c == nil {
		return false
	}
	st := c.providerStatus(provider)
	return st.Status == "enabled" && st.Configured
}

// EnabledProviders returns usable providers in stable order.
func (c *Client) EnabledProviders() []string {
	st := c.Status()
	out := append([]string(nil), st.EnabledProviders...)
	sort.Strings(out)
	return out
}

// HasEnabledProviders reports whether any provider usage API is configured.
func (c *Client) HasEnabledProviders() bool {
	return len(c.EnabledProviders()) > 0
}

// RecordScheduleRun stores the latest schedule run summary (safe metadata).
func (c *Client) RecordScheduleRun(summary ScheduleRunSummary) {
	if c == nil {
		return
	}
	cp := summary
	cp.Results = append([]ScheduleProviderResult(nil), summary.Results...)
	c.runtimeMu.Lock()
	c.lastSchedule = &cp
	c.runtimeMu.Unlock()
}

// FetchUsage pulls one provider's bill for [periodStart, periodEnd) in UTC.
func (c *Client) FetchUsage(ctx context.Context, provider string, periodStart, periodEnd time.Time) (*Result, error) {
	provider = strings.ToLower(strings.TrimSpace(provider))
	if c == nil {
		return nil, &APIError{Provider: provider, Kind: ErrorKindNotConfigured, Message: "provider usage API is not configured"}
	}
	adapter, ok := c.adapters[provider]
	if !ok || !c.SupportsProvider(provider) {
		return nil, newAPIError(provider, ErrorKindNotConfigured, 0, false, "usage API is not configured")
	}
	if !periodStart.Before(periodEnd) {
		return nil, newAPIError(provider, ErrorKindInvalidRequest, 0, false, "period_start must be before period_end")
	}
	pc := c.cfg.UsageAPI.ProviderConfigFor(provider)
	apiKey := ""
	if pc != nil && pc.APIKey != nil {
		apiKey = pc.APIKey.GetValue()
	}
	baseURL := adapter.defaultBaseURL
	if pc != nil && strings.TrimSpace(pc.BaseURL) != "" {
		baseURL = strings.TrimRight(strings.TrimSpace(pc.BaseURL), "/")
	}

	attempts := c.maxRetries + 1
	if attempts < 1 {
		attempts = 1
	}
	var lastErr *APIError
	for attempt := 0; attempt < attempts; attempt++ {
		if err := ctx.Err(); err != nil {
			return nil, newAPIError(provider, ErrorKindNetwork, 0, false, "request canceled")
		}
		body, apiErr := c.fetchOnce(ctx, adapter, provider, baseURL, apiKey, periodStart.UTC(), periodEnd.UTC())
		if apiErr == nil {
			result, parseErr := parseUsageResponse(provider, body)
			if parseErr != nil {
				return nil, parseErr
			}
			return result, nil
		}
		lastErr = apiErr
		if !apiErr.Retryable || attempt == attempts-1 {
			break
		}
		if c.logger != nil {
			// Safe metadata only: never log credentials, URLs or bodies.
			c.logger.Warn("reconciliation usage API attempt %d/%d failed for provider %s (%s); retrying", attempt+1, attempts, provider, apiErr.Kind)
		}
		if c.retryBackoff > 0 {
			timer := time.NewTimer(c.retryBackoff * time.Duration(1<<attempt))
			select {
			case <-ctx.Done():
				timer.Stop()
				return nil, newAPIError(provider, ErrorKindNetwork, 0, false, "request canceled")
			case <-timer.C:
			}
		}
	}
	if lastErr == nil {
		lastErr = newAPIError(provider, ErrorKindNetwork, 0, false, "request failed")
	}
	return nil, lastErr
}

func (c *Client) fetchOnce(
	ctx context.Context,
	adapter *providerAdapter,
	provider, baseURL, apiKey string,
	start, end time.Time,
) ([]byte, *APIError) {
	reqCtx := ctx
	var cancel context.CancelFunc
	if c.timeout > 0 {
		reqCtx, cancel = context.WithTimeout(ctx, c.timeout)
		defer cancel()
	}
	target := strings.TrimRight(baseURL, "/") + adapter.path
	if q := adapter.buildQuery(start, end); q != "" {
		target += "?" + q
	}
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, target, nil)
	if err != nil {
		// Never include err: it can contain the URL.
		return nil, newAPIError(provider, ErrorKindInvalidRequest, 0, false, "invalid request URL")
	}
	adapter.applyAuth(req, apiKey)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "celer-route-reconciliation/1.0")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		if errors.Is(err, network.ErrNonPublicAddress) {
			return nil, newAPIError(provider, ErrorKindSSRF, 0, false, "blocked by SSRF policy (non-public address)")
		}
		if errors.Is(reqCtx.Err(), context.DeadlineExceeded) || errors.Is(err, context.DeadlineExceeded) {
			return nil, newAPIError(provider, ErrorKindTimeout, 0, true, "request timed out")
		}
		if errors.Is(reqCtx.Err(), context.Canceled) || errors.Is(ctx.Err(), context.Canceled) {
			return nil, newAPIError(provider, ErrorKindNetwork, 0, false, "request canceled")
		}
		var netErr net.Error
		if errors.As(err, &netErr) && netErr.Timeout() {
			return nil, newAPIError(provider, ErrorKindTimeout, 0, true, "request timed out")
		}
		// Never include the raw error: net/http wraps the URL in *url.Error.
		return nil, newAPIError(provider, ErrorKindNetwork, 0, true, "request failed")
	}
	defer resp.Body.Close()

	switch {
	case resp.StatusCode >= 200 && resp.StatusCode < 300:
		// Continue and read the bounded body below.
	case resp.StatusCode >= 300 && resp.StatusCode < 400:
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, c.maxResponseBytes))
		return nil, newAPIError(provider, ErrorKindRedirect, resp.StatusCode, false, "redirects are not followed")
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, c.maxResponseBytes))
		return nil, newAPIError(provider, ErrorKindAuth, resp.StatusCode, false, "authentication or authorization failed")
	case resp.StatusCode == http.StatusNotFound:
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, c.maxResponseBytes))
		return nil, newAPIError(provider, ErrorKindNotFound, resp.StatusCode, false, "endpoint or organization not found")
	case resp.StatusCode == http.StatusRequestTimeout:
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, c.maxResponseBytes))
		return nil, newAPIError(provider, ErrorKindTimeout, resp.StatusCode, true, "request timed out")
	case resp.StatusCode == http.StatusTooManyRequests:
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, c.maxResponseBytes))
		return nil, newAPIError(provider, ErrorKindRateLimit, resp.StatusCode, true, "rate limited")
	case resp.StatusCode >= 500:
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, c.maxResponseBytes))
		return nil, newAPIError(provider, ErrorKindServer, resp.StatusCode, true, "server error")
	default:
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, c.maxResponseBytes))
		return nil, newAPIError(provider, ErrorKindInvalidRequest, resp.StatusCode, false, "request rejected")
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, c.maxResponseBytes+1))
	if err != nil {
		if errors.Is(reqCtx.Err(), context.DeadlineExceeded) {
			return nil, newAPIError(provider, ErrorKindTimeout, 0, true, "request timed out")
		}
		return nil, newAPIError(provider, ErrorKindNetwork, 0, true, "failed to read response")
	}
	if int64(len(body)) > c.maxResponseBytes {
		return nil, newAPIError(provider, ErrorKindResponse, 0, false, "response exceeds the %d byte limit", c.maxResponseBytes)
	}
	return body, nil
}

// providerAdapter encapsulates one provider's endpoint shape and auth header.
type providerAdapter struct {
	defaultBaseURL string
	path           string
	applyAuth      func(req *http.Request, apiKey string)
	buildQuery     func(start, end time.Time) string
}

func newAdapter(provider string) *providerAdapter {
	switch provider {
	case ProviderOpenAI:
		return &providerAdapter{
			defaultBaseURL: "https://api.openai.com",
			path:           "/v1/organization/costs",
			applyAuth: func(req *http.Request, apiKey string) {
				req.Header.Set("Authorization", "Bearer "+apiKey)
			},
			buildQuery: func(start, end time.Time) string {
				return fmt.Sprintf("start_time=%d&end_time=%d&bucket_width=1d&limit=31",
					start.UTC().Unix(), end.UTC().Unix())
			},
		}
	case ProviderAnthropic:
		return &providerAdapter{
			defaultBaseURL: "https://api.anthropic.com",
			path:           "/v1/organizations/cost_report",
			applyAuth: func(req *http.Request, apiKey string) {
				req.Header.Set("x-api-key", apiKey)
				req.Header.Set("anthropic-version", "2023-06-01")
			},
			buildQuery: func(start, end time.Time) string {
				return "starting_at=" + start.UTC().Format(time.RFC3339) +
					"&ending_at=" + end.UTC().Format(time.RFC3339) +
					"&bucket_width=1d"
			},
		}
	case ProviderDeepSeek:
		return &providerAdapter{
			defaultBaseURL: "https://api.deepseek.com",
			path:           "/v1/billing/usage",
			applyAuth: func(req *http.Request, apiKey string) {
				req.Header.Set("Authorization", "Bearer "+apiKey)
			},
			buildQuery: func(start, end time.Time) string {
				// end is exclusive; DeepSeek's date range is inclusive, so
				// step back to the last second of the requested window.
				last := end.Add(-time.Second)
				return "start_date=" + start.UTC().Format("2006-01-02") +
					"&end_date=" + last.UTC().Format("2006-01-02")
			},
		}
	}
	return nil
}

// --- Response parsing -----------------------------------------------------

type usageEnvelope struct {
	Currency     string            `json:"currency"`
	CurrencyCode string            `json:"currency_code"`
	Lines        []usageEntryJSON  `json:"lines"`
	Results      []usageEntryJSON  `json:"results"`
	Data         []usageBucketJSON `json:"data"`
	TotalCostUSD *float64          `json:"total_cost_usd"`
}

type usageBucketJSON struct {
	Currency string           `json:"currency"`
	Model    string           `json:"model"`
	Results  []usageEntryJSON `json:"results"`
}

type usageEntryJSON struct {
	Model            string          `json:"model"`
	LineItem         json.RawMessage `json:"line_item"`
	Currency         string          `json:"currency"`
	Amount           json.RawMessage `json:"amount"`
	Cost             json.RawMessage `json:"cost"`
	CostUSD          *float64        `json:"cost_usd"`
	Value            *float64        `json:"value"`
	Requests         *int64          `json:"requests"`
	NumModelRequests *int64          `json:"num_model_requests"`
	ProviderRequests *int64          `json:"provider_requests"`
	Tokens           *int64          `json:"tokens"`
	TotalTokens      *int64          `json:"total_tokens"`
	InputTokens      *int64          `json:"input_tokens"`
	OutputTokens     *int64          `json:"output_tokens"`
}

func parseUsageResponse(provider string, body []byte) (*Result, error) {
	var env usageEnvelope
	if err := json.Unmarshal(body, &env); err != nil {
		return nil, newAPIError(provider, ErrorKindResponse, 0, false, "returned an invalid JSON response")
	}
	envCurrency := strings.TrimSpace(env.Currency)
	if envCurrency == "" {
		envCurrency = strings.TrimSpace(env.CurrencyCode)
	}
	if envCurrency != "" {
		if _, err := normalizeCurrency(provider, envCurrency); err != nil {
			return nil, err
		}
	}

	rawByModel := make(map[string]UsageRecord)
	var order []string
	add := func(rec UsageRecord) {
		if rec.Model == "" {
			rec.Model = "*"
		}
		if existing, ok := rawByModel[rec.Model]; ok {
			existing.ProviderRequests += rec.ProviderRequests
			existing.ProviderTokens += rec.ProviderTokens
			existing.ProviderCost += rec.ProviderCost
			rawByModel[rec.Model] = existing
			return
		}
		rawByModel[rec.Model] = rec
		order = append(order, rec.Model)
	}

	parseEntry := func(entry usageEntryJSON, fallbackCurrency, fallbackModel string) error {
		currency := strings.TrimSpace(entry.Currency)
		if currency == "" {
			currency = fallbackCurrency
		}
		if _, err := normalizeCurrency(provider, currency); err != nil {
			return err
		}
		cost, amountCurrency, present, err := extractCost(entry)
		if err != nil {
			return newAPIError(provider, ErrorKindResponse, 0, false, "returned an invalid cost amount")
		}
		if annErr := validateAmountCurrency(provider, amountCurrency); annErr != nil {
			return annErr
		}
		if !present {
			cost = 0
		}
		if math.IsNaN(cost) || math.IsInf(cost, 0) || cost < 0 {
			return newAPIError(provider, ErrorKindResponse, 0, false, "returned a negative or non-finite cost amount")
		}
		model := strings.TrimSpace(entry.Model)
		if model == "" {
			model = extractLineItemModel(entry.LineItem)
		}
		if model == "" {
			model = strings.TrimSpace(fallbackModel)
		}
		requests := int64(0)
		switch {
		case entry.NumModelRequests != nil:
			requests = *entry.NumModelRequests
		case entry.Requests != nil:
			requests = *entry.Requests
		case entry.ProviderRequests != nil:
			requests = *entry.ProviderRequests
		}
		tokens := int64(0)
		switch {
		case entry.TotalTokens != nil:
			tokens = *entry.TotalTokens
		case entry.Tokens != nil:
			tokens = *entry.Tokens
		default:
			if entry.InputTokens != nil {
				tokens += *entry.InputTokens
			}
			if entry.OutputTokens != nil {
				tokens += *entry.OutputTokens
			}
		}
		if requests < 0 || tokens < 0 {
			return newAPIError(provider, ErrorKindResponse, 0, false, "returned negative request or token counts")
		}
		add(UsageRecord{
			Model:            model,
			ProviderRequests: requests,
			ProviderTokens:   tokens,
			ProviderCost:     cost,
		})
		return nil
	}

	for _, entry := range env.Lines {
		if err := parseEntry(entry, envCurrency, ""); err != nil {
			return nil, err
		}
	}
	for _, entry := range env.Results {
		if err := parseEntry(entry, envCurrency, ""); err != nil {
			return nil, err
		}
	}
	for _, bucket := range env.Data {
		bucketCurrency := strings.TrimSpace(bucket.Currency)
		if bucketCurrency == "" {
			bucketCurrency = envCurrency
		}
		if bucketCurrency != "" {
			if _, err := normalizeCurrency(provider, bucketCurrency); err != nil {
				return nil, err
			}
		}
		for _, entry := range bucket.Results {
			if err := parseEntry(entry, bucketCurrency, bucket.Model); err != nil {
				return nil, err
			}
		}
	}

	if len(order) == 0 && env.TotalCostUSD != nil {
		total := *env.TotalCostUSD
		if math.IsNaN(total) || math.IsInf(total, 0) || total < 0 {
			return nil, newAPIError(provider, ErrorKindResponse, 0, false, "returned a negative or non-finite total")
		}
		add(UsageRecord{Model: "*", ProviderCost: total})
	}

	records := make([]UsageRecord, 0, len(order))
	var total float64
	for _, model := range order {
		rec := rawByModel[model]
		records = append(records, rec)
		total += rec.ProviderCost
	}
	if math.IsNaN(total) || math.IsInf(total, 0) {
		return nil, newAPIError(provider, ErrorKindResponse, 0, false, "returned a non-finite total")
	}
	return &Result{
		Provider:     provider,
		Currency:     "USD",
		TotalCostUSD: total,
		Records:      records,
		Summary: fmt.Sprintf("provider=%s currency=USD records=%d total_usd=%.6f",
			provider, len(records), total),
	}, nil
}

func normalizeCurrency(provider, raw string) (string, error) {
	c := strings.ToUpper(strings.TrimSpace(raw))
	if c == "" || c == "USD" {
		return "USD", nil
	}
	return "", newAPIError(provider, ErrorKindCurrency, 0, false, "unsupported currency %q; only USD is supported", c)
}

func extractLineItemModel(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		return strings.TrimSpace(s)
	}
	var obj struct {
		Model string `json:"model"`
		Name  string `json:"name"`
	}
	if err := json.Unmarshal(raw, &obj); err == nil {
		if strings.TrimSpace(obj.Model) != "" {
			return strings.TrimSpace(obj.Model)
		}
		return strings.TrimSpace(obj.Name)
	}
	return ""
}

func validateAmountCurrency(provider, currency string) error {
	if strings.TrimSpace(currency) == "" {
		return nil
	}
	_, err := normalizeCurrency(provider, currency)
	return err
}

func extractCost(entry usageEntryJSON) (float64, string, bool, error) {
	if entry.CostUSD != nil {
		return *entry.CostUSD, entry.Currency, true, nil
	}
	for _, raw := range []json.RawMessage{entry.Amount, entry.Cost} {
		if len(raw) == 0 || strings.TrimSpace(string(raw)) == "null" {
			continue
		}
		value, currency, present, err := parseAmountRaw(raw)
		if err != nil {
			return 0, "", false, err
		}
		if present {
			return value, currency, true, nil
		}
	}
	if entry.Value != nil {
		return *entry.Value, entry.Currency, true, nil
	}
	return 0, "", false, nil
}

func parseAmountRaw(raw json.RawMessage) (float64, string, bool, error) {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return 0, "", false, nil
	}
	// Number
	var num float64
	if err := json.Unmarshal(raw, &num); err == nil {
		return num, "", true, nil
	}
	// String (may include $ or comma separators)
	var str string
	if err := json.Unmarshal(raw, &str); err == nil {
		s := strings.TrimSpace(str)
		s = strings.TrimPrefix(s, "$")
		s = strings.ReplaceAll(s, ",", "")
		if s == "" {
			return 0, "", false, nil
		}
		v, err := strconv.ParseFloat(s, 64)
		if err != nil {
			return 0, "", false, err
		}
		return v, "", true, nil
	}
	// Object {value|amount|usd, currency}
	var obj struct {
		Value    json.RawMessage `json:"value"`
		Amount   json.RawMessage `json:"amount"`
		USD      json.RawMessage `json:"usd"`
		Currency string          `json:"currency"`
	}
	if err := json.Unmarshal(raw, &obj); err != nil {
		return 0, "", false, err
	}
	for _, candidate := range []json.RawMessage{obj.Value, obj.Amount, obj.USD} {
		if len(candidate) == 0 || strings.TrimSpace(string(candidate)) == "null" {
			continue
		}
		v, _, present, err := parseAmountRaw(candidate)
		if err != nil {
			return 0, "", false, err
		}
		if present {
			return v, strings.TrimSpace(obj.Currency), true, nil
		}
	}
	return 0, strings.TrimSpace(obj.Currency), false, nil
}
