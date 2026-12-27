// @vitest-environment jsdom
//
// N4 — workspace contextual breadcrumb mapping + shared component behavior.
import { cleanup, render, screen } from "@testing-library/react";
import React from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

const mocks = vi.hoisted(() => ({
	pathname: "/workspace/home",
	locale: "en",
}));

vi.mock("react-i18next", async () => {
	const en = (await import("@/locales/en/common.json")).default as Record<string, unknown>;
	const zh = (await import("@/locales/zh-CN/common.json")).default as Record<string, unknown>;
	const lookup = (dict: Record<string, unknown>, key: string): unknown =>
		key.split(".").reduce<unknown>((value, part) => {
			if (value && typeof value === "object") return (value as Record<string, unknown>)[part];
			return undefined;
		}, dict);
	const translate = (key: string) => {
		const dict = mocks.locale === "zh-CN" ? zh : en;
		const value = lookup(dict, key);
		return typeof value === "string" ? value : key;
	};
	return {
		useTranslation: () => ({ t: translate, i18n: { language: mocks.locale } }),
	};
});

vi.mock("@tanstack/react-router", async () => {
	const R = await import("react");
	return {
		Link: R.forwardRef(function MockLink(props: Record<string, unknown>, ref: React.Ref<HTMLAnchorElement>) {
			const { to, children, ...rest } = props as { to?: string; children?: React.ReactNode } & Record<string, unknown>;
			return (
				<a ref={ref} href={to} {...rest}>
					{children}
				</a>
			);
		}),
		useLocation: (options?: { select?: (location: { pathname: string }) => unknown }) => {
			const location = { pathname: mocks.pathname };
			return options?.select ? options.select(location) : location;
		},
	};
});

import { WorkspaceBreadcrumb } from "@/components/workspaceBreadcrumb";
import { resolveWorkspaceBreadcrumbs, WORKSPACE_DETAIL_BREADCRUMB_PATTERNS } from "@/lib/navigation/breadcrumb";
import { NAV_ROUTE_ALLOWLIST } from "@/lib/navigation/routeInventory";

const keys = (pathname: string) => resolveWorkspaceBreadcrumbs(pathname)?.map((crumb) => crumb.titleKey) ?? null;

describe("workspace breadcrumb resolver (N4)", () => {
	it("hides the breadcrumb on home and returns null for unknown routes", () => {
		expect(resolveWorkspaceBreadcrumbs("/workspace/home")).toBeNull();
		expect(resolveWorkspaceBreadcrumbs("/workspace")).toBeNull();
		expect(resolveWorkspaceBreadcrumbs("/workspace/not-a-real-route")).toBeNull();
	});

	it("builds section > item for top-level nav pages and section > parent > subpage for registered children", () => {
		expect(keys("/workspace/providers")).toEqual(["nav.sections.routing", "nav.modelProviders"]);
		expect(keys("/workspace/reports/cost")).toEqual(["nav.sections.observability", "nav.reports", "nav.reportsCost"]);
		expect(keys("/workspace/alerting/events")).toEqual(["nav.sections.observability", "nav.alerting", "nav.alertingEvents"]);
		expect(keys("/workspace/config/security")).toEqual(["nav.sections.system", "nav.system", "nav.security"]);
	});

	it("keeps parent links clean and leaves the current crumb unlinked", () => {
		const crumbs = resolveWorkspaceBreadcrumbs("/workspace/reports/cost")!;
		expect(crumbs[0].id).toBe("section:observability");
		expect(crumbs[0].to).toBeUndefined();
		expect(crumbs[1]).toMatchObject({ id: "item:reports", to: "/workspace/reports" });
		expect(crumbs[2]).toMatchObject({ id: "item:report-cost", titleKey: "nav.reportsCost" });
		expect(crumbs[2].to).toBeUndefined();
	});

	it("maps dynamic detail routes to static localized labels with clean parent links", () => {
		const provider = resolveWorkspaceBreadcrumbs("/workspace/providers/openai")!;
		expect(provider.map((crumb) => crumb.titleKey)).toEqual([
			"nav.sections.routing",
			"nav.modelProviders",
			"nav.breadcrumbs.providerDetail",
		]);
		expect(provider[1].to).toBe("/workspace/providers");
		expect(provider[2].to).toBeUndefined();
		expect(provider.some((crumb) => crumb.titleKey.includes("openai"))).toBe(false);

		const team = resolveWorkspaceBreadcrumbs("/workspace/governance/teams/team-1")!;
		expect(team.map((crumb) => crumb.titleKey)).toEqual(["nav.sections.organization", "nav.teams", "nav.breadcrumbs.teamDetail"]);
		expect(team[1].to).toBe("/workspace/governance/teams");

		const members = resolveWorkspaceBreadcrumbs("/workspace/governance/teams/team-1/members")!;
		expect(members.map((crumb) => crumb.titleKey)).toEqual([
			"nav.sections.organization",
			"nav.teams",
			"nav.breadcrumbs.teamDetail",
			"nav.breadcrumbs.teamMembers",
		]);
		expect(members[2].to).toBe("/workspace/governance/teams/team-1");

		expect(keys("/workspace/alerting/events/evt-1")).toEqual([
			"nav.sections.observability",
			"nav.alerting",
			"nav.alertingEvents",
			"nav.breadcrumbs.alertEventDetail",
		]);
		expect(keys("/workspace/logs/log-1")).toEqual(["nav.sections.observability", "nav.llmLogs", "nav.breadcrumbs.logDetail"]);
		expect(keys("/workspace/reports/reconciliation/r-1")).toEqual([
			"nav.sections.observability",
			"nav.reports",
			"nav.reportsReconciliation",
			"nav.breadcrumbs.reconciliationDetail",
		]);
		expect(keys("/workspace/routing-rules/tree")).toEqual(["nav.sections.routing", "nav.routingRules", "nav.breadcrumbs.routingTree"]);
		expect(keys("/workspace/plugins/rtk/filters")).toEqual([
			"nav.sections.extensions",
			"nav.plugins",
			"nav.breadcrumbs.rtk",
			"nav.breadcrumbs.rtkFilters",
		]);
	});

	it("canonicalizes redirect aliases and covers every allowlisted detail/subroute/callback/help pattern", () => {
		expect(keys("/workspace/providers/model-limits")).toEqual(["nav.sections.routing", "nav.modelLimits"]);
		expect(keys("/workspace/config/pricing-config")).toEqual(["nav.sections.routing", "nav.customPricing"]);

		const nonRedirect = NAV_ROUTE_ALLOWLIST.filter((entry) => entry.category !== "redirect");
		for (const entry of nonRedirect) {
			expect(WORKSPACE_DETAIL_BREADCRUMB_PATTERNS as readonly string[]).toContain(entry.pattern);
			const sample = entry.pattern.replace(/\$[A-Za-z]+/g, "sample-id");
			expect(resolveWorkspaceBreadcrumbs(sample), `${entry.pattern} should resolve`).not.toBeNull();
		}
		for (const pattern of WORKSPACE_DETAIL_BREADCRUMB_PATTERNS) {
			const sample = pattern.replace(/\$[A-Za-z]+/g, "sample-id");
			expect(resolveWorkspaceBreadcrumbs(sample), `${pattern} should resolve`).not.toBeNull();
		}
	});
});

