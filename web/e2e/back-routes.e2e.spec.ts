import { devices, expect, test, type Page } from '@playwright/test'
import { openSessionList, authenticate, inTerminal, kill, launch, loadState, loginCode } from './helpers'

// The Back of an Android phone, from every page: to where the user came from, else to the page
// above, and out of the app from the home page only. Chromium hands the close request of Escape to
// the same CloseWatcher that the Back of Android goes to.

test.use({ userAgent: devices['Pixel 7'].userAgent })

const path = (page: Page) => new URL(page.url()).pathname
const HOME = '/'

/** Whether Back is the app's to handle. Where it is not, Android leaves. */
async function systemBack(page: Page) {
  await page.keyboard.press('Escape')
  await page.waitForTimeout(300)
}

async function ready(page: Page) {
  await expect(page.locator('main')).toBeVisible()
  // A redirect, and the page's own answers.
  await page.waitForTimeout(700)
}

/** Every page, and the pages above it up to the home page. */
const ROUTES: [address: string, above: string[]][] = [
  ['/history', [HOME]],
  ['/history?q=back&page=2', [HOME]],
  ['/?q=back', [HOME]], // an old address of the history
  ['/tasks', [HOME]],
  ['/editor', [HOME]],
  ['/settings', [HOME]],
  ['/settings/general', ['/settings', HOME]],
  ['/settings/agents', ['/settings', HOME]],
  ['/settings/hooks', ['/settings', HOME]],
  ['/settings/file', ['/settings', HOME]],
  ['/settings/nonsense', [HOME]], // redirects to /settings
  ['/setup', [HOME]],
  ['/sessions', [HOME]],
  ['/sessions/none-such', [HOME]],
  ['/sessions/SHELL', [HOME]],
  ['/sessions/CHAT?view=chat', [HOME]],
  ['/none/such', [HOME]],
]

test('a page that was opened by its address goes up, page by page, to the home page', async ({ page }) => {
  test.setTimeout(240_000)
  const shell = await launch('shell', 'back shell')
  const chat = await launch('claude-talk', 'back chat')
  await inTerminal(page, shell)
  const { baseURL } = loadState()
  for (const [address, above] of ROUTES) {
    await test.step(address, async () => {
      // A new tab has no history behind it, as an app that an alert or a shortcut starts.
      const tab = await page.context().newPage()
      await tab.addInitScript((id) => localStorage.setItem('sessionbay-session-views', JSON.stringify([[id, 'terminal']])), shell.id)
      await tab.goto(baseURL + address.replace('SHELL', shell.id).replace('CHAT', chat.id))
      await ready(tab)
      for (const parent of above) {
        await systemBack(tab)
        await expect.poll(() => path(tab), `${address} up to ${parent}`).toBe(parent)
        await ready(tab)
      }
      // Nothing takes the Back of the home page.
      const before = await tab.evaluate(() => [location.href, history.length])
      await systemBack(tab)
      expect(await tab.evaluate(() => [location.href, history.length]), `${address}, at home`).toEqual(before)
      await tab.close()
    })
  }
  await kill(shell.id)
  await kill(chat.id)
})

test('Back goes to where the user came from, also after a page that no tap opened', async ({ page }) => {
  const session = await launch('claude-talk', 'back from')
  await authenticate(page)
  const chat = `/sessions/${session.id}`
  const nav = page.getByRole('navigation', { name: 'Mobile primary' })
  await nav.getByRole('link', { name: 'Settings' }).tap()
  await page.getByRole('link', { name: /^Agents/ }).first().tap()
  await expect.poll(() => path(page)).toBe('/settings/agents')
  await nav.getByRole('link', { name: 'Overview' }).tap()
  await openSessionList(page)
  await page.getByRole('link', { name: 'Session history' }).tap()
  await expect.poll(() => path(page)).toBe('/history')
  for (const to of ['/sessions', HOME, '/settings/agents', '/settings', HOME]) {
    await systemBack(page)
    await expect.poll(() => path(page)).toBe(to)
  }

  // As an alert does that is tapped while the app is open.
  await openSessionList(page)
  await page.locator(`main [data-session="${session.id}"] a`).tap()
  await expect.poll(() => path(page)).toBe(chat)
  await page.evaluate(() => navigator.serviceWorker.ready)
  await page.evaluate(() => navigator.serviceWorker.dispatchEvent(new MessageEvent('message', { data: { type: 'OPEN', url: '/history' } })))
  await expect.poll(() => path(page)).toBe('/history')
  await systemBack(page)
  await expect.poll(() => path(page)).toBe(chat)

  // A reload, as after an update, keeps the way back.
  await page.reload()
  await ready(page)
  await systemBack(page)
  await expect.poll(() => path(page)).toBe('/sessions')
  await systemBack(page)
  await expect.poll(() => path(page)).toBe(HOME)
  await kill(session.id)
})

test('after logging in, Back goes up from the page that asked for the login', async ({ browser }) => {
  const { baseURL } = loadState()
  const context = await browser.newContext({ ...devices['Pixel 7'], storageState: { cookies: [], origins: [] } })
  const page = await context.newPage()
  await page.goto(`${baseURL}/settings/general`)
  await expect.poll(() => path(page)).toBe('/login')
  await page.getByLabel('Login code').fill(loginCode().code)
  await page.getByRole('button', { name: 'Log in' }).tap()
  await expect.poll(() => path(page)).toBe('/settings/general')
  await ready(page)
  for (const to of ['/settings', HOME]) {
    await systemBack(page)
    await expect.poll(() => path(page)).toBe(to)
  }
  await context.close()
})
