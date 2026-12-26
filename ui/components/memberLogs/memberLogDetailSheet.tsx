import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Sheet, SheetContent, SheetDescription, SheetHeader, SheetTitle } from "@/components/ui/sheet";
import { useCopyToClipboard } from "@/hooks/useCopyToClipboard";
import { getErrorMessage, useGetMemberLogDetailQuery, useGetMemberTeamLogDetailQuery } from "@/lib/store";
import type { MemberLogEntry } from "@/lib/store/apis/memberLogsApi";
import { Copy, Loader2, RefreshCw } from "lucide-react";
import type { ReactNode } from "react";
import { useTranslation } from "react-i18next";

interface Props {
	open: boolean;
	onOpenChange: (open: boolean) => void;
	logID: string | null;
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

export function MemberLogDetailSheet({ open, onOpenChange, logID, teamID }: Props) {
	const { t } = useTranslation("governance-ui");
	const { copy } = useCopyToClipboard({ toastOnSuccess: false, successMessage: t("memberLogs.copied") });
	const memberQuery = useGetMemberLogDetailQuery(logID ?? "", { skip: !open || !logID || Boolean(teamID) });
	const teamQuery = useGetMemberTeamLogDetailQuery({ teamID: teamID ?? "", logID: logID ?? "" }, { skip: !open || !logID || !teamID });
	const query = teamID ? teamQuery : memberQuery;
	const log: MemberLogEntry | undefined = query.data?.log;

	const rows: { label: string; value: ReactNode }[] = log
		? [
				{ label: t("memberLogs.detail.requestId"), value: <span className="font-mono text-xs break-all">{log.request_id}</span> },
				{ label: t("memberLogs.detail.status"), value: <Badge variant={statusVariant(log.status)}>{log.status}</Badge> },
				{ label: t("memberLogs.detail.providerModel"), value: `${log.provider_display_name || log.provider} / ${log.model}` },
				{ label: t("memberLogs.detail.latency"), value: log.latency_ms != null ? `${log.latency_ms} ms` : "—" },
				{
					label: t("memberLogs.detail.tokens"),
					value: `${log.prompt_tokens} / ${log.completion_tokens} / ${log.total_tokens}`,
				},
				{
					label: t("memberLogs.detail.cost"),
					value: log.cost != null ? `$${log.cost.toFixed(6)} (${log.cost_basis || "actual"})` : "—",
				},
				{ label: t("memberLogs.detail.virtualKey"), value: log.virtual_key_name || log.virtual_key_id || "—" },
				...(teamID
					? [
							{ label: t("memberLogs.detail.teamMember"), value: log.user_display_name || log.user_id || "—" },
							{ label: t("memberLogs.detail.team"), value: log.team_name || log.team_id || teamID },
						]
					: [{ label: t("memberLogs.detail.team"), value: log.team_name || log.team_id || "—" }]),
				{ label: t("memberLogs.detail.requestType"), value: log.object || "—" },
				{ label: t("memberLogs.detail.stream"), value: log.stream ? t("memberLogs.yes") : t("memberLogs.no") },
				{ label: t("memberLogs.detail.timestamp"), value: log.timestamp },
				{ label: t("memberLogs.detail.createdAt"), value: log.created_at },
			]
		: [];

	return (
		<Sheet open={open} onOpenChange={onOpenChange}>
			<SheetContent className="w-full overflow-y-auto p-6 sm:max-w-xl" data-testid="member-log-detail-sheet">
				<SheetHeader className="mb-4">
					<SheetTitle>{t("memberLogs.detail.title")}</SheetTitle>
					<SheetDescription>{t("memberLogs.detail.description")}</SheetDescription>
				</SheetHeader>
				{query.isLoading ? (
					<div className="flex justify-center py-12" data-testid="member-log-detail-loading">
						<Loader2 className="text-muted-foreground h-5 w-5 animate-spin" />
					</div>
				) : query.isError ? (
					<div className="space-y-3 py-6" data-testid="member-log-detail-error">
						<p className="text-destructive text-sm">{getErrorMessage(query.error)}</p>
						<Button variant="outline" size="sm" onClick={() => query.refetch()}>
							<RefreshCw className="mr-1 h-3 w-3" />
							{t("memberLogs.retry")}
						</Button>
					</div>
				) : !log ? (
					<p className="text-muted-foreground py-8 text-sm" data-testid="member-log-detail-empty">
						{t("memberLogs.detail.notFound")}
					</p>
				) : (
					<div className="space-y-4">
						<div className="flex flex-wrap items-center gap-2">
							<Button variant="outline" size="sm" onClick={() => copy(log.request_id)} data-testid="member-log-detail-copy-request-id">
								<Copy className="mr-1 h-3 w-3" />
								{t("memberLogs.copyRequestId")}
							</Button>
							{log.content_hidden ? <Badge variant="secondary">{t("memberLogs.contentHidden")}</Badge> : null}
							{log.payload_stripped ? <Badge variant="secondary">{t("memberLogs.payloadStripped")}</Badge> : null}
						</div>
						{log.error ? (
							<div
								className="border-destructive/40 bg-destructive/5 space-y-1 rounded-md border p-3"
								data-testid="member-log-detail-error-summary"
							>
								<p className="text-sm font-medium">
									{t("memberLogs.detail.errorSummary")} · {log.error.category} ({log.error.status_code})
								</p>
								<p className="text-muted-foreground text-sm">{log.error.message}</p>
							</div>
						) : null}
						<dl className="divide-border divide-y text-sm">
							{rows.map((row) => (
								<div key={row.label} className="flex flex-wrap items-start justify-between gap-2 py-2">
									<dt className="text-muted-foreground">{row.label}</dt>
									<dd className="max-w-[65%] text-right break-words">{row.value}</dd>
								</div>
							))}
						</dl>
						<p className="text-muted-foreground text-xs" data-testid="member-log-detail-boundary-note">
							{t("memberLogs.detail.boundaryNote")}
						</p>
					</div>
				)}
			</SheetContent>
		</Sheet>
	);
}