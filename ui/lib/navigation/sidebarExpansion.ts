import { sidebarItemMatches } from "./search";
import { isNavRouteActive, type SidebarItem } from "./types";

/**
 * Persisted sidebar expansion state.
 *
 * Keys are stable registry item ids (never translated titles or URLs), so a
 * language switch or URL alias rename cannot collapse/reorder the tree.
 */
export const SIDEBAR_EXPANDED_STORAGE_KEY = "celer-route.sidebar.expanded.v3";

/**
 * Previous storage keys kept for best-effort migration. v2 stored an array of
 * top-level item URLs; v1 used the same shape under the unversioned key.
 */
export const LEGACY_SIDEBAR_EXPANDED_STORAGE_KEYS = ["bifrost.sidebar.expanded.v2", "bifrost.sidebar.expanded"] as const;

export interface SidebarExpansionState {
	/** Every parent id currently rendered expanded. */
	expanded: Set<string>;
	/** Ids the user explicitly expanded (toggle or Expand all). */
	manualExpanded: Set<string>;
	/** Ids the user explicitly collapsed (toggle or Collapse all). */
	manualCollapsed: Set<string>;
	/** Ids opened automatically for the active route or search, not by the user. */
	autoExpanded: Set<string>;
}

export interface SidebarStorageLike {
	getItem(key: string): string | null;
}

interface StoredExpansionV3 {
	version: 3;
	expanded?: unknown;
	manualExpanded?: unknown;
	manualCollapsed?: unknown;
	autoExpanded?: unknown;
}

const emptyState = (): SidebarExpansionState => ({
	expanded: new Set(),
	manualExpanded: new Set(),
	manualCollapsed: new Set(),
	autoExpanded: new Set(),
});

const stringArray = (value: unknown): string[] =>
	Array.isArray(value) ? value.filter((entry): entry is string => typeof entry === "string") : [];

/** Top-level items that own a collapsible sub-tree (the only expansion keys). */
export const expandableParentIds = (items: SidebarItem[]): string[] => {
	return items.filter((item) => item.subItems && item.subItems.length > 0).map((item) => item.id);
};

/**
 * Top-level parent ids whose own route or any nested sub-item matches the
 * current pathname. Used for auto-expansion and mobile sheet focus.
 */
export const activeParentIds = (items: SidebarItem[], pathname: string): Set<string> => {
	const active = new Set<string>();
	for (const item of items) {
		if (!item.subItems?.length) continue;
		const matchesSelf = isNavRouteActive(item.url, pathname);
		const matchesChild = item.subItems.some((sub) => isNavRouteActive(sub.url, pathname));
		if (matchesSelf || matchesChild) active.add(item.id);
	}
	return active;
};

/** Parent ids to auto-expand because a search query matches a child. */
export const searchMatchingParentIds = (items: SidebarItem[], query: string): Set<string> => {
	const active = new Set<string>();
	if (!query) return active;
	for (const item of items) {
		if (!item.subItems?.length) continue;
		// Matches the existing behavior: a parent matching the query is shown
		// as a result itself; only child-only matches force the tree open.
		if (sidebarItemMatches(item, query)) continue;
		if (item.subItems.some((sub) => sidebarItemMatches(sub, query))) active.add(item.id);
	}
	return active;
};

const sanitizeIds = (ids: Iterable<string>, validIds: Set<string>): Set<string> => {
	const result = new Set<string>();
	for (const id of ids) {
		if (validIds.has(id)) result.add(id);
	}
	return result;
};

/**
 * Reconcile auto-expanded ids with the desired set:
 * - collapse auto-expanded parents that are no longer desired;
 * - expand desired parents unless the user explicitly collapsed them;
 * - always keep manual expanded/collapsed intent intact.
 */
export const reconcileAutoExpansion = (state: SidebarExpansionState, desiredAuto: Set<string>): SidebarExpansionState => {
	const manualExpanded = new Set(state.manualExpanded);
	const manualCollapsed = new Set(state.manualCollapsed);
	const autoExpanded = new Set<string>();

	for (const id of desiredAuto) {
		if (manualCollapsed.has(id)) continue;
		if (manualExpanded.has(id)) continue;
		autoExpanded.add(id);
	}

	const expanded = new Set<string>();
	for (const id of manualExpanded) expanded.add(id);
	for (const id of autoExpanded) expanded.add(id);

	return { expanded, manualExpanded, manualCollapsed, autoExpanded };
};

