import {
	AlertDialog,
	AlertDialogAction,
	AlertDialogCancel,
	AlertDialogContent,
	AlertDialogDescription,
	AlertDialogFooter,
	AlertDialogHeader,
	AlertDialogTitle,
	AlertDialogTrigger,
} from "@/components/ui/alertDialog";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { getErrorMessage, useApplyReconciliationMutation, useGetReconciliationQuery, usePreviewReconciliationMutation } from "@/lib/store";
import type {
	DatasheetCorrection,
	ReconciliationApplyResponse,
	ReconciliationItem,
	ReconciliationPreviewResponse,
} from "@/lib/store/apis/reportsApi";
import { buildReconciliationExportUrl } from "@/lib/store/apis/reportsApi";
import {
	localizeReconciliationBatchNote,
	localizeReconciliationBlocked,
	localizeReconciliationCacheError,
	localizeReconciliationCorrectionNote,
	localizeReconciliationError,
} from "@/lib/utils/reportMessages";
import { Link, useParams } from "@tanstack/react-router";
import { AlertTriangle, ArrowLeft, CheckCircle2, ClipboardCheck, Download, Eye, Loader2, Play, RefreshCw, ShieldCheck } from "lucide-react";
import { useEffect, useState } from "react";
import { useTranslation } from "react-i18next";
import {
	formatDeltaPercent,
	formatInteger,
	formatPerToken,
	formatReconciliationAmount,
	formatUtcDateTime,
} from "../../views/reconciliationFormat";

interface AppliedSnapshot {
	applied_at?: string;
	ratio?: number;
	changes?: DatasheetCorrection[];
}

function parseAppliedSnapshot(notes?: string | null): AppliedSnapshot | null {
	if (!notes) return null;
	const idx = notes.indexOf("snapshot=");
	if (idx < 0) return null;
	const raw = notes.slice(idx + "snapshot=".length);
	try {
		return JSON.parse(raw) as AppliedSnapshot;
	} catch {
		return null;
	}
}

function splitNotes(notes?: string | null): { text: string; snapshot: AppliedSnapshot | null } {
	if (!notes) return { text: "", snapshot: null };
	const idx = notes.indexOf("snapshot=");
	const snapshot = parseAppliedSnapshot(notes);
	if (idx < 0) return { text: notes, snapshot: null };
	return { text: notes.slice(0, idx).trim(), snapshot };
}

function statusVariant(status: string): "default" | "secondary" | "destructive" | "outline" | "success" | "warning" {
	switch (status) {
		case "applied":
			return "success";
		case "matched":
			return "default";
		case "pending":
			return "warning";
		case "error":
			return "destructive";
		default:
			return "secondary";
	}
}

function DatasheetChangesTable({ rows, currency, testIdPrefix }: { rows: DatasheetCorrection[]; currency: string; testIdPrefix: string }) {
	const { t } = useTranslation("reports");
	return (
		<Table data-testid={`${testIdPrefix}-table`}>
			<TableHeader>
				<TableRow>
					<TableHead>{t("reconciliation.col_provider")}</TableHead>
					<TableHead>{t("reconciliation.col_model")}</TableHead>
					<TableHead>{t("reconciliation.col_mode")}</TableHead>
					<TableHead>{t("reconciliation.col_inputBefore")}</TableHead>
					<TableHead>{t("reconciliation.col_inputAfter")}</TableHead>
					<TableHead>{t("reconciliation.col_outputBefore")}</TableHead>
					<TableHead>{t("reconciliation.col_outputAfter")}</TableHead>
					<TableHead>{t("reconciliation.col_gateway")}</TableHead>
					<TableHead>{t("reconciliation.col_providerCost")}</TableHead>
					<TableHead>{t("reconciliation.col_priceDelta")}</TableHead>
				</TableRow>
			</TableHeader>
			<TableBody>
				{rows.map((row) => (
					<TableRow
						key={`${row.provider}-${row.model}-${row.mode}`}
						data-testid={`${testIdPrefix}-row-${row.provider}-${row.model}-${row.mode}`}
					>
						<TableCell className="font-mono text-xs">{row.provider}</TableCell>
						<TableCell className="font-mono text-xs">{row.model}</TableCell>
						<TableCell className="text-xs">{row.mode}</TableCell>
						<TableCell className="font-mono text-xs">{formatPerToken(row.input_cost_per_token_before)}</TableCell>
						<TableCell className="font-mono text-xs">{formatPerToken(row.input_cost_per_token_after)}</TableCell>
						<TableCell className="font-mono text-xs">{formatPerToken(row.output_cost_per_token_before)}</TableCell>
						<TableCell className="font-mono text-xs">{formatPerToken(row.output_cost_per_token_after)}</TableCell>
						<TableCell className="font-mono text-xs">{formatReconciliationAmount(row.gateway_cost, currency)}</TableCell>
						<TableCell className="font-mono text-xs">{formatReconciliationAmount(row.provider_cost, currency)}</TableCell>
						<TableCell className="font-mono text-xs">{formatDeltaPercent(row.price_delta_pct)}</TableCell>
					</TableRow>
				))}
			</TableBody>
		</Table>
	);
}

