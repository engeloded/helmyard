import { expect, test, type Page } from '@playwright/test'
import { createHmac, randomUUID } from 'node:crypto'
import * as fs from 'node:fs'
import * as path from 'node:path'
import { DESKTOP, DEVICES, PHONE, chatOfEachTest, claudeTalk, codexTalk, endsTurn, fromEnd, log, now, smallTargets, type Talk } from './chat-talk'
import { kill, loadState } from './helpers'
import { STORAGE_ENV } from './state'

// What Claude writes while it writes it, and copying whole messages.

/** Reports a message piece by piece, as Claude's hook does at the daemon's own address, and returns what was reported. */
function writes(talk: { id: string; file: string }) {
  const message = { hook_event_name: 'MessageDisplay', session_id: path.basename(talk.file, '.jsonl'), message_id: randomUUID() }
  const { apiURL, env } = loadState()
  const key = Buffer.from(fs.readFileSync(path.join(env.SESSIONBAY_DATA_DIR, 'draft-key'), 'utf8'), 'hex')
  const secret = createHmac('sha256', key).update(talk.id).digest('hex')
  let index = 0
  return async (delta: string, final = false) => {
    const body = JSON.stringify({ ...message, index: index++, final, delta })
    const res = await fetch(`${apiURL}/api/sessions/${talk.id}/chat/draft`, { method: 'POST', headers: { 'Content-Type': 'application/json', 'X-SessionBay-Draft': secret }, body })
    expect(res.status).toBe(204)
  }
}

/** Looks at each frame where a line is, and how often it is there, until it is told to stop. */
async function watchLine(page: Page, text: string) {
  await log(page).evaluate((el, wanted) => {
    const seen: { top: number; count: number; fromEnd: number; row: number }[] = []
    const rows: (Element | null)[] = []
    const look = () => {
      const lines = Array.from(el.querySelectorAll('li, p')).filter((line) => line.textContent === wanted)
      const row = lines[0]?.closest('[data-row]') ?? null
      if (!rows.includes(row)) rows.push(row)
      seen.push({ top: lines[0]?.getBoundingClientRect().top ?? NaN, count: lines.length, fromEnd: el.scrollHeight - el.scrollTop - el.clientHeight, row: rows.indexOf(row) })
      frame = requestAnimationFrame(look)
    }
    let frame = requestAnimationFrame(look)
    Object.assign(window, { seenLine: () => (cancelAnimationFrame(frame), seen) })
  }, text)
  return () => page.evaluate(() => (window as any).seenLine() as { top: number; count: number; fromEnd: number; row: number }[])
}

