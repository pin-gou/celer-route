import { APIRequestContext, APIResponse, Browser, BrowserContext, Page, expect } from "@playwright/test";

/**
 * Real-member test helpers for /member/* and /invite/$token flows.
 *
 * Admin is logged in through /api/session/login when dashboard auth is enabled
 * (local env / password-protected deployments) and left untouched when auth is
 * open (the default CI config). Every helper is safe to call repeatedly; the
 * cookie jar lives on the supplied APIRequestContext.
 */

const DEFAULT_ADMIN_USERNAME = "admin";
const DEFAULT_ADMIN_PASSWORD = "CelerRoute-2026";

export const MEMBER_PASSWORD = "MemberPass123!";

function randomSuffix(): string {
	return `${Date.now()}-${Math.random().toString(36).slice(2, 8)}`;
}

export function uniqueTeamName(prefix = "E2E Member Team"): string {
	return `${prefix} ${randomSuffix()}`;
}

export function uniqueEmail(prefix = "member"): string {
	return `${prefix}-${randomSuffix()}@example.com`;
}

export function apiPath(url: string): string {
	return new URL(url).pathname;
}

async function readJson<T>(response: APIResponse, operation: string): Promise<T> {
	if (!response.ok()) {
		const body = await response.text().catch(() => "");
		throw new Error(`${operation} failed: ${response.status()} ${response.statusText()} ${body}`);
	}
	return response.json() as Promise<T>;
}

export async function ensureAdminSession(request: APIRequestContext): Promise<void> {
	const stateRes = await request.get("/api/session/is-auth-enabled");
	const state = await readJson<{ is_auth_enabled?: boolean; has_valid_token?: boolean }>(stateRes, "Check dashboard auth state");
	if (!state.is_auth_enabled || state.has_valid_token) return;

	const username = process.env.BIFROST_ADMIN_USERNAME || DEFAULT_ADMIN_USERNAME;
	const password = process.env.BIFROST_ADMIN_PASSWORD || DEFAULT_ADMIN_PASSWORD;
	const loginRes = await request.post("/api/session/login", {
		data: { username, password },
	});
	if (!loginRes.ok()) {
		const body = await loginRes.text().catch(() => "");
		throw new Error(
			`Admin login failed: ${loginRes.status()} ${loginRes.statusText()} ${body}. ` +
				`Set BIFROST_ADMIN_USERNAME / BIFROST_ADMIN_PASSWORD if the local env overrides them.`,
		);
	}
}

export interface TeamFixture {
	id: string;
	name: string;
}

export interface TeamBudgetFixture {
	maxLimit: number;
	resetDuration?: string;
}

export interface CreateTeamOptions {
	budgets?: TeamBudgetFixture[];
}

export async function createTeam(request: APIRequestContext, name?: string, options: CreateTeamOptions = {}): Promise<TeamFixture> {
	await ensureAdminSession(request);
	const teamName = name ?? uniqueTeamName();
	const data =
		options.budgets && options.budgets.length > 0
			? {
					name: teamName,
					budgets: options.budgets.map((budget) => ({
						max_limit: budget.maxLimit,
						reset_duration: budget.resetDuration ?? "1M",
					})),
				}
			: { name: teamName };
	const res = await request.post("/api/governance/teams", { data });
	const body = await readJson<{ team: { id: string; name: string } }>(res, "Create team");
	return body.team;
}

export interface InvitationFixture {
	id: string;
	token: string;
	link: string;
	email: string;
}

export async function createInvitation(
	request: APIRequestContext,
	teamId: string,
	email: string,
	role: "member" | "admin" | "owner" = "member",
): Promise<InvitationFixture> {
	await ensureAdminSession(request);
	const res = await request.post(`/api/governance/teams/${encodeURIComponent(teamId)}/invitations`, {
		data: { email, role },
	});
	const body = await readJson<{
		invitation: { id: string; token?: string };
		token?: string;
		link?: string;
	}>(res, "Create invitation");
	const token = body.token ?? body.invitation.token ?? "";
	if (!token) throw new Error("Create invitation response did not include a token");
	return {
		id: body.invitation.id,
		token,
		link: body.link ?? `/invite/${token}`,
		email,
	};
}

export async function revokeInvitation(request: APIRequestContext, teamId: string, invitationId: string): Promise<void> {
	await ensureAdminSession(request);
	const res = await request.post(
		`/api/governance/teams/${encodeURIComponent(teamId)}/invitations/${encodeURIComponent(invitationId)}/revoke`,
	);
	await readJson<{ invitation: unknown }>(res, "Revoke invitation");
}

export async function acceptInvitationViaApi(
	request: APIRequestContext,
	token: string,
	options: { password?: string; displayName?: string } = {},
): Promise<{ user: { id: string; email: string; display_name: string } }> {
	const res = await request.post(`/api/invitations/${encodeURIComponent(token)}/accept`, {
		data: {
			password: options.password ?? MEMBER_PASSWORD,
			display_name: options.displayName ?? "E2E Member",
		},
	});
	return readJson<{ user: { id: string; email: string; display_name: string } }>(res, "Accept invitation");
}

