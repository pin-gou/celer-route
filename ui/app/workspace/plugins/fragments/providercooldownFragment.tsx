import { formatCapacitySummary } from "@/components/providerCooldown/capacitySummary";
import {
	capacityGateStatus,
	DEFAULT_ESCALATION_MAX_MULTIPLIER,
	DEFAULT_LEARNING_MAX_SAMPLES,
	DEFAULT_LEARNING_MIN_SAMPLES,
	DEFAULT_LEARNING_WINDOW_SECONDS,
} from "@/components/providerCooldown/defaults";
import { EscalationFields } from "@/components/providerCooldown/escalationFields";
import { LearningFields } from "@/components/providerCooldown/learningFields";
import {
	AlertDialog,
	AlertDialogAction,
	AlertDialogCancel,
	AlertDialogContent,
	AlertDialogDescription,
	AlertDialogFooter,
	AlertDialogHeader,
	AlertDialogTitle,
} from "@/components/ui/alertDialog";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Form } from "@/components/ui/form";
import { Switch } from "@/components/ui/switch";
import { CapacityUsageTable } from "./providercooldownCapacityUsageTable";
import { buildIncidentRows, countEngagedGateBudgets, type IncidentRow } from "./providercooldownIncidents";
import {
	useGetCapacityUsageQuery,
	useGetCooldownStateQuery,
	useGetCooldownStatsQuery,
	useUnfreezeCooldownMutation,
	useUpdatePluginMutation,
} from "@/lib/store/apis/pluginsApi";
import { RbacOperation, RbacResource, useRbac } from "@/lib/rbac";
import { useGetProvidersQuery } from "@/lib/store/apis/providersApi";
import { ProviderLabels } from "@/lib/constants/logs";
import {
	PROVIDER_COOLDOWN_PLUGIN,
	type CapacityUsageEntry,
	type CooldownStats,
	type Plugin,
	type ProviderCooldownCapabilityDefaults,
	type ProviderKindCounters,
} from "@/lib/types/plugins";
import { providerCooldownPluginConfigFormSchema, type ProviderCooldownPluginConfigFormSchema } from "@/lib/types/schemas";
import { formatLocalDateTime, formatRelativeDistanceToNow, getDateLocale } from "@/lib/utils/date";
import type { CooldownCapacityConfig, CooldownPolicy, CooldownPolicyRule } from "@/lib/types/config";
import type { Locale } from "date-fns";
import { ChevronDown, Info } from "lucide-react";
import { useState } from "react";
import { useTranslation } from "react-i18next";
import type { TFunction } from "i18next";
import { toast } from "sonner";
import { useNavigate } from "@tanstack/react-router";
import { zodResolver } from "@hookform/resolvers/zod";
import { useForm, type Resolver } from "react-hook-form";

/** Provider display name, falling back to the raw id for custom providers. */
function providerLabel(provider: string): string {
	return ProviderLabels[provider as keyof typeof ProviderLabels] ?? provider;
}

/** `12,345` — the counters are large and are scanned, not read. */
function formatCount(value: number): string {
	return value.toLocaleString("en-US");
}

// ---------------------------------------------------------------------------
// HowItWorks — collapsed explainer
// ---------------------------------------------------------------------------
//
// The three-paragraph explainer used to sit inside the enabled switch, taking
// a third of the page before the reader had seen a single number. It answers a
// first-time question, so it belongs in the settings band, collapsed: available
// when you need the mental model, invisible when you are on call at 3am.
export function HowItWorks() {
	const { t } = useTranslation("plugins");
	return (
		<details data-testid="providercooldown-how-it-works" className="group rounded-lg border">
			<summary className="flex cursor-pointer list-none items-center justify-between gap-2 p-4 text-sm font-medium">
				<span className="flex items-center gap-2">
					<Info className="text-muted-foreground size-4 shrink-0" />
					{t("providerCooldown.howItWorks.title")}
				</span>
				<ChevronDown className="text-muted-foreground size-4 transition-transform group-open:rotate-180" />
			</summary>
			<div className="space-y-3 px-4 pb-4">
				<div>
					<h5 className="text-muted-foreground text-sm font-medium">{t("providerCooldown.howItWorks.triggerTitle")}</h5>
					<p className="text-muted-foreground mt-1 text-sm leading-relaxed">{t("providerCooldown.howItWorks.triggerBody")}</p>
				</div>
				<div>
					<h5 className="text-muted-foreground text-sm font-medium">{t("providerCooldown.howItWorks.effectTitle")}</h5>
					<p className="text-muted-foreground mt-1 text-sm leading-relaxed">{t("providerCooldown.howItWorks.effectBody")}</p>
				</div>
				<div>
					<h5 className="text-muted-foreground text-sm font-medium">{t("providerCooldown.howItWorks.recoveryTitle")}</h5>
					<p className="text-muted-foreground mt-1 text-sm leading-relaxed">{t("providerCooldown.howItWorks.recoveryBody")}</p>
				</div>
			</div>
		</details>
	);
}

// ---------------------------------------------------------------------------
// EnabledSwitch — fleet-wide master switch
// ---------------------------------------------------------------------------
//
// Rendered in the "current state" header rather than as its own band: it is the
// one control that decides whether everything under it is meaningful, so it
// belongs next to the status it produces, not four sections further down.

export function EnabledSwitch({ plugin }: { plugin: Plugin }) {
	const { t } = useTranslation("plugins");
	const hasUpdateAccess = useRbac(RbacResource.Plugins, RbacOperation.Update);
	const [updatePlugin, { isLoading }] = useUpdatePluginMutation();

	const handleToggle = async (checked: boolean) => {
		if (!hasUpdateAccess) return;
		try {
			await updatePlugin({
				name: PROVIDER_COOLDOWN_PLUGIN,
				data: { enabled: checked },
			}).unwrap();
			toast.success(checked ? t("providerCooldown.enabledToast") : t("providerCooldown.disabledToast"));
		} catch {
			toast.error(t("providerCooldown.updateFailedToast"));
		}
	};

	return (
		<div className="flex shrink-0 items-center gap-3" data-testid="providercooldown-enabled-switch-row">
			<div className="text-right">
				<label className="text-sm font-medium">{t("providerCooldown.enableTitle")}</label>
				<p className="text-muted-foreground text-xs">{t("providerCooldown.enableDescription")}</p>
			</div>
			<Switch
				data-testid="providercooldown-enabled-switch"
				checked={plugin.enabled}
				onCheckedChange={handleToggle}
				disabled={isLoading || !hasUpdateAccess}
			/>
		</div>
	);
}

