import type { ComponentType } from "react";

/**
 * Dynamic inputs the navigation registry resolves access against.
 *
 * Built once in `useNavItems` from RBAC hooks + `coreConfig`
 * (`is_db_connected` and `admin_access.permissions`), then passed to the pure
 * resolver in `lib/navigation/registry.ts`. Keeping this as a plain object lets
 * the registry stay declarative and testable without React hooks.
 */
export interface NavAccessContext {
	// RBAC resources (via `useRbac(..., View)`).
	logs: boolean;
	dashboard: boolean;
	modelProviders: boolean;
	plugins: boolean;
	routingRules: boolean;
	settings: boolean;
	governance: boolean;
	virtualKeys: boolean;
	mcpGateway: boolean;
	mcpLogs: boolean;
	observability: boolean;
	promptRepository: boolean;
	skillsRepository: boolean;

	// Admin role domains (via `coreConfig.admin_access.permissions`).
	canInfrastructure: boolean;
	canGovernance: boolean;
	canUsers: boolean;
	canFinance: boolean;
	canObservability: boolean;
	canAlerting: boolean;
	canSecurity: boolean;
	canAudit: boolean;
	canAdminUsers: boolean;

	// Runtime capability.
	isDbConnected: boolean;
}

export type NavAccessPredicate = (ctx: NavAccessContext) => boolean;

/**
 * Raw definition of one page in the navigation tree.
 *
 * `id` is stable across locales and should not be derived from the translated
 * title. `titleKey` / `descriptionKey` are i18n keys in the `common`
 * namespace, so the sidebar, command palette and search all translate the same
 * source strings (and N3 search can index keys/descriptions consistently).
 */
export interface NavItemDef {
	id: string;
	url: string;
	titleKey: string;
	descriptionKey: string;
	icon: ComponentType<{ className?: string }>;
	/** Extra search terms (Chinese + English keywords) that don't appear in the title. */
	aliases?: string[];
	subItems?: NavItemDef[];
	/** Settings band index. See SETTINGS_GROUP_KEYS. */
	group?: number;
	/** Planned-but-not-shipped surface; excluded from navigation. */
	hidden?: boolean;
	isExternal?: boolean;
	queryParam?: string;
	/** Whether the current principal may open this page. Omitted = allowed. */
	access?: NavAccessPredicate;
	/** Role-based hiding (experience only; backend RBAC remains authoritative). */
	roleHidden?: NavAccessPredicate;
}

export interface NavSectionDef {
	/** Stable section id (locale/title independent). */
	id: string;
	titleKey: string;
	/** Extra bilingual search terms for the section heading (not shown as labels). */
	aliases?: string[];
	items: NavItemDef[];
}

/**
 * A single resolved entry in the navigation tree (titles/descriptions already
 * translated, access predicates already evaluated).
 *
 * Shared between the sidebar and the global command palette so both surfaces
 * describe the same information architecture (and cannot drift apart).
 */
export interface SidebarItem {
	/** Stable, locale-independent identifier from the registry. */
	id: string;
	titleKey: string;
	descriptionKey: string;
	title: string;
	url: string;
	icon: ComponentType<{ className?: string }>;
	description: string;
	aliases?: string[];
	isAllowed?: boolean;
	hasAccess?: boolean;
	subItems?: SidebarItem[];
	tag?: string;
	new?: boolean;
	isExternal?: boolean;
	queryParam?: string; // Optional: for tab-based subitems (e.g., "client-settings")
	group?: number; // Optional: sub-items sharing a group render under one heading
	/** Planned-but-not-shipped surface. Excluded from navigation entirely. */
	hidden?: boolean;
	/** Hidden only because the current admin role lacks read access to this
	 *  surface (backend RBAC still enforces). Filtered from navigation entirely. */
	roleHidden?: boolean;
	/** Id of the top-level section this item belongs to. */
	sectionId: string;
}

