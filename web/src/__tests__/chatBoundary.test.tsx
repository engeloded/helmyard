import { act, cleanup, fireEvent, render, screen, within } from '@testing-library/react'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import type { ChatEntry } from '@/api/types'
import { ChatBoundary } from '@/components/chat/ChatBoundary'
import { ChatView } from '@/components/chat/ChatView'

const api = vi.hoisted(() => ({ getChat: vi.fn(), getChatEntry: vi.fn(), getChatPhoto: vi.fn(), getTerminalScreen: vi.fn() }))
vi.mock('@/api/client', () => api)

const AT = '2026-01-01T12:00:00Z'
const onTerminal = vi.fn()

const show = async (entries: ChatEntry[]) => {
  api.getChat.mockResolvedValueOnce({ conversation: 'c~1', entries, newer: 'c~1~100', turn: 'done' }).mockImplementation(async () => ({ conversation: 'c~1', entries: [], newer: 'c~1~100' }))
  render(
    <ChatBoundary onTerminal={onTerminal}>
      <ChatView sessionId="s1" state="running" canWrite={false} onTerminal={onTerminal} />
    </ChatBoundary>,
  )
  await act(() => vi.advanceTimersByTimeAsync(0))
}
const log = () => within(screen.getByRole('log'))

beforeEach(() => {
  vi.useFakeTimers()
  vi.stubGlobal('ResizeObserver', class { observe() {} disconnect() {} })
  vi.spyOn(console, 'error').mockImplementation(() => {})
  onTerminal.mockReset()
})
afterEach(() => {
  cleanup()
  vi.useRealTimers()
  vi.unstubAllGlobals()
  vi.restoreAllMocks()
})

it('leads to the terminal from a row that is unknown or too long', async () => {
  await show([{ id: '10.0', kind: 'unknown', at: AT }, { id: '20.0', kind: 'text', at: AT, text: 'fine' }, { id: '30.0', kind: 'skipped', at: AT }])
  const buttons = log().getAllByRole('button', { name: 'Open Terminal' })
  expect(buttons).toHaveLength(2)
  buttons.forEach((button) => fireEvent.click(button))
  expect(onTerminal).toHaveBeenCalledTimes(2)
})

it('replaces only the row that cannot be drawn', async () => {
  // A text that is no text, as a newer server or agent could send.
  await show([{ id: '10.0', kind: 'user', at: AT, text: 'before' }, { id: '20.0', kind: 'text', at: AT, text: { odd: 1 } as unknown as string }, { id: '30.0', kind: 'text', at: AT, text: 'after' }])
  expect(log().getByText('before')).toBeInTheDocument()
  expect(log().getByText('after')).toBeInTheDocument()
  expect(log().getByText(/Something here cannot be shown/)).toBeInTheDocument()
  fireEvent.click(log().getByRole('button', { name: 'Open Terminal' }))
  expect(onTerminal).toHaveBeenCalledOnce()
})

it('says in its place that Chat cannot be drawn, and leads to the terminal', () => {
  const Broken = (): never => {
    throw new Error('words from the conversation')
  }
  render(
    <ChatBoundary onTerminal={onTerminal}>
      <Broken />
    </ChatBoundary>,
  )
  expect(screen.getByRole('alert')).toHaveTextContent('Chat cannot show this conversation')
  expect(screen.getByRole('alert')).not.toHaveTextContent('words from the conversation')
  fireEvent.click(screen.getByRole('button', { name: 'Open Terminal' }))
  expect(onTerminal).toHaveBeenCalledOnce()
})
