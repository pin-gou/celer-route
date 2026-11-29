import { useMemo, useState } from "react";
import { COOLDOWN_OBSERVABILITY_POLLING_INTERVAL_MS, DEFAULT_CAPACITY_HEADROOM } from "@/components/providerCooldown/defaults";
import { formatUpdatedAt } from "@/components/providerCooldown/cooldownWindow";
import { getQueryErrorStatus } from "@/components/providerCooldown/queryError";
import { Badge } from "@/components/ui/badge";
import { Progress } from "@/components/ui/progress";
import { Switch } from "@/components/ui/switch";
import { useGetCapacityUsageQuery } from "@/lib/store/apis/pluginsApi";
import type { ModelProvider } from "@/lib/types/config";
import { useTranslation } from "react-i18next";
import {
	buildCapacityRow,
	capacityTone,
	filterOverThreshold,
	groupCapacityRows,
	sortCapacityRows,
	summarizeCapacity,
	usedPercent,
	type CapacityMatrixGroup,
	type CapacityMatrixRow,
} from "./capacityMatrix";

interface CooldownCapacityCardProps {
	provider: ModelProvider;
}

function formatInt(value: number): string {
	return value.toLocaleString("en-US");
}

type CapacityToneClass = "default" | "warning" | "destructive";

const TONE_INDICATOR_CLASS: Record<CapacityToneClass, string | undefined> = {
	default: undefined,
	warning: "bg-amber-500",
	destructive: "bg-destructive",
};

const TONE_TEXT_CLASS: Record<CapacityToneClass, string> = {
	default: "",
	warning: "text-amber-600 dark:text-amber-500",
	destructive: "text-destructive",
};

const COLUMN_COUNT = 7;

/**
 * The column widths, in the order they are rendered.
 *
 * Explicit widths (not content-derived) so the columns line up from row to row
 * and the table can be read down a column. `usage` is the flexible one: it
 * holds the two meters and takes whatever is left, with a floor wide enough
 * for `307,226 / 270,000 · 114%` on one line. Below the sum of the floors the
 * wrapper scrolls horizontally — narrow columns would otherwise hyphenate a
 * key name into `oli` / `ve` and a model into `deepseek-fla` / `sh`.
 */
const COLUMNS: { key: string; className: string }[] = [
	{ key: "key", className: "w-[8rem]" },
	{ key: "model", className: "w-[11rem]" },
	{ key: "usage", className: "min-w-[15rem]" },
	{ key: "percent", className: "w-[5.5rem]" },
	{ key: "status", className: "w-[8.5rem]" },
	{ key: "limitSource", className: "w-[10rem]" },
	{ key: "remaining", className: "w-[7rem]" },
];

/**
 * One dimension of a budget (tokens or requests) with its own bar.
 *
 * The bar is clamped (a bar cannot be longer than its track); the text above
 * it is not. When there is no limit the real usage is still shown — rendering
 * "—" threw away the only measurement the row had.
 *
 * Label left, numbers right on one non-wrapping line, bar underneath at full
 * cell width. The label has a fixed width so it cannot be squeezed one letter
 * per line when the column is tight (CJK labels break per character).
 */
function CapacityMeter({
	label,
	used,
	threshold,
	headroom,
	testId,
}: {
	label: string;
	used: number;
	threshold: number;
	headroom: number;
	testId: string;
}) {
	const { t } = useTranslation("common");
	const percent = usedPercent(used, threshold);
	const barWidth = percent === null ? null : Math.min(100, Math.max(0, percent));
	const tone = capacityTone(percent, headroom);
	return (
		<div data-testid={testId} className="space-y-0.5">
			<div data-testid={`${testId}-row`} className="flex items-baseline justify-between gap-3 whitespace-nowrap">
				<span className="text-muted-foreground w-8 shrink-0 text-xs">{label}</span>
				<span className="text-right font-mono tabular-nums" data-testid={`${testId}-value`}>
					{percent === null
						? `${formatInt(used)} / ${t("cooldownCapability.capacityUsage.noLimit")}`
						: `${formatInt(used)} / ${formatInt(threshold)} · ${percent}%`}
				</span>
			</div>
			{barWidth !== null && (
				<Progress
					value={barWidth}
					aria-label={label}
					className="h-1 w-full"
					indicatorClassName={TONE_INDICATOR_CLASS[tone]}
					data-testid={`${testId}-bar`}
				/>
			)}
		</div>
	);
}

