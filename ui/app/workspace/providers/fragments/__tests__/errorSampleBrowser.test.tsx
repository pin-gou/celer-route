// @vitest-environment jsdom
/**
 * ErrorSampleBrowser — the "turn errors into rules" list.
 *
 * Pins the window contract: when the embedding tab owns the window, the
 * browser renders it instead of keeping a private selector. Two independent
 * window pickers on the same page let the operator compare two error lists
 * computed over different windows, which reads as contradictory data.
 */
import { beforeEach, describe, expect, it, vi } from "vitest";
import { fireEvent, render, screen } from "@testing-library/react";

const mocks = vi.hoisted(() => ({
	args: [] as Array<{ provider: string; window: string; limit?: number }>,
	patterns: [] as Array<Record<string, unknown>>,
}));

vi.mock("react-i18next", () => ({
	useTranslation: () => ({
		t: (key: string, options?: Record<string, unknown>) => (options ? `${key} ${Object.values(options).join(" ")}` : key),
		i18n: { language: "en", options: { ns: [] }, services: {} },
	}),
	initReactI18next: { type: "3rdParty", init: () => {} },
}));

vi.mock("@/lib/store/apis/errorPatternsApi", async (importOriginal) => {
	const actual = await importOriginal<typeof import("@/lib/store/apis/errorPatternsApi")>();
	return {
		...actual,
		useGetErrorPatternsQuery: (args: { provider: string; window: string; limit?: number }) => {
			mocks.args.push(args);
			return {
				data: { provider: args.provider, window: args.window, total_errors: mocks.patterns.length, patterns: mocks.patterns },
				isLoading: false,
				error: undefined,
				fulfilledTimeStamp: 1_700_000_000_000,
			};
		},
	};
});

import { ErrorSampleBrowser } from "../errorSampleBrowser";

const pattern = {
	rank: 1,
	count: 12,
	status_code: 429,
	error_type: "rate_limit_error",
	error_code: "EndpointRPMExceeded",
	sample_message: "rpm exhausted",
	limiter_dimension: "rpm",
};

describe("ErrorSampleBrowser", () => {
	beforeEach(() => {
		mocks.args = [];
		mocks.patterns = [];
	});

	it("queries the window the tab owns and renders no selector of its own", () => {
		render(<ErrorSampleBrowser provider="openai" onApply={() => {}} window="24h" />);

		expect(mocks.args.at(-1)).toMatchObject({ provider: "openai", window: "24h" });
		expect(screen.queryByTestId("error-sample-browser-window-trigger")).toBeNull();
	});

	it("keeps a private window selector when embedded without a tab window", () => {
		render(<ErrorSampleBrowser provider="openai" onApply={() => {}} />);

		expect(screen.getByTestId("error-sample-browser-window-trigger")).toBeTruthy();
		expect(mocks.args.at(-1)).toMatchObject({ provider: "openai", window: "1h" });
	});

	it("offers each error shape as a rule match", () => {
		mocks.patterns = [pattern];
		const onApply = vi.fn();
		render(<ErrorSampleBrowser provider="openai" onApply={onApply} window="1h" />);

		expect(screen.getByTestId("error-sample-row-1")).toBeTruthy();
		fireEvent.click(screen.getByTestId("error-sample-apply-1"));
		expect(onApply).toHaveBeenCalledWith(expect.objectContaining({ error_code: "EndpointRPMExceeded" }));
	});

	it("does not suggest a wider window while the widest one is already selected", () => {
		render(<ErrorSampleBrowser provider="openai" onApply={() => {}} window="24h" />);

		expect(screen.queryByText("fragments.cooldownPolicy.errorSample.tryChangingWindow")).toBeNull();
	});

	it("offers the wider window as a next step while there is still one", () => {
		render(<ErrorSampleBrowser provider="openai" onApply={() => {}} window="1h" />);

		expect(screen.getByText("fragments.cooldownPolicy.errorSample.tryChangingWindow")).toBeTruthy();
	});

	it("echoes the automatic rate-limit dimension on the error shape", () => {
		mocks.patterns = [pattern];
		render(<ErrorSampleBrowser provider="openai" onApply={() => {}} window="1h" />);

		const badge = screen.getByTestId("error-sample-dimension-1");
		expect(badge.textContent).toContain("dimensionValue_rpm");
	});

	it("omits the dimension badge when auto cannot decide", () => {
		// "unknown" is the absence of a determination; showing it on every
		// non-429 bucket would be noise, and the match editor explains it where
		// the operator can act on it.
		mocks.patterns = [{ ...pattern, limiter_dimension: "unknown" }];
		render(<ErrorSampleBrowser provider="openai" onApply={() => {}} window="1h" />);

		expect(screen.queryByTestId("error-sample-dimension-1")).toBeNull();
	});
});
/**
 * Row-level applicability. The browser is shared with the provider config
 * sheet, so both props are optional and the default (no props) must keep every
 * row applicable — but a client-side 4xx is never a cooldown candidate.
 */
