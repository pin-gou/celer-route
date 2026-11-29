import { describe, expect, it } from "vitest";
import { CAPACITY_GATE_SECTIONS, COOLDOWN_RULE_SECTIONS, mergeOwnedSections, remainingPolicyAfterRemoving } from "../cooldownPolicyModel";
import type { CooldownPolicy } from "@/lib/types/config";

/**
 * The stored `cooldown_policy` is one object edited by two forms. These are the
 * primitives that keep them from erasing each other — every "saving the gate
 * wiped my rules" regression would go through one of these functions.
 */
const STORED = {
	rate_limit: { match: [{ status_code: 429 }], match_mode: "any", ttl_seconds: 25 },
	quota: { match: [{ status_code: 429 }], match_mode: "any", ttl_seconds: 600 },
	escalation: { enabled: true, max_multiplier: 4 },
	capacity: { enabled: true, scope: "key", token_limit: 10 },
	learning: { enabled: true, window_seconds: 60 },
	health: { enabled: true },
	future_section: { x: 1 },
} as unknown as CooldownPolicy;

describe("mergeOwnedSections", () => {
	it("overwrites only the owned keys and carries everything else verbatim", () => {
		const merged = mergeOwnedSections(STORED, CAPACITY_GATE_SECTIONS, {
			capacity: { enabled: true, token_limit: 99 },
			learning: undefined,
		});

		expect(merged.capacity).toEqual({ enabled: true, token_limit: 99 });
		// undefined means "inherit" → the key is removed, not sent.
		expect(merged).not.toHaveProperty("learning");
		// The other half, the unedited section and unknown keys all survive.
		expect(merged.rate_limit).toEqual(STORED.rate_limit);
		expect(merged.quota).toEqual(STORED.quota);
		expect(merged.escalation).toEqual(STORED.escalation);
		expect(merged.health).toEqual({ enabled: true });
		expect((merged as Record<string, unknown>).future_section).toEqual({ x: 1 });
	});

	it("does not touch the cooldown sections when the gate form saves", () => {
		const merged = mergeOwnedSections(STORED, COOLDOWN_RULE_SECTIONS, { rate_limit: { ttl_seconds: 30 } });
		expect(merged.rate_limit).toEqual({ ttl_seconds: 30 });
		expect(merged.capacity).toEqual(STORED.capacity);
		expect(merged.learning).toEqual(STORED.learning);
	});

	it("starts from an empty policy when nothing is stored", () => {
		const merged = mergeOwnedSections(undefined, CAPACITY_GATE_SECTIONS, { capacity: { enabled: true } });
		expect(merged).toEqual({ capacity: { enabled: true } });
	});
});

describe("remainingPolicyAfterRemoving", () => {
	it("keeps the other half's sections when this half is cleared", () => {
		const remaining = remainingPolicyAfterRemoving(STORED, COOLDOWN_RULE_SECTIONS);

		expect(remaining).toEqual({
			capacity: STORED.capacity,
			learning: STORED.learning,
			health: { enabled: true },
			future_section: { x: 1 },
		});
	});

	it("keeps the cooldown rules when the gate is cleared", () => {
		const remaining = remainingPolicyAfterRemoving(STORED, CAPACITY_GATE_SECTIONS);

		expect(remaining).toEqual({
			rate_limit: STORED.rate_limit,
			quota: STORED.quota,
			escalation: STORED.escalation,
			health: { enabled: true },
			future_section: { x: 1 },
		});
	});

	it("returns null when nothing but the removed sections was stored", () => {
		// null is the wire-level "no custom policy" value: a provider with no
		// remaining overrides should be left exactly as clean as before.
		expect(remainingPolicyAfterRemoving({ rate_limit: STORED.rate_limit } as CooldownPolicy, COOLDOWN_RULE_SECTIONS)).toBeNull();
		expect(remainingPolicyAfterRemoving(undefined, COOLDOWN_RULE_SECTIONS)).toBeNull();
		expect(remainingPolicyAfterRemoving(null, CAPACITY_GATE_SECTIONS)).toBeNull();
	});

	it("does not mutate the stored policy", () => {
		const before = JSON.stringify(STORED);
		remainingPolicyAfterRemoving(STORED, COOLDOWN_RULE_SECTIONS);
		expect(JSON.stringify(STORED)).toBe(before);
	});
});