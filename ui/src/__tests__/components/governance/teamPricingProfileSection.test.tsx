// @vitest-environment jsdom
//
// Phase 6 (R5/T4) — team pricing profile section: read badge, validation,
// save (PUT) and reset-to-default (DELETE).
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import type { ReactNode } from "react";
import type { TeamPricingProfile } from "@/lib/store/apis/reportsApi";

const mocks = vi.hoisted(() => ({
	profiles: [] as TeamPricingProfile[],
	listError: undefined as unknown,
	listLoading: false,
	refetch: vi.fn(),
	upsert: vi.fn(),
	remove: vi.fn(),
}));

vi.mock("@/lib/store", () => ({
	useListTeamPricingProfilesQuery: () => ({
		data: mocks.listError ? undefined : { rows: mocks.profiles },
		isLoading: mocks.listLoading,
		isError: !!mocks.listError,
		error: mocks.listError,
		refetch: mocks.refetch,
	}),
	useUpsertTeamPricingProfileMutation: () => [(arg: unknown) => ({ unwrap: () => mocks.upsert(arg) }), { isLoading: false }],
	useDeleteTeamPricingProfileMutation: () => [(arg: unknown) => ({ unwrap: () => mocks.remove(arg) }), { isLoading: false }],
	getErrorMessage: (e: unknown) => (e instanceof Error ? e.message : String(e)),
}));

vi.mock("sonner", () => ({
	toast: { success: vi.fn(), error: vi.fn() },
}));

vi.mock("react-i18next", async (importOriginal) => {
	const actual = await importOriginal<typeof import("react-i18next")>();
	return {
		...actual,
		useTranslation: () => ({
			t: (key: string, opts?: Record<string, unknown>) => {
				if (opts && Object.keys(opts).length > 0) {
					return `${key}:${Object.values(opts).join("/")}`;
				}
				return key;
			},
			i18n: { language: "en", options: { ns: [] }, services: {} },
		}),
		Trans: ({ children }: { children?: ReactNode }) => children,
	};
});

import TeamPricingProfileSection from "@/app/workspace/governance/teams/$teamId/views/teamPricingProfileSection";

