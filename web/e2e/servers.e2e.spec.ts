import { test, expect } from '@playwright/test'
import { loadState } from './helpers'

// An external link can open the app with the login that the browser already has.

for (const loggedIn of [true, false]) {
  test(`a link of another site opens the app ${loggedIn ? 'logged in' : 'at its login page'}`, async ({ browser }) => {
    const { baseURL } = loadState()
    const context = await browser.newContext(loggedIn ? {} : { storageState: { cookies: [], origins: [] } })
    await context.route('https://other.example/', (route) =>
      route.fulfill({ contentType: 'text/html', body: `<a href="${baseURL}" target="_blank" rel="noopener noreferrer">Open SessionBay</a>` }),
    )
    const page = await context.newPage()
    await page.goto('https://other.example/')
    const opened = context.waitForEvent('page')
    await page.getByRole('link', { name: 'Open SessionBay' }).click()
    const app = await opened
    if (loggedIn) await expect(app.getByRole('heading', { level: 1, name: 'Overview' })).toBeVisible()
    else await expect(app).toHaveURL(`${baseURL}/login`)
    await context.close()
  })
}