function ItemsTable({ items, currency }: { items: ReconciliationItem[]; currency: string }) {
	const { t } = useTranslation("reports");
	return (
		<Table data-testid="reconciliation-items-table">
			<TableHeader>
				<TableRow>
					<TableHead>{t("reconciliation.col_model")}</TableHead>
					<TableHead>{t("reconciliation.col_gatewayRequests")}</TableHead>
					<TableHead>{t("reconciliation.col_gatewayTokens")}</TableHead>
					<TableHead>{t("reconciliation.col_gatewayCost")}</TableHead>
					<TableHead>{t("reconciliation.col_providerRequests")}</TableHead>
					<TableHead>{t("reconciliation.col_providerTokens")}</TableHead>
					<TableHead>{t("reconciliation.col_providerCost")}</TableHead>
					<TableHead>{t("reconciliation.col_tokenDelta")}</TableHead>
					<TableHead>{t("reconciliation.col_priceDelta")}</TableHead>
				</TableRow>
			</TableHeader>
			<TableBody>
				{items.map((item) => (
					<TableRow key={item.id} data-testid={`reconciliation-item-${item.model}`}>
						<TableCell className="font-mono text-xs">{item.model}</TableCell>
						<TableCell className="font-mono text-xs">{formatInteger(item.gateway_requests)}</TableCell>
						<TableCell className="font-mono text-xs">{formatInteger(item.gateway_tokens)}</TableCell>
						<TableCell className="font-mono text-xs">{formatReconciliationAmount(item.gateway_cost, currency)}</TableCell>
						<TableCell className="font-mono text-xs">{formatInteger(item.provider_requests)}</TableCell>
						<TableCell className="font-mono text-xs">{formatInteger(item.provider_tokens)}</TableCell>
						<TableCell className="font-mono text-xs">{formatReconciliationAmount(item.provider_cost, currency)}</TableCell>
						<TableCell className="font-mono text-xs">{formatDeltaPercent(item.token_delta_pct)}</TableCell>
						<TableCell className="font-mono text-xs">{formatDeltaPercent(item.price_delta_pct)}</TableCell>
					</TableRow>
				))}
			</TableBody>
		</Table>
	);
}

