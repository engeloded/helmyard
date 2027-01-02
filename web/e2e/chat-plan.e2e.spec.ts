import { expect, test, type Page, type Route } from '@playwright/test'
import { randomUUID } from 'node:crypto'
import * as fs from 'node:fs'
import * as path from 'node:path'
import { DEVICES, PHONE, asksOnScreen, chatOfEachTest, claudeTalk, codexTalk, fromEnd, log, needsPermission, now, planText, sessionURL, smallTargets, typeIn, type Talk } from './chat-talk'
import { authenticate, daemonApi, kill, loadState } from './helpers'
import { STORAGE_ENV } from './state'

// What the agent changed is read in Chat, and a plan is approved there as it was read.

const jump = (page: Page, to: 'start' | 'end') => log(page).evaluate((el, end) => { el.scrollTop = end ? el.scrollHeight : 0 }, to === 'end')

/** Has Claude ask for the approval of a plan. Its conversation names the plan's file, unless told otherwise. */
async function claudeAsksForPlan(talk: { id: string; tmux: string; file: string; raw: (text: string) => void }, plan: string, { named = true, box = false, inFile = plan } = {}) {
  const file = path.join(loadState().home, '.claude', 'plans', `pay-each-refund-once-${path.basename(talk.file, '.jsonl')}.md`)
  fs.mkdirSync(path.dirname(file), { recursive: true })
  if (named) talk.raw(`${JSON.stringify({ type: 'attachment', timestamp: now(), attachment: { type: 'plan_mode', reminderType: 'full', isSubAgent: false, planFilePath: file, planExists: false } })}\n`)
  fs.writeFileSync(file, inFile)
  const answered = await asksOnScreen(talk, { plan, file: path.basename(file), box })
  needsPermission(talk, 'Claude Code needs your approval for the plan')
  return answered
}

/** Writes down, as Claude does, that the plan goes back. */
const saysWhatToChange = (talk: { line: (type: string, content: unknown) => void }, words: string) => {
  talk.line('assistant', [{ type: 'tool_use', id: 'toolu_p1', name: 'ExitPlanMode', input: {} }])
  talk.line('user', [{ type: 'tool_result', tool_use_id: 'toolu_p1', is_error: true, content: `The user doesn't want to proceed with this tool use. The tool use was rejected. To tell you how to proceed, the user said:\n${words}\n\nNote: The user's next message may contain a correction or preference.` }])
}

const planCard = (page: Page) => page.getByRole('region', { name: 'The agent wants your approval for its plan' })

async function previewOnOverview(page: Page, session: string, title: string) {
  await authenticate(page)
  const card = page.getByRole('region', { name: 'Needs you now' }).locator(`[data-session="${session}"]`)
  await expect(card.getByText('Plan to review', { exact: true })).toBeVisible()
  await expect(card.getByText(title, { exact: false })).toBeVisible()
}

