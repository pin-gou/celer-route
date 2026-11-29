import { describe, expect, it } from "vitest";
import {
	buildCapacityRow,
	capacityTone,
	filterOverThreshold,
	groupCapacityRows,
	sortCapacityRows,
	summarizeCapacity,
	usedPercent,
	type CapacityMatrixRow,
} from "./capacityMatrix";
import type { CapacityUsageEntry } from "@/lib/types/plugins";

const entry = (overrides: Partial<CapacityUsageEntry> = {}): CapacityUsageEntry => ({
	provider: "sensenova",
	model: "deepseek-flash",
	scope: "key",
	keyId: "key-1",
	keyName: "shq",
	windowSeconds: 40,
	usedTokens: 1000,
	usedRequests: 10,
	tokenLimit: 1000,
	requestLimit: 0,
	headroom: 0.9,
	thresholdTokens: 900,
	thresholdRequests: 0,
	limitSource: "key_model",
	retryAfterSeconds: 0,
	source: "provider",
	...overrides,
});

const rows = (...entries: CapacityUsageEntry[]): CapacityMatrixRow[] => entries.map(buildCapacityRow);

describe("usedPercent", () => {
	it("returns the real ratio, unclamped", () => {
		// 245,673 / 90,000 is 273% — clamping it to 100% hides the only
		// actionable fact on the row.
		expect(usedPercent(245673, 90000)).toBe(273);
	});

	it("returns null when there is no limit", () => {
		expect(usedPercent(97883, 0)).toBeNull();
	});
});

describe("capacityTone", () => {
	it("bands by distance to the threshold", () => {
		expect(capacityTone(50, 0.9)).toBe("default");
		expect(capacityTone(95, 0.9)).toBe("warning");
		expect(capacityTone(120, 0.9)).toBe("destructive");
		expect(capacityTone(null, 0.9)).toBe("default");
	});
});

describe("buildCapacityRow", () => {
	it("reports the worse of the two dimensions as the row's percentage", () => {
		// The gate blocks on whichever dimension crosses first, so the row is
		// only as healthy as its worst dimension.
		const row = buildCapacityRow(entry({ usedTokens: 450, thresholdTokens: 900, usedRequests: 45, thresholdRequests: 30 }));
		expect(row.percent).toBe(150);
		expect(row.dimension).toBe("requests");
		expect(row.remaining).toBe(-15);
		expect(row.overThreshold).toBe(true);
	});

	it("treats a budget without any limit as unlimited but still reports its usage", () => {
		const row = buildCapacityRow(entry({ usedTokens: 188302, thresholdTokens: 0, tokenLimit: 0, thresholdRequests: 0 }));
		expect(row.percent).toBeNull();
		expect(row.dimension).toBeNull();
		expect(row.remaining).toBeNull();
		expect(row.overThreshold).toBe(false);
		expect(row.entry.usedTokens).toBe(188302);
	});

	it("keeps the credential in the row identity", () => {
		expect(buildCapacityRow(entry({ keyId: "a" })).rowId).toBe("deepseek-flash|a");
		expect(buildCapacityRow(entry({ keyId: undefined, scope: "provider_model" })).rowId).toBe("deepseek-flash");
	});
});

describe("sortCapacityRows", () => {
	it("puts the budgets the gate is blocking first", () => {
		const sorted = sortCapacityRows(
			rows(
				entry({ keyId: "a", usedTokens: 100, thresholdTokens: 900 }),
				entry({ keyId: "b", usedTokens: 800, thresholdTokens: 900, retryAfterSeconds: 12 }),
			),
		);
		expect(sorted.map((row) => row.entry.keyId)).toEqual(["b", "a"]);
	});

	it("sorts by the true percentage, worst first", () => {
		const sorted = sortCapacityRows(
			rows(
				entry({ keyId: "a", usedTokens: 100, thresholdTokens: 900 }),
				entry({ keyId: "b", usedTokens: 800, thresholdTokens: 900 }),
				entry({ keyId: "c", usedTokens: 450, thresholdTokens: 900 }),
			),
		);
		expect(sorted.map((row) => row.entry.keyId)).toEqual(["b", "c", "a"]);
	});

	it("puts unlimited budgets after the ones with a percentage", () => {
		const sorted = sortCapacityRows(
			rows(
				entry({ keyId: "none", usedTokens: 5, thresholdTokens: 0, tokenLimit: 0 }),
				entry({ keyId: "some", usedTokens: 10, thresholdTokens: 900 }),
			),
		);
		expect(sorted.map((row) => row.entry.keyId)).toEqual(["some", "none"]);
	});

	it("is stable across polls for equal percentages", () => {
		const sorted = sortCapacityRows(
			rows(entry({ keyId: "b", keyName: "b", model: "m2" }), entry({ keyId: "a", keyName: "a", model: "m1" })),
		);
		expect(sorted.map((row) => row.entry.keyId)).toEqual(["a", "b"]);
	});
});

describe("groupCapacityRows", () => {
	it("groups by credential and keeps the matrix order inside the group", () => {
		const groups = groupCapacityRows(
			sortCapacityRows(
				rows(
					entry({ keyId: "a", model: "m1", usedTokens: 900, thresholdTokens: 900 }),
					entry({ keyId: "b", model: "m2", usedTokens: 100, thresholdTokens: 900 }),
					entry({ keyId: "a", model: "m3", usedTokens: 450, thresholdTokens: 900 }),
				),
			),
		);
		expect(groups.map((group) => group.keyId)).toEqual(["a", "b"]);
		expect(groups[0].rows.map((row) => row.entry.model)).toEqual(["m1", "m3"]);
	});
});

describe("filterOverThreshold", () => {
	it("keeps only the budgets at or over their threshold", () => {
		const filtered = filterOverThreshold(
			rows(
				entry({ keyId: "a", usedTokens: 900, thresholdTokens: 900 }),
				entry({ keyId: "b", usedTokens: 100, thresholdTokens: 900 }),
				entry({ keyId: "c", usedTokens: 188302, thresholdTokens: 0, tokenLimit: 0 }),
			),
		);
		expect(filtered.map((row) => row.entry.keyId)).toEqual(["a"]);
	});
});

describe("summarizeCapacity", () => {
	it("counts budgets, engaged ones, over-threshold ones and unlimited ones", () => {
		expect(
			summarizeCapacity(
				rows(
					entry({ keyId: "a", usedTokens: 900, thresholdTokens: 900, retryAfterSeconds: 10 }),
					entry({ keyId: "b", usedTokens: 100, thresholdTokens: 900 }),
					entry({ keyId: "c", usedTokens: 5, thresholdTokens: 0, tokenLimit: 0 }),
				),
			),
		).toEqual({ total: 3, engaged: 1, overThreshold: 1, unlimited: 1 });
	});
});