import { devices, expect, type Browser, type BrowserContext, type Page } from '@playwright/test'
import * as fs from 'node:fs'
import type { makeWorld } from './world'

// How a picture or a clip of media.ts is taken: the browser that visits, the pointer and the captions.

export const OUT = '/out'
// The clip is 390 by 760 points; the start page shows it in the frame of a phone.
export const PHONE = { viewport: { width: 390, height: 760 }, deviceScaleFactor: 2, userAgent: devices['iPhone 13'].userAgent, isMobile: true, hasTouch: true }

export type World = Awaited<ReturnType<typeof makeWorld>>

export const pause = (ms: number) => new Promise((done) => setTimeout(done, ms))

/** A browser that is logged in, in the dark theme. */
export async function visitor(browser: Browser, world: World, options: Parameters<Browser['newContext']>[0], kept: Record<string, string> = {}) {
  const context = await browser.newContext({ ...options, colorScheme: 'dark', serviceWorkers: 'block' })
  await context.addInitScript((kept) => Object.entries(kept).forEach(([key, value]) => localStorage.setItem(key, value)), { 'sessionbay-theme': 'dark', ...kept })
  // A picture of a theme is told that theme in place of the one of the configuration.
  await context.addInitScript(() => {
    const real = window.fetch.bind(window)
    window.fetch = async (input, init) => {
      const answer = await real(input, init)
      const url = input instanceof Request ? input.url : String(input)
      const palette = localStorage.getItem('demo-palette')
      if (!palette || !url.endsWith('/api/healthz') || !answer.ok) return answer
      return new Response(JSON.stringify({ ...(await answer.json()), palette }), { status: answer.status, headers: { 'Content-Type': 'application/json' } })
    }
  })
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
export async function showPointer(context: BrowserContext, touch: boolean) {
  await context.addInitScript((touch) => {
    addEventListener('DOMContentLoaded', () => {
      const dot = document.createElement('div')
      dot.id = 'demo-pointer'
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
  await card.setContent(`<body style="margin:0;height:${height}px;display:flex;align-items:center;justify-content:center;background:#10192d;color:#edf2f9;font:700 ${font}px/1.25 sans-serif;text-align:center">${caption}</body>`)
  await card.screenshot({ path: `${dir}/caption.png` })
  await card.close()
  return dir
}

const listFrames = (dir: string, frames: { file: string; seconds: number }[]) =>
  // The last one is named twice, or its time does not count.
  fs.writeFileSync(`${dir}/list.txt`, [...frames.flatMap((f) => [`file ${f.file}`, `duration ${f.seconds}`]), `file ${frames.at(-1)!.file}`, ''].join('\n'))

/** Takes pictures of the page until it is told to stop, so that no waiting is in the clip. */
export async function record(browser: Browser, kind: Kind, page: Page, caption: string) {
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
