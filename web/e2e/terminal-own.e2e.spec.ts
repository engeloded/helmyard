import { chromium, expect, firefox, test, webkit, type Browser, type BrowserContext, type Page, type WebSocketRoute } from '@playwright/test'
import { agentInput, launchFakeAgent, launchMouseShell, openViewer, rigTmux, type AgentSession } from './agent-terminal'

// The terminal in SessionBay's own view, on a computer: the browser has the history, so it scrolls,
// selects, copies and searches by itself, in a shell as under a full-screen agent.

const DESKTOP = { viewport: { width: 1440, height: 900 } }
const PASTE_START = '\x1b[200~'
const PASTE_END = '\x1b[201~'

/** Keeps what the page copies, which not every engine lets a test read back. */
const recordCopies = (context: BrowserContext) =>
  context.addInitScript(() => {
    const clipboard = navigator.clipboard
    const write = clipboard.writeText.bind(clipboard)
    ;(window as any).__copies = []
    clipboard.writeText = (text: string) => {
      ;(window as any).__copies.push(text)
      return write(text)
    }
  })

const term = <T>(page: Page, read: string): Promise<T> => page.evaluate(`(() => { const term = window.__sessionbayXterm; return ${read} })()`)
const viewportY = (page: Page) => term<number>(page, 'term.buffer.active.viewportY')
const baseY = (page: Page) => term<number>(page, 'term.buffer.active.baseY')
/** The selection as it is copied: without the blanks at the ends of its lines. */
const selected = async (page: Page) => (await term<string>(page, 'term.getSelection()')).replace(/ +$/gm, '')
const copies = (page: Page): Promise<string[]> => page.evaluate(() => (window as any).__copies)
/** The text of one row of the screen. */
const row = (page: Page, n: number) => term<string>(page, `term.buffer.active.getLine(term.buffer.active.viewportY + ${n})?.translateToString(true).trimEnd() ?? ''`)
const allText = (page: Page) =>
  term<string>(page, 'Array.from({ length: term.buffer.active.length }, (_, n) => term.buffer.active.getLine(n).translateToString(true).trimEnd()).join("\\n")')
const bar = (page: Page) => page.locator('[data-terminal-bar]')
const searchBox = (page: Page) => page.getByPlaceholder('Search terminal')
const jump = (page: Page) => page.locator('[data-new-lines]')

async function open(browser: Browser, session: AgentSession, prepare?: (context: BrowserContext) => Promise<unknown>) {
  const page = await openViewer(browser, session, DESKTOP, async (context) => {
    await recordCopies(context)
    await prepare?.(context)
  })
  await expect(page.locator('[data-terminal][data-view="own"]')).toBeVisible()
  return page
}

const send = (session: AgentSession, line: string) => rigTmux(session, 'send-keys', '-t', session.tmuxName, line, 'Enter')
const capture = (session: AgentSession) => rigTmux(session, 'capture-pane', '-p', '-t', session.tmuxName)

/** A shell that has printed the numbers to `last`, with a prompt of its own below. */
async function shellWith(last: number): Promise<AgentSession> {
  const session = await launchMouseShell()
  send(session, `PS1='$ '; clear; printf '\\033[3J'; seq ${last}`)
  await expect.poll(() => capture(session)).toMatch(new RegExp(`^${last}$`, 'm'))
  return session
}

async function openShell(browser: Browser, last: number, prepare?: Parameters<typeof open>[2]) {
  const session = await shellWith(last)
  const page = await open(browser, session, prepare)
  await expect.poll(() => allText(page)).toContain(`\n${last}\n`)
  return { session, page }
}

async function geometry(page: Page) {
  const box = (await page.locator('.xterm-screen').boundingBox())!
  const { cols, rows } = await term<{ cols: number; rows: number }>(page, '({ cols: term.cols, rows: term.rows })')
  return { box, cols, rows, height: box.height / rows, width: box.width / cols }
}

/** The middle of a cell of the screen, counted from 0. */
async function cell(page: Page, col: number, line: number) {
  const { box, width, height } = await geometry(page)
  return { x: box.x + (col + 0.5) * width, y: box.y + (line + 0.5) * height }
}

