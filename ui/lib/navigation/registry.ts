import {
	BarChart3,
	BellRing,
	BookOpenText,
	Boxes,
	Building2,
	ChartColumnBig,
	ChevronsLeftRightEllipsis,
	ClipboardCheck,
	ClipboardList,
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
import { MCPIcon } from "./icons";
import type { NavAccessContext, NavItemDef, NavSectionDef, SidebarItem, SidebarSection } from "./types";

/**
 * The application's single navigation registry.
 *
 * The sidebar, sidebar search and global command palette all derive their tree
 * from this list — they must not disagree about what pages exist, what they
 * are called, who may open them, or which section a page belongs to.
 *
 * Top-level sections are non-clickable headings. Items inside a section are
 * clickable pages; an item may own `subItems` (e.g. Reports, Alerting, MCP
 * Gateway, System Settings). Every item carries a stable `id` (locale/title
 * independent) plus i18n `titleKey` / `descriptionKey`.
 */
export const NAV_SECTIONS: NavSectionDef[] = [
	{
		id: "workspace",
		titleKey: "nav.sections.workspace",
		items: [
			{
				id: "overview",
				url: "/workspace/home",
				titleKey: "nav.overview",
				descriptionKey: "nav.descriptions.overview",
				icon: HomeIcon,
				aliases: ["home", "overview", "start", "首页", "概览", "工作台"],
			},
		],
	},
	{
		id: "routing",
		titleKey: "nav.sections.routing",
		items: [
			{
				id: "model-providers",
				url: "/workspace/providers",
				titleKey: "nav.modelProviders",
				descriptionKey: "nav.descriptions.modelProviders",
				icon: Boxes,
				aliases: ["provider", "upstream", "key", "提供商", "上游", "模型提供商"],
				access: (ctx) => ctx.modelProviders && ctx.canInfrastructure,
				roleHidden: (ctx) => !ctx.canInfrastructure,
			},
			{
				id: "model-catalog",
				url: "/workspace/model-catalog",
				titleKey: "nav.modelCatalog",
				descriptionKey: "nav.descriptions.modelCatalog",
				icon: LayoutGrid,
				aliases: ["catalog", "metadata", "price", "目录", "元数据", "模型目录"],
				access: (ctx) => ctx.modelProviders && ctx.canInfrastructure,
				roleHidden: (ctx) => !ctx.canInfrastructure,
			},
			{
				id: "agent-setup",
				url: "/workspace/agent-setup",
				titleKey: "nav.agentSetup",
				descriptionKey: "nav.descriptions.agentSetup",
				icon: Terminal,
				aliases: ["client", "connect", "sdk", "claude code", "客户端", "接入", "接入 AI 客户端"],
				access: (ctx) => ctx.modelProviders && ctx.canInfrastructure,
				roleHidden: (ctx) => !ctx.canInfrastructure,
			},
			{
				id: "routing-rules",
				url: "/workspace/routing-rules",
				titleKey: "nav.routingRules",
				descriptionKey: "nav.descriptions.routingRules",
				icon: Network,
				aliases: ["route", "rule", "fallback", "weight", "规则", "回退", "权重", "路由规则"],
				access: (ctx) => ctx.routingRules && ctx.canInfrastructure,
				roleHidden: (ctx) => !ctx.canInfrastructure,
			},
			{
				id: "complexity-router",
				url: "/workspace/complexity-router",
				titleKey: "nav.complexityRouter",
				descriptionKey: "nav.descriptions.complexityRouter",
				icon: GitCompareArrows,
				aliases: ["tier", "complexity", "复杂度", "分层", "复杂度路由"],
				access: (ctx) => ctx.routingRules && ctx.canInfrastructure,
				roleHidden: (ctx) => !ctx.canInfrastructure,
			},
			{
				id: "model-limits",
				url: "/workspace/model-limits",
				titleKey: "nav.modelLimits",
				descriptionKey: "nav.descriptions.modelLimits",
				icon: Gauge,
				aliases: ["limit", "budget", "rate limit", "model config", "限额", "限制", "预算", "模型限额"],
				access: (ctx) => ctx.governance && ctx.canGovernance,
				roleHidden: (ctx) => !ctx.canGovernance,
			},
			{
				id: "custom-pricing",
				url: "/workspace/custom-pricing",
				titleKey: "nav.customPricing",
				descriptionKey: "nav.descriptions.customPricing",
				icon: Coins,
				aliases: ["pricing", "price", "model settings", "定价", "自定义定价", "价格", "模型设置"],
				access: (ctx) => ctx.settings && ctx.canFinance,
				roleHidden: (ctx) => !ctx.canFinance,
				subItems: [
					{
						id: "pricing-overrides",
						url: "/workspace/custom-pricing/overrides",
						titleKey: "nav.pricingOverrides",
						descriptionKey: "nav.descriptions.pricingOverrides",
						icon: ClipboardCheck,
						aliases: ["override", "pricing override", "覆盖", "定价覆盖"],
						access: (ctx) => ctx.settings && ctx.canFinance,
						roleHidden: (ctx) => !ctx.canFinance,
					},
				],
			},
		],
	},
	{
		id: "observability",
		titleKey: "nav.sections.observability",
		items: [
			{
				id: "dashboard",
				url: "/workspace/dashboard",
				titleKey: "nav.dashboard",
				descriptionKey: "nav.descriptions.dashboard",
				icon: ChartColumnBig,
				aliases: ["analytics", "cost", "usage", "chart", "分析", "用量", "成本", "图表", "仪表板"],
				access: (ctx) => ctx.dashboard && ctx.canObservability,
				roleHidden: (ctx) => !ctx.canObservability,
			},
			{
				id: "llm-logs",
				url: "/workspace/logs",
				titleKey: "nav.llmLogs",
				descriptionKey: "nav.descriptions.llmLogs",
				icon: Logs,
				aliases: ["log", "request", "日志", "请求", "LLM 日志"],
				access: (ctx) => ctx.logs && ctx.canObservability,
				roleHidden: (ctx) => !ctx.canObservability,
			},
			{
				id: "timeline",
				url: "/workspace/logs/timeline",
				titleKey: "nav.timeline",
				descriptionKey: "nav.descriptions.timeline",
				icon: History,
				aliases: ["timeline", "gantt", "span", "时间线", "瀑布"],
				access: (ctx) => ctx.logs && ctx.canObservability,
				roleHidden: (ctx) => !ctx.canObservability,
			},
			{
				id: "mcp-logs",
				url: "/workspace/mcp-logs",
				titleKey: "nav.mcpLogs",
				descriptionKey: "nav.descriptions.mcpLogs",
				icon: MCPIcon,
				aliases: ["mcp log", "tool log", "mcp 日志", "工具日志"],
				access: (ctx) => ctx.mcpLogs && ctx.canObservability,
				roleHidden: (ctx) => !ctx.canObservability,
			},
			{
				id: "connectors",
				url: "/workspace/observability",
				titleKey: "nav.connectors",
				descriptionKey: "nav.descriptions.connectors",
				icon: ChevronsLeftRightEllipsis,
				aliases: ["connector", "tracing", "otel", "prometheus", "datadog", "连接器", "可观测", "追踪"],
				access: (ctx) => ctx.observability && ctx.canObservability,
				roleHidden: (ctx) => !ctx.canObservability,
			},
			{
				id: "reports",
				url: "/workspace/reports",
				titleKey: "nav.reports",
				descriptionKey: "nav.descriptions.reports",
				icon: BarChart3,
				aliases: ["report", "cost", "price", "reconciliation", "报表", "成本", "对账", "标准价"],
				access: (ctx) => ctx.isDbConnected && ctx.settings && ctx.canFinance,
				roleHidden: (ctx) => !ctx.canFinance,
				subItems: [
					{
						id: "report-cost",
						url: "/workspace/reports/cost",
						titleKey: "nav.reportsCost",
						descriptionKey: "nav.descriptions.reportsCost",
						icon: Coins,
						aliases: ["cost allocation", "成本分配", "成本"],
						access: (ctx) => ctx.isDbConnected && ctx.settings && ctx.canFinance,
						roleHidden: (ctx) => !ctx.canFinance,
					},
					{
						id: "report-cache-savings",
						url: "/workspace/reports/cache-savings",
						titleKey: "nav.reportsCacheSavings",
						descriptionKey: "nav.descriptions.reportsCacheSavings",
						icon: Database,
						aliases: ["cache savings", "缓存节省", "缓存"],
						access: (ctx) => ctx.isDbConnected && ctx.settings && ctx.canFinance,
						roleHidden: (ctx) => !ctx.canFinance,
					},
					{
						id: "report-budget-forecast",
						url: "/workspace/reports/budget-forecast",
						titleKey: "nav.reportsBudgetForecast",
						descriptionKey: "nav.descriptions.reportsBudgetForecast",
						icon: TrendingDown,
						aliases: ["budget forecast", "预算预测", "预算"],
						access: (ctx) => ctx.isDbConnected && ctx.settings && ctx.canFinance,
						roleHidden: (ctx) => !ctx.canFinance,
					},
					{
						id: "report-idle-keys",
						url: "/workspace/reports/idle-keys",
						titleKey: "nav.reportsIdleKeys",
						descriptionKey: "nav.descriptions.reportsIdleKeys",
						icon: KeyRound,
						aliases: ["idle keys", "闲置密钥", "闲置"],
						access: (ctx) => ctx.isDbConnected && ctx.settings && ctx.canFinance,
						roleHidden: (ctx) => !ctx.canFinance,
					},
					{
						id: "report-reconciliation",
						url: "/workspace/reports/reconciliation",
						titleKey: "nav.reportsReconciliation",
						descriptionKey: "nav.descriptions.reportsReconciliation",
						icon: ClipboardCheck,
						aliases: ["reconciliation", "billing", "对账", "账单"],
						access: (ctx) => ctx.isDbConnected && ctx.settings && ctx.canFinance,
						roleHidden: (ctx) => !ctx.canFinance,
					},
					{
						id: "report-standard-prices",
						url: "/workspace/reports/standard-prices",
						titleKey: "nav.reportsStandardPrices",
						descriptionKey: "nav.descriptions.reportsStandardPrices",
						icon: BarChart3,
						aliases: ["standard price", "标准价", "价簿"],
						access: (ctx) => ctx.isDbConnected && ctx.settings && ctx.canFinance,
						roleHidden: (ctx) => !ctx.canFinance,
					},
					{
						id: "report-gateway-delta",
						url: "/workspace/reports/gateway-delta",
						titleKey: "nav.reportsGatewayDelta",
						descriptionKey: "nav.descriptions.reportsGatewayDelta",
						icon: BarChart3,
						aliases: ["gateway delta", "price drift", "网关损益", "价差"],
						access: (ctx) => ctx.isDbConnected && ctx.settings && ctx.canFinance,
						roleHidden: (ctx) => !ctx.canFinance,
					},
				],
			},
			{
				id: "alerting",
				url: "/workspace/alerting",
				titleKey: "nav.alerting",
				descriptionKey: "nav.descriptions.alerting",
				icon: BellRing,
				aliases: ["alert", "incident", "告警", "事件"],
				access: (ctx) => ctx.isDbConnected && ctx.settings && ctx.canAlerting,
				roleHidden: (ctx) => !ctx.canAlerting,
				subItems: [
					{
						id: "alerting-rules",
						url: "/workspace/alerting",
						titleKey: "nav.alertingRules",
						descriptionKey: "nav.descriptions.alertingRules",
						icon: BellRing,
						aliases: ["alert", "alerting", "alert rule", "告警规则", "告警"],
						access: (ctx) => ctx.isDbConnected && ctx.settings && ctx.canAlerting,
						roleHidden: (ctx) => !ctx.canAlerting,
					},
					{
						id: "alerting-events",
						url: "/workspace/alerting/events",
						titleKey: "nav.alertingEvents",
						descriptionKey: "nav.descriptions.alertingEvents",
						icon: History,
						aliases: ["event center", "alert event", "事件中心", "告警事件"],
						access: (ctx) => ctx.isDbConnected && ctx.settings && ctx.canAlerting,
						roleHidden: (ctx) => !ctx.canAlerting,
					},
				],
			},
		],
	},
	{
		id: "extensions",
		titleKey: "nav.sections.extensions",
		items: [
			{
				id: "plugins",
				url: "/workspace/plugins",
				titleKey: "nav.plugins",
				descriptionKey: "nav.descriptions.plugins",
				icon: Puzzle,
				aliases: ["plugin", "extension", "扩展", "插件"],
				access: (ctx) => ctx.plugins && ctx.canInfrastructure,
				roleHidden: (ctx) => !ctx.canInfrastructure,
			},
			{
				id: "mcp-gateway",
				url: "/workspace/mcp-registry",
				titleKey: "nav.mcpGateway",
				descriptionKey: "nav.descriptions.mcpGateway",
				icon: MCPIcon,
				aliases: ["mcp", "mcp gateway", "server", "tool", "网关", "工具", "mcp网关"],
				access: (ctx) => ctx.mcpGateway && ctx.canInfrastructure,
				roleHidden: (ctx) => !ctx.canInfrastructure,
				subItems: [
					{
						id: "mcp-catalog",
						url: "/workspace/mcp-registry",
						titleKey: "nav.mcpCatalog",
						descriptionKey: "nav.descriptions.mcpCatalog",
						icon: LayoutGrid,
						aliases: ["mcp catalog", "mcp clients", "mcp registry", "mcp gateway", "gateway", "目录", "客户端", "网关", "mcp网关"],
						access: (ctx) => ctx.mcpGateway && ctx.canInfrastructure,
						roleHidden: (ctx) => !ctx.canInfrastructure,
					},
					{
						id: "mcp-library",
						url: "/workspace/mcp-registry/library",
						titleKey: "nav.mcpLibrary",
						descriptionKey: "nav.descriptions.mcpLibrary",
						icon: Boxes,
						aliases: ["mcp library", "install", "库", "安装"],
						access: (ctx) => ctx.mcpGateway && ctx.canInfrastructure,
						roleHidden: (ctx) => !ctx.canInfrastructure,
					},
					{
						id: "auth-sessions",
						url: "/workspace/mcp-sessions",
						titleKey: "nav.authSessions",
						descriptionKey: "nav.descriptions.authSessions",
						icon: KeyRound,
						aliases: ["auth session", "mcp session", "oauth session", "认证会话", "会话"],
						access: (ctx) => ctx.mcpGateway && ctx.canInfrastructure,
						roleHidden: (ctx) => !ctx.canInfrastructure,
					},
					{
						id: "oauth-grants",
						url: "/workspace/oauth-grants",
						titleKey: "nav.oauthGrants",
						descriptionKey: "nav.descriptions.oauthGrants",
						icon: ShieldCheck,
						aliases: ["oauth grant", "oauth2", "授权", "oauth 授权"],
						access: (ctx) => ctx.mcpGateway && ctx.canInfrastructure,
						roleHidden: (ctx) => !ctx.canInfrastructure,
					},
					{
						id: "mcp-settings",
						url: "/workspace/mcp-settings",
						titleKey: "nav.mcpSettings",
						descriptionKey: "nav.descriptions.mcpSettings",
						icon: Settings,
						aliases: ["mcp settings", "mcp gateway config", "mcp 设置", "网关配置"],
						access: (ctx) => ctx.mcpGateway && ctx.settings && ctx.canInfrastructure,
						roleHidden: (ctx) => !ctx.canInfrastructure,
					},
				],
			},
			{
				id: "webhooks",
				url: "/workspace/webhooks",
				titleKey: "nav.webhooks",
				descriptionKey: "nav.descriptions.webhooks",
				icon: Webhook,
				aliases: ["webhook", "callback", "async job", "回调", "异步任务"],
				access: (ctx) => ctx.governance && ctx.canAlerting,
				roleHidden: (ctx) => !ctx.canAlerting,
			},
			{
				id: "prompt-repository",
				url: "/workspace/prompt-repo",
				titleKey: "nav.promptRepository",
				descriptionKey: "nav.descriptions.promptRepository",
				icon: FolderGit,
				aliases: ["prompt", "prompts", "提示词", "提示仓库"],
				access: (ctx) => ctx.isDbConnected && ctx.promptRepository && ctx.canInfrastructure,
				roleHidden: (ctx) => !ctx.canInfrastructure,
			},
			{
				id: "skills-repository",
				url: "/workspace/skills-repo",
				titleKey: "nav.skillsRepository",
				descriptionKey: "nav.descriptions.skillsRepository",
				icon: BookOpenText,
				aliases: ["skill", "skills", "技能", "技能仓库"],
				access: (ctx) => ctx.isDbConnected && ctx.skillsRepository && ctx.canInfrastructure,
				roleHidden: (ctx) => !ctx.canInfrastructure,
			},
		],
	},
	{
		id: "organization",
		titleKey: "nav.sections.organization",
		items: [
			{
				id: "virtual-keys",
				url: "/workspace/config/api-keys",
				titleKey: "nav.virtualKeys",
				descriptionKey: "nav.descriptions.virtualKeys",
				icon: KeyRound,
				aliases: [
					"vk",
					"virtual key",
					"virtual keys",
					"api key",
					"api keys",
					"apikey",
					"apikeys",
					"credential",
					"密钥",
					"虚拟密钥",
					"令牌",
				],
				access: (ctx) => ctx.virtualKeys,
			},
			{
				id: "members",
				url: "/workspace/governance/users",
				titleKey: "nav.members",
				descriptionKey: "nav.descriptions.members",
				icon: Users,
				aliases: ["member", "user", "users", "invitation", "成员", "用户", "邀请"],
				access: (ctx) => ctx.isDbConnected && ctx.settings && ctx.canUsers,
				roleHidden: (ctx) => !ctx.canUsers,
			},
			{
				id: "teams",
				url: "/workspace/governance/teams",
				titleKey: "nav.teams",
				descriptionKey: "nav.descriptions.teams",
				icon: Building2,
				aliases: ["team", "policy", "团队", "团队策略"],
				access: (ctx) => ctx.isDbConnected && ctx.settings && ctx.canGovernance,
				roleHidden: (ctx) => !ctx.canGovernance,
			},
			{
				id: "key-requests",
				url: "/workspace/governance/key-requests",
				titleKey: "nav.keyRequests",
				descriptionKey: "nav.descriptions.keyRequests",
				icon: ClipboardList,
				aliases: ["key request", "approval", "成员申请", "审批", "申请"],
				access: (ctx) => ctx.isDbConnected && ctx.settings && ctx.canGovernance,
				roleHidden: (ctx) => !ctx.canGovernance,
			},
			{
				id: "audit-logs",
				url: "/workspace/audit",
				titleKey: "nav.auditLogs",
				descriptionKey: "nav.descriptions.auditLogs",
				icon: ShieldCheck,
				aliases: ["audit", "audit log", "security trace", "审计", "审计日志", "安全"],
				access: (ctx) => ctx.isDbConnected && ctx.settings && ctx.canAudit,
				roleHidden: (ctx) => !ctx.canAudit,
			},
			{
				id: "admin-users",
				url: "/workspace/admin-users",
				titleKey: "nav.adminUsers",
				descriptionKey: "nav.descriptions.adminUsers",
				icon: UserCog,
				aliases: ["admin", "administrator", "role", "管理员", "管理员账号", "角色"],
				access: (ctx) => ctx.isDbConnected && ctx.canAdminUsers,
				roleHidden: (ctx) => !ctx.canAdminUsers,
			},
		],
	},
	{
		id: "system",
		titleKey: "nav.sections.system",
		items: [
			{
				id: "system-settings",
				url: "/workspace/config",
				titleKey: "nav.system",
				descriptionKey: "nav.descriptions.system",
				icon: Settings2Icon,
				aliases: ["system", "setting", "settings", "config", "系统", "设置", "系统设置"],
				access: (ctx) => ctx.settings && ctx.canSecurity,
				roleHidden: (ctx) => !ctx.canSecurity,
				subItems: [
					{
						id: "security",
						url: "/workspace/config/security",
						titleKey: "nav.security",
						descriptionKey: "nav.descriptions.security",
						icon: ShieldCheck,
						aliases: ["auth", "permission", "rbac", "权限", "认证", "安全"],
						access: (ctx) => ctx.settings,
						group: 0,
					},
					{
						id: "notification-channels",
						url: "/workspace/config/notifications",
						titleKey: "nav.notificationChannels",
						descriptionKey: "nav.descriptions.notificationChannels",
						icon: BellRing,
						aliases: ["notification", "smtp", "slack", "通知", "通知通道", "邮件"],
						access: (ctx) => ctx.settings,
						group: 0,
					},
					{
						id: "logs-settings",
						url: "/workspace/config/logging",
						titleKey: "nav.logsSettings",
						descriptionKey: "nav.descriptions.logsSettings",
						icon: ScrollText,
						aliases: ["log retention", "payload", "日志", "保留", "日志设置"],
						access: (ctx) => ctx.settings,
						group: 2,
					},
					{
						id: "performance-tuning",
						url: "/workspace/config/performance-tuning",
						titleKey: "nav.performanceTuning",
						descriptionKey: "nav.descriptions.performanceTuning",
						icon: Gauge,
						aliases: ["perf", "latency", "throughput", "pool", "性能", "延迟", "吞吐", "性能调优"],
						access: (ctx) => ctx.settings,
						group: 2,
					},
					{
						id: "caching",
						url: "/workspace/config/caching",
						titleKey: "nav.caching",
						descriptionKey: "nav.descriptions.caching",
						icon: Database,
						aliases: ["cache", "semantic cache", "local cache", "缓存", "本地缓存", "语义缓存"],
						access: (ctx) => ctx.settings,
						group: 2,
					},
					{
						id: "observability-config",
						url: "/workspace/config/observability",
						titleKey: "nav.observabilityConfig",
						descriptionKey: "nav.descriptions.observabilityConfig",
						icon: Telescope,
						aliases: ["prometheus", "labels", "metrics", "指标", "标签", "可观测性配置"],
						access: (ctx) => ctx.settings,
						group: 2,
					},
					{
						id: "feature-flags",
						url: "/workspace/config/feature-flags",
						titleKey: "nav.featureFlags",
						descriptionKey: "nav.descriptions.featureFlags",
						icon: Flag,
						aliases: ["feature flag", "toggle", "开关", "功能开关"],
						access: (ctx) => ctx.settings,
						group: 2,
					},
					{
						id: "client-settings",
						url: "/workspace/config/client-settings",
						titleKey: "nav.clientSettings",
						descriptionKey: "nav.descriptions.clientSettings",
						icon: MonitorCog,
						aliases: ["header", "ua", "user agent", "base url", "客户端", "请求头", "客户端设置"],
						access: (ctx) => ctx.settings,
						group: 3,
					},
					{
						id: "compatibility",
						url: "/workspace/config/compatibility",
						titleKey: "nav.compatibility",
						descriptionKey: "nav.descriptions.compatibility",
						icon: Plug,
						aliases: ["sdk", "compat", "openai", "anthropic", "兼容", "兼容性"],
						access: (ctx) => ctx.settings,
						group: 3,
					},
				],
			},
			{
				// Not a shipped celer-route surface: external link to the upstream
				// eval site. Kept hidden and listed in the route/hidden audit.
				id: "evals",
				url: "https://www.getmaxim.ai",
				titleKey: "nav.evals",
				descriptionKey: "nav.descriptions.evals",
				icon: FlaskConical,
				isExternal: true,
				hidden: true,
			},
		],
	},
];

/**
 * Personal-account destinations surfaced from the sidebar's account menu
 * rather than a primary navigation section. `/workspace/sessions` lives here
 * so personal security isn't mixed into Organization & Access while keeping a
 * single navigation entry and deep link.
 */
export const PERSONAL_NAV_ITEMS: NavItemDef[] = [
	{
		id: "account-security",
		url: "/workspace/sessions",
		titleKey: "nav.accountSecurity",
		descriptionKey: "nav.descriptions.accountSecurity",
		icon: KeyRound,
		aliases: ["security", "2fa", "totp", "session", "安全", "会话", "两步验证", "安全与会话"],
	},
];

export interface ResolvedNavigation {
	/** All resolved top-level items across sections (including hidden/role-hidden). */
	items: SidebarItem[];
	/** Navigable subset: hidden removed, role-hidden removed, empty parents dropped. */
	accessibleItems: SidebarItem[];
	sections: SidebarSection[];
	accessibleSections: SidebarSection[];
}

function resolveItem(def: NavItemDef, ctx: NavAccessContext, translate: (key: string) => string, sectionId: string): SidebarItem {
	const hasAccess = def.access ? def.access(ctx) : true;
	const roleHidden = def.roleHidden ? def.roleHidden(ctx) : false;
	return {
		id: def.id,
		titleKey: def.titleKey,
		descriptionKey: def.descriptionKey,
		title: translate(def.titleKey),
		description: translate(def.descriptionKey),
		url: def.url,
		icon: def.icon,
		aliases: def.aliases,
		isExternal: def.isExternal,
		queryParam: def.queryParam,
		group: def.group,
		hidden: def.hidden ?? false,
		hasAccess,
		roleHidden,
		sectionId,
		subItems: def.subItems?.map((sub) => resolveItem(sub, ctx, translate, sectionId)),
	};
}

function accessibleItem(item: SidebarItem): SidebarItem | null {
	if (item.hidden || item.roleHidden) return null;
	if (item.subItems?.length) {
		const subItems = item.subItems.filter((sub) => !sub.hidden && !sub.roleHidden);
		if (subItems.length === 0) return null;
		return { ...item, subItems, hasAccess: item.hasAccess !== false };
	}
	return item;
}

/** Resolve the personal-menu entries with the same access/i18n rules as nav. */
export function resolvePersonalNavItems(ctx: NavAccessContext, translate: (key: string) => string): SidebarItem[] {
	return PERSONAL_NAV_ITEMS.map((def) => resolveItem(def, ctx, translate, "personal"));
}

/**
 * Pure resolver: evaluate access predicates and translate title/description
 * keys for the whole registry.
 */
export function resolveNavRegistry(defs: NavSectionDef[], ctx: NavAccessContext, translate: (key: string) => string): ResolvedNavigation {
	const sections: SidebarSection[] = defs.map((section) => ({
		id: section.id,
		titleKey: section.titleKey,
		title: translate(section.titleKey),
		items: section.items.map((item) => resolveItem(item, ctx, translate, section.id)),
	}));

	const items = sections.flatMap((section) => section.items);

	const accessibleSections: SidebarSection[] = sections
		.map((section) => {
			const accessible = section.items.map(accessibleItem).filter((item): item is SidebarItem => item !== null);
			return accessible.length === 0 ? null : { ...section, items: accessible };
		})
		.filter((section): section is SidebarSection => section !== null);

	const accessibleItems = accessibleSections.flatMap((section) => section.items);

	return { items, accessibleItems, sections, accessibleSections };
}

export type NavAccessContextInput = Omit<
	NavAccessContext,
	| "canInfrastructure"
	| "canGovernance"
	| "canUsers"
	| "canFinance"
	| "canObservability"
	| "canAlerting"
	| "canSecurity"
	| "canAudit"
	| "canAdminUsers"
> & {
	/** Role permission list from `coreConfig.admin_access.permissions` (unset = all allowed). */
	adminPermissions?: string[] | null;
};

/**
 * Derive the admin-role domain booleans from the flat `<domain>:read`
 * permission list. When `adminPermissions` is absent (older payloads / tests),
 * every check falls back to allowed so existing RBAC behavior is preserved.
 */
export function buildNavAccessContext(input: NavAccessContextInput): NavAccessContext {
	const perms = input.adminPermissions;
	const hasDomain = (d: string) => !perms || perms.includes(`${d}:read`);
	const { adminPermissions: _ignored, ...rbac } = input;
	return {
		...rbac,
		canInfrastructure: hasDomain("infrastructure"),
		canGovernance: hasDomain("governance"),
		canUsers: hasDomain("users"),
		canFinance: hasDomain("finance"),
		canObservability: hasDomain("observability"),
		canAlerting: hasDomain("alerting"),
		canSecurity: hasDomain("security"),
		canAudit: hasDomain("audit"),
		canAdminUsers: hasDomain("admin-users"),
	};
}