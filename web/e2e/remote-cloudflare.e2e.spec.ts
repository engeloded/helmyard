import * as fs from 'node:fs'
import { test, expect, type Locator, type Page } from '@playwright/test'
import { cloudflaredOf } from './fake-cloudflared'
import { config, makeRun } from './setup'
import { STATE_ENV } from './state'

// Remote access through Cloudflare, with a daemon of its own and the fakes of its run (see
// fake-cloudflared.ts). The tunnel is a service of the user and Access is asked over the internet, so a
// setup cannot be got through here: what is tried stops before either, and vitest has the rest.

test.use({ storageState: { cookies: [], origins: [] } })
// One daemon, and each test goes on where the one before left it.
test.describe.configure({ mode: 'serial' })

const HOST = 'sessionbay.example.com'
const GIVEN = { origin: `https://${HOST}`, team: 'my-team', audience: 'a1'.repeat(32), email: 'me@example.com' }

let run: Awaited<ReturnType<typeof makeRun>>
let shared: string | undefined

test.beforeAll(async () => {
  // With one of these, a setup would go on to the internet although no certificate is in the run's HOME.
  for (const file of ['/etc/cloudflared/cert.pem', '/usr/local/etc/cloudflared/cert.pem']) {
    if (fs.existsSync(file)) throw new Error(`${file} is there: these tests would use it`)
  }
  shared = process.env[STATE_ENV]
  run = await makeRun(() => config())
})
test.afterAll(async () => {
  try {
    await run?.teardown()
  } finally {
    process.env[STATE_ENV] = shared
  }
})
test.beforeEach(async ({ context }) => {
  await context.addCookies(run.cookies)
})

const fake = () => cloudflaredOf(run.state.root)
const panel = (page: Page) => page.getByRole('region', { name: 'Address' })
const open = (page: Page) => page.goto(`${run.state.baseURL}/settings/remote`)
const fits = (page: Page) => page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)
const choose = (page: Page) => panel(page).getByRole('radio', { name: /^Cloudflare/ }).check()
const field = (page: Page, name: keyof typeof GIVEN) =>
  panel(page).getByRole('textbox', { name: { origin: /address of this SessionBay/, team: /^Team name/, audience: /AUD/, email: /e-mail/ }[name] })
const names = Object.keys(GIVEN) as (keyof typeof GIVEN)[]
async function fill(page: Page, given = GIVEN) {
  for (const name of names) await field(page, name).fill(given[name])
}
async function kept(page: Page, given = GIVEN) {
  for (const name of names) await expect(field(page, name)).toHaveValue(given[name])
}

/** Pictures of a state in both themes, for who looks at the change. */
async function shot(page: Page, name: string, what: Locator = panel(page)) {
  const folder = process.env.SESSIONBAY_SHOTS
  if (!folder) return
  const size = page.viewportSize()!
  // Tall, so that the whole state is in the picture and no fixed bar lies on it.
  await page.setViewportSize({ width: size.width, height: 2000 })
  for (const mode of ['dark', 'light']) {
    await page.evaluate((mode) => (document.documentElement.className = mode), mode)
    await what.screenshot({ path: `${folder}/cloudflare-${name}-${size.width}-${mode}.png`, animations: 'disabled' })
  }
  await page.evaluate(() => (document.documentElement.className = 'dark'))
  await page.setViewportSize(size)
}

test('missing, signed out, then the form', async ({ page }) => {
  await open(page)
  await expect(panel(page).getByRole('radio', { name: /^Cloudflare/ })).toHaveAccessibleName(/can read the traffic/)
  await shot(page, '1-choice')

  // Answered here: without the fake on its PATH, the daemon would look for the real program.
  const asked = '**/api/remote/cloudflare'
  await page.route(asked, (route) =>
    route.fulfill({ json: { state: 'missing', do: 'Install cloudflared, the program of Cloudflare, on this computer', link: 'https://developers.cloudflare.com/cloudflare-one/networks/connectors/cloudflare-tunnel/downloads/' } }),
  )
  await choose(page)
  await expect(panel(page)).toContainText('Install cloudflared')
  expect(await fits(page)).toBe(true)
  await shot(page, '2-missing')
  await page.unroute(asked)

  await panel(page).getByRole('button', { name: 'Look again' }).click()
  await expect(panel(page)).toContainText('cloudflared tunnel login')
  await expect(panel(page).getByRole('textbox')).toHaveCount(0)
  await expect(panel(page).getByRole('button', { name: 'Look again' })).toBeFocused()
  expect(await fits(page)).toBe(true)
  await shot(page, '3-signed-out')

  fake().signIn()
  await page.keyboard.press('Enter')
  await expect(panel(page).getByRole('button', { name: 'Set up' })).toBeDisabled()
  await expect(panel(page).getByRole('link', { name: 'https://one.dash.cloudflare.com' })).toBeVisible()
  expect(await fits(page)).toBe(true)
  await shot(page, '4-form')
})

