import type { CapacityUsageEntry, CooldownStateEntry } from "@/lib/types/plugins";

/**
 * The fleet page's "happening now" table.
 *
 * Two mechanisms block requests, and on this page they are two ends of ONE
 * incident: the capacity gate refuses a request before it leaves the gateway,
 * and when something still reaches the upstream and comes back 429, the key is
 * cooled down. The provider detail page keeps them apart because it tunes one
 * mechanism at a time; the fleet page is read by whoever is on call, who only
 * cares "what is blocked right now and for how long".
 *
 * Showing them as two lists made the operator cross-reference them by eye (a
 * provider over its budget on top, the same provider's keys cooling down
 * further below). One merged list, ordered by time-to-lift, answers the
 * question in a single scan.
 *
 * Everything here is a pure function so the merge + ordering rules can be
 * tested without a DOM: an ordering rule that silently rots still LOOKS fine.
 */

export type IncidentKind = "gate" | "rate_limit" | "quota";

/** One blocked thing: a gate refusal or a cooling key. */
export interface IncidentRow {
	/** Stable identity — React key and the DOM test-id suffix. */
	id: string;
	kind: IncidentKind;
	provider: string;
	/** Credential id; empty string on a keyless cooldown entry. */
	keyId?: string;
	keyName?: string;
	/** Model the block applies to; empty when it covers all models. */
	model?: string;
	/** Seconds until the block lifts; null when the backend gave no deadline. */
	remainingSeconds: number | null;
	/** Present on cooldown rows (drives the unfreeze action). */
	cooldown?: CooldownStateEntry;
	/** Present on gate rows (drives the "view gate" jump). */
	gate?: CapacityUsageEntry;
}

/** Seconds until `expireAt`, negative when already elapsed, null when unparseable. */
export function cooldownRemainingSeconds(expireAt: string, nowMs: number): number | null {
	const at = Date.parse(expireAt);
	if (Number.isNaN(at)) return null;
	return Math.round((at - nowMs) / 1000);
}

/**
 * The gate is blocking this budget right now.
 *
 * `retryAfterSeconds` is the only signal that distinguishes "the budget is
 * over its threshold" from "the gate is refusing traffic because of it", so
 * only engaged budgets belong in the incident table; the rest live in the
 * water-level table.
 */
export function isGateEngaged(entry: CapacityUsageEntry): boolean {
	return entry.retryAfterSeconds > 0;
}

/**
 * Merges both mechanisms into one list, soonest-to-lift first.
 *
 * Rows with no deadline sort last (they are still blocked, so they cannot be
 * dropped) and ties fall back to provider then id, so the order does not
 * reshuffle between two polls of unchanged data.
 */
export function buildIncidentRows(
	cooling: readonly CooldownStateEntry[],
	capacity: readonly CapacityUsageEntry[],
	nowMs: number,
): IncidentRow[] {
	const rows: IncidentRow[] = [];

	for (const entry of cooling) {
		rows.push({
			id: `cooling|${entry.provider}|${entry.keyId}|${entry.model ?? ""}`,
			kind: entry.reason === "quota" ? "quota" : "rate_limit",
			provider: entry.provider,
			keyId: entry.keyId,
			keyName: entry.keyName,
			model: entry.model,
			remainingSeconds: cooldownRemainingSeconds(entry.expireAt, nowMs),
			cooldown: entry,
		});
	}

	for (const entry of capacity) {
		if (!isGateEngaged(entry)) continue;
		rows.push({
			id: `gate|${entry.provider}|${entry.keyId ?? ""}|${entry.model ?? ""}`,
			kind: "gate",
			provider: entry.provider,
			keyId: entry.keyId,
			keyName: entry.keyName,
			model: entry.model,
			remainingSeconds: entry.retryAfterSeconds,
			gate: entry,
		});
	}

	return rows.sort((a, b) => {
		const aRemaining = a.remainingSeconds ?? Number.POSITIVE_INFINITY;
		const bRemaining = b.remainingSeconds ?? Number.POSITIVE_INFINITY;
		if (aRemaining !== bRemaining) return aRemaining - bRemaining;
		if (a.provider !== b.provider) return a.provider.localeCompare(b.provider);
		return a.id.localeCompare(b.id);
	});
}

/** How many budgets the gate is refusing traffic for, right now. */
export function countEngagedGateBudgets(capacity: readonly CapacityUsageEntry[]): number {
	return capacity.filter(isGateEngaged).length;
}