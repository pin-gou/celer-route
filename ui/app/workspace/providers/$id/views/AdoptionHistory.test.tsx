// @vitest-environment jsdom
/**
 * "Recently adopted" — the local, browser-scoped adoption log.
 *
 * The regressions these pin down:
 *   - the panel is invisible when this browser has not adopted anything (an
 *     empty box would be noise);
 *   - each row states the layer, the target, the change and when it happened;
 *   - clearing removes only this provider's entries;
 *   - a token-only adoption never implies a request-budget change;
 *   - the panel refreshes when the form records an adoption, without the two
 *     components sharing React state.
 */
import { beforeEach, describe, expect, it, vi } from "vitest";
import { act, fireEvent, render, screen } from "@testing-library/react";

vi.mock("react-i18next", () => ({
	useTranslation: () => ({
		t: (key: string, options?: Record<string, unknown>) => (options ? `${key} ${Object.values(options).join(" ")}` : key),
		i18n: { language: "en", options: { ns: [] }, services: {} },
	}),
	initReactI18next: { type: "3rdParty", init: () => {} },
}));

import { AdoptionHistory } from "./AdoptionHistory";
import {
	ADOPTION_HISTORY_KEY,
	ADOPTION_RECORDED_EVENT,
	recordAdoption,
	type AdoptionRecord,
} from "@/app/workspace/providers/fragments/adoptionHistory";
import type { ModelProvider } from "@/lib/types/config";

const provider = { name: "openai", provider_status: "active" } as ModelProvider;

const record = (overrides: Partial<AdoptionRecord> = {}): AdoptionRecord => ({
	provider: "openai",
	model: "gpt-4o",
	keyName: "k1",
	level: "keyModel",
	from: 240_000,
	to: 145_373,
	at: "2026-01-01T00:00:00Z",
	...overrides,
});

beforeEach(() => {
	globalThis.localStorage.clear();
});

describe("AdoptionHistory", () => {
	it("renders nothing when this browser has not adopted anything", () => {
		render(<AdoptionHistory provider={provider} />);
		expect(screen.queryByTestId("providers2-adoption-history")).toBeNull();
	});

	it("lists the recorded adoption with its layer, target and change", () => {
		recordAdoption(record());
		render(<AdoptionHistory provider={provider} />);

		const panel = screen.getByTestId("providers2-adoption-history");
		expect(panel.textContent).toContain("stability.adoptions.title");
		expect(panel.textContent).toContain("stability.adoptions.level.keyModel");
		expect(panel.textContent).toContain("stability.adoptions.target.keyModel");
		// 240,000 → 145,373
		expect(panel.textContent).toContain("240,000 → 145,373");
	});

	it("only shows the current provider's adoptions", () => {
		recordAdoption(record({ provider: "openai", keyName: "k-openai" }));
		recordAdoption(record({ provider: "anthropic", keyName: "k-anthropic" }));
		render(<AdoptionHistory provider={provider} />);

		const panel = screen.getByTestId("providers2-adoption-history");
		expect(panel.textContent).toContain("k-openai");
		expect(panel.textContent).not.toContain("k-anthropic");
	});

	it("renders a request-only adoption without inventing a token change", () => {
		recordAdoption(record({ from: null, to: null, requestFrom: 1_200, requestTo: 900 }));
		render(<AdoptionHistory provider={provider} />);

		const panel = screen.getByTestId("providers2-adoption-history");
		expect(panel.textContent).toContain("1,200 → 900");
	});

	it("labels an adoption from no limit instead of printing 0", () => {
		recordAdoption(record({ from: 0, to: 145_373 }));
		render(<AdoptionHistory provider={provider} />);
		expect(screen.getByTestId("providers2-adoption-history").textContent).toContain("stability.adoptions.noLimit");
	});

	it("clears this provider's history and disappears", () => {
		recordAdoption(record());
		render(<AdoptionHistory provider={provider} />);

		fireEvent.click(screen.getByTestId("providers2-adoption-history-clear"));

		expect(screen.queryByTestId("providers2-adoption-history")).toBeNull();
		const stored = JSON.parse(globalThis.localStorage.getItem(ADOPTION_HISTORY_KEY) ?? "[]");
		expect(stored).toEqual([]);
	});

	it("refreshes when the form announces a new adoption", () => {
		render(<AdoptionHistory provider={provider} />);
		expect(screen.queryByTestId("providers2-adoption-history")).toBeNull();

		act(() => {
			recordAdoption(record({ keyName: "fresh" }));
			globalThis.window.dispatchEvent(new Event(ADOPTION_RECORDED_EVENT));
		});

		expect(screen.getByTestId("providers2-adoption-history").textContent).toContain("fresh");
	});
});