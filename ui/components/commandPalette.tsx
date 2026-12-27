import { useEffect, useMemo, useState } from "react";
import { useTranslation } from "react-i18next";
import { useNavigate } from "@tanstack/react-router";
import { Lock, Pin, PinOff } from "lucide-react";
import { CommandDialog, CommandEmpty, CommandGroup, CommandInput, CommandItem, CommandList } from "@/components/ui/command";
import { useNavLocalPrefs } from "@/hooks/useNavLocalPrefs";
import { useNavItems } from "@/hooks/useNavItems";
import { COMMAND_PALETTE_OPEN_EVENT } from "@/lib/navigation/commandPalette";
import { MAX_PINNED_NAV_ITEMS, MAX_RECENT_NAV_ITEMS } from "@/lib/navigation/localNavPrefs";
import { PERSONAL_NAV_SECTION_DEF } from "@/lib/navigation/registry";
import {
	buildNavSearchEntries,
	groupNavSearchEntries,
	matchesText,
	normalizeSearchText,
	searchNavEntries,
	type NavSearchEntry,
} from "@/lib/navigation/search";
import { RbacOperation, RbacResource, useRbac } from "@/lib/rbac";
import { useGetAllKeysQuery, useGetLogsQuery, useGetPluginsQuery, useGetProvidersQuery, useGetVirtualKeysQuery } from "@/lib/store";
import { useGetRoutingRulesQuery } from "@/lib/store/apis/routingRulesApi";

type PaletteEntry = {
	/** Stable identity — also the cmdk item value. */
	id: string;
	label: string;
	/** Secondary text shown on the right (provider, model count, status…). */
	hint?: string;
	/** What to do when the entry is picked. */
	onSelect: () => void;
};

/** Keep test ids free of characters that are awkward in selectors. */
const testIdSafe = (value: string) => value.replace(/[^a-zA-Z0-9]+/g, "-");

type NavQuickGroupKey = "pinned" | "recent";

function PalettePinButton({
	itemId,
	isPinned,
	onToggle,
	testId,
	label,
}: {
	itemId: string;
	isPinned: boolean;
	onToggle: (itemId: string) => void;
	testId: string;
	label: string;
}) {
	const Icon = isPinned ? PinOff : Pin;
	const toggle = (event: { preventDefault: () => void; stopPropagation: () => void }) => {
		event.preventDefault();
		event.stopPropagation();
		onToggle(itemId);
	};
	return (
		<button
			type="button"
			data-testid={testId}
			data-pin-id={itemId}
			aria-label={label}
			title={label}
			aria-pressed={isPinned}
			onPointerDown={(event) => {
				event.preventDefault();
				event.stopPropagation();
			}}
			onMouseDown={(event) => {
				event.preventDefault();
				event.stopPropagation();
			}}
			onClick={(event) => toggle(event)}
			onKeyDown={(event) => {
				event.stopPropagation();
				if (event.key === "Enter" || event.key === " ") {
					event.preventDefault();
					onToggle(itemId);
				}
			}}
			className="text-muted-foreground hover:text-foreground focus-visible:ring-ring flex h-6 w-6 shrink-0 items-center justify-center rounded-sm focus-visible:ring-2 focus-visible:outline-none"
		>
			<Icon className="h-3.5 w-3.5" />
		</button>
	);
}

/**
 * Global command palette (⌘K / Ctrl+K).
 *
 * "Find" searches pages *and* the objects an operator actually looks for —
 * providers, keys, virtual keys, routing rules, plugins and recent requests —
 * and jumps straight to them.
 *
 * Navigation rows are derived from the shared registry/search module used by
 * the sidebar, grouped by registry section, and support pinned/recent quick
 * groups (local-only, never persisted with query/hash/tokens). Matching rows
 * the principal cannot open are shown locked after accessible rows; clicks do
 * nothing and the row is disabled.
 */
