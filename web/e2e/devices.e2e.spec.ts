import { test, expect, type Browser, type Page } from '@playwright/test'
import { loadState, loginCode } from './helpers'

// The devices of Settings > Remote access, with browsers that log in as a user's do. Each spec
// makes its own logins and ends them; the login of the run is left alone.

const nobody = { cookies: [], origins: [] }
const home = (page: Page) => page.getByRole('heading', { level: 1, name: 'Overview' })
const rows = (page: Page) => page.getByRole('list', { name: 'Devices' }).getByRole('listitem')
const fits = (page: Page) => page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)

async function newDevice(browser: Browser) {
  const context = await browser.newContext({ storageState: nobody })
  const page = await context.newPage()
  await page.goto(`${loadState().baseURL}/login#code=${loginCode().code}`)
  await page.getByRole('button', { name: 'Log in' }).click()
  await expect(home(page)).toBeVisible()
  return { context, page }
}

async function openDevices(page: Page) {
  await page.goto(`${loadState().baseURL}/settings/remote`)
  await expect(page.getByRole('list', { name: 'Devices' })).toBeVisible()
}

/** Gives this browser's login a name that no other has, to find its row by. */
async function nameThis(page: Page, name: string) {
  await openDevices(page)
  const own = rows(page).filter({ hasText: 'This device' })
  await expect(own).toHaveCount(1)
  await own.getByRole('button', { name: /^Rename / }).click()
  const field = page.getByRole('textbox', { name: 'Name of this login' })
  await field.fill(name)
  await field.press('Enter')
  await expect(own).toContainText(name)
}

async function logOutHere(page: Page, name: string) {
  await rows(page).filter({ hasText: name }).getByRole('button', { name: `Log out ${name}` }).click()
  await page.getByRole('dialog').getByRole('button', { name: 'Log out' }).click()
}

test('@small two browsers, one list: rename, and ending one login leaves the other', async ({ browser }) => {
  const mine = `mine ${Date.now()}`
  const theirs = `theirs ${Date.now()}`
  const first = await newDevice(browser)
  const second = await newDevice(browser)
  await nameThis(second.page, theirs)
  await nameThis(first.page, mine)

  const other = rows(first.page).filter({ hasText: theirs })
  await expect(other).toBeVisible()
  await expect(other).not.toContainText('This device')
  await expect(rows(first.page).first()).toContainText(mine)
  expect(await fits(first.page)).toBe(true)

  await logOutHere(first.page, theirs)
  await expect(other).toHaveCount(0)
  await expect(second.page).toHaveURL(`${loadState().baseURL}/login`, { timeout: 45_000 })
  await expect(rows(first.page).filter({ hasText: mine })).toBeVisible()

  // Ending its own login is a logout.
  await logOutHere(first.page, mine)
  await expect(first.page).toHaveURL(`${loadState().baseURL}/login`)
  await first.context.close()
  await second.context.close()
})

test('a new login is told in the bell, which leads to the devices', async ({ browser }) => {
  const first = await newDevice(browser)
  const second = await newDevice(browser)

  await first.page.getByRole('button', { name: /^Notifications/ }).filter({ visible: true }).first().click()
  const entry = first.page.getByRole('dialog').getByRole('link', { name: /A new device logged in/ }).first()
  await expect(entry).toContainText(/on |Browser/)
  expect(await fits(first.page)).toBe(true)
  await entry.click()
  await expect(first.page).toHaveURL(`${loadState().baseURL}/settings/remote`)
  await expect(first.page.getByRole('dialog')).toHaveCount(0)
  await expect(rows(first.page).filter({ hasText: 'This device' })).toHaveCount(1)
  expect(await fits(first.page)).toBe(true)

  for (const device of [second, first]) {
    // From the page itself: only the browser is sure to know the name of the address.
    await device.page.evaluate(() => fetch('/api/login', { method: 'DELETE' }))
    await device.context.close()
  }
})
