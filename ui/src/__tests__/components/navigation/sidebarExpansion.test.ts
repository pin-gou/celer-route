// @vitest-environment jsdom
//
// N2 — pure sidebar expansion/storage migration and active-route matching.
import { describe, expect, it } from "vitest";

import { NAV_SECTIONS, buildNavAccessContext, resolveNavRegistry } from "@/lib/navigation/registry";
import {
	activeParentIds,
	expandableParentIds,
	forceExpandParentsState,
	loadSidebarExpansion,
	reconcileAutoExpansion,
	searchMatchingParentIds,
	serializeExpansionState,
	setParentsExpandedState,
	SIDEBAR_EXPANDED_STORAGE_KEY,
	toggleExpandedState,
	type SidebarExpansionState,
	type SidebarStorageLike,
} from "@/lib/navigation/sidebarExpansion";
import { canonicalNavPathname, isNavRouteActive, resolveActiveNavItemIds, type SidebarItem } from "@/lib/navigation/types";

const allAccessCtx = () =>
	buildNavAccessContext({
		logs: true,
		dashboard: true,
		modelProviders: true,
		plugins: true,
		routingRules: true,
		settings: true,
		governance: true,
		virtualKeys: true,
		mcpGateway: true,
		mcpLogs: true,
		observability: true,
		promptRepository: true,
		skillsRepository: true,
		isDbConnected: true,
		adminPermissions: null,
	});

const translate = (key: string) => key;
const items: SidebarItem[] = resolveNavRegistry(NAV_SECTIONS, allAccessCtx(), translate).accessibleItems;

const memoryStorage = (initial: Record<string, string> = {}): SidebarStorageLike & { setItem(key: string, value: string): void } => {
	const map = new Map(Object.entries(initial));
	return {
		getItem: (key) => map.get(key) ?? null,
		setItem: (key, value) => {
			map.set(key, value);
		},
	};
};

const stateOf = (
	expanded: string[],
	manualExpanded: string[] = [],
	manualCollapsed: string[] = [],
	autoExpanded: string[] = [],
): SidebarExpansionState => ({
	expanded: new Set(expanded),
	manualExpanded: new Set(manualExpanded),
	manualCollapsed: new Set(manualCollapsed),
	autoExpanded: new Set(autoExpanded),
});

