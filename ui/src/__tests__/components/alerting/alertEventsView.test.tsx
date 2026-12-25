// @vitest-environment jsdom
//
// Phase 8 (R4/T4) — global event center: nuqs filters, real event fields,
// orphan readability, real delivery outcomes, and error-vs-empty states.
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import type { ReactNode } from "react";
import type { AlertEvent } from "@/lib/store/apis/alertingApi";

const mocks = vi.hoisted(() => ({
	eventsResult: {
		data: undefined as { events: AlertEvent[]; total: number; limit: number; offset: number } | undefined,
		isLoading: false,
		isFetching: false,
		isError: false,
		error: undefined as unknown,
		refetch: vi.fn(),
	},
	filters: {
		rule_id: "",
		scope_type: "",
		scope_id: "",
		event: "",
		status: "",
		state: "",
		start_time: "",
		end_time: "",
		offset: 0,
	},
	setFilters: vi.fn(),
	lastParams: undefined as unknown,
}));

vi.mock("@/lib/store", () => ({
	useListAlertEventsQuery: (params: unknown) => {
		mocks.lastParams = params;
		return mocks.eventsResult;
	},
	getErrorMessage: (error: unknown) => (error instanceof Error ? error.message : String(error ?? "")),
}));

vi.mock("nuqs", async (importOriginal) => {
	const actual = await importOriginal<typeof import("nuqs")>();
	return {
		...actual,
		useQueryStates: () => [mocks.filters, mocks.setFilters],
	};
});

vi.mock("@/components/entitySelectors/alertRuleSelector", () => ({
	AlertRuleSelector: ({ value, onChange }: { value: string; onChange: (value: string) => void }) => (
		<button type="button" data-testid="mock-rule-selector" data-value={value} onClick={() => onChange("rule-1")}>
			{value || "none"}
		</button>
	),
}));

vi.mock("@/components/entitySelectors/teamSelector", () => ({
	TeamSelector: ({ value, onChange }: { value: string; onChange: (value: string) => void }) => (
		<button type="button" data-testid="mock-team-selector" data-value={value} onClick={() => onChange("team-1")}>
			{value || "none"}
		</button>
	),
}));
vi.mock("@/components/entitySelectors/customerSelector", () => ({
	CustomerSelector: () => <button type="button" data-testid="mock-customer-selector" />,
}));
vi.mock("@/components/entitySelectors/virtualKeySelector", () => ({
	VirtualKeySelector: () => <button type="button" data-testid="mock-vk-selector" />,
}));
vi.mock("@/components/entitySelectors/userSelector", () => ({
	UserSelector: () => <button type="button" data-testid="mock-user-selector" />,
}));
vi.mock("@/components/entitySelectors/modelConfigSelector", () => ({
	ModelConfigSelector: () => <button type="button" data-testid="mock-model-selector" />,
}));

