import { useMemo } from "react";
import { useTranslation } from "react-i18next";
import {
	BarChart3,
	BellRing,
	BookOpenText,
	BoxIcon,
	Boxes,
	Building2,
	ChartColumnBig,
	ClipboardCheck,
	ClipboardList,
	ChevronsLeftRightEllipsis,
	Coins,
	Database,
	Flag,
	FlaskConical,
	FolderGit,
	Gauge,
	GitCompareArrows,
	History,
	Home as HomeIcon,
	KeyRound,
	Landmark,
	LayoutGrid,
	Logs,
	MonitorCog,
	Network,
	Plug,
	Puzzle,
	ScrollText,
	Settings,
	Settings2Icon,
	ShieldCheck,
	Telescope,
	Terminal,
	TrendingDown,
	UserCog,
	Users,
	Webhook,
} from "lucide-react";
import { RbacOperation, RbacResource, useRbac } from "@/lib/rbac";
import { useGetCoreConfigQuery } from "@/lib/store";
import type { SidebarItem } from "@/lib/navigation/types";

/**
 * MCP icon — the MCP gateway surfaces are branded with the protocol's own
 * glyph rather than a generic box.
 */
export const MCPIcon = ({ className }: { className?: string }) => (
	<svg
		className={className}
		fill="currentColor"
		fillRule="evenodd"
		height="1em"
		style={{ flex: "none", lineHeight: 1 }}
		viewBox="0 0 24 24"
		width="1em"
		xmlns="http://www.w3.org/2000/svg"
		aria-label="MCP clients icon"
	>
		<title>MCP clients icon</title>
		<path d="M15.688 2.343a2.588 2.588 0 00-3.61 0l-9.626 9.44a.863.863 0 01-1.203 0 .823.823 0 010-1.18l9.626-9.44a4.313 4.313 0 016.016 0 4.116 4.116 0 011.204 3.54 4.3 4.3 0 013.609 1.18l.05.05a4.115 4.115 0 010 5.9l-8.706 8.537a.274.274 0 000 .393l1.788 1.754a.823.823 0 010 1.18.863.863 0 01-1.203 0l-1.788-1.753a1.92 1.92 0 010-2.754l8.706-8.538a2.47 2.47 0 000-3.54l-.05-.049a2.588 2.588 0 00-3.607-.003l-7.172 7.034-.002.002-.098.097a.863.863 0 01-1.204 0l7.273-7.133a2.47 2.47 0 00-.003-3.537z" />
		<path d="M14.485 4.703a.823.823 0 000-1.18.863.863 0 00-1.204 0l-7.119 6.982a4.115 4.115 0 000 5.9 4.314 4.314 0 006.016 0l7.12-6.982a.823.823 0 000-1.18l-7.119 6.982a2.588 2.588 0 01-3.61 0 2.47 2.47 0 010-3.54l7.12-6.982z" />
	</svg>
);

/**
 * The application's navigation tree.
 *
 * One source of truth for the sidebar *and* the global command palette: the
 * two surfaces must not disagree about what pages exist, what they are called
 * and who may open them.
 *
 * `items` is the raw tree (including not-yet-shipped surfaces); `accessibleItems`
 * is what is actually navigable — hidden entries removed, and every parent
 * reduced to the sub-items that really exist.
 */
