import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { getErrorMessage, useUploadReconciliationInvoiceMutation } from "@/lib/store";
import type { ReconciliationProviderBatchResponse } from "@/lib/store/apis/reportsApi";
import { localizeReconciliationError } from "@/lib/utils/reportMessages";
import { reconciliationInvoiceUploadSchema, type ReconciliationInvoiceUploadFormValues } from "@/lib/types/schemas";
import { zodResolver } from "@hookform/resolvers/zod";
import { Link } from "@tanstack/react-router";
import { AlertTriangle, CheckCircle2, Upload } from "lucide-react";
import { useState } from "react";
import { Controller, useForm } from "react-hook-form";
import { useTranslation } from "react-i18next";

export default function ReconciliationUploadForm() {
	const { t } = useTranslation("reports");
	const [uploadInvoice, { isLoading }] = useUploadReconciliationInvoiceMutation();
	const [result, setResult] = useState<ReconciliationProviderBatchResponse | null>(null);
	const [submitError, setSubmitError] = useState<string | null>(null);
	const [fileInputKey, setFileInputKey] = useState(0);

	const {
		register,
		control,
		handleSubmit,
		reset,
		formState: { errors },
	} = useForm<ReconciliationInvoiceUploadFormValues>({
		resolver: zodResolver(reconciliationInvoiceUploadSchema),
		defaultValues: { provider: "", period: "", file: null },
	});

	const onSubmit = handleSubmit(async (values) => {
		setSubmitError(null);
		setResult(null);
		try {
			const res = await uploadInvoice({
				provider: values.provider.trim().toLowerCase(),
				period: values.period.trim() || undefined,
				file: values.file as File,
			}).unwrap();
			setResult(res);
			reset({ provider: "", period: "", file: null });
			setFileInputKey((k) => k + 1);
		} catch (e) {
			setSubmitError(getErrorMessage(e));
		}
	});

	return (
		<form onSubmit={onSubmit} className="space-y-4" data-testid="reconciliation-upload-form" noValidate>
			<p className="text-muted-foreground text-sm">{t("reconciliation.uploadDesc")}</p>
			<div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
				<div className="space-y-2">
					<Label htmlFor="reconciliation-upload-provider">{t("reconciliation.uploadProvider")}</Label>
					<Input
						id="reconciliation-upload-provider"
						placeholder={t("reconciliation.providerPlaceholder")}
						aria-invalid={!!errors.provider}
						data-testid="reconciliation-upload-provider"
						{...register("provider")}
					/>
					{errors.provider && (
						<p className="text-destructive text-xs" data-testid="reconciliation-upload-provider-error">
							{errors.provider.message}
						</p>
					)}
				</div>
				<div className="space-y-2">
					<Label htmlFor="reconciliation-upload-period">{t("reconciliation.uploadPeriod")}</Label>
					<Input
						id="reconciliation-upload-period"
						placeholder="YYYY-MM"
						aria-invalid={!!errors.period}
						data-testid="reconciliation-upload-period"
						{...register("period")}
					/>
					<p className="text-muted-foreground text-xs">{t("reconciliation.uploadPeriodHint")}</p>
					{errors.period && (
						<p className="text-destructive text-xs" data-testid="reconciliation-upload-period-error">
							{errors.period.message}
						</p>
					)}
				</div>
			</div>

			<Controller
				control={control}
				name="file"
				render={({ field, fieldState }) => (
					<div className="space-y-2">
						<Label htmlFor="reconciliation-upload-file">{t("reconciliation.uploadFile")}</Label>
						<Input
							key={fileInputKey}
							id="reconciliation-upload-file"
							type="file"
							accept=".csv,text/csv"
							name={field.name}
							onBlur={field.onBlur}
							ref={field.ref}
							onChange={(e) => field.onChange(e.target.files?.[0] ?? null)}
							aria-invalid={!!fieldState.error}
							data-testid="reconciliation-upload-file"
						/>
						<p className="text-muted-foreground text-xs" data-testid="reconciliation-upload-hints">
							{t("reconciliation.uploadFileHint")}
						</p>
						{fieldState.error && (
							<p className="text-destructive text-xs" data-testid="reconciliation-upload-file-error">
								{fieldState.error.message}
							</p>
						)}
					</div>
				)}
			/>

			<Button type="submit" isLoading={isLoading} data-testid="reconciliation-upload-submit">
				<Upload className="mr-1.5 h-4 w-4" />
				{t("reconciliation.uploadSubmit")}
			</Button>

			{submitError && (
				<Alert variant="destructive" data-testid="reconciliation-upload-error">
					<AlertTriangle className="h-4 w-4" />
					<AlertTitle>{t("loadFailed")}</AlertTitle>
					<AlertDescription title={submitError}>{localizeReconciliationError(submitError, t)}</AlertDescription>
				</Alert>
			)}

			{result && (
				<Alert variant="default" data-testid="reconciliation-upload-result">
					<CheckCircle2 className="h-4 w-4" />
					<AlertTitle>{t("reconciliation.uploadSuccess")}</AlertTitle>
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
								data-testid="reconciliation-upload-open"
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