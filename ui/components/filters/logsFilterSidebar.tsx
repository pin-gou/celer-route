import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { Collapsible, CollapsibleContent, CollapsibleTrigger } from "@/components/ui/collapsible";
import { Input } from "@/components/ui/input";
import { ScrollArea } from "@/components/ui/scrollArea";
import { Sheet, SheetContent, SheetDescription, SheetTitle } from "@/components/ui/sheet";
import { Skeleton } from "@/components/ui/skeleton";
import { TruncatedLabel } from "@/components/ui/truncatedLabel";
import { TeamSelector } from "@/components/entitySelectors/teamSelector";
import { UserSelector } from "@/components/entitySelectors/userSelector";
import { useIsMobile } from "@/hooks/use-mobile";
import { RequestTypeLabels, RequestTypes, RoutingEngineUsedLabels, Statuses } from "@/lib/constants/logs";
import { useGetAvailableFilterDataQuery, useGetCustomersQuery, useGetProvidersQuery } from "@/lib/store";
import type { LogFilters } from "@/lib/types/logs";
import { cn } from "@/lib/utils";
import { ChevronDown, Filter as FilterIcon, LoaderCircle, PanelLeftClose, PanelLeftOpen, Plus, RotateCcw, Search } from "lucide-react";
import { Ref, useCallback, useEffect, useMemo, useRef, useState } from "react";
import { useTranslation } from "react-i18next";

const COLLAPSE_STORAGE_KEY = "logs-filter-sidebar-collapsed";

// ---------------------------------------------------------------------------
// LogsSidebar – orchestrator
// ---------------------------------------------------------------------------

interface LogsSidebarProps {
	filters: LogFilters;
	onFiltersChange: (filters: LogFilters) => void;
}

export function LogsFilterSidebar({ filters, onFiltersChange }: LogsSidebarProps) {
	const { t } = useTranslation("logs");
	const isMobile = useIsMobile();
	const [collapsed, setCollapsed] = useState(false);
	const [mobileOpen, setMobileOpen] = useState(false);

	// Load persisted collapsed state on mount
	useEffect(() => {
		if (typeof window === "undefined") return;
		const stored = window.localStorage.getItem(COLLAPSE_STORAGE_KEY);
		if (stored === "true") setCollapsed(true);
	}, []);

	// Auto-collapse after 3s when the viewport is ≤1920px wide.
	// This is a one-time adjustment on page load to give more space to the
	// table on smaller screens. The collapsed state is NOT persisted to
	// localStorage so the user's manual preference survives this heuristic.
	useEffect(() => {
		if (typeof window === "undefined") return;
		if (window.innerWidth > 1920) return;
		const timer = setTimeout(() => {
			setCollapsed(true);
		}, 3000);
		return () => clearTimeout(timer);
	}, []);

	const toggleCollapsed = useCallback(() => {
		setCollapsed((prev) => {
			const next = !prev;
			if (typeof window !== "undefined") {
				window.localStorage.setItem(COLLAPSE_STORAGE_KEY, String(next));
			}
			return next;
		});
	}, []);

	const activeFilterCount = useMemo(() => {
		const excludedKeys = ["start_time", "end_time", "content_search", "metadata_filters", "period", "polling"];
		let count = Object.entries(filters).reduce((c, [key, value]) => {
			if (excludedKeys.includes(key)) return c;
			if (Array.isArray(value)) return c + value.length;
			return c + (value ? 1 : 0);
		}, 0);
		if (filters.metadata_filters) {
			count += Object.keys(filters.metadata_filters).length;
		}
		return count;
	}, [filters]);

	const handleReset = useCallback(() => {
		onFiltersChange({
			start_time: filters.start_time,
			end_time: filters.end_time,
		});
	}, [filters.start_time, filters.end_time, onFiltersChange]);

	// Collapsed: thin rail with vertical "Filters" label — whole rail is clickable to expand
	const showFiltersLabel = t("filterSidebar.showFilters");
	const hideFiltersLabel = t("filterSidebar.hideFilters");

	// Reused filter body — same content for desktop panel and mobile drawer
	const filterBody = (
		<div className="bg-card flex h-full w-64 shrink-0 flex-col rounded-r-md">
			{/* Header */}
			<div className="flex h-11 items-center justify-between border-b pr-2 pl-5">
				<span className="text-sm font-semibold">{t("filterSidebar.title")}</span>
				<div className="flex items-center gap-1">
					{activeFilterCount > 0 && (
						<Button variant="outline" size="sm" className="text-muted-foreground h-7 px-2 text-xs" onClick={handleReset}>
							<RotateCcw className="size-3" />
							{t("filterSidebar.reset")}
						</Button>
					)}
					{!isMobile && (
						<Button
							variant="ghost"
							size="icon"
							className="size-7"
							onClick={toggleCollapsed}
							title={hideFiltersLabel}
							aria-label={hideFiltersLabel}
						>
							<PanelLeftClose className="size-4" />
						</Button>
					)}
				</div>
			</div>

			<ScrollArea className="flex flex-1 overflow-y-auto p-2 pb-0" viewportClassName="no-table">
				<div className="flex grow flex-col gap-1">
					{/* First 2 open by default */}
					<StatusFilter filters={filters} onFiltersChange={onFiltersChange} defaultOpen />
					<ModelsFilter filters={filters} onFiltersChange={onFiltersChange} defaultOpen />
					{/* Rest closed unless they have active filters */}
					<SelectedKeysFilter filters={filters} onFiltersChange={onFiltersChange} />
					<VirtualKeysFilter filters={filters} onFiltersChange={onFiltersChange} />
					<TeamFilter filters={filters} onFiltersChange={onFiltersChange} />
					<UserFilter filters={filters} onFiltersChange={onFiltersChange} />
					<CustomerFilter filters={filters} onFiltersChange={onFiltersChange} />
					<ProvidersFilter filters={filters} onFiltersChange={onFiltersChange} />
					<AppFilter filters={filters} onFiltersChange={onFiltersChange} />
					<TypeFilter filters={filters} onFiltersChange={onFiltersChange} />
					<AliasesFilter filters={filters} onFiltersChange={onFiltersChange} />
					<RoutingEnginesFilter filters={filters} onFiltersChange={onFiltersChange} />
					<RoutingRulesFilter filters={filters} onFiltersChange={onFiltersChange} />
					<LocalCachingFilter filters={filters} onFiltersChange={onFiltersChange} />
					<SessionFilter filters={filters} onFiltersChange={onFiltersChange} />
					<StopReasonFilter filters={filters} onFiltersChange={onFiltersChange} />
					<MetadataFilters filters={filters} onFiltersChange={onFiltersChange} />
				</div>
			</ScrollArea>
		</div>
	);

	// Mobile: a small inline "Filters" trigger pill (rendered at the sidebar's
	// normal slot) plus a left-side drawer. The pill mirrors the active-filter
	// count badge so the user can see at a glance whether any filters are on.
	if (isMobile) {
		return (
			<Sheet open={mobileOpen} onOpenChange={setMobileOpen}>
				<Button
					variant="outline"
					size="sm"
					className="text-muted-foreground h-7 gap-1.5 px-2 text-xs"
					onClick={() => setMobileOpen(true)}
					data-testid="logs-filter-trigger"
					aria-label={showFiltersLabel}
				>
					<FilterIcon className="size-3.5" />
					{t("filterSidebar.title")}
					{activeFilterCount > 0 && (
						<span className="bg-primary/10 text-primary flex h-4 min-w-4 items-center justify-center rounded-full px-1 text-[10px] font-medium tabular-nums">
							{activeFilterCount}
						</span>
					)}
				</Button>
				<SheetContent side="left" className="bg-card w-80 max-w-[90vw] gap-0 p-0" data-testid="logs-filter-sheet">
					<SheetTitle className="sr-only">{t("filterSidebar.title")}</SheetTitle>
					<SheetDescription className="sr-only">{t("filterSidebar.title")}</SheetDescription>
					{filterBody}
				</SheetContent>
			</Sheet>
		);
	}

	return (
		<div className="flex h-full shrink-0">
			{/* Collapsed rail — always mounted so the button is clickable even when expanded */}
			<button
				type="button"
				onClick={collapsed ? toggleCollapsed : undefined}
				className={`bg-card group flex shrink-0 cursor-pointer flex-col items-center gap-3 overflow-hidden rounded-r-md py-4 text-sm font-medium transition-[width] duration-300 ease-in-out ${collapsed ? "w-10" : "w-0"}`}
				title={collapsed ? showFiltersLabel : undefined}
				aria-label={collapsed ? showFiltersLabel : undefined}
			>
				<PanelLeftOpen className="text-muted-foreground group-hover:text-foreground size-4 transition-colors" />
				<span className="rotate-180 select-none [writing-mode:vertical-rl]">{t("filterSidebar.title")}</span>
				{activeFilterCount > 0 && (
					<span className="bg-primary/10 text-primary flex size-6 items-center justify-center rounded-full text-xs font-medium">
						{activeFilterCount}
					</span>
				)}
			</button>

			{/* Expanded panel — width transitions between 0 and 256px */}
			<div className={`overflow-hidden transition-[width] duration-300 ease-in-out ${collapsed ? "w-0" : "w-64"}`}>{filterBody}</div>
		</div>
	);
}

