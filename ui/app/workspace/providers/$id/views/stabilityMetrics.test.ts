import { describe, expect, it } from "vitest";
import type { CapacityUsageEntry, CooldownStats, CooldownStateEntry } from "@/lib/types/plugins";
import { capacityEntriesFor, capacityMetricSnapshot, cooldownMetricSnapshot, median, recoverySnapshot } from "./stabilityMetrics";

/**
 * The two stability tabs' north-star numbers.
 *
 * The rules these tests pin down are the ones that would silently lie:
 *   - a missing source is `null` ("not measured"), never 0;
 *   - budgets without a limit are excluded from the utilisation median instead
 *     of being counted as 0%;
 *   - a provider with no gate/counter row reported by /stats is a REAL zero;
 *   - recovery is not invented when nothing has been marked.
 */

const entry = (overrides: Partial<CapacityUsageEntry> = {}): CapacityUsageEntry => ({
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

describe("median", () => {
	it("returns null for no values (a median of nothing does not exist)", () => {
		expect(median([])).toBeNull();
	});

	it("returns the middle value for an odd count, regardless of input order", () => {
		expect(median([90, 10, 50])).toBe(50);
	});

	it("averages the two middle values for an even count and rounds", () => {
		expect(median([10, 20, 60, 100])).toBe(40);
		// 1 and 2 average to 1.5 → 2 (rounded, not truncated).
		expect(median([2, 1])).toBe(2);
	});
});

describe("capacityEntriesFor", () => {
	it("keeps undefined undefined (no data is not an empty list)", () => {
		expect(capacityEntriesFor(undefined, "openai")).toBeUndefined();
	});

	it("filters by provider and preserves an empty result as an empty list", () => {
		const entries = [entry(), entry({ provider: "anthropic" })];
		expect(capacityEntriesFor(entries, "openai")).toHaveLength(1);
		expect(capacityEntriesFor(entries, "gemini")).toEqual([]);
	});
});

describe("capacityMetricSnapshot", () => {
	it("reports every field as unknown when neither source has answered", () => {
		expect(capacityMetricSnapshot(undefined, "openai", undefined)).toEqual({
			blocked: null,
			tokenBlocked: null,
			requestBlocked: null,
			allowed: null,
			budgets: null,
			overThreshold: null,
			engaged: null,
			medianPercent: null,
			measuredBudgets: null,
		});
	});

	it("treats a missing counter row as a measured zero once /stats answered", () => {
		const stats = { capacity: { markCount: 0, tokenMarkCount: 0, requestMarkCount: 0, allowedCount: 0, perProvider: {} } } as CooldownStats;
		const snapshot = capacityMetricSnapshot(stats, "openai", []);
		expect(snapshot.blocked).toBe(0);
		expect(snapshot.allowed).toBe(0);
		expect(snapshot.budgets).toBe(0);
		expect(snapshot.medianPercent).toBeNull();
		expect(snapshot.measuredBudgets).toBe(0);
	});

	it("leaves the counters unknown when /stats has no capacity block (older server)", () => {
		const snapshot = capacityMetricSnapshot({} as CooldownStats, "openai", []);
		expect(snapshot.blocked).toBeNull();
		expect(snapshot.tokenBlocked).toBeNull();
		expect(snapshot.allowed).toBeNull();
	});

	it("reads the provider's own row and splits it by dimension", () => {
		const stats: CooldownStats = {
			markCount: 0,
			suppressedCount: 0,
			activeCount: 0,
			capacity: {
				markCount: 9,
				tokenMarkCount: 8,
				requestMarkCount: 3,
				allowedCount: 100,
				perProvider: {
					openai: { markCount: 7, tokenMarkCount: 6, requestMarkCount: 2, allowedCount: 80 },
					anthropic: { markCount: 2, tokenMarkCount: 2, requestMarkCount: 1, allowedCount: 20 },
				},
			},
		};
		const snapshot = capacityMetricSnapshot(stats, "openai", []);
		expect(snapshot.blocked).toBe(7);
		expect(snapshot.tokenBlocked).toBe(6);
		expect(snapshot.requestBlocked).toBe(2);
		expect(snapshot.allowed).toBe(80);
	});

	it("summarises the live budgets, excluding unlimited ones from the median", () => {
		const entries = [
			// 100% and 200% (over its token threshold)
			entry({ usedTokens: 900, thresholdTokens: 900 }),
			entry({ keyId: "k2", usedTokens: 1_000, thresholdTokens: 500 }),
			// No limit at all: its real usage is fine, but it has no ratio.
			entry({ keyId: "k3", usedTokens: 97_883, tokenLimit: 0, requestLimit: 0, thresholdTokens: 0, thresholdRequests: 0 }),
			// Engaged right now, but only at 50% — engagement and water level are
			// different facts.
			entry({ keyId: "k4", usedTokens: 450, thresholdTokens: 900, retryAfterSeconds: 12 }),
		];
		const snapshot = capacityMetricSnapshot(undefined, "openai", entries);
		expect(snapshot.budgets).toBe(4);
		expect(snapshot.engaged).toBe(1);
		expect(snapshot.overThreshold).toBe(2);
		// Percentages are 100, 200, 50 → median 100.
		expect(snapshot.measuredBudgets).toBe(3);
		expect(snapshot.medianPercent).toBe(100);
	});
});

describe("recoverySnapshot", () => {
	const statsWith = (perKey: NonNullable<CooldownStats["perKey"]>): CooldownStats => ({
		markCount: 0,
		suppressedCount: 0,
		activeCount: 0,
		perKey,
	});

	it("returns null when nothing has been marked (no denominator, no percentage)", () => {
		expect(recoverySnapshot(undefined, "openai")).toBeNull();
		expect(recoverySnapshot(statsWith({}), "openai")).toBeNull();
	});

	it("counts a key as recovered only when the last success is AFTER the last mark", () => {
		const stats = statsWith({
			"openai::k1": {
				markCount: 1,
				suppressedCount: 0,
				successCount: 4,
				lastMarkAt: "2026-01-01T00:00:00Z",
				lastSuccessAt: "2026-01-01T00:00:30Z",
			},
			"openai::k2": {
				markCount: 1,
				suppressedCount: 0,
				successCount: 1,
				lastMarkAt: "2026-01-01T00:10:00Z",
				lastSuccessAt: "2026-01-01T00:05:00Z",
			},
			"openai::k3": { markCount: 0, suppressedCount: 0, successCount: 9 },
		});
		expect(recoverySnapshot(stats, "openai")).toEqual({ recovered: 1, marked: 2, percent: 50 });
	});

	it("ignores other providers' keys", () => {
		const stats = statsWith({
			"anthropic::k1": {
				markCount: 1,
				suppressedCount: 0,
				successCount: 1,
				lastMarkAt: "2026-01-01T00:00:00Z",
				lastSuccessAt: "2026-01-01T00:00:30Z",
			},
		});
		expect(recoverySnapshot(stats, "openai")).toBeNull();
	});
});

describe("cooldownMetricSnapshot", () => {
	const cooling = (overrides: Partial<CooldownStateEntry> = {}): CooldownStateEntry => ({
		provider: "openai",
		keyId: "k1",
		keyName: "k1",
		model: "gpt-4o",
		expireAt: "2026-01-01T00:01:00Z",
		reason: "rate_limit",
		...overrides,
	});

	it("reports unknown while /stats has not answered, and a real count for the snapshot", () => {
		const snapshot = cooldownMetricSnapshot(undefined, "openai", [cooling(), cooling({ keyId: "k2" })]);
		expect(snapshot.hits).toBeNull();
		expect(snapshot.suppressed).toBeNull();
		expect(snapshot.cooling).toBe(2);
		expect(snapshot.recovery).toBeNull();
	});

	it("sums the rate-limit and quota counters of this provider only", () => {
		const stats: CooldownStats = {
			markCount: 0,
			suppressedCount: 0,
			activeCount: 0,
			perProvider: {
				openai: {
					rate_limit: { markCount: 4, suppressedCount: 3 },
					quota: { markCount: 2, suppressedCount: 1 },
				},
				anthropic: {
					rate_limit: { markCount: 100, suppressedCount: 100 },
					quota: { markCount: 100, suppressedCount: 100 },
				},
			},
		};
		const snapshot = cooldownMetricSnapshot(stats, "openai", []);
		expect(snapshot.hits).toBe(6);
		expect(snapshot.suppressed).toBe(4);
	});

	it("leaves the cooling count unknown when the state query has not answered", () => {
		const snapshot = cooldownMetricSnapshot({} as CooldownStats, "openai", undefined);
		expect(snapshot.cooling).toBeNull();
		expect(snapshot.recovery).toBeNull();
	});
});