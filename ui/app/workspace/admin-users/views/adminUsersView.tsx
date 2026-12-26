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
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { useDebouncedValue } from "@/hooks/useDebounce";
import { NoPermissionView } from "@/components/noPermissionView";
import {
	getErrorMessage,
	useCreateAdminAccountMutation,
	useDeleteAdminAccountMutation,
	useGetAdminSessionMeQuery,
	useListAdminAccountsQuery,
	useResetAdminPasswordMutation,
	useUpdateAdminAccountMutation,
	type AdminAccount,
	type AdminAccountRole,
	type AdminAccountStatus,
} from "@/lib/store";
import { getPasswordPolicyFailures } from "@/lib/utils/validation";
import { KeyRound, Pencil, Plus, RefreshCw, Search, Trash2 } from "lucide-react";
import { useMemo, useState } from "react";
import { useTranslation } from "react-i18next";
import { toast } from "sonner";

const PAGE_SIZE = 25;
const ROLES: AdminAccountRole[] = ["platform-admin", "operator", "finance", "auditor"];

function formatTime(value: string | null | undefined) {
	if (!value) return "—";
	try {
		return new Date(value).toLocaleString();
	} catch {
		return value;
	}
}

export default function AdminUsersView() {
	const { t } = useTranslation("governance-ui");
	const { data: me, isLoading: meLoading } = useGetAdminSessionMeQuery();

	const [search, setSearch] = useState("");
	const debouncedSearch = useDebouncedValue(search, 300);
	const [roleFilter, setRoleFilter] = useState<"all" | AdminAccountRole>("all");
	const [statusFilter, setStatusFilter] = useState<"all" | AdminAccountStatus>("all");
	const [offset, setOffset] = useState(0);

	const params = useMemo(
		() => ({
			limit: PAGE_SIZE,
			offset,
			search: debouncedSearch || undefined,
			role: roleFilter === "all" ? undefined : roleFilter,
			status: statusFilter === "all" ? undefined : statusFilter,
		}),
		[offset, debouncedSearch, roleFilter, statusFilter],
	);

	const { data, isLoading, isFetching, error, refetch } = useListAdminAccountsQuery(params, {
		skip: !me?.is_platform_admin,
	});
	const [createAccount, { isLoading: isCreating }] = useCreateAdminAccountMutation();
	const [updateAccount, { isLoading: isUpdating }] = useUpdateAdminAccountMutation();
	const [resetPassword, { isLoading: isResetting }] = useResetAdminPasswordMutation();
	const [deleteAccount, { isLoading: isDeleting }] = useDeleteAdminAccountMutation();

	const [createOpen, setCreateOpen] = useState(false);
	const [createForm, setCreateForm] = useState({ username: "", display_name: "", password: "", role: "operator" as AdminAccountRole });
	const [createError, setCreateError] = useState("");

	const [editing, setEditing] = useState<AdminAccount | null>(null);
	const [editForm, setEditForm] = useState<{ display_name: string; role: AdminAccountRole; status: AdminAccountStatus }>({
		display_name: "",
		role: "operator",
		status: "active",
	});
	const [editError, setEditError] = useState("");

	const [resetting, setResetting] = useState<AdminAccount | null>(null);
	const [resetInput, setResetInput] = useState("");
	const [resetResult, setResetResult] = useState<{ temporary_password?: string; message: string } | null>(null);
	const [resetError, setResetError] = useState("");

	const [deleting, setDeleting] = useState<AdminAccount | null>(null);
	const [deleteError, setDeleteError] = useState("");

	if (meLoading) {
		return (
			<div className="flex min-h-[40vh] items-center justify-center" data-testid="admin-users-loading">
				<RefreshCw className="text-muted-foreground h-5 w-5 animate-spin" />
			</div>
		);
	}
	if (!me?.is_platform_admin) {
		return <NoPermissionView entity="administrator accounts" align="top" />;
	}

	const rows = data?.admin_users ?? [];
	const total = data?.total ?? 0;

	const openCreate = () => {
		setCreateForm({ username: "", display_name: "", password: "", role: "operator" });
		setCreateError("");
		setCreateOpen(true);
	};

	const submitCreate = async () => {
		setCreateError("");
		const failures = getPasswordPolicyFailures(createForm.password);
		if (failures.length > 0) {
			setCreateError(t("adminUsers.passwordPolicyError", { failures: failures.join(", ") }));
			return;
		}
		try {
			await createAccount({
				username: createForm.username.trim(),
				display_name: createForm.display_name.trim() || undefined,
				password: createForm.password,
				role: createForm.role,
			}).unwrap();
			toast.success(t("adminUsers.createSuccess"));
			setCreateOpen(false);
		} catch (e) {
			setCreateError(getErrorMessage(e));
		}
	};

	const openEdit = (account: AdminAccount) => {
		setEditing(account);
		setEditForm({ display_name: account.display_name, role: account.role, status: account.status });
		setEditError("");
	};

	const submitEdit = async () => {
		if (!editing) return;
		setEditError("");
		try {
			await updateAccount({
				id: editing.id,
				body: { display_name: editForm.display_name.trim(), role: editForm.role, status: editForm.status },
			}).unwrap();
			toast.success(t("adminUsers.updateSuccess"));
			setEditing(null);
		} catch (e) {
			setEditError(getErrorMessage(e));
		}
	};

	const openReset = (account: AdminAccount) => {
		setResetting(account);
		setResetInput("");
		setResetResult(null);
		setResetError("");
	};

	const submitReset = async () => {
		if (!resetting) return;
		setResetError("");
		const input = resetInput.trim();
		if (input) {
			const failures = getPasswordPolicyFailures(input);
			if (failures.length > 0) {
				setResetError(t("adminUsers.passwordPolicyError", { failures: failures.join(", ") }));
				return;
			}
		}
		try {
			const res = await resetPassword({ id: resetting.id, body: input ? { password: input } : { generate: true } }).unwrap();
			setResetResult({ temporary_password: res.temporary_password, message: res.message });
			toast.success(t("adminUsers.resetSuccess"));
		} catch (e) {
			setResetError(getErrorMessage(e));
		}
	};

	const submitDelete = async () => {
		if (!deleting) return;
		setDeleteError("");
		try {
			await deleteAccount(deleting.id).unwrap();
			toast.success(t("adminUsers.deleteSuccess"));
			setDeleting(null);
		} catch (e) {
			setDeleteError(getErrorMessage(e));
		}
	};

	const roleLabel = (role: string) => t(`adminUsers.roles.${role}`, { defaultValue: role });
	const statusLabel = (status: string) => t(`adminUsers.statuses.${status}`, { defaultValue: status });

	return (
		<div className="flex h-full w-full flex-col gap-4 p-6" data-testid="admin-users-view">
			<header className="flex flex-wrap items-end justify-between gap-3">
				<div>
					<h1 className="text-foreground text-2xl font-semibold" data-testid="admin-users-title">
						{t("adminUsers.title")}
					</h1>
					<p className="text-muted-foreground mt-1 text-sm">{t("adminUsers.subtitle")}</p>
				</div>
				<div className="flex items-center gap-2">
					<Button variant="outline" size="sm" onClick={() => refetch()} isLoading={isFetching} data-testid="admin-users-refresh">
						<RefreshCw className="mr-1 h-4 w-4" />
						{t("adminUsers.refresh")}
					</Button>
					<Button size="sm" onClick={openCreate} data-testid="admin-users-create-button">
						<Plus className="mr-1 h-4 w-4" />
						{t("adminUsers.create")}
					</Button>
				</div>
			</header>

			<Card className="py-0">
				<CardHeader className="flex flex-col gap-3 px-5 py-4 md:flex-row md:items-center md:justify-between">
					<CardTitle className="text-base" data-testid="admin-users-count">
						{t("adminUsers.countLabel", { total })}
					</CardTitle>
					<div className="flex flex-wrap items-center gap-2">
						<div className="relative">
							<Search className="text-muted-foreground absolute top-1/2 left-2.5 h-3.5 w-3.5 -translate-y-1/2" />
							<Input
								value={search}
								onChange={(e) => {
									setSearch(e.target.value);
									setOffset(0);
								}}
								placeholder={t("adminUsers.searchPlaceholder")}
								className="h-8 w-56 pl-8 text-sm"
								data-testid="admin-users-search"
							/>
						</div>
						<Select
							value={roleFilter}
							onValueChange={(v) => {
								setRoleFilter(v as "all" | AdminAccountRole);
								setOffset(0);
							}}
						>
							<SelectTrigger className="h-8 w-40 text-sm" data-testid="admin-users-filter-role">
								<SelectValue />
							</SelectTrigger>
							<SelectContent>
								<SelectItem value="all">{t("adminUsers.allRoles")}</SelectItem>
								{ROLES.map((r) => (
									<SelectItem key={r} value={r}>
										{roleLabel(r)}
									</SelectItem>
								))}
							</SelectContent>
						</Select>
						<Select
							value={statusFilter}
							onValueChange={(v) => {
								setStatusFilter(v as "all" | AdminAccountStatus);
								setOffset(0);
							}}
						>
							<SelectTrigger className="h-8 w-32 text-sm" data-testid="admin-users-filter-status">
								<SelectValue />
							</SelectTrigger>
							<SelectContent>
								<SelectItem value="all">{t("adminUsers.allStatuses")}</SelectItem>
								<SelectItem value="active">{statusLabel("active")}</SelectItem>
								<SelectItem value="disabled">{statusLabel("disabled")}</SelectItem>
							</SelectContent>
						</Select>
					</div>
				</CardHeader>
				<CardContent className="px-0 pb-0">
					{error ? (
						<div className="text-destructive px-5 py-6 text-sm" data-testid="admin-users-error">
							{getErrorMessage(error)}
						</div>
					) : isLoading ? (
						<div className="text-muted-foreground px-5 py-10 text-center text-sm" data-testid="admin-users-loading">
							{t("adminUsers.loading")}
						</div>
					) : rows.length === 0 ? (
						<div className="text-muted-foreground px-5 py-10 text-center text-sm" data-testid="admin-users-empty">
							{t("adminUsers.empty")}
						</div>
					) : (
						<Table data-testid="admin-users-table">
							<TableHeader>
								<TableRow>
									<TableHead>{t("adminUsers.colUsername")}</TableHead>
									<TableHead>{t("adminUsers.colRole")}</TableHead>
									<TableHead>{t("adminUsers.colStatus")}</TableHead>
									<TableHead>{t("adminUsers.colTotp")}</TableHead>
									<TableHead>{t("adminUsers.colLastLogin")}</TableHead>
									<TableHead className="text-right">{t("adminUsers.colActions")}</TableHead>
								</TableRow>
							</TableHeader>
							<TableBody>
								{rows.map((account) => (
									<TableRow key={account.id} data-testid={`admin-users-row-${account.username}`}>
										<TableCell>
											<div className="font-medium">{account.username}</div>
											{account.display_name && <div className="text-muted-foreground text-xs">{account.display_name}</div>}
										</TableCell>
										<TableCell>
											<Badge
												variant={account.role === "platform-admin" ? "default" : "secondary"}
												data-testid={`admin-users-role-${account.username}`}
											>
												{roleLabel(account.role)}
											</Badge>
										</TableCell>
										<TableCell>
											<Badge
												variant={account.status === "active" ? "default" : "destructive"}
												data-testid={`admin-users-status-${account.username}`}
											>
												{statusLabel(account.status)}
											</Badge>
										</TableCell>
										<TableCell>
											<Badge variant={account.totp_enabled ? "default" : "outline"} data-testid={`admin-users-totp-${account.username}`}>
												{account.totp_enabled ? t("adminUsers.totpEnabled") : t("adminUsers.totpDisabled")}
											</Badge>
										</TableCell>
										<TableCell className="text-muted-foreground text-xs">{formatTime(account.last_login_at)}</TableCell>
										<TableCell>
											<div className="flex justify-end gap-1">
												<Button
													variant="ghost"
													size="icon"
													onClick={() => openEdit(account)}
													data-testid={`admin-users-edit-${account.id}`}
													title={t("adminUsers.edit")}
												>
													<Pencil className="h-4 w-4" />
												</Button>
												<Button
													variant="ghost"
													size="icon"
													onClick={() => openReset(account)}
													data-testid={`admin-users-reset-${account.id}`}
													title={t("adminUsers.resetPassword")}
												>
													<KeyRound className="h-4 w-4" />
												</Button>
												<Button
													variant="ghost"
													size="icon"
													onClick={() => setDeleting(account)}
													data-testid={`admin-users-delete-${account.id}`}
													title={t("adminUsers.delete")}
												>
													<Trash2 className="h-4 w-4" />
												</Button>
											</div>
										</TableCell>
									</TableRow>
								))}
							</TableBody>
						</Table>
					)}
				</CardContent>
			</Card>

			<div className="flex items-center justify-end gap-2">
				<span className="text-muted-foreground text-xs">
					{t("adminUsers.pageInfo", { start: total === 0 ? 0 : offset + 1, end: Math.min(offset + rows.length, total), total })}
				</span>
				<Button
					variant="outline"
					size="sm"
					disabled={offset === 0}
					onClick={() => setOffset(Math.max(0, offset - PAGE_SIZE))}
					data-testid="admin-users-prev"
				>
					{t("adminUsers.prev")}
				</Button>
				<Button
					variant="outline"
					size="sm"
					disabled={offset + PAGE_SIZE >= total}
					onClick={() => setOffset(offset + PAGE_SIZE)}
					data-testid="admin-users-next"
				>
					{t("adminUsers.next")}
				</Button>
			</div>

			{/* Create dialog */}
			<Dialog open={createOpen} onOpenChange={setCreateOpen}>
				<DialogContent className="max-w-md" data-testid="admin-users-create-dialog">
					<DialogHeader>
						<DialogTitle>{t("adminUsers.createTitle")}</DialogTitle>
						<DialogDescription>{t("adminUsers.createDescription")}</DialogDescription>
					</DialogHeader>
					<div className="space-y-3">
						{createError && (
							<div className="bg-destructive/10 text-destructive rounded-sm p-3 text-sm" data-testid="admin-users-create-error">
								{createError}
							</div>
						)}
						<div className="space-y-1">
							<Label htmlFor="admin-create-username">{t("adminUsers.username")}</Label>
							<Input
								id="admin-create-username"
								value={createForm.username}
								onChange={(e) => setCreateForm((f) => ({ ...f, username: e.target.value }))}
								placeholder={t("adminUsers.usernamePlaceholder")}
								data-testid="admin-users-form-username"
							/>
						</div>
						<div className="space-y-1">
							<Label htmlFor="admin-create-display">{t("adminUsers.displayName")}</Label>
							<Input
								id="admin-create-display"
								value={createForm.display_name}
								onChange={(e) => setCreateForm((f) => ({ ...f, display_name: e.target.value }))}
								placeholder={t("adminUsers.displayNamePlaceholder")}
								data-testid="admin-users-form-display-name"
							/>
						</div>
						<div className="space-y-1">
							<Label htmlFor="admin-create-password">{t("adminUsers.password")}</Label>
							<Input
								id="admin-create-password"
								type="password"
								autoComplete="new-password"
								value={createForm.password}
								onChange={(e) => setCreateForm((f) => ({ ...f, password: e.target.value }))}
								placeholder={t("adminUsers.passwordPlaceholder")}
								data-testid="admin-users-form-password"
							/>
							<p className="text-muted-foreground text-xs">{t("adminUsers.passwordHint")}</p>
						</div>
						<div className="space-y-1">
							<Label>{t("adminUsers.role")}</Label>
							<Select value={createForm.role} onValueChange={(v) => setCreateForm((f) => ({ ...f, role: v as AdminAccountRole }))}>
								<SelectTrigger data-testid="admin-users-form-role">
									<SelectValue />
								</SelectTrigger>
								<SelectContent>
									{ROLES.map((r) => (
										<SelectItem key={r} value={r}>
											{roleLabel(r)}
										</SelectItem>
									))}
								</SelectContent>
							</Select>
						</div>
					</div>
					<DialogFooter>
						<Button variant="outline" onClick={() => setCreateOpen(false)}>
							{t("adminUsers.cancel")}
						</Button>
						<Button
							onClick={submitCreate}
							isLoading={isCreating}
							disabled={isCreating || !createForm.username.trim() || !createForm.password}
							data-testid="admin-users-form-submit"
						>
							{t("adminUsers.create")}
						</Button>
					</DialogFooter>
				</DialogContent>
			</Dialog>

			{/* Edit dialog */}
			<Dialog open={!!editing} onOpenChange={(open) => !open && setEditing(null)}>
				<DialogContent className="max-w-md" data-testid="admin-users-edit-dialog">
					<DialogHeader>
						<DialogTitle>{t("adminUsers.editTitle")}</DialogTitle>
						<DialogDescription>{editing?.username}</DialogDescription>
					</DialogHeader>
					<div className="space-y-3">
						{editError && (
							<div className="bg-destructive/10 text-destructive rounded-sm p-3 text-sm" data-testid="admin-users-edit-error">
								{editError}
							</div>
						)}
						<div className="space-y-1">
							<Label htmlFor="admin-edit-display">{t("adminUsers.displayName")}</Label>
							<Input
								id="admin-edit-display"
								value={editForm.display_name}
								onChange={(e) => setEditForm((f) => ({ ...f, display_name: e.target.value }))}
								data-testid="admin-users-edit-display-name"
							/>
						</div>
						<div className="space-y-1">
							<Label>{t("adminUsers.role")}</Label>
							<Select value={editForm.role} onValueChange={(v) => setEditForm((f) => ({ ...f, role: v as AdminAccountRole }))}>
								<SelectTrigger data-testid="admin-users-edit-role">
									<SelectValue />
								</SelectTrigger>
								<SelectContent>
									{ROLES.map((r) => (
										<SelectItem key={r} value={r}>
											{roleLabel(r)}
										</SelectItem>
									))}
								</SelectContent>
							</Select>
						</div>
						<div className="space-y-1">
							<Label>{t("adminUsers.status")}</Label>
							<Select value={editForm.status} onValueChange={(v) => setEditForm((f) => ({ ...f, status: v as AdminAccountStatus }))}>
								<SelectTrigger data-testid="admin-users-edit-status">
									<SelectValue />
								</SelectTrigger>
								<SelectContent>
									<SelectItem value="active">{statusLabel("active")}</SelectItem>
									<SelectItem value="disabled">{statusLabel("disabled")}</SelectItem>
								</SelectContent>
							</Select>
						</div>
					</div>
					<DialogFooter>
						<Button variant="outline" onClick={() => setEditing(null)}>
							{t("adminUsers.cancel")}
						</Button>
						<Button onClick={submitEdit} isLoading={isUpdating} disabled={isUpdating} data-testid="admin-users-edit-submit">
							{t("adminUsers.save")}
						</Button>
					</DialogFooter>
				</DialogContent>
			</Dialog>

			{/* Reset password dialog */}
			<Dialog open={!!resetting} onOpenChange={(open) => !open && setResetting(null)}>
				<DialogContent className="max-w-md" data-testid="admin-users-reset-dialog">
					<DialogHeader>
						<DialogTitle>{t("adminUsers.resetTitle")}</DialogTitle>
						<DialogDescription>{t("adminUsers.resetDescription", { username: resetting?.username ?? "" })}</DialogDescription>
					</DialogHeader>
					{resetResult ? (
						<div className="space-y-3" data-testid="admin-users-reset-result">
							<div className="bg-muted rounded-sm p-3 text-sm">{resetResult.message}</div>
							{resetResult.temporary_password && (
								<div className="space-y-1">
									<p className="text-muted-foreground text-xs">{t("adminUsers.temporaryPasswordHint")}</p>
									<code
										className="bg-muted block rounded px-2 py-1 font-mono text-sm break-all"
										data-testid="admin-users-reset-temporary-password"
									>
										{resetResult.temporary_password}
									</code>
								</div>
							)}
						</div>
					) : (
						<div className="space-y-3">
							{resetError && (
								<div className="bg-destructive/10 text-destructive rounded-sm p-3 text-sm" data-testid="admin-users-reset-error">
									{resetError}
								</div>
							)}
							<div className="space-y-1">
								<Label htmlFor="admin-reset-password">{t("adminUsers.newPasswordOptional")}</Label>
								<Input
									id="admin-reset-password"
									type="password"
									autoComplete="new-password"
									value={resetInput}
									onChange={(e) => setResetInput(e.target.value)}
									placeholder={t("adminUsers.newPasswordPlaceholder")}
									data-testid="admin-users-reset-password-input"
								/>
								<p className="text-muted-foreground text-xs">{t("adminUsers.resetHint")}</p>
							</div>
						</div>
					)}
					<DialogFooter>
						{resetResult ? (
							<Button onClick={() => setResetting(null)} data-testid="admin-users-reset-close">
								{t("adminUsers.close")}
							</Button>
						) : (
							<>
								<Button variant="outline" onClick={() => setResetting(null)}>
									{t("adminUsers.cancel")}
								</Button>
								<Button onClick={submitReset} isLoading={isResetting} disabled={isResetting} data-testid="admin-users-reset-submit">
									{t("adminUsers.resetPassword")}
								</Button>
							</>
						)}
					</DialogFooter>
				</DialogContent>
			</Dialog>

			{/* Delete confirmation */}
			<AlertDialog open={!!deleting} onOpenChange={(open) => !open && setDeleting(null)}>
				<AlertDialogContent data-testid="admin-users-delete-dialog">
					<AlertDialogHeader>
						<AlertDialogTitle>{t("adminUsers.deleteTitle")}</AlertDialogTitle>
						<AlertDialogDescription>{t("adminUsers.deleteDescription", { username: deleting?.username ?? "" })}</AlertDialogDescription>
					</AlertDialogHeader>
					{deleteError && (
						<div className="bg-destructive/10 text-destructive rounded-sm p-3 text-sm" data-testid="admin-users-delete-error">
							{deleteError}
						</div>
					)}
					<AlertDialogFooter>
						<AlertDialogCancel>{t("adminUsers.cancel")}</AlertDialogCancel>
						<AlertDialogAction onClick={submitDelete} disabled={isDeleting} data-testid="admin-users-delete-confirm">
							{t("adminUsers.delete")}
						</AlertDialogAction>
					</AlertDialogFooter>
				</AlertDialogContent>
			</AlertDialog>
		</div>
	);
}