// @vitest-environment jsdom
/**
 * CooldownCapacityCard — the "water level" matrix of the capacity gate for one
 * provider.
 *
 * Pins: the used/threshold rendering, the true (unclamped) percentage column,
 * the matrix ordering, the over-threshold filter, provider filtering, and the
 * explicit empty states — never a misleading 0/0 progress bar.
 */
import { beforeEach, describe, expect, it, vi } from "vitest";
import { fireEvent, render, screen } from "@testing-library/react";

const mocks = vi.hoisted(() => ({
	entries: [] as Array<Record<string, unknown>>,
	error: undefined as unknown,
	isLoading: false,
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
		useGetCapacityUsageQuery: () => ({
			data: { plugin: "provider-cooldown", count: mocks.entries.length, entries: mocks.entries },
			error: mocks.error,
			isLoading: mocks.isLoading,
		}),
	};
});

import { CooldownCapacityCard } from "./CooldownCapacityCard";
import type { ModelProvider } from "@/lib/types/config";

const provider = (cooldownPolicy?: ModelProvider["cooldown_policy"]): ModelProvider =>
	({
		name: "openai",
		provider_status: "active",
		...(cooldownPolicy === undefined ? {} : { cooldown_policy: cooldownPolicy }),
	}) as ModelProvider;

const capacityEntry = (overrides: Record<string, unknown> = {}) => ({
	provider: "openai",
	model: "gpt-4o",
	scope: "provider_model",
	windowSeconds: 60,
	usedTokens: 450,
	usedRequests: 45,
	tokenLimit: 1000,
	requestLimit: 100,
	headroom: 0.9,
	thresholdTokens: 900,
	thresholdRequests: 90,
	retryAfterSeconds: 0,
	source: "provider",
	...overrides,
});

