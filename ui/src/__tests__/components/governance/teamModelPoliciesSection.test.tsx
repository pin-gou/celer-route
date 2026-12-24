// @vitest-environment jsdom
//
// Pins the D6 兜底 contract (plan.md §7) at the parse/submit boundary and the
// Phase 7 polish: provider candidates come from the provider API + team shared
// template keys (not a hardcoded whitelist), save failures keep the edit state
// with an inline error, deletes require confirmation, and the D6 fallback toast
// is localized instead of showing a raw i18n key.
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
	virtualKeys: [] as Array<{ team_id?: string; user_id?: string; provider_configs?: Array<{ provider: string }> }>,
}));

vi.mock("@/lib/store", () => ({
	useListTeamModelPoliciesQuery: () => ({
		data: mocks.policies,
		isLoading: false,
		error: undefined,
		refetch: mocks.refetch,
	}),
	useUpsertTeamModelPolicyMutation: () => [mocks.upsertPolicy],
	useDeleteTeamModelPolicyMutation: () => [mocks.deletePolicy],
	useGetProvidersQuery: () => ({ data: mocks.providers }),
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
		mocks.policies = [];
		mocks.providers = [];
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

		const allowed = screen.getByTestId("team-policy-allowed-openai") as HTMLTextAreaElement;
		expect(allowed.value).toBe("gpt-4o");
		fireEvent.change(allowed, { target: { value: "gpt-4o-mini" } });
		fireEvent.click(screen.getByTestId("team-policy-save-openai"));

		await waitFor(() => {
			expect(screen.getByTestId("team-policy-error-openai").textContent).toContain("intersection with VK allowlist is empty");
		});
		// Failed save must preserve the admin's typed input.
		expect((screen.getByTestId("team-policy-allowed-openai") as HTMLTextAreaElement).value).toBe("gpt-4o-mini");

		// Retry succeeds: editing state clears and the inline error disappears.
		fireEvent.click(screen.getByTestId("team-policy-save-openai"));
		await waitFor(() => {
			expect(screen.queryByTestId("team-policy-error-openai")).toBeNull();
		});
		expect(mocks.upsertPolicy).toHaveBeenCalledTimes(2);
		expect((screen.getByTestId("team-policy-allowed-openai") as HTMLTextAreaElement).value).toBe("gpt-4o");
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

	it("V1: D6 fallback warning uses the localized message rather than the raw i18n key", async () => {
		mocks.policies = [policy("openai", ["gpt-4o"])];
		mocks.upsertPolicy.mockReturnValue({ unwrap: () => Promise.resolve(policy("openai", ["*"], ["o1"])) });

		render(<TeamModelPoliciesSection teamID="team-1" />);

		fireEvent.change(screen.getByTestId("team-policy-allowed-openai"), { target: { value: "" } });
		fireEvent.change(screen.getByTestId("team-policy-blacklisted-openai"), { target: { value: "o1" } });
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
});