// @vitest-environment jsdom
//
// Phase 4 (S1) — "Create shared key" deep-links into the API keys create sheet
// with team ownership + team scope prefill query params.
//
// T1 — team detail is now a URL-driven tab landing: `?tab=` is shareable,
// legacy `#team-*` anchors map to the matching tab + canonicalize to `?tab=`,
// duplicate member entries collapse to one nav item, and the header keeps its
// back/copy affordances.
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import type { ReactNode } from "react";

const state = vi.hoisted(() => ({
	teamError: undefined as string | undefined,
	teamLoading: false,
	teamRefetch: vi.fn(),
	tabParam: null as string | null,
	setTab: vi.fn(),
	navigate: vi.fn(),
	pendingRequestsTotal: 0,
	updateTeam: vi.fn(),
	deleteTeam: vi.fn(),
	toastSuccess: vi.fn(),
	toastError: vi.fn(),
	sharedKeys: {
		data: { virtual_keys: [] as Array<{ id: string; name: string; team_id?: string; user_id?: string }> } as
			| { virtual_keys: Array<{ id: string; name: string; team_id?: string; user_id?: string }> }
			| undefined,
		isLoading: false,
		isError: false,
		error: undefined as unknown,
		refetch: vi.fn(),
	},
	unsafe: {
		data: { virtual_keys: [], count: 0, total_count: 0, limit: 100, offset: 0 } as
			| {
					virtual_keys: Array<{
						virtual_key_id: string;
						name: string;
						owner: string;
						team_id: string;
						team_name: string;
						affected_providers: string[];
						created_at: string;
						updated_at: string;
					}>;
					count: number;
					total_count: number;
					limit: number;
					offset: number;
					note?: string;
			  }
			| undefined,
		isLoading: false,
		isError: false,
		error: undefined as unknown,
	},
}));

vi.mock("@/lib/store", () => ({
	useGetTeamQuery: () => ({
		data: state.teamLoading || state.teamError ? undefined : { team: { id: "team-1", name: "Team One" } },
		isLoading: state.teamLoading,
		isFetching: false,
		error: state.teamError,
		refetch: state.teamRefetch,
	}),
	useGetVirtualKeysQuery: () => state.sharedKeys,
	useGetUnsafeTeamVirtualKeysQuery: () => ({ refetch: vi.fn(), ...state.unsafe }),
	useListAllKeyRequestsQuery: () => ({
		data: { key_requests: [], total: state.pendingRequestsTotal, limit: 1, offset: 0 },
		isLoading: false,
		isError: false,
	}),
	useUpdateTeamMutation: () => [state.updateTeam, { isLoading: false }],
	useDeleteTeamMutation: () => [state.deleteTeam, { isLoading: false }],
	useGetCustomersQuery: () => ({ data: { customers: [] }, isLoading: false }),
	getErrorMessage: () => "x",
}));

vi.mock("@/lib/rbac", () => ({
	RbacResource: { Governance: "governance" },
	RbacOperation: { View: "view", Create: "create", Update: "update", Delete: "delete" },
	useRbac: () => true,
}));

vi.mock("sonner", () => ({
	toast: {
		success: (...args: unknown[]) => state.toastSuccess(...args),
		error: (...args: unknown[]) => state.toastError(...args),
	},
}));

vi.mock("@tanstack/react-router", () => ({
	useParams: () => ({ teamId: "team-1" }),
	useNavigate: () => state.navigate,
	Link: ({
		to,
		search,
		params,
		children,
		...rest
	}: {
		to: string;
		search?: Record<string, string | number | string[] | number[]>;
		params?: Record<string, string>;
		children?: ReactNode;
	}) => {
		const resolved = to.replace(/\$\w+/g, (k) => params?.[k.slice(1)] ?? k);
		const query = search
			? `?${new URLSearchParams(
					Object.entries(search).map(([key, value]) => [key, Array.isArray(value) ? value.join(",") : String(value)]),
				).toString()}`
			: "";
		return (
			<a href={`${resolved}${query}`} {...rest}>
				{children}
			</a>
		);
	},
}));

