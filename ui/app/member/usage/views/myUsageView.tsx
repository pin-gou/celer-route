import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { getBudgetResetDurationOptions } from "@/lib/constants/governance";
import { getErrorMessage, useMemberQuotaQuery, useMemberUsageQuery, useMemberVirtualKeysQuery } from "@/lib/store";
import { formatUSDSummary } from "@/lib/utils/currency";
import {
	Activity,
	BarChart3,
	CalendarClock,
	Coins,
	Gauge,
	KeyRound,
	MessageSquare,
	RefreshCw,
	TrendingUp,
	Users,
	Wallet,
} from "lucide-react";
import { useMemo } from "react";
import { useTranslation } from "react-i18next";

const dateFormatter = new Intl.DateTimeFormat(undefined, {
	year: "numeric",
	month: "short",
	day: "2-digit",
	hour: "2-digit",
	minute: "2-digit",
});

function formatNumber(n: number | undefined): string {
	if (n === undefined || n === null) return "—";
	return new Intl.NumberFormat().format(n);
}

function formatCost(n: number | undefined): string {
	return formatUSDSummary(n);
}

// /member/usage — shows the current month's usage for the
// logged-in member. Cost + token + request histograms are queried
// server-side filtered by the member's own VK IDs; when no VKs are
// assigned or the log store isn't configured, the cards render an
// empty state instead of erroring.
export default function MyUsageView() {
	const { t } = useTranslation("governance-ui");
	const { data, isLoading, isError, error, refetch, isFetching } = useMemberUsageQuery();
	const vks = useMemberVirtualKeysQuery();
	const vkCount = vks.data?.count ?? 0;

	const usage = data?.usage;
	const hasData = usage && (usage.request_count !== undefined || usage.total_cost !== undefined);

	return (
		<div className="mx-auto max-w-4xl space-y-6 p-8" data-testid="member-usage">
			<header className="flex flex-wrap items-end justify-between gap-3">
				<div>
					<h1 className="text-foreground flex items-center gap-2 text-2xl font-semibold" data-testid="member-usage-title">
						<Activity className="h-6 w-6" />
						{t("users.memberUsage.title")}
					</h1>
					<p className="text-muted-foreground mt-1 text-sm">{t("users.memberUsage.subtitle")}</p>
					<p className="text-muted-foreground mt-1 text-xs" data-testid="member-usage-window-note">
						{t("users.memberUsage.windowNote")}
					</p>
					<p className="text-muted-foreground mt-1 text-xs" data-testid="member-usage-actual-boundary">
						{t("users.memberUsage.actualBoundary")}
					</p>
				</div>
				<button
					type="button"
					onClick={() => refetch()}
					className="text-muted-foreground hover:text-foreground flex items-center gap-1 text-sm"
					data-testid="member-usage-refresh"
					aria-label={t("users.memberPortal.retry")}
				>
					<RefreshCw className={isFetching ? "h-4 w-4 animate-spin" : "h-4 w-4"} />
					{t("users.memberPortal.retry")}
				</button>
			</header>

			{isLoading ? (
				<div className="flex min-h-[20vh] items-center justify-center" data-testid="member-usage-loading">
					<RefreshCw className="text-muted-foreground h-5 w-5 animate-spin" />
				</div>
			) : isError || !data ? (
				<Card>
					<CardHeader>
						<CardTitle>{t("users.memberPortal.loadFailed")}</CardTitle>
						<CardDescription>{getErrorMessage(error)}</CardDescription>
					</CardHeader>
				</Card>
			) : (
				<>
					<div className="grid grid-cols-1 gap-4 sm:grid-cols-2 lg:grid-cols-4" data-testid="member-usage-grid">
						<Card>
							<CardHeader className="pb-2">
								<CardTitle className="flex items-center gap-2 text-sm">
									<KeyRound className="h-4 w-4" />
									{t("users.memberUsage.activeKeys")}
								</CardTitle>
								<CardDescription>{t("users.memberUsage.activeKeysHint")}</CardDescription>
							</CardHeader>
							<CardContent>
								<p className="text-3xl font-semibold" data-testid="member-usage-vk-count">
									{formatNumber(vkCount)}
								</p>
							</CardContent>
						</Card>

						<Card>
							<CardHeader className="pb-2">
								<CardTitle className="flex items-center gap-2 text-sm">
									<Coins className="h-4 w-4" />
									{t("users.memberUsage.totalCost")}
								</CardTitle>
								<CardDescription>{t("users.memberUsage.totalCostHint")}</CardDescription>
							</CardHeader>
							<CardContent>
								<p className="text-3xl font-semibold" data-testid="member-usage-total-cost">
									{hasData ? formatCost(usage.total_cost) : "—"}
								</p>
							</CardContent>
						</Card>

						<Card>
							<CardHeader className="pb-2">
								<CardTitle className="flex items-center gap-2 text-sm">
									<MessageSquare className="h-4 w-4" />
									{t("users.memberUsage.totalTokens")}
								</CardTitle>
								<CardDescription>{t("users.memberUsage.totalTokensHint")}</CardDescription>
							</CardHeader>
							<CardContent>
								<p className="text-3xl font-semibold" data-testid="member-usage-total-tokens">
									{hasData ? formatNumber(usage.total_tokens) : "—"}
								</p>
							</CardContent>
						</Card>

						<Card>
							<CardHeader className="pb-2">
								<CardTitle className="flex items-center gap-2 text-sm">
									<TrendingUp className="h-4 w-4" />
									{t("users.memberUsage.requestCount")}
								</CardTitle>
								<CardDescription>{t("users.memberUsage.requestCountHint")}</CardDescription>
							</CardHeader>
							<CardContent>
								<p className="text-3xl font-semibold" data-testid="member-usage-request-count">
									{hasData ? formatNumber(usage.request_count) : "—"}
								</p>
							</CardContent>
						</Card>
					</div>

					<MemberQuotaSection />

					<MemberTeamMemberQuotaSection />

					<MemberTeamBudgetSection />

					<Card>
						<CardHeader>
							<CardTitle className="flex items-center gap-2 text-base">
								<CalendarClock className="h-4 w-4" />
								{t("users.memberUsage.lastLogin")}
							</CardTitle>
							<CardDescription>{t("users.memberUsage.lastLoginHint")}</CardDescription>
						</CardHeader>
						<CardContent>
							<p className="text-base font-medium" data-testid="member-usage-last-login">
								{data.last_login_at ? dateFormatter.format(new Date(data.last_login_at)) : t("users.memberPortal.never")}
							</p>
						</CardContent>
					</Card>

					{hasData && usage.cost_buckets && usage.cost_buckets.length > 0 ? (
						<Card>
							<CardHeader>
								<CardTitle className="flex items-center gap-2 text-base" data-testid="member-usage-cost-chart">
									<BarChart3 className="h-4 w-4" />
									{t("users.memberUsage.costTrend")}
								</CardTitle>
								<CardDescription>
									{usage.period_start && usage.period_end && (
										<span className="flex items-center gap-1 text-xs">
											<CalendarClock className="h-3 w-3" />
											{dateFormatter.format(new Date(usage.period_start))} — {dateFormatter.format(new Date(usage.period_end))}
										</span>
									)}
								</CardDescription>
							</CardHeader>
							<CardContent>
								<div className="space-y-1" data-testid="member-usage-cost-bars">
									{usage.cost_buckets.slice(0, 30).map((bucket, i) => {
										const cost = bucket.total_cost ?? 0;
										const maxCost = Math.max(...usage.cost_buckets!.map((b) => b.total_cost ?? 0), 0.01);
										const widthPct = Math.max((cost / maxCost) * 100, 1);
										return (
											<div key={i} className="flex items-center gap-2 text-xs">
												<span className="text-muted-foreground w-24 shrink-0">{dateFormatter.format(new Date(bucket.timestamp))}</span>
												<div className="bg-primary/20 h-6 flex-1 overflow-hidden rounded" style={{ width: `${widthPct}%` }}>
													<div className="bg-primary h-full rounded" style={{ width: "100%" }} />
												</div>
												<span className="w-16 shrink-0 text-right tabular-nums">{formatCost(cost)}</span>
											</div>
										);
									})}
								</div>
							</CardContent>
						</Card>
					) : (
						<Card>
							<CardHeader>
								<CardTitle className="flex items-center gap-2 text-base">
									<BarChart3 className="h-4 w-4" />
									{t("users.memberUsage.histogram")}
								</CardTitle>
								<CardDescription>{t("users.memberUsage.histogramHint")}</CardDescription>
							</CardHeader>
							<CardContent>
								<p className="text-muted-foreground text-sm" data-testid="member-usage-histogram-empty">
									{t("users.memberUsage.histogramPlaceholder")}
								</p>
							</CardContent>
						</Card>
					)}

					<Card>
						<CardHeader>
							<CardTitle className="text-base">{t("users.memberUsage.detailTitle")}</CardTitle>
							<CardDescription>{t("users.memberUsage.detailDesc")}</CardDescription>
						</CardHeader>
						<CardContent className="text-muted-foreground text-sm">{t("users.memberUsage.detailFootnote")}</CardContent>
					</Card>
				</>
			)}
		</div>
	);
}

