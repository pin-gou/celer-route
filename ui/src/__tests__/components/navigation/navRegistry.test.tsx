// @vitest-environment jsdom
//
// N1 — Navigation registry / IA closure.
import { renderHook } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";

const mockUseGetCoreConfigQuery = vi.fn();

vi.mock("react-i18next", () => ({
	useTranslation: () => ({
		t: (key: string) => key,
	}),
}));

vi.mock("@/lib/rbac", () => ({
	RbacOperation: { View: "view" },
	RbacResource: new Proxy({}, { get: (_target, prop) => String(prop) }),
	useRbac: () => true,
}));

vi.mock("@/lib/store", () => ({
	useGetCoreConfigQuery: () => mockUseGetCoreConfigQuery(),
}));

import { useNavItems } from "@/hooks/useNavItems";
import { NAV_SECTIONS } from "@/lib/navigation/registry";
import { NAV_ROUTE_ALLOWLIST, collectRegisteredNavUrls } from "@/lib/navigation/routeInventory";
import { sidebarItemMatches, normalizeSearchText } from "@/lib/navigation/search";
import type { SidebarItem } from "@/lib/navigation/types";

const flatten = (items: SidebarItem[]): SidebarItem[] => items.flatMap((item) => [item, ...(item.subItems ? flatten(item.subItems) : [])]);

