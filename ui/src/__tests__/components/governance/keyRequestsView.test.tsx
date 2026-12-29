// @vitest-environment jsdom
//
// Phase 2 — admin key-request queue: extend_quota rows show the requested
// reset window and approval consumes member_quota_applied so an approved
// status flip that did not change the quota surfaces a warning toast.
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import type { ReactNode } from "react";

const mocks = vi.hoisted(() => ({
	approve: vi.fn(),
	reject: vi.fn(),
	toastSuccess: vi.fn(),
	toastWarning: vi.fn(),
	toastError: vi.fn(),
	lastParams: undefined as Record<string, unknown> | undefined,
	teamQuery: "" as string | null,
	setTeamID: vi.fn(),
	statusQuery: "" as string | null,
	setStatus: vi.fn(),
	total: 3,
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
		{
			id: "kr-2",
			user_id: "u-1",
			team_id: "t-1",
			team_name: "Platform",
			kind: "add_vk",
			purpose: "Need a key for CI",
			status: "approved",
			virtual_key_id: "vk-7",
			virtual_key_name: "Platform Dev Key",
			created_at: "2026-12-24T00:00:00Z",
			updated_at: "2026-12-24T00:00:00Z",
		},
		{
			id: "kr-3",
			user_id: "u-1",
			team_id: "t-1",
			team_name: "Platform",
			kind: "add_vk",
			purpose: "Need another key",
			status: "pending",
			created_at: "2026-12-24T00:00:00Z",
			updated_at: "2026-12-24T00:00:00Z",
		},
	],
}));

vi.mock("@/lib/store", () => ({
	useListAllKeyRequestsQuery: (params?: Record<string, unknown>) => {
		mocks.lastParams = params;
		return {
			data: { key_requests: mocks.requests, total: mocks.total, limit: 25, offset: params?.offset ?? 0 },
			isLoading: false,
			isFetching: false,
			isError: false,
			error: undefined,
			refetch: vi.fn(),
		};
	},
	useListUsersQuery: () => ({ data: { users: [] } }),
	useApproveKeyRequestMutation: () => [mocks.approve, { isLoading: false }],
	useRejectKeyRequestMutation: () => [mocks.reject, { isLoading: false }],
	useGetVirtualKeysQuery: () => ({ data: { virtual_keys: [] }, isFetching: false, isError: false }),
	useGetVirtualKeyQuery: () => ({ data: undefined }),
	getErrorMessage: (error: unknown) => String(error),
}));

vi.mock("nuqs", async (importOriginal) => {
	const actual = await importOriginal<typeof import("nuqs")>();
	const React = await import("react");
	return {
		...actual,
		useQueryState: (key: string) => {
			const [value, setValue] = React.useState<string | null>(key === "status" ? mocks.statusQuery : mocks.teamQuery);
			return [
				value,
				(next: string | null) => {
					if (key === "status") {
						mocks.setStatus(next);
						mocks.statusQuery = next;
					} else {
						mocks.setTeamID(next);
						mocks.teamQuery = next;
					}
					setValue(next);
				},
			];
		},
	};
});

vi.mock("@tanstack/react-router", () => ({
	Link: ({
		to,
		search,
		params,
		children,
		...rest
	}: {
		to: string;
		search?: Record<string, string>;
		params?: Record<string, string>;
		children?: ReactNode;
	}) => {
		const resolved = to.replace(/\$\w+/g, (k) => params?.[k.slice(1)] ?? k);
		const query = search ? `?${new URLSearchParams(search).toString()}` : "";
		return (
			<a href={`${resolved}${query}`} {...rest}>
				{children}
			</a>
		);
	},
}));