// MemberQuotaSection renders the member's own user-scoped quota waterline from
// GET /api/member/quota. Quotas are enforced by the governance resolver only on
// LLM inference (request.Model != ""), so the inference-only note is mandatory:
// an admin setting a limit here does not meter MCP tool calls.
function useBudgetDurationLabels() {
	const { t } = useTranslation("governance-ui");
	return useMemo(() => {
		const labels = new Map<string, string>();
		for (const option of getBudgetResetDurationOptions(t)) {
			labels.set(option.value, option.label);
		}
		return labels;
	}, [t]);
}

function MemberQuotaSection() {
	const { t } = useTranslation("governance-ui");
	const { data, isLoading, isError } = useMemberQuotaQuery();
	const durationLabels = useBudgetDurationLabels();

	const budgets = (data?.scopes ?? []).flatMap((scope) => scope.budgets ?? []);

	if (isLoading) {
		return (
			<Card data-testid="member-quota-section">
				<CardContent className="flex min-h-[10vh] items-center justify-center">
					<RefreshCw className="text-muted-foreground h-4 w-4 animate-spin" />
				</CardContent>
			</Card>
		);
	}
	if (isError) return null;

	return (
		<Card data-testid="member-quota-section">
			<CardHeader>
				<CardTitle className="flex items-center gap-2 text-base">
					<Wallet className="h-4 w-4" />
					{t("users.memberUsage.quotaTitle")}
				</CardTitle>
				<CardDescription>{t("users.memberUsage.quotaSubtitle")}</CardDescription>
			</CardHeader>
			<CardContent className="space-y-4">
				{budgets.length === 0 ? (
					<p className="text-muted-foreground text-sm" data-testid="member-quota-none">
						{t("users.memberUsage.quotaEmpty")}
					</p>
				) : (
					budgets.map((budget) => {
						const limit = budget.max_limit || 0;
						const used = budget.current_usage || 0;
						const pct = limit > 0 ? Math.min(100, (used / limit) * 100) : 0;
						return (
							<div key={budget.id} data-testid="member-quota-usage">
								<div className="flex items-center justify-between text-sm">
									<span className="font-medium tabular-nums">
										{formatCost(used)} / {formatCost(limit)}
									</span>
									<span className="text-muted-foreground text-xs">
										{durationLabels.get(budget.reset_duration) ?? budget.reset_duration}
									</span>
								</div>
								<div className="bg-muted mt-1 h-2 overflow-hidden rounded-full">
									<div className="bg-primary h-full rounded-full transition-all" style={{ width: `${pct}%` }} />
								</div>
							</div>
						);
					})
				)}
				<p className="text-muted-foreground text-xs">{t("teams.memberQuota.inferenceOnly")}</p>
			</CardContent>
		</Card>
	);
}
// MemberTeamMemberQuotaSection renders the member's D5 team-scoped quotas
// from GET /api/member/quota team_member_quotas. These apply only inside the
// named team and are AND-ed with the personal total and the team budget; no
// provider key metadata is ever present on this shape.
function MemberTeamMemberQuotaSection() {
	const { t } = useTranslation("governance-ui");
	const { data, isLoading, isError } = useMemberQuotaQuery();
	const durationLabels = useBudgetDurationLabels();
	const quotas = data?.team_member_quotas ?? [];

	if (isLoading) {
		return (
			<Card data-testid="member-team-member-quota-section">
				<CardContent className="flex min-h-[10vh] items-center justify-center">
					<RefreshCw className="text-muted-foreground h-4 w-4 animate-spin" />
				</CardContent>
			</Card>
		);
	}
	if (isError) return null;

	return (
		<Card data-testid="member-team-member-quota-section">
			<CardHeader>
				<CardTitle className="flex items-center gap-2 text-base">
					<Gauge className="h-4 w-4" />
					{t("users.memberUsage.teamMemberQuotaTitle")}
				</CardTitle>
				<CardDescription>{t("users.memberUsage.teamMemberQuotaSubtitle")}</CardDescription>
			</CardHeader>
			<CardContent className="space-y-4">
				{quotas.length === 0 ? (
					<p className="text-muted-foreground text-sm" data-testid="member-team-member-quota-none">
						{t("users.memberUsage.teamMemberQuotaEmpty")}
					</p>
				) : (
					quotas.map((quota) => {
						const limit = quota.max_limit || 0;
						const used = quota.current_usage || 0;
						const pct = limit > 0 ? Math.min(100, (used / limit) * 100) : 0;
						return (
							<div key={quota.quota_id || quota.team_id} data-testid={`member-team-member-quota-${quota.team_id}`}>
								<div className="mb-1 flex items-center justify-between text-sm">
									<span className="font-medium">{quota.team_name}</span>
									<span className="text-muted-foreground text-xs">{durationLabels.get(quota.reset_duration) ?? quota.reset_duration}</span>
								</div>
								<div className="flex items-center justify-between text-xs tabular-nums">
									<span className="font-medium">
										{formatCost(used)} / {formatCost(limit)}
									</span>
									<span className="text-muted-foreground">{Math.round(pct)}%</span>
								</div>
								<div className="bg-muted mt-1 h-2 overflow-hidden rounded-full">
									<div className="bg-primary h-full rounded-full transition-all" style={{ width: `${pct}%` }} />
								</div>
							</div>
						);
					})
				)}
				<p className="text-muted-foreground text-xs" data-testid="member-team-member-quota-note">
					{t("users.memberUsage.teamMemberQuotaNote")}
				</p>
			</CardContent>
		</Card>
	);
}

