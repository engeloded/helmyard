import { test, expect, type Page } from '@playwright/test'
import { hasTmux, inTerminal, kill, launch, loadState, loginCode, type SessionRow } from './helpers'
import { claudeTalk, needsPermission, viewers } from './chat-talk'
import { expectFocused, inPane, inTerminalOf, paneOf, panes, pick, sidebar, tabBar, tabs } from './tabs'

// Tabs, and the ways in which a session goes to a tab, a pane or a window.

// Another worker takes over after a failure, and the sessions of the one before are still in the lists.
const LANTERN = `Lantern room ${process.env.TEST_WORKER_INDEX}`
const ORCHARD = `Orchard walk ${process.env.TEST_WORKER_INDEX}`

let lantern: SessionRow
let orchard: SessionRow

test.beforeAll(async () => {
  lantern = await launch('shell', LANTERN)
  orchard = await launch('shell', ORCHARD)
})
test.afterAll(async () => {
  for (const session of [lantern, orchard]) await kill(session.id)
})

const home = async (page: Page) => {
  await inTerminal(page, lantern, orchard)
  await page.goto(loadState().baseURL + '/')
  await expect(sidebar(page).getByRole('link', { name: new RegExp(LANTERN) })).toBeVisible()
}

test.describe('a short touch workspace', () => {
  test.use({ viewport: { width: 1440, height: 900 }, hasTouch: true, isMobile: true })

  test('Sessions opens the drawer and a session routes into the active pane', async ({ page }) => {
    await home(page)
    await tabBar(page).getByRole('button', { name: 'New tab', exact: true }).click()
    await expect(tabs(page)).toHaveCount(2)
    await page.setViewportSize({ width: 900, height: 512 })
    const trigger = sidebar(page).getByRole('button', { name: 'Sessions', exact: true })
    const drawer = page.getByRole('dialog', { name: 'Sessions', exact: true })
    await expect(trigger).toBeInViewport()
    await trigger.tap()
    await drawer.getByRole('link', { name: new RegExp(LANTERN) }).focus()
    await page.keyboard.press('Escape')
    await expect(drawer).toHaveCount(0)
    await expect(trigger).toBeFocused()
    await trigger.tap()
    await drawer.getByRole('link', { name: new RegExp(LANTERN) }).tap()
    await expect(drawer).toHaveCount(0)
    await expect(page).toHaveURL((url) => url.pathname === `/sessions/${lantern.id}`)
    await expectFocused(page, LANTERN)
    await expect(inPane(page, LANTERN).locator('.xterm')).toBeVisible()
  })
})

for (const view of ['full', 'simple']) {
  test(`the current session is already a tab in the desktop with a previous ${view} preference`, async ({ page }) => {
    await page.addInitScript((saved) => localStorage.setItem('sessionbay-view', saved), view)
    await inTerminal(page, lantern, orchard)
    await page.goto(`${loadState().baseURL}/sessions/${lantern.id}`)
    await expect(page.locator('.xterm')).toBeVisible()

    const strip = tabBar(page)
    await expect(strip).toBeVisible()
    await expect(strip.getByRole('button', { name: /^(Split right|Split down)$/ })).toHaveCount(0)
    await expect(tabs(page)).toHaveCount(1)
    await expect(tabs(page).first().getByRole('button', { name: 'Tab 1', exact: true })).toHaveAttribute('aria-current', 'true')
    await expect(page.locator('iframe')).toHaveCount(0)

    await strip.getByRole('button', { name: 'New tab', exact: true }).click()
    await expect(tabs(page)).toHaveCount(2)
    await expect(tabs(page).first()).toContainText('Tab 1')
    await expect(tabs(page).last().getByRole('button', { name: 'Tab 2', exact: true })).toHaveAttribute('aria-current', 'true')
  })
}

test('Overview in a single-pane tab can go back to the session it replaced', async ({ page }) => {
  await home(page)
  await tabBar(page).getByRole('button', { name: 'New tab', exact: true }).click()
  await sidebar(page).getByRole('link', { name: new RegExp(LANTERN) }).click()
  await expect(inPane(page, LANTERN).locator('.xterm')).toBeVisible()

  await sidebar(page).getByRole('link', { name: 'Overview' }).click()
  await expect(page).toHaveURL(loadState().baseURL + '/')
  await expect(page.getByRole('button', { name: 'Back', exact: true })).toHaveCount(0)
  await page.locator('[data-pane][data-focused]').frameLocator('iframe').locator('[data-pane-bar]').getByRole('button', { name: 'Back', exact: true }).click()
  await expect(page).toHaveURL(new RegExp(`/sessions/${lantern.id}(?:\\?|$)`))
  await expect(inPane(page, LANTERN).locator('.xterm')).toBeVisible()
  await expect(tabs(page)).toHaveCount(2)
})

