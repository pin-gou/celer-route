import { TeamSelector } from "@/components/entitySelectors/teamSelector";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { Label } from "@/components/ui/label";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { parseAsSafeString } from "@/lib/queryParamsParser";
import { getErrorMessage, useGetBudgetsQuery, useGetBudgetProjectionQuery, useSnapshotBudgetsNowMutation } from "@/lib/store";
import type { Budget } from "@/lib/types/governance";
import { formatUSDSummary } from "@/lib/utils/currency";
import { isBudgetSnapshotStale, localizeBudgetForecastError, localizeBudgetProjectionReason } from "@/lib/utils/reportMessages";
import { Link } from "@tanstack/react-router";
import { Coins, RefreshCw, TrendingDown, TrendingUp } from "lucide-react";
import { useQueryStates } from "nuqs";
import { useMemo, useState } from "react";
import { useTranslation } from "react-i18next";
import { toast } from "sonner";

const BUDGET_OWNER_TYPES = ["team", "virtual_key", "customer", "model_config", "provider_config", "unassigned"] as const;

function formatCost(n: number | undefined): string {
	return formatUSDSummary(n);
}

function formatPercent(n: number | undefined): string {
	if (n === undefined || n === null) return "—";
	return `${n.toFixed(1)}%`;
}

const dateFormatter = new Intl.DateTimeFormat(undefined, {
	year: "numeric",
	month: "short",
	day: "2-digit",
	hour: "2-digit",
	minute: "2-digit",
});

const riskVariant: Record<string, "default" | "secondary" | "destructive" | "outline" | "success" | "warning"> = {
	low: "success",
	medium: "warning",
	high: "destructive",
	unknown: "secondary",
};

function budgetOwnerType(budget: Budget): string {
	if (budget.owner_type && budget.owner_type.trim() !== "") return budget.owner_type;
	if (budget.team_id) return "team";
	if (budget.virtual_key_id) return "virtual_key";
	if (budget.customer_id) return "customer";
	return budget.scope && budget.scope.trim() !== "" ? budget.scope : "unassigned";
}

function budgetOwnerID(budget: Budget): string {
	return budget.owner_id || budget.team_id || budget.virtual_key_id || budget.customer_id || "";
}

function alertScopeForBudgetOwner(ownerType: string): string | null {
	switch (ownerType) {
		case "team":
		case "virtual_key":
		case "customer":
		case "user":
			return ownerType;
		case "model_config":
			return "model";
		default:
			return null;
	}
}

