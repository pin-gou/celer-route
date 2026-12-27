// @vitest-environment jsdom
//
// N2 — sidebar default expansion, persistence/migration, active highlight,
// collapsed rail flyout, footer menus and mobile sheet behavior.
import { fireEvent, render, screen, waitFor, cleanup } from "@testing-library/react";
import React from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

const mocks = vi.hoisted(() => ({
	pathname: "/workspace/dashboard",
	searchStr: "",
	locale: "en",
	isMobile: false,
	navigate: vi.fn(),
	logout: vi.fn(() => ({ unwrap: () => Promise.resolve() })),
	cookies: {} as Record<string, string>,
	setCookie: vi.fn(),
	removeCookie: vi.fn(),
	coreConfig: {
		is_db_connected: true,
		env_label: null as string | null,
		auth_config: { is_enabled: true },
	} as Record<string, unknown>,
	onboarding: {
		steps: [] as { id: string; complete: boolean }[],
		skippedIds: [] as string[],
		checklistReady: false,
		isDismissedForAll: false,
	},
}));

vi.mock("react-i18next", async () => {
	const en = (await import("@/locales/en/common.json")).default as Record<string, unknown>;
	const zh = (await import("@/locales/zh-CN/common.json")).default as Record<string, unknown>;
	const lookup = (dict: Record<string, unknown>, key: string): unknown => {
		return key.split(".").reduce<unknown>((value, part) => {
			if (value && typeof value === "object") return (value as Record<string, unknown>)[part];
			return undefined;
		}, dict);
	};
	const translate = (key: string, options?: Record<string, unknown>) => {
		const dict = mocks.locale === "zh-CN" ? zh : en;
		const value = lookup(dict, key);
		if (typeof value !== "string") return key;
		return value.replace(/\{\{(\w+)\}\}/g, (_match, name: string) => String(options?.[name] ?? ""));
	};
	return {
		useTranslation: () => ({
			t: translate,
			i18n: {
				language: mocks.locale,
				changeLanguage: () => Promise.resolve(),
			},
		}),
	};
});

vi.mock("@/hooks/useNavItems", async () => {
	const registry = await import("@/lib/navigation/registry");
	const { useTranslation } = await import("react-i18next");
	const ctx = registry.buildNavAccessContext({
		logs: true,
		dashboard: true,
		modelProviders: true,
		plugins: true,
		routingRules: true,
		settings: true,
		governance: true,
		virtualKeys: true,
		mcpGateway: true,
		mcpLogs: true,
		observability: true,
		promptRepository: true,
		skillsRepository: true,
		isDbConnected: true,
		adminPermissions: null,
	});
	return {
		MCPIcon: () => null,
		useNavItems: () => {
			const { t } = useTranslation("common");
			const resolved = registry.resolveNavRegistry(registry.NAV_SECTIONS, ctx, t);
			return {
				...resolved,
				personalItems: registry.resolvePersonalNavItems(ctx, t),
			};
		},
	};
});

vi.mock("@tanstack/react-router", async () => {
	const R = await import("react");
	return {
		Link: R.forwardRef(function MockLink(props: Record<string, unknown>, ref: React.Ref<HTMLAnchorElement>) {
			const { to, children, onClick, ...rest } = props as {
				to?: string;
				children?: React.ReactNode;
				onClick?: (event: React.MouseEvent<HTMLAnchorElement>) => void;
			} & Record<string, unknown>;
			return (
				<a
					ref={ref}
					href={to}
					{...rest}
					onClick={(event) => {
						onClick?.(event);
						event.preventDefault();
					}}
				>
					{children}
				</a>
			);
		}),
		useLocation: (options?: { select?: (location: { pathname: string; searchStr: string }) => unknown }) => {
			const location = { pathname: mocks.pathname, searchStr: mocks.searchStr };
			return options?.select ? options.select(location) : location;
		},
		useNavigate: () => mocks.navigate,
	};
});

vi.mock("@/lib/store", () => ({
	useGetCoreConfigQuery: () => ({ data: mocks.coreConfig }),
	useGetLatestReleaseQuery: () => ({ data: undefined }),
	useGetVersionQuery: () => ({ data: "1.0.0" }),
	useLogoutMutation: () => [mocks.logout],
}));

vi.mock("@/hooks/useWebSocket", () => ({
	useWebSocket: () => ({ isConnected: false }),
}));