// ---------------------------------------------------------------------------
// Shared helpers & primitives
// ---------------------------------------------------------------------------

function groupByName(items: { name: string; id: string }[]) {
	const map = new Map<string, string[]>();
	for (const item of items) {
		const ids = map.get(item.name) || [];
		ids.push(item.id);
		map.set(item.name, ids);
	}
	return map;
}

function dedup(items: { name: string }[]) {
	return [...new Map(items.map((i) => [i.name, i])).values()].map((i) => i.name);
}

/** Shared props every individual filter component receives. */
interface FilterComponentProps {
	filters: LogFilters;
	onFiltersChange: (filters: LogFilters) => void;
	defaultOpen?: boolean;
}

// ---------------------------------------------------------------------------
// FilterSection – collapsible wrapper
// ---------------------------------------------------------------------------

function FilterSectionSkeleton({ rows = 3 }: { rows?: number }) {
	return (
		<>
			{Array.from({ length: rows }).map((_, i) => (
				<div key={i} className="flex items-center gap-2.5 px-3 py-2">
					<Skeleton className="size-4 shrink-0 rounded-[4px]" />
					<Skeleton className="h-3.5 w-full rounded" />
				</div>
			))}
		</>
	);
}

function FilterSection({
	title,
	children,
	defaultOpen = false,
	loading = false,
	onOpenChange,
	testId,
}: {
	title: string;
	children: React.ReactNode;
	defaultOpen?: boolean;
	loading?: boolean;
	onOpenChange?: (open: boolean) => void;
	testId?: string;
}) {
	const [open, setOpen] = useState(defaultOpen);

	useEffect(() => {
		if (defaultOpen) setOpen(true);
	}, [defaultOpen]);

	const handleOpenChange = (next: boolean) => {
		setOpen(next);
		onOpenChange?.(next);
	};

	return (
		<Collapsible open={open} onOpenChange={handleOpenChange} className="last:pb-2">
			<CollapsibleTrigger
				className="flex h-8 w-full cursor-pointer items-center gap-1.5 px-2 py-2 text-sm font-medium hover:opacity-80"
				data-testid={testId}
			>
				<ChevronDown className={cn("size-3.5 transition-transform", open ? "rotate-0" : "-rotate-90")} />
				<span>{title}</span>
			</CollapsibleTrigger>
			<CollapsibleContent className="pt-1">
				<div className="divide-border divide-y overflow-hidden rounded-sm border">{loading ? <FilterSectionSkeleton /> : children}</div>
			</CollapsibleContent>
		</Collapsible>
	);
}

// ---------------------------------------------------------------------------
// CheckboxFilterItem – single checkbox row
// ---------------------------------------------------------------------------

