// @vitest-environment jsdom
//
// Phase 4 (S1) — "Create shared key" deep-links into the API keys create sheet
// with team ownership + team scope prefill query params.
import { render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import type { ReactNode } from "react";

vi.mock("@/lib/store", () => ({
	useGetTeamQuery: () => ({
		data: { team: { id: "team-1", name: "Team One" } },
		isLoading: false,
		error: undefined,
	}),
	useGetVirtualKeysQuery: () => ({ data: { virtual_keys: [] }, isLoading: false, isError: false, error: undefined }),
	getErrorMessage: () => "x",
}));

vi.mock("@tanstack/react-router", () => ({
	useParams: () => ({ teamId: "team-1" }),
	Link: ({
		to,
		search,
		params,
		children,
		...rest
	}: {
		to: string;
		search?: Record<string, string>;
		params?: Record<string, string>;
		children?: ReactNode;
	}) => {
		const resolved = to.replace(/\$\w+/g, (k) => params?.[k.slice(1)] ?? k);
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
			t: (key: string) => key,
			i18n: { language: "en", options: { ns: [] }, services: {} },
		}),
		Trans: ({ children }: { children: ReactNode }) => children,
	};
});

vi.mock("@/app/workspace/governance/teams/$teamId/views/teamBudgetSection", () => ({ default: () => null }));
vi.mock("@/app/workspace/governance/teams/$teamId/views/teamMemberUsageSection", () => ({ default: () => null }));
vi.mock("@/app/workspace/governance/teams/$teamId/views/teamModelPoliciesSection", () => ({ default: () => null }));

import TeamDetailView from "@/app/workspace/governance/teams/$teamId/views/teamDetailView";

describe("TeamDetailView — shared key deep link", () => {
	it("links Create shared key to api-keys with team create prefill params", () => {
		render(<TeamDetailView />);
		const link = screen.getByTestId("team-shared-keys-create");
		const href = link.getAttribute("href") ?? "";
		const url = new URL(href, "http://localhost");
		expect(url.pathname).toBe("/workspace/config/api-keys");
		expect(url.searchParams.get("create")).toBe("1");
		expect(url.searchParams.get("owner")).toBe("team");
		expect(url.searchParams.get("team_id")).toBe("team-1");
		expect(url.searchParams.get("scope_team_id")).toBe("team-1");
	});

	it("clarifies that template budgets/rate limits are not copied to member-derived keys", () => {
		render(<TeamDetailView />);
		expect(screen.getByTestId("team-shared-keys-budget-notice").textContent).toContain("teams.sharedKeys.budgetNotice");
	});
});