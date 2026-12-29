import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader } from "@/components/ui/card";
import { Progress } from "@/components/ui/progress";
import { Skeleton } from "@/components/ui/skeleton";
import {
	getErrorMessage,
	useGetCostByMemberQuery,
	useGetVirtualKeysQuery,
	useListAllKeyRequestsQuery,
	useListTeamInvitationsQuery,
	useListTeamMembersQuery,
	useListTeamModelPoliciesQuery,
	useListTeamPricingProfilesQuery,
} from "@/lib/store";
import type { Team } from "@/lib/types/governance";
import { formatUSDSummary } from "@/lib/utils/currency";
import { parseResetPeriod } from "@/lib/utils/governance";
import { formatCompactNumber, formatCurrencyNumber, formatTokensAdaptive } from "@/lib/utils/numbers";
import { Link } from "@tanstack/react-router";
import {
	AlertTriangle,
	ArrowRight,
	BellRing,
	CheckCircle2,
	Circle,
	ClipboardList,
	Coins,
	FileText,
	KeyRound,
	ScrollText,
	ShieldCheck,
	TrendingDown,
	UserPlus,
	Users,
	Wallet,
} from "lucide-react";
import { useMemo, type ReactNode } from "react";
import { useTranslation } from "react-i18next";

// Start of the current calendar month in UTC. Mirrors TeamMemberUsageSection
// so the summary card and the per-member table share one window.
function currentMonthStartISO(): string {
	const now = new Date();
	return new Date(Date.UTC(now.getUTCFullYear(), now.getUTCMonth(), 1)).toISOString();
}

type StepState = "done" | "pending" | "blocked" | "loading" | "error" | "optional";

interface ReadinessStep {
	id: string;
	titleKey: string;
	state: StepState;
	done: boolean;
	optional?: boolean;
	reasonKey: string;
	reasonParams?: Record<string, string | number>;
	actions?: ReactNode;
}

function budgetPercentage(usage: number, limit: number): number {
	return limit > 0 ? Math.min(100, (usage / limit) * 100) : 0;
}

interface TeamOverviewSectionProps {
	team: Team;
	teamId: string;
}

