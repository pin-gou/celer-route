import { expect, test } from "../../core/fixtures/base.fixture";
import { createTeam } from "../../core/fixtures/member.fixture";
import {
	apiPath,
	bestEffortDelete,
	createAlertRule,
	createWebhookEndpoint,
	filterUnrelatedConsoleErrors,
	pickEntityOption,
	prepareAdminPage,
	selectOptionByIndex,
	startWebhookReceiver,
	testAlertRule,
	trackAlertApiFailures,
	trackConsoleErrors,
	type AlertEventRecord,
	type AlertRuleRecord,
} from "./alerting.helpers";

// Local SQLite has a single writer; keep the alerting flow serial so fixture
// setup/cleanup writes from parallel workers cannot lock the config store.
test.describe.configure({ mode: "serial" });

const ALERT_EVENTS = ["alert.budget_threshold", "alert.spend_rate", "alert.error_rate", "budget.exceeded"];

function uniqueName(prefix: string): string {
	return `${prefix}-${Date.now()}-${Math.random().toString(36).slice(2, 7)}`;
}

function utcDateString(date: Date = new Date()): string {
	return date.toISOString().slice(0, 10);
}

test.describe("Alerting — smoke", () => {
	test("loads rules, rule detail, event center and event detail without 4xx or console errors", async ({
		page,
		baseURL,
		request,
	}) => {
		test.setTimeout(120_000);
		await prepareAdminPage(page, baseURL);
		const receiver = await startWebhookReceiver();
		const endpointName = uniqueName("e2e-alert-smoke-wh");
		const ruleName = uniqueName("e2e-alert-smoke-rule");
		let endpointId = "";
		let ruleId = "";

		try {
			const endpoint = await createWebhookEndpoint(request, {
				name: endpointName,
				url: receiver.url,
				events: ["alert.budget_threshold"],
				allowPrivateNetwork: true,
			});
			endpointId = endpoint.id;
			const rule = await createAlertRule(request, {
				name: ruleName,
				scope_type: "global",
				scope_id: "",
				metric: "budget_usage_percent",
				threshold: 80,
				comparison: "gte",
				cooldown_minutes: 30,
				status: "enabled",
				channels: [{ type: "webhook", webhook_id: endpoint.id }],
			});
			ruleId = rule.id;
			const testResult = await testAlertRule(request, rule.id);
			expect(testResult.event_id).toBeTruthy();
			const eventId = testResult.event_id ?? "";

			const consoleErrors = trackConsoleErrors(page);
			const apiFailures = trackAlertApiFailures(page);
			try {
				const rulesResponse = page.waitForResponse(
					(r) => apiPath(r.url()) === "/api/alert-rules" && r.request().method() === "GET",
					{ timeout: 30_000 },
				);
				await page.goto("/workspace/alerting");
				expect((await rulesResponse).status()).toBe(200);
				await expect(page.getByTestId("alerting-page")).toBeVisible();
				await expect(page.getByTestId("alerting-tabs")).toBeVisible();
				await expect(page.getByTestId("alerting-tab-rules")).toHaveAttribute("aria-current", "page");
				await expect(page.getByTestId("alerting-create")).toBeVisible();
				await expect(page.getByTestId("alerting-timezone-note")).toBeVisible();
				await expect(page.getByTestId(`alerting-row-${ruleId}`)).toBeVisible();

				const detailResponse = page.waitForResponse(
					(r) => apiPath(r.url()) === `/api/alert-rules/${ruleId}` && r.request().method() === "GET",
					{ timeout: 30_000 },
				);
				await page.getByTestId(`alerting-row-${ruleId}`).getByRole("link", { name: ruleName }).click();
				expect((await detailResponse).status()).toBe(200);
				await expect(page.getByTestId("alerting-detail")).toBeVisible();
				await expect(page.getByTestId("alerting-detail-toggle")).toBeVisible();
				await expect(page.getByTestId("alerting-detail-edit")).toBeVisible();
				await expect(page.getByTestId("alert-rule-detail-events")).toBeVisible();
				await expect(page.getByTestId(`alerting-event-${eventId}`)).toBeVisible();

				const eventsResponse = page.waitForResponse(
					(r) => apiPath(r.url()) === "/api/alert-events" && r.request().method() === "GET",
					{ timeout: 30_000 },
				);
				await page.goto("/workspace/alerting/events");
				expect((await eventsResponse).status()).toBe(200);
				await expect(page.getByTestId("alert-events-page")).toBeVisible();
				await expect(page.getByTestId("alert-events-filters")).toBeVisible();
				await expect(page.getByTestId("alert-events-table")).toBeVisible();
				await expect(page.getByTestId(`alert-events-row-${eventId}`)).toBeVisible();

				const eventDetailResponse = page.waitForResponse(
					(r) => apiPath(r.url()) === `/api/alert-events/${eventId}` && r.request().method() === "GET",
					{ timeout: 30_000 },
				);
				await page.getByTestId(`alert-events-row-${eventId}`).locator('a[href^="/workspace/alerting/events/"]').first().click();
				expect((await eventDetailResponse).status()).toBe(200);
				await expect(page.getByTestId("alert-event-detail")).toBeVisible();
				await expect(page.getByTestId("alert-event-detail-value")).toBeVisible();
				await expect(page.getByTestId("alert-event-detail-message")).toBeVisible();
				await expect(page.getByTestId("alert-event-detail-timeline")).toBeVisible();
				await expect(page.getByTestId("alert-event-detail-delivery")).toBeVisible();
				await expect(page.getByTestId("alert-event-detail-delivery-status")).toBeVisible();
			} finally {
				apiFailures.stop();
				consoleErrors.stop();
			}

			expect(apiFailures.failures, "alert API calls must not return 4xx/5xx").toEqual([]);
			expect(filterUnrelatedConsoleErrors(consoleErrors.errors), "no browser console errors or page errors").toEqual([]);
		} finally {
			if (ruleId) await bestEffortDelete(request, `/api/alert-rules/${encodeURIComponent(ruleId)}`);
			if (endpointId) await bestEffortDelete(request, `/api/webhooks/${encodeURIComponent(endpointId)}`);
			await receiver.close();
		}
	});
});

