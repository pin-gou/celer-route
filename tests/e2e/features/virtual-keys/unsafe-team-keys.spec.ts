import { execFileSync } from 'child_process'
import { existsSync } from 'fs'
import { resolve } from 'path'
import { expect, test } from '../../core/fixtures/base.fixture'
import { cleanupMemberFixtures, createTeam, ensureAdminSession } from '../../core/fixtures/member.fixture'

const REPO_ROOT = resolve(__dirname, '../../../..')
const LOCAL_CONFIG_DB = resolve(REPO_ROOT, '.pg/hooks/local/data/config.db')

type ProviderKeysResponse = { keys?: { id: string; name: string; provider?: string }[] }

function markProviderConfigAllowAllKeys(vkId: string): void {
  if (!existsSync(LOCAL_CONFIG_DB)) {
    throw new Error(`local config.db not found at ${LOCAL_CONFIG_DB}; unsafe-team-keys E2E requires the local prepare_env database`)
  }
  const script = `
import sqlite3, sys
db_path, vk_id = sys.argv[1], sys.argv[2]
conn = sqlite3.connect(db_path, timeout=15)
try:
    cur = conn.execute(
        "UPDATE governance_virtual_key_provider_configs SET allow_all_keys = 1 WHERE virtual_key_id = ?",
        (vk_id,),
    )
    if cur.rowcount < 1:
        raise SystemExit("no provider_config row updated for vk " + vk_id)
    conn.commit()
finally:
    conn.close()
`
  execFileSync('python3', ['-c', script, LOCAL_CONFIG_DB, vkId], { stdio: 'pipe' })
}

