import { readFile } from 'node:fs/promises'
import { availableParallelism } from 'node:os'
import { setTimeout as delay } from 'node:timers/promises'
import { expect, type CDPSession, type Locator, type Page } from '../../../web/node_modules/@playwright/test/index.mjs'

type Box = { x: number; y: number; width: number; height: number }
type Geometry = Box & { time: number }
type WheelProbe = {
  time: number; deltaY: number; width: number; height: number; inside: boolean;
}
type Frame = { time: number; data: string }
type Sample = { time: number; position: number }
const tickMs = 1000 / 60
const delta = 24
const turnPauseMs = 120
export const motionSettleBudgetMs = 260

export async function measureMotion(page: Page, box: Box, screenWidth: number, canvas?: Locator, durationScale = 1) {
  const turnAt = 60 * durationScale
  await page.bringToFront()
  const cursor = { x: Math.round(box.x + box.width / 2), y: Math.round(box.y + box.height / 2) }
  await page.mouse.move(cursor.x, cursor.y)
  if (canvas) await startCanvasProbe(canvas, box)
  const cdp = await page.context().newCDPSession(page)
  const frames: Frame[] = []
  let firstFrame!: () => void
  const ready = new Promise<void>((resolve) => { firstFrame = resolve })
  cdp.on('Page.screencastFrame', ({ data, metadata, sessionId }) => {
    void cdp.send('Page.screencastFrameAck', { sessionId }).catch(() => {})
    if (metadata.timestamp !== undefined) frames.push({ time: metadata.timestamp * 1000, data })
    firstFrame()
  })
  try {
    let initial: Sample | undefined
    await expect.poll(async () => {
      const image = await page.screenshot({ type: 'jpeg', quality: 80 })
      const [sample] = await readPixels(page, [{ time: Date.now(), data: image.toString('base64') }], box, screenWidth)
      initial = sample
      return initial?.position
    }, { timeout: 5_000 }).toBe(12)
    await cdp.send('Page.startScreencast', {
      format: 'jpeg', quality: 80, maxWidth: 1100, maxHeight: 850, everyNthFrame: 1,
    })
    await Promise.race([ready, delay(2_000).then(() => { throw new Error('No initial compositor frame') })])
    const pressureBefore = await readCPUPressure()
    const { inputTimes, inputStart } = await sendGesture(cdp, cursor, turnAt)
    // Keep observing through the settling budget after the last input.
    await delay(motionSettleBudgetMs)
    await cdp.send('Page.stopScreencast')
    const pressureAfter = await readCPUPressure()
    const probe = canvas ? await stopCanvasProbe(canvas) : undefined
    const samples = await readPixels(page, frames, box, screenWidth, probe?.geometry)
    samples.push(initial!)
    samples.sort((a, b) => a.time - b.time)
    return {
      metrics: summarize(samples, inputTimes, turnAt), samples, inputTimes, wheel: probe?.wheel, geometry: probe?.geometry,
      host: {
        availableParallelism: availableParallelism(),
        cpuPressureDeltaUs: pressureBefore === undefined || pressureAfter === undefined ? null : pressureAfter - pressureBefore,
        inputScheduleDelayMs: inputTimes.map((time, i) => time - inputStart - inputOffset(i, turnAt)),
      },
    }
  } finally {
    await cdp.detach()
  }
}

async function readCPUPressure() {
  // Linux host-wide CPU time in which at least one runnable task was delayed.
  const result = await readFile('/proc/pressure/cpu', 'utf8').catch(() => '')
  const match = result.match(/^some .* total=(\d+)$/m)
  return match ? Number(match[1]) : undefined
}

function inputOffset(index: number, turnAt: number) {
  return index * tickMs + (index < turnAt ? 0 : turnPauseMs)
}

type CanvasProbe = { geometry: Geometry[]; wheel: WheelProbe[]; close: () => void }
type ObservedCanvas = HTMLCanvasElement & { motionProbe?: CanvasProbe }

