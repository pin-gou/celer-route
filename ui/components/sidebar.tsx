import {
	ArrowUpRight,
	ChevronsDownUp,
	ChevronsUpDown,
	CircleHelp,
	Globe,
	Lock,
	LogOut,
	PanelLeftClose,
	PanelLeftOpen,
	Search,
	Star,
	UserRound,
} from "lucide-react";

import {
	DropdownMenu,
	DropdownMenuContent,
	DropdownMenuItem,
	DropdownMenuLabel,
	DropdownMenuSeparator,
	DropdownMenuTrigger,
} from "@/components/ui/dropdownMenu";
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover";
import {
	Sidebar,
	SidebarContent,
	SidebarGroup,
	SidebarGroupContent,
	SidebarHeader,
	SidebarMenu,
	SidebarMenuButton,
	SidebarMenuItem,
	SidebarMenuSub,
	SidebarMenuSubButton,
	SidebarMenuSubItem,
	useSidebar,
} from "@/components/ui/sidebar";
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip";
import { HIDDEN_UNTIL_NAV_COOKIE, REMIND_LATER_COOKIE, useOnboardingChecklist } from "@/hooks/useOnboardingChecklist";
import { useNavItems } from "@/hooks/useNavItems";
import { useNavLocalPrefs } from "@/hooks/useNavLocalPrefs";
import { useWebSocket } from "@/hooks/useWebSocket";
import { useBranding } from "@/lib/hooks/useBranding";
import { detectCommandPaletteShortcut, openCommandPalette } from "@/lib/navigation/commandPalette";
import { MAX_PINNED_NAV_ITEMS } from "@/lib/navigation/localNavPrefs";
import { PERSONAL_NAV_SECTION_DEF } from "@/lib/navigation/registry";
import {
	buildNavSearchEntries,
	groupNavSearchEntries,
	normalizeSearchText,
	searchNavEntries,
	type NavSearchEntry,
} from "@/lib/navigation/search";
import {
	activeParentIds,
	expansionStatesEqual,
	forceExpandParentsState,
	loadSidebarExpansion,
	reconcileAutoExpansion,
	searchMatchingParentIds,
	SIDEBAR_EXPANDED_STORAGE_KEY,
	serializeExpansionState,
	setParentsExpandedState,
	toggleExpandedState,
	type SidebarExpansionState,
} from "@/lib/navigation/sidebarExpansion";
import {
	getSidebarItemHref,
	groupKeyOf,
	hasActiveNavDescendant,
	isNavRouteActive,
	resolveActiveNavItemIds,
	type SettingsGroupKey,
	type SidebarItem,
	type SidebarSection,
} from "@/lib/navigation/types";
import { useGetCoreConfigQuery, useGetLatestReleaseQuery, useGetVersionQuery, useLogoutMutation } from "@/lib/store";
import { GithubLogoIcon } from "@phosphor-icons/react";
import { Link, useLocation, useNavigate } from "@tanstack/react-router";
import { ChevronRight } from "lucide-react";
import { useTheme } from "next-themes";
import { Fragment, useCallback, useEffect, useMemo, useRef, useState } from "react";
import { useCookies } from "react-cookie";
import { useTranslation } from "react-i18next";
import { LanguageSwitcher } from "./LanguageSwitcher/LanguageSwitcher";
import { NotificationBell } from "./notifications/notificationBell";
import { ThemeToggle } from "./themeToggle";
import { Badge } from "./ui/badge";
import { PromoCardStack } from "./ui/promoCardStack";

// Closing the "setup checklist incomplete" promo card only snoozes that card
// for a day — separate from the widget's own hidden/snoozed cookies, so it
// doesn't affect whether the floating widget itself reappears on next nav.
const ONBOARDING_CARD_DISMISSED_COOKIE = "bifrost_onboarding_card_dismissed";

const TOUCH_ROW = "min-h-10";
const DESKTOP_ROW = "h-7.5";

const slug = (s: string) => s.toLowerCase().replace(/\s+/g, "-");

const TimeFilterPages = new Set(["/workspace/dashboard", "/workspace/logs", "/workspace/mcp-logs"]);

const preserveTimeFilters = (baseHref: string, subItemUrl: string, pathname: string, search: string): string => {
	if (TimeFilterPages.has(subItemUrl) && TimeFilterPages.has(pathname)) {
		const currentParams = new URLSearchParams(search);
		const startTime = currentParams.get("start_time");
		const endTime = currentParams.get("end_time");
		const period = currentParams.get("period");
		if ((startTime && endTime) || period) {
			const params = new URLSearchParams();
			if (startTime) params.set("start_time", startTime);
			if (endTime) params.set("end_time", endTime);
			if (period) params.set("period", period);
			const sep = baseHref.includes("?") ? "&" : "?";
			return `${baseHref}${sep}${params.toString()}`;
		}
	}
	return baseHref;
};

const iconButtonClass = (isMobile: boolean, extra = "") =>
	`text-muted-foreground hover:text-primary flex items-center justify-center rounded-sm transition-colors focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none ${
		isMobile ? "h-10 w-10" : "h-8 w-8"
	} ${extra}`;

const groupHeadingFor = (
	siblings: SidebarItem[],
	index: number,
	groupHeading: (key: SettingsGroupKey) => string,
): { key: SettingsGroupKey; label: string } | null => {
	const sub = siblings[index];
	const key = groupKeyOf(sub.group);
	if (!key) return null;
	const prev = index > 0 ? siblings[index - 1] : undefined;
	if (key === groupKeyOf(prev?.group)) return null;
	return { key, label: groupHeading(key) };
};

function SidebarPinButton({
	itemId,
	isPinned,
	onTogglePin,
	isMobile,
	testId,
	inline = false,
	visibilityClass = "group-hover/menu-item:opacity-100 group-focus-within/menu-item:opacity-100",
}: {
	itemId: string;
	isPinned: boolean;
	onTogglePin: (id: string) => void;
	isMobile: boolean;
	testId?: string;
	inline?: boolean;
	visibilityClass?: string;
}) {
	const { t } = useTranslation("common");
	const label = isPinned ? t("sidebar.unpin") : t("sidebar.pin");
	const show = isPinned || isMobile ? "" : `opacity-0 ${visibilityClass} focus-visible:opacity-100`;
	return (
		<button
			type="button"
			data-testid={testId ?? `sidebar-pin-${itemId}`}
			data-pin-id={itemId}
			aria-label={label}
			title={label}
			aria-pressed={isPinned}
			onClick={(event) => {
				event.preventDefault();
				event.stopPropagation();
				onTogglePin(itemId);
			}}
			className={`text-muted-foreground hover:text-foreground focus-visible:ring-ring z-10 flex shrink-0 items-center justify-center rounded-sm transition-opacity focus-visible:ring-2 focus-visible:outline-none ${
				inline ? "relative" : "absolute top-1/2 right-1 -translate-y-1/2"
			} ${isMobile ? "h-8 w-8" : inline ? "h-5 w-5" : "h-6 w-6"} ${show}`}
		>
			<Star className={`h-3.5 w-3.5 ${isPinned ? "fill-current text-amber-500" : ""}`} />
		</button>
	);
}

interface SidebarSearchResultRowProps {
	entry: NavSearchEntry;
	active: boolean;
	focused: boolean;
	isPinned: boolean;
	isMobile: boolean;
	onTogglePin: (id: string) => void;
	onNavigate?: () => void;
}

function SidebarSearchResultRow({ entry, active, focused, isPinned, isMobile, onTogglePin, onNavigate }: SidebarSearchResultRowProps) {
	const { t } = useTranslation("common");
	const Icon = entry.item.icon;
	const locked = entry.locked;
	const rowHeight = isMobile ? "min-h-10" : "h-7.5";
	const rowClass = `focus-visible:ring-ring relative flex ${rowHeight} w-full items-center gap-2 rounded-sm border px-2 text-sm transition-colors focus-visible:ring-2 focus-visible:outline-none ${
		locked
			? "text-muted-foreground hover:bg-destructive/5 cursor-not-allowed border-transparent opacity-60"
			: focused
				? "bg-sidebar-accent text-accent-foreground border-primary/20"
				: active
					? "bg-sidebar-accent text-primary border-primary/20"
					: "hover:bg-sidebar-accent hover:text-accent-foreground border-transparent text-slate-600 dark:text-zinc-300"
	}`;

	if (locked) {
		return (
			<li className="group/nav-row relative list-none">
				<div
					data-testid={`sidebar-search-item-${entry.itemId}`}
					data-nav-id={entry.itemId}
					data-nav-locked="true"
					aria-disabled="true"
					title={t("sidebar.permissionRequired")}
					className={rowClass}
				>
					{Icon ? <Icon className="text-muted-foreground h-4 w-4 shrink-0" /> : null}
					<span className="min-w-0 flex-1 truncate">{entry.item.title}</span>
					<span className="text-muted-foreground flex shrink-0 items-center gap-1 text-[11px]" title={t("sidebar.permissionRequired")}>
						<Lock className="h-3.5 w-3.5" />
						{t("sidebar.noAccess")}
					</span>
				</div>
			</li>
		);
	}

	return (
		<li className="group/nav-row relative list-none">
			<Link
				to={entry.href}
				preload="intent"
				data-testid={`sidebar-search-item-${entry.itemId}`}
				data-nav-id={entry.itemId}
				data-nav-url={entry.href}
				data-nav-subitem="true"
				data-nav-active={active ? "true" : undefined}
				aria-current={active ? "page" : undefined}
				title={entry.item.title}
				onClick={onNavigate}
				className={`${rowClass} pr-8`}
			>
				{Icon ? <Icon className={`h-4 w-4 shrink-0 ${active ? "text-primary" : "text-muted-foreground"}`} /> : null}
				<span className={`min-w-0 flex-1 truncate ${active ? "font-medium" : ""}`}>{entry.item.title}</span>
			</Link>
			<SidebarPinButton
				itemId={entry.itemId}
				isPinned={isPinned}
				onTogglePin={onTogglePin}
				isMobile={isMobile}
				visibilityClass="group-hover/nav-row:opacity-100 group-focus-within/nav-row:opacity-100"
			/>
		</li>
	);
}

