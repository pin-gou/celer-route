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
	useListMemberTeamMembersQuery,
	useRemoveMemberTeamMemberMutation,
	useUpdateMemberTeamMemberRoleMutation,
} from "@/lib/store";
import type { TeamMember, TeamRole } from "@/lib/store/apis/teamsApi";
import { Loader2, RefreshCw, Trash2 } from "lucide-react";
import { useState } from "react";
import { useTranslation } from "react-i18next";
import { toast } from "sonner";

interface Props {
	teamID: string;
	myRole: TeamRole;
}

export default function TeamWorkspaceMembersTab({ teamID, myRole }: Props) {
	const { t } = useTranslation("governance-ui");
	const { data, isLoading, isFetching, error, refetch } = useListMemberTeamMembersQuery(teamID);
	const [updateRole, { isLoading: isUpdating }] = useUpdateMemberTeamMemberRoleMutation();
	const [removeMember, { isLoading: isRemoving }] = useRemoveMemberTeamMemberMutation();
	const [removeTarget, setRemoveTarget] = useState<TeamMember | null>(null);

	const members = data?.members ?? [];
	const isOwner = myRole === "owner";

	const canEditRole = (member: TeamMember) => {
		if (isOwner) return true;
		return member.role_in_team !== "owner";
	};

	const canRemove = (member: TeamMember) => {
		if (isOwner) return true;
		return member.role_in_team === "member";
	};

	const onChangeRole = async (member: TeamMember, role: TeamRole) => {
		if (role === member.role_in_team) return;
		try {
			await updateRole({ teamID, userID: member.user_id, role_in_team: role }).unwrap();
			toast.success(t("memberTeamWorkspace.members.roleUpdated", { email: member.email || member.user_id, role }));
		} catch (e) {
			toast.error(getErrorMessage(e));
		}
	};

	const onConfirmRemove = async () => {
		if (!removeTarget || isRemoving) return;
		try {
			await removeMember({ teamID, userID: removeTarget.user_id }).unwrap();
			toast.success(t("memberTeamWorkspace.members.removed", { email: removeTarget.email || removeTarget.user_id }));
			setRemoveTarget(null);
		} catch (e) {
			toast.error(getErrorMessage(e));
		}
	};

	return (
		<Card data-testid="member-team-members-card">
			<CardHeader className="flex flex-row items-start justify-between gap-3">
				<div>
					<CardTitle className="text-base">{t("memberTeamWorkspace.members.title")}</CardTitle>
					<CardDescription>{t("memberTeamWorkspace.members.description")}</CardDescription>
				</div>
				<Button variant="outline" size="sm" onClick={() => refetch()} isLoading={isFetching} data-testid="member-team-members-refresh">
					<RefreshCw className="mr-1 h-4 w-4" />
					{t("memberTeamWorkspace.refresh")}
				</Button>
			</CardHeader>
			<CardContent>
				{isLoading ? (
					<div className="text-muted-foreground flex justify-center py-8" data-testid="member-team-members-loading">
						<Loader2 className="h-5 w-5 animate-spin" />
					</div>
				) : error ? (
					<div className="text-destructive py-4 text-sm" data-testid="member-team-members-error">
						{getErrorMessage(error)}
					</div>
				) : members.length === 0 ? (
					<div className="text-muted-foreground py-8 text-center text-sm" data-testid="member-team-members-empty">
						{t("memberTeamWorkspace.members.empty")}
					</div>
				) : (
					<Table data-testid="member-team-members-table">
						<TableHeader>
							<TableRow>
								<TableHead>{t("memberTeamWorkspace.members.colMember")}</TableHead>
								<TableHead>{t("memberTeamWorkspace.members.colRole")}</TableHead>
								<TableHead>{t("memberTeamWorkspace.members.colStatus")}</TableHead>
								<TableHead>{t("memberTeamWorkspace.members.colJoined")}</TableHead>
								<TableHead>{t("memberTeamWorkspace.members.colActions")}</TableHead>
							</TableRow>
						</TableHeader>
						<TableBody>
							{members.map((member) => {
								const editable = canEditRole(member);
								const removable = canRemove(member);
								return (
									<TableRow key={member.id} data-testid={`member-team-member-row-${member.user_id}`}>
										<TableCell>
											<div className="flex flex-col">
												<span className="font-medium">{member.display_name || member.email || member.user_id}</span>
												<span className="text-muted-foreground text-xs">{member.email}</span>
											</div>
										</TableCell>
										<TableCell>
											<Select
												value={member.role_in_team}
												disabled={!editable || isUpdating}
												onValueChange={(v) => onChangeRole(member, v as TeamRole)}
											>
												<SelectTrigger size="sm" className="w-[120px]" data-testid={`member-team-member-role-${member.user_id}`}>
													<SelectValue />
												</SelectTrigger>
												<SelectContent>
													<SelectItem value="member">{t("teams.role_member")}</SelectItem>
													<SelectItem value="admin">{t("teams.role_admin")}</SelectItem>
													{isOwner ? <SelectItem value="owner">{t("teams.role_owner")}</SelectItem> : null}
												</SelectContent>
											</Select>
										</TableCell>
										<TableCell>
											<Badge variant={member.status === "active" ? "success" : "secondary"}>{member.status}</Badge>
										</TableCell>
										<TableCell className="text-xs">{new Date(member.joined_at).toLocaleString()}</TableCell>
										<TableCell>
											<Button
												variant="ghost"
												size="sm"
												disabled={!removable || isRemoving}
												onClick={() => setRemoveTarget(member)}
												className="text-destructive hover:text-destructive"
												data-testid={`member-team-member-remove-${member.user_id}`}
											>
												<Trash2 className="mr-1 h-3.5 w-3.5" />
												{t("memberTeamWorkspace.members.remove")}
											</Button>
										</TableCell>
									</TableRow>
								);
							})}
						</TableBody>
					</Table>
				)}
			</CardContent>

			<AlertDialog
				open={!!removeTarget}
				onOpenChange={(open) => {
					if (!open && !isRemoving) setRemoveTarget(null);
				}}
			>
				<AlertDialogContent data-testid="member-team-member-remove-dialog">
					<AlertDialogHeader>
						<AlertDialogTitle>
							{t("memberTeamWorkspace.members.removeTitle", { email: removeTarget?.email || removeTarget?.user_id || "" })}
						</AlertDialogTitle>
						<AlertDialogDescription>{t("memberTeamWorkspace.members.removeDescription")}</AlertDialogDescription>
					</AlertDialogHeader>
					<AlertDialogFooter>
						<AlertDialogCancel data-testid="member-team-member-remove-cancel">{t("memberTeamWorkspace.cancel")}</AlertDialogCancel>
						<AlertDialogAction
							className="bg-destructive hover:bg-destructive/90"
							disabled={isRemoving}
							onClick={(e) => {
								e.preventDefault();
								void onConfirmRemove();
							}}
							data-testid="member-team-member-remove-confirm"
						>
							{isRemoving ? t("memberTeamWorkspace.removing") : t("memberTeamWorkspace.members.remove")}
						</AlertDialogAction>
					</AlertDialogFooter>
				</AlertDialogContent>
			</AlertDialog>
		</Card>
	);
}