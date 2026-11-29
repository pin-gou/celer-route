// @vitest-environment jsdom
/**
 * CooldownPolicyFormFragment — the 冷却策略 half of the provider policy.
 *
 * It owns `rate_limit` / `quota` / `escalation` only. The contract these tests
 * pin down:
 *   - the submitted payload must NOT contain `capacity` / `learning` — those
 *     belong to the capacity-gate form and a save here must never rewrite them
 *     (and never drop them either);
 *   - `escalation` absent means "inherit": the key must not be sent;
 *   - `off` submits exactly `{ enabled: false }`;
 *   - unknown keys already stored on cooldown_policy survive a save;
 *   - "restore global default" clears ONLY this half's sections.
 */
import { beforeEach, describe, expect, it, vi } from "vitest";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";

const mocks = vi.hoisted(() => ({
	updateProvider: vi.fn(),
	errorPatterns: [] as Array<Record<string, unknown>>,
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
		useGetProviderKeysQuery: () => ({ data: [], isLoading: false, error: undefined }),
		useGetModelsQuery: () => ({ data: { models: [], total: 0 }, isLoading: false, error: undefined }),
	};
});

vi.mock("@/lib/rbac", async (importOriginal) => {
	const actual = await importOriginal<typeof import("@/lib/rbac")>();
	return { ...actual, useRbac: () => true };
});

vi.mock("@/lib/store/apis/errorPatternsApi", async (importOriginal) => {
	const actual = await importOriginal<typeof import("@/lib/store/apis/errorPatternsApi")>();
	return {
		...actual,
		useGetErrorPatternsQuery: (args: { provider: string; window: string; limit?: number }) => ({
			data: {
				provider: args.provider,
				window: args.window,
				total_errors: mocks.errorPatterns.length,
				patterns: mocks.errorPatterns,
			},
			isLoading: false,
			error: undefined,
		}),
	};
});

vi.mock("@/lib/store/apis/providerErrorCatalogApi", async (importOriginal) => {
	const actual = await importOriginal<typeof import("@/lib/store/apis/providerErrorCatalogApi")>();
	return {
		...actual,
		useGetProviderErrorCatalogQuery: () => ({ data: undefined }),
	};
});

vi.mock("@/lib/store/apis/pluginsApi", async (importOriginal) => {
	const actual = await importOriginal<typeof import("@/lib/store/apis/pluginsApi")>();
	return {
		...actual,
		useGetPluginQuery: () => ({ data: undefined }),
		useGetLearnedLimitsQuery: () => ({ data: { plugin: "provider-cooldown", count: 0, windowSeconds: 60, limits: [] }, error: undefined }),
	};
});

import { CooldownPolicyFormFragment } from "../cooldownPolicyFormFragment";
import type { CooldownPolicy, ModelProvider } from "@/lib/types/config";

const baseProvider = (cooldownPolicy?: CooldownPolicy): ModelProvider =>
	({
		name: "openai",
		provider_status: "active",
		...(cooldownPolicy === undefined ? {} : { cooldown_policy: cooldownPolicy }),
	}) as ModelProvider;

/** Toast calls are asserted per test; a leftover call from a previous one would falsify those assertions. */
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
	const button = screen.getByTestId("provider-cooldown-save-button") as HTMLButtonElement;
	// RHF validates asynchronously after a change; the button stays disabled
	// until that first validation resolves, so wait for it before clicking.
	await waitFor(() => expect(button.disabled).toBe(false));
	fireEvent.click(button);
	await waitFor(() => expect(mocks.updateProvider).toHaveBeenCalledTimes(1));
}

function changeTtl() {
	fireEvent.change(screen.getByTestId("provider-cooldown-rate_limit-ttl-input"), { target: { value: "45" } });
}

function openEscalation() {
	fireEvent.click(screen.getByTestId("providercooldown-escalation-accordion-trigger"));
}

