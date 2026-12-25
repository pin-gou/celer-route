// @vitest-environment jsdom
//
// Phase 3 (K1) + Phase 7 — gateway-delta must send canonical accuracy values,
// render the canonical response, forward window start_time/end_time, and
// export with start_time/end_time.
import { fireEvent, render, screen } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import type { GatewayDeltaResponse } from "@/lib/store/apis/reportsApi";

const mocks = vi.hoisted(() => ({
	queryParams: undefined as unknown,
	data: undefined as GatewayDeltaResponse | undefined,
	error: undefined as unknown,
	windowState: { window: "30d", start_time: "", end_time: "" },
}));

vi.mock("@/lib/store", () => ({
	useGetGatewayDeltaQuery: (params: unknown) => {
		mocks.queryParams = params;
		return { data: mocks.error ? undefined : mocks.data, isLoading: false, error: mocks.error, isFetching: false };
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
		mocks.error = undefined;
		mocks.windowState = { window: "30d", start_time: "", end_time: "" };
		vi.restoreAllMocks();
	});

	it("requests the canonical accuracy band by default and renders", () => {
		render(<GatewayDeltaView />);

		expect(mocks.queryParams).toMatchObject({ accuracy: "all" });
		expect(screen.queryByText("loadFailed")).toBeNull();
		expect(screen.getByTestId("gateway-delta-total")).toBeTruthy();
		expect(screen.getByTestId("gateway-delta-row-openai")).toBeTruthy();
		expect(screen.getByTestId("report-window-picker")).toBeTruthy();
		const coveragePct = screen.getByTestId("gateway-delta-coverage-pct");
		expect(coveragePct.textContent).toContain("42.5%");
	});

	it("forwards custom window bounds as start_time/end_time parameters", () => {
		mocks.windowState = { window: "custom", start_time: "2026-09-01", end_time: "2026-09-30" };
		render(<GatewayDeltaView />);

		expect(mocks.queryParams).toMatchObject({
			accuracy: "all",
			start: "2026-09-01T00:00:00Z",
			end: "2026-09-30T23:59:59Z",
		});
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

	it("localizes backend notes and exposes the accuracy enum explanation", () => {
		mocks.data = {
			...sampleResponse,
			note: "standard_prices covers 42.5% of actual cost (1/2 models priced); unpriced models contribute actual only, so their delta equals their actual cost",
		};
		render(<GatewayDeltaView />);

		const note = screen.getByTestId("gateway-delta-note");
		expect(note.textContent).toBe("gatewayDelta.noteCoverageGap");
		expect(note.textContent).not.toContain("standard_prices covers");
		expect(note.getAttribute("title")).toContain("standard_prices covers 42.5%");
		expect(screen.getByTestId("gateway-delta-accuracy-help").textContent).toBe("gatewayDelta.accuracyHelp");
	});

	it("maps invalid accuracy parameter errors to a localized message", () => {
		mocks.error = new Error('invalid accuracy "auto"; want provider_reported|gateway_estimated|unknown|all');
		render(<GatewayDeltaView />);

		const errorEl = screen.getByTestId("gateway-delta-error");
		expect(errorEl.textContent).toBe("gatewayDelta.errors.invalidAccuracy");
		expect(errorEl.textContent).not.toContain("invalid accuracy");
		expect(errorEl.getAttribute("title")).toContain("invalid accuracy");
	});
});