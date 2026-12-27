import { getSidebarItemHref, type SidebarItem, type SidebarSection } from "./types";

/**
 * Shared search behaviour for the navigation tree and global command palette.
 *
 * Both surfaces build their search rows from the same resolved registry via
 * `buildNavSearchEntries()` and filter/rank them with `searchNavEntries()`.
 * That makes it impossible for a keyword to find a page in the sidebar but
 * not in the palette (or vice versa), including bilingual aliases and
 * locked/no-permission rows.
 *
 * Matching rules:
 * - trim + lowercase; the query is split on whitespace and every token must
 *   match at least one field (AND semantics across title, description,
 *   aliases, section title/aliases, URL path and i18n keys);
 * - Chinese queries work as substrings (no word boundaries required);
 * - ranking: title hits > alias hits > description > section > URL/key;
 *   exact/prefix hits beat mid-string hits; ties preserve registry order;
 * - when a query is non-empty, matching locked entries are returned after
 *   every accessible entry; an empty query only returns accessible entries.
 */

export const normalizeSearchText = (value: string) => value.trim().toLowerCase();

export const tokenizeSearchQuery = (value: string): string[] => {
	const normalized = normalizeSearchText(value);
	return normalized ? normalized.split(/\s+/).filter(Boolean) : [];
};

/**
 * Case-insensitive substring match over any number of candidate strings.
 * Multi-word queries require every token to appear in at least one field.
 * An empty query matches (callers typically short-circuit before filtering).
 */
export const matchesText = (query: string, ...fields: (string | undefined | null)[]) => {
	const tokens = tokenizeSearchQuery(query);
	if (tokens.length === 0) return true;
	const haystacks = fields
		.filter((field): field is string => typeof field === "string" && field.length > 0)
		.map((field) => field.toLowerCase());
	if (haystacks.length === 0) return false;
	return tokens.every((token) => haystacks.some((field) => field.includes(token)));
};

export interface SidebarSearchItem {
	title: string;
	url: string;
	description: string;
	aliases?: string[];
	titleKey?: string;
	descriptionKey?: string;
	queryParam?: string;
	sectionTitle?: string;
	sectionAliases?: string[];
}

/**
 * Backwards-compatible boolean matcher used by older callers/tests. Uses the
 * exact same multi-token rules as the shared matcher below.
 */
export const sidebarItemMatches = (item: SidebarSearchItem, query: string) => {
	const tokens = tokenizeSearchQuery(query);
	if (tokens.length === 0) return true;
	const fields = [
		item.title,
		item.description,
		...(item.aliases ?? []),
		item.url,
		...(item.queryParam ? [`${item.url}?tab=${item.queryParam}`] : []),
		...(item.titleKey ? [item.titleKey] : []),
		...(item.descriptionKey ? [item.descriptionKey] : []),
		...(item.sectionTitle ? [item.sectionTitle] : []),
		...(item.sectionAliases ?? []),
	]
		.filter((field): field is string => typeof field === "string" && field.length > 0)
		.map((field) => field.toLowerCase());
	return tokens.every((token) => fields.some((field) => field.includes(token)));
};

export type NavSearchEntryKind = "section" | "page";

/**
 * One navigable/searchable row derived from the resolved navigation registry.
 *
 * `id` matches the command palette's stable identity (`nav-page:<item.id>` or
 * `nav-section:<item.id>`) and never depends on the translated title or UI
 * language. `locked` means the row matched a search but the current principal
 * lacks access (`hasAccess === false` or role-hidden).
 */
export interface NavSearchEntry {
	id: string;
	kind: NavSearchEntryKind;
	itemId: string;
	item: SidebarItem;
	href: string;
	sectionId: string;
	sectionTitleKey: string;
	sectionTitle: string;
	sectionAliases: string[];
	parentId?: string;
	/** Aliases inherited from a parent whose own row was collapsed into a child. */
	inheritedAliases?: string[];
	locked: boolean;
	/** Monotonic registry traversal order (stable tie-breaker for ranking). */
	order: number;
}

