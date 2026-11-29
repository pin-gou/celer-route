// @vitest-environment jsdom
/**
 * CapacityGateFormFragment — the 容量闸门 half of the provider policy.
 *
 * It owns `capacity` and `learning` only. The contract these tests pin down:
 *   - the submitted payload must contain neither `rate_limit`, `quota` nor
 *     `escalation` changes — a gate save must not rewrite the cooldown rules,
 *     and a stored rule must survive untouched;
 *   - an absent section means "inherit": the key must not be sent;
 *   - `off` submits exactly `{ enabled: false }`;
 *   - learned estimates are adopted at the level the gate enforces
 *     (key-scoped → that credential's override, never the shared default);
 *   - "restore global default" clears ONLY the gate's sections.
 */
import { beforeEach, describe, expect, it, vi } from "vitest";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";

const mocks = vi.hoisted(() => ({
	updateProvider: vi.fn(),
	providerKeys: [
		{ id: "key-1-id", name: "key-1" },
		{ id: "key-2-id", name: "key-2" },
	],
	learnedLimits: [] as Array<Record<string, unknown>>,
	models: [{ name: "gpt-4o" }, { name: "gpt-4o-mini" }] as Array<Record<string, unknown>>,
	toast: {
		success: vi.fn(),
		error: vi.fn(),
		info: vi.fn(),
		warning: vi.fn(),
	},
}));

vi.mock("react-i18next", () => ({
	useTranslation: () => ({
		t: (key: string, options?: Record<string, unknown>) => (options ? `${key} ${Object.values(options).join(" ")}` : key),
		i18n: { language: "en", options: { ns: [] }, services: {} },
	}),
	initReactI18next: { type: "3rdParty", init: () => {} },
}));

vi.mock("sonner", () => ({
	toast: mocks.toast,
}));

vi.mock("@/lib/store", () => ({
	useAppDispatch: () => vi.fn(),
	setProviderFormDirtyState: (dirty: boolean) => ({ type: "test/providerFormDirtyState", payload: dirty }),
	getErrorMessage: (error: unknown) => String(error),
}));

vi.mock("@/lib/store/apis/providersApi", async (importOriginal) => {
	const actual = await importOriginal<typeof import("@/lib/store/apis/providersApi")>();
	return {
		...actual,
		useUpdateProviderMutation: () => [mocks.updateProvider, { isLoading: false }],
		useGetProviderKeysQuery: () => ({ data: mocks.providerKeys, isLoading: false, error: undefined }),
		useGetModelsQuery: () => ({
			data: { models: mocks.models, total: mocks.models.length },
			isLoading: false,
			error: undefined,
		}),
	};
});

vi.mock("@/lib/rbac", async (importOriginal) => {
	const actual = await importOriginal<typeof import("@/lib/rbac")>();
	return { ...actual, useRbac: () => true };
});

vi.mock("@/lib/store/apis/pluginsApi", async (importOriginal) => {
	const actual = await importOriginal<typeof import("@/lib/store/apis/pluginsApi")>();
	return {
		...actual,
		useGetPluginQuery: () => ({ data: undefined }),
		useGetLearnedLimitsQuery: () => ({
			data: {
				plugin: "provider-cooldown",
				count: mocks.learnedLimits.length,
				windowSeconds: 60,
				limits: mocks.learnedLimits,
			},
			error: undefined,
		}),
	};
});

import { CapacityGateFormFragment } from "../capacityGateFormFragment";
import { ADOPTION_HISTORY_KEY, readAdoptions } from "../adoptionHistory";
import type { CooldownPolicy, ModelProvider } from "@/lib/types/config";

const baseProvider = (cooldownPolicy?: CooldownPolicy): ModelProvider =>
	({
		name: "openai",
		provider_status: "active",
		...(cooldownPolicy === undefined ? {} : { cooldown_policy: cooldownPolicy }),
	}) as ModelProvider;

function resetToasts() {
	for (const fn of Object.values(mocks.toast)) fn.mockReset();
}

const RATE_LIMIT_RULE: NonNullable<CooldownPolicy["rate_limit"]> = {
	match: [{ status_code: 429 }],
	match_mode: "any",
	ttl_seconds: 60,
};

const submittedPolicy = () => {
	const call = mocks.updateProvider.mock.calls.at(0);
	if (!call) throw new Error("updateProvider was not called");
	return (call[0] as { cooldown_policy: Record<string, unknown> | null }).cooldown_policy;
};

async function save() {
	const button = screen.getByTestId("provider-capacity-save-button") as HTMLButtonElement;
	// RHF validates asynchronously after a change; the button stays disabled
	// until that first validation resolves, so wait for it before clicking.
	await waitFor(() => expect(button.disabled).toBe(false));
	fireEvent.click(button);
	await waitFor(() => expect(mocks.updateProvider).toHaveBeenCalledTimes(1));
}

