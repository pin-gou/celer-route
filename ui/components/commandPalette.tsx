import { useEffect, useMemo, useState } from "react";
import { useTranslation } from "react-i18next";
import { useNavigate } from "@tanstack/react-router";
import { CommandDialog, CommandEmpty, CommandGroup, CommandInput, CommandItem, CommandList } from "@/components/ui/command";
import { useNavItems } from "@/hooks/useNavItems";
import { COMMAND_PALETTE_OPEN_EVENT } from "@/lib/navigation/commandPalette";
import { matchesText, normalizeSearchText, sidebarItemMatches } from "@/lib/navigation/search";
import { getSidebarItemHref, type SidebarItem } from "@/lib/navigation/types";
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

type NavEntry = PaletteEntry & {
	/** The tree entry this row was built from — matching uses the same
	 *  fields (title, description, aliases) the sidebar matches on. */
	item: SidebarItem;
};

/** Keep test ids free of characters that are awkward in selectors. */
const testIdSafe = (value: string) => value.replace(/[^a-zA-Z0-9]+/g, "-");

/**
 * Global command palette (⌘K / Ctrl+K).
 *
 * "Find" no longer lives only in the navigation tree: the palette searches
 * pages *and* the objects an operator actually looks for — providers, keys,
 * virtual keys, routing rules, plugins and recent requests — and jumps
 * straight to them.
 *
 * Everything is filtered client-side with the same matcher the sidebar uses
 * (see `@/lib/navigation/search`), so "价格" finds the model settings page in
 * both surfaces.
 */
export default function CommandPalette() {
	const { t } = useTranslation("common");
	const [open, setOpen] = useState(false);
	const [query, setQuery] = useState("");
	const navigate = useNavigate();
	const { accessibleSections } = useNavItems();

	// ── Permissions ────────────────────────────────────────────────────────
	// Entries the user may not open are not listed at all: a palette that
	// offers a page and then refuses it is worse than one that stays quiet.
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

	// The sidebar's "⌘K" affordance asks for the palette over an event, since
	// it lives in a different component.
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

	// ── Navigation entries ─────────────────────────────────────────────────
	const navEntries = useMemo<NavEntry[]>(() => {
		const entries: NavEntry[] = [];
		// Parent rows whose own URL is only a redirect into one of their children
		// are not added as a separate palette entry (the child is the destination).
		const redirectOnlyParentUrls = new Set(["/workspace/config"]);
		const push = (item: SidebarItem, href: string, kind: "section" | "page") => {
			entries.push({
				// Stable registry id + kind (not the translated title or URL):
				// a parent landing and a child can legitimately share a URL.
				id: `nav-${kind}:${item.id}`,
				label: item.title,
				item,
				onSelect: () => {
					if (item.isExternal) {
						window.open(item.url, "_blank", "noopener,noreferrer");
					} else {
						navigate({ to: href as string });
					}
				},
			});
		};

		for (const section of accessibleSections) {
			for (const item of section.items) {
				if (item.hasAccess === false) continue;
				const subItems = (item.subItems ?? []).filter((sub) => sub.hasAccess !== false);
				if (subItems.length > 0) {
					const href = getSidebarItemHref(item);
					const childHrefs = new Set(subItems.map((sub) => getSidebarItemHref(sub)));
					// Add the parent landing only when it is its own page and not
					// the same destination as one of its children (no duplicates).
					if (!redirectOnlyParentUrls.has(item.url) && !childHrefs.has(href)) {
						push(item, href, "section");
					}
					for (const sub of subItems) {
						push(sub, getSidebarItemHref(sub), "page");
					}
					continue;
				}
				push(item, getSidebarItemHref(item), "page");
			}
		}
		return entries;
	}, [accessibleSections, navigate]);

	const filteredNavEntries = useMemo(() => {
		if (!normalizedQuery) return navEntries;
		return navEntries.filter((entry) => sidebarItemMatches(entry.item, normalizedQuery));
	}, [navEntries, normalizedQuery]);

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

	const groups = [
		{ key: "navigation", heading: t("commandPalette.groups.navigation"), entries: filteredNavEntries },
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
				{groups.map((group) => (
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