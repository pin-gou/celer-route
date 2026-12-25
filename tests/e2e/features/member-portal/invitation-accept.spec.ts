import { expect, test } from "../../core/fixtures/base.fixture";
import {
	acceptInvitationViaApi,
	apiPath,
	cleanupMemberFixtures,
	createInvitation,
	createTeam,
	ensureAdminSession,
	revokeInvitation,
	uniqueEmail,
} from "../../core/fixtures/member.fixture";

test.describe("Member portal — invitation acceptance", () => {
	test("accepts an invitation, signs in at /member, and lands on /member/home", async ({ page, request }) => {
		await ensureAdminSession(request);
		const team = await createTeam(request, `E2E Invite Team ${Date.now()}`);
		const email = uniqueEmail("invitee");
		const displayName = "Invitee Member";
		const password = "InviteePass123!";
		const invitation = await createInvitation(request, team.id, email);

		let userId: string | undefined;
		try {
			await page.goto(`/invite/${invitation.token}`);
			await expect(page.getByTestId("invite-accept-page")).toBeVisible();
			await expect(page.getByTestId("invite-accept-form")).toBeVisible();
			await expect(page.getByTestId("invite-accept-team-name")).toContainText(team.name);
			await expect(page.getByTestId("invite-accept-role")).toBeVisible();

			await page.getByTestId("invite-accept-display-name").fill(displayName);
			await page.getByTestId("invite-accept-password").fill(password);
			await page.getByTestId("invite-accept-confirm-password").fill(password);

			const [acceptResponse] = await Promise.all([
				page.waitForResponse(
					(r) => apiPath(r.url()) === `/api/invitations/${invitation.token}/accept` && r.request().method() === "POST",
				),
				page.getByTestId("invite-accept-submit").click(),
			]);
			expect(acceptResponse.status()).toBe(201);
			const acceptBody = (await acceptResponse.json()) as { user?: { id: string } };
			userId = acceptBody.user?.id;

			await expect(page.getByTestId("invite-accept-success")).toBeVisible();
			await page.getByTestId("invite-accept-go-member").click();
			await expect(page).toHaveURL(/\/member(?:\?.*)?$/);
			await expect(page.getByTestId("member-login-form")).toBeVisible();

			await page.getByTestId("member-login-email").fill(email);
			await page.getByTestId("member-login-password").fill(password);
			const [loginResponse] = await Promise.all([
				page.waitForResponse((r) => apiPath(r.url()) === "/api/member/login" && r.request().method() === "POST"),
				page.getByTestId("member-login-submit").click(),
			]);
			expect(loginResponse.status()).toBe(200);
			await expect(page).toHaveURL(/\/member\/home(?:\?.*)?$/);
			await expect(page.getByTestId("member-portal")).toBeVisible();
			await expect(page.getByTestId("member-shell-email")).toContainText(email);
			await expect(page.getByTestId(`member-team-${team.id}`)).toContainText(team.name);

			// Re-opening an already-accepted (used) link shows the terminal failure state.
			await page.goto(`/invite/${invitation.token}`);
			await expect(page.getByTestId("invite-accept-failure")).toBeVisible();
			await expect(page.getByTestId("invite-accept-failure-title")).toHaveText(/used|已被使用/i);
			await expect(page.getByTestId("invite-accept-form")).toHaveCount(0);
		} finally {
			await cleanupMemberFixtures(request, {
				teamIds: [team.id],
				userIds: userId ? [userId] : [],
			});
		}
	});

	test("shows the revoked failure state for a revoked invitation", async ({ page, request }) => {
		await ensureAdminSession(request);
		const team = await createTeam(request, `E2E Revoked Invite Team ${Date.now()}`);
		const email = uniqueEmail("revoked");
		try {
			const invitation = await createInvitation(request, team.id, email);
			await revokeInvitation(request, team.id, invitation.id);

			await page.goto(`/invite/${invitation.token}`);
			await expect(page.getByTestId("invite-accept-failure")).toBeVisible();
			await expect(page.getByTestId("invite-accept-failure-title")).toHaveText(/revoked|已撤销/i);
			await expect(page.getByTestId("invite-accept-form")).toHaveCount(0);
		} finally {
			await cleanupMemberFixtures(request, { teamIds: [team.id] });
		}
	});

	test("shows the used failure state when the invitation was already accepted via API", async ({ page, request }) => {
		await ensureAdminSession(request);
		const team = await createTeam(request, `E2E Used Invite Team ${Date.now()}`);
		const email = uniqueEmail("used");
		let userId: string | undefined;
		try {
			const invitation = await createInvitation(request, team.id, email);
			const accepted = await acceptInvitationViaApi(request, invitation.token, {
				password: "UsedInvitePass123!",
				displayName: "Used Invite Member",
			});
			userId = accepted.user.id;

			await page.goto(`/invite/${invitation.token}`);
			await expect(page.getByTestId("invite-accept-failure")).toBeVisible();
			await expect(page.getByTestId("invite-accept-failure-title")).toHaveText(/used|已被使用/i);
			await expect(page.getByTestId("invite-accept-form")).toHaveCount(0);
		} finally {
			await cleanupMemberFixtures(request, {
				teamIds: [team.id],
				userIds: userId ? [userId] : [],
			});
		}
	});
	test("shows inline password policy errors for weak passwords and accepts a strong one", async ({ page, request }) => {
		await ensureAdminSession(request);
		const team = await createTeam(request, `E2E Password Policy Team ${Date.now()}`);
		const email = uniqueEmail("policy");
		const invitation = await createInvitation(request, team.id, email);
		let userId: string | undefined;
		let acceptRequests = 0;
		const onRequest = (req: import("@playwright/test").Request) => {
			if (apiPath(req.url()) === `/api/invitations/${invitation.token}/accept` && req.method() === "POST") {
				acceptRequests += 1;
			}
		};
		page.on("request", onRequest);
		try {
			await page.goto(`/invite/${invitation.token}`);
			await expect(page.getByTestId("invite-accept-form")).toBeVisible();
			await expect(page.getByText(/12 characters|12 个字符/)).toBeVisible();

			await page.getByTestId("invite-accept-display-name").fill("Policy Member");
			await page.getByTestId("invite-accept-password").fill("short");
			await page.getByTestId("invite-accept-confirm-password").fill("short");
			await page.getByTestId("invite-accept-submit").click();

			await expect(page.getByTestId("invite-accept-password-error")).toBeVisible();
			await expect(page.getByTestId("invite-accept-password-error")).toContainText(/at least 12|至少.*12/i);
			await expect(page.getByTestId("invite-accept-form")).toBeVisible();
			// Client-side validation blocks submission — no network request is sent.
			await page.waitForTimeout(300);
			expect(acceptRequests).toBe(0);

			const strongPassword = "PolicyPass123!";
			await page.getByTestId("invite-accept-password").fill(strongPassword);
			await page.getByTestId("invite-accept-confirm-password").fill(strongPassword);
			const [acceptResponse] = await Promise.all([
				page.waitForResponse(
					(r) => apiPath(r.url()) === `/api/invitations/${invitation.token}/accept` && r.request().method() === "POST",
				),
				page.getByTestId("invite-accept-submit").click(),
			]);
			expect(acceptResponse.status()).toBe(201);
			const acceptBody = (await acceptResponse.json()) as { user?: { id: string } };
			userId = acceptBody.user?.id;
			await expect(page.getByTestId("invite-accept-success")).toBeVisible();
		} finally {
			page.off("request", onRequest);
			await cleanupMemberFixtures(request, {
				teamIds: [team.id],
				userIds: userId ? [userId] : [],
			});
		}
	});
});
