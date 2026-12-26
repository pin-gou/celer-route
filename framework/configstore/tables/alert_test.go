package tables

import (
	"strings"
	"testing"
)

// TestTableAlertRuleBeforeSaveNormalises covers the table-level
// normalisation: scope_type / metric / comparison / status are
// lowercased and trimmed so the column index matches case-insensitive
// queries without surprising the admin UI.
func TestTableAlertRuleBeforeSaveNormalises(t *testing.T) {
	rule := &TableAlertRule{
		Name:            "  后端组预算 80%  ",
		ScopeType:       " Team ",
		ScopeID:         " t_xxx ",
		Metric:          " Budget_Usage_Percent ",
		Comparison:      " GTE ",
		Status:          " ENABLED ",
		CooldownMinutes: 60,
		Threshold:       80,
		Channels: []AlertChannel{
			{Type: AlertChannelTypeWebhook, WebhookID: "wh_1"},
		},
	}
	if err := rule.BeforeSave(nil); err != nil {
		t.Fatalf("BeforeSave failed: %v", err)
	}
	if rule.ScopeType != "team" {
		t.Fatalf("scope_type not lowercased: %q", rule.ScopeType)
	}
	if rule.Metric != "budget_usage_percent" {
		t.Fatalf("metric not lowercased: %q", rule.Metric)
	}
	if rule.Comparison != "gte" {
		t.Fatalf("comparison not lowercased: %q", rule.Comparison)
	}
	if rule.Status != "enabled" {
		t.Fatalf("status not lowercased: %q", rule.Status)
	}
	if rule.ScopeID != "t_xxx" {
		t.Fatalf("scope_id not trimmed: %q", rule.ScopeID)
	}
	if rule.ChannelsJSON == "" {
		t.Fatalf("channels_json empty after BeforeSave")
	}
}

// TestTableAlertRuleRejectsUnavailableMetrics locks in the save-time block
// for the metric that still has no evaluator (cache_miss_rate). The error
// must be user-facing and must not leak internal phase codes.
func TestTableAlertRuleRejectsUnavailableMetrics(t *testing.T) {
	rule := &TableAlertRule{
		Name:            "unavailable",
		ScopeType:       AlertScopeGlobal,
		Metric:          AlertMetricCacheMissRate,
		Threshold:       10,
		Comparison:      AlertComparisonGTE,
		CooldownMinutes: 60,
		Status:          AlertStatusEnabled,
	}
	err := rule.BeforeSave(nil)
	if err == nil {
		t.Fatalf("BeforeSave accepted unavailable metric %s", AlertMetricCacheMissRate)
	}
	if !strings.Contains(err.Error(), "not available") {
		t.Fatalf("BeforeSave error should explain metric is unavailable, got: %v", err)
	}
	if strings.Contains(err.Error(), "P1") {
		t.Fatalf("BeforeSave error must not leak internal phase code, got: %v", err)
	}
}

// TestTableAlertRuleAcceptsSpendAndErrorRate pins the Phase 7 gate opening:
// spend_rate and error_rate rules now persist because background jobs
// evaluate them.
func TestTableAlertRuleAcceptsSpendAndErrorRate(t *testing.T) {
	for _, metric := range []string{AlertMetricSpendRate, AlertMetricErrorRate, AlertMetricRateLimitRate, AlertMetricLatencyP95Ms} {
		t.Run(metric, func(t *testing.T) {
			rule := &TableAlertRule{
				Name:            "available",
				ScopeType:       AlertScopeGlobal,
				Metric:          metric,
				Threshold:       10,
				Comparison:      AlertComparisonGTE,
				CooldownMinutes: 60,
				Status:          AlertStatusEnabled,
			}
			if err := rule.BeforeSave(nil); err != nil {
				t.Fatalf("BeforeSave rejected available metric %s: %v", metric, err)
			}
		})
	}
}

// TestTableAlertRuleUnavailableMetricHelper covers the helper shared by the
// table hook and the HTTP handler: only cache_miss_rate is disabled now;
// budget_usage_percent / budget_usage_amount / spend_rate / error_rate are
// available.
func TestTableAlertRuleUnavailableMetricHelper(t *testing.T) {
	if !IsAlertMetricP1Only(AlertMetricCacheMissRate) {
		t.Fatalf("metric %s should be reported as unavailable", AlertMetricCacheMissRate)
	}
	for _, metric := range []string{
		AlertMetricBudgetUsagePercent,
		AlertMetricBudgetUsageAmount,
		AlertMetricSpendRate,
		AlertMetricErrorRate,
		AlertMetricRateLimitRate,
		AlertMetricLatencyP95Ms,
	} {
		if IsAlertMetricP1Only(metric) {
			t.Fatalf("metric %s should remain available", metric)
		}
	}
}

