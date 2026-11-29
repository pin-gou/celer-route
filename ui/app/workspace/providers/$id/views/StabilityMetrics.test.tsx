// @vitest-environment jsdom
/**
 * The two stability tabs' own north-star strips.
 *
 * The regressions these pin down:
 *   - each strip is PER TAB (the capacity gate and the cooldown rules answer
 *     different questions, and merging them is what made the old combined page
 *     unreadable);
 *   - loading renders "—", never 0;
 *   - the recovery metric is absent when nothing has been marked (no invented
 *     percentage);
 *   - a plugin that is not loaded (HTTP 400) hides the strip entirely instead
 *     of showing a row of dashes.
 */
import { beforeEach, describe, expect, it, vi } from "vitest";
import { render, screen } from "@testing-library/react";

const mocks = vi.hoisted(() => ({
	// "nothing answered yet": every query is still in its first fetch.
	statsData: undefined as unknown,
	statsError: undefined as unknown,
	statsPending: true,
	capacityEntries: undefined as Array<Record<string, unknown>> | undefined,
	capacityError: undefined as unknown,
	cooldownState: undefined as Array<Record<string, unknown>> | undefined,
	cooldownError: undefined as unknown,
}));

vi.mock("react-i18next", () => ({
	useTranslation: () => ({
		t: (key: string, options?: Record<string, unknown>) => (options ? `${key} ${Object.values(options).join(" ")}` : key),
		i18n: { language: "en", options: { ns: [] }, services: {} },
	}),
	initReactI18next: { type: "3rdParty", init: () => {} },
}));

vi.mock("@/lib/store/apis/pluginsApi", async (importOriginal) => {
	const actual = await importOriginal<typeof import("@/lib/store/apis/pluginsApi")>();
	return {
		...actual,
		useGetCooldownStatsQuery: () => ({ data: mocks.statsData, error: mocks.statsError, isLoading: mocks.statsPending }),
		useGetCapacityUsageQuery: () => ({
			data: mocks.capacityEntries
				? { plugin: "provider-cooldown", count: mocks.capacityEntries.length, entries: mocks.capacityEntries }
				: undefined,
			error: mocks.capacityError,
			isLoading: !mocks.capacityEntries,
		}),
		useGetCooldownStateQuery: () => ({
			data: mocks.cooldownState ? { state: mocks.cooldownState } : undefined,
			error: mocks.cooldownError,
			isLoading: !mocks.cooldownState,
		}),
	};
});

import { CapacityMetrics } from "./CapacityMetrics";
import { CooldownMetrics } from "./CooldownMetrics";
import type { CooldownStats } from "@/lib/types/plugins";
import type { ModelProvider } from "@/lib/types/config";

const provider = { name: "openai", provider_status: "active" } as ModelProvider;

const capacityEntry = (overrides: Record<string, unknown> = {}) => ({
	provider: "openai",
	model: "gpt-4o",
	keyId: "k1",
	keyName: "k1",
	scope: "key",
	windowSeconds: 60,
	usedTokens: 500,
	usedRequests: 5,
	tokenLimit: 1000,
	requestLimit: 10,
	headroom: 0.9,
	thresholdTokens: 900,
	thresholdRequests: 9,
	limitSource: "base",
	retryAfterSeconds: 0,
	source: "provider",
	...overrides,
});

const stats = (overrides: Partial<CooldownStats> = {}): CooldownStats => ({
	markCount: 0,
	suppressedCount: 0,
	activeCount: 0,
	...overrides,
});

function metricValue(testId: string): string {
	const node = screen.getByTestId(testId);
	// The value is the second child (label / value / scope).
	return node.children[1]?.textContent ?? "";
}

beforeEach(() => {
	mocks.statsData = undefined;
	mocks.statsError = undefined;
	mocks.statsPending = true;
	mocks.capacityEntries = undefined;
	mocks.capacityError = undefined;
	mocks.cooldownState = undefined;
	mocks.cooldownError = undefined;
});

/** Marks every source as answered with the given (possibly empty) payloads. */
function answerCapacity(entries: Array<Record<string, unknown>> = []) {
	mocks.capacityEntries = entries;
}

