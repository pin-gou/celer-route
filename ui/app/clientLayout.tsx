import FullPageLoader from "@/components/fullPageLoader";
import NotAvailableBanner from "@/components/notAvailableBanner";
import OnboardingWidget from "@/components/onboardingWidget";
import ProgressProvider from "@/components/progressBar";
import Sidebar from "@/components/sidebar";
import CommandPalette from "@/components/commandPalette";
import { Button } from "@/components/ui/button";
import { SidebarProvider, useSidebar } from "@/components/ui/sidebar";
import { ThemeProvider } from "@/components/themeProvider";
import TrialExpiryBanner from "@/components/trialExpiryBanner";
import { useIsMobile } from "@/hooks/use-mobile";
import { I18nProvider } from "@/lib/i18n/I18nProvider";
import { useStoreSync } from "@/hooks/useStoreSync";
import { WebSocketProvider } from "@/hooks/useWebSocket";
import { getErrorMessage, ReduxProvider, useGetCoreConfigQuery, useIsAuthEnabledQuery } from "@/lib/store";
import { BifrostConfig } from "@/lib/types/config";
import { RbacProvider, useRbacContext } from "@/lib/rbac";
import { useLocation, useMatches } from "@tanstack/react-router";
import { Menu } from "lucide-react";
import { NuqsAdapter } from "nuqs/adapters/tanstack-router";
import { lazy, Suspense, useEffect, useState } from "react";
import { CookiesProvider } from "react-cookie";
import { toast, Toaster } from "sonner";

// Lazy import — only loaded in development, completely excluded from prod bundle
const DevProfilerLazy = lazy(() =>
	import("@/components/devProfiler").then((mod) => ({
		default: mod.DevProfiler,
	})),
);
const DevProfiler = () => (
	<Suspense fallback={null}>
		<DevProfilerLazy />
	</Suspense>
);

function StoreSyncInitializer() {
	useStoreSync();
	return null;
}

// Mobile-only hamburger trigger — sits at the top of the workspace content
// on phones so the user can open the Sheet-mode sidebar (which is hidden by
// design on narrow viewports, see ui/components/ui/sidebar.tsx). Uses
// useSidebar() so it shares state with the sidebar's Sheet drawer.
function MobileSidebarTrigger() {
	const isMobile = useIsMobile();
	const { toggleSidebar } = useSidebar();
	if (!isMobile) return null;
	return (
		<Button
			type="button"
			variant="ghost"
			size="icon"
			className="text-muted-foreground hover:text-foreground hover:bg-sidebar-accent -ml-1 size-8"
			onClick={toggleSidebar}
			data-testid="mobile-sidebar-trigger"
			aria-label="Open navigation menu"
		>
			<Menu className="size-5" />
		</Button>
	);
}

