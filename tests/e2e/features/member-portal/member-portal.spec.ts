import { expect, test } from "../../core/fixtures/base.fixture";
import {
	apiPath,
	expectMemberShellWithoutAdminChrome,
	loginMemberViaUI,
	openMemberBrowser,
	provisionMember,
} from "../../core/fixtures/member.fixture";

// Member-portal smoke: /member/{home,keys,usage,setup-guide,requests,settings}
// are owned by the SPA (not the static 404 page) and guarded by the /member
// layout loader, which redirects an unauthenticated visitor to the member
// login surface at /member.
const PROTECTED_MEMBER_ROUTES = ["/member/home", "/member/keys", "/member/usage", "/member/setup-guide", "/member/requests", "/member/settings"];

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
});
