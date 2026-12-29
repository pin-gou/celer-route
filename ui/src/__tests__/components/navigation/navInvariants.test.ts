// @vitest-environment jsdom
//
// N5 — navigation acceptance guardrails.
//
// These invariants pin the things that silently rot when a page is added,
// renamed, or moved:
//   - stable unique ids/URLs across the navigation registries;
//   - every registry i18n key exists in both en and zh-CN locales, and every
//     navigable item carries bilingual search aliases;
//   - every `/workspace/*` and `/member/*` route in the generated TanStack
//     route tree is classified as either a registered navigation entry or an
//     explicitly documented allowlist entry (detail / callback / redirect /
//     first-run / help / subroute / auth), and nothing registered is stale;
//   - pinned/recent shortcuts are views over existing navigation entries, not
//     a second source of entry ids or URLs.
//
// Existing suites already cover localStorage version/shape and query/hash
// stripping (`localNavPrefs.test.ts`), expansion v3 migration
// (`sidebarExpansion.test.ts` / `sidebarBehavior.test.tsx`), single active
// highlight, breadcrumbs, and locked search rows; this file intentionally does
// not duplicate those cases.
import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";
import { describe, expect, it } from "vitest";

import enCommon from "@/locales/en/common.json";
import enGovernance from "@/locales/en/governance-ui.json";
import zhCommon from "@/locales/zh-CN/common.json";
import zhGovernance from "@/locales/zh-CN/governance-ui.json";
import { WORKSPACE_DETAIL_BREADCRUMB_PATTERNS, resolveWorkspaceBreadcrumbs } from "@/lib/navigation/breadcrumb";
import { findRecentNavTarget } from "@/lib/navigation/localNavPrefs";
import { MEMBER_NAV_SECTIONS, resolveMemberBreadcrumbs, resolveMemberNavSections } from "@/lib/navigation/memberNav";
import {
	NAV_SECTIONS,
	PERSONAL_NAV_ITEMS,
	PERSONAL_NAV_SECTION_DEF,
	buildNavAccessContext,
	resolveNavRegistry,
	resolvePersonalNavSection,
} from "@/lib/navigation/registry";
import {
	MEMBER_ROUTE_ALLOWLIST,
	NAV_HIDDEN_SURFACES,
	NAV_ROUTE_ALLOWLIST,
	collectMemberNavUrls,
	collectRegisteredNavUrls,
} from "@/lib/navigation/routeInventory";
import { buildNavSearchEntries } from "@/lib/navigation/search";
import type { NavItemDef } from "@/lib/navigation/types";

const ROUTE_TREE_PATH = "../../../../app/routeTree.gen.ts";
// TanStack route ids are path patterns like `/workspace/providers/$id`.
const routeTreeSource = readFileSync(fileURLToPath(new URL(ROUTE_TREE_PATH, import.meta.url)), "utf8");
const routeTreeIds = [
	...new Set(Array.from(routeTreeSource.matchAll(/id:\s*'(\/(?:workspace|member)(?:\/[^']*)?)'/g), (match) => match[1])),
].sort();
const workspaceRouteIds = routeTreeIds.filter((id) => id.startsWith("/workspace"));
const memberRouteIds = routeTreeIds.filter((id) => id.startsWith("/member"));

const lookup = (dict: Record<string, unknown>, key: string): unknown =>
	key.split(".").reduce<unknown>((value, part) => {
		if (value && typeof value === "object") return (value as Record<string, unknown>)[part];
		return undefined;
	}, dict);

const expectKeyInLocales = (key: string, dicts: { name: string; dict: Record<string, unknown> }[]) => {
	expect(key.trim().length, "i18n key must not be empty").toBeGreaterThan(0);
	for (const { name, dict } of dicts) {
		const value = lookup(dict, key);
		expect(typeof value === "string" && value.trim().length > 0, `${key} missing from ${name}`).toBe(true);
	}
};

const flattenDefs = (defs: NavItemDef[]): NavItemDef[] => defs.flatMap((def) => [def, ...(def.subItems ? flattenDefs(def.subItems) : [])]);