test.describe('Unsafe team keys remediation', () => {
  test.describe.configure({ mode: 'serial' })

  test('banner deep-links to edit sheet, warnings render, and explicit key selection resolves the risk', async ({
    page,
    request,
  }) => {
    await ensureAdminSession(request)

    const team = await createTeam(request, `E2E Unsafe Team ${Date.now()}`)
    let vkId: string | undefined
    try {
      const keysRes = await request.get('/api/providers/deepseek/keys')
      const keysBody = (await keysRes.json()) as ProviderKeysResponse
      const providerKey = keysBody.keys?.[0]
      expect(providerKey, 'expected a seeded deepseek provider key').toBeTruthy()

      const vkName = `E2E Unsafe VK ${Date.now()}`
      const createVkRes = await request.post('/api/governance/virtual-keys', {
        data: {
          name: vkName,
          team_id: team.id,
          provider_configs: [
            {
              provider: 'deepseek',
              allowed_models: ['*'],
              key_ids: [providerKey!.id],
            },
          ],
        },
      })
      expect([200, 201]).toContain(createVkRes.status())
      const createVkBody = (await createVkRes.json()) as { virtual_key: { id: string } }
      vkId = createVkBody.virtual_key.id

      // Simulate a legacy row created before team-owned allow_all_keys was forbidden.
      markProviderConfigAllowAllKeys(vkId)

      // Unsafe audit endpoint now reports the row with the remediation note.
      const unsafeRes = await request.get(`/api/governance/virtual-keys/unsafe-team-keys?team_id=${encodeURIComponent(team.id)}`)
      expect(unsafeRes.status()).toBe(200)
      const unsafeBody = (await unsafeRes.json()) as {
        virtual_keys: { virtual_key_id: string; affected_providers: string[] }[]
        total_count: number
        note: string
      }
      expect(unsafeBody.virtual_keys.some((row) => row.virtual_key_id === vkId)).toBe(true)
      expect(unsafeBody.note).toContain('read-only')

      // 1) Banner shows the unsafe row and opens the EDIT sheet directly.
      await page.goto('/workspace/config/api-keys')
      const banner = page.getByTestId('unsafe-team-keys-banner')
      await expect(banner).toBeVisible({ timeout: 15000 })
      await expect(banner).toContainText(/allow all provider keys|允许使用全部 provider 密钥/i)
      const rowLink = page.getByTestId(`unsafe-team-keys-link-${vkId}`)
      await expect(page.getByTestId(`unsafe-team-keys-row-${vkId}`)).toBeVisible()
      await expect(page.getByTestId('unsafe-team-keys-remediation')).toContainText(/bulk|批量/i)

      await rowLink.click()
      await expect(page).toHaveURL(new RegExp(`selected_vk=${vkId}`))
      await expect(page).toHaveURL(/edit=1/)
      await expect(page.getByTestId('vk-sheet-content')).toBeVisible({ timeout: 10000 })
      await expect(page.getByTestId('vk-name-input')).toHaveValue(vkName)
      await expect(page.getByTestId('vk-team-keys-hint')).toBeVisible()

      // 2) Detail sheet shows warning badge + edit entry (not the green success badge).
      await page.goto(`/workspace/config/api-keys?selected_vk=${encodeURIComponent(vkId)}`)
      await expect(page.getByTestId('vk-detail-allow-all-keys-unsafe')).toBeVisible({ timeout: 10000 })
      await expect(page.getByTestId('vk-detail-edit')).toBeVisible()
      await expect(page.getByTestId('vk-detail-allow-all-keys-unsafe')).toContainText(/Unsafe|不安全/i)

      // 3) Team detail shared-keys section shows the read-only risk notice.
      await page.goto(`/workspace/governance/teams/${encodeURIComponent(team.id)}?tab=shared-keys`)
      await expect(page.getByTestId('team-shared-keys')).toBeVisible({ timeout: 15000 })
      await expect(page.getByTestId('team-shared-keys-unsafe-notice')).toBeVisible()
      await expect(page.getByTestId(`team-shared-keys-unsafe-link-${vkId}`)).toBeVisible()

      // 4) Complete explicit remediation from the banner edit deep-link.
      await page.goto(`/workspace/config/api-keys?selected_vk=${encodeURIComponent(vkId)}&edit=1`)
      await expect(page.getByTestId('vk-sheet-content')).toBeVisible({ timeout: 10000 })
      await expect(page.getByTestId('vk-name-input')).toHaveValue(vkName)

      // Expand provider config card → access section → remove wildcard → pick explicit key.
      const sheet = page.getByTestId('vk-sheet-content')
      await sheet.locator('[role="button"]').filter({ hasText: 'DeepSeek' }).first().click()
      await sheet.getByRole('button', { name: /Access & rate limits/i }).click()
      const removeWildcard = page.getByRole('button', { name: /Remove Allow All Keys/i })
      await expect(removeWildcard).toBeVisible()
      await removeWildcard.click()

      // Open the provider keys multi-select and choose the seeded key.
      const providerKeysCombobox = sheet.locator('.multiselect-control input').first()
      await providerKeysCombobox.click()
      await providerKeysCombobox.fill(providerKey!.name)
      await page
        .getByRole('option')
        .filter({ hasText: new RegExp(providerKey!.name, 'i') })
        .first()
        .click()

      const saveBtn = page.getByTestId('vk-save-btn')
      await expect(saveBtn).toBeEnabled({ timeout: 10000 })
      await saveBtn.click()
      await expect(page.getByTestId('vk-sheet-content')).not.toBeVisible({ timeout: 10000 })

      // Risk row is gone from the audit endpoint.
      const afterRes = await request.get(`/api/governance/virtual-keys/unsafe-team-keys?team_id=${encodeURIComponent(team.id)}`)
      const afterBody = (await afterRes.json()) as { virtual_keys: { virtual_key_id: string }[] }
      expect(afterBody.virtual_keys.some((row) => row.virtual_key_id === vkId)).toBe(false)

      await page.goto('/workspace/config/api-keys')
      await expect(page.getByTestId(`unsafe-team-keys-row-${vkId}`)).toHaveCount(0)
    } finally {
      await cleanupMemberFixtures(request, {
        teamIds: [team.id],
        extraVirtualKeyIds: vkId ? [vkId] : [],
      })
    }
  })
})