export function useNavItems() {
	const { t } = useTranslation("common");

	const hasLogsAccess = useRbac(RbacResource.Logs, RbacOperation.View);
	const hasDashboardAccess = useRbac(RbacResource.Dashboard, RbacOperation.View);
	const hasModelProvidersAccess = useRbac(RbacResource.ModelProvider, RbacOperation.View);
	const hasPluginsAccess = useRbac(RbacResource.Plugins, RbacOperation.View);
	const hasRoutingRulesAccess = useRbac(RbacResource.RoutingRules, RbacOperation.View);
	const hasSettingsAccess = useRbac(RbacResource.Settings, RbacOperation.View);
	const hasGovernanceAccess = useRbac(RbacResource.Governance, RbacOperation.View);
	const hasVirtualKeysAccess = useRbac(RbacResource.VirtualKeys, RbacOperation.View);

	const { data: coreConfig } = useGetCoreConfigQuery({});
	const isDbConnected = coreConfig?.is_db_connected ?? false;
	// Role-based navigation hiding (experience only; backend RBAC is
	// authoritative). When admin_access is absent (older payloads / tests)
	// every permission check falls back to allowed so existing RBAC behavior
	// is preserved.
	const adminPermissions = coreConfig?.admin_access?.permissions;
	const adminPermissionsKey = adminPermissions?.join(",") ?? "";
	const hasDomain = (domain: string) => !adminPermissions || adminPermissions.includes(`${domain}:read`);
	const canInfrastructure = hasDomain("infrastructure");
	const canGovernance = hasDomain("governance");
	const canUsers = hasDomain("users");
	const canFinance = hasDomain("finance");
	const canObservability = hasDomain("observability");
	const canAlerting = hasDomain("alerting");
	const canSecurity = hasDomain("security");
	const canAudit = hasDomain("audit");
	const canAdminUsers = hasDomain("admin-users");

	const items: SidebarItem[] = useMemo(
		() => [
			{
				title: t("nav.overview"),
				url: "/workspace/home",
				icon: HomeIcon,
				description: "Home",
				hasAccess: true,
			},
			{
				title: t("nav.setup"),
				url: "/workspace/providers",
				icon: BoxIcon,
				description: "Configure models",
				hasAccess: true,
				subItems: [
					{
						title: t("nav.modelProviders"),
						url: "/workspace/providers",
						icon: Boxes,
						description: "Configure models",
						hasAccess: hasModelProvidersAccess && canInfrastructure,
						roleHidden: !canInfrastructure,
					},
					{
						title: t("nav.modelCatalog"),
						url: "/workspace/model-catalog",
						icon: LayoutGrid,
						description: "Overview of providers, keys, and usage",
						hasAccess: hasModelProvidersAccess && canInfrastructure,
						roleHidden: !canInfrastructure,
					},
					{
						title: t("nav.agentSetup"),
						url: "/workspace/agent-setup",
						icon: Terminal,
						description: "Connect an AI client",
						hasAccess: hasModelProvidersAccess && canInfrastructure,
						roleHidden: !canInfrastructure,
					},
				],
			},
			{
				title: t("nav.governance"),
				url: "/workspace/routing-rules",
				icon: Network,
				description: "Route configuration",
				hasAccess: true,
				subItems: [
					{
						title: t("nav.routingRules"),
						url: "/workspace/routing-rules",
						icon: Network,
						description: "Intelligent routing rules",
						hasAccess: hasRoutingRulesAccess && canInfrastructure,
						roleHidden: !canInfrastructure,
					},
					{
						title: t("nav.complexityRouter"),
						url: "/workspace/complexity-router",
						icon: GitCompareArrows,
						description: "Complexity tier routing",
						hasAccess: hasRoutingRulesAccess && canInfrastructure,
						roleHidden: !canInfrastructure,
					},
				],
			},
			{
				title: t("nav.observability"),
				url: "/workspace/logs",
				icon: Telescope,
				description: "Request logs & monitoring",
				hasAccess: hasLogsAccess && canObservability,
				roleHidden: !canObservability,
				subItems: [
					{
						title: t("nav.dashboard"),
						url: "/workspace/dashboard",
						icon: ChartColumnBig,
						description: "Dashboard incl. team & member rankings",
						hasAccess: hasDashboardAccess && canObservability,
						roleHidden: !canObservability,
					},
					{
						title: t("nav.reports"),
						url: "/workspace/reports",
						icon: BarChart3,
						description: "Cost reconciliation & price drift reports",
						hasAccess: isDbConnected ? hasSettingsAccess && canFinance : false,
						roleHidden: !canFinance,
						subItems: [
							{
								title: t("nav.reportsCost"),
								url: "/workspace/reports/cost",
								icon: Coins,
								description: "Cost allocation by team / member / key / provider",
								hasAccess: isDbConnected ? hasSettingsAccess && canFinance : false,
								roleHidden: !canFinance,
							},
							{
								title: t("nav.reportsCacheSavings"),
								url: "/workspace/reports/cache-savings",
								icon: Database,
								description: "Semantic cache hit savings",
								hasAccess: isDbConnected ? hasSettingsAccess && canFinance : false,
								roleHidden: !canFinance,
							},
							{
								title: t("nav.reportsBudgetForecast"),
								url: "/workspace/reports/budget-forecast",
								icon: TrendingDown,
								description: "Budget exhaustion projections",
								hasAccess: isDbConnected ? hasSettingsAccess && canFinance : false,
								roleHidden: !canFinance,
							},
							{
								title: t("nav.reportsIdleKeys"),
								url: "/workspace/reports/idle-keys",
								icon: KeyRound,
								description: "Idle virtual key report",
								hasAccess: isDbConnected ? hasSettingsAccess && canFinance : false,
								roleHidden: !canFinance,
							},
							{
								title: t("nav.reportsReconciliation"),
								url: "/workspace/reports/reconciliation",
								icon: ClipboardCheck,
								description: "Billing reconciliation batches",
								hasAccess: isDbConnected ? hasSettingsAccess && canFinance : false,
								roleHidden: !canFinance,
							},
							{
								title: t("nav.reportsStandardPrices"),
								url: "/workspace/reports/standard-prices",
								icon: BarChart3,
								description: "Standard price snapshots",
								hasAccess: isDbConnected ? hasSettingsAccess && canFinance : false,
								roleHidden: !canFinance,
							},
							{
								title: t("nav.reportsGatewayDelta"),
								url: "/workspace/reports/gateway-delta",
								icon: BarChart3,
								description: "Gateway price drift delta",
								hasAccess: isDbConnected ? hasSettingsAccess && canFinance : false,
								roleHidden: !canFinance,
							},
						],
					},
					{
						title: t("nav.llmLogs"),
						url: "/workspace/logs",
						icon: Logs,
						description: "LLM request logs & monitoring",
						hasAccess: hasLogsAccess && canObservability,
						roleHidden: !canObservability,
					},
					{
						title: t("nav.timeline"),
						url: "/workspace/logs/timeline",
						icon: History,
						description: "Request timeline & Gantt chart",
						hasAccess: hasLogsAccess && canObservability,
						roleHidden: !canObservability,
					},
					{
						title: t("nav.mcpLogs"),
						url: "/workspace/mcp-logs",
						icon: MCPIcon,
						description: "MCP tool execution logs",
						hidden: true,
					},
					{
						title: t("nav.connectors"),
						url: "/workspace/observability",
						icon: ChevronsLeftRightEllipsis,
						description: "Log connectors",
						hidden: true,
					},
				],
			},
			{
				title: t("nav.extensions"),
				url: "/workspace/plugins",
				icon: Puzzle,
				description: "Plugins and extensions",
				hasAccess: true,
				subItems: [
					{
						title: t("nav.plugins"),
						url: "/workspace/plugins",
						icon: Puzzle,
						description: "Manage custom plugins",
						hasAccess: hasPluginsAccess && canInfrastructure,
						roleHidden: !canInfrastructure,
					},
					{
						title: t("nav.mcpGateway"),
						icon: MCPIcon,
						description: "MCP configuration",
						url: "/workspace/mcp-gateway",
						hidden: true,
						subItems: [
							{
								title: t("nav.mcpCatalog"),
								url: "/workspace/mcp-registry",
								icon: LayoutGrid,
								description: "MCP tool catalog",
								hidden: true,
							},
							{
								title: t("nav.mcpLibrary"),
								url: "/workspace/mcp-registry/library",
								icon: Boxes,
								description: "Install curated MCP servers",
								hidden: true,
							},
							{
								title: t("nav.authSessions"),
								url: "/workspace/mcp-sessions",
								icon: KeyRound,
								description: "Per-user OAuth sessions",
								hidden: true,
							},
							{
								title: t("nav.oauthGrants"),
								url: "/workspace/oauth-grants",
								icon: ShieldCheck,
								description: "Downstream OAuth grants",
								hidden: true,
							},
							{
								title: t("nav.mcpSettings"),
								url: "/workspace/mcp-settings",
								icon: Settings,
								description: "MCP configuration",
								hidden: true,
							},
						],
					},
					{
						title: t("nav.webhooks"),
						url: "/workspace/webhooks",
						icon: Webhook,
						description: "Async job webhook endpoints",
						hidden: true,
					},
					...(isDbConnected
						? [
								{
									title: t("nav.promptRepository"),
									url: "/workspace/prompt-repo",
									icon: FolderGit,
									description: "Prompt repository",
									hidden: true,
								},
								{
									title: t("nav.skillsRepository"),
									url: "/workspace/skills-repo",
									icon: BookOpenText,
									description: "Skills repository",
									hidden: true,
								},
							]
						: []),
				],
			},
			{
				// Virtual keys live in their own section in enterprise builds.
				// "Access Control" keeps that section distinct from the
				// "Governance" section, which governs *traffic* (routing,
				// complexity tiers, caching).
				title: t("nav.accessControl"),
				url: "/workspace/governance",
				icon: Landmark,
				description: "Members, teams & access",
				hidden: true,
				subItems: [
					{
						title: t("nav.virtualKeys"),
						url: "/workspace/governance/virtual-keys",
						icon: KeyRound,
						description: "Manage virtual keys & access",
						hidden: true,
					},
					{
						title: t("nav.members"),
						url: "/workspace/governance/users",
						icon: Users,
						description: "Manage member accounts & invitations",
						hidden: true,
					},
					{
						title: t("nav.teams"),
						url: "/workspace/governance/teams",
						icon: Building2,
						description: "Manage teams, members & team policies",
						hidden: true,
					},
					{
						title: t("nav.keyRequests"),
						url: "/workspace/governance/key-requests",
						icon: ClipboardList,
						description: "Review member key requests",
						hidden: true,
					},
				],
			},
			{
				title: t("nav.members"),
				url: "/workspace/governance/users",
				icon: Users,
				description: "Manage member accounts & invitations",
				hasAccess: isDbConnected ? hasSettingsAccess && canUsers : false,
				roleHidden: !canUsers,
			},
			{
				title: t("nav.teams"),
				url: "/workspace/governance/teams",
				icon: Building2,
				description: "Manage teams, members & team policies",
				hasAccess: isDbConnected ? hasSettingsAccess && canGovernance : false,
				roleHidden: !canGovernance,
			},
			{
				title: t("nav.keyRequests"),
				url: "/workspace/governance/key-requests",
				icon: ClipboardList,
				description: "Review member key requests",
				hasAccess: isDbConnected ? hasSettingsAccess && canGovernance : false,
				roleHidden: !canGovernance,
			},
			{
				title: t("nav.auditLogs"),
				url: "/workspace/audit",
				icon: ShieldCheck,
				description: "Persistent security audit log center",
				hasAccess: isDbConnected ? hasSettingsAccess && canAudit : false,
				roleHidden: !canAudit,
			},
			{
				title: t("nav.adminUsers"),
				url: "/workspace/admin-users",
				icon: UserCog,
				description: "Manage administrator accounts and roles",
				hasAccess: isDbConnected && canAdminUsers,
				roleHidden: !canAdminUsers,
			},
			{
				title: t("nav.accountSecurity"),
				url: "/workspace/sessions",
				icon: KeyRound,
				description: "Personal security, 2FA and active sessions",
				hasAccess: true,
			},
			{
				title: t("nav.alerting"),
				url: "/workspace/alerting",
				icon: BellRing,
				description: "Alert rules & incident delivery",
				hasAccess: isDbConnected ? hasSettingsAccess && canAlerting : false,
				roleHidden: !canAlerting,
				subItems: [
					{
						title: t("nav.alertingRules"),
						url: "/workspace/alerting",
						icon: BellRing,
						description: "Alert rules",
						hasAccess: isDbConnected ? hasSettingsAccess && canAlerting : false,
					},
					{
						title: t("nav.alertingEvents"),
						url: "/workspace/alerting/events",
						icon: History,
						description: "Alert event center",
						hasAccess: isDbConnected ? hasSettingsAccess && canAlerting : false,
					},
				],
			},
			{
				title: t("nav.reports"),
				url: "/workspace/reports",
				icon: BarChart3,
				description: "Cost reconciliation & price drift reports",
				hasAccess: isDbConnected ? hasSettingsAccess && canFinance : false,
				roleHidden: !canFinance,
				subItems: [
					{
						title: t("nav.reportsCost"),
						url: "/workspace/reports/cost",
						icon: Coins,
						description: "Cost allocation by team / member / key / provider",
						hasAccess: isDbConnected ? hasSettingsAccess && canFinance : false,
						roleHidden: !canFinance,
					},
					{
						title: t("nav.reportsCacheSavings"),
						url: "/workspace/reports/cache-savings",
						icon: Database,
						description: "Semantic cache hit savings",
						hasAccess: isDbConnected ? hasSettingsAccess && canFinance : false,
						roleHidden: !canFinance,
					},
					{
						title: t("nav.reportsBudgetForecast"),
						url: "/workspace/reports/budget-forecast",
						icon: TrendingDown,
						description: "Budget exhaustion projections",
						hasAccess: isDbConnected ? hasSettingsAccess && canFinance : false,
						roleHidden: !canFinance,
					},
					{
						title: t("nav.reportsIdleKeys"),
						url: "/workspace/reports/idle-keys",
						icon: KeyRound,
						description: "Idle virtual key report",
						hasAccess: isDbConnected ? hasSettingsAccess && canFinance : false,
						roleHidden: !canFinance,
					},
					{
						title: t("nav.reportsReconciliation"),
						url: "/workspace/reports/reconciliation",
						icon: ClipboardCheck,
						description: "Billing reconciliation batches",
						hasAccess: isDbConnected ? hasSettingsAccess && canFinance : false,
						roleHidden: !canFinance,
					},
					{
						title: t("nav.reportsStandardPrices"),
						url: "/workspace/reports/standard-prices",
						icon: BarChart3,
						description: "Standard price snapshots",
						hasAccess: isDbConnected ? hasSettingsAccess && canFinance : false,
						roleHidden: !canFinance,
					},
					{
						title: t("nav.reportsGatewayDelta"),
						url: "/workspace/reports/gateway-delta",
						icon: BarChart3,
						description: "Gateway price drift delta",
						hasAccess: isDbConnected ? hasSettingsAccess && canFinance : false,
						roleHidden: !canFinance,
					},
				],
			},
			{
				title: t("nav.evals"),
				url: "https://www.getmaxim.ai",
				icon: FlaskConical,
				isExternal: true,
				description: "Evaluations",
				hidden: true,
			},
			{
				title: t("nav.system"),
				url: "/workspace/config",
				icon: Settings2Icon,
				description: "celer-route settings",
				hasAccess: hasSettingsAccess && canSecurity,
				roleHidden: !canSecurity,
				subItems: [
					// Access & security
					{
						title: t("nav.virtualKeys"),
						url: "/workspace/config/api-keys",
						icon: KeyRound,
						description: "Manage virtual keys & access",
						hasAccess: hasVirtualKeysAccess,
						group: 0,
					},
					{
						title: t("nav.security"),
						url: "/workspace/config/security",
						icon: ShieldCheck,
						description: "Security settings",
						hasAccess: hasSettingsAccess,
						group: 0,
					},
					{
						title: t("nav.notificationChannels"),
						url: "/workspace/config/notifications",
						icon: BellRing,
						description: "SMTP and Slack notification channels",
						hasAccess: hasSettingsAccess,
						group: 0,
					},
					// Runtime
					{
						title: t("nav.logsSettings"),
						url: "/workspace/config/logging",
						icon: ScrollText,
						description: "Logs configuration",
						hasAccess: hasSettingsAccess,
						group: 2,
					},
					{
						title: t("nav.performanceTuning"),
						url: "/workspace/config/performance-tuning",
						icon: Gauge,
						description: "Pool, concurrency and timeout tuning",
						hasAccess: hasSettingsAccess,
						group: 2,
					},
					// Client
					{
						title: t("nav.clientSettings"),
						url: "/workspace/config/client-settings",
						icon: MonitorCog,
						description: "Client configuration settings",
						hasAccess: hasSettingsAccess,
						group: 3,
					},
					{
						title: t("nav.compatibility"),
						url: "/workspace/config/compatibility",
						icon: Plug,
						description: "Compatibility conversion settings",
						hasAccess: hasSettingsAccess,
						group: 3,
					},
					{
						title: t("nav.featureFlags"),
						url: "/workspace/config/feature-flags",
						icon: Flag,
						description: "Toggle feature flags",
						hidden: true,
					},
				],
			},
		],
		[
			hasLogsAccess,
			hasVirtualKeysAccess,
			hasDashboardAccess,
			hasModelProvidersAccess,
			hasPluginsAccess,
			hasRoutingRulesAccess,
			hasSettingsAccess,
			hasGovernanceAccess,
			isDbConnected,
			adminPermissionsKey,
			t,
		],
	);

	// A page the user cannot open still exists — dropping it silently teaches
	// people it isn't there. Keep it in the tree, greyed out, and show it as
	// "locked" only while searching (otherwise it's just noise).
	const accessibleItems: SidebarItem[] = useMemo(() => {
		return items
			.map((item) => {
				if (item.hidden || item.roleHidden) return null;
				if (item.subItems?.length) {
					const subItems = item.subItems.filter((sub) => !sub.hidden && !sub.roleHidden);
					if (subItems.length === 0) return null;
					return { ...item, subItems, hasAccess: item.hasAccess !== false };
				}
				return item;
			})
			.filter((item): item is SidebarItem => item !== null);
	}, [items]);

	return { items, accessibleItems };
}