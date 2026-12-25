// @vitest-environment jsdom
//
// Phase 3 (R1) — alerting API request builders send canonical backend values:
// delivery_status / state filters for events and canonical rule filters.
import { describe, expect, it } from "vitest";
import {
	alertWebhookEventForMetric,
	buildAlertEventsListParams,
	buildAlertRulesListParams,
	normalizeAlertRuleDetailResponse,
} from "@/lib/store/apis/alertingApi";
import { localizeAlertError } from "@/app/workspace/alerting/views/alertMessages";

describe("alerting API params (Phase 3)", () => {
	it("builds event filters with delivery_status or state and drops empty values", () => {
		expect(
			buildAlertEventsListParams({
				rule_id: "rule-1",
				scope_type: "team",
				scope_id: "team-1",
				event: "alert.budget_threshold",
				status: "delivered",
				state: "resolved",
				start_time: "2026-01-01T00:00:00Z",
				end_time: "2026-01-02T00:00:00Z",
				limit: 25,
				offset: 50,
			}),
		).toEqual({
			rule_id: "rule-1",
			scope_type: "team",
			scope_id: "team-1",
			event: "alert.budget_threshold",
			status: "delivered",
			state: "resolved",
			start_time: "2026-01-01T00:00:00Z",
			end_time: "2026-01-02T00:00:00Z",
			limit: 25,
			offset: 50,
		});

		expect(buildAlertEventsListParams({ status: "skipped", state: "firing" })).toEqual({
			status: "skipped",
			state: "firing",
		});
		expect(buildAlertEventsListParams()).toEqual({});
	});

	it("builds rule list filters with canonical metric/status/scope", () => {
		expect(
			buildAlertRulesListParams({
				scope_type: "virtual_key",
				scope_id: "vk-1",
				metric: "budget_usage_amount",
				status: "disabled",
				search: "budget",
				limit: 25,
				offset: 0,
			}),
		).toEqual({
			scope_type: "virtual_key",
			scope_id: "vk-1",
			metric: "budget_usage_amount",
			status: "disabled",
			search: "budget",
			limit: 25,
			offset: 0,
		});
	});

	it("maps rule metrics to the subscribed webhook alert event", () => {
		expect(alertWebhookEventForMetric("budget_usage_percent")).toBe("alert.budget_threshold");
		expect(alertWebhookEventForMetric("budget_usage_amount")).toBe("alert.budget_threshold");
		expect(alertWebhookEventForMetric("spend_rate")).toBe("alert.spend_rate");
		expect(alertWebhookEventForMetric("error_rate")).toBe("alert.error_rate");
	});

	it("normalizes the getAlertRule response shape for both wrapped and legacy flat payloads", () => {
		const rule = {
			id: "rule-1",
			name: "Budget threshold",
			scope_type: "global" as const,
			scope_id: "",
			metric: "budget_usage_percent" as const,
			threshold: 90,
			comparison: "gte" as const,
			cooldown_minutes: 30,
			status: "enabled" as const,
			channels: [{ type: "webhook" as const, webhook_id: "wh-1" }],
			created_at: "2026-01-01T00:00:00Z",
			updated_at: "2026-01-01T00:00:00Z",
		};

		const wrapped = normalizeAlertRuleDetailResponse({ rule, recent_events: [{ id: "ev-1" }] });
		expect(wrapped?.rule).toEqual(rule);
		expect(wrapped?.recent_events).toHaveLength(1);

		const flat = normalizeAlertRuleDetailResponse(rule);
		expect(flat?.rule).toEqual(rule);
		expect(flat?.recent_events).toEqual([]);
	});

	it("maps disabled-metric, comparison and unknown backend errors to localized messages", () => {
		const t = (key: string, opts?: Record<string, unknown>) =>
			opts && Object.keys(opts).length > 0 ? `${key}:${Object.values(opts).join("/")}` : key;

		expect(
			localizeAlertError(
				'alert rule metric "cache_miss_rate" is not available; supported metrics are budget_usage_percent, budget_usage_amount, spend_rate and error_rate',
				t,
			),
		).toBe("error_metricUnavailable");
		expect(localizeAlertError('alert rule comparison "gt" is not supported', t)).toBe("error_comparisonUnsupported");
		expect(localizeAlertError("some internal database stacktrace", t)).toBe("error_requestFailed");
		expect(localizeAlertError("", t)).toBe("error_requestFailed");
	});
});