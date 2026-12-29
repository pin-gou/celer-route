import * as http from "node:http";
import { expect, test } from "../../core/fixtures/base.fixture";
import {
	apiPath,
	cleanupMemberFixtures,
	createTeam,
	ensureAdminSession,
	snoozeOnboardingWidget,
} from "../../core/fixtures/member.fixture";
import {
	datetimeLocalValue,
	ensureActiveStandardPrice,
	listStandardPrices,
	prepareAdminPage,
	selectOptionByIndex,
	trackConsoleErrors,
} from "./reports.helpers";

const AUG_START = "2026-08-01T00:00:00Z";
const AUG_END = "2026-08-31T23:59:59Z";

test.describe("Reports — smoke", () => {
	test("loads reports landing and every report subpage without API 4xx or console errors", async ({
		page,
		baseURL,
	}) => {
		test.setTimeout(120_000);
		await prepareAdminPage(page, baseURL);
		const consoleErrors = trackConsoleErrors(page);
		const apiFailures: string[] = [];
		const onResponse = (response: import("@playwright/test").Response) => {
			const url = response.url();
			if (url.includes("/api/reports/") && response.status() >= 400) {
				apiFailures.push(`${response.status()} ${response.request().method()} ${apiPath(url)}`);
			}
		};
		page.on("response", onResponse);

		try {
			await page.goto("/workspace/reports");
			await expect(page.getByTestId("reports-landing")).toBeVisible();
			for (const testId of [
				"reports-go-standard-prices",
				"reports-go-gateway-delta",
				"reports-go-cost",
				"reports-go-cache-savings",
				"reports-go-budget-forecast",
				"reports-go-idle-keys",
				"reports-go-reconciliation",
			]) {
				await expect(page.getByTestId(testId)).toBeVisible();
			}

			const pages: Array<{
				path: string;
				root: string;
				api: string;
				ready?: string;
			}> = [
				{
					path: "/workspace/reports/standard-prices",
					root: "standard-prices-page",
					api: "/api/reports/standard-prices",
				},
				{
					path: "/workspace/reports/gateway-delta",
					root: "gateway-delta-page",
					api: "/api/reports/gateway-delta",
					ready: "gateway-delta-total",
				},
				{
					path: "/workspace/reports/cost",
					root: "cost-report",
					api: "/api/reports/cost/summary",
					ready: "cost-report-total",
				},
				{
					path: "/workspace/reports/cache-savings",
					root: "cache-savings",
					api: "/api/reports/cache/savings",
				},
				{
					path: "/workspace/reports/budget-forecast",
					root: "budget-forecast",
					api: "/api/governance/budgets",
				},
				{
					path: "/workspace/reports/idle-keys",
					root: "idle-keys",
					api: "/api/reports/idle-keys",
				},
				{
					path: "/workspace/reports/reconciliation",
					root: "reconciliation-page",
					api: "/api/reports/reconciliations",
				},
			];

			for (const entry of pages) {
				const responsePromise = page.waitForResponse(
					(r) => apiPath(r.url()) === entry.api && r.request().method() === "GET",
				);
				await page.goto(entry.path);
				const response = await responsePromise;
				expect(response.status(), `${entry.path} ${entry.api} must return 200`).toBe(200);
				await expect(page.getByTestId(entry.root)).toBeVisible();
				if (entry.ready) {
					await expect(page.getByTestId(entry.ready)).toBeVisible();
				}
				for (const errorId of [
					"gateway-delta-error",
					"cost-report-error",
					"cache-savings-error",
					"idle-keys-error",
					"reconciliation-list-error",
				]) {
					await expect(page.getByTestId(errorId)).toHaveCount(0);
				}
				if (entry.path.endsWith("/reconciliation")) {
					await expect(page.getByTestId("reconciliation-capabilities-card")).toBeVisible();
				}
			}
		} finally {
			page.off("response", onResponse);
			consoleErrors.stop();
		}

		expect(apiFailures, "no report API call returned 4xx/5xx").toEqual([]);
		// The dashboard shell polls GitHub for the latest release; rate-limited
		// (403) responses from that external endpoint are unrelated to reports.
		const unexpectedConsoleErrors = consoleErrors.errors.filter(
			(error) =>
				!/Latest release fetch error/i.test(error) &&
				!/Failed to load resource: the server responded with a status of 403/i.test(error),
		);
		expect(unexpectedConsoleErrors, "no browser console errors or page errors").toEqual([]);
	});
});

