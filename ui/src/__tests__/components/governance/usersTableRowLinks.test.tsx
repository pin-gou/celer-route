// @vitest-environment jsdom
//
// Pins the new contract for /workspace/governance/users: email +
// display-name cells are <Link>s to the new dedicated detail route
// /workspace/governance/users/$userId. The detail page itself is
// covered by userDetailView.test.tsx.
import { describe, it, expect, vi } from "vitest";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import type { ReactNode } from "react";

const mocks = vi.hoisted(() => ({
	status: { value: "active" as "pending" | "active" | "disabled" },
	updateUser: vi.fn(() => ({ unwrap: () => Promise.resolve({ user: {} }) })),
}));

vi.mock("@/lib/store", () => ({
	useListUsersQuery: () => ({
		data: {
			users: [
				{
					id: "u-smoke",
					email: "smoke@example.com",
					display_name: "Smoke Member",
					status: mocks.status.value,
					role: "member",
					last_login_at: null,
					created_at: "2026-01-01T00:00:00Z",
					updated_at: "2026-01-01T00:00:00Z",
				},
			],
			total: 1,
			limit: 25,
			offset: 0,
		},
		isLoading: false,
		isFetching: false,
		error: undefined,
		refetch: () => {},
	}),
	useDeleteUserMutation: () => [vi.fn().mockResolvedValue({}), { isLoading: false }],
	useDisableUserMutation: () => [vi.fn().mockResolvedValue({}), { isLoading: false }],
	useDisableUserVksMutation: () => [
		vi.fn().mockResolvedValue({ message: "ok", count: 0, disabled_virtual_key_ids: [] }),
		{ isLoading: false },
	],
	useResetUserPasswordTokenMutation: () => [vi.fn().mockResolvedValue({ message: "ok", token: "tok" }), { isLoading: false }],
	useUpdateUserMutation: () => [mocks.updateUser, { isLoading: false }],
	getErrorMessage: () => "x",
}));

vi.mock("sonner", () => ({
	toast: { success: vi.fn(), error: vi.fn() },
}));

vi.mock("@tanstack/react-router", async () => {
	return {
		Link: ({ to, params, children, ...rest }: { to: string; params?: Record<string, string>; children: ReactNode }) => {
			const resolved = to.replace(/\$\w+/g, (k) => params?.[k.slice(1)] ?? k);
			return (
				<a href={resolved} {...rest}>
					{children}
				</a>
			);
		},
		useNavigate: () => () => {},
	};
});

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

import UsersTable from "@/app/workspace/governance/users/views/usersTable";

describe("UsersTable — row links route to the dedicated detail page", () => {
	it("email cell points at /workspace/governance/users/$userId", () => {
		mocks.status.value = "active";
		render(<UsersTable />);
		const link = screen.getByTestId("users-row-link-u-smoke");
		expect(link).toBeTruthy();
		expect(link.getAttribute("href")).toBe("/workspace/governance/users/u-smoke");
		expect(link.textContent).toContain("smoke@example.com");
	});

	it("opens the edit sheet from the row action menu", () => {
		mocks.status.value = "active";
		render(<UsersTable />);
		fireEvent.keyDown(screen.getByTestId("users-actions-u-smoke"), { key: "ArrowDown" });
		const edit = screen.getByTestId("users-action-edit-u-smoke");
		fireEvent.click(edit);
		expect(screen.getByTestId("users-edit-sheet")).toBeTruthy();
		expect((screen.getByTestId("users-edit-display-name") as HTMLInputElement).value).toBe("Smoke Member");
	});

	it("offers re-enable for a disabled user and PUTs status active", async () => {
		mocks.status.value = "disabled";
		mocks.updateUser.mockClear();
		render(<UsersTable />);
		fireEvent.keyDown(screen.getByTestId("users-actions-u-smoke"), { key: "ArrowDown" });
		const reenable = screen.getByTestId("users-action-reenable-u-smoke");
		fireEvent.click(reenable);
		fireEvent.click(screen.getByTestId("users-reenable-confirm"));
		await waitFor(() => {
			expect(mocks.updateUser).toHaveBeenCalledWith({ userID: "u-smoke", body: { status: "active" } });
		});
		mocks.status.value = "active";
	});
});