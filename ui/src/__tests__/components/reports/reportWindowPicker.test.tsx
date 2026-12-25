// @vitest-environment jsdom
//
// Phase 7 — shared report window picker: presets (30d / this month UTC /
// custom), nuqs-backed query params, custom date bounds → UTC ISO, and
// timezone explanation.
import { fireEvent, render, screen } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";

const mocks = vi.hoisted(() => ({
	initial: { window: "30d", start_time: "", end_time: "" },
	updates: [] as Array<Record<string, unknown>>,
}));

vi.mock("nuqs", async (importOriginal) => {
	const actual = await importOriginal<typeof import("nuqs")>();
	const React = await import("react");
	return {
		...actual,
		useQueryStates: () => {
			const [state, setState] = React.useState(mocks.initial);
			const update = (patch: Record<string, unknown>) => {
				mocks.updates.push(patch);
				setState((prev) => {
					const next: Record<string, unknown> = { ...prev };
					for (const [key, value] of Object.entries(patch)) {
						next[key] = value === null || value === undefined ? "" : value;
					}
					return next as typeof prev;
				});
			};
			return [state, update];
		},
	};
});

vi.mock("react-i18next", () => ({
	useTranslation: () => ({
		t: (key: string) => key,
	}),
}));

import { ReportWindowPicker, useReportWindow } from "@/components/reports/reportWindowPicker";

function Harness() {
	const state = useReportWindow();
	return (
		<>
			<ReportWindowPicker state={state} />
			<output data-testid="window-effective">
				{JSON.stringify({ preset: state.preset, start: state.startTime ?? null, end: state.endTime ?? null })}
			</output>
		</>
	);
}

describe("ReportWindowPicker", () => {
	beforeEach(() => {
		mocks.initial = { window: "30d", start_time: "", end_time: "" };
		mocks.updates = [];
	});

	it("defaults to trailing 30 days with no explicit bounds and shows the timezone note", () => {
		render(<Harness />);
		const effective = JSON.parse(screen.getByTestId("window-effective").textContent ?? "{}");
		expect(effective).toEqual({ preset: "30d", start: null, end: null });
		expect(screen.getByTestId("report-window-timezone-note").textContent).toBe("window.timezoneNote");
	});

	it("selects the current UTC calendar month", () => {
		render(<Harness />);
		fireEvent.click(screen.getByTestId("report-window-preset-month"));

		const effective = JSON.parse(screen.getByTestId("window-effective").textContent ?? "{}");
		expect(effective.preset).toBe("month");
		expect(String(effective.start)).toMatch(/^\d{4}-\d{2}-01T00:00:00\.000Z$/);
		expect(typeof effective.end).toBe("string");
		expect(mocks.updates.at(-1)).toMatchObject({ window: "month", start_time: null, end_time: null });
	});

	it("supports custom date inputs and converts them to UTC day bounds", () => {
		render(<Harness />);
		fireEvent.click(screen.getByTestId("report-window-preset-custom"));

		expect(screen.getByTestId("report-window-start")).toBeTruthy();
		expect(screen.getByTestId("report-window-end")).toBeTruthy();

		fireEvent.change(screen.getByTestId("report-window-start"), { target: { value: "2026-09-01" } });
		fireEvent.change(screen.getByTestId("report-window-end"), { target: { value: "2026-09-30" } });

		const effective = JSON.parse(screen.getByTestId("window-effective").textContent ?? "{}");
		expect(effective).toEqual({
			preset: "custom",
			start: "2026-09-01T00:00:00Z",
			end: "2026-09-30T23:59:59Z",
		});
	});

	it("flags an inverted custom range", () => {
		mocks.initial = { window: "custom", start_time: "2026-09-30", end_time: "2026-09-01" };
		render(<Harness />);
		expect(screen.getByTestId("report-window-error").textContent).toBe("window.invalidRange");
	});
});