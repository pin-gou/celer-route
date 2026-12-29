import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader } from "@/components/ui/card";
import MultiBudgetLines, { type BudgetLineEntry } from "@/components/ui/multibudgets";
import NumberAndSelect from "@/components/ui/numberAndSelect";
import { Progress } from "@/components/ui/progress";
import { Sheet, SheetContent, SheetDescription, SheetFooter, SheetHeader, SheetTitle } from "@/components/ui/sheet";
import { Switch } from "@/components/ui/switch";
import { getResetDurationOptions, quarterStartMonthOptions, supportsCalendarAlignment } from "@/lib/constants/governance";
import { getErrorMessage, useUpdateTeamMutation } from "@/lib/store";
import type { Budget, RateLimit, Team } from "@/lib/types/governance";
import { parseResetPeriod } from "@/lib/utils/governance";
import { formatCurrencyNumber, formatCompactNumber } from "@/lib/utils/numbers";
import { Link } from "@tanstack/react-router";
import { BellRing, Info, Loader2, Pencil, TrendingDown, Wallet } from "lucide-react";
import { useEffect, useMemo, useState } from "react";
import { useTranslation } from "react-i18next";
import { toast } from "sonner";
import { TeamSectionEmptyState } from "./teamSectionStates";

// TeamBudgetSection — the team-wide spend/rate governance surface. The team
// CRUD handlers have accepted `budgets` / `rate_limit` since the governance
// rewrite, but the UI form never sent them, so teams were invisible to the
// budget engine. This block renders the persisted state and edits it through
// the same `PUT /governance/teams/{id}` reconciliation the API exposes.
//
// The editor reuses MultiBudgetLines (the virtual-key budget editor) instead of
// re-implementing the quarter/reset-config rules a second time.
export default function TeamBudgetSection({ team }: { team: Team }) {
	const { t } = useTranslation("governance-ui");
	const [open, setOpen] = useState(false);

	const budgets = team.budgets ?? [];
	const rateLimit = team.rate_limit;

	const hasAnyConfig = budgets.length > 0 || !!rateLimit;

	return (
		<Card data-testid="team-budget-section">
			<CardHeader>
				<div className="flex flex-wrap items-start justify-between gap-3">
					<div className="min-w-0 space-y-1">
						<h2 className="flex items-center gap-2 text-base leading-none font-semibold">
							<Wallet className="h-4 w-4" />
							{t("teams.budget.title")}
						</h2>
						<CardDescription>{t("teams.budget.description")}</CardDescription>
					</div>
					<Button size="sm" variant="outline" onClick={() => setOpen(true)} data-testid="team-budget-edit">
						<Pencil className="h-3.5 w-3.5" />
						{t("teams.budget.edit")}
					</Button>
				</div>
			</CardHeader>
			<CardContent className="space-y-4">
				<div className="border-border bg-muted/40 text-muted-foreground flex items-start gap-2 rounded-sm border px-3 py-2 text-sm">
					<Info className="mt-0.5 h-4 w-4 shrink-0" />
					<p data-testid="team-budget-actual-boundary">{t("teams.budget.actualCostBoundary")}</p>
				</div>
				{!hasAnyConfig ? (
					<TeamSectionEmptyState
						testId="team-budget-empty"
						title={t("teams.budget.empty")}
						description={t("teams.budget.emptyHint")}
						action={
							<Button size="sm" onClick={() => setOpen(true)} data-testid="team-budget-empty-edit">
								<Pencil className="h-3.5 w-3.5" />
								{t("teams.budget.edit")}
							</Button>
						}
					/>
				) : (
					<div className="space-y-4">
						{budgets.length > 0 && (
							<div className="space-y-2" data-testid="team-budget-list">
								{budgets.map((budget) => (
									<BudgetUsageRow key={budget.id} teamId={team.id} budget={budget} />
								))}
							</div>
						)}
						{rateLimit && <RateLimitUsage rateLimit={rateLimit} />}
					</div>
				)}
			</CardContent>

			{open && <TeamBudgetSheet team={team} open={open} onOpenChange={setOpen} />}
		</Card>
	);
}

