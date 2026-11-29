import React from "react";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip";
import {
	COOLDOWN_WINDOW_OPTIONS,
	DEFAULT_COOLDOWN_WINDOW,
	cooldownWindowLabelKey,
	formatUpdatedAt,
	type CooldownWindowKey,
} from "@/components/providerCooldown/cooldownWindow";
import { useGetErrorPatternsQuery, type ErrorPattern } from "@/lib/store/apis/errorPatternsApi";
import { formatRelativeDistanceToNow, getDateLocale } from "@/lib/utils/date";
import { ExternalLink } from "lucide-react";
import { useTranslation } from "react-i18next";
import { isCooldownCandidate } from "./matchCoverage";

interface ErrorSampleBrowserProps {
	provider: string;
	onApply: (pattern: ErrorPattern) => void;
	/**
	 * Controlled window. When the tab owns the window it passes it down and
	 * this component renders no selector of its own — two independent window
	 * pickers on the same page could show two error lists computed over
	 * different windows, which reads as contradictory data.
	 */
	window?: CooldownWindowKey;
	/**
	 * Reports whether a shape is already handled by a stored rule. Returning a
	 * description (e.g. "rate_limit #2") turns the row's apply button into an
	 * inert "already covered" badge; returning nothing keeps it applicable.
	 *
	 * Optional on purpose: the provider config sheet embeds this browser with
	 * no policy form around it, so it has nothing to compare against and must
	 * keep offering every apply button.
	 */
	isApplied?: (rank: number, pattern: ErrorPattern) => string | undefined;
}

/**
 * The provider's current error shapes, each one click away from becoming a
 * cooldown match.
 */
