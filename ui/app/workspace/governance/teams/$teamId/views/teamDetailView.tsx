import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { getErrorMessage, useGetTeamQuery, useGetUnsafeTeamVirtualKeysQuery, useGetVirtualKeysQuery } from "@/lib/store";
import { Link, useParams } from "@tanstack/react-router";
import { AlertTriangle, ArrowLeft, ArrowRight, Coins, KeyRound, Loader2, Settings2, UserPlus, Users, Wallet } from "lucide-react";
import { useTranslation } from "react-i18next";
import TeamBudgetSection from "./teamBudgetSection";
import TeamMemberUsageSection from "./teamMemberUsageSection";
import TeamModelPoliciesSection from "./teamModelPoliciesSection";
import TeamPricingProfileSection from "./teamPricingProfileSection";

// A team-owned virtual key (TeamID set, no UserID) is how administrators
// express a "team package": its provider configs carry the provider keys the
// team purchased, and member self-service keys inherit them. Listing them
// here makes the prerequisite for member key creation visible.
function TeamSharedKeysSection({ teamId }: { teamId: string }) {
	const { t } = useTranslation("governance-ui");
	const { data, isLoading, isError, error } = useGetVirtualKeysQuery({ team_id: teamId, limit: 100 });
	const {
		data: unsafeData,
		isLoading: unsafeLoading,
		isError: unsafeIsError,
	} = useGetUnsafeTeamVirtualKeysQuery({ team_id: teamId, limit: 100 });

	const sharedKeys = (data?.virtual_keys ?? []).filter((vk) => vk.team_id === teamId && !vk.user_id);
	const unsafeKeys = unsafeData?.virtual_keys ?? [];
	const unsafeTotal = unsafeData?.total_count ?? unsafeKeys.length;

	return (
		<Card data-testid="team-shared-keys">
			<CardHeader>
				<CardTitle className="flex items-center gap-2 text-base">
					<KeyRound className="h-4 w-4" />
					{t("teams.sharedKeys.title")}
				</CardTitle>
				<CardDescription>{t("teams.sharedKeys.description")}</CardDescription>
				<p className="text-muted-foreground text-xs" data-testid="team-shared-keys-budget-notice">
					{t("teams.sharedKeys.budgetNotice")}
				</p>
			</CardHeader>
			<CardContent className="space-y-3">
				{unsafeLoading ? (
					<div className="text-muted-foreground flex items-center gap-2 text-xs" data-testid="team-shared-keys-unsafe-loading">
						<Loader2 className="h-3.5 w-3.5 animate-spin" />
						{t("teams.sharedKeys.unsafeLoading")}
					</div>
				) : unsafeIsError ? (
					<div
						className="rounded-sm border border-amber-500/40 bg-amber-500/5 px-3 py-2 text-xs"
						data-testid="team-shared-keys-unsafe-error"
					>
						{t("teams.sharedKeys.unsafeError")}
					</div>
				) : unsafeTotal > 0 ? (
					<div
						className="space-y-2 rounded-sm border border-amber-500/40 bg-amber-500/5 px-3 py-2"
						data-testid="team-shared-keys-unsafe-notice"
					>
						<div className="flex items-center gap-2 text-sm font-medium">
							<AlertTriangle className="h-4 w-4 text-amber-500" />
							{t("teams.sharedKeys.unsafeNoticeTitle", { count: unsafeTotal })}
						</div>
						<p className="text-muted-foreground text-xs">{t("teams.sharedKeys.unsafeNoticeDesc")}</p>
						<ul className="space-y-1">
							{unsafeKeys.map((vk) => (
								<li key={vk.virtual_key_id} className="flex flex-wrap items-center justify-between gap-2">
									<div className="min-w-0">
										<p className="truncate text-sm font-medium">{vk.name || vk.virtual_key_id}</p>
										{vk.affected_providers.length > 0 && (
											<p className="text-muted-foreground text-xs">{vk.affected_providers.join(", ")}</p>
										)}
									</div>
									<Button asChild variant="outline" size="sm" data-testid={`team-shared-keys-unsafe-link-${vk.virtual_key_id}`}>
										<Link to="/workspace/config/api-keys" search={{ selected_vk: vk.virtual_key_id, edit: "1" }}>
											{t("teams.sharedKeys.unsafeFix")}
										</Link>
									</Button>
								</li>
							))}
						</ul>
					</div>
				) : null}
				{isLoading ? (
					<div className="text-muted-foreground flex items-center gap-2 text-sm">
						<Loader2 className="h-4 w-4 animate-spin" />
						{t("teams.loading")}
					</div>
				) : isError ? (
					<p className="text-muted-foreground text-sm">{getErrorMessage(error)}</p>
				) : sharedKeys.length === 0 ? (
					<div className="border-border bg-muted/40 space-y-3 rounded-sm border border-dashed p-4" data-testid="team-shared-keys-empty">
						<p className="text-sm">{t("teams.sharedKeys.empty")}</p>
						<p className="text-muted-foreground text-xs">{t("teams.sharedKeys.emptyHint")}</p>
						<Button asChild size="sm" data-testid="team-shared-keys-create">
							<Link to="/workspace/config/api-keys" search={{ create: "1", owner: "team", team_id: teamId, scope_team_id: teamId }}>
								{t("teams.sharedKeys.create")}
								<ArrowRight className="ml-1 h-3 w-3" />
							</Link>
						</Button>
					</div>
				) : (
					<ul className="divide-border divide-y">
						{sharedKeys.map((vk) => (
							<li key={vk.id} className="flex flex-wrap items-center justify-between gap-2 py-2">
								<div className="min-w-0">
									<p className="truncate text-sm font-medium">{vk.name}</p>
									<p className="text-muted-foreground font-mono text-xs">{vk.id}</p>
								</div>
								<Button asChild variant="outline" size="sm" data-testid={`team-shared-key-${vk.id}`}>
									<Link to="/workspace/config/api-keys" search={{ selected_vk: vk.id }}>
										{t("teams.sharedKeys.configure")}
									</Link>
								</Button>
							</li>
						))}
					</ul>
				)}
			</CardContent>
		</Card>
	);
}