export interface TeamSharedConfigFixture {
	teamVirtualKeyId: string;
	createdProviderKey?: { provider: string; keyId: string };
}

/**
 * A team-owned virtual key carrying one provider config is the template a
 * member key inherits from. Prefer existing seeded provider keys; if the env
 * has a provider but no keys yet, create a placeholder key and clean it up.
 */
export async function createTeamSharedConfig(
	request: APIRequestContext,
	teamId: string,
	teamName: string,
): Promise<TeamSharedConfigFixture> {
	await ensureAdminSession(request);

	const providersRes = await request.get("/api/providers");
	const providersBody = await readJson<{ providers?: { name: string }[] }>(providersRes, "List providers");
	const providerNames = new Set((providersBody.providers ?? []).map((p) => p.name));

	const keysRes = await request.get("/api/keys");
	const keysBody = await readJson<unknown>(keysRes, "List provider keys");
	const keys = (Array.isArray(keysBody) ? keysBody : []) as { key_id?: string; provider?: string }[];

	let picked = keys.find((k) => k.key_id && k.provider && providerNames.has(k.provider));
	let createdProviderKey: { provider: string; keyId: string } | undefined;

	if (!picked) {
		const providerName = [...providerNames][0];
		if (!providerName) {
			throw new Error("No configured provider is available to create member shared config");
		}
		const keyName = `e2e-member-shared-${randomSuffix()}`;
		const createRes = await request.post(`/api/providers/${encodeURIComponent(providerName)}/keys`, {
			data: {
				name: keyName,
				value: "sk-e2e-member-shared-placeholder",
				models: ["*"],
				weight: 1,
			},
		});
		const created = await readJson<{ id?: string; key_id?: string }>(createRes, "Create placeholder provider key");
		const keyId = created.key_id ?? created.id;
		if (!keyId) throw new Error("Created provider key did not return an id");
		picked = { key_id: keyId, provider: providerName };
		createdProviderKey = { provider: providerName, keyId };
	}

	const vkRes = await request.post("/api/governance/virtual-keys", {
		data: {
			name: `${teamName} shared ${randomSuffix()}`,
			team_id: teamId,
			provider_configs: [
				{
					provider: picked.provider,
					allowed_models: ["*"],
					key_ids: [picked.key_id],
				},
			],
		},
	});
	const vkBody = await readJson<{ virtual_key: { id: string } }>(vkRes, "Create team shared virtual key");
	return {
		teamVirtualKeyId: vkBody.virtual_key.id,
		createdProviderKey,
	};
}

export interface PolicyKeyCleanupOptions {
	teamIds?: string[];
	userIds?: string[];
	extraVirtualKeyIds?: string[];
	providerKey?: { provider: string; keyId: string };
}

/**
 * Best-effort cleanup of fixtures created by the member helpers. Errors are
 * swallowed so a failed cleanup never masks the actual test failure.
 */
export async function cleanupMemberFixtures(request: APIRequestContext, options: PolicyKeyCleanupOptions = {}): Promise<void> {
	const ignore = async (promise: Promise<unknown>) => {
		try {
			await promise;
		} catch {
			// best effort
		}
	};

	await ignore(ensureAdminSession(request));

	for (const vkId of options.extraVirtualKeyIds ?? []) {
		await ignore(request.delete(`/api/governance/virtual-keys/${encodeURIComponent(vkId)}`));
	}

	for (const userId of options.userIds ?? []) {
		try {
			const res = await request.get(`/api/governance/virtual-keys?user_id=${encodeURIComponent(userId)}&limit=200`);
			if (res.ok()) {
				const body = (await res.json()) as { virtual_keys?: { id: string }[] };
				for (const vk of body.virtual_keys ?? []) {
					await ignore(request.delete(`/api/governance/virtual-keys/${encodeURIComponent(vk.id)}`));
				}
			}
		} catch {
			// best effort
		}
		await ignore(request.delete(`/api/governance/users/${encodeURIComponent(userId)}`));
	}

	if (options.providerKey) {
		await ignore(
			request.delete(
				`/api/providers/${encodeURIComponent(options.providerKey.provider)}/keys/${encodeURIComponent(options.providerKey.keyId)}`,
			),
		);
	}

	for (const teamId of options.teamIds ?? []) {
		await ignore(request.delete(`/api/governance/teams/${encodeURIComponent(teamId)}`));
	}
}

export interface ProvisionMemberOptions {
	request: APIRequestContext;
	email?: string;
	password?: string;
	displayName?: string;
	teamName?: string;
	role?: "member" | "admin" | "owner";
	withSharedConfig?: boolean;
	teamBudgets?: TeamBudgetFixture[];
}

export interface ProvisionedMember {
	email: string;
	password: string;
	displayName: string;
	userId: string;
	team: TeamFixture;
	invitation: InvitationFixture;
	teamVirtualKeyId?: string;
	createdProviderKey?: { provider: string; keyId: string };
	cleanup: () => Promise<void>;
}

/**
 * Creates a team, optionally a team-owned shared-config VK, invites a member,
 * and accepts the invitation via API. Returns a cleanup callback.
 */
