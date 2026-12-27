import { chromium, devices, expect, test, type Browser, type BrowserContext, type Page } from '@playwright/test'
import * as fs from 'node:fs'
import { showTerminal } from '../e2e/helpers'
import { code, makeWorld } from './world'

const OUT = '/out'
// Small windows at two pixels a point: a README is often read on a phone, where it is about 390 points wide.
const DESKTOP = { viewport: { width: 780, height: 1200 }, deviceScaleFactor: 2 }
// With the caption of 70 points this is the shape of the clip: 390 by 690.
const PHONE = { viewport: { width: 390, height: 620 }, deviceScaleFactor: 2, userAgent: devices['iPhone 13'].userAgent, isMobile: true, hasTouch: true }

type World = Awaited<ReturnType<typeof makeWorld>>

const pause = (ms: number) => new Promise((done) => setTimeout(done, ms))

/** A browser that is logged in, in the dark theme. */
async function visitor(browser: Browser, world: World, options: Parameters<Browser['newContext']>[0], kept: Record<string, string> = {}) {
  const context = await browser.newContext({ ...options, colorScheme: 'dark', serviceWorkers: 'block' })
  await context.addInitScript((kept) => Object.entries(kept).forEach(([key, value]) => localStorage.setItem(key, value)), { 'vite-ui-theme': 'dark', ...kept })
  // The home page tells the load of the machine that runs it. These pictures show an invented one.
  await context.addInitScript(() => {
    const real = window.fetch.bind(window)
    window.fetch = async (input, init) => {
      const answer = await real(input, init)
      const url = input instanceof Request ? input.url : String(input)
      if (!url.endsWith('/api/home') || !answer.ok) return answer
      const home = await answer.json()
      const GB = 2 ** 30
      if (home.host) home.host = { ...home.host, load: [1.4, 1.2, 1.1], cpus: 8, memory_used: 6 * GB, memory_total: 16 * GB, disk_used: 120 * GB, disk_total: 500 * GB }
      return new Response(JSON.stringify(home), { status: answer.status, headers: { 'Content-Type': 'application/json' } })
    }
  })
  // A thing that is not found says so, long before the whole test gives up.
  context.setDefaultTimeout(20_000)
  const page = await context.newPage()
  await page.goto(`${world.state.baseURL}/login#code=${world.login().code}`)
  await page.getByRole('button', { name: 'Log in' }).click()
  await expect(page.getByRole('heading', { level: 1, name: 'Sessions' })).toBeAttached()
  // A phone's browser is offered to install the app, which would hide part of the page.
  if (options?.isMobile) await page.getByRole('button', { name: 'Not now' }).click()
  return { context, page }
}

/** What a viewer of the clip cannot see otherwise: where the mouse is, and where a finger tapped. */
async function showPointer(context: BrowserContext, touch: boolean) {
  await context.addInitScript((touch) => {
    addEventListener('DOMContentLoaded', () => {
      const dot = document.createElement('div')
      const size = touch ? 34 : 16
      dot.style.cssText = `position:fixed;left:-99px;top:-99px;width:${size}px;height:${size}px;margin:-${size / 2}px;border-radius:50%;background:rgba(255,255,255,${touch ? 0.35 : 0.75});border:1px solid rgba(0,0,0,.5);z-index:2147483647;pointer-events:none;transition:opacity .3s`
      document.body.appendChild(dot)
      const move = (e: PointerEvent) => {
        dot.style.left = `${e.clientX}px`
        dot.style.top = `${e.clientY}px`
        dot.style.opacity = '1'
      }
      if (touch) {
        addEventListener('pointerdown', move, true)
        addEventListener('pointerup', () => setTimeout(() => (dot.style.opacity = '0'), 350), true)
      } else addEventListener('pointermove', move, true)
    })
  }, touch)
}

type Clip = { x: number; y: number; width: number; height: number }

