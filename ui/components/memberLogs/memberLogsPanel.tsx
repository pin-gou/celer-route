import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { useCopyToClipboard } from "@/hooks/useCopyToClipboard";
import { getErrorMessage, useGetMemberLogsQuery, useGetMemberTeamLogsQuery } from "@/lib/store";
import type { MemberLogEntry, MemberLogFilters } from "@/lib/store/apis/memberLogsApi";
import { Copy, FileText, Loader2, RefreshCw, Search, X } from "lucide-react";
import { useMemo, useState } from "react";
import { useTranslation } from "react-i18next";
import { MemberLogDetailSheet } from "./memberLogDetailSheet";

interface Props {
	/** When set, the panel queries the team-scoped owner/admin logs endpoint. */
	teamID?: string;
}

function statusVariant(status: string): "default" | "secondary" | "success" | "warning" | "destructive" {
	switch (status) {
		case "success":
			return "success";
		case "error":
			return "destructive";
		case "processing":
			return "warning";
		default:
			return "secondary";
	}
}

interface DraftFilters {
	status: string;
	model: string;
	provider: string;
	requestId: string;
	virtualKeyId: string;
	startTime: string;
	endTime: string;
}

const EMPTY_DRAFT: DraftFilters = {
	status: "all",
	model: "",
	provider: "",
	requestId: "",
	virtualKeyId: "",
	startTime: "",
	endTime: "",
};

function toISO(value: string): string | undefined {
	if (!value) return undefined;
	const parsed = new Date(value);
	if (Number.isNaN(parsed.getTime())) return undefined;
	return parsed.toISOString();
}

