import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Pagination } from "@/components/ui/pagination";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { parseAsSafeString } from "@/lib/queryParamsParser";
import {
	getErrorMessage,
	useGetReconciliationCapabilitiesQuery,
	useListReconciliationsQuery,
	useRunReconciliationMutation,
} from "@/lib/store";
import type { ReconciliationBatch, ReconciliationListParams, ReconciliationRunResponse } from "@/lib/store/apis/reportsApi";
import { localizeReconciliationError } from "@/lib/utils/reportMessages";
import { Link } from "@tanstack/react-router";
import { AlertTriangle, ArrowLeft, ClipboardCheck, Loader2, Plus, RefreshCw } from "lucide-react";
import { parseAsInteger, useQueryStates } from "nuqs";
import { useMemo, useState } from "react";
import { useTranslation } from "react-i18next";
import { formatReconciliationAmount, formatUtcDateTime } from "./reconciliationFormat";
import ReconciliationManualForm from "./reconciliationManualForm";
import ReconciliationUploadForm from "./reconciliationUploadForm";

const PAGE_SIZE = 25;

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

function sourceVariant(source: string): "default" | "secondary" | "outline" {
	if (source === "manual") return "secondary";
	if (source === "invoice_upload") return "outline";
	return "default";
}

function clientStatusVariant(status: string): "default" | "secondary" | "success" | "warning" | "outline" {
	switch (status) {
		case "enabled":
			return "success";
		case "not_configured":
			return "warning";
		default:
			return "secondary";
	}
}

