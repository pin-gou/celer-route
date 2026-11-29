import { AlertTriangle } from "lucide-react";
import { useTranslation } from "react-i18next";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import type { PolicyRemovalSummary } from "./policyRemovalSummary";

export interface RestoreDefaultDialogTestIds {
	dialog: string;
	list: string;
	cancel: string;
	confirm: string;
}

/**
 * Lists exactly what clearing the policy removes, then asks for confirmation.
 *
 * The numbers come from the stored policy, so they describe the data that is
 * actually about to be deleted rather than a generic warning. The summary is
 * already restricted to the sections the calling form owns (see
 * `summarizePolicyForRemoval`), so each half of the split editor lists only
 * what IT is about to clear — shared by the 冷却策略 and the 容量闸门 forms.
 */
export function RestoreDefaultDialog({
	open,
	onOpenChange,
	summary,
	onConfirm,
	isLoading,
	testIds,
}: {
	open: boolean;
	onOpenChange: (open: boolean) => void;
	summary: PolicyRemovalSummary;
	onConfirm: () => void;
	isLoading: boolean;
	testIds: RestoreDefaultDialogTestIds;
}) {
	const { t } = useTranslation("providers");
	const items: React.ReactNode[] = [];

	const ruleState = (enabled: boolean) =>
		enabled ? t("fragments.cooldownPolicy.enableRule") : t("fragments.cooldownPolicy.restoreDialog.ruleDisabled");

	if (summary.rateLimit) {
		items.push(
			t("fragments.cooldownPolicy.restoreDialog.rateLimit", {
				state: ruleState(summary.rateLimit.enabled),
				count: summary.rateLimit.matchCount,
				ttl: summary.rateLimit.ttlSeconds,
			}),
		);
	}
	if (summary.quota) {
		items.push(
			t("fragments.cooldownPolicy.restoreDialog.quota", {
				state: ruleState(summary.quota.enabled),
				count: summary.quota.matchCount,
			}),
		);
	}
	if (summary.escalation) {
		items.push(
			summary.escalation.enabled
				? t("fragments.cooldownPolicy.restoreDialog.escalation", { multiplier: summary.escalation.maxMultiplier })
				: t("fragments.cooldownPolicy.restoreDialog.escalationOff"),
		);
	}
	if (summary.capacity) {
		items.push(
			summary.capacity.enabled
				? t("fragments.cooldownPolicy.restoreDialog.capacity", {
						scope: t(`fragments.cooldownPolicy.restoreDialog.capacityScope.${summary.capacity.scope ?? "provider"}`),
						window: summary.capacity.windowSeconds ?? "—",
					})
				: t("fragments.cooldownPolicy.restoreDialog.capacityOff"),
		);
		if (summary.capacity.enabled && summary.capacity.keyCount > 0) {
			items.push(
				t("fragments.cooldownPolicy.restoreDialog.capacityKeyLimits", {
					keys: summary.capacity.keyCount,
					models: summary.capacity.modelOverrideCount,
				}),
			);
		}
	}
	if (summary.learning) {
		items.push(
			summary.learning.enabled
				? t("fragments.cooldownPolicy.restoreDialog.learning", {
						window: summary.learning.windowSeconds ?? "—",
						max: summary.learning.maxSamples ?? "—",
					})
				: t("fragments.cooldownPolicy.restoreDialog.learningOff"),
		);
	}

	return (
		<Dialog open={open} onOpenChange={onOpenChange}>
			<DialogContent data-testid={testIds.dialog}>
				<DialogHeader>
					<DialogTitle className="flex items-center gap-2">
						<AlertTriangle className="text-destructive h-4 w-4" />
						{t("fragments.cooldownPolicy.restoreDialog.title")}
					</DialogTitle>
					<DialogDescription>{t("fragments.cooldownPolicy.restoreDialog.description")}</DialogDescription>
				</DialogHeader>

				{items.length > 0 ? (
					// The list has a fixed, known set of policy sections, so index keys are stable here.
					<ul className="list-disc space-y-1 pl-5 text-xs" data-testid={testIds.list}>
						{items.map((item, index) => (
							<li key={index}>{item}</li>
						))}
					</ul>
				) : (
					<p className="text-muted-foreground text-xs">{t("fragments.cooldownPolicy.restoreDialog.nothing")}</p>
				)}

				<DialogFooter>
					<Button type="button" variant="outline" size="sm" onClick={() => onOpenChange(false)} data-testid={testIds.cancel}>
						{t("fragments.cooldownPolicy.restoreDialog.cancel")}
					</Button>
					<Button type="button" variant="destructive" size="sm" onClick={onConfirm} isLoading={isLoading} data-testid={testIds.confirm}>
						{t("fragments.cooldownPolicy.restoreDialog.confirm")}
					</Button>
				</DialogFooter>
			</DialogContent>
		</Dialog>
	);
}