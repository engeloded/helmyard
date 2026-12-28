import { expect, test, type Locator, type Page } from '@playwright/test'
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

const enableIn = (place: Locator) => place.getByRole('button', { name: 'Enable push notifications' })

test('@small the bell says nothing of push while it is off', async ({ page }) => {
  await fakePushManager(page)
  const bell = await openBell(page)
  // This browser's own login is there, so the list has come.
  await expect(bell.getByText('A new device logged in').first()).toBeVisible()
  await expect(bell.getByText(/push/i)).toBeHidden()
})

test('the bell leads to the settings when notifications are blocked', async ({ page }) => {
  await fakePushManager(page)
  await page.addInitScript(() => {
    Object.defineProperty(Notification, 'permission', { get: () => 'denied' })
  })
  await daemonAnswers(page, { browser: true, push: true })
  const bell = await openBell(page)
  await expect(bell.getByText('Notifications are blocked for this site.')).toBeVisible()
  await bell.getByRole('link', { name: 'Fix in Settings' }).click()
  await expect(page).toHaveURL(/\/settings\/notifications$/)
  await expect(bell).toBeHidden()
})

test('push is turned on from the bell and off in the settings', async ({ page }) => {
  await fakePushManager(page)
  await daemonAnswers(page, { browser: true, push: true })
  const sent: { method: string; body: unknown }[] = []
  await page.route('**/api/push/key', (route) => route.fulfill({ json: { public_key: 'A'.repeat(87) } }))
  await page.route('**/api/push/subscription', (route) => {
    sent.push({ method: route.request().method(), body: route.request().postDataJSON() })
    return route.fulfill({ status: 204 })
  })
  const bell = await openBell(page)

  await enableIn(bell).click()
  await expect(enableIn(bell)).toBeHidden()
  await expect(bell.getByText(/push/i)).toBeHidden()

  // Within the app, so that the stand-in keeps its subscription.
  await page.evaluate(() => {
    history.pushState({}, '', '/settings/notifications')
    dispatchEvent(new PopStateEvent('popstate'))
  })
  await page.getByRole('button', { name: 'Disable push notifications' }).click()
  await expect(enableIn(page.locator('main'))).toBeVisible()

  expect(sent.map(({ method }) => method)).toContain('DELETE')
  expect(sent[0].body).toMatchObject({ endpoint: 'https://push.example/e2e-device' })
  expect(sent.at(-1)?.body).toEqual({ endpoint: 'https://push.example/e2e-device' })
})
