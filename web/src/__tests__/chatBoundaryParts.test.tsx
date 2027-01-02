import { act, cleanup, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { ChatBoundary, ChatRowBoundary } from '@/components/chat/ChatBoundary'
import { ChatView } from '@/components/chat/ChatView'

const api = vi.hoisted(() => ({ getChat: vi.fn(), getChatBeside: vi.fn(), getChatSubagents: vi.fn(), getTerminalScreen: vi.fn() }))
vi.mock('@/api/client', () => api)
vi.mock('@/components/chat/ChatBeside', () => ({
  ChatBesidePanel: (): never => {
    throw new Error('the panel is broken')
  },
}))
vi.mock('@/components/chat/ChatSubagents', () => ({
  SubagentList: ({ agents, onPick }: { agents: object[]; onPick: (agent: object) => void }) => <button onClick={() => onPick(agents[0])}>Read along</button>,
  SubagentState: () => null,
  SubagentBar: (): never => {
    throw new Error('the subagent view is broken')
  },
}))

const onTerminal = vi.fn()
const chat = () => screen.getByRole('log', { name: 'Conversation' })
const shown = () => act(() => vi.advanceTimersByTimeAsync(0))

beforeEach(() => {
  vi.useFakeTimers()
  vi.stubGlobal('ResizeObserver', class { observe() {} disconnect() {} })
  vi.spyOn(console, 'error').mockImplementation(() => {})
  api.getChat.mockResolvedValue({ conversation: 'c~1', entries: [{ id: '10.0', kind: 'text', text: 'hello' }], newer: 'c~1~20', turn: 'done' })
  api.getChatBeside.mockResolvedValue({ version: '' })
  api.getChatSubagents.mockResolvedValue([])
  onTerminal.mockReset()
})
afterEach(() => {
  cleanup()
  vi.useRealTimers()
  vi.unstubAllGlobals()
  vi.restoreAllMocks()
})

it('tries a row again when there is new data for it, and only then', () => {
  let broken = true
  const draw = () => {
    if (broken) throw new Error('broken')
    return <p>the row</p>
  }
  const [first, second] = [{}, {}]
  const view = render(<ChatRowBoundary of={first} draw={draw} />)
  broken = false
  view.rerender(<ChatRowBoundary of={first} draw={draw} />)
  expect(screen.queryByText('the row')).toBeNull()
  view.rerender(<ChatRowBoundary of={second} draw={draw} />)
  expect(screen.getByText('the row')).toBeInTheDocument()
})

it('can try all of Chat again', () => {
  let broken = true
  const Part = () => {
    if (broken) throw new Error('broken')
    return <p>the conversation</p>
  }
  render(<ChatBoundary onTerminal={onTerminal}><Part /></ChatBoundary>)
  broken = false
  fireEvent.click(screen.getByRole('button', { name: 'Try again' }))
  expect(screen.getByText('the conversation')).toBeInTheDocument()
})

it('keeps the conversation when the panel beside it cannot be drawn, and lets it be closed', async () => {
  api.getChatBeside.mockResolvedValue({ version: 'v1', name: 'notes.md', title: 'Notes', text: 'x' })
  const onBeside = vi.fn()
  render(
    <ChatBoundary onTerminal={onTerminal}>
      <ChatView sessionId="s1" state="running" canWrite={false} onTerminal={onTerminal} besideOpen onBeside={onBeside} />
    </ChatBoundary>,
  )
  await shown()
  expect(chat()).toHaveTextContent('hello')
  expect(screen.getByRole('alert')).toHaveTextContent('This file cannot be shown')
  fireEvent.click(screen.getByRole('button', { name: 'Close' }))
  expect(onBeside).toHaveBeenCalledWith(false)
  fireEvent.click(screen.getByRole('button', { name: 'Open Terminal' }))
  expect(onTerminal).toHaveBeenCalledOnce()
})

it('keeps the conversation when the view of a subagent cannot be drawn, and leads back', async () => {
  api.getChatSubagents.mockResolvedValue([{ id: 'a1', call: 'k1', title: 'Looker', state: 'running' }])
  render(
    <ChatBoundary onTerminal={onTerminal}>
      <ChatView sessionId="s2" state="running" canWrite={false} onTerminal={onTerminal} />
    </ChatBoundary>,
  )
  await shown()
  fireEvent.click(screen.getByRole('button', { name: /1 agent/ }))
  fireEvent.click(screen.getByRole('button', { name: 'Read along' }))
  await shown()
  expect(screen.getByRole('alert')).toHaveTextContent('This subagent cannot be shown')
  fireEvent.click(screen.getByRole('button', { name: 'Back to the main agent' }))
  expect(screen.queryByRole('alert')).toBeNull()
  expect(chat()).toHaveTextContent('hello')
})
