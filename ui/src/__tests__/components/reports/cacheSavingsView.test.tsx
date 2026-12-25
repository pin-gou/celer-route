// @vitest-environment jsdom
//
// Phase 3 (K2) + Phase 7 — cache-savings must consume the backend's flat
// response shape, degrade gracefully when the tracker block or log store is
// absent, and forward the shared report window parameters.
import { render, screen } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import type { CacheSavingsResponse } from "@/lib/store/apis/reportsApi";

const mocks = vi.hoisted(() => ({
	data: undefined as CacheSavingsResponse | undefined,
	error: undefined as unknown,
	queryParams: undefined as unknown,
	windowState: { window: "30d", start_time: "", end_time: "" },
}));

vi.mock("@/lib/store", () => ({
	useGetCacheSavingsQuery: (params: unknown) => {
		mocks.queryParams = params;
		return {
			data: mocks.error ? undefined : mocks.data,
			isLoading: false,
			isError: !!mocks.error,
			error: mocks.error,
			refetch: vi.fn(),
			isFetching: false,
		};
	},
	getErrorMessage: (e: unknown) => String(e),
}));

vi.mock("nuqs", async (importOriginal) => {
	const actual = await importOriginal<typeof import("nuqs")>();
	return {
		...actual,
		useQueryStates: () => [mocks.windowState, vi.fn()],
	};
});

vi.mock("react-i18next", () => ({
	useTranslation: () => ({
		t: (key: string) => key,
	}),
}));

import CacheSavingsView from "@/app/workspace/reports/cache-savings/views/cacheSavingsView";

const flatResponse: CacheSavingsResponse = {
	period: { start: "2026-09-01T00:00:00Z", end: "2026-09-30T00:00:00Z" },
	currency: "USD",
	hits: 50,
	direct_hits: 30,
	semantic_hits: 20,
	requests: 100,
	hit_rate: 0.5,
	saved_input_tokens: 400000,
	estimated_saved_cost: 66.67,
	actual_cost: 100,
	prompt_tokens: 1000000,
	tracker: { hits: 3, misses: 7, hit_rate: 0.3, saved_input_tokens: 42, saved_cost: 1.5 },
	note: "estimated_saved_cost prices cached tokens at the missed-request rate",
};

describe("CacheSavingsView contract (K2)", () => {
	beforeEach(() => {
		mocks.data = flatResponse;
		mocks.error = undefined;
		mocks.queryParams = undefined;
		mocks.windowState = { window: "30d", start_time: "", end_time: "" };
	});

	it("renders the backend flat response fields and tracker", () => {
		render(<CacheSavingsView />);

		expect(screen.getByTestId("cache-savings-hit-requests").textContent).toBe("50");
		expect(screen.getByTestId("cache-savings-hit-tokens").textContent).toBe("400,000");
		expect(screen.getByTestId("cache-savings-amount").textContent).toBe("$66.67");
		expect(screen.getByTestId("cache-savings-direct-hits").textContent).toBe("30");
		expect(screen.getByTestId("cache-savings-semantic-hits").textContent).toBe("20");
		expect(screen.getByTestId("cache-savings-hit-rate").textContent).toBe("50.0%");
		expect(screen.getByTestId("cache-savings-process-hits").textContent).toBe("3");
		expect(screen.getByTestId("cache-savings-note").textContent).toBe("cacheSavings.noteEstimatedSavings");
		expect(screen.getByTestId("cache-savings-note").textContent).not.toContain("missed-request rate");
		expect(screen.getByTestId("cache-savings-note").getAttribute("title")).toContain("missed-request rate");
		expect(screen.getByTestId("report-window-picker")).toBeTruthy();
	});

	it("forwards custom window bounds to the query", () => {
		mocks.windowState = { window: "custom", start_time: "2026-09-01", end_time: "2026-09-30" };
		render(<CacheSavingsView />);

		expect(mocks.queryParams).toMatchObject({
			start: "2026-09-01T00:00:00Z",
			end: "2026-09-30T23:59:59Z",
		});
	});

	it("renders without a tracker and surfaces the log-store note", () => {
		mocks.data = {
			...flatResponse,
			tracker: undefined,
			note: "log store not configured; only the process-lifetime tracker is available",
			hits: 0,
			direct_hits: 0,
			semantic_hits: 0,
			requests: 0,
			hit_rate: 0,
			saved_input_tokens: 0,
			estimated_saved_cost: 0,
			actual_cost: 0,
			prompt_tokens: 0,
		};

		render(<CacheSavingsView />);

		expect(screen.getByTestId("cache-savings-note").textContent).toBe("cacheSavings.noteLogStoreMissing");
		expect(screen.getByTestId("cache-savings-note").textContent).not.toContain("log store not configured");
		expect(screen.getByTestId("cache-savings-note").getAttribute("title")).toContain("log store not configured");
		expect(screen.queryByTestId("cache-savings-process-hits")).toBeNull();
		expect(screen.getByTestId("cache-savings-no-tracker")).toBeTruthy();
	});

	it("localizes window parameter errors and keeps the raw text in the tooltip", () => {
		mocks.error = new Error("end_time must be after start_time");
		render(<CacheSavingsView />);

		const errorEl = screen.getByTestId("cache-savings-error");
		expect(errorEl.textContent).toBe("cacheSavings.errors.invalidWindow");
		expect(errorEl.textContent).not.toContain("end_time");
		expect(errorEl.getAttribute("title")).toContain("end_time");
	});
});