vi.mock("@/hooks/use-mobile", () => ({
	useIsMobile: () => mocks.isMobile,
}));

vi.mock("@/lib/hooks/useBranding", () => ({
	useBranding: () => ({ logoSrc: "/logo.svg", iconSrc: "/icon.svg", logoAlt: "celer-route" }),
}));

vi.mock("react-cookie", () => ({
	useCookies: () => [mocks.cookies, mocks.setCookie, mocks.removeCookie],
}));

vi.mock("@/hooks/useOnboardingChecklist", () => ({
	HIDDEN_UNTIL_NAV_COOKIE: "bifrost_onboarding_hidden_until_nav",
	REMIND_LATER_COOKIE: "bifrost_onboarding_remind_at",
	useOnboardingChecklist: () => mocks.onboarding,
}));

vi.mock("next-themes", () => ({
	useTheme: () => ({ resolvedTheme: "light", setTheme: vi.fn() }),
}));

vi.mock("@/lib/i18n/useLocale", () => ({
	useLocale: () => ({
		locale: mocks.locale,
		setLocale: (locale: string) => {
			mocks.locale = locale;
		},
		availableLocales: ["en", "zh-CN"],
	}),
}));

vi.mock("@/lib/i18n/config", () => ({
	LOCALE_LABELS: { en: "English", "zh-CN": "简体中文" },
	SUPPORTED_LOCALES: ["en", "zh-CN"],
}));

vi.mock("@/components/notifications/notificationBell", async () => {
	const R = await import("react");
	return {
		NotificationBell: ({ testIdPrefix, className }: { testIdPrefix: string; className?: string }) =>
			R.createElement(
				"button",
				{
					type: "button",
					"data-testid": `${testIdPrefix}-bell`,
					"aria-label": "Notifications",
					title: "Notifications",
					className,
				},
				"bell",
			),
	};
});

import AppSidebar from "@/components/sidebar";
import { MobileSidebarTrigger } from "@/components/mobileSidebarTrigger";
import { SidebarProvider, useSidebar } from "@/components/ui/sidebar";

function MobileSheetOpener() {
	const { setOpenMobile } = useSidebar();
	return (
		<button type="button" data-testid="test-open-mobile-sheet" onClick={() => setOpenMobile(true)}>
			open
		</button>
	);
}

const renderSidebar = (
	options: {
		pathname?: string;
		collapsed?: boolean;
		isMobile?: boolean;
		storage?: Record<string, string>;
		withMobileOpener?: boolean;
	} = {},
) => {
	mocks.pathname = options.pathname ?? "/workspace/dashboard";
	mocks.isMobile = options.isMobile ?? false;
	localStorage.clear();
	for (const [key, value] of Object.entries(options.storage ?? {})) {
		localStorage.setItem(key, value);
	}
	const tree = () => (
		<SidebarProvider defaultOpen={!options.collapsed}>
			{options.withMobileOpener && <MobileSheetOpener />}
			<AppSidebar />
		</SidebarProvider>
	);
	const result = render(tree());
	return { ...result, rerenderSidebar: () => result.rerender(tree()) };
};

const parentToggle = (url: string) => {
	const button = document.querySelector(`button[data-nav-id][data-nav-url="${url}"][aria-expanded]`) as HTMLButtonElement | null;
	if (!button) throw new Error(`parent toggle not found for ${url}`);
	return button;
};

const navLink = (url: string) => document.querySelector(`a[data-nav-url="${url}"]`) as HTMLAnchorElement | null;

const activeNavElements = () => Array.from(document.querySelectorAll('[data-nav-active="true"]'));

beforeEach(() => {
	mocks.pathname = "/workspace/dashboard";
	mocks.searchStr = "";
	mocks.locale = "en";
	mocks.isMobile = false;
	mocks.cookies = {};
	mocks.coreConfig = { is_db_connected: true, env_label: null, auth_config: { is_enabled: true } };
	mocks.onboarding = { steps: [], skippedIds: [], checklistReady: false, isDismissedForAll: false };
	mocks.navigate.mockReset();
	mocks.logout.mockClear();
	Object.defineProperty(Element.prototype, "scrollIntoView", {
		writable: true,
		configurable: true,
		value: vi.fn(),
	});
});

afterEach(() => {
	cleanup();
	vi.clearAllMocks();
});

