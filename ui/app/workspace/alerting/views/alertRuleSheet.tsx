import { CustomerSelector } from "@/components/entitySelectors/customerSelector";
import { ModelConfigSelector } from "@/components/entitySelectors/modelConfigSelector";
import { TeamSelector } from "@/components/entitySelectors/teamSelector";
import { UserSelector } from "@/components/entitySelectors/userSelector";
import { VirtualKeySelector } from "@/components/entitySelectors/virtualKeySelector";
import { WebhookEndpointSelector } from "@/components/entitySelectors/webhookEndpointSelector";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Sheet, SheetContent, SheetDescription, SheetFooter, SheetHeader, SheetTitle } from "@/components/ui/sheet";
import { getErrorMessage, useGetWebhookEndpointQuery } from "@/lib/store";
import { alertWebhookEventForMetric, type AlertMetric, type AlertRule, type AlertRuleUpsertRequest } from "@/lib/store/apis/alertingApi";
import { alertRuleFormSchema, type AlertRuleFormValues } from "@/lib/types/schemas";
import { zodResolver } from "@hookform/resolvers/zod";
import { Plus, Trash2 } from "lucide-react";
import { useEffect, useMemo, useState } from "react";
import { Controller, useFieldArray, useForm, useWatch } from "react-hook-form";
import { useTranslation } from "react-i18next";
import { type AlertTranslate, localizeAlertError } from "./alertMessages";

const SCOPE_OPTIONS: AlertRuleFormValues["scope_type"][] = ["global", "team", "customer", "virtual_key", "user", "model"];
// Every metric with an evaluator is offered; cache_miss_rate has none and is
// rejected by the backend with 422, so it stays hidden.
const METRIC_OPTIONS: AlertRuleFormValues["metric"][] = [
	"budget_usage_percent",
	"budget_usage_amount",
	"spend_rate",
	"error_rate",
	"rate_limit_rate",
	"latency_p95_ms",
];
const COMPARISON_OPTIONS: AlertRuleFormValues["comparison"][] = ["gte", "lte"];
const STATUS_OPTIONS: AlertRuleFormValues["status"][] = ["enabled", "disabled"];
const SEVERITY_OPTIONS: AlertRuleFormValues["severity"][] = ["info", "warning", "critical"];

function toFormValues(rule: AlertRule | null): AlertRuleFormValues {
	if (!rule) {
		return {
			name: "",
			scope_type: "global",
			scope_id: "",
			metric: "budget_usage_percent",
			threshold: "",
			comparison: "gte",
			cooldown_minutes: "15",
			status: "enabled",
			severity: "warning",
			channels: [{ type: "webhook", webhook_id: "" }],
		};
	}
	const metric = METRIC_OPTIONS.includes(rule.metric as AlertRuleFormValues["metric"])
		? (rule.metric as AlertRuleFormValues["metric"])
		: "budget_usage_percent";
	return {
		name: rule.name,
		scope_type: rule.scope_type,
		scope_id: rule.scope_id,
		metric,
		threshold: String(rule.threshold),
		comparison: rule.comparison,
		cooldown_minutes: String(rule.cooldown_minutes),
		status: rule.status,
		severity: rule.severity ?? "warning",
		channels: rule.channels.length
			? rule.channels.map((channel) => ({ type: "webhook" as const, webhook_id: channel.webhook_id ?? "" }))
			: [{ type: "webhook", webhook_id: "" }],
	};
}

interface AlertRuleSheetProps {
	open: boolean;
	onOpenChange: (open: boolean) => void;
	rule: AlertRule | null;
	onSubmit: (body: AlertRuleUpsertRequest) => Promise<void>;
	isSubmitting: boolean;
}

