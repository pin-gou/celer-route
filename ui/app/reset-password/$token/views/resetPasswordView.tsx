import { LanguageSwitcher } from "@/components/LanguageSwitcher/LanguageSwitcher";
import { ThemeToggle } from "@/components/themeToggle";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { useBranding } from "@/lib/hooks/useBranding";
import {
	getErrorMessage,
	useAcceptPasswordResetMutation,
	useDeclinePasswordResetMutation,
	useGetPasswordResetByTokenQuery,
} from "@/lib/store/apis";
import { PasswordResetFormSchema, passwordResetFormSchema } from "@/lib/types/schemas";
import { localizeSecurityErrorMessage } from "@/lib/utils/securityErrorMessages";
import { zodResolver } from "@hookform/resolvers/zod";
import { Eye, EyeOff } from "lucide-react";
import { useTheme } from "next-themes";
import { useEffect, useState } from "react";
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
			return { title: t("passwordReset.expiredTitle"), description: t("passwordReset.expiredDesc") };
		case "accepted":
			return { title: t("passwordReset.usedTitle"), description: t("passwordReset.usedDesc") };
		case "revoked":
			return { title: t("passwordReset.revokedTitle"), description: t("passwordReset.revokedDesc") };
		case "declined":
			return { title: t("passwordReset.declinedTitle"), description: t("passwordReset.declinedDesc") };
		default:
			return { title: t("passwordReset.invalidTitle"), description: t("passwordReset.invalidDesc") };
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

function footerActions() {
	return (
		<div className="flex items-center justify-center gap-4 pt-4">
			<ThemeToggle />
			<LanguageSwitcher />
		</div>
	);
}

