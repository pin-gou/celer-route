package extnotify

import (
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"
)

// AlertEventInput is the safe, credential-free snapshot of an alert firing
// passed to the external notification fanout. It never carries request
// payloads, rule messages or credentials.
type AlertEventInput struct {
	EventID       string
	EventType     string
	RuleID        string
	RuleName      string
	ScopeType     string
	ScopeID       string
	Severity      string
	Metric        string
	MetricValue   float64
	Threshold     float64
	TriggeredAt   time.Time
	SilencedUntil *time.Time
}

// IsSilenced reports whether the firing is inside an active event-level
// silence window at now. Silenced firings must not produce external delivery.
func (in AlertEventInput) IsSilenced(now time.Time) bool {
	return in.SilencedUntil != nil && in.SilencedUntil.After(now)
}

// AlertLink returns a fixed internal relative path for the alert event or
// team workspace. It never contains query strings, fragments, tokens or
// session identifiers.
func AlertLink(input AlertEventInput) string {
	if input.ScopeType == "team" && strings.TrimSpace(input.ScopeID) != "" {
		return "/member/teams/" + url.PathEscape(strings.TrimSpace(input.ScopeID))
	}
	if strings.TrimSpace(input.EventID) != "" {
		return "/workspace/alerting/events/" + url.PathEscape(strings.TrimSpace(input.EventID))
	}
	return "/workspace/alerting"
}

var (
	secretAssignmentPattern = regexp.MustCompile(`(?i)\b(password|passwd|pwd|token|secret|api[_-]?key|apikey|authorization|session|cookie|credential|credentials)\b\s*[:=]\s*"?[^\s",;]+"?`)
	secretPrefixPattern     = regexp.MustCompile(`(?i)\b(?:sk-[A-Za-z0-9_\-]{3,}|bf_[A-Za-z0-9_\-]{3,}|vkey_[A-Za-z0-9_\-]{3,}|bearer\s+[A-Za-z0-9._\-]+)`)
	errorURLPattern         = regexp.MustCompile(`https?://[^\s"']+`)
)

// SanitizeUserText neutralizes line breaks/control characters, collapses
// whitespace, truncates on a UTF-8 boundary, and defensively redacts
// secret-looking assignments or prefixes. Use for any user-controlled value
// interpolated into an email header or body or a Slack message.
func SanitizeUserText(raw string, maxLen int) string {
	if maxLen <= 0 {
		maxLen = 200
	}
	var b strings.Builder
	b.Grow(len(raw))
	lastSpace := false
	for _, r := range raw {
		if r < 0x20 || r == 0x7f {
			r = ' '
		}
		if r == ' ' || r == '\t' {
			if lastSpace {
				continue
			}
			lastSpace = true
			b.WriteRune(' ')
			continue
		}
		lastSpace = false
		b.WriteRune(r)
	}
	out := strings.TrimSpace(b.String())
	if secretAssignmentPattern.MatchString(out) || secretPrefixPattern.MatchString(out) {
		return "[redacted]"
	}
	if len(out) > maxLen {
		cut := maxLen
		for cut > 0 && (out[cut]&0xC0) == 0x80 {
			cut--
		}
		out = strings.TrimSpace(out[:cut])
	}
	return out
}

// IsSafeInternalLink accepts only fixed internal relative paths (same policy
// as the in-app notification helper): starts with "/", not "//", no scheme,
// no query/fragment, no control characters, and no credential-looking tokens.
func IsSafeInternalLink(raw string) bool {
	link := strings.TrimSpace(raw)
	if link == "" || len(link) > 500 {
		return false
	}
	if !strings.HasPrefix(link, "/") || strings.HasPrefix(link, "//") {
		return false
	}
	for _, r := range link {
		if r <= 0x20 || r == 0x7f || r == '\\' {
			return false
		}
	}
	lower := strings.ToLower(link)
	for _, bad := range []string{"://", "javascript:", "data:", "vbscript:", "token=", "session=", "password=", "secret="} {
		if strings.Contains(lower, bad) {
			return false
		}
	}
	if strings.ContainsAny(link, "?#") {
		return false
	}
	if _, err := url.ParseRequestURI(link); err != nil {
		return false
	}
	return true
}

