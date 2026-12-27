// @vitest-environment jsdom
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import type { ReactNode } from "react";

const mocks = vi.hoisted(() => ({
	listRequests: {
		data: {
			key_requests: [
				{
					id: "kr-extend",
					user_id: "u-1",
					requester_email: "member@example.com",
					team_id: "team-a",
					kind: "extend_quota",
					purpose: "more quota",
					status: "pending",
					created_at: "2026-12-26T00:00:00Z",
					updated_at: "2026-12-26T00:00:00Z",
				},
				{
					id: "kr-join",
					user_id: "u-2",
					requester_email: "new@example.com",
					team_id: "team-a",
					kind: "join_team",
					purpose: "join team",
					status: "pending",
					created_at: "2026-12-26T00:00:00Z",
					updated_at: "2026-12-26T00:00:00Z",
				},
			],
			total: 2,
			limit: 100,
			offset: 0,
		},
		isLoading: false,
		isFetching: false,
		error: undefined as unknown,
		refetch: vi.fn(),
	},
	approve: vi.fn(),
	reject: vi.fn(),
	toastSuccess: vi.fn(),
	toastError: vi.fn(),
}));

vi.mock("@/lib/store", () => ({
	useListMemberTeamKeyRequestsQuery: () => mocks.listRequests,
	useApproveMemberTeamKeyRequestMutation: () => [mocks.approve, { isLoading: false }],
	useRejectMemberTeamKeyRequestMutation: () => [mocks.reject, { isLoading: false }],
	getErrorMessage: (error: unknown) => (error instanceof Error ? error.message : String(error)),
}));

vi.mock("react-i18next", () => ({
	initReactI18next: { type: "3rdParty", init: () => {} },
	useTranslation: () => ({
		t: (key: string, opts?: Record<string, unknown>) => (opts ? key.replace(/\{\{(\w+)\}\}/g, (_m, k) => String(opts[k] ?? "")) : key),
		i18n: { language: "en", options: { ns: [] }, services: {} },
	}),
	Trans: ({ children }: { children: ReactNode }) => children,
}));

vi.mock("sonner", () => ({ toast: { success: mocks.toastSuccess, error: mocks.toastError } }));

import TeamWorkspaceRequestsTab from "@/app/member/teams/$teamId/views/teamWorkspaceRequestsTab";
import TeamWorkspaceOverviewTab from "@/app/member/teams/$teamId/views/teamWorkspaceOverviewTab";
import type { MemberTeamWorkspaceOverview } from "@/lib/store/apis/memberTeamWorkspaceApi";

const overview: MemberTeamWorkspaceOverview = {
	id: "team-a",
	name: "Team A",
	description: "desc",
	my_role: "owner",
	member_count: 2,
	invited_count: 1,
	budgets: [{ id: "b-1", max_limit: 100, current_usage: 25, reset_duration: "1M", last_reset: "2026-12-01T00:00:00Z", effective_max: 100 }],
	rate_limit: null,
	model_policies: [
		{
			id: "p-1",
			team_id: "team-a",
			provider: "openai",
			allowed_models: ["gpt-4o"],
			blacklisted_models: ["o1"],
			created_at: "2026-12-01T00:00:00Z",
			updated_at: "2026-12-01T00:00:00Z",
		},
	],
	model_policy_summary: { policy_count: 1, restricted_provider_count: 1 },
	shared_template_virtual_keys: [{ id: "vk-template", name: "Shared Template", is_active: true, status: "active", expires_at: null }],
	team_pricing_profile: { team_id: "team-a", mode: "standard", margin_multiplier: 1.2, configured: true },
	onboarding_pipeline: {
		active_members: 2,
		pending_invitations: 3,
		expiring_soon_invitations: 1,
		expiring_window_hours: 48,
		expired_invitations: 2,
		pending_join_requests: 1,
	},
};

