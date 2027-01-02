import { chromium, devices, expect, test, webkit, type Browser, type BrowserContextOptions, type Page, type WebSocketRoute } from '@playwright/test'
import { agentInput, expectWholeScreen, launchFakeAgent, launchMouseShell, openViewer, tmuxOnTouch, rigTmux, type AgentSession } from './agent-terminal'

// A finger selects in the live terminal by a long press, while tmux and a full-screen agent both
// track the mouse. The agent sees none of it, and nothing is ever pasted by it.

const PHONE = { ...devices['iPhone 13'], defaultBrowserType: undefined, deviceScaleFactor: 1 }
/** Longer than the long press of terminalTouchSelection.ts. */
const HOLD_MS = 700
const TOUCH_PX = 44

for (const engine of [chromium, webkit]) {
  test.describe(engine.name(), () => {
    let browser: Browser
    const pages: Page[] = []
    test.beforeAll(async () => {
      browser = await engine.launch()
    })
    test.afterAll(async () => {
      await browser.close()
    })
    test.afterEach(async () => {
      await Promise.all(pages.splice(0).map((page) => page.context().close()))
    })

    async function open(session: AgentSession, options: BrowserContextOptions = PHONE, prepare?: Parameters<typeof openViewer>[3]) {
      const page = await openViewer(browser, session, options, tmuxOnTouch(options, async (context) => {
        // WebKit cannot let a test read the clipboard, so the page keeps what it copied.
        await context.addInitScript(() => {
          const clipboard = { writeText: async (text: string) => void ((window as any).__copied = text), read: async () => [{ types: ['text/plain'], getType: async () => new Blob(['PASTED']) }] }
          Object.defineProperty(navigator, 'clipboard', { configurable: true, value: clipboard })
        })
        await prepare?.(context)
      }))
      pages.push(page)
      await page.waitForFunction(() => (window as any).__sessionbayXterm.modes.mouseTrackingMode !== 'none')
      return page
    }

    test('a long press selects the word, and Copy copies it and ends the selection', async () => {
      const session = await launchFakeAgent()
      const page = await open(session)
      await page.evaluate(() => {
        const calls: unknown[] = ((window as any).__vibrated = [])
        Object.defineProperty(navigator, 'vibrate', { configurable: true, value: (ms: unknown) => calls.push(ms) })
      })
      const finger = await fingerOn(page)
      await finger.down(await cell(page, 2, 0))
      await expect.poll(() => selected(page)).toBe('FIRST-ROW')
      expect(await page.evaluate(() => (window as any).__vibrated.length)).toBe(1)
      await expect(bar(page)).toBeHidden()
      await finger.up()
      await expect(bar(page)).toBeVisible()
      expect(await copied(page)).toBeUndefined()

      await bar(page).getByRole('button', { name: 'Copy' }).tap()
      await expect(page.getByText('Copied 1 line')).toBeVisible()
      expect(await copied(page)).toBe('FIRST-ROW')
      expect(await selected(page)).toBe('')
      await expect(bar(page)).toBeHidden()
      expect(clicks(session)).toEqual([])
      expect(agentInput(session).keys).toBe('')
      expect(await hasKeyboard(page)).toBe(false)
    })

    test('holding on and dragging extends the selection both ways, and does not scroll', async () => {
      const session = await launchFakeAgent()
      const page = await open(session)
      const finger = await fingerOn(page)
      await hold(page, finger, [1, 4])
      await finger.move(await cell(page, 5, 6))
      await expect.poll(() => selected(page)).toBe('line 5\nline 6\nline 7')
      // Wide characters stay whole.
      await finger.move(await cell(page, 6, 2))
      await expect.poll(() => selected(page)).toBe('日本語 😀 end\nline 4\nline')
      // Beyond the edge it takes the cell that is nearest.
      const { x } = await cell(page, 3, 0)
      await finger.move({ x, y: 1 })
      await expect.poll(() => selected(page)).toMatch(/^ST-ROW offset=0\nline 2\n/)
      await finger.up()
      expect(clicks(session)).toEqual([])
      expect(rigTmux(session, 'capture-pane', '-p', '-t', session.tmuxName)).toContain('FIRST-ROW offset=0')
    })

    test('the handles change the selection, and do not pass each other', async () => {
      const session = await launchFakeAgent()
      const page = await open(session)
      const finger = await fingerOn(page)
      await select(page, finger, [1, 9])
      expect(await selected(page)).toBe('line')
      await moveHandle(page, finger, 'end', [3, 9], [6, 10])
      await expect.poll(() => selected(page)).toBe('line 10\nline 11')
      await expect(bar(page)).toBeVisible()
      await moveHandle(page, finger, 'start', [0, 9], [2, 8])
      await expect.poll(() => selected(page)).toBe('ne 9\nline 10\nline 11')
      await moveHandle(page, finger, 'end', [6, 10], [0, 3])
      await expect.poll(() => selected(page)).toBe('n')
      await bar(page).getByRole('button', { name: 'Copy' }).tap()
      await expect.poll(() => copied(page)).toBe('n')
      expect(clicks(session)).toEqual([])
    })

    test('Select all takes the screen, and Cancel ends the selection', async () => {
      const session = await launchFakeAgent()
      const page = await open(session)
      await select(page, await fingerOn(page), [1, 9])
      await bar(page).getByRole('button', { name: 'Select all' }).tap()
      await expect.poll(() => selected(page)).toMatch(/^FIRST-ROW[^]*LAST-ROW/)
      await expectReachable(page)
      await bar(page).getByRole('button', { name: 'Cancel' }).tap()
      await expect(bar(page)).toBeHidden()
      expect(await selected(page)).toBe('')
      expect(await copied(page)).toBeUndefined()
      expect(clicks(session)).toEqual([])
    })

    test('a tap ends the selection and only the next one is a click; a key and a scroll end it too', async () => {
      const session = await launchFakeAgent()
      const page = await open(session)
      const finger = await fingerOn(page)
      await select(page, finger, [1, 4])
      const { x, y } = await cell(page, 20, 20)
      await tap(page, finger, { x, y })
      await expect.poll(() => selected(page)).toBe('')
      await expect(bar(page)).toBeHidden()
      expect(clicks(session)).toEqual([])
      await page.touchscreen.tap(x, y)
      await expect.poll(() => clicks(session)).toEqual([0, 0])

      await select(page, finger, [1, 4])
      await page.getByRole('button', { name: 'Escape' }).tap()
      await expect(bar(page)).toBeHidden()
      expect(agentInput(session).keys).toBe('')

      await select(page, finger, [1, 4])
      await finger.down({ x, y })
      for (let part = 1; part <= 8; part += 1) {
        await finger.move({ x, y: y - part * 10 })
        await page.waitForTimeout(20)
      }
      await finger.up()
      await expect(bar(page)).toBeHidden()
      await expect.poll(() => clicks(session)).toContain(65)
    })

    test('a long press never pastes, whatever menu event the browser makes of it', async () => {
      const session = await launchFakeAgent()
      const page = await open(session)
      const finger = await fingerOn(page)
      await finger.down(await cell(page, 1, 4))
      await page.waitForTimeout(HOLD_MS)
      const isPrevented = await page.evaluate(() => {
        const event = new MouseEvent('contextmenu', { bubbles: true, cancelable: true, clientX: 60, clientY: 200 })
        document.querySelector('.xterm-screen')!.dispatchEvent(event)
        return event.defaultPrevented
      })
      expect(isPrevented).toBe(true)
      await finger.up()
      await page.waitForTimeout(300)
      expect(agentInput(session).keys).toBe('')
      expect(await selected(page)).toBe('line')
      expect(await hasKeyboard(page)).toBe(false)
    })

    test('a pen that rests on the text never pastes, and the right mouse button still does', async () => {
      const session = await launchFakeAgent()
      const page = await open(session)
      const pressAndAsk = (pointerType: string, button: number) => page.evaluate(({ pointerType, button }) => {
        const screen = document.querySelector('.xterm-screen')!
        const { x, y } = screen.getBoundingClientRect()
        const at = { bubbles: true, cancelable: true, clientX: x + 60, clientY: y + 60, button }
        screen.dispatchEvent(new PointerEvent('pointerdown', { ...at, pointerType }))
        screen.dispatchEvent(new PointerEvent('contextmenu', { ...at, pointerType }))
      }, { pointerType, button })
      await pressAndAsk('pen', 0)
      await page.waitForTimeout(300)
      expect(agentInput(session).keys).toBe('')
      await pressAndAsk('mouse', 2)
      await expect.poll(() => agentInput(session).keys).toContain('PASTED')
    })

    for (const place of ['on the text', 'on a handle'] as const) {
      test(`a touch ${place} whose end never comes does not hold the terminal`, async () => {
        const session = await launchFakeAgent({ repaint: true })
        const page = await open(session)
        const at = await cell(page, 1, 9)
        const shown = () => page.evaluate(() => (window as any).__sessionbayXterm.buffer.active.getLine(0).translateToString(true))
        const grabAndLose = async () => {
          await touchEvent(page, 'touchstart', at)
          await page.waitForTimeout(HOLD_MS)
          if (place === 'on the text') return
          await touchEvent(page, 'touchend')
          const box = (await page.locator('[data-selection-handle=end]').boundingBox())!
          await touchEvent(page, 'touchstart', { x: box.x + 22, y: box.y + 22 })
          await expect(bar(page)).toBeHidden()
        }
        const expectUsable = async () => {
          await expect(bar(page)).toBeHidden()
          const before = await shown()
          await expect.poll(shown).not.toBe(before)
          expect(clicks(session)).toEqual([])
        }
        // The next touch is a tap, which ends the selection. It has the lost one's number.
        await grabAndLose()
        await tapByEvents(page, await cell(page, 20, 20))
        await expectUsable()

        // The page goes away and comes back.
        await grabAndLose()
        await setVisibility(page, 'hidden')
        await setVisibility(page, 'visible')
        await expect(bar(page)).toBeVisible()
        await bar(page).getByRole('button', { name: 'Cancel' }).tap()
        await expectUsable()
      })
    }

    test('a finger that is still selecting when the size changes does not scroll', async () => {
      const session = await launchFakeAgent()
      const page = await open(session)
      const from = await cell(page, 1, 9)
      await touchEvent(page, 'touchstart', from)
      await page.waitForTimeout(HOLD_MS)
      await page.setViewportSize({ width: 375, height: 553 })
      await expectWholeScreen(page)
      for (let part = 1; part <= 10; part += 1) {
        await touchEvent(page, 'touchmove', { x: from.x, y: from.y - part * 12 })
        await page.waitForTimeout(20)
      }
      await touchEvent(page, 'touchend')
      await page.waitForTimeout(400)
      expect(clicks(session)).toEqual([])
      expect(await selected(page)).toBe('')
      // The next touch works.
      await touchEvent(page, 'touchstart', await cell(page, 1, 9))
      await expect.poll(() => selected(page)).toBe('line')
      await touchEvent(page, 'touchend')
      await expect(bar(page)).toBeVisible()
    })

    test('the text stays while the agent prints, and catches up after', async () => {
      const session = await launchFakeAgent({ repaint: true })
      const page = await open(session)
      const finger = await fingerOn(page)
      await hold(page, finger, [1, 5])
      await finger.move(await cell(page, 7, 7))
      const marked = await selected(page)
      expect(marked).toMatch(/^line \d+\nline \d+\nline \d+$/)
      await finger.up()
      const printed = () => Number(/offset=(\d+)/.exec(rigTmux(session, 'capture-pane', '-p', '-t', session.tmuxName))![1])
      const before = printed()
      await expect.poll(printed).toBeGreaterThan(before + 5)
      await expect(page.getByText('New output waits')).toBeVisible()
      expect(await selected(page)).toBe(marked)
      await bar(page).getByRole('button', { name: 'Copy' }).tap()
      await expect.poll(() => copied(page)).toBe(marked)
      await expect(page.getByText('New output waits')).toBeHidden()
      const shown = () => page.evaluate(() => Number((window as any).__sessionbayXterm.buffer.active.getLine(0).translateToString(true).split('=')[1]))
      await expect.poll(shown).toBeGreaterThan(before + 5)
    })

    test('a selection outlives a new connection', async () => {
      const session = await launchFakeAgent({ repaint: true })
      const sockets: WebSocketRoute[] = []
      const page = await open(session, { ...PHONE, serviceWorkers: 'block' }, (context) =>
        context.routeWebSocket(/\/terminal\?/, (socket) => {
          socket.connectToServer()
          sockets.push(socket)
        }))
      await select(page, await fingerOn(page), [1, 5])
      const marked = await selected(page)
      await sockets[0].close()
      await expect.poll(() => sockets.length).toBe(2)
      await expect(page.getByText('New output waits')).toBeVisible()
      expect(await selected(page)).toBe(marked)
      await bar(page).getByRole('button', { name: 'Copy' }).tap()
      await expect.poll(() => copied(page)).toBe(marked)
      await expect(async () => {
        const row = () => page.evaluate(() => (window as any).__sessionbayXterm.buffer.active.getLine(0).translateToString(true))
        const first = await row()
        expect(first).toContain('FIRST-ROW')
        await expect.poll(row, { timeout: 1000 }).not.toBe(first)
      }).toPass()
    })

    test('a new size ends the selection, and the output goes on', async () => {
      const session = await launchFakeAgent()
      const page = await open(session)
      await select(page, await fingerOn(page), [1, 5])
      await page.setViewportSize({ width: PHONE.viewport.height, height: PHONE.viewport.width })
      await expect(bar(page)).toBeHidden()
      await expectWholeScreen(page)
      expect(await selected(page)).toBe('')
    })

    test('selects in a shell', async () => {
      const session = await launchMouseShell()
      rigTmux(session, 'send-keys', '-t', session.tmuxName, 'clear; echo see src/routes/index.ts now', 'Enter')
      const page = await open(session)
      await expect.poll(() => page.evaluate(() => (window as any).__sessionbayXterm.buffer.active.getLine(0).translateToString(true))).toContain('see src')
      await select(page, await fingerOn(page), [8, 0])
      await expect.poll(() => selected(page)).toBe('src/routes/index.ts')
      await expect(bar(page)).toBeVisible()
      // Where there is no text it takes nothing.
      await bar(page).getByRole('button', { name: 'Cancel' }).tap()
      await hold(page, await fingerOn(page), [8, 12]).then((finger) => finger.up())
      await expect(bar(page)).toBeHidden()
      expect(await selected(page)).toBe('')
    })

    const layouts = [
      { name: 'the narrowest phone', viewport: { width: 320, height: 568 }, keyboard: 0 },
      { name: 'sideways', viewport: { width: 640, height: 280 }, keyboard: 0 },
      { name: 'above the keyboard', viewport: { width: 375, height: 553 }, keyboard: 216 },
    ]
    for (const { name, viewport, keyboard } of layouts) {
      test(`the handles and the bar are in reach: ${name}`, async ({}, testInfo) => {
        const session = await launchFakeAgent()
        const page = await open(session, { ...PHONE, viewport })
        if (keyboard) {
          await page.getByRole('textbox', { name: 'Terminal command input' }).tap()
          await page.evaluate((px) => {
            Object.defineProperty(window.visualViewport!, 'height', { configurable: true, value: window.innerHeight - px })
            window.visualViewport!.dispatchEvent(new Event('resize'))
          }, keyboard)
        }
        const { rows } = await expectWholeScreen(page)
        const finger = await fingerOn(page)
        for (const row of [0, Math.floor(rows / 2), rows - 2]) {
          await select(page, finger, [1, row])
          await expectReachable(page)
          // The test's WebKit shows a canvas one drawing late.
          await page.evaluate(() => (window as any).__sessionbayXterm.refresh(0, 0))
          await page.waitForTimeout(100)
          await page.screenshot({ path: testInfo.outputPath(`row-${row}.png`) })
          await bar(page).getByRole('button', { name: 'Select all' }).tap()
          await expectReachable(page)
          await page.screenshot({ path: testInfo.outputPath('all.png') })
          await bar(page).getByRole('button', { name: 'Cancel' }).tap()
          // The keyboard stays as it was.
          expect(await hasKeyboard(page)).toBe(keyboard > 0)
        }
        expect(clicks(session)).toEqual([])
      })
    }

    test('the text view leaves the finger to the browser, and copies what is selected', async ({}, testInfo) => {
      const session = await launchFakeAgent()
      const page = await open(session, { ...PHONE, viewport: { width: 320, height: 568 } })
      await page.getByRole('button', { name: 'Copy terminal text' }).tap()
      const sheet = page.getByRole('dialog', { name: 'Terminal text' })
      const text = sheet.locator('pre')
      await expect(text).toContainText('LAST-ROW')
      const copySelection = sheet.getByRole('button', { name: 'Copy selection' })
      await expect(copySelection).toBeDisabled()

      // The browser extends a selection with the finger only if the page does not cancel its moves.
      const cancelled = await text.evaluate((element) => {
        const touch = (type: string, x: number, y: number) => {
          const event = new Event(type, { bubbles: true, cancelable: true })
          const touches = [{ identifier: 1, target: element, clientX: x, clientY: y }]
          Object.assign(event, { touches, changedTouches: touches, targetTouches: touches })
          element.dispatchEvent(event)
          return event.defaultPrevented
        }
        return [touch('touchstart', 60, 300), touch('touchmove', 120, 300), touch('touchmove', 120, 340), touch('touchmove', 40, 200)]
      })
      expect(cancelled).toEqual([false, false, false, false])

      await text.evaluate((element) => {
        const node = element.firstChild as Text
        const start = node.data.indexOf('line 4')
        document.getSelection()!.setBaseAndExtent(node, start, node, start + 'line 4\nline 5'.length)
      })
      await expect(copySelection).toBeEnabled()
      await sheet.evaluate((element) => Promise.all(element.getAnimations().map(({ finished }) => finished)))
      await page.screenshot({ path: testInfo.outputPath('text-view.png') })
      // The finger may leave the text while it selects: what is in it counts.
      await text.evaluate((element) => {
        const node = element.firstChild as Text
        const buttons = element.nextElementSibling!
        document.getSelection()!.setBaseAndExtent(node, node.data.indexOf('LAST-ROW'), buttons, buttons.childNodes.length)
      })
      await expect(copySelection).toBeEnabled()
      await copySelection.tap()
      await expect.poll(() => copied(page)).toMatch(/^LAST-ROW \d+x\d+\s*$/)
      await page.getByRole('button', { name: 'Copy terminal text' }).tap()
      await expect(text).toContainText('LAST-ROW')
      await text.evaluate((element) => {
        const node = element.firstChild as Text
        const start = node.data.indexOf('line 4')
        document.getSelection()!.setBaseAndExtent(node, start, node, start + 'line 4\nline 5'.length)
      })
      // A phone drops the selection as soon as the finger lands on the button.
      await page.evaluate(() => document.addEventListener('pointerdown', () => document.getSelection()!.removeAllRanges(), { once: true }))
      await copySelection.tap()
      await expect(page.getByText('Copied 2 lines')).toBeVisible()
      expect(await copied(page)).toBe('line 4\nline 5')
    })
  })
}

