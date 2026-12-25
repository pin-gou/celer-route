import * as http from "node:http";
import {
	expect,
	type APIRequestContext,
	type ConsoleMessage,
	type Page,
	type Response,
} from "@playwright/test";
import { ensureAdminSession, snoozeOnboardingWidget } from "../../core/fixtures/member.fixture";

export interface AlertWebhookEndpoint {
	id: string;
	name: string;
	url: string;
	events: string[];
	disabled: boolean;
}

export interface AlertRuleRecord {
	id: string;
	name: string;
	scope_type: string;
	scope_id: string;
	metric: string;
	threshold: number;
	comparison: string;
	cooldown_minutes: number;
	status: string;
	channels: Array<{ type: string; webhook_id?: string }>;
	scope_name?: string;
}

export interface AlertEventRecord {
	id: string;
	rule_id: string;
	rule_name?: string;
	rule_deleted?: boolean;
	event: string;
	metric?: string;
	metric_value: number;
	threshold: number;
	message: string;
	delivery_status: string;
	resolved_at: string | null;
}

export interface AlertRuleInput {
	name: string;
	scope_type: string;
	scope_id: string;
	metric: string;
	threshold: number;
	comparison: string;
	cooldown_minutes: number;
	status: string;
	channels: Array<{ type: "webhook"; webhook_id: string }>;
}

export interface WebhookReceiver {
	url: string;
	requests: Array<{ method: string; url: string; body: string }>;
	close: () => Promise<void>;
}

export function apiPath(url: string): string {
	return new URL(url).pathname;
}

export async function prepareAdminPage(page: Page, baseURL?: string): Promise<void> {
	await ensureAdminSession(page.request);
	await snoozeOnboardingWidget(page, baseURL);
}

export async function selectOptionByIndex(page: Page, triggerTestId: string, index: number): Promise<void> {
	await page.getByTestId(triggerTestId).click();
	const options = page.locator('[data-slot="select-item"]');
	await expect(options.nth(index)).toBeVisible();
	await options.nth(index).click();
}

/**
 * Picks an entity from one of the shared EntitySelector wrappers by opening its
 * popover, typing into the server-side search box and selecting the match.
 */
export async function pickEntityOption(page: Page, containerTestId: string, searchText: string): Promise<void> {
	const container = page.getByTestId(containerTestId);
	await container.getByRole("combobox").click();
	const content = page.locator('[data-slot="search-select-content"]');
	await expect(content).toBeVisible();
	await content.locator("input").fill(searchText);
	const option = content.getByText(searchText, { exact: true }).first();
	await expect(option).toBeVisible({ timeout: 10_000 });
	await option.click();
	await expect(content).toHaveCount(0);
}

export async function startWebhookReceiver(statusCode = 204): Promise<WebhookReceiver> {
	const requests: Array<{ method: string; url: string; body: string }> = [];
	const server = http.createServer((req, res) => {
		const chunks: Buffer[] = [];
		req.on("data", (chunk) => chunks.push(chunk));
		req.on("end", () => {
			requests.push({
				method: req.method ?? "",
				url: req.url ?? "",
				body: Buffer.concat(chunks).toString("utf-8"),
			});
			res.writeHead(statusCode);
			res.end();
		});
	});
	await new Promise<void>((resolve) => server.listen(0, "127.0.0.1", resolve));
	const address = server.address();
	const port = typeof address === "object" && address ? address.port : 0;
	return {
		url: `http://127.0.0.1:${port}/hook`,
		requests,
		close: async () => {
			server.closeAllConnections?.();
			await new Promise<void>((resolve, reject) => {
				server.close((error) => (error ? reject(error) : resolve()));
			});
		},
	};
}

