import { devices, expect, firefox, test, webkit, type Browser, type BrowserContextOptions, type Page } from '@playwright/test'
import { agentInput, launchFakeAgent, launchMouseShell, openViewer, tmuxOnTouch, rigTmux, type AgentSession } from './agent-terminal'
import { copyMarked, OWN_VIEW, useTool, waitForTerminal } from './terminal-view'

// Copy and paste by what a user already tries, while tmux and a full-screen agent both track
// the mouse. Firefox and WebKit cannot grant the clipboard to a test, so what was copied is
// read back there by pasting it.

const DESKTOP = { viewport: { width: 1440, height: 900 } }
const WITH_CLIPBOARD = { ...DESKTOP, permissions: ['clipboard-read', 'clipboard-write'] }
const PHONE = { ...devices['iPhone 13'], defaultBrowserType: undefined, deviceScaleFactor: 1 }
const SMALL_PHONE = { ...PHONE, viewport: { width: 320, height: 568 } }

const PASTE_START = '\x1b[200~'
const PASTE_END = '\x1b[201~'
const bracketed = (text: string) => PASTE_START + text.replace(/\n/g, '\r') + PASTE_END

const pages: Page[] = []
const browsers: Browser[] = []
async function open(browser: Browser, session: AgentSession, options: BrowserContextOptions = WITH_CLIPBOARD, prepare?: Parameters<typeof openViewer>[3]) {
  const page = await openViewer(browser, session, options, tmuxOnTouch(options, prepare))
  pages.push(page)
  await waitForTerminal(page)
  return page
}
async function launch(type: typeof firefox) {
  const browser = await type.launch()
  browsers.push(browser)
  return browser
}
test.afterEach(async () => {
  await Promise.all(pages.splice(0).map((page) => page.context().close()))
  await Promise.all(browsers.splice(0).map((browser) => browser.close()))
})

/** The middle of a cell, counted from 0. */
async function cell(page: Page, col: number, row: number) {
  const box = (await page.locator('.xterm-screen').boundingBox())!
  const { cols, rows } = await page.evaluate(() => {
    const { cols, rows } = (window as any).__sessionbayXterm
    return { cols, rows }
  })
  return { x: box.x + ((col + 0.5) * box.width) / cols, y: box.y + ((row + 0.5) * box.height) / rows }
}

async function press(page: Page, from: [number, number], to: [number, number]) {
  const start = await cell(page, ...from)
  const end = await cell(page, ...to)
  await page.mouse.move(start.x, start.y)
  await page.mouse.down()
  await page.mouse.move((start.x + end.x) / 2, (start.y + end.y) / 2)
  await page.mouse.move(end.x, end.y)
}

async function drag(page: Page, from: [number, number], to: [number, number]) {
  await press(page, from, to)
  await page.mouse.up()
}

const selected = (page: Page): Promise<string> => page.evaluate(() => (window as any).__sessionbayXterm.getSelection())
const clipboard = (page: Page) => page.evaluate(() => navigator.clipboard.readText())
const setClipboard = (page: Page, text: string) => page.evaluate((value) => navigator.clipboard.writeText(value), text)
const refuseClipboard = (page: Page) => page.evaluate(() => {
  const refuse = () => Promise.reject(new DOMException('denied', 'NotAllowedError'))
  Object.defineProperty(navigator, 'clipboard', { configurable: true, value: { read: refuse, writeText: refuse } })
})
const presses = (session: AgentSession) => agentInput(session).buttons.filter((button) => button !== 35)
/** tmux's view pastes at a right click, the own view from the menu that it opens. */
async function rightClickPaste(page: Page, x: number, y: number) {
  await page.mouse.click(x, y, { button: 'right' })
  if (OWN_VIEW) await page.getByRole('menuitem', { name: 'Paste' }).click()
}
const status = (page: Page) => page.getByRole('status').filter({ hasText: /\S/ })

