import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Badge } from "@/components/ui/badge";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Sheet, SheetContent, SheetDescription, SheetFooter, SheetHeader, SheetTitle } from "@/components/ui/sheet";
import {
	getErrorMessage,
	useDeleteTeamPricingProfileMutation,
	useListTeamPricingProfilesQuery,
	useUpsertTeamPricingProfileMutation,
} from "@/lib/store";
import type { TeamPricingProfile } from "@/lib/store/apis/reportsApi";
import { localizeTeamPricingError } from "@/lib/utils/reportMessages";
import { teamPricingProfileSchema, type TeamPricingProfileFormValues } from "@/lib/types/schemas";
import { zodResolver } from "@hookform/resolvers/zod";
import { Coins, Loader2, Pencil, RefreshCw, RotateCcw } from "lucide-react";
import { useEffect, useMemo, useState } from "react";
import { Controller, useForm } from "react-hook-form";
import { useTranslation } from "react-i18next";
import { toast } from "sonner";

interface TeamPricingProfileSectionProps {
	teamId: string;
}

export default function TeamPricingProfileSection({ teamId }: TeamPricingProfileSectionProps) {
	const { t } = useTranslation("governance-ui");
	const { data, isLoading, isError, error, refetch } = useListTeamPricingProfilesQuery();
	const profile: TeamPricingProfile | null = useMemo(
		() => (data?.rows ?? []).find((row) => row.team_id === teamId) ?? null,
		[data, teamId],
	);
	const [sheetOpen, setSheetOpen] = useState(false);

	return (
		<Card data-testid="team-pricing-profile">
			<CardHeader>
				<div className="flex flex-wrap items-start justify-between gap-2">
					<div>
						<CardTitle className="flex items-center gap-2 text-base">
							<Coins className="h-4 w-4" />
							{t("teams.pricingProfile.title")}
						</CardTitle>
						<CardDescription>{t("teams.pricingProfile.description")}</CardDescription>
					</div>
					<Button size="sm" variant="outline" onClick={() => setSheetOpen(true)} data-testid="team-pricing-profile-edit">
						<Pencil className="mr-1 h-3.5 w-3.5" />
						{t("teams.pricingProfile.edit")}
					</Button>
				</div>
			</CardHeader>
			<CardContent className="space-y-3">
				{isLoading ? (
					<div className="text-muted-foreground flex items-center gap-2 text-sm">
						<Loader2 className="h-4 w-4 animate-spin" />
						{t("teams.loading")}
					</div>
				) : isError ? (
					<div className="flex flex-wrap items-start justify-between gap-2">
						<p className="text-destructive text-sm" data-testid="team-pricing-profile-error" title={getErrorMessage(error)}>
							{localizeTeamPricingError(getErrorMessage(error), t)}
						</p>
						<Button type="button" variant="outline" size="sm" onClick={() => void refetch?.()} data-testid="team-pricing-profile-retry">
							<RefreshCw className="mr-1 h-3 w-3" />
							{t("common:action.retry")}
						</Button>
					</div>
				) : (
					<div className="flex flex-wrap items-center gap-2" data-testid="team-pricing-profile-badge">
						{profile ? (
							<>
								<Badge variant={profile.mode === "actual" ? "secondary" : "default"} data-testid="team-pricing-profile-badge-mode">
									{profile.mode === "actual"
										? t("teams.pricingProfile.modeActual")
										: t("teams.pricingProfile.badgeStandard", { margin: profile.margin_multiplier })}
								</Badge>
								<span className="text-muted-foreground text-xs" data-testid="team-pricing-profile-effective">
									{profile.mode === "actual"
										? t("teams.pricingProfile.actualEffectiveHint")
										: t("teams.pricingProfile.standardEffectiveHint")}
								</span>
							</>
						) : (
							<>
								<Badge variant="outline" data-testid="team-pricing-profile-badge-mode">
									{t("teams.pricingProfile.badgeDefault")}
								</Badge>
								<span className="text-muted-foreground text-xs" data-testid="team-pricing-profile-effective">
									{t("teams.pricingProfile.defaultEffectiveHint")}
								</span>
							</>
						)}
					</div>
				)}
			</CardContent>
			{sheetOpen && <TeamPricingProfileSheet teamId={teamId} profile={profile} open={sheetOpen} onOpenChange={setSheetOpen} />}
		</Card>
	);
}