function CheckboxFilterItem({
	label,
	checked,
	onCheckedChange,
	labelClassName,
	testId,
}: {
	label: string;
	checked: boolean;
	onCheckedChange: (checked: boolean) => void;
	labelClassName?: string;
	testId?: string;
}) {
	return (
		<label className="hover:bg-muted/50 flex cursor-pointer items-center gap-2.5 px-3 py-2 text-sm" data-testid={testId}>
			<Checkbox checked={checked} onCheckedChange={onCheckedChange} />
			<TruncatedLabel className={labelClassName}>{label}</TruncatedLabel>
		</label>
	);
}

// ---------------------------------------------------------------------------
// SearchableCheckboxList – list of checkbox rows with a search input.
// Caller passes `inputRef` to control focus (see `useAutoFocusOnOpen`).
// ---------------------------------------------------------------------------

function useAutoFocusOnOpen(isOpen: boolean) {
	const ref = useRef<HTMLInputElement>(null);
	useEffect(() => {
		if (isOpen) ref.current?.focus({ preventScroll: true });
	}, [isOpen]);
	return ref;
}

function SearchableCheckboxList({
	items,
	isSelected,
	onToggle,
	placeholder = "Search...",
	inputRef,
	testIdPrefix,
	normalizeTestIdKey = false,
	allowCustom = false,
	onSearch,
	fetching,
}: {
	items: { key: string; label: string }[];
	isSelected: (key: string) => boolean;
	onToggle: (key: string) => void;
	placeholder?: string;
	inputRef?: Ref<HTMLInputElement>;
	testIdPrefix?: string;
	// When true, item keys are slugified before composing the per-row data-testid
	// (e.g. "Claude Desktop" -> "claude-desktop"). Use for free-form keys like app
	// names so E2E selectors stay space/case-stable; leave off for already-safe keys.
	normalizeTestIdKey?: boolean;
	allowCustom?: boolean;
	onSearch?: (query: string) => void;
	fetching?: boolean;
}) {
	const { t } = useTranslation("logs");
	const [query, setQuery] = useState("");
	const normalized = query.trim().toLowerCase();
	const filtered = normalized ? items.filter((item) => item.label.toLowerCase().includes(normalized)) : items;
	const trimmed = query.trim();
	const hasExactMatch = trimmed !== "" && items.some((item) => item.label.toLowerCase() === trimmed.toLowerCase());
	const showAddCustom = allowCustom && trimmed !== "" && !hasExactMatch;

	useEffect(() => {
		if (!onSearch) return;
		const timer = setTimeout(() => {
			onSearch(query.trim());
		}, 300);
		return () => clearTimeout(timer);
	}, [query, onSearch]);

	const commitCustom = () => {
		if (!showAddCustom) return;
		onToggle(trimmed);
		setQuery("");
	};

	return (
		<>
			<div className="relative border-b">
				{fetching ? (
					<LoaderCircle className="text-muted-foreground pointer-events-none absolute top-1/2 left-2.5 size-3.5 -translate-y-1/2 animate-spin" />
				) : (
					<Search className="text-muted-foreground pointer-events-none absolute top-1/2 left-2.5 size-3.5 -translate-y-1/2" />
				)}
				<Input
					ref={inputRef}
					value={query}
					onChange={(e) => setQuery(e.target.value)}
					onKeyDown={(e) => {
						if (e.key === "Enter") {
							e.preventDefault();
							commitCustom();
						}
					}}
					placeholder={placeholder}
					className="h-8 border-0 pl-8 text-xs"
					data-testid={testIdPrefix ? `${testIdPrefix}-search` : undefined}
				/>
			</div>
			{filtered.map((item) => (
				<CheckboxFilterItem
					key={item.key}
					label={item.label}
					checked={isSelected(item.key)}
					onCheckedChange={() => onToggle(item.key)}
					testId={
						testIdPrefix
							? `${testIdPrefix}-checkbox-${
									normalizeTestIdKey
										? item.key
												.toLowerCase()
												.replace(/[^a-z0-9]+/g, "-")
												.replace(/^-+|-+$/g, "")
										: item.key
								}`
							: undefined
					}
				/>
			))}
			{filtered.length === 0 && !showAddCustom && (
				<div className="text-muted-foreground flex h-9 items-center px-3 text-xs">{t("filterSidebar.noResults")}</div>
			)}
			{showAddCustom && (
				<button
					type="button"
					onClick={commitCustom}
					className="hover:bg-muted/50 flex w-full cursor-pointer items-center gap-2.5 px-3 py-2 text-left text-sm"
					data-testid={testIdPrefix ? `${testIdPrefix}-add-custom` : undefined}
				>
					<Plus className="text-muted-foreground size-3.5 shrink-0" />
					<span className="truncate">
						{t("filterSidebar.use")} <span className="font-medium">&quot;{trimmed}&quot;</span>
					</span>
				</button>
			)}
		</>
	);
}

// ---------------------------------------------------------------------------
// StatusFilter
// ---------------------------------------------------------------------------

function StatusFilter({ filters, onFiltersChange, defaultOpen }: FilterComponentProps) {
	const { t } = useTranslation("logs");
	const hasActive = (filters.status || []).length > 0;
	return (
		<FilterSection title={t("filterSidebar.status")} defaultOpen={defaultOpen || hasActive} testId="status-filter-toggle">
			{Statuses.map((status) => (
				<CheckboxFilterItem
					key={status}
					labelClassName="capitalize"
					label={status}
					checked={(filters.status || []).includes(status)}
					onCheckedChange={() => {
						const current = filters.status || [];
						const next = current.includes(status) ? current.filter((s) => s !== status) : [...current, status];
						onFiltersChange({ ...filters, status: next });
					}}
					testId={`status-filter-checkbox-${status}`}
				/>
			))}
		</FilterSection>
	);
}

// ---------------------------------------------------------------------------
// StopReasonFilter – fetches available stop reasons internally
// ---------------------------------------------------------------------------

