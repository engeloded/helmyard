import { createServer } from 'node:http'
import type { AddressInfo } from 'node:net'
import { test, expect, type Locator, type Page } from '@playwright/test'
import { authenticate } from './helpers'
import { inPane, paneOf, pick, picker, sidebar, tabBar, tabs } from './tabs'

const SITE = 'iframe[title="Embedded website"]'
const preview = (view: Page | ReturnType<typeof inPane>) => view.frameLocator(SITE).frameLocator('iframe')
let server: ReturnType<typeof createServer>
let site: string
let visits = 0
let redirectTo: string
let redirectVisits = 0

test.beforeAll(async () => {
  server = createServer((request, response) => {
    response.setHeader('Content-Type', 'text/html')
    response.setHeader('Cache-Control', 'no-store')
    if (request.url === '/other-origin' && redirectTo) {
      redirectVisits += 1
      response.writeHead(302, { Location: redirectTo }).end()
      return
    }
    if (request.url === '/blocked') {
      response.setHeader('X-Frame-Options', 'DENY')
      response.end('<h1>External only</h1>')
      return
    }
    if (request.url === '/second') {
      response.end('<h1>Second page</h1><a href="/other-origin">Follow redirect</a>')
      return
    }
    if (request.url === '/preview') {
      response.end(`<h1>Development preview</h1>
        <button id="increment">Increment</button>
        <p id="count">0</p><p id="storage"></p><p id="data"></p>
        <form action="/preview-submit" method="post"><button>Submit preview</button></form>
        <script>
          const count = document.getElementById('count')
          document.getElementById('increment').onclick = () => { count.textContent = Number(count.textContent) + 1 }
          try {
            localStorage.setItem('preview', 'saved')
            document.getElementById('storage').textContent = localStorage.getItem('preview')
          } catch {
            document.getElementById('storage').textContent = 'storage unavailable'
          }
          fetch('/preview-data').then((response) => response.text()).then(
            (data) => { document.getElementById('data').textContent = data },
            () => { document.getElementById('data').textContent = 'data unavailable' },
          )
        </script>`)
      return
    }
    if (request.url === '/preview-data') {
      response.end('preview data')
      return
    }
    if (request.url === '/preview-submit' && request.method === 'POST') {
      response.end('<h1>Preview submitted</h1>')
      return
    }
    response.end(`<h1>First page, visit ${++visits}</h1>
      <p id="origin"></p><script>document.getElementById('origin').textContent = self.origin</script>
      <a href="/second">Next page</a>`)
  })
  await new Promise<void>((done, fail) => server.once('error', fail).listen(0, '127.0.0.1', done))
  site = `http://127.0.0.1:${(server.address() as AddressInfo).port}`
})

test.afterAll(async () => {
  await new Promise<void>((done, fail) => server.close((error) => error ? fail(error) : done()))
})

async function navigate(input: Locator, url: string) {
  await input.fill(url)
  await input.press('Enter')
}

const urlBar = (view: Page | ReturnType<typeof inPane>) => view.getByRole('textbox', { name: 'URL', exact: true })

