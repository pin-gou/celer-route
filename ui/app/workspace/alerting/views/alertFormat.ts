import type {
	AlertDeliveryStatus,
	AlertEvent,
	AlertMetric,
	AlertRule,
	AlertRuleUpsertRequest,
	AlertRuleStatus,
	AlertSeverity,
} from "@/lib/store/apis/alertingApi";
import type { Budget } from "@/lib/types/governance";
import type { AlertTranslate } from "./alertMessages";

export const EVENT_I18N_SUFFIX: Record<string, string> = {
	"alert.budget_threshold": "alert_budget_threshold",
	"alert.spend_rate": "alert_spend_rate",
	"alert.error_rate": "alert_error_rate",
	"alert.rate_limit_rate": "alert_rate_limit_rate",
	"alert.latency_p95": "alert_latency_p95",
	"budget.exceeded": "budget_exceeded",
};

export const DEFAULT_EVENT_OPTIONS = [
	"alert.budget_threshold",
	"alert.spend_rate",
	"alert.error_rate",
	"alert.rate_limit_rate",
	"alert.latency_p95",
	"budget.exceeded",
];

export const DELIVERY_STATUS_OPTIONS: AlertDeliveryStatus[] = ["pending", "delivered", "failed", "skipped"];
export const SEVERITY_OPTIONS: AlertSeverity[] = ["info", "warning", "critical"];

export function severityVariant(severity: AlertSeverity | string | undefined) {
	switch (severity) {
		case "critical":
			return "destructive" as const;
		case "info":
			return "secondary" as const;
		default:
			return "outline" as const;
	}
}

export function severityLabel(severity: AlertSeverity | string | undefined, t: AlertTranslate): string {
	const key = typeof severity === "string" ? severity : "warning";
	if (key === "info" || key === "warning" || key === "critical") return t(`severity_${key}`);
	return t("severity_warning");
}

export function isEventSilenced(ev: Pick<AlertEvent, "silenced_until">, now: Date = new Date()): boolean {
	if (!ev.silenced_until) return false;
	const parsed = new Date(ev.silenced_until);
	return Number.isFinite(parsed.getTime()) && parsed.getTime() > now.getTime();
}

export function eventLabel(eventName: string | undefined, t: AlertTranslate): string {
	const suffix = EVENT_I18N_SUFFIX[(eventName ?? "").toLowerCase()];
	return suffix ? t(`event_${suffix}`) : (eventName ?? "—");
}

/**
 * Builds a localized event message from the structured event/metric fields so
 * the UI never depends on the backend's English message string. Falls back to
 * the backend message only when the event shape is unknown or incomplete; the
 * raw message is still kept by callers for debugging.
 */
export function localizedEventMessage(
	ev: Pick<AlertEvent, "event" | "metric" | "metric_value" | "threshold" | "message">,
	t: AlertTranslate,
): string {
	const eventName = (ev.event ?? "").toLowerCase();
	const suffix = EVENT_I18N_SUFFIX[eventName];
	const rawMessage = ev.message?.trim() ? ev.message : "—";
	if (!suffix) return rawMessage;
	if (eventName === "budget.exceeded") {
		if (!Number.isFinite(ev.metric_value)) return rawMessage;
		return t(`eventMessage_${suffix}`, { value: formatMetricValue(ev.metric, ev.metric_value) });
	}
	if (!ev.metric || !Number.isFinite(ev.metric_value) || !Number.isFinite(ev.threshold)) {
		return rawMessage;
	}
	return t(`eventMessage_${suffix}`, {
		value: formatMetricValue(ev.metric, ev.metric_value),
		threshold: formatMetricValue(ev.metric, ev.threshold),
	});
}