describe("TeamWorkspaceOverviewTab", () => {
	it("renders read-only budgets, policies, pricing profile and safe shared template key view", () => {
		render(<TeamWorkspaceOverviewTab overview={overview} />);
		expect(screen.getByTestId("member-team-overview")).toBeTruthy();
		expect(screen.getByTestId("member-team-overview-budget-b-1").textContent).toContain("$25.00 / $100.00");
		expect(screen.getByTestId("member-team-overview-model-policies").textContent).toContain("openai");
		expect(screen.getByTestId("member-team-overview-pricing-profile").textContent).toContain("×1.2");
		const shared = screen.getByTestId("member-team-overview-shared-keys").textContent ?? "";
		expect(shared).toContain("Shared Template");
		expect(shared).toContain("vk-template");
		// Safe view never leaks provider key/config metadata fields.
		expect(shared).not.toContain("provider_configs");
		expect(shared).not.toContain("config_hash");
		const pipeline = screen.getByTestId("member-team-overview-onboarding-pipeline");
		expect(screen.getByTestId("member-team-overview-pipeline-active-members").textContent).toBe("2");
		expect(screen.getByTestId("member-team-overview-pipeline-pending-invitations").textContent).toBe("3");
		expect(screen.getByTestId("member-team-overview-pipeline-expiring-invitations").textContent).toBe("1");
		expect(screen.getByTestId("member-team-overview-pipeline-expired-invitations").textContent).toBe("2");
		expect(screen.getByTestId("member-team-overview-pipeline-pending-join-requests").textContent).toBe("1");
		expect(pipeline.textContent).not.toContain("token");
	});

	it("exposes pipeline navigation actions when a tab callback is provided", () => {
		const onNavigateTab = vi.fn();
		render(<TeamWorkspaceOverviewTab overview={overview} onNavigateTab={onNavigateTab} />);
		fireEvent.click(screen.getByTestId("member-team-overview-open-invitations"));
		fireEvent.click(screen.getByTestId("member-team-overview-open-requests"));
		expect(onNavigateTab).toHaveBeenCalledWith("invitations");
		expect(onNavigateTab).toHaveBeenCalledWith("requests");
	});
});

describe("TeamWorkspaceRequestsTab", () => {
	beforeEach(() => {
		mocks.approve.mockReset();
		mocks.reject.mockReset();
		mocks.toastSuccess.mockReset();
		mocks.toastError.mockReset();
	});

	it("blocks extend_quota in UI and allows approving team-scope requests", async () => {
		mocks.approve.mockResolvedValue({});
		render(<TeamWorkspaceRequestsTab teamID="team-a" />);

		expect(screen.getByTestId("member-team-requests-table")).toBeTruthy();
		// extend_quota has no approve/reject buttons, only the platform-admin marker.
		expect(screen.queryByTestId("member-team-request-approve-kr-extend")).toBeNull();
		expect(screen.getByTestId("member-team-request-admin-only-kr-extend")).toBeTruthy();

		fireEvent.click(screen.getByTestId("member-team-request-approve-kr-join"));
		const sheet = await screen.findByTestId("member-team-request-decision-sheet");
		expect(sheet).toBeTruthy();
		fireEvent.click(screen.getByTestId("member-team-request-decision-submit"));
		await waitFor(() => {
			expect(mocks.approve).toHaveBeenCalledWith({
				teamID: "team-a",
				reqID: "kr-join",
				body: {},
			});
		});
	});

	it("requires a rejection reason before calling the reject mutation", async () => {
		render(<TeamWorkspaceRequestsTab teamID="team-a" />);
		fireEvent.click(screen.getByTestId("member-team-request-reject-kr-join"));
		await screen.findByTestId("member-team-request-decision-sheet");
		fireEvent.click(screen.getByTestId("member-team-request-decision-submit"));
		await waitFor(() => {
			expect(mocks.toastError).toHaveBeenCalled();
		});
		expect(mocks.reject).not.toHaveBeenCalled();
	});
});