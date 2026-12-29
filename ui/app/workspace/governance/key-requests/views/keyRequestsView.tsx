import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { Pagination } from "@/components/ui/pagination";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { parseAsSafeString } from "@/lib/queryParamsParser";
import {
	getErrorMessage,
	useApproveKeyRequestMutation,
	useListAllKeyRequestsQuery,
	useListUsersQuery,
	useRejectKeyRequestMutation,
} from "@/lib/store";
import type { KeyRequest, KeyRequestKind, KeyRequestListParams, KeyRequestStatus } from "@/lib/store/apis/keyRequestsApi";
import {
	formatKeyRequestBudget,
	formatKeyRequestResetDuration,
	keyRequestKindLabelKey,
	keyRequestStatusLabelKey,
	keyRequestStatusVariant,
} from "@/lib/utils/keyRequestDisplay";
import { Link } from "@tanstack/react-router";
import { Check, Loader2, RefreshCw, X } from "lucide-react";
import { useQueryState } from "nuqs";
import { useEffect, useMemo, useState } from "react";
import { useTranslation } from "react-i18next";
import { toast } from "sonner";
import { KeyRequestDecisionDialog, type KeyRequestApprovePayload, type KeyRequestDecisionMode } from "./keyRequestDecisionDialog";

const PAGE_SIZE = 25;

type StatusFilter = "all" | KeyRequestStatus;
type KindFilter = "all" | KeyRequestKind;

const KEY_REQUEST_STATUSES: KeyRequestStatus[] = ["pending", "approved", "rejected", "cancelled"];

function isKeyRequestStatus(value: string | null | undefined): value is KeyRequestStatus {
	return typeof value === "string" && (KEY_REQUEST_STATUSES as readonly string[]).includes(value);
}

