import { act, cleanup, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { AgentSetup, ChatPage } from '@/api/types'
import { ChatView } from '@/components/chat/ChatView'
import { withReported } from '@/components/chat/chatSetup'

const api = vi.hoisted(() => ({
  getChat: vi.fn(), getChatEntry: vi.fn(), getAgentScreen: vi.fn(), sendChatMessage: vi.fn(), getChatCommands: vi.fn(async () => ({ commands: [] })),
  getChatModels: vi.fn(), getContextLimit: vi.fn(), chooseChatModel: vi.fn(), getChatModes: vi.fn(), chooseChatMode: vi.fn(),
}))
vi.mock('@/api/client', () => api)
vi.mock('@/lib/useCoarsePointer', () => ({ useCoarsePointer: () => true }))

const OPUS: AgentSetup = { model: 'Opus 5.6', model_id: 'claude-opus-5-6', effort: 'high', mode: 'manual mode' }
const HAIKU: AgentSetup = { model: 'Haiku 5.5', model_id: 'claude-haiku-5-5', mode: 'manual mode' }

describe('withReported', () => {
  const context = { tokens: 9, limit: 0, compacts: false, model: 'Opus 5.6' }

  it('leaves the conversation alone when the agent says nothing', () => {
    expect(withReported({ ...OPUS, context }, undefined)).toEqual({ ...OPUS, context })
    expect(withReported(undefined, undefined)).toBeUndefined()
  })

  it('takes only from the conversation what is of the same model', () => {
    const told = { ...OPUS, window: 'larger' as const, context }
    expect(withReported(told, HAIKU)).toEqual({ ...HAIKU, window: undefined, effort: undefined, context })
    expect(withReported(told, { ...OPUS, effort: 'low', mode: 'plan mode' })).toEqual({ ...told, mode: 'plan mode' })
    expect(withReported(undefined, HAIKU)).toMatchObject(HAIKU)
  })
})

describe('what the agent reports', () => {
  let n = 0
  let cursor = 20
  const onSetup = vi.fn<(setup: AgentSetup | null) => void>()
  const page = (more: Partial<ChatPage>): ChatPage => ({ conversation: 'c~1', entries: [], newer: `c~1~${cursor}`, ...more })
  const then = async (more: Partial<ChatPage>) => {
    api.getChat.mockImplementation(async () => page(more))
    await act(() => vi.advanceTimersByTimeAsync(1100))
  }
  const last = () => onSetup.mock.lastCall?.[0]

  beforeEach(async () => {
    vi.useFakeTimers()
    vi.stubGlobal('ResizeObserver', class { observe() {} unobserve() {} disconnect() {} })
    Object.values(api).forEach((f) => f.mockReset())
    onSetup.mockReset()
    api.getChatCommands.mockResolvedValue({ commands: [] })
    api.getAgentScreen.mockResolvedValue({ hold: '', text: '', now: { model: 'Opus 5.6', mode: 'manual mode' }, began: {} })
    api.getChatModels.mockResolvedValue([{ id: 'opus', name: 'Opus 5.6', runs: 'Opus 5.6', efforts: ['low', 'high'] }, { id: 'haiku', name: 'Haiku 5.5', runs: 'Haiku 5.5', efforts: ['low'] }])
    api.getChatModes.mockResolvedValue({ modes: [], began: 'ask', now: '', harness: 'claude' })
    const user = { id: '1.0', kind: 'user' as const, at: '2026-01-01T12:00:00Z', text: 'go' }
    api.getChat.mockResolvedValueOnce(page({ entries: [user], turn: 'running', setup: OPUS, reported: OPUS })).mockImplementation(async () => page({ reported: OPUS }))
    render(<ChatView sessionId={`r${++n}`} state="running" canWrite onTerminal={() => {}} onSetup={onSetup} />)
    await act(() => vi.advanceTimersByTimeAsync(0))
  })
  afterEach(() => {
    cleanup()
    vi.useRealTimers()
    vi.unstubAllGlobals()
  })

  it('shows a model picked in the terminal during a turn, and does not fall back to the old one', async () => {
    expect(last()).toMatchObject({ model: 'Opus 5.6', effort: 'high' })
    await then({ reported: HAIKU })
    expect(last()).toMatchObject({ model: 'Haiku 5.5', model_id: 'claude-haiku-5-5', effort: undefined })
    // The answer that was on its way is still of the model before.
    cursor++
    await then({ reported: HAIKU, setup: { ...OPUS, mode: undefined } })
    expect(last()).toMatchObject({ model: 'Haiku 5.5' })
  })

  it('shows a mode at once, also where the screen was looked at before', async () => {
    await then({ reported: { ...OPUS, mode: 'plan mode' } })
    expect(last()).toMatchObject({ model: 'Opus 5.6', mode: 'plan mode' })
  })

  it('goes by the screen again when the agent says nothing any more', async () => {
    api.getAgentScreen.mockResolvedValue({ hold: '', text: '', now: { model: 'Haiku 5.5', mode: 'plan mode' }, began: {} })
    await act(() => vi.advanceTimersByTimeAsync(30_000))
    expect(last()).toMatchObject({ model: 'Opus 5.6', mode: 'manual mode' })
    await then({ reported: undefined })
    expect(last()).toMatchObject({ model: 'Haiku 5.5', mode: 'plan mode' })
  })

  it('keeps a mode chosen in Chat only until the agent says another one', async () => {
    api.getChatModes.mockResolvedValue({ modes: ['ask', 'plan'], began: 'ask', now: 'ask', harness: 'claude' })
    api.chooseChatMode.mockResolvedValue({ outcome: 'changed', mode: 'plan' })
    const click = (el: HTMLElement) => act(async () => void fireEvent.click(el))
    await click(screen.getByRole('button', { name: /^Model: / }))
    await click(await vi.waitFor(() => screen.getByRole('radio', { name: /^Plan/ })))
    expect(last()).toMatchObject({ mode: 'plan mode' })
    await then({ reported: { ...OPUS, mode: 'plan mode' } })
    expect(last()).toMatchObject({ mode: 'plan mode' })
    await then({ reported: OPUS })
    expect(last()).toMatchObject({ mode: 'manual mode' })
  })

  it('keeps a choice made in Chat until the agent says another one', async () => {
    api.chooseChatModel.mockResolvedValue({ outcome: 'changed', effort: 'low' })
    const click = (el: HTMLElement) => act(async () => void fireEvent.click(el))
    await click(screen.getByRole('button', { name: /^Model: / }))
    await click(screen.getByRole('radio', { name: /Haiku/ }))
    expect(last()).toMatchObject({ model: 'Haiku 5.5', effort: 'low' })
    await then({ reported: HAIKU })
    expect(last()).toMatchObject({ model: 'Haiku 5.5', effort: 'low' })
    // Back in the terminal, in the same turn.
    await then({ reported: { ...OPUS, effort: undefined } })
    expect(last()).toMatchObject({ model: 'Opus 5.6', effort: 'high' })
  })
})
