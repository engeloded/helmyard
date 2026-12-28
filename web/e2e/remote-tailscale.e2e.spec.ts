import { test, expect, type Locator, type Page } from '@playwright/test'
import { startDaemon, stopDaemon } from './daemon'
import { SIGNED_IN, TAILNET_NAME, tailscaleOf } from './fake-tailscale'
import { config, makeRun } from './setup'
import { STATE_ENV } from './state'

// Remote access through Tailscale, with a daemon of its own and the fake of its run (see
// fake-tailscale.ts): the real daemon runs it, so only the certificate and the phone are missing.

test.use({ storageState: { cookies: [], origins: [] } })
// One daemon, and each test goes on where the one before left it.
test.describe.configure({ mode: 'serial' })

let run: Awaited<ReturnType<typeof makeRun>>
let shared: string | undefined

test.beforeAll(async () => {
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

const fake = () => tailscaleOf(run.state.root)
const panel = (page: Page) => page.getByRole('region', { name: 'Address' })
const devices = (page: Page) => page.getByRole('region', { name: 'Log in a device' })
const open = (page: Page) => page.goto(`${run.state.baseURL}/settings/remote`)
const fits = (page: Page) => page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)

/** At the same port, to which the address leads. The record is read at the start. */
async function restart() {
  const address = new URL(run.state.apiURL).host
  await stopDaemon(run.state)
  await startDaemon(run.state, address)
}

/** Pictures of a state in both themes, for who looks at the change. */
async function shot(page: Page, name: string, what: Locator = panel(page)) {
  const folder = process.env.HELMYARD_SHOTS
  if (!folder) return
  const size = page.viewportSize()!
  // Tall, so that the whole state is in the picture and no fixed bar lies on it.
  await page.setViewportSize({ width: size.width, height: 1800 })
  // The daemon names the user it runs as, which does not belong in a picture.
  await what.evaluate((shown) => {
    const texts = document.createTreeWalker(shown, NodeFilter.SHOW_TEXT)
    for (let text = texts.nextNode(); text; text = texts.nextNode()) text.textContent = text.textContent!.replace(/--operator=\S+/g, '--operator=sam')
  })
  for (const mode of ['dark', 'light']) {
    await page.evaluate((mode) => (document.documentElement.className = mode), mode)
    await what.screenshot({ path: `${folder}/${name}-${size.width}-${mode}.png`, animations: 'disabled' })
  }
  await page.evaluate(() => (document.documentElement.className = 'dark'))
  await page.setViewportSize(size)
}

test('not ready, then ready, and a port that is taken', async ({ page }) => {
  await open(page)
  await shot(page, '1-choice')
  await panel(page).getByRole('radio', { name: /^Tailscale/ }).check()
  await expect(panel(page)).toContainText('Sign this computer in to Tailscale')
  await expect(panel(page)).toContainText('sudo tailscale up')
  expect(await fits(page)).toBe(true)
  await shot(page, '2-signed-out')

  fake().write('status', JSON.stringify({ BackendState: 'Running', Self: { DNSName: `${TAILNET_NAME}.`, TailscaleIPs: [] } }))
  await panel(page).getByRole('button', { name: 'Look again' }).click()
  await expect(panel(page).getByRole('link', { name: /admin\/dns/ })).toBeVisible()
  await expect(panel(page).getByRole('button', { name: 'Look again' })).toBeFocused()
  expect(await fits(page)).toBe(true)
  await shot(page, '3-no-https')

  fake().write('status', SIGNED_IN)
  fake().write('at-7443', 'http://127.0.0.1:1')
  await page.keyboard.press('Enter')
  await expect(panel(page).getByRole('radio', { name: /^Port 7443.*Taken/ })).toBeDisabled()
  await expect(panel(page).getByRole('radio', { name: /^Port 443/ })).toBeChecked()
  await expect(panel(page)).toContainText('Your login cookie')
  expect(await fits(page)).toBe(true)
  await shot(page, '4-port-taken')
  // The entry of the user stays as it was.
  expect(fake().at(7443)).toBe('http://127.0.0.1:1')
  fake().forget('at-7443')
})

test('setup, the address in force, and closed while it is public', async ({ page }) => {
  // The daemon waits 45 s for a certificate before it says that it could not check.
  test.setTimeout(150_000)
  await open(page)
  await panel(page).getByRole('radio', { name: /^Tailscale/ }).check()
  await expect(panel(page).getByRole('radio', { name: /^Port 7443/ })).toBeChecked()
  await shot(page, '5-ready')
  await panel(page).getByRole('button', { name: 'Set up' }).click()
  await expect(panel(page)).toContainText('this can take about a minute')
  await shot(page, '6-setting-up')
  const question = page.getByRole('dialog')
  await expect(question).toContainText('certificate can take a minute', { timeout: 70_000 })
  expect(await fits(page)).toBe(true)
  await shot(page, '7-unproven', question)
  // The daemon took away what it had made.
  expect(fake().at(7443)).toBe('')
  await question.getByRole('button', { name: 'Save anyway' }).click()
  await expect(panel(page)).toContainText('To put it in force')
  expect(fake().at(7443)).toBe(`http://${new URL(run.state.apiURL).host}`)

  await restart()
  await open(page)
  await expect(panel(page)).toContainText('Tailscale leads it to this Helmyard')
  await devices(page).getByRole('button', { name: 'Show a login code' }).click()
  await expect(devices(page).getByRole('img', { name: 'QR code that logs a device in' })).toBeVisible()
  expect(await fits(page)).toBe(true)
  await shot(page, '8-in-force')

  fake().write('serve', JSON.stringify({ AllowFunnel: { [`${TAILNET_NAME}:7443`]: true } }))
  await restart()
  await expect(async () => {
    await open(page)
    await expect(panel(page).getByRole('alert')).toContainText('This address is closed', { timeout: 2000 })
  }).toPass()
  await expect(devices(page)).toContainText('no QR code while the address is closed')
  expect(await fits(page)).toBe(true)
  await shot(page, '9-closed')
  fake().forget('serve')
  await restart()
  await open(page)
  await expect(panel(page)).toContainText('In force.')
})

test('removal, and what Tailscale does not let be taken away', async ({ page }) => {
  fake().write('deny')
  await open(page)
  await panel(page).getByRole('button', { name: 'Remove' }).click()
  const question = page.getByRole('dialog')
  await expect(question).toContainText('takes away the Tailscale entry')
  await shot(page, '10-remove', question)
  await question.getByRole('button', { name: 'Remove' }).click()
  await expect(panel(page)).toContainText('To put it in force')
  const left = panel(page).getByRole('group', { name: 'Left behind' })
  await expect(async () => {
    await open(page)
    await expect(left).toContainText('sudo tailscale serve --https=7443 off', { timeout: 2000 })
  }).toPass()

  await left.getByRole('button', { name: 'Try again' }).click()
  await expect(left.getByRole('alert')).toContainText('sudo tailscale set --operator=')
  expect(await fits(page)).toBe(true)
  await shot(page, '11-leftover')
  fake().forget('deny')
  await left.getByRole('button', { name: 'Try again' }).click()
  await expect(left).toHaveCount(0)
  expect(fake().at(7443)).toBe('')
})
