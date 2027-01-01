import { test, expect, type Page, type WebSocket } from '@playwright/test'
import type { Snapshot } from '../src/api/types'
import { start } from './model-talk'
import { openSessionList, authenticate, daemonApi, hasTmux, kill, launch, loadState, showTerminal } from './helpers'

// A session's life from the list: attach, stop, find, resume and delete.

interface Row {
  id: string
  state: string
  attach_command: string
  session_id: string
  restart_run_id?: string
}

const read = async (id: string) => (await daemonApi().get<{ session: Row }>(`/sessions/${id}`)).session
const row = (page: Page, id: string) => page.getByRole('main').locator(`[data-session="${id}"]`)
// An open dialog hides the page behind it from queries by role, so each is closed before the list is read.
const dialog = (page: Page) => page.getByRole('dialog')
const choose = async (page: Page, id: string, action: string) => {
  await row(page, id).getByRole('button', { name: /^Actions for / }).click()
  await page.getByRole('menuitem', { name: action, exact: true }).click()
}

test("Codex's quota appears in the session header only", async ({ page, isMobile }) => {
  const session = await launch('codex', 'Quota example')
  const since = new Date()
  const until = new Date(since.getTime() + 6.5 * 86_400_000)
  if (isMobile) {
    await page.route('**/api/servers', (route) => route.fulfill({ json: {
      self: { name: 'A long server name for the build workspace' },
      items: [{ key: 'attic1', name: 'Attic', address: 'attic.example', state: 'offline' }],
    } }))
  }
  await page.routeWebSocket(/\/api\/ws$/, (ws) => {
    ws.connectToServer().onMessage((message) => {
      const frame = JSON.parse(String(message)) as { type: string; data: Snapshot }
      if (frame.type !== 'derived') return ws.send(message)
      const sessions = frame.data.sessions.map((one) => one.id === session.id ? {
        ...one,
        quota: [{ window: 'five_hour', used_percent: 12 }, { window: 'weekly', used_percent: 100 }],
        paused: isMobile ? { window: 'weekly', since: since.toISOString(), until: until.toISOString() } : undefined,
      } : one)
      ws.send(JSON.stringify({ ...frame, data: { ...frame.data, sessions } }))
    })
  })
  try {
    await page.goto(`${loadState().baseURL}/sessions/${session.id}?view=chat`)
    const header = page.locator('[data-chat-header]')
    await expect(header.getByRole('heading', { name: /Quota example/ })).toBeVisible()
    await expect(header.locator('[data-quota]')).toContainText('week 100%')
    await header.getByRole('button', { name: 'Session actions' }).click()
    const actions = page.getByRole('dialog', { name: 'Session actions' })
    await expect(actions.getByRole('heading', { name: /Quota example/ })).toBeVisible()
    await expect(actions.locator('[data-quota]')).toHaveCount(0)
    await page.keyboard.press('Escape')
    await expect(actions).toBeHidden()
    if (isMobile) {
      await showTerminal(page)
      const terminalTitle = page.getByRole('heading', { name: /Quota example/ })
      const terminalHeader = terminalTitle.locator('..')
      const quota = terminalHeader.locator('[data-quota]')
      const server = terminalHeader.locator('[data-server]')
      const pause = terminalHeader.getByText(/^paused until/)
      const chat = terminalHeader.getByRole('button', { name: 'Chat', exact: true })
      await expect(quota).toContainText('week 100%')
      await expect(server).toBeVisible()
      await expect(pause).toBeVisible()
      await expect(chat).toBeVisible()
      expect((await terminalTitle.boundingBox())!.width).toBeGreaterThan(0)
      const boxes = await Promise.all([quota, server, pause, chat].map((part) => part.boundingBox()))
      for (const [index, box] of boxes.slice(0, -1).entries()) {
        expect(box!.x + box!.width).toBeLessThanOrEqual(boxes[index + 1]!.x)
      }
      await chat.click()
      await page.getByRole('button', { name: /^All sessions/ }).click()
    }
    const list = isMobile ? page.getByRole('main') : page.getByRole('complementary', { name: 'Sidebar' })
    const sessionRow = list.locator(`[data-session="${session.id}"]`)
    await expect(sessionRow.getByRole('link', { name: /Quota example/ })).toBeVisible()
    await expect(sessionRow.locator('[data-quota]')).toHaveCount(0)
  } finally {
    await kill(session.id)
  }
})

