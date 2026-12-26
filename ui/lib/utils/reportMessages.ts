// Localizes backend report notes, messages, and known error strings so the UI
// never presents raw English technical text as the primary message. Callers
// keep the raw string in a title/attribute for debugging.
export type ReportTranslate = (key: string, options?: Record<string, unknown>) => string;

function lower(raw: string): string {
	return raw.trim().toLowerCase();
}

export function localizeGatewayDeltaNote(raw: string | null | undefined, t: ReportTranslate): string | undefined {
	const note = raw?.trim();
	if (!note) return undefined;
	const text = lower(note);
	if (text.startsWith("log store not configured")) {
		return t("gatewayDelta.noteLogStoreMissing");
	}
	const coverage = note.match(/standard_prices covers ([\d.]+)% of actual cost \((\d+)\/(\d+) models priced\)/i);
	if (coverage) {
		return t("gatewayDelta.noteCoverageGap", {
			pct: coverage[1],
			priced: coverage[2],
			total: coverage[3],
		});
	}
	return t("reportNotes.generic");
}

export function localizeGatewayDeltaError(raw: string, t: ReportTranslate): string {
	const text = lower(raw);
	if (text.includes("invalid accuracy")) return t("gatewayDelta.errors.invalidAccuracy");
	if (text.includes("start_time") || text.includes("end_time") || text.includes("start date") || text.includes("must be before")) {
		return t("gatewayDelta.errors.invalidWindow");
	}
	if (text.includes("log store not configured")) return t("gatewayDelta.errors.logStoreMissing");
	return t("gatewayDelta.errors.loadFailed");
}

export function localizeCacheSavingsNote(raw: string | null | undefined, t: ReportTranslate): string | undefined {
	const note = raw?.trim();
	if (!note) return undefined;
	const text = lower(note);
	if (text.startsWith("log store not configured")) {
		return t("cacheSavings.noteLogStoreMissing");
	}
	if (text.startsWith("estimated_saved_cost prices")) {
		return t("cacheSavings.noteEstimatedSavings");
	}
	const allCached = note.match(/every prompt token in this window came from cache \((\d+) hits\)/i);
	if (allCached) {
		return t("cacheSavings.noteAllCached", { count: allCached[1] });
	}
	return t("reportNotes.generic");
}

export function localizeCacheSavingsError(raw: string, t: ReportTranslate): string {
	const text = lower(raw);
	if (text.includes("start_time") || text.includes("end_time") || text.includes("start date") || text.includes("must be before")) {
		return t("cacheSavings.errors.invalidWindow");
	}
	if (text.includes("log store not configured")) return t("cacheSavings.errors.logStoreMissing");
	return t("cacheSavings.errors.loadFailed");
}

export function localizeCostNote(raw: string | null | undefined, t: ReportTranslate): string | undefined {
	const note = raw?.trim();
	if (!note) return undefined;
	const text = lower(note);
	if (text.includes("log store not configured")) {
		return t("cost.noteLogStoreMissing");
	}
	return t("reportNotes.generic");
}

export function localizeCostError(raw: string, t: ReportTranslate): string {
	const text = lower(raw);
	if (text.includes("invalid dimension")) return t("cost.errors.invalidDimension");
	if (text.includes("start_time") || text.includes("end_time") || text.includes("must be before")) {
		return t("cost.errors.invalidWindow");
	}
	if (text.includes("log store not configured")) return t("cost.errors.logStoreMissing");
	return t("cost.errors.loadFailed");
}

