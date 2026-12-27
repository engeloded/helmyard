import { expect, test, type Page } from '@playwright/test'
import * as fs from 'node:fs'
import * as path from 'node:path'
import { SCREENS, SHOTS, start, type ModelTalk } from './model-talk'
import { capturePane, sessionURL } from './chat-talk'
import { kill, tmux } from './helpers'
import { STORAGE_ENV } from './state'

// What a session runs with, the button for its model, and how full its conversation is. The
// agents of the rig show a message box and a menu as the real ones do: see fake-model.py.

const keys = (talk: ModelTalk, ...pressed: string[]) => tmux('send-keys', '-t', talk.tmux, ...pressed)
/** Without what has scrolled away, such as a menu that is closed. */
const onScreen = (talk: ModelTalk) => tmux('capture-pane', '-p', '-t', talk.tmux)
const box = (page: Page) => page.getByRole('textbox', { name: 'Message' })
const modelButton = (page: Page, name: string) => page.getByRole('button', { name: `Model: ${name}` })
const line = (page: Page) => page.locator('[data-session-setup]')
const context = (page: Page) => page.locator('[data-chat-context]')

/** What the size of the context covers, or takes the taps of. */
const chipClash = (page: Page) =>
  context(page).evaluate((chip) => {
    const send = [...document.querySelectorAll('button')].find((b) => b.textContent === 'Send')!
    const text = document.querySelector<HTMLElement>('textarea[aria-label="Message"]')!
    const at = (el: Element) => el.getBoundingClientRect()
    const clash: string[] = []
    const box = chip.closest('.glass')!
    const over = (a: DOMRect, b: DOMRect) => a.left < b.right - 0.5 && b.left < a.right - 0.5 && a.top < b.bottom - 0.5 && b.top < a.bottom - 0.5
    if (over(at(chip), at(text))) clash.push('the text')
    if (over(at(chip), at(send))) clash.push('Send')
    if (at(chip).top < at(box).top + 1 || at(chip).bottom > at(box).bottom - 1) clash.push('the frame of the box')
    for (let x = at(send).left + 1; x < at(send).right; x += 4) {
      if (chip.contains(document.elementFromPoint(x, at(send).top + 4))) clash.push(`a tap on Send at ${x}`)
    }
    return clash
  })