test('a session is stopped, listed as ended, resumed and at last deleted', async ({ page }) => {
  const session = await launch('claude', 'the whole life')
  await authenticate(page)
  await openSessionList(page)
  const one = row(page, session.id)
  await one.getByRole('button', { name: /^Actions for / }).click()
  // A phone has one window, and no tabs and panes in it.
  const places = test.info().project.name === 'phone' ? [] : ['Open here', 'Split right', 'Split down', /^New tab/, /^New window/]
  await expect(page.getByRole('menuitem')).toContainText([...places, 'Attach', 'Rename', 'End session'])
  await page.keyboard.press('Escape')

  await choose(page, session.id, 'Attach')
  await expect(dialog(page).locator('pre')).toHaveText((await read(session.id)).attach_command)
  await dialog(page).getByRole('button', { name: 'Close' }).first().click()
  await expect(dialog(page)).toBeHidden()

  await choose(page, session.id, 'End session')
  await dialog(page).getByRole('button', { name: 'End session', exact: true }).click()
  await expect(dialog(page)).toBeHidden()
  await expect(one).toHaveCount(0)
  await page.getByRole('link', { name: 'Overview', exact: true }).click()
  const ended = page.getByRole('region', { name: 'Recent work' }).locator(`[data-session="${session.id}"]`)
  await expect.poll(() => hasTmux(session.tmux_session)).toBe(false)

  await ended.getByRole('button', { name: 'Resume' }).click()
  await expect(page).toHaveURL(new RegExp(`/sessions/${session.id}$`), { timeout: 20_000 })
  await page.goBack()
  await expect(ended).toHaveCount(0)
  await openSessionList(page)
  await expect(one.getByRole('link', { name: /the whole life/ })).toBeVisible()

  await kill(session.id)
  await page.getByRole('link', { name: 'Overview', exact: true }).click()
  await expect(ended).toBeVisible()
  await choose(page, session.id, 'Delete')
  await dialog(page).getByRole('button', { name: 'Delete', exact: true }).click()
  await expect(dialog(page)).toBeHidden()
  await expect(one).toHaveCount(0)
  await expect(read(session.id)).rejects.toThrow('404')
})

test('the search finds live and ended sessions, and stays in the address', async ({ page }) => {
  const live = await launch('shell', 'needle alive')
  const ended = await launch('claude', 'needle ended')
  await kill(ended.id)
  const { baseURL } = await authenticate(page)
  await page.goto(baseURL + '/history')
  await page.getByRole('searchbox', { name: 'Search sessions' }).fill('needle')
  await expect(page).toHaveURL(/q=needle/)
  for (const id of [live.id, ended.id]) await expect(row(page, id)).toBeVisible()

  await page.reload()
  await expect(page.getByRole('searchbox', { name: 'Search sessions' })).toHaveValue('needle')
  await expect(row(page, ended.id)).toBeVisible()
  await page.getByRole('searchbox', { name: 'Search sessions' }).fill('')
  await expect(page).toHaveURL(baseURL + '/history')
  await page.getByRole('tab', { name: 'Live' }).click()
  await expect(row(page, live.id)).toBeVisible()
  await expect(row(page, ended.id)).toHaveCount(0)
  await kill(live.id)
  expect((await read(live.id)).state).toBe('dead')
})

test('a session is closed from its own page, which leads back to the list', async ({ page, isMobile }) => {
  const session = await launch('claude', 'closed from inside')
  await authenticate(page)
  await openSessionList(page)
  await row(page, session.id).getByRole('link', { name: /closed from inside/ }).click()
  await expect(page).toHaveURL(new RegExp(`/sessions/${session.id}$`))
  // A phone has it in the sheet: its header has no room.
  const ask = async () => {
    if (isMobile) await page.getByRole('button', { name: 'Session actions' }).click()
    await page.getByRole('button', { name: 'End session' }).click()
  }
  await ask()
  // The sheet must be gone, with what had the focus in it.
  await expect(page.getByRole('dialog')).toHaveCount(1)
  await dialog(page).getByRole('button', { name: 'Cancel' }).click()
  await expect(page.getByRole('button', { name: isMobile ? 'Session actions' : 'End session' })).toBeFocused()
  await ask()
  await dialog(page).getByRole('button', { name: 'End session', exact: true }).click()
  await expect(dialog(page)).toBeHidden()
  await expect(page).toHaveURL((url) => url.pathname === '/' || url.pathname === '/sessions')
  await expect.poll(() => hasTmux(session.tmux_session)).toBe(false)
  await page.getByRole('link', { name: 'Overview', exact: true }).click()
  await expect(page.getByRole('region', { name: 'Recent work' }).locator(`[data-session="${session.id}"]`)).toHaveCount(1)
  // Back from the roster returns to Overview without reopening the stopped session.
})

