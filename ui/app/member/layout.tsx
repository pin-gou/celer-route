import { ThemeProvider } from "@/components/themeProvider";
import { I18nProvider } from "@/lib/i18n/I18nProvider";
import { useBranding } from "@/lib/hooks/useBranding";
import { ReduxProvider } from "@/lib/store/provider";
import { createFileRoute, redirect, useChildMatches } from "@tanstack/react-router";
import { useTheme } from "next-themes";
import { NuqsAdapter } from "nuqs/adapters/tanstack-router";
import { useTranslation } from "react-i18next";
import { Toaster } from "sonner";
import MemberLoginPage from "./page";
import { MemberShell } from "./views/memberShell";

const MEMBER_LOGIN_PATH = "/member";
const MEMBER_HOME_PATH = "/member/home";

async function isMemberAuthenticated(): Promise<boolean> {
	try {
		const res = await fetch("/api/member/auth-status", { credentials: "include" });
		if (!res.ok) return false;
		const data = (await res.json()) as { authenticated?: boolean };
		return Boolean(data.authenticated);
	} catch {
		// Network/gateway failure: treat as unauthenticated. The login surface
		// still renders its form; child routes redirect to the login surface.
		return false;
	}
}

function RouteComponent() {
	const childMatches = useChildMatches();
	const isLoginSurface = childMatches.length === 0;
	return (
		<I18nProvider>
			<ThemeProvider attribute="class" defaultTheme="system" enableSystem>
				<ReduxProvider>
					<NuqsAdapter>
						<Toaster closeButton />
						{isLoginSurface ? (
							<div className="bg-background min-h-screen overflow-hidden">
								<MemberLoginPage />
							</div>
						) : (
							<MemberShell />
						)}
					</NuqsAdapter>
				</ReduxProvider>
			</ThemeProvider>
		</I18nProvider>
	);
}

function PendingCard() {
	const { resolvedTheme } = useTheme();
	const { t } = useTranslation("governance-ui");
	const { logoSrc, logoAlt } = useBranding(resolvedTheme === "dark");
	return (
		<div className="flex min-h-screen items-center justify-center p-4">
			<div className="w-full max-w-md">
				<div className="border-border bg-card w-full space-y-6 rounded-sm border p-8">
					<div className="flex items-center justify-center">
						<img src={logoSrc} alt={logoAlt} width={160} height={26} className="max-h-[40px] w-auto max-w-[220px] object-contain" />
					</div>
					<div className="text-muted-foreground py-6 text-center text-sm">{t("users.memberLogin.checkingSession")}</div>
				</div>
			</div>
		</div>
	);
}

function PendingComponent() {
	return (
		<I18nProvider>
			<ThemeProvider attribute="class" defaultTheme="system" enableSystem>
				<ReduxProvider>
					<PendingCard />
				</ReduxProvider>
			</ThemeProvider>
		</I18nProvider>
	);
}

// /member is the member login gate and the parent layout for the member
// portal (/member/home, /member/keys, /member/usage, /member/setup-guide).
//
// The loader branches on the requested path:
//   - Login surface (/member or /member/): an already signed-in member is
//     redirected to /member/home; otherwise the login form renders.
//   - Child routes: unauthenticated visitors are redirected to /member; the
//     route component then renders MemberShell around the child Outlet.
export const Route = createFileRoute("/member")({
	loader: async ({ location }) => {
		const isLoginSurface = location.pathname === MEMBER_LOGIN_PATH || location.pathname === `${MEMBER_LOGIN_PATH}/`;
		const authenticated = await isMemberAuthenticated();
		if (isLoginSurface) {
			if (authenticated) {
				throw redirect({ href: MEMBER_HOME_PATH });
			}
			return;
		}
		if (!authenticated) {
			throw redirect({ href: MEMBER_LOGIN_PATH });
		}
	},
	pendingComponent: PendingComponent,
	pendingMs: 0,
	component: RouteComponent,
});