describe("Sidebar default expansion & persistence (N2)", () => {
	it("expands only the active path when there is no stored state", () => {
		renderSidebar({ pathname: "/workspace/reports/cost" });

		expect(parentToggle("/workspace/reports").getAttribute("aria-expanded")).toBe("true");
		expect(parentToggle("/workspace/alerting").getAttribute("aria-expanded")).toBe("false");
		expect(parentToggle("/workspace/custom-pricing").getAttribute("aria-expanded")).toBe("false");
		expect(parentToggle("/workspace/mcp-registry").getAttribute("aria-expanded")).toBe("false");
		expect(parentToggle("/workspace/config").getAttribute("aria-expanded")).toBe("false");
		expect(navLink("/workspace/reports/cost")).not.toBeNull();
		expect(navLink("/workspace/alerting/events")).toBeNull();

		const stored = JSON.parse(localStorage.getItem("celer-route.sidebar.expanded.v3")!);
		expect(stored.version).toBe(3);
		expect(stored.expanded).toEqual(["reports"]);
		expect(stored.manualExpanded).toEqual([]);
	});

	it("collapses every parent when no navigation parent is active", () => {
		renderSidebar({ pathname: "/workspace/providers" });
		for (const url of [
			"/workspace/reports",
			"/workspace/alerting",
			"/workspace/custom-pricing",
			"/workspace/mcp-registry",
			"/workspace/config",
		]) {
			expect(parentToggle(url).getAttribute("aria-expanded")).toBe("false");
		}
		const stored = JSON.parse(localStorage.getItem("celer-route.sidebar.expanded.v3")!);
		expect(stored.expanded).toEqual([]);

		// Section headings stay rendered even when every item under them is
		// collapsed (only permission filtering removes a whole section).
		for (const sectionId of ["workspace", "routing", "observability", "extensions", "organization", "system"]) {
			expect(screen.getByTestId(`sidebar-section-${sectionId}`)).toBeTruthy();
		}
	});

	it("on route change auto-expands the new active path, collapses the old auto parent, and keeps manual expansions", () => {
		const { rerenderSidebar } = renderSidebar({ pathname: "/workspace/reports/cost" });
		expect(parentToggle("/workspace/reports").getAttribute("aria-expanded")).toBe("true");

		fireEvent.click(parentToggle("/workspace/custom-pricing"));
		expect(parentToggle("/workspace/custom-pricing").getAttribute("aria-expanded")).toBe("true");

		mocks.pathname = "/workspace/alerting/events";
		rerenderSidebar();

		expect(parentToggle("/workspace/alerting").getAttribute("aria-expanded")).toBe("true");
		expect(parentToggle("/workspace/reports").getAttribute("aria-expanded")).toBe("false");
		expect(parentToggle("/workspace/custom-pricing").getAttribute("aria-expanded")).toBe("true");

		const stored = JSON.parse(localStorage.getItem("celer-route.sidebar.expanded.v3")!);
		expect(stored.expanded).toEqual(["alerting", "custom-pricing"]);
		expect(stored.manualExpanded).toEqual(["custom-pricing"]);
		expect(stored.autoExpanded).toEqual(["alerting"]);
	});

	it("migrates a v2 URL array to stable ids and writes v3", () => {
		renderSidebar({
			pathname: "/workspace/home",
			storage: { "bifrost.sidebar.expanded.v2": JSON.stringify(["/workspace/reports", "/workspace/alerting"]) },
		});

		expect(parentToggle("/workspace/reports").getAttribute("aria-expanded")).toBe("true");
		expect(parentToggle("/workspace/alerting").getAttribute("aria-expanded")).toBe("true");
		expect(parentToggle("/workspace/config").getAttribute("aria-expanded")).toBe("false");

		const stored = JSON.parse(localStorage.getItem("celer-route.sidebar.expanded.v3")!);
		expect(stored.version).toBe(3);
		expect([...stored.manualExpanded].sort()).toEqual(["alerting", "reports"]);
	});

	it("falls back to active-path-only on corrupt v3 storage", () => {
		renderSidebar({
			pathname: "/workspace/reports/cost",
			storage: { "celer-route.sidebar.expanded.v3": "{bad-json" },
		});
		expect(parentToggle("/workspace/reports").getAttribute("aria-expanded")).toBe("true");
		expect(parentToggle("/workspace/alerting").getAttribute("aria-expanded")).toBe("false");
	});

	it("expand-all / collapse-all work on filtered sections and persist", () => {
		renderSidebar({ pathname: "/workspace/providers" });
		const toggleAll = screen.getByTestId("sidebar-toggle-all-sections");

		fireEvent.click(toggleAll);
		for (const url of [
			"/workspace/reports",
			"/workspace/alerting",
			"/workspace/custom-pricing",
			"/workspace/mcp-registry",
			"/workspace/config",
		]) {
			expect(parentToggle(url).getAttribute("aria-expanded")).toBe("true");
		}
		let stored = JSON.parse(localStorage.getItem("celer-route.sidebar.expanded.v3")!);
		expect([...stored.manualExpanded].sort()).toEqual(["alerting", "custom-pricing", "mcp-gateway", "reports", "system-settings"]);

		fireEvent.click(screen.getByTestId("sidebar-toggle-all-sections"));
		for (const url of [
			"/workspace/reports",
			"/workspace/alerting",
			"/workspace/custom-pricing",
			"/workspace/mcp-registry",
			"/workspace/config",
		]) {
			expect(parentToggle(url).getAttribute("aria-expanded")).toBe("false");
		}
		stored = JSON.parse(localStorage.getItem("celer-route.sidebar.expanded.v3")!);
		expect(stored.manualExpanded).toEqual([]);
		expect([...stored.manualCollapsed].sort()).toEqual(["alerting", "custom-pricing", "mcp-gateway", "reports", "system-settings"]);
	});

	it("keeps expansion state across a language switch", () => {
		const { rerenderSidebar } = renderSidebar({ pathname: "/workspace/reports/cost" });
		fireEvent.click(parentToggle("/workspace/custom-pricing"));
		const before = localStorage.getItem("celer-route.sidebar.expanded.v3");

		mocks.locale = "zh-CN";
		rerenderSidebar();

		expect(parentToggle("/workspace/reports").getAttribute("aria-expanded")).toBe("true");
		expect(parentToggle("/workspace/custom-pricing").getAttribute("aria-expanded")).toBe("true");
		expect(parentToggle("/workspace/alerting").getAttribute("aria-expanded")).toBe("false");
		expect(localStorage.getItem("celer-route.sidebar.expanded.v3")).toBe(before);
		expect(screen.getByTestId("sidebar-section-routing").textContent).toBe("接入与路由");
	});
});

