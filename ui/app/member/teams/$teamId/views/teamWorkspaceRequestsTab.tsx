import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Label } from "@/components/ui/label";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Sheet, SheetContent, SheetDescription, SheetFooter, SheetHeader, SheetTitle } from "@/components/ui/sheet";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { Textarea } from "@/components/ui/textarea";
import {
	getErrorMessage,
	useApproveMemberTeamKeyRequestMutation,
	useListMemberTeamKeyRequestsQuery,
	useRejectMemberTeamKeyRequestMutation,
} from "@/lib/store";
import type { KeyRequest, KeyRequestKind, KeyRequestStatus } from "@/lib/store/apis/keyRequestsApi";
import { Check, Loader2, RefreshCw, X } from "lucide-react";
import { useMemo, useState } from "react";
import { useTranslation } from "react-i18next";
import { toast } from "sonner";

interface Props {
	teamID: string;
}

type StatusFilter = "all" | KeyRequestStatus;
type KindFilter = "all" | KeyRequestKind;

interface RequesterKeyRequest extends KeyRequest {
	requester_email?: string;
	requester_display_name?: string;
}

function statusVariant(status: string): "default" | "secondary" | "success" | "warning" | "destructive" {
	switch (status) {
		case "pending":
			return "warning";
		case "approved":
			return "success";
		case "rejected":
		case "cancelled":
			return "destructive";
		default:
			return "secondary";
	}
}

