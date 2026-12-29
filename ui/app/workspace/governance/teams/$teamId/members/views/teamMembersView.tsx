import { Badge } from "@/components/ui/badge";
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
import { Card, CardContent, CardDescription, CardHeader } from "@/components/ui/card";
import {
	DropdownMenu,
	DropdownMenuContent,
	DropdownMenuItem,
	DropdownMenuSeparator,
	DropdownMenuTrigger,
} from "@/components/ui/dropdownMenu";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Sheet, SheetContent, SheetDescription, SheetFooter, SheetHeader, SheetTitle } from "@/components/ui/sheet";
import { Skeleton } from "@/components/ui/skeleton";
import { Table, TableBody, TableCaption, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import {
	getErrorMessage,
	useCreateTeamInvitationMutation,
	useGetTeamQuery,
	useGetVirtualKeysQuery,
	useListTeamInvitationsQuery,
	useListTeamMembersQuery,
	useListUsersQuery,
	useRemoveTeamMemberMutation,
	useResendTeamInvitationMutation,
	useRevokeTeamInvitationMutation,
	useUpdateTeamMemberRoleMutation,
} from "@/lib/store";
import EmailDeliveryStatusView from "@/components/emailDeliveryStatus";
import { useCopyToClipboard } from "@/hooks/useCopyToClipboard";
import { useDebouncedValue } from "@/hooks/useDebounce";
import type { EmailDeliveryStatus, TeamMember, TeamRole } from "@/lib/store/apis/teamsApi";
import { localizeSecurityErrorMessage } from "@/lib/utils/securityErrorMessages";
import { Link, useParams } from "@tanstack/react-router";
import {
	AlertTriangle,
	ArrowLeft,
	Copy as CopyGlyph,
	Gauge,
	Loader2,
	MoreHorizontal,
	RefreshCw,
	Shield,
	Trash2,
	UserMinus,
	UserPlus,
	Users,
} from "lucide-react";
import { useState } from "react";
import { useTranslation } from "react-i18next";
import { toast } from "sonner";
import { TeamErrorPage } from "../../views/teamSectionStates";
import MemberQuotaSheet from "./memberQuotaSheet";

// TeamMembersView — the dedicated /workspace/governance/teams/$teamId/members
// page. Surfaces the member roster + outstanding invitations + invite
// sheet that used to live in the right-rail of the team-detail view.
// Moving them to a dedicated route means admins can deep-link to
// "send an invite" without first loading the full team detail, and
// keeps the model-policies section (US21) the only thing that has to
// share the team-detail surface with.
export default function TeamMembersView() {
	const { teamId } = useParams({ from: "/workspace/governance/teams/$teamId/members" });
	const { t } = useTranslation("governance-ui");
	const { copy } = useCopyToClipboard({ successMessage: t("teams.inviteLinkCopied") });

	const [inviteSheetOpen, setInviteSheetOpen] = useState(false);
	const [pendingRevoke, setPendingRevoke] = useState<string | null>(null);
	const [inviteLink, setInviteLink] = useState<{
		token: string;
		link: string;
		email: string;
		emailStatus?: string;
		emailDelivery?: EmailDeliveryStatus;
	} | null>(null);
	const [quotaMember, setQuotaMember] = useState<TeamMember | null>(null);
	const [resendingID, setResendingID] = useState<string | null>(null);
	const [invitationStatusFilter, setInvitationStatusFilter] = useState("all");

	const {
		data: teamResp,
		isLoading: teamLoading,
		error: teamError,
		isFetching: teamFetching,
		refetch: refetchTeam,
	} = useGetTeamQuery(teamId);
	const team = teamResp?.team;
	const { data: teamKeysData } = useGetVirtualKeysQuery({ team_id: teamId, limit: 100 });
	// Same query/key as the team-detail guide, so RTK Query reuses one cache
	// entry instead of firing a second request when both pages mount.
	const hasSharedKeys = (teamKeysData?.virtual_keys ?? []).some((vk) => vk.team_id === teamId && !vk.user_id);
	const showSharedKeysBanner = !!teamKeysData && !hasSharedKeys;
	const {
		data: membersData,
		isLoading: membersLoading,
		isError: membersError,
		error: membersErrorObj,
		refetch: refetchMembers,
	} = useListTeamMembersQuery(teamId);
	const {
		data: invitationsData,
		isLoading: invitationsLoading,
		isError: invitationsError,
		error: invitationsErrorObj,
		refetch: refetchInvitations,
	} = useListTeamInvitationsQuery({
		teamID: teamId,
		status: invitationStatusFilter === "all" ? undefined : invitationStatusFilter,
	});

	const [createTeamInvitation, { isLoading: isCreatingInvite }] = useCreateTeamInvitationMutation();
	const [revokeTeamInvitation] = useRevokeTeamInvitationMutation();
	const [resendTeamInvitation] = useResendTeamInvitationMutation();

	const members = membersData?.members ?? [];
	const invitations = invitationsData?.invitations ?? [];

	const onCreateInvite = async (email: string, role: TeamRole) => {
		try {
			const res = await createTeamInvitation({ teamID: teamId, body: { email, role } }).unwrap();
			setInviteLink({
				token: res.token,
				link: res.link,
				email,
				emailStatus: res.email_status ?? res.invitation?.email_delivery?.status,
				emailDelivery: res.email_delivery ?? res.invitation?.email_delivery,
			});
			toast.success(t("teams.inviteSuccess", { email }));
			setInviteSheetOpen(false);
		} catch (e) {
			toast.error(localizeSecurityErrorMessage(getErrorMessage(e), t));
		}
	};

	const onRevoke = async (invitationID: string) => {
		try {
			await revokeTeamInvitation({ teamID: teamId, invitationID }).unwrap();
			toast.success(t("teams.inviteRevoked"));
			setPendingRevoke(null);
		} catch (e) {
			toast.error(localizeSecurityErrorMessage(getErrorMessage(e), t));
		}
	};

	const copyInvitationLink = (token?: string) => {
		if (!token) return;
		const origin = typeof window !== "undefined" ? window.location.origin : "";
		copy(`${origin}/invite/${token}`);
	};

	const onResend = async (invitationID: string) => {
		setResendingID(invitationID);
		try {
			const res = await resendTeamInvitation({ teamID: teamId, invitationID }).unwrap();
			const inv = invitations.find((item) => item.id === invitationID);
			setInviteLink({
				token: res.token,
				link: res.link,
				email: inv?.email ?? "",
				emailStatus: res.email_status ?? res.email_delivery?.status,
				emailDelivery: res.email_delivery,
			});
			toast.success(t("teams.inviteResent"));
		} catch (e) {
			toast.error(localizeSecurityErrorMessage(getErrorMessage(e), t));
		} finally {
			setResendingID(null);
		}
	};

	if (teamLoading) {
		return (
			<div className="mx-auto flex h-full w-full max-w-6xl flex-col gap-6 p-6 md:p-8" data-testid="team-members-loading" aria-busy="true">
				<span className="sr-only">{t("teams.loading")}</span>
				<div className="flex flex-wrap items-start justify-between gap-3">
					<div className="flex min-w-0 items-center gap-3">
						<Skeleton className="h-9 w-9 shrink-0" />
						<div className="min-w-0 space-y-2">
							<Skeleton className="h-7 w-32 max-w-full" />
							<Skeleton className="h-3 w-48 max-w-full" />
						</div>
					</div>
					<Skeleton className="h-8 w-28" />
				</div>
				<Skeleton className="h-64 w-full" />
				<Skeleton className="h-48 w-full" />
			</div>
		);
	}

	if (teamError || !team) {
		return (
			<TeamErrorPage
				testId="team-members-not-found"
				title={teamError ? t("teams.loadFailed") : t("teams.teamNotFound")}
				description={teamError ? getErrorMessage(teamError) : t("teams.teamNotFoundDesc")}
			>
				<Button asChild variant="outline">
					<Link to="/workspace/governance/teams/$teamId" params={{ teamId }} data-testid="team-members-back-not-found">
						{t("teams.back")}
					</Link>
				</Button>
				{teamError ? (
					<Button type="button" onClick={() => void refetchTeam?.()} isLoading={teamFetching} data-testid="team-members-retry">
						{!teamFetching && <RefreshCw className="h-4 w-4" />}
						{t("common:action.retry")}
					</Button>
				) : null}
			</TeamErrorPage>
		);
	}

	return (
		<div className="mx-auto flex h-full w-full max-w-6xl flex-col gap-6 p-6 md:p-8" data-testid={`team-members-${teamId}`}>
			<header className="flex flex-wrap items-start justify-between gap-3">
				<div className="flex min-w-0 items-start gap-3">
					<Button asChild variant="ghost" size="icon" className="shrink-0">
						<Link
							to="/workspace/governance/teams/$teamId"
							params={{ teamId }}
							data-testid="team-members-back"
							aria-label={t("teams.back")}
							title={t("teams.back")}
						>
							<ArrowLeft className="h-4 w-4" />
						</Link>
					</Button>
					<div className="min-w-0">
						<h1 className="text-foreground text-2xl font-semibold">{t("teams.membersTitle")}</h1>
						<p className="text-muted-foreground mt-1 font-mono text-xs break-all">{team.name}</p>
					</div>
				</div>
				<div className="flex flex-wrap items-center gap-2">
					<Button onClick={() => setInviteSheetOpen(true)} data-testid="team-members-invite">
						<UserPlus className="h-4 w-4" /> {t("teams.invite")}
					</Button>
				</div>
			</header>

			{showSharedKeysBanner && (
				<div
					className="flex flex-wrap items-start justify-between gap-3 rounded-md border border-amber-500/50 bg-amber-500/10 p-4"
					data-testid="team-members-shared-keys-banner"
					role="status"
				>
					<div className="flex min-w-0 items-start gap-2">
						<AlertTriangle className="mt-0.5 h-5 w-5 shrink-0 text-amber-600" />
						<div className="space-y-1">
							<p className="text-sm font-semibold">{t("teams.sharedKeys.bannerTitle")}</p>
							<p className="text-muted-foreground text-sm">{t("teams.sharedKeys.bannerDesc")}</p>
						</div>
					</div>
					<Button asChild variant="outline" size="sm" data-testid="team-members-shared-keys-banner-link">
						<Link to="/workspace/config/api-keys" search={{ create: "1", owner: "team", team_id: teamId, scope_team_id: teamId }}>
							{t("teams.sharedKeys.bannerAction")}
						</Link>
					</Button>
				</div>
			)}

			<section aria-labelledby="team-members-heading">
				<header className="mb-2 flex flex-wrap items-center gap-2">
					<Users className="h-4 w-4" />
					<h2 id="team-members-heading" className="text-lg font-semibold">
						{t("teams.membersTitle")}
					</h2>
					<span className="text-muted-foreground text-sm">({members.length})</span>
				</header>
				<p className="text-muted-foreground mb-2 text-xs md:hidden">{t("teams.tableScrollHint")}</p>
				<div className="border-border bg-card rounded-sm border">
					<Table>
						<TableCaption className="sr-only">{t("teams.membersTitle")}</TableCaption>
						<TableHeader>
							<TableRow>
								<TableHead>{t("teams.col_email")}</TableHead>
								<TableHead>{t("teams.col_display_name")}</TableHead>
								<TableHead>{t("teams.col_role")}</TableHead>
								<TableHead>{t("teams.col_status")}</TableHead>
								<TableHead>{t("teams.col_user_status")}</TableHead>
								<TableHead>{t("teams.col_joined")}</TableHead>
								<TableHead className="w-24 text-right">{t("teams.col_actions")}</TableHead>
							</TableRow>
						</TableHeader>
						<TableBody>
							{membersLoading ? (
								<TableSkeletonRows columns={7} testIdPrefix="team-members-table-loading" />
							) : membersError ? (
								<TableRow>
									<TableCell colSpan={7} className="py-6">
										<div
											role="alert"
											className="text-muted-foreground flex flex-wrap items-center justify-center gap-3 text-sm"
											data-testid="team-members-error"
										>
											<span>{getErrorMessage(membersErrorObj) || t("teams.membersLoadFailed")}</span>
											<Button
												type="button"
												variant="outline"
												size="sm"
												onClick={() => void refetchMembers?.()}
												data-testid="team-members-list-retry"
											>
												<RefreshCw className="h-3.5 w-3.5" />
												{t("common:action.retry")}
											</Button>
										</div>
									</TableCell>
								</TableRow>
							) : members.length === 0 ? (
								<TableRow>
									<TableCell colSpan={7} className="py-6">
										<div className="flex flex-col items-center gap-3 text-center text-sm">
											<p className="text-muted-foreground">{t("teams.noMembers")}</p>
											<Button
												type="button"
												size="sm"
												variant="outline"
												onClick={() => setInviteSheetOpen(true)}
												data-testid="team-members-empty-invite"
											>
												<UserPlus className="h-3.5 w-3.5" />
												{t("teams.invite")}
											</Button>
										</div>
									</TableCell>
								</TableRow>
							) : (
								members.map((m) => <MemberRow key={m.id} teamID={teamId} member={m} onConfigureQuota={() => setQuotaMember(m)} />)
							)}
						</TableBody>
					</Table>
				</div>
			</section>

			<section aria-labelledby="team-invitations-heading">
				<header className="mb-2 flex flex-wrap items-center gap-2">
					<UserPlus className="h-4 w-4" />
					<h2 id="team-invitations-heading" className="text-lg font-semibold">
						{t("teams.invitationsTitle")}
					</h2>
					<span className="text-muted-foreground text-sm">({invitations.length})</span>
					<div className="ml-auto">
						<Select value={invitationStatusFilter} onValueChange={setInvitationStatusFilter}>
							<SelectTrigger className="w-36" aria-label={t("teams.inviteFilterStatus")} data-testid="team-invitations-status-filter">
								<SelectValue placeholder={t("teams.inviteFilterStatus")} />
							</SelectTrigger>
							<SelectContent>
								<SelectItem value="all">{t("teams.inviteFilterAll")}</SelectItem>
								{["pending", "expired", "accepted", "declined", "revoked"].map((status) => (
									<SelectItem key={status} value={status}>
										{t(`teams.inviteStatus_${status}`)}
									</SelectItem>
								))}
							</SelectContent>
						</Select>
					</div>
				</header>
				<p className="text-muted-foreground mb-2 text-xs md:hidden">{t("teams.tableScrollHint")}</p>
				<div className="border-border bg-card rounded-sm border">
					<Table>
						<TableCaption className="sr-only">{t("teams.invitationsTitle")}</TableCaption>
						<TableHeader>
							<TableRow>
								<TableHead>{t("teams.col_email")}</TableHead>
								<TableHead>{t("teams.col_role")}</TableHead>
								<TableHead>{t("teams.col_status")}</TableHead>
								<TableHead>{t("emailDelivery.label")}</TableHead>
								<TableHead>{t("teams.col_expires")}</TableHead>
								<TableHead className="w-12 text-right">{t("teams.col_actions")}</TableHead>
							</TableRow>
						</TableHeader>
						<TableBody>
							{invitationsLoading ? (
								<TableSkeletonRows columns={6} testIdPrefix="team-invitations-table-loading" />
							) : invitationsError ? (
								<TableRow>
									<TableCell colSpan={6} className="py-6">
										<div
											role="alert"
											className="text-muted-foreground flex flex-wrap items-center justify-center gap-3 text-sm"
											data-testid="team-invitations-error"
										>
											<span>{getErrorMessage(invitationsErrorObj) || t("teams.invitationsLoadFailed")}</span>
											<Button
												type="button"
												variant="outline"
												size="sm"
												onClick={() => void refetchInvitations?.()}
												data-testid="team-invitations-list-retry"
											>
												<RefreshCw className="h-3.5 w-3.5" />
												{t("common:action.retry")}
											</Button>
										</div>
									</TableCell>
								</TableRow>
							) : invitations.length === 0 ? (
								<TableRow>
									<TableCell colSpan={6} className="py-6">
										<div className="flex flex-col items-center gap-3 text-center text-sm">
											<p className="text-muted-foreground">{t("teams.noInvitations")}</p>
											<Button
												type="button"
												size="sm"
												variant="outline"
												onClick={() => setInviteSheetOpen(true)}
												data-testid="team-invitations-empty-invite"
											>
												<UserPlus className="h-3.5 w-3.5" />
												{t("teams.invite")}
											</Button>
										</div>
									</TableCell>
								</TableRow>
							) : (
								invitations.map((inv) => (
									<TableRow key={inv.id} data-testid={`team-invitation-${inv.id}`}>
										<TableCell className="font-mono text-xs">{inv.email}</TableCell>
										<TableCell>
											<Badge variant="outline">{t(`teams.role_${inv.role_in_team}`, { defaultValue: inv.role_in_team })}</Badge>
										</TableCell>
										<TableCell>
											<Badge variant={inv.status === "pending" ? "default" : inv.status === "accepted" ? "secondary" : "outline"}>
												{t(`teams.inviteStatus_${inv.status}`)}
											</Badge>
										</TableCell>
										<TableCell>
											<EmailDeliveryStatusView
												status={inv.email_status ?? inv.email_delivery?.status}
												lastError={inv.email_delivery?.last_error}
												testID={`team-invitation-email-${inv.id}`}
												showHint={false}
											/>
										</TableCell>
										<TableCell className="text-muted-foreground text-xs">{new Date(inv.expires_at).toLocaleString()}</TableCell>
										<TableCell className="text-right">
											{(inv.resendable ?? inv.status === "pending") && (
												<div className="flex items-center justify-end gap-1">
													<Button
														variant="ghost"
														size="icon"
														disabled={!inv.token}
														title={t("teams.copyLink")}
														aria-label={t("teams.copyLink")}
														onClick={() => copyInvitationLink(inv.token)}
														data-testid={`team-invitation-copy-${inv.id}`}
													>
														<CopyGlyph className="h-4 w-4" />
													</Button>
													<Button
														variant="ghost"
														size="icon"
														disabled={resendingID === inv.id}
														title={t("teams.resendLink")}
														aria-label={t("teams.resendLink")}
														onClick={() => onResend(inv.id)}
														data-testid={`team-invitation-resend-${inv.id}`}
													>
														{resendingID === inv.id ? <Loader2 className="h-4 w-4 animate-spin" /> : <RefreshCw className="h-4 w-4" />}
													</Button>
													<Button
														variant="ghost"
														size="icon"
														title={t("teams.confirmRevoke")}
														aria-label={t("teams.confirmRevoke")}
														onClick={() => setPendingRevoke(inv.id)}
														data-testid={`team-invitation-revoke-${inv.id}`}
													>
														<Trash2 className="h-4 w-4" />
													</Button>
												</div>
											)}
										</TableCell>
									</TableRow>
								))
							)}
						</TableBody>
					</Table>
				</div>
			</section>

			{pendingRevoke && (
				<Card data-testid="team-members-revoke-confirm">
					<CardHeader>
						<div className="min-w-0 space-y-1">
							<h2 className="text-base leading-none font-semibold">{t("teams.revokeConfirmTitle")}</h2>
							<CardDescription>{t("teams.revokeConfirmDesc")}</CardDescription>
						</div>
					</CardHeader>
					<CardContent className="flex flex-wrap gap-2">
						<Button variant="destructive" onClick={() => onRevoke(pendingRevoke)} data-testid="team-members-revoke-confirm-action">
							{t("teams.confirmRevoke")}
						</Button>
						<Button variant="outline" onClick={() => setPendingRevoke(null)}>
							{t("teams.cancel")}
						</Button>
					</CardContent>
				</Card>
			)}

			{inviteLink && (
				<Card data-testid="team-members-invite-link">
					<CardHeader>
						<div className="min-w-0 space-y-1">
							<h2 className="text-base leading-none font-semibold">{t("teams.inviteLinkTitle", { email: inviteLink.email })}</h2>
							<CardDescription>{t("teams.inviteLinkDesc")}</CardDescription>
						</div>
					</CardHeader>
					<CardContent className="space-y-3">
						<EmailDeliveryStatusView
							status={inviteLink.emailStatus}
							lastError={inviteLink.emailDelivery?.last_error}
							testID="team-members-invite-email-status"
						/>
						<div className="bg-muted flex items-center gap-2 rounded-sm p-3 font-mono text-xs">
							<code className="flex-1 break-all" data-testid="team-members-invite-token">
								{inviteLink.token}
							</code>
							<Button
								variant="ghost"
								size="icon"
								onClick={() => copy(inviteLink.token)}
								title={t("teams.copyInviteToken")}
								aria-label={t("teams.copyInviteToken")}
								data-testid="team-members-invite-token-copy"
							>
								<CopyGlyph className="h-4 w-4" />
							</Button>
						</div>
						{(() => {
							const origin = typeof window !== "undefined" ? window.location.origin : "";
							const fullLink = `${origin}${inviteLink.link}`;
							return (
								<div className="space-y-2">
									<p className="text-muted-foreground text-sm">{t("teams.inviteLinkUrl", { link: inviteLink.link })}</p>
									<div className="bg-muted flex items-center gap-2 rounded-sm p-3 font-mono text-xs">
										<a
											href={fullLink}
											target="_blank"
											rel="noreferrer"
											className="text-primary flex-1 break-all underline-offset-2 hover:underline"
											data-testid="team-members-invite-link-full"
										>
											{fullLink}
										</a>
										<Button
											variant="ghost"
											size="icon"
											onClick={() => copy(fullLink)}
											title={t("teams.copyFullLink")}
											aria-label={t("teams.copyFullLink")}
											data-testid="team-members-invite-link-copy"
										>
											<CopyGlyph className="h-4 w-4" />
										</Button>
									</div>
								</div>
							);
						})()}
					</CardContent>
				</Card>
			)}

			<InviteSheet open={inviteSheetOpen} onOpenChange={setInviteSheetOpen} onSubmit={onCreateInvite} isSubmitting={isCreatingInvite} />
			{quotaMember && (
				<MemberQuotaSheet
					member={quotaMember}
					open
					onOpenChange={(next) => {
						if (!next) setQuotaMember(null);
					}}
				/>
			)}
			<button hidden onClick={() => refetchMembers()} data-testid="team-members-refetch" />
		</div>
	);
}

const TEAM_ROLES: TeamRole[] = ["owner", "admin", "member"];

function TableSkeletonRows({ columns, rows = 3, testIdPrefix }: { columns: number; rows?: number; testIdPrefix: string }) {
	return (
		<>
			{Array.from({ length: rows }, (_, rowIndex) => (
				<TableRow key={`loading-row-${rowIndex}`} data-testid={`${testIdPrefix}-row-${rowIndex}`}>
					{Array.from({ length: columns }, (_, cellIndex) => (
						<TableCell key={`loading-cell-${cellIndex}`}>
							<Skeleton className="h-5 w-full" />
						</TableCell>
					))}
				</TableRow>
			))}
		</>
	);
}

function errorStatus(error: unknown): number | undefined {
	if (typeof error === "object" && error && "status" in error) {
		const status = (error as { status?: unknown }).status;
		return typeof status === "number" ? status : undefined;
	}
	return undefined;
}

function MemberRow({ teamID, member, onConfigureQuota }: { teamID: string; member: TeamMember; onConfigureQuota: () => void }) {
	const { t } = useTranslation("governance-ui");
	const [updateRole, { isLoading: isUpdatingRole }] = useUpdateTeamMemberRoleMutation();
	const [removeMember, { isLoading: isRemoving }] = useRemoveTeamMemberMutation();
	const [confirmRemoveOpen, setConfirmRemoveOpen] = useState(false);
	const [rolePickerOpen, setRolePickerOpen] = useState(false);

	const memberLabel = member.display_name || member.email || member.user_id;

	const onRoleChange = async (nextRole: TeamRole) => {
		if (nextRole === member.role_in_team) {
			setRolePickerOpen(false);
			return;
		}
		try {
			await updateRole({ teamID, userID: member.user_id, role_in_team: nextRole }).unwrap();
			toast.success(t("teams.memberAction.roleUpdated"));
			setRolePickerOpen(false);
		} catch (e) {
			toast.error(errorStatus(e) === 409 ? t("teams.memberAction.lastOwnerError") : localizeSecurityErrorMessage(getErrorMessage(e), t));
		}
	};

	const onRemove = async () => {
		try {
			const res = await removeMember({ teamID, userID: member.user_id }).unwrap();
			const disabledCount = res.disabled_virtual_keys?.length ?? 0;
			toast.success(
				disabledCount > 0 ? t("teams.memberAction.removedWithKeys", { count: disabledCount }) : t("teams.memberAction.removed"),
			);
			setConfirmRemoveOpen(false);
		} catch (e) {
			toast.error(errorStatus(e) === 409 ? t("teams.memberAction.lastOwnerError") : localizeSecurityErrorMessage(getErrorMessage(e), t));
		}
	};

	return (
		<TableRow data-testid={`team-member-${member.id}`}>
			<TableCell className="font-mono text-xs">{member.email ?? <span className="text-muted-foreground">—</span>}</TableCell>
			<TableCell>{member.display_name ?? <span className="text-muted-foreground">—</span>}</TableCell>
			<TableCell>
				<Badge variant="outline">{t(`teams.role_${member.role_in_team}`, { defaultValue: member.role_in_team })}</Badge>
			</TableCell>
			<TableCell>
				<Badge variant={member.status === "active" ? "default" : "secondary"}>{t(`teams.memberStatus_${member.status}`)}</Badge>
			</TableCell>
			<TableCell className="text-muted-foreground text-xs">
				{member.user_status ? t(`teams.userStatus_${member.user_status}`) : "—"}
			</TableCell>
			<TableCell className="text-muted-foreground text-xs">{new Date(member.joined_at).toLocaleDateString()}</TableCell>
			<TableCell className="text-right">
				<div className="flex items-center justify-end gap-1">
					<Button
						variant="ghost"
						size="sm"
						onClick={onConfigureQuota}
						title={t("teams.memberQuota.scopeHintShort")}
						aria-label={t("teams.memberQuota.configureAria", { name: memberLabel })}
						data-testid={`team-member-quota-${member.user_id}`}
					>
						<Gauge className="mr-1 h-4 w-4" />
						{t("teams.memberQuota.configure")}
					</Button>
					<DropdownMenu>
						<DropdownMenuTrigger asChild>
							<Button
								variant="ghost"
								size="icon"
								disabled={isUpdatingRole || isRemoving}
								aria-label={t("teams.memberAction.actionsAria", { name: memberLabel })}
								title={t("teams.memberAction.actionsAria", { name: memberLabel })}
								data-testid={`team-member-actions-${member.user_id}`}
							>
								<MoreHorizontal className="h-4 w-4" />
							</Button>
						</DropdownMenuTrigger>
						<DropdownMenuContent align="end">
							<DropdownMenuItem onClick={() => setRolePickerOpen(true)} data-testid={`team-member-role-${member.user_id}`}>
								<Shield className="mr-2 h-4 w-4" />
								{t("teams.memberAction.changeRole")}
							</DropdownMenuItem>
							<DropdownMenuSeparator />
							<DropdownMenuItem
								onClick={() => setConfirmRemoveOpen(true)}
								className="text-destructive focus:text-destructive"
								data-testid={`team-member-remove-${member.user_id}`}
							>
								<UserMinus className="mr-2 h-4 w-4" />
								{t("teams.memberAction.remove")}
							</DropdownMenuItem>
						</DropdownMenuContent>
					</DropdownMenu>
				</div>

				<AlertDialog open={rolePickerOpen} onOpenChange={setRolePickerOpen}>
					<AlertDialogContent data-testid={`team-member-role-dialog-${member.user_id}`}>
						<AlertDialogHeader>
							<AlertDialogTitle>{t("teams.memberAction.changeRoleTitle")}</AlertDialogTitle>
							<AlertDialogDescription>{t("teams.memberAction.changeRoleDesc", { name: memberLabel })}</AlertDialogDescription>
						</AlertDialogHeader>
						<div className="flex flex-col gap-2 py-2">
							{TEAM_ROLES.map((role) => (
								<Button
									key={role}
									variant={role === member.role_in_team ? "default" : "outline"}
									disabled={role === member.role_in_team || isUpdatingRole}
									onClick={() => onRoleChange(role)}
									data-testid={`team-member-role-option-${member.user_id}-${role}`}
								>
									{t(`teams.role_${role}`)}
								</Button>
							))}
						</div>
						<AlertDialogFooter>
							<AlertDialogCancel>{t("teams.cancel")}</AlertDialogCancel>
						</AlertDialogFooter>
					</AlertDialogContent>
				</AlertDialog>

				<AlertDialog open={confirmRemoveOpen} onOpenChange={setConfirmRemoveOpen}>
					<AlertDialogContent>
						<AlertDialogHeader>
							<AlertDialogTitle>{t("teams.memberAction.removeTitle")}</AlertDialogTitle>
							<AlertDialogDescription>{t("teams.memberAction.removeDesc", { name: memberLabel })}</AlertDialogDescription>
						</AlertDialogHeader>
						<AlertDialogFooter>
							<AlertDialogCancel>{t("teams.cancel")}</AlertDialogCancel>
							<AlertDialogAction onClick={onRemove} disabled={isRemoving} data-testid="team-member-remove-confirm">
								{t("teams.memberAction.confirmRemove")}
							</AlertDialogAction>
						</AlertDialogFooter>
					</AlertDialogContent>
				</AlertDialog>
			</TableCell>
		</TableRow>
	);
}

function InviteSheet({
	open,
	onOpenChange,
	onSubmit,
	isSubmitting,
}: {
	open: boolean;
	onOpenChange: (open: boolean) => void;
	onSubmit: (email: string, role: TeamRole) => Promise<void>;
	isSubmitting: boolean;
}) {
	const { t } = useTranslation("governance-ui");
	const [email, setEmail] = useState("");
	const [role, setRole] = useState<TeamRole>("member");
	const [userSearch, setUserSearch] = useState("");
	const debouncedUserSearch = (useDebouncedValue(userSearch, 300) as string) || "";
	const { data: userResults, isFetching: usersFetching } = useListUsersQuery(
		{ search: debouncedUserSearch.trim(), status: "active", limit: 8 },
		{ skip: !open || !debouncedUserSearch.trim() },
	);

	const [initialized, setInitialized] = useState(false);
	if (open && !initialized) {
		setEmail("");
		setRole("member");
		setUserSearch("");
		setInitialized(true);
	}
	if (!open && initialized) setInitialized(false);

	const handleSubmit = async (e: React.FormEvent<HTMLFormElement>) => {
		e.preventDefault();
		if (!email.trim()) return;
		await onSubmit(email.trim(), role);
	};

	return (
		<Sheet open={open} onOpenChange={onOpenChange}>
			<SheetContent className="w-full sm:max-w-md" data-testid="team-members-invite-sheet">
				<SheetHeader>
					<SheetTitle>{t("teams.invite")}</SheetTitle>
					<SheetDescription>{t("teams.inviteSheetDesc")}</SheetDescription>
				</SheetHeader>
				<form onSubmit={handleSubmit} className="space-y-4 px-4 pb-4">
					<div className="space-y-2">
						<Label htmlFor="members-invite-user-search">{t("teams.inviteExistingUser")}</Label>
						<Input
							id="members-invite-user-search"
							type="search"
							value={userSearch}
							onChange={(e) => setUserSearch(e.target.value)}
							placeholder={t("teams.inviteExistingUserPlaceholder")}
							aria-describedby="members-invite-user-search-hint"
							data-testid="team-members-invite-user-search"
						/>
						<p id="members-invite-user-search-hint" className="text-muted-foreground text-sm">
							{t("teams.inviteExistingUserHint")}
						</p>
						{debouncedUserSearch.trim() ? (
							<div
								className="border-border bg-card space-y-1 rounded-sm border p-1"
								data-testid="team-members-invite-user-results"
								aria-live="polite"
							>
								{usersFetching ? (
									<p className="text-muted-foreground flex items-center gap-1 p-2 text-xs">
										<Loader2 className="h-3 w-3 animate-spin" />
										{t("teams.loading")}
									</p>
								) : (userResults?.users?.length ?? 0) === 0 ? (
									<p className="text-muted-foreground p-2 text-sm" data-testid="team-members-invite-user-no-results">
										{t("teams.inviteExistingUserNoResults")}
									</p>
								) : (
									(userResults?.users ?? []).map((user) => (
										<Button
											key={user.id}
											type="button"
											variant="ghost"
											size="sm"
											className="h-auto w-full flex-col items-start py-1.5 text-left"
											onClick={() => {
												setEmail(user.email);
												setUserSearch("");
											}}
											data-testid={`team-members-invite-user-option-${user.id}`}
										>
											<span className="text-xs font-medium">{user.display_name || user.email}</span>
											<span className="text-muted-foreground text-xs">{user.email}</span>
										</Button>
									))
								)}
							</div>
						) : null}
					</div>
					<div className="space-y-2">
						<Label htmlFor="members-invite-email">{t("teams.col_email")}</Label>
						<Input
							id="members-invite-email"
							type="email"
							value={email}
							onChange={(e) => setEmail(e.target.value)}
							required
							data-testid="team-members-invite-email"
						/>
					</div>
					<div className="space-y-2">
						<Label htmlFor="members-invite-role">{t("teams.col_role")}</Label>
						<Select value={role} onValueChange={(v) => setRole(v as TeamRole)}>
							<SelectTrigger id="members-invite-role" data-testid="team-members-invite-role">
								<SelectValue />
							</SelectTrigger>
							<SelectContent>
								{TEAM_ROLES.map((r) => (
									<SelectItem key={r} value={r}>
										{t(`teams.role_${r}`)}
									</SelectItem>
								))}
							</SelectContent>
						</Select>
					</div>
					<SheetFooter className="px-0">
						<Button type="button" variant="ghost" onClick={() => onOpenChange(false)}>
							{t("teams.cancel")}
						</Button>
						<Button type="submit" isLoading={isSubmitting} data-testid="team-members-invite-submit">
							{t("teams.invite")}
						</Button>
					</SheetFooter>
				</form>
			</SheetContent>
		</Sheet>
	);
}