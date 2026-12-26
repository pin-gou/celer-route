import { SecretVar, WEBHOOK_EVENT_VALUES } from "./schemas";

// Wire shapes for the /api/webhooks admin API.

export type WebhookEvent = (typeof WEBHOOK_EVENT_VALUES)[number];

export interface WebhookEventMeta {
	value: WebhookEvent;
	// Static English fallbacks; UI renders the localized i18n key first.
	label: string;
	description: string;
	labelKey: string;
	descriptionKey: string;
}

export const WEBHOOK_EVENTS: WebhookEventMeta[] = [
	{
		value: "async_job.completed",
		label: "Async job completed",
		description: "An async inference job finished successfully.",
		labelKey: "events.async_job_completed.label",
		descriptionKey: "events.async_job_completed.description",
	},
	{
		value: "async_job.failed",
		label: "Async job failed",
		description: "An async inference job reached a terminal failure.",
		labelKey: "events.async_job_failed.label",
		descriptionKey: "events.async_job_failed.description",
	},
	{
		value: "alert.budget_threshold",
		label: "Alert: budget threshold",
		description: "A soft-threshold budget alert rule fired.",
		labelKey: "events.alert_budget_threshold.label",
		descriptionKey: "events.alert_budget_threshold.description",
	},
	{
		value: "alert.spend_rate",
		label: "Alert: spend rate",
		description: "A spend-rate alert rule fired.",
		labelKey: "events.alert_spend_rate.label",
		descriptionKey: "events.alert_spend_rate.description",
	},
	{
		value: "alert.error_rate",
		label: "Alert: error rate",
		description: "An error-rate alert rule fired.",
		labelKey: "events.alert_error_rate.label",
		descriptionKey: "events.alert_error_rate.description",
	},
	{
		value: "alert.rate_limit_rate",
		label: "Alert: rate limit rate",
		description: "A 429/rate-limit-rate alert rule fired.",
		labelKey: "events.alert_rate_limit_rate.label",
		descriptionKey: "events.alert_rate_limit_rate.description",
	},
	{
		value: "alert.latency_p95",
		label: "Alert: latency p95",
		description: "A latency p95 alert rule fired.",
		labelKey: "events.alert_latency_p95.label",
		descriptionKey: "events.alert_latency_p95.description",
	},
	{
		value: "budget.exceeded",
		label: "Budget exceeded (hard limit)",
		description: "A budget hard limit returned 402; delivered once per cooldown window.",
		labelKey: "events.budget_exceeded.label",
		descriptionKey: "events.budget_exceeded.description",
	},
];

export const ALERT_WEBHOOK_EVENTS: WebhookEvent[] = [
	"alert.budget_threshold",
	"alert.spend_rate",
	"alert.error_rate",
	"alert.rate_limit_rate",
	"alert.latency_p95",
	"budget.exceeded",
];

export function isAlertWebhookEvent(event: WebhookEvent): boolean {
	return ALERT_WEBHOOK_EVENTS.includes(event);
}

export function webhookEventMeta(event: WebhookEvent): WebhookEventMeta | undefined {
	return WEBHOOK_EVENTS.find((meta) => meta.value === event);
}

export interface WebhookEndpoint {
	id: string;
	name: string;
	url: string;
	events: WebhookEvent[];
	headers?: Record<string, SecretVar>;
	include_response: boolean;
	allow_private_network: boolean;
	disabled: boolean;
	// Delivery tuning knobs; 0 or absent means the delivery worker default
	// (see WEBHOOK_TUNING_DEFAULTS).
	max_retries?: number;
	retry_backoff_initial_seconds?: number;
	retry_backoff_max_seconds?: number;
	attempt_timeout_seconds?: number;
	max_response_payload_kbs?: number;
	max_concurrent_deliveries?: number;
	consecutive_failures: number;
	last_success_at?: string;
	last_failure_at?: string;
	created_at: string;
	updated_at: string;
}

// PUT replaces the endpoint's full caller-editable state — omitted fields are
// cleared server-side, so every field is required here.
export interface WebhookEndpointRequest {
	name: string;
	url: string;
	events: WebhookEvent[];
	headers: Record<string, SecretVar>;
	include_response: boolean;
	allow_private_network: boolean;
	disabled: boolean;
	max_retries: number;
	retry_backoff_initial_seconds: number;
	retry_backoff_max_seconds: number;
	attempt_timeout_seconds: number;
	max_response_payload_kbs: number;
	max_concurrent_deliveries: number;
}

export interface GetWebhookEndpointsParams {
	search?: string;
	events?: WebhookEvent[]; // subscribed to any of these, OR semantics
	disabled?: boolean;
	limit?: number;
	offset?: number;
}

export interface GetWebhookEndpointsResponse {
	endpoints: WebhookEndpoint[];
	count: number;
	total_count: number;
	limit: number;
	offset: number;
}

// Returned by create and rotate-secret; the signing secret appears exactly
// once in these responses and can never be read back afterwards.
export interface WebhookSecretResponse {
	endpoint: WebhookEndpoint;
	secret: string;
}

export interface TestWebhookEndpointResponse {
	delivered: boolean;
	receiver_status_code?: number;
	error?: string;
}

export type WebhookDeliveryOutcome = "delivered" | "retryable_failure" | "permanent_failure" | "exhausted";

export interface WebhookDelivery {
	id: string;
	webhook_id: string;
	endpoint_id: string;
	async_job_id: string;
	request_id?: string;
	event: WebhookEvent;
	attempt_no: number;
	outcome: WebhookDeliveryOutcome;
	status_code?: number;
	error?: string;
	created_at: string;
	expires_at?: string;
}

export interface GetWebhookDeliveriesParams {
	endpointId: string;
	limit?: number;
	offset?: number;
}

export interface GetWebhookDeliveriesResponse {
	deliveries: WebhookDelivery[];
	pagination: {
		limit: number;
		offset: number;
		total_count: number;
	};
}

export interface RedeliverWebhookResponse {
	status: string;
	webhook_id: string;
}

// Delivery worker defaults, shown as placeholders for unset (0) knobs.
export const WEBHOOK_TUNING_DEFAULTS = {
	max_retries: 4,
	retry_backoff_initial_seconds: 30,
	retry_backoff_max_seconds: 1800,
	attempt_timeout_seconds: 10,
	max_response_payload_kbs: 256,
	max_concurrent_deliveries: 10,
} as const;