export function AlertRuleSheet({ open, onOpenChange, rule, onSubmit, isSubmitting }: AlertRuleSheetProps) {
	const { t } = useTranslation("alerting");
	const [submitError, setSubmitError] = useState<string | null>(null);

	const {
		register,
		control,
		handleSubmit,
		reset,
		setValue,
		formState: { errors },
	} = useForm<AlertRuleFormValues>({
		resolver: zodResolver(alertRuleFormSchema),
		defaultValues: toFormValues(rule),
	});
	const { fields, append, remove } = useFieldArray({ control, name: "channels" });

	const scopeType = useWatch({ control, name: "scope_type" });
	const metric = useWatch({ control, name: "metric" });
	const watchedChannels = useWatch({ control, name: "channels" });

	useEffect(() => {
		if (!open) return;
		setSubmitError(null);
		reset(toFormValues(rule));
	}, [open, rule, reset]);

	const scopeFallback = useMemo(() => {
		if (!rule || rule.scope_type === "global" || !rule.scope_id) return null;
		return { value: rule.scope_id, label: rule.scope_id };
	}, [rule]);

	const channelFallbacks = useMemo(() => {
		const map: Record<number, { value: string; label: string }> = {};
		(rule?.channels ?? []).forEach((channel, index) => {
			if (channel.webhook_id) {
				map[index] = { value: channel.webhook_id, label: channel.webhook_id };
			}
		});
		return map;
	}, [rule]);

	const channelsRootError = (() => {
		const raw = errors.channels as unknown as { message?: string; root?: { message?: string } } | undefined;
		return raw?.root?.message ?? raw?.message;
	})();

	const onValid = handleSubmit(async (values) => {
		setSubmitError(null);
		const body: AlertRuleUpsertRequest = {
			name: values.name.trim(),
			scope_type: values.scope_type,
			scope_id: values.scope_type === "global" ? "" : values.scope_id.trim(),
			metric: values.metric,
			threshold: Number(values.threshold),
			comparison: values.comparison,
			cooldown_minutes: Number(values.cooldown_minutes),
			status: values.status,
			severity: values.severity,
			channels: values.channels.map((channel) => ({ type: "webhook", webhook_id: channel.webhook_id.trim() })),
		};
		try {
			await onSubmit(body);
		} catch (error) {
			setSubmitError(localizeAlertError(getErrorMessage(error), t));
		}
	});

	return (
		<Sheet open={open} onOpenChange={onOpenChange}>
			<SheetContent className="w-full sm:max-w-xl" data-testid="alerting-sheet">
				<SheetHeader>
					<SheetTitle>{rule ? t("editRule") : t("createRule")}</SheetTitle>
					<SheetDescription>{t("sheetDesc")}</SheetDescription>
				</SheetHeader>
				<form onSubmit={onValid} className="space-y-4 px-4 pb-4" noValidate>
					{submitError && (
						<p className="text-destructive text-xs" role="alert" data-testid="alerting-form-error">
							{submitError}
						</p>
					)}

					<div className="space-y-2">
						<Label htmlFor="alert-name">{t("field_name")}</Label>
						<Input id="alert-name" aria-invalid={!!errors.name} data-testid="alerting-name" {...register("name")} />
						{errors.name && (
							<p className="text-destructive text-xs" data-testid="alerting-name-error">
								{errors.name.message}
							</p>
						)}
					</div>

					<div className="grid grid-cols-2 gap-3">
						<div className="space-y-2">
							<Label htmlFor="alert-scope-type">{t("field_scope_type")}</Label>
							<Controller
								control={control}
								name="scope_type"
								render={({ field }) => (
									<Select
										value={field.value}
										onValueChange={(value) => {
											field.onChange(value);
											setValue("scope_id", "");
										}}
									>
										<SelectTrigger id="alert-scope-type" data-testid="alerting-scope-type">
											<SelectValue />
										</SelectTrigger>
										<SelectContent>
											{SCOPE_OPTIONS.map((option) => (
												<SelectItem key={option} value={option}>
													{t(`scope_${option}`)}
												</SelectItem>
											))}
										</SelectContent>
									</Select>
								)}
							/>
						</div>
						{scopeType !== "global" && (
							<div className="space-y-2">
								<Label>{t("field_scope_id")}</Label>
								<div data-testid="alerting-scope-id">
									<Controller
										control={control}
										name="scope_id"
										render={({ field }) => {
											const fallbackOption = rule?.scope_type === scopeType ? scopeFallback : null;
											if (scopeType === "team") {
												return <TeamSelector value={field.value} onChange={field.onChange} fallbackOption={fallbackOption} />;
											}
											if (scopeType === "customer") {
												return <CustomerSelector value={field.value} onChange={field.onChange} fallbackOption={fallbackOption} />;
											}
											if (scopeType === "virtual_key") {
												return <VirtualKeySelector value={field.value} onChange={field.onChange} fallbackOption={fallbackOption} />;
											}
											if (scopeType === "user") {
												return <UserSelector value={field.value} onChange={field.onChange} fallbackOption={fallbackOption} />;
											}
											if (scopeType === "model") {
												return <ModelConfigSelector value={field.value} onChange={field.onChange} fallbackOption={fallbackOption} />;
											}
											return <span className="text-muted-foreground text-xs">{t("scope_global")}</span>;
										}}
									/>
								</div>
								{errors.scope_id && (
									<p className="text-destructive text-xs" data-testid="alerting-scope-id-error">
										{errors.scope_id.message}
									</p>
								)}
							</div>
						)}
					</div>

					<div className="grid grid-cols-3 gap-3">
						<div className="col-span-2 space-y-2">
							<Label htmlFor="alert-metric">{t("field_metric")}</Label>
							<Controller
								control={control}
								name="metric"
								render={({ field }) => (
									<Select value={field.value} onValueChange={field.onChange}>
										<SelectTrigger id="alert-metric" data-testid="alerting-metric">
											<SelectValue />
										</SelectTrigger>
										<SelectContent>
											{METRIC_OPTIONS.map((option) => (
												<SelectItem key={option} value={option}>
													{t(`metric_${option}`)}
												</SelectItem>
											))}
										</SelectContent>
									</Select>
								)}
							/>
							{errors.metric && (
								<p className="text-destructive text-xs" data-testid="alerting-metric-error">
									{errors.metric.message}
								</p>
							)}
						</div>
						<div className="space-y-2">
							<Label htmlFor="alert-status">{t("field_status")}</Label>
							<Controller
								control={control}
								name="status"
								render={({ field }) => (
									<Select value={field.value} onValueChange={field.onChange}>
										<SelectTrigger id="alert-status" data-testid="alerting-status">
											<SelectValue />
										</SelectTrigger>
										<SelectContent>
											{STATUS_OPTIONS.map((option) => (
												<SelectItem key={option} value={option}>
													{t(`status_${option}`)}
												</SelectItem>
											))}
										</SelectContent>
									</Select>
								)}
							/>
						</div>
					</div>

					<div className="grid grid-cols-4 gap-3">
						<div className="space-y-2">
							<Label htmlFor="alert-severity">{t("field_severity")}</Label>
							<Controller
								control={control}
								name="severity"
								render={({ field }) => (
									<Select value={field.value} onValueChange={field.onChange}>
										<SelectTrigger id="alert-severity" data-testid="alerting-severity">
											<SelectValue />
										</SelectTrigger>
										<SelectContent>
											{SEVERITY_OPTIONS.map((option) => (
												<SelectItem key={option} value={option}>
													{t(`severity_${option}`)}
												</SelectItem>
											))}
										</SelectContent>
									</Select>
								)}
							/>
							{errors.severity && (
								<p className="text-destructive text-xs" data-testid="alerting-severity-error">
									{errors.severity.message}
								</p>
							)}
						</div>
						<div className="space-y-2">
							<Label htmlFor="alert-comparison">{t("field_comparison")}</Label>
							<Controller
								control={control}
								name="comparison"
								render={({ field }) => (
									<Select value={field.value} onValueChange={field.onChange}>
										<SelectTrigger id="alert-comparison" data-testid="alerting-comparison">
											<SelectValue />
										</SelectTrigger>
										<SelectContent>
											{COMPARISON_OPTIONS.map((option) => (
												<SelectItem key={option} value={option}>
													{t(`comparison_${option}`)}
												</SelectItem>
											))}
										</SelectContent>
									</Select>
								)}
							/>
							{errors.comparison && (
								<p className="text-destructive text-xs" data-testid="alerting-comparison-error">
									{errors.comparison.message}
								</p>
							)}
						</div>
						<div className="space-y-2">
							<Label htmlFor="alert-threshold">{t("field_threshold")}</Label>
							<Input
								id="alert-threshold"
								type="text"
								inputMode="decimal"
								aria-invalid={!!errors.threshold}
								data-testid="alerting-threshold"
								{...register("threshold")}
							/>
							{errors.threshold && (
								<p className="text-destructive text-xs" data-testid="alerting-threshold-error">
									{errors.threshold.message}
								</p>
							)}
						</div>
						<div className="space-y-2">
							<Label htmlFor="alert-cooldown">{t("field_cooldown")}</Label>
							<Input
								id="alert-cooldown"
								type="text"
								inputMode="numeric"
								aria-invalid={!!errors.cooldown_minutes}
								data-testid="alerting-cooldown"
								{...register("cooldown_minutes")}
							/>
							{errors.cooldown_minutes && (
								<p className="text-destructive text-xs" data-testid="alerting-cooldown-error">
									{errors.cooldown_minutes.message}
								</p>
							)}
						</div>
					</div>

					<div className="space-y-2">
						<div className="flex items-center justify-between">
							<Label>{t("field_channels")}</Label>
							<Button
								type="button"
								variant="ghost"
								size="sm"
								onClick={() => append({ type: "webhook", webhook_id: "" })}
								data-testid="alerting-add-channel"
							>
								<Plus className="mr-1 h-3 w-3" /> {t("addChannel")}
							</Button>
						</div>
						<p className="text-muted-foreground text-xs">{t("channelsHint")}</p>
						<div className="space-y-2">
							{fields.map((field, index) => {
								const itemError = errors.channels?.[index]?.webhook_id?.message;
								const webhookID = watchedChannels?.[index]?.webhook_id ?? "";
								return (
									<div key={field.id} className="space-y-1" data-testid={`alerting-channel-${index}`}>
										<div className="flex items-center gap-2">
											<span className="text-muted-foreground w-24 shrink-0 text-xs">{t("channel_webhook")}</span>
											<div className="flex-1">
												<Controller
													control={control}
													name={`channels.${index}.webhook_id`}
													render={({ field: webhookField }) => (
														<WebhookEndpointSelector
															value={webhookField.value}
															onChange={webhookField.onChange}
															fallbackOption={channelFallbacks[index] ?? null}
															placeholder={t("channelPlaceholder")}
														/>
													)}
												/>
											</div>
											<Button
												type="button"
												variant="ghost"
												size="icon"
												disabled={fields.length === 1}
												onClick={() => remove(index)}
												aria-label={t("removeChannel")}
												data-testid={`alerting-channel-${index}-remove`}
											>
												<Trash2 className="h-4 w-4" />
											</Button>
										</div>
										{itemError && (
											<p className="text-destructive text-xs" data-testid={`alerting-channel-${index}-error`}>
												{itemError}
											</p>
										)}
										<ChannelSubscriptionHint index={index} webhookID={webhookID} metric={metric} t={t} />
									</div>
								);
							})}
						</div>
						{channelsRootError && (
							<p className="text-destructive text-xs" data-testid="alerting-channels-error">
								{channelsRootError}
							</p>
						)}
					</div>

					<SheetFooter className="px-0">
						<Button type="button" variant="ghost" onClick={() => onOpenChange(false)}>
							{t("cancel")}
						</Button>
						<Button type="submit" isLoading={isSubmitting} data-testid="alerting-submit">
							{rule ? t("save") : t("create")}
						</Button>
					</SheetFooter>
				</form>
			</SheetContent>
		</Sheet>
	);
}

function ChannelSubscriptionHint({
	index,
	webhookID,
	metric,
	t,
}: {
	index: number;
	webhookID: string;
	metric: AlertMetric;
	t: AlertTranslate;
}) {
	const { data: endpoint, isError } = useGetWebhookEndpointQuery(webhookID, { skip: !webhookID });
	if (!webhookID) return null;
	const requiredEvent = alertWebhookEventForMetric(metric);
	let hint: string | null = null;
	if (isError) {
		hint = t("channelHintNotFound");
	} else if (endpoint) {
		if (endpoint.disabled) {
			hint = t("channelHintDisabled");
		} else if (!(endpoint.events as string[]).includes(requiredEvent)) {
			hint = t("channelHintNotSubscribed", { event: requiredEvent });
		}
	}
	if (!hint) return null;
	return (
		<p className="text-xs text-amber-600 dark:text-amber-400" data-testid={`alerting-channel-${index}-hint`}>
			{hint}
		</p>
	);
}