function openSection(capability: "capacity" | "learning") {
	fireEvent.click(screen.getByTestId(`providercooldown-${capability}-accordion-trigger`));
}

/**
 * One aggregate estimate and one per-credential estimate for the same
 * (provider, model). The learner reports both levels because the capacity gate
 * can enforce either — and they must never be mixed.
 */
function defaultLearnedLimits() {
	return [
		{
			provider: "openai",
			model: "gpt-4o",
			scope: "provider_model",
			keyName: null,
			sampleCount: 12,
			keyCount: 2,
			estimatedTokenLimit: 5000,
			windowSeconds: 60,
			lowerBound: 4800,
			upperBound: 5200,
			confidence: "high",
			requestSampleCount: 6,
			estimatedRequestLimit: 120,
			requestLowerBound: 100,
			requestUpperBound: 121,
			requestConfidence: "medium",
			limiterDimension: "tpm",
			firstSeen: "2026-01-01T00:00:00Z",
			lastSeen: "2026-01-02T00:00:00Z",
		},
		{
			provider: "openai",
			model: "gpt-4o",
			scope: "key_model",
			keyName: "key-1",
			sampleCount: 10,
			keyCount: 1,
			estimatedTokenLimit: 2000,
			windowSeconds: 60,
			lowerBound: 1900,
			upperBound: 2100,
			confidence: "medium",
			requestSampleCount: 5,
			estimatedRequestLimit: 20,
			requestLowerBound: 19,
			requestUpperBound: 21,
			requestConfidence: "low",
			limiterDimension: "tpm",
			firstSeen: "2026-01-01T00:00:00Z",
			lastSeen: "2026-01-02T00:00:00Z",
		},
	];
}

describe("CapacityGateFormFragment — tri-state payload", () => {
	beforeEach(() => {
		mocks.updateProvider.mockReset();
		mocks.updateProvider.mockImplementation(() => ({ unwrap: () => Promise.resolve({}) }));
		mocks.learnedLimits = defaultLearnedLimits();
	});

	it("custom: submits a fully-populated capacity object", async () => {
		render(<CapacityGateFormFragment provider={baseProvider()} />);
		openSection("capacity");
		fireEvent.click(screen.getByTestId("providercooldown-capacity-card-mode-custom"));
		fireEvent.change(screen.getByTestId("providercooldown-capacity-token-limit"), { target: { value: "1234" } });

		await save();

		expect(submittedPolicy()?.capacity).toEqual({
			enabled: true,
			token_limit: 1234,
			request_limit: 0,
			window_seconds: 60,
			headroom: 0.9,
			scope: "provider",
			action: "fallback",
		});
		// The cooldown rules are not this form's business.
		expect(submittedPolicy()).not.toHaveProperty("rate_limit");
	});

	it("off: submits exactly { enabled: false } for the learner", async () => {
		render(<CapacityGateFormFragment provider={baseProvider()} />);
		openSection("learning");
		fireEvent.click(screen.getByTestId("providercooldown-learning-card-mode-disabled"));

		await save();

		expect(submittedPolicy()?.learning).toEqual({ enabled: false });
	});

	it("submits an explicit disable as exactly { enabled: false }", async () => {
		render(
			<CapacityGateFormFragment
				provider={baseProvider({
					// An inherited value that is NOT sent back verbatim once the
					// operator explicitly turns the gate off.
					capacity: { enabled: true, token_limit: 100, window_seconds: 60, headroom: 0.5 },
				} as unknown as CooldownPolicy)}
			/>,
		);
		openSection("capacity");
		fireEvent.click(screen.getByTestId("providercooldown-capacity-card-mode-disabled"));

		await save();

		// Not an omission and not a rewrite: an explicit "off" for this provider.
		expect(submittedPolicy()?.capacity).toEqual({ enabled: false });
	});

	it("editing the gate keeps the cooldown rules untouched", async () => {
		const quota = {
			match: [{ status_code: 429, message_contains: ["insufficient_quota"] }],
			match_mode: "any" as const,
			ttl_seconds: 600,
		};
		render(
			<CapacityGateFormFragment
				provider={baseProvider({
					rate_limit: RATE_LIMIT_RULE,
					quota,
					escalation: { enabled: true, max_multiplier: 4 },
				})}
			/>,
		);
		openSection("capacity");
		fireEvent.click(screen.getByTestId("providercooldown-capacity-card-mode-custom"));
		fireEvent.change(screen.getByTestId("providercooldown-capacity-token-limit"), { target: { value: "100" } });

		await save();

		const policy = submittedPolicy();
		expect(policy?.rate_limit).toEqual(RATE_LIMIT_RULE);
		expect(policy?.quota).toEqual(quota);
		expect(policy?.escalation).toEqual({ enabled: true, max_multiplier: 4 });
	});

	it("adopting a learned limit prefills both budgets for the matching level", async () => {
		render(
			<CapacityGateFormFragment
				provider={baseProvider({ capacity: { enabled: true, scope: "provider_model", window_seconds: 60 } } as unknown as CooldownPolicy)}
			/>,
		);
		openSection("learning");
		fireEvent.click(screen.getByTestId("providercooldown-learning-adopt-gpt-4o"));

		await waitFor(() => expect(screen.getByTestId("providercooldown-capacity-token-limit")).toBeTruthy());
		expect((screen.getByTestId("providercooldown-capacity-token-limit") as HTMLInputElement).value).toBe("5000");
		// The request budget learned from RPM rejections is adopted too.
		expect((screen.getByTestId("providercooldown-capacity-request-limit") as HTMLInputElement).value).toBe("120");

		await save();
		expect(submittedPolicy()?.capacity).toMatchObject({ enabled: true, token_limit: 5000, request_limit: 120 });
	});
});