/**
 * The live capacity-usage ("water level") matrix for one provider.
 *
 * The endpoint reports the accounting for every provider, so the rows are
 * filtered to the provider being viewed. 400 means the provider-cooldown
 * plugin isn't loaded — the whole card is hidden then, since there is nothing
 * the operator can do about it from a provider page.
 *
 * A key-scoped gate produces one row per (credential, model), which on a
 * provider with several keys multiplies into a long list. The list is
 * therefore rendered as a TABLE sorted by how close each budget is to its
 * threshold: the budget that is about to block is the first row, and the
 * percentages are comparable down the column instead of scattered across
 * blocks.
 */
export function CooldownCapacityCard({ provider }: CooldownCapacityCardProps) {
	const { t } = useTranslation("common");
	const { data, error, isLoading, fulfilledTimeStamp } = useGetCapacityUsageQuery(undefined, {
		pollingInterval: COOLDOWN_OBSERVABILITY_POLLING_INTERVAL_MS,
	});

	// Two view switches, both local to the card: "only the budgets that are
	// over their threshold" (the incident view) and "group by credential vs.
	// one flat list" (the audit view). They are display state, not policy, so
	// they do not belong in the URL.
	const [onlyOverThreshold, setOnlyOverThreshold] = useState(false);
	const [groupByKey, setGroupByKey] = useState(true);

	const entries = useMemo(() => (data?.entries ?? []).filter((entry) => entry.provider === provider.name), [data, provider.name]);

	const allRows = useMemo(() => sortCapacityRows(entries.map(buildCapacityRow)), [entries]);
	const rows = useMemo(() => (onlyOverThreshold ? filterOverThreshold(allRows) : allRows), [allRows, onlyOverThreshold]);
	const groups = useMemo(() => groupCapacityRows(rows), [rows]);
	const summary = useMemo(() => summarizeCapacity(allRows), [allRows]);

	if (getQueryErrorStatus(error) === 400) return null;

	// An explicit `{ enabled: false }` on the provider means the gate will never
	// engage, no matter what the plugin default is.
	const gateExplicitlyDisabled = provider.cooldown_policy?.capacity?.enabled === false;
	const updatedAt = formatUpdatedAt(fulfilledTimeStamp);

	return (
		<div data-testid="providers2-capacity-usage-card" className="rounded-lg border p-4">
			<div className="mb-3 flex flex-wrap items-start justify-between gap-2">
				<div className="min-w-0">
					<h3 className="text-sm font-medium">{t("cooldownCapability.capacityUsage.title")}</h3>
					<p className="text-muted-foreground mt-1 text-xs">{t("cooldownCapability.capacityUsage.description")}</p>
				</div>
				{updatedAt && (
					<span data-testid="providers2-capacity-updated-at" className="text-muted-foreground shrink-0 text-xs">
						{t("cooldownCapability.capacityUsage.updatedAt", { time: updatedAt })}
					</span>
				)}
			</div>

			{isLoading && (
				<p data-testid="providers2-capacity-loading" className="text-muted-foreground py-4 text-center text-xs">
					{t("cooldownCapability.capacityUsage.loading")}
				</p>
			)}

			{!isLoading && error && (
				<p data-testid="providers2-capacity-error" className="text-destructive py-4 text-center text-xs">
					{t("cooldownCapability.capacityUsage.error")}
				</p>
			)}

			{!isLoading && !error && (gateExplicitlyDisabled || entries.length === 0) && (
				<p data-testid="providers2-capacity-empty" className="text-muted-foreground py-4 text-center text-xs">
					{gateExplicitlyDisabled ? t("cooldownCapability.capacityUsage.emptyDisabled") : t("cooldownCapability.capacityUsage.empty")}
				</p>
			)}

			{!isLoading && !error && !gateExplicitlyDisabled && entries.length > 0 && (
				<div className="space-y-3">
					<div className="flex flex-wrap items-center justify-between gap-2">
						<p className="text-muted-foreground text-xs" data-testid="providers2-capacity-summary">
							{[
								t("cooldownCapability.capacityUsage.summary", {
									count: summary.total,
									engaged: summary.engaged,
									unlimited: summary.unlimited,
								}),
								// Honest about configuration, not just about traffic: a
								// gate whose budgets have no limit cannot prevent anything.
								summary.unlimited > 0 ? t("cooldownCapability.capacityUsage.summaryUnlimited", { count: summary.unlimited }) : null,
							]
								.filter(Boolean)
								.join(" · ")}
						</p>
						<div className="flex flex-wrap items-center gap-4">
							<label className="text-muted-foreground flex items-center gap-1.5 text-xs">
								<Switch checked={onlyOverThreshold} onCheckedChange={setOnlyOverThreshold} data-testid="providers2-capacity-filter-above" />
								{t("cooldownCapability.capacityUsage.filterAboveOnly")}
							</label>
							<label className="text-muted-foreground flex items-center gap-1.5 text-xs">
								<Switch checked={groupByKey} onCheckedChange={setGroupByKey} data-testid="providers2-capacity-group-toggle" />
								{t("cooldownCapability.capacityUsage.groupByKey")}
							</label>
						</div>
					</div>

					{rows.length === 0 ? (
						<p data-testid="providers2-capacity-filter-empty" className="text-muted-foreground py-4 text-center text-xs">
							{t("cooldownCapability.capacityUsage.filterAboveEmpty")}
						</p>
					) : (
						<div className="overflow-x-auto">
							<table data-testid="providers2-capacity-table" className="w-full table-fixed border-collapse text-xs">
								<colgroup>
									{COLUMNS.map((column) => (
										<col key={column.key} className={column.className} />
									))}
								</colgroup>
								<thead>
									<tr className="text-muted-foreground border-b text-left">
										{COLUMNS.map((column) => (
											<th
												key={column.key}
												className={`px-2 py-1.5 font-medium whitespace-nowrap ${column.key === "percent" || column.key === "remaining" ? "text-right" : ""}`}
											>
												{t(`cooldownCapability.capacityUsage.column.${column.key}`)}
											</th>
										))}
									</tr>
								</thead>
								<tbody>
									{groupByKey
										? groups.map((group) => <CapacityGroupRows key={group.keyId || "no-key"} group={group} />)
										: rows.map((row) => <CapacityRow key={row.rowId} row={row} />)}
								</tbody>
							</table>
						</div>
					)}

					{/* The three limit-source badges were never explained, so a
					    reader could not tell which layer a threshold came from. */}
					<p data-testid="providers2-capacity-legend" className="text-muted-foreground text-xs">
						{t("cooldownCapability.capacityUsage.legend")}
					</p>
				</div>
			)}
		</div>
	);
}

