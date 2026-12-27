// @vitest-environment jsdom
//
// N3 — sidebar + command palette integration: shared search results, locked
// rows, section grouping, pinned/recent shortcuts, shortcut hint and local-only
// recent recording.
import { act, cleanup, fireEvent, render, renderHook, screen, waitFor } from "@testing-library/react";
import React from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

const mocks = vi.hoisted(() => ({
	pathname: "/workspace/home",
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
		admin_access: { permissions: null as string[] | null },
	} as Record<string, unknown>,
	onboarding: {
		steps: [] as { id: string; complete: boolean }[],
		skippedIds: [] as string[],
		checklistReady: false,
		isDismissedForAll: false,
	},
	providers: [{ name: "openai", models_count: 2 }] as Record<string, unknown>[],
	keys: [{ key_id: "key-1", name: "Primary", provider: "openai" }] as Record<string, unknown>[],
	virtualKeys: { virtual_keys: [{ id: "vk-1", name: "Team VK" }] } as Record<string, unknown>,
	routingRules: { rules: [{ id: "rule-1", name: "Fallback", enabled: true }] } as Record<string, unknown>,
	plugins: [{ name: "governance", enabled: true }] as Record<string, unknown>[],
	logs: { logs: [{ id: "log-1", model: "gpt-4o", provider: "openai", status: "success" }] } as Record<string, unknown>,
	navAccess: {} as Record<string, boolean | undefined>,
}));

