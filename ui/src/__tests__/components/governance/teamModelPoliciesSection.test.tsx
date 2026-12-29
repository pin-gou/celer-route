// @vitest-environment jsdom
//
// Pins the D6 兜底 contract (plan.md §7) at the parse/submit boundary and the
// Phase 7 polish: provider candidates come from the provider API + team shared
// template keys (not a hardcoded whitelist), save failures keep the edit state
// with an inline error, deletes require confirmation, and the D6 fallback toast
// is localized instead of showing a raw i18n key.
//
// T3 — chip/tag inputs replace the comma-separated textareas, the add form can
// seed allowed/blacklisted models in one submit, inline edits support
// save/cancel with a dirty state, and model suggestions come from /models.
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import type { ReactNode } from "react";

const mocks = vi.hoisted(() => ({
	upsertPolicy: vi.fn(),
	deletePolicy: vi.fn(),
	refetch: vi.fn(),
	toastSuccess: vi.fn(),
	toastError: vi.fn(),
	toastWarning: vi.fn(),
	queryLoading: false,
	queryError: undefined as unknown,
	policies: [] as Array<{
		id: string;
		team_id: string;
		provider: string;
		allowed_models: string[];
		blacklisted_models: string[];
		created_at: string;
		updated_at: string;
	}>,
	providers: [] as Array<{ name: string }>,
	models: [] as Array<{ name: string; provider: string }>,
	virtualKeys: [] as Array<{ team_id?: string; user_id?: string; provider_configs?: Array<{ provider: string }> }>,
}));

vi.mock("@/lib/store", () => ({
	useListTeamModelPoliciesQuery: () => ({
		data: mocks.queryError ? undefined : mocks.policies,
		isLoading: mocks.queryLoading,
		error: mocks.queryError,
		refetch: mocks.refetch,
	}),
	useUpsertTeamModelPolicyMutation: () => [mocks.upsertPolicy],
	useDeleteTeamModelPolicyMutation: () => [mocks.deletePolicy],
	useGetProvidersQuery: () => ({ data: mocks.providers }),
	useGetModelsQuery: () => ({ data: { models: mocks.models } }),
	useGetVirtualKeysQuery: () => ({ data: { virtual_keys: mocks.virtualKeys } }),
	getErrorMessage: (error: unknown) => {
		const message = (error as { data?: { error?: { message?: string } } })?.data?.error?.message;
		return message ?? (error instanceof Error ? error.message : String(error));
	},
}));

vi.mock("sonner", () => ({
	toast: {
		success: (...args: unknown[]) => mocks.toastSuccess(...args),
		error: (...args: unknown[]) => mocks.toastError(...args),
		warning: (...args: unknown[]) => mocks.toastWarning(...args),
	},
}));

vi.mock("react-i18next", async (importOriginal) => {
	const actual = await importOriginal<typeof import("react-i18next")>();
	const lookup: Record<string, string> = {
		"teams.teamPolicies.d6AutoFillWarning": "Localized D6 warning",
	};
	return {
		...actual,
		useTranslation: () => ({
			t: (key: string) => lookup[key] ?? key,
			i18n: { language: "en", options: { ns: [] }, services: {} },
		}),
		Trans: ({ children }: { children: ReactNode }) => children,
	};
});

import TeamModelPoliciesSection, { parseCsv, d6Guard } from "@/app/workspace/governance/teams/$teamId/views/teamModelPoliciesSection";
import enLocale from "@/locales/en/governance-ui.json";
import zhLocale from "@/locales/zh-CN/governance-ui.json";

// Radix Select calls scrollIntoView when the option list opens; jsdom lacks it.
if (typeof Element !== "undefined" && !Element.prototype.scrollIntoView) {
	Element.prototype.scrollIntoView = () => {};
}

function policy(provider: string, allowed: string[] = [], blacklisted: string[] = []) {
	return {
		id: `policy-${provider}`,
		team_id: "team-1",
		provider,
		allowed_models: allowed,
		blacklisted_models: blacklisted,
		created_at: "2026-01-01T00:00:00Z",
		updated_at: "2026-01-01T00:00:00Z",
	};
}

