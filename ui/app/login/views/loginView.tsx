import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { LanguageSwitcher } from "@/components/LanguageSwitcher/LanguageSwitcher";
import { ThemeToggle } from "@/components/themeToggle";
import { useBranding } from "@/lib/hooks/useBranding";
import { getErrorMessage, useLogin2FAMutation, useLoginMutation } from "@/lib/store/apis";
import { DEFAULT_POST_LOGIN_PATH, getLoginGotoFromSearch } from "@/lib/utils/loginGoto";
import { GithubLogoIcon } from "@phosphor-icons/react";
import { useLocation, useNavigate } from "@tanstack/react-router";
import { Eye, EyeOff, Globe } from "lucide-react";
import { useTheme } from "next-themes";
import { useEffect, useState } from "react";
import { useTranslation } from "react-i18next";

export default function LoginView() {
	const { t } = useTranslation("login");
	const { resolvedTheme } = useTheme();
	const [mounted, setMounted] = useState(false);
	const [username, setUsername] = useState("");
	const [password, setPassword] = useState("");
	const [showPassword, setShowPassword] = useState(false);
	const [errorMessage, setErrorMessage] = useState("");
	const [challengeToken, setChallengeToken] = useState("");
	const [totpCode, setTotpCode] = useState("");
	const navigate = useNavigate();
	const location = useLocation();
	const [isLoading, setIsLoading] = useState(false);
	const [login, { isLoading: isLoggingIn }] = useLoginMutation();
	const [login2FA, { isLoading: isVerifying2FA }] = useLogin2FAMutation();

	useEffect(() => {
		setMounted(true);
	}, []);

	const navigateAfterLogin = () => {
		// Honor the ?goto= redirect (validated against the workspace route
		// allowlist) so links like /login?goto=/workspace/config/security land
		// the user exactly where they were headed after login.
		const gotoPath = getLoginGotoFromSearch(location.searchStr);
		if (gotoPath) {
			const [pathAndQuery, hash] = gotoPath.split("#");
			const [path, queryString] = pathAndQuery.split("?");
			navigate({
				to: path,
				search: queryString ? Object.fromEntries(new URLSearchParams(queryString)) : undefined,
				hash: hash || undefined,
			});
		} else {
			navigate({ to: DEFAULT_POST_LOGIN_PATH });
		}
	};

	const handleSubmit = async (e: React.FormEvent<HTMLFormElement>) => {
		setIsLoading(true);
		e.preventDefault();
		setErrorMessage("");
		try {
			const res = await login({ username, password }).unwrap();
			if (res.totp_required && res.challenge_token) {
				setChallengeToken(res.challenge_token);
				setTotpCode("");
				return;
			}
			navigateAfterLogin();
		} catch (error) {
			const message = getErrorMessage(error);
			setErrorMessage(message);
		} finally {
			setIsLoading(false);
		}
	};

	const handleVerify2FA = async (e: React.FormEvent<HTMLFormElement>) => {
		e.preventDefault();
		setIsLoading(true);
		setErrorMessage("");
		try {
			await login2FA({ challenge_token: challengeToken, code: totpCode }).unwrap();
			navigateAfterLogin();
		} catch (error) {
			setErrorMessage(getErrorMessage(error));
		} finally {
			setIsLoading(false);
		}
	};

	const handleBackToPassword = () => {
		setChallengeToken("");
		setTotpCode("");
		setErrorMessage("");
	};

	const { logoSrc, logoAlt } = useBranding(mounted && resolvedTheme === "dark");

	return (
		<div className="flex min-h-screen items-center justify-center p-4">
			<div className="w-full max-w-md">
				<div className="border-border bg-card w-full space-y-6 rounded-sm border p-8">
					{/* Logo */}
					<div className="flex items-center justify-center">
						<img src={logoSrc} alt={logoAlt} width={160} height={26} className="max-h-[40px] w-auto max-w-[220px] object-contain" />
					</div>

					<div className="space-y-2 text-center">
						<h1 className="text-foreground text-lg font-semibold" data-testid="login-title">
							{challengeToken ? t("totpTitle") : t("welcomeBack")}
						</h1>
						<p className="text-muted-foreground text-sm">{challengeToken ? t("totpDescription") : t("signInToContinue")}</p>
					</div>

					{challengeToken ? (
						<form onSubmit={handleVerify2FA} className="space-y-5" data-testid="login-totp-form">
							{errorMessage && (
								<div className="bg-destructive/10 text-destructive rounded-sm p-3 text-sm" data-testid="login-error">
									{errorMessage}
								</div>
							)}
							<div className="space-y-2">
								<Label htmlFor="totp-code" className="text-sm font-medium">
									{t("totpCodeLabel")}
								</Label>
								<Input
									id="totp-code"
									type="text"
									inputMode="text"
									autoComplete="one-time-code"
									placeholder={t("totpCodePlaceholder")}
									value={totpCode}
									onChange={(e) => setTotpCode(e.target.value)}
									required
									className="text-sm"
									data-testid="login-totp-code"
								/>
								<p className="text-muted-foreground text-xs">{t("totpHint")}</p>
							</div>
							<Button
								type="submit"
								className="h-9 w-full text-sm"
								isLoading={isLoading || isVerifying2FA}
								disabled={isLoading || isVerifying2FA}
								data-testid="login-totp-submit"
							>
								{isLoading || isVerifying2FA ? t("totpVerifying") : t("totpVerify")}
							</Button>
							<Button
								type="button"
								variant="ghost"
								className="h-8 w-full text-sm"
								onClick={handleBackToPassword}
								data-testid="login-totp-back"
							>
								{t("totpBack")}
							</Button>
						</form>
					) : (
						<form onSubmit={handleSubmit} className="space-y-5" data-testid="login-form">
							{errorMessage && (
								<div className="bg-destructive/10 text-destructive rounded-sm p-3 text-sm" data-testid="login-error">
									{errorMessage}
								</div>
							)}

							<div className="space-y-2">
								<Label htmlFor="username" className="text-sm font-medium">
									{t("username")}
								</Label>
								<Input
									id="username"
									type="text"
									placeholder={t("usernamePlaceholder")}
									value={username}
									onChange={(e) => setUsername(e.target.value)}
									required
									className="text-sm"
									autoComplete="username"
									data-testid="login-username"
								/>
							</div>

							<div className="space-y-2">
								<Label htmlFor="password" className="text-sm font-medium">
									{t("password")}
								</Label>
								<div className="relative">
									<Input
										id="password"
										type={showPassword ? "text" : "password"}
										placeholder={t("passwordPlaceholder")}
										value={password}
										onChange={(e) => setPassword(e.target.value)}
										required
										className="pr-10 text-sm"
										autoComplete="current-password"
										data-testid="login-password"
									/>
									<button
										type="button"
										onClick={() => setShowPassword(!showPassword)}
										className="text-muted-foreground hover:text-foreground absolute top-1/2 right-3 -translate-y-1/2 transition-colors"
										aria-label={showPassword ? t("hidePassword") : t("showPassword")}
									>
										{showPassword ? <EyeOff className="h-4 w-4" /> : <Eye className="h-4 w-4" />}
									</button>
								</div>
							</div>

							<Button
								type="submit"
								className="h-9 w-full text-sm"
								isLoading={isLoading || isLoggingIn}
								disabled={isLoading || isLoggingIn}
								data-testid="login-submit"
							>
								{isLoading || isLoggingIn ? t("signingIn") : t("signIn")}
							</Button>
						</form>
					)}

					{/* Footer icons — mirrors the main sidebar footer (home + GitHub + theme + language) */}
					<div className="flex items-center justify-center gap-4 pt-4">
						<a
							href="https://pin-gou.github.io/celer-route/"
							target="_blank"
							rel="noopener noreferrer"
							className="text-muted-foreground hover:text-primary transition-colors"
							title="Documentation"
						>
							<Globe className="h-5 w-5" />
						</a>
						<a
							href="https://github.com/pin-gou/celer-route"
							target="_blank"
							rel="noopener noreferrer"
							className="text-muted-foreground hover:text-primary transition-colors"
							title={t("githubRepository")}
						>
							<GithubLogoIcon className="h-5 w-5" size={22} weight="regular" />
						</a>
						<ThemeToggle />
						<LanguageSwitcher />
					</div>
				</div>
			</div>
		</div>
	);
}