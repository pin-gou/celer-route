import type { CooldownCapacityConfig } from "@/lib/types/config";
import type { LearnedLimitEntry } from "@/lib/types/plugins";

/**
 * How a learned estimate is written back into the capacity gate.
 *
 * The gate resolves a budget most-specific-first:
 *
 *   base (provider) → key → key × model
 *
 * and the learner measures at ONE of those levels. Writing an estimate into the
 * wrong layer silently widens the budget (a per-model number written at the
 * key level applies to every model of that credential) or narrows it (a
 * provider-wide number written at the model level). This module makes the
 * target layer explicit so the UI can state it and the diff can be honest
 * about what changes.
 */
export type AdoptionLayer = "provider" | "key" | "keyModel";

/** Which layer the operator wants the estimate written to. */
export type AdoptionChoice = "modelOnly" | "allModels";

/** Where an estimate will land, and what is currently configured there. */
export interface AdoptionPlan {
	layer: AdoptionLayer;
	/** Credential the estimate belongs to (empty for a provider-level write). */
	keyName?: string;
	/** Model the estimate belongs to (empty for a provider/key-level write). */
	model?: string;
	/**
	 * The limit that applies to the estimated (credential, model) budget TODAY,
	 * following the inheritance chain. 0 means "no limit".
	 */
	currentTokenLimit: number;
	currentRequestLimit: number;
	/**
	 * The limits that will be WRITTEN — the estimates expressed in the GATE's
	 * window (identical to the raw estimate when both use the same window).
	 */
	nextTokenLimit: number | null;
	nextRequestLimit: number | null;
	/**
	 * The estimates exactly as the learner measured them, in the learner's own
	 * window. Shown next to the converted number so the conversion is visible
	 * rather than silent.
	 */
	rawTokenLimit: number | null;
	rawRequestLimit: number | null;
	/**
	 * True when the credential already carries a per-model override for this
	 * model, which would shadow a credential-level write. Adopting "all models"
	 * therefore also drops that override, so the estimate really does apply to
	 * every model of the credential.
	 */
	removesModelOverride: boolean;
	/** True when the learner and the gate do not use the same window. */
	windowDiffers: boolean;
}

/**
 * Converts a per-window limit into the equivalent limit for another window.
 *
 * The learner measures "how many tokens were spent in the window when the
 * provider refused" over ITS window (60s by default), while the gate compares
 * usage over the gate's window (40s in the sensenova setup). The two numbers
 * are only comparable after this conversion — a raw 145,373 tokens/60s is
 * 96,915 tokens/40s, not 145,373.
 */
export function scaleLimitToWindow(value: number, fromWindowSeconds: number, toWindowSeconds: number): number {
	if (fromWindowSeconds <= 0 || toWindowSeconds <= 0) return value;
	return Math.round((value * toWindowSeconds) / fromWindowSeconds);
}

/**
 * The limits currently in force for a credential / model pair.
 *
 * Follows the same inheritance the backend applies: a model override wins
 * over the credential's own value, which wins over the provider's.
 */
export function effectiveLimitsFor(capacity: CooldownCapacityConfig | undefined, keyName: string | null, model: string | null) {
	const providerToken = capacity?.token_limit ?? 0;
	const providerRequest = capacity?.request_limit ?? 0;
	if (!keyName) {
		return { token: providerToken, request: providerRequest };
	}
	const keyEntry = capacity?.key_limits?.[keyName];
	const keyToken = keyEntry?.token_limit ?? providerToken;
	const keyRequest = keyEntry?.request_limit ?? providerRequest;
	if (!model) {
		return { token: keyToken, request: keyRequest };
	}
	const modelEntry = keyEntry?.models?.[model];
	return {
		token: modelEntry?.token_limit ?? keyToken,
		request: modelEntry?.request_limit ?? keyRequest,
	};
}

/**
 * Builds the plan for adopting one learned estimate.
 *
 * `choice` only matters for a key-scoped estimate: "modelOnly" writes the
 * most specific layer (key × model) and "allModels" writes the credential
 * layer so the number applies to every model that credential serves. The
 * default is the narrow one — widening the blast radius is the operator's
 * decision, not the default.
 *
 * Returns null when there is nothing to adopt (no point estimate at all).
 */