test.describe('copy with a mouse', () => {
  let session: AgentSession
  test.beforeEach(async () => {
    session = await launchFakeAgent()
  })

  test('a plain drag selects and copies, and the agent gets none of it', async ({ browser }) => {
    const page = await open(browser, session)
    await drag(page, [0, 0], [6, 2])
    await copyMarked(page)
    await expect(page.getByText('Copied 3 lines')).toBeVisible()
    expect(await clipboard(page)).toBe('FIRST-ROW offset=0\nline 2\nwide 日')
    expect(presses(session)).toEqual([])
    // The mouse moves on: the selection stays, though the agent follows the bare mouse.
    const { x, y } = await cell(page, 30, 12)
    await page.mouse.move(x, y, { steps: 5 })
    if (!OWN_VIEW) expect(await selected(page)).toContain('FIRST-ROW')
    await expect(page.getByText('Copied 3 lines')).toBeHidden()
  })

  test('wide characters and emoji are copied whole', async ({ browser }) => {
    const page = await open(browser, session)
    await drag(page, [0, 2], [40, 2])
    await copyMarked(page)
    await expect.poll(() => clipboard(page)).toBe('wide 日本語 😀 end')
  })

  test('a click and the wheel reach the agent, each once', async ({ browser }) => {
    const page = await open(browser, session)
    const { x, y } = await cell(page, 5, 5)
    await page.mouse.click(x, y)
    await expect.poll(() => presses(session)).toEqual([0, 0])
    expect(await selected(page)).toBe('')
    await page.mouse.wheel(0, 120)
    await expect.poll(() => presses(session).slice(2).every((button) => button === 65) && presses(session).length > 2).toBe(true)
    await page.keyboard.type('k')
    await expect.poll(() => agentInput(session).keys).toBe('k')
  })

  test('Shift and drag, a double click and a triple click select too', async ({ browser }) => {
    const page = await open(browser, session)
    await page.keyboard.down('Shift')
    await drag(page, [0, 1], [9, 1])
    await page.keyboard.up('Shift')
    await copyMarked(page)
    await expect.poll(() => clipboard(page)).toBe('line 2')
    const { x, y } = await cell(page, 2, 0)
    await page.mouse.click(x, y, { clickCount: 2 })
    await copyMarked(page)
    await expect.poll(() => clipboard(page)).toBe('FIRST-ROW')
    await page.mouse.click(x, y, { clickCount: 3 })
    await copyMarked(page)
    await expect.poll(() => clipboard(page)).toBe('FIRST-ROW offset=0')
  })

  test('Ctrl+C copies a selection once, and otherwise interrupts', async ({ browser }) => {
    const page = await open(browser, session)
    for (const keys of ['Control+c', 'Control+Shift+C', 'Control+Insert']) {
      await drag(page, [0, 1], [9, 1])
      if (!OWN_VIEW) await expect.poll(() => clipboard(page)).toBe('line 2')
      await setClipboard(page, 'other')
      await page.keyboard.press(keys)
      await expect.poll(() => clipboard(page)).toBe('line 2')
      await expect.poll(() => selected(page)).toBe('')
    }
    expect(agentInput(session).keys).toBe('')
    await page.keyboard.press('Control+Shift+C')
    const sheet = page.getByRole('dialog', { name: 'Terminal text' })
    await expect(sheet.locator('pre')).toContainText('LAST-ROW')
    await expect(sheet).toContainText('Only the current screen is available')
    await page.keyboard.press('Escape')
    await expect(sheet).toBeHidden()
    expect(agentInput(session).keys).toBe('')
    await page.keyboard.press('Control+c')
    await expect.poll(() => agentInput(session).keys).toBe('\x03')
  })

  test('on a Mac, Cmd+C without a selection shows the text of a shell with its scrollback', async ({ browser }) => {
    const shell = await launchMouseShell()
    rigTmux(shell, 'send-keys', '-t', shell.tmuxName, 'seq 1001 1200', 'Enter')
    const page = await open(browser, shell, WITH_CLIPBOARD, (context) =>
      context.addInitScript(() => Object.defineProperty(navigator, 'platform', { value: 'MacIntel' })))
    await page.evaluate(() => (window as any).__sessionbayXterm.focus())
    await page.keyboard.press('Meta+c')
    const sheet = page.getByRole('dialog', { name: 'Terminal text' })
    await expect(sheet.locator('pre')).toContainText('1001')
    await expect(sheet).not.toContainText('Only the current screen')
    await page.keyboard.press('Escape')
    await expect(sheet).toBeHidden()
    await expect(page.locator('.xterm-helper-textarea')).toBeFocused()
  })

  test('the toolbar copies the selection, or shows all the text', async ({ browser }) => {
    const page = await open(browser, session)
    const copy = page.getByRole('button', { name: 'Copy terminal text' })
    // The own view says it in a tooltip of its own.
    if (!OWN_VIEW) await expect(copy).toHaveAttribute('title', /Ctrl\+C/)
    await drag(page, [0, 1], [9, 1])
    await setClipboard(page, 'other')
    await copy.click()
    await expect.poll(() => clipboard(page)).toBe('line 2')
    await copy.click()
    const sheet = page.getByRole('dialog', { name: 'Terminal text' })
    await expect(sheet.locator('pre')).toContainText('LAST-ROW')
    await sheet.getByRole('button', { name: 'Copy all' }).click()
    await expect(sheet).toBeHidden()
    expect(await clipboard(page)).toMatch(/^FIRST-ROW offset=0\nline 2\n/)
    await page.keyboard.type('k')
    await expect.poll(() => agentInput(session).keys).toBe('k')
  })

  test('a refused clipboard still copies, or says that it did not', async ({ browser }) => {
    const page = await open(browser, session)
    await refuseClipboard(page)
    await drag(page, [0, 1], [9, 1])
    await copyMarked(page)
    await expect(page.getByText('Copied 1 line')).toBeVisible()
    await page.keyboard.press('Control+v')
    await expect.poll(() => agentInput(session).keys).toBe(bracketed('line 2'))
    await page.evaluate(() => {
      document.execCommand = () => false
    })
    await drag(page, [0, 1], [9, 1])
    await copyMarked(page)
    await expect(status(page)).toContainText('did not let this page copy')
  })
})

