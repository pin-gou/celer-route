import { ArrowUpRight, ChevronsDownUp, ChevronsUpDown, Globe, LogOut, PanelLeftClose, PanelLeftOpen, Search } from "lucide-react";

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
import { useWebSocket } from "@/hooks/useWebSocket";
import { useBranding } from "@/lib/hooks/useBranding";
import { openCommandPalette } from "@/lib/navigation/commandPalette";
import { normalizeSearchText, sidebarItemMatches } from "@/lib/navigation/search";
import {
	getSidebarItemHref,
	groupKeyOf,
	isNavRouteActive,
	type SettingsGroupKey,
	type SidebarItem,
	type SidebarSection,
} from "@/lib/navigation/types";
import { useGetCoreConfigQuery, useGetLatestReleaseQuery, useGetVersionQuery, useLogoutMutation } from "@/lib/store";
import { GithubLogoIcon } from "@phosphor-icons/react";
import { Link, useLocation, useNavigate } from "@tanstack/react-router";
import { ChevronRight } from "lucide-react";
import { useTheme } from "next-themes";
import { useCallback, useEffect, useMemo, useRef, useState, Fragment } from "react";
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

// External links
const externalLinks = [
	{
		title: "sidebar.documentation",
		url: "https://pin-gou.github.io/celer-route/",
		icon: Globe,
	},
	{
		title: "sidebar.githubRepo",
		url: "https://github.com/pin-gou/celer-route",
		icon: GithubLogoIcon,
	},
];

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

