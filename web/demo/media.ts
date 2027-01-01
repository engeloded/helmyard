import { chromium, devices, expect, test, type Browser, type BrowserContext, type Page } from '@playwright/test'
import * as cp from 'node:child_process'
import * as fs from 'node:fs'
import { startDaemon, stopDaemon } from '../e2e/daemon'
import { showTerminal } from '../e2e/helpers'
import { inPane, panes, pick, tabBar, tabs } from '../e2e/tabs'
import { code, makeFarWorld, makeWorld } from './world'
import { hasChromium, prepareChromium, startBakeryPreview, startDemoEditor } from './runtimes'

const OUT = '/out'
// The clip is 390 by 760 points; the start page shows it in the frame of a phone.
const PHONE = { viewport: { width: 390, height: 760 }, deviceScaleFactor: 2, userAgent: devices['iPhone 13'].userAgent, isMobile: true, hasTouch: true }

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
  await expect(page.getByRole('heading', { level: 1, name: 'Overview' })).toBeAttached()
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

/** The two clips: upright for a phone, wide for a computer. */
const CAPTIONS = { phone: { width: 390, height: 70, font: 22 }, desk: { width: 1280, height: 80, font: 30 } }
type Kind = keyof typeof CAPTIONS

/** A part of a clip: a folder with what it says. The parts play in the order of their names. */
let parts = 0
async function part(browser: Browser, kind: Kind, caption: string) {
  const dir = `${OUT}/frames/${kind}/${String(++parts).padStart(2, '0')}`
  fs.mkdirSync(dir, { recursive: true })
  const { width, height, font } = CAPTIONS[kind]
  fs.writeFileSync(`${dir}/caption.txt`, caption.replace(/<br>/g, '\n'))
  const card = await browser.newPage({ viewport: { width, height }, deviceScaleFactor: kind === 'phone' ? 2 : 1 })
  await card.setContent(`<body style="margin:0;height:${height}px;display:flex;align-items:center;justify-content:center;background:#e9f5ee;color:#08130e;font:700 ${font}px/1.25 sans-serif;text-align:center">${caption}</body>`)
  await card.screenshot({ path: `${dir}/caption.png` })
  await card.close()
  return dir
}

const listFrames = (dir: string, frames: { file: string; seconds: number }[]) =>
  // The last one is named twice, or its time does not count.
  fs.writeFileSync(`${dir}/list.txt`, [...frames.flatMap((f) => [`file ${f.file}`, `duration ${f.seconds}`]), `file ${frames.at(-1)!.file}`, ''].join('\n'))

