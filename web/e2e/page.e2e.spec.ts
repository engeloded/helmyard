import { chromium, expect, test, webkit, devices, type Page } from '@playwright/test'
import * as fs from 'node:fs'
import * as http from 'node:http'
import * as os from 'node:os'
import * as path from 'node:path'
import { openSessionList, authenticate, kill, launch, loadState } from './helpers'

// The page as a whole: it never scrolls past the app, a command to copy is all in sight, the
// browser's own offer to install becomes a button, and a new version is told of once.

/** Tries to scroll the page itself past the app, with something in it that is taller than the
 *  screen, as 100vh is on a phone whose bar is out. */
async function pageStays(page: Page) {
  const seen = await page.evaluate(() => {
    const tall = document.createElement('div')
    tall.style.cssText = 'position:absolute;top:0;height:calc(100vh + 300px);width:1px'
    document.body.append(tall)
    window.scrollTo(0, 9999)
    const root = document.getElementById('root')!
    const seen = {
      scrolled: window.scrollY,
      rootLonger: root.scrollHeight - root.clientHeight,
      short: window.innerHeight - root.getBoundingClientRect().bottom,
      bounces: [document.documentElement, document.body, root].map((el) => getComputedStyle(el).overscrollBehaviorY),
    }
    tall.remove()
    return seen
  })
  expect(seen).toEqual({ scrolled: 0, rootLonger: 0, short: 0, bounces: ['none', 'none', 'none'] })
}

const PAGES = ['/', '/settings', '/none/such']

test('the page never scrolls to bare background below the app', async ({ page }) => {
  const { baseURL } = await authenticate(page)
  for (const at of PAGES) {
    await page.goto(baseURL + at)
    await expect(page.getByRole('main')).toBeVisible()
    await pageStays(page)
  }
})

test('nor does it in WebKit, on a phone', async ({ isMobile }) => {
  test.skip(!isMobile, 'the phone project runs it')
  const { baseURL } = loadState()
  const browser = await webkit.launch()
  const context = await browser.newContext({ ...devices['iPhone 13'], storageState: process.env.SESSIONBAY_E2E_STORAGE })
  const page = await context.newPage()
  for (const at of PAGES) {
    await page.goto(baseURL + at)
    await expect(page.getByRole('main')).toBeVisible()
    await pageStays(page)
  }
  await browser.close()
})

test.describe('a page whose script the browser cancelled', () => {
  // The worker would answer for the script, out of sight of the test.
  test.use({ serviceWorkers: 'block' })

  test('and one whose script came is loaded only once', async ({ page }) => {
    const { baseURL } = await authenticate(page)
    const tab = await page.context().newPage() // without the notes of the first
    let seen = 0
    tab.on('request', (request) => void (/\/assets\/index-[^/]*\.js$/.test(request.url()) && seen++))
    await tab.goto(baseURL + '/sessions')
    await expect(tab.getByRole('main')).toBeVisible()
    await tab.waitForTimeout(1000)
    expect(seen).toBe(1)
  })

  for (const [times, asked] of [[1, 2], [99, 2]]) {
    test(times === 1 ? 'is loaded again' : 'is loaded again once, not for ever', async ({ page }) => {
      const { baseURL } = await authenticate(page)
      let seen = 0
      await page.route('**/assets/index-*.js', (route) => (++seen <= times ? route.abort('aborted') : route.continue()))
      await page.goto(baseURL + '/sessions').catch(() => {}) // the second load can cut the first short
      if (times === 1) await expect(page.getByRole('main')).toBeVisible()
      else await expect.poll(() => seen).toBe(asked)
      await page.waitForTimeout(1000)
      expect(seen).toBe(asked)
    })
  }
})

test('the Attach dialog survives resizing, fits at 320 px, and copies the command as one line', async ({ page, context }) => {
  await context.grantPermissions(['clipboard-read', 'clipboard-write'])
  const session = await launch('shell', 'attach me')
  await authenticate(page)
  await openSessionList(page)
  await page.getByRole('main').locator(`[data-session="${session.id}"]`).getByRole('button', { name: /^Actions for / }).click()
  await page.getByRole('menuitem', { name: 'Attach' }).click()
  const dialog = page.getByRole('dialog')
  const command = (await dialog.locator('pre').textContent())!
  expect(command).toContain(session.tmux_session)
  const viewport = page.viewportSize()!
  for (const width of [viewport.width, 320, viewport.width]) {
    await page.setViewportSize({ ...viewport, width })
    await expect(page.locator('main [data-plain]')).toHaveCount(width < 768 ? 1 : 0)
    await expect(dialog).toBeVisible()
    await expect(dialog.locator('pre')).toHaveText(command)
    for (const box of [dialog, dialog.locator('pre')]) {
      expect(await box.evaluate((el) => el.scrollWidth - el.clientWidth)).toBeLessThanOrEqual(0)
    }
  }
  await dialog.getByRole('button', { name: 'Copy' }).click()
  expect(await page.evaluate(() => navigator.clipboard.readText())).toBe(command)
  await kill(session.id)
})