// ---------------------------------------------------------------------------
// ConfigForm — the plugin-wide mechanism-level defaults
// ---------------------------------------------------------------------------
//
// The provider-cooldown plugin carries three opt-in capabilities:
//
//   - escalation — adaptive TTL upgrade (a key's cooldown grows while it keeps
//     failing). Its optional `chronic` sub-section (long backoff for chronic
//     keys) has no editor here but is preserved verbatim on save.
//   - capacity   — retrospective capacity gate backed by real usage
//   - learning   — read-only learner that estimates the provider's effective
//     per-window limit from upstream rate-limit feedback
//
// Only escalation and learning are editable here. Both are mechanism-level
// policies that look the same across providers, so a fleet default is safe.
//
// capacity is deliberately NOT part of this form: its unit is a provider's
// plan quota, so a single global token limit inherited by every unconfigured
// provider is exactly the defect per-provider configuration replaced. The
// provider detail page owns the capacity gate; a `config.capacity` block left
// over from older deployments is still honoured by the backend and surfaced
// read-only here (see LegacyCapacityDefaultAlert / CapacityUsageTable).
//
// A disabled section is still submitted as `{ enabled: false, … }` — omitting
// the key would leave the previously stored value in place on the backend.

/** The stored plugin config: the capability sections plus whatever unrelated
 *  top-level keys the plugin already had (default_ttl_seconds, ttl_overrides,
 *  quota_patterns, …). */
interface ProviderCooldownStoredConfig extends ProviderCooldownCapabilityDefaults {
	default_ttl_seconds?: number;
	ttl_overrides?: Record<string, number>;
	quota_patterns?: string[];
}

export function ConfigForm({ plugin }: { plugin: Plugin }) {
	const { t } = useTranslation("plugins");
	const hasUpdateAccess = useRbac(RbacResource.Plugins, RbacOperation.Update);
	const [updatePlugin, { isLoading }] = useUpdatePluginMutation();

	const pluginConfig = (plugin.config ?? {}) as ProviderCooldownStoredConfig;

	const form = useForm<ProviderCooldownPluginConfigFormSchema, unknown, ProviderCooldownPluginConfigFormSchema>({
		resolver: zodResolver(providerCooldownPluginConfigFormSchema) as Resolver<
			ProviderCooldownPluginConfigFormSchema,
			unknown,
			ProviderCooldownPluginConfigFormSchema
		>,
		mode: "onChange",
		reValidateMode: "onChange",
		defaultValues: {
			escalation: {
				enabled: pluginConfig.escalation?.enabled ?? false,
				max_multiplier: pluginConfig.escalation?.max_multiplier ?? DEFAULT_ESCALATION_MAX_MULTIPLIER,
				// The optional `chronic` long-backoff sub-section has no editor
				// on this page (it is configured via config.json / API), but it
				// MUST survive a save: this form submits
				// `escalation: { ...values.escalation }`, so a value absent from
				// the form would be silently dropped. Carry it through verbatim
				// (and only when it exists, so the payload for a config without
				// it is unchanged).
				...(pluginConfig.escalation?.chronic ? { chronic: pluginConfig.escalation.chronic } : {}),
			},
			learning: {
				enabled: pluginConfig.learning?.enabled ?? false,
				window_seconds: pluginConfig.learning?.window_seconds ?? DEFAULT_LEARNING_WINDOW_SECONDS,
				max_samples: pluginConfig.learning?.max_samples ?? DEFAULT_LEARNING_MAX_SAMPLES,
				min_samples: pluginConfig.learning?.min_samples ?? DEFAULT_LEARNING_MIN_SAMPLES,
			},
		},
	});

	const disabled = isLoading || !hasUpdateAccess;
	const hasFieldErrors = Object.keys(form.formState.errors).length > 0;

	const onSubmit = async (values: ProviderCooldownPluginConfigFormSchema) => {
		if (!hasUpdateAccess) return;
		// Every other top-level key of the stored config (default_ttl_seconds,
		// ttl_overrides, quota_patterns, the optional `health` section, and —
		// importantly — the legacy `capacity` block) is carried over untouched:
		// only escalation and learning are rewritten here.
		//
		// `capacity` is intentionally NOT in the payload. Spreading the current
		// config keeps whatever is stored, so saving the default policies can
		// never silently drop or overwrite a legacy fleet-wide capacity
		// default. Removing it is a separate, explicit action
		// (LegacyCapacityDefaultAlert). Covered by
		// providercooldownFragment.test.tsx.
		const currentConfig = (plugin.config ?? {}) as Record<string, unknown>;
		try {
			await updatePlugin({
				name: PROVIDER_COOLDOWN_PLUGIN,
				data: {
					// `enabled` has to be sent explicitly, otherwise the update
					// would switch the plugin off.
					enabled: plugin.enabled,
					config: {
						...currentConfig,
						escalation: { ...values.escalation },
						learning: { ...values.learning },
					},
				},
			}).unwrap();
			toast.success(t("providerCooldown.configSavedToast"));
			form.reset(values);
		} catch {
			toast.error(t("providerCooldown.configSaveFailedToast"));
		}
	};

	return (
		<Form {...form}>
			<form data-testid="providercooldown-config-form" onSubmit={form.handleSubmit(onSubmit)} className="space-y-4">
				<div className="rounded-lg border p-4">
					<EscalationFields
						value={form.watch("escalation")}
						onChange={(next) =>
							form.setValue("escalation", next as ProviderCooldownPluginConfigFormSchema["escalation"], {
								shouldDirty: true,
								shouldValidate: true,
							})
						}
						disabled={disabled}
					/>
				</div>

				<div className="rounded-lg border p-4">
					<LearningFields
						value={form.watch("learning")}
						onChange={(next) =>
							form.setValue("learning", next as ProviderCooldownPluginConfigFormSchema["learning"], {
								shouldDirty: true,
								shouldValidate: true,
							})
						}
						disabled={disabled}
					/>
				</div>

				{hasFieldErrors && (
					<p role="alert" data-testid="providercooldown-config-errors" className="text-destructive text-sm">
						{t("providerCooldown.configInvalidHint")}
					</p>
				)}

				<div className="flex justify-end">
					<Button
						type="submit"
						data-testid="providercooldown-config-save"
						disabled={!form.formState.isDirty || !hasUpdateAccess || isLoading}
						isLoading={isLoading}
					>
						{t("providerCooldown.configSave")}
					</Button>
				</div>
			</form>
		</Form>
	);
}

