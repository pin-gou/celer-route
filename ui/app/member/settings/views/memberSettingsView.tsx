import {
	AlertDialog,
	AlertDialogAction,
	AlertDialogCancel,
	AlertDialogContent,
	AlertDialogDescription,
	AlertDialogFooter,
	AlertDialogHeader,
	AlertDialogTitle,
} from "@/components/ui/alertDialog";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import {
	getErrorMessage,
	useChangeMemberPasswordMutation,
	useMemberLogoutAllMutation,
	useMemberMeQuery,
	useUpdateMemberProfileMutation,
} from "@/lib/store";
import { MemberPasswordFormSchema, MemberProfileFormSchema, memberPasswordFormSchema, memberProfileFormSchema } from "@/lib/types/schemas";
import { localizeSecurityErrorMessage } from "@/lib/utils/securityErrorMessages";
import { zodResolver } from "@hookform/resolvers/zod";
import { useNavigate } from "@tanstack/react-router";
import { AlertTriangle, Eye, EyeOff, KeyRound, LogOut, RefreshCw, User } from "lucide-react";
import { useEffect, useState } from "react";
import { useForm } from "react-hook-form";
import { useTranslation } from "react-i18next";
import { toast } from "sonner";

// Member self-service account settings: profile display name, password
// change, and sign-out-all-devices. Password change and logout-all both
// revoke the member's sessions server-side and clear the cookie, so the
// view sends the member back to /member to sign in again; the RTK mutation
// hooks reset the API cache on success.
export default function MemberSettingsView() {
	const { t } = useTranslation("governance-ui");
	const navigate = useNavigate();
	const { data, isLoading, isFetching, isError, error, refetch } = useMemberMeQuery();
	const [updateMemberProfile, { isLoading: isSavingProfile }] = useUpdateMemberProfileMutation();
	const [changeMemberPassword, { isLoading: isChangingPassword }] = useChangeMemberPasswordMutation();
	const [memberLogoutAll, { isLoading: isLoggingOutAll }] = useMemberLogoutAllMutation();

	const [profileError, setProfileError] = useState("");
	const [passwordError, setPasswordError] = useState("");
	const [showPassword, setShowPassword] = useState(false);
	const [logoutAllOpen, setLogoutAllOpen] = useState(false);

	const user = data?.user;
	const currentDisplayName = user?.display_name ?? "";

	const {
		register: registerProfile,
		handleSubmit: handleProfileSubmit,
		reset: resetProfile,
		formState: { errors: profileErrors },
	} = useForm<MemberProfileFormSchema>({
		resolver: zodResolver(memberProfileFormSchema),
		defaultValues: { display_name: "" },
	});

	const {
		register: registerPassword,
		handleSubmit: handlePasswordSubmit,
		reset: resetPassword,
		formState: { errors: passwordErrors },
	} = useForm<MemberPasswordFormSchema>({
		resolver: zodResolver(memberPasswordFormSchema),
		defaultValues: { current_password: "", new_password: "", confirm_password: "" },
	});

	useEffect(() => {
		resetProfile({ display_name: currentDisplayName });
	}, [currentDisplayName, resetProfile]);

	const onProfileSubmit = async (values: MemberProfileFormSchema) => {
		setProfileError("");
		try {
			await updateMemberProfile({ display_name: values.display_name.trim() }).unwrap();
			toast.success(t("memberSettings.profile.saved"));
		} catch (e) {
			setProfileError(getErrorMessage(e));
		}
	};

	const onPasswordSubmit = async (values: MemberPasswordFormSchema) => {
		setPasswordError("");
		try {
			await changeMemberPassword({
				current_password: values.current_password,
				new_password: values.new_password,
			}).unwrap();
			resetPassword();
			toast.success(t("memberSettings.password.changed"));
			navigate({ to: "/member" });
		} catch (e) {
			setPasswordError(localizeSecurityErrorMessage(getErrorMessage(e), t));
		}
	};

	const onLogoutAll = async () => {
		try {
			await memberLogoutAll().unwrap();
			setLogoutAllOpen(false);
			toast.success(t("memberSettings.logoutAll.success"));
			navigate({ to: "/member" });
		} catch (e) {
			toast.error(getErrorMessage(e));
		}
	};

	if (isLoading) {
		return (
			<div className="flex min-h-[60vh] items-center justify-center" data-testid="member-settings-loading">
				<RefreshCw className="text-muted-foreground h-6 w-6 animate-spin" />
			</div>
		);
	}

	if (isError || !data) {
		return (
			<div className="mx-auto max-w-2xl space-y-4 p-8" data-testid="member-settings-error">
				<Card>
					<CardHeader>
						<CardTitle>{t("users.memberPortal.loadFailed")}</CardTitle>
						<CardDescription>{getErrorMessage(error)}</CardDescription>
					</CardHeader>
					<CardContent>
						<Button onClick={() => refetch()} isLoading={isFetching} data-testid="member-settings-retry">
							{t("users.memberPortal.retry")}
						</Button>
					</CardContent>
				</Card>
			</div>
		);
	}

	return (
		<div className="mx-auto max-w-3xl space-y-6 p-8" data-testid="member-settings">
			<header>
				<h1 className="text-foreground text-2xl font-semibold" data-testid="member-settings-title">
					{t("memberSettings.title")}
				</h1>
				<p className="text-muted-foreground mt-1 text-sm">{t("memberSettings.subtitle")}</p>
			</header>

			<Card data-testid="member-settings-profile-card">
				<CardHeader>
					<CardTitle className="flex items-center gap-2 text-base">
						<User className="h-4 w-4" />
						{t("memberSettings.profile.title")}
					</CardTitle>
					<CardDescription>{t("memberSettings.profile.description")}</CardDescription>
				</CardHeader>
				<CardContent>
					<form onSubmit={handleProfileSubmit(onProfileSubmit)} className="space-y-4" data-testid="member-settings-profile-form" noValidate>
						{profileError && (
							<div className="bg-destructive/10 text-destructive rounded-sm p-3 text-sm" data-testid="member-settings-profile-submit-error">
								{profileError}
							</div>
						)}

						<div className="space-y-2">
							<Label htmlFor="member-settings-email" className="text-sm font-medium">
								{t("memberSettings.profile.email")}
							</Label>
							<Input
								id="member-settings-email"
								type="email"
								value={user?.email ?? ""}
								readOnly
								disabled
								className="text-sm"
								data-testid="member-settings-email"
							/>
							<p className="text-muted-foreground text-xs">{t("memberSettings.profile.emailHint")}</p>
						</div>

						<div className="space-y-2">
							<Label htmlFor="member-settings-display-name" className="text-sm font-medium">
								{t("memberSettings.profile.displayName")}
							</Label>
							<Input
								id="member-settings-display-name"
								type="text"
								placeholder={t("memberSettings.profile.displayNamePlaceholder")}
								className="text-sm"
								autoComplete="name"
								aria-invalid={!!profileErrors.display_name}
								{...registerProfile("display_name")}
								data-testid="member-settings-display-name"
							/>
							{profileErrors.display_name && (
								<p className="text-destructive text-sm" data-testid="member-settings-display-name-error">
									{profileErrors.display_name.message}
								</p>
							)}
						</div>

						<Button type="submit" isLoading={isSavingProfile} disabled={isSavingProfile} data-testid="member-settings-profile-submit">
							{isSavingProfile ? t("memberSettings.profile.saving") : t("memberSettings.profile.save")}
						</Button>
					</form>
				</CardContent>
			</Card>

			<Card data-testid="member-settings-password-card">
				<CardHeader>
					<CardTitle className="flex items-center gap-2 text-base">
						<KeyRound className="h-4 w-4" />
						{t("memberSettings.password.title")}
					</CardTitle>
					<CardDescription>{t("memberSettings.password.description")}</CardDescription>
				</CardHeader>
				<CardContent>
					<form
						onSubmit={handlePasswordSubmit(onPasswordSubmit)}
						className="space-y-4"
						data-testid="member-settings-password-form"
						noValidate
					>
						{passwordError && (
							<div
								className="bg-destructive/10 text-destructive rounded-sm p-3 text-sm"
								data-testid="member-settings-password-submit-error"
							>
								{passwordError}
							</div>
						)}

						<div className="space-y-2">
							<Label htmlFor="member-settings-current-password" className="text-sm font-medium">
								{t("memberSettings.password.current")}
							</Label>
							<Input
								id="member-settings-current-password"
								type={showPassword ? "text" : "password"}
								placeholder={t("memberSettings.password.currentPlaceholder")}
								className="text-sm"
								autoComplete="current-password"
								aria-invalid={!!passwordErrors.current_password}
								{...registerPassword("current_password")}
								data-testid="member-settings-current-password"
							/>
							{passwordErrors.current_password && (
								<p className="text-destructive text-sm" data-testid="member-settings-current-password-error">
									{passwordErrors.current_password.message}
								</p>
							)}
						</div>

						<div className="space-y-2">
							<Label htmlFor="member-settings-new-password" className="text-sm font-medium">
								{t("memberSettings.password.new")}
							</Label>
							<div className="relative">
								<Input
									id="member-settings-new-password"
									type={showPassword ? "text" : "password"}
									placeholder={t("memberSettings.password.newPlaceholder")}
									className="pr-10 text-sm"
									autoComplete="new-password"
									aria-invalid={!!passwordErrors.new_password}
									{...registerPassword("new_password")}
									data-testid="member-settings-new-password"
								/>
								<button
									type="button"
									onClick={() => setShowPassword(!showPassword)}
									className="text-muted-foreground hover:text-foreground absolute top-1/2 right-3 -translate-y-1/2 transition-colors"
									aria-label={showPassword ? t("memberSettings.password.hide") : t("memberSettings.password.show")}
									data-testid="member-settings-password-toggle"
								>
									{showPassword ? <EyeOff className="h-4 w-4" /> : <Eye className="h-4 w-4" />}
								</button>
							</div>
							{passwordErrors.new_password ? (
								<p className="text-destructive text-sm" data-testid="member-settings-new-password-error">
									{passwordErrors.new_password.message}
								</p>
							) : (
								<p className="text-muted-foreground text-xs">{t("memberSettings.password.newHint")}</p>
							)}
						</div>

						<div className="space-y-2">
							<Label htmlFor="member-settings-confirm-password" className="text-sm font-medium">
								{t("memberSettings.password.confirm")}
							</Label>
							<Input
								id="member-settings-confirm-password"
								type={showPassword ? "text" : "password"}
								placeholder={t("memberSettings.password.confirmPlaceholder")}
								className="text-sm"
								autoComplete="new-password"
								aria-invalid={!!passwordErrors.confirm_password}
								{...registerPassword("confirm_password")}
								data-testid="member-settings-confirm-password"
							/>
							{passwordErrors.confirm_password && (
								<p className="text-destructive text-sm" data-testid="member-settings-confirm-password-error">
									{passwordErrors.confirm_password.message}
								</p>
							)}
						</div>

						<p className="text-muted-foreground text-xs">{t("memberSettings.password.note")}</p>

						<Button
							type="submit"
							isLoading={isChangingPassword}
							disabled={isChangingPassword}
							data-testid="member-settings-password-submit"
						>
							{isChangingPassword ? t("memberSettings.password.submitting") : t("memberSettings.password.submit")}
						</Button>
					</form>
				</CardContent>
			</Card>

			<Card className="border-destructive/40" data-testid="member-settings-logout-all-card">
				<CardHeader>
					<CardTitle className="text-destructive flex items-center gap-2 text-base">
						<AlertTriangle className="h-4 w-4" />
						{t("memberSettings.logoutAll.title")}
					</CardTitle>
					<CardDescription>{t("memberSettings.logoutAll.description")}</CardDescription>
				</CardHeader>
				<CardContent>
					<Button variant="destructive" onClick={() => setLogoutAllOpen(true)} data-testid="member-settings-logout-all-open">
						<LogOut className="mr-2 h-4 w-4" />
						{t("memberSettings.logoutAll.action")}
					</Button>
				</CardContent>
			</Card>

			<AlertDialog open={logoutAllOpen} onOpenChange={setLogoutAllOpen}>
				<AlertDialogContent data-testid="member-settings-logout-all-dialog">
					<AlertDialogHeader>
						<AlertDialogTitle>{t("memberSettings.logoutAll.confirmTitle")}</AlertDialogTitle>
						<AlertDialogDescription>{t("memberSettings.logoutAll.confirmDescription")}</AlertDialogDescription>
					</AlertDialogHeader>
					<AlertDialogFooter>
						<AlertDialogCancel data-testid="member-settings-logout-all-cancel">{t("memberSettings.logoutAll.cancel")}</AlertDialogCancel>
						<AlertDialogAction
							className="bg-destructive hover:bg-destructive/90"
							onClick={(e) => {
								e.preventDefault();
								void onLogoutAll();
							}}
							disabled={isLoggingOutAll}
							data-testid="member-settings-logout-all-confirm"
						>
							{isLoggingOutAll ? t("memberSettings.logoutAll.confirming") : t("memberSettings.logoutAll.confirm")}
						</AlertDialogAction>
					</AlertDialogFooter>
				</AlertDialogContent>
			</AlertDialog>
		</div>
	);
}