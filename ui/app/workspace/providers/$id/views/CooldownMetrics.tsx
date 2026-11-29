import { COOLDOWN_OBSERVABILITY_POLLING_INTERVAL_MS } from "@/components/providerCooldown/defaults";
import { getQueryErrorStatus } from "@/components/providerCooldown/queryError";
import { useGetCooldownStateQuery, useGetCooldownStatsQuery } from "@/lib/store/apis/pluginsApi";
import type { ModelProvider } from "@/lib/types/config";
import { useMemo } from "react";
import { useTranslation } from "react-i18next";
import { formatMetricInt, StabilityMetricStrip, type StabilityMetric } from "./StabilityMetricStrip";
import { cooldownMetricSnapshot } from "./stabilityMetrics";

/**
 * The cooldown rules' north-star strip.
 *
 * The rules' success is "a key that got a 429 comes back", so the strip is
 * about rule activity and its effect on the key pool: how many rules matched,
 * how many keys the filter vetoed because of them, how many keys are cooling
 * down right now, and — only when the data supports it — how many marked keys
 * have completed a request since their last mark.
 *
 * Deliberately not merged with the capacity tab's strip: those numbers answer
 * "did we prevent a 429", these answer "did we recover from one".
 *
 * Hidden entirely when the plugin is not loaded (HTTP 400).
 */
export function CooldownMetrics({ provider }: { provider: ModelProvider }) {
	const { t } = useTranslation("providers");
	const providerName = String(provider.name);

	const stats = useGetCooldownStatsQuery(undefined, { pollingInterval: COOLDOWN_OBSERVABILITY_POLLING_INTERVAL_MS });
	const state = useGetCooldownStateQuery(undefined, { pollingInterval: COOLDOWN_OBSERVABILITY_POLLING_INTERVAL_MS });

	const coolingEntries = useMemo(
		() => (state.data ? (state.data.state ?? []).filter((entry) => entry.provider === providerName) : undefined),
		[state.data, providerName],
	);

	if (getQueryErrorStatus(stats.error) === 400 || getQueryErrorStatus(state.error) === 400) return null;

	const snapshot = cooldownMetricSnapshot(stats.data?.stats, providerName, coolingEntries);

	const metrics: StabilityMetric[] = [
		{
			key: "hits",
			label: t("stability.metrics.cooldown.hits"),
			value: formatMetricInt(snapshot.hits),
			scope: t("stability.metrics.cooldown.hitsScope"),
			tone: (snapshot.hits ?? 0) > 0 ? "warning" : "default",
		},
		{
			key: "suppressed",
			label: t("stability.metrics.cooldown.suppressed"),
			value: formatMetricInt(snapshot.suppressed),
			scope: t("stability.metrics.cooldown.suppressedScope"),
		},
		{
			key: "cooling",
			label: t("stability.metrics.cooldown.cooling"),
			value: formatMetricInt(snapshot.cooling),
			scope: t("stability.metrics.cooldown.coolingScope"),
			tone: (snapshot.cooling ?? 0) > 0 ? "warning" : "default",
		},
	];

	// Recovery is only shown when at least one key has been marked: without a
	// denominator, a percentage would be invented. See recoverySnapshot for
	// what the number actually means.
	if (snapshot.recovery) {
		metrics.push({
			key: "recovery",
			label: t("stability.metrics.cooldown.recovery"),
			value: `${snapshot.recovery.percent}%`,
			scope: t("stability.metrics.cooldown.recoveryScope", {
				recovered: snapshot.recovery.recovered,
				marked: snapshot.recovery.marked,
			}),
			hint: t("stability.metrics.cooldown.recoveryHint"),
		});
	}

	return <StabilityMetricStrip testId="providers2-cooldown-metrics" title={t("stability.metrics.cooldown.title")} metrics={metrics} />;
}