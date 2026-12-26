import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { getErrorMessage, useAckAlertEventMutation, useGetAlertEventQuery, useSilenceAlertEventMutation } from "@/lib/store";
import { Link, useParams } from "@tanstack/react-router";
import { ArrowLeft, BellRing, Clock, History, Loader2, Send, ShieldCheck, VolumeX } from "lucide-react";
import { useMemo, useState } from "react";
import { useTranslation } from "react-i18next";
import { toast } from "sonner";
import {
	deliveryStatusVariant,
	eventLabel,
	formatDuration,
	formatMetricValue,
	isEventSilenced,
	localizedEventMessage,
	recoveryState,
	recoveryVariant,
	scopeDisplayName,
	severityLabel,
	severityVariant,
} from "../../../views/alertFormat";
import { localizeAlertError } from "../../../views/alertMessages";
import { EventDeliveryResults } from "../../views/eventDeliveryResults";

export default function AlertEventDetailView() {
	const { eventId } = useParams({ from: "/workspace/alerting/events/$eventId" });
	const { t } = useTranslation("alerting");
	const { data: event, isLoading, isError, error, refetch } = useGetAlertEventQuery(eventId);
	const [ackAlertEvent, { isLoading: isAcking }] = useAckAlertEventMutation();
	const [silenceAlertEvent, { isLoading: isSilencing }] = useSilenceAlertEventMutation();
	const [silenceDuration, setSilenceDuration] = useState("3600");

	const orphan = useMemo(() => !!event && (event.rule_deleted || !event.rule_name), [event]);

	const onAck = async () => {
		try {
			await ackAlertEvent(eventId).unwrap();
			toast.success(t("ack_success"));
			void refetch();
		} catch (e) {
			toast.error(localizeAlertError(getErrorMessage(e), t));
		}
	};

	const onSilence = async () => {
		try {
			await silenceAlertEvent({ id: eventId, body: { duration_seconds: Number(silenceDuration) } }).unwrap();
			toast.success(t("silence_success"));
			void refetch();
		} catch (e) {
			toast.error(localizeAlertError(getErrorMessage(e), t));
		}
	};

	if (isLoading) {
		return (
			<div className="flex min-h-[40vh] items-center justify-center" data-testid="alert-event-detail-loading">
				<Loader2 className="text-muted-foreground h-6 w-6 animate-spin" />
			</div>
		);
	}

	if (isError || !event) {
		const rawError = getErrorMessage(error);
		const notFound = !error || /not found|404/i.test(rawError);
		return (
			<div className="mx-auto max-w-3xl space-y-4 p-8" data-testid="alert-event-detail-error">
				<h1 className="text-foreground text-xl font-semibold">{notFound ? t("eventDetail_notFound") : t("eventDetail_loadFailed")}</h1>
				<p className="text-muted-foreground text-sm" title={rawError}>
					{rawError ? (notFound ? t("eventDetail_notFound") : localizeAlertError(rawError, t)) : t("eventDetail_loadFailed")}
				</p>
				<div className="flex items-center gap-2">
					<Button variant="outline" size="sm" onClick={() => refetch()} data-testid="alert-event-detail-retry">
						{t("events_retry")}
					</Button>
					<Button asChild variant="outline">
						<Link to="/workspace/alerting/events">
							<ArrowLeft className="mr-2 h-4 w-4" /> {t("eventDetail_back")}
						</Link>
					</Button>
				</div>
			</div>
		);
	}

	const state = recoveryState(event);
	const metric = event.metric;
	const localizedMessage = localizedEventMessage(event, t);
	const rawMessage = event.message?.trim() ?? "";

	return (
		<div className="mx-auto max-w-4xl space-y-6 p-6" data-testid="alert-event-detail">
			<header className="flex flex-wrap items-start justify-between gap-3">
				<div>
					<Button asChild variant="ghost" size="sm" className="mb-2">
						<Link to="/workspace/alerting/events" data-testid="alert-event-detail-back">
							<ArrowLeft className="mr-1 h-3 w-3" /> {t("eventDetail_back")}
						</Link>
					</Button>
					<h1 className="text-foreground flex items-center gap-2 text-2xl font-semibold">
						<History className="h-6 w-6" /> {eventLabel(event.event, t)}
					</h1>
					<p className="text-muted-foreground mt-1 font-mono text-xs">{event.id}</p>
				</div>
				<div className="flex flex-wrap items-center gap-2">
					<Badge variant={severityVariant(event.severity)} data-testid="alert-event-detail-severity">
						{severityLabel(event.severity, t)}
					</Badge>
					<Badge variant={recoveryVariant(event)}>{t(`status_${state}`)}</Badge>
					<Badge variant={event.acknowledged_at ? "secondary" : "outline"} data-testid="alert-event-detail-ack-status">
						{event.acknowledged_at ? t("ack_acknowledged") : t("ack_unacknowledged")}
					</Badge>
					{isEventSilenced(event) && (
						<Badge variant="outline" data-testid="alert-event-detail-silence-status">
							{t("silence_active")}
						</Badge>
					)}
					{orphan && (
						<Badge variant="outline" data-testid="alert-event-detail-orphan">
							{t("ruleDeleted")}
						</Badge>
					)}
				</div>
			</header>

			<div className="grid grid-cols-1 gap-4 md:grid-cols-3">
				<Card>
					<CardHeader>
						<CardTitle className="text-base">{t("eventDetail_value")}</CardTitle>
					</CardHeader>
					<CardContent className="space-y-1 text-sm">
						<div className="text-xl font-semibold" data-testid="alert-event-detail-value">
							{formatMetricValue(metric, event.metric_value)}
						</div>
						<div className="text-muted-foreground text-xs">
							{t("eventDetail_threshold")}: {formatMetricValue(metric, event.threshold)}
						</div>
					</CardContent>
				</Card>
				<Card>
					<CardHeader>
						<CardTitle className="text-base">{t("eventDetail_scope")}</CardTitle>
					</CardHeader>
					<CardContent className="space-y-1 text-sm">
						<Badge variant="outline">{t(`scope_${event.scope_type}`)}</Badge>
						{event.scope_type !== "global" && (
							<div className="text-muted-foreground text-xs break-words" data-testid="alert-event-detail-scope-name">
								{scopeDisplayName(event.scope_type, event.scope_id, event.scope_name, t)}
							</div>
						)}
					</CardContent>
				</Card>
				<Card>
					<CardHeader>
						<CardTitle className="text-base">{t("eventDetail_rule")}</CardTitle>
					</CardHeader>
					<CardContent className="space-y-2 text-sm">
						{orphan ? (
							<div className="text-muted-foreground text-xs" data-testid="alert-event-detail-orphan-id">
								{t("ruleDeleted")} · <span className="font-mono">{event.rule_id}</span>
							</div>
						) : (
							<Button asChild variant="link" size="sm" className="h-auto px-0" data-testid="alert-event-detail-rule-link">
								<Link to="/workspace/alerting/$ruleId" params={{ ruleId: event.rule_id }}>
									<BellRing className="mr-1 h-3 w-3" /> {event.rule_name}
								</Link>
							</Button>
						)}
						{event.rule_id && (
							<Button asChild variant="link" size="sm" className="block h-auto px-0 text-xs">
								<Link to="/workspace/alerting/events" search={{ rule_id: event.rule_id }}>
									{t("eventDetail_viewRuleEvents")} →
								</Link>
							</Button>
						)}
					</CardContent>
				</Card>
			</div>

			<Card>
				<CardHeader>
					<CardTitle className="text-base">{t("eventDetail_message")}</CardTitle>
				</CardHeader>
				<CardContent className="space-y-2">
					<p className="text-sm break-words" data-testid="alert-event-detail-message">
						{localizedMessage}
					</p>
					{rawMessage && rawMessage !== localizedMessage && (
						<div className="text-muted-foreground text-xs">
							<span>{t("eventDetail_rawMessage")}: </span>
							<span className="font-mono break-words" data-testid="alert-event-detail-raw-message" title={rawMessage}>
								{rawMessage}
							</span>
						</div>
					)}
				</CardContent>
			</Card>

			<Card data-testid="alert-event-detail-timeline">
				<CardHeader>
					<CardTitle className="flex items-center gap-2 text-base">
						<Clock className="h-4 w-4" />
						{t("eventDetail_recovery")}
					</CardTitle>
					<CardDescription>{t("timezoneNote")}</CardDescription>
				</CardHeader>
				<CardContent className="grid grid-cols-1 gap-4 text-sm sm:grid-cols-3">
					<div>
						<p className="text-muted-foreground text-xs">{t("eventDetail_triggered")}</p>
						<p data-testid="alert-event-detail-triggered">{new Date(event.triggered_at).toLocaleString()}</p>
					</div>
					<div>
						<p className="text-muted-foreground text-xs">{t("eventDetail_resolved")}</p>
						<p data-testid="alert-event-detail-resolved">
							{event.resolved_at ? new Date(event.resolved_at).toLocaleString() : t("eventDetail_stillFiring")}
						</p>
					</div>
					<div>
						<p className="text-muted-foreground text-xs">{t("eventDetail_duration")}</p>
						<p data-testid="alert-event-detail-duration">
							{event.resolved_at ? formatDuration(event.triggered_at, event.resolved_at, t) : "—"}
						</p>
					</div>
				</CardContent>
			</Card>

			<Card data-testid="alert-event-detail-operations">
				<CardHeader>
					<CardTitle className="flex items-center gap-2 text-base">
						<ShieldCheck className="h-4 w-4" />
						{t("ops_title")}
					</CardTitle>
					<CardDescription>{t("ops_note")}</CardDescription>
				</CardHeader>
				<CardContent className="space-y-4">
					<div className="grid grid-cols-1 gap-4 text-sm sm:grid-cols-3">
						<div>
							<p className="text-muted-foreground text-xs">{t("ops_acknowledgedAt")}</p>
							<p data-testid="alert-event-detail-ack-at">
								{event.acknowledged_at ? new Date(event.acknowledged_at).toLocaleString() : t("ack_unacknowledged")}
							</p>
						</div>
						<div>
							<p className="text-muted-foreground text-xs">{t("ops_acknowledgedBy")}</p>
							<p data-testid="alert-event-detail-ack-by">
								{event.acknowledged_by_user_id ? `${event.acknowledged_by_user_id} (${event.acknowledged_by_type || "—"})` : "—"}
							</p>
						</div>
						<div>
							<p className="text-muted-foreground text-xs">{t("ops_silencedUntil")}</p>
							<p data-testid="alert-event-detail-silenced-until">
								{event.silenced_until ? new Date(event.silenced_until).toLocaleString() : "—"}
							</p>
						</div>
					</div>
					<div className="flex flex-wrap items-center gap-2">
						<Button
							variant="outline"
							size="sm"
							onClick={() => void onAck()}
							disabled={!!event.acknowledged_at || isAcking}
							data-testid="alert-event-detail-ack"
						>
							<ShieldCheck className="mr-1 h-3 w-3" /> {t("ack_action")}
						</Button>
						<Select value={silenceDuration} onValueChange={setSilenceDuration}>
							<SelectTrigger className="w-36" data-testid="alert-event-detail-silence-duration">
								<SelectValue />
							</SelectTrigger>
							<SelectContent>
								<SelectItem value="3600">{t("silence_duration_1h")}</SelectItem>
								<SelectItem value="86400">{t("silence_duration_24h")}</SelectItem>
								<SelectItem value="604800">{t("silence_duration_7d")}</SelectItem>
							</SelectContent>
						</Select>
						<Button
							variant="outline"
							size="sm"
							onClick={() => void onSilence()}
							isLoading={isSilencing}
							data-testid="alert-event-detail-silence"
						>
							<VolumeX className="mr-1 h-3 w-3" /> {t("silence_action")}
						</Button>
					</div>
				</CardContent>
			</Card>

			<Card data-testid="alert-event-detail-delivery">
				<CardHeader>
					<CardTitle className="flex items-center gap-2 text-base">
						<Send className="h-4 w-4" />
						{t("eventDetail_delivery")}
					</CardTitle>
					<CardDescription>{t("eventDetail_deliveryNote")}</CardDescription>
				</CardHeader>
				<CardContent className="space-y-3">
					<div className="flex flex-wrap items-center gap-2 text-sm">
						<span className="text-muted-foreground text-xs">{t("col_delivery_status")}</span>
						<Badge variant={deliveryStatusVariant(event.delivery_status)} data-testid="alert-event-detail-delivery-status">
							{t(`delivery_${event.delivery_status}`)}
						</Badge>
						{event.delivery_summary && (
							<span className="text-muted-foreground text-xs">
								{t("eventDetail_deliverySummary")}: {event.delivery_summary}
							</span>
						)}
					</div>
					<div className="space-y-1 text-xs">
						<p className="text-muted-foreground">{t("eventDetail_channels")}</p>
						<EventDeliveryResults event={event} t={t} testIdPrefix="alert-event-detail" />
					</div>
					<div className="space-y-1 border-t pt-3 text-xs" data-testid="alert-event-detail-external-deliveries">
						<p className="text-muted-foreground">{t("eventDetail_externalDeliveries")}</p>
						<p className="text-muted-foreground">{t("eventDetail_externalDeliveriesNote")}</p>
						{(event.external_deliveries ?? []).length === 0 ? (
							<p className="text-muted-foreground" data-testid="alert-event-detail-external-deliveries-empty">
								{t("eventDetail_externalDeliveriesEmpty")}
							</p>
						) : (
							<div className="space-y-2">
								{(event.external_deliveries ?? []).map((delivery) => (
									<div
										key={delivery.id}
										className="flex flex-col gap-0.5"
										data-testid={`alert-event-detail-external-delivery-${delivery.id}`}
									>
										<div className="flex flex-wrap items-center gap-1">
											<span className="font-medium uppercase">{delivery.channel}</span>
											{delivery.recipient && <span className="text-muted-foreground">{delivery.recipient}</span>}
											<Badge
												variant={
													delivery.status === "sent"
														? "default"
														: delivery.status === "failed"
															? "destructive"
															: delivery.status === "queued"
																? "secondary"
																: "outline"
												}
											>
												{["queued", "sent", "failed", "disabled"].includes(delivery.status)
													? t(`externalDeliveryStatus_${delivery.status}`)
													: delivery.status}
											</Badge>
											<span className="text-muted-foreground">{t("externalDeliveryAttempts", { count: delivery.attempts })}</span>
										</div>
										{delivery.last_error && <span className="text-destructive break-words">{delivery.last_error}</span>}
									</div>
								))}
							</div>
						)}
					</div>
				</CardContent>
			</Card>
		</div>
	);
}