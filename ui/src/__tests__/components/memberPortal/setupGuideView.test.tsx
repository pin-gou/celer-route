// @vitest-environment jsdom
//
// Phase 5 (T3/S3) — member setup guide enhancements. Pins the public docs URL,
// the /member/keys action link, per-team provider access constraints (wildcard,
// all-denied, blacklist readability), the not-ready template hint, and the
// empty state while preserving existing setup-guide testids.
import { cleanup, render, screen } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { ReactNode } from "react";

const mocks = vi.hoisted(() => ({
	guide: {
		data: {
			base_url: "http://gateway.local/v1",
			compatible_with: "openai" as const,
			available_keys: [{ id: "vk-1", name: "Laptop" }],
			example_request: "curl http://gateway.local/v1/chat/completions",
			docs: "https://pin-gou.github.io/celer-route/",
			team_access: [
				{
					team_id: "team-1",
					team_name: "Team One",
					shared_config_ready: true,
					providers: [
						{ provider: "openai", allowed_models: ["gpt-4o"], blacklisted_models: ["gpt-4o-mini"] },
						{ provider: "anthropic", allowed_models: ["*"], blacklisted_models: ["claude-2"] },
						{ provider: "cohere", allowed_models: [], blacklisted_models: [] },
					],
				},
				{ team_id: "team-2", team_name: "Team Two", shared_config_ready: false, providers: [] },
			],
		},
		isLoading: false,
		isError: false,
		error: undefined as unknown,
		refetch: vi.fn(),
		isFetching: false,
	},
	me: {
		data: { is_admin: false },
	},
}));

vi.mock("@/lib/store", () => ({
	useMemberSetupGuideQuery: () => mocks.guide,
	useMemberMeQuery: () => mocks.me,
	getErrorMessage: (error: unknown) => (error instanceof Error ? error.message : String(error)),
}));

vi.mock("@/hooks/useCopyToClipboard", () => ({
	useCopyToClipboard: () => ({ copy: vi.fn(), copied: false }),
}));

vi.mock("@tanstack/react-router", () => ({
	Link: ({ to, children, ...rest }: { to: string; children: ReactNode }) => (
		<a href={to} {...rest}>
			{children}
		</a>
	),
}));

vi.mock("sonner", () => ({
	toast: { success: vi.fn(), error: vi.fn() },
}));

const lookup: Record<string, string> = {
	"users.memberSetupGuide.manageKeys": "Create or rotate keys",
	"users.memberSetupGuide.manageKeysHint": "Jump to My keys to create or rotate a virtual key.",
	"users.memberSetupGuide.teamAccessTitle": "Team access & available models",
	"users.memberSetupGuide.teamAccessDesc": "Read-only team model constraints",
	"users.memberSetupGuide.teamAccessEmpty": "You are not an active member of any team yet.",
	"users.memberSetupGuide.notReadyBadge": "Not ready",
	"users.memberSetupGuide.notReadyHint": "Shared configuration is not ready yet.",
	"users.memberSetupGuide.noProviders": "No usable provider configuration yet.",
	"users.memberSetupGuide.modelsAllowedLabel": "Allowed models:",
	"users.memberSetupGuide.modelsAllDenied": "No models allowed — blocked by the team policy.",
	"users.memberSetupGuide.modelsWildcard": "All models allowed (except any blocked models below).",
	"users.memberSetupGuide.modelsBlockedLabel": "Blocked models:",
	"users.memberSetupGuide.modelsAllBlocked": "All models blocked.",
};

vi.mock("react-i18next", () => ({
	initReactI18next: { type: "3rdParty", init: () => {} },
	useTranslation: () => ({
		t: (key: string, options?: Record<string, unknown>) => {
			if (lookup[key]) return lookup[key];
			if (options && typeof options.defaultValue === "string") return options.defaultValue;
			return key;
		},
		i18n: { language: "en", options: { ns: [] }, services: {} },
	}),
	Trans: ({ children }: { children: ReactNode }) => children,
}));

import SetupGuideView from "@/app/member/setup-guide/views/setupGuideView";

describe("SetupGuideView — team model visibility and actions", () => {
	afterEach(cleanup);

	beforeEach(() => {
		mocks.guide.data.team_access = [
			{
				team_id: "team-1",
				team_name: "Team One",
				shared_config_ready: true,
				providers: [
					{ provider: "openai", allowed_models: ["gpt-4o"], blacklisted_models: ["gpt-4o-mini"] },
					{ provider: "anthropic", allowed_models: ["*"], blacklisted_models: ["claude-2"] },
					{ provider: "cohere", allowed_models: [], blacklisted_models: [] },
				],
			},
			{ team_id: "team-2", team_name: "Team Two", shared_config_ready: false, providers: [] },
		] as typeof mocks.guide.data.team_access;
	});

	it("keeps existing testids and adds the keys link + public docs link", () => {
		render(<SetupGuideView />);

		expect(screen.getByTestId("member-setup-guide")).toBeTruthy();
		expect(screen.getByTestId("member-setup-guide-title")).toBeTruthy();
		expect(screen.getByTestId("member-setup-guide-base-url").textContent).toBe("http://gateway.local/v1");
		expect(screen.getByTestId("member-setup-guide-keys")).toBeTruthy();
		expect(screen.getByTestId("member-setup-guide-key-vk-1")).toBeTruthy();
		expect(screen.getByTestId("member-setup-guide-example").textContent).toContain("curl");

		const keysLink = screen.getByTestId("member-setup-guide-keys-link");
		expect(keysLink.getAttribute("href")).toBe("/member/keys");
		expect(keysLink.textContent).toContain("Create or rotate keys");

		const docsLink = screen.getByTestId("member-setup-guide-docs-link");
		expect(docsLink.getAttribute("href")).toBe("https://pin-gou.github.io/celer-route/");
	});

	it("renders per-team provider constraints in readable form and flags not-ready templates", () => {
		render(<SetupGuideView />);

		expect(screen.getByTestId("member-setup-guide-team-access")).toBeTruthy();
		expect(screen.getByTestId("member-setup-guide-models-team-team-1").textContent).toContain("Team One");

		expect(screen.getByTestId("member-setup-guide-models-allowed-team-1-openai").textContent).toContain("gpt-4o");
		expect(screen.getByTestId("member-setup-guide-models-blocked-team-1-openai").textContent).toContain("gpt-4o-mini");

		expect(screen.getByTestId("member-setup-guide-models-allowed-team-1-anthropic").textContent).toContain("All models allowed");
		expect(screen.getByTestId("member-setup-guide-models-blocked-team-1-anthropic").textContent).toContain("claude-2");

		expect(screen.getByTestId("member-setup-guide-models-allowed-team-1-cohere").textContent).toContain("No models allowed");

		expect(screen.getByTestId("member-setup-guide-models-not-ready-team-2").textContent).toContain(
			"Shared configuration is not ready yet.",
		);
		expect(screen.getByTestId("member-setup-guide-models-no-providers-team-2").textContent).toBe("No usable provider configuration yet.");
	});

	it("shows an explanatory empty state when no team access is returned", () => {
		mocks.guide.data.team_access = [];
		render(<SetupGuideView />);

		expect(screen.getByTestId("member-setup-guide-models-empty").textContent).toBe("You are not an active member of any team yet.");
	});
});