func safeLinkOrDefault(input AlertEventInput) string {
	link := AlertLink(input)
	if !IsSafeInternalLink(link) {
		return "/workspace/alerting"
	}
	return link
}

func alertContextLines(input AlertEventInput, teamName string, link string) []string {
	severity := strings.ToLower(strings.TrimSpace(input.Severity))
	if severity == "" {
		severity = "warning"
	}
	eventType := strings.ToLower(strings.TrimSpace(input.EventType))
	if eventType == "" {
		eventType = "alert.triggered"
	}
	metric := strings.ToLower(strings.TrimSpace(input.Metric))
	if metric == "" {
		metric = "unknown"
	}
	ruleName := SanitizeUserText(input.RuleName, 200)
	if ruleName == "" {
		ruleName = "(deleted rule)"
	}
	lines := []string{
		fmt.Sprintf("Event: %s", SanitizeUserText(eventType, 64)),
		fmt.Sprintf("Severity: %s", SanitizeUserText(severity, 32)),
		fmt.Sprintf("Rule: %s", ruleName),
	}
	if teamName != "" {
		lines = append(lines, fmt.Sprintf("Team: %s", SanitizeUserText(teamName, 200)))
	} else if input.ScopeType != "" {
		scope := strings.TrimSpace(input.ScopeType)
		if input.ScopeID != "" {
			scope += "/" + SanitizeUserText(input.ScopeID, 120)
		}
		lines = append(lines, fmt.Sprintf("Scope: %s", SanitizeUserText(scope, 200)))
	}
	lines = append(lines,
		fmt.Sprintf("Metric: %s (value %.2f, threshold %.2f)", SanitizeUserText(metric, 64), input.MetricValue, input.Threshold),
	)
	if !input.TriggeredAt.IsZero() {
		lines = append(lines, fmt.Sprintf("Triggered at: %s", input.TriggeredAt.UTC().Format(time.RFC3339)))
	}
	lines = append(lines, fmt.Sprintf("Details: %s", link))
	return lines
}

// RenderAlertEmail renders a safe plain-text alert email subject and body.
// Subject is single-line (header-injection safe); body only carries fixed
// fields and sanitized user text.
func RenderAlertEmail(input AlertEventInput, teamName string) (subject, body string) {
	severity := strings.ToLower(strings.TrimSpace(input.Severity))
	if severity == "" {
		severity = "warning"
	}
	eventType := strings.ToLower(strings.TrimSpace(input.EventType))
	if eventType == "" {
		eventType = "alert.triggered"
	}
	ruleName := SanitizeUserText(input.RuleName, 160)
	if ruleName == "" {
		ruleName = "(deleted rule)"
	}
	link := safeLinkOrDefault(input)
	subject = SanitizeUserText(fmt.Sprintf("[celer-route] %s alert: %s (%s)", severity, eventType, ruleName), 300)
	bodyLines := []string{
		"A celer-route alert rule fired.",
		"",
	}
	bodyLines = append(bodyLines, alertContextLines(input, teamName, link)...)
	bodyLines = append(bodyLines, "", "Open the alerting center in celer-route for details.")
	body = strings.Join(bodyLines, "\n")
	return subject, body
}

// RenderAlertSlack renders the Slack incoming-webhook text message.
func RenderAlertSlack(input AlertEventInput, teamName string) string {
	severity := strings.ToLower(strings.TrimSpace(input.Severity))
	if severity == "" {
		severity = "warning"
	}
	eventType := strings.ToLower(strings.TrimSpace(input.EventType))
	if eventType == "" {
		eventType = "alert.triggered"
	}
	link := safeLinkOrDefault(input)
	header := SanitizeUserText(fmt.Sprintf("celer-route alert [%s] %s", severity, eventType), 200)
	lines := []string{header}
	lines = append(lines, alertContextLines(input, teamName, link)...)
	return strings.Join(lines, "\n")
}
