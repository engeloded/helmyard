import { test, expect, type Page } from '@playwright/test'
import { authenticate, layersGone, loadState } from './helpers'
import { inPane, pick, sidebar } from './tabs'

// Synthetic catalog versions exercise the UI only. The production Chromium and DevTools
// pair is pinned by the daemon and is never downloaded or modified here.
const older = '158.0.9.200'
const offered = '158.0.10.1'
const next = '159.0.1.2'
const installed = { supported: true, installed: true, usable: true, version: older, offered }
const dialog = (page: Page) => page.getByRole('alertdialog', { name: /^Chromium .* is available$/ })
const update = (page: Page) => dialog(page).getByRole('button', { name: 'Update Chromium', exact: true })
const editorProgress = (page: Page) => page.getByRole('listitem').filter({ hasText: 'Updating VS Code to 2.0.0…' })
const editorFinished = (page: Page) => page.getByRole('listitem').filter({ hasText: 'VS Code was updated to 2.0.0' })

async function mockEditorUpdate(page: Page, isRunning: () => boolean) {
  await page.route('**/api/healthz', async (route) => {
    const response = await route.fetch()
    const running = isRunning()
    await route.fulfill({
      json: {
        ...await response.json(),
        editor_update: {
          current: running ? '1.0.0' : '2.0.0',
          job: { version: '2.0.0', running, started_at: '2026-01-01T00:00:00Z', steps: ['Downloading'] },
        },
      },
    })
  })
}

test.use({ serviceWorkers: 'block' })

test('offers one Chromium update across the window and Settings pane, and remembers Later per version', async ({ page }) => {
  let runtime = { ...installed, offered: older }
  await page.route('**/api/browser/runtime', (route) => route.fulfill({ json: runtime }))
  await authenticate(page)
  await expect(sidebar(page).getByRole('link', { name: 'Browser', exact: true })).toBeVisible()
  await page.keyboard.press('Alt+Shift+KeyD')
  await pick(page, 'Settings')
  const settings = inPane(page, 'Settings')
  await settings.getByRole('link', { name: 'General', exact: true }).click()
  await expect(settings.getByRole('heading', { name: 'Chromium for Browser' })).toBeVisible()
  const previousFocus = sidebar(page).getByRole('button', { name: 'Search or start anything' })
  await previousFocus.focus()
  runtime = installed

  await expect(update(page)).toHaveCount(1)
  await expect(settings.getByRole('button', { name: `Update Chromium ${offered}`, includeHidden: true })).toBeVisible()
  await expect(settings.getByRole('alertdialog', { name: /^Chromium .* is available$/, includeHidden: true })).toHaveCount(0)
  await dialog(page).getByRole('button', { name: 'Later', exact: true }).click()
  await expect(previousFocus).toBeFocused()
  await layersGone(page)
  await page.reload()
  await expect(settings.getByRole('button', { name: `Update Chromium ${offered}` })).toBeVisible()
  await expect(update(page)).toHaveCount(0)

  await previousFocus.focus()
  runtime = { ...installed, offered: next }
  await expect(page.getByText(`Chromium ${next} is available`, { exact: true })).toBeVisible()
  await expect(update(page)).toHaveCount(1)
  await page.keyboard.press('Escape')
  await expect(previousFocus).toBeFocused()
  await expect(dialog(page)).toHaveCount(0)
  await layersGone(page)
  await page.reload()
  await expect(settings.getByRole('button', { name: `Update Chromium ${next}` })).toBeVisible()
  await expect(dialog(page)).toHaveCount(0)

  runtime = installed
  await page.reload()
  await expect(settings.getByRole('button', { name: `Update Chromium ${offered}` })).toBeVisible()
  await expect(update(page)).toHaveCount(0)
})

test('waits for the Editor job after its progress toast is dismissed', async ({ page }) => {
  let editorRunning = true
  await mockEditorUpdate(page, () => editorRunning)
  await page.route('**/api/browser/runtime', (route) => route.fulfill({ json: installed }))
  await authenticate(page)
  await expect(editorProgress(page)).toBeVisible()
  await expect(sidebar(page).getByRole('link', { name: 'Browser', exact: true })).toBeVisible()

  await editorProgress(page).getByRole('button', { name: 'Dismiss', exact: true }).click()
  await expect(editorProgress(page)).toHaveCount(0)
  await expect(dialog(page)).toHaveCount(0)

  editorRunning = false
  await editorFinished(page).getByRole('button', { name: 'Dismiss', exact: true }).click()
  await expect(dialog(page)).toBeVisible()
})