function BudgetUsageRow({ teamId, budget }: { teamId: string; budget: Budget }) {
	const { t } = useTranslation("governance-ui");
	const pct = budget.max_limit > 0 ? Math.min(100, (budget.current_usage / budget.max_limit) * 100) : 0;
	const quarterStart = budget.reset_config?.quarter_start_month;
	const quarterStartLabel = quarterStart
		? quarterStartMonthOptions.find((option) => option.value === String(quarterStart))?.label
		: undefined;
	return (
		<div className="space-y-1" data-testid={`team-budget-row-${budget.id}`}>
			<div className="flex items-center justify-between gap-2 text-sm">
				<span className="font-medium">
					{t("teams.budget.periodLabel", { period: parseResetPeriod(budget.reset_duration, t) })}
					{budget.reset_duration.endsWith("Q") && quarterStartLabel
						? ` · ${t("teams.budget.quarterStart", { month: quarterStartLabel })}`
						: ""}
				</span>
				<span className="text-muted-foreground tabular-nums">
					{formatCurrencyNumber(budget.current_usage)} / {formatCurrencyNumber(budget.max_limit)}
				</span>
			</div>
			<Progress value={pct} className="h-1.5" />
			<div className="flex flex-wrap items-center gap-3 pt-0.5 text-xs">
				<Link
					to="/workspace/alerting/events"
					search={{ scope_type: "team", scope_id: teamId }}
					className="text-primary inline-flex items-center gap-1 hover:underline"
					data-testid={`team-budget-row-${budget.id}-alerts`}
				>
					<BellRing className="h-3 w-3" />
					{t("teams.budget.viewAlerts")}
				</Link>
				<Link
					to="/workspace/reports/budget-forecast"
					search={{ team_id: teamId, budget_id: budget.id }}
					className="text-primary inline-flex items-center gap-1 hover:underline"
					data-testid={`team-budget-row-${budget.id}-forecast`}
				>
					<TrendingDown className="h-3 w-3" />
					{t("teams.budget.viewForecast")}
				</Link>
			</div>
		</div>
	);
}

function RateLimitUsage({ rateLimit }: { rateLimit: RateLimit }) {
	const { t } = useTranslation("governance-ui");
	const rows: { key: string; label: string; used: number; max?: number }[] = [
		{
			key: "tokens",
			label: t("teams.budget.maxTokens"),
			used: rateLimit.token_current_usage,
			max: rateLimit.token_max_limit,
		},
		{
			key: "requests",
			label: t("teams.budget.maxRequests"),
			used: rateLimit.request_current_usage,
			max: rateLimit.request_max_limit,
		},
	].filter((row) => row.max !== undefined && row.max !== null);

	if (rows.length === 0) return null;

	return (
		<div className="space-y-2" data-testid="team-rate-limit-usage">
			{rows.map((row) => {
				const max = row.max ?? 0;
				const pct = max > 0 ? Math.min(100, (row.used / max) * 100) : 0;
				return (
					<div key={row.key} className="space-y-1" data-testid={`team-rate-limit-row-${row.key}`}>
						<div className="flex items-center justify-between gap-2 text-sm">
							<span className="font-medium">{row.label}</span>
							<span className="text-muted-foreground tabular-nums">
								{formatCompactNumber(row.used)} / {formatCompactNumber(max)}
							</span>
						</div>
						<Progress value={pct} className="h-1.5" />
					</div>
				);
			})}
		</div>
	);
}