function StopReasonFilter({ filters, onFiltersChange, defaultOpen }: FilterComponentProps) {
	const { t } = useTranslation("logs");
	const hasActive = (filters.stop_reasons || []).length > 0;
	const [opened, setOpened] = useState(defaultOpen || hasActive);
	const searchInputRef = useAutoFocusOnOpen(opened);
	const [searchQuery, setSearchQuery] = useState("");
	const {
		data: filterData,
		isUninitialized,
		isLoading,
		isFetching,
	} = useGetAvailableFilterDataQuery({ dimensions: ["stop_reasons"], q: searchQuery || undefined }, { skip: !opened && !hasActive });
	const availableStopReasons = filterData?.stop_reasons || [];
	const items = useMemo(() => {
		const seen = new Set(availableStopReasons);
		const extras = (filters.stop_reasons || []).filter((r) => !seen.has(r));
		return [...availableStopReasons, ...extras].map((r) => ({ key: r, label: r }));
	}, [availableStopReasons, filters.stop_reasons]);

	if (!isUninitialized && !isLoading && availableStopReasons.length === 0 && !hasActive && !opened) return null;

	return (
		<FilterSection
			title={t("filterSidebar.stopReason")}
			defaultOpen={defaultOpen || hasActive}
			loading={isLoading}
			onOpenChange={setOpened}
			testId="stop-reason-filter-toggle"
		>
			<SearchableCheckboxList
				inputRef={searchInputRef}
				placeholder={t("filterSidebar.searchOrAdd", { label: t("filterSidebar.stopReason") })}
				items={items}
				allowCustom
				isSelected={(reason) => (filters.stop_reasons || []).includes(reason)}
				onToggle={(reason) => {
					const current = filters.stop_reasons || [];
					const next = current.includes(reason) ? current.filter((r) => r !== reason) : [...current, reason];
					onFiltersChange({ ...filters, stop_reasons: next });
				}}
				onSearch={setSearchQuery}
				fetching={isFetching}
				testIdPrefix="stop-reason-filter"
			/>
		</FilterSection>
	);
}

// ---------------------------------------------------------------------------
// AppFilter
// ---------------------------------------------------------------------------

function AppFilter({ filters, onFiltersChange, defaultOpen }: FilterComponentProps) {
	const { t } = useTranslation("logs");
	const hasActive = (filters.apps || []).length > 0;
	const [opened, setOpened] = useState(defaultOpen || hasActive);
	const searchInputRef = useAutoFocusOnOpen(opened);
	const {
		data: filterData,
		isUninitialized,
		isLoading,
	} = useGetAvailableFilterDataQuery({ dimensions: ["apps"] }, { skip: !opened && !hasActive });
	const availableApps = useMemo(() => (filterData?.apps as string[] | undefined) || [], [filterData]);
	const items = useMemo(
		() => [...new Set([...availableApps, ...(filters.apps || [])])].sort().map((name) => ({ key: name, label: name })),
		[availableApps, filters.apps],
	);

	if (!isUninitialized && !isLoading && availableApps.length === 0 && !hasActive && !opened) return null;

	const selectedSet = new Set(filters.apps || []);

	return (
		<FilterSection
			title={t("filterSidebar.app")}
			defaultOpen={defaultOpen || hasActive}
			loading={isLoading}
			onOpenChange={setOpened}
			testId="app-filter-toggle"
		>
			<SearchableCheckboxList
				inputRef={searchInputRef}
				placeholder={t("filterSidebar.searchPlaceholder", { label: t("filterSidebar.app") })}
				items={items}
				isSelected={(appName) => selectedSet.has(appName)}
				onToggle={(appName) => {
					const current = filters.apps || [];
					const next = current.includes(appName) ? current.filter((app) => app !== appName) : [...current, appName];
					onFiltersChange({ ...filters, apps: next.length > 0 ? next : undefined });
				}}
				testIdPrefix="app-filter"
				normalizeTestIdKey
			/>
		</FilterSection>
	);
}

// ---------------------------------------------------------------------------
// ProvidersFilter – fetches providers internally
// ---------------------------------------------------------------------------

function ProvidersFilter({ filters, onFiltersChange, defaultOpen }: FilterComponentProps) {
	const { t } = useTranslation("logs");
	const hasActive = (filters.providers || []).length > 0;
	const [opened, setOpened] = useState(defaultOpen || hasActive);
	const searchInputRef = useAutoFocusOnOpen(opened);
	const { data: providersData, isUninitialized, isLoading } = useGetProvidersQuery(undefined, { skip: !opened && !hasActive });
	const availableProviders = providersData || [];

	// Hide only if data was fetched (not loading) and came back empty, and the user hasn't opened the section
	if (!isUninitialized && !isLoading && availableProviders.length === 0 && !hasActive && !opened) return null;

	return (
		<FilterSection
			title={t("filterSidebar.providers")}
			defaultOpen={defaultOpen || hasActive}
			loading={isLoading}
			onOpenChange={setOpened}
			testId="providers-filter-toggle"
		>
			<SearchableCheckboxList
				inputRef={searchInputRef}
				placeholder={t("filterSidebar.searchPlaceholder", { label: t("filterSidebar.providers") })}
				items={availableProviders.map((p) => ({ key: p.name, label: p.name }))}
				isSelected={(name) => (filters.providers || []).includes(name)}
				onToggle={(name) => {
					const current = filters.providers || [];
					const next = current.includes(name) ? current.filter((p) => p !== name) : [...current, name];
					onFiltersChange({ ...filters, providers: next });
				}}
				testIdPrefix="providers-filter"
			/>
		</FilterSection>
	);
}

// ---------------------------------------------------------------------------
// TypeFilter
// ---------------------------------------------------------------------------

function TypeFilter({ filters, onFiltersChange, defaultOpen }: FilterComponentProps) {
	const { t } = useTranslation("logs");
	const hasActive = (filters.objects || []).length > 0;
	return (
		<FilterSection title={t("filterSidebar.type")} defaultOpen={defaultOpen || hasActive} testId="type-filter-toggle">
			{RequestTypes.map((type) => {
				const label = RequestTypeLabels[type as keyof typeof RequestTypeLabels] ?? type;
				return (
					<CheckboxFilterItem
						key={type}
						label={label}
						checked={(filters.objects || []).includes(type)}
						onCheckedChange={() => {
							const current = filters.objects || [];
							const next = current.includes(type) ? current.filter((t) => t !== type) : [...current, type];
							onFiltersChange({ ...filters, objects: next });
						}}
						testId={`type-filter-checkbox-${type}`}
					/>
				);
			})}
		</FilterSection>
	);
}

