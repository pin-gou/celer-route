import type { Page } from "@playwright/test";
import { expect, test } from "../../core/fixtures/base.fixture";
import {
	apiPath,
	cleanupMemberFixtures,
	createInvitation,
	createTeam,
	createTeamSharedConfig,
	ensureAdminSession,
} from "../../core/fixtures/member.fixture";

const TEAM_DETAIL_TABS = ["overview", "model-policies", "budget", "shared-keys", "pricing-profile"] as const;

function uniqueName(prefix: string): string {
	return `${prefix} ${Date.now()}-${Math.random().toString(36).slice(2, 7)}`;
}

async function openTeam(page: Page, teamId: string, tab?: (typeof TEAM_DETAIL_TABS)[number]): Promise<void> {
	const suffix = tab ? `?tab=${tab}` : "";
	await page.goto(`/workspace/governance/teams/${encodeURIComponent(teamId)}${suffix}`);
	await expect(page.getByTestId(`team-detail-${teamId}`)).toBeVisible({ timeout: 15_000 });
}

function urlOf(href: string | null, base: string): URL {
	expect(href, "expected link to have an href").toBeTruthy();
	return new URL(href ?? "", base);
}

async function expectNoHorizontalOverflow(page: Page): Promise<void> {
	const metrics = await page.evaluate(() => ({
		documentScrollWidth: document.documentElement.scrollWidth,
		documentClientWidth: document.documentElement.clientWidth,
		bodyScrollWidth: document.body.scrollWidth,
		bodyClientWidth: document.body.clientWidth,
	}));
	expect(
		metrics.documentScrollWidth,
		`document overflowed horizontally (${metrics.documentScrollWidth} > ${metrics.documentClientWidth})`,
	).toBeLessThanOrEqual(metrics.documentClientWidth + 1);
	expect(
		metrics.bodyScrollWidth,
		`body overflowed horizontally (${metrics.bodyScrollWidth} > ${metrics.bodyClientWidth})`,
	).toBeLessThanOrEqual(metrics.bodyClientWidth + 1);
}

