import { test, expect, type Page } from '@playwright/test'
import * as fs from 'node:fs'
import * as path from 'node:path'
import { startDaemon, stopDaemon } from './daemon'
import { daemonApi, launch, loadState } from './helpers'
import { config, makeRun } from './setup'
import { STATE_ENV } from './state'

// The Settings page against a daemon of its own. That one takes itself for the service: its
// systemctl is the script below, which only notes the wish for a restart. Nothing here reaches the
// systemd of the user.

const FAKE_SYSTEMCTL = `#!/usr/bin/python3
import json, os, sys
root = os.path.dirname(os.path.dirname(os.path.realpath(__file__)))
if "show" in sys.argv:
    print(json.load(open(os.path.join(root, "data", "daemon.json")))["pid"])
elif "restart" in sys.argv:
    open(os.path.join(root, "restart-wanted"), "w").close()
`

test.use({ storageState: { cookies: [], origins: [] } })

let run: Awaited<ReturnType<typeof makeRun>>
let shared: string | undefined
let bin: string
const first = () => `# My own words\n${config()}experimental: { jira: true }\npermissions: ask   # careful\n`
const file = () => path.join(run.state.root, 'config.yaml')

test.beforeAll(async () => {
  shared = process.env[STATE_ENV]
  bin = fs.mkdtempSync('/tmp/sessionbay-bin-')
  run = await makeRun((root) => {
    const own = path.join(root, 'bin')
    fs.mkdirSync(own)
    fs.writeFileSync(path.join(own, 'systemctl'), FAKE_SYSTEMCTL, { mode: 0o755 })
    fs.symlinkSync(own, path.join(bin, 'now'))
    return first()
  }, { PATH: `${path.join(bin, 'now')}:/usr/local/bin:/usr/bin:/bin` })
})

test.afterAll(async () => {
  try {
    await run?.teardown()
  } finally {
    process.env[STATE_ENV] = shared
    fs.rmSync(bin, { recursive: true, force: true })
  }
})

test.beforeEach(async ({ context }) => {
  await context.addCookies(run.cookies)
})

async function open(page: Page, isMobile: boolean) {
  await page.goto(loadState().baseURL + '/')
  const controls = isMobile ? page.getByRole('navigation', { name: 'Mobile primary' }) : page.getByRole('complementary', { name: 'Sidebar' })
  await controls.getByRole('link', { name: 'Settings', exact: true }).click()
  await expect(page.getByRole('heading', { level: 1, name: 'Settings' })).toBeVisible()
}
/** Goes to a section: from the panel at the left, on a phone through the list of them. */
async function go(page: Page, name: string) {
  const back = page.getByRole('link', { name: 'All settings' })
  if (await back.isVisible()) await back.click()
  await page.getByRole('navigation', { name: 'Settings', exact: true }).getByRole('link', { name: new RegExp(`^${name}(,|$)`) }).click()
  await expect(page.getByRole('heading', { level: 2, name })).toBeVisible()
}
const shot = (page: Page, name: string) => (process.env.SESSIONBAY_SHOTS ? page.screenshot({ path: `${process.env.SESSIONBAY_SHOTS}/${name}-${test.info().project.name}.png` }) : undefined)
const text = (page: Page) => page.getByLabel('Text of the configuration file')
const saveButton = (page: Page) => page.getByRole('button', { name: 'Save only', exact: true })

/** Plays the service: what `ask` wishes for is done, the daemon stops and starts again. */
async function restarted(page: Page, ask: () => Promise<void>) {
  const wanted = path.join(run.state.root, 'restart-wanted')
  fs.rmSync(wanted, { force: true })
  await ask()
  await expect.poll(() => fs.existsSync(wanted)).toBe(true)
  await stopDaemon(run.state)
  await expect(page.locator('[data-restarting]')).toBeVisible()
  await startDaemon(run.state, new URL(run.state.apiURL).host)
  await expect(page.getByText('The new settings are in force', { exact: true })).toBeVisible({ timeout: 20_000 })
}

test('shows the shared GPU setup command and replaces it when a reboot is needed', async ({ page, isMobile }) => {
  let graphicsSetup = 'driver_and_access'
  await page.route('**/api/browser/runtime', (route) => route.fulfill({
    json: { supported: true, installed: true, usable: true, version: '1.0', offered: '1.0', graphics: 'software', graphicsSetup },
  }))
  await open(page, isMobile)
  await go(page, 'General')
  const card = page.getByRole('region', { name: 'Chromium for Browser' })
  await expect(card.locator('code')).toHaveText('sessionbay browser setup')
  await expect(card.getByRole('button', { name: 'Copy the command' })).toBeVisible()
  expect(await card.evaluate((el) => el.scrollWidth <= el.clientWidth)).toBe(true)

  graphicsSetup = 'restart_required'
  await expect(card.getByText('GPU setup is complete')).toBeVisible()
  await expect(card.getByText(/Reboot the SessionBay host when convenient/)).toBeVisible()
  await expect(card.getByRole('button', { name: 'Copy the command' })).toHaveCount(0)
})

