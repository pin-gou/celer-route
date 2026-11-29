import type { CapacityUsageEntry, CooldownStats, CooldownStateEntry } from "@/lib/types/plugins";
import { buildCapacityRow } from "./capacityMatrix";

/**
 * The north-star metrics for the two stability tabs.
 *
 * Both tabs share an observation header (traffic, window, lifecycle), but each
 * half of the mechanism answers a DIFFERENT question:
 *
 *   - the capacity gate's success is "no 429 was ever produced" — it acts
 *     BEFORE the request, so its number is "how many requests did we stop";
 *   - the cooldown rules' success is "a key that got a 429 came back" — they
 *     act AFTER the request, so their numbers are hits / suppressions /
 *     recovery.
 *
 * Putting those into one strip is what made the old combined page unreadable:
 * the numbers were all real, but they described two different mechanisms. Each
 * tab therefore gets its own strip, computed here so the rules are testable
 * without a DOM.
 *
 * Two honesty rules are enforced by this module:
 *   1. "not fetched" and "zero" are different facts — every field is
 *      `null` until its source has data, and the UI renders `null` as "—";
 *   2. a number is only reported when its source supports it. There is no
 *      fallback estimate, no interpolation and no fabricated percentage.
 */

/** Aggregate span of a metric, rendered under it so the number is readable. */
export type MetricScope =
	/** Lifetime counter, this process only (resets on gateway restart). */
	| "lifetimeProvider"
	/** Point-in-time snapshot of the live accounting state. */
	| "snapshotProvider"
	/** Snapshot over the subset of budgets that actually declare a limit. */
	| "snapshotLimitedBudgets"
	/** Lifetime counters of the keys of this provider. */
	| "lifetimeProviderKeys";

export interface CapacityMetricSnapshot {
	/** Requests the gate refused (lifetime, this provider). */
	blocked: number | null;
	/** How many of `blocked` tripped the token budget / request budget. */
	tokenBlocked: number | null;
	requestBlocked: number | null;
	/** Gate evaluations that let the request through (lifetime). */
	allowed: number | null;
	/** Budgets the gate is accounting for this provider (snapshot). */
	budgets: number | null;
	/** Budgets at or over their threshold right now (snapshot). */
	overThreshold: number | null;
	/** Budgets the gate is refusing right now (snapshot). */
	engaged: number | null;
	/** Median true-percent across budgets that declare a limit. */
	medianPercent: number | null;
	/** How many budgets the median is computed over. */
	measuredBudgets: number | null;
}

/** The gate's strip before its sources have answered. */
const EMPTY_CAPACITY_METRICS: CapacityMetricSnapshot = {
	blocked: null,
	tokenBlocked: null,
	requestBlocked: null,
	allowed: null,
	budgets: null,
	overThreshold: null,
	engaged: null,
	medianPercent: null,
	measuredBudgets: null,
};

/** Entries the gate reports for one provider. */
export function capacityEntriesFor(entries: CapacityUsageEntry[] | undefined, provider: string): CapacityUsageEntry[] | undefined {
	if (!entries) return undefined;
	return entries.filter((entry) => entry.provider === provider);
}

/**
 * Median of a list of numbers.
 *
 * Even counts average the two middle values, which is why one over-budget row
 * out of two does not read as "that row's percentage" — the median is a
 * distribution summary, not a maximum, and the matrix already sorts by worst.
 * Returns null for an empty list: a median of nothing does not exist.
 */
export function median(values: number[]): number | null {
	if (values.length === 0) return null;
	const sorted = [...values].sort((a, b) => a - b);
	const mid = Math.floor(sorted.length / 2);
	if (sorted.length % 2 === 1) return sorted[mid];
	return Math.round((sorted[mid - 1] + sorted[mid]) / 2);
}

/**
 * The capacity tab's numbers.
 *
 * `stats` carries the lifetime counters (undefined until /stats answers, or
 * when the plugin is not loaded). `entries` is the ALREADY FILTERED live
 * snapshot for this provider. Either source may be missing independently and
 * only its own fields go null.
 */