test.describe("Reports — standard price book", () => {
	// Run the price-book CRUD flow before Sync seeds thousands of datasheet rows
	// so the newly-created rows stay on the first page of the unfiltered list.
	test.describe.configure({ mode: "serial" });

	test("creates a version with cache-read/effective_from, edits as a new version, and enforces delete rules", async ({
		page,
		baseURL,
	}) => {
		test.setTimeout(120_000);
		await prepareAdminPage(page, baseURL);
		await page.goto("/workspace/reports/standard-prices");
		await expect(page.getByTestId("standard-prices-page")).toBeVisible();

		const suffix = Date.now();
		const provider = `e2e-sp-${suffix}`;
		const model = `model-${suffix}`;

		await page.getByTestId("standard-prices-create").click();
		await expect(page.getByTestId("standard-prices-sheet")).toBeVisible();
		await page.getByTestId("standard-prices-provider").fill(provider);
		await page.getByTestId("standard-prices-model").fill(model);
		await page.getByTestId("standard-prices-input").fill("1.5");
		await page.getByTestId("standard-prices-output").fill("3.5");
		await page.getByTestId("standard-prices-cache-read").fill("0.25");
		await page.getByTestId("standard-prices-cost-per-req").fill("0.01");

		const [createResponse] = await Promise.all([
			page.waitForResponse(
				(r) => apiPath(r.url()) === "/api/reports/standard-prices" && r.request().method() === "PUT",
			),
			page.getByTestId("standard-prices-submit").click(),
		]);
		expect(createResponse.status()).toBe(200);
		const created = (await createResponse.json()) as {
			id: string;
			provider: string;
			model: string;
			cache_read_cost_per_million?: number | null;
			effective_from: string;
		};
		expect(created.provider).toBe(provider);
		expect(created.model).toBe(model);
		expect(created.cache_read_cost_per_million).toBeCloseTo(0.25, 6);
		await expect(page.getByTestId("standard-prices-sheet")).toHaveCount(0);

		const createdRow = page.getByTestId(`standard-prices-row-${created.id}`);
		await expect(createdRow).toBeVisible({ timeout: 10_000 });
		await expect(page.getByTestId(`standard-prices-version-badge-${created.id}`)).toBeVisible();
		await expect(page.getByTestId(`standard-prices-delete-${created.id}`)).toBeDisabled();

		// Editing must create a new immutable version (never resend the old id).
		await page.getByTestId(`standard-prices-edit-${created.id}`).click();
		await expect(page.getByTestId("standard-prices-sheet")).toBeVisible();
		await page.getByTestId("standard-prices-input").fill("2.25");
		const futureEffective = datetimeLocalValue(new Date(Date.now() + 3 * 24 * 3600 * 1000));
		await page.getByTestId("standard-prices-effective-from").fill(futureEffective);

		const [versionResponse] = await Promise.all([
			page.waitForResponse(
				(r) => apiPath(r.url()) === "/api/reports/standard-prices" && r.request().method() === "PUT",
			),
			page.getByTestId("standard-prices-submit").click(),
		]);
		expect(versionResponse.status()).toBe(200);
		const versionPayload = versionResponse.request().postDataJSON() as { id?: string };
		expect(versionPayload.id).toBeUndefined();
		const newVersion = (await versionResponse.json()) as { id: string; effective_from: string };
		expect(newVersion.id).not.toBe(created.id);
		expect(new Date(newVersion.effective_from).getTime()).toBeGreaterThan(Date.now());
		await expect(page.getByTestId("standard-prices-sheet")).toHaveCount(0);

		const versionRow = page.getByTestId(`standard-prices-row-${newVersion.id}`);
		await expect(versionRow).toBeVisible({ timeout: 10_000 });
		await expect(page.getByTestId(`standard-prices-delete-${newVersion.id}`)).toBeEnabled();

		// Active/historical rows are immutable server-side; the future row can be deleted.
		const activeDelete = await page.request.delete(`/api/reports/standard-prices/${created.id}`);
		expect(activeDelete.status()).toBe(409);

		await page.getByTestId(`standard-prices-delete-${newVersion.id}`).click();
		const [deleteResponse] = await Promise.all([
			page.waitForResponse(
				(r) =>
					apiPath(r.url()) === `/api/reports/standard-prices/${newVersion.id}` && r.request().method() === "DELETE",
			),
			page.getByTestId("standard-prices-delete-confirm").click(),
		]);
		expect(deleteResponse.status()).toBe(200);
		await expect(versionRow).toHaveCount(0);
		await expect(createdRow).toBeVisible();
	});

	test("sync previews multiplier/duplicates and confirms idempotently", async ({ page, baseURL }) => {
		test.setTimeout(180_000);
		await prepareAdminPage(page, baseURL);

		// Guarantee at least one datasheet pair already has an active standard
		// version so the Sync preview reports it as skipped.
		await ensureActiveStandardPrice(
			page.request,
			{
				provider: "deepseek",
				model: "deepseek-v4-flash",
				input_cost_per_million: 12,
				output_cost_per_million: 34,
				effective_from: "2026-07-01T00:00:00.000Z",
			},
			"2026-09-01T00:00:00.000Z",
		);

		await page.goto("/workspace/reports/standard-prices");
		await expect(page.getByTestId("standard-prices-page")).toBeVisible();
		await page.getByTestId("standard-prices-sync").click();
		await expect(page.getByTestId("standard-prices-sync-dialog")).toBeVisible();
		await page.getByTestId("standard-prices-sync-multiplier").fill("1.25");

		const [previewResponse] = await Promise.all([
			page.waitForResponse(
				(r) => apiPath(r.url()) === "/api/reports/standard-prices/sync" && r.request().method() === "POST",
			),
			page.getByTestId("standard-prices-sync-preview-button").click(),
		]);
		expect(previewResponse.status()).toBe(200);
		const previewBody = (await previewResponse.json()) as {
			created: number;
			proposed: number;
			skipped: number;
			dry_run: boolean;
			multiplier: number;
			items: Array<{ provider: string; model: string; action: string }>;
		};
		expect(previewBody.dry_run).toBe(true);
		expect(previewBody.multiplier).toBeCloseTo(1.25, 6);
		expect(previewBody.skipped).toBeGreaterThanOrEqual(1);
		const skippedPair = previewBody.items.find((i) => i.provider === "deepseek" && i.model === "deepseek-v4-flash");
		expect(skippedPair?.action).toBe("skip");
		await expect(page.getByTestId("standard-prices-sync-preview-summary")).toBeVisible();
		await expect(page.getByTestId("standard-prices-sync-preview-created")).toBeVisible();
		await expect(page.getByTestId("standard-prices-sync-preview-skipped")).toBeVisible();

		const applyButton = page.getByTestId("standard-prices-sync-apply");
		if (previewBody.proposed > 0) {
			await expect(applyButton).toBeEnabled();
			const [applyResponse] = await Promise.all([
				page.waitForResponse(
					(r) => apiPath(r.url()) === "/api/reports/standard-prices/sync" && r.request().method() === "POST",
				),
				applyButton.click(),
			]);
			expect(applyResponse.status()).toBe(200);
			const applyBody = (await applyResponse.json()) as {
				created: number;
				proposed: number;
				skipped: number;
				dry_run: boolean;
			};
			expect(applyBody.dry_run).toBe(false);
			expect(applyBody.created).toBe(previewBody.proposed);
			expect(applyBody.skipped).toBe(previewBody.skipped);
			await expect(page.getByTestId("standard-prices-sync-result")).toBeVisible();
		} else {
			await expect(applyButton).toBeDisabled();
		}

		// A follow-up dry-run must never propose duplicate active versions.
		const afterRes = await page.request.post("/api/reports/standard-prices/sync?multiplier=1.25&dry_run=true");
		expect(afterRes.status()).toBe(200);
		const afterBody = (await afterRes.json()) as {
			proposed: number;
			skipped: number;
			items: Array<{ provider: string; model: string; action: string }>;
		};
		expect(afterBody.proposed).toBe(0);
		expect(afterBody.items.find((i) => i.provider === "deepseek" && i.model === "deepseek-v4-flash")?.action).toBe("skip");
	});
});