function openProviderSelect() {
	fireEvent.keyDown(screen.getByTestId("team-policy-add-provider"), { key: "ArrowDown" });
}

function selectProviderOption(label: string) {
	openProviderSelect();
	const option = screen
		.getAllByText(label)
		.map((el) => el.closest('[role="option"]'))
		.find((el): el is Element => !!el);
	expect(option).toBeTruthy();
	if (option) fireEvent.click(option);
}

describe("teamModelPoliciesSection helpers — D6 兜底", () => {
	it("parseCsv splits comma- and newline-separated values, drops blanks, dedupes case-insensitively", () => {
		const out = parseCsv("a, B, a\nc, ", "  b ,B, c\n\n");
		// dedupe is case-insensitive — the first-seen entry wins, so the
		// lowercase "b" beats "B" in the blacklisted column.
		expect(out.allowed_models).toEqual(["a", "B", "c"]);
		expect(out.blacklisted_models).toEqual(["b", "c"]);
	});

	it('d6Guard: blacklisted-only submission gets allowed_models auto-filled to ["*"]', () => {
		const guarded = d6Guard({ allowed_models: [], blacklisted_models: ["o1"] }, null, "warning message");
		expect(guarded.allowed_models).toEqual(["*"]);
		expect(guarded.blacklisted_models).toEqual(["o1"]);
	});

	it("d6Guard: explicit allowed list is passed through unchanged", () => {
		const guarded = d6Guard({ allowed_models: ["gpt-4o-mini"], blacklisted_models: ["o1"] }, null, "warning message");
		expect(guarded).toEqual({ allowed_models: ["gpt-4o-mini"], blacklisted_models: ["o1"] });
	});

	it("d6Guard: empty-everything submission stays empty (admin wants to clear)", () => {
		const guarded = d6Guard({ allowed_models: [], blacklisted_models: [] }, null, "warning message");
		expect(guarded).toEqual({ allowed_models: [], blacklisted_models: [] });
	});

	it("d6Guard: blacklisted-only with no toast funcs still returns the safe body", () => {
		const guarded = d6Guard({ allowed_models: [], blacklisted_models: ["o1"] }, null, "warning message");
		expect(guarded.allowed_models).toEqual(["*"]);
	});

	it("d6Guard: warns with the provided localized message, never the raw i18n key", () => {
		const warning = vi.fn();
		d6Guard({ allowed_models: [], blacklisted_models: ["o1"] }, { warning }, "Localized warning");
		expect(warning).toHaveBeenCalledTimes(1);
		expect(warning).toHaveBeenCalledWith("Localized warning");
		expect(warning).not.toHaveBeenCalledWith("teams.teamPolicies.d6AutoFillWarning");
	});
});

