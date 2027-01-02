import { act, cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { APIError, type AgentHold, type ChatEntry, type ChatQuestion, type Wait } from '@/api/types'
import { toBlocks } from '@/components/chat/chatBlocks'
import { parseDialog } from '@/components/chat/chatDialog'
import { ChatView } from '@/components/chat/ChatView'

const api = vi.hoisted(() => ({ getChat: vi.fn(), getChatEntry: vi.fn(), getChatPhoto: vi.fn(), getTerminalScreen: vi.fn(), getAgentScreen: vi.fn(), chooseChatLine: vi.fn(), getChatCommands: vi.fn(),
  answerChatQuestion: vi.fn(), declineChatQuestion: vi.fn(), pressChatKey: vi.fn(),
  askChatAgent: vi.fn(), getChatResult: vi.fn(), forgetChatResult: vi.fn(async () => {}), sendChatMessage: vi.fn(), getChatMessage: vi.fn(), uploadChatPhoto: vi.fn(), getUploadedChatPhoto: vi.fn() }))
vi.mock('@/api/client', () => api)

const AT = '2026-01-01T12:00:00Z'
const shape: ChatQuestion = { text: 'Which shape?', options: [{ label: 'Round', description: 'No corners' }, { label: 'Square' }] }
const sizes: ChatQuestion = { text: 'Which sizes?', multi: true, options: [{ label: 'Small' }, { label: 'Medium' }] }
const asks = (questions: ChatQuestion[], async = false): ChatEntry => ({ id: '10.0', kind: 'tool', at: AT, tool: { id: 'q', verb: 'ask', target: '', questions, async } })

const onTerminal = vi.fn()
/** What the agent's screen has in place of its message box. */
/** What the daemon reads: each time under another name, or `answered` right after an answer. */
let look = 0
// The page of an earlier test can still look once more, which is no look of this one.
const onScreen = (text: string, hold: AgentHold = 'request', answered = false) =>
  api.getAgentScreen.mockImplementation(async (id: string) => ({ hold, text, reading: id === `s${session}` ? `r.${++look}` : 'earlier', answered }))
const seen = (text: unknown) => ({ seen: text, reading: expect.stringMatching(/^r\.\d+$/) })
let session = 0
const show = async (entries: ChatEntry[], props: Partial<Parameters<typeof ChatView>[0]> = {}) => {
  api.getChat.mockResolvedValueOnce({ conversation: 'c~1', entries, newer: 'c~1~20', turn: 'running' }).mockImplementation(async () => ({ conversation: 'c~1', entries: [], newer: 'c~1~20' }))
  const view = render(<ChatView sessionId={`s${session}`} state="running" canWrite onTerminal={onTerminal} {...props} />)
  await act(async () => {})
  return view
}
/** A dialog that is new on the screen takes no key for a moment. */
const settled = (name: string | RegExp) => waitFor(() => expect(screen.getByRole('button', { name })).toHaveAttribute('aria-disabled', 'false'), { timeout: 3000 })
const click = (name: string | RegExp) => act(async () => void fireEvent.click(screen.getByRole('button', { name })))
const card = (name: string) => screen.getByRole('region', { name })

beforeEach(() => {
  session++ // the answers of a session outlive the page
  vi.stubGlobal('ResizeObserver', class { observe() {} disconnect() {} })
  Object.values(api).forEach((f) => f.mockReset())
  api.getChatCommands.mockResolvedValue([])
  onScreen('', '')
  api.answerChatQuestion.mockResolvedValue({ id: 'm', outcome: 'delivered' })
  onTerminal.mockReset()
})
afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
})