/** A resolved top-level navigation section (its heading is not clickable). */
export interface SidebarSection {
	id: string;
	titleKey: string;
	title: string;
	aliases?: string[];
	items: SidebarItem[];
}

// Sub-item grouping: Settings carries far more entries than any other section,
// so it is split into labelled bands instead of one undifferentiated list.
export const SETTINGS_GROUP_KEYS = ["access", "model", "runtime", "client"] as const;
export type SettingsGroupKey = (typeof SETTINGS_GROUP_KEYS)[number];

export const groupKeyOf = (group: number | undefined): SettingsGroupKey | null => {
	if (group === undefined) return null;
	return SETTINGS_GROUP_KEYS[group] ?? null;
};

/**
 * The href a sidebar item points at. Some sub-items are tab-addressed
 * (`?tab=…`) rather than owning a route of their own.
 */
export const getSidebarItemHref = (item: Pick<SidebarItem, "url" | "queryParam">) => {
	return item.queryParam ? `${item.url}?tab=${item.queryParam}` : item.url;
};

/**
 * Redirect-only workspace paths that should highlight their canonical nav
 * entry while the router is resolving (or if a redirect is temporarily
 * bypassed). Keeping this list beside the active matcher means the sidebar,
 * command palette and tests agree on alias behavior.
 */
export const NAV_PATH_ALIASES: Record<string, string> = {
	"/workspace": "/workspace/home",
	"/workspace/config": "/workspace/config/client-settings",
	"/workspace/config/large-payload": "/workspace/config/client-settings",
	"/workspace/config/pricing-config": "/workspace/custom-pricing",
	"/workspace/config/mcp-gateway": "/workspace/mcp-settings",
	"/workspace/governance": "/workspace/config/api-keys",
	"/workspace/governance/virtual-keys": "/workspace/config/api-keys",
	"/workspace/virtual-keys": "/workspace/config/api-keys",
	"/workspace/logs/mcp-logs": "/workspace/mcp-logs",
	"/workspace/logs/connectors": "/workspace/observability",
	"/workspace/providers/model-limits": "/workspace/model-limits",
	"/workspace/providers/routing-rules": "/workspace/routing-rules",
	"/workspace/prompt-repo/prompts": "/workspace/prompt-repo",
};

const SETTINGS_SUBPATHS = [
	"/workspace/config/security",
	"/workspace/config/notifications",
	"/workspace/config/logging",
	"/workspace/config/performance-tuning",
	"/workspace/config/caching",
	"/workspace/config/observability",
	"/workspace/config/feature-flags",
	"/workspace/config/client-settings",
	"/workspace/config/compatibility",
];

const normalizePathname = (pathname: string): string => {
	if (pathname.length > 1 && pathname.endsWith("/")) return pathname.replace(/\/+$/, "");
	return pathname || "/";
};

/** Resolve a known redirect alias to the canonical nav route. */
export const canonicalNavPathname = (pathname: string): string => {
	const normalized = normalizePathname(pathname);
	return NAV_PATH_ALIASES[normalized] ?? normalized;
};

const matchesPathPrefix = (url: string, pathname: string): boolean => {
	if (pathname === url) return true;
	return pathname.startsWith(url.endsWith("/") ? url : `${url}/`);
};

const isSystemConfigPath = (pathname: string): boolean => {
	if (pathname === "/workspace/config") return true;
	return SETTINGS_SUBPATHS.some((subPath) => matchesPathPrefix(subPath, pathname));
};

/**
 * Whether `pathname` is the active route for a navigation `url`.
 *
 * Centralised here so the sidebar highlighting, auto-expand and search/flyout
 * logic all agree. Rules:
 * - compare whole path segments (so `/workspace/log` never matches `/workspace/logs`);
 * - resolve known redirect aliases first (`/workspace/providers/model-limits`
 *   belongs to Model Limits, not Model Providers);
 * - exclude sibling routes that share a prefix (reports children, alerting
 *   events, MCP library, logs timeline, `config/api-keys` under System Settings,
 *   pricing overrides under Custom Pricing).
 */
