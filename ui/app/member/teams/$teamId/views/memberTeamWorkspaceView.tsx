import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { getErrorMessage, useGetMemberTeamOverviewQuery } from "@/lib/store";
import { Link, useParams } from "@tanstack/react-router";
import { ArrowLeft, Loader2, RefreshCw, Users } from "lucide-react";
import { useState } from "react";
import { useTranslation } from "react-i18next";
import TeamWorkspaceAlertsTab from "./teamWorkspaceAlertsTab";
import TeamWorkspaceAuditTab from "./teamWorkspaceAuditTab";
import TeamWorkspaceBillingTab from "./teamWorkspaceBillingTab";
import TeamWorkspaceInvitationsTab from "./teamWorkspaceInvitationsTab";
import TeamWorkspaceLogsTab from "./teamWorkspaceLogsTab";
import TeamWorkspaceMembersTab from "./teamWorkspaceMembersTab";
import TeamWorkspaceOverviewTab from "./teamWorkspaceOverviewTab";
import TeamWorkspacePoliciesTab from "./teamWorkspacePoliciesTab";
import TeamWorkspaceQuotasTab from "./teamWorkspaceQuotasTab";
import TeamWorkspaceRequestsTab from "./teamWorkspaceRequestsTab";

interface Props {
	teamIDOverride?: string;
}

