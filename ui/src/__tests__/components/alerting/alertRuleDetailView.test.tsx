// @vitest-environment jsdom
//
// Phase 4 (K1 + R3 + V1) — alert rule detail: unwraps the
// { rule, recent_events } response, reads the real alert-event fields, filters
// by backend delivery_status values (not the removed firing/resolved state),
// derives recovery state from resolved_at, and surfaces load errors instead of
// masquerading as an empty event list.
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import type { ReactNode } from "react";
import type { AlertEvent, AlertRule, AlertRuleDetailResponse } from "@/lib/store/apis/alertingApi";

const mocks = vi.hoisted(() => ({
	ruleDetail: undefined as unknown,
	eventsResult: {
		data: undefined as { events: AlertEvent[]; total: number; limit: number; offset: number } | undefined,
		isLoading: false,
		isError: false,
		error: undefined as unknown,
	},
	budgets: [] as Array<{
		id: string;
		max_limit: number;
		reset_duration: string;
		current_usage: number;
		last_reset: string;
		owner_type?: string;
		owner_id?: string;
		owner_name?: string;
	}>,
	projection: undefined as unknown,
	projectionIsError: false,
	projectionError: undefined as unknown,
	refetchProjection: vi.fn(),
	lastEventsParams: undefined as unknown,
	lastProjectionBudgetId: undefined as unknown,
	navigate: vi.fn(),
	updateRule: vi.fn(),
	deleteRule: vi.fn(),
	testRule: vi.fn(),
}));

vi.mock("@/lib/store", () => ({
	useGetAlertRuleQuery: () => ({
		data: mocks.ruleDetail,
		isLoading: false,
		error: undefined,
	}),
	useListAlertEventsQuery: (params: unknown) => {
		mocks.lastEventsParams = params;
		return { ...mocks.eventsResult, refetch: vi.fn() };
	},
	useGetBudgetsQuery: () => ({
		data: { budgets: mocks.budgets, count: mocks.budgets.length },
		isLoading: false,
		isError: false,
		error: undefined,
	}),
	useGetWebhookEndpointsQuery: () => ({
		data: { endpoints: [{ id: "wh-1", name: "Ops webhook", url: "https://ops.example.com/hook", events: [], disabled: false }] },
		isLoading: false,
		isError: false,
	}),
	useGetWebhookEndpointQuery: () => ({ data: undefined, isLoading: false, isError: false }),
	useGetBudgetProjectionQuery: (budgetId: string) => {
		mocks.lastProjectionBudgetId = budgetId;
		return {
			data: mocks.projection,
			isLoading: false,
			isError: mocks.projectionIsError,
			error: mocks.projectionError,
			refetch: mocks.refetchProjection,
		};
	},
	useUpdateAlertRuleMutation: () => [mocks.updateRule, { isLoading: false }],
	useDeleteAlertRuleMutation: () => [mocks.deleteRule, { isLoading: false }],
	useTestAlertRuleMutation: () => [mocks.testRule, { isLoading: false }],
	getErrorMessage: (error: unknown) => (error instanceof Error ? error.message : String(error ?? "")),
}));

vi.mock("@tanstack/react-router", () => ({
	useParams: () => ({ ruleId: "rule-1" }),
	useNavigate: () => mocks.navigate,
	Link: ({
		to,
		search,
		params,
		children,
		...rest
	}: {
		to?: string;
		search?: Record<string, string>;
		params?: Record<string, string>;
		children?: ReactNode;
	}) => {
		const resolved = (to ?? "").replace(/\$\w+/g, (k) => params?.[k.slice(1)] ?? k);
		const query = search ? `?${new URLSearchParams(search).toString()}` : "";
		return (
			<a href={`${resolved}${query}`} {...rest}>
				{children}
			</a>
		);
	},
}));

vi.mock("sonner", () => ({
	toast: { success: vi.fn(), error: vi.fn() },
}));

vi.mock("react-i18next", async (importOriginal) => {
	const actual = await importOriginal<typeof import("react-i18next")>();
	return {
		...actual,
		useTranslation: () => ({
			t: (key: string, opts?: Record<string, unknown>) => {
				if (opts && Object.keys(opts).length > 0) {
					return `${key}:${Object.values(opts).join("/")}`;
				}
				return key;
			},
			i18n: { language: "en", options: { ns: [] }, services: {} },
		}),
		Trans: ({ children }: { children: ReactNode }) => children,
	};
});