test.describe("Team detail — URL tabs, overview and configuration flows", () => {
	test("uses shareable ?tab= URLs, reloads on the same tab, canonicalizes legacy hashes, and removes duplicate quick links", async ({
		page,
		request,
	}) => {
		await ensureAdminSession(request);
		const team = await createTeam(request, uniqueName("E2E Team Detail Tabs"));
		try {
			await openTeam(page, team.id, "budget");
			await expect(page.getByTestId("team-detail-tab-budget")).toHaveAttribute("data-state", "active");
			await expect(page.getByTestId("team-detail-tab-content-budget")).toBeVisible();
			await expect(page).toHaveURL(/[?&]tab=budget/);

			await page.reload();
			await expect(page.getByTestId(`team-detail-${team.id}`)).toBeVisible({ timeout: 15_000 });
			await expect(page.getByTestId("team-detail-tab-budget")).toHaveAttribute("data-state", "active");
			await expect(page.getByTestId("team-detail-tab-content-budget")).toBeVisible();

			await openTeam(page, team.id);
			await expect(page.getByTestId("team-detail-tab-overview")).toHaveAttribute("data-state", "active");
			await expect(page.getByTestId("team-detail-tab-content-overview")).toBeVisible();
			await expect(page).toHaveTitle(new RegExp(team.name.replace(/[.*+?^${}()|[\]\\]/g, "\\$&")));

			// The old mixed quick-link card and its duplicate members shortcut are gone.
			await expect(page.getByTestId("team-detail-quick-links")).toHaveCount(0);
			for (const removed of [
				"team-detail-link-model-policies",
				"team-detail-link-shared-keys",
				"team-detail-link-member-usage",
				"team-detail-link-pricing-profile",
				"team-detail-link-members",
			]) {
				await expect(page.getByTestId(removed)).toHaveCount(0);
			}
			const tablist = page.getByTestId("team-detail-tabs").getByRole("tablist");
			await expect(tablist.getByRole("tab")).toHaveCount(TEAM_DETAIL_TABS.length);
			await expect(tablist.getByTestId("team-detail-manage-members")).toHaveCount(1);
			await expect(tablist.locator('a[href="/workspace/governance/teams/' + team.id + '/members"]')).toHaveCount(1);

			// Legacy in-page anchors still land on the matching tab and drop the fragment.
			await page.goto(`/workspace/governance/teams/${encodeURIComponent(team.id)}#team-model-policies`);
			await expect(page).toHaveURL(new RegExp(`tab=model-policies`));
			await expect.poll(() => new URL(page.url()).hash).toBe("");
			await expect(page.getByTestId("team-detail-tab-model-policies")).toHaveAttribute("data-state", "active");
			await expect(page.getByTestId("team-detail-tab-content-model-policies")).toBeVisible();

			await page.goto(`/workspace/governance/teams/${encodeURIComponent(team.id)}#team-shared-keys`);
			await expect(page).toHaveURL(new RegExp(`tab=shared-keys`));
			await expect.poll(() => new URL(page.url()).hash).toBe("");
			await expect(page.getByTestId("team-detail-tab-shared-keys")).toHaveAttribute("data-state", "active");
		} finally {
			await cleanupMemberFixtures(request, { teamIds: [team.id] });
		}
	});

	test("shows the shared-key blocker, readiness checklist with team-scoped jump links, and metric deep links", async ({
		page,
		request,
	}) => {
		await ensureAdminSession(request);
		const team = await createTeam(request, uniqueName("E2E Team Detail Overview"));
		try {
			await openTeam(page, team.id, "overview");
			await expect(page.getByTestId("team-overview")).toBeVisible();
			await expect(page.getByTestId("team-overview-shared-keys-blocker")).toBeVisible();

			const createKeyUrl = urlOf(
				await page.getByTestId("team-overview-create-shared-key").getAttribute("href"),
				page.url(),
			);
			expect(createKeyUrl.pathname).toBe("/workspace/config/api-keys");
			expect(createKeyUrl.searchParams.get("create")).toBe("1");
			expect(createKeyUrl.searchParams.get("owner")).toBe("team");
			expect(createKeyUrl.searchParams.get("team_id")).toBe(team.id);
			expect(createKeyUrl.searchParams.get("scope_team_id")).toBe(team.id);

			const openSharedKeysUrl = urlOf(
				await page.getByTestId("team-overview-open-shared-keys-tab").getAttribute("href"),
				page.url(),
			);
			expect(openSharedKeysUrl.pathname).toBe(`/workspace/governance/teams/${team.id}`);
			expect(openSharedKeysUrl.searchParams.get("tab")).toBe("shared-keys");

			await expect(page.getByTestId("team-readiness")).toBeVisible();
			await expect(page.getByTestId("team-readiness-progress")).toHaveText(/0\D*4/);
			await expect(page.getByTestId("team-readiness-item-shared-keys")).toHaveAttribute("data-state", "blocked");
			await expect(page.getByTestId("team-readiness-item-members")).toHaveAttribute("data-state", "pending");
			await expect(page.getByTestId("team-readiness-item-model-policies")).toHaveAttribute("data-state", "pending");
			await expect(page.getByTestId("team-readiness-item-budget")).toHaveAttribute("data-state", "pending");
			await expect(page.getByTestId("team-readiness-item-pricing-profile")).toHaveAttribute("data-state", "optional");

			const readinessKeyCreateUrl = urlOf(
				await page.getByTestId("team-readiness-shared-key-create").getAttribute("href"),
				page.url(),
			);
			expect(readinessKeyCreateUrl.pathname).toBe("/workspace/config/api-keys");
			expect(readinessKeyCreateUrl.searchParams.get("create")).toBe("1");
			expect(readinessKeyCreateUrl.searchParams.get("owner")).toBe("team");
			expect(readinessKeyCreateUrl.searchParams.get("team_id")).toBe(team.id);

			const membersMetricUrl = urlOf(
				await page.getByTestId("team-overview-metric-members").getAttribute("href"),
				page.url(),
			);
			expect(membersMetricUrl.pathname).toBe(`/workspace/governance/teams/${team.id}/members`);

			const keyRequestsMetricUrl = urlOf(
				await page.getByTestId("team-overview-metric-key-requests").getAttribute("href"),
				page.url(),
			);
			expect(keyRequestsMetricUrl.pathname).toBe("/workspace/governance/key-requests");
			expect(keyRequestsMetricUrl.searchParams.get("team_id")).toBe(team.id);
			expect(keyRequestsMetricUrl.searchParams.get("status")).toBe("pending");

			const usageMetricUrl = urlOf(
				await page.getByTestId("team-overview-metric-usage").getAttribute("href"),
				page.url(),
			);
			expect(usageMetricUrl.pathname).toBe("/workspace/logs");
			expect(usageMetricUrl.searchParams.get("team_ids")).toBe(team.id);

			for (const [testId, tab] of [
				["team-overview-metric-budget", "budget"],
				["team-overview-metric-shared-keys", "shared-keys"],
				["team-overview-metric-model-policies", "model-policies"],
			] as const) {
				const url = urlOf(await page.getByTestId(testId).getAttribute("href"), page.url());
				expect(url.pathname).toBe(`/workspace/governance/teams/${team.id}`);
				expect(url.searchParams.get("tab")).toBe(tab);
			}

			const auditUrl = urlOf(await page.getByTestId("team-overview-link-audit").getAttribute("href"), page.url());
			expect(auditUrl.pathname).toBe("/workspace/audit");
			expect(auditUrl.searchParams.get("team_id")).toBe(team.id);
			const alertsUrl = urlOf(await page.getByTestId("team-overview-link-alerts").getAttribute("href"), page.url());
			expect(alertsUrl.pathname).toBe("/workspace/alerting/events");
			expect(alertsUrl.searchParams.get("scope_type")).toBe("team");
			expect(alertsUrl.searchParams.get("scope_id")).toBe(team.id);
			const forecastUrl = urlOf(
				await page.getByTestId("team-overview-link-budget-forecast").getAttribute("href"),
				page.url(),
			);
			expect(forecastUrl.pathname).toBe("/workspace/reports/budget-forecast");
			expect(forecastUrl.searchParams.get("team_id")).toBe(team.id);

			// Metric navigation lands with the team-scoped filter applied.
			await page.getByTestId("team-overview-metric-key-requests").click();
			await expect(page).toHaveURL(/\/workspace\/governance\/key-requests/);
			const landed = new URL(page.url());
			expect(landed.searchParams.get("team_id")).toBe(team.id);
			expect(landed.searchParams.get("status")).toBe("pending");

			// Checklist navigation switches into the target tab.
			await openTeam(page, team.id, "overview");
			await page.getByTestId("team-readiness-model-policies-link").click();
			await expect(page).toHaveURL(new RegExp(`tab=model-policies`));
			await expect(page.getByTestId("team-detail-tab-model-policies")).toHaveAttribute("data-state", "active");
		} finally {
			await cleanupMemberFixtures(request, { teamIds: [team.id] });
		}
	});

	test("supports chip model-policy authoring, cancel/save, and guards tab switches while dirty", async ({
		page,
		request,
	}) => {
		await ensureAdminSession(request);
		const team = await createTeam(request, uniqueName("E2E Team Detail Policies"));
		const provider = `e2e-policy-${Date.now()}`;
		try {
			await openTeam(page, team.id, "model-policies");
			await expect(page.getByTestId("team-model-policies")).toBeVisible();
			await expect(page.getByTestId("team-model-policies-empty")).toBeVisible();
			await expect(page.getByTestId("team-model-policies-hint")).toBeVisible();

			await page.getByTestId("team-policy-add-provider-custom").fill(provider);
			await page.getByTestId("team-policy-add-allowed-remove-*").click();
			const addAllowed = page.getByTestId("team-policy-add-allowed");
			await addAllowed.fill("model-a");
			await addAllowed.press("Enter");
			const addBlacklisted = page.getByTestId("team-policy-add-blacklisted");
			await addBlacklisted.fill("blocked-a");
			await addBlacklisted.press("Enter");
			await expect(page.getByTestId("team-policy-add-allowed-chip-model-a")).toBeVisible();
			await expect(page.getByTestId("team-policy-add-blacklisted-chip-blocked-a")).toBeVisible();

			const [createResponse] = await Promise.all([
				page.waitForResponse(
					(r) =>
						apiPath(r.url()) === `/api/governance/teams/${team.id}/model-policies/${provider}` &&
						r.request().method() === "PUT",
				),
				page.getByTestId("team-policy-add-submit").click(),
			]);
			expect(createResponse.status()).toBe(200);
			const createBody = (await createResponse.json()) as { allowed_models: string[]; blacklisted_models: string[] };
			expect(createBody.allowed_models).toEqual(["model-a"]);
			expect(createBody.blacklisted_models).toEqual(["blocked-a"]);

			await expect(page.getByTestId(`team-policy-row-${provider}`)).toBeVisible();
			await expect(page.getByTestId(`team-policy-allowed-${provider}-chip-model-a`)).toBeVisible();
			await expect(page.getByTestId(`team-policy-allowed-${provider}-chip-*`)).toHaveCount(0);
			await expect(page.getByTestId(`team-policy-blacklisted-${provider}-chip-blocked-a`)).toBeVisible();

			// Row chip edits can be cancelled without persisting.
			const rowAllowed = page.getByTestId(`team-policy-allowed-${provider}`);
			await rowAllowed.fill("model-b");
			await rowAllowed.press("Enter");
			await expect(page.getByTestId(`team-policy-dirty-${provider}`)).toBeVisible();
			await expect(page.getByTestId(`team-policy-save-${provider}`)).toBeEnabled();
			await expect(page.getByTestId(`team-policy-cancel-${provider}`)).toBeEnabled();
			await page.getByTestId(`team-policy-cancel-${provider}`).click();
			await expect(page.getByTestId(`team-policy-dirty-${provider}`)).toHaveCount(0);
			await expect(page.getByTestId(`team-policy-allowed-${provider}-chip-model-b`)).toHaveCount(0);
			await expect(page.getByTestId(`team-policy-allowed-${provider}-chip-model-a`)).toBeVisible();

			// Save persists the new chip and clears dirty state.
			await rowAllowed.fill("model-b");
			await rowAllowed.press("Enter");
			const [saveResponse] = await Promise.all([
				page.waitForResponse(
					(r) =>
						apiPath(r.url()) === `/api/governance/teams/${team.id}/model-policies/${provider}` &&
						r.request().method() === "PUT",
				),
				page.getByTestId(`team-policy-save-${provider}`).click(),
			]);
			expect(saveResponse.status()).toBe(200);
			await expect(page.getByTestId(`team-policy-dirty-${provider}`)).toHaveCount(0);
			await expect(page.getByTestId(`team-policy-allowed-${provider}-chip-model-b`)).toBeVisible();

			// Switching tabs (or leaving to members) while dirty asks for confirmation.
			await rowAllowed.fill("model-c");
			await rowAllowed.press("Enter");
			await expect(page.getByTestId(`team-policy-dirty-${provider}`)).toBeVisible();
			await page.getByTestId("team-detail-tab-budget").click();
			await expect(page.getByTestId("team-detail-unsaved-dialog")).toBeVisible();
			await expect(page.getByTestId("team-detail-tab-model-policies")).toHaveAttribute("data-state", "active");
			await page.getByTestId("team-detail-unsaved-stay").click();
			await expect(page.getByTestId("team-detail-unsaved-dialog")).toHaveCount(0);
			await expect(page.getByTestId("team-detail-tab-model-policies")).toHaveAttribute("data-state", "active");

			await page.getByTestId("team-detail-tab-budget").click();
			await expect(page.getByTestId("team-detail-unsaved-dialog")).toBeVisible();
			await page.getByTestId("team-detail-unsaved-discard").click();
			await expect(page.getByTestId("team-detail-unsaved-dialog")).toHaveCount(0);
			await expect(page).toHaveURL(new RegExp(`tab=budget`));
			await expect(page.getByTestId("team-detail-tab-budget")).toHaveAttribute("data-state", "active");
			await expect(page.getByTestId("team-detail-tab-content-budget")).toBeVisible();
		} finally {
			await cleanupMemberFixtures(request, { teamIds: [team.id] });
		}
	});

	test("links shared-key empty and existing-list states to the api-keys team create/configure deep links", async ({
		page,
		request,
	}) => {
		await ensureAdminSession(request);
		const team = await createTeam(request, uniqueName("E2E Team Detail Shared Keys"));
		let teamVirtualKeyId = "";
		let createdProviderKey: { provider: string; keyId: string } | undefined;
		try {
			await openTeam(page, team.id, "shared-keys");
			await expect(page.getByTestId("team-shared-keys")).toBeVisible();
			await expect(page.getByTestId("team-shared-keys-empty")).toBeVisible();

			const emptyCreateUrl = urlOf(await page.getByTestId("team-shared-keys-create").getAttribute("href"), page.url());
			expect(emptyCreateUrl.pathname).toBe("/workspace/config/api-keys");
			expect(emptyCreateUrl.searchParams.get("create")).toBe("1");
			expect(emptyCreateUrl.searchParams.get("owner")).toBe("team");
			expect(emptyCreateUrl.searchParams.get("team_id")).toBe(team.id);
			expect(emptyCreateUrl.searchParams.get("scope_team_id")).toBe(team.id);

			const shared = await createTeamSharedConfig(request, team.id, team.name);
			teamVirtualKeyId = shared.teamVirtualKeyId;
			createdProviderKey = shared.createdProviderKey;

			await openTeam(page, team.id, "shared-keys");
			await expect(page.getByTestId("team-shared-keys-empty")).toHaveCount(0);
			await expect(page.getByTestId(`team-shared-key-${teamVirtualKeyId}`)).toBeVisible();
			const configureUrl = urlOf(
				await page.getByTestId(`team-shared-key-${teamVirtualKeyId}`).getAttribute("href"),
				page.url(),
			);
			expect(configureUrl.pathname).toBe("/workspace/config/api-keys");
			expect(configureUrl.searchParams.get("selected_vk")).toBe(teamVirtualKeyId);

			const newUrl = urlOf(await page.getByTestId("team-shared-keys-new").getAttribute("href"), page.url());
			expect(newUrl.pathname).toBe("/workspace/config/api-keys");
			expect(newUrl.searchParams.get("create")).toBe("1");
			expect(newUrl.searchParams.get("owner")).toBe("team");
			expect(newUrl.searchParams.get("team_id")).toBe(team.id);
			expect(newUrl.searchParams.get("scope_team_id")).toBe(team.id);
		} finally {
			await cleanupMemberFixtures(request, {
				teamIds: [team.id],
				extraVirtualKeyIds: teamVirtualKeyId ? [teamVirtualKeyId] : [],
				providerKey: createdProviderKey,
			});
		}
	});

	test("opens the budget empty-state sheet and validates/saves the pricing-profile sheet", async ({ page, request }) => {
		await ensureAdminSession(request);
		const team = await createTeam(request, uniqueName("E2E Team Detail Budget Pricing"));
		try {
			await openTeam(page, team.id, "budget");
			await expect(page.getByTestId("team-budget-section")).toBeVisible();
			await expect(page.getByTestId("team-budget-empty")).toBeVisible();
			await expect(page.getByTestId("team-budget-actual-boundary")).toBeVisible();
			await page.getByTestId("team-budget-empty-edit").click();
			await expect(page.getByTestId("team-budget-sheet")).toBeVisible();
			await expect(page.getByTestId("team-budget-save")).toBeVisible();
			await page.getByTestId("team-budget-cancel").click();
			await expect(page.getByTestId("team-budget-sheet")).toHaveCount(0);

			await openTeam(page, team.id, "pricing-profile");
			await expect(page.getByTestId("team-pricing-profile")).toBeVisible();
			await expect(page.getByTestId("team-pricing-profile-badge-mode")).toBeVisible();
			await page.getByTestId("team-pricing-profile-edit").click();
			await expect(page.getByTestId("team-pricing-profile-sheet")).toBeVisible();
			await expect(page.getByTestId("team-pricing-profile-mode")).toBeVisible();
			await expect(page.getByTestId("team-pricing-profile-margin")).toHaveValue("1");
			await expect(page.getByTestId("team-pricing-profile-reset")).toBeDisabled();

			await page.getByTestId("team-pricing-profile-margin").fill("0.5");
			await page.getByTestId("team-pricing-profile-save").click();
			await expect(page.getByTestId("team-pricing-profile-margin-error")).toBeVisible();

			await page.getByTestId("team-pricing-profile-margin").fill("1.25");
			const [saveResponse] = await Promise.all([
				page.waitForResponse(
					(r) =>
						apiPath(r.url()) === `/api/reports/team-pricing-profiles/${team.id}` &&
						r.request().method() === "PUT",
				),
				page.getByTestId("team-pricing-profile-save").click(),
			]);
			expect(saveResponse.status()).toBe(200);
			await expect(page.getByTestId("team-pricing-profile-sheet")).toHaveCount(0);
			await expect(page.getByTestId("team-pricing-profile-badge-mode")).toContainText("1.25");
		} finally {
			await cleanupMemberFixtures(request, { teamIds: [team.id] });
		}
	});

	test("expands/collapses zero-usage members and links the full usage view to team-filtered logs", async ({
		page,
		request,
	}) => {
		await ensureAdminSession(request);
		const team = await createTeam(request, uniqueName("E2E Team Detail Usage"));
		const userIds: string[] = [];
		const suffix = `${Date.now()}-${Math.random().toString(36).slice(2, 7)}`;
		try {
			const inviteA = await createInvitation(request, team.id, `usage-a-${suffix}@example.com`, "member");
			const acceptedA = await request.post(`/api/invitations/${encodeURIComponent(inviteA.token)}/accept`, {
				data: { password: "MemberPass123!", display_name: "Usage Active" },
			});
			expect([200, 201]).toContain(acceptedA.status());
			const userA = ((await acceptedA.json()) as { user: { id: string } }).user;
			userIds.push(userA.id);

			const inviteB = await createInvitation(request, team.id, `usage-b-${suffix}@example.com`, "member");
			const acceptedB = await request.post(`/api/invitations/${encodeURIComponent(inviteB.token)}/accept`, {
				data: { password: "MemberPass123!", display_name: "Usage Zero" },
			});
			expect([200, 201]).toContain(acceptedB.status());
			const userB = ((await acceptedB.json()) as { user: { id: string } }).user;
			userIds.push(userB.id);

			// Deterministic cost rollup: member A has usage, member B has none.
			// This keeps the assertion focused on the zero-usage disclosure and
			// avoids generating inference traffic just to populate the table.
			await page.route(`**/api/reports/team/${team.id}/cost-by-member**`, async (route) => {
				await route.fulfill({
					status: 200,
					contentType: "application/json",
					body: JSON.stringify({
						team_id: team.id,
						period: { start: "", end: "" },
						currency: "USD",
						rows: [{ id: userA.id, requests: 4, tokens: 2000, cost: 5 }],
					}),
				});
			});

			await openTeam(page, team.id, "overview");
			await expect(page.getByTestId("team-member-usage")).toBeVisible();
			await expect(page.getByTestId(`team-member-usage-row-${userA.id}`)).toBeVisible();
			await expect(page.getByTestId(`team-member-usage-row-${userB.id}`)).toHaveCount(0);
			const toggle = page.getByTestId("team-member-usage-zero-toggle");
			await expect(toggle).toBeVisible();
			await expect(toggle).toHaveAttribute("aria-expanded", "false");

			await toggle.click();
			await expect(page.getByTestId(`team-member-usage-row-${userB.id}`)).toBeVisible();
			await expect(toggle).toHaveAttribute("aria-expanded", "true");

			await toggle.click();
			await expect(page.getByTestId(`team-member-usage-row-${userB.id}`)).toHaveCount(0);
			await expect(toggle).toHaveAttribute("aria-expanded", "false");

			const logsUrl = urlOf(await page.getByTestId("team-member-usage-view-logs").getAttribute("href"), page.url());
			expect(logsUrl.pathname).toBe("/workspace/logs");
			expect(logsUrl.searchParams.get("team_ids")).toBe(team.id);

			await page.getByTestId("team-member-usage-view-logs").click();
			await expect(page).toHaveURL(/\/workspace\/logs/);
			expect(new URL(page.url()).searchParams.get("team_ids")).toBe(team.id);
		} finally {
			await cleanupMemberFixtures(request, { teamIds: [team.id], userIds });
		}
	});

	test("members page shared-key banner deep-links into team api-key creation", async ({ page, request }) => {
		await ensureAdminSession(request);
		const team = await createTeam(request, uniqueName("E2E Team Detail Members Banner"));
		try {
			await page.goto(`/workspace/governance/teams/${encodeURIComponent(team.id)}/members`);
			await expect(page.getByTestId(`team-members-${team.id}`)).toBeVisible({ timeout: 15_000 });
			const banner = page.getByTestId("team-members-shared-keys-banner");
			await expect(banner).toBeVisible();
			const link = banner.getByTestId("team-members-shared-keys-banner-link");
			const url = urlOf(await link.getAttribute("href"), page.url());
			expect(url.pathname).toBe("/workspace/config/api-keys");
			expect(url.searchParams.get("create")).toBe("1");
			expect(url.searchParams.get("owner")).toBe("team");
			expect(url.searchParams.get("team_id")).toBe(team.id);
			expect(url.searchParams.get("scope_team_id")).toBe(team.id);

			await link.click();
			await expect(page).toHaveURL(/\/workspace\/config\/api-keys/);
			const landed = new URL(page.url());
			expect(landed.searchParams.get("create")).toBe("1");
			expect(landed.searchParams.get("owner")).toBe("team");
			expect(landed.searchParams.get("team_id")).toBe(team.id);
			expect(landed.searchParams.get("scope_team_id")).toBe(team.id);
		} finally {
			await cleanupMemberFixtures(request, { teamIds: [team.id] });
		}
	});
});

