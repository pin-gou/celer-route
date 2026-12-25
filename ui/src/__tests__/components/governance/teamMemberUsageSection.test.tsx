// @vitest-environment jsdom
//
// Phase 8 (S3) — team member usage card knows its cost numbers are gateway
// actual cost and does not present them as a standard-price team bill.
import { render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import type { ReactNode } from "react";

vi.mock("@/lib/store", () => ({
	useListTeamMembersQuery: () => ({
		data: {
			members: [
				{
					user_id: "user-1",
					display_name: "Alice",
					email: "alice@example.com",
					role_in_team: "member",
				},
			],
		},
	}),
	useGetCostByMemberQuery: () => ({
		data: {
			rows: [{ id: "user-1", requests: 2, tokens: 1500, cost: 5 }],
		},
		isLoading: false,
		isError: false,
		error: undefined,
	}),
	getErrorMessage: (e: unknown) => String(e),
}));

vi.mock("react-i18next", async (importOriginal) => {
	const actual = await importOriginal<typeof import("react-i18next")>();
	return {
		...actual,
		useTranslation: () => ({
			t: (key: string) => key,
			i18n: { language: "en", options: { ns: [] }, services: {} },
		}),
		Trans: ({ children }: { children?: ReactNode }) => children,
	};
});

import TeamMemberUsageSection from "@/app/workspace/governance/teams/$teamId/views/teamMemberUsageSection";

describe("TeamMemberUsageSection — actual-cost boundary", () => {
	it("labels member spend as gateway actual cost and keeps standard billing out of the table", () => {
		render(<TeamMemberUsageSection teamId="team-1" />);

		expect(screen.getByTestId("team-member-usage-actual-boundary").textContent).toBe("teams.memberUsage.actualCostBoundary");
		const row = screen.getByTestId("team-member-usage-row-user-1");
		expect(row.textContent).toContain("Alice");
		expect(row.textContent).toContain("$5.00");
		expect(row.textContent).not.toContain("cost_actual");
		expect(row.textContent).not.toContain("delta");
	});
});