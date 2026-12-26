package tables

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"gorm.io/gorm"
)

// AlertScope identifies which dimension an alert rule applies to. It mirrors
// the five governance budget owners plus a "global" catch-all and a "user"
// dimension for member-scoped thresholds. Models are intentionally out of
// scope here; per-model alerting lives on the standard_prices +
// team_pricing_profiles layer (US17 cost projection) and would re-enter via
// budget_usage_amount on the model's owning budget.
const (
	AlertScopeGlobal     = "global"
	AlertScopeTeam       = "team"
	AlertScopeVirtualKey = "virtual_key"
	AlertScopeCustomer   = "customer"
	AlertScopeUser       = "user"
	AlertScopeModel      = "model"
)

// ValidAlertScopes is the canonical scope set accepted by alert rules. Used
// by BeforeSave validation and by the API layer for filter parsing.
var ValidAlertScopes = []string{
	AlertScopeGlobal,
	AlertScopeTeam,
	AlertScopeVirtualKey,
	AlertScopeCustomer,
	AlertScopeUser,
	AlertScopeModel,
}

// AlertMetric enumerates the metric axis the rule evaluates.
// budget_usage_percent / budget_usage_amount run inline on the request hot
// path; spend_rate / error_rate are evaluated by the background alert_metric
// sidekiq job from budget_snapshots and the log store; cache_miss_rate stays
// in the canonical enum for forward compatibility but is rejected at
// create/update time (422) so callers cannot persist a rule that would never
// fire.
const (
	AlertMetricBudgetUsagePercent = "budget_usage_percent"
	AlertMetricBudgetUsageAmount  = "budget_usage_amount"
	AlertMetricSpendRate          = "spend_rate"
	AlertMetricErrorRate          = "error_rate"
	AlertMetricRateLimitRate      = "rate_limit_rate"
	AlertMetricLatencyP95Ms       = "latency_p95_ms"
	AlertMetricCacheMissRate      = "cache_miss_rate"
)

// ValidAlertMetrics is the canonical metric set; metrics without an
// evaluator are still listed so the enum contract is stable, but
// AlertMetricDisabledReason refuses persistence for them.
var ValidAlertMetrics = []string{
	AlertMetricBudgetUsagePercent,
	AlertMetricBudgetUsageAmount,
	AlertMetricSpendRate,
	AlertMetricErrorRate,
	AlertMetricRateLimitRate,
	AlertMetricLatencyP95Ms,
	AlertMetricCacheMissRate,
}

// AlertMetricDisabledReason returns a user-facing reason when the metric has
// no evaluator, or "" when the metric is available. Keep this the single
// source of truth for both the table hook and the HTTP handler so the
// rejection message never drifts between layers.
func AlertMetricDisabledReason(metric string) string {
	normalized := strings.ToLower(strings.TrimSpace(metric))
	switch normalized {
	case AlertMetricCacheMissRate:
		return fmt.Sprintf(
			"alert rule metric %q is not available; supported metrics are %s, %s, %s, %s, %s and %s",
			normalized,
			AlertMetricBudgetUsagePercent,
			AlertMetricBudgetUsageAmount,
			AlertMetricSpendRate,
			AlertMetricErrorRate,
			AlertMetricRateLimitRate,
			AlertMetricLatencyP95Ms,
		)
	default:
		return ""
	}
}

// IsAlertMetricDisabled reports whether the metric is rejected because no
// evaluator exists for it.
func IsAlertMetricDisabled(metric string) bool {
	return AlertMetricDisabledReason(metric) != ""
}

// IsAlertMetricP1Only is kept as an alias for older callers; prefer
// IsAlertMetricDisabled / AlertMetricDisabledReason.
func IsAlertMetricP1Only(metric string) bool {
	return IsAlertMetricDisabled(metric)
}

// AlertErrorRateWindow is the rolling window used by the background
// error_rate / rate_limit_rate / latency_p95_ms evaluators. It is a code
// constant (no config field) so the metrics have a stable, documented
// semantics without expanding the configuration surface.
const AlertErrorRateWindow = 5 * time.Minute

// AlertMetricRollingWindow is the shared rolling window for logstore-backed
// metrics (error_rate, rate_limit_rate, latency_p95_ms).
const AlertMetricRollingWindow = AlertErrorRateWindow

// AlertSeverity is the operator-facing severity snapshot stored on rules and
// copied into each event row at trigger time. Existing rows default to
// warning. Severity never changes evaluation/cooldown/recovery semantics.
const (
	AlertSeverityInfo     = "info"
	AlertSeverityWarning  = "warning"
	AlertSeverityCritical = "critical"
)

// ValidAlertSeverities is the canonical severity enum.
var ValidAlertSeverities = []string{
	AlertSeverityInfo,
	AlertSeverityWarning,
	AlertSeverityCritical,
}