describe("CooldownPolicyFormFragment — payload ownership", () => {
	beforeEach(() => {
		mocks.updateProvider.mockReset();
		mocks.updateProvider.mockImplementation(() => ({ unwrap: () => Promise.resolve({}) }));
	});

	it("inherits: the payload omits the sections this form does not own", async () => {
		render(<CooldownPolicyFormFragment provider={baseProvider()} />);
		changeTtl();

		await save();

		const policy = submittedPolicy();
		expect(policy).not.toHaveProperty("capacity");
		expect(policy).not.toHaveProperty("learning");
		expect(policy).not.toHaveProperty("escalation");
	});

	it("off: submits exactly { enabled: false } for escalation", async () => {
		render(<CooldownPolicyFormFragment provider={baseProvider()} />);
		openEscalation();
		fireEvent.click(screen.getByTestId("providercooldown-escalation-card-mode-disabled"));

		await save();

		expect(submittedPolicy()?.escalation).toEqual({ enabled: false });
	});

	it("preserves unknown keys already stored on cooldown_policy", async () => {
		render(
			<CooldownPolicyFormFragment
				provider={baseProvider({
					rate_limit: RATE_LIMIT_RULE,
					// Simulates a section written by a newer backend that this UI
					// doesn't know about yet.
					future_section: { x: 1 },
				} as CooldownPolicy)}
			/>,
		);
		changeTtl();

		await save();

		expect(submittedPolicy()?.future_section).toEqual({ x: 1 });
	});

	it("editing the cooldown rules keeps the capacity gate and the learner untouched", async () => {
		render(
			<CooldownPolicyFormFragment
				provider={baseProvider({
					rate_limit: RATE_LIMIT_RULE,
					capacity: { enabled: true, token_limit: 100, window_seconds: 120 },
					learning: { enabled: false },
				})}
			/>,
		);
		changeTtl();

		await save();

		const policy = submittedPolicy();
		expect(policy?.capacity).toEqual({ enabled: true, token_limit: 100, window_seconds: 120 });
		expect(policy?.learning).toEqual({ enabled: false });
	});

	it("editing the cooldown rules keeps the `health` section (no editor exists for it)", async () => {
		render(
			<CooldownPolicyFormFragment
				provider={baseProvider({
					rate_limit: RATE_LIMIT_RULE,
					health: { enabled: true } as never,
				} as CooldownPolicy)}
			/>,
		);
		changeTtl();

		await save();

		expect(submittedPolicy()?.health).toEqual({ enabled: true });
	});

	it("editing the cooldown rules keeps a nested escalation.chronic block (no editor, must not be dropped)", async () => {
		const chronic = {
			enabled: true,
			success_rate_threshold: 0.3,
			min_samples: 10,
			chronic_max_ttl_seconds: 1800,
			jitter_ratio: 0.2,
			recovery_successes: 3,
		};
		render(
			<CooldownPolicyFormFragment
				provider={baseProvider({
					rate_limit: RATE_LIMIT_RULE,
					escalation: { enabled: true, max_multiplier: 4, chronic },
				})}
			/>,
		);
		changeTtl();

		await save();

		// zod strips unknown keys, so `chronic` must be part of the escalation
		// schema for this to survive — that is exactly what this pins.
		expect(submittedPolicy()?.escalation).toEqual({ enabled: true, max_multiplier: 4, chronic });
	});

	it("editing the cooldown rules keeps rpm/tpm dimension TTLs (zod must not strip them)", async () => {
		render(
			<CooldownPolicyFormFragment
				provider={baseProvider({
					rate_limit: { ...RATE_LIMIT_RULE, rpm_ttl_seconds: 90, tpm_ttl_seconds: 40 },
				})}
			/>,
		);
		changeTtl();

		await save();

		const rateLimit = submittedPolicy()?.rate_limit as Record<string, unknown>;
		expect(rateLimit.rpm_ttl_seconds).toBe(90);
		expect(rateLimit.tpm_ttl_seconds).toBe(40);
	});

	it("strips dimension TTLs from the quota rule (the backend rejects them there)", async () => {
		render(
			<CooldownPolicyFormFragment
				provider={baseProvider({
					rate_limit: RATE_LIMIT_RULE,
					quota: {
						match: [{ status_code: 429, message_contains: ["insufficient_quota"] }],
						ttl_seconds: 600,
						rpm_ttl_seconds: 90,
					},
				} as unknown as CooldownPolicy)}
			/>,
		);
		changeTtl();

		await save();

		const quota = submittedPolicy()?.quota as Record<string, unknown>;
		expect(quota).not.toHaveProperty("rpm_ttl_seconds");
		expect(quota).not.toHaveProperty("tpm_ttl_seconds");
		expect(quota.ttl_seconds).toBe(600);
	});
});