describe("Navigation registry (N1)", () => {
	beforeEach(() => {
		mockUseGetCoreConfigQuery.mockReturnValue({ data: { is_db_connected: true } });
	});

	it("defines top-level sections with stable ids and i18n title keys", () => {
		expect(NAV_SECTIONS.map((section) => section.id)).toEqual([
			"workspace",
			"routing",
			"observability",
			"extensions",
			"organization",
			"system",
		]);
		for (const section of NAV_SECTIONS) {
			expect(section.titleKey.startsWith("nav.sections.")).toBe(true);
		}
	});

	it("uses stable unique ids and i18n keys for every item, with no hardcoded descriptions", () => {
		const all = flatten(NAV_SECTIONS.flatMap((section) => resolveDefs(section.items)));
		const ids = all.map((item) => item.id);
		expect(new Set(ids).size).toBe(ids.length);
		for (const item of all) {
			expect(item.titleKey).toMatch(/^nav\./);
			expect(item.descriptionKey).toMatch(/^nav\.descriptions\./);
		}
	});

	it("collapses duplicate entries: one Reports, one Alerting, one Virtual Keys canonical URL", () => {
		const { result } = renderHook(() => useNavItems());
		const topLevel = result.current.items;

		const reports = topLevel.filter((item) => item.url === "/workspace/reports");
		expect(reports).toHaveLength(1);
		expect(reports[0].subItems?.map((sub) => sub.url)).toEqual([
			"/workspace/reports/cost",
			"/workspace/reports/cache-savings",
			"/workspace/reports/budget-forecast",
			"/workspace/reports/idle-keys",
			"/workspace/reports/reconciliation",
			"/workspace/reports/standard-prices",
			"/workspace/reports/gateway-delta",
		]);

		expect(topLevel.filter((item) => item.url === "/workspace/alerting")).toHaveLength(1);

		const all = flatten(result.current.items);
		const virtualKeys = all.filter(
			(item) =>
				item.titleKey === "nav.virtualKeys" ||
				item.url === "/workspace/config/api-keys" ||
				item.url === "/workspace/governance" ||
				item.url === "/workspace/virtual-keys" ||
				item.url === "/workspace/governance/virtual-keys",
		);
		expect(virtualKeys.map((item) => item.url)).toEqual(["/workspace/config/api-keys"]);
	});

	it("exposes implemented previously-hidden pages (MCP gateway suite, webhooks, prompt/skills repos, caching, model limits)", () => {
		const { result } = renderHook(() => useNavItems());
		const accessible = flatten(result.current.accessibleSections.flatMap((section) => section.items));
		const urls = new Set(accessible.map((item) => item.url));

		for (const url of [
			"/workspace/mcp-registry",
			"/workspace/mcp-registry/library",
			"/workspace/mcp-sessions",
			"/workspace/oauth-grants",
			"/workspace/mcp-settings",
			"/workspace/webhooks",
			"/workspace/prompt-repo",
			"/workspace/skills-repo",
			"/workspace/mcp-logs",
			"/workspace/observability",
			"/workspace/model-limits",
			"/workspace/config/caching",
			"/workspace/custom-pricing",
			"/workspace/custom-pricing/overrides",
			"/workspace/config/observability",
			"/workspace/config/feature-flags",
		]) {
			expect(urls.has(url), `${url} should be accessible in navigation`).toBe(true);
		}

		// Alias URLs are redirects, not duplicate nav entries.
		for (const url of [
			"/workspace/config/pricing-config",
			"/workspace/config/mcp-gateway",
			"/workspace/providers/model-limits",
			"/workspace/providers/routing-rules",
			"/workspace/logs/connectors",
		]) {
			expect(urls.has(url)).toBe(false);
		}
	});

	it("keeps DB-dependent entries gated by is_db_connected", () => {
		mockUseGetCoreConfigQuery.mockReturnValue({ data: { is_db_connected: false } });
		const { result } = renderHook(() => useNavItems());
		const all = flatten(result.current.accessibleSections.flatMap((section) => section.items));
		const byUrl = new Map(all.map((item) => [item.url, item]));

		// DB-dependent pages stay in the tree as disabled entries (existing
		// behavior: don't silently drop pages, but block navigation) while
		// non-DB pages remain accessible.
		for (const url of [
			"/workspace/reports",
			"/workspace/alerting",
			"/workspace/governance/users",
			"/workspace/governance/teams",
			"/workspace/audit",
			"/workspace/prompt-repo",
			"/workspace/skills-repo",
		]) {
			expect(byUrl.get(url)?.hasAccess, `${url} should be disabled when DB is disconnected`).toBe(false);
		}
		expect(byUrl.get("/workspace/mcp-registry")?.hasAccess).toBe(true);
		expect(byUrl.get("/workspace/webhooks")?.hasAccess).toBe(true);
	});

	it("moves personal Security & sessions into the account menu while keeping deep links registered", () => {
		const { result } = renderHook(() => useNavItems());
		const allMainUrls = flatten(result.current.accessibleSections.flatMap((section) => section.items)).map((item) => item.url);
		expect(allMainUrls).not.toContain("/workspace/sessions");
		expect(result.current.personalItems.map((item) => item.id)).toEqual(["account-security"]);
		expect(result.current.personalItems[0].url).toBe("/workspace/sessions");

		const registered = new Set(collectRegisteredNavUrls());
		expect(registered.has("/workspace/sessions")).toBe(true);
	});

	it("uses admin_access.permissions to role-hide surfaces from the accessible tree", () => {
		mockUseGetCoreConfigQuery.mockReturnValue({
			data: { is_db_connected: true, admin_access: { permissions: ["observability:read"] } },
		});
		const { result } = renderHook(() => useNavItems());
		const urls = new Set(flatten(result.current.accessibleSections.flatMap((section) => section.items)).map((item) => item.url));

		// Observability family allowed by permission; infrastructure/governance/
		// finance/users/etc role-hidden surfaces are filtered out entirely.
		expect(urls.has("/workspace/dashboard")).toBe(true);
		expect(urls.has("/workspace/reports")).toBe(false);
		expect(urls.has("/workspace/providers")).toBe(false);
		expect(urls.has("/workspace/mcp-registry")).toBe(false);
		expect(urls.has("/workspace/governance/users")).toBe(false);
	});

	it("exposes description through i18n key and searches aliases moved into the registry", () => {
		const { result } = renderHook(() => useNavItems());
		const perf = flatten(result.current.items).find((item) => item.url === "/workspace/config/performance-tuning");
		expect(perf?.descriptionKey).toBe("nav.descriptions.performanceTuning");
		expect(perf?.description).toBe("nav.descriptions.performanceTuning");
		expect(sidebarItemMatches(perf!, normalizeSearchText("性能"))).toBe(true);
	});

	it("accounts for alias routes in the route allowlist and derives registered URLs from the registry", () => {
		const allowlisted = new Set(NAV_ROUTE_ALLOWLIST.map((entry) => entry.pattern));
		for (const alias of [
			"/workspace/config/pricing-config",
			"/workspace/config/mcp-gateway",
			"/workspace/providers/model-limits",
			"/workspace/providers/routing-rules",
			"/workspace/logs/connectors",
			"/workspace/governance",
			"/workspace/virtual-keys",
			"/workspace/governance/virtual-keys",
			"/workspace/onboarding",
			"/workspace/docs",
		]) {
			expect(allowlisted.has(alias), `${alias} should be documented in the route allowlist`).toBe(true);
		}

		const registered = new Set(collectRegisteredNavUrls());
		expect(registered.has("/workspace/config/api-keys")).toBe(true);
		expect(registered.has("/workspace/config/pricing-config")).toBe(false);
	});
});

// Convert registry definitions into the minimal shape used for id/key checks.
function resolveDefs(items: (typeof NAV_SECTIONS)[number]["items"]): SidebarItem[] {
	return items.map((def) => ({
		id: def.id,
		titleKey: def.titleKey,
		descriptionKey: def.descriptionKey,
		title: def.titleKey,
		description: def.descriptionKey,
		url: def.url,
		icon: def.icon,
		aliases: def.aliases,
		hasAccess: true,
		sectionId: "test",
		hidden: def.hidden,
		subItems: def.subItems ? resolveDefs(def.subItems) : undefined,
	}));
}