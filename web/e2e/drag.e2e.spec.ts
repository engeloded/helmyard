import { test, expect, type Locator, type Page } from '@playwright/test'
import { inTerminal, kill, launch, loadState, type SessionRow } from './helpers'
import { box, inPane, paneOf, panes, sidebar, tabs } from './tabs'

// Drag and drop of sessions, pages, panes and tabs, with real drags of the mouse.

let harbour: SessionRow
let bakery: SessionRow

// Or a service worker answers before the routes below.
test.use({ serviceWorkers: 'block' })

test.beforeAll(async () => {
  harbour = await launch('shell', 'Harbour drag')
  bakery = await launch('shell', 'Bakery drag')
})
test.afterAll(async () => {
  for (const session of [harbour, bakery]) await kill(session.id)
})

interface Point {
  x: number
  y: number
}

const HARBOUR = 'Harbour drag'
const BAKERY = 'Bakery drag'
const zone = (page: Page) => page.locator('[data-drop-zone]')
const layer = (page: Page) => page.locator('[data-drop-layer]')
const row = (page: Page, session: SessionRow) => sidebar(page).locator(`[data-session="${session.id}"] a`).first()

async function open(page: Page) {
  // The entries for Pull requests, the Editor and the Browser are there with these only.
  const runtime = { supported: true, installed: true, usable: true, version: '1.0', offered: '1.0' }
  await page.route('**/api/browser/runtime', (route) => route.fulfill({ json: runtime }))
  await page.route('**/healthz', async (route) => {
    const response = await route.fetch()
    const json = await response.json()
    await route.fulfill({ response, json: { ...json, github: 'on', editor: { ...json.editor, installed: true } } })
  })
  await inTerminal(page, harbour, bakery)
  await page.goto(`${loadState().baseURL}/sessions/${harbour.id}`)
  await expect(page.locator('.xterm')).toBeVisible()
}

/** A point of an element, by parts of its width and height. */
async function at(target: Locator, x = 0.5, y = 0.5): Promise<Point> {
  // A row of the sidebar is drawn anew when its session changes, and has no place for that moment.
  const found = { x: 0, y: 0, width: 0, height: 0 }
  await expect(async () => {
    const now = await target.boundingBox()
    expect(now).not.toBeNull()
    Object.assign(found, now)
  }).toPass()
  return { x: found.x + found.width * x, y: found.y + found.height * y }
}

/** Presses on the source, moves to the point and stays there. */
async function hold(page: Page, source: Locator, to: Point, x = 0.5) {
  const from = await at(source, x)
  await page.mouse.move(from.x, from.y)
  await page.mouse.down()
  await page.mouse.move(from.x + 12, from.y + 8, { steps: 4 })
  await page.mouse.move(to.x, to.y, { steps: 12 })
  await page.mouse.move(to.x + 1, to.y + 1)
}

async function drag(page: Page, source: Locator, to: Point, says?: string, x?: number) {
  await hold(page, source, to, x)
  if (says) await expect(zone(page)).toHaveText(says)
  await page.mouse.up()
  await expect(layer(page)).toHaveCount(0)
}

/** Harbour on the left and Bakery on the right, by a drag of its row. */
async function openTwo(page: Page) {
  await open(page)
  await drag(page, row(page, bakery), await at(page.locator('#main-content'), 0.9), 'Split right')
  await expect(panes(page)).toHaveCount(2)
  await expect(inPane(page, BAKERY).locator('.xterm')).toBeVisible()
  await expect(inPane(page, HARBOUR).locator('.xterm')).toBeVisible()
}

const handle = (page: Page, name: string) => inPane(page, name).locator('[data-drag-pane] h1')
const mark = (page: Page, name: string) => paneOf(page, name).locator('iframe').evaluate((frame: HTMLIFrameElement) => Object.assign(frame.contentWindow!, { marked: true }))
const isMarked = (page: Page, name: string) => paneOf(page, name).locator('iframe').evaluate((frame: HTMLIFrameElement) => 'marked' in frame.contentWindow!)

test('a session of the sidebar splits the page, and Esc leaves everything as it was', async ({ page }) => {
  await open(page)
  await hold(page, row(page, bakery), await at(page.locator('#main-content'), 0.1))
  await expect(zone(page)).toHaveText('Split left')
  await page.keyboard.press('Escape')
  await page.mouse.up()
  await expect(layer(page)).toHaveCount(0)
  await expect(page.locator('iframe')).toHaveCount(0)
  await expect(page).toHaveURL(new RegExp(harbour.id))

  await drag(page, row(page, bakery), await at(page.locator('#main-content'), 0.1), 'Split left')
  await expect(panes(page)).toHaveCount(2)
  expect((await box(page, BAKERY)).x).toBeLessThan((await box(page, HARBOUR)).x)
})

for (const name of ['Overview', 'History', 'Pull requests', 'Editor', 'Browser', 'Settings']) {
  test(`${name} is dragged from the navigation to a side`, async ({ page }) => {
    await open(page)
    const link = sidebar(page).getByRole('link', { name, exact: true })
    await drag(page, link, await at(page.locator('#main-content'), 0.9), 'Split right')
    await expect(panes(page)).toHaveCount(2)
    await expect(paneOf(page, name)).toBeVisible()
    expect((await box(page, name)).x).toBeGreaterThan((await box(page, HARBOUR)).x)
  })
}

