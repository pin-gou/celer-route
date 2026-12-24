import { expect, test } from "../../core/fixtures/base.fixture";
import {
	apiPath,
	cleanupMemberFixtures,
	createMemberKeyViaApi,
	createTeam,
	ensureAdminSession,
	loginMemberViaUI,
	openMemberBrowser,
	provisionMember,
	snoozeOnboardingWidget,
} from "../../core/fixtures/member.fixture";

test.describe("Member portal — key request approval flow", () => {
	test("member submits join_team request and admin approves it", async ({ browser, baseURL, page, request }) => {
		const member = await provisionMember({ request, displayName: "Request Member" });
		const targetTeam = await createTeam(request, `E2E Join Target Team ${Date.now()}`);
		const { context: memberContext, page: memberPage } = await openMemberBrowser(browser, baseURL);
		await snoozeOnboardingWidget(page, baseURL);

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

	test("extend_quota full round-trip applies the prefilled reset_duration and flags a no-grant approval", async ({
		browser,
		baseURL,
		page,
		request,
	}) => {
		const member = await provisionMember({ request, displayName: "Quota Member" });
		const { context: memberContext, page: memberPage } = await openMemberBrowser(browser, baseURL);
		await snoozeOnboardingWidget(page, baseURL);

		try {
			await loginMemberViaUI(memberPage, member.email, member.password);

			await memberPage.getByTestId("member-shell-nav-requests").click();
			await expect(memberPage).toHaveURL(/\/member\/requests$/);
			await memberPage.getByTestId("member-requests-extend-quota").click();
			await expect(memberPage.getByTestId("member-extend-quota-sheet")).toBeVisible();
			await expect(memberPage.getByTestId("extend-quota-current-quota")).toBeVisible();
			await expect(memberPage.getByTestId("extend-quota-overwrite-hint")).toBeVisible();

			await memberPage.getByTestId("extend-quota-budget").fill("120");
			await expect(memberPage.getByTestId("extend-quota-new-total")).toContainText("120.00");
			await memberPage.getByTestId("extend-quota-purpose").fill("Need more budget for evals");

			const [submitResponse] = await Promise.all([
				memberPage.waitForResponse(
					(r) => apiPath(r.url()) === "/api/member/key-requests" && r.request().method() === "POST",
				),
				memberPage.getByTestId("extend-quota-submit").click(),
			]);
			expect(submitResponse.status()).toBe(201);
			const submitBody = (await submitResponse.json()) as {
				key_request: { id: string; kind: string; budget_limit: number; reset_duration: string; status: string };
			};
			const requestId = submitBody.key_request.id;
			expect(submitBody.key_request.kind).toBe("extend_quota");
			expect(submitBody.key_request.budget_limit).toBe(120);
			expect(submitBody.key_request.reset_duration).toBe("1M");
			expect(submitBody.key_request.status).toBe("pending");

			await expect(memberPage.getByTestId(`member-request-row-${requestId}`)).toBeVisible();
			await expect(memberPage.getByTestId(`member-request-budget-${requestId}`)).toContainText("120.00");
			await expect(memberPage.getByTestId(`member-request-reset-duration-${requestId}`)).toBeVisible();

			// Admin dialog prefills both budget and reset_duration; a direct approve applies the grant.
			await ensureAdminSession(page.request);
			await page.goto("/workspace/governance/key-requests");
			await expect(page.getByTestId("key-requests-view")).toBeVisible();
			await expect(page.getByTestId(`key-requests-row-${requestId}`)).toBeVisible();
			await page.getByTestId(`key-requests-approve-${requestId}`).click();
			await expect(page.getByTestId("key-request-decision-dialog")).toBeVisible();
			await expect(page.getByTestId("key-request-budget-limit")).toHaveValue("120");
			await expect(page.getByTestId("key-request-prefill-hint")).toBeVisible();
			await expect(page.getByTestId("key-request-no-grant-warning")).toHaveCount(0);

			const [approveResponse] = await Promise.all([
				page.waitForResponse(
					(r) => apiPath(r.url()) === `/api/governance/key-requests/${requestId}/approve` && r.request().method() === "POST",
				),
				page.getByTestId("key-request-approve-submit").click(),
			]);
			expect(approveResponse.status()).toBe(200);
			const approvePayload = approveResponse.request().postDataJSON() as { budget_limit?: number; reset_duration?: string };
			expect(approvePayload.budget_limit).toBe(120);
			expect(approvePayload.reset_duration).toBe("1M");
			const approveBody = (await approveResponse.json()) as {
				member_quota_applied?: boolean;
				key_request: { status: string; reset_duration?: string | null };
			};
			expect(approveBody.member_quota_applied).toBe(true);
			expect(approveBody.key_request.status).toBe("approved");
			expect(approveBody.key_request.reset_duration).toBe("1M");
			await expect(page.getByTestId("key-request-decision-dialog")).toHaveCount(0);

			// Member sees the new total on /member/usage and the additive team_scopes/note fields.
			await memberPage.goto("/member/usage");
			await expect(memberPage.getByTestId("member-usage")).toBeVisible();
			await expect(memberPage.getByTestId("member-quota-usage")).toContainText("$120.0000");

			const quotaRes = await memberContext.request.get("/api/member/quota");
			expect(quotaRes.status()).toBe(200);
			const quotaBody = (await quotaRes.json()) as {
				scopes: { model_name: string; budgets: { max_limit: number; reset_duration: string }[] }[];
				team_scopes?: { team_id: string; team_name: string }[];
			};
			const wildcard = quotaBody.scopes.find((scope) => scope.model_name === "*");
			expect(wildcard?.budgets[0]?.max_limit).toBe(120);
			expect(wildcard?.budgets[0]?.reset_duration).toBe("1M");
			expect(Array.isArray(quotaBody.team_scopes)).toBe(true);
			expect(quotaBody.team_scopes?.some((scope) => scope.team_id === member.team.id)).toBe(true);

			// A second budgeted request approved with no grant only flips status: warn + member_quota_applied=false.
			const secondRes = await memberContext.request.post("/api/member/key-requests", {
				data: {
					kind: "extend_quota",
					team_id: member.team.id,
					purpose: "Second quota request",
					budget_limit: 200,
					reset_duration: "1d",
				},
			});
			expect(secondRes.status()).toBe(201);
			const secondBody = (await secondRes.json()) as { key_request: { id: string; reset_duration: string | null } };
			const secondRequestId = secondBody.key_request.id;
			expect(secondBody.key_request.reset_duration).toBe("1d");

			await page.reload();
			await expect(page.getByTestId(`key-requests-row-${secondRequestId}`)).toBeVisible();
			await page.getByTestId(`key-requests-approve-${secondRequestId}`).click();
			await expect(page.getByTestId("key-request-decision-dialog")).toBeVisible();
			await expect(page.getByTestId("key-request-budget-limit")).toHaveValue("200");
			await page.getByTestId("key-request-reset-duration").click();
			await page.getByTestId("key-request-reset-duration-none").click();
			await page.getByTestId("key-request-budget-limit").fill("");
			await expect(page.getByTestId("key-request-no-grant-warning")).toBeVisible();

			const [noGrantResponse] = await Promise.all([
				page.waitForResponse(
					(r) =>
						apiPath(r.url()) === `/api/governance/key-requests/${secondRequestId}/approve` && r.request().method() === "POST",
				),
				page.getByTestId("key-request-approve-submit").click(),
			]);
			expect(noGrantResponse.status()).toBe(200);
			const noGrantPayload = noGrantResponse.request().postDataJSON() as { budget_limit?: number; reset_duration?: string };
			expect(noGrantPayload.budget_limit).toBeUndefined();
			expect(noGrantPayload.reset_duration).toBeUndefined();
			const noGrantBody = (await noGrantResponse.json()) as { member_quota_applied?: boolean };
			expect(noGrantBody.member_quota_applied).toBe(false);

			const quotaAfter = await memberContext.request.get("/api/member/quota");
			const quotaAfterBody = (await quotaAfter.json()) as {
				scopes: { model_name: string; budgets: { max_limit: number }[] }[];
			};
			const wildcardAfter = quotaAfterBody.scopes.find((scope) => scope.model_name === "*");
			expect(wildcardAfter?.budgets[0]?.max_limit).toBe(120);
		} finally {
			await memberContext.close();
			await member.cleanup();
		}
	});

	test("add_vk guides admin to prefilled VK creation and backfills the linked key", async ({ browser, baseURL, page, request }) => {
		const member = await provisionMember({ request, displayName: "Add Key Member", withSharedConfig: true });
		const { context: memberContext, page: memberPage } = await openMemberBrowser(browser, baseURL);
		await snoozeOnboardingWidget(page, baseURL);
		let memberKeyId = "";

		try {
			await loginMemberViaUI(memberPage, member.email, member.password);
			const memberKey = await createMemberKeyViaApi(memberContext.request, {
				name: `add-vk-target-${Date.now()}`,
				teamId: member.team.id,
			});
			memberKeyId = memberKey.id;

			await memberPage.getByTestId("member-shell-nav-requests").click();
			await expect(memberPage).toHaveURL(/\/member\/requests$/);
			await memberPage.getByTestId("member-requests-add-vk").click();
			await expect(memberPage.getByTestId("member-add-vk-sheet")).toBeVisible();
			await memberPage.getByTestId("add-vk-purpose").fill("Need a key for CI");
			await memberPage.getByTestId("add-vk-models").fill("gpt-4o-mini");

			const [submitResponse] = await Promise.all([
				memberPage.waitForResponse(
					(r) => apiPath(r.url()) === "/api/member/key-requests" && r.request().method() === "POST",
				),
				memberPage.getByTestId("add-vk-submit").click(),
			]);
			expect(submitResponse.status()).toBe(201);
			const submitBody = (await submitResponse.json()) as {
				key_request: { id: string; kind: string; requested_models?: string[] };
			};
			const requestId = submitBody.key_request.id;
			expect(submitBody.key_request.kind).toBe("add_vk");
			expect(submitBody.key_request.requested_models).toEqual(["gpt-4o-mini"]);
			await expect(memberPage.getByTestId(`member-request-row-${requestId}`)).toBeVisible();

			// Admin dialog shows the create-VK deep link with prefilled query params and the VK selector.
			await ensureAdminSession(page.request);
			await page.goto("/workspace/governance/key-requests");
			await expect(page.getByTestId("key-requests-view")).toBeVisible();
			await expect(page.getByTestId(`key-requests-row-${requestId}`)).toBeVisible();
			await page.getByTestId(`key-requests-approve-${requestId}`).click();
			await expect(page.getByTestId("key-request-decision-dialog")).toBeVisible();
			await expect(page.getByTestId("key-request-add-vk-hint")).toBeVisible();

			const createLink = page.getByTestId("key-request-add-vk-create-link");
			const href = await createLink.getAttribute("href");
			const search = new URL(href ?? "", baseURL ?? "http://localhost:3008").searchParams;
			expect(search.get("create")).toBe("1");
			expect(search.get("owner")).toBe("user");
			expect(search.get("user_id")).toBe(member.userId);
			expect(search.get("team_id")).toBe(member.team.id);
			expect(search.get("scope_team_id")).toBe(member.team.id);

			const selector = page.getByTestId("key-request-virtual-key-id");
			await expect(selector).toBeVisible();
			await selector.getByRole("combobox").click();
			const searchInput = page.locator('[data-slot="search-select-input"] input');
			await expect(searchInput).toBeVisible();
			await searchInput.fill(memberKey.name);
			const option = page.locator('[data-slot="search-select-list"] [role="option"]').filter({ hasText: memberKey.name }).first();
			await expect(option).toBeVisible({ timeout: 10_000 });
			await option.click();
			await expect(selector).toContainText(memberKey.name);

			const [approveResponse] = await Promise.all([
				page.waitForResponse(
					(r) => apiPath(r.url()) === `/api/governance/key-requests/${requestId}/approve` && r.request().method() === "POST",
				),
				page.getByTestId("key-request-approve-submit").click(),
			]);
			expect(approveResponse.status()).toBe(200);
			const approvePayload = approveResponse.request().postDataJSON() as { virtual_key_id?: string };
			expect(approvePayload.virtual_key_id).toBe(memberKey.id);
			const approveBody = (await approveResponse.json()) as {
				key_request: { virtual_key_id?: string; virtual_key_name?: string };
			};
			expect(approveBody.key_request.virtual_key_id).toBe(memberKey.id);
			expect(approveBody.key_request.virtual_key_name).toBe(memberKey.name);

			const adminVkCell = page.getByTestId(`key-requests-virtual-key-${requestId}`);
			await expect(adminVkCell).toContainText(memberKey.name);
			await expect(adminVkCell).toContainText(memberKey.id);

			await memberPage.getByTestId("member-requests-refresh").click();
			const memberVkCell = memberPage.getByTestId(`member-request-vk-${requestId}`);
			await expect(memberVkCell).toContainText(memberKey.name);
			await expect(memberVkCell).toContainText(memberKey.id);
			await expect(memberPage.getByTestId(`member-request-vk-link-${requestId}`)).toBeVisible();
		} finally {
			await memberContext.close();
			await cleanupMemberFixtures(request, {
				teamIds: [member.team.id],
				userIds: member.userId ? [member.userId] : [],
				extraVirtualKeyIds: [...(member.teamVirtualKeyId ? [member.teamVirtualKeyId] : []), ...(memberKeyId ? [memberKeyId] : [])],
				providerKey: member.createdProviderKey,
			});
		}
	});

	test("member leaves team via portal, disables team-scoped key, and rejoins after approval", async ({
		browser,
		baseURL,
		page,
		request,
	}) => {
		const member = await provisionMember({ request, displayName: "Leaving Member", withSharedConfig: true });
		const { context: memberContext, page: memberPage } = await openMemberBrowser(browser, baseURL);
		await snoozeOnboardingWidget(page, baseURL);
		let memberKeyId = "";

		try {
			await loginMemberViaUI(memberPage, member.email, member.password);
			const memberKey = await createMemberKeyViaApi(memberContext.request, {
				name: `leave-team-key-${Date.now()}`,
				teamId: member.team.id,
			});
			memberKeyId = memberKey.id;
			await expect(memberPage.getByTestId(`member-team-${member.team.id}`)).toContainText(member.team.name);

			await memberPage.getByTestId(`member-team-leave-${member.team.id}`).click();
			await expect(memberPage.getByTestId("member-team-leave-dialog")).toBeVisible();
			const [leaveResponse] = await Promise.all([
				memberPage.waitForResponse(
					(r) => apiPath(r.url()) === `/api/member/teams/${member.team.id}` && r.request().method() === "DELETE",
				),
				memberPage.getByTestId("member-team-leave-confirm").click(),
			]);
			expect(leaveResponse.status()).toBe(200);
			const leaveBody = (await leaveResponse.json()) as { disabled_virtual_keys: string[] };
			expect(leaveBody.disabled_virtual_keys).toContain(memberKey.id);
			await expect(memberPage.getByTestId("member-team-leave-dialog")).toHaveCount(0);
			await expect(memberPage.getByTestId(`member-team-${member.team.id}`)).toHaveCount(0);

			const keysRes = await memberContext.request.get("/api/member/virtual-keys");
			expect(keysRes.status()).toBe(200);
			const keysBody = (await keysRes.json()) as {
				virtual_keys: { id: string }[];
				inactive_virtual_keys?: { id: string; status: string }[];
			};
			expect(keysBody.virtual_keys.some((vk) => vk.id === memberKey.id)).toBe(false);
			expect(keysBody.inactive_virtual_keys?.some((vk) => vk.id === memberKey.id && vk.status === "disabled")).toBe(true);

			// The left team is joinable again; submit a join_team request from the portal.
			await memberPage.goto("/member/requests");
			await expect(memberPage.getByTestId("member-requests-view")).toBeVisible();
			await memberPage.getByTestId("member-requests-join-team").click();
			await expect(memberPage.getByTestId("member-join-team-sheet")).toBeVisible();
			const selector = memberPage.getByTestId("join-team-selector");
			await selector.getByRole("combobox").click();
			const searchInput = memberPage.locator('[data-slot="search-select-input"] input');
			await expect(searchInput).toBeVisible();
			await searchInput.fill(member.team.name);
			const option = memberPage
				.locator('[data-slot="search-select-list"] [role="option"]')
				.filter({ hasText: member.team.name })
				.first();
			await expect(option).toBeVisible({ timeout: 10_000 });
			await option.click();
			await memberPage.getByTestId("join-purpose-input").fill("Rejoining after leaving");
			const [submitResponse] = await Promise.all([
				memberPage.waitForResponse(
					(r) => apiPath(r.url()) === "/api/member/key-requests" && r.request().method() === "POST",
				),
				memberPage.getByTestId("join-team-submit").click(),
			]);
			expect(submitResponse.status()).toBe(201);
			const submitBody = (await submitResponse.json()) as { key_request: { id: string; kind: string } };
			const joinRequestId = submitBody.key_request.id;
			expect(submitBody.key_request.kind).toBe("join_team");

			await ensureAdminSession(page.request);
			await page.goto("/workspace/governance/key-requests");
			await expect(page.getByTestId(`key-requests-row-${joinRequestId}`)).toBeVisible();
			await page.getByTestId(`key-requests-approve-${joinRequestId}`).click();
			await expect(page.getByTestId("key-request-join-confirm")).toBeVisible();
			const [approveResponse] = await Promise.all([
				page.waitForResponse(
					(r) => apiPath(r.url()) === `/api/governance/key-requests/${joinRequestId}/approve` && r.request().method() === "POST",
				),
				page.getByTestId("key-request-approve-submit").click(),
			]);
			expect(approveResponse.status()).toBe(200);

			await memberPage.goto("/member/home");
			await expect(memberPage.getByTestId("member-portal")).toBeVisible();
			await expect(memberPage.getByTestId(`member-team-${member.team.id}`)).toContainText(member.team.name);
			const meRes = await memberContext.request.get("/api/member/me");
			expect(meRes.status()).toBe(200);
			const me = (await meRes.json()) as { teams: { id: string; role?: string }[] };
			const rejoined = me.teams.find((team) => team.id === member.team.id);
			expect(rejoined).toBeTruthy();
			expect(rejoined?.role).toBe("member");

			// Rejoining does not auto re-enable the old team-scoped key.
			const keysAfterRes = await memberContext.request.get("/api/member/virtual-keys");
			expect(keysAfterRes.status()).toBe(200);
			const keysAfter = (await keysAfterRes.json()) as {
				virtual_keys: { id: string }[];
				inactive_virtual_keys?: { id: string; status: string }[];
			};
			expect(keysAfter.virtual_keys.some((vk) => vk.id === memberKey.id)).toBe(false);
			expect(keysAfter.inactive_virtual_keys?.some((vk) => vk.id === memberKey.id && vk.status === "disabled")).toBe(true);
		} finally {
			await memberContext.close();
			await cleanupMemberFixtures(request, {
				teamIds: [member.team.id],
				userIds: member.userId ? [member.userId] : [],
				extraVirtualKeyIds: [...(member.teamVirtualKeyId ? [member.teamVirtualKeyId] : []), ...(memberKeyId ? [memberKeyId] : [])],
				providerKey: member.createdProviderKey,
			});
		}
	});

	test("last active owner receives 409 when trying to leave the team", async ({ browser, baseURL, request }) => {
		const member = await provisionMember({ request, displayName: "Owner Member", role: "owner" });
		const { context: memberContext, page: memberPage } = await openMemberBrowser(browser, baseURL);

		try {
			await loginMemberViaUI(memberPage, member.email, member.password);
			await expect(memberPage.getByTestId(`member-team-${member.team.id}`)).toContainText(member.team.name);

			await memberPage.getByTestId(`member-team-leave-${member.team.id}`).click();
			await expect(memberPage.getByTestId("member-team-leave-dialog")).toBeVisible();
			const [leaveResponse] = await Promise.all([
				memberPage.waitForResponse(
					(r) => apiPath(r.url()) === `/api/member/teams/${member.team.id}` && r.request().method() === "DELETE",
				),
				memberPage.getByTestId("member-team-leave-confirm").click(),
			]);
			expect(leaveResponse.status()).toBe(409);

			const meRes = await memberContext.request.get("/api/member/me");
			expect(meRes.status()).toBe(200);
			const me = (await meRes.json()) as { teams: { id: string }[] };
			expect(me.teams.some((team) => team.id === member.team.id)).toBe(true);

			await memberPage.goto("/member/home");
			await expect(memberPage.getByTestId("member-portal")).toBeVisible();
			await expect(memberPage.getByTestId(`member-team-${member.team.id}`)).toBeVisible();
		} finally {
			await memberContext.close();
			await member.cleanup();
		}
	});

	test("member sees team shared budget, available models, keys link and docs link", async ({ browser, baseURL, request }) => {
		const member = await provisionMember({
			request,
			displayName: "Visibility Member",
			withSharedConfig: true,
			teamBudgets: [{ maxLimit: 500, resetDuration: "1M" }],
		});
		const { context: memberContext, page: memberPage } = await openMemberBrowser(browser, baseURL);

		try {
			await loginMemberViaUI(memberPage, member.email, member.password);

			await memberPage.getByTestId("member-shell-nav-usage").click();
			await expect(memberPage).toHaveURL(/\/member\/usage$/);
			const teamBudget = memberPage.getByTestId(`member-team-budget-team-${member.team.id}`);
			await expect(teamBudget).toBeVisible();
			await expect(teamBudget).toContainText(member.team.name);
			await expect(teamBudget).toContainText("$500.0000");
			await expect(memberPage.getByTestId("member-team-budget-402-hint")).toBeVisible();
			await expect(memberPage.getByTestId("member-team-budget-403-hint")).toBeVisible();

			const quotaRes = await memberContext.request.get("/api/member/quota");
			expect(quotaRes.status()).toBe(200);
			const quotaBody = (await quotaRes.json()) as {
				team_scopes?: { team_id: string; team_name: string; budgets: { max_limit: number; reset_duration: string }[] }[];
			};
			const teamScope = quotaBody.team_scopes?.find((scope) => scope.team_id === member.team.id);
			expect(teamScope?.team_name).toBe(member.team.name);
			expect(teamScope?.budgets[0]?.max_limit).toBe(500);
			expect(teamScope?.budgets[0]?.reset_duration).toBe("1M");

			const setupGuideRes = await memberContext.request.get("/api/member/setup-guide");
			expect(setupGuideRes.status()).toBe(200);
			const setupGuide = (await setupGuideRes.json()) as {
				docs: string;
				team_access: {
					team_id: string;
					team_name: string;
					shared_config_ready: boolean;
					providers: { provider: string; allowed_models: string[] }[];
				}[];
			};
			expect(setupGuide.docs).toBe("https://pin-gou.github.io/celer-route/");
			const access = setupGuide.team_access.find((team) => team.team_id === member.team.id);
			expect(access?.shared_config_ready).toBe(true);
			expect(access?.providers.length).toBeGreaterThan(0);
			const provider = access?.providers[0];

			await memberPage.getByTestId("member-shell-nav-setup-guide").click();
			await expect(memberPage).toHaveURL(/\/member\/setup-guide$/);
			await expect(memberPage.getByTestId("member-setup-guide-team-access")).toBeVisible();
			const teamModels = memberPage.getByTestId(`member-setup-guide-models-team-${member.team.id}`);
			await expect(teamModels).toContainText(member.team.name);
			if (provider) {
				await expect(teamModels.getByTestId(`member-setup-guide-models-${member.team.id}-${provider.provider}`)).toBeVisible();
				await expect(memberPage.getByTestId(`member-setup-guide-models-allowed-${member.team.id}-${provider.provider}`)).toBeVisible();
			}
			await expect(memberPage.getByTestId("member-setup-guide-keys-link")).toBeVisible();
			await expect(memberPage.getByTestId("member-setup-guide-docs-link")).toHaveAttribute(
				"href",
				"https://pin-gou.github.io/celer-route/",
			);
		} finally {
			await memberContext.close();
			await member.cleanup();
		}
	});
});