async function postWithSqliteLockRetry(
	request: APIRequestContext,
	path: string,
	data: unknown,
	expectedStatus: number,
): Promise<{ status: () => number; text: () => Promise<string>; json: () => Promise<unknown> }> {
	let lastMessage = "";
	for (let attempt = 0; attempt < 5; attempt += 1) {
		const res = await request.post(path, { data });
		if (res.status() === expectedStatus) return res;
		lastMessage = `${res.status()} ${await res.text()}`;
		if (res.status() === 500 && /database is locked/i.test(lastMessage)) {
			await new Promise((resolve) => setTimeout(resolve, 250));
			continue;
		}
		break;
	}
	expect(false, `${path} failed: ${lastMessage}`).toBe(true);
	throw new Error(`${path} failed: ${lastMessage}`);
}

export async function createWebhookEndpoint(
	request: APIRequestContext,
	input: {
		name: string;
		url: string;
		events: string[];
		allowPrivateNetwork?: boolean;
	},
): Promise<AlertWebhookEndpoint> {
	await ensureAdminSession(request);
	const res = await postWithSqliteLockRetry(
		request,
		"/api/webhooks",
		{
			name: input.name,
			url: input.url,
			events: input.events,
			headers: {},
			include_response: false,
			allow_private_network: input.allowPrivateNetwork ?? false,
			disabled: false,
			max_retries: 0,
			retry_backoff_initial_seconds: 0,
			retry_backoff_max_seconds: 0,
			attempt_timeout_seconds: 0,
			max_response_payload_kbs: 0,
			max_concurrent_deliveries: 0,
		},
		201,
	);
	const body = (await res.json()) as { endpoint: AlertWebhookEndpoint };
	return body.endpoint;
}

export async function createAlertRule(request: APIRequestContext, input: AlertRuleInput): Promise<AlertRuleRecord> {
	await ensureAdminSession(request);
	const res = await postWithSqliteLockRetry(request, "/api/alert-rules", input, 200);
	return (await res.json()) as AlertRuleRecord;
}

export async function testAlertRule(
	request: APIRequestContext,
	ruleId: string,
): Promise<{
	event_id?: string;
	channels: Array<{ webhook_id?: string; status?: string; status_code?: number; error?: string }>;
	summary?: { total: number; delivered: number; failed: number; skipped: number; ok: boolean };
	warning?: string;
}> {
	await ensureAdminSession(request);
	const res = await request.post(`/api/alert-rules/${encodeURIComponent(ruleId)}/test`);
	expect(res.status(), `POST /api/alert-rules/${ruleId}/test failed: ${await res.text()}`).toBe(200);
	return res.json();
}

export async function bestEffortDelete(request: APIRequestContext, path: string): Promise<void> {
	try {
		await ensureAdminSession(request);
		await request.delete(path);
	} catch {
		// best effort cleanup
	}
}

export function trackConsoleErrors(page: Page): { errors: string[]; stop: () => void } {
	const errors: string[] = [];
	const onPageError = (error: Error) => {
		errors.push(`pageerror: ${error.message}`);
	};
	const onConsole = (message: ConsoleMessage) => {
		if (message.type() === "error") {
			errors.push(`console: ${message.text()}`);
		}
	};
	page.on("pageerror", onPageError);
	page.on("console", onConsole);
	return {
		errors,
		stop: () => {
			page.off("pageerror", onPageError);
			page.off("console", onConsole);
		},
	};
}

export function trackAlertApiFailures(page: Page): { failures: string[]; stop: () => void } {
	const failures: string[] = [];
	const onResponse = (response: Response) => {
		const path = apiPath(response.url());
		if (path.startsWith("/api/alert-rules") || path.startsWith("/api/alert-events")) {
			if (response.status() >= 400) {
				failures.push(`${response.status()} ${response.request().method()} ${path}`);
			}
		}
	};
	page.on("response", onResponse);
	return {
		failures,
		stop: () => page.off("response", onResponse),
	};
}

export function filterUnrelatedConsoleErrors(errors: string[]): string[] {
	return errors.filter(
		(error) =>
			!/Latest release fetch error/i.test(error) &&
			!/Failed to load resource: the server responded with a status of 403/i.test(error),
	);
}