export default function KeyRequestsView() {
	const { t } = useTranslation("governance-ui");
	const [statusParam, setStatusParam] = useQueryState("status", parseAsSafeString);
	const statusFilter: StatusFilter = isKeyRequestStatus(statusParam) ? statusParam : "all";
	const [kindFilter, setKindFilter] = useState<KindFilter>("all");
	const [offset, setOffset] = useState(0);
	const [limit, setLimit] = useState(PAGE_SIZE);
	const [teamID, setTeamID] = useQueryState("team_id", parseAsSafeString.withDefault(""));
	const [decision, setDecision] = useState<{ mode: KeyRequestDecisionMode; request: KeyRequest } | null>(null);

	useEffect(() => {
		setOffset(0);
	}, [teamID, statusFilter]);

	const params = useMemo<KeyRequestListParams>(() => {
		const out: KeyRequestListParams = { limit, offset };
		if (statusFilter !== "all") out.status = statusFilter;
		if (kindFilter !== "all") out.kind = kindFilter;
		if (teamID) out.team_id = teamID;
		return out;
	}, [statusFilter, kindFilter, teamID, limit, offset]);

	const { data, isLoading, isFetching, isError, error, refetch } = useListAllKeyRequestsQuery(params);
	const { data: usersData } = useListUsersQuery({ limit: 500 });
	const [approveKeyRequest, { isLoading: isApproving }] = useApproveKeyRequestMutation();
	const [rejectKeyRequest, { isLoading: isRejecting }] = useRejectKeyRequestMutation();

	const userLabels = useMemo(() => {
		const map = new Map<string, string>();
		for (const user of usersData?.users ?? []) {
			map.set(user.id, user.email || user.display_name || user.id);
		}
		return map;
	}, [usersData]);

	// kind/status/team filtering is done server-side so total and pagination
	// stay accurate; render exactly the rows the API returned.
	const requests = data?.key_requests ?? [];
	const teamLabel = useMemo(
		() => (teamID ? requests.find((request) => request.team_id === teamID)?.team_name || teamID : ""),
		[requests, teamID],
	);

	const onApprove = async (payload: KeyRequestApprovePayload) => {
		if (!decision) return;
		const request = decision.request;
		try {
			const result = await approveKeyRequest({ reqID: request.id, body: payload }).unwrap();
			if (request.kind === "extend_quota" && request.budget_limit != null && result.member_quota_applied === false) {
				toast.warning(t("keyRequestsAdmin.approvedNotApplied"));
			} else {
				toast.success(t("keyRequestsAdmin.approved"));
			}
			setDecision(null);
		} catch (e) {
			toast.error(getErrorMessage(e));
		}
	};

	const onReject = async (decisionNote: string) => {
		if (!decision) return;
		try {
			await rejectKeyRequest({ reqID: decision.request.id, body: { decision_note: decisionNote } }).unwrap();
			toast.success(t("keyRequestsAdmin.rejected"));
			setDecision(null);
		} catch (e) {
			toast.error(getErrorMessage(e));
		}
	};

	const changeStatus = (value: string) => {
		void setStatusParam(value === "all" ? null : value);
		setOffset(0);
	};

	const changeKind = (value: string) => {
		setKindFilter(value as KindFilter);
		setOffset(0);
	};

	const clearTeamFilter = () => {
		setTeamID(null);
		setOffset(0);
	};

	return (
		<div className="flex h-full flex-col gap-4 p-6" data-testid="key-requests-view">
			<header className="flex flex-wrap items-end justify-between gap-3">
				<div>
					<h1 className="text-foreground text-2xl font-semibold">{t("keyRequestsAdmin.title")}</h1>
					<p className="text-muted-foreground mt-1 text-sm">{t("keyRequestsAdmin.subtitle")}</p>
				</div>
				<Button variant="outline" onClick={() => refetch()} isLoading={isFetching} data-testid="key-requests-refresh">
					<RefreshCw className="mr-1.5 h-4 w-4" />
					{t("keyRequestsAdmin.refresh")}
				</Button>
			</header>

			<div className="flex flex-wrap items-center gap-3">
				<Select value={statusFilter} onValueChange={changeStatus}>
					<SelectTrigger className="w-44" data-testid="key-requests-status-filter">
						<SelectValue placeholder={t("keyRequestsAdmin.filterStatus")} />
					</SelectTrigger>
					<SelectContent>
						<SelectItem value="all">{t("keyRequestsAdmin.filterAll")}</SelectItem>
						<SelectItem value="pending">{t("keyRequests.status_pending")}</SelectItem>
						<SelectItem value="approved">{t("keyRequests.status_approved")}</SelectItem>
						<SelectItem value="rejected">{t("keyRequests.status_rejected")}</SelectItem>
						<SelectItem value="cancelled">{t("keyRequests.status_cancelled")}</SelectItem>
					</SelectContent>
				</Select>
				<Select value={kindFilter} onValueChange={changeKind}>
					<SelectTrigger className="w-52" data-testid="key-requests-kind-filter">
						<SelectValue placeholder={t("keyRequestsAdmin.filterKind")} />
					</SelectTrigger>
					<SelectContent>
						<SelectItem value="all">{t("keyRequestsAdmin.filterAll")}</SelectItem>
						<SelectItem value="join_team">{t("keyRequests.kind_join_team")}</SelectItem>
						<SelectItem value="extend_quota">{t("keyRequests.kind_extend_quota")}</SelectItem>
						<SelectItem value="add_vk">{t("keyRequests.kind_add_vk")}</SelectItem>
					</SelectContent>
				</Select>
			</div>

			{teamID && (
				<div
					className="border-border bg-muted/40 flex flex-wrap items-center justify-between gap-2 rounded-sm border px-4 py-2 text-sm"
					data-testid="key-requests-team-filter-banner"
				>
					<span data-testid="key-requests-team-filter-label">{t("keyRequestsAdmin.teamFilterActive", { team: teamLabel })}</span>
					<div className="flex items-center gap-2">
						<Button asChild variant="outline" size="sm">
							<Link to="/workspace/governance/teams/$teamId" params={{ teamId: teamID }} data-testid="key-requests-team-filter-open-team">
								{t("keyRequestsAdmin.openTeam")}
							</Link>
						</Button>
						<Button variant="outline" size="sm" onClick={clearTeamFilter} data-testid="key-requests-team-filter-clear">
							{t("keyRequestsAdmin.clearTeamFilter")}
						</Button>
					</div>
				</div>
			)}

			{isError ? (
				<Card className="p-6 text-sm" data-testid="key-requests-error">
					<p className="text-destructive font-medium">{t("keyRequestsAdmin.loadFailed")}</p>
					<p className="text-muted-foreground mt-1">{getErrorMessage(error)}</p>
				</Card>
			) : (
				<div className="border-border bg-card rounded-sm border">
					<Table>
						<TableHeader>
							<TableRow>
								<TableHead>{t("keyRequestsAdmin.col_applicant")}</TableHead>
								<TableHead>{t("keyRequestsAdmin.col_team")}</TableHead>
								<TableHead>{t("keyRequestsAdmin.col_kind")}</TableHead>
								<TableHead>{t("keyRequestsAdmin.col_status")}</TableHead>
								<TableHead>{t("keyRequestsAdmin.col_purpose")}</TableHead>
								<TableHead>{t("keyRequestsAdmin.col_budget")}</TableHead>
								<TableHead>{t("keyRequestsAdmin.col_virtual_key")}</TableHead>
								<TableHead>{t("keyRequestsAdmin.col_created")}</TableHead>
								<TableHead className="text-right">{t("keyRequestsAdmin.col_actions")}</TableHead>
							</TableRow>
						</TableHeader>
						<TableBody>
							{isLoading ? (
								<TableRow>
									<TableCell colSpan={9} className="text-muted-foreground py-8 text-center text-sm" data-testid="key-requests-loading">
										<Loader2 className="mr-2 inline h-4 w-4 animate-spin" />
										{t("keyRequestsAdmin.loading")}
									</TableCell>
								</TableRow>
							) : requests.length === 0 ? (
								<TableRow>
									<TableCell colSpan={9} className="text-muted-foreground py-8 text-center text-sm" data-testid="key-requests-empty">
										{t("keyRequestsAdmin.empty")}
									</TableCell>
								</TableRow>
							) : (
								requests.map((request) => (
									<TableRow key={request.id} data-testid={`key-requests-row-${request.id}`}>
										<TableCell className="text-xs">
											<span className="font-medium">{userLabels.get(request.user_id) ?? request.user_id}</span>
										</TableCell>
										<TableCell className="text-xs">{request.team_name || request.team_id}</TableCell>
										<TableCell>
											<Badge variant="outline">{t(keyRequestKindLabelKey(request.kind))}</Badge>
										</TableCell>
										<TableCell>
											<Badge variant={keyRequestStatusVariant(request.status)} data-testid={`key-requests-status-${request.id}`}>
												{t(keyRequestStatusLabelKey(request.status))}
											</Badge>
										</TableCell>
										<TableCell className="max-w-[260px] text-sm whitespace-normal">
											<p>{request.purpose}</p>
											{request.requested_models && request.requested_models.length > 0 && (
												<p className="text-muted-foreground mt-1 text-xs">
													{t("keyRequestsAdmin.requestedModels", { models: request.requested_models.join(", ") })}
												</p>
											)}
										</TableCell>
										<TableCell className="text-xs tabular-nums">
											<span data-testid={`key-requests-budget-${request.id}`}>{formatKeyRequestBudget(request.budget_limit)}</span>
											{request.reset_duration && (
												<p className="text-muted-foreground mt-1" data-testid={`key-requests-reset-duration-${request.id}`}>
													{t("keyRequestsAdmin.resetDurationValue", {
														duration: formatKeyRequestResetDuration(request.reset_duration, t),
													})}
												</p>
											)}
										</TableCell>
										<TableCell className="text-xs" data-testid={`key-requests-virtual-key-${request.id}`}>
											{request.virtual_key_id ? (
												<>
													<p className="font-medium">{request.virtual_key_name || request.virtual_key_id}</p>
													{request.virtual_key_name && <p className="text-muted-foreground font-mono">{request.virtual_key_id}</p>}
												</>
											) : (
												<span className="text-muted-foreground">—</span>
											)}
										</TableCell>
										<TableCell className="text-muted-foreground text-xs">{new Date(request.created_at).toLocaleString()}</TableCell>
										<TableCell className="text-right">
											{request.status === "pending" ? (
												<div className="flex justify-end gap-1">
													<Button
														size="sm"
														onClick={() => setDecision({ mode: "approve", request })}
														data-testid={`key-requests-approve-${request.id}`}
													>
														<Check className="mr-1 h-3.5 w-3.5" />
														{t("keyRequestsAdmin.approve")}
													</Button>
													<Button
														size="sm"
														variant="outline"
														onClick={() => setDecision({ mode: "reject", request })}
														data-testid={`key-requests-reject-${request.id}`}
													>
														<X className="mr-1 h-3.5 w-3.5" />
														{t("keyRequestsAdmin.reject")}
													</Button>
												</div>
											) : (
												<span className="text-muted-foreground text-xs">{request.decision_note || "—"}</span>
											)}
										</TableCell>
									</TableRow>
								))
							)}
						</TableBody>
					</Table>
				</div>
			)}

			{!isError && (
				<Pagination
					offset={offset}
					limit={limit}
					totalCount={data?.total ?? 0}
					onOffsetChange={setOffset}
					onLimitChange={setLimit}
					pageSizeOptions={[10, 25, 50, 100]}
					dataTestIdPrefix="key-requests-pagination"
				/>
			)}

			<KeyRequestDecisionDialog
				open={!!decision}
				onOpenChange={(open) => {
					if (!open) setDecision(null);
				}}
				mode={decision?.mode ?? "approve"}
				request={decision?.request ?? null}
				isSubmitting={isApproving || isRejecting}
				onApprove={onApprove}
				onReject={onReject}
			/>
		</div>
	);
}