export const toggleExpandedState = (state: SidebarExpansionState, id: string): SidebarExpansionState => {
	const expanded = new Set(state.expanded);
	const manualExpanded = new Set(state.manualExpanded);
	const manualCollapsed = new Set(state.manualCollapsed);
	const autoExpanded = new Set(state.autoExpanded);

	if (expanded.has(id)) {
		expanded.delete(id);
		autoExpanded.delete(id);
		manualExpanded.delete(id);
		manualCollapsed.add(id);
	} else {
		expanded.add(id);
		autoExpanded.delete(id);
		manualCollapsed.delete(id);
		manualExpanded.add(id);
	}

	return { expanded, manualExpanded, manualCollapsed, autoExpanded };
};

export const setParentsExpandedState = (state: SidebarExpansionState, ids: string[], expand: boolean): SidebarExpansionState => {
	const expanded = new Set(state.expanded);
	const manualExpanded = new Set(state.manualExpanded);
	const manualCollapsed = new Set(state.manualCollapsed);
	const autoExpanded = new Set(state.autoExpanded);

	for (const id of ids) {
		if (expand) {
			expanded.add(id);
			autoExpanded.delete(id);
			manualCollapsed.delete(id);
			manualExpanded.add(id);
		} else {
			expanded.delete(id);
			autoExpanded.delete(id);
			manualExpanded.delete(id);
			manualCollapsed.add(id);
		}
	}

	return { expanded, manualExpanded, manualCollapsed, autoExpanded };
};

/**
 * Force the active path open (used when the mobile sheet opens so the current
 * route is never hidden behind a previous manual collapse).
 */
export const forceExpandParentsState = (state: SidebarExpansionState, ids: Iterable<string>): SidebarExpansionState => {
	const idSet = new Set(ids);
	const expanded = new Set(state.expanded);
	const manualExpanded = new Set(state.manualExpanded);
	const manualCollapsed = new Set(state.manualCollapsed);
	const autoExpanded = new Set(state.autoExpanded);

	for (const id of idSet) {
		manualCollapsed.delete(id);
		expanded.add(id);
		if (!manualExpanded.has(id)) autoExpanded.add(id);
	}

	return { expanded, manualExpanded, manualCollapsed, autoExpanded };
};

export const expansionStatesEqual = (a: SidebarExpansionState, b: SidebarExpansionState): boolean => {
	const setsEqual = (left: Set<string>, right: Set<string>) => {
		if (left.size !== right.size) return false;
		for (const value of left) {
			if (!right.has(value)) return false;
		}
		return true;
	};
	return (
		setsEqual(a.expanded, b.expanded) &&
		setsEqual(a.manualExpanded, b.manualExpanded) &&
		setsEqual(a.manualCollapsed, b.manualCollapsed) &&
		setsEqual(a.autoExpanded, b.autoExpanded)
	);
};

export const serializeExpansionState = (state: SidebarExpansionState): string => {
	const payload: StoredExpansionV3 = {
		version: 3,
		expanded: [...state.expanded].sort(),
		manualExpanded: [...state.manualExpanded].sort(),
		manualCollapsed: [...state.manualCollapsed].sort(),
		autoExpanded: [...state.autoExpanded].sort(),
	};
	return JSON.stringify(payload);
};

