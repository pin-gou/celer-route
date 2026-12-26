import type { ComponentType } from "react";

/**
 * A single entry in the sidebar navigation tree.
 *
 * Shared between the sidebar and the global command palette so both surfaces
 * describe the same information architecture (and cannot drift apart).
 */
export interface SidebarItem {
	title: string;
	url: string;
	icon: ComponentType<{ className?: string }>;
	description: string;
	isAllowed?: boolean;
	hasAccess?: boolean;
	subItems?: SidebarItem[];
	tag?: string;
	new?: boolean;
	isExternal?: boolean;
	queryParam?: string; // Optional: for tab-based subitems (e.g., "client-settings")
	group?: number; // Optional: sub-items sharing a group render under one heading
	/** Planned-but-not-shipped surface. Excluded from navigation entirely, in
	 *  every build, so it never competes for a user's attention. */
	hidden?: boolean;
	/** Hidden only because the current admin role lacks read access to this
	 *  surface (backend RBAC still enforces). Filtered from navigation entirely. */
	roleHidden?: boolean;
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