import { expect, test, type FrameLocator, type Locator, type Page } from '../../../web/node_modules/@playwright/test/index.mjs'
import { config, makeRun } from '../../../web/e2e/setup'
import { prepareRuntime, startFixture } from './fixture'
import { checkMobileBrowser, checkRuntimeRemoval, observeBrowserSockets } from './lifecycle'

test('uses the matched hosted DevTools against the real Browser page', async ({ browser, browserName }) => {
  const fixture = await startFixture()
  try {
    const coverage = process.env.SESSIONBAY_BROWSER_COVER_DIR
    const run = await makeRun(() => config(), coverage ? { GOCOVERDIR: coverage } : {})
    try {
      const context = await browser.newContext({ storageState: run.storage, viewport: { width: 1720, height: 900 } })
      try {
        const { baseURL, env } = run.state
        const dataDir = env.SESSIONBAY_DATA_DIR
        await prepareRuntime(context.request, baseURL, dataDir)
        const checkLifecycle = browserName === 'chromium'
        if (checkLifecycle) await checkMobileBrowser(browser, run.storage, baseURL, true)

        const page = await context.newPage()
        const sockets = observeBrowserSockets(page)
        console.log(`Viewer ${browserName} ${browser.version()}`)
        await exercisePanels(page, baseURL, fixture, browserName)
        if (checkLifecycle) {
          await checkRuntimeRemoval(page, baseURL, dataDir, sockets)
          await checkMobileBrowser(browser, run.storage, baseURL, false)
        } else {
          await removeRuntime(page, baseURL)
        }
        console.log('Runtime removed and Browser gated')
      } finally {
        await context.close()
      }
    } finally {
      await run.teardown()
    }
  } finally {
    await fixture.close()
  }
})

async function removeRuntime(page: Page, baseURL: string) {
  const runtime = baseURL + '/api/browser/runtime'
  const remove = await page.request.post(runtime + '/remove', { headers: { Origin: baseURL }, data: {} })
  expect(remove.status()).toBe(202)
  await expect.poll(async () => (await (await page.request.get(runtime)).json()).installed).toBe(false)
  await expect(page.getByRole('link', { name: 'Manage Chromium in Settings' })).toBeVisible()
}