describe('answering a question', () => {
  // The page hears of the answer in the conversation before the daemon takes back what it announced.
  it('asks no more once the conversation has the answer, though the daemon still says that it waits', async () => {
    const answered: ChatEntry = { ...asks([shape]), result: { status: 'done', answers: [{ question: shape.text, answer: 'Round' }] } }
    const wait: Wait = { key: 'k', name: 's', session_id: 'c', cwd: '/w', outside: false, asks: 'question', prompt: shape.text, message: '', since: AT }
    await show([answered], { wait })
    expect(screen.queryByRole('region', { name: 'Waiting for your answer' })).toBeNull()
    expect(screen.queryByText('Waiting for your answer')).toBeNull()
  })

  it('still shows another question that the conversation does not have yet', async () => {
    const answered: ChatEntry = { ...asks([shape]), result: { status: 'done', answers: [{ question: shape.text, answer: 'Round' }] } }
    const wait: Wait = { key: 'k', name: 's', session_id: 'c', cwd: '/w', outside: false, asks: 'question', prompt: sizes.text, message: '', since: AT }
    await show([answered], { wait })
    expect(screen.getByRole('region', { name: 'Waiting for your answer' })).toBeInTheDocument()
  })

  // The agent was killed while it asked, and was started again.
  it('drops a question from before the agent was started, and takes a message', async () => {
    api.getChat.mockResolvedValueOnce({ conversation: 'c~1', entries: [asks([shape])], newer: 'c~1~20', turn: 'running', started: '2026-01-01T12:05:00Z', idle_since: '2026-01-01T12:05:01Z' })
    api.getChat.mockImplementation(async () => ({ conversation: 'c~1', entries: [], newer: 'c~1~20', started: '2026-01-01T12:05:00Z', idle_since: '2026-01-01T12:05:01Z' }))
    api.sendChatMessage.mockResolvedValue({ id: 'm', outcome: 'delivered' })
    render(<ChatView sessionId={`s${session}`} state="running" canWrite onTerminal={onTerminal} />)
    await act(async () => {})
    expect(screen.queryByRole('button', { name: 'Send answer' })).toBeNull()
    expect(screen.queryByText('Waiting for your answer')).toBeNull()
    fireEvent.change(screen.getByRole('textbox'), { target: { value: 'retry' } })
    await click('Send')
    expect(api.sendChatMessage).toHaveBeenCalledOnce()
  })

  it('sends one choice', async () => {
    await show([asks([shape])])
    expect(screen.getByRole('button', { name: 'Send answer' })).toBeDisabled()
    fireEvent.click(screen.getByRole('radio', { name: /Round/ }))
    fireEvent.click(screen.getByRole('radio', { name: 'Square' }))
    await click('Send answer')
    expect(api.answerChatQuestion).toHaveBeenCalledExactlyOnceWith(`s${session}`, expect.any(String), { conversation: 'c~1', entry: '10.0' }, [{ choices: [1], own: '' }])
    expect(card('Your answer was sent')).toBeInTheDocument()
    expect(screen.getByRole('radio', { name: 'Square' })).toBeDisabled()
  })

  it('needs the words when "Something else" is chosen, and drops the choice', async () => {
    await show([asks([shape])])
    fireEvent.click(screen.getByRole('radio', { name: /Round/ }))
    fireEvent.click(screen.getByRole('radio', { name: 'Something else' }))
    const own = screen.getByRole('textbox', { name: 'Your own answer to: Which shape?' })
    fireEvent.change(own, { target: { value: '  ' } })
    expect(screen.getByRole('button', { name: 'Send answer' })).toBeDisabled()
    fireEvent.change(own, { target: { value: ' A star ' } })
    await click('Send answer')
    expect(api.answerChatQuestion.mock.calls[0][3]).toEqual([{ choices: [], own: 'A star' }])
  })

  it('takes several questions, and keeps them while the user looks elsewhere', async () => {
    const first = await show([asks([shape, sizes])])
    expect(screen.getByRole('button', { name: /0 of 2 answered/ })).toBeInTheDocument()
    fireEvent.click(screen.getByRole('checkbox', { name: 'Medium' }))
    fireEvent.click(screen.getByRole('checkbox', { name: 'Small' }))
    fireEvent.click(screen.getByRole('checkbox', { name: 'Something else' }))
    fireEvent.change(screen.getByRole('textbox'), { target: { value: 'Tiny' } })
    expect(screen.getByRole('button', { name: 'Send 2 answers' })).toBeDisabled()
    first.unmount()
    await show([asks([shape, sizes])])
    fireEvent.click(screen.getByRole('radio', { name: /Round/ }))
    expect(screen.getByRole('button', { name: '2 of 2 answered' })).toBeDisabled()
    await click('Send 2 answers')
    expect(api.answerChatQuestion.mock.calls[0][3]).toEqual([{ choices: [0], own: '' }, { choices: [0, 1], own: 'Tiny' }])
  })

  it.each([
    ['refused', async () => ({ id: 'm', outcome: 'refused', reason: 'question' }), /not on the agent’s screen now/],
    ['refused while somebody types', async () => ({ id: 'm', outcome: 'refused', reason: 'busy' }), /Somebody types in Terminal.*nothing was sent/],
    ['off', async () => { throw new APIError('The answers do not fit the question.', 400, { error: '' }) }, /do not fit/],
  ])('keeps the choices when it was %s', async (_, answer, says) => {
    api.answerChatQuestion.mockImplementation(answer)
    await show([asks([shape])])
    fireEvent.click(screen.getByRole('radio', { name: 'Square' }))
    await click('Send answer')
    expect(screen.getByRole('alert')).toHaveTextContent(says)
    expect(screen.getByRole('radio', { name: 'Square' })).toBeChecked()
    expect(screen.getByRole('button', { name: 'Send answer' })).toBeEnabled()
  })

  it.each([
    ['the daemon cannot tell', async () => ({ id: 'm', outcome: 'unconfirmed' })],
    ['the connection is lost', async () => { throw new TypeError('Failed to fetch') }],
  ])('says that it may not have arrived when %s', async (_, answer) => {
    api.answerChatQuestion.mockImplementation(answer)
    await show([asks([shape])])
    fireEvent.click(screen.getByRole('radio', { name: 'Square' }))
    await click('Send answer')
    expect(within(card('Your answer may not have arrived')).queryByRole('radio')).toBeNull()
    expect(card('Your answer may not have arrived')).toHaveTextContent('finish it there')
    await click('Open Terminal')
    expect(onTerminal).toHaveBeenCalledOnce()
    await click('Back to the question')
    expect(screen.getByRole('radio', { name: 'Square' })).toBeChecked()
  })

  describe('Enter in "Something else"', () => {
    const words = (name: string) => screen.getByRole('textbox', { name: `Your own answer to: ${name}` })
    const enter = (el: Element, more = {}) => act(async () => fireEvent.keyDown(el, { key: 'Enter', ...more }))
    const own = (n: number) => fireEvent.click(screen.getAllByRole(n === 0 ? 'radio' : 'checkbox', { name: 'Something else' })[0])

    it('answers, and with Shift begins a new line', async () => {
      await show([asks([shape])])
      own(0)
      expect(await enter(words('Which shape?'))).toBe(false) // nothing is written yet
      fireEvent.change(words('Which shape?'), { target: { value: 'A star' } })
      expect(await enter(words('Which shape?'), { shiftKey: true })).toBe(true)
      expect(await enter(words('Which shape?'), { isComposing: true })).toBe(true)
      expect(await enter(words('Which shape?'), { keyCode: 229 })).toBe(true)
      expect(api.answerChatQuestion).not.toHaveBeenCalled()
      expect(await enter(words('Which shape?'))).toBe(false)
      expect(api.answerChatQuestion.mock.calls.map((c) => c[3])).toEqual([[{ choices: [], own: 'A star' }]])
    })

    it('goes on to the next question without an answer, and sends once there is none', async () => {
      Element.prototype.scrollIntoView = vi.fn()
      await show([asks([shape, sizes])])
      own(1)
      fireEvent.change(words('Which sizes?'), { target: { value: 'Huge' } })
      await enter(words('Which sizes?'))
      expect(screen.getByRole('radio', { name: /Round/ })).toHaveFocus()
      expect(api.answerChatQuestion).not.toHaveBeenCalled()
      own(0)
      await enter(words('Which sizes?'))
      expect(words('Which shape?')).toHaveFocus()
      fireEvent.change(words('Which shape?'), { target: { value: 'A star' } })
      await enter(words('Which shape?'))
      expect(api.answerChatQuestion.mock.calls.map((c) => c[3])).toEqual([[{ choices: [], own: 'A star' }, { choices: [], own: 'Huge' }]])
    })

    it('is a new line on a touch screen', async () => {
      vi.stubGlobal('matchMedia', (query: string) => ({ matches: query === '(pointer: coarse)', media: query, addEventListener() {}, removeEventListener() {} }))
      await show([asks([shape])])
      own(0)
      fireEvent.change(words('Which shape?'), { target: { value: 'A star' } })
      expect(await enter(words('Which shape?'))).toBe(true)
      expect(api.answerChatQuestion).not.toHaveBeenCalled()
    })
  })

  it('declines', async () => {
    api.declineChatQuestion.mockResolvedValue({ id: 'm', outcome: 'delivered' })
    await show([asks([shape])])
    await click('Don’t answer')
    expect(api.declineChatQuestion).toHaveBeenCalledOnce()
    expect(api.answerChatQuestion).not.toHaveBeenCalled()
    expect(card('The question was closed')).toBeInTheDocument()
  })

  it('leaves the message box to a question that holds nobody', async () => {
    await show([asks([{ text: 'Which?' }], true)])
    const calm = within(card('The agent has a question'))
    expect(calm.queryByRole('button', { name: 'Don’t answer' })).toBeNull()
    expect(calm.getByRole('textbox')).toBeInTheDocument()
    expect(screen.getByPlaceholderText('Or write something else')).toBeInTheDocument()
  })

  it('leads to the terminal where SessionBay cannot type', async () => {
    await show([asks([shape])], { canWrite: false })
    expect(screen.getByRole('radio', { name: /Round/ })).toBeDisabled()
    expect(screen.queryByText('Something else')).toBeNull()
    await click('Answer in Terminal')
    expect(onTerminal).toHaveBeenCalledOnce()
  })

  it('leads to the terminal for more options than there are digits', async () => {
    await show([asks([{ text: 'Which?', options: Array.from({ length: 9 }, (_, i) => ({ label: `No. ${i}` })) }])])
    expect(screen.queryByRole('button', { name: 'Send answer' })).toBeNull()
    await click('Answer in Terminal')
    expect(onTerminal).toHaveBeenCalledOnce()
  })

  it('has a picture beside every title', async () => {
    await show([asks([shape])])
    expect(card('Waiting for your choice').querySelector('h2 svg')).not.toBeNull()
  })

  it('puts the answers of one call together', () => {
    const answer = (id: string, question: string): ChatEntry => ({ id, kind: 'tool', at: AT, result: { for: 'q', status: 'done', answers: [{ question, answer: id }] } })
    const [block] = toBlocks([asks([shape, sizes]), answer('20.0', 'Which shape?'), answer('30.0', 'Which sizes?')])
    expect(block.type === 'ask' && block.call.result?.answers?.map((a) => a.answer)).toEqual(['20.0', '30.0'])
  })
})

