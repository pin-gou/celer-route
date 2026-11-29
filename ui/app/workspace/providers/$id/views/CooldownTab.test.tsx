// @vitest-environment jsdom
/**
 * CooldownTab — the 冷却策略 half of the provider stability page.
 *
 * The regressions this pins down:
 *   - the observation window is owned by the TAB (via the shared URL hook).
 *     Usage, error shapes and the error→rule flow must all describe the SAME
 *     window, otherwise the page shows two error lists computed over different
 *     windows and they read as contradictory data;
 *   - the error shapes are rendered ONCE, directly above the rules they feed;
 *   - the tab starts with "what is cooling down right now" — an empty list is
 *     a healthy result and says so;
 *   - the per-key usage table lives on the CAPACITY tab now: the cooldown tab
 *     is about what happens after a 429, not about budget distribution.
 */
import { beforeEach, describe, expect, it, vi } from "vitest";
import { fireEvent, render, screen } from "@testing-library/react";

const mocks = vi.hoisted(() => ({
	usageArgs: [] as Array<{ provider: string; windowMinutes: number }>,
	usageEntries: [] as Array<Record<string, unknown>>,
	usageError: undefined as unknown,
	usageLoading: false,
	errorPatternArgs: [] as Array<{ provider: string; window: string; limit?: number }>,
	errorPatterns: [] as Array<Record<string, unknown>>,
	cooldownState: [] as Array<Record<string, unknown>>,
	capacityEntries: [] as Array<Record<string, unknown>>,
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

// The window is URL state in production (nuqs). A local state stands in for it
// here so clicking a window button re-renders without an adapter.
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
				data:
					mocks.usageError || mocks.usageLoading
						? undefined
						: { provider: args.provider, window_minutes: args.windowMinutes, start_time: "", end_time: "", entries: mocks.usageEntries },
				error: mocks.usageError,
				isLoading: mocks.usageLoading,
				fulfilledTimeStamp: 1_700_000_000_000,
			};
		},
	};
});

vi.mock("@/lib/store/apis/errorPatternsApi", async (importOriginal) => {
	const actual = await importOriginal<typeof import("@/lib/store/apis/errorPatternsApi")>();
	return {
		...actual,
		useGetErrorPatternsQuery: (args: { provider: string; window: string; limit?: number }) => {
			mocks.errorPatternArgs.push(args);
			return {
				data: { provider: args.provider, window: args.window, total_errors: mocks.errorPatterns.length, patterns: mocks.errorPatterns },
				isLoading: false,
				error: undefined,
				fulfilledTimeStamp: 1_700_000_000_000,
			};
		},
	};
});