const SidebarItemView = ({
	item,
	isActive,
	isExternal,
	isWebSocketConnected,
	isExpanded,
	onToggle,
	pathname,
	search,
	isSidebarCollapsed,
	expandSidebar,
	highlightedUrl,
	onToggleParent,
}: {
	item: SidebarItem;
	isActive: boolean;
	isExternal?: boolean;
	isWebSocketConnected: boolean;
	isExpanded?: boolean;
	onToggle?: () => void;
	pathname: string;
	search: string;
	isSidebarCollapsed: boolean;
	expandSidebar: () => void;
	highlightedUrl?: string;
	onToggleParent: (key: string) => void;
}) => {
	const [flyoutOpen, setFlyoutOpen] = useState(false);
	const { t } = useTranslation("common");
	const notPermittedLabel = t("sidebar.permissionRequired");
	const groupHeading = (key: SettingsGroupKey) => t(`sidebar.settingsGroups.${key}`);
	const flyoutCloseTimer = useRef<ReturnType<typeof setTimeout> | null>(null);
	const openFlyout = () => {
		if (flyoutCloseTimer.current) clearTimeout(flyoutCloseTimer.current);
		setFlyoutOpen(true);
	};
	const closeFlyout = () => {
		if (flyoutCloseTimer.current) clearTimeout(flyoutCloseTimer.current);
		flyoutCloseTimer.current = setTimeout(() => {
			setFlyoutOpen(false);
			flyoutCloseTimer.current = null;
		}, 80);
	};
	useEffect(() => {
		return () => {
			if (flyoutCloseTimer.current) clearTimeout(flyoutCloseTimer.current);
		};
	}, []);
	const hasSubItems = "subItems" in item && item.subItems && item.subItems.length > 0;
	const isRouteMatch = (url: string) => isNavRouteActive(url, pathname);
	const isAnySubItemActive =
		hasSubItems &&
		item.subItems?.some((subItem) => {
			return isRouteMatch(subItem.url);
		});
	// A parent row is only itself active when none of its children is active.
	// This avoids double-highlighting when the parent landing and a child share
	// the same URL (e.g. Alerting → Alert rules) or when a child route is open.
	const isRowActive = hasSubItems ? isActive && !isAnySubItemActive : isActive;
	// When a parent landing URL is also one of its children's URL (Alerting →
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

	const buttonClassName = `group/nav-item relative h-7.5 cursor-pointer rounded-sm border px-3 transition-all duration-200 ${
		isHighlighted
			? "bg-sidebar-accent text-accent-foreground border-primary/20"
			: isRowActive
				? "bg-sidebar-accent text-primary border-primary/20"
				: item.hasAccess
					? "hover:bg-sidebar-accent hover:text-accent-foreground border-transparent text-slate-500 dark:text-zinc-400"
					: "hover:bg-destructive/5 hover:text-muted-foreground text-muted-foreground cursor-not-allowed border-transparent"
	} `;

	const groupHeadingKey = (sub: SidebarItem, index: number): SettingsGroupKey | null => {
		const key = groupKeyOf(sub.group);
		if (!key) return null;
		const prev = index > 0 ? item.subItems?.[index - 1] : undefined;
		return key === groupKeyOf(prev?.group) ? null : key;
	};

	const renderSubItem = (subItem: SidebarItem) => {
		const baseHref = getSidebarItemHref(subItem);
		const href = preserveTimeFilters(baseHref, subItem.url, pathname, search);
		const isSubItemActive = subItem.queryParam ? pathname === subItem.url : isRouteMatch(subItem.url);
		const SubItemIcon = subItem.icon;
		const subSlug = slug(subItem.title);
		const inner = (
			<div className="flex items-center gap-2">
				{SubItemIcon && <SubItemIcon className={`h-3.5 w-3.5 ${isSubItemActive ? "text-primary" : "text-muted-foreground"}`} />}
				<span className={`text-sm ${isSubItemActive ? "text-primary font-medium" : "text-slate-500 dark:text-zinc-400"}`}>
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
			<div key={subItem.id} data-testid={`sidebar-flyout-subitem-${subSlug}`} onClick={() => setFlyoutOpen(false)}>
				{subItem.hasAccess === false ? (
					<div
						data-testid={`sidebar-subitem-disabled-${subSlug}`}
						data-nav-id={subItem.id}
						title={notPermittedLabel}
						className="text-muted-foreground hover:bg-destructive/5 flex h-7 cursor-not-allowed items-center rounded-sm px-2 opacity-60"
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
						className={`flex h-7 items-center rounded-sm px-2 ${isSubItemActive ? "bg-sidebar-accent" : "hover:bg-sidebar-accent"}`}
					>
						{inner}
					</Link>
				)}
			</div>
		);
	};

	// Collapsed (icon rail) state: an unreachable page shouldn't open a flyout
	// with nothing clickable in it, so the row stays a tooltipped marker.
	const parentTooltip = !item.hasAccess ? notPermittedLabel : isSidebarCollapsed ? undefined : item.title;
	// The row itself must not be a button: it wraps a <Link> and a toggle
	// <button>, and nesting either inside a <button> is invalid HTML (and turns
	// the accessible name into "模型 折叠「模型」" for every screen reader).
	const parentRowClassName = buttonClassName.replace("h-7.5", "h-7.5 flex");

	// Leaf rows (single destination). Parents render their own label + chevron.
	const innerContent = (
		<div className="flex w-full items-center justify-between">
			<div className="flex w-full items-center gap-2">
				<item.icon className={`h-4 w-4 shrink-0 ${isRowActive ? "text-primary" : "text-muted-foreground"}`} />
				<span className={`text-sm group-data-[collapsible=icon]:hidden ${isRowActive ? "font-medium" : "font-normal"}`}>{item.title}</span>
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

	// Render strategy:
	//   - Items with sub-items: label part is a <Link> to the section landing
	//     route; the trailing chevron is a real expand/collapse <button>
	//   - Leaf items, no access: <button> (disabled-style, non-clickable)
	//   - Leaf items, external:  <a target="_blank">
	//   - Leaf items, internal:  TanStack <Link> with preload-on-hover
	let menuButton: React.ReactNode;
	if (hasSubItems) {
		menuButton = (
			<div
				role="presentation"
				className={parentRowClassName}
				data-testid={`sidebar-item-btn-${slug(item.title)}`}
				data-nav-id={item.id}
				// Popovers/tooltips key off the surrounding menu button normally;
				// this row is a plain container now, so pass the label explicitly.
				aria-label={item.title}
			>
				{item.hasAccess && !sharesSubItemUrl ? (
					<Link
						to={parentHref}
						preload="intent"
						title={isSidebarCollapsed ? item.title : undefined}
						data-nav-url={parentHref}
						data-nav-section-link="true"
						className="flex min-w-0 flex-1 items-center gap-2 group-data-[collapsible=icon]:justify-center"
						onClick={() => {
							// Navigating a collapsed rail to a parent first unfurls it —
							// the sub-tree is the only way to see where you landed.
							if (isSidebarCollapsed) expandSidebar();
							// Landing on the section while it is already open would
							// otherwise feel like a dead click; collapse it so the user
							// gets visible feedback.
							if (clickTimeExpanded.current && parentHref === pathname) onToggleParent(item.url);
						}}
					>
						<item.icon className={`h-4 w-4 shrink-0 ${isRowActive ? "text-primary" : "text-muted-foreground"}`} />
						<span className={`text-sm group-data-[collapsible=icon]:hidden ${isRowActive ? "font-medium" : "font-normal"}`}>
							{item.title}
						</span>
					</Link>
				) : item.hasAccess ? (
					<span
						title={isSidebarCollapsed ? item.title : undefined}
						className="flex min-w-0 flex-1 items-center gap-2 group-data-[collapsible=icon]:justify-center"
					>
						<item.icon className={`h-4 w-4 shrink-0 ${isRowActive ? "text-primary" : "text-muted-foreground"}`} />
						<span className={`text-sm group-data-[collapsible=icon]:hidden ${isRowActive ? "font-medium" : "font-normal"}`}>
							{item.title}
						</span>
					</span>
				) : (
					<span className="flex min-w-0 flex-1 items-center gap-2 group-data-[collapsible=icon]:justify-center">
						<item.icon className="text-muted-foreground h-4 w-4 shrink-0" />
						<span className="text-sm group-data-[collapsible=icon]:hidden">{item.title}</span>
					</span>
				)}
				{item.tag && (
					<Badge variant="secondary" className="text-muted-foreground ml-auto text-xs group-data-[collapsible=icon]:hidden">
						{item.tag}
					</Badge>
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
						className="text-muted-foreground hover:text-foreground hover:bg-sidebar-border/60 -mr-1 flex h-5 w-5 shrink-0 items-center justify-center rounded-sm transition-colors group-data-[collapsible=icon]:hidden"
					>
						<ChevronRight className={`h-4 w-4 transition-transform duration-200 ${isExpanded ? "rotate-90" : ""}`} />
					</button>
				)}
			</div>
		);
	} else if (!item.hasAccess) {
		menuButton = (
			<SidebarMenuButton tooltip={notPermittedLabel} data-nav-url={item.url} data-nav-id={item.id} className={buttonClassName}>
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
					onClick={isSidebarCollapsed ? (e: React.MouseEvent) => e.stopPropagation() : undefined}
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
					onClick={isSidebarCollapsed ? (e: React.MouseEvent) => e.stopPropagation() : undefined}
				>
					{innerContent}
				</Link>
			</SidebarMenuButton>
		);
	}

	return (
		<SidebarMenuItem key={item.id}>
			{isSidebarCollapsed && hasSubItems && item.hasAccess ? (
				<Popover open={flyoutOpen} onOpenChange={setFlyoutOpen}>
					<PopoverTrigger asChild onMouseEnter={openFlyout} onMouseLeave={closeFlyout}>
						<div data-testid={`sidebar-flyout-trigger-${slug(item.title)}`}>{menuButton}</div>
					</PopoverTrigger>
					<PopoverContent
						side="right"
						align="start"
						sideOffset={8}
						className="w-52 p-1"
						onMouseEnter={openFlyout}
						onMouseLeave={closeFlyout}
						data-testid={`sidebar-flyout-content-${slug(item.title)}`}
					>
						{sharesSubItemUrl ? (
							<div className="text-muted-foreground block rounded-sm px-2 py-1.5 text-xs font-medium">{item.title}</div>
						) : (
							<Link
								to={parentHref}
								preload="intent"
								onClick={() => setFlyoutOpen(false)}
								className="text-muted-foreground hover:text-foreground block rounded-sm px-2 py-1.5 text-xs font-medium"
							>
								{item.title}
							</Link>
						)}
						{item.subItems?.map((subItem, index) => (
							<Fragment key={subItem.id}>
								{groupHeadingKey(subItem, index) && (
									<div
										data-testid={`sidebar-flyout-group-${groupHeadingKey(subItem, index)}`}
										className="text-muted-foreground/70 mt-1 border-t px-2 pt-2 pb-1 text-[11px] font-medium tracking-wide uppercase"
									>
										{groupHeading(groupHeadingKey(subItem, index)!)}
									</div>
								)}
								{renderSubItem(subItem)}
							</Fragment>
						))}
					</PopoverContent>
				</Popover>
			) : (
				menuButton
			)}
			{hasSubItems && isExpanded && (
				<SidebarMenuSub className="border-sidebar-border mt-1 ml-4 space-y-0.5 border-l pl-2">
					{item.subItems?.map((subItem: SidebarItem, index: number) => {
						const baseHref = getSidebarItemHref(subItem);
						const subItemHref = preserveTimeFilters(baseHref, subItem.url, pathname, search);
						// For query param based subitems, check if tab matches
						const isSubItemActive = subItem.queryParam ? pathname === subItem.url : isRouteMatch(subItem.url);
						const isSubItemHighlighted = highlightedUrl ? subItemHref.startsWith(highlightedUrl) : false;
						const SubItemIcon = subItem.icon;
						const subItemClassName = `h-7 cursor-pointer rounded-sm px-2 transition-all duration-200 ${
							isSubItemHighlighted
								? "bg-sidebar-accent text-accent-foreground"
								: isSubItemActive
									? "bg-sidebar-accent text-primary font-medium"
									: subItem.hasAccess === false
										? "hover:bg-destructive/5 hover:text-muted-foreground text-muted-foreground cursor-not-allowed border-transparent opacity-60"
										: "hover:bg-sidebar-accent hover:text-accent-foreground text-slate-500 dark:text-zinc-400"
						}`;
						const subInner = (
							<div className="flex w-full items-center gap-2">
								{SubItemIcon && <SubItemIcon className={`h-3.5 w-3.5 ${isSubItemActive ? "text-primary" : "text-muted-foreground"}`} />}
								<span className={`text-sm ${isSubItemActive ? "font-medium" : "font-normal"}`}>{subItem.title}</span>
								{subItem.tag && (
									<Badge variant="secondary" className="text-muted-foreground ml-auto text-xs">
										{subItem.tag}
									</Badge>
								)}
							</div>
						);
						return (
							<Fragment key={subItem.id}>
								{groupHeadingKey(subItem, index) && (
									<li
										data-testid={`sidebar-subitem-group-${groupHeadingKey(subItem, index)}`}
										className="text-muted-foreground/70 list-none pt-2 pb-1 pl-2 text-[11px] font-medium tracking-wide uppercase"
									>
										{groupHeading(groupHeadingKey(subItem, index)!)}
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
											>
												{subInner}
											</Link>
										</SidebarMenuSubButton>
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

export default function AppSidebar() {
	const { t, i18n } = useTranslation("common");
	const pathname = useLocation({ select: (l) => l.pathname });
	const search = useLocation({ select: (l) => l.searchStr ?? "" });
	const tsNavigate = useNavigate();
	// Wrapper that accepts arbitrary string URLs (TanStack Router's `to` is
	// strictly typed, but our sidebar items come from a runtime config).
	const navigate = useCallback((url: string) => tsNavigate({ to: url as string }), [tsNavigate]);
	const { state: sidebarState, toggleSidebar, setOpen: setSidebarOpen } = useSidebar();
	const [mounted, setMounted] = useState(false);
	const [expandedItems, setExpandedItems] = useState<Set<string>>(new Set());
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
	const { items, sections, accessibleSections } = useNavItems();

	const filteredSections: SidebarSection[] = useMemo(() => {
		const query = normalizeSearchText(searchQuery);
		if (!query) return accessibleSections;

		const matched: SidebarSection[] = [];
		for (const section of accessibleSections) {
			const sectionItems: SidebarItem[] = [];
			for (const item of section.items) {
				if (sidebarItemMatches(item, query)) {
					sectionItems.push(item);
					continue;
				}
				if (!item.subItems) continue;
				const matchingSubItems = item.subItems.filter((sub) => sidebarItemMatches(sub, query));
				if (matchingSubItems.length > 0) sectionItems.push({ ...item, subItems: matchingSubItems });
			}
			if (sectionItems.length > 0) matched.push({ ...section, items: sectionItems });
		}

		// No match at all: reveal the denied entries whose label matched, so a
		// search tells the user "this exists, you just lack the permission"
		// instead of returning a blank sidebar.
		if (matched.length === 0) {
			for (const section of sections) {
				const fallbackItems: SidebarItem[] = [];
				for (const item of section.items) {
					if (item.hidden) continue;
					const deniedSubItems = (item.subItems ?? []).filter(
						(sub) => !sub.hidden && sub.hasAccess === false && sidebarItemMatches(sub, query),
					);
					if (deniedSubItems.length > 0) {
						fallbackItems.push({
							...item,
							hasAccess: true,
							subItems: deniedSubItems.map((sub) => ({ ...sub, hasAccess: false })),
						});
					} else if (item.hasAccess === false && !item.subItems?.length && sidebarItemMatches(item, query)) {
						fallbackItems.push(item);
					}
				}
				if (fallbackItems.length > 0) matched.push({ ...section, items: fallbackItems });
			}
		}

		return matched;
	}, [accessibleSections, sections, searchQuery]);

	const filteredItems: SidebarItem[] = useMemo(() => filteredSections.flatMap((section) => section.items), [filteredSections]);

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

	useEffect(() => {
		setMounted(true);
	}, []);

	// Expansion state is remembered across reloads, but only after the user has
	// touched it — a fresh install still opens everything so the whole surface
	// is discoverable on day one.
	const EXPANDED_STORAGE_KEY = "bifrost.sidebar.expanded.v2";
	const expandedRestoredRef = useRef(false);
	useEffect(() => {
		if (expandedRestoredRef.current || typeof window === "undefined") return;
		expandedRestoredRef.current = true;
		let stored: string | null = null;
		try {
			stored = window.localStorage.getItem(EXPANDED_STORAGE_KEY);
		} catch {
			stored = null;
		}
		// The first paint seeds every section (below) before this effect runs, so
		// anything missing from `stored` was collapsed by the user — an empty
		// array means "all collapsed", not "nothing saved yet".
		if (stored !== null) {
			try {
				const parsed = JSON.parse(stored);
				if (Array.isArray(parsed)) {
					setExpandedItems(new Set(parsed.filter((value): value is string => typeof value === "string")));
					return;
				}
			} catch {
				// Fall through to "expand everything".
			}
		}
		setExpandedItems(new Set(items.filter((item) => item.subItems?.length).map((item) => item.url)));
	}, [items]);

	// Persist only after the restore above has run, so the first paint can't
	// overwrite the stored preference with the default.
	const expandedRestored = expandedRestoredRef.current;
	useEffect(() => {
		if (!expandedRestored || typeof window === "undefined") return;
		try {
			window.localStorage.setItem(EXPANDED_STORAGE_KEY, JSON.stringify([...expandedItems]));
		} catch {
			// Storage can be unavailable (private mode / quota) — navigation still works.
		}
	}, [expandedItems, expandedRestored]);

	// Auto-expand items when their subitems are active
	useEffect(() => {
		const newExpandedItems = new Set<string>();
		items.forEach((item) => {
			if (item.subItems?.some((subItem) => isNavRouteActive(subItem.url, pathname))) {
				newExpandedItems.add(item.url);
			}
		});
		if (newExpandedItems.size > 0) {
			setExpandedItems((prev) => new Set([...prev, ...newExpandedItems]));
		}
	}, [pathname, items]);

	// Auto-expand parents when search matches their subItems
	useEffect(() => {
		const query = normalizeSearchText(searchQuery);
		if (!query) return;
		const toExpand = new Set<string>();
		items.forEach((item) => {
			if (!item.subItems?.length) return;
			if (sidebarItemMatches(item, query)) return;
			const hasMatchingChild = item.subItems.some((sub) => sidebarItemMatches(sub, query));
			if (hasMatchingChild) {
				toExpand.add(item.url);
			}
		});
		if (toExpand.size > 0) {
			setExpandedItems((prev) => {
				const hasAll = [...toExpand].every((t) => prev.has(t));
				if (hasAll) return prev;
				return new Set([...prev, ...toExpand]);
			});
		}
	}, [searchQuery, items]);

	// Bulk expand/collapse — the answer to "everything is open and I only care
	// about one section".
	const allSectionsExpanded = useMemo(
		() =>
			filteredSections
				.flatMap((section) => section.items)
				.filter((item) => item.subItems?.length)
				.every((item) => expandedItems.has(item.url)),
		[filteredSections, expandedItems],
	);
	const toggleAllSections = useCallback(() => {
		const sectionKeys = filteredSections
			.flatMap((section) => section.items)
			.filter((item) => item.subItems?.length)
			.map((item) => item.url);
		setExpandedItems((prev) => {
			const allOpen = sectionKeys.every((key) => prev.has(key));
			const next = new Set(prev);
			sectionKeys.forEach((key) => (allOpen ? next.delete(key) : next.add(key)));
			return next;
		});
	}, [filteredSections]);

	// ⌘K / Ctrl+K opens the global command palette (owned by the palette
	// component itself, so the shortcut also works on pages that render
	// without the sidebar). The box below still filters the navigation tree.

	// Flat list of navigable items for keyboard navigation
	const navigableItems = useMemo(() => {
		const result: {
			title: string;
			url: string;
			queryParam?: string;
			isExternal?: boolean;
		}[] = [];
		for (const item of filteredItems) {
			if (item.isExternal) {
				if (item.hasAccess) result.push({ title: item.title, url: item.url, isExternal: true });
				continue;
			}
			const hasSubItems = item.subItems && item.subItems.length > 0;
			if (hasSubItems) {
				// When search is active or parent is expanded, include visible subItems
				if (searchQuery.trim() || expandedItems.has(item.url)) {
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
	}, [filteredItems, expandedItems, searchQuery]);

	const handleSearchKeyDown = useCallback(
		(e: React.KeyboardEvent<HTMLInputElement>) => {
			if (e.key === "ArrowDown") {
				e.preventDefault();
				setFocusedIndex((prev) => Math.min(prev + 1, navigableItems.length - 1));
			} else if (e.key === "ArrowUp") {
				e.preventDefault();
				setFocusedIndex((prev) => Math.max(prev - 1, 0));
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

	// Keyed by URL, not by translated title: switching language must not
	// collapse every section (the titles change, the URLs do not).
	const toggleItem = (key: string) => {
		setExpandedItems((prev) => {
			const next = new Set(prev);
			if (next.has(key)) {
				next.delete(key);
			} else {
				next.add(key);
			}
			return next;
		});
	};

	const isActiveRoute = (url: string) => isNavRouteActive(url, pathname);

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
						<img src={newReleaseImage} alt="celer-route" className="w-full" />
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

	return (
		<Sidebar collapsible="icon" className="border-none bg-transparent">
			<SidebarHeader className="mt-1 ml-2 flex justify-between px-0 group-data-[collapsible=icon]:ml-0 group-data-[collapsible=icon]:h-auto">
				{/* Expanded state: horizontal layout */}
				<div className="flex h-10 w-full items-center justify-between px-1.5 group-data-[collapsible=icon]:hidden">
					<Link to="/workspace/logs" className="group flex items-center gap-2 pl-2">
						{/* max-w caps an unusually wide uploaded logo so it cannot push the
						    collapse button out of the header; object-contain preserves its
						    aspect ratio within that box. */}
						<img className="h-[22px] w-auto max-w-[150px] object-contain" src={logoSrc} alt={logoAlt} width={70} height={70} />
					</Link>
					<button
						onClick={toggleSidebar}
						type="button"
						data-testid="sidebar-collapse-btn"
						className="text-muted-foreground hover:text-foreground hover:bg-sidebar-accent flex h-7 w-7 items-center justify-center rounded-md transition-colors"
						aria-label={t("sidebar.collapse")}
					>
						<PanelLeftClose className="h-4 w-4" />
					</button>
				</div>
				{/* Collapsed state: vertical layout */}
				<div
					className="hidden w-full cursor-pointer flex-col items-center gap-2 py-2 group-data-[collapsible=icon]:flex"
					onClick={toggleSidebar}
				>
					<img className="h-[22px] w-auto object-contain" src={iconSrc} alt={logoAlt} width={22} height={22} style={{ width: 18 }} />
				</div>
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
				<div className="relative">
					<Search className="text-muted-foreground absolute top-1/2 left-2.5 h-3.5 w-3.5 -translate-y-1/2" />
					<input
						ref={searchInputRef}
						type="text"
						aria-label={t("sidebar.searchNav")}
						placeholder={t("sidebar.searchPlaceholder")}
						value={searchQuery}
						onChange={(e) => {
							setSearchQuery(e.target.value);
							setFocusedIndex(-1);
						}}
						onKeyDown={handleSearchKeyDown}
						className="border-input text-foreground placeholder:text-shadow-muted-foreground focus:ring-ring h-8 w-full rounded-sm border bg-transparent pr-14 pl-8 text-sm outline-none focus:bg-transparent"
					/>
					<button
						type="button"
						onClick={openCommandPalette}
						data-testid="sidebar-open-command-palette"
						aria-label={t("commandPalette.open")}
						title={t("commandPalette.open")}
						className="text-muted-foreground hover:text-foreground pointer-events-auto absolute top-1/2 right-2 flex -translate-y-1/2 gap-0.5 text-[10px]"
					>
						<span className="border-border bg-muted rounded-sm px-1 font-mono shadow-sm">⌘</span>
						<span className="border-border bg-muted rounded-sm px-1 font-mono shadow-sm">K</span>
					</button>
				</div>
			</div>
			<SidebarContent className="min-h-0 overflow-hidden pb-4">
				<SidebarGroup className="custom-scrollbar min-h-0 flex-1 overflow-y-auto">
					<SidebarGroupContent>
						{filteredItems.some((item) => item.subItems?.length) && (
							<div className="mb-1 flex justify-end">
								<button
									type="button"
									onClick={toggleAllSections}
									data-testid="sidebar-toggle-all-sections"
									className="text-muted-foreground hover:text-foreground flex items-center gap-1 rounded-sm px-2 py-1 text-[11px] transition-colors"
								>
									{allSectionsExpanded ? <ChevronsDownUp className="h-3 w-3" /> : <ChevronsUpDown className="h-3 w-3" />}
									{allSectionsExpanded ? t("sidebar.collapseAll") : t("sidebar.expandAll")}
								</button>
							</div>
						)}
						<SidebarMenu className="space-y-0.5">
							{filteredSections.map((section) => {
								const highlightedUrl = focusedIndex >= 0 ? navigableItems[focusedIndex]?.url : undefined;
								return (
									<SidebarMenuItem key={section.id} className="list-none p-0">
										<div
											data-testid={`sidebar-section-${section.id}`}
											data-nav-id={section.id}
											data-nav-section-id={section.id}
											className="text-muted-foreground/70 px-2 pt-2 pb-1 text-[11px] font-medium tracking-wide uppercase group-data-[collapsible=icon]:hidden"
										>
											{section.title}
										</div>
										<SidebarMenu className="space-y-0.5">
											{section.items.map((item) => {
												const isActive = isActiveRoute(item.url);
												return (
													<SidebarItemView
														key={item.id}
														item={item}
														isActive={isActive}
														isExternal={item.isExternal ?? false}
														isWebSocketConnected={isWebSocketConnected}
														isExpanded={expandedItems.has(item.url)}
														onToggle={() => toggleItem(item.url)}
														pathname={pathname}
														search={search}
														isSidebarCollapsed={sidebarState === "collapsed"}
														expandSidebar={() => setSidebarOpen(true)}
														highlightedUrl={highlightedUrl}
														onToggleParent={toggleItem}
													/>
												);
											})}
										</SidebarMenu>
									</SidebarMenuItem>
								);
							})}
						</SidebarMenu>
						{searchQuery.trim() && filteredSections.length === 0 && (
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
				<div className="flex flex-col gap-4 px-3 group-data-[collapsible=icon]:px-1">
					<div className="mx-1 group-data-[collapsible=icon]:hidden">
						<PromoCardStack cards={promoCards} onCardsEmpty={handleCardsEmpty} onDismiss={handlePromoDismiss} />
					</div>
					<div className="flex flex-row">
						<div className="mx-auto flex flex-row gap-4 group-data-[collapsible=icon]:flex-col group-data-[collapsible=icon]:gap-2">
							{sidebarState !== "collapsed" &&
								externalLinks.map((item, index) => (
									<a
										key={index}
										href={item.url}
										target="_blank"
										rel="noopener noreferrer"
										className="group flex w-full items-center justify-between"
										title={t(item.title)}
									>
										<div className="flex items-center space-x-3">
											<item.icon className="hover:text-primary text-muted-foreground h-5 w-5" size={22} weight="regular" />
										</div>
									</a>
								))}
							<NotificationBell audience="admin" testIdPrefix="admin-notification" />
							<ThemeToggle />
							<LanguageSwitcher />
							{isAuthEnabled ? (
								<div>
									<button
										className="hover:text-primary text-muted-foreground flex cursor-pointer items-center space-x-3 p-0.5"
										onClick={handleLogout}
										type="button"
										aria-label={t("sidebar.logout")}
									>
										<LogOut className="hover:text-primary text-muted-foreground h-4 w-4" size={20} strokeWidth={2} />
									</button>
								</div>
							) : null}
							<div className="hidden w-full cursor-pointer flex-col items-center group-data-[collapsible=icon]:flex">
								<button
									onClick={toggleSidebar}
									type="button"
									data-testid="sidebar-expand-btn"
									className="text-muted-foreground hover:text-foreground hover:bg-sidebar-accent flex cursor-pointer items-center justify-center rounded-md transition-colors"
									aria-label={t("sidebar.expand")}
								>
									<PanelLeftOpen className="h-4 w-4" />
								</button>
							</div>
						</div>
					</div>
					<div className="mx-auto flex flex-col items-center gap-1 group-data-[collapsible=icon]:hidden">
						<div className="font-mono text-xs">
							{version ?? ""}
							{process.env.BUILD_TIME && (
								<span className="text-muted-foreground ml-1">
									·{" "}
									{new Date(process.env.BUILD_TIME)
										.toLocaleTimeString("en-US", { hour: "2-digit", minute: "2-digit", hour12: false })
										.replace(":", "")}
								</span>
							)}
						</div>
					</div>
				</div>
			</SidebarContent>
		</Sidebar>
	);
}