vi.mock("sonner", () => ({
	toast: {
		success: (...args: unknown[]) => mocks.toastSuccess(...args),
		warning: (...args: unknown[]) => mocks.toastWarning(...args),
		error: (...args: unknown[]) => mocks.toastError(...args),
	},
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

import KeyRequestsView from "@/app/workspace/governance/key-requests/views/keyRequestsView";

// Radix Select calls scrollIntoView when the option list opens; jsdom lacks it.
if (typeof Element !== "undefined" && !Element.prototype.scrollIntoView) {
	Element.prototype.scrollIntoView = () => {};
}

describe("KeyRequestsView — extend_quota row and approval feedback", () => {
	beforeEach(() => {
		mocks.approve.mockReset();
		mocks.reject.mockReset();
		mocks.toastSuccess.mockReset();
		mocks.toastWarning.mockReset();
		mocks.toastError.mockReset();
		mocks.setTeamID.mockReset();
		mocks.setStatus.mockReset();
		mocks.lastParams = undefined;
		mocks.teamQuery = "";
		mocks.statusQuery = "";
		mocks.total = 3;
	});

	it("shows the requested budget and formatted reset window on the row", () => {
		render(<KeyRequestsView />);
		expect(screen.getByTestId("key-requests-budget-kr-1").textContent).toContain("100.00");
		expect(screen.getByTestId("key-requests-reset-duration-kr-1").textContent).toContain("Monthly");
	});

	it("shows the linked virtual key name and id on request rows", () => {
		render(<KeyRequestsView />);
		const cell = screen.getByTestId("key-requests-virtual-key-kr-2");
		expect(cell.textContent).toContain("Platform Dev Key");
		expect(cell.textContent).toContain("vk-7");
		expect(screen.getByTestId("key-requests-virtual-key-kr-3").textContent).toContain("—");
	});

	it("warns instead of a plain success toast when member_quota_applied is false", async () => {
		mocks.approve.mockReturnValue({
			unwrap: () => Promise.resolve({ key_request: { id: "kr-1" }, member_quota_applied: false }),
		});
		render(<KeyRequestsView />);
		fireEvent.click(screen.getByTestId("key-requests-approve-kr-1"));

		// The dialog prefills the applicant's budget and reset window.
		expect((screen.getByTestId("key-request-budget-limit") as HTMLInputElement).value).toBe("100");
		fireEvent.click(screen.getByTestId("key-request-approve-submit"));

		await waitFor(() => {
			expect(mocks.approve).toHaveBeenCalledTimes(1);
		});
		expect(mocks.approve.mock.calls[0][0]).toEqual({
			reqID: "kr-1",
			body: { decision_note: undefined, budget_limit: 100, reset_duration: "1M", virtual_key_id: undefined },
		});
		await waitFor(() => {
			expect(mocks.toastWarning).toHaveBeenCalledWith("keyRequestsAdmin.approvedNotApplied");
		});
		expect(mocks.toastSuccess).not.toHaveBeenCalled();
	});

	it("shows the normal success toast when the quota was applied", async () => {
		mocks.approve.mockReturnValue({
			unwrap: () => Promise.resolve({ key_request: { id: "kr-1" }, member_quota_applied: true }),
		});
		render(<KeyRequestsView />);
		fireEvent.click(screen.getByTestId("key-requests-approve-kr-1"));
		fireEvent.click(screen.getByTestId("key-request-approve-submit"));

		await waitFor(() => {
			expect(mocks.toastSuccess).toHaveBeenCalledWith("keyRequestsAdmin.approved");
		});
		expect(mocks.toastWarning).not.toHaveBeenCalled();
	});

	it("sends the kind filter to the server and renders returned rows without client-side re-filtering", async () => {
		render(<KeyRequestsView />);
		fireEvent.keyDown(screen.getByTestId("key-requests-kind-filter"), { key: "ArrowDown" });
		fireEvent.click(await screen.findByRole("option", { name: "keyRequests.kind_extend_quota" }));

		await waitFor(() => {
			expect(mocks.lastParams?.kind).toBe("extend_quota");
		});
		// The mock returns mixed kinds, as a server response would only do if
		// the backend ignored the filter. The view must not re-filter the page.
		expect(screen.getByTestId("key-requests-row-kr-1")).toBeTruthy();
		expect(screen.getByTestId("key-requests-row-kr-2")).toBeTruthy();
		expect(screen.getByTestId("key-requests-row-kr-3")).toBeTruthy();
	});

	it("uses the server total for pagination offset requests", async () => {
		mocks.total = 60;
		render(<KeyRequestsView />);
		fireEvent.click(screen.getByTestId("key-requests-pagination-next-btn"));
		await waitFor(() => {
			expect(mocks.lastParams?.offset).toBe(25);
		});
	});

	it("prefilters by the team_id query param and lets the admin clear it", async () => {
		mocks.teamQuery = "team-9";
		render(<KeyRequestsView />);
		expect(mocks.lastParams?.team_id).toBe("team-9");
		expect(screen.getByTestId("key-requests-team-filter-banner")).toBeTruthy();
		expect(screen.getByTestId("key-requests-team-filter-open-team").getAttribute("href")).toBe("/workspace/governance/teams/team-9");

		fireEvent.click(screen.getByTestId("key-requests-team-filter-clear"));
		await waitFor(() => {
			expect(mocks.setTeamID).toHaveBeenCalledWith(null);
		});
		await waitFor(() => {
			expect(mocks.lastParams?.team_id).toBeUndefined();
		});
	});

	it("prefilters pending requests from the status query param", async () => {
		mocks.teamQuery = "team-9";
		mocks.statusQuery = "pending";
		render(<KeyRequestsView />);
		expect(mocks.lastParams).toMatchObject({ team_id: "team-9", status: "pending" });

		fireEvent.keyDown(screen.getByTestId("key-requests-status-filter"), { key: "ArrowDown" });
		fireEvent.click(await screen.findByRole("option", { name: "keyRequests.status_approved" }));
		await waitFor(() => {
			expect(mocks.setStatus).toHaveBeenCalledWith("approved");
		});
		await waitFor(() => {
			expect(mocks.lastParams?.status).toBe("approved");
		});
	});
});