async function exercisePanels(page: Page, baseURL: string, fixture: Awaited<ReturnType<typeof startFixture>>, browserName: string) {
  const { origin, workerReady } = fixture
  const targets: { session: string; type: string; url: string; parent: string }[] = []
  const workerContexts = new Set<string>()
  const committedURLs = new Set<string>()
  const documentResponses = new Set<string>()
  const burstResponses = new Set<string>()
  let inspectorClosed = false
  page.on('websocket', (socket) => {
    if (!new URL(socket.url()).pathname.endsWith('/browser/inspect')) return
    socket.on('close', () => { inspectorClosed = true })
    const sent = new Map<number, string>()
    if (process.env.SESSIONBAY_INSPECTOR_TRACE) {
      socket.on('framesent', ({ payload }) => {
        const message = JSON.parse(String(payload))
        sent.set(message.id, message.method)
      })
    }
    socket.on('framereceived', ({ payload }) => {
      const message = JSON.parse(String(payload))
      if (message.method === 'Target.attachedToTarget') {
        const { sessionId, targetInfo } = message.params
        targets.push({ session: sessionId, type: targetInfo.type, url: targetInfo.url, parent: targetInfo.parentFrameId })
      }
      if (message.method === 'Page.frameNavigated' && !message.params.frame.parentId) {
        committedURLs.add(message.params.frame.url)
      }
      if (message.method === 'Network.responseReceived' && message.params.type === 'Document') {
        documentResponses.add(message.params.response.url)
      }
      if (message.method === 'Network.responseReceived' && message.params.response.status === 200 &&
        message.params.response.url.startsWith(origin + '/response?burst=')) {
        burstResponses.add(message.params.response.url)
      }
      if (message.sessionId && message.method === 'Runtime.executionContextCreated') {
        workerContexts.add(message.sessionId)
      }
      if (!process.env.SESSIONBAY_INSPECTOR_TRACE) return
      if (message.method === 'Runtime.executionContextCreated' || message.method?.startsWith('Network.')) {
        console.log('Inspector event', message.method, message.sessionId ?? 'page')
      }
      if (message.id !== undefined) {
        const method = sent.get(message.id)
        if (method && /^(Network|Storage|DOMStorage|Debugger|Emulation|Runtime)\./.test(method)) {
          console.log('Inspector reply', method, message.error ? 'error' : 'ok')
        }
        sent.delete(message.id)
      }
    })
  })
  await page.goto(baseURL + '/browser')
  const address = page.getByRole('textbox', { name: 'URL', exact: true })
  await expect(address).toBeEditable()
  await address.fill(origin)
  await address.press('Enter')
  await page.getByRole('button', { name: 'Allow and open' }).click()
  await expect(address).toHaveValue(origin + '/')
  const pixels = page.locator(':is(canvas[width]:not([width="0"]), img[data-browser-frame])')
  try {
    await expectPainted(pixels)
  } catch (error) {
    console.log((await page.locator('body').ariaSnapshot()).slice(-5000))
    throw error
  }

  const toggle = page.getByRole('button', { name: 'DevTools', exact: true })
  await toggle.click()
  const inspector = page.frameLocator('iframe[title="Chromium DevTools"]')
  await expect(inspector.getByRole('tab', { name: 'Elements', exact: true })).toBeVisible()
  expect(page.context().pages()).toEqual([page])
  await expect(pixels).toBeVisible()
  const screencast = inspector.getByRole('button', { name: 'Toggle screencast' })
  if (await screencast.count() && await screencast.getAttribute('aria-pressed') === 'true') await screencast.click()
  await selectTab(inspector, 'Elements')
  await expect(inspector.locator('.webkit-html-tag').filter({ hasText: 'html' }).first()).toBeVisible()
  await editCSS(inspector)
  await consoleCommand(page, inspector, 'getComputedStyle(document.querySelector("#sample")).color', 'rgb(70, 90, 110)')
  await consoleCommand(page, inspector, 'document.querySelector("#sample").textContent + "-via-console"', 'Hosted fixture-via-console')
  await consoleCommand(page, inspector, 'document.querySelector("iframe").contentDocument.body.textContent', 'Synthetic owned frame')
  console.log('Elements CSS mutation, Console evaluation and same-origin frame')

  await checkNetwork(page, inspector)
  const burstSize = 600
  await consoleCommand(page, inspector,
    `void Promise.all(Array.from({ length: ${burstSize} }, (_, index) => fetch('/response?burst=' + index))); 'burst started'`,
    'burst started')
  await expect.poll(() => inspectorClosed ? 'DevTools disconnected' : burstResponses.size).toBe(burstSize)
  await consoleCommand(page, inspector, 'document.title + "-after-burst"', 'Hosted fixture-after-burst')
  await checkSources(page, inspector)
  await checkApplication(inspector, browserName === 'firefox')
  await checkEmulation(page, inspector)

  await address.fill(origin + '/next')
  await address.press('Enter')
  await expect(address).toHaveValue(origin + '/next')
  await expect.poll(() => committedURLs.has(origin + '/next')).toBe(true)
  await expect.poll(() => documentResponses.has(origin + '/next')).toBe(true)
  await consoleCommand(page, inspector, 'document.title + "-after-navigation"', 'Second fixture-after-navigation')
  await toggle.click()
  await expect(page.getByTitle('Chromium DevTools')).toHaveCount(0)
  await toggle.click()
  await consoleCommand(page, inspector, 'document.title + "-after-reconnect"', 'Second fixture-after-reconnect')
  await expectPainted(pixels)
  console.log('Same-page navigation and DevTools reconnect with live capture')

  await consoleCommand(page, inspector, 'window.startFixtureWorker(); "worker started"', 'worker started')
  await expect.poll(() => targets.some(({ session, type, url, parent }) =>
    /^worker-\d+$/.test(session) && type === 'worker' && url === origin + '/worker.js' &&
    !!parent && workerContexts.has(session))).toBe(true)
  await expect.poll(workerReady).toBe(true)
  const contexts = inspector.getByRole('button', { name: /^JavaScript context:/ }).first()
  await contexts.press('Enter')
  await inspector.getByText('worker.js', { exact: false }).filter({ visible: true }).first().click()
  await consoleCommand(page, inspector, 'globalThis.fixtureValue', 'synthetic-worker-result')
  console.log('Owned dedicated worker reported by hosted frontend attachment')
}

async function editCSS(inspector: FrameLocator) {
  const sample = inspector.getByRole('treeitem', { name: /Hosted fixture/ }).first()
  await sample.click()
  const color = inspector.locator('.webkit-css-property').filter({ hasText: /^color$/ }).first()
  await color.locator('..').locator('.color-swatch-inner').click()
  await inspector.getByRole('textbox', { name: 'R in RGBA' }).fill('70')
  await inspector.getByRole('textbox', { name: 'G in RGBA' }).fill('90')
  await inspector.getByRole('textbox', { name: 'B in RGBA' }).fill('110')
  await inspector.getByRole('textbox', { name: 'B in RGBA' }).press('Enter')
}

async function selectTab(inspector: FrameLocator, label: string) {
  await expect(async () => {
    const active = inspector.getByRole('tabpanel', { name: label + ' panel', exact: true }).first()
    if (await active.isVisible()) return
    const tab = inspector.getByRole('tab', { name: label, exact: true }).first()
    if (await tab.isVisible()) {
      await tab.click({ timeout: 750 })
    } else {
      const more = inspector.getByRole('button', { name: 'More tabs', exact: true }).first()
      await more.click({ timeout: 750 })
      try {
        await inspector.getByRole('menuitem', { name: label, exact: true }).click({ timeout: 750 })
      } catch (error) {
        // Loading a panel can move a tab between the strip and its overflow menu.
        await more.press('Escape')
        throw error
      }
    }
    await expect(active).toBeVisible({ timeout: 750 })
  }).toPass({ timeout: 10_000 })
}