async function drag(page: Page, from: [number, number], to: [number, number]) {
  const start = await cell(page, ...from)
  const end = await cell(page, ...to)
  await page.mouse.move(start.x, start.y)
  await page.mouse.down()
  await page.mouse.move((start.x + end.x) / 2, (start.y + end.y) / 2)
  await page.mouse.move(end.x, end.y)
  await page.mouse.up()
}

async function scrollUp(page: Page, rows: number) {
  const { box, height } = await geometry(page)
  await page.mouse.move(box.x + 100, box.y + box.height / 2)
  const before = await viewportY(page)
  await page.mouse.wheel(0, -rows * height)
  await expect.poll(() => viewportY(page)).toBeLessThan(before)
}

/** The network between a viewer and the daemon, which can be cut. */
function network() {
  const open: WebSocketRoute[] = []
  return {
    route: (context: BrowserContext) =>
      context.routeWebSocket(/\/terminal\?/, (page) => {
        open.push(page)
        const daemon = page.connectToServer()
        page.onMessage((message) => daemon.send(message))
        daemon.onMessage((message) => page.send(message))
      }),
    drop: () => Promise.all(open.splice(0).map((each) => each.close())),
  }
}

for (const engine of [chromium, firefox, webkit]) {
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

    test('the wheel scrolls the history by its distance, without tmux copy mode', async () => {
      const { session, page } = await openShell(browser, 500)
      const end = await viewportY(page)
      const { box, height } = await geometry(page)
      await page.mouse.move(box.x + 100, box.y + 100)
      await page.mouse.wheel(0, -Math.ceil(20 * height))
      await expect.poll(async () => end - (await viewportY(page))).toBeGreaterThanOrEqual(10)
      await page.waitForTimeout(400)
      expect(end - (await viewportY(page))).toBeLessThanOrEqual(22)
      expect(rigTmux(session, 'display-message', '-p', '-t', session.tmuxName, '#{pane_mode}')).toBe('')
    })

    test('new output leaves a reader where they are, and a button says how much is new', async () => {
      const { session, page } = await openShell(browser, 500)
      await expect(jump(page)).toBeHidden()
      await scrollUp(page, 30)
      await expect(jump(page)).toHaveText(/Latest/)
      await page.waitForTimeout(400)
      const at = await viewportY(page)
      const top = await row(page, 0)
      const grid = (await geometry(page)).rows
      send(session, 'seq 1001 1040')
      await expect(jump(page)).toHaveText(/^4[01] new lines/)
      expect(await viewportY(page)).toBe(at)
      expect(await row(page, 0)).toBe(top)
      // The row above the terminal keeps its height: the agent is not resized by what it shows.
      expect((await geometry(page)).rows).toBe(grid)
      await jump(page).click()
      await expect.poll(async () => (await baseY(page)) - (await viewportY(page))).toBe(0)
      await expect(jump(page)).toBeHidden()
    })

    test('selecting only selects; Ctrl+C copies and ends it, and without a selection interrupts', async () => {
      const { session, page } = await openShell(browser, 100)
      const first = Number(await row(page, 0))
      await drag(page, [0, 0], [10, 2])
      const text = `${first}\n${first + 1}\n${first + 2}`
      expect(await selected(page)).toBe(text)
      await page.waitForTimeout(300)
      expect(await copies(page)).toEqual([])
      await page.keyboard.press('Control+c')
      await expect.poll(() => copies(page)).toEqual([text])
      await expect.poll(() => selected(page)).toBe('')
      await expect(bar(page).getByText('Copied 3 lines')).toBeVisible()
      expect(capture(session)).not.toContain('^C')
      // What was copied is on the clipboard.
      await page.keyboard.press('Control+v')
      await expect.poll(() => capture(session)).toContain(`$ ${first}`)
      await page.keyboard.press('Control+c')
      await expect.poll(() => capture(session)).toContain('^C')
      expect(await copies(page)).toEqual([text])
    })

    test('on a Mac, Cmd+C copies a selection', async () => {
      const { page } = await openShell(browser, 100, (context) =>
        context.addInitScript(() => Object.defineProperty(navigator, 'platform', { value: 'MacIntel' })))
      await drag(page, [0, 1], [10, 1])
      const text = await selected(page)
      await page.keyboard.press('Meta+c')
      await expect.poll(() => copies(page)).toEqual([text])
      await expect.poll(() => selected(page)).toBe('')
      await page.keyboard.press('Meta+f')
      await expect(searchBox(page)).toBeFocused()
    })

    test('paste of several lines arrives as one paste', async () => {
      const session = await launchFakeAgent()
      const page = await open(browser, session)
      await expect.poll(() => allText(page)).toContain('LAST-ROW')
      await drag(page, [0, 1], [10, 2])
      await page.keyboard.press('Control+c')
      await expect.poll(() => copies(page)).toEqual(['line 2\nwide 日本語'])
      // Said once it is on the clipboard.
      await expect(bar(page).getByText('Copied 2 lines')).toBeVisible()
      await page.keyboard.press('Control+v')
      await expect.poll(() => agentInput(session).keys).toBe(`${PASTE_START}line 2\rwide 日本語${PASTE_END}`)
    })

    test('a right click offers Copy, Paste and Select all, and pastes nothing by itself', async () => {
      const session = await launchFakeAgent()
      const page = await open(browser, session)
      await expect.poll(() => allText(page)).toContain('LAST-ROW')
      const at = await cell(page, 20, 5)
      await page.mouse.click(at.x, at.y, { button: 'right' })
      const menu = page.getByRole('menu')
      await expect(menu.getByRole('menuitem')).toHaveText(['Copy', 'Paste', 'Select all'])
      await expect(menu.getByRole('menuitem', { name: 'Copy' })).toHaveAttribute('data-disabled', '')
      await page.keyboard.press('Escape')
      await expect(menu).toBeHidden()
      await page.waitForTimeout(300)
      expect(agentInput(session).keys).toBe('')
      expect(agentInput(session).buttons.filter((button) => button !== 35)).toEqual([])

      await drag(page, [0, 1], [6, 1])
      await page.mouse.click(at.x, at.y, { button: 'right' })
      await menu.getByRole('menuitem', { name: 'Copy' }).click()
      await expect.poll(() => copies(page)).toEqual(['line 2'])
      await page.mouse.click(at.x, at.y, { button: 'right' })
      await menu.getByRole('menuitem', { name: 'Select all' }).click()
      await expect.poll(() => selected(page)).toContain('LAST-ROW')
      // The terminal has the focus again.
      await expect(page.locator('.xterm-helper-textarea')).toBeFocused()
      await page.keyboard.press('Escape')
      expect(await selected(page)).toBe('')
      await page.keyboard.type('k')
      await expect.poll(() => agentInput(session).keys).toBe('k')
    })

    test('a drag past the top or the bottom goes on scrolling', async () => {
      const { page } = await openShell(browser, 500)
      const end = await viewportY(page)
      const { box } = await geometry(page)
      const start = await cell(page, 5, 10)
      await page.mouse.move(start.x, start.y)
      await page.mouse.down()
      await page.mouse.move(start.x, box.y - 30, { steps: 4 })
      await expect.poll(() => viewportY(page)).toBeLessThan(end - 20)
      // Under the terminal, and still in the window.
      await page.mouse.move(start.x, Math.min(box.y + box.height + 40, page.viewportSize()!.height - 2), { steps: 4 })
      await expect.poll(() => viewportY(page)).toBe(end)
      await page.mouse.move(start.x, box.y - 30, { steps: 4 })
      await expect.poll(() => viewportY(page)).toBeLessThan(end - 20)
      await page.mouse.up()
      expect((await selected(page)).split('\n').length).toBeGreaterThan(25)
    })

    test('a selection keeps its text while output comes, and output goes on after it', async () => {
      const { session, page } = await openShell(browser, 100)
      send(session, 'for i in $(seq 200); do echo tick $i; sleep 0.05; done')
      await expect.poll(() => allText(page)).toContain('tick 3')
      await drag(page, [0, 0], [10, 1])
      const marked = await selected(page)
      expect(marked).not.toBe('')
      await expect(bar(page).getByText(/New output waits/)).toBeVisible()
      await expect.poll(() => capture(session), { timeout: 30_000 }).toContain('tick 200')
      expect(await selected(page)).toBe(marked)
      // Scrolling works with a selection, which stays.
      await scrollUp(page, 10)
      expect(await selected(page)).toBe(marked)
      await page.keyboard.press('Escape')
      await expect.poll(() => allText(page)).toContain('tick 200')
      await expect(bar(page).getByText(/New output waits/)).toBeHidden()
    })

    test('a search finds what is in all of the history, with case and patterns', async () => {
      const { session, page } = await openShell(browser, 7000)
      send(session, 'echo Needle; echo needle')
      await expect.poll(() => allText(page)).toContain('\nneedle\n')
      // The first snapshot has the end of the history only.
      expect(await allText(page)).not.toContain('\n100\n')
      await page.keyboard.press('Control+f')
      await expect(searchBox(page)).toBeFocused()
      await expect.poll(() => allText(page)).toContain('\n100\n')
      const found = bar(page).locator('output')
      await bar(page).getByRole('button', { name: 'Toggle regex terminal search' }).click()
      await searchBox(page).fill('^10[01]$')
      await expect(found).toHaveText('2 of 2')
      await expect.poll(() => selected(page)).toBe('101')
      await page.keyboard.press('Enter')
      await expect(found).toHaveText('1 of 2')
      await expect.poll(() => selected(page)).toBe('100')
      await page.keyboard.press('Shift+Enter')
      await expect(found).toHaveText('2 of 2')
      // Marks on the scrollbar, and on the text.
      expect(await page.locator('.xterm-decoration-overview-ruler').count()).toBe(1)

      await searchBox(page).fill('[')
      await expect(found).toHaveText('Invalid regex')
      await expect(searchBox(page)).toHaveAttribute('aria-invalid', 'true')
      await searchBox(page).fill('z*')
      await expect(found).toHaveText('None')
      await bar(page).getByRole('button', { name: 'Toggle regex terminal search' }).click()

      await searchBox(page).fill('needle')
      await expect(found).toHaveText(/ of 4$/)
      await bar(page).getByRole('button', { name: 'Toggle case sensitive terminal search' }).click()
      await expect(found).toHaveText(/ of 2$/)
      await page.keyboard.press('Escape')
      await expect(searchBox(page)).toHaveValue('')
      // No mark stays behind, also none of a line that is gone.
      expect(await term(page, '[...term._core._decorationService.decorations].length')).toBe(0)
      await page.keyboard.press('Control+c')
      await expect.poll(() => capture(session)).toContain('^C')
    })

    test('the top of the history brings the rest of it, and keeps the place', async () => {
      const { page } = await openShell(browser, 7000)
      expect(await allText(page)).not.toContain('\n100\n')
      await term(page, 'term.scrollToLine(0)')
      await expect.poll(() => allText(page)).toContain('\n100\n')
      // The row that was at the top is at the top, with all the older ones above it.
      await expect.poll(async () => Number(await row(page, 0))).toBeGreaterThan(1500)
      expect(await viewportY(page)).toBeGreaterThan(1500)
    })

    test('a selection stays while the rest of the history is loaded', async () => {
      const { page } = await openShell(browser, 7000)
      await drag(page, [0, 0], [10, 2])
      const marked = await selected(page)
      expect(marked).not.toBe('')
      await term(page, 'term.scrollToLine(0)')
      await expect.poll(() => allText(page)).toContain('\n100\n')
      expect(await selected(page)).toBe(marked)
    })

    test('a web address is a link', async () => {
      const { session, page } = await openShell(browser, 20, (context) =>
        context.addInitScript(() => {
          ;(window as any).__opened = []
          window.open = (url) => ((window as any).__opened.push(String(url)), null)
        }))
      send(session, "clear; printf '\\033[3J'; echo https://example.com/docs")
      await expect.poll(() => row(page, 0)).toBe('https://example.com/docs')
      const at = await cell(page, 5, 0)
      await page.mouse.move(at.x - 20, at.y)
      await page.mouse.move(at.x, at.y)
      await expect(page.locator('.xterm-screen.xterm-cursor-pointer, .xterm.xterm-cursor-pointer')).not.toHaveCount(0)
      await page.mouse.click(at.x, at.y)
      await expect.poll(() => page.evaluate(() => (window as any).__opened)).toEqual(['https://example.com/docs'])
    })

    test('a reload and a lost connection bring the history back', async () => {
      const net = network()
      const { session, page } = await openShell(browser, 7000, net.route)
      const cols = await term<number>(page, 'term.cols')
      await page.reload()
      await page.waitForFunction(() => (window as any).__sessionbayXterm)
      // The page may first be drawn at the width from before it measured its own.
      await expect.poll(() => term(page, 'term.cols')).toBe(cols)
      await expect.poll(() => allText(page)).toContain('\n7000\n')
      await term(page, 'term.scrollToLine(0)')
      await expect.poll(() => allText(page)).toContain('\n100\n')
      await term(page, 'term.scrollToLine(300)')
      const top = await row(page, 0)
      await net.drop()
      send(session, 'echo back-$((40+2))')
      await expect.poll(() => allText(page)).toContain('back-42')
      expect(await allText(page)).toContain('\n100\n')
      expect(await row(page, 0)).toBe(top)
    })

    test('a reader keeps their line, and a selection its text, when the width changes', async () => {
      const session = await launchMouseShell()
      send(session, `PS1='$ '; clear; printf '\\033[3J'; for i in $(seq 300); do echo "row $i $(printf 'x%.0s' $(seq 150)) end$i"; done`)
      await expect.poll(() => capture(session)).toContain('row 300 ')
      const page = await open(browser, session)
      await expect.poll(() => allText(page)).toContain('row 300 ')
      await term(page, 'term.scrollToLine(120)')
      const top = (await row(page, 0)).slice(0, 8)
      const cols = () => term<number>(page, 'term.cols')
      await drag(page, [0, 0], [6, 0])
      const marked = await selected(page)
      expect(marked).not.toBe('')
      const wide = await cols()
      await page.setViewportSize({ width: 900, height: 900 })
      // A selection keeps the terminal as it is until it ends.
      await page.waitForTimeout(800)
      expect(await selected(page)).toBe(marked)
      await page.keyboard.press('Escape')
      await expect.poll(cols).toBeLessThan(wide - 20)
      await expect.poll(async () => (await row(page, 0)).slice(0, 8)).toBe(top)
      await page.setViewportSize({ width: 1440, height: 900 })
      await expect.poll(cols).toBe(wide)
      await expect.poll(async () => (await row(page, 0)).slice(0, 8)).toBe(top)
    })

    test('day, night and all seven palettes, with good contrast', async () => {
      const { page } = await openShell(browser, 50)
      const seen = new Set<string>()
      for (const mode of ['light', 'dark']) {
        for (const palette of ['bay', 'fern', 'lichen', 'lagoon', 'iris', 'paper', 'graphite']) {
          await page.evaluate(([mode, palette]) => {
            document.documentElement.classList.remove('light', 'dark')
            document.documentElement.classList.add(mode)
            document.documentElement.dataset.palette = palette
          }, [mode, palette])
          await page.evaluate(() => new Promise(requestAnimationFrame))
          const colours = await term<Record<string, string>>(page, 'term.options.theme')
          const pane = await page.locator('.terminal-own').evaluate((el) => getComputedStyle(el).backgroundColor)
          expect(rgb(pane), `${palette} ${mode}: the pane has the terminal's background`).toEqual(hexToRgb(colours.background))
          // Programs paint with black by night and white by day: text stands on these, and is lifted where it is one.
          expect(await term<number>(page, 'term.options.minimumContrastRatio')).toBe(4.5)
          const paint = colours[mode === 'dark' ? 'black' : 'white']
          expect(contrast(hexToRgb(colours.foreground), hexToRgb(paint)), `${palette} ${mode} on its paint`).toBeGreaterThanOrEqual(7)
          for (const name of ['foreground', 'red', 'green', 'yellow', 'blue', 'magenta', 'cyan', mode === 'dark' ? 'white' : 'black', 'brightBlack', 'cursor']) {
            expect(contrast(hexToRgb(colours[name]), hexToRgb(colours.background)), `${palette} ${mode} ${name}`).toBeGreaterThanOrEqual(4.5)
          }
          const [red, green, yellow] = ['red', 'green', 'yellow'].map((name) => hexToRgb(colours[name]))
          expect(red[0]).toBeGreaterThan(Math.max(red[1], red[2]))
          expect(green[1]).toBeGreaterThan(Math.max(green[0], green[2]))
          expect(Math.min(yellow[0], yellow[1])).toBeGreaterThan(yellow[2])
          seen.add(`${colours.background} ${colours.cursor}`)
        }
      }
      expect(seen.size).toBe(14)
    })

    test('text stays readable on a selection and on the marks of a search, in every palette', async () => {
      const { page } = await openShell(browser, 50)
      for (const mode of ['light', 'dark']) {
        for (const palette of ['fern', 'lichen', 'lagoon', 'iris', 'paper', 'graphite']) {
          await page.evaluate(([mode, palette]) => {
            document.documentElement.classList.remove('light', 'dark')
            document.documentElement.classList.add(mode)
            document.documentElement.dataset.palette = palette
          }, [mode, palette])
          await searchBox(page).fill('')
          await page.evaluate(() => new Promise(requestAnimationFrame))
          const theme = await term<Record<string, string>>(page, 'term.options.theme')
          const ink = hexToRgb(theme.foreground)
          const under = hexToRgb(theme.background)
          // The selection lets the background through.
          const alpha = parseInt(theme.selectionBackground.slice(7), 16) / 255
          const selection = hexToRgb(theme.selectionBackground).map((channel, i) => channel * alpha + under[i] * (1 - alpha))
          expect(contrast(ink, selection), `${palette} ${mode} selection`).toBeGreaterThanOrEqual(4.5)
          await searchBox(page).fill('4')
          await expect(bar(page).locator('output')).toHaveText(/ of /)
          const marks = await term<string[]>(page, '[...term._core._decorationService.decorations].map((each) => each.options.backgroundColor)')
          // The match that is looked at is the selection, with a text colour of its own.
          const { selectionBackground: active, selectionForeground } = await term<Record<string, string>>(page, 'term.options.theme')
          expect(marks.length, `${palette} ${mode} marks`).toBeGreaterThan(0)
          for (const mark of new Set([...marks.filter(Boolean), active.slice(0, 7)])) {
            const text = mark === active.slice(0, 7) ? hexToRgb(selectionForeground) : ink
            expect(contrast(text, hexToRgb(mark)), `${palette} ${mode} mark ${mark}`).toBeGreaterThanOrEqual(4.5)
          }
        }
      }
    })
  })
}