export function MemberLogsPanel({ teamID }: Props) {
	const { t } = useTranslation("governance-ui");
	const { copy } = useCopyToClipboard({ toastOnSuccess: false, successMessage: t("memberLogs.copied") });
	const [draft, setDraft] = useState<DraftFilters>(EMPTY_DRAFT);
	const [applied, setApplied] = useState<DraftFilters>(EMPTY_DRAFT);
	const [limit] = useState(25);
	const [offset, setOffset] = useState(0);
	const [selectedLogID, setSelectedLogID] = useState<string | null>(null);

	const queryFilters = useMemo<MemberLogFilters>(() => {
		const out: MemberLogFilters = {};
		if (applied.status !== "all") out.status = applied.status;
		if (applied.model.trim()) out.model = applied.model.trim();
		if (applied.provider.trim()) out.provider = applied.provider.trim();
		if (applied.requestId.trim()) out.request_id = applied.requestId.trim();
		if (applied.virtualKeyId.trim()) out.virtual_key_id = applied.virtualKeyId.trim();
		const start = toISO(applied.startTime);
		const end = toISO(applied.endTime);
		if (start) out.start_time = start;
		if (end) out.end_time = end;
		return out;
	}, [applied]);

	const memberQuery = useGetMemberLogsQuery({ filters: queryFilters, limit, offset }, { skip: Boolean(teamID) });
	const teamQuery = useGetMemberTeamLogsQuery({ teamID: teamID ?? "", filters: queryFilters, limit, offset }, { skip: !teamID });
	const query = teamID ? teamQuery : memberQuery;
	const logs = (query.data?.logs ?? []) as MemberLogEntry[];
	const total = query.data?.total ?? 0;
	const pageStart = total === 0 ? 0 : offset + 1;
	const pageEnd = Math.min(offset + logs.length, total);
	const hasPrev = offset > 0;
	const hasNext = offset + limit < total;

	const applyFilters = () => {
		setOffset(0);
		setApplied(draft);
	};
	const clearFilters = () => {
		setDraft(EMPTY_DRAFT);
		setApplied(EMPTY_DRAFT);
		setOffset(0);
	};
	const onCopyRequestID = (entry: MemberLogEntry) => {
		copy(entry.request_id);
	};

	return (
		<Card data-testid={teamID ? "member-team-logs-card" : "member-logs-card"}>
			<CardHeader className="flex flex-row items-start justify-between gap-3">
				<div>
					<CardTitle className="flex items-center gap-2 text-base">
						<FileText className="h-4 w-4" />
						{t(teamID ? "memberLogs.teamTitle" : "memberLogs.title")}
					</CardTitle>
					<CardDescription>{t("memberLogs.description")}</CardDescription>
				</div>
				<Button
					variant="outline"
					size="sm"
					onClick={() => query.refetch()}
					isLoading={query.isFetching}
					data-testid={teamID ? "member-team-logs-refresh" : "member-logs-refresh"}
				>
					<RefreshCw className="mr-1 h-4 w-4" />
					{t("memberLogs.refresh")}
				</Button>
			</CardHeader>
			<CardContent className="space-y-4">
				<div className="grid grid-cols-1 gap-3 md:grid-cols-3 lg:grid-cols-4">
					<div className="space-y-1">
						<Label>{t("memberLogs.filters.status")}</Label>
						<Select value={draft.status} onValueChange={(v) => setDraft((d) => ({ ...d, status: v }))}>
							<SelectTrigger data-testid={teamID ? "member-team-logs-filter-status" : "member-logs-filter-status"}>
								<SelectValue />
							</SelectTrigger>
							<SelectContent>
								<SelectItem value="all">{t("memberLogs.filters.all")}</SelectItem>
								<SelectItem value="success">{t("memberLogs.status.success")}</SelectItem>
								<SelectItem value="error">{t("memberLogs.status.error")}</SelectItem>
								<SelectItem value="processing">{t("memberLogs.status.processing")}</SelectItem>
								<SelectItem value="cancelled">{t("memberLogs.status.cancelled")}</SelectItem>
							</SelectContent>
						</Select>
					</div>
					<div className="space-y-1">
						<Label htmlFor={`member-logs-provider-${teamID ?? "self"}`}>{t("memberLogs.filters.provider")}</Label>
						<Input
							id={`member-logs-provider-${teamID ?? "self"}`}
							value={draft.provider}
							onChange={(e) => setDraft((d) => ({ ...d, provider: e.target.value }))}
							placeholder="openai"
							data-testid={teamID ? "member-team-logs-filter-provider" : "member-logs-filter-provider"}
						/>
					</div>
					<div className="space-y-1">
						<Label htmlFor={`member-logs-model-${teamID ?? "self"}`}>{t("memberLogs.filters.model")}</Label>
						<Input
							id={`member-logs-model-${teamID ?? "self"}`}
							value={draft.model}
							onChange={(e) => setDraft((d) => ({ ...d, model: e.target.value }))}
							placeholder="gpt-4o"
							data-testid={teamID ? "member-team-logs-filter-model" : "member-logs-filter-model"}
						/>
					</div>
					<div className="space-y-1">
						<Label htmlFor={`member-logs-request-id-${teamID ?? "self"}`}>{t("memberLogs.filters.requestId")}</Label>
						<Input
							id={`member-logs-request-id-${teamID ?? "self"}`}
							value={draft.requestId}
							onChange={(e) => setDraft((d) => ({ ...d, requestId: e.target.value }))}
							placeholder="request-id"
							data-testid={teamID ? "member-team-logs-filter-request-id" : "member-logs-filter-request-id"}
						/>
					</div>
					<div className="space-y-1">
						<Label htmlFor={`member-logs-vk-${teamID ?? "self"}`}>{t("memberLogs.filters.virtualKey")}</Label>
						<Input
							id={`member-logs-vk-${teamID ?? "self"}`}
							value={draft.virtualKeyId}
							onChange={(e) => setDraft((d) => ({ ...d, virtualKeyId: e.target.value }))}
							placeholder="vk id"
							data-testid={teamID ? "member-team-logs-filter-vk" : "member-logs-filter-vk"}
						/>
					</div>
					<div className="space-y-1">
						<Label htmlFor={`member-logs-start-${teamID ?? "self"}`}>{t("memberLogs.filters.startTime")}</Label>
						<Input
							id={`member-logs-start-${teamID ?? "self"}`}
							type="datetime-local"
							value={draft.startTime}
							onChange={(e) => setDraft((d) => ({ ...d, startTime: e.target.value }))}
							data-testid={teamID ? "member-team-logs-filter-start" : "member-logs-filter-start"}
						/>
					</div>
					<div className="space-y-1">
						<Label htmlFor={`member-logs-end-${teamID ?? "self"}`}>{t("memberLogs.filters.endTime")}</Label>
						<Input
							id={`member-logs-end-${teamID ?? "self"}`}
							type="datetime-local"
							value={draft.endTime}
							onChange={(e) => setDraft((d) => ({ ...d, endTime: e.target.value }))}
							data-testid={teamID ? "member-team-logs-filter-end" : "member-logs-filter-end"}
						/>
					</div>
				</div>
				<div className="flex flex-wrap items-center gap-2">
					<Button onClick={applyFilters} size="sm" data-testid={teamID ? "member-team-logs-apply" : "member-logs-apply"}>
						<Search className="mr-1 h-4 w-4" />
						{t("memberLogs.apply")}
					</Button>
					<Button variant="outline" size="sm" onClick={clearFilters} data-testid={teamID ? "member-team-logs-clear" : "member-logs-clear"}>
						<X className="mr-1 h-4 w-4" />
						{t("memberLogs.clear")}
					</Button>
					<span className="text-muted-foreground ml-auto text-xs" data-testid={teamID ? "member-team-logs-count" : "member-logs-count"}>
						{t("memberLogs.count", { total })}
					</span>
				</div>

				{query.isLoading ? (
					<div className="flex justify-center py-10" data-testid={teamID ? "member-team-logs-loading" : "member-logs-loading"}>
						<Loader2 className="text-muted-foreground h-5 w-5 animate-spin" />
					</div>
				) : query.isError ? (
					<div className="space-y-2 py-6" data-testid={teamID ? "member-team-logs-error" : "member-logs-error"}>
						<p className="text-destructive text-sm">{getErrorMessage(query.error)}</p>
						<Button variant="outline" size="sm" onClick={() => query.refetch()}>
							{t("memberLogs.retry")}
						</Button>
					</div>
				) : logs.length === 0 ? (
					<p
						className="text-muted-foreground py-8 text-center text-sm"
						data-testid={teamID ? "member-team-logs-empty" : "member-logs-empty"}
					>
						{t("memberLogs.empty")}
					</p>
				) : (
					<div className="overflow-x-auto">
						<Table data-testid={teamID ? "member-team-logs-table" : "member-logs-table"}>
							<TableHeader>
								<TableRow>
									<TableHead>{t("memberLogs.columns.time")}</TableHead>
									<TableHead>{t("memberLogs.columns.status")}</TableHead>
									<TableHead>{t("memberLogs.columns.model")}</TableHead>
									<TableHead>{t("memberLogs.columns.latency")}</TableHead>
									<TableHead>{t("memberLogs.columns.tokens")}</TableHead>
									<TableHead>{t("memberLogs.columns.cost")}</TableHead>
									{teamID ? <TableHead>{t("memberLogs.columns.member")}</TableHead> : null}
									<TableHead>{t("memberLogs.columns.key")}</TableHead>
									<TableHead>{t("memberLogs.columns.requestId")}</TableHead>
									<TableHead>{t("memberLogs.columns.error")}</TableHead>
								</TableRow>
							</TableHeader>
							<TableBody>
								{logs.map((entry) => (
									<TableRow
										key={entry.id}
										className="cursor-pointer"
										onClick={() => setSelectedLogID(entry.id)}
										data-testid={teamID ? `member-team-log-row-${entry.id}` : `member-log-row-${entry.id}`}
									>
										<TableCell className="text-xs whitespace-nowrap">{new Date(entry.timestamp).toLocaleString()}</TableCell>
										<TableCell>
											<Badge variant={statusVariant(entry.status)}>{entry.status}</Badge>
										</TableCell>
										<TableCell className="text-xs">
											<div className="font-medium">{entry.model}</div>
											<div className="text-muted-foreground">{entry.provider_display_name || entry.provider}</div>
										</TableCell>
										<TableCell className="text-xs whitespace-nowrap">{entry.latency_ms != null ? `${entry.latency_ms} ms` : "—"}</TableCell>
										<TableCell className="text-xs whitespace-nowrap">{entry.total_tokens}</TableCell>
										<TableCell className="text-xs whitespace-nowrap">{entry.cost != null ? `$${entry.cost.toFixed(6)}` : "—"}</TableCell>
										{teamID ? <TableCell className="text-xs">{entry.user_display_name || entry.user_id || "—"}</TableCell> : null}
										<TableCell className="text-xs">{entry.virtual_key_name || entry.virtual_key_id || "—"}</TableCell>
										<TableCell className="text-xs">
											<button
												type="button"
												className="hover:text-foreground text-muted-foreground inline-flex items-center gap-1 font-mono"
												onClick={(e) => {
													e.stopPropagation();
													onCopyRequestID(entry);
												}}
												data-testid={(teamID ? "member-team-log-copy-" : "member-log-copy-") + entry.id}
											>
												<span className="max-w-[120px] truncate">{entry.request_id}</span>
												<Copy className="h-3 w-3" />
											</button>
										</TableCell>
										<TableCell className="max-w-[220px] text-xs">
											{entry.error ? (
												<span className="text-destructive">
													{entry.error.category} ({entry.error.status_code})
												</span>
											) : (
												"—"
											)}
										</TableCell>
									</TableRow>
								))}
							</TableBody>
						</Table>
					</div>
				)}

				<div className="flex items-center justify-between gap-2">
					<span className="text-muted-foreground text-xs" data-testid={teamID ? "member-team-logs-page-info" : "member-logs-page-info"}>
						{t("memberLogs.pageInfo", { start: pageStart, end: pageEnd, total })}
					</span>
					<div className="flex gap-2">
						<Button
							variant="outline"
							size="sm"
							disabled={!hasPrev}
							onClick={() => setOffset((v) => Math.max(0, v - limit))}
							data-testid={teamID ? "member-team-logs-prev" : "member-logs-prev"}
						>
							{t("memberLogs.prev")}
						</Button>
						<Button
							variant="outline"
							size="sm"
							disabled={!hasNext}
							onClick={() => setOffset((v) => v + limit)}
							data-testid={teamID ? "member-team-logs-next" : "member-logs-next"}
						>
							{t("memberLogs.next")}
						</Button>
					</div>
				</div>
				<p className="text-muted-foreground text-xs" data-testid={teamID ? "member-team-logs-boundary-note" : "member-logs-boundary-note"}>
					{t("memberLogs.boundaryNote")}
				</p>
			</CardContent>
			<MemberLogDetailSheet
				open={selectedLogID !== null}
				onOpenChange={(open) => {
					if (!open) setSelectedLogID(null);
				}}
				logID={selectedLogID}
				teamID={teamID}
			/>
		</Card>
	);
}