// ---------------------------------------------------------------------------
// LegacyCapacityDefaultAlert — the deprecated plugin-level capacity default
// ---------------------------------------------------------------------------
//
// Older deployments may carry `config.capacity` in config.json. The backend
// still honours it for providers without their own `cooldown_policy.capacity`
// (removing support outright would silently un-gate them), but the plugin page
// no longer edits it. Instead it is surfaced here with its effective summary
// and an explicit, confirmed removal. Only the `capacity` key is dropped; the
// rest of the config is preserved.
export function LegacyCapacityDefaultAlert({ plugin }: { plugin: Plugin }) {
	const { t } = useTranslation("plugins");
	const { t: tc } = useTranslation("common");
	const hasUpdateAccess = useRbac(RbacResource.Plugins, RbacOperation.Update);
	const [updatePlugin, { isLoading }] = useUpdatePluginMutation();
	const [confirmOpen, setConfirmOpen] = useState(false);

	const pluginConfig = (plugin.config ?? {}) as ProviderCooldownStoredConfig;
	const legacy = pluginConfig.capacity;
	if (legacy === undefined) return null;

	const status = capacityGateStatus(undefined, legacy);
	const summary = formatCapacitySummary(t, tc, status.effective);

	const clearLegacy = async () => {
		if (!hasUpdateAccess) return;
		// Copy + delete so every other top-level key (including keys this
		// component doesn't know about) survives untouched.
		const nextConfig = { ...((plugin.config ?? {}) as Record<string, unknown>) };
		delete nextConfig.capacity;
		try {
			await updatePlugin({
				name: PROVIDER_COOLDOWN_PLUGIN,
				data: { enabled: plugin.enabled, config: nextConfig },
			}).unwrap();
			toast.success(t("providerCooldown.legacyCapacityClearedToast"));
			setConfirmOpen(false);
		} catch {
			toast.error(t("providerCooldown.legacyCapacityClearFailedToast"));
		}
	};

	return (
		<Alert variant="warning" data-testid="providercooldown-legacy-capacity-alert" className="mb-4">
			<Info />
			<AlertTitle>{t("providerCooldown.legacyCapacityTitle")}</AlertTitle>
			<AlertDescription>
				<p>{t("providerCooldown.legacyCapacityDescription")}</p>
				<p className="font-mono" data-testid="providercooldown-legacy-capacity-summary">
					{status.active ? t("providerCooldown.legacyCapacityActiveSummary", { summary }) : t("providerCooldown.legacyCapacityInactive")}
				</p>
				<Button
					type="button"
					variant="outline"
					size="sm"
					data-testid="providercooldown-legacy-capacity-clear"
					onClick={() => setConfirmOpen(true)}
					disabled={isLoading || !hasUpdateAccess}
				>
					{t("providerCooldown.legacyCapacityClear")}
				</Button>
			</AlertDescription>

			<AlertDialog open={confirmOpen} onOpenChange={setConfirmOpen}>
				<AlertDialogContent>
					<AlertDialogHeader>
						<AlertDialogTitle>{t("providerCooldown.legacyCapacityConfirmTitle")}</AlertDialogTitle>
						<AlertDialogDescription>{t("providerCooldown.legacyCapacityConfirmDescription")}</AlertDialogDescription>
					</AlertDialogHeader>
					<AlertDialogFooter>
						<AlertDialogCancel data-testid="providercooldown-legacy-capacity-cancel">
							{t("providerCooldown.legacyCapacityCancel")}
						</AlertDialogCancel>
						<AlertDialogAction
							className="bg-destructive hover:bg-destructive/90"
							data-testid="providercooldown-legacy-capacity-confirm"
							onClick={() => void clearLegacy()}
							disabled={isLoading}
						>
							{t("providerCooldown.legacyCapacityConfirm")}
						</AlertDialogAction>
					</AlertDialogFooter>
				</AlertDialogContent>
			</AlertDialog>
		</Alert>
	);
}

// ---------------------------------------------------------------------------
// MechanismCounters — the two mechanisms, side by side, with their causal
// relation spelled out
// ---------------------------------------------------------------------------
//
// The four numbers used to be four equal cards labelled "marked" / "suppressed",
// coloured red/blue: two words the page never defined, and no way to tell that
// one causes the other. Here each mechanism gets a row — "triggered" then
// "intercepted" — and the legend says what the pair means. The interesting
// number is the intercepted one: it is the 429 the client never saw.
function MechanismCounters({
	kindStats,
	stats,
	engagedGate,
}: {
	kindStats: { rateLimitMark: number; rateLimitSuppressed: number; quotaMark: number; quotaSuppressed: number };
	stats: CooldownStats;
	engagedGate: number;
}) {
	const { t } = useTranslation("plugins");
	// Absent on backends built before the gate counters existed — show "—"
	// rather than a fabricated 0.
	const gateRefused = stats.capacity?.markCount;

	return (
		<div className="mt-4 space-y-2">
			<div className="grid grid-cols-[minmax(6rem,1.2fr)_repeat(2,minmax(4.5rem,1fr))] items-baseline gap-x-3 gap-y-1 text-xs">
				<span className="text-muted-foreground">{t("providerCooldown.counterMechanism")}</span>
				<span className="text-muted-foreground text-right">{t("providerCooldown.counterTriggered")}</span>
				<span className="text-muted-foreground text-right">{t("providerCooldown.counterIntercepted")}</span>

				<span className="font-medium">{t("providerCooldown.reasonRateLimit")}</span>
				<span data-testid="providercooldown-stats-rate_limit-mark" className="text-right font-mono text-base font-semibold text-red-500">
					{formatCount(kindStats.rateLimitMark)}
				</span>
				<span
					data-testid="providercooldown-stats-rate_limit-suppressed"
					className="text-right font-mono text-base font-semibold text-blue-500"
				>
					{formatCount(kindStats.rateLimitSuppressed)}
				</span>

				<span className="font-medium">{t("providerCooldown.reasonQuota")}</span>
				<span data-testid="providercooldown-stats-quota-mark" className="text-right font-mono text-base font-semibold text-red-500">
					{formatCount(kindStats.quotaMark)}
				</span>
				<span data-testid="providercooldown-stats-quota-suppressed" className="text-right font-mono text-base font-semibold text-blue-500">
					{formatCount(kindStats.quotaSuppressed)}
				</span>

				<span className="font-medium">{t("providerCooldown.mechanismGate")}</span>
				<span className="text-muted-foreground text-right">{t("providerCooldown.counterTriggeredNever")}</span>
				<span
					className="text-right font-mono text-base font-semibold text-emerald-600 dark:text-emerald-500"
					data-testid="providercooldown-stats-gate-mark"
				>
					{gateRefused === undefined ? "—" : formatCount(gateRefused)}
				</span>
			</div>

			<p className="text-muted-foreground text-xs leading-relaxed" data-testid="providercooldown-counter-legend">
				{t("providerCooldown.counterLegend")}
			</p>

			<div className="flex flex-wrap items-center gap-x-4 gap-y-1 text-xs">
				<span>
					{t("providerCooldown.coolingNow")}{" "}
					<span data-testid="providercooldown-stats-active" className="font-mono font-semibold text-red-500">
						{formatCount(stats.activeCount)}
					</span>
				</span>
				<span>
					{t("providerCooldown.gateEngagedNow")} <span className="font-mono font-semibold">{formatCount(engagedGate)}</span>
				</span>
				<span className="text-muted-foreground">
					{t("providerCooldown.counterScope")}
					{stats.capacity === undefined ? ` · ${t("providerCooldown.counterGateUnavailable")}` : ""}
				</span>
			</div>
		</div>
	);
}