test.describe("Reports — cost, gateway delta, cache savings", () => {
	test("cost report supports virtual_key/provider dimensions, include_actual, custom UTC window and export", async ({
		page,
		baseURL,
	}) => {
		test.setTimeout(120_000);
		await prepareAdminPage(page, baseURL);
		await page.addInitScript(() => {
			const w = window as unknown as { __openedUrls?: string[] };
			w.__openedUrls = [];
			window.open = (url?: string | URL) => {
				w.__openedUrls?.push(String(url));
				return null;
			};
		});

		await ensureActiveStandardPrice(
			page.request,
			{
				provider: "deepseek",
				model: "deepseek-v4-flash",
				input_cost_per_million: 1000,
				output_cost_per_million: 2000,
				effective_from: "2026-07-01T00:00:00.000Z",
			},
			"2026-09-01T00:00:00.000Z",
		);

		const initialResponse = page.waitForResponse(
			(r) => apiPath(r.url()) === "/api/reports/cost/summary" && r.request().method() === "GET",
		);
		await page.goto("/workspace/reports/cost");
		expect((await initialResponse).status()).toBe(200);
		await expect(page.getByTestId("cost-report")).toBeVisible();
		await page.getByRole("tab").nth(1).click();
		await expect(page.getByTestId("cost-report-boundary-note")).toBeVisible();
		await page.getByRole("tab").nth(0).click();

		await page.getByTestId("report-window-preset-custom").click();
		await page.getByTestId("report-window-start").fill("2026-08-01");
		const [windowResponse] = await Promise.all([
			page.waitForResponse((r) => {
				if (apiPath(r.url()) !== "/api/reports/cost/summary" || r.request().method() !== "GET") return false;
				const q = new URL(r.url()).searchParams;
				return q.get("start_time") === AUG_START && q.get("end_time") === AUG_END;
			}),
			page.getByTestId("report-window-end").fill("2026-08-31"),
		]);
		expect(windowResponse.status()).toBe(200);
		const windowBody = (await windowResponse.json()) as {
			total: Record<string, number>;
			rows: Array<{ id: string; cost_standard?: number; cost_actual?: number; cost_billed?: number; delta?: number }>;
			price_mode: string;
			pricing_as_of?: string;
		};
		expect(windowResponse.url()).toContain("include_actual=true");
		expect(windowBody.total).toHaveProperty("cost_standard");
		expect(windowBody.total).toHaveProperty("cost_actual");
		expect(windowBody.total).toHaveProperty("cost_billed");
		expect(windowBody.total).toHaveProperty("delta");
		expect(windowBody.total.cost_standard).toBeGreaterThan(windowBody.total.cost_actual);
		expect(windowBody.price_mode).toBe("standard");
		expect(windowBody.pricing_as_of).toBeTruthy();
		await expect(page.getByTestId("cost-report-total")).toBeVisible();
		await expect(page.getByTestId("cost-report-standard")).toBeVisible();
		await expect(page.getByTestId("cost-report-billed")).toBeVisible();
		await expect(page.getByTestId("cost-report-delta")).toBeVisible();

		// Dimension: virtual key (index 2 in team/user/virtual_key/provider/app).
		const vkPromise = page.waitForResponse(
			(r) => apiPath(r.url()) === "/api/reports/cost/summary" && r.url().includes("dimension=virtual_key_id"),
		);
		await selectOptionByIndex(page, "cost-report-dimension", 2);
		const vkResponse = await vkPromise;
		expect(vkResponse.status()).toBe(200);
		await expect(page.getByTestId("cost-report-error")).toHaveCount(0);

		// Dimension: provider (index 3) — must be a real provider ranking.
		const providerPromise = page.waitForResponse(
			(r) => apiPath(r.url()) === "/api/reports/cost/summary" && r.url().includes("dimension=provider"),
		);
		await selectOptionByIndex(page, "cost-report-dimension", 3);
		const providerResponse = await providerPromise;
		expect(providerResponse.status()).toBe(200);
		const providerBody = (await providerResponse.json()) as { rows?: Array<{ id: string }> };
		expect(providerBody.rows?.some((row) => row.id === "deepseek")).toBe(true);
		await expect(page.getByTestId("cost-report-error")).toHaveCount(0);

		// price_mode=actual must drive cost_billed as actual.
		const actualPromise = page.waitForResponse(
			(r) => apiPath(r.url()) === "/api/reports/cost/summary" && r.url().includes("price_mode=actual"),
		);
		await selectOptionByIndex(page, "cost-report-price-mode", 1);
		const actualResponse = await actualPromise;
		expect(actualResponse.status()).toBe(200);
		const actualBody = (await actualResponse.json()) as {
			price_mode: string;
			total: { cost_billed: number; cost_actual: number };
		};
		expect(actualBody.price_mode).toBe("actual");
		expect(actualBody.total.cost_billed).toBeCloseTo(actualBody.total.cost_actual, 8);
		await selectOptionByIndex(page, "cost-report-price-mode", 0);
		await page.waitForTimeout(200);

		await page.getByTestId("cost-report-export").click();
		const opened = await page.evaluate(() => (window as unknown as { __openedUrls?: string[] }).__openedUrls ?? []);
		expect(opened.length).toBe(1);
		const exportUrl = new URL(opened[0], baseURL ?? "http://localhost:3008");
		expect(exportUrl.pathname).toBe("/api/reports/cost/export");
		expect(exportUrl.searchParams.get("start_time")).toBeTruthy();
		expect(exportUrl.searchParams.get("end_time")).toBeTruthy();
		expect(exportUrl.searchParams.get("dimension")).toBe("provider");
		expect(exportUrl.searchParams.get("price_mode")).toBe("standard");
		expect(exportUrl.searchParams.get("include_actual")).toBe("true");
		const exportResponse = await page.request.get(`${exportUrl.pathname}${exportUrl.search}`);
		expect(exportResponse.status()).toBe(200);
		expect(await exportResponse.text()).toContain("cost_standard");
	});

	test("gateway delta loads default accuracy=all and exports a correctly parameterized CSV", async ({
		page,
		baseURL,
	}) => {
		test.setTimeout(120_000);
		await prepareAdminPage(page, baseURL);
		await page.addInitScript(() => {
			const w = window as unknown as { __openedUrls?: string[] };
			w.__openedUrls = [];
			window.open = (url?: string | URL) => {
				w.__openedUrls?.push(String(url));
				return null;
			};
		});

		const loadResponse = page.waitForResponse(
			(r) => apiPath(r.url()) === "/api/reports/gateway-delta" && r.request().method() === "GET",
		);
		await page.goto("/workspace/reports/gateway-delta");
		const load = await loadResponse;
		expect(load.status()).toBe(200);
		const loadUrl = new URL(load.url());
		expect(loadUrl.searchParams.get("accuracy")).toBe("all");
		expect(loadUrl.searchParams.get("start_time")).toBeNull();
		const loadBody = (await load.json()) as { accuracy: string };
		expect(loadBody.accuracy).toBe("all");
		await expect(page.getByTestId("gateway-delta-page")).toBeVisible();
		await expect(page.getByTestId("gateway-delta-total")).toBeVisible();
		await expect(page.getByTestId("gateway-delta-error")).toHaveCount(0);

		const selectResponse = page.waitForResponse(
			(r) => apiPath(r.url()) === "/api/reports/gateway-delta" && r.url().includes("accuracy=provider_reported"),
		);
		await selectOptionByIndex(page, "gateway-delta-accuracy", 1);
		expect((await selectResponse).status()).toBe(200);
		await selectOptionByIndex(page, "gateway-delta-accuracy", 0);
		await page.waitForTimeout(200);

		await page.getByTestId("gateway-delta-export").click();
		const opened = await page.evaluate(() => (window as unknown as { __openedUrls?: string[] }).__openedUrls ?? []);
		expect(opened.length).toBe(1);
		const exportUrl = new URL(opened[0], baseURL ?? "http://localhost:3008");
		expect(exportUrl.pathname).toBe("/api/reports/gateway-delta/export");
		expect(exportUrl.searchParams.get("start_time")).toBeTruthy();
		expect(exportUrl.searchParams.get("end_time")).toBeTruthy();
		expect(exportUrl.searchParams.get("accuracy")).toBe("all");
		expect(exportUrl.searchParams.get("start")).toBeNull();
		const exportResponse = await page.request.get(`${exportUrl.pathname}${exportUrl.search}`);
		expect(exportResponse.status()).toBe(200);
		expect(exportResponse.headers()["content-type"] ?? "").toContain("text/csv");
		expect(await exportResponse.text()).toContain("provider");
	});

	test("cache savings renders the flat response shape and honors UTC window params", async ({ page, baseURL }) => {
		test.setTimeout(120_000);
		await prepareAdminPage(page, baseURL);

		const loadResponse = page.waitForResponse(
			(r) => apiPath(r.url()) === "/api/reports/cache/savings" && r.request().method() === "GET",
		);
		await page.goto("/workspace/reports/cache-savings");
		const load = await loadResponse;
		expect(load.status()).toBe(200);
		const body = (await load.json()) as Record<string, unknown>;
		for (const key of [
			"hits",
			"direct_hits",
			"semantic_hits",
			"requests",
			"hit_rate",
			"saved_input_tokens",
			"estimated_saved_cost",
			"actual_cost",
			"prompt_tokens",
		]) {
			expect(body).toHaveProperty(key);
		}
		await expect(page.getByTestId("cache-savings")).toBeVisible();
		await expect(page.getByTestId("cache-savings-title")).toBeVisible();
		await expect(page.getByTestId("cache-savings-error")).toHaveCount(0);
		await expect(page.getByTestId("cache-savings-grid").or(page.getByTestId("cache-savings-empty"))).toBeVisible({
			timeout: 10_000,
		});

		await page.getByTestId("report-window-preset-custom").click();
		await page.getByTestId("report-window-start").fill("2026-08-01");
		const windowResponse = page.waitForResponse((r) => {
			if (apiPath(r.url()) !== "/api/reports/cache/savings") return false;
			const q = new URL(r.url()).searchParams;
			return q.get("start_time") === AUG_START && q.get("end_time") === AUG_END;
		});
		await page.getByTestId("report-window-end").fill("2026-08-31");
		expect((await windowResponse).status()).toBe(200);
	});
});

