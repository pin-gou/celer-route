import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { COOLDOWN_OBSERVABILITY_POLLING_INTERVAL_MS } from "@/components/providerCooldown/defaults";
import { getQueryErrorStatus } from "@/components/providerCooldown/queryError";
import { useGetLearnedLimitsQuery } from "@/lib/store/apis/pluginsApi";
import type { CooldownCapacityConfig } from "@/lib/types/config";
import type { LearnedLimitConfidence, LearnedLimitEntry, LearnedLimitScope } from "@/lib/types/plugins";
import { useMemo, useState } from "react";
import { useTranslation } from "react-i18next";
import { planAdoption, type AdoptionChoice } from "./learnedLimitAdoption";

export type CapacityScope = NonNullable<CooldownCapacityConfig["scope"]>;

interface LearnedLimitsPanelProps {
	provider: string;
	/** Window the capacity gate currently uses, for the "different window" hint. */
	capacityWindowSeconds: number;
	/**
	 * Granularity the capacity gate is configured for. The learner reports every
	 * estimate at one of two levels and the two are NOT interchangeable, so only
	 * the level the gate can enforce is offered here.
	 */
	capacityScope: CapacityScope;
	/**
	 * The gate's current configuration. Used to show what an adoption would
	 * change (the diff) and which layer it would land on.
	 */
	capacityConfig?: CooldownCapacityConfig;
	onAdopt: (limit: LearnedLimitEntry, choice: AdoptionChoice) => void;
	disabled?: boolean;
}

const CONFIDENCE_TEST_IDS: Record<LearnedLimitConfidence, string> = {
	insufficient: "insufficient",
	low: "low",
	medium: "medium",
	high: "high",
};

function formatLimit(value: number | null): string {
	if (value === null) return "—";
	return value.toLocaleString("en-US");
}

/** The learning level that matches a capacity-gate scope, if any. */
function learningScopeFor(scope: CapacityScope): LearnedLimitScope | null {
	switch (scope) {
		case "key":
			return "key_model";
		case "provider_model":
			return "provider_model";
		default:
			// A provider-wide budget aggregates every model, which the learner
			// never measures: its numbers are per (provider, model), so they
			// cannot be summed into a provider-level limit without inventing a
			// model count.
			return null;
	}
}

/**
 * The interval the learner bracketed the real limit into.
 *
 * `lower` is the smallest usage at which the provider refused, `upper` the
 * largest "would-be" total. When only one side exists the interval degrades to
 * that side — a one-sided bracket is still evidence, and dropping it would
 * hide everything the learner knows about that pair.
 */
function formatRange(
	lower: number | null,
	upper: number | null,
	t: (key: string, options?: Record<string, unknown>) => string,
): string | null {
	if (lower !== null && upper !== null) {
		return t("cooldownCapability.learning.rangeBoth", { lower: formatLimit(lower), upper: formatLimit(upper) });
	}
	if (upper !== null) {
		return t("cooldownCapability.learning.rangeUpperOnly", { upper: formatLimit(upper) });
	}
	if (lower !== null) {
		return t("cooldownCapability.learning.rangeLowerOnly", { lower: formatLimit(lower) });
	}
	return null;
}

/**
 * Read-only suggestions produced by the limit learner for one provider.
 *
 * The estimates are informational: "adopt" only pre-fills the capacity gate's
 * token / request limits in the form, it never saves anything on its own.
 *
 * Two estimates are shown per entry because the learner derives two: the token
 * budget (from TPM/unknown rejections) and the request budget (from RPM
 * rejections). Either can be missing while the other is available.
 */