// BudgetProjectionRow — renders a single budget's projection. The query
// is enabled only when the budget id is known, so budgets with no
// projection endpoint data still render the used/max + risk fallback.
function BudgetProjectionRow({ budget }: { budget: Budget }) {
	const { t } = useTranslation("reports");
	const budgetId = budget.id;
	const { data, isLoading, isError, error } = useGetBudgetProjectionQuery(budgetId);
	const ownerType = budgetOwnerType(budget);
	const ownerID = budgetOwnerID(budget);
	const ownerLabel = budget.owner_name?.trim() || ownerID || t("budgetForecast.owner_unassigned");

	if (isLoading) {
		return (
			<Card>
				<CardContent className="flex items-center gap-2 py-4">
					<RefreshCw className="text-muted-foreground h-4 w-4 animate-spin" />
					<span className="text-muted-foreground text-sm">{t("loading")}</span>
				</CardContent>
			</Card>
		);
	}

	if (isError) {
		return (
			<Card>
				<CardContent className="py-4">
					<p className="text-destructive text-sm" data-testid={`budget-forecast-error-${budgetId}`}>
						<span title={getErrorMessage(error)}>{localizeBudgetForecastError(getErrorMessage(error), t)}</span>
					</p>
				</CardContent>
			</Card>
		);
	}

	if (!data) return null;

	// A missing risk level must never render as healthy green ("low").
	const risk = data.risk_level || data.projection?.risk_level || "unknown";
	const usagePct = data.usage_percent;
	const barWidth = Math.min(100, Math.max(0, usagePct));
	const barColor = usagePct >= 90 ? "bg-red-500" : usagePct >= 80 ? "bg-yellow-500" : "bg-green-500";

	return (
		<Card data-testid={`budget-forecast-row-${budgetId}`}>
			<CardHeader className="pb-2">
				<div className="flex items-start justify-between gap-2">
					<div className="min-w-0">
						<CardTitle className="flex items-center gap-2 text-sm">
							<Coins className="h-4 w-4 shrink-0" />
							<span className="truncate font-mono text-xs">{budgetId}</span>
						</CardTitle>
						<div className="mt-1 flex flex-wrap items-center gap-1.5">
							<Badge variant="outline" className="text-xs" data-testid={`budget-forecast-scope-${budgetId}`}>
								{t(`budgetForecast.owner_${ownerType}`)}
							</Badge>
							<span
								className="text-muted-foreground truncate text-xs"
								title={ownerID ? `${ownerType}: ${ownerID}` : undefined}
								data-testid={`budget-forecast-owner-${budgetId}`}
							>
								{ownerLabel}
							</span>
						</div>
					</div>
					<Badge variant={riskVariant[risk] ?? "secondary"} data-testid={`budget-forecast-risk-${budgetId}`}>
						{t(`cost.risk.${risk}`)}
					</Badge>
				</div>
			</CardHeader>
			<CardContent className="space-y-3">
				{/* Usage progress bar */}
				<div className="space-y-1">
					<div className="flex items-center justify-between text-xs">
						<span className="text-muted-foreground">{t("budgetForecast.usage")}</span>
						<span className="font-medium" data-testid={`budget-forecast-usage-${budgetId}`}>
							{formatPercent(usagePct)}
						</span>
					</div>
					<div className="bg-muted h-2 overflow-hidden rounded-full">
						<div className={`h-full rounded-full ${barColor}`} style={{ width: `${barWidth}%` }} />
					</div>
				</div>

				{/* Used / Max */}
				<div className="flex items-center justify-between text-sm">
					<span className="text-muted-foreground">{t("budgetForecast.used")}</span>
					<span className="font-medium">
						{formatCost(data.used_amount)} / {formatCost(data.max_amount)}
					</span>
				</div>

				{/* Projection */}
				{data.has_projection && data.projection ? (
					<div className="space-y-1 border-t pt-2">
						<div className="flex items-center justify-between text-sm">
							<span className="text-muted-foreground flex items-center gap-1">
								<TrendingUp className="h-3.5 w-3.5" />
								{t("budgetForecast.ratePerHour")}
							</span>
							<span className="font-medium" data-testid={`budget-forecast-rate-${budgetId}`}>
								{formatCost(data.projection.rate_per_hour)}/h
							</span>
						</div>
						{data.projection.hours_to_exhaustion !== undefined && (
							<div className="flex items-center justify-between text-sm">
								<span className="text-muted-foreground flex items-center gap-1">
									<TrendingDown className="h-3.5 w-3.5" />
									{t("budgetForecast.exhaustion")}
								</span>
								<span className="font-medium" data-testid={`budget-forecast-exhaustion-${budgetId}`}>
									{data.projection.hours_to_exhaustion <= 0
										? t("budgetForecast.exhausted")
										: data.projection.window_ends_at
											? dateFormatter.format(new Date(data.projection.window_ends_at))
											: `~${data.projection.hours_to_exhaustion.toFixed(0)}h`}
								</span>
							</div>
						)}
					</div>
				) : (
					<div className="border-t pt-2">
						<p className="text-muted-foreground text-xs" data-testid={`budget-forecast-no-projection-${budgetId}`}>
							{localizeBudgetProjectionReason(data.reason_code, data.reason, t)}
						</p>
					</div>
				)}

				<div className="flex flex-wrap items-center gap-2 border-t pt-2 text-xs" data-testid={`budget-forecast-freshness-${budgetId}`}>
					{data.sampled_at ? (
						<span className="text-muted-foreground" data-testid={`budget-forecast-sampled-${budgetId}`}>
							{t("budgetForecast.lastSampled")} {dateFormatter.format(new Date(data.sampled_at))}
						</span>
					) : (
						<span className="text-muted-foreground" data-testid={`budget-forecast-sampled-${budgetId}`}>
							{t("budgetForecast.neverSampled")}
						</span>
					)}
					{data.sample_count !== undefined && (
						<span className="text-muted-foreground" data-testid={`budget-forecast-samples-${budgetId}`}>
							{t("budgetForecast.sampleCount", { count: data.sample_count })}
						</span>
					)}
					{isBudgetSnapshotStale(data.sampled_at) && (
						<span className="text-amber-600 dark:text-amber-400" data-testid={`budget-forecast-stale-${budgetId}`}>
							{t("budgetForecast.staleWarning")}
						</span>
					)}
				</div>

				{(() => {
					const scopeType = alertScopeForBudgetOwner(ownerType);
					if (!scopeType || !ownerID) return null;
					return (
						<div className="flex flex-wrap items-center gap-3 text-xs">
							<Link
								to="/workspace/alerting/events"
								search={{ scope_type: scopeType, scope_id: ownerID }}
								className="text-primary hover:underline"
								data-testid={`budget-forecast-alerts-${budgetId}`}
							>
								{t("budgetForecast.viewLinkedAlerts")} →
							</Link>
							<Link
								to="/workspace/alerting"
								search={{ scope_type: scopeType, scope_id: ownerID }}
								className="text-primary hover:underline"
								data-testid={`budget-forecast-rules-${budgetId}`}
							>
								{t("budgetForecast.viewLinkedRules")} →
							</Link>
						</div>
					);
				})()}
			</CardContent>
		</Card>
	);
}

