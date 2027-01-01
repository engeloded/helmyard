import { expect, test, type Page } from '@playwright/test'
import { randomUUID } from 'node:crypto'
import * as fs from 'node:fs'
import * as path from 'node:path'
import { DEVICES, PHONE, capturePane, chatOfEachTest, claudeTalk, codexTalk, endsTurn, log, now, planText, sessionURL, setTheme, smallTargets, typeIn, type Talk } from './chat-talk'
import { daemonApi, kill, loadState } from './helpers'
import { STORAGE_ENV } from './state'

// What there is beside the conversation: the plan that the agent shows, and its subagents.

/** Has the agent show a plan beside the conversation, as each of them does. What it returns writes the plan anew. */
function showsPlanBeside(talk: Talk, agent: 'Claude' | 'Codex', plan: string) {
  const line = (value: object) => talk.raw(`${JSON.stringify({ timestamp: now(), ...value })}\n`)
  if (agent === 'Codex') {
    const file = path.join(loadState().home, `beside-${randomUUID()}`, 'PLAN.md')
    fs.mkdirSync(path.dirname(file))
    fs.writeFileSync(file, plan)
    line({ type: 'turn_context', payload: { cwd: path.dirname(file) } })
    line({ type: 'event_msg', payload: { type: 'item_completed', item: { type: 'McpToolCall', id: randomUUID(), server: 'codex_tui', tool: 'open_in_codex', status: 'completed', arguments: { target: { type: 'file', path: 'PLAN.md' } } } } })
    line({ type: 'event_msg', payload: { type: 'task_complete', duration_ms: 6000 } })
    return (text: string) => fs.writeFileSync(file, text)
  }
  const file = path.join(loadState().home, '.claude', 'plans', `${path.basename(talk.file, '.jsonl')}-drafts`, 'plan-for-review.md')
  fs.mkdirSync(path.dirname(file), { recursive: true })
  fs.writeFileSync(file, plan)
  line({ type: 'system', subtype: 'informational', pluginRow: { plugin: 'cc-plugin-plan', name: 'state:kept', data: { key: 'isWaiting', value: true } } })
  endsTurn(talk, 'The plan is beside this.')
  return (text: string) => fs.writeFileSync(file, text)
}

/** Has the agent show its message box, as a real one does. Without it Chat takes the screen for a page that is
 *  open there, once the session is 20 seconds old, and then nothing can be written. */
const showsBox = (talk: Talk) => typeIn(talk.tmux, 'box')

/** Reads the plan beside the conversation, comments on a line of it and starts it. The daemon's own tests type what is sent. */
async function readsPlanBeside(page: Page, talk: Talk, agent: 'Claude' | 'Codex', device: 'phone' | 'desktop', shot: (name: string) => string, open: () => Promise<void>) {
  const sent: any[] = []
  let isCut = false
  await page.route('**/chat/messages', (route) => {
    if (isCut) return route.abort()
    sent.push(route.request().postDataJSON())
    return route.fulfill({ json: { outcome: 'delivered' } })
  })
  const press = (what: ReturnType<Page['locator']>) => (device === 'phone' ? what.tap() : what.click())
  showsBox(talk)
  talk.user('Plan it')
  await open()
  const box = page.getByRole('textbox', { name: 'Message' })
  await expect(box).toBeVisible()
  const button = page.getByRole('button', { name: 'Plan', exact: true })
  await expect(button).toHaveCount(0)
  const rewrite = showsPlanBeside(talk, agent, planText('Pay each refund only once'))
  await expect(button).toBeVisible({ timeout: 15_000 })
  await box.fill('a draft')
  await page.screenshot({ path: shot('button') })
  await press(button)
  const panel = page.getByRole(device === 'phone' ? 'dialog' : 'complementary', { name: 'Plan', exact: true })
  await expect(panel.getByRole('heading', { name: 'Pay each refund only once' })).toHaveCount(1)
  await expect(panel.getByRole('heading', { name: 'Changes' })).toBeVisible()
  // Nothing that has the focus opens the keyboard of a phone by itself.
  expect(await page.evaluate(() => document.activeElement?.tagName)).not.toBe('TEXTAREA')
  if (device === 'desktop') await expect(box).toBeInViewport({ ratio: 1 })
  else {
    expect(await smallTargets(page)).toEqual([])
    const middle = async (what: ReturnType<Page['locator']>) => what.boundingBox().then((b) => b!.y + b!.height / 2)
    await page.waitForTimeout(400) // the sheet slides in
    expect(Math.abs((await middle(panel.getByRole('button', { name: 'Close' }))) - (await middle(panel.getByText('Plan', { exact: true }))))).toBeLessThan(2)
  }
  for (const theme of ['light', 'dark'] as const) {
    await setTheme(page, theme)
    await page.waitForTimeout(400)
    await page.screenshot({ path: shot(theme) })
  }
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true)

  rewrite(planText('Pay each refund only once').replace('## Changes', '## All changes'))
  await expect(panel.getByRole('heading', { name: 'All changes' })).toBeVisible({ timeout: 15_000 })
  await press(panel.getByText('On a restart, skip'))
  await expect(panel.getByText(/^About “On a restart/)).toBeVisible()
  await panel.getByRole('textbox', { name: 'Comment' }).fill('what if it is slow?')
  await page.screenshot({ path: shot('comment') })
  await expect(panel.getByRole('button', { name: 'Start' })).toBeDisabled()
  await press(panel.getByRole('button', { name: 'Send comment' }))
  await expect(panel.getByRole('status')).toHaveText('Your comment went to the agent.')
  expect(sent).toHaveLength(1)
  expect(sent[0].text).toMatch(/^On the plan: what if it is slow\?\n\nThis is about “On a restart, skip/)

  const start = panel.getByRole('button', { name: 'Start' })
  await expect(start).toBeEnabled({ timeout: 15_000 })
  isCut = true
  await press(start)
  // The daemon says that it never got it.
  await expect(panel.getByRole('alert')).toHaveText('Start did not reach the agent. You can start the plan again.', { timeout: 15_000 })
  await page.screenshot({ path: shot('lost') })
  isCut = false
  await press(start)
  await expect.poll(() => sent.length).toBe(2)
  expect(sent[1]).toMatchObject({ text: '', photos: [], start: expect.stringMatching(/^[0-9a-f]{64}$/) })
  if (device === 'desktop') await press(panel.getByRole('button', { name: 'Close' }))
  await expect(panel).toHaveCount(0)
  await expect(box).toHaveValue('a draft')
  talk.user('Start the plan')
  await press(button)
  await expect(panel.getByRole('button', { name: 'Send comment' })).toBeVisible()
  await expect(start).toHaveCount(0, { timeout: 15_000 })
}

