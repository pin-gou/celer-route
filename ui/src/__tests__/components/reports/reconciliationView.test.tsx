// @vitest-environment jsdom
//
// Phase 5 — reconciliation product surface: list + filters, capability
// degradation (no usage API), upload/manual form validation + pending batch
// reuse notice, preview diff table, apply confirm + result visibility, and
// duplicate-apply / history snapshot rendering.
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import type { ReactNode } from "react";
import type {
	ReconciliationApplyResponse,
	ReconciliationCapabilities,
	ReconciliationDetailResponse,
	ReconciliationListParams,
	ReconciliationPreviewResponse,
	ReconciliationProviderBatchResponse,
	ReconciliationRunResponse,
} from "@/lib/store/apis/reportsApi";
import enReports from "@/locales/en/reports.json";

const defaultFilters = {
	provider: "",
	status: "",
	source: "",
	period_start: "",
	period_end: "",
	offset: 0,
};

const sampleBatch = {
	id: "recon-1",
	provider: "openai",
	period_start: "2026-09-01T00:00:00Z",
	period_end: "2026-10-01T00:00:00Z",
	source: "invoice_upload" as const,
	gateway_cost: 100,
	provider_cost: 110,
	delta: 10,
	status: "matched" as const,
	notes: "invoice uploaded",
	created_at: "2026-10-02T00:00:00Z",
	updated_at: "2026-10-02T00:00:00Z",
};

const sampleItem = {
	id: 1,
	reconciliation_id: "recon-1",
	model: "gpt-4o",
	gateway_requests: 10,
	gateway_tokens: 2000,
	gateway_cost: 100,
	provider_requests: 10,
	provider_tokens: 2100,
	provider_cost: 110,
	token_delta_pct: 5,
	price_delta_pct: 10,
	created_at: "2026-10-02T00:00:00Z",
	updated_at: "2026-10-02T00:00:00Z",
};

const baseCapabilities: ReconciliationCapabilities = {
	usage_api_available: false,
	usage_api_providers: ["openai", "anthropic", "deepseek"],
	invoice_upload_supported: true,
	manual_supported: true,
	recommended_source: "invoice_upload",
	recommended_sources: ["invoice_upload", "manual"],
	currency: "USD",
	note: "usage API client is not configured",
};

const samplePreview: ReconciliationPreviewResponse = {
	reconciliation_id: "recon-1",
	dry_run: true,
	can_apply: true,
	correction_ratio: 1.02,
	datasheet_changes: [
		{
			provider: "openai",
			model: "gpt-4o",
			mode: "chat",
			input_cost_per_token_before: 0.000002,
			input_cost_per_token_after: 0.00000204,
			output_cost_per_token_before: 0.000006,
			output_cost_per_token_after: 0.00000612,
			gateway_cost: 100,
			provider_cost: 102,
			price_delta_pct: 2,
		},
	],
	logs_affected: 12,
	note: "dry run note",
};

const sampleApply: ReconciliationApplyResponse = {
	reconciliation: { ...sampleBatch, status: "applied", notes: "applied calibration snapshot={}" },
	datasheet_rows_written: 1,
	changed_rows: samplePreview.datasheet_changes,
	logs_affected_estimate: 12,
	requires_cost_recalc: true,
	pricing_cache_reloaded: true,
	pricing_cache_reload_error: "",
	sync_overwrite_protected: true,
	standard_prices_modified: false,
	note: "applied note",
	result: { ...samplePreview, dry_run: false, can_apply: false },
};

const mocks = vi.hoisted(() => ({
	filters: { provider: "", status: "", source: "", period_start: "", period_end: "", offset: 0 },
	setFilters: vi.fn(),
	listParams: undefined as ReconciliationListParams | undefined,
	batches: [] as Array<typeof sampleBatch>,
	total: 0,
	capabilities: undefined as ReconciliationCapabilities | undefined,
	capabilitiesError: undefined as unknown,
	listError: undefined as unknown,
	detail: undefined as ReconciliationDetailResponse | undefined,
	detailError: undefined as unknown,
	uploadInvoice: vi.fn(),
	createManual: vi.fn(),
	runReconciliation: vi.fn(),
	preview: vi.fn(),
	applyReconciliation: vi.fn(),
}));

