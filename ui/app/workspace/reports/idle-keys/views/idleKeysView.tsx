import { Badge } from "@/components/ui/badge";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Pagination } from "@/components/ui/pagination";
import { useDebouncedValue } from "@/hooks/useDebounce";
import { getErrorMessage, useListIdleKeysQuery } from "@/lib/store";
import { localizeIdleKeysError } from "@/lib/utils/reportMessages";
import { AlertCircle, Building2, CalendarClock, KeyRound, RefreshCw, Search, UserRound } from "lucide-react";
import { useState } from "react";
import { useTranslation } from "react-i18next";

const PAGE_SIZE = 25;

const dateFormatter = new Intl.DateTimeFormat(undefined, {
	year: "numeric",
	month: "short",
	day: "2-digit",
	hour: "2-digit",
	minute: "2-digit",
});

// /workspace/reports/idle-keys — admin-only "which VKs have not been used
// for N days" report. Threshold, search, only-active and pagination are all
// server-side; rows show the owning team/member so the admin knows who to
// contact without cross-referencing the virtual-key list.
export default function IdleKeysView() {
	const { t } = useTranslation("reports");
	const [idleDaysInput, setIdleDays] = useState(30);
	const idleDays = useDebouncedValue(idleDaysInput, 300) as number;
	const [searchInput, setSearch] = useState("");
	const search = useDebouncedValue(searchInput, 300) as string;
	const [onlyActive, setOnlyActive] = useState(false);
	const [offset, setOffset] = useState(0);

	const queryParams = {
		idle_days: idleDays,
		limit: PAGE_SIZE,
		offset,
		search: search.trim() || undefined,
		only_active: onlyActive || undefined,
	};
	const { data, isLoading, isError, error, refetch, isFetching } = useListIdleKeysQuery(queryParams);

	const rows = data?.rows ?? [];
	const total = data?.total ?? 0;
	const hasFilters = !!searchInput.trim() || onlyActive;

	return (
		<div className="mx-auto max-w-5xl space-y-6 p-8" data-testid="idle-keys">
			<header className="flex flex-wrap items-end justify-between gap-3">
				<div>
					<h1 className="text-foreground flex items-center gap-2 text-2xl font-semibold" data-testid="idle-keys-title">
						<KeyRound className="h-6 w-6" />
						{t("idleKeys.title")}
					</h1>
					<p className="text-muted-foreground mt-1 text-sm">{t("idleKeys.subtitle")}</p>
				</div>
				<button
					type="button"
					onClick={() => refetch()}
					className="text-muted-foreground hover:text-foreground flex items-center gap-1 text-sm"
					data-testid="idle-keys-refresh"
				>
					<RefreshCw className={isFetching ? "h-4 w-4 animate-spin" : "h-4 w-4"} />
					{t("refresh")}
				</button>
			</header>

			<Card>
				<CardHeader>
					<CardTitle className="flex items-center gap-2 text-base">
						<CalendarClock className="h-4 w-4" />
						{t("idleKeys.thresholdTitle")}
					</CardTitle>
					<CardDescription>{t("idleKeys.thresholdDesc")}</CardDescription>
				</CardHeader>
				<CardContent className="space-y-3">
					<div className="flex flex-wrap items-center gap-3">
						<Input
							type="number"
							min={1}
							max={365}
							value={idleDaysInput}
							onChange={(e) => {
								setIdleDays(Math.max(1, Math.min(365, Number(e.target.value) || 30)));
								setOffset(0);
							}}
							className="w-24"
							data-testid="idle-keys-threshold"
						/>
						<span className="text-muted-foreground text-sm">{t("idleKeys.daysLabel", { days: idleDaysInput })}</span>
					</div>
					<div className="flex flex-wrap items-center gap-3">
						<div className="flex items-center gap-2">
							<Search className="text-muted-foreground h-4 w-4" />
							<Input
								type="text"
								placeholder={t("idleKeys.searchPlaceholder")}
								value={searchInput}
								onChange={(e) => {
									setSearch(e.target.value);
									setOffset(0);
								}}
								className="max-w-xs"
								data-testid="idle-keys-search"
							/>
						</div>
						<label
							className="text-muted-foreground flex cursor-pointer items-center gap-2 text-sm"
							data-testid="idle-keys-only-active-label"
						>
							<input
								type="checkbox"
								checked={onlyActive}
								onChange={(e) => {
									setOnlyActive(e.target.checked);
									setOffset(0);
								}}
								className="h-4 w-4"
								data-testid="idle-keys-only-active"
							/>
							{t("idleKeys.onlyActive")}
						</label>
					</div>
				</CardContent>
			</Card>

			{isLoading && (
				<div className="flex min-h-[20vh] items-center justify-center" data-testid="idle-keys-loading">
					<RefreshCw className="text-muted-foreground h-6 w-6 animate-spin" />
				</div>
			)}

			{isError && (
				<Card>
					<CardContent className="py-6">
						<p className="text-destructive text-sm" data-testid="idle-keys-error">
							<span title={getErrorMessage(error)}>{localizeIdleKeysError(getErrorMessage(error), t)}</span>
						</p>
					</CardContent>
				</Card>
			)}

			{!isLoading && !isError && data && (
				<>
					<Card>
						<CardHeader>
							<CardTitle className="text-base">{t("idleKeys.summaryTitle")}</CardTitle>
							<CardDescription>{t("idleKeys.summaryDesc", { count: total, threshold: data.threshold })}</CardDescription>
						</CardHeader>
						<CardContent>
							<p className="text-3xl font-semibold" data-testid="idle-keys-total">
								{total}
							</p>
						</CardContent>
					</Card>

					{rows.length > 0 ? (
						<div className="space-y-2" data-testid="idle-keys-list">
							{rows.map((row) => (
								<Card key={row.id} data-testid={`idle-keys-row-${row.id}`}>
									<CardContent className="py-3">
										<div className="flex flex-wrap items-start justify-between gap-2">
											<div className="min-w-0 flex-1">
												<div className="flex items-center gap-2">
													<p className="truncate font-medium">{row.name}</p>
													{row.last_used_at === null && (
														<Badge variant="outline" className="text-xs">
															<AlertCircle className="mr-1 h-3 w-3" />
															{t("idleKeys.neverUsed")}
														</Badge>
													)}
													{!row.is_active && (
														<Badge variant="secondary" className="text-xs">
															{t("idleKeys.inactive")}
														</Badge>
													)}
												</div>
												<p className="text-muted-foreground text-xs">{row.id}</p>
												{row.description && <p className="text-muted-foreground mt-1 text-xs">{row.description}</p>}
												{(row.team_id || row.user_id) && (
													<div className="text-muted-foreground mt-1 flex flex-wrap items-center gap-3 text-xs">
														{row.team_id && (
															<span className="flex items-center gap-1" data-testid={`idle-keys-team-${row.id}`}>
																<Building2 className="h-3 w-3" />
																{t("idleKeys.teamAttribution", { name: row.team_name || row.team_id })}
															</span>
														)}
														{row.user_id && (
															<span className="flex items-center gap-1" data-testid={`idle-keys-user-${row.id}`}>
																<UserRound className="h-3 w-3" />
																{t("idleKeys.userAttribution", { name: row.user_name || row.user_id })}
															</span>
														)}
													</div>
												)}
											</div>
											<div className="text-right text-xs">
												<p className="text-muted-foreground">{t("idleKeys.lastUsed")}</p>
												<p className="font-medium">
													{row.last_used_at ? dateFormatter.format(new Date(row.last_used_at)) : t("idleKeys.never")}
												</p>
											</div>
										</div>
									</CardContent>
								</Card>
							))}
							{total > PAGE_SIZE && (
								<Pagination
									offset={offset}
									limit={PAGE_SIZE}
									totalCount={total}
									onOffsetChange={setOffset}
									showItemsInfo
									dataTestIdPrefix="idle-keys-pagination"
								/>
							)}
						</div>
					) : (
						<Card>
							<CardContent className="py-8 text-center">
								<p className="text-muted-foreground text-sm" data-testid="idle-keys-empty">
									{hasFilters ? t("idleKeys.emptyFiltered") : t("idleKeys.empty")}
								</p>
							</CardContent>
						</Card>
					)}
				</>
			)}
		</div>
	);
}