interface SidebarItemViewProps {
	item: SidebarItem;
	section: SidebarSection;
	activeIds: Set<string>;
	isExternal?: boolean;
	isWebSocketConnected: boolean;
	isExpanded?: boolean;
	onToggle?: () => void;
	pathname: string;
	search: string;
	isSidebarCollapsed: boolean;
	isMobile: boolean;
	expandSidebar: () => void;
	highlightedUrl?: string;
	onToggleParent: (id: string) => void;
	onNavigate?: () => void;
	pinnedIds?: Set<string>;
	pinnableIds?: Set<string>;
	onTogglePin?: (id: string) => void;
}

function CollapsedSubtreeFlyout({
	item,
	section,
	activeIds,
	pathname,
	search,
	notPermittedLabel,
	onNavigate,
}: {
	item: SidebarItem;
	section: SidebarSection;
	activeIds: Set<string>;
	pathname: string;
	search: string;
	notPermittedLabel: string;
	onNavigate?: () => void;
}) {
	const { t } = useTranslation("common");
	const [open, setOpen] = useState(false);
	const openTimer = useRef<ReturnType<typeof setTimeout> | null>(null);
	const closeTimer = useRef<ReturnType<typeof setTimeout> | null>(null);

	const clearTimers = () => {
		if (openTimer.current) {
			clearTimeout(openTimer.current);
			openTimer.current = null;
		}
		if (closeTimer.current) {
			clearTimeout(closeTimer.current);
			closeTimer.current = null;
		}
	};
	const openNow = () => {
		clearTimers();
		setOpen(true);
	};
	const scheduleOpen = () => {
		if (openTimer.current) clearTimeout(openTimer.current);
		if (closeTimer.current) {
			clearTimeout(closeTimer.current);
			closeTimer.current = null;
		}
		openTimer.current = setTimeout(() => {
			setOpen(true);
			openTimer.current = null;
		}, 120);
	};
	const scheduleClose = () => {
		if (closeTimer.current) clearTimeout(closeTimer.current);
		closeTimer.current = setTimeout(() => {
			setOpen(false);
			closeTimer.current = null;
		}, 160);
	};
	const cancelClose = () => {
		if (closeTimer.current) {
			clearTimeout(closeTimer.current);
			closeTimer.current = null;
		}
	};
	const closeNow = () => {
		clearTimers();
		setOpen(false);
	};
	useEffect(() => clearTimers, []);

	const sharesSubItemUrl = !!item.subItems?.some((sub) => sub.hasAccess !== false && getSidebarItemHref(sub) === item.url);
	const isRowActive = activeIds.has(item.id);
	const hasActiveChild = !isRowActive && hasActiveNavDescendant(item, activeIds);

	const renderFlyoutSubItem = (subItem: SidebarItem, siblings: SidebarItem[], index: number, depth: number) => {
		const baseHref = getSidebarItemHref(subItem);
		const href = preserveTimeFilters(baseHref, subItem.url, pathname, search);
		const isSubItemActive = activeIds.has(subItem.id);
		const SubItemIcon = subItem.icon;
		const subSlug = slug(subItem.title);
		const groupHeading = groupHeadingFor(siblings, index, (key) => t(`sidebar.settingsGroups.${key}`));
		const inner = (
			<div className="flex min-w-0 items-center gap-2">
				{SubItemIcon && <SubItemIcon className={`h-3.5 w-3.5 shrink-0 ${isSubItemActive ? "text-primary" : "text-muted-foreground"}`} />}
				<span className={`truncate text-sm ${isSubItemActive ? "text-primary font-medium" : "text-slate-600 dark:text-zinc-300"}`}>
					{subItem.title}
				</span>
				{subItem.tag && (
					<Badge variant="secondary" className="text-muted-foreground ml-auto text-xs">
						{subItem.tag}
					</Badge>
				)}
			</div>
		);

		return (
			<Fragment key={subItem.id}>
				{groupHeading && (
					<li
						data-testid={`sidebar-flyout-group-${groupHeading.key}`}
						className={`text-muted-foreground/70 mt-1 border-t px-2 pt-2 pb-1 text-[11px] font-medium tracking-wide uppercase ${
							depth > 0 ? "ml-2" : ""
						}`}
					>
						{groupHeading.label}
					</li>
				)}
				<li data-testid={`sidebar-flyout-subitem-${subSlug}`} className={depth > 0 ? "border-sidebar-border ml-2 border-l pl-1" : ""}>
					{subItem.hasAccess === false ? (
						<div
							data-testid={`sidebar-subitem-disabled-${subSlug}`}
							data-nav-id={subItem.id}
							title={notPermittedLabel}
							className="text-muted-foreground hover:bg-destructive/5 flex min-h-8 cursor-not-allowed items-center rounded-sm px-2 opacity-60"
						>
							{inner}
						</div>
					) : (
						<Link
							to={href}
							preload="intent"
							data-testid={`sidebar-subitem-link-${subSlug}`}
							data-nav-url={href}
							data-nav-id={subItem.id}
							data-nav-subitem="true"
							data-nav-active={isSubItemActive ? "true" : undefined}
							aria-current={isSubItemActive ? "page" : undefined}
							className={`focus-visible:ring-ring flex min-h-8 items-center rounded-sm px-2 focus-visible:ring-2 focus-visible:outline-none ${
								isSubItemActive ? "bg-sidebar-accent" : "hover:bg-sidebar-accent"
							}`}
							onClick={() => {
								closeNow();
								onNavigate?.();
							}}
						>
							{inner}
						</Link>
					)}
					{subItem.subItems?.length ? (
						<ul className="space-y-0.5">
							{subItem.subItems.map((nested, nestedIndex) => renderFlyoutSubItem(nested, subItem.subItems!, nestedIndex, depth + 1))}
						</ul>
					) : null}
				</li>
			</Fragment>
		);
	};

	return (
		<SidebarMenuItem key={item.id}>
			<Popover
				open={open}
				onOpenChange={(nextOpen) => {
					clearTimers();
					setOpen(nextOpen);
				}}
			>
				<PopoverTrigger asChild>
					<button
						type="button"
						data-testid={`sidebar-flyout-trigger-${slug(item.title)}`}
						data-nav-id={item.id}
						data-flyout-id={item.id}
						aria-label={item.title}
						title={item.title}
						aria-haspopup="dialog"
						aria-expanded={open}
						onMouseEnter={scheduleOpen}
						onMouseLeave={scheduleClose}
						onFocus={openNow}
						onKeyDown={(e) => {
							if (e.key === "ArrowRight") {
								e.preventDefault();
								openNow();
							}
						}}
						className={`group/nav-item focus-visible:ring-ring relative flex h-8 w-8 cursor-pointer items-center justify-center rounded-sm border transition-all duration-200 focus-visible:ring-2 focus-visible:outline-none ${
							isRowActive
								? "bg-sidebar-accent text-primary border-primary/20"
								: hasActiveChild
									? "text-foreground hover:bg-sidebar-accent border-transparent"
									: "hover:bg-sidebar-accent hover:text-accent-foreground border-transparent text-slate-500 dark:text-zinc-400"
						}`}
						data-nav-active={isRowActive ? "true" : undefined}
						data-has-active-child={hasActiveChild ? "true" : undefined}
					>
						<item.icon
							className={`h-4 w-4 shrink-0 ${isRowActive ? "text-primary" : hasActiveChild ? "text-foreground" : "text-muted-foreground"}`}
						/>
					</button>
				</PopoverTrigger>
				<PopoverContent
					side="right"
					align="start"
					sideOffset={8}
					className="w-64 overflow-hidden p-0"
					data-testid={`sidebar-flyout-content-${slug(item.title)}`}
					data-flyout-id={item.id}
					onMouseEnter={cancelClose}
					onMouseLeave={scheduleClose}
				>
					<div className="border-sidebar-border border-b px-3 py-2" data-nav-id={`${item.id}-flyout-header`}>
						<div
							data-testid={`sidebar-flyout-section-${section.id}`}
							className="text-muted-foreground/70 text-[10px] font-medium tracking-wide uppercase"
						>
							{section.title}
						</div>
						{sharesSubItemUrl ? (
							<div className="text-foreground mt-0.5 flex items-center gap-2 text-sm font-medium">
								<item.icon className="h-4 w-4 shrink-0" />
								<span>{item.title}</span>
							</div>
						) : (
							<Link
								to={item.url}
								preload="intent"
								data-testid={`sidebar-flyout-parent-${slug(item.title)}`}
								data-nav-url={item.url}
								data-nav-id={item.id}
								data-nav-active={isRowActive ? "true" : undefined}
								aria-current={isRowActive ? "page" : undefined}
								className="hover:bg-sidebar-accent text-foreground focus-visible:ring-ring mt-0.5 flex min-h-8 items-center gap-2 rounded-sm px-1 text-sm font-medium focus-visible:ring-2 focus-visible:outline-none"
								onClick={() => {
									closeNow();
									onNavigate?.();
								}}
							>
								<item.icon className="h-4 w-4 shrink-0" />
								<span>{item.title}</span>
							</Link>
						)}
					</div>
					<ul className="custom-scrollbar max-h-[min(70vh,28rem)] space-y-0.5 overflow-y-auto p-1">
						{item.subItems?.map((subItem, index) => renderFlyoutSubItem(subItem, item.subItems!, index, 0))}
					</ul>
				</PopoverContent>
			</Popover>
		</SidebarMenuItem>
	);
}