export function ErrorSampleBrowser({ provider, onApply, window, isApplied }: ErrorSampleBrowserProps) {
	const { t } = useTranslation("providers");
	const { t: tc } = useTranslation("common");
	const { i18n } = useTranslation();
	// Uncontrolled fallback for the contexts that embed this browser without
	// a tab around it (the provider config sheet).
	const [localWindow, setLocalWindow] = React.useState<CooldownWindowKey>(DEFAULT_COOLDOWN_WINDOW);
	const isControlled = window !== undefined;
	const activeWindow = window ?? localWindow;

	const { data, isLoading, error, fulfilledTimeStamp } = useGetErrorPatternsQuery({
		provider,
		window: activeWindow,
		limit: 20,
	});

	const patterns = data?.patterns ?? [];
	const totalErrors = data?.total_errors ?? 0;
	const updatedAt = formatUpdatedAt(fulfilledTimeStamp);

	return (
		<div className="flex flex-col gap-3">
			{/* Provider label + window selector (only when uncontrolled) */}
			<div className="flex items-center gap-2">
				<div className="flex-1 truncate font-mono text-xs font-medium">{provider}</div>
				{isControlled ? (
					<span className="text-muted-foreground shrink-0 text-xs">{tc(cooldownWindowLabelKey(activeWindow))}</span>
				) : (
					<Select value={activeWindow} onValueChange={(value) => setLocalWindow(value as CooldownWindowKey)}>
						<SelectTrigger className="h-7 w-36 text-xs" data-testid="error-sample-browser-window-trigger">
							<SelectValue />
						</SelectTrigger>
						<SelectContent>
							{COOLDOWN_WINDOW_OPTIONS.map((option) => (
								<SelectItem key={option.key} value={option.key}>
									{tc(cooldownWindowLabelKey(option.key))}
								</SelectItem>
							))}
						</SelectContent>
					</Select>
				)}
			</div>

			{isLoading && <p className="text-muted-foreground py-4 text-center text-xs">{t("fragments.cooldownPolicy.errorSample.loading")}</p>}

			{error && <p className="text-destructive py-4 text-center text-xs">{t("fragments.cooldownPolicy.errorSample.error")}</p>}

			{!isLoading && !error && patterns.length === 0 && (
				<div className="py-4 text-center">
					<p className="text-muted-foreground text-xs">{t("fragments.cooldownPolicy.errorSample.noErrors")}</p>
					{/* The hint only makes sense while a wider window is still
					    available — on the 24h window it would be a lie. */}
					{activeWindow !== "24h" && (
						<p className="text-muted-foreground mt-1 text-xs">{t("fragments.cooldownPolicy.errorSample.tryChangingWindow")}</p>
					)}
				</div>
			)}

			{!isLoading && !error && patterns.length > 0 && (
				<div className="space-y-2">
					<div className="flex flex-wrap items-center justify-between gap-2">
						<p className="text-muted-foreground text-xs">{t("fragments.cooldownPolicy.errorSample.totalErrors", { count: totalErrors })}</p>
						{updatedAt && (
							<span data-testid="error-sample-updated-at" className="text-muted-foreground text-xs">
								{t("fragments.cooldownPolicy.errorSample.updatedAt", { time: updatedAt })}
							</span>
						)}
					</div>
					<div className="max-h-80 space-y-1 overflow-y-auto">
						{patterns.map((p) => (
							<div
								key={p.rank}
								data-testid={`error-sample-row-${p.rank}`}
								className="bg-muted/30 flex items-center justify-between rounded border p-2"
							>
								<div className="min-w-0 flex-1">
									<div className="flex items-center gap-1 text-xs">
										<span className="font-semibold">#{p.rank}</span>
										<span className="text-muted-foreground">{p.count}×</span>
										{p.status_code !== undefined && (
											<span className="text-muted-foreground font-mono">
												{p.status_code >= 100 && p.status_code <= 599 ? p.status_code : "—"}
											</span>
										)}
										{/* Echo of the automatic dimension decision, computed server-side
										    from these same fields. Only a positive determination is
										    shown: on a non-429 bucket "unknown" is noise, and the
										    match editor explains what auto would do where it matters. */}
										{p.limiter_dimension === "rpm" || p.limiter_dimension === "tpm" ? (
											<span
												className="text-muted-foreground shrink-0 rounded border px-1 text-[10px]"
												data-testid={`error-sample-dimension-${p.rank}`}
											>
												{t(`fragments.cooldownPolicy.matchField.dimensionValue_${p.limiter_dimension}`)}
											</span>
										) : null}
									</div>
									<div className="text-muted-foreground truncate font-mono text-xs">
										{p.error_type && <span>{p.error_type} </span>}
										{p.error_code && <span className="text-muted-foreground/70">{p.error_code} </span>}
										{p.sample_message && (
											<span className="text-muted-foreground/50 truncate">
												"{p.sample_message.slice(0, 80)}
												{p.sample_message.length > 80 ? "…" : ""}"
											</span>
										)}
									</div>
									{/* Recency is the difference between "a shape we still
									    hit" and "a shape we hit once two days ago". The
									    API always reported `last_seen`; the row simply
									    never showed it. */}
									<div className="text-muted-foreground/70 mt-0.5 flex flex-wrap items-center gap-2 text-[10px]">
										<span data-testid={`error-sample-last-seen-${p.rank}`}>
											{t("fragments.cooldownPolicy.errorSample.lastSeen", {
												time: formatRelativeDistanceToNow(p.last_seen, getDateLocale(i18n.language)) ?? "",
											})}
										</span>
										<LogDrilldownLink rank={p.rank} provider={provider} requestId={p.example_request_id} />
									</div>
								</div>
								<ErrorSampleAction pattern={p} coveredDetail={isApplied?.(p.rank, p)} onApply={onApply} />
							</div>
						))}
					</div>
				</div>
			)}
		</div>
	);
}

/**
 * Jump from an error shape to the logs that produced it.
 *
 * The endpoint resolves `example_request_id` to a real log row, so the row's
 * own id is the most precise target: the standalone log detail page
 * (`/workspace/logs/{id}`) opens the exact request. When the server sends no
 * example id (older log stores, or a bucket whose latest row was pruned), fall
 * back to the log list filtered to this provider — still useful, just one
 * click removed from the evidence.
 *
 * The tooltip always carries the request id: rotating logs can make the deep
 * link dead, and the id is what an operator pastes into a support ticket.
 */
