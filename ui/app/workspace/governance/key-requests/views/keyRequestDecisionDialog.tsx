import { VirtualKeySelector } from "@/components/entitySelectors/virtualKeySelector";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Textarea } from "@/components/ui/textarea";
import { getBudgetResetDurationOptions } from "@/lib/constants/governance";
import type { KeyRequest } from "@/lib/store/apis/keyRequestsApi";
import {
	ApproveKeyRequestFormSchema,
	approveKeyRequestSchema,
	RejectKeyRequestFormSchema,
	rejectKeyRequestSchema,
} from "@/lib/types/schemas";
import { keyRequestKindLabelKey } from "@/lib/utils/keyRequestDisplay";
import { zodResolver } from "@hookform/resolvers/zod";
import { Link } from "@tanstack/react-router";
import { AlertTriangle, ExternalLink, Info, Loader2 } from "lucide-react";
import { useEffect, useMemo } from "react";
import { Controller, useForm } from "react-hook-form";
import { useTranslation } from "react-i18next";

export interface KeyRequestApprovePayload {
	decision_note?: string;
	budget_limit?: number;
	reset_duration?: string;
	virtual_key_id?: string;
}

export type KeyRequestDecisionMode = "approve" | "reject";

export interface KeyRequestDecisionDialogProps {
	open: boolean;
	onOpenChange: (open: boolean) => void;
	mode: KeyRequestDecisionMode;
	request: KeyRequest | null;
	isSubmitting?: boolean;
	onApprove: (payload: KeyRequestApprovePayload) => void;
	onReject: (decisionNote: string) => void;
}