export function planAdoption(
	limit: LearnedLimitEntry,
	capacity: CooldownCapacityConfig | undefined,
	capacityWindowSeconds: number,
	choice: AdoptionChoice = "modelOnly",
): AdoptionPlan | null {
	const rawTokenLimit = limit.estimatedTokenLimit;
	const rawRequestLimit = limit.estimatedRequestLimit;
	if (rawTokenLimit === null && rawRequestLimit === null) return null;

	const windowDiffers = limit.windowSeconds > 0 && limit.windowSeconds !== capacityWindowSeconds;
	const convert = (value: number | null): number | null => {
		if (value === null) return null;
		if (!windowDiffers) return value;
		return scaleLimitToWindow(value, limit.windowSeconds, capacityWindowSeconds);
	};

	// A key-scoped estimate may target the model layer or the credential
	// layer; a provider-scoped one has only the provider layer.
	const isKeyScoped = limit.scope === "key_model" && Boolean(limit.keyName);
	const layer: AdoptionLayer = isKeyScoped ? (choice === "modelOnly" && limit.model ? "keyModel" : "key") : "provider";
	const keyName = isKeyScoped ? (limit.keyName ?? undefined) : undefined;
	const model = limit.model ?? undefined;

	// What applies to the estimated budget today, whatever layer we write to:
	// the diff has to compare against the value that is actually in force.
	const current = effectiveLimitsFor(
		capacity,
		layer === "provider" ? null : (keyName ?? null),
		layer === "provider" ? null : (model ?? null),
	);

	// A credential-level write would be shadowed by an existing per-model
	// override for that very model, so the plan has to drop it.
	const shadowingModelOverride = layer === "key" && keyName ? capacity?.key_limits?.[keyName]?.models : undefined;
	const removesModelOverride = Boolean(model) && Boolean(shadowingModelOverride?.[model ?? ""]);

	return {
		layer,
		keyName,
		model,
		currentTokenLimit: current.token,
		currentRequestLimit: current.request,
		nextTokenLimit: convert(rawTokenLimit),
		nextRequestLimit: convert(rawRequestLimit),
		rawTokenLimit,
		rawRequestLimit,
		removesModelOverride,
		windowDiffers,
	};
}

/**
 * Applies a plan to a capacity config.
 *
 * Pure: the caller decides what to do with the result. Only the fields the
 * plan actually carries are written, so adopting a token estimate never
 * clears a request limit (and vice versa).
 */
export function applyAdoption(capacity: CooldownCapacityConfig, plan: AdoptionPlan): CooldownCapacityConfig {
	const next: CooldownCapacityConfig = { ...capacity };

	if (plan.layer === "provider") {
		if (plan.nextTokenLimit !== null) next.token_limit = plan.nextTokenLimit;
		if (plan.nextRequestLimit !== null) next.request_limit = plan.nextRequestLimit;
		return next;
	}

	const keyName = plan.keyName;
	if (!keyName) return next;

	const keyLimits = { ...(capacity.key_limits ?? {}) };
	const keyEntry = { ...(keyLimits[keyName] ?? {}) };

	if (plan.layer === "key") {
		if (plan.nextTokenLimit !== null) keyEntry.token_limit = plan.nextTokenLimit;
		if (plan.nextRequestLimit !== null) keyEntry.request_limit = plan.nextRequestLimit;
		// The estimate is meant to cover every model of this credential, so the
		// per-model override that would shadow it has to go — otherwise the
		// operator sees "applied" while the estimated model keeps its old
		// budget.
		if (plan.removesModelOverride && plan.model && keyEntry.models) {
			const models = { ...keyEntry.models };
			delete models[plan.model];
			if (Object.keys(models).length > 0) keyEntry.models = models;
			else delete keyEntry.models;
		}
		keyLimits[keyName] = keyEntry;
		next.key_limits = keyLimits;
		return next;
	}

	// key × model: the most specific layer, so the credential's other models
	// keep whatever they had.
	const model = plan.model;
	if (!model) return next;
	const models = { ...(keyEntry.models ?? {}) };
	const modelEntry = { ...(models[model] ?? {}) };
	if (plan.nextTokenLimit !== null) modelEntry.token_limit = plan.nextTokenLimit;
	if (plan.nextRequestLimit !== null) modelEntry.request_limit = plan.nextRequestLimit;
	models[model] = modelEntry;
	keyEntry.models = models;
	keyLimits[keyName] = keyEntry;
	next.key_limits = keyLimits;
	return next;
}