describe("WorkspaceBreadcrumb component (N4)", () => {
	beforeEach(() => {
		mocks.pathname = "/workspace/home";
		mocks.locale = "en";
	});

	afterEach(() => {
		cleanup();
	});

	it("is hidden on home and unknown routes", () => {
		const { container, rerender } = render(<WorkspaceBreadcrumb />);
		expect(container.querySelector('nav[aria-label="Breadcrumb"]')).toBeNull();

		mocks.pathname = "/workspace/unknown";
		rerender(<WorkspaceBreadcrumb />);
		expect(container.querySelector('nav[aria-label="Breadcrumb"]')).toBeNull();
	});

	it("renders one accessible nav landmark with parent links and current page", () => {
		mocks.pathname = "/workspace/reports/cost";
		render(<WorkspaceBreadcrumb />);

		const nav = screen.getByRole("navigation", { name: "Breadcrumb" });
		expect(nav.getAttribute("data-testid")).toBe("workspace-breadcrumb");
		expect(document.querySelectorAll('nav[aria-label="Breadcrumb"]')).toHaveLength(1);

		const parentLink = screen.getByTestId("workspace-breadcrumb-link-item:reports");
		expect(parentLink.getAttribute("href")).toBe("/workspace/reports");
		expect(parentLink.textContent).toBe("Reports");
		// Section heading is non-clickable (no link to a fake target).
		const section = screen.getByTestId("workspace-breadcrumb-item-section:observability");
		expect(section.tagName).toBe("SPAN");
		expect(section.closest("a")).toBeNull();

		const current = screen.getByTestId("workspace-breadcrumb-current");
		expect(current.getAttribute("aria-current")).toBe("page");
		expect(current.textContent).toBe("Cost allocation");
	});

	it("follows language switches", () => {
		mocks.pathname = "/workspace/config/security";
		const { rerender } = render(<WorkspaceBreadcrumb />);
		expect(screen.getByTestId("workspace-breadcrumb-current").textContent).toBe("Security");

		mocks.locale = "zh-CN";
		rerender(<WorkspaceBreadcrumb />);
		expect(screen.getByTestId("workspace-breadcrumb-current").textContent).toBe("安全");
		expect(screen.getByTestId("workspace-breadcrumb-link-item:system-settings").textContent).toBe("系统");
	});

	it("keeps provider detail legacy breadcrumb test ids and only one Breadcrumb landmark", () => {
		mocks.pathname = "/workspace/providers/openai";
		render(<WorkspaceBreadcrumb />);

		expect(screen.getByTestId("providers2-detail-breadcrumb")).toBeTruthy();
		const listLink = screen.getByTestId("providers2-breadcrumb-list-link");
		expect(listLink.getAttribute("href")).toBe("/workspace/providers");
		expect(screen.getByTestId("workspace-breadcrumb-current").textContent).toBe("Provider details");
		expect(document.querySelectorAll('nav[aria-label="Breadcrumb"]')).toHaveLength(1);
	});

	it("collapses middle segments on narrow viewports via ellipsis and truncation classes", () => {
		mocks.pathname = "/workspace/governance/teams/team-1/members";
		render(<WorkspaceBreadcrumb />);

		const ellipsis = screen.getByTestId("workspace-breadcrumb-ellipsis");
		expect(ellipsis.className).toContain("sm:hidden");
		const middle = screen.getByTestId("workspace-breadcrumb-link-item:teams");
		expect(middle.closest("li")?.className).toContain("hidden sm:inline-flex");
		expect(middle.className).toContain("truncate");
	});
});