async function startCanvasProbe(canvas: Locator, box: Box) {
  await canvas.evaluate((frame: ObservedCanvas, box) => {
    const stage = frame.parentElement!
    let rect = frame.getBoundingClientRect()
    const shift = { x: box.x - rect.x, y: box.y - rect.y }
    const now = () => performance.timeOrigin + performance.now()
    const geometry: Geometry[] = [{ ...box, time: now() }]
    const wheel: WheelProbe[] = []
    const onWheel = (event: WheelEvent) => {
      const time = now()
      wheel.push({
        time, deltaY: event.deltaY,
        width: frame.width, height: frame.height,
        inside: event.clientX >= rect.left && event.clientX < rect.right &&
          event.clientY >= rect.top && event.clientY < rect.bottom,
      })
    }
    const observer = new ResizeObserver(() => {
      rect = frame.getBoundingClientRect()
      const { x, y, width, height } = rect
      if (width > 0 && height > 0) geometry.push({ x: x + shift.x, y: y + shift.y, width, height, time: now() })
    })
    observer.observe(frame)
    stage.addEventListener('wheel', onWheel, { capture: true, passive: true })
    frame.motionProbe = {
      geometry, wheel, close: () => {
        observer.disconnect()
        stage.removeEventListener('wheel', onWheel, true)
      },
    }
  }, box)
}

function stopCanvasProbe(canvas: Locator) {
  return canvas.evaluate((frame: ObservedCanvas) => {
    const probe = frame.motionProbe!
    probe.close()
    delete frame.motionProbe
    return { geometry: probe.geometry, wheel: probe.wheel }
  })
}

async function sendGesture(cdp: CDPSession, cursor: { x: number; y: number }, turnAt: number) {
  const inputs = Array.from({ length: turnAt * 1.5 }, (_, i) => i < turnAt ? delta : -delta)
  const times: number[] = []
  const messages: Promise<{ error: unknown } | undefined>[] = []
  const start = performance.now()
  for (const [i, deltaY] of inputs.entries()) {
    // Allow the turning point to appear on screen before sending opposite input.
    const offset = inputOffset(i, turnAt)
    const wait = start + offset - performance.now()
    if (wait > 0) await delay(wait)
    const timestamp = performance.timeOrigin + performance.now()
    times.push(timestamp)
    messages.push(cdp.send('Input.dispatchMouseEvent', {
      type: 'mouseWheel', ...cursor, deltaX: 0, deltaY, timestamp: timestamp / 1000,
    }).then(() => undefined, (error: unknown) => ({ error })))
  }
  const failure = (await Promise.all(messages)).find((result) => result !== undefined)
  if (failure) throw failure.error
  return { inputTimes: times, inputStart: performance.timeOrigin + start }
}

export async function readWireRuler(page: Page, frames: Frame[], viewport: { width: number; height: number }) {
  return readPixels(page, frames, { x: 0, y: 0, ...viewport }, viewport.width, [], viewport.width)
}

async function readPixels(
  page: Page, frames: Frame[], box: Box, screenWidth: number, geometry: Geometry[] = [], nativeWidth?: number,
): Promise<Sample[]> {
  return page.evaluate(async ({ frames, box, screenWidth, geometry, nativeWidth }) => {
    const canvas = document.createElement('canvas')
    const ctx = canvas.getContext('2d', { willReadFrequently: true })!
    const samples = []
    for (const frame of frames) {
      const image = new Image()
      image.src = 'data:image/jpeg;base64,' + frame.data
      await image.decode()
      const positioned = geometry.filter((point) => point.time <= frame.time).at(-1) ?? box
      const frameScale = image.width / (nativeWidth ?? window.innerWidth)
      const rulerScale = positioned.width / screenWidth * frameScale
      const width = Math.round(160 * rulerScale)
      canvas.width = width
      canvas.height = 1
      ctx.drawImage(image, Math.round(positioned.x * frameScale), Math.round(positioned.y * frameScale + 18 * rulerScale),
        width, 1, 0, 0, width, 1)
      const data = ctx.getImageData(0, 0, width, 1).data
      const binary = Array.from({ length: 10 }, (_, bit) => data[Math.floor((16 * bit + 8) * rulerScale) * 4])
      if (binary.some((red) => red > 80 && red < 175)) continue
      const row = binary.reduce((value, red, bit) => value | (Number(red > 175) << bit), 0) - 512
      if (row < 0 || row >= 384) continue
      samples.push({ time: frame.time, position: row * 12 })
    }
    return samples
  }, { frames, box, screenWidth, geometry, nativeWidth })
}

