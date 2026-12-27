import { act, cleanup, fireEvent, render, screen, within } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { APIError, type Wait } from '@/api/types'
import { ChatView } from '@/components/chat/ChatView'

const api = vi.hoisted(() => ({ getChat: vi.fn(), getChatEntry: vi.fn(), getChatPhoto: vi.fn(), getTerminalScreen: vi.fn(), getAgentScreen: vi.fn(), getAgentReady: vi.fn(), pressChatKey: vi.fn(), chooseChatLine: vi.fn(),
  getChatCommands: vi.fn(async () => []), askChatAgent: vi.fn(), getChatResult: vi.fn(), forgetChatResult: vi.fn(async () => {}), sendChatMessage: vi.fn(), getChatMessage: vi.fn(), uploadChatPhoto: vi.fn(), getUploadedChatPhoto: vi.fn() }))
vi.mock('@/api/client', () => api)

const AT = '2026-01-01T12:00:00Z'
const onTerminal = vi.fn()
let session = 0
const wait = (more: Partial<Wait> = {}): Wait => ({ key: 'k', name: 's', session_id: 'c', cwd: '/work/new', outside: false, asks: 'dialog', prompt: 'trust this folder?', message: '', since: AT, ...more })
const pass = (ms: number) => act(() => vi.advanceTimersByTimeAsync(ms))
const show = async (props: Partial<Parameters<typeof ChatView>[0]> = {}) => {
  const base = { sessionId: `start${++session}`, state: 'running' as const, canWrite: true, cwd: '/work/new', onTerminal }
  const view = render(<ChatView {...base} {...props} />)
  await pass(0)
  return { ...view, update: async (more: Partial<Parameters<typeof ChatView>[0]>) => {
    view.rerender(<ChatView {...base} {...props} {...more} />)
    await pass(0)
  } }
}
const box = () => screen.getByRole('textbox', { name: 'Message' })
const send = () => screen.getByRole('button', { name: 'Send' })
const TRUST = '────────────────────────────────────────\n Trust this folder?\n\n /work/new\n\n ❯ No, exit\n   Yes, I trust this folder\n\n enter to confirm · esc to cancel'
const CODEX = ' Folder access\n /work/new\n\n Trust this folder? Codex can read, edit, and run files here.\n\n › 1. Trust and continue\n   2. Back\n\n enter continue · esc back'

beforeEach(() => {
  vi.useFakeTimers()
  vi.stubGlobal('ResizeObserver', class { observe() {} disconnect() {} })
  Object.values(api).forEach((f) => f.mockReset())
  api.getChatCommands.mockResolvedValue([])
  api.getChat.mockRejectedValue(new APIError('The conversation has not started yet. It is here after the first message.', 409, { reason: 'no_conversation' }))
  api.getAgentScreen.mockResolvedValue({ hold: '', text: '' })
  api.getAgentReady.mockResolvedValue({ ready: false })
  api.pressChatKey.mockResolvedValue({ pressed: true })
  api.chooseChatLine.mockResolvedValue({ pressed: true })
  onTerminal.mockReset()
  localStorage.clear()
})
afterEach(() => {
  cleanup()
  vi.useRealTimers()
  vi.unstubAllGlobals()
})

