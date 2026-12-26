import { ReportWindowPicker, useReportWindow } from "@/components/reports/reportWindowPicker";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import {
	buildMemberTeamBillingStatementExportUrl,
	getErrorMessage,
	useGetMemberTeamBillingByMemberQuery,
	useGetMemberTeamBillingByModelQuery,
	useGetMemberTeamBillingByProviderQuery,
	useGetMemberTeamBillingDetailsQuery,
	useGetMemberTeamBillingForecastQuery,
	useGetMemberTeamBillingStatementQuery,
	useGetMemberTeamBillingSummaryQuery,
	useGetMemberTeamBillingTrendQuery,
} from "@/lib/store";
import type {
	MemberTeamBillingBreakdownResponse,
	MemberTeamBillingDetailRow,
	MemberTeamBillingForecastBudget,
	MemberTeamBillingForecastQuota,
	MemberTeamBillingRow,
} from "@/lib/store/apis/memberTeamBillingApi";
import { formatUSDSummary } from "@/lib/utils/currency";
import {
	AlertTriangle,
	Clock,
	Coins,
	Download,
	FileText,
	Gauge,
	Loader2,
	RefreshCw,
	Server,
	Table2,
	TrendingUp,
	Users,
} from "lucide-react";
import { useEffect, useMemo, useState } from "react";
import { useTranslation } from "react-i18next";
import { Area, AreaChart, CartesianGrid, ResponsiveContainer, Tooltip, XAxis, YAxis } from "recharts";

interface Props {
	teamID: string;
}

function formatNumber(n: number | undefined | null): string {
	if (n === undefined || n === null) return "—";
	return new Intl.NumberFormat().format(n);
}

function formatCost(n: number | undefined | null): string {
	return formatUSDSummary(n);
}

function previousUTCMonth(now: Date = new Date()): string {
	const prev = new Date(Date.UTC(now.getUTCFullYear(), now.getUTCMonth() - 1, 1));
	return `${prev.getUTCFullYear()}-${String(prev.getUTCMonth() + 1).padStart(2, "0")}`;
}

const utcFormatter = new Intl.DateTimeFormat("en-US", {
	year: "numeric",
	month: "short",
	day: "2-digit",
	hour: "2-digit",
	minute: "2-digit",
	timeZone: "UTC",
});

function formatUtc(value: string | undefined | null): string {
	if (!value) return "—";
	const d = new Date(value);
	if (Number.isNaN(d.getTime())) return value;
	return utcFormatter.format(d);
}

function formatUtcShort(value: string): string {
	const d = new Date(value);
	if (Number.isNaN(d.getTime())) return value;
	return new Intl.DateTimeFormat("en-US", {
		month: "short",
		day: "2-digit",
		hour: "2-digit",
		minute: "2-digit",
		timeZone: "UTC",
	}).format(d);
}

function riskBadgeVariant(risk: string): "success" | "warning" | "destructive" | "secondary" {
	switch (risk) {
		case "low":
			return "success";
		case "medium":
			return "warning";
		case "high":
			return "destructive";
		default:
			return "secondary";
	}
}

function riskLabel(risk: string, t: (key: string) => string): string {
	switch (risk) {
		case "low":
			return t("memberTeamWorkspace.billing.risk_low");
		case "medium":
			return t("memberTeamWorkspace.billing.risk_medium");
		case "high":
			return t("memberTeamWorkspace.billing.risk_high");
		default:
			return t("memberTeamWorkspace.billing.risk_unknown");
	}
}

function billingErrorMessage(error: unknown, t: (key: string) => string): string {
	const raw = getErrorMessage(error);
	const text = raw.toLowerCase();
	if (text.includes("month")) return t("memberTeamWorkspace.billing.errors.invalidMonth");
	if (text.includes("start_time") || text.includes("end_time") || text.includes("must be before")) {
		return t("memberTeamWorkspace.billing.errors.invalidWindow");
	}
	if (text.includes("log store not configured")) return t("memberTeamWorkspace.billing.errors.logStoreMissing");
	if (text.includes("forbidden")) return t("memberTeamWorkspace.billing.errors.forbidden");
	if (text.includes("not found")) return t("memberTeamWorkspace.billing.errors.notFound");
	return t("memberTeamWorkspace.billing.errors.loadFailed");
}

