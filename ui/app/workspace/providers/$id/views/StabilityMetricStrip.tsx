import { cn } from "@/lib/utils";

/**
 * One metric in a stability strip.
 *
 * `value` is pre-formatted so the strip cannot re-interpret a number the caller
 * already had to decide how to round. "—" means "not measured yet", never 0 —
 * the distinction is the whole reason this type carries a string.
 */
export interface StabilityMetric {
	/** Stable suffix for the metric's `data-testid` (e.g. "blocked"). */
	key: string;
	label: string;
	value: string;
	/** What the number aggregates over, rendered under it. */
	scope: string;
	/** Colour band. `warning` = something is engaged right now. */
	tone?: "default" | "warning" | "destructive";
	/** Extra context on hover (definition, breakdown, denominator). */
	hint?: string;
}

export interface StabilityMetricStripProps {
	testId: string;
	/** The mechanism's definition of success, stated in one sentence. */
	title: string;
	metrics: StabilityMetric[];
}

/**
 * "Not measured yet" — an em dash, never 0. Loading and a genuine zero are
 * different facts, and printing 0 while the first fetch is in flight makes an
 * operator conclude there was no activity.
 */
export const METRIC_UNKNOWN = "—";

/** Formats a nullable count; null renders as {@link METRIC_UNKNOWN}. */
export function formatMetricInt(value: number | null): string {
	return value === null ? METRIC_UNKNOWN : value.toLocaleString("en-US");
}

/**
 * The per-tab north-star strip.
 *
 * Deliberately NOT shared between the two stability tabs: the capacity gate and
 * the cooldown rules answer different questions, and merging their numbers into
 * one row is exactly what made the old combined page unreadable (two different
 * mechanisms described with one vocabulary). Each tab passes its own metrics;
 * this component only lays them out, so the numbers can never be silently
 * blended.
 */
export function StabilityMetricStrip({ testId, title, metrics }: StabilityMetricStripProps) {
	return (
		<div data-testid={testId} className="rounded-lg border px-4 py-3">
			<p className="text-muted-foreground text-xs">{title}</p>
			<div className="mt-2 flex flex-wrap items-start gap-x-6 gap-y-3">
				{metrics.map((metric) => (
					<div key={metric.key} data-testid={`${testId}-${metric.key}`} title={metric.hint} className="min-w-24">
						<div className="text-muted-foreground text-[11px]">{metric.label}</div>
						<div
							className={cn(
								"font-mono text-base font-semibold tabular-nums",
								metric.tone === "warning" && "text-amber-600 dark:text-amber-500",
								metric.tone === "destructive" && "text-destructive",
							)}
						>
							{metric.value}
						</div>
						<div className="text-muted-foreground text-[10px]">{metric.scope}</div>
					</div>
				))}
			</div>
		</div>
	);
}