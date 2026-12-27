import { Activity, BookOpen, Boxes, Building2, ClipboardList, FileText, Home, Inbox, KeyRound, Settings } from "lucide-react";
import type { ComponentType } from "react";
import { normalizeSearchText, tokenizeSearchQuery } from "./search";

/**
 * Member portal navigation registry (N4).
 *
 * Single source of truth for the member portal header nav, the member
 * quick-navigation palette and the member breadcrumb section/page labels.
 * Keys live in the `governance-ui` namespace (`users.memberPortal.*`).
 */
export interface MemberNavItemDef {
	id: string;
	url: string;
	labelKey: string;
	descriptionKey: string;
	icon: ComponentType<{ className?: string }>;
	/** Existing/required E2E selector for this nav entry. */
	testId: string;
	/** Extra bilingual search terms (Chinese + English). */
	aliases?: string[];
}

export interface MemberNavSectionDef {
	id: string;
	labelKey: string;
	aliases?: string[];
	items: MemberNavItemDef[];
}

export const MEMBER_NAV_SECTIONS: MemberNavSectionDef[] = [
	{
		id: "workspace",
		labelKey: "users.memberPortal.nav.groups.workspace",
		aliases: ["workspace", "home", "工作台", "工作区"],
		items: [
			{
				id: "home",
				url: "/member/home",
				labelKey: "users.memberPortal.nav.home",
				descriptionKey: "users.memberPortal.nav.descriptions.home",
				icon: Home,
				testId: "member-shell-nav-home",
				aliases: ["home", "overview", "dashboard", "start", "首页", "主页", "概览"],
			},
			{
				id: "invitations",
				url: "/member/invitations",
				labelKey: "users.memberPortal.nav.invitations",
				descriptionKey: "users.memberPortal.nav.descriptions.invitations",
				icon: Inbox,
				testId: "member-shell-nav-invitations",
				aliases: ["invitation", "invitations", "invite", "team invite", "inbox", "pending", "邀请", "团队邀请", "收件箱", "待处理"],
			},
			{
				id: "teams",
				url: "/member/teams",
				labelKey: "users.memberPortal.nav.teams",
				descriptionKey: "users.memberPortal.nav.descriptions.teams",
				icon: Building2,
				testId: "member-shell-nav-teams",
				aliases: ["team", "teams", "my teams", "team workspace", "workspace", "团队", "我的团队", "团队工作台", "所属团队"],
			},
		],
	},
	{
		id: "access",
		labelKey: "users.memberPortal.nav.groups.access",
		aliases: ["access", "usage", "integration", "接入与使用", "使用", "接入"],
		items: [
			{
				id: "setup-guide",
				url: "/member/setup-guide",
				labelKey: "users.memberPortal.nav.setupGuide",
				descriptionKey: "users.memberPortal.nav.descriptions.setupGuide",
				icon: BookOpen,
				testId: "member-shell-nav-setup-guide",
				aliases: [
					"setup",
					"guide",
					"connect",
					"connection",
					"sdk",
					"integration",
					"onboarding",
					"接入",
					"接入指引",
					"引导",
					"开始",
					"配置",
				],
			},
			{
				id: "keys",
				url: "/member/keys",
				labelKey: "users.memberPortal.nav.keys",
				descriptionKey: "users.memberPortal.nav.descriptions.keys",
				icon: KeyRound,
				testId: "member-shell-nav-keys",
				aliases: ["key", "keys", "virtual key", "api key", "secret", "密钥", "我的密钥", "虚拟密钥", "API 密钥"],
			},
			{
				id: "requests",
				url: "/member/requests",
				labelKey: "users.memberPortal.nav.requests",
				descriptionKey: "users.memberPortal.nav.descriptions.requests",
				icon: ClipboardList,
				testId: "member-shell-nav-requests",
				aliases: [
					"request",
					"requests",
					"application",
					"approval",
					"join team",
					"join",
					"申请",
					"我的申请",
					"成员申请",
					"加入团队",
					"审批",
				],
			},
			{
				id: "usage",
				url: "/member/usage",
				labelKey: "users.memberPortal.nav.usage",
				descriptionKey: "users.memberPortal.nav.descriptions.usage",
				icon: Activity,
				testId: "member-shell-nav-usage",
				aliases: ["usage", "cost", "spend", "quota", "billing", "stats", "用量", "成本", "花费", "账单", "额度"],
			},
			{
				id: "logs",
				url: "/member/logs",
				labelKey: "users.memberPortal.nav.logs",
				descriptionKey: "users.memberPortal.nav.descriptions.logs",
				icon: FileText,
				testId: "member-shell-nav-logs",
				aliases: ["log", "logs", "request logs", "history", "日志", "请求日志", "历史"],
			},
			{
				id: "models",
				url: "/member/models",
				labelKey: "users.memberPortal.nav.models",
				descriptionKey: "users.memberPortal.nav.descriptions.models",
				icon: Boxes,
				testId: "member-shell-nav-models",
				aliases: ["model", "models", "catalog", "pricing", "模型", "模型目录", "模型价格"],
			},
		],
	},
	{
		id: "account",
		labelKey: "users.memberPortal.nav.groups.account",
		aliases: ["account", "settings", "profile", "账户", "账号", "个人"],
		items: [
			{
				id: "settings",
				url: "/member/settings",
				labelKey: "users.memberPortal.nav.settings",
				descriptionKey: "users.memberPortal.nav.descriptions.settings",
				icon: Settings,
				testId: "member-shell-nav-settings",
				aliases: ["settings", "account", "profile", "password", "security", "设置", "账号设置", "个人资料", "密码", "安全"],
			},
		],
	},
];

