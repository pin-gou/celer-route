import {
	AlertDialog,
	AlertDialogAction,
	AlertDialogCancel,
	AlertDialogContent,
	AlertDialogDescription,
	AlertDialogFooter,
	AlertDialogHeader,
	AlertDialogTitle,
} from "@/components/ui/alertDialog";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Pagination } from "@/components/ui/pagination";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import {
	getErrorMessage,
	useDeleteAlertRuleMutation,
	useGetAlertRuleQuery,
	useGetBudgetsQuery,
	useGetBudgetProjectionQuery,
	useGetWebhookEndpointsQuery,
	useListAlertEventsQuery,
	useTestAlertRuleMutation,
	useUpdateAlertRuleMutation,
} from "@/lib/store";
import {
	type AlertDeliveryStatus,
	type AlertEvent,
	type AlertRuleUpsertRequest,
	type AlertTestRuleResponse,
	normalizeAlertRuleDetailResponse,
} from "@/lib/store/apis/alertingApi";
import { Link, useNavigate, useParams } from "@tanstack/react-router";
import { AlertTriangle, ArrowLeft, BellRing, ExternalLink, Loader2, Pencil, Send, Trash2, TrendingUp } from "lucide-react";
import { useMemo, useState } from "react";
import { useTranslation } from "react-i18next";
import { toast } from "sonner";
import {
	DELIVERY_STATUS_OPTIONS,
	deliveryResultLabel,
	deliveryResultVariant,
	deliveryStatusVariant,
	eventLabel,
	findBudgetForRule,
	formatDuration,
	formatMetricValue,
	isSnapshotStale,
	localizeProjectionReason,
	localizeTestWarning,
	localizedEventMessage,
	recoveryState,
	recoveryVariant,
	scopeDisplayName,
	severityLabel,
	severityVariant,
	testResultStatusLabel,
	toAlertRuleUpsert,
} from "../../views/alertFormat";
import { type AlertTranslate, localizeAlertError } from "../../views/alertMessages";
import { AlertRuleSheet } from "../../views/alertRuleSheet";

const PAGE_SIZE = 25;

