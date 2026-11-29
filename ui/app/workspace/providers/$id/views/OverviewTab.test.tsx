// @vitest-environment jsdom
/**
 * @file OverviewTab component tests
 *
 * OverviewTab is now a read-only dashboard showing key counts, model counts,
 * the capacity gate, the cooldown rules summary, retry policy and
 * configuration suggestions. Editing lives in dedicated tabs (Capacity gate,
 * Cooldown, Network, Advanced).
 */
import { beforeEach, describe, it, expect, vi } from "vitest";
import { fireEvent, render, screen } from "@testing-library/react";

vi.mock("react-i18next", () => ({
	useTranslation: () => ({
		t: (key: string) => key,
		i18n: { language: "en", options: { ns: [] }, services: {} },
	}),
	initReactI18next: { type: "3rdParty", init: () => {} },
}));

vi.mock("nuqs", () => ({
	useQueryState: () => [null, vi.fn()],
	parseAsString: {},
}));

// The overview's two stability cards read live counters from the
// provider-cooldown plugin. Missing data renders "—", so the default here is
// an empty snapshot.
const mocks = vi.hoisted(() => ({
	usageEntries: [] as Array<Record<string, unknown>>,
	usageError: undefined as unknown,
}));

vi.mock("@/lib/store/apis/providerUsageApi", async (importOriginal) => {
	const actual = await importOriginal<typeof import("@/lib/store/apis/providerUsageApi")>();
	return {
		...actual,
		useGetProviderUsageQuery: (args: { provider: string; windowMinutes: number }) => ({
			data: mocks.usageError
				? undefined
				: { provider: args.provider, window_minutes: args.windowMinutes, start_time: "", end_time: "", entries: mocks.usageEntries },
			error: mocks.usageError,
			isLoading: false,
			fulfilledTimeStamp: 1_700_000_000_000,
		}),
	};
});

vi.mock("@/lib/store/apis/pluginsApi", async (importOriginal) => {
	const actual = await importOriginal<typeof import("@/lib/store/apis/pluginsApi")>();
	return {
		...actual,
		useGetCooldownStateQuery: () => ({ data: { state: [] }, error: undefined, isLoading: false }),
		useGetCapacityUsageQuery: () => ({
			data: { plugin: "provider-cooldown", count: 0, entries: [] },
			error: undefined,
			isLoading: false,
		}),
	};
});

import { OverviewTab } from "./OverviewTab";
import type { OverviewTabProps } from "./OverviewTab";

const mockProvider: OverviewTabProps["provider"] = {
	name: "openai",
	provider_status: "active",
	network_config: {
		base_url: "https://api.openai.com/v1",
		max_conns_per_host: 5000,
		default_request_timeout_in_seconds: 30,
		max_retries: 3,
		retry_backoff_initial: 1000,
		retry_backoff_max: 30000,
		extra_headers: {},
	},
	concurrency_and_buffer_size: {
		concurrency: 100,
		buffer_size: 5000,
	},
	proxy_config: {
		type: "http",
		url: { value: "http://proxy.example.com:8080", type: "plain_text" },
	},
	send_back_raw_request: false,
	send_back_raw_response: false,
	store_raw_request_response: false,
	custom_provider_config: {
		base_provider_type: "openai",
		is_key_less: false,
	},
	status: "success",
	description: "OpenAI provider",
	keys_count: 3,
	models_count: 47,
	keys_health_status: "healthy",
	hourly_requests: 1284,
	hourly_errors: 3,
	last_used_at: "2026-08-15T01:42:00Z",
	last_error_at: "2026-08-15T00:15:22Z",
	uptime: 0.998,
	avg_latency_ms: 312,
};

const providerWithManyKeys: OverviewTabProps["provider"] = {
	...mockProvider,
	keys_count: 5,
	models_count: 0,
	network_config: { ...(mockProvider.network_config as NonNullable<OverviewTabProps["provider"]["network_config"]>), max_retries: 0 },
};

