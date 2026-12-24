// @vitest-environment jsdom
//
// Pins the /member/home Quick Actions contract: every Quick Action is an
// enabled Link whose href points at the matching member sub-route —
// /member/keys, /member/usage, /member/setup-guide, /member/requests — and
// the account card renders localized role/status values instead of raw keys.
// The unauthenticated redirect-to-/member auth gate is exercised separately
// by the Playwright route-mount smoke at tests/e2e/features/member-portal/.
import { describe, it, expect, vi } from "vitest";
import { render, screen } from "@testing-library/react";
import type { ReactNode } from "react";

// Mock the RTK Query hooks the portal view consumes so the
// component renders without an active store.
vi.mock("@/lib/store", () => ({
	useMemberMeQuery: () => ({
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
			teams: [{ id: "t1", name: "Team One", role: "member" }],
			is_admin: false,
		},
		isLoading: false,
		isError: false,
		error: undefined,
		refetch: () => {},
		isFetching: false,
	}),
	useMemberLogoutMutation: () => [vi.fn().mockResolvedValue({}), { isLoading: false }],
	useLeaveMemberTeamMutation: () => [vi.fn().mockResolvedValue({}), { isLoading: false }],
	useSubmitKeyRequestMutation: () => [vi.fn().mockResolvedValue({}), { isLoading: false }],
	getErrorMessage: () => "x",
}));

// react-i18next must return predictable labels for our assertions.
vi.mock("react-i18next", () => ({
	initReactI18next: { type: "3rdParty", init: () => {} },
	useTranslation: () => ({
		t: (key: string) => {
			const lookup: Record<string, string> = {
				"users.memberPortal.keyRequests": "Key requests",
				"users.memberPortal.requests": "My requests",
				"users.memberPortal.usage": "Usage",
				"users.memberPortal.setupGuide": "Setup guide",
				"users.memberPortal.signOut": "Sign out",
				"users.memberPortal.welcome": "Welcome, {{name}}",
				"users.memberPortal.teams": "Teams",
				"users.memberPortal.teamsCount_other": "{{count}} teams",
				"users.memberPortal.noTeams": "You are not a member of any team yet.",
				"users.memberPortal.account": "Account",
				"users.memberPortal.status": "Status",
				"users.memberPortal.role": "Role",
				"users.memberPortal.lastLogin": "Last login",
				"users.memberPortal.never": "Never",
				"users.memberPortal.quickActions": "Quick actions",
				"users.memberPortal.quickActionsHint": "…",
				"users.memberPortal.leaveTeam.action": "Leave team",
				"users.memberPortal.status_active": "Active",
				"users.memberPortal.status_pending": "Pending",
				"users.memberPortal.status_disabled": "Disabled",
				role_admin: "Admin",
				role_member: "Member",
				role_owner: "Owner",
				"users.memberPortal.role_member": "Member",
				"users.memberPortal.role_owner": "Owner",
				"teams.role_member": "Member",
				"teams.role_admin": "Admin",
				"teams.role_owner": "Owner",
			};
			return lookup[key] ?? key;
		},
		i18n: { language: "en", options: { ns: [] }, services: {} },
	}),
	Trans: ({ children }: { children: ReactNode }) => children,
}));

// TanStack Router's <Link> in this app reads the runtime router.
// We shim it as a plain anchor so the test can assert href directly.
vi.mock("@tanstack/react-router", async () => {
	const actual = await vi.importActual<typeof import("react")>("react");
	return {
		Link: ({ to, children, ...rest }: { to: string; children: ReactNode }) => (
			<a href={to} {...rest}>
				{children}
			</a>
		),
		useNavigate: () => () => {},
	};
});

import MemberPortalView from "@/app/member/home/views/memberPortalView";

const renderPortal = () => render(<MemberPortalView />);

describe("MemberPortalView — Quick Actions", () => {
	it("renders three Quick Action links pointing at the new sub-routes", () => {
		renderPortal();
		const keys = screen.getByTestId("member-portal-keys");
		const usage = screen.getByTestId("member-portal-usage");
		const billing = screen.getByTestId("member-portal-setup-guide");
		expect(keys).toBeTruthy();
		expect(usage).toBeTruthy();
		expect(billing).toBeTruthy();
		// Anchors (the shimmed <Link>) — their href must point at
		// the Phase-2 sub-routes, not at /member itself.
		expect(keys.getAttribute("href")).toBe("/member/keys");
		expect(usage.getAttribute("href")).toBe("/member/usage");
		expect(billing.getAttribute("href")).toBe("/member/setup-guide");
		const requests = screen.getByTestId("member-portal-requests");
		expect(requests.getAttribute("href")).toBe("/member/requests");
	});

	it("renders team roles via the localized teams.role_* labels", () => {
		renderPortal();
		const teamRow = screen.getByTestId("member-team-t1");
		expect(teamRow.textContent).toContain("Member");
		expect(teamRow.textContent).not.toContain("teams.role_member");
	});

	it("renders account status via the localized memberPortal.status_* keys", () => {
		renderPortal();
		expect(screen.getByTestId("member-status").textContent).toBe("Active");
	});

	it("does not render Quick Action buttons in a disabled state", () => {
		// The Batch C-A placeholder rendered <Button … disabled>. The
		// Phase-2 unlock must drop that. With shadcn/ui's <Button
		// asChild> + Radix Slot, the Quick Action renders as the
		// child element (an <a> after our router shim) — there is
		// no wrapping <button>. We assert the absence of the
		// `disabled` attribute on the rendered child.
		renderPortal();
		const keys = screen.getByTestId("member-portal-keys");
		const usage = screen.getByTestId("member-portal-usage");
		const billing = screen.getByTestId("member-portal-setup-guide");
		expect(keys.hasAttribute("disabled")).toBe(false);
		expect(usage.hasAttribute("disabled")).toBe(false);
		expect(billing.hasAttribute("disabled")).toBe(false);
		// And the underlying <a> is enabled (no aria-disabled either).
		expect(keys.hasAttribute("aria-disabled")).toBe(false);
		expect(usage.hasAttribute("aria-disabled")).toBe(false);
		expect(billing.hasAttribute("aria-disabled")).toBe(false);
	});
});