// ---------------------------------------------------------------------------
// ModelsFilter – fetches available models internally
// ---------------------------------------------------------------------------

function ModelsFilter({ filters, onFiltersChange, defaultOpen }: FilterComponentProps) {
	const { t } = useTranslation("logs");
	const hasActive = (filters.models || []).length > 0;
	const [opened, setOpened] = useState(defaultOpen || hasActive);
	const searchInputRef = useAutoFocusOnOpen(opened);
	const [searchQuery, setSearchQuery] = useState("");
	const {
		data: filterData,
		isUninitialized,
		isLoading,
		isFetching,
	} = useGetAvailableFilterDataQuery({ dimensions: ["models"], q: searchQuery || undefined }, { skip: !opened && !hasActive });
	const availableModels = filterData?.models || [];
	const items = useMemo(() => {
		const seen = new Set(availableModels);
		const extras = (filters.models || []).filter((m) => !seen.has(m));
		return [...availableModels, ...extras].map((m) => ({ key: m, label: m }));
	}, [availableModels, filters.models]);

	if (!isUninitialized && !isLoading && availableModels.length === 0 && !hasActive && !opened) return null;

	return (
		<FilterSection
			title={t("filterSidebar.models")}
			defaultOpen={defaultOpen || hasActive}
			loading={isLoading}
			onOpenChange={setOpened}
			testId="models-filter-toggle"
		>
			<SearchableCheckboxList
				inputRef={searchInputRef}
				placeholder={t("filterSidebar.searchOrAdd", { label: t("filterSidebar.model") })}
				items={items}
				allowCustom
				isSelected={(model) => (filters.models || []).includes(model)}
				onToggle={(model) => {
					const current = filters.models || [];
					const next = current.includes(model) ? current.filter((m) => m !== model) : [...current, model];
					onFiltersChange({ ...filters, models: next });
				}}
				onSearch={setSearchQuery}
				fetching={isFetching}
				testIdPrefix="models-filter"
			/>
		</FilterSection>
	);
}

// ---------------------------------------------------------------------------
// AliasesFilter – fetches available aliases internally
// ---------------------------------------------------------------------------

function AliasesFilter({ filters, onFiltersChange, defaultOpen }: FilterComponentProps) {
	const { t } = useTranslation("logs");
	const hasActive = (filters.aliases || []).length > 0;
	const [opened, setOpened] = useState(defaultOpen || hasActive);
	const searchInputRef = useAutoFocusOnOpen(opened);
	const [searchQuery, setSearchQuery] = useState("");
	const {
		data: filterData,
		isUninitialized,
		isLoading,
		isFetching,
	} = useGetAvailableFilterDataQuery({ dimensions: ["aliases"], q: searchQuery || undefined }, { skip: !opened && !hasActive });
	const availableAliases = filterData?.aliases || [];
	const items = useMemo(() => {
		const seen = new Set(availableAliases);
		const extras = (filters.aliases || []).filter((a) => !seen.has(a));
		return [...availableAliases, ...extras].map((a) => ({ key: a, label: a }));
	}, [availableAliases, filters.aliases]);

	if (!isUninitialized && !isLoading && availableAliases.length === 0 && !hasActive && !opened) return null;

	return (
		<FilterSection
			title={t("filterSidebar.aliases")}
			defaultOpen={defaultOpen || hasActive}
			loading={isLoading}
			onOpenChange={setOpened}
			testId="aliases-filter-toggle"
		>
			<SearchableCheckboxList
				inputRef={searchInputRef}
				placeholder={t("filterSidebar.searchOrAdd", { label: t("filterSidebar.alias") })}
				items={items}
				allowCustom
				isSelected={(alias) => (filters.aliases || []).includes(alias)}
				onToggle={(alias) => {
					const current = filters.aliases || [];
					const next = current.includes(alias) ? current.filter((a) => a !== alias) : [...current, alias];
					onFiltersChange({ ...filters, aliases: next });
				}}
				onSearch={setSearchQuery}
				fetching={isFetching}
				testIdPrefix="aliases-filter"
			/>
		</FilterSection>
	);
}

// ---------------------------------------------------------------------------
// SelectedKeysFilter – fetches keys, resolves name→IDs for deduplication
// ---------------------------------------------------------------------------

function SelectedKeysFilter({ filters, onFiltersChange, defaultOpen }: FilterComponentProps) {
	const { t } = useTranslation("logs");
	const hasActive = (filters.selected_key_ids || []).length > 0;
	const [opened, setOpened] = useState(defaultOpen || hasActive);
	const searchInputRef = useAutoFocusOnOpen(opened);
	const [searchQuery, setSearchQuery] = useState("");
	const {
		data: filterData,
		isUninitialized,
		isLoading,
		isFetching,
	} = useGetAvailableFilterDataQuery({ dimensions: ["selected_keys"], q: searchQuery || undefined }, { skip: !opened && !hasActive });
	const availableSelectedKeys = filterData?.selected_keys || [];
	const nameToIds = useMemo(() => groupByName(availableSelectedKeys), [availableSelectedKeys]);

	if (!isUninitialized && !isLoading && availableSelectedKeys.length === 0 && !hasActive && !opened) return null;

	const toggle = (name: string) => {
		const resolvedIds = nameToIds.get(name) || [name];
		const current = filters.selected_key_ids || [];
		const allSelected = resolvedIds.every((id) => current.includes(id));
		const next = allSelected
			? current.filter((v) => !resolvedIds.includes(v))
			: [...current, ...resolvedIds.filter((id) => !current.includes(id))];
		onFiltersChange({ ...filters, selected_key_ids: next });
	};

	const isSelected = (name: string) => {
		const resolvedIds = nameToIds.get(name) || [name];
		const current = filters.selected_key_ids || [];
		return resolvedIds.every((id) => current.includes(id));
	};

	return (
		<FilterSection
			title={t("filterSidebar.selectedKeys")}
			defaultOpen={defaultOpen || hasActive}
			loading={isLoading}
			onOpenChange={setOpened}
			testId="selected-keys-filter-toggle"
		>
			<SearchableCheckboxList
				inputRef={searchInputRef}
				placeholder={t("filterSidebar.searchPlaceholder", { label: t("filterSidebar.selectedKey") })}
				items={dedup(availableSelectedKeys).map((name) => ({ key: name, label: name }))}
				isSelected={isSelected}
				onToggle={toggle}
				onSearch={setSearchQuery}
				fetching={isFetching}
				testIdPrefix="selected-keys-filter"
			/>
		</FilterSection>
	);
}