type Point = { x: number; y: number }

interface Finger {
  down: (at: Point) => Promise<void>
  move: (at: Point) => Promise<void>
  up: () => Promise<void>
}

/** Chromium makes real touches. WebKit has no way to, so there they are events with the same fields. */
async function fingerOn(page: Page): Promise<Finger> {
  if (page.context().browser()!.browserType().name() === 'chromium') {
    const cdp = await page.context().newCDPSession(page)
    const send = (type: 'touchStart' | 'touchMove' | 'touchEnd', touchPoints: Point[]) => cdp.send('Input.dispatchTouchEvent', { type, touchPoints })
    return {
      down: async (at) => void (await send('touchStart', [at])),
      move: async (at) => void (await send('touchMove', [at])),
      up: async () => void (await send('touchEnd', [])),
    }
  }
  return {
    down: (at) => touchEvent(page, 'touchstart', at),
    move: (at) => touchEvent(page, 'touchmove', at),
    up: () => touchEvent(page, 'touchend'),
  }
}

/** One touch as events, which can also go without an end. */
function touchEvent(page: Page, type: string, at?: Point): Promise<void> {
  return page.evaluate(({ type, at }) => {
    const state = window as unknown as { __touched?: Element }
    if (type === 'touchstart') {
      state.__touched = document.elementFromPoint(at!.x, at!.y)!
      state.__touched.dispatchEvent(new PointerEvent('pointerdown', { bubbles: true, pointerType: 'touch', clientX: at!.x, clientY: at!.y }))
    }
    const touches = at ? [{ identifier: 7, target: state.__touched, clientX: at.x, clientY: at.y }] : []
    const event = new Event(type, { bubbles: true, cancelable: true })
    Object.assign(event, { touches, targetTouches: touches, changedTouches: at ? touches : [{ identifier: 7 }] })
    state.__touched!.dispatchEvent(event)
  }, { type, at })
}