function TeamBudgetSheet({ team, open, onOpenChange }: { team: Team; open: boolean; onOpenChange: (open: boolean) => void }) {
	const { t } = useTranslation("governance-ui");
	const [updateTeam, { isLoading }] = useUpdateTeamMutation();

	const [lines, setLines] = useState<BudgetLineEntry[]>([]);
	const [calendarAligned, setCalendarAligned] = useState(false);
	const [tokenMaxLimit, setTokenMaxLimit] = useState<number | undefined>(undefined);
	const [tokenResetDuration, setTokenResetDuration] = useState("1h");
	const [requestMaxLimit, setRequestMaxLimit] = useState<number | undefined>(undefined);
	const [requestResetDuration, setRequestResetDuration] = useState("1h");

	// Hydrate once per open (the sheet is mounted conditionally, so mount == open).
	useEffect(() => {
		setLines(
			(team.budgets ?? []).map((budget) => ({
				id: budget.id,
				max_limit: budget.max_limit,
				reset_duration: budget.reset_duration,
				reset_config: budget.reset_config,
			})),
		);
		setCalendarAligned(team.calendar_aligned ?? false);
		setTokenMaxLimit(team.rate_limit?.token_max_limit ?? undefined);
		setTokenResetDuration(team.rate_limit?.token_reset_duration || "1h");
		setRequestMaxLimit(team.rate_limit?.request_max_limit ?? undefined);
		setRequestResetDuration(team.rate_limit?.request_reset_duration || "1h");
	}, [team]);

	const resetDurationOptions = useMemo(() => getResetDurationOptions(t), [t]);

	const showCalendarAlignToggle = useMemo(() => {
		const budgetAlignable = lines.some((line) => line.max_limit !== undefined && supportsCalendarAlignment(line.reset_duration || "1M"));
		const rateAlignable =
			(tokenMaxLimit !== undefined && supportsCalendarAlignment(tokenResetDuration)) ||
			(requestMaxLimit !== undefined && supportsCalendarAlignment(requestResetDuration));
		return budgetAlignable || rateAlignable;
	}, [lines, tokenMaxLimit, tokenResetDuration, requestMaxLimit, requestResetDuration]);

	const onSave = async () => {
		const seen = new Set<string>();
		for (const line of lines) {
			if (line.max_limit === undefined || line.max_limit < 0) {
				toast.error(t("teams.budget.invalidBudget"));
				return;
			}
			if (seen.has(line.reset_duration)) {
				toast.error(t("multiBudget.duplicateDuration"));
				return;
			}
			seen.add(line.reset_duration);
		}

		const payload = {
			budgets: lines.map((line) => ({
				...(line.id && { id: line.id }),
				max_limit: line.max_limit ?? 0,
				reset_duration: line.reset_duration,
				...(line.reset_config && { reset_config: line.reset_config }),
			})),
			rate_limit: {
				token_max_limit: tokenMaxLimit ?? null,
				token_reset_duration: tokenMaxLimit !== undefined ? tokenResetDuration : null,
				request_max_limit: requestMaxLimit ?? null,
				request_reset_duration: requestMaxLimit !== undefined ? requestResetDuration : null,
			},
			calendar_aligned: showCalendarAlignToggle ? calendarAligned : false,
		};

		try {
			await updateTeam({ teamId: team.id, data: payload }).unwrap();
			toast.success(t("teams.budget.saveSuccess"));
			onOpenChange(false);
		} catch (e) {
			toast.error(getErrorMessage(e));
		}
	};

	return (
		<Sheet open={open} onOpenChange={onOpenChange}>
			<SheetContent className="w-full overflow-y-auto sm:max-w-lg" data-testid="team-budget-sheet">
				<SheetHeader>
					<SheetTitle>{t("teams.budget.sheetTitle")}</SheetTitle>
					<SheetDescription>{t("teams.budget.sheetDesc", { name: team.name })}</SheetDescription>
				</SheetHeader>
				<div className="space-y-5 px-4 pb-4">
					<MultiBudgetLines
						data-testid="team-budget-lines"
						label={t("multiBudget.budgetConfiguration")}
						lines={lines}
						onChange={setLines}
					/>

					<div className="space-y-4">
						<div className="text-sm font-medium">{t("teams.budget.rateLimitTitle")}</div>
						<NumberAndSelect
							id="team-token-max-limit"
							dataTestId="team-budget-token-limit"
							labelClassName="font-normal"
							label={t("teams.budget.maxTokens")}
							value={tokenMaxLimit}
							selectValue={tokenResetDuration || "1h"}
							onChangeNumber={setTokenMaxLimit}
							onChangeSelect={setTokenResetDuration}
							options={resetDurationOptions}
						/>
						<NumberAndSelect
							id="team-request-max-limit"
							dataTestId="team-budget-request-limit"
							labelClassName="font-normal"
							label={t("teams.budget.maxRequests")}
							value={requestMaxLimit}
							selectValue={requestResetDuration || "1h"}
							onChangeNumber={setRequestMaxLimit}
							onChangeSelect={setRequestResetDuration}
							options={resetDurationOptions}
						/>
					</div>

					{showCalendarAlignToggle && (
						<div className="flex items-center justify-between gap-4 rounded-sm border px-3 py-2">
							<div className="space-y-0.5">
								<p className="text-sm font-normal">{t("teams.budget.calendarAligned")}</p>
								<p id="team-budget-calendar-aligned-desc" className="text-muted-foreground text-sm">
									{t("teams.budget.calendarAlignedDesc")}
								</p>
							</div>
							<Switch
								checked={calendarAligned}
								onCheckedChange={setCalendarAligned}
								aria-label={t("teams.budget.calendarAligned")}
								aria-describedby="team-budget-calendar-aligned-desc"
								data-testid="team-budget-calendar-aligned"
							/>
						</div>
					)}
				</div>
				<SheetFooter className="px-4">
					<Button type="button" variant="ghost" onClick={() => onOpenChange(false)} data-testid="team-budget-cancel">
						{t("teams.cancel")}
					</Button>
					<Button type="button" onClick={onSave} isLoading={isLoading} data-testid="team-budget-save">
						{isLoading && <Loader2 className="mr-1 h-4 w-4 animate-spin" />}
						{t("teams.budget.save")}
					</Button>
				</SheetFooter>
			</SheetContent>
		</Sheet>
	);
}