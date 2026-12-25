// @vitest-environment jsdom
//
// Phase 9 (K6) — report views must degrade to a readable retry card instead
// of blanking the workspace when a render-time crash occurs.
import { fireEvent, render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

vi.mock("react-i18next", () => ({
	useTranslation: () => ({
		t: (key: string) => key,
	}),
}));

import { ReportErrorBoundary } from "@/components/reports/reportErrorBoundary";

describe("ReportErrorBoundary", () => {
	it("renders a localized fallback with retry and recovers when retry succeeds", async () => {
		const consoleError = vi.spyOn(console, "error").mockImplementation(() => {});
		let shouldThrow = true;
		function Boom() {
			if (shouldThrow) throw new Error("boom");
			return <div data-testid="recovered">recovered</div>;
		}

		render(
			<ReportErrorBoundary testId="sample-error-boundary">
				<Boom />
			</ReportErrorBoundary>,
		);

		expect(screen.getByTestId("sample-error-boundary").textContent).toContain("errorBoundaryTitle");
		expect(screen.getByTestId("sample-error-boundary").textContent).toContain("errorBoundaryDesc");

		shouldThrow = false;
		fireEvent.click(screen.getByTestId("sample-error-boundary-retry"));
		expect(await screen.findByTestId("recovered")).toBeTruthy();
		consoleError.mockRestore();
	});
});