function BreakdownTable({
	title,
	description,
	icon,
	resp,
	isLoading,
	isError,
	error,
	emptyLabel,
	testId,
	columnsLabel,
	showProviderModel,
}: {
	title: string;
	description: string;
	icon: React.ReactNode;
	resp?: MemberTeamBillingBreakdownResponse;
	isLoading: boolean;
	isError: boolean;
	error: unknown;
	emptyLabel: string;
	testId: string;
	columnsLabel: (key: string) => string;
	showProviderModel?: boolean;
}) {
	const rows = resp?.rows ?? [];
	return (
		<Card data-testid={testId}>
			<CardHeader className="pb-2">
				<CardTitle className="flex items-center gap-2 text-base">
					{icon}
					{title}
				</CardTitle>
				<CardDescription>{description}</CardDescription>
			</CardHeader>
			<CardContent>
				{isLoading ? (
					<div className="text-muted-foreground flex justify-center py-6" data-testid={`${testId}-loading`}>
						<Loader2 className="h-5 w-5 animate-spin" />
					</div>
				) : isError ? (
					<p className="text-destructive text-sm" data-testid={`${testId}-error`} title={getErrorMessage(error)}>
						{getErrorMessage(error)}
					</p>
				) : rows.length === 0 ? (
					<p className="text-muted-foreground py-4 text-center text-sm" data-testid={`${testId}-empty`}>
						{emptyLabel}
					</p>
				) : (
					<Table data-testid={`${testId}-table`}>
						<TableHeader>
							<TableRow>
								<TableHead>{columnsLabel("name")}</TableHead>
								{showProviderModel ? <TableHead>{columnsLabel("provider")}</TableHead> : null}
								<TableHead className="text-right">{columnsLabel("requests")}</TableHead>
								<TableHead className="text-right">{columnsLabel("tokens")}</TableHead>
								<TableHead className="text-right">{columnsLabel("standard")}</TableHead>
								<TableHead className="text-right">{columnsLabel("actual")}</TableHead>
								<TableHead className="text-right">{columnsLabel("billed")}</TableHead>
								<TableHead className="text-right">{columnsLabel("delta")}</TableHead>
							</TableRow>
						</TableHeader>
						<TableBody>
							{rows.map((row: MemberTeamBillingRow) => (
								<TableRow key={`${row.id}-${row.provider ?? ""}-${row.model ?? ""}`} data-testid={`${testId}-row-${row.id}`}>
									<TableCell>
										<div className="flex flex-col">
											<span className="font-medium">{row.name && row.name.trim() !== "" ? row.name : row.id}</span>
											{row.name && row.name !== row.id ? <span className="text-muted-foreground font-mono text-xs">{row.id}</span> : null}
										</div>
									</TableCell>
									{showProviderModel ? (
										<TableCell className="font-mono text-xs">
											{row.provider ? `${row.provider}${row.model ? ` · ${row.model}` : ""}` : "—"}
										</TableCell>
									) : null}
									<TableCell className="text-right tabular-nums">{formatNumber(row.requests)}</TableCell>
									<TableCell className="text-right tabular-nums">{formatNumber(row.tokens)}</TableCell>
									<TableCell className="text-right tabular-nums">{formatCost(row.cost_standard)}</TableCell>
									<TableCell className="text-right tabular-nums">{formatCost(row.cost_actual)}</TableCell>
									<TableCell className="text-right tabular-nums">{formatCost(row.cost_billed)}</TableCell>
									<TableCell className="text-right tabular-nums">{formatCost(row.delta)}</TableCell>
								</TableRow>
							))}
						</TableBody>
					</Table>
				)}
			</CardContent>
		</Card>
	);
}

function ForecastWatermark({
	budget,
	t,
}: {
	budget: MemberTeamBillingForecastBudget;
	t: (key: string, opts?: Record<string, unknown>) => string;
}) {
	const pct = Math.min(100, Math.max(0, budget.usage_percent || 0));
	const used = budget.used_amount ?? budget.current_usage;
	const max = budget.max_amount ?? budget.effective_max;
	return (
		<div
			className="space-y-1 border-b pb-2 last:border-b-0 last:pb-0"
			data-testid={`member-team-billing-forecast-budget-${budget.budget_id}`}
		>
			<div className="flex flex-wrap items-center justify-between gap-2 text-sm">
				<span className="font-mono text-xs">{budget.budget_id}</span>
				<Badge variant={riskBadgeVariant(budget.risk_level)}>{riskLabel(budget.risk_level, t)}</Badge>
			</div>
			<div className="text-muted-foreground flex items-center justify-between text-xs tabular-nums">
				<span>
					{formatCost(used)} / {formatCost(max)} ({pct.toFixed(1)}%)
				</span>
				<span>{budget.reset_duration}</span>
			</div>
			<div className="bg-muted h-1.5 w-full overflow-hidden rounded-full">
				<div className="bg-primary h-full" style={{ width: `${pct}%` }} />
			</div>
			<div className="text-muted-foreground text-xs">
				{budget.has_projection && budget.projection?.hours_to_exhaustion !== undefined && budget.projection?.hours_to_exhaustion !== null
					? t("memberTeamWorkspace.billing.projectedHours", {
							hours: budget.projection.hours_to_exhaustion.toFixed(1),
						})
					: t("memberTeamWorkspace.billing.noProjection")}
			</div>
		</div>
	);
}

