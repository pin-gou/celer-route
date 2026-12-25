import { expect, test } from '../../core/fixtures/base.fixture'
import { ensureAdminSession, snoozeOnboardingWidget } from '../../core/fixtures/member.fixture'

test.describe('Placeholder and Enterprise Pages', () => {
  test.beforeEach(async ({ page, baseURL }) => {
    await ensureAdminSession(page.request)
    await snoozeOnboardingWidget(page, baseURL)
  })

  test('should load prompt repository page', async ({ page }) => {
    await page.goto('/workspace/prompt-repo')
    await page.waitForLoadState('networkidle')
    await expect(page).toHaveURL(/\/workspace\/prompt-repo(?:\?.*)?$/)
    await expect(page.getByTestId('empty-state-create-prompt').or(page.getByTestId('sidebar-search'))).toBeVisible({
      timeout: 10000,
    })
  })

  test('should load alerting rules page', async ({ page }) => {
    await page.goto('/workspace/alerting')
    await page.waitForLoadState('networkidle')
    await expect(page).toHaveURL(/\/workspace\/alerting(?:\?.*)?$/)
    await expect(page.getByTestId('alerting-page')).toBeVisible()
    await expect(page.getByTestId('alerting-tabs')).toBeVisible()
    await expect(page.getByTestId('alerting-tab-rules')).toHaveAttribute('aria-current', 'page')
    await expect(page.getByTestId('alerting-create')).toBeVisible()
  })

  test('should load guardrails page', async ({ page }) => {
    await page.goto('/workspace/guardrails')
    await page.waitForLoadState('networkidle')
    await expect(page).toHaveURL(/\/workspace\/guardrails(?:\?.*)?$/)
  })

  test('should load audit-logs page', async ({ page }) => {
    await page.goto('/workspace/audit-logs')
    await page.waitForLoadState('networkidle')
    await expect(page).toHaveURL(/\/workspace\/audit-logs(?:\?.*)?$/)
  })

  test('should load cluster page', async ({ page }) => {
    await page.goto('/workspace/cluster')
    await page.waitForLoadState('networkidle')
    await expect(page).toHaveURL(/\/workspace\/cluster(?:\?.*)?$/)
  })

  test('should load custom-pricing page', async ({ page }) => {
    await page.goto('/workspace/custom-pricing')
    await page.waitForLoadState('networkidle')
    await expect(page).toHaveURL(/\/workspace\/custom-pricing(?:\?.*)?$/)
    await expect(page.getByTestId('model-settings-view')).toBeVisible()
  })

  test('should load scim page', async ({ page }) => {
    await page.goto('/workspace/scim')
    await page.waitForLoadState('networkidle')
    await expect(page).toHaveURL(/\/workspace\/scim(?:\?.*)?$/)
  })

  test('should load guardrails configuration page', async ({ page }) => {
    await page.goto('/workspace/guardrails/configuration')
    await page.waitForLoadState('networkidle')
    await expect(page).toHaveURL(/\/workspace\/guardrails\/configuration(?:\?.*)?$/)
  })

  test('should load guardrails providers page', async ({ page }) => {
    await page.goto('/workspace/guardrails/providers')
    await page.waitForLoadState('networkidle')
    await expect(page).toHaveURL(/\/workspace\/guardrails\/providers(?:\?.*)?$/)
  })
})
