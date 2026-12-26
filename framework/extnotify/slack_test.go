package extnotify

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/pin-gou/celer-route/core/network"
	"github.com/pin-gou/celer-route/core/schemas"
)

type staticRoundTripper struct {
	status int
	err    error
	body   string
	mu     *[]*http.Request
}

func (rt *staticRoundTripper) RoundTrip(r *http.Request) (*http.Response, error) {
	if rt.mu != nil {
		*rt.mu = append(*rt.mu, r)
	}
	if rt.err != nil {
		return nil, rt.err
	}
	status := rt.status
	if status == 0 {
		status = 200
	}
	return &http.Response{
		StatusCode: status,
		Body:       io.NopCloser(strings.NewReader(rt.body)),
		Header:     make(http.Header),
		Request:    r,
	}, nil
}

func slackConfigForTest() *SlackConfig {
	return &SlackConfig{
		Enabled:    true,
		WebhookURL: schemas.NewSecretVar("https://hooks.slack.com/services/T000/B000/SENTINEL_SLACK_TOKEN"),
		Channel:    "#alerts",
		Username:   "celer-route",
	}
}

func TestSendSlackEncodesSafePayloadAndNeverLeaksURLTokenInErrors(t *testing.T) {
	var reqs []*http.Request
	client := &http.Client{Transport: &staticRoundTripper{status: 200, mu: &reqs}}
	ctx := context.Background()
	cfg := slackConfigForTest()
	if err := SendSlack(ctx, cfg, client, "hello alert"); err != nil {
		t.Fatalf("Slack success failed: %v", err)
	}
	if len(reqs) != 1 {
		t.Fatalf("expected 1 request, got %d", len(reqs))
	}
	var payload slackPayload
	if err := json.NewDecoder(reqs[0].Body).Decode(&payload); err != nil {
		t.Fatalf("decode payload: %v", err)
	}
	if payload.Text != "hello alert" || payload.Channel != "#alerts" || payload.Username != "celer-route" {
		t.Fatalf("unexpected payload: %+v", payload)
	}

	// Retryable statuses with sanitized messages.
	for _, status := range []int{429, 500, 503} {
		client := &http.Client{Transport: &staticRoundTripper{status: status, body: "SENTINEL_SLACK_TOKEN"}}
		err := SendSlack(ctx, cfg, client, "hello")
		var se *SendError
		if !errors.As(err, &se) || !se.Retryable {
			t.Fatalf("status %d should be retryable: %v", status, err)
		}
		assertNoSlackLeak(t, se.Message)
	}
	// Permanent statuses (4xx except 408/429, 3xx).
	for _, status := range []int{400, 403, 404, 302} {
		client := &http.Client{Transport: &staticRoundTripper{status: status}}
		err := SendSlack(ctx, cfg, client, "hello")
		var se *SendError
		if !errors.As(err, &se) || se.Retryable {
			t.Fatalf("status %d should be permanent: %v", status, err)
		}
		assertNoSlackLeak(t, se.Message)
	}
	// Transport error wrapping the full URL must still be sanitized.
	client = &http.Client{Transport: &staticRoundTripper{err: fmt.Errorf("Post %q: boom", cfg.WebhookURL.GetValue())}}
	err := SendSlack(ctx, cfg, client, "hello")
	var se *SendError
	if !errors.As(err, &se) || !se.Retryable {
		t.Fatalf("transport error should be retryable SendError: %v", err)
	}
	assertNoSlackLeak(t, se.Message)
	// SSRF policy refusal is permanent and sanitized.
	client = &http.Client{Transport: &staticRoundTripper{err: fmt.Errorf("wrap: %w", network.ErrNonPublicAddress)}}
	err = SendSlack(ctx, cfg, client, "hello")
	if !errors.As(err, &se) || se.Retryable || !strings.Contains(se.Message, "SSRF") {
		t.Fatalf("SSRF error should be permanent with SSRF message: %v", err)
	}
}

func assertNoSlackLeak(t *testing.T, msg string) {
	t.Helper()
	lower := strings.ToLower(msg)
	for _, bad := range []string{"sentinel_slack_token", "hooks.slack.com", "services/t000"} {
		if strings.Contains(lower, bad) {
			t.Fatalf("slack error leaked %q: %q", bad, msg)
		}
	}
}

func TestSlackSSRFValidationAndDefaultDialerBlocksNonPublic(t *testing.T) {
	// config-time URL validation rejects non-public / non-https targets.
	for _, raw := range []string{
		"http://hooks.slack.com/services/T/B/X",
		"https://127.0.0.1/services/T/B/X",
		"https://10.1.2.3/services/T/B/X",
		"https://100.64.0.1/services/T/B/X",
		"https://169.254.169.254/latest/meta-data",
		"https://[fe80::1]/services/T/B/X",
		"https://localhost/services/T/B/X",
	} {
		if err := ValidateSlackWebhookURL(raw); err == nil {
			t.Fatalf("URL %q must be rejected", raw)
		}
	}
	// Dial-time gate blocks literal loopback/metadata without any real network I/O.
	client := NewDefaultSlackHTTPClient()
	client.Timeout = 2 * time.Second
	for _, target := range []string{
		"https://127.0.0.1:1/services/T/B/X",
		"https://169.254.169.254/latest/meta-data",
		"https://10.0.0.1/services/T/B/X",
	} {
		req, err := http.NewRequestWithContext(context.Background(), http.MethodPost, target, strings.NewReader(`{}`))
		if err != nil {
			t.Fatal(err)
		}
		resp, err := client.Do(req)
		if resp != nil {
			resp.Body.Close()
		}
		if err == nil {
			t.Fatalf("default Slack client must block %s", target)
		}
		if !errors.Is(err, network.ErrNonPublicAddress) {
			t.Fatalf("expected ErrNonPublicAddress for %s, got %v", target, err)
		}
	}
}