function ForecastQuota({ quota, t }: { quota: MemberTeamBillingForecastQuota; t: (key: string) => string }) {
	const pct = Math.min(100, Math.max(0, quota.usage_percent || 0));
	const label = quota.display_name || quota.email || quota.user_id;
	return (
		<div className="space-y-1 border-b pb-2 last:border-b-0 last:pb-0" data-testid={`member-team-billing-forecast-quota-${quota.user_id}`}>
			<div className="flex flex-wrap items-center justify-between gap-2 text-sm">
				<span className="font-medium">{label}</span>
				<Badge variant={riskBadgeVariant(quota.risk_level)}>{riskLabel(quota.risk_level, t)}</Badge>
			</div>
			<div className="text-muted-foreground flex items-center justify-between text-xs tabular-nums">
				<span>
					{formatCost(quota.current_usage)} / {formatCost(quota.max_limit)} ({pct.toFixed(1)}%)
				</span>
				<span>{quota.reset_duration}</span>
			</div>
			<div className="bg-muted h-1.5 w-full overflow-hidden rounded-full">
				<div className="bg-primary h-full" style={{ width: `${pct}%` }} />
			</div>
			<div className="text-muted-foreground text-xs">{t("memberTeamWorkspace.billing.memberQuotaNoSnapshot")}</div>
		</div>
	);
}

function TrendChart({
	buckets,
	t,
}: {
	buckets: Array<{ timestamp: string; cost_standard: number; cost_billed: number; cost_actual: number; requests: number }>;
	t: (key: string) => string;
}) {
	const data = useMemo(
		() =>
			buckets.map((b) => ({
				...b,
				label: formatUtcShort(b.timestamp),
			})),
		[buckets],
	);
	const hasData = data.some((d) => d.requests > 0 || d.cost_actual > 0 || d.cost_standard > 0 || d.cost_billed > 0);
	if (!hasData) {
		return (
			<p className="text-muted-foreground py-4 text-center text-sm" data-testid="member-team-billing-trend-empty">
				{t("memberTeamWorkspace.billing.trendEmpty")}
			</p>
		);
	}
	return (
		<div className="h-56 w-full" data-testid="member-team-billing-trend-chart">
			<ResponsiveContainer width="100%" height="100%" initialDimension={{ width: 0, height: 224 }}>
				<AreaChart data={data} margin={{ top: 6, right: 8, left: 0, bottom: 0 }}>
					<CartesianGrid strokeDasharray="3 3" vertical={false} className="stroke-zinc-200 dark:stroke-zinc-700" />
					<XAxis
						dataKey="label"
						tick={{ fontSize: 11, className: "fill-zinc-500" }}
						tickLine={false}
						axisLine={false}
						interval="preserveStartEnd"
					/>
					<YAxis
						tick={{ fontSize: 11, className: "fill-zinc-500" }}
						tickLine={false}
						axisLine={false}
						width={70}
						tickFormatter={(value: number) => formatUSDSummary(value)}
						domain={[0, (dataMax: number) => Math.max(dataMax, 0.01)]}
					/>
					<Tooltip
						formatter={(value: unknown, name: unknown) => {
							const key = name === "cost_standard" ? "series_standard" : name === "cost_billed" ? "series_billed" : "series_actual";
							return [formatUSDSummary(Number(value)), t(`memberTeamWorkspace.billing.${key}`)];
						}}
					/>
					<Area isAnimationActive={false} type="monotone" dataKey="cost_standard" stroke="#3b82f6" fill="#3b82f6" fillOpacity={0.18} />
					<Area isAnimationActive={false} type="monotone" dataKey="cost_billed" stroke="#8b5cf6" fill="#8b5cf6" fillOpacity={0.16} />
					<Area isAnimationActive={false} type="monotone" dataKey="cost_actual" stroke="#f59e0b" fill="#f59e0b" fillOpacity={0.14} />
				</AreaChart>
			</ResponsiveContainer>
		</div>
	);
}

