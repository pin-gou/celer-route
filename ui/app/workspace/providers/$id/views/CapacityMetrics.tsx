import { COOLDOWN_OBSERVABILITY_POLLING_INTERVAL_MS } from "@/components/providerCooldown/defaults";
import { getQueryErrorStatus } from "@/components/providerCooldown/queryError";
import { useGetCapacityUsageQuery, useGetCooldownStatsQuery } from "@/lib/store/apis/pluginsApi";
import type { ModelProvider } from "@/lib/types/config";
import { useTranslation } from "react-i18next";
import { formatMetricInt, METRIC_UNKNOWN, StabilityMetricStrip, type StabilityMetric } from "./StabilityMetricStrip";
import { capacityEntriesFor, capacityMetricSnapshot } from "./stabilityMetrics";

/**
 * The capacity gate's north-star strip.
 *
 * The gate's success is defined negatively — "no 429 was ever produced" — so
 * the strip leads with the only number that proves it did anything: how many
 * requests it stopped BEFORE they were sent. The remaining three describe the
 * live state the number came from (what is over threshold now, how full the
 * budgets are, how many budgets exist at all), each tagged with its scope so
 * "lifetime" and "right now" are never confused.
 *
 * Hidden entirely when the plugin is not loaded (HTTP 400): the gate's editor
 * below still works, but there is nothing to measure, and an empty strip of
 * dashes would imply the gate exists and is idle.
 */
export function CapacityMetrics({ provider }: { provider: ModelProvider }) {
	const { t } = useTranslation("providers");
	const providerName = String(provider.name);

	const stats = useGetCooldownStatsQuery(undefined, { pollingInterval: COOLDOWN_OBSERVABILITY_POLLING_INTERVAL_MS });
	const capacity = useGetCapacityUsageQuery(undefined, { pollingInterval: COOLDOWN_OBSERVABILITY_POLLING_INTERVAL_MS });

	if (getQueryErrorStatus(stats.error) === 400 || getQueryErrorStatus(capacity.error) === 400) return null;

	const entries = capacityEntriesFor(capacity.data?.entries, providerName);
	const snapshot = capacityMetricSnapshot(stats.data?.stats, providerName, entries);

	const metrics: StabilityMetric[] = [
		{
			key: "blocked",
			label: t("stability.metrics.capacity.blocked"),
			value: formatMetricInt(snapshot.blocked),
			scope: t("stability.metrics.capacity.blockedScope"),
			tone: (snapshot.blocked ?? 0) > 0 ? "warning" : "default",
			hint:
				snapshot.blocked === null
					? undefined
					: t("stability.metrics.capacity.blockedHint", {
							tokens: snapshot.tokenBlocked ?? 0,
							requests: snapshot.requestBlocked ?? 0,
							allowed: snapshot.allowed ?? 0,
						}),
		},
		{
			key: "over-threshold",
			label: t("stability.metrics.capacity.overThreshold"),
			value: formatMetricInt(snapshot.overThreshold),
			scope: t("stability.metrics.capacity.overThresholdScope"),
			tone: (snapshot.overThreshold ?? 0) > 0 ? "warning" : "default",
			hint: snapshot.engaged === null ? undefined : t("stability.metrics.capacity.overThresholdHint", { engaged: snapshot.engaged }),
		},
		{
			key: "median",
			label: t("stability.metrics.capacity.median"),
			value: snapshot.medianPercent === null ? METRIC_UNKNOWN : `${snapshot.medianPercent}%`,
			scope:
				snapshot.measuredBudgets === null || snapshot.measuredBudgets === 0
					? t("stability.metrics.capacity.medianScopeEmpty")
					: t("stability.metrics.capacity.medianScope", { count: snapshot.measuredBudgets }),
			hint: t("stability.metrics.capacity.medianHint"),
		},
		{
			key: "budgets",
			label: t("stability.metrics.capacity.budgets"),
			value: formatMetricInt(snapshot.budgets),
			scope: t("stability.metrics.capacity.budgetsScope"),
		},
	];

	return <StabilityMetricStrip testId="providers2-capacity-metrics" title={t("stability.metrics.capacity.title")} metrics={metrics} />;
}