export function capacityMetricSnapshot(
	stats: CooldownStats | undefined,
	provider: string,
	entries: CapacityUsageEntry[] | undefined,
): CapacityMetricSnapshot {
	const out: CapacityMetricSnapshot = { ...EMPTY_CAPACITY_METRICS };

	if (stats?.capacity) {
		// A provider with no gate activity has no row; that is a measured zero,
		// not missing data (the map only holds providers that were evaluated).
		const row = stats.capacity.perProvider?.[provider];
		out.blocked = row?.markCount ?? 0;
		out.tokenBlocked = row?.tokenMarkCount ?? 0;
		out.requestBlocked = row?.requestMarkCount ?? 0;
		out.allowed = row?.allowedCount ?? 0;
	}

	if (entries) {
		out.budgets = entries.length;
		const rows = entries.map(buildCapacityRow);
		out.overThreshold = rows.filter((row) => row.overThreshold).length;
		out.engaged = rows.filter((row) => row.engaged).length;
		// Budgets without a limit have no percentage at all; including them as
		// 0 would understate the utilisation of the budgets that do have one.
		const percents = rows.map((row) => row.percent).filter((value): value is number => value !== null);
		out.measuredBudgets = percents.length;
		out.medianPercent = median(percents);
	}

	return out;
}

/**
 * How many marked keys have served successfully since their last mark.
 *
 * This is the only "recovery" number the stats endpoint can support. A true
 * before/after comparison (did the cooldown shorten the outage?) would need
 * windowed event history, which the plugin does not keep — so instead of
 * inventing a recovery time, the strip reports the key-level fact that IS
 * recorded: of the keys that were ever marked, how many have completed a
 * request after their most recent mark.
 *
 * Returns null when no key of this provider has ever been marked: there is no
 * denominator, and rendering 0% would claim that recovery is failing.
 */
export interface RecoverySnapshot {
	/** Keys with a success later than their latest mark. */
	recovered: number;
	/** Keys that have been marked at least once. */
	marked: number;
	/** recovered / marked, as a percentage (integer). */
	percent: number;
}

export function recoverySnapshot(stats: CooldownStats | undefined, provider: string): RecoverySnapshot | null {
	const perKey = stats?.perKey;
	if (!perKey) return null;
	const prefix = `${provider}::`;
	let marked = 0;
	let recovered = 0;
	for (const [key, row] of Object.entries(perKey)) {
		if (!key.startsWith(prefix)) continue;
		if (row.markCount <= 0) continue;
		marked += 1;
		const markedAt = Date.parse(row.lastMarkAt ?? "");
		const succeededAt = Date.parse(row.lastSuccessAt ?? "");
		if (!Number.isNaN(markedAt) && !Number.isNaN(succeededAt) && succeededAt > markedAt) {
			recovered += 1;
		}
	}
	if (marked === 0) return null;
	return { recovered, marked, percent: Math.round((recovered / marked) * 100) };
}

export interface CooldownMetricSnapshot {
	/** Rules matched (rate-limit + quota), lifetime, this provider. */
	hits: number | null;
	/** Keys vetoed by the pool filter, lifetime, this provider. */
	suppressed: number | null;
	/** Keys cooling down right now (snapshot). */
	cooling: number | null;
	/** Key-level recovery, or null when nothing has been marked yet. */
	recovery: RecoverySnapshot | null;
}

/**
 * The cooldown tab's numbers.
 *
 * Hits and suppressions come from the SAME per_provider block the cooldown
 * rules already report, so the strip can never disagree with the plugin page.
 * `state` is the ALREADY FILTERED live cooldown snapshot for this provider.
 */
export function cooldownMetricSnapshot(
	stats: CooldownStats | undefined,
	provider: string,
	state: CooldownStateEntry[] | undefined,
): CooldownMetricSnapshot {
	let hits: number | null = null;
	let suppressed: number | null = null;
	if (stats) {
		const row = stats.perProvider?.[provider];
		hits = (row?.rate_limit.markCount ?? 0) + (row?.quota.markCount ?? 0);
		suppressed = (row?.rate_limit.suppressedCount ?? 0) + (row?.quota.suppressedCount ?? 0);
	}
	return {
		hits,
		suppressed,
		cooling: state ? state.length : null,
		recovery: recoverySnapshot(stats, provider),
	};
}