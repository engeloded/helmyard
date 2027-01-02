import { test, expect, type Page } from '@playwright/test'
import { hasTmux, inTerminal, kill, launch, loadState, tmux, type SessionRow } from './helpers'
import { viewers, windowSize } from './chat-talk'
import { box, expectFocused, inPane, inTerminalOf, paneOf, panes, pick, picker, sidebar, tabBar, tabs } from './tabs'

// Split panes, each a page of the app in a frame, against real terminals.

let harbour: SessionRow
let bakery: SessionRow
let recipes: SessionRow

test.beforeAll(async () => {
  harbour = await launch('shell', 'Harbour lights')
  bakery = await launch('shell', 'Bakery orders')
  recipes = await launch('shell', 'Recipe box')
})
test.afterAll(async () => {
  for (const session of [harbour, bakery, recipes]) await kill(session.id)
})

const address = (session: SessionRow) => `${loadState().baseURL}/sessions/${session.id}`

async function open(page: Page, session = harbour) {
  await inTerminal(page, harbour, bakery, recipes)
  await page.goto(address(session))
  await expect(page.locator('.xterm')).toBeVisible()
}

/** Harbour lights on the left and Bakery orders on the right, which has the focus. */
async function openTwo(page: Page) {
  await open(page)
  await page.keyboard.press('Alt+Shift+KeyD')
  await pick(page, 'bakery')
  await inTerminalOf(page, 'Bakery orders')
}

test('a session is split from its header, and the new pane asks what goes there', async ({ page }) => {
  const errors: string[] = []
  page.on('pageerror', (error) => errors.push(error.message))
  page.on('console', (message) => message.type() === 'error' && !/409/.test(message.text()) && errors.push(message.text()))
  await open(page)
  await expect(page.locator('iframe')).toHaveCount(0)
  await page.getByRole('button', { name: 'Split', exact: true }).click()
  await page.getByRole('menuitem', { name: 'Something else…' }).click()
  await expect(picker(page)).toBeFocused()
  await expect(page.getByRole('option')).toContainText([/Harbour lights.*Open, moves here/, 'Bakery orders', 'Recipe box', 'Overview', 'History', 'Settings', 'New session'])
  await picker(page).fill('nothing like this')
  await expect(page.getByText('Nothing has that name.')).toBeVisible()
  await pick(page, 'bakery')

  await inTerminalOf(page, 'Bakery orders')
  await expectFocused(page, 'Bakery orders')
  await expect(panes(page)).toHaveCount(2)
  const [left, right] = [await box(page, 'Harbour lights'), await box(page, 'Bakery orders')]
  expect(right.x).toBeGreaterThanOrEqual(left.x + left.width)
  expect(Math.abs(right.width - left.width)).toBeLessThan(2)
  // The address and the title are those of the pane in use.
  await expect(page).toHaveURL(`${address(bakery)}?view=terminal`)
  await expect(page).toHaveTitle('Bakery orders · SessionBay')
  await page.keyboard.type('echo typed-$((20+3))')
  await page.keyboard.press('Enter')
  await expect.poll(() => tmux('capture-pane', '-p', '-t', bakery.tmux_session)).toContain('typed-23')
  // A click is enough to go to the other one.
  await inPane(page, 'Harbour lights').locator('.xterm-screen').click()
  await expectFocused(page, 'Harbour lights')
  await expect(page).toHaveURL(new RegExp(harbour.id))
  await expect(page).toHaveTitle('Harbour lights · SessionBay')
  expect(viewers(harbour.tmux_session).split('\n')).toHaveLength(1)
  expect(errors).toEqual([])
})

