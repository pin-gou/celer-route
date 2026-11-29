import { COOLDOWN_OBSERVABILITY_POLLING_INTERVAL_MS } from "@/components/providerCooldown/defaults";
import { useGetCapacityUsageQuery, useGetCooldownStateQuery } from "@/lib/store/apis/pluginsApi";
import { Button } from "@/components/ui/button";
import { ModelProvider } from "@/lib/types/config";
import { useTranslation } from "react-i18next";
import { ConfigSuggestions } from "./ConfigSuggestions";
import { OverviewHealth } from "./OverviewHealth";

export interface OverviewTabProps {
	provider: ModelProvider;
}

interface ReadOnlyCardProps {
	testId: string;
	title: string;
	manageLabel?: string;
	onManage?: () => void;
	children: React.ReactNode;
}

function ReadOnlyCard({ testId, title, manageLabel, onManage, children }: ReadOnlyCardProps) {
	return (
		<div data-testid={testId} className="rounded-lg border p-4">
			<div className="mb-3 flex items-center justify-between">
				<h3 className="text-sm font-medium">{title}</h3>
				{manageLabel && onManage && (
					<Button variant="outline" size="sm" onClick={onManage} className="text-xs" data-testid={`${testId}-manage`}>
						{manageLabel}
					</Button>
				)}
			</div>
			{children}
		</div>
	);
}

function CooldownPolicySummary({ provider, coolingCount }: { provider: ModelProvider; coolingCount?: number }) {
	const { t } = useTranslation("providers");
	const policy = provider.cooldown_policy;
	const hasRateLimit = !!policy?.rate_limit && policy.rate_limit.enabled !== false;
	const hasQuota = !!policy?.quota && policy.quota.enabled !== false;
	const hasDisabledOnly = !!policy && !hasRateLimit && !hasQuota && (!!policy.rate_limit || !!policy.quota);
	return (
		<div className="text-muted-foreground space-y-1 text-xs">
			<div className="flex justify-between" data-testid="providers2-overview-cooldown-active">
				<span>{t("providers2.overview.cooldownActiveLabel")}</span>
				{/* Unknown (query not yet fulfilled) is an em dash, never 0. */}
				<span className="font-mono">{coolingCount === undefined ? "—" : coolingCount}</span>
			</div>
			<RulesSummary policy={policy} hasRateLimit={hasRateLimit} hasQuota={hasQuota} hasDisabledOnly={hasDisabledOnly} />
		</div>
	);
}

function RulesSummary({
	policy,
	hasRateLimit,
	hasQuota,
	hasDisabledOnly,
}: {
	policy: ModelProvider["cooldown_policy"];
	hasRateLimit: boolean;
	hasQuota: boolean;
	hasDisabledOnly: boolean;
}) {
	const { t } = useTranslation("providers");
	if (!hasRateLimit && !hasQuota) {
		if (hasDisabledOnly) {
			return (
				<>
					<p>{t("providers2.overview.cooldownPolicyAllDisabled")}</p>
					{policy && <p className="mt-1 text-xs italic">{t("providers2.overview.cooldownPolicyOverride")}</p>}
				</>
			);
		}
		return <p className="text-muted-foreground text-xs">{t("providers2.overview.cooldownPolicyUsingDefault")}</p>;
	}
	return (
		<>
			{hasRateLimit && (
				<div className="flex justify-between">
					<span>{t("providers2.overview.cooldownPolicyRateLimitTtl")}</span>
					<span className="font-mono">{policy!.rate_limit!.ttl_seconds}s</span>
				</div>
			)}
			{hasQuota && (
				<div className="flex justify-between">
					<span>{t("providers2.overview.cooldownPolicyQuotaTtl")}</span>
					<span className="font-mono">{policy!.quota!.ttl_seconds}s</span>
				</div>
			)}
			{policy && <p className="mt-2 text-xs italic">{t("providers2.overview.cooldownPolicyOverride")}</p>}
		</>
	);
}

/**
 * Capacity gate card: is it configured, what unit/window does it budget, and —
 * only when the live snapshot is available — how many budgets it covers and how
 * many of them are over threshold right now.
 *
 * The gate is the preventive half of self-healing, so it gets its own card next
 * to the cooldown rules instead of being buried in the policy editor.
 */
function CapacityGateSummary({
	provider,
	budgetCount,
	engagedCount,
}: {
	provider: ModelProvider;
	budgetCount?: number;
	engagedCount?: number;
}) {
	const { t } = useTranslation("providers");
	// The scope is stored as an enum (`provider` / `provider_model` / `key`);
	// printing it raw made the card read "预算单位: key". It shares the
	// translations the capacity form already uses for the same three values.
	const { t: tc } = useTranslation("common");
	const capacity = provider.cooldown_policy?.capacity;
	const scope = capacity?.scope ?? "provider";
	return (
		<div className="text-muted-foreground space-y-1 text-xs">
			<div className="flex justify-between" data-testid="providers2-overview-capacity-state">
				<span>{t("providers2.overview.capacityEnabledLabel")}</span>
				<span className="font-mono">
					{capacity === undefined
						? t("providers2.overview.capacityUsingDefault")
						: capacity.enabled === false
							? t("providers2.overview.capacityDisabled")
							: t("providers2.overview.capacityEnabled")}
				</span>
			</div>
			{capacity !== undefined && capacity.enabled !== false && (
				<>
					<div className="flex justify-between">
						<span>{t("providers2.overview.capacityScopeLabel")}</span>
						<span className="text-right font-mono" data-testid="providers2-overview-capacity-scope">
							{tc(`cooldownCapability.capacity.scope.${scope}`)}
						</span>
					</div>
					<div className="flex justify-between">
						<span>{t("providers2.overview.capacityWindowLabel")}</span>
						<span className="font-mono">{capacity.window_seconds ?? 60}s</span>
					</div>
				</>
			)}
			{budgetCount !== undefined && (
				<div className="flex justify-between" data-testid="providers2-overview-capacity-budgets">
					<span>{t("providers2.overview.capacityBudgetsLabel")}</span>
					<span className="font-mono">{budgetCount}</span>
				</div>
			)}
			{engagedCount !== undefined && (
				<div className="flex justify-between" data-testid="providers2-overview-capacity-engaged">
					<span>{t("providers2.overview.capacityEngagedLabel")}</span>
					<span className="font-mono">{engagedCount}</span>
				</div>
			)}
		</div>
	);
}

