import { baseApi } from "./baseApi";

// Admin alerting surface — wraps transports/celer-route-http/handlers/alerting.go.
// Routes go through /api/alert-rules and /api/alert-events; the same router
// also exposes /api/governance/budgets/{id}/projection and
// /api/alert-rules/snapshot-budgets.
//
// Enum values mirror the backend canonical contract in
// framework/configstore/tables/alertrule.go — do not add UI-only values such
// as draft / gt / lt / eq / slack / smtp here; the backend rejects them.

export type AlertMetric =
	| "budget_usage_percent"
	| "budget_usage_amount"
	| "spend_rate"
	| "error_rate"
	| "rate_limit_rate"
	| "latency_p95_ms";
export type AlertComparison = "gte" | "lte";
export type AlertRuleStatus = "enabled" | "disabled";
export type AlertScope = "global" | "team" | "virtual_key" | "customer" | "user" | "model";
export type AlertChannelType = "webhook";
export type AlertSeverity = "info" | "warning" | "critical";
export type AlertAckActorType = "admin" | "member";

export type AlertWebhookEvent =
	| "alert.budget_threshold"
	| "alert.spend_rate"
	| "alert.error_rate"
	| "alert.rate_limit_rate"
	| "alert.latency_p95"
	| "budget.exceeded";
export type AlertDeliveryStatus = "pending" | "delivered" | "failed" | "skipped";
export type AlertEventState = "firing" | "resolved";

export interface AlertChannel {
	type: AlertChannelType;
	webhook_id: string;
	/**
	 * @deprecated Legacy rows created before channels moved to webhook_id.
	 * Never submitted by the UI; kept optional so older rows still render.
	 */
	target?: string;
}

export interface AlertRule {
	id: string;
	name: string;
	scope_type: AlertScope;
	scope_id: string;
	metric: AlertMetric;
	threshold: number;
	comparison: AlertComparison;
	cooldown_minutes: number;
	status: AlertRuleStatus;
	severity?: AlertSeverity;
	created_by_user_id?: string | null;
	channels: AlertChannel[];
	created_at: string;
	updated_at: string;
	// Additive read-only summary fields returned by the rule list/detail query
	// layer (framework/configstore/alerting_rdb.go). Not sent on write.
	scope_name?: string;
	last_triggered_at?: string;
	last_event_id?: string;
	last_event_delivery_status?: AlertDeliveryStatus;
	last_event_delivery_summary?: string;
	last_event_resolved_at?: string | null;
	cooldown_until?: string;
}

export interface AlertRulesListParams {
	scope_type?: AlertScope;
	scope_id?: string;
	metric?: AlertMetric;
	status?: AlertRuleStatus;
	severity?: AlertSeverity;
	search?: string;
	limit?: number;
	offset?: number;
}

export interface AlertRulesListResponse {
	rules: AlertRule[];
	total: number;
	limit: number;
	offset: number;
}

export interface AlertRuleUpsertRequest {
	name: string;
	scope_type: AlertScope;
	scope_id: string;
	metric: AlertMetric;
	threshold: number;
	comparison: AlertComparison;
	cooldown_minutes: number;
	status: AlertRuleStatus;
	severity: AlertSeverity;
	channels: AlertChannel[];
}

// Mirrors framework/configstore/tables/alert_event.go. The event row stores
// the firing snapshot (event/metric_value/threshold/message/delivery_status)
// plus the recovery timestamp; recovery state is derived from resolved_at.
// rule_name/metric/scope_name/channels/delivery_* are additive read-only
// fields joined by the query layer.
export interface AlertEventChannelSummary {
	type: string;
	webhook_id?: string;
	name?: string;
	disabled?: boolean;
}

export interface AlertEventDeliveryResult {
	webhook_id: string;
	endpoint_id?: string;
	endpoint_name?: string;
	event?: string;
	attempts: number;
	outcome?: string;
	status: "delivered" | "retrying" | "failed" | "exhausted" | string;
	status_code?: number;
	error?: string;
	last_attempt_at?: string;
}

export interface AlertEventExternalDelivery {
	id: string;
	channel: string;
	recipient?: string;
	status: string;
	attempts: number;
	last_error?: string;
	sent_at?: string | null;
	updated_at: string;
}

