import {
	AlertDialog,
	AlertDialogAction,
	AlertDialogCancel,
	AlertDialogContent,
	AlertDialogDescription,
	AlertDialogFooter,
	AlertDialogHeader,
	AlertDialogTitle,
} from "@/components/ui/alertDialog";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { getErrorMessage, useLeaveMemberTeamMutation, useMemberLogoutMutation, useMemberMeQuery } from "@/lib/store";
import { Link, useNavigate } from "@tanstack/react-router";
import { ClipboardList, LogOut, RefreshCw, ShieldCheck, UserMinus, UserPlus, Users } from "lucide-react";
import { useState } from "react";
import { useTranslation } from "react-i18next";
import { toast } from "sonner";
import { JoinTeamSheet } from "../../views/joinTeamSheet";

// Member portal landing page — what members see after signing in at /member.
// It surfaces:
//
//   - the authenticated user's display_name + email + role
//   - their active teams with localized roles (from /api/member/me.teams)
//   - a sign-out button that clears the member cookie
//   - quick actions linking to the member sub-routes (/member/keys, usage,
//     setup-guide, requests, settings) plus the join-team request sheet
//
// Phase 1 / data-model.md §5.1: this view NEVER exposes Provider Key
// metadata — only the user's own VKs (id + name + is_active), which
// the backend trims server-side.
export default function MemberPortalView() {
	const { t } = useTranslation("governance-ui");
	const navigate = useNavigate();
	const { data, isLoading, isError, error, refetch, isFetching } = useMemberMeQuery();
	const [memberLogout, { isLoading: isLoggingOut }] = useMemberLogoutMutation();
	const [leaveMemberTeam, { isLoading: isLeaving }] = useLeaveMemberTeamMutation();
	const [joinSheetOpen, setJoinSheetOpen] = useState(false);
	const [leaveTarget, setLeaveTarget] = useState<{ teamID: string; teamName: string } | null>(null);

	const onSignOut = async () => {
		try {
			await memberLogout().unwrap();
			toast.success(t("users.memberPortal.signedOut"));
			navigate({ to: "/member" });
		} catch (e) {
			toast.error(getErrorMessage(e));
		}
	};

	const onConfirmLeave = async () => {
		if (!leaveTarget || isLeaving) return;
		try {
			await leaveMemberTeam({ teamID: leaveTarget.teamID }).unwrap();
			toast.success(t("users.memberPortal.leaveTeam.success", { name: leaveTarget.teamName }));
			setLeaveTarget(null);
			refetch();
		} catch (e) {
			toast.error(getErrorMessage(e));
		}
	};

	if (isLoading) {
		return (
			<div className="flex min-h-[60vh] items-center justify-center" data-testid="member-portal-loading">
				<RefreshCw className="text-muted-foreground h-6 w-6 animate-spin" />
			</div>
		);
	}

	if (isError || !data) {
		return (
			<div className="mx-auto max-w-2xl space-y-4 p-8">
				<Card>
					<CardHeader>
						<CardTitle>{t("users.memberPortal.loadFailed")}</CardTitle>
						<CardDescription>{getErrorMessage(error)}</CardDescription>
					</CardHeader>
					<CardContent className="flex gap-2">
						<Button onClick={() => refetch()} isLoading={isFetching} data-testid="member-portal-retry">
							{t("users.memberPortal.retry")}
						</Button>
						<Button variant="outline" onClick={onSignOut} data-testid="member-portal-signout-on-error">
							{t("users.memberPortal.signOut")}
						</Button>
					</CardContent>
				</Card>
			</div>
		);
	}

	const { user, teams, is_admin } = data;

	return (
		<div className="mx-auto max-w-4xl space-y-6 p-8" data-testid="member-portal">
			<header className="flex items-start justify-between gap-4">
				<div>
					<h1 className="text-foreground text-2xl font-semibold" data-testid="member-portal-title">
						{t("users.memberPortal.welcome", { name: user.display_name || user.email })}
					</h1>
					<p className="text-muted-foreground mt-1 text-sm">{user.email}</p>
				</div>
				<Button variant="outline" onClick={onSignOut} isLoading={isLoggingOut} data-testid="member-portal-signout">
					<LogOut className="mr-2 h-4 w-4" />
					{t("users.memberPortal.signOut")}
				</Button>
			</header>

			<div className="grid grid-cols-1 gap-4 md:grid-cols-2">
				<Card>
					<CardHeader>
						<CardTitle className="flex items-center gap-2 text-base">
							<ShieldCheck className="h-4 w-4" />
							{t("users.memberPortal.account")}
						</CardTitle>
					</CardHeader>
					<CardContent className="space-y-2 text-sm">
						<div className="flex items-center justify-between">
							<span className="text-muted-foreground">{t("users.memberPortal.status")}</span>
							<span className="font-medium capitalize" data-testid="member-status">
								{t(`users.memberPortal.status_${user.status}`)}
							</span>
						</div>
						<div className="flex items-center justify-between">
							<span className="text-muted-foreground">{t("users.memberPortal.role")}</span>
							<span className="font-medium" data-testid="member-role">
								{t(`users.memberPortal.role_${user.role}`)}
							</span>
						</div>
						<div className="flex items-center justify-between">
							<span className="text-muted-foreground">{t("users.memberPortal.lastLogin")}</span>
							<span className="font-medium">
								{user.last_login_at ? new Date(user.last_login_at).toLocaleString() : t("users.memberPortal.never")}
							</span>
						</div>
					</CardContent>
				</Card>

				<Card>
					<CardHeader>
						<CardTitle className="flex items-center gap-2 text-base">
							<Users className="h-4 w-4" />
							{t("users.memberPortal.teams")}
						</CardTitle>
						<CardDescription>{t("users.memberPortal.teamsCount", { count: teams.length })}</CardDescription>
					</CardHeader>
					<CardContent className="space-y-2 text-sm" data-testid="member-teams">
						{teams.length === 0 ? (
							<p className="text-muted-foreground">{t("users.memberPortal.noTeams")}</p>
						) : (
							<ul className="space-y-1">
								{teams.map((m) => {
									const teamID = m.id ?? m.team_id ?? "";
									const teamName = m.name || m.team_name || m.team_id || teamID;
									const role = m.role ?? m.role_in_team ?? "";
									return (
										<li key={teamID} className="flex items-center justify-between gap-2" data-testid={`member-team-${teamID}`}>
											<div className="flex flex-col">
												<span className="font-medium">{teamName}</span>
												<span className="text-muted-foreground text-xs">{t(`teams.role_${role}`, { defaultValue: role })}</span>
											</div>
											{teamID ? (
												<div className="flex items-center gap-1">
													{role === "owner" || role === "admin" ? (
														<Button asChild variant="outline" size="sm">
															<Link to="/member/teams/$teamId" params={{ teamId: teamID }} data-testid={`member-team-workspace-${teamID}`}>
																{t("users.memberPortal.manageTeam")}
															</Link>
														</Button>
													) : null}
													<Button
														variant="ghost"
														size="sm"
														className="text-destructive hover:text-destructive"
														onClick={() => setLeaveTarget({ teamID, teamName })}
														data-testid={`member-team-leave-${teamID}`}
													>
														<UserMinus className="mr-1 h-3.5 w-3.5" />
														{t("users.memberPortal.leaveTeam.action")}
													</Button>
												</div>
											) : null}
										</li>
									);
								})}
							</ul>
						)}
					</CardContent>
				</Card>
			</div>

			<Card>
				<CardHeader>
					<CardTitle className="text-base">{t("users.memberPortal.quickActions")}</CardTitle>
					<CardDescription>{t("users.memberPortal.quickActionsHint")}</CardDescription>
				</CardHeader>
				<CardContent className="grid grid-cols-1 gap-3 md:grid-cols-2">
					<Button asChild variant="outline">
						<Link to="/member/usage" data-testid="member-portal-usage">
							{t("users.memberPortal.usage")}
						</Link>
					</Button>
					<Button asChild variant="outline">
						<Link to="/member/setup-guide" data-testid="member-portal-setup-guide">
							{t("users.memberPortal.setupGuide")}
						</Link>
					</Button>
					<Button asChild variant="outline">
						<Link to="/member/keys" data-testid="member-portal-keys">
							{t("users.memberPortal.keyRequests")}
						</Link>
					</Button>
					<Button asChild variant="outline">
						<Link to="/member/requests" data-testid="member-portal-requests">
							<ClipboardList className="mr-2 h-4 w-4" />
							{t("users.memberPortal.requests")}
						</Link>
					</Button>
					<Button variant="outline" onClick={() => setJoinSheetOpen(true)} data-testid="member-portal-join-team">
						<UserPlus className="mr-2 h-4 w-4" />
						{t("users.keyRequests.joinTitle")}
					</Button>
				</CardContent>
				{is_admin ? (
					<CardContent>
						<p className="text-muted-foreground text-xs">{t("users.memberPortal.adminNote")}</p>
					</CardContent>
				) : null}
			</Card>

			<JoinTeamSheet open={joinSheetOpen} onOpenChange={setJoinSheetOpen} onSubmitted={() => refetch()} />

			<AlertDialog
				open={!!leaveTarget}
				onOpenChange={(open) => {
					if (!open && !isLeaving) setLeaveTarget(null);
				}}
			>
				<AlertDialogContent data-testid="member-team-leave-dialog">
					<AlertDialogHeader>
						<AlertDialogTitle>{t("users.memberPortal.leaveTeam.title", { name: leaveTarget?.teamName ?? "" })}</AlertDialogTitle>
						<AlertDialogDescription>{t("users.memberPortal.leaveTeam.confirmDescription")}</AlertDialogDescription>
					</AlertDialogHeader>
					<AlertDialogFooter>
						<AlertDialogCancel data-testid="member-team-leave-cancel">{t("users.memberPortal.leaveTeam.cancel")}</AlertDialogCancel>
						<AlertDialogAction
							className="bg-destructive hover:bg-destructive/90"
							onClick={(e) => {
								e.preventDefault();
								void onConfirmLeave();
							}}
							disabled={isLeaving}
							data-testid="member-team-leave-confirm"
						>
							{isLeaving ? t("users.memberPortal.leaveTeam.confirming") : t("users.memberPortal.leaveTeam.confirm")}
						</AlertDialogAction>
					</AlertDialogFooter>
				</AlertDialogContent>
			</AlertDialog>
		</div>
	);
}