test('defers to an update started in a Settings pane even before the window can poll', async ({ page }) => {
  let editorRunning = true
  let firstWindowStatus = true
  let releasePoll!: () => void
  const pollHeld = new Promise<void>((release) => { releasePoll = release })
  await mockEditorUpdate(page, () => editorRunning)
  await page.route('**/api/browser/runtime', async (route) => {
    if (route.request().frame() === page.mainFrame()) {
      if (!firstWindowStatus) {
        await pollHeld
        return route.abort()
      }
      firstWindowStatus = false
      await expect(editorProgress(page)).toBeVisible()
    }
    return route.fulfill({ json: installed })
  })
  let releaseRequest!: () => void
  const requestHeld = new Promise<void>((release) => { releaseRequest = release })
  await page.route('**/api/browser/runtime/install', async (route) => {
    expect(route.request().postDataJSON()).toEqual({ version: offered })
    await requestHeld
    await route.fulfill({ status: 202, json: { ...installed, job: { running: true, action: 'install' } } })
  })
  try {
    await authenticate(page)
    await expect(sidebar(page).getByRole('link', { name: 'Browser', exact: true })).toBeVisible()
    await page.keyboard.press('Alt+Shift+KeyD')
    await pick(page, 'Settings')
    const settings = inPane(page, 'Settings')
    await settings.getByRole('link', { name: 'General', exact: true }).click()
    const settingsUpdate = settings.getByRole('button', { name: `Update Chromium ${offered}` })
    await settingsUpdate.click()
    await expect(settingsUpdate).toBeDisabled()

    // Hold the pane's POST open and prevent any follow-up runtime poll from
    // telling the window what changed. Finish the Editor job and dismiss its
    // completion toast so only the pane's pending request defers the dialog.
    editorRunning = false
    await editorFinished(page).getByRole('button', { name: 'Dismiss', exact: true }).click()
    await expect(editorFinished(page)).toHaveCount(0)
    await expect(dialog(page)).toHaveCount(0)
  } finally {
    releaseRequest()
    releasePoll()
  }
})

for (const outcome of ['success', 'job failure', 'request failure'] as const) {
  test(`reports Chromium update ${outcome} after explicit confirmation`, async ({ page }) => {
    let runtime: typeof installed & { job?: { running: boolean; action: string; error?: string } } = installed
    const posted: unknown[] = []
    await page.route('**/api/browser/runtime', (route) => route.fulfill({ json: runtime }))
    await page.route('**/api/browser/runtime/install', (route) => {
      posted.push(route.request().postDataJSON())
      if (outcome === 'request failure') {
        return route.fulfill({ status: 409, json: { error: 'The available Chromium version changed. Check Settings again.' } })
      }
      runtime = { ...runtime, job: { running: true, action: 'install' } }
      return route.fulfill({ status: 202, json: runtime })
    })
    await page.goto(loadState().baseURL)
    await expect(dialog(page)).toBeVisible()
    expect(posted).toEqual([])
    await update(page).click()
    if (outcome !== 'request failure') {
      await expect(page.getByText(`Updating Chromium to ${offered}…`, { exact: true })).toBeVisible()
      runtime = outcome === 'success'
        ? { ...installed, version: offered, job: { running: false, action: 'install' } }
        : { ...installed, job: { running: false, action: 'install', error: 'The fixture Chromium probe failed.' } }
    }
    expect(posted).toEqual([{ version: offered }])
    if (outcome === 'success') {
      await expect(page.getByText(`Chromium was updated to ${offered}`, { exact: true })).toBeVisible()
    } else {
      await expect(page.getByText(`Chromium was not updated to ${offered}`, { exact: true })).toBeVisible()
      await expect(page.getByText(outcome === 'job failure'
        ? 'The fixture Chromium probe failed.'
        : 'The available Chromium version changed. Check Settings again.', { exact: true })).toBeVisible()
      await expect(sidebar(page).getByRole('link', { name: 'Browser', exact: true })).toBeVisible()
      await layersGone(page)
      await page.goto(loadState().baseURL + '/settings/general')
      await expect(page.getByRole('button', { name: `Update Chromium ${offered}` })).toBeEnabled()
      await expect(update(page)).toHaveCount(0)
    }
  })
}

const gated = [
  ['absent', { ...installed, installed: false, usable: false, version: undefined }, `Install Chromium ${offered}`],
  ['current pair needs repair', { ...installed, usable: false, version: offered }, `Repair Chromium ${offered}`],
  ['newer', { ...installed, version: next }, `Update Chromium ${offered}`],
  ['updating', { ...installed, job: { running: true, action: 'install' } }, `Update Chromium ${offered}`],
] as const

for (const [state, runtime, settingsAction] of gated) {
  test(`leaves Chromium management in Settings when the runtime is ${state}`, async ({ page }) => {
    await page.route('**/api/browser/runtime', (route) => route.fulfill({ json: runtime }))
    await page.goto(loadState().baseURL + '/settings/general')
    await expect(page.getByRole('button', { name: settingsAction })).toBeVisible()
    await expect(update(page)).toHaveCount(0)
  })
}

test.describe('on a phone', () => {
  test.use({ viewport: { width: 390, height: 844 }, isMobile: true, hasTouch: true })

  test('keeps a newer Chromium offer in Settings', async ({ page }) => {
    await page.route('**/api/browser/runtime', (route) => route.fulfill({ json: installed }))
    await page.goto(loadState().baseURL + '/settings/general')
    await expect(page.getByRole('button', { name: `Update Chromium ${offered}` })).toBeVisible()
    await expect(update(page)).toHaveCount(0)
  })
})