/** Has the agent's message box on its screen, and the agent take one message. The function it returns tells that message. */
async function takesMessage(talk: Talk, agent: 'Claude' | 'Codex') {
  const base = path.join(loadState().home, `message-${randomUUID()}`)
  const user = (text: string) => ({ type: 'message', role: 'user', content: [{ type: 'input_text', text }] })
  const lines =
    agent === 'Claude'
      ? [{ type: 'user', uuid: randomUUID(), timestamp: now(), message: { role: 'user', content: 'TEXT' } }]
      : [
          { timestamp: now(), type: 'event_msg', payload: { type: 'task_started' } },
          { timestamp: now(), type: 'response_item', payload: user('TEXT') },
          { timestamp: now(), type: 'event_msg', payload: { type: 'item_completed', item: { type: 'UserMessage', id: randomUUID(), content: [{ type: 'text', text: 'TEXT' }] } } },
        ]
  fs.writeFileSync(`${base}.asked`, JSON.stringify({ message: { file: talk.file, lines }, codex: agent === 'Codex', box: true }))
  typeIn(talk.tmux, `dialog ${base}.asked ${base}.answered`)
  await expect.poll(() => capturePane(talk.tmux)).toContain('for shortcuts')
  return () => (fs.existsSync(`${base}.answered`) ? JSON.parse(fs.readFileSync(`${base}.answered`, 'utf8')) : undefined)
}