/**
 * Learning levels vs the capacity gate's scope, plus the per-key limit editor.
 *
 * The learner reports two levels and the gate enforces exactly one of them, so
 * the panel must only offer the matching level: an aggregate estimate written
 * into a key-scoped gate multiplies the budget by the number of keys.
 */
describe("CapacityGateFormFragment — learning scopes and per-key limits", () => {
	beforeEach(() => {
		mocks.updateProvider.mockReset();
		mocks.updateProvider.mockImplementation(() => ({ unwrap: () => Promise.resolve({}) }));
		mocks.learnedLimits = defaultLearnedLimits();
	});

	it("records the adoption in the local history with its layer, target and change", () => {
		globalThis.localStorage.clear();
		mocks.learnedLimits = defaultLearnedLimits();
		render(
			<CapacityGateFormFragment
				provider={baseProvider({ capacity: { enabled: true, scope: "provider_model", window_seconds: 60 } } as unknown as CooldownPolicy)}
			/>,
		);
		openSection("learning");
		fireEvent.click(screen.getByTestId("providercooldown-learning-adopt-gpt-4o"));

		// The capacity tab reads this back to answer "what did I change last
		// time". Both dimensions are recorded because the estimate carried both.
		const rows = readAdoptions();
		expect(rows).toHaveLength(1);
		expect(rows[0]).toMatchObject({
			provider: "openai",
			model: "gpt-4o",
			level: "provider",
			to: 5000,
			requestTo: 120,
		});
		globalThis.localStorage.clear();
	});

	it("does not record an adoption when the estimate carries no number to adopt", () => {
		globalThis.localStorage.clear();
		mocks.learnedLimits = [
			{
				...defaultLearnedLimits()[0],
				estimatedTokenLimit: null,
				estimatedRequestLimit: null,
				sampleCount: 1,
				requestSampleCount: 0,
				confidence: "insufficient",
			},
		];
		render(
			<CapacityGateFormFragment
				provider={baseProvider({ capacity: { enabled: true, scope: "provider_model", window_seconds: 60 } } as unknown as CooldownPolicy)}
			/>,
		);
		openSection("learning");
		const button = screen.getByTestId("providercooldown-learning-adopt-gpt-4o") as HTMLButtonElement;
		expect(button.disabled).toBe(true);
		expect(globalThis.localStorage.getItem(ADOPTION_HISTORY_KEY)).toBeNull();
	});

	it("provider scope explains that there is no adoptable estimate", () => {
		render(
			<CapacityGateFormFragment
				provider={baseProvider({ capacity: { enabled: true, scope: "provider", token_limit: 1000 } } as unknown as CooldownPolicy)}
			/>,
		);
		openSection("learning");

		expect(screen.getByTestId("providercooldown-learning-scope-provider-hint")).toBeTruthy();
		expect(screen.queryByTestId("providercooldown-learning-adopt-gpt-4o")).toBeNull();
	});

	it("key scope adopts a per-credential estimate into that key's model, not the credential or the shared default", async () => {
		render(
			<CapacityGateFormFragment
				provider={baseProvider({ capacity: { enabled: true, scope: "key", window_seconds: 60 } } as unknown as CooldownPolicy)}
			/>,
		);
		openSection("learning");

		// The aggregate row is not offered under a key-scoped gate.
		expect(screen.queryByTestId("providercooldown-learning-suggestion-gpt-4o")).toBeNull();
		expect(screen.getByTestId("providercooldown-learning-suggestion-key-1|gpt-4o")).toBeTruthy();

		// The default target is the narrowest layer (this model only).
		fireEvent.click(screen.getByTestId("providercooldown-learning-scope-model-key-1|gpt-4o"));
		fireEvent.click(screen.getByTestId("providercooldown-learning-adopt-key-1|gpt-4o"));

		await waitFor(() => expect(screen.getByTestId("providercooldown-capacity-key-model-row-key-1-gpt-4o")).toBeTruthy());
		// The estimate belongs to (key-1, gpt-4o), so it lands on exactly that
		// pair's override.
		expect((screen.getByTestId("providercooldown-capacity-key-model-token-key-1-gpt-4o") as HTMLInputElement).value).toBe("2000");
		expect((screen.getByTestId("providercooldown-capacity-key-model-request-key-1-gpt-4o") as HTMLInputElement).value).toBe("20");
		// Neither the credential-level value nor the shared default is touched:
		// one model's budget must not be granted to every sibling.
		expect((screen.getByTestId("providercooldown-capacity-token-limit") as HTMLInputElement).value).toBe("");
		expect((screen.getByTestId("providercooldown-capacity-key-limit-token-key-1") as HTMLInputElement).value).toBe("");
		expect((screen.getByTestId("providercooldown-capacity-key-limit-token-key-2") as HTMLInputElement).value).toBe("");

		await save();
		expect(submittedPolicy()?.capacity).toMatchObject({
			enabled: true,
			scope: "key",
			key_limits: { "key-1": { models: { "gpt-4o": { token_limit: 2000, request_limit: 20 } } } },
		});
		expect(((submittedPolicy() ?? {}).capacity as Record<string, unknown>).token_limit).toBeUndefined();
	});

	it("lets the operator widen a learned estimate to the whole credential", async () => {
		render(
			<CapacityGateFormFragment
				provider={baseProvider({
					capacity: {
						enabled: true,
						scope: "key",
						window_seconds: 60,
						key_limits: { "key-1": { models: { "gpt-4o": { token_limit: 1 } } } },
					},
				} as unknown as CooldownPolicy)}
			/>,
		);
		openSection("learning");

		fireEvent.click(screen.getByTestId("providercooldown-learning-scope-all-key-1|gpt-4o"));
		fireEvent.click(screen.getByTestId("providercooldown-learning-adopt-key-1|gpt-4o"));

		await waitFor(() => expect(screen.getByTestId("providercooldown-capacity-key-limit-token-key-1")).toBeTruthy());
		expect((screen.getByTestId("providercooldown-capacity-key-limit-token-key-1") as HTMLInputElement).value).toBe("2000");

		await save();
		// A credential-level write is shadowed by the per-model override, so
		// adopting "all models" drops it — otherwise the model the estimate came
		// from would keep its 1-token budget while the toast claimed success.
		expect(submittedPolicy()?.capacity).toMatchObject({
			enabled: true,
			scope: "key",
			key_limits: { "key-1": { token_limit: 2000, request_limit: 20 } },
		});
	});

	it("per-key overrides are editable and an emptied field removes the entry", async () => {
		render(
			<CapacityGateFormFragment
				provider={baseProvider({
					capacity: {
						enabled: true,
						scope: "key",
						token_limit: 1000,
						key_limits: { "key-1": { token_limit: 5 } },
					},
				} as unknown as CooldownPolicy)}
			/>,
		);
		openSection("capacity");

		await waitFor(() => expect(screen.getByTestId("providercooldown-capacity-key-limit-token-key-1")).toBeTruthy());
		expect((screen.getByTestId("providercooldown-capacity-key-limit-token-key-1") as HTMLInputElement).value).toBe("5");
		// A key without an override starts blank (= inherit).
		expect((screen.getByTestId("providercooldown-capacity-key-limit-token-key-2") as HTMLInputElement).value).toBe("");

		fireEvent.change(screen.getByTestId("providercooldown-capacity-key-limit-token-key-2"), { target: { value: "50" } });
		fireEvent.change(screen.getByTestId("providercooldown-capacity-key-limit-token-key-1"), { target: { value: "" } });

		await save();
		expect(((submittedPolicy() ?? {}).capacity as Record<string, unknown>).key_limits).toEqual({ "key-2": { token_limit: 50 } });
	});

	it("shows the request estimate when the token estimate is still missing", () => {
		mocks.learnedLimits = [
			{
				provider: "openai",
				model: "gpt-4o",
				scope: "provider_model",
				keyName: null,
				sampleCount: 0,
				keyCount: 2,
				estimatedTokenLimit: null,
				windowSeconds: 60,
				lowerBound: null,
				upperBound: null,
				confidence: "insufficient",
				requestSampleCount: 8,
				estimatedRequestLimit: 120,
				requestLowerBound: 100,
				requestUpperBound: 121,
				requestConfidence: "high",
				limiterDimension: "rpm",
				firstSeen: "2026-01-01T00:00:00Z",
				lastSeen: "2026-01-02T00:00:00Z",
			},
		];
		render(
			<CapacityGateFormFragment
				provider={baseProvider({ capacity: { enabled: true, scope: "provider_model", window_seconds: 60 } } as unknown as CooldownPolicy)}
			/>,
		);
		openSection("learning");

		expect(screen.getByTestId("providercooldown-learning-token-gpt-4o").textContent).toContain(
			"cooldownCapability.learning.noTokenEstimate",
		);
		expect(screen.getByTestId("providercooldown-learning-request-gpt-4o").textContent).toContain(
			"cooldownCapability.learning.requestEstimate",
		);
		// The request budget alone is still adoptable.
		const adopt = screen.getByTestId("providercooldown-learning-adopt-gpt-4o") as HTMLButtonElement;
		expect(adopt.disabled).toBe(false);
	});

	it("disables adopt when neither budget has an estimate", () => {
		mocks.learnedLimits = [
			{
				provider: "openai",
				model: "gpt-4o",
				scope: "provider_model",
				keyName: null,
				sampleCount: 1,
				keyCount: 1,
				estimatedTokenLimit: null,
				windowSeconds: 60,
				lowerBound: null,
				upperBound: null,
				confidence: "insufficient",
				requestSampleCount: 1,
				estimatedRequestLimit: null,
				requestLowerBound: null,
				requestUpperBound: null,
				requestConfidence: "insufficient",
				limiterDimension: "unknown",
				firstSeen: "2026-01-01T00:00:00Z",
				lastSeen: "2026-01-02T00:00:00Z",
			},
		];
		render(
			<CapacityGateFormFragment
				provider={baseProvider({ capacity: { enabled: true, scope: "provider_model", window_seconds: 60 } } as unknown as CooldownPolicy)}
			/>,
		);
		openSection("learning");

		const adopt = screen.getByTestId("providercooldown-learning-adopt-gpt-4o") as HTMLButtonElement;
		expect(adopt.disabled).toBe(true);
	});

	it("strips per-key overrides when the scope is not key", async () => {
		render(
			<CapacityGateFormFragment
				provider={baseProvider({
					rate_limit: RATE_LIMIT_RULE,
					capacity: {
						enabled: true,
						scope: "provider_model",
						token_limit: 1000,
						key_limits: { "key-1": { token_limit: 5 } },
					},
				} as unknown as CooldownPolicy)}
			/>,
		);
		openSection("capacity");
		fireEvent.change(screen.getByTestId("providercooldown-capacity-token-limit"), { target: { value: "2000" } });

		await save();
		// The backend rejects key_limits under any other scope, so the payload
		// must not carry them even when an older config stored some.
		expect(submittedPolicy()?.capacity).not.toHaveProperty("key_limits");
	});
});