export function localizeReconciliationError(raw: string, t: ReportTranslate): string {
	const text = lower(raw);
	if (text.includes("provider is required")) return t("reconciliation.errors.providerRequired");
	if (text.includes("file is required")) return t("reconciliation.errors.fileRequired");
	if (text.includes("invalid period") || text.includes("period must use") || text.includes("period_start") || text.includes("period_end")) {
		return t("reconciliation.errors.periodInvalid");
	}
	if (text.includes("mb size limit") || text.includes("size limit")) return t("reconciliation.errors.fileTooLarge");
	if (text.includes("data-row limit")) return t("reconciliation.errors.rowsTooMany");
	if (text.includes("no data rows") || text.includes("no data row")) return t("reconciliation.errors.noDataRows");
	if (text.includes("invalid invoice csv") || text.includes("header must") || text.includes("expected a header")) {
		return t("reconciliation.errors.invalidCsv");
	}
	if (text.includes("items is required") || text.includes("at least one row")) return t("reconciliation.errors.itemsRequired");
	if (text.includes("model is required")) return t("reconciliation.errors.modelRequired");
	if (text.includes("requests must be non-negative")) return t("reconciliation.errors.requestsInvalid");
	if (text.includes("tokens must be non-negative")) return t("reconciliation.errors.tokensInvalid");
	if (text.includes("cost must be a non-negative")) return t("reconciliation.errors.costInvalid");
	if (text.includes("already applied")) return t("reconciliation.errors.batchAlreadyApplied");
	if (text.includes("log store not configured")) return t("reconciliation.errors.logStoreMissing");
	if (text.includes("reconciliation not found")) return t("reconciliation.errors.notFound");
	if (text.includes("usage api")) {
		if (text.includes("authentication") || text.includes("unauthorized") || text.includes("authorization failed")) {
			return t("reconciliation.errors.usageApiAuthFailed");
		}
		if (text.includes("rate limited")) return t("reconciliation.errors.usageApiRateLimited");
		if (text.includes("timed out")) return t("reconciliation.errors.usageApiTimeout");
		if (text.includes("currency")) return t("reconciliation.errors.usageApiCurrency");
		if (text.includes("not configured") || text.includes("credentials are not configured")) {
			return t("reconciliation.errors.usageApiNotConfigured");
		}
		return t("reconciliation.errors.usageApiFailed");
	}
	return t("reconciliation.errors.requestFailed");
}

export function localizeReconciliationBlocked(raw: string | null | undefined, t: ReportTranslate): string | undefined {
	const reason = raw?.trim();
	if (!reason) return undefined;
	const text = lower(reason);
	if (text.includes("batch is already applied")) return t("reconciliation.blocked.alreadyApplied");
	if (text.includes("no gateway cost")) return t("reconciliation.blocked.noGatewayCost");
	if (text.includes("datasheet not configured")) return t("reconciliation.blocked.datasheetMissing");
	if (text.includes("no provider cost")) return t("reconciliation.blocked.noProviderCost");
	const ratio = reason.match(/ratio ([\d.]+) exceeds the ([\d.]+)x/i);
	if (ratio) {
		return t("reconciliation.blocked.ratioTooHigh", { ratio: ratio[1], ceiling: ratio[2] });
	}
	if (text.includes("no datasheet row matches")) return t("reconciliation.blocked.noMatchingRows");
	return t("reconciliation.blocked.generic");
}

export function localizeReconciliationBatchNote(raw: string | null | undefined, t: ReportTranslate): string | undefined {
	const note = raw?.trim();
	if (!note) return undefined;
	const text = lower(note);
	const scaled = note.match(/applied calibration: datasheet scaled by ([\d.]+)/i);
	if (scaled) {
		return t("reconciliation.notes.appliedSnapshot", { ratio: scaled[1] });
	}
	if (text.includes("provider side supplied via")) {
		return t("reconciliation.notes.reusedGateway");
	}
	if (/no (invoice|manual) row matched a gateway model/i.test(note)) {
		return t("reconciliation.notes.noMatch");
	}
	return t("reportNotes.generic");
}

