// @vitest-environment jsdom
//
// Phase 8 (S3) — team budget card states that budgets deduct at gateway actual
// cost rather than the standard-price team bill.
import { fireEvent, render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import type { ReactNode } from "react";

vi.mock("@/lib/store", () => ({
	useUpdateTeamMutation: () => [vi.fn(), { isLoading: false }],
	getErrorMessage: (e: unknown) => String(e),
}));

vi.mock("sonner", () => ({
	toast: { success: vi.fn(), error: vi.fn() },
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
		Trans: ({ children }: { children?: ReactNode }) => children,
	};
});

import TeamBudgetSection from "@/app/workspace/governance/teams/$teamId/views/teamBudgetSection";
import type { Team } from "@/lib/types/governance";

const team = {
	id: "team-1",
	name: "Team One",
	budgets: [{ id: "b-1", max_limit: 100, current_usage: 25, reset_duration: "1M" }],
} as unknown as Team;

describe("TeamBudgetSection — actual-cost boundary", () => {
	it("shows the actual-cost boundary next to the budget waterline", () => {
		render(<TeamBudgetSection team={team} />);

		expect(screen.getByTestId("team-budget-actual-boundary").textContent).toBe("teams.budget.actualCostBoundary");
		expect(screen.getByTestId("team-budget-row-b-1").textContent).toContain("$25");
	});

	it("offers read-only links to the team's recent alerts and budget forecast", () => {
		render(<TeamBudgetSection team={team} />);

		expect(screen.getByTestId("team-budget-row-b-1-alerts").getAttribute("href")).toBe(
			"/workspace/alerting/events?scope_type=team&scope_id=team-1",
		);
		expect(screen.getByTestId("team-budget-row-b-1-forecast").getAttribute("href")).toBe(
			"/workspace/reports/budget-forecast?team_id=team-1&budget_id=b-1",
		);
		expect(screen.getByTestId("team-budget-row-b-1-alerts").textContent).toContain("teams.budget.viewAlerts");
	});

	it("shows a direct edit CTA in the empty state that opens the budget sheet", () => {
		const emptyTeam = { id: "team-1", name: "Team One" } as unknown as Team;
		render(<TeamBudgetSection team={emptyTeam} />);

		expect(screen.getByRole("heading", { level: 2 }).textContent).toContain("teams.budget.title");
		const empty = screen.getByTestId("team-budget-empty");
		expect(empty.textContent).toContain("teams.budget.emptyHint");
		expect(screen.getByTestId("team-budget-empty-edit").className).toContain("bg-primary");
		expect(screen.getByTestId("team-budget-actual-boundary").parentElement?.className).toContain("text-sm");
		fireEvent.click(screen.getByTestId("team-budget-empty-edit"));
		expect(screen.getByTestId("team-budget-sheet").className).toContain("w-full");
		expect(screen.getByTestId("team-budget-sheet").querySelector('[data-testid="team-budget-save"]')).toBeTruthy();
	});
});