test('navigates without a scheme and reloads a real isolated frame and can open the address outside it', async ({ page }) => {
  visits = 0
  const { baseURL } = await authenticate(page)
  await sidebar(page).getByRole('link', { name: 'Browser', exact: true }).click()
  const input = urlBar(page)
  const embedded = preview(page)
  await navigate(input, new URL(site).host)
  await expect(embedded.getByRole('heading', { name: 'First page, visit 1' })).toBeVisible()
  await expect(embedded.locator('#origin')).toHaveText(site)
  await embedded.getByRole('link', { name: 'Next page' }).click()
  await expect(embedded.getByRole('heading', { name: 'Second page' })).toBeVisible()
  await expect(input).toHaveValue(site + '/')
  await page.getByRole('button', { name: 'Reload' }).click()
  await expect(embedded.getByRole('heading', { name: 'First page, visit 2' })).toBeVisible()

  for (const address of ['javascript:void(0)', 'data:text/plain,example', 'https://user:pass@example.com', 'https://']) {
    await navigate(input, address)
    await expect(page.getByRole('alert')).toContainText('Enter a valid web address')
    await expect(page.frameLocator(SITE).locator('iframe')).toHaveAttribute('src', site + '/')
  }
  const sameHost = new URL(baseURL)
  sameHost.port = '1'
  for (const address of [baseURL + '/', sameHost.href]) {
    await navigate(input, address)
    await expect(page.getByRole('alert')).toContainText('outside Helmyard')
  }
  await expect(embedded.getByRole('heading', { name: 'First page, visit 2' })).toBeVisible()

  const refused = page.waitForResponse(site + '/blocked')
  await navigate(input, site + '/blocked')
  await refused
  await expect(embedded.getByRole('heading', { name: 'External only' })).toHaveCount(0)
  const popup = page.waitForEvent('popup')
  await page.getByRole('link', { name: 'Open in external browser' }).click()
  const external = await popup
  await expect(external.getByRole('heading', { name: 'External only' })).toBeVisible()
  expect(await external.evaluate(() => window.opener === null)).toBe(true)
  await expect(page).toHaveURL(baseURL + '/browser')

  for (const address of ['http://[::1]:3000/', 'https://*.example.com/', 'https://example.com;frame-src/']) {
    await navigate(input, address)
    await expect(page.getByText('This address can be opened in an external browser.')).toBeVisible()
    await expect(page.locator(SITE)).toHaveCount(0)
    const normalized = await page.evaluate((value) => new URL(value).href, address)
    await expect(page.getByRole('link', { name: 'Open in external browser' })).toHaveAttribute('href', normalized)
  }
})

test('a dev preview uses its own storage, fetch and forms inside the Browser pane', async ({ page }) => {
  await authenticate(page)
  await sidebar(page).getByRole('link', { name: 'Browser', exact: true }).click()
  await navigate(urlBar(page), site + '/preview')
  const embedded = preview(page)
  await embedded.getByRole('button', { name: 'Increment' }).click()
  await expect(embedded.locator('#count')).toHaveText('1')
  await expect(embedded.locator('#storage')).toHaveText('saved')
  await expect(embedded.locator('#data')).toHaveText('preview data')
  await embedded.getByRole('button', { name: 'Submit preview' }).click()
  await expect(embedded.getByRole('heading', { name: 'Preview submitted' })).toBeVisible()
})

test('the selected origin cannot navigate the preview frame into Helmyard', async ({ page }) => {
  const { baseURL } = await authenticate(page)
  await sidebar(page).getByRole('link', { name: 'Browser', exact: true }).click()
  redirectTo = baseURL + '/settings'
  await navigate(urlBar(page), site + '/second')
  const embedded = preview(page)
  const wrapper = page.frameLocator(SITE).locator('body')
  await wrapper.evaluate((body) => {
    body.ownerDocument.addEventListener('securitypolicyviolation', (event) => {
      if (event.effectiveDirective === 'frame-src') body.setAttribute('data-frame-blocked', '')
    })
  })
  await embedded.getByRole('link', { name: 'Follow redirect' }).click()
  await expect.poll(() => redirectVisits).toBe(1)
  await expect(wrapper).toHaveAttribute('data-frame-blocked', '')
  expect(page.frames().some((frame) => frame.url() === redirectTo)).toBe(false)
  await expect(urlBar(page)).toHaveValue(site + '/second')
})

for (const action of ['split', 'new tab'] as const) {
  test(`the first ${action} keeps the already open preview in its own pane`, async ({ page }) => {
    await authenticate(page)
    const browser = sidebar(page).getByRole('link', { name: 'Browser', exact: true })
    await browser.click()
    await navigate(urlBar(page), site + '/second')
    await expect(preview(page).getByRole('heading', { name: 'Second page' })).toBeVisible()

    if (action === 'split') {
      await page.keyboard.press('Alt+Shift+KeyD')
      await expect(picker(page)).toBeFocused()
    } else {
      await tabBar(page).getByRole('button', { name: 'New tab', exact: true }).click()
      await expect(tabs(page)).toHaveCount(2)
    }
    await browser.click()
    if (action === 'split') {
      const originals = paneOf(page, 'Browser')
      const original = originals.first().frameLocator('iframe')
      const fresh = originals.last().frameLocator('iframe')
      await expect(urlBar(original)).toHaveValue(site + '/second')
      await expect(urlBar(fresh)).toHaveValue('')
      await expect(preview(original).getByRole('heading', { name: 'Second page' })).toBeVisible()
    } else {
      const browserPane = inPane(page, 'Browser')
      await expect(urlBar(browserPane)).toHaveValue('')
      await navigate(urlBar(browserPane), site + '/preview')
      await page.keyboard.press('Alt+Shift+Digit1')
      await expect(urlBar(browserPane)).toHaveValue(site + '/second')
      await expect(preview(browserPane).getByRole('heading', { name: 'Second page' })).toBeVisible()
      await page.keyboard.press('Alt+Shift+Digit2')
      await expect(urlBar(browserPane)).toHaveValue(site + '/preview')
    }
    const stored = await page.evaluate(() => sessionStorage.getItem('helmyard-workspace'))
    expect(stored).not.toContain(site)
  })
}

