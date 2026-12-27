// @vitest-environment jsdom
//
// N3 — local-only pinned/recent navigation preferences and recent-visit
// matching (no query/hash/token persistence, bounded + fault tolerant).
import { describe, expect, it } from "vitest";

import {
	MAX_PINNED_NAV_ITEMS,
	MAX_RECENT_NAV_ITEMS,
	NAV_PREFS_STORAGE_KEY,
	findRecentNavTarget,
	loadNavLocalPrefs,
	parseNavLocalPrefs,
	recordRecentNavEntry,
	saveNavLocalPrefs,
	serializeNavLocalPrefs,
	sanitizeNavPath,
	togglePinnedNavId,
	type NavLocalPrefs,
	type NavPrefsWritableStorageLike,
} from "@/lib/navigation/localNavPrefs";
import { NAV_SECTIONS, buildNavAccessContext, resolveNavRegistry, resolvePersonalNavSection } from "@/lib/navigation/registry";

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

const memoryStorage = (initial: Record<string, string> = {}): NavPrefsWritableStorageLike & { dump(): Record<string, string> } => {
	const map = new Map(Object.entries(initial));
	return {
		getItem: (key) => map.get(key) ?? null,
		setItem: (key, value) => {
			map.set(key, value);
		},
		dump: () => Object.fromEntries(map.entries()),
	};
};