// NormalizeAlertSeverity trims + lowercases raw and defaults blank to
// warning. It returns an error for values outside the canonical enum.
func NormalizeAlertSeverity(raw string) (string, error) {
	v := strings.ToLower(strings.TrimSpace(raw))
	if v == "" {
		return AlertSeverityWarning, nil
	}
	if !containsString(ValidAlertSeverities, v) {
		return "", fmt.Errorf("alert severity %q is not supported; must be info, warning or critical", v)
	}
	return v, nil
}

// AlertComparison is the threshold direction. "lte" is supplied so future
// "spend dropped below floor" style rules have a clean expression; the
// default at the API layer is "gte".
const (
	AlertComparisonGTE = "gte"
	AlertComparisonLTE = "lte"
)

// AlertStatus drives the rule's enabled/disabled toggle. Disabled rules keep
// their event history but skip evaluation.
const (
	AlertStatusEnabled  = "enabled"
	AlertStatusDisabled = "disabled"
)

// AlertChannelType is the channel shape that receives the notification. Only
// webhook is implemented today; slack / smtp stay reserved so the JSON column
// shape remains stable and existing rows keep decoding.
const (
	AlertChannelTypeWebhook = "webhook"
	AlertChannelTypeSlack   = "slack"
	AlertChannelTypeSMTP    = "smtp"
)

// AlertChannel is one delivery destination attached to a rule. webhook_id is
// only meaningful for type=webhook; slack url / smtp fields remain reserved
// so the JSON shape does not change when those channels are added later.
type AlertChannel struct {
	Type      string `json:"type"`
	WebhookID string `json:"webhook_id,omitempty"`
	URL       string `json:"url,omitempty"`
	// SMTP / Slack-specific knobs are reserved (omitempty) so existing rows
	// don't see a JSON shape change when the corresponding channels land.
	Recipients []string               `json:"recipients,omitempty"`
	Options    map[string]interface{} `json:"options,omitempty"`
}

// TableAlertRule defines one reusable alert: a scope + metric + threshold
// + delivery channel list. Cooldown is per (rule_id, scope_type, scope_id):
// when a soft-threshold event fires, subsequent calls in the same cooldown
// window skip the write/webhook enqueue but still let the request through.
//
// Channels are persisted as a JSON blob rather than a join table because the
// set is small (typically 1-3) and the shape varies by channel type.
type TableAlertRule struct {
	ID              string         `gorm:"primaryKey;type:varchar(36)" json:"id"`
	Name            string         `gorm:"type:varchar(255);not null" json:"name"`
	ScopeType       string         `gorm:"type:varchar(32);not null;index:idx_alert_rules_scope" json:"scope_type"`
	ScopeID         string         `gorm:"type:varchar(255);not null;default:'';index:idx_alert_rules_scope" json:"scope_id"`
	Metric          string         `gorm:"type:varchar(64);not null" json:"metric"`
	Threshold       float64        `gorm:"type:decimal(20,6);not null" json:"threshold"`
	Comparison      string         `gorm:"type:varchar(8);not null;default:'gte'" json:"comparison"`
	CooldownMinutes int            `gorm:"not null;default:60" json:"cooldown_minutes"`
	Status          string         `gorm:"type:varchar(16);not null;default:'enabled'" json:"status"`
	Severity        string         `gorm:"type:varchar(20);not null;default:'warning'" json:"severity"`
	CreatedByUserID *string        `gorm:"type:varchar(255)" json:"created_by_user_id,omitempty"`
	ChannelsJSON    string         `gorm:"type:text;not null;default:'[]'" json:"-"`
	Channels        []AlertChannel `gorm:"-" json:"channels"`
	CreatedAt       time.Time      `gorm:"index;not null" json:"created_at"`
	UpdatedAt       time.Time      `gorm:"index;not null" json:"updated_at"`

	// Additive, read-only fields populated by the query layer for the admin
	// list/detail views. They are never persisted: scope_name resolves the
	// scope target's display name, last_event_* mirrors the newest alert event
	// for this rule (including the real delivery summary joined from
	// webhook_deliveries), and cooldown_until is set while the rule is still
	// inside its cooldown window.
	ScopeName                string     `gorm:"-" json:"scope_name,omitempty"`
	LastTriggeredAt          *time.Time `gorm:"-" json:"last_triggered_at,omitempty"`
	LastEventID              string     `gorm:"-" json:"last_event_id,omitempty"`
	LastEventDeliveryStatus  string     `gorm:"-" json:"last_event_delivery_status,omitempty"`
	LastEventDeliverySummary string     `gorm:"-" json:"last_event_delivery_summary,omitempty"`
	LastEventResolvedAt      *time.Time `gorm:"-" json:"last_event_resolved_at,omitempty"`
	CooldownUntil            *time.Time `gorm:"-" json:"cooldown_until,omitempty"`
}

// TableName sets the backing table.
func (TableAlertRule) TableName() string { return "alert_rules" }

// EffectiveSeverity returns the persisted severity, defaulting blank/legacy
// values to warning. It never returns an error so hot-path callers can use it
// safely on rows loaded before validation ran.
func (r *TableAlertRule) EffectiveSeverity() string {
	if r == nil {
		return AlertSeverityWarning
	}
	if v, err := NormalizeAlertSeverity(r.Severity); err == nil {
		return v
	}
	return AlertSeverityWarning
}

