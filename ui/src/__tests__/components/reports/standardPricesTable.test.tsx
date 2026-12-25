// @vitest-environment jsdom
//
// Phase 6 (R4/K3/T2/K7) — standard price book: new-version submit payload,
// cache_read_cost_per_million field name, effective_from, inline duplicate
// error, sync preview/confirm, and safe delete semantics.
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import type { ReactNode } from "react";
import type { StandardPriceRow, StandardPriceSyncRequest, StandardPriceSyncResponse } from "@/lib/store/apis/reportsApi";

const activeRow: StandardPriceRow = {
	id: "sp-active",
	provider: "openai",
	model: "gpt-4o",
	currency: "USD",
	input_cost_per_million: 2.5,
	output_cost_per_million: 10,
	cache_read_cost_per_million: 0.5,
	cost_per_request: 0.0123,
	fx_rate: 1,
	effective_from: "2026-01-01T00:00:00Z",
	created_at: "2026-01-01T00:00:00Z",
	updated_at: "2026-01-01T00:00:00Z",
};

const historyRow: StandardPriceRow = {
	...activeRow,
	id: "sp-history",
	input_cost_per_million: 1,
	effective_from: "2025-06-01T00:00:00Z",
};

const futureRow: StandardPriceRow = {
	...activeRow,
	id: "sp-future",
	input_cost_per_million: 3,
	effective_from: "2099-01-01T00:00:00Z",
};

const mocks = vi.hoisted(() => ({
	rows: [] as StandardPriceRow[],
	upsert: vi.fn(),
	remove: vi.fn(),
	sync: vi.fn(),
	preview: vi.fn(),
}));

vi.mock("@/lib/store", () => ({
	useListStandardPricesQuery: () => ({
		data: { rows: mocks.rows, total: mocks.rows.length },
		isLoading: false,
		isFetching: false,
		error: undefined,
		refetch: vi.fn(),
	}),
	useUpsertStandardPriceMutation: () => [(arg: unknown) => ({ unwrap: () => mocks.upsert(arg) }), { isLoading: false }],
	useDeleteStandardPriceMutation: () => [(arg: unknown) => ({ unwrap: () => mocks.remove(arg) }), { isLoading: false }],
	useSyncStandardPricesMutation: () => [(arg: unknown) => ({ unwrap: () => mocks.sync(arg) }), { isLoading: false }],
	useLazyGetStandardPricePreviewQuery: () => [mocks.preview, { data: undefined, isFetching: false, error: undefined }],
	getErrorMessage: (e: unknown) => (e instanceof Error ? e.message : String(e)),
}));

vi.mock("@tanstack/react-router", () => ({
	Link: ({ children, ...props }: { children?: ReactNode }) => <a {...props}>{children}</a>,
}));

vi.mock("sonner", () => ({
	toast: { success: vi.fn(), error: vi.fn() },
}));

vi.mock("react-i18next", async (importOriginal) => {
	const actual = await importOriginal<typeof import("react-i18next")>();
	return {
		...actual,
		useTranslation: () => ({
			t: (key: string, opts?: Record<string, unknown>) => {
				if (opts && Object.keys(opts).length > 0) {
					return `${key}:${Object.values(opts).join("/")}`;
				}
				return key;
			},
			i18n: { language: "en", options: { ns: [] }, services: {} },
		}),
		Trans: ({ children }: { children?: ReactNode }) => children,
	};
});

import StandardPricesTable from "@/app/workspace/reports/standard-prices/views/standardPricesTable";

const dryRunResponse = (req: StandardPriceSyncRequest | void): StandardPriceSyncResponse => ({
	created: 0,
	proposed: 2,
	skipped: 1,
	dry_run: true,
	multiplier: req && "multiplier" in req ? (req.multiplier ?? 1) : 1,
	as_of: "2026-12-25T00:00:00Z",
	items: [
		{
			provider: "anthropic",
			model: "claude",
			action: "create",
			input_cost_per_million: 1.5,
			output_cost_per_million: 4.5,
		},
		{
			provider: "openai",
			model: "gpt-4o",
			action: "skip",
			reason: "active_version_exists",
			input_cost_per_million: 2.5,
			output_cost_per_million: 10,
		},
	],
});

