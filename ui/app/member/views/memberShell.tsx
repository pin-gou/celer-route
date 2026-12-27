import { LanguageSwitcher } from "@/components/LanguageSwitcher/LanguageSwitcher";
import { MemberBreadcrumb } from "@/components/memberBreadcrumb";
import { MemberCommandPalette } from "@/components/memberCommandPalette";
import { NotificationBell } from "@/components/notifications/notificationBell";
import { ThemeToggle } from "@/components/themeToggle";
import { Button } from "@/components/ui/button";
import {
	DropdownMenu,
	DropdownMenuContent,
	DropdownMenuItem,
	DropdownMenuLabel,
	DropdownMenuSeparator,
	DropdownMenuTrigger,
} from "@/components/ui/dropdownMenu";
import { useIsMobile } from "@/hooks/use-mobile";
import { useBranding } from "@/lib/hooks/useBranding";
import { detectCommandPaletteShortcut } from "@/lib/navigation/commandPalette";
import { openMemberCommandPalette, resolveActiveMemberNavItemId, resolveMemberNavSections } from "@/lib/navigation/memberNav";
import { getErrorMessage, useListMemberInvitationsQuery, useMemberLogoutMutation, useMemberMeQuery } from "@/lib/store";
import { Link, Outlet, useLocation, useNavigate } from "@tanstack/react-router";
import { LogOut, Search, UserRound } from "lucide-react";
import { useTheme } from "next-themes";
import { useEffect, useMemo, useState } from "react";
import { useTranslation } from "react-i18next";
import { toast } from "sonner";

const INVITATIONS_POLL_MS = 60_000;

function MemberAccountMenu({
	email,
	roleLabel,
	isLoading,
	onSignOut,
	isLoggingOut,
}: {
	email?: string;
	roleLabel?: string;
	isLoading: boolean;
	onSignOut: () => void | Promise<void>;
	isLoggingOut: boolean;
}) {
	const { t } = useTranslation("governance-ui");
	const label = t("users.memberPortal.accountMenu");
	return (
		<DropdownMenu>
			<DropdownMenuTrigger asChild>
				<Button
					type="button"
					variant="ghost"
					size="icon"
					data-testid="member-shell-account-menu-trigger"
					aria-label={label}
					title={label}
					className="text-muted-foreground hover:text-primary h-10 w-10"
				>
					<UserRound className="h-4 w-4" />
				</Button>
			</DropdownMenuTrigger>
			<DropdownMenuContent align="end" className="w-60" data-testid="member-shell-account-menu">
				<DropdownMenuLabel className="space-y-0.5 font-normal">
					<span className="text-foreground block truncate text-sm font-medium" data-testid="member-shell-email">
						{isLoading ? "…" : (email ?? "—")}
					</span>
					{roleLabel ? (
						<span className="text-muted-foreground block text-xs" data-testid="member-shell-role">
							{roleLabel}
						</span>
					) : null}
				</DropdownMenuLabel>
				<DropdownMenuSeparator />
				<DropdownMenuItem asChild>
					<button
						type="button"
						onClick={() => void onSignOut()}
						disabled={isLoggingOut}
						data-testid="member-shell-signout"
						className="flex w-full cursor-pointer items-center gap-2 text-left"
					>
						<LogOut className="h-4 w-4" />
						{t("users.memberPortal.signOut")}
					</button>
				</DropdownMenuItem>
			</DropdownMenuContent>
		</DropdownMenu>
	);
}