test('a wrong value and a refusal keep what was typed', async ({ page }) => {
  fake().signIn()
  await open(page)
  await choose(page)
  const wrong = { ...GIVEN, audience: 'abc' }
  await fill(page, wrong)
  await expect(panel(page).getByRole('button', { name: 'Copy the name' })).toBeVisible()
  // With the keyboard alone.
  await field(page, 'email').press('Enter')
  await expect(panel(page).getByRole('alert')).toContainText('Not changed: the Application Audience (AUD) Tag has 64')
  await kept(page, wrong)
  expect(await fits(page)).toBe(true)
  await shot(page, '5-wrong-value')

  await fill(page)
  fake().signOut()
  // Without this, the daemon would ask Cloudflare for the keys of the team.
  expect(fs.existsSync(fake().cert)).toBe(false)
  await panel(page).getByRole('button', { name: 'Set up' }).click()
  const refusal = panel(page).getByRole('alert')
  await expect(refusal).toContainText('Sign cloudflared in')
  await expect(refusal).toContainText('cloudflared tunnel login')
  await expect(panel(page).getByRole('textbox')).toHaveCount(0)
  expect(await fits(page)).toBe(true)
  await shot(page, '6-refused')

  fake().signIn()
  await panel(page).getByRole('button', { name: 'Look again' }).click()
  await kept(page)

  // Nothing was made, and no service was touched.
  expect(fake().calls()).toEqual([])
  expect(fake().systemctl().filter((call) => /restart|enable|disable|daemon-reload|stop|start /.test(call))).toEqual([])
  expect(fs.existsSync(`${run.state.home}/.config/systemd/user/sessionbay-tunnel.service`)).toBe(false)
})

// What a browser cannot get to here, with answers as the daemon gives them, to see that it fits.
test('a tunnel that is set up, one that is left, and removal', async ({ page }) => {
  const rule = { team: GIVEN.team, audience: GIVEN.audience, email: GIVEN.email }
  let status: Record<string, unknown> = {
    way: 'cloudflare', origin: GIVEN.origin, in_force: true, ways: ['tailscale', 'cloudflare', 'other'], origins: [GIVEN.origin], connected_servers: 0, leftovers: [], restart: { available: true }, started_at: 't1',
  }
  await page.route('**/api/remote', (route) => {
    if (route.request().method() === 'GET') return route.fulfill({ json: status })
    status = { ...status, way: '', origin: '', origins: [], names: ['old.example.com'], leftovers: [{ way: 'cloudflare', origin: GIVEN.origin, command: 'cloudflared tunnel delete -f 11111111-2222-4333-8444-555555555555' }] }
    return route.fulfill({ json: { restarting: false, started_at: 't1' } })
  })
  await page.route('**/api/remote/cloudflare', (route) => route.fulfill({ json: { state: 'ready', origin: GIVEN.origin, rule } }))

  await open(page)
  await expect(panel(page)).toContainText('A tunnel of Cloudflare leads it to this SessionBay')
  await panel(page).getByRole('button', { name: 'Change' }).click()
  await expect(panel(page).getByRole('button', { name: 'Change who comes through' })).toBeEnabled()
  await kept(page)
  expect(await fits(page)).toBe(true)
  await shot(page, '7-change')
  await panel(page).getByRole('button', { name: 'Cancel' }).click()

  await panel(page).getByRole('button', { name: 'Remove' }).click()
  const question = page.getByRole('dialog')
  await expect(question).toContainText(`DNS record of ${HOST}`)
  expect(await fits(page)).toBe(true)
  await shot(page, '8-remove', question)
  await question.getByRole('button', { name: 'Remove' }).click()
  await expect(panel(page)).toContainText('Still to delete')
  await expect(panel(page).getByRole('group', { name: 'Left behind' })).toContainText('it goes on with this tunnel')
  expect(await fits(page)).toBe(true)
  await shot(page, '9-removed')
})