function summarize(samples: Sample[], inputsAt: number[], turnAt: number) {
  const start = inputsAt[0]
  const endDown = inputsAt[turnAt - 1] + tickMs
  const reversal = inputsAt[turnAt]
  const last = inputsAt.at(-1)!
  const initial = samples.filter((frame) => frame.time < start).at(-1)
  expect(initial?.position, 'stationary visual ruler before the first input').toBe(12)
  const motion = samples.filter((frame, i) => frame.time >= start && frame.position !== samples[i - 1]?.position)
  const down = motion.filter((frame) => frame.time <= endDown)
  const rising = motion.filter((frame, i) => frame.position > (motion[i - 1] ?? initial!).position)
  const falling = motion.filter((frame, i) => frame.position < (motion[i - 1] ?? initial!).position)
  const up = falling.filter((frame) => frame.time >= reversal && frame.time <= last)
  const round = (value: number) => Math.round(value * 10) / 10
  const points = [initial!, ...motion]
  const peak = Math.max(...points.map((frame) => frame.position))
  const peakAt = points.findIndex((frame) => frame.position === peak)
  const reverseMotion = points.slice(peakAt + 1)
  const firstReverse = reverseMotion[0]
  const reverseGaps = reverseMotion.slice(1).map((frame, i) => frame.time - reverseMotion[i].time)
  const reverseDuration = reverseGaps.reduce((duration, gap) => duration + gap, 0)
  const target = inputsAt.map((time, i) => ({
    time,
    down: i < turnAt,
    distance: (i < turnAt ? i + 1 : (2 * turnAt - i - 1)) * delta,
  // Exclude the reversal and the final endpoints. Landing exactly is measured
  // separately from lag at intermediate texture positions.
  })).filter((_, i) => (i + 1) % 5 === 0 && i + 1 !== turnAt && i + 1 !== inputsAt.length)
  const lag = target.map(({ time, down, distance }) => {
    const position = initial!.position + distance
    const visible = (down ? rising : falling).find((frame) => frame.time >= time &&
      (down ? frame.position >= position : frame.position <= position))
    return (visible?.time ?? last + motionSettleBudgetMs) - time
  })
  const arrivals = framesPerSecond(samples, start, last)
  const downGaps = gapsAmong(start, down.map((frame) => frame.time), endDown)
  const upGaps = gapsAmong(reversal, up.map((frame) => frame.time), last)
  const inputGaps = inputsAt.slice(1).flatMap((time, i) => i === turnAt - 1 ? [] : [time - inputsAt[i]])
  return {
    compositorSamplesPerSecond: round(arrivals),
    firstMs: round((motion[0]?.time ?? last + motionSettleBudgetMs) - start),
    landmarkP95Ms: round(p95(lag)),
    landmarkMaxMs: round(Math.max(...lag)),
    downFrames: down.length,
    upFrames: up.length,
    upActiveFrames: reverseMotion.length,
    upActiveHz: reverseDuration > 0 ? round(reverseGaps.length * 1000 / reverseDuration) : 0,
    upActiveP95GapMs: reverseGaps.length ? round(p95(reverseGaps)) : motionSettleBudgetMs,
    downP95GapMs: round(p95(downGaps)),
    upP95GapMs: round(p95(upGaps)),
    downMaxGapMs: round(Math.max(...downGaps)),
    upMaxGapMs: round(Math.max(...upGaps)),
    peakPx: peak - initial!.position,
    finalPx: points.at(-1)!.position - initial!.position,
    settleMs: round(Math.max(0, points.at(-1)!.time - last)),
    lateForwardMs: round(Math.max(0, points[peakAt].time - reversal)),
    turnMs: round((firstReverse?.time ?? last + motionSettleBudgetMs) - reversal),
    downWrongWay: points.slice(1, peakAt + 1).filter((frame, i) => frame.position < points[i].position).length,
    upWrongWay: points.slice(peakAt + 1).filter((frame, i) => frame.position > points[peakAt + i].position).length,
    inputSpanMs: round(last - start - turnPauseMs),
    turnPauseMs: round(reversal - endDown),
    inputP95GapMs: round(p95(inputGaps)),
    inputMaxGapMs: round(Math.max(...inputGaps)),
    downJumpPx: Math.max(0, ...down.map((frame, i) => frame.position - (down[i - 1] ?? initial!).position)),
  }
}

function gapsAmong(start: number, times: number[], end: number) {
  const points = [start, ...times]
  return [...times, end].map((time, i) => time - points[i])
}

function p95(values: number[]) {
  return [...values].sort((a, b) => a - b)[Math.ceil(values.length * .95) - 1]
}

function framesPerSecond(samples: Sample[], start: number, end: number) {
  return samples.filter((sample) => sample.time >= start && sample.time <= end).length * 1000 / (end - start)
}
