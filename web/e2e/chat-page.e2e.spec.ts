import { expect, test, type Page } from '@playwright/test'
import { DEVICES, asksOnScreen, chatOfEachTest, claudeTalk, log, setTheme } from './chat-talk'
import { tabBar } from './tabs'
import { PALETTES } from '../src/lib/palette'

// Chat as a page: one thing scrolls, its header has an edge, nothing is drawn behind the words, its
// text can be made larger, and a page that is zoomed can be moved to every corner.

const LONG = Array.from({ length: 40 }, (_, i) => `Paragraph ${i}. ${'The refund job pays first and records it afterwards. '.repeat(4)}`).join('\n\n')

async function longTalk() {
  const talk = await claudeTalk()
  talk.user('Read the refund job and tell me what it does')
  talk.agent(LONG)
  return talk
}

/** What the user can scroll up and down, apart from what lies in the conversation. */
const scrollers = (page: Page) => page.evaluate(() =>
  [...document.querySelectorAll<HTMLElement>('*')]
    .filter((el) => el.scrollHeight > el.clientHeight && /auto|scroll/.test(getComputedStyle(el).overflowY) && !el.parentElement?.closest('[role=log]') && !el.matches('textarea'))
    .map((el) => el.getAttribute('role') ?? el.id))

interface Seen { x: number; y: number; right: number; bottom: number; scale: number }
const inSight = (page: Page) => page.evaluate((): Seen => {
  const v = visualViewport!
  return { x: v.offsetLeft, y: v.offsetTop, right: innerWidth - v.offsetLeft - v.width, bottom: innerHeight - v.offsetTop - v.height, scale: v.scale }
})