/** Copies messages of both sides, with a finger or a mouse, and looks at what a paste brings. */
async function copiesMessages(page: Page, talk: Talk, agent: 'Claude' | 'Codex', touch: boolean) {
  const long = Array.from({ length: 6000 }, (_, i) => `Line ${i} of *mine*`).join('\n')
  const answer = '## Fixed\n\nTwo customers can no longer book **one** bike:\n\n- `Book` asks the database\n- a test holds it'
  talk.user(long)
  talk.agent('Looking at the bookings first.')
  if (agent === 'Claude') {
    talk.raw(`${JSON.stringify({ type: 'assistant', uuid: randomUUID(), timestamp: now(), message: { role: 'assistant', content: [{ type: 'tool_use', id: 'toolu_1', name: 'Bash', input: { command: 'go test ./...' } }] } })}\n`)
  } else {
    talk.raw(`${JSON.stringify({ timestamp: now(), type: 'event_msg', payload: { type: 'item_completed', item: { type: 'CommandExecution', id: 'c1', cwd: loadState().work, status: 'completed', command: ['bash', '-lc', 'go test ./...'], parsed_cmd: [], aggregated_output: 'ok\n', exit_code: 0 } } })}\n`)
  }
  talk.agent(answer)
  talk.user('Thanks.\n  And the *docs*?')
  talk.agent('They are next.')
  await page.route(/chat\/entry/, async (route) => {
    await new Promise((done) => setTimeout(done, 1500))
    await route.continue()
  })
  await page.goto(`${loadState().baseURL}/sessions/${talk.id}?view=chat`)
  await expect(log(page).getByText('They are next.')).toBeInViewport()

  const copy = (words: string) => log(page).locator('[data-row]').filter({ hasText: words }).getByRole('button', { name: /^Copy (your|this) message$/ })
  /** Presses as far from the middle as a finger may. */
  const press = async (button: ReturnType<typeof copy>) => {
    await expect(log(page).getByText('Copied')).toBeHidden() // of the copy before
    const box = (await button.boundingBox())!
    const [x, y] = [box.x + box.width / 2, box.y + box.height / 2]
    if (touch) await page.touchscreen.tap(x - 12, y - 13)
    else await page.mouse.click(x, y)
  }
  const pasted = async () => {
    await page.evaluate(() => document.body.append(Object.assign(document.createElement('textarea'), { id: 'paste-here', style: 'position:fixed;top:0;left:0;height:20px' })))
    const field = page.locator('#paste-here')
    await field.focus()
    await page.keyboard.press('ControlOrMeta+V')
    await expect(field).not.toHaveValue('')
    const text = await field.inputValue()
    await field.evaluate((el) => el.remove())
    return text
  }
  const shoot = async (name: string) => {
    for (const theme of ['light', 'dark']) {
      await page.evaluate((theme) => { document.documentElement.classList.remove('light', 'dark'); document.documentElement.classList.add(theme) }, theme)
      await page.waitForTimeout(500) // the colours fade
      await page.screenshot({ path: test.info().outputPath(`${touch ? 'phone' : 'desktop'}-${theme}-${name}-${agent}.png`) })
    }
  }

  if (touch) {
    expect(await smallTargets(page)).toEqual([])
    await expect(copy('They are next.')).toHaveCSS('opacity', '1')
  } else {
    await page.mouse.move(0, 0)
    await expect(copy('Fixed')).toHaveCSS('opacity', '0')
    await log(page).getByText('a test holds it').hover()
    await expect(copy('Fixed')).toHaveCSS('opacity', '1')
    await expect(copy('They are next.')).toHaveCSS('opacity', '0')
    await copy('They are next.').focus()
    await page.keyboard.press('Shift+Tab')
    await page.keyboard.press('Tab')
    await expect(copy('They are next.')).toHaveCSS('opacity', '1')
  }
  await shoot('copy')

  // Nothing moves, and the end is still followed.
  const row = log(page).getByText('a test holds it')
  const before = (await row.boundingBox())!.y
  await press(copy('Fixed'))
  await expect(log(page).getByText('Copied')).toBeVisible()
  expect((await row.boundingBox())!.y).toBe(before)
  await shoot('copied')
  expect(await pasted()).toBe(answer)
  await press(copy('And the *docs*?'))
  await expect(log(page).getByText('Copied')).toBeVisible()
  expect(await pasted()).toBe('Thanks.\n  And the *docs*?')
  talk.agent('One more thing.')
  await expect(log(page).getByText('One more thing.')).toBeInViewport()

  if (touch) {
    // Where the last line of a text reaches under the button, a link in it still opens.
    talk.agent('See [the page](https://example.invalid/).')
    const link = log(page).getByRole('link', { name: 'the page' })
    await expect(link).toBeInViewport()
    const reached = await link.evaluate((el) => {
      el.style.float = 'right'
      const box = el.getBoundingClientRect()
      const button = el.closest('[data-row]')!.querySelector('button')!.getBoundingClientRect()
      return [box.bottom > button.top - 16, document.elementFromPoint(button.x + button.width / 2, box.bottom - 3) === el]
    })
    expect(reached).toEqual([true, true])
  }

  // Of this one the page has only the start.
  const mine = copy('Line 0 of *mine*')
  await mine.evaluate((el) => el.scrollIntoView({ block: 'center' }))
  await page.waitForTimeout(300)
  await press(mine)
  await expect(log(page).getByText('Copying…')).toBeVisible()
  await expect(log(page).getByText('Copied')).toBeVisible()
  expect(await pasted()).toBe(long)

  // A page without TLS has no such clipboard, and the older command works only in a tap.
  await page.evaluate(() => Object.defineProperty(navigator, 'clipboard', { configurable: true, value: undefined }))
  await expect(mine).toBeVisible()
  await press(mine)
  const again = log(page).getByRole('button', { name: 'Copy now' })
  await expect(again).toBeVisible()
  await shoot('copy-now')
  await press(again)
  await expect(log(page).getByText('Copied')).toBeVisible()
  expect(await pasted()).toBe(long)

  if (!touch) {
    // A drag over several messages takes their words and nothing else.
    await log(page).getByText('One more thing.').scrollIntoViewIfNeeded()
    await expect(log(page).getByText('And the *docs*?')).toBeInViewport()
    const [from, to] = [(await log(page).getByText('And the *docs*?').boundingBox())!, (await log(page).getByText('One more thing.').boundingBox())!]
    await page.mouse.move(from.x + 1, from.y + 4)
    await page.mouse.down()
    await page.mouse.move(to.x + 60, to.y + 10, { steps: 8 })
    await page.mouse.up()
    const selected = await page.evaluate(() => getSelection()!.toString())
    expect(selected).toContain('They are next.')
    expect(selected).not.toMatch(/Cop(y|ied)/)
  }
}