describe("Sidebar single active highlight (N2)", () => {
	const cases: { pathname: string; activeId: string }[] = [
		{ pathname: "/workspace/reports/cost", activeId: "report-cost" },
		{ pathname: "/workspace/alerting/events", activeId: "alerting-events" },
		{ pathname: "/workspace/mcp-registry/library", activeId: "mcp-library" },
		{ pathname: "/workspace/config/api-keys", activeId: "virtual-keys" },
		{ pathname: "/workspace/custom-pricing/overrides", activeId: "pricing-overrides" },
		{ pathname: "/workspace/logs/timeline", activeId: "timeline" },
		{ pathname: "/workspace/governance/teams/team-1/members", activeId: "teams" },
		{ pathname: "/workspace/providers/model-limits", activeId: "model-limits" },
		{ pathname: "/workspace/providers/openai", activeId: "model-providers" },
		{ pathname: "/workspace/config/client-settings", activeId: "client-settings" },
	];

	for (const { pathname, activeId } of cases) {
		it(`highlights exactly one entry (${activeId}) for ${pathname}`, () => {
			renderSidebar({ pathname });
			const active = activeNavElements();
			expect(active).toHaveLength(1);
			expect(active[0].getAttribute("data-nav-id")).toBe(activeId);
		});
	}

	it("marks a parent with an active child as subtle (not full active style)", () => {
		renderSidebar({ pathname: "/workspace/reports/cost" });
		const parentRow = screen.getByTestId("sidebar-item-btn-reports");
		expect(parentRow.getAttribute("data-has-active-child")).toBe("true");
		expect(parentRow.getAttribute("data-nav-active")).toBeNull();
		expect(navLink("/workspace/reports")?.getAttribute("data-nav-active")).toBeNull();
		expect(navLink("/workspace/reports/cost")?.getAttribute("data-nav-active")).toBe("true");
	});

	it("does not highlight the System Settings parent or Providers parent on sibling prefixes", () => {
		renderSidebar({ pathname: "/workspace/config/api-keys" });
		expect(document.querySelector('[data-nav-active="true"]')?.getAttribute("data-nav-id")).toBe("virtual-keys");
		expect(screen.getByTestId("sidebar-item-btn-system").getAttribute("data-has-active-child")).not.toBe("true");

		cleanup();
		renderSidebar({ pathname: "/workspace/providers/model-limits" });
		expect(document.querySelector('[data-nav-active="true"]')?.getAttribute("data-nav-id")).toBe("model-limits");
		expect(navLink("/workspace/providers")?.getAttribute("data-nav-active")).toBeNull();
	});
});

