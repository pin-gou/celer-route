import { LanguageSwitcher } from "@/components/LanguageSwitcher/LanguageSwitcher";
import { ThemeToggle } from "@/components/themeToggle";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { useBranding } from "@/lib/hooks/useBranding";
import { getErrorMessage, useAcceptInvitationMutation, useDeclineInvitationMutation, useGetInvitationByTokenQuery } from "@/lib/store/apis";
import { InviteAcceptFormSchema, inviteAcceptFormSchema } from "@/lib/types/schemas";
import { localizeSecurityErrorMessage } from "@/lib/utils/securityErrorMessages";
import { zodResolver } from "@hookform/resolvers/zod";
import { Eye, EyeOff } from "lucide-react";
import { useTheme } from "next-themes";
import { type FormEvent, useEffect, useState } from "react";
import { useForm } from "react-hook-form";
import { useTranslation } from "react-i18next";

type FailureReason = "expired" | "accepted" | "revoked" | "declined" | "invalid";

function failureReasonFor(status?: string): FailureReason {
	switch (status) {
		case "expired":
			return "expired";
		case "accepted":
			return "accepted";
		case "revoked":
			return "revoked";
		case "declined":
			return "declined";
		default:
			return "invalid";
	}
}

function selectFailureCopy(t: (key: string) => string, reason: FailureReason): { title: string; description: string } {
	switch (reason) {
		case "expired":
			return { title: t("inviteAccept.expiredTitle"), description: t("inviteAccept.expiredDesc") };
		case "accepted":
			return { title: t("inviteAccept.usedTitle"), description: t("inviteAccept.usedDesc") };
		case "revoked":
			return { title: t("inviteAccept.revokedTitle"), description: t("inviteAccept.revokedDesc") };
		case "declined":
			return { title: t("inviteAccept.declinedTitle"), description: t("inviteAccept.declinedDesc") };
		default:
			return { title: t("inviteAccept.invalidTitle"), description: t("inviteAccept.invalidDesc") };
	}
}

function isNetworkError(error: unknown): boolean {
	if (!error || typeof error !== "object") return false;
	const status = (error as { status?: unknown }).status;
	return status === "FETCH_ERROR" || status === "TIMEOUT_ERROR";
}

function errorStatus(error: unknown): number | undefined {
	if (!error || typeof error !== "object") return undefined;
	const status = (error as { status?: unknown }).status;
	return typeof status === "number" ? status : undefined;
}

function formatExpiry(value: string, locale: string | undefined): string {
	const date = new Date(value);
	if (Number.isNaN(date.getTime())) return value;
	try {
		return new Intl.DateTimeFormat(locale || undefined, { dateStyle: "medium", timeStyle: "short" }).format(date);
	} catch {
		return date.toISOString();
	}
}

function footerActions() {
	return (
		<div className="flex items-center justify-center gap-4 pt-4">
			<ThemeToggle />
			<LanguageSwitcher />
		</div>
	);
}