/** The parts of the clip, each with what it says, in the order of their names. */
let parts = 0
async function part(browser: Browser, caption: string) {
  const dir = `${OUT}/frames/${String(++parts).padStart(2, '0')}`
  fs.mkdirSync(dir, { recursive: true })
  const card = await browser.newPage({ viewport: { width: 390, height: 70 }, deviceScaleFactor: 2 })
  await card.setContent(`<body style="margin:0;height:70px;display:flex;align-items:center;justify-content:center;background:#e9f5ee;color:#08130e;font:700 22px/1.25 sans-serif;text-align:center">${caption}</body>`)
  await card.screenshot({ path: `${dir}/caption.png` })
  await card.close()
  return dir
}

const listFrames = (dir: string, frames: { file: string; seconds: number }[]) =>
  // The last one is named twice, or its time does not count.
  fs.writeFileSync(`${dir}/list.txt`, [...frames.flatMap((f) => [`file ${f.file}`, `duration ${f.seconds}`]), `file ${frames.at(-1)!.file}`, ''].join('\n'))

/** Takes pictures of the page until it is told to stop, so that no waiting is in the clip. */
async function record(browser: Browser, page: Page, caption: string, clip?: Clip) {
  const dir = await part(browser, caption)
  const frames: { file: string; at: number }[] = []
  let on = true
  const taking = (async () => {
    while (on) {
      const file = `${String(frames.length).padStart(5, '0')}.jpg`
      const at = Date.now()
      await page.screenshot({ path: `${dir}/${file}`, type: 'jpeg', quality: 92, caret: 'initial', clip })
      frames.push({ file, at })
      await pause(40)
    }
  })()
  return async () => {
    on = false
    await taking
    const end = Date.now()
    listFrames(dir, frames.map((f, n) => ({ file: f.file, seconds: ((frames[n + 1]?.at ?? end) - f.at) / 1000 })))
  }
}

/** The part of the window around an element, in the shape of the clip's picture. */
async function around(page: Page, target: ReturnType<Page['locator']>): Promise<Clip> {
  const box = (await target.boundingBox())!
  const window = page.viewportSize()!
  const width = Math.min(window.width, box.width + 24)
  const height = width * (620 / 390)
  // From the line above it: a head of the page that is cut off would be noise.
  return { x: Math.max(0, box.x - 12), y: Math.max(0, Math.min(box.y - 38, window.height - height)), width, height }
}

const planCard = (page: Page) => page.getByRole('region', { name: 'The agent wants your approval for its plan' })
const question = (page: Page) => page.getByRole('region', { name: 'Waiting for your choice' })

async function inWorld(tour: (world: World, browser: Browser, seeded: Awaited<ReturnType<World['seed']>>) => Promise<void>) {
  const world = await makeWorld()
  const browser = await chromium.launch()
  try {
    await tour(world, browser, await world.seed())
  } finally {
    await browser.close()
    await world.end()
  }
}

/** A still of the window, or of the part of it around some elements. */
async function still(page: Page, name: string, ...targets: ReturnType<Page['locator']>[]) {
  await pause(1200) // colours and lists fade in
  await page.mouse.move(0, 0)
  const boxes = await Promise.all(targets.map(async (t) => (await t.boundingBox())!))
  const window = page.viewportSize()!
  let clip: Clip | undefined
  if (boxes.length) {
    const x = Math.max(0, Math.min(...boxes.map((b) => b.x)) - 14)
    const y = Math.max(0, Math.min(...boxes.map((b) => b.y)) - 14)
    clip = { x, y, width: Math.min(window.width, Math.max(...boxes.map((b) => b.x + b.width)) + 14) - x, height: Math.min(window.height, Math.max(...boxes.map((b) => b.y + b.height)) + 14) - y }
  }
  await page.screenshot({ path: `${OUT}/${name}.png`, animations: 'disabled', clip })
}

