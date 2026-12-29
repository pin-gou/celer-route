// @vitest-environment jsdom
//
// Phase 9 — team member role assignment: the row role action opens a picker
// offering owner/admin/member; submitting owner PUTs role_in_team=owner, and a
// 409 from the server (last active owner guard) surfaces a readable toast.
import { describe, it, expect, vi, beforeEach } from "vitest";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import type { ReactNode } from "react";

const mocks = vi.hoisted(() => ({
	updateRole: vi.fn(),
	removeMember: vi.fn(),
	createInvitation: vi.fn(),
	toastSuccess: vi.fn(),
	toastError: vi.fn(),
	teamLoading: false,
	teamError: undefined as unknown,
	teamFetching: false,
	teamRefetch: vi.fn(),
	membersLoading: false,
	membersError: undefined as unknown,
	refetchMembers: vi.fn(),
	invitationsError: undefined as unknown,
	refetchInvitations: vi.fn(),
	membersList: [
		{
			id: "m-1",
			team_id: "team-1",
			user_id: "u-1",
			role_in_team: "member",
			status: "active",
			joined_at: "2026-01-01T00:00:00Z",
			email: "member@example.com",
			display_name: "Member One",
			user_status: "active",
		},
	],
	invitationsList: [] as Array<Record<string, unknown>>,
	users: [
		{
			id: "u-existing",
			email: "existing@example.com",
			display_name: "Existing User",
			status: "active",
			role: "member",
			last_login_at: null,
			created_at: "2026-01-01T00:00:00Z",
			updated_at: "2026-01-01T00:00:00Z",
		},
	],
}));

vi.mock("@/lib/store", () => ({
	useGetTeamQuery: () => ({
		data: mocks.teamLoading || mocks.teamError ? undefined : { team: { id: "team-1", name: "Team One" } },
		isLoading: mocks.teamLoading,
		isFetching: mocks.teamFetching,
		error: mocks.teamError,
		refetch: mocks.teamRefetch,
	}),
	useGetVirtualKeysQuery: () => ({ data: { virtual_keys: [] } }),
	useListTeamMembersQuery: () => ({
		data: mocks.membersError ? undefined : { members: mocks.membersList, total: mocks.membersList.length },
		isLoading: mocks.membersLoading,
		isError: !!mocks.membersError,
		error: mocks.membersError,
		refetch: mocks.refetchMembers,
	}),
	useListTeamInvitationsQuery: () => ({
		data: mocks.invitationsError
			? undefined
			: { invitations: mocks.invitationsList, total: mocks.invitationsList.length, limit: 50, offset: 0 },
		isLoading: false,
		isError: !!mocks.invitationsError,
		error: mocks.invitationsError,
		refetch: mocks.refetchInvitations,
	}),
	useListUsersQuery: (params?: { search?: string }, options?: { skip?: boolean }) => ({
		data:
			options?.skip || !params?.search
				? { users: [], total: 0, limit: 8, offset: 0 }
				: { users: mocks.users, total: mocks.users.length, limit: 8, offset: 0 },
		isFetching: false,
	}),
	useCreateTeamInvitationMutation: () => [mocks.createInvitation, { isLoading: false }],
	useRevokeTeamInvitationMutation: () => [vi.fn(), { isLoading: false }],
	useResendTeamInvitationMutation: () => [vi.fn(), { isLoading: false }],
	useUpdateTeamMemberRoleMutation: () => [mocks.updateRole, { isLoading: false }],
	useRemoveTeamMemberMutation: () => [mocks.removeMember, { isLoading: false }],
	// Consumed by the lazily-rendered MemberQuotaSheet module.
	useGetModelConfigsQuery: () => ({ data: { model_configs: [] }, isLoading: false }),
	useGetUserQuery: () => ({
		data: {
			user: { id: "u-1", email: "member@example.com", display_name: "Member One", status: "active", role: "member" },
			memberships: [],
			virtual_keys: [],
		},
		isLoading: false,
	}),
	useCreateModelConfigMutation: () => [vi.fn(), { isLoading: false }],
	useUpdateModelConfigMutation: () => [vi.fn(), { isLoading: false }],
	useDeleteModelConfigMutation: () => [vi.fn(), { isLoading: false }],
	getErrorMessage: (error: unknown) => {
		const message = (error as { data?: { error?: { message?: string } } })?.data?.error?.message;
		return message ?? String(error);
	},
}));

vi.mock("sonner", () => ({
	toast: {
		success: (...args: unknown[]) => mocks.toastSuccess(...args),
		error: (...args: unknown[]) => mocks.toastError(...args),
	},
}));