const SidebarItemView = ({
	item,
	section,
	activeIds,
	isExternal,
	isWebSocketConnected,
	isExpanded,
	onToggle,
	pathname,
	search,
	isSidebarCollapsed,
	isMobile,
	expandSidebar,
	highlightedUrl,
	onToggleParent,
	onNavigate,
	pinnedIds,
	pinnableIds,
	onTogglePin,
}: SidebarItemViewProps) => {
	const { t } = useTranslation("common");
	const notPermittedLabel = t("sidebar.permissionRequired");
	const groupHeading = (key: SettingsGroupKey) => t(`sidebar.settingsGroups.${key}`);
	const hasSubItems = "subItems" in item && item.subItems && item.subItems.length > 0;
	const canPin = !!pinnableIds?.has(item.id) && item.hasAccess !== false;
	const isPinnedItem = !!pinnedIds?.has(item.id);
	const isActive = activeIds.has(item.id);
	const hasActiveChild = !isActive && hasActiveNavDescendant(item, activeIds);
	// When the parent's own URL is also one of its children's URL (Alerting →
	// Alert rules, MCP Gateway → MCP Catalog), only the child is a link: the
	// parent label acts as a non-navigating group label to avoid a duplicate
	// entry pointing at the same route.
	const sharesSubItemUrl = hasSubItems && !!item.subItems?.some((sub) => sub.hasAccess !== false && getSidebarItemHref(sub) === item.url);
	// Parents are real destinations too: clicking the label navigates to the
	// parent's own URL (its landing page), while the chevron on the right is
	// the only thing that toggles the sub-tree.
	const parentHref = item.url;
	const clickTimeExpanded = useRef(isExpanded);
	clickTimeExpanded.current = isExpanded;
	const handleToggleClick = (e: React.MouseEvent) => {
		e.preventDefault();
		e.stopPropagation();
		if (!item.hasAccess) return;
		// If sidebar is collapsed, expand it first then toggle the submenu
		if (isSidebarCollapsed) {
			expandSidebar();
			// Small delay to allow sidebar to expand before toggling submenu
			setTimeout(() => {
				if (onToggle) onToggle();
			}, 100);
		} else if (onToggle) {
			onToggle();
		}
	};

	const isHighlighted = !hasSubItems && highlightedUrl === item.url;

	const rowHeightClass = isMobile ? TOUCH_ROW : DESKTOP_ROW;
	const buttonClassName = `group/nav-item relative cursor-pointer rounded-sm border px-3 transition-all duration-200 focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none ${
		canPin && !hasSubItems ? "pr-8" : ""
	} ${rowHeightClass} ${
		isHighlighted
			? "bg-sidebar-accent text-accent-foreground border-primary/20"
			: isActive
				? "bg-sidebar-accent text-primary border-primary/20"
				: hasActiveChild
					? "text-foreground hover:bg-sidebar-accent hover:text-accent-foreground border-transparent"
					: item.hasAccess
						? "hover:bg-sidebar-accent hover:text-accent-foreground border-transparent text-slate-500 dark:text-zinc-400"
						: "hover:bg-destructive/5 hover:text-muted-foreground text-muted-foreground cursor-not-allowed border-transparent"
	} `;

	// Collapsed (icon rail): branch earlier so the rail never renders the
	// expanded sub-tree or the two-part parent row.
	if (isSidebarCollapsed) {
		if (hasSubItems && item.hasAccess) {
			return (
				<CollapsedSubtreeFlyout
					item={item}
					section={section}
					activeIds={activeIds}
					pathname={pathname}
					search={search}
					notPermittedLabel={notPermittedLabel}
					onNavigate={onNavigate}
				/>
			);
		}

		const isExternalLink = isExternal;
		const collapsedContent = (
			<div className="flex w-full items-center justify-center">
				<item.icon
					className={`h-4 w-4 shrink-0 ${isActive ? "text-primary" : hasActiveChild ? "text-foreground" : "text-muted-foreground"}`}
				/>
			</div>
		);
		if (!item.hasAccess) {
			return (
				<SidebarMenuItem key={item.id}>
					<SidebarMenuButton
						tooltip={notPermittedLabel}
						aria-label={item.title}
						title={notPermittedLabel}
						data-nav-id={item.id}
						data-nav-url={item.url}
						className={`h-8 w-8 justify-center rounded-sm border border-transparent ${
							isActive ? "bg-sidebar-accent text-primary" : "text-muted-foreground cursor-not-allowed"
						}`}
						data-nav-active={isActive ? "true" : undefined}
					>
						{collapsedContent}
					</SidebarMenuButton>
				</SidebarMenuItem>
			);
		}
		if (isExternalLink) {
			return (
				<SidebarMenuItem key={item.id}>
					<SidebarMenuButton asChild tooltip={item.title} className="h-8 w-8 justify-center rounded-sm border border-transparent p-0">
						<a
							href={item.url}
							target="_blank"
							rel="noopener noreferrer"
							aria-label={item.title}
							data-nav-url={item.url}
							data-nav-id={item.id}
						>
							{collapsedContent}
						</a>
					</SidebarMenuButton>
				</SidebarMenuItem>
			);
		}
		return (
			<SidebarMenuItem key={item.id}>
				<SidebarMenuButton
					asChild
					tooltip={item.title}
					className={`h-8 w-8 justify-center rounded-sm border p-0 ${
						isActive
							? "bg-sidebar-accent text-primary border-primary/20"
							: hasActiveChild
								? "text-foreground hover:bg-sidebar-accent border-transparent"
								: "hover:bg-sidebar-accent hover:text-accent-foreground border-transparent text-slate-500 dark:text-zinc-400"
					}`}
				>
					<Link
						to={item.url}
						preload="intent"
						aria-label={item.title}
						title={item.title}
						data-nav-url={item.url}
						data-nav-id={item.id}
						data-nav-subitem="true"
						data-nav-active={isActive ? "true" : undefined}
						aria-current={isActive ? "page" : undefined}
						onClick={(e) => {
							if (isSidebarCollapsed) e.stopPropagation();
							onNavigate?.();
						}}
					>
						{collapsedContent}
					</Link>
				</SidebarMenuButton>
			</SidebarMenuItem>
		);
	}

	const parentTooltip = !item.hasAccess ? notPermittedLabel : isSidebarCollapsed ? undefined : item.title;
	// The row itself must not be a button: it wraps a <Link> and a toggle
	// <button>, and nesting either inside a <button> is invalid HTML (and turns
	// the accessible name into "模型 折叠「模型」" for every screen reader).
	const parentRowClassName = buttonClassName.replace(rowHeightClass, `${rowHeightClass} flex`);

	// Leaf rows (single destination). Parents render their own label + chevron.
	const innerContent = (
		<div className="flex w-full items-center justify-between">
			<div className="flex w-full min-w-0 items-center gap-2">
				<item.icon
					className={`h-4 w-4 shrink-0 ${isActive ? "text-primary" : hasActiveChild ? "text-foreground" : "text-muted-foreground"}`}
				/>
				<span
					className={`truncate text-sm ${isActive ? "font-medium" : "font-normal"} ${
						hasActiveChild ? "text-foreground" : ""
					} group-data-[collapsible=icon]:hidden`}
				>
					{item.title}
				</span>
				{item.tag && (
					<Badge variant="secondary" className="text-muted-foreground ml-auto text-xs group-data-[collapsible=icon]:hidden">
						{item.tag}
					</Badge>
				)}
			</div>
			{!hasSubItems && isWebSocketConnected && item.url === "/workspace/logs" && (
				<div className="h-2 w-2 animate-pulse rounded-full bg-green-800 dark:bg-green-200" />
			)}
			{isExternal && <ArrowUpRight className="text-muted-foreground h-4 w-4 group-data-[collapsible=icon]:hidden" size={16} />}
		</div>
	);

	let menuButton: React.ReactNode;
	if (hasSubItems) {
		menuButton = (
			<div
				role="presentation"
				className={parentRowClassName}
				data-testid={`sidebar-item-btn-${slug(item.title)}`}
				data-nav-id={item.id}
				data-has-active-child={hasActiveChild ? "true" : undefined}
				aria-label={item.title}
			>
				{item.hasAccess && !sharesSubItemUrl ? (
					<Link
						to={parentHref}
						preload="intent"
						title={parentTooltip}
						data-nav-url={parentHref}
						data-nav-section-link="true"
						data-nav-active={isActive ? "true" : undefined}
						aria-current={isActive ? "page" : undefined}
						className="focus-visible:ring-ring flex min-w-0 flex-1 items-center gap-2 rounded-sm group-data-[collapsible=icon]:justify-center focus-visible:ring-2 focus-visible:outline-none"
						onClick={() => {
							if (isSidebarCollapsed) expandSidebar();
							if (clickTimeExpanded.current && parentHref === pathname) onToggleParent(item.id);
							onNavigate?.();
						}}
					>
						<item.icon
							className={`h-4 w-4 shrink-0 ${isActive ? "text-primary" : hasActiveChild ? "text-foreground" : "text-muted-foreground"}`}
						/>
						<span
							className={`truncate text-sm ${isActive ? "font-medium" : "font-normal"} ${
								hasActiveChild ? "text-foreground" : ""
							} group-data-[collapsible=icon]:hidden`}
						>
							{item.title}
						</span>
					</Link>
				) : item.hasAccess ? (
					<span title={parentTooltip} className="flex min-w-0 flex-1 items-center gap-2 group-data-[collapsible=icon]:justify-center">
						<item.icon
							className={`h-4 w-4 shrink-0 ${isActive ? "text-primary" : hasActiveChild ? "text-foreground" : "text-muted-foreground"}`}
						/>
						<span
							className={`truncate text-sm ${isActive ? "font-medium" : "font-normal"} ${
								hasActiveChild ? "text-foreground" : ""
							} group-data-[collapsible=icon]:hidden`}
						>
							{item.title}
						</span>
					</span>
				) : (
					<span className="flex min-w-0 flex-1 items-center gap-2 group-data-[collapsible=icon]:justify-center">
						<item.icon className="text-muted-foreground h-4 w-4 shrink-0" />
						<span className="truncate text-sm group-data-[collapsible=icon]:hidden">{item.title}</span>
					</span>
				)}
				{item.tag && (
					<Badge variant="secondary" className="text-muted-foreground ml-auto text-xs group-data-[collapsible=icon]:hidden">
						{item.tag}
					</Badge>
				)}
				{canPin && onTogglePin && (
					<SidebarPinButton itemId={item.id} isPinned={isPinnedItem} onTogglePin={onTogglePin} isMobile={isMobile} inline />
				)}
				{item.hasAccess && (
					<button
						type="button"
						onClick={handleToggleClick}
						aria-expanded={!!isExpanded}
						aria-label={isExpanded ? t("sidebar.collapseSection", { name: item.title }) : t("sidebar.expandSection", { name: item.title })}
						data-testid={`sidebar-item-toggle-${slug(item.title)}`}
						// Stable, locale-independent handle: the section's own url.
						// Test ids below are slugged from the *translated* title, so
						// they change with the language — this one does not.
						data-nav-url={parentHref}
						data-nav-id={item.id}
						className={`text-muted-foreground hover:text-foreground hover:bg-sidebar-border/60 focus-visible:ring-ring -mr-1 flex shrink-0 items-center justify-center rounded-sm transition-colors group-data-[collapsible=icon]:hidden focus-visible:ring-2 focus-visible:outline-none ${
							isMobile ? "h-9 w-9" : "h-5 w-5"
						}`}
					>
						<ChevronRight className={`h-4 w-4 transition-transform duration-200 ${isExpanded ? "rotate-90" : ""}`} />
					</button>
				)}
			</div>
		);
	} else if (!item.hasAccess) {
		menuButton = (
			<SidebarMenuButton
				tooltip={notPermittedLabel}
				data-nav-url={item.url}
				data-nav-id={item.id}
				aria-label={item.title}
				className={buttonClassName}
				data-nav-active={isActive ? "true" : undefined}
			>
				{innerContent}
			</SidebarMenuButton>
		);
	} else if (isExternal) {
		menuButton = (
			<SidebarMenuButton asChild tooltip={item.title} className={buttonClassName}>
				<a
					href={item.url}
					target="_blank"
					rel="noopener noreferrer"
					data-nav-url={item.url}
					data-nav-id={item.id}
					aria-label={item.title}
					onClick={onNavigate}
				>
					{innerContent}
				</a>
			</SidebarMenuButton>
		);
	} else {
		menuButton = (
			<SidebarMenuButton asChild tooltip={item.title} className={buttonClassName}>
				<Link
					to={item.url}
					preload="intent"
					data-nav-url={item.url}
					data-nav-id={item.id}
					data-nav-subitem="true"
					data-nav-active={isActive ? "true" : undefined}
					aria-current={isActive ? "page" : undefined}
					title={isMobile ? undefined : item.title}
					onClick={onNavigate}
				>
					{innerContent}
				</Link>
			</SidebarMenuButton>
		);
	}

	return (
		<SidebarMenuItem key={item.id}>
			{menuButton}
			{!hasSubItems && canPin && !isSidebarCollapsed && onTogglePin && (
				<SidebarPinButton
					itemId={item.id}
					isPinned={isPinnedItem}
					onTogglePin={onTogglePin}
					isMobile={isMobile}
					visibilityClass="group-hover/menu-item:opacity-100 group-focus-within/menu-item:opacity-100"
				/>
			)}
			{hasSubItems && isExpanded && !isSidebarCollapsed && (
				<SidebarMenuSub className="border-sidebar-border mt-1 ml-4 space-y-0.5 border-l pl-2">
					{item.subItems?.map((subItem: SidebarItem, index: number) => {
						const baseHref = getSidebarItemHref(subItem);
						const subItemHref = preserveTimeFilters(baseHref, subItem.url, pathname, search);
						const isSubItemActive = activeIds.has(subItem.id);
						const isSubItemHighlighted = highlightedUrl ? subItemHref.startsWith(highlightedUrl) : false;
						const SubItemIcon = subItem.icon;
						const subCanPin = subItem.hasAccess !== false && !!pinnableIds?.has(subItem.id) && !!onTogglePin;
						const subItemClassName = `cursor-pointer rounded-sm px-2 transition-all duration-200 focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none ${
							subCanPin ? "pr-7" : ""
						} ${isMobile ? "min-h-10" : "h-7"} ${
							isSubItemHighlighted
								? "bg-sidebar-accent text-accent-foreground"
								: isSubItemActive
									? "bg-sidebar-accent text-primary font-medium"
									: subItem.hasAccess === false
										? "hover:bg-destructive/5 hover:text-muted-foreground text-muted-foreground cursor-not-allowed border-transparent opacity-60"
										: "hover:bg-sidebar-accent hover:text-accent-foreground text-slate-500 dark:text-zinc-400"
						}`;
						const subInner = (
							<div className="flex w-full min-w-0 items-center gap-2">
								{SubItemIcon && (
									<SubItemIcon className={`h-3.5 w-3.5 shrink-0 ${isSubItemActive ? "text-primary" : "text-muted-foreground"}`} />
								)}
								<span className={`truncate text-sm ${isSubItemActive ? "font-medium" : "font-normal"}`}>{subItem.title}</span>
								{subItem.tag && (
									<Badge variant="secondary" className="text-muted-foreground ml-auto text-xs">
										{subItem.tag}
									</Badge>
								)}
							</div>
						);
						const subGroupHeading = groupHeadingFor(item.subItems!, index, groupHeading);
						return (
							<Fragment key={subItem.id}>
								{subGroupHeading && (
									<li
										data-testid={`sidebar-subitem-group-${subGroupHeading.key}`}
										className="text-muted-foreground/70 list-none pt-2 pb-1 pl-2 text-[11px] font-medium tracking-wide uppercase"
									>
										{subGroupHeading.label}
									</li>
								)}
								<SidebarMenuSubItem>
									{subItem.hasAccess === false ? (
										<SidebarMenuSubButton
											data-nav-url={subItemHref}
											data-nav-id={subItem.id}
											data-nav-subitem="true"
											data-testid={`sidebar-subitem-disabled-${slug(subItem.title)}`}
											title={notPermittedLabel}
											className={subItemClassName}
										>
											{subInner}
										</SidebarMenuSubButton>
									) : (
										<SidebarMenuSubButton asChild className={subItemClassName}>
											<Link
												to={subItemHref}
												preload="intent"
												data-nav-url={subItemHref}
												data-nav-id={subItem.id}
												data-nav-subitem="true"
												data-testid={`sidebar-subitem-link-${slug(subItem.title)}`}
												data-nav-active={isSubItemActive ? "true" : undefined}
												aria-current={isSubItemActive ? "page" : undefined}
												onClick={onNavigate}
											>
												{subInner}
											</Link>
										</SidebarMenuSubButton>
									)}
									{subCanPin && onTogglePin && (
										<SidebarPinButton
											itemId={subItem.id}
											isPinned={!!pinnedIds?.has(subItem.id)}
											onTogglePin={onTogglePin}
											isMobile={isMobile}
											visibilityClass="group-hover/menu-sub-item:opacity-100 group-focus-within/menu-sub-item:opacity-100"
										/>
									)}
								</SidebarMenuSubItem>
							</Fragment>
						);
					})}
				</SidebarMenuSub>
			)}
		</SidebarMenuItem>
	);
};

