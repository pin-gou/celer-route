/**
 * Shared search behaviour for the navigation tree.
 *
 * The sidebar filter box and the global command palette must agree on what a
 * query matches — otherwise "价格" finds a page in one surface and nothing in
 * the other. Both read the alias table and the matcher from here.
 */

// Search should find an item by the words people actually type, not just the
// translated label — otherwise "vk" or "价格" returns nothing.
export const SIDEBAR_SEARCH_ALIASES: Record<string, string> = {
	"/workspace/config/api-keys": "vk virtual key virtual keys apikey apikeys token credential 密钥 虚拟密钥 令牌",
	"/workspace/config/security": "auth permission rbac 权限 认证",
	"/workspace/custom-pricing": "pricing price cost override 定价 价格 计费",
	"/workspace/config/pricing-config": "pricing price datasheet 定价 价格表",
	"/workspace/config/logging": "log retention payload 日志 保留",
	"/workspace/config/performance-tuning": "perf latency throughput pool 性能 延迟 吞吐",
	"/workspace/config/client-settings": "header ua user agent base url 客户端 请求头",
	"/workspace/config/compatibility": "sdk compat openai anthropic 兼容",
	"/workspace/config/caching": "cache 缓存",
	"/workspace/model-limits": "quota budget limit tpm rpm 配额 限流 限制",
	"/workspace/providers": "provider upstream key 提供商 上游",
	"/workspace/model-catalog": "catalog metadata price 目录 元数据",
	"/workspace/agent-setup": "client connect sdk claude code 客户端 接入",
	"/workspace/routing-rules": "route rule fallback weight 规则 回退 权重",
	"/workspace/complexity-router": "tier complexity 复杂度 分层",
	"/workspace/dashboard": "analytics cost usage chart 分析 用量 成本 图表",
	"/workspace/logs": "log request 日志 请求",
	"/workspace/logs/timeline": "timeline gantt span 时间线 瀑布",
	"/workspace/plugins": "plugin extension 扩展",
	"/workspace/home": "home overview start 首页 概览",
	"/workspace/config": "system setting 系统 设置",
};

export const normalizeSearchText = (value: string) => value.trim().toLowerCase();

/**
 * Case-insensitive substring match over any number of candidate strings.
 * `query` is expected to be normalized (see `normalizeSearchText`).
 */
export const matchesText = (query: string, ...fields: (string | undefined | null)[]) => {
	return fields.some((field) => !!field && field.toLowerCase().includes(query));
};

export const sidebarItemMatches = (item: { title: string; url: string; description: string }, query: string) => {
	if (matchesText(query, item.title, item.description)) return true;
	const aliases = SIDEBAR_SEARCH_ALIASES[item.url];
	return !!aliases && aliases.includes(query);
};