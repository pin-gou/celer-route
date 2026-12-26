package extnotify

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
)

const maxSlackResponseBytes = 4 * 1024

type slackPayload struct {
	Text     string `json:"text"`
	Channel  string `json:"channel,omitempty"`
	Username string `json:"username,omitempty"`
}

// SendSlack posts one fixed-format text message to a Slack incoming webhook.
// The webhook URL is treated as a secret: errors never echo it or any URL
// query/token fragment, and redirects are never followed.
func SendSlack(ctx context.Context, cfg *SlackConfig, client *http.Client, text string) error {
	if cfg == nil {
		return &SendError{Message: "slack channel is not configured", Retryable: false}
	}
	if err := cfg.ValidateFields(); err != nil {
		return &SendError{Message: "slack channel configuration is invalid: " + err.Error(), Retryable: false}
	}
	webhookURL := cfg.WebhookURL.GetValue()
	if err := ValidateSlackWebhookURL(webhookURL); err != nil {
		return &SendError{Message: err.Error(), Retryable: false}
	}
	if client == nil {
		client = NewDefaultSlackHTTPClient()
	}
	payload := slackPayload{
		Text:     SanitizeSlackMessage(text),
		Channel:  cfg.Channel,
		Username: cfg.Username,
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return &SendError{Message: "slack payload rendering failed", Retryable: false}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, webhookURL, bytes.NewReader(body))
	if err != nil {
		// Do not include err: it can contain the full URL/token.
		return &SendError{Message: "slack webhook request is invalid", Retryable: false}
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "celer-route-notifications/1.0")
	resp, err := client.Do(req)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
			return &SendError{Message: "slack delivery timed out", Retryable: true}
		}
		if isSSRFBlockedErr(err) {
			return &SendError{Message: "slack webhook blocked by SSRF policy (non-public address)", Retryable: false}
		}
		// Never include the raw error: net/http wraps the URL in *url.Error.
		return &SendError{Message: "slack webhook request failed", Retryable: true}
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxSlackResponseBytes))
	switch {
	case resp.StatusCode >= 200 && resp.StatusCode < 300:
		return nil
	case resp.StatusCode >= 300 && resp.StatusCode < 400:
		return &SendError{Message: "slack webhook redirects are not followed", Retryable: false}
	case resp.StatusCode == http.StatusRequestTimeout || resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500:
		return &SendError{Message: "slack webhook responded with temporary status " + itoa(resp.StatusCode), Retryable: true}
	default:
		return &SendError{Message: "slack webhook responded with status " + itoa(resp.StatusCode), Retryable: false}
	}
}

// SanitizeSlackMessage normalizes a pre-rendered safe message.
func SanitizeSlackMessage(text string) string {
	if len(text) > 3500 {
		text = text[:3500]
	}
	return text
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var digits [20]byte
	i := len(digits)
	for n > 0 {
		i--
		digits[i] = byte('0' + n%10)
		n /= 10
	}
	return string(digits[i:])
}
