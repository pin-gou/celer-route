import {
	AlertDialog,
	AlertDialogAction,
	AlertDialogCancel,
	AlertDialogContent,
	AlertDialogDescription,
	AlertDialogFooter,
	AlertDialogHeader,
	AlertDialogTitle,
} from "@/components/ui/alertDialog";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Pagination } from "@/components/ui/pagination";
import { Sheet, SheetContent, SheetDescription, SheetFooter, SheetHeader, SheetTitle } from "@/components/ui/sheet";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { useDebouncedValue } from "@/hooks/useDebounce";
import {
	getErrorMessage,
	useDeleteStandardPriceMutation,
	useLazyGetStandardPricePreviewQuery,
	useListStandardPricesQuery,
	useSyncStandardPricesMutation,
	useUpsertStandardPriceMutation,
} from "@/lib/store";
import type { StandardPriceRow, StandardPriceSyncResponse, StandardPriceUpsertRequest } from "@/lib/store/apis/reportsApi";
import { standardPriceFormSchema, type StandardPriceFormValues } from "@/lib/types/schemas";
import { formatUSDDetail, formatUSDRate } from "@/lib/utils/currency";
import { localizeStandardPriceError } from "@/lib/utils/reportMessages";
import { zodResolver } from "@hookform/resolvers/zod";
import { Link } from "@tanstack/react-router";
import { ArrowLeft, Loader2, Pencil, Plus, RefreshCw, Search, Trash2, X } from "lucide-react";
import { Fragment, useMemo, useState } from "react";
import { useForm } from "react-hook-form";
import { useTranslation } from "react-i18next";
import { toast } from "sonner";

const PAGE_SIZE = 50;

type VersionStatus = "active" | "history" | "future";

