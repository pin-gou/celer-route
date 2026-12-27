import { LanguageSwitcher } from "@/components/LanguageSwitcher/LanguageSwitcher";
import { NotificationBell } from "@/components/notifications/notificationBell";
import { Button } from "@/components/ui/button";
import { ThemeToggle } from "@/components/themeToggle";
import { useBranding } from "@/lib/hooks/useBranding";
import { getErrorMessage, useMemberLogoutMutation, useMemberMeQuery } from "@/lib/store";
import { Link, Outlet, useLocation, useNavigate } from "@tanstack/react-router";
import { Activity, BookOpen, Boxes, ClipboardList, FileText, Home, Inbox, KeyRound, LogOut, Settings } from "lucide-react";
import { useTheme } from "next-themes";
import { useEffect, useState } from "react";
import { useTranslation } from "react-i18next";
import { toast } from "sonner";

const NAV_ITEMS = [
	{ to: "/member/home", labelKey: "users.memberPortal.nav.home", icon: Home, testId: "member-shell-nav-home" },
	{ to: "/member/invitations", labelKey: "users.memberPortal.nav.invitations", icon: Inbox, testId: "member-shell-nav-invitations" },
	{ to: "/member/keys", labelKey: "users.memberPortal.nav.keys", icon: KeyRound, testId: "member-shell-nav-keys" },
	{ to: "/member/requests", labelKey: "users.memberPortal.nav.requests", icon: ClipboardList, testId: "member-shell-nav-requests" },
	{ to: "/member/usage", labelKey: "users.memberPortal.nav.usage", icon: Activity, testId: "member-shell-nav-usage" },
	{ to: "/member/logs", labelKey: "users.memberPortal.nav.logs", icon: FileText, testId: "member-shell-nav-logs" },
	{ to: "/member/models", labelKey: "users.memberPortal.nav.models", icon: Boxes, testId: "member-shell-nav-models" },
	{ to: "/member/settings", labelKey: "users.memberPortal.nav.settings", icon: Settings, testId: "member-shell-nav-settings" },
	{ to: "/member/setup-guide", labelKey: "users.memberPortal.nav.setupGuide", icon: BookOpen, testId: "member-shell-nav-setup-guide" },
] as const;

// Standalone chrome for the member portal (/member/home, /member/keys,
// /member/requests, /member/usage, /member/settings, /member/setup-guide).
// Deliberately does NOT reuse
// ClientLayout: no admin Sidebar / CommandPalette / OnboardingWidget /
// WebSocketProvider, and no /api/config bootstrap call. The only network
// calls are member-scoped (auth-status from the parent loader, /member/me,
// and /member/logout). Branding falls back to the bundled assets because
// useBranding skips its enterprise-only query on OSS.
export function MemberShell() {
	const { t } = useTranslation("governance-ui");
	const { resolvedTheme } = useTheme();
	const [mounted, setMounted] = useState(false);
	const location = useLocation();
	const navigate = useNavigate();
	const { data, isLoading } = useMemberMeQuery();
	const [memberLogout, { isLoading: isLoggingOut }] = useMemberLogoutMutation();
	const { logoSrc, logoAlt } = useBranding(mounted && resolvedTheme === "dark");

	useEffect(() => {
		setMounted(true);
	}, []);

	const onSignOut = async () => {
		try {
			await memberLogout().unwrap();
			toast.success(t("users.memberPortal.signedOut"));
			navigate({ to: "/member" });
		} catch (e) {
			toast.error(getErrorMessage(e));
		}
	};

	const user = data?.user;

	return (
		<div className="bg-background flex min-h-screen flex-col" data-testid="member-shell">
			<header className="border-border bg-card sticky top-0 z-10 border-b">
				<div className="mx-auto flex w-full max-w-6xl flex-wrap items-center justify-between gap-3 px-4 py-3 md:px-8">
					<div className="flex flex-wrap items-center gap-4 md:gap-6">
						<Link to="/member/home" className="flex shrink-0 items-center" data-testid="member-shell-brand">
							<img src={logoSrc} alt={logoAlt} width={160} height={26} className="max-h-[32px] w-auto max-w-[180px] object-contain" />
						</Link>
						<nav className="flex flex-wrap items-center gap-1" data-testid="member-shell-nav">
							{NAV_ITEMS.map((item) => {
								const Icon = item.icon;
								const isActive = location.pathname === item.to || location.pathname.startsWith(`${item.to}/`);
								return (
									<Link
										key={item.to}
										to={item.to}
										data-testid={item.testId}
										aria-current={isActive ? "page" : undefined}
										className={`flex items-center gap-1.5 rounded-md px-3 py-1.5 text-sm transition-colors ${
											isActive ? "bg-accent text-foreground font-medium" : "text-muted-foreground hover:text-foreground hover:bg-accent/50"
										}`}
									>
										<Icon className="h-4 w-4" />
										{t(item.labelKey)}
									</Link>
								);
							})}
						</nav>
					</div>

					<div className="flex flex-wrap items-center gap-3">
						<div className="text-right leading-tight">
							<p className="text-foreground max-w-[220px] truncate text-sm font-medium" data-testid="member-shell-email">
								{isLoading ? "…" : (user?.email ?? "—")}
							</p>
							{user && (
								<p className="text-muted-foreground text-xs" data-testid="member-shell-role">
									{t(`users.memberPortal.role_${user.role}`)}
								</p>
							)}
						</div>
						<NotificationBell audience="user" testIdPrefix="member-notification" />
						<ThemeToggle />
						<LanguageSwitcher />
						<Button variant="outline" size="sm" onClick={onSignOut} isLoading={isLoggingOut} data-testid="member-shell-signout">
							<LogOut className="mr-1.5 h-4 w-4" />
							{t("users.memberPortal.signOut")}
						</Button>
					</div>
				</div>
			</header>

			<main className="min-w-0 flex-1">
				<Outlet />
			</main>
		</div>
	);
}