// /workspace/reports/budget-forecast — US17. Lists every budget and shows
// the predicted exhaustion time + risk level from
// GET /api/governance/budgets/{id}/projection (hourly budget_snapshots
// feed the linear-fit projection). Budgets with no snapshots degrade to
// used/max + risk only (has_projection=false).
export default function BudgetForecastView() {
	const { t } = useTranslation("reports");
	const { data, isLoading, isError, error, refetch, isFetching } = useGetBudgetsQuery();
	const [sampleBudgetsNow, { isLoading: isSampling }] = useSnapshotBudgetsNowMutation();
	const [sampleStatus, setSampleStatus] = useState<{ status: string; job_id: string } | null>(null);
	const [filters, setFilters] = useQueryStates({
		scope: parseAsSafeString.withDefault(""),
		team_id: parseAsSafeString.withDefault(""),
		budget_id: parseAsSafeString.withDefault(""),
	});

	const budgets = useMemo(() => data?.budgets ?? [], [data?.budgets]);
	const filteredBudgets = useMemo(
		() =>
			budgets.filter((budget) => {
				const ownerType = budgetOwnerType(budget);
				if (filters.budget_id && budget.id !== filters.budget_id) return false;
				if (filters.scope && ownerType !== filters.scope) return false;
				if (filters.team_id) {
					if (ownerType !== "team") return false;
					if (budgetOwnerID(budget) !== filters.team_id) return false;
				}
				return true;
			}),
		[budgets, filters.budget_id, filters.scope, filters.team_id],
	);

	const teamFallbackOption = useMemo(() => {
		if (!filters.team_id) return null;
		const matched = budgets.find((budget) => budgetOwnerType(budget) === "team" && budgetOwnerID(budget) === filters.team_id);
		if (!matched) return { value: filters.team_id, label: filters.team_id };
		return { value: filters.team_id, label: matched.owner_name?.trim() || filters.team_id };
	}, [budgets, filters.team_id]);

	const hasFilters = !!filters.scope || !!filters.team_id || !!filters.budget_id;
	const clearFilters = () => {
		void setFilters({ scope: null, team_id: null, budget_id: null });
	};

	const onSampleNow = async () => {
		try {
			const result = await sampleBudgetsNow().unwrap();
			setSampleStatus({ status: result.status, job_id: result.job_id });
			toast.success(t("budgetForecast.sampleQueued", { jobId: result.job_id }));
			void refetch();
		} catch {
			toast.error(t("budgetForecast.sampleFailed"));
		}
	};

	return (
		<div className="mx-auto max-w-5xl space-y-6 p-8" data-testid="budget-forecast">
			<header className="flex flex-wrap items-end justify-between gap-3">
				<div>
					<h1 className="text-foreground flex items-center gap-2 text-2xl font-semibold" data-testid="budget-forecast-title">
						<TrendingDown className="h-6 w-6" />
						{t("budgetForecast.title")}
					</h1>
					<p className="text-muted-foreground mt-1 text-sm">{t("budgetForecast.subtitle")}</p>
				</div>
				<div className="flex flex-wrap items-center gap-3">
					{sampleStatus && (
						<span className="text-muted-foreground text-xs" data-testid="budget-forecast-sample-status">
							{t("budgetForecast.sampleStatus", { status: sampleStatus.status })} · {sampleStatus.job_id}
						</span>
					)}
					<Button
						type="button"
						variant="outline"
						size="sm"
						onClick={() => void onSampleNow()}
						disabled={isSampling}
						data-testid="budget-forecast-sample-now"
					>
						<RefreshCw className={isSampling ? "mr-1 h-3.5 w-3.5 animate-spin" : "mr-1 h-3.5 w-3.5"} />
						{isSampling ? t("budgetForecast.sampling") : t("budgetForecast.sampleNow")}
					</Button>
					<button
						type="button"
						onClick={() => refetch()}
						className="text-muted-foreground hover:text-foreground flex items-center gap-1 text-sm"
						data-testid="budget-forecast-refresh"
					>
						<RefreshCw className={isFetching ? "h-4 w-4 animate-spin" : "h-4 w-4"} />
						{t("refresh")}
					</button>
				</div>
			</header>

			{isLoading && (
				<div className="flex min-h-[20vh] items-center justify-center" data-testid="budget-forecast-loading">
					<RefreshCw className="text-muted-foreground h-6 w-6 animate-spin" />
				</div>
			)}

			{isError && (
				<Card>
					<CardContent className="space-y-3 py-6">
						<p className="text-destructive text-sm" data-testid="budget-forecast-load-error">
							<span title={getErrorMessage(error)}>{localizeBudgetForecastError(getErrorMessage(error), t)}</span>
						</p>
						<Button type="button" variant="outline" size="sm" onClick={() => refetch()} data-testid="budget-forecast-retry">
							<RefreshCw className="mr-1.5 h-3.5 w-3.5" />
							{t("retry")}
						</Button>
					</CardContent>
				</Card>
			)}

			{!isLoading && !isError && budgets.length === 0 && (
				<Card>
					<CardContent className="py-6">
						<p className="text-muted-foreground text-sm" data-testid="budget-forecast-empty">
							{t("budgetForecast.empty")}
						</p>
					</CardContent>
				</Card>
			)}

			{!isLoading && !isError && budgets.length > 0 && (
				<>
					<Card data-testid="budget-forecast-filters">
						<CardContent className="flex flex-wrap items-end gap-3 py-4">
							<div className="space-y-1.5">
								<Label>{t("budgetForecast.filterScope")}</Label>
								<Select value={filters.scope || "all"} onValueChange={(v) => void setFilters({ scope: v === "all" ? null : v })}>
									<SelectTrigger className="w-44" data-testid="budget-forecast-filter-scope">
										<SelectValue />
									</SelectTrigger>
									<SelectContent>
										<SelectItem value="all">{t("budgetForecast.filterAll")}</SelectItem>
										{BUDGET_OWNER_TYPES.map((type) => (
											<SelectItem key={type} value={type}>
												{t(`budgetForecast.owner_${type}`)}
											</SelectItem>
										))}
									</SelectContent>
								</Select>
							</div>
							<div className="space-y-1.5">
								<Label>{t("budgetForecast.filterTeam")}</Label>
								<div data-testid="budget-forecast-filter-team">
									<TeamSelector
										value={filters.team_id}
										onChange={(value) => void setFilters({ team_id: value || null })}
										placeholder={t("budgetForecast.filterTeamPlaceholder")}
										fallbackOption={teamFallbackOption}
									/>
								</div>
							</div>
							{hasFilters && (
								<Button variant="ghost" size="sm" onClick={clearFilters} data-testid="budget-forecast-clear-filters">
									{t("clearFilters")}
								</Button>
							)}
						</CardContent>
					</Card>

					{filteredBudgets.length === 0 ? (
						<Card>
							<CardContent className="py-6">
								<p className="text-muted-foreground text-sm" data-testid="budget-forecast-filtered-empty">
									{t("budgetForecast.filteredEmpty")}
								</p>
							</CardContent>
						</Card>
					) : (
						<div className="grid grid-cols-1 gap-4 md:grid-cols-2" data-testid="budget-forecast-grid">
							{filteredBudgets.map((b) => (
								<BudgetProjectionRow key={b.id} budget={b} />
							))}
						</div>
					)}
				</>
			)}

			<Card>
				<CardHeader>
					<CardTitle className="text-sm">{t("budgetForecast.notesTitle")}</CardTitle>
				</CardHeader>
				<CardContent className="space-y-1">
					<p className="text-muted-foreground text-xs">{t("budgetForecast.note1")}</p>
					<p className="text-muted-foreground text-xs">{t("budgetForecast.note2")}</p>
				</CardContent>
			</Card>
		</div>
	);
}