export default function AlertRuleDetailView() {
	const { ruleId } = useParams({ from: "/workspace/alerting/$ruleId" });
	const navigate = useNavigate();
	const { t } = useTranslation("alerting");
	const [offset, setOffset] = useState(0);
	const [statusFilter, setStatusFilter] = useState<"all" | AlertDeliveryStatus>("all");
	const [sheetOpen, setSheetOpen] = useState(false);
	const [pendingDelete, setPendingDelete] = useState(false);
	const [testResult, setTestResult] = useState<AlertTestRuleResponse | null>(null);

	const { data: rawDetail, isLoading: ruleLoading, error: ruleError } = useGetAlertRuleQuery(ruleId);
	const detail = useMemo(() => normalizeAlertRuleDetailResponse(rawDetail), [rawDetail]);
	const rule = detail?.rule;
	const recentEvents = detail?.recent_events ?? [];

	const {
		data: events,
		isLoading: eventsLoading,
		isError: eventsError,
		error: eventsQueryError,
		refetch: refetchEvents,
	} = useListAlertEventsQuery({
		rule_id: ruleId,
		limit: PAGE_SIZE,
		offset,
		// Backend filters status against delivery_status; recovery state is
		// derived from resolved_at below instead of sent as a bogus filter.
		status: statusFilter === "all" ? undefined : statusFilter,
	});

	const { data: budgetsData } = useGetBudgetsQuery();
	const { data: endpointsData } = useGetWebhookEndpointsQuery({ limit: 100 });
	const linkedBudget = useMemo(() => findBudgetForRule(rule, budgetsData?.budgets), [rule, budgetsData]);

	const {
		data: projection,
		isLoading: projectionLoading,
		isError: projectionError,
		error: projectionQueryError,
		refetch: refetchProjection,
	} = useGetBudgetProjectionQuery(linkedBudget?.id ?? "", {
		skip: !linkedBudget,
	});

	const [updateAlertRule, { isLoading: isUpdating }] = useUpdateAlertRuleMutation();
	const [deleteAlertRule, { isLoading: isDeleting }] = useDeleteAlertRuleMutation();
	const [testAlertRule, { isLoading: isTesting }] = useTestAlertRuleMutation();

	const endpointNames = useMemo(() => {
		const map: Record<string, string> = {};
		for (const endpoint of endpointsData?.endpoints ?? []) {
			map[endpoint.id] = endpoint.name || endpoint.id;
		}
		return map;
	}, [endpointsData]);

	if (ruleLoading) {
		return (
			<div className="flex min-h-[40vh] items-center justify-center" data-testid="alerting-detail-loading">
				<Loader2 className="text-muted-foreground h-6 w-6 animate-spin" />
			</div>
		);
	}

	if (ruleError || !rule) {
		const rawError = getErrorMessage(ruleError);
		const notFound = !ruleError || /not found|404/i.test(rawError);
		return (
			<div className="mx-auto max-w-3xl space-y-4 p-8" data-testid="alerting-detail-error">
				<h1 className="text-foreground text-xl font-semibold">{notFound ? t("ruleNotFound") : t("loadFailed")}</h1>
				<p className="text-muted-foreground text-sm" title={rawError}>
					{rawError ? localizeAlertError(rawError, t) : t("loadFailed")}
				</p>
				<Button asChild variant="outline">
					<Link to="/workspace/alerting">
						<ArrowLeft className="mr-2 h-4 w-4" /> {t("backToList")}
					</Link>
				</Button>
			</div>
		);
	}

	const eventsList = events?.events ?? (!eventsError && !eventsLoading ? recentEvents : []);
	const totalEvents = events?.total ?? eventsList.length;

	const onSubmitEdit = async (body: AlertRuleUpsertRequest) => {
		try {
			await updateAlertRule({ id: rule.id, body }).unwrap();
			toast.success(t("ruleUpdated"));
			setSheetOpen(false);
		} catch (e) {
			toast.error(localizeAlertError(getErrorMessage(e), t));
			throw e;
		}
	};

	const onToggleStatus = async () => {
		const nextStatus = rule.status === "enabled" ? "disabled" : "enabled";
		try {
			await updateAlertRule({ id: rule.id, body: { ...toAlertRuleUpsert(rule), status: nextStatus } }).unwrap();
			toast.success(nextStatus === "enabled" ? t("ruleEnabled") : t("ruleDisabled"));
		} catch (e) {
			toast.error(localizeAlertError(getErrorMessage(e), t));
		}
	};

	const onDelete = async () => {
		try {
			await deleteAlertRule(rule.id).unwrap();
			toast.success(t("ruleDeleted"));
			setPendingDelete(false);
			void navigate({ to: "/workspace/alerting" });
		} catch (e) {
			toast.error(localizeAlertError(getErrorMessage(e), t));
		}
	};

	const onTest = async () => {
		try {
			const response = await testAlertRule(rule.id).unwrap();
			setTestResult(response);
			const channels = response.channels ?? [];
			const totalChannels = response.summary?.total ?? channels.length;
			const delivered = response.summary?.delivered ?? channels.filter((c) => c.status === "delivered").length;
			if (totalChannels === 0) {
				toast.error(t("testResult_noChannels"));
			} else if (delivered === totalChannels) {
				toast.success(t("testResult_allDelivered", { total: totalChannels }));
			} else {
				toast.error(t("testResult_partial", { failed: totalChannels - delivered, total: totalChannels }));
			}
		} catch (e) {
			toast.error(localizeAlertError(getErrorMessage(e), t));
		}
	};

	return (
		<div className="mx-auto max-w-5xl space-y-6 p-6" data-testid="alerting-detail">
			<header className="flex flex-wrap items-start justify-between gap-3">
				<div>
					<Button asChild variant="ghost" size="sm" className="mb-2">
						<Link to="/workspace/alerting">
							<ArrowLeft className="mr-1 h-3 w-3" /> {t("backToList")}
						</Link>
					</Button>
					<h1 className="text-foreground flex items-center gap-2 text-2xl font-semibold">
						<BellRing className="h-6 w-6" /> {rule.name}
					</h1>
					<p className="text-muted-foreground mt-1 font-mono text-xs">{rule.id}</p>
				</div>
				<div className="flex flex-wrap items-center gap-2">
					<Badge variant="outline">{t(`scope_${rule.scope_type}`)}</Badge>
					<Badge variant={severityVariant(rule.severity)} data-testid="alerting-detail-severity">
						{severityLabel(rule.severity, t)}
					</Badge>
					<Badge variant={rule.status === "enabled" ? "default" : "secondary"}>{t(`status_${rule.status}`)}</Badge>
					<Button
						variant="outline"
						size="sm"
						onClick={() => void onToggleStatus()}
						isLoading={isUpdating}
						data-testid="alerting-detail-toggle"
					>
						{rule.status === "enabled" ? t("quickToggle_disable") : t("quickToggle_enable")}
					</Button>
					<Button variant="outline" size="sm" onClick={() => setSheetOpen(true)} data-testid="alerting-detail-edit">
						<Pencil className="mr-1 h-3 w-3" /> {t("action_edit")}
					</Button>
					<Button variant="outline" size="sm" onClick={onTest} isLoading={isTesting} data-testid="alerting-detail-test">
						<Send className="mr-1 h-3 w-3" /> {t("action_test")}
					</Button>
					<Button
						variant="outline"
						size="sm"
						onClick={() => setPendingDelete(true)}
						className="text-destructive hover:text-destructive"
						data-testid="alerting-detail-delete"
					>
						<Trash2 className="mr-1 h-3 w-3" /> {t("action_delete")}
					</Button>
				</div>
			</header>

			{testResult && (
				<Card data-testid="alerting-detail-test-results">
					<CardHeader className="pb-2">
						<CardTitle className="text-base">{t("testResult_title")}</CardTitle>
					</CardHeader>
					<CardContent className="space-y-1.5">
						{(testResult.channels ?? []).length === 0 ? (
							<p className="text-muted-foreground text-xs">{t("testResult_noChannels")}</p>
						) : (
							testResult.channels.map((channel, index) => (
								<div
									key={`${channel.webhook_id ?? index}-${index}`}
									className="flex flex-wrap items-center gap-2 text-xs"
									data-testid={`alerting-detail-test-result-${index}`}
								>
									<span className="font-medium">{endpointNames[channel.webhook_id ?? ""] ?? channel.webhook_id ?? "—"}</span>
									<Badge variant={channel.status === "delivered" ? "default" : channel.status === "failed" ? "destructive" : "outline"}>
										{testResultStatusLabel(channel.status, t)}
									</Badge>
									{channel.status_code !== undefined && <span className="text-muted-foreground">HTTP {channel.status_code}</span>}
									{channel.status === "failed" && channel.error && (
										<span className="text-destructive break-words" title={channel.error}>
											{channel.error}
										</span>
									)}
								</div>
							))
						)}
						{localizeTestWarning(testResult.warning, testResult, t) && (
							<p
								className="text-xs text-amber-600 dark:text-amber-400"
								title={testResult.warning}
								data-testid="alerting-detail-test-warning"
							>
								{localizeTestWarning(testResult.warning, testResult, t)}
							</p>
						)}
					</CardContent>
				</Card>
			)}

			<div className="grid grid-cols-1 gap-4 md:grid-cols-3">
				<Card>
					<CardHeader>
						<CardTitle className="text-base">{t("detail_metric")}</CardTitle>
					</CardHeader>
					<CardContent className="space-y-2 text-sm">
						<div>{t(`metric_${rule.metric}`)}</div>
						<div className="text-muted-foreground text-xs">
							{t(`comparison_${rule.comparison}`)} {formatMetricValue(rule.metric, rule.threshold)}
						</div>
					</CardContent>
				</Card>
				<Card>
					<CardHeader>
						<CardTitle className="text-base">{t("detail_cooldown")}</CardTitle>
					</CardHeader>
					<CardContent className="text-sm">
						<div>{t("cooldownMinutes", { count: rule.cooldown_minutes })}</div>
					</CardContent>
				</Card>
				<Card>
					<CardHeader>
						<CardTitle className="text-base">{t("detail_channels")}</CardTitle>
					</CardHeader>
					<CardContent className="space-y-1 text-sm">
						<div className="text-muted-foreground text-xs" data-testid="alerting-detail-scope">
							{scopeDisplayName(rule.scope_type, rule.scope_id, rule.scope_name, t)}
						</div>
						{rule.channels.length === 0 ? (
							<p className="text-muted-foreground text-xs">{t("noChannels")}</p>
						) : (
							rule.channels.map((c, i) => (
								<div key={`${c.webhook_id ?? i}-${i}`} className="text-xs">
									{endpointNames[c.webhook_id] ?? c.webhook_id ?? t("channelUnknown")}
								</div>
							))
						)}
					</CardContent>
				</Card>
			</div>

			{linkedBudget ? (
				<Card data-testid="alerting-detail-budget-projection">
					<CardHeader>
						<div className="flex flex-wrap items-start justify-between gap-2">
							<div>
								<CardTitle className="flex items-center gap-2 text-base">
									<TrendingUp className="h-4 w-4" />
									{t("budgetProjection.title")}
								</CardTitle>
								<CardDescription>{t("budgetProjection.subtitle")}</CardDescription>
							</div>
							<Button asChild variant="outline" size="sm">
								<Link to="/workspace/reports/budget-forecast" search={{ budget_id: linkedBudget.id }}>
									{t("budgetProjection.viewForecast")}
									<ExternalLink className="ml-1 h-3 w-3" />
								</Link>
							</Button>
						</div>
					</CardHeader>
					<CardContent>
						{projectionLoading ? (
							<p className="text-muted-foreground text-sm">
								<Loader2 className="mr-1 inline h-3 w-3 animate-spin" />
								{t("loading")}
							</p>
						) : projectionError ? (
							<div className="space-y-2" data-testid="alerting-detail-projection-error">
								<p className="text-destructive text-sm" title={getErrorMessage(projectionQueryError)}>
									{t("budgetProjection.loadFailed")}
								</p>
								<Button variant="outline" size="sm" onClick={() => refetchProjection?.()} data-testid="alerting-detail-projection-retry">
									{t("retry")}
								</Button>
							</div>
						) : projection ? (
							<div className="space-y-3">
								<div className="grid grid-cols-1 gap-4 sm:grid-cols-3">
									<div>
										<p className="text-muted-foreground text-xs">{t("budgetProjection.used")}</p>
										<p className="text-xl font-semibold">${projection.used_amount.toFixed(2)}</p>
										<p className="text-muted-foreground text-xs">
											{t("budgetProjection.max")} ${projection.max_amount.toFixed(2)}
										</p>
									</div>
									<div>
										<p className="text-muted-foreground text-xs">{t("budgetProjection.usagePercent")}</p>
										<p className="text-xl font-semibold">{projection.usage_percent.toFixed(1)}%</p>
										<div className="bg-muted mt-1 h-2 w-full overflow-hidden rounded">
											<div className="bg-primary h-full" style={{ width: `${Math.min(projection.usage_percent, 100)}%` }} />
										</div>
									</div>
									<div>
										<p className="text-muted-foreground text-xs">{t("budgetProjection.riskLevel")}</p>
										<Badge
											variant={
												projection.risk_level === "high" ? "destructive" : projection.risk_level === "medium" ? "default" : "secondary"
											}
											className="mt-1"
										>
											{projection.risk_level === "high" && <AlertTriangle className="mr-1 h-3 w-3" />}
											{t(`budgetProjection.risk_${projection.risk_level}`, { defaultValue: projection.risk_level })}
										</Badge>
										<p className="text-muted-foreground mt-1 text-xs">
											{projection.has_projection && projection.projection?.window_ends_at
												? t("budgetProjection.exhaustion", {
														when: new Date(projection.projection.window_ends_at).toLocaleString(),
													})
												: localizeProjectionReason(projection.reason_code, projection.reason, t)}
										</p>
									</div>
								</div>
								<div className="text-muted-foreground flex flex-wrap items-center gap-3 text-xs">
									{projection.sampled_at && (
										<span data-testid="alerting-detail-projection-sampled">
											{t("budgetProjection.lastSampled", { when: new Date(projection.sampled_at).toLocaleString() })}
										</span>
									)}
									{projection.sample_count !== undefined && (
										<span data-testid="alerting-detail-projection-samples">
											{t("budgetProjection.sampleCount", { count: projection.sample_count })}
										</span>
									)}
									{isSnapshotStale(projection.sampled_at) && (
										<span className="text-amber-600 dark:text-amber-400" data-testid="alerting-detail-projection-stale">
											{t("budgetProjection.stale")}
										</span>
									)}
								</div>
							</div>
						) : (
							<p className="text-muted-foreground text-sm">{t("budgetProjection.unavailable")}</p>
						)}
					</CardContent>
				</Card>
			) : (
				<Card data-testid="alerting-detail-no-budget-link">
					<CardContent className="py-4">
						<p className="text-muted-foreground text-sm">{t("budgetProjection.noLinkedBudget")}</p>
					</CardContent>
				</Card>
			)}

			<section className="flex flex-col gap-3" data-testid="alert-rule-detail-events">
				<header className="flex items-center justify-between">
					<div>
						<h2 className="text-lg font-semibold">{t("detail_events")}</h2>
						<p className="text-muted-foreground text-xs">{t("timezoneNote")}</p>
					</div>
					<Select
						value={statusFilter}
						onValueChange={(v) => {
							setStatusFilter(v as typeof statusFilter);
							setOffset(0);
						}}
					>
						<SelectTrigger className="w-56" data-testid="alerting-events-status">
							<SelectValue />
						</SelectTrigger>
						<SelectContent>
							<SelectItem value="all">{t("statusAll")}</SelectItem>
							{DELIVERY_STATUS_OPTIONS.map((status) => (
								<SelectItem key={status} value={status}>
									{t(`delivery_${status}`)}
								</SelectItem>
							))}
						</SelectContent>
					</Select>
				</header>

				<div className="border-border bg-card rounded-sm border">
					<Table>
						<TableHeader>
							<TableRow>
								<TableHead>{t("col_triggered")}</TableHead>
								<TableHead>{t("col_event")}</TableHead>
								<TableHead>{t("col_metric_value")}</TableHead>
								<TableHead>{t("col_threshold")}</TableHead>
								<TableHead>{t("col_delivery_status")}</TableHead>
								<TableHead>{t("col_delivery_results")}</TableHead>
								<TableHead>{t("col_recovery")}</TableHead>
								<TableHead>{t("col_resolved")}</TableHead>
								<TableHead>{t("col_message")}</TableHead>
							</TableRow>
						</TableHeader>
						<TableBody>
							{eventsLoading ? (
								<TableRow>
									<TableCell colSpan={9} className="text-muted-foreground py-8 text-center text-sm">
										<Loader2 className="mr-2 inline h-4 w-4 animate-spin" /> {t("loading")}
									</TableCell>
								</TableRow>
							) : eventsError ? (
								<TableRow>
									<TableCell
										colSpan={9}
										className="text-destructive py-8 text-center text-sm"
										title={getErrorMessage(eventsQueryError)}
										data-testid="alerting-events-error"
									>
										<div className="space-y-2">
											<div>{t("eventsLoadFailed")}</div>
											<Button variant="outline" size="sm" onClick={() => refetchEvents?.()} data-testid="alerting-events-retry">
												{t("retry")}
											</Button>
										</div>
									</TableCell>
								</TableRow>
							) : eventsList.length === 0 ? (
								<TableRow>
									<TableCell colSpan={9} className="text-muted-foreground py-8 text-center text-sm" data-testid="alerting-events-empty">
										{t("noEvents")}
									</TableCell>
								</TableRow>
							) : (
								eventsList.map((ev) => {
									const state = recoveryState(ev);
									const metric = ev.metric || rule.metric;
									return (
										<TableRow key={ev.id} data-testid={`alerting-event-${ev.id}`}>
											<TableCell className="text-xs">
												<Link
													to="/workspace/alerting/events/$eventId"
													params={{ eventId: ev.id }}
													search={{ rule_id: "" }}
													className="hover:underline"
												>
													{new Date(ev.triggered_at).toLocaleString()}
												</Link>
											</TableCell>
											<TableCell className="text-xs">{eventLabel(ev.event, t)}</TableCell>
											<TableCell className="text-xs">{formatMetricValue(metric, ev.metric_value)}</TableCell>
											<TableCell className="text-xs">{formatMetricValue(metric, ev.threshold)}</TableCell>
											<TableCell>
												<Badge variant={deliveryStatusVariant(ev.delivery_status)}>{t(`delivery_${ev.delivery_status}`)}</Badge>
											</TableCell>
											<TableCell className="text-xs">
												<EventDeliveryDetails event={ev} endpointNames={endpointNames} t={t} />
											</TableCell>
											<TableCell>
												<Badge variant={recoveryVariant(ev)}>{t(`status_${state}`)}</Badge>
											</TableCell>
											<TableCell className="text-muted-foreground text-xs">
												{ev.resolved_at ? new Date(ev.resolved_at).toLocaleString() : "—"}
											</TableCell>
											<TableCell className="max-w-[260px] text-xs break-words">
												<div data-testid={`alerting-event-message-${ev.id}`} title={ev.message}>
													{localizedEventMessage({ ...ev, metric }, t)}
												</div>
												{ev.resolved_at && (
													<span className="text-muted-foreground block">{formatDuration(ev.triggered_at, ev.resolved_at, t)}</span>
												)}
											</TableCell>
										</TableRow>
									);
								})
							)}
						</TableBody>
					</Table>
				</div>
				{eventsList.length > 0 && (
					<Pagination offset={offset} limit={PAGE_SIZE} totalCount={totalEvents} onOffsetChange={(next) => setOffset(next)} showItemsInfo />
				)}
				<Button asChild variant="link" size="sm" className="w-fit px-0" data-testid="alerting-detail-view-all-events">
					<Link to="/workspace/alerting/events" search={{ rule_id: rule.id }}>
						{t("eventDetail_viewRuleEvents")} →
					</Link>
				</Button>
			</section>

			<AlertRuleSheet open={sheetOpen} onOpenChange={setSheetOpen} rule={rule} onSubmit={onSubmitEdit} isSubmitting={isUpdating} />

			<AlertDialog open={pendingDelete} onOpenChange={setPendingDelete}>
				<AlertDialogContent>
					<AlertDialogHeader>
						<AlertDialogTitle>{t("deleteConfirmTitle")}</AlertDialogTitle>
						<AlertDialogDescription>{t("deleteConfirmDesc", { name: rule.name })}</AlertDialogDescription>
					</AlertDialogHeader>
					<AlertDialogFooter>
						<AlertDialogCancel>{t("cancel")}</AlertDialogCancel>
						<AlertDialogAction onClick={() => void onDelete()} disabled={isDeleting} data-testid="alerting-detail-delete-confirm">
							{t("confirmDelete")}
						</AlertDialogAction>
					</AlertDialogFooter>
				</AlertDialogContent>
			</AlertDialog>
		</div>
	);
}

