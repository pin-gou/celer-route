import { expect, test } from "../../core/fixtures/base.fixture";
import {
	apiPath,
	cleanupMemberFixtures,
	createInvitation,
	createTeam,
	expectMemberShellWithoutAdminChrome,
	loginMemberViaUI,
	openMemberBrowser,
	provisionMember,
} from "../../core/fixtures/member.fixture";

// Member-portal smoke: /member/{home,keys,usage,setup-guide,requests,settings}
// are owned by the SPA (not the static 404 page) and guarded by the /member
// layout loader, which redirects an unauthenticated visitor to the member
// login surface at /member.
const PROTECTED_MEMBER_ROUTES = [
	"/member/home",
	"/member/invitations",
	"/member/teams",
	"/member/teams/e2e-team",
	"/member/keys",
	"/member/usage",
	"/member/logs",
	"/member/models",
	"/member/setup-guide",
	"/member/requests",
	"/member/settings",
];

test.describe("Member portal — unauthenticated redirects", () => {
	for (const route of PROTECTED_MEMBER_ROUTES) {
		test(`${route} redirects unauthenticated visitors to /member`, async ({ page }) => {
			const response = await page.goto(route);
			expect(response).not.toBeNull();
			await expect(page).toHaveURL(/\/member(?:\?.*)?$/, { timeout: 10_000 });
			const body = await page.locator("body").innerText();
			expect(body).not.toMatch(/Page not found/);
			await expect(page.getByTestId("member-login-form")).toBeVisible();
			await expect(page.getByTestId("member-login-email")).toBeVisible();
			await expect(page.getByTestId("member-login-password")).toBeVisible();
			await expect(page.getByTestId("member-login-submit")).toBeVisible();
		});
	}
});

