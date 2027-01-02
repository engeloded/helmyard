import { devices, expect, test, type Browser, type BrowserContext, type Page, type WebSocketRoute } from '@playwright/test'
import { FreezingHop } from './freezing-hop'
import { daemonApi, loadState } from './helpers'
import { agentInput, agentSizes, expectWholeScreen, launchFakeAgent, openViewer, tmuxOnTouch, rigTmux, viewerScreen, type AgentSession } from './agent-terminal'

// A terminal that loses its connection comes back by itself, with its last screen in view until
// then, and nothing that was typed meanwhile reaches the agent unasked.

const DESKTOP = { viewport: { width: 1440, height: 900 } }
// Chromium imitates a higher pixel density without telling the terminal's canvas.
const PHONE = { ...devices['iPhone 13'], defaultBrowserType: undefined, deviceScaleFactor: 1 }
const TERMINAL_SOCKET = /\/terminal\?/

/** The network between a viewer and the daemon. */
class Network {
  attempts = 0
  /** Refuses new connections, and requests with them. */
  down = false
  /** Loses everything, without closing anything. */
  silent = false
  private open: WebSocketRoute[] = []

  readonly route = async (context: BrowserContext) => {
    await context.route(/\/terminal\/check$|\/healthz$/, (route) => (this.down ? route.abort() : route.continue()))
    await context.routeWebSocket(TERMINAL_SOCKET, (page) => {
      this.attempts += 1
      if (this.down) return void page.close()
      const daemon = page.connectToServer()
      this.open.push(page)
      const isSilent = () => this.silent
      // Only the connection of that time stays silent: a new one works.
      let dead = false
      page.onMessage((message) => {
        dead ||= isSilent()
        if (!dead) daemon.send(message)
      })
      daemon.onMessage((message) => {
        dead ||= isSilent()
        if (!dead) page.send(message)
      })
    })
  }

  async drop() {
    await Promise.all(this.open.splice(0).map((page) => page.close()))
  }
}

