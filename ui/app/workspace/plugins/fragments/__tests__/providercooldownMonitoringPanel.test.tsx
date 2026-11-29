// @vitest-environment jsdom

import { describe, it, expect, vi, beforeEach } from "vitest";
import { render, screen, fireEvent } from "@testing-library/react";
import { MonitoringPanel } from "../providercooldownFragment";

const mocks = vi.hoisted(() => ({
	unfreeze: vi.fn(),
	stateData: [
		{ provider: "openai", keyId: "key-abc-123", keyName: "prod-openai-key", expireAt: "2026-08-15T18:00:00Z", reason: "rate_limit" },
		{ provider: "anthropic", keyId: "key-def-456", keyName: "prod-anthropic-key", expireAt: "2026-08-15T18:30:00Z", reason: "quota" },
	] as Array<{ provider: string; keyId: string; keyName?: string; expireAt: string; reason: string }>,
	statsData: {
		markCount: 12,
		suppressedCount: 8,
		activeCount: 3,
		byKind: {
			rate_limit: { markCount: 7, suppressedCount: 5 },
			quota: { markCount: 5, suppressedCount: 3 },
		},
	} as any,
	navigate: vi.fn(),
}));

vi.mock("@tanstack/react-router", async (importOriginal) => {
	const actual = await importOriginal<typeof import("@tanstack/react-router")>();
	return { ...actual, useNavigate: () => mocks.navigate };
});

vi.mock("@/lib/store/apis/pluginsApi", async (importOriginal) => {
	const actual = await importOriginal<typeof import("@/lib/store/apis/pluginsApi")>();
	return {
		...actual,
		useGetCooldownStateQuery: () => ({ data: { state: mocks.stateData }, isLoading: false }),
		useGetCooldownStatsQuery: () => ({ data: { stats: mocks.statsData }, isLoading: false }),
		useUnfreezeCooldownMutation: () => [mocks.unfreeze, { isLoading: false }],
	};
});

describe("MonitoringPanel — stats cards (4-kind layout)", () => {
	beforeEach(() => {
		mocks.unfreeze.mockReset();
		mocks.stateData = [
			{ provider: "openai", keyId: "key-abc-123", keyName: "prod-openai-key", expireAt: "2026-08-15T18:00:00Z", reason: "rate_limit" },
			{ provider: "anthropic", keyId: "key-def-456", keyName: "prod-anthropic-key", expireAt: "2026-08-15T18:30:00Z", reason: "quota" },
		];
		mocks.statsData = {
			markCount: 12,
			suppressedCount: 8,
			activeCount: 3,
			byKind: { rate_limit: { markCount: 7, suppressedCount: 5 }, quota: { markCount: 5, suppressedCount: 3 } },
		};
	});

	it("renders rate_limit mark count", () => {
		render(<MonitoringPanel />);
		expect(screen.getByTestId("providercooldown-stats-rate_limit-mark").textContent).toContain("7");
	});

	it("renders quota mark count", () => {
		render(<MonitoringPanel />);
		expect(screen.getByTestId("providercooldown-stats-quota-mark").textContent).toContain("5");
	});

	it("renders rate_limit suppressed count", () => {
		render(<MonitoringPanel />);
		expect(screen.getByTestId("providercooldown-stats-rate_limit-suppressed").textContent).toContain("5");
	});

	it("renders quota suppressed count", () => {
		render(<MonitoringPanel />);
		expect(screen.getByTestId("providercooldown-stats-quota-suppressed").textContent).toContain("3");
	});

	it("renders active count", () => {
		render(<MonitoringPanel />);
		expect(screen.getByTestId("providercooldown-stats-active").textContent).toContain("3");
	});
});

describe("MonitoringPanel — state list rendering", () => {
	beforeEach(() => {
		mocks.unfreeze.mockReset();
		mocks.stateData = [
			{ provider: "openai", keyId: "key-abc-123", keyName: "prod-openai-key", expireAt: "2026-08-15T18:00:00Z", reason: "rate_limit" },
			{ provider: "anthropic", keyId: "key-def-456", keyName: "prod-anthropic-key", expireAt: "2026-08-15T18:30:00Z", reason: "quota" },
		];
	});

	it("renders cooldown state entries", () => {
		render(<MonitoringPanel />);

		const row1 = screen.getByTestId("providercooldown-state-row-key-abc-123");
		expect(row1).toBeTruthy();
		expect(row1.textContent).toContain("openai");
		expect(row1.textContent).toContain("key-abc-123 (prod-openai-key)");

		const row2 = screen.getByTestId("providercooldown-state-row-key-def-456");
		expect(row2).toBeTruthy();
		expect(row2.textContent).toContain("anthropic");
		expect(row2.textContent).toContain("key-def-456 (prod-anthropic-key)");
	});

	it("renders per-entry reason badges", () => {
		render(<MonitoringPanel />);

		expect(screen.getByTestId("providercooldown-state-row-key-abc-123-kind")).toBeTruthy();
		expect(screen.getByTestId("providercooldown-state-row-key-def-456-kind")).toBeTruthy();
	});

	it("triggers unfreeze mutation when unfreeze button is clicked", () => {
		render(<MonitoringPanel />);
		fireEvent.click(screen.getByTestId("providercooldown-state-row-key-abc-123-unfreeze"));
		expect(mocks.unfreeze).toHaveBeenCalledWith({ provider: "openai", keyId: "key-abc-123" });
	});

	it("unfreeze button for second entry uses correct provider/keyId", () => {
		render(<MonitoringPanel />);
		fireEvent.click(screen.getByTestId("providercooldown-state-row-key-def-456-unfreeze"));
		expect(mocks.unfreeze).toHaveBeenCalledWith({ provider: "anthropic", keyId: "key-def-456" });
	});
});

