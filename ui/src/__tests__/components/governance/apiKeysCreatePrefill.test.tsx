// @vitest-environment jsdom
//
// Phase 4 (S1) — the API keys page parses the create-prefill query params
// managed by nuqs and hands them to the VK table, then clears them once the
// create sheet closes (cancel/save).
import { render, waitFor } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import type { ReactNode } from "react";

const mocks = vi.hoisted(() => ({
	urlState: {
		search: "",
		offset: 0,
		sort_by: "",
		order: "",
		selected_vk: "",
	} as Record<string, string | number>,
	setUrlState: vi.fn(),
	tableProps: null as Record<string, unknown> | null,
}));

vi.mock("nuqs", async (importOriginal) => {
	const actual = await importOriginal<typeof import("nuqs")>();
	return {
		...actual,
		useQueryStates: () => [mocks.urlState, mocks.setUrlState],
	};
});

vi.mock("@/hooks/useDebounce", () => ({
	useDebouncedValue: (value: string) => value,
}));

vi.mock("@/lib/store", () => ({
	useGetVirtualKeysQuery: () => ({ data: { virtual_keys: [], total_count: 0 }, error: undefined, isLoading: false }),
	getErrorMessage: () => "x",
}));

vi.mock("@/lib/rbac", () => ({
	RbacOperation: { View: "view", Create: "create", Update: "update", Delete: "delete" },
	RbacResource: { VirtualKeys: "virtualKeys" },
	useRbac: () => true,
}));

vi.mock("@/app/workspace/virtual-keys/views/virtualKeysTable", () => ({
	default: (props: Record<string, unknown>) => {
		mocks.tableProps = props;
		return <div data-testid="mock-vk-table" />;
	},
}));

vi.mock("@/app/workspace/virtual-keys/views/unsafeTeamKeysBanner", () => ({
	default: () => null,
}));

vi.mock("@/components/fullPageLoader", () => ({
	default: () => <div data-testid="mock-loader" />,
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

vi.mock("sonner", () => ({
	toast: { success: vi.fn(), error: vi.fn() },
}));

import SecurityVirtualKeysPage from "@/app/workspace/config/api-keys/page";

describe("SecurityVirtualKeysPage — create prefill query params", () => {
	beforeEach(() => {
		mocks.setUrlState.mockReset();
		mocks.tableProps = null;
		mocks.urlState = {
			search: "",
			offset: 0,
			sort_by: "",
			order: "",
			selected_vk: "",
			edit: "",
		};
	});

	it("passes create/owner/user_id/team_id/scope_team_id as prefill and clears them when consumed", async () => {
		mocks.urlState = {
			search: "",
			offset: 0,
			sort_by: "",
			order: "",
			selected_vk: "",
			create: "1",
			owner: "team",
			user_id: "",
			team_id: "team-9",
			scope_team_id: "team-9",
		};

		render(<SecurityVirtualKeysPage />);

		expect(mocks.tableProps?.createPrefill).toEqual({
			ownerType: "team",
			userId: undefined,
			teamId: "team-9",
			scopeTeamId: "team-9",
		});

		const onConsumed = mocks.tableProps?.onCreatePrefillConsumed as (() => void) | undefined;
		expect(onConsumed).toBeTruthy();
		onConsumed?.();
		await waitFor(() => {
			expect(mocks.setUrlState).toHaveBeenCalledWith({
				create: null,
				owner: null,
				user_id: null,
				team_id: null,
				scope_team_id: null,
			});
		});
	});

	it("does not prefill when create param is absent", () => {
		render(<SecurityVirtualKeysPage />);
		expect(mocks.tableProps?.createPrefill).toBeNull();
	});

	it("passes the direct-edit target to the table and clears it when consumed", async () => {
		mocks.urlState = {
			search: "",
			offset: 0,
			sort_by: "",
			order: "",
			selected_vk: "vk-9",
			edit: "1",
		};

		render(<SecurityVirtualKeysPage />);

		expect(mocks.tableProps?.editVkId).toBe("vk-9");
		const onEditConsumed = mocks.tableProps?.onEditVkConsumed as (() => void) | undefined;
		expect(onEditConsumed).toBeTruthy();
		onEditConsumed?.();
		await waitFor(() => {
			expect(mocks.setUrlState).toHaveBeenCalledWith({ edit: null, selected_vk: null });
		});
	});

	it("does not mark a selection as direct-edit without the edit param", () => {
		mocks.urlState = {
			search: "",
			offset: 0,
			sort_by: "",
			order: "",
			selected_vk: "vk-9",
			edit: "",
		};

		render(<SecurityVirtualKeysPage />);

		expect(mocks.tableProps?.editVkId).toBe("");
	});
});