describe("Sidebar collapsed rail flyout (N2)", () => {
	it("renders nested sub-items in flyout, with section heading, and closes after navigating", async () => {
		renderSidebar({ pathname: "/workspace/dashboard", collapsed: true });

		const reportsTrigger = screen.getByTestId("sidebar-flyout-trigger-reports");
		expect(reportsTrigger.getAttribute("aria-label")).toBe("Reports");
		expect(reportsTrigger.getAttribute("title")).toBe("Reports");

		fireEvent.click(reportsTrigger);
		const content = await screen.findByTestId("sidebar-flyout-content-reports");
		expect(content.textContent).toContain("Observability & Alerting");
		expect(screen.getByTestId("sidebar-flyout-section-observability")).toBeTruthy();
		for (const url of [
			"/workspace/reports/cost",
			"/workspace/reports/cache-savings",
			"/workspace/reports/budget-forecast",
			"/workspace/reports/idle-keys",
			"/workspace/reports/reconciliation",
			"/workspace/reports/standard-prices",
			"/workspace/reports/gateway-delta",
		]) {
			expect(content.querySelector(`a[data-nav-url="${url}"]`)).not.toBeNull();
		}

		const costLink = content.querySelector('a[data-nav-url="/workspace/reports/cost"]') as HTMLAnchorElement;
		fireEvent.click(costLink);
		await waitFor(() => expect(screen.queryByTestId("sidebar-flyout-content-reports")).toBeNull());
	});

	it("shows Alerting, MCP Gateway and Custom Pricing sub-items without losing any", async () => {
		renderSidebar({ pathname: "/workspace/dashboard", collapsed: true });

		fireEvent.click(screen.getByTestId("sidebar-flyout-trigger-alerting"));
		let content = await screen.findByTestId("sidebar-flyout-content-alerting");
		expect(content.querySelectorAll('a[data-nav-url], [data-nav-subitem="true"]').length).toBeGreaterThanOrEqual(2);
		expect(content.querySelector('a[data-nav-url="/workspace/alerting/events"]')).not.toBeNull();
		expect(content.querySelector('a[data-nav-url="/workspace/alerting"]')).not.toBeNull();
		fireEvent.keyDown(content, { key: "Escape" });
		await waitFor(() => expect(screen.queryByTestId("sidebar-flyout-content-alerting")).toBeNull());

		fireEvent.click(screen.getByTestId("sidebar-flyout-trigger-mcp-gateway"));
		content = await screen.findByTestId("sidebar-flyout-content-mcp-gateway");
		for (const url of [
			"/workspace/mcp-registry",
			"/workspace/mcp-registry/library",
			"/workspace/mcp-sessions",
			"/workspace/oauth-grants",
			"/workspace/mcp-settings",
		]) {
			expect(content.querySelector(`a[data-nav-url="${url}"]`), `${url} should be clickable in flyout`).not.toBeNull();
		}
		fireEvent.keyDown(content, { key: "Escape" });
		await waitFor(() => expect(screen.queryByTestId("sidebar-flyout-content-mcp-gateway")).toBeNull());

		fireEvent.click(screen.getByTestId("sidebar-flyout-trigger-custom-pricing"));
		content = await screen.findByTestId("sidebar-flyout-content-custom-pricing");
		expect(content.querySelector('a[data-nav-url="/workspace/custom-pricing/overrides"]')).not.toBeNull();
	});

	it("opens on keyboard focus and exposes localized tooltip/aria labels on collapsed icons", () => {
		mocks.locale = "zh-CN";
		renderSidebar({ pathname: "/workspace/dashboard", collapsed: true });

		const reportsTrigger = document.querySelector('[data-nav-id="reports"][aria-haspopup="dialog"]') as HTMLElement;
		expect(reportsTrigger).toBeTruthy();
		expect(reportsTrigger.getAttribute("aria-label")).toBe("报表");
		expect(reportsTrigger.getAttribute("title")).toBe("报表");
		fireEvent.focus(reportsTrigger);
		expect(document.querySelector('[data-flyout-id="reports"][data-testid^="sidebar-flyout-content-"]')).toBeTruthy();

		const dashboardLink = navLink("/workspace/home");
		expect(dashboardLink?.getAttribute("aria-label")).toBe("概览");
		expect(dashboardLink?.getAttribute("title")).toBe("概览");
	});
});

