// @vitest-environment jsdom
/**
 * ProviderUsageCard — per model × key breakdown.
 *
 * Pins the honest labelling of unattributable rows: upstream failures are
 * logged without a key (only successful requests record `selected_key_id`),
 * so a row with errors and no key must NOT read "(no key)" — that says no
 * credential was involved, when in fact we simply did not record which one.
 */
import { describe, expect, it, vi } from "vitest";
import { render, screen } from "@testing-library/react";

vi.mock("react-i18next", () => ({
	useTranslation: () => ({
		t: (key: string, options?: Record<string, unknown>) => (options ? `${key} ${Object.values(options).join(" ")}` : key),
		i18n: { language: "en", options: { ns: [] }, services: {} },
	}),
	initReactI18next: { type: "3rdParty", init: () => {} },
}));

import { ProviderUsageCard } from "./ProviderUsageCard";
import type { ProviderUsageEntry } from "@/lib/store/apis/providerUsageApi";

const entry = (overrides: Partial<ProviderUsageEntry> = {}): ProviderUsageEntry => ({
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

const renderCard = (entries: ProviderUsageEntry[]) => render(<ProviderUsageCard usage={{ entries, isLoading: false, hasError: false }} />);

describe("ProviderUsageCard attribution labels", () => {
	it("labels an errored keyless row as unattributed instead of '(no key)'", () => {
		renderCard([entry({ key_id: "", key_name: "", errors: 305, successes: 0, requests: 305 })]);

		const cell = screen.getByTestId("providers2-usage-key-unattributed");
		expect(cell.textContent).toBe("fragments.providerUsage.unattributedKey");
		expect(cell.getAttribute("title")).toContain("fragments.providerUsage.unattributedKeyHint");
		expect(screen.queryByText("fragments.providerUsage.noKey")).toBeNull();
	});

	it("keeps '(no key)' for a keyless row that only had successes/cancellations", () => {
		renderCard([entry({ key_id: "", key_name: "", errors: 0, successes: 4, requests: 4 })]);

		expect(screen.getByText("fragments.providerUsage.noKey")).toBeTruthy();
		expect(screen.queryByTestId("providers2-usage-key-unattributed")).toBeNull();
	});

	it("still shows the real key when one was recorded", () => {
		renderCard([entry({ key_id: "key-1", key_name: "primary", errors: 3 })]);

		expect(screen.getByText("primary")).toBeTruthy();
		expect(screen.queryByTestId("providers2-usage-key-unattributed")).toBeNull();
	});

	it("names an unknown model instead of a bare dash", () => {
		renderCard([entry({ model: "" })]);

		expect(screen.getByText("fragments.providerUsage.unknownModel")).toBeTruthy();
	});

	it("explains the attribution gap once above the table", () => {
		renderCard([entry({ key_id: "", key_name: "", errors: 2 })]);

		expect(screen.getByTestId("providers2-usage-unattributed-note").textContent).toBe("fragments.providerUsage.unattributedKeyHint");
	});
});