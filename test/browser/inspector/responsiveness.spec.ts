import { writeFile } from 'node:fs/promises'
import { dirname, join } from 'node:path'
import { once } from 'node:events'
import { createServer } from 'node:http'
import type { AddressInfo } from 'node:net'
import { chromium, expect, test, type Browser, type BrowserContext, type FrameLocator, type Locator, type Page, type TestInfo } from '../../../web/node_modules/@playwright/test/index.mjs'
import { config, makeRun } from '../../../web/e2e/setup'
import { picker } from '../../../web/e2e/tabs'
import { prepareRuntime } from './fixture'
import { measureMotion, motionSettleBudgetMs, readWireRuler } from './scroll-motion'
import { checkMobileBrowser, observeBrowserSockets } from './lifecycle'

const pane = (page: Page, index: number) =>
  page.locator('[data-pane][aria-label="Browser"]:visible').nth(index).frameLocator('iframe')
const address = (pane: FrameLocator | Page) => pane.getByRole('textbox', { name: 'URL', exact: true })
const picture = (pane: FrameLocator | Page) => pane.locator('canvas[width]:not([width="0"])')
const bandHeight = 96
const bandCount = 40
const initialGreen = 57
const finalGreen = 104
type WireImage = { time: number; payload: Buffer }
const scenarios = ['ordinary', 'iframe-burst', 'iframe-churn'] as const
type MotionScenario = typeof scenarios[number]
const functionalViews = ['first', 'second', 'final'] as const
type FunctionalView = typeof functionalViews[number]

