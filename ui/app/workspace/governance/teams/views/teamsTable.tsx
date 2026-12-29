import { Button } from "@/components/ui/button";
import {
	DropdownMenu,
	DropdownMenuContent,
	DropdownMenuItem,
	DropdownMenuSeparator,
	DropdownMenuTrigger,
} from "@/components/ui/dropdownMenu";
import { Input } from "@/components/ui/input";
import { Pagination } from "@/components/ui/pagination";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { useDebouncedValue } from "@/hooks/useDebounce";
import { getErrorMessage, useCreateTeamMutation, useDeleteTeamMutation, useGetTeamsQuery, useUpdateTeamMutation } from "@/lib/store";
import { RbacOperation, RbacResource, useRbac } from "@/lib/rbac";
import type { Team } from "@/lib/types/governance";
import { Link } from "@tanstack/react-router";
import { Loader2, MoreHorizontal, Pencil, Plus, RefreshCw, Search, Trash2, Users } from "lucide-react";
import { useMemo, useState } from "react";
import { useTranslation } from "react-i18next";
import { toast } from "sonner";
import { TeamDeleteConfirmDialog, TeamFormDialog } from "./teamDialogs";

const PAGE_SIZE = 25;

function customerName(team: Team): string {
	return team.customer?.name ?? team.customer_id ?? "—";
}