export interface ResolvedMemberNavItem extends Omit<MemberNavItemDef, "labelKey" | "descriptionKey"> {
	labelKey: string;
	descriptionKey: string;
	title: string;
	description: string;
	sectionId: string;
}

export interface ResolvedMemberNavSection {
	id: string;
	titleKey: string;
	title: string;
	aliases: string[];
	items: ResolvedMemberNavItem[];
}

export function resolveMemberNavSections(translate: (key: string) => string): ResolvedMemberNavSection[] {
	return MEMBER_NAV_SECTIONS.map((section) => ({
		id: section.id,
		titleKey: section.labelKey,
		title: translate(section.labelKey),
		aliases: section.aliases ?? [],
		items: section.items.map((item) => ({
			id: item.id,
			url: item.url,
			labelKey: item.labelKey,
			descriptionKey: item.descriptionKey,
			icon: item.icon,
			testId: item.testId,
			aliases: item.aliases,
			title: translate(item.labelKey),
			description: translate(item.descriptionKey),
			sectionId: section.id,
		})),
	}));
}

const normalizeMemberPath = (pathname: string): string => {
	if (pathname.length > 1 && pathname.endsWith("/")) return pathname.replace(/\/+$/, "");
	return pathname || "/";
};

/** Whether a member nav URL is the active route (exact or path-prefix). */
export function isMemberNavRouteActive(url: string, pathname: string): boolean {
	const path = normalizeMemberPath(pathname);
	const normalizedUrl = normalizeMemberPath(url);
	if (path === normalizedUrl) return true;
	return path.startsWith(`${normalizedUrl}/`);
}

/** Resolve the single most-specific active member nav item id for `pathname`. */
export function resolveActiveMemberNavItemId(pathname: string, sections: ResolvedMemberNavSection[] = []): string | null {
	const path = normalizeMemberPath(pathname);
	const candidates = MEMBER_NAV_SECTIONS.flatMap((section) => section.items).filter((item) => isMemberNavRouteActive(item.url, path));
	if (candidates.length === 0) return null;
	return [...candidates].sort((a, b) => b.url.length - a.url.length)[0].id;
}

// ── Member breadcrumb mapping ────────────────────────────────────────────────

export interface MemberBreadcrumbSpec {
	id: string;
	/** i18n key in the `governance-ui` namespace. */
	titleKey: string;
	to?: string;
}

