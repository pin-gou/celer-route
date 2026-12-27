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
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import {
	getErrorMessage,
	useAcceptMemberInvitationMutation,
	useDeclineMemberInvitationMutation,
	useListMemberInvitationsQuery,
} from "@/lib/store";
import type { MemberInvitation, MemberInvitationStatusFilter } from "@/lib/store/apis/memberInvitationsApi";
import { Link } from "@tanstack/react-router";
import { BookOpen, CheckCircle2, ClipboardList, Home, Inbox, KeyRound, RefreshCw, Settings2, Users, XCircle } from "lucide-react";
import { useMemo, useState } from "react";
import { useTranslation } from "react-i18next";
import { toast } from "sonner";

function invitationStatusVariant(status: string): "default" | "secondary" | "success" | "warning" | "destructive" {
	switch (status) {
		case "pending":
			return "warning";
		case "accepted":
			return "success";
		case "declined":
		case "revoked":
			return "destructive";
		default:
			return "secondary";
	}
}

function errorStatus(error: unknown): number | undefined {
	if (typeof error === "object" && error !== null && "status" in error) {
		const status = (error as { status?: unknown }).status;
		if (typeof status === "number") return status;
	}
	return undefined;
}

function formatDateTime(raw: string): string {
	const date = new Date(raw);
	if (Number.isNaN(date.getTime())) return raw;
	return date.toLocaleString();
}

interface AcceptedInvitation {
	team_id: string;
	team_name: string;
	role_in_team: string;
}