async function consoleCommand(page: Page, inspector: FrameLocator, expression: string, result: string) {
  await selectTab(inspector, 'Console')
  try {
    const prompt = inspector.getByRole('textbox', { name: 'Console prompt' }).first()
    await prompt.focus()
    await page.keyboard.insertText(expression)
    await page.keyboard.press('Enter')
    await expect(inspector.locator('.console-user-command-result').getByText(result, { exact: false }).last()).toBeVisible()
  } catch (error) {
    console.log((await inspector.locator('body').ariaSnapshot()).slice(-5000))
    throw error
  }
}

async function checkNetwork(page: Page, inspector: FrameLocator) {
  await selectTab(inspector, 'Network')
  await consoleCommand(page, inspector, 'window.requestFixture(); "request started"', 'request started')
  await selectTab(inspector, 'Network')
  try {
    await inspector.getByText('response', { exact: true }).first().click()
  } catch (error) {
    console.log((await inspector.locator('body').ariaSnapshot()).slice(-5000))
    throw error
  }
  await inspector.getByRole('tab', { name: 'Response', exact: true }).click()
  await expect(inspector.getByText('synthetic-network-response', { exact: true })).toBeVisible()
  console.log('Network request and response body')
}

async function checkSources(page: Page, inspector: FrameLocator) {
  await selectTab(inspector, 'Sources')
  await page.keyboard.press('ControlOrMeta+p')
  await inspector.getByRole('option', { name: /^target\.js / }).click()
  await inspector.locator('.cm-lineNumbers .cm-gutterElement').getByText('7', { exact: true }).click()
  await consoleCommand(page, inspector, 'setTimeout(window.runFixture, 1500); "scheduled"', 'scheduled')
  const resume = inspector.getByRole('button', { name: /^Resume script execution/ }).first()
  await selectTab(inspector, 'Sources')
  await expect(resume).toBeVisible()
  await resume.click()
  await consoleCommand(page, inspector, 'document.querySelector("#sample").dataset.breakpoint', 'synthetic-source-breakpoint')
  console.log('Sources line breakpoint, paused and resumed')
}

async function checkApplication(inspector: FrameLocator, refresh: boolean) {
  await selectTab(inspector, 'Application')
  const local = inspector.getByRole('treeitem', { name: 'Local storage', exact: true })
  await local.click()
  await local.press('ArrowRight')
  await inspector.getByRole('treeitem', { name: /127\.0\.0\.1/ }).first().click()
  if (refresh) await inspector.getByRole('button', { name: 'Refresh', exact: true }).press('Enter')
  await expect(inspector.getByRole('cell', { name: 'synthetic-storage-value', exact: true })).toBeVisible()

  const cookies = inspector.getByRole('treeitem', { name: 'Cookies', exact: true })
  await cookies.click()
  await cookies.press('ArrowRight')
  await inspector.getByRole('treeitem', { name: /127\.0\.0\.1/ }).last().click()
  if (refresh) await inspector.getByRole('button', { name: 'Refresh', exact: true }).press('Enter')
  const cookie = inspector.getByRole('cell', { name: 'synthetic-cookie-value', exact: true })
  await expect(cookie).toBeVisible()
  await cookie.click()
  await expect(inspector.getByText('Cookie Value', { exact: true })).toBeVisible()
  console.log('Application local storage and HttpOnly cookie')
}

async function checkEmulation(page: Page, inspector: FrameLocator) {
  const device = inspector.getByRole('button', { name: /^Toggle device toolbar/ })
  await device.press('Enter')
  const width = inspector.getByRole('spinbutton', { name: 'Width', exact: true })
  await width.fill('375')
  await width.press('Tab')
  await consoleCommand(page, inspector, '"responsive-" + innerWidth', 'responsive-375')
  await device.press('Enter')
  await consoleCommand(page, inspector, '"restored-" + (innerWidth !== 375)', 'restored-true')
  console.log('Responsive viewport applied and restored')
}

async function expectPainted(pixels: Locator) {
  await expect.poll(() => pixels.evaluate((frame: HTMLCanvasElement | HTMLImageElement) => {
    const width = frame instanceof HTMLImageElement ? frame.naturalWidth : frame.width
    const height = frame instanceof HTMLImageElement ? frame.naturalHeight : frame.height
    const sample = document.createElement('canvas')
    sample.width = sample.height = 1
    const ctx = sample.getContext('2d')!
    ctx.drawImage(frame, Math.floor(width / 2), Math.floor(height / 2), 1, 1, 0, 0, 1, 1)
    return ctx.getImageData(0, 0, 1, 1).data[3]
  })).toBeGreaterThan(0)
}