// ---------------------------------------------------------------------------
// VirtualKeysFilter
// ---------------------------------------------------------------------------

function VirtualKeysFilter({ filters, onFiltersChange, defaultOpen }: FilterComponentProps) {
	const { t } = useTranslation("logs");
	const hasActive = (filters.virtual_key_ids || []).length > 0;
	const [opened, setOpened] = useState(defaultOpen || hasActive);
	const searchInputRef = useAutoFocusOnOpen(opened);
	const [searchQuery, setSearchQuery] = useState("");
	const {
		data: filterData,
		isUninitialized,
		isLoading,
		isFetching,
	} = useGetAvailableFilterDataQuery({ dimensions: ["virtual_keys"], q: searchQuery || undefined }, { skip: !opened && !hasActive });
	const availableVirtualKeys = filterData?.virtual_keys || [];
	const nameToIds = useMemo(() => groupByName(availableVirtualKeys), [availableVirtualKeys]);

	if (!isUninitialized && !isLoading && availableVirtualKeys.length === 0 && !hasActive && !opened) return null;

	const toggle = (name: string) => {
		const resolvedIds = nameToIds.get(name) || [name];
		const current = filters.virtual_key_ids || [];
		const allSelected = resolvedIds.every((id) => current.includes(id));
		const next = allSelected
			? current.filter((v) => !resolvedIds.includes(v))
			: [...current, ...resolvedIds.filter((id) => !current.includes(id))];
		onFiltersChange({ ...filters, virtual_key_ids: next });
	};

	const isSelected = (name: string) => {
		const resolvedIds = nameToIds.get(name) || [name];
		const current = filters.virtual_key_ids || [];
		return resolvedIds.every((id) => current.includes(id));
	};

	return (
		<FilterSection
			title={t("filterSidebar.virtualKeys")}
			defaultOpen={defaultOpen || hasActive}
			loading={isLoading}
			onOpenChange={setOpened}
			testId="virtual-keys-filter-toggle"
		>
			<SearchableCheckboxList
				inputRef={searchInputRef}
				placeholder={t("filterSidebar.searchPlaceholder", { label: t("filterSidebar.virtualKeys") })}
				items={dedup(availableVirtualKeys).map((name) => ({ key: name, label: name }))}
				isSelected={isSelected}
				onToggle={toggle}
				onSearch={setSearchQuery}
				fetching={isFetching}
				testIdPrefix="virtual-keys-filter"
			/>
		</FilterSection>
	);
}

// ---------------------------------------------------------------------------
// TeamFilter / UserFilter / CustomerFilter — the ownership dimensions a log
// row carries (governance). Dashboard reuses this sidebar, so adding them here
// gives both Logs and Dashboard the same filtering vocabulary.
//
// Team and user reuse the shared async entity selectors in multi mode; customer
// is a deliberately minimal checkbox list over the existing customers query
// rather than a new selector wrapper.
// ---------------------------------------------------------------------------

function TeamFilter({ filters, onFiltersChange, defaultOpen }: FilterComponentProps) {
	const { t } = useTranslation("logs");
	const hasActive = (filters.team_ids || []).length > 0;
	return (
		<FilterSection title={t("filterSidebar.teams")} defaultOpen={defaultOpen || hasActive} testId="team-filter-toggle">
			<div className="p-2">
				<TeamSelector
					multiple
					value={filters.team_ids ?? []}
					onChange={(ids) => onFiltersChange({ ...filters, team_ids: ids.length > 0 ? ids : undefined })}
					placeholder={t("filterSidebar.teams")}
				/>
			</div>
		</FilterSection>
	);
}

function UserFilter({ filters, onFiltersChange, defaultOpen }: FilterComponentProps) {
	const { t } = useTranslation("logs");
	const hasActive = (filters.user_ids || []).length > 0;
	return (
		<FilterSection title={t("filterSidebar.users")} defaultOpen={defaultOpen || hasActive} testId="user-filter-toggle">
			<div className="p-2">
				<UserSelector
					multiple
					value={filters.user_ids ?? []}
					onChange={(ids) => onFiltersChange({ ...filters, user_ids: ids.length > 0 ? ids : undefined })}
					placeholder={t("filterSidebar.users")}
				/>
			</div>
		</FilterSection>
	);
}

function CustomerFilter({ filters, onFiltersChange, defaultOpen }: FilterComponentProps) {
	const { t } = useTranslation("logs");
	const hasActive = (filters.customer_ids || []).length > 0;
	const [opened, setOpened] = useState(defaultOpen || hasActive);
	const searchInputRef = useAutoFocusOnOpen(opened);
	const { data: customersData, isLoading } = useGetCustomersQuery({ limit: 100 }, { skip: !opened && !hasActive });
	const customers = customersData?.customers ?? [];

	const items = useMemo(() => {
		const known = new Set(customers.map((c) => c.id));
		const extras = (filters.customer_ids || []).filter((id) => !known.has(id)).map((id) => ({ key: id, label: id }));
		return [...customers.map((c) => ({ key: c.id, label: c.name || c.id })), ...extras];
	}, [customers, filters.customer_ids]);

	return (
		<FilterSection
			title={t("filterSidebar.customers")}
			defaultOpen={defaultOpen || hasActive}
			loading={isLoading}
			onOpenChange={setOpened}
			testId="customer-filter-toggle"
		>
			<SearchableCheckboxList
				inputRef={searchInputRef}
				placeholder={t("filterSidebar.searchPlaceholder", { label: t("filterSidebar.customers") })}
				items={items}
				isSelected={(id) => (filters.customer_ids || []).includes(id)}
				onToggle={(id) => {
					const current = filters.customer_ids || [];
					const next = current.includes(id) ? current.filter((c) => c !== id) : [...current, id];
					onFiltersChange({ ...filters, customer_ids: next.length > 0 ? next : undefined });
				}}
				testIdPrefix="customer-filter"
			/>
		</FilterSection>
	);
}