export default function ReconciliationDetailView() {
	const { t } = useTranslation("reports");
	const { reconciliationId } = useParams({ from: "/workspace/reports/reconciliation/$reconciliationId" });
	const { data, isLoading, isFetching, isError, error, refetch } = useGetReconciliationQuery(reconciliationId);
	const [previewReconciliation, { isLoading: isPreviewing }] = usePreviewReconciliationMutation();
	const [applyReconciliation, { isLoading: isApplying }] = useApplyReconciliationMutation();

	const [previewResult, setPreviewResult] = useState<ReconciliationPreviewResponse | null>(null);
	const [previewError, setPreviewError] = useState<string | null>(null);
	const [applyResult, setApplyResult] = useState<ReconciliationApplyResponse | null>(null);
	const [applyError, setApplyError] = useState<string | null>(null);
	const [applyDialogOpen, setApplyDialogOpen] = useState(false);

	useEffect(() => {
		setPreviewResult(null);
		setPreviewError(null);
		setApplyResult(null);
		setApplyError(null);
		setApplyDialogOpen(false);
	}, [reconciliationId]);

	const onPreview = async () => {
		setPreviewError(null);
		try {
			const res = await previewReconciliation(reconciliationId).unwrap();
			setPreviewResult(res);
		} catch (err) {
			setPreviewError(getErrorMessage(err));
		}
	};

	const onApply = async () => {
		setApplyError(null);
		try {
			const res = await applyReconciliation(reconciliationId).unwrap();
			setApplyResult(res);
			if (res.result) setPreviewResult(res.result);
			setApplyDialogOpen(false);
		} catch (err) {
			setApplyError(getErrorMessage(err));
			setApplyDialogOpen(false);
		}
	};

	const onExport = () => {
		window.open(buildReconciliationExportUrl(reconciliationId), "_blank", "noopener,noreferrer");
	};

	if (isLoading) {
		return (
			<div className="flex min-h-[40vh] items-center justify-center" data-testid="reconciliation-detail-loading">
				<Loader2 className="text-muted-foreground h-6 w-6 animate-spin" />
			</div>
		);
	}

	if (isError || !data) {
		return (
			<div className="mx-auto max-w-6xl p-8">
				<Card>
					<CardHeader>
						<CardTitle>{t("loadFailed")}</CardTitle>
						<CardDescription title={error ? getErrorMessage(error) : undefined}>
							{error ? localizeReconciliationError(getErrorMessage(error), t) : t("reconciliation.notFound")}
						</CardDescription>
					</CardHeader>
					<CardContent>
						<Button asChild variant="outline">
							<Link to="/workspace/reports/reconciliation" data-testid="reconciliation-detail-error-back">
								{t("reconciliation.backToList")}
							</Link>
						</Button>
					</CardContent>
				</Card>
			</div>
		);
	}

	const batch = data.reconciliation;
	const currency = data.currency || "USD";
	const isApplied = batch.status === "applied";
	const { text: notesText, snapshot } = splitNotes(batch.notes);
	const localizedBatchNote = localizeReconciliationBatchNote(notesText, t);
	const localizedPreviewNote = localizeReconciliationCorrectionNote(previewResult?.note, t);
	const localizedApplyNote = localizeReconciliationCorrectionNote(applyResult?.note, t);
	const localizedBlocked = localizeReconciliationBlocked(previewResult?.blocked_reason, t);
	const localizedCacheError = localizeReconciliationCacheError(applyResult?.pricing_cache_reload_error, t);

	return (
		<div className="mx-auto max-w-6xl space-y-6 p-8" data-testid="reconciliation-detail-page">
			<header className="flex flex-wrap items-end justify-between gap-3">
				<div className="flex items-center gap-3">
					<Button asChild variant="ghost" size="icon">
						<Link to="/workspace/reports/reconciliation" data-testid="reconciliation-detail-back">
							<ArrowLeft className="h-4 w-4" />
						</Link>
					</Button>
					<div>
						<h1 className="text-foreground flex items-center gap-2 text-2xl font-semibold" data-testid="reconciliation-detail-title">
							<ClipboardCheck className="h-6 w-6" />
							{t("reconciliation.detailTitle", { provider: batch.provider })}
						</h1>
						<p className="text-muted-foreground mt-1 text-sm">
							{formatUtcDateTime(batch.period_start)} – {formatUtcDateTime(batch.period_end)}
						</p>
					</div>
				</div>
				<div className="flex items-center gap-2">
					<Badge variant={statusVariant(batch.status)} data-testid="reconciliation-detail-status">
						{t(`reconciliation.status_${batch.status}`)}
					</Badge>
					<Badge variant="outline">{t(`reconciliation.source_${batch.source}`)}</Badge>
					<Button variant="outline" size="sm" onClick={onExport} data-testid="reconciliation-detail-export">
						<Download className="mr-1 h-3 w-3" />
						{t("export")}
					</Button>
					<Button variant="outline" size="sm" onClick={() => refetch()} isLoading={isFetching} data-testid="reconciliation-detail-refresh">
						<RefreshCw className="mr-1 h-3 w-3" />
						{t("refresh")}
					</Button>
				</div>
			</header>

			<p className="text-muted-foreground text-xs" data-testid="reconciliation-detail-currency-note">
				{t("reconciliation.currencyNote", { currency })}
			</p>

			<div className="grid grid-cols-1 gap-4 sm:grid-cols-3" data-testid="reconciliation-detail-overview">
				<Card>
					<CardHeader className="pb-2">
						<CardDescription>{t("reconciliation.gatewayCost")}</CardDescription>
					</CardHeader>
					<CardContent>
						<p className="font-mono text-2xl font-semibold" data-testid="reconciliation-detail-gateway">
							{formatReconciliationAmount(batch.gateway_cost, currency)}
						</p>
					</CardContent>
				</Card>
				<Card>
					<CardHeader className="pb-2">
						<CardDescription>{t("reconciliation.providerCost")}</CardDescription>
					</CardHeader>
					<CardContent>
						<p className="font-mono text-2xl font-semibold" data-testid="reconciliation-detail-provider">
							{formatReconciliationAmount(batch.provider_cost, currency)}
						</p>
					</CardContent>
				</Card>
				<Card>
					<CardHeader className="pb-2">
						<CardDescription>{t("reconciliation.delta")}</CardDescription>
					</CardHeader>
					<CardContent>
						<p className="font-mono text-2xl font-semibold" data-testid="reconciliation-detail-delta">
							{formatReconciliationAmount(batch.delta, currency)}
						</p>
					</CardContent>
				</Card>
			</div>

			<Card>
				<CardContent className="grid grid-cols-1 gap-3 py-4 text-sm sm:grid-cols-3">
					<div>
						<p className="text-muted-foreground text-xs">{t("reconciliation.createdAt")}</p>
						<p data-testid="reconciliation-detail-created">{formatUtcDateTime(batch.created_at)}</p>
					</div>
					<div>
						<p className="text-muted-foreground text-xs">{t("reconciliation.updatedAt")}</p>
						<p data-testid="reconciliation-detail-updated">{formatUtcDateTime(batch.updated_at)}</p>
					</div>
					<div>
						<p className="text-muted-foreground text-xs">{t("reconciliation.batchId")}</p>
						<p className="font-mono text-xs" data-testid="reconciliation-detail-id">
							{batch.id}
						</p>
					</div>
				</CardContent>
			</Card>

			<Card>
				<CardHeader>
					<CardTitle className="text-base">{t("reconciliation.itemsTitle")}</CardTitle>
					<CardDescription>{t("reconciliation.itemsDesc")}</CardDescription>
				</CardHeader>
				<CardContent>
					{data.items.length === 0 ? (
						<p className="text-muted-foreground text-sm" data-testid="reconciliation-items-empty">
							{t("reconciliation.itemsEmpty")}
						</p>
					) : (
						<ItemsTable items={data.items} currency={currency} />
					)}
				</CardContent>
			</Card>

			<Card data-testid="reconciliation-actions-card">
				<CardHeader>
					<CardTitle className="text-base">{t("reconciliation.actionsTitle")}</CardTitle>
					<CardDescription>{t("reconciliation.actionsDesc")}</CardDescription>
				</CardHeader>
				<CardContent className="space-y-4">
					{isApplied && (
						<Alert variant="info" data-testid="reconciliation-already-applied">
							<ShieldCheck className="h-4 w-4" />
							<AlertTitle>{t("reconciliation.alreadyApplied")}</AlertTitle>
							<AlertDescription>{t("reconciliation.alreadyAppliedHint")}</AlertDescription>
						</Alert>
					)}

					<div className="flex flex-wrap items-center gap-2">
						<Button
							type="button"
							variant="outline"
							onClick={() => void onPreview()}
							isLoading={isPreviewing}
							disabled={isApplied}
							data-testid="reconciliation-preview-submit"
						>
							<Eye className="mr-1.5 h-4 w-4" />
							{t("reconciliation.preview")}
						</Button>

						<AlertDialog open={applyDialogOpen} onOpenChange={setApplyDialogOpen}>
							<AlertDialogTrigger asChild>
								<Button
									type="button"
									disabled={!previewResult?.can_apply || isApplied || isApplying}
									data-testid="reconciliation-apply-open"
								>
									<Play className="mr-1.5 h-4 w-4" />
									{t("reconciliation.apply")}
								</Button>
							</AlertDialogTrigger>
							<AlertDialogContent data-testid="reconciliation-apply-dialog">
								<AlertDialogHeader>
									<AlertDialogTitle>{t("reconciliation.applyTitle")}</AlertDialogTitle>
									<AlertDialogDescription className="space-y-2">
										<p>{t("reconciliation.applyWarningActualOnly")}</p>
										<p>{t("reconciliation.applyWarningCache")}</p>
										<p>{t("reconciliation.applyWarningRecalc")}</p>
										<p>{t("reconciliation.applyWarningNoRepeat")}</p>
									</AlertDialogDescription>
								</AlertDialogHeader>
								<AlertDialogFooter>
									<AlertDialogCancel data-testid="reconciliation-apply-cancel">{t("cancel")}</AlertDialogCancel>
									<AlertDialogAction
										disabled={isApplying}
										onClick={(e) => {
											e.preventDefault();
											void onApply();
										}}
										data-testid="reconciliation-apply-confirm"
									>
										{isApplying ? t("reconciliation.applying") : t("reconciliation.applyConfirm")}
									</AlertDialogAction>
								</AlertDialogFooter>
							</AlertDialogContent>
						</AlertDialog>
					</div>

					{!isApplied && !previewResult && !previewError && (
						<p className="text-muted-foreground text-xs" data-testid="reconciliation-preview-first">
							{t("reconciliation.previewFirstHint")}
						</p>
					)}

					{previewError && (
						<Alert variant="destructive" data-testid="reconciliation-preview-error">
							<AlertTriangle className="h-4 w-4" />
							<AlertTitle>{t("loadFailed")}</AlertTitle>
							<AlertDescription title={previewError}>{localizeReconciliationError(previewError, t)}</AlertDescription>
						</Alert>
					)}

					{applyError && (
						<Alert variant="destructive" data-testid="reconciliation-apply-error">
							<AlertTriangle className="h-4 w-4" />
							<AlertTitle>{t("reconciliation.applyFailedTitle")}</AlertTitle>
							<AlertDescription title={applyError}>{localizeReconciliationError(applyError, t)}</AlertDescription>
						</Alert>
					)}

					{previewResult && (
						<div className="border-border space-y-3 rounded-sm border p-4" data-testid="reconciliation-preview-card">
							<div>
								<p className="text-sm font-medium">{t("reconciliation.previewTitle")}</p>
								<p className="text-muted-foreground text-xs">
									{previewResult.dry_run ? t("reconciliation.previewDryRun") : t("reconciliation.previewApplied")}
								</p>
							</div>
							<div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
								<div>
									<p className="text-muted-foreground text-xs">{t("reconciliation.correctionRatio")}</p>
									<p className="font-mono text-lg font-semibold" data-testid="reconciliation-preview-ratio">
										{previewResult.correction_ratio.toFixed(4)}
									</p>
								</div>
								<div>
									<p className="text-muted-foreground text-xs">{t("reconciliation.logsAffected")}</p>
									<p className="font-mono text-lg font-semibold" data-testid="reconciliation-preview-logs-affected">
										{formatInteger(previewResult.logs_affected)}
									</p>
								</div>
							</div>
							{!previewResult.can_apply && previewResult.blocked_reason && (
								<Alert variant="warning" data-testid="reconciliation-preview-blocked">
									<AlertTriangle className="h-4 w-4" />
									<AlertTitle>{t("reconciliation.previewBlockedTitle")}</AlertTitle>
									<AlertDescription data-testid="reconciliation-blocked-reason" title={previewResult.blocked_reason}>
										{localizedBlocked}
									</AlertDescription>
								</Alert>
							)}
							{previewResult.datasheet_changes.length > 0 && (
								<DatasheetChangesTable rows={previewResult.datasheet_changes} currency={currency} testIdPrefix="reconciliation-preview" />
							)}
							{previewResult.note && localizedPreviewNote && (
								<p
									className="text-muted-foreground text-xs break-words"
									data-testid="reconciliation-preview-note"
									title={previewResult.note}
								>
									{localizedPreviewNote}
								</p>
							)}
						</div>
					)}

					{applyResult && (
						<div className="border-border space-y-3 rounded-sm border p-4" data-testid="reconciliation-apply-result">
							<p className="flex items-center gap-2 text-sm font-medium">
								<CheckCircle2 className="h-4 w-4 text-green-600" />
								{t("reconciliation.applySuccessTitle")}
							</p>
							<div className="grid grid-cols-1 gap-3 text-sm sm:grid-cols-2">
								<div>
									<p className="text-muted-foreground text-xs">{t("reconciliation.applyRowsWritten")}</p>
									<p className="font-mono" data-testid="reconciliation-apply-rows-written">
										{applyResult.datasheet_rows_written}
									</p>
								</div>
								<div>
									<p className="text-muted-foreground text-xs">{t("reconciliation.applyLogsAffected")}</p>
									<p className="font-mono" data-testid="reconciliation-apply-logs-affected">
										{formatInteger(applyResult.logs_affected_estimate)}
									</p>
								</div>
								<div>
									<p className="text-muted-foreground text-xs">{t("reconciliation.applyCacheReloaded")}</p>
									<p className="font-medium" data-testid="reconciliation-apply-cache-reloaded">
										{applyResult.pricing_cache_reloaded ? t("reconciliation.yes") : t("reconciliation.no")}
									</p>
								</div>
								<div>
									<p className="text-muted-foreground text-xs">{t("reconciliation.applySyncProtected")}</p>
									<p className="font-medium" data-testid="reconciliation-apply-sync-protected">
										{applyResult.sync_overwrite_protected ? t("reconciliation.yes") : t("reconciliation.no")}
									</p>
								</div>
								<div>
									<p className="text-muted-foreground text-xs">{t("reconciliation.applyStandardPricesModified")}</p>
									<p className="font-medium" data-testid="reconciliation-apply-standard-prices-modified">
										{applyResult.standard_prices_modified ? t("reconciliation.yes") : t("reconciliation.no")}
									</p>
								</div>
								<div>
									<p className="text-muted-foreground text-xs">{t("reconciliation.applyRequiresRecalc")}</p>
									<p className="font-medium" data-testid="reconciliation-apply-requires-recalc">
										{applyResult.requires_cost_recalc ? t("reconciliation.yes") : t("reconciliation.no")}
									</p>
								</div>
							</div>
							{applyResult.pricing_cache_reload_error && (
								<Alert variant="warning" data-testid="reconciliation-apply-cache-error">
									<AlertTriangle className="h-4 w-4" />
									<AlertTitle>{t("reconciliation.applyCacheReloadFailed")}</AlertTitle>
									<AlertDescription title={applyResult.pricing_cache_reload_error}>{localizedCacheError}</AlertDescription>
								</Alert>
							)}
							{applyResult.requires_cost_recalc && (
								<p className="text-muted-foreground text-xs" data-testid="reconciliation-apply-recalc-hint">
									{t("reconciliation.applyRecalcHint")}
								</p>
							)}
							{applyResult.changed_rows.length > 0 && (
								<DatasheetChangesTable rows={applyResult.changed_rows} currency={currency} testIdPrefix="reconciliation-apply-changes" />
							)}
							{applyResult.note && localizedApplyNote && (
								<p className="text-muted-foreground text-xs break-words" data-testid="reconciliation-apply-note" title={applyResult.note}>
									{localizedApplyNote}
								</p>
							)}
						</div>
					)}
				</CardContent>
			</Card>

			{(batch.notes || snapshot) && (
				<Card data-testid="reconciliation-notes-card">
					<CardHeader>
						<CardTitle className="text-base">{t("reconciliation.notesTitle")}</CardTitle>
					</CardHeader>
					<CardContent className="space-y-4">
						{notesText && localizedBatchNote && (
							<p className="text-muted-foreground text-xs break-words" data-testid="reconciliation-notes" title={notesText}>
								{localizedBatchNote}
							</p>
						)}
						{snapshot && (
							<div className="space-y-3" data-testid="reconciliation-snapshot">
								<p className="text-sm font-medium">{t("reconciliation.snapshotTitle")}</p>
								<div className="grid grid-cols-1 gap-3 text-sm sm:grid-cols-2">
									<div>
										<p className="text-muted-foreground text-xs">{t("reconciliation.snapshotAppliedAt")}</p>
										<p className="font-mono text-xs" data-testid="reconciliation-snapshot-applied-at">
											{formatUtcDateTime(snapshot.applied_at)}
										</p>
									</div>
									<div>
										<p className="text-muted-foreground text-xs">{t("reconciliation.snapshotRatio")}</p>
										<p className="font-mono text-xs" data-testid="reconciliation-snapshot-ratio">
											{snapshot.ratio !== undefined ? snapshot.ratio.toFixed(6) : "—"}
										</p>
									</div>
								</div>
								{snapshot.changes && snapshot.changes.length > 0 && (
									<DatasheetChangesTable rows={snapshot.changes} currency={currency} testIdPrefix="reconciliation-snapshot" />
								)}
							</div>
						)}
					</CardContent>
				</Card>
			)}
		</div>
	);
}