export function localizeTestWarning(
	warning: string | undefined,
	response: { channels?: Array<{ status?: string }>; summary?: { total?: number; delivered?: number } },
	t: AlertTranslate,
): string | null {
	if (!warning || !warning.trim()) return null;
	const channels = response.channels ?? [];
	const total = response.summary?.total ?? channels.length;
	const delivered = response.summary?.delivered ?? channels.filter((c) => c.status === "delivered").length;
	const lower = warning.toLowerCase();
	if (lower.includes("no webhook channels")) return t("testResult_noChannels");
	const partial = delivered < total ? t("testResult_partial", { failed: total - delivered, total }) : "";
	if (lower.includes("not persisted")) {
		return partial ? `${t("testResult_notPersisted")} ${partial}` : t("testResult_notPersisted");
	}
	if (partial) return partial;
	return warning;
}

export function recoveryState(ev: Pick<AlertEvent, "resolved_at">): "firing" | "resolved" {
	return ev.resolved_at ? "resolved" : "firing";
}

export function recoveryVariant(ev: Pick<AlertEvent, "resolved_at">) {
	return recoveryState(ev) === "resolved" ? ("secondary" as const) : ("destructive" as const);
}

export function deliveryStatusVariant(status: AlertDeliveryStatus | undefined) {
	switch (status) {
		case "failed":
			return "destructive" as const;
		case "skipped":
			return "outline" as const;
		case "pending":
			return "secondary" as const;
		default:
			return "default" as const;
	}
}

export function deliveryResultVariant(status: string | undefined) {
	switch (status) {
		case "delivered":
			return "default" as const;
		case "retrying":
			return "secondary" as const;
		case "failed":
		case "exhausted":
			return "destructive" as const;
		default:
			return "outline" as const;
	}
}

export function deliveryResultLabel(status: string | undefined, t: AlertTranslate): string {
	const known = ["delivered", "retrying", "failed", "exhausted"];
	return status && known.includes(status) ? t(`deliveryResult_${status}`) : t("deliveryResult_pending");
}

export function metricUnit(metric: AlertMetric | string | undefined): string {
	switch (metric) {
		case "budget_usage_percent":
		case "error_rate":
		case "rate_limit_rate":
			return "%";
		case "budget_usage_amount":
			return " USD";
		case "spend_rate":
			return " USD/h";
		case "latency_p95_ms":
			return " ms";
		default:
			return "";
	}
}

function formatNumber(value: number): string {
	if (Number.isInteger(value)) return String(value);
	return value.toFixed(2).replace(/\.00$/, "");
}

export function formatMetricValue(metric: AlertMetric | string | undefined, value: number): string {
	switch (metric) {
		case "budget_usage_amount":
			return `$${formatNumber(value)}`;
		case "spend_rate":
			return `$${formatNumber(value)}/h`;
		case "budget_usage_percent":
		case "error_rate":
		case "rate_limit_rate":
			return `${formatNumber(value)}%`;
		case "latency_p95_ms":
			return `${formatNumber(value)} ms`;
		default:
			return formatNumber(value);
	}
}

export function thresholdWithUnit(metric: AlertMetric | string | undefined, threshold: number): string {
	return `${formatNumber(threshold)}${metricUnit(metric)}`;
}

export function scopeDisplayName(
	scopeType: string | undefined,
	scopeId: string | undefined,
	scopeName: string | undefined,
	t: AlertTranslate,
): string {
	if (!scopeType || scopeType === "global") return t("scope_global");
	if (scopeName && scopeName.trim()) return scopeName;
	if (scopeId && scopeId.trim()) return scopeId;
	return t(`scope_${scopeType}`);
}

export function ruleStatusVariant(status: AlertRuleStatus) {
	return status === "enabled" ? ("default" as const) : ("secondary" as const);
}

export function toAlertRuleUpsert(rule: AlertRule): AlertRuleUpsertRequest {
	return {
		name: rule.name,
		scope_type: rule.scope_type,
		scope_id: rule.scope_id,
		metric: rule.metric,
		threshold: rule.threshold,
		comparison: rule.comparison,
		cooldown_minutes: rule.cooldown_minutes,
		status: rule.status,
		severity: rule.severity ?? "warning",
		channels: (rule.channels ?? []).map((channel) => ({ type: "webhook" as const, webhook_id: channel.webhook_id ?? "" })),
	};
}

