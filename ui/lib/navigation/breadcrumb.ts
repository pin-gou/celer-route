import { NAV_SECTIONS, PERSONAL_NAV_SECTION_DEF } from "./registry";
import { canonicalNavPathname, type NavItemDef, type NavSectionDef } from "./types";

/**
 * Workspace breadcrumb mapping (N4).
 *
 * One central, pure resolver describes the contextual hierarchy ("section >
 * nav page > sub-page > detail") for every workspace route — registered nav
 * pages plus the detail/subroute/callback/help routes enumerated in
 * `routeInventory.ts`. Labels are i18n keys in the `common` namespace so the
 * breadcrumb follows language switches and never duplicates visible registry
 * titles as literals.
 *
 * Rules:
 * - Redirect aliases are canonicalized first (via `NAV_PATH_ALIASES`).
 * - Home (`/workspace/home`, and the bare `/workspace` alias) renders nothing.
 * - Registered nav routes resolve section > parent item (when it has a
 *   distinct URL) > current page/sub-item.
 * - Dynamic detail routes map to static localized copy (never a raw id / API
 *   fetch), and link back to their clean parent paths (no query/hash).
 * - Unknown routes return `null` so callers hide the breadcrumb instead of
 *   painting a wrong crumb.
 */
export interface WorkspaceBreadcrumbSpec {
	/** Stable, locale-independent crumb identity. */
	id: string;
	/** i18n key in the `common` namespace. */
	titleKey: string;
	/** Clean navigation target; omitted for non-link section/current crumbs. */
	to?: string;
}

interface IndexedNavItem {
	item: NavItemDef;
	section: NavSectionDef;
	parent?: NavItemDef;
	depth: number;
}

const buildIndex = (): IndexedNavItem[] => {
	const out: IndexedNavItem[] = [];
	const walk = (items: NavItemDef[], section: NavSectionDef, parent?: NavItemDef, depth = 0) => {
		for (const item of items) {
			out.push({ item, section, parent, depth });
			if (item.subItems?.length) walk(item.subItems, section, item, depth + 1);
		}
	};
	for (const section of NAV_SECTIONS) walk(section.items, section);
	walk(PERSONAL_NAV_SECTION_DEF.items, PERSONAL_NAV_SECTION_DEF);
	return out;
};

const NAV_INDEX = buildIndex();

const sectionDefById = (id: string): NavSectionDef | undefined => {
	if (id === PERSONAL_NAV_SECTION_DEF.id) return PERSONAL_NAV_SECTION_DEF;
	return NAV_SECTIONS.find((section) => section.id === id);
};

const indexedById = (id: string): IndexedNavItem | undefined => NAV_INDEX.find((entry) => entry.item.id === id);

const sectionCrumb = (sectionId: string): WorkspaceBreadcrumbSpec => {
	const section = sectionDefById(sectionId);
	return {
		id: `section:${sectionId}`,
		titleKey: section?.titleKey ?? `nav.sections.${sectionId}`,
	};
};

const itemLinkCrumb = (itemId: string, to?: string): WorkspaceBreadcrumbSpec => {
	const entry = indexedById(itemId);
	return {
		id: `item:${itemId}`,
		titleKey: entry?.item.titleKey ?? `nav.${itemId}`,
		to: to ?? entry?.item.url,
	};
};

const itemCurrentCrumb = (itemId: string): WorkspaceBreadcrumbSpec => {
	const entry = indexedById(itemId);
	return {
		id: `item:${itemId}`,
		titleKey: entry?.item.titleKey ?? `nav.${itemId}`,
	};
};

const detailCurrentCrumb = (id: string, titleKey: string): WorkspaceBreadcrumbSpec => ({
	id,
	titleKey,
});

const normalizePathname = (pathname: string): string => {
	if (pathname.length > 1 && pathname.endsWith("/")) return pathname.replace(/\/+$/, "");
	return pathname || "/";
};

