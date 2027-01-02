import { expect, test, type Page } from '@playwright/test'
import {
  DESKTOP,
  PHONE,
  INTERRUPTED,
  asksOnScreen,
  chatButton,
  chatOfEachTest,
  claudeTalk,
  fromEnd,
  log,
  needsPermission,
  photo,
  sessionURL,
  smallTargets,
} from './chat-talk'
import { STORAGE_ENV } from './state'
import { kill } from './helpers'

// Chat where room is short, and under a finger.

test.describe('chat where room is short', () => {
  test.use({ ...PHONE, serviceWorkers: 'block' })
  const { visit } = chatOfEachTest()
  const open = async (page: Page) => {
    const talk = await claudeTalk()
    talk.user('Build it')
    talk.line('assistant', [{ type: 'tool_use', id: 'toolu_1', name: 'Bash', input: { command: 'make' } }])
    talk.line('user', [{ type: 'tool_result', tool_use_id: 'toolu_1', content: 'ok' }])
    talk.line('assistant', [{ type: 'text', text: 'It is built.' }])
    await visit(page, talk)
    await expect(log(page).getByText('Build it')).toBeVisible()
  }

  for (const [name, viewport] of [['upright', { width: 390, height: 664 }], ['on its side', { width: 844, height: 390 }]] as const) {
    test(`a phone held ${name} has buttons for a finger`, async ({ page }) => {
      await page.setViewportSize(viewport)
      await open(page)
      await log(page).getByRole('button', { name: /1 command/ }).tap()
      expect(await smallTargets(page)).toEqual([])
    })
  }

  for (const viewport of [{ width: 750, height: 170 }, { width: 390, height: 330 }]) {
    test(`beside a keyboard, ${viewport.width}x${viewport.height}, Send and the photos stay in reach`, async ({ page }) => {
      await page.setViewportSize(viewport)
      const talk = await claudeTalk()
      talk.user('A question from before')
      talk.entry('assistant', { stop_reason: 'end_turn', content: [{ type: 'text', text: 'An answer.\n\n'.repeat(30) }] })
      await visit(page, talk)
      await expect(log(page).getByText('An answer.').last()).toBeVisible()
      const box = page.getByRole('textbox', { name: 'Message' })
      await box.fill(Array.from({ length: 9 }, (_, n) => `line ${n}`).join('\n'))
      const width = (await box.boundingBox())!.width
      await page.locator('input[type=file]').setInputFiles(Array.from({ length: 6 }, (_, i) => ({ ...photo, name: `photo-${i}.png` })))
      const photos = page.getByRole('list', { name: 'Photos to send' })
      await expect(photos.getByAltText('Photo to send')).toHaveCount(6)
      expect(await photos.getByRole('listitem').evaluateAll((items) => items.map((item) => item.getBoundingClientRect().top - items[0].getBoundingClientRect().top))).toEqual(Array(6).fill(0))
      expect((await box.boundingBox())!.width).toBeCloseTo(width)
      await page.getByRole('button', { name: 'Send', exact: true }).click({ trial: true })
      await expect(page.getByRole('button', { name: 'Send', exact: true })).toBeInViewport({ ratio: 1 })
      await expect(page.getByRole('button', { name: /^Back to your message/ })).toBeHidden()
      const remove = photos.getByRole('button', { name: 'Remove the photo' })
      await remove.last().click()
      await expect(remove).toHaveCount(5)
    })
  }

  test('large text on a narrow phone covers nothing', async ({ page }) => {
    await page.setViewportSize({ width: 320, height: 568 })
    await page.addInitScript(() => addEventListener('DOMContentLoaded', () => { document.documentElement.style.fontSize = '200%' }))
    await open(page)
    const status = (await page.locator('[data-chat] [role=status] span').filter({ hasText: /Working|Waiting/ }).boundingBox())!
    const button = (await page.getByRole('button', { name: 'Stop' }).boundingBox())!
    expect(status.width).toBeGreaterThan(80)
    expect(status.x + status.width <= button.x || status.y + status.height <= button.y).toBe(true)
    expect(button.x + button.width).toBeLessThanOrEqual(320)
  })
})

