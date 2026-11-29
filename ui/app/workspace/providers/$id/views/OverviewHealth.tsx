import { COOLDOWN_OBSERVABILITY_POLLING_INTERVAL_MS } from "@/components/providerCooldown/defaults";
import { getQueryErrorStatus } from "@/components/providerCooldown/queryError";
import { useGetCapacityUsageQuery, useGetCooldownStateQuery } from "@/lib/store/apis/pluginsApi";
import { useGetProviderUsageQuery } from "@/lib/store/apis/providerUsageApi";
import type { ModelProvider } from "@/lib/types/config";
import { useTranslation } from "react-i18next";
import { METRIC_UNKNOWN } from "./StabilityMetricStrip";
import type { StabilityTabId } from "./StabilityStatusBar";

interface OverviewHealthProps {
	provider: ModelProvider;
	onNavigateTab?: (tab: StabilityTabId) => void;
}

/**
 * One-line health summary at the top of the overview.
 *
 * Three facts, each answering "is the provider healthy right now?" from a
 * different angle: is the gate armed and is anything over its budget, are keys
 * cooling down, and what is the 24h error rate. Each item navigates to the
 * surface that explains it — a health indicator that cannot be drilled into is
 * just a coloured word.
 *
 * Rules:
 *   - the plugin's two items are HIDDEN when the plugin is not loaded (HTTP
 *     400): the numbers do not exist, and rendering "0 keys cooling" would
 *     claim a healthy state nobody measured;
 *   - a pending fetch renders "—", never 0 (same rule as the rest of the page);
 *   - the 24h error rate is hidden when the log store is unavailable (503).
 */
export function OverviewHealth({ provider, onNavigateTab }: OverviewHealthProps) {
	const { t } = useTranslation("providers");
	const providerName = String(provider.name);

	const cooldownState = useGetCooldownStateQuery(undefined, { pollingInterval: COOLDOWN_OBSERVABILITY_POLLING_INTERVAL_MS });
	const capacityUsage = useGetCapacityUsageQuery(undefined, { pollingInterval: COOLDOWN_OBSERVABILITY_POLLING_INTERVAL_MS });
	const usage = useGetProviderUsageQuery(
		{ provider: providerName, windowMinutes: 24 * 60 },
		{ pollingInterval: COOLDOWN_OBSERVABILITY_POLLING_INTERVAL_MS },
	);

	const pluginMissing = getQueryErrorStatus(cooldownState.error) === 400 || getQueryErrorStatus(capacityUsage.error) === 400;
	const logsMissing = getQueryErrorStatus(usage.error) === 503;

	const capacity = provider.cooldown_policy?.capacity;
	const gateStateLabel =
		capacity === undefined
			? t("providers2.overview.capacityUsingDefault")
			: capacity.enabled === false
				? t("providers2.overview.capacityDisabled")
				: t("providers2.overview.capacityEnabled");

	const capacityEntries = capacityUsage.data
		? (capacityUsage.data.entries ?? []).filter((entry) => entry.provider === providerName)
		: undefined;
	const engagedCount = capacityEntries ? capacityEntries.filter((entry) => entry.retryAfterSeconds > 0).length : undefined;

	const coolingEntries = cooldownState.data
		? (cooldownState.data.state ?? []).filter((entry) => entry.provider === providerName)
		: undefined;
	const coolingCount = coolingEntries?.length;

	const totals = (usage.data?.entries ?? []).reduce(
		(acc, entry) => {
			acc.requests += entry.requests ?? 0;
			acc.errors += entry.errors ?? 0;
			return acc;
		},
		{ requests: 0, errors: 0 },
	);
	// 0/0 is undefined, not 0%: with no traffic the window was not measured.
	const errorRate = usage.data
		? totals.requests > 0
			? `${((totals.errors / totals.requests) * 100).toFixed(1)}%`
			: METRIC_UNKNOWN
		: METRIC_UNKNOWN;

	const showPluginItems = !pluginMissing;
	const showErrorRate = !logsMissing;
	if (!showPluginItems && !showErrorRate) return null;

	return (
		<div
			data-testid="providers2-overview-health"
			className="flex flex-wrap items-center gap-2 rounded-lg border border-dashed px-3 py-2 text-xs"
		>
			<span className="text-muted-foreground">{t("providers2.overview.healthTitle")}</span>
			{showPluginItems && (
				<button
					type="button"
					onClick={() => onNavigateTab?.("capacity")}
					data-testid="providers2-overview-health-gate"
					className="hover:bg-muted/60 flex items-center gap-1.5 rounded border px-2 py-1"
				>
					<span className="text-muted-foreground">{t("providers2.overview.healthGate")}</span>
					<span className="font-medium">{gateStateLabel}</span>
					{/* The over-threshold count is a separate fact; hide it until the
					    snapshot arrives rather than printing 0. */}
					{engagedCount !== undefined && (
						<span className={engagedCount > 0 ? "text-amber-600 dark:text-amber-500" : "text-muted-foreground"}>
							{t("providers2.overview.healthGateEngaged", { count: engagedCount })}
						</span>
					)}
				</button>
			)}
			{showPluginItems && (
				<button
					type="button"
					onClick={() => onNavigateTab?.("cooldown")}
					data-testid="providers2-overview-health-cooling"
					className="hover:bg-muted/60 flex items-center gap-1.5 rounded border px-2 py-1"
				>
					<span className="text-muted-foreground">{t("providers2.overview.healthCooling")}</span>
					{coolingCount === undefined ? (
						<span className="text-muted-foreground">{METRIC_UNKNOWN}</span>
					) : (
						<span className={coolingCount > 0 ? "text-amber-600 dark:text-amber-500" : "text-muted-foreground"}>
							{t("providers2.overview.healthCoolingCount", { count: coolingCount })}
						</span>
					)}
				</button>
			)}
			{showErrorRate && (
				// A plain anchor (not TanStack Link) mirrors how the log page opens
				// its own rows; the provider filter is the same query param the log
				// page parses.
				<a
					href={`/workspace/logs?providers=${encodeURIComponent(providerName)}`}
					data-testid="providers2-overview-health-error-rate"
					className="hover:bg-muted/60 flex items-center gap-1.5 rounded border px-2 py-1"
				>
					<span className="text-muted-foreground">{t("providers2.overview.healthErrorRate")}</span>
					<span className="font-mono font-medium">{errorRate}</span>
				</a>
			)}
		</div>
	);
}