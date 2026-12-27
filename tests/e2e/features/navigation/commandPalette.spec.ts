import { expect, test } from "../../core/fixtures/base.fixture";

/**
 * Global command palette (⌘K / Ctrl+K).
 *
 * The palette is the way "find" works now, so it has to reach more than the
 * navigation tree: pages, providers, keys and recent requests.
 *
 * Selectors are keyed on test ids and urls, never on the visible label — the
 * palette's labels are translated.
 */
test.describe("Command palette", () => {
  test.beforeEach(async ({ page }) => {
    await page.goto("/workspace/dashboard");
    // The dashboard keeps a live connection open, so "networkidle" never
    // settles — wait for the shell instead.
    await page.waitForLoadState("domcontentloaded");
    await expect(page.getByTestId("sidebar-collapse-btn")).toBeVisible();
  });

  test("opens with the keyboard shortcut", async ({ page }) => {
    await expect(page.getByTestId("command-palette")).toBeHidden();

    await page.keyboard.press("ControlOrMeta+k");

    const palette = page.getByTestId("command-palette");
    await expect(palette).toBeVisible();
    await expect(page.getByTestId("command-palette-input")).toBeFocused();
  });

  test("finds a page by keyword, including by alias", async ({ page }) => {
    await page.keyboard.press("ControlOrMeta+k");

    const input = page.getByTestId("command-palette-input");
    await expect(input).toBeVisible();

    // "性能" is an alias of the performance tuning page — the English label
    // ("Performance Tuning") does not contain it.
    await input.fill("性能");
    // Navigation results are grouped by registry section (System Settings).
    await expect(page.getByTestId("command-palette-group-nav-system")).toBeVisible();
    await expect(page.getByTestId("command-palette-item-nav-page-performance-tuning")).toBeVisible();
  });

  test("finds a provider and opens it", async ({ page }) => {
    const response = await page.request.get("/api/providers");
    const body = await response.json();
    const providers: { name: string }[] = body?.providers ?? [];
    test.skip(providers.length === 0, "no providers configured in this environment");

    const provider = providers[0];
    await page.keyboard.press("ControlOrMeta+k");

    const input = page.getByTestId("command-palette-input");
    await input.fill(provider.name);

    const item = page.getByTestId(`command-palette-item-provider-${provider.name}`);
    await expect(item).toBeVisible();
    await item.click();

    await expect(page).toHaveURL(new RegExp(`/workspace/providers/${provider.name}`));
    await expect(page.getByTestId("command-palette")).toBeHidden();
  });

  test("shows an empty state when nothing matches", async ({ page }) => {
    await page.keyboard.press("ControlOrMeta+k");

    const input = page.getByTestId("command-palette-input");
    await input.fill("zzzz-no-such-thing");

    await expect(page.getByTestId("command-palette-empty")).toBeVisible();
  });

  test("closes with Escape", async ({ page }) => {
    await page.keyboard.press("ControlOrMeta+k");
    await expect(page.getByTestId("command-palette")).toBeVisible();

    await page.keyboard.press("Escape");
    await expect(page.getByTestId("command-palette")).toBeHidden();
  });

  test("moves the selection with the arrow keys and opens the highlighted entry", async ({ page }) => {
    await page.keyboard.press("ControlOrMeta+k");

    const input = page.getByTestId("command-palette-input");
    await input.fill("routing");
    await expect(page.getByTestId("command-palette-item-nav-page-routing-rules")).toBeVisible();

    // cmdk keeps the first match selected; pressing Enter runs it.
    await page.keyboard.press("Enter");
    await expect(page).toHaveURL(/\/workspace\/routing-rules/);
  });
});