/** The files that the agent changed, read, opened and closed. */
async function readsChanges(page: Page, talk: Talk, agent: 'Claude' | 'Codex', touch: boolean, open: () => Promise<void>) {
  talk.user('Two customers got the same bike. Fix it.')
  const wide = `\tif isOverlap(err) { return ErrTaken } // ${'long '.repeat(40)}`
  const hunk = { oldStart: 41, oldLines: 4, newStart: 41, newLines: 3, lines: [' func Book(b Booking) error {', '-\tfree, err := isFree(b)', '-\tif !free {', `+${wide}`, ' }'] }
  const migration = Array.from({ length: 60 }, (_, i) => `ALTER TABLE t${i} ADD c int;`)
  if (agent === 'Claude') {
    const say = (type: string, content: unknown, toolUseResult?: unknown) => talk.raw(`${JSON.stringify({ type, uuid: randomUUID(), timestamp: now(), cwd: loadState().work, message: { role: type, content }, toolUseResult })}\n`)
    say('assistant', [{ type: 'tool_use', id: 'toolu_1', name: 'Bash', input: { command: 'python3 fix.py' } }])
    say('user', [{ type: 'tool_result', tool_use_id: 'toolu_1', content: 'fixed' }], { stdout: 'fixed', stderr: '', bashEditDiff: {
      files: [{ filePath: `${loadState().work}/store/bookings.go`, hunks: [hunk] }, { filePath: `${loadState().work}/store/014.sql`, created: true, hunks: [{ oldStart: 0, oldLines: 0, newStart: 1, newLines: 60, lines: migration.map((l) => `+${l}`) }] }],
      moreFiles: 1, changedFiles: [`${loadState().work}/store/bookings.go`, `${loadState().work}/store/014.sql`, `${loadState().work}/go.sum`] } })
    say('assistant', [{ type: 'tool_use', id: 'toolu_2', name: 'Bash', input: { command: 'go test ./...' } }])
    say('user', [{ type: 'tool_result', tool_use_id: 'toolu_2', content: 'ok' }], { stdout: 'ok', stderr: '' })
  } else {
    const did = (item: unknown) => talk.raw(`${JSON.stringify({ timestamp: now(), type: 'event_msg', payload: { type: 'item_completed', item } })}\n`)
    did({ type: 'FileChange', id: 'f1', status: 'completed', changes: {
      'store/bookings.go': { type: 'update', unified_diff: `@@ -41,4 +41,3 @@\n${hunk.lines.join('\n')}\n` },
      'store/014.sql': { type: 'add', content: `${migration.join('\n')}\n` } } })
    did({ type: 'CommandExecution', id: 'c1', cwd: loadState().work, status: 'completed', command: ['bash', '-lc', 'go test ./...'], parsed_cmd: [], aggregated_output: 'ok\n', exit_code: 0 })
  }
  talk.agent('Fixed.')
  await open()
  const press = (name: RegExp) => (touch ? log(page).getByRole('button', { name }).tap() : log(page).getByRole('button', { name }).click())
  const lines = (path: string) => log(page).getByLabel(`Changes in ${path}`).locator('[data-line]')
  await expect(log(page).getByRole('button', { name: agent === 'Claude' ? /^Edited 3 files, ran 1 command/ : /^Edited 2 files, ran 1 command/ })).toHaveAttribute('aria-expanded', 'false')
  await expect(lines('store/bookings.go')).toHaveCount(5)
  await expect(lines('store/014.sql')).toHaveCount(touch ? 12 : 20)
  await expect(log(page).getByText('go test ./...')).toHaveCount(0)
  if (agent === 'Claude') await expect(log(page).getByText('1 more file changed, without a diff')).toBeVisible()
  await log(page).getByRole('button', { name: /^Edited/ }).evaluate((el) => el.scrollIntoView())
  for (const theme of ['light', 'dark']) {
    await page.evaluate((theme) => { document.documentElement.classList.remove('light', 'dark'); document.documentElement.classList.add(theme) }, theme)
    await page.waitForTimeout(500) // the colours fade
    await page.screenshot({ path: test.info().outputPath(`changes-${agent}-${theme}.png`) })
  }
  // A long line scrolls in its diff, never the page.
  const diff = log(page).getByLabel('Changes in store/bookings.go')
  expect(await diff.evaluate((el) => { el.scrollLeft = 200; return [el.scrollLeft, document.documentElement.scrollWidth <= innerWidth] })).toEqual([200, true])
  expect(await log(page).evaluate((el) => el.scrollWidth - el.clientWidth)).toBe(0)
  if (touch) expect(await smallTargets(page)).toEqual([])
  await press(/^Show all 60 lines$/)
  await expect(lines('store/014.sql')).toHaveCount(60)
  // Without anything below it the list has to move.
  talk.agent(Array.from({ length: 40 }, (_, i) => `Note ${i}.`).join('\n\n'))
  await expect(log(page).getByText('Note 39.')).toHaveCount(1)
  const row = log(page).getByRole('button', { name: /bookings\.go/ })
  await row.evaluate((el) => el.scrollIntoView({ block: 'center' }))
  await page.waitForTimeout(200)
  const before = (await row.boundingBox())!.y
  await press(/bookings\.go/)
  await expect(lines('store/bookings.go')).toHaveCount(0)
  expect(Math.abs((await row.boundingBox())!.y - before)).toBeLessThanOrEqual(2)
  // It stays closed while the conversation goes on, and a look at the calls opens nothing else.
  talk.agent('And one more thing.')
  await expect(log(page).getByText('And one more thing.')).toHaveCount(1)
  await press(/^Edited/)
  await expect(log(page).getByText('go test ./...')).toBeVisible()
  await expect(lines('store/bookings.go')).toHaveCount(0)
  await expect(lines('store/014.sql')).toHaveCount(60)
}