test('Save and apply changes the palette of the open page, without a reload', async ({ page, isMobile }) => {
  fs.writeFileSync(file(), first())
  // The daemon may still run with what the test before wrote.
  await stopDaemon(run.state)
  await startDaemon(run.state, new URL(run.state.apiURL).host)
  await open(page, isMobile)
  const colour = () => page.evaluate(() => getComputedStyle(document.body).backgroundColor + getComputedStyle(document.documentElement).getPropertyValue('--background'))
  await expect(page.locator('html')).toHaveAttribute('data-palette', 'bay')
  const before = await colour()
  await page.evaluate(() => Object.assign(window, { notReloaded: true }))
  await go(page, 'General')
  await page.getByLabel('Palette').selectOption('lagoon')
  await restarted(page, () => page.getByRole('button', { name: 'Save and apply' }).click())
  await expect(page.locator('html')).toHaveAttribute('data-palette', 'lagoon')
  expect(await colour()).not.toBe(before)
  expect(await page.evaluate(() => 'notReloaded' in window)).toBe(true)
  await expect(page.getByText(/not applied yet/)).toHaveCount(0)
})

test('a change that is only saved stays marked, also after a reload, until it is applied', async ({ page, isMobile }) => {
  fs.writeFileSync(file(), first())
  const session = await launch('shell', 'lives on')
  await open(page, isMobile)
  // Nothing is wider than the screen.
  expect(await page.locator('main').evaluate((el) => el.scrollWidth - el.clientWidth)).toBeLessThanOrEqual(0)
  await shot(page, 'index')
  await go(page, 'General')
  await page.getByLabel('Palette').selectOption('iris')
  await go(page, 'Agents')
  await expect(page.getByRole('note')).toContainText('which commands run on this machine')
  expect(await page.locator('main').evaluate((el) => el.scrollWidth - el.clientWidth)).toBeLessThanOrEqual(0)
  await page.getByLabel('Shell', { exact: true }).fill('bash --norc')
  await shot(page, 'agents')
  // What changed is marked, also in the list of a phone, and General still has its change.
  await go(page, 'General')
  await expect(page.getByLabel('Palette')).toHaveValue('iris')
  if (isMobile) await page.getByRole('link', { name: 'All settings' }).click()
  await expect(page.getByRole('link', { name: 'General, Edited' })).toBeVisible()
  await expect(page.getByRole('link', { name: 'Agents, Edited' })).toBeVisible()
  await shot(page, 'edited')
  await saveButton(page).click()
  const dialog = page.getByRole('dialog')
  await expect(dialog).toContainText('bash --norc')
  await dialog.getByRole('button', { name: 'Save' }).click()
  await expect(page.getByText(/not applied yet/)).toBeVisible()
  expect(fs.readFileSync(file(), 'utf8')).toBe(`${first()}theme:\n  palette: iris\nshell: [bash, --norc]\n`)

  await page.reload()
  await expect(page.getByText(/not applied yet/)).toBeVisible()
  await restarted(page, () => page.getByRole('button', { name: 'Apply', exact: true }).click())
  await expect(page.locator('html')).toHaveAttribute('data-palette', 'iris')
  await expect(page.getByText(/not applied yet/)).toHaveCount(0)
  expect((await daemonApi().get<{ session: { state: string } }>(`/sessions/${session.id}`)).session.state).toBe('running')
  await daemonApi().post(`/sessions/${session.id}/kill`)
})

test('a feature that is off shows none of its settings, and keeps what it had', async ({ page }) => {
  const own = first() + 'projects:\n  AB:\n    folder: ~/\n    tasks:\n      mode: jira # mine\n      site: https://a.example\n      email: me@a.example\n      token: { env: A_TOKEN }\n'
  fs.writeFileSync(file(), own)
  await page.goto(loadState().baseURL + '/settings/projects')
  await page.getByRole('button', { name: /^AB/ }).click()
  await expect(page.getByLabel('Jira site')).toHaveValue('https://a.example')
  await shot(page, 'jira-on')
  const from = page.getByRole('radiogroup', { name: 'Tickets from' })
  await from.getByRole('radio', { name: 'Off' }).check()
  await expect(page.getByLabel('Jira site')).toHaveCount(0)
  await expect(page.getByText(/kept in the config file: Jira site, Jira email, Jira token/)).toBeVisible()
  await shot(page, 'jira-off')

  await go(page, 'Notifications')
  await expect(page.getByLabel('Topic')).toHaveCount(0)
  await shot(page, 'ntfy-off')
  await page.getByRole('switch', { name: 'Alerts through ntfy' }).click()
  await expect(page.getByLabel('Topic')).toHaveValue(/^sessionbay-/)
  await shot(page, 'ntfy-on')
  await go(page, 'Network')
  await expect(page.getByLabel('Address to listen at')).toHaveCount(0)
  await shot(page, 'listen')
  await go(page, 'Config file')
  await expect(text(page)).toHaveValue(new RegExp('mode: off # mine\\n {6}site: https://a.example\\n'))
  await page.getByRole('button', { name: 'Discard' }).click()
  await expect(text(page)).toHaveValue(own)
})

