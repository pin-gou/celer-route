// @vitest-environment jsdom
//
// Phase 7 — cost allocation page: reads explicit cost_standard/cost_billed/
// cost_actual/delta fields, shows price_mode + pricing_as_of + window caliber,
// degrades the old 1.4x forecast card to a budget-forecast link, localizes
// errors, and links top rows to the matching surface.
import { fireEvent, render, screen } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import type { CostSummaryResponse } from "@/lib/store/apis/reportsApi";

const mocks = vi.hoisted(() => ({
	data: undefined as CostSummaryResponse | undefined,
	error: undefined as unknown,
	queryParams: undefined as unknown,
	windowState: { window: "30d", start_time: "", end_time: "" },
	refetch: vi.fn(),
}));

vi.mock("@/lib/store", () => ({
	useGetCostSummaryQuery: (params: unknown) => {
		mocks.queryParams = params;
		return {
			data: mocks.error ? undefined : mocks.data,
			isLoading: false,
			isError: !!mocks.error,
			error: mocks.error,
			refetch: mocks.refetch,
			isFetching: false,
		};
	},
	getErrorMessage: (e: unknown) => (e instanceof Error ? e.message : String(e)),
}));

vi.mock("nuqs", async (importOriginal) => {
	const actual = await importOriginal<typeof import("nuqs")>();
	return {
		...actual,
		useQueryStates: () => [mocks.windowState, vi.fn()],
	};
});

vi.mock("@tanstack/react-router", () => ({
	Link: ({
		to,
		params,
		search,
		children,
		...rest
	}: {
		to: string;
		params?: Record<string, string>;
		search?: Record<string, unknown>;
		children?: React.ReactNode;
	}) => {
		const resolved = to.replace(/\$\w+/g, (k) => params?.[k.slice(1)] ?? k);
		const query = search
			? `?${new URLSearchParams(Object.fromEntries(Object.entries(search).map(([k, v]) => [k, Array.isArray(v) ? v.join(",") : String(v)]))).toString()}`
			: "";
		return (
			<a href={`${resolved}${query}`} {...rest}>
				{children}
			</a>
		);
	},
}));

vi.mock("react-i18next", () => ({
	useTranslation: () => ({
		t: (key: string, opts?: Record<string, unknown>) =>
			opts && Object.keys(opts).length > 0 ? `${key}:${Object.values(opts).join("|")}` : key,
	}),
}));

import CostView from "@/app/workspace/reports/cost/views/costView";

const sampleSummary: CostSummaryResponse = {
	dimension: "team_id",
	period: { start: "2026-09-01T00:00:00Z", end: "2026-09-30T23:59:59Z" },
	price_mode: "standard",
	pricing_as_of: "2026-09-30T23:59:59Z",
	currency: "USD",
	total: { cost: 5, cost_standard: 0.02, cost_billed: 0.03, cost_actual: 5, delta: 4.98 },
	rows: [
		{
			id: "team-1",
			name: "Team One",
			requests: 2,
			tokens: 1500,
			cost: 5,
			cost_standard: 0.02,
			cost_billed: 0.03,
		},
	],
};

