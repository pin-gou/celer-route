// @vitest-environment jsdom
//
// J4 — member team-invitation inbox. Pins the list rendering (team/role/
// inviter/status/expiry + no token), confirm dialogs for accept/decline,
// success banner links (setup guide / home / team workspace for managers) and
// the notification link whitelist acceptance for /member/invitations.
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import type { ReactNode } from "react";

const mocks = vi.hoisted(() => ({
	accept: vi.fn(),
	decline: vi.fn(),
	refetch: vi.fn(),
	toastSuccess: vi.fn(),
	toastError: vi.fn(),
	list: {
		data: {
			invitations: [
				{
					id: "inv-1",
					team_id: "team-1",
					team_name: "Platform",
					role_in_team: "admin",
					inviter: { display_name: "Owner Name", kind: "member" },
					status: "pending",
					actionable: true,
					can_accept: true,
					can_decline: true,
					created_at: "2026-12-26T00:00:00Z",
					expires_at: "2026-12-31T00:00:00Z",
				},
			],
			total: 1,
			pending_count: 1,
			limit: 100,
			offset: 0,
		},
		isLoading: false,
		isFetching: false,
		isError: false,
		error: undefined as unknown,
	},
}));

vi.mock("@/lib/store", () => ({
	useListMemberInvitationsQuery: () => ({ ...mocks.list, refetch: mocks.refetch }),
	useAcceptMemberInvitationMutation: () => [mocks.accept, { isLoading: false }],
	useDeclineMemberInvitationMutation: () => [mocks.decline, { isLoading: false }],
	getErrorMessage: (error: unknown) => (error instanceof Error ? error.message : String(error)),
}));

vi.mock("@tanstack/react-router", () => ({
	Link: ({ to, params, children, ...rest }: { to: string; params?: Record<string, string>; children?: ReactNode }) => {
		let href = to;
		if (params) {
			for (const [key, value] of Object.entries(params)) {
				href = href.replace(`$${key}`, value);
			}
		}
		return (
			<a href={href} {...rest}>
				{children}
			</a>
		);
	},
}));

vi.mock("react-i18next", () => ({
	initReactI18next: { type: "3rdParty", init: () => {} },
	useTranslation: () => ({
		t: (key: string, opts?: Record<string, unknown>) => {
			let out = key;
			if (opts) {
				for (const [k, v] of Object.entries(opts)) {
					out = out.split(`{{${k}}}`).join(String(v));
				}
			}
			return out;
		},
		i18n: { language: "en", options: { ns: [] }, services: {} },
	}),
	Trans: ({ children }: { children: ReactNode }) => children,
}));

vi.mock("sonner", () => ({
	toast: { success: mocks.toastSuccess, error: mocks.toastError },
}));

import MemberInvitationsView from "@/app/member/invitations/views/memberInvitationsView";
import { safeInternalNotificationLink } from "@/lib/utils/notifications";