// Standalone chrome for the member portal (/member/*). Deliberately does NOT
// reuse ClientLayout: no admin Sidebar / admin CommandPalette / OnboardingWidget
// / WebSocketProvider, and no /api/config bootstrap call. Network calls stay
// member-scoped (auth-status from the parent loader, /member/me, pending
// invitations badge when signed in, logout, and member notifications).
export function MemberShell() {
	const { t, i18n } = useTranslation("governance-ui");
	const language = i18n?.language;
	const { resolvedTheme } = useTheme();
	const [mounted, setMounted] = useState(false);
	const pathname = useLocation({ select: (location) => location.pathname });
	const navigate = useNavigate();
	const isMobile = useIsMobile();
	const { data, isLoading } = useMemberMeQuery();
	const [memberLogout, { isLoading: isLoggingOut }] = useMemberLogoutMutation();
	const { logoSrc, logoAlt } = useBranding(mounted && resolvedTheme === "dark");
	const user = data?.user;

	// Pending invitations badge: only query once the member session is
	// confirmed by /member/me, never when unauthenticated, and degrade silently
	// on error (no badge, shell keeps working). Polling pauses when unfocused.
	const { data: invitationsData } = useListMemberInvitationsQuery(
		{ status: "pending", limit: 1, offset: 0 },
		{
			skip: !user,
			pollingInterval: INVITATIONS_POLL_MS,
			skipPollingIfUnfocused: true,
		},
	);
	const pendingInvitationCount = invitationsData?.pending_count ?? 0;

	const shortcutLabel = useMemo(() => detectCommandPaletteShortcut().label, []);

	useEffect(() => {
		setMounted(true);
	}, []);

	const memberTeams = useMemo(() => data?.teams ?? [], [data?.teams]);
	const sections = useMemo(() => resolveMemberNavSections((key) => t(key)), [t, language]);
	const activeItemId = useMemo(() => resolveActiveMemberNavItemId(pathname), [pathname]);

	const onSignOut = async () => {
		try {
			await memberLogout().unwrap();
			toast.success(t("users.memberPortal.signedOut"));
			navigate({ to: "/member" });
		} catch (e) {
			toast.error(getErrorMessage(e));
		}
	};

	const roleLabel = user ? t(`users.memberPortal.role_${user.role}`) : undefined;

	return (
		<div className="bg-background flex min-h-screen flex-col" data-testid="member-shell">
			<header className="border-border bg-card sticky top-0 z-20 border-b">
				<div className="mx-auto w-full max-w-7xl px-4 py-2 md:px-8">
					<div className="flex items-center justify-between gap-2 md:gap-4">
						<Link to="/member/home" className="flex shrink-0 items-center" data-testid="member-shell-brand">
							<img
								src={logoSrc}
								alt={logoAlt}
								width={160}
								height={26}
								className="max-h-[28px] w-auto max-w-[120px] object-contain md:max-h-[32px] md:max-w-[180px]"
							/>
						</Link>

						<div className="flex shrink-0 items-center gap-0.5 md:gap-2">
							{!isMobile && (
								<div className="text-right leading-tight">
									<p className="text-foreground max-w-[220px] truncate text-sm font-medium" data-testid="member-shell-email">
										{isLoading ? "…" : (user?.email ?? "—")}
									</p>
									{user && (
										<p className="text-muted-foreground text-xs" data-testid="member-shell-role">
											{roleLabel}
										</p>
									)}
								</div>
							)}
							<Button
								type="button"
								variant="ghost"
								size="icon"
								className="text-muted-foreground hover:text-primary h-10 w-10 md:h-8 md:w-8"
								onClick={openMemberCommandPalette}
								data-testid="member-shell-command-palette-trigger"
								aria-label={t("users.memberPortal.quickNav.open")}
								title={`${t("users.memberPortal.quickNav.open")} (${shortcutLabel})`}
							>
								<Search className="h-4 w-4" />
							</Button>
							<NotificationBell audience="user" testIdPrefix="member-notification" className="h-10 w-10 md:h-8 md:w-8" />
							<ThemeToggle className="h-10 w-10 md:h-8 md:w-8" />
							<LanguageSwitcher className="h-10 min-w-10 md:h-8 md:min-w-8" />
							{isMobile ? (
								<MemberAccountMenu
									email={user?.email}
									roleLabel={roleLabel}
									isLoading={isLoading}
									onSignOut={onSignOut}
									isLoggingOut={isLoggingOut}
								/>
							) : (
								<Button
									variant="outline"
									size="sm"
									onClick={onSignOut}
									isLoading={isLoggingOut}
									data-testid="member-shell-signout"
									className="h-8"
								>
									<LogOut className="mr-1.5 h-4 w-4" />
									{t("users.memberPortal.signOut")}
								</Button>
							)}
						</div>
					</div>

					<nav
						aria-label={t("users.memberPortal.nav.label")}
						data-testid="member-shell-nav"
						className="mt-2 min-w-0 overflow-x-auto border-t pt-2 md:overflow-visible"
					>
						<div className="flex min-w-max items-center gap-3 md:min-w-0 md:flex-wrap md:gap-x-5 md:gap-y-1">
							{sections.map((section) => (
								<div key={section.id} className="flex items-center gap-1.5" data-testid={`member-shell-nav-section-${section.id}`}>
									<span className="text-muted-foreground hidden shrink-0 text-[10px] font-medium tracking-wide uppercase md:inline">
										{section.title}
									</span>
									<div className="flex items-center gap-0.5">
										{section.items.map((item) => {
											const Icon = item.icon;
											const isActive = activeItemId === item.id;
											return (
												<Link
													key={item.id}
													to={item.url}
													data-testid={item.testId}
													data-member-nav-id={item.id}
													aria-current={isActive ? "page" : undefined}
													className={`inline-flex min-h-10 shrink-0 items-center gap-1.5 rounded-md px-2.5 text-sm transition-colors ${
														isActive
															? "bg-accent text-foreground font-medium"
															: "text-muted-foreground hover:text-foreground hover:bg-accent/50"
													}`}
												>
													<Icon className="h-4 w-4 shrink-0" />
													<span>{item.title}</span>
													{item.id === "invitations" && pendingInvitationCount > 0 ? (
														<span
															data-testid="member-shell-nav-invitations-badge"
															aria-label={t("users.memberPortal.nav.pendingInvitations", {
																count: pendingInvitationCount,
															})}
															title={t("users.memberPortal.nav.pendingInvitations", {
																count: pendingInvitationCount,
															})}
															className="bg-primary text-primary-foreground inline-flex min-w-[18px] items-center justify-center rounded-full px-1 text-[10px] leading-4 font-medium"
														>
															{pendingInvitationCount > 99 ? "99+" : pendingInvitationCount}
														</span>
													) : null}
												</Link>
											);
										})}
									</div>
								</div>
							))}
						</div>
					</nav>
				</div>
			</header>

			<main className="min-w-0 flex-1">
				<MemberBreadcrumb className="mx-auto w-full max-w-6xl px-4 pt-4 md:px-8" />
				<Outlet />
			</main>

			<MemberCommandPalette teams={memberTeams} />
		</div>
	);
}