describe("sidebar expansion defaults & persistence (N2)", () => {
	it("expands nothing when no parent path is active", () => {
		const state = loadSidebarExpansion(items, "/workspace/providers", memoryStorage());
		expect([...state.expanded]).toEqual([]);
		expect([...state.autoExpanded]).toEqual([]);
	});

	it("expands only the current active path on first load (no storage)", () => {
		const state = loadSidebarExpansion(items, "/workspace/reports/cost", memoryStorage());
		expect([...state.expanded]).toEqual(["reports"]);
		expect([...state.autoExpanded]).toEqual(["reports"]);
		expect(state.manualExpanded.size).toBe(0);
		expect(state.expanded.has("alerting")).toBe(false);
		expect(state.expanded.has("mcp-gateway")).toBe(false);
		expect(state.expanded.has("system-settings")).toBe(false);
	});

	it("expands a parent when its own landing route is active", () => {
		const state = loadSidebarExpansion(items, "/workspace/reports", memoryStorage());
		expect(state.expanded.has("reports")).toBe(true);
	});

	it("persists v3 stable item ids (not URLs or translated titles)", () => {
		const state = toggleExpandedState(stateOf([]), "custom-pricing");
		const raw = serializeExpansionState(state);
		expect(raw).toContain("custom-pricing");
		expect(raw).not.toContain("/workspace/custom-pricing");
		const parsed = JSON.parse(raw);
		expect(parsed.version).toBe(3);
		expect(parsed.expanded).toEqual(["custom-pricing"]);
		expect(parsed.manualExpanded).toEqual(["custom-pricing"]);
	});

	it("loads v3 state and reconciles it with the active path", () => {
		const stored = serializeExpansionState(stateOf(["alerting"], ["alerting"], [], ["alerting"]));
		const state = loadSidebarExpansion(items, "/workspace/reports/cost", memoryStorage({ [SIDEBAR_EXPANDED_STORAGE_KEY]: stored }));
		// Manual alerting expanded survives; stale auto alerting is removed from
		// auto tracking; reports auto-expands for the current route.
		expect(state.expanded.has("alerting")).toBe(true);
		expect(state.manualExpanded.has("alerting")).toBe(true);
		expect(state.autoExpanded.has("alerting")).toBe(false);
		expect(state.expanded.has("reports")).toBe(true);
		expect(state.autoExpanded.has("reports")).toBe(true);
	});

	it("migrates v2 URL arrays best-effort to stable ids", () => {
		const legacy = JSON.stringify(["/workspace/reports", "/workspace/alerting"]);
		const state = loadSidebarExpansion(items, "/workspace/home", memoryStorage({ "bifrost.sidebar.expanded.v2": legacy }));
		expect([...state.expanded].sort()).toEqual(["alerting", "reports"]);
		expect([...state.manualExpanded].sort()).toEqual(["alerting", "reports"]);
	});

	it("falls back to active-path-only for the old v2 default (every parent URL)", () => {
		const parents = items.filter((item) => item.subItems?.length);
		const legacyDefault = JSON.stringify(parents.map((item) => item.url));
		const state = loadSidebarExpansion(items, "/workspace/reports/cost", memoryStorage({ "bifrost.sidebar.expanded.v2": legacyDefault }));
		expect([...state.expanded]).toEqual(["reports"]);
		expect(state.manualExpanded.size).toBe(0);
	});

	it("preserves an explicit empty v2 array as all collapsed (with active path restored by auto)", () => {
		const state = loadSidebarExpansion(items, "/workspace/home", memoryStorage({ "bifrost.sidebar.expanded.v2": "[]" }));
		expect([...state.expanded]).toEqual([]);
	});

	it("falls back to active-path-only on corrupt JSON or invalid shapes", () => {
		for (const raw of ["{not-json", JSON.stringify(["nonsense"]), JSON.stringify({ version: 3, expanded: "x" })]) {
			const state = loadSidebarExpansion(items, "/workspace/reports/cost", memoryStorage({ [SIDEBAR_EXPANDED_STORAGE_KEY]: raw }));
			expect([...state.expanded]).toEqual(["reports"]);
			expect([...state.autoExpanded]).toEqual(["reports"]);
		}
	});

	it("drops stale ids that no longer exist in the registry", () => {
		const stored = serializeExpansionState(stateOf(["reports", "ghost"], ["reports", "ghost"]));
		const state = loadSidebarExpansion(items, "/workspace/providers", memoryStorage({ [SIDEBAR_EXPANDED_STORAGE_KEY]: stored }));
		expect([...state.expanded]).toEqual(["reports"]);
		expect(state.expanded.has("ghost")).toBe(false);
	});
});