test('what is dragged is a card with its name, not its address', async ({ page }) => {
  // No browser shows a page the picture of a drag, so this hears what it is given.
  await page.addInitScript(() => {
    const original = DataTransfer.prototype.setDragImage
    DataTransfer.prototype.setDragImage = function (image, x, y) {
      const { width, height } = image.getBoundingClientRect()
      const name = image.querySelector('.truncate')?.textContent
      Object.assign(window.top!, { dragCard: { name, isDrawn: width > 60 && height > 30 } })
      original.call(this, image, x, y)
    }
  })
  const card = () => page.evaluate(() => (window as { dragCard?: unknown }).dragCard)
  await openTwo(page)
  expect(await card()).toEqual({ name: BAKERY, isDrawn: true })
  const main = await at(page.locator('#main-content'), 0.9)
  const drags: [Locator, string, number][] = [
    [sidebar(page).getByRole('link', { name: 'History', exact: true }), 'History', 0.5],
    [handle(page, HARBOUR), HARBOUR, 0.2],
    [tabs(page).first(), 'Tab 1', 0.3],
  ]
  for (const [source, name, x] of drags) {
    await hold(page, source, main, x)
    await expect.poll(card).toEqual({ name, isDrawn: true })
    await page.keyboard.press('Escape')
    await page.mouse.up()
    await expect(layer(page)).toHaveCount(0)
  }
  await expect(page.locator('[data-drag-card]')).toHaveCount(0)
})

test('a pane is dragged by its header to a side and swapped, and its frame stays', async ({ page }) => {
  await openTwo(page)
  await mark(page, BAKERY)
  await mark(page, HARBOUR)
  await drag(page, handle(page, BAKERY), await at(paneOf(page, HARBOUR), 0.08), 'Split left', 0.2)
  await expect.poll(async () => (await box(page, BAKERY)).x < (await box(page, HARBOUR)).x).toBe(true)
  await drag(page, handle(page, BAKERY), await at(paneOf(page, HARBOUR)), 'Swap', 0.2)
  await expect.poll(async () => (await box(page, BAKERY)).x > (await box(page, HARBOUR)).x).toBe(true)
  expect(await isMarked(page, BAKERY)).toBe(true)
  expect(await isMarked(page, HARBOUR)).toBe(true)
})

test('a pane becomes a tab, tabs change places and a tab joins another', async ({ page }) => {
  await openTwo(page)
  await mark(page, BAKERY)
  const bar = page.locator('[data-tab-bar]')
  await drag(page, handle(page, BAKERY), await at(bar, 0.9), undefined, 0.2)
  await expect(tabs(page)).toHaveCount(2)
  await expect(paneOf(page, BAKERY)).toBeVisible()
  await expect(panes(page)).toHaveCount(1)
  expect(await isMarked(page, BAKERY)).toBe(true)

  await drag(page, tabs(page).nth(1), await at(tabs(page).nth(0), 0.2), undefined, 0.3)
  await expect(tabs(page).nth(0)).toContainText('Tab 2')

  await tabs(page).nth(0).click({ button: 'right' })
  await page.getByRole('menuitem', { name: 'Move right' }).click()
  await expect(tabs(page).nth(1)).toContainText('Tab 2')

  await tabs(page).getByRole('button', { name: /^Tab 1/ }).click()
  await drag(page, tabs(page).nth(1), await at(paneOf(page, HARBOUR), 0.5, 0.92), 'Split down', 0.3)
  await expect(tabs(page)).toHaveCount(1)
  await expect(panes(page)).toHaveCount(2)
  expect((await box(page, BAKERY)).y).toBeGreaterThan((await box(page, HARBOUR)).y)
  expect(await isMarked(page, BAKERY)).toBe(true)
})

test('something held over a tab shows it', async ({ page }) => {
  await openTwo(page)
  await page.getByRole('button', { name: 'New tab', exact: true }).first().click()
  await expect(tabs(page)).toHaveCount(2)
  await hold(page, row(page, bakery), await at(tabs(page).nth(0), 0.4))
  await expect(paneOf(page, HARBOUR)).toBeVisible()
  const place = await at(paneOf(page, HARBOUR))
  await page.mouse.move(place.x, place.y, { steps: 8 })
  await expect(zone(page)).toHaveText('Open here')
  await page.keyboard.press('Escape')
  await page.mouse.up()
  await expect(layer(page)).toHaveCount(0)
})

test('a button moves a pane to a new tab', async ({ page }) => {
  await openTwo(page)
  await inPane(page, BAKERY).getByRole('button', { name: 'Move to a new tab' }).click()
  await expect(tabs(page)).toHaveCount(2)
  await expect(panes(page)).toHaveCount(1)
  await expect(paneOf(page, BAKERY)).toBeVisible()
})

test('a tab dropped in the gap between two others goes there', async ({ page }) => {
  await open(page)
  const more = page.locator('[data-tab-bar]').getByRole('button', { name: 'New tab' })
  await more.click()
  await expect(tabs(page)).toHaveCount(2)
  await more.click()
  await expect(tabs(page)).toHaveCount(3)
  const { x, y, width, height } = (await tabs(page).nth(0).boundingBox())!
  await drag(page, tabs(page).nth(2), { x: x + width + 1, y: y + height / 2 }, undefined, 0.3)
  await expect(tabs(page).nth(1)).toContainText('Tab 3')
})