/** At the end of the conversation, what is opened stays in its place while it loads and after. */
async function opensAtTheEnd(page: Page, talk: Talk, open: () => Promise<void>) {
  talk.user('Write the migration.')
  talk.agent(Array.from({ length: 40 }, (_, i) => `Note ${i}.`).join('\n\n'))
  const say = (type: string, content: unknown, toolUseResult?: unknown) => talk.raw(`${JSON.stringify({ type, uuid: randomUUID(), timestamp: now(), cwd: loadState().work, message: { role: type, content }, toolUseResult })}\n`)
  say('assistant', [{ type: 'tool_use', id: 'toolu_1', name: 'Bash', input: { command: 'make migration' } }])
  say('user', [{ type: 'tool_result', tool_use_id: 'toolu_1', content: '' }], { stdout: '', stderr: '', bashEditDiff: { moreFiles: 0, files: [
    { filePath: `${loadState().work}/014.sql`, created: true, hunks: [{ oldStart: 0, oldLines: 0, newStart: 1, newLines: 400, lines: Array.from({ length: 400 }, (_, i) => `+ALTER TABLE t${i} ADD c int; -- === !=`) }] }] } })
  await page.route(/chat\/entry/, async (route) => {
    await new Promise((done) => setTimeout(done, 1500))
    await route.continue()
  })
  await open()
  const all = log(page).getByRole('button', { name: /^Show all 400 lines$/ })
  await expect(all).toBeInViewport()
  expect(await fromEnd(page)).toBeLessThan(3)
  const row = log(page).getByRole('button', { name: /014\.sql/ })
  const before = (await row.boundingBox())!.y
  await all.click()
  await expect(log(page).getByRole('button', { name: 'Loading…' })).toBeVisible()
  await page.getByRole('textbox', { name: 'Message' }).fill('And')
  await expect(log(page).locator('[data-line]')).toHaveCount(400)
  await page.waitForTimeout(300)
  expect(Math.abs((await row.boundingBox())!.y - before)).toBeLessThanOrEqual(2)
  talk.agent('Written meanwhile.')
  await expect(log(page).getByText('Written meanwhile.')).toHaveCount(1)
  expect(Math.abs((await row.boundingBox())!.y - before)).toBeLessThanOrEqual(2)
  // Each character of code is drawn as it is.
  expect(await log(page).getByLabel('Changes in 014.sql').evaluate((el) => [getComputedStyle(el).fontVariantLigatures, getComputedStyle(el).fontFeatureSettings])).toEqual(['none', 'normal'])
}

