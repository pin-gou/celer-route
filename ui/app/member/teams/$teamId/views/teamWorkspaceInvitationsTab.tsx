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
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Sheet, SheetContent, SheetDescription, SheetFooter, SheetHeader, SheetTitle } from "@/components/ui/sheet";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import EmailDeliveryStatusView from "@/components/emailDeliveryStatus";
import { useCopyToClipboard } from "@/hooks/useCopyToClipboard";
import {
	getErrorMessage,
	useCreateMemberTeamInvitationMutation,
	useListMemberTeamInvitationsQuery,
	useResendMemberTeamInvitationMutation,
	useRevokeMemberTeamInvitationMutation,
} from "@/lib/store";
import type { EmailDeliveryStatus, TeamInvitation, TeamRole } from "@/lib/store/apis/teamsApi";
import { Copy, Loader2, Plus, RefreshCw, Send, XCircle } from "lucide-react";
import { useState } from "react";
import { useTranslation } from "react-i18next";
import { toast } from "sonner";

interface Props {
	teamID: string;
	myRole: TeamRole;
}

function invitationStatusVariant(status: string): "default" | "secondary" | "success" | "warning" | "destructive" {
	switch (status) {
		case "pending":
			return "warning";
		case "accepted":
			return "success";
		case "revoked":
		case "declined":
			return "destructive";
		default:
			return "secondary";
	}
}

export default function TeamWorkspaceInvitationsTab({ teamID, myRole }: Props) {
	const { t } = useTranslation("governance-ui");
	const { copy } = useCopyToClipboard({ successMessage: t("memberTeamWorkspace.invitations.linkCopied") });
	const { data, isLoading, isFetching, error, refetch } = useListMemberTeamInvitationsQuery({ teamID });
	const [createInvitation, { isLoading: isCreating }] = useCreateMemberTeamInvitationMutation();
	const [resendInvitation] = useResendMemberTeamInvitationMutation();
	const [revokeInvitation] = useRevokeMemberTeamInvitationMutation();

	const [sheetOpen, setSheetOpen] = useState(false);
	const [email, setEmail] = useState("");
	const [role, setRole] = useState<TeamRole>("member");
	const [issued, setIssued] = useState<{
		email: string;
		token: string;
		link: string;
		emailStatus?: string;
		emailDelivery?: EmailDeliveryStatus;
	} | null>(null);
	const [resendingID, setResendingID] = useState<string | null>(null);
	const [revokeTarget, setRevokeTarget] = useState<TeamInvitation | null>(null);

	const invitations = data?.invitations ?? [];
	const isOwner = myRole === "owner";

	const onCreate = async () => {
		const trimmed = email.trim();
		if (!trimmed) {
			toast.error(t("memberTeamWorkspace.invitations.emailRequired"));
			return;
		}
		try {
			const res = await createInvitation({ teamID, body: { email: trimmed, role } }).unwrap();
			setIssued({
				email: trimmed,
				token: res.token,
				link: res.link,
				emailStatus: res.email_status ?? res.invitation?.email_delivery?.status,
				emailDelivery: res.email_delivery ?? res.invitation?.email_delivery,
			});
			setEmail("");
			setRole("member");
			setSheetOpen(false);
			toast.success(t("memberTeamWorkspace.invitations.created", { email: trimmed }));
		} catch (e) {
			toast.error(getErrorMessage(e));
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

			<Card>
				<CardHeader className="flex flex-row items-start justify-between gap-3">
					<div>
						<CardTitle className="text-base">{t("memberTeamWorkspace.invitations.title")}</CardTitle>
						<CardDescription>{t("memberTeamWorkspace.invitations.description")}</CardDescription>
					</div>
					<div className="flex items-center gap-2">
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
												<Badge variant={invitationStatusVariant(invitation.status)}>{invitation.status}</Badge>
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
							<Input
								id="member-team-invite-email"
								type="email"
								value={email}
								onChange={(e) => setEmail(e.target.value)}
								placeholder="teammate@example.com"
								data-testid="member-team-invitation-email-input"
							/>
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
						<Button onClick={() => void onCreate()} isLoading={isCreating} data-testid="member-team-invitation-submit">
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