export default function ResetPasswordView({ token }: { token: string }) {
	const { t } = useTranslation("governance-ui");
	const { resolvedTheme } = useTheme();
	const [mounted, setMounted] = useState(false);
	const [showPassword, setShowPassword] = useState(false);
	const [submitError, setSubmitError] = useState("");
	const [declineError, setDeclineError] = useState("");
	const [hasReset, setHasReset] = useState(false);
	const [hasDeclined, setHasDeclined] = useState(false);

	const { data, isLoading, isFetching, isError, error, refetch } = useGetPasswordResetByTokenQuery(token);
	const [acceptPasswordReset, { isLoading: isAccepting }] = useAcceptPasswordResetMutation();
	const [declinePasswordReset, { isLoading: isDeclining }] = useDeclinePasswordResetMutation();

	const {
		register,
		handleSubmit,
		formState: { errors },
	} = useForm<PasswordResetFormSchema>({
		resolver: zodResolver(passwordResetFormSchema),
		defaultValues: { password: "", confirm_password: "" },
	});

	useEffect(() => {
		setMounted(true);
	}, []);

	const { logoSrc, logoAlt } = useBranding(mounted && resolvedTheme === "dark");

	const onSubmit = async (values: PasswordResetFormSchema) => {
		setSubmitError("");
		try {
			await acceptPasswordReset({ token, password: values.password }).unwrap();
			setHasReset(true);
		} catch (err) {
			setSubmitError(localizeSecurityErrorMessage(getErrorMessage(err), t));
		}
	};

	const onDecline = async () => {
		setDeclineError("");
		try {
			await declinePasswordReset(token).unwrap();
			setHasDeclined(true);
		} catch (err) {
			if (errorStatus(err) === 410) {
				setDeclineError(localizeSecurityErrorMessage(getErrorMessage(err), t));
				refetch();
			} else {
				setDeclineError(localizeSecurityErrorMessage(getErrorMessage(err), t));
			}
		}
	};

	const reset = data?.password_reset;
	const failureReason = failureReasonFor(reset?.status);
	const showFailure = !hasReset && !hasDeclined && !!data && (!data.usable || reset?.status !== "pending");
	const showNetworkError = !hasReset && !hasDeclined && isError && isNetworkError(error);
	const showLookupError = !hasReset && !hasDeclined && isError && !isNetworkError(error);
	const showLoading = !hasReset && !hasDeclined && isLoading;
	const showForm = !hasReset && !hasDeclined && !!data?.usable && reset?.status === "pending";

	return (
		<div className="flex min-h-screen items-center justify-center p-4" data-testid="reset-password-page">
			<div className="w-full max-w-md">
				<div className="border-border bg-card w-full space-y-6 rounded-sm border p-8">
					<div className="flex items-center justify-center">
						<img src={logoSrc} alt={logoAlt} width={160} height={26} className="max-h-[40px] w-auto max-w-[220px] object-contain" />
					</div>

					{showLoading && (
						<div className="text-muted-foreground py-6 text-center text-sm" data-testid="reset-password-loading">
							{t("passwordReset.loading")}
						</div>
					)}

					{hasReset && (
						<div className="space-y-5 text-center" data-testid="reset-password-success">
							<div className="space-y-2">
								<h1 className="text-foreground text-lg font-semibold">{t("passwordReset.successTitle")}</h1>
								<p className="text-muted-foreground text-sm">{t("passwordReset.successDesc")}</p>
							</div>
							<Button
								className="h-9 w-full text-sm"
								onClick={() => {
									window.location.href = "/member";
								}}
								data-testid="reset-password-go-member"
							>
								{t("passwordReset.goToMember")}
							</Button>
						</div>
					)}

					{showNetworkError && (
						<div className="space-y-5 text-center" data-testid="reset-password-network-error">
							<div className="space-y-2">
								<h1 className="text-foreground text-lg font-semibold">{t("passwordReset.networkErrorTitle")}</h1>
								<p className="text-muted-foreground text-sm">{t("passwordReset.networkErrorDesc")}</p>
							</div>
							<Button
								variant="outline"
								className="h-9 w-full text-sm"
								isLoading={isFetching}
								onClick={() => refetch()}
								data-testid="reset-password-retry"
							>
								{t("passwordReset.retry")}
							</Button>
						</div>
					)}

					{showLookupError && (
						<div className="space-y-5 text-center" data-testid="reset-password-failure">
							<div className="space-y-2">
								<h1 className="text-foreground text-lg font-semibold" data-testid="reset-password-failure-title">
									{errorStatus(error) === 404 ? t("passwordReset.notFoundTitle") : t("passwordReset.invalidTitle")}
								</h1>
								<p className="text-muted-foreground text-sm" data-testid="reset-password-failure-desc">
									{errorStatus(error) === 404 ? t("passwordReset.notFoundDesc") : t("passwordReset.invalidDesc")}
								</p>
							</div>
							{errorStatus(error) !== 404 && (
								<Button
									variant="outline"
									className="h-9 w-full text-sm"
									isLoading={isFetching}
									onClick={() => refetch()}
									data-testid="reset-password-retry"
								>
									{t("passwordReset.retry")}
								</Button>
							)}
						</div>
					)}

					{hasDeclined && (
						<div className="space-y-2 text-center" data-testid="reset-password-failure">
							<h1 className="text-foreground text-lg font-semibold" data-testid="reset-password-failure-title">
								{t("passwordReset.declinedTitle")}
							</h1>
							<p className="text-muted-foreground text-sm" data-testid="reset-password-failure-desc">
								{t("passwordReset.declinedDesc")}
							</p>
						</div>
					)}

					{showFailure &&
						(() => {
							const copy = selectFailureCopy(t, failureReason);
							return (
								<div className="space-y-2 text-center" data-testid="reset-password-failure">
									<h1 className="text-foreground text-lg font-semibold" data-testid="reset-password-failure-title">
										{copy.title}
									</h1>
									<p className="text-muted-foreground text-sm" data-testid="reset-password-failure-desc">
										{copy.description}
									</p>
								</div>
							);
						})()}

					{showForm && reset && (
						<>
							<div className="space-y-2 text-center">
								<h1 className="text-foreground text-lg font-semibold" data-testid="reset-password-title">
									{t("passwordReset.title")}
								</h1>
								<p className="text-muted-foreground text-sm">{t("passwordReset.subtitle")}</p>
							</div>

							<form onSubmit={handleSubmit(onSubmit)} className="space-y-5" data-testid="reset-password-form" noValidate>
								{submitError && (
									<div className="bg-destructive/10 text-destructive rounded-sm p-3 text-sm" data-testid="reset-password-submit-error">
										{submitError}
									</div>
								)}
								{declineError && (
									<div className="bg-destructive/10 text-destructive rounded-sm p-3 text-sm" data-testid="reset-password-decline-error">
										{declineError}
									</div>
								)}

								<div className="space-y-2">
									<Label htmlFor="reset-password-password" className="text-sm font-medium">
										{t("passwordReset.password")}
									</Label>
									<div className="relative">
										<Input
											id="reset-password-password"
											type={showPassword ? "text" : "password"}
											placeholder={t("passwordReset.passwordPlaceholder")}
											className="pr-10 text-sm"
											autoComplete="new-password"
											aria-invalid={!!errors.password}
											{...register("password")}
											data-testid="reset-password-password"
										/>
										<button
											type="button"
											onClick={() => setShowPassword(!showPassword)}
											className="text-muted-foreground hover:text-foreground absolute top-1/2 right-3 -translate-y-1/2 transition-colors"
											aria-label={showPassword ? t("passwordReset.hidePassword") : t("passwordReset.showPassword")}
											data-testid="reset-password-password-toggle"
										>
											{showPassword ? <EyeOff className="h-4 w-4" /> : <Eye className="h-4 w-4" />}
										</button>
									</div>
									{errors.password ? (
										<p className="text-destructive text-sm" data-testid="reset-password-password-error">
											{errors.password.message}
										</p>
									) : (
										<p className="text-muted-foreground text-xs">{t("passwordReset.passwordHint")}</p>
									)}
								</div>

								<div className="space-y-2">
									<Label htmlFor="reset-password-confirm-password" className="text-sm font-medium">
										{t("passwordReset.confirmPassword")}
									</Label>
									<Input
										id="reset-password-confirm-password"
										type={showPassword ? "text" : "password"}
										placeholder={t("passwordReset.confirmPasswordPlaceholder")}
										className="text-sm"
										autoComplete="new-password"
										aria-invalid={!!errors.confirm_password}
										{...register("confirm_password")}
										data-testid="reset-password-confirm-password"
									/>
									{errors.confirm_password && (
										<p className="text-destructive text-sm" data-testid="reset-password-confirm-password-error">
											{errors.confirm_password.message}
										</p>
									)}
								</div>

								<Button
									type="submit"
									className="h-9 w-full text-sm"
									isLoading={isAccepting}
									disabled={isAccepting || isDeclining}
									data-testid="reset-password-submit"
								>
									{isAccepting ? t("passwordReset.submitting") : t("passwordReset.submit")}
								</Button>
								<Button
									type="button"
									variant="outline"
									className="h-9 w-full text-sm"
									isLoading={isDeclining}
									disabled={isAccepting || isDeclining}
									onClick={onDecline}
									data-testid="reset-password-decline"
								>
									{isDeclining ? t("passwordReset.declining") : t("passwordReset.decline")}
								</Button>
							</form>
						</>
					)}

					{footerActions()}
				</div>
			</div>
		</div>
	);
}