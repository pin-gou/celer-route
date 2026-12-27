/**
 * Shared search behaviour for the navigation tree.
 *
 * The sidebar filter box and the global command palette must agree on what a
 * query matches — otherwise "性能" finds a page in one surface and nothing in
 * the other. Both read the aliases from the navigation registry (resolved onto
 * each `SidebarItem` as `aliases`) and use the matcher from here.
 */

export const normalizeSearchText = (value: string) => value.trim().toLowerCase();

/**
 * Case-insensitive substring match over any number of candidate strings.
 * `query` is expected to be normalized (see `normalizeSearchText`).
 */
export const matchesText = (query: string, ...fields: (string | undefined | null)[]) => {
	return fields.some((field) => !!field && field.toLowerCase().includes(query));
};

export const sidebarItemMatches = (item: { title: string; url: string; description: string; aliases?: string[] }, query: string) => {
	if (matchesText(query, item.title, item.description, ...(item.aliases ?? []))) return true;
	return false;
};