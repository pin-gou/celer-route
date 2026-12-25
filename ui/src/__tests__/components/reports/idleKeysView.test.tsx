// @vitest-environment jsdom
//
// Phase 7 + Phase 9 — idle-keys threshold/search debounce, server-side
// pagination, only-active filter, and owner attribution.
import { act, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { IdleKeyRow, IdleKeysResponse } from "@/lib/store/apis/reportsApi";

const mocks = vi.hoisted(() => ({
	queryParams: undefined as unknown,
	data: undefined as IdleKeysResponse | undefined,
}));

vi.mock("@/lib/store", () => ({
	useListIdleKeysQuery: (params: unknown) => {
		mocks.queryParams = params;
		return {
			data: mocks.data,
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
		t: (key: string, opts?: Record<string, unknown>) => {
			if (opts && opts.days !== undefined) return `${key}:${opts.days}`;
			if (opts && opts.name !== undefined) return `${key}:${opts.name}`;
			if (opts && opts.count !== undefined) return `${key}:${opts.count}`;
			return key;
		},
	}),
}));

import IdleKeysView from "@/app/workspace/reports/idle-keys/views/idleKeysView";

function emptyResponse(): IdleKeysResponse {
	return {
		period: { now: "2026-09-30T00:00:00Z", threshold: "2026-08-31T00:00:00Z" },
		threshold: "2026-08-31T00:00:00Z",
		total: 0,
		rows: [],
		limit: 25,
		offset: 0,
	};
}

function makeRow(index: number, overrides: Partial<IdleKeyRow> = {}): IdleKeyRow {
	return {
		id: `vk-${index}`,
		name: `Idle Key ${index}`,
		is_active: true,
		last_used_at: null,
		created_at: "2026-01-01T00:00:00Z",
		updated_at: "2026-01-01T00:00:00Z",
		...overrides,
	};
}

describe("IdleKeysView threshold debounce", () => {
	beforeEach(() => {
		vi.useFakeTimers();
		mocks.queryParams = undefined;
		mocks.data = emptyResponse();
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

describe("IdleKeysView Phase 9 server-side filters & pagination", () => {
	beforeEach(() => {
		mocks.queryParams = undefined;
		mocks.data = emptyResponse();
	});

	it("debounces server-side search and sends only_active with limit/offset", () => {
		vi.useFakeTimers();
		render(<IdleKeysView />);

		fireEvent.change(screen.getByTestId("idle-keys-search"), { target: { value: "legacy" } });
		expect(mocks.queryParams).toMatchObject({ search: undefined });

		act(() => {
			vi.advanceTimersByTime(350);
		});
		expect(mocks.queryParams).toMatchObject({ search: "legacy" });

		fireEvent.click(screen.getByTestId("idle-keys-only-active"));
		expect(mocks.queryParams).toMatchObject({ search: "legacy", only_active: true, offset: 0 });
		vi.useRealTimers();
	});

	it("renders backend pagination without slicing rows and requests the next page", () => {
		mocks.data = {
			...emptyResponse(),
			total: 60,
			limit: 25,
			offset: 0,
			rows: Array.from({ length: 25 }, (_, i) => makeRow(i)),
		};
		render(<IdleKeysView />);

		expect(screen.getAllByTestId(/^idle-keys-row-/)).toHaveLength(25);
		fireEvent.click(screen.getByTestId("idle-keys-pagination-next-btn"));
		expect(mocks.queryParams).toMatchObject({ offset: 25, limit: 25 });
	});

	it("shows readable team/member attribution and filtered empty state", () => {
		mocks.data = {
			...emptyResponse(),
			total: 2,
			rows: [
				makeRow(1, {
					team_id: "team-1",
					team_name: "Team One",
					user_id: "user-1",
					user_name: "Alice",
				}),
			],
		};
		render(<IdleKeysView />);

		expect(screen.getByTestId("idle-keys-team-vk-1").textContent).toContain("Team One");
		expect(screen.getByTestId("idle-keys-user-vk-1").textContent).toContain("Alice");

		mocks.data = { ...emptyResponse(), search: "legacy", only_active: true };
		fireEvent.change(screen.getByTestId("idle-keys-search"), { target: { value: "legacy" } });
		expect(screen.getByTestId("idle-keys-empty").textContent).toBe("idleKeys.emptyFiltered");
	});
});