func TestAlertSeverityAndAcknowledgementValidation(t *testing.T) {
	base := func(severity string) *TableAlertRule {
		return &TableAlertRule{
			Name:            "severity check",
			ScopeType:       AlertScopeGlobal,
			Metric:          AlertMetricBudgetUsagePercent,
			Severity:        severity,
			Threshold:       80,
			Comparison:      AlertComparisonGTE,
			CooldownMinutes: 60,
			Status:          AlertStatusEnabled,
		}
	}
	for _, sev := range []string{"", AlertSeverityInfo, AlertSeverityWarning, AlertSeverityCritical, " CRITICAL "} {
		r := base(sev)
		if err := r.BeforeSave(nil); err != nil {
			t.Fatalf("severity %q should be accepted: %v", sev, err)
		}
		if sev == "" && r.Severity != AlertSeverityWarning {
			t.Fatalf("blank severity should default to warning, got %q", r.Severity)
		}
	}
	if err := base("urgent").BeforeSave(nil); err == nil {
		t.Fatalf("unknown severity must be rejected")
	}

	event := &TableAlertEvent{RuleID: "r1", ScopeType: AlertScopeGlobal, Event: string(WebhookEventAlertBudgetThreshold)}
	if err := event.BeforeSave(nil); err != nil {
		t.Fatalf("event default severity should pass: %v", err)
	}
	if event.Severity != AlertSeverityWarning {
		t.Fatalf("event blank severity should default warning, got %q", event.Severity)
	}
	event.Severity = "critical"
	event.AcknowledgedByType = AlertAckActorAdmin
	if err := event.BeforeSave(nil); err != nil {
		t.Fatalf("event ack metadata should pass: %v", err)
	}
	event.AcknowledgedByType = "robot"
	if err := event.BeforeSave(nil); err == nil {
		t.Fatalf("invalid acknowledged_by_type must be rejected")
	}
}

// TestTableAlertRuleRejectsRemovedCapabilities pins the P2 capability cleanup:
// only gte/lte comparisons, enabled/disabled status and webhook channels are
// valid. Removed UI-only values (gt/lt/eq, draft, slack/smtp) stay rejected.
func TestTableAlertRuleRejectsRemovedCapabilities(t *testing.T) {
	base := func() *TableAlertRule {
		return &TableAlertRule{
			Name:            "capability check",
			ScopeType:       AlertScopeGlobal,
			Metric:          AlertMetricBudgetUsagePercent,
			Threshold:       80,
			Comparison:      AlertComparisonGTE,
			CooldownMinutes: 60,
			Status:          AlertStatusEnabled,
		}
	}

	for _, comparison := range []string{"gt", "lt", "eq"} {
		rule := base()
		rule.Comparison = comparison
		if err := rule.BeforeSave(nil); err == nil {
			t.Fatalf("comparison %q must be rejected", comparison)
		}
	}

	draft := base()
	draft.Status = "draft"
	if err := draft.BeforeSave(nil); err == nil {
		t.Fatalf("status draft must be rejected")
	}

	for _, channelType := range []string{AlertChannelTypeSlack, AlertChannelTypeSMTP} {
		channelRule := base()
		channelRule.Channels = []AlertChannel{{Type: channelType, URL: "https://example.com"}}
		err := channelRule.BeforeSave(nil)
		if err == nil {
			t.Fatalf("channel type %q must be rejected", channelType)
		}
		if strings.Contains(err.Error(), "P1") || strings.Contains(err.Error(), "future release") {
			t.Fatalf("channel error must not leak internal phase codes: %v", err)
		}
	}
}