test('an address leads to a section, a former one too, and a problem to its field', async ({ page }) => {
  fs.writeFileSync(file(), first())
  await page.goto(loadState().baseURL + '/settings#ticket-buttons')
  await expect(page).toHaveURL(/\/settings\/projects#actions$/)
  await expect(page.getByRole('region', { name: 'Projects' })).toBeInViewport()
  await page.goto(loadState().baseURL + '/settings/nothing')
  await expect(page).toHaveURL(/\/settings$/)
  await page.goto(loadState().baseURL + '/settings/network')
  await page.getByLabel('Other addresses').fill('nowhere')
  await go(page, 'Notifications')
  await shot(page, 'problem')
  await page.getByRole('alert').getByRole('link', { name: 'Go to Network' }).first().click()
  await expect(page).toHaveURL(/\/settings\/network#allowed_origins/)
  await expect(page.getByLabel('Other addresses')).toBeInViewport()
  await shot(page, 'network')
  await page.getByRole('button', { name: 'Discard' }).click()
  for (const name of ['General', 'Projects', 'Notifications', 'Agents', 'Config file']) {
    await go(page, name)
    if (name === 'Agents') await expect(page.getByRole('region', { name: 'Agent hooks' })).toBeVisible()
    expect(await page.locator('main').evaluate((el) => el.scrollWidth - el.clientWidth)).toBeLessThanOrEqual(0)
    await shot(page, name.split(' ')[0].toLowerCase())
  }
})

test('the text of the file tells its wrong lines, and a file that changed is not written over', async ({ page, isMobile }) => {
  fs.writeFileSync(file(), first())
  await open(page, isMobile)
  await go(page, 'Config file')
  await expect(text(page)).toHaveValue(first())
  await text(page).fill(first() + 'colour: green\n')
  const line = first().split('\n').length
  await expect(page.getByRole('alert')).toContainText('unknown key')
  await expect(saveButton(page)).toBeDisabled()
  await page.getByRole('button', { name: `Line ${line}`, exact: true }).click()
  expect(await text(page).evaluate((el: HTMLTextAreaElement) => el.value.slice(el.selectionStart, el.selectionEnd))).toBe('colour: green')

  await text(page).fill(first() + 'alerts: { phone: true }\n')
  await expect(page.getByRole('alert')).toHaveCount(0)
  fs.writeFileSync(file(), '# theirs\n' + first())
  await saveButton(page).click()
  await expect(page.getByText(/changed since you opened it/)).toBeVisible()
  expect(fs.readFileSync(file(), 'utf8')).toBe('# theirs\n' + first())
  await page.getByRole('button', { name: 'Keep my text' }).click()
  await saveButton(page).click()
  await expect(page.getByText('Settings saved', { exact: true })).toBeVisible()
  expect(fs.readFileSync(file(), 'utf8')).toBe(first() + 'alerts: { phone: true }\n')

  // Leaving asks first.
  await text(page).fill('# gone\n')
  await page.getByRole('link', { name: 'Overview' }).first().click()
  await page.getByRole('dialog').getByRole('button', { name: 'Stay' }).click()
  await expect(text(page)).toHaveValue('# gone\n')
  await page.getByRole('link', { name: 'Overview' }).first().click()
  await page.getByRole('dialog').getByRole('button', { name: 'Leave' }).click()
  await expect(page.getByRole('heading', { level: 1, name: 'Overview' })).toBeAttached()
})

test('the prompt to go on with is a box in the Settings, which fits the screen', async ({ page, isMobile }) => {
  fs.writeFileSync(file(), first())
  await open(page, isMobile)
  await go(page, 'General')
  const box = page.getByLabel('Prompt to go on with')
  await expect(box).toHaveCount(0)
  await page.getByLabel('After a reboot', { exact: true }).selectOption('continue')
  await expect(box).toHaveValue(/^Check what was finished/)
  await box.fill('Run the tests.')
  await box.scrollIntoViewIfNeeded()
  expect(await page.locator('main').evaluate((el) => el.scrollWidth - el.clientWidth)).toBeLessThanOrEqual(0)
  await shot(page, 'go-on')
  await page.getByRole('button', { name: 'Reset to default' }).click()
  await expect(box).toHaveValue(/^Check what was finished/)
})
