import { test, expect, devices, type Page } from '@playwright/test'
import { openSessionList, authenticate, inTerminal, kill, launch, loadState } from './helpers'

// The way out of a session on both screens, with browser history scoped to the app.
// SESSIONBAY_E2E_SHOTS names a folder to keep a screenshot of every page in.

const phone = devices['iPhone 13']
const SHOTS = process.env.SESSIONBAY_E2E_SHOTS
const back = (page: Page) => page.getByRole('button', { name: 'Back', exact: true })
const path = (page: Page) => new URL(page.url()).pathname

for (const [device, use] of [
  ['desktop', { viewport: { width: 1280, height: 800 } }],
  ['phone', { viewport: phone.viewport, userAgent: phone.userAgent, isMobile: true, hasTouch: true }],
] as const) {
  test.describe(`Back on a ${device}`, () => {
    test.use(use)
    const shot = (page: Page, name: string) => (SHOTS ? page.screenshot({ path: `${SHOTS}/${device}-${name}.png` }) : undefined)

    test('is available in a session, and goes to the list from a deep link', async ({ page }) => {
      const { baseURL } = await authenticate(page)
      await expect(page.getByRole('button', { name: 'Notifications' })).toBeVisible()
      await expect(back(page)).toHaveCount(0)
      await shot(page, 'overview')

      const session = await launch()
      await inTerminal(page, session)
      await page.goto(baseURL + `/sessions/${session.id}`)
      await expect(page.locator('.xterm')).toBeVisible({ timeout: 15_000 })
      const leave = device === 'phone' ? page.getByRole('button', { name: /^All sessions/ }) : back(page)
      await expect(leave).toBeInViewport({ ratio: 1 })
      expect(await page.evaluate(() => document.documentElement.scrollWidth <= document.documentElement.clientWidth)).toBe(true)
      const box = (await leave.boundingBox())!
      if (device === 'phone') expect(Math.min(box.width, box.height)).toBeGreaterThanOrEqual(44)
      await shot(page, 'session')
      await leave.click()
      await expect.poll(() => path(page)).toBe(device === 'phone' ? '/sessions' : '/')
      await kill(session.id)
    })

    test('returns from Overview directly to the session', async ({ page }) => {
      const session = await launch('shell', 'back from overview')
      try {
        await inTerminal(page, session)
        await authenticate(page)
        await page.goto(loadState().baseURL + `/sessions/${session.id}`)
        await expect(page.locator('.xterm')).toBeVisible()
        if (device === 'phone') {
          await page.getByRole('button', { name: 'Session actions', exact: true }).tap()
          await page.getByRole('navigation', { name: 'Leave this session' }).getByRole('link', { name: 'Overview' }).tap()
        } else {
          await page.getByRole('navigation', { name: 'Primary', exact: true }).getByRole('link', { name: 'Overview' }).click()
        }
        await expect.poll(() => path(page)).toBe('/')
        if (device === 'desktop') {
          await expect(page.getByRole('complementary', { name: 'Sidebar' }).getByRole('button', { name: 'Back', exact: true })).toHaveCount(0)
          await expect(page.locator('[data-pane-bar]').getByRole('button', { name: 'Back', exact: true })).toBeInViewport()
        }
        await back(page).click()
        await expect.poll(() => path(page)).toBe(`/sessions/${session.id}`)
        await expect(page.locator('.xterm')).toBeVisible()
        if (device === 'desktop') await expect(page.locator('main').getByRole('button', { name: 'Back', exact: true })).toBeInViewport()
        await expect(back(page)).toBeInViewport({ ratio: 1 })
        await back(page).click()
        await expect.poll(() => path(page)).toBe('/')
      } finally {
        await kill(session.id)
      }
    })

    test('retraces a visit of several pages', async ({ page }) => {
      const first = await launch('shell', 'back first')
      const second = await launch('shell', 'back second')
      await inTerminal(page, first, second)
      await authenticate(page)
      const nav = page.getByRole('navigation', { name: device === 'phone' ? 'Mobile primary' : 'Primary', exact: true })
      const open = async (id: string) => {
        if (device === 'phone') {
          await openSessionList(page)
          await page.locator(`main [data-session="${id}"] a`).click()
        } else {
          await page.locator(`[data-sidebar] a[data-item="${id}"]`).click()
        }
        await expect(page.locator('.xterm')).toBeVisible({ timeout: 15_000 })
      }
      await open(first.id)
      if (device === 'phone') await page.getByRole('button', { name: /^All sessions/ }).tap()
      await nav.getByRole('link', { name: 'Overview' }).click()
      await expect.poll(() => path(page)).toBe('/')
      // A # link within the page must not make Back forget the screens before it.
      await page.getByRole('link', { name: 'Skip to main content' }).focus()
      await page.keyboard.press('Enter')
      await expect(page.locator('main')).toBeFocused()
      await open(second.id)

      // A reload keeps the way back.
      await page.reload()
      await expect(page.locator('.xterm')).toBeVisible({ timeout: 15_000 })
      if (device === 'phone') {
        await page.getByRole('button', { name: /^All sessions/ }).tap()
        await expect.poll(() => path(page)).toBe('/sessions')
        await back(page).click()
        await expect.poll(() => path(page)).toBe('/')
      } else {
        await back(page).click()
        await expect.poll(() => path(page)).toBe('/')
        await back(page).click()
        await expect.poll(() => path(page)).toBe(`/sessions/${first.id}`)
        await back(page).click()
        await expect.poll(() => path(page)).toBe('/')
      }
      // On a phone, Overview now has a separate Sessions destination in its history.
      if (device === 'phone') await expect(back(page)).toBeVisible()
      else await expect(back(page)).toHaveCount(0)
      expect(page.url().startsWith(loadState().baseURL)).toBe(true)
      await kill(first.id)
      await kill(second.id)
    })
  })
}
