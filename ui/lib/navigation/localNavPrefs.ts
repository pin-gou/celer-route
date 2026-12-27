import { canonicalNavPathname, getSidebarItemHref, type SidebarItem } from "./types";

/**
 * Local-only navigation preferences (pinned shortcuts + recently visited
 * registered pages).
 *
 * Stored in localStorage under a versioned key using stable nav item ids only.
 * We deliberately never persist queries, hashes, auth tokens or any other
 * request/user data — just `{ id, path, visitedAt }` and pinned ids. Corrupt
 * JSON, unknown versions, oversized payloads and unavailable storage all
 * degrade to an empty preference object instead of throwing.
 */
export const NAV_PREFS_STORAGE_KEY = "celer-route.nav.prefs.v1";
export const NAV_PREFS_VERSION = 1;
export const MAX_RECENT_NAV_ITEMS = 8;
export const MAX_PINNED_NAV_ITEMS = 12;
const MAX_ID_LENGTH = 128;
const MAX_PATH_LENGTH = 512;

export interface RecentNavEntry {
	/** Stable navigation item id. */
	id: string;
	/** Canonical registered navigation path (never includes query/hash). */
	path: string;
	/** Epoch milliseconds of the most recent visit. */
	visitedAt: number;
}

export interface NavLocalPrefs {
	pinned: string[];
	recent: RecentNavEntry[];
}

export interface NavPrefsStorageLike {
	getItem(key: string): string | null;
}

export interface NavPrefsWritableStorageLike extends NavPrefsStorageLike {
	setItem(key: string, value: string): void;
}

const emptyPrefs = (): NavLocalPrefs => ({ pinned: [], recent: [] });

const normalizeId = (value: unknown): string => {
	if (typeof value !== "string") return "";
	const trimmed = value.trim();
	if (!trimmed || trimmed.length > MAX_ID_LENGTH) return "";
	return /^[a-zA-Z0-9][a-zA-Z0-9_-]*$/.test(trimmed) ? trimmed : "";
};

/** Strip query/hash, normalize trailing slashes and reject non-root paths. */
export const sanitizeNavPath = (value: unknown): string => {
	if (typeof value !== "string") return "";
	const trimmed = value.trim();
	if (!trimmed) return "";
	const withoutHash = trimmed.split("#")[0] ?? "";
	const withoutQuery = withoutHash.split("?")[0] ?? "";
	const normalized = withoutQuery.length > 1 ? withoutQuery.replace(/\/+$/, "") : withoutQuery;
	if (!normalized.startsWith("/")) return "";
	if (normalized.length > MAX_PATH_LENGTH) return "";
	return normalized;
};

const sanitizePinned = (value: unknown): string[] => {
	if (!Array.isArray(value)) return [];
	const result: string[] = [];
	const seen = new Set<string>();
	for (const entry of value) {
		const id = normalizeId(entry);
		if (!id || seen.has(id)) continue;
		seen.add(id);
		result.push(id);
		if (result.length >= MAX_PINNED_NAV_ITEMS) break;
	}
	return result;
};

const sanitizeRecent = (value: unknown): RecentNavEntry[] => {
	if (!Array.isArray(value)) return [];
	const valid: RecentNavEntry[] = [];
	for (const raw of value) {
		if (!raw || typeof raw !== "object" || Array.isArray(raw)) continue;
		const record = raw as Partial<RecentNavEntry>;
		const id = normalizeId(record.id);
		const path = sanitizeNavPath(record.path);
		if (!id || !path) continue;
		const visitedAt =
			typeof record.visitedAt === "number" && Number.isFinite(record.visitedAt) && record.visitedAt >= 0 ? record.visitedAt : 0;
		valid.push({ id, path, visitedAt });
	}
	valid.sort((a, b) => b.visitedAt - a.visitedAt);
	const result: RecentNavEntry[] = [];
	const seen = new Set<string>();
	for (const entry of valid) {
		if (seen.has(entry.id)) continue;
		seen.add(entry.id);
		result.push(entry);
		if (result.length >= MAX_RECENT_NAV_ITEMS) break;
	}
	return result;
};

/** Normalize any parsed unknown payload into a safe bounded prefs object. */
export function normalizeNavLocalPrefs(value: unknown): NavLocalPrefs {
	if (!value || typeof value !== "object" || Array.isArray(value)) return emptyPrefs();
	const record = value as Record<string, unknown>;
	if (record.version !== NAV_PREFS_VERSION) return emptyPrefs();
	return {
		pinned: sanitizePinned(record.pinned),
		recent: sanitizeRecent(record.recent),
	};
}

/** Parse stored JSON. Returns null for corrupt/legacy payloads. */
export function parseNavLocalPrefs(raw: string | null | undefined): NavLocalPrefs | null {
	if (!raw) return null;
	try {
		const parsed = JSON.parse(raw);
		if (!parsed || typeof parsed !== "object" || Array.isArray(parsed)) return null;
		const record = parsed as Record<string, unknown>;
		if (record.version !== NAV_PREFS_VERSION) return null;
		return normalizeNavLocalPrefs(parsed);
	} catch {
		return null;
	}
}

/** Safe getter: storage errors/unavailable storage yield empty prefs. */
export function getNavPrefsStorage(): NavPrefsWritableStorageLike | null {
	if (typeof window === "undefined") return null;
	try {
		return window.localStorage ?? null;
	} catch {
		return null;
	}
}

