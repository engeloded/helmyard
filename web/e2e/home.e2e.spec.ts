import { test, expect, type Page } from '@playwright/test'
import { openSessionList, authenticate, daemonApi, hasTmux, kill, launch, loadState, loginCode, tmux, showTerminal } from './helpers'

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
  await openSessionList(page)
  const shown = () =>
    page.getByRole('main').locator('section[aria-label="Live"] section').evaluateAll((all) => all.map((s) => s.getAttribute('aria-label')))
  await expect.poll(served).toEqual(expect.arrayContaining(['PROJ-1', 'second batch']))
  // Both are read again each time: activity can reorder the groups.
  if (!isMobile) await expect.poll(async () => JSON.stringify(await shown()) === JSON.stringify(await served())).toBe(true)

  const group = page.getByRole('main').getByRole('region', { name: 'PROJ-1' })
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
  await expect(page.getByRole('main').getByRole('button', { name: 'Search or start anything' })).toHaveCount(0)
  await expect(page.getByRole('button', { name: 'Search or start anything' })).toBeVisible()
})