const RULE = '─'.repeat(80)
const CLAUDE = `● Bash(touch a)
  1. an old list

${RULE}
 Bash command

   touch a
   1. echo
   Make a file

 Do you want to proceed?
 ❯ 1. Yes
   2. Yes, and don't ask again for touch
      commands
   3. No

 Esc to cancel · Tab to amend
`
/** The end of a command that is taller than the screen, as Claude 2.1.358 shows it. */
const TALL = ` │  the screen" && echo "part 25 of a very long command that fills the screen"
 │  "part 40 of a very long command that fills the screen" && touch
 │  long-done.txt
${'╌'.repeat(80)}
 Do you want to proceed?
 ❯ 1. Yes
   2. Yes, and always allow access to /home/me/project from this project
   3. Yes, and switch to auto mode · auto mode handles these prompts for you
   4. No
 ↑ 24 more lines
 tab to amend · ctrl+x r to report unwanted prompt · esc to cancel
`
const CODEX_MODEL = `
  >_ OpenAI Codex (v0.180.0)
     ~/homeos
  permissions: YOLO mode


${'\n'.repeat(12)}
  Select Model and Effort


› 1. GPT-6.2 Sol (current)
  2. GPT-6.3 Astra

  enter select · esc back
`
const CODEX = `• I will do it.


  Would you like to run the following command?

  $ touch a


› 1. Yes, proceed (y)
  2. No, and tell Codex what to do differently (esc)

  Press enter to confirm or esc to cancel
`

const HELD = `  it below.

${'─'.repeat(45)}
 Held message from another session

 Message body (this is what will be
 delivered):
${'╌'.repeat(45)}
 Please say hello.
${'╌'.repeat(45)}
 Deliver by default: /config → Messaging →
 Messages from your other sessions
 ❯ Deny — drop it and tell the sender it was
   declined
   Deliver this message to Claude

 ctrl+x a to always deliver › · esc to
 cancel
`
const MODEL = `❯ /model
${'▔'.repeat(80)}
  Select model
  Your pick is the default for new sessions.

    1. Opus 5.6              For complex work
  ❯ 2. Haiku 5.5 ✔           Fastest for
                             quick answers
    ▸   More models

  ◐ Medium effort (default) ←/→ to adjust

  ↑/↓ to navigate · s to use this session only · enter to save · esc to cancel
`