function ApproveBody({
	request,
	isSubmitting,
	onApprove,
	onCancel,
}: {
	request: KeyRequest;
	isSubmitting: boolean;
	onApprove: (payload: KeyRequestApprovePayload) => void;
	onCancel: () => void;
}) {
	const { t } = useTranslation("governance-ui");
	const durationOptions = useMemo(() => getBudgetResetDurationOptions(t), [t]);

	const {
		register,
		control,
		handleSubmit,
		reset,
		watch,
		formState: { errors },
	} = useForm<ApproveKeyRequestFormSchema>({
		resolver: zodResolver(approveKeyRequestSchema),
		defaultValues: {
			budget_limit: request.budget_limit != null ? String(request.budget_limit) : "",
			reset_duration: request.reset_duration ?? "",
			virtual_key_id: request.virtual_key_id ?? "",
			decision_note: "",
		},
	});

	// Prefill the applicant's requested budget + reset window so a direct
	// approval applies the quota instead of silently flipping the status.
	// A previously back-filled virtual key id is prefilled too, so re-opening
	// the dialog shows the linked key instead of clearing the audit field.
	useEffect(() => {
		reset({
			budget_limit: request.budget_limit != null ? String(request.budget_limit) : "",
			reset_duration: request.reset_duration ?? "",
			virtual_key_id: request.virtual_key_id ?? "",
			decision_note: "",
		});
	}, [request.id, request.budget_limit, request.reset_duration, request.virtual_key_id, reset]);

	const budgetInput = watch("budget_limit");
	const resetDurationInput = watch("reset_duration");
	const requestHasBudget = request.kind === "extend_quota" && request.budget_limit !== undefined && request.budget_limit !== null;
	const requestHasPrefill = requestHasBudget || (request.reset_duration ?? "").trim() !== "";
	const noGrantWarning = requestHasBudget && (budgetInput ?? "").trim() === "" && (resetDurationInput ?? "").trim() === "";

	const onSubmit = (values: ApproveKeyRequestFormSchema) => {
		const limitRaw = (values.budget_limit ?? "").trim();
		const durationRaw = (values.reset_duration ?? "").trim();
		onApprove({
			decision_note: values.decision_note?.trim() || undefined,
			budget_limit: limitRaw ? Number(limitRaw) : undefined,
			reset_duration: durationRaw || undefined,
			virtual_key_id: values.virtual_key_id?.trim() || undefined,
		});
	};

	return (
		<form className="space-y-4" onSubmit={handleSubmit(onSubmit)} data-testid="key-request-approve-form">
			{request.kind === "extend_quota" && (
				<>
					<p className="text-muted-foreground text-xs" data-testid="key-request-grant-hint">
						{t("keyRequestsAdmin.grantOptionalHint")}
					</p>
					{requestHasPrefill && (
						<p className="text-muted-foreground text-xs" data-testid="key-request-prefill-hint">
							{t("keyRequestsAdmin.prefillHint")}
						</p>
					)}
					<div className="space-y-2">
						<Label htmlFor="key-request-budget-limit">{t("keyRequestsAdmin.budgetLimit")}</Label>
						<Input
							id="key-request-budget-limit"
							inputMode="decimal"
							placeholder={t("keyRequestsAdmin.budgetLimitPlaceholder")}
							{...register("budget_limit")}
							data-testid="key-request-budget-limit"
						/>
						{errors.budget_limit && (
							<p className="text-destructive text-sm" data-testid="key-request-budget-limit-error">
								{errors.budget_limit.message}
							</p>
						)}
					</div>
					<div className="space-y-2">
						<Label htmlFor="key-request-reset-duration">{t("keyRequestsAdmin.resetDuration")}</Label>
						<Controller
							control={control}
							name="reset_duration"
							render={({ field }) => (
								<Select value={field.value || "none"} onValueChange={(value) => field.onChange(value === "none" ? "" : value)}>
									<SelectTrigger id="key-request-reset-duration" className="w-full" data-testid="key-request-reset-duration">
										<SelectValue placeholder={t("keyRequestsAdmin.resetDurationPlaceholder")} />
									</SelectTrigger>
									<SelectContent>
										<SelectItem value="none" data-testid="key-request-reset-duration-none">
											{t("keyRequestsAdmin.noGrant")}
										</SelectItem>
										{durationOptions.map((option) => (
											<SelectItem key={option.value} value={option.value} data-testid={`key-request-reset-duration-option-${option.value}`}>
												{option.label}
											</SelectItem>
										))}
									</SelectContent>
								</Select>
							)}
						/>
						{errors.reset_duration && (
							<p className="text-destructive text-sm" data-testid="key-request-reset-duration-error">
								{errors.reset_duration.message}
							</p>
						)}
					</div>
					{noGrantWarning && (
						<Alert variant="warning" data-testid="key-request-no-grant-warning">
							<AlertTriangle className="h-4 w-4" />
							<AlertDescription>{t("keyRequestsAdmin.noGrantWarning")}</AlertDescription>
						</Alert>
					)}
				</>
			)}

			{request.kind === "join_team" && (
				<Alert data-testid="key-request-join-confirm">
					<Info className="h-4 w-4" />
					<AlertDescription>{t("keyRequestsAdmin.joinTeamConfirm")}</AlertDescription>
				</Alert>
			)}

			{request.kind === "add_vk" && (
				<>
					<Alert data-testid="key-request-add-vk-hint">
						<AlertTriangle className="h-4 w-4" />
						<AlertDescription>
							<p>{t("keyRequestsAdmin.addVkHint")}</p>
							<p className="text-muted-foreground text-xs">{t("keyRequestsAdmin.addVkCreateHint")}</p>
						</AlertDescription>
					</Alert>
					<Button asChild variant="outline" size="sm" className="w-fit">
						<Link
							to="/workspace/config/api-keys"
							search={{
								create: "1",
								owner: "user",
								user_id: request.user_id,
								team_id: request.team_id,
								scope_team_id: request.team_id,
							}}
							target="_blank"
							rel="noreferrer"
							data-testid="key-request-add-vk-create-link"
						>
							<ExternalLink className="mr-1 h-3.5 w-3.5" />
							{t("keyRequestsAdmin.addVkCreateLink")}
						</Link>
					</Button>
					<div className="space-y-2">
						<Label htmlFor="key-request-virtual-key-id">{t("keyRequestsAdmin.virtualKeyId")}</Label>
						<Controller
							control={control}
							name="virtual_key_id"
							render={({ field }) => (
								<div id="key-request-virtual-key-id" data-testid="key-request-virtual-key-id">
									<VirtualKeySelector
										value={field.value ?? ""}
										onChange={field.onChange}
										filters={{
											user_id: request.user_id,
											team_id: request.team_id,
											scope_team_id: request.team_id,
										}}
										fallbackOption={
											request.virtual_key_id
												? {
														value: request.virtual_key_id,
														label: request.virtual_key_name || request.virtual_key_id,
													}
												: null
										}
										placeholder={t("keyRequestsAdmin.virtualKeyIdPlaceholder")}
									/>
								</div>
							)}
						/>
					</div>
				</>
			)}

			<div className="space-y-2">
				<Label htmlFor="key-request-decision-note">{t("keyRequestsAdmin.decisionNote")}</Label>
				<Textarea
					id="key-request-decision-note"
					rows={3}
					placeholder={t("keyRequestsAdmin.decisionNotePlaceholder")}
					{...register("decision_note")}
					data-testid="key-request-decision-note"
				/>
				{errors.decision_note && (
					<p className="text-destructive text-sm" data-testid="key-request-decision-note-error">
						{errors.decision_note.message}
					</p>
				)}
			</div>

			<div className="flex justify-end gap-2 pt-2">
				<Button type="button" variant="outline" onClick={onCancel} data-testid="key-request-dialog-cancel">
					{t("keyRequestsAdmin.cancel")}
				</Button>
				<Button type="submit" isLoading={isSubmitting} data-testid="key-request-approve-submit">
					{isSubmitting && <Loader2 className="mr-1 h-3 w-3 animate-spin" />}
					{t("keyRequestsAdmin.confirmApprove")}
				</Button>
			</div>
		</form>
	);
}