// Helper function to compare semantic versions
const compareVersions = (v1: string, v2: string): number => {
	// Remove 'v' prefix if present
	const cleanV1 = v1.startsWith("v") ? v1.slice(1) : v1;
	const cleanV2 = v2.startsWith("v") ? v2.slice(1) : v2;

	// Split into main version and prerelease
	const [mainV1, prereleaseV1] = cleanV1.split("-");
	const [mainV2, prereleaseV2] = cleanV2.split("-");

	// Compare main version numbers (major.minor.patch)
	const partsV1 = mainV1.split(".").map(Number);
	const partsV2 = mainV2.split(".").map(Number);

	for (let i = 0; i < Math.max(partsV1.length, partsV2.length); i++) {
		const num1 = partsV1[i] || 0;
		const num2 = partsV2[i] || 0;

		if (num1 > num2) return 1;
		if (num1 < num2) return -1;
	}

	// If main versions are equal, check prerelease
	// Version without prerelease is higher than version with prerelease
	if (!prereleaseV1 && prereleaseV2) return 1;
	if (prereleaseV1 && !prereleaseV2) return -1;

	// Both have prereleases, compare them
	if (prereleaseV1 && prereleaseV2) {
		// Extract prerelease number (e.g., "prerelease1" -> 1)
		const prereleaseNum1 = parseInt(prereleaseV1.replace(/\D/g, "")) || 0;
		const prereleaseNum2 = parseInt(prereleaseV2.replace(/\D/g, "")) || 0;

		if (prereleaseNum1 > prereleaseNum2) return 1;
		if (prereleaseNum1 < prereleaseNum2) return -1;
	}
	return 0;
};