test.describe("Reports — reconciliation", () => {
	test("manual entry completes a batch, previews, applies with cache reload/sync protection, and leaves standard_prices untouched", async ({
		page,
		baseURL,
	}) => {
		test.setTimeout(120_000);
		await prepareAdminPage(page, baseURL);

		// Capture the gateway side as a pending usage_api batch for the period;
		// the manual form below completes that batch in place (reused:true).
		const pendingRes = await page.request.post("/api/reports/reconciliations/run", {
			data: { provider: "deepseek", period: "2026-08" },
		});
		expect(pendingRes.status()).toBe(200);
		const pendingBody = (await pendingRes.json()) as {
			id: string;
			reconciliation?: { gateway_cost: number; status: string };
			result?: { gateway_cost?: number };
		};
		const gatewayCost = Number(pendingBody.reconciliation?.gateway_cost ?? pendingBody.result?.gateway_cost ?? 0);
		test.skip(gatewayCost <= 0, "no gateway cost logs for deepseek in the local log store");

		const beforeStandardPrices = await listStandardPrices(page.request, "deepseek", "deepseek-chat");

		const listResponse = page.waitForResponse(
			(r) => apiPath(r.url()) === "/api/reports/reconciliations" && r.request().method() === "GET",
		);
		await page.goto("/workspace/reports/reconciliation");
		expect((await listResponse).status()).toBe(200);
		await expect(page.getByTestId("reconciliation-page")).toBeVisible();
		await expect(page.getByTestId("reconciliation-capabilities-card")).toBeVisible();

		const capsRes = await page.request.get("/api/reports/reconciliations/capabilities");
		expect(capsRes.status()).toBe(200);
		const caps = (await capsRes.json()) as { usage_api_available: boolean };
		if (!caps.usage_api_available) {
			await expect(page.getByTestId("reconciliation-usage-api-unavailable")).toBeVisible();
			await expect(page.getByTestId("reconciliation-run-form")).toHaveCount(0);
		}

		await page.getByTestId("reconciliation-tab-manual").click();
		await expect(page.getByTestId("reconciliation-manual-form")).toBeVisible();
		await page.getByTestId("reconciliation-manual-provider").fill("deepseek");
		await page.getByTestId("reconciliation-manual-period").fill("2026-08");
		await page.getByTestId("reconciliation-manual-item-0-model").fill("deepseek-chat");
		await page.getByTestId("reconciliation-manual-item-0-requests").fill("32");
		await page.getByTestId("reconciliation-manual-item-0-cost").fill(gatewayCost.toFixed(10));

		const [manualResponse] = await Promise.all([
			page.waitForResponse(
				(r) => apiPath(r.url()) === "/api/reports/reconciliations/manual" && r.request().method() === "POST",
			),
			page.getByTestId("reconciliation-manual-submit").click(),
		]);
		expect(manualResponse.status()).toBe(201);
		const manualBody = (await manualResponse.json()) as {
			reconciliation_id: string;
			reused: boolean;
			matched_models: number;
		};
		expect(manualBody.reused).toBe(true);
		expect(manualBody.reconciliation_id).toBe(pendingBody.id);
		expect(manualBody.matched_models).toBeGreaterThanOrEqual(1);
		await expect(page.getByTestId("reconciliation-manual-result")).toBeVisible();
		await expect(page.getByTestId("reconciliation-reused-notice")).toBeVisible();

		await page.getByTestId("reconciliation-manual-open").click();
		await expect(page).toHaveURL(new RegExp(`/workspace/reports/reconciliation/${manualBody.reconciliation_id}`));
		await expect(page.getByTestId("reconciliation-detail-page")).toBeVisible();
		await expect(page.getByTestId("reconciliation-detail-status")).toBeVisible();

		const [previewResponse] = await Promise.all([
			page.waitForResponse(
				(r) =>
					apiPath(r.url()) === `/api/reports/reconciliations/${manualBody.reconciliation_id}/preview` &&
					r.request().method() === "POST",
			),
			page.getByTestId("reconciliation-preview-submit").click(),
		]);
		expect(previewResponse.status()).toBe(200);
		const previewBody = (await previewResponse.json()) as { can_apply: boolean; correction_ratio: number; logs_affected: number };
		expect(previewBody.can_apply).toBe(true);
		expect(previewBody.correction_ratio).toBeCloseTo(1, 5);
		await expect(page.getByTestId("reconciliation-preview-card")).toBeVisible();
		await expect(page.getByTestId("reconciliation-preview-ratio")).toBeVisible();
		await expect(page.getByTestId("reconciliation-preview-logs-affected")).toBeVisible();

		await page.getByTestId("reconciliation-apply-open").click();
		await expect(page.getByTestId("reconciliation-apply-dialog")).toBeVisible();
		const [applyResponse] = await Promise.all([
			page.waitForResponse(
				(r) =>
					apiPath(r.url()) === `/api/reports/reconciliations/${manualBody.reconciliation_id}/apply` &&
					r.request().method() === "POST",
			),
			page.getByTestId("reconciliation-apply-confirm").click(),
		]);
		expect(applyResponse.status()).toBe(200);
		const applyBody = (await applyResponse.json()) as {
			datasheet_rows_written: number;
			requires_cost_recalc: boolean;
			pricing_cache_reloaded: boolean;
			sync_overwrite_protected: boolean;
			standard_prices_modified: boolean;
			logs_affected_estimate: number;
		};
		expect(applyBody.datasheet_rows_written).toBeGreaterThanOrEqual(1);
		expect(applyBody.requires_cost_recalc).toBe(true);
		expect(applyBody.sync_overwrite_protected).toBe(true);
		expect(applyBody.standard_prices_modified).toBe(false);
		expect(typeof applyBody.pricing_cache_reloaded).toBe("boolean");
		expect(applyBody.logs_affected_estimate).toBeGreaterThanOrEqual(0);

		await expect(page.getByTestId("reconciliation-apply-result")).toBeVisible();
		await expect(page.getByTestId("reconciliation-apply-rows-written")).toContainText(
			String(applyBody.datasheet_rows_written),
		);
		await expect(page.getByTestId("reconciliation-apply-cache-reloaded")).toContainText(
			applyBody.pricing_cache_reloaded ? /yes|是/i : /no|否/i,
		);
		await expect(page.getByTestId("reconciliation-apply-sync-protected")).toContainText(/yes|是/i);
		await expect(page.getByTestId("reconciliation-apply-standard-prices-modified")).toContainText(/no|否/i);
		await expect(page.getByTestId("reconciliation-apply-requires-recalc")).toContainText(/yes|是/i);
		await expect(page.getByTestId("reconciliation-snapshot")).toBeVisible({ timeout: 10_000 });

		const afterStandardPrices = await listStandardPrices(page.request, "deepseek", "deepseek-chat");
		for (const before of beforeStandardPrices) {
			const after = afterStandardPrices.find((row) => row.id === before.id);
			expect(after, `standard price ${before.id} must survive reconciliation apply`).toBeTruthy();
			expect(after?.input_cost_per_million).toBe(before.input_cost_per_million);
			expect(after?.output_cost_per_million).toBe(before.output_cost_per_million);
		}
		expect(afterStandardPrices.length).toBeGreaterThanOrEqual(beforeStandardPrices.length);

		const repeatApply = await page.request.post(
			`/api/reports/reconciliations/${manualBody.reconciliation_id}/apply`,
		);
		expect(repeatApply.status()).toBe(409);
	});

	test("invoice CSV upload creates a batch and a later manual submission reuses it (blocked preview)", async ({
		page,
		baseURL,
	}) => {
		test.setTimeout(120_000);
		await prepareAdminPage(page, baseURL);
		const provider = `e2e-invoice-${Date.now()}`;

		// Seed a degraded usage_api batch for the same provider/period. The UI
		// hides run when capabilities report no usage API, so API setup creates
		// the batch the invoice upload is expected to reuse.
		const runRes = await page.request.post("/api/reports/reconciliations/run", {
			data: { provider, period: "2026-12" },
		});
		expect(runRes.status()).toBe(200);
		const runBody = (await runRes.json()) as {
			id: string;
			reconciliation?: { source: string; status: string };
		};
		expect(runBody.reconciliation?.source).toBe("usage_api");
		expect(["unsupported", "pending"]).toContain(runBody.reconciliation?.status);

		const listResponse = page.waitForResponse(
			(r) => apiPath(r.url()) === "/api/reports/reconciliations" && r.request().method() === "GET",
		);
		await page.goto("/workspace/reports/reconciliation");
		expect((await listResponse).status()).toBe(200);
		await expect(page.getByTestId("reconciliation-page")).toBeVisible();

		await page.getByTestId("reconciliation-tab-upload").click();
		await expect(page.getByTestId("reconciliation-upload-form")).toBeVisible();
		await page.getByTestId("reconciliation-upload-provider").fill(provider);
		await page.getByTestId("reconciliation-upload-period").fill("2026-12");
		const csv = "model,requests,tokens,cost\ninvoice-only-model,1,10,0.5\n";
		await page.getByTestId("reconciliation-upload-file").setInputFiles({
			name: "invoice.csv",
			mimeType: "text/csv",
			buffer: Buffer.from(csv, "utf-8"),
		});
		const [uploadResponse] = await Promise.all([
			page.waitForResponse(
				(r) => apiPath(r.url()) === "/api/reports/reconciliations" && r.request().method() === "POST",
			),
			page.getByTestId("reconciliation-upload-submit").click(),
		]);
		expect(uploadResponse.status()).toBe(201);
		const uploadBody = (await uploadResponse.json()) as {
			reconciliation_id: string;
			reused: boolean;
			matched_models: number;
			rows: number;
		};
		expect(uploadBody.reused).toBe(true);
		expect(uploadBody.reconciliation_id).toBe(runBody.id);
		expect(uploadBody.matched_models).toBe(0);
		expect(uploadBody.rows).toBe(1);
		await expect(page.getByTestId("reconciliation-reused-notice")).toBeVisible();

		// Once the invoice upload consumed the usage_api batch, a manual
		// submission for the same period creates a new batch instead of
		// overwriting the invoice-derived one.
		await page.getByTestId("reconciliation-tab-manual").click();
		await page.getByTestId("reconciliation-manual-provider").fill(provider);
		await page.getByTestId("reconciliation-manual-period").fill("2026-12");
		await page.getByTestId("reconciliation-manual-item-0-model").fill("invoice-only-model");
		await page.getByTestId("reconciliation-manual-item-0-cost").fill("0.75");
		const [manualResponse] = await Promise.all([
			page.waitForResponse(
				(r) => apiPath(r.url()) === "/api/reports/reconciliations/manual" && r.request().method() === "POST",
			),
			page.getByTestId("reconciliation-manual-submit").click(),
		]);
		expect(manualResponse.status()).toBe(201);
		const manualBody = (await manualResponse.json()) as { reconciliation_id: string; reused: boolean };
		expect(manualBody.reused).toBe(false);
		expect(manualBody.reconciliation_id).not.toBe(uploadBody.reconciliation_id);
		await expect(page.getByTestId("reconciliation-created-notice")).toBeVisible();

		await page.getByTestId("reconciliation-manual-open").click();
		await expect(page.getByTestId("reconciliation-detail-page")).toBeVisible();
		const [previewResponse] = await Promise.all([
			page.waitForResponse(
				(r) =>
					apiPath(r.url()) === `/api/reports/reconciliations/${manualBody.reconciliation_id}/preview` &&
					r.request().method() === "POST",
			),
			page.getByTestId("reconciliation-preview-submit").click(),
		]);
		expect(previewResponse.status()).toBe(200);
		const previewBody = (await previewResponse.json()) as { can_apply: boolean; blocked_reason?: string };
		expect(previewBody.can_apply).toBe(false);
		expect(previewBody.blocked_reason).toBeTruthy();
		await expect(page.getByTestId("reconciliation-preview-blocked")).toBeVisible();
		await expect(page.getByTestId("reconciliation-apply-open")).toBeDisabled();
	});
});