test.describe('what looks like a selection but is none', () => {
  let session: AgentSession
  test.beforeEach(async () => {
    session = await launchFakeAgent()
  })
  const interrupts = async (page: Page) => {
    await page.keyboard.press('Control+c')
    await expect.poll(() => JSON.stringify(agentInput(session).keys)).toBe(JSON.stringify('\x03'))
  }

  test('a drag over blank cells leaves the clipboard and Ctrl+C alone', async ({ browser }) => {
    const page = await open(browser, session)
    await setClipboard(page, 'mine')
    await drag(page, [40, 5], [60, 5])
    expect(await selected(page)).toBe('')
    await interrupts(page)
    expect(await clipboard(page)).toBe('mine')
  })

  test('Ctrl+C ends a selection that the browser refuses to copy, and then interrupts', async ({ browser }) => {
    const page = await open(browser, session)
    await refuseClipboard(page)
    await page.evaluate(() => {
      document.execCommand = () => false
    })
    await drag(page, [0, 1], [9, 1])
    if (!OWN_VIEW) await page.getByRole('button', { name: 'Dismiss' }).click()
    await page.keyboard.press('Control+c')
    await expect(status(page)).toContainText('did not let this page copy')
    expect(await selected(page)).toBe('')
    expect(agentInput(session).keys).toBe('')
    await interrupts(page)
  })

  test('a click with a shaking hand, or that comes back, is a click', async ({ browser }) => {
    const page = await open(browser, session)
    await setClipboard(page, 'mine')
    const { x, y } = await cell(page, 2, 1)
    for (const [index, away] of [5, 40].entries()) {
      await page.mouse.move(x, y)
      await page.mouse.down()
      await page.mouse.move(x + away, y + 3)
      if (away > 10) await page.mouse.move(x, y)
      await page.mouse.up()
      await expect.poll(() => presses(session)).toEqual(Array(2 * (index + 1)).fill(0))
      expect(await selected(page)).toBe('')
    }
    expect(await clipboard(page)).toBe('mine')
  })

  test('a drag ends where the button is seen to be up', async ({ browser }) => {
    const page = await open(browser, session)
    await press(page, [0, 1], [9, 1])
    const { x, y } = await cell(page, 20, 8)
    await page.evaluate(([clientX, clientY]) => {
      document.elementFromPoint(clientX, clientY)!.dispatchEvent(new MouseEvent('mousemove', { bubbles: true, clientX, clientY, buttons: 0 }))
    }, [x, y])
    if (OWN_VIEW) await expect.poll(() => selected(page)).toBe('line 2')
    await copyMarked(page)
    await expect(page.getByText('Copied 1 line')).toBeVisible()
    expect(await clipboard(page)).toBe('line 2')
    // In the own view Ctrl+C has ended the selection, and Escape would reach the agent.
    if (!OWN_VIEW) await page.keyboard.press('Escape')
    await page.mouse.up()
    await interrupts(page)
  })

  test('a search match does not turn Ctrl+C into a copy', async ({ browser }) => {
    const page = await open(browser, session)
    await setClipboard(page, 'mine')
    await page.getByPlaceholder('Search terminal').fill('line 4')
    await page.keyboard.press('Enter')
    await expect.poll(() => selected(page)).toBe('line 4')
    await page.evaluate(() => (window as any).__sessionbayXterm.focus())
    await interrupts(page)
    expect(await clipboard(page)).toBe('mine')
  })

  test('Clear ends the selection', async ({ browser }) => {
    const page = await open(browser, session)
    await drag(page, [0, 1], [9, 1])
    await useTool(page, 'Clear terminal output')
    expect(await selected(page)).toBe('')
    await interrupts(page)
  })

  test('Ctrl+V on an empty clipboard sends nothing', async ({ browser }) => {
    const page = await open(browser, session)
    await page.evaluate(() => {
      const event = new ClipboardEvent('paste', { clipboardData: new DataTransfer(), bubbles: true, cancelable: true })
      document.querySelector('.xterm-helper-textarea')!.dispatchEvent(event)
    })
    await expect(status(page)).toContainText('no text or photo on the clipboard')
    await interrupts(page)
  })
})

