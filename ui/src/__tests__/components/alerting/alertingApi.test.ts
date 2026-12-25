// @vitest-environment jsdom
//
// Phase 3 (R1) — alerting API request builders send canonical backend values:
// delivery_status / state filters for events and canonical rule filters.
import { describe, expect, it } from "vitest";
import { alertWebhookEventForMetric, buildAlertEventsListParams, buildAlertRulesListParams } from "@/lib/store/apis/alertingApi";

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
});