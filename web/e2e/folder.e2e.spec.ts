import { test, expect, type Locator, type Page } from '@playwright/test'
import * as cp from 'node:child_process'
import * as fs from 'node:fs'
import * as path from 'node:path'
import * as readline from 'node:readline'
import { fileURLToPath } from 'node:url'
import { startDaemon, stopDaemon } from './daemon'
import { authenticate, daemonApi, hasTmux, loadState, restartAsked, tmux } from './helpers'
import { config, makeRun } from './setup'
import { STATE_ENV } from './state'

test('a folder of the New session dialog is browsed to', async ({ page }) => {
  const root = path.join(loadState().root, 'browse')
  fs.mkdirSync(path.join(root, 'outer', 'inner'), { recursive: true })
  await authenticate(page)
  await page.getByRole('button', { name: 'New session' }).click()
  const dialog = page.getByRole('dialog', { name: 'New session' })
  const folder = dialog.getByLabel('Folder', { exact: true })
  if ((await folder.getAttribute('inputmode')) === 'none') {
    // On a phone the list fills the screen, and a typed path is taken with its row.
    await folder.click()
    const sheet = page.getByRole('dialog', { name: 'Folders' })
    await sheet.getByLabel('Search folders').fill(path.join(root, 'ou'))
    await sheet.getByRole('option', { name: /^outer/ }).click()
    await expect(sheet).toBeHidden()
    await expect(folder).toHaveValue(path.join(root, 'outer'))
    await folder.fill(root)
  } else {
    // A typed path lists the real folders, and Tab completes it.
    await folder.fill(path.join(root, 'ou'))
    await expect(dialog.getByRole('option', { name: /^outer/ })).toBeVisible()
    await folder.press('Tab')
    await expect(folder).toHaveValue(path.join(root, 'outer') + '/')
    await folder.press('Escape')
    await expect(dialog).toBeVisible()
    await folder.fill(root)
    await folder.press('Escape')
  }
  await dialog.getByRole('button', { name: 'Browse' }).click()
  const picker = page.getByRole('dialog', { name: 'Choose a folder' })
  await picker.getByRole('button', { name: 'outer' }).click()
  await picker.getByRole('button', { name: 'inner' }).click()
  await expect(picker.getByText('No folders in here.')).toBeVisible()
  await picker.getByRole('button', { name: 'Use this folder' }).click()
  await expect(picker).toBeHidden()
  await expect(dialog.getByLabel('Folder', { exact: true })).toHaveValue(path.join(root, 'outer', 'inner'))
})

// A project with several folders, from the Settings to a ticket's session in a sibling repository. The repositories
// are made up: shop is the main folder, api and billing stand beside it, a worktree of api is outside all of them,
// and notes belongs to no project. One daemon for each source of tickets, whose tests build on each other.

const REPO = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '../..')
const SHOTS = process.env.SESSIONBAY_SHOTS

// systemctl only notes the wish for a restart, as in the settings spec.
const FAKE_SYSTEMCTL = `#!/usr/bin/python3
import json, os, sys
root = os.path.dirname(os.path.dirname(os.path.realpath(__file__)))
if "show" in sys.argv:
    print(json.load(open(os.path.join(root, "data", "daemon.json")))["pid"])
elif "restart" in sys.argv:
    open(os.path.join(root, "restart-wanted"), "w").close()
`

type Run = Awaited<ReturnType<typeof makeRun>>

interface World {
  run: Run
  at: Record<'shop' | 'api' | 'billing' | 'notes' | 'website' | 'worktree', string>
  stop: () => Promise<void>
}

