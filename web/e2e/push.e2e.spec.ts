import { expect, test, type Page } from '@playwright/test'
import { authenticate } from './helpers'

// The bell's states for push to this device. The run's daemon has push off, and no test may
// reach a push service, so the daemon's answers and the browser's PushManager are stand-ins.
// What the daemon sends and stores is covered by its own tests.

test.use({ serviceWorkers: 'block' })

/** A service worker that keeps one subscription for the life of the page, as a browser would. */
async function fakePushManager(page: Page) {
  await page.addInitScript(() => {
    let current: object | null = null
    const subscription = {
      endpoint: 'https://push.example/e2e-device',
      getKey: (name: string) => new Uint8Array(name === 'auth' ? 16 : 65).buffer,
      unsubscribe: async () => {
        current = null
        return true
      },
    }
    const pushManager = {
      getSubscription: async () => current,
      subscribe: async () => (current = subscription),
    }
    // A headless browser says that notifications are blocked.
    Object.defineProperty(Notification, 'permission', { get: () => 'default' })
    Notification.requestPermission = async () => 'granted'
    Object.defineProperty(ServiceWorkerContainer.prototype, 'ready', { get: () => Promise.resolve({ pushManager }) })
  })
}

async function daemonAnswers(page: Page, alerts: object) {
  await page.route('**/api/healthz', (route) => route.fulfill({ json: { status: 'ok', alerts } }))
}

async function openBell(page: Page) {
  await authenticate(page)
  await page.getByRole('button', { name: /^Notifications/ }).filter({ visible: true }).first().click()
  const bell = page.getByRole('dialog')
  await expect(bell.getByText('Notifications', { exact: true })).toBeVisible()
  return bell
}

test('@small the bell says that push is off, and does not offer it', async ({ page }) => {
  await fakePushManager(page)
  const bell = await openBell(page)
  await expect(bell.getByText('Web push is turned off.')).toBeVisible()
  await expect(bell.getByRole('button', { name: /push notifications/ })).toBeDisabled()
})

test('the bell says why this page cannot subscribe', async ({ page }) => {
  await page.addInitScript(() => {
    delete (window as { PushManager?: unknown }).PushManager
  })
  await daemonAnswers(page, { browser: true, push: true })
  const bell = await openBell(page)
  await expect(bell.getByText('This browser cannot do web push.')).toBeVisible()
  await expect(bell.getByRole('button', { name: /push notifications/ })).toBeDisabled()
})

test('push is turned on and off for this device', async ({ page }) => {
  await fakePushManager(page)
  await daemonAnswers(page, { browser: true, push: true })
  const sent: { method: string; body: unknown }[] = []
  await page.route('**/api/push/key', (route) => route.fulfill({ json: { public_key: 'A'.repeat(87) } }))
  await page.route('**/api/push/subscription', (route) => {
    sent.push({ method: route.request().method(), body: route.request().postDataJSON() })
    return route.fulfill({ status: 204 })
  })
  const bell = await openBell(page)

  await bell.getByRole('button', { name: 'Enable push notifications' }).click()
  await expect(bell.getByText('Push enabled')).toBeVisible()
  await bell.getByRole('button', { name: 'Disable push notifications' }).click()
  await expect(bell.getByRole('button', { name: 'Enable push notifications' })).toBeVisible()

  expect(sent.map(({ method }) => method)).toEqual(['POST', 'DELETE'])
  expect(sent[0].body).toMatchObject({ endpoint: 'https://push.example/e2e-device' })
  expect(sent[1].body).toEqual({ endpoint: 'https://push.example/e2e-device' })
})