test('a tab is a fresh view of the app, with a name of its own', async ({ page }) => {
  await home(page)
  await tabBar(page).getByRole('button', { name: 'New tab', exact: true }).click()
  await expect(tabs(page)).toHaveCount(2)
  await expect(page.getByRole('banner')).toHaveCount(0)
  await sidebar(page).getByRole('link', { name: new RegExp(ORCHARD) }).click()
  await inTerminalOf(page, ORCHARD)
  await expect(tabs(page).nth(1)).toContainText('Tab 2')
  await expect(tabs(page).nth(0)).toContainText('Tab 1')

  await tabs(page).nth(1).getByRole('button', { name: 'Tab 2', exact: true }).dblclick()
  const name = page.getByRole('textbox', { name: 'Name of the tab' })
  await name.fill('Morning round')
  await name.press('Enter')
  await expect(tabs(page).nth(1)).toContainText('Morning round')
  // The first tab was not touched by any of it.
  await tabs(page).nth(0).getByRole('button', { name: 'Tab 1', exact: true }).click()
  await expect(page).toHaveURL(loadState().baseURL + '/')
  await expect(page.locator('iframe')).toHaveCount(2)

  await tabs(page).nth(1).getByRole('button', { name: 'Close the tab Morning round' }).click()
  await expect(tabs(page)).toHaveCount(1)
  await expect(page.locator('iframe')).toHaveCount(1)
  expect(hasTmux(orchard.tmux_session)).toBe(true)
  await page.getByRole('button', { name: 'Undo' }).click()
  await expect(tabs(page)).toHaveCount(2)
  await expect(tabs(page).nth(1)).toContainText('Morning round')
  await inTerminalOf(page, ORCHARD)
  await tabs(page).first().getByRole('button', { name: 'Close the tab Tab 1', exact: true }).click()
  await expect(tabs(page)).toHaveCount(1)
  await expect(page).toHaveURL((url) => url.pathname === `/sessions/${orchard.id}`)
  await page.reload()
  const restored = tabs(page).first().getByRole('button', { name: 'Morning round', exact: true })
  await restored.dblclick()
  await name.fill('')
  await name.press('Enter')
  await expect(tabs(page).first().getByRole('button', { name: 'Tab 2', exact: true })).toBeVisible()
})

test('New window, beside New session, opens a fresh SessionBay, and the collapsed sidebar has none', async ({ page, context }) => {
  await home(page)
  // In the narrowest sidebar too.
  await page.evaluate(() => localStorage.setItem('sessionbay-sidebar-width', '232'))
  await page.reload()
  const button = sidebar(page).getByRole('button', { name: 'New window', exact: true })
  await expect(button).toBeVisible()
  const [other] = await Promise.all([context.waitForEvent('page'), button.click()])
  await expect(other).toHaveURL(`${loadState().baseURL}/`)
  await other.close()
  await sidebar(page).getByRole('button', { name: 'Collapse the sidebar' }).click()
  await expect(sidebar(page).getByRole('button', { name: 'Open the sidebar' })).toBeVisible()
  await expect(button).toHaveCount(0)
})

for (const touch of [false, true]) {
  test.describe(`the row of New session, ${touch ? 'on a touch tablet' : 'with a mouse'}`, () => {
    test.use(touch ? { viewport: { width: 1024, height: 768 }, hasTouch: true, isMobile: true } : {})

    test('keeps its words whole and its round buttons together at every narrow width', async ({ page }) => {
      await home(page)
      const button = (name: string) => sidebar(page).getByRole('button', { name, exact: true })
      for (const width of ['232', '256', '264', '288']) {
        await page.evaluate((kept) => localStorage.setItem('sessionbay-sidebar-width', kept), width)
        await page.reload()
        await expect(button('Split this view')).toBeVisible()
        expect(await button('New session').evaluate((el) => el.scrollWidth <= el.clientWidth), width).toBe(true)
        const rows = await Promise.all(['Resume a conversation', 'New window', 'Split this view'].map(async (name) => Math.round((await button(name).boundingBox())!.y)))
        expect(new Set(rows).size, width).toBe(1)
      }
    })
  })
}