/**
 * Member portal breadcrumb hierarchy: Home > section > page. Home is hidden
 * on `/member/home`; `/member/teams/$teamId` renders Home > My teams > Team
 * workspace. Unknown member routes return `null`.
 */
export function resolveMemberBreadcrumbs(pathname: string): MemberBreadcrumbSpec[] | null {
	const path = normalizeMemberPath(pathname);
	if (path === "/member/home" || path === "/member") return null;

	const homeCrumb: MemberBreadcrumbSpec = {
		id: "home",
		titleKey: "users.memberPortal.nav.home",
		to: "/member/home",
	};

	if (/^\/member\/teams\/[^/]+(?:\/.*)?$/.test(path)) {
		return [
			homeCrumb,
			{ id: "item:teams", titleKey: "users.memberPortal.nav.teams", to: "/member/teams" },
			{ id: "team-workspace", titleKey: "users.memberPortal.breadcrumbs.teamWorkspace" },
		];
	}

	for (const section of MEMBER_NAV_SECTIONS) {
		for (const item of section.items) {
			if (normalizeMemberPath(item.url) !== path) continue;
			return [homeCrumb, { id: `section:${section.id}`, titleKey: section.labelKey }, { id: `item:${item.id}`, titleKey: item.labelKey }];
		}
	}

	return null;
}

// ── Team helpers + search ────────────────────────────────────────────────────

export interface MemberTeamLike {
	id?: string;
	name?: string;
	role?: string;
	team_id?: string;
	team_name?: string;
	role_in_team?: string;
	status?: string;
}

export interface NormalizedMemberTeam {
	teamID: string;
	teamName: string;
	role: string;
	/** Workspace entry is only available to owners/admins. */
	canManageWorkspace: boolean;
}

export function normalizeMemberTeamMembership(team: MemberTeamLike): NormalizedMemberTeam {
	const teamID = team.id ?? team.team_id ?? "";
	const teamName = team.name || team.team_name || team.team_id || teamID;
	const role = team.role ?? team.role_in_team ?? "";
	return {
		teamID,
		teamName,
		role,
		canManageWorkspace: role === "owner" || role === "admin",
	};
}

export interface MemberSearchEntry {
	/** Stable identity used as the cmdk value and test id suffix. */
	id: string;
	kind: "nav" | "team";
	groupId: string;
	groupTitle: string;
	title: string;
	description?: string;
	aliases: string[];
	/** Clean destination path (no query/hash/token). */
	href: string;
	itemId?: string;
	testId: string;
	order: number;
}

const testIdSafe = (value: string) => value.replace(/[^a-zA-Z0-9]+/g, "-");

export function buildMemberSearchEntries(sections: ResolvedMemberNavSection[]): MemberSearchEntry[] {
	const entries: MemberSearchEntry[] = [];
	let order = 0;
	for (const section of sections) {
		for (const item of section.items) {
			entries.push({
				id: `member-nav:${item.id}`,
				kind: "nav",
				groupId: section.id,
				groupTitle: section.title,
				title: item.title,
				description: item.description,
				aliases: [...(item.aliases ?? []), ...section.aliases],
				href: item.url,
				itemId: item.id,
				testId: `member-command-palette-item-nav-${testIdSafe(item.id)}`,
				order: order++,
			});
		}
	}
	return entries;
}

export interface MemberTeamSearchOptions {
	groupTitle: string;
	roleLabel: (role: string) => string;
	groupAliases?: string[];
}

/**
 * Manager-only team workspace destinations for the member quick palette.
 * Ordinary members (or teams with missing ids) are omitted so no inaccessible
 * workspace link is exposed.
 */
