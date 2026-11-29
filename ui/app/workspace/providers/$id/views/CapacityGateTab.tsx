import { CapacityGateFormFragment } from "@/app/workspace/providers/fragments/capacityGateFormFragment";
import { COOLDOWN_OBSERVABILITY_POLLING_INTERVAL_MS } from "@/components/providerCooldown/defaults";
import { cooldownWindowMinutes } from "@/components/providerCooldown/cooldownWindow";
import { getQueryErrorStatus } from "@/components/providerCooldown/queryError";
import { useCooldownWindow } from "@/components/providerCooldown/useCooldownWindow";
import { useGetProviderUsageQuery } from "@/lib/store/apis/providerUsageApi";
import type { ModelProvider } from "@/lib/types/config";
import { AdoptionHistory } from "./AdoptionHistory";
import { CapacityMetrics } from "./CapacityMetrics";
import { CooldownCapacityCard } from "./CooldownCapacityCard";
import { ProviderUsageCard } from "./ProviderUsageCard";
import { StabilityStatusBar, type StabilityTabId } from "./StabilityStatusBar";

interface CapacityGateTabProps {
	provider: ModelProvider;
	onNavigateTab?: (tab: StabilityTabId) => void;
}

/**
 * 容量闸门 tab — the BEFORE-the-fact half of self-healing.
 *
 * Vertical structure, mirroring the cooldown tab:
 *   ⓪ north star    — what the gate has actually prevented (its success is the
 *                     absence of a 429, so the leading number is "refused");
 *   ① now           — live budget water level (used vs threshold per budget);
 *   ② distribution  — which model × key is consuming the budget;
 *   ③ config        — capacity + learning, preceded by the adoption history.
 *
 * The gate's success metric is "no 429 is ever produced", so the observation
 * here is about consumption BEFORE upstream rejects anything — which is why
 * the per-key usage table lives on this side rather than under the cooldown
 * rules it used to share a tab with.
 */
export function CapacityGateTab({ provider, onNavigateTab }: CapacityGateTabProps) {
	const [window, setWindow] = useCooldownWindow();
	const windowMinutes = cooldownWindowMinutes(window);

	const usage = useGetProviderUsageQuery(
		{ provider: String(provider.name), windowMinutes },
		{ pollingInterval: COOLDOWN_OBSERVABILITY_POLLING_INTERVAL_MS },
	);

	// No logs store means the usage breakdown cannot be computed at all. The
	// gate's own editor works without it, so the card is dropped instead of
	// showing an error the operator cannot act on.
	const logsUnavailable = getQueryErrorStatus(usage.error) === 503;

	return (
		<div className="space-y-4">
			{/* ⓪ The gate's own north star, before the shared window header: the
			    lifetime interception count is not window-scoped, and burying it
			    under the traffic summary made it read as a window metric. */}
			<CapacityMetrics provider={provider} />

			<StabilityStatusBar provider={provider} window={window} onWindowChange={setWindow} onNavigateTab={onNavigateTab} />

			{/* ① Now: the gate's water level. Kept as-is in this phase; the
			    matrix rework belongs to the observation phase. */}
			<CooldownCapacityCard provider={provider} />

			{/* ② Distribution: which model × key is spending the budget. */}
			{!logsUnavailable && (
				<ProviderUsageCard
					usage={{
						entries: usage.data?.entries ?? [],
						isLoading: usage.isLoading,
						hasError: Boolean(usage.error),
						updatedAt: usage.fulfilledTimeStamp,
					}}
				/>
			)}

			{/* ③ Config. The adoption history sits directly above the editor it
			    feeds: it answers "what did I change last time" at the moment the
			    operator is about to change it again. */}
			<AdoptionHistory provider={provider} />
			<div data-testid="providers2-capacity-policy-card" className="rounded-lg border">
				<CapacityGateFormFragment provider={provider} />
			</div>
		</div>
	);
}