test.describe("Alerting — webhook alert subscription", () => {
	test("creates a webhook endpoint subscribed to alert events from the UI and echoes the subscription", async ({
		page,
		baseURL,
	}) => {
		test.setTimeout(120_000);
		await prepareAdminPage(page, baseURL);
		const name = uniqueName("e2e-alert-webhook");
		const url = `https://example.com/hooks/${name}`;
		let endpointId = "";

		try {
			await page.goto("/workspace/webhooks");
			const createButton = page.getByTestId("create-webhook-btn");
			await expect(createButton).toBeVisible();
			await createButton.click();
			await expect(page.getByTestId("webhook-sheet-content")).toBeVisible();

			await page.getByTestId("webhook-name-input").fill(name);
			await page.getByTestId("webhook-url-input").fill(url);
			await page.getByTestId("webhook-event-alert.budget_threshold-checkbox").click();
			await page.getByTestId("webhook-event-budget.exceeded-checkbox").click();

			const createResponsePromise = page.waitForResponse(
				(r) => apiPath(r.url()) === "/api/webhooks" && r.request().method() === "POST",
			);
			await page.getByTestId("webhook-save-btn").click();
			const createResponse = await createResponsePromise;
			expect(createResponse.status()).toBe(201);
			const createBody = (await createResponse.json()) as {
				endpoint: { id: string; name: string; events: string[] };
				secret: string;
			};
			endpointId = createBody.endpoint.id;
			expect(createBody.endpoint.name).toBe(name);
			expect(createBody.endpoint.events).toEqual(
				expect.arrayContaining(["alert.budget_threshold", "budget.exceeded"]),
			);
			expect(createBody.secret).toBeTruthy();

			await expect(page.getByTestId("webhook-secret-dialog")).toBeVisible();
			await page.getByTestId("webhook-secret-done-btn").click();
			await expect(page.getByTestId("webhook-secret-dialog")).toHaveCount(0);

			await expect(page.getByTestId(`webhook-row-${name}`)).toBeVisible();
			await expect(page.getByTestId(`webhook-event-badge-${name}-alert.budget_threshold`)).toBeVisible();
			await expect(page.getByTestId(`webhook-event-badge-${name}-budget.exceeded`)).toBeVisible();
			await expect(page.getByTestId(`webhook-alert-subscription-${name}`)).toBeVisible();

			const res = await page.request.get(`/api/webhooks?search=${encodeURIComponent(name)}`);
			expect(res.status()).toBe(200);
			const body = (await res.json()) as { endpoints: Array<{ id: string; name: string; events: string[] }> };
			const echoed = body.endpoints.find((endpoint) => endpoint.id === endpointId);
			expect(echoed, "created endpoint must be listed by search").toBeTruthy();
			expect(echoed?.events).toEqual(expect.arrayContaining(["alert.budget_threshold", "budget.exceeded"]));
		} finally {
			if (endpointId) await bestEffortDelete(page.request, `/api/webhooks/${encodeURIComponent(endpointId)}`);
		}
	});
});