for (const [device, options] of DEVICES) {
  test.describe(`a message being written, on a ${device}`, () => {
    test.use({ ...options, serviceWorkers: 'block' })
    const { open } = chatOfEachTest()
    const longTalk = async () => {
      const talk = await claudeTalk()
      for (let n = 0; n < 30; n++) talk.agent(`message ${n} ${'word '.repeat(40)}`)
      return talk
    }

  test('a message grows in its place while it is written, and stays there', async ({ page }) => {
    const talk = await longTalk()
    talk.user('Write a list')
    await open(page, talk)
    await expect(log(page).getByText('Write a list')).toBeInViewport()
    const items = Array.from({ length: 80 }, (_, i) => `- item ${i} of the list\n`)
    let write = writes(talk)
    await write(items.slice(0, 5).join(''))
    await expect(log(page).getByText('item 0 of the list')).toBeInViewport()

    // At the end the reader stays there, and the line is there once in every frame.
    let stop = await watchLine(page, 'item 1 of the list')
    for (let n = 5; n < 40; n += 5) {
      await write(items.slice(n, n + 5).join(''))
      await page.waitForTimeout(150)
    }
    await expect(log(page).getByText('item 39 of the list')).toBeInViewport()
    // The conversation has it before the last lines are reported.
    talk.agent(items.slice(0, 42).join(''))
    await expect(log(page).getByText('item 41 of the list')).toBeInViewport()
    await write(items.slice(40, 42).join(''), true)
    await page.waitForTimeout(1500)
    let seen = await stop()
    expect(new Set(seen.map((s) => `${s.count} in row ${s.row}`))).toEqual(new Set(['1 in row 0']))
    expect(Math.max(...seen.map((s) => s.fromEnd))).toBeLessThanOrEqual(2)

    // Further up, inside the message itself, nothing moves.
    write = writes(talk)
    const words = items.map((item) => item.replace('item', 'point'))
    await write(words.slice(0, 60).join(''))
    await expect(log(page).getByText('point 59 of the list')).toBeInViewport()
    await log(page).getByText('point 20 of the list').evaluate((el) => el.scrollIntoView({ block: 'center' }))
    await page.waitForTimeout(500)
    stop = await watchLine(page, 'point 20 of the list')
    for (let n = 60; n < 80; n += 5) {
      await write(words.slice(n, n + 5).join(''), n === 75)
      await page.waitForTimeout(150)
    }
    await page.waitForTimeout(600)
    talk.agent(words.join(''))
    talk.agent('And one more')
    await expect(log(page).getByText('And one more')).toBeAttached()
    await page.waitForTimeout(1000)
    seen = await stop()
    expect(new Set(seen.map((s) => `${s.count} in row ${s.row}`))).toEqual(new Set(['1 in row 0']))
    expect(Math.max(...seen.map((s) => Math.abs(s.top - seen[0].top)))).toBeLessThanOrEqual(1)
    await page.reload()
    await expect(log(page).getByText('And one more')).toBeInViewport()
    await expect(log(page).getByText('point 79 of the list')).toHaveCount(1)
  })

  test('Claude: what was taken back goes, and comes back when it still counts', async ({ page }) => {
    const talk = await claudeTalk()
    let last: string | null = null
    const say = (type: 'user' | 'assistant', text: string, parentUuid = last) => {
      last = randomUUID()
      const content = type === 'user' ? text : [{ type: 'text', text }]
      talk.raw(`${JSON.stringify({ type, uuid: last, parentUuid, timestamp: now(), sessionId: path.basename(talk.file, '.jsonl'), cwd: loadState().work, message: { role: type, content } })}\n`)
      return last
    }
    for (let n = 0; n < 40; n++) say(n % 10 ? 'assistant' : 'user', `message ${n} ${'word '.repeat(30)}`)
    const before = last
    say('user', 'the wrong question')
    const wrong = say('assistant', 'a wrong answer '.repeat(80).trim())
    await open(page, talk)
    await expect(log(page).getByText('a wrong answer')).toBeInViewport()
    const read = log(page).getByText('message 31 ')
    await read.evaluate((el) => el.scrollIntoView({ block: 'center' }))
    await page.waitForTimeout(500)
    const stop = await watchLine(page, (await read.textContent())!)

    say('user', 'the right question', before)
    await expect(log(page).getByText('the right question')).toBeAttached()
    await expect(log(page).getByText(/wrong/)).toHaveCount(0)
    say('assistant', 'the right answer')
    await expect(log(page).getByText('the right answer')).toBeAttached()
    // The first Claude goes on in the same file, so nothing was taken back.
    say('assistant', 'more to the first', wrong)
    await expect(log(page).getByText('more to the first')).toBeAttached()
    for (const text of ['the wrong question', 'a wrong answer', 'the right question', 'the right answer']) await expect(log(page).getByText(text)).toHaveCount(1)
    await page.waitForTimeout(500)
    const seen = await stop()
    expect(new Set(seen.map((s) => `${s.count} in row ${s.row}`))).toEqual(new Set(['1 in row 0']))
    expect(Math.max(...seen.map((s) => Math.abs(s.top - seen[0].top)))).toBeLessThanOrEqual(1)
  })
  test('what was shown of a stopped message stays where it was', async ({ page }) => {
    const talk = await claudeTalk()
    talk.user('Write')
    await open(page, talk)
    const write = writes(talk)
    await write('A line that will never be stored\n')
    await expect(log(page).getByText('never be stored')).toBeVisible()
    talk.line('user', [{ type: 'text', text: '[Request interrupted by user]' }])
    await expect(log(page).getByText('You stopped the agent')).toBeVisible()
    await expect(log(page).getByText(/never be stored|You stopped the agent/)).toHaveText([/never be stored/, /You stopped the agent/])
    talk.user('Again')
    await expect(log(page).getByText('Again')).toBeVisible()
    await page.waitForTimeout(1500)
    const inOrder = () => expect(log(page).getByText(/never be stored|You stopped the agent|^Again$/)).toHaveText([/never be stored/, /You stopped the agent/, 'Again'])
    await inOrder()
    // The daemon has it until the agent writes again.
    await page.reload()
    await inOrder()
  })
  })
}

