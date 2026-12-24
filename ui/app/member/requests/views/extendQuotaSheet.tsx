import { Alert, AlertDescription } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Sheet, SheetContent, SheetDescription, SheetFooter, SheetHeader, SheetTitle } from "@/components/ui/sheet";
import { Textarea } from "@/components/ui/textarea";
import { getBudgetResetDurationOptions } from "@/lib/constants/governance";
import { getErrorMessage, useMemberMeQuery, useSubmitKeyRequestMutation } from "@/lib/store";
import { ExtendQuotaRequestFormSchema, extendQuotaRequestSchema } from "@/lib/types/schemas";
import { normalizeActiveMemberTeams } from "@/lib/utils/keyRequestDisplay";
import { zodResolver } from "@hookform/resolvers/zod";
import { AlertTriangle, Gauge, Loader2 } from "lucide-react";
import { useEffect, useMemo } from "react";
import { Controller, useForm } from "react-hook-form";
import { useTranslation } from "react-i18next";
import { toast } from "sonner";

export interface ExtendQuotaSheetProps {
	open: boolean;
	onOpenChange: (open: boolean) => void;
	onSubmitted?: () => void;
}

export function ExtendQuotaSheet({ open, onOpenChange, onSubmitted }: ExtendQuotaSheetProps) {
	const { t } = useTranslation("governance-ui");
	const me = useMemberMeQuery();
	const activeTeams = useMemo(() => normalizeActiveMemberTeams(me.data?.teams), [me.data]);
	const durationOptions = useMemo(() => getBudgetResetDurationOptions(t), [t]);
	const [submit, { isLoading }] = useSubmitKeyRequestMutation();

	const {
		register,
		control,
		handleSubmit,
		reset,
		formState: { errors },
	} = useForm<ExtendQuotaRequestFormSchema>({
		resolver: zodResolver(extendQuotaRequestSchema),
		defaultValues: { team_id: "", budget_limit: "", reset_duration: "1M", purpose: "" },
	});

	useEffect(() => {
		if (!open) return;
		reset({ team_id: activeTeams[0]?.id ?? "", budget_limit: "", reset_duration: "1M", purpose: "" });
	}, [open, activeTeams, reset]);

	const onSubmit = async (values: ExtendQuotaRequestFormSchema) => {
		try {
			await submit({
				kind: "extend_quota",
				team_id: values.team_id,
				purpose: values.purpose,
				budget_limit: Number(values.budget_limit),
			}).unwrap();
			toast.success(t("users.keyRequests.submitted"));
			onOpenChange(false);
			onSubmitted?.();
		} catch (e) {
			toast.error(getErrorMessage(e));
		}
	};

	return (
		<Sheet open={open} onOpenChange={onOpenChange}>
			<SheetContent data-testid="member-extend-quota-sheet">
				<SheetHeader>
					<SheetTitle className="flex items-center gap-2">
						<Gauge className="h-4 w-4" />
						{t("users.keyRequests.extendQuotaTitle")}
					</SheetTitle>
					<SheetDescription>{t("users.keyRequests.extendQuotaDesc")}</SheetDescription>
				</SheetHeader>

				<form className="mt-6 space-y-4" onSubmit={handleSubmit(onSubmit)}>
					{!me.isLoading && activeTeams.length === 0 && (
						<Alert variant="destructive" data-testid="extend-quota-no-teams">
							<AlertTriangle className="h-4 w-4" />
							<AlertDescription>{t("users.keyRequests.noActiveTeams")}</AlertDescription>
						</Alert>
					)}

					<div className="space-y-2">
						<Label htmlFor="extend-quota-team">{t("users.keyRequests.team")}</Label>
						<Controller
							control={control}
							name="team_id"
							render={({ field }) => (
								<Select value={field.value} onValueChange={field.onChange}>
									<SelectTrigger id="extend-quota-team" className="w-full" data-testid="extend-quota-team">
										<SelectValue placeholder={t("users.keyRequests.selectActiveTeam")} />
									</SelectTrigger>
									<SelectContent>
										{activeTeams.map((team) => (
											<SelectItem key={team.id} value={team.id}>
												{team.name}
											</SelectItem>
										))}
									</SelectContent>
								</Select>
							)}
						/>
						{errors.team_id && (
							<p className="text-destructive text-sm" data-testid="extend-quota-team-error">
								{errors.team_id.message}
							</p>
						)}
					</div>

					<div className="space-y-2">
						<Label htmlFor="extend-quota-budget">{t("users.keyRequests.budgetLimit")}</Label>
						<Input
							id="extend-quota-budget"
							inputMode="decimal"
							placeholder={t("users.keyRequests.budgetLimitPlaceholder")}
							{...register("budget_limit")}
							data-testid="extend-quota-budget"
						/>
						{errors.budget_limit && (
							<p className="text-destructive text-sm" data-testid="extend-quota-budget-error">
								{errors.budget_limit.message}
							</p>
						)}
					</div>

					<div className="space-y-2">
						<Label htmlFor="extend-quota-reset-duration">{t("users.keyRequests.resetDuration")}</Label>
						<Controller
							control={control}
							name="reset_duration"
							render={({ field }) => (
								<Select value={field.value} onValueChange={field.onChange}>
									<SelectTrigger id="extend-quota-reset-duration" className="w-full" data-testid="extend-quota-reset-duration">
										<SelectValue placeholder={t("users.keyRequests.resetDurationPlaceholder")} />
									</SelectTrigger>
									<SelectContent>
										{durationOptions.map((option) => (
											<SelectItem key={option.value} value={option.value}>
												{option.label}
											</SelectItem>
										))}
									</SelectContent>
								</Select>
							)}
						/>
						{errors.reset_duration && (
							<p className="text-destructive text-sm" data-testid="extend-quota-reset-duration-error">
								{errors.reset_duration.message}
							</p>
						)}
					</div>

					<div className="space-y-2">
						<Label htmlFor="extend-quota-purpose">{t("users.keyRequests.purpose")}</Label>
						<Textarea
							id="extend-quota-purpose"
							rows={4}
							placeholder={t("users.keyRequests.purposePlaceholder")}
							{...register("purpose")}
							data-testid="extend-quota-purpose"
						/>
						{errors.purpose && (
							<p className="text-destructive text-sm" data-testid="extend-quota-purpose-error">
								{errors.purpose.message}
							</p>
						)}
					</div>

					<SheetFooter>
						<Button type="button" variant="outline" onClick={() => onOpenChange(false)} data-testid="extend-quota-cancel">
							{t("users.keyRequests.cancel")}
						</Button>
						<Button type="submit" isLoading={isLoading} disabled={activeTeams.length === 0} data-testid="extend-quota-submit">
							{isLoading && <Loader2 className="mr-1 h-3 w-3 animate-spin" />}
							{t("users.keyRequests.submit")}
						</Button>
					</SheetFooter>
				</form>
			</SheetContent>
		</Sheet>
	);
}