import AlertRuleDetailView from "@/app/workspace/alerting/$ruleId/views/alertRuleDetailView";

if (typeof Element !== "undefined" && !Element.prototype.scrollIntoView) {
	Element.prototype.scrollIntoView = () => {};
}

const baseRule: AlertRule = {
	id: "rule-1",
	name: "Budget threshold",
	scope_type: "global",
	scope_id: "",
	metric: "budget_usage_percent",
	threshold: 500,
	comparison: "gte",
	cooldown_minutes: 30,
	status: "enabled",
	channels: [{ type: "webhook", webhook_id: "wh-1" }],
	created_at: "2026-01-01T00:00:00Z",
	updated_at: "2026-01-01T00:00:00Z",
};

const firingEvent: AlertEvent = {
	id: "ev-1",
	rule_id: "rule-1",
	scope_type: "global",
	scope_id: "",
	event: "alert.budget_threshold",
	metric_value: 600,
	threshold: 500,
	message: "Budget usage reached 600%",
	delivery_status: "delivered",
	webhook_delivery_id: "delivery-1",
	triggered_at: "2026-01-02T03:04:05Z",
	resolved_at: null,
};

const resolvedEvent: AlertEvent = {
	...firingEvent,
	id: "ev-2",
	metric_value: 450,
	message: "Budget recovered",
	delivery_status: "skipped",
	triggered_at: "2026-01-01T03:04:05Z",
	resolved_at: "2026-01-01T04:04:05Z",
};

function eventsResponse(events: AlertEvent[]) {
	return { events, total: events.length, limit: 25, offset: 0 };
}

async function openStatusOptions() {
	const trigger = screen.getByTestId("alerting-events-status");
	fireEvent.keyDown(trigger, { key: "ArrowDown" });
	await waitFor(() => expect(screen.getAllByRole("option").length).toBeGreaterThan(0));
	return screen.getAllByRole("option").map((el) => el.textContent ?? "");
}

async function selectStatusOption(text: string) {
	const trigger = screen.getByTestId("alerting-events-status");
	fireEvent.keyDown(trigger, { key: "ArrowDown" });
	const option = await waitFor(() => {
		const match = screen.getAllByRole("option").find((el) => (el.textContent ?? "").includes(text));
		if (!match) throw new Error(`option ${text} not found`);
		return match;
	});
	fireEvent.click(option);
}