/**
 * One credential's rows, introduced by a group header.
 *
 * The header keeps the credential visible while scrolling its models, which
 * is the thing that used to be ambiguous in the block layout (the same model
 * appearing under several credentials). A provider-wide budget has no
 * credential, so it gets no header — a lone "no credential" banner above a
 * single row is noise.
 */
function CapacityGroupRows({ group }: { group: CapacityMatrixGroup }) {
	const { t } = useTranslation("common");
	return (
		<>
			{group.keyId && (
				<tr data-testid={`providers2-capacity-group-${group.keyId}`} className="bg-muted/40">
					<td colSpan={COLUMN_COUNT} className="px-2 py-1 font-mono whitespace-nowrap">
						{t("cooldownCapability.capacityUsage.groupKey", { name: group.keyName || group.keyId })}
					</td>
				</tr>
			)}
			{group.rows.map((row) => (
				<CapacityRow key={row.rowId} row={row} />
			))}
		</>
	);
}

/**
 * One budget row.
 *
 * `scope: "key"` reports one row per credential for the same model, so the
 * model alone is not a unique identity (and would collide as a React key).
 */
function CapacityRow({ row }: { row: CapacityMatrixRow }) {
	const { t } = useTranslation("common");
	const { entry, rowId } = row;
	const headroom = entry.headroom ?? DEFAULT_CAPACITY_HEADROOM;
	const tone = capacityTone(row.percent, headroom);
	return (
		<tr data-testid={`providers2-capacity-row-${rowId}`} className="border-b last:border-0">
			<td className="px-2 py-1.5 align-top whitespace-nowrap">
				<span data-testid={`providers2-capacity-key-${rowId}`} className="block truncate font-mono" title={row.keyLabel || undefined}>
					{row.keyLabel || "—"}
				</span>
			</td>
			<td className="px-2 py-1.5 align-top">
				<span
					className="block font-mono whitespace-nowrap"
					title={row.modelLabel || undefined}
					data-testid={`providers2-capacity-model-${rowId}`}
				>
					{row.modelLabel || t("cooldownCapability.capacityUsage.allModels")}
				</span>
				{/* The window is a separate sub-label: inline, it read as part of
				    the model name ("deepseek-flash 窗口 40 秒"). */}
				<span className="text-muted-foreground block text-[10px] whitespace-nowrap">
					{t("cooldownCapability.capacityUsage.window", { seconds: entry.windowSeconds })}
				</span>
			</td>
			<td className="space-y-1 px-2 py-1.5 align-top">
				<CapacityMeter
					label={t("cooldownCapability.capacityUsage.tokens")}
					used={entry.usedTokens}
					threshold={entry.thresholdTokens}
					headroom={headroom}
					testId={`providers2-capacity-tokens-${rowId}`}
				/>
				<CapacityMeter
					label={t("cooldownCapability.capacityUsage.requests")}
					used={entry.usedRequests}
					threshold={entry.thresholdRequests}
					headroom={headroom}
					testId={`providers2-capacity-requests-${rowId}`}
				/>
			</td>
			<td className="px-2 py-1.5 text-right align-top whitespace-nowrap">
				<span
					className={`font-mono font-medium tabular-nums ${TONE_TEXT_CLASS[tone]}`}
					data-testid={`providers2-capacity-percent-${rowId}`}
				>
					{row.percent === null ? "—" : `${row.percent}%`}
				</span>
				{row.dimension && row.tokenPercent !== null && row.requestPercent !== null && (
					<span className="text-muted-foreground ml-1 text-[10px]">
						{t(
							row.dimension === "tokens"
								? "cooldownCapability.capacityUsage.dimensionTokens"
								: "cooldownCapability.capacityUsage.dimensionRequests",
						)}
					</span>
				)}
			</td>
			<td className="px-2 py-1.5 align-top">
				{row.engaged ? (
					<span className="text-amber-600 dark:text-amber-500" data-testid={`providers2-capacity-status-${rowId}`}>
						{/* Two lines: the retry hint inline made the status text wider
						    than any reasonable column. */}
						<span className="block whitespace-nowrap">{t("cooldownCapability.capacityUsage.statusEngaged")}</span>
						<span className="block text-[10px] whitespace-nowrap" data-testid={`providers2-capacity-retry-${rowId}`}>
							{t("cooldownCapability.capacityUsage.retryAfter", { seconds: entry.retryAfterSeconds })}
						</span>
					</span>
				) : (
					<span className="text-muted-foreground whitespace-nowrap" data-testid={`providers2-capacity-status-${rowId}`}>
						{t("cooldownCapability.capacityUsage.statusNormal")}
					</span>
				)}
			</td>
			<td className="px-2 py-1.5 align-top">
				<span className="flex flex-wrap items-center gap-1">
					{entry.limitSource && (
						<Badge variant="secondary" data-testid={`providers2-capacity-limit-source-${rowId}`}>
							{t(`cooldownCapability.capacityUsage.limitSource.${entry.limitSource}`)}
						</Badge>
					)}
					<Badge variant="outline" data-testid={`providers2-capacity-source-${rowId}`}>
						{entry.source === "provider"
							? t("cooldownCapability.capacityUsage.sourceProvider")
							: t("cooldownCapability.capacityUsage.sourceDefault")}
					</Badge>
				</span>
			</td>
			<td className="px-2 py-1.5 text-right align-top whitespace-nowrap">
				<span className="font-mono tabular-nums" data-testid={`providers2-capacity-remaining-${rowId}`}>
					{row.remaining === null
						? "—"
						: row.remaining < 0
							? t("cooldownCapability.capacityUsage.remainingOver", { amount: formatInt(Math.abs(row.remaining)) })
							: formatInt(row.remaining)}
				</span>
			</td>
		</tr>
	);
}