import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { RbacOperation, RbacResource, useRbac } from "@/lib/rbac";
import {
	type ExternalNotificationChannel,
	type ExternalNotificationDeliveryStatus,
	type NotificationChannelStatus,
	type NotificationChannelTestResponse,
	getErrorMessage,
	useGetNotificationChannelsStatusQuery,
	useListNotificationDeliveriesQuery,
	useTestNotificationChannelMutation,
} from "@/lib/store";
import { BellRing, Clock, Mail, MessageSquare, RefreshCw, Send } from "lucide-react";
import { useMemo, useState } from "react";
import { useTranslation } from "react-i18next";
import { toast } from "sonner";

const PAGE_SIZE = 20;

function channelStatusVariant(status: string | undefined) {
	switch (status) {
		case "enabled":
			return "default" as const;
		case "not_configured":
			return "secondary" as const;
		default:
			return "outline" as const;
	}
}

function deliveryStatusVariant(status: string | undefined) {
	switch (status) {
		case "sent":
			return "default" as const;
		case "failed":
			return "destructive" as const;
		case "queued":
			return "secondary" as const;
		default:
			return "outline" as const;
	}
}

function channelStatusLabel(status: string | undefined, t: (key: string) => string) {
	switch (status) {
		case "enabled":
			return t("notificationChannels.statusEnabled");
		case "not_configured":
			return t("notificationChannels.statusNotConfigured");
		default:
			return t("notificationChannels.statusDisabled");
	}
}

function deliveryStatusLabel(status: string | undefined, t: (key: string) => string) {
	switch (status) {
		case "sent":
			return t("notificationChannels.statusSent");
		case "failed":
			return t("notificationChannels.statusFailed");
		case "queued":
			return t("notificationChannels.statusQueued");
		default:
			return t("notificationChannels.statusDisabled");
	}
}

function testResultLabel(status: string | undefined, t: (key: string) => string) {
	switch (status) {
		case "sent":
			return t("notificationChannels.testResultSent");
		case "failed":
			return t("notificationChannels.testResultFailed");
		case "disabled":
			return t("notificationChannels.testResultDisabled");
		case "not_configured":
			return t("notificationChannels.testResultNotConfigured");
		default:
			return status ?? "—";
	}
}

function transactionalReasonLabel(reason: string | undefined, t: (key: string) => string) {
	switch (reason) {
		case "smtp_disabled":
			return t("notificationChannels.reason_smtp_disabled");
		case "transactional_disabled":
			return t("notificationChannels.reason_transactional_disabled");
		case "smtp_not_configured":
			return t("notificationChannels.reason_smtp_not_configured");
		case "public_base_url_missing":
			return t("notificationChannels.reason_public_base_url_missing");
		case "public_base_url_invalid":
			return t("notificationChannels.reason_public_base_url_invalid");
		default:
			return reason ?? "";
	}
}

function formatTimestamp(value: string | null | undefined) {
	if (!value) return "—";
	const date = new Date(value);
	if (!Number.isFinite(date.getTime())) return value;
	return date.toLocaleString();
}