const allWorkspaceDefs = flattenDefs([...NAV_SECTIONS.flatMap((section) => section.items), ...PERSONAL_NAV_ITEMS]);
const allSectionDefs = [...NAV_SECTIONS, PERSONAL_NAV_SECTION_DEF];
const allAccessCtx = buildNavAccessContext({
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
const translateKey = (key: string) => key;
const resolvedWorkspace = resolveNavRegistry(NAV_SECTIONS, allAccessCtx, translateKey);
const resolvedPersonal = resolvePersonalNavSection(allAccessCtx, translateKey);
const catalogEntries = buildNavSearchEntries({
	sections: resolvedWorkspace.sections,
	personalSection: resolvedPersonal,
});
const registeredNavUrls = collectRegisteredNavUrls();

describe("Navigation registry invariants (N5)", () => {
	it("keeps section ids, item ids and personal item ids stable and unique", () => {
		expect(NAV_SECTIONS.map((section) => section.id)).toEqual([
			"workspace",
			"routing",
			"observability",
			"extensions",
			"organization",
			"system",
		]);
		expect(PERSONAL_NAV_SECTION_DEF.id).toBe("personal");

		const sectionIds = allSectionDefs.map((section) => section.id);
		expect(new Set(sectionIds).size, `duplicate section id: ${sectionIds.join(", ")}`).toBe(sectionIds.length);

		const itemIds = allWorkspaceDefs.map((item) => item.id);
		const duplicates = itemIds.filter((id, index) => itemIds.indexOf(id) !== index);
		expect(duplicates, "navigation item ids must be unique across sections + personal items").toEqual([]);
	});

	it("has non-empty title/description keys that resolve in both en and zh-CN", () => {
		const commonLocales = [
			{ name: "common/en", dict: enCommon as Record<string, unknown> },
			{ name: "common/zh-CN", dict: zhCommon as Record<string, unknown> },
		];
		for (const section of allSectionDefs) {
			expect(section.titleKey).toMatch(/^nav\.sections\./);
			expectKeyInLocales(section.titleKey, commonLocales);
		}
		for (const item of allWorkspaceDefs) {
			expect(item.titleKey).toMatch(/^nav\./);
			expect(item.descriptionKey).toMatch(/^nav\.descriptions\./);
			expectKeyInLocales(item.titleKey, commonLocales);
			expectKeyInLocales(item.descriptionKey, commonLocales);
		}
		// Hidden-only surfaces remain explicitly tracked rather than silently dropped.
		const hiddenIds = allWorkspaceDefs.filter((item) => item.hidden).map((item) => item.id);
		expect(hiddenIds).toEqual(NAV_HIDDEN_SURFACES.map((surface) => surface.id));
	});

	it("gives every navigable item/section non-empty bilingual search aliases", () => {
		for (const section of allSectionDefs) {
			const aliases = section.aliases ?? [];
			expect(aliases.length, `section ${section.id} needs aliases`).toBeGreaterThan(0);
			expect(aliases.every((alias) => alias.trim().length > 0)).toBe(true);
			expect(new Set(aliases).size, `section ${section.id} has duplicate aliases`).toBe(aliases.length);
		}
		for (const item of allWorkspaceDefs) {
			if (item.hidden || item.isExternal) continue;
			const aliases = item.aliases ?? [];
			expect(aliases.length, `item ${item.id} needs aliases`).toBeGreaterThan(0);
			expect(aliases.every((alias) => alias.trim().length > 0)).toBe(true);
			expect(new Set(aliases).size, `item ${item.id} has duplicate aliases`).toBe(aliases.length);
		}
	});

	it("has exactly one navigable entry per canonical URL (shared parent/child URLs collapse into grouped labels)", () => {
		// Raw definitions may share a URL only when a collapsible parent uses the
		// same destination as its landing child; such parents render as a
		// non-clickable grouping label and are excluded from search/command rows.
		const urlsById = new Map<string, string[]>();
		for (const item of allWorkspaceDefs) {
			if (item.hidden || item.isExternal) continue;
			const ids = urlsById.get(item.url) ?? [];
			ids.push(item.id);
			urlsById.set(item.url, ids);
		}
		const duplicateDefs = Object.fromEntries([...urlsById.entries()].filter(([, ids]) => ids.length > 1));
		expect(duplicateDefs).toEqual({
			"/workspace/alerting": ["alerting", "alerting-rules"],
			"/workspace/mcp-registry": ["mcp-gateway", "mcp-catalog"],
		});

		// Resolved search/command entries are the canonical navigable rows and
		// must contain each URL exactly once (no duplicate links for a page).
		const hrefs = catalogEntries.map((entry) => entry.href);
		expect(new Set(hrefs).size, `duplicate navigable hrefs: ${hrefs.join(", ")}`).toBe(hrefs.length);
		const ids = catalogEntries.map((entry) => entry.id);
		expect(new Set(ids).size).toBe(ids.length);
		const itemIds = catalogEntries.map((entry) => entry.itemId);
		expect(new Set(itemIds).size).toBe(itemIds.length);

		// Shared-URL parents must not also be emitted as navigable rows.
		for (const parentId of ["alerting", "mcp-gateway"]) {
			expect(itemIds).not.toContain(parentId);
		}
	});

	it("treats pinned/recent shortcuts as views over existing entries (no new ids or URLs)", () => {
		const catalogItemIds = new Set(catalogEntries.map((entry) => entry.itemId));
		const catalogHrefs = new Set(catalogEntries.map((entry) => entry.href));
		for (const entry of catalogEntries) {
			// Pinned/recent storage only persists the stable item id from this map;
			// even the parent/child shared URL collapses to the deepest leaf id.
			const target = findRecentNavTarget(
				[...resolvedWorkspace.accessibleSections.flatMap((section) => section.items), ...resolvedPersonal.items],
				entry.href,
			);
			expect(target, `${entry.href} should resolve to a registered entry`).not.toBeNull();
			expect(catalogItemIds.has(target!.id), `${target!.id} must be an existing entry id`).toBe(true);
			expect(catalogHrefs.has(target!.path), `${target!.path} must be an existing canonical href`).toBe(true);
		}
		// `sidebar-pinned-group` and command-palette pinned/recent groups render
		// `catalogEntries` filtered by these ids; they do not add a second entry.
		expect(registeredNavUrls).toContain("/workspace/sessions");
	});
});

describe("Workspace route inventory completeness (N5)", () => {
	it("parses the generated route tree as the non-circular source of truth", () => {
		expect(routeTreeIds.length).toBeGreaterThan(80);
		expect(workspaceRouteIds).toContain("/workspace/providers/$id");
		expect(memberRouteIds).toContain("/member/teams/$teamId");
		for (const id of routeTreeIds) {
			expect(id).toMatch(/^\/(workspace|member)(\/|$)/);
		}
	});

	it("classifies every workspace route as registered nav or allowlisted, with no unknown entries", () => {
		const routeSet = new Set(workspaceRouteIds);
		const registered = new Set(registeredNavUrls);
		const allowlisted = new Set(NAV_ROUTE_ALLOWLIST.map((entry) => entry.pattern));

		const missing = workspaceRouteIds.filter((id) => !registered.has(id) && !allowlisted.has(id));
		expect(
			missing,
			`Unclassified workspace route(s): ${missing.join(", ")}. ` +
				"Register the page in ui/lib/navigation/registry.ts (case in NAV_SECTIONS or PERSONAL_NAV_ITEMS, " +
				"with titleKey/descriptionKey in common en/zh-CN, aliases + description) " +
				"or document it in NAV_ROUTE_ALLOWLIST (category detail|callback|redirect|first-run|help|subroute + reason).",
		).toEqual([]);

		const unknownRegistered = registeredNavUrls.filter((url) => !routeSet.has(url));
		expect(unknownRegistered, "registered nav URLs not present in routeTree.gen.ts").toEqual([]);

		const unknownAllowlisted = NAV_ROUTE_ALLOWLIST.map((entry) => entry.pattern).filter((pattern) => !routeSet.has(pattern));
		expect(unknownAllowlisted, "stale NAV_ROUTE_ALLOWLIST patterns not present in routeTree.gen.ts").toEqual([]);

		// `/workspace/config` is both the registered System Settings parent item
		// and a redirect route (bare URL redirects to client-settings); that is
		// the only intentional overlap between nav entries and the allowlist.
		const overlap = registeredNavUrls.filter((url) => allowlisted.has(url));
		expect(overlap).toEqual(["/workspace/config"]);
	});

	it("keeps the team detail page and its members subroute as detail-only allowlisted routes with breadcrumb context", () => {
		const allowlist = new Map(NAV_ROUTE_ALLOWLIST.map((entry) => [entry.pattern, entry]));
		for (const pattern of ["/workspace/governance/teams/$teamId", "/workspace/governance/teams/$teamId/members"]) {
			expect(allowlist.get(pattern)).toMatchObject({ category: "detail" });
			expect(allowlist.get(pattern)?.reason.trim().length).toBeGreaterThan(0);
			expect(WORKSPACE_DETAIL_BREADCRUMB_PATTERNS as readonly string[]).toContain(pattern);
		}
		// Only the teams list is a registered nav entry — the detail page and its
		// members subroute are contextual destinations (tab state lives in ?tab=).
		expect(registeredNavUrls).toContain("/workspace/governance/teams");
		expect(registeredNavUrls).not.toContain("/workspace/governance/teams/$teamId");
		expect(registeredNavUrls).not.toContain("/workspace/governance/teams/$teamId/members");

		const detail = resolveWorkspaceBreadcrumbs("/workspace/governance/teams/team-1");
		expect(detail?.map((crumb) => crumb.titleKey)).toEqual(["nav.sections.organization", "nav.teams", "nav.breadcrumbs.teamDetail"]);
		const members = resolveWorkspaceBreadcrumbs("/workspace/governance/teams/team-1/members");
		expect(members?.map((crumb) => crumb.titleKey)).toEqual([
			"nav.sections.organization",
			"nav.teams",
			"nav.breadcrumbs.teamDetail",
			"nav.breadcrumbs.teamMembers",
		]);
	});

	it("keeps allowlist entries deduplicated, reasoned, and pointing at real canonical routes", () => {
		const patterns = NAV_ROUTE_ALLOWLIST.map((entry) => entry.pattern);
		expect(new Set(patterns).size, "duplicate NAV_ROUTE_ALLOWLIST patterns").toBe(patterns.length);
		const categories = new Set(["detail", "callback", "redirect", "first-run", "help", "subroute"]);
		const routeSet = new Set(routeTreeIds);
		for (const entry of NAV_ROUTE_ALLOWLIST) {
			expect(categories.has(entry.category)).toBe(true);
			expect(entry.reason.trim().length, `${entry.pattern} needs a reason`).toBeGreaterThan(0);
			if (entry.category === "redirect") {
				expect(entry.canonical, `${entry.pattern} redirect needs canonical`).toBeTruthy();
				expect(routeSet.has(entry.canonical!), `${entry.canonical} canonical target must be a route`).toBe(true);
			}
		}
	});
});

describe("Member navigation & route inventory invariants (N5)", () => {
	it("keeps member nav sections/items unique with i18n labels, aliases, and stable test ids", () => {
		expect(MEMBER_NAV_SECTIONS.map((section) => section.id)).toEqual(["workspace", "access", "account"]);
		const sectionIds = MEMBER_NAV_SECTIONS.map((section) => section.id);
		expect(new Set(sectionIds).size).toBe(sectionIds.length);

		const memberLocales = [
			{ name: "governance-ui/en", dict: enGovernance as Record<string, unknown> },
			{ name: "governance-ui/zh-CN", dict: zhGovernance as Record<string, unknown> },
		];
		const itemIds = MEMBER_NAV_SECTIONS.flatMap((section) => section.items.map((item) => item.id));
		expect(new Set(itemIds).size, `duplicate member item id: ${itemIds.join(", ")}`).toBe(itemIds.length);
		const urls = MEMBER_NAV_SECTIONS.flatMap((section) => section.items.map((item) => item.url));
		expect(new Set(urls).size, `duplicate member nav URL: ${urls.join(", ")}`).toBe(urls.length);
		const testIds = MEMBER_NAV_SECTIONS.flatMap((section) => section.items.map((item) => item.testId));
		expect(new Set(testIds).size).toBe(testIds.length);

		for (const section of MEMBER_NAV_SECTIONS) {
			expectKeyInLocales(section.labelKey, memberLocales);
			const aliases = section.aliases ?? [];
			expect(aliases.length, `member section ${section.id} needs aliases`).toBeGreaterThan(0);
			expect(aliases.every((alias) => alias.trim().length > 0)).toBe(true);
			for (const item of section.items) {
				expectKeyInLocales(item.labelKey, memberLocales);
				expectKeyInLocales(item.descriptionKey, memberLocales);
				const itemAliases = item.aliases ?? [];
				expect(itemAliases.length, `member item ${item.id} needs aliases`).toBeGreaterThan(0);
				expect(itemAliases.every((alias) => alias.trim().length > 0)).toBe(true);
				expect(item.testId).toMatch(/^member-shell-nav-/);
			}
		}

		// Member breadcrumb keys (including the N4 team workspace trail) resolve in both locales.
		const sections = resolveMemberNavSections((key) => lookup(enGovernance as Record<string, unknown>, key) as string);
		expect(sections.map((section) => section.items.length)).toEqual([3, 6, 1]);
		for (const path of [...urls, "/member/teams/team-1"]) {
			const trail = resolveMemberBreadcrumbs(path);
			if (path === "/member/home") {
				expect(trail).toBeNull();
				continue;
			}
			expect(trail, `${path} should have a member breadcrumb`).not.toBeNull();
			for (const crumb of trail ?? []) expectKeyInLocales(crumb.titleKey, memberLocales);
		}
	});

	it("classifies every /member route as member nav or member allowlist with no gaps", () => {
		const routeSet = new Set(memberRouteIds);
		const registered = new Set(collectMemberNavUrls());
		const allowlisted = new Set(MEMBER_ROUTE_ALLOWLIST.map((entry) => entry.pattern));

		expect(registered.has("/member/teams"), "N4 My Teams page must be a registered member nav entry").toBe(true);
		expect(allowlisted.has("/member/teams/$teamId"), "team workspace detail must be allowlisted").toBe(true);
		expect(allowlisted.has("/member"), "member login root must be allowlisted").toBe(true);

		const missing = memberRouteIds.filter((id) => !registered.has(id) && !allowlisted.has(id));
		expect(
			missing,
			`Unclassified member route(s): ${missing.join(", ")}. ` +
				"Register the page in ui/lib/navigation/memberNav.ts (MEMBER_NAV_SECTIONS, labelKey/descriptionKey in " +
				"governance-ui en/zh-CN, testId, aliases) or document it in MEMBER_ROUTE_ALLOWLIST (category auth|detail + reason).",
		).toEqual([]);

		const unknownRegistered = collectMemberNavUrls().filter((url) => !routeSet.has(url));
		expect(unknownRegistered, "member nav URLs not present in routeTree.gen.ts").toEqual([]);
		const unknownAllowlisted = MEMBER_ROUTE_ALLOWLIST.map((entry) => entry.pattern).filter((pattern) => !routeSet.has(pattern));
		expect(unknownAllowlisted, "stale MEMBER_ROUTE_ALLOWLIST patterns not present in routeTree.gen.ts").toEqual([]);

		const patterns = MEMBER_ROUTE_ALLOWLIST.map((entry) => entry.pattern);
		expect(new Set(patterns).size).toBe(patterns.length);
		for (const entry of MEMBER_ROUTE_ALLOWLIST) {
			expect(["auth", "detail"]).toContain(entry.category);
			expect(entry.reason.trim().length).toBeGreaterThan(0);
		}
	});
});