describe('Chat while the agent starts', () => {
  it('says so, keeps what is written, and sends once the agent is ready', async () => {
    await show()
    expect(screen.getByText('Starting the agent…')).toBeInTheDocument()
    fireEvent.change(box(), { target: { value: 'hello' } })
    expect(send()).toBeDisabled()
    expect(screen.getByText('You can send this when the agent is ready.')).toBeInTheDocument()
    fireEvent.keyDown(box(), { key: 'Enter' })
    expect(api.sendChatMessage).not.toHaveBeenCalled()
    api.getAgentReady.mockResolvedValue({ ready: true })
    await pass(1100)
    expect(screen.queryByText('Starting the agent…')).toBeNull()
    expect(box()).toHaveValue('hello')
    expect(send()).toBeEnabled()
    // Nobody asks again.
    const asked = api.getAgentReady.mock.calls.length
    await pass(5000)
    expect(api.getAgentReady.mock.calls.length).toBe(asked)
  })

  it('says that the agent ended at its start, and takes no message for it', async () => {
    api.getChat.mockRejectedValue(new APIError('The conversation of this session is not on this computer.', 409, { reason: 'no_conversation' }))
    await show({ ended: 'The agent ended with status 1', wait: wait() })
    await pass(1100)
    expect(screen.getByText(/^The agent ended with status 1\. /)).toBeInTheDocument()
    expect(screen.queryByText(/not on this computer/)).toBeNull()
    expect(screen.getAllByText(/^The agent ended/)).toHaveLength(1)
    expect(screen.queryByRole('textbox', { name: 'Message' })).toBeNull()
    fireEvent.click(screen.getByRole('button', { name: 'Open Terminal' }))
    expect(onTerminal).toHaveBeenCalled()
  })

  it('keeps in sight what was written when the agent ended', async () => {
    const view = await show()
    fireEvent.change(box(), { target: { value: 'hello' } })
    await view.update({ ended: 'The agent has ended' })
    expect(screen.queryByRole('textbox', { name: 'Message' })).toBeNull()
    expect(screen.getByText('hello')).toBeInTheDocument()
  })

  it('has its box while the session is still being launched', async () => {
    await show({ state: 'pending' })
    fireEvent.change(box(), { target: { value: 'hello' } })
    expect(send()).toBeDisabled()
  })

  it('does not hold a message when nobody can tell whether the agent is ready', async () => {
    api.getAgentReady.mockRejectedValue(new Error('no'))
    await show()
    fireEvent.change(box(), { target: { value: 'hello' } })
    expect(send()).toBeEnabled()
  })

  it.each([['Claude', TRUST], ['Codex', CODEX]])('shows %s’s question about the folder and answers only what was tapped', async (agent, text) => {
    api.getAgentScreen.mockResolvedValue({ hold: 'unknown', text, reading: 'r.1', answered: false, start: true })
    await show({ wait: wait() })
    await pass(1100)
    const card = within(screen.getByRole('region', { name: 'Permission request' }))
    expect(card.getByText('Folder: /work/new')).toBeInTheDocument()
    expect(screen.queryByText('Starting the agent…')).toBeNull()
    expect(api.pressChatKey).not.toHaveBeenCalled()
    expect(api.chooseChatLine).not.toHaveBeenCalled()
    fireEvent.click(card.getByRole('button', { name: agent === 'Claude' ? 'Yes, I trust this folder' : /Trust and continue/ }))
    await pass(500)
    if (agent === 'Claude') expect(api.chooseChatLine).toHaveBeenCalledWith(expect.any(String), 'Yes, I trust this folder', expect.objectContaining({ reading: 'r.1' }))
    else expect(api.pressChatKey).toHaveBeenCalledWith(expect.any(String), '1', expect.objectContaining({ reading: 'r.1' }))
  })

  it('offers no answer to a question that lost its beginning', async () => {
    api.getAgentScreen.mockResolvedValue({ hold: 'unknown', text: CODEX, reading: 'r.1', cut: true })
    await show({ wait: wait() })
    await pass(1100)
    expect(screen.getByRole('button', { name: 'Answer in Terminal' })).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: /Trust and continue/ })).toBeNull()
  })

  it('leaves a login to Terminal, with a button that goes there', async () => {
    api.getTerminalScreen.mockResolvedValue({ text: 'Select login method:\n ❯ 1. Claude account' })
    await show({ wait: wait({ prompt: 'log in to the agent, in its terminal', in_terminal: true }) })
    await pass(1100)
    expect(screen.getByText('log in to the agent, in its terminal')).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Answer in Terminal' }))
    expect(onTerminal).toHaveBeenCalled()
    expect(api.pressChatKey).not.toHaveBeenCalled()
  })
})
