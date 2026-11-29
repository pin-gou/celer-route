import { useGetCapacityUsageQuery, useGetCooldownStateQuery } from "@/lib/store/apis/pluginsApi";
import { useGetProviderUsageQuery } from "@/lib/store/apis/providerUsageApi";
import type { ModelProvider } from "@/lib/types/config";
import { ArrowRight } from "lucide-react";
import { useMemo } from "react";
import { useTranslation } from "react-i18next";
import { COOLDOWN_OBSERVABILITY_POLLING_INTERVAL_MS } from "@/components/providerCooldown/defaults";
import {
	COOLDOWN_WINDOW_OPTIONS,
	cooldownWindowLabelKey,
	cooldownWindowMinutes,
	formatUpdatedAt,
	type CooldownWindowKey,
} from "@/components/providerCooldown/cooldownWindow";
import { getQueryErrorStatus } from "@/components/providerCooldown/queryError";
import { Button } from "@/components/ui/button";
import { cn } from "@/lib/utils";

export type StabilityTabId = "capacity" | "cooldown";

interface StabilityStatusBarProps {
	provider: ModelProvider;
	/** The observation window, owned by the surrounding tab via `useCooldownWindow`. */
	window: CooldownWindowKey;
	onWindowChange?: (key: CooldownWindowKey) => void;
	/** Jump to the other half of the mechanism (lifecycle chips / active counters). */
	onNavigateTab?: (tab: StabilityTabId) => void;
}

function formatInt(value: number): string {
	return value.toLocaleString("en-US");
}

/**
 * Loading must never be rendered as 0.
 *
 * "0 requests" and "not fetched yet" are different facts, and printing 0 while
 * the first fetch is in flight makes an operator conclude the window is empty
 * (the strip used to do exactly that). An em dash says "unknown".
 */
const NOT_LOADED = "—";

/**
 * Shared observation header for BOTH stability tabs.
 *
 * The capacity gate and the cooldown rules are two halves of one mechanism, so
 * they are observed the same way: one window, one traffic summary, one live
 * "what is engaged right now" line, and one lifecycle diagram that shows where
 * each half sits in the request's life. Rendering it once, from one component,
 * is what keeps the two tabs from describing the same numbers differently.
 */
