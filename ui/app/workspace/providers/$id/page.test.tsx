// @vitest-environment jsdom
/**
 * The provider detail page's unsaved-edit guard.
 *
 * The cooldown form mirrors its dirty state into the redux store; the page
 * reads it and refuses to switch tabs mid-edit, because switching unmounts the
 * editor and silently discards the edits (the value simply reverted before).
 */
import { describe, expect, it, vi } from "vitest";
import { fireEvent, render, screen } from "@testing-library/react";

const mocks = vi.hoisted(() => ({
	isDirty: false,
	tabParam: "cooldown" as string,
	setTab: vi.fn(),
	dispatch: vi.fn(),
}));

vi.mock("react-i18next", () => ({
	useTranslation: () => ({
		t: (key: string) => key,
		i18n: { language: "en", options: { ns: [] }, services: {} },
	}),
	initReactI18next: { type: "3rdParty", init: () => {} },
}));

vi.mock("sonner", () => ({ toast: { success: vi.fn(), error: vi.fn() } }));

vi.mock("@tanstack/react-router", () => ({
	useParams: () => ({ id: "openai" }),
	useNavigate: () => vi.fn(),
	Link: ({ children }: { children: unknown }) => children,
}));

vi.mock("nuqs", async (importOriginal) => {
	const actual = await importOriginal<typeof import("nuqs")>();
	return {
		...actual,
		useQueryState: (key: string) => {
			if (key === "tab") return [mocks.tabParam, mocks.setTab];
			return [null, vi.fn()];
		},
	};
});

vi.mock("@/lib/store", async (importOriginal) => {
	const actual = await importOriginal<typeof import("@/lib/store")>();
	return {
		...actual,
		useAppSelector: () => mocks.isDirty,
		useAppDispatch: () => mocks.dispatch,
		getErrorMessage: (error: unknown) => String(error),
		useDeleteProviderMutation: () => [vi.fn(), { isLoading: false }],
	};
});

vi.mock("@/lib/store/apis/providersApi", async (importOriginal) => {
	const actual = await importOriginal<typeof import("@/lib/store/apis/providersApi")>();
	return {
		...actual,
		useGetProviderQuery: () => ({
			data: { name: "openai", provider_status: "active", keys_count: 1 },
			isLoading: false,
		}),
	};
});

vi.mock("@/lib/rbac", async (importOriginal) => {
	const actual = await importOriginal<typeof import("@/lib/rbac")>();
	// Update access on, delete access off — the delete button is irrelevant here.
	return { ...actual, useRbac: (_resource: unknown, operation: string) => operation !== "delete" };
});

vi.mock("./views/AdvancedTab", () => ({ AdvancedTab: () => <div data-testid="tab-body-advanced" /> }));
vi.mock("./views/CapacityGateTab", () => ({ CapacityGateTab: () => <div data-testid="tab-body-capacity" /> }));
vi.mock("./views/CooldownTab", () => ({ CooldownTab: () => <div data-testid="tab-body-cooldown" /> }));
vi.mock("./views/KeysTab", () => ({ KeysTab: () => <div data-testid="tab-body-keys" /> }));
vi.mock("./views/ModelsTab", () => ({ ModelsTab: () => <div data-testid="tab-body-models" /> }));
vi.mock("./views/NetworkTab", () => ({ NetworkTab: () => <div data-testid="tab-body-network" /> }));
vi.mock("./views/OverviewTab", () => ({ OverviewTab: () => <div data-testid="tab-body-overview" /> }));

import ProviderDetailPage from "./page";

describe("ProviderDetailPage unsaved-changes guard", () => {
	it("switches tabs immediately when the form is clean", () => {
		mocks.isDirty = false;
		mocks.setTab.mockClear();
		render(<ProviderDetailPage />);

		fireEvent.mouseDown(screen.getByTestId("providers2-tab-overview"));

		expect(screen.queryByTestId("providers2-unsaved-dialog")).toBeNull();
		expect(mocks.setTab).toHaveBeenCalledWith("overview");
	});

	it("asks before discarding unsaved edits", () => {
		mocks.isDirty = true;
		mocks.setTab.mockClear();
		mocks.dispatch.mockClear();
		render(<ProviderDetailPage />);

		fireEvent.mouseDown(screen.getByTestId("providers2-tab-overview"));

		expect(screen.getByTestId("providers2-unsaved-dialog")).toBeTruthy();
		// Nothing switched yet.
		expect(mocks.setTab).not.toHaveBeenCalled();

		// "Keep editing" leaves the tab and the dirty flag alone.
		fireEvent.click(screen.getByTestId("providers2-unsaved-dialog-stay"));
		expect(mocks.setTab).not.toHaveBeenCalled();
		expect(mocks.dispatch).not.toHaveBeenCalled();
	});

	it("discards and switches on explicit confirmation", () => {
		mocks.isDirty = true;
		mocks.setTab.mockClear();
		mocks.dispatch.mockClear();
		render(<ProviderDetailPage />);

		fireEvent.mouseDown(screen.getByTestId("providers2-tab-overview"));
		fireEvent.click(screen.getByTestId("providers2-unsaved-dialog-discard"));

		expect(mocks.setTab).toHaveBeenCalledWith("overview");
		// The flag is cleared so the guard does not fire for a stale form.
		expect(mocks.dispatch).toHaveBeenCalledWith(
			expect.objectContaining({ type: expect.stringContaining("setProviderFormDirtyState"), payload: false }),
		);
	});

	it("lists the capacity gate BEFORE the cooldown rules (prevention first)", () => {
		mocks.isDirty = false;
		render(<ProviderDetailPage />);

		const capacity = screen.getByTestId("providers2-tab-capacity");
		const cooldown = screen.getByTestId("providers2-tab-cooldown");
		expect(capacity.compareDocumentPosition(cooldown) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
	});

	it("renders the capacity tab's own panel and testids", () => {
		mocks.isDirty = false;
		mocks.tabParam = "capacity";
		render(<ProviderDetailPage />);

		expect(screen.getByTestId("providers2-tab-content-capacity")).toBeTruthy();
		expect(screen.getByTestId("tab-body-capacity")).toBeTruthy();
		mocks.tabParam = "cooldown";
	});

	it("guards a switch away from the capacity tab too", () => {
		// Both stability tabs own a form that mirrors the same dirty flag.
		mocks.isDirty = true;
		mocks.tabParam = "capacity";
		mocks.setTab.mockClear();
		render(<ProviderDetailPage />);

		fireEvent.mouseDown(screen.getByTestId("providers2-tab-overview"));
		expect(screen.getByTestId("providers2-unsaved-dialog")).toBeTruthy();
		expect(mocks.setTab).not.toHaveBeenCalled();
		mocks.isDirty = false;
		mocks.tabParam = "cooldown";
	});
});