// The same page under a finger. Chromium clicks after a tap that WebKit, the engine of an iPhone,
// takes for none, and a mouse says nothing about either.
for (const engine of ['webkit', 'chromium'] as const) {
  test(`everything in Chat answers to a finger in ${engine}`, async ({ playwright }) => {
    test.setTimeout(120_000)
    const talk = await claudeTalk()
    for (let n = 0; n < 12; n++) talk.agent(`message ${n} ${'word '.repeat(40)}`)
    talk.user('Build it')
    talk.line('assistant', [{ type: 'tool_use', id: 'toolu_1', name: 'Bash', input: { command: 'make part-0' } }])
    talk.line('user', [{ type: 'tool_result', tool_use_id: 'toolu_1', content: 'ok' }])
    talk.agent('Now this:\n\n```sh\nmake all\n```')
    const browser = await playwright[engine].launch()
    try {
      const context = await browser.newContext({ ...PHONE, storageState: process.env[STORAGE_ENV], serviceWorkers: 'block', ...(engine === 'chromium' && { permissions: ['clipboard-read', 'clipboard-write'] }) })
      context.setDefaultTimeout(15_000)
      const page = await context.newPage()
      const button = (name: string | RegExp) => page.getByRole('button', { name, exact: true })
      const box = page.getByRole('textbox', { name: 'Message' })
      const chat = `**/api/sessions/${talk.id}/chat`
      const asked: string[] = []
      await page.route(`${chat}/commands`, (route) => route.fulfill({ json: { commands: [{ name: '/compact', description: 'Free up context' }] } }))
      await page.route(`${chat}/stop`, (route) => {
        asked.push('stop')
        return route.fulfill({ json: { outcome: 'stopped', returned: [] } })
      })
      await page.route(`${chat}/messages`, (route) => {
        const { id, text, photos } = route.request().postDataJSON() as { id: string; text: string; photos: string[] }
        asked.push(`send ${text} ${photos.length}`)
        return route.fulfill({ json: { id, outcome: 'unconfirmed' } })
      })
      await page.goto(sessionURL(talk.id))

      await log(page).getByRole('button', { name: /1 command/ }).tap()
      await expect(log(page).getByText('make part-0', { exact: true })).toBeVisible()
      await log(page).getByRole('button', { name: 'Copy this code' }).tap()
      await expect(log(page).getByRole('button', { name: /^Copied/ })).toBeVisible()
      await log(page).evaluate((el) => { el.scrollTop = 0 })
      await button('Go to the latest message').tap()
      await expect.poll(() => fromEnd(page)).toBeLessThan(3)

      await button('Stop').tap()
      await expect.poll(() => asked).toEqual(['stop'])
      talk.line('user', INTERRUPTED)
      await expect(button('Stop')).toHaveCount(0)

      const addPhoto = async () => {
        // Beside an empty box on a phone there is room for two buttons, and the photos are in the first.
        await button('Commands').tap()
        const chooser = page.waitForEvent('filechooser')
        await button('Add a photo').tap()
        await (await chooser).setFiles(photo)
        await expect(page.getByAltText('Photo to send')).toBeVisible()
      }
      await addPhoto()
      await button('Remove the photo').tap()
      await expect(page.getByAltText('Photo to send')).toHaveCount(0)
      await addPhoto()

      await box.tap()
      await page.keyboard.type('/com')
      await page.getByRole('option', { name: /compact/ }).tap()
      await expect(box).toHaveValue(/^\/compact/)
      await expect(box).toBeFocused()
      await box.fill('hello')
      await button('Send').tap()
      await expect.poll(() => asked).toEqual(['stop', 'send hello 1'])
      // The keyboard of the phone stays open.
      await expect(box).toBeFocused()
      await expect(box).toHaveValue('')
      await button('Edit').tap()
      await expect(box).toHaveValue('hello')
      await button('Send').tap()
      await button('Open Terminal').tap()
      await expect(page.locator('.xterm-screen')).toBeVisible()

      await chatButton(page).tap()
      await expect(log(page)).toBeVisible()
      await button('It arrived').tap()
      await expect(button('It arrived')).toHaveCount(0)
      await button('Terminal').tap()
      await expect(page.locator('.xterm-screen')).toBeVisible()
      await chatButton(page).tap()
      await expect(log(page)).toBeVisible()
      await button('Session actions').tap()
      await expect(page.getByRole('dialog', { name: 'Session actions' })).toBeVisible()

      // Where nothing can be scrolled, older messages come when asked for.
      let older = 0
      await page.route(/\/chat(\?(before=.*|queue=1))?$/, async (route) => {
        const response = await route.fetch()
        const body = await response.json()
        if (route.request().url().includes('before=')) older++
        await route.fulfill({ response, json: { ...body, entries: route.request().url().includes('before=') ? [] : body.entries.slice(-1), older: 'c' } })
      })
      await page.reload()
      await expect(button('Load older messages')).toBeVisible()
      await expect.poll(() => older).toBe(1)
      await button('Load older messages').tap()
      await expect.poll(() => older).toBe(2)
      await page.unrouteAll({ behavior: 'ignoreErrors' })
    } finally {
      await browser.close()
      await kill(talk.id)
    }
  })

  // The card fills the list, so no message is in sight, and the page reads the screen again and again.
  for (const [size, viewport, commands] of [
    ['a phone', PHONE.viewport!, 11],
    ['a small phone', { width: 320, height: 568 }, 11],
    ['a small phone, cut off', { width: 320, height: 568 }, 90],
    ['a phone on its side', { width: 740, height: 342 }, 11],
    ['a desktop', DESKTOP.viewport!, 11],
  ] as const) {
    test(`a long request scrolls as the user does on ${size} in ${engine}`, async ({ playwright }) => {
      const talk = await claudeTalk()
      const browser = await playwright[engine].launch()
      try {
        const touch = size !== 'a desktop'
        for (let n = 0; n < 30; n++) talk.user(`Earlier message ${n}`)
        await asksOnScreen(talk, { permission: Array.from({ length: commands }, (_, i) => `rm -r part-${i}${' and-more'.repeat(6)}`).join('\n') })
        needsPermission(talk)
        const context = await browser.newContext({ ...(touch ? PHONE : DESKTOP), viewport, permissions: [], storageState: process.env[STORAGE_ENV], serviceWorkers: 'block' })
        const page = await context.newPage()
        await page.goto(`${sessionURL(talk.id)}?view=chat`)
        const card = page.getByRole('region', { name: 'Permission request' })
        await expect(card.getByLabel("The agent's screen")).toContainText(`part-${commands - 1}`, { timeout: 15_000 })
        const list = log(page)
        const at = async () => list.evaluate((el) => [el.scrollTop, el.querySelector('[data-asks]')!.getBoundingClientRect().top - el.getBoundingClientRect().top])
        const room = (await list.boundingBox())!
        expect(room.height).toBeGreaterThan(120)
        /** Goes up by a real finger or wheel where the engine has one to give. */
        const up = async (px: number) => {
          const [x, y] = [room.x + room.width / 2, room.y + 56] // below the pinned message
          if (!touch) {
            await page.mouse.move(x, y)
            await page.mouse.wheel(0, -px)
          } else if (engine === 'chromium') {
            const cdp = await context.newCDPSession(page)
            const finger = (type: string, py?: number) => cdp.send('Input.dispatchTouchEvent', { type: type as 'touchStart', touchPoints: py === undefined ? [] : [{ x, y: py }] })
            const reach = Math.min(px + 15, room.height - 66)
            await finger('touchStart', y)
            for (let n = 1; n <= 10; n++) {
              await page.waitForTimeout(30)
              await finger('touchMove', y + (reach * n) / 10)
            }
            await page.waitForTimeout(200)
            await finger('touchEnd')
          } else await list.evaluate((el, by) => el.scrollBy(0, -by), px)
          await page.waitForTimeout(200)
        }
        const stays = async () => {
          const before = await at()
          await page.waitForTimeout(4500) // two readings of the screen, and what the conversation polls
          const after = await at()
          expect(Math.abs(after[0] - before[0]) + Math.abs(after[1] - before[1]), `${before} -> ${after}`).toBeLessThan(2)
          return after[0]
        }
        if (commands < 90) await expect(card.getByRole('button', { name: 'Cancel' })).toHaveAttribute('aria-disabled', 'false')
        await list.evaluate((el) => el.scrollTo(0, el.scrollHeight))
        await page.waitForTimeout(300)
        const end = await stays()
        await up(25)
        const nudged = await stays()
        expect(nudged).toBeLessThan(end - 4)
        await up(80)
        expect(await stays()).toBeLessThan(nudged - 40)
        for (let n = 0; n < 60 && (await at())[1] < 10; n++) await up(200)
        await expect(card.getByRole('heading', { name: 'Permission request' })).toBeInViewport()
        await stays()
        const older = list.getByText('Earlier message 20', { exact: true })
        const inSight = () => older.evaluate((el) => {
          const [box, room] = [el.getBoundingClientRect(), el.closest('[role=log]')!.getBoundingClientRect()]
          return box.top > room.top && box.bottom < room.bottom
        })
        for (let n = 0; n < 60 && !(await inSight()); n++) await up(200)
        await expect(older).toBeInViewport()
        await stays()
      } finally {
        await browser.close()
        await kill(talk.id)
      }
    })
  }

  test(`a request that takes the place of the message box comes into sight in ${engine}`, async ({ playwright }) => {
    const talk = await claudeTalk()
    const browser = await playwright[engine].launch()
    try {
      for (let n = 0; n < 30; n++) talk.user(`Earlier message ${n}`)
      const context = await browser.newContext({ ...DESKTOP, permissions: [], storageState: process.env[STORAGE_ENV], serviceWorkers: 'block' })
      const page = await context.newPage()
      await page.goto(`${sessionURL(talk.id)}?view=chat`)
      await expect(page.getByRole('textbox', { name: 'Message' })).toBeVisible()
      await expect(log(page).getByText('Earlier message 29', { exact: true })).toBeInViewport()
      await asksOnScreen(talk, { permission: Array.from({ length: 11 }, (_, i) => `rm -r part-${i}${' and-more'.repeat(6)}`).join('\n') })
      needsPermission(talk)
      const card = page.getByRole('region', { name: 'Permission request' })
      await expect(card.getByLabel("The agent's screen")).toContainText('part-10', { timeout: 15_000 })
      await expect(card.getByRole('button', { name: 'Cancel' })).toBeInViewport()
      await expect(card.getByRole('heading', { name: 'Permission request' })).toBeInViewport()
    } finally {
      await browser.close()
      await kill(talk.id)
    }
  })
}