function LogDrilldownLink({ rank, provider, requestId }: { rank: number; provider: string; requestId?: string }) {
	const { t } = useTranslation("providers");
	const href = requestId ? `/workspace/logs/${encodeURIComponent(requestId)}` : `/workspace/logs?providers=${encodeURIComponent(provider)}`;
	const label = t("fragments.cooldownPolicy.errorSample.viewLogs");
	return (
		<Tooltip>
			<TooltipTrigger asChild>
				<a
					href={href}
					target="_blank"
					rel="noopener noreferrer"
					data-testid={`error-sample-view-logs-${rank}`}
					className="text-primary inline-flex items-center gap-0.5 hover:underline"
					title={
						requestId
							? t("fragments.cooldownPolicy.errorSample.viewLogsHint", { requestId })
							: t("fragments.cooldownPolicy.errorSample.viewLogsFilteredHint")
					}
				>
					{label}
					<ExternalLink className="h-2.5 w-2.5" aria-hidden />
				</a>
			</TooltipTrigger>
			<TooltipContent side="left" className="max-w-xs text-xs">
				{requestId
					? t("fragments.cooldownPolicy.errorSample.viewLogsHint", { requestId })
					: t("fragments.cooldownPolicy.errorSample.viewLogsFilteredHint")}
			</TooltipContent>
		</Tooltip>
	);
}

/**
 * The per-row action: apply, or an inert badge when applying would be a lie.
 *
 * Two shapes are not actionable:
 *
 *  - a shape already covered by a stored rule match — clicking "apply" used to
 *    insert an exact duplicate match and report success (dedupe is re-checked
 *    at write time too);
 *  - a client error (4xx other than 429) — cooling a key down does not fix a
 *    malformed request, and it would take a healthy credential out of rotation.
 */
function ErrorSampleAction({
	pattern,
	coveredDetail,
	onApply,
}: {
	pattern: ErrorPattern;
	coveredDetail: string | undefined;
	onApply: (pattern: ErrorPattern) => void;
}) {
	const { t } = useTranslation("providers");
	const rank = pattern.rank;

	if (coveredDetail !== undefined) {
		const hint = t("fragments.cooldownPolicy.errorSample.coveredHint", { detail: coveredDetail });
		return (
			<Tooltip>
				<TooltipTrigger asChild>
					<Badge
						variant="secondary"
						className="text-muted-foreground ml-2 shrink-0 cursor-help"
						data-testid={`error-sample-covered-${rank}`}
						title={hint}
					>
						{t("fragments.cooldownPolicy.errorSample.covered")}
					</Badge>
				</TooltipTrigger>
				<TooltipContent side="left" className="max-w-xs text-xs">
					{hint}
				</TooltipContent>
			</Tooltip>
		);
	}

	if (!isCooldownCandidate(pattern)) {
		const hint = t("fragments.cooldownPolicy.errorSample.notApplicableHint");
		return (
			<Tooltip>
				<TooltipTrigger asChild>
					<Badge
						variant="outline"
						className="text-muted-foreground/70 ml-2 shrink-0 cursor-not-allowed"
						data-testid={`error-sample-not-applicable-${rank}`}
						title={hint}
					>
						{t("fragments.cooldownPolicy.errorSample.notApplicable")}
					</Badge>
				</TooltipTrigger>
				<TooltipContent side="left" className="max-w-xs text-xs">
					{hint}
				</TooltipContent>
			</Tooltip>
		);
	}

	return (
		<Button
			type="button"
			variant="outline"
			size="sm"
			className="ml-2 shrink-0"
			onClick={() => onApply(pattern)}
			data-testid={`error-sample-apply-${rank}`}
		>
			{t("fragments.cooldownPolicy.errorSample.apply")}
		</Button>
	);
}