import { test, expect, devices, type Page } from '@playwright/test'
import { authenticate, inTerminal, kill, launch, loadState } from './helpers'

// The Back button of the header, in a real browser: once on every page but the first one, clear of
// the content, and through the pages in the order they were visited without ever leaving the app.
// HELMYARD_E2E_SHOTS names a folder to keep a screenshot of every page in.

const phone = devices['iPhone 13']
const SHOTS = process.env.HELMYARD_E2E_SHOTS
const back = (page: Page) => page.getByRole('button', { name: 'Back', exact: true })
const path = (page: Page) => new URL(page.url()).pathname

for (const [device, use] of [
  ['desktop', { viewport: { width: 1280, height: 800 } }],
  ['phone', { viewport: phone.viewport, userAgent: phone.userAgent, isMobile: true, hasTouch: true }],
] as const) {
  test.describe(`Back on a ${device}`, () => {
    test.use(use)
    const shot = (page: Page, name: string) => (SHOTS ? page.screenshot({ path: `${SHOTS}/${device}-${name}.png` }) : undefined)

    test('stands once on every page, and leads from a deep link to its parent', async ({ page }) => {
      const { baseURL } = await authenticate(page)
      await expect(page.getByRole('button', { name: 'Notifications' })).toBeVisible()
      await expect(back(page)).toHaveCount(0)
      await shot(page, 'home')

      const session = await launch()
      await inTerminal(page, session)
      const pages: [name: string, link: string][] = [
        ['session', `/sessions/${session.id}`],
        ['session-missing', '/sessions/none-such'],
        ['not-found', '/none/such'],
      ]
      for (const [name, link] of pages) {
        await page.goto(baseURL + link)
        await expect(back(page), link).toHaveCount(1)
        if (name === 'session') await expect(page.locator('.xterm')).toBeVisible({ timeout: 15_000 })
        await page.waitForLoadState('networkidle')
        await expect(page.getByRole('button', { name: 'Back', exact: true }).filter({ visible: true }), link).toHaveCount(1)
        const box = (await back(page).boundingBox())!
        if (device === 'phone' && name === 'session') {
          // The app's header has made way for the terminal, and Back stands among its keys.
          await expect(back(page)).toBeInViewport({ ratio: 1 })
        } else {
          const content = (await page.locator('main').boundingBox())!
          expect(box.y + box.height, link).toBeLessThanOrEqual(content.y)
        }
        expect(await page.evaluate(() => document.documentElement.scrollWidth <= document.documentElement.clientWidth), link).toBe(true)
        if (device === 'phone') expect(Math.min(box.width, box.height), link).toBeGreaterThanOrEqual(44)
        await shot(page, name)
        await back(page).click()
        await expect.poll(() => path(page), link).toBe('/')
      }
      await kill(session.id)
    })

    test('retraces a visit of several pages', async ({ page }) => {
      const first = await launch('shell', 'back first')
      const second = await launch('shell', 'back second')
      await inTerminal(page, first, second)
      await authenticate(page)
      const nav = page.getByRole('navigation', { name: device === 'phone' ? 'Mobile primary' : 'Primary', exact: true })
      const open = async (id: string) => {
        await page.locator(`main [data-session="${id}"] a`).click()
        await expect(page.locator('.xterm')).toBeVisible({ timeout: 15_000 })
      }
      await open(first.id)
      // On a phone the app's navigation makes way for the terminal.
      if (device === 'phone') await back(page).click()
      else await nav.getByRole('link', { name: 'Sessions' }).click()
      await expect.poll(() => path(page)).toBe('/')
      // A # link within the page must not make Back forget the screens before it.
      await page.getByRole('link', { name: 'Skip to main content' }).focus()
      await page.keyboard.press('Enter')
      await expect(page.locator('main')).toBeFocused()
      await open(second.id)

      // A reload keeps the way back.
      await page.reload()
      await expect(page.locator('.xterm')).toBeVisible({ timeout: 15_000 })
      const before = device === 'phone' ? ['/'] : ['/', `/sessions/${first.id}`, '/']
      for (const address of before) {
        await back(page).click()
        await expect.poll(() => path(page)).toBe(address)
      }
      await expect(back(page)).toHaveCount(0)
      expect(page.url().startsWith(loadState().baseURL)).toBe(true)
      await kill(first.id)
      await kill(second.id)
    })
  })
}
