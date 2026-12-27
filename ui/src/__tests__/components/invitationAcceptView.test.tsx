// @vitest-environment jsdom
//
// Covers the /invite/$token accept page states: loading, acceptable form,
// terminal failure states (expired / used / revoked), network error, and the
// post-accept success screen that routes the member to /member.
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import type { ReactNode } from "react";

const mocks = vi.hoisted(() => ({
	queryState: {
		data: undefined as unknown,
		isLoading: false,
		isFetching: false,
		isError: false,
		error: undefined as unknown,
		refetch: vi.fn(),
	},
	accept: vi.fn(),
	decline: vi.fn(),
}));

vi.mock("@/lib/store/apis", () => ({
	useGetInvitationByTokenQuery: () => mocks.queryState,
	useAcceptInvitationMutation: () => [mocks.accept, { isLoading: false }],
	useDeclineInvitationMutation: () => [mocks.decline, { isLoading: false }],
	getErrorMessage: (error: unknown) => {
		if (error instanceof Error) return error.message;
		const e = error as { data?: { error?: { message?: string } }; message?: string };
		return e?.data?.error?.message ?? e?.message ?? String(error);
	},
}));

vi.mock("@/lib/hooks/useBranding", () => ({
	useBranding: () => ({ logoSrc: "/logo.svg", logoAlt: "logo" }),
}));

vi.mock("next-themes", () => ({
	useTheme: () => ({ resolvedTheme: "light" }),
}));

vi.mock("@/components/themeToggle", () => ({
	ThemeToggle: () => <span data-testid="theme-toggle" />,
}));

vi.mock("@/components/LanguageSwitcher/LanguageSwitcher", () => ({
	LanguageSwitcher: () => <span data-testid="language-switcher" />,
}));

vi.mock("react-i18next", () => ({
	initReactI18next: { type: "3rdParty", init: () => {} },
	useTranslation: () => ({
		t: (key: string) => key,
		i18n: { language: "en", options: { ns: [] }, services: {} },
	}),
	Trans: ({ children }: { children: ReactNode }) => children,
}));

import InvitationAcceptView from "@/app/invite/$token/views/invitationAcceptView";

const pendingInvitation = {
	invitation: {
		team_id: "team-1",
		team_name: "Platform Engineering",
		role_in_team: "member",
		status: "pending",
		expires_at: "2026-12-31T12:00:00Z",
	},
	usable: true,
};

