import { test, expect, type Page } from '@playwright/test'
import { openSessionList, authenticate, daemonApi, hasTmux, kill, launch, loadState, loginCode, tmux, showTerminal } from './helpers'
import { overviewWorld } from './overview-world'
import { config, makeRun } from './setup'

// The home page against the real daemon: its groups, a helper under its session, a start of each
// fake agent from the dialog, what there is to recover, and logging out.

interface Row {
  id: string
  agent: string
  permission_mode: string
  tmux_session: string
  session_id: string
  state: string
}

const read = async (id: string) => (await daemonApi().get<{ session: Row }>(`/sessions/${id}`)).session
const row = (page: Page, id: string) => page.getByRole('main').locator(`[data-session="${id}"]`)

async function start(page: Page, agent: string) {
  await page.getByRole('button', { name: 'New session' }).click()
  const dialog = page.getByRole('dialog')
  await expect(dialog.getByLabel('Agent')).toHaveValue('shell')
  await dialog.getByLabel('Agent').selectOption(agent)
  await expect(dialog.getByLabel('Permission mode')).toHaveValue('ask')
  // The last used folder, which depends on the tests before this one.
  await expect(dialog.getByLabel('Folder')).not.toHaveValue('')
  await dialog.getByLabel('Folder').fill(loadState().work)
  await dialog.getByLabel('Name').fill(`${agent} from the dialog`)
  await dialog.getByRole('button', { name: 'Launch' }).click()
  await expect(page).toHaveURL(/\/sessions\/[^/]+$/)
  return new URL(page.url()).pathname.split('/').pop()!
}

for (const agent of ['claude', 'codex', 'shell']) {
  test(`@small a ${agent} session is started from the dialog, asking for permissions`, async ({ page }) => {
    const { baseURL } = await authenticate(page)
    const id = await start(page, agent)
    await showTerminal(page)
    const session = await read(id)
    expect(session).toMatchObject({ agent, permission_mode: 'ask' })
    await page.goto(baseURL + '/sessions')
    await expect(row(page, id).getByRole('link', { name: new RegExp(`${agent} from the dialog`) })).toBeVisible()
    await kill(id)
    await expect(row(page, id)).toHaveCount(0)
  })
}

test('the groups stand in the order of the daemon, and a helper under its session', async ({ page, isMobile }) => {
  const api = daemonApi()
  const post = async (body: object) =>
    (await api.post<{ session: Row }>('/sessions', { agent: 'claude', cwd: loadState().work, ...body })).session
  const first = await post({ label: 'PROJ-1 lead', group: 'first batch' })
  const second = await post({ label: 'second lead', group: 'second batch' })
  const helper = await post({ label: 'a helper', parent_id: first.id })
  const ids = [first.id, second.id, helper.id]
  await authenticate(page)

  const served = async () =>
    (await api.get<{ groups: { title: string }[] }>('/sessions/derived')).groups.map((g) => g.title)
  await expect.poll(served).toEqual(expect.arrayContaining(['first batch', 'second batch']))
  await openSessionList(page)
  const shown = () =>
    page.getByRole('main').locator('section[aria-label="Live"] section').evaluateAll((all) => all.map((s) => s.getAttribute('aria-label')))
  // Both are read again each time: activity can reorder the groups.
  if (!isMobile) await expect.poll(async () => JSON.stringify(await shown()) === JSON.stringify(await served())).toBe(true)

  const group = page.getByRole('main').getByRole('region', { name: 'first batch' })
  await expect(group.locator(`[data-session="${first.id}"]`)).toBeVisible()
  await expect(group.locator(`[data-session="${helper.id}"]`)).toBeVisible()
  for (const id of ids.reverse()) await kill(id)
})

test('sessions whose terminals were lost are listed, resumed or dismissed', async ({ page }) => {
  const back = await launch('claude', 'to resume after the loss')
  const gone = await launch('codex', 'to dismiss after the loss')
  for (const s of [back, gone]) await expect.poll(async () => (await read(s.id)).session_id).not.toBe('')
  const conversation = (await read(back.id)).session_id
  await authenticate(page)

  tmux('kill-server')
  const listed = async () =>
    (await daemonApi().get<{ items: { session: Row }[] }>('/recovery')).items.map((i) => i.session.id)
  await expect.poll(listed, { timeout: 30_000 }).toEqual(expect.arrayContaining([back.id, gone.id]))

  const item = (name: string) => page.getByRole('listitem', { name })
  await expect(item('to resume after the loss')).toContainText('its terminal disappeared')
  await item('to dismiss after the loss').getByRole('button', { name: 'Dismiss' }).click()
  await expect(item('to dismiss after the loss')).toHaveCount(0)
  await item('to resume after the loss').getByRole('button', { name: 'Resume' }).click()
  await expect.poll(async () => (await read(back.id)).state, { timeout: 20_000 }).toBe('running')
  expect((await read(back.id)).session_id).toBe(conversation)
  await expect.poll(async () => hasTmux((await read(back.id)).tmux_session)).toBe(true)
  await expect(item('to resume after the loss')).toHaveCount(0)
  await kill(back.id)
})

