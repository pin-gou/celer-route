// @vitest-environment jsdom
//
// Phase 7 — member self-service VK management. Covers the rotate one-time
// reveal acknowledgement flow and the disable confirmation dialog.
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import type { ReactNode } from "react";

const mocks = vi.hoisted(() => ({
	rotateKey: vi.fn(),
	disableKey: vi.fn(),
	createKey: vi.fn(),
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
			teams: [{ id: "team-1", name: "Team One", role: "member" }],
			is_admin: false,
		},
		isLoading: false,
		isFetching: false,
		isError: false,
		error: undefined as unknown,
		refetch: vi.fn(),
	},
	keys: {
		data: {
			virtual_keys: [
				{
					id: "vk-1",
					name: "Laptop",
					team_id: null,
					scope_team_id: "team-1",
					team_name: "Team One",
					is_active: true,
					expires_at: null,
					updated_at: "",
				},
			],
			count: 1,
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
	useMemberVirtualKeysQuery: () => ({ ...mocks.keys, refetch: mocks.refetch }),
	useCreateMemberVirtualKeyMutation: () => [mocks.createKey, { isLoading: false }],
	useRotateMemberVirtualKeyMutation: () => [mocks.rotateKey, { isLoading: false }],
	useDisableMemberVirtualKeyMutation: () => [mocks.disableKey, { isLoading: false }],
	getErrorMessage: (error: unknown) => (error instanceof Error ? error.message : String(error)),
}));

vi.mock("@/hooks/useCopyToClipboard", () => ({
	useCopyToClipboard: () => ({ copy: vi.fn(), copied: false }),
}));

vi.mock("@tanstack/react-router", () => ({
	Link: ({ to, children, ...rest }: { to: string; children: ReactNode }) => (
		<a href={to} {...rest}>
			{children}
		</a>
	),
	useNavigate: () => vi.fn(),
}));

vi.mock("react-i18next", () => ({
	initReactI18next: { type: "3rdParty", init: () => {} },
	useTranslation: () => ({
		t: (key: string) => key,
		i18n: { language: "en", options: { ns: [] }, services: {} },
	}),
	Trans: ({ children }: { children: ReactNode }) => children,
}));

vi.mock("sonner", () => ({
	toast: { success: mocks.toastSuccess, error: mocks.toastError },
}));

import MyKeysView from "@/app/member/keys/views/myKeysView";

describe("MyKeysView", () => {
	beforeEach(() => {
		mocks.rotateKey.mockReset();
		mocks.disableKey.mockReset();
		mocks.createKey.mockReset();
		mocks.refetch.mockReset();
		mocks.toastSuccess.mockReset();
		mocks.toastError.mockReset();
		mocks.rotateKey.mockReturnValue({
			unwrap: () =>
				Promise.resolve({
					message: "ok",
					virtual_key: {
						id: "vk-1",
						name: "Laptop",
						value: "sk-bf-new-secret",
						team_id: null,
						scope_team_id: "team-1",
						expires_at: null,
					},
				}),
		});
		mocks.disableKey.mockReturnValue({
			unwrap: () =>
				Promise.resolve({
					message: "ok",
					virtual_key: {
						id: "vk-1",
						name: "Laptop",
						team_id: null,
						scope_team_id: "team-1",
						team_name: "Team One",
						is_active: false,
						expires_at: null,
						updated_at: "",
					},
				}),
		});
	});

	it("shows the rotated value once and only clears after explicit acknowledgement", async () => {
		render(<MyKeysView />);

		fireEvent.click(screen.getByTestId("member-keys-rotate-vk-1"));
		const submit = await screen.findByTestId("member-key-rotate-submit");
		fireEvent.click(submit);

		await waitFor(() => {
			expect(mocks.rotateKey).toHaveBeenCalledWith({ vkID: "vk-1" });
		});
		const value = await screen.findByTestId("member-key-rotate-created-value");
		expect(value.textContent).toBe("sk-bf-new-secret");
		expect(screen.getByTestId("member-key-rotate-created-warning")).toBeTruthy();
		expect(mocks.refetch).toHaveBeenCalledTimes(1);

		// Still visible until the member clicks "I saved it".
		expect(screen.getByTestId("member-key-rotate-done")).toBeTruthy();
		expect(screen.getByTestId("member-key-rotate-created-value")).toBeTruthy();

		fireEvent.click(screen.getByTestId("member-key-rotate-done"));
		await waitFor(() => {
			expect(screen.queryByTestId("member-key-rotate-created-value")).toBeNull();
		});
	});

	it("asks for confirmation before disabling a key", async () => {
		render(<MyKeysView />);

		// Cancel path: no mutation fires.
		fireEvent.click(screen.getByTestId("member-keys-disable-vk-1"));
		const cancel = await screen.findByTestId("member-key-disable-cancel");
		fireEvent.click(cancel);
		expect(mocks.disableKey).not.toHaveBeenCalled();

		// Confirm path: mutation fires, success toast shown, dialog closes.
		fireEvent.click(screen.getByTestId("member-keys-disable-vk-1"));
		const confirm = await screen.findByTestId("member-key-disable-confirm");
		fireEvent.click(confirm);
		await waitFor(() => {
			expect(mocks.disableKey).toHaveBeenCalledTimes(1);
		});
		expect(mocks.disableKey).toHaveBeenCalledWith({ vkID: "vk-1" });
		await waitFor(() => {
			expect(mocks.toastSuccess).toHaveBeenCalled();
		});
		await waitFor(() => {
			expect(screen.queryByTestId("member-key-disable-dialog")).toBeNull();
		});
	});
});