export default function MemberTeamWorkspaceView({ teamIDOverride }: Props) {
	const { t } = useTranslation("governance-ui");
	const params = useParams({ from: "/member/teams/$teamId" });
	const teamID = teamIDOverride ?? params.teamId;
	const [activeTab, setActiveTab] = useState("overview");
	const { data, isLoading, isFetching, error, refetch } = useGetMemberTeamOverviewQuery(teamID);

	if (isLoading) {
		return (
			<div className="flex min-h-[50vh] items-center justify-center" data-testid="member-team-workspace-loading">
				<Loader2 className="text-muted-foreground h-6 w-6 animate-spin" />
			</div>
		);
	}

	if (error || !data?.overview) {
		const message = getErrorMessage(error);
		const forbidden = message.toLowerCase().includes("forbidden");
		const notFound = message.toLowerCase().includes("not found");
		return (
			<div className="mx-auto max-w-2xl p-8" data-testid="member-team-workspace-error">
				<Card>
					<CardHeader>
						<CardTitle>
							{forbidden
								? t("memberTeamWorkspace.forbiddenTitle")
								: notFound
									? t("memberTeamWorkspace.notFoundTitle")
									: t("memberTeamWorkspace.loadFailed")}
						</CardTitle>
						<CardDescription>
							{forbidden ? t("memberTeamWorkspace.forbiddenDesc") : notFound ? t("memberTeamWorkspace.notFoundDesc") : message}
						</CardDescription>
					</CardHeader>
					<CardContent className="flex gap-2">
						<Button asChild variant="outline">
							<Link to="/member/home" data-testid="member-team-workspace-back-error">
								<ArrowLeft className="mr-2 h-4 w-4" />
								{t("memberTeamWorkspace.backHome")}
							</Link>
						</Button>
						{!forbidden && !notFound ? (
							<Button onClick={() => refetch()} isLoading={isFetching} data-testid="member-team-workspace-retry">
								{t("memberTeamWorkspace.retry")}
							</Button>
						) : null}
					</CardContent>
				</Card>
			</div>
		);
	}

	const overview = data.overview;

	return (
		<div className="mx-auto max-w-6xl space-y-6 p-6 md:p-8" data-testid={`member-team-workspace-${teamID}`}>
			<header className="flex flex-wrap items-start justify-between gap-3">
				<div className="flex items-center gap-3">
					<Button asChild variant="ghost" size="icon">
						<Link to="/member/home" data-testid="member-team-workspace-back">
							<ArrowLeft className="h-4 w-4" />
						</Link>
					</Button>
					<div>
						<div className="flex flex-wrap items-center gap-2">
							<h1 className="text-foreground text-2xl font-semibold" data-testid="member-team-workspace-title">
								{overview.name}
							</h1>
							<Badge variant="outline" data-testid="member-team-workspace-role">
								{t(`teams.role_${overview.my_role}`, { defaultValue: overview.my_role })}
							</Badge>
						</div>
						{overview.description ? <p className="text-muted-foreground mt-1 max-w-2xl text-sm">{overview.description}</p> : null}
					</div>
				</div>
				<div className="flex items-center gap-2">
					<Badge variant="secondary" className="gap-1">
						<Users className="h-3 w-3" />
						{t("memberTeamWorkspace.memberCountShort", {
							count: overview.member_count,
							invited: overview.invited_count,
						})}
					</Badge>
					<Button variant="outline" size="sm" onClick={() => refetch()} isLoading={isFetching} data-testid="member-team-workspace-refresh">
						<RefreshCw className="mr-1 h-4 w-4" />
						{t("memberTeamWorkspace.refresh")}
					</Button>
				</div>
			</header>

			<Tabs value={activeTab} onValueChange={setActiveTab} className="space-y-4" data-testid="member-team-workspace-tabs">
				<TabsList className="h-auto w-full flex-wrap justify-start">
					<TabsTrigger value="overview" data-testid="member-team-tab-overview">
						{t("memberTeamWorkspace.tabs.overview")}
					</TabsTrigger>
					<TabsTrigger value="members" data-testid="member-team-tab-members">
						{t("memberTeamWorkspace.tabs.members")}
					</TabsTrigger>
					<TabsTrigger value="invitations" data-testid="member-team-tab-invitations">
						{t("memberTeamWorkspace.tabs.invitations")}
					</TabsTrigger>
					<TabsTrigger value="requests" data-testid="member-team-tab-requests">
						{t("memberTeamWorkspace.tabs.requests")}
					</TabsTrigger>
					<TabsTrigger value="policies" data-testid="member-team-tab-policies">
						{t("memberTeamWorkspace.tabs.policies")}
					</TabsTrigger>
					<TabsTrigger value="quotas" data-testid="member-team-tab-quotas">
						{t("memberTeamWorkspace.tabs.quotas")}
					</TabsTrigger>
					<TabsTrigger value="logs" data-testid="member-team-tab-logs">
						{t("memberTeamWorkspace.tabs.logs")}
					</TabsTrigger>
					<TabsTrigger value="billing" data-testid="member-team-tab-billing">
						{t("memberTeamWorkspace.tabs.billing")}
					</TabsTrigger>
					<TabsTrigger value="alerts" data-testid="member-team-tab-alerts">
						{t("memberTeamWorkspace.tabs.alerts")}
					</TabsTrigger>
					<TabsTrigger value="audit" data-testid="member-team-tab-audit">
						{t("memberTeamWorkspace.tabs.audit")}
					</TabsTrigger>
				</TabsList>
				<TabsContent value="overview">
					<TeamWorkspaceOverviewTab overview={overview} onNavigateTab={setActiveTab} />
				</TabsContent>
				<TabsContent value="members">
					<TeamWorkspaceMembersTab teamID={teamID} myRole={overview.my_role} />
				</TabsContent>
				<TabsContent value="invitations">
					<TeamWorkspaceInvitationsTab teamID={teamID} myRole={overview.my_role} />
				</TabsContent>
				<TabsContent value="requests">
					<TeamWorkspaceRequestsTab teamID={teamID} />
				</TabsContent>
				<TabsContent value="policies">
					<TeamWorkspacePoliciesTab teamID={teamID} />
				</TabsContent>
				<TabsContent value="quotas">
					<TeamWorkspaceQuotasTab teamID={teamID} />
				</TabsContent>
				<TabsContent value="logs">
					<TeamWorkspaceLogsTab teamID={teamID} health={overview.health} />
				</TabsContent>
				<TabsContent value="billing">
					<TeamWorkspaceBillingTab teamID={teamID} />
				</TabsContent>
				<TabsContent value="alerts">
					<TeamWorkspaceAlertsTab teamID={teamID} />
				</TabsContent>
				<TabsContent value="audit">
					<TeamWorkspaceAuditTab teamID={teamID} />
				</TabsContent>
			</Tabs>
		</div>
	);
}