export default function ReconciliationListView() {
	const { t } = useTranslation("reports");
	const [filters, setFilters] = useQueryStates({
		provider: parseAsSafeString.withDefault(""),
		status: parseAsSafeString.withDefault(""),
		source: parseAsSafeString.withDefault(""),
		period_start: parseAsSafeString.withDefault(""),
		period_end: parseAsSafeString.withDefault(""),
		offset: parseAsInteger.withDefault(0),
	});

	const params = useMemo<ReconciliationListParams>(
		() => ({
			limit: PAGE_SIZE,
			offset: filters.offset || undefined,
			provider: filters.provider || undefined,
			status: filters.status || undefined,
			source: filters.source || undefined,
			period_start: filters.period_start || undefined,
			period_end: filters.period_end || undefined,
		}),
		[filters.provider, filters.status, filters.source, filters.period_start, filters.period_end, filters.offset],
	);

	const { data, isLoading, isFetching, isError, error, refetch } = useListReconciliationsQuery(params);
	const { data: capabilities, isError: capabilitiesError, error: capabilitiesQueryError } = useGetReconciliationCapabilitiesQuery();

	const rows: ReconciliationBatch[] = data?.reconciliations ?? [];
	const total = data?.total ?? 0;
	const currency = data?.currency || capabilities?.currency || "USD";

	const uploadSupported = capabilities?.invoice_upload_supported !== false;
	const manualSupported = capabilities?.manual_supported !== false;
	const clients = capabilities?.usage_api_clients ?? [];
	const configuredProviders =
		capabilities?.configured_usage_api_providers && capabilities.configured_usage_api_providers.length > 0
			? capabilities.configured_usage_api_providers
			: capabilities?.usage_api_available
				? (capabilities?.usage_api_providers ?? [])
				: [];
	const schedule = capabilities?.schedule;

	type FilterPatch = Partial<{
		provider: string | null;
		status: string | null;
		source: string | null;
		period_start: string | null;
		period_end: string | null;
		offset: number | null;
	}>;

	const setFilter = (patch: FilterPatch) => {
		void setFilters({ ...patch, offset: patch.offset === undefined ? null : patch.offset });
	};

	const hasFilters = !!filters.provider || !!filters.status || !!filters.source || !!filters.period_start || !!filters.period_end;

	const clearFilters = () => {
		void setFilters({
			provider: null,
			status: null,
			source: null,
			period_start: null,
			period_end: null,
			offset: null,
		});
	};

	return (
		<div className="mx-auto max-w-6xl space-y-6 p-8" data-testid="reconciliation-page">
			<header className="flex flex-wrap items-end justify-between gap-3">
				<div className="flex items-center gap-3">
					<Button asChild variant="ghost" size="icon">
						<Link to="/workspace/reports" data-testid="reconciliation-back">
							<ArrowLeft className="h-4 w-4" />
						</Link>
					</Button>
					<div>
						<h1 className="text-foreground flex items-center gap-2 text-2xl font-semibold">
							<ClipboardCheck className="h-6 w-6" />
							{t("reconciliation.title")}
						</h1>
						<p className="text-muted-foreground mt-1 text-sm">{t("reconciliation.subtitle")}</p>
					</div>
				</div>
				<Button variant="outline" size="sm" onClick={() => refetch()} isLoading={isFetching} data-testid="reconciliation-refresh">
					<RefreshCw className="mr-1 h-3 w-3" />
					{t("refresh")}
				</Button>
			</header>

			<p className="text-muted-foreground text-xs" data-testid="reconciliation-currency-note">
				{t("reconciliation.currencyNote", { currency })}
			</p>

			<Card data-testid="reconciliation-capabilities-card">
				<CardHeader className="pb-3">
					<CardTitle className="flex items-center gap-2 text-base">
						<ClipboardCheck className="h-4 w-4" />
						{t("reconciliation.capabilitiesTitle")}
					</CardTitle>
					<CardDescription>{t("reconciliation.capabilitiesDesc")}</CardDescription>
				</CardHeader>
				<CardContent className="space-y-4">
					{capabilitiesError && (
						<Alert variant="warning" data-testid="reconciliation-capabilities-error">
							<AlertTriangle className="h-4 w-4" />
							<AlertTitle>{t("reconciliation.capabilitiesUnavailable")}</AlertTitle>
							<AlertDescription title={getErrorMessage(capabilitiesQueryError)}>
								{localizeReconciliationError(getErrorMessage(capabilitiesQueryError), t)}
							</AlertDescription>
						</Alert>
					)}

					{capabilities && !capabilities.usage_api_available && (
						<Alert variant="warning" data-testid="reconciliation-usage-api-unavailable">
							<AlertTriangle className="h-4 w-4" />
							<AlertTitle>{t("reconciliation.usageApiUnavailableTitle")}</AlertTitle>
							<AlertDescription>{t("reconciliation.usageApiUnavailable")}</AlertDescription>
						</Alert>
					)}

					{capabilities?.usage_api_available && (
						<div className="border-border rounded-sm border p-4" data-testid="reconciliation-run-form">
							<div className="mb-3">
								<p className="text-sm font-medium">{t("reconciliation.runTitle")}</p>
								<p className="text-muted-foreground text-xs">{t("reconciliation.runDesc")}</p>
							</div>
							<RunReconciliationForm providers={configuredProviders} />
						</div>
					)}

					{capabilities && (
						<div className="border-border space-y-3 rounded-sm border p-4" data-testid="reconciliation-usage-clients-card">
							<div>
								<p className="text-sm font-medium">{t("reconciliation.clientsTitle")}</p>
								<p className="text-muted-foreground text-xs">{t("reconciliation.clientsDesc")}</p>
							</div>
							{clients.length > 0 && (
								<div className="flex flex-wrap gap-2" data-testid="reconciliation-usage-clients">
									{clients.map((client) => (
										<div
											key={client.provider}
											className="border-border flex items-center gap-2 rounded-sm border px-2 py-1 text-xs"
											data-testid={`reconciliation-client-${client.provider}`}
										>
											<span className="font-mono">{client.provider}</span>
											<Badge variant={clientStatusVariant(client.status)} data-testid={`reconciliation-client-${client.provider}-status`}>
												{t(`reconciliation.clientStatus_${client.status}`)}
											</Badge>
											{client.credential_source && (
												<span className="text-muted-foreground" data-testid={`reconciliation-client-${client.provider}-source`}>
													{t("reconciliation.credentialSourceLabel")}: {t(`reconciliation.credentialSource_${client.credential_source}`)}
												</span>
											)}
											{client.custom_base_url && (
												<span className="text-muted-foreground" data-testid={`reconciliation-client-${client.provider}-custom-base`}>
													{t("reconciliation.customBaseURL")}
												</span>
											)}
										</div>
									))}
								</div>
							)}
							<p className="text-muted-foreground text-xs" data-testid="reconciliation-config-boundary-note">
								{t("reconciliation.configBoundaryNote")}
							</p>
							{schedule && (
								<div className="bg-muted/30 space-y-1 rounded-sm p-3 text-xs" data-testid="reconciliation-schedule-status">
									<div className="flex flex-wrap items-center gap-2">
										<span className="text-sm font-medium">{t("reconciliation.scheduleTitle")}</span>
										<Badge variant={schedule.enabled ? "success" : "secondary"} data-testid="reconciliation-schedule-badge">
											{schedule.enabled ? t("reconciliation.scheduleEnabled") : t("reconciliation.scheduleDisabled")}
										</Badge>
									</div>
									<p className="text-muted-foreground">{t("reconciliation.scheduleDesc")}</p>
									<p className="text-muted-foreground" data-testid="reconciliation-schedule-period">
										{t("reconciliation.schedulePeriod")}:{" "}
										{t(`reconciliation.schedulePeriod_${schedule.period}`, { defaultValue: schedule.period })}
									</p>
									<p className="text-muted-foreground" data-testid="reconciliation-schedule-interval">
										{t("reconciliation.scheduleInterval")}:{" "}
										{t("reconciliation.scheduleIntervalSeconds", { seconds: schedule.interval_seconds })}
									</p>
									{schedule.last_run ? (
										<p className="text-muted-foreground" data-testid="reconciliation-schedule-last-run">
											{t("reconciliation.scheduleLastRun")}:{" "}
											{t("reconciliation.scheduleLastRunSummary", {
												status: schedule.last_run.status,
												succeeded: schedule.last_run.succeeded,
												failed: schedule.last_run.failed,
												skipped: schedule.last_run.skipped,
											})}{" "}
											({formatUtcDateTime(schedule.last_run.completed_at)})
										</p>
									) : (
										<p className="text-muted-foreground" data-testid="reconciliation-schedule-no-run">
											{t("reconciliation.scheduleNoRun")}
										</p>
									)}
								</div>
							)}
						</div>
					)}

					<div>
						<p className="mb-2 text-sm font-medium">{t("reconciliation.createTitle")}</p>
						<p className="text-muted-foreground mb-3 text-xs">{t("reconciliation.createDesc")}</p>
						<Tabs defaultValue={uploadSupported ? "upload" : "manual"}>
							<TabsList>
								{uploadSupported && (
									<TabsTrigger value="upload" data-testid="reconciliation-tab-upload">
										{t("reconciliation.tabUpload")}
									</TabsTrigger>
								)}
								{manualSupported && (
									<TabsTrigger value="manual" data-testid="reconciliation-tab-manual">
										{t("reconciliation.tabManual")}
									</TabsTrigger>
								)}
							</TabsList>
							{uploadSupported && (
								<TabsContent value="upload">
									<ReconciliationUploadForm />
								</TabsContent>
							)}
							{manualSupported && (
								<TabsContent value="manual">
									<ReconciliationManualForm />
								</TabsContent>
							)}
						</Tabs>
					</div>
				</CardContent>
			</Card>

			<Card>
				<CardHeader className="pb-3">
					<CardTitle className="text-base">{t("reconciliation.filtersTitle")}</CardTitle>
					<CardDescription>{t("reconciliation.filterDateHint")}</CardDescription>
				</CardHeader>
				<CardContent>
					<div className="flex flex-wrap items-end gap-3">
						<div className="space-y-1.5">
							<Label htmlFor="reconciliation-filter-provider">{t("reconciliation.filterProvider")}</Label>
							<Input
								id="reconciliation-filter-provider"
								value={filters.provider}
								onChange={(e) => setFilter({ provider: e.target.value || null })}
								className="w-40"
								data-testid="reconciliation-filter-provider"
							/>
						</div>
						<div className="space-y-1.5">
							<Label>{t("reconciliation.filterStatus")}</Label>
							<Select value={filters.status || "all"} onValueChange={(v) => setFilter({ status: v === "all" ? null : v })}>
								<SelectTrigger className="w-36" data-testid="reconciliation-filter-status">
									<SelectValue />
								</SelectTrigger>
								<SelectContent>
									<SelectItem value="all">{t("reconciliation.filterAll")}</SelectItem>
									<SelectItem value="pending">{t("reconciliation.status_pending")}</SelectItem>
									<SelectItem value="matched">{t("reconciliation.status_matched")}</SelectItem>
									<SelectItem value="applied">{t("reconciliation.status_applied")}</SelectItem>
									<SelectItem value="error">{t("reconciliation.status_error")}</SelectItem>
									<SelectItem value="unsupported">{t("reconciliation.status_unsupported")}</SelectItem>
								</SelectContent>
							</Select>
						</div>
						<div className="space-y-1.5">
							<Label>{t("reconciliation.filterSource")}</Label>
							<Select value={filters.source || "all"} onValueChange={(v) => setFilter({ source: v === "all" ? null : v })}>
								<SelectTrigger className="w-40" data-testid="reconciliation-filter-source">
									<SelectValue />
								</SelectTrigger>
								<SelectContent>
									<SelectItem value="all">{t("reconciliation.filterAll")}</SelectItem>
									<SelectItem value="usage_api">{t("reconciliation.source_usage_api")}</SelectItem>
									<SelectItem value="invoice_upload">{t("reconciliation.source_invoice_upload")}</SelectItem>
									<SelectItem value="manual">{t("reconciliation.source_manual")}</SelectItem>
								</SelectContent>
							</Select>
						</div>
						<div className="space-y-1.5">
							<Label htmlFor="reconciliation-filter-period-start">{t("reconciliation.filterPeriodStart")}</Label>
							<Input
								id="reconciliation-filter-period-start"
								type="date"
								value={filters.period_start}
								onChange={(e) => setFilter({ period_start: e.target.value || null })}
								className="w-40"
								data-testid="reconciliation-filter-period-start"
							/>
						</div>
						<div className="space-y-1.5">
							<Label htmlFor="reconciliation-filter-period-end">{t("reconciliation.filterPeriodEnd")}</Label>
							<Input
								id="reconciliation-filter-period-end"
								type="date"
								value={filters.period_end}
								onChange={(e) => setFilter({ period_end: e.target.value || null })}
								className="w-40"
								data-testid="reconciliation-filter-period-end"
							/>
						</div>
						{hasFilters && (
							<Button variant="ghost" size="sm" onClick={clearFilters} data-testid="reconciliation-filter-clear">
								{t("clearFilters")}
							</Button>
						)}
					</div>
				</CardContent>
			</Card>

			{isError ? (
				<Card>
					<CardContent className="py-6">
						<Alert variant="destructive" data-testid="reconciliation-list-error">
							<AlertTriangle className="h-4 w-4" />
							<AlertTitle>{t("loadFailed")}</AlertTitle>
							<AlertDescription title={getErrorMessage(error)}>{localizeReconciliationError(getErrorMessage(error), t)}</AlertDescription>
						</Alert>
					</CardContent>
				</Card>
			) : (
				<Card>
					<CardContent className="space-y-4">
						{isLoading ? (
							<div className="flex min-h-[20vh] items-center justify-center" data-testid="reconciliation-list-loading">
								<Loader2 className="text-muted-foreground h-6 w-6 animate-spin" />
							</div>
						) : rows.length === 0 ? (
							<p className="text-muted-foreground py-8 text-center text-sm" data-testid="reconciliation-empty">
								{t("reconciliation.empty")}
							</p>
						) : (
							<Table data-testid="reconciliation-list">
								<TableHeader>
									<TableRow>
										<TableHead>{t("reconciliation.col_provider")}</TableHead>
										<TableHead>{t("reconciliation.col_period")}</TableHead>
										<TableHead>{t("reconciliation.col_source")}</TableHead>
										<TableHead>{t("reconciliation.col_status")}</TableHead>
										<TableHead>{t("reconciliation.col_gateway")}</TableHead>
										<TableHead>{t("reconciliation.col_providerCost")}</TableHead>
										<TableHead>{t("reconciliation.col_delta")}</TableHead>
										<TableHead>{t("reconciliation.col_created")}</TableHead>
										<TableHead className="text-right">{t("col_actions")}</TableHead>
									</TableRow>
								</TableHeader>
								<TableBody>
									{rows.map((row) => (
										<TableRow key={row.id} data-testid={`reconciliation-row-${row.id}`}>
											<TableCell className="font-mono text-xs">{row.provider}</TableCell>
											<TableCell className="text-xs">
												{formatUtcDateTime(row.period_start)} – {formatUtcDateTime(row.period_end)}
											</TableCell>
											<TableCell>
												<Badge variant={sourceVariant(row.source)}>{t(`reconciliation.source_${row.source}`)}</Badge>
											</TableCell>
											<TableCell>
												<Badge variant={statusVariant(row.status)}>{t(`reconciliation.status_${row.status}`)}</Badge>
											</TableCell>
											<TableCell className="font-mono text-xs">{formatReconciliationAmount(row.gateway_cost, currency)}</TableCell>
											<TableCell className="font-mono text-xs">{formatReconciliationAmount(row.provider_cost, currency)}</TableCell>
											<TableCell className="font-mono text-xs" data-testid={`reconciliation-row-${row.id}-delta`}>
												{formatReconciliationAmount(row.delta, currency)}
											</TableCell>
											<TableCell className="text-xs">{formatUtcDateTime(row.created_at)}</TableCell>
											<TableCell className="text-right">
												<Button asChild variant="outline" size="sm">
													<Link
														to="/workspace/reports/reconciliation/$reconciliationId"
														params={{ reconciliationId: row.id }}
														data-testid={`reconciliation-open-${row.id}`}
													>
														{t("reconciliation.view")}
													</Link>
												</Button>
											</TableCell>
										</TableRow>
									))}
								</TableBody>
							</Table>
						)}

						{total > PAGE_SIZE && (
							<Pagination
								offset={filters.offset}
								limit={PAGE_SIZE}
								totalCount={total}
								onOffsetChange={(next) => setFilter({ offset: next > 0 ? next : null })}
								showItemsInfo
								dataTestIdPrefix="reconciliation-pagination"
							/>
						)}
					</CardContent>
				</Card>
			)}
		</div>
	);
}