async function tapByEvents(page: Page, at: Point): Promise<void> {
  await touchEvent(page, 'touchstart', at)
  await touchEvent(page, 'touchend')
}

function setVisibility(page: Page, state: 'hidden' | 'visible'): Promise<void> {
  return page.evaluate((value) => {
    Object.defineProperty(document, 'visibilityState', { configurable: true, value })
    Object.defineProperty(document, 'hidden', { configurable: true, value: value === 'hidden' })
    document.dispatchEvent(new Event('visibilitychange'))
  }, state)
}

/** The middle of a cell, counted from 0. */
function cell(page: Page, col: number, row: number): Promise<Point> {
  return page.evaluate(({ col, row }) => {
    const { cols, rows } = (window as any).__sessionbayXterm
    const box = document.querySelector('.xterm-screen')!.getBoundingClientRect()
    return { x: box.x + ((col + 0.5) * box.width) / cols, y: box.y + ((row + 0.5) * box.height) / rows }
  }, { col, row })
}

async function hold(page: Page, finger: Finger, at: [number, number]): Promise<Finger> {
  await finger.down(await cell(page, ...at))
  await page.waitForTimeout(HOLD_MS)
  return finger
}

async function select(page: Page, finger: Finger, at: [number, number]): Promise<void> {
  await hold(page, finger, at)
  await finger.up()
  await expect(bar(page)).toBeVisible()
}