// ---------------------------------------------------------------------------
// IncidentTable — gate refusals and cooling keys in one list
// ---------------------------------------------------------------------------

function IncidentTable({
	rows,
	dateLocale,
	unfreezeLoading,
	onUnfreeze,
	onInspectGate,
}: {
	rows: IncidentRow[];
	dateLocale: Locale;
	unfreezeLoading: boolean;
	onUnfreeze: (provider: string, keyId: string, model?: string) => void;
	onInspectGate: (provider: string) => void;
}) {
	const { t } = useTranslation("plugins");
	const { t: tc } = useTranslation("common");

	if (rows.length === 0) {
		return (
			<p data-testid="providercooldown-incident-empty" className="text-muted-foreground py-4 text-center text-sm">
				{t("providerCooldown.incidentEmpty")}
			</p>
		);
	}

	return (
		<div className="overflow-x-auto">
			<table data-testid="providercooldown-incident-table" className="w-full text-xs">
				<thead>
					<tr className="text-muted-foreground border-b text-left">
						<th className="py-2 pr-3 font-medium">{t("providerCooldown.incidentProvider")}</th>
						<th className="py-2 pr-3 font-medium">{t("providerCooldown.incidentScope")}</th>
						<th className="py-2 pr-3 font-medium">{t("providerCooldown.incidentMechanism")}</th>
						<th className="py-2 pr-3 font-medium">{t("providerCooldown.incidentRemaining")}</th>
						<th className="py-2 text-right font-medium">{t("providerCooldown.incidentAction")}</th>
					</tr>
				</thead>
				<tbody>
					{rows.map((row) => (
						<tr
							key={row.id}
							data-testid={
								row.cooldown
									? `providercooldown-state-row-${row.cooldown.keyId}`
									: `providercooldown-incident-gate-row-${row.provider}-${row.model || "all"}`
							}
							className="border-b align-top last:border-b-0"
						>
							<td className="py-2 pr-3 font-medium">{providerLabel(row.provider)}</td>
							<td className="text-muted-foreground py-2 pr-3 font-mono">
								{row.kind === "gate" ? (
									<span>
										{row.keyName ?? row.keyId ?? ""}
										{row.model ? ` / ${row.model}` : ` · ${tc("cooldownCapability.capacityUsage.allModels")}`}
									</span>
								) : (
									<span>
										{row.keyId === "" ? t("providerCooldown.keylessLabel") : row.keyId}
										{row.keyName ? ` (${row.keyName})` : ""}
										{row.model ? ` / ${row.model}` : ""}
									</span>
								)}
							</td>
							<td className="py-2 pr-3">
								{row.kind === "gate" ? (
									<Badge variant="secondary" data-testid={`providercooldown-incident-gate-badge-${row.provider}`}>
										{t("providerCooldown.mechanismGate")}
									</Badge>
								) : (
									<span data-testid={`providercooldown-state-row-${row.cooldown?.keyId}-kind`} className="bg-muted rounded px-1.5 py-0.5">
										{row.kind === "quota" ? t("providerCooldown.mechanismQuota") : t("providerCooldown.mechanismRateLimit")}
									</span>
								)}
							</td>
							<td className="py-2 pr-3">
								<RemainingCell row={row} dateLocale={dateLocale} />
							</td>
							<td className="py-2 text-right">
								{row.cooldown ? (
									row.cooldown.keyId !== "" && (
										<Button
											type="button"
											variant="outline"
											size="sm"
											data-testid={`providercooldown-state-row-${row.cooldown.keyId}-unfreeze`}
											aria-label={t("providerCooldown.unfreezeLabel", {
												target: `${providerLabel(row.provider)} ${row.keyName ?? row.cooldown.keyId}`,
											})}
											onClick={() => onUnfreeze(row.cooldown!.provider, row.cooldown!.keyId, row.cooldown!.model)}
											disabled={unfreezeLoading}
										>
											{t("providerCooldown.unfreeze")}
										</Button>
									)
								) : (
									<Button
										type="button"
										variant="ghost"
										size="sm"
										data-testid={`providercooldown-incident-gate-open-${row.provider}`}
										onClick={() => onInspectGate(row.provider)}
									>
										{t("providerCooldown.viewGate")}
									</Button>
								)}
							</td>
						</tr>
					))}
				</tbody>
			</table>
		</div>
	);
}

/** "Remaining" cell: relative first (the actionable number), absolute on hover. */
function RemainingCell({ row, dateLocale }: { row: IncidentRow; dateLocale: Locale }) {
	const { t } = useTranslation("plugins");

	if (row.remainingSeconds === null) {
		return <span className="text-muted-foreground">—</span>;
	}
	if (row.remainingSeconds <= 0) {
		return <span className="text-muted-foreground">{t("providerCooldown.releasingNow")}</span>;
	}
	if (row.gate) {
		return (
			<span className="text-amber-600 dark:text-amber-500">{t("providerCooldown.gateReleasesIn", { seconds: row.remainingSeconds })}</span>
		);
	}
	if (!row.cooldown) return <span className="text-muted-foreground">—</span>;

	const relative = formatRelativeDistanceToNow(row.cooldown.expireAt, dateLocale);
	const absolute = formatLocalDateTime(row.cooldown.expireAt, "yyyy-MM-dd HH:mm:ss", dateLocale);
	if (!relative) {
		return <span className="text-muted-foreground">{t("providerCooldown.invalidExpireAt")}</span>;
	}
	return (
		<span title={absolute ?? undefined} className="text-amber-600 dark:text-amber-500">
			{t("providerCooldown.releasesIn", { in: relative })}
		</span>
	);
}