test('a session is closed from the sidebar, on the page of another', async ({ page, isMobile }) => {
  test.skip(isMobile, 'a phone uses the Sessions page')
  const here = await launch('claude', 'stays open')
  const there = await launch('claude', 'goes away')
  await authenticate(page)
  await page.goto(new URL(`/sessions/${here.id}`, page.url()).href)
  const side = page.getByRole('complementary', { name: 'Sidebar' })
  const row = side.locator(`[data-session="${there.id}"]`)
  await row.hover()
  await row.getByRole('button', { name: 'Actions for goes away' }).click()
  await page.getByRole('menuitem', { name: 'End session', exact: true }).click()
  await dialog(page).getByRole('button', { name: 'End session', exact: true }).click()
  await expect(dialog(page)).toBeHidden()
  await expect.poll(() => hasTmux(there.tmux_session)).toBe(false)
  await expect(page).toHaveURL(new RegExp(`/sessions/${here.id}$`))
  expect(hasTmux(here.tmux_session)).toBe(true)
  // The page still takes clicks: no layer of the menu or the dialog is left over it.
  await expect(row).toHaveCount(0)
  await expect(side.getByRole('link', { name: /stays open/ })).toBeVisible()
  await kill(here.id)
})

test('renames in the list and restarts the same conversation from Session actions', async ({ page, isMobile }, info) => {
  const session = await start('claude')
  await authenticate(page)
  await openSessionList(page)

  const sessionLink = row(page, session.id).getByRole('link')
  const rename = page.getByRole('dialog', { name: 'Rename session' })
  const renameFromMenu = async () => {
    if (isMobile) {
      await choose(page, session.id, 'Rename')
    } else {
      await sessionLink.click({ button: 'right' })
      await page.getByRole('menuitem', { name: 'Rename', exact: true }).click()
    }
  }
  await renameFromMenu()
  if (!isMobile) {
    await rename.getByRole('button', { name: 'Cancel' }).click()
    await expect(sessionLink).toBeFocused()
    await renameFromMenu()
  }
  const name = rename.getByRole('textbox', { name: 'Session name' })
  await expect(name).toBeFocused()
  await name.fill('Bakery dispatch')
  await name.press('Enter')
  await expect(rename).toBeHidden()
  await expect(sessionLink).toContainText('Bakery dispatch')

  await expect.poll(async () => (await read(session.id)).restart_run_id).toBeTruthy()
  const before = await read(session.id)
  await choose(page, session.id, 'Restart')
  const restart = page.getByRole('dialog', { name: 'Restart session' })
  await restart.getByRole('button', { name: 'Cancel' }).click()
  await expect(restart).toBeHidden()
  expect((await read(session.id)).restart_run_id).toBe(before.restart_run_id)

  await sessionLink.click()
  await expect(page.getByRole('log', { name: 'Conversation' })).toBeVisible()
  const actions = page.getByRole('button', { name: 'Session actions' })
  await actions.click()
  const sheet = page.getByRole('dialog', { name: 'Session actions' })
  await expect(sheet.getByRole('region', { name: 'Session details' })).toContainText(session.id)
  await expect(sheet.getByRole('button', { name: /^Details:/ })).toHaveCount(0)
  await expect(sheet.getByRole('button', { name: /new window|open a shell/i })).toHaveCount(0)
  await expect(sheet.getByRole('link')).toHaveText(isMobile ? ['Overview'] : [])
  const restartButton = sheet.getByRole('button', { name: 'Restart', exact: true })
  const endButton = sheet.getByRole('button', { name: 'End session', exact: true })
  const color = (element: Element) => getComputedStyle(element).color
  expect(await endButton.evaluate(color)).toBe(await restartButton.evaluate(color))
  await sheet.screenshot({ path: info.outputPath('session-actions.png'), animations: 'disabled' })
  await sheet.getByRole('button', { name: 'tmux command', exact: true }).click()
  const command = page.getByRole('dialog', { name: 'Attach to Session' })
  await expect(sheet).toBeHidden()
  await expect(command.locator('pre')).toHaveText(before.attach_command)
  await command.getByRole('button', { name: 'Close', exact: true }).last().click()
  await expect(actions).toBeFocused()
  await actions.click()
  await restartButton.click()
  await expect(sheet).toBeHidden()
  await restart.getByRole('button', { name: 'Restart', exact: true }).click()
  await expect(restart).toBeHidden()
  await expect(actions).toBeFocused()
  await expect(page).toHaveURL((url) => url.pathname === `/sessions/${session.id}`)
  const after = await read(session.id)
  expect(after.state).toBe('running')
  expect(after.session_id).toBe(before.session_id)
  expect(after.restart_run_id).toBeTruthy()
  expect(after.restart_run_id).not.toBe(before.restart_run_id)
  await expect(page.getByRole('log')).toContainText('It is fixed.')
  await kill(session.id)
})