/** The repositories below the run's home, so that the pages show them with ~. */
function repositories(home: string): World['at'] {
  const env = { PATH: '/usr/bin:/bin', HOME: home, GIT_CONFIG_GLOBAL: '/dev/null', GIT_AUTHOR_NAME: 'Ann', GIT_AUTHOR_EMAIL: 'ann@example.invalid', GIT_COMMITTER_NAME: 'Ann', GIT_COMMITTER_EMAIL: 'ann@example.invalid' }
  const git = (cwd: string, ...args: string[]) => cp.execFileSync('git', args, { cwd, env, stdio: 'ignore' })
  const at = Object.fromEntries(['shop', 'api', 'billing', 'notes', 'website'].map((name) => [name, path.join(home, 'code', name)])) as World['at']
  for (const folder of Object.values(at)) {
    fs.mkdirSync(folder, { recursive: true })
    git(folder, 'init', '-b', 'main')
    git(folder, 'commit', '--allow-empty', '-m', 'Start')
  }
  at.worktree = path.join(home, 'worktrees', 'api-retry')
  fs.mkdirSync(path.dirname(at.worktree), { recursive: true })
  git(at.api, 'worktree', 'add', '-b', 'retry', at.worktree)
  return at
}

const ACTIONS = ['actions:', '  chat: { label: Chat, prompt: "Read {key} and wait.", agent: shell }']

/** A daemon of its own, which takes itself for the service. */
async function world(projects: (at: World['at']) => string[], env: Record<string, string> = {}): Promise<World> {
  const bin = fs.mkdtempSync('/tmp/sessionbay-bin-')
  let at!: World['at']
  const run = await makeRun((root) => {
    const own = path.join(root, 'bin')
    fs.mkdirSync(own)
    fs.writeFileSync(path.join(own, 'systemctl'), FAKE_SYSTEMCTL, { mode: 0o755 })
    fs.symlinkSync(own, path.join(bin, 'now'))
    at = repositories(path.join(root, 'home'))
    return [config().replace('default_agent: shell', 'default_agent: claude'), 'projects:', ...projects(at), ...ACTIONS, ''].join('\n')
  }, { PATH: `${path.join(bin, 'now')}:/usr/local/bin:/usr/bin:/bin`, GIT_CONFIG_GLOBAL: '/dev/null', ...env })
  return {
    run,
    at,
    stop: async () => {
      try {
        await run.teardown()
      } finally {
        fs.rmSync(bin, { recursive: true, force: true })
      }
    },
  }
}

/** A picture for a person, by day and by night. */
async function shot(page: Page, name: string, scrolled?: Locator) {
  if (!SHOTS) return
  await scrolled?.evaluate((one) => one.scrollIntoView({ block: 'center' }))
  for (const mode of /^(1-settings|3-new-session|4-tasks-dialog)/.test(name) ? ['light', 'dark'] : ['light']) {
    await page.evaluate(paint, mode)
    await page.screenshot({ animations: 'disabled', path: `${SHOTS}/${name}-${test.info().project.name}${mode === 'dark' ? '-dark' : ''}.png` })
  }
}

// The page starts dark.
const paint = (mode: string) => {
  document.documentElement.classList.remove('light', 'dark')
  document.documentElement.classList.add(mode)
}

const fits = async (page: Page) => expect(await page.evaluate(() => Math.max(...[document.documentElement, document.querySelector('#main-content')].map((el) => (el ? el.scrollWidth - el.clientWidth : 0)))), 'sideways scroll').toBeLessThanOrEqual(0)

/** What a finger has to hit. */
async function isTappable(target: Locator, what: string) {
  const box = (await target.boundingBox())!
  expect.soft(Math.min(box.width, box.height), `${what} is ${Math.round(box.width)}x${Math.round(box.height)}`).toBeGreaterThanOrEqual(44)
}

const main = (page: Page) => page.locator('#main-content')

/** The list of a folder's field: under it, and on a phone the whole screen. */
async function openList(page: Page, field: Locator, isMobile: boolean) {
  await field.click()
  const list = (isMobile ? page.getByRole('dialog', { name: 'Folders' }) : page).getByRole('listbox', { name: 'Known places' })
  await expect(list).toHaveAttribute('aria-busy', 'false')
  return list
}