/**
 * The capacity gate's budget unit multiplies the limit, and the per-model
 * override is the narrowest of three layers. Both are easy to misread, so the
 * UI has to state the consequence and keep the override on the credential it
 * belongs to.
 */
describe("CapacityGateFormFragment — budget unit preview and per-model overrides", () => {
	beforeEach(() => {
		mocks.updateProvider.mockReset();
		mocks.updateProvider.mockImplementation(() => ({ unwrap: () => Promise.resolve({}) }));
		mocks.learnedLimits = [];
		mocks.models = [{ name: "gpt-4o" }, { name: "gpt-4o-mini" }];
	});

	it("spells out the budget count and the aggregate limit", () => {
		const { unmount } = render(
			<CapacityGateFormFragment
				provider={baseProvider({
					capacity: { enabled: true, scope: "key", token_limit: 1000, request_limit: 10, window_seconds: 60 },
				} as unknown as CooldownPolicy)}
			/>,
		);
		openSection("capacity");

		// 2 keys × 2 models = 4 budgets; 1,000 tokens each = 4,000 aggregate.
		const preview = screen.getByTestId("providercooldown-capacity-scope-preview");
		expect(preview.textContent).toContain("4");
		const total = screen.getByTestId("providercooldown-capacity-scope-total");
		expect(total.textContent).toContain("4,000");
		expect(total.textContent).toContain("40");
		unmount();

		// Under the whole-provider unit the multiplier disappears.
		render(
			<CapacityGateFormFragment
				provider={baseProvider({
					capacity: { enabled: true, scope: "provider", token_limit: 1000, request_limit: 10, window_seconds: 60 },
				} as unknown as CooldownPolicy)}
			/>,
		);
		openSection("capacity");
		expect(screen.getByTestId("providercooldown-capacity-scope-preview").textContent).toContain("1");
		const singleTotal = screen.getByTestId("providercooldown-capacity-scope-total");
		expect(singleTotal.textContent).toContain("1,000");
		expect(singleTotal.textContent).not.toContain("4,000");
	});

	it("edits a per-model override inside a credential and submits it nested", async () => {
		render(
			<CapacityGateFormFragment
				provider={baseProvider({
					capacity: {
						enabled: true,
						scope: "key",
						token_limit: 1000,
						key_limits: { "key-1": { token_limit: 500 } },
					},
				} as unknown as CooldownPolicy)}
			/>,
		);
		openSection("capacity");

		await waitFor(() => expect(screen.getByTestId("providercooldown-capacity-key-model-add-key-1")).toBeTruthy());
		fireEvent.click(screen.getByTestId("providercooldown-capacity-key-model-add-key-1"));

		const tokenInput = screen.getByTestId("providercooldown-capacity-key-model-token-key-1-gpt-4o") as HTMLInputElement;
		// Seeded from the credential-level value, so the operator edits a real
		// baseline instead of an empty entry.
		expect(tokenInput.value).toBe("500");
		fireEvent.change(tokenInput, { target: { value: "50" } });

		await save();
		expect(((submittedPolicy() ?? {}).capacity as Record<string, unknown>).key_limits).toEqual({
			"key-1": { token_limit: 500, models: { "gpt-4o": { token_limit: 50 } } },
		});
	});

	it("removing a per-model override keeps the credential-level limits", async () => {
		render(
			<CapacityGateFormFragment
				provider={baseProvider({
					capacity: {
						enabled: true,
						scope: "key",
						token_limit: 1000,
						key_limits: {
							"key-1": { token_limit: 500, models: { "gpt-4o": { token_limit: 50 } } },
						},
					},
				} as unknown as CooldownPolicy)}
			/>,
		);
		openSection("capacity");

		await waitFor(() => expect(screen.getByTestId("providercooldown-capacity-key-model-remove-key-1-gpt-4o")).toBeTruthy());
		fireEvent.click(screen.getByTestId("providercooldown-capacity-key-model-remove-key-1-gpt-4o"));

		await save();
		expect(((submittedPolicy() ?? {}).capacity as Record<string, unknown>).key_limits).toEqual({
			"key-1": { token_limit: 500 },
		});
	});
});