export function OverviewTab({ provider, onNavigateTab }: OverviewTabProps & { onNavigateTab?: (tabId: string) => void }) {
	const { t } = useTranslation("providers");
	const keysCount = provider.keys_count ?? 0;
	const modelsCount = provider.models_count ?? 0;
	const maxRetries = provider.network_config?.max_retries ?? 0;
	const retryInitial = provider.network_config?.retry_backoff_initial ?? 0;
	const retryMax = provider.network_config?.retry_backoff_max ?? 0;

	// Live counters for the two stability cards. Both endpoints report every
	// provider, so the rows are filtered here. Missing data stays `undefined`
	// (rendered as "—") rather than defaulting to 0.
	const cooldownState = useGetCooldownStateQuery(undefined, { pollingInterval: COOLDOWN_OBSERVABILITY_POLLING_INTERVAL_MS });
	const capacityUsage = useGetCapacityUsageQuery(undefined, { pollingInterval: COOLDOWN_OBSERVABILITY_POLLING_INTERVAL_MS });
	const providerName = String(provider.name);
	const coolingCount = cooldownState.data
		? (cooldownState.data.state ?? []).filter((entry) => entry.provider === providerName).length
		: undefined;
	const capacityEntries = capacityUsage.data
		? (capacityUsage.data.entries ?? []).filter((entry) => entry.provider === providerName)
		: undefined;
	const engagedCount = capacityEntries ? capacityEntries.filter((entry) => entry.retryAfterSeconds > 0).length : undefined;

	const goTo = (tabId: string) => () => onNavigateTab?.(tabId);

	return (
		<div data-testid="providers2-overview-tab" className="space-y-6">
			{/* Health first: the question "is this provider healthy right now?"
			    should be answerable before scrolling, and each item drills into
			    the tab that explains it. */}
			<OverviewHealth provider={provider} onNavigateTab={onNavigateTab} />

			<ConfigSuggestions provider={provider} />

			<div className="grid grid-cols-1 gap-6 lg:grid-cols-2">
				<ReadOnlyCard
					testId="providers2-overview-keys"
					title={t("providers2.tabs.keys")}
					manageLabel={t("providers2.overview.manage")}
					onManage={goTo("keys")}
				>
					<div className="text-muted-foreground space-y-1 text-xs">
						<div className="flex justify-between">
							<span>{t("providers2.overview.apiKeysCount")}</span>
							<span className="font-mono">{keysCount}</span>
						</div>
					</div>
				</ReadOnlyCard>

				<ReadOnlyCard
					testId="providers2-overview-models"
					title={t("providers2.tabs.models")}
					manageLabel={t("providers2.overview.manage")}
					onManage={goTo("models")}
				>
					<div className="text-muted-foreground space-y-1 text-xs">
						<div className="flex justify-between">
							<span>{t("providers2.overview.modelsCount")}</span>
							<span className="font-mono">{modelsCount}</span>
						</div>
					</div>
				</ReadOnlyCard>

				<ReadOnlyCard
					testId="providers2-overview-capacity"
					title={t("providers2.overview.capacity")}
					manageLabel={t("providers2.overview.manage")}
					onManage={goTo("capacity")}
				>
					<CapacityGateSummary provider={provider} budgetCount={capacityEntries?.length} engagedCount={engagedCount} />
				</ReadOnlyCard>

				<ReadOnlyCard
					testId="providers2-overview-cooldown-policy"
					title={t("providers2.overview.cooldownPolicy")}
					manageLabel={t("providers2.overview.manage")}
					onManage={goTo("cooldown")}
				>
					<CooldownPolicySummary provider={provider} coolingCount={coolingCount} />
				</ReadOnlyCard>

				<ReadOnlyCard
					testId="providers2-overview-retry"
					title={t("providers2.overview.retryPolicy")}
					manageLabel={t("providers2.overview.manage")}
					onManage={goTo("network")}
				>
					<div className="text-muted-foreground space-y-1 text-xs">
						<div className="flex justify-between">
							<span>{t("providers2.overview.maxRetries")}</span>
							<span className="font-mono">{maxRetries}</span>
						</div>
						<div className="flex justify-between">
							<span>{t("providers2.overview.retryBackoff")}</span>
							<span className="font-mono">
								{retryInitial}ms / {retryMax}ms
							</span>
						</div>
					</div>
				</ReadOnlyCard>
			</div>
		</div>
	);
}