describe("StandardPricesTable (Phase 6)", () => {
	beforeEach(() => {
		mocks.rows = [historyRow, activeRow, futureRow];
		mocks.upsert.mockReset();
		mocks.upsert.mockResolvedValue({ ...activeRow, id: "sp-new" });
		mocks.remove.mockReset();
		mocks.remove.mockResolvedValue({ ok: true });
		mocks.sync.mockReset();
		mocks.sync.mockImplementation((arg?: StandardPriceSyncRequest) => {
			if (arg?.dry_run) return Promise.resolve(dryRunResponse(arg));
			return Promise.resolve({
				created: 2,
				proposed: 2,
				skipped: 1,
				dry_run: false,
				multiplier: arg?.multiplier ?? 1,
				as_of: "2026-12-25T00:00:00Z",
				items: dryRunResponse(arg).items,
			});
		});
		mocks.preview.mockReset();
	});

	it("groups rows by provider/model, labels version badges, and disables deleting active/history rows", () => {
		render(<StandardPricesTable />);

		expect(screen.getByTestId("standard-prices-group-openai-gpt-4o")).toBeTruthy();
		expect(screen.getByTestId(`standard-prices-version-badge-${activeRow.id}`).textContent).toBe("standardPrices.version_active");
		expect(screen.getByTestId(`standard-prices-version-badge-${historyRow.id}`).textContent).toBe("standardPrices.version_history");
		expect(screen.getByTestId(`standard-prices-version-badge-${futureRow.id}`).textContent).toBe("standardPrices.version_future");

		expect((screen.getByTestId(`standard-prices-delete-${activeRow.id}`) as HTMLButtonElement).disabled).toBe(true);
		expect((screen.getByTestId(`standard-prices-delete-${historyRow.id}`) as HTMLButtonElement).disabled).toBe(true);
		expect((screen.getByTestId(`standard-prices-delete-${futureRow.id}`) as HTMLButtonElement).disabled).toBe(false);
	});

	it("editing creates a new version: no old id, correct cache_read field name and effective_from", async () => {
		render(<StandardPricesTable />);
		fireEvent.click(screen.getByTestId(`standard-prices-edit-${activeRow.id}`));

		expect(screen.getByTestId("standard-prices-sheet")).toBeTruthy();
		// Prefilled cache-read value proves the form reads the right field.
		expect((screen.getByTestId("standard-prices-cache-read") as HTMLInputElement).value).toBe("0.5");
		expect((screen.getByTestId("standard-prices-currency") as HTMLInputElement).value).toBe("USD");
		expect((screen.getByTestId("standard-prices-currency") as HTMLInputElement).disabled).toBe(true);
		expect((screen.getByTestId("standard-prices-fx") as HTMLInputElement).disabled).toBe(true);

		fireEvent.change(screen.getByTestId("standard-prices-effective-from"), {
			target: { value: "2026-12-31T10:30" },
		});
		fireEvent.click(screen.getByTestId("standard-prices-submit"));

		await waitFor(() => {
			expect(mocks.upsert).toHaveBeenCalledTimes(1);
		});
		const payload = mocks.upsert.mock.calls[0][0];
		expect(payload).not.toHaveProperty("id");
		expect(payload.provider).toBe("openai");
		expect(payload.model).toBe("gpt-4o");
		expect(payload.cache_read_cost_per_million).toBe(0.5);
		expect(payload).not.toHaveProperty("cache_read_cost_per_mil");
		expect(payload.fx_rate).toBe(1);
		expect(payload.currency).toBe("USD");
		expect(typeof payload.effective_from).toBe("string");
		expect(new Date(payload.effective_from).toISOString()).toBe(payload.effective_from);
		expect(new Date(payload.effective_from).getTime()).toBe(new Date("2026-12-31T10:30").getTime());
	});

	it("creates a new price with effective_from and shows server duplicate error inline while keeping input", async () => {
		mocks.upsert.mockRejectedValueOnce(new Error("a standard price version already exists"));
		render(<StandardPricesTable />);

		fireEvent.click(screen.getByTestId("standard-prices-create"));
		fireEvent.change(screen.getByTestId("standard-prices-provider"), { target: { value: "Anthropic" } });
		fireEvent.change(screen.getByTestId("standard-prices-model"), { target: { value: "claude" } });
		fireEvent.change(screen.getByTestId("standard-prices-input"), { target: { value: "1.2" } });
		fireEvent.change(screen.getByTestId("standard-prices-output"), { target: { value: "3.4" } });
		fireEvent.change(screen.getByTestId("standard-prices-effective-from"), {
			target: { value: "2026-12-25T09:00" },
		});
		fireEvent.click(screen.getByTestId("standard-prices-submit"));

		const err = await screen.findByTestId("standard-prices-form-error");
		expect(err.textContent).toBe("standardPrices.errors.duplicateVersion");
		expect(err.textContent).not.toContain("already exists");
		expect(err.getAttribute("title")).toContain("already exists");
		expect((screen.getByTestId("standard-prices-provider") as HTMLInputElement).value).toBe("Anthropic");
		expect(mocks.upsert.mock.calls[0][0]).not.toHaveProperty("id");

		// Invalid margin-style amount is validated inline before calling the API.
		fireEvent.change(screen.getByTestId("standard-prices-input"), { target: { value: "-1" } });
		fireEvent.click(screen.getByTestId("standard-prices-submit"));
		expect(await screen.findByTestId("standard-prices-input-error")).toBeTruthy();
	});

	it("sync uses preview then confirm with multiplier and never calls dry_run with a write", async () => {
		render(<StandardPricesTable />);
		fireEvent.click(screen.getByTestId("standard-prices-sync"));
		expect(screen.getByTestId("standard-prices-sync-dialog")).toBeTruthy();

		fireEvent.change(screen.getByTestId("standard-prices-sync-multiplier"), { target: { value: "1.5" } });
		fireEvent.click(screen.getByTestId("standard-prices-sync-preview-button"));

		await waitFor(() => {
			expect(mocks.sync).toHaveBeenCalledWith({ multiplier: 1.5, dry_run: true });
		});
		expect(await screen.findByTestId("standard-prices-sync-preview-summary")).toBeTruthy();
		expect(screen.getByTestId("standard-prices-sync-preview-created").textContent).toContain("2");
		expect(screen.getByTestId("standard-prices-sync-preview-skipped").textContent).toContain("1");
		expect(screen.getByTestId("standard-prices-sync-item-openai-gpt-4o").textContent).toContain("standardPrices.syncActionSkip");

		expect((screen.getByTestId("standard-prices-sync-apply") as HTMLButtonElement).disabled).toBe(false);
		fireEvent.click(screen.getByTestId("standard-prices-sync-apply"));
		await waitFor(() => {
			expect(mocks.sync).toHaveBeenLastCalledWith({ multiplier: 1.5, dry_run: false });
		});
		expect(await screen.findByTestId("standard-prices-sync-result")).toBeTruthy();
	});

	it("duplicate delete click for a future row is guarded by confirm and calls the mutation", async () => {
		render(<StandardPricesTable />);
		fireEvent.click(screen.getByTestId(`standard-prices-delete-${futureRow.id}`));
		const confirm = await screen.findByTestId("standard-prices-delete-confirm");
		fireEvent.click(confirm);
		await waitFor(() => {
			expect(mocks.remove).toHaveBeenCalledWith(futureRow.id);
		});
	});
});