/**
 * What a learned suggestion actually says.
 *
 * The learner reports the interval it bracketed the limit into, and a point
 * estimate only sometimes exists (the backend drops a 0 estimate while still
 * reporting "high confidence", because confidence counts samples). A row that
 * printed "high confidence · no estimate" and nothing else described nothing
 * an operator could act on.
 */
describe("CapacityGateFormFragment — learned suggestion details", () => {
	beforeEach(() => {
		mocks.updateProvider.mockReset();
		mocks.updateProvider.mockImplementation(() => ({ unwrap: () => Promise.resolve({}) }));
		mocks.learnedLimits = [];
		mocks.models = [{ name: "gpt-4o" }, { name: "gpt-4o-mini" }];
	});

	const intervalOnlyEntry = (overrides: Record<string, unknown> = {}) => ({
		provider: "openai",
		model: "gpt-4o",
		scope: "key_model",
		keyName: "key-1",
		sampleCount: 50,
		keyCount: 1,
		// The backend's `omitempty` drops a 0 estimate, so this is what a
		// sample-rich pair with no usable estimate actually looks like.
		estimatedTokenLimit: null,
		windowSeconds: 60,
		lowerBound: null,
		upperBound: 461715,
		confidence: "high",
		requestSampleCount: 0,
		estimatedRequestLimit: null,
		requestLowerBound: null,
		requestUpperBound: null,
		requestConfidence: "insufficient",
		limiterDimension: "unknown",
		firstSeen: "2026-01-01T00:00:00Z",
		lastSeen: "2026-01-02T00:00:00Z",
		...overrides,
	});

	it("shows the interval and withholds confidence when there is no point estimate", () => {
		mocks.learnedLimits = [intervalOnlyEntry()];
		render(
			<CapacityGateFormFragment
				provider={baseProvider({ capacity: { enabled: true, scope: "key", window_seconds: 60 } } as unknown as CooldownPolicy)}
			/>,
		);
		openSection("learning");

		const row = "key-1|gpt-4o";
		expect(screen.getByTestId(`providercooldown-learning-interval-only-${row}`).textContent).toContain("intervalOnly");
		// Confidence describes a point estimate; without one it is not shown.
		expect(screen.queryByTestId("providercooldown-learning-confidence-high")).toBeNull();
		const range = screen.getByTestId(`providercooldown-learning-token-range-${row}`);
		expect(range.textContent).toContain("461,715");
	});

	it("shows both the point estimate and its interval when both exist", () => {
		mocks.learnedLimits = [intervalOnlyEntry({ estimatedTokenLimit: 145373, lowerBound: 120000, upperBound: 1374037 })];
		render(
			<CapacityGateFormFragment
				provider={baseProvider({ capacity: { enabled: true, scope: "key", window_seconds: 60 } } as unknown as CooldownPolicy)}
			/>,
		);
		openSection("learning");

		const row = "key-1|gpt-4o";
		expect(screen.getByTestId("providercooldown-learning-confidence-high")).toBeTruthy();
		expect(screen.getByTestId(`providercooldown-learning-token-${row}`).textContent).toContain("145,373");
		const range = screen.getByTestId(`providercooldown-learning-token-range-${row}`);
		expect(range.textContent).toContain("120,000");
		expect(range.textContent).toContain("1,374,037");
	});

	it("converts the estimate into the gate's window instead of only warning", () => {
		mocks.learnedLimits = [intervalOnlyEntry({ estimatedTokenLimit: 145373 })];
		render(
			<CapacityGateFormFragment
				provider={baseProvider({ capacity: { enabled: true, scope: "key", window_seconds: 40 } } as unknown as CooldownPolicy)}
			/>,
		);
		openSection("learning");

		// 145,373 / 60s ≈ 96,915 / 40s.
		const converted = screen.getByTestId("providercooldown-learning-window-converted-key-1|gpt-4o");
		expect(converted.textContent).toContain("96,915");
		expect(converted.textContent).toContain("40");
	});

	it("shows the adoption diff against the value currently in force", () => {
		mocks.learnedLimits = [intervalOnlyEntry({ estimatedTokenLimit: 145373 })];
		render(
			<CapacityGateFormFragment
				provider={baseProvider({
					capacity: {
						enabled: true,
						scope: "key",
						window_seconds: 60,
						key_limits: { "key-1": { token_limit: 240000 } },
					},
				} as unknown as CooldownPolicy)}
			/>,
		);
		openSection("learning");

		const diff = screen.getByTestId("providercooldown-learning-diff-token-key-1|gpt-4o");
		expect(diff.textContent).toContain("240,000");
		expect(diff.textContent).toContain("145,373");
		expect(screen.getByTestId("providercooldown-learning-target-key-1|gpt-4o").textContent).toContain("targetKeyModel");
	});

	it("re-points the target when the operator picks all models", () => {
		mocks.learnedLimits = [intervalOnlyEntry({ estimatedTokenLimit: 145373 })];
		render(
			<CapacityGateFormFragment
				provider={baseProvider({
					capacity: {
						enabled: true,
						scope: "key",
						window_seconds: 60,
						key_limits: { "key-1": { models: { "gpt-4o": { token_limit: 240000 } } } },
					},
				} as unknown as CooldownPolicy)}
			/>,
		);
		openSection("learning");

		fireEvent.click(screen.getByTestId("providercooldown-learning-scope-all-key-1|gpt-4o"));

		expect(screen.getByTestId("providercooldown-learning-target-key-1|gpt-4o").textContent).toContain("targetKey");
		// The diff still describes the estimated model's own budget (240,000
		// today → 145,373 after), and the row admits that the per-model override
		// is being dropped so the credential-level value really does apply.
		expect(screen.getByTestId("providercooldown-learning-diff-token-key-1|gpt-4o").textContent).toContain("240,000");
		expect(screen.getByTestId("providercooldown-learning-drops-override-key-1|gpt-4o")).toBeTruthy();
	});

	it("highlights the target row and announces the layer after adopting", async () => {
		mocks.learnedLimits = [intervalOnlyEntry({ estimatedTokenLimit: 145373 })];
		render(
			<CapacityGateFormFragment
				provider={baseProvider({ capacity: { enabled: true, scope: "key", window_seconds: 60 } } as unknown as CooldownPolicy)}
			/>,
		);
		openSection("learning");

		fireEvent.click(screen.getByTestId("providercooldown-learning-adopt-key-1|gpt-4o"));

		await waitFor(() => expect(mocks.toast.success).toHaveBeenCalled());
		expect(mocks.toast.success).toHaveBeenCalledWith(expect.stringContaining("learning.adopted"), expect.anything());
		// The adopted row is the key × model row, and it is ringed briefly.
		const row = await screen.findByTestId("providercooldown-capacity-key-model-row-key-1-gpt-4o");
		await waitFor(() => expect(row.className).toContain("ring-2"));
	});
});