describe("AlertRuleDetailView (Phase 4)", () => {
	beforeEach(() => {
		mocks.ruleDetail = { rule: baseRule, recent_events: [firingEvent] } satisfies AlertRuleDetailResponse;
		mocks.eventsResult = {
			data: eventsResponse([firingEvent, resolvedEvent]),
			isLoading: false,
			isError: false,
			error: undefined,
		};
		mocks.budgets = [];
		mocks.projection = undefined;
		mocks.projectionIsError = false;
		mocks.projectionError = undefined;
		mocks.refetchProjection.mockReset();
		mocks.lastEventsParams = undefined;
		mocks.lastProjectionBudgetId = undefined;
		mocks.navigate.mockReset();
		mocks.updateRule.mockReset();
		mocks.updateRule.mockReturnValue({ unwrap: () => Promise.resolve({}) });
		mocks.deleteRule.mockReset();
		mocks.deleteRule.mockReturnValue({ unwrap: () => Promise.resolve({ deleted: "rule-1" }) });
		mocks.testRule.mockReset();
		mocks.testRule.mockReturnValue({ unwrap: () => Promise.resolve({ channels: [] }) });
	});

	it("unwraps { rule, recent_events } and renders real event fields without crashing", () => {
		render(<AlertRuleDetailView />);

		expect(screen.getByTestId("alerting-detail")).toBeTruthy();
		expect(screen.getByText("Budget threshold")).toBeTruthy();

		const firingRow = screen.getByTestId("alerting-event-ev-1");
		expect(firingRow.textContent).toContain("event_alert_budget_threshold");
		expect(firingRow.textContent).toContain("600");
		expect(firingRow.textContent).toContain("500");
		expect(firingRow.textContent).toContain("delivery_delivered");
		expect(firingRow.textContent).toContain("status_firing");
		const messageCell = screen.getByTestId("alerting-event-message-ev-1");
		expect(messageCell.textContent).toContain("eventMessage_alert_budget_threshold");
		expect(messageCell.getAttribute("title")).toBe("Budget usage reached 600%");
		expect(firingRow.textContent).not.toContain("undefined");

		const resolvedRow = screen.getByTestId("alerting-event-ev-2");
		expect(resolvedRow.textContent).toContain("delivery_skipped");
		expect(resolvedRow.textContent).toContain("status_resolved");
		expect(screen.queryByText(/severity_/)).toBeNull();
	});

	it("tolerates a flat rule response for backwards compatibility", () => {
		mocks.ruleDetail = baseRule;
		mocks.eventsResult.data = eventsResponse([]);

		render(<AlertRuleDetailView />);

		expect(screen.getByTestId("alerting-detail")).toBeTruthy();
		expect(screen.getByText("Budget threshold")).toBeTruthy();
	});

	it("filters by backend delivery_status values instead of firing/resolved", async () => {
		render(<AlertRuleDetailView />);

		expect(mocks.lastEventsParams).toMatchObject({ rule_id: "rule-1", limit: 25, offset: 0 });
		expect((mocks.lastEventsParams as Record<string, unknown>).status).toBeUndefined();
		expect((mocks.lastEventsParams as Record<string, unknown>).state).toBeUndefined();

		const options = await openStatusOptions();
		expect(options).toEqual(["statusAll", "delivery_pending", "delivery_delivered", "delivery_failed", "delivery_skipped"]);
		expect(options).not.toContain("status_firing");
		expect(options).not.toContain("status_resolved");

		await selectStatusOption("delivery_failed");
		await waitFor(() => {
			expect((mocks.lastEventsParams as Record<string, unknown>).status).toBe("failed");
		});
		expect((mocks.lastEventsParams as Record<string, unknown>).state).toBeUndefined();
	});

	it("shows an error state when the events query fails instead of an empty state", () => {
		mocks.eventsResult = {
			data: undefined,
			isLoading: false,
			isError: true,
			error: new Error("events exploded"),
		};

		render(<AlertRuleDetailView />);

		const errorRow = screen.getByTestId("alerting-events-error");
		expect(errorRow.textContent).toContain("eventsLoadFailed");
		expect(errorRow.textContent).not.toContain("events exploded");
		expect(errorRow.getAttribute("title")).toContain("events exploded");
		expect(screen.getByTestId("alerting-events-retry")).toBeTruthy();
		expect(screen.queryByTestId("alerting-events-empty")).toBeNull();
		expect(screen.queryByText("noEvents")).toBeNull();
	});

	it("shows real delivery results and a readable scope/channel name", () => {
		mocks.ruleDetail = {
			rule: { ...baseRule, scope_type: "team", scope_id: "team-1", scope_name: "Team One" },
			recent_events: [firingEvent],
		};
		mocks.eventsResult.data = eventsResponse([
			{
				...firingEvent,
				scope_type: "team",
				scope_id: "team-1",
				scope_name: "Team One",
				metric: "budget_usage_percent",
				delivery_results: [
					{
						webhook_id: "wh-1",
						endpoint_name: "Ops webhook",
						attempts: 2,
						status: "failed",
						status_code: 500,
						error: "receiver responded 500",
					},
				],
			},
		]);
		render(<AlertRuleDetailView />);
		expect(screen.getByTestId("alerting-detail-scope").textContent).toContain("Team One");
		const delivery = screen.getByTestId("alerting-event-delivery-ev-1");
		expect(delivery.textContent).toContain("Ops webhook");
		expect(delivery.textContent).toContain("deliveryResult_failed");
		expect(delivery.textContent).toContain("receiver responded 500");
	});

	it("only queries the projection for the budget linked to the rule scope, never the rule id", () => {
		mocks.budgets = [
			{
				id: "budget-team-1",
				max_limit: 100,
				reset_duration: "1d",
				current_usage: 60,
				last_reset: "2026-01-01T00:00:00Z",
				owner_type: "team",
				owner_id: "team-1",
			},
		];
		mocks.projection = {
			budget_id: "budget-team-1",
			used_amount: 60,
			max_amount: 100,
			usage_percent: 60,
			risk_level: "medium",
			has_projection: false,
			reason: "raw reason",
			reason_code: "no_snapshots",
			sample_count: 0,
		};
		mocks.ruleDetail = { rule: { ...baseRule, scope_type: "team", scope_id: "team-1" }, recent_events: [] };
		render(<AlertRuleDetailView />);

		expect(mocks.lastProjectionBudgetId).toBe("budget-team-1");
		expect(mocks.lastProjectionBudgetId).not.toBe("rule-1");
		const projectionCard = screen.getByTestId("alerting-detail-budget-projection");
		expect(projectionCard.textContent).toContain("budgetProjection.reason_no_snapshots");
		const forecastLink = projectionCard.querySelector('a[href*="/workspace/reports/budget-forecast"]');
		expect(forecastLink?.getAttribute("href")).toContain("budget_id=budget-team-1");
	});

	it("shows a retryable error state when the projection query fails", () => {
		mocks.budgets = [
			{
				id: "budget-team-1",
				max_limit: 100,
				reset_duration: "1d",
				current_usage: 60,
				last_reset: "2026-01-01T00:00:00Z",
				owner_type: "team",
				owner_id: "team-1",
			},
		];
		mocks.ruleDetail = { rule: { ...baseRule, scope_type: "team", scope_id: "team-1" }, recent_events: [] };
		mocks.eventsResult.data = eventsResponse([]);
		mocks.projectionIsError = true;
		mocks.projectionError = new Error("projection exploded");
		render(<AlertRuleDetailView />);

		const errorBox = screen.getByTestId("alerting-detail-projection-error");
		expect(errorBox.textContent).toContain("budgetProjection.loadFailed");
		expect(errorBox.querySelector("p")?.getAttribute("title")).toContain("projection exploded");
		fireEvent.click(screen.getByTestId("alerting-detail-projection-retry"));
		expect(mocks.refetchProjection).toHaveBeenCalled();
	});

	it("hides the projection card when no budget matches the rule scope", () => {
		render(<AlertRuleDetailView />);
		expect(screen.queryByTestId("alerting-detail-budget-projection")).toBeNull();
		expect(screen.getByTestId("alerting-detail-no-budget-link").textContent).toContain("budgetProjection.noLinkedBudget");
		expect(mocks.lastProjectionBudgetId).toBe("");
	});

	it("renders per-channel test send feedback instead of a fake success toast", async () => {
		mocks.testRule.mockReturnValue({
			unwrap: () =>
				Promise.resolve({
					event_id: "ev-test",
					channels: [
						{ webhook_id: "wh-1", status: "delivered", status_code: 204 },
						{ webhook_id: "wh-missing", status: "endpoint_not_found", error: "webhook endpoint not found" },
					],
					summary: { total: 2, delivered: 1, failed: 1, skipped: 0, ok: false },
					warning: "1 of 2 channel(s) were not delivered",
				}),
		});
		render(<AlertRuleDetailView />);
		fireEvent.click(screen.getByTestId("alerting-detail-test"));
		await waitFor(() => expect(screen.getByTestId("alerting-detail-test-results")).toBeTruthy());
		expect(screen.getByTestId("alerting-detail-test-result-0").textContent).toContain("testStatus_delivered");
		const missingResult = screen.getByTestId("alerting-detail-test-result-1");
		expect(missingResult.textContent).toContain("testStatus_endpoint_not_found");
		expect(missingResult.textContent).not.toContain("webhook endpoint not found");
		const warning = screen.getByTestId("alerting-detail-test-warning");
		expect(warning.textContent).toContain("testResult_partial");
		expect(warning.getAttribute("title")).toContain("1 of 2");
	});

	it("offers edit, enable/disable and delete operations", async () => {
		render(<AlertRuleDetailView />);
		expect(screen.getByTestId("alerting-detail-edit")).toBeTruthy();
		expect(screen.getByTestId("alerting-detail-toggle")).toBeTruthy();
		expect(screen.getByTestId("alerting-detail-delete")).toBeTruthy();

		fireEvent.click(screen.getByTestId("alerting-detail-toggle"));
		await waitFor(() => expect(mocks.updateRule).toHaveBeenCalledTimes(1));
		expect(mocks.updateRule.mock.calls[0][0]).toMatchObject({
			id: "rule-1",
			body: { status: "disabled", name: "Budget threshold" },
		});
		expect(mocks.updateRule.mock.calls[0][0].body).not.toHaveProperty("last_event_id");

		fireEvent.click(screen.getByTestId("alerting-detail-delete"));
		fireEvent.click(await screen.findByTestId("alerting-detail-delete-confirm"));
		await waitFor(() => expect(mocks.deleteRule).toHaveBeenCalledWith("rule-1"));
		await waitFor(() => expect(mocks.navigate).toHaveBeenCalledWith({ to: "/workspace/alerting" }));
	});
});