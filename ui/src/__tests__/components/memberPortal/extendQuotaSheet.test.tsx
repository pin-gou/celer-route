// @vitest-environment jsdom
//
// Phase 2 — member extend_quota sheet. Pins the current-quota / new-total
// overwrite preview and that the submitted payload carries reset_duration
// alongside budget_limit.
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import type { ReactNode } from "react";

const mocks = vi.hoisted(() => ({
	submit: vi.fn(),
	toastSuccess: vi.fn(),
	toastError: vi.fn(),
	me: {
		data: {
			user: { id: "u-1" },
			teams: [{ id: "t-1", name: "Platform", role: "member" }],
			is_admin: false,
		},
		isLoading: false,
	},
	quota: {
		data: {
			user_id: "u-1",
			note: "",
			scopes: [
				{
					model_config_id: "mc-1",
					model_name: "*",
					provider: null,
					budgets: [{ id: "b-1", max_limit: 50, reset_duration: "1M", current_usage: 12 }],
				},
			],
		},
		isLoading: false,
	},
}));

vi.mock("@/lib/store", () => ({
	useMemberMeQuery: () => mocks.me,
	useMemberQuotaQuery: () => mocks.quota,
	useSubmitKeyRequestMutation: () => [mocks.submit, { isLoading: false }],
	getErrorMessage: (error: unknown) => (error instanceof Error ? error.message : String(error)),
}));

vi.mock("sonner", () => ({
	toast: {
		success: (...args: unknown[]) => mocks.toastSuccess(...args),
		error: (...args: unknown[]) => mocks.toastError(...args),
	},
}));

vi.mock("react-i18next", () => ({
	initReactI18next: { type: "3rdParty", init: () => {} },
	useTranslation: () => ({
		t: (key: string, options?: Record<string, unknown>) => {
			if (options && typeof options.duration === "string") return `${key}:${options.duration}`;
			if (options && typeof options.defaultValue === "string") return options.defaultValue;
			return key;
		},
		i18n: { language: "en", options: { ns: [] }, services: {} },
	}),
	Trans: ({ children }: { children: ReactNode }) => children,
}));

import { ExtendQuotaSheet } from "@/app/member/requests/views/extendQuotaSheet";

describe("ExtendQuotaSheet — current quota, new total and reset_duration submit", () => {
	beforeEach(() => {
		mocks.submit.mockReset();
		mocks.toastSuccess.mockReset();
		mocks.toastError.mockReset();
		mocks.submit.mockReturnValue({ unwrap: () => Promise.resolve({ key_request: {} }) });
	});

	it("shows the current quota, previews the new total and submits reset_duration", async () => {
		const onOpenChange = vi.fn();
		render(<ExtendQuotaSheet open onOpenChange={onOpenChange} />);

		expect(screen.getByTestId("extend-quota-current-quota").textContent).toContain("50.00");
		expect(screen.getByTestId("extend-quota-new-total").textContent).toBe("—");
		expect(screen.getByTestId("extend-quota-overwrite-hint").textContent).toContain("users.keyRequests.newTotalHint");

		fireEvent.change(screen.getByTestId("extend-quota-budget"), { target: { value: "200" } });
		await waitFor(() => {
			expect(screen.getByTestId("extend-quota-new-total").textContent).toContain("200.00");
		});
		fireEvent.change(screen.getByTestId("extend-quota-purpose"), { target: { value: "More evals" } });
		fireEvent.click(screen.getByTestId("extend-quota-submit"));

		await waitFor(() => {
			expect(mocks.submit).toHaveBeenCalledTimes(1);
		});
		expect(mocks.submit).toHaveBeenCalledWith({
			kind: "extend_quota",
			team_id: "t-1",
			purpose: "More evals",
			budget_limit: 200,
			reset_duration: "1M",
		});
		await waitFor(() => {
			expect(mocks.toastSuccess).toHaveBeenCalledWith("users.keyRequests.submitted");
		});
		expect(onOpenChange).toHaveBeenCalledWith(false);
	});

	it("shows the empty current-quota state when the member has no wildcard budget", () => {
		const originalQuota = mocks.quota.data;
		mocks.quota.data = { user_id: "u-1", note: "", scopes: [] };
		try {
			render(<ExtendQuotaSheet open onOpenChange={() => {}} />);
			expect(screen.getByTestId("extend-quota-current-quota").textContent).toBe("users.keyRequests.currentQuotaNone");
		} finally {
			mocks.quota.data = originalQuota;
		}
	});
});