function RunReconciliationForm({ providers }: { providers: string[] }) {
	const { t } = useTranslation("reports");
	const [runReconciliation, { isLoading }] = useRunReconciliationMutation();
	const [selectedProvider, setSelectedProvider] = useState<string | null>(null);
	const [period, setPeriod] = useState("");
	const [result, setResult] = useState<ReconciliationRunResponse | null>(null);
	const [submitError, setSubmitError] = useState<string | null>(null);

	const provider = selectedProvider ?? providers[0] ?? "";

	const onSubmit = async (e: React.FormEvent<HTMLFormElement>) => {
		e.preventDefault();
		setSubmitError(null);
		setResult(null);
		if (!provider) {
			setSubmitError(t("reconciliation.errors.providerRequired"));
			return;
		}
		try {
			const res = await runReconciliation({ provider, period: period.trim() || undefined }).unwrap();
			setResult(res);
		} catch (err) {
			setSubmitError(getErrorMessage(err));
		}
	};

	return (
		<form onSubmit={onSubmit} className="space-y-3" data-testid="reconciliation-run-form-inner" noValidate>
			<div className="flex flex-wrap items-end gap-3">
				<div className="space-y-1.5">
					<Label>{t("reconciliation.runProvider")}</Label>
					<Select value={provider} onValueChange={setSelectedProvider}>
						<SelectTrigger className="w-40" data-testid="reconciliation-run-provider">
							<SelectValue />
						</SelectTrigger>
						<SelectContent>
							{providers.map((p) => (
								<SelectItem key={p} value={p}>
									{p}
								</SelectItem>
							))}
						</SelectContent>
					</Select>
				</div>
				<div className="space-y-1.5">
					<Label htmlFor="reconciliation-run-period">{t("reconciliation.runPeriod")}</Label>
					<Input
						id="reconciliation-run-period"
						placeholder="YYYY-MM"
						value={period}
						onChange={(e) => setPeriod(e.target.value)}
						className="w-40"
						data-testid="reconciliation-run-period"
					/>
				</div>
				<Button type="submit" isLoading={isLoading} data-testid="reconciliation-run-submit">
					<Plus className="mr-1.5 h-4 w-4" />
					{t("reconciliation.runSubmit")}
				</Button>
			</div>

			{submitError && (
				<Alert variant="destructive" data-testid="reconciliation-run-error">
					<AlertTriangle className="h-4 w-4" />
					<AlertTitle>{t("loadFailed")}</AlertTitle>
					<AlertDescription title={submitError}>{localizeReconciliationError(submitError, t)}</AlertDescription>
				</Alert>
			)}

			{result && (
				<Alert variant={result.status === "error" ? "destructive" : "default"} data-testid="reconciliation-run-result">
					<AlertTitle>{result.status === "error" ? t("reconciliation.runFailed") : t("reconciliation.runSuccess")}</AlertTitle>
					<AlertDescription className="space-y-2">
						<p>
							{t("reconciliation.runResultStatus", {
								status: t(`reconciliation.status_${result.reconciliation?.status ?? result.status}`),
							})}
						</p>
						{result.status === "error" && result.message && (
							<p data-testid="reconciliation-run-error-message">{localizeReconciliationError(result.message, t)}</p>
						)}
						{result.status === "error" && result.error_summary && (
							<p className="font-mono text-xs" title={result.error_summary} data-testid="reconciliation-run-error-detail">
								{result.error_summary}
							</p>
						)}
						{result.status !== "error" && result.message && !result.usage_api_configured && (
							<p className="text-muted-foreground text-xs" data-testid="reconciliation-run-hint">
								{localizeReconciliationError(result.message, t)}
							</p>
						)}
						{result.id && (
							<Button asChild variant="outline" size="sm">
								<Link
									to="/workspace/reports/reconciliation/$reconciliationId"
									params={{ reconciliationId: result.id }}
									data-testid="reconciliation-run-open"
								>
									{t("reconciliation.openDetail")}
								</Link>
							</Button>
						)}
					</AlertDescription>
				</Alert>
			)}
		</form>
	);
}