import { act, cleanup, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { ChatEntry, ChatPage } from '@/api/types'
import { ChatView } from '@/components/chat/ChatView'

const api = vi.hoisted(() => ({ getChat: vi.fn(), getChatEntry: vi.fn(), getChatPhoto: vi.fn(), getTerminalScreen: vi.fn(), getAgentScreen: vi.fn(), getChatSubagents: vi.fn(), getChatCommands: vi.fn(), editChatMessage: vi.fn(), sendChatMessage: vi.fn(), forgetChatResult: vi.fn() }))
vi.mock('@/api/client', () => api)

let sessions = 0
const user = (n: number, more: Partial<ChatEntry> = {}): ChatEntry => ({ id: `${n}.0`, kind: 'user', at: '2026-01-01T12:00:00Z', text: `message ${n}`, ...more })
const said = (n: number): ChatEntry => ({ id: `${n}.0`, kind: 'text', at: '2026-01-01T12:00:00Z', text: 'ok' })
const pass = (ms: number) => act(() => vi.advanceTimersByTimeAsync(ms))
const show = async (entries: ChatEntry[], more: Partial<ChatPage> = {}, canWrite = true) => {
  const page = { conversation: 'c~1', newer: 'c~1~9', turn: 'ended', ...more }
  api.getChat.mockResolvedValueOnce({ ...page, entries }).mockResolvedValue({ ...page, entries: [] })
  render(<ChatView sessionId={`s${++sessions}`} state="running" canWrite={canWrite} onTerminal={() => {}} />)
  await pass(0)
}
const press = async (button: HTMLElement) => {
  fireEvent.click(button)
  await pass(0)
}
const edits = () => screen.queryAllByRole('button', { name: 'Edit your message' })
const button = (name: string) => screen.getByRole('button', { name })
const box = () => screen.getByRole('textbox', { name: 'Message' })

beforeEach(() => {
  vi.useFakeTimers()
  vi.stubGlobal('ResizeObserver', class { observe() {} disconnect() {} })
  Object.values(api).forEach((f) => f.mockReset())
  api.getChatCommands.mockResolvedValue([])
  api.getChatSubagents.mockResolvedValue([])
  api.getChatPhoto.mockReturnValue(new Promise(() => {}))
  api.getAgentScreen.mockResolvedValue({ hold: '', answered: true })
  api.forgetChatResult.mockResolvedValue(undefined)
})
afterEach(() => {
  cleanup()
  vi.useRealTimers()
  vi.unstubAllGlobals()
})

describe('editing an earlier message', () => {
  it('is offered for what the user wrote, and only where Chat can send', async () => {
    const entries = [user(1), said(2), user(3, { photos: 1 }), user(4, { text: '/compact' }), user(5, { text: '! ls' }), user(6, { beside: true })]
    await show(entries)
    expect(edits()).toHaveLength(1)
    cleanup()
    await show(entries, {}, false)
    expect(edits()).toHaveLength(0)
  })

  it('does nothing until Send, which asks once and says what is lost', async () => {
    api.editChatMessage.mockResolvedValue({ id: 'x', outcome: 'delivered', went_back: true })
    await show([user(1), said(2), user(3), said(4), user(5)])
    fireEvent.change(box(), { target: { value: 'a draft' } })
    await press(edits()[0])
    expect(box()).toHaveValue('message 1')
    expect(box()).toHaveFocus()
    expect(screen.getByText(/^Editing your message from/)).toBeInTheDocument()
    fireEvent.change(box(), { target: { value: 'better' } })
    await press(button('Send'))
    expect(screen.getByRole('dialog')).toHaveTextContent(/forgets your earlier message and all that came after it, also your 2 later messages.*background can stop.*Then it answers.*Files stay/)
    expect(api.editChatMessage).not.toHaveBeenCalled()
    await press(button('Cancel'))
    expect(box()).toHaveValue('better')
    await press(button('Send'))
    await press(button('Go back and send'))
    expect(api.editChatMessage).toHaveBeenCalledExactlyOnceWith(`s${sessions}`, expect.objectContaining({ text: 'better', conversation: 'c~1', entry: '1.0' }))
    expect(screen.queryByRole('dialog')).toBeNull()
    expect(box()).toHaveValue('a draft')
  })

  it.each([
    [['running', 'done'], /Its running subagent and other work in the background can stop\./],
    [['running', 'running'], /Its 2 running subagents and other work in the background can stop\./],
  ])('says that subagents can stop: %j', async (states, text) => {
    api.getChatSubagents.mockResolvedValue(states.map((state, n) => ({ id: `a${n}`, call: `c${n}`, title: 'Look', state })))
    await show([user(1), said(2)])
    await press(edits()[0])
    await press(button('Send'))
    expect(screen.getByRole('dialog')).toHaveTextContent(text)
  })

  it('gives the draft back after Cancel', async () => {
    await show([user(1)])
    fireEvent.change(box(), { target: { value: 'a draft' } })
    await press(edits()[0])
    await press(button('Cancel'))
    expect(box()).toHaveValue('a draft')
    expect(screen.queryByText(/^Editing your message/)).toBeNull()
  })

  it('ends with Escape in the box, which first closes the list of commands', async () => {
    api.getChatCommands.mockResolvedValue({ commands: [{ name: '/compact', description: 'Sum up' }], loading: false })
    await show([user(1)])
    fireEvent.change(box(), { target: { value: 'a draft' } })
    await press(edits()[0])
    fireEvent.change(box(), { target: { value: '/com' } })
    await pass(0)
    expect(screen.getByRole('listbox')).toBeInTheDocument()
    fireEvent.keyDown(box(), { key: 'Escape' })
    expect(screen.queryByRole('listbox')).toBeNull()
    expect(screen.getByText(/^Editing your message/)).toBeInTheDocument()
    fireEvent.keyDown(box(), { key: 'Escape' })
    expect(screen.queryByText(/^Editing your message/)).toBeNull()
    expect(box()).toHaveValue('a draft')
    fireEvent.keyDown(box(), { key: 'Escape' })
    expect(box()).toHaveValue('a draft')
  })

  it('is confirmed with Enter, but not with the one that asked', async () => {
    await show([user(1)])
    await press(edits()[0])
    fireEvent.keyDown(box(), { key: 'Enter' })
    await pass(0)
    const go = button('Go back and send')
    expect(go).toHaveFocus()
    // A browser clicks the button for each Enter whose default is not prevented.
    expect(fireEvent.keyDown(go, { key: 'Enter', repeat: true })).toBe(false)
    expect(fireEvent.keyDown(go, { key: 'Enter' })).toBe(true)
    fireEvent.keyDown(go, { key: 'Escape' })
    await pass(0)
    expect(screen.queryByRole('dialog')).toBeNull()
    expect(screen.getByText(/^Editing your message/)).toBeInTheDocument()
    expect(api.editChatMessage).not.toHaveBeenCalled()
  })

  it('waits until the agent has finished', async () => {
    await show([user(1)], { turn: 'running' })
    await press(edits()[0])
    expect(button('Send')).toBeDisabled()
    expect(screen.getByText('You can send this when the agent has finished.')).toBeInTheDocument()
  })

  it('goes when the last turn was stopped before its first word', async () => {
    api.getAgentScreen.mockResolvedValue({ hold: '', text: '', idle: true })
    await show([user(1), said(2), user(3)], { turn: 'running' })
    await press(edits()[0])
    expect(button('Send')).toBeEnabled()
    expect(screen.queryByRole('button', { name: 'Stop' })).toBeNull()
  })

  it('takes the whole of a long message, or none of it', async () => {
    await show([user(1, { cut: true })])
    api.getChatEntry.mockResolvedValueOnce(user(1, { text: 'all of it' }))
    await press(edits()[0])
    expect(box()).toHaveValue('all of it')
    await press(button('Cancel'))
    api.getChatEntry.mockResolvedValueOnce(user(1, { cut: true }))
    await press(edits()[0])
    expect(box()).toHaveValue('')
    expect(screen.getByText('This message is too long to edit here.')).toBeInTheDocument()
  })
})