/** A conversation of changes and little else, up and at its end. */
async function readsHundredsOfChanges(page: Page, talk: Talk, open: () => Promise<void>) {
  const EDITS = 700
  const edit = (n: number) => [
    { type: 'assistant', message: { role: 'assistant', content: [{ type: 'tool_use', id: `toolu_${n}`, name: 'Bash', input: { command: `edit ${n}` } }] } },
    { type: 'user', cwd: loadState().work, toolUseResult: { stdout: '', stderr: '', bashEditDiff: { moreFiles: 0, files: [{ filePath: `${loadState().work}/f${n}.go`, hunks: [{ oldStart: 1, oldLines: 15, newStart: 1, newLines: 30, lines: Array.from({ length: 45 }, (_, i) => `${' +-'[i % 3]}line ${i} of file ${n}`) }] }] } }, message: { role: 'user', content: [{ type: 'tool_result', tool_use_id: `toolu_${n}`, content: '' }] } },
  ]
  const write = (n: number) => talk.raw([...edit(n), ...(n % 2 ? [{ type: 'assistant', message: { role: 'assistant', content: [{ type: 'text', text: `message ${n} here` }] } }] : [])].map((l) => `${JSON.stringify({ uuid: randomUUID(), timestamp: now(), ...l })}\n`).join(''))
  for (let n = 0; n < EDITS; n++) write(n)
  await open()
  await expect(log(page).getByText(`message ${EDITS - 1} here`)).toBeInViewport()
  // The end is followed while changes come in.
  for (let n = EDITS; n < EDITS + 6; n++) write(n)
  await expect(log(page).getByText(`message ${EDITS + 5} here`)).toBeInViewport()
  expect(await fromEnd(page)).toBeLessThan(3)
  // Up through most of what the page can hold: what is in sight moves as far as the list does.
  const steps = await log(page).evaluate(async (el) => {
    const frame = () => new Promise((done) => requestAnimationFrame(done))
    const mark = () => {
      const box = el.getBoundingClientRect()
      return Array.from(el.querySelectorAll<HTMLElement>('[data-entry] button')).filter((e) => e.getBoundingClientRect().top > box.top + 60 && e.getBoundingClientRect().top < box.bottom - 250)[0]
    }
    let jumps = 0
    const took: number[] = []
    for (let n = 0; n < 500; n++) {
      const seen = mark()
      const name = seen?.textContent
      const from = seen?.getBoundingClientRect().top ?? 0
      const start = performance.now()
      el.scrollTop -= 160
      await frame()
      await frame()
      took.push(performance.now() - start)
      const now = seen?.isConnected ? seen : Array.from(el.querySelectorAll<HTMLElement>('[data-entry] button')).find((e) => e.textContent === name)
      if (seen && now && el.scrollTop > 0 && Math.abs(now.getBoundingClientRect().top - from - 160) > 3) jumps++
    }
    took.sort((a, b) => a - b)
    return { jumps, half: took[250], slow: took[490], elements: el.querySelectorAll('*').length }
  })
  test.info().annotations.push({ type: 'speed', description: JSON.stringify(steps) })
  expect(steps.jumps).toBe(0)
  expect(steps.elements).toBeLessThan(60_000)
  await expect(async () => {
    await jump(page, 'end')
    await expect(log(page).getByText(`message ${EDITS + 5} here`)).toBeInViewport({ timeout: 1000 })
  }).toPass({ timeout: 60_000 })
}

/** Writes what Codex's hook writes when its turn ends. */
function endsCodexTurn(talk: { id: string; file: string }) {
  const { env, home, work } = loadState()
  const conversation = path.basename(talk.file, '.jsonl').slice(-36)
  const marker = path.join(env.SESSIONBAY_DATA_DIR, 'markers', `${conversation}.json`)
  fs.mkdirSync(path.dirname(marker), { recursive: true })
  fs.writeFileSync(marker, JSON.stringify({
    conversation, harness: 'codex', cwd: work, config_dir: path.join(home, '.codex'), session_id: talk.id, transcript: talk.file, asks: 'message', size: fs.statSync(talk.file).size, written_at: now(),
  }), { mode: 0o600 })
}