describe('parseDialog', () => {
  it('finds what Claude asks', () => {
    const dialog = parseDialog(CLAUDE)!
    expect(dialog.before).toMatch(/^ Bash command[^]*1\. echo[^]*proceed\?$/)
    expect(dialog.options).toEqual([
      { key: '1', line: '❯ 1. Yes', text: 'Yes', current: true },
      { key: '2', line: "2. Yes, and don't ask again for touch", text: "Yes, and don't ask again for touch\ncommands", current: false },
      { key: '3', line: '3. No', text: 'No', current: false },
    ])
    expect(dialog.after).toBe(' Esc to cancel · Tab to amend')
    expect(CLAUDE.trimEnd().endsWith(dialog.seen)).toBe(true)
  })

  it('looks above the line that names the session, which counts as seen', () => {
    const dialog = parseDialog(`${CLAUDE}────────────────────── the name ─\n`)!
    expect(dialog.options).toHaveLength(3)
    expect(dialog.after).toBe(' Esc to cancel · Tab to amend')
    expect(dialog.seen).toMatch(/the name ─$/)
  })

  it('finds what Codex asks', () => {
    const dialog = parseDialog(CODEX)!
    expect(dialog.before).toBe('  Would you like to run the following command?\n\n  $ touch a')
    expect(dialog.options.map((o) => o.key)).toEqual(['1', '2'])
  })

  it('hides no part of a command that draws a line', () => {
    const dialog = parseDialog(CLAUDE.replace('   touch a\n', `   rm -r b\n   ${'─'.repeat(40)}\n   touch a\n`))!
    expect(dialog.before).toContain('rm -r b')
  })

  it('knows whether all of it is on the screen', () => {
    expect(parseDialog(CLAUDE)!.whole).toBe(true)
    expect(parseDialog(CODEX)!.whole).toBe(true)
    expect(parseDialog(TALL)!.whole).toBe(false)
    // Without its beginning, and without the note.
    expect(parseDialog(TALL.replace(' ↑ 24 more lines\n', ''))!.whole).toBe(false)
    expect(parseDialog(`${RULE}\n${TALL}`)!.whole).toBe(false)
    expect(parseDialog(CODEX.slice(CODEX.indexOf('  Would')))!.whole).toBe(false)
    // Before the first message there is only Codex's own title above it.
    const fresh = parseDialog(CODEX_MODEL)!
    expect([fresh.whole, fresh.options.map((o) => o.text), fresh.before]).toEqual([true, ['GPT-6.2 Sol (current)', 'GPT-6.3 Astra'], '  Select Model and Effort'])
    // Something that is higher than the screen can have such a line too, but not as its title.
    expect(parseDialog(CODEX_MODEL.slice(CODEX_MODEL.indexOf('     ~/homeos')))!.whole).toBe(false)
    expect(parseDialog(CODEX_MODEL.replace(/^\n/, '  echo\n'))!.whole).toBe(false)
    for (const part of ['touch a … touch z', 'touch a\n   … +12 lines', 'touch a\n   [... 3 omitted]', 'touch a\n   12 more lines']) {
      // The agent left it out itself, so Terminal has no more of it.
      expect(parseDialog(CLAUDE.replace('touch a\n   1.', `${part}\n   1.`))).toMatchObject({ whole: true, shortened: true })
    }
    expect(parseDialog(CLAUDE)!.shortened).toBe(false)
  })

  it('has all of a menu of Codex that goes on below, which an arrow alone says', () => {
    const top = '\n  >_ OpenAI Codex (v0.180.0)\n     ~/work\n\n\n\n'
    const hooks = parseDialog(`${top}  Hooks\n  Lifecycle hooks from config and enabled plugins.\n\n  Event                 Installed   Active      Description\n\n› PreToolUse            0           0           Before a tool executes\n  PermissionRequest     1           1           When permission is requested\n↓\n\n  enter details · esc close\n`, false, true)!
    expect(hooks.before).toMatch(/^ {2}Hooks\n[^]*› PreToolUse[^]*\n↓\n\n {2}enter details · esc close$/)
    expect(hooks.controls.map((c) => `${c.key} ${c.does}`)).toEqual(['Up move', 'Down move', 'Left switch', 'Right switch', 'Enter details'])
    const models = `${top}  Select Model and Effort\n\n\n› 1. GPT-6.3 Astra (current)  Our most capable\n  2. GPT-6.2 Sol              Fast\n↓\n  enter select · esc back\n`
    expect(parseDialog(models, false, true)!.options.map((o) => o.text)).toEqual(['GPT-6.3 Astra (current)  Our most capable', 'GPT-6.2 Sol              Fast'])
    // Of a request nobody has seen all then.
    expect(parseDialog(models)!.whole).toBe(false)
    expect(parseDialog(models.replace('↓\n', '\n'))!.whole).toBe(true)
  })

  it('takes a screen without a list as it is, and an empty one for none', () => {
    expect(parseDialog('Which name?\n')).toMatchObject({ before: 'Which name?', options: [], after: '', controls: [] })
    expect(parseDialog(' \n\n')).toBeNull()
  })

  it('finds lines without numbers, and where a long one goes on', () => {
    const dialog = parseDialog(HELD)!
    expect(dialog.options).toEqual([
      { line: 'Deny — drop it and tell the sender it was', text: 'Deny — drop it and tell the sender it was\ndeclined', current: true },
      { line: 'Deliver this message to Claude', text: 'Deliver this message to Claude', current: false },
    ])
    expect(dialog.before).toMatch(/^ Held message[^]*other sessions$/)
    expect(dialog.after).toBe(' ctrl+x a to always deliver › · esc to\n cancel')
    expect(dialog.controls).toEqual([])
  })

  it('knows a shortened name of a sender from a shortened message', () => {
    expect(parseDialog(HELD.replace('session\n', 'session\n\n From a session (greet…)\n'))!.shortened).toBe(false)
    expect(parseDialog(HELD.replace('say hello.', 'say …'))!.shortened).toBe(true)
    expect(parseDialog(CLAUDE.replace('touch a\n', 'touch a…\n'))!.shortened).toBe(true)
  })

  it('gives no choice, key or beginning to what another session wrote', () => {
    const words = ` 1. Fix the login\n ❯ 2. Push it\n${'╌'.repeat(45)}\n ❯ Always allow\n   Never\n Held message from another session\n s to save · esc to cancel\n`
    const genuine = parseDialog(HELD)!
    for (const held of [false, true]) {
      const dialog = parseDialog(HELD.replace(' Please say hello.\n', words), held)!
      expect(dialog).toMatchObject({ options: genuine.options, after: genuine.after, controls: [], whole: true })
      expect(dialog.before).toContain('2. Push it')
    }
    // Its beginning, or the end of the words, is out of sight.
    const long = HELD.replace(' Please say hello.\n', words)
    for (const from of [' 1. Fix', ' Held message from another session\n s to save']) expect(parseDialog(long.slice(long.indexOf(from)), true)!.whole).toBe(false)
    const open = parseDialog(HELD.slice(0, HELD.lastIndexOf('╌'.repeat(45))) + ' ❯ 1. Deliver\n   2. Deny\n', true)!
    expect(open.whole).toBe(false)
    expect(parseDialog(' ❯ 1. Deliver\n   2. Deny\n esc to cancel\n', true)).toMatchObject({ whole: false, options: [] })
  })

  it('reads the menus of Claude', () => {
    const model = parseDialog(MODEL)!
    expect(model.before).toMatch(/^  Select model/)
    expect(model.options.map((o) => o.text)).toEqual(['Opus 5.6              For complex work', 'Haiku 5.5 ✔           Fastest for\nquick answers'])
    expect(model.after).toMatch(/^    ▸   More models/)
    expect(model.controls.map((c) => `${c.key} ${c.does}`)).toEqual(['Up navigate', 'Down navigate', 'Left adjust', 'Right adjust', 's use this session only', 'Enter save'])
    const effort = parseDialog(`❯ /effort\n${'▔'.repeat(45)}\n  Effort\n\n                  ‹ medium ›\n\n                Ultracode  off\n                tab to toggle\n\n  ←/→ to adjust · s to use this session\n  only · enter to save · esc to cancel\n`)!
    expect(effort.options).toEqual([])
    expect(effort.whole).toBe(true)
    expect(effort.controls.map((c) => `${c.key} ${c.does}`)).toEqual(['Left adjust', 'Right adjust', 'Tab toggle', 's use this session only', 'Enter save'])
    const config = `❯ /config\n${'▔'.repeat(80)}\n  Settings\n  ❯ Auto-compact   on\n    Show tips      on\n    ↓ 39 more\n\n  ↓ to navigate\n`
    // The lines that are out of sight are reached with the arrows.
    expect(parseDialog(config, false, true)!.controls.map((c) => c.key)).toEqual(['Up', 'Down', 'Left', 'Right'])
  })

  it.each([
    ['numbered lines need none', `${RULE}\n  Pick\n  ❯ 1. A\n    2. B\n\n  ↑/↓ to navigate · enter to select · esc to cancel\n`, []],
    ['a slider beside them', `${RULE}\n  Model\n  ❯ 1. A\n    2. B\n\n  ◐ Medium effort ←/→ to adjust\n\n  ↑/↓ to navigate · enter to save · esc to cancel\n`, ['Left adjust', 'Right adjust', 'Enter save']],
    ['a slider alone', `${RULE}\n  Effort\n   low  high\n\n  ←/→ to adjust · s to use this session only · enter to save\n`, ['Left adjust', 'Right adjust', 's use this session only', 'Enter save']],
    ['lines without numbers', `${RULE}\n  Memory\n  ❯ User\n    Project\n\n  ↑/↓ to navigate · enter to select · esc to close\n`, []],
    ['a dialog that names no keys', `${RULE}\n  Held message\n  ❯ Deny\n    Deliver\n\n  esc to cancel\n`, []],
  ])('takes the keys from what the agent says: %s', (_, text, controls) => {
    expect(parseDialog(text)!.controls.map((c) => `${c.key} ${c.does}`)).toEqual(controls)
  })
})