vi.mock("@tanstack/react-router", async () => {
	return {
		Link: ({
			to,
			params,
			search,
			children,
			...rest
		}: {
			to: string;
			params?: Record<string, string>;
			search?: Record<string, string | number | string[] | number[]>;
			children: ReactNode;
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
		useParams: () => ({ teamId: "team-1" }),
	};
});

vi.mock("react-i18next", async (importOriginal) => {
	const actual = await importOriginal<typeof import("react-i18next")>();
	const lookup: Record<string, string> = {
		"teams.role_owner": "Owner",
		"teams.role_admin": "Admin",
		"teams.role_member": "Member",
		"teams.memberAction.lastOwnerError": "Cannot demote the last active owner",
	};
	return {
		...actual,
		useTranslation: () => ({
			t: (key: string) => lookup[key] ?? key,
			i18n: { language: "en", options: { ns: [] }, services: {} },
		}),
		Trans: ({ children }: { children: ReactNode }) => children,
	};
});

import TeamMembersView from "@/app/workspace/governance/teams/$teamId/members/views/teamMembersView";

// Radix Select calls scrollIntoView when the option list opens; jsdom lacks it.
if (typeof Element !== "undefined" && !Element.prototype.scrollIntoView) {
	Element.prototype.scrollIntoView = () => {};
}

function openRolePicker() {
	render(<TeamMembersView />);
	fireEvent.keyDown(screen.getByTestId("team-member-actions-u-1"), { key: "ArrowDown" });
	fireEvent.click(screen.getByTestId("team-member-role-u-1"));
	return screen.getByTestId("team-member-role-dialog-u-1");
}

describe("TeamMembersView — role assignment", () => {
	beforeEach(() => {
		mocks.updateRole.mockReset();
		mocks.removeMember.mockReset();
		mocks.toastSuccess.mockReset();
		mocks.toastError.mockReset();
		mocks.teamLoading = false;
		mocks.teamError = undefined;
		mocks.teamFetching = false;
		mocks.teamRefetch.mockReset();
		mocks.membersLoading = false;
		mocks.membersError = undefined;
		mocks.refetchMembers.mockReset();
		mocks.invitationsError = undefined;
		mocks.refetchInvitations.mockReset();
		mocks.membersList = [
			{
				id: "m-1",
				team_id: "team-1",
				user_id: "u-1",
				role_in_team: "member",
				status: "active",
				joined_at: "2026-01-01T00:00:00Z",
				email: "member@example.com",
				display_name: "Member One",
				user_status: "active",
			},
		];
		mocks.invitationsList = [];
	});

	it("offers owner/admin/member and PUTs role_in_team=owner on selection", async () => {
		mocks.updateRole.mockReturnValue({ unwrap: () => Promise.resolve({ member: { role_in_team: "owner" } }) });
		openRolePicker();
		expect(screen.getByTestId("team-member-role-option-u-1-owner")).toBeTruthy();
		expect(screen.getByTestId("team-member-role-option-u-1-admin")).toBeTruthy();
		expect(screen.getByTestId("team-member-role-option-u-1-member")).toBeTruthy();

		fireEvent.click(screen.getByTestId("team-member-role-option-u-1-owner"));
		await waitFor(() => {
			expect(mocks.updateRole).toHaveBeenCalledWith({ teamID: "team-1", userID: "u-1", role_in_team: "owner" });
		});
		await waitFor(() => {
			expect(mocks.toastSuccess).toHaveBeenCalledWith("teams.memberAction.roleUpdated");
		});
	});

	it("labels the row quota action as applying across all teams", () => {
		render(<TeamMembersView />);
		const quota = screen.getByTestId("team-member-quota-u-1");
		expect(quota.getAttribute("title")).toBe("teams.memberQuota.scopeHintShort");
		expect(quota.getAttribute("aria-label")).toContain("teams.memberQuota.configureAria");
	});

	it("points the shared-key banner at the api-keys team create deep link instead of looping back", () => {
		render(<TeamMembersView />);
		expect(screen.getByTestId("team-members-shared-keys-banner")).toBeTruthy();
		const link = screen.getByTestId("team-members-shared-keys-banner-link");
		const url = new URL(link.getAttribute("href") ?? "", "http://localhost");
		expect(url.pathname).toBe("/workspace/config/api-keys");
		expect(url.searchParams.get("create")).toBe("1");
		expect(url.searchParams.get("owner")).toBe("team");
		expect(url.searchParams.get("team_id")).toBe("team-1");
		expect(url.searchParams.get("scope_team_id")).toBe("team-1");
	});

	it("offers owner in the invite sheet role selector", async () => {
		render(<TeamMembersView />);
		fireEvent.click(screen.getByTestId("team-members-invite"));
		expect(screen.getByTestId("team-members-invite-sheet")).toBeTruthy();
		const trigger = screen.getByTestId("team-members-invite-role");
		fireEvent.keyDown(trigger, { key: "ArrowDown" });
		const owners = await screen.findAllByText("Owner");
		expect(owners.length).toBeGreaterThan(0);
	});

	it("shows the readable last-owner guard toast when the server returns 409", async () => {
		mocks.updateRole.mockReturnValue({
			unwrap: () =>
				Promise.reject({
					status: 409,
					data: { error: { message: "Cannot demote the last active team owner; promote another member to owner first" } },
				}),
		});
		openRolePicker();
		fireEvent.click(screen.getByTestId("team-member-role-option-u-1-owner"));
		await waitFor(() => {
			expect(mocks.toastError).toHaveBeenCalledWith("Cannot demote the last active owner");
		});
	});
});

describe("TeamMembersView — T4 states, accessibility and responsive structure", () => {
	beforeEach(() => {
		mocks.teamLoading = false;
		mocks.teamError = undefined;
		mocks.teamFetching = false;
		mocks.teamRefetch.mockReset();
		mocks.membersLoading = false;
		mocks.membersError = undefined;
		mocks.refetchMembers.mockReset();
		mocks.invitationsError = undefined;
		mocks.refetchInvitations.mockReset();
		mocks.membersList = [
			{
				id: "m-1",
				team_id: "team-1",
				user_id: "u-1",
				role_in_team: "member",
				status: "active",
				joined_at: "2026-01-01T00:00:00Z",
				email: "member@example.com",
				display_name: "Member One",
				user_status: "active",
			},
		];
		mocks.invitationsList = [];
	});

	it("uses semantic headings, accessible icon labels, and table captions", () => {
		render(<TeamMembersView />);
		expect(screen.getByRole("heading", { level: 1 }).textContent).toBe("teams.membersTitle");
		expect(screen.getAllByRole("heading", { level: 2 }).length).toBeGreaterThanOrEqual(2);
		expect(screen.getByTestId("team-member-actions-u-1").getAttribute("aria-label")).toBe("teams.memberAction.actionsAria");
		expect(screen.getByTestId("team-member-actions-u-1").getAttribute("title")).toBe("teams.memberAction.actionsAria");
		expect(document.querySelectorAll("caption").length).toBe(2);
	});

	it("labels invite sheet controls and exposes full-width mobile sheets", () => {
		render(<TeamMembersView />);
		fireEvent.click(screen.getByTestId("team-members-invite"));
		const sheet = screen.getByTestId("team-members-invite-sheet");
		expect(sheet.className).toContain("w-full");
		expect(screen.getByTestId("team-members-invite-user-search").getAttribute("aria-describedby")).toBe("members-invite-user-search-hint");
		expect(screen.getByTestId("team-members-invite-role").getAttribute("id")).toBe("members-invite-role");
		const roleLabel = document.querySelector('label[for="members-invite-role"]');
		expect(roleLabel).toBeTruthy();
	});

	it("renders a page-shaped skeleton while the team is loading", () => {
		mocks.teamLoading = true;
		render(<TeamMembersView />);
		const loading = screen.getByTestId("team-members-loading");
		expect(loading.getAttribute("aria-busy")).toBe("true");
		expect(loading.querySelectorAll('[data-slot="skeleton"]').length).toBeGreaterThan(0);
	});

	it("uses the shared error page with a working retry button when the team fails to load", () => {
		mocks.teamError = new Error("boom");
		render(<TeamMembersView />);
		expect(screen.getByTestId("team-members-not-found")).toBeTruthy();
		fireEvent.click(screen.getByTestId("team-members-retry"));
		expect(mocks.teamRefetch).toHaveBeenCalledTimes(1);
		expect(screen.getByTestId("team-members-back-not-found").getAttribute("href")).toBe("/workspace/governance/teams/team-1");
	});

	it("renders unified member/invitation error rows with retry", () => {
		mocks.membersError = new Error("members boom");
		mocks.invitationsError = new Error("invitations boom");
		render(<TeamMembersView />);
		expect(screen.getByTestId("team-members-error").getAttribute("role")).toBe("alert");
		expect(screen.getByTestId("team-invitations-error").getAttribute("role")).toBe("alert");
		fireEvent.click(screen.getByTestId("team-members-list-retry"));
		fireEvent.click(screen.getByTestId("team-invitations-list-retry"));
		expect(mocks.refetchMembers).toHaveBeenCalledTimes(1);
		expect(mocks.refetchInvitations).toHaveBeenCalledTimes(1);
	});

	it("offers clear invite CTAs from the empty member and invitation tables", () => {
		mocks.membersList = [];
		render(<TeamMembersView />);
		expect(screen.getByTestId("team-members-empty-invite")).toBeTruthy();
		fireEvent.click(screen.getByTestId("team-invitations-empty-invite"));
		expect(screen.getByTestId("team-members-invite-sheet")).toBeTruthy();
	});

	it("uses the shared workspace width and wraps header actions on narrow screens", () => {
		render(<TeamMembersView />);
		const root = screen.getByTestId("team-members-team-1");
		expect(root.className).toContain("max-w-6xl");
		expect(root.className).toContain("p-6 md:p-8");
		expect(root.querySelector("header")?.className).toContain("flex-wrap");
		expect(document.body.textContent).toContain("teams.tableScrollHint");
	});
});