describe("MonitoringPanel — empty state", () => {
	beforeEach(() => {
		mocks.unfreeze.mockReset();
		mocks.stateData = [];
		mocks.statsData = { markCount: 0, suppressedCount: 0, activeCount: 0 } as any;
	});

	it("renders an empty state message when nothing is blocked", () => {
		render(<MonitoringPanel />);
		expect(screen.getByTestId("providercooldown-incident-empty")).toBeTruthy();
	});

	it("renders zero stats cards when no cooldown activity has occurred", () => {
		render(<MonitoringPanel />);
		expect(screen.getByTestId("providercooldown-stats-rate_limit-mark").textContent).toContain("0");
		expect(screen.getByTestId("providercooldown-stats-rate_limit-suppressed").textContent).toContain("0");
		expect(screen.getByTestId("providercooldown-stats-quota-mark").textContent).toContain("0");
		expect(screen.getByTestId("providercooldown-stats-quota-suppressed").textContent).toContain("0");
		expect(screen.getByTestId("providercooldown-stats-active").textContent).toContain("0");
	});
});

// ---------------------------------------------------------------------------
// The page's central idea: gate refusals and cooling keys are two ends of one
// incident, so they share one table ordered by time-to-lift.
// ---------------------------------------------------------------------------

const gateEntry = (overrides: Record<string, unknown> = {}) => ({
	provider: "sensenova",
	model: "deepseek-flash",
	scope: "provider_model",
	windowSeconds: 40,
	usedTokens: 285_472,
	usedRequests: 0,
	tokenLimit: 270_000,
	requestLimit: 0,
	headroom: 0.9,
	thresholdTokens: 216_000,
	thresholdRequests: 0,
	retryAfterSeconds: 28,
	source: "provider",
	...overrides,
});

describe("MonitoringPanel — merged incident table", () => {
	beforeEach(() => {
		mocks.unfreeze.mockReset();
		mocks.navigate.mockReset();
		mocks.stateData = [{ provider: "openai", keyId: "key-slow", keyName: "prod", expireAt: "2999-01-01T00:00:00Z", reason: "rate_limit" }];
	});

	it("lists an engaged gate and a cooling key in the same table, soonest first", () => {
		render(<MonitoringPanel capacityUsage={[gateEntry() as never]} />);

		const table = screen.getByTestId("providercooldown-incident-table");
		// The gate lifts in 28s, the cooldown in the distant future → gate first.
		expect(table.textContent?.indexOf("Capacity gate")).toBeLessThan(table.textContent?.indexOf("key-slow") ?? Infinity);
		// Both mechanisms are visible as rows of one table.
		expect(screen.getByTestId("providercooldown-incident-gate-row-sensenova-deepseek-flash")).toBeTruthy();
		expect(screen.getByTestId("providercooldown-state-row-key-slow")).toBeTruthy();
	});

	it("leaves a gate budget that is merely near its limit out of the incident list", () => {
		mocks.stateData = [];
		render(<MonitoringPanel capacityUsage={[gateEntry({ retryAfterSeconds: 0 }) as never]} />);
		// No cooldown either → nothing is blocked.
		expect(screen.queryByTestId("providercooldown-incident-table")).toBeNull();
		expect(screen.getByTestId("providercooldown-incident-empty")).toBeTruthy();
	});

	it("jumps to the provider's capacity tab from a gate row", () => {
		render(<MonitoringPanel capacityUsage={[gateEntry() as never]} />);
		fireEvent.click(screen.getByTestId("providercooldown-incident-gate-open-sensenova"));
		expect(mocks.navigate).toHaveBeenCalledWith({
			to: "/workspace/providers/$id",
			params: { id: "sensenova" },
			search: { tab: "capacity" },
		});
	});

	it("labels every unfreeze button with the key it unfreezes", () => {
		render(<MonitoringPanel />);
		expect(screen.getByTestId("providercooldown-state-row-key-slow-unfreeze").getAttribute("aria-label")).toContain("prod");
	});

	it("explains the triggered → intercepted relation instead of leaving the colours unlabelled", () => {
		render(<MonitoringPanel />);
		const legend = screen.getByTestId("providercooldown-counter-legend").textContent ?? "";
		expect(legend).toMatch(/refuses a request before it leaves/);
		// The gate counter is labelled as never "triggered", because it acts first.
		expect(screen.getByTestId("providercooldown-stats-gate-mark").closest("div")?.textContent).toContain("never");
	});

	it("shows — for the gate counter when the backend does not report it", () => {
		render(<MonitoringPanel />);
		expect(screen.getByTestId("providercooldown-stats-gate-mark").textContent).toBe("—");
	});
});