import { test, expect, type Page } from '@playwright/test'
import * as cp from 'node:child_process'
import * as fs from 'node:fs'
import * as path from 'node:path'
import * as readline from 'node:readline'
import { fileURLToPath } from 'node:url'
import { startDaemon, stopDaemon } from './daemon'
import { makeRun } from './setup'
import { STATE_ENV } from './state'

// The setup's question about tasks. Each answer is given on a new install of its own, whose systemctl only
// notes the wish for a restart. Nothing is downloaded: pip is told that there is no index.

const REPO = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '../..')
const FAKE_SYSTEMCTL = `#!/usr/bin/python3
import json, os, sys
root = os.path.dirname(os.path.dirname(os.path.realpath(__file__)))
if "show" in sys.argv:
    print(json.load(open(os.path.join(root, "data", "daemon.json")))["pid"])
elif "restart" in sys.argv:
    open(os.path.join(root, "restart-wanted"), "w").close()
`
const PYTHONS = ['python3', ...Array.from({ length: 10 }, (_, i) => `python3.${i + 11}`)]

test.use({ storageState: { cookies: [], origins: [] } })

let run: Awaited<ReturnType<typeof makeRun>> | undefined
let shared: string | undefined
let bin: string
let asked: string[]

async function newInstall(page: Page, { env = {}, oldPython = false, config }: { env?: Record<string, string>; oldPython?: boolean; config?: (work: string) => string } = {}) {
  const PATH = `${path.join(bin, 'now')}:/usr/local/bin:/usr/bin:/bin`
  run = await makeRun((root) => {
    const own = path.join(root, 'bin')
    fs.mkdirSync(own)
    const program = (name: string, text: string) => fs.writeFileSync(path.join(own, name), text, { mode: 0o755 })
    program('systemctl', FAKE_SYSTEMCTL)
    program('claude', '#!/bin/sh\nexit 1\n')
    if (oldPython) PYTHONS.forEach((name) => program(name, '#!/bin/sh\necho 3 9 /usr/bin/python3\n'))
    fs.symlinkSync(own, path.join(bin, 'now'))
    return config?.(path.join(root, 'work')) ?? ''
  }, { PATH, SESSIONBAY_SESSION_PATH: PATH, ...(config ? {} : { SESSIONBAY_CONFIG: '' }), PIP_NO_INDEX: '1', GIT_CONFIG_GLOBAL: '/dev/null', ...env })
  await page.context().addCookies(run.cookies)
  return run.state
}

test.beforeEach(({ page }) => {
  shared = process.env[STATE_ENV]
  bin = fs.mkdtempSync('/tmp/sessionbay-bin-')
  asked = []
  page.on('request', (request) => asked.push(new URL(request.url()).pathname))
})

test.afterEach(async () => {
  try {
    await run?.teardown()
  } finally {
    run = undefined
    process.env[STATE_ENV] = shared
    fs.rmSync(bin, { recursive: true, force: true })
  }
})

const inRoot = (...parts: string[]) => path.join(run!.state.root, ...parts)
const choice = (page: Page) => page.getByLabel('Tasks of SHOP')
const builtin = (page: Page) => choice(page).getByRole('option', { name: 'SessionBay Tasks' })
const next = (page: Page) => page.getByRole('button', { name: 'Next' })
/** Pictures by day and by night, for a look at the design. */
async function shot(page: Page, name: string) {
  if (!process.env.SESSIONBAY_SHOTS) return
  for (const mode of ['light', 'dark']) {
    await page.evaluate((to) => (document.documentElement.className = to), mode)
    await page.screenshot({ animations: 'disabled', path: `${process.env.SESSIONBAY_SHOTS}/setup-tasks-${name}-${test.info().project.name}-${mode}.png`, fullPage: true })
  }
}

/** A new install opens the setup by itself. Later the Settings lead there. */
async function openTasks(page: Page, isNew = true) {
  await page.goto(run!.state.baseURL + (isNew ? '/' : '/setup'))
  await expect(page.getByRole('region', { name: 'Agents' })).toContainText('Claude Code')
  for (const name of ['Permissions', 'Projects', 'Tasks']) {
    await next(page).click()
    await expect(page.getByRole('region', { name, exact: true })).toBeVisible()
    if (name !== 'Projects' || !isNew) continue
    await page.getByRole('button', { name: 'Add a project' }).click()
    await page.getByLabel('Key', { exact: true }).fill('SHOP')
    await page.getByLabel('Folder', { exact: true }).fill(run!.state.work)
  }
}

/** Restarts as the service would, once the daemon wants it. */
async function restartWanted() {
  const wanted = inRoot('restart-wanted')
  await expect.poll(() => fs.existsSync(wanted), { message: 'no restart was asked for' }).toBe(true)
  fs.rmSync(wanted)
  await stopDaemon(run!.state)
  await startDaemon(run!.state, new URL(run!.state.apiURL).host)
}