for (const engine of ['webkit', 'chromium'] as const) {
for (const [agent, start] of [['Claude', claudeTalk], ['Codex', codexTalk]] as const) {
  for (const [device, options] of [['phone', PHONE], ['desktop', DESKTOP]] as const) {
    test(`${agent}: a whole message is copied on a ${device} in ${engine}`, async ({ playwright }) => {
      test.setTimeout(120_000)
      const talk: Talk = await start()
      const browser = await playwright[engine].launch()
      try {
        const context = await browser.newContext({ ...options, storageState: process.env[STORAGE_ENV], serviceWorkers: 'block', permissions: engine === 'chromium' ? ['clipboard-read', 'clipboard-write'] : [] })
        context.setDefaultTimeout(15_000)
        const page = await context.newPage()
        await copiesMessages(page, talk, agent, device === 'phone')
      } finally {
        await browser.close()
        await kill(talk.id)
      }
    })
  }
}
}

/** One finger on the page. WebKit's moves scroll nothing in the test, so the wheel does that. */
async function fingerOn(page: Page) {
  const cdp = page.context().browser()!.browserType().name() === 'chromium' ? await page.context().newCDPSession(page) : null
  const webkit = cdp ? null : (page as any)._connection.toImpl(page).delegate._pageProxySession
  const send = (type: 'touchStart' | 'touchMove' | 'touchEnd', x: number, y: number) => {
    const point = { x: Math.round(x), y: Math.round(y), id: 1 }
    return cdp ? cdp.send('Input.dispatchTouchEvent', { type, touchPoints: type === 'touchEnd' ? [] : [point] }) : webkit.send('Input.dispatchTouchEvent', { type, touchPoints: [point] })
  }
  return async ([x, y]: [number, number], [dx, dy]: [number, number], during?: () => Promise<void>) => {
    const steps = 10
    if (!cdp) await page.mouse.move(x, y)
    await send('touchStart', x, y)
    for (let n = 1; n <= steps; n++) {
      await page.waitForTimeout(16)
      await send('touchMove', x + (dx * n) / steps, y + (dy * n) / steps)
      if (!cdp) await page.mouse.wheel(-dx / steps, -dy / steps)
      if (n === steps / 2) await during?.()
    }
    await page.waitForTimeout(100)
    await send('touchEnd', x + dx, y + dy)
    await page.waitForTimeout(300)
  }
}

