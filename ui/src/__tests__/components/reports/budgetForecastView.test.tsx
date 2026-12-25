// @vitest-environment jsdom
//
// Phase 9 (R11) — budget forecast shows budget owner attribution, filters by
// scope/team through nuqs, and never defaults a missing risk level to "low".
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import type { ReactNode } from "react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import type { Budget } from "@/lib/types/governance";
import type { BudgetProjectionResponse } from "@/lib/store/apis/reportsApi";

const mocks = vi.hoisted(() => ({
	budgets: [] as Budget[],
	projections: {} as Record<string, BudgetProjectionResponse>,
	filters: { scope: "", team_id: "", budget_id: "" },
	setFilters: vi.fn(),
	sampleNow: vi.fn(),
	toastSuccess: vi.fn(),
	toastError: vi.fn(),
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
	useSnapshotBudgetsNowMutation: () => [mocks.sampleNow, { isLoading: false }],
	getErrorMessage: (e: unknown) => String(e),
}));

vi.mock("sonner", () => ({
	toast: { success: (arg: unknown) => mocks.toastSuccess(arg), error: (arg: unknown) => mocks.toastError(arg) },
}));

vi.mock("@tanstack/react-router", () => ({
	Link: ({ to, search, children, ...rest }: { to?: string; search?: Record<string, string>; children?: ReactNode }) => {
		const query = search ? `?${new URLSearchParams(search).toString()}` : "";
		return (
			<a href={`${to ?? ""}${query}`} {...rest}>
				{children}
			</a>
		);
	},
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
		mocks.filters = { scope: "", team_id: "", budget_id: "" };
		mocks.setFilters.mockReset();
		mocks.sampleNow.mockReset();
		mocks.sampleNow.mockReturnValue({ unwrap: () => Promise.resolve({ status: "queued", job_id: "job-1", kind: "budget_snapshot" }) });
		mocks.toastSuccess.mockReset();
		mocks.toastError.mockReset();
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
		mocks.filters = { scope: "team", team_id: "team-1", budget_id: "" };
		render(<BudgetForecastView />);

		expect(screen.getByTestId("budget-forecast-row-b-team")).toBeTruthy();
		expect(screen.queryByTestId("budget-forecast-row-b-vk")).toBeNull();
		expect(screen.queryByTestId("budget-forecast-row-b-free")).toBeNull();

		fireEvent.click(screen.getByTestId("budget-forecast-clear-filters"));
		expect(mocks.setFilters).toHaveBeenCalledWith({ scope: null, team_id: null, budget_id: null });
	});

	it("supports the budget_id deep link filter from the rule detail page", () => {
		mocks.filters = { scope: "", team_id: "", budget_id: "b-vk" };
		render(<BudgetForecastView />);

		expect(screen.getByTestId("budget-forecast-row-b-vk")).toBeTruthy();
		expect(screen.queryByTestId("budget-forecast-row-b-team")).toBeNull();
	});

	it("updates the team filter through the shared team selector and shows filtered empty state", () => {
		mocks.filters = { scope: "customer", team_id: "", budget_id: "" };
		render(<BudgetForecastView />);

		expect(screen.getByTestId("budget-forecast-filtered-empty")).toBeTruthy();
		fireEvent.click(screen.getByTestId("mock-team-selector"));
		expect(mocks.setFilters).toHaveBeenCalledWith({ team_id: "team-1" });
	});

	it("samples budgets now and displays the queued job status", async () => {
		render(<BudgetForecastView />);
		fireEvent.click(screen.getByTestId("budget-forecast-sample-now"));
		await waitFor(() => expect(mocks.sampleNow).toHaveBeenCalledTimes(1));
		const status = await screen.findByTestId("budget-forecast-sample-status");
		expect(status.textContent).toContain("budgetForecast.sampleStatus · job-1");
		expect(status.textContent).toContain("job-1");
		expect(mocks.toastSuccess).toHaveBeenCalledWith("budgetForecast.sampleQueued");
	});

	it("shows freshness (sample count, last sampled, stale warning), localized reason_code and linked alert links", () => {
		mocks.projections = {
			"b-team": {
				budget_id: "b-team",
				used_amount: 60,
				max_amount: 100,
				usage_percent: 60,
				risk_level: "medium",
				has_projection: false,
				reason: "raw backend reason",
				reason_code: "non_positive_rate",
				sampled_at: "2020-01-01T00:00:00Z",
				sample_count: 4,
			},
			"b-vk": projection("b-vk"),
			"b-free": projection("b-free"),
		};
		render(<BudgetForecastView />);

		expect(screen.getByTestId("budget-forecast-no-projection-b-team").textContent).toBe("budgetForecast.reason_non_positive_rate");
		expect(screen.getByTestId("budget-forecast-samples-b-team").textContent).toContain("budgetForecast.sampleCount:4");
		expect(screen.getByTestId("budget-forecast-sampled-b-team").textContent).toContain("budgetForecast.lastSampled");
		expect(screen.getByTestId("budget-forecast-stale-b-team").textContent).toBe("budgetForecast.staleWarning");
		expect(screen.getByTestId("budget-forecast-alerts-b-team").getAttribute("href")).toContain(
			"/workspace/alerting/events?scope_type=team&scope_id=team-1",
		);
		expect(screen.getByTestId("budget-forecast-rules-b-team").getAttribute("href")).toContain(
			"/workspace/alerting?scope_type=team&scope_id=team-1",
		);
	});
});