vi.mock("nuqs", async (importOriginal) => {
	const actual = await importOriginal<typeof import("nuqs")>();
	const React = await import("react");
	return {
		...actual,
		useQueryState: (key: string) => {
			if (key !== "tab") return [null, vi.fn()];
			const [value, setValue] = React.useState<string | null>(state.tabParam);
			const setTab = (next: string | null, opts?: unknown) => {
				state.setTab(next, opts);
				state.tabParam = next;
				setValue(next);
			};
			return [value, setTab];
		},
	};
});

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
		Trans: ({ children }: { children: ReactNode }) => children,
	};
});

vi.mock("@/app/workspace/governance/teams/$teamId/views/teamBudgetSection", () => ({
	default: ({ team }: { team: { id: string } }) => <div data-testid={`team-budget-stub-${team.id}`} />,
}));
vi.mock("@/app/workspace/governance/teams/$teamId/views/teamOverviewSection", () => ({
	default: ({ teamId }: { teamId: string }) => <div data-testid={`team-overview-stub-${teamId}`} />,
}));
vi.mock("@/app/workspace/governance/teams/$teamId/views/teamMemberUsageSection", () => ({
	default: ({ teamId }: { teamId: string }) => <div data-testid={`team-member-usage-stub-${teamId}`} />,
}));
vi.mock("@/app/workspace/governance/teams/$teamId/views/teamModelPoliciesSection", () => ({
	default: ({ teamID, onDirtyChange }: { teamID: string; onDirtyChange?: (dirty: boolean) => void }) => (
		<div data-testid={`team-model-policies-stub-${teamID}`}>
			<button type="button" data-testid="team-model-policies-mark-dirty" onClick={() => onDirtyChange?.(true)}>
				mark dirty
			</button>
		</div>
	),
}));
vi.mock("@/app/workspace/governance/teams/$teamId/views/teamPricingProfileSection", () => ({
	default: ({ teamId }: { teamId: string }) => <div data-testid={`team-pricing-profile-stub-${teamId}`} />,
}));

import TeamDetailView, {
	TEAM_DETAIL_HASH_TO_TAB,
	TEAM_DETAIL_TABS,
	legacyHashToTab,
} from "@/app/workspace/governance/teams/$teamId/views/teamDetailView";

