// @vitest-environment jsdom
/**
 * The `/stats` transform's capacity block.
 *
 * The capacity gate's lifetime counters and the cooldown counters live in the
 * SAME response but describe different mechanisms, so this pins the wire →
 * camelCase mapping and — more importantly — that an ABSENT capacity block
 * stays `undefined` ("this server does not report it") instead of collapsing
 * into zeros. The UI renders "—" for the former and "0 interceptions" for the
 * latter; conflating them would claim the gate measured something it did not.
 */
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { configureStore } from "@reduxjs/toolkit";
import { pluginsApi } from "./pluginsApi";

let fetchMock: ReturnType<typeof vi.fn>;

const jsonResponse = (body: unknown) =>
	new Response(JSON.stringify(body), { status: 200, headers: { "Content-Type": "application/json" } });

function createApiStore() {
	return configureStore({
		reducer: { [pluginsApi.reducerPath]: pluginsApi.reducer },
		middleware: (getDefaultMiddleware) => getDefaultMiddleware().concat(pluginsApi.middleware),
	});
}

type StatsResult = {
	stats: {
		markCount: number;
		suppressedCount: number;
		activeCount: number;
		capacity?: {
			markCount: number;
			tokenMarkCount: number;
			requestMarkCount: number;
			allowedCount: number;
			perProvider: Record<string, { markCount: number; tokenMarkCount: number; requestMarkCount: number; allowedCount: number }>;
		};
	};
};

const wireBody = {
	plugin: "provider-cooldown",
	mark_count: 12,
	suppressed_count: 8,
	current_active_count: 3,
	by_kind: {
		rate_limit: { mark_count: 10, suppressed_count: 6 },
		quota: { mark_count: 2, suppressed_count: 2 },
	},
	per_provider: {
		openai: { rate_limit: { mark_count: 10, suppressed_count: 6 }, quota: { mark_count: 2, suppressed_count: 2 } },
	},
	per_key: {},
	capacity: {
		mark_count: 7,
		token_mark_count: 6,
		request_mark_count: 2,
		allowed_count: 1200,
		per_provider: {
			openai: { mark_count: 7, token_mark_count: 6, request_mark_count: 2, allowed_count: 1200 },
		},
	},
};

beforeEach(() => {
	fetchMock = vi.fn();
	vi.stubGlobal("fetch", fetchMock);
});

afterEach(() => {
	vi.unstubAllGlobals();
});

describe("getCooldownStats transform — capacity", () => {
	it("maps the capacity block to camelCase, including the per-provider breakdown", async () => {
		fetchMock.mockResolvedValue(jsonResponse(wireBody));
		const store = createApiStore();

		const data = (await store.dispatch(pluginsApi.endpoints.getCooldownStats.initiate(undefined)).unwrap()) as StatsResult;

		expect(data.stats.capacity).toEqual({
			markCount: 7,
			tokenMarkCount: 6,
			requestMarkCount: 2,
			allowedCount: 1200,
			perProvider: {
				openai: { markCount: 7, tokenMarkCount: 6, requestMarkCount: 2, allowedCount: 1200 },
			},
		});
		// The cooldown counters are untouched by the new block.
		expect(data.stats.markCount).toBe(12);
		expect(data.stats.suppressedCount).toBe(8);
		expect(data.stats.activeCount).toBe(3);
	});

	it("leaves capacity undefined when the server does not report it", async () => {
		const { capacity: _capacity, ...withoutCapacity } = wireBody;
		fetchMock.mockResolvedValue(jsonResponse(withoutCapacity));
		const store = createApiStore();

		const data = (await store.dispatch(pluginsApi.endpoints.getCooldownStats.initiate(undefined)).unwrap()) as StatsResult;

		expect(data.stats.capacity).toBeUndefined();
	});

	it("defaults missing per-provider rows to an empty object, never null", async () => {
		fetchMock.mockResolvedValue(jsonResponse({ ...wireBody, capacity: { mark_count: 0, allowed_count: 5 } }));
		const store = createApiStore();

		const data = (await store.dispatch(pluginsApi.endpoints.getCooldownStats.initiate(undefined)).unwrap()) as StatsResult;

		expect(data.stats.capacity).toMatchObject({ markCount: 0, allowedCount: 5, perProvider: {} });
	});
});