// ---------------------------------------------------------------------------
// MonitoringPanel — the "current state" body: counters + the incident table
// ---------------------------------------------------------------------------

/** Zeroed counters when the backend has not sent `byKind` yet (older API). */
function readKindStats(stats: CooldownStats | undefined) {
	const byKind = stats?.byKind ?? {
		rate_limit: { markCount: 0, suppressedCount: 0 },
		quota: { markCount: 0, suppressedCount: 0 },
	};
	return {
		rateLimitMark: byKind.rate_limit?.markCount ?? 0,
		rateLimitSuppressed: byKind.rate_limit?.suppressedCount ?? 0,
		quotaMark: byKind.quota?.markCount ?? 0,
		quotaSuppressed: byKind.quota?.suppressedCount ?? 0,
	};
}

const ZERO_STATS: CooldownStats = { markCount: 0, suppressedCount: 0, activeCount: 0 };

export function MonitoringPanel({ capacityUsage }: { capacityUsage?: CapacityUsageEntry[] }) {
	const { t, i18n } = useTranslation("plugins");
	const dateLocale = getDateLocale(i18n.language);
	const { data: stateData, isLoading: stateLoading } = useGetCooldownStateQuery(undefined, {
		pollingInterval: 5000,
	});
	const { data: statsData, isLoading: statsLoading } = useGetCooldownStatsQuery(undefined, {
		pollingInterval: 5000,
	});
	const [unfreeze, { isLoading: unfreezeLoading }] = useUnfreezeCooldownMutation();
	const navigate = useNavigate();

	const entries = stateData?.state ?? [];
	const stats = statsData?.stats ?? ZERO_STATS;
	const kindStats = readKindStats(stats);
	const gateEntries = capacityUsage ?? [];

	// `Date.now()` per render: the RTK poll (5s) re-renders the panel, so the
	// remaining-time column drifts without a timer of its own.
	const rows = buildIncidentRows(entries, gateEntries, Date.now());

	const handleUnfreeze = async (provider: string, keyId: string, model?: string) => {
		try {
			await unfreeze({ provider, keyId, model }).unwrap();
			toast.success(t("providerCooldown.unfreezeSuccessToast", { provider, keyId }));
		} catch {
			toast.error(t("providerCooldown.unfreezeFailedToast"));
		}
	};

	const handleInspectGate = (provider: string) => {
		navigate({
			to: "/workspace/providers/$id",
			params: { id: provider },
			search: { tab: "capacity" },
		});
	};

	if (stateLoading || statsLoading) {
		return <div className="text-muted-foreground py-4 text-sm">{t("providerCooldown.monitoringLoading")}</div>;
	}

	return (
		<div className="space-y-3">
			<MechanismCounters kindStats={kindStats} stats={stats} engagedGate={countEngagedGateBudgets(gateEntries)} />
			<div className="pt-2">
				<div className="mb-2 flex items-baseline justify-between gap-2">
					<h5 className="text-sm font-medium">{t("providerCooldown.incidentTitle")}</h5>
					<span className="text-muted-foreground text-xs">{t("providerCooldown.incidentDescription")}</span>
				</div>
				<IncidentTable
					rows={rows}
					dateLocale={dateLocale}
					unfreezeLoading={unfreezeLoading}
					onUnfreeze={handleUnfreeze}
					onInspectGate={handleInspectGate}
				/>
			</div>
		</div>
	);
}

// ---------------------------------------------------------------------------
// PerProviderPolicyOverview — configuration debt first, then what is configured
// ---------------------------------------------------------------------------
//
// The list used to be one flat block: nine rows, every matching rule printed in
// full, the six providers with no capacity gate looking exactly like the three
// with one. A reader on call does not need "what are the rules"; they need
// "which provider still has no gate". So the band leads with that debt (a
// count + the rows that owe it) and files the configured rows underneath.
//
// Rows are rendered eagerly (the configured group is collapsible, not gated on
// interaction) so deep links and per-provider summaries remain reachable.

function PolicyRow({
	provider,
	pluginDefaults,
	stats,
	modelStats,
	scopeKeyStats,
	scopeModelStats,
}: {
	provider: { name: string; cooldown_policy?: CooldownPolicy };
	pluginDefaults: ProviderCooldownCapabilityDefaults;
	stats: ProviderKindCounters | undefined;
	modelStats: Record<string, ProviderKindCounters> | undefined;
	scopeKeyStats: ProviderKindCounters | undefined;
	scopeModelStats: ProviderKindCounters | undefined;
}) {
	const { t } = useTranslation("plugins");
	const { t: tc } = useTranslation("common");
	const navigate = useNavigate();

	const openCooldown = () => {
		navigate({
			to: "/workspace/providers/$id",
			params: { id: provider.name },
			search: { tab: "cooldown" },
		});
	};

	const policy = provider.cooldown_policy;
	const configured = policy !== undefined;

	return (
		<div
			data-testid={`providercooldown-policy-row-${provider.name}`}
			className={`rounded-md border p-3 ${configured ? "" : "border-amber-500/40"}`}
		>
			<div className="flex items-center justify-between gap-3">
				<span className="font-medium">{providerLabel(provider.name)}</span>
				<div className="flex items-center gap-3">
					<ProviderKindStats providerName={provider.name} stats={stats} t={t} />
					<Button
						type="button"
						variant={configured ? "outline" : "default"}
						size="sm"
						onClick={openCooldown}
						data-testid={`providercooldown-configure-${provider.name}`}
					>
						{t("providerCooldown.configureCooldown")}
					</Button>
				</div>
			</div>

			<div className="text-muted-foreground mt-1 text-xs">
				<span className="font-medium">{t("providerCooldown.capacityGateLabel")}: </span>
				<CapacityGateStatusLine
					providerName={provider.name}
					capacity={policy?.capacity}
					pluginDefault={pluginDefaults.capacity}
					t={t}
					tc={tc}
				/>
			</div>

			{policy?.rate_limit && <PolicyRuleSection label={t("providerCooldown.rateLimitLabel")} rule={policy.rate_limit} t={t} />}
			{policy?.quota && <PolicyRuleSection label={t("providerCooldown.quotaLabel")} rule={policy.quota} t={t} />}

			{modelStats && Object.keys(modelStats).length > 0 && (
				<ModelBreakdown
					providerName={provider.name}
					modelStats={modelStats}
					total={stats}
					scopeKeyStats={scopeKeyStats}
					scopeModelStats={scopeModelStats}
				/>
			)}
		</div>
	);
}