/** Takes pictures of the page until it is told to stop, so that no waiting is in the clip. */
async function record(browser: Browser, kind: Kind, page: Page, caption: string) {
  const dir = await part(browser, kind, caption)
  const frames: { file: string; at: number }[] = []
  let on = true
  const taking = (async () => {
    while (on) {
      const file = `${String(frames.length).padStart(5, '0')}.jpg`
      const at = Date.now()
      await page.screenshot({ path: `${dir}/${file}`, type: 'jpeg', quality: 92, caret: 'initial' })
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

const planCard = (page: Page) => page.getByRole('region', { name: 'The agent wants your approval for its plan' })
const question = (page: Page) => page.getByRole('region', { name: 'Waiting for your choice' })

async function inWorld(tour: (world: World, browser: Browser, seeded: Awaited<ReturnType<World['seed']>>) => Promise<void>, options?: Parameters<typeof makeWorld>[0]) {
  const world = await makeWorld(options)
  const browser = await chromium.launch()
  try {
    await tour(world, browser, await world.seed())
  } finally {
    await browser.close()
    await world.end()
  }
}

/** A still of the whole window. */
async function still(page: Page, name: string) {
  await pause(1200) // colours and lists fade in
  await page.mouse.move(0, 0)
  await page.screenshot({ path: `${OUT}/${name}.png`, animations: 'disabled' })
}

/** A computer's whole window, for the stills, and a smaller one for the clip, so that its text can be read. */
const SCREEN = { viewport: { width: 1280, height: 800 }, deviceScaleFactor: 1.5 }
const FILMED = { viewport: { width: 1120, height: 700 }, deviceScaleFactor: 1.25 }

/** The terminal of a session, sharp: Chromium imitates more pixels a point for a page without telling
 *  the terminal's canvas, so this browser has them from its start. */
async function terminalStill(world: World, id: string, name: string, window: string, scale: number, touch: boolean) {
  const sharp = await chromium.launch({ args: [`--force-device-scale-factor=${scale}`, `--window-size=${window}`] })
  const { page } = await visitor(sharp, world, { viewport: null, hasTouch: touch }, touch ? { 'sessionbay-terminal-font-size': '12' } : {})
  await page.goto(`${world.state.baseURL}/sessions/${id}`)
  await showTerminal(page)
  if (!touch) await page.getByRole('button', { name: 'Files and timeline' }).click()
  await pause(2500)
  await page.screenshot({ path: `${OUT}/${name}.png`, animations: 'disabled' })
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

/** One picture, by its name, so that the report says which one went wrong. */
const attempt = (name: string, take: () => Promise<void>) => test.step(name, take)

test('login screenshots', async () => {
  await inWorld(async (world, browser) => {
    for (const [kind, options] of [['desk', SCREEN], ['phone', PHONE]] as const) {
      const context = await browser.newContext({ ...options, colorScheme: 'dark', serviceWorkers: 'block' })
      try {
        const page = await context.newPage()
        await page.goto(`${world.state.baseURL}/login#code=DEMO-ONLY`)
        await expect(page.getByLabel('Login code')).toHaveValue('DEMO-ONLY')
        await expect(page.getByRole('button', { name: 'Log in' })).toBeVisible()
        await still(page, `${kind}-login`)
      } finally {
        await context.close()
      }
    }
  })
})

test('stills', async () => {
  test.setTimeout(600_000)
  await inWorld(async (world, browser, { bakery, bikes }) => {
    const url = world.state.baseURL
    const photos = await world.launch('claude', 'photo-sorter', 'Remove double photos')
    await world.shows(photos, 'Do you want to proceed?')
    const recipe = await world.launch('claude', 'recipe-box', 'Scale recipes')
    await world.shows(recipe, 'enter to select')
    for (const [kind, options] of [['desk', SCREEN], ['phone', { ...PHONE, viewport: { width: 390, height: 760 } }]] as const) {
      const { page } = await visitor(browser, world, options)
      page.setDefaultTimeout(8000)
      const chat = (id: string) => page.goto(`${url}/sessions/${id}?view=chat`)
      await attempt(`${kind}-home`, async () => { await page.goto(url + '/'); await pause(1500); await still(page, `${kind}-home`) })
      await attempt(`${kind}-permission`, async () => { await chat(photos.id); await expect(page.getByText('--copies').last()).toBeVisible(); await pause(1500); await still(page, `${kind}-permission`) })
      await attempt(`${kind}-question`, async () => { await chat(recipe.id); await expect(question(page)).toBeVisible(); await still(page, `${kind}-question`) })
      await attempt(`${kind}-plan`, async () => { await chat(bikes.id); await expect(planCard(page)).toBeVisible(); await still(page, `${kind}-plan`) })
      await attempt(`${kind}-chat`, async () => { await chat(bakery.id); await expect(page.getByText('The page now says').first()).toBeVisible(); await still(page, `${kind}-chat`) })
      await attempt(`${kind}-diff`, async () => {
        // Beside the chat on a computer, in a sheet above it on a phone. The chat names the file too.
        await page.getByRole('button', { name: /^Git(?:,|$)/ }).click()
        const side = kind === 'phone' ? page.getByRole('dialog') : page.getByRole('complementary', { name: 'Files and timeline' })
        await side.getByRole('button', { name: /hours\.py/ }).first().click()
        await pause(1000)
        await still(page, `${kind}-diff`)
      })
      await attempt(`${kind}-model`, async () => { await chat(bakery.id); await page.getByRole('button', { name: /^Model/ }).click(); await pause(2500); await still(page, `${kind}-model`) })
      await attempt(`${kind}-new`, async () => { await page.goto(url + '/'); await page.getByRole('button', { name: 'New session' }).click(); await fillNewSession(page); await still(page, `${kind}-new`) })
      await attempt(`${kind}-resume`, async () => { await page.goto(url + '/'); await page.getByRole('button', { name: 'Resume a conversation' }).click(); await pause(3000); await still(page, `${kind}-resume`) })
      await attempt(`${kind}-search`, async () => { await page.goto(url + '/'); await expect(page.getByText('Plan to approve').first()).toBeVisible(); await page.keyboard.press('Control+k'); await page.getByRole('combobox').fill('hours'); await pause(1000); await still(page, `${kind}-search`) })
      await attempt(`${kind}-settings-notifications`, async () => { await page.goto(`${url}/settings/notifications`); await pause(1200); await still(page, `${kind}-settings-notifications`) })
    }
    const { page } = await visitor(browser, world, { viewport: { width: 1000, height: 640 }, deviceScaleFactor: 1 })
    for (const palette of ['fern', 'lichen', 'lagoon', 'iris', 'paper', 'graphite'])
      for (const theme of ['light', 'dark'])
        await attempt(`look-${palette}-${theme}`, async () => {
          await page.evaluate(([p, t]) => { document.documentElement.dataset.palette = p; document.documentElement.classList.remove('light', 'dark'); document.documentElement.classList.add(t) }, [palette, theme])
          await still(page, `look-${palette}-${theme}`)
        })
    await terminalStill(world, bakery.id, 'desk-terminal', '1280,800', 1.5, false)
    await terminalStill(world, bakery.id, 'phone-terminal', '390,760', 2, true)
  })
})

test('session roster and servers', async () => {
  test.setTimeout(600_000)
  await inWorld(async (world, browser, { bakery }) => {
    const url = world.state.baseURL
    const recipe = await world.launch('claude', 'recipe-box', 'Scale recipes')
    await world.shows(recipe, 'enter to select')
    const kinds = [['desk', SCREEN], ['phone', PHONE]] as const
    for (const [kind, options] of kinds) {
      const { context, page } = await visitor(browser, world, options)
      await attempt(`${kind}-sessions`, async () => {
        if (kind === 'phone') {
          await page.getByRole('button', { name: 'Sessions', exact: true }).click()
          await expect(page.getByRole('dialog', { name: 'Sessions' })).toBeVisible()
        } else {
          await page.goto(`${url}/sessions/${bakery.id}?view=chat`)
          await expect(page.getByText('The page now says').first()).toBeVisible()
        }
        const list = page.getByRole('navigation', { name: 'Sessions' })
        await expect(list.getByText('Stop double refunds')).toBeVisible()
        await still(page, `${kind}-sessions`)
      })
      await context.close()
    }

    const there = await makeFarWorld()
    try {
      const photos = await there.launch('claude', 'photo-sorter', 'Remove double photos')
      await there.shows(photos, 'Do you want to proceed?')
      const notes = await there.launch('claude', 'notes', 'Tidy up the README')
      await there.shows(notes, 'broken links')
      world.connect(there.state, 'studio')
      for (const [kind, options] of kinds) {
        const { context, page } = await visitor(browser, world, options)
        await attempt(`${kind}-servers`, async () => {
          await page.getByRole('link', { name: 'Session list' }).click()
          await expect(page.getByRole('heading', { level: 1, name: 'Sessions' })).toBeVisible()
          await expect(page.locator('main [data-session]').getByText('studio', { exact: true }).first()).toBeVisible()
          await still(page, `${kind}-servers`)
        })
        await context.close()
      }
    } finally {
      await there.end()
    }
  })
})

test('feature tour', async () => {
  await inWorld(async (world, browser) => {
    const url = world.state.baseURL
    await attempt('desk-workspace', async () => {
      // Give each split enough room for a terminal transcript.
      const { context, page } = await visitor(browser, world, { viewport: { width: 1600, height: 1000 } })
      try {
        await tabBar(page).getByRole('button', { name: 'New tab', exact: true }).click()
        await page.getByRole('navigation', { name: 'Sessions' }).getByRole('link', { name: /Show opening hours/ }).click()
        const chat = page.frameLocator('[data-pane]:visible iframe')
        await expect(chat.getByText('The page now says').first()).toBeVisible()
        await chat.getByRole('button', { name: 'Split', exact: true }).click()
        await chat.getByRole('menuitem', { name: 'Terminal of this session' }).click()
        await expect(tabs(page)).toHaveCount(2)
        await expect(panes(page)).toHaveCount(2)
        const terminal = panes(page).nth(1).frameLocator('iframe')
        await expect(terminal.locator('.xterm')).toBeVisible()
        await page.mouse.move(0, 0)
        await still(page, 'desk-workspace')
      } finally {
        await context.close()
      }
    })

    for (const [kind, options] of [['desk', SCREEN], ['phone', PHONE]] as const) {
      const { context, page } = await visitor(browser, world, options)
      try {
        await attempt(`${kind}-pulls`, async () => {
          await page.goto(`${url}/pulls`)
          await expect(page.getByRole('heading', { level: 1, name: 'Pull requests' })).toBeVisible()
          if (kind === 'desk') await page.getByRole('button', { name: 'Turn on', exact: true }).click()
          await expect(page.getByRole('region', { name: 'Failed' })).toContainText('Show holiday opening hours')
          await expect(page.getByRole('region', { name: 'Ready to merge' })).toContainText('Scale recipes for more guests')
          await still(page, `${kind}-pulls`)
        })

        await attempt(`${kind}-remote-access`, async () => {
          await page.goto(`${url}/settings/remote`)
          const address = page.getByRole('region', { name: 'Address' })
          await expect(address.getByRole('radio', { name: /^Tailscale/ })).toBeVisible()
          await expect(address.getByRole('radio', { name: /^Cloudflare/ })).toBeVisible()
          await still(page, `${kind}-remote-access`)
        })

        await attempt(`${kind}-add-server`, async () => {
          await page.goto(`${url}/settings/servers`)
          await page.getByRole('button', { name: 'Add server', exact: true }).click()
          const form = page.getByRole('dialog', { name: 'Add server' })
          await form.getByLabel('SSH address').fill('demo@studio.example')
          await form.getByLabel('Display name').fill('Studio')
          await expect(form.getByRole('button', { name: 'Connect over SSH' })).toBeEnabled()
          await still(page, `${kind}-add-server`)
        })
      } finally {
        await context.close()
      }
    }
  }, { withPulls: true })
})

test('setup stills', async () => {
  const world = await makeWorld()
  const browser = await chromium.launch()
  try {
    const { env } = world.state
    await stopDaemon(world.state)
    cp.execFileSync(world.state.bin, ['hooks', 'uninstall'], { env, stdio: 'ignore' })
    fs.rmSync(env.SESSIONBAY_CONFIG, { force: true })
    env.SESSIONBAY_CONFIG = ''
    for (const f of fs.readdirSync(env.SESSIONBAY_DATA_DIR)) fs.rmSync(`${env.SESSIONBAY_DATA_DIR}/${f}`, { recursive: true, force: true })
    await startDaemon(world.state, '127.0.0.1:0')
    world.state.baseURL = new URL(world.login().links[0]).origin
    for (const [kind, options] of [['desk', SCREEN], ['phone', { ...PHONE, viewport: { width: 390, height: 760 } }]] as const) {
      const context = await browser.newContext({ ...options, colorScheme: 'dark', serviceWorkers: 'block' })
      await context.addInitScript(() => localStorage.setItem('vite-ui-theme', 'dark'))
      const page = await context.newPage()
      page.setDefaultTimeout(10_000)
      await page.goto(`${world.state.baseURL}/login#code=${world.login().code}`)
      await page.getByRole('button', { name: 'Log in' }).click()
      await expect(page.getByRole('heading', { level: 1, name: 'Setup' })).toBeVisible()
      for (const name of ['agents', 'permissions', 'projects', 'alerts', 'reboot', 'hooks']) {
        if (['agents', 'reboot', 'hooks'].includes(name)) await still(page, `${kind}-setup-${name}`)
        if (name !== 'hooks') await page.getByRole('button', { name: 'Next' }).click()
      }
      await context.close()
    }
  } finally {
    await browser.close()
    await world.end()
  }
})
test('phone clip', async () => {
  await inWorld(async (world, browser) => {
    const url = world.state.baseURL
    const phone = await visitor(browser, world, PHONE)
    await showPointer(phone.context, true)
    const small = phone.page
    await expect(small.getByText('Plan to approve').first()).toBeVisible()
    await pause(1500)
    let stop = await record(browser, 'phone', small, 'On your phone,<br>you see what needs you')
    await pause(3500)
    await stop()

    await small.getByRole('link', { name: /Stop double refunds/ }).first().tap()
    await expect(planCard(small).getByRole('heading', { name: 'Pay each refund only once' })).toBeVisible()
    await pause(1500)
    stop = await record(browser, 'phone', small, 'A plan waits<br>for your approval')
    await pause(4800)
    await stop()

    await small.goto(url + '/')
    await small.getByRole('button', { name: 'New session' }).tap()
    const dialog = small.getByRole('dialog')
    await expect(dialog).toBeVisible()
    await dialog.getByLabel('Folder').fill(code('recipe-box'))
    await dialog.getByLabel('Name').fill('Scale recipes')
    const prompt = dialog.getByLabel('Prompt')
    await prompt.scrollIntoViewIfNeeded()
    await pause(800)
    stop = await record(browser, 'phone', small, 'Start an agent<br>from wherever you are')
    await pause(500)
    await prompt.pressSequentially('Let people scale a recipe for more guests.', { delay: 35 })
    await pause(500)
    await dialog.getByRole('button', { name: 'Launch' }).tap()
    await pause(300)
    await stop()

    await expect(question(small)).toBeVisible({ timeout: 30_000 })
    await pause(1500)
    stop = await record(browser, 'phone', small, 'It has a question.<br>Answer with a tap')
    await pause(3200)
    await question(small).getByText('Round to what you can measure').tap()
    await pause(800)
    await question(small).getByRole('button', { name: 'Send answer' }).tap()
    await pause(1000)
    await stop()

    await expect(small.getByText('Change the number of guests')).toBeVisible({ timeout: 30_000 })
    await pause(1500)
    stop = await record(browser, 'phone', small, 'It carries on<br>and tells you what it did')
    await pause(4800)
    await stop()
  })
})
test('desktop clip', async () => {
  test.skip(!hasChromium(), 'mount the pinned Chromium distribution with DEMO_CHROMIUM')
  await inWorld(async (world, browser, { bakery, bikes, trails }) => {
    prepareChromium(world.state)
    const closeEditor = await startDemoEditor(world.state, code('bakery-orders'))
    const preview = await startBakeryPreview()
    const { context, page } = await visitor(browser, world, FILMED)
    const url = world.state.baseURL
    const scene = async (caption: string, action?: () => Promise<void>, view = page) => {
      await pause(1100)
      const stop = await record(browser, 'desk', view, caption)
      try {
        await pause(2600)
        await action?.()
        await pause(action ? 2100 : 1200)
      } finally {
        await stop()
      }
    }
    try {
      await showPointer(context, false)
      await page.reload()
      await expect(page.getByText('Plan to approve').first()).toBeVisible()
      await scene('Overview shows which agents need you')
      await page.goto(`${url}/sessions/${bikes.id}?view=chat`)
      await expect(planCard(page)).toBeVisible()
      await scene('Read a plan and answer in Chat')
      const report = (...args: string[]) => cp.execFileSync(world.state.bin, ['progress', '--session', trails.id, ...args], { env: world.state.env })
      report('--title', 'Offline map tiles', '--step', 'Choose a cache format', '--step', 'Store tiles on device',
        '--step', 'Try a trail without Wi-Fi', '--current', '2', '--status', 'Saving a test route')
      await page.goto(url + '/')
      const progress = page.getByRole('group', { name: 'Progress: Offline map tiles' })
      await expect(progress).toContainText('Saving a test route')
      await progress.scrollIntoViewIfNeeded()
      await scene('Ask the agent to report milestones to Progress', async () => {
        report('--current', '3', '--status', 'Checking a saved route in airplane mode')
        await expect(progress).toContainText('Checking a saved route')
      })
      await still(page, 'desk-progress')
      const phone = await visitor(browser, world, PHONE)
      const phoneReport = phone.page.getByRole('group', { name: 'Progress: Offline map tiles' })
      await expect(phoneReport).toContainText('Checking a saved route')
      await phoneReport.scrollIntoViewIfNeeded()
      await still(phone.page, 'phone-progress')
      await phone.context.close()
      await page.goto(`${url}/sessions/${bakery.id}?view=chat`)
      await expect(page.getByText('The page now says').first()).toBeVisible()
      await page.keyboard.press('Alt+Shift+KeyD')
      await pick(page, 'Browser')
      const pane = inPane(page, 'Browser')
      const address = pane.getByRole('textbox', { name: 'URL', exact: true })
      await expect(address).not.toHaveAttribute('readonly')
      await address.fill(preview.url)
      await address.press('Enter')
      await pane.getByRole('button', { name: 'Allow and open' }).click()
      await expect(address).toHaveValue(preview.url)
      await expect(pane.locator('canvas[width]:not([width="0"])')).toBeVisible()
      await scene('Preview the host’s development site in a Browser pane')
      await still(page, 'desk-browser')

      const editorView = (await visitor(browser, world, FILMED)).page
      await editorView.goto(`${url}/sessions/${bakery.id}?view=chat`)
      await editorView.getByRole('button', { name: 'Split', exact: true }).click()
      await editorView.getByRole('menuitem', { name: 'Editor in this folder' }).click()
      const editor = inPane(editorView, 'bakery-orders · editor').frameLocator('iframe[title="VS Code"]')
      await expect(editor.getByRole('heading', { name: 'site/hours.py' })).toBeVisible()
      await scene('Open the session’s folder in VS Code (editor stand-in)', undefined, editorView)
      await still(editorView, 'desk-editor')
      const pullsView = (await visitor(browser, world, FILMED)).page
      await pullsView.goto(url + '/pulls')
      await pullsView.getByRole('button', { name: 'Turn on', exact: true }).click()
      await pullsView.getByRole('region', { name: 'Failed' }).getByText('Show holiday opening hours', { exact: true }).click()
      const detail = pullsView.getByRole('region', { name: 'Pull request details' })
      await expect(detail).toContainText('phone checks')
      await scene('Review GitHub status and failed checks in SessionBay', undefined, pullsView)
      await still(pullsView, 'desk-pull-detail')
      const phonePull = await visitor(browser, world, PHONE)
      await phonePull.page.goto(pullsView.url())
      await expect(phonePull.page.getByRole('region', { name: 'Pull request details' })).toContainText('phone checks')
      await still(phonePull.page, 'phone-pull-detail')
      await phonePull.context.close()
    } finally {
      await context.close()
      preview.close()
      closeEditor()
    }
  }, { withPulls: true })
})