// CooldownDuration returns the rule's cooldown window as a time.Duration,
// clamping zero/negative values to one minute so a misconfigured rule
// cannot become a tight firehose.
func (r *TableAlertRule) CooldownDuration() time.Duration {
	mins := r.CooldownMinutes
	if mins <= 0 {
		mins = 60
	}
	return time.Duration(mins) * time.Minute
}

// ShouldFire reports whether the rule's comparison direction agrees with the
// supplied metric value. Centralised so the evaluator's soft-threshold
// branch and the budget-exceeded branch share one definition of "fired".
func (r *TableAlertRule) ShouldFire(value float64) bool {
	if r == nil {
		return false
	}
	switch r.Comparison {
	case AlertComparisonLTE:
		return value <= r.Threshold
	default:
		return value >= r.Threshold
	}
}

// BeforeSave validates scope / metric / status / comparison, enforces the
// disabled-metric block (cache_miss_rate), and serializes Channels into JSON.
// Normalisation matches the existing migration safety rules: trim + lowercase
// is enough; everything stricter lives at the handler layer.
func (r *TableAlertRule) BeforeSave(tx *gorm.DB) error {
	r.Name = strings.TrimSpace(r.Name)
	r.ScopeType = strings.ToLower(strings.TrimSpace(r.ScopeType))
	r.ScopeID = strings.TrimSpace(r.ScopeID)
	r.Metric = strings.ToLower(strings.TrimSpace(r.Metric))
	r.Comparison = strings.ToLower(strings.TrimSpace(r.Comparison))
	r.Status = strings.ToLower(strings.TrimSpace(r.Status))
	if r.Status == "" {
		r.Status = AlertStatusEnabled
	}
	if r.Comparison == "" {
		r.Comparison = AlertComparisonGTE
	}
	if r.Name == "" {
		return errors.New("alert rule name cannot be empty")
	}
	if !containsString(ValidAlertScopes, r.ScopeType) {
		return fmt.Errorf("alert rule scope_type %q is not supported", r.ScopeType)
	}
	if r.ScopeType != AlertScopeGlobal && strings.TrimSpace(r.ScopeID) == "" {
		return fmt.Errorf("alert rule scope_id is required for scope_type=%s", r.ScopeType)
	}
	if r.ScopeType == AlertScopeGlobal {
		r.ScopeID = ""
	}
	if !containsString(ValidAlertMetrics, r.Metric) {
		return fmt.Errorf("alert rule metric %q is not supported", r.Metric)
	}
	if reason := AlertMetricDisabledReason(r.Metric); reason != "" {
		return errors.New(reason)
	}
	switch r.Comparison {
	case AlertComparisonGTE, AlertComparisonLTE:
	default:
		return fmt.Errorf("alert rule comparison %q is not supported", r.Comparison)
	}
	if math.IsNaN(r.Threshold) || math.IsInf(r.Threshold, 0) {
		return errors.New("alert rule threshold must be finite")
	}
	if r.CooldownMinutes < 0 {
		return errors.New("alert rule cooldown_minutes cannot be negative")
	}
	switch r.Status {
	case AlertStatusEnabled, AlertStatusDisabled:
	default:
		return fmt.Errorf("alert rule status %q is not supported", r.Status)
	}
	severity, err := NormalizeAlertSeverity(r.Severity)
	if err != nil {
		return err
	}
	r.Severity = severity
	if r.CreatedByUserID != nil {
		if v := strings.TrimSpace(*r.CreatedByUserID); v == "" {
			r.CreatedByUserID = nil
		} else {
			r.CreatedByUserID = &v
		}
	}
	for _, ch := range r.Channels {
		switch ch.Type {
		case AlertChannelTypeWebhook:
			if strings.TrimSpace(ch.WebhookID) == "" {
				return errors.New("alert channel of type webhook must include webhook_id")
			}
		default:
			return fmt.Errorf("alert channel type %q is not implemented in this release", ch.Type)
		}
	}
	data, err := json.Marshal(r.Channels)
	if err != nil {
		return fmt.Errorf("failed to encode alert channels: %w", err)
	}
	if data == nil {
		data = []byte("[]")
	}
	r.ChannelsJSON = string(data)
	return nil
}

// AfterFind repopulates Channels from the JSON column so callers reading
// the rule through the store see a single struct.
func (r *TableAlertRule) AfterFind(tx *gorm.DB) error {
	if r.ChannelsJSON == "" {
		r.Channels = nil
		return nil
	}
	var channels []AlertChannel
	if err := json.Unmarshal([]byte(r.ChannelsJSON), &channels); err != nil {
		return fmt.Errorf("failed to decode alert channels: %w", err)
	}
	if channels == nil {
		channels = []AlertChannel{}
	}
	r.Channels = channels
	return nil
}

func containsString(values []string, want string) bool {
	for _, v := range values {
		if v == want {
			return true
		}
	}
	return false
}
