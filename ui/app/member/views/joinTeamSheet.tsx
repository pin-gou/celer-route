import { MemberTeamSelector } from "@/components/entitySelectors/memberTeamSelector";
import { Button } from "@/components/ui/button";
import { Label } from "@/components/ui/label";
import { Sheet, SheetContent, SheetDescription, SheetFooter, SheetHeader, SheetTitle } from "@/components/ui/sheet";
import { Textarea } from "@/components/ui/textarea";
import { getErrorMessage, useSubmitKeyRequestMutation } from "@/lib/store";
import { JoinTeamRequestFormSchema, joinTeamRequestSchema } from "@/lib/types/schemas";
import { zodResolver } from "@hookform/resolvers/zod";
import { Loader2, UserPlus } from "lucide-react";
import { useEffect } from "react";
import { Controller, useForm } from "react-hook-form";
import { useTranslation } from "react-i18next";
import { toast } from "sonner";

// Join-team sheet — opened from /member/home and /member/requests when a
// member wants to request access to a team they don't belong to. The team
// picker reads GET /api/member/teams (joinable teams only) so members never
// have to paste a UUID. The backend handler at /api/member/key-requests
// enforces the membership state and rejects the request if the caller is
// already an active member.
export interface JoinTeamSheetProps {
	open: boolean;
	onOpenChange: (open: boolean) => void;
	defaultTeamId?: string;
	onSubmitted?: () => void;
}

export function JoinTeamSheet({ open, onOpenChange, defaultTeamId = "", onSubmitted }: JoinTeamSheetProps) {
	const { t } = useTranslation("governance-ui");
	const [submit, { isLoading }] = useSubmitKeyRequestMutation();

	const {
		control,
		register,
		handleSubmit,
		reset,
		formState: { errors },
	} = useForm<JoinTeamRequestFormSchema>({
		resolver: zodResolver(joinTeamRequestSchema),
		defaultValues: { team_id: defaultTeamId, purpose: "" },
	});

	useEffect(() => {
		if (open) {
			reset({ team_id: defaultTeamId, purpose: "" });
		}
	}, [open, defaultTeamId, reset]);

	const onSubmit = async (values: JoinTeamRequestFormSchema) => {
		try {
			await submit({
				kind: "join_team",
				team_id: values.team_id,
				purpose: values.purpose,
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
			<SheetContent data-testid="member-join-team-sheet">
				<SheetHeader>
					<SheetTitle className="flex items-center gap-2">
						<UserPlus className="h-4 w-4" />
						{t("users.keyRequests.joinTitle")}
					</SheetTitle>
					<SheetDescription>{t("users.keyRequests.joinDesc")}</SheetDescription>
				</SheetHeader>

				<form className="mt-6 space-y-4" onSubmit={handleSubmit(onSubmit)}>
					<div className="space-y-2">
						<Label htmlFor="join-team-id" className="text-sm font-medium">
							{t("users.keyRequests.teamId")}
						</Label>
						<Controller
							control={control}
							name="team_id"
							render={({ field }) => (
								<div data-testid="join-team-selector">
									<div data-testid="join-team-id-input">
										<MemberTeamSelector
											value={field.value}
											onChange={field.onChange}
											placeholder={t("users.keyRequests.selectTeam")}
											fallbackOption={defaultTeamId ? { value: defaultTeamId, label: defaultTeamId } : null}
										/>
									</div>
								</div>
							)}
						/>
						{errors.team_id && (
							<p className="text-destructive text-sm" data-testid="join-team-team-error">
								{errors.team_id.message}
							</p>
						)}
					</div>

					<div className="space-y-2">
						<Label htmlFor="join-purpose" className="text-sm font-medium">
							{t("users.keyRequests.purpose")}
						</Label>
						<Textarea
							id="join-purpose"
							{...register("purpose")}
							placeholder={t("users.keyRequests.purposePlaceholder")}
							rows={4}
							data-testid="join-purpose-input"
						/>
						{errors.purpose && (
							<p className="text-destructive text-sm" data-testid="join-purpose-error">
								{errors.purpose.message}
							</p>
						)}
						<p className="text-muted-foreground text-xs">{t("users.keyRequests.purposeHint")}</p>
					</div>

					<SheetFooter>
						<Button type="button" variant="outline" onClick={() => onOpenChange(false)} data-testid="join-team-cancel">
							{t("users.keyRequests.cancel")}
						</Button>
						<Button type="submit" isLoading={isLoading} data-testid="join-team-submit">
							{isLoading && <Loader2 className="mr-1 h-3 w-3 animate-spin" />}
							{t("users.keyRequests.submit")}
						</Button>
					</SheetFooter>
				</form>
			</SheetContent>
		</Sheet>
	);
}