test('Chromium offers to install, and the app has its own button for it', async ({ isMobile }) => {
  const { baseURL } = loadState()
  const profile = fs.mkdtempSync(path.join(os.tmpdir(), 'sessionbay-install-'))
  const context = await chromium.launchPersistentContext(profile, {
    channel: 'chromium',
    ...(isMobile ? devices['Pixel 7'] : {}),
  })
  try {
    await context.addCookies((JSON.parse(fs.readFileSync(process.env.SESSIONBAY_E2E_STORAGE!, 'utf8')) as { cookies: [] }).cookies)
    const page = await context.newPage()
    const cdp = await context.newCDPSession(page)
    await page.goto(baseURL + '/')
    await expect(page.getByRole('heading', { level: 1, name: 'Overview' })).toBeVisible()
    await expect.poll(async () => (await cdp.send('Page.getInstallabilityErrors')).installabilityErrors).toEqual([])
    const nudge = page.getByRole('complementary', { name: 'Install SessionBay' })
    await expect(nudge.getByRole('button', { name: 'Install' })).toBeVisible({ timeout: 20_000 })
  } finally {
    await context.close()
    fs.rmSync(profile, { recursive: true, force: true })
  }
})

test('a new version is told of once, also when a later one follows', async ({ context, isMobile }) => {
  const { baseURL, apiURL } = loadState()
  // The daemon behind a hop that makes a new service worker of each deploy.
  let deploy = 0
  // Synthetic Chromium catalog versions.
  const installed = '158.0.9.200'
  const offered = '158.0.10.1'
  let chromiumOffer = installed
  const origin = new URL(baseURL)
  const hop = http.createServer((request, response) => {
    if (request.url === '/api/browser/runtime' && request.method === 'GET') {
      response.writeHead(200, { 'content-type': 'application/json', 'cache-control': 'no-store' })
      response.end(JSON.stringify({ supported: true, installed: true, usable: true, version: installed, offered: chromiumOffer }))
      return
    }
    const headers: http.OutgoingHttpHeaders = { ...request.headers, host: origin.host, 'accept-encoding': 'identity' }
    if (headers.origin) headers.origin = origin.origin
    const onward = http.request(apiURL + request.url, { method: request.method, headers }, (answer) => {
      if (request.url !== '/sw.js') {
        response.writeHead(answer.statusCode!, answer.headers)
        answer.pipe(response)
        return
      }
      const parts: Buffer[] = []
      answer.on('data', (part: Buffer) => parts.push(part))
      answer.on('end', () => {
        response.writeHead(200, { 'content-type': 'text/javascript', 'cache-control': 'no-store' })
        response.end(`${Buffer.concat(parts).toString()}\n// deploy ${deploy}\n`)
      })
    })
    request.pipe(onward)
  })
  await new Promise<void>((done) => hop.listen(0, '127.0.0.1', done))
  try {
    const url = `http://localhost:${(hop.address() as { port: number }).port}/`
    const cookies = (JSON.parse(fs.readFileSync(process.env.SESSIONBAY_E2E_STORAGE!, 'utf8')) as { cookies: { name: string; value: string }[] }).cookies
    await context.addCookies(cookies.map(({ name, value }) => ({ name, value, url })))
    const pages = [await context.newPage(), await context.newPage()]
    // The first tab starts without a controller, then stays open across upgrades.
    const [page, other] = pages
    const sessionbayOffer = page.getByText('SessionBay 9.1.0 is available', { exact: true })
    const editorOffer = page.getByText('VS Code 9.1.0 is available', { exact: true })
    if (!isMobile) {
      await page.route('**/api/healthz', async (route) => {
        const answer = await route.fetch()
        await route.fulfill({ json: {
          ...await answer.json(),
          update: { current: '9.0.0', offer: { version: '9.1.0' } },
          editor_update: { current: '9.0.0', offer: { version: '9.1.0', id: 'fixture-editor-offer' } },
        } })
      })
    }
    for (const page of pages) {
      await page.goto(url)
      await page.waitForFunction(() => navigator.serviceWorker.controller !== null)
    }
    const told = (page: Page) => page.getByText('A new version of SessionBay is ready.', { exact: true })
    for (deploy of [1, 2]) {
      await pages[0].evaluate(async () => {
        const registration = (await navigator.serviceWorker.getRegistration())!
        const before = registration.waiting
        document.dispatchEvent(new Event('visibilitychange'))
        while (!registration.waiting || registration.waiting === before) await new Promise((done) => setTimeout(done, 50))
      })
      for (const page of pages) {
        await expect(told(page).first()).toBeVisible()
        // The second telling of one version comes a moment after the first.
        await page.waitForTimeout(1000)
        await expect(told(page)).toHaveCount(1)
      }
    }
    const prompt = page.getByRole('alertdialog', { name: `Chromium ${offered} is available` })
    if (!isMobile) {
      const runtime = page.waitForResponse(async (answer) =>
        new URL(answer.url()).pathname === '/api/browser/runtime' && (await answer.json()).offered === offered,
      )
      chromiumOffer = offered
      await runtime
      await expect(sessionbayOffer).toBeVisible()
      await expect(editorOffer).toBeVisible()
      await expect(told(page)).toBeVisible()
      await expect(prompt).toHaveCount(0)
    }

    await page.evaluate(async () => {
      const waiting = (await navigator.serviceWorker.getRegistration())?.waiting
      if (!waiting) throw new Error('Expected a waiting service worker before Reload')
      navigator.serviceWorker.addEventListener('controllerchange', () => {
        if (navigator.serviceWorker.controller === waiting) sessionStorage.setItem('updated-before-reload', 'yes')
      })
    })
    const otherLoadedAt = await other.evaluate(() => performance.timeOrigin)
    const reloaded = page.waitForEvent('framenavigated', (frame) => frame === page.mainFrame())
    await page.getByRole('button', { name: 'Reload', exact: true }).click()
    await reloaded
    expect(await page.evaluate(() => sessionStorage.getItem('updated-before-reload'))).toBe('yes')
    await expect(told(page)).toHaveCount(0)
    await expect(told(other)).toBeVisible()
    expect(await other.evaluate(() => performance.timeOrigin)).toBe(otherLoadedAt)

    // A second tab may still offer the update after the worker has activated.
    const otherReloaded = other.waitForEvent('framenavigated', (frame) => frame === other.mainFrame())
    await other.getByRole('button', { name: 'Reload', exact: true }).click()
    await otherReloaded
    await expect(told(other)).toHaveCount(0)

    if (!isMobile) {
      await expect(page.getByRole('heading', { level: 1, name: 'Overview', includeHidden: true })).toBeVisible()
      await expect(sessionbayOffer).toBeVisible()
      await expect(editorOffer).toBeVisible()
      await expect(prompt).toBeVisible()
      await expect(prompt.getByRole('button', { name: 'Update Chromium', exact: true })).toHaveCount(1)
    }

    // A hard refresh bypasses the worker for this document, even after activation.
    chromiumOffer = installed
    await other.waitForLoadState('load')
    const cdp = await context.newCDPSession(other)
    await Promise.all([other.waitForEvent('load'), cdp.send('Page.reload', { ignoreCache: true })])
    await cdp.detach()
    expect(await other.evaluate(() => navigator.serviceWorker.controller)).toBeNull()
    deploy = 3
    await page.evaluate(async () => {
      await (await navigator.serviceWorker.getRegistration())!.update()
    })
    await expect(told(other)).toBeVisible()
    await other.evaluate(async () => {
      const waiting = (await navigator.serviceWorker.getRegistration())?.waiting
      if (!waiting) throw new Error('Expected a waiting service worker after the hard refresh')
      const recordUpdate = () => {
        if (waiting.state === 'activated' || navigator.serviceWorker.controller === waiting) {
          sessionStorage.setItem('updated-after-hard-refresh', 'yes')
        }
      }
      waiting.addEventListener('statechange', recordUpdate)
      navigator.serviceWorker.addEventListener('controllerchange', recordUpdate)
    })
    const hardRefreshTabReloaded = other.waitForEvent('framenavigated', (frame) => frame === other.mainFrame())
    await other.getByRole('button', { name: 'Reload', exact: true }).click()
    await hardRefreshTabReloaded
    expect(await other.evaluate(() => sessionStorage.getItem('updated-after-hard-refresh'))).toBe('yes')
    await other.waitForFunction(() => navigator.serviceWorker.controller !== null)
    await expect(told(other)).toHaveCount(0)
  } finally {
    hop.closeAllConnections()
    hop.close()
  }
})