describe("CostView Phase 7", () => {
	beforeEach(() => {
		mocks.data = sampleSummary;
		mocks.error = undefined;
		mocks.queryParams = undefined;
		mocks.windowState = { window: "30d", start_time: "", end_time: "" };
		mocks.refetch.mockReset();
	});

	it("renders explicit standard / billed / actual / delta fields and meta", () => {
		render(<CostView />);

		expect(mocks.queryParams).toMatchObject({
			dimension: "team_id",
			price_mode: "standard",
			include_actual: true,
		});
		expect(screen.getByTestId("cost-report-total").textContent).toBe("$5.00");
		expect(screen.getByTestId("cost-report-standard").textContent).toBe("$0.02");
		expect(screen.getByTestId("cost-report-billed").textContent).toBe("$0.03");
		expect(screen.getByTestId("cost-report-delta").textContent).toBe("$4.98");
		expect(screen.getByTestId("cost-report-price-mode-value").textContent).toContain("cost.priceMode_standard");
		expect(screen.getByTestId("cost-report-window").textContent).toContain("cost.windowMeta");
		expect(screen.getByTestId("cost-report-pricing-as-of").textContent).toContain("cost.pricingAsOf");
		expect(screen.getByTestId("report-window-picker")).toBeTruthy();
	});

	it("renders the deprecated forecast card without a fake risk level", () => {
		render(<CostView />);

		expect(screen.getByTestId("cost-report-forecast").textContent).toContain("cost.forecastDeprecated");
		expect(screen.getByTestId("cost-report-risk").textContent).toBe("cost.risk.unknown");
		const link = screen.getByTestId("cost-report-forecast-link");
		expect(link.getAttribute("href")).toBe("/workspace/reports/budget-forecast");
	});

	it("links top rows to the matching team surface and shows row costs", () => {
		render(<CostView />);

		expect(screen.getByTestId("cost-report-row-team-1")).toBeTruthy();
		expect(screen.getByTestId("cost-report-row-name-team-1").textContent).toBe("Team One");
		const link = screen.getByTestId("cost-report-row-link-team-1");
		expect(link.getAttribute("href")).toBe("/workspace/governance/teams/team-1");
		expect(screen.getByTestId("cost-report-row-billed-team-1").textContent).toBe("$0.03");
		expect(screen.getByTestId("cost-report-row-costs-team-1").textContent).toContain("cost.rowCosts");
	});

	it("falls back to the raw id when a readable name is missing and shows the budget/bill boundary note", () => {
		mocks.data = {
			...sampleSummary,
			rows: [{ ...sampleSummary.rows[0], id: "user-123", name: "" }],
		};
		render(<CostView />);

		expect(screen.getByTestId("cost-report-row-name-user-123").textContent).toBe("user-123");

		fireEvent.mouseDown(screen.getByText("cost.tabNotes"), { button: 0 });
		expect(screen.getByTestId("cost-report-boundary-note").textContent).toBe("cost.note4");
	});

	it("forwards custom window bounds to the summary query", () => {
		mocks.windowState = { window: "custom", start_time: "2026-09-01", end_time: "2026-09-30" };
		render(<CostView />);

		expect(mocks.queryParams).toMatchObject({
			start: "2026-09-01T00:00:00Z",
			end: "2026-09-30T23:59:59Z",
		});
	});

	it("maps backend dimension errors to a friendly localized message", () => {
		mocks.error = new Error('invalid dimension "bogus"; want provider|...');
		render(<CostView />);

		const errorEl = screen.getByTestId("cost-report-error");
		expect(errorEl.textContent).toBe("cost.errors.invalidDimension");
		expect(errorEl.textContent).not.toContain("invalid dimension");
	});

	it("exports the current window, dimension, price mode and actual columns as CSV", () => {
		const openSpy = vi.spyOn(window, "open").mockImplementation(() => null);
		render(<CostView />);

		fireEvent.click(screen.getByTestId("cost-report-export"));

		expect(openSpy).toHaveBeenCalledTimes(1);
		const url = new URL(String(openSpy.mock.calls[0][0]), "http://localhost");
		expect(url.pathname).toBe("/api/reports/cost/export");
		expect(url.searchParams.get("start_time")).toBe(sampleSummary.period.start);
		expect(url.searchParams.get("end_time")).toBe(sampleSummary.period.end);
		expect(url.searchParams.get("dimension")).toBe("team_id");
		expect(url.searchParams.get("price_mode")).toBe("standard");
		expect(url.searchParams.get("include_actual")).toBe("true");
		openSpy.mockRestore();
	});

	it("surfaces a localized log-store prerequisite note", () => {
		mocks.data = { ...sampleSummary, note: "log store not configured" };
		render(<CostView />);

		const note = screen.getByTestId("cost-report-note");
		expect(note.textContent).toBe("cost.noteLogStoreMissing");
		expect(note.textContent).not.toContain("log store not configured");
		expect(note.getAttribute("title")).toContain("log store not configured");
	});

	it("offers a retry action when loading fails", () => {
		mocks.error = new Error("log store not configured");
		render(<CostView />);

		expect(screen.getByTestId("cost-report-error").textContent).toBe("cost.errors.logStoreMissing");
		fireEvent.click(screen.getByTestId("cost-report-retry"));
		expect(mocks.refetch).toHaveBeenCalledTimes(1);
	});
});