function AppContent({ children }: { children: React.ReactNode }) {
	// Routes can declare `staticData: { tempTokenScoped: true }` to advertise that
	// they're reachable via a server-emitted, temp-token-bearing URL by visitors
	// without a dashboard session. The actual layout choice is made per-visitor:
	// an authenticated admin still sees the full dashboard chrome, while an
	// anonymous visitor arriving with `#t=<token>` gets a stripped MinimalShell.
	// The auth-via-temp-token half lives in <TempTokenScope>.
	const matches = useMatches();
	const pathname = useLocation({ select: (l) => l.pathname });
	// The floating setup checklist is redundant on the home and onboarding routes
	// — those pages have their own setup-affordance UI (home's SetupStatusBar
	// and onboarding's full wizard). Hiding the widget there avoids double
	// prompts and keeps the first-run experience focused.
	const suppressOnboardingWidget = pathname.startsWith("/workspace/home") || pathname.startsWith("/workspace/onboarding");
	const tempTokenScoped = matches.some((m) => (m.staticData as { tempTokenScoped?: boolean } | undefined)?.tempTokenScoped === true);
	// publicShell: route declares it's a static, auth-free page that should
	// always render MinimalShell — no chrome, no auth probe, no API calls.
	// Used by the post-OAuth "authentication successful" landing, which has
	// neither a fragment nor a cookie to drive the tempTokenScoped per-visitor
	// logic.
	const publicShell = matches.some((m) => (m.staticData as { publicShell?: boolean } | undefined)?.publicShell === true);
	// hideSidebar: route renders full-screen content (e.g. the standalone log
	// detail page opened in a new window). Same chrome as the workspace, but
	// without the sidebar or content-container border.
	const hideSidebar = matches.some((m) => (m.staticData as { hideSidebar?: boolean } | undefined)?.hideSidebar === true);

	// Probe dashboard auth state on opted-in routes. is-auth-enabled is whitelisted
	// (no 401 risk) and returns whether the current cookie is a valid session.
	const { data: authState, isLoading: authLoading } = useIsAuthEnabledQuery(undefined, { skip: !tempTokenScoped });

	// Snapshot fragment presence at mount: TempTokenScope strips the fragment
	// shortly after, so re-reading window.location.hash would flip false on
	// re-render. Only fragment-bearing arrivals are MinimalShell candidates.
	const [hadFragmentTempToken] = useState(() => {
		if (typeof window === "undefined") return false;
		const fragment = window.location.hash;
		if (!fragment || fragment.length < 2) return false;
		return !!new URLSearchParams(fragment.slice(1)).get("t");
	});

	const useMinimalShell = tempTokenScoped && !!authState?.is_auth_enabled && !authState?.has_valid_token && hadFragmentTempToken;

	const {
		data: bifrostConfig,
		error,
		isLoading,
	} = useGetCoreConfigQuery(
		{},
		{
			skip: publicShell || useMinimalShell || (tempTokenScoped && authLoading),
		},
	);

	// Permissions are restored from sessionStorage (async) and refreshed from the
	// API. Until that first resolve, useRbac() returns false for everything, which
	// would briefly collapse the sidebar to a single tab and flash NoPermissionView
	// on the active route. Gate the full dashboard chrome on it; the cached read is
	// a single frame so this is imperceptible. Minimal/public shells don't use RBAC
	// and are handled by the early returns below.
	const { isLoading: rbacLoading } = useRbacContext();

	useEffect(() => {
		if (error) {
			toast.error(getErrorMessage(error));
		}
	}, [error]);

	if (publicShell) {
		return <MinimalShell>{children}</MinimalShell>;
	}
	if (tempTokenScoped && authLoading) {
		return <FullPageLoader />;
	}
	if (useMinimalShell) {
		return <MinimalShell>{children}</MinimalShell>;
	}

	if (rbacLoading) {
		return <FullPageLoader />;
	}

	if (hideSidebar) {
		return (
			<WebSocketProvider>
				<CookiesProvider>
					<StoreSyncInitializer />
					<div className="dark:bg-card custom-scrollbar h-screen w-full overflow-auto bg-white">
						{isLoading ? <FullPageLoader /> : <FullPage config={bifrostConfig}>{children}</FullPage>}
					</div>
				</CookiesProvider>
			</WebSocketProvider>
		);
	}

	return (
		<WebSocketProvider>
			<CookiesProvider>
				<StoreSyncInitializer />
				<SidebarProvider>
					<Sidebar />
					<div className="dark:bg-card custom-scrollbar content-container safe-area-top safe-area-bottom mx-0 my-[0.5rem] h-[calc(100dvh-1rem)] w-full min-w-0 overflow-x-hidden rounded-md border border-gray-200 bg-white md:mx-0 md:mr-[0.5rem] md:min-w-xl md:overflow-auto dark:border-zinc-800">
						<div className="flex items-center gap-1 px-3 pt-1 md:hidden">
							<MobileSidebarTrigger />
						</div>
						<div className="px-4 md:px-10">
							<TrialExpiryBanner />
						</div>
						<main className="custom-scrollbar content-container-inner relative mx-auto flex h-full min-h-0 flex-col overflow-y-hidden p-3 md:p-4">
							{isLoading ? <FullPageLoader /> : <FullPage config={bifrostConfig}>{children}</FullPage>}
						</main>
						{bifrostConfig?.is_db_connected && !suppressOnboardingWidget && <OnboardingWidget />}
					</div>
				</SidebarProvider>
			</CookiesProvider>
		</WebSocketProvider>
	);
}

// MinimalShell renders a centered container without sidebar, websocket,
// store-sync, or any dashboard-config fetches. Used for routes that opt
// in via `staticData.tempTokenScoped` — typically public, scoped pages
// like the MCP per-user OAuth auth page.
function MinimalShell({ children }: { children: React.ReactNode }) {
	return (
		<div className="dark:bg-card custom-scrollbar content-container safe-area-top safe-area-bottom my-[0.5rem] h-[calc(100dvh-1rem)] w-full overflow-auto rounded-md border border-gray-200 bg-white px-4 md:px-10 dark:border-zinc-800">
			<main className="custom-scrollbar content-container-inner relative mx-auto flex h-full min-h-0 flex-col overflow-y-hidden p-3 md:p-4">
				{children}
			</main>
		</div>
	);
}

function FullPage({ config, children }: { config: BifrostConfig | undefined; children: React.ReactNode }) {
	const pathname = useLocation({ select: (l) => l.pathname });
	if (config && config.is_db_connected) {
		return children;
	}
	if (config && config.is_logs_connected && pathname.startsWith("/workspace/logs")) {
		return children;
	}
	return <NotAvailableBanner />;
}

export function ClientLayout({ children }: { children: React.ReactNode }) {
	return (
		<I18nProvider>
			<ProgressProvider>
				<ThemeProvider attribute="class" defaultTheme="system" enableSystem>
					<Toaster closeButton />
					<ReduxProvider>
						<NuqsAdapter>
							<RbacProvider>
								<AppContent>{children}</AppContent>
								{/* Global command palette (⌘K). Mounted here so the
								    shortcut works on every workspace route, including
								    the ones that render without the sidebar. */}
								<CommandPalette />
								{process.env.NODE_ENV === "development" && !process.env.BIFROST_DISABLE_PROFILER && <DevProfiler />}
							</RbacProvider>
						</NuqsAdapter>
					</ReduxProvider>
				</ThemeProvider>
			</ProgressProvider>
		</I18nProvider>
	);
}