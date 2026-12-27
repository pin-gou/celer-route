// @vitest-environment jsdom
//
// N3 — unified navigation search matcher, bilingual aliases, ranking and
// locked/no-permission semantics.
import { describe, expect, it } from "vitest";

import enCommon from "@/locales/en/common.json";
import zhCommon from "@/locales/zh-CN/common.json";
import {
	buildNavSearchEntries,
	groupNavSearchEntries,
	normalizeSearchText,
	searchNavEntries,
	sidebarItemMatches,
} from "@/lib/navigation/search";
import { NAV_SECTIONS, buildNavAccessContext, resolveNavRegistry, resolvePersonalNavSection } from "@/lib/navigation/registry";
import { NAV_ROUTE_ALLOWLIST } from "@/lib/navigation/routeInventory";
import type { SidebarItem, SidebarSection } from "@/lib/navigation/types";

const allAccessInput = {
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
	adminPermissions: null as string[] | null,
};

const allAccessCtx = () => buildNavAccessContext(allAccessInput);

const lookup = (dict: Record<string, unknown>, key: string): string => {
	const value = key.split(".").reduce<unknown>((acc, part) => {
		if (acc && typeof acc === "object") return (acc as Record<string, unknown>)[part];
		return undefined;
	}, dict);
	return typeof value === "string" ? value : key;
};

const translateFor = (dict: Record<string, unknown>) => (key: string) => lookup(dict, key);

function resolveFor(dict: Record<string, unknown>, ctx = allAccessCtx()) {
	const enTranslate = translateFor(dict);
	const resolved = resolveNavRegistry(NAV_SECTIONS, ctx, enTranslate);
	const personalSection = resolvePersonalNavSection(ctx, enTranslate);
	return {
		sections: resolved.sections,
		accessibleSections: resolved.accessibleSections,
		personalItems: personalSection.items,
		personalSection,
	};
}

function entriesFor(dict: Record<string, unknown>, ctx = allAccessCtx()) {
	const resolved = resolveFor(dict, ctx);
	return buildNavSearchEntries(resolved);
}

const entryUrls = (entries: ReturnType<typeof searchNavEntries>) => entries.map((entry) => entry.item.url);

