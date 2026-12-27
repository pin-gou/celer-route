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

  test("lists the settings pages that still have an entry", async ({ page }) => {
    await page.goto("/workspace/providers");
    await waitForNetworkIdle(page);

    await expect(page.locator(navLink("/workspace/config/performance-tuning"))).toBeVisible();
  });

  test("exposes implemented pages and keeps only canonical entries", async ({ page }) => {
    await page.goto("/workspace/providers");
    await waitForNetworkIdle(page);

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

  test("bands the settings sub-items under labelled headings", async ({ page }) => {
    await page.goto("/workspace/providers");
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

  test("persists collapsed sections across a reload", async ({ page }) => {
    await page.goto("/workspace/providers");
    await waitForNetworkIdle(page);

    // Collapse an expandable item that is *not* the current route: the active
    // item is re-expanded on purpose, so it cannot prove persistence.
    const toggle = page.locator('button[data-nav-url="/workspace/reports"]');
    await expect(toggle).toBeVisible();
    if ((await toggle.getAttribute("aria-expanded")) === "true") {
      await toggle.click();
    }
    await expect(toggle).toHaveAttribute("aria-expanded", "false");

    await page.reload();
    await waitForNetworkIdle(page);
    await expect(page.locator('button[data-nav-url="/workspace/reports"]')).toHaveAttribute("aria-expanded", "false");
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
