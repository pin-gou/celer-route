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
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from "@/components/ui/dropdownMenu";
import { Input } from "@/components/ui/input";
import { Pagination } from "@/components/ui/pagination";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Switch } from "@/components/ui/switch";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { useDebouncedValue } from "@/hooks/useDebounce";
import { parseAsSafeString } from "@/lib/queryParamsParser";
import {
	getErrorMessage,
	useCreateAlertRuleMutation,
	useDeleteAlertRuleMutation,
	useGetWebhookEndpointsQuery,
	useListAlertRulesQuery,
	useTestAlertRuleMutation,
	useUpdateAlertRuleMutation,
} from "@/lib/store";
import type { AlertRule, AlertRuleStatus, AlertRuleUpsertRequest, AlertTestRuleResponse } from "@/lib/store/apis/alertingApi";
import { Link } from "@tanstack/react-router";
import { parseAsInteger, useQueryStates } from "nuqs";
import { BellRing, Clock, Loader2, MoreHorizontal, Pencil, Plus, RefreshCw, Send, Search, Trash2, X } from "lucide-react";
import { useMemo, useState } from "react";
import { useTranslation } from "react-i18next";
import { toast } from "sonner";
import {
	deliveryResultLabel,
	deliveryResultVariant,
	deliveryStatusVariant,
	isCooldownActive,
	localizeTestWarning,
	ruleStatusVariant,
	severityLabel,
	severityVariant,
	testResultStatusLabel,
	thresholdWithUnit,
	toAlertRuleUpsert,
} from "./alertFormat";
import { localizeAlertError } from "./alertMessages";
import { AlertRuleSheet } from "./alertRuleSheet";
import { AlertingTabs } from "./alertingTabs";

const PAGE_SIZE = 25;
const STATUS_OPTIONS: AlertRuleStatus[] = ["enabled", "disabled"];
const SCOPE_OPTIONS: AlertRule["scope_type"][] = ["global", "team", "customer", "virtual_key", "user", "model"];