const hexToRgb = (hex: string) => [1, 3, 5].map((at) => parseInt(hex.slice(at, at + 2), 16))
const rgb = (css: string) => css.match(/\d+/g)!.slice(0, 3).map(Number)
function contrast(a: number[], b: number[]) {
  const light = ([r, g, bl]: number[]) => {
    const part = (c: number) => (c /= 255) <= 0.04045 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4
    return 0.2126 * part(r) + 0.7152 * part(g) + 0.0722 * part(bl)
  }
  const [high, low] = [light(a), light(b)].sort((x, y) => y - x)
  return (high + 0.05) / (low + 0.05)
}

test('a server that has only tmux’s view shows that one', async ({ browser }) => {
  const session = await launchMouseShell()
  const page = await openViewer(browser, session, DESKTOP, (context) =>
    context.route(/\/terminal\/check/, async (route) => {
      const answer = await route.fetch()
      await route.fulfill({ response: answer, json: {} })
    }))
  await expect(page.locator('[data-terminal][data-view="tmux"]')).toBeVisible()
  await expect(page.getByRole('button', { name: 'Clear terminal output' })).toBeVisible()
  await page.context().close()
})

test('photos are pasted with the keys', async ({ browser }) => {
  const session = await launchFakeAgent()
  const context = { ...DESKTOP, permissions: ['clipboard-read', 'clipboard-write'] }
  const page = await openViewer(browser, session, context)
  await expect(page.locator('[data-terminal][data-view="own"]')).toBeVisible()
  await expect.poll(() => allText(page)).toContain('LAST-ROW')
  await page.evaluate(async () => {
    const png = 'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg=='
    const bytes = Uint8Array.from(atob(png), (char) => char.charCodeAt(0))
    await navigator.clipboard.write([new ClipboardItem({ 'image/png': new Blob([bytes], { type: 'image/png' }) })])
  })
  await term(page, 'term.focus()')
  await page.keyboard.press('Control+v')
  await expect(bar(page).getByText(/Photo added/)).toBeVisible()
  await expect.poll(() => agentInput(session).keys).toMatch(new RegExp('^\\x1b\\[200~\\/\\S+ \\x1b\\[201~$'))
  await page.context().close()
})
