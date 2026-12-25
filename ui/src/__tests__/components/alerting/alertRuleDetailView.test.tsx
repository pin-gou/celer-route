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
	lastEventsParams: undefined as unknown,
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
	useGetBudgetProjectionQuery: () => ({
		data: undefined,
		isLoading: false,
		isError: false,
		error: undefined,
	}),
	useTestAlertRuleMutation: () => [vi.fn(), { isLoading: false }],
	getErrorMessage: (error: unknown) => (error instanceof Error ? error.message : String(error ?? "")),
}));

vi.mock("@tanstack/react-router", () => ({
	useParams: () => ({ ruleId: "rule-1" }),
	Link: ({ children }: { children?: ReactNode }) => <a>{children}</a>,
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
		mocks.lastEventsParams = undefined;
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
		expect(firingRow.textContent).toContain("Budget usage reached 600%");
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
		expect(errorRow.textContent).toContain("events exploded");
		expect(screen.queryByTestId("alerting-events-empty")).toBeNull();
		expect(screen.queryByText("noEvents")).toBeNull();
	});
});