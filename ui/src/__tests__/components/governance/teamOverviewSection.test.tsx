// @vitest-environment jsdom
//
// T2 — team overview: readiness checklist, summary metrics, cross-page links,
// and graceful loading/error degradation for each query.
import { render, screen } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import type { ReactNode } from "react";
import type { Team } from "@/lib/types/governance";

const state = vi.hoisted(() => {
	const query = <T,>(data: T | undefined) => ({
		data,
		isLoading: false,
		isError: false,
		error: undefined as unknown,
	});
	return {
		members: query({ members: [] as Array<Record<string, unknown>>, total: 0 }),
		invitationsPending: query({ invitations: [] as Array<Record<string, unknown>>, total: 0, limit: 50, offset: 0 }),
		invitationsAll: query({ invitations: [] as Array<Record<string, unknown>>, total: 0, limit: 50, offset: 0 }),
		keyRequests: query({ key_requests: [] as Array<Record<string, unknown>>, total: 0, limit: 1, offset: 0 }),
		usage: query({ team_id: "team-1", period: { start: "", end: "" }, rows: [] as Array<Record<string, unknown>>, currency: "USD" }),
		sharedKeys: query({ virtual_keys: [] as Array<Record<string, unknown>> }),
		modelPolicies: query([] as Array<Record<string, unknown>>),
		pricingProfiles: query({ rows: [] as Array<Record<string, unknown>> }),
	};
});

vi.mock("@/lib/store", () => ({
	useListTeamMembersQuery: () => state.members,
	useListTeamInvitationsQuery: (params?: { status?: string }) =>
		params?.status === "pending" ? state.invitationsPending : state.invitationsAll,
	useListAllKeyRequestsQuery: () => state.keyRequests,
	useGetCostByMemberQuery: () => state.usage,
	useGetVirtualKeysQuery: () => state.sharedKeys,
	useListTeamModelPoliciesQuery: () => state.modelPolicies,
	useListTeamPricingProfilesQuery: () => state.pricingProfiles,
	getErrorMessage: (error: unknown) => String(error),
}));

vi.mock("@tanstack/react-router", () => ({
	Link: ({
		to,
		search,
		params,
		children,
		...rest
	}: {
		to: string;
		search?: Record<string, string | number | string[] | number[]>;
		params?: Record<string, string>;
		children?: ReactNode;
	}) => {
		const resolved = to.replace(/\$\w+/g, (k) => params?.[k.slice(1)] ?? k);
		const query = search
			? `?${new URLSearchParams(
					Object.entries(search).map(([key, value]) => [key, Array.isArray(value) ? value.join(",") : String(value)]),
				).toString()}`
			: "";
		return (
			<a href={`${resolved}${query}`} {...rest}>
				{children}
			</a>
		);
	},
}));

vi.mock("react-i18next", async (importOriginal) => {
	const actual = await importOriginal<typeof import("react-i18next")>();
	return {
		...actual,
		useTranslation: () => ({
			t: (key: string, opts?: Record<string, unknown>) => {
				if (opts && Object.keys(opts).length > 0) {
					return `${key}:${Object.values(opts).join("/")}`;
				}
				return key;
			},
			i18n: { language: "en", options: { ns: [] }, services: {} },
		}),
		Trans: ({ children }: { children: ReactNode }) => children,
	};
});

import TeamOverviewSection from "@/app/workspace/governance/teams/$teamId/views/teamOverviewSection";

function okQuery<T>(data: T) {
	return { data, isLoading: false, isError: false, error: undefined };
}

function errorQuery() {
	return { data: undefined, isLoading: false, isError: true, error: new Error("boom") };
}

function loadingQuery() {
	return { data: undefined, isLoading: true, isError: false, error: undefined };
}

const baseTeam: Team = { id: "team-1", name: "Team One" };

function resetState() {
	state.members = okQuery({ members: [], total: 0 });
	state.invitationsPending = okQuery({ invitations: [], total: 0, limit: 50, offset: 0 });
	state.invitationsAll = okQuery({ invitations: [], total: 0, limit: 50, offset: 0 });
	state.keyRequests = okQuery({ key_requests: [], total: 0, limit: 1, offset: 0 });
	state.usage = okQuery({ team_id: "team-1", period: { start: "", end: "" }, rows: [], currency: "USD" });
	state.sharedKeys = okQuery({ virtual_keys: [] });
	state.modelPolicies = okQuery([]);
	state.pricingProfiles = okQuery({ rows: [] });
}