describe("sidebar auto-expansion reconciliation (N2)", () => {
	it("auto-expands the active path and collapses previously auto-expanded parents", () => {
		const initial = loadSidebarExpansion(items, "/workspace/reports/cost", memoryStorage());
		expect(initial.expanded.has("reports")).toBe(true);

		const onAlertingEvents = reconcileAutoExpansion(initial, activeParentIds(items, "/workspace/alerting/events"));
		expect(onAlertingEvents.expanded.has("reports")).toBe(false);
		expect(onAlertingEvents.expanded.has("alerting")).toBe(true);
		expect(onAlertingEvents.autoExpanded.has("alerting")).toBe(true);
	});

	it("keeps manual expansions across route changes and collapse-all", () => {
		let state = loadSidebarExpansion(items, "/workspace/reports/cost", memoryStorage());
		state = toggleExpandedState(state, "custom-pricing");
		expect(state.manualExpanded.has("custom-pricing")).toBe(true);

		state = reconcileAutoExpansion(state, activeParentIds(items, "/workspace/mcp-registry/library"));
		expect(state.expanded.has("reports")).toBe(false);
		expect(state.expanded.has("mcp-gateway")).toBe(true);
		expect(state.expanded.has("custom-pricing")).toBe(true);
		expect(state.manualExpanded.has("custom-pricing")).toBe(true);
	});

	it("preserves a manual collapse and does not force auto-expand over it", () => {
		let state = loadSidebarExpansion(items, "/workspace/reports/cost", memoryStorage());
		state = toggleExpandedState(state, "reports");
		expect(state.expanded.has("reports")).toBe(false);
		expect(state.manualCollapsed.has("reports")).toBe(true);

		const reconciled = reconcileAutoExpansion(state, activeParentIds(items, "/workspace/reports/cost"));
		expect(reconciled.expanded.has("reports")).toBe(false);
		expect(reconciled.manualCollapsed.has("reports")).toBe(true);
	});

	it("consumes all-expanded/collapsed state only for the provided filtered ids and records manual intent", () => {
		const initial = stateOf(["reports"], [], [], ["reports"]);
		const expanded = setParentsExpandedState(initial, ["reports", "alerting"], true);
		expect(expanded.expanded.has("reports")).toBe(true);
		expect(expanded.expanded.has("alerting")).toBe(true);
		expect(expanded.manualExpanded.has("reports")).toBe(true);
		expect(expanded.manualExpanded.has("alerting")).toBe(true);
		expect(expanded.autoExpanded.has("reports")).toBe(false);

		const collapsed = setParentsExpandedState(expanded, ["reports"], false);
		expect(collapsed.expanded.has("reports")).toBe(false);
		expect(collapsed.expanded.has("alerting")).toBe(true);
		expect(collapsed.manualCollapsed.has("reports")).toBe(true);
	});

	it("forces the active path open for the mobile sheet even after a manual collapse", () => {
		let state = loadSidebarExpansion(items, "/workspace/reports/cost", memoryStorage());
		state = toggleExpandedState(state, "reports");
		expect(state.expanded.has("reports")).toBe(false);

		const forced = forceExpandParentsState(state, activeParentIds(items, "/workspace/reports/cost"));
		expect(forced.expanded.has("reports")).toBe(true);
		expect(forced.manualCollapsed.has("reports")).toBe(false);
	});

	it("auto-expands search-matching parents without marking them manual", () => {
		const matches = searchMatchingParentIds(items, translate("nav.reportsCost").toLowerCase());
		expect(matches.has("reports")).toBe(true);
	});

	it("knows all expandable parents", () => {
		expect(expandableParentIds(items).sort()).toEqual(["alerting", "custom-pricing", "mcp-gateway", "reports", "system-settings"]);
	});
});

