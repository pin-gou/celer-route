import { expect, test } from '../../core/fixtures/base.fixture'
import { ensureAdminSession } from '../../core/fixtures/member.fixture'

type ProviderKeyRow = {
  id: string
  name: string
  config_hash?: string
  value?: { value?: string; type?: string; ref?: string }
}

type ProviderKeysResponse = {
  keys?: ProviderKeyRow[]
}

type RotateResponse = {
  message?: string
  refresh_status?: string
  warnings?: string[]
  key?: ProviderKeyRow
}

test.describe('Provider credential rotation', () => {
  test.describe.configure({ mode: 'serial' })

  const provider = 'deepseek'
  const createdKeyIds: string[] = []

  test.afterEach(async ({ request }) => {
    await ensureAdminSession(request)
    for (const keyId of [...createdKeyIds]) {
      try {
        await request.delete(`/api/providers/${provider}/keys/${encodeURIComponent(keyId)}`)
      } catch {
        // best-effort cleanup
      }
    }
    createdKeyIds.length = 0
  })

  test('shows source/config-sync warnings and rotates a provider key in place', async ({ page, request }) => {
    await ensureAdminSession(request)

    const listKeys = async (): Promise<ProviderKeyRow[]> => {
      const res = await request.get(`/api/providers/${provider}/keys`)
      expect(res.status()).toBe(200)
      const body = (await res.json()) as ProviderKeysResponse
      return body.keys ?? []
    }

    const seededKeys = await listKeys()
    const seededKey = seededKeys[0]
    expect(seededKey, 'expected a seeded fixture provider key').toBeTruthy()

    await page.goto(`/workspace/providers/${provider}?tab=keys`)
    await expect(page.getByTestId('providers2-keys-tab')).toBeVisible({ timeout: 15000 })

    // 1) Opening rotation on a fixture key surfaces credential source and
    //    consequences (and ConfigSyncAlert when the key carries config_hash)
    //    without mutating the seeded key.
    await page.getByTestId(`provider-key-rotate-${seededKey.id}`).click()
    await expect(page.getByTestId('provider-key-rotate-dialog')).toBeVisible()
    await expect(page.getByTestId('provider-key-rotate-source')).toBeVisible()
    await expect(page.getByTestId('provider-key-rotate-warning')).toContainText(/old credential|旧凭证/i)
    await expect(page.getByTestId('provider-key-rotate-warning')).toContainText(/storage|存储/i)
    if (seededKey.config_hash) {
      await expect(page.getByTestId('provider-key-rotate-config-sync')).toBeVisible()
    }
    await page.getByTestId('provider-key-rotate-cancel').click()
    await expect(page.getByTestId('provider-key-rotate-dialog')).not.toBeVisible()

    // 2) Create a disposable key for the actual rotation round-trip.
    const keyName = `e2e-rotate-${Date.now()}`
    const initialValue = `sk-e2e-rotate-initial-${Date.now()}`
    const createRes = await request.post(`/api/providers/${provider}/keys`, {
      data: {
        name: keyName,
        value: initialValue,
        models: ['*'],
        weight: 1,
      },
    })
    expect(createRes.status()).toBe(200)
    const created = (await createRes.json()) as ProviderKeyRow
    expect(created.id).toBeTruthy()
    const keyId = created.id
    createdKeyIds.push(keyId)

    await page.reload()
    await expect(page.getByTestId('providers2-keys-tab')).toBeVisible({ timeout: 15000 })

    const rotateBtn = page.getByTestId(`provider-key-rotate-${keyId}`)
    await expect(rotateBtn).toBeVisible({ timeout: 15000 })
    await rotateBtn.click()
    await expect(page.getByTestId('provider-key-rotate-dialog')).toBeVisible()
    await expect(page.getByTestId('provider-key-rotate-source')).toContainText(/plain|明文/i)

    const input = page.getByTestId('provider-key-rotate-input')
    const confirm = page.getByTestId('provider-key-rotate-confirm')
    await expect(confirm).toBeDisabled()

    // Same-value rejection is localized inside the dialog.
    await input.fill(initialValue)
    await expect(confirm).toBeEnabled()
    const [sameValueResponse] = await Promise.all([
      page.waitForResponse(
        (r) => r.url().includes(`/api/providers/${provider}/keys/${keyId}/rotate`) && r.request().method() === 'POST'
      ),
      confirm.click(),
    ])
    expect(sameValueResponse.status()).toBe(400)
    await expect(page.getByTestId('provider-key-rotate-error')).toBeVisible()
    await expect(page.getByTestId('provider-key-rotate-error')).toContainText(
      /must differ|不能与当前凭证相同|different/i
    )
    // The raw English backend sentence must not leak through the localized UI.
    await expect(page.getByTestId('provider-key-rotate-error')).not.toContainText(/new value must differ from the current credential/i)

    // A fresh credential rotates in place.
    const rotatedValue = `sk-e2e-rotate-new-${Date.now()}`
    await input.fill(rotatedValue)
    const [rotateResponse] = await Promise.all([
      page.waitForResponse(
        (r) => r.url().includes(`/api/providers/${provider}/keys/${keyId}/rotate`) && r.request().method() === 'POST'
      ),
      confirm.click(),
    ])
    expect(rotateResponse.status()).toBe(200)
    const rotateBody = (await rotateResponse.json()) as RotateResponse
    expect(['refreshed', 'failed', 'skipped']).toContain(rotateBody.refresh_status)
    if (rotateBody.refresh_status === 'failed') {
      expect((rotateBody.warnings ?? []).length).toBeGreaterThan(0)
    }

    await expect(page.getByTestId('provider-key-rotate-dialog')).not.toBeVisible({ timeout: 10000 })

    // Key identity is preserved after rotation.
    const afterKeys = await listKeys()
    const rotatedKey = afterKeys.find((key) => key.name === keyName)
    expect(rotatedKey).toBeTruthy()
    expect(rotatedKey!.id).toBe(keyId)
    expect(rotatedKey!.value?.value).not.toBe(rotatedValue)

    // The row remains visible in the Keys tab under the same name.
    await expect(page.getByTestId(`provider-key-rotate-${keyId}`)).toBeVisible()
    await expect(page.getByTestId('providers2-keys-tab')).toContainText(keyName)
  })
})