export default function CommandPalette() {
	const { t } = useTranslation("common");
	const [open, setOpen] = useState(false);
	const [query, setQuery] = useState("");
	const navigate = useNavigate();
	const nav = useNavItems();
	const sections = nav.sections ?? nav.accessibleSections ?? [];
	const personalItems = nav.personalItems ?? [];
	const personalSection = nav.personalSection;
	const { prefs, isPinned, togglePinned } = useNavLocalPrefs();

	// ── Permissions ────────────────────────────────────────────────────────
	const hasProviderAccess = useRbac(RbacResource.ModelProvider, RbacOperation.View);
	const hasKeyAccess = useRbac(RbacResource.APIKeys, RbacOperation.View);
	const hasVirtualKeyAccess = useRbac(RbacResource.VirtualKeys, RbacOperation.View);
	const hasRoutingRuleAccess = useRbac(RbacResource.RoutingRules, RbacOperation.View);
	const hasPluginAccess = useRbac(RbacResource.Plugins, RbacOperation.View);
	const hasLogAccess = useRbac(RbacResource.Logs, RbacOperation.View);

	// ── Data sources ───────────────────────────────────────────────────────
	// Nothing is fetched until the palette is actually opened.
	const { data: providers } = useGetProvidersQuery(undefined, { skip: !open || !hasProviderAccess });
	const { data: keys } = useGetAllKeysQuery(undefined, { skip: !open || !hasKeyAccess });
	const { data: virtualKeysData } = useGetVirtualKeysQuery({ limit: 100 }, { skip: !open || !hasVirtualKeyAccess });
	const { data: routingRulesData } = useGetRoutingRulesQuery({ limit: 100 }, { skip: !open || !hasRoutingRuleAccess });
	const { data: plugins } = useGetPluginsQuery(undefined, { skip: !open || !hasPluginAccess });
	const { data: logsData } = useGetLogsQuery(
		{
			filters: { period: "24h" },
			pagination: { limit: 10, offset: 0, sort_by: "timestamp", order: "desc" },
		},
		{ skip: !open || !hasLogAccess },
	);

	// ── Shortcut ───────────────────────────────────────────────────────────
	useEffect(() => {
		const handleKeyDown = (event: KeyboardEvent) => {
			if (event.key === "k" && (event.metaKey || event.ctrlKey)) {
				event.preventDefault();
				setOpen((prev) => !prev);
			}
		};
		window.addEventListener("keydown", handleKeyDown);
		return () => window.removeEventListener("keydown", handleKeyDown);
	}, []);

	// The sidebar's shortcut affordance asks for the palette over an event,
	// since it lives in a different component.
	useEffect(() => {
		const handleOpen = () => setOpen(true);
		window.addEventListener(COMMAND_PALETTE_OPEN_EVENT, handleOpen);
		return () => window.removeEventListener(COMMAND_PALETTE_OPEN_EVENT, handleOpen);
	}, []);

	// A fresh palette should not carry the previous query over.
	useEffect(() => {
		if (!open) setQuery("");
	}, [open]);

	const normalizedQuery = normalizeSearchText(query);
	const hasQuery = normalizedQuery.length > 0;

	// ── Navigation catalog ─────────────────────────────────────────────────
	const catalogEntries = useMemo(
		() =>
			buildNavSearchEntries({
				sections,
				personalItems,
				personalSection,
				personalTitle: t("nav.sections.personal"),
				personalAliases: PERSONAL_NAV_SECTION_DEF.aliases,
			}),
		[sections, personalItems, personalSection, t],
	);

	const authorizedEntryById = useMemo(() => {
		const map = new Map<string, NavSearchEntry>();
		for (const entry of catalogEntries) {
			if (!entry.locked && !map.has(entry.itemId)) map.set(entry.itemId, entry);
		}
		return map;
	}, [catalogEntries]);

	const navResults = useMemo(() => searchNavEntries(catalogEntries, query), [catalogEntries, query]);
	const navGroups = useMemo(() => groupNavSearchEntries(navResults), [navResults]);

	const pinnedEntries = useMemo(() => {
		if (hasQuery) return [];
		const result: NavSearchEntry[] = [];
		const seen = new Set<string>();
		for (const id of prefs.pinned) {
			if (seen.has(id)) continue;
			const entry = authorizedEntryById.get(id);
			if (!entry) continue;
			seen.add(id);
			result.push(entry);
			if (result.length >= MAX_PINNED_NAV_ITEMS) break;
		}
		return result;
	}, [hasQuery, prefs.pinned, authorizedEntryById]);

	const recentEntries = useMemo(() => {
		if (hasQuery) return [];
		const result: NavSearchEntry[] = [];
		const seen = new Set<string>();
		for (const item of prefs.recent) {
			if (seen.has(item.id)) continue;
			const entry = authorizedEntryById.get(item.id);
			if (!entry) continue;
			seen.add(item.id);
			result.push(entry);
			if (result.length >= MAX_RECENT_NAV_ITEMS) break;
		}
		return result;
	}, [hasQuery, prefs.recent, authorizedEntryById]);

	// ── Entity entries ────────────────────────────────────────────────────
	const providerEntries = useMemo<PaletteEntry[]>(() => {
		if (!hasProviderAccess) return [];
		return (providers ?? []).map((provider) => ({
			id: `provider:${provider.name}`,
			label: provider.name,
			hint: provider.models_count !== undefined ? t("commandPalette.hints.models", { count: provider.models_count }) : undefined,
			onSelect: () => navigate({ to: "/workspace/providers/$id", params: { id: provider.name } }),
		}));
	}, [providers, hasProviderAccess, navigate, t]);

	const keyEntries = useMemo<PaletteEntry[]>(() => {
		if (!hasKeyAccess) return [];
		return (keys ?? []).map((key) => ({
			id: `key:${key.key_id}`,
			label: key.name,
			hint: key.provider,
			onSelect: () => navigate({ to: "/workspace/providers/$id", params: { id: key.provider } }),
		}));
	}, [keys, hasKeyAccess, navigate]);

	const virtualKeyEntries = useMemo<PaletteEntry[]>(() => {
		if (!hasVirtualKeyAccess) return [];
		return (virtualKeysData?.virtual_keys ?? []).map((virtualKey) => ({
			id: `vk:${virtualKey.id}`,
			label: virtualKey.name,
			onSelect: () => navigate({ to: "/workspace/config/api-keys" }),
		}));
	}, [virtualKeysData, hasVirtualKeyAccess, navigate]);

	const routingRuleEntries = useMemo<PaletteEntry[]>(() => {
		if (!hasRoutingRuleAccess) return [];
		return (routingRulesData?.rules ?? []).map((rule) => ({
			id: `rule:${rule.id}`,
			label: rule.name,
			hint: rule.enabled ? t("commandPalette.hints.enabled") : t("commandPalette.hints.disabled"),
			onSelect: () => navigate({ to: "/workspace/routing-rules" }),
		}));
	}, [routingRulesData, hasRoutingRuleAccess, navigate, t]);

	const pluginEntries = useMemo<PaletteEntry[]>(() => {
		if (!hasPluginAccess) return [];
		return (plugins ?? []).map((plugin) => ({
			id: `plugin:${plugin.name}`,
			label: plugin.name,
			hint: plugin.enabled ? t("commandPalette.hints.enabled") : t("commandPalette.hints.disabled"),
			onSelect: () => navigate({ to: "/workspace/plugins" }),
		}));
	}, [plugins, hasPluginAccess, navigate, t]);

	const logEntries = useMemo<PaletteEntry[]>(() => {
		if (!hasLogAccess) return [];
		return (logsData?.logs ?? []).map((log) => ({
			id: `log:${log.id}`,
			label: log.model || log.id,
			hint: `${log.provider} · ${log.status}`,
			onSelect: () => navigate({ to: "/workspace/logs/$id", params: { id: log.id } }),
		}));
	}, [logsData, hasLogAccess, navigate]);

	const filteredProviders = filterByQuery(providerEntries, normalizedQuery, (entry) => [entry.label, entry.hint]);
	const filteredKeys = filterByQuery(keyEntries, normalizedQuery, (entry) => [entry.label, entry.hint]);
	const filteredVirtualKeys = filterByQuery(virtualKeyEntries, normalizedQuery, (entry) => [entry.label]);
	const filteredRoutingRules = filterByQuery(routingRuleEntries, normalizedQuery, (entry) => [entry.label, entry.hint]);
	const filteredPlugins = filterByQuery(pluginEntries, normalizedQuery, (entry) => [entry.label, entry.hint]);
	const filteredLogs = filterByQuery(logEntries, normalizedQuery, (entry) => [entry.label, entry.hint, entry.id.replace(/^log:/, "")]);

	const entityGroups = [
		{ key: "providers", heading: t("commandPalette.groups.providers"), entries: filteredProviders },
		{ key: "keys", heading: t("commandPalette.groups.keys"), entries: filteredKeys },
		{ key: "virtualKeys", heading: t("commandPalette.groups.virtualKeys"), entries: filteredVirtualKeys },
		{ key: "routingRules", heading: t("commandPalette.groups.routingRules"), entries: filteredRoutingRules },
		{ key: "plugins", heading: t("commandPalette.groups.plugins"), entries: filteredPlugins },
		{ key: "logs", heading: t("commandPalette.groups.logs"), entries: filteredLogs },
	].filter((group) => group.entries.length > 0);

	const handleSelect = (entry: PaletteEntry) => {
		entry.onSelect();
		setOpen(false);
	};

	const handleSelectNav = (entry: NavSearchEntry) => {
		if (entry.locked) return;
		if (entry.item.isExternal) {
			window.open(entry.item.url, "_blank", "noopener,noreferrer");
		} else {
			navigate({ to: entry.href as string });
		}
		setOpen(false);
	};

	const pinLabelFor = (itemId: string) => (isPinned(itemId) ? t("sidebar.unpin") : t("sidebar.pin"));

	const renderNavItem = (entry: NavSearchEntry, groupKey: NavQuickGroupKey | "nav") => {
		const pinned = isPinned(entry.itemId);
		const premiumTestId = `command-palette-item-${testIdSafe(entry.id)}`;
		const quickPrefix = groupKey === "pinned" ? "pinned" : groupKey === "recent" ? "recent" : undefined;
		const itemTestId = quickPrefix ? `command-palette-item-${quickPrefix}-${testIdSafe(entry.id)}` : premiumTestId;
		const value = quickPrefix ? `${quickPrefix}:${entry.id}` : entry.id;
		const pinTestId = quickPrefix
			? `command-palette-pin-${quickPrefix}-${testIdSafe(entry.itemId)}`
			: `command-palette-pin-${testIdSafe(entry.itemId)}`;
		const Icon = entry.item.icon;
		return (
			<CommandItem
				key={value}
				value={value}
				disabled={entry.locked}
				onSelect={() => handleSelectNav(entry)}
				data-testid={itemTestId}
				data-nav-id={entry.itemId}
				data-nav-locked={entry.locked ? "true" : undefined}
				aria-disabled={entry.locked ? "true" : undefined}
				className="justify-between gap-2"
			>
				<span className="flex min-w-0 flex-1 items-center gap-2">
					{Icon ? <Icon className={`h-4 w-4 shrink-0 ${entry.locked ? "text-muted-foreground" : ""}`} /> : null}
					<span className={`truncate ${entry.locked ? "opacity-60" : ""}`}>{entry.item.title}</span>
				</span>
				{entry.locked ? (
					<span className="text-muted-foreground ml-2 flex shrink-0 items-center gap-1 text-xs">
						<Lock className="h-3.5 w-3.5" />
						{t("commandPalette.noAccess")}
					</span>
				) : (
					<PalettePinButton
						itemId={entry.itemId}
						isPinned={pinned}
						onToggle={togglePinned}
						testId={pinTestId}
						label={pinLabelFor(entry.itemId)}
					/>
				)}
			</CommandItem>
		);
	};

	const renderNavGroup = (
		groupKey: string,
		heading: string,
		testId: string,
		entries: NavSearchEntry[],
		locked: boolean,
		quick?: NavQuickGroupKey,
	) => (
		<CommandGroup key={groupKey} heading={heading} data-testid={testId} data-nav-group-locked={locked ? "true" : undefined}>
			{entries.map((entry) => renderNavItem(entry, quick ?? "nav"))}
		</CommandGroup>
	);

	return (
		<CommandDialog
			open={open}
			onOpenChange={setOpen}
			title={t("commandPalette.title")}
			description={t("commandPalette.description")}
			contentProps={{ "data-testid": "command-palette", className: "[&_[data-slot=command]]:p-0" }}
			// Filtering happens here, not in cmdk: the sidebar's matcher is the
			// reference implementation, and cmdk's fuzzy scorer would rank (and
			// hide) results differently. It has to be set on the dialog's own
			// Command root — a nested one would register a second item store and
			// render the items blank.
			commandProps={{ shouldFilter: false }}
		>
			<CommandInput
				value={query}
				onValueChange={setQuery}
				placeholder={t("commandPalette.placeholder")}
				aria-label={t("commandPalette.placeholder")}
				data-testid="command-palette-input"
			/>
			<CommandList data-testid="command-palette-list">
				<CommandEmpty data-testid="command-palette-empty">{t("commandPalette.empty")}</CommandEmpty>
				{pinnedEntries.length > 0 &&
					renderNavGroup("pinned", t("commandPalette.groups.pinned"), "command-palette-group-pinned", pinnedEntries, false, "pinned")}
				{recentEntries.length > 0 &&
					renderNavGroup("recent", t("commandPalette.groups.recent"), "command-palette-group-recent", recentEntries, false, "recent")}
				{navGroups.map((group) =>
					renderNavGroup(
						`nav-${group.sectionId}-${group.locked ? "locked" : "open"}`,
						group.sectionTitle,
						`command-palette-group-nav-${group.sectionId}${group.locked ? "-locked" : ""}`,
						group.entries,
						group.locked,
					),
				)}
				{entityGroups.map((group) => (
					<CommandGroup key={group.key} heading={group.heading} data-testid={`command-palette-group-${group.key}`}>
						{group.entries.map((entry) => (
							<CommandItem
								key={entry.id}
								value={entry.id}
								onSelect={() => handleSelect(entry)}
								data-testid={`command-palette-item-${testIdSafe(entry.id)}`}
								className="justify-between"
							>
								<span className="truncate">{entry.label}</span>
								{entry.hint && <span className="text-muted-foreground ml-3 shrink-0 text-xs">{entry.hint}</span>}
							</CommandItem>
						))}
					</CommandGroup>
				))}
			</CommandList>
			<div className="text-muted-foreground mt-auto border-t px-3 py-2 text-[11px]" data-testid="command-palette-footer">
				{t("commandPalette.hint")}
			</div>
		</CommandDialog>
	);
}

/** Case-insensitive substring match over the fields an entity is found by. */
function filterByQuery(entries: PaletteEntry[], query: string, fields: (entry: PaletteEntry) => (string | undefined)[]): PaletteEntry[] {
	if (!query) return entries;
	return entries.filter((entry) => matchesText(query, ...fields(entry)));
}