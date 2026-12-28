import { test, expect, type Page } from '@playwright/test'
import { authenticate, daemonApi, hasTmux, kill, launch } from './helpers'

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
  const live = page.getByRole('region', { name: 'Live' }).locator(`[data-session="${session.id}"]`)
  const ended = page.getByRole('region', { name: 'Recent work' }).locator(`[data-session="${session.id}"]`)
  await expect(live).toHaveCount(0)
  await expect.poll(() => hasTmux(session.tmux_session)).toBe(false)

  await ended.getByRole('button', { name: 'Resume' }).click()
  await expect(page).toHaveURL(new RegExp(`/sessions/${session.id}$`), { timeout: 20_000 })
  await page.goBack()
  await expect(live.getByRole('link', { name: 'Open session the whole life' })).toBeVisible()
  await expect(ended).toHaveCount(0)

  await kill(session.id)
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