const option = (list: Locator, folder: string) => list.locator(`[role="option"][title="${folder}"]`)
const offered = (list: Locator) => list.locator('[role="option"][title]').evaluateAll((all) => all.map((one) => one.getAttribute('title')!).sort())

/** Starts a shell session there through the daemon. */
async function started(cwd: string, label: string) {
  const { session } = await daemonApi().post<{ session: { id: string; tmux_session: string } }>('/sessions', { agent: 'shell', cwd, label })
  await expect.poll(() => hasTmux(session.tmux_session)).toBe(true)
  return session
}

/** The session whose page is open, and the folder that it runs in. */
async function opened(page: Page) {
  await expect(page).toHaveURL(/\/sessions\/[^/]+$/)
  const id = new URL(page.url()).pathname.split('/').pop()!
  const answer = await daemonApi().get<{ tmux_session?: string; session?: { tmux_session: string } }>(`/sessions/${id}`)
  const name = answer.session?.tmux_session ?? answer.tmux_session!
  await expect.poll(() => hasTmux(name)).toBe(true)
  return { id, name, cwd: () => tmux('display-message', '-p', '-t', `=${name}:`, '#{pane_current_path}').trim() }
}

/** Chooses the project whose sessions the list shows, in the sidebar or the phone's drawer. */
async function filtered(page: Page, isMobile: boolean, choice: RegExp) {
  await page.goto(`${loadState().baseURL}/`)
  await expect(page.getByRole('heading', { level: 1, name: 'Overview' })).toBeAttached()
  if (isMobile) await page.locator('header').getByRole('button', { name: 'Sessions', exact: true }).click()
  const panel = isMobile ? page.getByRole('dialog', { name: 'Sessions' }) : page.getByRole('complementary', { name: 'Sidebar' })
  await panel.getByRole('button', { name: /^Filter: / }).click()
  await page.getByRole('menuitemradio', { name: choice }).click()
  await expect(page.getByRole('menu')).toHaveCount(0)
  return panel.getByRole('navigation', { name: 'Sessions' })
}

/** From a ticket, its session starts in a folder of the project: in the sibling, and there again the next time. */
async function startsFromTicket(page: Page, isMobile: boolean, { at }: World, board: string, key: string, folders: string[], name: string) {
  const address = `${loadState().baseURL}/tasks?project=shop&board=${board}`
  const button = () => page.locator(`[data-ticket="${key}"]`).getByRole('button', { name: 'Chat' })
  await page.goto(address)
  await button().click()
  const dialog = page.getByRole('dialog', { name: new RegExp(`^Chat: ${key}`) })
  const folder = dialog.getByLabel('Folder', { exact: true })
  await expect(folder).toHaveValue(at.shop)
  const list = await openList(page, folder, isMobile)
  await expect.poll(() => offered(list)).toEqual([...folders].sort())
  await shot(page, `4-${name}-dialog-list`)
  await option(list, at.api).click()
  await expect(folder).toHaveValue(at.api)
  await expect(dialog).toContainText('Project: shop')
  await shot(page, `4-${name}-dialog`)
  await fits(page)
  await dialog.getByRole('button', { name: 'Launch' }).click()
  const session = await opened(page)
  expect(session.cwd()).toBe(at.api)

  await page.goto(`${address}&ticket=${key}`)
  const ticket = page.getByRole('region', { name: `Ticket ${key}` })
  const sessions = ticket.getByRole('region', { name: 'Sessions' })
  await expect(sessions.getByRole('link', { name: new RegExp(`${key} Chat`) })).toBeVisible()
  await shot(page, `5-${name}-ticket`, sessions)
  await fits(page)

  await page.goto(address)
  await button().click()
  await expect(folder).toHaveValue(at.api)
  await dialog.getByRole('button', { name: 'Cancel' }).click()
  return session
}

