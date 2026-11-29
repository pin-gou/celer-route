// @vitest-environment jsdom
/**
 * StabilityStatusBar — the observation header shared by the capacity gate and
 * the cooldown-rules tabs.
 *
 * The regressions this pins down:
 *   - a first-load snapshot must render as "—", never as 0. "0 requests" and
 *     "not fetched yet" are different facts;
 *   - the two live counters are per-provider and clickable, because a counter
 *     is only useful if it takes you to the list that explains it;
 *   - the lifecycle diagram is the map of the split: ① capacity gate before the
 *     request, ② cooldown rules after the 429.
 */
import { beforeEach, describe, expect, it, vi } from "vitest";
import { fireEvent, render, screen } from "@testing-library/react";

const mocks = vi.hoisted(() => ({
	usageEntries: [] as Array<Record<string, unknown>>,
	usageLoading: false,
	usageError: undefined as unknown,
	cooldownState: [] as Array<Record<string, unknown>>,
	capacityEntries: [] as Array<Record<string, unknown>>,
	capacityLoading: false,
	coolingLoading: false,
}));

vi.mock("react-i18next", () => ({
	useTranslation: () => ({
		t: (key: string, options?: Record<string, unknown>) => (options ? `${key} ${Object.values(options).join(" ")}` : key),
		i18n: { language: "en", options: { ns: [] }, services: {} },
	}),
	initReactI18next: { type: "3rdParty", init: () => {} },
}));

vi.mock("@/lib/store/apis/providerUsageApi", async (importOriginal) => {
	const actual = await importOriginal<typeof import("@/lib/store/apis/providerUsageApi")>();
	return {
		...actual,
		useGetProviderUsageQuery: (args: { provider: string; windowMinutes: number }) => ({
			data:
				mocks.usageError || mocks.usageLoading
					? undefined
					: { provider: args.provider, window_minutes: args.windowMinutes, start_time: "", end_time: "", entries: mocks.usageEntries },
			error: mocks.usageError,
			isLoading: mocks.usageLoading,
			fulfilledTimeStamp: 1_700_000_000_000,
		}),
	};
});

vi.mock("@/lib/store/apis/pluginsApi", async (importOriginal) => {
	const actual = await importOriginal<typeof import("@/lib/store/apis/pluginsApi")>();
	return {
		...actual,
		useGetCooldownStateQuery: () => ({
			data: mocks.coolingLoading ? undefined : { state: mocks.cooldownState },
			error: undefined,
			isLoading: mocks.coolingLoading,
		}),
		useGetCapacityUsageQuery: () => ({
			data: mocks.capacityLoading
				? undefined
				: { plugin: "provider-cooldown", count: mocks.capacityEntries.length, entries: mocks.capacityEntries },
			error: undefined,
			isLoading: mocks.capacityLoading,
			fulfilledTimeStamp: 1_700_000_000_000,
		}),
	};
});

import { StabilityStatusBar } from "./StabilityStatusBar";
import type { ModelProvider } from "@/lib/types/config";

const provider = { name: "openai", provider_status: "active" } as ModelProvider;

const usageEntry = (overrides: Record<string, unknown> = {}) => ({
	model: "gpt-4o",
	key_id: "key-1",
	requests: 10,
	errors: 1,
	total_tokens: 600,
	...overrides,
});

