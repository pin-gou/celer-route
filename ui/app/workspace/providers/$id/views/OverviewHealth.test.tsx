// @vitest-environment jsdom
/**
 * Overview health line — three drill-down facts at the top of the overview.
 *
 * The regressions these pin down:
 *   - a plugin that is not loaded HIDES its two items instead of rendering
 *     "0 keys cooling" (nobody measured that);
 *   - a missing log store hides the 24h error rate for the same reason;
 *   - a pending fetch renders "—", never 0;
 *   - the gate item reflects the CONFIGURED state while the over-threshold
 *     count comes from the live snapshot;
 *   - each item navigates to the surface that explains it.
 */
import { beforeEach, describe, expect, it, vi } from "vitest";
import { fireEvent, render, screen } from "@testing-library/react";

const mocks = vi.hoisted(() => ({
	cooldownState: undefined as Array<Record<string, unknown>> | undefined,
	cooldownError: undefined as unknown,
	capacityEntries: undefined as Array<Record<string, unknown>> | undefined,
	capacityError: undefined as unknown,
	usageEntries: undefined as Array<Record<string, unknown>> | undefined,
	usageError: undefined as unknown,
	usageArgs: [] as Array<{ provider: string; windowMinutes: number }>,
}));

vi.mock("react-i18next", () => ({
	useTranslation: () => ({
		t: (key: string, options?: Record<string, unknown>) => (options ? `${key} ${Object.values(options).join(" ")}` : key),
		i18n: { language: "en", options: { ns: [] }, services: {} },
	}),
	initReactI18next: { type: "3rdParty", init: () => {} },
}));

vi.mock("@/lib/store/apis/pluginsApi", async (importOriginal) => {
	const actual = await importOriginal<typeof import("@/lib/store/apis/pluginsApi")>();
	return {
		...actual,
		useGetCooldownStateQuery: () => ({
			data: mocks.cooldownState ? { state: mocks.cooldownState } : undefined,
			error: mocks.cooldownError,
			isLoading: !mocks.cooldownState,
		}),
		useGetCapacityUsageQuery: () => ({
			data: mocks.capacityEntries
				? { plugin: "provider-cooldown", count: mocks.capacityEntries.length, entries: mocks.capacityEntries }
				: undefined,
			error: mocks.capacityError,
			isLoading: !mocks.capacityEntries,
		}),
	};
});

vi.mock("@/lib/store/apis/providerUsageApi", async (importOriginal) => {
	const actual = await importOriginal<typeof import("@/lib/store/apis/providerUsageApi")>();
	return {
		...actual,
		useGetProviderUsageQuery: (args: { provider: string; windowMinutes: number }) => {
			mocks.usageArgs.push(args);
			return {
				data: mocks.usageEntries
					? { provider: args.provider, window_minutes: args.windowMinutes, start_time: "", end_time: "", entries: mocks.usageEntries }
					: undefined,
				error: mocks.usageError,
				isLoading: !mocks.usageEntries,
			};
		},
	};
});

import { OverviewHealth } from "./OverviewHealth";
import type { ModelProvider } from "@/lib/types/config";

const provider = (overrides: Partial<ModelProvider> = {}): ModelProvider =>
	({
		name: "openai",
		provider_status: "active",
		...overrides,
	}) as ModelProvider;

const capacityEntry = (overrides: Record<string, unknown> = {}) => ({
	provider: "openai",
	model: "gpt-4o",
	keyId: "k1",
	scope: "key",
	windowSeconds: 60,
	usedTokens: 500,
	usedRequests: 5,
	tokenLimit: 1000,
	requestLimit: 10,
	headroom: 0.9,
	thresholdTokens: 900,
	thresholdRequests: 9,
	limitSource: "base",
	retryAfterSeconds: 0,
	source: "provider",
	...overrides,
});

beforeEach(() => {
	mocks.cooldownState = [];
	mocks.cooldownError = undefined;
	mocks.capacityEntries = [];
	mocks.capacityError = undefined;
	mocks.usageEntries = [];
	mocks.usageError = undefined;
	mocks.usageArgs = [];
});

