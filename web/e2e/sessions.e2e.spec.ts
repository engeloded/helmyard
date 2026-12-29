import { test, expect, type Page } from '@playwright/test'
import { openSessionList, authenticate, daemonApi, hasTmux, kill, launch } from './helpers'

// A session's life from the list: attach, stop, find, resume and delete.

interface Row {
  id: string
  state: string
  attach_command: string
}

const read = async (id: string) => (await daemonApi().get<{ session: Row }>(`/sessions/${id}`)).session
const row = (page: Page, id: string) => page.getByRole('main').locator(`[data-session="${id}"]`)
// An open dialog hides the page behind it from queries by role, so each is closed before the list is read.
const dialog = (page: Page) => page.getByRole('dialog')
const choose = async (page: Page, id: string, action: string) => {
  await row(page, id).getByRole('button', { name: /^Actions for / }).click()
  await page.getByRole('menuitem', { name: action, exact: true }).click()
}

test('a session is stopped, listed as ended, resumed and at last deleted', async ({ page }) => {
  const session = await launch('claude', 'the whole life')
  await authenticate(page)
  await openSessionList(page)
  const one = row(page, session.id)
  await one.getByRole('button', { name: /^Actions for / }).click()
  // A phone has one window, and no tabs and panes in it.
  const places = test.info().project.name === 'phone' ? [] : ['Open here', 'Split right', 'Split down', /^New tab/, /^New window/]
  await expect(page.getByRole('menuitem')).toHaveText([...places, 'Attach', 'Kill'])
  await page.keyboard.press('Escape')

  await choose(page, session.id, 'Attach')
  await expect(dialog(page).locator('pre')).toHaveText((await read(session.id)).attach_command)
  await dialog(page).getByRole('button', { name: 'Close' }).first().click()
  await expect(dialog(page)).toBeHidden()

  await choose(page, session.id, 'Kill')
  await dialog(page).getByRole('button', { name: 'Kill', exact: true }).click()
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
    await page.getByRole('button', { name: 'Close session' }).click()
  }
  await ask()
  // The sheet must be gone, with what had the focus in it.
  await expect(page.getByRole('dialog')).toHaveCount(1)
  await dialog(page).getByRole('button', { name: 'Cancel' }).click()
  await expect(page.getByRole('button', { name: isMobile ? 'Session actions' : 'Close session' })).toBeFocused()
  await ask()
  await dialog(page).getByRole('button', { name: 'Kill', exact: true }).click()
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
  await page.getByRole('menuitem', { name: 'Kill', exact: true }).click()
  await dialog(page).getByRole('button', { name: 'Kill', exact: true }).click()
  await expect(dialog(page)).toBeHidden()
  await expect.poll(() => hasTmux(there.tmux_session)).toBe(false)
  await expect(page).toHaveURL(new RegExp(`/sessions/${here.id}$`))
  expect(hasTmux(here.tmux_session)).toBe(true)
  // The page still takes clicks: no layer of the menu or the dialog is left over it.
  await expect(row).toHaveCount(0)
  await expect(side.getByRole('link', { name: /stays open/ })).toBeVisible()
  await kill(here.id)
})