describe("TeamModelPoliciesSection — provider candidates, save/delete, D6 toast", () => {
	beforeEach(() => {
		mocks.upsertPolicy.mockReset();
		mocks.deletePolicy.mockReset();
		mocks.refetch.mockReset();
		mocks.toastSuccess.mockReset();
		mocks.toastError.mockReset();
		mocks.toastWarning.mockReset();
		mocks.queryLoading = false;
		mocks.queryError = undefined;
		mocks.policies = [];
		mocks.providers = [];
		mocks.models = [];
		mocks.virtualKeys = [];
	});

	it("builds provider candidates from the provider API and team shared template VKs (no hardcoded list)", async () => {
		mocks.providers = [{ name: "cerebras" }, { name: "my-custom" }];
		mocks.virtualKeys = [
			{
				team_id: "team-1",
				provider_configs: [{ provider: "opencode" }, { provider: "groq" }],
			},
		];
		mocks.upsertPolicy.mockReturnValue({ unwrap: () => Promise.resolve(policy("cerebras", ["*"])) });

		render(<TeamModelPoliciesSection teamID="team-1" />);

		openProviderSelect();
		await waitFor(() => expect(screen.getAllByRole("option").length).toBeGreaterThan(0));
		const optionLabels = screen.getAllByRole("option").map((el) => el.textContent?.trim());
		expect(optionLabels).toEqual(expect.arrayContaining(["cerebras", "my-custom", "opencode", "groq"]));
		// Old hardcoded providers that are neither configured nor on the template are gone.
		expect(optionLabels).not.toContain("anthropic");
		expect(optionLabels).not.toContain("bedrock");

		selectProviderOption("cerebras");
		// The default "allow all" chip is now visible instead of being silently created.
		expect(screen.getByTestId("team-policy-add-allowed-chip-*")).toBeTruthy();
		fireEvent.click(screen.getByTestId("team-policy-add-submit"));
		await waitFor(() => {
			expect(mocks.upsertPolicy).toHaveBeenCalledWith({
				teamID: "team-1",
				provider: "cerebras",
				body: { allowed_models: ["*"], blacklisted_models: [] },
			});
		});
	});

	it("supports free-text entry for a custom / unlisted provider", async () => {
		mocks.upsertPolicy.mockReturnValue({ unwrap: () => Promise.resolve(policy("internal-llm", ["*"])) });

		render(<TeamModelPoliciesSection teamID="team-1" />);

		fireEvent.change(screen.getByTestId("team-policy-add-provider-custom"), { target: { value: " Internal-LLM " } });
		fireEvent.click(screen.getByTestId("team-policy-add-submit"));
		await waitFor(() => {
			expect(mocks.upsertPolicy).toHaveBeenCalledWith({
				teamID: "team-1",
				provider: "internal-llm",
				body: { allowed_models: ["*"], blacklisted_models: [] },
			});
		});
	});

	it("creates a rule with initial allowed and blacklisted models in one submit", async () => {
		mocks.upsertPolicy.mockReturnValue({ unwrap: () => Promise.resolve(policy("internal-llm", ["model-a"], ["blocked-a"])) });

		render(<TeamModelPoliciesSection teamID="team-1" />);

		fireEvent.change(screen.getByTestId("team-policy-add-provider-custom"), { target: { value: "internal-llm" } });
		fireEvent.click(screen.getByTestId("team-policy-add-allowed-remove-*"));
		const addAllowed = screen.getByTestId("team-policy-add-allowed");
		fireEvent.change(addAllowed, { target: { value: "model-a" } });
		fireEvent.keyDown(addAllowed, { key: "Enter" });
		const addBlacklisted = screen.getByTestId("team-policy-add-blacklisted");
		fireEvent.change(addBlacklisted, { target: { value: "blocked-a" } });
		fireEvent.keyDown(addBlacklisted, { key: "Enter" });

		expect(screen.getByTestId("team-policy-add-allowed-chip-model-a")).toBeTruthy();
		expect(screen.getByTestId("team-policy-add-blacklisted-chip-blocked-a")).toBeTruthy();

		fireEvent.click(screen.getByTestId("team-policy-add-submit"));
		await waitFor(() => {
			expect(mocks.upsertPolicy).toHaveBeenCalledWith({
				teamID: "team-1",
				provider: "internal-llm",
				body: { allowed_models: ["model-a"], blacklisted_models: ["blocked-a"] },
			});
		});
	});

	it("auto-fills allowed with * and warns when a new rule only has blacklisted models", async () => {
		mocks.upsertPolicy.mockReturnValue({ unwrap: () => Promise.resolve(policy("internal-llm", ["*"], ["o1"])) });

		render(<TeamModelPoliciesSection teamID="team-1" />);

		fireEvent.change(screen.getByTestId("team-policy-add-provider-custom"), { target: { value: "internal-llm" } });
		fireEvent.click(screen.getByTestId("team-policy-add-allowed-remove-*"));
		const addBlacklisted = screen.getByTestId("team-policy-add-blacklisted");
		fireEvent.change(addBlacklisted, { target: { value: "o1" } });
		fireEvent.keyDown(addBlacklisted, { key: "Enter" });
		fireEvent.click(screen.getByTestId("team-policy-add-submit"));

		await waitFor(() => {
			expect(mocks.toastWarning).toHaveBeenCalledWith("Localized D6 warning");
		});
		expect(mocks.upsertPolicy).toHaveBeenCalledWith({
			teamID: "team-1",
			provider: "internal-llm",
			body: { allowed_models: ["*"], blacklisted_models: ["o1"] },
		});
	});

	it("chip input supports labels, comma/Enter tokens, bulk paste, wildcard replacement, and chip removal", () => {
		mocks.policies = [policy("openai", ["gpt-4o"], [])];

		render(<TeamModelPoliciesSection teamID="team-1" />);

		const allowed = screen.getByTestId("team-policy-allowed-openai");
		expect(screen.getAllByLabelText("teams.teamPolicies.allowedLabel")).toContain(allowed);
		expect(allowed.getAttribute("aria-describedby")).toContain("-desc");
		const blacklisted = screen.getByTestId("team-policy-blacklisted-openai");
		expect(screen.getAllByLabelText("teams.teamPolicies.blacklistedLabel")).toContain(blacklisted);

		fireEvent.change(allowed, { target: { value: "gpt-4o-mini, gpt-4.1" } });
		fireEvent.keyDown(allowed, { key: "Enter" });
		expect(screen.getByTestId("team-policy-allowed-openai-chip-gpt-4o-mini")).toBeTruthy();
		expect(screen.getByTestId("team-policy-allowed-openai-chip-gpt-4.1")).toBeTruthy();
		expect((allowed as HTMLInputElement).value).toBe("");

		fireEvent.paste(blacklisted, {
			clipboardData: { getData: () => "o1\no2" },
		});
		expect(screen.getByTestId("team-policy-blacklisted-openai-chip-o1")).toBeTruthy();
		expect(screen.getByTestId("team-policy-blacklisted-openai-chip-o2")).toBeTruthy();
		fireEvent.click(screen.getByTestId("team-policy-blacklisted-openai-remove-o1"));
		expect(screen.queryByTestId("team-policy-blacklisted-openai-chip-o1")).toBeNull();
		expect(screen.getByTestId("team-policy-blacklisted-openai-chip-o2")).toBeTruthy();

		// "*" supersedes narrower entries.
		fireEvent.change(allowed, { target: { value: "*" } });
		fireEvent.keyDown(allowed, { key: "Enter" });
		expect(screen.getByTestId("team-policy-allowed-openai-chip-*")).toBeTruthy();
		expect(screen.queryByTestId("team-policy-allowed-openai-chip-gpt-4o-mini")).toBeNull();
	});

	it("offers model suggestions from the models query for the row provider", () => {
		mocks.policies = [policy("openai", ["gpt-4o"])];
		mocks.models = [
			{ name: "gpt-4o-mini", provider: "openai" },
			{ name: "claude-3", provider: "anthropic" },
		];

		render(<TeamModelPoliciesSection teamID="team-1" />);

		const allowed = screen.getByTestId("team-policy-allowed-openai");
		fireEvent.focus(allowed);
		fireEvent.change(allowed, { target: { value: "mini" } });
		const suggestion = screen.getByTestId("team-policy-allowed-openai-suggestion-gpt-4o-mini");
		expect(screen.queryByTestId("team-policy-allowed-openai-suggestion-claude-3")).toBeNull();
		fireEvent.click(suggestion);
		expect(screen.getByTestId("team-policy-allowed-openai-chip-gpt-4o-mini")).toBeTruthy();
		expect((allowed as HTMLInputElement).value).toBe("");
	});

	it("tracks dirty state, disables save until changed, and cancel restores the saved chips", () => {
		mocks.policies = [policy("openai", ["gpt-4o"])];

		render(<TeamModelPoliciesSection teamID="team-1" />);

		const save = screen.getByTestId("team-policy-save-openai") as HTMLButtonElement;
		const cancel = screen.getByTestId("team-policy-cancel-openai") as HTMLButtonElement;
		expect(save.disabled).toBe(true);
		expect(cancel.disabled).toBe(true);
		expect(screen.queryByTestId("team-policy-dirty-openai")).toBeNull();
		expect(screen.getByTestId("team-policy-save-openai").getAttribute("aria-label")).toContain("teams.teamPolicies.saveAria");
		expect(screen.getByTestId("team-policy-delete-openai").getAttribute("aria-label")).toContain("teams.teamPolicies.deleteAria");

		const allowed = screen.getByTestId("team-policy-allowed-openai");
		fireEvent.change(allowed, { target: { value: "gpt-4o-mini" } });
		expect(screen.getByTestId("team-policy-dirty-openai")).toBeTruthy();
		expect(save.disabled).toBe(false);
		expect(cancel.disabled).toBe(false);

		fireEvent.click(cancel);
		expect((allowed as HTMLInputElement).value).toBe("");
		expect(screen.queryByTestId("team-policy-dirty-openai")).toBeNull();
		expect(screen.getByTestId("team-policy-allowed-openai-chip-gpt-4o")).toBeTruthy();
		expect((screen.getByTestId("team-policy-save-openai") as HTMLButtonElement).disabled).toBe(true);
	});

	it("K1: keeps edit state and shows an inline error when save fails; clears after a successful retry", async () => {
		mocks.policies = [policy("openai", ["gpt-4o"])];
		mocks.upsertPolicy
			.mockReturnValueOnce({
				unwrap: () =>
					Promise.reject({
						status: 422,
						data: { error: { message: "intersection with VK allowlist is empty" } },
					}),
			})
			.mockReturnValueOnce({ unwrap: () => Promise.resolve(policy("openai", ["gpt-4o-mini"])) });

		render(<TeamModelPoliciesSection teamID="team-1" />);

		const allowed = screen.getByTestId("team-policy-allowed-openai");
		expect(screen.getByTestId("team-policy-allowed-openai-chip-gpt-4o")).toBeTruthy();
		fireEvent.change(allowed, { target: { value: "gpt-4o-mini" } });
		fireEvent.keyDown(allowed, { key: "Enter" });
		fireEvent.click(screen.getByTestId("team-policy-save-openai"));

		await waitFor(() => {
			expect(screen.getByTestId("team-policy-error-openai").textContent).toContain("intersection with VK allowlist is empty");
		});
		// Failed save must preserve the admin's edited chip.
		expect(screen.getByTestId("team-policy-allowed-openai-chip-gpt-4o-mini")).toBeTruthy();

		// Retry succeeds: editing state clears and the inline error disappears.
		fireEvent.click(screen.getByTestId("team-policy-save-openai"));
		await waitFor(() => {
			expect(screen.queryByTestId("team-policy-error-openai")).toBeNull();
		});
		expect(mocks.upsertPolicy).toHaveBeenCalledTimes(2);
		expect(screen.getByTestId("team-policy-allowed-openai-chip-gpt-4o")).toBeTruthy();
		expect(screen.queryByTestId("team-policy-allowed-openai-chip-gpt-4o-mini")).toBeNull();
	});

	it("K2: asks for confirmation before deleting a policy (deletion relaxes the team model ACL)", async () => {
		mocks.policies = [policy("openai", ["gpt-4o"])];
		mocks.deletePolicy.mockReturnValue({ unwrap: () => Promise.resolve() });

		render(<TeamModelPoliciesSection teamID="team-1" />);

		fireEvent.click(screen.getByTestId("team-policy-delete-openai"));
		expect(mocks.deletePolicy).not.toHaveBeenCalled();
		const dialog = screen.getByTestId("team-policy-delete-confirm-dialog");
		expect(dialog.textContent).toContain("teams.teamPolicies.deleteConfirmDesc");

		fireEvent.click(screen.getByTestId("team-policy-delete-confirm"));
		await waitFor(() => {
			expect(mocks.deletePolicy).toHaveBeenCalledWith({ teamID: "team-1", provider: "openai" });
		});
		expect(mocks.toastSuccess).toHaveBeenCalledWith("teams.teamPolicies.deleteSuccess");
	});

	it("T4: shows a skeleton while loading, an error state with retry, and an empty state CTA that focuses the add form", () => {
		mocks.queryLoading = true;
		const { unmount } = render(<TeamModelPoliciesSection teamID="team-1" />);
		expect(screen.getByTestId("team-model-policies-loading").querySelectorAll('[data-slot="skeleton"]').length).toBeGreaterThan(0);
		unmount();

		mocks.queryLoading = false;
		mocks.queryError = new Error("boom");
		render(<TeamModelPoliciesSection teamID="team-1" />);
		expect(screen.getByTestId("team-model-policies-error").getAttribute("role")).toBe("alert");
		fireEvent.click(screen.getByTestId("team-model-policies-retry"));
		expect(mocks.refetch).toHaveBeenCalledTimes(1);
	});

	it("T4: empty model policies offers a clear next-step CTA and semantic headings", () => {
		render(<TeamModelPoliciesSection teamID="team-1" />);
		expect(screen.getByRole("heading", { level: 2 }).textContent).toContain("teams.teamPolicies.title");
		expect(
			screen.getAllByRole("heading", { level: 3 }).some((heading) => heading.textContent?.includes("teams.teamPolicies.subtitle")),
		).toBe(true);
		const empty = screen.getByTestId("team-model-policies-empty");
		expect(empty.textContent).toContain("teams.teamPolicies.empty");
		const cta = screen.getByTestId("team-model-policies-empty-add");
		fireEvent.click(cta);
		expect(document.activeElement).toBe(screen.getByTestId("team-policy-add-provider"));
		expect(screen.getByTestId("team-model-policies-hint").className).toContain("text-sm");
	});

	it("T4: policy tables expose an accessible caption and a narrow-screen scroll hint", () => {
		mocks.policies = [policy("openai", ["gpt-4o"])];
		render(<TeamModelPoliciesSection teamID="team-1" />);
		expect(document.querySelector("caption")?.textContent).toBe("teams.teamPolicies.title");
		expect(document.body.textContent).toContain("teams.tableScrollHint");
		expect((screen.getByTestId("team-policy-allowed-openai") as HTMLInputElement).id).toBeTruthy();
	});

	it("V1: D6 fallback warning uses the localized message rather than the raw i18n key", async () => {
		mocks.policies = [policy("openai", ["gpt-4o"])];
		mocks.upsertPolicy.mockReturnValue({ unwrap: () => Promise.resolve(policy("openai", ["*"], ["o1"])) });

		render(<TeamModelPoliciesSection teamID="team-1" />);

		fireEvent.click(screen.getByTestId("team-policy-allowed-openai-remove-gpt-4o"));
		const blacklisted = screen.getByTestId("team-policy-blacklisted-openai");
		fireEvent.change(blacklisted, { target: { value: "o1" } });
		fireEvent.keyDown(blacklisted, { key: "Enter" });
		fireEvent.click(screen.getByTestId("team-policy-save-openai"));

		await waitFor(() => {
			expect(mocks.toastWarning).toHaveBeenCalledWith("Localized D6 warning");
		});
		expect(mocks.toastWarning).not.toHaveBeenCalledWith("teams.teamPolicies.d6AutoFillWarning");
		expect(mocks.upsertPolicy).toHaveBeenCalledWith({
			teamID: "team-1",
			provider: "openai",
			body: { allowed_models: ["*"], blacklisted_models: ["o1"] },
		});
	});
});

