import { Alert, AlertDescription } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Sheet, SheetContent, SheetDescription, SheetFooter, SheetHeader, SheetTitle } from "@/components/ui/sheet";
import { Textarea } from "@/components/ui/textarea";
import { getErrorMessage, useMemberMeQuery, useSubmitKeyRequestMutation } from "@/lib/store";
import { AddVkRequestFormSchema, addVkRequestSchema } from "@/lib/types/schemas";
import { normalizeActiveMemberTeams } from "@/lib/utils/keyRequestDisplay";
import { zodResolver } from "@hookform/resolvers/zod";
import { AlertTriangle, KeyRound, Loader2 } from "lucide-react";
import { useEffect, useMemo } from "react";
import { Controller, useForm } from "react-hook-form";
import { useTranslation } from "react-i18next";
import { toast } from "sonner";

export interface AddVkSheetProps {
	open: boolean;
	onOpenChange: (open: boolean) => void;
	onSubmitted?: () => void;
}

export function AddVkSheet({ open, onOpenChange, onSubmitted }: AddVkSheetProps) {
	const { t } = useTranslation("governance-ui");
	const me = useMemberMeQuery();
	const activeTeams = useMemo(() => normalizeActiveMemberTeams(me.data?.teams), [me.data]);
	const [submit, { isLoading }] = useSubmitKeyRequestMutation();

	const {
		register,
		control,
		handleSubmit,
		reset,
		formState: { errors },
	} = useForm<AddVkRequestFormSchema>({
		resolver: zodResolver(addVkRequestSchema),
		defaultValues: { team_id: "", purpose: "", requested_models: "" },
	});

	useEffect(() => {
		if (!open) return;
		reset({ team_id: activeTeams[0]?.id ?? "", purpose: "", requested_models: "" });
	}, [open, activeTeams, reset]);

	const onSubmit = async (values: AddVkRequestFormSchema) => {
		const models = (values.requested_models ?? "")
			.split(",")
			.map((model) => model.trim())
			.filter(Boolean);
		try {
			await submit({
				kind: "add_vk",
				team_id: values.team_id,
				purpose: values.purpose,
				...(models.length > 0 ? { requested_models: models } : {}),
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
			<SheetContent data-testid="member-add-vk-sheet">
				<SheetHeader>
					<SheetTitle className="flex items-center gap-2">
						<KeyRound className="h-4 w-4" />
						{t("users.keyRequests.addVkTitle")}
					</SheetTitle>
					<SheetDescription>{t("users.keyRequests.addVkDesc")}</SheetDescription>
				</SheetHeader>

				<form className="mt-6 space-y-4" onSubmit={handleSubmit(onSubmit)}>
					{!me.isLoading && activeTeams.length === 0 && (
						<Alert variant="destructive" data-testid="add-vk-no-teams">
							<AlertTriangle className="h-4 w-4" />
							<AlertDescription>{t("users.keyRequests.noActiveTeams")}</AlertDescription>
						</Alert>
					)}

					<div className="space-y-2">
						<Label htmlFor="add-vk-team">{t("users.keyRequests.team")}</Label>
						<Controller
							control={control}
							name="team_id"
							render={({ field }) => (
								<Select value={field.value} onValueChange={field.onChange}>
									<SelectTrigger id="add-vk-team" className="w-full" data-testid="add-vk-team">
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
							<p className="text-destructive text-sm" data-testid="add-vk-team-error">
								{errors.team_id.message}
							</p>
						)}
					</div>

					<div className="space-y-2">
						<Label htmlFor="add-vk-purpose">{t("users.keyRequests.purpose")}</Label>
						<Textarea
							id="add-vk-purpose"
							rows={4}
							placeholder={t("users.keyRequests.purposePlaceholder")}
							{...register("purpose")}
							data-testid="add-vk-purpose"
						/>
						{errors.purpose && (
							<p className="text-destructive text-sm" data-testid="add-vk-purpose-error">
								{errors.purpose.message}
							</p>
						)}
					</div>

					<div className="space-y-2">
						<Label htmlFor="add-vk-models">{t("users.keyRequests.requestedModels")}</Label>
						<Input
							id="add-vk-models"
							placeholder={t("users.keyRequests.requestedModelsPlaceholder")}
							{...register("requested_models")}
							data-testid="add-vk-models"
						/>
						{errors.requested_models && (
							<p className="text-destructive text-sm" data-testid="add-vk-models-error">
								{errors.requested_models.message}
							</p>
						)}
						<p className="text-muted-foreground text-xs">{t("users.keyRequests.requestedModelsHint")}</p>
					</div>

					<SheetFooter>
						<Button type="button" variant="outline" onClick={() => onOpenChange(false)} data-testid="add-vk-cancel">
							{t("users.keyRequests.cancel")}
						</Button>
						<Button type="submit" isLoading={isLoading} disabled={activeTeams.length === 0} data-testid="add-vk-submit">
							{isLoading && <Loader2 className="mr-1 h-3 w-3 animate-spin" />}
							{t("users.keyRequests.submit")}
						</Button>
					</SheetFooter>
				</form>
			</SheetContent>
		</Sheet>
	);
}