export function localizeReconciliationCorrectionNote(raw: string | null | undefined, t: ReportTranslate): string | undefined {
	const note = raw?.trim();
	if (!note) return undefined;
	const text = lower(note);
	if (!text.includes("calibration only touches the actual-cost side")) {
		return localizeReconciliationBatchNote(note, t);
	}
	let out = t("reconciliation.correctionNote");
	const applied = note.match(/applied (\d+) datasheet row/i);
	if (applied) {
		out += ` ${t("reconciliation.noteAppliedRows", { count: applied[1] })}`;
	}
	if (text.includes("runtime pricing cache reloaded")) {
		out += ` ${t("reconciliation.noteCacheReloaded")}`;
	} else if (text.includes("runtime pricing cache not reloaded")) {
		out += ` ${t("reconciliation.noteCacheNotReloaded")}`;
	}
	return out;
}

export function localizeReconciliationCacheError(raw: string | null | undefined, t: ReportTranslate): string | undefined {
	const text = raw ? lower(raw) : "";
	if (!text) return undefined;
	if (text.includes("not configured")) return t("reconciliation.cacheReloadNotConfigured");
	return t("reconciliation.cacheReloadFailedDetail");
}

export function localizeIdleKeysError(raw: string, t: ReportTranslate): string {
	const text = lower(raw);
	if (
		text.includes("start_time") ||
		text.includes("end_time") ||
		text.includes("must be before") ||
		(text.includes("invalid") && text.includes("days"))
	) {
		return t("idleKeys.errors.invalidParams");
	}
	if (text.includes("log store not configured")) return t("idleKeys.errors.logStoreMissing");
	return t("idleKeys.errors.loadFailed");
}

export function localizeBudgetForecastError(raw: string, t: ReportTranslate): string {
	const text = lower(raw);
	if (text.includes("start_time") || text.includes("end_time") || text.includes("must be before") || text.includes("invalid window")) {
		return t("budgetForecast.errors.invalidWindow");
	}
	if (text.includes("not found")) return t("budgetForecast.errors.notFound");
	return t("budgetForecast.errors.loadFailed");
}

// Maps the projection endpoint's stable reason_code to localized copy. Falls
// back to the raw reason string so older servers keep working.
export function localizeBudgetProjectionReason(reasonCode: string | undefined, rawReason: string | undefined, t: ReportTranslate): string {
	switch (reasonCode) {
		case "no_snapshots":
			return t("budgetForecast.reason_no_snapshots");
		case "no_window_snapshots":
			return t("budgetForecast.reason_no_window_snapshots");
		case "insufficient_samples":
			return t("budgetForecast.reason_insufficient_samples");
		case "non_positive_rate":
			return t("budgetForecast.reason_non_positive_rate");
		default:
			return rawReason && rawReason.trim() ? rawReason : t("budgetForecast.noProjectionReason");
	}
}

export function isBudgetSnapshotStale(sampledAt: string | undefined, now: Date = new Date(), thresholdHours = 2): boolean {
	if (!sampledAt) return false;
	const parsed = new Date(sampledAt);
	if (!Number.isFinite(parsed.getTime())) return false;
	return now.getTime() - parsed.getTime() > thresholdHours * 60 * 60 * 1000;
}

export function localizeStandardPriceError(raw: string, t: ReportTranslate): string {
	const text = lower(raw);
	if (text.includes("already exists") || text.includes("duplicate") || text.includes("conflict")) {
		return t("standardPrices.errors.duplicateVersion");
	}
	if (text.includes("effective_from") || text.includes("effective")) {
		return t("standardPrices.errors.effectiveFromInvalid");
	}
	if (text.includes("non-negative") || text.includes("must be") || text.includes("invalid")) {
		return t("standardPrices.errors.amountInvalid");
	}
	if (text.includes("provider") && text.includes("required")) return t("standardPrices.errors.providerRequired");
	if (text.includes("model") && text.includes("required")) return t("standardPrices.errors.modelRequired");
	return t("standardPrices.errors.requestFailed");
}

export function localizeTeamPricingError(raw: string, t: ReportTranslate): string {
	const text = lower(raw);
	if (text.includes("mode must be")) return t("teams.pricingProfile.errors.modeInvalid");
	if (text.includes("margin")) return t("teams.pricingProfile.errors.marginInvalid");
	return t("teams.pricingProfile.errors.requestFailed");
}