test('the menu of a session opens it here, in a split, a tab or a window', async ({ page, context }) => {
  await home(page)
  const actions = page.getByRole('button', { name: `Actions for ${LANTERN}` })
  await actions.click()
  await expect(page.getByRole('menuitem')).toContainText(['Open here', 'Split right', 'Split down', 'New tab', 'New window', 'Attach', 'End session'])
  await page.getByRole('menuitem', { name: 'Split right' }).click()
  await expect(panes(page)).toHaveCount(2)
  await inTerminalOf(page, LANTERN)

  // By the right button on the dedicated Sessions page, inside its pane.
  // Its page is inside the pane, so its heading is not one of this window.
  await inPane(page, 'Overview').getByText('Welcome back.').click()
  await page.getByRole('button', { name: 'Search or start anything' }).filter({ visible: true }).first().click()
  await page.getByRole('option', { name: /Live sessions/ }).click()
  await inPane(page, 'Sessions').getByRole('link', { name: new RegExp(ORCHARD) }).click({ button: 'right' })
  await inPane(page, 'Sessions').getByRole('menuitem', { name: 'Open in new tab' }).click()
  await expect(tabs(page)).toHaveCount(2)
  await inTerminalOf(page, ORCHARD)

  // A window of its own takes it out of this one.
  await sidebar(page).getByRole('link', { name: new RegExp(LANTERN) }).click({ button: 'right' })
  const [other] = await Promise.all([context.waitForEvent('page'), page.getByRole('menuitem', { name: 'Open in new window' }).click()])
  await expect(other.getByRole('heading', { name: new RegExp(LANTERN) })).toBeVisible()
  await expect(other.locator('iframe')).toHaveCount(0)
  await tabs(page).nth(0).getByRole('button', { name: /^Tab 1/ }).click()
  await expect(panes(page)).toHaveCount(1)
  await expect.poll(() => viewers(lantern.tmux_session).split('\n').filter(Boolean).length).toBe(1)
  await other.close()
})

test('a click with Ctrl opens a tab, and one with Shift a window', async ({ page, context }) => {
  await home(page)
  await sidebar(page).getByRole('link', { name: new RegExp(LANTERN) }).click({ modifiers: ['ControlOrMeta'] })
  await expect(tabs(page)).toHaveCount(2)
  await inTerminalOf(page, LANTERN)
  await sidebar(page).getByRole('link', { name: new RegExp(ORCHARD) }).click({ modifiers: ['ControlOrMeta'] })
  await expect(tabs(page)).toHaveCount(3)
  const [other] = await Promise.all([context.waitForEvent('page'), sidebar(page).getByRole('link', { name: new RegExp(ORCHARD) }).click({ modifiers: ['Shift'] })])
  await expect(other).toHaveURL(new RegExp(orchard.id))
  // A window of its own, without the tabs of this one.
  await expect(other.locator('.xterm')).toBeVisible()
  await expect(other.locator('iframe')).toHaveCount(0)
  await expect(tabs(page)).toHaveCount(2)
  await other.close()
})

test('a pane moves to a tab, and to a window', async ({ page, context }) => {
  await home(page)
  await sidebar(page).getByRole('link', { name: new RegExp(LANTERN) }).click()
  await expect(page.locator('.xterm')).toBeVisible()
  await page.keyboard.press('Alt+Shift+KeyD')
  await pick(page, 'orchard')
  await inTerminalOf(page, ORCHARD)
  const split = async (name: string) => inPane(page, name).getByRole('button', { name: 'Split', exact: true }).click()
  // Let the menu's exit animation finish after the workspace has time to move the pane.
  await inPane(page, ORCHARD).locator('head').evaluate((head) => {
    const style = document.createElement('style')
    style.textContent = `
      [role="menu"][data-state="closed"] { animation: tab-move-menu-close 400ms; }
      @keyframes tab-move-menu-close { from { opacity: 1; } to { opacity: 0; } }
    `
    head.append(style)
  })
  await split(ORCHARD)
  await inPane(page, ORCHARD).getByRole('menuitem', { name: 'To a new tab' }).click()
  await expect(tabs(page)).toHaveCount(2)
  await expect(panes(page)).toHaveCount(1)
  await expect(inPane(page, ORCHARD).getByRole('menu', { includeHidden: true })).toHaveCount(0)
  await inTerminalOf(page, ORCHARD)
  // It did not load again on the way: the terminal has the same connection.
  await split(ORCHARD)
  await expect(inPane(page, ORCHARD).getByRole('menuitem', { name: 'To a new tab' })).toHaveCount(0)
  const [other] = await Promise.all([context.waitForEvent('page'), inPane(page, ORCHARD).getByRole('menuitem', { name: 'To a new window' }).click()])
  await expect(other).toHaveURL(new RegExp(orchard.id))
  // A window of its own, without the tabs of this one.
  await expect(other.locator('.xterm')).toBeVisible()
  await expect(other.locator('iframe')).toHaveCount(0)
  await expect(page.locator('iframe')).toHaveCount(1)
  await expect(page).toHaveURL(new RegExp(lantern.id))
  await other.close()
})