test.describe("Reports — team pricing profile", () => {
	test("configures standard/actual + margin and changes the team billing in the cost report", async ({
		page,
		baseURL,
		request,
	}) => {
		test.setTimeout(150_000);
		await ensureAdminSession(request);
		const team = await createTeam(request, `E2E Pricing Team ${Date.now()}`);
		await prepareAdminPage(page, baseURL);

		const provider = `e2epricing${Date.now()}`;
		const model = "gpt-e2e";
		const mockServer = http.createServer((req, res) => {
			const chunks: Buffer[] = [];
			req.on("data", (chunk) => chunks.push(chunk));
			req.on("end", () => {
				if (req.method === "GET" && req.url?.endsWith("/models")) {
					const body = JSON.stringify({ object: "list", data: [{ id: model, object: "model" }] });
					res.writeHead(200, { "Content-Type": "application/json" });
					res.end(body);
					return;
				}
				const body = JSON.stringify({
					id: "chatcmpl-e2e-pricing",
					object: "chat.completion",
					created: Math.floor(Date.now() / 1000),
					model,
					choices: [{ index: 0, message: { role: "assistant", content: "hi" }, finish_reason: "stop" }],
					usage: { prompt_tokens: 100, completion_tokens: 50, total_tokens: 150 },
				});
				res.writeHead(200, { "Content-Type": "application/json" });
				res.end(body);
			});
		});
		await new Promise<void>((resolve) => mockServer.listen(0, "127.0.0.1", resolve));
		const address = mockServer.address();
		const port = typeof address === "object" && address ? address.port : 0;
		let vkId = "";

		try {
			await ensureActiveStandardPrice(
				page.request,
				{
					provider,
					model,
					input_cost_per_million: 1000,
					output_cost_per_million: 2000,
					effective_from: "2026-07-01T00:00:00.000Z",
				},
				new Date().toISOString(),
			);

			const providerRes = await page.request.post("/api/providers", {
				data: {
					provider,
					custom_provider_config: { base_provider_type: "openai", is_key_less: false },
					network_config: {
						base_url: `http://127.0.0.1:${port}/v1`,
						allow_private_network: true,
						default_request_timeout_in_seconds: 10,
						max_retries: 0,
					},
				},
			});
			expect([200, 201]).toContain(providerRes.status());
			const keyRes = await page.request.post(`/api/providers/${provider}/keys`, {
				data: { name: `e2e-pricing-key-${Date.now()}`, value: "sk-e2e-pricing", models: ["*"], weight: 1 },
			});
			expect(keyRes.status()).toBe(200);
			const keyBody = (await keyRes.json()) as { id?: string; key_id?: string };
			const keyId = keyBody.key_id ?? keyBody.id;
			expect(keyId).toBeTruthy();

			const vkRes = await page.request.post("/api/governance/virtual-keys", {
				data: {
					name: `e2e-pricing-vk-${Date.now()}`,
					team_id: team.id,
					provider_configs: [{ provider, allowed_models: ["*"], key_ids: [keyId] }],
				},
			});
			expect([200, 201]).toContain(vkRes.status());
			const vkBody = (await vkRes.json()) as { virtual_key?: { id: string; value: string } };
			vkId = vkBody.virtual_key?.id ?? "";
			const vkValue = vkBody.virtual_key?.value ?? "";
			expect(vkId).toBeTruthy();
			expect(vkValue).toMatch(/^sk-bf-/);

			const chatRes = await page.request.post("/v1/chat/completions", {
				headers: { Authorization: `Bearer ${vkValue}` },
				data: { model: `${provider}/${model}`, messages: [{ role: "user", content: "hi" }], max_tokens: 8 },
			});
			expect(chatRes.status()).toBe(200);

			const teamResponse = page.waitForResponse(
				(r) => apiPath(r.url()) === `/api/governance/teams/${team.id}` && r.request().method() === "GET",
			);
			await page.goto(`/workspace/governance/teams/${team.id}?tab=pricing-profile`);
			expect((await teamResponse).status()).toBe(200);
			await expect(page.getByTestId(`team-detail-${team.id}`)).toBeVisible();

			const card = page.getByTestId("team-pricing-profile");
			await expect(card).toBeVisible();
			await expect(page.getByTestId("team-pricing-profile-badge-mode")).toBeVisible();

			await page.getByTestId("team-pricing-profile-edit").click();
			await expect(page.getByTestId("team-pricing-profile-sheet")).toBeVisible();
			await selectOptionByIndex(page, "team-pricing-profile-mode", 1);
			await page.getByTestId("team-pricing-profile-margin").fill("1.5");
			const [actualSave] = await Promise.all([
				page.waitForResponse(
					(r) =>
						apiPath(r.url()) === `/api/reports/team-pricing-profiles/${team.id}` && r.request().method() === "PUT",
				),
				page.getByTestId("team-pricing-profile-save").click(),
			]);
			expect(actualSave.status()).toBe(200);
			const actualBody = (await actualSave.json()) as { mode: string; margin_multiplier: number };
			expect(actualBody.mode).toBe("actual");
			expect(actualBody.margin_multiplier).toBeCloseTo(1.5, 6);
			await expect(page.getByTestId("team-pricing-profile-sheet")).toHaveCount(0);
			await expect(page.getByTestId("team-pricing-profile-badge-mode")).toContainText(/actual|实际/i);

			const now = new Date();
			const windowStart = new Date(Date.UTC(now.getUTCFullYear(), now.getUTCMonth(), 1)).toISOString();
			const windowEnd = new Date(Date.UTC(now.getUTCFullYear(), now.getUTCMonth() + 1, 1)).toISOString();
			const summaryUrl =
				`/api/reports/cost/summary?dimension=team_id&price_mode=standard&include_actual=true` +
				`&start_time=${encodeURIComponent(windowStart)}&end_time=${encodeURIComponent(windowEnd)}`;

			type TeamCostRow = {
				id: string;
				cost_standard?: number;
				cost_billed?: number;
				cost_actual?: number;
			};
			let teamRow: TeamCostRow | undefined;
			for (let attempt = 0; attempt < 20; attempt++) {
				const res = await page.request.get(summaryUrl);
				expect(res.status()).toBe(200);
				const body = (await res.json()) as { rows: TeamCostRow[] };
				teamRow = body.rows.find((row) => row.id === team.id);
				if (teamRow) break;
				await page.waitForTimeout(1000);
			}
			expect(teamRow, "the team's inference log must flush into the cost report").toBeTruthy();
			const baseStandard = teamRow?.cost_standard ?? 0;
			expect(baseStandard).toBeGreaterThan(0);
			// mode=actual bills the gateway actual cost (0 here: the custom
			// provider has no datasheet row), not the standard price book, and
			// does not apply the profile margin to the standard baseline.
			expect(teamRow?.cost_billed ?? 0).toBeCloseTo(teamRow?.cost_actual ?? 0, 8);

			// The details projection exposes the written cost_accuracy band.
			const detailsRes = await page.request.get(
				`/api/reports/cost/details?dimension=team&dimension_id=${encodeURIComponent(team.id)}` +
					`&start_time=${encodeURIComponent(windowStart)}&end_time=${encodeURIComponent(windowEnd)}&limit=10`,
			);
			expect(detailsRes.status()).toBe(200);
			const details = (await detailsRes.json()) as {
				page?: { rows?: Array<{ id?: string; provider?: string }> };
			};
			const detailRow = details.page?.rows?.find((row) => row.provider === provider);
			expect(detailRow?.id).toBeTruthy();
			const logRes = await page.request.get(`/api/logs/${detailRow?.id}`);
			expect(logRes.status()).toBe(200);
			const logBody = (await logRes.json()) as { cost_accuracy?: string };
			expect(logBody.cost_accuracy).toBe("provider_reported");

			await page.getByTestId("team-pricing-profile-edit").click();
			await expect(page.getByTestId("team-pricing-profile-sheet")).toBeVisible();
			await selectOptionByIndex(page, "team-pricing-profile-mode", 0);
			await page.getByTestId("team-pricing-profile-margin").fill("1.25");
			const [standardSave] = await Promise.all([
				page.waitForResponse(
					(r) =>
						apiPath(r.url()) === `/api/reports/team-pricing-profiles/${team.id}` && r.request().method() === "PUT",
				),
				page.getByTestId("team-pricing-profile-save").click(),
			]);
			expect(standardSave.status()).toBe(200);
			const standardBody = (await standardSave.json()) as { mode: string; margin_multiplier: number };
			expect(standardBody.mode).toBe("standard");
			expect(standardBody.margin_multiplier).toBeCloseTo(1.25, 6);
			await expect(page.getByTestId("team-pricing-profile-badge-mode")).toContainText(/1\.25/);

			const profilesRes = await page.request.get("/api/reports/team-pricing-profiles");
			expect(profilesRes.status()).toBe(200);
			const profiles = (await profilesRes.json()) as {
				rows: Array<{ team_id: string; mode: string; margin_multiplier: number }>;
			};
			const saved = profiles.rows.find((row) => row.team_id === team.id);
			expect(saved?.mode).toBe("standard");
			expect(saved?.margin_multiplier).toBeCloseTo(1.25, 6);

			const billedRes = await page.request.get(summaryUrl);
			expect(billedRes.status()).toBe(200);
			const billedBody = (await billedRes.json()) as { rows: TeamCostRow[] };
			const billedRow = billedBody.rows.find((row) => row.id === team.id);
			expect(billedRow?.cost_standard ?? 0).toBeCloseTo(baseStandard * 1.25, 8);
			expect(billedRow?.cost_billed ?? 0).toBeCloseTo(billedRow?.cost_standard ?? 0, 8);

			await page.getByTestId("team-pricing-profile-edit").click();
			const [resetResponse] = await Promise.all([
				page.waitForResponse(
					(r) =>
						apiPath(r.url()) === `/api/reports/team-pricing-profiles/${team.id}` && r.request().method() === "DELETE",
				),
				page.getByTestId("team-pricing-profile-reset").click(),
			]);
			expect(resetResponse.status()).toBe(200);
			await expect(page.getByTestId("team-pricing-profile-badge-mode")).toContainText(/default|默认/i);

			const defaultRes = await page.request.get(summaryUrl);
			expect(defaultRes.status()).toBe(200);
			const defaultBody = (await defaultRes.json()) as { rows: TeamCostRow[] };
			const defaultRow = defaultBody.rows.find((row) => row.id === team.id);
			expect(defaultRow?.cost_standard ?? 0).toBeCloseTo(baseStandard, 8);
			expect(defaultRow?.cost_billed ?? 0).toBeCloseTo(defaultRow?.cost_standard ?? 0, 8);
		} finally {
			await new Promise<void>((resolve) => mockServer.close(() => resolve()));
			await cleanupMemberFixtures(request, {
				teamIds: [team.id],
				extraVirtualKeyIds: vkId ? [vkId] : [],
			});
			for (let attempt = 0; attempt < 3; attempt++) {
				const cleanupProvider = await request.delete(`/api/providers/${provider}`);
				if ([200, 404].includes(cleanupProvider.status())) break;
				await page.waitForTimeout(300);
			}
		}
	});
});