vi.mock("@/lib/store/apis/pluginsApi", async (importOriginal) => {
	const actual = await importOriginal<typeof import("@/lib/store/apis/pluginsApi")>();
	return {
		...actual,
		useGetCooldownStateQuery: () => ({
			data: { state: mocks.cooldownState },
			error: undefined,
			isLoading: false,
		}),
		useGetCooldownStatsQuery: () => ({ data: mocks.statsData, error: mocks.statsError, isLoading: false }),
		useGetCapacityUsageQuery: () => ({
			data: { plugin: "provider-cooldown", count: mocks.capacityEntries.length, entries: mocks.capacityEntries },
			error: undefined,
			isLoading: false,
			fulfilledTimeStamp: 1_700_000_000_000,
		}),
		useGetPluginQuery: () => ({ data: undefined }),
		useGetLearnedLimitsQuery: () => ({ data: undefined, error: undefined }),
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

vi.mock("@/lib/store/apis/providerErrorCatalogApi", async (importOriginal) => {
	const actual = await importOriginal<typeof import("@/lib/store/apis/providerErrorCatalogApi")>();
	return {
		...actual,
		useGetProviderErrorCatalogQuery: () => ({ data: undefined }),
	};
});

vi.mock("@/lib/rbac", async (importOriginal) => {
	const actual = await importOriginal<typeof import("@/lib/rbac")>();
	return { ...actual, useRbac: () => true };
});

import { CooldownTab } from "./CooldownTab";
import type { ModelProvider } from "@/lib/types/config";

const provider = {
	name: "openai",
	provider_status: "active",
} as ModelProvider;

const usageEntry = (overrides: Record<string, unknown> = {}) => ({
	model: "gpt-4o",
	key_id: "key-1",
	key_name: "key-1",
	requests: 10,
	successes: 9,
	errors: 1,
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

const coolingEntry = (overrides: Record<string, unknown> = {}) => ({
	provider: "openai",
	keyId: "key-1",
	keyName: "key-1",
	model: "gpt-4o",
	expireAt: "2026-01-01T00:01:05Z",
	remaining: 65_500_000_000,
	reason: "rate_limit",
	...overrides,
});

describe("CooldownTab", () => {
	beforeEach(() => {
		mocks.usageArgs = [];
		mocks.usageEntries = [];
		mocks.usageError = undefined;
		mocks.usageLoading = false;
		mocks.errorPatternArgs = [];
		mocks.errorPatterns = [];
		mocks.cooldownState = [];
		mocks.capacityEntries = [];
		mocks.statsData = undefined;
		mocks.statsError = undefined;
	});

	it("drives usage and error-shape queries from the SAME tab-level window", () => {
		mocks.usageEntries = [usageEntry()];
		render(<CooldownTab provider={provider} />);

		expect(mocks.usageArgs.at(-1)).toEqual({ provider: "openai", windowMinutes: 60 });
		expect(mocks.errorPatternArgs.at(-1)).toMatchObject({ provider: "openai", window: "1h" });

		fireEvent.click(screen.getByTestId("providers2-cooldown-window-24h"));

		expect(mocks.usageArgs.at(-1)).toEqual({ provider: "openai", windowMinutes: 1440 });
		expect(mocks.errorPatternArgs.at(-1)).toMatchObject({ provider: "openai", window: "24h" });
	});

	it("renders the shared observation bar and the cooling list", () => {
		mocks.usageEntries = [usageEntry()];
		render(<CooldownTab provider={provider} />);

		expect(screen.getByTestId("providers2-cooldown-observability-bar")).toBeTruthy();
		expect(screen.getByTestId("providers2-cooldown-summary")).toBeTruthy();
		expect(screen.getByTestId("providers2-cooling-list")).toBeTruthy();
	});

	it("renders the error shapes exactly once — no second 'baseline' list", () => {
		mocks.usageEntries = [usageEntry()];
		render(<CooldownTab provider={provider} />);

		expect(document.querySelector("[data-testid='providers2-usage-baseline']")).toBeNull();
		expect(screen.getAllByTestId("error-sample-browser")).toHaveLength(1);
		// One endpoint, one query shape — the baseline used to ask for the same
		// data a second time with a smaller limit, which meant two renderings
		// of the same list and two independent windows.
		const distinct = new Set(mocks.errorPatternArgs.map((args) => JSON.stringify(args)));
		expect([...distinct]).toEqual([JSON.stringify({ provider: "openai", window: "1h", limit: 20 })]);
	});

	it("shows the error shapes above the rule editor they feed", () => {
		mocks.usageEntries = [usageEntry()];
		render(<CooldownTab provider={provider} />);

		const browser = screen.getByTestId("error-sample-browser");
		const rule = screen.getByTestId("provider-cooldown-rate_limit-enable-switch");
		expect(browser.compareDocumentPosition(rule) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
	});

	it("puts the cooling list before the configuration card", () => {
		mocks.usageEntries = [usageEntry()];
		render(<CooldownTab provider={provider} />);

		const coolingList = screen.getByTestId("providers2-cooling-list");
		const policyCard = screen.getByTestId("providers2-cooldown-policy-card");
		expect(coolingList.compareDocumentPosition(policyCard) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
	});

	it("does not render the per-key usage table here — that is the capacity tab's job", () => {
		mocks.usageEntries = [usageEntry()];
		render(<CooldownTab provider={provider} />);

		expect(screen.queryByTestId("providers2-usage-card")).toBeNull();
	});

	it("lists the keys that are cooling down, with remaining seconds floored", () => {
		mocks.cooldownState = [coolingEntry()];
		render(<CooldownTab provider={provider} />);

		const row = screen.getByTestId("providers2-cooling-row-key-1|gpt-4o");
		// 65.5s remaining is "65s": rounding up would claim a second of
		// protection that no longer exists.
		expect(screen.getByTestId("providers2-cooling-remaining-key-1|gpt-4o").textContent).toContain("65");
		expect(row.textContent).toContain("gpt-4o");
		// The reason chip says which rule cooled the key.
		expect(row.textContent).toContain("fragments.cooldownPolicy.rate_limit.label");
	});

	it("says so when nothing is cooling down", () => {
		render(<CooldownTab provider={provider} />);

		expect(screen.getByTestId("providers2-cooling-empty").textContent).toContain("stability.coolingEmpty");
	});

	it("only lists entries belonging to this provider", () => {
		mocks.cooldownState = [coolingEntry(), coolingEntry({ provider: "anthropic", keyId: "key-9" })];
		render(<CooldownTab provider={provider} />);

		expect(screen.getByTestId("providers2-cooling-row-key-1|gpt-4o")).toBeTruthy();
		expect(screen.queryByTestId("providers2-cooling-row-key-9|gpt-4o")).toBeNull();
	});

	it("keeps the SAME page structure in both windows", () => {
		// The window is a FILTER, not a layout switch: the summary strip, the
		// cooling list and the rule editor must all exist in every window.
		const structure = () =>
			({
				summary: !!screen.queryByTestId("providers2-cooldown-summary"),
				cooling: !!screen.queryByTestId("providers2-cooling-list"),
				rules: !!screen.queryByTestId("provider-cooldown-rate_limit-enable-switch"),
			}) as Record<string, boolean>;

		mocks.usageEntries = [];
		render(<CooldownTab provider={provider} />);
		const emptyWindow = structure();
		expect(emptyWindow).toEqual({ summary: true, cooling: true, rules: true });

		fireEvent.click(screen.getByTestId("providers2-cooldown-window-24h"));
		expect(structure()).toEqual(emptyWindow);
	});

	it("shows zeros (and an undefined error rate) for an empty, loaded window", () => {
		mocks.usageEntries = [];
		render(<CooldownTab provider={provider} />);

		const strip = screen.getByTestId("providers2-cooldown-summary");
		expect(strip.textContent).toContain("0");
		expect(strip.textContent).toContain("—");
	});

	it("never renders a first-load snapshot as 0", () => {
		// "0 requests" and "not fetched yet" are different facts. The strip used
		// to print 0 while the very first fetch was in flight, which reads as an
		// empty window.
		mocks.usageLoading = true;
		render(<CooldownTab provider={provider} />);

		const strip = screen.getByTestId("providers2-cooldown-summary");
		expect(strip.textContent).not.toContain("0");
		expect(strip.textContent).toContain("—");
		expect(screen.queryByTestId("providers2-cooldown-updated-at")).toBeNull();
	});

	it("keeps the error shapes' own 'no errors' message in BOTH windows", () => {
		// "no errors" is a different fact from "no requests": a window can hold
		// traffic and still have nothing to turn into a rule.
		mocks.usageEntries = [];
		render(<CooldownTab provider={provider} />);
		expect(screen.getByText("fragments.cooldownPolicy.errorSample.noErrors")).toBeTruthy();

		fireEvent.click(screen.getByTestId("providers2-cooldown-window-24h"));
		expect(screen.getByText("fragments.cooldownPolicy.errorSample.noErrors")).toBeTruthy();
	});

	it("keeps the summary numbers in the tab strip", () => {
		mocks.usageEntries = [usageEntry({ requests: 10, errors: 1, total_tokens: 1000 })];
		render(<CooldownTab provider={provider} />);

		const strip = screen.getByTestId("providers2-cooldown-summary");
		expect(strip.textContent).toContain("10");
		expect(strip.textContent).toContain("10.0%");
	});

	it("shows when the observation data was fetched and the live counters", () => {
		mocks.usageEntries = [usageEntry()];
		mocks.cooldownState = [coolingEntry()];
		mocks.capacityEntries = [{ provider: "openai", model: "gpt-4o", keyId: "key-1", retryAfterSeconds: 12 }];
		render(<CooldownTab provider={provider} />);

		expect(screen.getByTestId("providers2-cooldown-updated-at")).toBeTruthy();
		expect(screen.getByTestId("providers2-stability-active-cooling").textContent).toContain("1");
		expect(screen.getByTestId("providers2-stability-active-capacity").textContent).toContain("1");
	});

	it("leads with the cooldown rules' own north-star strip, above the shared window header", () => {
		render(<CooldownTab provider={provider} />);

		const metrics = screen.getByTestId("providers2-cooldown-metrics");
		const bar = screen.getByTestId("providers2-cooldown-observability-bar");
		expect(metrics.compareDocumentPosition(bar) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
		// The capacity gate's strip never appears here.
		expect(screen.queryByTestId("providers2-capacity-metrics")).toBeNull();
	});
});