// @vitest-environment jsdom
//
// Phase 8 (S3) — team budget card states that budgets deduct at gateway actual
// cost rather than the standard-price team bill.
import { render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import type { ReactNode } from "react";

vi.mock("@/lib/store", () => ({
	useUpdateTeamMutation: () => [vi.fn(), { isLoading: false }],
	getErrorMessage: (e: unknown) => String(e),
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
});