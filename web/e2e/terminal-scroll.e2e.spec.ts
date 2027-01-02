import { chromium, devices, expect, test, webkit, type Browser, type BrowserContextOptions, type Page } from '@playwright/test'
import { agentInput, launchFakeAgent, launchMouseShell, openViewer, tmuxOnTouch, rigTmux, type AgentSession } from './agent-terminal'
import { OWN_VIEW, waitForTerminal } from './terminal-view'

// Scrolling covers the distance of the gesture, whoever scrolls: an agent that tracks the mouse,
// or tmux in a shell. And it ends with the gesture, also over a slow connection.
// The run's HOME has no tmux.conf: that a shell scrolls at all is SessionBay's own `mouse on`.

const DESKTOP = { viewport: { width: 1440, height: 900 } }
const PHONE = { ...devices['iPhone 13'], defaultBrowserType: undefined, deviceScaleFactor: 1 }
/** Longer than a flick, its last batch and a slow round trip take. */
const SETTLE_MS = 400

for (const engine of [chromium, webkit]) {
  test.describe(engine.name(), () => {
    let browser: Browser
    test.beforeAll(async () => {
      browser = await engine.launch()
    })
    test.afterAll(async () => {
      await browser.close()
    })
    const open = async (session: AgentSession, options: BrowserContextOptions, prepare?: Parameters<typeof openViewer>[3]) => {
      const page = await openViewer(browser, session, options, tmuxOnTouch(options, prepare))
      await waitForTerminal(page)
      return page
    }

    test('the wheel scrolls an agent by its distance', async () => {
      const session = await launchFakeAgent()
      const page = await open(session, DESKTOP)
      const height = await pointAtTerminal(page)

      await page.mouse.wheel(0, 100)
      await expect.poll(() => scrolled(session)).toBe(Math.floor(100 / height))

      for (let i = 0; i < 40; i++) {
        await page.mouse.wheel(0, 40)
        await page.waitForTimeout(16) // a trackpad's pace
      }
      const all = Math.floor((100 + 40 * 40) / height)
      await expect.poll(() => scrolled(session)).toBe(all)

      for (let i = 0; i < 50; i++) await page.mouse.wheel(0, -4)
      await expect.poll(() => scrolled(session)).toBeLessThanOrEqual(all - Math.floor(200 / height))
      expect(scrolled(session)).toBeGreaterThanOrEqual(all - Math.ceil(200 / height) - 1)
      await page.context().close()
    })

    test('a sideways swipe neither scrolls an agent nor leaves the page', async () => {
      const session = await launchFakeAgent()
      const page = await open(session, DESKTOP)
      const height = await pointAtTerminal(page)
      await page.evaluate(() => {
        const taken: boolean[] = ((window as any).__taken = [])
        // The browser decides after all listeners: look when the event is over.
        window.addEventListener('wheel', (event) => setTimeout(() => taken.push(event.defaultPrevented)), true)
      })
      for (let i = 0; i < 20; i++) await page.mouse.wheel(-60, 20)
      await page.waitForTimeout(SETTLE_MS)
      const taken: boolean[] = await page.evaluate(() => (window as any).__taken)
      expect(taken.length).toBeGreaterThan(0)
      expect(taken).not.toContain(false)
      // The next scroll arrives, and nothing did before it.
      await page.mouse.wheel(0, 100)
      await expect.poll(() => scrolled(session)).toBe(Math.floor(100 / height))
      expect(agentInput(session).buttons).not.toContain(64)
      await page.context().close()
    })

    test('scrolling a shell takes the window back from another device', async () => {
      const session = await launchMouseShell()
      rigTmux(session, 'send-keys', '-t', session.tmuxName, 'clear; seq 500', 'Enter')
      const desktop = await open(session, DESKTOP)
      const width = () => rigTmux(session, 'display-message', '-p', '-t', session.tmuxName, '#{window_width}').trim()
      const cols = await desktop.evaluate(() => String((window as any).__sessionbayXterm.cols))
      await expect.poll(width).toBe(cols)
      const phone = await open(session, PHONE)
      await expect.poll(width).not.toBe(cols)
      await pointAtTerminal(desktop)
      await desktop.mouse.wheel(0, -100)
      await expect.poll(width).toBe(cols)
      await phone.context().close()
      await desktop.context().close()
    })

    test('the wheel scrolls a shell by its distance', async () => {
      const session = await launchMouseShell()
      rigTmux(session, 'send-keys', '-t', session.tmuxName, 'clear; seq 500', 'Enter')
      const page = await open(session, DESKTOP)
      const height = await pointAtTerminal(page)
      await page.mouse.wheel(0, -100)
      // The own view scrolls its own history, tmux's view tmux's copy mode.
      const position = () => OWN_VIEW ? rowsUp(page) : copyModePosition(session)
      await expect.poll(position).toBe(Math.floor(100 / height))
      await page.mouse.wheel(0, 60)
      // 40 px are left. The part of a row that was not scrolled yet counts for the way back.
      await expect.poll(position).toBe(Math.ceil((100 - 60) / height))
      await page.context().close()
    })

    test('hard flicks over a slow connection end with the gesture', async () => {
      const session = await launchFakeAgent()
      const page = await open(session, DESKTOP, (context) => context.routeWebSocket(/\/terminal\?/, (ws) => {
        const server = ws.connectToServer()
        ws.onMessage((message) => setTimeout(() => server.send(message), 65))
        server.onMessage((message) => setTimeout(() => ws.send(message), 65))
      }))
      await pointAtTerminal(page)
      for (let i = 0; i < 15; i++) await page.mouse.wheel(0, 900)
      await page.waitForTimeout(SETTLE_MS)
      const settled = scrolled(session)
      expect(settled).toBeGreaterThan(24)
      await page.waitForTimeout(1000)
      expect(scrolled(session)).toBe(settled)
      await page.context().close()
    })

    test('on a phone the agent follows the finger, and goes on after a flick until a touch', async () => {
      const session = await launchFakeAgent()
      const page = await open(session, PHONE)
      const height = await rowHeight(page)
      await swipe(page, { distance: 150, ms: 400, rest: true })
      await expect.poll(() => scrolled(session)).toBe(-Math.floor(150 / height))
      await page.waitForTimeout(SETTLE_MS)
      const dragged = scrolled(session)
      expect(dragged).toBe(-Math.floor(150 / height))

      await swipe(page, { distance: 150, ms: 120 })
      await expect.poll(() => scrolled(session) - dragged).toBeLessThan(-1.5 * (150 / height))
      await page.locator('.xterm-screen').tap()
      await page.waitForTimeout(100)
      const stopped = scrolled(session)
      await page.waitForTimeout(1000)
      expect(scrolled(session)).toBe(stopped)
      await page.context().close()
    })

    test('on a phone the keyboard closes for older output, and the scroll goes on', async () => {
      const session = await launchMouseShell()
      rigTmux(session, 'send-keys', '-t', session.tmuxName, 'clear; seq 500', 'Enter')
      // A phone's keyboard covers the page while something has the focus.
      const page = await open(session, PHONE, async (context) => {
        await context.addInitScript(() => {
          const viewport = window.visualViewport!
          const isTyping = () => /INPUT|TEXTAREA/.test(document.activeElement?.tagName ?? '')
          Object.defineProperty(viewport, 'height', { configurable: true, get: () => window.innerHeight - (isTyping() ? 250 : 0) })
          for (const type of ['focusin', 'focusout']) document.addEventListener(type, () => setTimeout(() => viewport.dispatchEvent(new Event('resize')), 50))
        })
      })
      const rows = () => page.evaluate(() => (window as any).__sessionbayXterm.rows as number)
      const input = page.getByRole('textbox', { name: 'Terminal command input' })
      const screen = page.locator('.xterm-helper-textarea')
      const all = await rows()
      const height = await rowHeight(page)
      for (const typing of [input, screen]) {
        await (typing === input ? input : page.locator('.xterm-screen')).tap()
        await expect(typing).toBeFocused()
        await expect.poll(rows).toBeLessThan(all - 5)
        await page.waitForTimeout(SETTLE_MS)
        await swipe(page, { distance: 150, ms: 600, rest: true })
        await expect(typing).not.toBeFocused()
        await expect.poll(rows).toBe(all)
        await expect.poll(() => copyModePosition(session)).toBe(Math.floor(150 / height))
      }
      await page.context().close()
    })

    test('on a phone a shell follows the finger', async () => {
      const session = await launchMouseShell()
      rigTmux(session, 'send-keys', '-t', session.tmuxName, 'clear; seq 500', 'Enter')
      const page = await open(session, PHONE)
      const height = await rowHeight(page)
      await swipe(page, { distance: 150, ms: 400, rest: true })
      await expect.poll(() => copyModePosition(session)).toBe(Math.floor(150 / height))
      await page.context().close()
    })
  })
}

