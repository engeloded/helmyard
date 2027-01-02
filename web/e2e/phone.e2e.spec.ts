import { test, expect, type Page } from '@playwright/test'
import { openSessionList, authenticate, inTerminal, kill, launch, loadState } from './helpers'

// The web UI on a touch phone, against the real daemon: every page fits the width of the
// screen, everything to tap is large enough, and the list and the terminal work.

const MIN_TAP = 44

/** What does not fit the phone: sideways scrolling, and controls too small for a finger. A
 *  checkbox counts with its label, a button with the area that it reaches beyond what is drawn. A link inside a sentence may be as high as its line. */
function misfits(page: Page): Promise<string[]> {
  return page.evaluate((min) => {
    const found: string[] = []
    const { scrollWidth, clientWidth } = document.documentElement
    if (scrollWidth > clientWidth) found.push(`page is ${scrollWidth}px wide on a ${clientWidth}px screen`)
    for (const el of document.querySelectorAll<HTMLElement>('main a, main button, main input, main select, nav a, header button')) {
      const target = el.closest('label') ?? el
      const { width, height: drawn } = target.getBoundingClientRect()
      const area = getComputedStyle(target, '::after')
      const reached = area.content !== 'none' && area.display !== 'none' && area.position === 'absolute' ? parseFloat(area.height) || 0 : 0
      const height = Math.max(drawn, reached)
      if (width === 0 || el.closest('p, .xterm')) continue
      if (height < min - 0.5) found.push(`${Math.round(height)}px high: ${el.getAttribute('aria-label') || el.textContent || el.tagName}`)
    }
    return found
  }, MIN_TAP)
}