describe("Sidebar footer / personal & help menus (N2)", () => {
	it("keeps utilities with tooltips/aria labels and moves docs/GitHub/version into Help & about", async () => {
		renderSidebar({ pathname: "/workspace/dashboard" });

		expect(screen.getByTestId("admin-notification-bell")).toBeTruthy();
		const themeTrigger = screen.getByTestId("theme-toggle-trigger");
		expect(themeTrigger.getAttribute("aria-label")).toBe("Toggle theme");
		expect(themeTrigger.getAttribute("title")).toBe("Toggle theme");
		const languageTrigger = screen.getByTestId("language-switcher-trigger");
		expect(languageTrigger.getAttribute("aria-label")).toBe("Switch Language");
		expect(languageTrigger.getAttribute("title")).toBe("Switch Language");

		const helpTrigger = screen.getByTestId("sidebar-help-menu-trigger");
		expect(helpTrigger.getAttribute("aria-label")).toBe("Help & about");
		expect(helpTrigger.getAttribute("title")).toBe("Help & about");
		expect(screen.queryByTestId("sidebar-help-documentation")).toBeNull();

		fireEvent.pointerDown(helpTrigger, { button: 0, ctrlKey: false });
		fireEvent.click(helpTrigger);
		const menu = await screen.findByTestId("sidebar-help-menu");
		expect(menu).toBeTruthy();
		expect(screen.getByTestId("sidebar-help-documentation").getAttribute("href")).toBe("https://pin-gou.github.io/celer-route/");
		expect(screen.getByTestId("sidebar-help-github").getAttribute("href")).toBe("https://github.com/pin-gou/celer-route");
		expect(screen.getByTestId("sidebar-about-version").textContent).toContain("1.0.0");
	});

	it("moves Security & sessions into the account menu as the single entry and keeps logout clear", async () => {
		renderSidebar({ pathname: "/workspace/providers" });

		// Not in the main navigation tree anymore.
		expect(document.querySelector('nav [data-nav-id="account-security"]')).toBeNull();

		const accountTrigger = screen.getByTestId("sidebar-account-menu-trigger");
		expect(accountTrigger.getAttribute("aria-label")).toBe("Account");
		expect(accountTrigger.getAttribute("title")).toBe("Account");
		fireEvent.pointerDown(accountTrigger, { button: 0, ctrlKey: false });
		fireEvent.click(accountTrigger);
		await screen.findByTestId("sidebar-account-menu");
		const securityLink = screen.getByTestId("sidebar-account-security-link");
		expect(securityLink.getAttribute("href")).toBe("/workspace/sessions");
		expect(securityLink.getAttribute("data-nav-id")).toBe("account-security");
		expect(screen.getAllByTestId("sidebar-account-security-link")).toHaveLength(1);

		const logoutBtn = screen.getByTestId("sidebar-logout-btn");
		expect(logoutBtn.getAttribute("aria-label")).toBe("Logout");
		expect(logoutBtn.getAttribute("title")).toBe("Logout");
		fireEvent.click(logoutBtn);
		await waitFor(() => expect(mocks.logout).toHaveBeenCalled());
		expect(mocks.navigate).toHaveBeenCalledWith({ to: "/login" });
	});

	it("shows onboarding resume card only when needed, compact and collapsible", () => {
		mocks.cookies = { bifrost_onboarding_hidden_until_nav: "true" };
		mocks.onboarding = {
			steps: [{ id: "s1", complete: false }],
			skippedIds: [],
			checklistReady: true,
			isDismissedForAll: false,
		};
		renderSidebar({ pathname: "/workspace/dashboard" });

		expect(screen.getByTestId("promo-card-stack")).toBeTruthy();
		expect(screen.getByTestId("onboarding-resume-btn")).toBeTruthy();
		fireEvent.click(screen.getByTestId("promo-card-toggle"));
		expect(screen.queryByTestId("onboarding-resume-btn")).toBeNull();
		fireEvent.click(screen.getByTestId("promo-card-toggle"));
		expect(screen.getByTestId("onboarding-resume-btn")).toBeTruthy();
	});

	it("has no promo card markup when there are no notices", () => {
		renderSidebar({ pathname: "/workspace/dashboard" });
		expect(screen.queryByTestId("promo-card-stack")).toBeNull();
	});
});

