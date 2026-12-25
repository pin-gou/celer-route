import { expect, type APIRequestContext, type ConsoleMessage, type Page } from "@playwright/test";
import { ensureAdminSession, snoozeOnboardingWidget } from "../../core/fixtures/member.fixture";

export interface StandardPriceRow {
	id: string;
	provider: string;
	model: string;
	currency: string;
	input_cost_per_million: number;
	output_cost_per_million: number;
	cache_read_cost_per_million?: number | null;
	cost_per_request?: number | null;
	fx_rate: number;
	effective_from: string;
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

export function datetimeLocalValue(date: Date): string {
	const pad = (n: number) => String(n).padStart(2, "0");
	return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())}T${pad(date.getHours())}:${pad(date.getMinutes())}`;
}

export async function listStandardPrices(
	request: APIRequestContext,
	provider: string,
	model: string,
): Promise<StandardPriceRow[]> {
	await ensureAdminSession(request);
	const res = await request.get(
		`/api/reports/standard-prices?provider=${encodeURIComponent(provider)}&model=${encodeURIComponent(model)}&limit=100`,
	);
	expect(res.status()).toBe(200);
	const body = (await res.json()) as { rows?: StandardPriceRow[] };
	return body.rows ?? [];
}

export interface EnsureStandardPriceInput {
	provider: string;
	model: string;
	input_cost_per_million: number;
	output_cost_per_million: number;
	cache_read_cost_per_million?: number;
	effective_from: string;
}

/**
 * Ensures an effective standard-price row exists for (provider, model) at the
 * given timestamp. Existing rows are reused so repeated E2E runs are
 * idempotent; a 409 conflict (another worker created the same version) is
 * re-read from the list.
 */
export async function ensureActiveStandardPrice(
	request: APIRequestContext,
	input: EnsureStandardPriceInput,
	activeAt: string,
): Promise<StandardPriceRow> {
	const activeMs = new Date(activeAt).getTime();
	const findActive = async () => {
		const rows = await listStandardPrices(request, input.provider, input.model);
		return rows.find((row) => new Date(row.effective_from).getTime() <= activeMs);
	};
	const existing = await findActive();
	if (existing) return existing;

	const body = {
		provider: input.provider,
		model: input.model,
		currency: "USD",
		input_cost_per_million: input.input_cost_per_million,
		output_cost_per_million: input.output_cost_per_million,
		...(input.cache_read_cost_per_million !== undefined
			? { cache_read_cost_per_million: input.cache_read_cost_per_million }
			: {}),
		fx_rate: 1,
		effective_from: input.effective_from,
	};
	const res = await request.put("/api/reports/standard-prices", { data: body });
	if (res.status() === 409) {
		const raced = await findActive();
		if (raced) return raced;
	}
	expect(res.status()).toBe(200);
	return (await res.json()) as StandardPriceRow;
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