test('pausing the output during a selection leaves no note that Escape cannot clear', async ({ browser }) => {
  const session = await launchFakeAgent({ repaint: true })
  const page = await open(browser, session)
  const note = page.getByText('New output waits')
  await drag(page, [0, 4], [30, 6])
  await expect(note).toBeVisible()
  await useTool(page, 'Pause terminal output')
  await expect(note).toBeHidden()
  await page.evaluate(() => (window as any).__sessionbayXterm.focus())
  await page.keyboard.press('Escape')
  expect(await selected(page)).toBe('')
  await useTool(page, 'Resume terminal output')
  await expect(note).toBeHidden()
  expect(agentInput(session).keys).toBe('')
})

test('what is sent to a scrolled-up shell arrives at its prompt, complete', async ({ browser }) => {
  const session = await launchMouseShell()
  rigTmux(session, 'send-keys', '-t', session.tmuxName, 'clear; seq 200', 'Enter')
  // tmux's copy mode is of tmux's view, which a server without a stream shows. The own view's
  // scrolling is in terminal-own.e2e.spec.ts.
  const page = await open(browser, session, WITH_CLIPBOARD, (context) =>
    context.route(/\/terminal\/check/, async (route) => route.fulfill({ response: await route.fetch(), json: {} })))
  const mode = () => rigTmux(session, 'display-message', '-p', '-t', session.tmuxName, '#{pane_mode}')
  const screen = () => rigTmux(session, 'capture-pane', '-p', '-t', session.tmuxName)
  const { x, y } = await cell(page, 5, 5)
  const scrollUp = async () => {
    await page.mouse.move(x, y)
    // As a user does. Right after a key, more of the same wheel is the rest of the last swipe.
    await page.waitForTimeout(150)
    await page.mouse.wheel(0, -400)
    await expect.poll(mode).toBe('copy-mode')
  }
  await page.locator('.xterm-screen').click()

  await scrollUp()
  await page.keyboard.press('PageUp')
  await page.keyboard.press('ArrowUp')
  expect(mode()).toBe('copy-mode')
  await page.keyboard.type('echo quick-$((40+2))')
  await expect.poll(screen).toContain('$ echo quick-$((40+2))')
  await scrollUp()
  await page.keyboard.press('Enter')
  await expect.poll(screen).toContain('quick-42')

  await scrollUp()
  await setClipboard(page, 'echo pasted\necho lines')
  await page.keyboard.press('Control+v')
  await expect.poll(screen).toMatch(/\$ echo pasted\s+echo lines/)
  await page.keyboard.press('Control+c')

  await scrollUp()
  await page.keyboard.press('Escape')
  await expect.poll(mode).toBe('')
})

