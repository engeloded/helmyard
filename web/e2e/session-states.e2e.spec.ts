import { expect, test, type Browser, type BrowserContextOptions, type Page } from '@playwright/test'
import * as fs from 'node:fs'
import * as path from 'node:path'
import { claudeTalk, codexTalk, endsTurn, needsPermission, PHONE, sessionURL, typeIn, waits } from './chat-talk'
import { daemonApi, kill, layersInHistory, loadState } from './helpers'

// The states of a session against the real daemon: needs you, finished, running and idle, and that a
// finished turn is seen once its page is looked at, on every device.

const DESK: BrowserContextOptions = { viewport: { width: 1440, height: 900 } }

const started: string[] = []
async function talking() {
  const talk = await claudeTalk()
  started.push(talk.id)
  return talk
}
test.afterEach(async () => {
  for (const id of started.splice(0)) await kill(id)
})

type Talk = Awaited<ReturnType<typeof talking>>

/** A page of its own, as of another device. */
async function device(browser: Browser, options: BrowserContextOptions, path = '/') {
  const context = await browser.newContext({ ...options, storageState: process.env.SESSIONBAY_E2E_STORAGE })
  const page = await context.newPage()
  await page.goto(loadState().baseURL + path)
  return page
}

const list = (page: Page) => page.getByRole('navigation', { name: 'Sessions' }).filter({ visible: true })
const group = (page: Page, name: string) => list(page).getByRole('region', { name, exact: true })
const row = (page: Page, id: string) => list(page).locator(`a[data-item="${id}"]`)

/** Rows do not move under the pointer, which a click has left on the list. */
const leaveList = (page: Page) => page.mouse.move(900, 500)

interface Derived {
  sessions: { id: string; activity?: string; left_running?: boolean }[]
  needs_you: { ledger_id?: string; asks: string }[]
}
const stands = async (id: string) => {
  const list = await daemonApi().get<Derived>('/sessions/derived')
  return [list.sessions.find((s) => s.id === id)?.activity, ...list.needs_you.filter((w) => w.ledger_id === id).map((w) => w.asks)].join(' ')
}

/** Claude's turn is over, as its transcript, its process file and its Stop hook tell it. */
function finishes(talk: Talk, text: string) {
  endsTurn(talk, text)
  talk.status('idle')
  waits(talk, 'message', text)
}

test('@small a finished turn shows on every device until one of them looks at it', async ({ browser }) => {
  const talk = await talking()
  const [desk, phone] = [await device(browser, DESK), await device(browser, PHONE, '/sessions')]
  talk.status('busy')
  await expect(row(desk, talk.id).getByText('running', { exact: true })).toBeAttached()
  const noUnreadAction = async () => {
    await row(desk, talk.id).click({ button: 'right' })
    const menu = desk.getByRole('menu')
    await expect(menu).toBeVisible()
    await expect(menu.getByRole('menuitem', { name: 'Mark unread' })).toHaveCount(0)
    await desk.keyboard.press('Escape')
    await leaveList(desk)
  }
  await noUnreadAction()
  finishes(talk, 'All done')
  for (const page of [desk, phone]) await expect(group(page, 'Finished').locator(`[data-item="${talk.id}"]`)).toBeVisible()

  await noUnreadAction()
  await row(desk, talk.id).click()
  for (const page of [desk, phone]) await expect(row(page, talk.id).getByText('idle', { exact: true })).toBeAttached()
  await leaveList(desk)
  for (const page of [desk, phone]) await expect(group(page, 'Finished')).toHaveCount(0)
  expect(await stands(talk.id)).toBe('idle')

  const observer = await device(browser, DESK, `/sessions/${talk.id}`)
  await expect(row(observer, talk.id).getByText('idle', { exact: true })).toBeAttached()

  // Mark it from the desktop sidebar while its page is still open.
  await row(desk, talk.id).click({ button: 'right' })
  await desk.getByRole('menuitem', { name: 'Mark unread' }).click()
  await leaveList(desk)
  await expect.poll(() => stands(talk.id)).toBe('finished message')
  for (const page of [desk, phone, observer]) await expect(group(page, 'Finished').locator(`[data-item="${talk.id}"]`)).toBeVisible()
  await observer.context().close()

  // Opening it again reads it. The phone can also put it back in Finished.
  await row(phone, talk.id).tap()
  await expect.poll(() => stands(talk.id)).toBe('idle')
  await phone.goto(loadState().baseURL + '/sessions')
  const phoneRow = row(phone, talk.id)
  const name = await phoneRow.getAttribute('data-name')
  await phone.getByRole('button', { name: `Actions for ${name}`, exact: true }).tap()
  await phone.getByRole('menuitem', { name: 'Mark unread' }).tap()
  await expect.poll(() => stands(talk.id)).toBe('finished message')
  await expect(group(phone, 'Finished').locator(`[data-item="${talk.id}"]`)).toBeVisible()
  await desk.context().close()
  await phone.context().close()
})

