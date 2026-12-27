import { expect, test } from "../../core/fixtures/base.fixture";
import { waitForNetworkIdle } from "../../core/utils/test-helpers";

/**
 * Sidebar navigation structure.
 *
 * Pins the information-architecture decisions that are easy to regress:
 * pages that exist but had no entry, the labelled bands inside Settings,
 * search by keyword, persisted expansion state, and the split between the
 * section label (navigates) and its chevron (toggles).
 *
 * Every selector here is keyed on the target's *url*, never on the visible
 * label: labels are translated, so a text-derived selector needs a different
 * spelling per locale (that is how "sidebar-item-toggle-模型" ended up in the
 * i18n suite). `data-nav-url` is stable across locales.
 */
test.describe("Sidebar navigation", () => {
  /** Any navigable page link in a section (leaf, parent landing, or sub-item). */
  const navLink = (url: string) => `a[data-nav-url="${url}"]`;

  test("opens only the current active path by default", async ({ page }) => {
    await page.goto("/workspace/reports/cost");
    await waitForNetworkIdle(page);

    const reportsToggle = page.locator('button[data-nav-url="/workspace/reports"]');
    const alertingToggle = page.locator('button[data-nav-url="/workspace/alerting"]');
    const pricingToggle = page.locator('button[data-nav-url="/workspace/custom-pricing"]');

    await expect(reportsToggle).toHaveAttribute("aria-expanded", "true");
    await expect(alertingToggle).toHaveAttribute("aria-expanded", "false");
    await expect(pricingToggle).toHaveAttribute("aria-expanded", "false");

    // The active leaf is highlighted exactly once (no parent+child double active).
    await expect(page.locator('[data-nav-active="true"]')).toHaveCount(1);
  });

  test("lists the settings pages that still have an entry", async ({ page }) => {
    await page.goto("/workspace/config/performance-tuning");
    await waitForNetworkIdle(page);

    await expect(page.locator(navLink("/workspace/config/performance-tuning"))).toBeVisible();
  });

  test("exposes implemented pages and keeps only canonical entries", async ({ page }) => {
    await page.goto("/workspace/providers");
    await waitForNetworkIdle(page);

    // N2 defaults to "active path only", so expand all before auditing every
    // nested entry (this also exercises the bulk expand action).
    await page.getByTestId("sidebar-toggle-all-sections").click();

    // N1 exposes every implemented page (previously hidden or dropped) with a
    // stable navigation entry: model limits, caching, custom pricing/overrides,
    // the MCP gateway suite, webhooks and the prompt/skills repositories.
    for (const url of [
      "/workspace/model-limits",
      "/workspace/config/caching",
      "/workspace/custom-pricing",
      "/workspace/custom-pricing/overrides",
      "/workspace/mcp-registry",
      "/workspace/mcp-settings",
      "/workspace/webhooks",
      "/workspace/prompt-repo",
      "/workspace/skills-repo",
      "/workspace/reports",
      "/workspace/alerting",
    ]) {
      await expect(page.locator(navLink(url))).toHaveCount(1);
    }

    // Duplicate/alias URLs redirect and are not separate navigation entries.
    for (const url of [
      "/workspace/config/pricing-config",
      "/workspace/config/mcp-gateway",
      "/workspace/providers/model-limits",
      "/workspace/providers/routing-rules",
      "/workspace/logs/connectors",
      "/workspace/virtual-keys",
      "/workspace/governance/virtual-keys",
      "/workspace/governance",
    ]) {
      await expect(page.locator(navLink(url))).toHaveCount(0);
    }
  });

  test("renders one navigable link per URL and keeps a single active row after expanding all", async ({ page }) => {
    await page.goto("/workspace/reports/cost");
    await waitForNetworkIdle(page);

    await page.getByTestId("sidebar-toggle-all-sections").click();

    const urls = await page.locator("a[data-nav-url]").evaluateAll((links) =>
      links.map((link) => link.getAttribute("data-nav-url") ?? ""),
    );
    expect(urls.length).toBeGreaterThan(40);
    expect(new Set(urls).size, "each canonical nav URL should render as one navigable link").toBe(urls.length);

    const active = page.locator('[data-nav-active="true"]');
    await expect(active).toHaveCount(1);
    await expect(active).toHaveAttribute("data-nav-url", "/workspace/reports/cost");

    // Collapsible parents sharing their landing URL with a child remain
    // non-clickable grouping labels (the child carries the unique link).
    await expect(page.locator('a[data-nav-url="/workspace/alerting"]')).toHaveCount(1);
    await expect(page.locator('a[data-nav-url="/workspace/mcp-registry"]')).toHaveCount(1);
  });

  test("bands the settings sub-items under labelled headings", async ({ page }) => {
    // Navigating to a System Settings child auto-expands that parent by default;
    // nested items are not force-expanded on an unrelated route anymore.
    await page.goto("/workspace/config/client-settings");
    await waitForNetworkIdle(page);

    // The "model" band is gone with its two entries, so only three bands left.
    for (const group of ["access", "runtime", "client"]) {
      await expect(page.getByTestId(`sidebar-subitem-group-${group}`)).toBeVisible();
    }
    await expect(page.getByTestId("sidebar-subitem-group-model")).toHaveCount(0);
  });

  test("finds a page by keyword and shows an empty state otherwise", async ({ page }) => {
    await page.goto("/workspace/providers");
    await waitForNetworkIdle(page);

    const search = page.getByRole("textbox", { name: /Search sidebar navigation/i });
    // Different suites (and locales) may leave a search box already filled in.
    await search.fill("");

    // Alias hit: "vk" never appears in the "API Keys" label itself.
    await search.fill("vk");
    await expect(page.locator(navLink("/workspace/config/api-keys"))).toBeVisible();

    await search.fill("zzzz-no-such-page");
    await expect(page.getByTestId("sidebar-search-empty")).toBeVisible();

    await search.fill("");
  });

  test("persists manual expand/collapse across a reload", async ({ page }) => {
    await page.goto("/workspace/providers");
    await waitForNetworkIdle(page);

    // Expand a non-active parent manually; this must survive a reload.
    const toggle = page.locator('button[data-nav-url="/workspace/reports"]');
    await expect(toggle).toBeVisible();
    await expect(toggle).toHaveAttribute("aria-expanded", "false");
    await toggle.click();
    await expect(toggle).toHaveAttribute("aria-expanded", "true");

    await page.reload();
    await waitForNetworkIdle(page);
    const reloaded = page.locator('button[data-nav-url="/workspace/reports"]');
    await expect(reloaded).toHaveAttribute("aria-expanded", "true");

    // Manual collapse likewise persists.
    await reloaded.click();
    await expect(reloaded).toHaveAttribute("aria-expanded", "false");
    await page.reload();
    await waitForNetworkIdle(page);
    await expect(page.locator('button[data-nav-url="/workspace/reports"]')).toHaveAttribute("aria-expanded", "false");

    // Persisted state is versioned and keyed by stable nav ids, not URLs.
    const stored = await page.evaluate(() =>
      JSON.parse(localStorage.getItem("celer-route.sidebar.expanded.v3") ?? "null"),
    );
    expect(stored?.version).toBe(3);
    expect(stored?.manualExpanded ?? []).not.toContain("/workspace/reports");
    expect(stored?.manualCollapsed ?? []).toContain("reports");
  });

  test("renders non-clickable section headings and navigates from expandable labels", async ({ page }) => {
    await page.goto("/workspace/dashboard");
    await waitForNetworkIdle(page);

    // Top-level section headings are grouping labels, never links/buttons.
    const routingHeading = page.getByTestId("sidebar-section-routing");
    await expect(routingHeading).toBeVisible();
    await expect(routingHeading.locator("a,button")).toHaveCount(0);

    // Expandable item labels still navigate to their own landing route; only
    // the trailing chevron toggles the sub-tree.
    await page.locator('a[data-nav-section-link][data-nav-url="/workspace/custom-pricing"]').click();
    await expect(page).toHaveURL(/\/workspace\/custom-pricing$/);
  });
});

