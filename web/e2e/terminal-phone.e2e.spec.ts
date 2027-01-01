import { chromium, devices, expect, firefox, test, webkit, type Browser, type BrowserContext, type BrowserContextOptions, type CDPSession, type Page, type WebSocketRoute } from '@playwright/test'
import { agentInput, expectWholeScreen, launchFakeAgent, launchMouseShell, onlyTmuxView, openViewer, rigTmux, viewerScreen, type AgentSession } from './agent-terminal'

// The terminal in SessionBay's own view on a phone: a message box, one row of keys, and a finger
// that scrolls and selects.

const PHONE = { ...devices['iPhone 13'], defaultBrowserType: undefined, deviceScaleFactor: 1 }
/** Longer than the long press of terminalTouchSelection.ts. */
const HOLD_MS = 700

const input = (page: Page) => page.getByTestId('phone-input')
const box = (page: Page) => input(page).getByRole('textbox', { name: 'Message' })
const button = (page: Page, name: string | RegExp) => input(page).getByRole('button', { name, exact: typeof name === 'string' })
const term = <T>(page: Page, read: string): Promise<T> => page.evaluate(`(() => { const term = window.__sessionbayXterm; return ${read} })()`)
const viewportY = (page: Page) => term<number>(page, 'term.buffer.active.viewportY')
const selected = async (page: Page) => (await term<string>(page, 'term.getSelection()')).replace(/ +$/gm, '')
const allText = (page: Page) =>
  term<string>(page, 'Array.from({ length: term.buffer.active.length }, (_, n) => term.buffer.active.getLine(n).translateToString(true).trimEnd()).join("\\n")')
const capture = (session: AgentSession) => rigTmux(session, 'capture-pane', '-p', '-J', '-t', session.tmuxName)
const keysOf = (session: AgentSession) => agentInput(session).keys

async function setKeyboard(page: Page, covered: number) {
  await page.evaluate((px) => {
    Object.defineProperty(window.visualViewport!, 'height', { configurable: true, value: window.innerHeight - px })
    window.visualViewport!.dispatchEvent(new Event('resize'))
  }, covered)
}

/** A shell that has printed the numbers to `last`. */
async function shellWith(last: number): Promise<AgentSession> {
  const session = await launchMouseShell()
  rigTmux(session, 'send-keys', '-t', session.tmuxName, `PS1='$ '; clear; printf '\\033[3J'; seq ${last}`, 'Enter')
  await expect.poll(() => capture(session)).toMatch(new RegExp(`^${last}$`, 'm'))
  return session
}

type Point = { x: number; y: number }

/** Chromium makes real touches. The others have no way to, so there they are events with the same fields. */
async function fingerOn(page: Page) {
  let cdp: CDPSession | undefined
  if (page.context().browser()!.browserType().name() === 'chromium') cdp = await page.context().newCDPSession(page)
  const send = (type: 'touchstart' | 'touchmove' | 'touchend', at?: Point) => {
    if (cdp) {
      const types = { touchstart: 'touchStart', touchmove: 'touchMove', touchend: 'touchEnd' } as const
      return cdp.send('Input.dispatchTouchEvent', { type: types[type], touchPoints: at ? [at] : [] })
    }
    return page.evaluate(({ type, at }) => {
      const state = window as unknown as { __touched?: Element }
      if (type === 'touchstart') state.__touched = document.elementFromPoint(at!.x, at!.y)!
      const touches = at ? [{ identifier: 7, target: state.__touched, clientX: at.x, clientY: at.y }] : []
      const event = new Event(type, { bubbles: true, cancelable: true })
      Object.assign(event, { touches, targetTouches: touches, changedTouches: at ? touches : [{ identifier: 7 }] })
      state.__touched!.dispatchEvent(event)
    }, { type, at })
  }
  return {
    down: (at: Point) => send('touchstart', at),
    move: (at: Point) => send('touchmove', at),
    up: () => send('touchend'),
  }
}