// With a login of its own: logging out ends the login, which the other tests share.
test.describe('logging out', () => {
  test.use({ storageState: { cookies: [], origins: [] } })

  test('ends the login of this browser', async ({ page, isMobile }) => {
    const { baseURL } = loadState()
    await page.goto(`${baseURL}/login#code=${loginCode().code}`)
    await page.getByRole('button', { name: 'Log in' }).click()
    await expect(page.getByRole('heading', { level: 1, name: 'Overview' })).toBeVisible()
    if (isMobile) {
      await page.getByRole('button', { name: 'More controls' }).click()
      await page.getByRole('button', { name: 'Log out' }).click()
    } else {
      await page.getByRole('button', { name: 'More', exact: true }).click()
      await page.getByRole('menuitem', { name: 'Log out' }).click()
    }
    await expect(page).toHaveURL(`${baseURL}/login`)
    await page.goto(baseURL + '/')
    await expect(page).toHaveURL(`${baseURL}/login`)
  })
})

test('the overview has a clock with the date and keeps search in the shell', async ({ page }) => {
  await authenticate(page)
  const clock = page.locator('time[data-clock]')
  await expect(clock).toHaveText(/\d{1,2}:\d{2}/)
  await expect(clock).toBeVisible()
  // Without it the digits of the heading face stand at different heights.
  await expect(clock).toHaveCSS('font-feature-settings', /"lnum"/)
  for (const part of await clock.locator('.font-sans').all()) await expect(part).toHaveCSS('font-family', /^"?Geist/)
  await expect(page.getByRole('main').getByRole('button', { name: 'Search or start anything' })).toHaveCount(0)
  await expect(page.getByRole('button', { name: 'Search or start anything' })).toBeVisible()
})

test('Overview follows the approved order and shows each response type and its destination', async ({ page, isMobile }, info) => {
  const sample = await overviewWorld(page)
  await page.setViewportSize(isMobile ? { width: 390, height: 844 } : { width: 1440, height: 1205 })
  await page.emulateMedia({ colorScheme: 'dark' })
  await authenticate(page)
  const main = page.getByRole('main')
  const hero = main.getByText('Welcome back.')
  const needs = main.getByRole('region', { name: 'Needs you now' })
  const progress = main.getByRole('region', { name: 'Progress' })
  const projects = main.getByRole('region', { name: 'Projects' })
  await expect(hero).toBeInViewport()
  await expect(main.getByRole('heading', { level: 2 })).toHaveText([
    'Needs you now', 'Progress', 'Finished', 'To recover', 'Recent work', 'Projects', 'Activity', 'At a glance',
  ])
  for (const [type, row, chat] of [
    ['Plan to review', sample.plan, true], ['Response needed', sample.permit, true], ['Question', sample.question, false],
  ] as const) {
    const card = needs.locator(`[data-session="${row.id}"]`)
    await expect(card.getByText(type, { exact: true })).toBeVisible()
    await expect(card.getByRole('link', { name: `Open session ${row.name}` })).toHaveAttribute('href', `/sessions/${row.id}${chat ? '?view=chat' : ''}`)
  }
  await expect(progress.getByRole('link', { name: /^Pull requests:/ })).toBeVisible()
  const primary = (await progress.boundingBox())!
  const secondary = (await projects.boundingBox())!
  if (isMobile) {
    expect(secondary.x).toBe(primary.x)
    expect(secondary.y).toBeGreaterThan(primary.y + primary.height)
  } else {
    expect(secondary.x).toBeGreaterThan(primary.x + primary.width)
    expect(secondary.y).toBe(primary.y)
  }
  await page.screenshot({ path: info.outputPath('overview.png'), animations: 'disabled' })
  await page.evaluate(() => localStorage.setItem('sessionbay-theme', 'light'))
  await page.reload()
  await expect(page.locator('html')).toHaveClass(/\blight\b/)
  await expect(needs.getByText('Plan to review')).toBeVisible()
  await page.screenshot({ path: info.outputPath('overview-light.png'), animations: 'disabled' })
  if (isMobile) await page.setViewportSize({ width: 320, height: 620 })
  expect(await main.evaluate((el) => el.scrollWidth)).toBe(await main.evaluate((el) => el.clientWidth))
})

test('the live sidebar and phone drawer use status order across projects', async ({ page, isMobile }, info) => {
  const sample = await overviewWorld(page)
  await authenticate(page)
  if (isMobile) await page.locator('header').getByRole('button', { name: 'Sessions', exact: true }).tap()
  const panel = isMobile ? page.getByRole('dialog', { name: 'Sessions' }) : page.getByRole('complementary', { name: 'Sidebar' })
  const list = panel.getByRole('navigation', { name: 'Sessions' })
  const states = list.locator(':scope > section')
  await expect(states).toHaveCount(4)
  expect(await states.evaluateAll((regions) => regions.map((el) => el.getAttribute('aria-label')))).toEqual([
    'Needs you', 'Finished', 'Live', 'Idle',
  ])
  for (const [name, row] of [
    ['Needs you', sample.plan], ['Finished', sample.done], ['Live', sample.live], ['Live', sample.starting], ['Live', sample.stopping],
    ['Idle', sample.paused], ['Idle', sample.idle], ['Idle', sample.open], ['Idle', sample.exited],
  ] as const) {
    await expect(list.getByRole('region', { name, exact: true }).locator(`[data-item="${row.id}"]`)).toBeVisible()
  }
  const working = list.locator(`[data-item="${sample.live.id}"]`)
  await working.focus()
  // The title of the next section is a stop on the way.
  await page.keyboard.press('ArrowDown')
  await page.keyboard.press('ArrowDown')
  await expect(list.locator(`[data-item="${sample.open.id}"]`)).toBeFocused()
  await page.screenshot({ path: info.outputPath('roster.png'), animations: 'disabled' })
})

test('first use keeps welcome first with the clock off and opens the launch dialog', async ({ page }) => {
  const run = await makeRun(() => config() + 'theme: {clock: false, palette: iris}\n')
  try {
    await page.context().addCookies(run.cookies)
    await authenticate(page)
    const main = page.getByRole('main')
    await expect(main.getByText('Welcome to SessionBay.')).toBeVisible()
    await expect(main.locator('time[data-clock]')).toHaveCount(0)
    await expect(main.getByText('Nothing needs your attention.')).toBeVisible()
    await main.getByRole('button', { name: 'Choose the folder, the model and the first message' }).click()
    await expect(page.getByRole('dialog').getByLabel('Folder', { exact: true })).toBeVisible()
  } finally {
    await run.teardown()
  }
})

test('the Ended history tab paginates separately from active sessions', async ({ page, isMobile }) => {
  test.setTimeout(90_000)
  const run = await makeRun(() => config())
  try {
    await page.context().addCookies(run.cookies)
    const active = await launch('shell', 'pagination active')
    for (let i = 0; i < 26; i += 5) {
      await Promise.all(Array.from({ length: Math.min(5, 26 - i) }, async (_, j) => {
        const ended = await launch('shell', `pagination terminated ${i + j + 1}`)
        await kill(ended.id)
      }))
    }
    await expect.poll(() => daemonApi().get('/sessions?state=dead&q=pagination+terminated')).toMatchObject({ total: 26 })
    await authenticate(page)
    const main = page.getByRole('main')
    const activeRow = (root: typeof main) => root.locator(`[data-session="${active.id}"]`)
    if (isMobile) await page.locator('header').getByRole('button', { name: 'Sessions', exact: true }).tap()
    const roster = isMobile ? page.getByRole('dialog', { name: 'Sessions' }) : page.getByRole('complementary', { name: 'Sidebar' })
    await expect(activeRow(roster)).toBeVisible()
    await expect(roster.getByText('pagination terminated', { exact: false })).toHaveCount(0)
    await expect(roster.getByRole('link', { name: 'Terminated', exact: true })).toHaveCount(0)
    if (isMobile) await roster.getByRole('button', { name: 'Close' }).tap()
    await openSessionList(page)
    await main.getByRole('link', { name: 'Session history' }).click()
    const served = page.waitForResponse((res) => {
      const url = new URL(res.url())
      return url.pathname === '/api/sessions' && url.searchParams.get('state') === 'dead' && url.searchParams.get('limit') === '25'
    })
    await main.getByRole('tab', { name: 'Ended', exact: true }).click()
    expect((await served).ok()).toBe(true)
    await expect(main.getByRole('heading', { name: 'Terminated sessions' })).toBeVisible()
    await expect(activeRow(main)).toHaveCount(0)
    await main.getByRole('searchbox').fill('pagination terminated')
    await expect(main.getByRole('status')).toHaveText('26 sessions')
    await expect(main.locator('[data-session]')).toHaveCount(25)
    await main.getByRole('button', { name: 'Next page' }).click()
    await expect(main.getByText('Page 2 of 2')).toBeVisible()
    await expect(main.locator('[data-session]')).toHaveCount(1)
    await page.reload()
    await expect(main.getByRole('heading', { name: 'Terminated sessions' })).toBeVisible()
    await expect(main.locator('[data-session]')).toHaveCount(1)
    await main.getByRole('button', { name: 'Previous page' }).click()
    await expect(main.locator('[data-session]')).toHaveCount(25)
    await main.getByRole('link', { name: 'Active sessions' }).click()
    await expect(main.getByRole('heading', { name: 'Sessions', exact: true })).toBeVisible()
    await expect(activeRow(main)).toBeVisible()
    await expect(main.getByText('pagination terminated', { exact: false })).toHaveCount(0)
  } finally {
    await run.teardown()
  }
})
