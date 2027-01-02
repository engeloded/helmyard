import { act, cleanup, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import type { ChatEntry, ChatPage } from '@/api/types'
import { ChatView } from '@/components/chat/ChatView'
import { Outbox, outboxOf } from '@/components/chat/chatOutbox'

const api = vi.hoisted(() => ({
  getChat: vi.fn(), getChatEntry: vi.fn(), getChatPhoto: vi.fn(), getAgentScreen: vi.fn(), pressChatKey: vi.fn(), chooseChatLine: vi.fn(), askChatAgent: vi.fn(), getChatResult: vi.fn(), forgetChatResult: vi.fn(async () => {}),
  sendChatMessage: vi.fn(), editChatMessage: vi.fn(), getChatMessage: vi.fn(), uploadChatPhoto: vi.fn(), getChatCommands: vi.fn(), getUploadedChatPhoto: vi.fn(), cancelChatLine: vi.fn(),
}))
vi.mock('@/api/client', () => api)

const AT = '2026-01-01T12:00:00Z'
const LATER = '2026-01-01T12:01:00Z'
let n = 0
const show = async (turn: ChatPage['turn'] = 'ended', entries: ChatEntry[] = []) => {
  api.getChat
    .mockResolvedValueOnce({ conversation: 'c~1', entries: [{ id: '1.0', kind: 'user', at: AT, text: 'go' }, ...entries], newer: 'c~1~20', turn })
    .mockResolvedValue({ conversation: 'c~1', entries: [], newer: 'c~1~20' })
  render(<ChatView sessionId={`x${n}`} state="running" canWrite onTerminal={() => {}} />)
  await pass(0)
}
const pass = (ms: number) => act(() => vi.advanceTimersByTimeAsync(ms))
const write = (value: string) => fireEvent.change(screen.getByRole('textbox', { name: 'Message' }), { target: { value } })
const press = (name: string) => act(async () => void fireEvent.click(screen.getByRole('button', { name })))
const sign = () => screen.queryByText(/Runs as a command/)
const running = () => screen.queryByRole('status', { name: 'Your command runs' })

beforeEach(() => {
  n++
  vi.useFakeTimers()
  vi.stubGlobal('ResizeObserver', class { observe() {} disconnect() {} })
  localStorage.clear()
  Object.values(api).forEach((f) => f.mockReset())
  api.forgetChatResult.mockResolvedValue(undefined)
  api.getAgentScreen.mockResolvedValue({ hold: '', text: '' })
  api.sendChatMessage.mockResolvedValue({ id: 'x', outcome: 'delivered' })
  api.getChatCommands.mockResolvedValue({ commands: [] })
})
afterEach(() => {
  cleanup()
  vi.useRealTimers()
  vi.unstubAllGlobals()
})

it('says that a line runs before it is sent, and only then runs it', async () => {
  await show()
  write('ls')
  expect(sign()).toBeNull()
  write('!')
  expect(sign()).toBeInTheDocument()
  expect(screen.getByRole('button', { name: 'Run' })).toBeDisabled()
  write('!ls')
  const box = screen.getByRole('textbox', { name: 'Message' })
  for (const [name, value] of Object.entries({ autocapitalize: 'off', autocorrect: 'off', spellcheck: 'false' })) expect(box).toHaveAttribute(name, value)
  write('ls')
  expect(screen.getByRole('textbox', { name: 'Message' })).toBe(box)
  for (const name of ['autocapitalize', 'autocorrect', 'spellcheck']) expect(box).not.toHaveAttribute(name)
  write('!ls')
  await press('Run')
  expect(api.sendChatMessage).toHaveBeenCalledWith(`x${n}`, { id: expect.any(String), text: '!ls', photos: [], shell: true })
})

it('sends a line with a space before the mark as a message', async () => {
  await show()
  write(' !ls')
  expect(sign()).toBeNull()
  await press('Send')
  expect(api.sendChatMessage).toHaveBeenCalledWith(`x${n}`, { id: expect.any(String), text: '!ls', photos: [] })
})

it('shows that it runs until the conversation has it, and what it printed', async () => {
  await show()
  write('!ls')
  await press('Run')
  expect(running()).toHaveTextContent('!ls')
  expect(screen.getByRole('button', { name: 'Stop' })).toBeEnabled()
  api.getChat.mockResolvedValueOnce({ conversation: 'c~1', newer: 'c~1~30', turn: 'ended', entries: [{ id: '20.0', kind: 'user', at: LATER, text: '! ls' }, { id: '21.0', kind: 'shell', at: LATER, result: { status: 'failed', exit: 2, output: 'nope', lines: 1 } }] })
  await pass(1100)
  expect(running()).toBeNull()
  expect(screen.getByRole('region', { name: 'Output of your command' })).toHaveTextContent('Failed with exit code 2nope')
})

it('goes on showing one that hangs, and stops it', async () => {
  await show()
  api.getAgentScreen.mockResolvedValue({ hold: '', text: '', works: true })
  write('!sleep 600')
  await press('Run')
  for (let i = 0; i < 20; i++) await pass(3000)
  expect(running()).toBeInTheDocument()
  api.askChatAgent.mockResolvedValue({ outcome: 'stopped', returned: [] })
  api.getAgentScreen.mockResolvedValue({ hold: '', text: '' })
  await press('Stop')
  expect(running()).toBeNull()
  expect(screen.getByText('Your command was stopped.')).toBeInTheDocument()
})

it('says that it was stopped also when the conversation tells of the end first', async () => {
  await show()
  api.getAgentScreen.mockResolvedValue({ hold: '', text: '', works: true })
  write('!sleep 600')
  await press('Run')
  let answer = (_: unknown) => {}
  api.askChatAgent.mockReturnValue(new Promise((resolve) => { answer = resolve }))
  await press('Stop')
  api.getAgentScreen.mockResolvedValue({ hold: '', text: '' })
  api.getChat.mockResolvedValueOnce({ conversation: 'c~1', newer: 'c~1~30', turn: 'ended', entries: [{ id: '20.0', kind: 'user', at: LATER, text: '! sleep 600' }, { id: '21.0', kind: 'shell', at: LATER, result: { status: 'failed', output: 'aborted', lines: 1 } }] })
  await pass(1100)
  expect(screen.getByRole('region', { name: 'Output of your command' })).toHaveTextContent('aborted')
  await act(async () => answer({ outcome: 'stopped', returned: [] }))
  expect(screen.getByText('Your command was stopped.')).toBeInTheDocument()
})

it('has Stop for one that it knows only from the agent', async () => {
  api.getAgentScreen.mockResolvedValue({ hold: '', text: '', works: true })
  await show()
  expect(screen.getByRole('button', { name: 'Stop' })).toBeEnabled()
})

it('lets go of one that is over and that the agent did not write down', async () => {
  await show()
  write('!ls')
  await press('Run')
  await pass(6000)
  expect(running()).toBeNull()
})

it('keeps the text of one that was refused, and says why', async () => {
  api.sendChatMessage.mockResolvedValue({ id: 'x', outcome: 'refused', reason: 'shell-unread' })
  await show()
  write('!ls')
  await press('Run')
  expect(screen.getByRole('textbox', { name: 'Message' })).toHaveValue('!ls')
  expect(screen.getByText(/^Nothing ran: .* shorter, or run it in Terminal/)).toBeInTheDocument()
  expect(screen.getByRole('button', { name: 'Open Terminal' })).toBeInTheDocument()
  expect(running()).toBeNull()
})

it('never offers to run one again when nobody knows whether it ran', async () => {
  api.sendChatMessage.mockResolvedValue({ id: 'x', outcome: 'unconfirmed' })
  await show()
  write('!ls')
  await press('Run')
  const card = screen.getByRole('region', { name: 'A command may not have run' })
  expect(card).toHaveTextContent('SessionBay does not run it again')
  expect(screen.queryByRole('button', { name: 'Edit' })).toBeNull()
  await pass(120_000)
  expect(api.sendChatMessage).toHaveBeenCalledOnce()
  await press('Close')
  expect(screen.getByRole('textbox', { name: 'Message' })).toHaveValue('')
})

it('says nothing of a verdict that the agent does not give', async () => {
  await show('ended', [{ id: '2.0', kind: 'user', at: LATER, text: '! true', shell: true }, { id: '2.5', kind: 'user', at: LATER, text: '! no command' }, { id: '3.0', kind: 'shell', at: LATER, result: { status: 'done' } }])
  expect(screen.getByRole('region', { name: 'Output of your command' })).toHaveTextContent(/^No output$/)
  expect(screen.getAllByRole('button', { name: 'Edit your message' })).toHaveLength(1) // only that on "go"
  expect(screen.getByText('! true', { selector: '[data-user-text]' })).toHaveClass('font-mono')
  expect(screen.getByText('! no command', { selector: '[data-user-text]' })).not.toHaveClass('font-mono')
})

it('takes no photos', async () => {
  const box = new Outbox('p1')
  box.write('!ls')
  api.uploadChatPhoto.mockResolvedValue('p.png')
  await box.addPhotos([new File(['x'], 'a.png', { type: 'image/png' })])
  await box.send()
  expect(api.sendChatMessage).not.toHaveBeenCalled()
  expect(box.get()).toMatchObject({ text: '!ls', photos: ['p.png'], notice: { text: expect.stringContaining('takes no photos') } })
})

it('says that a command takes no photos before the tap on Run', async () => {
  await show()
  write('!ls')
  api.uploadChatPhoto.mockResolvedValue('p.png')
  api.getUploadedChatPhoto.mockResolvedValue(new Blob())
  vi.stubGlobal('URL', { ...URL, createObjectURL: () => 'blob:p', revokeObjectURL: () => {} })
  await act(() => outboxOf(`x${n}`).addPhotos([new File(['x'], 'a.png', { type: 'image/png' })]))
  expect(sign()).toBeNull()
  expect(screen.getByText(/A command takes no photos/)).toBeInTheDocument()
  expect(screen.getByRole('button', { name: 'Run' })).toBeDisabled()
  write(' !ls')
  expect(screen.queryByText(/A command takes no photos/)).toBeNull()
  expect(screen.getByRole('button', { name: 'Send' })).toBeEnabled()
})

// What the user goes on writing while a command is on its way is never a part of it.
it.each(['and look at this', '!rm x'])('makes no command of a refused one and "%s"', async (since) => {
  let answer = (_: unknown) => {}
  api.sendChatMessage.mockReturnValueOnce(new Promise((done) => (answer = done)))
  const box = outboxOf(`j${n}`)
  box.write('!ls')
  const sent = box.send()
  box.write(since)
  answer({ id: 'x', outcome: 'refused', reason: 'shell-busy' })
  await sent
  expect(box.get().text).toBe(` !ls\n\n${since}`)
  expect(box.get().notice?.text).toContain('The command is now a text above what you wrote since.')
  await box.send()
  expect(api.sendChatMessage.mock.lastCall![1]).not.toHaveProperty('shell')
})

it('makes no command of one that nobody knows of and what was written since', async () => {
  api.sendChatMessage.mockResolvedValue({ id: 'x', outcome: 'unconfirmed' })
  const box = outboxOf(`j${n}`)
  box.write('!ls')
  await box.send()
  box.write('more')
  box.edit()
  expect(box.get().text).toBe(' !ls\n\nmore')
})

it('has another id for a message than for a lost command with the same text', async () => {
  const { APIError } = await import('@/api/types')
  const box = outboxOf(`l${n}`)
  const ids = () => api.sendChatMessage.mock.calls.map(([, m]) => m.id)
  const lose = async (text: string) => {
    api.sendChatMessage.mockRejectedValueOnce(new TypeError('gone'))
    api.getChatMessage.mockRejectedValue(new APIError('not found', 404, {}))
    box.write(text)
    await box.send()
    for (let i = 0; i < 4; i++) await vi.advanceTimersByTimeAsync(2000)
    expect(box.get().lost).toMatchObject({ text: '!ls' })
  }
  await lose('!ls')
  await lose(' !ls')
  expect(ids()[1]).not.toBe(ids()[0])
  await lose('!ls')
  expect(ids()[2]).not.toBe(ids()[1])
  await lose('!ls') // the very same keeps its id, so that it cannot run twice
  expect(ids()[3]).toBe(ids()[2])
})

const waits = () => screen.queryByRole('status', { name: 'Your command waits' })
const box = () => screen.getByRole('textbox', { name: 'Message' })
/** Sends "!ls" while the agent works, so that it waits. */
const showWaiting = async (text = '!ls') => {
  api.sendChatMessage.mockResolvedValueOnce({ id: 'x', outcome: 'waiting' })
  api.getChatMessage.mockResolvedValue({ id: 'x', outcome: 'waiting' })
  await show('running')
  write(text)
  expect(screen.getByRole('button', { name: 'Run' })).toBeEnabled()
  await press('Run')
}

it('takes a command while the agent works, and shows it waiting, then running', async () => {
  await showWaiting()
  expect(waits()).toHaveTextContent('!lsWaiting. Runs when the agent is done.')
  expect(running()).toBeNull()
  expect(box()).toHaveValue('')
  await pass(10_000)
  expect(waits()).toBeInTheDocument()
  // Messages go on, but there is room for one command only.
  write('!pwd')
  expect(screen.getByRole('button', { name: 'Run' })).toBeDisabled()
  expect(screen.getByText(/Another command waits already/)).toBeInTheDocument()
  write('and the tests')
  await press('Send')
  expect(api.sendChatMessage).toHaveBeenLastCalledWith(`x${n}`, expect.objectContaining({ text: 'and the tests' }))
  expect(waits()).toBeInTheDocument()
  api.getChatMessage.mockResolvedValue({ id: 'x', outcome: 'delivered' })
  await pass(2000)
  expect(waits()).toBeNull()
  expect(running()).toHaveTextContent('!ls')
})

it('gives a command back that is cancelled', async () => {
  await showWaiting('!ls  ')
  const { id } = api.sendChatMessage.mock.lastCall![1]
  api.cancelChatLine.mockResolvedValue({ cancelled: true })
  api.getChatMessage.mockResolvedValue({ id, outcome: 'refused', reason: 'shell-cancelled' })
  await press('Cancel this command')
  expect(api.cancelChatLine).toHaveBeenCalledWith(`x${n}`, id)
  expect(waits()).toBeNull()
  expect(box()).toHaveValue('!ls  ')
  expect(screen.getByRole('button', { name: 'Run' })).toBeEnabled()
})

it('gives a command back on Stop, and never as a part of something else', async () => {
  await showWaiting()
  write('!pwd')
  api.askChatAgent.mockResolvedValue({ outcome: 'stopped', returned: [] })
  api.getChatMessage.mockResolvedValue({ id: 'x', outcome: 'refused', reason: 'shell-cancelled' })
  await press('Stop')
  expect(waits()).toBeNull()
  expect(running()).toBeNull()
  expect(box()).toHaveValue(' !ls\n\n!pwd')
  expect(screen.getByText(/The command is now a text above/)).toBeInTheDocument()
})

it('keeps a command apart from the edit of an earlier message', async () => {
  await showWaiting()
  const outbox = outboxOf(`x${n}`)
  act(() => outbox.startEdit('c~1', { id: '1.0', kind: 'user', text: 'go' }))
  api.getChatMessage.mockResolvedValue({ id: 'x', outcome: 'refused', reason: 'shell-cancelled' })
  await pass(2000)
  expect(box()).toHaveValue('go')
  act(() => outbox.cancelEdit())
  expect(box()).toHaveValue('!ls')
})

it('says why a command waits when that is not the work of the agent', async () => {
  await showWaiting()
  const { id } = api.sendChatMessage.mock.lastCall![1]
  for (const [why, text] of [['draft', 'when the message box in Terminal is empty'], ['question', 'when the agent has your answer'], ['shell-menu', 'when the message box is on the agent’s screen again']]) {
    api.getAgentScreen.mockResolvedValue({ hold: '', text: '', line: { id, text: '!ls', why } })
    await pass(4000)
    expect(waits()).toHaveTextContent(text)
  }
})

it('says that a command was dropped with the daemon, and still has it after a reload', async () => {
  await showWaiting()
  const again = new Outbox(`x${n}`)
  expect(again.get().waiting).toMatchObject({ text: '!ls' })
  api.getChatMessage.mockResolvedValue({ id: 'x', outcome: 'refused', reason: 'shell-dropped' })
  await pass(2000)
  expect(box()).toHaveValue('!ls')
  expect(screen.getByText(/ended before its turn came/)).toBeInTheDocument()
  expect(api.sendChatMessage).toHaveBeenCalledOnce()
})

it('goes on when nobody knows whether a command that waited has run', async () => {
  await showWaiting()
  api.getChatMessage.mockResolvedValue({ id: 'x', outcome: 'unconfirmed' })
  await pass(2000)
  expect(waits()).toBeNull()
  expect(screen.getByRole('region', { name: 'A command may not have run' })).toBeInTheDocument()
})

const OTHER = { id: 'other', text: '!make', why: 'shell-busy' }
/** Another device has sent "!make" while the agent works. */
const showOther = async () => {
  await show('running')
  api.getAgentScreen.mockResolvedValue({ hold: '', text: '', line: OTHER })
  await pass(4000)
  expect(waits()).toHaveTextContent('!make')
}
const otherIsGone = async () => {
  api.getAgentScreen.mockResolvedValue({ hold: '', text: '' })
  await pass(6000)
  expect(waits()).toBeNull()
}

it('has the text of a command from another page where Cancel was pressed', async () => {
  await showOther()
  api.cancelChatLine.mockResolvedValue({ cancelled: true })
  await press('Cancel this command')
  expect(waits()).toBeNull()
  expect(box()).toHaveValue('!make')
  expect(screen.getByRole('button', { name: 'Run' })).toBeEnabled()
  await otherIsGone()
  expect(box()).toHaveValue('!make')
  expect(screen.queryByText(/another page/)).toBeNull()
})

it('has no command of another page where it is too late to cancel', async () => {
  await showOther()
  api.cancelChatLine.mockResolvedValue({ cancelled: false })
  await press('Cancel this command')
  expect(box()).toHaveValue('')
})

it.each([
  ['stopped', '', '!make'],
  ['refused', '', '!make'],
  ['stopped', 'and this', ' !make\n\nand this'],
])('has the text of a command from another page where Stop was pressed: %s, "%s"', async (outcome, written, value) => {
  await showOther()
  if (written) write(written)
  api.askChatAgent.mockResolvedValue({ outcome, ...(outcome === 'refused' && { reason: 'busy' }), returned: [], line: OTHER })
  await press('Stop')
  expect(waits()).toBeNull()
  expect(box()).toHaveValue(value)
  if (outcome === 'refused') expect(screen.getByText(/The agent was not stopped/)).toBeInTheDocument()
  await otherIsGone()
  expect(box()).toHaveValue(value)
})

it.each(['stopped', 'refused'])('has a command of its own back once after Stop: %s', async (outcome) => {
  await showWaiting()
  const { id } = api.sendChatMessage.mock.lastCall![1]
  api.askChatAgent.mockResolvedValue({ outcome, ...(outcome === 'refused' && { reason: 'busy' }), returned: [], line: { ...OTHER, id, text: '!ls' } })
  api.getChatMessage.mockResolvedValue({ id, outcome: 'refused', reason: 'shell-cancelled' })
  await press('Stop')
  await pass(6000)
  expect(box()).toHaveValue('!ls')
})

it('has a command of its own once when it was back before the answer to Stop, also after a reload', async () => {
  await showWaiting()
  const { id } = api.sendChatMessage.mock.lastCall![1]
  api.askChatAgent.mockReturnValue(new Promise(() => {}))
  api.getChatMessage.mockResolvedValue({ id, outcome: 'refused', reason: 'shell-cancelled' })
  await press('Stop')
  await pass(3000)
  expect(box()).toHaveValue('!ls')
  api.getChatResult.mockResolvedValue({ outcome: 'stopped', returned: [], line: { ...OTHER, id, text: '!ls' } })
  const again = new Outbox(`x${n}`)
  await pass(0)
  expect(again.get()).toMatchObject({ text: '!ls', pending: undefined })
})

it.each([
  ['refused', /A command from another page did not run: !make/],
  ['unconfirmed', /not known whether a command from another page has run: !make/],
  ['delivered', null],
])('says what became of a command from another page: %s', async (outcome, text) => {
  await showOther()
  api.getChatMessage.mockRejectedValueOnce(new TypeError('gone')).mockResolvedValue({ id: 'other', outcome, reason: 'shell-dropped' })
  await otherIsGone()
  await pass(3000) // the first look failed
  expect(api.getChatMessage).toHaveBeenCalledWith(`x${n}`, 'other')
  if (text) expect(screen.getByText(text)).toBeInTheDocument()
  else expect(screen.queryByText(/another page/)).toBeNull()
  expect(box()).toHaveValue('')
})

// The answer to Stop or Cancel can take longer than the next look at the agent's screen.
it.each([
  ['Stop', 'stopped'],
  ['Stop', 'refused'],
  ['Cancel this command', ''],
])('has the text of a command from another page once when the screen tells of it before the answer: %s %s', async (button, outcome) => {
  await showOther()
  let answer = (_: unknown) => {}
  const slow = new Promise((done) => (answer = done))
  api.askChatAgent.mockReturnValue(slow)
  api.cancelChatLine.mockReturnValue(slow)
  api.getChatMessage.mockResolvedValue({ id: 'other', outcome: 'refused', reason: 'shell-cancelled' })
  await press(button)
  await otherIsGone()
  expect(screen.getByText(/did not run: !make/)).toBeInTheDocument()
  expect(box()).toHaveValue('')
  await act(async () => answer(outcome ? { outcome, ...(outcome === 'refused' && { reason: 'busy' }), returned: [], line: OTHER } : { cancelled: true }))
  expect(box()).toHaveValue('!make')
  expect(screen.queryByText(/did not run: !make/)).toBeNull()
  await pass(6000)
  expect(box()).toHaveValue('!make')
})

it('keeps the notice of a command that Stop did not cancel', async () => {
  await showOther()
  let answer = (_: unknown) => {}
  api.askChatAgent.mockReturnValue(new Promise((done) => (answer = done)))
  api.getChatMessage.mockResolvedValue({ id: 'other', outcome: 'refused', reason: 'shell-dropped' })
  await press('Stop')
  await otherIsGone()
  await act(async () => answer({ outcome: 'not-working', returned: [] }))
  expect(screen.getByText(/did not run: !make/)).toBeInTheDocument()
  write('on')
  expect(screen.queryByText(/did not run: !make/)).toBeNull()
})

// Stop also reaches a command whose first try goes on.
it.each([['Run', 'Stop'], ['Stop', 'Run']])('has a command once that Stop drops before it waits: the answer to %s, then to %s', async (first) => {
  let ran = (_: unknown) => {}
  let stopped = (_: unknown) => {}
  api.sendChatMessage.mockReturnValueOnce(new Promise((done) => (ran = done)))
  api.askChatAgent.mockReturnValue(new Promise((done) => (stopped = done)))
  await show('running')
  write('!ls')
  await press('Run')
  const { id } = api.sendChatMessage.mock.lastCall![1]
  await press('Stop')
  const answers = [() => ran({ id, outcome: 'refused', reason: 'shell-cancelled' }), () => stopped({ outcome: 'stopped', returned: [], line: { ...OTHER, id, text: '!ls' } })]
  if (first === 'Stop') answers.reverse()
  for (const answer of answers) await act(async () => answer())
  expect(box()).toHaveValue('!ls')
  await pass(6000)
  expect(box()).toHaveValue('!ls')
  expect(screen.getByRole('button', { name: 'Run' })).toBeEnabled()
})

it('says nothing of a command that another tab of this browser has back in the same box', async () => {
  await showWaiting()
  const { id } = api.sendChatMessage.mock.lastCall![1]
  api.getAgentScreen.mockResolvedValue({ hold: '', text: '', line: { ...OTHER, id } })
  await pass(4000)
  expect(waits()).toHaveTextContent('!ls')
  localStorage.setItem(`sessionbay-chat-draft:x${n}`, JSON.stringify({ text: '!ls', photos: [] }))
  act(() => void window.dispatchEvent(new StorageEvent('storage', { key: `sessionbay-chat-draft:x${n}` })))
  expect(waits()).toBeNull()
  api.getChatMessage.mockResolvedValue({ id, outcome: 'refused', reason: 'shell-cancelled' })
  await otherIsGone()
  expect(box()).toHaveValue('!ls')
  expect(screen.queryByText(/another page/)).toBeNull()
})

// Words that were a message, or that somebody else wrote, get no sign and no Run.
it('makes no command of any other text', async () => {
  const sent = () => api.sendChatMessage.mock.lastCall![1]
  const box = outboxOf('m1')
  await box.sendApart({ text: '!rm x', comment: { words: '!rm x', quote: '' } })
  expect(sent()).not.toHaveProperty('shell')
  await box.run('!rm x')
  expect(sent()).not.toHaveProperty('shell')
  box.startEdit('c~1', { id: '1.0', kind: 'user', text: 'go' })
  box.write('!rm x')
  api.editChatMessage.mockResolvedValue({ id: 'x', outcome: 'refused', reason: 'unfound' })
  await box.send()
  expect(api.editChatMessage.mock.lastCall![1]).not.toHaveProperty('shell')
  box.cancelEdit()
  box.write('')
  // What the agent had queued can be the message of another session.
  api.askChatAgent.mockResolvedValue({ outcome: 'done', returned: [{ text: '!rm x', photos: [] }] })
  await box.ask('back')
  expect(box.get().text).toBe(' !rm x')
  api.sendChatMessage.mockResolvedValue({ id: 'x', outcome: 'refused', reason: 'draft' })
  await box.send()
  expect(sent()).not.toHaveProperty('shell')
  expect(box.get().text).toBe(' !rm x')
})

it('shows a paste as the daemon types it, and leaves the cleaning that counts to the daemon', async () => {
  await show()
  const pasted = '\u001b[32m/exit\u001b[0m'
  write(pasted)
  api.sendChatMessage.mockReturnValueOnce(new Promise(() => {}))
  await press('Send')
  // As it was: the daemon sees that only cleaning made it a command, and runs none.
  expect(api.sendChatMessage).toHaveBeenCalledWith(`x${n}`, { id: expect.any(String), text: pasted, photos: [] })
  expect(outboxOf(`x${n}`).get().outgoing?.text).toBe('/exit')
})
