import { expect, type Page } from '@playwright/test'
import * as cp from 'node:child_process'
import * as fs from 'node:fs'
import * as path from 'node:path'
import { loadState } from './state'

export { loadState }

export function tmux(...args: string[]): string {
  const { socket, env } = loadState()
  return cp.execFileSync('tmux', ['-S', socket, ...args], { env, stdio: ['ignore', 'pipe', 'pipe'] }).toString()
}

/** Whether the run's tmux server holds that session. */
export function hasTmux(name: string): boolean {
  const { socket, env } = loadState()
  return cp.spawnSync('tmux', ['-S', socket, 'has-session', '-t', `=${name}`], { env, stdio: 'ignore' }).status === 0
}

/** Waits until the history has the steps of so many open layers. One that opens or closes takes its step a
 *  moment later, and that would abort a page load. */
export const layersInHistory = (page: Page, open: number) =>
  expect.poll(() => page.evaluate(() => (history.state as { __layer?: number } | null)?.__layer ?? 0)).toBe(open)

/** Opens the app. The browser holds the login of the run already. */
export async function authenticate(page: Page) {
  const state = loadState()
  await page.goto(state.baseURL + '/')
  await expect(page.getByRole('heading', { level: 1, name: 'Overview' })).toBeVisible()
  return state
}

/** A code of "sessionbay login", as the user gets it. */
export function loginCode(): { code: string; links: string[] } {
  const { bin, env } = loadState()
  return JSON.parse(cp.execFileSync(bin, ['login', '--json'], { env }).toString()) as { code: string; links: string[] }
}

export interface SessionRow {
  id: string
  tmux_session: string
  state: string
}

/** The daemon's API as the command line reaches it, with the token of the run. */
export function daemonApi() {
  const { apiURL, env } = loadState()
  const token = fs.readFileSync(path.join(env.SESSIONBAY_DATA_DIR, 'token'), 'utf8').trim()
  const request = async <T>(method: string, route: string, body?: unknown): Promise<T> => {
    const answer = await fetch(`${apiURL}/api${route}`, {
      method,
      headers: { 'X-SessionBay-Token': token, 'Content-Type': 'application/json' },
      body: body === undefined ? undefined : JSON.stringify(body),
    })
    const text = await answer.text()
    if (!answer.ok) throw new Error(`${method} ${route} -> ${answer.status}: ${text}`)
    return (text ? JSON.parse(text) : undefined) as T
  }
  return {
    get: <T>(route: string) => request<T>('GET', route),
    post: <T>(route: string, body?: unknown) => request<T>('POST', route, body),
    patch: <T>(route: string, body?: unknown) => request<T>('PATCH', route, body),
  }
}

/** A running session of the given agent; by default a plain shell. */
export async function launch(agent = 'shell', label?: string): Promise<SessionRow> {
  const { session } = await daemonApi().post<{ session: SessionRow }>('/sessions', { agent, cwd: loadState().work, label })
  await expect.poll(() => hasTmux(session.tmux_session)).toBe(true)
  return session
}

/** Changes a session's page to its terminal, if it opened as Chat. */
export async function showTerminal(page: Page) {
  const terminal = page.locator('.xterm')
  await expect(async () => {
    if (!(await terminal.isVisible())) await page.getByRole('button', { name: 'Terminal', exact: true }).click({ timeout: 1000 })
    await expect(terminal).toBeVisible({ timeout: 2000 })
  }).toPass({ timeout: 15_000 })
}

/** Has the browser open these sessions as their terminal, as one does where the user chose that. */
export const inTerminal = (page: Pick<Page, 'addInitScript'>, ...sessions: { id: string }[]) =>
  page.addInitScript((ids) => localStorage.setItem('sessionbay-session-views', JSON.stringify(ids.map((id) => [id, 'terminal']))), sessions.map((s) => s.id))

export const kill = (id: string) => daemonApi().post(`/sessions/${id}/kill`)

/** Leaves the Overview for the complete live-session list. */
export async function openSessionList(page: Page): Promise<void> {
  await page.getByRole('button', { name: 'Search or start anything' }).filter({ visible: true }).first().click()
  await page.getByRole('option', { name: /Live sessions/ }).click()
  await expect(page.getByRole('heading', { level: 1, name: 'Sessions' })).toBeVisible()
}

/** Waits until the daemon asked the fake systemctl of the run for a restart. The save comes before it and is waited for
 *  by itself. What the page says in place of either is in the failure, such as that the disk is full. */
export async function restartAsked(page: Page, root: string) {
  const wanted = path.join(root, 'restart-wanted')
  const state = async () => {
    if (fs.existsSync(wanted)) return 'restart asked for'
    if ((await page.locator('[data-restarting]').count()) > 0) return 'saved'
    return `not saved: ${(await page.locator('main').locator('[role=alert], [role=status]').allInnerTexts()).join(' ')}`
  }
  await expect.poll(state).not.toMatch(/^not saved/)
  await expect.poll(state).toBe('restart asked for')
  fs.rmSync(wanted)
}