export interface AlertEvent {
	id: string;
	rule_id: string;
	rule_name?: string;
	rule_deleted?: boolean;
	scope_type: AlertScope;
	scope_id: string;
	scope_name?: string;
	metric?: AlertMetric | string;
	event: string;
	severity?: AlertSeverity;
	metric_value: number;
	threshold: number;
	message: string;
	delivery_status: AlertDeliveryStatus;
	webhook_delivery_id?: string;
	triggered_at: string;
	resolved_at: string | null;
	acknowledged_at?: string | null;
	acknowledged_by_user_id?: string | null;
	acknowledged_by_type?: AlertAckActorType | "";
	silenced_until?: string | null;
	created_at?: string;
	channels?: AlertEventChannelSummary[];
	delivery_results?: AlertEventDeliveryResult[];
	delivery_summary?: string;
	external_deliveries?: AlertEventExternalDelivery[];
}

export interface AlertRuleDetailResponse {
	rule: AlertRule;
	recent_events: AlertEvent[];
}

/** Normalizes GET /api/alert-rules/{id} for both wrapped and legacy flat shapes. */
export function normalizeAlertRuleDetailResponse(raw: unknown): AlertRuleDetailResponse | undefined {
	if (!raw || typeof raw !== "object") return undefined;
	const obj = raw as Record<string, unknown>;
	if (obj.rule && typeof obj.rule === "object") {
		const recent = Array.isArray(obj.recent_events) ? (obj.recent_events as AlertEvent[]) : [];
		return { rule: obj.rule as AlertRule, recent_events: recent };
	}
	return { rule: raw as AlertRule, recent_events: [] };
}

export interface AlertEventsListParams {
	rule_id?: string;
	scope_type?: AlertScope;
	scope_id?: string;
	event?: string;
	/** Backend filter on delivery_status (pending/delivered/failed/skipped). */
	status?: AlertDeliveryStatus;
	/** Additive recovery-state filter; resolved_at is the source of truth. */
	state?: AlertEventState;
	severity?: AlertSeverity;
	acknowledged?: "true" | "false";
	start_time?: string;
	end_time?: string;
	limit?: number;
	offset?: number;
}

export interface AlertEventSilenceRequest {
	duration_seconds?: number;
	duration?: string;
	until?: string;
}

export interface AlertEventsListResponse {
	events: AlertEvent[];
	total: number;
	limit: number;
	offset: number;
}

export interface AlertTestChannelResult {
	webhook_id?: string;
	status?: "delivered" | "failed" | "disabled" | "not_subscribed" | "endpoint_not_found" | string;
	status_code?: number;
	error?: string;
}

export interface AlertTestSummary {
	total: number;
	delivered: number;
	failed: number;
	skipped: number;
	ok: boolean;
}

export interface AlertTestRuleResponse {
	event_id?: string;
	channels: AlertTestChannelResult[];
	summary?: AlertTestSummary;
	warning?: string;
}

export interface SnapshotBudgetsNowResponse {
	status: string;
	job_id: string;
	kind?: string;
}

/** Which webhook event a rule metric delivers; used for endpoint subscription hints. */
export function alertWebhookEventForMetric(metric: AlertMetric): AlertWebhookEvent {
	switch (metric) {
		case "spend_rate":
			return "alert.spend_rate";
		case "error_rate":
			return "alert.error_rate";
		case "rate_limit_rate":
			return "alert.rate_limit_rate";
		case "latency_p95_ms":
			return "alert.latency_p95";
		default:
			return "alert.budget_threshold";
	}
}

export function buildAlertRulesListParams(params?: AlertRulesListParams): Record<string, string | number> {
	const out: Record<string, string | number> = {};
	if (!params) return out;
	if (params.scope_type) out.scope_type = params.scope_type;
	if (params.scope_id) out.scope_id = params.scope_id;
	if (params.metric) out.metric = params.metric;
	if (params.status) out.status = params.status;
	if (params.severity) out.severity = params.severity;
	if (params.search) out.search = params.search;
	if (params.limit !== undefined) out.limit = params.limit;
	if (params.offset !== undefined) out.offset = params.offset;
	return out;
}

export function buildAlertEventsListParams(params?: AlertEventsListParams): Record<string, string | number> {
	const out: Record<string, string | number> = {};
	if (!params) return out;
	if (params.rule_id) out.rule_id = params.rule_id;
	if (params.scope_type) out.scope_type = params.scope_type;
	if (params.scope_id) out.scope_id = params.scope_id;
	if (params.event) out.event = params.event;
	if (params.status) out.status = params.status;
	if (params.state) out.state = params.state;
	if (params.severity) out.severity = params.severity;
	if (params.acknowledged) out.acknowledged = params.acknowledged;
	if (params.start_time) out.start_time = params.start_time;
	if (params.end_time) out.end_time = params.end_time;
	if (params.limit !== undefined) out.limit = params.limit;
	if (params.offset !== undefined) out.offset = params.offset;
	return out;
}