describe("ErrorSampleBrowser row applicability", () => {
	beforeEach(() => {
		mocks.args = [];
		mocks.patterns = [];
	});

	it("turns a covered shape into an inert badge instead of an apply button", () => {
		mocks.patterns = [pattern];
		const onApply = vi.fn();
		render(
			<ErrorSampleBrowser
				provider="openai"
				onApply={onApply}
				window="1h"
				isApplied={(rank) => (rank === 1 ? "Rate-limit rule #1" : undefined)}
			/>,
		);

		const badge = screen.getByTestId("error-sample-covered-1");
		expect(badge.textContent).toBe("fragments.cooldownPolicy.errorSample.covered");
		expect(badge.getAttribute("title")).toContain("Rate-limit rule #1");
		expect(screen.queryByTestId("error-sample-apply-1")).toBeNull();
	});

	it("offers apply on an uncovered shape", () => {
		mocks.patterns = [pattern];
		render(<ErrorSampleBrowser provider="openai" onApply={() => {}} window="1h" isApplied={() => undefined} />);

		expect(screen.getByTestId("error-sample-apply-1")).toBeTruthy();
		expect(screen.queryByTestId("error-sample-covered-1")).toBeNull();
	});

	it("blocks apply on a client-side 4xx shape", () => {
		mocks.patterns = [{ rank: 2, count: 3, status_code: 400, error_type: "invalid_request_error" }];
		const onApply = vi.fn();
		render(<ErrorSampleBrowser provider="openai" onApply={onApply} window="1h" />);

		const badge = screen.getByTestId("error-sample-not-applicable-2");
		expect(badge.getAttribute("title")).toContain("errorSample.notApplicableHint");
		expect(screen.queryByTestId("error-sample-apply-2")).toBeNull();
	});

	it("keeps a status-less (message-matched) shape applicable", () => {
		mocks.patterns = [{ rank: 3, count: 1, sample_message: "upstream overloaded" }];
		render(<ErrorSampleBrowser provider="openai" onApply={() => {}} window="1h" />);

		expect(screen.getByTestId("error-sample-apply-3")).toBeTruthy();
	});

	it("prefers the covered badge over the not-applicable one", () => {
		mocks.patterns = [{ rank: 4, count: 1, status_code: 400, error_type: "invalid_request_error" }];
		render(<ErrorSampleBrowser provider="openai" onApply={() => {}} window="1h" isApplied={() => "Quota-exhausted rule #1"} />);

		expect(screen.getByTestId("error-sample-covered-4")).toBeTruthy();
		expect(screen.queryByTestId("error-sample-not-applicable-4")).toBeNull();
	});
});

/**
 * Recency + drill-down. The API has always returned `last_seen` and
 * `example_request_id`; the row showed neither, so "we still hit this 3 minutes
 * ago" and "we hit this once, two days ago" looked identical — and there was no
 * way to reach the log row behind the number.
 */
describe("ErrorSampleBrowser evidence drill-down", () => {
	beforeEach(() => {
		mocks.args = [];
		mocks.patterns = [];
	});

	it("states when the shape last happened, relative to now", () => {
		mocks.patterns = [{ ...pattern, last_seen: new Date(Date.now() - 5 * 60_000).toISOString() }];
		render(<ErrorSampleBrowser provider="openai" onApply={() => {}} window="1h" />);

		const lastSeen = screen.getByTestId("error-sample-last-seen-1");
		expect(lastSeen.textContent).toContain("errorSample.lastSeen");
		expect(lastSeen.textContent).toContain("5");
	});

	it("deep-links to the log row behind the shape", () => {
		mocks.patterns = [{ ...pattern, example_request_id: "req-abc-123" }];
		render(<ErrorSampleBrowser provider="openai" onApply={() => {}} window="1h" />);

		const link = screen.getByTestId("error-sample-view-logs-1") as HTMLAnchorElement;
		expect(link.getAttribute("href")).toBe("/workspace/logs/req-abc-123");
		expect(link.textContent).toContain("errorSample.viewLogs");
		// The request id is also in the tooltip so it survives a rotated log.
		expect(link.getAttribute("title")).toContain("req-abc-123");
	});

	it("falls back to the provider-filtered log list when no example id exists", () => {
		mocks.patterns = [pattern];
		render(<ErrorSampleBrowser provider="openai" onApply={() => {}} window="1h" />);

		const link = screen.getByTestId("error-sample-view-logs-1") as HTMLAnchorElement;
		expect(link.getAttribute("href")).toBe("/workspace/logs?providers=openai");
		expect(link.getAttribute("title")).toContain("errorSample.viewLogsFilteredHint");
	});
});