describe("active route matching & single highlight (N2)", () => {
	const activeIds = (pathname: string) => [...resolveActiveNavItemIds(items, pathname)];

	it("redirect aliases canonicalize to their destination", () => {
		expect(canonicalNavPathname("/workspace/providers/model-limits")).toBe("/workspace/model-limits");
		expect(canonicalNavPathname("/workspace/config/pricing-config")).toBe("/workspace/custom-pricing");
		expect(canonicalNavPathname("/workspace/governance/virtual-keys")).toBe("/workspace/config/api-keys");
	});

	it("does not highlight the Model Providers prefix for the model-limits redirect alias", () => {
		expect(isNavRouteActive("/workspace/providers", "/workspace/providers/model-limits")).toBe(false);
		expect(isNavRouteActive("/workspace/model-limits", "/workspace/providers/model-limits")).toBe(true);
		expect(activeIds("/workspace/providers/model-limits")).toEqual(["model-limits"]);
		// Real provider detail routes still belong to Model Providers.
		expect(activeIds("/workspace/providers/openai")).toEqual(["model-providers"]);
	});

	it("highlights only the report leaf, never the parent, for /workspace/reports/cost", () => {
		expect(isNavRouteActive("/workspace/reports", "/workspace/reports/cost")).toBe(false);
		expect(isNavRouteActive("/workspace/reports/cost", "/workspace/reports/cost")).toBe(true);
		expect(activeIds("/workspace/reports/cost")).toEqual(["report-cost"]);
		expect(activeIds("/workspace/reports")).toEqual(["reports"]);
		expect(activeIds("/workspace/reports/reconciliation/batch-1")).toEqual(["report-reconciliation"]);
	});

	it("highlights only Event center for /workspace/alerting/events (not Alert rules)", () => {
		expect(isNavRouteActive("/workspace/alerting", "/workspace/alerting/events")).toBe(false);
		expect(isNavRouteActive("/workspace/alerting", "/workspace/alerting")).toBe(true);
		expect(isNavRouteActive("/workspace/alerting/events", "/workspace/alerting/events")).toBe(true);
		expect(activeIds("/workspace/alerting/events")).toEqual(["alerting-events"]);
		expect(activeIds("/workspace/alerting/events/evt-1")).toEqual(["alerting-events"]);
		expect(activeIds("/workspace/alerting/rule-1")).toEqual(["alerting-rules"]);
	});

	it("highlights only the MCP child route (library / sessions / oauth / settings)", () => {
		expect(activeIds("/workspace/mcp-registry")).toEqual(["mcp-catalog"]);
		expect(activeIds("/workspace/mcp-registry/library")).toEqual(["mcp-library"]);
		expect(activeIds("/workspace/mcp-sessions")).toEqual(["auth-sessions"]);
		expect(activeIds("/workspace/oauth-grants")).toEqual(["oauth-grants"]);
		expect(activeIds("/workspace/mcp-settings")).toEqual(["mcp-settings"]);
		expect(isNavRouteActive("/workspace/mcp-registry", "/workspace/mcp-registry/library")).toBe(false);
	});

	it("does not highlight System Settings on Virtual Keys (/workspace/config/api-keys)", () => {
		expect(isNavRouteActive("/workspace/config", "/workspace/config/api-keys")).toBe(false);
		expect(isNavRouteActive("/workspace/config/api-keys", "/workspace/config/api-keys")).toBe(true);
		expect(activeIds("/workspace/config/api-keys")).toEqual(["virtual-keys"]);
		expect(activeIds("/workspace/config/client-settings")).toEqual(["client-settings"]);
		expect(activeIds("/workspace/config/logging")).toEqual(["logs-settings"]);
		expect(activeIds("/workspace/config")).toEqual(["client-settings"]);
	});

	it("handles custom pricing overrides, logs timeline, and team/member detail prefixes", () => {
		expect(isNavRouteActive("/workspace/custom-pricing", "/workspace/custom-pricing/overrides")).toBe(false);
		expect(activeIds("/workspace/custom-pricing")).toEqual(["custom-pricing"]);
		expect(activeIds("/workspace/custom-pricing/overrides")).toEqual(["pricing-overrides"]);

		expect(isNavRouteActive("/workspace/logs", "/workspace/logs/timeline")).toBe(false);
		expect(activeIds("/workspace/logs/timeline")).toEqual(["timeline"]);
		expect(activeIds("/workspace/logs/abc-123")).toEqual(["llm-logs"]);

		expect(activeIds("/workspace/governance/teams")).toEqual(["teams"]);
		expect(activeIds("/workspace/governance/teams/team-1")).toEqual(["teams"]);
		expect(activeIds("/workspace/governance/teams/team-1/members")).toEqual(["teams"]);
		expect(activeIds("/workspace/governance/users/user-1")).toEqual(["members"]);
		expect(isNavRouteActive("/workspace/governance/teams", "/workspace/governance/teams-old")).toBe(false);
	});

	it("handles legacy aliases for virtual keys / connectors / mcp logs / routing rules", () => {
		expect(activeIds("/workspace/governance")).toEqual(["virtual-keys"]);
		expect(activeIds("/workspace/virtual-keys")).toEqual(["virtual-keys"]);
		expect(activeIds("/workspace/logs/mcp-logs")).toEqual(["mcp-logs"]);
		expect(activeIds("/workspace/logs/connectors")).toEqual(["connectors"]);
		expect(activeIds("/workspace/providers/routing-rules")).toEqual(["routing-rules"]);
	});
});