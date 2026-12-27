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
import { Label } from "@/components/ui/label";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Sheet, SheetContent, SheetDescription, SheetFooter, SheetHeader, SheetTitle } from "@/components/ui/sheet";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { Textarea } from "@/components/ui/textarea";
import EmailDeliveryStatusView from "@/components/emailDeliveryStatus";
import { useCopyToClipboard } from "@/hooks/useCopyToClipboard";
import {
	getErrorMessage,
	useBatchCreateMemberTeamInvitationsMutation,
	useCreateMemberTeamInvitationMutation,
	useListMemberTeamInvitationsQuery,
	useResendMemberTeamInvitationMutation,
	useRevokeMemberTeamInvitationMutation,
} from "@/lib/store";
import type { EmailDeliveryStatus, TeamInvitation, TeamRole } from "@/lib/store/apis/teamsApi";
import type { MemberTeamInvitationBatchResponse, MemberTeamInvitationBatchResult } from "@/lib/store/apis/memberTeamWorkspaceApi";
import { Copy, Loader2, Plus, RefreshCw, RotateCcw, Send, XCircle } from "lucide-react";
import { useState } from "react";
import { useTranslation } from "react-i18next";
import { toast } from "sonner";

interface Props {
	teamID: string;
	myRole: TeamRole;
}

const MAX_BATCH_INVITEES = 50;

function invitationStatusVariant(status: string): "default" | "secondary" | "success" | "warning" | "destructive" {
	switch (status) {
		case "pending":
			return "warning";
		case "accepted":
			return "success";
		case "expired":
		case "revoked":
		case "declined":
			return "destructive";
		default:
			return "secondary";
	}
}

function parseInviteeEmails(raw: string): string[] {
	return raw
		.split(/[\n,;]+/)
		.map((value) => value.trim())
		.filter((value) => value.length > 0);
}