async function tap(page: Page, finger: Finger, at: Point): Promise<void> {
  await finger.down(at)
  await page.waitForTimeout(50)
  await finger.up()
}

/** Drags a handle by the way from one cell to another. */
async function moveHandle(page: Page, finger: Finger, edge: 'start' | 'end', from: [number, number], to: [number, number]): Promise<void> {
  const box = (await page.locator(`[data-selection-handle=${edge}]`).boundingBox())!
  const grip = { x: box.x + box.width / 2, y: box.y + box.height / 2 }
  const [a, b] = [await cell(page, ...from), await cell(page, ...to)]
  await finger.down(grip)
  await finger.move({ x: grip.x + (b.x - a.x) / 2, y: grip.y + (b.y - a.y) / 2 })
  await finger.move({ x: grip.x + b.x - a.x, y: grip.y + b.y - a.y })
  await page.waitForTimeout(100)
  await finger.up()
}

/** Whether a finger hits both handles and each button, at their full size. */
async function expectReachable(page: Page): Promise<void> {
  await expect(bar(page)).toBeVisible()
  const targets = await page.evaluate(() =>
    [...document.querySelectorAll('[data-selection-handle], [aria-label="Selected text"] button')].map((element) => {
      const { left, top, right, bottom, width, height } = element.getBoundingClientRect()
      const [x, y] = [(left + right) / 2, (top + bottom) / 2]
      // The bar's corners are round.
      const edges = [[x, y], [left + 2, y], [right - 2, y], [x, top + 2], [x, bottom - 2]]
      const isHit = edges.every(([x, y]) => element.contains(document.elementFromPoint(x, y)))
      return { name: element.textContent || element.getAttribute('data-selection-handle'), width, height, isHit }
    }))
  expect(targets.map(({ name }) => name)).toEqual(['start', 'end', 'Copy', 'Select all', 'Cancel'])
  for (const target of targets) {
    expect(target).toMatchObject({ isHit: true })
    expect(Math.min(target.width, target.height)).toBeGreaterThanOrEqual(TOUCH_PX)
  }
}

const bar = (page: Page) => page.getByRole('toolbar', { name: 'Selected text' })
const selected = (page: Page): Promise<string> => page.evaluate(() => (window as any).__sessionbayXterm.getSelection())
const copied = (page: Page): Promise<string | undefined> => page.evaluate(() => (window as any).__copied)
const clicks = (session: AgentSession) => agentInput(session).buttons.filter((button) => button !== 35)
const hasKeyboard = (page: Page) => page.evaluate(() => document.activeElement?.matches('input, textarea') ?? false)