test('Settings opened from the picker protects unsaved edits when closed or replaced', async ({ page }) => {
  await open(page)
  await page.keyboard.press('Alt+Shift+KeyD')
  await pick(page, 'settings')
  const settings = inPane(page, 'Settings')
  await settings.getByRole('navigation', { name: 'Settings', exact: true }).locator('a[href="/settings/file"]').click()
  const text = settings.locator('[data-section=file] textarea')
  await text.fill('# unsaved\n' + await text.inputValue())
  const dialog = page.getByRole('dialog', { name: 'Leave without saving?' })

  await page.keyboard.press('Alt+Shift+KeyW')
  await dialog.getByRole('button', { name: 'Stay' }).click()
  await expect(text).toHaveValue(/^# unsaved/)
  await expect(panes(page)).toHaveCount(2)

  const history = sidebar(page).getByRole('link', { name: 'History', exact: true })
  await history.click()
  await dialog.getByRole('button', { name: 'Stay' }).click()
  await expect(text).toHaveValue(/^# unsaved/)
  await history.click()
  await dialog.getByRole('button', { name: 'Leave' }).click()
  await expect(paneOf(page, 'History')).toBeVisible()
  await expect(paneOf(page, 'Harbour lights')).toBeVisible()
  await expect(paneOf(page, 'Settings')).toHaveCount(0)
})

test('Pull requests open in a split when GitHub is enabled', async ({ page }) => {
  await page.route('**/healthz', async (route) => {
    const response = await route.fetch()
    await route.fulfill({ response, json: { ...await response.json(), github: 'on' } })
  })
  await open(page)
  await expect(sidebar(page).getByRole('link', { name: 'Pull requests', exact: true })).toBeVisible()
  await page.keyboard.press('Alt+Shift+KeyD')
  await pick(page, 'pull requests')
  await expect(inPane(page, 'Pull requests').getByRole('heading', { name: 'Pull requests', exact: true })).toBeVisible()
  await expect(paneOf(page, 'Harbour lights')).toBeVisible()
  await expectFocused(page, 'Pull requests')
  await expect(page).toHaveURL(/\/pulls$/)
})

test('panes are nested, resized, enlarged, closed and brought back', async ({ page }) => {
  await openTwo(page)
  await page.keyboard.press('Alt+Shift+KeyS')
  await pick(page, 'recipe')
  await inTerminalOf(page, 'Recipe box')
  const [upper, lower] = [await box(page, 'Bakery orders'), await box(page, 'Recipe box')]
  expect(lower.y).toBeGreaterThanOrEqual(upper.y + upper.height)
  await expect(tabs(page).first()).toContainText('3 panes')

  // The line between them, by the pointer over the frames, by the keys and in halves.
  const line = page.getByRole('separator', { name: 'Width of the panes' })
  const at = (await line.boundingBox())!
  const before = await box(page, 'Harbour lights')
  const size = windowSize(harbour.tmux_session)
  await page.mouse.move(at.x + at.width / 2, at.y + at.height / 2)
  await page.mouse.down()
  await page.mouse.move(at.x + 80, at.y + 60, { steps: 5 })
  await page.mouse.move(at.x + 200, at.y + 60, { steps: 5 })
  // The terminal gets its new size once, at the end.
  expect(windowSize(harbour.tmux_session)).toBe(size)
  await page.mouse.up()
  expect((await box(page, 'Harbour lights')).width).toBeGreaterThan(before.width + 150)
  await expect.poll(() => windowSize(harbour.tmux_session)).not.toBe(size)
  await line.focus()
  const wide = (await box(page, 'Harbour lights')).width
  await page.keyboard.press('ArrowLeft')
  await expect.poll(async () => (await box(page, 'Harbour lights')).width).toBeLessThan(wide - 20)
  await line.dblclick()
  await expect.poll(async () => Math.abs((await box(page, 'Harbour lights')).width - before.width)).toBeLessThan(2)

  // Enlarged over the others, and back.
  await inPane(page, 'Recipe box').getByRole('button', { name: 'Enlarge' }).click()
  await expect(panes(page)).toHaveCount(1)
  await expect(page.getByRole('separator', { name: /of the panes$/ })).toHaveCount(0)
  await inPane(page, 'Recipe box').getByRole('button', { name: 'Back to the split' }).click()
  await expect(panes(page)).toHaveCount(3)

  // Closing ends nothing, and Undo puts it back where it was.
  const place = await box(page, 'Recipe box')
  await inPane(page, 'Recipe box').getByRole('button', { name: 'Close this pane' }).click()
  await expect(panes(page)).toHaveCount(2)
  await expect(page.getByText('Pane closed. The session keeps running.').first()).toBeVisible()
  expect(hasTmux(recipes.tmux_session)).toBe(true)
  await page.getByRole('button', { name: 'Undo' }).click()
  expect(await box(page, 'Recipe box')).toEqual(place)
  await inTerminalOf(page, 'Recipe box')
})

test('the last pane goes on as it is, and has the window for itself after a reload', async ({ page }) => {
  await openTwo(page)
  await inPane(page, 'Harbour lights').locator('body').evaluate((body) => (body.dataset.kept = 'yes'))
  await page.keyboard.press('Alt+Shift+KeyW')
  await expect(panes(page)).toHaveCount(1)
  await inTerminalOf(page, 'Harbour lights')
  await expect(inPane(page, 'Harbour lights').locator('body')).toHaveAttribute('data-kept', 'yes')
  await expect(inPane(page, 'Harbour lights').getByRole('button', { name: 'Close this pane' })).toHaveCount(0)
  await expect(page.getByRole('button', { name: /^Close the tab/ })).toHaveCount(0)
  await page.reload()
  await expect(page.locator('.xterm')).toBeVisible()
  await expect(page.locator('iframe')).toHaveCount(0)
  await expect(page.getByRole('complementary', { name: 'Sidebar' })).toBeVisible()
  await expect(page).toHaveURL(new RegExp(harbour.id))
})

test('what was closed comes back, and a new pane that is left goes', async ({ page }) => {
  await openTwo(page)
  await page.keyboard.press('Alt+Shift+KeyW')
  await expect(panes(page)).toHaveCount(1)
  await inTerminalOf(page, 'Harbour lights')
  await page.keyboard.press('Alt+Shift+KeyZ')
  await expect(panes(page)).toHaveCount(2)
  await inTerminalOf(page, 'Bakery orders')
  // Escape in a new pane is no answer, so it goes.
  await page.keyboard.press('Alt+Shift+KeyD')
  await expect(picker(page)).toBeFocused()
  await page.keyboard.press('Escape')
  await expect(panes(page)).toHaveCount(2)
})

test('the shortcuts work from inside a terminal, which does not get them', async ({ page }) => {
  await openTwo(page)
  await page.keyboard.press('Alt+Shift+ArrowLeft')
  await inTerminalOf(page, 'Harbour lights')
  await page.keyboard.press('Alt+Shift+ArrowLeft')
  await expectFocused(page, 'Harbour lights')
  await page.keyboard.press('Alt+Shift+BracketRight')
  await inTerminalOf(page, 'Bakery orders')
  await page.keyboard.press('Alt+Shift+Enter')
  await expect(panes(page)).toHaveCount(1)
  await page.keyboard.press('Alt+Shift+Enter')
  await expect(panes(page)).toHaveCount(2)
  await page.keyboard.press('Alt+Shift+KeyT')
  await expect(tabs(page)).toHaveCount(2)
  await expect(page).toHaveURL(loadState().baseURL + '/')
  await expect(inPane(page, 'Overview').getByRole('heading', { level: 1, name: 'Overview' })).toBeAttached()
  await page.keyboard.press('Alt+Shift+Digit1')
  await inTerminalOf(page, 'Bakery orders')
  // Alt alone is the shell's: Alt+D takes the next word away there.
  await page.keyboard.type('echo keep gone')
  await page.keyboard.press('Alt+b')
  await page.keyboard.press('Alt+d')
  await page.keyboard.press('Enter')
  await expect.poll(() => tmux('capture-pane', '-p', '-t', bakery.tmux_session)).toMatch(/\nkeep\s*\n/)
  await expect(panes(page)).toHaveCount(2)
})

test('a session is in a window once: a plain open goes to it, a choice brings it', async ({ page }) => {
  await openTwo(page)
  await sidebar(page).getByRole('link', { name: /Harbour lights/ }).click()
  await inTerminalOf(page, 'Harbour lights')
  await expect(panes(page)).toHaveCount(2)
  await expect(page.locator('.flash-pane')).toHaveCount(1)
  await expect(page.locator('.flash-pane')).toHaveCount(0)
  // One that is not open yet comes into the pane in use.
  await sidebar(page).getByRole('link', { name: /Recipe box/ }).click()
  await expect(paneOf(page, 'Recipe box')).toBeVisible()
  await expect(paneOf(page, 'Harbour lights')).toHaveCount(0)
  await expect(sidebar(page).locator('[data-item][aria-current=page]')).toContainText('Recipe box')

  await sidebar(page).getByRole('link', { name: /Bakery orders/ }).click({ button: 'right' })
  await page.getByRole('menuitem', { name: 'Split down' }).click()
  await expect.poll(async () => (await box(page, 'Bakery orders')).y).toBeGreaterThan((await box(page, 'Recipe box')).y + 100)
  await expect(panes(page)).toHaveCount(2)
  await expect(page.getByText('It was open already, so it moved here.').first()).toBeVisible()
  await expect.poll(() => viewers(bakery.tmux_session).split('\n').filter(Boolean).length).toBe(1)
})

test('Chat and the terminal of one session stand side by side', async ({ page }) => {
  await open(page)
  await page.getByRole('button', { name: 'Split', exact: true }).click()
  await page.getByRole('menuitemradio', { name: 'Below' }).click()
  await page.getByRole('menuitem', { name: 'Chat of this session' }).click()
  await expect(panes(page)).toHaveCount(2)
  await expect(page).toHaveURL(`${address(harbour)}?view=chat`)
  const [upper, lower] = [page.locator('[data-pane]').nth(0).frameLocator('iframe'), page.locator('[data-pane]').nth(1).frameLocator('iframe')]
  await expect(upper.locator('.xterm')).toBeVisible()
  await expect(lower.locator('[data-chat]')).toBeAttached()
  // The switch goes to the pane that has the other view, and makes no second terminal.
  await lower.getByRole('button', { name: 'Terminal', exact: true }).click()
  await expect(page).toHaveURL(`${address(harbour)}?view=terminal`)
  await expect(lower.locator('[data-chat]')).toBeAttached()
  expect(viewers(harbour.tmux_session).split('\n')).toHaveLength(1)
  await page.reload()
  await expect(upper.locator('.xterm')).toBeVisible()
  await expect(lower.locator('[data-chat]')).toBeAttached()

  // Back in either pane can restore its own view while the other still shows this session.
  for (const [pane, content, sibling] of [
    [lower, '[data-chat]', upper.locator('.xterm')],
    [upper, '.xterm', lower.locator('[data-chat]')],
  ] as const) {
    await pane.locator(content).click()
    await sidebar(page).getByRole('link', { name: 'History' }).click()
    await expect(pane.getByRole('searchbox', { name: 'Search sessions' })).toBeVisible()
    await pane.getByRole('button', { name: 'Back', exact: true }).click()
    await expect(pane.locator(content)).toBeVisible()
    await expect(sibling).toBeVisible()
  }
})

test('a reload brings the panes back, and a page of its own address opens in one', async ({ page }) => {
  await openTwo(page)
  await page.keyboard.press('Alt+Shift+KeyT')
  await expect(tabs(page)).toHaveCount(2)
  await page.keyboard.press('Alt+Shift+Digit1')
  await inTerminalOf(page, 'Bakery orders')
  const place = await box(page, 'Bakery orders')
  await page.reload()
  await expect(tabs(page)).toHaveCount(2)
  await expect(panes(page)).toHaveCount(2)
  await expect(inPane(page, 'Bakery orders').locator('.xterm')).toBeVisible()
  await expect(inPane(page, 'Harbour lights').locator('.xterm')).toBeVisible()
  expect(await box(page, 'Bakery orders')).toEqual(place)
  await expectFocused(page, 'Bakery orders')
  // The tab that was not in view is made when it is.
  await expect(page.locator('iframe')).toHaveCount(2)

  await page.goto(address(harbour))
  await expect(panes(page)).toHaveCount(2)
  await expectFocused(page, 'Harbour lights')
  const kept = await page.evaluate(() => sessionStorage.getItem('sessionbay-workspace'))
  expect(kept).not.toContain('Harbour')
  // Another window has its own.
  const other = await page.context().newPage()
  await other.goto(loadState().baseURL + '/')
  await expect(other.getByRole('complementary', { name: 'Sidebar' })).toBeVisible()
  await expect(other.locator('iframe')).toHaveCount(0)
  await other.close()
})

test('the Back button returns only its own pane to the previous page', async ({ page }) => {
  await openTwo(page)
  await sidebar(page).getByRole('link', { name: 'History' }).click()
  await expect(inPane(page, 'History').getByRole('searchbox', { name: 'Search sessions' })).toBeVisible()

  await inPane(page, 'Harbour lights').locator('.xterm-screen').click()
  await sidebar(page).getByRole('link', { name: 'Settings' }).click()
  await expect(paneOf(page, 'Settings')).toBeVisible()

  await inPane(page, 'History').getByRole('button', { name: 'Back', exact: true }).click()
  await expect(inPane(page, 'Bakery orders').locator('.xterm')).toBeVisible()
  await expect(paneOf(page, 'Settings')).toBeVisible()
  await expect(panes(page)).toHaveCount(2)
})

test('Back goes to the page before, in the pane that had it', async ({ page }) => {
  await openTwo(page)
  await sidebar(page).getByRole('link', { name: 'History' }).click()
  await expect(inPane(page, 'History').getByRole('searchbox', { name: 'Search sessions' })).toBeVisible()
  await expect(page).toHaveURL(/\/history/)
  await inPane(page, 'Harbour lights').locator('.xterm-screen').click()
  await expectFocused(page, 'Harbour lights')
  await page.goBack()
  await expect(inPane(page, 'Bakery orders').locator('.xterm')).toBeVisible()
  await expectFocused(page, 'Bakery orders')
  await expect(page).toHaveURL(new RegExp(bakery.id))
  await page.goForward()
  await expect(paneOf(page, 'History')).toBeVisible()
  await expect(panes(page)).toHaveCount(2)
  // From the first page of the pane, a dialog in it goes with Back and leaves no step behind.
  await page.goBack()
  await inPane(page, 'Bakery orders').getByRole('button', { name: 'Session actions' }).click()
  await expect(inPane(page, 'Bakery orders').getByRole('dialog')).toBeVisible()
  await page.keyboard.press('Escape')
  await expect(inPane(page, 'Bakery orders').getByRole('dialog')).toHaveCount(0)
  await expect(paneOf(page, 'Bakery orders')).toBeVisible()
})

test('a session that is ended in a split window takes its pane with it, and no other', async ({ page }) => {
  const kiosk = await launch('shell', 'Ferry kiosk')
  await openTwo(page)
  // The last step in the history that the panes share is one of the other pane.
  await sidebar(page).getByRole('link', { name: 'Overview', exact: true }).click()
  await inPane(page, 'Overview').getByRole('link', { name: /Ferry kiosk/ }).first().click()
  await expect(inPane(page, 'Ferry kiosk').getByRole('button', { name: 'Session actions' })).toBeVisible()
  await inPane(page, 'Harbour lights').locator('.xterm-screen').click()
  await expectFocused(page, 'Harbour lights')
  await sidebar(page).getByRole('link', { name: 'History', exact: true }).click()
  await expect(paneOf(page, 'History')).toBeVisible()

  const pane = inPane(page, 'Ferry kiosk')
  await expect(pane.getByRole('button', { name: 'End session' })).toHaveCount(0) // the cross there closes the pane
  await pane.getByRole('button', { name: 'Session actions' }).click()
  await pane.getByRole('button', { name: 'End session' }).click()
  await pane.getByRole('dialog').getByRole('button', { name: 'End session', exact: true }).click()
  await expect(panes(page)).toHaveCount(1)
  await expect(paneOf(page, 'History')).toBeVisible()
  await expect.poll(() => hasTmux(kiosk.tmux_session)).toBe(false)
  await expect(page.getByText(/keeps? running/)).toHaveCount(0)
})

test('a session ended from the sidebar takes its pane with it, also one that is not in use', async ({ page }) => {
  const stall = await launch('shell', 'Flower stall')
  await openTwo(page)
  await sidebar(page).getByRole('link', { name: /Flower stall/ }).click()
  await expect(paneOf(page, 'Flower stall')).toBeVisible()
  await inPane(page, 'Harbour lights').locator('.xterm-screen').click()
  await expectFocused(page, 'Harbour lights')
  await sidebar(page).getByRole('button', { name: 'Actions for Flower stall' }).click()
  await page.getByRole('menuitem', { name: 'End session' }).click()
  await page.getByRole('dialog').getByRole('button', { name: 'End session', exact: true }).click()
  await expect(panes(page)).toHaveCount(1)
  await expect(paneOf(page, 'Harbour lights')).toBeVisible()
  await expect.poll(() => hasTmux(stall.tmux_session)).toBe(false)
})

test('without room beside, the new pane goes below', async ({ page }) => {
  await page.setViewportSize({ width: 1000, height: 700 })
  await openTwo(page)
  await page.keyboard.press('Alt+Shift+KeyD')
  await pick(page, 'recipe')
  const [upper, lower] = [await box(page, 'Bakery orders'), await box(page, 'Recipe box')]
  expect(lower.y).toBeGreaterThanOrEqual(upper.y + upper.height)
  await page.keyboard.press('Alt+Shift+KeyD')
  await expect(page.getByText('There is no room for another pane here.').first()).toBeVisible()
  await expect(panes(page)).toHaveCount(3)
})

test('a narrow window has no tabs and no panes, and keeps them for later', async ({ page }) => {
  await openTwo(page)
  await page.setViewportSize({ width: 700, height: 800 })
  await expect(page.locator('iframe')).toHaveCount(0)
  await expect(page.locator('.xterm')).toBeVisible()
  await expect(page.getByRole('button', { name: 'Split', exact: true })).toHaveCount(0)
  await expect(page).toHaveURL(new RegExp(bakery.id))
  await page.keyboard.press('Alt+Shift+KeyD')
  await expect(picker(page)).toHaveCount(0)
  await page.setViewportSize({ width: 1440, height: 900 })
  await expect(panes(page)).toHaveCount(2)
  await expectFocused(page, 'Bakery orders')
})

test('Back from the first page goes on in the pane that had it', async ({ page }) => {
  await inTerminal(page, harbour, bakery, recipes)
  await page.goto(loadState().baseURL + '/')
  await sidebar(page).getByRole('link', { name: /Harbour lights/ }).click()
  await expect(page.locator('.xterm')).toBeVisible()
  await page.keyboard.press('Alt+Shift+KeyD')
  await pick(page, 'bakery')
  await inTerminalOf(page, 'Bakery orders')
  await page.goBack()
  await expect(paneOf(page, 'Overview')).toBeVisible()
  await expect(paneOf(page, 'Bakery orders')).toBeVisible()
  await expect(paneOf(page, 'Harbour lights')).toHaveCount(0)
})

test('a terminal in a tab that is not in view leaves its size to another viewer', async ({ page }) => {
  await openTwo(page)
  await page.keyboard.press('Alt+Shift+KeyT')
  await expect(tabs(page)).toHaveCount(2)
  const mine = windowSize(bakery.tmux_session)
  const other = await page.context().newPage()
  await other.setViewportSize({ width: 1100, height: 700 })
  await other.goto(address(bakery))
  await other.locator('.xterm-screen').click()
  await expect.poll(() => windowSize(bakery.tmux_session)).not.toBe(mine)
  const theirs = windowSize(bakery.tmux_session)

  // Neither a change of the window nor the way back to it is a use of the terminal behind.
  await page.bringToFront()
  await page.setViewportSize({ width: 1300, height: 820 })
  const comeBack = () => page.evaluate(() => {
    for (const frame of document.querySelectorAll('iframe')) frame.contentDocument!.dispatchEvent(new Event('visibilitychange'))
  })
  await comeBack()
  await page.waitForTimeout(1500)
  expect(windowSize(bakery.tmux_session)).toBe(theirs)

  await page.keyboard.press('Alt+Shift+Digit1')
  await inTerminalOf(page, 'Bakery orders')
  await expect.poll(() => windowSize(bakery.tmux_session)).not.toBe(theirs)

  // In view beside the one in use, it does not take the size back either.
  await inPane(page, 'Harbour lights').locator('.xterm-screen').click()
  await expectFocused(page, 'Harbour lights')
  // The browser of the tests never takes the focus from a page, so the way back to it is told.
  await other.bringToFront()
  await other.evaluate(() => window.dispatchEvent(new Event('focus')))
  await expect.poll(() => windowSize(bakery.tmux_session)).toBe(theirs)
  await page.bringToFront()
  await comeBack()
  await page.waitForTimeout(1500)
  expect(windowSize(bakery.tmux_session)).toBe(theirs)
  await inPane(page, 'Bakery orders').locator('.xterm-screen').click()
  await expect.poll(() => windowSize(bakery.tmux_session)).not.toBe(theirs)
  await other.close()
})

test('the panes end above the on-screen keyboard that types into one', async ({ page }) => {
  // No browser of a computer has such a keyboard, so the viewport is made up.
  await page.addInitScript(() => {
    if (window.parent !== window) return
    const viewport = Object.assign(new EventTarget(), { height: window.innerHeight, scale: 1, offsetTop: 0 })
    Object.defineProperty(window, 'visualViewport', { value: viewport })
  })
  await openTwo(page)
  const keyboard = (height: number) => page.evaluate((to) => {
    Object.assign(window.visualViewport!, { height: to })
    window.visualViewport!.dispatchEvent(new Event('resize'))
  }, height)
  const end = async () => { const { y, height } = await box(page, 'Bakery orders'); return Math.round(y + height) }
  const whole = await end()
  await keyboard(500)
  await expect.poll(end).toBeLessThanOrEqual(500)
  // The own view's terminal has its new rows once the daemon has sent them.
  await expect.poll(async () => { const { y, height } = (await inPane(page, 'Bakery orders').locator('.xterm').boundingBox())!; return y + height }).toBeLessThanOrEqual(500)
  // The search in the same pane is no terminal: the browser shows such a box by itself.
  await inPane(page, 'Bakery orders').getByRole('button', { name: 'Session actions' }).focus()
  await expect.poll(end).toBe(whole)
  await inPane(page, 'Bakery orders').locator('.xterm-helper-textarea').focus()
  await expect.poll(end).toBeLessThanOrEqual(500)
  await keyboard(900)
  await expect.poll(end).toBe(whole)
})

test('changes of the settings are asked about before their page goes', async ({ page }) => {
  await inTerminal(page, harbour, bakery, recipes)
  await page.goto(loadState().baseURL + '/settings/file')
  const text = (at: Page | ReturnType<typeof inPane>) => at.locator('[data-section=file] textarea')
  const dialog = page.getByRole('dialog', { name: 'Leave without saving?' })
  await text(page).click()
  await page.keyboard.type('# mine ')
  await page.keyboard.press('Alt+Shift+KeyD')
  await dialog.getByRole('button', { name: 'Stay' }).click()
  await expect(text(page)).toHaveValue(/# mine/)
  await expect(page.locator('iframe')).toHaveCount(0)
  await tabBar(page).getByRole('button', { name: 'New tab', exact: true }).click()
  await dialog.getByRole('button', { name: 'Leave' }).click()
  await expect(tabs(page)).toHaveCount(2)

  // In a pane, with another beside it.
  await page.keyboard.press('Alt+Shift+Digit1')
  await expectFocused(page, 'Settings')
  await text(inPane(page, 'Settings')).click()
  await page.keyboard.type('# mine ')
  await page.keyboard.press('Alt+Shift+KeyD')
  await pick(page, 'bakery')
  await inTerminalOf(page, 'Bakery orders')
  // The other pane and the other tab go, and it goes on.
  await page.keyboard.press('Alt+Shift+KeyW')
  await tabs(page).nth(1).getByRole('button', { name: /^Close the tab/ }).click()
  await expect(panes(page)).toHaveCount(1)
  await expect(text(inPane(page, 'Settings'))).toHaveValue(/# mine/)
  await sidebar(page).getByRole('link', { name: /Bakery orders/ }).click()
  await dialog.getByRole('button', { name: 'Stay' }).click()
  await expect(text(inPane(page, 'Settings'))).toHaveValue(/# mine/)
  await sidebar(page).getByRole('link', { name: /Bakery orders/ }).click()
  await dialog.getByRole('button', { name: 'Leave' }).click()
  await inTerminalOf(page, 'Bakery orders')
  await expect(panes(page)).toHaveCount(1)
})