// ---------------------------------------------------------------------------
// RoutingEnginesFilter
// ---------------------------------------------------------------------------

function RoutingEnginesFilter({ filters, onFiltersChange, defaultOpen }: FilterComponentProps) {
	const { t } = useTranslation("logs");
	const hasActive = (filters.routing_engine_used || []).length > 0;
	const [opened, setOpened] = useState(defaultOpen || hasActive);
	const searchInputRef = useAutoFocusOnOpen(opened);
	const [searchQuery, setSearchQuery] = useState("");
	const {
		data: filterData,
		isUninitialized,
		isLoading,
		isFetching,
	} = useGetAvailableFilterDataQuery({ dimensions: ["routing_engines"], q: searchQuery || undefined }, { skip: !opened && !hasActive });
	const availableRoutingEngines = filterData?.routing_engines || [];

	if (!isUninitialized && !isLoading && availableRoutingEngines.length === 0 && !hasActive && !opened) return null;

	return (
		<FilterSection
			title={t("filterSidebar.routingEngines")}
			defaultOpen={defaultOpen || hasActive}
			loading={isLoading}
			onOpenChange={setOpened}
			testId="routing-engines-filter-toggle"
		>
			<SearchableCheckboxList
				inputRef={searchInputRef}
				placeholder={t("filterSidebar.searchPlaceholder", { label: t("filterSidebar.routingEngine") })}
				items={availableRoutingEngines.map((engine) => ({
					key: engine,
					label: RoutingEngineUsedLabels[engine as keyof typeof RoutingEngineUsedLabels] ?? engine,
				}))}
				isSelected={(engine) => (filters.routing_engine_used || []).includes(engine)}
				onToggle={(engine) => {
					const current = filters.routing_engine_used || [];
					const next = current.includes(engine) ? current.filter((e) => e !== engine) : [...current, engine];
					onFiltersChange({ ...filters, routing_engine_used: next });
				}}
				testIdPrefix="routing-engines-filter"
				onSearch={setSearchQuery}
				fetching={isFetching}
			/>
		</FilterSection>
	);
}

// ---------------------------------------------------------------------------
// RoutingRulesFilter
// ---------------------------------------------------------------------------

function RoutingRulesFilter({ filters, onFiltersChange, defaultOpen }: FilterComponentProps) {
	const { t } = useTranslation("logs");
	const hasActive = (filters.routing_rule_ids || []).length > 0;
	const [opened, setOpened] = useState(defaultOpen || hasActive);
	const searchInputRef = useAutoFocusOnOpen(opened);
	const [searchQuery, setSearchQuery] = useState("");
	const {
		data: filterData,
		isUninitialized,
		isLoading,
		isFetching,
	} = useGetAvailableFilterDataQuery({ dimensions: ["routing_rules"], q: searchQuery || undefined }, { skip: !opened && !hasActive });
	const availableRoutingRules = filterData?.routing_rules || [];
	const nameToIds = useMemo(() => groupByName(availableRoutingRules), [availableRoutingRules]);

	if (!isUninitialized && !isLoading && availableRoutingRules.length === 0 && !hasActive && !opened) return null;

	const toggle = (name: string) => {
		const resolvedIds = nameToIds.get(name) || [name];
		const current = filters.routing_rule_ids || [];
		const allSelected = resolvedIds.every((id) => current.includes(id));
		const next = allSelected
			? current.filter((v) => !resolvedIds.includes(v))
			: [...current, ...resolvedIds.filter((id) => !current.includes(id))];
		onFiltersChange({ ...filters, routing_rule_ids: next });
	};

	const isSelected = (name: string) => {
		const resolvedIds = nameToIds.get(name) || [name];
		const current = filters.routing_rule_ids || [];
		return resolvedIds.every((id) => current.includes(id));
	};

	return (
		<FilterSection
			title={t("filterSidebar.routingRules")}
			defaultOpen={defaultOpen || hasActive}
			loading={isLoading}
			onOpenChange={setOpened}
			testId="routing-rules-filter-toggle"
		>
			<SearchableCheckboxList
				inputRef={searchInputRef}
				placeholder={t("filterSidebar.searchPlaceholder", { label: t("filterSidebar.routingRule") })}
				items={dedup(availableRoutingRules).map((name) => ({ key: name, label: name }))}
				isSelected={isSelected}
				onToggle={toggle}
				onSearch={setSearchQuery}
				fetching={isFetching}
				testIdPrefix="routing-rules-filter"
			/>
		</FilterSection>
	);
}

// ---------------------------------------------------------------------------
// SessionFilter
// ---------------------------------------------------------------------------

function SessionFilter({ filters, onFiltersChange, defaultOpen }: FilterComponentProps) {
	const { t } = useTranslation("logs");
	const hasActive = !!filters.parent_request_id;
	return (
		<FilterSection title={t("filterSidebar.session")} defaultOpen={defaultOpen || hasActive} testId="session-filter-toggle">
			<div className="relative">
				<Search className="text-muted-foreground pointer-events-none absolute top-1/2 left-2.5 size-3.5 -translate-y-1/2" />
				<Input
					value={filters.parent_request_id || ""}
					onChange={(e) => onFiltersChange({ ...filters, parent_request_id: e.target.value })}
					placeholder={t("filterSidebar.parentRequestIdPlaceholder")}
					className="h-8 border-0 pl-8 text-sm"
					data-testid="session-filter-input"
					autoFocus
				/>
			</div>
		</FilterSection>
	);
}