for (const [device, options] of DEVICES) {
  test.describe(device, () => {
    test.use(options)
    const { open } = chatOfEachTest()
    const touch = device === 'phone'
    /** Moves what is below the finger, or the two fingers on a trackpad, by so much. */
    const swipe = async (page: Page, x: number, y: number) => {
      const cdp = await page.context().newCDPSession(page)
      // On the conversation, in every corner of a larger page.
      const at = await page.evaluate(() => ({ x: visualViewport!.width * 0.4, y: visualViewport!.height * 0.3 }))
      if (touch) {
        const finger = (type: 'touchStart' | 'touchMove', part: number) => cdp.send('Input.dispatchTouchEvent', { type, touchPoints: [{ x: at.x + x * (part - 0.5), y: at.y + y * (part - 0.5) }] })
        await finger('touchStart', 0)
        for (let i = 1; i <= 20; i++) {
          await finger('touchMove', i / 20)
          await page.waitForTimeout(16)
        }
        await page.waitForTimeout(120) // no flick
        await cdp.send('Input.dispatchTouchEvent', { type: 'touchEnd', touchPoints: [] })
        await page.waitForTimeout(200)
      } else {
        for (let i = 0; i < 10; i++) await cdp.send('Input.dispatchMouseEvent', { type: 'mouseWheel', ...at, deltaX: -x / 10, deltaY: -y / 10 })
        await page.waitForTimeout(300)
      }
      await cdp.detach()
    }
    const pinch = async (page: Page, scale: number) => {
      const cdp = await page.context().newCDPSession(page)
      await cdp.send('Emulation.setPageScaleFactor', { pageScaleFactor: scale })
      await cdp.detach()
      await expect.poll(async () => (await inSight(page)).scale).toBeCloseTo(scale, 1)
    }

    test('only the conversation scrolls, also while the agent asks', async ({ page }) => {
      const talk = await longTalk()
      await open(page, talk)
      await expect(log(page).getByText('Paragraph 39')).toBeVisible()
      expect(await scrollers(page)).toEqual(['log'])
      await asksOnScreen(talk, { permission: 'touch a' })
      await expect(page.getByRole('region', { name: 'Waiting on the agent’s screen' })).toBeVisible({ timeout: 15_000 })
      expect(await scrollers(page)).toEqual(['log'])
    })

    test('the header has an edge and the words a plain background, in every palette', async ({ page }, info) => {
      const talk = await longTalk()
      await open(page, talk)
      await expect(log(page).getByText('Paragraph 39')).toBeVisible()
      await log(page).evaluate((el) => { el.scrollTop = 300 })
      for (const palette of Object.keys(PALETTES)) {
        await page.evaluate((name) => { document.documentElement.dataset.palette = name }, palette)
        for (const theme of ['light', 'dark'] as const) {
          await setTheme(page, theme)
          await page.waitForTimeout(400) // the colours fade
          const seen = await page.evaluate(() => {
            const header = getComputedStyle(document.querySelector('[data-chat-header]')!)
            const drawn = (el: Element | null, part?: string) => !!el && getComputedStyle(el, part).display !== 'none' && getComputedStyle(el, part).content !== 'none'
            return {
              solid: header.backgroundColor === getComputedStyle(document.documentElement).backgroundColor && !header.backgroundColor.startsWith('rgba'),
              edge: header.borderBottomWidth,
              leaves: [...document.querySelectorAll('.canopy-leaves')].some((el) => drawn(el)),
              light: drawn(document.querySelector('.atmosphere'), '::before'),
            }
          })
          expect(seen, `${palette} ${theme}`).toEqual({ solid: true, edge: '1px', leaves: false, light: false })
          await page.screenshot({ path: info.outputPath(`chat-${palette}-${theme}.png`) })
        }
      }
    })

    test('a page that is pinched larger can be moved to every corner, and then the conversation scrolls', async ({ page }, info) => {
      const talk = await longTalk()
      await open(page, talk)
      await expect(log(page).getByText('Paragraph 39')).toBeVisible()
      await log(page).evaluate((el) => { el.scrollTop = el.scrollHeight / 2 })
      const top = () => log(page).evaluate((el) => el.scrollTop)
      const width = await log(page).evaluate((el) => el.clientWidth)
      await pinch(page, 2)
      expect(await log(page).evaluate((el) => el.clientWidth)).toBe(width)
      for (let i = 0; i < 10; i++) await swipe(page, 140, 0)
      for (let i = 0; i < 10 && (await inSight(page)).y > 1; i++) await swipe(page, 0, 150)
      let seen = await inSight(page)
      expect([seen.x, seen.y].map(Math.round)).toEqual([0, 0])
      const middle = await top()
      await swipe(page, 0, -150)
      expect(await top()).toBeCloseTo(middle, 0)
      expect((await inSight(page)).y).toBeGreaterThan(50)
      for (let i = 0; i < 10; i++) await swipe(page, -140, 0)
      for (let i = 0; i < 10 && (await inSight(page)).bottom > 1; i++) await swipe(page, 0, -150)
      seen = await inSight(page)
      expect([seen.right, seen.bottom].map((n) => Math.abs(Math.round(n)))).toEqual([0, 0])
      await page.screenshot({ path: info.outputPath('zoomed-corner.png') })
      const before = await top()
      await swipe(page, 0, -150)
      expect(await top()).toBeGreaterThan(before + 20)
      await pinch(page, 1)
      expect(await page.evaluate(() => document.querySelectorAll('[data-zoom-held]').length)).toBe(0)
      const plain = await top()
      await swipe(page, 0, 150)
      expect(await top()).toBeLessThan(plain - 100)
      expect(await page.evaluate(() => scrollY)).toBe(0)
    })

    test('the text of Chat gets larger, and stays so', async ({ page }, info) => {
      const talk = await longTalk()
      await open(page, talk)
      const words = log(page).getByText('Paragraph 39')
      await expect(words).toBeVisible()
      const wide = () => words.evaluate((el) => { const r = document.createRange(); r.setStart(el.firstChild!, 0); r.setEnd(el.firstChild!, 12); return r.getBoundingClientRect().width })
      const plain = await wide()
      if (touch) await page.getByRole('button', { name: 'Session actions' }).tap()
      const size = page.getByRole('button', { name: /^Text size/ })
      await size.click()
      await size.click()
      await expect(size).toHaveAccessibleName('Text size 130%, change to 100%')
      if (touch) await page.keyboard.press('Escape')
      // The closed menu takes its entry out of the history, and a step there would abort the reload.
      await expect.poll(() => page.evaluate(() => (history.state as { __layer?: number } | null)?.__layer ?? 0)).toBe(0)
      await page.reload()
      await expect(words).toBeVisible()
      expect((await wide()) / plain).toBeCloseTo(1.3, 1)
      await expect(words).toBeInViewport()
      expect(await scrollers(page)).toEqual(['log'])
      expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true)
      expect(await log(page).evaluate((el) => el.scrollWidth - el.clientWidth)).toBe(0)
      await page.screenshot({ path: info.outputPath('text-130.png') })
    })

    test('the list of commands stays on a low screen, with larger text too', async ({ page }, info) => {
      const talk = await longTalk()
      await page.setViewportSize({ width: touch ? 390 : 1280, height: 300 })
      await page.addInitScript(() => localStorage.setItem('sessionbay-chat-text-size', '130'))
      await open(page, talk)
      if (!touch) await expect(tabBar(page).getByRole('button', { name: 'New tab', exact: true })).toBeVisible()
      const box = page.getByRole('textbox', { name: 'Message' })
      await box.fill('/')
      const list = page.getByRole('listbox', { name: 'Commands' })
      await expect(list.getByRole('option').first()).toBeVisible()
      await page.screenshot({ path: info.outputPath('commands-130.png') })
      const seen = await page.evaluate(() => {
        const [list, chat] = ['[role=listbox]', '[data-chat]'].map((at) => document.querySelector(at)!.getBoundingClientRect())
        return { above: list.top - chat.top, height: list.height }
      })
      expect(seen.above).toBeGreaterThanOrEqual(0)
      expect(seen.height).toBeGreaterThan(44)
      await box.fill(Array.from({ length: 20 }, (_, i) => `line ${i}`).join('\n'))
      await expect(page.getByRole('button', { name: 'Send', exact: true })).toBeInViewport({ ratio: 0.9 })
      if (touch) expect(await scrollers(page)).toEqual(['log']) // with a mouse a window this low scrolls as a whole
    })

    if (!touch) {
      // What 300 and 400 percent leave of a screen of 1280 by 860.
      for (const viewport of [{ width: 427, height: 287 }, { width: 320, height: 215 }]) {
        test(`everything is reached with ${viewport.width} by ${viewport.height} left by the browser's zoom`, async ({ page }, info) => {
          await page.setViewportSize(viewport)
          const talk = await longTalk()
          await open(page, talk)
          await expect(log(page)).toBeVisible()
          const reached = async (name: string, target: ReturnType<Page['locator']>) => {
            await target.scrollIntoViewIfNeeded()
            await expect(target, name).toBeInViewport({ ratio: 0.9 })
          }
          await reached('box', page.getByRole('textbox', { name: 'Message' }))
          await reached('send', page.getByRole('button', { name: 'Send', exact: true }))
          await reached('terminal', page.getByRole('button', { name: 'Terminal', exact: true }))
          await reached('back', page.getByRole('button', { name: 'Back', exact: true }))
          expect(await log(page).evaluate((el) => el.clientHeight)).toBeGreaterThan(40)
          await page.screenshot({ path: info.outputPath('small.png') })
          await page.goto(new URL('/settings', page.url()).href)
          await reached('last', page.getByRole('main').getByRole('link').last())
          expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true)
        })
      }
    }
  })
}