export default function TeamWorkspaceInvitationsTab({ teamID, myRole }: Props) {
	const { t } = useTranslation("governance-ui");
	const { copy } = useCopyToClipboard({ successMessage: t("memberTeamWorkspace.invitations.linkCopied") });
	const [statusFilter, setStatusFilter] = useState<string>("all");
	const { data, isLoading, isFetching, error, refetch } = useListMemberTeamInvitationsQuery({
		teamID,
		status: statusFilter === "all" ? undefined : statusFilter,
	});
	const [createInvitation, { isLoading: isCreating }] = useCreateMemberTeamInvitationMutation();
	const [batchCreateInvitations, { isLoading: isBatchCreating }] = useBatchCreateMemberTeamInvitationsMutation();
	const [resendInvitation] = useResendMemberTeamInvitationMutation();
	const [revokeInvitation] = useRevokeMemberTeamInvitationMutation();

	const [sheetOpen, setSheetOpen] = useState(false);
	const [emailInput, setEmailInput] = useState("");
	const [role, setRole] = useState<TeamRole>("member");
	const [issued, setIssued] = useState<{
		email: string;
		token: string;
		link: string;
		emailStatus?: string;
		emailDelivery?: EmailDeliveryStatus;
	} | null>(null);
	const [batchResults, setBatchResults] = useState<MemberTeamInvitationBatchResult[] | null>(null);
	const [retryingIndex, setRetryingIndex] = useState<number | null>(null);
	const [resendingID, setResendingID] = useState<string | null>(null);
	const [revokeTarget, setRevokeTarget] = useState<TeamInvitation | null>(null);

	const invitations = data?.invitations ?? [];
	const isOwner = myRole === "owner";
	const isSubmitting = isCreating || isBatchCreating;
	const statusLabel = (status: string) => t(`teams.inviteStatus_${status}`, { defaultValue: status });

	const batchSummary = (results: MemberTeamInvitationBatchResult[]) => {
		const succeeded = results.filter((item) => item.ok).length;
		return { succeeded, failed: results.length - succeeded };
	};

	const onCreate = async () => {
		const emails = parseInviteeEmails(emailInput);
		if (emails.length === 0) {
			toast.error(t("memberTeamWorkspace.invitations.emailRequired"));
			return;
		}
		if (emails.length > MAX_BATCH_INVITEES) {
			toast.error(t("memberTeamWorkspace.invitations.tooMany", { max: MAX_BATCH_INVITEES }));
			return;
		}
		if (emails.length === 1) {
			const trimmed = emails[0];
			try {
				const res = await createInvitation({ teamID, body: { email: trimmed, role } }).unwrap();
				setIssued({
					email: trimmed,
					token: res.token,
					link: res.link,
					emailStatus: res.email_status ?? res.invitation?.email_delivery?.status,
					emailDelivery: res.email_delivery ?? res.invitation?.email_delivery,
				});
				setBatchResults(null);
				setEmailInput("");
				setRole("member");
				setSheetOpen(false);
				toast.success(t("memberTeamWorkspace.invitations.created", { email: trimmed }));
			} catch (e) {
				toast.error(getErrorMessage(e));
			}
			return;
		}
		try {
			const res: MemberTeamInvitationBatchResponse = await batchCreateInvitations({
				teamID,
				body: { invitees: emails.map((email) => ({ email, role })) },
			}).unwrap();
			setBatchResults(res.results);
			setIssued(null);
			setEmailInput("");
			setRole("member");
			setSheetOpen(false);
			const succeeded = res.succeeded;
			const failed = res.failed;
			if (failed === 0) {
				toast.success(t("memberTeamWorkspace.invitations.batchAllSucceeded", { count: succeeded }));
			} else if (succeeded === 0) {
				toast.error(t("memberTeamWorkspace.invitations.batchAllFailed", { failed }));
			} else {
				toast.warning(t("memberTeamWorkspace.invitations.batchPartial", { succeeded, failed }));
			}
		} catch (e) {
			toast.error(getErrorMessage(e));
		}
	};

	const onRetryBatchItem = async (index: number) => {
		if (!batchResults || retryingIndex !== null) return;
		const target = batchResults[index];
		if (!target || target.ok) return;
		setRetryingIndex(index);
		try {
			const targetRole = (target.role as TeamRole) || role || "member";
			const res = await batchCreateInvitations({
				teamID,
				body: { invitees: [{ email: target.email, role: targetRole }] },
			}).unwrap();
			const updated = res.results[0];
			if (updated) {
				setBatchResults((prev) => {
					if (!prev) return prev;
					const next = [...prev];
					next[index] = updated;
					return next;
				});
				if (updated.ok) {
					toast.success(t("memberTeamWorkspace.invitations.retrySucceeded", { email: updated.email }));
				} else {
					toast.error(updated.reason || t("memberTeamWorkspace.invitations.retryFailed"));
				}
			}
		} catch (e) {
			toast.error(getErrorMessage(e));
		} finally {
			setRetryingIndex(null);
		}
	};

	const copyLink = (token?: string) => {
		if (!token) return;
		const origin = typeof window !== "undefined" ? window.location.origin : "";
		void copy(`${origin}/invite/${token}`);
	};

	const onResend = async (invitationID: string) => {
		setResendingID(invitationID);
		try {
			const res = await resendInvitation({ teamID, invitationID }).unwrap();
			const inv = invitations.find((item) => item.id === invitationID);
			setIssued({
				email: inv?.email ?? "",
				token: res.token,
				link: res.link,
				emailStatus: res.email_status ?? res.email_delivery?.status,
				emailDelivery: res.email_delivery,
			});
			toast.success(t("memberTeamWorkspace.invitations.resent"));
			if (res.token) {
				copyLink(res.token);
			}
		} catch (e) {
			toast.error(getErrorMessage(e));
		} finally {
			setResendingID(null);
		}
	};

	const onConfirmRevoke = async () => {
		if (!revokeTarget) return;
		try {
			await revokeInvitation({ teamID, invitationID: revokeTarget.id }).unwrap();
			toast.success(t("memberTeamWorkspace.invitations.revoked"));
			setRevokeTarget(null);
		} catch (e) {
			toast.error(getErrorMessage(e));
		}
	};

	return (
		<div className="space-y-4" data-testid="member-team-invitations">
			{issued ? (
				<Card data-testid="member-team-invitation-issued">
					<CardHeader>
						<CardTitle className="text-base">{t("memberTeamWorkspace.invitations.issuedTitle", { email: issued.email })}</CardTitle>
						<CardDescription>{t("memberTeamWorkspace.invitations.issuedDesc")}</CardDescription>
					</CardHeader>
					<CardContent className="space-y-3">
						<EmailDeliveryStatusView
							status={issued.emailStatus}
							lastError={issued.emailDelivery?.last_error}
							testID="member-team-invitation-issued-email-status"
						/>
						<div className="flex flex-wrap items-center gap-2">
							<code
								className="bg-muted max-w-full flex-1 truncate rounded-sm px-2 py-1 text-xs"
								data-testid="member-team-invitation-issued-link"
							>
								{issued.link}
							</code>
							<Button variant="outline" size="sm" onClick={() => copyLink(issued.token)} data-testid="member-team-invitation-issued-copy">
								<Copy className="mr-1 h-3.5 w-3.5" />
								{t("memberTeamWorkspace.invitations.copyLink")}
							</Button>
							<Button variant="ghost" size="sm" onClick={() => setIssued(null)} data-testid="member-team-invitation-issued-dismiss">
								{t("memberTeamWorkspace.invitations.dismiss")}
							</Button>
						</div>
					</CardContent>
				</Card>
			) : null}

			{batchResults ? (
				<Card data-testid="member-team-invitations-batch-results">
					<CardHeader>
						<CardTitle className="text-base">{t("memberTeamWorkspace.invitations.batchResultsTitle")}</CardTitle>
						<CardDescription>{t("memberTeamWorkspace.invitations.batchResultsSummary", batchSummary(batchResults))}</CardDescription>
					</CardHeader>
					<CardContent>
						<Table data-testid="member-team-invitations-batch-results-table">
							<TableHeader>
								<TableRow>
									<TableHead>{t("memberTeamWorkspace.invitations.colEmail")}</TableHead>
									<TableHead>{t("memberTeamWorkspace.invitations.colRole")}</TableHead>
									<TableHead>{t("memberTeamWorkspace.invitations.colStatus")}</TableHead>
									<TableHead>{t("memberTeamWorkspace.invitations.batchDetail")}</TableHead>
									<TableHead>{t("memberTeamWorkspace.invitations.colActions")}</TableHead>
								</TableRow>
							</TableHeader>
							<TableBody>
								{batchResults.map((item, index) => (
									<TableRow key={`${item.email}-${index}`} data-testid={`member-team-invitation-batch-result-${index}`}>
										<TableCell className="font-medium">{item.email}</TableCell>
										<TableCell>
											<Badge variant="outline">{t(`teams.role_${item.role ?? "member"}`, { defaultValue: item.role ?? "member" })}</Badge>
										</TableCell>
										<TableCell>
											<Badge
												variant={item.ok ? "success" : "destructive"}
												data-testid={`member-team-invitation-batch-result-state-${index}`}
											>
												{item.ok
													? t("memberTeamWorkspace.invitations.batchItemSucceeded")
													: t("memberTeamWorkspace.invitations.batchItemFailed")}
											</Badge>
										</TableCell>
										<TableCell>
											{item.ok ? (
												<EmailDeliveryStatusView
													status={item.email_status ?? item.email_delivery?.status}
													lastError={item.email_delivery?.last_error}
													testID={`member-team-invitation-batch-result-email-${index}`}
													showHint={false}
												/>
											) : (
												<span className="text-destructive text-xs" data-testid={`member-team-invitation-batch-result-reason-${index}`}>
													{item.reason || t("memberTeamWorkspace.invitations.batchItemFailed")}
												</span>
											)}
										</TableCell>
										<TableCell>
											<div className="flex flex-wrap items-center gap-1">
												{item.ok ? (
													<Button
														variant="ghost"
														size="sm"
														onClick={() => copyLink(item.token)}
														disabled={!item.token}
														data-testid={`member-team-invitation-batch-result-copy-${index}`}
													>
														<Copy className="mr-1 h-3.5 w-3.5" />
														{t("memberTeamWorkspace.invitations.copy")}
													</Button>
												) : (
													<Button
														variant="outline"
														size="sm"
														onClick={() => void onRetryBatchItem(index)}
														disabled={retryingIndex !== null}
														data-testid={`member-team-invitation-batch-result-retry-${index}`}
													>
														{retryingIndex === index ? (
															<Loader2 className="mr-1 h-3.5 w-3.5 animate-spin" />
														) : (
															<RotateCcw className="mr-1 h-3.5 w-3.5" />
														)}
														{t("memberTeamWorkspace.invitations.retry")}
													</Button>
												)}
											</div>
										</TableCell>
									</TableRow>
								))}
							</TableBody>
						</Table>
					</CardContent>
				</Card>
			) : null}

			<Card>
				<CardHeader className="flex flex-row items-start justify-between gap-3">
					<div>
						<CardTitle className="text-base">{t("memberTeamWorkspace.invitations.title")}</CardTitle>
						<CardDescription>{t("memberTeamWorkspace.invitations.description")}</CardDescription>
					</div>
					<div className="flex flex-wrap items-center gap-2">
						<Select value={statusFilter} onValueChange={(value) => setStatusFilter(value)}>
							<SelectTrigger className="w-36" data-testid="member-team-invitations-status-filter">
								<SelectValue placeholder={t("memberTeamWorkspace.invitations.statusFilter")} />
							</SelectTrigger>
							<SelectContent>
								<SelectItem value="all">{t("memberTeamWorkspace.invitations.filterAll")}</SelectItem>
								<SelectItem value="pending">{statusLabel("pending")}</SelectItem>
								<SelectItem value="expired">{statusLabel("expired")}</SelectItem>
								<SelectItem value="accepted">{statusLabel("accepted")}</SelectItem>
								<SelectItem value="declined">{statusLabel("declined")}</SelectItem>
								<SelectItem value="revoked">{statusLabel("revoked")}</SelectItem>
							</SelectContent>
						</Select>
						<Button
							variant="outline"
							size="sm"
							onClick={() => refetch()}
							isLoading={isFetching}
							data-testid="member-team-invitations-refresh"
						>
							<RefreshCw className="mr-1 h-4 w-4" />
							{t("memberTeamWorkspace.refresh")}
						</Button>
						<Button size="sm" onClick={() => setSheetOpen(true)} data-testid="member-team-invitations-create">
							<Plus className="mr-1 h-4 w-4" />
							{t("memberTeamWorkspace.invitations.create")}
						</Button>
					</div>
				</CardHeader>
				<CardContent>
					{isLoading ? (
						<div className="text-muted-foreground flex justify-center py-8" data-testid="member-team-invitations-loading">
							<Loader2 className="h-5 w-5 animate-spin" />
						</div>
					) : error ? (
						<div className="text-destructive py-4 text-sm" data-testid="member-team-invitations-error">
							{getErrorMessage(error)}
						</div>
					) : invitations.length === 0 ? (
						<div className="text-muted-foreground py-8 text-center text-sm" data-testid="member-team-invitations-empty">
							{t("memberTeamWorkspace.invitations.empty")}
						</div>
					) : (
						<Table data-testid="member-team-invitations-table">
							<TableHeader>
								<TableRow>
									<TableHead>{t("memberTeamWorkspace.invitations.colEmail")}</TableHead>
									<TableHead>{t("memberTeamWorkspace.invitations.colRole")}</TableHead>
									<TableHead>{t("memberTeamWorkspace.invitations.colStatus")}</TableHead>
									<TableHead>{t("emailDelivery.label")}</TableHead>
									<TableHead>{t("memberTeamWorkspace.invitations.colExpires")}</TableHead>
									<TableHead>{t("memberTeamWorkspace.invitations.colActions")}</TableHead>
								</TableRow>
							</TableHeader>
							<TableBody>
								{invitations.map((invitation) => {
									const pending = invitation.resendable ?? invitation.status === "pending";
									return (
										<TableRow key={invitation.id} data-testid={`member-team-invitation-row-${invitation.id}`}>
											<TableCell className="font-medium">{invitation.email}</TableCell>
											<TableCell>
												<Badge variant="outline">
													{t(`teams.role_${invitation.role_in_team}`, { defaultValue: invitation.role_in_team })}
												</Badge>
											</TableCell>
											<TableCell>
												<Badge
													variant={invitationStatusVariant(invitation.status)}
													data-testid={`member-team-invitation-status-${invitation.id}`}
												>
													{statusLabel(invitation.status)}
												</Badge>
												{pending && invitation.status === "expired" ? (
													<span
														className="text-muted-foreground mt-1 block text-[10px]"
														data-testid={`member-team-invitation-resendable-hint-${invitation.id}`}
													>
														{t("memberTeamWorkspace.invitations.expiredResendableHint")}
													</span>
												) : null}
											</TableCell>
											<TableCell>
												<EmailDeliveryStatusView
													status={invitation.email_status ?? invitation.email_delivery?.status}
													lastError={invitation.email_delivery?.last_error}
													testID={`member-team-invitation-email-${invitation.id}`}
													showHint={false}
												/>
											</TableCell>
											<TableCell className="text-xs">{new Date(invitation.expires_at).toLocaleString()}</TableCell>
											<TableCell>
												<div className="flex flex-wrap items-center gap-1">
													{pending ? (
														<>
															<Button
																variant="ghost"
																size="sm"
																onClick={() => copyLink(invitation.token)}
																disabled={!invitation.token}
																data-testid={`member-team-invitation-copy-${invitation.id}`}
															>
																<Copy className="mr-1 h-3.5 w-3.5" />
																{t("memberTeamWorkspace.invitations.copy")}
															</Button>
															<Button
																variant="ghost"
																size="sm"
																onClick={() => void onResend(invitation.id)}
																disabled={resendingID === invitation.id}
																data-testid={`member-team-invitation-resend-${invitation.id}`}
															>
																<Send className="mr-1 h-3.5 w-3.5" />
																{t("memberTeamWorkspace.invitations.resend")}
															</Button>
															<Button
																variant="ghost"
																size="sm"
																className="text-destructive hover:text-destructive"
																onClick={() => setRevokeTarget(invitation)}
																data-testid={`member-team-invitation-revoke-${invitation.id}`}
															>
																<XCircle className="mr-1 h-3.5 w-3.5" />
																{t("memberTeamWorkspace.invitations.revoke")}
															</Button>
														</>
													) : (
														<span className="text-muted-foreground text-xs">—</span>
													)}
												</div>
											</TableCell>
										</TableRow>
									);
								})}
							</TableBody>
						</Table>
					)}
				</CardContent>
			</Card>

			<Sheet open={sheetOpen} onOpenChange={setSheetOpen}>
				<SheetContent side="right" data-testid="member-team-invitation-create-sheet">
					<SheetHeader>
						<SheetTitle>{t("memberTeamWorkspace.invitations.create")}</SheetTitle>
						<SheetDescription>{t("memberTeamWorkspace.invitations.createDesc")}</SheetDescription>
					</SheetHeader>
					<div className="flex-1 space-y-4 overflow-y-auto px-4">
						<div className="space-y-1">
							<Label htmlFor="member-team-invite-email">{t("memberTeamWorkspace.invitations.colEmail")}</Label>
							<Textarea
								id="member-team-invite-email"
								value={emailInput}
								onChange={(e) => setEmailInput(e.target.value)}
								placeholder={t("memberTeamWorkspace.invitations.emailsPlaceholder")}
								rows={4}
								data-testid="member-team-invitation-email-input"
							/>
							<p className="text-muted-foreground text-xs" data-testid="member-team-invitation-email-hint">
								{t("memberTeamWorkspace.invitations.emailsHint", { max: MAX_BATCH_INVITEES })}
							</p>
						</div>
						<div className="space-y-1">
							<Label>{t("memberTeamWorkspace.invitations.colRole")}</Label>
							<Select value={role} onValueChange={(v) => setRole(v as TeamRole)}>
								<SelectTrigger data-testid="member-team-invitation-role-select">
									<SelectValue />
								</SelectTrigger>
								<SelectContent>
									<SelectItem value="member">{t("teams.role_member")}</SelectItem>
									<SelectItem value="admin">{t("teams.role_admin")}</SelectItem>
									{isOwner ? <SelectItem value="owner">{t("teams.role_owner")}</SelectItem> : null}
								</SelectContent>
							</Select>
						</div>
					</div>
					<SheetFooter>
						<Button onClick={() => void onCreate()} isLoading={isSubmitting} data-testid="member-team-invitation-submit">
							{t("memberTeamWorkspace.invitations.submit")}
						</Button>
						<Button variant="outline" onClick={() => setSheetOpen(false)} data-testid="member-team-invitation-cancel">
							{t("memberTeamWorkspace.cancel")}
						</Button>
					</SheetFooter>
				</SheetContent>
			</Sheet>

			<AlertDialog
				open={!!revokeTarget}
				onOpenChange={(open) => {
					if (!open) setRevokeTarget(null);
				}}
			>
				<AlertDialogContent data-testid="member-team-invitation-revoke-dialog">
					<AlertDialogHeader>
						<AlertDialogTitle>{t("memberTeamWorkspace.invitations.revokeTitle", { email: revokeTarget?.email || "" })}</AlertDialogTitle>
						<AlertDialogDescription>{t("memberTeamWorkspace.invitations.revokeDescription")}</AlertDialogDescription>
					</AlertDialogHeader>
					<AlertDialogFooter>
						<AlertDialogCancel data-testid="member-team-invitation-revoke-cancel">{t("memberTeamWorkspace.cancel")}</AlertDialogCancel>
						<AlertDialogAction
							className="bg-destructive hover:bg-destructive/90"
							onClick={(e) => {
								e.preventDefault();
								void onConfirmRevoke();
							}}
							data-testid="member-team-invitation-revoke-confirm"
						>
							{t("memberTeamWorkspace.invitations.revoke")}
						</AlertDialogAction>
					</AlertDialogFooter>
				</AlertDialogContent>
			</AlertDialog>
		</div>
	);
}