export default function NotificationChannelsView() {
	const { t } = useTranslation("config");
	const hasSettingsUpdateAccess = useRbac(RbacResource.Settings, RbacOperation.Update);
	const {
		data: statusData,
		isLoading: statusLoading,
		isError: statusError,
		refetch: refetchStatus,
	} = useGetNotificationChannelsStatusQuery();
	const [testChannel, { isLoading: isTesting }] = useTestNotificationChannelMutation();
	const [channelFilter, setChannelFilter] = useState<"all" | ExternalNotificationChannel>("all");
	const [statusFilter, setStatusFilter] = useState<"all" | ExternalNotificationDeliveryStatus>("all");
	const [eventTypeFilter, setEventTypeFilter] = useState<string>("all");
	const [offset, setOffset] = useState(0);
	const [testResults, setTestResults] = useState<Record<string, NotificationChannelTestResponse>>({});

	const deliveryParams = useMemo(
		() => ({
			channel: channelFilter === "all" ? undefined : channelFilter,
			status: statusFilter === "all" ? undefined : statusFilter,
			event_type: eventTypeFilter === "all" ? undefined : eventTypeFilter,
			limit: PAGE_SIZE,
			offset,
		}),
		[channelFilter, statusFilter, eventTypeFilter, offset],
	);
	const {
		data: deliveriesData,
		isLoading: deliveriesLoading,
		isError: deliveriesError,
		refetch: refetchDeliveries,
	} = useListNotificationDeliveriesQuery(deliveryParams);

	const channels = useMemo(() => {
		const map = statusData?.channels ?? {};
		return (["smtp", "slack"] as ExternalNotificationChannel[]).map((channel) => ({
			channel,
			status: map[channel],
		}));
	}, [statusData]);
	const transactional = statusData?.transactional;

	const onTest = async (channel: ExternalNotificationChannel) => {
		try {
			const result = await testChannel({ channel }).unwrap();
			setTestResults((prev) => ({ ...prev, [channel]: result }));
			if (result.ok) {
				toast.success(t("notificationChannels.testResultSent"));
			} else if (result.status === "disabled" || result.status === "not_configured") {
				toast.info(testResultLabel(result.status, t));
			} else {
				toast.error(t("notificationChannels.testResultFailed"));
			}
		} catch (error) {
			toast.error(getErrorMessage(error));
		}
	};

	const total = deliveriesData?.total ?? 0;
	const deliveries = deliveriesData?.deliveries ?? [];
	const from = total === 0 ? 0 : offset + 1;
	const to = Math.min(offset + PAGE_SIZE, total);

	const renderChannelCard = (channel: ExternalNotificationChannel, status: NotificationChannelStatus | undefined) => {
		const isSmtp = channel === "smtp";
		const result = testResults[channel];
		const statusValue = status?.status ?? "disabled";
		return (
			<Card key={channel} data-testid={`notification-channel-card-${channel}`}>
				<CardHeader className="flex flex-row items-start justify-between gap-3">
					<div>
						<CardTitle className="flex items-center gap-2 text-base">
							{isSmtp ? <Mail className="h-4 w-4" /> : <MessageSquare className="h-4 w-4" />}
							{isSmtp ? t("notificationChannels.channelSmtp") : t("notificationChannels.channelSlack")}
						</CardTitle>
						<CardDescription>{isSmtp ? t("notificationChannels.smtpDesc") : t("notificationChannels.slackDesc")}</CardDescription>
					</div>
					<Badge variant={channelStatusVariant(statusValue)} data-testid={`notification-channel-status-${channel}`}>
						{channelStatusLabel(statusValue, t)}
					</Badge>
				</CardHeader>
				<CardContent className="space-y-4 text-sm">
					<div className="grid grid-cols-2 gap-2">
						<div>
							<p className="text-muted-foreground text-xs">{t("notificationChannels.enabledLabel")}</p>
							<p data-testid={`notification-channel-enabled-${channel}`}>
								{status?.enabled ? t("notificationChannels.yes") : t("notificationChannels.no")}
							</p>
						</div>
						<div>
							<p className="text-muted-foreground text-xs">{t("notificationChannels.configuredLabel")}</p>
							<p data-testid={`notification-channel-configured-${channel}`}>
								{status?.configured ? t("notificationChannels.yes") : t("notificationChannels.no")}
							</p>
						</div>
						<div>
							<p className="text-muted-foreground text-xs">{t("notificationChannels.credentialSourceLabel")}</p>
							<p data-testid={`notification-channel-source-${channel}`}>
								{status?.credential_source
									? t(`notificationChannels.source_${status.credential_source}`)
									: t("notificationChannels.source_none")}
							</p>
						</div>
						<div>
							<p className="text-muted-foreground text-xs">
								{isSmtp ? t("notificationChannels.tlsModeLabel") : t("notificationChannels.slackChannelLabel")}
							</p>
							<p data-testid={`notification-channel-detail-${channel}`}>
								{isSmtp
									? (status?.tls_mode ?? "starttls")
									: status?.channel_configured
										? t("notificationChannels.configuredLabel")
										: t("notificationChannels.notSet")}
							</p>
						</div>
					</div>
					{isSmtp && (
						<div className="text-muted-foreground text-xs" data-testid="notification-channel-smtp-recipient-count">
							{t("notificationChannels.adminRecipientsLabel")}: {status?.admin_recipients_count ?? 0}
						</div>
					)}
					<div>
						<p className="text-muted-foreground text-xs">{t("notificationChannels.lastDeliveryLabel")}</p>
						{status?.last_delivery ? (
							<div className="mt-1 flex flex-wrap items-center gap-2" data-testid={`notification-channel-last-delivery-${channel}`}>
								<Badge variant={deliveryStatusVariant(status.last_delivery.status)}>
									{deliveryStatusLabel(status.last_delivery.status, t)}
								</Badge>
								<span className="text-muted-foreground text-xs">{formatTimestamp(status.last_delivery.updated_at)}</span>
								{status.last_delivery.last_error && (
									<span className="text-destructive text-xs break-words">{status.last_delivery.last_error}</span>
								)}
							</div>
						) : (
							<p className="text-muted-foreground text-xs" data-testid={`notification-channel-last-delivery-none-${channel}`}>
								{t("notificationChannels.noDeliveriesYet")}
							</p>
						)}
					</div>
					<div className="flex flex-wrap items-center gap-2">
						<Button
							variant="outline"
							size="sm"
							onClick={() => void onTest(channel)}
							disabled={!hasSettingsUpdateAccess || isTesting}
							data-testid={`notification-channel-test-${channel}`}
						>
							<Send className="mr-1 h-3 w-3" /> {t("notificationChannels.testSend")}
						</Button>
						{!hasSettingsUpdateAccess && (
							<span className="text-muted-foreground text-xs">{t("notificationChannels.testNoPermission")}</span>
						)}
					</div>
					{result && (
						<Alert
							variant={result.ok ? "default" : result.status === "failed" ? "destructive" : "default"}
							data-testid={`notification-channel-test-result-${channel}`}
						>
							<AlertTitle className="flex items-center gap-2 text-sm">
								<Badge variant={result.ok ? "default" : result.status === "failed" ? "destructive" : "secondary"}>
									{testResultLabel(result.status, t)}
								</Badge>
								{result.recipient_count !== undefined && (
									<span className="text-muted-foreground text-xs">
										{t("notificationChannels.recipientCount", { count: result.recipient_count })}
									</span>
								)}
							</AlertTitle>
							{result.error && <AlertDescription className="text-xs break-words">{result.error}</AlertDescription>}
						</Alert>
					)}
				</CardContent>
			</Card>
		);
	};

	return (
		<div className="space-y-6 p-6" data-testid="notification-channels-view">
			<header className="flex flex-wrap items-start justify-between gap-3">
				<div>
					<h1 className="text-foreground flex items-center gap-2 text-2xl font-semibold">
						<BellRing className="h-6 w-6" /> {t("notificationChannels.title")}
					</h1>
					<p className="text-muted-foreground mt-1 text-sm">{t("notificationChannels.description")}</p>
				</div>
				<Button
					variant="outline"
					size="sm"
					onClick={() => {
						void refetchStatus();
						void refetchDeliveries();
					}}
					data-testid="notification-channels-refresh"
				>
					<RefreshCw className="mr-1 h-3 w-3" /> {t("notificationChannels.refresh")}
				</Button>
			</header>

			<Alert data-testid="notification-channels-default-disabled">
				<AlertTitle>{t("notificationChannels.defaultDisabledTitle")}</AlertTitle>
				<AlertDescription>{t("notificationChannels.defaultDisabledDesc")}</AlertDescription>
			</Alert>
			<Alert data-testid="notification-channels-config-note">
				<AlertTitle>{t("notificationChannels.configSourceTitle")}</AlertTitle>
				<AlertDescription>{t("notificationChannels.configSourceNote")}</AlertDescription>
			</Alert>

			{statusError && (
				<Alert variant="destructive" data-testid="notification-channels-status-error">
					<AlertTitle>{t("notificationChannels.statusLoadFailed")}</AlertTitle>
					<AlertDescription>{t("notificationChannels.statusLoadFailedDesc")}</AlertDescription>
				</Alert>
			)}

			<div className="grid grid-cols-1 gap-4 lg:grid-cols-2">
				{channels.map(({ channel, status }) =>
					statusLoading && !statusData ? (
						<Card key={channel} data-testid={`notification-channel-card-loading-${channel}`}>
							<CardContent className="text-muted-foreground p-6 text-sm">{t("common:state.loading")}</CardContent>
						</Card>
					) : (
						renderChannelCard(channel, status)
					),
				)}
			</div>

			<Card data-testid="notification-transactional-card">
				<CardHeader className="flex flex-row items-start justify-between gap-3">
					<div>
						<CardTitle className="flex items-center gap-2 text-base">
							<Mail className="h-4 w-4" /> {t("notificationChannels.transactionalTitle")}
						</CardTitle>
						<CardDescription>{t("notificationChannels.transactionalDescription")}</CardDescription>
					</div>
					<Badge variant={channelStatusVariant(transactional?.status)} data-testid="notification-transactional-status">
						{channelStatusLabel(transactional?.status, t)}
					</Badge>
				</CardHeader>
				<CardContent className="space-y-3 text-sm">
					<div className="grid grid-cols-2 gap-2 md:grid-cols-4">
						<div>
							<p className="text-muted-foreground text-xs">{t("notificationChannels.transactionalStatusLabel")}</p>
							<p data-testid="notification-transactional-status-value">{channelStatusLabel(transactional?.status, t)}</p>
						</div>
						<div>
							<p className="text-muted-foreground text-xs">{t("notificationChannels.publicBaseURLLabel")}</p>
							<p data-testid="notification-transactional-base-url">
								{transactional?.public_base_url_configured
									? t("notificationChannels.publicBaseURLConfigured")
									: t("notificationChannels.publicBaseURLNotConfigured")}
							</p>
						</div>
						<div>
							<p className="text-muted-foreground text-xs">{t("notificationChannels.publicBaseURLHostLabel")}</p>
							<p data-testid="notification-transactional-base-url-host" className="font-mono text-xs">
								{transactional?.public_base_url_host || "—"}
							</p>
						</div>
						<div>
							<p className="text-muted-foreground text-xs">{t("notificationChannels.transactionalReasonLabel")}</p>
							<p data-testid="notification-transactional-reason">
								{transactional?.reason ? transactionalReasonLabel(transactional.reason, t) : "—"}
							</p>
						</div>
					</div>
					<p className="text-muted-foreground text-xs" data-testid="notification-transactional-base-url-note">
						{t("notificationChannels.publicBaseURLNote")}
					</p>
				</CardContent>
			</Card>

			<Card data-testid="notification-deliveries-card">
				<CardHeader>
					<CardTitle className="flex items-center gap-2 text-base">
						<Clock className="h-4 w-4" /> {t("notificationChannels.deliveriesTitle")}
					</CardTitle>
					<CardDescription>{t("notificationChannels.deliveriesDescription")}</CardDescription>
				</CardHeader>
				<CardContent className="space-y-4">
					<div className="flex flex-wrap items-center gap-2">
						<Select
							value={channelFilter}
							onValueChange={(value) => {
								setChannelFilter(value as "all" | ExternalNotificationChannel);
								setOffset(0);
							}}
						>
							<SelectTrigger className="w-40" data-testid="notification-deliveries-channel-filter">
								<SelectValue />
							</SelectTrigger>
							<SelectContent>
								<SelectItem value="all">{t("notificationChannels.allChannels")}</SelectItem>
								<SelectItem value="smtp">{t("notificationChannels.channelSmtp")}</SelectItem>
								<SelectItem value="slack">{t("notificationChannels.channelSlack")}</SelectItem>
							</SelectContent>
						</Select>
						<Select
							value={statusFilter}
							onValueChange={(value) => {
								setStatusFilter(value as "all" | ExternalNotificationDeliveryStatus);
								setOffset(0);
							}}
						>
							<SelectTrigger className="w-40" data-testid="notification-deliveries-status-filter">
								<SelectValue />
							</SelectTrigger>
							<SelectContent>
								<SelectItem value="all">{t("notificationChannels.allStatuses")}</SelectItem>
								<SelectItem value="queued">{t("notificationChannels.statusQueued")}</SelectItem>
								<SelectItem value="sent">{t("notificationChannels.statusSent")}</SelectItem>
								<SelectItem value="failed">{t("notificationChannels.statusFailed")}</SelectItem>
								<SelectItem value="disabled">{t("notificationChannels.statusDisabled")}</SelectItem>
							</SelectContent>
						</Select>
						<Select
							value={eventTypeFilter}
							onValueChange={(value) => {
								setEventTypeFilter(value);
								setOffset(0);
							}}
						>
							<SelectTrigger className="w-48" data-testid="notification-deliveries-event-filter">
								<SelectValue />
							</SelectTrigger>
							<SelectContent>
								<SelectItem value="all">{t("notificationChannels.allEventTypes")}</SelectItem>
								<SelectItem value="invitation.team_invite">{t("notificationChannels.eventInvitationTeamInvite")}</SelectItem>
								<SelectItem value="invitation.password_reset">{t("notificationChannels.eventInvitationPasswordReset")}</SelectItem>
								<SelectItem value="invitation.reminder">{t("notificationChannels.eventInvitationReminder")}</SelectItem>
								<SelectItem value="test">{t("notificationChannels.eventTest")}</SelectItem>
								<SelectItem value="alert.budget_threshold">{t("notificationChannels.eventAlert")} · alert.budget_threshold</SelectItem>
								<SelectItem value="alert.spend_rate">{t("notificationChannels.eventAlert")} · alert.spend_rate</SelectItem>
								<SelectItem value="alert.error_rate">{t("notificationChannels.eventAlert")} · alert.error_rate</SelectItem>
								<SelectItem value="alert.rate_limit_rate">{t("notificationChannels.eventAlert")} · alert.rate_limit_rate</SelectItem>
								<SelectItem value="alert.latency_p95">{t("notificationChannels.eventAlert")} · alert.latency_p95</SelectItem>
								<SelectItem value="budget.exceeded">{t("notificationChannels.eventAlert")} · budget.exceeded</SelectItem>
							</SelectContent>
						</Select>
					</div>

					{deliveriesError ? (
						<Alert variant="destructive" data-testid="notification-deliveries-error">
							<AlertTitle>{t("notificationChannels.deliveriesLoadFailed")}</AlertTitle>
							<AlertDescription>{t("notificationChannels.deliveriesLoadFailedDesc")}</AlertDescription>
						</Alert>
					) : deliveriesLoading && deliveries.length === 0 ? (
						<div className="text-muted-foreground py-8 text-center text-sm" data-testid="notification-deliveries-loading">
							{t("common:state.loading")}
						</div>
					) : deliveries.length === 0 ? (
						<div className="text-muted-foreground py-8 text-center text-sm" data-testid="notification-deliveries-empty">
							{t("notificationChannels.emptyDeliveries")}
						</div>
					) : (
						<div className="overflow-x-auto">
							<Table data-testid="notification-deliveries-table">
								<TableHeader>
									<TableRow>
										<TableHead>{t("notificationChannels.colCreated")}</TableHead>
										<TableHead>{t("notificationChannels.colChannel")}</TableHead>
										<TableHead>{t("notificationChannels.colEvent")}</TableHead>
										<TableHead>{t("notificationChannels.colRecipient")}</TableHead>
										<TableHead>{t("notificationChannels.colStatus")}</TableHead>
										<TableHead>{t("notificationChannels.colAttempts")}</TableHead>
										<TableHead>{t("notificationChannels.colLastError")}</TableHead>
									</TableRow>
								</TableHeader>
								<TableBody>
									{deliveries.map((delivery) => (
										<TableRow key={delivery.id} data-testid={`notification-delivery-row-${delivery.id}`}>
											<TableCell className="text-xs whitespace-nowrap">{formatTimestamp(delivery.created_at)}</TableCell>
											<TableCell className="text-xs">{delivery.channel}</TableCell>
											<TableCell className="text-xs">
												<div>{delivery.event_type || "—"}</div>
												{delivery.transactional && (
													<Badge variant="outline" className="mt-1" data-testid={`notification-delivery-transactional-${delivery.id}`}>
														{t("notificationChannels.transactionalBadge")}
													</Badge>
												)}
												{delivery.event_id && <div className="text-muted-foreground font-mono">{delivery.event_id}</div>}
											</TableCell>
											<TableCell className="max-w-[220px] truncate text-xs" title={delivery.recipient}>
												{delivery.recipient || "—"}
											</TableCell>
											<TableCell>
												<Badge variant={deliveryStatusVariant(delivery.status)}>{deliveryStatusLabel(delivery.status, t)}</Badge>
											</TableCell>
											<TableCell className="text-xs">{delivery.attempts}</TableCell>
											<TableCell className="max-w-[320px] text-xs break-words">
												{delivery.last_error ? (
													<span className="text-destructive">{delivery.last_error}</span>
												) : (
													<span className="text-muted-foreground">—</span>
												)}
												{delivery.next_retry_at && (
													<div className="text-muted-foreground">
														{t("notificationChannels.nextRetryAt", { time: formatTimestamp(delivery.next_retry_at) })}
													</div>
												)}
											</TableCell>
										</TableRow>
									))}
								</TableBody>
							</Table>
						</div>
					)}

					<div className="flex flex-wrap items-center justify-between gap-2">
						<span className="text-muted-foreground text-xs" data-testid="notification-deliveries-pagination-summary">
							{t("notificationChannels.paginationSummary", { from, to, total })}
						</span>
						<div className="flex items-center gap-2">
							<Button
								variant="outline"
								size="sm"
								disabled={offset === 0}
								onClick={() => setOffset((prev) => Math.max(0, prev - PAGE_SIZE))}
								data-testid="notification-deliveries-prev"
							>
								{t("notificationChannels.prevPage")}
							</Button>
							<Button
								variant="outline"
								size="sm"
								disabled={offset + PAGE_SIZE >= total}
								onClick={() => setOffset((prev) => prev + PAGE_SIZE)}
								data-testid="notification-deliveries-next"
							>
								{t("notificationChannels.nextPage")}
							</Button>
						</div>
					</div>
				</CardContent>
			</Card>
		</div>
	);
}