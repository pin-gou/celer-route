// Maps known backend alert-rule validation errors to localized copy so the
// UI never shows raw English technical text as the only message. Callers keep
// the raw string in a title attribute for debugging.

export type AlertTranslate = (key: string, options?: Record<string, unknown>) => string;

export function localizeAlertError(raw: string | null | undefined, t: AlertTranslate): string {
	const original = (raw ?? "").trim();
	const text = original.toLowerCase();
	if (!text) return t("error_requestFailed");
	if (text.includes("metric") && (text.includes("not available") || text.includes("not supported"))) {
		return t("error_metricUnavailable");
	}
	if (text.includes("name cannot be empty")) return t("error_nameRequired");
	if (text.includes("scope_id is required") || (text.includes("scope_type") && text.includes("not supported"))) {
		return t("error_scopeRequired");
	}
	if (text.includes("comparison") && text.includes("not supported")) return t("error_comparisonUnsupported");
	if (text.includes("threshold must be finite")) return t("error_thresholdInvalid");
	if (text.includes("cooldown_minutes cannot be negative")) return t("error_cooldownInvalid");
	if (text.includes("status") && text.includes("not supported")) return t("error_statusUnsupported");
	if (text.includes("webhook") && text.includes("webhook_id")) return t("error_channelWebhookRequired");
	if (text.includes("channel type") || text.includes("not implemented")) return t("error_channelTypeUnsupported");
	if (text.includes("alert rule not found")) return t("error_ruleNotFound");
	if (text.includes("failed to") || text.includes("invalid request payload") || text.includes("request payload")) {
		return t("error_requestFailed");
	}
	// Never surface an unmapped raw backend string as the primary message;
	// callers keep the raw text in a title attribute for debugging.
	return t("error_requestFailed");
}