export interface BuildNavSearchInput {
	/** All resolved sections (including role-hidden ones — they become locked rows). */
	sections: SidebarSection[];
	personalItems?: SidebarItem[];
	personalSection?: SidebarSection;
	/** Fallback title when personalSection is not supplied (e.g. legacy mocks). */
	personalTitle?: string;
	personalAliases?: string[];
}

const isLockedItem = (item: SidebarItem): boolean => item.hasAccess === false || item.roleHidden === true;

/**
 * Flatten the resolved navigation tree into search rows.
 *
 * Rules mirror the N1/N2 command palette structure:
 * - hidden (not-shipped) items are never indexed;
 * - a parent with sub-items gets a `nav-section:<id>` row only when its URL is
 *   its own landing destination (not the same URL as a child), then each
 *   non-hidden child gets `nav-page:<id>`;
 * - locked rows are included so search can explain "exists, no access"; a
 *   hidden/denied parent also locks its descendants;
 * - personal items are appended as their own `personal` section so they are
 *   searchable from both surfaces without returning to the primary sidebar.
 */
export function buildNavSearchEntries({
	sections,
	personalItems,
	personalSection,
	personalTitle,
	personalAliases,
}: BuildNavSearchInput): NavSearchEntry[] {
	const allSections: SidebarSection[] = [...sections];
	if (personalSection && personalSection.items.length > 0) {
		allSections.push(personalSection);
	} else if (personalItems && personalItems.length > 0) {
		allSections.push({
			id: "personal",
			titleKey: "nav.sections.personal",
			title: personalTitle ?? "Personal",
			aliases: personalAliases,
			items: personalItems,
		});
	}

	const entries: NavSearchEntry[] = [];
	let order = 0;
	let lockedOrder = 0;

	const pushEntry = (
		item: SidebarItem,
		kind: NavSearchEntryKind,
		href: string,
		locked: boolean,
		section: SidebarSection,
		parentId?: string,
		inheritedAliases?: string[],
	) => {
		entries.push({
			id: `nav-${kind}:${item.id}`,
			kind,
			itemId: item.id,
			item,
			href,
			sectionId: section.id,
			sectionTitleKey: section.titleKey,
			sectionTitle: section.title,
			sectionAliases: section.aliases ?? [],
			parentId,
			inheritedAliases,
			locked,
			order: locked ? 1_000_000 + lockedOrder++ : order++,
		});
	};

	for (const section of allSections) {
		for (const item of section.items) {
			if (item.hidden) continue;
			const parentLocked = isLockedItem(item);
			const visibleSubItems = (item.subItems ?? []).filter((sub) => !sub.hidden);
			if (visibleSubItems.length > 0) {
				const href = getSidebarItemHref(item);
				const childHrefs = new Set(visibleSubItems.map((sub) => getSidebarItemHref(sub)));
				const hasOwnLanding = !childHrefs.has(href);
				if (hasOwnLanding) {
					pushEntry(item, "section", href, parentLocked, section);
				}
				// When the parent shares a child's destination the parent row is
				// intentionally collapsed into that child; inherit its aliases so
				// searches like "incident" still find Alert rules.
				const inheritedAliases = hasOwnLanding ? undefined : [...(item.aliases ?? [])];
				for (const sub of visibleSubItems) {
					pushEntry(sub, "page", getSidebarItemHref(sub), parentLocked || isLockedItem(sub), section, item.id, inheritedAliases);
				}
				continue;
			}
			pushEntry(item, "page", getSidebarItemHref(item), parentLocked, section);
		}
	}

	return entries;
}

interface SearchField {
	weight: number;
	values: string[];
}

const searchFieldsOf = (entry: NavSearchEntry): SearchField[] => {
	const aliases = [...(entry.item.aliases ?? []), ...(entry.inheritedAliases ?? [])];
	const urlFields = [entry.item.url];
	if (entry.href !== entry.item.url) urlFields.push(entry.href);
	if (entry.item.queryParam) urlFields.push(`${entry.item.url}?tab=${entry.item.queryParam}`);
	return [
		{ weight: 400, values: [entry.item.title] },
		{ weight: 300, values: aliases },
		{ weight: 200, values: [entry.item.description] },
		{ weight: 150, values: [entry.sectionTitle, ...entry.sectionAliases] },
		{ weight: 100, values: urlFields },
		{ weight: 50, values: [entry.item.titleKey, entry.item.descriptionKey] },
	];
};