describe("TeamPricingProfileSection (Phase 6)", () => {
	beforeEach(() => {
		mocks.profiles = [];
		mocks.listError = undefined;
		mocks.listLoading = false;
		mocks.refetch.mockReset();
		mocks.upsert.mockReset();
		mocks.upsert.mockResolvedValue({ id: "p1", team_id: "team-1", mode: "standard", margin_multiplier: 1.5 });
		mocks.remove.mockReset();
		mocks.remove.mockResolvedValue({ ok: true });
	});

	it("shows the default standard price badge when the team has no profile", () => {
		render(<TeamPricingProfileSection teamId="team-1" />);
		expect(screen.getByTestId("team-pricing-profile")).toBeTruthy();
		expect(screen.getByTestId("team-pricing-profile-badge-mode").textContent).toBe("teams.pricingProfile.badgeDefault");
	});

	it("shows the configured standard margin or actual mode badge", () => {
		mocks.profiles = [{ id: "p1", team_id: "team-1", mode: "standard", margin_multiplier: 1.25 }];
		const { unmount } = render(<TeamPricingProfileSection teamId="team-1" />);
		expect(screen.getByTestId("team-pricing-profile-badge-mode").textContent).toContain("1.25");
		unmount();

		mocks.profiles = [{ id: "p2", team_id: "team-1", mode: "actual", margin_multiplier: 1 }];
		render(<TeamPricingProfileSection teamId="team-1" />);
		expect(screen.getByTestId("team-pricing-profile-badge-mode").textContent).toBe("teams.pricingProfile.modeActual");
	});

	it("validates margin >= 1 inline and saves the profile through PUT", async () => {
		render(<TeamPricingProfileSection teamId="team-1" />);
		fireEvent.click(screen.getByTestId("team-pricing-profile-edit"));
		expect(screen.getByTestId("team-pricing-profile-sheet")).toBeTruthy();

		// Reset is disabled when there is no existing profile to delete.
		expect((screen.getByTestId("team-pricing-profile-reset") as HTMLButtonElement).disabled).toBe(true);

		fireEvent.change(screen.getByTestId("team-pricing-profile-margin"), { target: { value: "0.5" } });
		fireEvent.click(screen.getByTestId("team-pricing-profile-save"));
		expect(await screen.findByTestId("team-pricing-profile-margin-error")).toBeTruthy();
		expect(mocks.upsert).not.toHaveBeenCalled();

		fireEvent.change(screen.getByTestId("team-pricing-profile-margin"), { target: { value: "1.5" } });
		fireEvent.click(screen.getByTestId("team-pricing-profile-save"));
		await waitFor(() => {
			expect(mocks.upsert).toHaveBeenCalledWith({
				teamID: "team-1",
				body: { mode: "standard", margin_multiplier: 1.5 },
			});
		});
	});

	it("offers a retry action when the pricing profile list fails to load", () => {
		mocks.listError = new Error("boom");
		render(<TeamPricingProfileSection teamId="team-1" />);
		const errorState = screen.getByTestId("team-pricing-profile-error");
		expect(errorState).toBeTruthy();
		expect(errorState.getAttribute("role")).toBe("alert");
		fireEvent.click(screen.getByTestId("team-pricing-profile-retry"));
		expect(mocks.refetch).toHaveBeenCalledTimes(1);
	});

	it("T4: shows a skeleton while loading and semantic headings", () => {
		mocks.listLoading = true;
		const { unmount } = render(<TeamPricingProfileSection teamId="team-1" />);
		expect(screen.getByTestId("team-pricing-profile-loading").querySelectorAll('[data-slot="skeleton"]').length).toBeGreaterThan(0);
		expect(screen.getByRole("heading", { level: 2 }).textContent).toContain("teams.pricingProfile.title");
		unmount();
	});

	it("T4: labels pricing controls and links hints/errors with aria-describedby", async () => {
		render(<TeamPricingProfileSection teamId="team-1" />);
		fireEvent.click(screen.getByTestId("team-pricing-profile-edit"));
		const margin = screen.getByTestId("team-pricing-profile-margin");
		expect(margin.getAttribute("aria-describedby")).toContain("team-pricing-profile-margin-hint");
		const mode = screen.getByTestId("team-pricing-profile-mode");
		expect(mode.getAttribute("aria-describedby")).toContain("team-pricing-profile-mode-hint");
		expect(screen.getByTestId("team-pricing-profile-sheet").className).toContain("w-full");

		fireEvent.change(margin, { target: { value: "0.5" } });
		fireEvent.click(screen.getByTestId("team-pricing-profile-save"));
		const error = await screen.findByTestId("team-pricing-profile-margin-error");
		expect(error.getAttribute("role")).toBe("alert");
		expect(margin.getAttribute("aria-describedby")).toContain("team-pricing-profile-margin-error");
	});

	it("shows server errors inline and resets an existing profile via DELETE", async () => {
		mocks.profiles = [{ id: "p1", team_id: "team-1", mode: "standard", margin_multiplier: 1.25 }];
		mocks.upsert.mockRejectedValueOnce(new Error("mode must be one of standard/actual"));
		render(<TeamPricingProfileSection teamId="team-1" />);
		fireEvent.click(screen.getByTestId("team-pricing-profile-edit"));

		fireEvent.click(screen.getByTestId("team-pricing-profile-save"));
		const formError = await screen.findByTestId("team-pricing-profile-form-error");
		expect(formError.textContent).toBe("teams.pricingProfile.errors.modeInvalid");
		expect(formError.textContent).not.toContain("standard/actual");
		expect(formError.getAttribute("title")).toContain("standard/actual");

		fireEvent.click(screen.getByTestId("team-pricing-profile-reset"));
		await waitFor(() => {
			expect(mocks.remove).toHaveBeenCalledWith("team-1");
		});
	});
});