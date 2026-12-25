// @vitest-environment jsdom
//
// Phase 9 (R11) — budget forecast shows budget owner attribution, filters by
// scope/team through nuqs, and never defaults a missing risk level to "low".
import { fireEvent, render, screen } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import type { Budget } from "@/lib/types/governance";
import type { BudgetProjectionResponse } from "@/lib/store/apis/reportsApi";

const mocks = vi.hoisted(() => ({
	budgets: [] as Budget[],
	projections: {} as Record<string, BudgetProjectionResponse>,
	filters: { scope: "", team_id: "" },
	setFilters: vi.fn(),
}));

vi.mock("@/lib/store", () => ({
	useGetBudgetsQuery: () => ({
		data: { budgets: mocks.budgets, count: mocks.budgets.length },
		isLoading: false,
		isError: false,
		error: undefined,
		refetch: vi.fn(),
		isFetching: false,
	}),
	useGetBudgetProjectionQuery: (budgetId: string) => ({
		data: mocks.projections[budgetId],
		isLoading: false,
		isError: false,
		error: undefined,
	}),
	getErrorMessage: (e: unknown) => String(e),
}));

vi.mock("nuqs", async (importOriginal) => {
	const actual = await importOriginal<typeof import("nuqs")>();
	return {
		...actual,
		useQueryStates: () => [mocks.filters, mocks.setFilters],
	};
});

vi.mock("@/components/entitySelectors/teamSelector", () => ({
	TeamSelector: ({ value, onChange }: { value: string; onChange: (value: string) => void }) => (
		<button type="button" data-testid="mock-team-selector" onClick={() => onChange("team-1")}>
			{value || "none"}
		</button>
	),
}));

vi.mock("react-i18next", () => ({
	useTranslation: () => ({
		t: (key: string, opts?: Record<string, unknown>) => (opts && opts.count !== undefined ? `${key}:${opts.count}` : key),
	}),
}));

import BudgetForecastView from "@/app/workspace/reports/budget-forecast/views/budgetForecastView";

const teamBudget: Budget = {
	id: "b-team",
	max_limit: 100,
	reset_duration: "1d",
	current_usage: 60,
	last_reset: "2026-09-01T00:00:00Z",
	owner_type: "team",
	owner_id: "team-1",
	owner_name: "Team One",
	scope: "team",
};

const vkBudget: Budget = {
	id: "b-vk",
	max_limit: 50,
	reset_duration: "1d",
	current_usage: 10,
	last_reset: "2026-09-01T00:00:00Z",
	owner_type: "virtual_key",
	owner_id: "vk-1",
	owner_name: "Key One",
	scope: "virtual_key",
};

const unassignedBudget: Budget = {
	id: "b-free",
	max_limit: 10,
	reset_duration: "1d",
	current_usage: 0,
	last_reset: "2026-09-01T00:00:00Z",
	owner_type: "unassigned",
	scope: "unassigned",
};

function projection(id: string): BudgetProjectionResponse {
	return {
		budget_id: id,
		used_amount: 60,
		max_amount: 100,
		usage_percent: 60,
		risk_level: "",
		has_projection: false,
		reason: "no snapshots",
	};
}

describe("BudgetForecastView Phase 9", () => {
	beforeEach(() => {
		mocks.budgets = [teamBudget, vkBudget, unassignedBudget];
		mocks.projections = {
			"b-team": projection("b-team"),
			"b-vk": projection("b-vk"),
			"b-free": projection("b-free"),
		};
		mocks.filters = { scope: "", team_id: "" };
		mocks.setFilters.mockReset();
	});

	it("renders owner attribution and never defaults a missing risk to low", () => {
		render(<BudgetForecastView />);

		expect(screen.getByTestId("budget-forecast-owner-b-team").textContent).toBe("Team One");
		expect(screen.getByTestId("budget-forecast-scope-b-team").textContent).toBe("budgetForecast.owner_team");
		expect(screen.getByTestId("budget-forecast-owner-b-vk").textContent).toBe("Key One");
		expect(screen.getByTestId("budget-forecast-scope-b-vk").textContent).toBe("budgetForecast.owner_virtual_key");
		expect(screen.getByTestId("budget-forecast-owner-b-free").textContent).toBe("budgetForecast.owner_unassigned");
		expect(screen.getByTestId("budget-forecast-scope-b-free").textContent).toBe("budgetForecast.owner_unassigned");

		expect(screen.getByTestId("budget-forecast-risk-b-team").textContent).toBe("cost.risk.unknown");
		expect(screen.getByTestId("budget-forecast-risk-b-team").textContent).not.toBe("cost.risk.low");
	});

	it("filters budgets by scope and team preset via nuqs and clears filters", () => {
		mocks.filters = { scope: "team", team_id: "team-1" };
		render(<BudgetForecastView />);

		expect(screen.getByTestId("budget-forecast-row-b-team")).toBeTruthy();
		expect(screen.queryByTestId("budget-forecast-row-b-vk")).toBeNull();
		expect(screen.queryByTestId("budget-forecast-row-b-free")).toBeNull();

		fireEvent.click(screen.getByTestId("budget-forecast-clear-filters"));
		expect(mocks.setFilters).toHaveBeenCalledWith({ scope: null, team_id: null });
	});

	it("updates the team filter through the shared team selector and shows filtered empty state", () => {
		mocks.filters = { scope: "customer", team_id: "" };
		render(<BudgetForecastView />);

		expect(screen.getByTestId("budget-forecast-filtered-empty")).toBeTruthy();
		fireEvent.click(screen.getByTestId("mock-team-selector"));
		expect(mocks.setFilters).toHaveBeenCalledWith({ team_id: "team-1" });
	});
});