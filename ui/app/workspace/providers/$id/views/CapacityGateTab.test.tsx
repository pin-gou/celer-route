// @vitest-environment jsdom
/**
 * CapacityGateTab — the 容量闸门 half of the provider stability page.
 *
 * The regressions this pins down:
 *   - the tab renders the shared observation header, the gate's live water
 *     level, the per-key usage distribution, and the gate's own form — in that
 *     order ("now → distribution → config");
 *   - the per-key usage card MOVED here from the cooldown tab: the gate is the
 *     preventive half, so budget distribution is its evidence;
 *   - the form's save button is its own (`provider-capacity-save-button`), so
 *     the two split forms can never submit each other.
 */
import { beforeEach, describe, expect, it, vi } from "vitest";
import { fireEvent, render, screen } from "@testing-library/react";

const mocks = vi.hoisted(() => ({
	usageArgs: [] as Array<{ provider: string; windowMinutes: number }>,
	usageEntries: [] as Array<Record<string, unknown>>,
	capacityEntries: [] as Array<Record<string, unknown>>,
	cooldownState: [] as Array<Record<string, unknown>>,
	statsData: undefined as unknown,
	statsError: undefined as unknown,
}));

vi.mock("react-i18next", () => ({
	useTranslation: () => ({
		t: (key: string, options?: Record<string, unknown>) => (options ? `${key} ${Object.values(options).join(" ")}` : key),
		i18n: { language: "en", options: { ns: [] }, services: {} },
	}),
	initReactI18next: { type: "3rdParty", init: () => {} },
}));

vi.mock("sonner", () => ({ toast: { success: vi.fn(), error: vi.fn(), info: vi.fn(), warning: vi.fn() } }));

vi.mock("nuqs", async (importOriginal) => {
	const actual = await importOriginal<typeof import("nuqs")>();
	const React = await import("react");
	return {
		...actual,
		useQueryState: () => React.useState<string>("1h"),
	};
});

vi.mock("@/lib/store", () => ({
	useAppDispatch: () => vi.fn(),
	setProviderFormDirtyState: (dirty: boolean) => ({ type: "test/providerFormDirtyState", payload: dirty }),
	getErrorMessage: (error: unknown) => String(error),
}));

vi.mock("@/lib/store/apis/providerUsageApi", async (importOriginal) => {
	const actual = await importOriginal<typeof import("@/lib/store/apis/providerUsageApi")>();
	return {
		...actual,
		useGetProviderUsageQuery: (args: { provider: string; windowMinutes: number }) => {
			mocks.usageArgs.push(args);
			return {
				data: { provider: args.provider, window_minutes: args.windowMinutes, start_time: "", end_time: "", entries: mocks.usageEntries },
				error: undefined,
				isLoading: false,
				fulfilledTimeStamp: 1_700_000_000_000,
			};
		},
	};
});

vi.mock("@/lib/store/apis/pluginsApi", async (importOriginal) => {
	const actual = await importOriginal<typeof import("@/lib/store/apis/pluginsApi")>();
	return {
		...actual,
		useGetCapacityUsageQuery: () => ({
			data: { plugin: "provider-cooldown", count: mocks.capacityEntries.length, entries: mocks.capacityEntries },
			error: undefined,
			isLoading: false,
			fulfilledTimeStamp: 1_700_000_000_000,
		}),
		useGetCooldownStateQuery: () => ({ data: { state: mocks.cooldownState }, error: undefined, isLoading: false }),
		useGetCooldownStatsQuery: () => ({ data: mocks.statsData, error: mocks.statsError, isLoading: false }),
		useGetPluginQuery: () => ({ data: undefined }),
		useGetLearnedLimitsQuery: () => ({ data: { plugin: "provider-cooldown", count: 0, windowSeconds: 60, limits: [] }, error: undefined }),
	};
});

vi.mock("@/lib/store/apis/providersApi", async (importOriginal) => {
	const actual = await importOriginal<typeof import("@/lib/store/apis/providersApi")>();
	return {
		...actual,
		useUpdateProviderMutation: () => [vi.fn(), { isLoading: false }],
		useGetProviderKeysQuery: () => ({ data: [], isLoading: false, error: undefined }),
		useGetModelsQuery: () => ({ data: { models: [], total: 0 }, isLoading: false, error: undefined }),
	};
});

vi.mock("@/lib/rbac", async (importOriginal) => {
	const actual = await importOriginal<typeof import("@/lib/rbac")>();
	return { ...actual, useRbac: () => true };
});

