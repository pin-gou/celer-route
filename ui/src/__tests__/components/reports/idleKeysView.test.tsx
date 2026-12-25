// @vitest-environment jsdom
//
// Phase 7 — idle-keys threshold input must debounce before firing a new query.
import { act, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

const mocks = vi.hoisted(() => ({
	queryParams: undefined as unknown,
}));

vi.mock("@/lib/store", () => ({
	useListIdleKeysQuery: (params: unknown) => {
		mocks.queryParams = params;
		return {
			data: {
				period: { now: "2026-09-30T00:00:00Z", threshold: "2026-08-31T00:00:00Z" },
				threshold: "2026-08-31T00:00:00Z",
				total: 0,
				rows: [],
				limit: 100,
				offset: 0,
			},
			isLoading: false,
			isError: false,
			error: undefined,
			refetch: vi.fn(),
			isFetching: false,
		};
	},
	getErrorMessage: (e: unknown) => String(e),
}));

vi.mock("react-i18next", () => ({
	useTranslation: () => ({
		t: (key: string, opts?: { days?: number }) => (opts?.days !== undefined ? `${key}:${opts.days}` : key),
	}),
}));

import IdleKeysView from "@/app/workspace/reports/idle-keys/views/idleKeysView";

describe("IdleKeysView threshold debounce", () => {
	beforeEach(() => {
		vi.useFakeTimers();
		mocks.queryParams = undefined;
	});
	afterEach(() => {
		vi.useRealTimers();
	});

	it("waits for the debounce delay before querying the new threshold", () => {
		render(<IdleKeysView />);
		expect(mocks.queryParams).toMatchObject({ idle_days: 30 });

		fireEvent.change(screen.getByTestId("idle-keys-threshold"), { target: { value: "60" } });
		expect(mocks.queryParams).toMatchObject({ idle_days: 30 });

		act(() => {
			vi.advanceTimersByTime(350);
		});
		expect(mocks.queryParams).toMatchObject({ idle_days: 60 });
	});
});