test('a tab says that a session in it needs the user', async ({ page }) => {
  const talk = await claudeTalk()
  await home(page)
  await page.goto(`${loadState().baseURL}/sessions/${talk.id}`)
  await expect(page.locator('[data-chat]')).toBeAttached()
  await tabBar(page).getByRole('button', { name: 'New tab', exact: true }).click()
  await expect(tabs(page)).toHaveCount(2)
  await expect(tabs(page).nth(0).getByText('needs you')).toHaveCount(0)
  needsPermission(talk)
  await expect(tabs(page).nth(0).getByText('needs you')).toBeAttached()
  await expect(tabs(page).nth(1).getByText('needs you')).toHaveCount(0)
  await kill(talk.id)
})

test('the palette, a new session and the login are the window\'s', async ({ page }) => {
  await home(page)
  await tabBar(page).getByRole('button', { name: 'New tab', exact: true }).click()
  await expect(tabs(page)).toHaveCount(2)
  await inPane(page, 'Overview').getByRole('main').focus()
  await page.keyboard.press('Control+k')
  const palette = page.getByRole('dialog')
  await expect(palette).toBeVisible()
  await page.keyboard.type(LANTERN)
  await page.keyboard.press('Enter')
  await expect(palette).toHaveCount(0)
  await inTerminalOf(page, LANTERN)

  // Logged out, the whole window goes to the login, and has its tabs again afterwards.
  await page.context().clearCookies()
  await page.reload()
  await expect(page.getByRole('heading', { name: /log in/i })).toBeVisible()
  await expect(page.locator('iframe')).toHaveCount(0)
  await page.goto(loginCode().links[0])
  await page.getByRole('button', { name: 'Log in' }).click()
  await expect(tabs(page)).toHaveCount(2)
  await expectFocused(page, LANTERN)
  await expect(paneOf(page, LANTERN)).toBeVisible()
})

test('a login that ends while panes are open takes the whole window to the login', async ({ page }) => {
  await home(page)
  await sidebar(page).getByRole('link', { name: new RegExp(LANTERN) }).click()
  await expect(page.locator('.xterm')).toBeVisible()
  await page.keyboard.press('Alt+Shift+KeyD')
  await pick(page, 'orchard')
  await inTerminalOf(page, ORCHARD)
  await page.context().clearCookies()
  // A page in a pane is the first to ask for something.
  await inPane(page, ORCHARD).locator('body').evaluate(() => fetch('/api/sessions/none').then(() => {}))
  await sidebar(page).getByRole('link', { name: 'History' }).click()
  await expect(page.getByRole('heading', { name: /log in/i })).toBeVisible()
  await expect(page).toHaveURL(/\/login/)
  await expect(page.locator('iframe')).toHaveCount(0)
  await page.goto(loginCode().links[0])
  await page.getByRole('button', { name: 'Log in' }).click()
  await expect(panes(page)).toHaveCount(2)
  await expect(paneOf(page, 'History')).toBeVisible()
  await expect(inPane(page, LANTERN).locator('.xterm')).toBeVisible()
})

test('a tab is renamed by the keys and from its menu', async ({ page }) => {
  await home(page)
  await tabBar(page).getByRole('button', { name: 'New tab', exact: true }).click()
  // Opening the tab gives the new pane the keyboard once its page is ready.
  await expect(inPane(page, 'Overview').locator('#main-content')).toBeFocused()
  const button = tabs(page).nth(1).getByRole('button').first()
  await button.focus()
  await page.keyboard.press('F2')
  await expect(page.getByRole('textbox', { name: 'Name of the tab' })).toBeFocused()
  await page.keyboard.type('Evening')
  await page.keyboard.press('Enter')
  await expect(tabs(page).nth(1)).toContainText('Evening')
  await expect(button).toBeFocused()
  await button.click({ button: 'right' })
  await page.getByRole('menuitem', { name: 'Rename' }).click()
  await expect(page.getByRole('textbox', { name: 'Name of the tab' })).toBeFocused()
  await page.keyboard.type('Night')
  await page.keyboard.press('Escape')
  await expect(tabs(page).nth(1)).toContainText('Evening')
  await button.click({ button: 'right' })
  await page.getByRole('menuitem', { name: 'Close' }).click()
  await expect(tabs(page)).toHaveCount(1)
})