export default function MemberInvitationsView() {
	const { t } = useTranslation("governance-ui");
	const [statusFilter, setStatusFilter] = useState<MemberInvitationStatusFilter>("pending");
	const [acceptTarget, setAcceptTarget] = useState<MemberInvitation | null>(null);
	const [declineTarget, setDeclineTarget] = useState<MemberInvitation | null>(null);
	const [accepted, setAccepted] = useState<AcceptedInvitation | null>(null);

	const params = useMemo(() => ({ status: statusFilter, limit: 100, offset: 0 }), [statusFilter]);
	const { data, isLoading, isFetching, isError, error, refetch } = useListMemberInvitationsQuery(params);
	const [acceptInvitation, { isLoading: isAccepting }] = useAcceptMemberInvitationMutation();
	const [declineInvitation, { isLoading: isDeclining }] = useDeclineMemberInvitationMutation();

	const invitations = data?.invitations ?? [];
	const pendingCount = data?.pending_count ?? 0;

	const refreshAfterAction = () => {
		void refetch();
	};

	const onConfirmAccept = async () => {
		if (!acceptTarget || isAccepting) return;
		const target = acceptTarget;
		try {
			const res = await acceptInvitation(target.id).unwrap();
			const teamName = res.team_name || target.team_name || target.team_id;
			const role = res.role_in_team || target.role_in_team;
			toast.success(t("memberInvitations.accepted", { team: teamName }));
			setAccepted({
				team_id: res.team_id || target.team_id,
				team_name: teamName,
				role_in_team: role,
			});
			setAcceptTarget(null);
			refreshAfterAction();
		} catch (e) {
			if (errorStatus(e) === 410) {
				toast.error(t("memberInvitations.invitationUnavailable"));
			} else {
				toast.error(getErrorMessage(e));
			}
			setAcceptTarget(null);
			refreshAfterAction();
		}
	};

	const onConfirmDecline = async () => {
		if (!declineTarget || isDeclining) return;
		try {
			await declineInvitation(declineTarget.id).unwrap();
			toast.success(t("memberInvitations.declined"));
			setDeclineTarget(null);
			refreshAfterAction();
		} catch (e) {
			if (errorStatus(e) === 410) {
				toast.error(t("memberInvitations.invitationUnavailable"));
			} else {
				toast.error(getErrorMessage(e));
			}
			setDeclineTarget(null);
			refreshAfterAction();
		}
	};

	const teamLabel = (inv: MemberInvitation) => inv.team_name || inv.team_id || t("memberInvitations.unknownTeam");
	const roleLabel = (role: string) => t(`teams.role_${role}`, { defaultValue: role });
	const statusLabel = (status: string) => t(`teams.inviteStatus_${status}`, { defaultValue: status });
	const inviterLabel = (inv: MemberInvitation) => inv.inviter?.display_name || t("memberInvitations.unknownInviter");

	return (
		<div className="mx-auto max-w-5xl space-y-6 p-8" data-testid="member-invitations">
			<header className="flex flex-wrap items-end justify-between gap-3">
				<div>
					<h1 className="text-foreground flex items-center gap-2 text-2xl font-semibold" data-testid="member-invitations-title">
						<Inbox className="h-6 w-6" />
						{t("memberInvitations.title")}
					</h1>
					<p className="text-muted-foreground mt-1 text-sm">{t("memberInvitations.subtitle")}</p>
					<p className="text-muted-foreground mt-1 text-xs" data-testid="member-invitations-pending-count">
						{t("memberInvitations.pendingCount", { count: pendingCount })}
					</p>
				</div>
				<div className="flex flex-wrap items-center gap-2">
					<Select value={statusFilter} onValueChange={(value) => setStatusFilter(value as MemberInvitationStatusFilter)}>
						<SelectTrigger className="w-40" data-testid="member-invitations-status-filter">
							<SelectValue placeholder={t("memberInvitations.statusFilter")} />
						</SelectTrigger>
						<SelectContent>
							<SelectItem value="pending">{t("memberInvitations.filterPending")}</SelectItem>
							<SelectItem value="all">{t("memberInvitations.filterAll")}</SelectItem>
							<SelectItem value="expired">{statusLabel("expired")}</SelectItem>
							<SelectItem value="accepted">{statusLabel("accepted")}</SelectItem>
							<SelectItem value="declined">{statusLabel("declined")}</SelectItem>
							<SelectItem value="revoked">{statusLabel("revoked")}</SelectItem>
						</SelectContent>
					</Select>
					<Button variant="outline" onClick={() => refetch()} isLoading={isFetching} data-testid="member-invitations-refresh">
						<RefreshCw className="mr-1.5 h-4 w-4" />
						{t("memberInvitations.refresh")}
					</Button>
				</div>
			</header>

			{accepted && (
				<Card data-testid="member-invitations-accepted">
					<CardHeader>
						<CardTitle className="flex items-center gap-2 text-base">
							<CheckCircle2 className="h-4 w-4 text-green-600" />
							{t("memberInvitations.joinedTitle", { team: accepted.team_name })}
						</CardTitle>
						<CardDescription>
							{t("memberInvitations.joinedDescription", {
								team: accepted.team_name,
								role: roleLabel(accepted.role_in_team),
							})}
						</CardDescription>
					</CardHeader>
					<CardContent className="flex flex-wrap gap-2">
						<Button asChild variant="outline" size="sm">
							<Link to="/member/setup-guide" data-testid="member-invitations-accepted-setup-guide">
								<BookOpen className="mr-1.5 h-4 w-4" />
								{t("memberInvitations.goToSetupGuide")}
							</Link>
						</Button>
						<Button asChild variant="outline" size="sm">
							<Link to="/member/keys" data-testid="member-invitations-accepted-keys">
								<KeyRound className="mr-1.5 h-4 w-4" />
								{t("memberInvitations.goToKeys")}
							</Link>
						</Button>
						<Button asChild variant="outline" size="sm">
							<Link to="/member/requests" data-testid="member-invitations-accepted-requests">
								<ClipboardList className="mr-1.5 h-4 w-4" />
								{t("memberInvitations.goToRequests")}
							</Link>
						</Button>
						<Button asChild variant="outline" size="sm">
							<Link to="/member/models" data-testid="member-invitations-accepted-models">
								<BookOpen className="mr-1.5 h-4 w-4" />
								{t("memberInvitations.goToModels")}
							</Link>
						</Button>
						<Button asChild variant="outline" size="sm">
							<Link to="/member/home" data-testid="member-invitations-accepted-home">
								<Home className="mr-1.5 h-4 w-4" />
								{t("memberInvitations.goToHome")}
							</Link>
						</Button>
						{(accepted.role_in_team === "owner" || accepted.role_in_team === "admin") && accepted.team_id && (
							<Button asChild size="sm">
								<Link
									to="/member/teams/$teamId"
									params={{ teamId: accepted.team_id }}
									data-testid="member-invitations-accepted-team-workspace"
								>
									<Settings2 className="mr-1.5 h-4 w-4" />
									{t("memberInvitations.manageTeam")}
								</Link>
							</Button>
						)}
					</CardContent>
				</Card>
			)}

			{isLoading ? (
				<div className="flex min-h-[30vh] items-center justify-center" data-testid="member-invitations-loading">
					<RefreshCw className="text-muted-foreground h-6 w-6 animate-spin" />
				</div>
			) : isError ? (
				<Card data-testid="member-invitations-error">
					<CardHeader>
						<CardTitle className="text-base">{t("memberInvitations.loadFailed")}</CardTitle>
						<CardDescription>{getErrorMessage(error)}</CardDescription>
					</CardHeader>
					<CardContent>
						<Button onClick={() => refetch()} isLoading={isFetching} data-testid="member-invitations-retry">
							{t("memberInvitations.retry")}
						</Button>
					</CardContent>
				</Card>
			) : invitations.length === 0 ? (
				<Card data-testid="member-invitations-empty">
					<CardHeader>
						<CardTitle className="flex items-center gap-2 text-base">
							<Users className="h-4 w-4" />
							{statusFilter === "pending" ? t("memberInvitations.emptyPending") : t("memberInvitations.emptyFiltered")}
						</CardTitle>
						<CardDescription>
							{statusFilter === "pending" ? t("memberInvitations.emptyPendingHint") : t("memberInvitations.emptyFilteredHint")}
						</CardDescription>
					</CardHeader>
				</Card>
			) : (
				<Card>
					<CardContent className="p-0">
						<Table data-testid="member-invitations-table">
							<TableHeader>
								<TableRow>
									<TableHead>{t("memberInvitations.colTeam")}</TableHead>
									<TableHead>{t("memberInvitations.colRole")}</TableHead>
									<TableHead>{t("memberInvitations.colInviter")}</TableHead>
									<TableHead>{t("memberInvitations.colExpires")}</TableHead>
									<TableHead>{t("memberInvitations.colStatus")}</TableHead>
									<TableHead className="text-right">{t("memberInvitations.colActions")}</TableHead>
								</TableRow>
							</TableHeader>
							<TableBody>
								{invitations.map((inv) => (
									<TableRow key={inv.id} data-testid={`member-invitation-row-${inv.id}`}>
										<TableCell className="font-medium" data-testid={`member-invitation-team-${inv.id}`}>
											{teamLabel(inv)}
										</TableCell>
										<TableCell data-testid={`member-invitation-role-${inv.id}`}>
											<Badge variant="outline">{roleLabel(inv.role_in_team)}</Badge>
										</TableCell>
										<TableCell className="text-sm" data-testid={`member-invitation-inviter-${inv.id}`}>
											{inviterLabel(inv)}
										</TableCell>
										<TableCell
											className="text-muted-foreground text-xs whitespace-nowrap"
											data-testid={`member-invitation-expires-${inv.id}`}
										>
											{formatDateTime(inv.expires_at)}
										</TableCell>
										<TableCell data-testid={`member-invitation-status-${inv.id}`}>
											<Badge variant={invitationStatusVariant(inv.status)}>{statusLabel(inv.status)}</Badge>
										</TableCell>
										<TableCell className="text-right">
											{inv.actionable && inv.can_accept && inv.can_decline ? (
												<div className="flex justify-end gap-1.5">
													<Button size="sm" onClick={() => setAcceptTarget(inv)} data-testid={`member-invitation-accept-${inv.id}`}>
														{t("memberInvitations.accept")}
													</Button>
													<Button
														size="sm"
														variant="outline"
														onClick={() => setDeclineTarget(inv)}
														data-testid={`member-invitation-decline-${inv.id}`}
													>
														{t("memberInvitations.decline")}
													</Button>
												</div>
											) : (
												<span className="text-muted-foreground text-xs" data-testid={`member-invitation-unavailable-${inv.id}`}>
													{t("memberInvitations.unavailableAction")}
												</span>
											)}
										</TableCell>
									</TableRow>
								))}
							</TableBody>
						</Table>
					</CardContent>
				</Card>
			)}

			<AlertDialog open={!!acceptTarget} onOpenChange={(open) => !open && setAcceptTarget(null)}>
				<AlertDialogContent data-testid="member-invitation-accept-dialog">
					<AlertDialogHeader>
						<AlertDialogTitle>{t("memberInvitations.acceptTitle")}</AlertDialogTitle>
						<AlertDialogDescription>
							{acceptTarget
								? t("memberInvitations.acceptDescription", {
										team: teamLabel(acceptTarget),
										role: roleLabel(acceptTarget.role_in_team),
									})
								: ""}
						</AlertDialogDescription>
					</AlertDialogHeader>
					<AlertDialogFooter>
						<AlertDialogCancel data-testid="member-invitation-accept-cancel" disabled={isAccepting}>
							{t("memberInvitations.cancel")}
						</AlertDialogCancel>
						<AlertDialogAction
							onClick={(e) => {
								e.preventDefault();
								void onConfirmAccept();
							}}
							disabled={isAccepting}
							data-testid="member-invitation-accept-confirm"
						>
							{t("memberInvitations.confirmAccept")}
						</AlertDialogAction>
					</AlertDialogFooter>
				</AlertDialogContent>
			</AlertDialog>

			<AlertDialog open={!!declineTarget} onOpenChange={(open) => !open && setDeclineTarget(null)}>
				<AlertDialogContent data-testid="member-invitation-decline-dialog">
					<AlertDialogHeader>
						<AlertDialogTitle>{t("memberInvitations.declineTitle")}</AlertDialogTitle>
						<AlertDialogDescription>
							{declineTarget ? t("memberInvitations.declineDescription", { team: teamLabel(declineTarget) }) : ""}
						</AlertDialogDescription>
					</AlertDialogHeader>
					<AlertDialogFooter>
						<AlertDialogCancel data-testid="member-invitation-decline-cancel" disabled={isDeclining}>
							{t("memberInvitations.cancel")}
						</AlertDialogCancel>
						<AlertDialogAction
							onClick={(e) => {
								e.preventDefault();
								void onConfirmDecline();
							}}
							disabled={isDeclining}
							data-testid="member-invitation-decline-confirm"
						>
							<XCircle className="mr-1.5 h-4 w-4" />
							{t("memberInvitations.confirmDecline")}
						</AlertDialogAction>
					</AlertDialogFooter>
				</AlertDialogContent>
			</AlertDialog>
		</div>
	);
}