describe("TeamOverviewSection — readiness and metrics", () => {
	beforeEach(resetState);

	it("surfaces a missing shared key as the first-screen blocker and keeps an empty team readable", () => {
		render(<TeamOverviewSection team={baseTeam} teamId="team-1" />);

		const blocker = screen.getByTestId("team-overview-shared-keys-blocker");
		expect(blocker.textContent).toContain("teams.overview.blocker.title");
		const create = screen.getByTestId("team-overview-create-shared-key");
		const url = new URL(create.getAttribute("href") ?? "", "http://localhost");
		expect(url.pathname).toBe("/workspace/config/api-keys");
		expect(url.searchParams.get("create")).toBe("1");
		expect(url.searchParams.get("owner")).toBe("team");
		expect(url.searchParams.get("team_id")).toBe("team-1");
		expect(url.searchParams.get("scope_team_id")).toBe("team-1");

		expect(screen.getByTestId("team-overview-empty-hint").textContent).toBe("teams.overview.emptyHint");
		expect(screen.getByTestId("team-readiness-progress").textContent).toContain("0/4");
		expect(screen.getByTestId("team-readiness-item-shared-keys").getAttribute("data-state")).toBe("blocked");
		expect(screen.getByTestId("team-readiness-item-members").getAttribute("data-state")).toBe("pending");
		expect(screen.getByTestId("team-readiness-item-model-policies").getAttribute("data-state")).toBe("pending");
		expect(screen.getByTestId("team-readiness-item-budget").getAttribute("data-state")).toBe("pending");
		expect(screen.getByTestId("team-readiness-item-pricing-profile").getAttribute("data-state")).toBe("optional");
		expect(screen.getByTestId("team-readiness-item-members").textContent).toContain("teams.overview.readiness.membersNoActive");
		expect(screen.getByTestId("team-readiness-item-shared-keys").textContent).toContain("teams.overview.blocker.create");

		const readinessCreate = screen.getByTestId("team-readiness-shared-key-create");
		expect(new URL(readinessCreate.getAttribute("href") ?? "", "http://localhost").searchParams.get("create")).toBe("1");

		expect(screen.getByTestId("team-overview-metric-members-value").textContent).toBe("0");
		expect(screen.getByTestId("team-overview-metric-members-sub").textContent).toContain("teams.overview.metrics.membersActive");
		expect(screen.getByTestId("team-overview-metric-invitations-value").textContent).toContain("0");
		expect(screen.getByTestId("team-overview-metric-key-requests-value").textContent).toContain("0");
		expect(screen.getByTestId("team-overview-budget-empty").textContent).toBe("teams.overview.metrics.budgetEmpty");
		expect(screen.getByTestId("team-overview-metric-shared-keys-value").textContent).toBe("teams.overview.metrics.sharedKeysBlocked");
		expect(screen.getByTestId("team-overview-metric-model-policies-value").textContent).toBe("teams.overview.metrics.modelPoliciesEmpty");
		expect(screen.getByTestId("team-overview-usage-empty").textContent).toBe("teams.overview.metrics.usageEmpty");
	});

	it("renders every metric, completed steps, and team-scoped jump links for a healthy team", () => {
		state.members = okQuery({
			members: [
				{ id: "m1", team_id: "team-1", user_id: "u1", status: "active", role_in_team: "owner" },
				{ id: "m2", team_id: "team-1", user_id: "u2", status: "active", role_in_team: "member" },
				{ id: "m3", team_id: "team-1", user_id: "u3", status: "invited", role_in_team: "member" },
			],
			total: 3,
		});
		state.invitationsPending = okQuery({ invitations: [{ id: "i1", status: "pending" }], total: 1, limit: 50, offset: 0 });
		state.invitationsAll = okQuery({
			invitations: [
				{ id: "i1", status: "pending" },
				{ id: "i2", status: "accepted" },
			],
			total: 2,
			limit: 50,
			offset: 0,
		});
		state.keyRequests = okQuery({ key_requests: [{ id: "kr1" }], total: 2, limit: 1, offset: 0 });
		state.usage = okQuery({
			team_id: "team-1",
			period: { start: "", end: "" },
			rows: [
				{ id: "u1", requests: 10, tokens: 1500, cost: 2.5 },
				{ id: "u2", requests: 5, tokens: 500, cost: 1.5 },
			],
			currency: "USD",
		});
		state.sharedKeys = okQuery({ virtual_keys: [{ id: "vk1", team_id: "team-1", name: "Shared" }] });
		state.modelPolicies = okQuery([
			{ id: "p1", provider: "openai" },
			{ id: "p2", provider: "anthropic" },
		]);
		state.pricingProfiles = okQuery({ rows: [{ team_id: "team-1", mode: "standard", margin_multiplier: 1.2 }] });
		const team: Team = {
			...baseTeam,
			budgets: [
				{
					id: "b1",
					max_limit: 100,
					current_usage: 25,
					reset_duration: "1M",
					last_reset: "2026-01-01T00:00:00Z",
				},
			],
			rate_limit: {
				id: "rl1",
				token_max_limit: 100000,
				token_current_usage: 25000,
				token_reset_duration: "1d",
				token_last_reset: "2026-01-01T00:00:00Z",
				request_max_limit: 1000,
				request_current_usage: 100,
				request_reset_duration: "1d",
				request_last_reset: "2026-01-01T00:00:00Z",
			},
		};

		render(<TeamOverviewSection team={team} teamId="team-1" />);

		expect(screen.queryByTestId("team-overview-shared-keys-blocker")).toBeNull();
		expect(screen.getByTestId("team-readiness-ready-badge").textContent).toBe("teams.overview.readyTitle");
		expect(screen.getByTestId("team-readiness-ready-message").textContent).toBe("teams.overview.readyDesc");
		expect(screen.getByTestId("team-readiness-progress").textContent).toContain("4/4");
		expect(screen.queryByTestId("team-readiness-todo")).toBeNull();
		expect(screen.getByTestId("team-readiness-completed").textContent).toContain("teams.overview.readiness.completedTitle:5");
		for (const id of ["shared-keys", "members", "model-policies", "budget", "pricing-profile"]) {
			expect(screen.getByTestId(`team-readiness-item-${id}`).getAttribute("data-state")).toBe("done");
		}

		expect(screen.getByTestId("team-overview-metric-members-value").textContent).toBe("2");
		expect(screen.getByTestId("team-overview-metric-members-sub").textContent).toContain("teams.overview.metrics.membersInvited:1");
		expect(screen.getByTestId("team-overview-metric-invitations-value").textContent).toContain("1");
		expect(screen.getByTestId("team-overview-metric-key-requests-value").textContent).toContain("2");
		expect(screen.getByTestId("team-overview-usage-requests").textContent).toBe("15");
		expect(screen.getByTestId("team-overview-usage-tokens").textContent).not.toBe("");
		expect(screen.getByTestId("team-overview-usage-cost").textContent).toBe("$4.00");
		expect(screen.getByTestId("team-overview-budget-row-b1")).toBeTruthy();
		expect(screen.getByTestId("team-overview-rate-limit-row-tokens")).toBeTruthy();
		expect(screen.getByTestId("team-overview-rate-limit-row-requests")).toBeTruthy();
		expect(screen.getByTestId("team-overview-metric-shared-keys-value").textContent).toContain("sharedKeysReady:1");
		expect(screen.getByTestId("team-overview-metric-model-policies-value").textContent).toContain("modelPoliciesCount:2");

		const membersMetric = screen.getByTestId("team-overview-metric-members");
		expect(membersMetric.getAttribute("href")).toBe("/workspace/governance/teams/team-1/members");
		const requestsMetric = screen.getByTestId("team-overview-metric-key-requests");
		const requestsUrl = new URL(requestsMetric.getAttribute("href") ?? "", "http://localhost");
		expect(requestsUrl.pathname).toBe("/workspace/governance/key-requests");
		expect(requestsUrl.searchParams.get("team_id")).toBe("team-1");
		expect(requestsUrl.searchParams.get("status")).toBe("pending");
		const usageMetric = screen.getByTestId("team-overview-metric-usage");
		const usageUrl = new URL(usageMetric.getAttribute("href") ?? "", "http://localhost");
		expect(usageUrl.pathname).toBe("/workspace/logs");
		expect(usageUrl.searchParams.get("team_ids")).toBe("team-1");
		const budgetUrl = new URL(screen.getByTestId("team-overview-metric-budget").getAttribute("href") ?? "", "http://localhost");
		expect(budgetUrl.pathname).toBe("/workspace/governance/teams/team-1");
		expect(budgetUrl.searchParams.get("tab")).toBe("budget");
		const sharedKeysUrl = new URL(screen.getByTestId("team-overview-metric-shared-keys").getAttribute("href") ?? "", "http://localhost");
		expect(sharedKeysUrl.searchParams.get("tab")).toBe("shared-keys");
		const policiesUrl = new URL(screen.getByTestId("team-overview-metric-model-policies").getAttribute("href") ?? "", "http://localhost");
		expect(policiesUrl.searchParams.get("tab")).toBe("model-policies");

		const auditUrl = new URL(screen.getByTestId("team-overview-link-audit").getAttribute("href") ?? "", "http://localhost");
		expect(auditUrl.pathname).toBe("/workspace/audit");
		expect(auditUrl.searchParams.get("team_id")).toBe("team-1");
		const alertsUrl = new URL(screen.getByTestId("team-overview-link-alerts").getAttribute("href") ?? "", "http://localhost");
		expect(alertsUrl.pathname).toBe("/workspace/alerting/events");
		expect(alertsUrl.searchParams.get("scope_type")).toBe("team");
		expect(alertsUrl.searchParams.get("scope_id")).toBe("team-1");
		const forecastUrl = new URL(screen.getByTestId("team-overview-link-budget-forecast").getAttribute("href") ?? "", "http://localhost");
		expect(forecastUrl.pathname).toBe("/workspace/reports/budget-forecast");
		expect(forecastUrl.searchParams.get("team_id")).toBe("team-1");
		const logsLinkUrl = new URL(screen.getByTestId("team-overview-link-logs").getAttribute("href") ?? "", "http://localhost");
		expect(logsLinkUrl.searchParams.get("team_ids")).toBe("team-1");
		expect(screen.getByTestId("team-overview-link-cost-report").getAttribute("href")).toBe("/workspace/reports/cost");
	});

	it("shows partial progress with completed steps collapsed and open steps expanded", () => {
		state.members = okQuery({
			members: [{ id: "m1", team_id: "team-1", user_id: "u1", status: "active", role_in_team: "owner" }],
			total: 1,
		});
		state.invitationsAll = okQuery({ invitations: [{ id: "i1", status: "accepted" }], total: 1, limit: 50, offset: 0 });
		state.modelPolicies = okQuery([{ id: "p1", provider: "openai" }]);

		render(<TeamOverviewSection team={baseTeam} teamId="team-1" />);

		expect(screen.getByTestId("team-overview-shared-keys-blocker")).toBeTruthy();
		expect(screen.getByTestId("team-readiness-progress").textContent).toContain("2/4");
		expect(screen.getByTestId("team-readiness-item-shared-keys").getAttribute("data-state")).toBe("blocked");
		expect(screen.getByTestId("team-readiness-item-budget").getAttribute("data-state")).toBe("pending");
		expect(screen.getByTestId("team-readiness-item-pricing-profile").getAttribute("data-state")).toBe("optional");
		expect(screen.getByTestId("team-readiness-completed").textContent).toContain("teams.overview.readiness.completedTitle:2");
		expect(screen.getByTestId("team-readiness-item-members").getAttribute("data-state")).toBe("done");
		expect(screen.getByTestId("team-readiness-item-model-policies").getAttribute("data-state")).toBe("done");
	});

	it("degrades to loading placeholders while queries are in flight", () => {
		state.members = loadingQuery();
		state.invitationsPending = loadingQuery();
		state.invitationsAll = loadingQuery();
		state.keyRequests = loadingQuery();
		state.usage = loadingQuery();
		state.sharedKeys = loadingQuery();
		state.modelPolicies = loadingQuery();
		state.pricingProfiles = loadingQuery();

		render(<TeamOverviewSection team={baseTeam} teamId="team-1" />);

		expect(screen.getByTestId("team-overview")).toBeTruthy();
		expect(screen.getByTestId("team-overview-metric-members-value").getAttribute("class")).toContain("sr-only");
		expect(screen.getByTestId("team-overview-metric-members").querySelectorAll('[data-slot="skeleton"]').length).toBeGreaterThan(0);
		expect(screen.queryByTestId("team-overview-shared-keys-blocker")).toBeNull();
		expect(screen.queryByTestId("team-overview-shared-keys-check-error")).toBeNull();
		expect(screen.getByTestId("team-readiness-item-shared-keys").getAttribute("data-state")).toBe("loading");
		expect(screen.getByTestId("team-readiness-item-members").getAttribute("data-state")).toBe("loading");
		expect(screen.getByTestId("team-readiness-item-model-policies").getAttribute("data-state")).toBe("loading");
		expect(screen.getByTestId("team-readiness-item-pricing-profile").getAttribute("data-state")).toBe("loading");
		expect(screen.getByTestId("team-overview-metric-members-value").textContent).toBe("teams.loading");
		expect(screen.getByTestId("team-overview-metric-invitations-value").textContent).toBe("teams.loading");
		expect(screen.getByTestId("team-overview-metric-key-requests-value").textContent).toBe("teams.loading");
		expect(screen.getByTestId("team-overview-metric-usage-value").textContent).toBe("teams.loading");
		expect(screen.getByTestId("team-overview-metric-shared-keys-value").textContent).toBe("teams.overview.metrics.sharedKeysLoading");
		expect(screen.getByTestId("team-overview-metric-model-policies-value").textContent).toBe("teams.overview.metrics.modelPoliciesLoading");
	});

	it("T4: uses semantic headings and keeps a single primary CTA on the overview screen", () => {
		render(<TeamOverviewSection team={baseTeam} teamId="team-1" />);
		expect(
			screen.getAllByRole("heading", { level: 2 }).some((heading) => heading.textContent?.includes("teams.overview.readiness.title")),
		).toBe(true);
		expect(screen.getAllByRole("heading", { level: 3 }).length).toBeGreaterThanOrEqual(7);
		expect(screen.getByTestId("team-overview-create-shared-key").className).toContain("bg-primary");
		expect(screen.getByTestId("team-readiness-shared-key-create").className).not.toContain("bg-primary");
		expect(screen.getByTestId("team-readiness-members-link").className).not.toContain("bg-primary");
		expect(screen.getByTestId("team-readiness-budget-link").className).not.toContain("bg-primary");
		expect(screen.getByTestId("team-overview-links").querySelector("h2")?.textContent).toContain("teams.overview.links.title");
	});

	it("keeps rendering per-card error states instead of blanking the page", () => {
		state.members = errorQuery();
		state.invitationsPending = errorQuery();
		state.invitationsAll = errorQuery();
		state.keyRequests = errorQuery();
		state.usage = errorQuery();
		state.sharedKeys = errorQuery();
		state.modelPolicies = errorQuery();
		state.pricingProfiles = errorQuery();

		render(<TeamOverviewSection team={baseTeam} teamId="team-1" />);

		expect(screen.getByTestId("team-overview")).toBeTruthy();
		expect(screen.queryByTestId("team-overview-shared-keys-blocker")).toBeNull();
		expect(screen.getByTestId("team-overview-shared-keys-check-error")).toBeTruthy();
		expect(screen.getByTestId("team-readiness-item-shared-keys").getAttribute("data-state")).toBe("error");
		expect(screen.getByTestId("team-readiness-item-members").getAttribute("data-state")).toBe("error");
		expect(screen.getByTestId("team-readiness-item-model-policies").getAttribute("data-state")).toBe("error");
		expect(screen.getByTestId("team-readiness-item-pricing-profile").getAttribute("data-state")).toBe("error");
		expect(screen.getByTestId("team-overview-metric-members-value").textContent).toBe("teams.overview.metrics.membersUnavailable");
		expect(screen.getByTestId("team-overview-metric-invitations-value").textContent).toBe("teams.overview.metrics.invitationsUnavailable");
		expect(screen.getByTestId("team-overview-metric-key-requests-value").textContent).toBe("teams.overview.metrics.keyRequestsUnavailable");
		expect(screen.getByTestId("team-overview-metric-usage-value").textContent).toBe("teams.overview.metrics.usageUnavailable");
		expect(screen.getByTestId("team-overview-metric-shared-keys-value").textContent).toBe("teams.overview.metrics.sharedKeysUnavailable");
		expect(screen.getByTestId("team-overview-metric-model-policies-value").textContent).toBe(
			"teams.overview.metrics.modelPoliciesUnavailable",
		);
	});
});