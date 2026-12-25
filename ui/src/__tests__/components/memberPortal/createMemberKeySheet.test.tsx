// @vitest-environment jsdom
//
// Phase 8 (K3) — member key creation precheck. Pins the setup-guide
// shared_config_ready gate (not-ready team disables submit and explains why),
// the happy path for a ready team, and the 409 fallback mapping when the
// gateway rejects a legacy template before the guide caught up.
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import type { ReactNode } from "react";

const mocks = vi.hoisted(() => ({
	createKey: vi.fn(),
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
	guide: {
		data: {
			base_url: "http://gateway.local/v1",
			compatible_with: "openai" as const,
			available_keys: [],
			example_request: "",
			docs: "https://pin-gou.github.io/celer-route/",
			team_access: [
				{
					team_id: "team-1",
					team_name: "Team One",
					shared_config_ready: true,
					providers: [],
				},
			],
		},
		isLoading: false,
		isError: false,
		error: undefined as unknown,
		refetch: vi.fn(),
	},
}));

vi.mock("@/lib/store", () => ({
	useMemberMeQuery: () => mocks.me,
	useCreateMemberVirtualKeyMutation: () => [mocks.createKey, { isLoading: false }],
	useMemberSetupGuideQuery: () => mocks.guide,
	getErrorMessage: (error: unknown) =>
		error && typeof error === "object" && "message" in error
			? String((error as { message?: unknown }).message)
			: error instanceof Error
				? error.message
				: String(error),
}));

vi.mock("react-i18next", () => ({
	initReactI18next: { type: "3rdParty", init: () => {} },
	useTranslation: () => ({
		t: (key: string) => key,
		i18n: { language: "en", options: { ns: [] }, services: {} },
	}),
	Trans: ({ children }: { children: ReactNode }) => children,
}));

import { CreateMemberKeySheet } from "@/app/member/keys/views/createMemberKeySheet";

describe("CreateMemberKeySheet precheck", () => {
	beforeEach(() => {
		mocks.createKey.mockReset();
		mocks.guide.data.team_access = [
			{
				team_id: "team-1",
				team_name: "Team One",
				shared_config_ready: true,
				providers: [],
			},
		];
	});

	it("disables submit and explains the fix when the team's shared config is not ready", () => {
		mocks.guide.data.team_access = [
			{
				team_id: "team-1",
				team_name: "Team One",
				shared_config_ready: false,
				providers: [],
			},
		];
		render(<CreateMemberKeySheet open onOpenChange={vi.fn()} />);

		expect(screen.getByTestId("member-key-create-team-not-ready").textContent).toContain("users.memberKeys.create.errorTeamNotReady");
		const submit = screen.getByTestId("member-key-create-submit") as HTMLButtonElement;
		expect(submit.disabled).toBe(true);
		fireEvent.click(submit);
		expect(mocks.createKey).not.toHaveBeenCalled();
	});

	it("submits normally when the team's shared config is ready", async () => {
		mocks.createKey.mockReturnValue({
			unwrap: () =>
				Promise.resolve({
					message: "ok",
					virtual_key: {
						id: "vk-new",
						name: "laptop",
						value: "sk-bf-secret",
						team_id: null,
						scope_team_id: "team-1",
						expires_at: null,
					},
				}),
		});
		render(<CreateMemberKeySheet open onOpenChange={vi.fn()} />);

		const submit = screen.getByTestId("member-key-create-submit") as HTMLButtonElement;
		expect(submit.disabled).toBe(false);
		fireEvent.click(submit);
		await waitFor(() => {
			expect(mocks.createKey).toHaveBeenCalledWith(expect.objectContaining({ team_id: "team-1" }));
		});
	});

	it("renders the one-time value from the trimmed R9 creation payload", async () => {
		mocks.createKey.mockReturnValue({
			unwrap: () =>
				Promise.resolve({
					message: "Virtual key created successfully",
					virtual_key: {
						id: "vk-new",
						name: "laptop",
						value: "sk-bf-trimmed-secret",
						team_id: null,
						scope_team_id: "team-1",
						team_name: "Team One",
						is_active: true,
						expires_at: null,
						updated_at: "2026-12-25T00:00:00Z",
					},
				}),
		});
		render(<CreateMemberKeySheet open onOpenChange={vi.fn()} />);

		fireEvent.click(screen.getByTestId("member-key-create-submit"));
		const value = await screen.findByTestId("member-key-created-value");
		expect(value.textContent).toBe("sk-bf-trimmed-secret");
		expect(screen.getByTestId("member-key-created-warning")).toBeTruthy();
		expect(screen.getByTestId("member-key-create-done")).toBeTruthy();
	});

	it("maps a 409 legacy-template rejection to the readable no-config message", async () => {
		mocks.createKey.mockReturnValue({
			unwrap: () =>
				Promise.reject({
					status: 409,
					message:
						"team has no usable shared provider configuration yet; ask an administrator to add explicit provider keys to the team's shared key",
				}),
		});
		render(<CreateMemberKeySheet open onOpenChange={vi.fn()} />);

		fireEvent.click(screen.getByTestId("member-key-create-submit"));
		const alert = await screen.findByTestId("member-key-create-error");
		expect(alert.textContent).toContain("users.memberKeys.create.errorNoTeamConfig");
	});
});