const parseV3 = (raw: string, validIds: Set<string>): SidebarExpansionState | null => {
	let parsed: unknown;
	try {
		parsed = JSON.parse(raw);
	} catch {
		return null;
	}
	if (!parsed || typeof parsed !== "object" || Array.isArray(parsed)) return null;
	const record = parsed as Partial<StoredExpansionV3>;
	if (record.version !== 3) return null;

	const manualCollapsed = sanitizeIds(stringArray(record.manualCollapsed), validIds);
	const manualExpandedRaw = sanitizeIds(stringArray(record.manualExpanded), validIds);
	const manualExpanded = new Set([...manualExpandedRaw].filter((id) => !manualCollapsed.has(id)));
	const autoRaw = sanitizeIds(stringArray(record.autoExpanded), validIds);
	const autoExpanded = new Set([...autoRaw].filter((id) => !manualCollapsed.has(id) && !manualExpanded.has(id)));

	// Support a minimal `{ version: 3, expanded: [...] }` shape by treating
	// ids that aren't classified as auto/manual as manual-expanded.
	const classified = new Set([...manualExpanded, ...manualCollapsed, ...autoExpanded]);
	const unknownExpanded = sanitizeIds(stringArray(record.expanded), validIds);
	for (const id of unknownExpanded) {
		if (!classified.has(id)) {
			manualExpanded.add(id);
			classified.add(id);
		}
	}

	const expanded = new Set([...manualExpanded, ...autoExpanded]);
	return { expanded, manualExpanded, manualCollapsed, autoExpanded };
};

const parseLegacyUrlArray = (raw: string, items: SidebarItem[], validIds: Set<string>): SidebarExpansionState | null => {
	let parsed: unknown;
	try {
		parsed = JSON.parse(raw);
	} catch {
		return null;
	}
	if (!Array.isArray(parsed)) return null;
	const urls = parsed.filter((entry): entry is string => typeof entry === "string");
	if (urls.length === 0) {
		// An explicit empty array meant "everything collapsed" in v2.
		return emptyState();
	}

	const urlToId = new Map<string, string>();
	for (const item of items) {
		if (item.subItems?.length) urlToId.set(item.url, item.id);
	}

	const migrated = new Set<string>();
	for (const url of urls) {
		const id = urlToId.get(url);
		if (id && validIds.has(id)) migrated.add(id);
	}
	if (migrated.size === 0) return null;

	// The old "fresh install" default expanded every collapsible section. A
	// legacy array covering all current parents is indistinguishable from that
	// default, so fall back to the new default (active path only) rather than
	// resurrecting "everything open".
	if (validIds.size > 0 && migrated.size === validIds.size) return null;

	const manualExpanded = migrated;
	const expanded = new Set(manualExpanded);
	return {
		expanded,
		manualExpanded,
		manualCollapsed: new Set(),
		autoExpanded: new Set(),
	};
};

/**
 * Load expansion state:
 * 1. v3 stable-id storage;
 * 2. best-effort migration from legacy URL-array storage (v2 + v1);
 * 3. fallback: expand only the current active path (all collapsed when no
 *    active parent exists).
 *
 * Corrupt JSON / wrong shapes also fall back to the active path.
 */
export const loadSidebarExpansion = (
	items: SidebarItem[],
	pathname: string,
	storage: SidebarStorageLike | null | undefined,
): SidebarExpansionState => {
	const validIds = new Set(expandableParentIds(items));
	const active = activeParentIds(items, pathname);
	const fallback = (): SidebarExpansionState => {
		const autoExpanded = new Set([...active].filter((id) => validIds.has(id)));
		return {
			expanded: new Set(autoExpanded),
			manualExpanded: new Set(),
			manualCollapsed: new Set(),
			autoExpanded,
		};
	};

	if (!storage) return fallback();

	let v3Raw: string | null = null;
	try {
		v3Raw = storage.getItem(SIDEBAR_EXPANDED_STORAGE_KEY);
	} catch {
		return fallback();
	}
	if (v3Raw !== null) {
		const parsedV3 = parseV3(v3Raw, validIds);
		if (!parsedV3) return fallback();
		return reconcileAutoExpansion(parsedV3, active);
	}

	for (const legacyKey of LEGACY_SIDEBAR_EXPANDED_STORAGE_KEYS) {
		let legacyRaw: string | null = null;
		try {
			legacyRaw = storage.getItem(legacyKey);
		} catch {
			legacyRaw = null;
		}
		if (legacyRaw === null) continue;
		const migrated = parseLegacyUrlArray(legacyRaw, items, validIds);
		if (!migrated) return fallback();
		return reconcileAutoExpansion(migrated, active);
	}

	return fallback();
};