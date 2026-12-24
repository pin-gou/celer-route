// @vitest-environment jsdom
//
// Phase 4 (S2) — the member quota sheet must explain that the quota applies
// across all teams and show the member's active teams (name + role), so admins
// do not mistake it for a per-team cap.
import { render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import type { ReactNode } from "react";

vi.mock("@/lib/store", () => ({
	useGetModelConfigsQuery: () => ({
		data: {
			model_configs: [
				{
					id: "mc-1",
					model_name: "*",
					scope: "user",
					scope_id: "u-1",
					budgets: [{ id: "b-1", max_limit: 100, reset_duration: "1M" }],
				},
			],
		},
		isLoading: false,
	}),
	useGetUserQuery: () => ({
		data: {
			user: { id: "u-1", email: "u1@example.com", display_name: "User One", status: "active", role: "member" },
			memberships: [
				{ team_id: "team-1", team_name: "Team One", role_in_team: "owner", status: "active", joined_at: "" },
				{ team_id: "team-2", team_name: "Team Two", role_in_team: "admin", status: "active", joined_at: "" },
				{ team_id: "team-3", team_name: "Gone Team", role_in_team: "member", status: "removed", joined_at: "" },
			],
			virtual_keys: [],
		},
		isLoading: false,
	}),
	useCreateModelConfigMutation: () => [vi.fn(), { isLoading: false }],
	useUpdateModelConfigMutation: () => [vi.fn(), { isLoading: false }],
	useDeleteModelConfigMutation: () => [vi.fn(), { isLoading: false }],
	getErrorMessage: () => "x",
}));

vi.mock("sonner", () => ({
	toast: { success: vi.fn(), error: vi.fn() },
}));

vi.mock("react-i18next", async (importOriginal) => {
	const actual = await importOriginal<typeof import("react-i18next")>();
	return {
		...actual,
		useTranslation: () => ({
			t: (key: string) => key,
			i18n: { language: "en", options: { ns: [] }, services: {} },
		}),
		Trans: ({ children }: { children: ReactNode }) => children,
	};
});

import MemberQuotaSheet from "@/app/workspace/governance/teams/$teamId/members/views/memberQuotaSheet";

describe("MemberQuotaSheet — cross-team scope", () => {
	it("explains the cross-team scope and lists only active memberships with roles", () => {
		render(
			<MemberQuotaSheet
				member={{
					id: "m-1",
					team_id: "team-1",
					user_id: "u-1",
					role_in_team: "member",
					status: "active",
					joined_at: "",
					email: "u1@example.com",
					display_name: "User One",
				}}
				open
				onOpenChange={vi.fn()}
			/>,
		);

		expect(screen.getByTestId("member-quota-sheet")).toBeTruthy();
		expect(screen.getByTestId("member-quota-scope-note").textContent).toContain("teams.memberQuota.crossTeamScope");

		const teamOne = screen.getByTestId("member-quota-team-team-1");
		expect(teamOne.textContent).toContain("Team One");
		expect(teamOne.textContent).toContain("teams.role_owner");

		const teamTwo = screen.getByTestId("member-quota-team-team-2");
		expect(teamTwo.textContent).toContain("Team Two");
		expect(teamTwo.textContent).toContain("teams.role_admin");

		expect(screen.queryByTestId("member-quota-team-team-3")).toBeNull();
	});
});