export function isCooldownActive(rule: AlertRule, now: Date = new Date()): boolean {
	if (!rule.cooldown_until) return false;
	const until = new Date(rule.cooldown_until);
	return Number.isFinite(until.getTime()) && until.getTime() > now.getTime();
}

export function budgetOwnerType(budget: Budget): string {
	if (budget.owner_type && budget.owner_type.trim() !== "") return budget.owner_type;
	if (budget.team_id) return "team";
	if (budget.virtual_key_id) return "virtual_key";
	if (budget.customer_id) return "customer";
	return budget.scope && budget.scope.trim() !== "" ? budget.scope : "unassigned";
}

export function budgetOwnerID(budget: Budget): string {
	return budget.owner_id || budget.team_id || budget.virtual_key_id || budget.customer_id || "";
}

/**
 * Finds the governance budget a rule is monitoring. Alert rules do not persist
 * a budget_id; the link is derived from the rule's scope (team / customer /
 * virtual_key / model config). Global and user scopes do not map to a single
 * budget row and therefore return null.
 */
export function findBudgetForRule(rule: AlertRule | undefined, budgets: Budget[] | undefined): Budget | null {
	if (!rule || !budgets || budgets.length === 0) return null;
	if (rule.scope_type === "global" || !rule.scope_id) return null;
	const ownerType = rule.scope_type === "model" ? "model_config" : rule.scope_type;
	if (!["team", "customer", "virtual_key", "model_config"].includes(ownerType)) return null;
	return budgets.find((budget) => budgetOwnerType(budget) === ownerType && budgetOwnerID(budget) === rule.scope_id) ?? null;
}

export function isSnapshotStale(sampledAt: string | undefined, now: Date = new Date(), thresholdHours = 2): boolean {
	if (!sampledAt) return false;
	const parsed = new Date(sampledAt);
	if (!Number.isFinite(parsed.getTime())) return false;
	return now.getTime() - parsed.getTime() > thresholdHours * 60 * 60 * 1000;
}

export function formatDuration(startIso: string, endIso: string, t: AlertTranslate): string {
	const start = new Date(startIso).getTime();
	const end = new Date(endIso).getTime();
	if (!Number.isFinite(start) || !Number.isFinite(end) || end < start) return "—";
	const totalSeconds = Math.round((end - start) / 1000);
	if (totalSeconds < 60) return t("eventDetail_durationSeconds", { seconds: totalSeconds });
	const totalMinutes = Math.round(totalSeconds / 60);
	if (totalMinutes < 60) return t("eventDetail_durationMinutes", { minutes: totalMinutes });
	const hours = Math.floor(totalMinutes / 60);
	const minutes = totalMinutes % 60;
	return minutes > 0 ? t("eventDetail_durationHoursMinutes", { hours, minutes }) : t("eventDetail_durationHours", { hours });
}

export function localizeProjectionReason(
	reasonCode: string | undefined,
	rawReason: string | undefined,
	t: AlertTranslate,
	prefix = "budgetProjection",
): string {
	switch (reasonCode) {
		case "no_snapshots":
			return t(`${prefix}.reason_no_snapshots`);
		case "no_window_snapshots":
			return t(`${prefix}.reason_no_window_snapshots`);
		case "insufficient_samples":
			return t(`${prefix}.reason_insufficient_samples`);
		case "non_positive_rate":
			return t(`${prefix}.reason_non_positive_rate`);
		default:
			return rawReason && rawReason.trim() ? rawReason : t(`${prefix}.noProjection`);
	}
}

export function testResultStatusLabel(status: string | undefined, t: AlertTranslate): string {
	const known = ["delivered", "failed", "disabled", "not_subscribed", "endpoint_not_found"];
	const key = status && known.includes(status) ? status : "failed";
	return t(`testStatus_${key}`);
}