export default function TeamOverviewSection({ team, teamId }: TeamOverviewSectionProps) {
	const { t } = useTranslation("governance-ui");

	const membersQuery = useListTeamMembersQuery(teamId);
	const pendingInvitationsQuery = useListTeamInvitationsQuery({ teamID: teamId, status: "pending" });
	const allInvitationsQuery = useListTeamInvitationsQuery({ teamID: teamId });
	const pendingKeyRequestsQuery = useListAllKeyRequestsQuery({ team_id: teamId, status: "pending", limit: 1 });
	const usageQuery = useGetCostByMemberQuery({ teamId, start: currentMonthStartISO() });
	const sharedKeysQuery = useGetVirtualKeysQuery({ team_id: teamId, limit: 100 });
	const modelPoliciesQuery = useListTeamModelPoliciesQuery(teamId);
	const pricingProfilesQuery = useListTeamPricingProfilesQuery();

	const members = membersQuery.data?.members ?? [];
	const activeMemberCount = members.filter((member) => member.status === "active").length;
	const invitedMemberCount = members.filter((member) => member.status === "invited").length;

	const pendingInvitationCount = pendingInvitationsQuery.data?.total ?? pendingInvitationsQuery.data?.invitations?.length ?? 0;
	const allInvitationCount = allInvitationsQuery.data?.total ?? allInvitationsQuery.data?.invitations?.length ?? 0;
	const pendingRequestCount = pendingKeyRequestsQuery.data?.total ?? pendingKeyRequestsQuery.data?.key_requests?.length ?? 0;

	const usageSummary = useMemo(() => {
		const rows = usageQuery.data?.rows ?? [];
		return rows.reduce(
			(acc, row) => {
				acc.requests += row.requests ?? 0;
				acc.tokens += row.tokens ?? 0;
				acc.cost += row.cost ?? 0;
				return acc;
			},
			{ requests: 0, tokens: 0, cost: 0 },
		);
	}, [usageQuery.data]);

	const sharedKeys = (sharedKeysQuery.data?.virtual_keys ?? []).filter((vk) => vk.team_id === teamId && !vk.user_id);
	const sharedKeysCount = sharedKeys.length;
	const modelPoliciesCount = modelPoliciesQuery.data?.length ?? 0;
	const pricingProfile = (pricingProfilesQuery.data?.rows ?? []).find((row) => row.team_id === teamId) ?? null;

	const budgets = team.budgets ?? [];
	const rateLimit = team.rate_limit;
	const hasBudgetConfig = budgets.length > 0 || !!rateLimit;

	const sharedKeysMissing = !sharedKeysQuery.isLoading && !sharedKeysQuery.isError && sharedKeysCount === 0;
	const sharedKeysError = sharedKeysQuery.isError;
	const sharedKeysReady = !sharedKeysQuery.isLoading && !sharedKeysQuery.isError && sharedKeysCount > 0;

	const membersLoading = membersQuery.isLoading || allInvitationsQuery.isLoading;
	const membersError = membersQuery.isError || allInvitationsQuery.isError;
	const membersReady = !membersLoading && !membersError && activeMemberCount > 0 && allInvitationCount > 0;

	const policiesLoading = modelPoliciesQuery.isLoading;
	const policiesError = modelPoliciesQuery.isError;
	const policiesReady = !policiesLoading && !policiesError && modelPoliciesCount > 0;

	const pricingLoading = pricingProfilesQuery.isLoading;
	const pricingError = pricingProfilesQuery.isError;
	const pricingReady = !pricingLoading && !pricingError && !!pricingProfile;

	const requiredDoneCount = [sharedKeysReady, membersReady, policiesReady, hasBudgetConfig].filter(Boolean).length;
	const allRequiredReady = requiredDoneCount === 4;

	const isNewEmptyTeam =
		!membersQuery.isLoading &&
		!membersQuery.isError &&
		!pendingInvitationsQuery.isLoading &&
		!pendingInvitationsQuery.isError &&
		!allInvitationsQuery.isLoading &&
		!allInvitationsQuery.isError &&
		!usageQuery.isLoading &&
		!usageQuery.isError &&
		!sharedKeysQuery.isLoading &&
		!sharedKeysQuery.isError &&
		!modelPoliciesQuery.isLoading &&
		!modelPoliciesQuery.isError &&
		!pricingProfilesQuery.isLoading &&
		!pricingProfilesQuery.isError &&
		activeMemberCount === 0 &&
		invitedMemberCount === 0 &&
		pendingInvitationCount === 0 &&
		pendingRequestCount === 0 &&
		usageSummary.requests === 0 &&
		usageSummary.cost === 0 &&
		!hasBudgetConfig &&
		sharedKeysCount === 0 &&
		modelPoliciesCount === 0 &&
		!pricingProfile;

	const createSharedKeyLink = (testId: string, variant: "default" | "outline" = "default") => (
		<Button asChild size="sm" variant={variant} data-testid={testId}>
			<Link to="/workspace/config/api-keys" search={{ create: "1", owner: "team", team_id: teamId, scope_team_id: teamId }}>
				{t("teams.overview.blocker.create")}
				<ArrowRight className="h-3 w-3" />
			</Link>
		</Button>
	);

	const sharedKeysOpenTabLink = (testId: string) => (
		<Button asChild size="sm" variant="outline" data-testid={testId}>
			<Link to="/workspace/governance/teams/$teamId" params={{ teamId }} search={{ tab: "shared-keys" }}>
				{t("teams.overview.blocker.openTab")}
			</Link>
		</Button>
	);

	const sharedKeysStep = (): ReadinessStep => {
		if (sharedKeysQuery.isLoading) {
			return {
				id: "shared-keys",
				titleKey: "teams.overview.readiness.sharedKeysTitle",
				state: "loading",
				done: false,
				reasonKey: "teams.overview.readiness.sharedKeysLoading",
			};
		}
		if (sharedKeysError) {
			return {
				id: "shared-keys",
				titleKey: "teams.overview.readiness.sharedKeysTitle",
				state: "error",
				done: false,
				reasonKey: "teams.overview.readiness.sharedKeysError",
				actions: sharedKeysOpenTabLink("team-readiness-shared-key-tab"),
			};
		}
		if (sharedKeysMissing) {
			return {
				id: "shared-keys",
				titleKey: "teams.overview.readiness.sharedKeysTitle",
				state: "blocked",
				done: false,
				reasonKey: "teams.overview.readiness.sharedKeysBlocked",
				actions: (
					<div className="flex flex-wrap items-center gap-2">
						{createSharedKeyLink("team-readiness-shared-key-create", "outline")}
						{sharedKeysOpenTabLink("team-readiness-shared-key-tab")}
					</div>
				),
			};
		}
		return {
			id: "shared-keys",
			titleKey: "teams.overview.readiness.sharedKeysTitle",
			state: "done",
			done: true,
			reasonKey: "teams.overview.readiness.sharedKeysReady",
			reasonParams: { count: sharedKeysCount },
		};
	};

	const membersStep = (): ReadinessStep => {
		if (membersLoading) {
			return {
				id: "members",
				titleKey: "teams.overview.readiness.membersTitle",
				state: "loading",
				done: false,
				reasonKey: "teams.overview.readiness.membersLoading",
			};
		}
		if (membersError) {
			return {
				id: "members",
				titleKey: "teams.overview.readiness.membersTitle",
				state: "error",
				done: false,
				reasonKey: "teams.overview.readiness.membersError",
				actions: (
					<Button asChild size="sm" variant="outline" data-testid="team-readiness-members-link">
						<Link to="/workspace/governance/teams/$teamId/members" params={{ teamId }}>
							{t("teams.overview.readiness.membersInvite")}
						</Link>
					</Button>
				),
			};
		}
		if (membersReady) {
			return {
				id: "members",
				titleKey: "teams.overview.readiness.membersTitle",
				state: "done",
				done: true,
				reasonKey: "teams.overview.readiness.membersDone",
				reasonParams: { active: activeMemberCount, invitations: allInvitationCount },
			};
		}
		return {
			id: "members",
			titleKey: "teams.overview.readiness.membersTitle",
			state: "pending",
			done: false,
			reasonKey: activeMemberCount === 0 ? "teams.overview.readiness.membersNoActive" : "teams.overview.readiness.membersNoInvitations",
			actions: (
				<Button asChild size="sm" variant="outline" data-testid="team-readiness-members-link">
					<Link to="/workspace/governance/teams/$teamId/members" params={{ teamId }}>
						{t("teams.overview.readiness.membersInvite")}
						<ArrowRight className="h-3 w-3" />
					</Link>
				</Button>
			),
		};
	};

	const modelPoliciesStep = (): ReadinessStep => {
		if (policiesLoading) {
			return {
				id: "model-policies",
				titleKey: "teams.overview.readiness.modelPoliciesTitle",
				state: "loading",
				done: false,
				reasonKey: "teams.overview.readiness.modelPoliciesLoading",
			};
		}
		if (policiesError) {
			return {
				id: "model-policies",
				titleKey: "teams.overview.readiness.modelPoliciesTitle",
				state: "error",
				done: false,
				reasonKey: "teams.overview.readiness.modelPoliciesError",
				actions: (
					<Button asChild size="sm" variant="outline" data-testid="team-readiness-model-policies-link">
						<Link to="/workspace/governance/teams/$teamId" params={{ teamId }} search={{ tab: "model-policies" }}>
							{t("teams.overview.readiness.modelPoliciesAction")}
						</Link>
					</Button>
				),
			};
		}
		if (policiesReady) {
			return {
				id: "model-policies",
				titleKey: "teams.overview.readiness.modelPoliciesTitle",
				state: "done",
				done: true,
				reasonKey: "teams.overview.readiness.modelPoliciesDone",
				reasonParams: { count: modelPoliciesCount },
			};
		}
		return {
			id: "model-policies",
			titleKey: "teams.overview.readiness.modelPoliciesTitle",
			state: "pending",
			done: false,
			reasonKey: "teams.overview.readiness.modelPoliciesPending",
			actions: (
				<Button asChild size="sm" variant="outline" data-testid="team-readiness-model-policies-link">
					<Link to="/workspace/governance/teams/$teamId" params={{ teamId }} search={{ tab: "model-policies" }}>
						{t("teams.overview.readiness.modelPoliciesAction")}
						<ArrowRight className="h-3 w-3" />
					</Link>
				</Button>
			),
		};
	};

	const budgetStep = (): ReadinessStep => {
		if (hasBudgetConfig) {
			return {
				id: "budget",
				titleKey: "teams.overview.readiness.budgetTitle",
				state: "done",
				done: true,
				reasonKey: "teams.overview.readiness.budgetDone",
			};
		}
		return {
			id: "budget",
			titleKey: "teams.overview.readiness.budgetTitle",
			state: "pending",
			done: false,
			reasonKey: "teams.overview.readiness.budgetPending",
			actions: (
				<Button asChild size="sm" variant="outline" data-testid="team-readiness-budget-link">
					<Link to="/workspace/governance/teams/$teamId" params={{ teamId }} search={{ tab: "budget" }}>
						{t("teams.overview.readiness.budgetAction")}
						<ArrowRight className="h-3 w-3" />
					</Link>
				</Button>
			),
		};
	};

	const pricingProfileStep = (): ReadinessStep => {
		if (pricingLoading) {
			return {
				id: "pricing-profile",
				titleKey: "teams.overview.readiness.pricingProfileTitle",
				state: "loading",
				done: false,
				optional: true,
				reasonKey: "teams.overview.readiness.loading",
			};
		}
		if (pricingError) {
			return {
				id: "pricing-profile",
				titleKey: "teams.overview.readiness.pricingProfileTitle",
				state: "error",
				done: false,
				optional: true,
				reasonKey: "teams.overview.readiness.error",
				actions: (
					<Button asChild size="sm" variant="outline" data-testid="team-readiness-pricing-profile-link">
						<Link to="/workspace/governance/teams/$teamId" params={{ teamId }} search={{ tab: "pricing-profile" }}>
							{t("teams.overview.readiness.pricingProfileAction")}
						</Link>
					</Button>
				),
			};
		}
		if (pricingReady) {
			return {
				id: "pricing-profile",
				titleKey: "teams.overview.readiness.pricingProfileTitle",
				state: "done",
				done: true,
				optional: true,
				reasonKey: "teams.overview.readiness.pricingProfileDone",
			};
		}
		return {
			id: "pricing-profile",
			titleKey: "teams.overview.readiness.pricingProfileTitle",
			state: "optional",
			done: false,
			optional: true,
			reasonKey: "teams.overview.readiness.pricingProfilePending",
			actions: (
				<Button asChild size="sm" variant="outline" data-testid="team-readiness-pricing-profile-link">
					<Link to="/workspace/governance/teams/$teamId" params={{ teamId }} search={{ tab: "pricing-profile" }}>
						{t("teams.overview.readiness.pricingProfileAction")}
					</Link>
				</Button>
			),
		};
	};

	const steps: ReadinessStep[] = [sharedKeysStep(), membersStep(), modelPoliciesStep(), budgetStep(), pricingProfileStep()];
	const openRequiredSteps = steps.filter((step) => !step.optional && !step.done);
	const openOptionalSteps = steps.filter((step) => step.optional && !step.done);
	const completedSteps = steps.filter((step) => step.done);
	const openSteps = [...openRequiredSteps, ...openOptionalSteps];

	const renderStepIcon = (step: ReadinessStep) => {
		if (step.state === "loading") return <Skeleton className="h-4 w-4 rounded-full" aria-hidden="true" />;
		if (step.state === "blocked" || step.state === "error") return <AlertTriangle className="h-4 w-4 text-amber-600" />;
		if (step.optional) return <Circle className="text-muted-foreground h-4 w-4" />;
		return <Circle className="text-muted-foreground h-4 w-4" />;
	};

	const stepTestId = (step: ReadinessStep) => `team-readiness-item-${step.id}`;
	const metricLinkClass =
		"block h-full rounded-sm focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring focus-visible:ring-offset-2";

	return (
		<div className="space-y-6" data-testid="team-overview">
			<h2 className="sr-only">{t("teams.tabs.overview")}</h2>
			{sharedKeysMissing && (
				<div
					className="rounded-md border border-amber-500/50 bg-amber-500/10 p-4"
					data-testid="team-overview-shared-keys-blocker"
					role="alert"
				>
					<div className="flex flex-wrap items-start justify-between gap-3">
						<div className="flex min-w-0 items-start gap-2">
							<AlertTriangle className="mt-0.5 h-5 w-5 shrink-0 text-amber-600" />
							<div className="space-y-1">
								<h2 className="text-foreground text-sm font-semibold">{t("teams.overview.blocker.title")}</h2>
								<p className="text-muted-foreground text-sm">{t("teams.overview.blocker.desc")}</p>
							</div>
						</div>
						<div className="flex flex-wrap items-center gap-2">
							{createSharedKeyLink("team-overview-create-shared-key")}
							{sharedKeysOpenTabLink("team-overview-open-shared-keys-tab")}
						</div>
					</div>
				</div>
			)}

			{sharedKeysError && (
				<div
					role="alert"
					className="rounded-md border border-amber-500/40 bg-amber-500/5 p-3"
					data-testid="team-overview-shared-keys-check-error"
				>
					<div className="flex flex-wrap items-center justify-between gap-2">
						<div className="flex items-start gap-2">
							<AlertTriangle className="mt-0.5 h-4 w-4 shrink-0 text-amber-600" />
							<div className="space-y-1">
								<p className="text-sm font-medium">{t("teams.overview.blocker.errorTitle")}</p>
								<p className="text-muted-foreground text-sm">{t("teams.overview.blocker.errorDesc")}</p>
							</div>
						</div>
						{sharedKeysOpenTabLink("team-overview-open-shared-keys-tab")}
					</div>
				</div>
			)}

			<Card data-testid="team-readiness">
				<CardHeader>
					<div className="flex flex-wrap items-start justify-between gap-3">
						<div className="min-w-0 space-y-1">
							<h2 className="flex items-center gap-2 text-base leading-none font-semibold">
								<CheckCircle2 className="h-4 w-4" />
								{t("teams.overview.readiness.title")}
							</h2>
							<CardDescription>{t("teams.overview.readiness.description")}</CardDescription>
						</div>
						<div className="flex flex-wrap items-center gap-2">
							{allRequiredReady && (
								<Badge variant="default" data-testid="team-readiness-ready-badge">
									{t("teams.overview.readyTitle")}
								</Badge>
							)}
							<Badge variant="outline" data-testid="team-readiness-progress">
								{t("teams.overview.readiness.progress", { done: requiredDoneCount, total: 4 })}
							</Badge>
						</div>
					</div>
				</CardHeader>
				<CardContent className="space-y-3">
					{isNewEmptyTeam && (
						<p
							className="border-border bg-muted/40 text-muted-foreground rounded-sm border border-dashed p-3 text-sm"
							data-testid="team-overview-empty-hint"
						>
							{t("teams.overview.emptyHint")}
						</p>
					)}
					{allRequiredReady && (
						<p className="text-sm text-emerald-700 dark:text-emerald-400" data-testid="team-readiness-ready-message">
							{t("teams.overview.readyDesc")}
						</p>
					)}
					{openSteps.length > 0 ? (
						<ul className="space-y-2" data-testid="team-readiness-todo">
							{openSteps.map((step) => {
								const blocked = step.state === "blocked";
								return (
									<li
										key={step.id}
										data-testid={stepTestId(step)}
										data-state={step.state}
										className={blocked ? "rounded-sm border border-amber-500/50 bg-amber-500/5 p-3" : "border-border rounded-sm border p-3"}
									>
										<div className="flex flex-wrap items-start justify-between gap-3">
											<div className="flex min-w-0 items-start gap-2">
												<span className="mt-0.5 shrink-0">{renderStepIcon(step)}</span>
												<div className="min-w-0 space-y-1">
													<div className="flex flex-wrap items-center gap-2">
														<p className={blocked ? "text-sm font-semibold" : "text-sm font-medium"}>{t(step.titleKey)}</p>
														{step.optional && (
															<Badge variant="outline" className="text-xs">
																{t("teams.overview.readiness.optional")}
															</Badge>
														)}
													</div>
													{step.state === "loading" ? (
														<>
															<Skeleton className="h-3 w-48 max-w-full" aria-hidden="true" />
															<span className="sr-only">{t(step.reasonKey, step.reasonParams)}</span>
														</>
													) : (
														<p className="text-muted-foreground text-sm">{t(step.reasonKey, step.reasonParams)}</p>
													)}
												</div>
											</div>
											{step.actions && <div className="shrink-0">{step.actions}</div>}
										</div>
									</li>
								);
							})}
						</ul>
					) : null}
					{completedSteps.length > 0 && (
						<details className="rounded-sm border px-3 py-2" data-testid="team-readiness-completed">
							<summary className="text-muted-foreground cursor-pointer text-sm font-medium">
								{t("teams.overview.readiness.completedTitle", { count: completedSteps.length })}
							</summary>
							<ul className="mt-2 space-y-1.5">
								{completedSteps.map((step) => (
									<li key={step.id} className="flex items-start gap-2 text-sm" data-testid={stepTestId(step)} data-state="done">
										<CheckCircle2 className="mt-0.5 h-4 w-4 shrink-0 text-emerald-600" />
										<div>
											<p className="text-foreground font-medium">
												{t(step.titleKey)}
												{step.optional ? ` (${t("teams.overview.readiness.optional")})` : ""}
											</p>
											<p className="text-muted-foreground">{t(step.reasonKey, step.reasonParams)}</p>
										</div>
									</li>
								))}
							</ul>
						</details>
					)}
				</CardContent>
			</Card>

			<div className="grid grid-cols-1 gap-3 sm:grid-cols-2 xl:grid-cols-3" data-testid="team-overview-metrics">
				<Link
					to="/workspace/governance/teams/$teamId/members"
					params={{ teamId }}
					className={metricLinkClass}
					data-testid="team-overview-metric-members"
				>
					<Card className="hover:bg-muted/30 h-full transition-colors">
						<CardHeader className="pb-2">
							<h3 className="text-muted-foreground flex items-center gap-1.5 text-xs font-medium">
								<Users className="h-3.5 w-3.5" />
								{t("teams.overview.metrics.members")}
							</h3>
						</CardHeader>
						<CardContent>
							{membersQuery.isLoading ? (
								<div className="space-y-2">
									<Skeleton className="h-8 w-16" aria-hidden="true" />
									<p className="sr-only" data-testid="team-overview-metric-members-value">
										{t("teams.loading")}
									</p>
								</div>
							) : membersQuery.isError ? (
								<p className="text-muted-foreground text-sm" data-testid="team-overview-metric-members-value">
									{t("teams.overview.metrics.membersUnavailable")}
								</p>
							) : (
								<>
									<p className="text-2xl font-semibold tabular-nums" data-testid="team-overview-metric-members-value">
										{activeMemberCount}
									</p>
									<p className="text-muted-foreground mt-1 text-xs" data-testid="team-overview-metric-members-sub">
										{t("teams.overview.metrics.membersActive", { count: activeMemberCount })} ·{" "}
										{t("teams.overview.metrics.membersInvited", { count: invitedMemberCount })}
									</p>
								</>
							)}
						</CardContent>
					</Card>
				</Link>

				<Link
					to="/workspace/governance/teams/$teamId/members"
					params={{ teamId }}
					className={metricLinkClass}
					data-testid="team-overview-metric-invitations"
				>
					<Card className="hover:bg-muted/30 h-full transition-colors">
						<CardHeader className="pb-2">
							<h3 className="text-muted-foreground flex items-center gap-1.5 text-xs font-medium">
								<UserPlus className="h-3.5 w-3.5" />
								{t("teams.overview.metrics.invitations")}
							</h3>
						</CardHeader>
						<CardContent>
							{pendingInvitationsQuery.isLoading ? (
								<div className="space-y-2">
									<Skeleton className="h-8 w-12" aria-hidden="true" />
									<p className="sr-only" data-testid="team-overview-metric-invitations-value">
										{t("teams.loading")}
									</p>
								</div>
							) : pendingInvitationsQuery.isError ? (
								<p className="text-muted-foreground text-sm" data-testid="team-overview-metric-invitations-value">
									{t("teams.overview.metrics.invitationsUnavailable")}
								</p>
							) : (
								<>
									<p className="text-2xl font-semibold tabular-nums" data-testid="team-overview-metric-invitations-value">
										{pendingInvitationCount}
									</p>
									<p className="text-muted-foreground mt-1 text-xs">{t("teams.overview.metrics.invitationsHint")}</p>
								</>
							)}
						</CardContent>
					</Card>
				</Link>

				<Link
					to="/workspace/governance/key-requests"
					search={{ team_id: teamId, status: "pending" }}
					className={metricLinkClass}
					data-testid="team-overview-metric-key-requests"
				>
					<Card className="hover:bg-muted/30 h-full transition-colors">
						<CardHeader className="pb-2">
							<h3 className="text-muted-foreground flex items-center gap-1.5 text-xs font-medium">
								<FileText className="h-3.5 w-3.5" />
								{t("teams.overview.metrics.keyRequests")}
							</h3>
						</CardHeader>
						<CardContent>
							{pendingKeyRequestsQuery.isLoading ? (
								<div className="space-y-2">
									<Skeleton className="h-8 w-12" aria-hidden="true" />
									<p className="sr-only" data-testid="team-overview-metric-key-requests-value">
										{t("teams.loading")}
									</p>
								</div>
							) : pendingKeyRequestsQuery.isError ? (
								<p className="text-muted-foreground text-sm" data-testid="team-overview-metric-key-requests-value">
									{t("teams.overview.metrics.keyRequestsUnavailable")}
								</p>
							) : (
								<>
									<p className="text-2xl font-semibold tabular-nums" data-testid="team-overview-metric-key-requests-value">
										{pendingRequestCount}
									</p>
									<p className="text-muted-foreground mt-1 text-xs">{t("teams.overview.metrics.keyRequestsHint")}</p>
								</>
							)}
						</CardContent>
					</Card>
				</Link>

				<Link
					to="/workspace/logs"
					search={{ team_ids: [teamId] }}
					className={`${metricLinkClass} sm:col-span-2`}
					data-testid="team-overview-metric-usage"
				>
					<Card className="hover:bg-muted/30 h-full transition-colors">
						<CardHeader className="pb-2">
							<h3 className="text-muted-foreground flex items-center gap-1.5 text-xs font-medium">
								<Coins className="h-3.5 w-3.5" />
								{t("teams.overview.metrics.usage")}
							</h3>
						</CardHeader>
						<CardContent>
							{usageQuery.isLoading ? (
								<div className="space-y-2">
									<Skeleton className="h-8 w-full" aria-hidden="true" />
									<p className="sr-only" data-testid="team-overview-metric-usage-value">
										{t("teams.loading")}
									</p>
								</div>
							) : usageQuery.isError ? (
								<p className="text-muted-foreground text-sm" data-testid="team-overview-metric-usage-value">
									{t("teams.overview.metrics.usageUnavailable")}
								</p>
							) : (
								<>
									<div className="grid grid-cols-3 gap-2 sm:gap-3">
										<div>
											<p className="text-muted-foreground text-xs">{t("teams.overview.metrics.usageRequests")}</p>
											<p className="text-lg font-semibold tabular-nums" data-testid="team-overview-usage-requests">
												{formatCompactNumber(usageSummary.requests)}
											</p>
										</div>
										<div>
											<p className="text-muted-foreground text-xs">{t("teams.overview.metrics.usageTokens")}</p>
											<p className="text-lg font-semibold tabular-nums" data-testid="team-overview-usage-tokens">
												{formatTokensAdaptive(usageSummary.tokens)}
											</p>
										</div>
										<div>
											<p className="text-muted-foreground text-xs">{t("teams.overview.metrics.usageCost")}</p>
											<p className="text-lg font-semibold tabular-nums" data-testid="team-overview-usage-cost">
												{formatUSDSummary(usageSummary.cost)}
											</p>
										</div>
									</div>
									{usageSummary.requests === 0 && usageSummary.cost === 0 ? (
										<p className="text-muted-foreground mt-2 text-sm" data-testid="team-overview-usage-empty">
											{t("teams.overview.metrics.usageEmpty")}
										</p>
									) : null}
									<p className="text-muted-foreground mt-2 text-xs">{t("teams.overview.metrics.usageWindow")}</p>
								</>
							)}
						</CardContent>
					</Card>
				</Link>

				<Link
					to="/workspace/governance/teams/$teamId"
					params={{ teamId }}
					search={{ tab: "budget" }}
					className={metricLinkClass}
					data-testid="team-overview-metric-budget"
				>
					<Card className="hover:bg-muted/30 h-full transition-colors">
						<CardHeader className="pb-2">
							<h3 className="text-muted-foreground flex items-center gap-1.5 text-xs font-medium">
								<Wallet className="h-3.5 w-3.5" />
								{t("teams.overview.metrics.budget")}
							</h3>
						</CardHeader>
						<CardContent className="space-y-2">
							{!hasBudgetConfig ? (
								<>
									<p className="text-muted-foreground text-sm" data-testid="team-overview-budget-empty">
										{t("teams.overview.metrics.budgetEmpty")}
									</p>
									<p className="text-muted-foreground text-sm">{t("teams.overview.metrics.budgetEmptyHint")}</p>
								</>
							) : (
								<>
									{budgets.map((budget) => {
										const pct = budgetPercentage(budget.current_usage, budget.max_limit);
										return (
											<div key={budget.id} className="space-y-1" data-testid={`team-overview-budget-row-${budget.id}`}>
												<div className="flex items-center justify-between gap-2 text-xs">
													<span className="font-medium">
														{t("teams.overview.metrics.budgetPeriod", {
															period: parseResetPeriod(budget.reset_duration, t),
														})}
													</span>
													<span className="text-muted-foreground tabular-nums">
														{formatCurrencyNumber(budget.current_usage)} / {formatCurrencyNumber(budget.max_limit)}
													</span>
												</div>
												<Progress value={pct} className="h-1.5" />
											</div>
										);
									})}
									{rateLimit && (
										<>
											{rateLimit.token_max_limit != null && (
												<div className="space-y-1" data-testid="team-overview-rate-limit-row-tokens">
													<div className="flex items-center justify-between gap-2 text-xs">
														<span className="font-medium">{t("teams.budget.maxTokens")}</span>
														<span className="text-muted-foreground tabular-nums">
															{formatCompactNumber(rateLimit.token_current_usage)} / {formatCompactNumber(rateLimit.token_max_limit)}
														</span>
													</div>
													<Progress value={budgetPercentage(rateLimit.token_current_usage, rateLimit.token_max_limit)} className="h-1.5" />
												</div>
											)}
											{rateLimit.request_max_limit != null && (
												<div className="space-y-1" data-testid="team-overview-rate-limit-row-requests">
													<div className="flex items-center justify-between gap-2 text-xs">
														<span className="font-medium">{t("teams.budget.maxRequests")}</span>
														<span className="text-muted-foreground tabular-nums">
															{formatCompactNumber(rateLimit.request_current_usage)} / {formatCompactNumber(rateLimit.request_max_limit)}
														</span>
													</div>
													<Progress
														value={budgetPercentage(rateLimit.request_current_usage, rateLimit.request_max_limit)}
														className="h-1.5"
													/>
												</div>
											)}
										</>
									)}
								</>
							)}
						</CardContent>
					</Card>
				</Link>

				<Link
					to="/workspace/governance/teams/$teamId"
					params={{ teamId }}
					search={{ tab: "shared-keys" }}
					className={metricLinkClass}
					data-testid="team-overview-metric-shared-keys"
				>
					<Card
						className={
							sharedKeysMissing
								? "h-full border-amber-500/50 transition-colors hover:bg-amber-500/5"
								: "hover:bg-muted/30 h-full transition-colors"
						}
					>
						<CardHeader className="pb-2">
							<h3 className="text-muted-foreground flex items-center gap-1.5 text-xs font-medium">
								<KeyRound className="h-3.5 w-3.5" />
								{t("teams.overview.metrics.sharedKeys")}
							</h3>
						</CardHeader>
						<CardContent>
							{sharedKeysQuery.isLoading ? (
								<div className="space-y-2">
									<Skeleton className="h-5 w-32" aria-hidden="true" />
									<p className="sr-only" data-testid="team-overview-metric-shared-keys-value">
										{t("teams.overview.metrics.sharedKeysLoading")}
									</p>
								</div>
							) : sharedKeysError ? (
								<p className="text-muted-foreground text-sm" data-testid="team-overview-metric-shared-keys-value">
									{t("teams.overview.metrics.sharedKeysUnavailable")}
								</p>
							) : sharedKeysMissing ? (
								<p className="text-sm font-medium text-amber-700 dark:text-amber-400" data-testid="team-overview-metric-shared-keys-value">
									{t("teams.overview.metrics.sharedKeysBlocked")}
								</p>
							) : (
								<p
									className="text-sm font-medium text-emerald-700 dark:text-emerald-400"
									data-testid="team-overview-metric-shared-keys-value"
								>
									{t("teams.overview.metrics.sharedKeysReady", { count: sharedKeysCount })}
								</p>
							)}
						</CardContent>
					</Card>
				</Link>

				<Link
					to="/workspace/governance/teams/$teamId"
					params={{ teamId }}
					search={{ tab: "model-policies" }}
					className={metricLinkClass}
					data-testid="team-overview-metric-model-policies"
				>
					<Card className="hover:bg-muted/30 h-full transition-colors">
						<CardHeader className="pb-2">
							<h3 className="text-muted-foreground flex items-center gap-1.5 text-xs font-medium">
								<ShieldCheck className="h-3.5 w-3.5" />
								{t("teams.overview.metrics.modelPolicies")}
							</h3>
						</CardHeader>
						<CardContent>
							{modelPoliciesQuery.isLoading ? (
								<div className="space-y-2">
									<Skeleton className="h-5 w-32" aria-hidden="true" />
									<p className="sr-only" data-testid="team-overview-metric-model-policies-value">
										{t("teams.overview.metrics.modelPoliciesLoading")}
									</p>
								</div>
							) : modelPoliciesQuery.isError ? (
								<p className="text-muted-foreground text-sm" data-testid="team-overview-metric-model-policies-value">
									{t("teams.overview.metrics.modelPoliciesUnavailable")}
								</p>
							) : modelPoliciesCount > 0 ? (
								<p className="text-lg font-semibold tabular-nums" data-testid="team-overview-metric-model-policies-value">
									{t("teams.overview.metrics.modelPoliciesCount", { count: modelPoliciesCount })}
								</p>
							) : (
								<p className="text-muted-foreground text-sm" data-testid="team-overview-metric-model-policies-value">
									{t("teams.overview.metrics.modelPoliciesEmpty")}
								</p>
							)}
						</CardContent>
					</Card>
				</Link>
			</div>

			<Card data-testid="team-overview-links">
				<CardHeader className="pb-2">
					<div className="min-w-0 space-y-1">
						<h2 className="text-base leading-none font-semibold">{t("teams.overview.links.title")}</h2>
						<CardDescription>{t("teams.overview.links.description")}</CardDescription>
					</div>
				</CardHeader>
				<CardContent>
					<div className="flex flex-wrap gap-2">
						<Button asChild variant="outline" size="sm" data-testid="team-overview-link-members">
							<Link to="/workspace/governance/teams/$teamId/members" params={{ teamId }}>
								<Users className="h-3.5 w-3.5" />
								{t("teams.overview.links.members")}
							</Link>
						</Button>
						<Button asChild variant="outline" size="sm" data-testid="team-overview-link-key-requests">
							<Link to="/workspace/governance/key-requests" search={{ team_id: teamId, status: "pending" }}>
								<FileText className="h-3.5 w-3.5" />
								{t("teams.overview.links.keyRequests")}
							</Link>
						</Button>
						<Button asChild variant="outline" size="sm" data-testid="team-overview-link-logs">
							<Link to="/workspace/logs" search={{ team_ids: [teamId] }}>
								<ScrollText className="h-3.5 w-3.5" />
								{t("teams.overview.links.logs")}
							</Link>
						</Button>
						<Button asChild variant="outline" size="sm" data-testid="team-overview-link-audit">
							<Link to="/workspace/audit" search={{ team_id: teamId }}>
								<ClipboardList className="h-3.5 w-3.5" />
								{t("teams.overview.links.audit")}
							</Link>
						</Button>
						<Button asChild variant="outline" size="sm" data-testid="team-overview-link-alerts">
							<Link to="/workspace/alerting/events" search={{ scope_type: "team", scope_id: teamId }}>
								<BellRing className="h-3.5 w-3.5" />
								{t("teams.overview.links.alerts")}
							</Link>
						</Button>
						<Button asChild variant="outline" size="sm" data-testid="team-overview-link-budget-forecast">
							<Link to="/workspace/reports/budget-forecast" search={{ team_id: teamId }}>
								<TrendingDown className="h-3.5 w-3.5" />
								{t("teams.overview.links.budgetForecast")}
							</Link>
						</Button>
						<Button asChild variant="outline" size="sm" data-testid="team-overview-link-cost-report">
							<Link to="/workspace/reports/cost">
								<Coins className="h-3.5 w-3.5" />
								{t("teams.overview.links.costReport")}
							</Link>
						</Button>
					</div>
				</CardContent>
			</Card>
		</div>
	);
}