export default function TeamWorkspaceBillingTab({ teamID }: Props) {
	const { t } = useTranslation("governance-ui");
	const windowState = useReportWindow();
	const [statementMonth, setStatementMonth] = useState(() => previousUTCMonth());
	const [detailsOffset, setDetailsOffset] = useState(0);
	const detailLimit = 20;

	useEffect(() => {
		setDetailsOffset(0);
	}, [teamID, windowState.startTime, windowState.endTime]);

	const windowParams = useMemo(
		() => ({ teamID, start: windowState.startTime, end: windowState.endTime }),
		[teamID, windowState.startTime, windowState.endTime],
	);

	const summaryQuery = useGetMemberTeamBillingSummaryQuery(windowParams);
	const trendQuery = useGetMemberTeamBillingTrendQuery(windowParams);
	const byMemberQuery = useGetMemberTeamBillingByMemberQuery(windowParams);
	const byProviderQuery = useGetMemberTeamBillingByProviderQuery(windowParams);
	const byModelQuery = useGetMemberTeamBillingByModelQuery(windowParams);
	const detailsQuery = useGetMemberTeamBillingDetailsQuery({ ...windowParams, limit: detailLimit, offset: detailsOffset });
	const forecastQuery = useGetMemberTeamBillingForecastQuery(teamID);
	const statementQuery = useGetMemberTeamBillingStatementQuery({ teamID, month: statementMonth });

	const summary = summaryQuery.data;
	const total = summary?.total;
	const trend = trendQuery.data;
	const forecast = forecastQuery.data;
	const statement = statementQuery.data;
	const profile = summary?.pricing_profile;
	const pricingModeLabel = profile
		? profile.mode === "actual"
			? t("memberTeamWorkspace.billing.priceMode_actual")
			: t("memberTeamWorkspace.billing.priceMode_standard")
		: "—";

	const refreshAll = () => {
		void summaryQuery.refetch();
		void trendQuery.refetch();
		void byMemberQuery.refetch();
		void byProviderQuery.refetch();
		void byModelQuery.refetch();
		void detailsQuery.refetch();
		void forecastQuery.refetch();
		void statementQuery.refetch();
	};

	const columnsLabel = (key: string) => t(`memberTeamWorkspace.billing.columns.${key}`);
	const detailTotal = detailsQuery.data?.page?.total ?? 0;
	const detailRows = detailsQuery.data?.page?.rows ?? [];
	const detailEnd = Math.min(detailsOffset + detailLimit, detailTotal);

	const downloadStatementCSV = () => {
		window.open(buildMemberTeamBillingStatementExportUrl({ teamID, month: statementMonth }), "_blank", "noopener,noreferrer");
	};

	return (
		<div className="space-y-4" data-testid={`member-team-billing-tab-${teamID}`}>
			<Card>
				<CardHeader className="pb-2">
					<div className="flex flex-wrap items-start justify-between gap-3">
						<div>
							<CardTitle className="flex items-center gap-2 text-base">
								<Coins className="h-4 w-4" />
								{t("memberTeamWorkspace.billing.title")}
							</CardTitle>
							<CardDescription>{t("memberTeamWorkspace.billing.description")}</CardDescription>
						</div>
						<Button
							variant="outline"
							size="sm"
							onClick={refreshAll}
							isLoading={summaryQuery.isFetching}
							data-testid="member-team-billing-refresh"
						>
							<RefreshCw className="mr-1 h-4 w-4" />
							{t("memberTeamWorkspace.refresh")}
						</Button>
					</div>
				</CardHeader>
				<CardContent className="space-y-3">
					<ReportWindowPicker state={windowState} />
					<div className="text-muted-foreground flex flex-wrap gap-3 text-xs" data-testid="member-team-billing-meta">
						<span data-testid="member-team-billing-window">
							{t("memberTeamWorkspace.billing.windowMeta", {
								start: formatUtc(summary?.period?.start),
								end: formatUtc(summary?.period?.end),
							})}
						</span>
						<span data-testid="member-team-billing-price-mode">{pricingModeLabel}</span>
						{profile ? (
							<span data-testid="member-team-billing-profile">
								{t("memberTeamWorkspace.billing.profileMeta", {
									configured: profile.configured
										? t("memberTeamWorkspace.billing.profileConfigured")
										: t("memberTeamWorkspace.billing.profileDefault"),
									margin: profile.margin_multiplier,
								})}
							</span>
						) : null}
						<span>{summary?.currency ?? "USD"}</span>
						{summary?.pricing_as_of ? (
							<span data-testid="member-team-billing-pricing-as-of">
								{t("memberTeamWorkspace.billing.pricingAsOf", { at: formatUtc(summary.pricing_as_of) })}
							</span>
						) : null}
					</div>
					<p className="text-muted-foreground text-xs" data-testid="member-team-billing-basis-note">
						{t("memberTeamWorkspace.billing.basisNote", {
							mode: profile?.mode ?? "standard",
							margin: profile?.margin_multiplier ?? 1,
						})}
					</p>
					{summary?.standard_price_fallback ? (
						<p className="text-xs text-amber-600 dark:text-amber-400" data-testid="member-team-billing-fallback-note">
							{t("memberTeamWorkspace.billing.fallbackNote")}
						</p>
					) : null}
				</CardContent>
			</Card>

			{summaryQuery.isLoading ? (
				<div className="flex min-h-[16vh] items-center justify-center" data-testid="member-team-billing-loading">
					<Loader2 className="text-muted-foreground h-6 w-6 animate-spin" />
				</div>
			) : summaryQuery.isError ? (
				<Card data-testid="member-team-billing-error">
					<CardContent className="space-y-2 py-6">
						<p className="text-destructive text-sm" title={getErrorMessage(summaryQuery.error)}>
							{billingErrorMessage(summaryQuery.error, t)}
						</p>
						<Button variant="outline" size="sm" onClick={() => summaryQuery.refetch()} data-testid="member-team-billing-retry">
							{t("memberTeamWorkspace.retry")}
						</Button>
					</CardContent>
				</Card>
			) : summary ? (
				<>
					{!summary.available ? (
						<p className="text-muted-foreground text-xs" data-testid="member-team-billing-degraded-note">
							{t("memberTeamWorkspace.billing.logStoreUnavailable")}
						</p>
					) : null}
					<div className="grid grid-cols-1 gap-4 sm:grid-cols-2 lg:grid-cols-4" data-testid="member-team-billing-cards">
						<Card>
							<CardHeader className="pb-2">
								<CardDescription className="text-xs">{t("memberTeamWorkspace.billing.standardCard")}</CardDescription>
							</CardHeader>
							<CardContent>
								<p className="text-2xl font-semibold tabular-nums" data-testid="member-team-billing-standard">
									{formatCost(total?.cost_standard)}
								</p>
								<p className="text-muted-foreground mt-1 text-xs">{t("memberTeamWorkspace.billing.standardHint")}</p>
							</CardContent>
						</Card>
						<Card>
							<CardHeader className="pb-2">
								<CardDescription className="text-xs">{t("memberTeamWorkspace.billing.actualCard")}</CardDescription>
							</CardHeader>
							<CardContent>
								<p className="text-2xl font-semibold tabular-nums" data-testid="member-team-billing-actual">
									{formatCost(total?.cost_actual)}
								</p>
								<p className="text-muted-foreground mt-1 text-xs">{t("memberTeamWorkspace.billing.actualHint")}</p>
							</CardContent>
						</Card>
						<Card>
							<CardHeader className="pb-2">
								<CardDescription className="text-xs">{t("memberTeamWorkspace.billing.billedCard")}</CardDescription>
							</CardHeader>
							<CardContent>
								<p className="text-2xl font-semibold tabular-nums" data-testid="member-team-billing-billed">
									{formatCost(total?.cost_billed)}
								</p>
								<p className="text-muted-foreground mt-1 text-xs">{t("memberTeamWorkspace.billing.billedHint")}</p>
							</CardContent>
						</Card>
						<Card>
							<CardHeader className="pb-2">
								<CardDescription className="text-xs">{t("memberTeamWorkspace.billing.deltaCard")}</CardDescription>
							</CardHeader>
							<CardContent>
								<p className="text-2xl font-semibold tabular-nums" data-testid="member-team-billing-delta">
									{formatCost(total?.delta)}
								</p>
								<p className="text-muted-foreground mt-1 text-xs" data-testid="member-team-billing-counts">
									{t("memberTeamWorkspace.billing.countsHint", {
										requests: formatNumber(total?.requests),
										tokens: formatNumber(total?.tokens),
									})}
								</p>
							</CardContent>
						</Card>
					</div>

					<Card data-testid="member-team-billing-trend-card">
						<CardHeader className="pb-2">
							<CardTitle className="flex items-center gap-2 text-base">
								<TrendingUp className="h-4 w-4" />
								{t("memberTeamWorkspace.billing.trendTitle")}
							</CardTitle>
							<CardDescription>{t("memberTeamWorkspace.billing.trendDesc")}</CardDescription>
						</CardHeader>
						<CardContent>
							{trendQuery.isLoading ? (
								<div className="text-muted-foreground flex justify-center py-6" data-testid="member-team-billing-trend-loading">
									<Loader2 className="h-5 w-5 animate-spin" />
								</div>
							) : trendQuery.isError ? (
								<p className="text-destructive text-sm" data-testid="member-team-billing-trend-error">
									{billingErrorMessage(trendQuery.error, t)}
								</p>
							) : trend ? (
								<TrendChart buckets={trend.series?.buckets ?? []} t={t} />
							) : null}
						</CardContent>
					</Card>

					<div className="grid grid-cols-1 gap-4 lg:grid-cols-3">
						<BreakdownTable
							title={t("memberTeamWorkspace.billing.byMemberTitle")}
							description={t("memberTeamWorkspace.billing.byMemberDesc")}
							icon={<Users className="h-4 w-4" />}
							resp={byMemberQuery.data}
							isLoading={byMemberQuery.isLoading}
							isError={byMemberQuery.isError}
							error={byMemberQuery.error}
							emptyLabel={t("memberTeamWorkspace.billing.emptyRows")}
							testId="member-team-billing-by-member"
							columnsLabel={columnsLabel}
						/>
						<BreakdownTable
							title={t("memberTeamWorkspace.billing.byProviderTitle")}
							description={t("memberTeamWorkspace.billing.byProviderDesc")}
							icon={<Server className="h-4 w-4" />}
							resp={byProviderQuery.data}
							isLoading={byProviderQuery.isLoading}
							isError={byProviderQuery.isError}
							error={byProviderQuery.error}
							emptyLabel={t("memberTeamWorkspace.billing.emptyRows")}
							testId="member-team-billing-by-provider"
							columnsLabel={columnsLabel}
						/>
						<BreakdownTable
							title={t("memberTeamWorkspace.billing.byModelTitle")}
							description={t("memberTeamWorkspace.billing.byModelDesc")}
							icon={<Table2 className="h-4 w-4" />}
							resp={byModelQuery.data}
							isLoading={byModelQuery.isLoading}
							isError={byModelQuery.isError}
							error={byModelQuery.error}
							emptyLabel={t("memberTeamWorkspace.billing.emptyRows")}
							testId="member-team-billing-by-model"
							columnsLabel={columnsLabel}
							showProviderModel
						/>
					</div>

					<Card data-testid="member-team-billing-details-card">
						<CardHeader className="pb-2">
							<CardTitle className="flex items-center gap-2 text-base">
								<Table2 className="h-4 w-4" />
								{t("memberTeamWorkspace.billing.detailsTitle")}
							</CardTitle>
							<CardDescription>{t("memberTeamWorkspace.billing.detailsDesc")}</CardDescription>
						</CardHeader>
						<CardContent className="space-y-3">
							{detailsQuery.isLoading ? (
								<div className="text-muted-foreground flex justify-center py-6" data-testid="member-team-billing-details-loading">
									<Loader2 className="h-5 w-5 animate-spin" />
								</div>
							) : detailsQuery.isError ? (
								<p className="text-destructive text-sm" data-testid="member-team-billing-details-error">
									{billingErrorMessage(detailsQuery.error, t)}
								</p>
							) : detailRows.length === 0 ? (
								<p className="text-muted-foreground py-4 text-center text-sm" data-testid="member-team-billing-details-empty">
									{t("memberTeamWorkspace.billing.detailsEmpty")}
								</p>
							) : (
								<Table data-testid="member-team-billing-details-table">
									<TableHeader>
										<TableRow>
											<TableHead>{t("memberTeamWorkspace.billing.detailsColumns.time")}</TableHead>
											<TableHead>{t("memberTeamWorkspace.billing.detailsColumns.member")}</TableHead>
											<TableHead>{t("memberTeamWorkspace.billing.detailsColumns.key")}</TableHead>
											<TableHead>{t("memberTeamWorkspace.billing.detailsColumns.providerModel")}</TableHead>
											<TableHead className="text-right">{t("memberTeamWorkspace.billing.detailsColumns.tokens")}</TableHead>
											<TableHead className="text-right">{t("memberTeamWorkspace.billing.detailsColumns.standard")}</TableHead>
											<TableHead className="text-right">{t("memberTeamWorkspace.billing.detailsColumns.actual")}</TableHead>
											<TableHead className="text-right">{t("memberTeamWorkspace.billing.detailsColumns.billed")}</TableHead>
											<TableHead className="text-right">{t("memberTeamWorkspace.billing.detailsColumns.delta")}</TableHead>
										</TableRow>
									</TableHeader>
									<TableBody>
										{detailRows.map((row: MemberTeamBillingDetailRow) => (
											<TableRow key={row.id} data-testid={`member-team-billing-detail-row-${row.id}`}>
												<TableCell className="text-xs">{formatUtc(row.timestamp)}</TableCell>
												<TableCell>
													<div className="flex flex-col">
														<span className="text-sm">{row.user_name || row.user_id || "—"}</span>
														{row.user_name && row.user_id ? (
															<span className="text-muted-foreground font-mono text-[10px]">{row.user_id}</span>
														) : null}
													</div>
												</TableCell>
												<TableCell className="text-xs">{row.virtual_key_name || row.virtual_key_id || "—"}</TableCell>
												<TableCell className="font-mono text-xs">
													{row.provider} · {row.model}
												</TableCell>
												<TableCell className="text-right tabular-nums">{formatNumber(row.total_tokens)}</TableCell>
												<TableCell className="text-right tabular-nums">{formatCost(row.cost_standard)}</TableCell>
												<TableCell className="text-right tabular-nums">{formatCost(row.cost_actual)}</TableCell>
												<TableCell className="text-right tabular-nums">{formatCost(row.cost_billed)}</TableCell>
												<TableCell className="text-right tabular-nums">{formatCost(row.delta)}</TableCell>
											</TableRow>
										))}
									</TableBody>
								</Table>
							)}
							<div className="flex items-center justify-between gap-2 text-xs" data-testid="member-team-billing-details-pagination">
								<span className="text-muted-foreground">
									{t("memberTeamWorkspace.billing.paginationInfo", {
										start: detailTotal === 0 ? 0 : detailsOffset + 1,
										end: detailEnd,
										total: detailTotal,
									})}
								</span>
								<div className="flex items-center gap-2">
									<Button
										variant="outline"
										size="sm"
										disabled={detailsOffset <= 0 || detailsQuery.isFetching}
										onClick={() => setDetailsOffset((v) => Math.max(0, v - detailLimit))}
										data-testid="member-team-billing-details-prev"
									>
										{t("memberTeamWorkspace.billing.prevPage")}
									</Button>
									<Button
										variant="outline"
										size="sm"
										disabled={detailsOffset + detailLimit >= detailTotal || detailsQuery.isFetching}
										onClick={() => setDetailsOffset((v) => v + detailLimit)}
										data-testid="member-team-billing-details-next"
									>
										{t("memberTeamWorkspace.billing.nextPage")}
									</Button>
								</div>
							</div>
						</CardContent>
					</Card>

					<div className="grid grid-cols-1 gap-4 lg:grid-cols-2">
						<Card data-testid="member-team-billing-statement-card">
							<CardHeader className="pb-2">
								<CardTitle className="flex items-center gap-2 text-base">
									<FileText className="h-4 w-4" />
									{t("memberTeamWorkspace.billing.statementTitle")}
								</CardTitle>
								<CardDescription>{t("memberTeamWorkspace.billing.statementDesc")}</CardDescription>
							</CardHeader>
							<CardContent className="space-y-3">
								<div className="flex flex-wrap items-center gap-2">
									<label className="text-muted-foreground text-xs" htmlFor="member-team-billing-statement-month">
										{t("memberTeamWorkspace.billing.statementMonth")}
									</label>
									<Input
										id="member-team-billing-statement-month"
										type="month"
										value={statementMonth}
										onChange={(e) => setStatementMonth(e.target.value)}
										className="h-8 w-40"
										data-testid="member-team-billing-statement-month"
									/>
									<Button
										variant="outline"
										size="sm"
										onClick={downloadStatementCSV}
										disabled={!statementMonth}
										data-testid="member-team-billing-statement-download"
									>
										<Download className="mr-1 h-3.5 w-3.5" />
										{t("memberTeamWorkspace.billing.statementDownload")}
									</Button>
								</div>
								{statementQuery.isLoading ? (
									<div className="text-muted-foreground flex justify-center py-4" data-testid="member-team-billing-statement-loading">
										<Loader2 className="h-5 w-5 animate-spin" />
									</div>
								) : statementQuery.isError ? (
									<p className="text-destructive text-sm" data-testid="member-team-billing-statement-error">
										{billingErrorMessage(statementQuery.error, t)}
									</p>
								) : statement ? (
									<div className="space-y-2" data-testid="member-team-billing-statement-summary">
										<div className="text-muted-foreground flex flex-wrap gap-2 text-xs">
											<span>
												{t("memberTeamWorkspace.billing.statementPeriod", {
													start: formatUtc(statement.period.start),
													end: formatUtc(statement.period.end),
												})}
											</span>
											<span>{t("memberTeamWorkspace.billing.statementGeneratedAt", { at: formatUtc(statement.generated_at) })}</span>
										</div>
										<div className="grid grid-cols-2 gap-2 text-sm sm:grid-cols-4">
											<div className="bg-muted/50 rounded-md p-2" data-testid="member-team-billing-statement-standard">
												<div className="text-muted-foreground text-[10px]">{t("memberTeamWorkspace.billing.standardCard")}</div>
												<div className="font-semibold tabular-nums">{formatCost(statement.total?.cost_standard)}</div>
											</div>
											<div className="bg-muted/50 rounded-md p-2" data-testid="member-team-billing-statement-actual">
												<div className="text-muted-foreground text-[10px]">{t("memberTeamWorkspace.billing.actualCard")}</div>
												<div className="font-semibold tabular-nums">{formatCost(statement.total?.cost_actual)}</div>
											</div>
											<div className="bg-muted/50 rounded-md p-2" data-testid="member-team-billing-statement-billed">
												<div className="text-muted-foreground text-[10px]">{t("memberTeamWorkspace.billing.billedCard")}</div>
												<div className="font-semibold tabular-nums">{formatCost(statement.total?.cost_billed)}</div>
											</div>
											<div className="bg-muted/50 rounded-md p-2" data-testid="member-team-billing-statement-delta">
												<div className="text-muted-foreground text-[10px]">{t("memberTeamWorkspace.billing.deltaCard")}</div>
												<div className="font-semibold tabular-nums">{formatCost(statement.total?.delta)}</div>
											</div>
										</div>
										<p className="text-muted-foreground text-xs" data-testid="member-team-billing-statement-meta">
											{t("memberTeamWorkspace.billing.statementMeta", {
												requests: formatNumber(statement.total?.requests),
												tokens: formatNumber(statement.total?.tokens),
												mode: statement.price_mode,
												margin: statement.pricing_profile?.margin_multiplier ?? 1,
											})}
										</p>
										{statement.standard_price_fallback ? (
											<p className="text-xs text-amber-600 dark:text-amber-400" data-testid="member-team-billing-statement-fallback">
												{t("memberTeamWorkspace.billing.fallbackNote")}
											</p>
										) : null}
										{!statement.available ? (
											<p className="text-muted-foreground text-xs">{t("memberTeamWorkspace.billing.logStoreUnavailable")}</p>
										) : null}
									</div>
								) : null}
							</CardContent>
						</Card>

						<Card data-testid="member-team-billing-forecast-card">
							<CardHeader className="pb-2">
								<CardTitle className="flex items-center gap-2 text-base">
									<Gauge className="h-4 w-4" />
									{t("memberTeamWorkspace.billing.forecastTitle")}
								</CardTitle>
								<CardDescription>{t("memberTeamWorkspace.billing.forecastDesc")}</CardDescription>
							</CardHeader>
							<CardContent className="space-y-3">
								{forecastQuery.isLoading ? (
									<div className="text-muted-foreground flex justify-center py-4" data-testid="member-team-billing-forecast-loading">
										<Loader2 className="h-5 w-5 animate-spin" />
									</div>
								) : forecastQuery.isError ? (
									<p className="text-destructive text-sm" data-testid="member-team-billing-forecast-error">
										{billingErrorMessage(forecastQuery.error, t)}
									</p>
								) : forecast ? (
									<>
										{!forecast.available ? (
											<p className="text-muted-foreground text-sm" data-testid="member-team-billing-forecast-unavailable">
												{t("memberTeamWorkspace.billing.forecastUnavailable")}
											</p>
										) : (
											<>
												{forecast.degraded ? (
													<p className="text-xs text-amber-600 dark:text-amber-400" data-testid="member-team-billing-forecast-degraded">
														{t("memberTeamWorkspace.billing.forecastDegraded")}
													</p>
												) : null}
												{forecast.budgets.length > 0 ? (
													<div className="space-y-2" data-testid="member-team-billing-forecast-budgets">
														<p className="text-muted-foreground text-xs font-medium">{t("memberTeamWorkspace.billing.forecastBudgets")}</p>
														{forecast.budgets.map((b) => (
															<ForecastWatermark key={b.budget_id} budget={b} t={t} />
														))}
													</div>
												) : null}
												{forecast.member_quotas.length > 0 ? (
													<div className="space-y-2" data-testid="member-team-billing-forecast-quotas">
														<p className="text-muted-foreground text-xs font-medium">
															{t("memberTeamWorkspace.billing.forecastMemberQuotas")}
														</p>
														{forecast.member_quotas.map((q) => (
															<ForecastQuota key={q.id} quota={q} t={t} />
														))}
													</div>
												) : null}
											</>
										)}
									</>
								) : null}
							</CardContent>
						</Card>
					</div>
				</>
			) : null}

			<Card>
				<CardContent className="text-muted-foreground flex items-center gap-2 py-3 text-xs">
					<AlertTriangle className="h-3.5 w-3.5" />
					<span data-testid="member-team-billing-boundary-note">{t("memberTeamWorkspace.billing.boundaryNote")}</span>
					<Clock className="ml-auto h-3.5 w-3.5" />
				</CardContent>
			</Card>
		</div>
	);
}