test.describe("Alerting — rule CRUD", () => {
	test("validates inline, creates via entity selectors, renders detail, edits, toggles and deletes", async ({
		page,
		baseURL,
		request,
	}) => {
		test.setTimeout(150_000);
		await prepareAdminPage(page, baseURL);
		const receiver = await startWebhookReceiver();
		const team = await createTeam(request, uniqueName("E2E Alert Team"));
		const endpointName = uniqueName("e2e-alert-crud-wh");
		const ruleName = uniqueName("e2e-alert-crud-rule");
		let endpointId = "";
		let ruleId = "";
		let nativeDialogSeen = false;
		page.on("dialog", async (dialog) => {
			nativeDialogSeen = true;
			await dialog.dismiss();
		});

		try {
			const endpoint = await createWebhookEndpoint(request, {
				name: endpointName,
				url: receiver.url,
				events: ALERT_EVENTS,
				allowPrivateNetwork: true,
			});
			endpointId = endpoint.id;

			const consoleErrors = trackConsoleErrors(page);
			const apiFailures = trackAlertApiFailures(page);
			try {
				await page.goto("/workspace/alerting");
				await expect(page.getByTestId("alerting-page")).toBeVisible();
				await page.getByTestId("alerting-create").click();
				await expect(page.getByTestId("alerting-sheet")).toBeVisible();

				// Inline validation replaces native alerts when fields are empty/invalid.
				await page.getByTestId("alerting-submit").click();
				await expect(page.getByTestId("alerting-name-error")).toBeVisible();
				await expect(page.getByTestId("alerting-threshold-error")).toBeVisible();
				await expect(page.getByTestId("alerting-channel-0-error")).toBeVisible();
				expect(nativeDialogSeen).toBe(false);

				await page.getByTestId("alerting-name").fill(ruleName);
				await selectOptionByIndex(page, "alerting-scope-type", 1);
				await expect(page.getByTestId("alerting-scope-id")).toBeVisible();
				await pickEntityOption(page, "alerting-scope-id", team.name);
				await selectOptionByIndex(page, "alerting-metric", 1);
				await selectOptionByIndex(page, "alerting-comparison", 1);
				await selectOptionByIndex(page, "alerting-status", 1);
				await page.getByTestId("alerting-threshold").fill("500");
				await page.getByTestId("alerting-cooldown").fill("30");
				await pickEntityOption(page, "alerting-channel-0", endpointName);

				const createResponsePromise = page.waitForResponse(
					(r) => apiPath(r.url()) === "/api/alert-rules" && r.request().method() === "POST",
				);
				await page.getByTestId("alerting-submit").click();
				const createResponse = await createResponsePromise;
				expect(createResponse.status()).toBe(200);
				const created = (await createResponse.json()) as AlertRuleRecord;
				ruleId = created.id;
				expect(created).toMatchObject({
					name: ruleName,
					scope_type: "team",
					scope_id: team.id,
					metric: "budget_usage_amount",
					threshold: 500,
					comparison: "lte",
					cooldown_minutes: 30,
					status: "disabled",
				});
				expect(created.channels).toEqual([{ type: "webhook", webhook_id: endpoint.id }]);
				await expect(page.getByTestId("alerting-sheet")).toHaveCount(0);
				await expect(page.getByTestId(`alerting-row-${ruleId}`)).toBeVisible();

				const detailResponsePromise = page.waitForResponse(
					(r) => apiPath(r.url()) === `/api/alert-rules/${ruleId}` && r.request().method() === "GET",
				);
				await page.getByTestId(`alerting-row-${ruleId}`).getByRole("link", { name: ruleName }).click();
				expect((await detailResponsePromise).status()).toBe(200);
				await expect(page.getByTestId("alerting-detail")).toBeVisible();
				await expect(page.getByTestId("alerting-detail-scope")).toContainText(team.name);
				await expect(page.getByTestId("alerting-detail")).toContainText(endpointName);
				await expect(page.getByTestId("alert-rule-detail-events")).toBeVisible();
				await expect(page.getByTestId("alerting-detail-no-budget-link")).toBeVisible();

				// Edit threshold on the detail page.
				await page.getByTestId("alerting-detail-edit").click();
				await expect(page.getByTestId("alerting-sheet")).toBeVisible();
				await page.getByTestId("alerting-threshold").fill("750");
				const updateResponsePromise = page.waitForResponse(
					(r) => apiPath(r.url()) === `/api/alert-rules/${ruleId}` && r.request().method() === "PUT",
				);
				await page.getByTestId("alerting-submit").click();
				const updateResponse = await updateResponsePromise;
				expect(updateResponse.status()).toBe(200);
				const updated = (await updateResponse.json()) as AlertRuleRecord;
				expect(updated.threshold).toBe(750);
				await expect(page.getByTestId("alerting-sheet")).toHaveCount(0);
				await expect(page.getByTestId("alerting-detail")).toContainText("$750");

				// Toggle status from the detail header.
				const toggleResponsePromise = page.waitForResponse(
					(r) => apiPath(r.url()) === `/api/alert-rules/${ruleId}` && r.request().method() === "PUT",
				);
				await page.getByTestId("alerting-detail-toggle").click();
				const toggleResponse = await toggleResponsePromise;
				expect(toggleResponse.status()).toBe(200);
				const toggled = (await toggleResponse.json()) as AlertRuleRecord;
				expect(toggled.status).toBe("enabled");

				// Delete navigates back to the list and removes the row. Stop
				// request tracking first: the invalidated detail query can refetch
				// the just-deleted id once (expected 404 during teardown).
				apiFailures.stop();
				consoleErrors.stop();

				await page.getByTestId("alerting-detail-delete").click();
				await expect(page.getByTestId("alerting-detail-delete-confirm")).toBeVisible();
				const deleteResponsePromise = page.waitForResponse(
					(r) => apiPath(r.url()) === `/api/alert-rules/${ruleId}` && r.request().method() === "DELETE",
				);
				await page.getByTestId("alerting-detail-delete-confirm").click();
				expect((await deleteResponsePromise).status()).toBe(200);
				await expect(page).toHaveURL(/\/workspace\/alerting(?:\?.*)?$/);
				await expect(page.getByTestId(`alerting-row-${ruleId}`)).toHaveCount(0);
				ruleId = "";
			} finally {
				apiFailures.stop();
				consoleErrors.stop();
			}

			expect(apiFailures.failures, "alert API calls must not return 4xx/5xx").toEqual([]);
			expect(filterUnrelatedConsoleErrors(consoleErrors.errors), "no browser console errors").toEqual([]);
		} finally {
			if (ruleId) await bestEffortDelete(request, `/api/alert-rules/${encodeURIComponent(ruleId)}`);
			if (endpointId) await bestEffortDelete(request, `/api/webhooks/${encodeURIComponent(endpointId)}`);
			await bestEffortDelete(request, `/api/governance/teams/${encodeURIComponent(team.id)}`);
			await receiver.close();
		}
	});
});