vi.mock("@/lib/store", () => ({
	useListReconciliationsQuery: (params?: ReconciliationListParams) => {
		mocks.listParams = params;
		return {
			data: mocks.listError
				? undefined
				: {
						reconciliations: mocks.batches,
						total: mocks.total,
						limit: params?.limit ?? 25,
						offset: params?.offset ?? 0,
						currency: "USD",
					},
			isLoading: false,
			isFetching: false,
			isError: !!mocks.listError,
			error: mocks.listError,
			refetch: vi.fn(),
		};
	},
	useGetReconciliationCapabilitiesQuery: () => ({
		data: mocks.capabilities,
		isError: !!mocks.capabilitiesError,
		error: mocks.capabilitiesError,
	}),
	useUploadReconciliationInvoiceMutation: () => [(arg: unknown) => ({ unwrap: () => mocks.uploadInvoice(arg) }), { isLoading: false }],
	useCreateManualReconciliationMutation: () => [(arg: unknown) => ({ unwrap: () => mocks.createManual(arg) }), { isLoading: false }],
	useRunReconciliationMutation: () => [(arg: unknown) => ({ unwrap: () => mocks.runReconciliation(arg) }), { isLoading: false }],
	useGetReconciliationQuery: () => ({
		data: mocks.detailError ? undefined : mocks.detail,
		isLoading: false,
		isFetching: false,
		isError: !!mocks.detailError,
		error: mocks.detailError,
		refetch: vi.fn(),
	}),
	usePreviewReconciliationMutation: () => [(id: string) => ({ unwrap: () => mocks.preview(id) }), { isLoading: false }],
	useApplyReconciliationMutation: () => [(id: string) => ({ unwrap: () => mocks.applyReconciliation(id) }), { isLoading: false }],
	getErrorMessage: (error: unknown) => (error instanceof Error ? error.message : String(error)),
}));

vi.mock("nuqs", async (importOriginal) => {
	const actual = await importOriginal<typeof import("nuqs")>();
	const React = await import("react");
	return {
		...actual,
		useQueryStates: () => {
			const [state, setState] = React.useState(mocks.filters);
			const update = (patch: Record<string, unknown>) => {
				mocks.setFilters(patch);
				setState((prev) => {
					const next: Record<string, unknown> = { ...prev };
					for (const [key, value] of Object.entries(patch)) {
						if (value === null || value === undefined) {
							next[key] = key === "offset" ? 0 : "";
						} else {
							next[key] = value;
						}
					}
					return next as typeof prev;
				});
			};
			return [state, update];
		},
	};
});

