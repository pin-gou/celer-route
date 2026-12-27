import { baseApi } from "./baseApi";

// Admin external notification channels (P4b2): SMTP email + Slack incoming
// webhook. Config is config.json-only; the API exposes sanitized status, real
// test-send results, and delivery history (never credentials or full URLs).

export type ExternalNotificationChannel = "smtp" | "slack";
export type ExternalNotificationDeliveryStatus = "queued" | "sent" | "failed" | "disabled";
export type TransactionalEmailDeliveryStatus = "queued" | "sent" | "failed" | "disabled" | "not_configured" | "not_sent";
export type NotificationChannelOperationalStatus = "disabled" | "not_configured" | "enabled" | string;
export type NotificationChannelTestStatus = "sent" | "failed" | "disabled" | "not_configured" | string;

export interface NotificationChannelDeliverySummary {
	id: string;
	channel: ExternalNotificationChannel | string;
	event_type: string;
	status: ExternalNotificationDeliveryStatus | string;
	attempts: number;
	last_error?: string;
	next_retry_at?: string;
	sent_at?: string;
	updated_at: string;
}

export interface NotificationChannelStatus {
	channel: ExternalNotificationChannel | string;
	enabled: boolean;
	configured: boolean;
	status: NotificationChannelOperationalStatus;
	credential_source?: string;
	last_delivery?: NotificationChannelDeliverySummary;
	tls_mode?: string;
	from_configured?: boolean;
	username_configured?: boolean;
	password_configured?: boolean;
	admin_recipients_count?: number;
	webhook_url_configured?: boolean;
	channel_configured?: boolean;
	slack_username_set?: boolean;
}

export interface TransactionalEmailStatus {
	channel: string;
	enabled: boolean;
	configured: boolean;
	status: NotificationChannelOperationalStatus;
	public_base_url_configured: boolean;
	public_base_url_host?: string;
	reason?: string;
}

export interface NotificationChannelsStatusResponse {
	config_source: string;
	config_editable: boolean;
	default_disabled: boolean;
	channels: Record<string, NotificationChannelStatus>;
	transactional?: TransactionalEmailStatus;
}

export interface ExternalNotificationDelivery {
	id: string;
	channel: ExternalNotificationChannel | string;
	event_type: string;
	event_id?: string | null;
	team_id?: string | null;
	recipient: string;
	subject?: string;
	link?: string | null;
	status: ExternalNotificationDeliveryStatus | string;
	attempts: number;
	transactional?: boolean;
	last_error?: string;
	next_retry_at?: string | null;
	sent_at?: string | null;
	created_at: string;
	updated_at: string;
}

export interface NotificationDeliveriesListParams {
	channel?: ExternalNotificationChannel;
	status?: ExternalNotificationDeliveryStatus;
	event_type?: string;
	event_id?: string;
	limit?: number;
	offset?: number;
}

export interface NotificationDeliveriesListResponse {
	deliveries: ExternalNotificationDelivery[];
	total: number;
	limit: number;
	offset: number;
}

export interface NotificationChannelTestResponse {
	channel: ExternalNotificationChannel | string;
	status: NotificationChannelTestStatus;
	ok: boolean;
	error?: string;
	delivery_ids?: string[];
	recipient_count?: number;
}

function deliveriesQueryParams(params?: NotificationDeliveriesListParams): Record<string, string | number> {
	const out: Record<string, string | number> = {};
	if (!params) return out;
	if (params.channel) out.channel = params.channel;
	if (params.status) out.status = params.status;
	if (params.event_type) out.event_type = params.event_type;
	if (params.event_id) out.event_id = params.event_id;
	if (params.limit !== undefined) out.limit = params.limit;
	if (params.offset !== undefined) out.offset = params.offset;
	return out;
}

export const notificationChannelsApi = baseApi.injectEndpoints({
	overrideExisting: false,
	endpoints: (builder) => ({
		getNotificationChannelsStatus: builder.query<NotificationChannelsStatusResponse, void>({
			query: () => ({ url: "/notifications/channels/status", method: "GET" }),
			providesTags: [{ type: "NotificationChannels" as const, id: "STATUS" }],
		}),
		testNotificationChannel: builder.mutation<NotificationChannelTestResponse, { channel: ExternalNotificationChannel }>({
			query: ({ channel }) => ({
				url: "/notifications/channels/test",
				method: "POST",
				body: { channel },
			}),
			invalidatesTags: [
				{ type: "NotificationChannels" as const, id: "STATUS" },
				{ type: "NotificationDeliveries" as const, id: "LIST" },
			],
		}),
		listNotificationDeliveries: builder.query<NotificationDeliveriesListResponse, NotificationDeliveriesListParams | void>({
			query: (params) => ({
				url: "/notifications/deliveries",
				method: "GET",
				params: deliveriesQueryParams(params ?? undefined),
			}),
			providesTags: (result) =>
				result
					? [
							{ type: "NotificationDeliveries" as const, id: "LIST" },
							...result.deliveries.map((d) => ({ type: "NotificationDeliveries" as const, id: d.id })),
						]
					: [{ type: "NotificationDeliveries" as const, id: "LIST" }],
		}),
	}),
});

export const { useGetNotificationChannelsStatusQuery, useTestNotificationChannelMutation, useListNotificationDeliveriesQuery } =
	notificationChannelsApi;