describe('a dialog on the agent’s screen', () => {
  const wait: Wait = { key: 'k', name: 's', session_id: 'c', cwd: '/w', outside: false, asks: 'dialog', prompt: 'Claude needs your permission', message: '', since: AT }
  const go: ChatEntry = { id: '10.0', kind: 'user', at: AT, text: 'go' }

  it('presses the line that was tapped, for the screen that was seen', async () => {
    onScreen(CLAUDE)
    api.pressChatKey.mockResolvedValue({ pressed: true })
    await show([go], { wait })
    await settled(/^2\. Yes, and/)
    onScreen('', '')
    await click(/^2\. Yes, and/)
    expect(api.pressChatKey).toHaveBeenCalledExactlyOnceWith(`s${session}`, '2', seen(parseDialog(CLAUDE)!.seen))
    // The agent's work is no question.
    await waitFor(() => expect(within(card('Permission request')).queryByLabelText("The agent's screen")).toBeNull())
    expect(screen.queryByRole('textbox')).toBeNull()
  })

  it('hides the line about the state with its height, which would make the page scroll', async () => {
    onScreen(CLAUDE)
    await show([go], { wait })
    await settled('Cancel')
    const rows = screen.getAllByRole('status').map((line) => line.parentElement!).filter((row) => row.classList.contains('sr-only'))
    expect(rows).toHaveLength(1)
    expect(rows[0]).not.toHaveClass('min-h-11')
  })

  it('can be cancelled, and says when the screen was another one by then', async () => {
    onScreen(CLAUDE)
    api.pressChatKey.mockResolvedValue({ pressed: false, reason: 'question' })
    await show([go], { wait })
    await settled('Cancel')
    await click('Cancel')
    expect(api.pressChatKey.mock.calls[0][1]).toBe('Escape')
    expect(screen.getByText(/The screen has changed, so nothing was chosen/)).toBeInTheDocument()
    await settled('Cancel')
  })

  it('says how long the agent still waits, and takes an answer while that runs down', async () => {
    let left = 76
    api.getAgentScreen.mockImplementation(async () => ({ hold: 'request', text: CLAUDE, reading: `r.${++look}`, time_left: `0:${--left}` }))
    api.pressChatKey.mockResolvedValue({ pressed: true })
    await show([go], { wait })
    await settled('1. Yes')
    const first = screen.getByText(/goes on without you in 0:/).textContent
    await waitFor(() => expect(screen.getByText(/goes on without you in 0:/).textContent).not.toBe(first), { timeout: 3000 })
    expect(screen.getByRole('button', { name: '1. Yes' })).toHaveAttribute('aria-disabled', 'false')
    await click('1. Yes')
    expect(api.pressChatKey).toHaveBeenCalledExactlyOnceWith(`s${session}`, '1', seen(parseDialog(CLAUDE)!.seen))
  })

  describe('that follows another one', () => {
    const next = CLAUDE.replace('   touch a\n', '   rm -r everything\n')
    const yes = () => screen.getByRole('button', { name: '1. Yes' })
    const wait1s = () => act(async () => void (await vi.advanceTimersByTimeAsync(1000)))
    const poll = () => act(async () => void (await vi.advanceTimersByTimeAsync(2000)))
    beforeEach(async () => {
      vi.useFakeTimers()
      api.pressChatKey.mockResolvedValue({ pressed: true })
      onScreen(CLAUDE)
      await show([go], { wait })
    })
    afterEach(() => void vi.useRealTimers())

    it('takes no second tap that was meant for the first', async () => {
      fireEvent.click(yes())
      expect(api.pressChatKey).not.toHaveBeenCalled()
      await wait1s()
      onScreen(next)
      fireEvent.click(yes())
      await act(async () => void (await vi.advanceTimersByTimeAsync(300)))
      expect(screen.getByLabelText("The agent's screen")).toHaveTextContent('rm -r everything')
      expect(screen.getByText('This is new on the screen. Read it first.')).toBeInTheDocument()
      for (const name of ['1. Yes', 'Cancel']) fireEvent.click(screen.getByRole('button', { name }))
      await act(async () => void (await vi.advanceTimersByTimeAsync(650)))
      fireEvent.click(yes())
      expect(api.pressChatKey).toHaveBeenCalledOnce()
      await wait1s()
      fireEvent.click(yes())
      expect(api.pressChatKey).toHaveBeenLastCalledWith(`s${session}`, '1', seen(parseDialog(next)!.seen))
    })

    it('gets nothing from a finger that went down before it came', async () => {
      await wait1s()
      fireEvent.pointerDown(yes())
      onScreen(next)
      await poll()
      await wait1s()
      fireEvent.click(yes())
      expect(api.pressChatKey).not.toHaveBeenCalled()
      expect(screen.getByText(/The screen has changed, so nothing was chosen/)).toBeInTheDocument()
      // Nor from one that went down while nothing could be pressed.
      onScreen(CLAUDE)
      await act(async () => void (await vi.advanceTimersByTimeAsync(700)))
      fireEvent.pointerDown(screen.getByRole('button', { name: 'Cancel' }))
      await wait1s()
      fireEvent.click(screen.getByRole('button', { name: 'Cancel' }))
      expect(api.pressChatKey).not.toHaveBeenCalled()
    })

    it.each(['Enter', ' '])('gets nothing from a key that is held since before it came (%j)', async (key) => {
      // As a browser does: Enter clicks with each keydown, a space with keyup.
      const down = (name: string, repeat = false) => {
        const button = screen.getByRole('button', { name })
        if (fireEvent.keyDown(button, { key, repeat }) && key === 'Enter') fireEvent.click(button)
      }
      const up = (name: string) => {
        const button = screen.getByRole('button', { name })
        if (fireEvent.keyUp(button, { key }) && key === ' ') fireEvent.click(button)
      }
      for (const [name, pressed] of [['1. Yes', '1'], ['Cancel', 'Escape']]) {
        api.pressChatKey.mockClear()
        onScreen(CLAUDE)
        await poll()
        await wait1s()
        down(name)
        if (key === 'Enter') expect(api.pressChatKey).toHaveBeenCalledOnce()
        onScreen(next)
        await poll()
        await wait1s()
        api.pressChatKey.mockClear()
        for (const repeat of [true, true, false]) down(name, repeat)
        up(name)
        expect(api.pressChatKey).not.toHaveBeenCalled()
        down(name)
        up(name)
        expect(api.pressChatKey).toHaveBeenCalledExactlyOnceWith(`s${session}`, pressed, seen(parseDialog(next)!.seen))
      }
    })

    it('takes one answer, and any number of steps', async () => {
      await wait1s()
      for (const key of ['ArrowDown', 'ArrowUp']) {
        fireEvent.keyDown(document.body, { key })
        fireEvent.keyUp(document.body, { key })
        await act(async () => void (await vi.advanceTimersByTimeAsync(300)))
      }
      expect(api.pressChatKey).toHaveBeenCalledTimes(2)
      onScreen(CLAUDE, 'request', true)
      fireEvent.click(yes())
      await poll()
      await poll()
      fireEvent.click(yes())
      expect(api.pressChatKey).toHaveBeenCalledTimes(3)
      expect(screen.getByText(/^Answered\./)).toBeInTheDocument()
      // The agent asks the very same again, and nobody saw the first one go.
      onScreen(CLAUDE)
      const isNew = () => screen.queryByText(/^This is new on the screen/)
      for (let n = 0; n < 30 && !isNew(); n++) await act(async () => void (await vi.advanceTimersByTimeAsync(100)))
      expect(isNew()).toBeInTheDocument()
      fireEvent.click(yes())
      expect(api.pressChatKey).toHaveBeenCalledTimes(3)
      await wait1s()
      fireEvent.click(yes())
      expect(api.pressChatKey).toHaveBeenCalledTimes(4)
    })

    describe('and a real keyboard', () => {
      const press = (key: string, at: Element = document.body, more = {}) => {
        fireEvent.keyDown(at, { key, ...more })
        fireEvent.keyUp(at, { key })
      }
      const pressed = () => api.pressChatKey.mock.calls.map((c) => c[1])

      it.each([['1', '1'], ['3', '3'], ['Enter', 'Enter'], ['Escape', 'Escape'], ['ArrowLeft', 'Left']])('presses %s', async (key, sent) => {
        await wait1s()
        press(key)
        expect(api.pressChatKey).toHaveBeenCalledExactlyOnceWith(`s${session}`, sent, seen(parseDialog(CLAUDE)!.seen))
      })

      it('sends nothing else, and nothing from where a key means something', async () => {
        await wait1s()
        for (const key of ['4', '0', 'a', ' ', 'Tab']) press(key)
        press('1', document.body, { ctrlKey: true })
        press('Enter', screen.getByRole('button', { name: 'Open Terminal' }))
        const field = document.body.appendChild(document.createElement('textarea'))
        for (const key of ['1', 'Enter', 'Escape']) press(key, field)
        field.remove()
        expect(pressed()).toEqual([])
      })

      it('presses only what is in sight', async () => {
        await wait1s()
        let top = 900 // far below what is in sight
        const place = vi.spyOn(Element.prototype, 'getBoundingClientRect').mockImplementation(function (this: Element) {
          return this.matches('[role=log]') ? new DOMRect(0, 0, 400, 600) : new DOMRect(0, top, 400, 44)
        })
        for (const key of ['1', 'Enter', 'Escape', 'ArrowUp']) press(key)
        top = 10 // behind the pinned message
        press('1')
        expect(pressed()).toEqual([])
        top = 300
        press('1')
        expect(pressed()).toEqual(['1'])
        place.mockRestore()
      })

      it('waits until who was typing has stopped for a second', async () => {
        for (let n = 0; n < 4; n++) {
          await act(async () => void (await vi.advanceTimersByTimeAsync(600)))
          press(n % 2 ? 'x' : '1')
        }
        expect(pressed()).toEqual([])
        await wait1s()
        press('1')
        expect(pressed()).toEqual(['1'])
      })

      it('is one press however long it is held', async () => {
        await wait1s()
        fireEvent.keyDown(document.body, { key: '1' })
        onScreen(next)
        await poll()
        await wait1s()
        for (const repeat of [true, true, false]) fireEvent.keyDown(document.body, { key: '1', repeat })
        expect(pressed()).toEqual(['1'])
        fireEvent.keyUp(document.body, { key: '1' })
        press('1')
        expect(api.pressChatKey).toHaveBeenLastCalledWith(`s${session}`, '1', seen(parseDialog(next)!.seen))
      })
    })
  })

  it('has only the terminal when not all of it is on the screen', async () => {
    onScreen(TALL)
    await show([go], { wait })
    expect(screen.getByText(/Not all of this is on the agent’s screen/)).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: /Yes/ })).toBeNull()
    expect(screen.queryByRole('button', { name: 'Cancel' })).toBeNull()
    await click('Answer in Terminal')
    expect(onTerminal).toHaveBeenCalledOnce()
  })

  it('has none where SessionBay cannot type', async () => {
    api.getTerminalScreen.mockResolvedValue({ text: CLAUDE })
    await show([go], { wait, canWrite: false })
    expect(screen.getByRole('button', { name: /^3\. No/ })).toBeDisabled()
    expect(screen.queryByRole('button', { name: 'Cancel' })).toBeNull()
    expect(screen.getByRole('button', { name: 'Answer in Terminal' })).toBeEnabled()
  })

  it('leaves what the agent asks at its start to the terminal', async () => {
    api.getTerminalScreen.mockResolvedValue({ text: CLAUDE })
    await show([go], { wait: { ...wait, prompt: 'trust this folder?', in_terminal: true } })
    expect(within(card('Waiting for your answer')).getByText('trust this folder?')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: /^3\. No/ })).toBeDisabled()
    expect(screen.queryByRole('group', { name: 'Keys' })).toBeNull()
    expect(screen.queryByRole('textbox')).toBeNull()
  })

  it('comes before a question that holds nobody', async () => {
    onScreen(CODEX)
    await show([asks([shape], true)], { wait })
    expect(card('Permission request')).toBeInTheDocument()
    expect(card('The agent has a question')).toBeInTheDocument()
  })

  it('shows what nobody announced, once it is there twice', async () => {
    vi.useFakeTimers()
    try {
      onScreen(CLAUDE)
      await show([go])
      expect(screen.queryByRole('region', { name: /screen/ })).toBeNull()
      await act(() => vi.advanceTimersByTimeAsync(2000))
      const asked = card('Waiting on the agent’s screen')
      expect(within(asked).getByRole('button', { name: '1. Yes' })).toBeInTheDocument()
      expect(screen.queryByText('Working')).toBeNull()
      expect(screen.queryByRole('textbox')).toBeNull()
      onScreen('', '')
      await act(() => vi.advanceTimersByTimeAsync(2000))
      expect(screen.queryByRole('region', { name: /screen/ })).toBeNull()
      expect(screen.getByRole('textbox')).toBeInTheDocument()
    } finally {
      vi.useRealTimers()
    }
  })

  it('leaves the message box where the agent has its own', async () => {
    vi.useFakeTimers()
    try {
      await show([go])
      await act(() => vi.advanceTimersByTimeAsync(6000))
      expect(document.querySelector('[data-asks]')).toBeNull()
      expect(screen.getByText('Working')).toBeInTheDocument()
    } finally {
      vi.useRealTimers()
    }
  })

  it('shows no dialog of a session whose server went away', async () => {
    onScreen(CLAUDE)
    const { rerender } = await show([])
    await waitFor(() => expect(document.querySelector('[data-asks]')).not.toBeNull(), { timeout: 3000 })
    rerender(<ChatView sessionId={`s${session}`} state="running" canWrite isAway onTerminal={onTerminal} />)
    expect(document.querySelector('[data-asks]')).toBeNull()
  })

  it('does not read the screen for a question that Chat has itself', async () => {
    onScreen(CLAUDE)
    await show([asks([shape])])
    expect(api.getAgentScreen).not.toHaveBeenCalled()
  })

  it('has a dialog that comes before the conversation', async () => {
    onScreen(CLAUDE, 'menu')
    api.getChat.mockRejectedValue(new APIError('none', 409, { error: 'none', reason: 'no_conversation' }))
    render(<ChatView sessionId={`s${session}`} state="running" canWrite onTerminal={onTerminal} />)
    expect(await screen.findByRole('region', { name: 'Open on the agent’s screen' })).toBeInTheDocument()
  })

  it('goes to a line without a number, and gives the words of a stranger no answer of its own', async () => {
    onScreen(HELD, 'message')
    api.chooseChatLine.mockResolvedValue({ pressed: true })
    await show([go], { wait })
    const held = card('Message from another session')
    const [deny, deliver] = ['Deny — drop it and tell the sender it was declined', 'Deliver this message to Claude'].map((name) => within(held).getByRole('button', { name }))
    expect(deny.className).toBe(deliver.className)
    await settled('Deliver this message to Claude')
    fireEvent.keyDown(document.body, { key: 'Enter' })
    fireEvent.keyUp(document.body, { key: 'Enter' })
    expect(api.pressChatKey).not.toHaveBeenCalled()
    await act(async () => void fireEvent.click(deliver))
    expect(api.chooseChatLine).toHaveBeenCalledExactlyOnceWith(`s${session}`, 'Deliver this message to Claude', seen(expect.stringContaining('Please say hello.')))
  })

  it.each(['menu', 'unknown', 'request'] as const)('can use a dialog again that a key left as it was (%s)', async (hold) => {
    vi.useFakeTimers()
    try {
      const pass = (ms: number) => act(async () => void (await vi.advanceTimersByTimeAsync(ms)))
      onScreen(MODEL, hold)
      api.pressChatKey.mockResolvedValue({ pressed: true })
      await show([go])
      await pass(3500)
      const only = () => screen.getByRole('button', { name: /^Use this session only/ })
      const leave = () => screen.getByRole('button', { name: /^(Close|Cancel)$/ })
      const off = () => [only(), leave()].map((button) => button.getAttribute('aria-disabled'))
      expect(only().getAttribute('data-key')).toBe('s')
      expect(off()).toEqual(['false', 'false'])
      onScreen(MODEL, hold, true)
      fireEvent.click(only())
      await pass(2500)
      expect(off()).toEqual(['true', 'true'])
      onScreen(MODEL, hold)
      await pass(3500)
      expect(off()).toEqual(['false', 'false'])
      fireEvent.click(leave())
      expect(api.pressChatKey).toHaveBeenCalledTimes(2)
    } finally {
      vi.useRealTimers()
    }
  })

  it('sends the look at the screen in which the finger went down', async () => {
    onScreen(CLAUDE)
    api.pressChatKey.mockResolvedValue({ pressed: true })
    vi.useFakeTimers()
    try {
      await show([go], { wait })
      const button = () => screen.queryByRole('button', { name: '1. Yes' })
      for (let n = 0; n < 50 && button()?.getAttribute('aria-disabled') !== 'false'; n++) await act(async () => void (await vi.advanceTimersByTimeAsync(100)))
      const yes = button()!
      const down = `r.${look}`
      fireEvent.pointerDown(yes)
      await act(async () => void (await vi.advanceTimersByTimeAsync(4000)))
      expect(`r.${look}`).not.toBe(down)
      fireEvent.click(yes)
      expect(api.pressChatKey).toHaveBeenCalledExactlyOnceWith(`s${session}`, '1', { seen: parseDialog(CLAUDE)!.seen, reading: down })
    } finally {
      vi.useRealTimers()
    }
  })

  it.each([['unanswered', /still there after your answer.*Terminal/], ['unseen', /not shown what the last key did.*Terminal/]])('says that an answer is %s', async (reason, words) => {
    onScreen(CLAUDE)
    api.pressChatKey.mockResolvedValue({ pressed: false, reason })
    await show([go], { wait })
    await settled('1. Yes')
    await click('1. Yes')
    expect(await screen.findByText(words)).toBeInTheDocument()
  })

  it('says when another device was first', async () => {
    onScreen(CLAUDE)
    api.pressChatKey.mockResolvedValue({ pressed: false, reason: 'answered' })
    await show([go], { wait })
    await settled('1. Yes')
    await click('1. Yes')
    expect(await screen.findByText(/had its answer already, maybe from another device/)).toBeInTheDocument()
  })

  it('keeps the buttons of a menu that has more lines than there is room for', async () => {
    onScreen(`${RULE}\n  Permissions\n  ❯ Add a rule\n    Bash(ls)\n    ↓ 147 more\n\n  esc to close\n`, 'menu')
    api.pressChatKey.mockResolvedValue({ pressed: true })
    await show([go])
    for (const name of ['Bash(ls)', 'Up, to move', 'Down, to move', 'Left, to switch', 'Right, to switch']) expect(screen.getByRole('button', { name })).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Open Terminal' })).toBeInTheDocument()
    await settled('Close')
    await click('Close')
    expect(api.pressChatKey).toHaveBeenCalledExactlyOnceWith(`s${session}`, 'Escape', seen(expect.stringContaining('Permissions')))
    // Some menus leave their search field first.
    onScreen(`${RULE}\n  Permissions\n    ↓ 147 more\n\n  / to search · esc to close\n`, 'menu')
    await settled('Close')
    await click('Close')
    expect(api.pressChatKey).toHaveBeenCalledTimes(2)
  })

  it('gives time to read a menu whose lines change by themselves, and none after a key from here', async () => {
    const menu = (...lines: string[]) => `${RULE}\n  Models\n${lines.map((l, i) => `  ${i ? ' ' : '❯'} ${l}`).join('\n')}\n\n  esc to close\n`
    vi.useFakeTimers()
    try {
      const pass = (ms: number) => act(async () => void (await vi.advanceTimersByTimeAsync(ms)))
      const close = () => screen.getByRole('button', { name: 'Close' })
      api.pressChatKey.mockResolvedValue({ pressed: true })
      onScreen(menu('Opus', 'Haiku'), 'menu')
      await show([go])
      await pass(4000)
      expect(close()).toHaveAttribute('aria-disabled', 'false')

      onScreen(menu('Sonnet', 'Haiku'), 'menu')
      await pass(750)
      expect(screen.getByRole('button', { name: 'Sonnet' })).toHaveAttribute('aria-disabled', 'true')
      await pass(1100)
      expect(close()).toHaveAttribute('aria-disabled', 'false')

      // The same lines with other words around them are nothing new.
      onScreen(menu('Sonnet', 'Haiku').replace('esc to close', 'loaded · esc to close'), 'menu')
      await pass(750)
      expect(close()).toHaveAttribute('aria-disabled', 'false')

      onScreen(menu('Low', 'High'), 'menu')
      fireEvent.click(screen.getByRole('button', { name: 'Right, to switch' }))
      await pass(400)
      expect(screen.getByRole('button', { name: 'Low' })).toHaveAttribute('aria-disabled', 'false')
      // Its next change is not from that key.
      onScreen(menu('Low', 'Medium'), 'menu')
      await pass(750)
      expect(screen.getByRole('button', { name: 'Medium' })).toHaveAttribute('aria-disabled', 'true')
    } finally {
      vi.useRealTimers()
    }
  })

  it('leaves to Terminal what the agent shortened where it had no room', async () => {
    api.getAgentScreen.mockResolvedValue({ hold: 'request', text: CLAUDE.replace('touch a\n   1.', 'touch a\n   … +12 lines\n   1.'), reading: 'r.1', cut: true })
    await show([go], { wait })
    expect(await screen.findByText(/Read the rest in Terminal and answer there/)).toBeInTheDocument()
    expect(screen.queryByText(/in Terminal too/)).toBeNull()
    expect(screen.queryByRole('button', { name: '1. Yes' })).toBeNull()
    expect(screen.queryByRole('button', { name: 'Cancel' })).toBeNull()
  })

  it('has the short hints of a menu too', () => {
    const keys = (hints: string) => parseDialog(`${RULE}\n  Configuration\n  Theme  Automatic\n\n  ${hints}\n`, false, true)!.controls.map((c) => `${c.key} ${c.does}`).slice(4)
    expect(keys('left/right group · / search · enter open · esc clear search/close')).toEqual(['Enter open'])
    expect(keys('space toggle · enter save · esc cancel')).toEqual(['Space toggle', 'Enter save'])
    expect(keys('enter resume   esc exit   ^c exit   tab focus')).toEqual(['Enter resume'])
  })

  it('shows all of a menu that has a rule above its hints', () => {
    const resume = parseDialog(` Resume a previous session\n\n › 1m ago   hello\n\n${RULE}\n enter resume   esc exit\n ↑/↓ browse\n`, false, true)!
    expect(resume.seen).toContain('Resume a previous session')
    expect(resume.controls.map((c) => c.key)).toContain('Enter')
  })

  it('answers a request that the agent itself shortened, and chooses nothing beforehand', async () => {
    onScreen(CLAUDE.replace('touch a\n   1.', 'touch a\n   … +12 lines\n   1.'), 'request')
    api.pressChatKey.mockResolvedValue({ pressed: true })
    await show([go], { wait })
    expect(screen.getByText('The agent shows only part of this, in Terminal too.')).toBeInTheDocument()
    expect(screen.queryByText(/Read the rest in Terminal/)).toBeNull()
    await settled('1. Yes')
    expect(screen.getByRole('button', { name: '1. Yes' })).toHaveClass('border-current/25')
    fireEvent.keyDown(document.body, { key: 'Enter' })
    expect(api.pressChatKey).not.toHaveBeenCalled()
    await click('1. Yes')
    expect(api.pressChatKey).toHaveBeenCalledExactlyOnceWith(`s${session}`, '1', seen(expect.stringContaining('+12 lines')))
  })
})

