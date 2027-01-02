import { devices, expect, test, webkit, type Browser, type Page } from '@playwright/test'
import { agentSizes, expectWholeScreen, keepSizes, launchFakeAgent, openViewer, tmuxOnTouch, rigTmux, viewerScreen, type AgentSession } from './agent-terminal'
import { OWN_VIEW, useTool } from './terminal-view'
import { loadState } from './helpers'

// The terminal always shows the agent's whole screen, from its first to its last row, at the
// size of the viewer in front of the user, whatever other viewers and layout changes do.

const DESKTOP = { viewport: { width: 1440, height: 900 } }
// Chromium imitates a higher pixel density without telling the terminal's canvas.
const PHONE = { ...devices['iPhone 13'], defaultBrowserType: undefined, deviceScaleFactor: 1 }

// A phone's keyboard covers the page: only the visual viewport shrinks.
const setKeyboard = (page: Page, covered: number) =>
  page.evaluate((px) => {
    const viewport = window.visualViewport!
    Object.defineProperty(viewport, 'height', { configurable: true, value: window.innerHeight - px })
    viewport.dispatchEvent(new Event('resize'))
  }, covered)

/** Taps into the command input, and the keyboard opens for it. */
const typeInTerminal = async (page: Page, covered: number) => {
  await page.getByRole('textbox', { name: 'Terminal command input' }).tap()
  await setKeyboard(page, covered)
}

const focusWindow = (page: Page) => page.evaluate(() => window.dispatchEvent(new Event('focus')))

const gridOf = (grid: string) => {
  const [cols, rows] = grid.split('x').map(Number)
  return { cols, rows }
}

