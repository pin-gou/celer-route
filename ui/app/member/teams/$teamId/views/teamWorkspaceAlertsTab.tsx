import {
	deliveryStatusVariant,
	eventLabel,
	formatMetricValue,
	isEventSilenced,
	recoveryState,
	recoveryVariant,
	SEVERITY_OPTIONS,
	severityLabel,
	severityVariant,
} from "@/app/workspace/alerting/views/alertFormat";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Label } from "@/components/ui/label";
import { Pagination } from "@/components/ui/pagination";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Sheet, SheetContent, SheetDescription, SheetHeader, SheetTitle } from "@/components/ui/sheet";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import {
	getErrorMessage,
	useAckMemberTeamAlertEventMutation,
	useGetMemberTeamAlertEventQuery,
	useListMemberTeamAlertEventsQuery,
	useListMemberTeamAlertRulesQuery,
	useSilenceMemberTeamAlertEventMutation,
} from "@/lib/store";
import type { AlertSeverity } from "@/lib/store/apis/alertingApi";
import { BellRing, Loader2, RefreshCw, ShieldCheck, VolumeX } from "lucide-react";
import { useState } from "react";
import { useTranslation } from "react-i18next";
import { toast } from "sonner";

const PAGE_SIZE = 25;

interface Props {
	teamID: string;
}

