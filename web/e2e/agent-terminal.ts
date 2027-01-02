import { expect, type Browser, type BrowserContext, type BrowserContextOptions, type Page, type TestInfo } from '@playwright/test'
import * as fs from 'node:fs'
import * as path from 'node:path'
import { fileURLToPath } from 'node:url'
import { inTerminal, launch, loadState, tmux } from './helpers'
import { STORAGE_ENV } from './state'

const FAKE_AGENT = path.join(path.dirname(fileURLToPath(import.meta.url)), 'fake-agent.py')

export interface AgentSession {
  id: string
  tmuxName: string
  /** The agent's log: see the screen mode of fake-agent.py. */
  log: string
}

export function rigTmux(_session: AgentSession, ...args: string[]): string {
  return tmux(...args).trim()
}

/** A shell as it runs on a real host: tmux takes the mouse. SessionBay sets that on its own
 *  sessions, so the run's clean HOME, without a tmux.conf, has it too. */
export async function launchMouseShell(): Promise<AgentSession> {
  const row = await launch('shell')
  const log = path.join(loadState().home, `agent-${row.id}.jsonl`)
  const session: AgentSession = { id: row.id, tmuxName: row.tmux_session, log }
  await expect.poll(() => rigTmux(session, 'capture-pane', '-p', '-t', session.tmuxName)).toContain('$')
  return session
}

/** A full-screen agent in such a terminal, which tracks the mouse itself. It repaints on
 *  input, and with `repaint` also ten times a second, as an agent does while it works. */
export async function launchFakeAgent({ repaint = false } = {}): Promise<AgentSession> {
  const session = await launchMouseShell()
  rigTmux(session, 'send-keys', '-t', session.tmuxName, `python3 '${FAKE_AGENT}' screen '${session.log}'${repaint ? ' repaint' : ''}`, 'Enter')
  await expect.poll(() => rigTmux(session, 'capture-pane', '-p', '-t', session.tmuxName)).toContain('LAST-ROW')
  return session
}

/** All mouse buttons and all other input the agent has read, in order. */
export function agentInput(session: AgentSession): { buttons: number[]; keys: string } {
  const reads = fs.readFileSync(session.log, 'utf8').split('\n').filter(Boolean)
    .map((line) => JSON.parse(line) as { buttons?: number[]; keys?: string })
  return { buttons: reads.flatMap(({ buttons }) => buttons ?? []), keys: reads.map(({ keys }) => keys ?? '').join('') }
}

/** Every size the agent was given after it started, in order. */
export function agentSizes(session: AgentSession): string[] {
  return fs.readFileSync(session.log, 'utf8').split('\n').filter(Boolean)
    .map((line) => (JSON.parse(line) as { size?: string }).size)
    .filter((size) => size !== undefined)
}

/** As with `terminal.view: tmux`, or a server that has no view of its own: a touch screen then has
 *  tmux's view, with its row of keys and its command line. */
export const onlyTmuxView = (context: BrowserContext) =>
  context.route(/\/terminal\/check/, async (route) => {
    const answer = await route.fetch()
    await route.fulfill({ response: answer, json: {} })
  })

/** For the specs of tmux's view on a touch screen: a viewer with a finger gets that view. The own
 *  view's phone is tested in terminal-phone.e2e.spec.ts. */
export const tmuxOnTouch = (options: BrowserContextOptions, prepare?: (context: BrowserContext) => Promise<unknown>) =>
  async (context: BrowserContext) => {
    if (options.hasTouch) await onlyTmuxView(context)
    await prepare?.(context)
  }

/** Opens the session as a viewer of its own: another browser window, or another device. */
export async function openViewer(
  browser: Browser,
  session: AgentSession,
  options: BrowserContextOptions,
  prepare?: (context: BrowserContext) => Promise<unknown>,
  baseURL = loadState().baseURL,
): Promise<Page> {
  const context = await browser.newContext({ ...options, storageState: process.env[STORAGE_ENV] })
  await inTerminal(context, session)
  await prepare?.(context)
  const page = await context.newPage()
  await page.goto(`${baseURL}/sessions/${session.id}`)
  await expect(page.locator('.xterm-screen')).toBeVisible()
  return page
}

export interface ViewerScreen {
  grid: string
  rows: number
  firstRow: string
  lastRow: string
  /** Whether every terminal row and the keys below are on screen. */
  uncovered: boolean
}

export function viewerScreen(page: Page): Promise<ViewerScreen> {
  return page.evaluate(() => {
    const term = (window as any).__sessionbayXterm
    const buffer = term.buffer.active
    // A line keeps the cells that a narrower grid cut off, so read only the columns shown.
    const row = (n: number): string => (buffer.getLine(buffer.viewportY + n)?.translateToString(false, 0, term.cols) ?? '').trimEnd()
    const { left, top, bottom, height } = document.querySelector('.xterm-screen')!.getBoundingClientRect()
    const onScreen = (y: number) => Boolean(document.elementFromPoint(left + 5, y)?.closest('.xterm'))
    const chrome = '[data-testid="mobile-terminal-chrome"], [data-testid="phone-input"]'
    const keys = document.querySelector(chrome)?.getBoundingClientRect()
    const inHost = bottom <= document.querySelector('.terminal-shell')!.getBoundingClientRect().bottom + 0.5
    // The input and the special keys below the terminal, where a phone has them.
    const visibleBottom = window.visualViewport!.offsetTop + window.visualViewport!.height
    const keysUncovered = !keys || (keys.bottom <= visibleBottom + 0.5 &&
      Boolean(document.elementFromPoint(keys.left + keys.width / 2, keys.bottom - 12)?.closest(chrome)))
    return {
      grid: `${term.cols}x${term.rows}`,
      rows: term.rows,
      firstRow: row(0),
      lastRow: row(term.rows - 1),
      uncovered: inHost && keysUncovered && onScreen(top + 2) && onScreen(top + height - 2),
    }
  })
}

/** Keeps with a failed test what tells who had the window: all sizes the agent was given, tmux's
 *  own view, and what each viewer showed. */
export async function keepSizes(testInfo: TestInfo, session: AgentSession, viewers: Page[]): Promise<void> {
  const attempt = async (read: () => unknown) => {
    try {
      return await read()
    } catch (error) {
      return String(error)
    }
  }
  const details = {
    agent: await attempt(() => agentSizes(session)),
    window: await attempt(() => rigTmux(session, 'display-message', '-p', '-t', session.tmuxName, '#{window_width}x#{window_height}')),
    clients: await attempt(() => rigTmux(session, 'list-clients', '-F', '#{client_width}x#{client_height} active=#{client_activity} #{client_flags}').split('\n')),
    viewers: await Promise.all(viewers.map((page) => attempt(async () => ({ ...(await viewerScreen(page)), page: await page.locator('body').innerText() })))),
  }
  await testInfo.attach('sizes', { body: JSON.stringify(details, null, 2), contentType: 'application/json' })
  console.log(`sizes at the end of "${testInfo.title}": ${JSON.stringify(details)}`)
}

/** Waits until the viewer shows the agent's whole screen, drawn for exactly its size. */
export async function expectWholeScreen(page: Page): Promise<ViewerScreen> {
  let seen!: ViewerScreen
  await expect(async () => {
    seen = await viewerScreen(page)
    const cols = seen.grid.split('x')[0]
    expect(seen).toMatchObject({
      firstRow: expect.stringContaining('FIRST-ROW'),
      lastRow: `LAST-ROW ${cols}x${seen.rows}`,
      uncovered: true,
    })
  }).toPass({ timeout: 10_000 })
  return seen
}
