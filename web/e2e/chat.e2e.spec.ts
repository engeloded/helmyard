import { expect, test, type Page } from '@playwright/test'
import { randomUUID } from 'node:crypto'
import * as fs from 'node:fs'
import {
  DEVICES,
  INTERRUPTED,
  capturePane,
  chatOfEachTest,
  claudeFile,
  claudeTalk,
  codexTalk,
  claudeWriter,
  fromEnd,
  launch,
  log,
  now,
  photo,
  typeIn,
  viewers,
  windowSize,
  type Talk,
} from './chat-talk'

// Reading a session's conversation: it follows the agent, also into the next one after /clear.

for (const [device, options] of DEVICES) {
  test.describe(`chat on a ${device}`, () => {
    // A request of the service worker would pass the test by.
    test.use({ ...options, serviceWorkers: 'block' })
    const { open, visit } = chatOfEachTest()

    for (const [agent, start] of [['Claude', claudeTalk], ['Codex', codexTalk]] as const) {
      test(`${agent}: shows the conversation, follows it and keeps the choice`, async ({ page }) => {
        const talk: Talk = await start()
        talk.user('Please fix the bikes')
        talk.agent('I look at **bookings** first.\n\n```sql\nSELECT 1;\n```\n\n<img src=x onerror="document.title=\'pwned\'">')
        await visit(page, talk)
        await expect(log(page).getByText('Please fix the bikes')).toBeVisible()
        await expect(log(page).locator('strong', { hasText: 'bookings' })).toBeVisible()
        await expect(log(page).locator('img')).toHaveCount(0)
        // The message and the reply each say when they were written.
        await expect(log(page).locator('time')).toHaveCount(2)
        await expect(page.locator('.xterm')).toHaveCount(0)
        await expect.poll(() => viewers(talk.tmux)).toBe('')

        // Half a line is no message yet.
        const written = fs.readFileSync(talk.file, 'utf8').trimEnd().split('\n').at(-1)!
        // A time that cannot be read costs the time alone, not the reply.
        const next = written.replace(/I look at.*?first\./, 'Now the refunds.').replace(/"timestamp":"[^"]*"/, '"timestamp":"soon"')
        talk.raw(next.slice(0, 90))
        await page.waitForTimeout(1500)
        await expect(log(page).getByText('Now the refunds.')).toHaveCount(0)
        talk.raw(`${next.slice(90)}\n`)
        await expect(log(page).getByText('Now the refunds.')).toHaveCount(1)
        // It ends the agent's message now, so only the user's time is left.
        await expect(log(page).locator('time')).toHaveCount(1)

        await page.reload()
        await expect(log(page).getByText('Please fix the bikes')).toHaveCount(1)
        await page.getByRole('button', { name: 'Terminal', exact: true }).click()
        await expect(page.locator('.xterm-screen')).toBeVisible()
        await expect.poll(() => viewers(talk.tmux)).not.toBe('')
        await page.reload()
        await expect(page.locator('.xterm-screen')).toBeVisible()
      })
    }

    test('what is written stays, and a message the agent cannot take comes back', async ({ page }) => {
      const talk = await claudeTalk()
      talk.user('first')
      talk.line('user', INTERRUPTED)
      await open(page, talk)
      const box = page.getByRole('textbox', { name: 'Message' })
      await box.click()
      await page.keyboard.type('one')
      await page.keyboard.press(device === 'desktop' ? 'Shift+Enter' : 'Enter')
      await page.keyboard.type('two')
      await page.locator('input[type=file]').setInputFiles(photo)
      await expect(page.getByRole('img', { name: 'Photo to send' })).toBeVisible()
      await page.reload()
      await expect(box).toHaveValue('one\ntwo')
      await expect(page.getByRole('img', { name: 'Photo to send' })).toBeVisible()
      // The rig's agent draws no message box, so nothing may be typed.
      const before = capturePane(talk.tmux)
      await page.getByRole('button', { name: 'Send' }).click()
      await expect(box).toHaveValue('')
      await expect(page.getByText(/message box of the agent is not on its screen/)).toBeVisible({ timeout: 20_000 })
      await expect(box).toHaveValue('one\ntwo')
      expect(capturePane(talk.tmux)).toBe(before)
    })

    test('older messages load without a jump, a gap or a repeat', async ({ page }) => {
      const talk = await claudeTalk()
      for (let n = 0; n < 200; n++) (n % 10 ? talk.agent : talk.user)(`message ${n} ${'word '.repeat(30)}`)
      await open(page, talk)
      await expect(log(page).getByText('message 199 ')).toBeVisible()
      expect(await fromEnd(page)).toBeLessThan(3)
      expect(await log(page).locator('[data-row]').count()).toBeLessThan(200)

      // What is on screen stays where it is while older ones come in above it.
      await page.route(/chat\?before=/, async (route) => {
        await new Promise((done) => setTimeout(done, 800))
        await route.continue()
      })
      await log(page).evaluate((el) => { el.scrollTop = 900 })
      const place = () => log(page).evaluate((el) => {
        const top = el.getBoundingClientRect().top
        const row = [...el.querySelectorAll('[data-row]')].find((r) => r.getBoundingClientRect().top >= top + 60)!
        return { id: row.getAttribute('data-row')!, y: Math.round(row.getBoundingClientRect().top - top) }
      })
      const before = await place()
      const count = await log(page).locator('[data-row]').count()
      await expect.poll(() => log(page).locator('[data-row]').count()).toBeGreaterThan(count)
      const y = await log(page).locator(`[data-row="${before.id}"]`).evaluate((row) => Math.round(row.getBoundingClientRect().top - row.closest('[role=log]')!.getBoundingClientRect().top))
      expect(Math.abs(y - before.y)).toBeLessThanOrEqual(2)

      // A message that arrives meanwhile does not take the reader away.
      talk.agent('a late one')
      await expect(log(page).getByText('a late one')).toHaveCount(1)
      expect(await fromEnd(page)).toBeGreaterThan(500)

      await expect(async () => {
        await log(page).evaluate((el) => { el.scrollTop = 0 })
        await expect(log(page).getByText('message 0 ')).toHaveCount(1, { timeout: 500 })
      }).toPass()
      const shown = await log(page).locator('[data-row]').evaluateAll((rows) => rows.map((r) => Number(r.textContent!.match(/message (\d+) /)?.[1] ?? 200)))
      expect(shown).toEqual(Array.from({ length: 201 }, (_, n) => n))

      await page.getByRole('button', { name: 'Go to the latest message' }).click()
      await expect(log(page).getByText('a late one')).toBeInViewport()
    })

    test('/clear moves on to the new conversation', async ({ page }) => {
      const talk = await claudeTalk()
      talk.user('the old one')
      await open(page, talk)
      await expect(log(page).getByText('the old one')).toBeVisible()
      const next = randomUUID()
      const file = claudeFile(next)
      claudeWriter(file).user('the new one')
      typeIn(talk.tmux, next)
      await expect(log(page).getByText('the new one')).toBeVisible({ timeout: 15_000 })
      await expect(log(page).getByText('the old one')).toHaveCount(0)
    })

    test('a lost connection says so, and the chat goes on after it', async ({ page }) => {
      const talk = await claudeTalk()
      talk.user('first')
      await open(page, talk)
      await expect(log(page).getByText('first')).toBeVisible()
      const chats = /\/api\/sessions\/[^/]+\/chat/
      await page.route(chats, (route) => route.abort())
      await expect(page.getByText('Not up to date. Trying again…')).toBeVisible()
      talk.agent('written meanwhile')
      await page.unroute(chats)
      await expect(log(page).getByText('written meanwhile')).toHaveCount(1, { timeout: 15_000 })
      await expect(page.getByText('Not up to date. Trying again…')).toHaveCount(0)
    })

    test('an agent that draws no message box is starting, with the way to its terminal', async ({ page }) => {
      const session = await launch('codex')
      await open(page, session)
      await expect(page.getByText('Starting the agent…')).toBeVisible()
      await expect(page.locator('.xterm')).toHaveCount(0)
      await log(page).getByRole('button', { name: 'Open Terminal' }).click()
      await expect(page.locator('.xterm-screen')).toBeVisible()
    })

    test('after /clear Chat waits for the first message without touching the terminal', async ({ page }) => {
      const talk = await claudeTalk()
      talk.user('the old one')
      await visit(page, talk)
      await expect(log(page).getByText('the old one')).toBeVisible()
      // While nobody has the terminal open, the daemon gives it room once. A browser would bring its own size.
      const room = '80x400'
      await expect.poll(() => windowSize(talk.tmux)).toEqual(room)
      const next = randomUUID()
      typeIn(talk.tmux, next)
      await expect.poll(() => capturePane(talk.tmux)).toContain(next)
      const shown = capturePane(talk.tmux)
      await expect(log(page).getByText(/The conversation has not started yet/)).toBeVisible({ timeout: 15_000 })
      await page.waitForTimeout(1500)
      await expect(page.locator('.xterm')).toHaveCount(0)
      expect(viewers(talk.tmux)).toBe('')
      expect(windowSize(talk.tmux)).toEqual(room)
      expect(capturePane(talk.tmux)).toBe(shown)
      claudeWriter(claudeFile(next)).user('the new one')
      await expect(log(page).getByText('the new one')).toBeVisible({ timeout: 15_000 })
    })

    const longTalk = async (count: number) => {
      const talk = await claudeTalk()
      for (let n = 0; n < count; n++) (n % 10 ? talk.agent : talk.user)(`message ${n} ${'word '.repeat(30)}`)
      return talk
    }
    const numbers = (page: Page) => log(page).locator('[data-row]').evaluateAll((rows) => rows.map((r) => Number(r.textContent!.match(/message (\d+) /)?.[1])))
    const jump = (page: Page, to: 'start' | 'end') => log(page).evaluate((el, end) => { el.scrollTop = end ? el.scrollHeight : 0 }, to === 'end')
    const consecutive = (all: number[]) => all.every((n, i) => i === 0 || n === all[i - 1] + 1)

    test('End leads to the end from far up, without a gap', async ({ page }) => {
      const talk = await longTalk(900)
      await open(page, talk)
      await expect(log(page).getByText('message 899 ')).toBeVisible()
      await expect(async () => {
        await jump(page, 'start')
        expect((await numbers(page))[0]).toBe(0)
      }).toPass({ timeout: 60_000 })
      expect(await numbers(page)).not.toContain(899)
      await expect(page.getByText('The latest messages are not loaded')).toBeVisible()

      const seen = new Set<number>()
      await expect(async () => {
        await jump(page, 'end')
        for (const n of await log(page).evaluate((el) => {
          const box = el.getBoundingClientRect()
          return [...el.querySelectorAll('[data-row]')].filter((r) => r.getBoundingClientRect().bottom > box.top && r.getBoundingClientRect().top < box.bottom).map((r) => Number(r.textContent!.match(/message (\d+) /)?.[1]))
        })) seen.add(n)
        const held = await numbers(page)
        expect(consecutive(held)).toBe(true)
        expect(held.at(-1)).toBe(899)
        expect(await fromEnd(page)).toBeLessThan(3)
      }).toPass({ timeout: 60_000 })
      // It did not fly past what it loaded on the way.
      expect(seen.size).toBeGreaterThan(10)
      talk.agent('message 900 is new')
      await expect(log(page).getByText('message 900 is new')).toBeInViewport()
    })

    test('a conversation full of calls is read in both directions, and then left alone', async ({ page }) => {
      // Closed groups of calls are so low that both ends of all that is held are near.
      if (device === 'desktop') await page.setViewportSize({ width: 1280, height: 1400 })
      const talk = await claudeTalk()
      const TEXTS = 100
      for (let n = 0; n < TEXTS; n++) {
        talk.agent(`message ${n} here`)
        for (let i = 0; i < 20; i++) {
          talk.line('assistant', [{ type: 'tool_use', id: `toolu_${n}_${i}`, name: 'Bash', input: { command: 'make' } }])
          talk.line('user', [{ type: 'tool_result', tool_use_id: `toolu_${n}_${i}`, content: 'ok' }])
        }
      }
      let pages = 0
      page.on('request', (request) => { if (/\/chat\?(before|after)=/.test(request.url())) pages++ })
      await open(page, talk)
      await expect(log(page).getByText(`message ${TEXTS - 1} here`)).toBeVisible()
      const texts = async () => (await numbers(page)).filter((n) => !Number.isNaN(n))
      const quiet = async (where: string) => {
        await page.waitForTimeout(2500) // for what is on its way
        const following = (await page.getByText('The latest messages are not loaded').count()) === 0
        const before = pages
        await page.waitForTimeout(4000)
        // Following the end asks once a second for what is new.
        expect(pages - before, where).toBeLessThanOrEqual(following ? 5 : 0)
        expect(consecutive(await texts())).toBe(true)
      }
      await quiet('at the end')
      // Up until more than 600 entries were read.
      for (let n = 0; n < 15; n++) {
        await log(page).evaluate((el) => { el.scrollTop = 300 })
        await jump(page, 'start')
        await page.waitForTimeout(200)
      }
      for (const share of [0.7, 0.5, 0.3]) {
        await log(page).evaluate((el, at) => { el.scrollTop = el.scrollHeight * at }, share)
        await quiet(`at ${share}`)
      }
      await expect(async () => {
        await log(page).evaluate((el) => { el.scrollTop = 300 })
        await jump(page, 'start')
        expect((await texts())[0]).toBe(0)
      }).toPass({ timeout: 60_000 })
      await quiet('at the start')
      await log(page).evaluate((el) => { el.scrollTop = 400 })
      await quiet('a little below the start')
      await expect(async () => {
        await jump(page, 'end')
        expect((await texts()).at(-1)).toBe(TEXTS - 1)
        expect(await fromEnd(page)).toBeLessThan(3)
      }).toPass({ timeout: 60_000 })
      await expect(page.getByText('The latest messages are not loaded')).toHaveCount(0)
      await quiet('at the end again')
    })

    test('very long groups of calls fill the screen by themselves, and still lead to the start', async ({ page }) => {
      if (device === 'desktop') await page.setViewportSize({ width: 1280, height: 1400 })
      const talk = await claudeTalk()
      const TEXTS = 20
      for (let n = 0; n < TEXTS; n++) {
        talk.agent(`message ${n} here`)
        talk.raw(Array.from({ length: 200 }, (_, i) => [
          { type: 'assistant', message: { role: 'assistant', content: [{ type: 'tool_use', id: `toolu_${n}_${i}`, name: 'Bash', input: { command: 'make' } }] } },
          { type: 'user', message: { role: 'user', content: [{ type: 'tool_result', tool_use_id: `toolu_${n}_${i}`, content: 'ok' }] } },
        ].map((line) => `${JSON.stringify({ uuid: randomUUID(), timestamp: now(), ...line })}\n`).join('')).join(''))
      }
      let pages = 0
      page.on('request', (request) => { if (/\/chat\?before=/.test(request.url())) pages++ })
      await open(page, talk)
      const texts = async () => (await numbers(page)).filter((n) => !Number.isNaN(n))
      // As much as the page can hold.
      await expect.poll(async () => (await texts()).length, { timeout: 30_000 }).toBeGreaterThanOrEqual(6)
      await page.waitForTimeout(2500)
      const read = pages
      await page.waitForTimeout(3000)
      expect(pages).toBe(read)
      const older = page.getByRole('button', { name: 'Load older messages' })
      await expect(async () => {
        if (await older.isVisible()) await older.click({ timeout: 1000 })
        await log(page).evaluate((el) => { el.scrollTop = 0 })
        await page.waitForTimeout(100)
        expect((await texts())[0]).toBe(0)
      }).toPass({ intervals: [50], timeout: 60_000 })
      await page.waitForTimeout(3000)
      expect((await texts())[0]).toBe(0)
      await page.getByRole('button', { name: 'Go to the latest message' }).click()
      await expect(log(page).getByText(`message ${TEXTS - 1} here`)).toBeVisible()
    })

    test('the start stays put while the conversation grows', async ({ page }) => {
      const talk = await longTalk(590)
      await open(page, talk)
      await expect(async () => {
        await jump(page, 'start')
        expect((await numbers(page))[0]).toBe(0)
      }).toPass({ timeout: 60_000 })
      for (let n = 590; n < 640; n++) talk.agent(`message ${n} more`)
      await expect(page.getByText('The latest messages are not loaded')).toBeVisible()
      await page.waitForTimeout(2500)
      expect((await numbers(page))[0]).toBe(0)
      await expect(log(page).getByText('message 0 ')).toBeInViewport()
      await page.getByRole('button', { name: 'Go to the latest message' }).click()
      await expect(log(page).getByText('message 639 more')).toBeInViewport()
    })

    test('opening the last calls keeps their row in place', async ({ page }) => {
      const talk = await longTalk(30)
      for (let n = 0; n < 40; n++) {
        talk.line('assistant', [{ type: 'tool_use', id: `toolu_${n}`, name: 'Bash', input: { command: `make part-${n}` } }])
        talk.line('user', [{ type: 'tool_result', tool_use_id: `toolu_${n}`, content: 'ok' }])
      }
      await open(page, talk)
      const group = log(page).getByRole('button', { name: /40 commands/ })
      await expect(group).toBeInViewport()
      const before = (await group.boundingBox())!.y
      await group.click()
      await expect(log(page).getByText('make part-0', { exact: true })).toBeInViewport()
      expect(Math.abs((await group.boundingBox())!.y - before)).toBeLessThanOrEqual(2)
      await page.waitForTimeout(1500)
      expect(Math.abs((await group.boundingBox())!.y - before)).toBeLessThanOrEqual(2)
      await group.click()
      talk.agent('and done')
      await expect(log(page).getByText('and done')).toBeInViewport()
    })

    test('text is selected and code is copied', async ({ page, context }) => {
      const talk = await claudeTalk()
      talk.agent('Selectable words\n\n```sh\nmake all\nmake test\n```')
      await open(page, talk)
      await log(page).getByText('Selectable words').selectText()
      expect(await page.evaluate(() => getSelection()!.toString())).toBe('Selectable words')
      if (device === 'desktop') {
        await log(page).getByRole('button', { name: 'Copy this code' }).click()
        expect(await page.evaluate(() => navigator.clipboard.readText())).toBe('make all\nmake test')
      } else {
        await context.grantPermissions(['clipboard-read', 'clipboard-write'])
        await log(page).getByRole('button', { name: 'Copy this code' }).tap()
        expect(await page.evaluate(() => navigator.clipboard.readText())).toBe('make all\nmake test')
      }
    })
  })
}