test.describe("Team detail — mobile 375x812", () => {
	test.use({ viewport: { width: 375, height: 812 } });

	test("keeps header, tabs, overview, model policies and members usable without horizontal overflow", async ({
		page,
		request,
	}) => {
		await ensureAdminSession(request);
		const team = await createTeam(request, uniqueName("E2E Team Detail Mobile"));
		try {
			await openTeam(page, team.id, "overview");
			await expectNoHorizontalOverflow(page);
			await expect(page.getByTestId("team-detail-back")).toBeVisible();
			await expect(page.getByTestId("team-detail-copy-id")).toBeVisible();
			await expect(page.getByTestId("team-detail-more-actions")).toBeVisible();
			await expect(page.getByTestId("team-detail-tab-overview")).toBeVisible();
			await expect(page.getByTestId("team-overview")).toBeVisible();
			await expect(page.getByTestId("team-overview-shared-keys-blocker")).toBeVisible();

			await page.getByTestId("team-detail-tab-model-policies").click();
			await expect(page).toHaveURL(new RegExp(`tab=model-policies`));
			await expect(page.getByTestId("team-detail-tab-model-policies")).toHaveAttribute("data-state", "active");
			await expect(page.getByTestId("team-model-policies")).toBeVisible();
			await expect(page.getByTestId("team-model-policies-empty-add")).toBeVisible();
			await expectNoHorizontalOverflow(page);

			await page.getByTestId("team-detail-manage-members").click();
			await expect(page).toHaveURL(new RegExp(`/workspace/governance/teams/${team.id}/members$`));
			await expect(page.getByTestId(`team-members-${team.id}`)).toBeVisible({ timeout: 15_000 });
			await expect(page.getByTestId("team-members-back")).toBeVisible();
			await expect(page.getByTestId("team-members-shared-keys-banner-link")).toBeVisible();
			await expectNoHorizontalOverflow(page);
		} finally {
			await cleanupMemberFixtures(request, { teamIds: [team.id] });
		}
	});
});
