// @vitest-environment jsdom
//
// Phase 8 (T1/T2/T5) — rule list: latest trigger/delivery summary, cooldown,
// readable scope/channel names, threshold units, quick enable/disable and
// deep-linked scope_id filter.
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import type { ReactNode } from "react";
import type { AlertRule } from "@/lib/store/apis/alertingApi";

const mocks = vi.hoisted(() => ({
	rulesResult: {
		data: undefined as { rules: AlertRule[]; total: number; limit: number; offset: number } | undefined,
		isLoading: false,
		isFetching: false,
		error: undefined as unknown,
		refetch: vi.fn(),
	},
	filters: {
		search: "",
		status: "all",
		scope_type: "all",
		scope_id: "",
		offset: 0,
	},
	setFilters: vi.fn(),
	lastParams: undefined as unknown,
	createRule: vi.fn(),
	updateRule: vi.fn(),
	deleteRule: vi.fn(),
	testRule: vi.fn(),
	toastSuccess: vi.fn(),
	toastError: vi.fn(),
}));

vi.mock("@/lib/store", () => ({
	useListAlertRulesQuery: (params: unknown) => {
		mocks.lastParams = params;
		return mocks.rulesResult;
	},
	useGetWebhookEndpointsQuery: () => ({
		data: {
			endpoints: [
				{ id: "wh-1", name: "Ops Hook", url: "https://ops.example.com/hook", events: [], disabled: false },
				{ id: "wh-2", name: "Finance Hook", url: "https://fin.example.com/hook", events: [], disabled: false },
			],
		},
		isLoading: false,
		isError: false,
	}),
	useCreateAlertRuleMutation: () => [mocks.createRule, { isLoading: false }],
	useUpdateAlertRuleMutation: () => [mocks.updateRule, { isLoading: false }],
	useDeleteAlertRuleMutation: () => [mocks.deleteRule, { isLoading: false }],
	useTestAlertRuleMutation: () => [mocks.testRule, { isLoading: false }],
	useGetWebhookEndpointQuery: () => ({ data: undefined, isLoading: false, isError: false }),
	useGetUserQuery: () => ({ data: undefined }),
	useListUsersQuery: () => ({ data: { users: [] }, isFetching: false, isError: false }),
	useGetModelConfigQuery: () => ({ data: undefined }),
	useGetModelConfigsQuery: () => ({ data: { model_configs: [] }, isFetching: false, isError: false }),
	useGetAlertRuleQuery: () => ({ data: undefined }),
	getErrorMessage: (error: unknown) => (error instanceof Error ? error.message : String(error ?? "")),
}));

vi.mock("nuqs", async (importOriginal) => {
	const actual = await importOriginal<typeof import("nuqs")>();
	return {
		...actual,
		useQueryStates: () => [mocks.filters, mocks.setFilters],
	};
});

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

vi.mock("sonner", () => ({
	toast: { success: (arg: unknown) => mocks.toastSuccess(arg), error: (arg: unknown) => mocks.toastError(arg) },
}));

vi.mock("react-i18next", async (importOriginal) => {
	const actual = await importOriginal<typeof import("react-i18next")>();
	return {
		...actual,
		useTranslation: () => ({
			t: (key: string, opts?: Record<string, unknown>) => {
				if (opts && opts.count !== undefined) return `${key}:${opts.count}`;
				if (opts && Object.keys(opts).length > 0) return `${key}:${Object.values(opts).join("/")}`;
				return key;
			},
			i18n: { language: "en", options: { ns: [] }, services: {} },
		}),
		Trans: ({ children }: { children: ReactNode }) => children,
	};
});

import AlertRulesTable from "@/app/workspace/alerting/views/alertRulesTable";

if (typeof Element !== "undefined" && !Element.prototype.scrollIntoView) {
	Element.prototype.scrollIntoView = () => {};
}

const firedRule: AlertRule = {
	id: "rule-1",
	name: "Team spend rate",
	scope_type: "team",
	scope_id: "team-1",
	scope_name: "Team Alpha",
	metric: "spend_rate",
	threshold: 5,
	comparison: "gte",
	cooldown_minutes: 30,
	status: "enabled",
	channels: [{ type: "webhook", webhook_id: "wh-1" }],
	created_at: "2026-01-01T00:00:00Z",
	updated_at: "2026-01-01T00:00:00Z",
	last_triggered_at: "2026-01-02T03:04:05Z",
	last_event_id: "ev-1",
	last_event_delivery_status: "delivered",
	last_event_delivery_summary: "failed",
	last_event_resolved_at: null,
	cooldown_until: "2999-01-01T00:00:00Z",
};