/**
 * Destructive clear, scoped to this half of the editor: the gate can be reset
 * without dropping the cooldown rules (and their escalation) the other tab
 * owns.
 */
describe("CapacityGateFormFragment — restore default is scoped to its own sections", () => {
	const richPolicy = {
		rate_limit: { match: [{ status_code: 429 }, { status_code: 503 }], match_mode: "any", ttl_seconds: 25 },
		quota: {
			match: [{ status_code: 429, message_contains: ["insufficient_quota"] }],
			match_mode: "any",
			ttl_seconds: 600,
		},
		capacity: {
			enabled: true,
			scope: "key",
			window_seconds: 60,
			key_limits: {
				"key-1": { token_limit: 500, models: { "gpt-4o": { token_limit: 50 } } },
				"key-2": { request_limit: 20 },
			},
		},
		escalation: { enabled: true, max_multiplier: 4 },
		learning: { enabled: true, window_seconds: 60, max_samples: 50 },
	} as unknown as CooldownPolicy;

	beforeEach(() => {
		mocks.updateProvider.mockReset();
		mocks.updateProvider.mockImplementation(() => ({ unwrap: () => Promise.resolve({}) }));
		mocks.learnedLimits = [];
		resetToasts();
	});

	it("lists only the gate-owned sections before doing anything", () => {
		render(<CapacityGateFormFragment provider={baseProvider(richPolicy)} />);

		fireEvent.click(screen.getByTestId("provider-capacity-clear-button"));

		expect(mocks.updateProvider).not.toHaveBeenCalled();

		const dialog = screen.getByTestId("provider-capacity-clear-dialog");
		const text = dialog.textContent ?? "";
		expect(text).toContain("restoreDialog.capacity");
		expect(text).toContain("restoreDialog.capacityKeyLimits");
		expect(text).toContain("restoreDialog.learning");
		// The cooldown rules belong to the other form.
		expect(text).not.toContain("restoreDialog.rateLimit");
		expect(text).not.toContain("restoreDialog.escalation");
	});

	it("keeps the policy untouched when the dialog is cancelled", () => {
		render(<CapacityGateFormFragment provider={baseProvider(richPolicy)} />);

		fireEvent.click(screen.getByTestId("provider-capacity-clear-button"));
		fireEvent.click(screen.getByTestId("provider-capacity-clear-cancel"));

		expect(mocks.updateProvider).not.toHaveBeenCalled();
		expect(screen.queryByTestId("provider-capacity-clear-dialog")).toBeNull();
	});

	it("clears only its own sections and leaves the cooldown rules written back", async () => {
		render(<CapacityGateFormFragment provider={baseProvider(richPolicy)} />);

		fireEvent.click(screen.getByTestId("provider-capacity-clear-button"));
		fireEvent.click(screen.getByTestId("provider-capacity-clear-confirm"));

		await waitFor(() => expect(mocks.updateProvider).toHaveBeenCalledTimes(1));
		// The remaining object — NOT null — so the rules and their escalation
		// survive a gate reset.
		expect((mocks.updateProvider.mock.calls[0][0] as { cooldown_policy: unknown }).cooldown_policy).toEqual({
			rate_limit: richPolicy.rate_limit,
			quota: richPolicy.quota,
			escalation: richPolicy.escalation,
		});

		const successCall = mocks.toast.success.mock.calls.at(-1) as [string, { action?: { label: string; onClick: () => void } }];
		expect(successCall[1]?.action?.label).toBe("fragments.cooldownPolicy.toast.undo");

		successCall[1].action?.onClick();

		await waitFor(() => expect(mocks.updateProvider).toHaveBeenCalledTimes(2));
		expect((mocks.updateProvider.mock.calls[1][0] as { cooldown_policy: unknown }).cooldown_policy).toEqual(richPolicy);
	});

	it("sends null when nothing else was stored", async () => {
		render(
			<CapacityGateFormFragment
				provider={baseProvider({ capacity: { enabled: true, token_limit: 10 }, learning: { enabled: true } } as unknown as CooldownPolicy)}
			/>,
		);

		fireEvent.click(screen.getByTestId("provider-capacity-clear-button"));
		fireEvent.click(screen.getByTestId("provider-capacity-clear-confirm"));

		await waitFor(() => expect(mocks.updateProvider).toHaveBeenCalledTimes(1));
		expect((mocks.updateProvider.mock.calls[0][0] as { cooldown_policy: unknown }).cooldown_policy).toBeNull();
	});
});