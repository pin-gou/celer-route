import { MEMBER_NAV_SECTIONS, type MemberNavItemDef } from "./memberNav";
import { NAV_SECTIONS, PERSONAL_NAV_ITEMS } from "./registry";
import type { NavItemDef } from "./types";

/**
 * Workspace route inventory for N1 IA closure.
 *
 * Every workspace route must fall into exactly one of:
 *   1. registered in `NAV_SECTIONS` (has a navigation entry),
 *   2. listed in `NAV_ROUTE_ALLOWLIST` below (detail / callback / redirect /
 *      first-run / help / sub-route reached from a registered page),
 *   3. explicitly documented as hidden / not shipped (`NAV_HIDDEN_SURFACES`).
 *
 * This exists so an implemented page cannot silently fall out of navigation
 * again (the N1 audit found `model-limits`, `config/caching`, `custom-pricing`,
 * MCP gateway, webhooks, prompt/skills repos and others stranded that way).
 */
export type NavAllowlistCategory = "detail" | "callback" | "redirect" | "first-run" | "help" | "subroute";

export interface NavRouteAllowlistEntry {
	/** TanStack route id (path pattern as registered in `routeTree.gen.ts`). */
	pattern: string;
	category: NavAllowlistCategory;
	reason: string;
	/** Canonical destination for redirect aliases. */
	canonical?: string;
}

export const NAV_ROUTE_ALLOWLIST: NavRouteAllowlistEntry[] = [
	// ── Redirects / legacy deep links kept reachable ──────────────────────
	{ pattern: "/workspace", category: "redirect", canonical: "/workspace/home", reason: "Workspace root redirect" },
	{
		pattern: "/workspace/config",
		category: "redirect",
		canonical: "/workspace/config/client-settings",
		reason: "Registered System Settings parent URL; bare /workspace/config redirects to client settings",
	},
	{
		pattern: "/workspace/config/large-payload",
		category: "redirect",
		canonical: "/workspace/config/client-settings",
		reason: "Legacy large-payload settings moved into client settings",
	},
	{
		pattern: "/workspace/config/pricing-config",
		category: "redirect",
		canonical: "/workspace/custom-pricing",
		reason: "Same ModelSettingsView as /workspace/custom-pricing; canonical entry is Custom Pricing",
	},
	{
		pattern: "/workspace/config/mcp-gateway",
		category: "redirect",
		canonical: "/workspace/mcp-settings",
		reason: "Same MCPView as /workspace/mcp-settings; canonical entry is MCP Settings under MCP Gateway",
	},
	{
		pattern: "/workspace/governance",
		category: "redirect",
		canonical: "/workspace/config/api-keys",
		reason: "Legacy governance landing redirects to the single virtual-keys entry",
	},
	{
		pattern: "/workspace/governance/virtual-keys",
		category: "redirect",
		canonical: "/workspace/config/api-keys",
		reason: "Legacy virtual keys URL redirect",
	},
	{
		pattern: "/workspace/virtual-keys",
		category: "redirect",
		canonical: "/workspace/config/api-keys",
		reason: "Legacy virtual keys URL redirect",
	},
	{
		pattern: "/workspace/logs/mcp-logs",
		category: "redirect",
		canonical: "/workspace/mcp-logs",
		reason: "Legacy nested MCP logs URL redirect",
	},
	{
		pattern: "/workspace/logs/connectors",
		category: "redirect",
		canonical: "/workspace/observability",
		reason: "Same ObservabilityConnectorsView as /workspace/observability; canonical entry is Observability Connectors",
	},
	{
		pattern: "/workspace/providers/model-limits",
		category: "redirect",
		canonical: "/workspace/model-limits",
		reason: "Same ModelLimitsView as /workspace/model-limits; canonical entry is Model Limits",
	},
	{
		pattern: "/workspace/providers/routing-rules",
		category: "redirect",
		canonical: "/workspace/routing-rules",
		reason: "Same RoutingRulesView as /workspace/routing-rules; canonical entry is Routing Rules",
	},
	{
		pattern: "/workspace/prompt-repo/prompts",
		category: "redirect",
		canonical: "/workspace/prompt-repo",
		reason: "Legacy prompt detail URL redirects to prompt repository with query preserved",
	},

	// ── Detail pages (reached from a registered list page) ───────────────
	{ pattern: "/workspace/providers/$id", category: "detail", reason: "Provider detail" },
	{ pattern: "/workspace/logs/$id", category: "detail", reason: "LLM log detail" },
	{ pattern: "/workspace/alerting/$ruleId", category: "detail", reason: "Alert rule detail" },
	{ pattern: "/workspace/alerting/events/$eventId", category: "detail", reason: "Alert event detail" },
	{ pattern: "/workspace/governance/teams/$teamId", category: "detail", reason: "Team workspace" },
	{ pattern: "/workspace/governance/teams/$teamId/members", category: "detail", reason: "Team members sub-view" },
	{ pattern: "/workspace/governance/users/$userId", category: "detail", reason: "Member detail" },
	{ pattern: "/workspace/reports/reconciliation/$reconciliationId", category: "detail", reason: "Reconciliation batch detail" },
	{ pattern: "/workspace/routing-rules/tree", category: "detail", reason: "Routing rule tree view" },

	// ── Nested sub-routes reached from a registered page ──────────────────
	{ pattern: "/workspace/plugins/rtk", category: "subroute", reason: "RTK admin overview reached from Plugins" },
	{ pattern: "/workspace/plugins/rtk/filters", category: "subroute", reason: "RTK filter admin tab" },
	{ pattern: "/workspace/plugins/rtk/preview", category: "subroute", reason: "RTK preview admin tab" },
	{ pattern: "/workspace/plugins/rtk/raw-output", category: "subroute", reason: "RTK raw output admin tab" },
	{ pattern: "/workspace/plugins/rtk/test", category: "subroute", reason: "RTK test admin tab" },

	// ── OAuth / auth callbacks ────────────────────────────────────────────
	{ pattern: "/workspace/mcp-registry/oauth-callback", category: "callback", reason: "MCP OAuth callback" },
	{ pattern: "/workspace/mcp-sessions/auth", category: "callback", reason: "MCP session auth flow" },
	{ pattern: "/workspace/mcp-sessions/auth-success", category: "callback", reason: "MCP session auth success page" },
	{ pattern: "/workspace/mcp-sessions/auth-failed", category: "callback", reason: "MCP session auth failure page" },

	// ── First-run / help pages (linked in-page, not primary navigation) ──
	{ pattern: "/workspace/onboarding", category: "first-run", reason: "First-run setup wizard linked from setup checklist" },
	{ pattern: "/workspace/docs", category: "help", reason: "In-app docs links; sidebar footer already links documentation" },
];

