import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Sheet, SheetContent, SheetDescription, SheetHeader, SheetTitle } from "@/components/ui/sheet";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { parseAsSafeString } from "@/lib/queryParamsParser";
import { buildAuditLogsExportUrl, getErrorMessage, useGetAuditLogQuery, useListAuditLogsQuery } from "@/lib/store";
import type { AuditLogEntry, AuditLogListParams } from "@/lib/store/apis/auditLogsApi";
import { Download, RefreshCw, ShieldCheck } from "lucide-react";
import { useQueryState } from "nuqs";
import { useMemo, useState } from "react";
import { useTranslation } from "react-i18next";

const PAGE_SIZE = 50;

function normalizeTimeInput(value: string): string {
	const trimmed = value.trim();
	if (!trimmed) return "";
	if (trimmed.includes("T")) {
		const parsed = new Date(trimmed);
		if (!Number.isNaN(parsed.getTime())) return parsed.toISOString();
	}
	return trimmed;
}

function prettyJSON(raw: string | null | undefined): string {
	if (!raw) return "";
	try {
		return JSON.stringify(JSON.parse(raw), null, 2);
	} catch {
		return raw;
	}
}

export default function AuditLogsView() {
	const { t } = useTranslation("governance-ui");
	const [teamIdParam, setTeamIdParam] = useQueryState("team_id", parseAsSafeString);
	const initialTeamID = teamIdParam ?? "";
	const [draft, setDraft] = useState({
		action: "",
		actor_type: "all",
		actor_id: "",
		actor_email: "",
		target_type: "",
		target_id: "",
		team_id: initialTeamID,
		start_time: "",
		end_time: "",
	});
	const [applied, setApplied] = useState({ ...draft });
	const [offset, setOffset] = useState(0);
	const [selectedID, setSelectedID] = useState<string | null>(null);

	const params = useMemo<AuditLogListParams>(() => {
		const out: AuditLogListParams = { limit: PAGE_SIZE, offset };
		if (applied.action.trim()) out.action = applied.action.trim();
		if (applied.actor_type !== "all") out.actor_type = applied.actor_type;
		if (applied.actor_id.trim()) out.actor_id = applied.actor_id.trim();
		if (applied.actor_email.trim()) out.actor_email = applied.actor_email.trim();
		if (applied.target_type.trim()) out.target_type = applied.target_type.trim();
		if (applied.target_id.trim()) out.target_id = applied.target_id.trim();
		if (applied.team_id.trim()) out.team_id = applied.team_id.trim();
		if (applied.start_time.trim()) out.start_time = normalizeTimeInput(applied.start_time);
		if (applied.end_time.trim()) out.end_time = normalizeTimeInput(applied.end_time);
		return out;
	}, [applied, offset]);

	const { data, isLoading, isFetching, isError, error, refetch } = useListAuditLogsQuery(params);
	const { data: detailResp, isFetching: detailFetching } = useGetAuditLogQuery(selectedID ?? "", { skip: !selectedID });
	const rows = data?.audit_logs ?? [];
	const total = data?.total ?? 0;
	const rowForDetail = detailResp?.audit_log ?? (rows.find((row) => row.id === selectedID) as AuditLogEntry | undefined) ?? null;

	const applyFilters = () => {
		setApplied({ ...draft });
		void setTeamIdParam(draft.team_id.trim() || null);
		setOffset(0);
	};

	const resetFilters = () => {
		const empty = {
			action: "",
			actor_type: "all",
			actor_id: "",
			actor_email: "",
			target_type: "",
			target_id: "",
			team_id: "",
			start_time: "",
			end_time: "",
		};
		setDraft(empty);
		setApplied(empty);
		void setTeamIdParam(null);
		setOffset(0);
	};

	const startIndex = total === 0 ? 0 : offset + 1;
	const endIndex = Math.min(offset + rows.length, total);

	return (
		<div className="flex h-full flex-col gap-4 p-6" data-testid="audit-logs-view">
			<header className="flex flex-wrap items-end justify-between gap-3">
				<div>
					<h1 className="text-foreground flex items-center gap-2 text-2xl font-semibold" data-testid="audit-logs-title">
						<ShieldCheck className="h-5 w-5" />
						{t("auditLogs.title")}
					</h1>
					<p className="text-muted-foreground mt-1 text-sm">{t("auditLogs.subtitle")}</p>
				</div>
				<div className="flex items-center gap-2">
					<Button
						variant="outline"
						size="sm"
						onClick={() => window.open(buildAuditLogsExportUrl(params), "_blank", "noopener,noreferrer")}
						data-testid="audit-logs-export-csv"
						title={t("auditLogs.exportHint")}
					>
						<Download className="mr-1 h-4 w-4" />
						{t("auditLogs.exportCsv")}
					</Button>
					<Button variant="outline" size="sm" onClick={() => refetch()} isLoading={isFetching} data-testid="audit-logs-refresh">
						<RefreshCw className="mr-1 h-4 w-4" />
						{t("auditLogs.refresh")}
					</Button>
				</div>
			</header>

			<Card data-testid="audit-logs-filters">
				<CardHeader>
					<CardTitle className="text-base">{t("auditLogs.filters")}</CardTitle>
					<CardDescription>{t("auditLogs.filtersHint")}</CardDescription>
				</CardHeader>
				<CardContent className="grid grid-cols-1 gap-3 md:grid-cols-3">
					<div className="space-y-1">
						<Label htmlFor="audit-filter-action">{t("auditLogs.action")}</Label>
						<Input
							id="audit-filter-action"
							value={draft.action}
							onChange={(e) => setDraft((d) => ({ ...d, action: e.target.value }))}
							placeholder={t("auditLogs.actionPlaceholder")}
							data-testid="audit-logs-filter-action"
						/>
					</div>
					<div className="space-y-1">
						<Label>{t("auditLogs.actorType")}</Label>
						<Select value={draft.actor_type} onValueChange={(v) => setDraft((d) => ({ ...d, actor_type: v }))}>
							<SelectTrigger data-testid="audit-logs-filter-actor-type">
								<SelectValue />
							</SelectTrigger>
							<SelectContent>
								<SelectItem value="all">{t("auditLogs.actorTypeAll")}</SelectItem>
								<SelectItem value="admin">{t("auditLogs.actorAdmin")}</SelectItem>
								<SelectItem value="member">{t("auditLogs.actorMember")}</SelectItem>
								<SelectItem value="system">{t("auditLogs.actorSystem")}</SelectItem>
							</SelectContent>
						</Select>
					</div>
					<div className="space-y-1">
						<Label htmlFor="audit-filter-actor-id">{t("auditLogs.actorId")}</Label>
						<Input
							id="audit-filter-actor-id"
							value={draft.actor_id}
							onChange={(e) => setDraft((d) => ({ ...d, actor_id: e.target.value }))}
							placeholder={t("auditLogs.actorIdPlaceholder")}
							data-testid="audit-logs-filter-actor-id"
						/>
					</div>
					<div className="space-y-1">
						<Label htmlFor="audit-filter-actor-email">{t("auditLogs.actorEmail")}</Label>
						<Input
							id="audit-filter-actor-email"
							value={draft.actor_email}
							onChange={(e) => setDraft((d) => ({ ...d, actor_email: e.target.value }))}
							placeholder={t("auditLogs.actorEmailPlaceholder")}
							data-testid="audit-logs-filter-actor-email"
						/>
					</div>
					<div className="space-y-1">
						<Label htmlFor="audit-filter-target-type">{t("auditLogs.targetType")}</Label>
						<Input
							id="audit-filter-target-type"
							value={draft.target_type}
							onChange={(e) => setDraft((d) => ({ ...d, target_type: e.target.value }))}
							placeholder={t("auditLogs.targetTypePlaceholder")}
							data-testid="audit-logs-filter-target-type"
						/>
					</div>
					<div className="space-y-1">
						<Label htmlFor="audit-filter-target-id">{t("auditLogs.targetId")}</Label>
						<Input
							id="audit-filter-target-id"
							value={draft.target_id}
							onChange={(e) => setDraft((d) => ({ ...d, target_id: e.target.value }))}
							placeholder={t("auditLogs.targetIdPlaceholder")}
							data-testid="audit-logs-filter-target-id"
						/>
					</div>
					<div className="space-y-1">
						<Label htmlFor="audit-filter-team-id">{t("auditLogs.teamId")}</Label>
						<Input
							id="audit-filter-team-id"
							value={draft.team_id}
							onChange={(e) => setDraft((d) => ({ ...d, team_id: e.target.value }))}
							placeholder={t("auditLogs.teamIdPlaceholder")}
							data-testid="audit-logs-filter-team-id"
						/>
					</div>
					<div className="space-y-1">
						<Label htmlFor="audit-filter-start">{t("auditLogs.startTime")}</Label>
						<Input
							id="audit-filter-start"
							type="datetime-local"
							value={draft.start_time}
							onChange={(e) => setDraft((d) => ({ ...d, start_time: e.target.value }))}
							data-testid="audit-logs-filter-start-time"
						/>
					</div>
					<div className="space-y-1">
						<Label htmlFor="audit-filter-end">{t("auditLogs.endTime")}</Label>
						<Input
							id="audit-filter-end"
							type="datetime-local"
							value={draft.end_time}
							onChange={(e) => setDraft((d) => ({ ...d, end_time: e.target.value }))}
							data-testid="audit-logs-filter-end-time"
						/>
					</div>
					<div className="flex items-end gap-2 md:col-span-3">
						<Button onClick={applyFilters} data-testid="audit-logs-apply-filters">
							{t("auditLogs.apply")}
						</Button>
						<Button variant="outline" onClick={resetFilters} data-testid="audit-logs-reset-filters">
							{t("auditLogs.reset")}
						</Button>
					</div>
				</CardContent>
			</Card>

			<Card className="min-h-0 flex-1">
				<CardHeader className="flex flex-row items-center justify-between gap-3">
					<div>
						<CardTitle className="text-base">{t("auditLogs.listTitle")}</CardTitle>
						<CardDescription data-testid="audit-logs-count">
							{t("auditLogs.countLabel", { count: total, start: startIndex, end: endIndex })}
						</CardDescription>
					</div>
					<div className="flex items-center gap-2">
						<Button
							variant="outline"
							size="sm"
							disabled={offset === 0}
							onClick={() => setOffset(Math.max(0, offset - PAGE_SIZE))}
							data-testid="audit-logs-prev"
						>
							{t("auditLogs.prev")}
						</Button>
						<Button
							variant="outline"
							size="sm"
							disabled={offset + PAGE_SIZE >= total}
							onClick={() => setOffset(offset + PAGE_SIZE)}
							data-testid="audit-logs-next"
						>
							{t("auditLogs.next")}
						</Button>
					</div>
				</CardHeader>
				<CardContent>
					{isLoading ? (
						<div className="text-muted-foreground flex items-center justify-center py-10 text-sm" data-testid="audit-logs-loading">
							<RefreshCw className="mr-2 h-4 w-4 animate-spin" />
							{t("auditLogs.loading")}
						</div>
					) : isError ? (
						<div className="text-destructive py-6 text-sm" data-testid="audit-logs-error">
							{t("auditLogs.loadFailed")}: {getErrorMessage(error)}
						</div>
					) : rows.length === 0 ? (
						<div className="text-muted-foreground py-10 text-center text-sm" data-testid="audit-logs-empty">
							{t("auditLogs.empty")}
						</div>
					) : (
						<Table data-testid="audit-logs-table">
							<TableHeader>
								<TableRow>
									<TableHead>{t("auditLogs.colTime")}</TableHead>
									<TableHead>{t("auditLogs.colAction")}</TableHead>
									<TableHead>{t("auditLogs.colActor")}</TableHead>
									<TableHead>{t("auditLogs.colTarget")}</TableHead>
									<TableHead>{t("auditLogs.colTeam")}</TableHead>
									<TableHead>{t("auditLogs.colSummary")}</TableHead>
									<TableHead />
								</TableRow>
							</TableHeader>
							<TableBody>
								{rows.map((row) => (
									<TableRow key={row.id} data-testid={`audit-log-row-${row.id}`}>
										<TableCell className="text-xs whitespace-nowrap">{new Date(row.created_at).toLocaleString()}</TableCell>
										<TableCell className="font-mono text-xs">{row.action}</TableCell>
										<TableCell className="text-xs">
											<div className="flex flex-col">
												<span className="font-medium">{row.actor_email || row.actor_id || "—"}</span>
												<span className="text-muted-foreground">
													{row.actor_type}
													{row.actor_id && row.actor_email ? ` · ${row.actor_id}` : ""}
												</span>
											</div>
										</TableCell>
										<TableCell className="text-xs">
											{row.target_type}
											{row.target_id ? ` · ${row.target_id}` : ""}
										</TableCell>
										<TableCell className="font-mono text-xs">{row.team_id || "—"}</TableCell>
										<TableCell className="max-w-[320px] truncate text-xs" title={row.summary}>
											{row.summary}
										</TableCell>
										<TableCell>
											<Button variant="ghost" size="sm" onClick={() => setSelectedID(row.id)} data-testid={`audit-log-view-${row.id}`}>
												{t("auditLogs.viewDetail")}
											</Button>
										</TableCell>
									</TableRow>
								))}
							</TableBody>
						</Table>
					)}
				</CardContent>
			</Card>

			<Sheet
				open={!!selectedID}
				onOpenChange={(open) => {
					if (!open) setSelectedID(null);
				}}
			>
				<SheetContent side="right" data-testid="audit-log-detail-sheet">
					<SheetHeader>
						<SheetTitle>{t("auditLogs.detailTitle")}</SheetTitle>
						<SheetDescription>{rowForDetail?.action ?? t("auditLogs.detailDescription")}</SheetDescription>
					</SheetHeader>
					<div className="flex-1 space-y-4 overflow-y-auto px-4 pb-4 text-sm" data-testid="audit-log-detail-body">
						{!rowForDetail ? (
							<div className="text-muted-foreground">{detailFetching ? t("auditLogs.loading") : t("auditLogs.empty")}</div>
						) : (
							<>
								<div className="grid grid-cols-1 gap-2">
									<div className="flex justify-between gap-3">
										<span className="text-muted-foreground">{t("auditLogs.colTime")}</span>
										<span>{new Date(rowForDetail.created_at).toLocaleString()}</span>
									</div>
									<div className="flex justify-between gap-3">
										<span className="text-muted-foreground">{t("auditLogs.action")}</span>
										<Badge variant="outline" className="font-mono">
											{rowForDetail.action}
										</Badge>
									</div>
									<div className="flex justify-between gap-3">
										<span className="text-muted-foreground">{t("auditLogs.colActor")}</span>
										<span className="text-right">
											{rowForDetail.actor_email || rowForDetail.actor_id || "—"} ({rowForDetail.actor_type})
										</span>
									</div>
									<div className="flex justify-between gap-3">
										<span className="text-muted-foreground">{t("auditLogs.colTarget")}</span>
										<span className="text-right">
											{rowForDetail.target_type}
											{rowForDetail.target_id ? ` · ${rowForDetail.target_id}` : ""}
										</span>
									</div>
									<div className="flex justify-between gap-3">
										<span className="text-muted-foreground">{t("auditLogs.colTeam")}</span>
										<span className="font-mono">{rowForDetail.team_id || "—"}</span>
									</div>
									<div className="flex justify-between gap-3">
										<span className="text-muted-foreground">{t("auditLogs.requestId")}</span>
										<span className="font-mono text-xs">{rowForDetail.request_id || "—"}</span>
									</div>
									<div className="flex justify-between gap-3">
										<span className="text-muted-foreground">IP</span>
										<span className="font-mono text-xs">{rowForDetail.ip || "—"}</span>
									</div>
								</div>
								<div>
									<div className="text-muted-foreground mb-1 text-xs font-medium">{t("auditLogs.colSummary")}</div>
									<div className="break-words">{rowForDetail.summary || "—"}</div>
								</div>
								<div>
									<div className="text-muted-foreground mb-1 text-xs font-medium">{t("auditLogs.before")}</div>
									<pre
										className="bg-muted max-h-60 overflow-auto rounded-sm p-2 text-xs whitespace-pre-wrap"
										data-testid="audit-log-detail-before"
									>
										{prettyJSON(rowForDetail.before_json) || t("auditLogs.noDiff")}
									</pre>
								</div>
								<div>
									<div className="text-muted-foreground mb-1 text-xs font-medium">{t("auditLogs.after")}</div>
									<pre
										className="bg-muted max-h-60 overflow-auto rounded-sm p-2 text-xs whitespace-pre-wrap"
										data-testid="audit-log-detail-after"
									>
										{prettyJSON(rowForDetail.after_json) || t("auditLogs.noDiff")}
									</pre>
								</div>
							</>
						)}
					</div>
				</SheetContent>
			</Sheet>
		</div>
	);
}