/**
 * The dimension pin: which upstream budget a match cools.
 *
 * Default is 自动 (no field in the payload), and the editor echoes what the
 * automatic classifier would decide for the predicates already typed. Pinning
 * exists because not every provider names the exhausted budget in its 429.
 */
describe("CooldownPolicyFormFragment — rate-limit dimension pin", () => {
	beforeEach(() => {
		mocks.updateProvider.mockReset();
		mocks.updateProvider.mockImplementation(() => ({ unwrap: () => Promise.resolve({}) }));
	});

	async function openRateLimitMatchEditor() {
		fireEvent.click(screen.getByTestId("provider-cooldown-rate_limit-match-0-edit"));
		await waitFor(() => expect(screen.getByTestId("provider-cooldown-rate_limit-match-0-dimension-trigger")).toBeTruthy());
	}

	it("defaults to auto and echoes what the classifier decides for this match", async () => {
		render(<CooldownPolicyFormFragment provider={baseProvider()} />);
		await openRateLimitMatchEditor();

		const trigger = screen.getByTestId("provider-cooldown-rate_limit-match-0-dimension-trigger");
		expect(trigger.textContent).toContain("matchField.dimensionAuto");

		// The seeded match is a bare [429]: no budget is named, so auto cannot
		// choose a dimension-specific TTL.
		const preview = screen.getByTestId("provider-cooldown-rate_limit-match-0-dimension-preview");
		expect(preview.textContent).toContain("dimensionValue_unknown");
	});

	it("echoes the token-rate decision for a token-shaped predicate", async () => {
		render(
			<CooldownPolicyFormFragment
				provider={baseProvider({
					rate_limit: {
						match: [{ status_code: 429, code: ["EndpointTPMExceeded"] }],
						match_mode: "any",
						ttl_seconds: 60,
					},
				} as unknown as CooldownPolicy)}
			/>,
		);
		await openRateLimitMatchEditor();

		const preview = screen.getByTestId("provider-cooldown-rate_limit-match-0-dimension-preview");
		expect(preview.textContent).toContain("dimensionValue_tpm");
	});

	it("keeps a stored pin through an unrelated save (zod must not strip it)", async () => {
		render(
			<CooldownPolicyFormFragment
				provider={baseProvider({
					rate_limit: {
						match: [{ status_code: 429, code: ["EndpointRPMExceeded"], dimension: "rpm" }],
						match_mode: "any",
						ttl_seconds: 60,
					},
				} as unknown as CooldownPolicy)}
			/>,
		);
		changeTtl();

		await save();

		const match = (submittedPolicy()?.rate_limit as Record<string, unknown>)?.match as Array<Record<string, unknown>>;
		expect(match[0].dimension).toBe("rpm");
	});

	it("shows the pin on the collapsed match row", () => {
		render(
			<CooldownPolicyFormFragment
				provider={baseProvider({
					rate_limit: {
						match: [{ status_code: 429, code: ["EndpointRPMExceeded"], dimension: "rpm" }],
						match_mode: "any",
						ttl_seconds: 60,
					},
				} as unknown as CooldownPolicy)}
			/>,
		);

		const badge = screen.getByTestId("provider-cooldown-rate_limit-match-0-dimension-badge");
		expect(badge.textContent).toContain("dimensionValue_rpm");
	});

	it("warns when the pin has no dedicated TTL configured", async () => {
		render(
			<CooldownPolicyFormFragment
				provider={baseProvider({
					rate_limit: {
						match: [{ status_code: 429, code: ["EndpointRPMExceeded"], dimension: "rpm" }],
						match_mode: "any",
						ttl_seconds: 60,
					},
				} as unknown as CooldownPolicy)}
			/>,
		);
		await openRateLimitMatchEditor();

		expect(screen.getByTestId("provider-cooldown-rate_limit-match-0-dimension-no-ttl")).toBeTruthy();
	});

	it("does not offer a dimension on the quota rule", async () => {
		render(
			<CooldownPolicyFormFragment
				provider={baseProvider({
					rate_limit: RATE_LIMIT_RULE,
					quota: { match: [{ status_code: 429, message_contains: ["insufficient_quota"] }], ttl_seconds: 600 },
				} as unknown as CooldownPolicy)}
			/>,
		);
		fireEvent.click(screen.getByTestId("provider-cooldown-quota-match-0-edit"));
		await waitFor(() => expect(screen.getByTestId("provider-cooldown-quota-match-0-status-code")).toBeTruthy());

		expect(screen.queryByTestId("provider-cooldown-quota-match-0-dimension-trigger")).toBeNull();
	});
});