// ---------------------------------------------------------------------------
// LocalCachingFilter – filter by semantic-cache hit type (direct / semantic)
// ---------------------------------------------------------------------------

function LocalCachingFilter({ filters, onFiltersChange, defaultOpen }: FilterComponentProps) {
	const { t } = useTranslation("logs");
	const localCachingOptions: { key: string; label: string }[] = useMemo(
		() => [
			{ key: "direct", label: t("filterSidebar.directCache") },
			{ key: "semantic", label: t("filterSidebar.semanticCache") },
		],
		[t],
	);
	const hasActive = (filters.cache_hit_types || []).length > 0;
	return (
		<FilterSection title={t("filterSidebar.localCaching")} defaultOpen={defaultOpen || hasActive} testId="local-caching-filter-toggle">
			{localCachingOptions.map((option) => (
				<CheckboxFilterItem
					key={option.key}
					label={option.label}
					checked={(filters.cache_hit_types || []).includes(option.key)}
					onCheckedChange={() => {
						const current = filters.cache_hit_types || [];
						const next = current.includes(option.key) ? current.filter((t) => t !== option.key) : [...current, option.key];
						onFiltersChange({ ...filters, cache_hit_types: next });
					}}
					testId={`local-caching-filter-checkbox-${option.key}`}
				/>
			))}
		</FilterSection>
	);
}

// ---------------------------------------------------------------------------
// MetadataFilters – fetches metadata keys internally
// ---------------------------------------------------------------------------

function MetadataFilters({ filters, onFiltersChange, defaultOpen }: FilterComponentProps) {
	const { t } = useTranslation("logs");
	const hasActive = !!filters.metadata_filters && Object.keys(filters.metadata_filters).length > 0;
	const [opened, setOpened] = useState(defaultOpen || hasActive);
	const [searchQuery, setSearchQuery] = useState("");
	const [debouncedQuery, setDebouncedQuery] = useState("");

	useEffect(() => {
		const timer = setTimeout(() => setDebouncedQuery(searchQuery.trim()), 300);
		return () => clearTimeout(timer);
	}, [searchQuery]);

	const {
		data: filterData,
		isUninitialized,
		isLoading,
		isFetching,
	} = useGetAvailableFilterDataQuery({ dimensions: ["metadata_keys"], q: debouncedQuery || undefined }, { skip: !opened && !hasActive });
	const availableMetadataKeys = filterData?.metadata_keys || {};
	const [customInputs, setCustomInputs] = useState<Record<string, string>>({});

	const handleChange = useCallback(
		(metadataKey: string, value: string | undefined) => {
			const current = { ...(filters.metadata_filters || {}) };
			if (value === undefined) {
				delete current[metadataKey];
			} else {
				current[metadataKey] = value;
			}
			onFiltersChange({
				...filters,
				metadata_filters: Object.keys(current).length > 0 ? current : undefined,
			});
		},
		[filters, onFiltersChange],
	);

	const entries = Object.entries(availableMetadataKeys);
	const isEmpty = !isUninitialized && !isLoading && entries.length === 0 && !hasActive && !searchQuery;

	return (
		<FilterSection
			title={t("filterSidebar.metadata")}
			defaultOpen={defaultOpen || hasActive}
			loading={isLoading}
			onOpenChange={setOpened}
			testId="metadata-filter-toggle"
		>
			{isEmpty ? (
				<div className="text-muted-foreground px-3 py-2 text-xs">{t("filterSidebar.noMetadataKeys")}</div>
			) : (
				<>
					<div className="relative border-b">
						{isFetching ? (
							<LoaderCircle className="text-muted-foreground pointer-events-none absolute top-1/2 left-2.5 size-3.5 -translate-y-1/2 animate-spin" />
						) : (
							<Search className="text-muted-foreground pointer-events-none absolute top-1/2 left-2.5 size-3.5 -translate-y-1/2" />
						)}
						<Input
							value={searchQuery}
							onChange={(e) => setSearchQuery(e.target.value)}
							placeholder={t("filterSidebar.searchMetadata")}
							className="h-8 border-0 pl-8 text-xs"
							data-testid="metadata-search-input"
						/>
					</div>
					{entries.length === 0 && !isFetching && (
						<div className="text-muted-foreground flex h-9 items-center px-3 text-xs">{t("filterSidebar.noResults")}</div>
					)}
					{entries.map(([metadataKey, values]) => (
						<div key={metadataKey} data-testid={`metadata-${metadataKey}-filter-group`}>
							<div className="text-muted-foreground px-3 pt-2 pb-1 text-xs font-medium">{metadataKey}</div>
							{values.map((value: string) => (
								<CheckboxFilterItem
									key={value}
									label={value}
									checked={filters.metadata_filters?.[metadataKey] === value}
									onCheckedChange={() => {
										const currentValue = filters.metadata_filters?.[metadataKey];
										handleChange(metadataKey, currentValue === value ? undefined : value);
									}}
									testId={`metadata-${metadataKey}-filter-checkbox-${value}`}
								/>
							))}
							<div className="px-3 py-2.5">
								<Input
									className="placeholder:text-muted-foreground h-7 w-full rounded border bg-transparent px-2 text-sm"
									placeholder={t("filterSidebar.customValue")}
									value={
										customInputs[metadataKey] ??
										(filters.metadata_filters?.[metadataKey] && !values.includes(filters.metadata_filters[metadataKey])
											? filters.metadata_filters[metadataKey]
											: "")
									}
									onChange={(e) => {
										const newVal = e.target.value;
										setCustomInputs((prev) => ({ ...prev, [metadataKey]: newVal }));
										if (newVal === "" && filters.metadata_filters?.[metadataKey]) {
											handleChange(metadataKey, undefined);
										}
									}}
									onKeyDown={(e) => {
										if (e.key === "Enter" && customInputs[metadataKey]?.trim()) {
											handleChange(metadataKey, customInputs[metadataKey].trim());
										}
									}}
									data-testid={`metadata-${metadataKey}-filter-custom-input`}
								/>
							</div>
						</div>
					))}
				</>
			)}
		</FilterSection>
	);
}