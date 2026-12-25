// @vitest-environment jsdom
//
// Phase 7 (V3/R2) — a team-governed virtual key whose provider config still
// carries allow_all_keys=true must show a warning/danger badge (never the green
// success badge) and offer an Edit entry that hands off to the edit sheet.
import { fireEvent, render, screen } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import type { ReactNode } from "react";

const mocks = vi.hoisted(() => ({
	canUpdate: true,
}));

vi.mock("@/lib/store", () => ({
	useGetUserQuery: () => ({ data: undefined }),
}));

vi.mock("@/lib/store/apis/governanceApi", () => ({
	useSetVirtualKeyBudgetOverrideMutation: () => [vi.fn()],
	useRemoveVirtualKeyBudgetOverrideMutation: () => [vi.fn()],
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
	useRbac: () => mocks.canUpdate,
}));

vi.mock("@/lib/constants/icons", () => ({
	RenderProviderIcon: () => null,
}));

vi.mock("react-i18next", async (importOriginal) => {
	const actual = await importOriginal<typeof import("react-i18next")>();
	return {
		...actual,
		useTranslation: () => ({
			t: (key: string) => key,
			i18n: { language: "en", options: { ns: [] }, services: {} },
		}),
		Trans: ({ children }: { children?: ReactNode }) => children,
	};
});

import VirtualKeyDetailSheet from "@/app/workspace/virtual-keys/views/virtualKeyDetailsSheet";
import type { VirtualKey } from "@/lib/types/governance";

const baseVirtualKey = {
	id: "vk-1",
	name: "Team Key",
	value: "sk-bf-redacted",
	is_active: true,
	created_at: "2026-01-01T00:00:00Z",
	updated_at: "2026-01-01T00:00:00Z",
} as VirtualKey;

const providerConfig = (allowAll: boolean) => ({
	provider: "openai",
	weight: null,
	allowed_models: ["*"],
	blacklisted_models: [],
	allow_all_keys: allowAll,
});

describe("VirtualKeyDetailSheet — unsafe team allow_all_keys", () => {
	beforeEach(() => {
		mocks.canUpdate = true;
	});

	it("renders a danger badge and localized risk text for a team key with allow_all_keys", () => {
		const vk: VirtualKey = {
			...baseVirtualKey,
			team_id: "team-1",
			provider_configs: [providerConfig(true)],
		};
		render(<VirtualKeyDetailSheet virtualKey={vk} onClose={() => {}} />);

		const badge = screen.getByTestId("vk-detail-allow-all-keys-unsafe");
		expect(badge.className).not.toContain("bg-green-100");
		expect(badge.className).toContain("bg-destructive/10");
		expect(badge.textContent).toContain("virtualKeyDetails.allKeysUnsafe");
	});

	it("shows an Edit entry when the admin can update and triggers the callback", () => {
		const onEdit = vi.fn();
		const vk: VirtualKey = {
			...baseVirtualKey,
			team_id: "team-1",
			provider_configs: [providerConfig(true)],
		};
		render(<VirtualKeyDetailSheet virtualKey={vk} onClose={() => {}} onEdit={onEdit} />);

		fireEvent.click(screen.getByTestId("vk-detail-edit"));
		expect(onEdit).toHaveBeenCalledWith(vk);
	});

	it("hides the Edit entry without update permission", () => {
		mocks.canUpdate = false;
		const vk: VirtualKey = {
			...baseVirtualKey,
			team_id: "team-1",
			provider_configs: [providerConfig(true)],
		};
		render(<VirtualKeyDetailSheet virtualKey={vk} onClose={() => {}} onEdit={vi.fn()} />);

		expect(screen.queryByTestId("vk-detail-edit")).toBeNull();
	});

	it("keeps the successful all-keys badge for a non-team key", () => {
		const vk: VirtualKey = {
			...baseVirtualKey,
			provider_configs: [providerConfig(true)],
		};
		render(<VirtualKeyDetailSheet virtualKey={vk} onClose={() => {}} />);

		expect(screen.queryByTestId("vk-detail-allow-all-keys-unsafe")).toBeNull();
		const badges = screen.getAllByText("virtualKeyDetails.allKeys");
		expect(badges.some((el) => el.className.includes("bg-green-100"))).toBe(true);
	});

	it("does not flag a team key that lists explicit keys", () => {
		const vk: VirtualKey = {
			...baseVirtualKey,
			team_id: "team-1",
			provider_configs: [
				{
					...providerConfig(false),
					keys: [
						{
							key_id: "key-1",
							name: "Team key",
						} as never,
					],
				},
			],
		};
		render(<VirtualKeyDetailSheet virtualKey={vk} onClose={() => {}} />);

		expect(screen.queryByTestId("vk-detail-allow-all-keys-unsafe")).toBeNull();
	});
});