describe("TeamDetailView — shared key deep link", () => {
	beforeEach(() => {
		state.teamError = undefined;
		state.teamLoading = false;
		state.teamRefetch.mockReset();
		state.tabParam = null;
		state.setTab.mockClear();
		state.navigate.mockClear();
		state.pendingRequestsTotal = 0;
		state.updateTeam.mockReset();
		state.deleteTeam.mockReset();
		state.toastSuccess.mockReset();
		state.toastError.mockReset();
		window.history.replaceState({}, "", "/workspace/governance/teams/team-1");
		document.title = "celer-route";
		state.sharedKeys = {
			data: { virtual_keys: [] },
			isLoading: false,
			isError: false,
			error: undefined,
			refetch: vi.fn(),
		};
		state.unsafe = {
			data: { virtual_keys: [], count: 0, total_count: 0, limit: 100, offset: 0 },
			isLoading: false,
			isError: false,
			error: undefined,
		};
	});

	it("links Create shared key to api-keys with team create prefill params", () => {
		state.tabParam = "shared-keys";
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
		state.tabParam = "shared-keys";
		render(<TeamDetailView />);
		expect(screen.getByTestId("team-shared-keys-budget-notice").textContent).toContain("teams.sharedKeys.budgetNotice");
	});

	it("offers a create action when shared keys already exist, while keeping the configure links", () => {
		state.tabParam = "shared-keys";
		state.sharedKeys = {
			data: { virtual_keys: [{ id: "vk-1", name: "Team Shared", team_id: "team-1" }] },
			isLoading: false,
			isError: false,
			error: undefined,
			refetch: vi.fn(),
		};
		render(<TeamDetailView />);

		expect(screen.queryByTestId("team-shared-keys-empty")).toBeNull();
		expect(screen.getByTestId("team-shared-key-vk-1").textContent).toContain("teams.sharedKeys.configure");
		const link = screen.getByTestId("team-shared-keys-new");
		const url = new URL(link.getAttribute("href") ?? "", "http://localhost");
		expect(url.pathname).toBe("/workspace/config/api-keys");
		expect(url.searchParams.get("create")).toBe("1");
		expect(url.searchParams.get("owner")).toBe("team");
		expect(url.searchParams.get("team_id")).toBe("team-1");
		expect(url.searchParams.get("scope_team_id")).toBe("team-1");
	});

	it("shows a retry action when shared keys fail to load", () => {
		state.tabParam = "shared-keys";
		const refetch = vi.fn();
		state.sharedKeys = {
			data: undefined,
			isLoading: false,
			isError: true,
			error: new Error("boom"),
			refetch,
		};
		render(<TeamDetailView />);

		expect(screen.getByTestId("team-shared-keys-error")).toBeTruthy();
		fireEvent.click(screen.getByTestId("team-shared-keys-retry"));
		expect(refetch).toHaveBeenCalledTimes(1);
	});

	it("points the back arrow and error-state back action at the teams list", () => {
		const { unmount } = render(<TeamDetailView />);
		expect(screen.getByTestId("team-detail-back").getAttribute("href")).toBe("/workspace/governance/teams");
		expect(screen.getByTestId("team-detail-back").getAttribute("aria-label")).toBe("teams.back");
		expect(document.title).toContain("Team One");
		unmount();
		expect(document.title).toBe("celer-route");

		state.teamError = "boom";
		render(<TeamDetailView />);
		expect(screen.getByTestId("team-detail-back-redirect").getAttribute("href")).toBe("/workspace/governance/teams");
	});

	it("replaces the quick-link card with tabs and keeps one members entry", () => {
		render(<TeamDetailView />);

		expect(screen.getByTestId("team-detail-tab-overview").getAttribute("data-state")).toBe("active");
		expect(screen.getByTestId("team-member-usage-stub-team-1")).toBeTruthy();
		expect(screen.queryByTestId("team-detail-quick-links")).toBeNull();

		const membersLinks = screen
			.getAllByRole("link")
			.filter((link) => link.getAttribute("href") === "/workspace/governance/teams/team-1/members");
		expect(membersLinks).toHaveLength(1);
		expect(membersLinks[0].getAttribute("data-testid")).toBe("team-detail-manage-members");
		expect(membersLinks[0].textContent).toBe("teams.tabs.members");
		expect(screen.queryByTestId("team-detail-link-members")).toBeNull();

		expect(screen.getByTestId("team-detail-link-key-requests").getAttribute("href")).toBe(
			"/workspace/governance/key-requests?team_id=team-1&status=pending",
		);
		expect(screen.getAllByRole("tab").map((tab) => tab.getAttribute("data-testid"))).toEqual([
			"team-detail-tab-overview",
			"team-detail-tab-model-policies",
			"team-detail-tab-budget",
			"team-detail-tab-shared-keys",
			"team-detail-tab-pricing-profile",
		]);
	});

	it("adds a copy control beside the team id", () => {
		render(<TeamDetailView />);
		const copyButton = screen.getByTestId("team-detail-copy-id");
		expect(copyButton.tagName).toBe("BUTTON");
		expect(copyButton.getAttribute("aria-label")).toBe("teams.copyTeamId");
		expect(screen.getByTestId("team-detail-more-actions").getAttribute("aria-label")).toBe("teams.moreActions");
		expect(screen.getByRole("heading", { level: 1 }).textContent).toBe("Team One");
		expect(screen.getByRole("tablist").getAttribute("aria-label")).toBe("teams.tabs.label");
	});

	it("renders a page-shaped skeleton while the team is loading", () => {
		state.teamLoading = true;
		render(<TeamDetailView />);
		const loading = screen.getByTestId("team-detail-loading");
		expect(loading.getAttribute("aria-busy")).toBe("true");
		expect(loading.querySelectorAll('[data-slot="skeleton"]').length).toBeGreaterThan(0);
	});

	it("uses the shared error page with a working retry button when the team fails to load", () => {
		state.teamError = "boom";
		render(<TeamDetailView />);
		expect(screen.getByTestId("team-detail-error")).toBeTruthy();
		expect(screen.getByTestId("team-detail-back-redirect").getAttribute("href")).toBe("/workspace/governance/teams");
		fireEvent.click(screen.getByTestId("team-detail-retry"));
		expect(state.teamRefetch).toHaveBeenCalledTimes(1);
	});

	it("uses the shared team workspace width and wraps header/tabs on narrow screens", () => {
		render(<TeamDetailView />);
		const root = screen.getByTestId("team-detail-team-1");
		expect(root.className).toContain("max-w-6xl");
		expect(root.className).toContain("p-6 md:p-8");
		expect(screen.getByTestId("team-detail-tabs").querySelector('[data-slot="tabs-list"]')?.className).toContain("flex-wrap");
	});

	it("renders the shared-keys loading skeleton in the shared keys tab", () => {
		state.tabParam = "shared-keys";
		state.sharedKeys = {
			data: undefined,
			isLoading: true,
			isError: false,
			error: undefined,
			refetch: vi.fn(),
		};
		render(<TeamDetailView />);
		const loading = screen.getByTestId("team-shared-keys-loading");
		expect(loading.querySelectorAll('[data-slot="skeleton"]').length).toBeGreaterThan(0);
	});

	it("writes the active tab to the tab search param and swaps the visible section", () => {
		render(<TeamDetailView />);
		expect(screen.getByTestId("team-member-usage-stub-team-1")).toBeTruthy();
		expect(screen.queryByTestId("team-pricing-profile-stub-team-1")).toBeNull();

		fireEvent.mouseDown(screen.getByTestId("team-detail-tab-pricing-profile"));

		expect(state.setTab).toHaveBeenCalled();
		expect(state.setTab.mock.calls[0][0]).toBe("pricing-profile");
		expect(screen.getByTestId("team-detail-tab-pricing-profile").getAttribute("data-state")).toBe("active");
		expect(screen.getByTestId("team-pricing-profile-stub-team-1")).toBeTruthy();
		expect(screen.queryByTestId("team-member-usage-stub-team-1")).toBeNull();
	});

	it("asks before leaving a dirty model-policies tab and discards only after confirmation", () => {
		render(<TeamDetailView />);

		fireEvent.mouseDown(screen.getByTestId("team-detail-tab-model-policies"));
		expect(state.setTab.mock.calls.at(-1)?.[0]).toBe("model-policies");
		fireEvent.click(screen.getByTestId("team-model-policies-mark-dirty"));

		fireEvent.mouseDown(screen.getByTestId("team-detail-tab-budget"));
		expect(screen.getByTestId("team-detail-unsaved-dialog")).toBeTruthy();
		expect(screen.getByTestId("team-detail-tab-model-policies").getAttribute("data-state")).toBe("active");
		expect(state.setTab).toHaveBeenCalledTimes(1);

		fireEvent.click(screen.getByTestId("team-detail-unsaved-stay"));
		expect(screen.queryByTestId("team-detail-unsaved-dialog")).toBeNull();
		expect(screen.getByTestId("team-detail-tab-model-policies").getAttribute("data-state")).toBe("active");

		fireEvent.mouseDown(screen.getByTestId("team-detail-tab-budget"));
		fireEvent.click(screen.getByTestId("team-detail-unsaved-discard"));
		expect(state.setTab.mock.calls.at(-1)?.[0]).toBe("budget");
		expect(screen.getByTestId("team-detail-tab-budget").getAttribute("data-state")).toBe("active");

		// The manage-members link is also guarded while the policies tab is dirty.
		fireEvent.mouseDown(screen.getByTestId("team-detail-tab-model-policies"));
		fireEvent.click(screen.getByTestId("team-model-policies-mark-dirty"));
		fireEvent.click(screen.getByTestId("team-detail-manage-members"));
		expect(screen.getByTestId("team-detail-unsaved-dialog")).toBeTruthy();
		fireEvent.click(screen.getByTestId("team-detail-unsaved-discard"));
		expect(state.navigate).toHaveBeenCalledWith({
			to: "/workspace/governance/teams/$teamId/members",
			params: { teamId: "team-1" },
		});
	});

	it("falls back to overview for an unknown tab query value", () => {
		state.tabParam = "not-a-tab";
		render(<TeamDetailView />);
		expect(screen.getByTestId("team-detail-tab-overview").getAttribute("data-state")).toBe("active");
		expect(screen.getByTestId("team-member-usage-stub-team-1")).toBeTruthy();
	});

	it.each(TEAM_DETAIL_TABS)("selects the %s tab directly from the ?tab= deep link", (tab) => {
		state.tabParam = tab;
		render(<TeamDetailView />);
		expect(screen.getByTestId(`team-detail-tab-${tab}`).getAttribute("data-state")).toBe("active");
		expect(screen.getByTestId(`team-detail-tab-content-${tab}`)).toBeTruthy();
	});

	it("exposes all legacy hash mappings for direct resolution tests", () => {
		expect(TEAM_DETAIL_TABS).toEqual(["overview", "model-policies", "budget", "shared-keys", "pricing-profile"]);
		expect(legacyHashToTab("#team-model-policies")).toBe("model-policies");
		expect(legacyHashToTab("#team-shared-keys")).toBe("shared-keys");
		expect(legacyHashToTab("#team-member-usage")).toBe("overview");
		expect(legacyHashToTab("#team-pricing-profile")).toBe("pricing-profile");
		expect(legacyHashToTab("#team-budget-section")).toBe("budget");
		expect(legacyHashToTab("#team-budget")).toBe("budget");
		expect(Object.values(TEAM_DETAIL_HASH_TO_TAB)).toEqual(
			expect.arrayContaining(["overview", "model-policies", "budget", "shared-keys", "pricing-profile"]),
		);
	});

	it.each([
		["#team-model-policies", "model-policies"],
		["#team-shared-keys", "shared-keys"],
		["#team-member-usage", "overview"],
		["#team-budget-section", "budget"],
		["#team-budget", "budget"],
		["#team-pricing-profile", "pricing-profile"],
	])("maps legacy hash %s to the %s tab and rewrites it to the tab search param", (hash, tab) => {
		window.history.replaceState({}, "", `/workspace/governance/teams/team-1${hash}`);
		const { unmount } = render(<TeamDetailView />);

		expect(screen.getByTestId(`team-detail-tab-${tab}`).getAttribute("data-state")).toBe("active");
		expect(state.navigate).toHaveBeenCalled();
		const nav = state.navigate.mock.calls.at(-1)?.[0] as {
			hash?: string;
			replace?: boolean;
			search?: (prev: Record<string, unknown>) => Record<string, unknown>;
		};
		expect(nav.hash).toBe("");
		expect(nav.replace).toBe(true);
		expect(nav.search?.({ keep: "1" })).toEqual({ keep: "1", tab });
		unmount();
	});

	it("shows a read-only risk notice with count and edit deep link when unsafe keys exist", () => {
		state.tabParam = "shared-keys";
		state.unsafe = {
			data: {
				virtual_keys: [
					{
						virtual_key_id: "vk-unsafe",
						name: "Unsafe team key",
						owner: "team",
						team_id: "team-1",
						team_name: "Team One",
						affected_providers: ["openai", "anthropic"],
						created_at: "2026-01-01T00:00:00Z",
						updated_at: "2026-01-01T00:00:00Z",
					},
				],
				count: 1,
				total_count: 1,
				limit: 100,
				offset: 0,
			},
			isLoading: false,
			isError: false,
			error: undefined,
		};
		render(<TeamDetailView />);

		const notice = screen.getByTestId("team-shared-keys-unsafe-notice");
		expect(notice.textContent).toContain("teams.sharedKeys.unsafeNoticeTitle:1");
		const link = screen.getByTestId("team-shared-keys-unsafe-link-vk-unsafe");
		const href = link.getAttribute("href") ?? "";
		const url = new URL(href, "http://localhost");
		expect(url.pathname).toBe("/workspace/config/api-keys");
		expect(url.searchParams.get("selected_vk")).toBe("vk-unsafe");
		expect(url.searchParams.get("edit")).toBe("1");
		expect(screen.getByTestId("team-shared-keys")).toBeTruthy();
	});

	it("does not disguise an unsafe-check failure as a clean team", () => {
		state.tabParam = "shared-keys";
		state.unsafe = {
			data: undefined,
			isLoading: false,
			isError: true,
			error: new Error("boom"),
		};
		render(<TeamDetailView />);

		expect(screen.getByTestId("team-shared-keys-unsafe-error")).toBeTruthy();
		expect(screen.queryByTestId("team-shared-keys-unsafe-notice")).toBeNull();
	});

	it("shows a loading placeholder while the unsafe check is in flight", () => {
		state.tabParam = "shared-keys";
		state.unsafe = {
			data: undefined,
			isLoading: true,
			isError: false,
			error: undefined,
		};
		render(<TeamDetailView />);

		expect(screen.getByTestId("team-shared-keys-unsafe-loading")).toBeTruthy();
	});

	it("renders the overview section above member usage and labels pending member requests", () => {
		state.pendingRequestsTotal = 3;
		render(<TeamDetailView />);
		expect(screen.getByTestId("team-overview-stub-team-1")).toBeTruthy();
		expect(screen.getByTestId("team-member-usage-stub-team-1")).toBeTruthy();
		const requestLink = screen.getByTestId("team-detail-link-key-requests");
		expect(requestLink.textContent).toBe("teams.pendingKeyRequests:3");
		expect(requestLink.getAttribute("href")).toBe("/workspace/governance/key-requests?team_id=team-1&status=pending");
	});

	it("exposes edit and delete actions in the team header menu", async () => {
		state.updateTeam.mockReturnValue({ unwrap: () => Promise.resolve({}) });
		state.deleteTeam.mockReturnValue({ unwrap: () => Promise.resolve({}) });
		render(<TeamDetailView />);

		fireEvent.keyDown(screen.getByTestId("team-detail-more-actions"), { key: "ArrowDown" });
		fireEvent.click(screen.getByTestId("team-detail-action-edit"));
		const nameInput = await screen.findByTestId("teams-form-name");
		fireEvent.change(nameInput, { target: { value: "Renamed Team" } });
		fireEvent.click(screen.getByTestId("teams-form-submit"));
		await waitFor(() => {
			expect(state.updateTeam).toHaveBeenCalledWith({
				teamId: "team-1",
				data: { name: "Renamed Team", customer_id: "" },
			});
		});
		expect(state.toastSuccess).toHaveBeenCalledWith("teams.updateSuccess");

		fireEvent.keyDown(screen.getByTestId("team-detail-more-actions"), { key: "ArrowDown" });
		fireEvent.click(screen.getByTestId("team-detail-action-delete"));
		fireEvent.click(await screen.findByTestId("teams-delete-confirm"));
		await waitFor(() => {
			expect(state.deleteTeam).toHaveBeenCalledWith("team-1");
		});
		expect(state.toastSuccess).toHaveBeenCalledWith("teams.deleteSuccess");
		expect(state.navigate).toHaveBeenCalledWith({ to: "/workspace/governance/teams" });
	});
});