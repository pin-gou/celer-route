import { useMemo } from "react";
import { useTranslation } from "react-i18next";
import { RbacOperation, RbacResource, useRbac } from "@/lib/rbac";
import { useGetCoreConfigQuery } from "@/lib/store";
import {
	buildNavAccessContext,
	NAV_SECTIONS,
	resolveNavRegistry,
	resolvePersonalNavItems,
	resolvePersonalNavSection,
} from "@/lib/navigation/registry";
import type { SidebarItem, SidebarSection } from "@/lib/navigation/types";

/**
 * MCP icon — re-exported here for older imports (`@/hooks/useNavItems`).
 * The canonical definition lives in `@/lib/navigation/icons`.
 */
export { MCPIcon } from "@/lib/navigation/icons";

export interface UseNavItemsResult {
	/** Flat list of every top-level item across all sections (raw, including hidden/denied). */
	items: SidebarItem[];
	/** Navigable subset of `items` (hidden/role-hidden removed, empty parents dropped). */
	accessibleItems: SidebarItem[];
	/** All top-level sections, each with resolved items (including hidden/denied). */
	sections: SidebarSection[];
	/** Navigable sections (empty sections and hidden/role-hidden items removed). */
	accessibleSections: SidebarSection[];
	/** Personal-account entries surfaced in the sidebar account menu. */
	personalItems: SidebarItem[];
	/** Personal section metadata (title/aliases) shared by search + palette. */
	personalSection: SidebarSection;
}

/**
 * The application's navigation tree, resolved from the single registry in
 * `@/lib/navigation/registry`.
 *
 * Dynamic inputs (RBAC hooks, `coreConfig.admin_access.permissions`,
 * `is_db_connected`) are evaluated here; the registry itself is declarative.
 * The sidebar, sidebar search and global command palette all consume this hook
 * so they describe the same pages, sections, words and permissions.
 */
export function useNavItems(): UseNavItemsResult {
	const { t } = useTranslation("common");

	const hasLogsAccess = useRbac(RbacResource.Logs, RbacOperation.View);
	const hasDashboardAccess = useRbac(RbacResource.Dashboard, RbacOperation.View);
	const hasModelProvidersAccess = useRbac(RbacResource.ModelProvider, RbacOperation.View);
	const hasPluginsAccess = useRbac(RbacResource.Plugins, RbacOperation.View);
	const hasRoutingRulesAccess = useRbac(RbacResource.RoutingRules, RbacOperation.View);
	const hasSettingsAccess = useRbac(RbacResource.Settings, RbacOperation.View);
	const hasGovernanceAccess = useRbac(RbacResource.Governance, RbacOperation.View);
	const hasVirtualKeysAccess = useRbac(RbacResource.VirtualKeys, RbacOperation.View);
	const hasMcpGatewayAccess = useRbac(RbacResource.MCPGateway, RbacOperation.View);
	const hasMcpLogsAccess = useRbac(RbacResource.MCPLogs, RbacOperation.View);
	const hasObservabilityAccess = useRbac(RbacResource.Observability, RbacOperation.View);
	const hasPromptRepositoryAccess = useRbac(RbacResource.PromptRepository, RbacOperation.View);
	const hasSkillsRepositoryAccess = useRbac(RbacResource.SkillsRepository, RbacOperation.View);

	const { data: coreConfig } = useGetCoreConfigQuery({});
	const isDbConnected = coreConfig?.is_db_connected ?? false;
	const adminPermissions = coreConfig?.admin_access?.permissions;

	const accessContext = useMemo(
		() =>
			buildNavAccessContext({
				logs: hasLogsAccess,
				dashboard: hasDashboardAccess,
				modelProviders: hasModelProvidersAccess,
				plugins: hasPluginsAccess,
				routingRules: hasRoutingRulesAccess,
				settings: hasSettingsAccess,
				governance: hasGovernanceAccess,
				virtualKeys: hasVirtualKeysAccess,
				mcpGateway: hasMcpGatewayAccess,
				mcpLogs: hasMcpLogsAccess,
				observability: hasObservabilityAccess,
				promptRepository: hasPromptRepositoryAccess,
				skillsRepository: hasSkillsRepositoryAccess,
				isDbConnected,
				adminPermissions,
			}),
		[
			hasLogsAccess,
			hasDashboardAccess,
			hasModelProvidersAccess,
			hasPluginsAccess,
			hasRoutingRulesAccess,
			hasSettingsAccess,
			hasGovernanceAccess,
			hasVirtualKeysAccess,
			hasMcpGatewayAccess,
			hasMcpLogsAccess,
			hasObservabilityAccess,
			hasPromptRepositoryAccess,
			hasSkillsRepositoryAccess,
			isDbConnected,
			// Use a primitive join so a fresh permission array identity doesn't
			// recompute the tree on every render.
			adminPermissions?.join(",") ?? "",
		],
	);

	const resolved = useMemo(() => resolveNavRegistry(NAV_SECTIONS, accessContext, t), [accessContext, t]);
	const personalItems = useMemo(() => resolvePersonalNavItems(accessContext, t), [accessContext, t]);
	const personalSection = useMemo(() => resolvePersonalNavSection(accessContext, t), [accessContext, t]);

	return {
		items: resolved.items,
		accessibleItems: resolved.accessibleItems,
		sections: resolved.sections,
		accessibleSections: resolved.accessibleSections,
		personalItems,
		personalSection,
	};
}