import type { CooldownPolicy } from "@/lib/types/config";

/**
 * Which sections of `cooldown_policy` each half of the stability UI owns.
 *
 * The policy is ONE stored object but TWO things were crammed into it, and
 * they answer different questions:
 *
 *   - the capacity gate (`capacity` + `learning`) runs BEFORE a request and
 *     decides whether to send it, budgeting against a rolling window;
 *   - the cooldown rules (`rate_limit` + `quota` + `escalation`) run AFTER a
 *     429 and decide how long a key sits out of rotation.
 *
 * Splitting the editor into two forms only stays safe if each form writes
 * exactly the sections it owns and leaves the rest of the stored object alone.
 * That contract is expressed here, once, instead of being re-derived in every
 * component (the previous single form owned all five keys and rebuilt the
 * whole policy on every save).
 */
export type PolicySection = "rate_limit" | "quota" | "escalation" | "capacity" | "learning";

/** Sections owned by the 冷却策略 (cooldown rules) form. */
export const COOLDOWN_RULE_SECTIONS = ["rate_limit", "quota", "escalation"] as const;
/** Sections owned by the 容量闸门 (capacity gate) form. */
export const CAPACITY_GATE_SECTIONS = ["capacity", "learning"] as const;

export type CooldownRuleSection = (typeof COOLDOWN_RULE_SECTIONS)[number];
export type CapacityGateSection = (typeof CAPACITY_GATE_SECTIONS)[number];

/**
 * Merges `own` into the stored policy while touching ONLY the owned keys.
 *
 * - a key present in `own` overwrites the stored value;
 * - a key present in `own` with value `undefined` is deleted (that is the
 *   wire-level signal for "inherit the plugin default");
 * - every other key — the other form's sections, `health`, and anything a
 *   newer backend added — is carried over verbatim.
 */
export function mergeOwnedSections(
	stored: CooldownPolicy | null | undefined,
	ownedSections: readonly PolicySection[],
	own: Partial<Record<PolicySection, unknown>>,
): CooldownPolicy {
	const policy: Record<string, unknown> = { ...(stored ?? {}) };
	for (const key of ownedSections) {
		const value = own[key];
		if (value === undefined) {
			delete policy[key];
		} else {
			policy[key] = value;
		}
	}
	return policy as unknown as CooldownPolicy;
}

/**
 * The policy left after removing `sections` — what a "restore global default"
 * restricted to one half of the UI would actually write.
 *
 * Returns `null` when nothing but the removed sections was stored: that is the
 * wire-level "clear the whole policy" value, and sending it keeps a provider
 * with no remaining overrides exactly as clean as the old whole-policy clear
 * did. Otherwise the remaining object is written back so the OTHER half's
 * configuration survives.
 */
export function remainingPolicyAfterRemoving(
	stored: CooldownPolicy | null | undefined,
	sections: readonly PolicySection[],
): CooldownPolicy | null {
	if (!stored) return null;
	const remaining: Record<string, unknown> = { ...stored };
	for (const key of sections) delete remaining[key];
	return Object.keys(remaining).length === 0 ? null : (remaining as unknown as CooldownPolicy);
}