const externalLinks = [
	{
		titleKey: "sidebar.documentation",
		url: "https://pin-gou.github.io/celer-route/",
		icon: Globe,
		testId: "sidebar-help-documentation",
	},
	{
		titleKey: "sidebar.githubRepo",
		url: "https://github.com/pin-gou/celer-route",
		icon: GithubLogoIcon,
		testId: "sidebar-help-github",
	},
];

function HelpAboutMenu({ isCollapsed, isMobile, version }: { isCollapsed: boolean; isMobile: boolean; version?: string }) {
	const { t } = useTranslation("common");
	const label = t("sidebar.helpAbout");
	return (
		<DropdownMenu>
			<DropdownMenuTrigger asChild>
				<button
					type="button"
					data-testid="sidebar-help-menu-trigger"
					aria-label={label}
					title={label}
					className={iconButtonClass(isMobile)}
				>
					<CircleHelp className="h-4 w-4" />
				</button>
			</DropdownMenuTrigger>
			<DropdownMenuContent
				side={isCollapsed ? "right" : "top"}
				align={isCollapsed ? "start" : "end"}
				className="w-56"
				data-testid="sidebar-help-menu"
			>
				<DropdownMenuLabel>{label}</DropdownMenuLabel>
				{externalLinks.map((item) => {
					const Icon = item.icon;
					return (
						<DropdownMenuItem key={item.testId} asChild>
							<a href={item.url} target="_blank" rel="noopener noreferrer" data-testid={item.testId} className="flex items-center gap-2">
								<Icon className="h-4 w-4" />
								<span className="flex-1">{t(item.titleKey)}</span>
								<ArrowUpRight className="text-muted-foreground h-3.5 w-3.5" />
							</a>
						</DropdownMenuItem>
					);
				})}
				<DropdownMenuSeparator />
				<div className="text-muted-foreground px-2 py-1.5 text-xs" data-testid="sidebar-about-version">
					<div className="text-foreground font-medium">{t("app.name")}</div>
					<div className="font-mono">
						{t("sidebar.aboutVersion")} {version ?? ""}
						{process.env.BUILD_TIME && (
							<span className="ml-1">
								·{" "}
								{new Date(process.env.BUILD_TIME)
									.toLocaleTimeString("en-US", { hour: "2-digit", minute: "2-digit", hour12: false })
									.replace(":", "")}
							</span>
						)}
					</div>
				</div>
			</DropdownMenuContent>
		</DropdownMenu>
	);
}

function AccountMenu({
	personalItems,
	isCollapsed,
	isMobile,
	pathname,
	onNavigate,
}: {
	personalItems: SidebarItem[];
	isCollapsed: boolean;
	isMobile: boolean;
	pathname: string;
	onNavigate?: () => void;
}) {
	const { t } = useTranslation("common");
	const label = t("sidebar.accountMenu");
	return (
		<DropdownMenu>
			<DropdownMenuTrigger asChild>
				<button
					type="button"
					data-testid="sidebar-account-menu-trigger"
					aria-label={label}
					title={label}
					className={iconButtonClass(isMobile)}
				>
					<UserRound className="h-4 w-4" />
				</button>
			</DropdownMenuTrigger>
			<DropdownMenuContent
				side={isCollapsed ? "right" : "top"}
				align={isCollapsed ? "start" : "end"}
				className="w-52"
				data-testid="sidebar-account-menu"
			>
				<DropdownMenuLabel>{label}</DropdownMenuLabel>
				{personalItems.map((item) => {
					const Icon = item.icon;
					const active = isNavRouteActive(item.url, pathname);
					const testId = item.id === "account-security" ? "sidebar-account-security-link" : `sidebar-personal-link-${item.id}`;
					if (item.hasAccess === false) {
						return (
							<DropdownMenuItem key={item.id} disabled data-testid={testId}>
								<Icon className="h-4 w-4" />
								<span>{item.title}</span>
							</DropdownMenuItem>
						);
					}
					return (
						<DropdownMenuItem key={item.id} asChild>
							<Link
								to={item.url}
								preload="intent"
								data-testid={testId}
								data-nav-id={item.id}
								data-nav-url={item.url}
								data-nav-active={active ? "true" : undefined}
								aria-current={active ? "page" : undefined}
								className="flex items-center gap-2"
								onClick={onNavigate}
							>
								<Icon className="h-4 w-4" />
								<span>{item.title}</span>
							</Link>
						</DropdownMenuItem>
					);
				})}
			</DropdownMenuContent>
		</DropdownMenu>
	);
}