test('keeps split Browser panes responsive through scrolling, iframe churn, and slow navigation', async ({ browser }, info) => {
  const fixture = await startScrollSite()
  try {
    const run = await makeRun(() => config())
    try {
      const { baseURL, env } = run.state
      const workspaceViewport = { width: 1720, height: 900 }
      const context = await browser.newContext({ storageState: run.storage, viewport: workspaceViewport })
      try {
        await prepareRuntime(context.request, baseURL, env.HELMYARD_DATA_DIR)
        await checkMobileBrowser(browser, run.storage, baseURL, true)
        const page = await context.newPage()
        await page.bringToFront()
        const sockets = observeBrowserSockets(page)
        await page.goto(baseURL + '/')
        const first = await openBrowser(page, 0, fixture.origin + '/scroll?frames=180&view=first')
        const second = await openBrowser(page, 1, fixture.origin + '/scroll?view=second')
        await expect(picture(first)).toBeInViewport()
        await expect(picture(second)).toBeInViewport()
        // A stationary page must be painted at its new native size without a wheel
        // event or a test-script repaint.
        const beforeResize = await waitForDisplayedViewport(picture(first), fixture, 'first')
        await page.setViewportSize({ width: 1600, height: 840 })
        await expect.poll(() => fixture.viewport('first')).not.toEqual(beforeResize)
        const afterResize = await waitForDisplayedViewport(picture(first), fixture, 'first')
        expect(afterResize).not.toEqual(beforeResize)
        await expect.poll(() => bandAtTop(picture(first))).toBe(0)
        await page.setViewportSize(workspaceViewport)
        await expect.poll(() => fixture.viewport('first')).toEqual(beforeResize)
        expect(await waitForDisplayedViewport(picture(first), fixture, 'first')).toEqual(beforeResize)
        expect(fixture.churned()).toBe(false)
        const streams = sockets.filter((socket) => new URL(socket.url()).pathname === '/api/browser/stream')
        expect(streams).toHaveLength(2)
        const [firstTransport, secondTransport] = streams.map(observeMotionTransport)
        const scroll = async (image: Locator, view: FunctionalView, transport: typeof firstTransport, green = initialGreen) => {
          const stopCollecting = transport.collectImages()
          try {
            await scrollOnScreen(page, image, green, async (bands, start) => {
              const packets = stopCollecting().filter(({ time }) => time >= start)
              const { wheel, frames } = transport.sample([start, performance.timeOrigin + performance.now()])
              const sent = wheel.filter(({ time }) => time >= start)
              const received = frames.filter(({ time }) => time >= start)
              const nativeScrollEnd = fixture.scrollEnd(view) ?? null
              const incomingBands = await readWireBands(page, packets, green).catch(() => null)
              const name = `functional-${view}-scroll-diagnostics.json`
              const path = info.outputPath(name)
              await writeFile(path, JSON.stringify({
                bands, incomingBands, nativeScrollEnd,
                sent, sentDistance: sent.reduce((sum, { deltaY }) => sum + deltaY, 0),
                frames: received,
              }))
              await info.attach(name, { contentType: 'application/json', path })
            })
          } finally {
            stopCollecting()
          }
        }

        // The first wheel adds 180 child documents in the target renderer. Check the
        // decoded pixels in the displayed image, including intermediate positions.
        await scroll(picture(first), 'first', firstTransport)
        await expect.poll(fixture.churned).toBe(true)
        await address(first).fill(fixture.origin + '/slow')
        await address(first).press('Enter')
        await expect.poll(fixture.waiting).toBe(true)
        await scroll(picture(second), 'second', secondTransport)
        expect(fixture.waiting()).toBe(true)
        await capture(page, info, 'second-pane-during-navigation')
        const finalURL = fixture.origin + '/final?view=final'
        await address(first).fill(finalURL)
        await address(first).press('Enter')
        await expect(address(first)).toHaveValue(finalURL)
        await expect.poll(() => bandAtTop(picture(first), finalGreen)).toBe(0)
        expect(fixture.waiting()).toBe(true)
        fixture.finishNavigation()
        await scroll(picture(first), 'final', firstTransport, finalGreen)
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

test('compares sustained visible scrolling through Helmyard with direct Chromium', { tag: '@browser-motion' }, async ({ playwright }, info) => {
  const fixture = await startScrollSite()
  try {
    const coverage = process.env.HELMYARD_BROWSER_COVER_DIR
    const run = await makeRun(() => config(), coverage ? { GOCOVERDIR: coverage } : {})
    try {
      const { baseURL, env } = run.state
      const setup = await playwright.request.newContext({ storageState: run.storage })
      try {
        await prepareRuntime(setup, baseURL, env.HELMYARD_DATA_DIR)
      } finally {
        await setup.dispose()
      }
      const runtime = join(env.HELMYARD_DATA_DIR, 'browser', 'runtime', 'active')
      const executablePath = join(runtime, process.platform === 'darwin' ? 'Chromium.app/Contents/MacOS/Chromium' : 'chrome')
      const displayProbe = process.env.HELMYARD_X11_PROBE
      const externalDisplay = !!displayProbe
      const displayEnv = displayProbe ? { DISPLAY: process.env.DISPLAY, XAUTHORITY: process.env.XAUTHORITY } : {}
      if (displayProbe && (process.platform !== 'linux' || !/^:\d+$/.test(displayEnv.DISPLAY ?? '') ||
          displayEnv.XAUTHORITY !== join(dirname(displayProbe), 'xauthority'))) {
        throw new Error('Run the external display probe with test/browser/inspector/run-display.sh on Linux')
      }
      const launch = (args: string[] = []) => chromium.launch({
        executablePath, headless: !externalDisplay, args: ['--window-size=1520,964', ...args], env: {
          HOME: env.HOME, TMPDIR: env.TMPDIR, PATH: env.PATH, LANG: env.LANG, ...displayEnv,
        },
      })
      const viewer = await launch()
      const gpuParity = process.platform === 'linux' && process.env.HELMYARD_INSPECTOR_DIRECT_VULKAN === '1'
      const directBrowser = await launch(gpuParity ? ['--enable-gpu', '--use-angle=vulkan'] : [])
      try {
        const graphics = { direct: await browserGraphics(directBrowser), viewer: await browserGraphics(viewer) }
        const context = await viewer.newContext({ storageState: run.storage, viewport: { width: 1520, height: 864 } })
        for (const scenario of scenarios) {
          const runs = scenario === 'iframe-burst' ? 1 : 3
          const trials: MotionTrial[] = []
          const failures: { trial: number; error: string }[] = []
          for (let trial = 1; trial <= runs; trial++) {
            try {
              const result = await measureTrial(context, directBrowser, fixture, baseURL, scenario, trial, info)
              trials.push(result)
              console.log(scenario, trial, JSON.stringify({ direct: result.direct.metrics, streamed: result.streamed.metrics }))
              checkTrial(scenario, trial, result.direct.metrics, result.streamed.metrics)
            } catch (error) {
              failures.push({ trial, error: error instanceof Error ? error.message : String(error) })
            }
          }
          const complete = trials.length === runs
          const summary = trials.length ? summarizeTrials(trials) : undefined
          const name = scenario + '-scroll-motion.json'
          const path = info.outputPath(name)
          const observer = externalDisplay ? 'x11' : 'chromium-screencast'
          await writeFile(path, JSON.stringify({ graphics, observer, plannedTrials: runs, complete, trials, failures, summary }, null, 2))
          await info.attach(name, { path, contentType: 'application/json' })
          expect.soft(failures, scenario + ' all fixed paired trials completed').toEqual([])
          if (summary) {
            console.log(scenario, 'medians and worst', JSON.stringify(summary))
            if (complete) compareMotion(scenario, summary.median)
          }
        }
      } finally {
        await Promise.all([viewer.close(), directBrowser.close()])
      }
    } finally {
      await run.teardown()
    }
  } finally {
    await fixture.close()
  }
})

type MotionTrial = Awaited<ReturnType<typeof measureTrial>>

async function measureTrial(
  context: BrowserContext, directBrowser: Browser, fixture: Awaited<ReturnType<typeof startScrollSite>>,
  baseURL: string, scenario: MotionScenario, trial: number, info: TestInfo,
) {
  const page = await context.newPage()
  const sockets = observeBrowserSockets(page)
  let directContext: BrowserContext | undefined
  try {
    await page.bringToFront()
    const split = scenario !== 'ordinary'
    const durationScale = split ? 1 : 2
    const url = fixture.origin + '/measure?workload=' + scenario + '&'
    fixture.resetViewport('streamed')
    fixture.resetScrollEnds()
    fixture.resetChurn()
    const { first, second } = await openMotionViews(page, baseURL, fixture.origin, url + 'view=streamed', split)
    await expect.poll(() => sockets.length).toBe(second ? 2 : 1)
    const transport = observeMotionTransport(sockets[0])
    const image = picture(first)
    const { raster, viewport } = await getContentDimensions(image, fixture)
    directContext = await directBrowser.newContext({ viewport })
    const direct = await directContext.newPage()
    if (second) {
      const other = await directContext.newPage()
      void other.goto(fixture.origin + '/slow', { waitUntil: 'commit' }).catch(() => {})
      await expect.poll(fixture.waiting).toBe(true)
    }
    await direct.goto(url + 'view=direct')
    await expect.poll(() => direct.evaluate(() => ({ width: innerWidth, height: innerHeight }))).toEqual(viewport)
    const control = await measureMotion(direct, { x: 0, y: 0, ...viewport }, viewport.width, undefined, durationScale)
    let directChurn: Record<string, string> | undefined
    if (second) {
      expect(fixture.waiting()).toBe(true)
      await expect.poll(fixture.churned).toBe(true)
      directChurn = fixture.churnReport()
      fixture.finishNavigation()
    }
    const directScrollEnd = fixture.scrollEnd('direct')
    await directContext.close()
    directContext = undefined
    if (second) {
      fixture.resetChurn()
      await navigate(second, fixture.origin + '/slow', false)
      await expect.poll(fixture.waiting).toBe(true)
    }
    expect(fixture.viewport('streamed'), 'matched content viewport at stream start').toEqual(viewport)
    expect(await rasterSize(image), 'stable output raster at stream start').toEqual(raster)
    const rect = (await image.boundingBox())!
    const stopCollectingWireFrames = transport.collectImages()
    const streamed = await measureMotion(page, rect, viewport.width, image, durationScale).catch(async (error) => {
      await capture(page, info, scenario + '-trial-' + trial + '-scroll-capture-failure')
      throw error
    })
    const wireFrames = stopCollectingWireFrames()
    expect(fixture.viewport('streamed'), 'matched content viewport at stream end').toEqual(viewport)
    const finalRaster = await rasterSize(image)
    const streamedScrollEnd = fixture.scrollEnd('streamed')
    expect.soft(finalRaster, 'stable output raster at stream end').toEqual(raster)
    if (second) {
      expect(fixture.waiting()).toBe(true)
      await expect.poll(fixture.churned).toBe(true)
      assertFrameWorkload(scenario, directChurn, control.inputTimes[0])
      assertFrameWorkload(scenario, fixture.churnReport(), streamed.inputTimes[0])
    }
    // Decode diagnostic copies only after measured input and presentation.
    const wireRuler = await readWireRuler(page, encodedImages(wireFrames), viewport).catch(() => null)
    return {
      trial, viewport, raster: { start: raster, end: finalRaster }, direct: control, streamed,
      transport: { ...transport.sample(streamed.inputTimes), wireRuler },
      nativeScrollEnd: { direct: directScrollEnd, streamed: streamedScrollEnd },
      churn: second ? { direct: directChurn, streamed: fixture.churnReport() } : undefined,
    }
  } finally {
    fixture.finishNavigation()
    try {
      await closeMotionPanes(context, baseURL, sockets)
    } finally {
      await Promise.all([directContext?.close(), page.close()])
    }
  }
}

async function closeMotionPanes(context: BrowserContext, baseURL: string, sockets: ReturnType<typeof observeBrowserSockets>) {
  const streamPanes = new Set<string>()
  for (const socket of sockets) {
    const url = new URL(socket.url())
    const pane = url.searchParams.get('pane')
    if (pane && url.pathname.endsWith('/browser/stream')) streamPanes.add(pane)
  }
  // Closing a viewer alone leaves its native pane idle between trials.
  for (const pane of streamPanes) {
    const url = new URL('/api/browser/pane/close', baseURL)
    url.searchParams.set('pane', pane)
    const result = await context.request.post(url.href, { headers: { Origin: baseURL } })
    expect(result.ok(), 'release the native Browser pane before the next trial').toBe(true)
  }
}

async function getContentDimensions(image: Locator, fixture: Awaited<ReturnType<typeof startScrollSite>>) {
  const viewport = await waitForDisplayedViewport(image, fixture, 'streamed')
  const stage = await image.evaluate((canvas: HTMLCanvasElement) => ({
    width: canvas.parentElement!.clientWidth, height: canvas.parentElement!.clientHeight,
  }))
  expect(viewport.width).toBeGreaterThanOrEqual(480)
  expect(viewport.height).toBeGreaterThanOrEqual(480)
  expect(viewport.width).toBeLessThanOrEqual(stage.width + 2)
  expect(viewport.height).toBeLessThanOrEqual(stage.height + 2)
  return { raster: viewport, viewport }
}

async function waitForDisplayedViewport(image: Locator, fixture: Awaited<ReturnType<typeof startScrollSite>>, view: 'first' | 'streamed') {
  await expect(image).toBeInViewport()
  let matched: ReturnType<typeof fixture.viewport>
  // Chromium can report the new dimensions before the corresponding frame is painted.
  await expect.poll(async () => {
    const raster = await rasterSize(image)
    const viewport = fixture.viewport(view)
    if (viewport && raster.width === viewport.width && raster.height === viewport.height) {
      matched = viewport
      return undefined
    }
    return { viewport, raster }
  }, {
    message: 'wait for a decoded frame matching the native viewport',
  }).toBeUndefined()
  return matched!
}

async function browserGraphics(browser: Browser) {
  const session = await browser.newBrowserCDPSession()
  try {
    const { gpu } = await session.send('SystemInfo.getInfo')
    const compositing = String(gpu.featureStatus?.gpu_compositing ?? '')
    const renderer = String(gpu.auxAttributes?.glRenderer ?? '')
    const implementation = String(gpu.auxAttributes?.glImplementationParts ?? '') + ' ' + renderer
    return {
      compositing: compositing.startsWith('enabled') ? 'enabled'
        : compositing.startsWith('disabled') ? 'disabled' : 'unknown',
      acceleration: /swiftshader|llvmpipe|softpipe|software rasterizer/i.test(renderer) ? 'software'
        : renderer ? 'hardware' : 'unknown',
      backend: /vulkan/i.test(implementation) ? 'vulkan'
        : /metal/i.test(implementation) ? 'metal'
          : /opengl/i.test(implementation) ? 'opengl' : 'unknown',
    }
  } finally {
    await session.detach()
  }
}

async function openMotionViews(page: Page, baseURL: string, origin: string, url: string, split: boolean) {
  if (!split) {
    await page.goto(baseURL + '/browser')
    await approveAddress(page, url)
    return { first: page }
  }
  await page.goto(baseURL + '/')
  const first = await openBrowser(page, 0, url, false)
  const second = await openBrowser(page, 1, origin + '/scroll', true, 'right')
  const overview = page.locator('[data-pane][aria-label="Overview"]:visible').frameLocator('iframe')
  await overview.getByRole('button', { name: 'Close this pane' }).click()
  await expect(page.locator('[data-pane][aria-label="Overview"]:visible')).toHaveCount(0)
  return { first, second }
}

function observeMotionTransport(socket: ReturnType<typeof observeBrowserSockets>[number]) {
  const frames: { time: number; bytes: number }[] = []
  const wheel: { time: number; deltaY: number }[] = []
  const states: number[] = []
  let images: WireImage[] | undefined
  socket.on('framereceived', ({ payload }) => {
    const time = performance.timeOrigin + performance.now()
    if (Buffer.isBuffer(payload)) {
      frames.push({ time, bytes: payload.length })
      images?.push({ time, payload })
    } else if (JSON.parse(payload).kind === 'state') states.push(time)
  })
  socket.on('framesent', ({ payload }) => {
    if (typeof payload !== 'string') return
    const message = JSON.parse(payload)
    if (message.type === 'mouseWheel') wheel.push({
      time: performance.timeOrigin + performance.now(), deltaY: message.deltaY,
    })
  })
  return {
    collectImages() {
      const captured: WireImage[] = []
      images = captured
      return () => {
        images = undefined
        return captured
      }
    },
    sample(inputTimes: number[]) {
      const duringInput = (time: number) => time >= inputTimes[0] && time <= inputTimes.at(-1)!
      return {
        frames, wheel,
        framePackets: frames.filter(({ time }) => duringInput(time)).length,
        statePackets: states.filter(duringInput).length,
      }
    },
  }
}

function rasterSize(image: Locator) {
  return image.evaluate((canvas: HTMLCanvasElement) => ({ width: canvas.width, height: canvas.height }))
}

async function navigate(view: FrameLocator | Page, url: string, waitForCommit = true) {
  const box = address(view)
  await box.fill(url)
  await box.press('Enter')
  if (waitForCommit) await expect(box).toHaveValue(url)
}

function assertFrameWorkload(scenario: MotionScenario, report: Record<string, string> | undefined, inputStart: number) {
  expect(Number(report?.frames), scenario + ' frame documents appended').toBe(180)
  expect(Number(report?.batches), scenario + ' number of animation batches').toBe(scenario === 'iframe-churn' ? 45 : 1)
  if (scenario === 'iframe-churn') {
    const overlap = Math.min(Number(report?.finished), inputStart + 1000) -
      Math.max(Number(report?.onset), inputStart)
    expect(overlap, 'churn overlaps at least 350 ms of the down gesture').toBeGreaterThanOrEqual(350)
  }
}

type MotionMetrics = Awaited<ReturnType<typeof measureMotion>>['metrics']

// The iframe workloads exercise recovery on software-rendered runners, where
// either browser can lose frame time while building the same 180 documents.
const motionLimits = {
  ordinary: {
    direct: { first: 75, turn: 75, lag: 95, down: 90, gap: 45, stall: 75, up: 17, upGap: 55, upStall: 120 },
    streamed: { first: 110, turn: 110, lag: 150, down: 80, gap: 55, stall: 105, up: 17, upGap: 55, upStall: 120 },
    added: { first: 50, turn: 55, lag: 100, gap: 34, stall: 50, jump: 48, upGap: 34 },
    cadence: .75,
  },
  'iframe-churn': {
    direct: { first: 75, turn: 135, lag: 175, down: 22, gap: 85, stall: 125, up: 8, upGap: 135, upStall: 145 },
    streamed: { first: 125, turn: 250, lag: 310, down: 20, gap: 110, stall: 150, up: 5, upGap: 220, upStall: 250 },
    added: { first: 75, turn: 140, lag: 165, gap: 50, stall: 65, jump: 48, upGap: 140 },
    cadence: .70,
    reverse: { fixedRatio: .45, activeHz: 18, activeGap: 125, activeRatio: .65 },
  },
  'iframe-burst': {
    direct: { first: 95, turn: 230, lag: 540, down: 10, gap: 450, stall: 475, up: 4, upGap: 220, upStall: 240 },
    streamed: { first: 145, turn: 340, lag: 1000, down: 2, gap: 950, stall: 1000, up: 3, upGap: 320, upStall: 350 },
    added: { first: 105, turn: 135, lag: 520, gap: 650, stall: 650, jump: 216, upGap: 130 },
    cadence: .15,
    reverse: { fixedRatio: .60, activeHz: 14, activeGap: 185, activeRatio: .75 },
  },
} satisfies Record<MotionScenario, unknown>

function checkTrial(scenario: MotionScenario, trial: number, direct: MotionMetrics, streamed: MotionMetrics) {
  const limits = motionLimits[scenario]
  const subject = scenario + ' trial ' + trial
  const durationScale = scenario === 'ordinary' ? 2 : 1
  const burst = scenario === 'iframe-burst'
  checkMotionPath(subject + ' direct', direct, limits.direct, durationScale)
  checkMotionPath(subject + ' streamed', streamed, limits.streamed, durationScale, burst)
  if (burst) {
    if (direct.downFrames < limits.direct.down) {
      const description = 'Direct Chromium displayed ' + direct.downFrames + ' downward burst positions, below the reference target of ' + limits.direct.down + '.'
      test.info().annotations.push({ type: 'burst reference cadence', description })
      console.warn(description)
    }
    expect.soft(streamed.downFrames, subject + ' streamed downward visual positions').toBeGreaterThanOrEqual(limits.streamed.down)
  } else {
    expect.soft(direct.downFrames, subject + ' direct downward visual positions').toBeGreaterThanOrEqual(limits.direct.down)
  }
  expect.soft(streamed.downJumpPx, subject + ' added largest visible downward jump (px)')
    .toBeLessThanOrEqual(direct.downJumpPx + limits.added.jump)
}

function summarizeTrials(trials: MotionTrial[]) {
  const direct = trials.map((trial) => trial.direct.metrics)
  const streamed = trials.map((trial) => trial.streamed.metrics)
  const paired = trials.map(({ direct: { metrics: d }, streamed: { metrics: s } }) => ({
    firstMs: s.firstMs - d.firstMs,
    turnMs: s.turnMs - d.turnMs,
    landmarkP95Ms: s.landmarkP95Ms - d.landmarkP95Ms,
    landmarkMaxMs: s.landmarkMaxMs - d.landmarkMaxMs,
    downP95GapMs: s.downP95GapMs - d.downP95GapMs,
    upP95GapMs: s.upP95GapMs - d.upP95GapMs,
    upActiveP95GapMs: s.upActiveP95GapMs - d.upActiveP95GapMs,
    downMaxGapMs: s.downMaxGapMs - d.downMaxGapMs,
    downJumpPx: s.downJumpPx - d.downJumpPx,
    downCadenceRatio: s.downFrames / Math.max(1, d.downFrames),
    upCadenceRatio: s.upFrames / Math.max(1, d.upFrames),
    upActiveCadenceRatio: s.upActiveHz / Math.max(1, d.upActiveHz),
  }))
  function combine<T extends Record<string, number>>(records: T[], choose: (values: number[], key: string) => number): T {
    return Object.fromEntries(Object.keys(records[0]).map((key) => [key, choose(records.map((record) => record[key]), key)])) as T
  }
  const median = (values: number[]) => {
    const sorted = [...values].sort((a, b) => a - b)
    return (sorted[Math.floor((sorted.length - 1) / 2)] + sorted[Math.floor(sorted.length / 2)]) / 2
  }
  const durationScale = trials[0].direct.inputTimes.length / 90
  const worst = (values: number[], key: string) => worstValue(values, key, durationScale)
  return {
    median: { direct: combine(direct, median), streamed: combine(streamed, median), paired: combine(paired, median) },
    worst: { direct: combine(direct, worst), streamed: combine(streamed, worst), paired: combine(paired, worst) },
  }
}

function worstValue(values: number[], key: string, durationScale: number) {
  if (['compositorSamplesPerSecond', 'downFrames', 'upFrames', 'upActiveFrames', 'upActiveHz',
    'downCadenceRatio', 'upCadenceRatio', 'upActiveCadenceRatio'].includes(key)) return Math.min(...values)
  const target = ({ peakPx: 1440 * durationScale, finalPx: 720 * durationScale, turnPauseMs: 120 } as Record<string, number | undefined>)[key]
  if (target !== undefined) return values.reduce((worst, value) => Math.abs(value - target) > Math.abs(worst - target) ? value : worst)
  return Math.max(...values)
}

function compareMotion(scenario: MotionScenario, median: ReturnType<typeof summarizeTrials>['median']) {
  const limits = motionLimits[scenario]
  const { streamed, paired } = median
  const subject = scenario + ' median streamed'
  expect.soft(streamed.landmarkP95Ms, subject + ' sustained input-to-visible latency (ms)').toBeLessThanOrEqual(limits.streamed.lag)
  expect.soft(streamed.downFrames, subject + ' downward visual positions').toBeGreaterThanOrEqual(limits.streamed.down)
  expect.soft(streamed.downP95GapMs, subject + ' down p95 motion gap (ms)').toBeLessThanOrEqual(limits.streamed.gap)
  const added = scenario + ' median paired added '
  expect.soft(paired.firstMs, added + 'first visible input latency (ms)').toBeLessThanOrEqual(limits.added.first)
  expect.soft(paired.turnMs, added + 'first visible reverse input latency (ms)').toBeLessThanOrEqual(limits.added.turn)
  // A sparse reference must not lower the product's minimum paired cadence.
  const downCadenceRatio = scenario === 'iframe-burst'
    ? Math.min(paired.downCadenceRatio, streamed.downFrames / limits.direct.down)
    : paired.downCadenceRatio
  expect.soft(downCadenceRatio, scenario + ' median paired down cadence ratio').toBeGreaterThanOrEqual(limits.cadence)
  if (scenario === 'ordinary') {
    expect.soft(streamed.upActiveHz, subject + ' active reverse rate (Hz)').toBeGreaterThanOrEqual(32)
    expect.soft(streamed.upActiveP95GapMs, subject + ' active reverse p95 gap (ms)').toBeLessThanOrEqual(55)
    expect.soft(paired.upActiveCadenceRatio, scenario + ' median paired active reverse cadence ratio').toBeGreaterThanOrEqual(.75)
    expect.soft(paired.upActiveP95GapMs, added + 'active reverse p95 gap (ms)').toBeLessThanOrEqual(34)
  } else {
    const { reverse } = motionLimits[scenario]
    expect.soft(streamed.upFrames, subject + ' upward visual positions').toBeGreaterThanOrEqual(limits.streamed.up)
    expect.soft(streamed.upP95GapMs, subject + ' up p95 motion gap (ms)').toBeLessThanOrEqual(limits.streamed.upGap)
    expect.soft(paired.upCadenceRatio, scenario + ' median paired up cadence ratio').toBeGreaterThanOrEqual(reverse.fixedRatio)
    expect.soft(paired.upP95GapMs, added + 'p95 upward motion gap (ms)').toBeLessThanOrEqual(limits.added.upGap)
    expect.soft(streamed.upActiveHz, subject + ' active reverse rate (Hz)').toBeGreaterThanOrEqual(reverse.activeHz)
    expect.soft(streamed.upActiveP95GapMs, subject + ' active reverse p95 gap (ms)').toBeLessThanOrEqual(reverse.activeGap)
    expect.soft(paired.upActiveCadenceRatio, scenario + ' median paired active reverse cadence ratio').toBeGreaterThanOrEqual(reverse.activeRatio)
  }
  expect.soft(paired.landmarkP95Ms, added + 'p95 sustained input-to-visible latency (ms)').toBeLessThanOrEqual(limits.added.lag)
  expect.soft(paired.downP95GapMs, added + 'p95 downward motion gap (ms)').toBeLessThanOrEqual(limits.added.gap)
  expect.soft(paired.downMaxGapMs, added + 'worst downward motion gap (ms)').toBeLessThanOrEqual(limits.added.stall)
}

function checkMotionPath(subject: string, metrics: MotionMetrics, limit: typeof motionLimits.ordinary.direct, durationScale: number, checkCadence = true) {
  expect.soft(metrics.firstMs, subject + ' first visible motion (ms)').toBeLessThanOrEqual(limit.first)
  expect.soft(metrics.turnMs, subject + ' first visible reverse cannot precede the reverse input').toBeGreaterThanOrEqual(0)
  expect.soft(metrics.turnMs, subject + ' first visible reverse (ms)').toBeLessThanOrEqual(limit.turn)
  if (checkCadence) {
    expect.soft(metrics.landmarkP95Ms, subject + ' sustained input-to-visible latency (ms)').toBeLessThanOrEqual(limit.lag)
    expect.soft(metrics.upFrames, subject + ' upward visual positions').toBeGreaterThanOrEqual(limit.up * durationScale)
    expect.soft(metrics.downP95GapMs, subject + ' down p95 motion gap (ms)').toBeLessThanOrEqual(limit.gap)
    expect.soft(metrics.upP95GapMs, subject + ' up p95 motion gap (ms)').toBeLessThanOrEqual(limit.upGap)
  }
  expect.soft(metrics.downMaxGapMs, subject + ' worst down motion gap (ms)').toBeLessThanOrEqual(limit.stall)
  expect.soft(metrics.upMaxGapMs, subject + ' worst up motion gap (ms)').toBeLessThanOrEqual(limit.upStall)
  expect.soft(metrics.downWrongWay, subject + ' forward direction').toBe(0)
  expect.soft(metrics.upWrongWay, subject + ' reverse direction').toBe(0)
  expect.soft(metrics.peakPx, subject + ' down distance at the turn (px)').toBe(1440 * durationScale)
  expect.soft(metrics.finalPx, subject + ' net distance after the reverse gesture (px)').toBe(720 * durationScale)
  expect.soft(metrics.settleMs, subject + ' final visible position after last input (ms)').toBeLessThanOrEqual(motionSettleBudgetMs)
  expect.soft(metrics.inputSpanMs, subject + ' paced input span (ms)').toBeLessThanOrEqual(1600 + (durationScale - 1) * 1500)
  expect.soft(metrics.inputP95GapMs, subject + ' p95 input timer gap (ms)').toBeLessThanOrEqual(24)
  expect.soft(metrics.inputMaxGapMs, subject + ' maximum input timer gap (ms)').toBeLessThanOrEqual(42)
}

async function capture(page: Page, info: TestInfo, name: string) {
  const path = info.outputPath(name + '.png')
  await page.screenshot({ path })
  await info.attach(name, { path, contentType: 'image/png' })
}

async function openBrowser(page: Page, index: number, url: string, checkBand = true, direction: 'down' | 'right' = 'down') {
  if (index === 0) {
    await page.getByRole('complementary', { name: 'Sidebar' }).getByRole('button', { name: 'Split this view' }).click()
    await page.getByRole('menuitem', { name: 'Split right' }).click()
  } else {
    const first = pane(page, 0)
    await first.getByRole('button', { name: 'Split', exact: true }).click()
    if (direction === 'down') await first.getByRole('menuitemradio', { name: 'Below' }).click()
    await first.getByRole('menuitem', { name: 'Choose what goes there…' }).click()
  }
  await picker(page).fill('Browser')
  await page.getByRole('option', { name: 'Browser', exact: true }).click()
  const view = pane(page, index)
  await approveAddress(view, url)
  if (checkBand) await expect.poll(() => bandAtTop(picture(view))).toBe(0)
  return view
}

async function approveAddress(view: FrameLocator | Page, url: string) {
  const box = address(view)
  await expect(box).toBeEditable()
  await box.fill(url)
  await box.press('Enter')
  await view.getByRole('button', { name: 'Allow and open' }).click()
  await expect(box).toHaveValue(url)
}

async function scrollOnScreen(
  page: Page,
  image: Locator,
  green: number,
  attachFailure: (bands: { time: number; band: number }[], start: number) => Promise<void>,
) {
  const start = performance.timeOrigin + performance.now()
  const observer = await image.evaluateHandle((frame: HTMLCanvasElement) => {
    const pixelCanvas = document.createElement('canvas')
    pixelCanvas.width = pixelCanvas.height = 1
    const context = pixelCanvas.getContext('2d', { willReadFrequently: true })!
    type Paint = { time: number; pixel: number[] }
    const paints: Paint[] = []
    let next: ((paint: Paint) => void) | undefined
    let tick = requestAnimationFrame(read)
    function read() {
      const time = performance.timeOrigin + performance.now()
      let pixel: number[] = []
      if (frame.width >= 120 && frame.height > 20) {
        context.drawImage(frame, 110, 20, 1, 1, 0, 0, 1, 1)
        pixel = Array.from(context.getImageData(0, 0, 1, 1).data)
      }
      const paint = { time, pixel }
      paints.push(paint)
      next?.(paint)
      next = undefined
      tick = requestAnimationFrame(read)
    }
    return {
      nextPaint: () => new Promise<Paint>((resolve) => { next = resolve }),
      reset: () => { paints.length = 0 },
      stop: () => {
        cancelAnimationFrame(tick)
        return paints
      },
    }
  })
  const sample = async () => bandFromPixel((await observer.evaluate((view) => view.nextPaint())).pixel, green)
  const stop = async () => {
    const paints = await observer.evaluate((view) => view.stop())
    return paints.map(({ time, pixel }) => ({ time, band: bandFromPixel(pixel, green) }))
  }
  try {
    await expect.poll(sample).toBe(0)
    await image.hover()
    await observer.evaluate((view) => view.reset())
    for (let step = 1; step <= 8; step++) {
      await page.mouse.wheel(0, bandHeight)
      for (let tick = 0; tick < 4; tick++) {
        await sample()
      }
    }
    await expect.poll(sample).toBe(8)
    const bands = await stop()
    const final = bands.findIndex(({ band }) => band === 8)
    const intermediate = [...new Set(bands.slice(0, final).map(({ band }) => band).filter((band) => band > 0 && band < 8))]
    expect(intermediate, 'visible intermediate scroll positions').toEqual([...intermediate].sort((a, b) => a - b))
    expect(intermediate.length, 'visible intermediate scroll positions').toBeGreaterThanOrEqual(3)
  } catch (error) {
    try {
      await attachFailure(await stop(), start)
    } catch {
      console.warn('Could not save functional scroll diagnostics')
    }
    throw error
  } finally {
    await observer.dispose()
  }
}

function encodedImages(images: WireImage[]) {
  return images.map(({ time, payload }) => ({ time, data: payload.toString('base64') }))
}

function bandFromPixel(pixel: number[], expectedGreen: number) {
  const [red, green, blue] = pixel
  // Allow JPEG loss, but reject the blank page and Chrome error pages.
  if (pixel.length < 3 || Math.abs(green - expectedGreen) > 5 || Math.abs(blue - 180) > 5) return -1
  return Math.max(0, Math.round((red - 24) / 5))
}

async function readWireBands(page: Page, frames: WireImage[], expectedGreen: number) {
  const pixels = await page.evaluate(async (packets) => {
    const canvas = document.createElement('canvas')
    canvas.width = canvas.height = 1
    const ctx = canvas.getContext('2d', { willReadFrequently: true })!
    const samples: { time: number; pixel: number[] }[] = []
    for (const { time, data } of packets) {
      const frame = new Image()
      frame.src = 'data:image/jpeg;base64,' + data
      const decoded = await frame.decode().then(() => true, () => false)
      let pixel: number[] = []
      if (decoded && frame.width >= 120 && frame.height > 20) {
        ctx.drawImage(frame, 110, 20, 1, 1, 0, 0, 1, 1)
        pixel = Array.from(ctx.getImageData(0, 0, 1, 1).data)
      }
      samples.push({ time, pixel })
    }
    return samples
  }, encodedImages(frames))
  return pixels.map(({ time, pixel }) => ({ time, band: bandFromPixel(pixel, expectedGreen) }))
}

async function bandAtTop(image: Locator, expectedGreen = initialGreen) {
  const pixel = await image.evaluate(async (frame: HTMLCanvasElement) => {
    await new Promise((paint) => requestAnimationFrame(paint))
    if (frame.width < 120) return []
    const canvas = document.createElement('canvas')
    canvas.width = canvas.height = 1
    const ctx = canvas.getContext('2d')!
    ctx.drawImage(frame, 110, 20, 1, 1, 0, 0, 1, 1)
    return Array.from(ctx.getImageData(0, 0, 1, 1).data)
  })
  return bandFromPixel(pixel, expectedGreen)
}

async function startScrollSite() {
  let churnReport: Record<string, string> | undefined
  const viewports = new Map<string, { width: number; height: number }>()
  const scrollEnds = new Map<string, { position: number; count: number; time: number }>()
  let delayed: (() => void) | undefined
  const finishNavigation = () => {
    delayed?.()
    delayed = undefined
  }
  const server = createServer((request, response) => {
    const url = new URL(request.url ?? '/', 'http://localhost')
    if (url.pathname === '/viewport') {
      viewports.set(url.searchParams.get('view') ?? '', {
        width: Number(url.searchParams.get('width')),
        height: Number(url.searchParams.get('height')),
      })
      return response.writeHead(204).end()
    }
    if (url.pathname === '/scroll-end') {
      scrollEnds.set(url.searchParams.get('view') ?? '', {
        position: Number(url.searchParams.get('position')),
        count: Number(url.searchParams.get('count')),
        time: Number(url.searchParams.get('time')),
      })
      return response.writeHead(204).end()
    }
    if (url.pathname === '/churned') {
      churnReport = Object.fromEntries(url.searchParams)
      return response.writeHead(204).end()
    }
    const green = url.pathname === '/final' ? finalGreen : initialGreen
    const burst = url.searchParams.get('frames') === '180' || url.searchParams.get('workload') === 'iframe-burst'
    const batched = url.searchParams.get('workload') === 'iframe-churn'
    const bands = Array.from({ length: bandCount }, (_, i) =>
      `<div style="height:${bandHeight}px;background:rgb(${24 + i * 5},${green},180)">Band ${i}</div>`).join('')
    response.setHeader('Content-Type', 'text/html')
    const script = burst || batched ? frameWorkload(batched ? 4 : 180) : ''
    const view = url.searchParams.get('view') === 'streamed' ? 'streamed' : 'direct'
    const functionalView = functionalViews.find((view) => view === url.searchParams.get('view'))
    const content = url.pathname === '/measure'
      ? scrollArticle(url.searchParams.get('workload') === 'ordinary' ? 48 : 24) + viewportReporter(view)
      : bands + (functionalView ? viewportReporter(functionalView) : '')
    const body = `<!doctype html><title>Scroll fixture</title><body style="margin:0">${content}${script}`
    if (url.pathname === '/slow') delayed = () => { response.end(body) }
    else response.end(body)
  })
  server.listen(0, '127.0.0.1')
  await once(server, 'listening')
  const { port } = server.address() as AddressInfo
  return {
    origin: `http://127.0.0.1:${port}`,
    viewport: (view: string) => viewports.get(view),
    scrollEnd: (view: string) => scrollEnds.get(view),
    resetScrollEnds: () => { scrollEnds.clear() },
    resetViewport: (view: string) => { viewports.delete(view) },
    churned: () => churnReport !== undefined,
    churnReport: () => churnReport,
    resetChurn: () => { churnReport = undefined },
    waiting: () => !!delayed,
    finishNavigation,
    close: () => {
      finishNavigation()
      return new Promise<void>((done, reject) => server.close((error) => error ? reject(error) : done()))
    },
  }
}

// Each row identifies its vertical position through dark and light cells. The same
// pattern is read from the compositor output in direct and Helmyard measurements.
function scrollRuler() {
  return Array.from({ length: 384 }, (_, index) => {
    const bits = Array.from({ length: 10 }, (_, bit) =>
      `<i style="width:16px;background:${(index + 512) & (1 << bit) ? '#eee' : '#111'}"></i>`).join('')
    return `<div style="display:flex;height:12px">${bits}</div>`
  }).join('')
}

function scrollArticle(cardCount: number) {
  const subjects = ['First observations', 'Sketching a route', 'Reading the map', 'Checking the landmarks']
  const cards = Array.from({ length: cardCount }, (_, i) => `
    <article>
      <div class="illustration" style="--hue:${i * 53 % 360}"></div>
      <section><h2>${subjects[i % subjects.length]}</h2>
        <p>The field notes follow paths near the shore, with junctions marked on the printed guide.
        The route starts beside the old station and turns inland beyond the footbridge.</p></section>
    </article>`).join('')
  return `<style>
    body { color:#183146; background:#eff4f6; font:15px system-ui,sans-serif }
    aside { position:absolute; inset:0 auto auto 0; width:160px }
    main { margin-left:177px; padding:16px 12px 16px 0 }
    h1 { font-size:26px; margin:0 0 16px }
    h2 { font-size:17px; margin:0 }
    p { line-height:1.45; margin:8px 0 0 }
    article { display:grid; grid-template-columns:minmax(70px, 28%) auto; gap:12px; margin-bottom:12px;
      padding:11px; background:white; border:1px solid #d9e4e9; border-radius:8px; }
    .illustration { border-radius:5px; background:
      repeating-linear-gradient(115deg, transparent 0 7px, #ffffff30 8px 9px),
      radial-gradient(circle at 28% 35%, hsl(var(--hue) 82% 76%) 0 16%, transparent 18%),
      linear-gradient(145deg, hsl(var(--hue) 62% 31%), hsl(var(--hue) 58% 63%) 65%, #eaffe9); }
    </style><aside aria-hidden="true">${scrollRuler()}</aside><main><h1>Notes from the coastal route</h1>${cards}</main>`
}

function frameWorkload(batchSize: number) {
  return `<script>
    addEventListener('scroll', () => {
      const start = performance.now();
      const onset = performance.timeOrigin + start;
      const visibility = document.visibilityState;
      const focused = document.hasFocus();
      let frames = 0;
      let batches = 0;
      let appendMs = 0;
      const appendBatch = () => {
        const batchStart = performance.now();
        const end = Math.min(frames + ${batchSize}, 180);
        for (; frames < end; frames++) {
          const frame = document.createElement('iframe');
          frame.srcdoc = '<p>Frame fixture</p>';
          document.body.append(frame);
        }
        appendMs += performance.now() - batchStart;
        batches++;
        if (frames < 180) {
          requestAnimationFrame(appendBatch);
          return;
        }
        const finished = performance.timeOrigin + performance.now();
        requestAnimationFrame(() => {
          const report = new URLSearchParams({
            onset, finished, frames, batches, appendMs, nextFrameMs: performance.now() - start, visibility, focused,
            width: innerWidth, height: innerHeight,
          });
          fetch('/churned?' + report);
        });
      };
      appendBatch();
    }, { once: true });
  </script>`
}

function viewportReporter(view: 'streamed' | 'direct' | FunctionalView) {
  return `<script>
    const reportViewport = () => fetch('/viewport?' + new URLSearchParams({
      view: '${view}', width: innerWidth, height: innerHeight,
    }));
    addEventListener('resize', reportViewport);
    reportViewport();
  </script>${scrollEndReporter(view)}`
}

function scrollEndReporter(view: 'streamed' | 'direct' | FunctionalView) {
  return `<script>
    let scrollEndCount = 0;
    let sendScrollEnd;
    addEventListener('scrollend', () => {
      const report = new URLSearchParams({
        view: '${view}', position: scrollY, count: ++scrollEndCount,
        time: performance.timeOrigin + performance.now(),
      });
      clearTimeout(sendScrollEnd);
      sendScrollEnd = setTimeout(() => fetch('/scroll-end?' + report), 40);
    });
  </script>`
}