export default function InvitationAcceptView({ token }: { token: string }) {
	const { t, i18n } = useTranslation("governance-ui");
	const { resolvedTheme } = useTheme();
	const [mounted, setMounted] = useState(false);
	const [showPassword, setShowPassword] = useState(false);
	const [showCurrentPassword, setShowCurrentPassword] = useState(false);
	const [currentPassword, setCurrentPassword] = useState("");
	const [currentPasswordError, setCurrentPasswordError] = useState("");
	const [submitError, setSubmitError] = useState("");
	const [declineError, setDeclineError] = useState("");
	const [acceptedEmail, setAcceptedEmail] = useState<string | null>(null);
	const [acceptedTeamName, setAcceptedTeamName] = useState("");
	const [acceptedTeamID, setAcceptedTeamID] = useState("");
	const [acceptedRole, setAcceptedRole] = useState("");
	const [hasAccepted, setHasAccepted] = useState(false);
	const [hasDeclined, setHasDeclined] = useState(false);

	const { data, isLoading, isFetching, isError, error, refetch } = useGetInvitationByTokenQuery(token);
	const [acceptInvitation, { isLoading: isAccepting }] = useAcceptInvitationMutation();
	const [declineInvitation, { isLoading: isDeclining }] = useDeclineInvitationMutation();

	const {
		register,
		handleSubmit,
		formState: { errors },
	} = useForm<InviteAcceptFormSchema>({
		resolver: zodResolver(inviteAcceptFormSchema),
		defaultValues: { display_name: "", password: "", confirm_password: "" },
	});

	useEffect(() => {
		setMounted(true);
	}, []);

	const { logoSrc, logoAlt } = useBranding(mounted && resolvedTheme === "dark");

	const onSubmit = async (values: InviteAcceptFormSchema) => {
		setSubmitError("");
		try {
			const displayName = values.display_name?.trim();
			const result = await acceptInvitation({
				token,
				body: {
					password: values.password,
					...(displayName ? { display_name: displayName } : {}),
				},
			}).unwrap();
			setAcceptedEmail(result.user?.email ?? null);
			setAcceptedTeamName(result.team_name || data?.invitation?.team_name || "");
			setAcceptedTeamID(result.team_id || data?.invitation?.team_id || "");
			setAcceptedRole(result.role_in_team || data?.invitation?.role_in_team || "");
			setHasAccepted(true);
		} catch (err) {
			setSubmitError(localizeSecurityErrorMessage(getErrorMessage(err), t));
		}
	};

	const onAcceptWithSession = async () => {
		setSubmitError("");
		setCurrentPasswordError("");
		try {
			const result = await acceptInvitation({ token, body: {} }).unwrap();
			setAcceptedEmail(result.user?.email ?? null);
			setAcceptedTeamName(result.team_name || data?.invitation?.team_name || "");
			setAcceptedTeamID(result.team_id || data?.invitation?.team_id || "");
			setAcceptedRole(result.role_in_team || data?.invitation?.role_in_team || "");
			setHasAccepted(true);
		} catch (err) {
			setSubmitError(localizeSecurityErrorMessage(getErrorMessage(err), t));
		}
	};

	const onAcceptExistingWithPassword = async (event: FormEvent) => {
		event.preventDefault();
		setSubmitError("");
		setCurrentPasswordError("");
		if (!currentPassword.trim()) {
			setCurrentPasswordError(t("inviteAccept.currentPasswordRequired"));
			return;
		}
		try {
			const result = await acceptInvitation({ token, body: { current_password: currentPassword } }).unwrap();
			setAcceptedEmail(result.user?.email ?? null);
			setAcceptedTeamName(result.team_name || data?.invitation?.team_name || "");
			setAcceptedTeamID(result.team_id || data?.invitation?.team_id || "");
			setAcceptedRole(result.role_in_team || data?.invitation?.role_in_team || "");
			setCurrentPasswordError("");
			setCurrentPassword("");
			setHasAccepted(true);
		} catch (err) {
			setSubmitError(localizeSecurityErrorMessage(getErrorMessage(err), t));
		}
	};

	const onDecline = async () => {
		setDeclineError("");
		try {
			await declineInvitation(token).unwrap();
			setHasDeclined(true);
		} catch (err) {
			if (errorStatus(err) === 410) {
				// Terminal already (accepted/revoked/expired/declined): mirror the
				// existing 410 semantics by reloading the invitation so the page
				// renders the precise terminal state instead of a stale form.
				setDeclineError(localizeSecurityErrorMessage(getErrorMessage(err), t));
				refetch();
			} else {
				setDeclineError(localizeSecurityErrorMessage(getErrorMessage(err), t));
			}
		}
	};

	const invitation = data?.invitation;
	const existingAccount = invitation?.existing_account === true;
	const requiresCurrentPassword = invitation?.requires_current_password === true;
	const failureReason = failureReasonFor(invitation?.status);
	const showFailure = !hasAccepted && !hasDeclined && !!data && (!data.usable || invitation?.status !== "pending");
	const showNetworkError = !hasAccepted && !hasDeclined && isError && isNetworkError(error);
	const showLookupError = !hasAccepted && !hasDeclined && isError && !isNetworkError(error);
	const showLoading = !hasAccepted && !hasDeclined && isLoading;
	const showForm = !hasAccepted && !hasDeclined && !!data?.usable && invitation?.status === "pending";

	const roleLabel = invitation?.role_in_team
		? t(`teams.role_${invitation.role_in_team}`, { defaultValue: invitation.role_in_team })
		: invitation?.role_in_team;
	const acceptedRoleLabel = acceptedRole ? t(`teams.role_${acceptedRole}`, { defaultValue: acceptedRole }) : acceptedRole;
	const acceptedTeamLabel = acceptedTeamName || acceptedTeamID;
	const isAcceptedManager = acceptedRole === "owner" || acceptedRole === "admin";

	return (
		<div className="flex min-h-screen items-center justify-center p-4" data-testid="invite-accept-page">
			<div className="w-full max-w-md">
				<div className="border-border bg-card w-full space-y-6 rounded-sm border p-8">
					<div className="flex items-center justify-center">
						<img src={logoSrc} alt={logoAlt} width={160} height={26} className="max-h-[40px] w-auto max-w-[220px] object-contain" />
					</div>

					{showLoading && (
						<div className="text-muted-foreground py-6 text-center text-sm" data-testid="invite-accept-loading">
							{t("inviteAccept.loading")}
						</div>
					)}

					{hasAccepted && (
						<div className="space-y-5 text-center" data-testid="invite-accept-success">
							<div className="space-y-2">
								<h1 className="text-foreground text-lg font-semibold">{t("inviteAccept.successTitle")}</h1>
								<p className="text-muted-foreground text-sm">
									{existingAccount && requiresCurrentPassword
										? acceptedEmail
											? t("inviteAccept.successDescExistingAccountWithEmail", { email: acceptedEmail })
											: t("inviteAccept.successDescExistingAccount")
										: acceptedEmail
											? t("inviteAccept.successDescWithEmail", { email: acceptedEmail })
											: t("inviteAccept.successDesc")}
								</p>
							</div>
							<div className="bg-muted/40 space-y-2 rounded-sm border p-3 text-left text-sm" data-testid="invite-accept-onboarding">
								<p className="font-medium">{t("inviteAccept.onboarding.title")}</p>
								{acceptedTeamLabel || acceptedRoleLabel ? (
									<p className="text-muted-foreground text-xs" data-testid="invite-accept-onboarding-identity">
										{t("inviteAccept.onboarding.identity", {
											team: acceptedTeamLabel || t("inviteAccept.onboarding.unknownTeam"),
											role: acceptedRoleLabel || t("teams.role_member"),
										})}
									</p>
								) : null}
								<div className="grid grid-cols-1 gap-1.5">
									<Button asChild variant="outline" size="sm" className="h-auto justify-start py-1.5 text-xs">
										<a href="/member/setup-guide" data-testid="invite-accept-onboarding-setup-guide">
											{t("inviteAccept.onboarding.setupGuide")}
										</a>
									</Button>
									<Button asChild variant="outline" size="sm" className="h-auto justify-start py-1.5 text-xs">
										<a href="/member/keys" data-testid="invite-accept-onboarding-keys">
											{t("inviteAccept.onboarding.keys")}
										</a>
									</Button>
									<Button asChild variant="outline" size="sm" className="h-auto justify-start py-1.5 text-xs">
										<a href="/member/requests" data-testid="invite-accept-onboarding-requests">
											{t("inviteAccept.onboarding.requests")}
										</a>
									</Button>
									<Button asChild variant="outline" size="sm" className="h-auto justify-start py-1.5 text-xs">
										<a href="/member/models" data-testid="invite-accept-onboarding-models">
											{t("inviteAccept.onboarding.models")}
										</a>
									</Button>
									<Button asChild variant="outline" size="sm" className="h-auto justify-start py-1.5 text-xs">
										<a href="/member/home" data-testid="invite-accept-onboarding-home">
											{t("inviteAccept.onboarding.home")}
										</a>
									</Button>
									{isAcceptedManager && acceptedTeamID ? (
										<Button asChild size="sm" className="h-auto justify-start py-1.5 text-xs">
											<a href={`/member/teams/${encodeURIComponent(acceptedTeamID)}`} data-testid="invite-accept-onboarding-team-workspace">
												{t("inviteAccept.onboarding.teamWorkspace")}
											</a>
										</Button>
									) : null}
								</div>
								<p className="text-muted-foreground text-[11px]">{t("inviteAccept.onboarding.note")}</p>
							</div>
							<Button
								className="h-9 w-full text-sm"
								onClick={() => {
									window.location.href = "/member";
								}}
								data-testid="invite-accept-go-member"
							>
								{t("inviteAccept.goToMember")}
							</Button>
						</div>
					)}

					{showNetworkError && (
						<div className="space-y-5 text-center" data-testid="invite-accept-network-error">
							<div className="space-y-2">
								<h1 className="text-foreground text-lg font-semibold">{t("inviteAccept.networkErrorTitle")}</h1>
								<p className="text-muted-foreground text-sm">{t("inviteAccept.networkErrorDesc")}</p>
							</div>
							<Button
								variant="outline"
								className="h-9 w-full text-sm"
								isLoading={isFetching}
								onClick={() => refetch()}
								data-testid="invite-accept-retry"
							>
								{t("inviteAccept.retry")}
							</Button>
						</div>
					)}

					{showLookupError && (
						<div className="space-y-5 text-center" data-testid="invite-accept-failure">
							<div className="space-y-2">
								<h1 className="text-foreground text-lg font-semibold" data-testid="invite-accept-failure-title">
									{errorStatus(error) === 404 ? t("inviteAccept.notFoundTitle") : t("inviteAccept.invalidTitle")}
								</h1>
								<p className="text-muted-foreground text-sm" data-testid="invite-accept-failure-desc">
									{errorStatus(error) === 404 ? t("inviteAccept.notFoundDesc") : t("inviteAccept.invalidDesc")}
								</p>
							</div>
							{errorStatus(error) !== 404 && (
								<Button
									variant="outline"
									className="h-9 w-full text-sm"
									isLoading={isFetching}
									onClick={() => refetch()}
									data-testid="invite-accept-retry"
								>
									{t("inviteAccept.retry")}
								</Button>
							)}
						</div>
					)}

					{hasDeclined && (
						<div className="space-y-2 text-center" data-testid="invite-accept-failure">
							<h1 className="text-foreground text-lg font-semibold" data-testid="invite-accept-failure-title">
								{t("inviteAccept.declinedTitle")}
							</h1>
							<p className="text-muted-foreground text-sm" data-testid="invite-accept-failure-desc">
								{t("inviteAccept.declinedDesc")}
							</p>
						</div>
					)}

					{showFailure &&
						(() => {
							const copy = selectFailureCopy(t, failureReason);
							return (
								<div className="space-y-2 text-center" data-testid="invite-accept-failure">
									<h1 className="text-foreground text-lg font-semibold" data-testid="invite-accept-failure-title">
										{copy.title}
									</h1>
									<p className="text-muted-foreground text-sm" data-testid="invite-accept-failure-desc">
										{copy.description}
									</p>
								</div>
							);
						})()}

					{showForm && invitation && (
						<>
							<div className="space-y-2 text-center">
								<h1 className="text-foreground text-lg font-semibold" data-testid="invite-accept-title">
									{t("inviteAccept.title")}
								</h1>
								<p className="text-muted-foreground text-sm">{t("inviteAccept.subtitle")}</p>
							</div>

							<div className="bg-muted/40 space-y-1.5 rounded-sm border p-3 text-sm">
								<div className="flex items-start justify-between gap-3">
									<span className="text-muted-foreground">{t("inviteAccept.teamLabel")}</span>
									<span className="font-medium" data-testid="invite-accept-team-name">
										{invitation.team_name || invitation.team_id}
									</span>
								</div>
								<div className="flex items-start justify-between gap-3">
									<span className="text-muted-foreground">{t("inviteAccept.roleLabel")}</span>
									<span className="font-medium" data-testid="invite-accept-role">
										{roleLabel}
									</span>
								</div>
								<div className="flex items-start justify-between gap-3">
									<span className="text-muted-foreground">{t("inviteAccept.expiresAtLabel")}</span>
									<span className="font-medium" data-testid="invite-accept-expires-at">
										{formatExpiry(invitation.expires_at, i18n.language)}
									</span>
								</div>
							</div>

							{existingAccount && !requiresCurrentPassword && (
								<div className="bg-muted/40 rounded-sm border p-3 text-sm" data-testid="invite-accept-existing-pending-notice">
									<p className="font-medium">{t("inviteAccept.existingPendingTitle")}</p>
									<p className="text-muted-foreground mt-1 text-xs">{t("inviteAccept.existingPendingDesc")}</p>
								</div>
							)}

							{requiresCurrentPassword ? (
								<>
									<div className="bg-muted/40 space-y-1 rounded-sm border p-3 text-sm" data-testid="invite-accept-existing-notice">
										<p className="font-medium">{t("inviteAccept.existingAccountTitle")}</p>
										<p className="text-muted-foreground text-xs">{t("inviteAccept.existingAccountDesc")}</p>
									</div>
									<form
										onSubmit={onAcceptExistingWithPassword}
										className="space-y-4"
										data-testid="invite-accept-current-password-form"
										noValidate
									>
										{submitError && (
											<div className="bg-destructive/10 text-destructive rounded-sm p-3 text-sm" data-testid="invite-accept-submit-error">
												{submitError}
											</div>
										)}
										{declineError && (
											<div className="bg-destructive/10 text-destructive rounded-sm p-3 text-sm" data-testid="invite-accept-decline-error">
												{declineError}
											</div>
										)}
										<div className="space-y-2">
											<Label htmlFor="invite-current-password" className="text-sm font-medium">
												{t("inviteAccept.currentPassword")}
											</Label>
											<div className="relative">
												<Input
													id="invite-current-password"
													type={showCurrentPassword ? "text" : "password"}
													placeholder={t("inviteAccept.currentPasswordPlaceholder")}
													className="pr-10 text-sm"
													autoComplete="current-password"
													aria-invalid={!!currentPasswordError}
													value={currentPassword}
													onChange={(e) => setCurrentPassword(e.target.value)}
													data-testid="invite-accept-current-password"
												/>
												<button
													type="button"
													onClick={() => setShowCurrentPassword(!showCurrentPassword)}
													className="text-muted-foreground hover:text-foreground absolute top-1/2 right-3 -translate-y-1/2 transition-colors"
													aria-label={showCurrentPassword ? t("inviteAccept.hidePassword") : t("inviteAccept.showPassword")}
													data-testid="invite-accept-current-password-toggle"
												>
													{showCurrentPassword ? <EyeOff className="h-4 w-4" /> : <Eye className="h-4 w-4" />}
												</button>
											</div>
											{currentPasswordError && (
												<p className="text-destructive text-sm" data-testid="invite-accept-current-password-error">
													{currentPasswordError}
												</p>
											)}
										</div>
										<Button
											type="submit"
											className="h-9 w-full text-sm"
											isLoading={isAccepting}
											disabled={isAccepting || isDeclining}
											data-testid="invite-accept-current-password-submit"
										>
											{isAccepting ? t("inviteAccept.submitting") : t("inviteAccept.acceptWithCurrentPassword")}
										</Button>
									</form>
									<Button
										type="button"
										variant="outline"
										className="h-9 w-full text-sm"
										onClick={onAcceptWithSession}
										disabled={isAccepting || isDeclining}
										data-testid="invite-accept-session-submit"
									>
										{t("inviteAccept.acceptWithSession")}
									</Button>
									<Button
										type="button"
										variant="ghost"
										className="h-9 w-full text-sm"
										onClick={() => {
											window.location.href = "/member";
										}}
										data-testid="invite-accept-sign-in-member"
									>
										{t("inviteAccept.goToMemberSignIn")}
									</Button>
									<Button
										type="button"
										variant="outline"
										className="h-9 w-full text-sm"
										isLoading={isDeclining}
										disabled={isAccepting || isDeclining}
										onClick={onDecline}
										data-testid="invite-accept-decline"
									>
										{isDeclining ? t("inviteAccept.declining") : t("inviteAccept.decline")}
									</Button>
								</>
							) : (
								<form onSubmit={handleSubmit(onSubmit)} className="space-y-5" data-testid="invite-accept-form" noValidate>
									{submitError && (
										<div className="bg-destructive/10 text-destructive rounded-sm p-3 text-sm" data-testid="invite-accept-submit-error">
											{submitError}
										</div>
									)}
									{declineError && (
										<div className="bg-destructive/10 text-destructive rounded-sm p-3 text-sm" data-testid="invite-accept-decline-error">
											{declineError}
										</div>
									)}

									<div className="space-y-2">
										<Label htmlFor="invite-display-name" className="text-sm font-medium">
											{t("inviteAccept.displayName")}
										</Label>
										<Input
											id="invite-display-name"
											type="text"
											placeholder={t("inviteAccept.displayNamePlaceholder")}
											className="text-sm"
											autoComplete="name"
											aria-invalid={!!errors.display_name}
											{...register("display_name")}
											data-testid="invite-accept-display-name"
										/>
										{errors.display_name && (
											<p className="text-destructive text-sm" data-testid="invite-accept-display-name-error">
												{errors.display_name.message}
											</p>
										)}
									</div>

									<div className="space-y-2">
										<Label htmlFor="invite-password" className="text-sm font-medium">
											{t("inviteAccept.password")}
										</Label>
										<div className="relative">
											<Input
												id="invite-password"
												type={showPassword ? "text" : "password"}
												placeholder={t("inviteAccept.passwordPlaceholder")}
												className="pr-10 text-sm"
												autoComplete="new-password"
												aria-invalid={!!errors.password}
												{...register("password")}
												data-testid="invite-accept-password"
											/>
											<button
												type="button"
												onClick={() => setShowPassword(!showPassword)}
												className="text-muted-foreground hover:text-foreground absolute top-1/2 right-3 -translate-y-1/2 transition-colors"
												aria-label={showPassword ? t("inviteAccept.hidePassword") : t("inviteAccept.showPassword")}
												data-testid="invite-accept-password-toggle"
											>
												{showPassword ? <EyeOff className="h-4 w-4" /> : <Eye className="h-4 w-4" />}
											</button>
										</div>
										{errors.password ? (
											<p className="text-destructive text-sm" data-testid="invite-accept-password-error">
												{errors.password.message}
											</p>
										) : (
											<p className="text-muted-foreground text-xs">{t("inviteAccept.passwordHint")}</p>
										)}
									</div>

									<div className="space-y-2">
										<Label htmlFor="invite-confirm-password" className="text-sm font-medium">
											{t("inviteAccept.confirmPassword")}
										</Label>
										<Input
											id="invite-confirm-password"
											type={showPassword ? "text" : "password"}
											placeholder={t("inviteAccept.confirmPasswordPlaceholder")}
											className="text-sm"
											autoComplete="new-password"
											aria-invalid={!!errors.confirm_password}
											{...register("confirm_password")}
											data-testid="invite-accept-confirm-password"
										/>
										{errors.confirm_password && (
											<p className="text-destructive text-sm" data-testid="invite-accept-confirm-password-error">
												{errors.confirm_password.message}
											</p>
										)}
									</div>

									<Button
										type="submit"
										className="h-9 w-full text-sm"
										isLoading={isAccepting}
										disabled={isAccepting || isDeclining}
										data-testid="invite-accept-submit"
									>
										{isAccepting ? t("inviteAccept.submitting") : t("inviteAccept.submit")}
									</Button>
									<Button
										type="button"
										variant="outline"
										className="h-9 w-full text-sm"
										isLoading={isDeclining}
										disabled={isAccepting || isDeclining}
										onClick={onDecline}
										data-testid="invite-accept-decline"
									>
										{isDeclining ? t("inviteAccept.declining") : t("inviteAccept.decline")}
									</Button>
								</form>
							)}
						</>
					)}

					{footerActions()}
				</div>
			</div>
		</div>
	);
}