const detailBreadcrumb = (pathname: string): WorkspaceBreadcrumbSpec[] | null => {
	const teamMembers = pathname.match(/^\/workspace\/governance\/teams\/([^/]+)\/members$/);
	if (teamMembers) {
		const teamPath = `/workspace/governance/teams/${teamMembers[1]}`;
		return [
			sectionCrumb("organization"),
			itemLinkCrumb("teams"),
			{ id: "team-detail", titleKey: "nav.breadcrumbs.teamDetail", to: teamPath },
			detailCurrentCrumb("team-members", "nav.breadcrumbs.teamMembers"),
		];
	}

	const teamDetail = pathname.match(/^\/workspace\/governance\/teams\/([^/]+)$/);
	if (teamDetail) {
		return [
			sectionCrumb("organization"),
			itemLinkCrumb("teams", "/workspace/governance/teams"),
			detailCurrentCrumb("team-detail", "nav.breadcrumbs.teamDetail"),
		];
	}

	const userDetail = pathname.match(/^\/workspace\/governance\/users\/([^/]+)$/);
	if (userDetail) {
		return [
			sectionCrumb("organization"),
			itemLinkCrumb("members", "/workspace/governance/users"),
			detailCurrentCrumb("member-detail", "nav.breadcrumbs.memberDetail"),
		];
	}

	const reconciliationDetail = pathname.match(/^\/workspace\/reports\/reconciliation\/([^/]+)$/);
	if (reconciliationDetail) {
		return [
			sectionCrumb("observability"),
			itemLinkCrumb("reports", "/workspace/reports"),
			itemLinkCrumb("report-reconciliation", "/workspace/reports/reconciliation"),
			detailCurrentCrumb("reconciliation-detail", "nav.breadcrumbs.reconciliationDetail"),
		];
	}

	const alertEventDetail = pathname.match(/^\/workspace\/alerting\/events\/([^/]+)$/);
	if (alertEventDetail) {
		return [
			sectionCrumb("observability"),
			itemLinkCrumb("alerting", "/workspace/alerting"),
			itemLinkCrumb("alerting-events", "/workspace/alerting/events"),
			detailCurrentCrumb("alert-event-detail", "nav.breadcrumbs.alertEventDetail"),
		];
	}

	const alertRuleDetail = pathname.match(/^\/workspace\/alerting\/([^/]+)$/);
	if (alertRuleDetail) {
		return [
			sectionCrumb("observability"),
			itemLinkCrumb("alerting-rules", "/workspace/alerting"),
			detailCurrentCrumb("alert-rule-detail", "nav.breadcrumbs.alertRuleDetail"),
		];
	}

	const providerDetail = pathname.match(/^\/workspace\/providers\/([^/]+)$/);
	if (providerDetail) {
		return [
			sectionCrumb("routing"),
			itemLinkCrumb("model-providers", "/workspace/providers"),
			detailCurrentCrumb("provider-detail", "nav.breadcrumbs.providerDetail"),
		];
	}

	const logDetail = pathname.match(/^\/workspace\/logs\/([^/]+)$/);
	if (logDetail) {
		return [
			sectionCrumb("observability"),
			itemLinkCrumb("llm-logs", "/workspace/logs"),
			detailCurrentCrumb("log-detail", "nav.breadcrumbs.logDetail"),
		];
	}

	if (pathname === "/workspace/routing-rules/tree") {
		return [
			sectionCrumb("routing"),
			itemLinkCrumb("routing-rules", "/workspace/routing-rules"),
			detailCurrentCrumb("routing-tree", "nav.breadcrumbs.routingTree"),
		];
	}

	const rtkTabs: Record<string, string> = {
		filters: "nav.breadcrumbs.rtkFilters",
		preview: "nav.breadcrumbs.rtkPreview",
		"raw-output": "nav.breadcrumbs.rtkRawOutput",
		test: "nav.breadcrumbs.rtkTest",
	};
	if (pathname === "/workspace/plugins/rtk") {
		return [sectionCrumb("extensions"), itemLinkCrumb("plugins", "/workspace/plugins"), detailCurrentCrumb("rtk", "nav.breadcrumbs.rtk")];
	}
	const rtkTab = pathname.match(/^\/workspace\/plugins\/rtk\/([^/]+)$/);
	if (rtkTab) {
		const titleKey = rtkTabs[rtkTab[1]];
		if (!titleKey) return null;
		return [
			sectionCrumb("extensions"),
			itemLinkCrumb("plugins", "/workspace/plugins"),
			{ id: "rtk", titleKey: "nav.breadcrumbs.rtk", to: "/workspace/plugins/rtk" },
			detailCurrentCrumb(`rtk-${rtkTab[1]}`, titleKey),
		];
	}

	if (pathname === "/workspace/mcp-registry/oauth-callback") {
		return [
			sectionCrumb("extensions"),
			itemLinkCrumb("mcp-gateway", "/workspace/mcp-registry"),
			detailCurrentCrumb("mcp-oauth-callback", "nav.breadcrumbs.mcpOAuthCallback"),
		];
	}

	const mcpAuth: Record<string, string> = {
		"/workspace/mcp-sessions/auth": "nav.breadcrumbs.mcpSessionAuth",
		"/workspace/mcp-sessions/auth-success": "nav.breadcrumbs.mcpSessionAuthSuccess",
		"/workspace/mcp-sessions/auth-failed": "nav.breadcrumbs.mcpSessionAuthFailed",
	};
	if (mcpAuth[pathname]) {
		return [
			sectionCrumb("extensions"),
			itemLinkCrumb("auth-sessions", "/workspace/mcp-sessions"),
			detailCurrentCrumb("mcp-session-auth", mcpAuth[pathname]),
		];
	}

	if (pathname === "/workspace/onboarding") {
		return [
			sectionCrumb("workspace"),
			itemLinkCrumb("overview", "/workspace/home"),
			detailCurrentCrumb("onboarding", "nav.breadcrumbs.onboarding"),
		];
	}

	if (pathname === "/workspace/docs") {
		return [sectionCrumb("workspace"), itemLinkCrumb("overview", "/workspace/home"), detailCurrentCrumb("docs", "nav.breadcrumbs.docs")];
	}

	return null;
};