test('text that is selected stays the same while the agent prints', async ({ browser }) => {
  const session = await launchFakeAgent({ repaint: true })
  const page = await open(browser, session)
  await press(page, [0, 4], [30, 6])
  const marked = await selected(page)
  expect(marked).toMatch(/^line \d+\nline \d+\nline \d+$/)
  const agentAt = () => rigTmux(session, 'capture-pane', '-p', '-t', session.tmuxName).split('\n')[0]
  const before = agentAt()
  await expect.poll(agentAt).not.toBe(before)
  await expect(page.getByText('New output waits')).toBeVisible()
  expect(await selected(page)).toBe(marked)
  await page.mouse.up()
  await copyMarked(page)
  await expect.poll(() => clipboard(page)).toBe(marked)
  if (!OWN_VIEW) await page.keyboard.press('Escape')
  await expect(page.getByText('New output waits')).toBeHidden()
  // It catches up with what the agent printed meanwhile.
  const shown = () => page.evaluate(() => Number((window as any).__sessionbayXterm.buffer.active.getLine(0).translateToString(true).split('=')[1]))
  await expect.poll(shown).toBeGreaterThan(Number(before.split('=')[1]) + 5)
  expect(agentInput(session).keys).toBe('')
})

test.describe('paste', () => {
  const TEXT = 'one\ntwo'

  test('every paste gesture arrives once and marked as a paste', async ({ browser }) => {
    const session = await launchFakeAgent()
    const page = await open(browser, session)
    await page.locator('.xterm-screen').click({ position: { x: 60, y: 60 } })
    await setClipboard(page, TEXT)
    let expected = ''
    const { x, y } = await cell(page, 5, 5)
    const gestures = [
      () => page.keyboard.press('Control+v'),
      () => page.keyboard.press('Control+Shift+V'),
      () => page.keyboard.press('Shift+Insert'),
      () => rightClickPaste(page, x, y),
      () => page.getByRole('button', { name: 'Paste into the terminal' }).click(),
    ]
    for (const gesture of gestures) {
      await gesture()
      expected += bracketed(TEXT)
      await expect.poll(() => agentInput(session).keys).toBe(expected)
    }
    // Typed after the last paste: nothing else came in between, and the terminal has the focus.
    await page.keyboard.type('k')
    await expect.poll(() => agentInput(session).keys).toBe(`${expected}k`)
    expect(presses(session)).toEqual([0, 0])
  })

  test('a shell does not run pasted lines, nor does tmux open its menu', async ({ browser }) => {
    const session = await launchMouseShell()
    const page = await open(browser, session)
    const screen = () => rigTmux(session, 'capture-pane', '-p', '-t', session.tmuxName)
    await page.locator('.xterm-screen').click()
    const inScreen = (await cell(page, 5, 5))
    for (const gesture of [() => page.keyboard.press('Control+v'), () => rightClickPaste(page, inScreen.x, inScreen.y)]) {
      await setClipboard(page, 'echo ran-$((1+1))\necho also-$((2+2))\n')
      await gesture()
      await expect.poll(screen).toContain('also-$((2+2))')
      await page.keyboard.type('#')
      await expect.poll(screen).toContain('#')
      expect(screen()).not.toMatch(/ran-2|also-4|Kill|Respawn/)
      await page.keyboard.press('Control+c')
      rigTmux(session, 'send-keys', '-t', session.tmuxName, 'clear', 'Enter')
      await expect.poll(screen).not.toContain('also')
    }
  })

  test('a refused read is explained', async ({ browser }) => {
    const session = await launchFakeAgent()
    const page = await open(browser, session)
    await refuseClipboard(page)
    await page.getByRole('button', { name: 'Paste into the terminal' }).click()
    await expect(status(page)).toContainText('Press Ctrl+V instead')
  })
})