const BIG_CHAT = { 'helmyard-chat-text-size': '130' }
const SHOWN_PHONE = { ...PHONE, viewport: { width: 390, height: 700 }, deviceScaleFactor: 1.5 }

/** The terminal of a session, sharp: Chromium imitates more pixels a point for a page without telling
 *  the terminal's canvas, so this browser has them from its start. */
async function terminalStill(world: World, id: string, name: string, window: string, scale: number, touch: boolean) {
  const sharp = await chromium.launch({ args: [`--force-device-scale-factor=${scale}`, `--window-size=${window}`] })
  const { page } = await visitor(sharp, world, { viewport: null, hasTouch: touch }, { 'helmyard-terminal-font-size': touch ? '12' : '18' })
  await page.goto(`${world.state.baseURL}/sessions/${id}`)
  await showTerminal(page)
  await pause(2000)
  // At a desk, only the agent's screen, without the bars around it.
  const screen = touch ? undefined : (await page.locator('.xterm-screen').first().boundingBox())!
  await page.screenshot({ path: `${OUT}/${name}.png`, animations: 'disabled', clip: screen && { x: screen.x - 8, y: screen.y - 8, width: screen.width + 16, height: screen.height + 16 } })
  await sharp.close()
}

async function fillNewSession(page: Page) {
  const dialog = page.getByRole('dialog')
  await dialog.getByLabel('Folder').fill(code('recipe-box'))
  await dialog.getByLabel('Name').fill('Scale recipes')
  await dialog.getByLabel('Prompt').fill('Let people scale a recipe for more or fewer guests.')
  await dialog.getByLabel('Name').click()
  await page.keyboard.press('Tab')
  return dialog
}

test('screenshots', async () => {
  await inWorld(async (world, browser, { bakery, bikes }) => {
    const url = world.state.baseURL
    const desk = await visitor(browser, world, { ...DESKTOP, viewport: { width: 780, height: 1100 } }, BIG_CHAT)
    const page = desk.page
    await page.goto(`${url}/sessions/${bikes.id}?view=chat`)
    await expect(planCard(page).getByRole('heading', { name: 'Pay each refund only once' })).toBeVisible()
    await still(page, 'chat-plan', planCard(page))

    await terminalStill(world, bakery.id, 'terminal', '780,760', 2, false)

    await page.goto(url + '/')
    await page.getByRole('button', { name: 'New session' }).click()
    const dialog = await fillNewSession(page)
    await pause(1200)
    await dialog.screenshot({ path: `${OUT}/new-session.png`, animations: 'disabled' })

    await page.goto(url + '/settings')
    await expect(page.getByRole('heading', { level: 1 })).toBeVisible()
    const general = (await page.getByRole('heading', { name: 'General', exact: true }).boundingBox())!
    await pause(1200)
    await page.screenshot({ path: `${OUT}/settings.png`, animations: 'disabled', clip: { x: general.x - 14, y: general.y - 14, width: 780 - general.x + 14, height: 520 } })

    const phone = await visitor(browser, world, SHOWN_PHONE)
    const small = phone.page
    await expect(small.getByText('Plan to approve').first()).toBeVisible()
    await still(small, 'phone-home')

    await small.goto(`${url}/sessions/${bikes.id}?view=chat`)
    await expect(planCard(small).getByRole('heading', { name: 'Pay each refund only once' })).toBeVisible()
    await still(small, 'phone-plan')

    await small.goto(`${url}/sessions/${bakery.id}?view=chat`)
    await expect(small.getByText('The page now says')).toBeVisible()
    await still(small, 'phone-chat')

    await terminalStill(world, bakery.id, 'phone-terminal', '390,700', 1.5, true)

    await small.goto(url + '/')
    await small.getByRole('button', { name: 'New session' }).tap()
    await fillNewSession(small)
    await still(small, 'phone-new-session')

    const recipe = await world.launch('claude', 'recipe-box', 'Scale recipes')
    await world.shows(recipe, 'enter to select')
    await small.goto(`${url}/sessions/${recipe.id}?view=chat`)
    await expect(question(small)).toBeVisible()
    await still(small, 'phone-question')
  })
})