export default function TeamsTable() {
	const { t } = useTranslation("governance-ui");
	const hasViewAccess = useRbac(RbacResource.Governance, RbacOperation.View);
	const hasCreateAccess = useRbac(RbacResource.Governance, RbacOperation.Create);
	const hasUpdateAccess = useRbac(RbacResource.Governance, RbacOperation.Update);
	const hasDeleteAccess = useRbac(RbacResource.Governance, RbacOperation.Delete);

	const [search, setSearch] = useState("");
	const [debouncedSearch] = useDebouncedValue(search, 300);
	const [offset, setOffset] = useState(0);

	const [formOpen, setFormOpen] = useState(false);
	const [editingTeam, setEditingTeam] = useState<Team | null>(null);
	const [pendingDelete, setPendingDelete] = useState<Team | null>(null);

	const queryParams = useMemo(
		() => ({
			limit: PAGE_SIZE,
			offset,
			search: debouncedSearch || undefined,
		}),
		[offset, debouncedSearch],
	);

	const { data, isLoading, isFetching, error, refetch } = useGetTeamsQuery(queryParams, { skip: !hasViewAccess });

	const [createTeam, { isLoading: isCreating }] = useCreateTeamMutation();
	const [updateTeam, { isLoading: isUpdating }] = useUpdateTeamMutation();
	const [deleteTeam, { isLoading: isDeleting }] = useDeleteTeamMutation();

	const teams = data?.teams ?? [];
	const total = data?.total_count ?? 0;

	const openCreate = () => {
		setEditingTeam(null);
		setFormOpen(true);
	};

	const openEdit = (team: Team) => {
		setEditingTeam(team);
		setFormOpen(true);
	};

	const onSubmit = async (form: { name: string; customer_id: string }) => {
		try {
			if (editingTeam) {
				await updateTeam({ teamId: editingTeam.id, data: { name: form.name, customer_id: form.customer_id } }).unwrap();
				toast.success(t("teams.updateSuccess"));
			} else {
				await createTeam({ name: form.name, customer_id: form.customer_id || undefined }).unwrap();
				toast.success(t("teams.createSuccess"));
			}
			setFormOpen(false);
		} catch (e) {
			toast.error(getErrorMessage(e));
		}
	};

	const onDelete = async (team: Team) => {
		try {
			await deleteTeam(team.id).unwrap();
			toast.success(t("teams.deleteSuccess"));
			setPendingDelete(null);
		} catch (e) {
			toast.error(getErrorMessage(e));
		}
	};

	if (!hasViewAccess) {
		return (
			<div className="text-muted-foreground p-8 text-center text-sm" data-testid="teams-no-permission">
				{t("users.noPermission")}
			</div>
		);
	}

	return (
		<div className="flex h-full flex-col gap-4 p-6" data-testid="teams-table-page">
			<header className="flex flex-wrap items-end justify-between gap-3">
				<div>
					<h1 className="text-foreground text-2xl font-semibold">{t("teams.title")}</h1>
					<p className="text-muted-foreground mt-1 text-sm">{t("teams.subtitle")}</p>
				</div>
				<div className="text-muted-foreground text-sm" data-testid="teams-total-count">
					{t("teams.totalCount", { count: total })}
				</div>
			</header>

			<div className="flex flex-wrap items-center gap-3">
				<div className="relative max-w-sm flex-1">
					<Search className="text-muted-foreground absolute top-1/2 left-3 h-4 w-4 -translate-y-1/2" />
					<Input
						type="search"
						placeholder={t("teams.searchPlaceholder")}
						value={search}
						onChange={(e) => {
							setSearch(e.target.value);
							setOffset(0);
						}}
						className="pl-9"
						data-testid="teams-search"
					/>
				</div>
				<Button variant="outline" size="sm" onClick={() => refetch()} isLoading={isFetching} data-testid="teams-refresh">
					<RefreshCw className="mr-1 h-3 w-3" /> {t("teams.refresh")}
				</Button>
				<Button size="sm" disabled={!hasCreateAccess} onClick={openCreate} data-testid="teams-create">
					<Plus className="mr-1 h-4 w-4" /> {t("teams.create")}
				</Button>
			</div>

			<div className="border-border bg-card rounded-sm border">
				<Table>
					<TableHeader>
						<TableRow>
							<TableHead>{t("teams.col_name")}</TableHead>
							<TableHead>{t("teams.col_id")}</TableHead>
							<TableHead>{t("teams.col_customer")}</TableHead>
							<TableHead>{t("teams.col_vks")}</TableHead>
							<TableHead className="w-12 text-right">{t("teams.col_actions")}</TableHead>
						</TableRow>
					</TableHeader>
					<TableBody>
						{isLoading ? (
							<TableRow>
								<TableCell colSpan={5} className="text-muted-foreground py-8 text-center text-sm">
									<Loader2 className="mr-2 inline h-4 w-4 animate-spin" /> {t("teams.loading")}
								</TableCell>
							</TableRow>
						) : error ? (
							<TableRow>
								<TableCell colSpan={5} className="text-destructive py-8 text-center text-sm">
									{getErrorMessage(error)}
								</TableCell>
							</TableRow>
						) : teams.length === 0 ? (
							<TableRow>
								<TableCell colSpan={5} className="text-muted-foreground py-8 text-center text-sm">
									{t("teams.empty")}
								</TableCell>
							</TableRow>
						) : (
							teams.map((team) => (
								<TableRow key={team.id} data-testid={`teams-row-${team.id}`}>
									<TableCell>
										<Link
											to="/workspace/governance/teams/$teamId"
											params={{ teamId: team.id }}
											className="hover:underline"
											data-testid={`teams-row-link-${team.id}`}
										>
											{team.name}
										</Link>
									</TableCell>
									<TableCell className="text-muted-foreground font-mono text-xs">{team.id}</TableCell>
									<TableCell>{customerName(team)}</TableCell>
									<TableCell data-testid={`teams-vk-count-${team.id}`}>{team.virtual_key_count ?? 0}</TableCell>
									<TableCell className="text-right">
										<DropdownMenu>
											<DropdownMenuTrigger asChild>
												<Button variant="ghost" size="icon" data-testid={`teams-actions-${team.id}`}>
													<MoreHorizontal className="h-4 w-4" />
												</Button>
											</DropdownMenuTrigger>
											<DropdownMenuContent align="end">
												<DropdownMenuItem asChild>
													<Link
														to="/workspace/governance/teams/$teamId/members"
														params={{ teamId: team.id }}
														data-testid={`teams-action-members-${team.id}`}
													>
														<Users className="mr-2 h-4 w-4" /> {t("teams.manageMembers")}
													</Link>
												</DropdownMenuItem>
												<DropdownMenuItem
													disabled={!hasUpdateAccess}
													onClick={() => openEdit(team)}
													data-testid={`teams-action-edit-${team.id}`}
												>
													<Pencil className="mr-2 h-4 w-4" /> {t("teams.action_edit")}
												</DropdownMenuItem>
												<DropdownMenuSeparator />
												<DropdownMenuItem
													disabled={!hasDeleteAccess}
													onClick={() => setPendingDelete(team)}
													className="text-destructive focus:text-destructive"
													data-testid={`teams-action-delete-${team.id}`}
												>
													<Trash2 className="mr-2 h-4 w-4" /> {t("teams.action_delete")}
												</DropdownMenuItem>
											</DropdownMenuContent>
										</DropdownMenu>
									</TableCell>
								</TableRow>
							))
						)}
					</TableBody>
				</Table>
			</div>

			{teams.length > 0 && (
				<Pagination offset={offset} limit={PAGE_SIZE} totalCount={total} onOffsetChange={(next) => setOffset(next)} showItemsInfo />
			)}

			<TeamFormDialog
				open={formOpen}
				onOpenChange={setFormOpen}
				team={editingTeam}
				onSubmit={onSubmit}
				isSubmitting={isCreating || isUpdating}
			/>

			<TeamDeleteConfirmDialog
				open={!!pendingDelete}
				onOpenChange={(open) => !open && setPendingDelete(null)}
				team={pendingDelete}
				onConfirm={() => pendingDelete && onDelete(pendingDelete)}
				isSubmitting={isDeleting}
			/>
		</div>
	);
}