// TestTableAlertRuleGlobalScopeClearsScopeID makes the global-scope
// special case explicit: scope_id must be empty for global rules
// regardless of what the caller sent. Otherwise the column index would
// scatter empty-string rows among real ids and the API list filter
// would surprise the admin.
func TestTableAlertRuleGlobalScopeClearsScopeID(t *testing.T) {
	rule := &TableAlertRule{
		Name:            "global",
		ScopeType:       AlertScopeGlobal,
		ScopeID:         "should-be-cleared",
		Metric:          AlertMetricBudgetUsagePercent,
		Threshold:       50,
		Comparison:      AlertComparisonGTE,
		CooldownMinutes: 60,
		Status:          AlertStatusEnabled,
	}
	if err := rule.BeforeSave(nil); err != nil {
		t.Fatalf("BeforeSave failed: %v", err)
	}
	if rule.ScopeID != "" {
		t.Fatalf("scope_id should be empty for global rules, got %q", rule.ScopeID)
	}
}

// TestTableAlertRuleNonGlobalRequiresScopeID covers the inverse: any
// non-global scope must carry a non-empty scope_id, so the API list
// filter doesn't return orphan rows.
func TestTableAlertRuleNonGlobalRequiresScopeID(t *testing.T) {
	rule := &TableAlertRule{
		Name:            "team rule",
		ScopeType:       AlertScopeTeam,
		ScopeID:         "",
		Metric:          AlertMetricBudgetUsagePercent,
		Threshold:       80,
		Comparison:      AlertComparisonGTE,
		CooldownMinutes: 60,
		Status:          AlertStatusEnabled,
	}
	if err := rule.BeforeSave(nil); err == nil {
		t.Fatalf("BeforeSave should reject non-global rule with empty scope_id")
	}
}

// TestTableAlertRuleShouldFire ensures the comparison helper agrees
// with the spec: gte fires when value >= threshold; lte fires when
// value <= threshold.
func TestTableAlertRuleShouldFire(t *testing.T) {
	above := &TableAlertRule{Threshold: 80, Comparison: AlertComparisonGTE}
	if !above.ShouldFire(80) || !above.ShouldFire(95) {
		t.Fatalf("gte should fire at and above threshold")
	}
	if above.ShouldFire(79) {
		t.Fatalf("gte should not fire below threshold")
	}
	below := &TableAlertRule{Threshold: 80, Comparison: AlertComparisonLTE}
	if !below.ShouldFire(80) || !below.ShouldFire(50) {
		t.Fatalf("lte should fire at and below threshold")
	}
	if below.ShouldFire(95) {
		t.Fatalf("lte should not fire above threshold")
	}
}

// TestTableAlertEventDeliveryStatusEnforced locks in the four-state
// delivery status enum. A bogus value would leave the row in an
// unfilterable state for the API list.
func TestTableAlertEventDeliveryStatusEnforced(t *testing.T) {
	cases := []struct {
		status string
		want   bool
	}{
		{AlertEventDeliveryStatusPending, true},
		{AlertEventDeliveryStatusDelivered, true},
		{AlertEventDeliveryStatusFailed, true},
		{AlertEventDeliveryStatusSkipped, true},
		{"bogus", false},
		{"", true}, // empty defaults to pending
	}
	for _, c := range cases {
		e := &TableAlertEvent{
			RuleID:         "r1",
			ScopeType:      AlertScopeGlobal,
			Event:          string(WebhookEventAlertBudgetThreshold),
			DeliveryStatus: c.status,
		}
		err := e.BeforeSave(nil)
		if c.want && err != nil {
			t.Fatalf("status %q should be accepted, got %v", c.status, err)
		}
		if !c.want && err == nil {
			t.Fatalf("status %q should be rejected", c.status)
		}
	}
}

// TestTableBudgetSnapshotBeforeSave covers the budget_snapshots table's
// input validation. The negative-amount guard is the load-bearing one:
// a downstream cost report could mis-attribute spend if a corrupt row
// slipped through.
func TestTableBudgetSnapshotBeforeSave(t *testing.T) {
	good := &TableBudgetSnapshot{BudgetID: "b1", UsedAmount: 10, MaxAmount: 100}
	if err := good.BeforeSave(nil); err != nil {
		t.Fatalf("good snapshot rejected: %v", err)
	}
	neg := &TableBudgetSnapshot{BudgetID: "b1", UsedAmount: -1, MaxAmount: 100}
	if err := neg.BeforeSave(nil); err == nil {
		t.Fatalf("negative used_amount should be rejected")
	}
	missingID := &TableBudgetSnapshot{UsedAmount: 10, MaxAmount: 100}
	if err := missingID.BeforeSave(nil); err == nil {
		t.Fatalf("missing budget_id should be rejected")
	}
}
