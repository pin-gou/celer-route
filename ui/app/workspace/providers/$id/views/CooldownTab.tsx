import { CooldownPolicyFormFragment } from "@/app/workspace/providers/fragments/cooldownPolicyFormFragment";
import { COOLDOWN_OBSERVABILITY_POLLING_INTERVAL_MS } from "@/components/providerCooldown/defaults";
import { useCooldownWindow } from "@/components/providerCooldown/useCooldownWindow";
import { getQueryErrorStatus } from "@/components/providerCooldown/queryError";
import { useGetCooldownStateQuery } from "@/lib/store/apis/pluginsApi";
import type { ModelProvider } from "@/lib/types/config";
import type { CooldownStateEntry } from "@/lib/types/plugins";
import { useMemo } from "react";
import { useTranslation } from "react-i18next";
import { CooldownMetrics } from "./CooldownMetrics";
import { StabilityStatusBar, type StabilityTabId } from "./StabilityStatusBar";

interface CooldownTabProps {
	provider: ModelProvider;
	onNavigateTab?: (tab: StabilityTabId) => void;
}

/**
 * 冷却策略 tab — the AFTER-the-fact half of self-healing.
 *
 * Vertical structure, same as the capacity tab:
 *   ⓪ north star — how often the rules fired and what that did to the pool;
 *   ① now      — which keys are cooling down right now (the state this tab
 *                produces, not a lifetime counter);
 *   ② evidence — the error shapes that a rule can be written from;
 *   ③ config   — rate_limit / quota / escalation.
 *
 * The evidence block lives INSIDE the form fragment because clicking "apply"
 * writes into that form; keeping it there is what makes the flow "read an
 * error, write the rule" without leaving the zone.
 */
export function CooldownTab({ provider, onNavigateTab }: CooldownTabProps) {
	const [window, setWindow] = useCooldownWindow();

	return (
		<div className="space-y-4">
			{/* ⓪ This tab's own north star: rules matched, keys vetoed, keys
			    cooling down, and key-level recovery when it can be computed. */}
			<CooldownMetrics provider={provider} />

			<StabilityStatusBar provider={provider} window={window} onWindowChange={setWindow} onNavigateTab={onNavigateTab} />

			{/* ① Now: the cooldown state, i.e. the direct output of this tab's
			    configuration. An empty list is a healthy result, so it says so
			    instead of rendering an empty box. */}
			<CoolingList provider={provider} />

			{/* ② + ③: evidence directly above the rules it feeds, inside the
			    shared card. */}
			<div data-testid="providers2-cooldown-policy-card" className="rounded-lg border">
				<CooldownPolicyFormFragment provider={provider} window={window} />
			</div>
		</div>
	);
}

/**
 * Which keys are cooling down right now.
 *
 * The remaining time arrives as a Go `time.Duration` (nanoseconds) and is
 * rendered in whole seconds, rounded DOWN: "0s" is the honest label for an
 * entry that is about to be released, while rounding up would claim a second
 * of protection that no longer exists.
 */
function CoolingList({ provider }: { provider: ModelProvider }) {
	const { t } = useTranslation("providers");
	const providerName = String(provider.name);
	const { data, isLoading, error } = useGetCooldownStateQuery(undefined, {
		pollingInterval: COOLDOWN_OBSERVABILITY_POLLING_INTERVAL_MS,
	});
	const entries = useMemo(
		() =>
			(data?.state ?? [])
				.filter((entry) => entry.provider === providerName)
				// Longest remaining first: the rows that need attention are at the top.
				.sort((a, b) => remainingSeconds(b) - remainingSeconds(a)),
		[data, providerName],
	);

	// 400 means the provider-cooldown plugin isn't loaded; the rules editor is
	// still meaningful, but there is no state to observe.
	if (getQueryErrorStatus(error) === 400) return null;

	return (
		<div data-testid="providers2-cooling-list" className="rounded-lg border p-4">
			<div className="mb-2 flex flex-wrap items-center justify-between gap-2">
				<h3 className="text-sm font-medium">{t("stability.coolingTitle")}</h3>
				{data && (
					<span className="text-muted-foreground text-xs" data-testid="providers2-cooling-count">
						{t("stability.coolingCount", { count: entries.length })}
					</span>
				)}
			</div>

			{isLoading && !data && <p className="text-muted-foreground py-3 text-center text-xs">{t("stability.coolingLoading")}</p>}

			{!isLoading && error && <p className="text-destructive py-3 text-center text-xs">{t("stability.coolingError")}</p>}

			{!isLoading && !error && entries.length === 0 && (
				<p data-testid="providers2-cooling-empty" className="text-muted-foreground py-3 text-center text-xs">
					{t("stability.coolingEmpty")}
				</p>
			)}

			{entries.length > 0 && (
				<ul className="space-y-1">
					{entries.map((entry) => {
						const rowId = `${entry.keyId || "no-key"}|${entry.model || "all"}`;
						const seconds = remainingSeconds(entry);
						return (
							<li
								key={rowId}
								data-testid={`providers2-cooling-row-${rowId}`}
								className="bg-muted/30 flex flex-wrap items-center justify-between gap-2 rounded border px-2 py-1.5 text-xs"
							>
								<span className="flex min-w-0 flex-wrap items-center gap-1.5 font-mono">
									<span className="break-all">{entry.keyName || entry.keyId || t("stability.coolingNoKey")}</span>
									<span className="text-muted-foreground">{entry.model || t("stability.coolingAllModels")}</span>
								</span>
								<span className="flex shrink-0 items-center gap-2">
									{entry.reason === "rate_limit" || entry.reason === "quota" ? (
										<span className="text-muted-foreground rounded border px-1 text-[10px]">
											{t(`fragments.cooldownPolicy.${entry.reason}.label`)}
										</span>
									) : null}
									<span className="font-mono text-amber-600 dark:text-amber-500" data-testid={`providers2-cooling-remaining-${rowId}`}>
										{t("stability.coolingRemaining", { seconds })}
									</span>
								</span>
							</li>
						);
					})}
				</ul>
			)}
		</div>
	);
}

/**
 * Remaining seconds on a cooldown entry.
 *
 * `remaining` is the authoritative value (nanoseconds, server-computed). Older
 * servers do not emit it, so `expireAt` is the fallback; an unparseable date
 * degrades to 0 rather than NaN.
 */
function remainingSeconds(entry: CooldownStateEntry): number {
	if (typeof entry.remaining === "number" && Number.isFinite(entry.remaining)) {
		return Math.max(0, Math.floor(entry.remaining / 1_000_000_000));
	}
	const expiresAt = Date.parse(entry.expireAt);
	if (Number.isNaN(expiresAt)) return 0;
	return Math.max(0, Math.floor((expiresAt - Date.now()) / 1000));
}