/**
 * One rule as a summary line, with its individual matches collapsed.
 *
 * The summary carries the scope and the TTL; the raw match list (which includes
 * verbatim upstream error strings) only appears on demand. Collapsed by default
 * because the shape of a provider's rule is what an auditor scans for, while
 * the exact message patterns matter only once something misbehaves.
 */
function PolicyRuleSection({ label, rule, t }: { label: string; rule: CooldownPolicyRule; t: TFunction }) {
	const disabled = rule.enabled === false;
	return (
		<div className="text-muted-foreground mt-1 text-xs">
			<span className="font-medium">{label}: </span>
			{disabled ? (
				<span className="italic">{t("providerCooldown.disabled")}</span>
			) : (
				<>
					<span>{summarizeRule(rule, t)}</span>
					{rule.match.length > 0 && (
						<details className="mt-1">
							<summary className="cursor-pointer text-[11px] underline-offset-2 select-none hover:underline">
								{t("providerCooldown.showMatchPatterns", { count: rule.match.length })}
							</summary>
							<ul className="mt-1 ml-4 list-disc font-mono">
								{rule.match.map((m, i) => (
									<li key={i}>{summarizeMatch(m, t)}</li>
								))}
							</ul>
						</details>
					)}
				</>
			)}
		</div>
	);
}

/**
 * The per-model split of a provider's counters, plus the key-scope remainder.
 *
 * `perProvider` total minus the sum of `perProviderModel` is traffic classified
 * at key scope (the rule that fired had no model). It used to be printed as
 * "3/26 · 0/0" under a label that read "Remaining at key scope" — the numbers
 * had no names. Each pair now says 触发/拦截, and the two scope slices are
 * labelled instead of leaking `scope=key`.
 */
function ModelBreakdown({
	providerName,
	modelStats,
	total,
	scopeKeyStats,
	scopeModelStats,
}: {
	providerName: string;
	modelStats: Record<string, ProviderKindCounters>;
	total: ProviderKindCounters | undefined;
	scopeKeyStats: ProviderKindCounters | undefined;
	scopeModelStats: ProviderKindCounters | undefined;
}) {
	const { t } = useTranslation("plugins");

	const modelRlMarkSum = Object.values(modelStats).reduce((acc, ms) => acc + (ms.rate_limit?.markCount ?? 0), 0);
	const modelRlSupSum = Object.values(modelStats).reduce((acc, ms) => acc + (ms.rate_limit?.suppressedCount ?? 0), 0);
	const modelQMarkSum = Object.values(modelStats).reduce((acc, ms) => acc + (ms.quota?.markCount ?? 0), 0);
	const modelQSupSum = Object.values(modelStats).reduce((acc, ms) => acc + (ms.quota?.suppressedCount ?? 0), 0);

	const rlMarkRemain = (total?.rate_limit?.markCount ?? 0) - modelRlMarkSum;
	const rlSupRemain = (total?.rate_limit?.suppressedCount ?? 0) - modelRlSupSum;
	const qMarkRemain = (total?.quota?.markCount ?? 0) - modelQMarkSum;
	const qSupRemain = (total?.quota?.suppressedCount ?? 0) - modelQSupSum;
	const hasRemainder = rlMarkRemain !== 0 || rlSupRemain !== 0 || qMarkRemain !== 0 || qSupRemain !== 0;

	const scopeKeyMark = (scopeKeyStats?.rate_limit?.markCount ?? 0) + (scopeKeyStats?.quota?.markCount ?? 0);
	const scopeKeySuppressed = (scopeKeyStats?.rate_limit?.suppressedCount ?? 0) + (scopeKeyStats?.quota?.suppressedCount ?? 0);
	const scopeModelMark = (scopeModelStats?.rate_limit?.markCount ?? 0) + (scopeModelStats?.quota?.markCount ?? 0);
	const scopeModelSuppressed = (scopeModelStats?.rate_limit?.suppressedCount ?? 0) + (scopeModelStats?.quota?.suppressedCount ?? 0);

	return (
		<div className="mt-2 border-t pt-2" data-testid={`providercooldown-policy-model-stats-${providerName}`}>
			<div className="text-muted-foreground mb-1 text-xs font-medium">{t("providerCooldown.modelBreakdownTitle")}</div>
			{Object.entries(modelStats).map(([model, ms]) => (
				<div
					key={model}
					className="text-muted-foreground font-mono text-xs"
					data-testid={`providercooldown-policy-model-stats-${providerName}-${model}`}
				>
					<span className="font-medium">{model}:</span>{" "}
					<span>
						{t("providerCooldown.rateLimitLabel")} <span className="text-red-500">{ms.rate_limit?.markCount ?? 0}</span>/
						<span className="text-blue-500">{ms.rate_limit?.suppressedCount ?? 0}</span>
					</span>
					<span className="text-border mx-1">·</span>
					<span>
						{t("providerCooldown.quotaLabel")} <span className="text-red-500">{ms.quota?.markCount ?? 0}</span>/
						<span className="text-blue-500">{ms.quota?.suppressedCount ?? 0}</span>
					</span>
				</div>
			))}
			{hasRemainder && (
				<div
					className="text-muted-foreground mt-1 text-xs"
					data-testid={`providercooldown-policy-model-stats-${providerName}-key-scope-remainder`}
				>
					<span className="font-medium">{t("providerCooldown.modelBreakdownKeyScopeRemainder")}: </span>
					<span>
						{t("providerCooldown.rateLimitLabel")} <span className="text-red-500">{rlMarkRemain}</span>/
						<span className="text-blue-500">{rlSupRemain}</span>
					</span>
					<span className="text-border mx-1">·</span>
					<span>
						{t("providerCooldown.quotaLabel")} <span className="text-red-500">{qMarkRemain}</span>/
						<span className="text-blue-500">{qSupRemain}</span>
					</span>
					{scopeKeyStats && (
						<div className="text-muted-foreground/70 mt-0.5 text-[0.7rem]">
							{t("providerCooldown.scopeSliceKey", {
								marked: scopeKeyMark,
								suppressed: scopeKeySuppressed,
							})}
						</div>
					)}
					{scopeModelStats && (
						<div className="text-muted-foreground/70 text-[0.7rem]">
							{t("providerCooldown.scopeSliceModel", {
								marked: scopeModelMark,
								suppressed: scopeModelSuppressed,
							})}
						</div>
					)}
				</div>
			)}
		</div>
	);
}

