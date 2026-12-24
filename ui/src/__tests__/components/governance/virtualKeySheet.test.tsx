// @vitest-environment jsdom
//
// Phase 4 (S1) — the virtual key sheet must not default team-owned/team-scoped
// provider configs to key_ids ["*"] (the backend rejects allow_all_keys for
// team keys), must show an inline hint + validation error, and must honor the
// deep-link create prefill (owner type / team / scope team).
import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import type { ReactNode } from "react";

const mocks = vi.hoisted(() => ({
	createVirtualKey: vi.fn(),
	updateVirtualKey: vi.fn(),
	rotateVirtualKey: vi.fn(),
	setBudgetOverride: vi.fn(),
	removeBudgetOverride: vi.fn(),
	toastSuccess: vi.fn(),
	toastError: vi.fn(),
}));

vi.mock("@/lib/store", () => ({
	useGetProvidersQuery: () => ({
		data: [{ name: "openai", custom_provider_config: null }],
		error: undefined,
	}),
	useGetAllKeysQuery: () => ({
		data: [{ key_id: "key-1", name: "Team Key", provider: "openai", models: ["*"] }],
		error: undefined,
	}),
	useGetMCPClientsQuery: () => ({ data: { clients: [] }, error: undefined }),
	useGetCustomersQuery: () => ({ data: { customers: [] } }),
	useCreateVirtualKeyMutation: () => [mocks.createVirtualKey, { isLoading: false }],
	useUpdateVirtualKeyMutation: () => [mocks.updateVirtualKey, { isLoading: false }],
	useRotateVirtualKeyMutation: () => [mocks.rotateVirtualKey, { isLoading: false }],
	useSetVirtualKeyBudgetOverrideMutation: () => [mocks.setBudgetOverride],
	useRemoveVirtualKeyBudgetOverrideMutation: () => [mocks.removeBudgetOverride],
	getErrorMessage: (error: unknown) => (error instanceof Error ? error.message : String(error)),
}));

vi.mock("@/app/workspace/virtual-keys/hooks/useVirtualKeyUsage", () => ({
	useVirtualKeyUsage: () => ({
		assignedUsers: [],
		isManagedByProfile: false,
		managingProfile: undefined,
		hasApRateLimit: false,
		displayBudgets: undefined,
		displayRateLimit: undefined,
		isExhausted: false,
	}),
}));

vi.mock("@/lib/rbac", () => ({
	RbacOperation: { Create: "create", Update: "update", View: "view", Delete: "delete" },
	RbacResource: { VirtualKeys: "virtualKeys", Governance: "governance" },
	useRbac: () => true,
}));

vi.mock("@/lib/constants/icons", () => ({
	RenderProviderIcon: () => null,
}));

vi.mock("@/components/entitySelectors/teamSelector", () => ({
	TeamSelector: ({ value }: { value: string }) => <div data-testid="mock-team-selector" data-value={value} />,
}));

vi.mock("@/components/entitySelectors/userSelector", () => ({
	UserSelector: ({ value }: { value: string }) => <div data-testid="mock-user-selector" data-value={value} />,
}));

vi.mock("@/components/ui/providerConfigCard", () => ({
	ProviderConfigCard: ({
		index,
		value,
		onChange,
	}: {
		index: number;
		value: { keyIds: string[] } & Record<string, unknown>;
		onChange: (next: Record<string, unknown>) => void;
	}) => (
		<div data-testid={`mock-provider-card-${index}`} data-key-ids={JSON.stringify(value.keyIds)}>
			<button type="button" data-testid={`mock-set-explicit-keys-${index}`} onClick={() => onChange({ ...value, keyIds: ["key-1"] })}>
				set keys
			</button>
		</div>
	),
}));

vi.mock("@tanstack/react-router", () => ({
	useNavigate: () => vi.fn(),
}));

vi.mock("sonner", () => ({
	toast: {
		success: (...args: unknown[]) => mocks.toastSuccess(...args),
		error: (...args: unknown[]) => mocks.toastError(...args),
	},
}));

vi.mock("react-i18next", async (importOriginal) => {
	const actual = await importOriginal<typeof import("react-i18next")>();
	return {
		...actual,
		useTranslation: () => ({
			t: (key: string) => key,
			i18n: { language: "en", options: { ns: [] }, services: {} },
		}),
		Trans: ({ children }: { children: ReactNode }) => children,
	};
});

import VirtualKeySheet from "@/app/workspace/virtual-keys/views/virtualKeySheet";

// Radix Select calls scrollIntoView when the option list opens; jsdom lacks it.
if (typeof Element !== "undefined" && !Element.prototype.scrollIntoView) {
	Element.prototype.scrollIntoView = () => {};
}