vi.mock("@tanstack/react-router", () => ({
	Link: ({ to, params, children, ...rest }: { to: string; params?: Record<string, string>; children?: ReactNode }) => {
		const resolved = to.replace(/\$\w+/g, (k) => params?.[k.slice(1)] ?? k);
		return (
			<a href={resolved} {...rest}>
				{children}
			</a>
		);
	},
	useParams: () => ({ reconciliationId: mocks.detail?.reconciliation.id ?? "recon-1" }),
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

import ReconciliationDetailView from "@/app/workspace/reports/reconciliation/$reconciliationId/views/reconciliationDetailView";
import ReconciliationListView from "@/app/workspace/reports/reconciliation/views/reconciliationListView";

if (typeof Element !== "undefined" && !Element.prototype.scrollIntoView) {
	Element.prototype.scrollIntoView = () => {};
}

const errorTexts = enReports.reconciliation.errors;

describe("ReconciliationListView — list, filters & capability degradation", () => {
	beforeEach(() => {
		mocks.filters = { ...defaultFilters };
		mocks.setFilters.mockReset();
		mocks.listParams = undefined;
		mocks.batches = [sampleBatch];
		mocks.total = 1;
		mocks.capabilities = { ...baseCapabilities };
		mocks.capabilitiesError = undefined;
		mocks.listError = undefined;
		mocks.uploadInvoice.mockReset();
		mocks.createManual.mockReset();
		mocks.runReconciliation.mockReset();
	});

	it("renders the batch list and hides the run form when usage API is unavailable", () => {
		render(<ReconciliationListView />);

		expect(screen.getByTestId("reconciliation-row-recon-1")).toBeTruthy();
		expect(screen.getByTestId("reconciliation-row-recon-1-delta").textContent).toContain("10");
		expect(screen.getByTestId("reconciliation-usage-api-unavailable")).toBeTruthy();
		expect(screen.queryByTestId("reconciliation-run-form")).toBeNull();
		expect(mocks.listParams).toMatchObject({ limit: 25 });
	});

	it("shows the run form when usage API is configured and submits provider/period", async () => {
		mocks.capabilities = { ...baseCapabilities, usage_api_available: true, recommended_source: "usage_api" };
		mocks.runReconciliation.mockResolvedValue({
			id: "recon-run",
			provider: "openai",
			period: { start: "2026-09-01T00:00:00Z", end: "2026-10-01T00:00:00Z" },
			status: "matched",
			source: "usage_api",
			currency: "USD",
			reconciliation: { ...sampleBatch, id: "recon-run" },
		} satisfies ReconciliationRunResponse);

		render(<ReconciliationListView />);

		expect(screen.getByTestId("reconciliation-run-form")).toBeTruthy();
		expect(screen.queryByTestId("reconciliation-usage-api-unavailable")).toBeNull();
		fireEvent.change(screen.getByTestId("reconciliation-run-period"), { target: { value: "2026-09" } });
		fireEvent.click(screen.getByTestId("reconciliation-run-submit"));

		await waitFor(() => {
			expect(mocks.runReconciliation).toHaveBeenCalledWith({ provider: "openai", period: "2026-09" });
		});
		expect(await screen.findByTestId("reconciliation-run-result")).toBeTruthy();
	});

	it("drives provider filter through nuqs state and list query params", async () => {
		render(<ReconciliationListView />);

		fireEvent.change(screen.getByTestId("reconciliation-filter-provider"), { target: { value: "openai" } });

		await waitFor(() => {
			expect(mocks.setFilters).toHaveBeenCalledWith({ provider: "openai", offset: null });
			expect(mocks.listParams?.provider).toBe("openai");
		});

		fireEvent.click(screen.getByTestId("reconciliation-filter-clear"));
		await waitFor(() => {
			expect(mocks.setFilters).toHaveBeenLastCalledWith({
				provider: null,
				status: null,
				source: null,
				period_start: null,
				period_end: null,
				offset: null,
			});
			expect(mocks.listParams?.provider).toBeUndefined();
		});
	});
});

describe("ReconciliationListView — upload & manual forms", () => {
	beforeEach(() => {
		mocks.filters = { ...defaultFilters };
		mocks.setFilters.mockReset();
		mocks.listParams = undefined;
		mocks.batches = [sampleBatch];
		mocks.total = 1;
		mocks.capabilities = { ...baseCapabilities };
		mocks.capabilitiesError = undefined;
		mocks.listError = undefined;
		mocks.uploadInvoice.mockReset();
		mocks.createManual.mockReset();
		mocks.runReconciliation.mockReset();
	});

	it("shows inline validation errors and reuses a pending batch on invoice upload", async () => {
		mocks.uploadInvoice.mockResolvedValue({
			reconciliation: { ...sampleBatch, id: "recon-reused" },
			reconciliation_id: "recon-reused",
			reused: true,
			items: [sampleItem],
			matched_models: 1,
			rows: 1,
			currency: "USD",
		} satisfies ReconciliationProviderBatchResponse);

		render(<ReconciliationListView />);

		fireEvent.click(screen.getByTestId("reconciliation-upload-submit"));
		await waitFor(() => {
			expect(screen.getByTestId("reconciliation-upload-provider-error").textContent).toBe(errorTexts.providerRequired);
			expect(screen.getByTestId("reconciliation-upload-file-error").textContent).toBe(errorTexts.fileRequired);
		});

		fireEvent.change(screen.getByTestId("reconciliation-upload-provider"), { target: { value: "OpenAI" } });
		const file = new File(["model,cost\ngpt-4o,10"], "invoice.csv", { type: "text/csv" });
		const fileInput = screen.getByTestId("reconciliation-upload-file");
		Object.defineProperty(fileInput, "files", { value: [file], configurable: true });
		fireEvent.change(fileInput);
		fireEvent.click(screen.getByTestId("reconciliation-upload-submit"));

		await waitFor(() => {
			expect(mocks.uploadInvoice).toHaveBeenCalledTimes(1);
			const arg = mocks.uploadInvoice.mock.calls[0][0] as { provider: string; period?: string; file: File };
			expect(arg.provider).toBe("openai");
			expect(arg.period).toBeUndefined();
			expect(arg.file.name).toBe("invoice.csv");
		});
		const notice = await screen.findByTestId("reconciliation-reused-notice");
		expect(notice.textContent).toContain("recon-reused");
		expect(screen.getByTestId("reconciliation-upload-hints").textContent).toContain("reconciliation.uploadFileHint");
	});

	it("validates manual entry inline and posts parsed numeric items", async () => {
		mocks.createManual.mockResolvedValue({
			reconciliation: { ...sampleBatch, id: "recon-manual", source: "manual" },
			reconciliation_id: "recon-manual",
			reused: false,
			items: [sampleItem],
			matched_models: 1,
			rows: 1,
			source: "manual",
			currency: "USD",
		} satisfies ReconciliationProviderBatchResponse);

		render(<ReconciliationListView />);

		fireEvent.mouseDown(screen.getByTestId("reconciliation-tab-manual"), { button: 0 });
		expect(await screen.findByTestId("reconciliation-manual-form")).toBeTruthy();

		fireEvent.click(screen.getByTestId("reconciliation-manual-submit"));
		await waitFor(() => {
			expect(screen.getByTestId("reconciliation-manual-provider-error").textContent).toBe(errorTexts.providerRequired);
			expect(screen.getByTestId("reconciliation-manual-item-0-model-error").textContent).toBe(errorTexts.modelRequired);
			expect(screen.getByTestId("reconciliation-manual-item-0-cost-error").textContent).toBe(errorTexts.costInvalid);
		});

		fireEvent.change(screen.getByTestId("reconciliation-manual-provider"), { target: { value: "Anthropic" } });
		fireEvent.change(screen.getByTestId("reconciliation-manual-item-0-model"), { target: { value: "claude-sonnet" } });
		fireEvent.change(screen.getByTestId("reconciliation-manual-item-0-cost"), { target: { value: "-1" } });
		fireEvent.click(screen.getByTestId("reconciliation-manual-submit"));
		await waitFor(() => {
			expect(screen.getByTestId("reconciliation-manual-item-0-cost-error").textContent).toBe(errorTexts.costInvalid);
		});

		fireEvent.change(screen.getByTestId("reconciliation-manual-item-0-requests"), { target: { value: "3" } });
		fireEvent.change(screen.getByTestId("reconciliation-manual-item-0-tokens"), { target: { value: "1500" } });
		fireEvent.change(screen.getByTestId("reconciliation-manual-item-0-cost"), { target: { value: "12.5" } });
		fireEvent.click(screen.getByTestId("reconciliation-manual-submit"));

		await waitFor(() => {
			expect(mocks.createManual).toHaveBeenCalledWith({
				provider: "anthropic",
				period: undefined,
				items: [
					{
						model: "claude-sonnet",
						provider_requests: 3,
						provider_tokens: 1500,
						provider_cost: 12.5,
					},
				],
			});
		});
		const notice = await screen.findByTestId("reconciliation-created-notice");
		expect(notice.textContent).toContain("recon-manual");
	});
});

describe("ReconciliationDetailView — preview, apply & snapshot", () => {
	beforeEach(() => {
		mocks.detailError = undefined;
		mocks.detail = {
			reconciliation: { ...sampleBatch },
			items: [sampleItem],
			currency: "USD",
		};
		mocks.preview.mockReset();
		mocks.applyReconciliation.mockReset();
		mocks.preview.mockResolvedValue(samplePreview);
		mocks.applyReconciliation.mockResolvedValue(sampleApply);
	});

	it("renders overview + items, previews diff, confirms apply and shows every result field", async () => {
		render(<ReconciliationDetailView />);

		expect(screen.getByTestId("reconciliation-detail-gateway").textContent).toContain("100");
		expect(screen.getByTestId("reconciliation-detail-provider").textContent).toContain("110");
		expect(screen.getByTestId("reconciliation-item-gpt-4o")).toBeTruthy();
		expect(screen.getByTestId("reconciliation-preview-first")).toBeTruthy();
		expect((screen.getByTestId("reconciliation-apply-open") as HTMLButtonElement).disabled).toBe(true);

		fireEvent.click(screen.getByTestId("reconciliation-preview-submit"));
		await waitFor(() => expect(mocks.preview).toHaveBeenCalledWith("recon-1"));
		expect(await screen.findByTestId("reconciliation-preview-ratio")).toBeTruthy();
		expect(screen.getByTestId("reconciliation-preview-ratio").textContent).toBe("1.0200");
		expect(screen.getByTestId("reconciliation-preview-logs-affected").textContent).toContain("12");
		expect(screen.getByTestId("reconciliation-preview-row-openai-gpt-4o-chat")).toBeTruthy();
		expect((screen.getByTestId("reconciliation-apply-open") as HTMLButtonElement).disabled).toBe(false);

		fireEvent.click(screen.getByTestId("reconciliation-apply-open"));
		const dialog = await screen.findByTestId("reconciliation-apply-dialog");
		expect(dialog.textContent).toContain("reconciliation.applyWarningActualOnly");
		expect(dialog.textContent).toContain("reconciliation.applyWarningCache");
		expect(dialog.textContent).toContain("reconciliation.applyWarningRecalc");
		expect(dialog.textContent).toContain("reconciliation.applyWarningNoRepeat");

		fireEvent.click(screen.getByTestId("reconciliation-apply-confirm"));
		await waitFor(() => expect(mocks.applyReconciliation).toHaveBeenCalledWith("recon-1"));
		expect(await screen.findByTestId("reconciliation-apply-result")).toBeTruthy();
		expect(screen.getByTestId("reconciliation-apply-rows-written").textContent).toBe("1");
		expect(screen.getByTestId("reconciliation-apply-logs-affected").textContent).toContain("12");
		expect(screen.getByTestId("reconciliation-apply-cache-reloaded").textContent).toBe("reconciliation.yes");
		expect(screen.getByTestId("reconciliation-apply-sync-protected").textContent).toBe("reconciliation.yes");
		expect(screen.getByTestId("reconciliation-apply-standard-prices-modified").textContent).toBe("reconciliation.no");
		expect(screen.getByTestId("reconciliation-apply-requires-recalc").textContent).toBe("reconciliation.yes");
		expect(screen.getByTestId("reconciliation-apply-changes-row-openai-gpt-4o-chat")).toBeTruthy();
		expect(screen.getByTestId("reconciliation-apply-recalc-hint")).toBeTruthy();
	});

	it("exports the batch as CSV from the detail header", () => {
		const openSpy = vi.spyOn(window, "open").mockImplementation(() => null);
		render(<ReconciliationDetailView />);

		fireEvent.click(screen.getByTestId("reconciliation-detail-export"));
		expect(openSpy).toHaveBeenCalledWith("/api/reports/reconciliations/recon-1/export", "_blank", "noopener,noreferrer");
		openSpy.mockRestore();
	});

	it("surfaces the blocked reason and keeps apply disabled when preview cannot apply", async () => {
		mocks.preview.mockResolvedValue({
			...samplePreview,
			can_apply: false,
			blocked_reason: "provider/gateway cost ratio 10.00 exceeds the 5.0x sanity ceiling",
			datasheet_changes: [],
		});

		render(<ReconciliationDetailView />);

		fireEvent.click(screen.getByTestId("reconciliation-preview-submit"));
		expect(await screen.findByTestId("reconciliation-preview-blocked")).toBeTruthy();
		const blocked = screen.getByTestId("reconciliation-blocked-reason");
		expect(blocked.textContent).toBe("reconciliation.blocked.ratioTooHigh:10.00/5.0");
		expect(blocked.textContent).not.toContain("exceeds the 5.0x sanity ceiling");
		expect(blocked.getAttribute("title")).toContain("exceeds the 5.0x sanity ceiling");
		expect((screen.getByTestId("reconciliation-apply-open") as HTMLButtonElement).disabled).toBe(true);
	});

	it("localizes preview/apply notes and stored batch notes", async () => {
		mocks.detail = {
			reconciliation: {
				...sampleBatch,
				notes: "applied calibration: datasheet scaled by 1.020000; historical log costs are re-priced by the cost-recalc job.",
			},
			items: [sampleItem],
			currency: "USD",
		};
		mocks.preview.mockResolvedValue({
			...samplePreview,
			note: "calibration only touches the actual-cost side (datasheet); standard_prices — the team ledger — is never modified. applied 1 datasheet row(s). Runtime pricing cache reloaded.",
		});
		mocks.applyReconciliation.mockResolvedValue({
			...sampleApply,
			note: "calibration only touches the actual-cost side (datasheet); standard_prices — the team ledger — is never modified. applied 1 datasheet row(s). Runtime pricing cache reloaded.",
		});

		render(<ReconciliationDetailView />);

		const batchNote = screen.getByTestId("reconciliation-notes");
		expect(batchNote.textContent).toBe("reconciliation.notes.appliedSnapshot:1.020000");
		expect(batchNote.textContent).not.toContain("applied calibration");
		expect(batchNote.getAttribute("title")).toContain("applied calibration");

		fireEvent.click(screen.getByTestId("reconciliation-preview-submit"));
		const previewNote = await screen.findByTestId("reconciliation-preview-note");
		expect(previewNote.textContent).toContain("reconciliation.correctionNote");
		expect(previewNote.textContent).toContain("reconciliation.noteAppliedRows:1");
		expect(previewNote.textContent).toContain("reconciliation.noteCacheReloaded");
		expect(previewNote.textContent).not.toContain("calibration only touches");

		fireEvent.click(screen.getByTestId("reconciliation-apply-open"));
		fireEvent.click(await screen.findByTestId("reconciliation-apply-confirm"));
		const applyNote = await screen.findByTestId("reconciliation-apply-note");
		expect(applyNote.textContent).toContain("reconciliation.correctionNote");
		expect(applyNote.textContent).not.toContain("calibration only touches");
	});

	it("blocks repeat apply and renders the stored applied snapshot", () => {
		const snapshot = {
			applied_at: "2026-10-03T00:00:00Z",
			ratio: 1.02,
			changes: samplePreview.datasheet_changes,
		};
		mocks.detail = {
			reconciliation: {
				...sampleBatch,
				status: "applied",
				notes: `applied calibration snapshot=${JSON.stringify(snapshot)}`,
			},
			items: [sampleItem],
			currency: "USD",
		};

		render(<ReconciliationDetailView />);

		expect(screen.getByTestId("reconciliation-already-applied")).toBeTruthy();
		expect((screen.getByTestId("reconciliation-preview-submit") as HTMLButtonElement).disabled).toBe(true);
		expect((screen.getByTestId("reconciliation-apply-open") as HTMLButtonElement).disabled).toBe(true);
		expect(screen.getByTestId("reconciliation-snapshot")).toBeTruthy();
		expect(screen.getByTestId("reconciliation-snapshot-ratio").textContent).toBe("1.020000");
		expect(screen.getByTestId("reconciliation-snapshot-row-openai-gpt-4o-chat")).toBeTruthy();
	});
});