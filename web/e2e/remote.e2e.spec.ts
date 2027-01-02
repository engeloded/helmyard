import { test, expect, type Page, type Route } from '@playwright/test'
import { loadState } from './helpers'

// Remote access of the Settings. A real https address is not to be had here, so what the daemon says of
// one is played: no change reaches it, and no code is made.

const ORIGIN = 'https://sessionbay.example.com'
const panel = (page: Page) => page.getByRole('region', { name: 'Address' })
const devices = (page: Page) => page.getByRole('region', { name: 'Log in a device' })
const fits = (page: Page) => page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)
const open = (page: Page) => page.goto(`${loadState().baseURL}/settings/remote`)
const ownAddress = (page: Page) => panel(page).getByRole('radio', { name: /^Other/ }).check()

// The page asks for the status now and then, also while a test ends.
test.afterEach(({ page }) => page.unrouteAll({ behavior: 'ignoreErrors' }))

/** The daemon's own status, as it would be with this address set up. */
const withAddress = async (route: Route) => {
  const status = (await (await route.fetch()).json()) as object
  await route.fulfill({ json: { ...status, way: 'other', origin: ORIGIN, in_force: true, origins: [ORIGIN] } })
}

test('@small with nothing set up, the daemon refuses what is no https address', async ({ page }) => {
  await open(page)
  await ownAddress(page)
  await expect(panel(page)).toContainText('can run programs on this computer as you')
  await expect(devices(page)).toContainText('A QR code needs an https address')
  await panel(page).getByRole('textbox', { name: 'Your https address' }).fill('http://sessionbay.example.com')
  await panel(page).getByRole('button', { name: 'Check and save' }).click()
  await expect(panel(page).getByRole('alert')).toContainText('the address begins with https://')
  expect(await fits(page)).toBe(true)
})

test('an address that could not be checked is saved only after a yes', async ({ page }) => {
  const sent: unknown[] = []
  await page.route('**/api/remote', async (route) => {
    const request = route.request()
    if (request.method() === 'GET') return route.continue()
    const body = request.postDataJSON() as { anyway: boolean }
    sent.push(body)
    if (!body.anyway) return route.fulfill({ status: 409, json: { error: 'this address could not be reached from this machine', reason: 'unreachable' } })
    await route.fulfill({ json: { restarting: false, started_at: 't', how: 'end sessionbay serve and start it again' } })
  })
  await open(page)
  await ownAddress(page)
  await panel(page).getByRole('textbox', { name: 'Your https address' }).fill(ORIGIN)
  await page.keyboard.press('Enter')
  const question = page.getByRole('dialog')
  await expect(question).toContainText('could not be reached')
  expect(await fits(page)).toBe(true)
  await question.getByRole('button', { name: 'Save anyway' }).click()
  await expect(panel(page)).toContainText('To put it in force')
  expect(sent).toEqual([
    { way: 'other', origin: ORIGIN, anyway: false, leave: false },
    { way: 'other', origin: ORIGIN, anyway: true, leave: false },
  ])
})

test('@small with an address: a code on request, and removing after a yes', async ({ page }) => {
  const asked: string[] = []
  const squares = Array.from({ length: 33 }, (_, y) => Array.from({ length: 33 }, (_, x) => ((x * 7 + y * 3) % 5 < 2 ? '1' : '0')).join(''))
  await page.route('**/api/remote', (route) => (route.request().method() === 'GET' ? withAddress(route) : (asked.push(route.request().method()), route.fulfill({ json: { restarting: false, started_at: 't' } }))))
  await page.route('**/api/login/code', (route) => {
    asked.push('code')
    return route.fulfill({ json: { code: 'ABCD2345EFGH', expires_at: new Date(Date.now() + 600_000).toISOString(), links: [`${ORIGIN}/login#code=ABCD2345EFGH`], squares } })
  })
  await open(page)
  await expect(panel(page)).toContainText('In force.')
  expect(asked).toEqual([])

  await devices(page).getByRole('button', { name: 'Show a login code' }).click()
  await expect(devices(page).getByRole('img', { name: 'QR code that logs a device in' })).toBeVisible()
  await expect(devices(page)).toContainText('ABCD 2345 EFGH')
  expect(await fits(page)).toBe(true)

  // Another section and back: the code is gone.
  const back = page.getByRole('link', { name: 'All settings' })
  if (await back.isVisible()) await back.click()
  const sections = page.getByRole('navigation', { name: 'Settings', exact: true })
  await sections.getByRole('link', { name: /^Network/ }).click()
  if (await back.isVisible()) await back.click()
  await sections.getByRole('link', { name: /^Remote access/ }).click()
  await expect(devices(page).getByRole('button', { name: 'Show a login code' })).toBeVisible()
  await expect(devices(page)).not.toContainText('ABCD')

  await panel(page).getByRole('button', { name: 'Remove' }).click()
  await expect(page.getByRole('dialog')).toContainText('lose their connection')
  expect(asked).toEqual(['code'])
  await page.getByRole('dialog').getByRole('button', { name: 'Remove' }).click()
  await expect.poll(() => asked).toEqual(['code', 'DELETE'])
  expect(await fits(page)).toBe(true)
})
