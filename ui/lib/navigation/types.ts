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
 * Whether `pathname` is the active route for a navigation `url`.
 *
 * Centralised here so the sidebar highlighting, auto-expand and search/flyout
 * logic all agree. Special cases avoid double-highlighting sibling routes that
 * share a prefix (timeline under logs, library under MCP registry, pricing
 * overrides under custom pricing).
 */
export const isNavRouteActive = (url: string, pathname: string): boolean => {
	if (url === "/") return pathname === "/";
	if (url === "/workspace/custom-pricing" || url === "/workspace/adaptive-routing") {
		return pathname === url;
	}
	if (url === "/workspace/mcp-registry") {
		return !pathname.startsWith("/workspace/mcp-registry/library") && pathname.startsWith(url);
	}
	if (url === "/workspace/logs") {
		return !pathname.startsWith("/workspace/logs/timeline") && pathname.startsWith(url);
	}
	if (url === "/workspace/config" && pathname.startsWith("/workspace/config/logging")) {
		return false;
	}
	return url !== "/" && pathname.startsWith(url);
};