describe("CooldownCapacityCard", () => {
	beforeEach(() => {
		mocks.entries = [];
		mocks.error = undefined;
		mocks.isLoading = false;
	});

	it("renders the used/threshold percentages for the provider", () => {
		mocks.entries = [capacityEntry()];
		render(<CooldownCapacityCard provider={provider()} />);

		const tokens = screen.getByTestId("providers2-capacity-tokens-gpt-4o");
		expect(tokens.textContent).toContain("450");
		expect(tokens.textContent).toContain("900");
		expect(tokens.textContent).toContain("50%");

		const requests = screen.getByTestId("providers2-capacity-requests-gpt-4o");
		expect(requests.textContent).toContain("45");
		expect(requests.textContent).toContain("90");
		expect(requests.textContent).toContain("50%");
	});

	it("renders the matrix table with one row per budget", () => {
		mocks.entries = [capacityEntry({ scope: "key", keyId: "key-1-id", keyName: "key-1", limitSource: "key_model" })];
		render(<CooldownCapacityCard provider={provider()} />);

		// A fixed layout with declared column widths: the cells must not be
		// reflowed into per-character wrapping on a narrow viewport (the
		// wrapper scrolls instead).
		const table = screen.getByTestId("providers2-capacity-table");
		expect(table.className).toContain("table-fixed");
		expect(table.querySelectorAll("colgroup col").length).toBe(7);

		expect(screen.getByTestId("providers2-capacity-key-gpt-4o|key-1-id").textContent).toContain("key-1");
		expect(screen.getByTestId("providers2-capacity-model-gpt-4o|key-1-id").textContent).toContain("gpt-4o");
		// The matrix's own percentage column: the worse dimension.
		expect(screen.getByTestId("providers2-capacity-percent-gpt-4o|key-1-id").textContent).toContain("50%");
	});

	it("renders the retry-after hint only when the gate is engaged", () => {
		mocks.entries = [capacityEntry({ retryAfterSeconds: 45 })];
		const { unmount } = render(<CooldownCapacityCard provider={provider()} />);
		expect(screen.getByTestId("providers2-capacity-retry-gpt-4o").textContent).toContain("45");
		unmount();

		mocks.entries = [capacityEntry()];
		render(<CooldownCapacityCard provider={provider()} />);
		expect(screen.queryByTestId("providers2-capacity-retry-gpt-4o")).toBeNull();
		expect(screen.getByTestId("providers2-capacity-status-gpt-4o").textContent).toContain("statusNormal");
	});

	it("ignores entries belonging to other providers", () => {
		mocks.entries = [capacityEntry({ provider: "anthropic" })];
		render(<CooldownCapacityCard provider={provider()} />);

		expect(screen.queryByTestId("providers2-capacity-row-gpt-4o")).toBeNull();
		expect(screen.getByTestId("providers2-capacity-empty")).toBeTruthy();
	});

	it("renders an explicit empty state when the window has no traffic", () => {
		mocks.entries = [];
		render(<CooldownCapacityCard provider={provider()} />);

		expect(screen.getByTestId("providers2-capacity-empty").textContent).toContain("capacityUsage.empty");
	});

	it("renders the disabled empty state when the provider turned the gate off", () => {
		mocks.entries = [];
		render(<CooldownCapacityCard provider={provider({ capacity: { enabled: false } })} />);

		expect(screen.getByTestId("providers2-capacity-empty").textContent).toContain("capacityUsage.emptyDisabled");
	});

	it("groups key-scoped rows by credential and summarizes how many are engaged", () => {
		mocks.entries = [
			capacityEntry({
				scope: "key",
				keyId: "key-1-id",
				keyName: "key-1",
				model: "gpt-4o",
				limitSource: "key_model",
				retryAfterSeconds: 12,
			}),
			capacityEntry({ scope: "key", keyId: "key-1-id", keyName: "key-1", model: "gpt-4o-mini", limitSource: "key" }),
			capacityEntry({ scope: "key", keyId: "key-2-id", keyName: "key-2", model: "gpt-4o", limitSource: "base" }),
		];
		render(<CooldownCapacityCard provider={provider()} />);

		const summary = screen.getByTestId("providers2-capacity-summary");
		expect(summary.textContent).toContain("3");
		expect(summary.textContent).toContain("1");

		expect(screen.getByTestId("providers2-capacity-group-key-1-id").textContent).toContain("key-1");
		expect(screen.getByTestId("providers2-capacity-group-key-2-id").textContent).toContain("key-2");
		// Every row names the layer that produced its threshold; the legend
		// explains what the badges mean.
		expect(screen.getByTestId("providers2-capacity-limit-source-gpt-4o|key-1-id").textContent).toContain(
			"cooldownCapability.capacityUsage.limitSource.key_model",
		);
		expect(screen.getByTestId("providers2-capacity-limit-source-gpt-4o|key-2-id").textContent).toContain(
			"cooldownCapability.capacityUsage.limitSource.base",
		);
		expect(screen.getByTestId("providers2-capacity-legend")).toBeTruthy();
	});

	it("hides the whole card when the plugin is not loaded (HTTP 400)", () => {
		mocks.error = { status: 400 };
		render(<CooldownCapacityCard provider={provider()} />);

		expect(screen.queryByTestId("providers2-capacity-usage-card")).toBeNull();
	});

	it("shows the real percentage when usage is far past the threshold", () => {
		// 245,673 / 90,000 is 273%. Clamping the printed number to "100%" hid
		// the only fact that matters on the row.
		mocks.entries = [capacityEntry({ usedTokens: 245673, thresholdTokens: 90000 })];
		render(<CooldownCapacityCard provider={provider()} />);

		const tokens = screen.getByTestId("providers2-capacity-tokens-gpt-4o");
		expect(tokens.textContent).toContain("245,673");
		expect(tokens.textContent).toContain("273%");
		expect(tokens.textContent).not.toContain("100%");
		expect(screen.getByTestId("providers2-capacity-percent-gpt-4o").textContent).toContain("273%");
	});

	it("keeps the bar inside its track while the text stays truthful", () => {
		mocks.entries = [capacityEntry({ usedTokens: 245673, thresholdTokens: 90000 })];
		render(<CooldownCapacityCard provider={provider()} />);

		const bar = screen.getByTestId("providers2-capacity-tokens-gpt-4o-bar");
		expect(bar.getAttribute("aria-valuenow")).toBe("100");
		expect(bar.dataset.state).not.toBe("indeterminate");
	});

	it("exposes aria-valuenow and an accessible name on a normal bar", () => {
		mocks.entries = [capacityEntry()];
		render(<CooldownCapacityCard provider={provider()} />);

		const bar = screen.getByTestId("providers2-capacity-tokens-gpt-4o-bar");
		expect(bar.getAttribute("aria-valuenow")).toBe("50");
		expect(bar.getAttribute("aria-valuemax")).toBe("100");
		expect(bar.getAttribute("aria-label")).toBe("cooldownCapability.capacityUsage.tokens");
	});

	it("tones the bar by distance to the threshold", () => {
		const indicatorOf = (testId: string) => screen.getByTestId(testId).querySelector("[data-slot='progress-indicator']")?.className ?? "";

		// 50% of the budget — plain primary bar.
		mocks.entries = [capacityEntry({ usedTokens: 450, thresholdTokens: 900, headroom: 0.9 })];
		const { unmount } = render(<CooldownCapacityCard provider={provider()} />);
		expect(indicatorOf("providers2-capacity-tokens-gpt-4o-bar")).not.toMatch(/amber|destructive/);
		unmount();

		// 95% — past the 90% headroom, gate has not engaged yet: amber.
		mocks.entries = [capacityEntry({ usedTokens: 855, thresholdTokens: 900, headroom: 0.9 })];
		const second = render(<CooldownCapacityCard provider={provider()} />);
		expect(indicatorOf("providers2-capacity-tokens-gpt-4o-bar")).toContain("amber");
		second.unmount();

		// 273% — over the limit: destructive.
		mocks.entries = [capacityEntry({ usedTokens: 245673, thresholdTokens: 90000, headroom: 0.9 })];
		render(<CooldownCapacityCard provider={provider()} />);
		expect(indicatorOf("providers2-capacity-tokens-gpt-4o-bar")).toContain("destructive");
	});

	it("still shows the real usage when there is no limit", () => {
		// "词元 —" threw away the measurement along with the ratio. An unlimited
		// budget still consumed 97,883 tokens.
		mocks.entries = [capacityEntry({ usedTokens: 97883, thresholdTokens: 0, requestLimit: 0, thresholdRequests: 0, usedRequests: 1200 })];
		render(<CooldownCapacityCard provider={provider()} />);

		const tokens = screen.getByTestId("providers2-capacity-tokens-gpt-4o");
		expect(tokens.textContent).toContain("97,883");
		expect(tokens.textContent).toContain("cooldownCapability.capacityUsage.noLimit");
		// No ratio → no bar (a bar would imply a limit exists).
		expect(screen.queryByTestId("providers2-capacity-tokens-gpt-4o-bar")).toBeNull();

		const requests = screen.getByTestId("providers2-capacity-requests-gpt-4o");
		expect(requests.textContent).toContain("1,200");
		expect(requests.textContent).toContain("cooldownCapability.capacityUsage.noLimit");

		// The row still exists, and the header says so honestly.
		expect(screen.getByTestId("providers2-capacity-row-gpt-4o")).toBeTruthy();
		expect(screen.getByTestId("providers2-capacity-summary").textContent).toContain("1");
	});

	it("puts the engaged budget first and sorts the rest by real percentage", () => {
		mocks.entries = [
			capacityEntry({
				scope: "key",
				keyId: "olive-id",
				keyName: "olive",
				usedTokens: 167019,
				thresholdTokens: 270000,
			}),
			capacityEntry({
				scope: "key",
				keyId: "shq-id",
				keyName: "shq",
				usedTokens: 271710,
				thresholdTokens: 216000,
				retryAfterSeconds: 35,
			}),
			capacityEntry({ scope: "key", keyId: "xrh-id", keyName: "xrh", usedTokens: 74283, thresholdTokens: 0, tokenLimit: 0 }),
		];
		render(<CooldownCapacityCard provider={provider()} />);

		const table = screen.getByTestId("providers2-capacity-table");
		const rowIds = Array.from(table.querySelectorAll("tbody tr[data-testid^='providers2-capacity-row-']")).map((row) =>
			row.getAttribute("data-testid"),
		);
		expect(rowIds).toEqual([
			"providers2-capacity-row-gpt-4o|shq-id",
			"providers2-capacity-row-gpt-4o|olive-id",
			"providers2-capacity-row-gpt-4o|xrh-id",
		]);
	});

	it("filters to the budgets at or over their threshold", () => {
		mocks.entries = [
			capacityEntry({ scope: "key", keyId: "a", keyName: "a", usedTokens: 900, thresholdTokens: 900 }),
			capacityEntry({ scope: "key", keyId: "b", keyName: "b", usedTokens: 100, thresholdTokens: 900 }),
		];
		render(<CooldownCapacityCard provider={provider()} />);

		fireEvent.click(screen.getByTestId("providers2-capacity-filter-above"));

		expect(screen.getByTestId("providers2-capacity-row-gpt-4o|a")).toBeTruthy();
		expect(screen.queryByTestId("providers2-capacity-row-gpt-4o|b")).toBeNull();
	});

	it("says so when the over-threshold filter leaves nothing", () => {
		mocks.entries = [capacityEntry({ usedTokens: 100, thresholdTokens: 900 })];
		render(<CooldownCapacityCard provider={provider()} />);

		fireEvent.click(screen.getByTestId("providers2-capacity-filter-above"));

		expect(screen.getByTestId("providers2-capacity-filter-empty").textContent).toContain("filterAboveEmpty");
	});

	it("keeps the same order in the flat view", () => {
		mocks.entries = [
			capacityEntry({ scope: "key", keyId: "a", keyName: "a", usedTokens: 100, thresholdTokens: 900 }),
			capacityEntry({ scope: "key", keyId: "b", keyName: "b", usedTokens: 800, thresholdTokens: 900 }),
		];
		render(<CooldownCapacityCard provider={provider()} />);

		fireEvent.click(screen.getByTestId("providers2-capacity-group-toggle"));

		expect(screen.queryByTestId("providers2-capacity-group-a")).toBeNull();
		const table = screen.getByTestId("providers2-capacity-table");
		const rowIds = Array.from(table.querySelectorAll("tbody tr[data-testid^='providers2-capacity-row-']")).map((row) =>
			row.getAttribute("data-testid"),
		);
		expect(rowIds).toEqual(["providers2-capacity-row-gpt-4o|b", "providers2-capacity-row-gpt-4o|a"]);
	});
});