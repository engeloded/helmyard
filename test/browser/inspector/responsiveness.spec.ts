import { once } from 'node:events'
import { createServer } from 'node:http'
import type { AddressInfo } from 'node:net'
import { expect, test, type FrameLocator, type Locator, type Page, type TestInfo } from '../../../web/node_modules/@playwright/test/index.mjs'
import { config, makeRun } from '../../../web/e2e/setup'
import { pick } from '../../../web/e2e/tabs'
import { prepareRuntime } from './fixture'
import { checkMobileBrowser, observeBrowserSockets } from './lifecycle'

const pane = (page: Page, index: number) =>
  page.locator('[data-pane][aria-label="Browser"]:visible').nth(index).frameLocator('iframe')
const address = (pane: FrameLocator) => pane.getByRole('textbox', { name: 'URL', exact: true })
const picture = (pane: FrameLocator) => pane.locator('img[src^="blob:"]')
const bandHeight = 96
const bandCount = 40
const initialGreen = 57
const finalGreen = 104

test('keeps split Browser panes responsive through scrolling, iframe churn, and slow navigation', async ({ browser }, info) => {
  const fixture = await startScrollSite()
  try {
    const run = await makeRun(() => config())
    try {
      const { baseURL, env } = run.state
      const context = await browser.newContext({ storageState: run.storage, viewport: { width: 1720, height: 900 } })
      try {
        await prepareRuntime(context.request, baseURL, env.HELMYARD_DATA_DIR)
        await checkMobileBrowser(browser, run.storage, baseURL, true)
        const page = await context.newPage()
        const sockets = observeBrowserSockets(page)
        await page.goto(baseURL + '/')
        const first = await openBrowser(page, 0, fixture.origin + '/scroll?frames=180')
        const second = await openBrowser(page, 1, fixture.origin + '/scroll')
        await expect(picture(first)).toBeInViewport()
        await expect(picture(second)).toBeInViewport()
        const streams = sockets.filter((socket) => new URL(socket.url()).pathname === '/api/browser/stream')
        expect(streams).toHaveLength(2)

        // The first wheel adds 180 child documents in the target renderer. Check the
        // decoded pixels in the displayed image, including intermediate positions.
        await scrollOnScreen(page, picture(first))
        await expect.poll(fixture.churned).toBe(true)
        await address(first).fill(fixture.origin + '/slow')
        await address(first).press('Enter')
        await expect.poll(fixture.waiting).toBe(true)
        await scrollOnScreen(page, picture(second))
        expect(fixture.waiting()).toBe(true)
        await capture(page, info, 'second-pane-during-navigation')
        const finalURL = fixture.origin + '/final'
        await address(first).fill(finalURL)
        await address(first).press('Enter')
        await expect(address(first)).toHaveValue(finalURL)
        await expect.poll(() => bandAtTop(picture(first), finalGreen)).toBe(0)
        expect(fixture.waiting()).toBe(true)
        fixture.finishNavigation()
        await scrollOnScreen(page, picture(first), finalGreen)
        await expect(address(first)).toHaveValue(finalURL)
        expect(streams.every((socket) => !socket.isClosed())).toBe(true)
        expect(sockets).toEqual(streams)
        await capture(page, info, 'both-panes-after-navigation')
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

async function capture(page: Page, info: TestInfo, name: string) {
  const path = info.outputPath(name + '.png')
  await page.screenshot({ path })
  await info.attach(name, { path, contentType: 'image/png' })
}

async function openBrowser(page: Page, index: number, url: string) {
  if (index === 0) {
    await page.getByRole('complementary', { name: 'Sidebar' }).getByRole('button', { name: 'Split this view' }).click()
    await page.getByRole('menuitem', { name: 'Split right' }).click()
  } else {
    const first = pane(page, 0)
    await first.getByRole('button', { name: 'Split', exact: true }).click()
    await first.getByRole('menuitemradio', { name: 'Below' }).click()
    await first.getByRole('menuitem', { name: 'Choose what goes there…' }).click()
  }
  await pick(page, 'Browser')
  const view = pane(page, index)
  const box = address(view)
  await expect(box).toBeEditable()
  await box.fill(url)
  await box.press('Enter')
  await view.getByRole('button', { name: 'Allow and open' }).click()
  await expect(box).toHaveValue(url)
  await expect.poll(() => bandAtTop(picture(view))).toBe(0)
  return view
}

async function scrollOnScreen(page: Page, image: Locator, green = initialGreen) {
  await expect.poll(() => bandAtTop(image, green)).toBe(0)
  await image.hover()
  const seen = new Set<number>()
  for (let step = 1; step <= 8; step++) {
    await page.mouse.wheel(0, bandHeight)
    // Sample across paint ticks while a wheel gesture is in progress.
    for (let tick = 0; tick < 4; tick++) {
      seen.add(await bandAtTop(image, green))
    }
  }
  await expect.poll(() => bandAtTop(image, green)).toBe(8)
  const intermediate = [...seen].filter((band) => band > 0 && band < 8)
  expect(intermediate, 'visible intermediate scroll positions').toEqual([...intermediate].sort((a, b) => a - b))
  expect(intermediate.length, 'visible intermediate scroll positions').toBeGreaterThanOrEqual(3)
}

function bandAtTop(image: Locator, expectedGreen = initialGreen) {
  return image.evaluate(async (frame: HTMLImageElement, expected) => {
    await new Promise((paint) => requestAnimationFrame(paint))
    if (!frame.complete || frame.naturalWidth < 120) return -1
    const canvas = document.createElement('canvas')
    canvas.width = canvas.height = 1
    const ctx = canvas.getContext('2d')!
    ctx.drawImage(frame, 110, 20, 1, 1, 0, 0, 1, 1)
    const [red, green, blue] = ctx.getImageData(0, 0, 1, 1).data
    // Allow JPEG loss, but reject the blank page and Chrome error pages.
    if (Math.abs(green - expected) > 5 || Math.abs(blue - 180) > 5) return -1
    return Math.max(0, Math.round((red - 24) / 5))
  }, expectedGreen)
}

async function startScrollSite() {
  let churned = false
  let delayed: (() => void) | undefined
  const finishNavigation = () => {
    delayed?.()
    delayed = undefined
  }
  const server = createServer((request, response) => {
    const url = new URL(request.url ?? '/', 'http://localhost')
    if (url.pathname === '/churned') {
      churned = true
      return response.writeHead(204).end()
    }
    const green = url.pathname === '/final' ? finalGreen : initialGreen
    const churn = url.searchParams.get('frames') === '180'
    const bands = Array.from({ length: bandCount }, (_, i) =>
      `<div style="height:${bandHeight}px;background:rgb(${24 + i * 5},${green},180)">Band ${i}</div>`).join('')
    response.setHeader('Content-Type', 'text/html')
    const script = churn ? `<script>
        addEventListener('scroll', () => {
          for (let i = 0; i < 180; i++) {
            const frame = document.createElement('iframe');
            frame.srcdoc = '<p>Frame fixture</p>';
            document.body.append(frame);
          }
          fetch('/churned');
        }, { once: true });
      </script>` : ''
    const body = `<!doctype html><title>Scroll fixture</title><body style="margin:0">${bands}${script}`
    if (url.pathname === '/slow') delayed = () => { response.end(body) }
    else response.end(body)
  })
  server.listen(0, '127.0.0.1')
  await once(server, 'listening')
  const { port } = server.address() as AddressInfo
  return {
    origin: `http://127.0.0.1:${port}`,
    churned: () => churned,
    waiting: () => !!delayed,
    finishNavigation,
    close: () => {
      finishNavigation()
      return new Promise<void>((done, reject) => server.close((error) => error ? reject(error) : done()))
    },
  }
}