// With `mouse on`, tmux would paste its own buffer, which every session shares.
test('a middle click pastes nothing of tmux, and leaves the browser its own paste', async ({ browser }) => {
  const session = await launchMouseShell()
  const page = await open(browser, session)
  rigTmux(session, 'set-buffer', 'FROM-ANOTHER-SESSION')
  await page.evaluate(() => {
    const prevented: boolean[] = ((window as any).__middle = [])
    window.addEventListener('mousedown', (event) => event.button === 1 && setTimeout(() => prevented.push(event.defaultPrevented)), true)
  })
  const { x, y } = await cell(page, 5, 5)
  await page.mouse.click(x, y, { button: 'middle' })
  await page.waitForTimeout(500)
  expect(rigTmux(session, 'capture-pane', '-p', '-t', session.tmuxName)).not.toContain('FROM-ANOTHER-SESSION')
  // A browser pastes its primary selection only where the press was not prevented.
  expect(await page.evaluate(() => (window as any).__middle)).toEqual([false])
})

test('a shell line that wraps is copied as one', async ({ browser }) => {
  const session = await launchMouseShell()
  const page = await open(browser, session)
  const cols = await page.evaluate(() => (window as any).__sessionbayXterm.cols)
  await page.locator('.xterm-screen').click()
  await page.keyboard.type(`clear; printf 'w%.0s' $(seq ${cols + 20}); echo; echo next\n`)
  const row = (n: number) => page.evaluate((i) => (window as any).__sessionbayXterm.buffer.active.getLine(i).translateToString(true), n)
  await expect.poll(() => row(2)).toBe('next')
  await drag(page, [0, 0], [30, 2])
  await copyMarked(page)
  await expect.poll(() => clipboard(page)).toBe(`${'w'.repeat(cols + 20)}\nnext`)
})

for (const type of [firefox, webkit]) {
  test(`${type.name()}: drag to copy, then paste with the keys`, async () => {
    const session = await launchFakeAgent()
    const page = await open(await launch(type), session, DESKTOP)
    await drag(page, [0, 0], [9, 1])
    await copyMarked(page)
    await expect(page.getByText('Copied 2 lines')).toBeVisible()
    if (!OWN_VIEW) await page.keyboard.press('Escape')
    await page.keyboard.press('Control+v')
    await expect.poll(() => agentInput(session).keys).toBe(bracketed('FIRST-ROW offset=0\nline 2'))
    expect(presses(session)).toEqual([])
    await page.mouse.click(400, 500)
    await expect.poll(() => presses(session)).toEqual([0, 0])
  })
}