/** Has the agent start two subagents, as each agent writes it down. What it returns goes on with them. */
function startsSubagents(talk: Talk, agent: 'Claude' | 'Codex') {
  const append = (file: string, value: object) => {
    fs.mkdirSync(path.dirname(file), { recursive: true })
    fs.appendFileSync(file, `${JSON.stringify({ timestamp: now(), ...value })}\n`)
  }
  const main = path.basename(talk.file, '.jsonl').slice(-36)
  if (agent === 'Claude') {
    const folder = path.join(talk.file.replace(/\.jsonl$/, ''), 'subagents')
    const says = (id: string, type: string, content: unknown) => append(path.join(folder, `agent-${id}.jsonl`), { type, isSidechain: true, uuid: randomUUID(), message: { role: type, content } })
    const start = (id: string, title: string) => {
      append(talk.file, { type: 'assistant', uuid: randomUUID(), message: { role: 'assistant', content: [{ type: 'tool_use', id: `toolu_${id}`, name: 'Agent', input: { description: title } }] } })
      fs.mkdirSync(folder, { recursive: true })
      fs.writeFileSync(path.join(folder, `agent-${id}.meta.json`), JSON.stringify({ toolUseId: `toolu_${id}`, description: title }))
      says(id, 'user', `Please: ${title}`)
    }
    start('a1', 'docs')
    start('a2', 'tests')
    return {
      says: (text: string) => says('a1', 'assistant', [{ type: 'text', text }]),
      ends: () => append(talk.file, { type: 'user', uuid: randomUUID(), message: { role: 'user', content: [{ type: 'tool_result', tool_use_id: 'toolu_a1', content: 'ok' }] }, toolUseResult: { agentId: 'a1', status: 'completed' } }),
    }
  }
  const item = (file: string, value: object) => append(file, { type: 'event_msg', payload: { type: 'item_completed', item: { id: randomUUID(), ...value } } })
  const start = (name: string) => {
    const id = randomUUID()
    const file = path.join(path.dirname(talk.file), `rollout-${now().slice(0, 19).replace(/:/g, '-')}-${id}.jsonl`)
    item(talk.file, { type: 'SubAgentActivity', kind: 'started', agent_thread_id: id, agent_path: `/root/${name}` })
    append(file, { type: 'session_meta', payload: { id, session_id: main, parent_thread_id: main, source: { subagent: { thread_spawn: { parent_thread_id: main, depth: 1, agent_path: `/root/${name}` } } } } })
    append(file, { type: 'event_msg', payload: { type: 'task_started' } })
    return { id, file }
  }
  const docs = start('docs')
  start('tests')
  return {
    says: (text: string) => item(docs.file, { type: 'AgentMessage', content: [{ type: 'Text', text }] }),
    ends: () => {
      append(docs.file, { type: 'event_msg', payload: { type: 'task_complete', duration_ms: 3000 } })
      item(talk.file, { type: 'SubAgentActivity', kind: 'completed', agent_thread_id: docs.id, agent_path: '/root/docs' })
    },
  }
}

/** Goes from the main agent to a subagent, reads along while it writes, and comes back to the same place. */
async function readsSubagents(page: Page, talk: Talk, agent: 'Claude' | 'Codex', device: 'phone' | 'desktop', shot: (name: string) => string, open: () => Promise<void>) {
  const press = (what: ReturnType<Page['locator']>) => (device === 'phone' ? what.tap() : what.click())
  showsBox(talk)
  talk.user('Look at it')
  talk.agent(Array.from({ length: 60 }, (_, i) => `Note ${i}.`).join('\n\n'))
  await open()
  const box = page.getByRole('textbox', { name: 'Message' })
  await box.fill('a draft')
  const button = page.locator('[data-chat]:not([inert])').getByRole('button', { name: /^\d agents?$/ })
  await expect(button).toHaveCount(0)
  const subagent = startsSubagents(talk, agent)
  subagent.says('I read the docs.')
  await expect(button).toHaveText('2 agents', { timeout: 15_000 })
  await log(page).evaluate((el) => { el.scrollTop = el.scrollHeight / 2 })
  await page.waitForTimeout(300)
  const place = await log(page).evaluate((el) => el.scrollTop)
  await press(button)
  const list = page.getByRole(device === 'phone' ? 'dialog' : 'region', { name: 'Agents' })
  await expect(list.getByRole('button', { name: /docs\s*Working/ })).toBeVisible()
  await page.waitForTimeout(400)
  await page.screenshot({ path: shot('list') })
  if (device === 'phone') for (const row of await list.getByRole('listitem').getByRole('button').all()) expect((await row.boundingBox())!.height).toBeGreaterThanOrEqual(44)
  await press(list.getByRole('button', { name: /^docs/ }))

  const shown = page.locator('[data-chat]:not([inert])')
  await expect(shown.getByText('I read the docs.')).toBeVisible()
  await expect(page.getByText('You can read along here. Messages go to the main agent.')).toBeVisible()
  await expect(shown.getByRole('textbox')).toHaveCount(0)
  await expect(page.getByText(agent === 'Claude' ? 'Please: docs' : 'What it was asked to do is not in its conversation.')).toBeVisible()
  subagent.says('All of them.')
  await expect(shown.getByText('All of them.')).toBeVisible({ timeout: 15_000 })
  if (device === 'phone') expect(await smallTargets(page)).toEqual([])
  for (const theme of ['light', 'dark'] as const) {
    await setTheme(page, theme)
    await page.waitForTimeout(400)
    await page.screenshot({ path: shot(theme) })
  }
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true)
  subagent.ends()
  await expect(shown.getByText(/^Done/)).toBeVisible({ timeout: 15_000 })
  await press(page.getByRole('button', { name: 'Main agent', exact: true }))
  await expect(shown.getByText('I read the docs.')).toHaveCount(0)
  await expect(box).toHaveValue('a draft')
  expect(Math.abs((await log(page).evaluate((el) => el.scrollTop)) - place)).toBeLessThanOrEqual(2)
  await expect(button).toHaveText('1 agent')
  talk.user('Go on')
  await press(button)
  await expect(list.getByRole('button', { name: /^tests/ })).toBeVisible()
  await expect(list.getByRole('button', { name: /^docs/ })).toHaveCount(0, { timeout: 15_000 })
}