describe("Sidebar mobile sheet & accessibility (N2)", () => {
	it("renders a full expanded menu on mobile even when the desktop preference is collapsed", async () => {
		renderSidebar({
			pathname: "/workspace/reports/cost",
			collapsed: true,
			isMobile: true,
			withMobileOpener: true,
		});

		expect(screen.getByTestId("test-open-mobile-sheet")).toBeTruthy();
		fireEvent.click(screen.getByTestId("test-open-mobile-sheet"));

		await waitFor(() => expect(screen.getByTestId("sidebar-item-btn-reports")).toBeTruthy());
		expect(screen.queryByTestId("sidebar-flyout-content-reports")).toBeNull();
		// Mobile sheet uses the expanded row (label visible, no icon-rail trigger).
		expect(screen.queryByTestId("sidebar-flyout-trigger-reports")).toBeNull();
		expect(screen.getByTestId("sidebar-item-btn-reports").textContent).toContain("Reports");
		expect(parentToggle("/workspace/reports").getAttribute("aria-expanded")).toBe("true");
	});

	it("forces the active path open on mobile sheet open even after a manual collapse and scrolls it into view", async () => {
		renderSidebar({
			pathname: "/workspace/reports/cost",
			isMobile: true,
			withMobileOpener: true,
			storage: {
				"celer-route.sidebar.expanded.v3": JSON.stringify({
					version: 3,
					expanded: [],
					manualExpanded: [],
					manualCollapsed: ["reports"],
					autoExpanded: [],
				}),
			},
		});

		// Initially collapsed by the user preference.
		expect(screen.queryByTestId("sidebar-item-btn-reports")).toBeNull();
		fireEvent.click(screen.getByTestId("test-open-mobile-sheet"));
		await waitFor(() => expect(screen.getByTestId("sidebar-item-btn-reports")).toBeTruthy());
		expect(parentToggle("/workspace/reports").getAttribute("aria-expanded")).toBe("true");
		await waitFor(() => expect(Element.prototype.scrollIntoView).toHaveBeenCalled());
	});

	it("localizes the mobile sidebar trigger aria-label/title", () => {
		mocks.isMobile = true;
		mocks.locale = "en";
		const { unmount } = render(
			<SidebarProvider>
				<MobileSidebarTrigger />
			</SidebarProvider>,
		);
		expect(screen.getByTestId("mobile-sidebar-trigger").getAttribute("aria-label")).toBe("Open navigation menu");
		expect(screen.getByTestId("mobile-sidebar-trigger").getAttribute("title")).toBe("Open navigation menu");
		unmount();

		mocks.locale = "zh-CN";
		render(
			<SidebarProvider>
				<MobileSidebarTrigger />
			</SidebarProvider>,
		);
		expect(screen.getByTestId("mobile-sidebar-trigger").getAttribute("aria-label")).toBe("打开导航菜单");
		expect(screen.getByTestId("mobile-sidebar-trigger").getAttribute("title")).toBe("打开导航菜单");
	});

	it("uses localized nav landmark/section headings and keeps search clear/command palette labels", () => {
		mocks.locale = "zh-CN";
		renderSidebar({ pathname: "/workspace/reports/cost" });

		expect(screen.getByRole("navigation", { name: "主导航" })).toBeTruthy();
		expect(screen.getByTestId("sidebar-section-routing").tagName).toBe("H2");
		const search = screen.getByTestId("sidebar-search");
		expect(search.getAttribute("aria-label")).toBe("搜索侧边栏导航");
		fireEvent.change(search, { target: { value: "报表" } });
		const clear = screen.getByTestId("sidebar-search-clear");
		expect(clear.getAttribute("aria-label")).toBe("清除搜索");
		fireEvent.click(clear);
		expect((search as HTMLInputElement).value).toBe("");
		expect(screen.getByTestId("sidebar-open-command-palette").getAttribute("aria-label")).toBe("打开命令面板");
	});
});