function PerProviderPolicyOverview({ plugin }: { plugin: Plugin }) {
	const { t } = useTranslation("plugins");
	const { data: providers = [], isLoading } = useGetProvidersQuery();
	const { data: statsData } = useGetCooldownStatsQuery(undefined, { pollingInterval: 5000 });
	const [configuredOpen, setConfiguredOpen] = useState(true);

	const pluginDefaults = (plugin.config ?? {}) as ProviderCooldownCapabilityDefaults;
	// Providers that carry no capacity override inherit whatever is configured
	// in the deprecated plugin defaults (config.json) — if anything is.
	const inheritingCapacityCount = providers.filter((p) => p.cooldown_policy?.capacity === undefined).length;
	const legacyCapacityApplies = capacityGateStatus(undefined, pluginDefaults.capacity).source === "legacy-default";

	if (isLoading) {
		return <div className="text-muted-foreground py-4 text-sm">{t("providerCooldown.providersLoading")}</div>;
	}

	const stats = statsData?.stats;
	const perProviderStats = stats?.perProvider ?? {};
	const perProviderModelStats = stats?.perProviderModel ?? {};

	// "Debt" = the provider has no capacity gate of its own and none is
	// inherited from the legacy global default. A gate that exists but is
	// switched off is a decision, not debt, so it lands in the configured group.
	const owesGate = (p: { cooldown_policy?: CooldownPolicy }) =>
		capacityGateStatus(p.cooldown_policy?.capacity, pluginDefaults.capacity).source === "none";

	const debt = providers.filter(owesGate);
	const configured = providers.filter((p) => !owesGate(p));

	const row = (p: (typeof providers)[number]) => (
		<PolicyRow
			key={p.name}
			provider={p}
			pluginDefaults={pluginDefaults}
			stats={perProviderStats[p.name]}
			modelStats={perProviderModelStats[p.name]}
			scopeKeyStats={stats?.perProviderScopeKey?.[p.name]}
			scopeModelStats={stats?.perProviderScopeModel?.[p.name]}
		/>
	);

	return (
		<div className="space-y-4">
			<p className="text-muted-foreground text-xs">{t("providerCooldown.perProviderPoliciesHint")}</p>

			{legacyCapacityApplies && inheritingCapacityCount > 0 && (
				<p
					data-testid="providercooldown-capacity-legacy-hint"
					className="rounded-md border border-amber-500/40 bg-amber-500/10 px-3 py-2 text-xs"
				>
					{t("providerCooldown.capacityLegacyHint", { count: inheritingCapacityCount })}
				</p>
			)}

			{/* The live signal first: which providers can still surprise us. */}
			<div data-testid="providercooldown-gate-debt" className="rounded-md border border-amber-500/40 bg-amber-500/5 p-3">
				{debt.length > 0 ? (
					<>
						<p className="text-xs font-medium" data-testid="providercooldown-gate-debt-count">
							{t("providerCooldown.todoGateDebt", { count: debt.length })}
						</p>
						<p className="text-muted-foreground mt-1 text-xs">{t("providerCooldown.todoGateDebtHint")}</p>
						<div className="mt-2 space-y-2">{debt.map(row)}</div>
					</>
				) : (
					<>
						<p className="text-xs font-medium" data-testid="providercooldown-gate-debt-none">
							{t("providerCooldown.todoNoDebt")}
						</p>
						<p className="text-muted-foreground mt-1 text-xs">{t("providerCooldown.todoNoDebtHint")}</p>
					</>
				)}
			</div>

			{configured.length > 0 && (
				<div data-testid="providercooldown-configured-group" className="space-y-2">
					<Button
						type="button"
						variant="ghost"
						size="sm"
						className="text-muted-foreground h-auto px-0 text-xs hover:bg-transparent"
						data-testid="providercooldown-configured-toggle"
						aria-expanded={configuredOpen}
						onClick={() => setConfiguredOpen((open) => !open)}
					>
						<ChevronDown className={`size-3.5 transition-transform ${configuredOpen ? "" : "-rotate-90"}`} />
						{t("providerCooldown.todoConfigured", { count: configured.length })}
					</Button>
					{/* Rendered eagerly even when collapsed is requested: the rows carry
					    the deep links and per-provider summaries the page is for. */}
					<div className={`space-y-2 ${configuredOpen ? "" : "hidden"}`}>{configured.map(row)}</div>
				</div>
			)}
		</div>
	);
}

function summarizeRule(rule: CooldownPolicyRule, t: TFunction): string {
	const mode = rule.match_mode === "all" ? t("providerCooldown.matchModeAll") : t("providerCooldown.matchModeAny");
	const summary = t("providerCooldown.ruleSummary", { count: rule.match.length, mode, ttl: rule.ttl_seconds });
	const scopeLabel = rule.scope === "model" ? t("providerCooldown.scopeModel") : t("providerCooldown.scopeKey");
	return `${summary} · ${scopeLabel}`;
}

function summarizeMatch(
	m: CooldownPolicy["rate_limit"] extends infer R ? (R extends { match: infer M } ? (M extends Array<infer X> ? X : never) : never) : never,
	t: TFunction,
): string {
	const parts: string[] = [];
	if (m.status_code !== undefined) parts.push(t("providerCooldown.matchStatus", { code: m.status_code }));
	if (m.message_contains && m.message_contains.length > 0) {
		parts.push(t("providerCooldown.matchMessage", { messages: m.message_contains.map((s) => `"${s}"`).join("|") }));
	}
	if (m.type && m.type.length > 0) {
		parts.push(t("providerCooldown.matchType", { types: m.type.join(",") }));
	}
	if (m.code && m.code.length > 0) {
		parts.push(t("providerCooldown.matchCode", { codes: m.code.join(",") }));
	}
	return parts.join(", ");
}