test('following a parent from Session details leaves the sheet closed on Back and Forward', async ({ page }) => {
  const parent = await launch('claude', 'parent conversation')
  const { session: child } = await daemonApi().post<{ session: Row }>('/sessions', {
    agent: 'claude', cwd: loadState().work, label: 'child conversation', parent_id: parent.id,
  })
  try {
    const { baseURL } = await authenticate(page)
    const childURL = `${baseURL}/sessions/${child.id}`
    const parentURL = `${baseURL}/sessions/${parent.id}`
    await page.goto(`${childURL}?view=chat`)
    await page.getByRole('button', { name: 'Session actions' }).click()
    const sheet = page.getByRole('dialog', { name: 'Session actions' })
    await sheet.getByRole('link', { name: 'its parent session' }).click()
    await expect(page).toHaveURL(parentURL)
    await expect(sheet).toBeHidden()
    await page.goBack()
    await expect(page).toHaveURL(childURL)
    await expect(page.getByRole('heading', { name: /child conversation/ })).toBeVisible()
    await expect(sheet).toBeHidden()
    await page.goForward()
    await expect(page).toHaveURL(parentURL)
    await expect(sheet).toBeHidden()
  } finally {
    await kill(child.id)
    await kill(parent.id)
  }
})

test('reconnects an open terminal after Restart', async ({ page, isMobile }) => {
  const session = await start('claude')
  const { baseURL } = await authenticate(page)
  const terminalWires = new Set<WebSocket>()
  const readyWires = new Set<WebSocket>()
  page.on('websocket', (wire) => {
    if (!wire.url().includes(`/sessions/${session.id}/terminal`)) return
    terminalWires.add(wire)
    wire.on('framereceived', ({ payload }) => {
      if (Buffer.isBuffer(payload)) readyWires.add(wire)
    })
  })
  const liveWire = (before: ReadonlySet<WebSocket>) =>
    [...readyWires].some((wire) => !before.has(wire) && !wire.isClosed())
  await page.goto(`${baseURL}/sessions/${session.id}?view=terminal`)
  await expect.poll(() => liveWire(new Set())).toBe(true)
  await expect.poll(async () => (await read(session.id)).restart_run_id).toBeTruthy()
  const before = await read(session.id)

  if (isMobile) {
    await page.getByRole('button', { name: 'Session actions' }).click()
    await page.getByRole('dialog', { name: 'Session actions' }).getByRole('button', { name: 'Restart', exact: true }).click()
  } else {
    const side = page.getByRole('complementary', { name: 'Sidebar' })
    await side.locator(`[data-session="${session.id}"]`).getByRole('link').click({ button: 'right' })
    await page.getByRole('menuitem', { name: 'Restart', exact: true }).click()
  }
  const oldWires = new Set(terminalWires)
  const restart = page.getByRole('dialog', { name: 'Restart session' })
  await restart.getByRole('button', { name: 'Restart', exact: true }).click()
  await expect(restart).toBeHidden()
  await expect.poll(() => liveWire(oldWires)).toBe(true)
  const after = await read(session.id)
  expect(after.restart_run_id).toBeTruthy()
  expect(after.restart_run_id).not.toBe(before.restart_run_id)
  expect(after.session_id).toBe(before.session_id)
  await kill(session.id)
})

test('a temporary session says so, and can be kept', async ({ page }) => {
  const session = await launch('claude', 'Helper for a moment')
  try {
    await daemonApi().patch(`/sessions/${session.id}`, { temporary: true })
    await page.goto(`${loadState().baseURL}/sessions/${session.id}?view=terminal`)
    const keep = page.getByRole('button', { name: 'Keep this session' })
    const actions = page.getByRole('button', { name: 'Session actions' })
    await expect(keep.or(actions).first()).toBeVisible()
    if (!(await keep.isVisible())) await actions.click()
    await expect(page.getByText('Temporary', { exact: true }).first()).toBeVisible()
    expect(await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)).toBeLessThanOrEqual(0)
    await keep.click()
    await expect(page.getByText('Temporary', { exact: true })).toHaveCount(0)
    expect((await daemonApi().get<{ session: { temporary?: boolean } }>(`/sessions/${session.id}`)).session.temporary).toBeUndefined()
  } finally {
    await kill(session.id)
  }
})