for (const engine of ['webkit', 'chromium'] as const) {
  test(`the keyboard closes when a finger scrolls to older messages in ${engine}`, async ({ playwright }) => {
    const talk = await claudeTalk()
    for (let n = 0; n < 40; n++) talk.user(`Earlier message ${n}`)
    talk.agent(`Look:\n\n\`\`\`sh\n${'make all-of-it '.repeat(30)}\n\`\`\``)
    endsTurn(talk, 'Done')
    const browser = await playwright[engine].launch()
    try {
      const context = await browser.newContext({ ...PHONE, storageState: process.env[STORAGE_ENV], isMobile: engine === 'chromium', serviceWorkers: 'block' })
      context.setDefaultTimeout(15_000)
      const page = await context.newPage()
      // The test has no keyboard of a phone. This one covers the page while the box has the focus.
      await page.addInitScript(() => {
        const viewport = window.visualViewport!
        const isTyping = () => document.activeElement?.tagName === 'TEXTAREA'
        Object.defineProperty(viewport, 'height', { configurable: true, get: () => window.innerHeight - (isTyping() ? 300 : 0) })
        for (const type of ['focusin', 'focusout']) document.addEventListener(type, () => setTimeout(() => viewport.dispatchEvent(new Event('resize')), 50))
      })
      await page.goto(`${loadState().baseURL}/sessions/${talk.id}?view=chat`)
      const list = log(page)
      const box = page.getByRole('textbox', { name: 'Message' })
      await expect(list.getByText('Done', { exact: true })).toBeInViewport()
      const whole = (await list.boundingBox())!.height
      const height = async () => (await list.boundingBox())!.height
      const opens = async () => {
        await box.tap()
        await expect(box).toBeFocused()
        await expect.poll(height).toBeLessThan(whole - 200)
        await page.waitForTimeout(200)
      }
      const top = () => list.evaluate((el) => el.scrollTop)
      const swipe = await fingerOn(page)

      await opens()
      await page.keyboard.type('a draft')
      const { y } = (await list.boundingBox())!

      // Not for a swipe sideways in a block of code, the page's own scroll, or newer messages.
      const code = (await list.locator('pre').last().boundingBox())!
      await swipe([250, code.y + 12], [-150, 0])
      await expect(box).toBeFocused()
      await list.evaluate((el) => { el.scrollTop -= 600 })
      await page.waitForTimeout(300)
      await expect(box).toBeFocused()
      await swipe([195, y + 200], [0, -120])
      await expect(box).toBeFocused()

      // Nor while some of the conversation is selected, to be copied. That stays, in the same row.
      const chosen = await list.getByText('Earlier message 34', { exact: true }).elementHandle()
      await chosen!.evaluate((el) => document.getSelection()!.selectAllChildren(el))
      const selected = () => chosen!.evaluate((el) => [document.getSelection()!.toString(), el.isConnected])
      expect(await selected()).toEqual(['Earlier message 34', true])
      await expect(box).toBeFocused()
      const from = await top()
      await swipe([195, y + 80], [0, 100])
      expect(from - (await top())).toBeGreaterThan(60)
      await page.waitForTimeout(2500) // a reading of the conversation
      expect(await selected()).toEqual(['Earlier message 34', true])
      await expect(box).toBeFocused()
      await page.evaluate(() => document.getSelection()!.removeAllRanges())

      // And up. What is read goes with the finger, and nothing jumps when the list gets higher.
      const before = await top()
      const seen = await list.evaluateHandle((el) => {
        const tops = [el.scrollTop]
        el.addEventListener('scroll', () => tops.push(el.scrollTop))
        return tops
      })
      await swipe([195, y + 80], [0, 150])
      await expect(box).not.toBeFocused()
      await expect.poll(height).toBeGreaterThan(whole - 60) // the draft has a row of its own
      expect(before - (await top())).toBeGreaterThan(110)
      const tops = await seen.jsonValue()
      for (const [n, at] of tops.slice(1).entries()) expect(at, `${tops}`).toBeLessThanOrEqual(tops[n] + 1)
      await expect(box).toHaveValue('a draft')
      const rests = await top()
      await page.waitForTimeout(2500) // a reading of the conversation
      expect(Math.abs((await top()) - rests)).toBeLessThan(2)
      await expect(box).not.toBeFocused()

      // From the end, where the list follows, too.
      await page.getByRole('button', { name: 'Go to the latest message' }).tap()
      await expect.poll(() => fromEnd(page)).toBeLessThan(3)
      await opens()
      await expect.poll(() => fromEnd(page)).toBeLessThan(3)
      await swipe([195, y + 80], [0, 150])
      await expect(box).not.toBeFocused()

      // With a keyboard of its own a tablet covers nothing, and goes on typing.
      await page.evaluate(() => Object.defineProperty(window.visualViewport!, 'height', { configurable: true, get: () => window.innerHeight }))
      await box.tap()
      await swipe([195, y + 80], [0, 150])
      await expect(box).toBeFocused()
    } finally {
      await browser.close()
      await kill(talk.id)
    }
  })
}