describe('a setting whose name goes on in the next row', () => {
  const settings = (...rows: string[]) => ['▔'.repeat(43), '  Settings  Status   Config   Usage   Stats', '', '  ❯ Auto-compact                      on', ...rows, '    Show tips                         on'].join('\n')
  const names = (...rows: string[]) => parseDialog(settings(...rows), false, true)?.options.map((o) => o.text.replace(/ {3,}/g, '  '))
  const long = '    Continue automatically at usage   on'

  it('has all of it on its button, and is still found by its row', () => {
    const dialog = parseDialog(settings(long, '      limit'), false, true)
    expect(dialog?.options.at(-1)).toMatchObject({ line: 'Continue automatically at usage   on', text: 'Continue automatically at usage limit   on' })
    expect(dialog?.after).not.toContain('limit')
  })

  it.each([
    ['there was room for the word', '    Idle compaction                   on', '      limit'],
    ['the row has a value of its own', long, '      limit                           off'],
    ['the row has a mark', long, '      ✔ limit'],
    ['the row begins at the edge', long, 'limit'],
    ['the row above has no value', '    Continue automatically at usage', '      limit'],
    ['the row begins like a name', long, '      Limits'],
  ])('is left alone when %s', (_, above, below) => {
    expect(names(above, below)).toEqual(['Auto-compact  on', above.trim().replace(/ {3,}/g, '  ')])
  })
})