function toDateTimeLocalValue(date: Date): string {
	const pad = (n: number) => String(n).padStart(2, "0");
	return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())}T${pad(date.getHours())}:${pad(date.getMinutes())}`;
}

function versionStatusVariant(status: VersionStatus): "success" | "secondary" | "warning" {
	if (status === "active") return "success";
	if (status === "future") return "warning";
	return "secondary";
}

export default function StandardPricesTable() {
	const { t } = useTranslation("reports");
	const [providerFilter, setProviderFilter] = useState("");
	const [debouncedProvider] = useDebouncedValue(providerFilter, 300);
	const [modelFilter, setModelFilter] = useState("");
	const [debouncedModel] = useDebouncedValue(modelFilter, 300);
	const [offset, setOffset] = useState(0);
	const [sheetOpen, setSheetOpen] = useState(false);
	const [editingRow, setEditingRow] = useState<StandardPriceRow | null>(null);
	const [pendingDelete, setPendingDelete] = useState<StandardPriceRow | null>(null);
	const [syncOpen, setSyncOpen] = useState(false);

	const params = useMemo(
		() => ({
			limit: PAGE_SIZE,
			offset,
			provider: debouncedProvider || undefined,
			model: debouncedModel || undefined,
		}),
		[offset, debouncedProvider, debouncedModel],
	);

	const { data: rows_data, isLoading, isFetching, error, refetch } = useListStandardPricesQuery(params);
	const [upsertStandardPrice, { isLoading: isUpserting }] = useUpsertStandardPriceMutation();
	const [deleteStandardPrice, { isLoading: isDeleting }] = useDeleteStandardPriceMutation();

	const rows: StandardPriceRow[] = rows_data?.rows ?? [];
	const total = rows_data?.total ?? 0;

	const clearFilters = () => {
		setProviderFilter("");
		setModelFilter("");
		setOffset(0);
	};
	const hasFilters = !!providerFilter || !!modelFilter;

	const onSubmit = async (body: StandardPriceUpsertRequest): Promise<string | null> => {
		try {
			await upsertStandardPrice(body).unwrap();
			toast.success(t("standardPrices.toast.saved"));
			setSheetOpen(false);
			setEditingRow(null);
			return null;
		} catch (e) {
			return getErrorMessage(e);
		}
	};

	const onDelete = async (row: StandardPriceRow) => {
		try {
			await deleteStandardPrice(row.id).unwrap();
			toast.success(t("standardPrices.toast.deleted"));
			setPendingDelete(null);
		} catch (e) {
			toast.error(localizeStandardPriceError(getErrorMessage(e), t));
		}
	};

	const nowMs = Date.now();
	const groups = useMemo(() => {
		const map = new Map<string, StandardPriceRow[]>();
		for (const row of rows) {
			const key = `${row.provider}\x00${row.model}`;
			const bucket = map.get(key);
			if (bucket) bucket.push(row);
			else map.set(key, [row]);
		}
		for (const bucket of map.values()) {
			bucket.sort((a, b) => new Date(b.effective_from).getTime() - new Date(a.effective_from).getTime());
		}
		return Array.from(map.entries()).map(([key, groupRows]) => {
			const statusByID: Record<string, VersionStatus> = {};
			let activeAssigned = false;
			for (const row of groupRows) {
				const effectiveMs = new Date(row.effective_from).getTime();
				if (effectiveMs > nowMs) {
					statusByID[row.id] = "future";
				} else if (!activeAssigned) {
					statusByID[row.id] = "active";
					activeAssigned = true;
				} else {
					statusByID[row.id] = "history";
				}
			}
			const first = groupRows[0];
			return {
				key,
				provider: first.provider,
				model: first.model,
				rows: groupRows,
				statusByID,
			};
		});
	}, [rows, nowMs]);

	return (
		<div className="flex h-full flex-col gap-4 p-6" data-testid="standard-prices-page">
			<header className="flex flex-wrap items-end justify-between gap-3">
				<div className="flex items-center gap-3">
					<Button asChild variant="ghost" size="icon">
						<Link to="/workspace/reports" data-testid="standard-prices-back">
							<ArrowLeft className="h-4 w-4" />
						</Link>
					</Button>
					<div>
						<h1 className="text-foreground text-2xl font-semibold">{t("standardPrices.title")}</h1>
						<p className="text-muted-foreground mt-1 text-sm">{t("standardPrices.subtitle")}</p>
					</div>
				</div>
				<div className="flex items-center gap-2">
					<Button variant="outline" size="sm" onClick={() => setSyncOpen(true)} data-testid="standard-prices-sync">
						<RefreshCw className="mr-1 h-3 w-3" /> {t("standardPrices.sync")}
					</Button>
					<Button variant="outline" size="sm" onClick={() => refetch()} isLoading={isFetching} data-testid="standard-prices-refresh">
						<RefreshCw className="mr-1 h-3 w-3" /> {t("refresh")}
					</Button>
					<Button
						size="sm"
						onClick={() => {
							setEditingRow(null);
							setSheetOpen(true);
						}}
						data-testid="standard-prices-create"
					>
						<Plus className="mr-1 h-3 w-3" /> {t("standardPrices.create")}
					</Button>
				</div>
			</header>

			<div className="flex flex-wrap items-center gap-3">
				<div className="relative max-w-sm flex-1">
					<Search className="text-muted-foreground absolute top-1/2 left-3 h-4 w-4 -translate-y-1/2" />
					<Input
						type="search"
						placeholder={t("standardPrices.filterProvider")}
						value={providerFilter}
						onChange={(e) => {
							setProviderFilter(e.target.value);
							setOffset(0);
						}}
						className="pl-9"
						data-testid="standard-prices-filter-provider"
					/>
				</div>
				<div className="relative max-w-sm flex-1">
					<Search className="text-muted-foreground absolute top-1/2 left-3 h-4 w-4 -translate-y-1/2" />
					<Input
						type="search"
						placeholder={t("standardPrices.filterModel")}
						value={modelFilter}
						onChange={(e) => {
							setModelFilter(e.target.value);
							setOffset(0);
						}}
						className="pl-9"
						data-testid="standard-prices-filter-model"
					/>
				</div>
				{hasFilters && (
					<Button variant="ghost" size="sm" onClick={clearFilters} data-testid="standard-prices-clear-filters">
						<X className="mr-1 h-3 w-3" /> {t("clearFilters")}
					</Button>
				)}
				<div className="text-muted-foreground ml-auto text-sm" data-testid="standard-prices-total-count">
					{t("totalCount", { count: total })}
				</div>
			</div>

			{rows_data?.log_store_configured === false && (
				<div
					className="border-border bg-card text-muted-foreground rounded-sm border px-3 py-2 text-xs"
					data-testid="standard-prices-log-store-note"
				>
					{t("standardPrices.logStoreMissingNote")}
				</div>
			)}

			<div className="border-border bg-card rounded-sm border">
				<Table>
					<TableHeader>
						<TableRow>
							<TableHead>{t("standardPrices.col_provider")}</TableHead>
							<TableHead>{t("standardPrices.col_model")}</TableHead>
							<TableHead>{t("standardPrices.col_input")}</TableHead>
							<TableHead>{t("standardPrices.col_output")}</TableHead>
							<TableHead>{t("standardPrices.col_cache_read")}</TableHead>
							<TableHead>{t("standardPrices.col_cost_per_req")}</TableHead>
							<TableHead>{t("standardPrices.col_fx")}</TableHead>
							<TableHead>{t("standardPrices.col_effective_from")}</TableHead>
							<TableHead>{t("standardPrices.col_version")}</TableHead>
							<TableHead className="w-12 text-right">{t("col_actions")}</TableHead>
						</TableRow>
					</TableHeader>
					<TableBody>
						{isLoading ? (
							<TableRow>
								<TableCell colSpan={10} className="text-muted-foreground py-8 text-center text-sm">
									<Loader2 className="mr-2 inline h-4 w-4 animate-spin" /> {t("loading")}
								</TableCell>
							</TableRow>
						) : error ? (
							<TableRow>
								<TableCell colSpan={10} className="text-destructive py-8 text-center text-sm" title={getErrorMessage(error)}>
									{localizeStandardPriceError(getErrorMessage(error), t)}
								</TableCell>
							</TableRow>
						) : groups.length === 0 ? (
							<TableRow>
								<TableCell colSpan={10} className="text-muted-foreground py-8 text-center text-sm">
									{t("standardPrices.empty")}
								</TableCell>
							</TableRow>
						) : (
							groups.map((group) => (
								<Fragment key={group.key}>
									<TableRow
										key={`group-${group.key}`}
										className="bg-muted/40 hover:bg-muted/40"
										data-testid={`standard-prices-group-${group.provider}-${group.model}`}
									>
										<TableCell colSpan={10} className="py-2">
											<div className="flex flex-wrap items-center gap-2">
												<span className="font-mono text-xs font-medium">{group.provider}</span>
												<span className="text-muted-foreground">/</span>
												<span className="font-mono text-xs font-medium">{group.model}</span>
												<span className="text-muted-foreground text-xs">
													{t("standardPrices.groupVersionCount", { count: group.rows.length })}
												</span>
											</div>
										</TableCell>
									</TableRow>
									{group.rows.map((row) => {
										const status = group.statusByID[row.id] ?? "history";
										const canDelete = status === "future";
										return (
											<TableRow key={row.id} data-testid={`standard-prices-row-${row.id}`}>
												<TableCell className="font-mono text-xs">{row.provider}</TableCell>
												<TableCell className="font-mono text-xs">{row.model}</TableCell>
												<TableCell className="font-mono text-xs">{formatUSDRate(row.input_cost_per_million)}</TableCell>
												<TableCell className="font-mono text-xs">{formatUSDRate(row.output_cost_per_million)}</TableCell>
												<TableCell className="text-muted-foreground font-mono text-xs">
													{formatUSDRate(row.cache_read_cost_per_million)}
												</TableCell>
												<TableCell className="text-muted-foreground font-mono text-xs">{formatUSDRate(row.cost_per_request)}</TableCell>
												<TableCell className="text-muted-foreground font-mono text-xs" title={t("standardPrices.fxNoopHint")}>
													{t("standardPrices.fxNoopShort")}
												</TableCell>
												<TableCell className="text-muted-foreground text-xs">{new Date(row.effective_from).toLocaleString()}</TableCell>
												<TableCell>
													<Badge data-testid={`standard-prices-version-badge-${row.id}`} variant={versionStatusVariant(status)}>
														{t(`standardPrices.version_${status}`)}
													</Badge>
												</TableCell>
												<TableCell className="text-right">
													<Button
														variant="ghost"
														size="icon"
														onClick={() => {
															setEditingRow(row);
															setSheetOpen(true);
														}}
														data-testid={`standard-prices-edit-${row.id}`}
														title={t("standardPrices.editAsNewVersion")}
													>
														<Pencil className="h-4 w-4" />
													</Button>
													<Button
														variant="ghost"
														size="icon"
														onClick={() => setPendingDelete(row)}
														disabled={!canDelete}
														title={canDelete ? t("standardPrices.deleteFutureHint") : t("standardPrices.deleteOnlyFuture")}
														data-testid={`standard-prices-delete-${row.id}`}
													>
														<Trash2 className="h-4 w-4" />
													</Button>
												</TableCell>
											</TableRow>
										);
									})}
								</Fragment>
							))
						)}
					</TableBody>
				</Table>
			</div>

			{rows.length > 0 && (
				<Pagination offset={offset} limit={PAGE_SIZE} totalCount={total} onOffsetChange={(next) => setOffset(next)} showItemsInfo />
			)}

			{sheetOpen && (
				<StandardPriceSheet
					key={editingRow?.id ?? "new-version"}
					open={sheetOpen}
					onOpenChange={(open) => {
						setSheetOpen(open);
						if (!open) setEditingRow(null);
					}}
					row={editingRow}
					onSubmit={onSubmit}
					isSubmitting={isUpserting}
				/>
			)}

			{syncOpen && <SyncStandardPricesDialog open={syncOpen} onOpenChange={setSyncOpen} />}

			<AlertDialog open={!!pendingDelete} onOpenChange={(open) => !open && setPendingDelete(null)}>
				<AlertDialogContent>
					<AlertDialogHeader>
						<AlertDialogTitle>{t("standardPrices.deleteConfirmTitle")}</AlertDialogTitle>
						<AlertDialogDescription>
							{t("standardPrices.deleteConfirmDesc", {
								provider: pendingDelete?.provider,
								model: pendingDelete?.model,
							})}
						</AlertDialogDescription>
					</AlertDialogHeader>
					<AlertDialogFooter>
						<AlertDialogCancel>{t("cancel")}</AlertDialogCancel>
						<AlertDialogAction onClick={() => pendingDelete && onDelete(pendingDelete)} data-testid="standard-prices-delete-confirm">
							{isDeleting ? <Loader2 className="mr-1 h-3 w-3 animate-spin" /> : null}
							{t("confirmDelete")}
						</AlertDialogAction>
					</AlertDialogFooter>
				</AlertDialogContent>
			</AlertDialog>
		</div>
	);
}

function StandardPriceSheet({
	open,
	onOpenChange,
	row,
	onSubmit,
	isSubmitting,
}: {
	open: boolean;
	onOpenChange: (open: boolean) => void;
	row: StandardPriceRow | null;
	onSubmit: (body: StandardPriceUpsertRequest) => Promise<string | null>;
	isSubmitting: boolean;
}) {
	const { t } = useTranslation("reports");
	const [submitError, setSubmitError] = useState<string | null>(null);
	const [triggerPreview, { data: previewData, isFetching: isPreviewing, error: previewError }] = useLazyGetStandardPricePreviewQuery();

	const defaultEffective = toDateTimeLocalValue(new Date());
	const {
		register,
		handleSubmit,
		getValues,
		formState: { errors },
	} = useForm<StandardPriceFormValues>({
		resolver: zodResolver(standardPriceFormSchema),
		defaultValues: {
			provider: row?.provider ?? "",
			model: row?.model ?? "",
			input_cost_per_million: row ? String(row.input_cost_per_million) : "0",
			output_cost_per_million: row ? String(row.output_cost_per_million) : "0",
			cache_read_cost_per_million: row?.cache_read_cost_per_million != null ? String(row.cache_read_cost_per_million) : "",
			cost_per_request: row?.cost_per_request != null ? String(row.cost_per_request) : "",
			effective_from: defaultEffective,
		},
	});

	const onValid = handleSubmit(async (values) => {
		setSubmitError(null);
		const effective = new Date(values.effective_from);
		const cacheRead = values.cache_read_cost_per_million.trim();
		const costPerRequest = values.cost_per_request.trim();
		// New-version semantics: never submit the old row id — the backend
		// rejects reused ids with 409 and versions are immutable.
		const body: StandardPriceUpsertRequest = {
			provider: values.provider.trim().toLowerCase(),
			model: values.model.trim(),
			currency: "USD",
			input_cost_per_million: Number(values.input_cost_per_million),
			output_cost_per_million: Number(values.output_cost_per_million),
			cache_read_cost_per_million: cacheRead === "" ? null : Number(cacheRead),
			cost_per_request: costPerRequest === "" ? null : Number(costPerRequest),
			fx_rate: 1,
			effective_from: Number.isNaN(effective.getTime()) ? undefined : effective.toISOString(),
		};
		const err = await onSubmit(body);
		if (err) setSubmitError(err);
	});

	const onPreviewImpact = () => {
		const values = getValues();
		const provider = values.provider.trim().toLowerCase();
		const model = values.model.trim();
		const input = Number(values.input_cost_per_million);
		const output = Number(values.output_cost_per_million);
		const cacheRaw = values.cache_read_cost_per_million.trim();
		if (!provider || !model || !Number.isFinite(input) || !Number.isFinite(output)) return;
		void triggerPreview({
			provider,
			model,
			input_cost_per_million: input,
			output_cost_per_million: output,
			cache_read_cost_per_million: cacheRaw === "" ? undefined : Number(cacheRaw),
			lookback_days: 30,
		});
	};

	return (
		<Sheet open={open} onOpenChange={onOpenChange}>
			<SheetContent className="w-full sm:max-w-xl" data-testid="standard-prices-sheet">
				<SheetHeader>
					<SheetTitle>{row ? t("standardPrices.newVersionTitle") : t("standardPrices.createTitle")}</SheetTitle>
					<SheetDescription>{row ? t("standardPrices.newVersionDesc") : t("standardPrices.sheetDesc")}</SheetDescription>
				</SheetHeader>
				<form onSubmit={onValid} className="space-y-4 px-4 pb-4" noValidate>
					{submitError && (
						<p className="text-destructive text-xs" role="alert" data-testid="standard-prices-form-error" title={submitError}>
							{localizeStandardPriceError(submitError, t)}
						</p>
					)}
					<div className="grid grid-cols-2 gap-3">
						<div className="space-y-2">
							<Label htmlFor="sp-provider">{t("standardPrices.col_provider")}</Label>
							<Input id="sp-provider" aria-invalid={!!errors.provider} data-testid="standard-prices-provider" {...register("provider")} />
							{errors.provider && (
								<p className="text-destructive text-xs" data-testid="standard-prices-provider-error">
									{errors.provider.message}
								</p>
							)}
						</div>
						<div className="space-y-2">
							<Label htmlFor="sp-model">{t("standardPrices.col_model")}</Label>
							<Input id="sp-model" aria-invalid={!!errors.model} data-testid="standard-prices-model" {...register("model")} />
							{errors.model && (
								<p className="text-destructive text-xs" data-testid="standard-prices-model-error">
									{errors.model.message}
								</p>
							)}
						</div>
					</div>
					<div className="grid grid-cols-2 gap-3">
						<div className="space-y-2">
							<Label htmlFor="sp-input">{t("standardPrices.field_input")}</Label>
							<Input
								id="sp-input"
								type="number"
								step="any"
								aria-invalid={!!errors.input_cost_per_million}
								data-testid="standard-prices-input"
								{...register("input_cost_per_million")}
							/>
							{errors.input_cost_per_million && (
								<p className="text-destructive text-xs" data-testid="standard-prices-input-error">
									{errors.input_cost_per_million.message}
								</p>
							)}
						</div>
						<div className="space-y-2">
							<Label htmlFor="sp-output">{t("standardPrices.field_output")}</Label>
							<Input
								id="sp-output"
								type="number"
								step="any"
								aria-invalid={!!errors.output_cost_per_million}
								data-testid="standard-prices-output"
								{...register("output_cost_per_million")}
							/>
							{errors.output_cost_per_million && (
								<p className="text-destructive text-xs" data-testid="standard-prices-output-error">
									{errors.output_cost_per_million.message}
								</p>
							)}
						</div>
					</div>
					<div className="grid grid-cols-2 gap-3">
						<div className="space-y-2">
							<Label htmlFor="sp-cache-read">{t("standardPrices.field_cache_read")}</Label>
							<Input
								id="sp-cache-read"
								type="number"
								step="any"
								placeholder={t("standardPrices.placeholderOptional")}
								data-testid="standard-prices-cache-read"
								{...register("cache_read_cost_per_million")}
							/>
							{errors.cache_read_cost_per_million && (
								<p className="text-destructive text-xs" data-testid="standard-prices-cache-read-error">
									{errors.cache_read_cost_per_million.message}
								</p>
							)}
						</div>
						<div className="space-y-2">
							<Label htmlFor="sp-cost-per-req">{t("standardPrices.field_cost_per_req")}</Label>
							<Input
								id="sp-cost-per-req"
								type="number"
								step="any"
								placeholder={t("standardPrices.placeholderOptional")}
								data-testid="standard-prices-cost-per-req"
								{...register("cost_per_request")}
							/>
							{errors.cost_per_request && (
								<p className="text-destructive text-xs" data-testid="standard-prices-cost-per-req-error">
									{errors.cost_per_request.message}
								</p>
							)}
						</div>
					</div>
					<div className="grid grid-cols-2 gap-3">
						<div className="space-y-2">
							<Label htmlFor="sp-effective-from">{t("standardPrices.field_effective_from")}</Label>
							<Input
								id="sp-effective-from"
								type="datetime-local"
								aria-invalid={!!errors.effective_from}
								data-testid="standard-prices-effective-from"
								{...register("effective_from")}
							/>
							<p className="text-muted-foreground text-xs">{t("standardPrices.effectiveFromHint")}</p>
							{errors.effective_from && (
								<p className="text-destructive text-xs" data-testid="standard-prices-effective-from-error">
									{errors.effective_from.message}
								</p>
							)}
						</div>
						<div className="space-y-2">
							<Label htmlFor="sp-currency">{t("standardPrices.field_currency")}</Label>
							<Input id="sp-currency" value="USD" readOnly disabled data-testid="standard-prices-currency" />
							<p className="text-muted-foreground text-xs">{t("standardPrices.currencyFixedHint")}</p>
						</div>
					</div>
					<div className="space-y-2">
						<Label htmlFor="sp-fx">{t("standardPrices.field_fx")}</Label>
						<Input id="sp-fx" value="1" readOnly disabled data-testid="standard-prices-fx" />
						<p className="text-muted-foreground text-xs">{t("standardPrices.fxNoopHint")}</p>
					</div>

					<div className="border-border space-y-2 rounded-sm border border-dashed p-3">
						<Button
							type="button"
							variant="outline"
							size="sm"
							onClick={onPreviewImpact}
							isLoading={isPreviewing}
							data-testid="standard-prices-preview-impact"
						>
							{t("standardPrices.previewImpact")}
						</Button>
						{previewError && (
							<p className="text-destructive text-xs" data-testid="standard-prices-preview-error" title={getErrorMessage(previewError)}>
								{localizeStandardPriceError(getErrorMessage(previewError), t)}
							</p>
						)}
						{previewData && (
							<div className="space-y-1 text-xs" data-testid="standard-prices-preview-result">
								{previewData.impact?.computed ? (
									<>
										<p data-testid="standard-prices-preview-logs">
											{t("standardPrices.previewImpactLogs", { count: previewData.impact.logs_affected })}
										</p>
										<p data-testid="standard-prices-preview-current">
											{t("standardPrices.previewImpactCurrent", {
												amount: formatUSDDetail(previewData.impact.current_cost),
											})}
										</p>
										<p data-testid="standard-prices-preview-proposed">
											{t("standardPrices.previewImpactProposed", {
												amount: formatUSDDetail(previewData.impact.proposed_cost),
											})}
										</p>
										<p data-testid="standard-prices-preview-delta">
											{t("standardPrices.previewImpactDelta", { amount: formatUSDDetail(previewData.impact.delta) })}
										</p>
									</>
								) : (
									<p className="text-muted-foreground" data-testid="standard-prices-preview-unavailable">
										{t("standardPrices.previewImpactUnavailable")}
									</p>
								)}
							</div>
						)}
					</div>

					<SheetFooter className="px-0">
						<Button type="button" variant="ghost" onClick={() => onOpenChange(false)}>
							{t("cancel")}
						</Button>
						<Button type="submit" isLoading={isSubmitting} data-testid="standard-prices-submit">
							{row ? t("standardPrices.createVersion") : t("create")}
						</Button>
					</SheetFooter>
				</form>
			</SheetContent>
		</Sheet>
	);
}

function SyncStandardPricesDialog({ open, onOpenChange }: { open: boolean; onOpenChange: (open: boolean) => void }) {
	const { t } = useTranslation("reports");
	const [multiplierInput, setMultiplierInput] = useState("1");
	const [previewData, setPreviewData] = useState<StandardPriceSyncResponse | null>(null);
	const [resultData, setResultData] = useState<StandardPriceSyncResponse | null>(null);
	const [dialogError, setDialogError] = useState<string | null>(null);
	const [syncStandardPrices, { isLoading: isSyncing }] = useSyncStandardPricesMutation();

	const parsedMultiplier = Number(multiplierInput);
	const multiplierValid = multiplierInput.trim() !== "" && Number.isFinite(parsedMultiplier) && parsedMultiplier > 0;

	const onPreview = async () => {
		setDialogError(null);
		setResultData(null);
		if (!multiplierValid) {
			setDialogError(t("standardPrices.syncMultiplierInvalid"));
			return;
		}
		try {
			const res = await syncStandardPrices({ multiplier: parsedMultiplier, dry_run: true }).unwrap();
			setPreviewData(res);
		} catch (e) {
			setDialogError(getErrorMessage(e));
		}
	};

	const onApply = async () => {
		setDialogError(null);
		if (!multiplierValid) {
			setDialogError(t("standardPrices.syncMultiplierInvalid"));
			return;
		}
		try {
			const res = await syncStandardPrices({ multiplier: parsedMultiplier, dry_run: false }).unwrap();
			setResultData(res);
			setPreviewData(null);
			toast.success(t("standardPrices.toast.synced", { count: res.created }));
		} catch (e) {
			setDialogError(getErrorMessage(e));
		}
	};

	const summary = resultData ?? previewData;
	const isPreview = !resultData && !!previewData;
	const proposedCount = summary?.proposed ?? (summary ? summary.created + (summary.skipped ?? 0) : 0);

	return (
		<Dialog open={open} onOpenChange={onOpenChange}>
			<DialogContent className="sm:max-w-2xl" data-testid="standard-prices-sync-dialog">
				<DialogHeader>
					<DialogTitle>{t("standardPrices.syncDialogTitle")}</DialogTitle>
					<DialogDescription>{t("standardPrices.syncDialogDesc")}</DialogDescription>
				</DialogHeader>
				<div className="space-y-3">
					<div className="space-y-2">
						<Label htmlFor="sp-sync-multiplier">{t("standardPrices.syncMultiplier")}</Label>
						<Input
							id="sp-sync-multiplier"
							type="number"
							step="any"
							value={multiplierInput}
							onChange={(e) => {
								setMultiplierInput(e.target.value);
								setPreviewData(null);
								setResultData(null);
							}}
							data-testid="standard-prices-sync-multiplier"
						/>
						<p className="text-muted-foreground text-xs">{t("standardPrices.syncMultiplierHint")}</p>
					</div>
					{dialogError && (
						<p className="text-destructive text-xs" role="alert" data-testid="standard-prices-sync-error" title={dialogError}>
							{localizeStandardPriceError(dialogError, t)}
						</p>
					)}
					{summary && (
						<div className="border-border space-y-2 rounded-sm border p-3" data-testid="standard-prices-sync-preview-summary">
							<div className="flex flex-wrap gap-3 text-xs">
								<span data-testid="standard-prices-sync-preview-created">
									{t("standardPrices.syncSummaryCreate", { count: isPreview ? proposedCount : (summary.created ?? 0) })}
								</span>
								<span className="text-muted-foreground" data-testid="standard-prices-sync-preview-skipped">
									{t("standardPrices.syncSummarySkip", { count: summary.skipped ?? 0 })}
								</span>
							</div>
							{(summary.items ?? []).length > 0 && (
								<div className="max-h-56 overflow-auto" data-testid="standard-prices-sync-preview-models">
									<Table>
										<TableHeader>
											<TableRow>
												<TableHead>{t("standardPrices.col_provider")}</TableHead>
												<TableHead>{t("standardPrices.col_model")}</TableHead>
												<TableHead>{t("standardPrices.col_input")}</TableHead>
												<TableHead>{t("standardPrices.col_output")}</TableHead>
												<TableHead>{t("standardPrices.col_version")}</TableHead>
											</TableRow>
										</TableHeader>
										<TableBody>
											{(summary.items ?? []).map((item) => (
												<TableRow
													key={`${item.provider}-${item.model}`}
													data-testid={`standard-prices-sync-item-${item.provider}-${item.model}`}
												>
													<TableCell className="font-mono text-xs">{item.provider}</TableCell>
													<TableCell className="font-mono text-xs">{item.model}</TableCell>
													<TableCell className="font-mono text-xs">{formatUSDRate(item.input_cost_per_million)}</TableCell>
													<TableCell className="font-mono text-xs">{formatUSDRate(item.output_cost_per_million)}</TableCell>
													<TableCell>
														<Badge variant={item.action === "skip" ? "secondary" : "success"}>
															{t(item.action === "skip" ? "standardPrices.syncActionSkip" : "standardPrices.syncActionCreate")}
														</Badge>
													</TableCell>
												</TableRow>
											))}
										</TableBody>
									</Table>
								</div>
							)}
							{resultData && (
								<p className="text-muted-foreground text-xs" data-testid="standard-prices-sync-result">
									{t("standardPrices.syncResult", { created: resultData.created ?? 0, skipped: resultData.skipped ?? 0 })}
								</p>
							)}
						</div>
					)}
				</div>
				<DialogFooter>
					<Button type="button" variant="ghost" onClick={() => onOpenChange(false)}>
						{t("cancel")}
					</Button>
					<Button
						type="button"
						variant="outline"
						onClick={onPreview}
						isLoading={isSyncing && !resultData}
						disabled={isSyncing}
						data-testid="standard-prices-sync-preview-button"
					>
						{t("standardPrices.syncPreview")}
					</Button>
					<Button
						type="button"
						onClick={onApply}
						isLoading={isSyncing && !previewData}
						disabled={isSyncing || !previewData || (previewData.proposed ?? 0) === 0}
						data-testid="standard-prices-sync-apply"
					>
						{t("standardPrices.syncApply")}
					</Button>
				</DialogFooter>
			</DialogContent>
		</Dialog>
	);
}