test.describe("Member portal — signed-in member journey", () => {
	test("exposes grouped member nav, My Teams workspace entry, breadcrumb, and member quick navigation", async ({
		browser,
		baseURL,
		request,
	}) => {
		const member = await provisionMember({ request, role: "owner" });
		const { context, page } = await openMemberBrowser(browser, baseURL);

		try {
			await loginMemberViaUI(page, member.email, member.password);

			// Grouped navigation + My Teams list + breadcrumb.
			await expect(page.getByTestId("member-shell-nav-section-workspace")).toBeVisible();
			await expect(page.getByTestId("member-shell-nav-section-access")).toBeVisible();
			await expect(page.getByTestId("member-shell-nav-section-account")).toBeVisible();
			await page.getByTestId("member-shell-nav-teams").click();
			await expect(page).toHaveURL(/\/member\/teams$/);
			await expect(page.getByTestId("member-teams")).toBeVisible();
			await expect(page.getByTestId("member-breadcrumb")).toBeVisible();
			const workspaceLink = page.getByTestId(`member-teams-workspace-${member.team.id}`);
			await expect(workspaceLink).toBeVisible();

			// Member-scoped quick navigation palette (never the admin palette).
			await page.getByTestId("member-shell-command-palette-trigger").click();
			await expect(page.getByTestId("member-command-palette")).toBeVisible();
			await expect(page.getByTestId("command-palette")).toHaveCount(0);
			await page.getByTestId("member-command-palette-input").fill("Setup guide");
			await expect(page.getByTestId("member-command-palette-item-nav-setup-guide")).toBeVisible();
			await page.keyboard.press("Escape");
			await expect(page.getByTestId("member-command-palette")).toHaveCount(0);

			// Deep-linked team workspace + breadcrumb back to My Teams.
			await workspaceLink.click();
			await expect(page).toHaveURL(new RegExp(`/member/teams/${member.team.id}$`));
			await expect(page.getByTestId(`member-team-workspace-${member.team.id}`)).toBeVisible();
			await expect(page.getByTestId("member-breadcrumb-current")).toHaveText(/Team workspace|团队工作台/i);
			await page.getByTestId("member-breadcrumb-link-item:teams").click();
			await expect(page).toHaveURL(/\/member\/teams$/);
		} finally {
			await context.close();
			await member.cleanup();
		}
	});

	test("navigates home → keys → usage → setup-guide → settings, manages a key, and signs out", async ({ browser, baseURL, request }) => {
		const member = await provisionMember({ request, withSharedConfig: true });
		const { context, page } = await openMemberBrowser(browser, baseURL);

		try {
			await loginMemberViaUI(page, member.email, member.password);

			// Home: identity + team + member-only chrome.
			await expect(page.getByTestId("member-shell-email")).toContainText(member.email);
			await expect(page.getByTestId(`member-team-${member.team.id}`)).toBeVisible();
			await expectMemberShellWithoutAdminChrome(page);

			// Keys: create → one-time value → rotate → disable.
			await page.getByTestId("member-shell-nav-keys").click();
			await expect(page).toHaveURL(/\/member\/keys$/);
			await expect(page.getByTestId("member-keys")).toBeVisible();
			await expect(page.getByTestId("member-keys-title")).toBeVisible();

			const keyName = `journey-key-${Date.now()}`;
			await page.getByTestId("member-key-create-open").click();
			await expect(page.getByTestId("member-key-create-sheet")).toBeVisible();
			await expect(page.getByTestId("member-key-create-team-resolved")).toContainText(member.team.name);
			await page.getByTestId("member-key-create-name").fill(keyName);

			const [createResponse] = await Promise.all([
				page.waitForResponse((r) => apiPath(r.url()) === "/api/member/virtual-keys" && r.request().method() === "POST"),
				page.getByTestId("member-key-create-submit").click(),
			]);
			expect(createResponse.status()).toBe(201);
			const createBody = (await createResponse.json()) as {
				virtual_key: { id: string; name: string; value: string };
			};
			const vkId = createBody.virtual_key.id;
			const createdValue = createBody.virtual_key.value;
			expect(createdValue).toMatch(/^sk-bf-/);

			await expect(page.getByTestId("member-key-created-warning")).toBeVisible();
			await expect(page.getByTestId("member-key-created-value")).toHaveText(createdValue);
			await page.getByTestId("member-key-create-done").click();
			await expect(page.getByTestId("member-key-create-sheet")).toHaveCount(0);

			const keyRow = page.getByTestId(`member-keys-row-${vkId}`);
			await expect(keyRow).toBeVisible();
			await expect(keyRow).toContainText(keyName);

			// Rotate exposes a fresh one-time value.
			await page.getByTestId(`member-keys-rotate-${vkId}`).click();
			await expect(page.getByTestId("member-key-rotate-sheet")).toBeVisible();
			const [rotateResponse] = await Promise.all([
				page.waitForResponse((r) => apiPath(r.url()) === `/api/member/virtual-keys/${vkId}/rotate` && r.request().method() === "POST"),
				page.getByTestId("member-key-rotate-submit").click(),
			]);
			expect(rotateResponse.status()).toBe(200);
			const rotateBody = (await rotateResponse.json()) as {
				virtual_key: { id: string; value: string };
			};
			const rotatedValue = rotateBody.virtual_key.value;
			expect(rotatedValue).toMatch(/^sk-bf-/);
			expect(rotatedValue).not.toBe(createdValue);
			await expect(page.getByTestId("member-key-rotate-created-warning")).toBeVisible();
			await expect(page.getByTestId("member-key-rotate-created-value")).toHaveText(rotatedValue);
			await page.getByTestId("member-key-rotate-done").click();
			await expect(page.getByTestId("member-key-rotate-sheet")).toHaveCount(0);

			// Disable removes the key from the active list.
			await page.getByTestId(`member-keys-disable-${vkId}`).click();
			await expect(page.getByTestId("member-key-disable-dialog")).toBeVisible();
			const [disableResponse] = await Promise.all([
				page.waitForResponse((r) => apiPath(r.url()) === `/api/member/virtual-keys/${vkId}/disable` && r.request().method() === "POST"),
				page.getByTestId("member-key-disable-confirm").click(),
			]);
			expect(disableResponse.status()).toBe(200);
			await expect(page.getByTestId(`member-keys-row-${vkId}`)).toHaveCount(0);

			// Usage: member-scoped view reflects no active keys after disable.
			await page.getByTestId("member-shell-nav-usage").click();
			await expect(page).toHaveURL(/\/member\/usage$/);
			await expect(page.getByTestId("member-usage")).toBeVisible();
			await expect(page.getByTestId("member-usage-title")).toBeVisible();
			await expect(page.getByTestId("member-usage-vk-count")).toHaveText("0");

			// Setup guide: available base URL and no active keys listed.
			await page.getByTestId("member-shell-nav-setup-guide").click();
			await expect(page).toHaveURL(/\/member\/setup-guide$/);
			await expect(page.getByTestId("member-setup-guide")).toBeVisible();
			await expect(page.getByTestId("member-setup-guide-base-url")).not.toBeEmpty();
			await expect(page.getByTestId("member-setup-guide-no-keys")).toBeVisible();

			// Settings: update profile, then sign out.
			await page.getByTestId("member-shell-nav-settings").click();
			await expect(page).toHaveURL(/\/member\/settings$/);
			await expect(page.getByTestId("member-settings")).toBeVisible();
			await expect(page.getByTestId("member-settings-email")).toHaveValue(member.email);
			await expectMemberShellWithoutAdminChrome(page);

			const updatedName = `Updated Member ${Date.now()}`;
			await page.getByTestId("member-settings-display-name").fill(updatedName);
			const [profileResponse] = await Promise.all([
				page.waitForResponse((r) => apiPath(r.url()) === "/api/member/me" && r.request().method() === "PUT"),
				page.getByTestId("member-settings-profile-submit").click(),
			]);
			expect(profileResponse.status()).toBe(200);
			await page.reload();
			await expect(page.getByTestId("member-settings")).toBeVisible();
			await expect(page.getByTestId("member-settings-display-name")).toHaveValue(updatedName);

			const [logoutResponse] = await Promise.all([
				page.waitForResponse((r) => apiPath(r.url()) === "/api/member/logout" && r.request().method() === "POST"),
				page.getByTestId("member-shell-signout").click(),
			]);
			expect(logoutResponse.status()).toBe(200);
			await expect(page).toHaveURL(/\/member(?:\?.*)?$/);
			await expect(page.getByTestId("member-login-form")).toBeVisible();
			await expect(page.getByTestId("member-shell")).toHaveCount(0);
		} finally {
			await context.close();
			await member.cleanup();
		}
	});
	test("ordinary member sees read-only My Teams, grouped nav, breadcrumb, and no team workspace entry", async ({
		browser,
		baseURL,
		request,
	}) => {
		const member = await provisionMember({ request, role: "member" });
		const { context, page } = await openMemberBrowser(browser, baseURL);

		try {
			await loginMemberViaUI(page, member.email, member.password);

			await expect(page.getByTestId("member-shell-nav-section-workspace")).toBeVisible();
			await page.getByTestId("member-shell-nav-teams").click();
			await expect(page).toHaveURL(/\/member\/teams$/);
			await expect(page.getByTestId("member-teams")).toBeVisible();
			await expect(page.getByTestId(`member-teams-row-${member.team.id}`)).toBeVisible();
			await expect(page.getByTestId(`member-teams-workspace-${member.team.id}`)).toHaveCount(0);
			await expect(page.getByTestId(`member-teams-member-hint-${member.team.id}`)).toBeVisible();
			await expect(page.getByTestId("member-breadcrumb-current")).toHaveText(/My teams|我的团队/i);

			await page.getByTestId("member-shell-command-palette-trigger").click();
			await expect(page.getByTestId("member-command-palette")).toBeVisible();
			await expect(page.getByTestId("member-command-palette-group-workspace")).toBeVisible();
			await expect(page.getByTestId("member-command-palette-group-teams")).toHaveCount(0);
			const input = page.getByTestId("member-command-palette-input");
			await input.fill("邀请");
			await expect(page.getByTestId("member-command-palette-item-nav-invitations")).toBeVisible();
			await input.fill("access");
			await expect(page.getByTestId("member-command-palette-item-nav-setup-guide")).toBeVisible();
			await expect(page.getByTestId(`member-command-palette-item-team-${member.team.id}`)).toHaveCount(0);
			await page.keyboard.press("Escape");
			await expect(page.getByTestId("member-command-palette")).toHaveCount(0);

			await expectMemberShellWithoutAdminChrome(page);
		} finally {
			await context.close();
			await member.cleanup();
		}
	});

	test("shows the pending invitation badge and opens the member invitations inbox", async ({
		browser,
		baseURL,
		request,
	}) => {
		const member = await provisionMember({ request, role: "member" });
		const inviteTeam = await createTeam(request, `E2E Pending Invite Team ${Date.now()}`);
		let invitationId = "";
		const { context, page } = await openMemberBrowser(browser, baseURL);

		try {
			const invitation = await createInvitation(request, inviteTeam.id, member.email, "member");
			invitationId = invitation.id;
			await loginMemberViaUI(page, member.email, member.password);

			const badge = page.getByTestId("member-shell-nav-invitations-badge");
			await expect(badge).toBeVisible();
			await expect(badge).toHaveText("1");
			await expect(badge).toHaveAttribute("aria-label", /pending invitation|待处理邀请/i);

			await page.getByTestId("member-shell-nav-invitations").click();
			await expect(page).toHaveURL(/\/member\/invitations$/);
			await expect(page.getByTestId("member-invitations")).toBeVisible();
			await expect(page.getByTestId(`member-invitation-row-${invitationId}`)).toBeVisible();
			await expect(page.getByTestId(`member-invitation-team-${invitationId}`)).toContainText(inviteTeam.name);
		} finally {
			await context.close();
			await cleanupMemberFixtures(request, {
				teamIds: [member.team.id, inviteTeam.id],
				userIds: member.userId ? [member.userId] : [],
				extraVirtualKeyIds: member.teamVirtualKeyId ? [member.teamVirtualKeyId] : [],
				providerKey: member.createdProviderKey,
			});
		}
	});

	test("keeps grouped member nav scrollable and account actions accessible on a phone viewport", async ({
		browser,
		baseURL,
		request,
	}) => {
		const member = await provisionMember({ request, role: "member" });
		const { context, page } = await openMemberBrowser(browser, baseURL);

		try {
			await page.setViewportSize({ width: 375, height: 812 });
			await loginMemberViaUI(page, member.email, member.password);

			const nav = page.getByTestId("member-shell-nav");
			await expect(nav).toBeVisible();
			await expect(page.getByTestId("member-shell-nav-section-workspace")).toBeVisible();
			const scroll = await nav.evaluate((el) => ({
				overflowX: getComputedStyle(el).overflowX,
				scrollWidth: el.scrollWidth,
				clientWidth: el.clientWidth,
			}));
			expect(["auto", "scroll"]).toContain(scroll.overflowX);
			expect(scroll.scrollWidth).toBeGreaterThan(scroll.clientWidth);

			// Account identity and sign-out live in the account menu on mobile.
			await expect(page.getByTestId("member-shell-email")).toHaveCount(0);
			const accountTrigger = page.getByTestId("member-shell-account-menu-trigger");
			await expect(accountTrigger).toBeVisible();
			await accountTrigger.click();
			await expect(page.getByTestId("member-shell-account-menu")).toBeVisible();
			await expect(page.getByTestId("member-shell-email")).toContainText(member.email);
			await expect(page.getByTestId("member-shell-role")).toBeVisible();
			await expect(page.getByTestId("member-shell-signout")).toBeVisible();
			await page.keyboard.press("Escape");

			// Entries remain reachable by scrolling the horizontal nav.
			await page.getByTestId("member-shell-nav-keys").click();
			await expect(page).toHaveURL(/\/member\/keys$/);
			await expect(page.getByTestId("member-breadcrumb")).toBeVisible();
		} finally {
			await context.close();
			await member.cleanup();
		}
	});

});