/** Goes to the last step, finishes, and restarts as the service would. */
async function finish(page: Page) {
  for (const name of ['Alerts', 'After a reboot', 'Hooks', 'This machine', 'Other devices', 'Finish']) {
    await next(page).click()
    await expect(page.getByRole('region', { name })).toBeVisible()
  }
  await page.getByRole('button', { name: 'Finish' }).click()
  await restartWanted()
  await expect(page.getByRole('heading', { level: 1, name: 'Overview' })).toBeAttached({ timeout: 20_000 })
}

/** The Tasks page shows the ticket in the project's only board. */
async function shows(page: Page, title: string) {
  await page.goto(`${run!.state.baseURL}/tasks?project=SHOP`)
  await expect(page.getByRole('heading', { level: 1, name: 'Tasks' })).toBeVisible()
  await expect(page.getByRole('link', { name: title })).toBeVisible({ timeout: 20_000 })
}

const fits = (page: Page) => expect.poll(() => page.locator('main').evaluate((el) => el.scrollWidth - el.clientWidth)).toBeLessThanOrEqual(0)
const engineFolder = () => inRoot('data', 'tasks')

/** Nothing was asked about tasks since asked began. */
async function hasNoTasks(page: Page) {
  await page.goto(run!.state.baseURL + '/')
  await expect(page.getByRole('heading', { level: 1, name: 'Overview' })).toBeAttached()
  await expect(page.getByRole('link', { name: 'Tasks' })).toHaveCount(0)
  await page.goto(run!.state.baseURL + '/tasks')
  await expect(page.getByRole('heading', { name: 'Page not found' })).toBeVisible()
  expect(asked.filter((one) => /^\/api\/(tasks|actions|setup\/tasks)/.test(one))).toEqual([])
  expect((await page.request.get(run!.state.baseURL + '/api/tasks')).status()).toBe(404)
}

test('without tasks nothing is installed, shown or asked', async ({ page }) => {
  await newInstall(page)
  await openTasks(page)
  await expect(choice(page)).toHaveValue('off')
  await fits(page)
  await shot(page, 'none')
  await finish(page)
  expect(asked.filter((one) => one.startsWith('/api/setup/tasks/'))).toEqual([])
  asked = []
  await hasNoTasks(page)
  expect(fs.existsSync(engineFolder())).toBe(false)
})

test('SessionBay Tasks is installed, and its tickets outlive another choice', async ({ page }) => {
  test.setTimeout(150_000)
  const state = await newInstall(page)
  await openTasks(page)
  const install = page.getByRole('button', { name: 'Install SessionBay Tasks' })
  await expect(install).toBeEnabled()
  await expect(builtin(page)).toHaveAttribute('disabled', '')
  expect(fs.existsSync(engineFolder()), 'the engine is there before it was installed').toBe(false)
  await shot(page, 'install')
  await install.click()
  // Without a network the boards work, and the page says what does not.
  await expect(page.getByRole('region', { name: 'SessionBay Tasks' }).getByRole('status')).toContainText('SessionBay Tasks is installed', { timeout: 60_000 })
  await expect(page.getByRole('alert')).toContainText('agents cannot use them yet')
  await choice(page).selectOption('builtin')
  await fits(page)
  await shot(page, 'installed')
  const command = (await page.locator('code', { hasText: 'taskctl project add' }).innerText()).split(' ')
  await finish(page)

  const sessionbay = (...args: string[]) => cp.execFileSync(state.bin, args, { env: state.env, cwd: state.work, stdio: ['ignore', 'pipe', 'pipe'] })
  // The command as the page shows it, in a folder that is no repository.
  expect(fs.existsSync(path.join(state.work, '.git')), 'the folder is a repository').toBe(false)
  sessionbay(...command.slice(1))
  sessionbay('taskctl', '--project', 'shop', 'create', '--title', 'Round the sum', '--type', 'Task', '--priority', 'P1', '--component', 'web', '--effort', 'S')
  await shows(page, 'Round the sum')

  await openTasks(page, false)
  await choice(page).selectOption('off')
  await expect(page.getByText(/Boards and tickets stay/)).toBeVisible()
  await finish(page)
  asked = []
  await hasNoTasks(page)

  await openTasks(page, false)
  await choice(page).selectOption('builtin')
  await expect(next(page)).toBeEnabled()
  await finish(page)
  await shows(page, 'Round the sum')
})

test('a missing Python is said plainly', async ({ page }) => {
  await newInstall(page, { oldPython: true })
  await openTasks(page)
  await expect(page.getByRole('alert')).toContainText('Python 3.11 or later is needed')
  await expect(page.getByRole('alert')).toContainText('is Python 3.9')
  await expect(builtin(page)).toHaveAttribute('disabled', '')
  await fits(page)
  await shot(page, 'python')
  await expect(next(page)).toBeEnabled()
  expect(fs.existsSync(engineFolder())).toBe(false)
})