describe("StabilityStatusBar", () => {
	beforeEach(() => {
		mocks.usageEntries = [];
		mocks.usageLoading = false;
		mocks.usageError = undefined;
		mocks.cooldownState = [];
		mocks.capacityEntries = [];
		mocks.capacityLoading = false;
		mocks.coolingLoading = false;
	});

	it("renders the window selector and the traffic summary", () => {
		mocks.usageEntries = [usageEntry()];
		render(<StabilityStatusBar provider={provider} window="1h" />);

		expect(screen.getByTestId("providers2-cooldown-observability-bar")).toBeTruthy();
		expect(screen.getByTestId("providers2-cooldown-window-1h")).toBeTruthy();
		const strip = screen.getByTestId("providers2-cooldown-summary");
		expect(strip.textContent).toContain("10");
		expect(strip.textContent).toContain("10.0%");
		expect(screen.getByTestId("providers2-cooldown-updated-at")).toBeTruthy();
	});

	it("asks the caller to switch windows instead of owning the state", () => {
		const onWindowChange = vi.fn();
		render(<StabilityStatusBar provider={provider} window="1h" onWindowChange={onWindowChange} />);

		fireEvent.click(screen.getByTestId("providers2-cooldown-window-24h"));
		expect(onWindowChange).toHaveBeenCalledWith("24h");
	});

	it("never renders a first-load snapshot as 0", () => {
		mocks.usageLoading = true;
		render(<StabilityStatusBar provider={provider} window="1h" />);

		const strip = screen.getByTestId("providers2-cooldown-summary");
		expect(strip.textContent).not.toContain("0");
		expect(strip.textContent).toContain("—");
		expect(screen.queryByTestId("providers2-cooldown-updated-at")).toBeNull();
	});

	it("counts cooling keys and over-threshold budgets for THIS provider only", () => {
		mocks.cooldownState = [
			{ provider: "openai", keyId: "key-1", expireAt: "2026-01-01T00:01:00Z", remaining: 60_000_000_000 },
			{ provider: "anthropic", keyId: "key-2", expireAt: "2026-01-01T00:01:00Z", remaining: 60_000_000_000 },
		];
		mocks.capacityEntries = [
			{ provider: "openai", model: "gpt-4o", retryAfterSeconds: 12 },
			{ provider: "openai", model: "gpt-4o-mini", retryAfterSeconds: 0 },
			{ provider: "anthropic", model: "claude", retryAfterSeconds: 30 },
		];
		render(<StabilityStatusBar provider={provider} window="1h" />);

		expect(screen.getByTestId("providers2-stability-active-cooling").textContent).toContain("1");
		expect(screen.getByTestId("providers2-stability-active-capacity").textContent).toContain("1");
	});

	it("jumps to the tab that explains each counter", () => {
		const onNavigateTab = vi.fn();
		render(<StabilityStatusBar provider={provider} window="1h" onNavigateTab={onNavigateTab} />);

		fireEvent.click(screen.getByTestId("providers2-stability-active-cooling"));
		expect(onNavigateTab).toHaveBeenCalledWith("cooldown");

		fireEvent.click(screen.getByTestId("providers2-stability-active-capacity"));
		expect(onNavigateTab).toHaveBeenCalledWith("capacity");
	});

	it("shows — for a counter whose first snapshot is still in flight", () => {
		mocks.coolingLoading = true;
		mocks.capacityLoading = true;
		render(<StabilityStatusBar provider={provider} window="1h" />);

		// The unknown state must not glue the placeholder to the unit
		// ("— 把 key 冷却中" reads as nonsense): the unit comes first and the
		// em dash stands alone.
		const cooling = screen.getByTestId("providers2-stability-active-cooling");
		const capacity = screen.getByTestId("providers2-stability-active-capacity");
		expect(cooling.textContent).toContain("—");
		expect(capacity.textContent).toContain("—");
		expect(cooling.textContent).toContain("stability.activeCoolingPending");
		expect(cooling.textContent).not.toContain("stability.activeCooling ");
		expect(capacity.textContent).toContain("stability.activeCapacityPending");
		expect(capacity.textContent).not.toContain("stability.activeCapacity ");
	});

	it("renders the lifecycle chips with both halves reachable", () => {
		const onNavigateTab = vi.fn();
		render(<StabilityStatusBar provider={provider} window="1h" onNavigateTab={onNavigateTab} />);

		const lifecycle = screen.getByTestId("providers2-stability-lifecycle");
		expect(lifecycle.textContent).toContain("stability.lifecycle.request");
		expect(lifecycle.textContent).toContain("stability.lifecycle.upstream");

		fireEvent.click(screen.getByTestId("providers2-stability-lifecycle-capacity"));
		expect(onNavigateTab).toHaveBeenCalledWith("capacity");

		fireEvent.click(screen.getByTestId("providers2-stability-lifecycle-cooldown"));
		expect(onNavigateTab).toHaveBeenCalledWith("cooldown");
	});

	it("drops the traffic summary when no logs store exists, but keeps the live counters", () => {
		// 503 = no logs store configured: usage and error shapes cannot be
		// computed at all, but the plugin's own state still can.
		mocks.usageError = { status: 503 };
		render(<StabilityStatusBar provider={provider} window="1h" />);

		expect(screen.queryByTestId("providers2-cooldown-observability-bar")).toBeNull();
		expect(screen.getByTestId("providers2-stability-active")).toBeTruthy();
		expect(screen.getByTestId("providers2-stability-lifecycle")).toBeTruthy();
	});
});