describe("OverviewHealth", () => {
	it("shows the gate's configured state with the live over-threshold count", () => {
		const navigate = vi.fn();
		mocks.capacityEntries = [capacityEntry({ retryAfterSeconds: 20 }), capacityEntry({ keyId: "k2" })];
		render(
			<OverviewHealth
				provider={provider({ cooldown_policy: { capacity: { enabled: true, scope: "provider", window_seconds: 60 } } })}
				onNavigateTab={navigate}
			/>,
		);

		const gate = screen.getByTestId("providers2-overview-health-gate");
		expect(gate.textContent).toContain("providers2.overview.capacityEnabled");
		expect(gate.textContent).toContain("providers2.overview.healthGateEngaged 1");

		fireEvent.click(gate);
		expect(navigate).toHaveBeenCalledWith("capacity");
	});

	it("says the gate inherits when the provider has no capacity section", () => {
		render(<OverviewHealth provider={provider()} />);
		expect(screen.getByTestId("providers2-overview-health-gate").textContent).toContain("providers2.overview.capacityUsingDefault");
	});

	it("shows how many keys are cooling down and navigates to the cooldown tab", () => {
		const navigate = vi.fn();
		mocks.cooldownState = [
			{ provider: "openai", keyId: "k1", model: "gpt-4o", expireAt: "", reason: "rate_limit" },
			{ provider: "openai", keyId: "k2", model: "gpt-4o", expireAt: "", reason: "quota" },
			{ provider: "anthropic", keyId: "a1", model: "x", expireAt: "", reason: "quota" },
		];
		render(<OverviewHealth provider={provider()} onNavigateTab={navigate} />);

		const cooling = screen.getByTestId("providers2-overview-health-cooling");
		expect(cooling.textContent).toContain("providers2.overview.healthCoolingCount 2");
		fireEvent.click(cooling);
		expect(navigate).toHaveBeenCalledWith("cooldown");
	});

	it("computes the 24h error rate over a 24h (1440 min) window and links to the logs", () => {
		mocks.usageEntries = [
			{ model: "gpt-4o", key_id: "k1", requests: 100, errors: 4, total_tokens: 0 },
			{ model: "gpt-4o", key_id: "k2", requests: 100, errors: 1, total_tokens: 0 },
		];
		render(<OverviewHealth provider={provider()} />);

		// 5 errors over 200 requests.
		const link = screen.getByTestId("providers2-overview-health-error-rate");
		expect(link.textContent).toContain("2.5%");
		expect(link.getAttribute("href")).toBe("/workspace/logs?providers=openai");
		// The label says 24h, so the query must actually ask for 24h.
		expect(mocks.usageArgs.at(-1)).toEqual({ provider: "openai", windowMinutes: 1440 });
	});

	it("shows an em dash instead of 0% when the window has no traffic", () => {
		mocks.usageEntries = [];
		render(<OverviewHealth provider={provider()} />);
		expect(screen.getByTestId("providers2-overview-health-error-rate").textContent).toContain("—");
	});

	it("renders dashes, not zeros, while the snapshots are loading", () => {
		mocks.cooldownState = undefined;
		mocks.capacityEntries = undefined;
		mocks.usageEntries = undefined;
		render(<OverviewHealth provider={provider()} />);

		expect(screen.getByTestId("providers2-overview-health-cooling").textContent).toContain("—");
		expect(screen.getByTestId("providers2-overview-health-error-rate").textContent).toContain("—");
		// The gate item keeps its config label; only the snapshot-driven count is
		// withheld.
		expect(screen.getByTestId("providers2-overview-health-gate").textContent).not.toContain("providers2.overview.healthGateEngaged");
	});

	it("hides the plugin items when the plugin is not loaded", () => {
		mocks.cooldownError = { status: 400 };
		mocks.capacityError = { status: 400 };
		render(<OverviewHealth provider={provider()} />);

		expect(screen.queryByTestId("providers2-overview-health-gate")).toBeNull();
		expect(screen.queryByTestId("providers2-overview-health-cooling")).toBeNull();
		// The log-derived item still works.
		expect(screen.getByTestId("providers2-overview-health-error-rate")).not.toBeNull();
	});

	it("hides the error rate when the log store is unavailable", () => {
		mocks.usageError = { status: 503 };
		mocks.usageEntries = undefined;
		render(<OverviewHealth provider={provider()} />);

		expect(screen.queryByTestId("providers2-overview-health-error-rate")).toBeNull();
		expect(screen.getByTestId("providers2-overview-health-gate")).not.toBeNull();
	});

	it("renders nothing at all when neither source is available", () => {
		mocks.cooldownError = { status: 400 };
		mocks.capacityError = { status: 400 };
		mocks.usageError = { status: 503 };
		mocks.usageEntries = undefined;
		render(<OverviewHealth provider={provider()} />);
		expect(screen.queryByTestId("providers2-overview-health")).toBeNull();
	});
});