test('clip', async () => {
  await inWorld(async (world, browser) => {
    const url = world.state.baseURL
    const desk = await visitor(browser, world, DESKTOP, BIG_CHAT)
    const page = desk.page
    await page.setViewportSize({ width: 780, height: 1300 })

    // At the desk: the plan that waits.
    await page.goto(url + '/')
    await page.getByRole('link', { name: /Stop double refunds/ }).first().click()
    await expect(planCard(page).getByRole('heading', { name: 'Pay each refund only once' })).toBeVisible()
    await pause(1500)
    let stop = await record(browser, page, 'At your desk, an agent<br>asks you to approve its plan', await around(page, planCard(page)))
    await pause(5500)
    await stop()

    // On the phone: start a session and answer what it asks.
    const phone = await visitor(browser, world, PHONE)
    await showPointer(phone.context, true)
    const small = phone.page
    await small.goto(url + '/')
    await expect(small.getByText('Plan to approve').first()).toBeVisible()
    await pause(1500)
    stop = await record(browser, small, 'On your phone,<br>you see what needs you')
    await pause(3200)
    await stop()

    await small.getByRole('button', { name: 'New session' }).tap()
    const dialog = small.getByRole('dialog')
    await expect(dialog).toBeVisible()
    await dialog.getByLabel('Folder').fill(code('recipe-box'))
    await dialog.getByLabel('Name').fill('Scale recipes')
    const prompt = dialog.getByLabel('Prompt')
    await prompt.scrollIntoViewIfNeeded()
    await pause(800)
    stop = await record(browser, small, 'Start an agent<br>from wherever you are')
    await pause(500)
    await prompt.pressSequentially('Let people scale a recipe for more guests.', { delay: 35 })
    await pause(500)
    await dialog.getByRole('button', { name: 'Launch' }).tap()
    await pause(300)
    await stop()

    await expect(question(small)).toBeVisible({ timeout: 30_000 })
    await pause(1500)
    stop = await record(browser, small, 'It has a question.<br>Answer with a tap')
    await pause(3200)
    await question(small).getByText('Round to what you can measure').tap()
    await pause(800)
    await question(small).getByRole('button', { name: 'Send answer' }).tap()
    await pause(1000)
    await stop()

    await expect(small.getByText('Change the number of guests')).toBeVisible({ timeout: 30_000 })
    await pause(1500)
    stop = await record(browser, small, 'It carries on<br>and tells you what it did')
    await pause(3800)
    await stop()

    // Both devices with the same conversation, one above the other.
    const change = (await small.getByText('recipes/scale.py').last().boundingBox())!
    const lower = 620 - Math.round(change.y - 12)
    const upper = (620 - 10 - lower) * 2
    await page.setViewportSize({ width: 780, height: upper })
    await page.goto(`${url}/sessions/${new URL(small.url()).pathname.split('/').pop()}?view=chat`)
    await expect(page.getByText('Change the number of guests')).toBeVisible()
    await pause(1500)
    const above = (await page.screenshot()).toString('base64')
    const below = (await small.screenshot({ clip: { x: 0, y: 620 - lower, width: 390, height: lower } })).toString('base64')
    const both = await browser.newPage({ viewport: { width: 390, height: 620 }, deviceScaleFactor: 2 })
    const image = (data: string) => `<img style="display:block;width:390px" src="data:image/png;base64,${data}">`
    await both.setContent(`<body style="margin:0;background:#e9f5ee">${image(above)}<div style="height:10px"></div>${image(below)}</body>`)
    const dir = await part(browser, 'The same conversation<br>on your computer and phone')
    await both.screenshot({ path: `${dir}/both.jpg`, type: 'jpeg', quality: 92 })
    listFrames(dir, [{ file: 'both.jpg', seconds: 3 }])
  })
})
