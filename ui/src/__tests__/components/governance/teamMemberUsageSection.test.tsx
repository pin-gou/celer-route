// @vitest-environment jsdom
//
// Phase 8 (S3) — team member usage card knows its cost numbers are gateway
// actual cost and does not present them as a standard-price team bill.
//
// T3 — zero-usage members collapse by default, the card links to the filtered
// team logs view, and the error state can retry the query.
import { fireEvent, render, screen } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import type { ReactNode } from "react";

const mocks = vi.hoisted(() => ({
	members: [] as Array<{
		user_id: string;
		display_name?: string;
		email?: string;
		role_in_team?: string;
	}>,
	rows: [] as Array<{ id: string; name?: string; requests?: number; tokens?: number; cost?: number }>,
	isError: false,
	isLoading: false,
	refetch: vi.fn(),
}));

vi.mock("@/lib/store", () => ({
	useListTeamMembersQuery: () => ({ data: { members: mocks.members } }),
	useGetCostByMemberQuery: () => ({
		data: mocks.isError || mocks.isLoading ? undefined : { rows: mocks.rows },
		isLoading: mocks.isLoading,
		isError: mocks.isError,
		error: undefined,
		refetch: mocks.refetch,
	}),
	getErrorMessage: (e: unknown) => String(e),
}));

vi.mock("@tanstack/react-router", () => ({
	Link: ({
		to,
		search,
		children,
		...rest
	}: {
		to: string;
		search?: Record<string, string | number | string[] | number[]>;
		children?: ReactNode;
	}) => {
		const query = search
			? `?${new URLSearchParams(
					Object.entries(search).map(([key, value]) => [key, Array.isArray(value) ? value.join(",") : String(value)]),
				).toString()}`
			: "";
		return (
			<a href={`${to}${query}`} {...rest}>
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

import TeamMemberUsageSection from "@/app/workspace/governance/teams/$teamId/views/teamMemberUsageSection";

function resetMocks() {
	mocks.members = [{ user_id: "user-1", display_name: "Alice", email: "alice@example.com", role_in_team: "member" }];
	mocks.rows = [{ id: "user-1", requests: 2, tokens: 1500, cost: 5 }];
	mocks.isError = false;
	mocks.isLoading = false;
	mocks.refetch.mockReset();
}

describe("TeamMemberUsageSection — actual-cost boundary", () => {
	beforeEach(resetMocks);

	it("labels member spend as gateway actual cost and keeps standard billing out of the table", () => {
		render(<TeamMemberUsageSection teamId="team-1" />);

		expect(screen.getByTestId("team-member-usage-window-note").textContent).toBe("teams.memberUsage.windowNote");
		expect(screen.getByTestId("team-member-usage-actual-boundary").textContent).toBe("teams.memberUsage.actualCostBoundary");
		const row = screen.getByTestId("team-member-usage-row-user-1");
		expect(row.textContent).toContain("Alice");
		expect(row.textContent).toContain("$5.00");
		expect(row.textContent).not.toContain("cost_actual");
		expect(row.textContent).not.toContain("delta");
	});

	it("links to the full team usage view with the team filter", () => {
		render(<TeamMemberUsageSection teamId="team-1" />);

		const link = screen.getByTestId("team-member-usage-view-logs");
		expect(link.getAttribute("href")).toBe("/workspace/logs?team_ids=team-1");
	});

	it("hides zero-usage members by default and lets the admin expand them, keeping former members grouped", () => {
		mocks.members = [
			{ user_id: "user-1", display_name: "Alice", role_in_team: "member" },
			{ user_id: "user-2", display_name: "Bob", role_in_team: "member" },
		];
		mocks.rows = [
			{ id: "user-1", requests: 2, tokens: 1500, cost: 5 },
			{ id: "former-1", name: "Former User", requests: 1, tokens: 100, cost: 1 },
		];
		render(<TeamMemberUsageSection teamId="team-1" />);

		expect(screen.getByTestId("team-member-usage-row-user-1")).toBeTruthy();
		expect(screen.queryByTestId("team-member-usage-row-user-2")).toBeNull();
		expect(screen.getByTestId("team-member-usage-former")).toBeTruthy();
		expect(screen.getByTestId("team-member-usage-row-former-1")).toBeTruthy();

		const toggle = screen.getByTestId("team-member-usage-zero-toggle");
		expect(toggle.getAttribute("aria-expanded")).toBe("false");
		expect(toggle.textContent).toContain("teams.memberUsage.showZeroMembers");
		fireEvent.click(toggle);
		expect(screen.getByTestId("team-member-usage-row-user-2")).toBeTruthy();
		expect(screen.getByTestId("team-member-usage-zero-toggle").getAttribute("aria-expanded")).toBe("true");
		expect(screen.getByTestId("team-member-usage-zero-toggle").textContent).toContain("teams.memberUsage.hideZeroMembers");

		fireEvent.click(screen.getByTestId("team-member-usage-zero-toggle"));
		expect(screen.queryByTestId("team-member-usage-row-user-2")).toBeNull();
	});

	it("offers a retry action when usage data fails to load", () => {
		mocks.isError = true;
		render(<TeamMemberUsageSection teamId="team-1" />);

		const errorState = screen.getByTestId("team-member-usage-unavailable");
		expect(errorState.getAttribute("role")).toBe("alert");
		fireEvent.click(screen.getByTestId("team-member-usage-retry"));
		expect(mocks.refetch).toHaveBeenCalledTimes(1);
	});

	it("T4: shows a skeleton while loading and an empty state with a next-step CTA", () => {
		mocks.isLoading = true;
		const { unmount } = render(<TeamMemberUsageSection teamId="team-1" />);
		expect(screen.getByTestId("team-member-usage-loading").querySelectorAll('[data-slot="skeleton"]').length).toBeGreaterThan(0);
		unmount();

		mocks.isLoading = false;
		mocks.rows = [];
		render(<TeamMemberUsageSection teamId="team-1" />);
		const empty = screen.getByTestId("team-member-usage-empty");
		expect(empty.textContent).toContain("teams.memberUsage.empty");
		expect(screen.getByTestId("team-member-usage-empty-logs").getAttribute("href")).toBe("/workspace/logs?team_ids=team-1");
	});

	it("T4: uses a semantic heading, accessible table caption, and narrow-screen scroll hint", () => {
		render(<TeamMemberUsageSection teamId="team-1" />);
		expect(screen.getByRole("heading", { level: 2 }).textContent).toContain("teams.memberUsage.title");
		expect(document.querySelector("caption")?.textContent).toBe("teams.memberUsage.title");
		expect(document.body.textContent).toContain("teams.tableScrollHint");
		expect(screen.getByTestId("team-member-usage-calculation").querySelector("summary")?.className).toContain("text-sm");
	});
});