function RejectBody({
	request,
	isSubmitting,
	onReject,
	onCancel,
}: {
	request: KeyRequest;
	isSubmitting: boolean;
	onReject: (decisionNote: string) => void;
	onCancel: () => void;
}) {
	const { t } = useTranslation("governance-ui");
	const {
		register,
		handleSubmit,
		reset,
		formState: { errors },
	} = useForm<RejectKeyRequestFormSchema>({
		resolver: zodResolver(rejectKeyRequestSchema),
		defaultValues: { decision_note: "" },
	});

	useEffect(() => {
		reset({ decision_note: "" });
	}, [request.id, reset]);

	const onSubmit = (values: RejectKeyRequestFormSchema) => {
		onReject(values.decision_note.trim());
	};

	return (
		<form className="space-y-4" onSubmit={handleSubmit(onSubmit)} data-testid="key-request-reject-form">
			<div className="space-y-2">
				<Label htmlFor="key-request-decision-note">{t("keyRequestsAdmin.decisionNoteRequiredLabel")}</Label>
				<Textarea
					id="key-request-decision-note"
					rows={4}
					placeholder={t("keyRequestsAdmin.decisionNotePlaceholder")}
					{...register("decision_note")}
					data-testid="key-request-decision-note"
				/>
				{errors.decision_note && (
					<p className="text-destructive text-sm" data-testid="key-request-decision-note-error">
						{errors.decision_note.message}
					</p>
				)}
			</div>
			<div className="flex justify-end gap-2 pt-2">
				<Button type="button" variant="outline" onClick={onCancel} data-testid="key-request-dialog-cancel">
					{t("keyRequestsAdmin.cancel")}
				</Button>
				<Button type="submit" variant="destructive" isLoading={isSubmitting} data-testid="key-request-reject-submit">
					{isSubmitting && <Loader2 className="mr-1 h-3 w-3 animate-spin" />}
					{t("keyRequestsAdmin.confirmReject")}
				</Button>
			</div>
		</form>
	);
}

export function KeyRequestDecisionDialog({
	open,
	onOpenChange,
	mode,
	request,
	isSubmitting = false,
	onApprove,
	onReject,
}: KeyRequestDecisionDialogProps) {
	const { t } = useTranslation("governance-ui");
	const titleKey = mode === "approve" ? "keyRequestsAdmin.approveTitle" : "keyRequestsAdmin.rejectTitle";
	const descKey = mode === "approve" ? "keyRequestsAdmin.approveDesc" : "keyRequestsAdmin.rejectDesc";

	return (
		<Dialog open={open && !!request} onOpenChange={onOpenChange}>
			<DialogContent data-testid="key-request-decision-dialog">
				<DialogHeader>
					<DialogTitle>{t(titleKey)}</DialogTitle>
					<DialogDescription>
						{request
							? t(descKey, {
									kind: t(keyRequestKindLabelKey(request.kind)),
									team: request.team_name || request.team_id,
								})
							: ""}
					</DialogDescription>
				</DialogHeader>
				{request &&
					(mode === "approve" ? (
						<ApproveBody
							key={`approve-${request.id}`}
							request={request}
							isSubmitting={isSubmitting}
							onApprove={onApprove}
							onCancel={() => onOpenChange(false)}
						/>
					) : (
						<RejectBody
							key={`reject-${request.id}`}
							request={request}
							isSubmitting={isSubmitting}
							onReject={onReject}
							onCancel={() => onOpenChange(false)}
						/>
					))}
			</DialogContent>
		</Dialog>
	);
}