describe("InvitationAcceptView", () => {
	beforeEach(() => {
		mocks.accept.mockReset();
		mocks.decline.mockReset();
		mocks.queryState = {
			data: undefined,
			isLoading: false,
			isFetching: false,
			isError: false,
			error: undefined,
			refetch: vi.fn(),
		};
	});

	it("renders the loading state while the invitation is fetched", () => {
		mocks.queryState.isLoading = true;
		render(<InvitationAcceptView token="tok-1" />);
		expect(screen.getByTestId("invite-accept-loading")).toBeTruthy();
	});

	it("renders team/role/expiry and the accept form for a usable invitation", () => {
		mocks.queryState.data = pendingInvitation;
		render(<InvitationAcceptView token="tok-1" />);
		expect(screen.getByTestId("invite-accept-form")).toBeTruthy();
		expect(screen.getByTestId("invite-accept-team-name").textContent).toBe("Platform Engineering");
		expect(screen.getByTestId("invite-accept-role").textContent).toBe("teams.role_member");
		expect(screen.getByTestId("invite-accept-expires-at")).toBeTruthy();
	});

	it.each([
		["expired", "inviteAccept.expiredTitle"],
		["accepted", "inviteAccept.usedTitle"],
		["revoked", "inviteAccept.revokedTitle"],
	])("renders a readable failure state for %s invitations", (status, titleKey) => {
		mocks.queryState.data = {
			invitation: { ...pendingInvitation.invitation, status },
			usable: false,
		};
		render(<InvitationAcceptView token="tok-1" />);
		expect(screen.getByTestId("invite-accept-failure")).toBeTruthy();
		expect(screen.getByTestId("invite-accept-failure-title").textContent).toBe(titleKey);
		expect(screen.queryByTestId("invite-accept-form")).toBeNull();
	});

	it("renders the network error state with a retry action", () => {
		mocks.queryState.isError = true;
		mocks.queryState.error = { status: "FETCH_ERROR" };
		render(<InvitationAcceptView token="tok-1" />);
		expect(screen.getByTestId("invite-accept-network-error")).toBeTruthy();
		fireEvent.click(screen.getByTestId("invite-accept-retry"));
		expect(mocks.queryState.refetch).toHaveBeenCalledTimes(1);
	});

	it("renders the not-found failure state for a 404 lookup", () => {
		mocks.queryState.isError = true;
		mocks.queryState.error = { status: 404 };
		render(<InvitationAcceptView token="tok-missing" />);
		expect(screen.getByTestId("invite-accept-failure")).toBeTruthy();
		expect(screen.getByTestId("invite-accept-failure-title").textContent).toBe("inviteAccept.notFoundTitle");
	});

	it("shows inline validation error when passwords do not match", async () => {
		mocks.queryState.data = pendingInvitation;
		render(<InvitationAcceptView token="tok-1" />);
		fireEvent.change(screen.getByTestId("invite-accept-password"), { target: { value: "StrongPassword1!" } });
		fireEvent.change(screen.getByTestId("invite-accept-confirm-password"), { target: { value: "StrongPassword2!" } });
		fireEvent.click(screen.getByTestId("invite-accept-submit"));
		await waitFor(() => {
			const message = screen.getByTestId("invite-accept-confirm-password-error").textContent ?? "";
			expect(message.length).toBeGreaterThan(0);
			expect(message).not.toContain("inviteAccept.");
		});
		expect(mocks.accept).not.toHaveBeenCalled();
	});

	it("declines a pending invitation and renders the declined terminal state", async () => {
		mocks.queryState.data = pendingInvitation;
		mocks.decline.mockReturnValue({
			unwrap: () => Promise.resolve({ message: "Invitation declined" }),
		});
		render(<InvitationAcceptView token="tok-1" />);
		fireEvent.click(screen.getByTestId("invite-accept-decline"));
		await waitFor(() => {
			expect(screen.getByTestId("invite-accept-failure")).toBeTruthy();
		});
		expect(screen.getByTestId("invite-accept-failure-title").textContent).toBe("inviteAccept.declinedTitle");
		expect(screen.queryByTestId("invite-accept-form")).toBeNull();
		expect(mocks.decline).toHaveBeenCalledWith("tok-1");
	});

	it("reloads the invitation when decline returns 410", async () => {
		mocks.queryState.data = pendingInvitation;
		mocks.decline.mockReturnValue({
			unwrap: () => Promise.reject({ status: 410, message: "Invitation is no longer valid" }),
		});
		render(<InvitationAcceptView token="tok-1" />);
		fireEvent.click(screen.getByTestId("invite-accept-decline"));
		await waitFor(() => {
			expect(mocks.queryState.refetch).toHaveBeenCalledTimes(1);
		});
		const declineError = screen.getByTestId("invite-accept-decline-error");
		expect(declineError).toBeTruthy();
		expect(declineError.textContent).toBe("securityErrors.invitationInvalid");
	});

	it.each([
		[
			"password policy rejection",
			"password must include: at least one uppercase letter, at least one special character",
			"securityErrors.passwordPolicy",
		],
		[
			"disabled account reset acceptance",
			"User account is disabled; ask an administrator to re-enable the account before accepting a password reset",
			"securityErrors.userDisabledAcceptReset",
		],
	])("localizes a backend %s instead of showing raw English", async (_label, rawMessage, expectedKey) => {
		mocks.queryState.data = pendingInvitation;
		mocks.accept.mockReturnValue({
			unwrap: () => Promise.reject({ status: 400, data: { error: { message: rawMessage } } }),
		});
		render(<InvitationAcceptView token="tok-1" />);
		fireEvent.change(screen.getByTestId("invite-accept-password"), { target: { value: "StrongPassword1!" } });
		fireEvent.change(screen.getByTestId("invite-accept-confirm-password"), { target: { value: "StrongPassword1!" } });
		fireEvent.click(screen.getByTestId("invite-accept-submit"));
		await waitFor(() => {
			expect(screen.getByTestId("invite-accept-submit-error").textContent).toBe(expectedKey);
		});
	});

	it("accepts a valid submission and guides the user to /member", async () => {
		mocks.queryState.data = pendingInvitation;
		mocks.accept.mockReturnValue({
			unwrap: () => Promise.resolve({ message: "ok", team_id: "team-1", user: { email: "new@example.com" } }),
		});
		render(<InvitationAcceptView token="tok-1" />);
		fireEvent.change(screen.getByTestId("invite-accept-display-name"), { target: { value: "New Member" } });
		fireEvent.change(screen.getByTestId("invite-accept-password"), { target: { value: "StrongPassword1!" } });
		fireEvent.change(screen.getByTestId("invite-accept-confirm-password"), { target: { value: "StrongPassword1!" } });
		fireEvent.click(screen.getByTestId("invite-accept-submit"));
		await waitFor(() => {
			expect(screen.getByTestId("invite-accept-success")).toBeTruthy();
		});
		expect(mocks.accept).toHaveBeenCalledWith({
			token: "tok-1",
			body: { password: "StrongPassword1!", display_name: "New Member" },
		});
		expect(screen.getByTestId("invite-accept-success").textContent).toContain("inviteAccept.successDescWithEmail");
		expect(screen.getByTestId("invite-accept-go-member")).toBeTruthy();
		expect(screen.getByTestId("invite-accept-onboarding")).toBeTruthy();
		expect(screen.getByTestId("invite-accept-onboarding-setup-guide").getAttribute("href")).toBe("/member/setup-guide");
		expect(screen.getByTestId("invite-accept-onboarding-keys").getAttribute("href")).toBe("/member/keys");
		expect(screen.getByTestId("invite-accept-onboarding-requests").getAttribute("href")).toBe("/member/requests");
		expect(screen.getByTestId("invite-accept-onboarding-models").getAttribute("href")).toBe("/member/models");
		expect(screen.getByTestId("invite-accept-onboarding-home").getAttribute("href")).toBe("/member/home");
		expect(screen.queryByTestId("invite-accept-onboarding-team-workspace")).toBeNull();
		const onboardingText = screen.getByTestId("invite-accept-onboarding").textContent ?? "";
		expect(onboardingText).not.toContain("tok-1");
	});

	it("shows the team workspace onboarding link for owner/admin acceptances", async () => {
		mocks.queryState.data = pendingInvitation;
		mocks.accept.mockReturnValue({
			unwrap: () =>
				Promise.resolve({
					message: "ok",
					team_id: "team-1",
					team_name: "Platform Engineering",
					role_in_team: "admin",
					user: { email: "existing@example.com" },
				}),
		});
		render(<InvitationAcceptView token="tok-admin" />);
		fireEvent.change(screen.getByTestId("invite-accept-password"), { target: { value: "StrongPassword1!" } });
		fireEvent.change(screen.getByTestId("invite-accept-confirm-password"), { target: { value: "StrongPassword1!" } });
		fireEvent.click(screen.getByTestId("invite-accept-submit"));
		await waitFor(() => {
			expect(screen.getByTestId("invite-accept-success")).toBeTruthy();
		});
		expect(screen.getByTestId("invite-accept-onboarding-team-workspace").getAttribute("href")).toBe("/member/teams/team-1");
		expect(screen.getByTestId("invite-accept-onboarding-identity").textContent).toContain("inviteAccept.onboarding.identity");
	});
	it("renders the existing-account flow with current password and session accept (never a new-password form)", async () => {
		mocks.queryState.data = {
			invitation: {
				...pendingInvitation.invitation,
				existing_account: true,
				requires_current_password: true,
			},
			usable: true,
		};
		mocks.accept.mockReturnValue({
			unwrap: () => Promise.resolve({ message: "ok", team_id: "team-1", existing_account: true }),
		});
		render(<InvitationAcceptView token="tok-existing" />);
		expect(screen.getByTestId("invite-accept-existing-notice")).toBeTruthy();
		expect(screen.getByTestId("invite-accept-current-password-form")).toBeTruthy();
		expect(screen.queryByTestId("invite-accept-password")).toBeNull();
		fireEvent.change(screen.getByTestId("invite-accept-current-password"), { target: { value: "OldPassword1!" } });
		fireEvent.click(screen.getByTestId("invite-accept-current-password-submit"));
		await waitFor(() => {
			expect(mocks.accept).toHaveBeenCalledWith({
				token: "tok-existing",
				body: { current_password: "OldPassword1!" },
			});
		});
	});

	it("accepts an existing account with the signed-in session button", async () => {
		mocks.queryState.data = {
			invitation: {
				...pendingInvitation.invitation,
				existing_account: true,
				requires_current_password: true,
			},
			usable: true,
		};
		mocks.accept.mockReturnValue({
			unwrap: () => Promise.resolve({ message: "ok", team_id: "team-1", existing_account: true }),
		});
		render(<InvitationAcceptView token="tok-session" />);
		fireEvent.click(screen.getByTestId("invite-accept-session-submit"));
		await waitFor(() => {
			expect(mocks.accept).toHaveBeenCalledWith({ token: "tok-session", body: {} });
		});
	});

	it("shows an inline policy error for an 8-character mixed password and does not submit", async () => {
		mocks.queryState.data = pendingInvitation;
		render(<InvitationAcceptView token="tok-1" />);
		fireEvent.change(screen.getByTestId("invite-accept-password"), { target: { value: "Pass1234" } });
		fireEvent.change(screen.getByTestId("invite-accept-confirm-password"), { target: { value: "Pass1234" } });
		fireEvent.click(screen.getByTestId("invite-accept-submit"));
		await waitFor(() => {
			const message = screen.getByTestId("invite-accept-password-error").textContent ?? "";
			expect(message.length).toBeGreaterThan(0);
			expect(message).not.toContain("inviteAccept.");
		});
		expect(mocks.accept).not.toHaveBeenCalled();
	});

	it("shows an inline policy error when the password lacks an uppercase letter or special character", async () => {
		mocks.queryState.data = pendingInvitation;
		render(<InvitationAcceptView token="tok-1" />);
		fireEvent.change(screen.getByTestId("invite-accept-password"), { target: { value: "lowercase12!" } });
		fireEvent.change(screen.getByTestId("invite-accept-confirm-password"), { target: { value: "lowercase12!" } });
		fireEvent.click(screen.getByTestId("invite-accept-submit"));
		await waitFor(() => {
			const message = screen.getByTestId("invite-accept-password-error").textContent ?? "";
			expect(message.length).toBeGreaterThan(0);
			expect(message).not.toContain("inviteAccept.");
		});
		expect(mocks.accept).not.toHaveBeenCalled();
	});
});