import { Accordion, AccordionContent, AccordionItem, AccordionTrigger } from "@/components/ui/accordion";
import { Button } from "@/components/ui/button";
import { Form } from "@/components/ui/form";
import { getErrorMessage, setProviderFormDirtyState, useAppDispatch } from "@/lib/store";
import { useGetModelsQuery, useGetProviderKeysQuery, useUpdateProviderMutation } from "@/lib/store/apis/providersApi";
import { RbacOperation, RbacResource, useRbac } from "@/lib/rbac";
import { cooldownPolicySchema, type CooldownPolicyFormSchema } from "@/lib/types/schemas";
import type { CooldownCapacityConfig, ModelProvider } from "@/lib/types/config";
import type { LearnedLimitEntry } from "@/lib/types/plugins";
import { zodResolver } from "@hookform/resolvers/zod";
import { useEffect, useMemo, useRef, useState } from "react";
import { useForm, useWatch, type Resolver } from "react-hook-form";
import { useTranslation } from "react-i18next";
import { toast } from "sonner";
import { buildProviderUpdatePayload } from "../views/utils";
import { cooldownCapabilityMode, resolveEffectiveCapabilities, type CooldownCapabilityMode } from "@/components/providerCooldown/defaults";
import { useCooldownCapabilityDefaults } from "@/components/providerCooldown/useCooldownCapabilityDefaults";
import { CapabilityOverrideCard } from "@/components/providerCooldown/capabilityOverrideCard";
import { CapacityFields, type CapacityHighlight } from "@/components/providerCooldown/capacityFields";
import { LearningFields } from "@/components/providerCooldown/learningFields";
import { CAPACITY_GATE_SECTIONS, mergeOwnedSections, remainingPolicyAfterRemoving } from "./cooldownPolicyModel";
import { notifyAdoptionRecorded, recordAdoption } from "./adoptionHistory";
import { applyAdoption, planAdoption, type AdoptionChoice, type AdoptionPlan } from "./learnedLimitAdoption";
import { LearnedLimitsPanel } from "./learnedLimitsPanel";
import { summarizePolicyForRemoval } from "./policyRemovalSummary";
import { RestoreDefaultDialog } from "./restoreDefaultDialog";

interface CapacityGateFormFragmentProps {
	provider: ModelProvider;
	onCancel?: () => void;
}

function formatInt(value: number): string {
	return value.toLocaleString("en-US");
}

const EMPTY_RESTORE_VALUES = (): CooldownPolicyFormSchema =>
	({
		capacity: undefined,
		learning: undefined,
	}) as CooldownPolicyFormSchema;

/**
 * `undefined` is the wire-level signal for "inherit the plugin default", so
 * neither section is ever defaulted here: injecting values would silently turn
 * an inherit into an override on the next save.
 */
function buildDefaultValues(provider: ModelProvider): CooldownPolicyFormSchema {
	const policy = provider.cooldown_policy;
	return {
		capacity: policy?.capacity,
		learning: policy?.learning,
	} as CooldownPolicyFormSchema;
}

/**
 * 容量闸门 form — the BEFORE-the-fact half of self-healing.
 *
 * It owns `capacity` and `learning` only. The cooldown rules
 * (`rate_limit` / `quota` / `escalation`) are edited by
 * `CooldownPolicyFormFragment`; both forms write the same stored
 * `cooldown_policy` object but never each other's keys, so saving the gate can
 * no longer rewrite (or clear) the cooldown rules.
 *
 * The gate's definition of success is "no 429 ever reaches upstream", which is
 * why its evidence is the budget/learning data rather than an error list.
 */
