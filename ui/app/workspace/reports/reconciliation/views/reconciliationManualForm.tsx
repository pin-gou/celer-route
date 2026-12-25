import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { getErrorMessage, useCreateManualReconciliationMutation } from "@/lib/store";
import type { ReconciliationProviderBatchResponse } from "@/lib/store/apis/reportsApi";
import { localizeReconciliationError } from "@/lib/utils/reportMessages";
import { reconciliationManualSchema, type ReconciliationManualFormValues } from "@/lib/types/schemas";
import { zodResolver } from "@hookform/resolvers/zod";
import { Link } from "@tanstack/react-router";
import { AlertTriangle, CheckCircle2, PenLine, Plus, Trash2 } from "lucide-react";
import { useState } from "react";
import { useFieldArray, useForm } from "react-hook-form";
import { useTranslation } from "react-i18next";

const EMPTY_ITEM = { model: "", provider_requests: "", provider_tokens: "", provider_cost: "" };

export default function ReconciliationManualForm() {
	const { t } = useTranslation("reports");
	const [createManual, { isLoading }] = useCreateManualReconciliationMutation();
	const [result, setResult] = useState<ReconciliationProviderBatchResponse | null>(null);
	const [submitError, setSubmitError] = useState<string | null>(null);

	const {
		register,
		control,
		handleSubmit,
		reset,
		formState: { errors },
	} = useForm<ReconciliationManualFormValues>({
		resolver: zodResolver(reconciliationManualSchema),
		defaultValues: { provider: "", period: "", items: [EMPTY_ITEM] },
	});

	const { fields, append, remove } = useFieldArray({ control, name: "items" });

	const onSubmit = handleSubmit(async (values) => {
		setSubmitError(null);
		setResult(null);
		try {
			const res = await createManual({
				provider: values.provider.trim().toLowerCase(),
				period: values.period.trim() || undefined,
				items: values.items.map((item) => ({
					model: item.model.trim(),
					provider_requests: item.provider_requests.trim() === "" ? undefined : Number(item.provider_requests),
					provider_tokens: item.provider_tokens.trim() === "" ? undefined : Number(item.provider_tokens),
					provider_cost: Number(item.provider_cost),
				})),
			}).unwrap();
			setResult(res);
			reset({ provider: "", period: "", items: [EMPTY_ITEM] });
		} catch (e) {
			setSubmitError(getErrorMessage(e));
		}
	});

	return (
		<form onSubmit={onSubmit} className="space-y-4" data-testid="reconciliation-manual-form" noValidate>
			<p className="text-muted-foreground text-sm">{t("reconciliation.manualDesc")}</p>
			<div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
				<div className="space-y-2">
					<Label htmlFor="reconciliation-manual-provider">{t("reconciliation.manualProvider")}</Label>
					<Input
						id="reconciliation-manual-provider"
						placeholder={t("reconciliation.providerPlaceholder")}
						aria-invalid={!!errors.provider}
						data-testid="reconciliation-manual-provider"
						{...register("provider")}
					/>
					{errors.provider && (
						<p className="text-destructive text-xs" data-testid="reconciliation-manual-provider-error">
							{errors.provider.message}
						</p>
					)}
				</div>
				<div className="space-y-2">
					<Label htmlFor="reconciliation-manual-period">{t("reconciliation.manualPeriod")}</Label>
					<Input
						id="reconciliation-manual-period"
						placeholder="YYYY-MM"
						aria-invalid={!!errors.period}
						data-testid="reconciliation-manual-period"
						{...register("period")}
					/>
					<p className="text-muted-foreground text-xs">{t("reconciliation.manualPeriodHint")}</p>
					{errors.period && (
						<p className="text-destructive text-xs" data-testid="reconciliation-manual-period-error">
							{errors.period.message}
						</p>
					)}
				</div>
			</div>

			<div className="space-y-3">
				<div className="flex items-center justify-between">
					<Label>{t("reconciliation.manualItems")}</Label>
					<Button type="button" variant="outline" size="sm" onClick={() => append(EMPTY_ITEM)} data-testid="reconciliation-manual-add-item">
						<Plus className="mr-1 h-3 w-3" />
						{t("reconciliation.manualAddItem")}
					</Button>
				</div>
				{typeof errors.items?.message === "string" && (
					<p className="text-destructive text-xs" data-testid="reconciliation-manual-items-error">
						{errors.items.message}
					</p>
				)}
				<div className="space-y-3">
					{fields.map((field, index) => {
						const itemErrors = errors.items?.[index];
						return (
							<div key={field.id} className="border-border rounded-sm border p-3" data-testid={`reconciliation-manual-item-${index}`}>
								<div className="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-4">
									<div className="space-y-2">
										<Label htmlFor={`reconciliation-manual-model-${index}`}>{t("reconciliation.manualModel")}</Label>
										<Input
											id={`reconciliation-manual-model-${index}`}
											aria-invalid={!!itemErrors?.model}
											data-testid={`reconciliation-manual-item-${index}-model`}
											{...register(`items.${index}.model`)}
										/>
										{itemErrors?.model && (
											<p className="text-destructive text-xs" data-testid={`reconciliation-manual-item-${index}-model-error`}>
												{itemErrors.model.message}
											</p>
										)}
									</div>
									<div className="space-y-2">
										<Label htmlFor={`reconciliation-manual-requests-${index}`}>{t("reconciliation.manualRequests")}</Label>
										<Input
											id={`reconciliation-manual-requests-${index}`}
											inputMode="numeric"
											aria-invalid={!!itemErrors?.provider_requests}
											data-testid={`reconciliation-manual-item-${index}-requests`}
											{...register(`items.${index}.provider_requests`)}
										/>
										{itemErrors?.provider_requests && (
											<p className="text-destructive text-xs" data-testid={`reconciliation-manual-item-${index}-requests-error`}>
												{itemErrors.provider_requests.message}
											</p>
										)}
									</div>
									<div className="space-y-2">
										<Label htmlFor={`reconciliation-manual-tokens-${index}`}>{t("reconciliation.manualTokens")}</Label>
										<Input
											id={`reconciliation-manual-tokens-${index}`}
											inputMode="numeric"
											aria-invalid={!!itemErrors?.provider_tokens}
											data-testid={`reconciliation-manual-item-${index}-tokens`}
											{...register(`items.${index}.provider_tokens`)}
										/>
										{itemErrors?.provider_tokens && (
											<p className="text-destructive text-xs" data-testid={`reconciliation-manual-item-${index}-tokens-error`}>
												{itemErrors.provider_tokens.message}
											</p>
										)}
									</div>
									<div className="space-y-2">
										<Label htmlFor={`reconciliation-manual-cost-${index}`}>{t("reconciliation.manualCost")}</Label>
										<Input
											id={`reconciliation-manual-cost-${index}`}
											inputMode="decimal"
											aria-invalid={!!itemErrors?.provider_cost}
											data-testid={`reconciliation-manual-item-${index}-cost`}
											{...register(`items.${index}.provider_cost`)}
										/>
										{itemErrors?.provider_cost && (
											<p className="text-destructive text-xs" data-testid={`reconciliation-manual-item-${index}-cost-error`}>
												{itemErrors.provider_cost.message}
											</p>
										)}
									</div>
								</div>
								{fields.length > 1 && (
									<Button
										type="button"
										variant="ghost"
										size="sm"
										className="mt-2"
										onClick={() => remove(index)}
										data-testid={`reconciliation-manual-remove-item-${index}`}
									>
										<Trash2 className="mr-1 h-3 w-3" />
										{t("reconciliation.manualRemoveItem")}
									</Button>
								)}
							</div>
						);
					})}
				</div>
			</div>

			<Button type="submit" isLoading={isLoading} data-testid="reconciliation-manual-submit">
				<PenLine className="mr-1.5 h-4 w-4" />
				{t("reconciliation.manualSubmit")}
			</Button>

			{submitError && (
				<Alert variant="destructive" data-testid="reconciliation-manual-error">
					<AlertTriangle className="h-4 w-4" />
					<AlertTitle>{t("loadFailed")}</AlertTitle>
					<AlertDescription title={submitError}>{localizeReconciliationError(submitError, t)}</AlertDescription>
				</Alert>
			)}

			{result && (
				<Alert variant="default" data-testid="reconciliation-manual-result">
					<CheckCircle2 className="h-4 w-4" />
					<AlertTitle>{t("reconciliation.manualSuccess")}</AlertTitle>
					<AlertDescription className="space-y-2">
						<p data-testid={result.reused ? "reconciliation-reused-notice" : "reconciliation-created-notice"}>
							{result.reused
								? t("reconciliation.reusedNotice", { id: result.reconciliation_id })
								: t("reconciliation.createdNotice", { id: result.reconciliation_id })}
						</p>
						<p className="text-xs">{t("reconciliation.matchedModels", { matched: result.matched_models, rows: result.rows })}</p>
						<Button asChild variant="outline" size="sm">
							<Link
								to="/workspace/reports/reconciliation/$reconciliationId"
								params={{ reconciliationId: result.reconciliation_id }}
								data-testid="reconciliation-manual-open"
							>
								{t("reconciliation.openDetail")}
							</Link>
						</Button>
					</AlertDescription>
				</Alert>
			)}
		</form>
	);
}