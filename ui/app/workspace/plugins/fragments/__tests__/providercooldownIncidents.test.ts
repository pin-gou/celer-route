// @vitest-environment node

import { describe, expect, it } from "vitest";
import { buildIncidentRows, cooldownRemainingSeconds, countEngagedGateBudgets, isGateEngaged } from "../providercooldownIncidents";
import type { CapacityUsageEntry, CooldownStateEntry } from "@/lib/types/plugins";

const NOW = Date.parse("2026-11-29T13:00:00Z");

const cooling = (overrides: Partial<CooldownStateEntry> = {}): CooldownStateEntry => ({
	provider: "sensenova",
	keyId: "key-1",
	keyName: "shq185",
	model: "deepseek-flash",
	expireAt: "2026-11-29T13:00:45Z",
	reason: "rate_limit",
	...overrides,
});

const gate = (overrides: Partial<CapacityUsageEntry> = {}): CapacityUsageEntry => ({
	provider: "sensenova",
	model: "deepseek-flash",
	scope: "provider_model",
	windowSeconds: 40,
	usedTokens: 285_472,
	usedRequests: 0,
	tokenLimit: 270_000,
	requestLimit: 0,
	headroom: 0.9,
	thresholdTokens: 216_000,
	thresholdRequests: 0,
	retryAfterSeconds: 28,
	source: "provider",
	...overrides,
});

describe("cooldownRemainingSeconds", () => {
	it("rounds the distance to the expiry", () => {
		expect(cooldownRemainingSeconds("2026-11-29T13:00:45Z", NOW)).toBe(45);
	});

	it("goes negative once the entry has already expired", () => {
		expect(cooldownRemainingSeconds("2026-11-29T12:59:50Z", NOW)).toBe(-10);
	});

	it("returns null for an unparseable timestamp instead of NaN", () => {
		expect(cooldownRemainingSeconds("not-a-date", NOW)).toBeNull();
	});
});

describe("isGateEngaged", () => {
	it("only counts budgets the gate is actually refusing", () => {
		expect(isGateEngaged(gate({ retryAfterSeconds: 0 }))).toBe(false);
		expect(isGateEngaged(gate({ retryAfterSeconds: 1 }))).toBe(true);
	});

	it("counts engaged budgets fleet-wide", () => {
		expect(countEngagedGateBudgets([gate(), gate({ retryAfterSeconds: 0 }), gate({ provider: "openai" })])).toBe(2);
	});
});

describe("buildIncidentRows", () => {
	it("merges both mechanisms into one list", () => {
		const rows = buildIncidentRows([cooling()], [gate()], NOW);
		expect(rows.map((row) => row.kind)).toEqual(["gate", "rate_limit"]);
		// The cooldown row keeps enough to render and to unfreeze.
		const coolingRow = rows.find((row) => row.kind === "rate_limit");
		expect(coolingRow?.cooldown?.keyId).toBe("key-1");
		expect(coolingRow?.keyName).toBe("shq185");
		// The gate row keeps the budget, so its own retry hint is readable.
		expect(rows[0].gate?.usedTokens).toBe(285_472);
	});

	it("classifies a quota cooldown as quota", () => {
		const rows = buildIncidentRows([cooling({ reason: "quota" })], [], NOW);
		expect(rows[0].kind).toBe("quota");
	});

	it("leaves idle budgets out of the incident list", () => {
		const rows = buildIncidentRows([], [gate({ retryAfterSeconds: 0 })], NOW);
		expect(rows).toEqual([]);
	});

	it("orders by time to lift, soonest first", () => {
		const rows = buildIncidentRows(
			[cooling({ keyId: "slow", expireAt: "2026-11-29T13:52:00Z" }), cooling({ keyId: "fast", expireAt: "2026-11-29T13:00:05Z" })],
			[gate({ retryAfterSeconds: 28 })],
			NOW,
		);
		expect(rows.map((row) => row.keyId ?? row.kind)).toEqual(["fast", "gate", "slow"]);
	});

	it("keeps blocked rows with no deadline, sorting them last", () => {
		const rows = buildIncidentRows([cooling({ keyId: "undated", expireAt: "not-a-date" }), cooling({ keyId: "soon" })], [], NOW);
		expect(rows.map((row) => row.keyId)).toEqual(["soon", "undated"]);
		expect(rows[1].remainingSeconds).toBeNull();
		expect(rows[1].kind).toBe("rate_limit");
	});

	it("is stable across polls of unchanged data", () => {
		const input: [CooldownStateEntry[], CapacityUsageEntry[]] = [[cooling()], [gate()]];
		expect(buildIncidentRows(...input, NOW)).toEqual(buildIncidentRows(...input, NOW));
	});
});