describe("local navigation preferences (N3)", () => {
	it("roundtrips versioned pinned ids and recent entries through localStorage key", () => {
		const storage = memoryStorage();
		const prefs = { pinned: ["llm-logs", "virtual-keys"], recent: [{ id: "dashboard", path: "/workspace/dashboard", visitedAt: 1000 }] };
		expect(saveNavLocalPrefs(prefs, storage)).toBe(true);
		const raw = storage.dump()[NAV_PREFS_STORAGE_KEY];
		expect(JSON.parse(raw)).toEqual({
			version: 1,
			pinned: ["llm-logs", "virtual-keys"],
			recent: [{ id: "dashboard", path: "/workspace/dashboard", visitedAt: 1000 }],
		});
		expect(loadNavLocalPrefs(storage)).toEqual(prefs);
	});

	it("records recent visits by stable id, dedupes, caps at 8, and strips query/hash", () => {
		let prefs: NavLocalPrefs = { pinned: [], recent: [] };
		prefs = recordRecentNavEntry(prefs, { id: "llm-logs", path: "/workspace/logs?period=24h#token=secret", visitedAt: 10 });
		expect(prefs.recent).toEqual([{ id: "llm-logs", path: "/workspace/logs", visitedAt: 10 }]);
		expect(serializeNavLocalPrefs(prefs)).not.toContain("period");
		expect(serializeNavLocalPrefs(prefs)).not.toContain("token");
		expect(serializeNavLocalPrefs(prefs)).not.toContain("#");

		// Re-visiting moves the id to the front rather than duplicating it.
		prefs = recordRecentNavEntry(prefs, { id: "dashboard", path: "/workspace/dashboard", visitedAt: 20 });
		prefs = recordRecentNavEntry(prefs, { id: "llm-logs", path: "/workspace/logs?tab=2#hash", visitedAt: 30 });
		expect(prefs.recent.map((entry) => entry.id)).toEqual(["llm-logs", "dashboard"]);

		for (let i = 0; i < MAX_RECENT_NAV_ITEMS + 4; i++) {
			prefs = recordRecentNavEntry(prefs, { id: `item-${i}`, path: `/workspace/item-${i}`, visitedAt: 100 + i });
		}
		expect(prefs.recent).toHaveLength(MAX_RECENT_NAV_ITEMS);
		expect(new Set(prefs.recent.map((entry) => entry.id)).size).toBe(MAX_RECENT_NAV_ITEMS);
		expect(prefs.recent[0].id).toBe("item-11");
	});

	it("ignores invalid ids/paths and strips sensitive query/hash on load", () => {
		expect(sanitizeNavPath("/workspace/logs?x=1#y")).toBe("/workspace/logs");
		expect(sanitizeNavPath("https://evil.example/x")).toBe("");
		expect(sanitizeNavPath("relative/path")).toBe("");
		expect(recordRecentNavEntry({ pinned: [], recent: [] }, { id: "../bad id", path: "/workspace/logs" }).recent).toEqual([]);
		expect(recordRecentNavEntry({ pinned: [], recent: [] }, { id: "llm-logs", path: "https://evil.example" }).recent).toEqual([]);

		const loaded = parseNavLocalPrefs(
			JSON.stringify({
				version: 1,
				pinned: ["llm-logs", "llm-logs", "../bad"],
				recent: [{ id: "llm-logs", path: "/workspace/logs?api_key=secret#hash", visitedAt: 5 }],
			}),
		);
		expect(loaded).toEqual({
			pinned: ["llm-logs"],
			recent: [{ id: "llm-logs", path: "/workspace/logs", visitedAt: 5 }],
		});
	});

	it("toggles pins, prevents duplicates and caps the pinned list", () => {
		let prefs: NavLocalPrefs = { pinned: [], recent: [] };
		prefs = togglePinnedNavId(prefs, "llm-logs");
		expect(prefs.pinned).toEqual(["llm-logs"]);
		prefs = togglePinnedNavId(prefs, "llm-logs");
		expect(prefs.pinned).toEqual([]);
		for (let i = 0; i < MAX_PINNED_NAV_ITEMS + 3; i++) {
			prefs = togglePinnedNavId(prefs, `item-${i}`);
		}
		expect(prefs.pinned).toHaveLength(MAX_PINNED_NAV_ITEMS);
		expect(new Set(prefs.pinned).size).toBe(MAX_PINNED_NAV_ITEMS);
		expect(prefs.pinned[0]).toBe(`item-${MAX_PINNED_NAV_ITEMS + 2}`);
	});

	it("degrades safely on corrupt JSON, wrong versions and unavailable storage", () => {
		expect(parseNavLocalPrefs("{bad-json")).toBeNull();
		expect(parseNavLocalPrefs(JSON.stringify({ version: 2, pinned: ["llm-logs"], recent: [] }))).toBeNull();
		expect(parseNavLocalPrefs(JSON.stringify({ version: 1, pinned: "nope", recent: {} }))).toEqual({ pinned: [], recent: [] });

		const corrupt = memoryStorage({ [NAV_PREFS_STORAGE_KEY]: "{bad-json" });
		expect(loadNavLocalPrefs(corrupt)).toEqual({ pinned: [], recent: [] });

		const throwingRead: NavPrefsWritableStorageLike = {
			getItem: () => {
				throw new Error("denied");
			},
			setItem: () => {
				throw new Error("denied");
			},
		};
		expect(loadNavLocalPrefs(throwingRead)).toEqual({ pinned: [], recent: [] });
		expect(saveNavLocalPrefs({ pinned: ["llm-logs"], recent: [] }, throwingRead)).toBe(false);
		expect(loadNavLocalPrefs(null)).toEqual({ pinned: [], recent: [] });
		expect(saveNavLocalPrefs({ pinned: ["llm-logs"], recent: [] }, null)).toBe(false);
	});

	it("resolves exact registered nav item ids/paths and excludes detail/auth/allowlist routes", () => {
		const ctx = allAccessCtx();
		const translate = (key: string) => key;
		const resolved = resolveNavRegistry(NAV_SECTIONS, ctx, translate);
		const personal = resolvePersonalNavSection(ctx, translate);
		const items = [...resolved.accessibleSections.flatMap((section) => section.items), ...personal.items];

		expect(findRecentNavTarget(items, "/workspace/logs?period=24h#token=abc")).toEqual({
			id: "llm-logs",
			path: "/workspace/logs",
		});
		expect(findRecentNavTarget(items, "/workspace/sessions")).toEqual({
			id: "account-security",
			path: "/workspace/sessions",
		});
		expect(findRecentNavTarget(items, "/workspace/providers/model-limits")).toEqual({
			id: "model-limits",
			path: "/workspace/model-limits",
		});
		expect(findRecentNavTarget(items, "/workspace/alerting")).toEqual({
			id: "alerting-rules",
			path: "/workspace/alerting",
		});
		expect(findRecentNavTarget(items, "/workspace/config")).toEqual({
			id: "client-settings",
			path: "/workspace/config/client-settings",
		});

		// Deep links / detail pages / auth / allowlisted first-run routes are never recorded.
		for (const pathname of [
			"/login",
			"/invite/some-token",
			"/workspace/providers/openai",
			"/workspace/logs/abc",
			"/workspace/governance/teams/team-1/members",
			"/workspace/onboarding",
			"/workspace/docs",
			"/workspace/mcp-sessions/auth",
		]) {
			expect(findRecentNavTarget(items, pathname), `${pathname} should not be recorded`).toBeNull();
		}
	});
});