vi.mock("@tanstack/react-router", () => ({
	Link: ({
		to,
		params,
		search,
		children,
		...rest
	}: {
		to?: string;
		params?: Record<string, string>;
		search?: Record<string, string>;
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

vi.mock("react-i18next", async (importOriginal) => {
	const actual = await importOriginal<typeof import("react-i18next")>();
	return {
		...actual,
		useTranslation: () => ({
			t: (key: string, opts?: Record<string, unknown>) => {
				if (opts && Object.keys(opts).length > 0) return `${key}:${Object.values(opts).join("/")}`;
				return key;
			},
			i18n: { language: "en", options: { ns: [] }, services: {} },
		}),
		Trans: ({ children }: { children: ReactNode }) => children,
	};
});

import AlertEventsView from "@/app/workspace/alerting/events/views/alertEventsView";

if (typeof Element !== "undefined" && !Element.prototype.scrollIntoView) {
	Element.prototype.scrollIntoView = () => {};
}

const firingEvent: AlertEvent = {
	id: "ev-1",
	rule_id: "rule-1",
	rule_name: "Team budget",
	scope_type: "team",
	scope_id: "team-1",
	scope_name: "Team Alpha",
	metric: "budget_usage_percent",
	event: "alert.budget_threshold",
	metric_value: 85,
	threshold: 80,
	message: "Budget usage reached 85%",
	delivery_status: "delivered",
	triggered_at: "2026-01-02T03:04:05Z",
	resolved_at: null,
	delivery_results: [
		{
			webhook_id: "run-1",
			endpoint_id: "wh-1",
			endpoint_name: "Ops Hook",
			attempts: 2,
			status: "delivered",
			status_code: 204,
		},
	],
};

const orphanEvent: AlertEvent = {
	...firingEvent,
	id: "ev-orphan",
	rule_id: "deleted-rule",
	rule_name: "",
	rule_deleted: true,
	delivery_status: "skipped",
	delivery_results: undefined,
	channels: undefined,
	event: "alert.error_rate",
	metric: "error_rate",
	metric_value: 12,
	threshold: 10,
};

describe("AlertEventsView (Phase 8)", () => {
	beforeEach(() => {
		mocks.eventsResult = {
			data: { events: [firingEvent, orphanEvent], total: 2, limit: 25, offset: 0 },
			isLoading: false,
			isFetching: false,
			isError: false,
			error: undefined,
			refetch: vi.fn(),
		};
		mocks.filters = {
			rule_id: "",
			scope_type: "",
			scope_id: "",
			event: "",
			status: "",
			state: "",
			start_time: "",
			end_time: "",
			offset: 0,
		};
		mocks.setFilters.mockReset();
		mocks.lastParams = undefined;
	});

	it("renders real event fields, readable scope/rule names, and real delivery outcomes", () => {
		render(<AlertEventsView />);

		const row = screen.getByTestId("alert-events-row-ev-1");
		expect(row.textContent).toContain("event_alert_budget_threshold");
		expect(row.textContent).toContain("Team budget");
		expect(row.textContent).toContain("Team Alpha");
		expect(row.textContent).toContain("85%");
		expect(row.textContent).toContain("delivery_delivered");
		expect(row.textContent).toContain("deliveryResult_delivered");
		expect(row.textContent).toContain("Ops Hook");
		expect(row.textContent).toContain("status_firing");

		const orphanRow = screen.getByTestId("alert-events-row-ev-orphan");
		expect(orphanRow.textContent).toContain("ruleDeleted");
		expect(orphanRow.textContent).toContain("12%");
		expect(screen.getByTestId("alert-events-orphan-ev-orphan")).toBeTruthy();
		expect(screen.getByTestId("alerting-tab-events").getAttribute("aria-current")).toBe("page");
	});

	it("passes every nuqs filter to the events query and resets the offset when filters change", async () => {
		mocks.filters = {
			rule_id: "rule-1",
			scope_type: "team",
			scope_id: "team-1",
			event: "alert.budget_threshold",
			status: "delivered",
			state: "firing",
			start_time: "2026-01-01T00:00:00Z",
			end_time: "2026-01-02T23:59:59Z",
			offset: 25,
		};
		render(<AlertEventsView />);

		expect(mocks.lastParams).toEqual({
			limit: 25,
			offset: 25,
			rule_id: "rule-1",
			scope_type: "team",
			scope_id: "team-1",
			event: "alert.budget_threshold",
			status: "delivered",
			state: "firing",
			start_time: "2026-01-01T00:00:00Z",
			end_time: "2026-01-02T23:59:59Z",
		});
		expect(screen.getByTestId("mock-team-selector").getAttribute("data-value")).toBe("team-1");

		fireEvent.change(screen.getByTestId("alert-events-filter-start-date"), { target: { value: "2026-01-05" } });
		expect(mocks.setFilters).toHaveBeenCalledWith({ start_time: "2026-01-05T00:00:00Z", offset: 0 });

		fireEvent.click(screen.getByTestId("alert-events-clear-filters"));
		expect(mocks.setFilters).toHaveBeenCalledWith({
			rule_id: null,
			scope_type: null,
			scope_id: null,
			event: null,
			status: null,
			state: null,
			start_time: null,
			end_time: null,
			offset: null,
		});
	});

	it("changes scope type through the localized select and clears scope_id", async () => {
		render(<AlertEventsView />);
		const trigger = screen.getByTestId("alert-events-filter-scope-type");
		fireEvent.keyDown(trigger, { key: "ArrowDown" });
		const option = await waitFor(() => {
			const match = screen.getAllByRole("option").find((el) => (el.textContent ?? "").includes("scope_team"));
			if (!match) throw new Error("scope_team not found");
			return match;
		});
		fireEvent.click(option);
		expect(mocks.setFilters).toHaveBeenCalledWith({ scope_type: "team", scope_id: null, offset: 0 });
	});

	it("shows an error state with retry instead of an empty state when the query fails", () => {
		mocks.eventsResult = {
			data: undefined,
			isLoading: false,
			isFetching: false,
			isError: true,
			error: new Error("events exploded"),
			refetch: vi.fn(),
		};
		render(<AlertEventsView />);

		const errorRow = screen.getByTestId("alert-events-error");
		expect(errorRow.textContent).toContain("events_error");
		expect(errorRow.textContent).not.toContain("events exploded");
		expect(errorRow.getAttribute("title")).toContain("events exploded");
		expect(screen.getByTestId("alert-events-retry")).toBeTruthy();
		expect(screen.queryByTestId("alert-events-empty")).toBeNull();
	});
});