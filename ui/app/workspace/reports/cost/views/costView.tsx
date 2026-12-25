import { ReportWindowPicker, useReportWindow } from "@/components/reports/reportWindowPicker";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { getErrorMessage, useGetCostSummaryQuery } from "@/lib/store";
import type { CostPriceMode, CostSummaryRow } from "@/lib/store/apis/reportsApi";
import { buildCostExportUrl } from "@/lib/store/apis/reportsApi";
import { formatUSDSummary } from "@/lib/utils/currency";
import { localizeCostError, localizeCostNote } from "@/lib/utils/reportMessages";
import { AlertTriangle, BarChart3, Coins, Download, RefreshCw, TrendingDown } from "lucide-react";
import { useMemo, useState } from "react";
import { useTranslation } from "react-i18next";
import { Link } from "@tanstack/react-router";

function formatNumber(n: number | undefined): string {
	if (n === undefined || n === null) return "—";
	return new Intl.NumberFormat().format(n);
}

function formatCost(n: number | undefined): string {
	return formatUSDSummary(n);
}

const utcDateFormatter = new Intl.DateTimeFormat("en-US", {
	year: "numeric",
	month: "short",
	day: "2-digit",
	hour: "2-digit",
	minute: "2-digit",
	timeZone: "UTC",
	timeZoneName: "short",
});

function formatUtc(value: string | undefined | null): string {
	if (!value) return "—";
	const date = new Date(value);
	if (Number.isNaN(date.getTime())) return value;
	return utcDateFormatter.format(date);
}

// Dimension values match the log-store ranking dimensions the cost handler
// exposes: team/user/virtual_key/provider/app (plus customer, business unit,
// user agent via the same reader). Every option here is a real grouping — no
// dimension is silently remapped onto another column.
const COST_DIMENSIONS: Array<{ value: string; labelKey: string }> = [
	{ value: "team_id", labelKey: "dimTeam" },
	{ value: "user_id", labelKey: "dimUser" },
	{ value: "virtual_key_id", labelKey: "dimVK" },
	{ value: "provider", labelKey: "dimProvider" },
	{ value: "app", labelKey: "dimApp" },
];

function friendlyCostError(error: unknown, t: (key: string) => string): string {
	return localizeCostError(getErrorMessage(error), t);
}

function CostRowLink({ dimension, id, children }: { dimension: string; id: string; children: React.ReactNode }) {
	const className = "flex flex-1 items-center justify-between gap-2 border-b py-2 text-sm transition-colors hover:bg-muted/40";
	switch (dimension) {
		case "team_id":
			return (
				<Link
					to="/workspace/governance/teams/$teamId"
					params={{ teamId: id }}
					className={className}
					data-testid={`cost-report-row-link-${id}`}
				>
					{children}
				</Link>
			);
		case "user_id":
			return (
				<Link
					to="/workspace/governance/users/$userId"
					params={{ userId: id }}
					className={className}
					data-testid={`cost-report-row-link-${id}`}
				>
					{children}
				</Link>
			);
		case "virtual_key_id":
			return (
				<Link to="/workspace/config/api-keys" search={{ selected_vk: id }} className={className} data-testid={`cost-report-row-link-${id}`}>
					{children}
				</Link>
			);
		case "provider":
			return (
				<Link to="/workspace/logs" search={{ providers: [id] }} className={className} data-testid={`cost-report-row-link-${id}`}>
					{children}
				</Link>
			);
		case "app":
			return (
				<Link to="/workspace/logs" search={{ apps: [id] }} className={className} data-testid={`cost-report-row-link-${id}`}>
					{children}
				</Link>
			);
		default:
			return <div className={className}>{children}</div>;
	}
}