test.describe('a turn longer than what the page reads at first', () => {
  test.use({ serviceWorkers: 'block' })
  const { visit } = chatOfEachTest()

  for (const [name, viewport] of [['a phone', { width: 390, height: 664 }], ['a desktop', { width: 1280, height: 800 }]] as const) {
    test(`on ${name} it still has the message that began it, and goes there`, async ({ page }) => {
      await page.setViewportSize(viewport)
      const talk = await claudeTalk()
      talk.user('Build all of it')
      // Far more entries than the page reads to fill the screen.
      for (let n = 0; n < 3100; n++) talk.line('assistant', [{ type: 'text', text: `Step ${n} is done.` }])
      await visit(page, talk)
      await expect(log(page).getByText('Step 3099 is done.')).toBeVisible()
      await page.getByRole('button', { name: 'Back to your message: Build all of it' }).click()
      await expect(log(page).getByText('Build all of it')).toBeInViewport()
      await expect(log(page).getByText('Step 0 is done.')).toBeInViewport()
    })

    // Calls fold into one line, so what follows the message does not fill the screen by itself.
    test(`on ${name} a turn of calls only has what follows the message`, async ({ page }) => {
      await page.setViewportSize(viewport)
      const talk = await claudeTalk()
      talk.user('Build all of it')
      for (let n = 0; n < 1600; n++) {
        talk.line('assistant', [{ type: 'tool_use', id: `toolu_${n}`, name: 'Bash', input: { command: 'make' } }])
        talk.line('user', [{ type: 'tool_result', tool_use_id: `toolu_${n}`, content: 'ok' }])
      }
      talk.line('assistant', [{ type: 'text', text: 'All done.' }])
      await visit(page, talk)
      await expect(log(page).getByText('All done.')).toBeVisible()
      await page.getByRole('button', { name: 'Back to your message: Build all of it' }).click()
      await expect(log(page).getByText('Build all of it')).toBeInViewport()
      // Far more than the one page that begins with the message.
      await expect(log(page).getByRole('button', { name: /Ran [\d,]{3,} commands/ })).toBeInViewport()
    })
  }
})