const AGENTS = [['Claude', claudeTalk], ['Codex', codexTalk]] as const

for (const [device, options] of DEVICES) {
  test.describe(`beside a conversation on a ${device}`, () => {
    // Leave enough room for an inline plan beside Chat and the open sidebar.
    test.use(device === 'desktop' ? { ...options, viewport: { width: 1440, height: 900 } } : options)
    const { open } = chatOfEachTest()

    for (const [agent, start] of AGENTS) {
      test(`${agent}: the plan beside the conversation is read, commented on and started`, async ({ page }, info) => {
        const talk: Talk = await start()
        await readsPlanBeside(page, talk, agent, device, (name) => info.outputPath(`beside-${name}.png`), () => open(page, talk))
      })

      test(`${agent}: Start reaches the agent, once`, async ({ page }) => {
        const talk: Talk = await start()
        talk.user('Plan it')
        showsPlanBeside(talk, agent, planText('Pay each refund only once'))
        const typed = await takesMessage(talk, agent)
        await open(page, talk)
        await page.getByRole('button', { name: 'Plan', exact: true }).click({ timeout: 15_000 })
        const panel = page.getByRole(device === 'phone' ? 'dialog' : 'complementary', { name: 'Plan', exact: true })
        const version = page.waitForRequest('**/chat/messages')
        await panel.getByRole('button', { name: 'Start' }).click()
        await expect.poll(typed, { timeout: 20_000 }).toBe('Start the plan')
        await expect(page.locator('[data-user-text]').last()).toHaveText('Start the plan', { timeout: 15_000 })
        if (device === 'phone') await page.getByRole('button', { name: 'Plan', exact: true }).click()
        await expect(panel.getByRole('button', { name: 'Send comment' })).toBeVisible()
        await expect(panel.getByRole('button', { name: 'Start' })).toHaveCount(0, { timeout: 15_000 })
        // Another page that has not heard of it asks for the same plan.
        if (agent === 'Claude') endsTurn(talk, 'Done')
        else talk.raw(`${JSON.stringify({ timestamp: now(), type: 'event_msg', payload: { type: 'task_complete', duration_ms: 6000 } })}\n`)
        const late = await daemonApi().post<any>(`/sessions/${talk.id}/chat/messages`, { id: randomUUID().replace(/-/g, ''), start: (await version).postDataJSON().start })
        expect(late).toMatchObject({ outcome: 'refused', reason: 'changed' })
      })

      test(`${agent}: the user reads along with a subagent`, async ({ page }, info) => {
        const talk: Talk = await start()
        await readsSubagents(page, talk, agent, device, (name) => info.outputPath(`subagent-${agent}-${device}-${name}.png`), () => open(page, talk))
      })
    }
  })
}

for (const engine of ['webkit', 'chromium'] as const) {
  test(`the plan beside the conversation answers to a finger in ${engine}`, async ({ playwright }, info) => {
    const talk = await claudeTalk()
    const browser = await playwright[engine].launch()
    try {
      const page = await (await browser.newContext({ ...PHONE, serviceWorkers: 'block', storageState: process.env[STORAGE_ENV] })).newPage()
      await readsPlanBeside(page, talk, 'Claude', 'phone', (name) => info.outputPath(`beside-${name}.png`), async () => void (await page.goto(`${sessionURL(talk.id)}?view=chat`)))
    } finally {
      await browser.close()
      await kill(talk.id)
    }
  })
}

for (const engine of ['webkit', 'chromium'] as const) {
  test(`reading along with a subagent answers to a finger in ${engine}`, async ({ playwright }, info) => {
    const talk = await claudeTalk()
    const browser = await playwright[engine].launch()
    try {
      const page = await (await browser.newContext({ ...PHONE, serviceWorkers: 'block', storageState: process.env[STORAGE_ENV] })).newPage()
      await readsSubagents(page, talk, 'Claude', 'phone', (name) => info.outputPath(`subagent-${name}.png`), async () => void (await page.goto(`${sessionURL(talk.id)}?view=chat`)))
    } finally {
      await browser.close()
      await kill(talk.id)
    }
  })
}