test.describe('phone', () => {
  test('Copy shows the text with its scrollback as ordinary text', async ({ browser }) => {
    const session = await launchMouseShell()
    rigTmux(session, 'send-keys', '-t', session.tmuxName, 'clear; seq 300', 'Enter')
    const page = await open(browser, session, { ...PHONE, permissions: WITH_CLIPBOARD.permissions })
    await page.getByRole('button', { name: 'Copy terminal text' }).tap()
    const sheet = page.getByRole('dialog', { name: 'Terminal text' })
    const text = sheet.locator('pre')
    await expect(text).toContainText('1\n2\n3\n')
    await expect(text).toHaveCSS('user-select', 'text')
    expect(await text.evaluate((pre) => pre.scrollTop + pre.clientHeight >= pre.scrollHeight - 2)).toBe(true)
    // Nothing that opens the keyboard has the focus.
    expect(await page.evaluate(() => document.activeElement?.matches('input, textarea'))).toBe(false)
    await sheet.getByRole('button', { name: 'Copy all' }).tap()
    await expect(page.getByText(/Copied 30\d lines/)).toBeVisible()
    expect(await clipboard(page)).toContain('\n299\n300\n')
    expect(await page.evaluate(() => document.activeElement?.matches('input, textarea'))).toBe(false)
  })

  test('Paste arrives once, also by hand where the browser refuses', async ({ browser }) => {
    const session = await launchFakeAgent()
    const page = await open(browser, session, { ...PHONE, permissions: WITH_CLIPBOARD.permissions })
    await setClipboard(page, 'one\ntwo')
    await page.getByRole('button', { name: 'Paste into the terminal' }).tap()
    await expect.poll(() => agentInput(session).keys).toBe(bracketed('one\ntwo'))
    expect(await page.evaluate(() => document.activeElement?.matches('input, textarea'))).toBe(false)
    await refuseClipboard(page)
    await page.getByRole('button', { name: 'Paste into the terminal' }).tap()
    // By hand, into a field that keeps the line breaks.
    const sheet = page.getByRole('dialog', { name: 'Paste into the terminal' })
    await sheet.getByRole('textbox').fill('three\nfour')
    await sheet.getByRole('button', { name: 'Paste into the terminal' }).tap()
    await expect(sheet).toBeHidden()
    await expect.poll(() => agentInput(session).keys).toBe(bracketed('one\ntwo') + bracketed('three\nfour'))
  })

  test('a double tap selects nothing, and any key of the row ends a mouse selection', async ({ browser }) => {
    const session = await launchFakeAgent()
    const page = await open(browser, session, { ...PHONE, permissions: WITH_CLIPBOARD.permissions })
    await setClipboard(page, 'mine')
    const { x, y } = await cell(page, 2, 1)
    await page.touchscreen.tap(x, y)
    await page.touchscreen.tap(x, y)
    await expect.poll(() => presses(session)).toEqual([0, 0, 0, 0])
    expect(await selected(page)).toBe('')
    expect(await clipboard(page)).toBe('mine')

    // A mouse on the same device still selects.
    await drag(page, [0, 1], [9, 1])
    await expect.poll(() => clipboard(page)).toBe('line 2')
    await page.getByRole('button', { name: 'Escape' }).tap()
    expect(await selected(page)).toBe('')
    await drag(page, [0, 1], [9, 1])
    await page.getByRole('textbox', { name: 'Terminal command input' }).fill('go')
    await page.getByRole('button', { name: 'Send command to terminal' }).tap()
    expect(await selected(page)).toBe('')
    await expect.poll(() => agentInput(session).keys).toBe('go\r')
  })

  test('Send returns a scrolled-up shell to its prompt', async ({ browser }) => {
    const session = await launchMouseShell()
    rigTmux(session, 'send-keys', '-t', session.tmuxName, 'clear; seq 200', 'Enter')
    const page = await open(browser, session, PHONE)
    rigTmux(session, 'copy-mode', '-t', session.tmuxName)
    await page.getByRole('textbox', { name: 'Terminal command input' }).fill('echo quick-$((40+2))')
    await page.getByRole('button', { name: 'Send command to terminal' }).tap()
    await expect.poll(() => rigTmux(session, 'capture-pane', '-p', '-t', session.tmuxName)).toContain('quick-42')
  })

  test('webkit: Escape, Tab, Copy and Paste are in view on the narrowest phone', async () => {
    const session = await launchFakeAgent()
    const page = await open(await launch(webkit), session, SMALL_PHONE)
    const names = ['Escape', 'Tab', 'Copy terminal text', 'Paste into the terminal']
    const boxes = await Promise.all(names.map(async (name) => (await page.getByRole('button', { name, exact: true }).boundingBox())!))
    const edges = boxes.map(({ x }) => x)
    expect(edges).toEqual([...edges].sort((a, b) => a - b))
    for (const { x, width, height } of boxes) {
      expect(x + width).toBeLessThanOrEqual(320)
      expect(Math.min(width, height)).toBeGreaterThanOrEqual(40)
    }
    await page.getByRole('button', { name: 'Copy terminal text' }).tap()
    await expect(page.getByRole('dialog').locator('pre')).toContainText('LAST-ROW')
    await page.getByRole('button', { name: 'Copy all' }).tap()
    await expect(page.getByText(/Copied \d+ lines/)).toBeVisible()
  })
})