// Per-provider capacity gate summary rendered on every fleet row. The plugin
// page no longer owns a capacity default, so the wording distinguishes where
// the gate that applies comes from:
//
//   - provider section present, not explicitly off → "active" + effective values
//   - provider section present, `enabled: false`   → "off"
//   - no provider section, legacy config.json
//     capacity actually gating                    → "using the legacy global
//                                                    default" (warning colour)
//   - anything else                                → "not configured (inert)"
function CapacityGateStatusLine({
	providerName,
	capacity,
	pluginDefault,
	t,
	tc,
}: {
	providerName: string;
	capacity: CooldownCapacityConfig | undefined;
	pluginDefault: CooldownCapacityConfig | undefined;
	t: TFunction;
	tc: TFunction;
}) {
	const status = capacityGateStatus(capacity, pluginDefault);
	const summary = formatCapacitySummary(t, tc, status.effective);

	if (status.source === "legacy-default") {
		return (
			<span data-testid={`providercooldown-capacity-status-${providerName}`}>
				<span className="font-medium text-amber-600 dark:text-amber-500">{t("providerCooldown.capacityStatusLegacy")}</span>
				<span className="font-mono"> · {summary}</span>
			</span>
		);
	}

	if (status.source === "none") {
		return (
			<span data-testid={`providercooldown-capacity-status-${providerName}`}>
				<span className="italic">{t("providerCooldown.capacityStatusUnconfigured")}</span>
			</span>
		);
	}

	if (status.mode === "disabled") {
		return (
			<span data-testid={`providercooldown-capacity-status-${providerName}`}>
				<span className="font-medium">{t("providerCooldown.capacityStatusDisabled")}</span>
			</span>
		);
	}

	return (
		<span data-testid={`providercooldown-capacity-status-${providerName}`}>
			<span className="font-medium">{t("providerCooldown.capacityStatusActive")}</span>
			<span className="font-mono"> · {summary}</span>
		</span>
	);
}

// Per-provider kind counter group rendered next to the Configure button on each
// row: "速率限制 触发 932 / 拦截 2,482". Mark counts are red (an upstream
// error was seen), intercepted counts blue (the client never saw it). When the
// provider has no classified traffic yet we render "—" so the empty state is
// visually distinct from an explicit "0 / 0".
function ProviderKindStats({ providerName, stats, t }: { providerName: string; stats: ProviderKindCounters | undefined; t: TFunction }) {
	if (!stats) {
		return (
			<span data-testid={`providercooldown-policy-stats-${providerName}`} className="text-muted-foreground font-mono text-xs">
				—
			</span>
		);
	}
	return (
		<span data-testid={`providercooldown-policy-stats-${providerName}`} className="text-muted-foreground font-mono text-xs">
			<span data-testid={`providercooldown-policy-stats-${providerName}-rate_limit`}>
				{t("providerCooldown.rateLimitLabel")}{" "}
				<span className="font-semibold text-red-500">{formatCount(stats.rate_limit?.markCount ?? 0)}</span>/
				<span className="font-semibold text-blue-500">{formatCount(stats.rate_limit?.suppressedCount ?? 0)}</span>
			</span>
			<span className="text-border mx-2">·</span>
			<span data-testid={`providercooldown-policy-stats-${providerName}-quota`}>
				{t("providerCooldown.quotaLabel")} <span className="font-semibold text-red-500">{formatCount(stats.quota?.markCount ?? 0)}</span>/
				<span className="font-semibold text-blue-500">{formatCount(stats.quota?.suppressedCount ?? 0)}</span>
			</span>
		</span>
	);
}

// ---------------------------------------------------------------------------
// ProvidercooldownFragment — three bands: current state / debt / settings
// ---------------------------------------------------------------------------
//
// The page used to be five sections stacked in mechanism order: monitoring,
// water level, per-provider policies, the enabled switch, then the defaults.
// That order answers "what does the plugin consist of", not the question the
// reader has. The bands answer, in order:
//
//   ① 现状      — is it on, and what is blocked right now?    (read constantly)
//   ② 待办      — which provider still has no gate?           (read weekly)
//   ③ 设置      — the fleet switch, defaults, and explainer   (read once)
//
// Capacity and cooldown are not split into tabs here (unlike the provider
// detail page): on this page they are two ends of the same incident, and the
// gate has no fleet-level configuration of its own, so a "capacity" tab would
// be a page of read-only table.

export function ProvidercooldownFragment({ plugin }: { plugin: Plugin }) {
	const { t } = useTranslation("plugins");
	// One fetch feeds both the incident table (engaged budgets) and the water
	// level card; RTK Query de-duplicates the identical subscription.
	const { data: capacityUsage } = useGetCapacityUsageQueryForFleet();
	const capacityEntries = capacityUsage?.entries ?? [];

	return (
		<div className="space-y-8">
			<h3 className="text-lg font-semibold">{t("providerCooldown.title")}</h3>

			{/* ① Current state */}
			<section data-testid="providercooldown-band-now" className="rounded-lg border p-4">
				<div className="flex flex-wrap items-start justify-between gap-4">
					<div className="min-w-0">
						<h4 className="text-sm font-medium">{t("providerCooldown.bandNowTitle")}</h4>
						<p className="text-muted-foreground text-sm">{t("providerCooldown.bandNowDescription")}</p>
					</div>
					<EnabledSwitch plugin={plugin} />
				</div>
				<MonitoringPanel capacityUsage={capacityEntries} />
			</section>

			{/* Water level — the gate's own read-only view, kept next to the
			    incident table because it explains WHY a row above is blocked. */}
			<CapacityUsageTable />

			{/* ② Debt */}
			<section data-testid="providercooldown-band-todo" className="rounded-lg border p-4">
				<h4 className="mb-1 text-sm font-medium">{t("providerCooldown.perProviderPoliciesTitle")}</h4>
				<PerProviderPolicyOverview plugin={plugin} />
			</section>

			{/* ③ Settings */}
			<section data-testid="providercooldown-band-settings" className="space-y-4">
				<div className="rounded-lg border p-4">
					<h4 className="mb-1 text-sm font-medium">{t("providerCooldown.settingsTitle")}</h4>
					<p className="text-muted-foreground mb-4 text-sm">{t("providerCooldown.settingsDescription")}</p>
					<HowItWorks />
				</div>

				<div className="rounded-lg border p-4">
					<h4 className="mb-1 text-sm font-medium">{t("providerCooldown.capabilityDefaultsTitle")}</h4>
					<p className="text-muted-foreground mb-4 text-sm">{t("providerCooldown.capabilityDefaultsDescription")}</p>
					<LegacyCapacityDefaultAlert plugin={plugin} />
					<ConfigForm plugin={plugin} />
				</div>
			</section>
		</div>
	);
}

// The fleet view wants a slower poll than the provider detail page: this table
// is scanned, not watched, and a 40-second budget window sampled every 10s is
// enough to notice a gate engaging.
function useGetCapacityUsageQueryForFleet() {
	return useGetCapacityUsageQuery(undefined, { pollingInterval: 10_000 });
}

// Default export for convenience (also used by pluginsView.tsx)
export default ProvidercooldownFragment;