import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader } from "@/components/ui/card";
import { Progress } from "@/components/ui/progress";
import { Table, TableBody, TableCaption, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { useGetCostByMemberQuery, useListTeamMembersQuery } from "@/lib/store";
import type { TeamMember } from "@/lib/store/apis/teamsApi";
import { formatUSDSummary } from "@/lib/utils/currency";
import { formatCompactNumber, formatTokensAdaptive } from "@/lib/utils/numbers";
import { Link } from "@tanstack/react-router";
import { ArrowRight, ChevronDown, ChevronUp, Users } from "lucide-react";
import { useMemo, useState } from "react";
import { useTranslation } from "react-i18next";
import { TeamSectionEmptyState, TeamSectionErrorState, TeamSectionSkeleton } from "./teamSectionStates";

interface UsageRow {
	id: string;
	name?: string;
	requests?: number;
	tokens?: number;
	cost?: number;
}

interface MergedUsageRow {
	userID: string;
	displayName: string;
	email?: string;
	role?: string;
	requests: number;
	tokens: number;
	cost: number;
	sharePct: number;
	isFormer: boolean;
}

// Start of the current calendar month in UTC. The report handler defaults to a
// trailing 30-day window; a month-scoped card must say so explicitly instead of
// silently showing "the last 30 days" under a "this month" heading.
function currentMonthStartISO(): string {
	const now = new Date();
	return new Date(Date.UTC(now.getUTCFullYear(), now.getUTCMonth(), 1)).toISOString();
}

function hasUsage(row: MergedUsageRow): boolean {
	return row.requests > 0 || row.tokens > 0 || row.cost > 0;
}

// TeamMemberUsageSection — per-member request/token/spend rollup for the current
// month. The cost report is keyed by user_id only and its `name` is deliberately
// blank (logs.user_name is not populated), so display names come from the team
// roster. Usage rows with no roster match are members who have left the team but
// still have historical spend: they are kept, not dropped, and grouped apart.
export default function TeamMemberUsageSection({ teamId }: { teamId: string }) {
	const { t } = useTranslation("governance-ui");
	const { data: membersData } = useListTeamMembersQuery(teamId);
	const { data: costData, isLoading, isError, refetch } = useGetCostByMemberQuery({ teamId, start: currentMonthStartISO() });
	const [showZeroUsage, setShowZeroUsage] = useState(false);

	const members = membersData?.members ?? [];
	const rosterByUserID = useMemo(() => {
		const map = new Map<string, TeamMember>();
		for (const member of members) map.set(member.user_id, member);
		return map;
	}, [members]);

	const { current, former } = useMemo(() => {
		const rows: UsageRow[] = costData?.rows ?? [];
		const totalCost = rows.reduce((sum, row) => sum + (row.cost ?? 0), 0);
		const usageByUserID = new Map<string, UsageRow>();
		for (const row of rows) usageByUserID.set(row.id, row);

		const share = (cost: number) => (totalCost > 0 ? (cost / totalCost) * 100 : 0);

		const currentRows: MergedUsageRow[] = members.map((member) => {
			const usage = usageByUserID.get(member.user_id);
			const cost = usage?.cost ?? 0;
			return {
				userID: member.user_id,
				displayName: member.display_name || member.email || member.user_id,
				email: member.email,
				role: member.role_in_team,
				requests: usage?.requests ?? 0,
				tokens: usage?.tokens ?? 0,
				cost,
				sharePct: share(cost),
				isFormer: false,
			};
		});
		currentRows.sort((a, b) => b.cost - a.cost || a.displayName.localeCompare(b.displayName));

		const formerRows: MergedUsageRow[] = rows
			// "unassigned" is the ranking bucket for traffic with no user id, not
			// a person who left; showing it as a former member would be wrong.
			.filter((row) => row.id !== "unassigned" && !rosterByUserID.has(row.id))
			.map((row) => {
				const cost = row.cost ?? 0;
				return {
					userID: row.id,
					displayName: row.name || row.id,
					role: undefined,
					requests: row.requests ?? 0,
					tokens: row.tokens ?? 0,
					cost,
					sharePct: share(cost),
					isFormer: true,
				};
			});
		formerRows.sort((a, b) => b.cost - a.cost);

		return { current: currentRows, former: formerRows };
	}, [members, costData, rosterByUserID]);

	const activeCurrent = useMemo(() => current.filter(hasUsage), [current]);
	const zeroUsageCurrent = useMemo(() => current.filter((row) => !hasUsage(row)), [current]);
	const hasAnyUsage = activeCurrent.length > 0 || former.length > 0;

	return (
		<Card data-testid="team-member-usage">
			<CardHeader>
				<div className="flex flex-wrap items-start justify-between gap-3">
					<div className="min-w-0 space-y-1">
						<h2 className="flex items-center gap-2 text-base leading-none font-semibold">
							<Users className="h-4 w-4" />
							{t("teams.memberUsage.title")}
						</h2>
						<CardDescription>{t("teams.memberUsage.description")}</CardDescription>
					</div>
					<Button asChild variant="outline" size="sm" data-testid="team-member-usage-view-logs">
						<Link to="/workspace/logs" search={{ team_ids: [teamId] }}>
							{t("teams.memberUsage.viewFullUsage")}
							<ArrowRight className="h-3 w-3" />
						</Link>
					</Button>
				</div>
				<details className="border-border rounded-sm border px-3 py-2" data-testid="team-member-usage-calculation">
					<summary className="text-muted-foreground cursor-pointer text-sm font-medium">
						{t("teams.memberUsage.calculationSummary")}
					</summary>
					<div className="mt-2 space-y-1">
						<p className="text-muted-foreground text-sm" data-testid="team-member-usage-window-note">
							{t("teams.memberUsage.windowNote")}
						</p>
						<p className="text-muted-foreground text-sm" data-testid="team-member-usage-actual-boundary">
							{t("teams.memberUsage.actualCostBoundary")}
						</p>
					</div>
				</details>
			</CardHeader>
			<CardContent>
				{isError ? (
					<TeamSectionErrorState
						testId="team-member-usage-unavailable"
						message={t("teams.memberUsage.unavailable")}
						onRetry={() => void refetch?.()}
						retryTestId="team-member-usage-retry"
					/>
				) : isLoading && !costData ? (
					<TeamSectionSkeleton rows={3} testId="team-member-usage-loading" />
				) : !hasAnyUsage ? (
					<TeamSectionEmptyState
						testId="team-member-usage-empty"
						title={t("teams.memberUsage.empty")}
						action={
							<Button asChild variant="outline" size="sm" data-testid="team-member-usage-empty-logs">
								<Link to="/workspace/logs" search={{ team_ids: [teamId] }}>
									{t("teams.memberUsage.viewFullUsage")}
									<ArrowRight className="h-3 w-3" />
								</Link>
							</Button>
						}
					/>
				) : (
					<div className="space-y-2">
						{zeroUsageCurrent.length > 0 && (
							<div className="flex justify-end">
								<Button
									type="button"
									variant="ghost"
									size="sm"
									onClick={() => setShowZeroUsage((value) => !value)}
									aria-expanded={showZeroUsage}
									data-testid="team-member-usage-zero-toggle"
								>
									{showZeroUsage ? <ChevronUp className="h-3.5 w-3.5" /> : <ChevronDown className="h-3.5 w-3.5" />}
									{showZeroUsage
										? t("teams.memberUsage.hideZeroMembers")
										: t("teams.memberUsage.showZeroMembers", { count: zeroUsageCurrent.length })}
								</Button>
							</div>
						)}
						<p className="text-muted-foreground text-xs md:hidden">{t("teams.tableScrollHint")}</p>
						<div className="border-border rounded-sm border">
							<Table>
								<TableCaption className="sr-only">{t("teams.memberUsage.title")}</TableCaption>
								<TableHeader>
									<TableRow>
										<TableHead>{t("teams.memberUsage.colMember")}</TableHead>
										<TableHead>{t("teams.col_role")}</TableHead>
										<TableHead className="text-right">{t("teams.memberUsage.colRequests")}</TableHead>
										<TableHead className="text-right">{t("teams.memberUsage.colTokens")}</TableHead>
										<TableHead className="text-right">{t("teams.memberUsage.colCost")}</TableHead>
										<TableHead className="w-40">{t("teams.memberUsage.colShare")}</TableHead>
									</TableRow>
								</TableHeader>
								<TableBody>
									{activeCurrent.map((row) => (
										<UsageTableRow key={row.userID} row={row} />
									))}
									{showZeroUsage && zeroUsageCurrent.map((row) => <UsageTableRow key={row.userID} row={row} />)}
									{former.length > 0 && (
										<TableRow data-testid="team-member-usage-former">
											<TableCell colSpan={6} className="bg-muted/40">
												<p className="text-sm font-medium">{t("teams.memberUsage.formerTitle")}</p>
												<p className="text-muted-foreground text-xs">{t("teams.memberUsage.formerHint")}</p>
											</TableCell>
										</TableRow>
									)}
									{former.map((row) => (
										<UsageTableRow key={row.userID} row={row} />
									))}
								</TableBody>
							</Table>
						</div>
					</div>
				)}
			</CardContent>
		</Card>
	);
}

function UsageTableRow({ row }: { row: MergedUsageRow }) {
	const { t } = useTranslation("governance-ui");
	return (
		<TableRow data-testid={`team-member-usage-row-${row.userID}`} className={row.isFormer ? "opacity-75" : undefined}>
			<TableCell>
				<div className="flex min-w-0 flex-col">
					<span className="truncate font-medium">{row.displayName}</span>
					{row.email && row.email !== row.displayName && <span className="text-muted-foreground truncate text-xs">{row.email}</span>}
				</div>
			</TableCell>
			<TableCell>
				{row.role ? (
					<Badge variant="outline">{t(`teams.role_${row.role}`, { defaultValue: row.role })}</Badge>
				) : (
					<span className="text-muted-foreground text-xs">{t("teams.memberUsage.formerRole")}</span>
				)}
			</TableCell>
			<TableCell className="text-right tabular-nums">{formatCompactNumber(row.requests)}</TableCell>
			<TableCell className="text-right tabular-nums">{formatTokensAdaptive(row.tokens)}</TableCell>
			<TableCell className="text-right tabular-nums">{formatUSDSummary(row.cost)}</TableCell>
			<TableCell>
				<div className="flex items-center gap-2">
					<Progress value={row.sharePct} className="h-1.5 flex-1" />
					<span className="text-muted-foreground w-12 text-right text-xs tabular-nums">{row.sharePct.toFixed(1)}%</span>
				</div>
			</TableCell>
		</TableRow>
	);
}