// MemberTeamBudgetSection renders the read-only waterline of each active
// team's shared budget from GET /api/member/quota team_scopes. The numbers are
// the team-level limits and the gateway's recorded current_usage — no
// provider key metadata, rate-limit changes, or request-path hooks live here.
// The 402/403 hint explains that a refused request can come from the team
// budget or the team model policy instead of the member's personal quota.
function MemberTeamBudgetSection() {
	const { t } = useTranslation("governance-ui");
	const { data, isLoading, isError } = useMemberQuotaQuery();
	const durationLabels = useBudgetDurationLabels();
	const teams = data?.team_scopes ?? [];

	if (isLoading) {
		return (
			<Card data-testid="member-team-budget-section">
				<CardContent className="flex min-h-[10vh] items-center justify-center">
					<RefreshCw className="text-muted-foreground h-4 w-4 animate-spin" />
				</CardContent>
			</Card>
		);
	}
	if (isError) return null;

	return (
		<Card data-testid="member-team-budget-section">
			<CardHeader>
				<CardTitle className="flex items-center gap-2 text-base">
					<Users className="h-4 w-4" />
					{t("users.memberUsage.teamBudgetTitle")}
				</CardTitle>
				<CardDescription>{t("users.memberUsage.teamBudgetSubtitle")}</CardDescription>
			</CardHeader>
			<CardContent className="space-y-4">
				{teams.length === 0 ? (
					<p className="text-muted-foreground text-sm" data-testid="member-team-budget-none">
						{t("users.memberUsage.teamBudgetEmpty")}
					</p>
				) : (
					teams.map((team) => {
						const budgets = team.budgets ?? [];
						return (
							<div key={team.team_id} className="space-y-3" data-testid={`member-team-budget-team-${team.team_id}`}>
								<p className="text-sm font-medium">{team.team_name}</p>
								{budgets.length === 0 ? (
									<p className="text-muted-foreground text-sm" data-testid={`member-team-budget-empty-${team.team_id}`}>
										{t("users.memberUsage.teamBudgetNoBudgets")}
									</p>
								) : (
									budgets.map((budget) => {
										const limit = budget.max_limit || 0;
										const used = budget.current_usage || 0;
										const pct = limit > 0 ? Math.min(100, (used / limit) * 100) : 0;
										return (
											<div key={budget.id} data-testid={`member-team-budget-${team.team_id}-${budget.id}`}>
												<div className="flex items-center justify-between text-sm">
													<span className="font-medium tabular-nums">
														{formatCost(used)} / {formatCost(limit)}
													</span>
													<span className="text-muted-foreground text-xs">
														{durationLabels.get(budget.reset_duration) ?? budget.reset_duration}
													</span>
												</div>
												<div className="bg-muted mt-1 h-2 overflow-hidden rounded-full">
													<div className="bg-primary h-full rounded-full transition-all" style={{ width: `${pct}%` }} />
												</div>
											</div>
										);
									})
								)}
							</div>
						);
					})
				)}
				<div className="space-y-1">
					<p className="text-muted-foreground text-xs" data-testid="member-team-budget-402-hint">
						{t("users.memberUsage.teamBudgetBlocked402Hint")}
					</p>
					<p className="text-muted-foreground text-xs" data-testid="member-team-budget-403-hint">
						{t("users.memberUsage.teamBudgetBlocked403Hint")}
					</p>
				</div>
			</CardContent>
		</Card>
	);
}