test.describe("Alerting — test send", () => {
	test("shows real per-channel results for delivered, unsubscribed and missing endpoints", async ({
		page,
		baseURL,
		request,
	}) => {
		test.setTimeout(150_000);
		await prepareAdminPage(page, baseURL);
		const receiver = await startWebhookReceiver();
		const suffix = Date.now();
		let subscribedId = "";
		let unsubscribedId = "";
		let partialRuleId = "";
		let missingRuleId = "";

		try {
			const subscribed = await createWebhookEndpoint(request, {
				name: `e2e-alert-ts-ok-${suffix}`,
				url: receiver.url,
				events: ["alert.budget_threshold"],
				allowPrivateNetwork: true,
			});
			subscribedId = subscribed.id;
			const unsubscribed = await createWebhookEndpoint(request, {
				name: `e2e-alert-ts-unsub-${suffix}`,
				url: receiver.url,
				events: ["async_job.completed"],
				allowPrivateNetwork: true,
			});
			unsubscribedId = unsubscribed.id;

			const partialRule = await createAlertRule(request, {
				name: `e2e-alert-ts-partial-${suffix}`,
				scope_type: "global",
				scope_id: "",
				metric: "budget_usage_percent",
				threshold: 80,
				comparison: "gte",
				cooldown_minutes: 30,
				status: "enabled",
				channels: [
					{ type: "webhook", webhook_id: subscribed.id },
					{ type: "webhook", webhook_id: unsubscribed.id },
				],
			});
			partialRuleId = partialRule.id;

			await page.goto(`/workspace/alerting/${partialRule.id}`);
			await expect(page.getByTestId("alerting-detail")).toBeVisible();
			const partialRequestPromise = page.waitForResponse(
				(r) => apiPath(r.url()) === `/api/alert-rules/${partialRule.id}/test` && r.request().method() === "POST",
			);
			await page.getByTestId("alerting-detail-test").click();
			const partialRequest = await partialRequestPromise;
			expect(partialRequest.status()).toBe(200);
			const partialBody = (await partialRequest.json()) as {
				event_id?: string;
				channels: Array<{ webhook_id?: string; status?: string; status_code?: number }>;
				summary?: { total: number; delivered: number; failed: number; skipped: number; ok: boolean };
				warning?: string;
			};
			const partialByWebhook = new Map(partialBody.channels.map((channel) => [channel.webhook_id, channel]));
			expect(partialByWebhook.get(subscribed.id)?.status).toBe("delivered");
			expect(partialByWebhook.get(subscribed.id)?.status_code).toBe(204);
			expect(partialByWebhook.get(unsubscribed.id)?.status).toBe("not_subscribed");
			expect(partialBody.summary).toMatchObject({ total: 2, delivered: 1, skipped: 1, ok: false });
			expect(partialBody.warning).toBeTruthy();
			expect(partialBody.event_id).toBeTruthy();
			expect(receiver.requests.length).toBeGreaterThanOrEqual(1);

			await expect(page.getByTestId("alerting-detail-test-results")).toBeVisible();
			const resultRows = page.locator('[data-testid^="alerting-detail-test-result-"]');
			await expect(resultRows.nth(0)).toBeVisible();
			await expect(resultRows.nth(1)).toBeVisible();
			const resultsText = (await page.getByTestId("alerting-detail-test-results").innerText()).toLowerCase();
			expect(resultsText).toContain("delivered");
			expect(resultsText).toContain("not subscribed");
			await expect(page.getByTestId("alerting-detail-test-warning")).toBeVisible();
			expect(resultsText).not.toContain("all 2 channel(s) delivered");

			// Missing endpoint: real skipped feedback, no persisted event row.
			const missingRule = await createAlertRule(request, {
				name: `e2e-alert-ts-missing-${suffix}`,
				scope_type: "global",
				scope_id: "",
				metric: "budget_usage_percent",
				threshold: 80,
				comparison: "gte",
				cooldown_minutes: 30,
				status: "enabled",
				channels: [{ type: "webhook", webhook_id: "00000000-0000-4000-8000-000000000000" }],
			});
			missingRuleId = missingRule.id;

			await page.goto(`/workspace/alerting/${missingRule.id}`);
			await expect(page.getByTestId("alerting-detail")).toBeVisible();
			const missingRequestPromise = page.waitForResponse(
				(r) => apiPath(r.url()) === `/api/alert-rules/${missingRule.id}/test` && r.request().method() === "POST",
			);
			await page.getByTestId("alerting-detail-test").click();
			const missingRequest = await missingRequestPromise;
			expect(missingRequest.status()).toBe(200);
			const missingBody = (await missingRequest.json()) as {
				event_id?: string;
				channels: Array<{ status?: string }>;
				summary?: { total: number; delivered: number; skipped: number; ok: boolean };
				warning?: string;
			};
			expect(missingBody.channels[0]?.status).toBe("endpoint_not_found");
			expect(missingBody.summary).toMatchObject({ total: 1, delivered: 0, skipped: 1, ok: false });
			expect(missingBody.warning).toBeTruthy();
			expect(missingBody.event_id).toBeTruthy();
			const missingEventRes = await page.request.get(`/api/alert-events/${encodeURIComponent(missingBody.event_id ?? "")}`);
			expect(missingEventRes.status()).toBe(404);

			await expect(page.getByTestId("alerting-detail-test-results")).toBeVisible();
			const missingText = (await page.getByTestId("alerting-detail-test-results").innerText()).toLowerCase();
			expect(missingText).toContain("endpoint not found");
			await expect(page.getByTestId("alerting-detail-test-warning")).toBeVisible();
			expect(missingText).not.toContain("all 1 channel(s) delivered");
		} finally {
			if (partialRuleId) await bestEffortDelete(request, `/api/alert-rules/${encodeURIComponent(partialRuleId)}`);
			if (missingRuleId) await bestEffortDelete(request, `/api/alert-rules/${encodeURIComponent(missingRuleId)}`);
			if (subscribedId) await bestEffortDelete(request, `/api/webhooks/${encodeURIComponent(subscribedId)}`);
			if (unsubscribedId) await bestEffortDelete(request, `/api/webhooks/${encodeURIComponent(unsubscribedId)}`);
			await receiver.close();
		}
	});
});