export function CapacityGateFormFragment({ provider, onCancel }: CapacityGateFormFragmentProps) {
	const { t } = useTranslation("providers");
	const { t: tc } = useTranslation("common");
	const dispatch = useAppDispatch();
	const hasUpdateProviderAccess = useRbac(RbacResource.ModelProvider, RbacOperation.Update);
	const [updateProvider, { isLoading: isUpdatingProvider }] = useUpdateProviderMutation();
	// The provider payload does not embed its keys; the per-key capacity editor
	// needs their names, which is what capacity.key_limits is keyed by.
	const { data: providerKeys = [] } = useGetProviderKeysQuery(String(provider.name));
	// The model catalog drives two things on the capacity card: the budget-count
	// preview (N models × M keys) and the per-model override picker.
	const { data: modelsData } = useGetModelsQuery({ provider: String(provider.name), unfiltered: true }, { skip: !provider.name });
	const modelOptions = useMemo(() => (modelsData?.models ?? []).filter((m) => !m.is_deprecated).map((m) => m.name), [modelsData]);
	const pluginDefaults = useCooldownCapabilityDefaults();

	const form = useForm<CooldownPolicyFormSchema, unknown, CooldownPolicyFormSchema>({
		resolver: zodResolver(cooldownPolicySchema) as Resolver<CooldownPolicyFormSchema, unknown, CooldownPolicyFormSchema>,
		mode: "onChange",
		reValidateMode: "onChange",
		defaultValues: buildDefaultValues(provider),
	});

	const initialValuesRef = useRef<CooldownPolicyFormSchema>(buildDefaultValues(provider));
	const [modes, setModes] = useState<{ capacity: CooldownCapabilityMode; learning: CooldownCapabilityMode }>(() => ({
		capacity: cooldownCapabilityMode(buildDefaultValues(provider).capacity),
		learning: cooldownCapabilityMode(buildDefaultValues(provider).learning),
	}));
	const [openSections, setOpenSections] = useState<string[]>([]);
	const [restoreDialogOpen, setRestoreDialogOpen] = useState(false);
	// The budget row that a just-adopted learned estimate landed in. Held for a
	// couple of seconds: long enough to catch the eye after the scroll, short
	// enough not to look like a selection.
	const [adoptionHighlight, setAdoptionHighlight] = useState<CapacityHighlight | null>(null);

	const watchedFormValues = useWatch({ control: form.control }) as CooldownPolicyFormSchema;

	const isFormChanged = useMemo(() => JSON.stringify(watchedFormValues) !== JSON.stringify(initialValuesRef.current), [watchedFormValues]);

	const effective = useMemo(
		() => resolveEffectiveCapabilities(provider.cooldown_policy, pluginDefaults),
		[provider.cooldown_policy, pluginDefaults],
	);

	// Same dirty-flag contract as the cooldown form: mirror while mounted, and
	// clear on unmount so a stale `true` cannot block navigation after the
	// form is gone (Radix mounts only the active tab's form).
	useEffect(() => {
		dispatch(setProviderFormDirtyState(isFormChanged));
		return () => {
			dispatch(setProviderFormDirtyState(false));
		};
	}, [isFormChanged, dispatch]);

	useEffect(() => {
		if (!isFormChanged) return;
		const win = globalThis.window;
		if (!win) return;
		const handler = (event: BeforeUnloadEvent) => {
			event.preventDefault();
			event.returnValue = "";
		};
		win.addEventListener("beforeunload", handler);
		return () => win.removeEventListener("beforeunload", handler);
	}, [isFormChanged]);

	// The undo action outlives this render (it lives in a toast), so it reads
	// the freshest provider from a ref instead of a stale closure.
	const providerRef = useRef(provider);
	providerRef.current = provider;

	useEffect(() => {
		const next = buildDefaultValues(provider);
		initialValuesRef.current = next;
		setModes({ capacity: cooldownCapabilityMode(next.capacity), learning: cooldownCapabilityMode(next.learning) });
		form.reset(next);
		// Re-derive only when the stored policy changes (e.g. after the tag
		// invalidation that follows a save) — not on every provider object.
		// eslint-disable-next-line react-hooks/exhaustive-deps
	}, [form, provider.name, provider.cooldown_policy]);

	// Clear the adoption highlight after a moment. The timeout lives in an
	// effect so a fast re-adopt (or an unmount) cannot leave a stale timer.
	const highlightTimer = useRef<ReturnType<typeof setTimeout> | null>(null);
	const highlightAdoption = (plan: AdoptionPlan) => {
		if (highlightTimer.current) clearTimeout(highlightTimer.current);
		setAdoptionHighlight({ layer: plan.layer, keyName: plan.keyName, model: plan.model });
		highlightTimer.current = setTimeout(() => setAdoptionHighlight(null), 2200);
	};
	useEffect(
		() => () => {
			if (highlightTimer.current) clearTimeout(highlightTimer.current);
		},
		[],
	);

	/**
	 * Builds the submitted policy. Starts from the stored policy so the OTHER
	 * half's sections (rate_limit / quota / escalation), `health`, and unknown
	 * keys survive, then overwrites only `capacity` / `learning`.
	 */
	const buildCapacityPolicy = (data: CooldownPolicyFormSchema) => {
		const policy: Record<string, unknown> = {
			...mergeOwnedSections(provider.cooldown_policy, CAPACITY_GATE_SECTIONS, data),
		};
		// Per-key limits only exist under the "key" scope; sending them under
		// another scope would make the backend reject the whole policy. The form
		// keeps the values so switching back restores them.
		const capacity = policy.capacity as Record<string, unknown> | undefined;
		if (capacity && typeof capacity === "object") {
			const scope = capacity.scope ?? effective.capacity.scope;
			if (scope !== "key") {
				const cleaned = { ...capacity };
				delete cleaned.key_limits;
				policy.capacity = cleaned;
			}
		}
		return policy;
	};

	const onCapabilityModeChange = (key: "capacity" | "learning", next: CooldownCapabilityMode) => {
		setModes((prev) => ({ ...prev, [key]: next }));
		const options = { shouldDirty: true, shouldValidate: true };
		if (next === "inherit") {
			form.setValue(key, undefined as never, options);
			return;
		}
		if (next === "disabled") {
			form.setValue(key, { enabled: false } as never, options);
			return;
		}
		// Custom starts from what the provider actually gets today, so the
		// operator edits a meaningful baseline instead of empty inputs.
		form.setValue(key, { ...effective[key], enabled: true } as never, options);
	};

	const onAdoptLearnedLimit = (limit: LearnedLimitEntry, choice: AdoptionChoice) => {
		const token = limit.estimatedTokenLimit;
		const request = limit.estimatedRequestLimit;
		if (token === null && request === null) return;
		// Never mix learning levels. A key_model estimate is one credential's
		// budget; writing it into a model-wide gate (or the reverse) is the
		// "N times the budget" mistake the scope field exists to prevent.
		const expectedScope = limit.scope === "key_model" ? "key" : "provider_model";
		if (capacityScope !== expectedScope) return;
		const current = form.getValues("capacity");
		const base = current ?? { ...effective.capacity, enabled: true };
		const plan = planAdoption(limit, base, capacityWindowSeconds, choice);
		if (!plan) return;
		const next = applyAdoption({ ...base, enabled: true }, plan);
		form.setValue("capacity", next, { shouldDirty: true, shouldValidate: true });
		setModes((prev) => ({ ...prev, capacity: "custom" }));
		setOpenSections((prev) => (prev.includes("capacity") ? prev : [...prev, "capacity"]));
		void form.trigger("capacity");
		// Point at what just changed: the operator has to see the row that now
		// carries the new budget, not hunt for it.
		highlightAdoption(plan);
		// Local adoption log (see adoptionHistory.ts). Recorded only for the
		// dimensions the estimate actually carried, so a token-only adoption
		// never implies a request-budget change.
		recordAdoption({
			provider: String(provider.name),
			model: plan.model ?? "",
			keyName: plan.keyName ?? "",
			level: plan.layer,
			from: plan.nextTokenLimit === null ? null : plan.currentTokenLimit,
			to: plan.nextTokenLimit,
			...(plan.nextRequestLimit === null ? {} : { requestFrom: plan.currentRequestLimit, requestTo: plan.nextRequestLimit }),
			at: new Date().toISOString(),
		});
		notifyAdoptionRecorded();
		toast.success(t("fragments.capacityGate.learning.adopted"), {
			description: t(`fragments.capacityGate.learning.adoptedAt.${plan.layer}`, {
				key: plan.keyName ?? "",
				model: plan.model ?? "",
			}),
		});
	};

	const onSubmit = (data: CooldownPolicyFormSchema) => {
		updateProvider(
			buildProviderUpdatePayload(provider, {
				cooldown_policy: buildCapacityPolicy(data),
			}),
		)
			.unwrap()
			.then(() => {
				toast.success(t("fragments.cooldownPolicy.toast.updated"));
				initialValuesRef.current = JSON.parse(JSON.stringify(data)) as CooldownPolicyFormSchema;
				setModes({ capacity: cooldownCapabilityMode(data.capacity), learning: cooldownCapabilityMode(data.learning) });
				form.reset(data);
				dispatch(setProviderFormDirtyState(false));
			})
			.catch((err: unknown) => {
				toast.error(t("fragments.cooldownPolicy.toast.failedToUpdate"), {
					description: getErrorMessage(err),
				});
			});
	};

	/**
	 * Clears the gate's own sections and nothing else. The cooldown rules keep
	 * their configuration — a whole-policy `null` here would silently wipe the
	 * rules the other tab owns, which is exactly what the split prevents.
	 */
	const onConfirmRestoreDefault = () => {
		const snapshot = providerRef.current.cooldown_policy ?? null;
		const remaining = remainingPolicyAfterRemoving(snapshot, CAPACITY_GATE_SECTIONS);
		setRestoreDialogOpen(false);
		updateProvider(
			buildProviderUpdatePayload(provider, {
				cooldown_policy: remaining,
			}),
		)
			.unwrap()
			.then(() => {
				const resetValues = EMPTY_RESTORE_VALUES();
				initialValuesRef.current = JSON.parse(JSON.stringify(resetValues)) as CooldownPolicyFormSchema;
				setModes({ capacity: cooldownCapabilityMode(resetValues.capacity), learning: cooldownCapabilityMode(resetValues.learning) });
				form.reset(resetValues);
				dispatch(setProviderFormDirtyState(false));
				toast.success(t("fragments.cooldownPolicy.toast.cleared"), {
					action: {
						label: t("fragments.cooldownPolicy.toast.undo"),
						onClick: () => {
							// Put the snapshot back verbatim — the same object that
							// was stored, so nothing is re-derived or re-defaulted.
							updateProvider(
								buildProviderUpdatePayload(providerRef.current, {
									cooldown_policy: snapshot,
								}),
							)
								.unwrap()
								.then(() => toast.success(t("fragments.cooldownPolicy.toast.restored")))
								.catch((err: unknown) => {
									toast.error(t("fragments.cooldownPolicy.toast.failedToUpdate"), {
										description: getErrorMessage(err),
									});
								});
						},
					},
				});
			})
			.catch((err: unknown) => {
				toast.error(t("fragments.cooldownPolicy.toast.failedToUpdate"), {
					description: getErrorMessage(err),
				});
			});
	};

	const noLimitLabel = tc("cooldownCapability.capacity.noLimit");
	const capacitySummary = effective.capacity.enabled
		? tc("cooldownCapability.capacity.effectiveSummary", {
				tokens: effective.capacity.token_limit > 0 ? formatInt(effective.capacity.token_limit) : noLimitLabel,
				requests: effective.capacity.request_limit > 0 ? formatInt(effective.capacity.request_limit) : noLimitLabel,
				window: effective.capacity.window_seconds,
				headroom: effective.capacity.headroom,
				scope: tc(`cooldownCapability.capacity.scope.${effective.capacity.scope}`),
				action: tc(`cooldownCapability.capacity.action.${effective.capacity.action}`),
			})
		: tc("cooldownCapability.summaryDisabled");
	const learningSummary = effective.learning.enabled
		? tc("cooldownCapability.learning.effectiveSummary", {
				window: effective.learning.window_seconds,
				min: effective.learning.min_samples,
				max: effective.learning.max_samples,
			})
		: tc("cooldownCapability.summaryDisabled");

	const updateDisabled = !hasUpdateProviderAccess || isUpdatingProvider;
	// Both are read from the watched form state (not getValues) so the learning
	// panel re-filters as soon as the operator changes the gate's scope/window.
	const capacityWindowSeconds = watchedFormValues.capacity?.window_seconds ?? effective.capacity.window_seconds;
	const capacityScope = (watchedFormValues.capacity?.scope ?? effective.capacity.scope ?? "provider") as NonNullable<
		CooldownCapacityConfig["scope"]
	>;

	return (
		<Form {...form}>
			<form onSubmit={form.handleSubmit(onSubmit)} className="space-y-6 px-6 py-5" data-testid="provider-config-capacity-content">
				<div>
					<h4 className="text-sm font-medium">{t("fragments.capacityGate.title")}</h4>
					<p className="text-muted-foreground mt-1 text-xs">{t("fragments.capacityGate.description")}</p>
				</div>

				<div data-testid="providercooldown-capabilities" className="rounded-md border px-3">
					<Accordion type="multiple" value={openSections} onValueChange={setOpenSections}>
						<AccordionItem value="capacity">
							<AccordionTrigger data-testid="providercooldown-capacity-accordion-trigger">
								<span className="flex items-center gap-2 text-sm font-medium">
									{tc("cooldownCapability.capacity.title")}
									<span className="text-muted-foreground text-xs font-normal">{tc(`cooldownCapability.mode.${modes.capacity}`)}</span>
								</span>
							</AccordionTrigger>
							<AccordionContent className="pt-0">
								<CapabilityOverrideCard
									testId="providercooldown-capacity-card"
									title={tc("cooldownCapability.capacity.title")}
									description={tc("cooldownCapability.capacity.description")}
									value={modes.capacity}
									onChange={(next) => onCapabilityModeChange("capacity", next)}
									inheritedSummary={capacitySummary}
									disabled={updateDisabled}
								>
									<CapacityFields
										value={form.watch("capacity") ?? {}}
										onChange={(next) => form.setValue("capacity", next, { shouldDirty: true, shouldValidate: true })}
										disabled={updateDisabled}
										keys={providerKeys}
										modelOptions={modelOptions}
										highlight={adoptionHighlight}
									/>
								</CapabilityOverrideCard>
							</AccordionContent>
						</AccordionItem>

						<AccordionItem value="learning">
							<AccordionTrigger data-testid="providercooldown-learning-accordion-trigger">
								<span className="flex items-center gap-2 text-sm font-medium">
									{tc("cooldownCapability.learning.title")}
									<span className="text-muted-foreground text-xs font-normal">{tc(`cooldownCapability.mode.${modes.learning}`)}</span>
								</span>
							</AccordionTrigger>
							<AccordionContent className="pt-0">
								<CapabilityOverrideCard
									testId="providercooldown-learning-card"
									title={tc("cooldownCapability.learning.title")}
									description={tc("cooldownCapability.learning.description")}
									value={modes.learning}
									onChange={(next) => onCapabilityModeChange("learning", next)}
									inheritedSummary={learningSummary}
									disabled={updateDisabled}
									panel={
										<LearnedLimitsPanel
											provider={String(provider.name)}
											capacityWindowSeconds={capacityWindowSeconds}
											capacityScope={capacityScope}
											capacityConfig={watchedFormValues.capacity ?? effective.capacity}
											onAdopt={onAdoptLearnedLimit}
											disabled={updateDisabled}
										/>
									}
								>
									<LearningFields
										value={form.watch("learning") ?? {}}
										onChange={(next) => form.setValue("learning", next, { shouldDirty: true, shouldValidate: true })}
										disabled={updateDisabled}
									/>
								</CapabilityOverrideCard>
							</AccordionContent>
						</AccordionItem>
					</Accordion>
				</div>

				{/* Sticky so the destructive "restore default" button and the save
				    button stay reachable while the form scrolls. */}
				<div className="bg-background/95 sticky bottom-0 -mx-6 mt-2 flex flex-wrap items-center justify-between gap-2 border-t px-6 py-3 backdrop-blur">
					<div className="flex flex-wrap items-center gap-2">
						<Button
							type="button"
							variant="outline"
							size="sm"
							onClick={() => setRestoreDialogOpen(true)}
							disabled={updateDisabled}
							data-testid="provider-capacity-clear-button"
						>
							{t("fragments.cooldownPolicy.restoreDefault")}
						</Button>
						<span className="text-muted-foreground text-xs">{t("fragments.capacityGate.restoreDefaultHint")}</span>
					</div>
					<div className="flex items-center gap-2">
						{onCancel && (
							<Button type="button" variant="outline" size="sm" onClick={onCancel}>
								{t("fragments.cooldownPolicy.cancel")}
							</Button>
						)}
						<Button
							type="submit"
							disabled={!isFormChanged || !form.formState.isValid || !hasUpdateProviderAccess || isUpdatingProvider}
							isLoading={isUpdatingProvider}
							data-testid="provider-capacity-save-button"
						>
							{t("fragments.cooldownPolicy.saveCapacity")}
						</Button>
					</div>
				</div>
			</form>

			<RestoreDefaultDialog
				open={restoreDialogOpen}
				onOpenChange={setRestoreDialogOpen}
				summary={summarizePolicyForRemoval(provider.cooldown_policy, CAPACITY_GATE_SECTIONS)}
				onConfirm={onConfirmRestoreDefault}
				isLoading={isUpdatingProvider}
				testIds={{
					dialog: "provider-capacity-clear-dialog",
					list: "provider-capacity-clear-list",
					cancel: "provider-capacity-clear-cancel",
					confirm: "provider-capacity-clear-confirm",
				}}
			/>
		</Form>
	);
}