for (const [device, options] of DEVICES) {
  test.describe(`plans and changes on a ${device}`, () => {
    // A request of the service worker would pass the test by.
    test.use({ ...options, serviceWorkers: 'block' })
    const { open } = chatOfEachTest()

    for (const [agent, start] of [['Claude', claudeTalk], ['Codex', codexTalk]] as const) {
      test(`${agent}: what changed is there without a tap`, async ({ page }) => {
        const talk: Talk = await start()
        await readsChanges(page, talk, agent, device === 'phone', () => open(page, talk))
      })
    }

    test('a change that is opened at the end stays in its place while it loads', async ({ page }) => {
      const talk = await claudeTalk()
      await opensAtTheEnd(page, talk, () => open(page, talk))
    })

    test('hundreds of changes are read without a jump, and followed at the end', async ({ page }) => {
      const talk = await claudeTalk()
      await readsHundredsOfChanges(page, talk, () => open(page, talk))
    })

    test('a message waits while Terminal is in the pane beside the conversation', async ({ page }, info) => {
      const talk = await claudeTalk()
      talk.user('Plan it')
      talk.entry('assistant', { content: [{ type: 'text', text: 'The plan is beside this' }], stop_reason: 'end_turn' })
      const typed = await asksOnScreen(talk, { pane: 'Plan to review', box: true })
      await open(page, talk)
      const box = page.getByRole('textbox', { name: 'Message' })
      await box.fill('Start with the tests')
      const send = page.getByRole('button', { name: 'Send', exact: true })
      await (device === 'phone' ? send.tap() : send.click())
      const why = page.getByText('Terminal is in the pane beside the conversation. Leave it there, then send.')
      await expect(why).toBeVisible({ timeout: 20_000 })
      await expect(box).toHaveValue('Start with the tests')
      expect(typed()).toBeUndefined()
      if (device === 'phone') expect(await smallTargets(page)).toEqual([])
      for (const theme of ['light', 'dark']) {
        await page.evaluate((dark) => document.documentElement.classList.toggle('dark', dark), theme === 'dark')
        await page.waitForTimeout(400)
        await page.screenshot({ path: info.outputPath(`pane-${theme}.png`) })
      }
      const terminal = page.getByRole('button', { name: 'Open Terminal' })
      await (device === 'phone' ? terminal.tap() : terminal.click())
      await expect(page.locator('.xterm-screen')).toBeVisible()
      expect(typed()).toBeUndefined()
    })

    test('a plan is read, sent back and approved on its card', async ({ page }, info) => {
      const talk = await claudeTalk()
      talk.user('Plan how each refund is paid once')
      const first = await claudeAsksForPlan(talk, planText('Pay each refund only once'), { box: true })
      await previewOnOverview(page, talk.id, 'Pay each refund only once')
      const alerts = async () => ((await daemonApi().get<any>('/sessions/derived')).needs_you as any[]).filter((w) => w.ledger_id === talk.id)
      await expect.poll(async () => (await alerts()).map((w) => `${w.asks} ${w.message}`), { timeout: 15_000 }).toEqual(['plan Plan to approve'])
      await open(page, talk)
      const card = planCard(page)
      // From its start, however long it is.
      await expect(card.getByRole('heading', { name: 'Pay each refund only once' })).toBeInViewport({ timeout: 15_000 })
      await expect(card.getByRole('row')).toHaveCount(3)
      await expect(page.getByRole('textbox', { name: 'Message' })).toHaveCount(0)
      if (device === 'phone') expect(await smallTargets(page)).toEqual([])
      const choice = card.getByRole('button', { name: 'Yes, manually approve edits' })
      const change = card.getByRole('button', { name: 'Tell Claude what to change' })
      for (const theme of ['light', 'dark']) {
        await page.evaluate((dark) => document.documentElement.classList.toggle('dark', dark), theme === 'dark')
        await log(page).evaluate((el) => { el.scrollTop = 0 })
        await page.waitForTimeout(400)
        await page.screenshot({ path: info.outputPath(`plan-${theme}.png`) })
        await choice.scrollIntoViewIfNeeded()
        await log(page).evaluate((el) => { el.scrollTop = el.scrollHeight })
        await page.waitForTimeout(400)
        await page.screenshot({ path: info.outputPath(`plan-choices-${theme}.png`) })
      }
      expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true)
      await change.click()
      const words = card.getByRole('textbox', { name: 'Tell Claude what to change' })
      await expect(words).toBeFocused()
      await words.fill('Say who hears of it, "both" of them')
      await page.screenshot({ path: info.outputPath('plan-change.png') })
      if (device === 'phone') expect(await smallTargets(page)).toEqual([])
      await card.getByRole('button', { name: 'Send changes' }).click()
      await expect.poll(first).toBe('Say who hears of it, "both" of them')
      talk.line('assistant', [{ type: 'tool_use', id: 'toolu_p1', name: 'ExitPlanMode', input: { plan: planText('Pay each refund only once'), planFilePath: '/p.md' } }])
      saysWhatToChange(talk, 'Say who hears of it, "both" of them')
      const kept = page.getByRole('region', { name: 'Plan', exact: true })
      await expect(kept.getByRole('heading', { name: 'Pay each refund only once' })).toBeAttached({ timeout: 15_000 })
      await expect(page.locator('[data-user-text]').last()).toHaveText('Say who hears of it, "both" of them')
      await expect(card).toHaveCount(0)

      const second = await claudeAsksForPlan(talk, planText('Pay once and tell both'), { box: true })
      await expect(card.getByRole('heading', { name: 'Pay once and tell both' })).toBeInViewport({ timeout: 15_000 })
      await expect(choice).toHaveAttribute('aria-disabled', 'false')
      if (device === 'desktop') {
        // A key counts for what is in sight.
        await expect(choice).not.toBeInViewport()
        await page.keyboard.press('1')
        await page.waitForTimeout(1000)
        expect(second()).toBeUndefined()
        await choice.scrollIntoViewIfNeeded()
        await page.keyboard.press('2')
      } else await choice.click()
      await expect.poll(second).toBe(2)
      await expect(card).toHaveCount(0, { timeout: 15_000 })
      await expect(page.locator('.xterm')).toHaveCount(0)
    })

    test('a plan is only approved as it was read', async ({ page }, info) => {
      const talk = await claudeTalk()
      talk.user('Plan it')
      // A Claude that does not say where the plan is.
      const unread = await claudeAsksForPlan(talk, planText('Nobody can find this'), { named: false, box: true })
      await open(page, talk)
      const card = planCard(page)
      await expect(card.getByText('Chat does not have the text of this plan')).toBeVisible({ timeout: 15_000 })
      await page.screenshot({ path: info.outputPath('plan-unknown.png') })
      await expect(card.getByRole('button')).toHaveText(['Answer in Terminal'])
      expect(unread()).toBeUndefined()
      typeIn(talk.tmux, '1')
      await expect.poll(unread).toBe(1)
      await expect(card).toHaveCount(0, { timeout: 15_000 })

      // Its file has another text than its screen.
      const other = await claudeAsksForPlan(talk, planText('Pay each refund only once'), { box: true, inFile: planText('Pay each refund twice') })
      await expect(card.getByText('Chat cannot tell whether the plan below is the one on the agent’s screen.')).toBeInViewport({ timeout: 15_000 })
      await expect(card.getByRole('heading', { name: 'Pay each refund twice' })).toBeInViewport()
      // The first one is that of its code.
      await expect(card.getByRole('button')).toHaveText(['Copy', 'Answer in Terminal'])
      expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true)
      await page.screenshot({ path: info.outputPath('plan-unmatched.png') })
      for (const key of ['2', 'Escape']) await page.keyboard.press(key)
      await page.waitForTimeout(1000)
      expect(other()).toBeUndefined()
      typeIn(talk.tmux, '1')
      await expect.poll(other).toBe(1)
      await expect(card).toHaveCount(0, { timeout: 15_000 })

      const read = await claudeAsksForPlan(talk, planText('Pay once'), { box: true })
      const choice = card.getByRole('button', { name: 'Yes, manually approve edits' })
      await expect(choice).toHaveAttribute('aria-disabled', 'false', { timeout: 15_000 })
      // The page keeps what it read while the agent replaces its plan. Both reads can redraw the card.
      const screen = await page.waitForResponse(async (response) =>
        response.url().endsWith('/chat/screen') && response.ok() && (await response.json()).hold === 'plan',
      )
      const oldScreen = await screen.json()
      // A read that began before its route still gets to the daemon, and could bring the new plan. None is
      // left once the page had an answer from each route.
      const kept = (url: string, answer: (route: Route) => Promise<void>) =>
        new Promise<void>((resolve, reject) => {
          page.route(url, async (route) => {
            if (route.request().method() !== 'GET') return route.continue()
            await answer(route)
            resolve()
          }).catch(reject)
        })
      await Promise.all([
        kept('**/chat/screen', (route) => route.fulfill({ json: oldScreen })),
        kept('**/chat/plan', (route) => route.abort()),
      ])
      typeIn(talk.tmux, '1')
      await expect.poll(read).toBe(1)
      const replaced = await claudeAsksForPlan(talk, planText('Pay twice'), { box: true })
      await choice.click()
      await expect(card.getByRole('alert')).toHaveText('This plan is not on the agent’s screen now, so nothing was sent.')
      await page.unroute('**/chat/plan')
      await page.unroute('**/chat/screen')
      await expect(card.getByRole('heading', { name: 'Pay twice' })).toBeAttached({ timeout: 15_000 })
      expect(replaced()).toBeUndefined()
    })

    test("Codex's plan is there before its approval", async ({ page }, info) => {
      const talk = await codexTalk()
      const event = (payload: unknown) => talk.raw(`${JSON.stringify({ timestamp: now(), type: 'event_msg', payload })}\n`)
      const asks = async (title: string, end = '') => {
        const plan = planText(title) + end
        event({ type: 'task_started' })
        talk.user(`Plan: ${title}`)
        event({ type: 'item_completed', item: { type: 'Plan', id: randomUUID(), text: plan } })
        endsCodexTurn(talk)
        event({ type: 'task_complete', last_agent_message: null, duration_ms: 6000 })
        return asksOnScreen(talk, { plan, codex: true, box: true })
      }
      const first = await asks('Pay each refund only once')
      await previewOnOverview(page, talk.id, 'Pay each refund only once')
      await open(page, talk)
      const card = planCard(page)
      await expect(card.getByRole('heading', { name: 'Pay each refund only once' })).toBeInViewport({ timeout: 15_000 })
      await expect(page.getByRole('heading', { name: 'Pay each refund only once' })).toHaveCount(1)
      await log(page).evaluate((el) => { el.scrollTop = el.scrollHeight })
      await page.waitForTimeout(400)
      await page.screenshot({ path: info.outputPath('plan-codex.png') })
      if (device === 'phone') expect(await smallTargets(page)).toEqual([])
      const stay = card.getByRole('button', { name: 'No, stay in Plan mode' })
      await expect(stay).toHaveAttribute('aria-disabled', 'false')
      await stay.click()
      await expect.poll(first).toBe(3)
      // What should change is an ordinary message then.
      await expect(card).toHaveCount(0, { timeout: 15_000 })
      await expect(page.getByRole('textbox', { name: 'Message' })).toBeVisible({ timeout: 15_000 })
      await expect(page.getByRole('region', { name: 'Plan', exact: true })).toHaveCount(1)

      const second = await asks('Pay once and tell both', '\n\n| Who | How |\n| --- | --- |\n| 店主 | 短信 |\n\n```sh\nnpm test\n```')
      const yes = card.getByRole('button', { name: 'Yes, implement this plan' })
      await expect(card.getByRole('heading', { name: 'Pay once and tell both' })).toBeAttached({ timeout: 15_000 })
      await expect(yes).toHaveAttribute('aria-disabled', 'false')
      await yes.click()
      await expect.poll(second).toBe(1)
      event({ type: 'task_started' })
      await expect(card).toHaveCount(0, { timeout: 15_000 })
    })
  })
}