// TeamDetailView — the /workspace/governance/teams/$teamId landing.
// Used to also host the members + invitations + InviteSheet; those
// moved to the dedicated /members subroute so the model-policies
// editor (US21) and the member-management surface can evolve
// independently. A "Manage members" link keeps the deep-link obvious.
export default function TeamDetailView() {
	const { teamId } = useParams({ from: "/workspace/governance/teams/$teamId" });
	const { t } = useTranslation("governance-ui");

	const { data: teamResp, isLoading: teamLoading, error: teamError } = useGetTeamQuery(teamId);
	const team = teamResp?.team;

	if (teamLoading) {
		return (
			<div className="flex min-h-[40vh] items-center justify-center" data-testid="team-detail-loading">
				<Loader2 className="text-muted-foreground h-6 w-6 animate-spin" />
			</div>
		);
	}

	if (teamError || !team) {
		return (
			<div className="p-8">
				<Card>
					<CardHeader>
						<CardTitle>{t("teams.loadFailed")}</CardTitle>
						<CardDescription>{teamError ? getErrorMessage(teamError) : t("teams.teamNotFound")}</CardDescription>
					</CardHeader>
					<CardContent>
						<Button asChild variant="outline">
							<Link to="/workspace/governance/teams" data-testid="team-detail-back-redirect">
								{t("teams.back")}
							</Link>
						</Button>
					</CardContent>
				</Card>
			</div>
		);
	}

	return (
		<div className="flex h-full flex-col gap-4 p-6" data-testid={`team-detail-${teamId}`}>
			<header className="flex flex-wrap items-end justify-between gap-3">
				<div className="flex items-center gap-3">
					<Button asChild variant="ghost" size="icon">
						<Link to="/workspace/governance/teams" data-testid="team-detail-back">
							<ArrowLeft className="h-4 w-4" />
						</Link>
					</Button>
					<div>
						<h1 className="text-foreground text-2xl font-semibold">{team.name}</h1>
						<p className="text-muted-foreground mt-1 font-mono text-xs">{team.id}</p>
					</div>
				</div>
				<div className="flex items-center gap-2">
					{team.customer && <Badge variant="outline">{t("teams.customer", { name: team.customer.name })}</Badge>}
					<Button asChild variant="outline" data-testid="team-detail-manage-members">
						<Link to="/workspace/governance/teams/$teamId/members" params={{ teamId }}>
							<Users className="mr-1 h-4 w-4" /> {t("teams.manageMembers")}
							<UserPlus className="ml-1 h-3 w-3 opacity-60" />
						</Link>
					</Button>
				</div>
			</header>

			<Card className="py-3" data-testid="team-detail-quick-links">
				<CardContent className="flex flex-wrap items-center gap-2 pt-0">
					<Button asChild variant="outline" size="sm">
						<Link to="/workspace/governance/teams/$teamId/members" params={{ teamId }} data-testid="team-detail-link-members">
							<Users className="mr-1 h-3.5 w-3.5" /> {t("teams.linkMembers")}
						</Link>
					</Button>
					<Button asChild variant="outline" size="sm">
						<Link to="/workspace/governance/key-requests" search={{ team_id: teamId }} data-testid="team-detail-link-key-requests">
							{t("teams.viewKeyRequests")}
						</Link>
					</Button>
					<Button asChild variant="outline" size="sm">
						<a href="#team-model-policies" data-testid="team-detail-link-model-policies">
							<Settings2 className="mr-1 h-3.5 w-3.5" /> {t("teams.linkModelPolicies")}
						</a>
					</Button>
					<Button asChild variant="outline" size="sm">
						<a href="#team-shared-keys" data-testid="team-detail-link-shared-keys">
							<KeyRound className="mr-1 h-3.5 w-3.5" /> {t("teams.linkSharedKeys")}
						</a>
					</Button>
					<Button asChild variant="outline" size="sm">
						<a href="#team-member-usage" data-testid="team-detail-link-member-usage">
							<Wallet className="mr-1 h-3.5 w-3.5" /> {t("teams.linkMemberUsage")}
						</a>
					</Button>
					<Button asChild variant="outline" size="sm">
						<a href="#team-pricing-profile" data-testid="team-detail-link-pricing-profile">
							<Coins className="mr-1 h-3.5 w-3.5" /> {t("teams.linkPricingProfile")}
						</a>
					</Button>
				</CardContent>
			</Card>

			<TeamBudgetSection team={team} />

			<div id="team-member-usage" className="scroll-mt-4">
				<TeamMemberUsageSection teamId={teamId} />
			</div>

			<div id="team-pricing-profile" className="scroll-mt-4">
				<TeamPricingProfileSection teamId={teamId} />
			</div>

			<div id="team-shared-keys" className="scroll-mt-4">
				<TeamSharedKeysSection teamId={teamId} />
			</div>

			<div id="team-model-policies" className="scroll-mt-4">
				<TeamModelPoliciesSection teamID={teamId} />
			</div>
		</div>
	);
}