export async function provisionMember(options: ProvisionMemberOptions): Promise<ProvisionedMember> {
	const { request } = options;
	await ensureAdminSession(request);

	const team = await createTeam(request, options.teamName, { budgets: options.teamBudgets });
	const email = options.email ?? uniqueEmail();
	const password = options.password ?? MEMBER_PASSWORD;
	const displayName = options.displayName ?? "E2E Member";

	let teamVirtualKeyId: string | undefined;
	let createdProviderKey: { provider: string; keyId: string } | undefined;
	let userId = "";
	let sharedConfig: TeamSharedConfigFixture | undefined;

	const cleanup = async () => {
		await cleanupMemberFixtures(request, {
			teamIds: [team.id],
			userIds: userId ? [userId] : [],
			extraVirtualKeyIds: teamVirtualKeyId ? [teamVirtualKeyId] : [],
			providerKey: createdProviderKey,
		});
	};

	try {
		if (options.withSharedConfig) {
			sharedConfig = await createTeamSharedConfig(request, team.id, team.name);
			teamVirtualKeyId = sharedConfig.teamVirtualKeyId;
			createdProviderKey = sharedConfig.createdProviderKey;
		}
		const invitation = await createInvitation(request, team.id, email, options.role ?? "member");
		const accepted = await acceptInvitationViaApi(request, invitation.token, { password, displayName });
		userId = accepted.user.id;
		return {
			email,
			password,
			displayName,
			userId,
			team,
			invitation,
			teamVirtualKeyId,
			createdProviderKey,
			cleanup,
		};
	} catch (error) {
		await cleanup();
		throw error;
	}
}

/**
 * Snoozes the workspace onboarding widget for this browser context so its
 * fixed bottom-right card cannot intercept admin clicks in E2E runs. The
 * widget hides itself when the remind-at cookie is set to a future date.
 */
export async function snoozeOnboardingWidget(page: Page, baseURL?: string): Promise<void> {
	const url = new URL(baseURL ?? process.env.BASE_URL ?? "http://localhost:3008");
	await page.context().addCookies([
		{
			name: "bifrost_onboarding_remind_at",
			value: new Date(Date.now() + 365 * 24 * 60 * 60 * 1000).toISOString(),
			domain: url.hostname,
			path: "/",
		},
	]);
}

/**
 * Creates a member-scoped virtual key through the member session API. The
 * supplied APIRequestContext must already carry the member session cookie
 * (for example the browser context's request client after UI login).
 */
export async function createMemberKeyViaApi(
	request: APIRequestContext,
	options: { name: string; teamId: string },
): Promise<{ id: string; name: string; value: string }> {
	const res = await request.post("/api/member/virtual-keys", {
		data: { name: options.name, team_id: options.teamId },
	});
	const body = await readJson<{ virtual_key: { id: string; name: string; value: string } }>(res, "Create member virtual key");
	return body.virtual_key;
}

export async function openMemberBrowser(browser: Browser, baseURL: string | undefined): Promise<{ context: BrowserContext; page: Page }> {
	const context = await browser.newContext({
		baseURL: baseURL ?? process.env.BASE_URL ?? "http://localhost:3000",
	});
	const page = await context.newPage();
	return { context, page };
}

export async function loginMemberViaUI(page: Page, email: string, password: string = MEMBER_PASSWORD): Promise<void> {
	await page.goto("/member");
	await expect(page.getByTestId("member-login-form")).toBeVisible();
	await page.getByTestId("member-login-email").fill(email);
	await page.getByTestId("member-login-password").fill(password);

	const [response] = await Promise.all([
		page.waitForResponse((r) => apiPath(r.url()) === "/api/member/login" && r.request().method() === "POST"),
		page.getByTestId("member-login-submit").click(),
	]);
	expect(response.status()).toBe(200);

	await expect(page).toHaveURL(/\/member\/home(?:\?.*)?$/, { timeout: 10_000 });
	await expect(page.getByTestId("member-portal")).toBeVisible();
}

/**
 * Asserts the member portal renders only member chrome: no admin sidebar,
 * no CommandPalette (not even via Ctrl+K), and no /workspace links.
 */
export async function expectMemberShellWithoutAdminChrome(page: Page): Promise<void> {
	await expect(page.getByTestId("member-shell")).toBeVisible();
	await expect(page.getByTestId("sidebar-collapse-btn")).toHaveCount(0);
	await expect(page.getByTestId("sidebar-open-command-palette")).toHaveCount(0);
	await expect(page.getByTestId("command-palette")).toHaveCount(0);
	await expect(page.locator('a[href^="/workspace"]')).toHaveCount(0);

	await page.keyboard.press("Control+k");
	await expect(page.getByTestId("command-palette")).toHaveCount(0);
	await expect(page.getByTestId("command-palette-input")).toHaveCount(0);
	// N4: the member-scoped quick-navigation palette opens on the same shortcut
	// (not the admin command palette). Close it again so callers can keep using
	// the page underneath.
	const memberPalette = page.getByTestId("member-command-palette");
	await expect(memberPalette).toBeVisible();
	await page.keyboard.press("Escape");
	await expect(memberPalette).toHaveCount(0);
}
