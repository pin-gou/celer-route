import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader } from "@/components/ui/card";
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
import { Coins, Pencil, RotateCcw } from "lucide-react";
import { useEffect, useMemo, useState } from "react";
import { Controller, useForm } from "react-hook-form";
import { useTranslation } from "react-i18next";
import { toast } from "sonner";
import { TeamSectionErrorState, TeamSectionSkeleton } from "./teamSectionStates";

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
				<div className="flex flex-wrap items-start justify-between gap-3">
					<div className="min-w-0 space-y-1">
						<h2 className="flex items-center gap-2 text-base leading-none font-semibold">
							<Coins className="h-4 w-4" />
							{t("teams.pricingProfile.title")}
						</h2>
						<CardDescription>{t("teams.pricingProfile.description")}</CardDescription>
					</div>
					<Button size="sm" variant="outline" onClick={() => setSheetOpen(true)} data-testid="team-pricing-profile-edit">
						<Pencil className="h-3.5 w-3.5" />
						{t("teams.pricingProfile.edit")}
					</Button>
				</div>
			</CardHeader>
			<CardContent className="space-y-3">
				{isLoading ? (
					<TeamSectionSkeleton rows={2} testId="team-pricing-profile-loading" />
				) : isError ? (
					<TeamSectionErrorState
						testId="team-pricing-profile-error"
						message={localizeTeamPricingError(getErrorMessage(error), t)}
						onRetry={() => void refetch?.()}
						retryTestId="team-pricing-profile-retry"
					/>
				) : (
					<div
						className="border-border bg-muted/40 flex flex-wrap items-center gap-2 rounded-sm border px-3 py-2"
						data-testid="team-pricing-profile-badge"
					>
						{profile ? (
							<>
								<Badge variant={profile.mode === "actual" ? "secondary" : "default"} data-testid="team-pricing-profile-badge-mode">
									{profile.mode === "actual"
										? t("teams.pricingProfile.modeActual")
										: t("teams.pricingProfile.badgeStandard", { margin: profile.margin_multiplier })}
								</Badge>
								<span className="text-muted-foreground text-sm" data-testid="team-pricing-profile-effective">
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
								<span className="text-muted-foreground text-sm" data-testid="team-pricing-profile-effective">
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
						<p className="text-destructive text-sm" role="alert" data-testid="team-pricing-profile-form-error" title={submitError}>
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
									<SelectTrigger
										id="team-pricing-profile-mode"
										aria-invalid={!!errors.mode}
										aria-describedby={`team-pricing-profile-mode-hint${errors.mode ? " team-pricing-profile-mode-error" : ""}`}
										data-testid="team-pricing-profile-mode"
									>
										<SelectValue />
									</SelectTrigger>
									<SelectContent>
										<SelectItem value="standard">{t("teams.pricingProfile.modeStandard")}</SelectItem>
										<SelectItem value="actual">{t("teams.pricingProfile.modeActual")}</SelectItem>
									</SelectContent>
								</Select>
							)}
						/>
						<p id="team-pricing-profile-mode-hint" className="text-muted-foreground text-sm">
							{t("teams.pricingProfile.modeHint")}
						</p>
						{errors.mode && (
							<p className="text-destructive text-sm" data-testid="team-pricing-profile-mode-error" role="alert">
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
							aria-describedby={`team-pricing-profile-margin-hint${errors.margin_multiplier ? " team-pricing-profile-margin-error" : ""}`}
							data-testid="team-pricing-profile-margin"
							{...register("margin_multiplier")}
						/>
						<p id="team-pricing-profile-margin-hint" className="text-muted-foreground text-sm">
							{t("teams.pricingProfile.marginHint")}
						</p>
						{errors.margin_multiplier && (
							<p className="text-destructive text-sm" data-testid="team-pricing-profile-margin-error" role="alert">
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