export const isNavRouteActive = (url: string, pathname: string): boolean => {
	const path = canonicalNavPathname(pathname);
	const normalizedUrl = normalizePathname(url);
	if (normalizedUrl === "/") return path === "/";

	if (normalizedUrl === "/workspace/custom-pricing" || normalizedUrl === "/workspace/adaptive-routing") {
		return path === normalizedUrl;
	}
	if (normalizedUrl === "/workspace/reports") {
		// Reports' own landing page only; the 7 report pages are children.
		return path === normalizedUrl;
	}
	if (normalizedUrl === "/workspace/alerting") {
		// Parent landing and Alert rules share this URL; Event center lives under
		// `/workspace/alerting/events` and must not highlight Alert rules too.
		return matchesPathPrefix(normalizedUrl, path) && !matchesPathPrefix("/workspace/alerting/events", path);
	}
	if (normalizedUrl === "/workspace/mcp-registry") {
		return matchesPathPrefix(normalizedUrl, path) && !matchesPathPrefix("/workspace/mcp-registry/library", path);
	}
	if (normalizedUrl === "/workspace/logs") {
		return (
			matchesPathPrefix(normalizedUrl, path) &&
			!matchesPathPrefix("/workspace/logs/timeline", path) &&
			!matchesPathPrefix("/workspace/logs/mcp-logs", path) &&
			!matchesPathPrefix("/workspace/logs/connectors", path)
		);
	}
	if (normalizedUrl === "/workspace/providers") {
		// Redirect aliases are canonicalized above; this guard also covers
		// sub-paths with the same prefix if they are ever visited directly.
		return (
			matchesPathPrefix(normalizedUrl, path) &&
			!matchesPathPrefix("/workspace/providers/model-limits", path) &&
			!matchesPathPrefix("/workspace/providers/routing-rules", path)
		);
	}
	if (normalizedUrl === "/workspace/config") {
		return isSystemConfigPath(path);
	}
	return matchesPathPrefix(normalizedUrl, path);
};

interface ActiveNavCandidate {
	id: string;
	url: string;
	depth: number;
}

/**
 * Resolve the single most-specific active navigation entry for `pathname`.
 *
 * Parents never shadow an active child (Alerting → Alert rules, Reports →
 * Cost allocation, System Settings → Client Settings, etc.). If two leaf
 * entries still match by prefix, the longest URL wins, then the deepest item;
 * callers can rely on the returned set having at most one id so a route never
 * highlights two rows.
 */
export const resolveActiveNavItemIds = (items: SidebarItem[], pathname: string): Set<string> => {
	const candidates: ActiveNavCandidate[] = [];

	const collect = (list: SidebarItem[], depth: number): ActiveNavCandidate[] => {
		const found: ActiveNavCandidate[] = [];
		for (const item of list) {
			const childCandidates = item.subItems?.length ? collect(item.subItems, depth + 1) : [];
			if (childCandidates.length > 0) {
				found.push(...childCandidates);
				continue;
			}
			if (isNavRouteActive(item.url, pathname)) {
				found.push({ id: item.id, url: item.url, depth });
			}
		}
		return found;
	};

	candidates.push(...collect(items, 0));
	if (candidates.length === 0) return new Set();

	candidates.sort((a, b) => {
		if (b.url.length !== a.url.length) return b.url.length - a.url.length;
		return b.depth - a.depth;
	});
	return new Set([candidates[0].id]);
};

/** Whether any nested entry under `item` is the resolved active id. */
export const hasActiveNavDescendant = (item: SidebarItem, activeIds: Set<string>): boolean => {
	return !!item.subItems?.some((sub) => activeIds.has(sub.id) || hasActiveNavDescendant(sub, activeIds));
};