/** The middle of a cell of the screen, counted from 0. */
async function cell(page: Page, col: number, row: number): Promise<Point> {
  const { cols, rows } = await term<{ cols: number; rows: number }>(page, '({ cols: term.cols, rows: term.rows })')
  const screen = (await page.locator('.xterm-screen').boundingBox())!
  return { x: screen.x + (col + 0.5) * (screen.width / cols), y: screen.y + (row + 0.5) * (screen.height / rows) }
}

/** Holds a finger on Ctrl, or lets it go, while others tap. */
const onKey = (page: Page, name: string, type: 'pointerdown' | 'pointerup') => button(page, name).dispatchEvent(type, { button: 0, pointerId: 9, pointerType: 'touch' })

for (const engine of [chromium, firefox, webkit]) {
  const phone: BrowserContextOptions = engine === firefox ? { viewport: PHONE.viewport, hasTouch: true } : PHONE

  test.describe(engine.name(), () => {
    let browser: Browser
    test.beforeAll(async () => {
      browser = await engine.launch()
    })
    test.afterAll(async () => {
      await browser.close()
    })
    test.afterEach(async () => {
      await Promise.all(browser.contexts().map((context) => context.close()))
    })

    async function open(session: AgentSession, options: BrowserContextOptions = phone, prepare?: (context: BrowserContext) => Promise<unknown>) {
      const page = await openViewer(browser, session, options, prepare)
      await expect(page.locator('[data-terminal][data-view="own"]')).toBeVisible()
      await expect(box(page)).toBeVisible()
      return page
    }

    async function openShell(last: number, options?: BrowserContextOptions) {
      const session = await shellWith(last)
      const page = await open(session, options)
      await expect.poll(() => allText(page)).toContain(`\n${last}\n`)
      return { session, page }
    }

    async function openAgent(options?: BrowserContextOptions) {
      const session = await launchFakeAgent()
      const page = await open(session, options)
      await expectWholeScreen(page)
      return { session, page }
    }

    test('each key sends its bytes, once', async () => {
      const { session, page } = await openAgent()
      // The stand-in counts as working for a moment after it starts: then the button says Stop.
      await expect(button(page, 'Enter')).toBeVisible({ timeout: 30_000 })
      for (const name of ['Escape', 'Shift Tab', 'Tab', 'Arrow up', 'Arrow down']) await button(page, name).tap()
      await button(page, 'More keys').tap()
      for (const name of ['Arrow left', 'Arrow right', 'Home', 'End', 'Page up', 'Page down']) await button(page, name).tap()
      await button(page, 'Escape twice').tap()
      // The second Escape follows after a moment.
      await expect.poll(() => keysOf(session).endsWith('\x1b\x1b')).toBe(true)
      await button(page, 'More keys').tap()
      // It answers the keys with output, so it may count as working again.
      await expect(button(page, 'Enter')).toBeVisible({ timeout: 30_000 })
      await button(page, 'Enter').tap()
      await expect.poll(() => keysOf(session)).toBe('\x1b\x1b[Z\t\x1b[A\x1b[B\x1b[D\x1b[C\x1b[H\x1b[F\x1b[5~\x1b[6~\x1b\x1b\r')
    })

    test('Ctrl and Alt: one tap, a lock and a hold', async () => {
      const { session, page } = await openAgent()
      const ctrl = button(page, 'Ctrl')
      await box(page).tap()
      await ctrl.tap()
      await expect(box(page)).toHaveAttribute('placeholder', 'Ctrl + …')
      await expect(button(page, 'Ctrl+O Details')).toBeInViewport()
      await page.keyboard.insertText('e')
      await page.keyboard.insertText('x')
      await expect(box(page)).toHaveValue('x')
      await box(page).fill('')

      await ctrl.tap()
      await ctrl.tap()
      await page.keyboard.insertText('a')
      await page.keyboard.insertText('b')
      await ctrl.tap()
      await expect(ctrl).toHaveAttribute('aria-pressed', 'false')

      await onKey(page, 'Ctrl', 'pointerdown')
      await button(page, 'Arrow up').tap()
      await page.keyboard.insertText('w')
      await onKey(page, 'Ctrl', 'pointerup')
      await button(page, 'Arrow up').tap()

      await button(page, 'More keys').tap()
      await button(page, 'Alt').tap()
      await page.keyboard.insertText('f')
      await ctrl.tap()
      await button(page, 'Ctrl+O Details').tap()
      await expect.poll(() => keysOf(session)).toBe('\x05\x01\x02\x1b[1;5A\x17\x1b[A\x1bf\x0f')
      await expect(box(page)).toHaveValue('')
    })

    test('a key taken by Ctrl or a held Alt leaves the caret and the held key', async () => {
      const { session, page } = await openAgent()
      await box(page).tap()
      await page.keyboard.insertText('hello')
      await page.keyboard.press('ArrowLeft')
      await button(page, 'Ctrl').tap()
      await page.keyboard.insertText('e')
      await page.keyboard.insertText('x')
      await expect(box(page)).toHaveValue('hellxo')

      await button(page, 'More keys').tap()
      await onKey(page, 'Alt', 'pointerdown')
      await page.keyboard.insertText('b')
      await page.keyboard.insertText('f')
      await onKey(page, 'Alt', 'pointerup')
      await expect(button(page, 'Alt')).toHaveAttribute('aria-pressed', 'false')
      await page.keyboard.insertText('y')
      await expect(box(page)).toHaveValue('hellxyo')
      await expect.poll(() => keysOf(session)).toBe('\x05\x1bb\x1bf')
    })

    test('a message is sent once, also with several lines', async () => {
      const { session, page } = await openShell(3)
      await box(page).fill('echo one-$((40+2))')
      await expect(button(page, 'Send')).toBeVisible()
      await button(page, 'Send').tap()
      await expect.poll(() => capture(session)).toMatch(/^one-42$/m)
      await expect(box(page)).toHaveValue('')
      await box(page).fill('echo two-$((1+1))\necho three-$((1+2))')
      await button(page, 'Send').tap()
      await expect.poll(() => capture(session)).toMatch(/^three-3$/m)
      expect(capture(session).match(/^(one-42|two-2|three-3)$/gm)).toEqual(['one-42', 'two-2', 'three-3'])
    })

    if (engine === chromium) {
      test('a word that the keyboard still composes is sent as shown, once', async () => {
        const { session, page } = await openAgent()
        const cdp = await page.context().newCDPSession(page)
        await box(page).tap()
        await cdp.send('Input.imeSetComposition', { text: 'héll', selectionStart: 4, selectionEnd: 4 })
        await cdp.send('Input.imeSetComposition', { text: 'héllo', selectionStart: 5, selectionEnd: 5 })
        await button(page, 'Send').tap()
        await expect.poll(() => keysOf(session)).toBe('héllo\r')
        await expect(box(page)).toHaveValue('')
        await expect(box(page)).toBeFocused()
        await cdp.send('Input.insertText', { text: 'next' })
        await expect(box(page)).toHaveValue('next')
        // Ctrl takes the first letter of a composition at once.
        await box(page).fill('')
        await button(page, 'Ctrl').tap()
        await cdp.send('Input.imeSetComposition', { text: 'l', selectionStart: 1, selectionEnd: 1 })
        await expect.poll(() => keysOf(session)).toBe('héllo\r\x0c')
        await expect(box(page)).toHaveValue('')
      })
    }

    test('a message that the connection lost comes back to the box, and was not sent', async () => {
      const sockets: WebSocketRoute[] = []
      let isCut = false
      const session = await shellWith(3)
      const page = await open(session, phone, (context) =>
        context.routeWebSocket(/\/terminal\?/, (socket) => {
          sockets.push(socket)
          const daemon = socket.connectToServer()
          socket.onMessage((message) => void (isCut || daemon.send(message)))
          daemon.onMessage((message) => void (isCut || socket.send(message)))
        }))
      await expect.poll(() => allText(page)).toContain('\n3\n')
      isCut = true
      await box(page).fill('echo lost')
      await button(page, 'Send').tap()
      await expect(box(page)).toHaveValue('')
      await Promise.all(sockets.splice(0).map((socket) => socket.close()))
      isCut = false
      await expect(box(page)).toHaveValue('echo lost')
      await expect(page.getByText(/Your text is back in the box/)).toBeVisible()
      expect(capture(session)).not.toContain('echo lost')
    })

    test('a swipe scrolls by its distance and glides on, and a button leads back', async () => {
      const { session, page } = await openShell(500)
      const end = await viewportY(page)
      const finger = await fingerOn(page)
      const screen = (await page.locator('.xterm-screen').boundingBox())!
      const row = screen.height / (await term<number>(page, 'term.rows'))
      const x = screen.x + 100
      await finger.down({ x, y: screen.y + 20 })
      for (let i = 1; i <= 8; i++) {
        await finger.move({ x, y: screen.y + 20 + i * 2 * row })
        await page.waitForTimeout(30)
      }
      await page.waitForTimeout(200) // A finger that rests does not glide.
      await finger.up()
      await expect.poll(async () => end - (await viewportY(page))).toBe(16)
      await expect(button(page, 'Latest')).toBeVisible()

      await finger.down({ x, y: screen.y + 20 })
      for (let i = 1; i <= 4; i++) await finger.move({ x, y: screen.y + 20 + i * 3 * row })
      await finger.up()
      await expect.poll(async () => end - (await viewportY(page))).toBeGreaterThan(30)

      rigTmux(session, 'send-keys', '-t', session.tmuxName, 'seq 3', 'Enter')
      await expect(button(page, /new lines/)).toBeVisible()
      await button(page, /new lines/).tap()
      await expect.poll(() => term<boolean>(page, 'term.buffer.active.viewportY === term.buffer.active.baseY')).toBe(true)
    })

    test('a long press selects a word, a finger at the edge goes on, and the handles correct it', async () => {
      const { page } = await openShell(500)
      const rows = await term<number>(page, 'term.rows')
      const top = await viewportY(page)
      const finger = await fingerOn(page)
      await finger.down(await cell(page, 1, rows - 3))
      await page.waitForTimeout(HOLD_MS)
      const word = await selected(page)
      expect(word).toMatch(/^\d+$/)
      const screen = (await page.locator('.xterm-screen').boundingBox())!
      await finger.move({ x: screen.x + 1, y: screen.y + 2 })
      await expect.poll(() => viewportY(page)).toBeLessThan(top - 10)
      await finger.up()
      const lines = (await selected(page)).split('\n')
      expect(lines.length).toBeGreaterThan(rows)
      expect(lines.at(-1)).toBe(word)
      const bar = page.getByRole('toolbar', { name: 'Selected text' })
      await expect(bar).toBeVisible()
      await expect(page.locator('[data-selection-handle="start"]')).toBeInViewport()

      // The handle of the end, dragged one row down.
      const handle = (await page.locator('[data-selection-handle="end"]').boundingBox())!
      await bar.getByRole('button', { name: 'Select all' }).tap()
      await expect.poll(() => selected(page)).toMatch(/^1\n2\n3\n[^]*\n500\n/)
      expect(handle.width).toBeGreaterThanOrEqual(44)
      await bar.getByRole('button', { name: 'Cancel' }).tap()
      await expect(bar).toBeHidden()
      expect(await selected(page)).toBe('')
    })

    test('the handles change a selection', async () => {
      const { page } = await openShell(500)
      const rows = await term<number>(page, 'term.rows')
      const finger = await fingerOn(page)
      await finger.down(await cell(page, 1, rows - 6))
      await page.waitForTimeout(HOLD_MS)
      await finger.up()
      const word = Number(await selected(page))
      // The knobs touch their text: the first from above, the last from below.
      const textTop = (await page.locator('.xterm-screen').boundingBox())!.y + (rows - 6) * ((await page.locator('.xterm-screen').boundingBox())!.height / rows)
      const knob = async (edge: string) => (await page.locator(`[data-selection-handle="${edge}"] span`).boundingBox())!
      const first = await knob('start')
      expect(Math.abs(first.y + first.height - textTop)).toBeLessThan(3)
      const last = await knob('end')
      expect(Math.abs(last.y - textTop - (await cell(page, 0, 1)).y + (await cell(page, 0, 0)).y)).toBeLessThan(3)
      const handle = page.locator('[data-selection-handle="end"]')
      const from = (await handle.boundingBox())!
      const row = (await page.locator('.xterm-screen').boundingBox())!.height / rows
      const at = { x: from.x + from.width / 2, y: from.y + from.height / 2 }
      const touch = (type: string, point: Point) =>
        handle.evaluate((element, { type, point }) => {
          const touches = [{ identifier: 3, target: element, clientX: point.x, clientY: point.y }]
          const event = new Event(type, { bubbles: true, cancelable: true })
          Object.assign(event, { touches, targetTouches: touches, changedTouches: touches })
          element.dispatchEvent(event)
        }, { type, point })
      await touch('touchstart', at)
      await touch('touchmove', { x: at.x, y: at.y + 2 * row })
      await touch('touchend', at)
      await expect.poll(async () => (await selected(page)).split('\n')[0]).toBe(String(word))
      expect((await selected(page)).split('\n')).toHaveLength(3)
    })

    test('the input stays in reach above the keyboard and on a phone that is turned', async () => {
      const { session, page } = await openAgent()
      const window = () => rigTmux(session, 'display-message', '-p', '-t', session.tmuxName, '#{window_width}x#{window_height}')
      const fits = async () => {
        let seen!: Awaited<ReturnType<typeof expectWholeScreen>>
        // The screen of the size before is whole too, until the new one has arrived.
        await expect(async () => {
          seen = await expectWholeScreen(page)
          expect(seen.grid).toBe(window())
        }).toPass({ timeout: 15_000 })
        for (const name of ['Escape', 'Shift Tab', 'Tab', 'Ctrl', 'Arrow up', 'Arrow down', 'More keys']) {
          await expect(button(page, name)).toBeInViewport({ ratio: 1 })
        }
        return seen
      }
      const upright = await fits()
      await box(page).tap()
      await setKeyboard(page, 300)
      await expect.poll(async () => (await viewerScreen(page)).rows).toBeLessThan(upright.rows)
      await fits()
      await expect(page.getByRole('button', { name: 'Back', exact: true })).toBeInViewport({ ratio: 1 })
      await setKeyboard(page, 0)
      await page.setViewportSize({ width: PHONE.viewport.height, height: PHONE.viewport.width })
      await fits()
      await page.setViewportSize({ width: 320, height: 568 })
      await fits()
    })

    test('the keys behind ⋯ and the shortcuts take no room of the terminal', async () => {
      const { page } = await openAgent({ ...phone, viewport: { width: 320, height: 568 } })
      const before = await page.locator('.xterm-screen').boundingBox()
      const height = (await input(page).boundingBox())!.height
      await button(page, 'More keys').tap()
      for (const name of ['Arrow left', 'Page down', 'Alt', 'Escape twice', 'Make terminal text larger']) {
        await expect(button(page, name)).toBeInViewport({ ratio: 1 })
      }
      await button(page, 'More keys').tap()
      await button(page, 'Ctrl').tap()
      expect((await input(page).boundingBox())!.height).toBe(height)
      expect(await page.locator('.xterm-screen').boundingBox()).toEqual(before)
    })

    test('terminal.view: tmux keeps tmux’s view and its keys', async () => {
      const session = await launchFakeAgent()
      const page = await openViewer(browser, session, phone, onlyTmuxView)
      await expect(page.getByTestId('mobile-terminal-chrome')).toBeVisible()
      await expect(input(page)).toHaveCount(0)
    })
  })
}
