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
  /** A child entry: the link inside a section. */
  const navLink = (url: string) => `a[data-nav-subitem][data-nav-url="${url}"]`;

  test("lists the settings pages that still have an entry", async ({ page }) => {
    await page.goto("/workspace/providers");
    await waitForNetworkIdle(page);

    await expect(page.locator(navLink("/workspace/config/performance-tuning"))).toBeVisible();
  });

  test("does not list the pages that were dropped from the menu", async ({ page }) => {
    await page.goto("/workspace/providers");
    await waitForNetworkIdle(page);

    // These four were deliberately taken off the menu (the pages themselves
    // still exist and resolve by url) — the sidebar must not resurrect them.
    for (const url of [
      "/workspace/model-limits",
      "/workspace/config/caching",
      "/workspace/config/pricing-config",
      "/workspace/custom-pricing/overrides",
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

    // Collapse a section that is *not* the current route: the active section is
    // re-expanded on purpose, so it cannot prove persistence.
    // The Observability section points at the dashboard, its first child.
    const toggle = page.locator('button[data-nav-url="/workspace/dashboard"]');
    await expect(toggle).toBeVisible();
    if ((await toggle.getAttribute("aria-expanded")) === "true") {
      await toggle.click();
    }
    await expect(toggle).toHaveAttribute("aria-expanded", "false");

    await page.reload();
    await waitForNetworkIdle(page);
    await expect(page.locator('button[data-nav-url="/workspace/dashboard"]')).toHaveAttribute("aria-expanded", "false");
  });

  test("navigates when the section label is clicked", async ({ page }) => {
    await page.goto("/workspace/dashboard");
    await waitForNetworkIdle(page);

    // The label is a link; only the chevron toggles the sub-tree.
    // `data-nav-section-link` marks the section label, so it stays unambiguous
    // even when a section and its first child share the same url.
    await page.locator('a[data-nav-section-link][data-nav-url="/workspace/routing-rules"]').click();
    await expect(page).toHaveURL(/\/workspace\/routing-rules/);
  });
});
