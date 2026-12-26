import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Sheet, SheetContent, SheetDescription, SheetHeader, SheetTitle } from "@/components/ui/sheet";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { getErrorMessage, useGetMemberTeamAuditLogQuery, useListMemberTeamAuditLogsQuery } from "@/lib/store";
import type { AuditLogEntry } from "@/lib/store/apis/auditLogsApi";
import { Copy, Loader2, RefreshCw, ShieldCheck } from "lucide-react";
import { useMemo, useState } from "react";
import { useTranslation } from "react-i18next";
import { toast } from "sonner";

const PAGE_SIZE = 25;

interface Props {
	teamID: string;
}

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

export default function TeamWorkspaceAuditTab({ teamID }: Props) {
	const { t } = useTranslation("governance-ui");
	const [draft, setDraft] = useState({
		action: "",
		actor_id: "",
		actor_email: "",
		start_time: "",
		end_time: "",
	});
	const [applied, setApplied] = useState({ ...draft });
	const [offset, setOffset] = useState(0);
	const [selectedID, setSelectedID] = useState<string | null>(null);

	const params = useMemo(() => {
		const out: {
			teamID: string;
			action?: string;
			actor_id?: string;
			actor_email?: string;
			start_time?: string;
			end_time?: string;
			limit: number;
			offset: number;
		} = { teamID, limit: PAGE_SIZE, offset };
		if (applied.action.trim()) out.action = applied.action.trim();
		if (applied.actor_id.trim()) out.actor_id = applied.actor_id.trim();
		if (applied.actor_email.trim()) out.actor_email = applied.actor_email.trim();
		if (applied.start_time.trim()) out.start_time = normalizeTimeInput(applied.start_time);
		if (applied.end_time.trim()) out.end_time = normalizeTimeInput(applied.end_time);
		return out;
	}, [applied, offset, teamID]);

	const { data, isLoading, isFetching, error, refetch } = useListMemberTeamAuditLogsQuery(params);
	const detailQuery = useGetMemberTeamAuditLogQuery({ teamID, auditID: selectedID ?? "" }, { skip: !selectedID });

	const rows = data?.audit_logs ?? [];
	const total = data?.total ?? 0;
	const detail: AuditLogEntry | null =
		detailQuery.data?.audit_log ?? (rows.find((row) => row.id === selectedID) as AuditLogEntry | undefined) ?? null;
	const startIndex = total === 0 ? 0 : offset + 1;
	const endIndex = Math.min(offset + rows.length, total);

	const applyFilters = () => {
		setApplied({ ...draft });
		setOffset(0);
	};
	const resetFilters = () => {
		const empty = { action: "", actor_id: "", actor_email: "", start_time: "", end_time: "" };
		setDraft(empty);
		setApplied(empty);
		setOffset(0);
	};
	const copyDetail = async () => {
		if (!detail) return;
		try {
			await navigator.clipboard.writeText(
				JSON.stringify(
					{
						id: detail.id,
						created_at: detail.created_at,
						action: detail.action,
						actor_type: detail.actor_type,
						actor_id: detail.actor_id,
						actor_email: detail.actor_email,
						target_type: detail.target_type,
						target_id: detail.target_id,
						summary: detail.summary,
						before: prettyJSON(detail.before_json) || null,
						after: prettyJSON(detail.after_json) || null,
					},
					null,
					2,
				),
			);
			toast.success(t("memberTeamWorkspace.audit.copied"));
		} catch {
			toast.error(getErrorMessage(error));
		}
	};

	return (
		<div className="space-y-4" data-testid={`member-team-audit-tab-${teamID}`}>
			<Card data-testid="member-team-audit-filters">
				<CardHeader>
					<CardTitle className="flex items-center gap-2 text-base">
						<ShieldCheck className="h-4 w-4" />
						{t("memberTeamWorkspace.audit.title")}
					</CardTitle>
					<CardDescription>{t("memberTeamWorkspace.audit.description")}</CardDescription>
				</CardHeader>
				<CardContent className="space-y-4">
					<p className="text-muted-foreground text-xs" data-testid="member-team-audit-scope-note">
						{t("memberTeamWorkspace.audit.scopeNote")}
					</p>
					<div className="grid grid-cols-1 gap-3 md:grid-cols-3">
						<div className="space-y-1">
							<Label htmlFor="team-audit-action">{t("auditLogs.action")}</Label>
							<Input
								id="team-audit-action"
								value={draft.action}
								onChange={(e) => setDraft((d) => ({ ...d, action: e.target.value }))}
								placeholder={t("auditLogs.actionPlaceholder")}
								data-testid="member-team-audit-filter-action"
							/>
						</div>
						<div className="space-y-1">
							<Label htmlFor="team-audit-actor-id">{t("auditLogs.actorId")}</Label>
							<Input
								id="team-audit-actor-id"
								value={draft.actor_id}
								onChange={(e) => setDraft((d) => ({ ...d, actor_id: e.target.value }))}
								placeholder={t("auditLogs.actorIdPlaceholder")}
								data-testid="member-team-audit-filter-actor-id"
							/>
						</div>
						<div className="space-y-1">
							<Label htmlFor="team-audit-actor-email">{t("auditLogs.actorEmail")}</Label>
							<Input
								id="team-audit-actor-email"
								value={draft.actor_email}
								onChange={(e) => setDraft((d) => ({ ...d, actor_email: e.target.value }))}
								placeholder={t("auditLogs.actorEmailPlaceholder")}
								data-testid="member-team-audit-filter-actor-email"
							/>
						</div>
						<div className="space-y-1">
							<Label htmlFor="team-audit-start">{t("auditLogs.startTime")}</Label>
							<Input
								id="team-audit-start"
								type="datetime-local"
								value={draft.start_time}
								onChange={(e) => setDraft((d) => ({ ...d, start_time: e.target.value }))}
								data-testid="member-team-audit-filter-start-time"
							/>
						</div>
						<div className="space-y-1">
							<Label htmlFor="team-audit-end">{t("auditLogs.endTime")}</Label>
							<Input
								id="team-audit-end"
								type="datetime-local"
								value={draft.end_time}
								onChange={(e) => setDraft((d) => ({ ...d, end_time: e.target.value }))}
								data-testid="member-team-audit-filter-end-time"
							/>
						</div>
						<div className="flex items-end gap-2">
							<Button onClick={applyFilters} data-testid="member-team-audit-apply-filters">
								{t("auditLogs.apply")}
							</Button>
							<Button variant="outline" onClick={resetFilters} data-testid="member-team-audit-reset-filters">
								{t("auditLogs.reset")}
							</Button>
						</div>
					</div>
				</CardContent>
			</Card>

			<Card>
				<CardHeader className="flex flex-row flex-wrap items-center justify-between gap-3">
					<div>
						<CardTitle className="text-base">{t("auditLogs.listTitle")}</CardTitle>
						<CardDescription data-testid="member-team-audit-count">
							{t("auditLogs.countLabel", { count: total, start: startIndex, end: endIndex })}
						</CardDescription>
					</div>
					<div className="flex items-center gap-2">
						<Button
							variant="outline"
							size="sm"
							disabled={offset === 0}
							onClick={() => setOffset(Math.max(0, offset - PAGE_SIZE))}
							data-testid="member-team-audit-prev"
						>
							{t("auditLogs.prev")}
						</Button>
						<Button
							variant="outline"
							size="sm"
							disabled={offset + PAGE_SIZE >= total}
							onClick={() => setOffset(offset + PAGE_SIZE)}
							data-testid="member-team-audit-next"
						>
							{t("auditLogs.next")}
						</Button>
						<Button variant="outline" size="sm" onClick={() => refetch()} isLoading={isFetching} data-testid="member-team-audit-refresh">
							<RefreshCw className="mr-1 h-4 w-4" />
							{t("memberTeamWorkspace.refresh")}
						</Button>
					</div>
				</CardHeader>
				<CardContent>
					{isLoading ? (
						<div className="text-muted-foreground flex items-center justify-center py-8" data-testid="member-team-audit-loading">
							<Loader2 className="mr-2 h-4 w-4 animate-spin" />
							{t("auditLogs.loading")}
						</div>
					) : error ? (
						<div className="text-destructive py-6 text-center text-sm" data-testid="member-team-audit-error">
							{t("auditLogs.loadFailed")}: {getErrorMessage(error)}
						</div>
					) : rows.length === 0 ? (
						<div className="text-muted-foreground py-8 text-center text-sm" data-testid="member-team-audit-empty">
							{t("auditLogs.empty")}
						</div>
					) : (
						<div className="border-border overflow-auto rounded-sm border">
							<Table data-testid="member-team-audit-table">
								<TableHeader>
									<TableRow>
										<TableHead>{t("auditLogs.colTime")}</TableHead>
										<TableHead>{t("auditLogs.colAction")}</TableHead>
										<TableHead>{t("auditLogs.colActor")}</TableHead>
										<TableHead>{t("auditLogs.colTarget")}</TableHead>
										<TableHead>{t("auditLogs.colSummary")}</TableHead>
										<TableHead />
									</TableRow>
								</TableHeader>
								<TableBody>
									{rows.map((row) => (
										<TableRow key={row.id} data-testid={`member-team-audit-row-${row.id}`}>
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
											<TableCell className="max-w-[320px] truncate text-xs" title={row.summary}>
												{row.summary}
											</TableCell>
											<TableCell>
												<Button
													variant="ghost"
													size="sm"
													onClick={() => setSelectedID(row.id)}
													data-testid={`member-team-audit-view-${row.id}`}
												>
													{t("auditLogs.viewDetail")}
												</Button>
											</TableCell>
										</TableRow>
									))}
								</TableBody>
							</Table>
						</div>
					)}
				</CardContent>
			</Card>

			<Sheet open={!!selectedID} onOpenChange={(open) => !open && setSelectedID(null)}>
				<SheetContent side="right" data-testid="member-team-audit-detail-sheet">
					<SheetHeader>
						<SheetTitle>{t("auditLogs.detailTitle")}</SheetTitle>
						<SheetDescription>{detail?.action ?? t("auditLogs.detailDescription")}</SheetDescription>
					</SheetHeader>
					<div className="flex-1 space-y-4 overflow-y-auto px-4 pb-4 text-sm" data-testid="member-team-audit-detail-body">
						{!detail ? (
							<div className="text-muted-foreground">{detailQuery.isFetching ? t("auditLogs.loading") : t("auditLogs.empty")}</div>
						) : (
							<>
								<div className="flex flex-wrap items-center gap-2">
									<Badge variant="outline" className="font-mono">
										{detail.action}
									</Badge>
									<Button variant="outline" size="sm" onClick={() => void copyDetail()} data-testid="member-team-audit-copy-detail">
										<Copy className="mr-1 h-3 w-3" />
										{t("memberTeamWorkspace.audit.copyDetail")}
									</Button>
								</div>
								<dl className="grid grid-cols-1 gap-2">
									<div className="flex justify-between gap-3">
										<dt className="text-muted-foreground">{t("auditLogs.colTime")}</dt>
										<dd>{new Date(detail.created_at).toLocaleString()}</dd>
									</div>
									<div className="flex justify-between gap-3">
										<dt className="text-muted-foreground">{t("auditLogs.colActor")}</dt>
										<dd className="text-right">
											{detail.actor_email || detail.actor_id || "—"} ({detail.actor_type})
										</dd>
									</div>
									<div className="flex justify-between gap-3">
										<dt className="text-muted-foreground">{t("auditLogs.colTarget")}</dt>
										<dd className="text-right">
											{detail.target_type}
											{detail.target_id ? ` · ${detail.target_id}` : ""}
										</dd>
									</div>
									<div className="flex justify-between gap-3">
										<dt className="text-muted-foreground">{t("auditLogs.requestId")}</dt>
										<dd className="font-mono text-xs">{detail.request_id || "—"}</dd>
									</div>
									<div className="flex justify-between gap-3">
										<dt className="text-muted-foreground">IP</dt>
										<dd className="font-mono text-xs">{detail.ip || "—"}</dd>
									</div>
								</dl>
								<div>
									<div className="text-muted-foreground mb-1 text-xs font-medium">{t("auditLogs.colSummary")}</div>
									<div className="break-words">{detail.summary || "—"}</div>
								</div>
								<div>
									<div className="text-muted-foreground mb-1 text-xs font-medium">{t("auditLogs.before")}</div>
									<pre
										className="bg-muted max-h-60 overflow-auto rounded-sm p-2 text-xs whitespace-pre-wrap"
										data-testid="member-team-audit-detail-before"
									>
										{prettyJSON(detail.before_json) || t("auditLogs.noDiff")}
									</pre>
								</div>
								<div>
									<div className="text-muted-foreground mb-1 text-xs font-medium">{t("auditLogs.after")}</div>
									<pre
										className="bg-muted max-h-60 overflow-auto rounded-sm p-2 text-xs whitespace-pre-wrap"
										data-testid="member-team-audit-detail-after"
									>
										{prettyJSON(detail.after_json) || t("auditLogs.noDiff")}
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