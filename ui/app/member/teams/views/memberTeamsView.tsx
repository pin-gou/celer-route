import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { normalizeMemberTeamMembership } from "@/lib/navigation/memberNav";
import { getErrorMessage, useMemberMeQuery } from "@/lib/store";
import { Link } from "@tanstack/react-router";
import { Building2, Inbox, RefreshCw, UserPlus, Users } from "lucide-react";
import { useState } from "react";
import { useTranslation } from "react-i18next";
import { JoinTeamSheet } from "../../views/joinTeamSheet";

// /member/teams — read-only list of the signed-in member's teams. Owner/admin
// members get a workspace entry (/member/teams/$teamId); ordinary members see
// a clear manager-only hint instead of an inaccessible link. Uses the cached
// /api/member/me result so no extra team/user endpoint is introduced.
export default function MemberTeamsView() {
	const { t } = useTranslation("governance-ui");
	const { data, isLoading, isFetching, isError, error, refetch } = useMemberMeQuery();
	const [joinSheetOpen, setJoinSheetOpen] = useState(false);

	const teams = data?.teams ?? [];

	return (
		<div className="mx-auto max-w-4xl space-y-6 p-8" data-testid="member-teams">
			<header className="flex flex-wrap items-start justify-between gap-3">
				<div>
					<h1 className="text-foreground flex items-center gap-2 text-2xl font-semibold" data-testid="member-teams-title">
						<Users className="h-6 w-6" />
						{t("users.memberPortal.myTeams.title")}
					</h1>
					<p className="text-muted-foreground mt-1 text-sm">{t("users.memberPortal.myTeams.subtitle")}</p>
				</div>
				{!isError ? (
					<Button variant="outline" onClick={() => setJoinSheetOpen(true)} data-testid="member-teams-join-team-header">
						<UserPlus className="mr-1.5 h-4 w-4" />
						{t("users.keyRequests.joinTitle")}
					</Button>
				) : null}
			</header>

			{isLoading ? (
				<div
					className="text-muted-foreground flex min-h-[40vh] items-center justify-center gap-2 text-sm"
					data-testid="member-teams-loading"
				>
					<RefreshCw className="h-4 w-4 animate-spin" />
					{t("users.memberPortal.myTeams.loading")}
				</div>
			) : isError || !data ? (
				<Card data-testid="member-teams-error">
					<CardHeader>
						<CardTitle>{t("users.memberPortal.myTeams.loadFailed")}</CardTitle>
						<CardDescription>{getErrorMessage(error)}</CardDescription>
					</CardHeader>
					<CardContent>
						<Button variant="outline" onClick={() => refetch()} isLoading={isFetching} data-testid="member-teams-retry">
							{t("users.memberPortal.retry")}
						</Button>
					</CardContent>
				</Card>
			) : teams.length === 0 ? (
				<Card data-testid="member-teams-empty">
					<CardHeader>
						<CardTitle className="flex items-center gap-2 text-base">
							<Building2 className="h-4 w-4" />
							{t("users.memberPortal.myTeams.emptyTitle")}
						</CardTitle>
						<CardDescription>{t("users.memberPortal.myTeams.emptyDescription")}</CardDescription>
					</CardHeader>
					<CardContent className="flex flex-wrap gap-2">
						<Button onClick={() => setJoinSheetOpen(true)} data-testid="member-teams-join-team">
							<UserPlus className="mr-1.5 h-4 w-4" />
							{t("users.keyRequests.joinTitle")}
						</Button>
						<Button asChild variant="outline">
							<Link to="/member/invitations" data-testid="member-teams-invitations-link">
								<Inbox className="mr-1.5 h-4 w-4" />
								{t("users.memberPortal.myTeams.viewInvitations")}
							</Link>
						</Button>
						<Button asChild variant="ghost">
							<Link to="/member/home" data-testid="member-teams-home-link">
								{t("users.memberPortal.nav.home")}
							</Link>
						</Button>
					</CardContent>
				</Card>
			) : (
				<>
					<p className="text-muted-foreground text-sm" data-testid="member-teams-count">
						{t("users.memberPortal.teamsCount", { count: teams.length })}
					</p>
					<ul className="space-y-3" data-testid="member-teams-list">
						{teams.map((rawTeam) => {
							const team = normalizeMemberTeamMembership(rawTeam);
							if (!team.teamID) return null;
							return (
								<li key={team.teamID} data-testid={`member-teams-row-${team.teamID}`}>
									<Card>
										<CardContent className="flex flex-wrap items-center justify-between gap-3 pt-6">
											<div className="flex min-w-0 items-center gap-3">
												<div className="bg-muted flex h-10 w-10 shrink-0 items-center justify-center rounded-sm">
													<Building2 className="text-muted-foreground h-5 w-5" />
												</div>
												<div className="min-w-0">
													<p className="text-foreground truncate font-medium" data-testid={`member-teams-name-${team.teamID}`}>
														{team.teamName}
													</p>
													<Badge variant="outline" className="mt-1" data-testid={`member-teams-role-${team.teamID}`}>
														{t(`teams.role_${team.role}`, { defaultValue: team.role })}
													</Badge>
												</div>
											</div>
											{team.canManageWorkspace ? (
												<Button asChild variant="outline" size="sm">
													<Link
														to="/member/teams/$teamId"
														params={{ teamId: team.teamID }}
														data-testid={`member-teams-workspace-${team.teamID}`}
													>
														{t("users.memberPortal.manageTeam")}
													</Link>
												</Button>
											) : (
												<span className="text-muted-foreground text-xs" data-testid={`member-teams-member-hint-${team.teamID}`}>
													{t("users.memberPortal.myTeams.managerOnlyHint")}
												</span>
											)}
										</CardContent>
									</Card>
								</li>
							);
						})}
					</ul>
				</>
			)}

			<JoinTeamSheet open={joinSheetOpen} onOpenChange={setJoinSheetOpen} onSubmitted={() => refetch()} />
		</div>
	);
}