for (const engine of ['webkit', 'chromium'] as const) {
  for (const agent of ['claude', 'codex'] as const) {
    for (const [screen, options] of Object.entries(SCREENS)) {
      // Each takes long: a phone is WebKit first, a desktop Chromium, and only the usual phone both.
      if (screen !== 'phone' && (screen === 'desktop') !== (engine === 'chromium')) continue
      test(`${agent}: the model on a ${screen} in ${engine}`, async ({ playwright }) => {
        test.setTimeout(120_000)
        const talk = await start(agent)
        const { first, second, hidden, mode, limit } = talk.models
        const touch = screen !== 'desktop'
        const browser = await playwright[engine].launch()
        try {
          const ctx = await browser.newContext({ ...options, serviceWorkers: 'block', storageState: process.env[STORAGE_ENV], colorScheme: agent === 'claude' ? 'dark' : 'light' })
          ctx.setDefaultTimeout(15_000)
          const page = await ctx.newPage()
          const press = (what: ReturnType<Page['getByRole']>) => (touch ? what.tap() : what.click())
          const choice = (name: string | RegExp) => page.getByRole(touch ? 'radio' : 'menuitemradio', { name })
          const shot = async (what: string) => {
            if (!SHOTS) return
            await page.waitForTimeout(600) // the sheet slides in
            await page.screenshot({ path: path.join(SHOTS, `model-${agent}-${screen.replaceAll(' ', '-')}-${engine}-${what}.png`) })
          }
          await page.goto(`${sessionURL(talk.id)}?view=chat`)

          // What runs is in sight, without a tap.
          await expect(line(page)).toHaveText(`${touch ? '' : agent === 'claude' ? 'Claude · ' : 'Codex · '}${first} · medium · ${mode}`)
          if (touch) {
            // Each part is there as a whole or not at all, and model and effort always fit.
            const parts = await line(page).evaluate((p) => {
              const { top, bottom, right } = p.getBoundingClientRect()
              return [...p.children].map((el) => ({ at: el.getBoundingClientRect(), text: el.textContent })).map(({ at, text }) => ({ text, there: at.top < bottom && at.bottom > top, whole: at.top >= top - 1 && at.bottom <= bottom + 1 && at.right <= right + 1 }))
            })
            expect(parts.slice(0, 2).map((p) => p.whole)).toEqual([true, true])
            expect(parts.filter((p) => p.there && !p.whole)).toEqual([])
          }
          await expect(line(page)).toBeInViewport()
          await expect(context(page)).toContainText(`84K / ${limit}`)
          await expect(context(page)).toHaveAttribute('data-chat-context', 'calm')
          await shot('idle')
          expect(await chipClash(page)).toEqual([])
          await press(context(page))
          await expect(page.getByText(/^84,000 of .* The agent sums up the conversation at about/)).toBeInViewport({ ratio: 1 })
          await shot('context')
          await press(page.getByRole('log'))
          await expect(page.getByText(/^84,000 of/)).toHaveCount(0)

          // The list is the agent's own. Its menu does not open for that.
          await press(modelButton(page, first))
          await expect(choice(new RegExp(`^${first}`)).first()).toHaveAttribute('aria-checked', 'true')
          await expect(choice('medium')).toHaveAttribute('aria-checked', 'true')
          // The efforts are in sight at once, and stay there while the models scroll.
          const efforts = page.getByRole('group', { name: /^Effort of/ })
          await expect(efforts).toBeInViewport({ ratio: 1 })
          await shot('list')
          const scrolled = await page.locator('[data-models]').evaluate((el) => {
            el.scrollTop = el.scrollHeight
            return { rows: el.clientHeight, more: el.scrollTop }
          })
          expect(scrolled.rows).toBeGreaterThanOrEqual(agent === 'codex' ? 88 : 1)
          await expect(efforts).toBeInViewport({ ratio: 1 })
          expect(onScreen(talk)).not.toMatch(/Select [Mm]odel/)
          await page.reload()
          await expect(modelButton(page, first)).toBeVisible()
          expect(onScreen(talk)).not.toMatch(/Select [Mm]odel/)

          // A choice, below what the menu shows at first.
          await press(modelButton(page, first))
          await press(choice(new RegExp(`^${hidden ?? second}`)))
          await expect(page.getByText(`${hidden ?? second}, in this session only.`)).toBeVisible()
          await expect(line(page)).toContainText(hidden ?? second)
          // Of another model than the last answer was with, the limit is not known yet.
          await expect(context(page)).toHaveText('84K')

          // /model opens the same list. An effort goes with the model that runs.
          await box(page).fill('/model')
          await press(page.getByRole('button', { name: 'Send', exact: true }))
          await press(choice('high'))
          await expect(page.getByText(`${hidden ?? second} with high effort, in this session only.`)).toBeVisible()
          await expect(line(page)).toContainText(`${hidden ?? second} · high`)
          await expect(box(page)).toHaveValue('')
          expect(onScreen(talk)).not.toMatch(/Select [Mm]odel|Switch model/)

          if (agent === 'claude') {
            // What the agent may do is there too. One that asks less has to be confirmed.
            const modes = page.getByRole('group', { name: 'Permission mode' })
            await press(modelButton(page, hidden ?? second))
            await modes.scrollIntoViewIfNeeded()
            await expect(modes).toBeInViewport({ ratio: 1 })
            await shot('modes')
            await press(choice('Plan'))
            await expect(page.getByText('Plan, until the agent is started again.')).toBeVisible()
            await expect(line(page)).toContainText('plan mode')
            await press(modelButton(page, hidden ?? second))
            await expect(choice('Plan')).toHaveAttribute('aria-checked', 'true')
            await press(choice('Auto'))
            await expect(modes.getByRole('alert')).toContainText('Auto asks you less')
            await shot('mode-sure')
            expect(onScreen(talk)).toContain('plan mode on')
            await press(choice('Switch to Auto'))
            await expect(line(page)).toContainText('auto mode')
            expect(onScreen(talk)).toContain('auto mode on')
          }

          // Text in the terminal is in the way, and the page says so.
          keys(talk, '-l', 'half a word')
          await expect.poll(() => capturePane(talk.tmux)).toContain('half a word')
          await press(modelButton(page, hidden ?? second))
          await press(choice(new RegExp(`^${second}`)))
          await expect(page.getByText(/holds text that was not sent/)).toBeVisible()
          await shot('not-now')
          expect(capturePane(talk.tmux)).toContain('half a word')
          await page.keyboard.press('Escape')
          keys(talk, 'C-u')

          if (agent === 'claude') {
            keys(talk, 'Tab') // the mode changes in Terminal
            await expect(line(page)).toContainText('plan mode')
          }
          talk.answers(agent === 'claude' ? 330_000 : 420_000)
          // The limit of the model that answered is not that of the one chosen since.
          await expect(context(page)).toHaveText(agent === 'claude' ? /^330K \/ / : '420K')
          await expect(context(page)).toHaveAttribute('data-chat-context', agent === 'claude' ? 'near' : 'calm')
          await shot('near')
          expect(fs.existsSync(`${talk.file}.default`), 'a model became the default of all sessions').toBe(false)
        } finally {
          await browser.close()
          await kill(talk.id)
        }
      })
    }
  }
}

test('the size of the context takes no row, also beside a keyboard', async ({ playwright }) => {
  const talk = await start('claude')
  const browser = await playwright.webkit.launch()
  try {
    for (const viewport of [{ width: 390, height: 330 }, { width: 750, height: 170 }, { width: 320, height: 568 }]) {
      const ctx = await browser.newContext({ ...SCREENS.phone, viewport, serviceWorkers: 'block', storageState: process.env[STORAGE_ENV] })
      const page = await ctx.newPage()
      await page.goto(`${sessionURL(talk.id)}?view=chat`)
      await expect(context(page)).toContainText('84K')
      await box(page).focus()
      const height = () => page.getByRole('log').evaluate((el) => el.clientHeight)
      const before = await height()
      await context(page).evaluate((el) => { el.parentElement!.style.display = 'none' })
      expect(await height()).toBe(before)
      const wide = await page.evaluate(() => document.documentElement.scrollWidth)
      expect(wide).toBeLessThanOrEqual(viewport.width)
      await ctx.close()
    }
  } finally {
    await browser.close()
    await kill(talk.id)
  }
})