test.describe('terminal size', () => {
  let session: AgentSession
  const pages: Page[] = []
  const open = async (browser: Browser, ...how: [Parameters<typeof openViewer>[2], Parameters<typeof openViewer>[3]?]) => {
    const page = await openViewer(browser, session, how[0], tmuxOnTouch(how[0], how[1]))
    pages.push(page)
    return page
  }
  test.beforeEach(async () => {
    session = await launchFakeAgent()
  })
  test.afterEach(async ({}, testInfo) => {
    if (testInfo.status !== testInfo.expectedStatus) await keepSizes(testInfo, session, pages)
    await Promise.all(pages.splice(0).map((page) => page.context().close()))
  })

  test('the viewer in front of the user takes the window back from another one', async ({ browser }) => {
    const desktop = await open(browser, DESKTOP)
    await expectWholeScreen(desktop)
    const phone = await open(browser, PHONE)
    await expectWholeScreen(phone)

    await focusWindow(desktop)
    await expectWholeScreen(desktop)

    await phone.getByRole('button', { name: 'Escape' }).tap()
    await expectWholeScreen(phone)
    await desktop.locator('.xterm-screen').click()
    await desktop.keyboard.type('x')
    await expectWholeScreen(desktop)

    await phone.getByRole('button', { name: 'Escape' }).tap()
    await expectWholeScreen(phone)
    await phone.context().close()
    await expectWholeScreen(desktop)
  })

  test('a viewer attaches at its own size, so no other viewer sees a made-up one', async ({ browser }) => {
    const desktop = await open(browser, DESKTOP)
    const { cols, rows } = gridOf((await expectWholeScreen(desktop)).grid)
    const phone = await open(browser, PHONE)
    await expectWholeScreen(phone)
    await focusWindow(desktop)
    await expectWholeScreen(desktop)
    const sizes = agentSizes(session)
    expect(sizes).toContain(`${cols}x${rows}`)
    // Every size is one a phone's or this desktop's layout gave, never tmux's default client.
    expect(sizes.filter((size) => size === '80x23' || size === '80x24')).toEqual([])
  })

  test('a full-screen window that becomes as narrow as a phone leaves the full screen', async ({ browser }) => {
    const page = await open(browser, DESKTOP)
    await page.getByRole('button', { name: 'Enter full screen' }).click()
    await expect(page.getByRole('button', { name: 'Exit full screen' })).toBeVisible()
    await page.setViewportSize({ width: 390, height: 664 })
    await page.getByRole('button', { name: 'Session actions' }).click()
    await expect(page.getByRole('dialog').getByRole('link', { name: 'Overview' })).toBeVisible()
    await page.keyboard.press('Escape')
    await expectWholeScreen(page)
    await page.setViewportSize(DESKTOP.viewport)
    await expect(page.getByRole('button', { name: 'Enter full screen' })).toBeVisible()
    await expect(page.getByRole('navigation', { name: 'Primary', exact: true })).toBeVisible()
    await expectWholeScreen(page)
  })

  test('a small window shows the last rows again after a bigger one', async ({ browser }) => {
    const small = await open(browser, { viewport: { width: 1280, height: 720 } })
    await expectWholeScreen(small)
    const big = await open(browser, { viewport: { width: 1920, height: 1080 } })
    const { rows } = await expectWholeScreen(big)
    await big.getByRole('button', { name: 'Enter full screen' }).click()
    await expect.poll(async () => (await viewerScreen(big)).rows).toBeGreaterThan(rows)
    await expectWholeScreen(big)
    await focusWindow(small)
    await expectWholeScreen(small)
  })

  test('a window pinned to a tiny size recovers when it is opened', async ({ browser }) => {
    rigTmux(session, 'resize-window', '-t', session.tmuxName, '-x', '37', '-y', '1')
    await expectWholeScreen(await open(browser, DESKTOP))
  })

  test('text size, full screen and window resizes all reach tmux', async ({ browser }) => {
    const page = await open(browser, DESKTOP)
    const start = await expectWholeScreen(page)
    const changesTo = async (compare: (rows: number) => void, change: () => Promise<unknown>) => {
      await change()
      await expect(async () => compare((await viewerScreen(page)).rows)).toPass()
      return (await expectWholeScreen(page)).rows
    }
    const button = (name: string) => page.getByRole('button', { name })
    const larger = await changesTo((rows) => expect(rows).toBeLessThan(start.rows), () => useTool(page, 'Make terminal text larger', 3))
    await changesTo((rows) => expect(rows).toBeGreaterThan(larger), () => useTool(page, 'Reset terminal text size'))
    const full = await changesTo((rows) => expect(rows).toBeGreaterThan(start.rows), () => button('Enter full screen').click())
    await changesTo((rows) => expect(rows).toBeLessThan(full), () => page.setViewportSize({ width: 1000, height: 600 }))
    await changesTo((rows) => expect(rows).toBeGreaterThan(full), () => page.setViewportSize({ width: 1700, height: 1000 }))
    await page.setViewportSize(DESKTOP.viewport)
    await changesTo((rows) => expect(rows).toBe(start.rows), () => button('Exit full screen').click())
  })

  for (const [width, height, minRows] of [[1280, 720, 22], [1440, 900, 32], [1920, 1080, 42], [2560, 1300, OWN_VIEW ? 53 : 54]]) {
    test(`fills a ${width}x${height} window without scrolling the page`, async ({ browser }) => {
      const page = await open(browser, { viewport: { width, height } })
      const { rows } = await expectWholeScreen(page)
      expect(rows).toBeGreaterThanOrEqual(minRows)
      const layout = () => page.evaluate(() => {
        const main = document.querySelector('main')!
        const panel = document.querySelector('main aside')?.clientWidth ?? 0
        return {
          scroll: main.scrollHeight - main.clientHeight,
          panel,
          unusedWidth: main.clientWidth - panel - document.querySelector('.terminal-shell')!.clientWidth,
        }
      })
      expect((await layout()).panel).toBe(0)
      await page.getByRole('button', { name: 'Files and timeline' }).click()
      await expect.poll(async () => (await layout()).panel).toBeGreaterThan(0)
      await expectWholeScreen(page)
      const beside = await layout()
      expect(beside.scroll).toBe(0)
      expect(beside.panel).toBeGreaterThan(0)
      expect(beside.unusedWidth).toBeLessThan(80)
      // Closed, the panel leaves its width to the terminal.
      await page.getByRole('button', { name: 'Files and timeline' }).click()
      await expect.poll(layout).toMatchObject({ scroll: 0, panel: 0 })
      expect((await layout()).unusedWidth).toBeLessThan(80)
      await expectWholeScreen(page)
    })
  }

  test('a phone shows the whole screen upright, turned and above its keyboard', async ({ browser }) => {
    const page = await open(browser, PHONE)
    const { width, height } = PHONE.viewport
    const upright = await expectWholeScreen(page)
    expect(upright.rows).toBeGreaterThanOrEqual(26)
    expect(await page.locator('main').evaluate((main) => main.scrollHeight - main.clientHeight)).toBe(0)

    await typeInTerminal(page, 260)
    await expect.poll(async () => (await viewerScreen(page)).rows).toBeLessThan(upright.rows)
    await expectWholeScreen(page)
    await setKeyboard(page, 0)
    await expect.poll(async () => (await viewerScreen(page)).rows).toBe(upright.rows)

    await page.setViewportSize({ width: height, height: width })
    await expect.poll(async () => (await viewerScreen(page)).rows).toBeLessThan(upright.rows)
    await expectWholeScreen(page)
    await page.setViewportSize({ width, height })
    await expect.poll(async () => (await viewerScreen(page)).rows).toBe(upright.rows)
    await expectWholeScreen(page)
  })

  const phones = [
    { name: 'upright', width: 390, height: 664, keyboard: 0, minRows: 29 },
    { name: 'small', width: 375, height: 553, keyboard: 0, minRows: 23 },
    { name: 'as large as a tablet', width: 820, height: 1180, keyboard: 0, minRows: 60 },
    { name: 'tiny', width: 320, height: 454, keyboard: 0, minRows: 17 },
    { name: 'sideways', width: 844, height: 390, keyboard: 0, minRows: 16 },
    { name: 'sideways and small', width: 802, height: 293, keyboard: 0, minRows: 10 },
    { name: 'sideways and tiny', width: 640, height: 280, keyboard: 0, minRows: 10 },
    { name: 'upright with its keyboard', width: 390, height: 664, keyboard: 260, minRows: 12 },
    { name: 'small with its keyboard', width: 375, height: 553, keyboard: 216, minRows: 9 },
    { name: 'sideways with its keyboard', width: 844, height: 390, keyboard: 200, minRows: 6 },
    { name: 'tiny with its keyboard', width: 320, height: 454, keyboard: 216, minRows: 6 },
  ]
  for (const engine of ['chromium', 'webkit'] as const) {
    for (const { name, width, height, keyboard, minRows } of phones) {
      test(`${engine}: a phone ${name} shows the last row and the keys`, async ({ browser }) => {
        const own = engine === 'webkit' ? await webkit.launch() : undefined
        try {
          const page = await open(own ?? browser, { ...PHONE, viewport: { width, height } })
          if (keyboard) await typeInTerminal(page, keyboard)
          await expect(async () => expect((await expectWholeScreen(page)).rows).toBeGreaterThanOrEqual(minRows)).toPass()
          expect(await page.locator('main').evaluate((main) => main.scrollHeight - main.clientHeight)).toBe(0)
        } finally {
          await own?.close()
        }
      })
    }
  }

  for (const [width, height, keyboard] of [[390, 664, 260], [375, 553, 216]]) {
    test(`renaming on a ${width}x${height} phone never changes the size of the agent`, async ({ browser }) => {
      const page = await open(browser, { ...PHONE, viewport: { width, height } })
      await expectWholeScreen(page)
      const before = agentSizes(session)
      await page.getByRole('button', { name: 'Session actions' }).tap()
      await page.getByRole('button', { name: /^Rename session/ }).tap()
      const input = page.getByRole('textbox', { name: 'Edit session label' })
      await expect(input).toBeFocused()
      await setKeyboard(page, keyboard)
      await input.fill('renamed on a phone')
      await expect(input).toBeInViewport()
      await page.waitForTimeout(500)
      await input.press('Enter')
      await expect(page.getByRole('button', { name: 'Rename session renamed on a phone' })).toBeVisible()
      await setKeyboard(page, 0)
      await page.getByRole('button', { name: 'Close', exact: true }).tap()
      await expect(page.getByRole('heading', { level: 1, name: 'renamed on a phone' })).toBeVisible()
      await expectWholeScreen(page)
      expect(agentSizes(session)).toEqual(before)
    })
  }

  // The height of the terminal, and where its cursor's row lies in it.
  const cursorView = (page: Page) =>
    page.evaluate(() => {
      const term = (window as any).__sessionbayXterm
      const host = document.querySelector('.terminal-shell')!.getBoundingClientRect()
      const screen = document.querySelector('.xterm-screen')!.getBoundingClientRect()
      const row = screen.height / term.rows
      const top = screen.top + term.buffer.active.cursorY * row
      return { grid: [term.rows, term.buffer.active.cursorY], above: host.top - top, below: top + row - host.bottom, row }
    })

  for (const [name, viewport, keyboard] of [['upright', PHONE.viewport, 500], ['sideways', { width: 802, height: 293 }, 170]] as const) {
    test(`a phone ${name} with hardly any room keeps five rows and shows the cursor`, async ({ browser }) => {
      const page = await open(browser, { ...PHONE, viewport })
      await expectWholeScreen(page)
      await typeInTerminal(page, keyboard)
      await expect.poll(async () => (await viewerScreen(page)).lastRow).toMatch(/^LAST-ROW \d+x5$/)
      const { above, below, row } = await cursorView(page)
      expect(above).toBeLessThanOrEqual(1)
      expect(below).toBeLessThanOrEqual(1)
      expect(row).toBeGreaterThan(10)
      await setKeyboard(page, 0)
      await expectWholeScreen(page)
    })
  }

  test('turning a phone while connected fits the agent to it', async ({ browser }) => {
    const page = await open(browser, { ...PHONE, viewport: { width: 293, height: 802 } })
    await expectWholeScreen(page)
    for (const viewport of [{ width: 802, height: 293 }, { width: 640, height: 280 }, { width: 280, height: 640 }]) {
      const cols = (await viewerScreen(page)).grid.split('x')[0]
      await page.setViewportSize(viewport)
      await expect.poll(async () => (await viewerScreen(page)).grid.split('x')[0]).not.toBe(cols)
      await expectWholeScreen(page)
    }
  })

  test('on a short screen the name and the actions are one tap or key away', async ({ browser }) => {
    const page = await open(browser, { ...PHONE, viewport: { width: 844, height: 390 } })
    await expectWholeScreen(page)
    await expect(page.getByRole('heading', { level: 1 })).toHaveCount(1)
    const before = agentSizes(session)
    const control = page.getByRole('button', { name: 'Session actions' })
    const sheet = page.getByRole('dialog', { name: 'Session actions' })
    await expect(control).toBeInViewport({ ratio: 1 })

    await control.tap()
    await sheet.getByRole('button', { name: /^Rename session/ }).tap()
    const input = sheet.getByRole('textbox', { name: 'Edit session label' })
    await setKeyboard(page, 200)
    await input.fill('renamed sideways')
    expect((await input.boundingBox())!.y).toBeLessThan(190 - 40)
    await input.press('Enter')
    await expect(sheet.getByRole('button', { name: 'Rename session renamed sideways' })).toBeVisible()
    await setKeyboard(page, 0)
    await page.keyboard.press('Escape')
    await expect(sheet).toBeHidden()
    await expect(control).toBeFocused()
    expect(agentSizes(session)).toEqual(before)

    await page.keyboard.press('Enter')
    await expect(sheet.getByRole('link', { name: 'Overview' })).toBeInViewport({ ratio: 1 })
    await sheet.getByRole('button', { name: 'End session' }).focus()
    await page.keyboard.press('Enter')
    await expect(page.getByRole('dialog', { name: 'End session' })).toBeVisible()
    await expect(sheet).toBeHidden()
  })

  test('a short screen leaves the session through the sheet', async ({ browser }) => {
    const page = await open(browser, { ...PHONE, viewport: { width: 640, height: 280 } })
    await expect(page.getByRole('banner')).toBeHidden()
    await page.getByRole('button', { name: 'Session actions' }).tap()
    await page.getByRole('dialog').getByRole('link', { name: 'Overview' }).tap()
    await expect(page).toHaveURL(loadState().baseURL + '/')
    await expect(page.getByRole('banner')).toBeVisible()
    await expect(page.getByRole('navigation', { name: 'Mobile primary' })).toBeVisible()
  })

  test('the smallest phone shows the keys that matter without a swipe', async ({ browser }) => {
    const page = await open(browser, { ...PHONE, viewport: { width: 320, height: 454 } })
    for (const name of ['Escape', 'Tab', 'Add a photo', 'Copy terminal text', 'Paste into the terminal', 'Session actions']) {
      await expect(page.getByRole('button', { name, exact: true })).toBeInViewport({ ratio: 1 })
    }
  })

  test('slow fonts delay the attach, which then happens once at the final size', async ({ browser }) => {
    let serveFonts!: () => void
    const wait = new Promise<void>((resolve) => (serveFonts = resolve))
    const page = await open(browser, DESKTOP, (context) =>
      context.route('**/*.woff2', async (route) => {
        await wait
        await route.continue()
      }))
    await expect(page.getByText('Connecting…')).toBeVisible()
    expect(agentSizes(session)).toEqual([])
    serveFonts()
    const { grid, rows } = await expectWholeScreen(page)
    await page.waitForTimeout(500)
    expect(agentSizes(session)).toEqual([`${grid.split('x')[0]}x${rows}`])
  })

  test('reconnecting changes no size', async ({ browser }) => {
    const page = await open(browser, DESKTOP)
    await expectWholeScreen(page)
    const before = agentSizes(session)
    const firstOutput = new Promise<void>((resolve) => {
      page.on('websocket', (ws) => ws.on('framereceived', () => ws.url().includes('/terminal') && resolve()))
    })
    await useTool(page, 'Reconnect terminal')
    await firstOutput
    await expectWholeScreen(page)
    await page.waitForTimeout(500)
    expect(agentSizes(session)).toEqual(before)
  })

  test('a font that fails to load does not keep the terminal from connecting', async ({ browser }) => {
    await expectWholeScreen(await open(browser, DESKTOP, (context) => context.route('**/*.woff2', (route) => route.abort())))
  })
})
