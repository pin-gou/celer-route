import { AlertRuleSelector } from "@/components/entitySelectors/alertRuleSelector";
import { CustomerSelector } from "@/components/entitySelectors/customerSelector";
import { ModelConfigSelector } from "@/components/entitySelectors/modelConfigSelector";
import { TeamSelector } from "@/components/entitySelectors/teamSelector";
import { UserSelector } from "@/components/entitySelectors/userSelector";
import { VirtualKeySelector } from "@/components/entitySelectors/virtualKeySelector";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Pagination } from "@/components/ui/pagination";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { parseAsSafeString } from "@/lib/queryParamsParser";
import { getErrorMessage, useListAlertEventsQuery } from "@/lib/store";
import type { AlertDeliveryStatus, AlertEventState, AlertScope, AlertSeverity } from "@/lib/store/apis/alertingApi";
import { Link } from "@tanstack/react-router";
import { History, Loader2, RefreshCw, X } from "lucide-react";
import { useQueryStates, parseAsInteger } from "nuqs";
import { useMemo } from "react";
import { useTranslation } from "react-i18next";
import {
	DEFAULT_EVENT_OPTIONS,
	DELIVERY_STATUS_OPTIONS,
	deliveryStatusVariant,
	eventLabel,
	formatMetricValue,
	isEventSilenced,
	recoveryState,
	recoveryVariant,
	SEVERITY_OPTIONS,
	severityLabel,
	severityVariant,
} from "../../views/alertFormat";
import { AlertingTabs } from "../../views/alertingTabs";
import { EventDeliveryResults } from "./eventDeliveryResults";

const PAGE_SIZE = 25;
const SCOPE_TYPES: AlertScope[] = ["global", "team", "customer", "virtual_key", "user", "model"];
const EVENT_STATES: AlertEventState[] = ["firing", "resolved"];
const ACK_OPTIONS: Array<"true" | "false"> = ["true", "false"];
function datePart(iso: string | undefined): string {
	return iso && iso.length >= 10 ? iso.slice(0, 10) : "";
}