function EventDeliveryDetails({
	event,
	endpointNames,
	t,
}: {
	event: AlertEvent;
	endpointNames: Record<string, string>;
	t: AlertTranslate;
}) {
	const results = event.delivery_results ?? [];
	if (results.length === 0) {
		if ((event.channels ?? []).length === 0) return <span className="text-muted-foreground">—</span>;
		return (
			<div className="space-y-1" data-testid={`alerting-event-delivery-${event.id}`}>
				{(event.channels ?? []).map((channel, index) => (
					<div key={`${channel.webhook_id ?? index}-${index}`} className="text-muted-foreground">
						{channel.name || endpointNames[channel.webhook_id ?? ""] || channel.webhook_id} · {t(`delivery_${event.delivery_status}`)}
					</div>
				))}
			</div>
		);
	}
	return (
		<div className="space-y-1" data-testid={`alerting-event-delivery-${event.id}`}>
			{results.map((result, index) => (
				<div key={`${result.webhook_id ?? index}-${index}`} className="flex flex-col gap-0.5">
					<div className="flex flex-wrap items-center gap-1">
						<span>{result.endpoint_name || endpointNames[result.webhook_id] || result.webhook_id}</span>
						<Badge variant={deliveryResultVariant(result.status)} className="px-1.5 py-0">
							{deliveryResultLabel(result.status, t)}
						</Badge>
						{result.attempts > 1 && <span className="text-muted-foreground">×{result.attempts}</span>}
						{result.status_code !== undefined && result.status_code > 0 && (
							<span className="text-muted-foreground">HTTP {result.status_code}</span>
						)}
					</div>
					{result.error && <span className="text-destructive break-words">{result.error}</span>}
				</div>
			))}
		</div>
	);
}