test('Jira shows its tickets, and nothing of SessionBay Tasks is installed', async ({ page }) => {
  test.setTimeout(150_000)
  const dir = fs.mkdtempSync('/tmp/sessionbay-jira-')
  const cert = path.join(dir, 'cert.pem')
  const program = path.join(dir, 'fakejira')
  cp.execFileSync('go', ['build', '-p', '2', '-o', program, './web/e2e/fakejira'], { cwd: REPO, stdio: 'inherit' })
  const fake = cp.spawn(program, ['-cert', cert])
  try {
    fake.stderr.resume()
    const line = await new Promise<string>((done, fail) => {
      fake.once('exit', (code) => fail(new Error(`fakejira ended: ${code}`)))
      readline.createInterface({ input: fake.stdout }).once('line', done)
    })
    const at = JSON.parse(line) as { site: string; control: string; email: string; token: string }
    const ticket = { key: 'AB-3', title: 'The total is wrong', type: 'Bug', status: 'To Do', category: 'new', mine: true }
    expect((await fetch(`${at.control}/tickets`, { method: 'POST', body: JSON.stringify({ tickets: [ticket] }) })).ok).toBe(true)
    const token = path.join(dir, 'token')
    fs.writeFileSync(token, at.token, { mode: 0o600 })

    await newInstall(page, { env: { SSL_CERT_FILE: cert } })
    await openTasks(page)
    await choice(page).selectOption('jira')
    await expect(next(page)).toBeDisabled()
    await page.getByLabel('Jira email').fill(at.email)
    await page.getByLabel('Jira token').selectOption('file')
    await page.getByLabel('The path of the file').fill(token)
    await page.getByLabel('Jira site').fill('http://tracker.example')
    await next(page).click()
    await expect(page.getByRole('alert')).toContainText('needs an https URL')
    await page.getByLabel('Jira site').fill(at.site)
    await fits(page)
    await shot(page, 'jira')
    await finish(page)
    await shows(page, ticket.title)
    expect(fs.existsSync(engineFolder())).toBe(false)
    expect(asked.filter((one) => one.startsWith('/api/setup/tasks/'))).toEqual([])
  } finally {
    fake.stdin.end()
    fs.rmSync(dir, { recursive: true, force: true })
  }
})

test('the Settings install it, offer it only then, and remove it again', async ({ page }) => {
  test.setTimeout(150_000)
  await newInstall(page, { config: (work) => `projects:\n  SHOP:\n    folder: ${work}\n` })
  const card = page.getByRole('region', { name: 'SessionBay Tasks' })
  const choose = (mode: string) => page.getByRole('combobox', { name: 'Tickets from' }).selectOption({ label: mode })
  const source = page.getByRole('option', { name: 'SessionBay Tasks' })
  const open = async () => {
    await page.goto(run!.state.baseURL + '/settings/projects')
    await page.getByRole('button', { name: /^SHOP/ }).click()
  }
  const apply = async () => {
    await page.getByRole('button', { name: 'Save and apply' }).click()
    await restartWanted()
  }
  await open()
  await expect(source).toBeDisabled()
  await expect(page.getByText(/cannot be chosen yet: it is not installed/)).toBeVisible()
  await page.getByRole('button', { name: 'Go to the install of SessionBay Tasks' }).click()
  await expect(card).toBeInViewport()
  await fits(page)
  await shot(page, 'settings')
  // The daemon refuses it too.
  const text = `projects: { SHOP: { folder: ${run!.state.work}, tasks: { mode: builtin } } }\n`
  const check = await page.request.post(run!.state.baseURL + '/api/config/validate', { data: { text }, headers: { Origin: run!.state.baseURL } })
  expect(await check.json()).toMatchObject({ valid: false, problems: [{ path: 'projects.SHOP.tasks.mode' }] })

  await card.getByRole('button', { name: 'Install SessionBay Tasks' }).click()
  await expect(source).toBeEnabled({ timeout: 60_000 })
  await choose('SessionBay Tasks')
  await apply()
  await open()
  await expect(card).toContainText('Used by SHOP')
  await expect(card.getByRole('button', { name: /^Remove/ })).toHaveCount(0)
  await shot(page, 'settings-used')
  await choose('Off (default)')
  await apply()
  await open()
  await card.getByRole('button', { name: 'Remove SessionBay Tasks…' }).click()
  await card.getByRole('button', { name: 'Remove', exact: true }).click()
  await expect(card.getByRole('button', { name: 'Install SessionBay Tasks' })).toBeVisible()
  await expect(source).toBeDisabled()
})
