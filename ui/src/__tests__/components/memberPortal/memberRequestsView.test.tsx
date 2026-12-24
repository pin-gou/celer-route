// @vitest-environment jsdom
//
// Phase 2 — member request history: extend_quota rows surface the requested
// budget total and reset window so members can verify what they asked for.
import { render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import type { ReactNode } from "react";

const mocks = vi.hoisted(() => ({
	requests: [
		{
			id: "kr-1",
			user_id: "u-1",
			team_id: "t-1",
			team_name: "Platform",
			kind: "extend_quota",
			purpose: "More budget for evals",
			budget_limit: 100,
			reset_duration: "1M",
			status: "pending",
			created_at: "2026-12-24T00:00:00Z",
			updated_at: "2026-12-24T00:00:00Z",
		},
	],
}));

vi.mock("@/lib/store", () => ({
	useListMyKeyRequestsQuery: () => ({
		data: { key_requests: mocks.requests, total: mocks.requests.length, limit: 100, offset: 0 },
		isLoading: false,
		isFetching: false,
		isError: false,
		error: undefined,
		refetch: vi.fn(),
	}),
	useCancelKeyRequestMutation: () => [vi.fn(), { isLoading: false }],
	useSubmitKeyRequestMutation: () => [vi.fn(), { isLoading: false }],
	useMemberMeQuery: () => ({ data: { teams: [] }, isLoading: false }),
	useMemberQuotaQuery: () => ({ data: { scopes: [] }, isLoading: false }),
	useMemberJoinableTeamsQuery: () => ({ data: { teams: [] }, isFetching: false, isError: false }),
	getErrorMessage: (error: unknown) => String(error),
}));

vi.mock("sonner", () => ({
	toast: { success: vi.fn(), warning: vi.fn(), error: vi.fn() },
}));

vi.mock("react-i18next", () => ({
	initReactI18next: { type: "3rdParty", init: () => {} },
	useTranslation: () => ({
		t: (key: string, options?: Record<string, unknown>) => {
			if (options && typeof options.defaultValue === "string") return options.defaultValue;
			if (options && typeof options.duration === "string") return `${key}:${options.duration}`;
			return key;
		},
		i18n: { language: "en", options: { ns: [] }, services: {} },
	}),
	Trans: ({ children }: { children: ReactNode }) => children,
}));

import MemberRequestsView from "@/app/member/requests/views/memberRequestsView";

describe("MemberRequestsView — extend_quota row details", () => {
	it("shows the requested budget and reset window on the member row", () => {
		render(<MemberRequestsView />);
		expect(screen.getByTestId("member-request-budget-kr-1").textContent).toContain("100.00");
		expect(screen.getByTestId("member-request-reset-duration-kr-1").textContent).toContain("Monthly");
	});
});