export function buildMemberTeamSearchEntries(
	teams: MemberTeamLike[],
	options: MemberTeamSearchOptions,
	startOrder = 0,
): MemberSearchEntry[] {
	const entries: MemberSearchEntry[] = [];
	const seen = new Set<string>();
	let order = startOrder;
	for (const raw of teams) {
		const team = normalizeMemberTeamMembership(raw);
		if (!team.teamID || !team.canManageWorkspace || seen.has(team.teamID)) continue;
		seen.add(team.teamID);
		const roleText = options.roleLabel(team.role);
		entries.push({
			id: `member-team:${team.teamID}`,
			kind: "team",
			groupId: "teams",
			groupTitle: options.groupTitle,
			title: team.teamName,
			description: roleText,
			aliases: [
				"team workspace",
				"team",
				"workspace",
				"manage team",
				"团队工作台",
				"团队",
				"管理团队",
				team.teamName,
				...(options.groupAliases ?? []),
			],
			href: `/member/teams/${encodeURIComponent(team.teamID)}`,
			testId: `member-command-palette-item-team-${testIdSafe(team.teamID)}`,
			order: order++,
		});
	}
	return entries;
}

interface MemberSearchField {
	weight: number;
	values: string[];
}

const boundaryPattern = /[\s/\-_.,:;()]+/;

const fieldsOf = (entry: MemberSearchEntry): MemberSearchField[] => [
	{ weight: 400, values: [entry.title] },
	{ weight: 300, values: entry.aliases },
	{ weight: 200, values: entry.description ? [entry.description] : [] },
	{ weight: 150, values: [entry.groupTitle] },
	{ weight: 100, values: [entry.href] },
	{ weight: 50, values: [entry.id] },
];

const tokenScore = (entry: MemberSearchEntry, fields: MemberSearchField[], token: string): number => {
	let best = 0;
	for (const field of fields) {
		for (const raw of field.values) {
			if (!raw) continue;
			const value = raw.toLowerCase();
			const index = value.indexOf(token);
			if (index < 0) continue;
			let score = field.weight;
			if (value === token) score += 80;
			else if (index === 0) score += 50;
			else if (index > 0 && boundaryPattern.test(value[index - 1])) score += 20;
			if (score > best) best = score;
		}
	}
	return best;
};

export function scoreMemberSearchEntry(entry: MemberSearchEntry, query: string): number | null {
	const tokens = tokenizeSearchQuery(query);
	if (tokens.length === 0) return 0;
	const fields = fieldsOf(entry);
	let total = 0;
	for (const token of tokens) {
		const score = tokenScore(entry, fields, token);
		if (score === 0) return null;
		total += score;
	}
	return total;
}

/** Filter + rank member navigation/team entries (multi-token AND, bilingual). */
export function searchMemberEntries(entries: MemberSearchEntry[], query: string): MemberSearchEntry[] {
	const tokens = tokenizeSearchQuery(query);
	if (tokens.length === 0) return [...entries].sort((a, b) => a.order - b.order);

	const scored: { entry: MemberSearchEntry; score: number }[] = [];
	for (const entry of entries) {
		const score = scoreMemberSearchEntry(entry, query);
		if (score !== null) scored.push({ entry, score });
	}
	scored.sort((a, b) => {
		if (b.score !== a.score) return b.score - a.score;
		return a.entry.order - b.entry.order;
	});
	return scored.map((row) => row.entry);
}

export interface MemberSearchGroup {
	groupId: string;
	groupTitle: string;
	entries: MemberSearchEntry[];
}

export function groupMemberSearchEntries(entries: MemberSearchEntry[]): MemberSearchGroup[] {
	const groups: MemberSearchGroup[] = [];
	const byId = new Map<string, MemberSearchGroup>();
	for (const entry of entries) {
		let group = byId.get(entry.groupId);
		if (!group) {
			group = { groupId: entry.groupId, groupTitle: entry.groupTitle, entries: [] };
			byId.set(entry.groupId, group);
			groups.push(group);
		}
		group.entries.push(entry);
	}
	return groups;
}

/** Normalize a query for the member palette empty-state check. */
export const isMemberSearchQueryEmpty = (query: string) => normalizeSearchText(query).length === 0;

// ── Quick navigation event bridge ────────────────────────────────────────────

export const MEMBER_COMMAND_PALETTE_OPEN_EVENT = "celer-route:member-command-palette-open";

export const openMemberCommandPalette = () => {
	if (typeof window === "undefined") return;
	window.dispatchEvent(new CustomEvent(MEMBER_COMMAND_PALETTE_OPEN_EVENT));
};