export default function AppSidebar() {
	const { t, i18n } = useTranslation("common");
	const pathname = useLocation({ select: (l) => l.pathname });
	const search = useLocation({ select: (l) => l.searchStr ?? "" });
	const tsNavigate = useNavigate();
	// Wrapper that accepts arbitrary string URLs (TanStack Router's `to` is
	// strictly typed, but our sidebar items come from a runtime config).
	const navigate = useCallback((url: string) => tsNavigate({ to: url as string }), [tsNavigate]);
	const { state: sidebarState, toggleSidebar, setOpen: setSidebarOpen, setOpenMobile, isMobile, openMobile } = useSidebar();
	// The mobile Sheet is always a full, expanded navigation panel — a desktop
	// icon-rail preference (`sidebar_state=false` cookie) must not leak into it.
	const isCollapsed = sidebarState === "collapsed" && !isMobile;
	const [mounted, setMounted] = useState(false);
	const [expansion, setExpansion] = useState<SidebarExpansionState>(() => ({
		expanded: new Set(),
		manualExpanded: new Set(),
		manualCollapsed: new Set(),
		autoExpanded: new Set(),
	}));
	const [expansionRestored, setExpansionRestored] = useState(false);
	const [areCardsEmpty, setAreCardsEmpty] = useState(false);
	const [searchQuery, setSearchQuery] = useState("");
	const [focusedIndex, setFocusedIndex] = useState(-1);
	const searchInputRef = useRef<HTMLInputElement>(null);
	const [cookies, setCookie, removeCookie] = useCookies([HIDDEN_UNTIL_NAV_COOKIE, REMIND_LATER_COOKIE, ONBOARDING_CARD_DISMISSED_COOKIE]);
	const isOnboardingCardDismissed = !!cookies[ONBOARDING_CARD_DISMISSED_COOKIE];
	const { data: latestRelease } = useGetLatestReleaseQuery(undefined, {
		skip: !mounted, // Only fetch after component is mounted
	});
	const { data: coreConfig } = useGetCoreConfigQuery({});
	const isDbConnected = coreConfig?.is_db_connected ?? false;
	const envLabel = coreConfig?.env_label ?? null;

	// Same completion logic the floating OnboardingWidget uses — shared so the
	// two surfaces can't disagree on what counts as "done".
	const {
		steps: onboardingSteps,
		skippedIds: onboardingSkippedIds,
		checklistReady: onboardingChecklistReady,
		isDismissedForAll: isOnboardingDismissedForAll,
	} = useOnboardingChecklist({ skip: !isDbConnected });
	const onboardingDoneCount = onboardingSteps.filter((step) => step.complete || onboardingSkippedIds.includes(step.id)).length;
	const isOnboardingIncomplete = onboardingChecklistReady && onboardingDoneCount < onboardingSteps.length;
	// The widget itself hides via these two cookies (X close / "Remind me
	// later"); "I accept the risk - hide for everyone" is a deliberate
	// permanent opt-out and should not resurrect this card.
	const showOnboardingResumeCard =
		isDbConnected &&
		isOnboardingIncomplete &&
		!isOnboardingDismissedForAll &&
		!isOnboardingCardDismissed &&
		(!!cookies[HIDDEN_UNTIL_NAV_COOKIE] || !!cookies[REMIND_LATER_COOKIE]);
	const handleResumeOnboarding = useCallback(() => {
		removeCookie(HIDDEN_UNTIL_NAV_COOKIE, { path: "/" });
		removeCookie(REMIND_LATER_COOKIE, { path: "/" });
	}, [removeCookie]);

	// The navigation tree is shared with the global command palette so both
	// surfaces describe the same pages, in the same words.
	const nav = useNavItems();
	const { items, accessibleItems, accessibleSections, personalItems = [] } = nav;
	const allSections = nav.sections ?? nav.accessibleSections ?? [];
	const personalSection = nav.personalSection;

	const resolvedPersonalSection = useMemo<SidebarSection>(
		() =>
			personalSection ?? {
				id: PERSONAL_NAV_SECTION_DEF.id,
				titleKey: PERSONAL_NAV_SECTION_DEF.titleKey,
				title: t("nav.sections.personal"),
				aliases: PERSONAL_NAV_SECTION_DEF.aliases,
				items: personalItems,
			},
		[personalSection, personalItems, t],
	);

	const catalogEntries = useMemo(
		() =>
			buildNavSearchEntries({
				sections: allSections,
				personalItems,
				personalSection: resolvedPersonalSection,
			}),
		[allSections, personalItems, resolvedPersonalSection],
	);
	const authorizedEntryByItemId = useMemo(() => {
		const map = new Map<string, NavSearchEntry>();
		for (const entry of catalogEntries) {
			if (!entry.locked && !map.has(entry.itemId)) map.set(entry.itemId, entry);
		}
		return map;
	}, [catalogEntries]);
	const pinnableIds = useMemo(() => new Set(authorizedEntryByItemId.keys()), [authorizedEntryByItemId]);

	const { prefs, togglePinned } = useNavLocalPrefs();
	const pinnedIdSet = useMemo(() => new Set(prefs.pinned), [prefs.pinned]);
	const commandPaletteShortcut = useMemo(() => detectCommandPaletteShortcut(), []);

	const searchActive = normalizeSearchText(searchQuery).length > 0;
	const searchResults = useMemo(
		() => (searchActive ? searchNavEntries(catalogEntries, searchQuery) : []),
		[catalogEntries, searchActive, searchQuery],
	);
	const searchGroups = useMemo(() => groupNavSearchEntries(searchResults), [searchResults]);

	// Empty query mirrors the command palette: authorized pages only (no locked
	// rows in the resting navigation tree). Locked matches only appear once the
	// user actually searches.
	const visibleAccessibleSections: SidebarSection[] = useMemo(
		() =>
			accessibleSections
				.map((section) => ({ ...section, items: section.items.filter((item) => item.hasAccess !== false) }))
				.filter((section) => section.items.length > 0),
		[accessibleSections],
	);
	const filteredSections: SidebarSection[] = useMemo(
		() => (searchActive ? [] : visibleAccessibleSections),
		[searchActive, visibleAccessibleSections],
	);
	const filteredItems: SidebarItem[] = useMemo(() => filteredSections.flatMap((section) => section.items), [filteredSections]);
	const filteredParentIds = useMemo(
		() => filteredItems.filter((item) => item.subItems && item.subItems.length > 0).map((item) => item.id),
		[filteredItems],
	);
	const activeNavItems = useMemo(
		() => [...accessibleSections.flatMap((section) => section.items), ...personalItems],
		[accessibleSections, personalItems],
	);
	const activeNavIds = useMemo(() => resolveActiveNavItemIds(activeNavItems, pathname), [activeNavItems, pathname]);

	const pinnedEntries = useMemo(() => {
		if (searchActive || prefs.pinned.length === 0) return [];
		const result: NavSearchEntry[] = [];
		const seen = new Set<string>();
		for (const id of prefs.pinned) {
			if (seen.has(id)) continue;
			const entry = authorizedEntryByItemId.get(id);
			if (!entry) continue;
			seen.add(id);
			result.push(entry);
			if (result.length >= MAX_PINNED_NAV_ITEMS) break;
		}
		return result;
	}, [searchActive, prefs.pinned, authorizedEntryByItemId]);

	const { data: version } = useGetVersionQuery();
	const { resolvedTheme } = useTheme();
	const [logout] = useLogoutMutation();

	useEffect(() => {
		setMounted(true);
	}, []);

	const showNewReleaseBanner = useMemo(() => {
		if (latestRelease && version) {
			return compareVersions(latestRelease.name, version) > 0;
		}
		return false;
	}, [latestRelease, version]);
	const isAuthEnabled = coreConfig?.auth_config?.is_enabled || false;

	// v3 expansion persistence: stable item ids only. Restore once (with
	// legacy URL migration), then persist every manual/auto change.
	useEffect(() => {
		if (expansionRestored || typeof window === "undefined") return;
		let storage: Storage | null = null;
		try {
			storage = window.localStorage;
		} catch {
			storage = null;
		}
		const next = loadSidebarExpansion(accessibleItems, pathname, storage);
		setExpansion(next);
		setExpansionRestored(true);
	}, [accessibleItems, expansionRestored, pathname]);

	useEffect(() => {
		if (!expansionRestored || typeof window === "undefined") return;
		try {
			window.localStorage.setItem(SIDEBAR_EXPANDED_STORAGE_KEY, serializeExpansionState(expansion));
		} catch {
			// Storage can be unavailable (private mode / quota) — navigation still works.
		}
	}, [expansion, expansionRestored]);

	const activeParents = useMemo(() => activeParentIds(accessibleItems, pathname), [accessibleItems, pathname]);
	const searchParents = useMemo(() => {
		const query = normalizeSearchText(searchQuery);
		return query ? searchMatchingParentIds(accessibleItems, query) : new Set<string>();
	}, [accessibleItems, searchQuery]);
	const desiredAutoParents = useMemo(() => new Set([...activeParents, ...searchParents]), [activeParents, searchParents]);

	// Auto-expand the active path (or child matches while searching) and
	// collapse auto-expanded parents that are no longer relevant. User toggles
	// live in separate manual sets and are never discarded by this pass.
	useEffect(() => {
		if (!expansionRestored) return;
		setExpansion((prev) => {
			const next = reconcileAutoExpansion(prev, desiredAutoParents);
			return expansionStatesEqual(prev, next) ? prev : next;
		});
	}, [desiredAutoParents, expansionRestored]);

	// Opening the mobile Sheet must show the current route: force its parent
	// chain open (even if the user collapsed it earlier) and scroll it nearby.
	useEffect(() => {
		if (!isMobile || !openMobile || !expansionRestored) return;
		setExpansion((prev) => {
			const next = forceExpandParentsState(prev, activeParents);
			return expansionStatesEqual(prev, next) ? prev : next;
		});
		const timer = window.setTimeout(() => {
			const sheet = document.querySelector('[data-sidebar="sidebar"][data-mobile="true"]');
			const activeEl = sheet?.querySelector('[data-nav-active="true"]') as HTMLElement | null;
			activeEl?.scrollIntoView?.({ block: "center" });
		}, 80);
		return () => window.clearTimeout(timer);
	}, [activeParents, expansionRestored, isMobile, openMobile]);

	const allSectionsExpanded = useMemo(
		() => filteredParentIds.length > 0 && filteredParentIds.every((id) => expansion.expanded.has(id)),
		[filteredParentIds, expansion],
	);
	const toggleAllSections = useCallback(() => {
		setExpansion((prev) => {
			const allOpen = filteredParentIds.length > 0 && filteredParentIds.every((id) => prev.expanded.has(id));
			return setParentsExpandedState(prev, filteredParentIds, !allOpen);
		});
	}, [filteredParentIds]);

	const toggleItem = useCallback((id: string) => {
		setExpansion((prev) => toggleExpandedState(prev, id));
	}, []);

	// Flat list of navigable items for keyboard navigation
	const navigableItems = useMemo(() => {
		const result: {
			title: string;
			url: string;
			queryParam?: string;
			isExternal?: boolean;
		}[] = [];
		if (searchActive) {
			// Flat search results share the command palette's ordering; locked
			// rows are visible but skipped as keyboard navigation targets.
			for (const group of searchGroups) {
				for (const entry of group.entries) {
					if (entry.locked) continue;
					result.push({
						title: entry.item.title,
						url: entry.href,
						queryParam: entry.item.queryParam,
						isExternal: entry.item.isExternal,
					});
				}
			}
			return result;
		}
		for (const item of filteredItems) {
			if (item.isExternal) {
				if (item.hasAccess) result.push({ title: item.title, url: item.url, isExternal: true });
				continue;
			}
			const hasSubItems = item.subItems && item.subItems.length > 0;
			if (hasSubItems) {
				// When parent is expanded, include visible subItems
				if (expansion.expanded.has(item.id)) {
					for (const sub of item.subItems!) {
						if (sub.hasAccess === false) continue;
						result.push({
							title: sub.title,
							url: getSidebarItemHref(sub),
							queryParam: sub.queryParam,
						});
					}
				} else {
					// Parent is collapsed - include parent as a toggle target
					if (item.hasAccess) result.push({ title: item.title, url: item.url });
				}
			} else {
				if (item.hasAccess) result.push({ title: item.title, url: item.url });
			}
		}
		return result;
	}, [filteredItems, expansion, searchActive, searchGroups]);

	const handleSearchKeyDown = useCallback(
		(e: React.KeyboardEvent<HTMLInputElement>) => {
			if (e.key === "ArrowDown") {
				e.preventDefault();
				setFocusedIndex((prev) => Math.min(prev + 1, navigableItems.length - 1));
			} else if (e.key === "ArrowUp") {
				e.preventDefault();
				setFocusedIndex((prev) => Math.max(prev - 1, 0));
			} else if (e.key === "Home") {
				e.preventDefault();
				setFocusedIndex(navigableItems.length > 0 ? 0 : -1);
			} else if (e.key === "End") {
				e.preventDefault();
				setFocusedIndex(navigableItems.length - 1);
			} else if (e.key === "Enter") {
				e.preventDefault();
				const target = navigableItems[focusedIndex];
				if (target) {
					const url = target.url;
					if (target.isExternal || e.metaKey || e.ctrlKey) {
						window.open(url, "_blank", "noopener,noreferrer");
					} else {
						navigate(url);
					}
					setSearchQuery("");
					setFocusedIndex(-1);
					searchInputRef.current?.blur();
				}
			} else if (e.key === "Escape") {
				setSearchQuery("");
				setFocusedIndex(-1);
				searchInputRef.current?.blur();
			}
		},
		[navigableItems, focusedIndex, navigate],
	);

	// Auto-scroll focused item into view
	useEffect(() => {
		if (focusedIndex < 0) return;
		const url = navigableItems[focusedIndex]?.url;
		if (!url) return;
		const el = document.querySelector(`[data-nav-url="${url}"]`);
		el?.scrollIntoView({ block: "nearest" });
	}, [focusedIndex, navigableItems]);

	// Always render the light theme version for SSR to avoid hydration mismatch.
	// On a custom branding deployment useBranding returns the customer's assets
	// instead, which are theme-agnostic.
	const { logoSrc, iconSrc, logoAlt } = useBranding(mounted && resolvedTheme === "dark");

	const { isConnected: isWebSocketConnected } = useWebSocket();

	// New release image - based on theme and current UI language. Use the
	// non-zh variant for every locale except zh-*; falls back to zh files only
	// when the language prefix matches.
	const isZh = i18n.language?.startsWith("zh");
	const newReleaseImage =
		mounted && resolvedTheme === "dark"
			? isZh
				? "/images/new-release-image-zh-dark.svg"
				: "/images/new-release-image-dark.svg"
			: isZh
				? "/images/new-release-image-zh.svg"
				: "/images/new-release-image.svg";

	// Memoize promo cards array to prevent duplicates and unnecessary re-renders
	const promoCards = useMemo(() => {
		const cards = [];
		// Restart required card - non-dismissible, shown first
		if (coreConfig?.restart_required?.required) {
			cards.push({
				id: "restart-required",
				title: t("sidebar.restartRequired"),
				description: (
					<div className="text-xs text-amber-700 dark:text-amber-300/80">
						{coreConfig.restart_required.reason || t("sidebar.restartReason")}
					</div>
				),
				dismissible: false,
				variant: "warning" as const,
			});
		}
		// Setup checklist dismissed (X / snoozed) while still incomplete —
		// non-dismissible, same severity tier as restart-required.
		if (showOnboardingResumeCard) {
			const remainingSteps = onboardingSteps.length - onboardingDoneCount;
			cards.push({
				id: "onboarding-incomplete",
				title: t("sidebar.setupIncomplete"),
				description: (
					<div className="flex h-full flex-col gap-2 text-xs text-amber-700 dark:text-amber-300/80">
						<p>{t("sidebar.setupStepsLeft", { n: String(remainingSteps) })}</p>
						<button
							type="button"
							onClick={handleResumeOnboarding}
							data-testid="onboarding-resume-btn"
							className="text-primary mt-auto self-start pb-1 font-medium underline"
						>
							{t("sidebar.resumeSetup")}
						</button>
					</div>
				),
				dismissible: true,
				variant: "warning" as const,
			});
		}
		if (showNewReleaseBanner && latestRelease) {
			cards.push({
				id: "new-release",
				title: t("sidebar.releaseAvailable", { name: latestRelease.name }),
				description: (
					<a
						href={latestRelease.changelogUrl}
						target="_blank"
						rel="noopener noreferrer"
						className="block cursor-pointer overflow-hidden rounded-md"
					>
						<img src={newReleaseImage} alt="celer-route" className="max-h-24 w-full object-contain" />
					</a>
				),
				dismissible: true,
			});
		}
		return cards;
	}, [
		t,
		coreConfig?.restart_required,
		showNewReleaseBanner,
		latestRelease,
		newReleaseImage,
		mounted,
		showOnboardingResumeCard,
		onboardingSteps.length,
		onboardingDoneCount,
		handleResumeOnboarding,
	]);

	// Reset areCardsEmpty when promoCards changes
	useEffect(() => {
		if (promoCards.length > 0) {
			setAreCardsEmpty(false);
		}
	}, [promoCards]);

	const handleCardsEmpty = () => {
		setAreCardsEmpty(true);
	};

	const handlePromoDismiss = useCallback(
		(cardId: string) => {
			if (cardId === "onboarding-incomplete") {
				// If the widget itself is snoozed via "Remind me later", align the
				// card's dismissal to that same date — otherwise the card would
				// keep nagging on its own 1-day clock while the widget stays quiet
				// for the full snooze period. Falls back to 1 day when the card is
				// only up because of the widget's X close (no snooze date to match).
				const remindAt = cookies[REMIND_LATER_COOKIE];
				const remindAtDate = remindAt ? new Date(remindAt) : null;
				const expiryDate = remindAtDate && !Number.isNaN(remindAtDate.getTime()) ? remindAtDate : new Date();
				if (!remindAtDate || Number.isNaN(remindAtDate.getTime())) {
					expiryDate.setDate(expiryDate.getDate() + 1);
				}
				setCookie(ONBOARDING_CARD_DISMISSED_COOKIE, "true", {
					path: "/",
					expires: expiryDate,
				});
			}
		},
		[setCookie, cookies],
	);

	const handleLogout = async () => {
		try {
			await logout().unwrap();
			navigate("/login");
		} catch {
			// Even if logout fails on server, redirect to login
			navigate("/login");
		}
	};

	const closeMobileNav = useCallback(() => {
		if (isMobile) setOpenMobile(false);
	}, [isMobile, setOpenMobile]);

	return (
		<Sidebar collapsible="icon" className="border-none bg-transparent">
			<SidebarHeader className="mt-1 ml-2 flex justify-between px-0 group-data-[collapsible=icon]:ml-0 group-data-[collapsible=icon]:h-auto">
				{/* Expanded state: horizontal layout */}
				<div className="flex h-10 w-full items-center justify-between px-1.5 group-data-[collapsible=icon]:hidden">
					<Link
						to="/workspace/logs"
						className="group focus-visible:ring-ring flex items-center gap-2 rounded-sm pl-2 focus-visible:ring-2 focus-visible:outline-none"
					>
						{/* max-w caps an unusually wide uploaded logo so it cannot push the
						    collapse button out of the header; object-contain preserves its
						    aspect ratio within that box. */}
						<img className="h-[22px] w-auto max-w-[150px] object-contain" src={logoSrc} alt={logoAlt} width={70} height={70} />
					</Link>
					<button
						onClick={toggleSidebar}
						type="button"
						data-testid="sidebar-collapse-btn"
						className={`text-muted-foreground hover:text-foreground hover:bg-sidebar-accent focus-visible:ring-ring flex items-center justify-center rounded-md transition-colors focus-visible:ring-2 focus-visible:outline-none ${
							isMobile ? "h-10 w-10" : "h-8 w-8"
						}`}
						aria-label={t("sidebar.collapse")}
						title={t("sidebar.collapse")}
					>
						<PanelLeftClose className="h-4 w-4" />
					</button>
				</div>
				{/* Collapsed state: vertical layout */}
				<button
					type="button"
					className="hidden w-full cursor-pointer flex-col items-center gap-2 py-2 group-data-[collapsible=icon]:flex"
					onClick={toggleSidebar}
					aria-label={t("sidebar.expand")}
					title={t("sidebar.expand")}
					data-testid="sidebar-logo-expand-btn"
				>
					<img className="h-[22px] w-auto object-contain" src={iconSrc} alt={logoAlt} width={22} height={22} style={{ width: 18 }} />
				</button>
			</SidebarHeader>
			{envLabel && (
				<div className="mx-2 -mt-1 mb-2">
					{/* Expanded: full label text */}
					<div className="flex items-center justify-center rounded-sm bg-amber-400/20 px-2 py-1 group-data-[collapsible=icon]:hidden">
						<span className="font-mono text-[10px] font-semibold tracking-widest text-amber-700 dark:text-amber-400">{envLabel}</span>
					</div>
					{/* Collapsed: dot indicator */}
					<div className="hidden justify-center group-data-[collapsible=icon]:flex">
						<Tooltip>
							<TooltipTrigger asChild>
								<div className="h-1.5 w-1.5 rounded-full bg-amber-500 dark:bg-amber-400" />
							</TooltipTrigger>
							<TooltipContent side="right">{envLabel}</TooltipContent>
						</Tooltip>
					</div>
				</div>
			)}
			<div className="mx-2 pb-1 group-data-[collapsible=icon]:hidden">
				<div className="relative" role="search">
					<Search className="text-muted-foreground pointer-events-none absolute top-1/2 left-2.5 h-3.5 w-3.5 -translate-y-1/2" />
					<input
						ref={searchInputRef}
						type="text"
						data-testid="sidebar-search"
						aria-label={t("sidebar.searchNav")}
						placeholder={t("sidebar.searchPlaceholder")}
						value={searchQuery}
						onChange={(e) => {
							setSearchQuery(e.target.value);
							setFocusedIndex(-1);
						}}
						onKeyDown={handleSearchKeyDown}
						className={`border-input text-foreground placeholder:text-shadow-muted-foreground focus:ring-ring w-full rounded-sm border bg-transparent pr-20 pl-8 text-sm outline-none focus:bg-transparent focus-visible:ring-2 ${
							isMobile ? "h-10" : "h-8"
						}`}
					/>
					{searchQuery && (
						<button
							type="button"
							onClick={() => {
								setSearchQuery("");
								setFocusedIndex(-1);
								searchInputRef.current?.focus();
							}}
							data-testid="sidebar-search-clear"
							aria-label={t("sidebar.clearSearch")}
							title={t("sidebar.clearSearch")}
							className={`text-muted-foreground hover:text-foreground absolute top-1/2 flex -translate-y-1/2 items-center justify-center rounded-sm text-xs focus-visible:ring-2 focus-visible:outline-none ${
								isMobile ? "right-16 h-8 w-8" : "right-16 h-6 w-6"
							}`}
						>
							×
						</button>
					)}
					<button
						type="button"
						onClick={openCommandPalette}
						data-testid="sidebar-open-command-palette"
						aria-label={t("commandPalette.open")}
						title={t("commandPalette.open")}
						className="text-muted-foreground hover:text-foreground pointer-events-auto absolute top-1/2 right-2 flex -translate-y-1/2 items-center rounded-sm text-[10px] focus-visible:ring-2 focus-visible:outline-none"
					>
						<span
							data-testid="sidebar-command-palette-shortcut"
							data-shortcut={commandPaletteShortcut.label}
							className="border-border bg-muted rounded-sm px-1 font-mono whitespace-nowrap shadow-sm"
						>
							{commandPaletteShortcut.label}
						</span>
					</button>
				</div>
			</div>
			<SidebarContent className="min-h-0 overflow-hidden pb-4">
				<SidebarGroup className="custom-scrollbar min-h-0 flex-1 overflow-y-auto">
					<SidebarGroupContent>
						{!isCollapsed && !searchActive && pinnedEntries.length > 0 && (
							<div className="mb-2" data-testid="sidebar-pinned-group">
								<h2
									data-testid="sidebar-pinned-heading"
									className="text-muted-foreground/70 m-0 px-2 pt-1 pb-1 text-[11px] font-medium tracking-wide uppercase"
								>
									{t("sidebar.pinnedGroup")}
								</h2>
								<ul className="space-y-0.5">
									{pinnedEntries.map((entry) => {
										const active = activeNavIds.has(entry.itemId);
										const Icon = entry.item.icon;
										return (
											<li key={entry.id} className="group/nav-row relative">
												<Link
													to={entry.href}
													preload="intent"
													data-testid={`sidebar-pinned-item-${entry.itemId}`}
													data-pinned-nav-id={entry.itemId}
													data-pinned-url={entry.href}
													data-pinned-active={active ? "true" : undefined}
													title={entry.item.title}
													aria-label={entry.item.title}
													onClick={closeMobileNav}
													className={`focus-visible:ring-ring relative flex w-full items-center gap-2 rounded-sm border px-3 pr-8 text-sm transition-colors focus-visible:ring-2 focus-visible:outline-none ${
														isMobile ? TOUCH_ROW : DESKTOP_ROW
													} ${
														active
															? "bg-sidebar-accent text-primary border-primary/20"
															: "hover:bg-sidebar-accent hover:text-accent-foreground border-transparent text-slate-500 dark:text-zinc-400"
													}`}
												>
													{Icon ? <Icon className={`h-4 w-4 shrink-0 ${active ? "text-primary" : "text-muted-foreground"}`} /> : null}
													<span className={`truncate text-sm ${active ? "font-medium" : "font-normal"}`}>{entry.item.title}</span>
												</Link>
												<SidebarPinButton
													itemId={entry.itemId}
													isPinned
													onTogglePin={togglePinned}
													isMobile={isMobile}
													testId={`sidebar-unpin-${entry.itemId}`}
													visibilityClass="group-hover/nav-row:opacity-100 group-focus-within/nav-row:opacity-100"
												/>
											</li>
										);
									})}
								</ul>
							</div>
						)}
						{filteredParentIds.length > 0 && !isCollapsed && !searchActive && (
							<div className="mb-1 flex justify-end">
								<button
									type="button"
									onClick={toggleAllSections}
									data-testid="sidebar-toggle-all-sections"
									className="text-muted-foreground hover:text-foreground flex items-center gap-1 rounded-sm px-2 py-1 text-[11px] transition-colors focus-visible:ring-2 focus-visible:outline-none"
								>
									{allSectionsExpanded ? <ChevronsDownUp className="h-3 w-3" /> : <ChevronsUpDown className="h-3 w-3" />}
									{allSectionsExpanded ? t("sidebar.collapseAll") : t("sidebar.expandAll")}
								</button>
							</div>
						)}
						<nav aria-label={t("sidebar.navigation")}>
							{searchActive ? (
								searchGroups.length > 0 ? (
									<div data-testid="sidebar-search-results" className="space-y-1">
										{searchGroups.map((group) => {
											const highlightedUrl = focusedIndex >= 0 ? navigableItems[focusedIndex]?.url : undefined;
											return (
												<div
													key={`${group.sectionId}-${group.locked ? "locked" : "open"}`}
													data-testid={`sidebar-search-group-${group.sectionId}${group.locked ? "-locked" : ""}`}
												>
													<h2
														data-testid={`sidebar-section-${group.sectionId}${group.locked ? "-locked" : ""}`}
														data-nav-section-id={group.sectionId}
														className="text-muted-foreground/70 m-0 px-2 pt-2 pb-1 text-[11px] font-medium tracking-wide uppercase"
													>
														{group.sectionTitle}
													</h2>
													<ul className="space-y-0.5">
														{group.entries.map((entry) => (
															<SidebarSearchResultRow
																key={entry.id}
																entry={entry}
																active={!entry.locked && activeNavIds.has(entry.itemId)}
																focused={!entry.locked && highlightedUrl === entry.href}
																isPinned={pinnedIdSet.has(entry.itemId)}
																isMobile={isMobile}
																onTogglePin={togglePinned}
																onNavigate={closeMobileNav}
															/>
														))}
													</ul>
												</div>
											);
										})}
									</div>
								) : null
							) : (
								<SidebarMenu className="space-y-0.5">
									{filteredSections.map((section, sectionIndex) => {
										const highlightedUrl = focusedIndex >= 0 ? navigableItems[focusedIndex]?.url : undefined;
										return (
											<Fragment key={section.id}>
												{sectionIndex > 0 && (
													<li
														role="separator"
														aria-hidden="true"
														className="bg-sidebar-border my-1 hidden h-px list-none group-data-[collapsible=icon]:block"
													/>
												)}
												<SidebarMenuItem key={section.id} className="list-none p-0">
													<h2
														data-testid={`sidebar-section-${section.id}`}
														data-nav-id={section.id}
														data-nav-section-id={section.id}
														className="text-muted-foreground/70 m-0 px-2 pt-2 pb-1 text-[11px] font-medium tracking-wide uppercase group-data-[collapsible=icon]:hidden"
													>
														{section.title}
													</h2>
													<SidebarMenu className="space-y-0.5">
														{section.items.map((item) => (
															<SidebarItemView
																key={item.id}
																item={item}
																section={section}
																activeIds={activeNavIds}
																isExternal={item.isExternal ?? false}
																isWebSocketConnected={isWebSocketConnected}
																isExpanded={expansion.expanded.has(item.id)}
																onToggle={() => toggleItem(item.id)}
																pathname={pathname}
																search={search}
																isSidebarCollapsed={isCollapsed}
																isMobile={isMobile}
																expandSidebar={() => setSidebarOpen(true)}
																highlightedUrl={highlightedUrl}
																onToggleParent={toggleItem}
																onNavigate={closeMobileNav}
																pinnedIds={pinnedIdSet}
																pinnableIds={pinnableIds}
																onTogglePin={togglePinned}
															/>
														))}
													</SidebarMenu>
												</SidebarMenuItem>
											</Fragment>
										);
									})}
								</SidebarMenu>
							)}
						</nav>
						{searchActive && searchGroups.length === 0 && (
							<div
								className="text-muted-foreground flex flex-col items-center gap-1 px-3 py-6 text-center"
								data-testid="sidebar-search-empty"
							>
								<Search className="mb-1 h-4 w-4 opacity-60" />
								<p className="text-xs">{t("sidebar.noResults", { query: searchQuery.trim() })}</p>
								<p className="text-[11px] opacity-70">{t("sidebar.noResultsHint")}</p>
							</div>
						)}
					</SidebarGroupContent>
				</SidebarGroup>
				<div className="mt-auto flex flex-col gap-3 px-2 pb-1 group-data-[collapsible=icon]:px-1">
					{!isCollapsed && promoCards.length > 0 && !areCardsEmpty && (
						<div className="mx-1">
							<PromoCardStack cards={promoCards} onCardsEmpty={handleCardsEmpty} onDismiss={handlePromoDismiss} />
						</div>
					)}
					<div className={`flex items-center gap-1 ${isCollapsed ? "flex-col" : isMobile ? "flex-wrap justify-center" : "justify-center"}`}>
						<NotificationBell
							audience="admin"
							testIdPrefix="admin-notification"
							className={isMobile ? "h-10 w-10" : ""}
							contentSide={isCollapsed ? "right" : "top"}
							contentAlign="start"
						/>
						<ThemeToggle className={isMobile ? "h-10 w-10" : ""} menuSide={isCollapsed ? "right" : "top"} menuAlign="start" />
						<LanguageSwitcher className={isMobile ? "h-10 w-10" : ""} menuSide={isCollapsed ? "right" : "top"} menuAlign="start" />
						<HelpAboutMenu isCollapsed={isCollapsed} isMobile={isMobile} version={version} />
						<AccountMenu
							personalItems={personalItems}
							isCollapsed={isCollapsed}
							isMobile={isMobile}
							pathname={pathname}
							onNavigate={closeMobileNav}
						/>
						{isAuthEnabled ? (
							<button
								className={iconButtonClass(isMobile)}
								onClick={handleLogout}
								type="button"
								data-testid="sidebar-logout-btn"
								aria-label={t("sidebar.logout")}
								title={t("sidebar.logout")}
							>
								<LogOut className="h-4 w-4" strokeWidth={2} />
							</button>
						) : null}
						{isCollapsed && (
							<button
								onClick={toggleSidebar}
								type="button"
								data-testid="sidebar-expand-btn"
								className={iconButtonClass(isMobile)}
								aria-label={t("sidebar.expand")}
								title={t("sidebar.expand")}
							>
								<PanelLeftOpen className="h-4 w-4" />
							</button>
						)}
					</div>
				</div>
			</SidebarContent>
		</Sidebar>
	);
}