/** A daemon of its own has its own login, and a picture of a phone is of a tall one. */
function apart() {
  test.use({ storageState: { cookies: [], origins: [] } })
  test.beforeEach(async ({ page, isMobile }) => {
    if (!SHOTS) return
    // As after "Not now" on the offer to install, which would cover a part of each picture.
    await page.addInitScript(() => localStorage.setItem('sessionbay-install-nudge-dismissed', '1'))
    if (isMobile) await page.setViewportSize({ width: 390, height: 844 })
  })
}

test.describe.serial('several folders, with a fake Jira', () => {
  apart()

  let w: World
  let dir: string
  let shared: string | undefined
  let fake: cp.ChildProcessWithoutNullStreams | undefined

  test.beforeAll(async () => {
    test.setTimeout(180_000)
    shared = process.env[STATE_ENV]
    dir = fs.mkdtempSync('/tmp/sessionbay-folders-')
    const program = path.join(dir, 'fakejira')
    cp.execFileSync('go', ['build', '-p', '2', '-o', program, './web/e2e/fakejira'], { cwd: REPO, stdio: 'inherit' })
    const cert = path.join(dir, 'cert.pem')
    fake = cp.spawn(program, ['-cert', cert])
    fake.stderr.resume()
    const line = await new Promise<string>((done, fail) => {
      fake!.once('exit', (code) => fail(new Error(`fakejira ended: ${code}`)))
      readline.createInterface({ input: fake!.stdout }).once('line', done)
    })
    const jira = JSON.parse(line) as { site: string; control: string; email: string; token: string }
    const token = path.join(dir, 'token')
    fs.writeFileSync(token, jira.token, { mode: 0o600 })
    const ticket = (key: string, title: string) => ({ key, title, type: 'Task', status: 'To Do', category: 'new' })
    const answer = await fetch(`${jira.control}/tickets`, { method: 'POST', body: JSON.stringify({ tickets: [ticket('AB-3', 'Retry failed payment webhooks'), ticket('AB-5', 'Round invoice totals to cents')] }) })
    expect(answer.ok).toBe(true)
    w = await world(() => [
      `  shop: { folder: ~/code/shop, tasks: { mode: jira, site: "${jira.site}", email: ${jira.email}, token: { file: ${JSON.stringify(token)} }, boards: [AB], write: true } }`,
      '  website: { folder: ~/code/website }',
    ], { SSL_CERT_FILE: cert })
  })

  test.afterAll(async () => {
    try {
      await w?.stop()
    } finally {
      // It ends when its input does.
      fake?.stdin.end()
      process.env[STATE_ENV] = shared
      fs.rmSync(dir, { recursive: true, force: true })
    }
  })

  test.beforeEach(({ context }) => context.addCookies(w.run.cookies))

  const file = () => fs.readFileSync(w.run.state.env.SESSIONBAY_CONFIG, 'utf8')
  const written = () => /shop:[\s\S]*?(?=\n {2}website:)/.exec(file())![0]

  /** Saves, and plays the service that restarts the daemon. */
  async function applied(page: Page) {
    await page.getByRole('button', { name: 'Save and apply' }).click()
    await restartAsked(page, w.run.state.root)
    await stopDaemon(w.run.state)
    await expect(page.locator('[data-restarting]')).toBeVisible()
    await startDaemon(w.run.state, new URL(w.run.state.apiURL).host)
    await expect(page.getByText('The new settings are in force', { exact: true })).toBeVisible({ timeout: 20_000 })
  }

  async function projectSettings(page: Page) {
    await page.goto(`${w.run.state.baseURL}/settings/projects`)
    await expect(page.getByRole('heading', { level: 2, name: 'Projects' })).toBeVisible()
    const card = page.getByRole('button', { name: /^shop/ })
    await card.click()
    return { card, more: page.locator('[data-field="projects.shop.folders"]') }
  }

  test('adds folders in the Settings, by completion and by Browse, and removes one', async ({ page, isMobile }) => {
    test.setTimeout(120_000)
    const { card, more } = await projectSettings(page)
    const add = more.getByRole('button', { name: 'Add a folder' })
    const row = (n: number) => more.getByRole('combobox', { name: `Folder ${n} of shop` })

    await add.click()
    await expect(row(2)).toBeFocused()
    if (isMobile) {
      await row(2).click()
      const sheet = page.getByRole('dialog', { name: 'Folders' })
      await sheet.getByLabel('Search folders').fill('~/code/ap')
      await sheet.getByRole('option', { name: /^api/ }).click()
      await expect(sheet).toBeHidden()
    } else {
      await row(2).fill('~/code/ap')
      await expect(page.getByRole('option', { name: /^api/ })).toBeVisible()
      await row(2).press('Tab')
      await row(2).press('Escape')
    }
    // Below home with ~. The slash that completion leaves stays in the field, and is not written.
    await expect(row(2)).toHaveValue(/^~\/code\/api\/?$/)

    await add.click()
    if (isMobile) {
      // A phone's row has no button of its own: browsing is in the list that a tap opens.
      await expect(more.getByRole('button', { name: 'Browse' })).toHaveCount(0)
      await row(3).click()
      await page.getByRole('dialog', { name: 'Folders' }).getByRole('option', { name: 'Browse folders…' }).click()
    } else await more.getByRole('button', { name: 'Browse' }).last().click()
    const picker = page.getByRole('dialog', { name: 'Choose a folder' })
    await picker.getByRole('group', { name: 'Places' }).getByRole('button', { name: 'Home' }).click()
    await picker.getByRole('button', { name: 'code', exact: true }).click()
    await picker.getByRole('button', { name: 'billing' }).click()
    await expect(picker.getByRole('navigation', { name: 'Path' })).toContainText('billing')
    await picker.getByRole('button', { name: 'Use this folder' }).click()
    await expect(row(3)).toHaveValue('~/code/billing')

    // One that is there already is said at its row, and removed again.
    await add.click()
    await row(4).fill('~/code/shop')
    if (isMobile) await expect(more).toContainText('This is in the list already.')
    else {
      await row(4).press('Escape')
      await expect(more).toContainText('This is in the list already.')
    }
    const remove = more.getByRole('button', { name: 'Remove ~/code/shop' })
    if (isMobile) {
      await isTappable(remove, 'the button that removes a folder')
      await isTappable(add, '"Add a folder"')
    }
    await remove.click()
    await expect(more.getByRole('combobox')).toHaveCount(2)
    await fits(page)
    await shot(page, '1-settings', more)
    await applied(page)
    expect(written()).toMatch(/folders:[\s\S]*code\/api\b[\s\S]*code\/billing/)
    expect(written()).not.toContain('code/api/')
    await page.reload()
    await expect(page.getByRole('button', { name: /^shop/ })).toContainText('~/code/shop and 2 more')
    await shot(page, '1-settings-card')

    await card.click()
    await expect(row(2)).toHaveValue('~/code/api')
    // Saved, each folder is among those that a row's list offers.
    const list = await openList(page, row(3), isMobile)
    await expect(option(list, w.at.billing)).toBeVisible()
    await shot(page, '1-settings-list', more)
    await page.keyboard.press('Escape')
    await more.getByRole('button', { name: 'Remove ~/code/billing' }).click()
    await applied(page)
    expect(written()).toMatch(/code\/api/)
    expect(written()).not.toContain('billing')
    await card.click()
    await expect(card).toContainText('~/code/shop and 1 more')

    // Back, for what follows.
    await card.click()
    await add.click()
    await row(3).fill('~/code/billing')
    if (!isMobile) await row(3).press('Escape')
    await applied(page)
    expect(written()).toMatch(/code\/billing/)
  })

  test('groups the sessions of every folder and worktree under the project', async ({ page, isMobile }) => {
    const ids = async (entries: [string, string][]) => {
      const made = []
      for (const [cwd, label] of entries) made.push((await started(cwd, label)).id)
      return made
    }
    const own = await ids([[w.at.shop, 'Checkout page'], [w.at.api, 'Rate limits'], [w.at.billing, 'Invoice rounding'], [w.at.worktree, 'Webhook retries']])
    const [other] = await ids([[w.at.notes, 'Release notes']])

    let list = await filtered(page, isMobile, /^shop/)
    for (const id of own) await expect(list.locator(`[data-item="${id}"]`)).toBeVisible()
    await expect(list.locator(`[data-item="${other}"]`)).toHaveCount(0)
    await fits(page)
    await shot(page, '2-sidebar')

    list = await filtered(page, isMobile, /^No project/)
    await expect(list.locator(`[data-item="${other}"]`)).toBeVisible()
    for (const id of own) await expect(list.locator(`[data-item="${id}"]`)).toHaveCount(0)
  })

  test('lists all folders of the project in New session, and starts in the second', async ({ page, isMobile }) => {
    await filtered(page, isMobile, /^shop/)
    if (isMobile) {
      // Closing the drawer goes back in the history, which has to be done before the next address.
      await page.keyboard.press('Escape')
      await expect(page.getByRole('dialog', { name: 'Sessions' })).toHaveCount(0)
    }
    await page.goto(`${w.run.state.baseURL}/`)
    await page.getByRole('button', { name: 'New session' }).filter({ visible: true }).first().click()
    const dialog = page.getByRole('dialog', { name: 'New session' })
    const folder = dialog.getByLabel('Folder', { exact: true })
    await expect(folder).toHaveValue(w.at.shop)
    const list = await openList(page, folder, isMobile)
    const group = list.getByRole('group', { name: 'shop' })
    for (const one of [w.at.shop, w.at.api, w.at.billing, w.at.worktree]) await expect(option(group, one)).toBeVisible()
    await expect(option(group, w.at.notes)).toHaveCount(0)
    await shot(page, '3-new-session')
    await option(list, w.at.api).click()
    await dialog.getByLabel('Name').fill('API pagination')
    await dialog.getByRole('button', { name: 'Launch' }).click()
    expect((await opened(page)).cwd()).toBe(w.at.api)
  })

  test("starts a ticket's session in a sibling repository, and there again", async ({ page, isMobile }) => {
    // The list shows another project meanwhile: the dialog goes by the ticket's.
    await filtered(page, isMobile, /^No project/)
    if (isMobile) {
      await page.keyboard.press('Escape')
      await expect(page.getByRole('dialog', { name: 'Sessions' })).toHaveCount(0)
    }
    await startsFromTicket(page, isMobile, w, 'AB', 'AB-3', [w.at.shop, w.at.api, w.at.billing, w.at.worktree], 'jira')
  })

  test('does not offer a folder that is deleted, keeps it in the file and warns', async ({ page, isMobile }) => {
    fs.rmSync(w.at.billing, { recursive: true, force: true })
    await page.goto(`${w.run.state.baseURL}/`)
    await page.getByRole('button', { name: 'New session' }).filter({ visible: true }).first().click()
    const dialog = page.getByRole('dialog', { name: 'New session' })
    const list = await openList(page, dialog.getByLabel('Folder', { exact: true }), isMobile)
    await expect(option(list, w.at.api)).toBeVisible()
    await expect(option(list, w.at.billing)).toHaveCount(0)
    await page.goto(`${w.run.state.baseURL}/settings/projects`)
    await expect(main(page).getByText(/Note: .*projects\.shop\.folders: there is no folder .*billing/)).toBeVisible()
    await page.getByRole('button', { name: /^shop/ }).click()
    await expect(page.getByRole('combobox', { name: 'Folder 3 of shop' })).toHaveValue('~/code/billing')
    await shot(page, '6-settings-deleted')
    await fits(page)
    expect(written()).toMatch(/code\/billing/)
    // Back, for the pictures of the setup.
    fs.mkdirSync(w.at.billing)
  })

  test('shows the extra folders in the setup', async ({ page }) => {
    await page.goto(`${w.run.state.baseURL}/setup`)
    const projects = page.getByRole('region', { name: 'Projects', exact: true })
    await expect(async () => {
      if (!(await projects.isVisible())) await page.getByRole('button', { name: 'Next' }).click({ timeout: 2000 })
      await expect(projects).toBeVisible({ timeout: 2000 })
    }).toPass({ timeout: 20_000 })
    const shop = projects.getByRole('group', { name: 'Project 1' })
    await expect(shop.getByRole('combobox', { name: 'Folder 2 of shop' })).toHaveValue(/code\/api$/)
    await expect(shop.getByRole('combobox', { name: 'Folder 3 of shop' })).toHaveValue(/code\/billing$/)
    await expect(shop.getByRole('button', { name: 'Add another folder' })).toBeVisible()
    await fits(page)
    await shot(page, '7-setup', shop)
  })

  // Last, so that nothing of the flow above depends on it.
  test("writes folders below home with ~ in a ticket's list, as New session does", async ({ page, isMobile }) => {
    await page.goto(`${w.run.state.baseURL}/tasks?project=shop&board=AB`)
    await page.locator('[data-ticket="AB-5"]').getByRole('button', { name: 'Chat' }).click()
    const list = await openList(page, page.getByRole('dialog', { name: /^Chat: AB-5/ }).getByLabel('Folder', { exact: true }), isMobile)
    await expect(option(list, w.at.api)).toContainText('~/code')
  })
})