/** How far the agent has scrolled, down for a positive number: it moves a row for each report. */
function scrolled(session: AgentSession): number {
  const { buttons } = agentInput(session)
  return buttons.filter((button) => button === 65).length - buttons.filter((button) => button === 64).length
}

function copyModePosition(session: AgentSession): number {
  return Number(rigTmux(session, 'display-message', '-p', '-t', session.tmuxName, '#{scroll_position}'))
}

/** How many rows the page is up from the end. */
function rowsUp(page: Page): Promise<number> {
  return page.evaluate(() => {
    const buffer = (window as any).__sessionbayXterm.buffer.active
    return buffer.baseY - buffer.viewportY
  })
}

function rowHeight(page: Page): Promise<number> {
  return page.evaluate(() => document.querySelector('.xterm-screen')!.getBoundingClientRect().height / (window as any).__sessionbayXterm.rows)
}

/** Puts the mouse over the terminal and tells how high a row is. */
async function pointAtTerminal(page: Page): Promise<number> {
  const box = (await page.locator('.xterm-screen').boundingBox())!
  await page.mouse.move(box.x + 200, box.y + 150)
  return rowHeight(page)
}

/** Moves a finger down the terminal, frame by frame. WebKit has no way to make real touches, so
 *  these are events with the same fields. A real touch is in terminal-touch-select.e2e.spec.ts. */
function swipe(page: Page, how: { distance: number; ms: number; rest?: boolean }): Promise<void> {
  return page.evaluate(async ({ distance, ms, rest }) => {
    const screen = document.querySelector('.xterm-screen')!
    const { left, top } = screen.getBoundingClientRect()
    const send = (type: string, y?: number) => {
      const event = new Event(type, { bubbles: true, cancelable: true })
      Object.defineProperty(event, 'touches', { value: y === undefined ? [] : [{ clientX: left + 80, clientY: y }] })
      screen.dispatchEvent(event)
    }
    const frame = () => new Promise<number>((next) => requestAnimationFrame(next))
    const start = await frame()
    send('touchstart', top + 10)
    for (let part = 0; part < 1; ) {
      part = Math.min((await frame()) - start, ms) / ms
      send('touchmove', top + 10 + distance * part)
    }
    if (rest) await new Promise((done) => setTimeout(done, 150))
    send('touchend')
  }, how)
}
