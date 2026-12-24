import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { getErrorMessage, useCancelKeyRequestMutation, useListMyKeyRequestsQuery } from "@/lib/store";
import { Link } from "@tanstack/react-router";
import type { KeyRequestListParams, KeyRequestStatus } from "@/lib/store/apis/keyRequestsApi";
import {
	formatKeyRequestBudget,
	formatKeyRequestResetDuration,
	keyRequestKindLabelKey,
	keyRequestStatusLabelKey,
	keyRequestStatusVariant,
} from "@/lib/utils/keyRequestDisplay";
import { Gauge, KeyRound, Loader2, RefreshCw, Undo2, UserPlus } from "lucide-react";
import { useMemo, useState } from "react";
import { useTranslation } from "react-i18next";
import { toast } from "sonner";
import { JoinTeamSheet } from "../../views/joinTeamSheet";
import { AddVkSheet } from "./addVkSheet";
import { ExtendQuotaSheet } from "./extendQuotaSheet";

type StatusFilter = "all" | KeyRequestStatus;

export default function MemberRequestsView() {
	const { t } = useTranslation("governance-ui");
	const [statusFilter, setStatusFilter] = useState<StatusFilter>("all");
	const [joinOpen, setJoinOpen] = useState(false);
	const [extendOpen, setExtendOpen] = useState(false);
	const [addVkOpen, setAddVkOpen] = useState(false);
	const [cancellingID, setCancellingID] = useState<string | null>(null);

	const params = useMemo<KeyRequestListParams>(() => {
		const out: KeyRequestListParams = { limit: 100, offset: 0 };
		if (statusFilter !== "all") out.status = statusFilter;
		return out;
	}, [statusFilter]);

	const { data, isLoading, isFetching, isError, error, refetch } = useListMyKeyRequestsQuery(params);
	const [cancelKeyRequest] = useCancelKeyRequestMutation();

	const requests = data?.key_requests ?? [];

	const onCancel = async (reqID: string) => {
		setCancellingID(reqID);
		try {
			await cancelKeyRequest(reqID).unwrap();
			toast.success(t("users.keyRequests.withdrawn"));
		} catch (e) {
			toast.error(getErrorMessage(e));
		} finally {
			setCancellingID(null);
		}
	};

	return (
		<div className="mx-auto max-w-6xl space-y-6 p-8" data-testid="member-requests-view">
			<header className="flex flex-wrap items-end justify-between gap-3">
				<div>
					<h1 className="text-foreground text-2xl font-semibold">{t("users.keyRequests.myTitle")}</h1>
					<p className="text-muted-foreground mt-1 text-sm">{t("users.keyRequests.mySubtitle")}</p>
				</div>
				<div className="flex flex-wrap items-center gap-2">
					<Button variant="outline" onClick={() => setJoinOpen(true)} data-testid="member-requests-join-team">
						<UserPlus className="mr-1.5 h-4 w-4" />
						{t("users.keyRequests.newJoin")}
					</Button>
					<Button variant="outline" onClick={() => setExtendOpen(true)} data-testid="member-requests-extend-quota">
						<Gauge className="mr-1.5 h-4 w-4" />
						{t("users.keyRequests.newExtendQuota")}
					</Button>
					<Button variant="outline" onClick={() => setAddVkOpen(true)} data-testid="member-requests-add-vk">
						<KeyRound className="mr-1.5 h-4 w-4" />
						{t("users.keyRequests.newAddVk")}
					</Button>
					<Button variant="ghost" size="icon" onClick={() => refetch()} disabled={isFetching} data-testid="member-requests-refresh">
						<RefreshCw className={`h-4 w-4 ${isFetching ? "animate-spin" : ""}`} />
					</Button>
				</div>
			</header>

			<div className="flex items-center gap-3">
				<Select value={statusFilter} onValueChange={(value) => setStatusFilter(value as StatusFilter)}>
					<SelectTrigger className="w-44" data-testid="member-requests-status-filter">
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
			</div>

			{isError ? (
				<Card className="p-6 text-sm" data-testid="member-requests-error">
					<p className="text-destructive font-medium">{t("users.keyRequests.myLoadFailed")}</p>
					<p className="text-muted-foreground mt-1">{getErrorMessage(error)}</p>
				</Card>
			) : (
				<div className="border-border bg-card rounded-sm border">
					<Table>
						<TableHeader>
							<TableRow>
								<TableHead>{t("users.keyRequests.colTeam")}</TableHead>
								<TableHead>{t("users.keyRequests.colKind")}</TableHead>
								<TableHead>{t("users.keyRequests.colStatus")}</TableHead>
								<TableHead>{t("users.keyRequests.colDecisionNote")}</TableHead>
								<TableHead>{t("users.keyRequests.colBudget")}</TableHead>
								<TableHead>{t("users.keyRequests.colIssuedKey")}</TableHead>
								<TableHead>{t("users.keyRequests.colCreated")}</TableHead>
								<TableHead className="text-right">{t("users.keyRequests.colActions")}</TableHead>
							</TableRow>
						</TableHeader>
						<TableBody>
							{isLoading ? (
								<TableRow>
									<TableCell colSpan={8} className="text-muted-foreground py-8 text-center text-sm" data-testid="member-requests-loading">
										<Loader2 className="mr-2 inline h-4 w-4 animate-spin" />
										{t("users.keyRequests.myLoading")}
									</TableCell>
								</TableRow>
							) : requests.length === 0 ? (
								<TableRow>
									<TableCell colSpan={8} className="text-muted-foreground py-8 text-center text-sm" data-testid="member-requests-empty">
										{t("users.keyRequests.myEmpty")}
									</TableCell>
								</TableRow>
							) : (
								requests.map((request) => (
									<TableRow key={request.id} data-testid={`member-request-row-${request.id}`}>
										<TableCell className="text-sm">{request.team_name || request.team_id}</TableCell>
										<TableCell>
											<Badge variant="outline">{t(keyRequestKindLabelKey(request.kind))}</Badge>
										</TableCell>
										<TableCell>
											<Badge variant={keyRequestStatusVariant(request.status)} data-testid={`member-request-status-${request.id}`}>
												{t(keyRequestStatusLabelKey(request.status))}
											</Badge>
										</TableCell>
										<TableCell className="max-w-[240px] text-xs whitespace-normal">
											{request.decision_note || <span className="text-muted-foreground">—</span>}
										</TableCell>
										<TableCell className="text-xs tabular-nums">
											<span data-testid={`member-request-budget-${request.id}`}>{formatKeyRequestBudget(request.budget_limit)}</span>
											{request.reset_duration && (
												<p className="text-muted-foreground mt-1" data-testid={`member-request-reset-duration-${request.id}`}>
													{t("users.keyRequests.resetDurationValue", {
														duration: formatKeyRequestResetDuration(request.reset_duration, t),
													})}
												</p>
											)}
										</TableCell>
										<TableCell className="text-xs" data-testid={`member-request-vk-${request.id}`}>
											{request.virtual_key_id ? (
												<div className="space-y-1">
													<p className="font-medium">{request.virtual_key_name || request.virtual_key_id}</p>
													{request.virtual_key_name && <p className="text-muted-foreground font-mono">{request.virtual_key_id}</p>}
													{request.status === "approved" && (
														<Link to="/member/keys" className="text-primary underline" data-testid={`member-request-vk-link-${request.id}`}>
															{t("users.keyRequests.openKeys")}
														</Link>
													)}
												</div>
											) : (
												<span className="text-muted-foreground">—</span>
											)}
										</TableCell>
										<TableCell className="text-muted-foreground text-xs">{new Date(request.created_at).toLocaleString()}</TableCell>
										<TableCell className="text-right">
											{request.status === "pending" && (
												<Button
													size="sm"
													variant="outline"
													onClick={() => onCancel(request.id)}
													disabled={cancellingID === request.id}
													data-testid={`member-request-cancel-${request.id}`}
												>
													{cancellingID === request.id ? (
														<Loader2 className="mr-1 h-3.5 w-3.5 animate-spin" />
													) : (
														<Undo2 className="mr-1 h-3.5 w-3.5" />
													)}
													{t("users.keyRequests.withdraw")}
												</Button>
											)}
										</TableCell>
									</TableRow>
								))
							)}
						</TableBody>
					</Table>
				</div>
			)}

			<JoinTeamSheet open={joinOpen} onOpenChange={setJoinOpen} />
			<ExtendQuotaSheet open={extendOpen} onOpenChange={setExtendOpen} />
			<AddVkSheet open={addVkOpen} onOpenChange={setAddVkOpen} />
		</div>
	);
}