async function addOpenAIProvider() {
	const trigger = screen.getByTestId("vk-provider-select");
	fireEvent.keyDown(trigger, { key: "ArrowDown" });
	await waitFor(() => expect(screen.getAllByText("OpenAI").length).toBeGreaterThan(0));
	const option = screen
		.getAllByText("OpenAI")
		.map((el) => el.closest('[role="option"]'))
		.find((el): el is Element => !!el);
	expect(option).toBeTruthy();
	if (option) fireEvent.click(option);
}

describe("VirtualKeySheet — team context and prefill", () => {
	beforeEach(() => {
		mocks.createVirtualKey.mockReset();
		mocks.createVirtualKey.mockReturnValue({ unwrap: () => Promise.resolve({ virtual_key: {} }) });
		mocks.toastSuccess.mockReset();
		mocks.toastError.mockReset();
	});

	it("keeps the wildcard key default for non-team keys and submits it", async () => {
		render(<VirtualKeySheet onSave={vi.fn()} onCancel={vi.fn()} />);

		fireEvent.change(screen.getByTestId("vk-name-input"), { target: { value: "Personal key" } });
		await addOpenAIProvider();

		expect(screen.getByTestId("mock-provider-card-0").getAttribute("data-key-ids")).toBe('["*"]');
		expect(screen.queryByTestId("vk-team-keys-hint")).toBeNull();

		fireEvent.click(screen.getByTestId("vk-save-btn"));
		await waitFor(() => expect(mocks.createVirtualKey).toHaveBeenCalledTimes(1));
		const payload = mocks.createVirtualKey.mock.calls[0][0];
		expect(payload.provider_configs[0].key_ids).toEqual(["*"]);
	});

	it("prefills team owner + scope from a deep link, defaults keys empty, and blocks submit until explicit keys are chosen", async () => {
		render(
			<VirtualKeySheet prefill={{ ownerType: "team", teamId: "team-1", scopeTeamId: "team-1" }} onSave={vi.fn()} onCancel={vi.fn()} />,
		);

		const ownerTeam = screen.getByTestId("vk-owner-team");
		expect(within(ownerTeam).getByTestId("mock-team-selector").getAttribute("data-value")).toBe("team-1");
		const scopeTeam = screen.getByTestId("vk-scope-team");
		expect(within(scopeTeam).getByTestId("mock-team-selector").getAttribute("data-value")).toBe("team-1");
		expect(screen.getByTestId("vk-team-keys-hint")).toBeTruthy();

		fireEvent.change(screen.getByTestId("vk-name-input"), { target: { value: "Team shared key" } });
		await addOpenAIProvider();

		expect(screen.getByTestId("mock-provider-card-0").getAttribute("data-key-ids")).toBe("[]");

		fireEvent.click(screen.getByTestId("vk-save-btn"));
		await waitFor(() => {
			expect(screen.getByTestId("vk-provider-configs-error").textContent).toBe("virtualKeySheet.teamKeysRequired");
		});
		expect(mocks.createVirtualKey).not.toHaveBeenCalled();

		fireEvent.click(screen.getByTestId("mock-set-explicit-keys-0"));
		expect(screen.getByTestId("mock-provider-card-0").getAttribute("data-key-ids")).toBe('["key-1"]');

		fireEvent.click(screen.getByTestId("vk-save-btn"));
		await waitFor(() => expect(mocks.createVirtualKey).toHaveBeenCalledTimes(1));
		const payload = mocks.createVirtualKey.mock.calls[0][0];
		expect(payload.team_id).toBe("team-1");
		expect(payload.scope_team_id).toBe("team-1");
		expect(payload.provider_configs[0].key_ids).toEqual(["key-1"]);
	});

	it("prefills a user owner and team scope from a deep link", () => {
		render(
			<VirtualKeySheet
				prefill={{ ownerType: "user", userId: "user-1", teamId: "team-1", scopeTeamId: "team-1" }}
				onSave={vi.fn()}
				onCancel={vi.fn()}
			/>,
		);

		const ownerUser = screen.getByTestId("vk-owner-user");
		expect(within(ownerUser).getByTestId("mock-user-selector").getAttribute("data-value")).toBe("user-1");
		const scopeTeam = screen.getByTestId("vk-scope-team");
		expect(within(scopeTeam).getByTestId("mock-team-selector").getAttribute("data-value")).toBe("team-1");
		// Team scope makes this a team-context key too.
		expect(screen.getByTestId("vk-team-keys-hint")).toBeTruthy();
	});
});