const keywordMatrix: { query: string; expectUrls: string[] }[] = [
	{ query: "邀请", expectUrls: ["/workspace/governance/users", "/workspace/governance/teams"] },
	{ query: "invite", expectUrls: ["/workspace/governance/users", "/workspace/governance/teams"] },
	{ query: "邀请管理", expectUrls: ["/workspace/governance/users", "/workspace/governance/teams"] },
	{ query: "密码重置", expectUrls: ["/workspace/governance/users"] },
	{ query: "团队", expectUrls: ["/workspace/governance/teams"] },
	{ query: "team", expectUrls: ["/workspace/governance/teams"] },
	{ query: "成员", expectUrls: ["/workspace/governance/users"] },
	{ query: "member", expectUrls: ["/workspace/governance/users"] },
	{ query: "权限", expectUrls: ["/workspace/config/security"] },
	{ query: "角色", expectUrls: ["/workspace/config/security", "/workspace/admin-users"] },
	{ query: "owner", expectUrls: ["/workspace/governance/teams"] },
	{ query: "admin", expectUrls: ["/workspace/admin-users", "/workspace/governance/teams"] },
	{ query: "申请", expectUrls: ["/workspace/governance/key-requests"] },
	{ query: "审批", expectUrls: ["/workspace/governance/key-requests"] },
	{ query: "key request", expectUrls: ["/workspace/governance/key-requests"] },
	{ query: "虚拟密钥", expectUrls: ["/workspace/config/api-keys"] },
	{ query: "密钥", expectUrls: ["/workspace/config/api-keys"] },
	{ query: "API key", expectUrls: ["/workspace/config/api-keys"] },
	{ query: "vk", expectUrls: ["/workspace/config/api-keys"] },
	{ query: "模型", expectUrls: ["/workspace/providers"] },
	{ query: "提供商", expectUrls: ["/workspace/providers"] },
	{ query: "provider", expectUrls: ["/workspace/providers"] },
	{ query: "模型目录", expectUrls: ["/workspace/model-catalog"] },
	{ query: "catalog", expectUrls: ["/workspace/model-catalog"] },
	{ query: "模型限额", expectUrls: ["/workspace/model-limits"] },
	{ query: "自定义定价", expectUrls: ["/workspace/custom-pricing"] },
	{ query: "价格", expectUrls: ["/workspace/custom-pricing"] },
	{ query: "路由", expectUrls: ["/workspace/routing-rules"] },
	{ query: "复杂度", expectUrls: ["/workspace/complexity-router"] },
	{ query: "日志", expectUrls: ["/workspace/logs"] },
	{ query: "log", expectUrls: ["/workspace/logs"] },
	{ query: "时间线", expectUrls: ["/workspace/logs/timeline"] },
	{ query: "timeline", expectUrls: ["/workspace/logs/timeline"] },
	{ query: "瀑布", expectUrls: ["/workspace/logs/timeline"] },
	{ query: "MCP", expectUrls: ["/workspace/mcp-registry"] },
	{ query: "MCP 网关", expectUrls: ["/workspace/mcp-registry"] },
	{ query: "MCP 目录", expectUrls: ["/workspace/mcp-registry"] },
	{ query: "库", expectUrls: ["/workspace/mcp-registry/library"] },
	{ query: "认证会话", expectUrls: ["/workspace/mcp-sessions"] },
	{ query: "OAuth 授权", expectUrls: ["/workspace/oauth-grants"] },
	{ query: "MCP 设置", expectUrls: ["/workspace/mcp-settings"] },
	{ query: "插件", expectUrls: ["/workspace/plugins"] },
	{ query: "plugin", expectUrls: ["/workspace/plugins"] },
	{ query: "webhook", expectUrls: ["/workspace/webhooks"] },
	{ query: "提示词", expectUrls: ["/workspace/prompt-repo"] },
	{ query: "prompt", expectUrls: ["/workspace/prompt-repo"] },
	{ query: "技能", expectUrls: ["/workspace/skills-repo"] },
	{ query: "skill", expectUrls: ["/workspace/skills-repo"] },
	{ query: "报表", expectUrls: ["/workspace/reports"] },
	{ query: "成本", expectUrls: ["/workspace/reports/cost"] },
	{ query: "缓存节省", expectUrls: ["/workspace/reports/cache-savings"] },
	{ query: "预算", expectUrls: ["/workspace/reports/budget-forecast", "/workspace/model-limits"] },
	{ query: "闲置", expectUrls: ["/workspace/reports/idle-keys"] },
	{ query: "对账", expectUrls: ["/workspace/reports/reconciliation"] },
	{ query: "标准价", expectUrls: ["/workspace/reports/standard-prices"] },
	{ query: "网关损益", expectUrls: ["/workspace/reports/gateway-delta"] },
	{ query: "告警", expectUrls: ["/workspace/alerting"] },
	{ query: "alert", expectUrls: ["/workspace/alerting"] },
	{ query: "事件", expectUrls: ["/workspace/alerting/events"] },
	{ query: "审计", expectUrls: ["/workspace/audit"] },
	{ query: "audit", expectUrls: ["/workspace/audit"] },
	{ query: "管理员", expectUrls: ["/workspace/admin-users"] },
	{ query: "安全会话", expectUrls: ["/workspace/sessions"] },
	{ query: "2FA", expectUrls: ["/workspace/sessions"] },
	{ query: "totp", expectUrls: ["/workspace/sessions"] },
	{ query: "session", expectUrls: ["/workspace/sessions"] },
	{ query: "通知通道", expectUrls: ["/workspace/config/notifications"] },
	{ query: "SMTP", expectUrls: ["/workspace/config/notifications"] },
	{ query: "slack", expectUrls: ["/workspace/config/notifications"] },
	{ query: "日志设置", expectUrls: ["/workspace/config/logging"] },
	{ query: "性能", expectUrls: ["/workspace/config/performance-tuning"] },
	{ query: "缓存设置", expectUrls: ["/workspace/config/caching"] },
	{ query: "可观测性配置", expectUrls: ["/workspace/config/observability"] },
	{ query: "功能开关", expectUrls: ["/workspace/config/feature-flags"] },
	{ query: "客户端", expectUrls: ["/workspace/config/client-settings"] },
	{ query: "兼容性", expectUrls: ["/workspace/config/compatibility"] },
	{ query: "系统设置", expectUrls: ["/workspace/config"] },
	{ query: "开始", expectUrls: ["/workspace/home"] },
	{ query: "首页", expectUrls: ["/workspace/home"] },
	{ query: "onboarding", expectUrls: ["/workspace/home"] },
	{ query: "docs", expectUrls: ["/workspace/home"] },
];