test.describe('on a phone', () => {
  test('the top Sessions control opens the live drawer and routes taps and keys', async ({ page }) => {
    const session = await launch('shell', 'drawer session')
    await authenticate(page)
    const trigger = page.locator('header').getByRole('button', { name: 'Sessions', exact: true })
    const drawer = page.getByRole('dialog', { name: 'Sessions', exact: true })
    await expect(trigger).toBeInViewport()
    await trigger.focus()
    await trigger.press('Enter')
    await expect(drawer).toBeVisible()
    await expect(drawer.getByRole('link', { name: /drawer session/ })).toBeVisible()
    await drawer.getByRole('button', { name: 'New session', exact: true }).tap()
    const launchDialog = page.getByRole('dialog', { name: 'New session' })
    await expect(launchDialog).toBeVisible()
    await expect(page.locator('[role="dialog"][data-state="closed"]')).toHaveCount(0)
    await launchDialog.getByRole('button', { name: 'Cancel' }).press('Enter')
    await expect(launchDialog).toHaveCount(0)
    await expect(drawer).toHaveCount(0)
    await expect(trigger).toBeFocused()
    await trigger.press('Enter')
    await expect(drawer).toBeVisible()
    await page.keyboard.press('Escape')
    await expect(drawer).toHaveCount(0)
    await expect(trigger).toBeFocused()
    await trigger.tap()
    await drawer.getByRole('button', { name: 'Close' }).tap()
    await expect(trigger).toBeFocused()
    await trigger.tap()
    await expect(drawer).toBeVisible()
    await page.touchscreen.tap(page.viewportSize()!.width - 12, 100)
    await expect(drawer).toHaveCount(0)
    await expect(trigger).toBeFocused()
    await trigger.tap()
    await expect.poll(() => page.evaluate(() => window.history.state?.__layer)).toBe(1)
    await page.goBack()
    await expect(drawer).toHaveCount(0)
    await expect(page).toHaveURL(loadState().baseURL + '/')
    await expect(trigger).toBeFocused()

    await trigger.tap()
    await expect(drawer.getByRole('link', { name: 'Terminated', exact: true })).toHaveCount(0)
    await expect(drawer.getByRole('link', { name: /drawer session/ })).toBeVisible()
    await drawer.getByRole('link', { name: /drawer session/ }).tap()
    await expect(page).toHaveURL(new RegExp(`/sessions/${session.id}$`))
    await expect(drawer).toHaveCount(0)
    await kill(session.id)
  })

  test('@small a touch hold opens session actions and release leaves the list open', async ({ page }) => {
    const session = await launch('shell', 'hold for actions')
    const touch = await page.context().newCDPSession(page)
    try {
      await authenticate(page)
      await openSessionList(page)
      const row = page.locator(`main a[data-item="${session.id}"]`)
      await expect(row).toBeVisible()
      const box = (await row.boundingBox())!
      const point = { x: Math.round(box.x + 40), y: Math.round(box.y + box.height / 2) }
      const start = () => touch.send('Input.dispatchTouchEvent', { type: 'touchStart', touchPoints: [point] })
      const end = () => touch.send('Input.dispatchTouchEvent', { type: 'touchEnd', touchPoints: [] })
      const menu = page.getByRole('menu')

      // Move horizontally without scrolling, then cancel a separate stationary contact.
      await page.clock.install()
      await start()
      await touch.send('Input.dispatchTouchEvent', { type: 'touchMove', touchPoints: [{ ...point, x: point.x + 30 }] })
      await page.clock.runFor(800)
      await expect(menu).toHaveCount(0)
      await end()
      await start()
      await touch.send('Input.dispatchTouchEvent', { type: 'touchCancel', touchPoints: [] })
      await page.clock.runFor(800)
      await expect(menu).toHaveCount(0)

      await start()
      const calloutAllowed = await row.evaluate((link) => link.dispatchEvent(new PointerEvent('contextmenu', {
        bubbles: true, cancelable: true, pointerType: 'touch',
      })))
      expect(calloutAllowed).toBe(false)
      await page.clock.runFor(800)
      await expect(menu.getByRole('menuitem', { name: 'End session' })).toBeVisible()
      await end()
      await expect(menu).toBeVisible()
      await expect(page).toHaveURL((url) => url.pathname === '/sessions')
      await page.keyboard.press('Escape')
      const actions = page.getByRole('button', { name: 'Actions for hold for actions' })
      await expect(actions).toBeFocused()
      await page.keyboard.press('Enter')
      await expect(menu.getByRole('menuitem', { name: 'End session' })).toBeVisible()
      await page.keyboard.press('Escape')
      await row.tap({ position: { x: 40, y: box.height / 2 } })
      await expect(page).toHaveURL(new RegExp(`/sessions/${session.id}$`))
    } finally {
      await touch.detach()
      await kill(session.id)
    }
  })

  test('every page fits the screen and can be used with a finger', async ({ page }) => {
    const session = await launch('shell', 'a session with a name far too long to stand on one line of a phone')
    const { baseURL } = await authenticate(page)
    const errors: string[] = []
    page.on('pageerror', (e) => errors.push(e.message))
    for (const path of ['/', '/history', '/history?show=ended', `/sessions/${session.id}`, '/sessions/none-such']) {
      await page.goto(baseURL + path)
      await page.waitForLoadState('networkidle')
      await expect(page.getByRole('heading').first()).toBeVisible()
      await expect(page.getByRole('button', { name: 'New tab', exact: true })).toHaveCount(0)
      expect(await misfits(page), path).toEqual([])
    }
    expect(errors).toEqual([])
    await kill(session.id)
  })

  test('the list and the terminal work by tapping', async ({ page }) => {
    const session = await launch('shell', 'phone shell')
    await authenticate(page)
    await inTerminal(page, session)
    await page.goto(loadState().baseURL + '/')
    await openSessionList(page)
    await page.locator(`main [data-session="${session.id}"] a`).tap()
    await expect(page.locator('.xterm')).toBeVisible({ timeout: 15_000 })
    // The terminal is what the page is for: it gets a fair part of the screen without scrolling, with its keys below.
    const { height } = page.viewportSize()!
    await expect.poll(async () => (await page.locator('.terminal-shell').boundingBox())?.height ?? 0).toBeGreaterThan(height * 0.25)
    await page.getByRole('button', { name: /^All sessions/ }).tap()
    await page.getByRole('navigation', { name: 'Mobile primary' }).getByRole('link', { name: 'Overview' }).tap()
    await expect(page.getByRole('heading', { level: 1, name: 'Overview' })).toBeVisible()
    await kill(session.id)
  })

  test('a tap opens its session, also when the order of the list is due to change', async ({ page }) => {
    const first = await launch('shell', 'tapped first')
    const second = await launch('shell', 'tapped second')
    await authenticate(page)
    await openSessionList(page)
    const rows = page.locator('main [data-item]')
    const orderOf = () => rows.evaluateAll((all, ids) => all.map((row) => (row as HTMLElement).dataset.item!).filter((id) => ids.includes(id)), [first.id, second.id])
    await expect.poll(orderOf).toEqual([first.id, second.id])
    // Both are older than a minute from the moment of the touch, and then the one that started last is the first.
    await page.evaluate(() => {
      const now = Date.now
      addEventListener('pointerdown', () => { Date.now = () => now() + 60_000 }, { capture: true, once: true })
    })
    await page.locator(`main a[href="/sessions/${first.id}"]`).tap()
    await expect(page).toHaveURL(new RegExp(`/sessions/${first.id}`))
    await Promise.all([first, second].map(({ id }) => kill(id)))
  })

  test("Codex's quota stays in sight in the chat header, however long the model's name is", async ({ page }) => {
    const session = await launch('codex', 'phone codex')
    await page.route(/\/api\/sessions\/[^/]+\/chat(\?|$)/, async (route) => {
      const answer = await route.fetch()
      await route.fulfill({ response: answer, json: { ...(await answer.json()), setup: { model: 'gpt-5.6-codex-max-with-a-long-name', effort: 'xhigh' } } })
    })
    await page.routeWebSocket(/\/api\/ws$/, (ws) => {
      ws.connectToServer().onMessage((message) => {
        const said = JSON.parse(String(message)) as { type: string; data: { sessions: { quota?: object[] }[] } }
        if (said.type !== 'derived') return ws.send(message)
        for (const one of said.data.sessions) one.quota = [{ window: 'weekly', used_percent: 61 }]
        ws.send(JSON.stringify(said))
      })
    })
    await authenticate(page)
    await page.goto(`${loadState().baseURL}/sessions/${session.id}`)
    const header = page.locator('[data-chat-header]')
    await expect(header.getByText('gpt-5.6', { exact: false })).toBeAttached()
    for (const width of [390, 430]) {
      await page.setViewportSize({ width, height: 800 })
      const quota = header.locator('[data-quota]')
      await expect(quota).toBeVisible()
      // Not only there: nothing that hides what overflows it cuts it off.
      await expect(quota).toBeInViewport()
      const cut = await quota.evaluate((el) => {
        const own = el.getBoundingClientRect()
        const at = document.elementFromPoint(own.x + own.width / 2, own.y + own.height / 2)
        return !el.contains(at)
      })
      expect(cut, `at ${width}px`).toBe(false)
    }
    await kill(session.id)
  })

  test('an app left open looks for a new version when it is shown again and when the daemon returns', async ({ page }) => {
    await authenticate(page)
    const connections: { close: () => Promise<void> }[] = []
    await page.routeWebSocket(/\/api\/ws$/, (ws) => {
      ws.connectToServer()
      connections.push(ws)
    })
    await page.goto(loadState().baseURL + '/')
    await page.evaluate(async () => {
      await navigator.serviceWorker.ready
      const counter = window as unknown as { checks: number }
      counter.checks = 0
      ServiceWorkerRegistration.prototype.update = async function () {
        counter.checks += 1
        return this
      }
    })
    const checks = () => page.evaluate(() => (window as unknown as { checks: number }).checks)
    await page.evaluate(() => document.dispatchEvent(new Event('visibilitychange')))
    await expect.poll(checks).toBe(1)
    await connections[0].close()
    await expect.poll(checks).toBe(2)
    expect(connections).toHaveLength(2)
  })
})