/**
 * Surfaces that are still intentionally hidden. Empty for shipped workspace
 * pages: N1 exposes every implemented page; only the external Evals link
 * (not a celer-route surface) remains hidden in the registry.
 */
export const NAV_HIDDEN_SURFACES = [
	{
		id: "evals",
		reason: "External third-party evaluations link (`https://www.getmaxim.ai`), not a shipped celer-route page; kept hidden in registry.",
	},
];

/**
 * Member-portal route inventory (N5, extends the N1 workspace inventory).
 *
 * Every `/member/*` route registered in `routeTree.gen.ts` must be either:
 *   1. registered in `MEMBER_NAV_SECTIONS` (has a member navigation entry),
 *   2. listed in `MEMBER_ROUTE_ALLOWLIST` below (auth entry / detail page),
 *   3. documented as intentionally absent (none today).
 *
 * The invariant test parses `routeTree.gen.ts` and fails when a new route is
 * added without classifying it here (or in `NAV_SECTIONS` /
 * `NAV_ROUTE_ALLOWLIST` for `/workspace/*`).
 */
export type MemberRouteAllowlistCategory = "auth" | "detail";

export interface MemberRouteAllowlistEntry {
	/** TanStack route id (path pattern as registered in `routeTree.gen.ts`). */
	pattern: string;
	category: MemberRouteAllowlistCategory;
	reason: string;
	/** Canonical destination for redirect aliases (none currently). */
	canonical?: string;
}

export const MEMBER_ROUTE_ALLOWLIST: MemberRouteAllowlistEntry[] = [
	{
		pattern: "/member",
		category: "auth",
		reason: "Member login surface (unauthenticated entry); the member shell navigation starts at /member/home",
	},
	{
		pattern: "/member/teams/$teamId",
		category: "detail",
		reason: "Team workspace reached from /member/teams (owner/admin only, guarded by the member session)",
	},
];

/** Member-portal registered navigation URLs (sorted, deduplicated). */
export function collectMemberNavUrls(defs: MemberNavItemDef[] = MEMBER_NAV_SECTIONS.flatMap((section) => section.items)): string[] {
	return [...new Set(defs.map((item) => item.url))].sort();
}

/** Recursively collect registered internal URLs (excluding hidden/external items). */
export function collectRegisteredNavUrls(
	defs: NavItemDef[] = [...NAV_SECTIONS.flatMap((section) => section.items), ...PERSONAL_NAV_ITEMS],
): string[] {
	const urls = new Set<string>();
	const walk = (items: NavItemDef[]) => {
		for (const item of items) {
			if (item.hidden || item.isExternal) continue;
			urls.add(item.url);
			if (item.subItems) walk(item.subItems);
		}
	};
	walk(defs);
	return [...urls].sort();
}