import { DEFAULT_ESCALATION_MAX_MULTIPLIER } from "@/components/providerCooldown/defaults";
import type { CooldownCapacityConfig, CooldownPolicy } from "@/lib/types/config";
import type { PolicySection } from "./cooldownPolicyModel";

/**
 * What "restore global default" is about to wipe, computed from the stored
 * policy so the confirmation dialog can list it item by item instead of asking
 * "are you sure?" with nothing to be sure about.
 *
 * The per-key budget overrides are the main reason this confirmation exists: a
 * `scope: "key"` gate can carry one hand-tuned budget per credential (and per
 * model), and clearing a section drops all of them at once.
 *
 * Only the sections the CALLING form owns are summarised: after the editor was
 * split in two, each half can only clear its own sections, so listing the
 * other half's data would describe a deletion that will not happen.
 */
export interface PolicyRemovalSummary {
	/** Whether any of the owned sections is actually stored. */
	hasPolicy: boolean;
	rateLimit?: { enabled: boolean; matchCount: number; ttlSeconds: number };
	quota?: { enabled: boolean; matchCount: number; ttlSeconds: number };
	escalation?: { enabled: boolean; maxMultiplier: number };
	capacity?: {
		enabled: boolean;
		scope: CooldownCapacityConfig["scope"];
		windowSeconds?: number;
		headroom?: number;
		/** Number of credentials carrying a `key_limits` entry. */
		keyCount: number;
		/** Total number of per-model overrides across those credentials. */
		modelOverrideCount: number;
	};
	learning?: { enabled: boolean; windowSeconds?: number; maxSamples?: number };
}

export function summarizePolicyForRemoval(
	policy: CooldownPolicy | null | undefined,
	sections: readonly PolicySection[],
): PolicyRemovalSummary {
	if (!policy) return { hasPolicy: false };
	const owns = (key: PolicySection) => sections.includes(key);
	const summarizeRule = (rule: CooldownPolicy["rate_limit"]) =>
		rule
			? {
					// `enabled` absent means "active" everywhere else in this UI.
					enabled: rule.enabled !== false,
					matchCount: rule.match?.length ?? 0,
					ttlSeconds: rule.ttl_seconds ?? 0,
				}
			: undefined;
	const keyLimits = policy.capacity?.key_limits ?? {};
	const keyEntries = Object.values(keyLimits);
	return {
		hasPolicy: sections.some((key) => policy[key] !== undefined),
		rateLimit: owns("rate_limit") ? summarizeRule(policy.rate_limit) : undefined,
		quota: owns("quota") ? summarizeRule(policy.quota) : undefined,
		escalation:
			owns("escalation") && policy.escalation
				? {
						enabled: policy.escalation.enabled !== false,
						maxMultiplier: policy.escalation.max_multiplier ?? DEFAULT_ESCALATION_MAX_MULTIPLIER,
					}
				: undefined,
		capacity:
			owns("capacity") && policy.capacity
				? {
						enabled: policy.capacity.enabled !== false,
						scope: policy.capacity.scope,
						windowSeconds: policy.capacity.window_seconds,
						headroom: policy.capacity.headroom,
						keyCount: keyEntries.length,
						modelOverrideCount: keyEntries.reduce((total, entry) => total + Object.keys(entry.models ?? {}).length, 0),
					}
				: undefined,
		learning:
			owns("learning") && policy.learning
				? {
						enabled: policy.learning.enabled !== false,
						windowSeconds: policy.learning.window_seconds,
						maxSamples: policy.learning.max_samples,
					}
				: undefined,
	};
}