export default function AlertEventsView() {
	const { t } = useTranslation("alerting");
	const [filters, setFilters] = useQueryStates({
		rule_id: parseAsSafeString.withDefault(""),
		scope_type: parseAsSafeString.withDefault(""),
		scope_id: parseAsSafeString.withDefault(""),
		event: parseAsSafeString.withDefault(""),
		status: parseAsSafeString.withDefault(""),
		state: parseAsSafeString.withDefault(""),
		severity: parseAsSafeString.withDefault(""),
		acknowledged: parseAsSafeString.withDefault(""),
		start_time: parseAsSafeString.withDefault(""),
		end_time: parseAsSafeString.withDefault(""),
		offset: parseAsInteger.withDefault(0),
	});
	const params = useMemo(
		() => ({
			limit: PAGE_SIZE,
			offset: filters.offset,
			rule_id: filters.rule_id || undefined,
			scope_type: (filters.scope_type || undefined) as AlertScope | undefined,
			scope_id: filters.scope_id || undefined,
			event: filters.event || undefined,
			status: (filters.status || undefined) as AlertDeliveryStatus | undefined,
			state: (filters.state || undefined) as AlertEventState | undefined,
			severity: (filters.severity || undefined) as AlertSeverity | undefined,
			acknowledged: (filters.acknowledged || undefined) as "true" | "false" | undefined,
			start_time: filters.start_time || undefined,
			end_time: filters.end_time || undefined,
		}),
		[filters],
	);

	const { data, isLoading, isFetching, isError, error, refetch } = useListAlertEventsQuery(params);
	const events = data?.events ?? [];
	const total = data?.total ?? 0;

	const updateFilter = (patch: {
		rule_id?: string | null;
		scope_type?: string | null;
		scope_id?: string | null;
		event?: string | null;
		status?: string | null;
		state?: string | null;
		severity?: string | null;
		acknowledged?: string | null;
		start_time?: string | null;
		end_time?: string | null;
		offset?: number;
	}) => {
		void setFilters({ ...patch, offset: patch.offset ?? 0 });
	};

	const clearFilters = () => {
		void setFilters({
			rule_id: null,
			scope_type: null,
			scope_id: null,
			event: null,
			status: null,
			state: null,
			severity: null,
			acknowledged: null,
			start_time: null,
			end_time: null,
			offset: null,
		});
	};

	const hasFilters =
		!!filters.rule_id ||
		!!filters.scope_type ||
		!!filters.scope_id ||
		!!filters.event ||
		!!filters.status ||
		!!filters.state ||
		!!filters.severity ||
		!!filters.acknowledged ||
		!!filters.start_time ||
		!!filters.end_time;

	const renderScopeSelector = () => {
		if (!filters.scope_type || filters.scope_type === "global") return null;
		const setScopeId = (value: string) => updateFilter({ scope_id: value || null });
		switch (filters.scope_type) {
			case "team":
				return <TeamSelector value={filters.scope_id} onChange={setScopeId} placeholder={t("filter_scopeTargetPlaceholder")} />;
			case "customer":
				return <CustomerSelector value={filters.scope_id} onChange={setScopeId} placeholder={t("filter_scopeTargetPlaceholder")} />;
			case "virtual_key":
				return <VirtualKeySelector value={filters.scope_id} onChange={setScopeId} placeholder={t("filter_scopeTargetPlaceholder")} />;
			case "user":
				return <UserSelector value={filters.scope_id} onChange={setScopeId} placeholder={t("filter_scopeTargetPlaceholder")} />;
			case "model":
				return <ModelConfigSelector value={filters.scope_id} onChange={setScopeId} placeholder={t("filter_scopeTargetPlaceholder")} />;
			default:
				return null;
		}
	};

	return (
		<div className="flex h-full flex-col gap-4 p-6" data-testid="alert-events-page">
			<header className="flex flex-wrap items-end justify-between gap-3">
				<div>
					<h1 className="text-foreground flex items-center gap-2 text-2xl font-semibold">
						<History className="h-6 w-6" />
						{t("events_title")}
					</h1>
					<p className="text-muted-foreground mt-1 text-sm">{t("events_subtitle")}</p>
					<div className="mt-3">
						<AlertingTabs active="events" />
					</div>
				</div>
				<Button variant="outline" size="sm" onClick={() => refetch()} isLoading={isFetching} data-testid="alert-events-refresh">
					<RefreshCw className="mr-1 h-3 w-3" /> {t("refresh")}
				</Button>
			</header>

			<Card data-testid="alert-events-filters">
				<CardContent className="space-y-3 py-4">
					<div className="flex flex-wrap items-end gap-3">
						<div className="min-w-[220px] space-y-1.5">
							<Label>{t("filter_rule")}</Label>
							<div className="flex items-center gap-1">
								<div className="min-w-[200px] flex-1" data-testid="alert-events-filter-rule">
									<AlertRuleSelector
										value={filters.rule_id}
										onChange={(value) => updateFilter({ rule_id: value || null })}
										placeholder={t("filter_rulePlaceholder")}
									/>
								</div>
								{filters.rule_id && (
									<Button
										variant="ghost"
										size="icon"
										className="h-8 w-8"
										onClick={() => updateFilter({ rule_id: null })}
										aria-label={t("clearFilters")}
										data-testid="alert-events-filter-rule-clear"
									>
										<X className="h-3.5 w-3.5" />
									</Button>
								)}
							</div>
						</div>
						<div className="space-y-1.5">
							<Label>{t("filter_scopeType")}</Label>
							<Select
								value={filters.scope_type || "all"}
								onValueChange={(v) => updateFilter({ scope_type: v === "all" ? null : v, scope_id: null })}
							>
								<SelectTrigger className="w-40" data-testid="alert-events-filter-scope-type">
									<SelectValue />
								</SelectTrigger>
								<SelectContent>
									<SelectItem value="all">{t("filter_scopeAll")}</SelectItem>
									{SCOPE_TYPES.map((scope) => (
										<SelectItem key={scope} value={scope}>
											{t(`scope_${scope}`)}
										</SelectItem>
									))}
								</SelectContent>
							</Select>
						</div>
						{filters.scope_type && filters.scope_type !== "global" && (
							<div className="min-w-[200px] space-y-1.5">
								<Label>{t("filter_scopeTarget")}</Label>
								<div data-testid="alert-events-filter-scope-id">{renderScopeSelector()}</div>
							</div>
						)}
						<div className="space-y-1.5">
							<Label>{t("filter_event")}</Label>
							<Select value={filters.event || "all"} onValueChange={(v) => updateFilter({ event: v === "all" ? null : v })}>
								<SelectTrigger className="w-48" data-testid="alert-events-filter-event">
									<SelectValue />
								</SelectTrigger>
								<SelectContent>
									<SelectItem value="all">{t("filter_eventAll")}</SelectItem>
									{DEFAULT_EVENT_OPTIONS.map((ev) => (
										<SelectItem key={ev} value={ev}>
											{eventLabel(ev, t)}
										</SelectItem>
									))}
								</SelectContent>
							</Select>
						</div>
						<div className="space-y-1.5">
							<Label>{t("filter_delivery")}</Label>
							<Select value={filters.status || "all"} onValueChange={(v) => updateFilter({ status: v === "all" ? null : v })}>
								<SelectTrigger className="w-44" data-testid="alert-events-filter-status">
									<SelectValue />
								</SelectTrigger>
								<SelectContent>
									<SelectItem value="all">{t("filter_deliveryAll")}</SelectItem>
									{DELIVERY_STATUS_OPTIONS.map((status) => (
										<SelectItem key={status} value={status}>
											{t(`delivery_${status}`)}
										</SelectItem>
									))}
								</SelectContent>
							</Select>
						</div>
						<div className="space-y-1.5">
							<Label>{t("filter_state")}</Label>
							<Select value={filters.state || "all"} onValueChange={(v) => updateFilter({ state: v === "all" ? null : v })}>
								<SelectTrigger className="w-36" data-testid="alert-events-filter-state">
									<SelectValue />
								</SelectTrigger>
								<SelectContent>
									<SelectItem value="all">{t("filter_stateAll")}</SelectItem>
									{EVENT_STATES.map((state) => (
										<SelectItem key={state} value={state}>
											{t(`status_${state}`)}
										</SelectItem>
									))}
								</SelectContent>
							</Select>
						</div>
						<div className="space-y-1.5">
							<Label>{t("filter_severity")}</Label>
							<Select value={filters.severity || "all"} onValueChange={(v) => updateFilter({ severity: v === "all" ? null : v })}>
								<SelectTrigger className="w-36" data-testid="alert-events-filter-severity">
									<SelectValue />
								</SelectTrigger>
								<SelectContent>
									<SelectItem value="all">{t("filter_severityAll")}</SelectItem>
									{SEVERITY_OPTIONS.map((severity) => (
										<SelectItem key={severity} value={severity}>
											{t(`severity_${severity}`)}
										</SelectItem>
									))}
								</SelectContent>
							</Select>
						</div>
						<div className="space-y-1.5">
							<Label>{t("filter_acknowledged")}</Label>
							<Select value={filters.acknowledged || "all"} onValueChange={(v) => updateFilter({ acknowledged: v === "all" ? null : v })}>
								<SelectTrigger className="w-40" data-testid="alert-events-filter-acknowledged">
									<SelectValue />
								</SelectTrigger>
								<SelectContent>
									<SelectItem value="all">{t("filter_acknowledgedAll")}</SelectItem>
									{ACK_OPTIONS.map((ack) => (
										<SelectItem key={ack} value={ack}>
											{ack === "true" ? t("filter_acknowledgedYes") : t("filter_acknowledgedNo")}
										</SelectItem>
									))}
								</SelectContent>
							</Select>
						</div>
					</div>
					<div className="flex flex-wrap items-end gap-3">
						<div className="space-y-1.5">
							<Label htmlFor="alert-events-start-date">{t("filter_startDate")}</Label>
							<Input
								id="alert-events-start-date"
								type="date"
								value={datePart(filters.start_time)}
								onChange={(e) => updateFilter({ start_time: e.target.value ? `${e.target.value}T00:00:00Z` : null })}
								className="h-8 w-44 text-xs"
								data-testid="alert-events-filter-start-date"
							/>
						</div>
						<div className="space-y-1.5">
							<Label htmlFor="alert-events-end-date">{t("filter_endDate")}</Label>
							<Input
								id="alert-events-end-date"
								type="date"
								value={datePart(filters.end_time)}
								onChange={(e) => updateFilter({ end_time: e.target.value ? `${e.target.value}T23:59:59Z` : null })}
								className="h-8 w-44 text-xs"
								data-testid="alert-events-filter-end-date"
							/>
						</div>
						{hasFilters && (
							<Button variant="ghost" size="sm" onClick={clearFilters} data-testid="alert-events-clear-filters">
								<X className="mr-1 h-3 w-3" /> {t("clearFilters")}
							</Button>
						)}
						<div className="text-muted-foreground ml-auto text-sm" data-testid="alert-events-total-count">
							{t("events_totalCount", { count: total })}
						</div>
					</div>
					<p className="text-muted-foreground text-xs">{t("filter_timezoneNote")}</p>
				</CardContent>
			</Card>

			<div className="border-border bg-card rounded-sm border">
				<Table data-testid="alert-events-table">
					<TableHeader>
						<TableRow>
							<TableHead>{t("col_triggered")}</TableHead>
							<TableHead>{t("col_event")}</TableHead>
							<TableHead>{t("col_severity")}</TableHead>
							<TableHead>{t("col_rule")}</TableHead>
							<TableHead>{t("col_scope")}</TableHead>
							<TableHead>{t("col_metric_value")}</TableHead>
							<TableHead>{t("col_threshold")}</TableHead>
							<TableHead>{t("col_delivery_status")}</TableHead>
							<TableHead>{t("col_delivery_results")}</TableHead>
							<TableHead>{t("col_recovery")}</TableHead>
							<TableHead>{t("col_acknowledgement")}</TableHead>
							<TableHead>{t("col_resolved")}</TableHead>
						</TableRow>
					</TableHeader>
					<TableBody>
						{isLoading ? (
							<TableRow>
								<TableCell colSpan={12} className="text-muted-foreground py-8 text-center text-sm">
									<Loader2 className="mr-2 inline h-4 w-4 animate-spin" /> {t("loading")}
								</TableCell>
							</TableRow>
						) : isError ? (
							<TableRow>
								<TableCell
									colSpan={12}
									className="text-destructive py-8 text-center text-sm"
									title={getErrorMessage(error)}
									data-testid="alert-events-error"
								>
									<div className="space-y-2">
										<div>{t("events_error")}</div>
										<Button variant="outline" size="sm" onClick={() => refetch()} data-testid="alert-events-retry">
											{t("events_retry")}
										</Button>
									</div>
								</TableCell>
							</TableRow>
						) : events.length === 0 ? (
							<TableRow>
								<TableCell colSpan={12} className="text-muted-foreground py-8 text-center text-sm" data-testid="alert-events-empty">
									{t("events_empty")}
								</TableCell>
							</TableRow>
						) : (
							events.map((ev) => {
								const state = recoveryState(ev);
								const orphan = ev.rule_deleted || !ev.rule_name;
								return (
									<TableRow key={ev.id} data-testid={`alert-events-row-${ev.id}`}>
										<TableCell className="text-xs">
											<Link to="/workspace/alerting/events/$eventId" params={{ eventId: ev.id }} className="hover:underline">
												{new Date(ev.triggered_at).toLocaleString()}
											</Link>
										</TableCell>
										<TableCell className="text-xs">{eventLabel(ev.event, t)}</TableCell>
										<TableCell>
											<Badge variant={severityVariant(ev.severity)} data-testid={`alert-events-severity-${ev.id}`}>
												{severityLabel(ev.severity, t)}
											</Badge>
										</TableCell>
										<TableCell className="text-xs">
											{orphan ? (
												<div className="flex items-center gap-1">
													<span className="text-muted-foreground font-mono">{ev.rule_id.slice(0, 8)}</span>
													<Badge variant="outline" data-testid={`alert-events-orphan-${ev.id}`}>
														{t("ruleDeleted")}
													</Badge>
												</div>
											) : (
												<Link to="/workspace/alerting/$ruleId" params={{ ruleId: ev.rule_id }} className="hover:underline">
													{ev.rule_name}
												</Link>
											)}
										</TableCell>
										<TableCell className="text-xs">
											<Badge variant="outline">{t(`scope_${ev.scope_type}`)}</Badge>
											{ev.scope_type !== "global" && <span className="text-muted-foreground ml-1">{ev.scope_name || ev.scope_id}</span>}
										</TableCell>
										<TableCell className="text-xs">{formatMetricValue(ev.metric, ev.metric_value)}</TableCell>
										<TableCell className="text-xs">{formatMetricValue(ev.metric, ev.threshold)}</TableCell>
										<TableCell>
											<Badge variant={deliveryStatusVariant(ev.delivery_status)}>{t(`delivery_${ev.delivery_status}`)}</Badge>
										</TableCell>
										<TableCell className="text-xs">
											<EventDeliveryResults event={ev} t={t} />
										</TableCell>
										<TableCell>
											<Badge variant={recoveryVariant(ev)}>{t(`status_${state}`)}</Badge>
										</TableCell>
										<TableCell className="text-xs">
											<div className="flex flex-wrap gap-1" data-testid={`alert-events-ack-${ev.id}`}>
												<Badge variant={ev.acknowledged_at ? "secondary" : "outline"}>
													{ev.acknowledged_at ? t("ack_acknowledged") : t("ack_unacknowledged")}
												</Badge>
												{isEventSilenced(ev) && <Badge variant="outline">{t("silence_active")}</Badge>}
											</div>
										</TableCell>
										<TableCell className="text-muted-foreground text-xs">
											{ev.resolved_at ? new Date(ev.resolved_at).toLocaleString() : "—"}
										</TableCell>
									</TableRow>
								);
							})
						)}
					</TableBody>
				</Table>
			</div>

			{events.length > 0 && (
				<Pagination
					offset={filters.offset}
					limit={PAGE_SIZE}
					totalCount={total}
					onOffsetChange={(next) => void setFilters({ offset: next || null })}
					showItemsInfo
				/>
			)}
		</div>
	);
}