test('Browser panes keep distinct previews across narrow and wide layouts', async ({ page }) => {
  await authenticate(page)
  const browser = sidebar(page).getByRole('link', { name: 'Browser', exact: true })
  await browser.click()
  await navigate(urlBar(page), site + '/second')
  await page.keyboard.press('Alt+Shift+KeyD')
  await expect(picker(page)).toBeFocused()
  await browser.click()
  const both = paneOf(page, 'Browser')
  const original = both.first().frameLocator('iframe')
  const beside = both.last().frameLocator('iframe')
  await navigate(urlBar(beside), site + '/preview')
  await expect(preview(beside).getByRole('heading', { name: 'Development preview' })).toBeVisible()

  await page.setViewportSize({ width: 700, height: 800 })
  await expect(both).toHaveCount(0)
  await expect(urlBar(page)).toHaveValue(site + '/preview')
  await navigate(urlBar(page), site)
  await expect(preview(page).getByRole('heading', { name: /First page/ })).toBeVisible()

  await page.setViewportSize({ width: 1440, height: 900 })
  await expect(urlBar(original)).toHaveValue(site + '/second')
  await expect(preview(original).getByRole('heading', { name: 'Second page' })).toBeVisible()
  await expect(urlBar(beside)).toHaveValue(site + '/')
  await expect(preview(beside).getByRole('heading', { name: /First page/ })).toBeVisible()
})

test('opens Browser in a workspace tab and then in a split beside it', async ({ page }) => {
  await authenticate(page)
  await tabBar(page).getByRole('button', { name: 'New tab', exact: true }).click()
  await expect(tabs(page)).toHaveCount(2)
  const browser = sidebar(page).getByRole('link', { name: 'Browser', exact: true })
  await browser.click()
  await navigate(urlBar(inPane(page, 'Browser')), site + '/second')
  await expect(preview(inPane(page, 'Browser')).getByRole('heading', { name: 'Second page' })).toBeVisible()

  await page.keyboard.press('Alt+Shift+Digit1')
  await page.keyboard.press('Alt+Shift+KeyD')
  await pick(page, 'Browser')
  await expect(paneOf(page, 'Overview')).toBeVisible()
  const split = inPane(page, 'Browser')
  await expect(urlBar(split)).toHaveValue('')
  await navigate(urlBar(split), site + '/second')
  await expect(preview(split).getByRole('heading', { name: 'Second page' })).toBeVisible()
})

test.describe('on a phone', () => {
  test.use({ viewport: { width: 320, height: 700 }, isMobile: true, hasTouch: true })

  test('opens from Search, navigates by touch and fits the address bar and frame in the viewport', async ({ page }) => {
    await authenticate(page)
    const search = 'Search or start anything'
    await page.getByRole('button', { name: search }).tap()
    await page.getByRole('combobox', { name: search }).fill('Browser')
    await page.getByRole('option', { name: 'Browser', exact: true }).tap()
    const input = urlBar(page)
    const go = page.getByRole('button', { name: 'Go', exact: true })
    await input.fill(new URL(site).host + '/second')
    await go.tap()
    await expect(preview(page).getByRole('heading', { name: 'Second page' })).toBeVisible()
    for (const item of [input, go, page.getByRole('button', { name: 'Reload' }), page.getByRole('link', { name: 'Open in external browser' }), page.locator(SITE)]) {
      const box = (await item.boundingBox())!
      expect(box.x).toBeGreaterThanOrEqual(0)
      expect(box.x + box.width).toBeLessThanOrEqual(320)
      expect(box.y + box.height).toBeLessThanOrEqual(700)
    }
  })
})