/**
 * Destructive clear, scoped to this half of the editor: the cooldown rules can
 * be cleared without touching the capacity gate's hand-tuned budgets, and the
 * dialog must list only what will actually disappear.
 */
describe("CooldownPolicyFormFragment — restore default is scoped to its own sections", () => {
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
		resetToasts();
	});

	it("lists only the cooldown-owned sections before doing anything", () => {
		render(<CooldownPolicyFormFragment provider={baseProvider(richPolicy)} />);

		fireEvent.click(screen.getByTestId("provider-cooldown-clear-button"));

		// Nothing is written until the operator confirms.
		expect(mocks.updateProvider).not.toHaveBeenCalled();

		const dialog = screen.getByTestId("provider-cooldown-clear-dialog");
		const text = dialog.textContent ?? "";
		// 2 rate-limit matches / TTL 25s, quota rule, escalation multiplier.
		expect(text).toContain("restoreDialog.rateLimit");
		expect(text).toContain("25");
		expect(text).toContain("restoreDialog.quota");
		expect(text).toContain("restoreDialog.escalation");
		// The capacity gate belongs to the other form — listing it would
		// describe a deletion that is not going to happen.
		expect(text).not.toContain("restoreDialog.capacity");
		expect(text).not.toContain("restoreDialog.learning");
	});

	it("keeps the policy untouched when the dialog is cancelled", () => {
		render(<CooldownPolicyFormFragment provider={baseProvider(richPolicy)} />);

		fireEvent.click(screen.getByTestId("provider-cooldown-clear-button"));
		fireEvent.click(screen.getByTestId("provider-cooldown-clear-cancel"));

		expect(mocks.updateProvider).not.toHaveBeenCalled();
		expect(screen.queryByTestId("provider-cooldown-clear-dialog")).toBeNull();
	});

	it("clears only its own sections and leaves the capacity gate written back", async () => {
		render(<CooldownPolicyFormFragment provider={baseProvider(richPolicy)} />);

		fireEvent.click(screen.getByTestId("provider-cooldown-clear-button"));
		fireEvent.click(screen.getByTestId("provider-cooldown-clear-confirm"));

		await waitFor(() => expect(mocks.updateProvider).toHaveBeenCalledTimes(1));
		// The remaining object — NOT null — so the gate's per-key budgets and
		// the learner survive a cooldown reset.
		expect((mocks.updateProvider.mock.calls[0][0] as { cooldown_policy: unknown }).cooldown_policy).toEqual({
			capacity: richPolicy.capacity,
			learning: richPolicy.learning,
		});

		const successCall = mocks.toast.success.mock.calls.at(-1) as [string, { action?: { label: string; onClick: () => void } }];
		expect(successCall[1]?.action?.label).toBe("fragments.cooldownPolicy.toast.undo");

		successCall[1].action?.onClick();

		await waitFor(() => expect(mocks.updateProvider).toHaveBeenCalledTimes(2));
		// Undo restores the whole snapshot, not just this form's sections.
		expect((mocks.updateProvider.mock.calls[1][0] as { cooldown_policy: unknown }).cooldown_policy).toEqual(richPolicy);
	});

	it("sends null when nothing else was stored", async () => {
		render(
			<CooldownPolicyFormFragment
				provider={baseProvider({
					rate_limit: RATE_LIMIT_RULE,
					escalation: { enabled: true, max_multiplier: 2 },
				} as unknown as CooldownPolicy)}
			/>,
		);

		fireEvent.click(screen.getByTestId("provider-cooldown-clear-button"));
		fireEvent.click(screen.getByTestId("provider-cooldown-clear-confirm"));

		await waitFor(() => expect(mocks.updateProvider).toHaveBeenCalledTimes(1));
		expect((mocks.updateProvider.mock.calls[0][0] as { cooldown_policy: unknown }).cooldown_policy).toBeNull();
	});

	it("says the section is empty when only the other half is configured", () => {
		render(
			<CooldownPolicyFormFragment
				provider={baseProvider({ capacity: { enabled: true, token_limit: 100 } } as unknown as CooldownPolicy)}
			/>,
		);

		fireEvent.click(screen.getByTestId("provider-cooldown-clear-button"));

		const dialog = screen.getByTestId("provider-cooldown-clear-dialog");
		expect(dialog.textContent).toContain("restoreDialog.nothing");
	});
});