export default function TeamWorkspaceAlertsTab({ teamID }: Props) {
	const { t } = useTranslation("governance-ui");
	const { t: tAlert } = useTranslation("alerting");
	const [stateFilter, setStateFilter] = useState<"all" | "firing" | "resolved">("all");
	const [severityFilter, setSeverityFilter] = useState<"all" | AlertSeverity>("all");
	const [ackFilter, setAckFilter] = useState<"all" | "true" | "false">("all");
	const [offset, setOffset] = useState(0);
	const [silenceDuration, setSilenceDuration] = useState("3600");
	const [selectedEventID, setSelectedEventID] = useState<string | null>(null);

	const { data, isLoading, isFetching, error, refetch } = useListMemberTeamAlertEventsQuery({
		teamID,
		limit: PAGE_SIZE,
		offset,
		state: stateFilter === "all" ? undefined : stateFilter,
		severity: severityFilter === "all" ? undefined : severityFilter,
		acknowledged: ackFilter === "all" ? undefined : ackFilter,
	});
	const rulesQuery = useListMemberTeamAlertRulesQuery({ teamID, limit: 100 });
	const detailQuery = useGetMemberTeamAlertEventQuery({ teamID, eventID: selectedEventID ?? "" }, { skip: !selectedEventID });
	const [ackEvent, { isLoading: isAcking }] = useAckMemberTeamAlertEventMutation();
	const [silenceEvent, { isLoading: isSilencing }] = useSilenceMemberTeamAlertEventMutation();

	const events = data?.events ?? [];
	const total = data?.total ?? 0;
	const rules = rulesQuery.data?.rules ?? [];
	const detail = detailQuery.data;

	const onAck = async (eventID: string) => {
		try {
			await ackEvent({ teamID, eventID }).unwrap();
			toast.success(tAlert("ack_success"));
			if (selectedEventID === eventID) void detailQuery.refetch();
		} catch (e) {
			toast.error(getErrorMessage(e));
		}
	};

	const onSilence = async (eventID: string) => {
		try {
			await silenceEvent({ teamID, eventID, body: { duration_seconds: Number(silenceDuration) } }).unwrap();
			toast.success(tAlert("silence_success"));
			if (selectedEventID === eventID) void detailQuery.refetch();
		} catch (e) {
			toast.error(getErrorMessage(e));
		}
	};

	const resetOffset = () => setOffset(0);

	return (
		<div className="space-y-4" data-testid={`member-team-alerts-tab-${teamID}`}>
			<Card data-testid="member-team-alerts-events-card">
				<CardHeader className="flex flex-row items-start justify-between gap-3">
					<div>
						<CardTitle className="flex items-center gap-2 text-base">
							<BellRing className="h-4 w-4" />
							{t("memberTeamWorkspace.alerts.eventsTitle")}
						</CardTitle>
						<CardDescription>{t("memberTeamWorkspace.alerts.eventsDescription")}</CardDescription>
					</div>
					<div className="flex flex-wrap items-center gap-2">
						<Select value={silenceDuration} onValueChange={setSilenceDuration}>
							<SelectTrigger className="w-32" data-testid="member-team-alerts-silence-duration">
								<SelectValue />
							</SelectTrigger>
							<SelectContent>
								<SelectItem value="3600">{tAlert("silence_duration_1h")}</SelectItem>
								<SelectItem value="86400">{tAlert("silence_duration_24h")}</SelectItem>
								<SelectItem value="604800">{tAlert("silence_duration_7d")}</SelectItem>
							</SelectContent>
						</Select>
						<Button variant="outline" size="sm" onClick={() => refetch()} isLoading={isFetching} data-testid="member-team-alerts-refresh">
							<RefreshCw className="mr-1 h-4 w-4" />
							{t("memberTeamWorkspace.refresh")}
						</Button>
					</div>
				</CardHeader>
				<CardContent className="space-y-4">
					<p className="text-muted-foreground text-xs" data-testid="member-team-alerts-scope-note">
						{t("memberTeamWorkspace.alerts.scopeNote")}
					</p>
					<div className="flex flex-wrap items-end gap-3">
						<div className="space-y-1.5">
							<Label>{tAlert("filter_state")}</Label>
							<Select
								value={stateFilter}
								onValueChange={(v) => {
									setStateFilter(v as typeof stateFilter);
									resetOffset();
								}}
							>
								<SelectTrigger className="w-36" data-testid="member-team-alerts-filter-state">
									<SelectValue />
								</SelectTrigger>
								<SelectContent>
									<SelectItem value="all">{tAlert("filter_stateAll")}</SelectItem>
									<SelectItem value="firing">{tAlert("status_firing")}</SelectItem>
									<SelectItem value="resolved">{tAlert("status_resolved")}</SelectItem>
								</SelectContent>
							</Select>
						</div>
						<div className="space-y-1.5">
							<Label>{tAlert("filter_severity")}</Label>
							<Select
								value={severityFilter}
								onValueChange={(v) => {
									setSeverityFilter(v as typeof severityFilter);
									resetOffset();
								}}
							>
								<SelectTrigger className="w-36" data-testid="member-team-alerts-filter-severity">
									<SelectValue />
								</SelectTrigger>
								<SelectContent>
									<SelectItem value="all">{tAlert("filter_severityAll")}</SelectItem>
									{SEVERITY_OPTIONS.map((severity) => (
										<SelectItem key={severity} value={severity}>
											{tAlert(`severity_${severity}`)}
										</SelectItem>
									))}
								</SelectContent>
							</Select>
						</div>
						<div className="space-y-1.5">
							<Label>{tAlert("filter_acknowledged")}</Label>
							<Select
								value={ackFilter}
								onValueChange={(v) => {
									setAckFilter(v as typeof ackFilter);
									resetOffset();
								}}
							>
								<SelectTrigger className="w-40" data-testid="member-team-alerts-filter-acknowledged">
									<SelectValue />
								</SelectTrigger>
								<SelectContent>
									<SelectItem value="all">{tAlert("filter_acknowledgedAll")}</SelectItem>
									<SelectItem value="true">{tAlert("filter_acknowledgedYes")}</SelectItem>
									<SelectItem value="false">{tAlert("filter_acknowledgedNo")}</SelectItem>
								</SelectContent>
							</Select>
						</div>
						<div className="text-muted-foreground ml-auto text-sm" data-testid="member-team-alerts-total">
							{t("memberTeamWorkspace.alerts.totalCount", { count: total })}
						</div>
					</div>

					{isLoading ? (
						<div className="text-muted-foreground flex justify-center py-8" data-testid="member-team-alerts-loading">
							<Loader2 className="h-5 w-5 animate-spin" />
						</div>
					) : error ? (
						<div className="text-destructive py-6 text-center text-sm" data-testid="member-team-alerts-error">
							{getErrorMessage(error)}
						</div>
					) : events.length === 0 ? (
						<div className="text-muted-foreground py-8 text-center text-sm" data-testid="member-team-alerts-empty">
							{t("memberTeamWorkspace.alerts.empty")}
						</div>
					) : (
						<div className="border-border overflow-auto rounded-sm border">
							<Table data-testid="member-team-alerts-table">
								<TableHeader>
									<TableRow>
										<TableHead>{t("memberTeamWorkspace.alerts.colTriggered")}</TableHead>
										<TableHead>{tAlert("col_event")}</TableHead>
										<TableHead>{tAlert("col_severity")}</TableHead>
										<TableHead>{tAlert("col_rule")}</TableHead>
										<TableHead>{tAlert("col_metric_value")}</TableHead>
										<TableHead>{tAlert("col_delivery_status")}</TableHead>
										<TableHead>{tAlert("col_recovery")}</TableHead>
										<TableHead>{tAlert("col_acknowledgement")}</TableHead>
										<TableHead className="text-right">{t("memberTeamWorkspace.alerts.colActions")}</TableHead>
									</TableRow>
								</TableHeader>
								<TableBody>
									{events.map((ev) => {
										const state = recoveryState(ev);
										const orphan = ev.rule_deleted || !ev.rule_name;
										return (
											<TableRow key={ev.id} data-testid={`member-team-alert-row-${ev.id}`}>
												<TableCell className="text-xs">
													<button
														type="button"
														className="hover:underline"
														onClick={() => setSelectedEventID(ev.id)}
														data-testid={`member-team-alert-open-${ev.id}`}
													>
														{new Date(ev.triggered_at).toLocaleString()}
													</button>
												</TableCell>
												<TableCell className="text-xs">{eventLabel(ev.event, tAlert)}</TableCell>
												<TableCell>
													<Badge variant={severityVariant(ev.severity)} data-testid={`member-team-alert-severity-${ev.id}`}>
														{severityLabel(ev.severity, tAlert)}
													</Badge>
												</TableCell>
												<TableCell className="text-xs">{orphan ? tAlert("ruleDeleted") : ev.rule_name}</TableCell>
												<TableCell className="text-xs">
													{formatMetricValue(ev.metric, ev.metric_value)} / {formatMetricValue(ev.metric, ev.threshold)}
												</TableCell>
												<TableCell>
													<Badge variant={deliveryStatusVariant(ev.delivery_status)}>{tAlert(`delivery_${ev.delivery_status}`)}</Badge>
												</TableCell>
												<TableCell>
													<Badge variant={recoveryVariant(ev)}>{tAlert(`status_${state}`)}</Badge>
												</TableCell>
												<TableCell className="text-xs">
													<div className="flex flex-wrap gap-1">
														<Badge variant={ev.acknowledged_at ? "secondary" : "outline"}>
															{ev.acknowledged_at ? tAlert("ack_acknowledged") : tAlert("ack_unacknowledged")}
														</Badge>
														{isEventSilenced(ev) && <Badge variant="outline">{tAlert("silence_active")}</Badge>}
													</div>
												</TableCell>
												<TableCell className="text-right">
													<div className="flex justify-end gap-1">
														<Button
															variant="outline"
															size="sm"
															disabled={!!ev.acknowledged_at || isAcking}
															onClick={() => void onAck(ev.id)}
															data-testid={`member-team-alert-ack-${ev.id}`}
														>
															<ShieldCheck className="mr-1 h-3 w-3" /> {tAlert("ack_action")}
														</Button>
														<Button
															variant="outline"
															size="sm"
															isLoading={isSilencing}
															onClick={() => void onSilence(ev.id)}
															data-testid={`member-team-alert-silence-${ev.id}`}
														>
															<VolumeX className="mr-1 h-3 w-3" /> {tAlert("silence_action")}
														</Button>
													</div>
												</TableCell>
											</TableRow>
										);
									})}
								</TableBody>
							</Table>
						</div>
					)}
					{events.length > 0 && (
						<Pagination offset={offset} limit={PAGE_SIZE} totalCount={total} onOffsetChange={setOffset} showItemsInfo />
					)}
				</CardContent>
			</Card>

			<Card data-testid="member-team-alerts-rules-card">
				<CardHeader>
					<CardTitle className="text-base">{t("memberTeamWorkspace.alerts.rulesTitle")}</CardTitle>
					<CardDescription>{t("memberTeamWorkspace.alerts.rulesDescription")}</CardDescription>
				</CardHeader>
				<CardContent>
					{rulesQuery.isLoading ? (
						<div className="text-muted-foreground flex justify-center py-6">
							<Loader2 className="h-5 w-5 animate-spin" />
						</div>
					) : rulesQuery.error ? (
						<div className="text-destructive py-4 text-sm">{getErrorMessage(rulesQuery.error)}</div>
					) : rules.length === 0 ? (
						<div className="text-muted-foreground py-6 text-center text-sm" data-testid="member-team-alerts-rules-empty">
							{t("memberTeamWorkspace.alerts.noRules")}
						</div>
					) : (
						<Table data-testid="member-team-alerts-rules-table">
							<TableHeader>
								<TableRow>
									<TableHead>{tAlert("col_name")}</TableHead>
									<TableHead>{tAlert("col_metric")}</TableHead>
									<TableHead>{tAlert("col_severity")}</TableHead>
									<TableHead>{tAlert("col_threshold")}</TableHead>
									<TableHead>{tAlert("col_status")}</TableHead>
									<TableHead>{tAlert("detail_cooldown")}</TableHead>
								</TableRow>
							</TableHeader>
							<TableBody>
								{rules.map((rule) => (
									<TableRow key={rule.id} data-testid={`member-team-alert-rule-${rule.id}`}>
										<TableCell className="text-sm">{rule.name}</TableCell>
										<TableCell className="text-xs">{tAlert(`metric_${rule.metric}`)}</TableCell>
										<TableCell>
											<Badge variant={severityVariant(rule.severity)}>{severityLabel(rule.severity, tAlert)}</Badge>
										</TableCell>
										<TableCell className="text-xs">
											{tAlert(`comparison_${rule.comparison}`)} {formatMetricValue(rule.metric, rule.threshold)}
										</TableCell>
										<TableCell>
											<Badge variant={rule.status === "enabled" ? "default" : "secondary"}>{tAlert(`status_${rule.status}`)}</Badge>
										</TableCell>
										<TableCell className="text-xs">{tAlert("cooldownMinutes", { count: rule.cooldown_minutes })}</TableCell>
									</TableRow>
								))}
							</TableBody>
						</Table>
					)}
				</CardContent>
			</Card>

			<Sheet open={!!selectedEventID} onOpenChange={(open) => !open && setSelectedEventID(null)}>
				<SheetContent className="w-full sm:max-w-xl" data-testid="member-team-alert-detail-sheet">
					<SheetHeader>
						<SheetTitle>{t("memberTeamWorkspace.alerts.detailTitle")}</SheetTitle>
						<SheetDescription>{t("memberTeamWorkspace.alerts.detailDescription")}</SheetDescription>
					</SheetHeader>
					<div className="space-y-4 overflow-y-auto px-4 pb-4">
						{detailQuery.isLoading ? (
							<div className="text-muted-foreground flex justify-center py-8">
								<Loader2 className="h-5 w-5 animate-spin" />
							</div>
						) : detailQuery.error ? (
							<div className="text-destructive text-sm">{getErrorMessage(detailQuery.error)}</div>
						) : detail ? (
							<>
								<div className="flex flex-wrap items-center gap-2">
									<Badge variant={severityVariant(detail.severity)} data-testid="member-team-alert-detail-severity">
										{severityLabel(detail.severity, tAlert)}
									</Badge>
									<Badge variant={recoveryVariant(detail)}>{tAlert(`status_${recoveryState(detail)}`)}</Badge>
									<Badge variant={detail.acknowledged_at ? "secondary" : "outline"}>
										{detail.acknowledged_at ? tAlert("ack_acknowledged") : tAlert("ack_unacknowledged")}
									</Badge>
									{isEventSilenced(detail) && <Badge variant="outline">{tAlert("silence_active")}</Badge>}
								</div>
								<dl className="grid grid-cols-1 gap-3 text-sm sm:grid-cols-2">
									<div>
										<dt className="text-muted-foreground text-xs">{tAlert("col_event")}</dt>
										<dd>{eventLabel(detail.event, tAlert)}</dd>
									</div>
									<div>
										<dt className="text-muted-foreground text-xs">{tAlert("col_rule")}</dt>
										<dd>{detail.rule_deleted || !detail.rule_name ? tAlert("ruleDeleted") : detail.rule_name}</dd>
									</div>
									<div>
										<dt className="text-muted-foreground text-xs">{tAlert("col_metric_value")}</dt>
										<dd>{formatMetricValue(detail.metric, detail.metric_value)}</dd>
									</div>
									<div>
										<dt className="text-muted-foreground text-xs">{tAlert("eventDetail_threshold")}</dt>
										<dd>{formatMetricValue(detail.metric, detail.threshold)}</dd>
									</div>
									<div>
										<dt className="text-muted-foreground text-xs">{tAlert("eventDetail_triggered")}</dt>
										<dd>{new Date(detail.triggered_at).toLocaleString()}</dd>
									</div>
									<div>
										<dt className="text-muted-foreground text-xs">{tAlert("eventDetail_resolved")}</dt>
										<dd>{detail.resolved_at ? new Date(detail.resolved_at).toLocaleString() : tAlert("eventDetail_stillFiring")}</dd>
									</div>
									<div>
										<dt className="text-muted-foreground text-xs">{tAlert("ops_acknowledgedAt")}</dt>
										<dd>{detail.acknowledged_at ? new Date(detail.acknowledged_at).toLocaleString() : "—"}</dd>
									</div>
									<div>
										<dt className="text-muted-foreground text-xs">{tAlert("ops_silencedUntil")}</dt>
										<dd>{detail.silenced_until ? new Date(detail.silenced_until).toLocaleString() : "—"}</dd>
									</div>
								</dl>
								<div>
									<p className="text-muted-foreground text-xs">{tAlert("eventDetail_message")}</p>
									<p className="text-sm break-words">{detail.message}</p>
								</div>
								<div className="flex flex-wrap gap-2">
									<Button
										variant="outline"
										size="sm"
										disabled={!!detail.acknowledged_at || isAcking}
										onClick={() => void onAck(detail.id)}
										data-testid="member-team-alert-detail-ack"
									>
										<ShieldCheck className="mr-1 h-3 w-3" /> {tAlert("ack_action")}
									</Button>
									<Button
										variant="outline"
										size="sm"
										isLoading={isSilencing}
										onClick={() => void onSilence(detail.id)}
										data-testid="member-team-alert-detail-silence"
									>
										<VolumeX className="mr-1 h-3 w-3" /> {tAlert("silence_action")}
									</Button>
								</div>
							</>
						) : null}
					</div>
				</SheetContent>
			</Sheet>
		</div>
	);
}