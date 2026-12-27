// @vitest-environment jsdom
//
// N4 — member portal navigation registry, My Teams page, invitation badge,
// responsive shell, member breadcrumb, and member quick-navigation palette.
import { act, cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import React from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

const mocks = vi.hoisted(() => ({
	pathname: "/member/home",
	locale: "en",
	isMobile: false,
	navigate: vi.fn(),
	logout: vi.fn(() => ({ unwrap: () => Promise.resolve() })),
	refetch: vi.fn(),
	toastSuccess: vi.fn(),
	toastError: vi.fn(),
	me: {
		data: undefined as
			| {
					user: { id: string; email: string; display_name: string; role: "admin" | "member" };
					teams: { id?: string; name?: string; role?: string; team_id?: string; team_name?: string; role_in_team?: string }[];
					is_admin: boolean;
			  }
			| undefined,
		isLoading: false,
		isFetching: false,
		isError: false,
		error: undefined as unknown,
	},
	invitations: {
		data: { pending_count: 2, invitations: [], total: 2, limit: 1, offset: 0 } as
			| { pending_count: number; invitations: unknown[]; total: number; limit: number; offset: number }
			| undefined,
		isError: false,
		error: undefined as unknown,
	},
	invitationQueryCalls: [] as { params: unknown; options: Record<string, unknown> }[],
}));

vi.mock("react-i18next", async () => {
	const commonEn = (await import("@/locales/en/common.json")).default as Record<string, unknown>;
	const commonZh = (await import("@/locales/zh-CN/common.json")).default as Record<string, unknown>;
	const govEn = (await import("@/locales/en/governance-ui.json")).default as Record<string, unknown>;
	const govZh = (await import("@/locales/zh-CN/governance-ui.json")).default as Record<string, unknown>;
	const lookup = (dict: Record<string, unknown>, key: string): unknown =>
		key.split(".").reduce<unknown>((value, part) => {
			if (value && typeof value === "object") return (value as Record<string, unknown>)[part];
			return undefined;
		}, dict);
	const translateWith = (dict: Record<string, unknown>) => (key: string, options?: Record<string, unknown>) => {
		let value: unknown;
		if (typeof options?.count === "number") {
			const plural = options.count === 1 ? `${key}_one` : `${key}_other`;
			value = lookup(dict, plural) ?? lookup(dict, key);
		} else {
			value = lookup(dict, key);
		}
		if (typeof value !== "string") {
			return typeof options?.defaultValue === "string" ? options.defaultValue : key;
		}
		return value.replace(/\{\{(\w+)\}\}/g, (_match, name: string) => String(options?.[name] ?? ""));
	};
	return {
		initReactI18next: { type: "3rdParty", init: () => {} },
		useTranslation: (ns?: string) => {
			const isGov = ns === "governance-ui";
			const dict = isGov ? (mocks.locale === "zh-CN" ? govZh : govEn) : mocks.locale === "zh-CN" ? commonZh : commonEn;
			return {
				t: translateWith(dict),
				i18n: { language: mocks.locale, changeLanguage: () => Promise.resolve() },
			};
		},
		Trans: ({ children }: { children: React.ReactNode }) => children,
	};
});

vi.mock("@tanstack/react-router", async () => {
	const R = await import("react");
	return {
		Link: R.forwardRef(function MockLink(props: Record<string, unknown>, ref: React.Ref<HTMLAnchorElement>) {
			const { to, params, children, ...rest } = props as {
				to?: string;
				params?: Record<string, string>;
				children?: React.ReactNode;
			} & Record<string, unknown>;
			let href = to ?? "#";
			if (params) {
				for (const [key, value] of Object.entries(params)) {
					href = href.replace(`$${key}`, value);
				}
			}
			return (
				<a ref={ref} href={href} {...rest}>
					{children}
				</a>
			);
		}),
		Outlet: () => <div data-testid="member-outlet" />,
		useLocation: (options?: { select?: (location: { pathname: string }) => unknown }) => {
			const location = { pathname: mocks.pathname, searchStr: "" };
			return options?.select ? options.select(location) : location;
		},
		useNavigate: () => mocks.navigate,
	};
});

vi.mock("@/lib/store", () => ({
	useMemberMeQuery: () => ({ ...mocks.me, refetch: mocks.refetch }),
	useMemberLogoutMutation: () => [mocks.logout, { isLoading: false }],
	useListMemberInvitationsQuery: (params: unknown, options: Record<string, unknown>) => {
		mocks.invitationQueryCalls.push({ params, options });
		return { data: mocks.invitations.data, isError: mocks.invitations.isError, error: mocks.invitations.error };
	},
	getErrorMessage: (error: unknown) => (error instanceof Error ? error.message : String(error)),
}));

vi.mock("@/app/member/views/joinTeamSheet", () => ({
	JoinTeamSheet: ({ open }: { open: boolean }) => (open ? <div data-testid="mock-join-team-sheet" /> : null),
}));

vi.mock("@/components/notifications/notificationBell", async () => {
	const R = await import("react");
	return {
		NotificationBell: ({ testIdPrefix }: { testIdPrefix: string }) =>
			R.createElement("button", { type: "button", "data-testid": `${testIdPrefix}-bell`, "aria-label": "Notifications" }, "bell"),
	};
});

vi.mock("@/hooks/use-mobile", () => ({
	useIsMobile: () => mocks.isMobile,
}));

vi.mock("@/lib/hooks/useBranding", () => ({
	useBranding: () => ({ logoSrc: "/logo.svg", iconSrc: "/icon.svg", logoAlt: "celer-route" }),
}));

vi.mock("next-themes", () => ({
	useTheme: () => ({ resolvedTheme: "light", setTheme: vi.fn() }),
}));

vi.mock("@/lib/i18n/useLocale", () => ({
	useLocale: () => ({
		locale: mocks.locale,
		setLocale: (locale: string) => {
			mocks.locale = locale;
		},
		availableLocales: ["en", "zh-CN"],
	}),
}));

vi.mock("@/lib/i18n/config", () => ({
	LOCALE_LABELS: { en: "English", "zh-CN": "简体中文" },
	SUPPORTED_LOCALES: ["en", "zh-CN"],
}));

vi.mock("sonner", () => ({
	toast: { success: mocks.toastSuccess, error: mocks.toastError },
}));

import MemberTeamsView from "@/app/member/teams/views/memberTeamsView";
import { MemberShell } from "@/app/member/views/memberShell";
import { MemberCommandPalette } from "@/components/memberCommandPalette";
import {
	MEMBER_NAV_SECTIONS,
	buildMemberSearchEntries,
	buildMemberTeamSearchEntries,
	groupMemberSearchEntries,
	isMemberNavRouteActive,
	openMemberCommandPalette,
	resolveActiveMemberNavItemId,
	resolveMemberBreadcrumbs,
	resolveMemberNavSections,
	searchMemberEntries,
} from "@/lib/navigation/memberNav";
import govEnRaw from "@/locales/en/governance-ui.json";
import govZhRaw from "@/locales/zh-CN/governance-ui.json";

const dictLookup = (dict: Record<string, unknown>, key: string) => {
	const value = key.split(".").reduce<unknown>((acc, part) => {
		if (acc && typeof acc === "object") return (acc as Record<string, unknown>)[part];
		return undefined;
	}, dict);
	return typeof value === "string" ? value : key;
};

const resetMocks = () => {
	mocks.pathname = "/member/home";
	mocks.locale = "en";
	mocks.isMobile = false;
	mocks.navigate.mockReset();
	mocks.logout.mockReset();
	mocks.logout.mockImplementation(() => ({ unwrap: () => Promise.resolve() }));
	mocks.refetch.mockReset();
	mocks.toastSuccess.mockReset();
	mocks.toastError.mockReset();
	mocks.me = {
		data: {
			user: { id: "u1", email: "member@example.com", display_name: "Member One", role: "member" },
			teams: [{ id: "team-1", name: "Platform", role: "member" }],
			is_admin: false,
		},
		isLoading: false,
		isFetching: false,
		isError: false,
		error: undefined,
	};
	mocks.invitations = {
		data: { pending_count: 2, invitations: [], total: 2, limit: 1, offset: 0 },
		isError: false,
		error: undefined,
	};
	mocks.invitationQueryCalls = [];
};

beforeEach(() => {
	resetMocks();
	Object.defineProperty(Element.prototype, "scrollIntoView", {
		writable: true,
		configurable: true,
		value: vi.fn(),
	});
});
afterEach(cleanup);

describe("member navigation registry & search (N4)", () => {
	it("groups member navigation in the intended order and preserves legacy test ids", () => {
		expect(MEMBER_NAV_SECTIONS.map((section) => section.id)).toEqual(["workspace", "access", "account"]);
		expect(MEMBER_NAV_SECTIONS[0].items.map((item) => item.id)).toEqual(["home", "invitations", "teams"]);
		expect(MEMBER_NAV_SECTIONS[1].items.map((item) => item.id)).toEqual(["setup-guide", "keys", "requests", "usage", "logs", "models"]);
		expect(MEMBER_NAV_SECTIONS[2].items.map((item) => item.id)).toEqual(["settings"]);

		const testIds = MEMBER_NAV_SECTIONS.flatMap((section) => section.items.map((item) => item.testId));
		for (const legacy of [
			"member-shell-nav-home",
			"member-shell-nav-invitations",
			"member-shell-nav-keys",
			"member-shell-nav-requests",
			"member-shell-nav-usage",
			"member-shell-nav-logs",
			"member-shell-nav-models",
			"member-shell-nav-settings",
			"member-shell-nav-setup-guide",
		]) {
			expect(testIds).toContain(legacy);
		}
		expect(testIds).toContain("member-shell-nav-teams");
	});

	it("resolves active item uniquely and supports route prefixes for team workspaces", () => {
		expect(isMemberNavRouteActive("/member/teams", "/member/teams/team-1")).toBe(true);
		expect(isMemberNavRouteActive("/member/keys", "/member/keys-extra")).toBe(false);
		expect(resolveActiveMemberNavItemId("/member/teams/team-1")).toBe("teams");
		expect(resolveActiveMemberNavItemId("/member/settings")).toBe("settings");
		expect(resolveActiveMemberNavItemId("/member/unknown")).toBeNull();
	});

	it("builds member breadcrumb trails and hides home/unknown", () => {
		expect(resolveMemberBreadcrumbs("/member/home")).toBeNull();
		expect(resolveMemberBreadcrumbs("/member")).toBeNull();
		expect(resolveMemberBreadcrumbs("/member/unknown")).toBeNull();

		expect(resolveMemberBreadcrumbs("/member/keys")).toEqual([
			{ id: "home", titleKey: "users.memberPortal.nav.home", to: "/member/home" },
			{ id: "section:access", titleKey: "users.memberPortal.nav.groups.access" },
			{ id: "item:keys", titleKey: "users.memberPortal.nav.keys" },
		]);
		expect(resolveMemberBreadcrumbs("/member/teams/team-1")).toEqual([
			{ id: "home", titleKey: "users.memberPortal.nav.home", to: "/member/home" },
			{ id: "item:teams", titleKey: "users.memberPortal.nav.teams", to: "/member/teams" },
			{ id: "team-workspace", titleKey: "users.memberPortal.breadcrumbs.teamWorkspace" },
		]);
	});

	it("searches bilingual aliases and only exposes manager team workspaces", () => {
		const t = (key: string) => dictLookup(govEnRaw as Record<string, unknown>, key);
		const sections = resolveMemberNavSections(t);
		const navEntries = buildMemberSearchEntries(sections);
		const teamEntries = buildMemberTeamSearchEntries(
			[
				{ id: "team-owner", name: "Platform", role: "owner" },
				{ id: "team-admin", name: "Infra", role: "admin" },
				{ id: "team-member", name: "Readonly", role: "member" },
			],
			{ groupTitle: t("users.memberPortal.nav.groups.teamsWorkspace"), roleLabel: (role) => t(`teams.role_${role}`) },
			navEntries.length,
		);
		const all = [...navEntries, ...teamEntries];

		expect(navEntries.map((entry) => entry.order)).toEqual([...navEntries.map((entry) => entry.order)].sort((a, b) => a - b));
		expect(searchMemberEntries(all, "团队邀请")[0].itemId).toBe("invitations");
		expect(searchMemberEntries(all, "invite")[0].itemId).toBe("invitations");
		expect(searchMemberEntries(all, "接入指引")[0].itemId).toBe("setup-guide");
		expect(searchMemberEntries(all, "approval")[0].itemId).toBe("requests");
		expect(searchMemberEntries(all, "quota")[0].itemId).toBe("usage");
		expect(searchMemberEntries(all, "zzzz-no-match")).toEqual([]);

		const teamHits = searchMemberEntries(all, "Platform");
		expect(teamHits).toHaveLength(1);
		expect(teamHits[0]).toMatchObject({ kind: "team", href: "/member/teams/team-owner" });
		expect(searchMemberEntries(all, "Readonly")).toEqual([]);
		expect(all.some((entry) => entry.id === "member-team:team-member")).toBe(false);

		const grouped = groupMemberSearchEntries(searchMemberEntries(all, ""));
		expect(grouped.map((group) => group.groupId)).toEqual(["workspace", "access", "account", "teams"]);
	});

	it("has zh-CN labels for every new member navigation and breadcrumb key", () => {
		const tEn = (key: string) => dictLookup(govEnRaw as Record<string, unknown>, key);
		const tZh = (key: string) => dictLookup(govZhRaw as Record<string, unknown>, key);
		expect(tZh("users.memberPortal.nav.teams")).toBe("我的团队");
		expect(tZh("users.memberPortal.nav.groups.workspace")).toBe("工作台");
		expect(tZh("users.memberPortal.breadcrumbs.teamWorkspace")).toBe("团队工作台");
		expect(tZh("users.memberPortal.quickNav.placeholder")).not.toBe(tEn("users.memberPortal.quickNav.placeholder"));
		expect(tEn("users.memberPortal.nav.setupGuide")).toBe("Setup guide");
	});
});

describe("MemberTeamsView — /member/teams (N4)", () => {
	it("lists teams, localized roles, and workspace links only for owner/admin", () => {
		mocks.me.data = {
			user: { id: "u1", email: "manager@example.com", display_name: "Manager", role: "admin" },
			teams: [
				{ id: "team-owner", name: "Owners", role: "owner" },
				{ id: "team-admin", name: "Admins", role: "admin" },
				{ id: "team-member", name: "Members", role: "member" },
			],
			is_admin: true,
		};
		render(<MemberTeamsView />);

		expect(screen.getByTestId("member-teams-title").textContent).toContain("My teams");
		expect(screen.getByTestId("member-teams-count").textContent).toContain("3 teams");
		expect(screen.getByTestId("member-teams-row-team-owner")).toBeTruthy();
		expect(screen.getByTestId("member-teams-role-team-owner").textContent).toBe("Owner");
		expect(screen.getByTestId("member-teams-workspace-team-owner").getAttribute("href")).toBe("/member/teams/team-owner");
		expect(screen.getByTestId("member-teams-workspace-team-admin").getAttribute("href")).toBe("/member/teams/team-admin");
		expect(screen.queryByTestId("member-teams-workspace-team-member")).toBeNull();
		expect(screen.getByTestId("member-teams-member-hint-team-member").textContent).toContain("Only team owners and admins");
		expect(document.querySelector('a[href^="/workspace"]')).toBeNull();
	});

	it("shows an actionable empty state with join and invitation links", () => {
		mocks.me.data = {
			user: { id: "u1", email: "new@example.com", display_name: "New", role: "member" },
			teams: [],
			is_admin: false,
		};
		render(<MemberTeamsView />);

		expect(screen.getByTestId("member-teams-empty")).toBeTruthy();
		expect(screen.getByTestId("member-teams-invitations-link").getAttribute("href")).toBe("/member/invitations");
		expect(screen.getByTestId("member-teams-home-link").getAttribute("href")).toBe("/member/home");
		fireEvent.click(screen.getByTestId("member-teams-join-team"));
		expect(screen.getByTestId("mock-join-team-sheet")).toBeTruthy();
	});

	it("shows a clear error state with retry and no leaked data on 401/403 failures", () => {
		mocks.me = {
			data: undefined,
			isLoading: false,
			isFetching: false,
			isError: true,
			error: new Error("Forbidden"),
		};
		render(<MemberTeamsView />);

		expect(screen.getByTestId("member-teams-error").textContent).toContain("Failed to load your teams");
		expect(screen.getByTestId("member-teams-error").textContent).toContain("Forbidden");
		expect(screen.queryByTestId("member-teams-list")).toBeNull();
		fireEvent.click(screen.getByTestId("member-teams-retry"));
		expect(mocks.refetch).toHaveBeenCalled();
	});
});

describe("MemberShell — grouped nav, badge, breadcrumb, responsive (N4)", () => {
	it("renders grouped sections, all legacy test ids, unique active aria-current, email/role and controls", () => {
		mocks.pathname = "/member/keys";
		render(<MemberShell />);

		expect(screen.getByTestId("member-shell-nav-section-workspace").textContent).toContain("Workspace");
		expect(screen.getByTestId("member-shell-nav-section-access").textContent).toContain("Access & usage");
		expect(screen.getByTestId("member-shell-nav-section-account").textContent).toContain("Account");
		for (const testId of [
			"member-shell-nav-home",
			"member-shell-nav-invitations",
			"member-shell-nav-teams",
			"member-shell-nav-setup-guide",
			"member-shell-nav-keys",
			"member-shell-nav-requests",
			"member-shell-nav-usage",
			"member-shell-nav-logs",
			"member-shell-nav-models",
			"member-shell-nav-settings",
		]) {
			expect(screen.getByTestId(testId)).toBeTruthy();
		}

		const active = document.querySelectorAll('[data-member-nav-id][aria-current="page"]');
		expect(active).toHaveLength(1);
		expect(active[0].getAttribute("data-testid")).toBe("member-shell-nav-keys");

		expect(screen.getByTestId("member-shell-email").textContent).toBe("member@example.com");
		expect(screen.getByTestId("member-shell-role").textContent).toBe("Member");
		expect(screen.getByTestId("member-notification-bell")).toBeTruthy();
		expect(screen.getByTestId("theme-toggle-trigger")).toBeTruthy();
		expect(screen.getByTestId("language-switcher-trigger")).toBeTruthy();
		expect(screen.getByTestId("member-shell-signout")).toBeTruthy();
		const paletteTrigger = screen.getByTestId("member-shell-command-palette-trigger");
		expect(paletteTrigger).toBeTruthy();
		fireEvent.click(paletteTrigger);
		expect(screen.getByTestId("member-command-palette")).toBeTruthy();
		expect(screen.queryByTestId("command-palette")).toBeNull();
		fireEvent.keyDown(screen.getByTestId("member-command-palette-input"), { key: "Escape" });
		expect(document.querySelector('a[href^="/workspace"]')).toBeNull();
	});

	it("shows the pending invitations badge only for positive counts and degrades silently on errors", () => {
		const { rerender } = render(<MemberShell />);
		expect(screen.getByTestId("member-shell-nav-invitations-badge").textContent).toBe("2");
		expect(screen.getByTestId("member-shell-nav-invitations-badge").getAttribute("aria-label")).toBe("2 pending invitations");

		mocks.invitations.data = { pending_count: 0, invitations: [], total: 0, limit: 1, offset: 0 };
		rerender(<MemberShell />);
		expect(screen.queryByTestId("member-shell-nav-invitations-badge")).toBeNull();

		mocks.invitations = { data: undefined, isError: true, error: new Error("boom") };
		rerender(<MemberShell />);
		expect(screen.queryByTestId("member-shell-nav-invitations-badge")).toBeNull();
		expect(screen.getByTestId("member-shell")).toBeTruthy();
	});

	it("skips the invitations query until /member/me has a signed-in user", () => {
		mocks.me = { data: undefined, isLoading: true, isFetching: false, isError: false, error: undefined };
		render(<MemberShell />);
		expect(mocks.invitationQueryCalls.length).toBeGreaterThan(0);
		expect(mocks.invitationQueryCalls.every((call) => call.options.skip === true)).toBe(true);

		cleanup();
		resetMocks();
		render(<MemberShell />);
		expect(mocks.invitationQueryCalls.at(-1)?.options.skip).toBe(false);
		expect(mocks.invitationQueryCalls.at(-1)?.params).toEqual({ status: "pending", limit: 1, offset: 0 });
	});

	it("renders member breadcrumbs per route, hides on home/unknown, and follows language switches", () => {
		mocks.pathname = "/member/keys";
		const { container, rerender } = render(<MemberShell />);
		const nav = screen.getByRole("navigation", { name: "Breadcrumb" });
		expect(nav.getAttribute("data-testid")).toBe("member-breadcrumb");
		expect(document.querySelectorAll('nav[aria-label="Breadcrumb"]')).toHaveLength(1);
		expect(screen.getByTestId("member-breadcrumb-link-home").getAttribute("href")).toBe("/member/home");
		expect(screen.getByTestId("member-breadcrumb-current").textContent).toBe("My keys");

		mocks.locale = "zh-CN";
		rerender(<MemberShell />);
		expect(screen.getByTestId("member-breadcrumb-current").textContent).toBe("我的密钥");
		expect(screen.getByTestId("member-breadcrumb-link-home").textContent).toBe("首页");
		expect(screen.getByTestId("member-shell-nav-teams").textContent).toContain("我的团队");
		expect(screen.getByTestId("member-shell-nav-section-access").textContent).toContain("接入与使用");

		mocks.pathname = "/member/teams/team-1";
		rerender(<MemberShell />);
		expect(screen.getByTestId("member-breadcrumb-current").textContent).toBe("团队工作台");
		expect(screen.getByTestId("member-breadcrumb-link-item:teams").getAttribute("href")).toBe("/member/teams");

		mocks.pathname = "/member/home";
		rerender(<MemberShell />);
		expect(container.querySelector('nav[aria-label="Breadcrumb"]')).toBeNull();

		mocks.pathname = "/member/unknown";
		rerender(<MemberShell />);
		expect(container.querySelector('nav[aria-label="Breadcrumb"]')).toBeNull();
	});

	it("uses a scrollable compact nav and account dropdown on mobile while keeping data/controls accessible", async () => {
		mocks.isMobile = true;
		mocks.pathname = "/member/keys";
		render(<MemberShell />);

		const nav = screen.getByTestId("member-shell-nav");
		expect(nav.className).toContain("overflow-x-auto");
		for (const testId of [
			"member-shell-nav-home",
			"member-shell-nav-invitations",
			"member-shell-nav-teams",
			"member-shell-nav-setup-guide",
			"member-shell-nav-keys",
			"member-shell-nav-requests",
			"member-shell-nav-usage",
			"member-shell-nav-logs",
			"member-shell-nav-models",
			"member-shell-nav-settings",
		]) {
			const link = screen.getByTestId(testId);
			expect(link.className).toContain("min-h-10");
			expect(link.className).toContain("shrink-0");
		}
		expect(screen.getByTestId("member-notification-bell")).toBeTruthy();
		expect(screen.getByTestId("theme-toggle-trigger").className).toContain("h-10");
		expect(screen.getByTestId("language-switcher-trigger").className).toContain("h-10");
		expect(screen.getByTestId("member-shell-command-palette-trigger")).toBeTruthy();
		expect(screen.queryByTestId("member-shell-email")).toBeNull();

		const trigger = screen.getByTestId("member-shell-account-menu-trigger");
		fireEvent.pointerDown(trigger, { button: 0, ctrlKey: false });
		fireEvent.click(trigger);
		await screen.findByTestId("member-shell-account-menu");
		expect(screen.getByTestId("member-shell-email").textContent).toBe("member@example.com");
		expect(screen.getByTestId("member-shell-role").textContent).toBe("Member");
		expect(screen.getByTestId("member-shell-signout")).toBeTruthy();
	});

	it("signs out from the shell and returns to the member login surface", async () => {
		render(<MemberShell />);
		fireEvent.click(screen.getByTestId("member-shell-signout"));
		await waitFor(() => expect(mocks.logout).toHaveBeenCalled());
		expect(mocks.navigate).toHaveBeenCalledWith({ to: "/member" });
	});
});

describe("MemberCommandPalette (N4)", () => {
	const teams = [
		{ id: "team-owner", name: "Platform", role: "owner" },
		{ id: "team-member", name: "Readonly", role: "member" },
	];

	it("opens with Ctrl+K and the shell trigger, searches bilingual aliases, and navigates", () => {
		render(<MemberCommandPalette teams={teams} />);

		fireEvent.keyDown(window, { key: "k", ctrlKey: true });
		expect(screen.getByTestId("member-command-palette")).toBeTruthy();
		expect(screen.queryByTestId("command-palette")).toBeNull();
		expect(screen.getByTestId("member-command-palette-group-workspace")).toBeTruthy();
		expect(screen.getByTestId("member-command-palette-group-access")).toBeTruthy();
		expect(screen.getByTestId("member-command-palette-group-account")).toBeTruthy();
		expect(screen.getByTestId("member-command-palette-group-teams")).toBeTruthy();
		expect(screen.queryByTestId("member-command-palette-item-team-team-member")).toBeNull();

		const input = screen.getByTestId("member-command-palette-input");
		fireEvent.change(input, { target: { value: "邀请" } });
		expect(screen.getByTestId("member-command-palette-item-nav-invitations")).toBeTruthy();

		fireEvent.change(input, { target: { value: "Platform" } });
		const teamItem = screen.getByTestId("member-command-palette-item-team-team-owner");
		fireEvent.click(teamItem);
		expect(mocks.navigate).toHaveBeenCalledWith({ href: "/member/teams/team-owner" });
		expect(screen.queryByTestId("member-command-palette")).toBeNull();

		// Re-open via the exported bridge (used by the shell header button).
		act(() => openMemberCommandPalette());
		expect(screen.getByTestId("member-command-palette")).toBeTruthy();
	});

	it("shows the empty state for unmatched queries and has no team group without manager teams", () => {
		mocks.isMobile = false;
		render(<MemberCommandPalette teams={[{ id: "team-member", name: "Readonly", role: "member" }]} />);
		act(() => openMemberCommandPalette());

		expect(screen.queryByTestId("member-command-palette-group-teams")).toBeNull();
		fireEvent.change(screen.getByTestId("member-command-palette-input"), { target: { value: "zzzz-no-match" } });
		expect(screen.getByTestId("member-command-palette-empty")).toBeTruthy();
	});
});