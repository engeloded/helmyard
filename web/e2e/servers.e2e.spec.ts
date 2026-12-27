import { test, expect } from '@playwright/test'
import { config, makeRun } from './setup'
import { loadState } from './helpers'

// A link opens another server with the login that the browser has there, whichever site it is on.

for (const loggedIn of [true, false]) {
  test(`a link of another site opens the app ${loggedIn ? 'logged in' : 'at its login page'}`, async ({ browser }) => {
    const { baseURL } = loadState()
    const context = await browser.newContext(loggedIn ? {} : { storageState: { cookies: [], origins: [] } })
    await context.route('https://other.example/', (route) =>
      route.fulfill({ contentType: 'text/html', body: `<a href="${baseURL}" target="_blank" rel="noopener noreferrer">Desk</a>` }),
    )
    const page = await context.newPage()
    await page.goto('https://other.example/')
    const opened = context.waitForEvent('page')
    await page.getByRole('link', { name: 'Desk' }).click()
    const app = await opened
    if (loggedIn) await expect(app.getByRole('heading', { level: 1, name: 'Sessions' })).toBeVisible()
    else await expect(app).toHaveURL(`${baseURL}/login`)
    await context.close()
  })
}

test('the menu, the sheet of a phone and the palette open the other server', async ({ browser }) => {
  const { baseURL } = loadState()
  const run = await makeRun(() => `${config()}\nservers:\n  - { name: Desk, url: "${baseURL}" }\n`)
  try {
    for (const phone of [false, true]) {
      const context = await browser.newContext(phone ? { viewport: { width: 390, height: 800 }, isMobile: true, hasTouch: true } : {})
      await context.addCookies(run.cookies)
      const page = await context.newPage()
      const opens = async (act: () => Promise<void>) => {
        const opened = context.waitForEvent('page')
        await act()
        const app = await opened
        await expect(app.getByRole('heading', { level: 1, name: 'Sessions' })).toBeVisible()
        expect(new URL(app.url()).origin).toBe(baseURL)
        expect(await app.evaluate(() => [window.opener, document.referrer])).toEqual([null, ''])
        await app.close()
      }
      const goes = async (act: () => Promise<void>) => {
        await act()
        await page.waitForURL((url) => url.origin === baseURL)
        await expect(page.getByRole('heading', { level: 1, name: 'Sessions' })).toBeVisible()
        expect(await page.evaluate(() => document.referrer)).toBe('')
        expect(context.pages()).toHaveLength(1)
        await page.goto(run.state.baseURL)
      }
      await page.goto(run.state.baseURL)
      if (phone) {
        await page.getByRole('button', { name: 'More controls' }).click()
        const link = page.getByRole('link', { name: 'Desk' })
        await expect(link).toBeVisible()
        await page.screenshot({ path: test.info().outputPath('phone.png') })
        await goes(() => link.click())
      } else {
        await page.getByRole('button', { name: 'Other servers' }).click()
        const link = page.getByRole('menuitem', { name: /Desk/ })
        await expect(link).toBeVisible()
        await page.screenshot({ path: test.info().outputPath('menu.png') })
        // With a key held it is the browser's own, and opens beside this page.
        await opens(() => link.click({ modifiers: ['ControlOrMeta'] }))
        await page.keyboard.press('Escape')
        await page.getByRole('button', { name: 'Other servers' }).click()
        await goes(() => link.click())
      }
      await page.getByRole('button', { name: 'Search or start anything' }).first().click()
      await page.getByRole('combobox').fill('desk')
      await goes(() => page.keyboard.press('Enter'))
      await page.goto(`${run.state.baseURL}/settings/network#servers`)
      await expect(page.getByLabel('Name of server 1')).toHaveValue('Desk')
      await page.screenshot({ path: test.info().outputPath(phone ? 'settings-phone.png' : 'settings.png') })
      await context.close()
    }
  } finally {
    await run.teardown()
  }
})