describe("Navigation search aliases & bilingual matching (N3)", () => {
	it("matches every required keyword matrix entry in both English and Chinese UI locales", () => {
		for (const dict of [enCommon as Record<string, unknown>, zhCommon as Record<string, unknown>]) {
			const entries = entriesFor(dict);
			for (const { query, expectUrls } of keywordMatrix) {
				const urls = entryUrls(searchNavEntries(entries, query));
				for (const url of expectUrls) {
					expect(urls, `${query} should hit ${url}`).toContain(url);
				}
			}
		}
	});

	it("searches all registered main pages + personal items without indexing deep links", () => {
		const entries = entriesFor(enCommon as Record<string, unknown>);
		const urls = new Set(entries.map((entry) => entry.item.url));
		for (const url of [
			"/workspace/mcp-registry",
			"/workspace/mcp-registry/library",
			"/workspace/mcp-sessions",
			"/workspace/oauth-grants",
			"/workspace/mcp-settings",
			"/workspace/mcp-logs",
			"/workspace/webhooks",
			"/workspace/prompt-repo",
			"/workspace/skills-repo",
			"/workspace/model-limits",
			"/workspace/custom-pricing",
			"/workspace/custom-pricing/overrides",
			"/workspace/config/caching",
			"/workspace/config/observability",
			"/workspace/config/feature-flags",
			"/workspace/sessions",
		]) {
			expect(urls.has(url), `${url} should be searchable`).toBe(true);
		}
		// Detail/first-run/help allowlist entries are intentionally not nav rows.
		const allowlistOnly = NAV_ROUTE_ALLOWLIST.filter((entry) => ["detail", "callback", "first-run", "help"].includes(entry.category)).map(
			(entry) => entry.pattern,
		);
		for (const pattern of allowlistOnly) {
			expect(urls.has(pattern), `${pattern} should not be a search row`).toBe(false);
		}
	});

	it("supports multi-keyword AND matching, case-insensitivity and trimming", () => {
		const entries = entriesFor(enCommon as Record<string, unknown>);
		const combined = searchNavEntries(entries, "  TEAM   INVITE ");
		expect(entryUrls(combined)).toContain("/workspace/governance/teams");
		expect(searchNavEntries(entries, "team definitely-no-such")).toEqual([]);
		expect(entryUrls(searchNavEntries(entries, "API KEY"))).toContain("/workspace/config/api-keys");
		expect(entryUrls(searchNavEntries(entries, "MCP 目录"))).toContain("/workspace/mcp-registry");
		expect(searchNavEntries(entries, "zzzz-no-such-page")).toEqual([]);
	});

	it("ranks title hits over alias/description hits and prefix hits over mid-string hits", () => {
		const makeItem = (id: string, title: string, aliases: string[], description = ""): SidebarItem => ({
			id,
			titleKey: `nav.${id}`,
			descriptionKey: `nav.descriptions.${id}`,
			title,
			description,
			url: `/workspace/${id}`,
			icon: () => null,
			aliases,
			hasAccess: true,
			sectionId: "test",
		});
		const section: SidebarSection = {
			id: "test",
			titleKey: "nav.sections.test",
			title: "Test",
			aliases: [],
			items: [
				makeItem("alias-hit", "Something Else", ["alpha"], "unrelated"),
				makeItem("mid-title", "Beta Alpha", [], "unrelated"),
				makeItem("prefix-title", "Alpha Beta", [], "unrelated"),
				makeItem("description-hit", "Other", [], "alpha in description"),
			],
		};
		const entries = buildNavSearchEntries({ sections: [section] });
		const results = searchNavEntries(entries, "alpha");
		expect(results.map((entry) => entry.itemId)).toEqual(["prefix-title", "mid-title", "alias-hit", "description-hit"]);

		// Equal scores keep registry order stable.
		const tieSection: SidebarSection = {
			id: "tie",
			titleKey: "nav.sections.tie",
			title: "Tie",
			aliases: [],
			items: [makeItem("first", "Same", []), makeItem("second", "Same", [])],
		};
		const tieEntries = buildNavSearchEntries({ sections: [tieSection] });
		expect(searchNavEntries(tieEntries, "same").map((entry) => entry.itemId)).toEqual(["first", "second"]);
	});

	it("keeps the backwards-compatible sidebar matcher aligned with the shared rules", () => {
		const item = {
			title: "Performance Tuning",
			description: "Pool tuning",
			url: "/workspace/config/performance-tuning",
			aliases: ["性能", "perf"],
		};
		expect(sidebarItemMatches(item, normalizeSearchText("  性能  "))).toBe(true);
		expect(sidebarItemMatches(item, normalizeSearchText("PERF tuning"))).toBe(true);
		expect(sidebarItemMatches(item, normalizeSearchText("perf nope"))).toBe(false);
	});

	it("returns accessible entries on an empty query and hides locked rows", () => {
		const ctx = buildNavAccessContext({
			...allAccessInput,
			adminPermissions: ["finance:read"],
		});
		const entries = entriesFor(enCommon as Record<string, unknown>, ctx);
		const empty = searchNavEntries(entries, "");
		expect(empty.length).toBeGreaterThan(0);
		expect(empty.every((entry) => !entry.locked)).toBe(true);
		expect(empty.some((entry) => entry.item.url === "/workspace/providers")).toBe(false);
		expect(empty.some((entry) => entry.item.url === "/workspace/reports/standard-prices")).toBe(true);
	});

	it("shows locked matches after accessible matches and groups locked rows afterwards", () => {
		const ctx = buildNavAccessContext({
			...allAccessInput,
			adminPermissions: ["finance:read"],
		});
		const entries = entriesFor(enCommon as Record<string, unknown>, ctx);
		// "provider" is role-hidden for a finance-only role, so it is locked.
		const providerResults = searchNavEntries(entries, "provider");
		const lockedProvider = providerResults.find((entry) => entry.item.url === "/workspace/providers");
		expect(lockedProvider?.locked).toBe(true);
		expect(lockedProvider?.item.roleHidden).toBe(true);
		expect(providerResults.findIndex((entry) => entry.locked)).toBeGreaterThanOrEqual(0);
		if (providerResults.some((entry) => !entry.locked)) {
			const firstLockedIndex = providerResults.findIndex((entry) => entry.locked);
			const lastUnlockedIndex = providerResults.map((entry) => entry.locked).lastIndexOf(false);
			expect(firstLockedIndex).toBeGreaterThan(lastUnlockedIndex);
		}

		// "reports" authorized for finance; matches role-hidden rows too where relevant.
		const modelResults = searchNavEntries(entries, "模型提供商");
		const lockedModel = modelResults.find((entry) => entry.item.url === "/workspace/providers");
		expect(lockedModel?.locked).toBe(true);

		const groups = groupNavSearchEntries(searchNavEntries(entries, "模型"));
		const firstLockedGroup = groups.findIndex((group) => group.locked);
		if (firstLockedGroup >= 0) {
			const lastOpenGroup = groups.map((group) => group.locked).lastIndexOf(false);
			expect(firstLockedGroup).toBeGreaterThan(lastOpenGroup);
			expect(groups.slice(firstLockedGroup).every((group) => group.locked)).toBe(true);
		}
	});

	it("surfaces RBAC-denied in-scope rows as locked (e.g. missing logs permission)", () => {
		const ctx = buildNavAccessContext({ ...allAccessInput, logs: false });
		const entries = entriesFor(enCommon as Record<string, unknown>, ctx);
		const results = searchNavEntries(entries, "timeline");
		const timeline = results.find((entry) => entry.item.url === "/workspace/logs/timeline");
		expect(timeline?.locked).toBe(true);
		expect(searchNavEntries(entries, "").some((entry) => entry.item.url === "/workspace/logs/timeline")).toBe(false);
	});
});