for (const engine of ['webkit', 'chromium'] as const) {
  test(`what changed answers to a finger in ${engine}`, async ({ playwright }) => {
    test.setTimeout(180_000)
    const browser = await playwright[engine].launch()
    try {
      for (const [agent, start] of [['Claude', claudeTalk], ['Codex', codexTalk], ['hundreds', claudeTalk], ['the end', claudeTalk]] as const) {
        const talk: Talk = await start()
        const context = await browser.newContext({ ...PHONE, storageState: process.env[STORAGE_ENV], serviceWorkers: 'block' })
        const page = await context.newPage()
        const open = async () => void (await page.goto(`${sessionURL(talk.id)}?view=chat`))
        try {
          if (agent === 'hundreds') await readsHundredsOfChanges(page, talk, open)
          else if (agent === 'the end') await opensAtTheEnd(page, talk, open)
          else await readsChanges(page, talk, agent, true, open)
        } finally {
          await context.close()
          await kill(talk.id)
        }
      }
    } finally {
      await browser.close()
    }
  })

  // Playwright's WebKit gives the page the touches but scrolls for a wheel only, and that only
  // where it does not call itself a phone.
  test(`a long plan scrolls down to its choices under a finger in ${engine}`, async ({ playwright }) => {
    const talk = await claudeTalk()
    for (let n = 0; n < 20; n++) talk.user(`Earlier message ${n}`)
    const answered = await claudeAsksForPlan(talk, planText('Pay each refund only once').replace('## Not in this plan', `${'- One more step, with some words about how it is done.\n'.repeat(60)}\n## Not in this plan`), { box: true })
    const browser = await playwright[engine].launch()
    try {
      const context = await browser.newContext({ ...PHONE, isMobile: engine === 'chromium', storageState: process.env[STORAGE_ENV], serviceWorkers: 'block' })
      context.setDefaultTimeout(15_000)
      const page = await context.newPage()
      await page.goto(`${sessionURL(talk.id)}?view=chat`)
      const card = planCard(page)
      const list = log(page)
      await expect(card.getByRole('heading', { name: 'Pay each refund only once' })).toBeInViewport()
      const touches = await page.evaluateHandle(() => {
        const seen = { moves: 0, kept: 0 }
        window.addEventListener('touchmove', (e) => {
          seen.moves++
          if (e.defaultPrevented) seen.kept++
        })
        return seen
      })
      const cdp = engine === 'chromium' ? await context.newCDPSession(page) : null
      const webkit = cdp ? null : (page as any)._connection.toImpl(page).delegate._pageProxySession
      const finger = (type: 'touchStart' | 'touchMove' | 'touchEnd', y: number) => {
        const point = { x: 195, y: Math.round(y), id: 1 }
        return cdp ? cdp.send('Input.dispatchTouchEvent', { type, touchPoints: type === 'touchEnd' ? [] : [point] }) : webkit.send('Input.dispatchTouchEvent', { type, touchPoints: [point] })
      }
      const room = (await list.boundingBox())!
      const top = () => list.evaluate((el) => el.scrollTop)
      const swipe = async () => {
        const from = room.y + room.height - 60
        const by = room.height - 160
        await finger('touchStart', from)
        for (let n = 1; n <= 8; n++) {
          await page.waitForTimeout(16)
          await finger('touchMove', from - (by * n) / 8)
        }
        await page.waitForTimeout(80)
        await finger('touchEnd', from - by)
        if (!cdp) {
          await page.mouse.move(195, from)
          await page.mouse.wheel(0, by)
        }
        // It rolls on for a moment.
        for (let was = -1; was !== (await top()); await page.waitForTimeout(150)) was = await top()
      }
      const choice = card.getByRole('button', { name: 'Yes, manually approve edits' })
      await expect(choice).not.toBeInViewport()
      const start = await top()
      await swipe()
      const first = await top()
      expect(first).toBeGreaterThan(start + 100)
      await page.waitForTimeout(4500) // two readings of the plan
      expect(Math.abs((await top()) - first)).toBeLessThan(2)
      let last = first
      for (let n = 0; n < 40 && !(await choice.evaluate((el) => el.getBoundingClientRect().bottom < innerHeight - 60)); n++) {
        await swipe()
        const now = await top()
        expect(now).toBeGreaterThan(last)
        last = now
      }
      await expect(choice).toBeInViewport({ ratio: 1 })
      expect(answered()).toBeUndefined()
      const { moves, kept } = await touches.jsonValue()
      expect(moves).toBeGreaterThan(0)
      expect(kept).toBe(0)
      await choice.tap()
      await expect.poll(answered).toBe(2)
    } finally {
      await browser.close()
      await kill(talk.id)
    }
  })
}
