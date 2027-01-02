import { expect, test, type Page } from '@playwright/test'
import { startDaemon, stopDaemon } from './daemon'
import { authenticate, daemonApi, launch } from './helpers'
import { config, makeRun } from './setup'
import { STATE_ENV } from './state'

// The switches of the alerts, against a daemon of its own: what one turns off would else be off for
// the specs after this one. The wait is that of an agent which asks at its start whether to trust
// the folder, a permission request.

test.use({ storageState: { cookies: [], origins: [] } })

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

const shot = (page: Page, name: string) => (process.env.SESSIONBAY_SHOTS ? page.screenshot({ path: `${process.env.SESSIONBAY_SHOTS}/${name}-${test.info().project.name}.png` }) : undefined)
const bells = async () => (await daemonApi().get<{ items: { title: string }[] }>('/notifications')).items.map((bell) => bell.title)
const sideways = (page: Page, of: string) => page.locator(of).first().evaluate((el) => el.scrollWidth - el.clientWidth)

async function openBell(page: Page) {
  await page.getByRole('button', { name: /^Notifications/ }).filter({ visible: true }).first().click()
  return page.getByRole('dialog')
}

test('a kind that is turned off does not ring, and the choice outlives the daemon', async ({ page, context, isMobile }) => {
  await context.addCookies(run.cookies)
  if (isMobile) await page.setViewportSize({ width: 360, height: 740 })
  await authenticate(page)
  // The login of the run is on the bell as a new device, which no switch silences.
  await daemonApi().post('/notifications/clear')
  await page.reload()

  let sheet = await openBell(page)
  await sheet.getByRole('button', { name: 'Notify me about: everything' }).click()
  await shot(page, 'bell-open')
  await sheet.getByRole('switch', { name: 'Permission requests' }).click()
  await expect(sheet.getByRole('button', { name: 'Notify me about: 5 of 6 kinds' })).toBeVisible()
  await expect.poll(async () => (await daemonApi().get<{ items: { on: boolean }[] }>('/notifications/kinds')).items.filter((one) => !one.on).length).toBe(1)
  expect(await sideways(page, '[role=dialog]')).toBeLessThanOrEqual(0)
  await shot(page, 'bell-off')
  await page.keyboard.press('Escape')

  await launch('claude-asks', 'first ask')
  const needsYou = page.getByRole('main').getByRole('region', { name: 'Needs you now' })
  await expect(needsYou.getByRole('link', { name: 'first ask' })).toBeVisible({ timeout: 15_000 })
  await page.waitForTimeout(2000)
  expect(await bells()).toEqual([])

  sheet = await openBell(page)
  await expect(sheet.getByText('No notifications')).toBeVisible()
  await sheet.getByRole('button', { name: /^Notify me about/ }).click()
  await sheet.getByRole('switch', { name: 'Permission requests' }).click()
  await expect(sheet.getByRole('button', { name: 'Notify me about: everything' })).toBeVisible()
  await page.keyboard.press('Escape')

  // The next one rings, and the old one stays quiet.
  await launch('claude-asks', 'second ask')
  await expect.poll(bells, { timeout: 15_000 }).toEqual(['second ask needs you'])

  await page.goto(run.state.baseURL + '/settings/notifications')
  const card = page.getByRole('region', { name: 'What you hear about' })
  await card.getByRole('switch', { name: 'Plans' }).click()
  await expect(card.getByRole('switch', { name: 'Plans' })).not.toBeChecked()
  await expect(page.getByRole('button', { name: 'Save only', exact: true })).toHaveCount(0)
  expect(await sideways(page, 'main')).toBeLessThanOrEqual(0)
  await shot(page, 'settings')

  await stopDaemon(run.state)
  await startDaemon(run.state, new URL(run.state.apiURL).host)
  await page.reload()
  await expect(card.getByRole('switch', { name: 'Plans' })).not.toBeChecked()
  await expect(card.getByRole('switch', { name: 'Permission requests' })).toBeChecked()
})
