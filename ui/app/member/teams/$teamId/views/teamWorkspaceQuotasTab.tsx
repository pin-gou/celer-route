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
import { getBudgetResetDurationOptions } from "@/lib/constants/governance";
import {
	getErrorMessage,
	useDeleteMemberTeamQuotaMutation,
	useListMemberTeamMembersQuery,
	useListMemberTeamQuotasQuery,
	useUpsertMemberTeamQuotaMutation,
} from "@/lib/store";
import type { MemberTeamMemberQuota } from "@/lib/store/apis/memberTeamWorkspaceApi";
import { formatUSDSummary } from "@/lib/utils/currency";
import { Gauge, Loader2, Pencil, RefreshCw, Trash2 } from "lucide-react";
import { useMemo, useState } from "react";
import { useTranslation } from "react-i18next";
import { toast } from "sonner";

interface Props {
	teamID: string;
}

export default function TeamWorkspaceQuotasTab({ teamID }: Props) {
	const { t } = useTranslation("governance-ui");
	const { data, isLoading, isFetching, error, refetch } = useListMemberTeamQuotasQuery(teamID);
	const membersQuery = useListMemberTeamMembersQuery(teamID);
	const [upsertQuota, { isLoading: isSaving }] = useUpsertMemberTeamQuotaMutation();
	const [deleteQuota, { isLoading: isDeleting }] = useDeleteMemberTeamQuotaMutation();
	const durationOptions = useMemo(() => getBudgetResetDurationOptions(t), [t]);
	const durationLabels = useMemo(() => new Map(durationOptions.map((option) => [option.value, option.label])), [durationOptions]);

	const [sheetOpen, setSheetOpen] = useState(false);
	const [editing, setEditing] = useState<MemberTeamMemberQuota | null>(null);
	const [targetUserID, setTargetUserID] = useState("");
	const [maxLimitInput, setMaxLimitInput] = useState("");
	const [resetDuration, setResetDuration] = useState("1M");
	const [deleteTarget, setDeleteTarget] = useState<MemberTeamMemberQuota | null>(null);

	const quotas = data?.quotas ?? [];
	const activeMembers = useMemo(() => (membersQuery.data?.members ?? []).filter((m) => m.status === "active"), [membersQuery.data]);
	const availableMembers = useMemo(() => {
		const configured = new Set(quotas.map((q) => q.user_id));
		const all = [...activeMembers];
		// Keep editing an existing row selectable even if the member list has not
		// loaded yet; new quotas only target active members.
		if (editing && !all.some((m) => m.user_id === editing.user_id)) {
			return all;
		}
		if (editing) return all;
		return all.filter((m) => !configured.has(m.user_id));
	}, [activeMembers, quotas, editing]);

	const openCreate = () => {
		setEditing(null);
		setTargetUserID("");
		setMaxLimitInput("");
		setResetDuration("1M");
		setSheetOpen(true);
	};

	const openEdit = (quota: MemberTeamMemberQuota) => {
		setEditing(quota);
		setTargetUserID(quota.user_id);
		setMaxLimitInput(String(quota.max_limit));
		setResetDuration(quota.reset_duration || "1M");
		setSheetOpen(true);
	};

	const submit = async () => {
		if (!targetUserID) {
			toast.error(t("memberTeamWorkspace.quotas.memberRequired"));
			return;
		}
		const parsed = Number(maxLimitInput);
		if (!Number.isFinite(parsed) || parsed <= 0) {
			toast.error(t("memberTeamWorkspace.quotas.invalidLimit"));
			return;
		}
		try {
			await upsertQuota({
				teamID,
				userID: targetUserID,
				body: { max_limit: parsed, reset_duration: resetDuration },
			}).unwrap();
			toast.success(t("memberTeamWorkspace.quotas.saved"));
			setSheetOpen(false);
			refetch();
		} catch (e) {
			toast.error(getErrorMessage(e));
		}
	};

	const confirmDelete = async () => {
		if (!deleteTarget || isDeleting) return;
		try {
			await deleteQuota({ teamID, userID: deleteTarget.user_id }).unwrap();
			toast.success(t("memberTeamWorkspace.quotas.deleted"));
			setDeleteTarget(null);
			refetch();
		} catch (e) {
			toast.error(getErrorMessage(e));
		}
	};

	const labelFor = (quota: MemberTeamMemberQuota) => quota.display_name || quota.email || quota.user_id;

	return (
		<Card data-testid="member-team-quotas-card">
			<CardHeader className="flex flex-row items-start justify-between gap-3">
				<div>
					<CardTitle className="flex items-center gap-2 text-base">
						<Gauge className="h-4 w-4" />
						{t("memberTeamWorkspace.quotas.title")}
					</CardTitle>
					<CardDescription>{t("memberTeamWorkspace.quotas.description")}</CardDescription>
				</div>
				<div className="flex items-center gap-2">
					<Button variant="outline" size="sm" onClick={() => refetch()} isLoading={isFetching} data-testid="member-team-quotas-refresh">
						<RefreshCw className="mr-1 h-4 w-4" />
						{t("memberTeamWorkspace.refresh")}
					</Button>
					<Button size="sm" onClick={openCreate} data-testid="member-team-quotas-add">
						{t("memberTeamWorkspace.quotas.setQuota")}
					</Button>
				</div>
			</CardHeader>
			<CardContent className="space-y-4">
				<p className="text-muted-foreground text-xs" data-testid="member-team-quotas-scope-note">
					{t("memberTeamWorkspace.quotas.scopeNote")}
				</p>
				{isLoading ? (
					<div className="text-muted-foreground flex justify-center py-8" data-testid="member-team-quotas-loading">
						<Loader2 className="h-5 w-5 animate-spin" />
					</div>
				) : error ? (
					<div className="text-destructive py-4 text-sm" data-testid="member-team-quotas-error">
						{getErrorMessage(error)}
					</div>
				) : quotas.length === 0 ? (
					<div className="text-muted-foreground py-8 text-center text-sm" data-testid="member-team-quotas-empty">
						{t("memberTeamWorkspace.quotas.empty")}
					</div>
				) : (
					<Table data-testid="member-team-quotas-table">
						<TableHeader>
							<TableRow>
								<TableHead>{t("memberTeamWorkspace.quotas.colMember")}</TableHead>
								<TableHead>{t("memberTeamWorkspace.quotas.colUsage")}</TableHead>
								<TableHead>{t("memberTeamWorkspace.quotas.colWindow")}</TableHead>
								<TableHead>{t("memberTeamWorkspace.quotas.colStatus")}</TableHead>
								<TableHead>{t("memberTeamWorkspace.quotas.colActions")}</TableHead>
							</TableRow>
						</TableHeader>
						<TableBody>
							{quotas.map((quota) => {
								const limit = quota.max_limit || 0;
								const used = quota.current_usage || 0;
								const pct = limit > 0 ? Math.min(100, (used / limit) * 100) : 0;
								const active = !quota.member_status || quota.member_status === "active";
								return (
									<TableRow key={quota.id} data-testid={`member-team-quota-row-${quota.user_id}`}>
										<TableCell>
											<div className="flex flex-col">
												<span className="font-medium">{labelFor(quota)}</span>
												<span className="text-muted-foreground text-xs">{quota.email}</span>
											</div>
										</TableCell>
										<TableCell>
											<div className="min-w-[160px]" data-testid={`member-team-quota-usage-${quota.user_id}`}>
												<div className="flex items-center justify-between text-xs tabular-nums">
													<span className="font-medium">
														{formatUSDSummary(used)} / {formatUSDSummary(limit)}
													</span>
													<span className="text-muted-foreground">{Math.round(pct)}%</span>
												</div>
												<div className="bg-muted mt-1 h-2 overflow-hidden rounded-full">
													<div className="bg-primary h-full rounded-full transition-all" style={{ width: `${pct}%` }} />
												</div>
											</div>
										</TableCell>
										<TableCell className="text-xs">{durationLabels.get(quota.reset_duration) ?? quota.reset_duration}</TableCell>
										<TableCell>
											<Badge variant={active ? "success" : "secondary"} data-testid={`member-team-quota-status-${quota.user_id}`}>
												{quota.member_status || "active"}
											</Badge>
										</TableCell>
										<TableCell>
											<div className="flex items-center gap-1">
												<Button
													variant="ghost"
													size="sm"
													disabled={!active}
													onClick={() => openEdit(quota)}
													data-testid={`member-team-quota-edit-${quota.user_id}`}
												>
													<Pencil className="mr-1 h-3.5 w-3.5" />
													{t("memberTeamWorkspace.quotas.edit")}
												</Button>
												<Button
													variant="ghost"
													size="sm"
													className="text-destructive hover:text-destructive"
													disabled={isDeleting}
													onClick={() => setDeleteTarget(quota)}
													data-testid={`member-team-quota-delete-${quota.user_id}`}
												>
													<Trash2 className="mr-1 h-3.5 w-3.5" />
													{t("memberTeamWorkspace.quotas.delete")}
												</Button>
											</div>
										</TableCell>
									</TableRow>
								);
							})}
						</TableBody>
					</Table>
				)}
			</CardContent>

			<Sheet
				open={sheetOpen}
				onOpenChange={(open) => {
					if (!open && !isSaving) setSheetOpen(false);
				}}
			>
				<SheetContent data-testid="member-team-quota-sheet">
					<SheetHeader>
						<SheetTitle>{editing ? t("memberTeamWorkspace.quotas.editTitle") : t("memberTeamWorkspace.quotas.createTitle")}</SheetTitle>
						<SheetDescription>{t("memberTeamWorkspace.quotas.formDesc")}</SheetDescription>
					</SheetHeader>
					<div className="mt-6 space-y-4">
						<div className="space-y-2">
							<Label htmlFor="member-team-quota-member">{t("memberTeamWorkspace.quotas.member")}</Label>
							<Select value={targetUserID} onValueChange={setTargetUserID} disabled={!!editing}>
								<SelectTrigger id="member-team-quota-member" className="w-full" data-testid="member-team-quota-member-select">
									<SelectValue placeholder={t("memberTeamWorkspace.quotas.selectMember")} />
								</SelectTrigger>
								<SelectContent>
									{(editing
										? [editing].map((q) => ({ user_id: q.user_id, label: q.display_name || q.email || q.user_id }))
										: availableMembers.map((m) => ({
												user_id: m.user_id,
												label: m.display_name || m.email || m.user_id,
											}))
									).map((option) => (
										<SelectItem key={option.user_id} value={option.user_id}>
											{option.label}
										</SelectItem>
									))}
								</SelectContent>
							</Select>
						</div>
						<div className="space-y-2">
							<Label htmlFor="member-team-quota-limit">{t("memberTeamWorkspace.quotas.limitLabel")}</Label>
							<Input
								id="member-team-quota-limit"
								type="number"
								min="0"
								step="0.01"
								value={maxLimitInput}
								onChange={(e) => setMaxLimitInput(e.target.value)}
								data-testid="member-team-quota-limit-input"
							/>
						</div>
						<div className="space-y-2">
							<Label htmlFor="member-team-quota-duration">{t("memberTeamWorkspace.quotas.durationLabel")}</Label>
							<Select value={resetDuration} onValueChange={setResetDuration}>
								<SelectTrigger id="member-team-quota-duration" className="w-full" data-testid="member-team-quota-duration-select">
									<SelectValue />
								</SelectTrigger>
								<SelectContent>
									{durationOptions.map((option) => (
										<SelectItem key={option.value} value={option.value}>
											{option.label}
										</SelectItem>
									))}
								</SelectContent>
							</Select>
						</div>
						<p className="text-muted-foreground text-xs" data-testid="member-team-quota-form-hint">
							{t("memberTeamWorkspace.quotas.formHint")}
						</p>
					</div>
					<SheetFooter className="mt-6">
						<Button variant="outline" onClick={() => setSheetOpen(false)} disabled={isSaving} data-testid="member-team-quota-cancel">
							{t("memberTeamWorkspace.cancel")}
						</Button>
						<Button onClick={() => void submit()} disabled={isSaving} data-testid="member-team-quota-save">
							{isSaving ? t("memberTeamWorkspace.quotas.saving") : t("memberTeamWorkspace.quotas.save")}
						</Button>
					</SheetFooter>
				</SheetContent>
			</Sheet>

			<AlertDialog
				open={!!deleteTarget}
				onOpenChange={(open) => {
					if (!open && !isDeleting) setDeleteTarget(null);
				}}
			>
				<AlertDialogContent data-testid="member-team-quota-delete-dialog">
					<AlertDialogHeader>
						<AlertDialogTitle>
							{t("memberTeamWorkspace.quotas.deleteTitle", { member: deleteTarget ? labelFor(deleteTarget) : "" })}
						</AlertDialogTitle>
						<AlertDialogDescription>{t("memberTeamWorkspace.quotas.deleteDescription")}</AlertDialogDescription>
					</AlertDialogHeader>
					<AlertDialogFooter>
						<AlertDialogCancel data-testid="member-team-quota-delete-cancel">{t("memberTeamWorkspace.cancel")}</AlertDialogCancel>
						<AlertDialogAction
							className="bg-destructive hover:bg-destructive/90"
							disabled={isDeleting}
							onClick={(e) => {
								e.preventDefault();
								void confirmDelete();
							}}
							data-testid="member-team-quota-delete-confirm"
						>
							{isDeleting ? t("memberTeamWorkspace.removing") : t("memberTeamWorkspace.quotas.delete")}
						</AlertDialogAction>
					</AlertDialogFooter>
				</AlertDialogContent>
			</AlertDialog>
		</Card>
	);
}