const neverFiredRule: AlertRule = {
	id: "rule-2",
	name: "Quiet rule",
	scope_type: "global",
	scope_id: "",
	metric: "budget_usage_percent",
	threshold: 80,
	comparison: "gte",
	cooldown_minutes: 60,
	status: "disabled",
	channels: [{ type: "webhook", webhook_id: "wh-2" }],
	created_at: "2026-01-01T00:00:00Z",
	updated_at: "2026-01-01T00:00:00Z",
};

describe("AlertRulesTable (Phase 8)", () => {
	beforeEach(() => {
		mocks.rulesResult = {
			data: { rules: [firedRule, neverFiredRule], total: 2, limit: 25, offset: 0 },
			isLoading: false,
			isFetching: false,
			error: undefined,
			refetch: vi.fn(),
		};
		mocks.filters = { search: "", status: "all", scope_type: "all", scope_id: "", offset: 0 };
		mocks.setFilters.mockReset();
		mocks.lastParams = undefined;
		mocks.updateRule.mockReset();
		mocks.updateRule.mockReturnValue({ unwrap: () => Promise.resolve({}) });
		mocks.toastSuccess.mockReset();
		mocks.toastError.mockReset();
	});

	it("renders readable scope/channel names, units, last trigger/delivery and cooldown", () => {
		render(<AlertRulesTable />);

		expect(screen.getByTestId("alerting-tabs")).toBeTruthy();
		expect(screen.getByTestId("alerting-tab-events").getAttribute("href")).toBe("/workspace/alerting/events");
		expect(screen.getByTestId("alerting-timezone-note").textContent).toBe("timezoneNote");

		const firedRow = screen.getByTestId("alerting-row-rule-1");
		expect(firedRow.textContent).toContain("Team Alpha");
		expect(firedRow.textContent).toContain("metric_spend_rate");
		expect(firedRow.textContent).toContain("5 USD/h");
		expect(firedRow.textContent).toContain("Ops Hook");
		expect(screen.getByTestId("alerting-cooldown-rule-1").textContent).toContain("cooldownActive");
		expect(screen.getByTestId("alerting-hit-rule-1").textContent).toBe("hitBefore");
		const delivery = screen.getByTestId("alerting-last-delivery-rule-1");
		expect(delivery.textContent).toContain("delivery_delivered");
		expect(delivery.textContent).toContain("deliveryResult_failed");

		expect(screen.getByTestId("alerting-last-triggered-rule-2").textContent).toBe("neverTriggered");
		expect(screen.getByTestId("alerting-row-channels-rule-2").textContent).toContain("Finance Hook");
	});

	it("quick-toggles rule status with a canonical upsert body", async () => {
		render(<AlertRulesTable />);
		fireEvent.click(screen.getByTestId("alerting-toggle-rule-1"));

		await waitFor(() => expect(mocks.updateRule).toHaveBeenCalledTimes(1));
		const arg = mocks.updateRule.mock.calls[0][0];
		expect(arg.id).toBe("rule-1");
		expect(arg.body).toEqual({
			name: "Team spend rate",
			scope_type: "team",
			scope_id: "team-1",
			metric: "spend_rate",
			threshold: 5,
			comparison: "gte",
			cooldown_minutes: 30,
			status: "disabled",
			channels: [{ type: "webhook", webhook_id: "wh-1" }],
		});
		expect(mocks.toastSuccess).toHaveBeenCalledWith("ruleDisabled");
	});

	it("shows a localized retryable error instead of an empty table when the list query fails", () => {
		const refetch = vi.fn();
		mocks.rulesResult = {
			data: undefined,
			isLoading: false,
			isFetching: false,
			error: new Error("Failed to list alert rules: db down"),
			refetch,
		};
		render(<AlertRulesTable />);

		const errorRow = screen.getByTestId("alerting-error");
		expect(errorRow.textContent).toContain("error_requestFailed");
		expect(errorRow.textContent).not.toContain("db down");
		expect(errorRow.getAttribute("title")).toContain("Failed to list alert rules");
		expect(screen.queryByText("empty")).toBeNull();
		fireEvent.click(screen.getByTestId("alerting-error-retry"));
		expect(refetch).toHaveBeenCalled();
	});

	it("reads scope_type/scope_id/search/status/offset from nuqs and clears scope_id", () => {
		mocks.filters = { search: "budget", status: "enabled", scope_type: "team", scope_id: "team-1", offset: 25 };
		render(<AlertRulesTable />);

		expect(mocks.lastParams).toMatchObject({
			limit: 25,
			offset: 25,
			scope_type: "team",
			scope_id: "team-1",
			status: "enabled",
		});
		fireEvent.click(screen.getByTestId("alerting-clear-scope-id"));
		expect(mocks.setFilters).toHaveBeenCalledWith({ scope_id: null, offset: null });
		fireEvent.click(screen.getByTestId("alerting-clear-filters"));
		expect(mocks.setFilters).toHaveBeenCalledWith({
			search: null,
			status: null,
			scope_type: null,
			scope_id: null,
			offset: null,
		});
	});
});