test.describe("Sidebar navigation — mobile sheet", () => {
  test.use({ viewport: { width: 375, height: 812 } });

  test("opens the Sheet with the active path forced expanded and closes after navigation", async ({ page }) => {
    await page.goto("/workspace/reports/cost");
    await waitForNetworkIdle(page);

    // Persist a manual collapse of the active parent; the mobile Sheet must
    // still force the current path open so the active page is reachable.
    await page.evaluate(() => {
      localStorage.setItem(
        "celer-route.sidebar.expanded.v3",
        JSON.stringify({
          version: 3,
          expanded: [],
          manualExpanded: [],
          manualCollapsed: ["reports"],
          autoExpanded: [],
        }),
      );
    });
    await page.reload();
    await waitForNetworkIdle(page);

    const trigger = page.getByTestId("mobile-sidebar-trigger");
    await expect(trigger).toBeVisible();
    await expect(trigger).toHaveAttribute("aria-label", /open navigation menu|打开导航菜单/i);
    await trigger.click();

    const sheet = page.locator('[data-mobile="true"]');
    await expect(sheet).toBeVisible();
    await expect(sheet).toHaveAttribute("aria-label", /navigation|主导航/i);
    await expect(sheet.locator('button[data-nav-url="/workspace/reports"]')).toHaveAttribute("aria-expanded", "true");
    await expect(sheet.locator('a[data-nav-url="/workspace/reports/cost"]')).toBeVisible();
    await expect(sheet.locator('[data-nav-active="true"]')).toHaveCount(1);

    await sheet.locator('a[data-nav-url="/workspace/dashboard"]').click();
    await expect(page).toHaveURL(/\/workspace\/dashboard$/);
    await expect(page.locator('[data-mobile="true"]')).toBeHidden();
  });
});
