import { chromium, devices, expect, test, type Browser, type BrowserContext, type Page } from '@playwright/test'
import * as fs from 'node:fs'
import { showTerminal } from '../e2e/helpers'
import { code, makeWorld } from './world'

const OUT = '/out'
const DESKTOP = { viewport: { width: 1280, height: 800 } }
const PHONE = { viewport: { width: 390, height: 800 }, userAgent: devices['iPhone 13'].userAgent, isMobile: true, hasTouch: true }

type World = Awaited<ReturnType<typeof makeWorld>>

const pause = (ms: number) => new Promise((done) => setTimeout(done, ms))

/** A browser that is logged in, in the dark theme. */
async function visitor(browser: Browser, world: World, options: Parameters<Browser['newContext']>[0]) {
  const context = await browser.newContext({ ...options, colorScheme: 'dark', serviceWorkers: 'block' })
  await context.addInitScript(() => localStorage.setItem('vite-ui-theme', 'dark'))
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

/** Keeps what the page draws, with the time of each picture. */
async function record(page: Page, name: string) {
  const dir = `${OUT}/frames/${name}`
  fs.mkdirSync(dir, { recursive: true })
  const cdp = await page.context().newCDPSession(page)
  const frames: { file: string; at: number }[] = []
  cdp.on('Page.screencastFrame', ({ data, sessionId }) => {
    const file = `${String(frames.length).padStart(5, '0')}.jpg`
    fs.writeFileSync(`${dir}/${file}`, Buffer.from(data, 'base64'))
    frames.push({ file, at: Date.now() })
    void cdp.send('Page.screencastFrameAck', { sessionId }).catch(() => {})
  })
  await cdp.send('Page.startScreencast', { format: 'jpeg', quality: 92, maxWidth: 1280, maxHeight: 1600 })
  return async () => {
    await cdp.send('Page.stopScreencast')
    const end = Date.now()
    const list = frames.flatMap((f, n) => [`file ${f.file}`, `duration ${((frames[n + 1]?.at ?? end) - f.at) / 1000}`])
    // The last one is named twice, or its time does not count.
    fs.writeFileSync(`${dir}/list.txt`, [...list, `file ${frames.at(-1)!.file}`, ''].join('\n'))
  }
}

async function glide(page: Page, target: ReturnType<Page['locator']>) {
  await target.scrollIntoViewIfNeeded()
  const box = (await target.boundingBox())!
  await page.mouse.move(box.x + box.width / 2, box.y + box.height / 2, { steps: 25 })
  await pause(250)
}

const click = async (page: Page, target: ReturnType<Page['locator']>) => {
  await glide(page, target)
  await target.click()
}

/** Scrolls the conversation by so much, slowly enough to be read. */
const scroll = (page: Page, by: number, ms: number) =>
  page.getByRole('log', { name: 'Conversation' }).evaluate(
    (el, [by, ms]) =>
      new Promise<void>((done) => {
        const from = el.scrollTop
        const start = performance.now()
        const step = (now: number) => {
          const part = Math.min(1, (now - start) / ms)
          el.scrollTop = from + by * (0.5 - Math.cos(Math.PI * part) / 2)
          if (part < 1) requestAnimationFrame(step)
          else done()
        }
        requestAnimationFrame(step)
      }),
    [by, ms],
  )

const planCard = (page: Page) => page.getByRole('region', { name: 'The agent wants your approval for its plan' })
const question = (page: Page) => page.getByRole('region', { name: 'Waiting for your choice' })

async function shot(page: Page, name: string) {
  await pause(1200) // colours and lists fade in
  await page.mouse.move(0, 0)
  await page.screenshot({ path: `${OUT}/${name}.png`, animations: 'disabled' })
}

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

test('screenshots', async () => {
  await inWorld(async (world, browser, { bakery, bikes }) => {
    const url = world.state.baseURL
    const desk = await visitor(browser, world, { ...DESKTOP, viewport: { width: 1360, height: 860 }, deviceScaleFactor: 1.5 })
    const page = desk.page
    await expect(page.getByText('Plan to approve').first()).toBeVisible()
    await shot(page, 'home')

    await page.goto(`${url}/sessions/${bikes.id}?view=chat`)
    await expect(planCard(page).getByRole('heading', { name: 'Pay each refund only once' })).toBeVisible()
    await shot(page, 'chat-plan')

    // At a pixel density of 1: Chromium imitates a higher one without telling the terminal's canvas.
    const flat = await visitor(browser, world, { viewport: { width: 1360, height: 860 } })
    await flat.page.goto(`${url}/sessions/${bakery.id}`)
    await showTerminal(flat.page)
    await pause(1500)
    await shot(flat.page, 'terminal')
    await flat.context.close()

    await page.goto(url + '/')
    await page.getByRole('button', { name: 'New session' }).click()
    const dialog = page.getByRole('dialog')
    await dialog.getByLabel('Folder').fill(code('recipe-box'))
    await dialog.getByLabel('Name').fill('Scale recipes')
    await dialog.getByLabel('Prompt').fill('Let people scale a recipe for more or fewer guests.')
    await dialog.getByLabel('Name').click()
    await page.keyboard.press('Tab')
    await shot(page, 'new-session')

    await page.goto(url + '/settings')
    await expect(page.getByRole('heading', { level: 1 })).toBeVisible()
    await shot(page, 'settings')

    const phone = await visitor(browser, world, { ...PHONE, viewport: { width: 390, height: 780 }, deviceScaleFactor: 2 })
    await expect(phone.page.getByText('Plan to approve').first()).toBeVisible()
    await shot(phone.page, 'phone-home')

    const recipe = await world.launch('claude', 'recipe-box', 'Scale recipes')
    await world.shows(recipe, 'enter to select')
    await phone.page.goto(`${url}/sessions/${recipe.id}?view=chat`)
    await expect(question(phone.page)).toBeVisible()
    await shot(phone.page, 'phone-question')
  })
})

test('clip', async () => {
  await inWorld(async (world, browser) => {
    const url = world.state.baseURL
    const desk = await visitor(browser, world, DESKTOP)
    await showPointer(desk.context, false)
    let page = desk.page
    await page.goto(url + '/')
    await expect(page.getByText('Plan to approve').first()).toBeVisible()
    await pause(800)

    // At the desk: what needs you, and its plan.
    let stop = await record(page, '1-desk')
    await page.mouse.move(900, 620)
    await pause(2500)
    await click(page, page.getByRole('link', { name: /Stop double refunds/ }).first())
    await expect(planCard(page).getByRole('heading', { name: 'Pay each refund only once' })).toBeVisible()
    await pause(2500)
    await scroll(page, 420, 2200)
    await pause(2000)
    await stop()

    // On the phone: start a session and answer what it asks.
    const phone = await visitor(browser, world, PHONE)
    await showPointer(phone.context, true)
    const small = phone.page
    await small.goto(url + '/')
    await expect(small.getByText('Plan to approve').first()).toBeVisible()
    await pause(800)
    stop = await record(small, '2-phone')
    await pause(2000)
    await small.getByRole('button', { name: 'New session' }).tap()
    const dialog = small.getByRole('dialog')
    await expect(dialog).toBeVisible()
    await pause(900)
    await dialog.getByLabel('Folder').fill(code('recipe-box'))
    await pause(500)
    await dialog.getByLabel('Name').fill('Scale recipes')
    await dialog.getByLabel('Prompt').pressSequentially('Let people scale a recipe for more guests.', { delay: 35 })
    await pause(500)
    await dialog.getByRole('button', { name: 'Launch' }).tap()
    // The note of the start covers the head of the page.
    await pause(900)
    await small.locator('[toast-close]').tap()
    await expect(question(small)).toBeVisible({ timeout: 30_000 })
    await pause(2500)
    await question(small).getByText('Round to what you can measure').tap()
    await pause(900)
    await question(small).getByRole('button', { name: 'Send answer' }).tap()
    await expect(small.getByText('Change the number of guests')).toBeVisible({ timeout: 30_000 })
    await pause(2500)
    await stop()

    // The same conversation on the other device.
    const id = new URL(small.url()).pathname.split('/').pop()!
    page = desk.page
    await page.goto(`${url}/sessions/${id}?view=chat`)
    await expect(page.getByText('Change the number of guests')).toBeVisible()
    await pause(1200)
    stop = await record(page, '3-desk')
    await pause(2500)
    await click(page, page.getByRole('link', { name: 'Sessions', exact: true }).first())
    await pause(2800)
    await stop()
  })
})
