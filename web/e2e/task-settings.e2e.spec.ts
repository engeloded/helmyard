import { test, expect, type Page } from '@playwright/test'
import * as cp from 'node:child_process'
import * as fs from 'node:fs'
import * as path from 'node:path'
import { config, makeRun } from './setup'
import { STATE_ENV } from './state'
import { inPane, panes, pick, sidebar } from './tabs'

// The settings of a board of SessionBay Tasks, with the real engine and a board of this test's own.

const shot = (page: Page, name: string) => (process.env.SESSIONBAY_SHOTS ? page.screenshot({ fullPage: true, path: `${process.env.SESSIONBAY_SHOTS}/${name}-${test.info().project.name}.png` }) : undefined)

test.describe('the settings of a board', () => {
  test.use({ storageState: { cookies: [], origins: [] } })

  let run: Awaited<ReturnType<typeof makeRun>>
  let shared: string | undefined
  const sessionbay = (...args: string[]) => cp.execFileSync(run.state.bin, args, { env: run.state.env, cwd: run.state.work, stdio: ['ignore', 'pipe', 'pipe'], encoding: 'utf8' })
  const told = () => JSON.parse(sessionbay('taskctl', '--json', 'project', 'settings', 'shop')).data as { file: string; text: string }
  const tickets = () => (JSON.parse(sessionbay('taskctl', '--json', '--project', 'shop', 'list')).data as { id: string }[]).map(({ id }) => id)

  test.beforeAll(async () => {
    test.setTimeout(180_000)
    shared = process.env[STATE_ENV]
    run = await makeRun((root) => [config(), 'experimental: { tasks: true }', `projects: { store: { folder: ${JSON.stringify(path.join(root, 'work'))}, tasks: { mode: builtin } } }`, ''].join('\n'), { GIT_CONFIG_GLOBAL: '/dev/null' })
    sessionbay('tasks', 'install')
    sessionbay('taskctl', 'project', 'add', 'shop', '--root', run.state.work, '--prefix', 'SHOP', '--database')
    sessionbay('taskctl', '--project', 'shop', 'create', '--title', 'The total is wrong', '--type', 'Task', '--priority', 'P1', '--component', 'web', '--effort', 'S')
  })
  test.afterAll(async () => {
    try {
      await run?.teardown()
    } finally {
      process.env[STATE_ENV] = shared
    }
  })
  test.beforeEach(({ context }) => context.addCookies(run.cookies))

  const field = (page: Page, name: string) => page.getByRole('textbox', { name, exact: true })
  const save = (page: Page) => page.getByRole('button', { name: 'Save', exact: true })

  async function open(page: Page) {
    await page.goto(`${run.state.baseURL}/tasks?board=shop`)
    await page.getByRole('link', { name: 'Board settings' }).click()
    await expect(page.getByRole('heading', { level: 1, name: 'Board settings' })).toBeVisible()
    await expect(field(page, 'Daily backups')).toBeVisible()
  }

  test('a change applies, and the tickets stay', async ({ page }) => {
    await open(page)
    await shot(page, 'settings')
    await field(page, 'Acronyms').fill('pos')
    await page.getByRole('button', { name: 'Add an axis' }).click()
    await field(page, 'Name').fill('area')
    await field(page, 'Values, one on each line').fill('web\ntill')
    await expect(save(page)).toBeEnabled()
    await shot(page, 'settings-changed')
    await save(page).click()
    await expect(page.getByText('Settings saved', { exact: true })).toBeVisible()
    await expect(save(page)).toHaveCount(0)
    expect(JSON.parse(told().text)).toMatchObject({ components: { acronyms: ['pos'] }, labels: { axes: [{ name: 'area', values: ['web', 'till'] }] } })
    expect(tickets()).toEqual(['SHOP-001'])
    // The same page in light, which the app keeps in the browser.
    await page.evaluate((key) => localStorage.setItem(key, 'light'), 'sessionbay-theme')
    await page.reload()
    await expect(page.locator('html')).toHaveClass(/light/)
    await expect(field(page, 'Name')).toHaveValue('area')
    await field(page, 'Name').scrollIntoViewIfNeeded()
    await shot(page, 'settings-light')
    expect(await page.locator('#main-content').evaluate((m) => m.scrollWidth - m.clientWidth)).toBeLessThanOrEqual(0)
    await page.getByRole('link', { name: 'Tasks', exact: true }).first().click()
    await expect(page.locator('[data-ticket="SHOP-001"]')).toBeVisible()
  })

  test('a bad value is refused in plain words, and leaving asks first', async ({ page }) => {
    await open(page)
    const before = told().text
    await field(page, 'Daily backups').fill('-1')
    await expect(page.getByRole('alert').filter({ hasText: 'must be from 0 to 1000' })).toBeVisible()
    await expect(save(page)).toBeDisabled()
    await shot(page, 'settings-wrong')
    await page.goBack()
    const leave = page.getByRole('dialog', { name: 'Leave without saving?' })
    await leave.getByRole('button', { name: 'Stay' }).click()
    await expect(field(page, 'Daily backups')).toHaveValue('-1')
    await page.getByRole('button', { name: 'Discard' }).click()
    await expect(page.getByRole('alert').filter({ hasText: 'must be' })).toHaveCount(0)
    expect(told().text).toBe(before)
  })

  test('somebody else’s change is not overwritten unasked', async ({ page }) => {
    await open(page)
    const { file, text } = told()
    await field(page, 'Acronyms').fill('till')
    fs.writeFileSync(path.resolve(file), JSON.stringify({ ...JSON.parse(text), backup: { keep: 5 } }))
    await expect(page.getByText('The file was changed since you opened it')).toBeVisible()
    await page.getByRole('button', { name: 'Take the file, drop my changes' }).click()
    await expect(field(page, 'Daily backups')).toHaveValue('5')
    await expect(save(page)).toHaveCount(0)
  })

  test('changes are asked about before their pane goes', async ({ page, isMobile }) => {
    test.skip(isMobile, 'a phone has no such keys')
    await page.goto(`${run.state.baseURL}/history`)
    await page.keyboard.press('Alt+Shift+KeyD')
    await pick(page, 'tasks')
    await inPane(page, 'Tasks').getByRole('link', { name: 'Board settings' }).click()
    const acronyms = inPane(page, 'Tasks').getByRole('textbox', { name: 'Acronyms', exact: true })
    await acronyms.fill('unsaved')
    const dialog = page.getByRole('dialog', { name: 'Leave without saving?' })
    await page.keyboard.press('Alt+Shift+KeyW')
    await dialog.getByRole('button', { name: 'Stay' }).click()
    await expect(panes(page)).toHaveCount(2)
    await sidebar(page).getByRole('link', { name: 'Tasks', exact: true }).click()
    await dialog.getByRole('button', { name: 'Stay' }).click()
    await expect(acronyms).toHaveValue('unsaved')
    await sidebar(page).getByRole('link', { name: 'Tasks', exact: true }).click()
    await dialog.getByRole('button', { name: 'Leave' }).click()
    await expect(inPane(page, 'Tasks').locator('[data-ticket="SHOP-001"]')).toBeVisible()
  })

  test('works by keyboard alone', async ({ page, isMobile }) => {
    test.skip(isMobile, 'a phone has no such keys')
    await open(page)
    await field(page, 'Prefix').focus()
    const keep = field(page, 'Daily backups')
    for (let i = 0; i < 20 && !(await keep.evaluate((el) => el === document.activeElement)); i++) await page.keyboard.press('Tab')
    await expect(keep).toBeFocused()
    await page.keyboard.press('ControlOrMeta+a')
    await page.keyboard.type('4')
    await expect(save(page)).toBeEnabled()
    await page.keyboard.press('Enter')
    await expect(page.getByText('Settings saved', { exact: true })).toBeVisible()
    expect(JSON.parse(told().text)).toMatchObject({ backup: { keep: 4 } })
  })
})