describe("MemberInvitationsView", () => {
	beforeEach(() => {
		mocks.accept.mockReset();
		mocks.decline.mockReset();
		mocks.refetch.mockReset();
		mocks.toastSuccess.mockReset();
		mocks.toastError.mockReset();
		mocks.list.isError = false;
		mocks.list.error = undefined;
		mocks.list.data = {
			invitations: [
				{
					id: "inv-1",
					team_id: "team-1",
					team_name: "Platform",
					role_in_team: "admin",
					inviter: { display_name: "Owner Name", kind: "member" },
					status: "pending",
					actionable: true,
					can_accept: true,
					can_decline: true,
					created_at: "2026-12-26T00:00:00Z",
					expires_at: "2026-12-31T00:00:00Z",
				},
			],
			total: 1,
			pending_count: 1,
			limit: 100,
			offset: 0,
		};
	});

	it("renders pending invitation details without any token", () => {
		render(<MemberInvitationsView />);
		expect(screen.getByTestId("member-invitations-pending-count").textContent).toContain("pendingCount");
		expect(screen.getByTestId("member-invitation-team-inv-1").textContent).toBe("Platform");
		expect(screen.getByTestId("member-invitation-role-inv-1").textContent).toContain("teams.role_admin");
		expect(screen.getByTestId("member-invitation-inviter-inv-1").textContent).toBe("Owner Name");
		expect(screen.getByTestId("member-invitation-status-inv-1").textContent).toContain("teams.inviteStatus_pending");
		expect(screen.getByTestId("member-invitation-accept-inv-1")).toBeTruthy();
		expect(screen.getByTestId("member-invitation-decline-inv-1")).toBeTruthy();
		expect(document.body.textContent ?? "").not.toMatch(/token/i);
	});

	it("confirms accept, refreshes, and offers setup guide / home / team workspace links", async () => {
		mocks.accept.mockReturnValue({
			unwrap: () =>
				Promise.resolve({
					message: "Invitation accepted",
					team_id: "team-1",
					team_name: "Platform",
					role_in_team: "admin",
					existing_account: true,
					accepted_via: "member_session",
				}),
		});
		render(<MemberInvitationsView />);
		fireEvent.click(screen.getByTestId("member-invitation-accept-inv-1"));
		expect(await screen.findByTestId("member-invitation-accept-dialog")).toBeTruthy();
		fireEvent.click(screen.getByTestId("member-invitation-accept-confirm"));

		await waitFor(() => {
			expect(mocks.accept).toHaveBeenCalledWith("inv-1");
		});
		await waitFor(() => {
			expect(mocks.toastSuccess).toHaveBeenCalled();
		});
		expect(mocks.refetch).toHaveBeenCalled();
		await waitFor(() => {
			expect(screen.getByTestId("member-invitations-accepted")).toBeTruthy();
		});
		expect(screen.getByTestId("member-invitations-accepted-setup-guide").getAttribute("href")).toBe("/member/setup-guide");
		expect(screen.getByTestId("member-invitations-accepted-keys").getAttribute("href")).toBe("/member/keys");
		expect(screen.getByTestId("member-invitations-accepted-requests").getAttribute("href")).toBe("/member/requests");
		expect(screen.getByTestId("member-invitations-accepted-models").getAttribute("href")).toBe("/member/models");
		expect(screen.getByTestId("member-invitations-accepted-home").getAttribute("href")).toBe("/member/home");
		expect(screen.getByTestId("member-invitations-accepted-team-workspace").getAttribute("href")).toBe("/member/teams/team-1");
	});

	it("confirms decline and refreshes the list", async () => {
		mocks.decline.mockReturnValue({
			unwrap: () => Promise.resolve({ message: "Invitation declined", team_id: "team-1", status: "declined" }),
		});
		render(<MemberInvitationsView />);
		fireEvent.click(screen.getByTestId("member-invitation-decline-inv-1"));
		expect(await screen.findByTestId("member-invitation-decline-dialog")).toBeTruthy();
		fireEvent.click(screen.getByTestId("member-invitation-decline-confirm"));
		await waitFor(() => {
			expect(mocks.decline).toHaveBeenCalledWith("inv-1");
		});
		await waitFor(() => {
			expect(mocks.toastSuccess).toHaveBeenCalled();
		});
		expect(mocks.refetch).toHaveBeenCalled();
	});

	it("shows a localized unavailable state for expired/processed rows", () => {
		mocks.list.data = {
			invitations: [
				{
					id: "inv-exp",
					team_id: "team-1",
					team_name: "Platform",
					role_in_team: "member",
					inviter: { display_name: "", kind: "unknown" },
					status: "expired",
					actionable: false,
					can_accept: false,
					can_decline: false,
					created_at: "2026-12-20T00:00:00Z",
					expires_at: "2026-12-25T00:00:00Z",
				},
			],
			total: 1,
			pending_count: 0,
			limit: 100,
			offset: 0,
		};
		render(<MemberInvitationsView />);
		expect(screen.getByTestId("member-invitation-unavailable-inv-exp").textContent).toBe("memberInvitations.unavailableAction");
		expect(screen.queryByTestId("member-invitation-accept-inv-exp")).toBeNull();
		expect(screen.getByTestId("member-invitation-inviter-inv-exp").textContent).toBe("memberInvitations.unknownInviter");
	});

	it("shows the error state with retry", () => {
		mocks.list.isError = true;
		mocks.list.error = new Error("boom");
		mocks.list.data = { invitations: [], total: 0, pending_count: 0, limit: 100, offset: 0 };
		render(<MemberInvitationsView />);
		expect(screen.getByTestId("member-invitations-error")).toBeTruthy();
		fireEvent.click(screen.getByTestId("member-invitations-retry"));
		expect(mocks.refetch).toHaveBeenCalled();
	});
});

describe("safeInternalNotificationLink — member invitations", () => {
	it("allows the fixed member invitations inbox path", () => {
		expect(safeInternalNotificationLink("/member/invitations")).toBe("/member/invitations");
	});

	it("still rejects tokens, queries and external links", () => {
		expect(safeInternalNotificationLink("/member/invitations?token=abc")).toBeNull();
		expect(safeInternalNotificationLink("https://evil.example/member/invitations")).toBeNull();
		expect(safeInternalNotificationLink("//evil.example/member/invitations")).toBeNull();
	});
});