export default function AlertRulesTable() {
	const { t } = useTranslation("alerting");
	const [filters, setFilters] = useQueryStates({
		search: parseAsSafeString.withDefault(""),
		status: parseAsSafeString.withDefault("all"),
		scope_type: parseAsSafeString.withDefault("all"),
		scope_id: parseAsSafeString.withDefault(""),
		offset: parseAsInteger.withDefault(0),
	});
	const [debouncedSearch] = useDebouncedValue(filters.search, 300);
	const statusFilter = (filters.status || "all") as "all" | AlertRuleStatus;
	const scopeFilter = (filters.scope_type || "all") as "all" | AlertRule["scope_type"];
	const offset = filters.offset;
	const [sheetOpen, setSheetOpen] = useState(false);
	const [editingRule, setEditingRule] = useState<AlertRule | null>(null);
	const [pendingDelete, setPendingDelete] = useState<AlertRule | null>(null);
	const [testResult, setTestResult] = useState<{ ruleName: string; response: AlertTestRuleResponse } | null>(null);
	const [togglingRuleId, setTogglingRuleId] = useState<string | null>(null);

	const params = useMemo(
		() => ({
			limit: PAGE_SIZE,
			offset,
			search: debouncedSearch || undefined,
			status: statusFilter === "all" ? undefined : statusFilter,
			scope_type: scopeFilter === "all" ? undefined : scopeFilter,
			scope_id: filters.scope_id || undefined,
		}),
		[offset, debouncedSearch, statusFilter, scopeFilter, filters.scope_id],
	);

	const { data, isLoading, isFetching, error, refetch } = useListAlertRulesQuery(params);
	const { data: endpointsData } = useGetWebhookEndpointsQuery({ limit: 100 });
	const [createAlertRule, { isLoading: isCreating }] = useCreateAlertRuleMutation();
	const [updateAlertRule, { isLoading: isUpdating }] = useUpdateAlertRuleMutation();
	const [deleteAlertRule] = useDeleteAlertRuleMutation();
	const [testAlertRule, { isLoading: isTesting }] = useTestAlertRuleMutation();

	const endpointNames = useMemo(() => {
		const map: Record<string, string> = {};
		for (const endpoint of endpointsData?.endpoints ?? []) {
			map[endpoint.id] = endpoint.name || endpoint.id;
		}
		return map;
	}, [endpointsData]);

	const rules = data?.rules ?? [];
	const total = data?.total ?? 0;

	const clearFilters = () => {
		void setFilters({ search: null, status: null, scope_type: null, scope_id: null, offset: null });
	};
	const hasFilters = !!filters.search || statusFilter !== "all" || scopeFilter !== "all" || !!filters.scope_id;

	const onSubmit = async (body: AlertRuleUpsertRequest) => {
		try {
			if (editingRule) {
				await updateAlertRule({ id: editingRule.id, body }).unwrap();
				toast.success(t("ruleUpdated"));
			} else {
				await createAlertRule(body).unwrap();
				toast.success(t("ruleCreated"));
			}
			setSheetOpen(false);
			setEditingRule(null);
		} catch (e) {
			toast.error(localizeAlertError(getErrorMessage(e), t));
		}
	};

	const onDelete = async (rule: AlertRule) => {
		try {
			await deleteAlertRule(rule.id).unwrap();
			toast.success(t("ruleDeleted"));
			setPendingDelete(null);
		} catch (e) {
			toast.error(localizeAlertError(getErrorMessage(e), t));
		}
	};

	const onToggleStatus = async (rule: AlertRule) => {
		const nextStatus: AlertRuleStatus = rule.status === "enabled" ? "disabled" : "enabled";
		setTogglingRuleId(rule.id);
		try {
			await updateAlertRule({ id: rule.id, body: { ...toAlertRuleUpsert(rule), status: nextStatus } }).unwrap();
			toast.success(nextStatus === "enabled" ? t("ruleEnabled") : t("ruleDisabled"));
		} catch (e) {
			toast.error(localizeAlertError(getErrorMessage(e), t));
		} finally {
			setTogglingRuleId(null);
		}
	};

	const onTest = async (rule: AlertRule) => {
		try {
			const response = await testAlertRule(rule.id).unwrap();
			setTestResult({ ruleName: rule.name, response });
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

	const channelSummary = (rule: AlertRule) => {
		if (!rule.channels?.length) return t("noChannels");
		return rule.channels.map((channel) => endpointNames[channel.webhook_id] ?? channel.webhook_id ?? t("channelUnknown")).join(", ");
	};

	return (
		<div className="flex h-full flex-col gap-4 p-6" data-testid="alerting-page">
			<header className="flex flex-wrap items-end justify-between gap-3">
				<div>
					<h1 className="text-foreground flex items-center gap-2 text-2xl font-semibold">
						<BellRing className="h-6 w-6" />
						{t("title")}
					</h1>
					<p className="text-muted-foreground mt-1 text-sm">{t("subtitle")}</p>
					<div className="mt-3">
						<AlertingTabs active="rules" />
					</div>
				</div>
				<div className="flex items-center gap-2">
					<Button variant="outline" size="sm" onClick={() => refetch()} isLoading={isFetching} data-testid="alerting-refresh">
						<RefreshCw className="mr-1 h-3 w-3" /> {t("refresh")}
					</Button>
					<Button
						size="sm"
						onClick={() => {
							setEditingRule(null);
							setSheetOpen(true);
						}}
						data-testid="alerting-create"
					>
						<Plus className="mr-1 h-3 w-3" /> {t("createRule")}
					</Button>
				</div>
			</header>

			{testResult && (
				<Card data-testid="alerting-test-results">
					<CardHeader className="pb-2">
						<CardTitle className="flex items-center justify-between gap-2 text-sm">
							<span>
								{t("testResult_title")} · {testResult.ruleName}
							</span>
							<Button variant="ghost" size="icon" className="h-6 w-6" onClick={() => setTestResult(null)} aria-label={t("cancel")}>
								<X className="h-3.5 w-3.5" />
							</Button>
						</CardTitle>
					</CardHeader>
					<CardContent className="space-y-1.5">
						{(testResult.response.channels ?? []).length === 0 ? (
							<p className="text-muted-foreground text-xs">{t("testResult_noChannels")}</p>
						) : (
							testResult.response.channels.map((channel, index) => (
								<div
									key={`${channel.webhook_id ?? index}-${index}`}
									className="flex flex-wrap items-center gap-2 text-xs"
									data-testid={`alerting-test-result-${index}`}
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
						{localizeTestWarning(testResult.response.warning, testResult.response, t) && (
							<p
								className="text-xs text-amber-600 dark:text-amber-400"
								title={testResult.response.warning}
								data-testid="alerting-test-warning"
							>
								{localizeTestWarning(testResult.response.warning, testResult.response, t)}
							</p>
						)}
						{testResult.response.event_id && (
							<p className="text-muted-foreground font-mono text-xs">{t("testResult_eventId", { id: testResult.response.event_id })}</p>
						)}
					</CardContent>
				</Card>
			)}

			<div className="flex flex-wrap items-center gap-3">
				<div className="relative max-w-sm flex-1">
					<Search className="text-muted-foreground absolute top-1/2 left-3 h-4 w-4 -translate-y-1/2" />
					<Input
						type="search"
						placeholder={t("searchPlaceholder")}
						value={filters.search}
						onChange={(e) => void setFilters({ search: e.target.value || null, offset: null })}
						className="pl-9"
						data-testid="alerting-search"
					/>
				</div>
				<Select value={statusFilter} onValueChange={(v) => void setFilters({ status: v === "all" ? null : v, offset: null })}>
					<SelectTrigger className="w-40" data-testid="alerting-status-filter">
						<SelectValue placeholder={t("statusFilter")} />
					</SelectTrigger>
					<SelectContent>
						<SelectItem value="all">{t("statusAll")}</SelectItem>
						{STATUS_OPTIONS.map((s) => (
							<SelectItem key={s} value={s}>
								{t(`status_${s}`)}
							</SelectItem>
						))}
					</SelectContent>
				</Select>
				<Select
					value={scopeFilter}
					onValueChange={(v) => void setFilters({ scope_type: v === "all" ? null : v, scope_id: null, offset: null })}
				>
					<SelectTrigger className="w-40" data-testid="alerting-scope-filter">
						<SelectValue placeholder={t("scopeFilter")} />
					</SelectTrigger>
					<SelectContent>
						<SelectItem value="all">{t("scopeAll")}</SelectItem>
						{SCOPE_OPTIONS.map((s) => (
							<SelectItem key={s} value={s}>
								{t(`scope_${s}`)}
							</SelectItem>
						))}
					</SelectContent>
				</Select>
				{filters.scope_id && (
					<Button
						variant="secondary"
						size="sm"
						onClick={() => void setFilters({ scope_id: null, offset: null })}
						data-testid="alerting-clear-scope-id"
					>
						{t("field_scope_id")}: {filters.scope_id.slice(0, 8)}
						<X className="ml-1 h-3 w-3" />
					</Button>
				)}
				{hasFilters && (
					<Button variant="ghost" size="sm" onClick={clearFilters} data-testid="alerting-clear-filters">
						<X className="mr-1 h-3 w-3" /> {t("clearFilters")}
					</Button>
				)}
				<div className="text-muted-foreground ml-auto text-sm" data-testid="alerting-total-count">
					{t("totalCount", { count: total })}
				</div>
			</div>
			<p className="text-muted-foreground text-xs" data-testid="alerting-timezone-note">
				{t("timezoneNote")}
			</p>

			<div className="border-border bg-card rounded-sm border">
				<Table>
					<TableHeader>
						<TableRow>
							<TableHead>{t("col_name")}</TableHead>
							<TableHead>{t("col_scope")}</TableHead>
							<TableHead>{t("col_metric")}</TableHead>
							<TableHead>{t("col_severity")}</TableHead>
							<TableHead>{t("col_threshold")}</TableHead>
							<TableHead>{t("col_status")}</TableHead>
							<TableHead>{t("col_lastTriggered")}</TableHead>
							<TableHead>{t("col_lastDelivery")}</TableHead>
							<TableHead>{t("col_channels")}</TableHead>
							<TableHead className="w-12 text-right">{t("col_actions")}</TableHead>
						</TableRow>
					</TableHeader>
					<TableBody>
						{isLoading ? (
							<TableRow>
								<TableCell colSpan={10} className="text-muted-foreground py-8 text-center text-sm">
									<Loader2 className="mr-2 inline h-4 w-4 animate-spin" /> {t("loading")}
								</TableCell>
							</TableRow>
						) : error ? (
							<TableRow>
								<TableCell
									colSpan={10}
									className="text-destructive py-8 text-center text-sm"
									title={getErrorMessage(error)}
									data-testid="alerting-error"
								>
									<div className="space-y-2">
										<div>{localizeAlertError(getErrorMessage(error), t)}</div>
										<Button variant="outline" size="sm" onClick={() => refetch()} data-testid="alerting-error-retry">
											{t("retry")}
										</Button>
									</div>
								</TableCell>
							</TableRow>
						) : rules.length === 0 ? (
							<TableRow>
								<TableCell colSpan={10} className="text-muted-foreground py-8 text-center text-sm">
									{t("empty")}
								</TableCell>
							</TableRow>
						) : (
							rules.map((rule) => {
								const cooldown = isCooldownActive(rule);
								return (
									<TableRow key={rule.id} data-testid={`alerting-row-${rule.id}`}>
										<TableCell>
											<Link to="/workspace/alerting/$ruleId" params={{ ruleId: rule.id }} className="font-medium hover:underline">
												{rule.name}
											</Link>
										</TableCell>
										<TableCell>
											<Badge variant="outline">{t(`scope_${rule.scope_type}`)}</Badge>
											{rule.scope_type !== "global" && (
												<span className="text-muted-foreground ml-1 text-xs" data-testid={`alerting-row-scope-${rule.id}`}>
													{rule.scope_name || rule.scope_id}
												</span>
											)}
										</TableCell>
										<TableCell className="text-xs">{t(`metric_${rule.metric}`)}</TableCell>
										<TableCell>
											<Badge variant={severityVariant(rule.severity)} data-testid={`alerting-severity-${rule.id}`}>
												{severityLabel(rule.severity, t)}
											</Badge>
										</TableCell>
										<TableCell className="text-xs">
											{t(`comparison_${rule.comparison}`)} {thresholdWithUnit(rule.metric, rule.threshold)}
										</TableCell>
										<TableCell>
											<div className="flex items-center gap-2">
												<Switch
													checked={rule.status === "enabled"}
													disabled={togglingRuleId === rule.id || isUpdating}
													onCheckedChange={() => void onToggleStatus(rule)}
													aria-label={rule.status === "enabled" ? t("quickToggle_disable") : t("quickToggle_enable")}
													data-testid={`alerting-toggle-${rule.id}`}
												/>
												<Badge variant={ruleStatusVariant(rule.status)}>{t(`status_${rule.status}`)}</Badge>
												{rule.last_event_id && (
													<Badge variant="outline" data-testid={`alerting-hit-${rule.id}`}>
														{t("hitBefore")}
													</Badge>
												)}
											</div>
										</TableCell>
										<TableCell className="text-xs">
											{rule.last_triggered_at ? (
												<div className="flex flex-col gap-1">
													<span data-testid={`alerting-last-triggered-${rule.id}`}>
														{new Date(rule.last_triggered_at).toLocaleString()}
													</span>
													{cooldown && rule.cooldown_until && (
														<Badge variant="secondary" className="w-fit" data-testid={`alerting-cooldown-${rule.id}`}>
															<Clock className="mr-1 h-3 w-3" />
															{t("cooldownActive")}
														</Badge>
													)}
												</div>
											) : (
												<span className="text-muted-foreground" data-testid={`alerting-last-triggered-${rule.id}`}>
													{t("neverTriggered")}
												</span>
											)}
										</TableCell>
										<TableCell className="text-xs">
											{rule.last_event_delivery_status ? (
												<div className="flex flex-col gap-1" data-testid={`alerting-last-delivery-${rule.id}`}>
													<Badge variant={deliveryStatusVariant(rule.last_event_delivery_status)} className="w-fit">
														{t(`delivery_${rule.last_event_delivery_status}`)}
													</Badge>
													{rule.last_event_delivery_summary && (
														<Badge variant={deliveryResultVariant(rule.last_event_delivery_summary)} className="w-fit">
															{deliveryResultLabel(rule.last_event_delivery_summary, t)}
														</Badge>
													)}
												</div>
											) : (
												<span className="text-muted-foreground">—</span>
											)}
										</TableCell>
										<TableCell className="text-muted-foreground text-xs" data-testid={`alerting-row-channels-${rule.id}`}>
											{channelSummary(rule)}
										</TableCell>
										<TableCell className="text-right">
											<DropdownMenu>
												<DropdownMenuTrigger asChild>
													<Button variant="ghost" size="icon" data-testid={`alerting-actions-${rule.id}`}>
														<MoreHorizontal className="h-4 w-4" />
													</Button>
												</DropdownMenuTrigger>
												<DropdownMenuContent align="end">
													<DropdownMenuItem onClick={() => onTest(rule)} disabled={isTesting} data-testid={`alerting-test-${rule.id}`}>
														<Send className="mr-2 h-4 w-4" /> {t("action_test")}
													</DropdownMenuItem>
													<DropdownMenuItem
														onClick={() => {
															setEditingRule(rule);
															setSheetOpen(true);
														}}
														data-testid={`alerting-edit-${rule.id}`}
													>
														<Pencil className="mr-2 h-4 w-4" /> {t("action_edit")}
													</DropdownMenuItem>
													<DropdownMenuItem
														onClick={() => setPendingDelete(rule)}
														className="text-destructive focus:text-destructive"
														data-testid={`alerting-delete-${rule.id}`}
													>
														<Trash2 className="mr-2 h-4 w-4" /> {t("action_delete")}
													</DropdownMenuItem>
												</DropdownMenuContent>
											</DropdownMenu>
										</TableCell>
									</TableRow>
								);
							})
						)}
					</TableBody>
				</Table>
			</div>

			{rules.length > 0 && (
				<Pagination
					offset={offset}
					limit={PAGE_SIZE}
					totalCount={total}
					onOffsetChange={(next) => void setFilters({ offset: next || null })}
					showItemsInfo
				/>
			)}

			{!isLoading && rules.length === 0 && !hasFilters && (
				<Card>
					<CardHeader>
						<CardTitle className="text-base">{t("emptyCardTitle")}</CardTitle>
					</CardHeader>
					<CardContent className="text-muted-foreground text-sm">{t("emptyCardDesc")}</CardContent>
				</Card>
			)}

			<AlertRuleSheet
				open={sheetOpen}
				onOpenChange={(open) => {
					setSheetOpen(open);
					if (!open) setEditingRule(null);
				}}
				rule={editingRule}
				onSubmit={onSubmit}
				isSubmitting={isCreating || isUpdating}
			/>

			<AlertDialog open={!!pendingDelete} onOpenChange={(open) => !open && setPendingDelete(null)}>
				<AlertDialogContent>
					<AlertDialogHeader>
						<AlertDialogTitle>{t("deleteConfirmTitle")}</AlertDialogTitle>
						<AlertDialogDescription>{t("deleteConfirmDesc", { name: pendingDelete?.name })}</AlertDialogDescription>
					</AlertDialogHeader>
					<AlertDialogFooter>
						<AlertDialogCancel>{t("cancel")}</AlertDialogCancel>
						<AlertDialogAction onClick={() => pendingDelete && onDelete(pendingDelete)} data-testid="alerting-delete-confirm">
							{t("confirmDelete")}
						</AlertDialogAction>
					</AlertDialogFooter>
				</AlertDialogContent>
			</AlertDialog>
		</div>
	);
}