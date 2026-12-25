// @vitest-environment jsdom
//
// Phase 3 (K1) — gateway-delta must send canonical accuracy values, render
// the canonical response, and export with start_time/end_time.
import { fireEvent, render, screen } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import type { GatewayDeltaResponse } from "@/lib/store/apis/reportsApi";

const mocks = vi.hoisted(() => ({
	queryParams: undefined as unknown,
	data: undefined as GatewayDeltaResponse | undefined,
}));

vi.mock("@/lib/store", () => ({
	useGetGatewayDeltaQuery: (params: unknown) => {
		mocks.queryParams = params;
		return { data: mocks.data, isLoading: false, error: undefined, isFetching: false };
	},
	getErrorMessage: (e: unknown) => String(e),
}));

vi.mock("@tanstack/react-router", () => ({
	Link: ({ children, ...props }: { children?: React.ReactNode }) => <a {...props}>{children}</a>,
}));

vi.mock("react-i18next", () => ({
	useTranslation: () => ({
		t: (key: string, opts?: { count?: number }) => (opts?.count !== undefined ? `${key}:${opts.count}` : key),
	}),
}));

import GatewayDeltaView from "@/app/workspace/reports/gateway-delta/views/gatewayDeltaView";

const sampleResponse: GatewayDeltaResponse = {
	period: { start: "2026-09-01T00:00:00Z", end: "2026-09-30T00:00:00Z" },
	currency: "USD",
	accuracy: "all",
	total: { requests: 10, tokens: 2000, cost_actual: 12, cost_standard: 20, delta: -8 },
	coverage: {
		models_priced: 1,
		models_total: 2,
		priced_actual_cost: 5.1,
		actual_cost_coverage_pct: 42.5,
		unpriced_actual_cost: 6.9,
	},
	providers: [
		{
			id: "openai",
			name: "OpenAI",
			provider: "openai",
			requests: 10,
			tokens: 2000,
			cost_actual: 12,
			cost_standard: 20,
			delta: -8,
			share_pct: 100,
			has_standard_price: true,
		},
	],
	models: [],
};

describe("GatewayDeltaView contract (K1)", () => {
	beforeEach(() => {
		mocks.queryParams = undefined;
		mocks.data = sampleResponse;
		vi.restoreAllMocks();
	});

	it("requests the canonical accuracy band by default and renders", () => {
		render(<GatewayDeltaView />);

		expect(mocks.queryParams).toMatchObject({ accuracy: "all" });
		expect(screen.queryByText("loadFailed")).toBeNull();
		expect(screen.getByTestId("gateway-delta-total")).toBeTruthy();
		expect(screen.getByTestId("gateway-delta-row-openai")).toBeTruthy();
		const coveragePct = screen.getByTestId("gateway-delta-coverage-pct");
		expect(coveragePct.textContent).toContain("42.5%");
	});

	it("exports with start_time/end_time and canonical accuracy", () => {
		const openSpy = vi.spyOn(window, "open").mockImplementation(() => null);
		render(<GatewayDeltaView />);

		fireEvent.click(screen.getByTestId("gateway-delta-export"));

		expect(openSpy).toHaveBeenCalledTimes(1);
		const url = new URL(String(openSpy.mock.calls[0][0]), "http://localhost");
		expect(url.pathname).toBe("/api/reports/gateway-delta/export");
		expect(url.searchParams.get("start_time")).toBe(sampleResponse.period.start);
		expect(url.searchParams.get("end_time")).toBe(sampleResponse.period.end);
		expect(url.searchParams.get("start")).toBeNull();
		expect(url.searchParams.get("end")).toBeNull();
		expect(url.searchParams.get("accuracy")).toBe("all");
	});
});