describe("OverviewTab", () => {
	beforeEach(() => {
		mocks.usageEntries = [];
		mocks.usageError = undefined;
	});

	it("should render the read-only cards, including the capacity gate", () => {
		render(<OverviewTab provider={mockProvider} />);

		expect(screen.getByTestId("providers2-overview-keys")).not.toBeNull();
		expect(screen.getByTestId("providers2-overview-models")).not.toBeNull();
		expect(screen.getByTestId("providers2-overview-capacity")).not.toBeNull();
		expect(screen.getByTestId("providers2-overview-cooldown-policy")).not.toBeNull();
		expect(screen.getByTestId("providers2-overview-retry")).not.toBeNull();
	});

	it("shows the capacity gate's configured unit and window", () => {
		const withGate: OverviewTabProps["provider"] = {
			...mockProvider,
			cooldown_policy: {
				capacity: { enabled: true, scope: "key", window_seconds: 120, token_limit: 1000 },
			},
		};
		render(<OverviewTab provider={withGate} />);

		const card = screen.getByTestId("providers2-overview-capacity");
		expect(card.textContent).toContain("providers2.overview.capacityEnabled");
		// The enum is translated, not printed raw ("key" used to leak through).
		expect(card.textContent).toContain("cooldownCapability.capacity.scope.key");
		expect(card.textContent).toContain("120s");
	});

	it("says the capacity gate inherits when nothing is configured", () => {
		render(<OverviewTab provider={{ ...mockProvider, cooldown_policy: undefined }} />);

		const card = screen.getByTestId("providers2-overview-capacity");
		expect(card.textContent).toContain("providers2.overview.capacityUsingDefault");
	});

	it("adds a 'manage' jump to the capacity tab", () => {
		const navigate = vi.fn();
		render(<OverviewTab provider={mockProvider} onNavigateTab={navigate} />);

		fireEvent.click(screen.getByTestId("providers2-overview-capacity-manage"));
		expect(navigate).toHaveBeenCalledWith("capacity");
	});

	it("shows the cooldown card's live cooling count", () => {
		render(<OverviewTab provider={mockProvider} />);

		const card = screen.getByTestId("providers2-overview-cooldown-policy");
		expect(card.textContent).toContain("providers2.overview.cooldownActiveLabel");
		// Empty snapshot → a real 0, not "—".
		expect(screen.getByTestId("providers2-overview-cooldown-active").textContent).toContain("0");
	});

	it("should display API Key count", () => {
		render(<OverviewTab provider={mockProvider} />);

		const keysSection = screen.getByTestId("providers2-overview-keys");
		expect(keysSection.textContent).toContain("3");
	});

	it("should display Models count", () => {
		render(<OverviewTab provider={mockProvider} />);

		const modelsSection = screen.getByTestId("providers2-overview-models");
		expect(modelsSection.textContent).toContain("47");
	});

	it("should display Retry Policy summary", () => {
		render(<OverviewTab provider={mockProvider} />);

		const retrySection = screen.getByTestId("providers2-overview-retry");
		expect(retrySection.textContent).toContain("3");
		expect(retrySection.textContent).toContain("1000ms");
		expect(retrySection.textContent).toContain("30000ms");
	});

	it("should render Cooldown Policy summary using default copy when no policy is set", () => {
		const noCooldown = { ...mockProvider, cooldown_policy: undefined };
		render(<OverviewTab provider={noCooldown} />);

		const cooldownSection = screen.getByTestId("providers2-overview-cooldown-policy");
		expect(cooldownSection.textContent).toContain("providers2.overview.cooldownPolicyUsingDefault");
	});

	it("should show noModels suggestion when models_count is 0", () => {
		render(<OverviewTab provider={providerWithManyKeys} />);

		expect(screen.getByTestId("providers2-overview-suggestion-noModels")).not.toBeNull();
	});

	it("should show multipleKeysNoRetries suggestion when many keys and zero retries", () => {
		render(<OverviewTab provider={providerWithManyKeys} />);

		expect(screen.getByTestId("providers2-overview-suggestion-multipleKeysNoRetries")).not.toBeNull();
	});

	it("should show multipleKeysNoCooldown suggestion when many keys and no cooldown", () => {
		render(<OverviewTab provider={providerWithManyKeys} />);

		expect(screen.getByTestId("providers2-overview-suggestion-multipleKeysNoCooldown")).not.toBeNull();
	});

	it("should not render any suggestions when the provider is well-configured", () => {
		const wellConfigured: OverviewTabProps["provider"] = {
			...mockProvider,
			keys_count: 3,
			models_count: 47,
			network_config: { ...(mockProvider.network_config as NonNullable<OverviewTabProps["provider"]["network_config"]>), max_retries: 3 },
			cooldown_policy: {
				rate_limit: { match: [{ status_code: 429 }], match_mode: "any", ttl_seconds: 60, enabled: true },
			},
		};
		render(<OverviewTab provider={wellConfigured} />);

		expect(screen.queryByTestId("providers2-overview-suggestions")).toBeNull();
	});

	it("should call onNavigateTab when a card's Manage button is clicked", () => {
		const navigate = vi.fn();
		render(<OverviewTab provider={mockProvider} onNavigateTab={navigate} />);

		const manageBtn = screen.getByTestId("providers2-overview-keys-manage");
		manageBtn.click();

		expect(navigate).toHaveBeenCalledWith("keys");
	});

	it("puts a drillable health line above the rest of the overview", () => {
		const navigate = vi.fn();
		mocks.usageEntries = [{ model: "gpt-4o", key_id: "key-1", requests: 100, errors: 5, total_tokens: 0 }];
		render(<OverviewTab provider={mockProvider} onNavigateTab={navigate} />);

		const health = screen.getByTestId("providers2-overview-health");
		const suggestions = screen.getByTestId("providers2-overview-tab").firstElementChild;
		expect(health).toBe(suggestions);

		// Gate / cooling drill into their tabs; the error rate links to the logs.
		fireEvent.click(screen.getByTestId("providers2-overview-health-gate"));
		expect(navigate).toHaveBeenCalledWith("capacity");
		fireEvent.click(screen.getByTestId("providers2-overview-health-cooling"));
		expect(navigate).toHaveBeenCalledWith("cooldown");
		const link = screen.getByTestId("providers2-overview-health-error-rate");
		expect(link.textContent).toContain("5.0%");
		expect(link.getAttribute("href")).toBe("/workspace/logs?providers=openai");
	});
});