/**
 * Patterns handled by the detail/allowlist table above. Exported so tests can
 * keep them aligned with `NAV_ROUTE_ALLOWLIST` (details/subroutes/callbacks/
 * first-run/help) and detect gaps when a route is added.
 */
export const WORKSPACE_DETAIL_BREADCRUMB_PATTERNS = [
	"/workspace/governance/teams/$teamId/members",
	"/workspace/governance/teams/$teamId",
	"/workspace/governance/users/$userId",
	"/workspace/reports/reconciliation/$reconciliationId",
	"/workspace/alerting/events/$eventId",
	"/workspace/alerting/$ruleId",
	"/workspace/providers/$id",
	"/workspace/logs/$id",
	"/workspace/routing-rules/tree",
	"/workspace/plugins/rtk",
	"/workspace/plugins/rtk/filters",
	"/workspace/plugins/rtk/preview",
	"/workspace/plugins/rtk/raw-output",
	"/workspace/plugins/rtk/test",
	"/workspace/mcp-registry/oauth-callback",
	"/workspace/mcp-sessions/auth",
	"/workspace/mcp-sessions/auth-success",
	"/workspace/mcp-sessions/auth-failed",
	"/workspace/onboarding",
	"/workspace/docs",
] as const;

export function resolveWorkspaceBreadcrumbs(pathname: string): WorkspaceBreadcrumbSpec[] | null {
	const normalized = normalizePathname(pathname);
	const canonical = normalizePathname(canonicalNavPathname(normalized));

	// Home is intentionally quiet: no self-referential breadcrumb.
	if (canonical === "/workspace/home") return null;

	// 1. Registered navigation entries (exact match; deepest wins when a parent
	//    and one of its sub-items share the same URL, e.g. Alerting → Alert
	//    rules or MCP Gateway → MCP Catalog).
	const exactMatches = NAV_INDEX.filter(
		(entry) => !entry.item.isExternal && !entry.item.hidden && normalizePathname(entry.item.url) === canonical,
	);
	if (exactMatches.length > 0) {
		const chosen = [...exactMatches].sort((a, b) => b.depth - a.depth)[0];
		const crumbs: WorkspaceBreadcrumbSpec[] = [sectionCrumb(chosen.section.id)];
		if (chosen.parent && normalizePathname(chosen.parent.url) !== normalizePathname(chosen.item.url)) {
			crumbs.push(itemLinkCrumb(chosen.parent.id));
		}
		crumbs.push(itemCurrentCrumb(chosen.item.id));
		return crumbs;
	}

	// 2. Dynamic detail / allowlisted routes.
	return detailBreadcrumb(canonical);
}