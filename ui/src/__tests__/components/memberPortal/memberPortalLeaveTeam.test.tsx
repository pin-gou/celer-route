// @vitest-environment jsdom
//
// Phase 3 (R4/R5) — member self-service leave team. Pins the portal row entry,
// the confirmation dialog (explains team-scoped keys are deactivated and cannot
// be restored from the member portal), the mutation call + refresh + toast on
// success, and surfacing the last-owner 409 error instead of pretending success.
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import type { ReactNode } from "react";

const mocks = vi.hoisted(() => ({
	leaveTeam: vi.fn(),
	refetch: vi.fn(),
	toastSuccess: vi.fn(),
	toastError: vi.fn(),
	me: {
		data: {
			user: {
				id: "u1",
				email: "u1@example.com",
				display_name: "User One",
				status: "active",
				role: "member",
				last_login_at: null,
				created_at: "",
				updated_at: "",
			},
			teams: [
				{ id: "team-1", name: "Team One", role: "owner" },
				{ id: "team-2", name: "Team Two", role: "member" },
			],
			is_admin: false,
		},
		isLoading: false,
		isFetching: false,
		isError: false,
		error: undefined as unknown,
		refetch: vi.fn(),
	},
}));

vi.mock("@/lib/store", () => ({
	useMemberMeQuery: () => ({ ...mocks.me, refetch: mocks.refetch }),
	useMemberLogoutMutation: () => [vi.fn().mockResolvedValue({}), { isLoading: false }],
	useLeaveMemberTeamMutation: () => [mocks.leaveTeam, { isLoading: false }],
	useSubmitKeyRequestMutation: () => [vi.fn().mockResolvedValue({}), { isLoading: false }],
	getErrorMessage: (error: unknown) => (error instanceof Error ? error.message : String(error)),
}));

vi.mock("@tanstack/react-router", () => {
	return {
		Link: ({ to, children, ...rest }: { to: string; children: ReactNode }) => (
			<a href={to} {...rest}>
				{children}
			</a>
		),
		useNavigate: () => vi.fn(),
	};
});

vi.mock("react-i18next", () => ({
	initReactI18next: { type: "3rdParty", init: () => {} },
	useTranslation: () => ({
		t: (key: string, opts?: Record<string, string>) => {
			const lookup: Record<string, string> = {
				"users.memberPortal.leaveTeam.action": "Leave team",
				"users.memberPortal.leaveTeam.title": "Leave {{name}}?",
				"users.memberPortal.leaveTeam.confirmDescription":
					"Leaving this team revokes your team access and deactivates your API keys scoped to this team.",
				"users.memberPortal.leaveTeam.confirm": "Leave team",
				"users.memberPortal.leaveTeam.confirming": "Leaving…",
				"users.memberPortal.leaveTeam.cancel": "Cancel",
				"users.memberPortal.leaveTeam.success": "You have left {{name}}.",
				"teams.role_owner": "Owner",
				"teams.role_member": "Member",
			};
			let out = lookup[key] ?? key;
			if (opts?.name) out = out.replace("{{name}}", opts.name);
			return out;
		},
		i18n: { language: "en", options: { ns: [] }, services: {} },
	}),
	Trans: ({ children }: { children: ReactNode }) => children,
}));

vi.mock("sonner", () => ({
	toast: { success: mocks.toastSuccess, error: mocks.toastError },
}));

import MemberPortalView from "@/app/member/home/views/memberPortalView";

describe("MemberPortalView — leave team", () => {
	beforeEach(() => {
		mocks.leaveTeam.mockReset();
		mocks.refetch.mockReset();
		mocks.toastSuccess.mockReset();
		mocks.toastError.mockReset();
	});

	it("renders a leave button per team without removing the existing team row testid", () => {
		render(<MemberPortalView />);
		expect(screen.getByTestId("member-team-team-1")).toBeTruthy();
		expect(screen.getByTestId("member-team-leave-team-1")).toBeTruthy();
		expect(screen.getByTestId("member-team-leave-team-2")).toBeTruthy();
	});

	it("asks for confirmation and does not call the mutation when cancelled", async () => {
		render(<MemberPortalView />);
		fireEvent.click(screen.getByTestId("member-team-leave-team-1"));

		const dialog = await screen.findByTestId("member-team-leave-dialog");
		expect(dialog.textContent).toContain("deactivates your API keys scoped to this team");
		expect(dialog.textContent).toContain("Team One");

		fireEvent.click(screen.getByTestId("member-team-leave-cancel"));
		await waitFor(() => {
			expect(screen.queryByTestId("member-team-leave-dialog")).toBeNull();
		});
		expect(mocks.leaveTeam).not.toHaveBeenCalled();
	});

	it("calls leaveMemberTeam on confirm, shows success toast and refreshes the profile", async () => {
		mocks.leaveTeam.mockReturnValue({
			unwrap: () => Promise.resolve({ message: "Left team", disabled_virtual_keys: ["vk-1"] }),
		});
		render(<MemberPortalView />);
		fireEvent.click(screen.getByTestId("member-team-leave-team-1"));

		const confirm = await screen.findByTestId("member-team-leave-confirm");
		fireEvent.click(confirm);

		await waitFor(() => {
			expect(mocks.leaveTeam).toHaveBeenCalledWith({ teamID: "team-1" });
		});
		await waitFor(() => {
			expect(mocks.toastSuccess).toHaveBeenCalledWith("You have left Team One.");
		});
		expect(mocks.refetch).toHaveBeenCalled();
		await waitFor(() => {
			expect(screen.queryByTestId("member-team-leave-dialog")).toBeNull();
		});
	});

	it("surfaces the last-owner 409 error via toast and keeps the member in the team", async () => {
		mocks.leaveTeam.mockReturnValue({
			unwrap: () => Promise.reject(new Error("Cannot remove the last active team owner; promote another member to owner first")),
		});
		render(<MemberPortalView />);
		fireEvent.click(screen.getByTestId("member-team-leave-team-1"));

		const confirm = await screen.findByTestId("member-team-leave-confirm");
		fireEvent.click(confirm);

		await waitFor(() => {
			expect(mocks.toastError).toHaveBeenCalledWith("Cannot remove the last active team owner; promote another member to owner first");
		});
		expect(mocks.toastSuccess).not.toHaveBeenCalled();
		expect(mocks.refetch).not.toHaveBeenCalled();
		expect(screen.getByTestId("member-team-team-1")).toBeTruthy();
	});
});