import { expect, test, type Page } from '@playwright/test'
import * as fs from 'node:fs'
import * as http from 'node:http'
import type { AddressInfo } from 'node:net'
import * as path from 'node:path'
import { SCREENS, SHOTS, start, type ModelTalk } from './model-talk'
import { capturePane, sessionURL, typeIn } from './chat-talk'
import { kill, tmux } from './helpers'
import { config, makeRun } from './setup'
import { STATE_ENV, STORAGE_ENV } from './state'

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
          const close = async () => {
            await page.keyboard.press('Escape')
            await expect(page.getByRole(touch ? 'dialog' : 'menu', { name: /^Model/ })).toHaveCount(0)
          }
          const shot = async (what: string) => {
            if (!SHOTS) return
            await page.waitForTimeout(600) // the sheet slides in
            await page.screenshot({ path: path.join(SHOTS, `model-${agent}-${screen.replaceAll(' ', '-')}-${engine}-${what}.png`) })
          }
          await page.goto(`${sessionURL(talk.id)}?view=chat`)

          // What runs is in sight, without a tap.
          await expect(line(page)).toHaveText(`${touch ? '' : `${agent}-talk · `}${first} · medium · ${mode}`)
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
          const textarea = (await box(page).boundingBox())!
          const frame = (await page.locator('[data-chat-box] .glass').boundingBox())!
          expect(textarea.width).toBeGreaterThan(frame.width * 0.9)
          for (const control of [modelButton(page, first), context(page), page.getByRole('button', { name: 'Send', exact: true })]) {
            expect((await control.boundingBox())!.y).toBeGreaterThanOrEqual(textarea.y + textarea.height - 1)
          }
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
          await expect(page.locator('[data-model-now]')).toHaveText(`Current: ${first} · medium effort`)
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
          if (agent === 'claude') {
            // What the agent asks is the user's to answer. Going back changes nothing.
            const asked = page.getByRole('alert').filter({ hasText: 'Switch model?' })
            await expect(asked).toContainText('slower and use more tokens')
            await expect(asked).toContainText('the full history gets re-read')
            await expect(choice(`Yes, switch to ${hidden ?? second}`)).toBeInViewport({ ratio: 1 })
            // It stays in the list over several looks at the screen, which keeps it meanwhile.
            await page.waitForTimeout(6000)
            await expect(asked).toBeVisible()
            await expect(page.locator('[data-anchor="dialog"]')).toHaveCount(0)
            await expect(page.locator('textarea[aria-label="Message"]')).toHaveCount(1)
            await shot('asks')
            expect(onScreen(talk)).toContain('Switch model?')
            await press(choice('No, go back'))
            await expect(asked).toHaveCount(0)
            await expect(choice(new RegExp(`^${first}`)).first()).toHaveAttribute('aria-checked', 'true')
            await press(choice(new RegExp(`^${hidden ?? second}`)))
            await press(choice(`Yes, switch to ${hidden ?? second}`))
          }
          // It stays open for the next choice. Escape closes it.
          await expect(page.getByText('Applied.')).toBeVisible()
          await expect(choice(new RegExp(`^${hidden ?? second}`)).first()).toHaveAttribute('aria-checked', 'true')
          await close()
          await expect(page.getByText(`${hidden ?? second}, in this session only.`)).toBeVisible()
          await expect(line(page)).toContainText(hidden ?? second)
          // Of another model than the last answer was with, the limit is not known yet.
          await expect(context(page)).toHaveText('84K')

          // The page reads the switch from the conversation too. Loaded again it has done so, which the
          // choice of an effort goes by: without that, it would not tell a later answer of another model.
          await page.reload()
          await expect(line(page)).toContainText(hidden ?? second)

          // /model opens the same list. An effort goes with the model that runs.
          await box(page).fill('/model')
          await press(page.getByRole('button', { name: 'Send', exact: true }))
          // The list begins at the model that runs, and says which one that is wherever it is scrolled to.
          await expect(choice(new RegExp(`^${hidden ?? second}`)).first()).toBeInViewport({ ratio: 0.9 })
          await expect(page.locator('[data-model-now]')).toContainText(`Current: ${hidden ?? second}`)
          await shot('current')
          await press(choice('high'))
          await expect(page.getByText('Applied.')).toBeVisible()
          await close()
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
            await expect(page.getByText('Applied.')).toBeVisible()
            await expect(choice('Plan')).toHaveAttribute('aria-checked', 'true')
            await close()
            await expect(page.getByText('Plan, until the agent is started again.')).toBeVisible()
            await expect(line(page)).toContainText('Plan')
            await press(modelButton(page, hidden ?? second))
            await expect(choice('Plan')).toHaveAttribute('aria-checked', 'true')
            await press(choice('Auto'))
            await expect(modes.getByRole('alert')).toContainText('Auto asks you less')
            await shot('mode-sure')
            expect(onScreen(talk)).toContain('plan mode on')
            await press(choice('Switch to Auto'))
            await expect(page.getByText('Applied.')).toBeVisible()
            await close()
            await expect(line(page)).toContainText('Auto')
            expect(onScreen(talk)).toContain('auto mode on')
          }

          // Text in the terminal is in the way of Codex's command, and the page says so. Claude has a key.
          keys(talk, '-l', 'half a word')
          await expect.poll(() => capturePane(talk.tmux)).toContain('half a word')
          await press(modelButton(page, hidden ?? second))
          await press(choice(new RegExp(`^${second}`)))
          await expect(page.getByText(agent === 'claude' ? 'Applied.' : /holds text that was not sent/)).toBeVisible()
          await shot('not-now')
          expect(onScreen(talk)).toContain('half a word')
          await page.keyboard.press('Escape')
          if (agent === 'claude') {
            // The key leaves no note in the conversation: loaded again, the page goes by the screen.
            await page.reload()
            await expect(line(page)).toContainText(second)
          }
          keys(talk, 'C-u')

          if (agent === 'claude') {
            await expect.poll(() => onScreen(talk)).not.toContain('half a word')
            await press(modelButton(page, second))
            await press(choice(new RegExp(`^${hidden ?? second}`)))
            await press(choice(`Yes, switch to ${hidden ?? second}`))
            await expect(page.getByText('Applied.')).toBeVisible()
            await close()
            keys(talk, 'Tab') // the mode changes in Terminal
            await expect(line(page)).toContainText('Plan')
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

for (const agent of ['claude', 'codex'] as const) {
  test(`${agent}: changes the model and effort during an active turn`, async ({ playwright }) => {
    const talk = await start(agent)
    const phone = agent === 'claude'
    const browser = await (phone ? playwright.webkit : playwright.chromium).launch()
    try {
      const ctx = await browser.newContext({ ...SCREENS[phone ? 'phone' : 'desktop'], storageState: process.env[STORAGE_ENV] })
      const page = await ctx.newPage()
      await page.goto(`${sessionURL(talk.id)}?view=chat`)
      const { first, second } = talk.models
      await expect(modelButton(page, first)).toBeVisible()
      if (agent === 'claude') {
        keys(talk, 'BTab')
        await expect(line(page)).toContainText('Auto')
      }
      typeIn(talk.tmux, 'work 45')
      await expect(page.getByRole('log')).toContainText('work 45')
      await expect(page.getByRole('button', { name: 'Stop', exact: true })).toBeVisible()
      await modelButton(page, first).click()
      const choice = (name: string | RegExp) => page.getByRole(phone ? 'radio' : 'menuitemradio', { name })
      await choice(new RegExp(`^${second}`)).click()
      if (agent === 'claude') await choice(`Yes, switch to ${second}`).click()
      await expect(choice(new RegExp(`^${second}`)).first()).toHaveAttribute('aria-checked', 'true')
      await choice('high').click()
      await expect(choice('high')).toHaveAttribute('aria-checked', 'true')
      if (agent === 'claude') {
        await choice('Manual').click()
        await expect(choice('Manual')).toHaveAttribute('aria-checked', 'true')
      }
      await page.keyboard.press('Escape')
      await expect(page.getByRole('button', { name: 'Stop', exact: true })).toBeVisible()
      expect(fs.readFileSync(talk.file, 'utf8')).not.toMatch(/turn_aborted|Request interrupted by user|Answer to work 45/)
    } finally {
      await browser.close()
      await kill(talk.id)
    }
  })
}

test('the context meter stays below the text and beside Send with a keyboard open', async ({ playwright }) => {
  const talk = await start('claude')
  const browser = await playwright.webkit.launch()
  try {
    for (const viewport of [{ width: 390, height: 330 }, { width: 750, height: 170 }, { width: 320, height: 568 }]) {
      const ctx = await browser.newContext({ ...SCREENS.phone, viewport, serviceWorkers: 'block', storageState: process.env[STORAGE_ENV] })
      const page = await ctx.newPage()
      await page.goto(`${sessionURL(talk.id)}?view=chat`)
      await expect(context(page)).toContainText('84K')
      await box(page).focus()
      const text = (await box(page).boundingBox())!
      const meter = (await context(page).boundingBox())!
      const send = (await page.getByRole('button', { name: 'Send', exact: true }).boundingBox())!
      expect(meter.y).toBeGreaterThanOrEqual(text.y + text.height - 1)
      expect(meter.x + meter.width).toBeLessThanOrEqual(send.x)
      expect(meter.y).toBeCloseTo(send.y)
      const wide = await page.evaluate(() => document.documentElement.scrollWidth)
      expect(wide).toBeLessThanOrEqual(viewport.width)
      await ctx.close()
    }
  } finally {
    await browser.close()
    await kill(talk.id)
  }
})

for (const screen of ['phone', 'phone on its side'] as const) {
  test(`the models on a ${screen} are closed with a tap, wherever they are scrolled to`, async ({ playwright }) => {
    const talk = await start('claude')
    const browser = await playwright.webkit.launch()
    try {
      const page = await (await browser.newContext({ ...SCREENS[screen], serviceWorkers: 'block', storageState: process.env[STORAGE_ENV] })).newPage()
      await page.goto(`${sessionURL(talk.id)}?view=chat`)
      await modelButton(page, talk.models.first).tap()
      const sheet = page.getByRole('dialog', { name: 'Model' })
      await expect(sheet.getByRole('group', { name: 'Permission mode' })).toBeAttached()
      const close = sheet.getByRole('button', { name: 'Close' })
      /** Whether a finger on the middle of the button meets it. */
      const inReach = () =>
        close.evaluate((button) => {
          const { left, top, width, height } = button.getBoundingClientRect()
          return button.contains(document.elementFromPoint(left + width / 2, top + height / 2))
        })
      await expect.poll(inReach).toBe(true)
      await sheet.evaluate((el) => {
        for (const part of [el, ...el.querySelectorAll('*')]) part.scrollTop = part.scrollHeight
      })
      expect(await inReach()).toBe(true)
      await expect(page.locator('[data-model-now]')).toBeInViewport({ ratio: 1 })
      await close.tap()
      await expect(sheet).toHaveCount(0)
    } finally {
      await browser.close()
      await kill(talk.id)
    }
  })
}

test('a model that only the gateway has restarts the agent, after a yes', async ({ playwright }) => {
  test.setTimeout(120_000)
  const gateway = http.createServer((_, response) => response.end(JSON.stringify({ data: [{ id: 'claude-opus-5-6' }, { id: 'claude-haiku-5-5' }, { id: 'team/fast-1', display_name: 'Fast One' }] })))
  await new Promise<void>((done) => gateway.listen(0, '127.0.0.1', done))
  const shared = process.env[STATE_ENV]
  const run = await makeRun(() => config())
  const running = (talk: ModelTalk) => {
    const pid = tmux('display-message', '-p', '-t', `=${talk.tmux}:`, '#{pane_pid}').trim()
    const children = fs.readFileSync(`/proc/${pid}/task/${pid}/children`, 'utf8').trim().split(' ').filter(Boolean)
    return [pid, ...children].map((p) => fs.readFileSync(`/proc/${p}/cmdline`, 'utf8').replaceAll('\0', ' ')).join('\n')
  }
  try {
    const env = { ANTHROPIC_BASE_URL: `http://127.0.0.1:${(gateway.address() as AddressInfo).port}`, ANTHROPIC_AUTH_TOKEN: 'SECRET', ANTHROPIC_API_KEY: '', ANTHROPIC_CUSTOM_HEADERS: '' }
    fs.mkdirSync(path.join(run.state.home, '.claude'), { recursive: true })
    fs.writeFileSync(path.join(run.state.home, '.claude', 'settings.json'), JSON.stringify({ env }))
    for (const [engine, options] of [['webkit', SCREENS.phone], ['chromium', SCREENS.desktop]] as const) {
      const talk = await start('claude')
      const conversation = path.basename(talk.file, '.jsonl')
      const touch = engine === 'webkit'
      const browser = await playwright[engine].launch()
      try {
        const page = await (await browser.newContext({ ...options, serviceWorkers: 'block', storageState: run.storage })).newPage()
        const press = (what: ReturnType<Page['getByRole']>) => (touch ? what.tap() : what.click())
        const choice = (name: string | RegExp) => page.getByRole(touch ? 'radio' : 'menuitemradio', { name })
        const shot = async (what: string) => {
          if (!SHOTS) return
          await page.waitForTimeout(600)
          await page.screenshot({ path: path.join(SHOTS, `model-restart-${engine}-${what}.png`) })
        }
        await page.goto(`${sessionURL(talk.id)}?view=chat`)
        await press(modelButton(page, 'Opus 5.6'))
        await expect(choice(/^Fast One/)).toContainText('Restarts the agent')
        await expect(choice(/^Haiku 5.5/)).not.toContainText('Restarts the agent')
        await expect(choice(/^Sonnet 5/)).toHaveCount(0) // the gateway does not serve it
        await press(choice(/^Fast One/))
        await expect(page.getByRole('alert')).toContainText('Fast One needs a restart of the agent')
        await shot('asks')
        expect(running(talk)).not.toContain('--model')
        await press(choice('Restart with Fast One'))
        await page.keyboard.press('Escape')
        await expect(page.getByText('Fast One, in this session only.')).toBeVisible()
        await expect.poll(() => running(talk)).toContain(`--resume ${conversation}`)
        expect(running(talk)).toContain('--model team/fast-1 --effort medium')
        await expect.poll(() => capturePane(talk.tmux)).toContain('talk-ready')
        typeIn(talk.tmux, `model ${talk.file}`)
        await expect(modelButton(page, 'Team/fast 1')).toBeVisible()
        await expect(page.getByRole('log')).toContainText('It is fixed.')
        await press(modelButton(page, 'Team/fast 1'))
        await expect(choice(/^Fast One/)).toHaveAttribute('aria-checked', 'true')
        await shot('after')
        expect(fs.existsSync(`${talk.file}.default`), 'a model became the default of all sessions').toBe(false)
      } finally {
        await browser.close()
        await kill(talk.id)
      }
    }
  } finally {
    await run.teardown()
    process.env[STATE_ENV] = shared
    gateway.close()
  }
})

/** Reports as the plugin in Claude does, with what the agent's process was given for that. */
function reporter(talk: ModelTalk) {
  const pid = tmux('display-message', '-p', '-t', `=${talk.tmux}:`, '#{pane_pid}').trim()
  const children = fs.readFileSync(`/proc/${pid}/task/${pid}/children`, 'utf8').trim().split(' ').filter(Boolean)
  const env = [pid, ...children].map((p) => Object.fromEntries(fs.readFileSync(`/proc/${p}/environ`, 'utf8').split('\0').map((kv) => [kv.split('=')[0], kv.slice(kv.indexOf('=') + 1)]))).find((e) => e.HELMYARD_REPORT_URL)!
  return async (model: string, mode: string) => {
    const body = JSON.stringify({ run: env.HELMYARD_RUN_ID, conversation: path.basename(talk.file, '.jsonl'), model, mode })
    const res = await fetch(env.HELMYARD_REPORT_URL, { method: 'POST', headers: { 'Content-Type': 'application/json', 'X-Helmyard-Report': env.HELMYARD_REPORT_SECRET }, body })
    expect(res.status).toBe(204)
  }
}

test('a model and a mode changed in the terminal are in Chat at once', async ({ playwright }) => {
  test.setTimeout(90_000)
  for (const [engine, options] of [['webkit', SCREENS.phone], ['chromium', SCREENS.desktop]] as const) {
    const talk = await start('claude')
    const browser = await playwright[engine].launch()
    try {
      const reports = reporter(talk)
      const page = await (await browser.newContext({ ...options, serviceWorkers: 'block', storageState: process.env[STORAGE_ENV] })).newPage()
      await page.goto(`${sessionURL(talk.id)}?view=chat`)
      await expect(modelButton(page, 'Opus 5.6')).toBeVisible()
      await reports('claude-fable-5-2', 'plan')
      await expect(modelButton(page, 'Fable 5.2')).toBeVisible()
      await expect(line(page)).toContainText('Plan')
      // The answer that was on its way is of the model before, and does not bring it back.
      talk.answers(85_000)
      await expect(context(page)).toContainText('85K')
      await expect(modelButton(page, 'Fable 5.2')).toBeVisible()
      await expect(line(page)).toBeInViewport()
      expect(await chipClash(page)).toEqual([])
      if (SHOTS) await page.screenshot({ path: path.join(SHOTS, `model-reported-${engine}.png`) })
    } finally {
      await browser.close()
      await kill(talk.id)
    }
  }
})
