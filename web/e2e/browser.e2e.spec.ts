import { test, expect, type Page } from '@playwright/test'
import { authenticate, loadState } from './helpers'
import { setTheme } from './chat-talk'
import { PALETTES } from '../src/lib/palette'
import { inPane, pick, picker, sidebar, tabs } from './tabs'

const INSTALLED = { supported: true, installed: true, usable: true, version: '1.0', offered: '1.0' }
const search = 'Search or start anything'

test.use({ serviceWorkers: 'block' })

function interceptRuntime(page: Page, read: () => object = () => INSTALLED) {
  return page.route('**/api/browser/runtime', (route) => route.fulfill({ json: read() }))
}

test('controls the desktop pixel viewer through the Browser stream', async ({ page }) => {
  await interceptRuntime(page)
  await authenticate(page)
  const jpeg = await page.evaluate(() => {
    const canvas = document.createElement('canvas')
    canvas.width = 640
    canvas.height = 360
    const context = canvas.getContext('2d')!
    context.fillStyle = 'tomato'
    context.fillRect(0, 0, 640, 360)
    return canvas.toDataURL('image/jpeg').split(',')[1]
  })
  const commands: object[] = []
  await page.routeWebSocket(/\/api\/browser\/stream\?pane=/, (stream) => {
    const state = (url: string) => stream.send(JSON.stringify({ kind: 'state', control: true, url, back: !!url, view: 'e2e' }))
    state('')
    stream.send(Buffer.from(jpeg, 'base64'))
    stream.onMessage((message) => {
      const command = JSON.parse(String(message)) as { kind: string; url?: string; approve?: boolean }
      commands.push(command)
      if (command.kind !== 'navigate' || !command.url) return
      if (!command.approve) {
        stream.send(JSON.stringify({
          kind: 'approve', url: command.url, origin: 'http://localhost:5173', addresses: ['127.0.0.1'],
        }))
      } else state(command.url)
    })
  })
  await sidebar(page).getByRole('link', { name: 'Browser', exact: true }).click()
  const input = page.getByRole('textbox', { name: 'URL' })
  await expect(input).not.toHaveAttribute('readonly')
  await input.fill('localhost:5173/content')
  await input.press('Enter')
  await expect(page.getByRole('alertdialog')).toContainText('127.0.0.1')
  await page.getByRole('button', { name: 'Allow and open' }).click()
  await expect(input).toHaveValue('http://localhost:5173/content')

  const frame = page.locator('canvas[width]:not([width="0"])')
  await expect(frame).toHaveAttribute('width', '640')
  await frame.click({ position: { x: 100, y: 150 } })
  await expect(page.getByRole('textbox', { name: 'Chromium page input' })).toBeFocused()
  await page.keyboard.press('A')
  await page.mouse.wheel(0, 120)
  await page.getByRole('button', { name: 'Page back' }).click()
  await page.getByRole('button', { name: 'Reload' }).click()
  await expect.poll(() => commands).toEqual(expect.arrayContaining([
    expect.objectContaining({ kind: 'resize', width: expect.any(Number), height: expect.any(Number) }),
    { kind: 'navigate', url: 'http://localhost:5173/content', approve: true },
    expect.objectContaining({ kind: 'mouse', type: 'mousePressed', x: expect.closeTo(100, -1), y: expect.closeTo(150, -1), button: 'left' }),
    expect.objectContaining({ kind: 'mouse', type: 'mouseReleased', x: expect.closeTo(100, -1), y: expect.closeTo(150, -1) }),
    expect.objectContaining({ kind: 'mouse', type: 'mouseWheel', deltaY: 120 }),
    expect.objectContaining({ kind: 'key', type: 'keyDown', text: 'A' }),
    { kind: 'back' },
    { kind: 'reload' },
  ]))
  await page.getByRole('button', { name: 'DevTools' }).click()
  await expect(page.getByTitle('Chromium DevTools')).toHaveAttribute('src', /devtools_app\.html\?[^#]*[?&]?ws=.*view%3De2e$/)
  await expect(page).toHaveURL(/\/browser$/)
  await input.locator('..').getByRole('button', { name: 'Back', exact: true }).click()
  await expect(page).toHaveURL(loadState().baseURL + '/')

  await page.goto(loadState().baseURL + '/BROWSER/')
  const back = page.getByRole('button', { name: 'Back', exact: true })
  await expect(back).toHaveCount(1)
  await expect(input.locator('..').getByRole('button', { name: 'Back', exact: true })).toBeVisible()
})

test('a page that loads keeps its size', async ({ page }) => {
  await interceptRuntime(page)
  const commands: { kind: string }[] = []
  let tell = (_state: object) => {}
  await page.routeWebSocket(/\/api\/browser\/stream\?pane=/, (stream) => {
    tell = (state) => stream.send(JSON.stringify({ kind: 'state', control: true, url: 'https://example.test/', view: 'e2e', ...state }))
    stream.onMessage((message) => { commands.push(JSON.parse(String(message))) })
    tell({ loading: false })
  })
  await authenticate(page)
  await sidebar(page).getByRole('link', { name: 'Browser', exact: true }).click()
  const sizes = () => commands.filter(({ kind }) => kind === 'resize')
  await expect.poll(sizes).toHaveLength(1)
  // A click is handled after the frame in which a changed layout would have sent its resize.
  const reload = async (times: number) => {
    await page.getByRole('button', { name: 'Reload' }).click()
    await expect.poll(() => commands.filter(({ kind }) => kind === 'reload').length).toBe(times)
  }
  const loading = page.getByRole('status').filter({ hasText: 'Loading…' })
  tell({ loading: true })
  await expect(loading).toBeInViewport({ ratio: 1 })
  await reload(1)
  tell({ loading: false })
  await expect(loading).toHaveCount(0)
  await reload(2)
  expect(sizes()).toHaveLength(1)
})

test('the bar wears each palette, with no scene behind it and an address that can be read', async ({ page }) => {
  await interceptRuntime(page)
  await page.routeWebSocket(/\/api\/browser\/stream\?pane=/, (stream) => {
    stream.send(JSON.stringify({ kind: 'state', url: 'https://example.test/', control: true }))
  })
  await authenticate(page)
  await sidebar(page).getByRole('link', { name: 'Browser', exact: true }).click()
  await expect(page.getByRole('textbox', { name: 'URL' })).toHaveValue('https://example.test/')
  for (const palette of Object.keys(PALETTES)) {
    await page.evaluate((name) => { document.documentElement.dataset.palette = name }, palette)
    for (const theme of ['light', 'dark'] as const) {
      await setTheme(page, theme)
      await page.waitForTimeout(400) // the colours fade
      const seen = await page.evaluate(() => {
        const style = (selector: string) => getComputedStyle(document.querySelector(selector)!)
        const probe = document.body.appendChild(document.createElement('div'))
        probe.style.backgroundImage = 'linear-gradient(90deg, var(--bar-1), var(--bar-2) 55%, var(--bar-3))'
        const tint = getComputedStyle(probe).backgroundImage
        probe.remove()
        const light = (color: string) => {
          const [r, g, b] = color.match(/[\d.]+/g)!.slice(0, 3).map((part) => Number(part) / 255)
            .map((c) => (c <= 0.04045 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4))
          return 0.2126 * r + 0.7152 * g + 0.0722 * b
        }
        const address = style('[data-browser-bar] input')
        const [high, low] = [light(address.color), light(address.backgroundColor)].sort((a, b) => b - a)
        const cove = document.querySelector('.cove')
        const solid = (color: string) => color.startsWith('rgb(')
        const bar = style('[data-browser-bar]').backgroundImage
        return {
          tinted: tint !== 'none' && bar === tint,
          solid: solid(style('section[data-fill-page]').backgroundColor) && solid(address.backgroundColor) && !/rgba|transparent/.test(bar),
          readable: (high + 0.05) / (low + 0.05) >= 4.5,
          scene: !!cove && getComputedStyle(cove).display !== 'none',
        }
      })
      expect(seen, `${palette} ${theme}`).toEqual({ tinted: true, solid: true, readable: true, scene: false })
    }
  }
})

test('offers Browser in Search and in the split picker when installed', async ({ page }) => {
  await interceptRuntime(page)
  await page.routeWebSocket(/\/api\/browser\/stream\?pane=/, (stream) => {
    stream.send(JSON.stringify({ kind: 'state', url: 'https://example.test/', control: true }))
  })
  await authenticate(page)
  await page.getByRole('button', { name: search }).click()
  await page.getByRole('combobox', { name: search }).fill('Browser')
  await expect(page.getByRole('option', { name: 'Browser', exact: true })).toBeVisible()
  await page.keyboard.press('Escape')
  await page.keyboard.press('Alt+Shift+KeyD')
  await pick(page, 'Browser')
  await expect(inPane(page, 'Browser').getByRole('textbox', { name: 'URL' })).toHaveValue('https://example.test/')
})

test('opens the stream in a restored Browser tab only when selected and only with a usable runtime', async ({ page }) => {
  let usable = false
  await interceptRuntime(page, () => ({ ...INSTALLED, usable, reason: usable ? '' : 'Chromium needs repair.' }))
  const visits: number[] = []
  await page.routeWebSocket(/\/api\/browser\/stream\?pane=/, (stream) => {
    visits.push(1)
    stream.send(JSON.stringify({ kind: 'state', url: 'https://example.test/', control: true }))
  })
  await page.addInitScript(() => {
    if (window.parent !== window) return
    sessionStorage.setItem('sessionbay-workspace', JSON.stringify({
      current: 2, first: 1,
      tabs: [{ id: 2, number: 1, tree: 1, focused: 1 }, { id: 4, number: 2, tree: 3, focused: 3 }],
      panes: { '1': { href: '/' }, '3': { href: '/browser' } },
    }))
  })
  // In a restored workspace, Overview lives in the first pane.
  await page.goto(loadState().baseURL)
  await expect(inPane(page, 'Overview').getByRole('heading', { name: 'Overview', exact: true })).toBeVisible()
  await expect(sidebar(page).getByRole('link', { name: 'Browser', exact: true })).toHaveCount(0)
  expect(visits).toHaveLength(0)
  await tabs(page).nth(1).getByRole('button', { name: 'Tab 2', exact: true }).click()
  const restored = inPane(page, 'Browser')
  await expect(restored.getByRole('status')).toHaveText('Chromium needs repair.')
  expect(visits).toHaveLength(0)

  usable = true
  await tabs(page).nth(0).getByRole('button', { name: 'Tab 1', exact: true }).click()
  await expect(sidebar(page).getByRole('link', { name: 'Browser', exact: true })).toBeVisible()
  expect(visits).toHaveLength(0)
  await tabs(page).nth(1).getByRole('button', { name: 'Tab 2', exact: true }).click()
  await expect(restored.getByRole('textbox', { name: 'URL' })).toHaveValue('https://example.test/')
  expect(visits).toHaveLength(1)
})

test('keeps Browser out of the split picker and gates the direct URL without Chromium', async ({ page }) => {
  await interceptRuntime(page, () => ({ supported: true, installed: false, usable: false, offered: '1.0' }))
  const visits: number[] = []
  await page.routeWebSocket(/\/api\/browser\/stream\?pane=/, () => { visits.push(1) })
  const { baseURL } = await authenticate(page)
  await page.keyboard.press('Alt+Shift+KeyD')
  await expect(picker(page)).toBeFocused()
  await picker(page).fill('Browser')
  await expect(page.getByRole('option', { name: 'Browser', exact: true })).toHaveCount(0)

  await page.evaluate(() => sessionStorage.removeItem('sessionbay-workspace'))
  await page.goto(baseURL + '/browser')
  await expect(page.getByRole('link', { name: 'Manage Chromium in Settings' })).toBeVisible()
  await page.getByRole('link', { name: 'Manage Chromium in Settings' }).click()
  await expect(page.getByRole('button', { name: 'Install Chromium 1.0' })).toBeVisible()
  expect(visits).toHaveLength(0)
})

test.describe('on a phone', () => {
  test.use({ viewport: { width: 320, height: 700 }, isMobile: true, hasTouch: true })

  test('hides Browser in Search and refuses a direct route even with Chromium installed', async ({ page }) => {
    await interceptRuntime(page)
    const visits: number[] = []
    await page.routeWebSocket(/\/api\/browser\/stream\?pane=/, () => { visits.push(1) })
    const { baseURL } = await authenticate(page)
    await page.getByRole('button', { name: search }).tap()
    await page.getByRole('combobox', { name: search }).fill('Browser')
    await expect(page.getByRole('option', { name: 'Browser', exact: true })).toHaveCount(0)
    await page.goto(baseURL + '/browser')
    const status = page.getByText('Browser is available on desktop.')
    await expect(status).toBeVisible()
    const box = (await status.boundingBox())!
    expect(box.x + box.width).toBeLessThanOrEqual(320)
    expect(box.y + box.height).toBeLessThanOrEqual(700)
    expect(visits).toHaveLength(0)
  })
})