export default function TeamWorkspaceRequestsTab({ teamID }: Props) {
	const { t } = useTranslation("governance-ui");
	const [statusFilter, setStatusFilter] = useState<StatusFilter>("all");
	const [kindFilter, setKindFilter] = useState<KindFilter>("all");
	const params = useMemo(() => {
		const out: { teamID: string; status?: KeyRequestStatus; kind?: KeyRequestKind; limit: number; offset: number } = {
			teamID,
			limit: 100,
			offset: 0,
		};
		if (statusFilter !== "all") out.status = statusFilter;
		if (kindFilter !== "all") out.kind = kindFilter;
		return out;
	}, [teamID, statusFilter, kindFilter]);

	const { data, isLoading, isFetching, error, refetch } = useListMemberTeamKeyRequestsQuery(params);
	const [approveRequest, { isLoading: isApproving }] = useApproveMemberTeamKeyRequestMutation();
	const [rejectRequest, { isLoading: isRejecting }] = useRejectMemberTeamKeyRequestMutation();
	const [decision, setDecision] = useState<{ mode: "approve" | "reject"; request: RequesterKeyRequest } | null>(null);
	const [decisionNote, setDecisionNote] = useState("");

	const requests = (data?.key_requests ?? []) as RequesterKeyRequest[];

	const openDecision = (mode: "approve" | "reject", request: RequesterKeyRequest) => {
		setDecisionNote("");
		setDecision({ mode, request });
	};

	const submitDecision = async () => {
		if (!decision) return;
		try {
			if (decision.mode === "approve") {
				await approveRequest({
					teamID,
					reqID: decision.request.id,
					body: decisionNote.trim() ? { decision_note: decisionNote.trim() } : {},
				}).unwrap();
				toast.success(t("memberTeamWorkspace.requests.approved"));
			} else {
				if (!decisionNote.trim()) {
					toast.error(t("memberTeamWorkspace.requests.rejectReasonRequired"));
					return;
				}
				await rejectRequest({
					teamID,
					reqID: decision.request.id,
					body: { decision_note: decisionNote.trim() },
				}).unwrap();
				toast.success(t("memberTeamWorkspace.requests.rejected"));
			}
			setDecision(null);
			refetch();
		} catch (e) {
			toast.error(getErrorMessage(e));
		}
	};

	return (
		<Card data-testid="member-team-requests-card">
			<CardHeader className="flex flex-row items-start justify-between gap-3">
				<div>
					<CardTitle className="text-base">{t("memberTeamWorkspace.requests.title")}</CardTitle>
					<CardDescription>{t("memberTeamWorkspace.requests.description")}</CardDescription>
				</div>
				<Button variant="outline" size="sm" onClick={() => refetch()} isLoading={isFetching} data-testid="member-team-requests-refresh">
					<RefreshCw className="mr-1 h-4 w-4" />
					{t("memberTeamWorkspace.refresh")}
				</Button>
			</CardHeader>
			<CardContent className="space-y-4">
				<div className="flex flex-wrap items-end gap-3">
					<div className="space-y-1">
						<Label>{t("memberTeamWorkspace.requests.filterStatus")}</Label>
						<Select value={statusFilter} onValueChange={(v) => setStatusFilter(v as StatusFilter)}>
							<SelectTrigger size="sm" className="w-[150px]" data-testid="member-team-requests-filter-status">
								<SelectValue />
							</SelectTrigger>
							<SelectContent>
								<SelectItem value="all">{t("memberTeamWorkspace.requests.all")}</SelectItem>
								<SelectItem value="pending">pending</SelectItem>
								<SelectItem value="approved">approved</SelectItem>
								<SelectItem value="rejected">rejected</SelectItem>
								<SelectItem value="cancelled">cancelled</SelectItem>
							</SelectContent>
						</Select>
					</div>
					<div className="space-y-1">
						<Label>{t("memberTeamWorkspace.requests.filterKind")}</Label>
						<Select value={kindFilter} onValueChange={(v) => setKindFilter(v as KindFilter)}>
							<SelectTrigger size="sm" className="w-[160px]" data-testid="member-team-requests-filter-kind">
								<SelectValue />
							</SelectTrigger>
							<SelectContent>
								<SelectItem value="all">{t("memberTeamWorkspace.requests.all")}</SelectItem>
								<SelectItem value="join_team">join_team</SelectItem>
								<SelectItem value="add_vk">add_vk</SelectItem>
								<SelectItem value="extend_quota">extend_quota</SelectItem>
							</SelectContent>
						</Select>
					</div>
					<p className="text-muted-foreground text-xs" data-testid="member-team-requests-extend-note">
						{t("memberTeamWorkspace.requests.extendQuotaNote")}
					</p>
				</div>

				{isLoading ? (
					<div className="text-muted-foreground flex justify-center py-8" data-testid="member-team-requests-loading">
						<Loader2 className="h-5 w-5 animate-spin" />
					</div>
				) : error ? (
					<div className="text-destructive py-4 text-sm" data-testid="member-team-requests-error">
						{getErrorMessage(error)}
					</div>
				) : requests.length === 0 ? (
					<div className="text-muted-foreground py-8 text-center text-sm" data-testid="member-team-requests-empty">
						{t("memberTeamWorkspace.requests.empty")}
					</div>
				) : (
					<Table data-testid="member-team-requests-table">
						<TableHeader>
							<TableRow>
								<TableHead>{t("memberTeamWorkspace.requests.colRequester")}</TableHead>
								<TableHead>{t("memberTeamWorkspace.requests.colKind")}</TableHead>
								<TableHead>{t("memberTeamWorkspace.requests.colPurpose")}</TableHead>
								<TableHead>{t("memberTeamWorkspace.requests.colStatus")}</TableHead>
								<TableHead>{t("memberTeamWorkspace.requests.colCreated")}</TableHead>
								<TableHead>{t("memberTeamWorkspace.requests.colActions")}</TableHead>
							</TableRow>
						</TableHeader>
						<TableBody>
							{requests.map((request) => {
								const pending = request.status === "pending";
								const isExtendQuota = request.kind === "extend_quota";
								const canDecide = pending && !isExtendQuota;
								return (
									<TableRow key={request.id} data-testid={`member-team-request-row-${request.id}`}>
										<TableCell>
											<div className="flex flex-col">
												<span className="text-sm font-medium">
													{request.requester_email || request.requester_display_name || request.user_id}
												</span>
												<span className="text-muted-foreground font-mono text-xs">{request.user_id}</span>
											</div>
										</TableCell>
										<TableCell>
											<Badge variant="outline">{request.kind}</Badge>
										</TableCell>
										<TableCell className="max-w-[260px] text-xs whitespace-normal">{request.purpose}</TableCell>
										<TableCell>
											<Badge variant={statusVariant(request.status)}>{request.status}</Badge>
										</TableCell>
										<TableCell className="text-xs">{new Date(request.created_at).toLocaleString()}</TableCell>
										<TableCell>
											{canDecide ? (
												<div className="flex items-center gap-1">
													<Button
														variant="ghost"
														size="sm"
														onClick={() => openDecision("approve", request)}
														data-testid={`member-team-request-approve-${request.id}`}
													>
														<Check className="mr-1 h-3.5 w-3.5" />
														{t("memberTeamWorkspace.requests.approve")}
													</Button>
													<Button
														variant="ghost"
														size="sm"
														className="text-destructive hover:text-destructive"
														onClick={() => openDecision("reject", request)}
														data-testid={`member-team-request-reject-${request.id}`}
													>
														<X className="mr-1 h-3.5 w-3.5" />
														{t("memberTeamWorkspace.requests.reject")}
													</Button>
												</div>
											) : isExtendQuota && pending ? (
												<Badge variant="secondary" data-testid={`member-team-request-admin-only-${request.id}`}>
													{t("memberTeamWorkspace.requests.platformAdminOnly")}
												</Badge>
											) : (
												<span className="text-muted-foreground text-xs">—</span>
											)}
										</TableCell>
									</TableRow>
								);
							})}
						</TableBody>
					</Table>
				)}
			</CardContent>

			<Sheet
				open={!!decision}
				onOpenChange={(open) => {
					if (!open) setDecision(null);
				}}
			>
				<SheetContent side="right" data-testid="member-team-request-decision-sheet">
					<SheetHeader>
						<SheetTitle>
							{decision?.mode === "approve"
								? t("memberTeamWorkspace.requests.approveTitle")
								: t("memberTeamWorkspace.requests.rejectTitle")}
						</SheetTitle>
						<SheetDescription>
							{decision
								? t("memberTeamWorkspace.requests.decisionDesc", {
										kind: decision.request.kind,
										user: decision.request.requester_email || decision.request.user_id,
									})
								: ""}
						</SheetDescription>
					</SheetHeader>
					<div className="flex-1 space-y-4 overflow-y-auto px-4">
						<div className="bg-muted/40 rounded-sm border p-3 text-sm">
							<div className="text-muted-foreground mb-1 text-xs">{t("memberTeamWorkspace.requests.colPurpose")}</div>
							<div className="whitespace-pre-wrap">{decision?.request.purpose}</div>
						</div>
						<div className="space-y-1">
							<Label htmlFor="member-team-decision-note">
								{decision?.mode === "approve"
									? t("memberTeamWorkspace.requests.decisionNoteOptional")
									: t("memberTeamWorkspace.requests.decisionNoteRequired")}
							</Label>
							<Textarea
								id="member-team-decision-note"
								value={decisionNote}
								onChange={(e) => setDecisionNote(e.target.value)}
								placeholder={t("memberTeamWorkspace.requests.decisionNotePlaceholder")}
								data-testid="member-team-request-decision-note"
							/>
						</div>
					</div>
					<SheetFooter>
						<Button
							onClick={() => void submitDecision()}
							isLoading={decision?.mode === "approve" ? isApproving : isRejecting}
							variant={decision?.mode === "reject" ? "destructive" : "default"}
							data-testid="member-team-request-decision-submit"
						>
							{decision?.mode === "approve" ? t("memberTeamWorkspace.requests.approve") : t("memberTeamWorkspace.requests.reject")}
						</Button>
						<Button variant="outline" onClick={() => setDecision(null)} data-testid="member-team-request-decision-cancel">
							{t("memberTeamWorkspace.cancel")}
						</Button>
					</SheetFooter>
				</SheetContent>
			</Sheet>
		</Card>
	);
}