export function LearnedLimitsPanel({
	provider,
	capacityWindowSeconds,
	capacityScope,
	capacityConfig,
	onAdopt,
	disabled,
}: LearnedLimitsPanelProps) {
	const { t } = useTranslation("common");
	const { data, error } = useGetLearnedLimitsQuery(undefined, {
		pollingInterval: COOLDOWN_OBSERVABILITY_POLLING_INTERVAL_MS,
	});

	// Which layer each suggestion would be written to. Defaults to the
	// narrowest one ("this model only"): widening the blast radius is the
	// operator's decision, not the default.
	const [choices, setChoices] = useState<Record<string, AdoptionChoice>>({});

	const wantedScope = learningScopeFor(capacityScope);
	const limits = useMemo(
		() => (data?.limits ?? []).filter((limit) => limit.provider === provider && wantedScope !== null && limit.scope === wantedScope),
		[data, provider, wantedScope],
	);
	const rows = useMemo(
		() =>
			limits.map((limit) => {
				const rowId = limit.scope === "key_model" ? `${limit.keyName ?? ""}|${limit.model || "all"}` : limit.model || "all";
				const choice = choices[rowId] ?? "modelOnly";
				return { limit, rowId, choice, plan: planAdoption(limit, capacityConfig, capacityWindowSeconds, choice) };
			}),
		[limits, choices, capacityConfig, capacityWindowSeconds],
	);

	// 400 = the provider-cooldown plugin isn't loaded. Hide the whole block
	// instead of repeating an error the operator can't act on.
	if (getQueryErrorStatus(error) === 400) return null;

	// The token estimate is the primary number in the UI; when it is missing the
	// request estimate may still be actionable.
	const hasAdoptableEstimate = (limit: LearnedLimitEntry) => limit.estimatedTokenLimit !== null || limit.estimatedRequestLimit !== null;

	return (
		<div data-testid="providercooldown-learning-suggestions" className="border-t pt-3">
			<div className="mb-2 flex items-center justify-between gap-2">
				<h6 className="text-xs font-medium">{t("cooldownCapability.learning.suggestionsTitle")}</h6>
				{data && (
					<span className="text-muted-foreground text-xs">
						{t("cooldownCapability.learning.suggestionsCount", { count: limits.length })}
					</span>
				)}
			</div>

			{wantedScope === null ? (
				<p data-testid="providercooldown-learning-scope-provider-hint" className="text-muted-foreground text-xs italic">
					{t("cooldownCapability.learning.scopeProviderHint")}
				</p>
			) : limits.length === 0 ? (
				<p data-testid="providercooldown-learning-suggestions-empty" className="text-muted-foreground text-xs">
					{t("cooldownCapability.learning.suggestionsEmpty")}
				</p>
			) : (
				<ul className="space-y-2">
					{rows.map(({ limit, rowId, choice, plan }) => {
						const windowDiffers = limit.windowSeconds > 0 && limit.windowSeconds !== capacityWindowSeconds;
						const tokenRange = formatRange(limit.lowerBound, limit.upperBound, t);
						const requestRange = formatRange(limit.requestLowerBound, limit.requestUpperBound, t);
						const hasTokenEstimate = limit.estimatedTokenLimit !== null;
						const hasRequestEstimate = limit.estimatedRequestLimit !== null;
						// The confidence describes the TOKEN estimate. Without a
						// point estimate there is nothing for it to describe, so
						// showing "high confidence" next to "no estimate" is a lie
						// (the backend derives confidence from the sample count
						// alone).
						const canChooseLayer = limit.scope === "key_model" && Boolean(limit.model);
						return (
							<li
								key={rowId}
								data-testid={`providercooldown-learning-suggestion-${rowId}`}
								className="bg-muted/30 space-y-1 rounded border px-2 py-1.5 text-xs"
							>
								<div className="flex flex-wrap items-center justify-between gap-2">
									<span className="flex flex-wrap items-center gap-1.5 font-mono">
										<span>{limit.model || t("cooldownCapability.learning.allModels")}</span>
										{limit.scope === "key_model" && (
											<span data-testid={`providercooldown-learning-key-${rowId}`} className="text-muted-foreground font-sans break-all">
												{t("cooldownCapability.learning.keyLabel", { name: limit.keyName ?? "" })}
											</span>
										)}
									</span>
									<span className="flex items-center gap-1">
										{hasTokenEstimate ? (
											<Badge
												variant="outline"
												data-testid={`providercooldown-learning-confidence-${CONFIDENCE_TEST_IDS[limit.confidence]}`}
											>
												{t(`cooldownCapability.learning.confidence.${limit.confidence}`)}
											</Badge>
										) : (
											<span
												className="text-muted-foreground rounded border px-1 text-[10px]"
												data-testid={`providercooldown-learning-interval-only-${rowId}`}
											>
												{t("cooldownCapability.learning.intervalOnly")}
											</span>
										)}
										{limit.limiterDimension && (
											<Badge variant="outline" data-testid={`providercooldown-learning-dimension-${limit.limiterDimension}`}>
												{t(`cooldownCapability.learning.dimension.${limit.limiterDimension}`)}
											</Badge>
										)}
										<span className="text-muted-foreground">
											{t("cooldownCapability.learning.sampleCount", { count: limit.sampleCount })}
										</span>
									</span>
								</div>
								<div className="text-muted-foreground" data-testid={`providercooldown-learning-token-${rowId}`}>
									{hasTokenEstimate
										? t("cooldownCapability.learning.estimate", {
												tokens: formatLimit(limit.estimatedTokenLimit),
												window: limit.windowSeconds,
											})
										: t("cooldownCapability.learning.noTokenEstimate")}
								</div>
								{tokenRange && (
									<div className="text-muted-foreground" data-testid={`providercooldown-learning-token-range-${rowId}`}>
										{t("cooldownCapability.learning.rangeLabel", { range: tokenRange })}
									</div>
								)}
								<div className="text-muted-foreground" data-testid={`providercooldown-learning-request-${rowId}`}>
									{hasRequestEstimate
										? t("cooldownCapability.learning.requestEstimate", {
												requests: formatLimit(limit.estimatedRequestLimit),
												window: limit.windowSeconds,
											})
										: t("cooldownCapability.learning.noRequestEstimate")}
								</div>
								{requestRange && (
									<div className="text-muted-foreground" data-testid={`providercooldown-learning-request-range-${rowId}`}>
										{t("cooldownCapability.learning.rangeLabel", { range: requestRange })}
									</div>
								)}
								{limit.limiterDimension === "rpm" && (
									<p data-testid={`providercooldown-learning-rpm-only-hint-${rowId}`} className="text-muted-foreground text-xs italic">
										{t("cooldownCapability.learning.rpmOnlyHint")}
									</p>
								)}
								{windowDiffers && (
									<p data-testid={`providercooldown-learning-window-hint-${rowId}`} className="text-muted-foreground text-xs italic">
										{t("cooldownCapability.learning.windowMismatch", {
											learned: limit.windowSeconds,
											capacity: capacityWindowSeconds,
										})}
									</p>
								)}
								{windowDiffers && limit.estimatedTokenLimit !== null && (
									<p data-testid={`providercooldown-learning-window-converted-${rowId}`} className="text-muted-foreground text-xs italic">
										{t("cooldownCapability.learning.windowConverted", {
											value: formatLimit(limit.estimatedTokenLimit),
											from: limit.windowSeconds,
											converted: formatLimit(
												Math.round((limit.estimatedTokenLimit * capacityWindowSeconds) / Math.max(1, limit.windowSeconds)),
											),
											to: capacityWindowSeconds,
										})}
									</p>
								)}
								{plan && (
									<div className="space-y-1" data-testid={`providercooldown-learning-diff-${rowId}`}>
										{canChooseLayer && (
											<div className="flex flex-wrap items-center gap-1">
												<span className="text-muted-foreground">{t("cooldownCapability.learning.adoptScopeLabel")}</span>
												<Button
													type="button"
													variant={choice === "modelOnly" ? "default" : "outline"}
													size="sm"
													className="h-6 px-2 text-[10px]"
													data-testid={`providercooldown-learning-scope-model-${rowId}`}
													onClick={() => setChoices((prev) => ({ ...prev, [rowId]: "modelOnly" }))}
												>
													{t("cooldownCapability.learning.adoptScopeModel", { model: limit.model ?? "" })}
												</Button>
												<Button
													type="button"
													variant={choice === "allModels" ? "default" : "outline"}
													size="sm"
													className="h-6 px-2 text-[10px]"
													data-testid={`providercooldown-learning-scope-all-${rowId}`}
													onClick={() => setChoices((prev) => ({ ...prev, [rowId]: "allModels" }))}
												>
													{t("cooldownCapability.learning.adoptScopeAll")}
												</Button>
											</div>
										)}
										<p className="text-muted-foreground" data-testid={`providercooldown-learning-target-${rowId}`}>
											{t(
												plan.layer === "keyModel"
													? "cooldownCapability.learning.targetKeyModel"
													: plan.layer === "key"
														? "cooldownCapability.learning.targetKey"
														: "cooldownCapability.learning.targetProvider",
												{ key: plan.keyName ?? limit.keyName ?? "", model: plan.model ?? limit.model ?? "" },
											)}
										</p>
										{plan.nextTokenLimit !== null && (
											<p className="font-mono" data-testid={`providercooldown-learning-diff-token-${rowId}`}>
												{t("cooldownCapability.learning.diff", {
													from:
														plan.currentTokenLimit > 0 ? formatLimit(plan.currentTokenLimit) : t("cooldownCapability.learning.diffUnset"),
													to: formatLimit(plan.nextTokenLimit),
												})}
											</p>
										)}
										{plan.nextRequestLimit !== null && (
											<p className="font-mono" data-testid={`providercooldown-learning-diff-request-${rowId}`}>
												{t("cooldownCapability.learning.diff", {
													from:
														plan.currentRequestLimit > 0
															? formatLimit(plan.currentRequestLimit)
															: t("cooldownCapability.learning.diffUnset"),
													to: formatLimit(plan.nextRequestLimit),
												})}
											</p>
										)}
										{plan.removesModelOverride && (
											<p
												className="text-muted-foreground text-[10px] italic"
												data-testid={`providercooldown-learning-drops-override-${rowId}`}
											>
												{t("cooldownCapability.learning.dropsModelOverride", { model: plan.model ?? "" })}
											</p>
										)}
									</div>
								)}

								<Button
									type="button"
									variant="outline"
									size="sm"
									className="h-7 px-2 text-xs"
									data-testid={`providercooldown-learning-adopt-${rowId}`}
									onClick={() => onAdopt(limit, choice)}
									disabled={disabled || !hasAdoptableEstimate(limit)}
								>
									{t("cooldownCapability.learning.adopt")}
								</Button>
							</li>
						);
					})}
				</ul>
			)}
		</div>
	);
}