import { CapacityGateTab } from "./CapacityGateTab";
import { recordAdoption } from "@/app/workspace/providers/fragments/adoptionHistory";
import type { ModelProvider } from "@/lib/types/config";

const provider = { name: "openai", provider_status: "active" } as ModelProvider;

const usageEntry = (overrides: Record<string, unknown> = {}) => ({
	model: "gpt-4o",
	key_id: "key-1",
	key_name: "key-1",
	requests: 10,
	successes: 10,
	errors: 0,
	cancelled: 0,
	prompt_tokens: 0,
	completion_tokens: 0,
	cached_read_tokens: 0,
	total_tokens: 1000,
	avg_total_tokens: 100,
	requests_per_minute: 1,
	tokens_per_minute: 10,
	...overrides,
});

const capacityEntry = (overrides: Record<string, unknown> = {}) => ({
	provider: "openai",
	model: "gpt-4o",
	keyId: "key-1",
	keyName: "key-1",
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

describe("CapacityGateTab", () => {
	beforeEach(() => {
		mocks.usageArgs = [];
		mocks.usageEntries = [];
		mocks.capacityEntries = [];
		mocks.cooldownState = [];
		mocks.statsData = undefined;
		mocks.statsError = undefined;
	});

	it("stacks the shared header, the water level, the distribution and the form", () => {
		mocks.capacityEntries = [capacityEntry()];
		mocks.usageEntries = [usageEntry()];
		render(<CapacityGateTab provider={provider} />);

		expect(screen.getByTestId("providers2-cooldown-observability-bar")).toBeTruthy();
		expect(screen.getByTestId("providers2-capacity-usage-card")).toBeTruthy();
		expect(screen.getByTestId("providers2-usage-card")).toBeTruthy();
		expect(screen.getByTestId("provider-capacity-save-button")).toBeTruthy();
	});

	it("puts the config after the observation detail", () => {
		mocks.capacityEntries = [capacityEntry()];
		render(<CapacityGateTab provider={provider} />);

		const usageCard = screen.getByTestId("providers2-usage-card");
		const policyCard = screen.getByTestId("providers2-capacity-policy-card");
		expect(usageCard.compareDocumentPosition(policyCard) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
	});

	it("drives its usage snapshot from the shared window", () => {
		render(<CapacityGateTab provider={provider} />);
		expect(mocks.usageArgs.at(-1)).toEqual({ provider: "openai", windowMinutes: 60 });

		fireEvent.click(screen.getByTestId("providers2-cooldown-window-24h"));
		expect(mocks.usageArgs.at(-1)).toEqual({ provider: "openai", windowMinutes: 1440 });
	});

	it("renders the per-model × key breakdown that moved here from the cooldown tab", () => {
		mocks.usageEntries = [usageEntry()];
		render(<CapacityGateTab provider={provider} />);

		expect(screen.getAllByTestId("providers2-usage-row")).toHaveLength(1);
	});

	it("offers the gate's own save button, not the cooldown form's", () => {
		render(<CapacityGateTab provider={provider} />);

		expect(screen.getByTestId("provider-capacity-save-button")).toBeTruthy();
		expect(screen.queryByTestId("provider-cooldown-save-button")).toBeNull();
	});

	it("leads with the gate's own north-star strip, above the shared window header", () => {
		render(<CapacityGateTab provider={provider} />);

		const metrics = screen.getByTestId("providers2-capacity-metrics");
		const bar = screen.getByTestId("providers2-cooldown-observability-bar");
		expect(metrics.compareDocumentPosition(bar) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
		// The capacity tab never renders the cooldown tab's strip: the two halves
		// answer different questions and must not share one row of numbers.
		expect(screen.queryByTestId("providers2-cooldown-metrics")).toBeNull();
	});

	it("places the adoption history directly above the editor it feeds", () => {
		globalThis.localStorage.clear();
		recordAdoption({
			provider: "openai",
			model: "gpt-4o",
			keyName: "key-1",
			level: "keyModel",
			from: 240_000,
			to: 145_373,
			at: "2026-01-01T00:00:00Z",
		});
		render(<CapacityGateTab provider={provider} />);

		const history = screen.getByTestId("providers2-adoption-history");
		const policyCard = screen.getByTestId("providers2-capacity-policy-card");
		expect(history.compareDocumentPosition(policyCard) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
		globalThis.localStorage.clear();
	});
});