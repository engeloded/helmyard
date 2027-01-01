import { devices, expect, test, type BrowserContextOptions, type Page } from '@playwright/test'
import { randomUUID } from 'node:crypto'
import * as fs from 'node:fs'
import * as path from 'node:path'
import { kill, launch as start, loadState, tmux } from './helpers'

// What the chat specs share. Chat reads the transcript that the agent writes. The run's agents
// (fake-talk.py) only say which conversation they are in; the specs write the transcripts, in
// each agent's own format.

export const DESKTOP: BrowserContextOptions = { viewport: { width: 1280, height: 860 }, permissions: ['clipboard-read', 'clipboard-write'] }
const { defaultBrowserType: _, ...IPHONE } = devices['iPhone 13']
export const PHONE: BrowserContextOptions = { ...IPHONE, deviceScaleFactor: 1 }
export const DEVICES = [['desktop', DESKTOP], ['phone', PHONE]] as const

export interface Talk {
  id: string
  tmux: string
  file: string
  user: (text: string) => void
  agent: (text: string) => void
  raw: (text: string) => void
}

export const PIXEL = 'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg=='
export const photo = { name: 'a.png', mimeType: 'image/png', buffer: Buffer.from(PIXEL, 'base64') }

export const now = () => new Date().toISOString()
export const claudeFile = (id: string) => path.join(loadState().home, '.claude', 'projects', loadState().work.replace(/[^a-zA-Z0-9]/g, '-'), `${id}.jsonl`)

export function claudeWriter(file: string) {
  fs.mkdirSync(path.dirname(file), { recursive: true })
  const raw = (text: string) => fs.appendFileSync(file, text)
  const entry = (type: string, message: object, more: object = {}) =>
    raw(`${JSON.stringify({ type, uuid: randomUUID(), timestamp: now(), cwd: loadState().work, message: { role: type, ...message }, ...more })}\n`)
  const line = (type: string, content: unknown) => entry(type, { content })
  return { raw, entry, line, user: (text: string) => line('user', text), agent: (text: string) => line('assistant', [{ type: 'text', text }]) }
}

export const capturePane = (name: string) => tmux('capture-pane', '-p', '-t', name, '-S', '-100')
export const viewers = (name: string) => tmux('list-clients', '-t', name).trim()
export const windowSize = (name: string) => tmux('display-message', '-p', '-t', `=${name}:`, '#{window_width}x#{window_height}').trim()

export async function launch(agent: 'claude' | 'codex') {
  const session = await start(`${agent}-talk`)
  await expect.poll(() => capturePane(session.tmux_session), { timeout: 15_000 }).toContain('talk-ready')
  return session
}

export const typeIn = (name: string, text: string) => tmux('send-keys', '-t', name, text, 'Enter')

export async function claudeTalk() {
  const session = await launch('claude')
  const held = path.join(loadState().home, '.claude', 'sessions')
  const pid = tmux('display-message', '-p', '-t', `=${session.tmux_session}:`, '#{pane_pid}').trim()
  let conversation = ''
  let described = ''
  // The agent is the pane's process or a child of it.
  await expect.poll(() => {
    const children = fs.readFileSync(`/proc/${pid}/task/${pid}/children`, 'utf8').trim().split(' ')
    const file = [pid, ...children].map((p) => path.join(held, `${p}.json`)).find((f) => fs.existsSync(f))
    described = file ?? ''
    conversation = file ? (JSON.parse(fs.readFileSync(file, 'utf8')) as { sessionId: string }).sessionId : ''
    return conversation
  }).not.toBe('')
  const file = claudeFile(conversation)
  /** Says what Claude says it does, in the file of its process. */
  const status = (status: 'busy' | 'idle' | 'shell') => {
    const known = JSON.parse(fs.readFileSync(described, 'utf8')) as object
    fs.writeFileSync(described, JSON.stringify({ ...known, status, statusUpdatedAt: Date.now() }))
  }
  return { id: session.id, tmux: session.tmux_session, file, status, ...claudeWriter(file) }
}

export async function codexTalk(): Promise<Talk> {
  const session = await launch('codex')
  const id = randomUUID()
  const dir = path.join(loadState().home, '.codex', 'sessions', ...now().slice(0, 10).split('-'))
  const file = path.join(dir, `rollout-${now().slice(0, 19).replace(/:/g, '-')}-${id}.jsonl`)
  fs.mkdirSync(dir, { recursive: true })
  const raw = (text: string) => fs.appendFileSync(file, text)
  const line = (type: string, payload: unknown) => raw(`${JSON.stringify({ timestamp: now(), type, payload })}\n`)
  line('session_meta', { id, cwd: loadState().work, originator: 'codex-tui', source: 'cli', thread_source: 'user' })
  typeIn(session.tmux_session, file)
  return {
    id: session.id, tmux: session.tmux_session, file, raw,
    user: (text) => line('event_msg', { type: 'item_completed', item: { type: 'UserMessage', id: randomUUID(), content: [{ type: 'text', text }] } }),
    agent: (text) => line('event_msg', { type: 'item_completed', item: { type: 'AgentMessage', id: randomUUID(), content: [{ type: 'Text', text }] } }),
  }
}

export const INTERRUPTED = [{ type: 'text', text: '[Request interrupted by user]' }]