export function StabilityStatusBar({ provider, window, onWindowChange, onNavigateTab }: StabilityStatusBarProps) {
	const { t: tp } = useTranslation("providers");
	const { t: tc } = useTranslation("common");
	const windowMinutes = cooldownWindowMinutes(window);
	const providerName = String(provider.name);

	const usage = useGetProviderUsageQuery(
		{ provider: providerName, windowMinutes },
		{ pollingInterval: COOLDOWN_OBSERVABILITY_POLLING_INTERVAL_MS },
	);

	// No logs store means usage (and therefore the error shapes) cannot be
	// computed at all. The forms still work without them, so the observation
	// layer is dropped instead of surfacing an error the operator can do
	// nothing about — the same rule the tab applied before the split.
	const logsUnavailable = getQueryErrorStatus(usage.error) === 503;

	const cooling = useGetCooldownStateQuery(undefined, { pollingInterval: COOLDOWN_OBSERVABILITY_POLLING_INTERVAL_MS });
	const capacity = useGetCapacityUsageQuery(undefined, { pollingInterval: COOLDOWN_OBSERVABILITY_POLLING_INTERVAL_MS });

	const coolingCount = useMemo(
		() => (cooling.data?.state ?? []).filter((entry) => entry.provider === providerName).length,
		[cooling.data, providerName],
	);
	const engagedBudgets = useMemo(
		() => (capacity.data?.entries ?? []).filter((entry) => entry.provider === providerName && entry.retryAfterSeconds > 0).length,
		[capacity.data, providerName],
	);

	const rows = usage.data?.entries;
	const summary = useMemo(() => {
		const totals = (rows ?? []).reduce(
			(acc, entry) => {
				acc.requests += entry.requests ?? 0;
				acc.errors += entry.errors ?? 0;
				acc.tokens += entry.total_tokens ?? 0;
				return acc;
			},
			{ requests: 0, errors: 0, tokens: 0 },
		);
		const windowMinutesUsed = usage.data?.window_minutes ?? windowMinutes;
		return {
			...totals,
			// 0/0 is not "0%": with no traffic an error rate is undefined, and
			// printing 0.0% would suggest the window was actually measured.
			errorRate: totals.requests > 0 ? `${((totals.errors / totals.requests) * 100).toFixed(1)}%` : "—",
			tokensPerMinute: windowMinutesUsed > 0 ? Math.round(totals.tokens / windowMinutesUsed) : 0,
		};
	}, [rows, usage.data?.window_minutes, windowMinutes]);

	const updatedAt = formatUpdatedAt(usage.fulfilledTimeStamp);
	// First load: nothing has been measured yet. Do not print zeros.
	const pending = usage.isLoading && !usage.data;
	const metric = (value: number | string) => (pending ? NOT_LOADED : typeof value === "number" ? formatInt(value) : value);

	if (logsUnavailable) {
		return (
			<div className="space-y-3">
				<ActiveLine
					coolingCount={coolingCount}
					engagedBudgets={engagedBudgets}
					coolingPending={cooling.isLoading && !cooling.data}
					capacityPending={capacity.isLoading && !capacity.data}
					onNavigateTab={onNavigateTab}
				/>
				<LifecycleChips onNavigateTab={onNavigateTab} />
			</div>
		);
	}

	return (
		<div className="space-y-3">
			<div
				data-testid="providers2-cooldown-observability-bar"
				className="flex flex-wrap items-center gap-x-5 gap-y-2 rounded-lg border px-4 py-2.5"
			>
				<div className="flex items-center gap-2">
					<span className="text-muted-foreground text-xs">{tc("cooldownCapability.window.label")}</span>
					<div className="flex items-center gap-1" role="group" aria-label={tc("cooldownCapability.window.label")}>
						{COOLDOWN_WINDOW_OPTIONS.map((option) => (
							<Button
								key={option.key}
								type="button"
								size="sm"
								variant={option.key === window ? "default" : "outline"}
								className="h-7 px-2 text-xs"
								onClick={() => onWindowChange?.(option.key)}
								data-testid={option.testId}
							>
								{tc(cooldownWindowLabelKey(option.key))}
							</Button>
						))}
					</div>
				</div>

				{/* Always rendered: the window is a FILTER, not a layout switch.
				    Swapping windows changes these numbers, never whether the strip
				    is on the page. An empty window reads 0 (and — for the undefined
					0/0 error rate), which says what the old separate empty notice
				    said without removing a whole block from the page. */}
				<div data-testid="providers2-cooldown-summary" className="flex flex-wrap items-center gap-x-4 gap-y-1">
					<SummaryMetric label={tp("fragments.providerUsage.summary.requests")} value={metric(summary.requests)} />
					<SummaryMetric label={tp("fragments.providerUsage.summary.errors")} value={metric(summary.errors)} />
					<SummaryMetric label={tp("fragments.providerUsage.summary.errorRate")} value={summary.errorRate} />
					<SummaryMetric label={tp("fragments.providerUsage.summary.totalTokens")} value={metric(summary.tokens)} />
					<SummaryMetric label={tp("fragments.providerUsage.summary.tokensPerMinute")} value={metric(summary.tokensPerMinute)} />
				</div>

				{updatedAt && !pending && (
					<span data-testid="providers2-cooldown-updated-at" className="text-muted-foreground ml-auto text-xs">
						{tp("fragments.providerUsage.updatedAt", { time: updatedAt })}
					</span>
				)}
			</div>

			<ActiveLine
				coolingCount={coolingCount}
				engagedBudgets={engagedBudgets}
				coolingPending={cooling.isLoading && !cooling.data}
				capacityPending={capacity.isLoading && !capacity.data}
				onNavigateTab={onNavigateTab}
			/>

			<LifecycleChips onNavigateTab={onNavigateTab} />
		</div>
	);
}

/**
 * "What is engaged right now": cooling keys and over-threshold budgets.
 *
 * Both are live counters, so both are clickable — the number is only useful if
 * it takes you to the list that explains it. Either half may be `—` while its
 * first snapshot is in flight.
 */