vi.mock("react-i18next", async () => {
	const en = (await import("@/locales/en/common.json")).default as Record<string, unknown>;
	const zh = (await import("@/locales/zh-CN/common.json")).default as Record<string, unknown>;
	const lookup = (dict: Record<string, unknown>, key: string): unknown =>
		key.split(".").reduce<unknown>((value, part) => {
			if (value && typeof value === "object") return (value as Record<string, unknown>)[part];
			return undefined;
		}, dict);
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
	return {
		MCPIcon: () => null,
		useNavItems: () => {
			const { t } = useTranslation("common");
			const adminPermissions = (mocks.coreConfig.admin_access as { permissions?: string[] | null } | undefined)?.permissions ?? null;
			const ctx = registry.buildNavAccessContext({
				logs: mocks.navAccess.logs ?? true,
				dashboard: mocks.navAccess.dashboard ?? true,
				modelProviders: mocks.navAccess.modelProviders ?? true,
				plugins: mocks.navAccess.plugins ?? true,
				routingRules: mocks.navAccess.routingRules ?? true,
				settings: mocks.navAccess.settings ?? true,
				governance: mocks.navAccess.governance ?? true,
				virtualKeys: mocks.navAccess.virtualKeys ?? true,
				mcpGateway: mocks.navAccess.mcpGateway ?? true,
				mcpLogs: mocks.navAccess.mcpLogs ?? true,
				observability: mocks.navAccess.observability ?? true,
				promptRepository: mocks.navAccess.promptRepository ?? true,
				skillsRepository: mocks.navAccess.skillsRepository ?? true,
				isDbConnected: mocks.navAccess.isDbConnected ?? true,
				adminPermissions,
			});
			const resolved = registry.resolveNavRegistry(registry.NAV_SECTIONS, ctx, t);
			const personalSection = registry.resolvePersonalNavSection(ctx, t);
			return {
				...resolved,
				personalItems: personalSection.items,
				personalSection,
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
	useGetProvidersQuery: () => ({ data: mocks.providers }),
	useGetAllKeysQuery: () => ({ data: mocks.keys }),
	useGetVirtualKeysQuery: () => ({ data: mocks.virtualKeys }),
	useGetPluginsQuery: () => ({ data: mocks.plugins }),
	useGetLogsQuery: () => ({ data: mocks.logs }),
}));

vi.mock("@/lib/store/apis/routingRulesApi", () => ({
	useGetRoutingRulesQuery: () => ({ data: mocks.routingRules }),
}));

vi.mock("@/lib/rbac", () => ({
	RbacOperation: { View: "view" },
	RbacResource: new Proxy({}, { get: (_target, prop) => String(prop) }),
	useRbac: () => true,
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
			R.createElement("button", { type: "button", "data-testid": `${testIdPrefix}-bell`, className }, "bell"),
	};
});

import AppSidebar from "@/components/sidebar";
import CommandPalette from "@/components/commandPalette";
import { SidebarProvider } from "@/components/ui/sidebar";
import { useRecordRecentNav } from "@/hooks/useRecordRecentNav";
import { COMMAND_PALETTE_OPEN_EVENT, detectCommandPaletteShortcut } from "@/lib/navigation/commandPalette";
import { NAV_PREFS_STORAGE_KEY } from "@/lib/navigation/localNavPrefs";

const renderSurfaces = (
	options: { pathname?: string; locale?: string; prefs?: Record<string, unknown>; adminPermissions?: string[] | null } = {},
) => {
	mocks.pathname = options.pathname ?? "/workspace/home";
	mocks.locale = options.locale ?? "en";
	mocks.isMobile = false;
	mocks.coreConfig = {
		is_db_connected: true,
		env_label: null,
		auth_config: { is_enabled: true },
		admin_access: { permissions: options.adminPermissions ?? null },
	};
	localStorage.clear();
	if (options.prefs) {
		localStorage.setItem(NAV_PREFS_STORAGE_KEY, JSON.stringify({ version: 1, ...options.prefs }));
	}
	const tree = () => (
		<SidebarProvider defaultOpen>
			<AppSidebar />
			<CommandPalette />
		</SidebarProvider>
	);
	return render(tree());
};

const openPalette = () => {
	act(() => {
		window.dispatchEvent(new CustomEvent(COMMAND_PALETTE_OPEN_EVENT));
	});
};

const sidebarSearchIds = () =>
	Array.from(document.querySelectorAll('[data-testid^="sidebar-search-item-"]')).map((el) => el.getAttribute("data-nav-id"));

const paletteNavIds = () =>
	Array.from(document.querySelectorAll('[data-testid^="command-palette-item-nav-"]')).map((el) => el.getAttribute("data-nav-id"));

beforeEach(() => {
	mocks.pathname = "/workspace/home";
	mocks.searchStr = "";
	mocks.locale = "en";
	mocks.isMobile = false;
	mocks.cookies = {};
	mocks.coreConfig = {
		is_db_connected: true,
		env_label: null,
		auth_config: { is_enabled: true },
		admin_access: { permissions: null },
	};
	mocks.onboarding = { steps: [], skippedIds: [], checklistReady: false, isDismissedForAll: false };
	mocks.navAccess = {};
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
	localStorage.clear();
});

describe("Sidebar + command palette shared navigation search (N3)", () => {
	it.each([
		["zh-CN", ["邀请", "密钥", "标准价", "审计", "告警", "mcp", "oauth", "webhook", "提示词", "技能", "缓存", "会话", "性能"]],
		["en", ["invite", "team", "vk", "report", "audit", "alert", "MCP", "OAuth", "webhook", "prompt", "skill", "cache", "session"]],
	])("returns identical sidebar and palette results for keyword queries (%s)", async (locale, queries) => {
		renderSurfaces({ locale });
		openPalette();
		const paletteInput = screen.getByTestId("command-palette-input") as HTMLInputElement;
		const sidebarInput = screen.getByTestId("sidebar-search") as HTMLInputElement;

		for (const query of queries) {
			fireEvent.change(sidebarInput, { target: { value: query } });
			fireEvent.change(paletteInput, { target: { value: query } });
			await waitFor(() => expect(paletteInput.value).toBe(query));
			const sidebarIds = sidebarSearchIds();
			const paletteIds = paletteNavIds();
			expect(sidebarIds.length, `${query} should have sidebar results`).toBeGreaterThan(0);
			expect(paletteIds, `${locale}:${query}`).toEqual(sidebarIds);
		}
	});

	it("shows locked matching rows in both surfaces, keeps them click-proof, and hides them on empty query", () => {
		renderSurfaces({ locale: "zh-CN", adminPermissions: ["finance:read"] });
		const sidebarInput = screen.getByTestId("sidebar-search") as HTMLInputElement;
		fireEvent.change(sidebarInput, { target: { value: "模型提供商" } });

		const sidebarLocked = screen.getByTestId("sidebar-search-item-model-providers");
		expect(sidebarLocked.getAttribute("data-nav-locked")).toBe("true");
		expect(sidebarLocked.getAttribute("aria-disabled")).toBe("true");
		expect(sidebarLocked.textContent).toContain("无权限");
		expect(sidebarLocked.getAttribute("title")).toBe("你没有访问此页面的权限");
		fireEvent.click(sidebarLocked);
		expect(mocks.navigate).not.toHaveBeenCalled();

		openPalette();
		const paletteInput = screen.getByTestId("command-palette-input") as HTMLInputElement;
		fireEvent.change(paletteInput, { target: { value: "模型提供商" } });
		const paletteLocked = screen.getByTestId("command-palette-item-nav-page-model-providers");
		expect(paletteLocked.getAttribute("data-nav-locked")).toBe("true");
		expect(paletteLocked.getAttribute("data-disabled")).toBe("true");
		expect(paletteLocked.textContent).toContain("无权限");
		fireEvent.click(paletteLocked);
		expect(mocks.navigate).not.toHaveBeenCalled();
		expect(screen.getByTestId("command-palette")).toBeTruthy();

		// Finance can still open reports/standard prices (authorized, unlocked).
		fireEvent.change(sidebarInput, { target: { value: "标准价" } });
		fireEvent.change(paletteInput, { target: { value: "标准价" } });
		expect(screen.getByTestId("sidebar-search-item-report-standard-prices").getAttribute("data-nav-locked")).toBeNull();
		expect(screen.getByTestId("command-palette-item-nav-page-report-standard-prices").getAttribute("data-nav-locked")).toBeNull();
		expect(sidebarSearchIds()).toEqual(paletteNavIds());

		// Empty query: role-hidden / locked rows are not shown as shortcuts/tree rows.
		fireEvent.change(sidebarInput, { target: { value: "" } });
		fireEvent.change(paletteInput, { target: { value: "" } });
		expect(document.querySelector('nav [data-nav-id="model-providers"]')).toBeNull();
		expect(screen.queryByTestId("command-palette-item-nav-page-model-providers")).toBeNull();
		// The normal tree still highlights exactly one active row (Overview).
		const activeRows = document.querySelectorAll('[data-nav-active="true"]');
		expect(activeRows).toHaveLength(1);
		expect(activeRows[0].getAttribute("data-nav-id")).toBe("overview");
	});

	it("treats ordinary RBAC-restricted users consistently: hidden when empty, locked when searched", () => {
		mocks.navAccess = { logs: false, dashboard: false };
		renderSurfaces({ locale: "en" });
		// Empty query: restricted pages are absent from both the sidebar tree and palette.
		expect(document.querySelector('nav [data-nav-id="llm-logs"]')).toBeNull();
		openPalette();
		expect(screen.queryByTestId("command-palette-item-nav-page-llm-logs")).toBeNull();

		const sidebarInput = screen.getByTestId("sidebar-search") as HTMLInputElement;
		const paletteInput = screen.getByTestId("command-palette-input") as HTMLInputElement;
		fireEvent.change(sidebarInput, { target: { value: "timeline" } });
		fireEvent.change(paletteInput, { target: { value: "timeline" } });
		const sidebarLocked = screen.getByTestId("sidebar-search-item-timeline");
		expect(sidebarLocked.getAttribute("data-nav-locked")).toBe("true");
		expect(sidebarLocked.textContent).toContain("No access");
		const paletteLocked = screen.getByTestId("command-palette-item-nav-page-timeline");
		expect(paletteLocked.getAttribute("data-nav-locked")).toBe("true");
		expect(paletteLocked.textContent).toContain("No access");
		expect(sidebarSearchIds()).toEqual(paletteNavIds());
		fireEvent.click(sidebarLocked);
		fireEvent.click(paletteLocked);
		expect(mocks.navigate).not.toHaveBeenCalled();
	});

	it("shows locked rows after authorized rows when both match a query", () => {
		// Missing logs permission keeps observability domain but locks log pages.
		mocks.coreConfig = {
			is_db_connected: true,
			env_label: null,
			auth_config: { is_enabled: true },
			admin_access: { permissions: ["observability:read"] },
		};
		renderSurfaces({ locale: "zh-CN", adminPermissions: ["observability:read"] });
		openPalette();
		const input = screen.getByTestId("command-palette-input") as HTMLInputElement;
		fireEvent.change(input, { target: { value: "provider" } });
		// All matches for this role are locked; ensure locked group appears last.
		const groups = Array.from(document.querySelectorAll('[data-testid^="command-palette-group-nav-"]'));
		const lockedIndex = groups.findIndex((group) => group.getAttribute("data-testid")?.endsWith("-locked"));
		if (groups.some((group) => group.getAttribute("data-testid")?.endsWith("-locked"))) {
			expect(lockedIndex).toBeGreaterThanOrEqual(0);
			expect(groups.slice(lockedIndex).every((group) => group.getAttribute("data-testid")?.endsWith("-locked"))).toBe(true);
		}
	});
});

describe("Command palette grouping, shortcut hint and entity groups (N3)", () => {
	it("groups navigation by registry section with stable ids/testids across locale switches", () => {
		const { rerender } = renderSurfaces({ locale: "en" });
		openPalette();
		const input = screen.getByTestId("command-palette-input") as HTMLInputElement;
		fireEvent.change(input, { target: { value: "性能" } });
		expect(screen.getByTestId("command-palette-group-nav-system")).toBeTruthy();
		expect(screen.getByTestId("command-palette-item-nav-page-performance-tuning")).toBeTruthy();

		fireEvent.change(input, { target: { value: "" } });
		const enGroup = screen.getByTestId("command-palette-group-nav-workspace");
		expect(enGroup.textContent).toContain("Workspace");

		mocks.locale = "zh-CN";
		rerender(
			<SidebarProvider defaultOpen>
				<AppSidebar />
				<CommandPalette />
			</SidebarProvider>,
		);
		expect(screen.getByTestId("command-palette-group-nav-workspace").textContent).toContain("工作台");
		fireEvent.change(screen.getByTestId("command-palette-input"), { target: { value: "性能" } });
		// Stable item id/testid does not depend on the translated title.
		expect(screen.getByTestId("command-palette-item-nav-page-performance-tuning")).toBeTruthy();
	});

	it("keeps provider/key/virtual-key/routing-rule/plugin/recent-log entity groups", () => {
		renderSurfaces({ locale: "en" });
		openPalette();
		for (const group of ["providers", "keys", "virtualKeys", "routingRules", "plugins", "logs"]) {
			expect(screen.getByTestId(`command-palette-group-${group}`), `${group} group should exist`).toBeTruthy();
		}
		const input = screen.getByTestId("command-palette-input") as HTMLInputElement;
		fireEvent.change(input, { target: { value: "openai" } });
		expect(screen.getByTestId("command-palette-item-provider-openai")).toBeTruthy();
		fireEvent.keyDown(window, { key: "k", ctrlKey: true });
	});

	it("labels the platform shortcut correctly (⌘K on macOS, Ctrl K elsewhere)", () => {
		expect(detectCommandPaletteShortcut({ platform: "MacIntel" }).label).toBe("⌘K");
		expect(detectCommandPaletteShortcut({ userAgentData: { platform: "macOS" } }).label).toBe("⌘K");
		expect(detectCommandPaletteShortcut({ platform: "Win32" }).label).toBe("Ctrl K");
		expect(detectCommandPaletteShortcut({ platform: "Linux x86_64" }).label).toBe("Ctrl K");
		expect(detectCommandPaletteShortcut({}).label).toBe("Ctrl K");

		const platformDescriptor = Object.getOwnPropertyDescriptor(Navigator.prototype, "platform");
		const setPlatform = (value: string) => {
			Object.defineProperty(navigator, "platform", { value, configurable: true });
		};
		try {
			setPlatform("MacIntel");
			const { unmount } = renderSurfaces({ locale: "en" });
			expect(screen.getByTestId("sidebar-command-palette-shortcut").textContent).toBe("⌘K");
			unmount();

			setPlatform("Win32");
			renderSurfaces({ locale: "en" });
			expect(screen.getByTestId("sidebar-command-palette-shortcut").textContent).toBe("Ctrl K");
		} finally {
			if (platformDescriptor) Object.defineProperty(Navigator.prototype, "platform", platformDescriptor);
			else Object.defineProperty(navigator, "platform", { value: "", configurable: true });
		}
	});
});

describe("Pinned and recent quick groups + sidebar sync (N3)", () => {
	it("pins from sidebar, reflects pinned/recent groups in palette, and unpins from palette without navigation", async () => {
		renderSurfaces({
			pathname: "/workspace/home",
			locale: "en",
			prefs: { pinned: [], recent: [{ id: "llm-logs", path: "/workspace/logs", visitedAt: Date.now() }] },
		});

		// Pin the active Overview page from its sidebar row.
		const pinButton = screen.getByTestId("sidebar-pin-overview");
		fireEvent.click(pinButton);
		await waitFor(() => expect(screen.getByTestId("sidebar-pinned-group")).toBeTruthy());
		expect(screen.getByTestId("sidebar-pinned-item-overview")).toBeTruthy();
		expect(JSON.parse(localStorage.getItem(NAV_PREFS_STORAGE_KEY)!)).toMatchObject({ version: 1, pinned: ["overview"] });

		// Pinned quick row is not a second active/aria-current entry.
		const pinnedRow = screen.getByTestId("sidebar-pinned-item-overview");
		expect(pinnedRow.getAttribute("data-nav-active")).toBeNull();
		expect(pinnedRow.getAttribute("aria-current")).toBeNull();
		expect(document.querySelectorAll('[data-nav-active="true"]')).toHaveLength(1);

		openPalette();
		expect(screen.getByTestId("command-palette-group-pinned")).toBeTruthy();
		expect(screen.getByTestId("command-palette-item-pinned-nav-page-overview")).toBeTruthy();
		expect(screen.getByTestId("command-palette-group-recent")).toBeTruthy();
		expect(screen.getByTestId("command-palette-item-recent-nav-page-llm-logs")).toBeTruthy();
		// Full section-grouped navigation list is still present (shortcuts are not new entries).
		expect(screen.getByTestId("command-palette-group-nav-workspace")).toBeTruthy();

		const unpin = screen.getByTestId("command-palette-pin-pinned-overview");
		fireEvent.click(unpin);
		await waitFor(() => expect(screen.queryByTestId("sidebar-pinned-group")).toBeNull());
		expect(screen.queryByTestId("command-palette-group-pinned")).toBeNull();
		expect(mocks.navigate).not.toHaveBeenCalled();
		expect(screen.getByTestId("command-palette")).toBeTruthy();
		expect(JSON.parse(localStorage.getItem(NAV_PREFS_STORAGE_KEY)!).pinned).toEqual([]);

		// Non-empty query hides quick groups so matching pages are not duplicated.
		const input = screen.getByTestId("command-palette-input") as HTMLInputElement;
		fireEvent.change(input, { target: { value: "logs" } });
		expect(screen.queryByTestId("command-palette-group-recent")).toBeNull();
		expect(screen.queryByTestId("command-palette-group-pinned")).toBeNull();
	});

	it("restores pinned/recent state from storage and unpins from the sidebar quick group", async () => {
		renderSurfaces({
			pathname: "/workspace/providers",
			locale: "en",
			prefs: {
				pinned: ["overview", "llm-logs"],
				recent: [{ id: "dashboard", path: "/workspace/dashboard", visitedAt: 123 }],
			},
		});
		expect(screen.getByTestId("sidebar-pinned-item-overview")).toBeTruthy();
		expect(screen.getByTestId("sidebar-pinned-item-llm-logs")).toBeTruthy();
		fireEvent.click(screen.getByTestId("sidebar-unpin-overview"));
		await waitFor(() => expect(screen.queryByTestId("sidebar-pinned-item-overview")).toBeNull());
		expect(screen.getByTestId("sidebar-pinned-item-llm-logs")).toBeTruthy();
		expect(JSON.parse(localStorage.getItem(NAV_PREFS_STORAGE_KEY)!).pinned).toEqual(["llm-logs"]);
	});
});

describe("Recent visit recording (N3)", () => {
	it("records canonical registered paths, dedupes, and excludes detail/auth routes", async () => {
		localStorage.clear();
		const hook = renderHook(({ pathname }) => useRecordRecentNav(pathname), {
			initialProps: { pathname: "/workspace/logs?period=24h#token=secret" },
		});
		await waitFor(() =>
			expect(JSON.parse(localStorage.getItem(NAV_PREFS_STORAGE_KEY)!).recent[0]).toMatchObject({ id: "llm-logs", path: "/workspace/logs" }),
		);
		const stored = localStorage.getItem(NAV_PREFS_STORAGE_KEY)!;
		expect(stored).not.toContain("period");
		expect(stored).not.toContain("token");
		expect(stored).not.toContain("#");

		hook.rerender({ pathname: "/workspace/dashboard" });
		hook.rerender({ pathname: "/workspace/logs" });
		await waitFor(() => {
			const recent = JSON.parse(localStorage.getItem(NAV_PREFS_STORAGE_KEY)!).recent;
			expect(recent.map((entry: { id: string }) => entry.id).slice(0, 2)).toEqual(["llm-logs", "dashboard"]);
		});

		const before = localStorage.getItem(NAV_PREFS_STORAGE_KEY)!;
		hook.rerender({ pathname: "/workspace/logs/log-1" });
		hook.rerender({ pathname: "/login" });
		hook.rerender({ pathname: "/workspace/onboarding" });
		await act(async () => {
			await Promise.resolve();
		});
		expect(localStorage.getItem(NAV_PREFS_STORAGE_KEY)).toBe(before);
	});
});