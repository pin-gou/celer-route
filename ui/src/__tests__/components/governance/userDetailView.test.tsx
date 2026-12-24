// @vitest-environment jsdom
//
// Pins the dedicated /workspace/governance/users/$userId detail page
// contract: back link, profile + VKs + memberships cards, and the two
// destructive controls (disable-user + disable-user-VKs).
import { describe, it, expect, vi } from "vitest";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import type { ReactNode } from "react";

const mocks = vi.hoisted(() => ({
	status: { value: "active" as "pending" | "active" | "disabled" },
	updateUser: vi.fn(() => ({ unwrap: () => Promise.resolve({ user: {} }) })),
}));

vi.mock("@/lib/store", () => ({
	useGetUserQuery: () => ({
		data: {
			user: {
				id: "u-smoke",
				email: "smoke@example.com",
				display_name: "Smoke Member",
				status: mocks.status.value,
				role: "member",
				last_login_at: null,
				created_at: "2026-01-01T00:00:00Z",
				updated_at: "2026-01-01T00:00:00Z",
			},
			memberships: [{ team_id: "t-smoke", role_in_team: "member", status: "active", joined_at: "2026-01-01T00:00:00Z" }],
			virtual_keys: [
				{
					id: "vk-smoke",
					name: "smoke-vk",
					is_active: true,
					team_id: "t-smoke",
					updated_at: "2026-01-01T00:00:00Z",
				},
			],
		},
		isLoading: false,
		error: undefined,
	}),
	useDisableUserMutation: () => [vi.fn().mockResolvedValue({}), { isLoading: false }],
	useDisableUserVksMutation: () => [
		vi.fn().mockResolvedValue({ message: "ok", count: 1, disabled_virtual_key_ids: ["vk-smoke"] }),
		{ isLoading: false },
	],
	useUpdateUserMutation: () => [mocks.updateUser, { isLoading: false }],
	getErrorMessage: () => "x",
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
		useParams: () => ({ userId: "u-smoke" }),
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

import UserDetailView from "@/app/workspace/governance/users/$userId/views/userDetailView";

describe("UserDetailView — dedicated detail page", () => {
	it("renders profile + VK list + edit/disable controls + back link", () => {
		mocks.status.value = "active";
		render(<UserDetailView />);
		expect(screen.getByTestId("user-detail-page")).toBeTruthy();
		expect(screen.getByTestId("user-detail-profile")).toBeTruthy();
		expect(screen.getByTestId("user-detail-vks")).toBeTruthy();
		expect(screen.getByTestId("user-detail-memberships")).toBeTruthy();
		const back = screen.getByTestId("user-detail-back");
		expect(back.getAttribute("href")).toBe("/workspace/governance/users");
		expect(screen.getByTestId("user-detail-edit")).toBeTruthy();
		expect(screen.getByTestId("user-detail-disable-vks")).toBeTruthy();
		expect(screen.getByTestId("user-detail-disable")).toBeTruthy();
		expect(screen.queryByTestId("user-detail-reenable")).toBeNull();
		expect(screen.getByTestId("user-detail-vk-vk-smoke")).toBeTruthy();
	});

	it("opens the edit sheet from the detail header", () => {
		mocks.status.value = "active";
		render(<UserDetailView />);
		fireEvent.click(screen.getByTestId("user-detail-edit"));
		expect(screen.getByTestId("users-edit-sheet")).toBeTruthy();
		expect((screen.getByTestId("users-edit-display-name") as HTMLInputElement).value).toBe("Smoke Member");
	});

	it("offers re-enable (not disable) for a disabled user and PUTs status active", async () => {
		mocks.status.value = "disabled";
		mocks.updateUser.mockClear();
		render(<UserDetailView />);
		expect(screen.getByTestId("user-detail-reenable")).toBeTruthy();
		expect(screen.queryByTestId("user-detail-disable")).toBeNull();
		fireEvent.click(screen.getByTestId("user-detail-reenable"));
		fireEvent.click(screen.getByTestId("user-detail-reenable-confirm"));
		await waitFor(() => {
			expect(mocks.updateUser).toHaveBeenCalledWith({ userID: "u-smoke", body: { status: "active" } });
		});
		mocks.status.value = "active";
	});
});