export default function CostView() {
	const { t } = useTranslation("reports");
	const [dimension, setDimension] = useState("team_id");
	const [priceMode, setPriceMode] = useState<CostPriceMode>("standard");
	const windowState = useReportWindow();

	const queryParams = useMemo(
		() => ({
			dimension,
			price_mode: priceMode,
			include_actual: true,
			start: windowState.startTime,
			end: windowState.endTime,
		}),
		[dimension, priceMode, windowState.startTime, windowState.endTime],
	);

	const { data, isLoading, isError, error, refetch, isFetching } = useGetCostSummaryQuery(queryParams);

	const total = data?.total;
	const riskColor = "text-muted-foreground";
	const localizedNote = localizeCostNote(data?.note, t);

	const handleExport = () => {
		const url = buildCostExportUrl({
			start: data?.period?.start ?? windowState.startTime,
			end: data?.period?.end ?? windowState.endTime,
			dimension,
			price_mode: priceMode,
			include_actual: true,
		});
		window.open(url, "_blank", "noopener,noreferrer");
	};

	return (
		<div className="mx-auto max-w-5xl space-y-6 p-8" data-testid="cost-report">
			<header className="flex flex-wrap items-start justify-between gap-3">
				<div>
					<h1 className="text-foreground flex items-center gap-2 text-2xl font-semibold" data-testid="cost-report-title">
						<Coins className="h-6 w-6" />
						{t("cost.title")}
					</h1>
					<p className="text-muted-foreground mt-1 text-sm">{t("cost.subtitle")}</p>
				</div>
				<div className="flex flex-wrap items-center gap-2">
					<Select value={dimension} onValueChange={setDimension}>
						<SelectTrigger className="w-44" data-testid="cost-report-dimension">
							<SelectValue />
						</SelectTrigger>
						<SelectContent>
							{COST_DIMENSIONS.map((d) => (
								<SelectItem key={d.value} value={d.value}>
									{t(`cost.${d.labelKey}`)}
								</SelectItem>
							))}
						</SelectContent>
					</Select>
					<Select value={priceMode} onValueChange={(v) => setPriceMode(v as CostPriceMode)}>
						<SelectTrigger className="w-40" data-testid="cost-report-price-mode">
							<SelectValue />
						</SelectTrigger>
						<SelectContent>
							<SelectItem value="standard">{t("cost.priceMode_standard")}</SelectItem>
							<SelectItem value="actual">{t("cost.priceMode_actual")}</SelectItem>
						</SelectContent>
					</Select>
					<Button variant="outline" size="sm" onClick={handleExport} disabled={!data} data-testid="cost-report-export">
						<Download className="mr-1 h-3 w-3" />
						{t("export")}
					</Button>
					<button
						type="button"
						onClick={() => refetch()}
						className="text-muted-foreground hover:text-foreground flex items-center gap-1 text-sm"
						data-testid="cost-report-refresh"
					>
						<RefreshCw className={isFetching ? "h-4 w-4 animate-spin" : "h-4 w-4"} />
						{t("refresh")}
					</button>
				</div>
			</header>

			<ReportWindowPicker state={windowState} />

			{isLoading && (
				<div className="flex min-h-[20vh] items-center justify-center" data-testid="cost-report-loading">
					<RefreshCw className="text-muted-foreground h-6 w-6 animate-spin" />
				</div>
			)}

			{isError && (
				<Card>
					<CardContent className="space-y-3 py-6">
						<p className="text-destructive text-sm" data-testid="cost-report-error" title={getErrorMessage(error)}>
							{friendlyCostError(error, t)}
						</p>
						<Button type="button" variant="outline" size="sm" onClick={() => refetch()} data-testid="cost-report-retry">
							<RefreshCw className="mr-1.5 h-3.5 w-3.5" />
							{t("retry")}
						</Button>
					</CardContent>
				</Card>
			)}

			{!isLoading && !isError && (
				<>
					<div className="text-muted-foreground flex flex-wrap gap-3 text-xs" data-testid="cost-report-meta">
						<span data-testid="cost-report-window">
							{t("cost.windowMeta", { start: formatUtc(data?.period?.start), end: formatUtc(data?.period?.end) })}
						</span>
						<span data-testid="cost-report-price-mode-value">{t(`cost.priceMode_${data?.price_mode ?? priceMode}`)}</span>
						<span data-testid="cost-report-pricing-as-of">{t("cost.pricingAsOf", { at: formatUtc(data?.pricing_as_of) })}</span>
						<span data-testid="cost-report-currency">{data?.currency ?? "USD"}</span>
					</div>

					{data?.note && localizedNote && (
						<p className="text-muted-foreground text-xs" data-testid="cost-report-note" title={data.note}>
							{localizedNote}
						</p>
					)}

					<div className="grid grid-cols-1 gap-4 sm:grid-cols-2 lg:grid-cols-4" data-testid="cost-report-grid">
						<Card>
							<CardHeader className="pb-2">
								<CardDescription className="flex items-center gap-1.5 text-xs">
									<Coins className="h-3.5 w-3.5" />
									{t("cost.observedTotal")}
								</CardDescription>
							</CardHeader>
							<CardContent>
								<p className="text-2xl font-semibold" data-testid="cost-report-total">
									{formatCost(total?.cost_actual ?? total?.cost)}
								</p>
								<p className="text-muted-foreground mt-1 text-xs">{data?.currency ?? "USD"}</p>
							</CardContent>
						</Card>

						<Card>
							<CardHeader className="pb-2">
								<CardDescription className="flex items-center gap-1.5 text-xs">
									<Coins className="h-3.5 w-3.5" />
									{t("cost.standardTotal")}
								</CardDescription>
							</CardHeader>
							<CardContent>
								<p className="text-2xl font-semibold" data-testid="cost-report-standard">
									{formatCost(total?.cost_standard)}
								</p>
								<p className="text-muted-foreground mt-1 text-xs">{t("cost.standardHint")}</p>
							</CardContent>
						</Card>

						<Card>
							<CardHeader className="pb-2">
								<CardDescription className="flex items-center gap-1.5 text-xs">
									<Coins className="h-3.5 w-3.5" />
									{t("cost.billedTotal")}
								</CardDescription>
							</CardHeader>
							<CardContent>
								<p className="text-2xl font-semibold" data-testid="cost-report-billed">
									{formatCost(total?.cost_billed)}
								</p>
								<p className="text-muted-foreground mt-1 text-xs">{t("cost.billedHint")}</p>
							</CardContent>
						</Card>

						<Card>
							<CardHeader className="pb-2">
								<CardDescription className="flex items-center gap-1.5 text-xs">
									<BarChart3 className="h-3.5 w-3.5" />
									{t("cost.deltaTotal")}
								</CardDescription>
							</CardHeader>
							<CardContent>
								<p className="text-2xl font-semibold" data-testid="cost-report-delta">
									{formatCost(total?.delta)}
								</p>
								<p className="text-muted-foreground mt-1 text-xs" data-testid="cost-report-rows-count">
									{t("cost.rowsCount", { count: formatNumber(data?.rows.length) })}
								</p>
							</CardContent>
						</Card>
					</div>

					<Card>
						<CardHeader className="pb-2">
							<CardTitle className="flex items-center gap-2 text-base">
								<TrendingDown className="h-4 w-4" />
								{t("cost.forecastTitle")}
							</CardTitle>
						</CardHeader>
						<CardContent className="space-y-2">
							<p className="text-sm" data-testid="cost-report-forecast">
								{t("cost.forecastDeprecated")}
							</p>
							<p className={`text-xs ${riskColor}`} data-testid="cost-report-risk">
								{t("cost.risk.unknown")}
							</p>
							<Link
								to="/workspace/reports/budget-forecast"
								className="inline-flex items-center gap-1 text-xs text-blue-600 hover:underline dark:text-blue-400"
								data-testid="cost-report-forecast-link"
							>
								<TrendingDown className="h-3 w-3" />
								{t("cost.budgetForecastLink")}
							</Link>
						</CardContent>
					</Card>

					<Tabs defaultValue="rows">
						<TabsList>
							<TabsTrigger value="rows">{t("cost.tabRows")}</TabsTrigger>
							<TabsTrigger value="notes">{t("cost.tabNotes")}</TabsTrigger>
						</TabsList>

						<TabsContent value="rows">
							<Card>
								<CardHeader>
									<CardTitle>{t("cost.rowsTitle")}</CardTitle>
									<CardDescription>{t("cost.rowsDesc")}</CardDescription>
								</CardHeader>
								<CardContent>
									{data?.rows && data.rows.length > 0 ? (
										<div className="space-y-2" data-testid="cost-report-rows">
											{data.rows.slice(0, 50).map((row: CostSummaryRow) => (
												<CostRowLink key={row.id} dimension={dimension} id={row.id}>
													<div className="flex flex-1 items-center justify-between gap-2" data-testid={`cost-report-row-${row.id}`}>
														<div className="min-w-0 flex-1">
															<p className="truncate font-medium" data-testid={`cost-report-row-name-${row.id}`}>
																{row.name && row.name.trim() !== "" ? row.name : row.id}
															</p>
															{row.name && row.name.trim() !== "" && row.name !== row.id && (
																<p className="text-muted-foreground text-xs">{row.id}</p>
															)}
															{row.cost_standard !== undefined && (
																<p className="text-muted-foreground text-xs" data-testid={`cost-report-row-costs-${row.id}`}>
																	{t("cost.rowCosts", {
																		standard: formatCost(row.cost_standard),
																		actual: row.cost_actual !== undefined ? formatCost(row.cost_actual) : "—",
																		delta: row.delta !== undefined ? formatCost(row.delta) : "—",
																	})}
																</p>
															)}
														</div>
														<div className="text-right">
															<p className="font-medium tabular-nums" data-testid={`cost-report-row-billed-${row.id}`}>
																{formatCost(row.cost_billed ?? row.cost)}
															</p>
															<p className="text-muted-foreground text-xs">
																{t("cost.rowMeta", {
																	requests: formatNumber(row.requests),
																	tokens: formatNumber(row.tokens),
																})}
															</p>
														</div>
													</div>
												</CostRowLink>
											))}
										</div>
									) : (
										<p className="text-muted-foreground text-sm" data-testid="cost-report-rows-empty">
											{t("cost.rowsEmpty")}
										</p>
									)}
								</CardContent>
							</Card>
						</TabsContent>

						<TabsContent value="notes">
							<Card>
								<CardHeader>
									<CardTitle className="flex items-center gap-2 text-base">
										<AlertTriangle className="h-4 w-4" />
										{t("cost.notesTitle")}
									</CardTitle>
								</CardHeader>
								<CardContent className="text-muted-foreground space-y-2 text-sm">
									<p>{t("cost.note1")}</p>
									<p>{t("cost.note2")}</p>
									<p>{t("cost.note3")}</p>
									<p data-testid="cost-report-boundary-note">{t("cost.note4")}</p>
								</CardContent>
							</Card>
						</TabsContent>
					</Tabs>
				</>
			)}
		</div>
	);
}