export const QUESTIONS = [
  { question: 'Which way?', header: 'Way', multiSelect: false, options: [{ label: 'Left', description: 'The short one' }, { label: 'Right', description: 'The long one' }] },
  { question: 'Who should hear of it?', header: 'Who', multiSelect: true, options: [{ label: 'Customer', description: 'By email' }, { label: 'Shop owner', description: 'In the summary' }] },
  { question: 'How often?', header: 'Often', multiSelect: false, options: [{ label: 'Hourly', description: '' }, { label: 'Daily', description: '' }] },
]

/** Has the agent show a dialog. The function it returns gives the answer once there is one. */
export async function asksOnScreen(talk: { tmux: string }, asked: { questions: typeof QUESTIONS } | { permission: string; box?: boolean } | { plan: string; file?: string; codex?: boolean; box?: boolean } | { pane: string; box: true }) {
  const base = path.join(loadState().home, `dialog-${randomUUID()}`)
  fs.writeFileSync(`${base}.asked`, JSON.stringify(asked))
  typeIn(talk.tmux, `dialog ${base}.asked ${base}.answered`)
  await expect.poll(() => capturePane(talk.tmux)).toContain('questions' in asked ? asked.questions[0].question : 'pane' in asked ? asked.pane : 'plan' in asked ? (asked.codex ? 'Implement this plan?' : 'Would you like to proceed?') : asked.permission.split('\n').at(-1)!)
  return () => (fs.existsSync(`${base}.answered`) ? JSON.parse(fs.readFileSync(`${base}.answered`, 'utf8')) : undefined)
}

export function endsTurn(talk: { raw: (text: string) => void }, text: string) {
  talk.raw(`${JSON.stringify({ type: 'assistant', uuid: randomUUID(), timestamp: now(), message: { role: 'assistant', stop_reason: 'end_turn', content: [{ type: 'text', text }] } })}\n`)
}

export const setTheme = (page: Page, theme: 'light' | 'dark') =>
  page.evaluate((theme) => { document.documentElement.classList.remove('light', 'dark'); document.documentElement.classList.add(theme) }, theme)

/** Long enough that no phone shows it at once, and no agent's screen either. */
export const planText = (title: string) => `# ${title}

The refund job pays first and records it afterwards. This plan turns that around.

## Changes

1. Add a table \`refund_log\` with one row for each booking.
2. Write the row **before** the payment, in the same step that claims the refund.
3. On a restart, skip every booking that has a row and check its payment instead.

| Step | File | Why |
| --- | --- | --- |
| Table | \`refunds/schema.sql\` | One row for each booking |
| Claim | \`refunds/job.py\` | Nobody pays twice |

## How it is tested

- Stop the job between the two steps and start it again: one payment.
- Run two jobs at once: one payment.

\`\`\`sh
python -m pytest refunds/tests --maxfail=1
\`\`\`

## Not in this plan

Refunds that were already paid twice. They will be listed for you.`

/** Writes what Claude's hook writes when it asks for permission. */
export const needsPermission = (talk: { id: string; file: string }, prompt = 'Claude needs your permission to use Bash') => waits(talk, 'dialog', prompt)

/** Writes what Claude's hook writes when it waits: for an answer, or with "message" after its turn. */
export function waits(talk: { id: string; file: string }, asks: 'dialog' | 'message', prompt?: string) {
  const { env, home, work } = loadState()
  const conversation = path.basename(talk.file, '.jsonl')
  const marker = path.join(env.SESSIONBAY_DATA_DIR, 'markers', `${conversation}.json`)
  fs.mkdirSync(path.dirname(marker), { recursive: true })
  fs.writeFileSync(marker, JSON.stringify({
    conversation, harness: 'claude', cwd: work, config_dir: path.join(home, '.claude'), session_id: talk.id, transcript: talk.file, asks,
    prompt, written_at: new Date(Date.now() + 1000).toISOString(),
  }), { mode: 0o600 })
}

/** Every button is large enough for a finger, with what reaches beyond what is drawn. */
export const smallTargets = (page: Page) =>
  page.locator('[data-chat] button:visible, [data-beside] button:visible, [role=group][aria-label=View] button:visible').evaluateAll((buttons) =>
    buttons.flatMap((b) => {
      const extra = getComputedStyle(b, '::after')
      const height = b.getBoundingClientRect().height + (extra.content !== 'none' && extra.display !== 'none' ? -parseFloat(extra.top) - parseFloat(extra.bottom) || 0 : 0)
      return height < 44 ? [`${b.textContent} ${height}`] : []
    }),
  )

export const log = (page: Page) => page.getByRole('log', { name: 'Conversation' })
export const chatButton = (page: Page) => page.getByRole('button', { name: 'Chat', exact: true })
export const fromEnd = (page: Page) => log(page).evaluate((el) => el.scrollHeight - el.scrollTop - el.clientHeight)
export const sessionURL = (id: string) => `${loadState().baseURL}/sessions/${id}`

/** Ends the session of each test after it. The function it returns opens one's chat. */
export function chatOfEachTest() {
  let id = ''
  test.afterEach(async () => {
    if (id) await kill(id)
    id = ''
  })
  /** Opens the session's page, on the view that it opens by itself. */
  const visit = async (page: Page, talk: { id: string }) => {
    id = talk.id
    await page.goto(sessionURL(talk.id))
  }
  const open = async (page: Page, talk: { id: string }) => {
    await visit(page, talk)
    await chatButton(page).click()
  }
  return { open, visit }
}