export const alertingApi = baseApi.injectEndpoints({
	overrideExisting: false,
	endpoints: (builder) => ({
		listAlertRules: builder.query<AlertRulesListResponse, AlertRulesListParams | void>({
			query: (params) => ({ url: "/alert-rules", params: buildAlertRulesListParams(params ?? undefined) }),
			providesTags: (result) =>
				result
					? [...result.rules.map((r) => ({ type: "AlertRules" as const, id: r.id })), { type: "AlertRules" as const, id: "LIST" }]
					: [{ type: "AlertRules" as const, id: "LIST" }],
		}),

		getAlertRule: builder.query<AlertRuleDetailResponse, string>({
			query: (id) => ({ url: `/alert-rules/${encodeURIComponent(id)}`, method: "GET" }),
			transformResponse: (response: unknown) =>
				normalizeAlertRuleDetailResponse(response) ?? { rule: response as AlertRule, recent_events: [] },
			providesTags: (_r, _e, id) => [{ type: "AlertRules", id }],
		}),

		createAlertRule: builder.mutation<AlertRule, AlertRuleUpsertRequest>({
			query: (body) => ({ url: "/alert-rules", method: "POST", body }),
			invalidatesTags: [
				{ type: "AlertRules", id: "LIST" },
				{ type: "AlertEvents", id: "LIST" },
			],
		}),

		updateAlertRule: builder.mutation<AlertRule, { id: string; body: AlertRuleUpsertRequest }>({
			query: ({ id, body }) => ({ url: `/alert-rules/${encodeURIComponent(id)}`, method: "PUT", body }),
			invalidatesTags: (_r, _e, { id }) => [
				{ type: "AlertRules", id },
				{ type: "AlertRules", id: "LIST" },
				{ type: "AlertEvents", id: "LIST" },
			],
		}),

		deleteAlertRule: builder.mutation<{ deleted: string }, string>({
			query: (id) => ({ url: `/alert-rules/${encodeURIComponent(id)}`, method: "DELETE" }),
			invalidatesTags: (_r, _e, id) => [
				{ type: "AlertRules", id },
				{ type: "AlertRules", id: "LIST" },
				{ type: "AlertEvents", id: "LIST" },
			],
		}),

		testAlertRule: builder.mutation<AlertTestRuleResponse, string>({
			query: (id) => ({ url: `/alert-rules/${encodeURIComponent(id)}/test`, method: "POST" }),
		}),

		listAlertEvents: builder.query<AlertEventsListResponse, AlertEventsListParams | void>({
			query: (params) => ({ url: "/alert-events", params: buildAlertEventsListParams(params ?? undefined) }),
			providesTags: (result) =>
				result
					? [...result.events.map((e) => ({ type: "AlertEvents" as const, id: e.id })), { type: "AlertEvents" as const, id: "LIST" }]
					: [{ type: "AlertEvents" as const, id: "LIST" }],
		}),

		getAlertEvent: builder.query<AlertEvent, string>({
			query: (id) => ({ url: `/alert-events/${encodeURIComponent(id)}`, method: "GET" }),
			providesTags: (_r, _e, id) => [{ type: "AlertEvents", id }],
		}),

		ackAlertEvent: builder.mutation<AlertEvent, string>({
			query: (id) => ({ url: `/alert-events/${encodeURIComponent(id)}/ack`, method: "POST" }),
			invalidatesTags: (_r, _e, id) => [
				{ type: "AlertEvents", id },
				{ type: "AlertEvents", id: "LIST" },
			],
		}),

		silenceAlertEvent: builder.mutation<AlertEvent, { id: string; body: AlertEventSilenceRequest }>({
			query: ({ id, body }) => ({ url: `/alert-events/${encodeURIComponent(id)}/silence`, method: "POST", body }),
			invalidatesTags: (_r, _e, { id }) => [
				{ type: "AlertEvents", id },
				{ type: "AlertEvents", id: "LIST" },
			],
		}),

		snapshotBudgetsNow: builder.mutation<SnapshotBudgetsNowResponse, void>({
			query: () => ({ url: "/alert-rules/snapshot-budgets", method: "POST" }),
			// Sampling writes budget_snapshots, so any cached projection must refresh.
			invalidatesTags: ["GatewayDelta"],
		}),
	}),
});

export const {
	useListAlertRulesQuery,
	useGetAlertRuleQuery,
	useCreateAlertRuleMutation,
	useUpdateAlertRuleMutation,
	useDeleteAlertRuleMutation,
	useTestAlertRuleMutation,
	useListAlertEventsQuery,
	useGetAlertEventQuery,
	useAckAlertEventMutation,
	useSilenceAlertEventMutation,
	useSnapshotBudgetsNowMutation,
} = alertingApi;