test('Overview from the palette opens in a new pane that still asks', async ({ page }) => {
  await home(page)
  await sidebar(page).getByRole('link', { name: new RegExp(LANTERN) }).click()
  await expect(page.locator('.xterm')).toBeVisible()
  await page.keyboard.press('Alt+Shift+KeyD')
  await expect(page.getByRole('combobox', { name: 'Search sessions and pages' })).toBeFocused()
  await page.keyboard.press('Control+k')
  await expect(page.getByRole('dialog')).toBeVisible()
  await page.keyboard.type('Overview')
  await page.getByRole('dialog').getByRole('option', { name: /^Overview/ }).first().click()
  await expect(paneOf(page, 'Overview')).toBeVisible()
})

for (const width of [1200, 900]) {
  test(`the open sidebar scrolls to its sessions and More at ${width}×240`, async ({ page }) => {
    await page.setViewportSize({ width, height: 240 })
    await page.route('**/api/healthz', async (route) => {
      const answer = await route.fetch()
      const features = { tasks: 'jira', github: 'on', editor: { installed: true, running: false } }
      await route.fulfill({ json: { ...await answer.json(), ...features } })
    })
    await page.goto(loadState().baseURL + '/')
    if (width === 900) await sidebar(page).getByRole('button', { name: 'Open the sidebar' }).click()
    const open = width === 1200 ? sidebar(page) : page.getByRole('dialog', { name: 'Sidebar' })
    const primary = open.getByRole('navigation', { name: 'Primary' })
    await expect(primary.getByRole('link', { name: 'Editor' })).toBeAttached()

    // A pointer over the sidebar must be able to reach the rows, without an automatic locator scroll.
    await primary.getByRole('link', { name: 'Overview', exact: true }).hover()
    const session = open.getByRole('navigation', { name: 'Sessions' }).locator(`a[data-item="${lantern.id}"]`)
    const toSession = await session.evaluate((row) => Math.ceil(row.getBoundingClientRect().bottom - window.innerHeight / 2))
    await page.mouse.wheel(0, toSession)
    await expect(session).toBeInViewport({ ratio: 1 })
    await session.hover()
    await page.mouse.wheel(0, 240)
    const more = open.getByRole('button', { name: 'More', exact: true })
    await expect(more).toBeInViewport({ ratio: 1 })
    await more.click()
    await expect(page.getByRole('menuitem', { name: 'New SessionBay window' })).toBeVisible()
  })
}

test('the collapsed sidebar keeps sessions and More reachable in a short window', async ({ page }) => {
  await page.setViewportSize({ width: 900, height: 360 })
  await page.goto(loadState().baseURL + '/')
  const rail = sidebar(page)
  const sessions = rail.getByRole('navigation', { name: 'Sessions' })
  await expect(sessions.getByRole('link').first()).toBeInViewport({ ratio: 1, timeout: 3_000 })
  const more = rail.getByRole('button', { name: 'More', exact: true })
  await rail.getByRole('button', { name: 'Split this view' }).hover()
  await page.mouse.wheel(0, 240)
  // A locator click can scroll even an overflow-hidden ancestor. Check what a mouse can reach first.
  await expect(more).toBeInViewport({ ratio: 1, timeout: 3_000 })
  await more.click()
  await expect(page.getByRole('menuitem', { name: 'Settings' })).toBeVisible()
})

test('the collapsed sidebar can reach Split in a very short window', async ({ page }) => {
  await page.setViewportSize({ width: 900, height: 240 })
  await page.goto(loadState().baseURL + '/')
  const rail = sidebar(page)
  await expect(rail.getByRole('navigation', { name: 'Sessions' }).getByRole('link').first()).toBeAttached()
  await rail.getByRole('button', { name: 'Open the sidebar' }).hover()
  await page.mouse.wheel(0, 240)
  const split = rail.getByRole('button', { name: 'Split this view' })
  await expect(split).toBeInViewport({ ratio: 1, timeout: 3_000 })
  await split.click()
  await expect(page.getByRole('menuitem', { name: 'Split down' })).toBeVisible()
})

test('a split can be started from the sidebar', async ({ page }) => {
  await inTerminal(page, lantern, orchard)
  await page.goto(`${loadState().baseURL}/sessions/${lantern.id}`)
  await expect(page.locator('.xterm')).toBeVisible()
  await sidebar(page).getByRole('button', { name: 'Split this view' }).click()
  await page.getByRole('menuitem', { name: 'Split down' }).click()
  await pick(page, 'orchard')
  await inTerminalOf(page, ORCHARD)
  await expect(panes(page)).toHaveCount(2)
  await expect(sidebar(page).getByRole('button', { name: 'Split this view' })).toHaveCount(0)
})
