// @vitest-environment jsdom
//
// Phase 8 — edit user sheet. Pins the inline validation (display name length,
// role enum) and that submitting PUTs display_name + role through
// useUpdateUserMutation.
import { describe, it, expect, vi } from "vitest";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import type { ReactNode } from "react";

const mocks = vi.hoisted(() => ({
	updateUser: vi.fn(() => ({ unwrap: () => Promise.resolve({ user: {} }) })),
}));

vi.mock("@/lib/store", () => ({
	useUpdateUserMutation: () => [mocks.updateUser, { isLoading: false }],
	getErrorMessage: () => "x",
}));

vi.mock("sonner", () => ({
	toast: { success: vi.fn(), error: vi.fn() },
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

import EditUserSheet from "@/app/workspace/governance/users/views/editUserSheet";
import { adminEditUserFormSchema } from "@/lib/types/schemas";
import type { AdminUserView } from "@/lib/store/apis/usersApi";

const user: AdminUserView = {
	id: "u-smoke",
	email: "smoke@example.com",
	display_name: "Smoke Member",
	status: "active",
	role: "member",
	last_login_at: null,
	created_at: "2026-01-01T00:00:00Z",
	updated_at: "2026-01-01T00:00:00Z",
};

describe("adminEditUserFormSchema", () => {
	it("accepts admin/member roles and rejects anything else", () => {
		expect(adminEditUserFormSchema.safeParse({ display_name: "Ok", role: "admin" }).success).toBe(true);
		expect(adminEditUserFormSchema.safeParse({ display_name: "Ok", role: "member" }).success).toBe(true);
		expect(adminEditUserFormSchema.safeParse({ display_name: "Ok", role: "owner" }).success).toBe(false);
	});

	it("rejects display names longer than 100 characters", () => {
		expect(adminEditUserFormSchema.safeParse({ display_name: "a".repeat(101), role: "member" }).success).toBe(false);
		expect(adminEditUserFormSchema.safeParse({ display_name: "a".repeat(100), role: "member" }).success).toBe(true);
	});
});

describe("EditUserSheet", () => {
	it("prefills the user and PUTs display_name + role on submit", async () => {
		mocks.updateUser.mockClear();
		const onOpenChange = vi.fn();
		render(<EditUserSheet user={user} open onOpenChange={onOpenChange} />);

		const email = screen.getByTestId("users-edit-email") as HTMLInputElement;
		expect(email.value).toBe("smoke@example.com");
		expect(email.disabled).toBe(true);
		const displayName = screen.getByTestId("users-edit-display-name") as HTMLInputElement;
		expect(displayName.value).toBe("Smoke Member");

		fireEvent.change(displayName, { target: { value: "  Renamed Member  " } });
		fireEvent.click(screen.getByTestId("users-edit-submit"));

		await waitFor(() => {
			expect(mocks.updateUser).toHaveBeenCalledWith({
				userID: "u-smoke",
				body: { display_name: "Renamed Member", role: "member" },
			});
		});
		expect(onOpenChange).toHaveBeenCalledWith(false);
	});

	it("shows an inline error and does not submit when display name is too long", async () => {
		mocks.updateUser.mockClear();
		render(<EditUserSheet user={user} open onOpenChange={() => {}} />);

		fireEvent.change(screen.getByTestId("users-edit-display-name"), { target: { value: "a".repeat(101) } });
		fireEvent.click(screen.getByTestId("users-edit-submit"));

		await waitFor(() => {
			const error = screen.getByTestId("users-edit-display-name-error").textContent ?? "";
			expect(error.length).toBeGreaterThan(0);
		});
		expect(mocks.updateUser).not.toHaveBeenCalled();
	});
});