test.describe("Alerting — event center", () => {
	test("filters by rule/delivery/state/time, shows detail and keeps orphan events accessible after rule deletion", async ({
		page,
		baseURL,
		request,
	}) => {
		test.setTimeout(150_000);
		await prepareAdminPage(page, baseURL);
		const receiver = await startWebhookReceiver();
		const suffix = Date.now();
		const ruleName = `e2e-alert-events-rule-${suffix}`;
		let endpointId = "";
		let ruleId = "";

		try {
			const endpoint = await createWebhookEndpoint(request, {
				name: `e2e-alert-events-wh-${suffix}`,
				url: receiver.url,
				events: ["alert.budget_threshold"],
				allowPrivateNetwork: true,
			});
			endpointId = endpoint.id;
			const rule = await createAlertRule(request, {
				name: ruleName,
				scope_type: "global",
				scope_id: "",
				metric: "budget_usage_percent",
				threshold: 80,
				comparison: "gte",
				cooldown_minutes: 30,
				status: "enabled",
				channels: [{ type: "webhook", webhook_id: endpoint.id }],
			});
			ruleId = rule.id;
			const fired = await testAlertRule(request, rule.id);
			const eventId = fired.event_id ?? "";
			expect(eventId).toBeTruthy();

			const eventRes = await page.request.get(`/api/alert-events/${encodeURIComponent(eventId)}`);
			expect(eventRes.status()).toBe(200);
			const seeded = (await eventRes.json()) as AlertEventRecord;
			expect(seeded.rule_id).toBe(rule.id);
			expect(seeded.rule_name).toBe(ruleName);
			expect(seeded.delivery_status).toBe("delivered");
			expect(seeded.resolved_at ?? null).toBeNull();

			const initialResponsePromise = page.waitForResponse(
				(r) => apiPath(r.url()) === "/api/alert-events" && r.request().method() === "GET",
				{ timeout: 30_000 },
			);
			await page.goto("/workspace/alerting/events");
			expect((await initialResponsePromise).status()).toBe(200);
			await expect(page.getByTestId("alert-events-page")).toBeVisible();
			await expect(page.getByTestId(`alert-events-row-${eventId}`)).toBeVisible();

			const ruleFilterPromise = page.waitForResponse((r) => {
				if (apiPath(r.url()) !== "/api/alert-events" || r.request().method() !== "GET") return false;
				return new URL(r.url()).searchParams.get("rule_id") === rule.id;
			});
			await pickEntityOption(page, "alert-events-filter-rule", ruleName);
			const ruleFiltered = await ruleFilterPromise;
			expect(ruleFiltered.status()).toBe(200);
			const ruleFilteredBody = (await ruleFiltered.json()) as { events: AlertEventRecord[] };
			expect(ruleFilteredBody.events.some((event) => event.id === eventId)).toBe(true);
			expect(ruleFilteredBody.events.every((event) => event.rule_id === rule.id)).toBe(true);
			await expect(page.getByTestId(`alert-events-row-${eventId}`)).toBeVisible();

			const deliveryFilterPromise = page.waitForResponse((r) => {
				if (apiPath(r.url()) !== "/api/alert-events" || r.request().method() !== "GET") return false;
				return new URL(r.url()).searchParams.get("status") === "delivered";
			});
			await selectOptionByIndex(page, "alert-events-filter-status", 2);
			const deliveryFiltered = await deliveryFilterPromise;
			expect(deliveryFiltered.status()).toBe(200);
			const deliveryBody = (await deliveryFiltered.json()) as { events: AlertEventRecord[] };
			expect(deliveryBody.events.every((event) => event.delivery_status === "delivered")).toBe(true);
			await expect(page.getByTestId(`alert-events-row-${eventId}`)).toBeVisible();

			const stateFilterPromise = page.waitForResponse((r) => {
				if (apiPath(r.url()) !== "/api/alert-events" || r.request().method() !== "GET") return false;
				return new URL(r.url()).searchParams.get("state") === "firing";
			});
			await selectOptionByIndex(page, "alert-events-filter-state", 1);
			const stateFiltered = await stateFilterPromise;
			expect(stateFiltered.status()).toBe(200);
			const stateBody = (await stateFiltered.json()) as { events: AlertEventRecord[] };
			expect(stateBody.events.every((event) => event.resolved_at == null)).toBe(true);
			await expect(page.getByTestId(`alert-events-row-${eventId}`)).toBeVisible();

			const today = utcDateString();
			const startFilterPromise = page.waitForResponse((r) => {
				if (apiPath(r.url()) !== "/api/alert-events" || r.request().method() !== "GET") return false;
				return new URL(r.url()).searchParams.get("start_time") === `${today}T00:00:00Z`;
			});
			await page.getByTestId("alert-events-filter-start-date").fill(today);
			expect((await startFilterPromise).status()).toBe(200);

			const endFilterPromise = page.waitForResponse((r) => {
				if (apiPath(r.url()) !== "/api/alert-events" || r.request().method() !== "GET") return false;
				return new URL(r.url()).searchParams.get("end_time") === `${today}T23:59:59Z`;
			});
			await page.getByTestId("alert-events-filter-end-date").fill(today);
			expect((await endFilterPromise).status()).toBe(200);
			await expect(page.getByTestId(`alert-events-row-${eventId}`)).toBeVisible();
			await expect(page.getByTestId("alert-events-error")).toHaveCount(0);

			const detailResponsePromise = page.waitForResponse(
				(r) => apiPath(r.url()) === `/api/alert-events/${eventId}` && r.request().method() === "GET",
			);
			await page.getByTestId(`alert-events-row-${eventId}`).locator('a[href^="/workspace/alerting/events/"]').first().click();
			expect((await detailResponsePromise).status()).toBe(200);
			await expect(page.getByTestId("alert-event-detail")).toBeVisible();
			await expect(page.getByTestId("alert-event-detail-value")).toBeVisible();
			await expect(page.getByTestId("alert-event-detail-message")).toBeVisible();
			await expect(page.getByTestId("alert-event-detail-timeline")).toBeVisible();
			await expect(page.getByTestId("alert-event-detail-triggered")).not.toBeEmpty();
			await expect(page.getByTestId("alert-event-detail-resolved")).not.toBeEmpty();
			await expect(page.getByTestId("alert-event-detail-delivery-status")).toBeVisible();
			await expect(page.getByTestId(`alert-event-detail-delivery-results-${eventId}`)).toBeVisible();
			await expect(page.getByTestId("alert-event-detail-orphan")).toHaveCount(0);

			// Delete the rule: the event stays readable and is flagged as orphan.
			const deleteRuleRes = await page.request.delete(`/api/alert-rules/${encodeURIComponent(rule.id)}`);
			expect(deleteRuleRes.status()).toBe(200);
			ruleId = "";

			const refreshedDetail = page.waitForResponse(
				(r) => apiPath(r.url()) === `/api/alert-events/${eventId}` && r.request().method() === "GET",
			);
			await page.reload();
			expect((await refreshedDetail).status()).toBe(200);
			await expect(page.getByTestId("alert-event-detail")).toBeVisible();
			await expect(page.getByTestId("alert-event-detail-orphan")).toBeVisible();
			await expect(page.getByTestId("alert-event-detail-orphan-id")).toContainText(rule.id);
			await expect(page.getByTestId("alert-event-detail-rule-link")).toHaveCount(0);

			await page.goto("/workspace/alerting/events?state=firing");
			await expect(page.getByTestId("alert-events-page")).toBeVisible();
			await expect(page.getByTestId(`alert-events-row-${eventId}`)).toBeVisible();
			await expect(page.getByTestId(`alert-events-orphan-${eventId}`)).toBeVisible();
		} finally {
			if (ruleId) await bestEffortDelete(request, `/api/alert-rules/${encodeURIComponent(ruleId)}`);
			if (endpointId) await bestEffortDelete(request, `/api/webhooks/${encodeURIComponent(endpointId)}`);
			await receiver.close();
		}
	});
});

