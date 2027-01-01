import { test, expect, type Page } from '@playwright/test'
import { setTheme } from './chat-talk'
import { daemonApi, inTerminal, kill, launch, loadState, type SessionRow } from './helpers'
import { panes, paneOf, picker, tabs } from './tabs'

// The keys of the app, and the page of the settings that gives commands others. In an ordinary tab, and
// with stand-ins for a Mac and for the installed app.

let harbour: SessionRow
test.beforeAll(async () => {
  harbour = await launch('shell', 'Keys harbour')
})
test.afterAll(async () => {
  await kill(harbour.id)
})
// The keys are the daemon's, and other specs expect the first ones.
test.afterEach(async () => {
  for (const keyboard of ['mac', 'other']) await daemonApi().patch('/shortcuts', { keyboard, reset: true })
})

const url = (path: string) => `${loadState().baseURL}${path}`
const row = (page: Page, title: string) => page.getByRole('listitem', { name: title, exact: true })

async function openSession(page: Page) {
  await inTerminal(page, harbour)
  await page.goto(url(`/sessions/${harbour.id}`))
  await expect(page.locator('.xterm')).toBeVisible()
}

const asMac = (page: Page) => page.addInitScript(() => Object.defineProperty(navigator, 'platform', { value: 'MacIntel' }))
const asInstalled = (page: Page) =>
  page.addInitScript(() => {
    const real = window.matchMedia.bind(window)
    window.matchMedia = (query) => (query === '(display-mode: standalone)' ? ({ matches: true, media: query, addEventListener() {}, removeEventListener() {} }) as unknown as MediaQueryList : real(query))
  })

test('a key changed on the page works at once in another window and in its panes, and reset brings the old one back', async ({ page, context }) => {
  await openSession(page)
  const settings = await context.newPage()
  await settings.goto(url('/settings/keyboard'))

  await settings.getByRole('button', { name: 'Remove Alt+Shift+T from New tab' }).click()
  await settings.getByRole('button', { name: 'Add keys to New tab' }).click()
  await expect(settings.getByText('Press the keys. Escape cancels.')).toBeVisible()
  await settings.keyboard.press('Alt+Shift+KeyY')
  await expect(row(settings, 'New tab').getByText('Alt+Shift+Y').first()).toBeVisible()

  await page.bringToFront()
  await page.keyboard.press('Alt+Shift+KeyT')
  await page.keyboard.press('Alt+Shift+KeyY')
  await expect(tabs(page)).toHaveCount(2)
  // The key is pressed in a pane now.
  await page.locator('[data-pane]:visible iframe').contentFrame().locator('main').click()
  await page.keyboard.press('Alt+Shift+KeyY')
  await expect(tabs(page)).toHaveCount(3)
  await page.getByRole('button', { name: 'New tab', exact: true }).first().hover()
  await expect(page.getByRole('tooltip')).toContainText('New tab (Alt+Shift+Y)')

  await settings.reload()
  await expect(row(settings, 'New tab').getByText('Alt+Shift+Y').first()).toBeVisible()
  await settings.getByRole('button', { name: 'Reset the keys of New tab' }).click()
  await expect(row(settings, 'New tab').getByText('Alt+Shift+T').first()).toBeVisible()
  await page.bringToFront()
  await page.keyboard.press('Alt+Shift+KeyY')
  await page.keyboard.press('Alt+Shift+KeyT')
  await expect(tabs(page)).toHaveCount(4)
})

test('a command without first keys takes the ones that the user gives it', async ({ page }) => {
  await page.goto(url('/settings/keyboard'))
  await expect(row(page, 'Move the pane to a new tab').getByText('No keys')).toBeVisible()
  await page.getByRole('button', { name: 'Add keys to Move the pane to a new tab' }).click()
  await page.keyboard.press('Alt+Shift+KeyM')
  await openSession(page)
  await page.keyboard.press('Alt+Shift+KeyD')
  await expect(panes(page)).toHaveCount(2)
  await expect(picker(page)).toBeFocused()
  await page.keyboard.press('Alt+Shift+KeyM')
  await expect(tabs(page)).toHaveCount(2)
})

test('on a Mac, Cmd+D splits and Cmd+Shift+Enter enlarges a pane, else fills the screen', async ({ page }) => {
  await asMac(page)
  await openSession(page)
  const fullScreen = page.getByRole('button', { name: 'Exit full screen' })
  await page.keyboard.press('Meta+Shift+Enter')
  await expect(fullScreen).toBeVisible()
  await page.keyboard.press('Meta+Shift+Enter')
  await expect(fullScreen).toHaveCount(0)

  await page.keyboard.press('Meta+d')
  await expect(panes(page)).toHaveCount(2)
  await expect(picker(page)).toBeFocused()
  await page.keyboard.press('Meta+Shift+Enter')
  await expect(panes(page)).toHaveCount(1)
  await expect(paneOf(page, 'Keys harbour')).toHaveCount(0)
  await page.keyboard.press('Meta+Shift+Enter')
  await expect(panes(page)).toHaveCount(2)
  // A tab of the browser keeps Cmd+T for itself, and the app leaves it alone.
  await page.keyboard.press('Meta+t')
  await page.keyboard.press('Control+Alt+KeyT')
  await expect(tabs(page)).toHaveCount(2)
})

test('in the installed app on a Mac, Cmd+T opens a tab and Cmd+W closes it', async ({ page }) => {
  await asMac(page)
  await asInstalled(page)
  await openSession(page)
  await page.keyboard.press('Meta+t')
  await expect(tabs(page)).toHaveCount(2)
  await page.keyboard.press('Meta+w')
  await expect(tabs(page)).toHaveCount(1)
})

test('the page fits a phone, light and dark', async ({ page }) => {
  for (const [size, width, height] of [['desktop', 1440, 900], ['phone', 390, 844]] as const) {
    await page.setViewportSize({ width, height })
    await page.goto(url('/settings/keyboard'))
    await expect(row(page, 'New tab')).toBeVisible()
    for (const theme of ['light', 'dark'] as const) {
      await setTheme(page, theme)
      expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(width)
      if (process.env.KEYS_SHOTS) await page.screenshot({ path: `${process.env.KEYS_SHOTS}/${size}-${theme}.png`, fullPage: true })
    }
  }
})
