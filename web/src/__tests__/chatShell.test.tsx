import { act, cleanup, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import type { ChatEntry, ChatPage } from '@/api/types'
import { ChatView } from '@/components/chat/ChatView'
import { Outbox, outboxOf } from '@/components/chat/chatOutbox'

const api = vi.hoisted(() => ({
  getChat: vi.fn(), getChatEntry: vi.fn(), getChatPhoto: vi.fn(), getAgentScreen: vi.fn(), pressChatKey: vi.fn(), chooseChatLine: vi.fn(), askChatAgent: vi.fn(), getChatResult: vi.fn(), forgetChatResult: vi.fn(async () => {}),
  sendChatMessage: vi.fn(), editChatMessage: vi.fn(), getChatMessage: vi.fn(), uploadChatPhoto: vi.fn(), getChatCommands: vi.fn(), getUploadedChatPhoto: vi.fn(),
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

it('goes on showing one that hangs, holds back the next one, and stops it', async () => {
  await show()
  api.getAgentScreen.mockResolvedValue({ hold: '', text: '', works: true })
  write('!sleep 600')
  await press('Run')
  for (let i = 0; i < 20; i++) await pass(3000)
  expect(running()).toBeInTheDocument()
  write('!ls')
  expect(screen.getByRole('button', { name: 'Run' })).toBeDisabled()
  expect(screen.getByText(/You can run this when that is done/)).toBeInTheDocument()
  api.askChatAgent.mockResolvedValue({ outcome: 'stopped', returned: [] })
  api.getAgentScreen.mockResolvedValue({ hold: '', text: '' })
  await press('Stop')
  expect(running()).toBeNull()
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
  expect(card).toHaveTextContent('Helmyard does not run it again')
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