test('a permission is still needed after its page was opened, and goes when it is answered', async ({ browser }) => {
  const talk = await talking()
  const page = await device(browser, DESK)
  needsPermission(talk, 'May it run make?')
  await expect(group(page, 'Needs you').locator(`[data-item="${talk.id}"]`)).toBeVisible()
  await row(page, talk.id).click()
  await expect(page).toHaveURL(new RegExp(`/sessions/${talk.id}`))
  await expect.poll(() => stands(talk.id)).toBe('needs_you dialog')
  await expect(group(page, 'Needs you').locator(`[data-item="${talk.id}"]`)).toBeVisible()
  // The marker is stamped a second ahead, and only what is written after it answers it.
  await page.waitForTimeout(1500)
  talk.user('yes')
  talk.status('busy')
  await leaveList(page)
  await expect(group(page, 'Needs you')).toHaveCount(0)
  await expect(row(page, talk.id).getByText('running', { exact: true })).toBeAttached()
  await page.context().close()
})

test('a turn that ends while its page is open is never shown as finished', async ({ browser }) => {
  const talk = await talking()
  const page = await device(browser, DESK, `/sessions/${talk.id}`)
  talk.status('busy')
  await expect(row(page, talk.id).getByText('running', { exact: true })).toBeAttached()
  await page.evaluate(() => {
    const seen = () => {
      if ([...document.querySelectorAll('h2')].some((h) => h.textContent?.startsWith('Finished'))) document.body.dataset.wasFinished = 'yes'
    }
    new MutationObserver(seen).observe(document.body, { subtree: true, childList: true })
  })
  finishes(talk, 'All done')
  await expect.poll(() => stands(talk.id)).toBe('idle')
  await expect(row(page, talk.id).getByText('idle', { exact: true })).toBeAttached()
  expect(await page.evaluate(() => document.body.dataset.wasFinished)).toBeUndefined()
  await page.context().close()
})

test('a page in the background marks nothing until it is looked at', async ({ browser }) => {
  const talk = await talking()
  const context = await browser.newContext({ ...DESK, storageState: process.env.SESSIONBAY_E2E_STORAGE })
  await context.addInitScript(() => {
    let state = 'hidden'
    Object.defineProperty(document, 'visibilityState', { get: () => state })
    Object.assign(window, { lookAt: () => { state = 'visible'; document.dispatchEvent(new Event('visibilitychange')) } })
  })
  const page = await context.newPage()
  await page.goto(sessionURL(talk.id))
  finishes(talk, 'All done')
  await expect(group(page, 'Finished').locator(`[data-item="${talk.id}"]`)).toBeVisible()
  expect(await stands(talk.id)).toBe('finished message')
  await page.evaluate(() => (window as unknown as { lookAt: () => void }).lookAt())
  await expect(group(page, 'Finished')).toHaveCount(0)
  await expect.poll(() => stands(talk.id)).toBe('idle')
  await context.close()
})

