import type { CapacityUsageEntry } from "@/lib/types/plugins";

/**
 * The capacity gate's water level, as a MATRIX.
 *
 * The card this module backs used to render one block per budget, which made
 * "which budget is closest to blocking" a reading exercise: the operator had
 * to scan every block and compare percentages by eye. A table with one row per
 * budget and a sorted percentage column answers that question at a glance.
 *
 * Everything here is a PURE function of the entries the plugin reports, so the
 * ordering / grouping / summary rules can be unit-tested without a DOM — the
 * sorting rule is the part that silently rots (a row that sorts first but
 * renders last is indistinguishable from a bug in the data).
 */

/** Which consumption dimension a number belongs to. */
export type CapacityDimension = "tokens" | "requests";

export type CapacityTone = "default" | "warning" | "destructive";

/**
 * used/threshold as a percentage, deliberately NOT clamped.
 *
 * The bar is clamped to 100% of its own width, but the NUMBER must stay
 * honest: 245,673 / 90,000 is 273%, and rounding that to "100%" hides the only
 * actionable fact on the row (the provider sent far more than the budget).
 * Returns null when there is no limit (threshold 0), because then no ratio
 * exists at all.
 */
export function usedPercent(used: number, threshold: number): number | null {
	if (threshold <= 0) return null;
	return Math.round((used / threshold) * 100);
}

/**
 * Colour bands: over the threshold is destructive, "at the headroom" (the last
 * stretch of the budget before the gate engages) is amber, everything else is
 * the default primary bar.
 */
export function capacityTone(percent: number | null, headroom: number): CapacityTone {
	if (percent === null) return "default";
	if (percent >= 100) return "destructive";
	if (percent >= 100 * headroom) return "warning";
	return "default";
}

/** One budget, flattened into the columns the matrix renders. */
export interface CapacityMatrixRow {
	entry: CapacityUsageEntry;
	/** Stable identity of the row (also the suffix of its test ids). */
	rowId: string;
	/** Credential display name (empty when the budget is not key-scoped). */
	keyLabel: string;
	/** Model the budget covers (empty = all models). */
	modelLabel: string;
	tokenPercent: number | null;
	requestPercent: number | null;
	/**
	 * The row's true consumption ratio: the WORSE of the two dimensions.
	 * The gate blocks on whichever dimension crosses first, so a row is only
	 * "at 40%" if both dimensions are at 40%.
	 */
	percent: number | null;
	/** The dimension that drives `percent` (null when the budget has no limit). */
	dimension: CapacityDimension | null;
	/**
	 * How much is left before the gate engages, on the governing dimension.
	 * Negative means the budget is already over.
	 */
	remaining: number | null;
	/** True when at least one dimension is at or over its threshold. */
	overThreshold: boolean;
	/** True while the gate is actually blocking this budget. */
	engaged: boolean;
}

/**
 * The row identity: a key-scoped budget is one row per (credential, model),
 * so the credential is part of the identity — the model alone would collide
 * across credentials.
 */
export function capacityRowId(entry: CapacityUsageEntry): string {
	return entry.keyId ? `${entry.model || "all"}|${entry.keyId}` : entry.model || "all";
}

/** Flattens one accounting entry into the matrix row it renders as. */
export function buildCapacityRow(entry: CapacityUsageEntry): CapacityMatrixRow {
	const tokenPercent = usedPercent(entry.usedTokens, entry.thresholdTokens);
	const requestPercent = usedPercent(entry.usedRequests, entry.thresholdRequests);

	// The governing dimension is the one closer to (or past) its threshold.
	let dimension: CapacityDimension | null = null;
	if (tokenPercent !== null && requestPercent !== null) {
		dimension = tokenPercent >= requestPercent ? "tokens" : "requests";
	} else if (tokenPercent !== null) {
		dimension = "tokens";
	} else if (requestPercent !== null) {
		dimension = "requests";
	}

	const percent = tokenPercent === null ? requestPercent : requestPercent === null ? tokenPercent : Math.max(tokenPercent, requestPercent);

	const used = dimension === "requests" ? entry.usedRequests : entry.usedTokens;
	const threshold = dimension === "requests" ? entry.thresholdRequests : entry.thresholdTokens;

	return {
		entry,
		rowId: capacityRowId(entry),
		keyLabel: entry.keyName ?? entry.keyId ?? "",
		modelLabel: entry.model ?? "",
		tokenPercent,
		requestPercent,
		percent,
		dimension,
		remaining: dimension === null ? null : threshold - used,
		overThreshold: percent !== null && percent >= 100,
		engaged: entry.retryAfterSeconds > 0,
	};
}

/**
 * The matrix order.
 *
 * 1. budgets the gate is blocking RIGHT NOW come first — they are the ones
 *    losing requests;
 * 2. then by the true percentage, worst first;
 * 3. budgets without a limit have no percentage and therefore sort last
 *    (they are still shown — a budget with no limit is a configuration fact,
 *    not noise);
 * 4. ties fall back to the credential and model names so the order is stable
 *    across polls (a row that jumps around between refreshes is unreadable).
 */
export function sortCapacityRows(rows: CapacityMatrixRow[]): CapacityMatrixRow[] {
	return [...rows].sort((a, b) => {
		if (a.engaged !== b.engaged) return a.engaged ? -1 : 1;
		const aPercent = a.percent ?? Number.NEGATIVE_INFINITY;
		const bPercent = b.percent ?? Number.NEGATIVE_INFINITY;
		if (aPercent !== bPercent) return bPercent - aPercent;
		if (a.keyLabel !== b.keyLabel) return a.keyLabel.localeCompare(b.keyLabel);
		return a.modelLabel.localeCompare(b.modelLabel);
	});
}

/** Rows grouped by credential, keeping the matrix order inside each group. */
export interface CapacityMatrixGroup {
	/** Credential id (empty for provider / provider-model budgets). */
	keyId: string;
	keyName?: string;
	rows: CapacityMatrixRow[];
}

/**
 * Groups the sorted rows by credential.
 *
 * The groups appear in the order of their best row, so the credential that is
 * closest to blocking is still the first thing the operator sees.
 */
export function groupCapacityRows(rows: CapacityMatrixRow[]): CapacityMatrixGroup[] {
	const groups = new Map<string, CapacityMatrixGroup>();
	for (const row of rows) {
		const id = row.entry.keyId ?? "";
		const group = groups.get(id) ?? { keyId: id, keyName: row.entry.keyName, rows: [] };
		group.rows.push(row);
		groups.set(id, group);
	}
	return Array.from(groups.values());
}

/** Keeps only the budgets that are at or over their threshold. */
export function filterOverThreshold(rows: CapacityMatrixRow[]): CapacityMatrixRow[] {
	return rows.filter((row) => row.overThreshold);
}

/** The numbers the card's header line reports. */
export interface CapacitySummary {
	/** How many budgets the gate is tracking. */
	total: number;
	/** How many budgets the gate is blocking right now. */
	engaged: number;
	/** How many budgets are at or over their threshold. */
	overThreshold: number;
	/** How many budgets have no limit at all. */
	unlimited: number;
}

/** Counts what the header line says about the whole set of budgets. */
export function summarizeCapacity(rows: CapacityMatrixRow[]): CapacitySummary {
	return {
		total: rows.length,
		engaged: rows.filter((row) => row.engaged).length,
		overThreshold: rows.filter((row) => row.overThreshold).length,
		unlimited: rows.filter((row) => row.percent === null).length,
	};
}