describe("CapacityMetrics", () => {
	it("states the gate's definition of success", () => {
		render(<CapacityMetrics provider={provider} />);
		expect(screen.getByTestId("providers2-capacity-metrics").textContent).toContain("stability.metrics.capacity.title");
	});

	it("shows dashes, never zeros, before any source has answered", () => {
		render(<CapacityMetrics provider={provider} />);
		for (const key of ["blocked", "over-threshold", "median", "budgets"]) {
			expect(metricValue(`providers2-capacity-metrics-${key}`)).toBe("—");
		}
	});

	it("renders the four capacity metrics from the lifetime counters and the live snapshot", () => {
		mocks.statsData = {
			stats: stats({
				capacity: {
					markCount: 9,
					tokenMarkCount: 8,
					requestMarkCount: 3,
					allowedCount: 120,
					perProvider: { openai: { markCount: 7, tokenMarkCount: 6, requestMarkCount: 2, allowedCount: 100 } },
				},
			}),
		};
		mocks.capacityEntries = [
			capacityEntry(),
			capacityEntry({ keyId: "k2", usedTokens: 1000, retryAfterSeconds: 30 }),
			// Another provider's budget must not leak into this provider's strip.
			capacityEntry({ provider: "anthropic", keyId: "a1", usedTokens: 999_999 }),
		];
		render(<CapacityMetrics provider={provider} />);

		expect(metricValue("providers2-capacity-metrics-blocked")).toBe("7");
		expect(metricValue("providers2-capacity-metrics-over-threshold")).toBe("1");
		// 56% (500/900) and 111% (1000/900) → the average of the middle pair is 83.5,
		// rounded to 84.
		expect(metricValue("providers2-capacity-metrics-median")).toBe("84%");
		expect(metricValue("providers2-capacity-metrics-budgets")).toBe("2");
		// The scope line says which aggregation each number uses.
		expect(screen.getByTestId("providers2-capacity-metrics-blocked").textContent).toContain("stability.metrics.capacity.blockedScope");
	});

	it("says there is no limit to measure instead of printing 0% for unlimited budgets", () => {
		mocks.capacityEntries = [
			capacityEntry({ tokenLimit: 0, requestLimit: 0, thresholdTokens: 0, thresholdRequests: 0, usedTokens: 97_883 }),
		];
		mocks.statsData = {
			stats: stats({
				capacity: { markCount: 0, tokenMarkCount: 0, requestMarkCount: 0, allowedCount: 0, perProvider: {} },
			}),
		};
		render(<CapacityMetrics provider={provider} />);

		expect(metricValue("providers2-capacity-metrics-median")).toBe("—");
		expect(screen.getByTestId("providers2-capacity-metrics-median").textContent).toContain("stability.metrics.capacity.medianScopeEmpty");
		expect(metricValue("providers2-capacity-metrics-budgets")).toBe("1");
	});

	it("renders a measured zero once /stats reports the provider with no interceptions", () => {
		answerCapacity();
		mocks.statsPending = false;
		mocks.statsData = {
			stats: stats({
				capacity: { markCount: 0, tokenMarkCount: 0, requestMarkCount: 0, allowedCount: 0, perProvider: {} },
			}),
		};
		render(<CapacityMetrics provider={provider} />);
		expect(metricValue("providers2-capacity-metrics-blocked")).toBe("0");
	});

	it("hides the strip entirely when the plugin is not loaded", () => {
		mocks.capacityError = { status: 400 };
		render(<CapacityMetrics provider={provider} />);
		expect(screen.queryByTestId("providers2-capacity-metrics")).toBeNull();
	});
});

describe("CooldownMetrics", () => {
	it("states the cooldown rules' definition of success", () => {
		render(<CooldownMetrics provider={provider} />);
		expect(screen.getByTestId("providers2-cooldown-metrics").textContent).toContain("stability.metrics.cooldown.title");
	});

	it("renders rule hits, suppressions and the live cooling count for this provider only", () => {
		mocks.statsPending = false;
		mocks.statsData = {
			stats: stats({
				perProvider: {
					openai: { rate_limit: { markCount: 4, suppressedCount: 3 }, quota: { markCount: 2, suppressedCount: 1 } },
					anthropic: { rate_limit: { markCount: 99, suppressedCount: 99 }, quota: { markCount: 99, suppressedCount: 99 } },
				},
			}),
		};
		mocks.cooldownState = [
			{ provider: "openai", keyId: "k1", model: "gpt-4o", expireAt: "", reason: "rate_limit" },
			{ provider: "anthropic", keyId: "a1", model: "x", expireAt: "", reason: "quota" },
		];
		render(<CooldownMetrics provider={provider} />);

		expect(metricValue("providers2-cooldown-metrics-hits")).toBe("6");
		expect(metricValue("providers2-cooldown-metrics-suppressed")).toBe("4");
		expect(metricValue("providers2-cooldown-metrics-cooling")).toBe("1");
	});

	it("does not invent a recovery rate when no key has ever been marked", () => {
		mocks.statsPending = false;
		mocks.statsData = { stats: stats({ perKey: { "openai::k1": { markCount: 0, suppressedCount: 0, successCount: 5 } } }) };
		render(<CooldownMetrics provider={provider} />);
		expect(screen.queryByTestId("providers2-cooldown-metrics-recovery")).toBeNull();
	});

	it("shows the key-level recovery rate when marked keys have succeeded since their last mark", () => {
		mocks.statsPending = false;
		mocks.statsData = {
			stats: stats({
				perKey: {
					"openai::k1": {
						markCount: 1,
						suppressedCount: 0,
						successCount: 3,
						lastMarkAt: "2026-01-01T00:00:00Z",
						lastSuccessAt: "2026-01-01T00:01:00Z",
					},
					"openai::k2": {
						markCount: 1,
						suppressedCount: 0,
						successCount: 0,
						lastMarkAt: "2026-01-01T00:00:00Z",
					},
				},
			}),
		};
		render(<CooldownMetrics provider={provider} />);
		expect(metricValue("providers2-cooldown-metrics-recovery")).toBe("50%");
		// The scope line names the denominator so the percentage cannot be
		// mistaken for a before/after comparison.
		expect(screen.getByTestId("providers2-cooldown-metrics-recovery").textContent).toContain("stability.metrics.cooldown.recoveryScope");
	});

	it("hides the strip entirely when the plugin is not loaded", () => {
		mocks.statsError = { status: 400 };
		render(<CooldownMetrics provider={provider} />);
		expect(screen.queryByTestId("providers2-cooldown-metrics")).toBeNull();
	});
});