describe("governance-ui team copy — V2 / R10 semantics", () => {
	it("describes the model ACL as an intersection, not a union (en/zh-CN)", () => {
		expect(enLocale.teams.teamPolicies.subtitleDesc).toContain("intersection");
		expect(enLocale.teams.teamPolicies.subtitleDesc).not.toContain("union");
		expect(zhLocale.teams.teamPolicies.subtitleDesc).toContain("交集");
	});

	it("avoids internal solver/VK/ACL jargon in admin-facing policy copy", () => {
		for (const value of [
			enLocale.teams.teamPolicies.subtitleDesc,
			enLocale.teams.teamPolicies.empty,
			enLocale.teams.teamPolicies.d6Hint,
			enLocale.teams.teamPolicies.deleteConfirmDesc,
		]) {
			expect(value).not.toMatch(/\bVK\b|ACL|\bsolver\b/i);
		}
		for (const value of [
			zhLocale.teams.teamPolicies.subtitleDesc,
			zhLocale.teams.teamPolicies.empty,
			zhLocale.teams.teamPolicies.d6Hint,
			zhLocale.teams.teamPolicies.deleteConfirmDesc,
		]) {
			expect(value).not.toMatch(/求解器|白名单|ACL|VK/);
		}
	});

	it("explains team-level budget/rate limit without claiming member keys override them", () => {
		expect(enLocale.teams.budget.description).not.toMatch(/inherit/i);
		expect(enLocale.teams.budget.description).not.toMatch(/unless overridden/i);
		expect(enLocale.teams.budget.description).toMatch(/team level/i);
		expect(zhLocale.teams.budget.description).not.toContain("继承");
		expect(zhLocale.teams.budget.description).not.toContain("除非单独覆盖");
		expect(zhLocale.teams.budget.description).toContain("团队层级");
		expect(zhLocale.teams.budget.description).toContain("不会覆盖");
	});

	it("states that template budgets/rate limits are not copied to member-derived keys (en/zh-CN)", () => {
		expect(enLocale.teams.sharedKeys.budgetNotice).toMatch(/not copied/i);
		expect(zhLocale.teams.sharedKeys.budgetNotice).toContain("不会复制");
	});

	it("has the D6 auto-fill warning key in both locales", () => {
		expect(enLocale.teams.teamPolicies.d6AutoFillWarning.length).toBeGreaterThan(0);
		expect(zhLocale.teams.teamPolicies.d6AutoFillWarning.length).toBeGreaterThan(0);
	});

	it("uses the same edit verb for budget and pricing profile actions", () => {
		expect(enLocale.teams.budget.edit).toBe("Edit");
		expect(enLocale.teams.pricingProfile.edit).toBe("Edit");
		expect(zhLocale.teams.budget.edit).toBe("编辑");
		expect(zhLocale.teams.pricingProfile.edit).toBe("编辑");
	});

	it("T4: unifies shared-key terminology and removes template/derived-key jargon", () => {
		expect(enLocale.teams.sharedKeys.budgetNotice).not.toMatch(/template key|member-derived/i);
		expect(zhLocale.teams.sharedKeys.budgetNotice).not.toMatch(/模板密钥|派生密钥/);
		expect(enLocale.teams.sharedKeys.budgetNotice).toMatch(/shared key/i);
		expect(zhLocale.teams.sharedKeys.budgetNotice).toContain("共享密钥");
		expect(enLocale.teams.teamPolicies.subtitleDesc).not.toMatch(/virtual key/i);
		expect(zhLocale.teams.teamPolicies.subtitleDesc).not.toContain("虚拟密钥");
	});

	it("T4: adds the same new team-detail keys to both locales", () => {
		expect(enLocale.teams.tabs.label).toBe("Team detail navigation");
		expect(zhLocale.teams.tabs.label).toBe("团队详情导航");
		expect(enLocale.teams.tableScrollHint).toMatch(/scroll/i);
		expect(zhLocale.teams.tableScrollHint).toContain("横向滚动");
		expect(enLocale.teams.copyInviteToken).toMatch(/token/i);
		expect(zhLocale.teams.copyInviteToken).toContain("令牌");
		expect(enLocale.teams.memberAction.actionsAria).toContain("{{name}}");
		expect(zhLocale.teams.memberAction.actionsAria).toContain("{{name}}");
		expect(enLocale.teams.membersLoadFailed.length).toBeGreaterThan(0);
		expect(zhLocale.teams.invitationsLoadFailed.length).toBeGreaterThan(0);
	});
});