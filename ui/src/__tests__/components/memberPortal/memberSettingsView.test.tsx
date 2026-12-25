// @vitest-environment jsdom
//
// Phase 6 — member self-service account settings. Covers inline password
// confirmation validation, the logout-all confirmation dialog, and the
// profile update mutation payload.
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import type { ReactNode } from "react";

const mocks = vi.hoisted(() => ({
	updateProfile: vi.fn(),
	changePassword: vi.fn(),
	logoutAll: vi.fn(),
	navigate: vi.fn(),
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
			teams: [],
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
	useMemberMeQuery: () => mocks.me,
	useUpdateMemberProfileMutation: () => [mocks.updateProfile, { isLoading: false }],
	useChangeMemberPasswordMutation: () => [mocks.changePassword, { isLoading: false }],
	useMemberLogoutAllMutation: () => [mocks.logoutAll, { isLoading: false }],
	getErrorMessage: (error: unknown) => {
		if (error instanceof Error) return error.message;
		const e = error as { data?: { error?: { message?: string } }; message?: string };
		return e?.data?.error?.message ?? e?.message ?? String(error);
	},
}));

vi.mock("@tanstack/react-router", async () => {
	const actual = await vi.importActual<typeof import("react")>("react");
	return {
		Link: ({ to, children, ...rest }: { to: string; children: ReactNode }) => (
			<a href={to} {...rest}>
				{children}
			</a>
		),
		useNavigate: () => mocks.navigate,
		useLocation: () => ({ pathname: "/member/settings" }),
		Outlet: () => <div />,
	};
});

vi.mock("react-i18next", () => ({
	initReactI18next: { type: "3rdParty", init: () => {} },
	useTranslation: () => ({
		t: (key: string) => key,
		i18n: { language: "en", options: { ns: [] }, services: {} },
	}),
	Trans: ({ children }: { children: ReactNode }) => children,
}));

vi.mock("sonner", () => ({
	toast: { success: vi.fn(), error: vi.fn() },
}));

import MemberSettingsView from "@/app/member/settings/views/memberSettingsView";

describe("MemberSettingsView", () => {
	beforeEach(() => {
		mocks.updateProfile.mockReset();
		mocks.changePassword.mockReset();
		mocks.logoutAll.mockReset();
		mocks.navigate.mockReset();
		mocks.updateProfile.mockReturnValue({ unwrap: () => Promise.resolve({ user: mocks.me.data.user }) });
		mocks.changePassword.mockReturnValue({ unwrap: () => Promise.resolve({ message: "ok" }) });
		mocks.logoutAll.mockReturnValue({ unwrap: () => Promise.resolve({ message: "ok" }) });
	});

	it("shows an inline error and does not submit when new passwords do not match", async () => {
		render(<MemberSettingsView />);
		fireEvent.change(screen.getByTestId("member-settings-current-password"), { target: { value: "OldPass123" } });
		fireEvent.change(screen.getByTestId("member-settings-new-password"), { target: { value: "NewPass123!" } });
		fireEvent.change(screen.getByTestId("member-settings-confirm-password"), { target: { value: "NewPass124!" } });
		fireEvent.click(screen.getByTestId("member-settings-password-submit"));

		await waitFor(() => {
			const message = screen.getByTestId("member-settings-confirm-password-error").textContent ?? "";
			expect(message.length).toBeGreaterThan(0);
			expect(message).not.toContain("memberSettings.");
		});
		expect(mocks.changePassword).not.toHaveBeenCalled();
	});

	it.each(["short", "Pass1234", "lowercase12!", "NoSpecialChars1"])(
		"rejects weak new password %s with an inline policy error",
		async (weakPassword) => {
			render(<MemberSettingsView />);
			fireEvent.change(screen.getByTestId("member-settings-current-password"), { target: { value: "OldPass123" } });
			fireEvent.change(screen.getByTestId("member-settings-new-password"), { target: { value: weakPassword } });
			fireEvent.change(screen.getByTestId("member-settings-confirm-password"), { target: { value: weakPassword } });
			fireEvent.click(screen.getByTestId("member-settings-password-submit"));

			await waitFor(() => {
				const message = screen.getByTestId("member-settings-new-password-error").textContent ?? "";
				expect(message.length).toBeGreaterThan(0);
				expect(message).not.toContain("memberSettings.");
			});
			expect(mocks.changePassword).not.toHaveBeenCalled();
		},
	);

	it("submits a valid password change and navigates back to /member", async () => {
		render(<MemberSettingsView />);
		fireEvent.change(screen.getByTestId("member-settings-current-password"), { target: { value: "OldPass123" } });
		fireEvent.change(screen.getByTestId("member-settings-new-password"), { target: { value: "NewPass4567!" } });
		fireEvent.change(screen.getByTestId("member-settings-confirm-password"), { target: { value: "NewPass4567!" } });
		fireEvent.click(screen.getByTestId("member-settings-password-submit"));

		await waitFor(() => {
			expect(mocks.changePassword).toHaveBeenCalledWith({
				current_password: "OldPass123",
				new_password: "NewPass4567!",
			});
		});
		await waitFor(() => {
			expect(mocks.navigate).toHaveBeenCalledWith({ to: "/member" });
		});
	});

	it("localizes a backend current-password error instead of showing raw English", async () => {
		mocks.changePassword.mockReturnValue({
			unwrap: () => Promise.reject({ status: 400, data: { error: { message: "Current password is incorrect" } } }),
		});
		render(<MemberSettingsView />);
		fireEvent.change(screen.getByTestId("member-settings-current-password"), { target: { value: "OldPass123" } });
		fireEvent.change(screen.getByTestId("member-settings-new-password"), { target: { value: "NewPass4567!" } });
		fireEvent.change(screen.getByTestId("member-settings-confirm-password"), { target: { value: "NewPass4567!" } });
		fireEvent.click(screen.getByTestId("member-settings-password-submit"));

		await waitFor(() => {
			expect(screen.getByTestId("member-settings-password-submit-error").textContent).toBe("securityErrors.currentPasswordIncorrect");
		});
	});

	it("updates the profile with a trimmed display name", async () => {
		render(<MemberSettingsView />);
		fireEvent.change(screen.getByTestId("member-settings-display-name"), { target: { value: "  New Name  " } });
		fireEvent.click(screen.getByTestId("member-settings-profile-submit"));

		await waitFor(() => {
			expect(mocks.updateProfile).toHaveBeenCalledWith({ display_name: "New Name" });
		});
	});

	it("asks for confirmation before signing out of all devices", async () => {
		render(<MemberSettingsView />);

		// Cancel path: no mutation fires.
		fireEvent.click(screen.getByTestId("member-settings-logout-all-open"));
		const cancel = await screen.findByTestId("member-settings-logout-all-cancel");
		fireEvent.click(cancel);
		expect(mocks.logoutAll).not.toHaveBeenCalled();

		// Confirm path: mutation fires and routes to /member.
		fireEvent.click(screen.getByTestId("member-settings-logout-all-open"));
		const confirm = await screen.findByTestId("member-settings-logout-all-confirm");
		fireEvent.click(confirm);
		await waitFor(() => {
			expect(mocks.logoutAll).toHaveBeenCalledTimes(1);
		});
		await waitFor(() => {
			expect(mocks.navigate).toHaveBeenCalledWith({ to: "/member" });
		});
	});
});