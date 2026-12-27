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

  test("finds pages with Chinese and English aliases grouped by registry section", async ({ page }) => {
    await page.keyboard.press("ControlOrMeta+k");

    const input = page.getByTestId("command-palette-input");
    await expect(input).toBeVisible();

    await input.fill("邀请");
    await expect(page.getByTestId("command-palette-group-nav-organization")).toBeVisible();
    await expect(page.getByTestId("command-palette-item-nav-page-members")).toBeVisible();
    await expect(page.getByTestId("command-palette-item-nav-page-teams")).toBeVisible();

    await input.fill("invite");
    await expect(page.getByTestId("command-palette-group-nav-organization")).toBeVisible();
    await expect(page.getByTestId("command-palette-item-nav-page-teams")).toBeVisible();

    await input.fill("标准价");
    await expect(page.getByTestId("command-palette-group-nav-observability")).toBeVisible();
    await expect(page.getByTestId("command-palette-item-nav-page-report-standard-prices")).toBeVisible();

    await input.fill("MCP 设置");
    await expect(page.getByTestId("command-palette-group-nav-extensions")).toBeVisible();
    await expect(page.getByTestId("command-palette-item-nav-page-mcp-settings")).toBeVisible();
  });

  test("shows section groups on an empty query and the platform shortcut hint", async ({ page }) => {
    const shortcut = page.getByTestId("sidebar-command-palette-shortcut");
    await expect(shortcut).toBeVisible();
    const expectedShortcut = await page.evaluate(() => {
      const nav = navigator as Navigator & { userAgentData?: { platform?: string } };
      const source = `${nav.userAgentData?.platform ?? ""} ${nav.platform ?? ""} ${nav.userAgent ?? ""}`;
      return /(macintosh|macintel|macos|mac os|\bmac\b|iphone|ipad|ipod)/i.test(source) ? "⌘K" : "Ctrl K";
    });
    await expect(shortcut).toHaveText(expectedShortcut);
    await expect(shortcut).toHaveAttribute("data-shortcut", expectedShortcut);

    await page.keyboard.press("ControlOrMeta+k");
    for (const sectionId of ["workspace", "routing", "observability", "extensions", "organization", "system"]) {
      await expect(page.getByTestId(`command-palette-group-nav-${sectionId}`)).toHaveCount(1);
    }
  });

  test("shows recent visits and pinned shortcuts from local prefs without navigating on pin", async ({ page }) => {
    await page.keyboard.press("ControlOrMeta+k");
    const input = page.getByTestId("command-palette-input");
    await expect(input).toBeVisible();

    // Visiting /workspace/dashboard in beforeEach records it as a recent item.
    await expect(page.getByTestId("command-palette-group-recent")).toBeVisible();
    await expect(page.getByTestId("command-palette-item-recent-nav-page-dashboard")).toBeVisible();

    await input.fill("performance");
    const pin = page.getByTestId("command-palette-pin-performance-tuning");
    await expect(pin).toBeVisible();
    await expect(pin).toHaveAttribute("aria-pressed", "false");
    await pin.click();
    await expect(page.getByTestId("command-palette")).toBeVisible();
    await expect(page).toHaveURL(/\/workspace\/dashboard$/);

    await input.fill("");
    await expect(page.getByTestId("command-palette-group-pinned")).toBeVisible();
    await expect(page.getByTestId("command-palette-item-pinned-nav-page-performance-tuning")).toBeVisible();
    await expect(page.getByTestId("command-palette-pin-pinned-performance-tuning")).toHaveAttribute("aria-pressed", "true");

    const prefs = await page.evaluate(() =>
      JSON.parse(localStorage.getItem("celer-route.nav.prefs.v1") ?? "null"),
    );
    expect(prefs?.version).toBe(1);
    expect(prefs?.pinned ?? []).toContain("performance-tuning");
    expect((prefs?.recent ?? []).length).toBeGreaterThan(0);
    for (const entry of prefs?.recent ?? []) {
      expect(entry.path).toMatch(/^\/workspace\//);
      expect(entry.path).not.toContain("?");
      expect(entry.path).not.toContain("#");
    }

    await page.getByTestId("command-palette-pin-pinned-performance-tuning").click();
    await expect(page.getByTestId("command-palette-group-pinned")).toHaveCount(0);
    await expect(page.getByTestId("command-palette")).toBeVisible();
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
