import { expect, test } from "../../core/fixtures/base.fixture";
import {
	apiPath,
	cleanupMemberFixtures,
	createTeam,
	ensureAdminSession,
	loginMemberViaUI,
	openMemberBrowser,
	provisionMember,
} from "../../core/fixtures/member.fixture";

test.describe("Member portal — key request approval flow", () => {
	test("member submits join_team request and admin approves it", async ({ browser, baseURL, page, request }) => {
		const member = await provisionMember({ request, displayName: "Request Member" });
		const targetTeam = await createTeam(request, `E2E Join Target Team ${Date.now()}`);
		const { context: memberContext, page: memberPage } = await openMemberBrowser(browser, baseURL);

		let requestId = "";
		try {
			await loginMemberViaUI(memberPage, member.email, member.password);

			await memberPage.getByTestId("member-shell-nav-requests").click();
			await expect(memberPage).toHaveURL(/\/member\/requests$/);
			await expect(memberPage.getByTestId("member-requests-view")).toBeVisible();

			await memberPage.getByTestId("member-requests-join-team").click();
			await expect(memberPage.getByTestId("member-join-team-sheet")).toBeVisible();

			const selector = memberPage.getByTestId("join-team-selector");
			await selector.getByRole("combobox").click();
			const searchInput = memberPage.locator('[data-slot="search-select-input"] input');
			await expect(searchInput).toBeVisible();
			await searchInput.fill(targetTeam.name);
			const option = memberPage
				.locator('[data-slot="search-select-list"] [role="option"]')
				.filter({ hasText: targetTeam.name })
				.first();
			await expect(option).toBeVisible({ timeout: 10_000 });
			await option.click();
			await expect(selector).toContainText(targetTeam.name);

			const purpose = "Need access to the target team resources";
			await memberPage.getByTestId("join-purpose-input").fill(purpose);
			const [submitResponse] = await Promise.all([
				memberPage.waitForResponse(
					(r) => apiPath(r.url()) === "/api/member/key-requests" && r.request().method() === "POST",
				),
				memberPage.getByTestId("join-team-submit").click(),
			]);
			expect(submitResponse.status()).toBe(201);
			const submitBody = (await submitResponse.json()) as {
				key_request: { id: string; kind: string; status: string; team_id: string; purpose: string };
			};
			requestId = submitBody.key_request.id;
			expect(submitBody.key_request.kind).toBe("join_team");
			expect(submitBody.key_request.team_id).toBe(targetTeam.id);
			expect(submitBody.key_request.purpose).toBe(purpose);

			await expect(memberPage.getByTestId(`member-request-row-${requestId}`)).toBeVisible();
			await expect(memberPage.getByTestId(`member-request-row-${requestId}`)).toContainText(targetTeam.name);
			await expect(memberPage.getByTestId(`member-request-cancel-${requestId}`)).toBeVisible();
			const statusBadge = memberPage.getByTestId(`member-request-status-${requestId}`);
			const pendingStatusText = (await statusBadge.textContent())?.trim() ?? "";
			expect(pendingStatusText.length).toBeGreaterThan(0);

			// Admin approves from /workspace/governance/key-requests.
			await ensureAdminSession(page.request);
			await page.goto("/workspace/governance/key-requests");
			await expect(page.getByTestId("key-requests-view")).toBeVisible();
			await expect(page.getByTestId(`key-requests-row-${requestId}`)).toBeVisible();
			await page.getByTestId(`key-requests-approve-${requestId}`).click();
			await expect(page.getByTestId("key-request-decision-dialog")).toBeVisible();

			const [approveResponse] = await Promise.all([
				page.waitForResponse(
					(r) => apiPath(r.url()) === `/api/governance/key-requests/${requestId}/approve` && r.request().method() === "POST",
				),
				page.getByTestId("key-request-approve-submit").click(),
			]);
			expect(approveResponse.status()).toBe(200);
			await expect(page.getByTestId("key-request-decision-dialog")).toHaveCount(0);

			// Member sees the status change and gains membership in the target team.
			await memberPage.getByTestId("member-requests-refresh").click();
			await expect(memberPage.getByTestId(`member-request-cancel-${requestId}`)).toHaveCount(0);
			await expect(statusBadge).not.toHaveText(pendingStatusText);

			await memberPage.goto("/member/home");
			await expect(memberPage.getByTestId("member-portal")).toBeVisible();
			await expect(memberPage.getByTestId(`member-team-${targetTeam.id}`)).toContainText(targetTeam.name);
		} finally {
			await memberContext.close();
			await cleanupMemberFixtures(request, {
				teamIds: [member.team.id, targetTeam.id],
				userIds: member.userId ? [member.userId] : [],
				extraVirtualKeyIds: member.teamVirtualKeyId ? [member.teamVirtualKeyId] : [],
				providerKey: member.createdProviderKey,
			});
		}
	});
});