const boundaryPattern = /[\s/\-_.,:;()]+/;

const tokenScore = (entry: NavSearchEntry, fields: SearchField[], token: string): number => {
	let best = 0;
	for (const field of fields) {
		for (const raw of field.values) {
			if (!raw) continue;
			const value = raw.toLowerCase();
			const index = value.indexOf(token);
			if (index < 0) continue;
			let score = field.weight;
			if (value === token) {
				score += 80;
			} else if (index === 0) {
				score += 50;
			} else if (index > 0 && boundaryPattern.test(value[index - 1])) {
				score += 20;
			}
			if (score > best) best = score;
		}
	}
	return best;
};

/**
 * Score a navigation row for a query. Returns null when any query token is
 * missing (AND semantics). Exported for tests that exercise ranking in
 * isolation.
 */
export function scoreNavSearchEntry(entry: NavSearchEntry, query: string): number | null {
	const tokens = tokenizeSearchQuery(query);
	if (tokens.length === 0) return 0;
	const fields = searchFieldsOf(entry);
	let total = 0;
	for (const token of tokens) {
		const score = tokenScore(entry, fields, token);
		if (score === 0) return null;
		total += score;
	}
	return total;
}

export interface SearchNavOptions {
	/** Include matching locked entries (default true; only applies to non-empty queries). */
	includeLocked?: boolean;
}

/**
 * Filter + rank navigation search entries.
 *
 * - Empty query: returns every accessible entry in registry order, never
 *   locked rows (both surfaces hide no-permission items when not searching).
 * - Non-empty query: matching accessible rows sorted by score (ties keep
 *   registry order), followed by matching locked rows sorted the same way.
 */
export function searchNavEntries(entries: NavSearchEntry[], query: string, options: SearchNavOptions = {}): NavSearchEntry[] {
	const tokens = tokenizeSearchQuery(query);
	const includeLocked = options.includeLocked ?? true;
	if (tokens.length === 0) {
		return entries.filter((entry) => !entry.locked);
	}

	const scored: { entry: NavSearchEntry; score: number; index: number }[] = [];
	entries.forEach((entry, index) => {
		if (!includeLocked && entry.locked) return;
		const score = scoreNavSearchEntry(entry, query);
		if (score !== null) scored.push({ entry, score, index });
	});

	scored.sort((a, b) => {
		if (b.score !== a.score) return b.score - a.score;
		if (a.entry.order !== b.entry.order) return a.entry.order - b.entry.order;
		return a.index - b.index;
	});

	const accessible = scored.filter((row) => !row.entry.locked).map((row) => row.entry);
	const locked = scored.filter((row) => row.entry.locked).map((row) => row.entry);
	return [...accessible, ...locked];
}

export interface NavSearchGroup {
	sectionId: string;
	sectionTitleKey: string;
	sectionTitle: string;
	locked: boolean;
	entries: NavSearchEntry[];
}

/**
 * Group already-ranked rows into section buckets. Group order follows the
 * first occurrence in the ranked input (so best-match sections come first and
 * ties inherit registry order); locked groups naturally land after every
 * accessible group because `searchNavEntries` appends locked rows last.
 */
export function groupNavSearchEntries(entries: NavSearchEntry[]): NavSearchGroup[] {
	const groups: NavSearchGroup[] = [];
	const byKey = new Map<string, NavSearchGroup>();
	for (const entry of entries) {
		const key = `${entry.sectionId}:${entry.locked ? "locked" : "open"}`;
		let group = byKey.get(key);
		if (!group) {
			group = {
				sectionId: entry.sectionId,
				sectionTitleKey: entry.sectionTitleKey,
				sectionTitle: entry.sectionTitle,
				locked: entry.locked,
				entries: [],
			};
			byKey.set(key, group);
			groups.push(group);
		}
		group.entries.push(entry);
	}
	return groups;
}