function TeamPricingProfileSheet({
	teamId,
	profile,
	open,
	onOpenChange,
}: {
	teamId: string;
	profile: TeamPricingProfile | null;
	open: boolean;
	onOpenChange: (open: boolean) => void;
}) {
	const { t } = useTranslation("governance-ui");
	const [submitError, setSubmitError] = useState<string | null>(null);
	const submitErrorText = submitError ? localizeTeamPricingError(submitError, t) : null;
	const [upsertProfile, { isLoading: isSaving }] = useUpsertTeamPricingProfileMutation();
	const [deleteProfile, { isLoading: isResetting }] = useDeleteTeamPricingProfileMutation();

	const {
		register,
		control,
		handleSubmit,
		reset,
		formState: { errors },
	} = useForm<TeamPricingProfileFormValues>({
		resolver: zodResolver(teamPricingProfileSchema),
		defaultValues: {
			mode: profile?.mode ?? "standard",
			margin_multiplier: String(profile?.margin_multiplier ?? 1),
		},
	});

	useEffect(() => {
		reset({
			mode: profile?.mode ?? "standard",
			margin_multiplier: String(profile?.margin_multiplier ?? 1),
		});
	}, [profile, reset]);

	const onSave = handleSubmit(async (values) => {
		setSubmitError(null);
		try {
			await upsertProfile({
				teamID: teamId,
				body: {
					mode: values.mode,
					margin_multiplier: Number(values.margin_multiplier),
				},
			}).unwrap();
			toast.success(t("teams.pricingProfile.toastSaved"));
			onOpenChange(false);
		} catch (e) {
			setSubmitError(getErrorMessage(e));
		}
	});

	const onReset = async () => {
		setSubmitError(null);
		try {
			await deleteProfile(teamId).unwrap();
			toast.success(t("teams.pricingProfile.toastReset"));
			reset({ mode: "standard", margin_multiplier: "1" });
			onOpenChange(false);
		} catch (e) {
			setSubmitError(getErrorMessage(e));
		}
	};

	return (
		<Sheet open={open} onOpenChange={onOpenChange}>
			<SheetContent className="w-full sm:max-w-md" data-testid="team-pricing-profile-sheet">
				<SheetHeader>
					<SheetTitle>{t("teams.pricingProfile.editTitle")}</SheetTitle>
					<SheetDescription>{t("teams.pricingProfile.editDesc")}</SheetDescription>
				</SheetHeader>
				<form onSubmit={onSave} className="space-y-4 px-4 pb-4" noValidate>
					{submitError && (
						<p className="text-destructive text-xs" role="alert" data-testid="team-pricing-profile-form-error" title={submitError}>
							{submitErrorText}
						</p>
					)}
					<div className="space-y-2">
						<Label htmlFor="team-pricing-profile-mode">{t("teams.pricingProfile.modeLabel")}</Label>
						<Controller
							control={control}
							name="mode"
							render={({ field }) => (
								<Select value={field.value} onValueChange={field.onChange}>
									<SelectTrigger id="team-pricing-profile-mode" data-testid="team-pricing-profile-mode">
										<SelectValue />
									</SelectTrigger>
									<SelectContent>
										<SelectItem value="standard">{t("teams.pricingProfile.modeStandard")}</SelectItem>
										<SelectItem value="actual">{t("teams.pricingProfile.modeActual")}</SelectItem>
									</SelectContent>
								</Select>
							)}
						/>
						<p className="text-muted-foreground text-xs">{t("teams.pricingProfile.modeHint")}</p>
						{errors.mode && (
							<p className="text-destructive text-xs" data-testid="team-pricing-profile-mode-error">
								{errors.mode.message}
							</p>
						)}
					</div>
					<div className="space-y-2">
						<Label htmlFor="team-pricing-profile-margin">{t("teams.pricingProfile.marginLabel")}</Label>
						<Input
							id="team-pricing-profile-margin"
							type="number"
							step="any"
							aria-invalid={!!errors.margin_multiplier}
							data-testid="team-pricing-profile-margin"
							{...register("margin_multiplier")}
						/>
						<p className="text-muted-foreground text-xs">{t("teams.pricingProfile.marginHint")}</p>
						{errors.margin_multiplier && (
							<p className="text-destructive text-xs" data-testid="team-pricing-profile-margin-error">
								{errors.margin_multiplier.message}
							</p>
						)}
					</div>
					<SheetFooter className="px-0">
						<Button
							type="button"
							variant="outline"
							onClick={onReset}
							disabled={!profile || isSaving || isResetting}
							isLoading={isResetting}
							aria-label={t("teams.pricingProfile.reset")}
							data-testid="team-pricing-profile-reset"
						>
							<RotateCcw className="mr-1 h-3.5 w-3.5" />
							{t("teams.pricingProfile.reset")}
						</Button>
						<Button type="button" variant="ghost" onClick={() => onOpenChange(false)}>
							{t("teams.cancel")}
						</Button>
						<Button type="submit" isLoading={isSaving} data-testid="team-pricing-profile-save">
							{t("teams.save")}
						</Button>
					</SheetFooter>
				</form>
			</SheetContent>
		</Sheet>
	);
}