test.describe.serial('several folders, with SessionBay Tasks', () => {
  apart()

  let w: World
  let shared: string | undefined

  test.beforeAll(async () => {
    test.setTimeout(180_000)
    shared = process.env[STATE_ENV]
    w = await world(() => [
      '  shop: { folder: ~/code/shop, folders: [~/code/api, ~/code/billing], tasks: { mode: builtin } }',
      '  website: { folder: ~/code/website }',
    ])
    const { state } = w.run
    const sessionbay = (...args: string[]) => cp.execFileSync(state.bin, args, { env: state.env, cwd: w.at.shop, stdio: ['ignore', 'pipe', 'pipe'] })
    sessionbay('tasks', 'install')
    sessionbay('taskctl', 'project', 'add', 'shop', '--root', w.at.shop, '--prefix', 'SHOP', '--database')
    for (const title of ['Retry failed payment webhooks', 'Round invoice totals to cents']) {
      sessionbay('taskctl', '--project', 'shop', 'create', '--title', title, '--type', 'Task', '--priority', 'P1', '--component', 'web', '--effort', 'S')
    }
  })

  test.afterAll(async () => {
    try {
      await w?.stop()
    } finally {
      process.env[STATE_ENV] = shared
    }
  })

  test.beforeEach(({ context }) => context.addCookies(w.run.cookies))

  test("starts a ticket's session in a sibling repository, whose taskctl finds the ticket", async ({ page, isMobile }) => {
    const session = await startsFromTicket(page, isMobile, w, 'shop', 'SHOP-001', [w.at.shop, w.at.api, w.at.billing], 'tasks')

    const out = path.join(w.run.state.root, 'taskctl.out')
    tmux('send-keys', '-t', `=${session.name}:`, 'C-u')
    tmux('send-keys', '-t', `=${session.name}:`, '-l', `{ "$SESSIONBAY_BIN" taskctl read SHOP-001; echo "exit=$?"; } > ${out} 2>&1`)
    tmux('send-keys', '-t', `=${session.name}:`, 'Enter')
    await expect.poll(() => (fs.existsSync(out) ? fs.readFileSync(out, 'utf8') : ''), { timeout: 20_000 }).toMatch(/exit=\d/)
    const said = fs.readFileSync(out, 'utf8')
    expect(said).toContain('Retry failed payment webhooks')
    expect(said).toContain('exit=0')
  })
})