function ActiveLine({
	coolingCount,
	engagedBudgets,
	coolingPending,
	capacityPending,
	onNavigateTab,
}: {
	coolingCount: number;
	engagedBudgets: number;
	coolingPending: boolean;
	capacityPending: boolean;
	onNavigateTab?: (tab: StabilityTabId) => void;
}) {
	const { t } = useTranslation("providers");

	return (
		<div data-testid="providers2-stability-active" className="flex flex-wrap items-center gap-2 text-xs">
			<ActivePill
				testId="providers2-stability-active-cooling"
				count={coolingPending ? NOT_LOADED : formatInt(coolingCount)}
				label={coolingPending ? t("stability.activeCoolingPending") : t("stability.activeCooling", { count: coolingCount })}
				pending={coolingPending}
				tone={coolingCount > 0 ? "warning" : "idle"}
				onClick={() => onNavigateTab?.("cooldown")}
			/>
			<ActivePill
				testId="providers2-stability-active-capacity"
				count={capacityPending ? NOT_LOADED : formatInt(engagedBudgets)}
				label={capacityPending ? t("stability.activeCapacityPending") : t("stability.activeCapacity", { count: engagedBudgets })}
				pending={capacityPending}
				tone={engagedBudgets > 0 ? "warning" : "idle"}
				onClick={() => onNavigateTab?.("capacity")}
			/>
		</div>
	);
}

/**
 * A live counter chip.
 *
 * The number goes FIRST when it is known ("1 key(s) cooling down"), but when
 * it is not, the unit must not be grafted onto the placeholder: "— key(s)
 * cooling down" reads as nonsense. Unknown renders label-then-dash instead
 * ("cooling down —"), so the placeholder stands alone.
 */
function ActivePill({
	testId,
	count,
	label,
	pending,
	tone,
	onClick,
}: {
	testId: string;
	count: string;
	label: string;
	pending: boolean;
	tone: "idle" | "warning";
	onClick?: () => void;
}) {
	return (
		<Button
			type="button"
			variant="outline"
			size="sm"
			onClick={onClick}
			data-testid={testId}
			className={cn(
				"h-7 gap-1.5 px-2 text-xs",
				tone === "warning" && "border-amber-500/60 text-amber-600 dark:text-amber-500",
				pending && "text-muted-foreground",
			)}
		>
			{pending ? (
				<>
					<span>{label}</span>
					<span className="font-mono font-medium">{count}</span>
				</>
			) : (
				<>
					<span className="font-mono font-medium">{count}</span>
					<span>{label}</span>
				</>
			)}
			<ArrowRight className="h-3 w-3 opacity-60" />
		</Button>
	);
}

/**
 * One-line lifecycle diagram: where each half of the mechanism sits.
 *
 * The whole point of the split is that these are two different moments in a
 * request's life — the gate decides whether the request is SENT, the cooldown
 * rules decide what happens after upstream says 429. The chips are the map.
 */
function LifecycleChips({ onNavigateTab }: { onNavigateTab?: (tab: StabilityTabId) => void }) {
	const { t } = useTranslation("providers");
	return (
		<div
			data-testid="providers2-stability-lifecycle"
			className="text-muted-foreground flex flex-wrap items-center gap-1.5 rounded-lg border border-dashed px-3 py-2 text-xs"
		>
			<span className="bg-muted rounded px-1.5 py-0.5">{t("stability.lifecycle.request")}</span>
			<ArrowRight className="h-3 w-3 shrink-0 opacity-50" aria-hidden />
			<Button
				type="button"
				variant="ghost"
				size="sm"
				className="h-6 px-1.5 text-xs font-medium"
				onClick={() => onNavigateTab?.("capacity")}
				data-testid="providers2-stability-lifecycle-capacity"
				title={t("stability.lifecycle.capacityHint")}
			>
				{t("stability.lifecycle.capacity")}
			</Button>
			<ArrowRight className="h-3 w-3 shrink-0 opacity-50" aria-hidden />
			<span className="bg-muted rounded px-1.5 py-0.5">{t("stability.lifecycle.upstream")}</span>
			<ArrowRight className="h-3 w-3 shrink-0 opacity-50" aria-hidden />
			<Button
				type="button"
				variant="ghost"
				size="sm"
				className="h-6 px-1.5 text-xs font-medium"
				onClick={() => onNavigateTab?.("cooldown")}
				data-testid="providers2-stability-lifecycle-cooldown"
				title={t("stability.lifecycle.cooldownHint")}
			>
				{t("stability.lifecycle.cooldown")}
			</Button>
		</div>
	);
}

function SummaryMetric({ label, value }: { label: string; value: string }) {
	return (
		<span className="text-xs">
			<span className="text-muted-foreground">{label}</span> <span className="font-mono font-medium">{value}</span>
		</span>
	);
}