test.describe("Alerting — budget forecast sampling", () => {
	test("shows sample-now control, real job status and localized projection reason", async ({
		page,
		baseURL,
		request,
	}) => {
		test.setTimeout(150_000);
		await prepareAdminPage(page, baseURL);
		const team = await createTeam(request, uniqueName("E2E Forecast Team"), {
			budgets: [{ maxLimit: 250, resetDuration: "1M" }],
		});
		let budgetId = "";

		try {
			const budgetsRes = await request.get("/api/governance/budgets");
			expect(budgetsRes.status()).toBe(200);
			const budgetsBody = (await budgetsRes.json()) as {
				budgets: Array<{ id: string; owner_type?: string; owner_id?: string; team_id?: string }>;
			};
			const budget = budgetsBody.budgets.find(
				(row) => row.owner_type === "team" && (row.owner_id === team.id || row.team_id === team.id),
			);
			expect(budget, "new team budget must be listed").toBeTruthy();
			budgetId = budget?.id ?? "";

			const projectionRes = await request.get(`/api/governance/budgets/${encodeURIComponent(budgetId)}/projection`);
			expect(projectionRes.status()).toBe(200);
			const projection = (await projectionRes.json()) as { reason_code?: string; reason?: string };
			expect(projection.reason_code).toBe("no_snapshots");

			const budgetsResponsePromise = page.waitForResponse(
				(r) => apiPath(r.url()) === "/api/governance/budgets" && r.request().method() === "GET",
				{ timeout: 30_000 },
			);
			const projectionResponsePromise = page.waitForResponse(
				(r) =>
					apiPath(r.url()) === `/api/governance/budgets/${encodeURIComponent(budgetId)}/projection` &&
					r.request().method() === "GET",
				{ timeout: 30_000 },
			);
			await page.goto(`/workspace/reports/budget-forecast?budget_id=${encodeURIComponent(budgetId)}`);
			const budgetsResponse = await budgetsResponsePromise;
			expect(budgetsResponse.status()).toBe(200);
			const renderedBudgets = (await budgetsResponse.json()) as { budgets: Array<{ id: string }> };
			expect(renderedBudgets.budgets.some((row) => row.id === budgetId)).toBe(true);
			expect((await projectionResponsePromise).status()).toBe(200);
			await expect(page.getByTestId("budget-forecast")).toBeVisible();
			await expect(page.getByTestId(`budget-forecast-row-${budgetId}`)).toBeVisible();
			await expect(page.getByTestId(`budget-forecast-risk-${budgetId}`)).toBeVisible();
			await expect(page.getByTestId(`budget-forecast-no-projection-${budgetId}`)).toBeVisible();
			await expect(page.getByTestId(`budget-forecast-no-projection-${budgetId}`)).not.toHaveText("");
			await expect(page.getByTestId("budget-forecast-sample-now")).toBeVisible();

			const sampleResponsePromise = page.waitForResponse(
				(r) => apiPath(r.url()) === "/api/alert-rules/snapshot-budgets" && r.request().method() === "POST",
			);
			await page.getByTestId("budget-forecast-sample-now").click();
			const sampleResponse = await sampleResponsePromise;
			expect(sampleResponse.status()).toBe(200);
			const sampleBody = (await sampleResponse.json()) as { status: string; job_id: string; kind?: string };
			expect(sampleBody.status).toBe("queued");
			expect(sampleBody.job_id).toBeTruthy();
			await expect(page.getByTestId("budget-forecast-sample-status")).toBeVisible();
			await expect(page.getByTestId("budget-forecast-sample-status")).toContainText(sampleBody.job_id);
		} finally {
			if (budgetId) await bestEffortDelete(request, `/api/governance/budgets/${encodeURIComponent(budgetId)}`);
			await bestEffortDelete(request, `/api/governance/teams/${encodeURIComponent(team.id)}`);
		}
	});
});