export function loadNavLocalPrefs(storage: NavPrefsStorageLike | null | undefined = getNavPrefsStorage()): NavLocalPrefs {
	if (!storage) return emptyPrefs();
	let raw: string | null = null;
	try {
		raw = storage.getItem(NAV_PREFS_STORAGE_KEY);
	} catch {
		return emptyPrefs();
	}
	return parseNavLocalPrefs(raw) ?? emptyPrefs();
}

export function serializeNavLocalPrefs(prefs: NavLocalPrefs): string {
	const normalized = normalizeNavLocalPrefs({
		version: NAV_PREFS_VERSION,
		pinned: prefs.pinned,
		recent: prefs.recent,
	});
	return JSON.stringify({
		version: NAV_PREFS_VERSION,
		pinned: normalized.pinned,
		recent: normalized.recent,
	});
}

/** Safe writer: returns false instead of throwing when storage is unavailable/full. */
export function saveNavLocalPrefs(
	prefs: NavLocalPrefs,
	storage: NavPrefsWritableStorageLike | null | undefined = getNavPrefsStorage(),
): boolean {
	if (!storage) return false;
	try {
		storage.setItem(NAV_PREFS_STORAGE_KEY, serializeNavLocalPrefs(prefs));
		return true;
	} catch {
		return false;
	}
}

export const isPinnedNavId = (prefs: NavLocalPrefs, id: string): boolean => prefs.pinned.includes(id);

/** Toggle a pin. Newly pinned ids go first and the list is capped. */
export function togglePinnedNavId(prefs: NavLocalPrefs, id: string): NavLocalPrefs {
	const normalizedId = normalizeId(id);
	if (!normalizedId) return prefs;
	const pinned = prefs.pinned.includes(normalizedId)
		? prefs.pinned.filter((entry) => entry !== normalizedId)
		: [normalizedId, ...prefs.pinned.filter((entry) => entry !== normalizedId)].slice(0, MAX_PINNED_NAV_ITEMS);
	return { ...prefs, pinned };
}

/** Record/refresh a visit: sanitize path, dedupe by id, newest first, capped. */
export function recordRecentNavEntry(prefs: NavLocalPrefs, input: { id: string; path: string; visitedAt?: number }): NavLocalPrefs {
	const id = normalizeId(input?.id);
	const path = sanitizeNavPath(input?.path);
	if (!id || !path) return prefs;
	const visitedAt =
		typeof input.visitedAt === "number" && Number.isFinite(input.visitedAt) && input.visitedAt >= 0 ? input.visitedAt : Date.now();
	const recent = [{ id, path, visitedAt }, ...prefs.recent.filter((entry) => entry.id !== id)].slice(0, MAX_RECENT_NAV_ITEMS);
	return { ...prefs, recent };
}

/** Record a recent visit against persisted state and notify subscribers. */
export function recordRecentNavVisit(
	input: { id: string; path: string; visitedAt?: number },
	storage = getNavPrefsStorage(),
): NavLocalPrefs {
	const current = loadNavLocalPrefs(storage);
	const next = recordRecentNavEntry(current, input);
	saveNavLocalPrefs(next, storage);
	emitNavPrefs(next);
	return next;
}

/** Toggle pin against persisted state and notify subscribers. */
export function togglePinnedNavIdPersisted(id: string, storage = getNavPrefsStorage()): NavLocalPrefs {
	const current = loadNavLocalPrefs(storage);
	const next = togglePinnedNavId(current, id);
	saveNavLocalPrefs(next, storage);
	emitNavPrefs(next);
	return next;
}

// ── Tiny in-page store so sidebar/palette stay in sync without Redux ─────
type NavPrefsListener = (prefs: NavLocalPrefs) => void;
const listeners = new Set<NavPrefsListener>();

export function subscribeNavPrefs(listener: NavPrefsListener): () => void {
	listeners.add(listener);
	return () => {
		listeners.delete(listener);
	};
}

export function emitNavPrefs(prefs: NavLocalPrefs): void {
	for (const listener of [...listeners]) {
		try {
			listener(prefs);
		} catch {
			// A broken subscriber must not prevent other surfaces from updating.
		}
	}
}

const canonicalPath = (pathname: string): string =>
	sanitizeNavPath(canonicalNavPathname((pathname.split("?")[0] ?? "").split("#")[0] ?? ""));

/**
 * Resolve a pathname to the single registered navigation item it belongs to
 * *by exact canonical path* (so detail pages, callbacks, auth routes and
 * allowlisted deep links are never recorded as recent visits). Deepest leaf
 * wins when a parent shares its URL with a child (e.g. Alert rules).
 */
export function findRecentNavTarget(items: SidebarItem[], pathname: string): { id: string; path: string } | null {
	const targetPath = canonicalPath(pathname);
	if (!targetPath) return null;

	const walk = (list: SidebarItem[]): { id: string; path: string } | null => {
		for (const item of list) {
			if (item.hidden || item.roleHidden || item.hasAccess === false) continue;
			if (item.subItems?.length) {
				const child = walk(item.subItems);
				if (child) return child;
			}
			const href = sanitizeNavPath(getSidebarItemHref(item));
			if (!href) continue;
			if (canonicalPath(href) === targetPath) {
				return { id: item.id, path: href };
			}
		}
		return null;
	};

	return walk(items);
}

export { emptyPrefs as emptyNavLocalPrefs };