/**
 * Applying an error shape twice used to insert an exact duplicate and report
 * success; client-side 4xx shapes were offered with the same prominent button
 * even though cooling a key cannot fix a malformed request. Both are now
 * expressed on the row itself, not only in the toast.
 */
describe("CooldownPolicyFormFragment — error shape coverage", () => {
	const pattern = (overrides: Record<string, unknown> = {}) => ({
		rank: 1,
		count: 12,
		status_code: 429,
		error_type: "rate_limit_error",
		error_code: "EndpointRPMExceeded",
		sample_message: "rpm exhausted",
		...overrides,
	});

	beforeEach(() => {
		mocks.updateProvider.mockReset();
		mocks.updateProvider.mockImplementation(() => ({ unwrap: () => Promise.resolve({}) }));
		mocks.errorPatterns = [];
		resetToasts();
	});

	it("marks a shape already covered by the seeded 429 match", () => {
		mocks.errorPatterns = [pattern()];
		render(<CooldownPolicyFormFragment provider={baseProvider()} />);

		// The default (no stored policy) form seeds rate_limit match [429],
		// which already swallows every 429 shape.
		expect(screen.getByTestId("error-sample-covered-1").textContent).toContain("errorSample.covered");
		expect(screen.queryByTestId("error-sample-apply-1")).toBeNull();
	});

	it("offers apply for a 5xx shape that no rule covers yet", () => {
		mocks.errorPatterns = [pattern({ status_code: 503, error_type: "overloaded_error", error_code: undefined })];
		render(<CooldownPolicyFormFragment provider={baseProvider()} />);

		expect(screen.getByTestId("error-sample-apply-1")).toBeTruthy();
		expect(screen.queryByTestId("error-sample-covered-1")).toBeNull();
	});

	it("does not offer apply for a client-side parameter error", () => {
		mocks.errorPatterns = [pattern({ status_code: 400, error_type: "invalid_request_error", error_code: "invalid_parameter" })];
		render(<CooldownPolicyFormFragment provider={baseProvider()} />);

		expect(screen.getByTestId("error-sample-not-applicable-1")).toBeTruthy();
		expect(screen.queryByTestId("error-sample-apply-1")).toBeNull();
	});

	it("re-checks coverage at write time so a stale row cannot add a duplicate", async () => {
		mocks.errorPatterns = [
			pattern({ status_code: 503, error_type: "overloaded_error", error_code: undefined, sample_message: "overloaded" }),
		];
		render(<CooldownPolicyFormFragment provider={baseProvider()} />);

		// The row is applicable when the list renders (the seeded rule only has
		// [429])…
		fireEvent.click(screen.getByTestId("error-sample-apply-1"));
		await waitFor(() => expect(screen.getByTestId("error-sample-apply-dialog-rate_limit")).toBeTruthy());

		// …but between opening the dialog and confirming, the rule gained a
		// match that already covers the shape. That is exactly the state a stale
		// list describes, and the write-time guard must catch it instead of
		// appending a duplicate.
		fireEvent.click(screen.getByTestId("provider-cooldown-rate_limit-match-0-edit"));
		await waitFor(() => expect(screen.getByTestId("provider-cooldown-rate_limit-match-0-status-code")).toBeTruthy());
		fireEvent.change(screen.getByTestId("provider-cooldown-rate_limit-match-0-status-code"), { target: { value: "503" } });
		fireEvent.click(screen.getByTestId("provider-cooldown-rate_limit-match-0-dialog-done"));

		fireEvent.click(screen.getByTestId("error-sample-apply-dialog-rate_limit"));

		await waitFor(() => expect(mocks.toast.info).toHaveBeenCalled());
		expect((mocks.toast.info.mock.calls.at(-1)?.[0] as string) ?? "").toContain("errorSample.toast.alreadyCovered");
		expect(mocks.toast.success).not.toHaveBeenCalledWith("fragments.cooldownPolicy.errorSample.toast.applied");
		// Only the seeded match exists — nothing was appended.
		expect(screen.queryByTestId("provider-cooldown-rate_limit-match-1")).toBeNull();
	});
});