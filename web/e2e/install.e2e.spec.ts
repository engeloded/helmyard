import { devices, expect, test } from '@playwright/test'
import { authenticate, loadState } from './helpers'

// Installing the app: what the browser reads for it, and the recommendation on a phone.

test('the files for installing need no login, and the manifest is asked for with credentials', async ({ browser }) => {
  const { baseURL } = loadState()
  const context = await browser.newContext({ storageState: { cookies: [], origins: [] } })
  const page = await context.newPage()
  await page.goto(baseURL + '/login')
  const links = page.locator('link[rel="manifest"]')
  await expect(links).not.toHaveCount(0)
  for (const link of await links.all()) await expect(link).toHaveAttribute('crossorigin', 'use-credentials')
  const manifest = await context.request.get(baseURL + '/manifest.webmanifest')
  expect(manifest.headers()['content-type']).toBe('application/manifest+json')
  const { icons } = (await manifest.json()) as { icons: { src: string }[] }
  for (const path of ['/sw.js', ...icons.map((icon) => icon.src)]) {
    const answer = await context.request.get(baseURL + path)
    expect(answer.status(), path).toBe(200)
    expect(answer.headers()['content-type'], path).not.toContain('text/html')
  }
  await context.close()
})

test.describe('on an iPhone in a tab', () => {
  test.use({ viewport: devices['iPhone 13'].viewport, userAgent: devices['iPhone 13'].userAgent, hasTouch: true, isMobile: true })

  test('installing is recommended until "Not now"', async ({ page }) => {
    await authenticate(page)
    const nudge = page.getByRole('complementary', { name: 'Install SessionBay' })
    await expect(nudge).toContainText('Add to Home Screen')
    const welcome = (await page.getByRole('main').getByText(/^Welcome /).boundingBox())!
    expect((await nudge.boundingBox())!.y).toBeGreaterThan(welcome.y + welcome.height)
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= document.documentElement.clientWidth)).toBe(true)
    await nudge.getByRole('button', { name: 'Not now' }).tap()
    await expect(nudge).toHaveCount(0)
    await page.reload()
    await expect(page.getByRole('heading', { level: 1, name: 'Overview' })).toBeVisible()
    await expect(nudge).toHaveCount(0)
  })
})