test.describe('terminal connection', () => {
  let session: AgentSession
  let network: Network
  const pages: Page[] = []
  const open = async (browser: Browser, how: Parameters<typeof openViewer>[2]) => {
    const page = await openViewer(browser, session, { ...how, serviceWorkers: 'block' }, tmuxOnTouch(how, network.route))
    pages.push(page)
    return page
  }
  const reconnecting = (page: Page) => page.getByText('Reconnecting…')
  const returned = (page: Page) => page.getByText(/Your text is back in the box/)
  const commandBox = (page: Page) => page.getByRole('textbox', { name: 'Terminal command input' })
  const send = (page: Page) => page.getByRole('button', { name: 'Send command to terminal' }).tap()

  test.beforeEach(async () => {
    session = await launchFakeAgent()
    network = new Network()
  })
  test.afterEach(async () => {
    await Promise.all(pages.splice(0).map((page) => page.context().close()))
  })

  test('keeps the last screen while the daemon is away, and comes back by itself at the same size', async ({ browser }) => {
    const page = await open(browser, DESKTOP)
    const screen = await expectWholeScreen(page)
    const sizes = agentSizes(session)
    network.down = true
    await network.drop()
    await expect(reconnecting(page)).toBeVisible()
    await expect.poll(() => network.attempts).toBeGreaterThan(2)
    // Other pages are covered while the daemon is away. A terminal's last screen is not.
    await page.waitForEvent('requestfailed', (request) => request.url().endsWith('/healthz'))
    await expect(page.getByRole('alert', { includeHidden: true })).toBeAttached()
    await expect(page.getByText('Daemon Unreachable')).toBeHidden()
    expect(await viewerScreen(page)).toEqual(screen)

    network.down = false
    await expect(reconnecting(page)).toBeHidden()
    await expectWholeScreen(page)
    await page.keyboard.type('hello')
    await expect.poll(() => agentInput(session).keys).toContain('hello')
    expect(agentSizes(session)).toEqual(sizes)
    const text = await page.evaluate(() => {
      const buffer = (window as any).__sessionbayXterm.buffer
      return [buffer.normal, buffer.alternate].flatMap((b: any) => Array.from({ length: b.length }, (_, n) => b.getLine(n).translateToString())).join('\n')
    })
    expect(text).not.toMatch(/\[(dis)?connect/)
  })

  test('comes back when only its attach has ended, as with a new daemon', async ({ browser }) => {
    const page = await open(browser, DESKTOP)
    await expectWholeScreen(page)
    rigTmux(session, 'detach-client', '-s', session.tmuxName)
    await expect.poll(() => network.attempts).toBe(2)
    await expectWholeScreen(page)
  })

  test('stops, and says so, when the terminal has ended', async ({ browser }) => {
    const page = await open(browser, DESKTOP)
    await expectWholeScreen(page)
    rigTmux(session, 'kill-session', '-t', session.tmuxName)
    // The page shows the session's end in place of the terminal as soon as the daemon has noticed.
    await expect(page.getByText('The terminal has ended.').or(page.getByText('No attachable terminal'))).toBeVisible()
    await page.waitForTimeout(2000)
    expect(network.attempts).toBe(1)
  })

  test('says that too many viewers are there, and connects by itself once one has left', async ({ browser }) => {
    const page = await open(browser, DESKTOP)
    await expectWholeScreen(page)
    network.down = true
    await network.drop()
    await expect(reconnecting(page)).toBeVisible()
    const others = await Promise.all(Array.from({ length: 4 }, () => openViewer(browser, session, DESKTOP)))
    pages.push(...others)
    for (const other of others) await expect(other.getByText('Connecting…')).toBeHidden()
    network.down = false
    await expect(page.getByText(/Too many viewers/)).toBeVisible()
    const attempts = network.attempts
    await page.waitForTimeout(2000)
    expect(network.attempts).toBe(attempts)
    await others[0].context().close()
    // Nobody taps Reconnect.
    await expect(page.getByText(/Too many viewers/)).toBeHidden({ timeout: 20_000 })
    await expectWholeScreen(page)
  })

  test('sends no key later that was pressed without a connection, and says so', async ({ browser }) => {
    const page = await open(browser, DESKTOP)
    await expectWholeScreen(page)
    network.down = true
    await network.drop()
    await expect(reconnecting(page)).toBeVisible()
    await page.keyboard.type('yes')
    await expect(page.getByText('Reconnecting… Your input was not sent.')).toBeVisible()
    network.down = false
    await expect(reconnecting(page)).toBeHidden()
    await page.keyboard.type('!')
    await expect.poll(() => agentInput(session).keys).toContain('!')
    expect(agentInput(session).keys).not.toMatch(/[yes]/)
  })

  test('a phone notices a dead connection and gives back the command that was lost in it', async ({ browser }) => {
    const page = await open(browser, PHONE)
    await expectWholeScreen(page)
    network.silent = true
    await commandBox(page).fill('ship it')
    await send(page)
    await expect(commandBox(page)).toHaveValue('')
    await expect(page.getByText(/Your text is back in the box/)).toBeVisible()
    await expect(commandBox(page)).toHaveValue('ship it')
    network.silent = false
    await expect(reconnecting(page)).toBeHidden()
    await expectWholeScreen(page)
    expect(agentInput(session).keys).not.toContain('ship it')

    await send(page)
    await expect.poll(() => agentInput(session).keys).toContain('ship it\r')
    await page.waitForTimeout(500)
    expect(agentInput(session).keys.split('ship it')).toHaveLength(2)
    await expect(commandBox(page)).toHaveValue('')
  })

  test('a phone keeps a command that it could not send, also over a reload', async ({ browser }) => {
    const page = await open(browser, PHONE)
    await expectWholeScreen(page)
    network.down = true
    await network.drop()
    await expect(reconnecting(page)).toBeVisible()
    await commandBox(page).fill('ship it')
    await send(page)
    await expect(commandBox(page)).toHaveValue('ship it')
    network.down = false
    await page.reload()
    await expectWholeScreen(page)
    await expect(commandBox(page)).toHaveValue('ship it')
    expect(agentInput(session).keys).not.toContain('ship it')
  })

  test('a phone connects without opening its keyboard, and keeps its text size', async ({ browser }) => {
    const page = await open(browser, PHONE)
    const { rows } = await expectWholeScreen(page)
    expect(await page.evaluate(() => document.activeElement?.tagName)).toBe('BODY')
    const larger = page.getByRole('button', { name: 'Make terminal text larger' })
    await larger.scrollIntoViewIfNeeded()
    await larger.tap()
    await larger.tap()
    await expect.poll(async () => (await viewerScreen(page)).rows).toBeLessThan(rows)
    const zoomed = await expectWholeScreen(page)
    await page.reload()
    await expect.poll(async () => (await expectWholeScreen(page)).grid).toBe(zoomed.grid)
  })

  test('viewers nobody uses leave the window alone when they come back, in any order', async ({ browser }) => {
    test.slow()
    const networks = [new Network(), new Network(), network]
    const view = async (how: Parameters<typeof openViewer>[2], its: Network) => {
      const page = await openViewer(browser, session, { ...how, serviceWorkers: 'block' }, tmuxOnTouch(how, its.route))
      pages.push(page)
      await expectWholeScreen(page)
      return page
    }
    const wall = await view({ viewport: { width: 1600, height: 1000 } }, networks[0])
    const desk = await view(DESKTOP, networks[1])
    const phone = await view(PHONE, network)
    const phoneSize = agentSizes(session).at(-1)!
    const sizes = agentSizes(session)

    const comeBack = async (order: Network[]) => {
      for (const each of networks) each.down = true
      // The phone goes last: whoever is left without it would rightly get the window.
      await Promise.all(networks.slice(0, 2).map((each) => each.drop()))
      await expect.poll(() => rigTmux(session, 'list-clients', '-t', session.tmuxName).split('\n').length).toBe(1)
      await network.drop()
      for (const each of order) {
        const attempts = each.attempts
        each.down = false
        await expect.poll(() => each.attempts, { timeout: 20_000 }).toBeGreaterThan(attempts)
        const page = [wall, desk, phone][networks.indexOf(each)]
        await expect(reconnecting(page)).toBeHidden()
      }
    }
    // The phone is there while the others come back: nothing changes.
    for (const each of networks.slice(0, 2)) await each.drop()
    for (const [n, page] of [wall, desk].entries()) {
      await expect.poll(() => networks[n].attempts).toBe(2)
      await expect(reconnecting(page)).toBeHidden()
    }
    await phone.waitForTimeout(500) // for a size that should not come
    await expectWholeScreen(phone)
    expect(agentSizes(session)).toEqual(sizes)

    await comeBack([networks[2], networks[0], networks[1]])
    await expectWholeScreen(phone)
    expect(agentSizes(session)).toEqual(sizes)
    await comeBack([networks[1], networks[0], networks[2]])
    await expectWholeScreen(phone)
    expect(agentSizes(session).at(-1)).toBe(phoneSize)

    // Whoever is used next gets the window, at once.
    await wall.keyboard.press('ArrowUp')
    await expectWholeScreen(wall)
    await phone.getByRole('button', { name: 'Escape' }).tap()
    await expectWholeScreen(phone)
  })

  test('is back by itself after the session was resumed from elsewhere', async ({ browser }) => {
    const page = await open(browser, DESKTOP)
    await expectWholeScreen(page)
    await daemonApi().post(`/sessions/${session.id}/kill`)
    // Not merely stopping: the page has read the row for the last time.
    await expect(page.getByText(/^This session has ended/)).toBeVisible({ timeout: 25_000 })
    await daemonApi().post(`/sessions/${session.id}/resume`)
    // Nobody touches the page.
    await expect(page.locator('.xterm-screen')).toBeVisible({ timeout: 25_000 })
    await page.locator('.xterm-screen').click()
    await page.keyboard.type('echo back-$((40+2))\n')
    await expect.poll(() => page.evaluate(() => {
      const { buffer, rows } = (window as any).__sessionbayXterm
      return Array.from({ length: rows }, (_, n) => buffer.active.getLine(buffer.active.viewportY + n)?.translateToString(true))
    })).toContain('back-42')
  })

  test.describe('over a network that stops and goes on later', () => {
    let hop: FreezingHop
    let hopURL: string
    test.beforeEach(async () => {
      hop = new FreezingHop()
      hopURL = await hop.listen(loadState().baseURL)
    })
    test.afterEach(() => hop.close())
    const openOverHop = async (browser: Browser, how: Parameters<typeof openViewer>[2]) => {
      const page = await openViewer(browser, session, { ...how, serviceWorkers: 'block' }, tmuxOnTouch(how), hopURL)
      pages.push(page)
      await expectWholeScreen(page)
      return page
    }
    const timesArrived = (line: string) => agentInput(session).keys.split(line).length - 1

    test('a command that was given up and sent again arrives once', async ({ browser }) => {
      const page = await openOverHop(browser, PHONE)
      hop.freeze()
      await commandBox(page).fill('ship it')
      await send(page)
      await expect(returned(page)).toBeVisible()
      await expect(reconnecting(page)).toBeHidden()
      await expectWholeScreen(page)
      hop.thaw()
      await send(page)
      await expect.poll(() => timesArrived('ship it')).toBe(1)
      await page.waitForTimeout(1000)
      expect(timesArrived('ship it')).toBe(1)
      await expect(commandBox(page)).toHaveValue('')
    })

    test('a key does not arrive after the terminal came back, and the user hears of it', async ({ browser }) => {
      const page = await openOverHop(browser, DESKTOP)
      hop.freeze()
      await page.keyboard.type('q')
      await page.evaluate(() => window.dispatchEvent(new Event('online'))) // or the page asks after ten seconds
      await expect(page.getByText(/Your last keys may not have arrived/)).toBeVisible()
      await expect(reconnecting(page)).toBeHidden()
      await expectWholeScreen(page)
      hop.thaw()
      await page.keyboard.type('!')
      await expect.poll(() => agentInput(session).keys).toContain('!')
      await page.waitForTimeout(1000)
      expect(agentInput(session).keys).not.toContain('q')
    })

    const lostOnTheWay = async (browser: Browser, leaveAndComeBack: (page: Page) => Promise<unknown>) => {
      const page = await openOverHop(browser, PHONE)
      hop.freeze()
      await commandBox(page).fill('ship it')
      await send(page)
      await expect(commandBox(page)).toHaveValue('')
      await leaveAndComeBack(page)
      await expect(commandBox(page)).toHaveValue('ship it')
      await expect(returned(page)).toBeVisible()
      expect(timesArrived('ship it')).toBe(0)
      return page
    }

    test('a command is back in its box if the user leaves the terminal before the answer', async ({ browser }) => {
      const page = await lostOnTheWay(browser, async (page) => {
        await page.getByRole('button', { name: /^All sessions/ }).tap()
        await page.locator(`a[href="/sessions/${session.id}"]`).first().tap()
      })
      await expectWholeScreen(page)
      hop.thaw()
      await page.waitForTimeout(1000)
      expect(timesArrived('ship it')).toBe(0)
    })

    test('a command sent after coming back is not taken for the one before it', async ({ browser }) => {
      const page = await openOverHop(browser, PHONE)
      hop.freeze()
      await commandBox(page).fill('FIRST')
      await send(page)
      await page.getByRole('button', { name: /^All sessions/ }).tap()
      await page.locator(`a[href="/sessions/${session.id}"]`).first().tap()
      await expectWholeScreen(page)
      await commandBox(page).fill('SECOND')
      await send(page)
      await expect.poll(() => timesArrived('SECOND')).toBe(1)
      await expect(returned(page)).toBeVisible()
      await expect(commandBox(page)).toHaveValue('FIRST')
      hop.thaw()
      await page.waitForTimeout(1000)
      expect(timesArrived('FIRST')).toBe(0)
    })

    test('a command is back in its box if the page is reloaded before the answer', async ({ browser }) => {
      await lostOnTheWay(browser, (page) => page.reload())
    })

    test('a command that arrives while the user leaves is not back', async ({ browser }) => {
      const page = await openOverHop(browser, PHONE)
      await commandBox(page).fill('ship it')
      hop.freeze()
      await send(page)
      await page.getByRole('button', { name: /^All sessions/ }).tap()
      await expect(page.locator('.xterm-screen')).toBeHidden()
      hop.thaw()
      await expect.poll(() => timesArrived('ship it')).toBe(1)
      await page.locator(`a[href="/sessions/${session.id}"]`).first().tap()
      await expectWholeScreen(page)
      await expect(commandBox(page)).toHaveValue('')
      await expect(returned(page)).toBeHidden()
    })

    test('connections that only look alive take no places', async ({ browser }) => {
      test.slow()
      const others = await Promise.all(Array.from({ length: 3 }, () => openViewer(browser, session, DESKTOP)))
      pages.push(...others)
      const page = await openOverHop(browser, DESKTOP)
      for (let round = 0; round < 2; round += 1) {
        hop.freeze()
        // It is there for half a second, and expect looks no more often than that. This looks at each frame.
        const isSeen = page.waitForFunction(() => document.body.innerText.includes('Reconnecting…'))
        await page.evaluate(() => window.dispatchEvent(new Event('online')))
        await isSeen
        await expect(reconnecting(page)).toBeHidden()
        await expectWholeScreen(page)
        await expect(page.getByText(/Too many viewers/)).toBeHidden()
      }
    })
  })
})