test('a page left alone on a desk marks nothing until somebody is there again', async ({ browser }) => {
  const talk = await talking()
  const context = await browser.newContext({ ...DESK, storageState: process.env.SESSIONBAY_E2E_STORAGE })
  const page = await context.newPage()
  // The browser's time alone runs ahead, past the five minutes that are the default.
  await page.clock.install()
  await page.goto(sessionURL(talk.id))
  await expect(row(page, talk.id)).toBeVisible()
  await page.clock.fastForward('06:00')
  finishes(talk, 'All done')
  await expect(group(page, 'Finished').locator(`[data-item="${talk.id}"]`)).toBeVisible()
  expect(await stands(talk.id)).toBe('finished message')
  await page.mouse.move(600, 400)
  await page.mouse.move(610, 400)
  await expect(group(page, 'Finished')).toHaveCount(0)
  await expect.poll(() => stands(talk.id)).toBe('idle')
  await context.close()
})

// A turn is over, and a command that it left in the background still runs hours later. Both are real
// processes below the session's terminal, started the way each agent starts its own.
for (const agent of ['claude', 'codex'] as const) {
  test(`${agent}: a session is running while its command is, however long after its turn`, async ({ browser }) => {
    const talk = agent === 'claude' ? await claudeTalk() : await codexTalk()
    started.push(talk.id)
    const conversation = path.basename(talk.file, '.jsonl').slice(-36)
    const dir = fs.mkdtempSync(path.join(loadState().home, 'left-'))
    const ends = () => fs.writeFileSync(path.join(dir, 'ends'), '')
    const loop = `bash -c 'while [ ! -e ${dir}/ends ]; do sleep 0.2; done'`
    const tasks = path.join(dir, conversation, 'tasks')
    fs.mkdirSync(tasks, { recursive: true })
    fs.writeFileSync(path.join(dir, 'runs.sh'), agent === 'claude'
      ? `${loop} >${tasks}/dev.output 2>&1 &\nwait\n`
      : `CODEX_THREAD_ID=${conversation} CODEX_TOOL_CALL_ID=exec-dev ${loop} >/dev/null 2>&1 &\nwait\n`)
    const hoursAgo = new Date(Date.now() - 3 * 3600_000).toISOString()
    const line = (entry: object) => talk.raw(`${JSON.stringify({ timestamp: hoursAgo, ...entry })}\n`)
    try {
      if (agent === 'claude') {
        line({ type: 'assistant', message: { role: 'assistant', content: [{ type: 'tool_use', id: 'toolu_dev', name: 'Bash', input: { command: 'npm run dev' } }] } })
        line({ type: 'user', message: { role: 'user', content: [{ type: 'tool_result', tool_use_id: 'toolu_dev', content: 'It runs' }] }, toolUseResult: { stdout: '', backgroundTaskId: 'dev' } })
      } else {
        line({ type: 'event_msg', payload: { type: 'task_started' } })
        line({ type: 'response_item', payload: { type: 'custom_tool_call', call_id: 'c1', name: 'exec', input: 'await tools.exec_command({cmd: "npm run dev"})' } })
        line({ type: 'response_item', payload: { type: 'custom_tool_call_output', call_id: 'c1', output: 'It runs' } })
      }
      typeIn(talk.tmux, `runs ${dir}/runs.sh`)
      const page = await device(browser, DESK, '/sessions')
      if (agent === 'claude') {
        finishes(talk as Awaited<ReturnType<typeof claudeTalk>>, 'It runs in the background')
      } else {
        const size = fs.statSync(talk.file).size
        line({ type: 'event_msg', payload: { type: 'task_complete' } })
        const { env, home, work } = loadState()
        const markers = path.join(env.SESSIONBAY_DATA_DIR, 'markers')
        fs.mkdirSync(markers, { recursive: true })
        fs.writeFileSync(path.join(markers, `${conversation}.json`), JSON.stringify({ conversation, harness: 'codex', cwd: work, config_dir: path.join(home, '.codex'), session_id: talk.id, transcript: talk.file, asks: 'message', size, written_at: new Date().toISOString() }), { mode: 0o600 })
      }
      // Claude is called again when its command ends, Codex is not: its turn is news at once.
      await expect.poll(() => stands(talk.id), { timeout: 20_000 }).toBe(agent === 'claude' ? 'working' : 'working message')
      // Claude counts as working before its command was found. Until then the turn can show as finished for a
      // moment, and a page that is open on it would take it as read.
      await expect.poll(async () => (await daemonApi().get<Derived>('/sessions/derived')).sessions.find((s) => s.id === talk.id)?.left_running).toBe(true)
      await expect(row(page, talk.id).getByText('running', { exact: true })).toBeAttached()
      await expect(group(page, 'Finished')).toHaveCount(0)
      if (agent === 'codex') {
        // The alert goes two minutes after the turn: here the bell is given it at once.
        const wait = (await daemonApi().get<Derived>('/sessions/derived')).needs_you.find((one) => one.ledger_id === talk.id)
        await page.route('**/api/notifications', (route) => route.fulfill({ json: { items: [{ ...wait, id: 1, timestamp: hoursAgo, edge: 'finished', title: 'Its turn ended' }] } }))
        await page.reload()
        await expect(row(page, talk.id).getByText('running', { exact: true })).toBeAttached()
        await page.getByRole('button', { name: /^Notifications/ }).filter({ visible: true }).first().click()
        await expect(page.getByRole('list', { name: 'Notification history' }).getByText('Its turn ended')).toBeVisible()
        await page.keyboard.press('Escape')
        await layersInHistory(page, 0)
      }
      await page.goto(`${sessionURL(talk.id)}?view=chat`)
      await expect(page.getByRole('button', { name: /running command/ })).toHaveText('1 running', { timeout: 30_000 })
      await expect(row(page, talk.id).getByText('running', { exact: true })).toBeAttached()
      await page.goto(loadState().baseURL + '/sessions')
      ends()
      if (agent === 'claude') await expect(group(page, 'Finished').locator(`[data-item="${talk.id}"]`)).toBeVisible({ timeout: 20_000 })
      else await expect(row(page, talk.id).getByText('idle', { exact: true })).toBeAttached({ timeout: 20_000 })
      await page.context().close()
    } finally {
      ends()
    }
  })
}

test('an idle session with no finished turn on record can be marked unread', async ({ browser }) => {
  const talk = await talking()
  const [desk, phone] = [await device(browser, DESK), await device(browser, PHONE, '/sessions')]
  // A turn that no hook told of, as after a restart: only the transcript and Claude's own file say it.
  endsTurn(talk, 'All done')
  talk.status('idle')
  await expect(row(desk, talk.id).getByText('idle', { exact: true })).toBeAttached()
  await row(desk, talk.id).click({ button: 'right' })
  await desk.getByRole('menuitem', { name: 'Mark unread' }).click()
  await leaveList(desk)
  for (const page of [desk, phone]) await expect(group(page, 'Finished').locator(`[data-item="${talk.id}"]`)).toBeVisible()

  await row(phone, talk.id).tap()
  await expect.poll(() => stands(talk.id)).toBe('idle')
  await phone.goto(loadState().baseURL + '/sessions')
  const name = await row(phone, talk.id).getAttribute('data-name')
  await phone.getByRole('button', { name: `Actions for ${name}`, exact: true }).tap()
  await phone.getByRole('menuitem', { name: 'Mark unread' }).tap()
  await expect.poll(() => stands(talk.id)).toBe('finished message')
  await desk.context().close()
  await phone.context().close()
})
