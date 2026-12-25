// @vitest-environment jsdom
//
// Phase 5 (S3) — member usage page team visibility. Pins the read-only team
// shared budget section (waterline, progress bar, reset window, empty states)
// and the 402/403 explanation hints without touching the personal quota card.
import { render, screen } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import type { ReactNode } from "react";

const mocks = vi.hoisted(() => ({
	usage: {
		data: {
			user_id: "u-1",
			email: "u1@example.com",
			last_login_at: null,
			usage: {
				vk_count: 1,
				period_start: "2026-12-01T00:00:00Z",
				period_end: "2026-12-25T00:00:00Z",
				total_cost: 3.25,
				prompt_tokens: 100,
				completion_tokens: 50,
				total_tokens: 150,
				request_count: 4,
			},
		},
		isLoading: false,
		isError: false,
		error: undefined as unknown,
		refetch: vi.fn(),
		isFetching: false,
	},
	keys: {
		data: { virtual_keys: [], count: 1 },
		isLoading: false,
	},
	quota: {
		data: {
			user_id: "u-1",
			note: "",
			scopes: [
				{
					model_config_id: "mc-1",
					model_name: "*",
					provider: null,
					budgets: [{ id: "b-personal", max_limit: 50, reset_duration: "1M", current_usage: 12 }],
				},
			],
			team_scopes: [
				{
					team_id: "team-1",
					team_name: "Team One",
					budgets: [
						{
							id: "b-team-1",
							max_limit: 100,
							current_usage: 25,
							reset_duration: "1M",
							last_reset: "2026-12-01T00:00:00Z",
						},
					],
					rate_limit: null,
				},
				{ team_id: "team-2", team_name: "Team Two", budgets: [] },
			],
		},
		isLoading: false,
		isError: false,
	},
}));

vi.mock("@/lib/store", () => ({
	useMemberUsageQuery: () => mocks.usage,
	useMemberVirtualKeysQuery: () => mocks.keys,
	useMemberQuotaQuery: () => mocks.quota,
	getErrorMessage: (error: unknown) => (error instanceof Error ? error.message : String(error)),
}));

const lookup: Record<string, string> = {
	"users.memberUsage.totalCost": "Actual cost (gateway)",
	"users.memberUsage.totalCostHint": "Gateway actual cost this month; budgets use actual cost.",
	"users.memberUsage.actualBoundary": "Budgets and quotas use the gateway's actual cost (actual).",
	"users.memberUsage.teamBudgetTitle": "Team shared budget",
	"users.memberUsage.teamBudgetSubtitle": "Read-only waterline of each active team's shared budget",
	"users.memberUsage.teamBudgetEmpty": "No active team with a shared budget yet.",
	"users.memberUsage.teamBudgetNoBudgets": "This team has no shared budget configured yet.",
	"users.memberUsage.teamBudgetBlocked402Hint": "Requests may fail with 402 when your team's shared budget is exhausted.",
	"users.memberUsage.teamBudgetBlocked403Hint": "Requests may fail with 403 when the team's model policy blocks the model.",
};

vi.mock("react-i18next", () => ({
	initReactI18next: { type: "3rdParty", init: () => {} },
	useTranslation: () => ({
		t: (key: string, options?: Record<string, unknown>) => {
			if (lookup[key]) return lookup[key];
			if (options && typeof options.defaultValue === "string") return options.defaultValue;
			return key;
		},
		i18n: { language: "en", options: { ns: [] }, services: {} },
	}),
	Trans: ({ children }: { children: ReactNode }) => children,
}));

import MyUsageView from "@/app/member/usage/views/myUsageView";

describe("MyUsageView — team shared budget visibility", () => {
	beforeEach(() => {
		mocks.quota.data.team_scopes = [
			{
				team_id: "team-1",
				team_name: "Team One",
				budgets: [
					{
						id: "b-team-1",
						max_limit: 100,
						current_usage: 25,
						reset_duration: "1M",
						last_reset: "2026-12-01T00:00:00Z",
					},
				],
				rate_limit: null,
			},
			{ team_id: "team-2", team_name: "Team Two", budgets: [] },
		] as typeof mocks.quota.data.team_scopes;
	});

	it("renders each active team's budget waterline, reset window and 402/403 hints", () => {
		render(<MyUsageView />);

		expect(screen.getByTestId("member-team-budget-section")).toBeTruthy();
		expect(screen.getByTestId("member-team-budget-team-team-1").textContent).toContain("Team One");

		const budget = screen.getByTestId("member-team-budget-team-1-b-team-1");
		expect(budget.textContent).toContain("$25.00 / $100.00");
		expect(budget.textContent).toContain("Monthly");
		const bar = budget.querySelector("div.bg-primary");
		expect(bar).toBeTruthy();
		expect((bar as HTMLElement).style.width).toBe("25%");

		expect(screen.getByTestId("member-team-budget-empty-team-2").textContent).toBe("This team has no shared budget configured yet.");
		expect(screen.getByTestId("member-team-budget-402-hint").textContent).toContain("402");
		expect(screen.getByTestId("member-team-budget-403-hint").textContent).toContain("403");

		// Existing personal quota card stays intact alongside the team section.
		expect(screen.getByTestId("member-quota-section")).toBeTruthy();
		expect(screen.getByTestId("member-quota-usage").textContent).toContain("$12.00 / $50.00");
	});

	it("marks spend, quotas and team budgets as gateway actual cost without exposing standard bills", () => {
		render(<MyUsageView />);

		expect(screen.getByTestId("member-usage-actual-boundary").textContent).toBe(
			"Budgets and quotas use the gateway's actual cost (actual).",
		);
		expect(screen.getAllByText("Actual cost (gateway)").length).toBeGreaterThan(0);
		const bodyText = screen.getByTestId("member-usage").textContent ?? "";
		expect(bodyText).not.toContain("cost_actual");
		expect(bodyText).not.toContain("cost_standard");
		expect(bodyText).not.toContain("delta");
	});

	it("shows an explanatory empty state when the member has no active team budgets", () => {
		mocks.quota.data.team_scopes = [];
		render(<MyUsageView />);

		expect(screen.getByTestId("member-team-budget-none").textContent).toBe("No active team with a shared budget yet.");
	});
});