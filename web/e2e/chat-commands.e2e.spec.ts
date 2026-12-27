import { expect, test, type Page } from '@playwright/test'
import * as fs from 'node:fs'
import * as path from 'node:path'
import { SCREENS, SHOTS, start } from './model-talk'
import { capturePane, sessionURL } from './chat-talk'
import { kill } from './helpers'
import { STORAGE_ENV } from './state'

// The button for all commands of the session's agent, and what a command leaves on its screen.

const { phone, 'phone on its side': side, desktop } = SCREENS
const VIEWS = { phone, 'narrow phone': { ...phone, viewport: { width: 360, height: 740 } }, 'phone on its side': side, desktop }
const box = (page: Page) => page.getByRole('textbox', { name: 'Message' })

for (const engine of ['webkit', 'chromium'] as const) {
  for (const agent of ['claude', 'codex'] as const) {
    for (const [screen, options] of Object.entries(VIEWS)) {
      // Each takes long: a phone is WebKit first, a desktop Chromium, and only the usual phone both.
      if (screen !== 'phone' && (screen === 'desktop') !== (engine === 'chromium')) continue
      test(`${agent}: the commands on a ${screen} in ${engine}`, async ({ playwright }) => {
        test.setTimeout(150_000)
        const talk = await start(agent)
        for (let i = 0; i < 40; i++) talk.answers(84_000)
        const typed = () => (fs.existsSync(`${talk.file}.typed`) ? fs.readFileSync(`${talk.file}.typed`, 'utf8').trim().split('\n') : [])
        const touch = screen !== 'desktop'
        const browser = await playwright[engine].launch()
        try {
          // The dark one goes on to the commands that change the terminal, so it is the last.
          for (const theme of ['light', 'dark'] as const) {
            const ctx = await browser.newContext({ ...options, serviceWorkers: 'block', storageState: process.env[STORAGE_ENV], colorScheme: theme })
            ctx.setDefaultTimeout(20_000)
            const page = await ctx.newPage()
            const press = (what: ReturnType<Page['getByRole']>) => (touch ? what.tap() : what.click())
            const button = (name: string | RegExp) => page.getByRole('button', { name, exact: typeof name === 'string' })
            const row = (name: string | RegExp) => page.getByRole(touch ? 'button' : 'menuitem', { name })
            const card = (name: string) => page.getByRole('region', { name })
            const shot = async (what: string) => {
              if (!SHOTS) return
              await page.waitForTimeout(600) // the sheet slides in
              await page.screenshot({ path: path.join(SHOTS, `commands-${agent}-${screen.replaceAll(' ', '-')}-${engine}-${theme}-${what}.png`) })
            }
            await page.goto(`${sessionURL(talk.id)}?view=chat`)
            await expect(button('Commands')).toBeVisible()
            await shot('box')
            const at = () => box(page).evaluate((el) => {
              const send = [...document.querySelectorAll('button')].find((b) => b.textContent === 'Send')!.getBoundingClientRect()
              const log = document.querySelector('[role=log]')!
              return {
                width: el.clientWidth, above: el.getBoundingClientRect().bottom <= send.top + 1, send: [send.right, send.bottom].map(Math.round),
                hasFocus: document.activeElement === el, caret: (el as HTMLTextAreaElement).selectionStart, toEnd: Math.round(log.scrollHeight - log.scrollTop - log.clientHeight),
              }
            })
            // The conversation is longer than the screen, and the user reads its end.
            await expect.poll(() => page.getByRole('log').evaluate((el) => el.scrollHeight - el.clientHeight)).toBeGreaterThan(100)
            await press(box(page))
            await box(page).evaluate((el) => el.addEventListener('blur', () => { el.dataset.left = 'yes' }))
            const empty = await at()
            // The size of the context stands beside Send. What the box is for can still be read in full.
            expect(empty.width, 'room in the empty box').toBeGreaterThanOrEqual(85)
            const hint = await box(page).evaluate((el) => {
              const { placeholder, clientWidth } = el as HTMLTextAreaElement
              const style = getComputedStyle(el)
              const pen = document.createElement('canvas').getContext('2d')!
              pen.font = `${style.fontWeight} ${style.fontSize} ${style.fontFamily}`
              return { placeholder, spare: clientWidth - parseFloat(style.paddingLeft) - parseFloat(style.paddingRight) - pen.measureText(placeholder).width }
            })
            expect(hint.placeholder).toMatch(/^Message/)
            expect(hint.spare, 'the hint stands in full').toBeGreaterThanOrEqual(0)
            expect(empty.toEnd).toBeLessThanOrEqual(2)
            const onPhone = screen.includes('phone') && !screen.includes('side')
            // On a phone the text has a row of its own from the first letter on. The box stays in use,
            // so the keyboard stays open, and neither Send nor what the user reads moves away.
            const same = { send: empty.send, hasFocus: true }
            const lefts = async () => Promise.all([button('Commands'), button(/^Model/)].map(async (b) => Math.round((await b.boundingBox())!.x)))
            const before = await lefts()
            const photo = button('Add a photo')
            if (onPhone) await expect(photo).toHaveCount(0)
            await page.keyboard.type('L')
            await expect.poll(at).toMatchObject({ ...same, above: onPhone, caret: 1 })
            await expect.poll(async () => (await at()).toEnd).toBeLessThanOrEqual(2)
            await page.keyboard.type('ook')
            expect(await box(page).inputValue()).toBe('Look')
            expect((await at()).width, 'room for the text').toBeGreaterThan(250)
            // The photos have a button there now, right of the others, which stay where they were.
            await expect(photo).toBeVisible()
            expect(await lefts()).toEqual(before)
            if (onPhone) expect((await photo.boundingBox())!.x).toBeGreaterThan(before[1])
            await shot('word')
            for (let i = 0; i < 4; i++) await page.keyboard.press('Backspace')
            await expect.poll(at).toMatchObject({ ...same, above: false, caret: 0 })
            await expect.poll(async () => (await at()).toEnd).toBeLessThanOrEqual(2)
            await page.keyboard.type('Look')
            await expect.poll(at).toMatchObject({ ...same, above: onPhone, caret: 4 })
            expect(await box(page).evaluate((el) => el.dataset.left)).toBeUndefined()

            await page.locator('input[type=file]').setInputFiles({ name: 'bike.png', mimeType: 'image/png', buffer: await page.screenshot() })
            await expect(button('Remove the photo')).toBeVisible()
            await box(page).fill('Look at the bookings of last week and tell me which of them are double. The picture shows one: both customers have the same bike on the same day, and only one of them can get it.')
            await expect.poll(async () => (await at()).send).toEqual(empty.send)
            await expect.poll(async () => (await at()).toEnd).toBeLessThanOrEqual(2)
            await shot('text-and-photo')
            await press(button('Remove the photo'))
            await box(page).fill('')

            // The agent's own list, the common ones on top. Nothing is typed for it, and no keyboard opens.
            await press(button('Commands'))
            await expect(row(/^\/mcp/)).toBeVisible()
            if (touch) await expect(page.getByRole('searchbox')).not.toBeFocused()
            await expect(row(/^\/hooks/)).toHaveCount(0)
            await shot('menu')
            await press(row(/^Commands\s*\d+$/))
            await expect(row(/^\/hooks/)).toBeVisible()
            for (const gone of [/^\/(exit|quit)/, /^\/fork/]) await expect(row(gone)).toHaveCount(0)
            const small = await row(/^\/hooks/).evaluate((el) => el.getBoundingClientRect().height)
            if (touch) expect(small).toBeGreaterThanOrEqual(44)
            await page.getByRole('searchbox').fill('summar')
            await press(row(/^\/compact/))
            await expect(page.getByText(/uses tokens/)).toBeVisible()
            await shot('asks')
            await page.keyboard.press('Escape')
            await expect(button('Commands')).toBeFocused()

            // One that counts for new sessions says so.
            const find = async (name: string) => {
              await press(button('Commands'))
              await page.getByRole('searchbox').fill(name)
            }
            await find('/fast')
            await press(row(/^\/fast/))
            await expect(page.getByText(/also counts for new sessions/)).toBeVisible()
            await shot('asks-default')
            await page.keyboard.press('Escape')
            // One that can start a turn goes into the box, which the user can write in at once.
            await find('/init')
            if (touch) await row(/^\/init/).tap()
            else {
              await page.keyboard.press('ArrowDown')
              await page.keyboard.press('Enter')
            }
            await expect(box(page)).toHaveValue('/init ')
            await expect(box(page)).toBeFocused()
            await page.keyboard.type('x')
            await expect(box(page)).toHaveValue('/init x')
            await shot('written')
            // The effort is chosen where the model is.
            await box(page).fill('/effort high')
            await press(button('Send'))
            await expect(page.getByRole(touch ? 'dialog' : 'menu', { name: /^Model/ })).toBeVisible()
            await page.keyboard.press('Escape')
            await expect(box(page)).toHaveValue('/effort high')
            const notice = page.getByText(/can’t begin with \/effort/)
            await expect(notice).toBeVisible()
            await shot('kept')
            await box(page).fill('')
            if (theme === 'light') {
              await ctx.close()
              continue
            }
            expect(typed()).toEqual([])

            // One that opens a page, or writes on the screen only.
            await box(page).fill('half a thought')
            await press(button('Commands'))
            const opens = agent === 'claude' ? '/status' : '/mcp'
            await press(row(new RegExp(`^${opens}`)))
            const cardOf = (name: string) => card(name === '/mcp' ? 'MCP servers' : name)
            await expect(cardOf(opens)).toContainText(agent === 'claude' ? 'MCP servers: docs, mail' : 'Failed')
            await expect(box(page).or(page.getByText('half a thought')).first()).toBeAttached()
            await shot('card')
            if (agent === 'claude') {
              // Every tab can be left again, whatever it says about its keys, also while it draws itself anew.
              const key = (name: RegExp | string) => card(opens).getByRole('button', { name })
              for (const has of ['39 more', 'Scanning', 'Sessions: 12', 'Version', '39 more', 'Scanning']) {
                await press(key(/^Right/))
                await expect(card(opens)).toContainText(has)
                for (const name of [/^Left/, /^Right/, 'Close']) await expect(key(name)).toBeInViewport({ ratio: 0.95 })
              }
              await shot('tab')
              await press(button('Commands'))
              await expect(page.getByRole(touch ? 'dialog' : 'menu', { name: 'Commands' }).getByText('Close /status first.')).toBeVisible()
              await expect(row(/^\/mcp/)).toBeDisabled()
              await shot('blocked')
              await page.keyboard.press('Escape')
              // Terminal has a size of its own, and Chat has room again after it.
              await press(button('Terminal').first())
              await page.waitForTimeout(1500)
              // On its side the phone has the switch in a sheet, which closes with the choice.
              if (screen === 'phone on its side') await press(button('Session actions'))
              await press(button('Chat').first())
              await expect(page.getByRole('dialog', { name: 'Session actions' })).toHaveCount(0)
              if (screen === 'phone on its side') await expect(button('Session actions')).toBeFocused()
              await expect(key('Close')).toBeInViewport({ ratio: 0.95 })
            }
            await press(cardOf(opens).getByRole('button', { name: 'Close' }))
            await expect(cardOf(opens)).toHaveCount(0)
            // The same command shows the same again.
            await press(button('Commands'))
            await press(row(new RegExp(`^${opens}`)))
            await expect(cardOf(opens)).toBeVisible()
            await press(cardOf(opens).getByRole('button', { name: 'Close' }))
            await expect(cardOf(opens)).toHaveCount(0)
            await expect(box(page)).toHaveValue('half a thought')
            if (agent === 'claude') expect(capturePane(talk.tmux)).toContain('bypass permissions on')

            // Not from Chat, or only when the user is sure.
            await box(page).fill(agent === 'claude' ? '/exit' : '/quit')
            await press(button('Send'))
            await expect(page.getByText(/Use it in Terminal/)).toBeVisible()
            if (agent === 'claude') {
              await box(page).fill('exit')
              await expect(page.getByText(/Use it in Terminal/)).toHaveCount(0)
              await press(button('Send'))
              await expect(page.getByText(/Use it in Terminal/)).toBeVisible()
            }
            await box(page).fill('/fork')
            await press(button('Send'))
            await expect(page.getByText(/^\/fork: /)).toBeVisible()
            await shot('confirm')
            expect(typed()).toEqual([opens, opens])
            await press(button('Run /fork'))
            await expect.poll(typed).toEqual([opens, opens, '/fork'])

            if (agent === 'claude') {
              // An editor keeps the screen, and the page does not claim that it closed.
              await box(page).fill('/notes')
              await press(button('Send'))
              await expect(card('/notes')).toContainText('# Notes')
              await press(card('/notes').getByRole('button', { name: 'Close' }))
              await expect(card('/notes')).toContainText('Close it in Terminal')
              await expect(card('/notes').getByRole('button', { name: 'Close' })).toHaveCount(0)
              await shot('editor')
            }
            await ctx.close()
          }
        } finally {
          await browser.close()
          await kill(talk.id)
        }
      })
    }
  }
}
