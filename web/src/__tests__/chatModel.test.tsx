import { act, cleanup, fireEvent, render, screen, within } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { AgentModel, AgentSetup, ChatPage, ChatSetup } from '@/api/types'
import { ChatContext, contextWords } from '@/components/chat/ChatContext'
import { ChatView } from '@/components/chat/ChatView'
import { currentOf } from '@/components/chat/ChatModels'
import { addSetup, contextOf, currentSetup, provenWrong, setupLine, setupParts } from '@/components/chat/chatSetup'

const api = vi.hoisted(() => ({
  getChat: vi.fn(), getChatEntry: vi.fn(), getAgentScreen: vi.fn(), sendChatMessage: vi.fn(), getChatCommands: vi.fn(async () => ({ commands: [] })),
  getChatModels: vi.fn(), getContextLimit: vi.fn(), chooseChatModel: vi.fn(), answerChatModel: vi.fn(),
  getChatModes: vi.fn(), chooseChatMode: vi.fn(),
}))
vi.mock('@/api/client', () => api)
let mockTouch = false
vi.mock('@/lib/useCoarsePointer', () => ({ useCoarsePointer: () => mockTouch }))

const page = (more: Partial<ChatPage>): ChatPage => ({ conversation: 'c~1', entries: [], ...more })
const size = (tokens: number, limit = 0, model = 'Opus 5.6') => ({ tokens, limit, compacts: limit > 0, model })

describe('what a session runs with', () => {
  it('has the model first on a phone, and the agent only while nothing else is known', () => {
    expect(setupParts({ model: 'GPT-6.2 Sol', effort: 'xhigh', mode: 'full access, never asks' }, 'codex')).toEqual(['GPT-6.2 Sol', 'extra high', 'Full access'])
    expect(setupParts({ model: 'Opus 5.6' }, 'claude')).toEqual(['Opus 5.6'])
    expect(setupParts(null, 'claude')).toEqual(['Claude'])
  })

  it('is one short line, without what is not known', () => {
    expect(setupLine({ model: 'Opus 5.6', effort: 'xhigh', mode: 'bypass permissions' }, 'claude')).toBe('Claude · Opus 5.6 · extra high · Bypass permissions')
    expect(setupLine({ model: 'Glm 5.3' }, 'claude')).toBe('Claude · Glm 5.3')
    expect(setupLine(null, 'codex')).toBe('Codex')
  })

  it('follows the conversation', () => {
    const setup: ChatSetup = { model: 'Opus 5.6', model_id: 'claude-opus-5-6', effort: 'high', mode: 'plan mode', context: size(9) }
    const before = { setup, started: 'a' }
    expect(addSetup(before, page({ started: 'a' }))).toBe(setup)
    expect(addSetup(before, page({ started: 'a', setup: { effort: 'low' } }))).toEqual({ ...setup, effort: 'low' })
    // The effort was that of the other model.
    expect(addSetup(before, page({ started: 'a', setup: { model: 'Haiku 5.5' } }))).toEqual({ model: 'Haiku 5.5', mode: 'plan mode', context: size(9) })
    // Started again, it can run with something else.
    expect(addSetup(before, page({ started: 'b' }))).toEqual({ context: size(9) })
    // Codex tells the size without the model, which is the one of the turn before that page.
    const counted = addSetup(before, page({ started: 'a', setup: { context: { tokens: 420_000, limit: 450_000, compacts: true } } }))
    expect(counted?.context?.model).toBe(setup.model)
    expect(contextOf(counted?.context, 'Another model', null)?.limit).toBe(0)
  })

  it('goes by the screen, which is of now', () => {
    const told = { model: 'GPT-6 Sol', model_id: 'gpt-6-sol', effort: 'high', mode: 'full access, never asks' }
    expect(currentSetup(told, { now: { model: 'GPT-6 Astra', effort: 'low' } })).toEqual({ model: 'GPT-6 Astra', model_id: undefined, effort: 'low', mode: 'full access, never asks' })
    expect(currentSetup(told, { now: { model: 'GPT-6 Sol', effort: 'low' } })).toMatchObject({ model_id: 'gpt-6-sol', effort: 'low' })
    expect(currentSetup(told, { now: { mode: 'plan mode' }, began: { model: 'Opus 5' } })).toMatchObject({ model: 'GPT-6 Sol', mode: 'plan mode' })
    expect(currentSetup(undefined, { began: { model: 'Opus 5', effort: 'max' } })).toMatchObject({ model: 'Opus 5', effort: 'max' })
  })

  it('keeps the effort that the agent leaves out, and takes none of another model', () => {
    // Claude's answer to /model names no effort, its title does.
    expect(currentSetup({ model: 'Sonnet 5.6' }, { began: { model: 'Sonnet 5.6', effort: 'low' } }).effort).toBe('low')
    expect(currentSetup({ model: 'Sonnet 5.6' }, { began: { model: 'Opus 5.6', effort: 'low' } }).effort).toBeUndefined()
    // Codex shows none while nobody chose one, but its turn has it.
    expect(currentSetup({ model: 'GPT-6 Sol', effort: 'medium' }, { now: { model: 'GPT-6 Sol' } }).effort).toBe('medium')
    expect(currentSetup({ model: 'GPT-6 Sol', effort: 'medium' }, { now: { model: 'GPT-6 Astra' } }).effort).toBeUndefined()
  })

  it('knows the window of a model only from what says so', () => {
    const answer = { model: 'Sonnet 4.6', model_id: 'claude-sonnet-4-6', effort: 'high' }
    const chosen = { setup: { model: 'Sonnet 4.6', window: 'larger' as const }, started: 'a' }
    expect(addSetup(chosen, page({ started: 'a', setup: answer }))).toMatchObject({ model_id: 'claude-sonnet-4-6', window: 'larger' })
    expect(addSetup(chosen, page({ started: 'a', setup: { model: 'Opus 4.6' } }))?.window).toBeUndefined()
    expect(addSetup(chosen, page({ started: 'b', setup: answer }))?.window).toBeUndefined()
    expect(currentSetup(answer, { began: { model: 'Sonnet 4.6', window: 'larger' } }).window).toBe('larger')
    expect(currentSetup(answer, { began: { model: 'Opus 4.6', window: 'larger' } }).window).toBeUndefined()
    expect(currentSetup({ ...answer, window: 'usual' }, { began: { model: 'Sonnet 4.6', window: 'larger' } }).window).toBe('usual')
  })

  it('has the limit of the model that is there now', () => {
    const asked = { limit: 367_000, compacts: true }
    expect(contextOf(size(84_000), 'Opus 5.6', asked)).toMatchObject({ tokens: 84_000, limit: 367_000 })
    expect(contextOf(size(84_000, 450_000, 'GPT-6 Sol'), 'GPT-6 Sol', null)).toMatchObject({ limit: 450_000 })
    expect(contextOf(size(84_000, 450_000, 'GPT-6 Sol'), 'GPT-6 Astra', null)).toMatchObject({ limit: 0 })
    expect(contextOf(size(400_000), 'Opus 5.6', asked)).toMatchObject({ limit: 0 }) // it is beyond that
    expect(contextOf(size(0), 'Opus 5.6', asked)).toBeNull() // summed up since
    expect(contextOf(undefined, 'Opus 5.6', asked)).toBeNull()
  })

  it('takes a limit that the conversation is well beyond for wrong, not one that it passed a little', () => {
    const asked = { limit: 200_000, compacts: true }
    expect(provenWrong(size(205_000), 'Opus 5.6', asked)).toBe(0)
    expect(provenWrong(size(260_000), 'Opus 5.6', asked)).toBe(200_000)
    expect(provenWrong(size(260_000), 'Opus 5.6', null)).toBe(0)
    expect(contextOf(size(60_000), 'Opus 5.6', asked, [200_000])).toMatchObject({ limit: 0 })
    expect(contextOf(size(60_000), 'Opus 5.6', asked, [367_000])).toMatchObject({ limit: 200_000 })
  })

  it('marks one model of the list', () => {
    const models = [{ id: 'default', name: 'Default', runs: 'Opus 5.6' }, { id: 'opus', name: 'Opus 5.6', runs: 'Opus 5.6' }, { id: 'a', name: 'glm-5.3', runs: 'Glm 5.3' }, { id: 'b', name: 'glm-5.3', runs: 'Glm 5.3' }]
    expect(currentOf(models, 'Opus 5.6')?.id).toBe('opus')
    expect(currentOf(models, 'Glm 5.3')?.id).toBe('a')
    expect(currentOf(models, undefined)).toBeUndefined()
  })

  it('finds the model that a gateway lists by another name, when only one fits', () => {
    const other = { id: 'gpt-6-luna', name: 'GPT 6 Luna', runs: 'GPT-6 Luna', description: 'From gateway' }
    const find = (...models: AgentModel[]) => currentOf([other, ...models], 'Sonnet 5.5', 'claude-sonnet-5-5')?.id
    expect(find({ id: 'team/claude-sonnet-5-5', name: 'Our Sonnet', runs: 'Team/claude Sonnet 5.5' })).toBe('team/claude-sonnet-5-5')
    expect(find({ id: 'x', name: 'claude-sonnet-5-5[1m]', runs: 'X' })).toBe('x')
    expect(find({ id: 'house', name: 'House model', runs: 'House', description: 'From gateway (claude-sonnet-5-5) · Org default' })).toBe('house')
    expect(find({ id: 'a/claude-sonnet-5-5', name: 'A', runs: 'A' }, { id: 'b/claude-sonnet-5-5', name: 'B', runs: 'B' })).toBeUndefined()
    expect(find({ id: 'claude-sonnet-5', name: 'Sonnet 5', runs: 'Sonnet 5' })).toBeUndefined()
    expect(currentOf([other], 'gpt-6-luna')?.id).toBe('gpt-6-luna')
  })
})

describe('the size of the context', () => {
  afterEach(cleanup)

  it('is short, and in words after a tap', () => {
    render(<ChatContext context={size(84_000, 367_000)} />)
    const chip = screen.getByRole('button', { name: /^Context/ })
    expect(chip).toHaveTextContent('84K / 367K')
    expect(chip).toHaveAttribute('data-chat-context', 'calm')
    fireEvent.click(chip)
    expect(screen.getByRole('status')).toHaveTextContent('84,000 of 367,000 tokens. The agent sums up the conversation at about 367,000.')
    fireEvent.keyDown(window, { key: 'Escape' })
    expect(screen.queryByRole('status')).toBeNull()
  })

  it('keeps its numbers for a reader where only the ring has room', () => {
    render(<ChatContext context={size(84_000, 367_000)} room="ring" />)
    expect(screen.getByRole('button')).toHaveTextContent('84K / 367K')
    expect(screen.getByText('84K')).toHaveClass('sr-only')
    cleanup()
    // Without a limit there is no ring.
    render(<ChatContext context={size(84_000)} room="ring" />)
    expect(screen.getByText('84K')).not.toHaveClass('sr-only')
  })

  it('warns near the end, and tells no limit that is not known', () => {
    render(<ChatContext context={size(330_000, 367_000)} />)
    expect(screen.getByRole('button')).toHaveAttribute('data-chat-context', 'near')
    cleanup()
    render(<ChatContext context={size(1_200_000)} />)
    expect(screen.getByRole('button')).toHaveTextContent(/^1.2M$/)
    expect(contextWords({ tokens: 5, limit: 9, compacts: false })).toContain('does not sum up')
  })
})

describe('the model button', () => {
  const MODELS: AgentModel[] = [
    { id: 'opus', name: 'Opus 5.6', description: 'For complex work', runs: 'Opus 5.6', efforts: ['low', 'high', 'xhigh'] },
    { id: 'haiku', name: 'Haiku 5.5', runs: 'Haiku 5.5', efforts: ['low', 'high'] },
  ]
  let n = 0
  const onSetup = vi.fn<(setup: AgentSetup | null) => void>()
  const show = async (turn: ChatPage['turn'] = 'ended', state: 'running' | 'dead' = 'running', runs: ChatSetup = { model: 'Opus 5.6', model_id: 'claude-opus-5-6', effort: 'high' }) => {
    const told = page({ entries: [{ id: '1.0', kind: 'user', at: '2026-01-01T12:00:00Z', text: 'go' }], newer: 'c~1~20', turn, setup: { ...runs, context: size(84_000) } })
    api.getChat.mockResolvedValueOnce(told).mockImplementation(async () => page({ newer: 'c~1~20' }))
    render(<ChatView sessionId={`m${++n}`} state={state} canWrite onTerminal={() => {}} onSetup={onSetup} />)
    await act(() => vi.advanceTimersByTimeAsync(0))
  }
  const click = (el: HTMLElement) => act(async () => void fireEvent.click(el))
  const openList = () => click(screen.getByRole('button', { name: /^Model: / }))

  beforeEach(() => {
    mockTouch = true
    vi.useFakeTimers()
    vi.stubGlobal('ResizeObserver', class { observe() {} unobserve() {} disconnect() {} })
    Object.values(api).forEach((f) => f.mockReset())
    onSetup.mockReset()
    api.getAgentScreen.mockResolvedValue({ hold: '', text: '', now: { mode: 'auto mode' }, began: {} })
    api.getChatModels.mockResolvedValue(MODELS)
    api.getContextLimit.mockResolvedValue({ limit: 367_000, compacts: true })
    api.chooseChatModel.mockResolvedValue({ outcome: 'changed' })
    api.getChatModes.mockResolvedValue({ modes: [], began: 'ask', now: '', harness: 'claude' })
  })
  afterEach(() => {
    cleanup()
    vi.useRealTimers()
    vi.unstubAllGlobals()
  })

  it('shows what runs, and asks for the limit once', async () => {
    await show()
    expect(onSetup).toHaveBeenLastCalledWith(expect.objectContaining({ model: 'Opus 5.6', effort: 'high', mode: 'auto mode' }))
    expect(screen.getByRole('button', { name: /^Context/ })).toHaveTextContent('84K / 367K')
    await act(() => vi.advanceTimersByTimeAsync(5000))
    expect(api.getContextLimit).toHaveBeenCalledExactlyOnceWith(`m${n}`, 'claude-opus-5-6', undefined)
    expect(api.getChatModels).not.toHaveBeenCalled()
    api.getAgentScreen.mockResolvedValue({ hold: '', text: '', now: { mode: 'plan mode' }, began: {} })
    await act(() => vi.advanceTimersByTimeAsync(2100))
    expect(onSetup).toHaveBeenLastCalledWith(expect.objectContaining({ mode: 'plan mode' }))
  })

  it('asks again with the next answer while the limit is not known', async () => {
    api.getContextLimit.mockResolvedValue({ limit: 0, compacts: false })
    await show()
    expect(screen.getByRole('button', { name: /^Context/ })).toHaveTextContent(/^84K$/)
    await act(() => vi.advanceTimersByTimeAsync(5000))
    expect(api.getContextLimit).toHaveBeenCalledOnce()
    api.getContextLimit.mockResolvedValue({ limit: 367_000, compacts: true })
    api.getChat.mockResolvedValue(page({ entries: [], newer: 'c~1~30', setup: { model: 'Opus 5.6', model_id: 'claude-opus-5-6', effort: 'high', context: size(90_000) } }))
    await act(() => vi.advanceTimersByTimeAsync(5000))
    expect(screen.getByRole('button', { name: /^Context/ })).toHaveTextContent('90K / 367K')
    expect(api.getContextLimit).toHaveBeenCalledTimes(2)
  })

  it('tells no limit any more that proved wrong in the session, also when it is loaded again after a summary', async () => {
    const at = (id: string, tokens: number) => page({ entries: [{ id, kind: 'user', at: '2026-01-01T12:00:00Z', text: 'go' }], newer: 'c~1~20', turn: 'ended', setup: { model: 'Opus 5.6', model_id: 'claude-opus-5-6', context: size(tokens) } })
    const load = async (session: string, tokens: number) => {
      cleanup()
      api.getChat.mockReset().mockResolvedValueOnce(at('1.0', tokens)).mockImplementation(async () => page({ newer: 'c~1~20' }))
      render(<ChatView sessionId={session} state="running" canWrite onTerminal={() => {}} />)
      await act(() => vi.advanceTimersByTimeAsync(0))
      return screen.getByRole('button', { name: /^Context/ }).textContent
    }
    expect(await load('wrong', 900_000)).toBe('900K')
    expect(await load('wrong', 60_000)).toBe('60K')
    expect(await load('other', 60_000)).toBe('60K / 367K')
    localStorage.setItem('sessionbay-chat-wrong-limits', '{')
    expect(await load('wrong', 60_000)).toBe('60K / 367K')
    localStorage.removeItem('sessionbay-chat-wrong-limits')
  })

  it('tells no size of a conversation that /clear ended', async () => {
    await show()
    expect(screen.getByRole('button', { name: /^Context/ })).toBeInTheDocument()
    api.getAgentScreen.mockResolvedValue({ hold: '', text: '', now: { mode: 'auto mode' }, began: {}, fresh: true })
    await act(() => vi.advanceTimersByTimeAsync(2100))
    expect(screen.queryByRole('button', { name: /^Context/ })).toBeNull()
  })

  it('lists what the agent offers, and changes it for this session', async () => {
    await show()
    await openList()
    const sheet = screen.getByRole('dialog', { name: 'Model' })
    expect(within(sheet).getByText(/this session only/)).toBeInTheDocument()
    expect(within(sheet).getByRole('radio', { name: /Opus 5.6/ })).toBeChecked()
    expect(within(sheet).getByRole('radio', { name: /Haiku/ })).not.toBeChecked()
    expect(within(sheet).getByRole('radio', { name: 'high' })).toBeChecked()
    await click(within(sheet).getByRole('radio', { name: /Haiku/ }))
    expect(api.chooseChatModel).toHaveBeenCalledExactlyOnceWith(`m${n}`, 'haiku', undefined)
    // It stays open for the next choice, and shows this one before the conversation tells it.
    expect(within(sheet).getByRole('status')).toHaveTextContent('Applied.')
    expect(within(sheet).getByRole('radio', { name: /Haiku/ })).toBeChecked()
    expect(within(sheet).getByRole('group', { name: 'Effort of Haiku 5.5' })).toBeInTheDocument()
    expect(screen.getByText('Haiku 5.5, in this session only.')).toBeInTheDocument()
    await click(within(sheet).getByRole('button', { name: 'Close' }))
    expect(screen.queryByRole('dialog')).toBeNull()

    // What was said of this choice is not there during the next one.
    api.chooseChatModel.mockReturnValue(new Promise(() => {}))
    await openList()
    expect(screen.queryByText('Applied.')).toBeNull()
    await click(screen.getByRole('radio', { name: /Haiku/ }))
    expect(screen.queryByText('Haiku 5.5, in this session only.')).toBeNull()
  })

  describe.each([true, false])('says what is there now (touch: %s)', (touch) => {
    const item = touch ? 'radio' : 'menuitemradio'
    const now = () => document.querySelector('[data-model-now]')
    const open = async () => {
      const button = screen.getByRole('button', { name: /^Model: / })
      await (touch ? click(button) : act(async () => void fireEvent.keyDown(button, { key: 'Enter' })))
    }
    beforeEach(() => void (mockTouch = touch))

    it('in a line, with the effort marked', async () => {
      await show()
      await open()
      expect(now()).toHaveTextContent('Current: Opus 5.6 · high effort')
      expect(screen.getByRole(item, { name: 'high' })).toBeChecked()
      expect(screen.queryByText('default')).toBeNull()
    })

    it('and calls an effort default that nobody told', async () => {
      await show('ended', 'running', { model: 'Opus 5.6' })
      await open()
      expect(now()).toHaveTextContent('Current: Opus 5.6 · default effort')
      expect(within(screen.getByRole('group', { name: 'Effort of Opus 5.6' })).getByText('default')).toBeInTheDocument()
      for (const name of ['low', 'high', 'extra high']) expect(screen.getByRole(item, { name })).not.toBeChecked()
    })

    it('also after a choice that the conversation tells without its effort', async () => {
      api.chooseChatModel.mockResolvedValue({ outcome: 'changed', effort: 'low' })
      await show()
      await open()
      await click(screen.getByRole(item, { name: /Haiku/ }))
      expect(now()).toHaveTextContent('Current: Haiku 5.5 · low effort')
      api.getChat.mockResolvedValue(page({ entries: [], newer: 'c~1~30', setup: { model: 'Haiku 5.5' } }))
      await act(() => vi.advanceTimersByTimeAsync(5000))
      expect(now()).toHaveTextContent('Current: Haiku 5.5 · low effort')
      expect(screen.getByRole(item, { name: 'low' })).toBeChecked()
      api.getChat.mockResolvedValue(page({ entries: [], newer: 'c~1~40', setup: { model: 'Haiku 5.5', effort: 'high' } }))
      await act(() => vi.advanceTimersByTimeAsync(5000))
      expect(now()).toHaveTextContent('Current: Haiku 5.5 · high effort')
    })

    it('without the effort of the model before', async () => {
      await show()
      await open()
      await click(screen.getByRole(item, { name: /Haiku/ }))
      expect(now()).toHaveTextContent('Current: Haiku 5.5 · default effort')
      expect(screen.getByRole(item, { name: 'high' })).not.toBeChecked()
    })

    it('and scrolls the list to the model', async () => {
      const rect = vi.spyOn(HTMLElement.prototype, 'getBoundingClientRect').mockImplementation(function (this: HTMLElement) {
        return (this.matches('[data-models]') ? { top: 0, bottom: 100 } : { top: 400, bottom: 440 }) as DOMRect
      })
      await show()
      await open()
      expect(document.querySelector('[data-models]')!.scrollTop).toBe(370)
      rect.mockRestore()
    })
  })

  describe('when the agent asks before it changes the model', () => {
    const question = { title: 'Switch model?', text: ['Your next response will be slower.', 'The full history gets re-read.'] }
    const ask = async () => {
      api.chooseChatModel.mockResolvedValueOnce({ outcome: 'asks', question })
      await show()
      await openList()
      await click(screen.getByRole('radio', { name: /Haiku/ }))
    }

    it('shows its words, and answers yes on that question', async () => {
      api.answerChatModel.mockResolvedValue({ outcome: 'changed' })
      await ask()
      const alert = screen.getByRole('alert')
      for (const words of [question.title, ...question.text]) expect(alert).toHaveTextContent(words)
      expect(screen.queryByRole('radio', { name: /Opus 5.6/ })).toBeNull()
      expect(screen.queryByText('Haiku 5.5, in this session only.')).toBeNull()
      expect(document.querySelector('[data-model-now]')).toHaveTextContent('Current: Opus 5.6')
      expect(api.answerChatModel).not.toHaveBeenCalled()
      await click(screen.getByRole('radio', { name: 'Yes, switch to Haiku 5.5' }))
      expect(api.answerChatModel).toHaveBeenCalledExactlyOnceWith(`m${n}`, 'haiku', undefined, 'yes')
      expect(api.chooseChatModel).toHaveBeenCalledOnce()
      expect(screen.queryByRole('alert')).toBeNull()
      expect(screen.getByText('Haiku 5.5, in this session only.')).toBeInTheDocument()
    })

    it('answers no only with its button', async () => {
      api.answerChatModel.mockResolvedValue({ outcome: 'kept' })
      await ask()
      await click(screen.getByRole('radio', { name: 'No, go back' }))
      expect(api.answerChatModel).toHaveBeenCalledExactlyOnceWith(`m${n}`, 'haiku', undefined, 'no')
      expect(screen.queryByRole('alert')).toBeNull()
      expect(screen.queryByText(/nothing was/)).toBeNull()
    })

    it('takes no other choice until the no has arrived, though the screen has no question any more', async () => {
      let arrive = (_: { outcome: string }) => {}
      api.answerChatModel.mockReturnValue(new Promise((done) => (arrive = done)))
      await ask()
      await click(screen.getByRole('radio', { name: 'No, go back' }))
      api.getAgentScreen.mockResolvedValue({ hold: '', text: '', now: {}, began: {} })
      await act(() => vi.advanceTimersByTimeAsync(6000))
      expect(screen.queryByRole('alert')).toBeNull()
      expect(screen.getByRole('radio', { name: /Haiku/ })).toBeDisabled()
      await act(async () => arrive({ outcome: 'kept' }))
      expect(screen.getByRole('radio', { name: /Haiku/ })).toBeEnabled()
    })

    it('answers nothing when the list is closed, and shows it again', async () => {
      vi.spyOn(document, 'hasFocus').mockReturnValue(true)
      await ask()
      await click(screen.getByRole('button', { name: 'Close' }))
      expect(screen.queryByRole('dialog')).toBeNull()
      expect(api.answerChatModel).not.toHaveBeenCalled()
      await openList()
      expect(screen.getByRole('alert')).toHaveTextContent(question.title)
    })

    it('stays open on a desktop when the window loses the focus', async () => {
      mockTouch = false
      vi.spyOn(document, 'hasFocus').mockReturnValue(false)
      api.chooseChatModel.mockResolvedValueOnce({ outcome: 'asks', question })
      await show()
      await act(async () => void fireEvent.keyDown(screen.getByRole('button', { name: /^Model: / }), { key: 'Enter' }))
      await click(screen.getByRole('menuitemradio', { name: /Haiku/ }))
      await act(async () => void fireEvent.blur(window))
      expect(screen.getByRole('alert')).toHaveTextContent(question.title)
      expect(api.answerChatModel).not.toHaveBeenCalled()
    })

    it('says so when the question is not there any more', async () => {
      api.answerChatModel.mockResolvedValue({ outcome: 'gone' })
      await ask()
      await click(screen.getByRole('radio', { name: 'Yes, switch to Haiku 5.5' }))
      expect(screen.getByRole('status')).toHaveTextContent('no longer there')
    })

    it('opens the list again when it was closed before the question came', async () => {
      let done: (value: unknown) => void = () => {}
      api.chooseChatModel.mockReturnValue(new Promise((resolve) => (done = resolve)))
      await show()
      await openList()
      await click(screen.getByRole('radio', { name: /Haiku/ }))
      await click(screen.getByRole('button', { name: 'Close' }))
      await act(async () => done({ outcome: 'asks', question }))
      expect(screen.getByRole('dialog', { name: 'Model' })).toBeInTheDocument()
      expect(screen.getByRole('alert')).toHaveTextContent(question.title)
      expect(api.answerChatModel).not.toHaveBeenCalled()
    })

    it('stays in the list while the screen has it, and never as a card of the chat', async () => {
      const onScreen = { hold: '', text: '', now: {}, began: {}, model_question: { model: 'haiku', ...question } }
      await show()
      api.getAgentScreen.mockResolvedValue(onScreen)
      await act(() => vi.advanceTimersByTimeAsync(6000))
      expect(screen.getByRole('button', { name: /^Model: / })).toHaveAttribute('data-asks')
      expect(screen.queryByRole('dialog')).toBeNull()
      await openList()
      expect(screen.getByRole('radio', { name: 'Yes, switch to Haiku 5.5' })).toBeEnabled()
      // Answered in Terminal: it goes with the next look.
      api.getAgentScreen.mockResolvedValue({ hold: '', text: '', now: {}, began: {} })
      await act(() => vi.advanceTimersByTimeAsync(6000))
      expect(screen.queryByRole('alert')).toBeNull()
      expect(api.answerChatModel).not.toHaveBeenCalled()
    })

    it('keeps the question when the answer was not given', async () => {
      api.answerChatModel.mockResolvedValue({ outcome: 'refused', reason: 'busy' })
      await ask()
      await click(screen.getByRole('radio', { name: 'No, go back' }))
      expect(screen.getByRole('alert')).toHaveTextContent(question.title)
    })
  })

  it('goes by the conversation again when it tells something else than the choice', async () => {
    await show()
    await openList()
    await click(screen.getByRole('radio', { name: 'extra high' }))
    expect(screen.getByRole('radio', { name: 'extra high' })).toBeChecked()
    api.getChat.mockResolvedValue(page({ entries: [], newer: 'c~1~30', setup: { model: 'Opus 5.6', model_id: 'claude-opus-5-6', effort: 'low', context: size(90_000) } }))
    await act(() => vi.advanceTimersByTimeAsync(5000))
    expect(screen.getByRole('radio', { name: 'low' })).toBeChecked()
  })

  it.each([['Haiku 5.5', 'haiku'], ['Plan', 'plan']])('takes no other choice while %s applies', async (tapped) => {
    let done: (value: unknown) => void = () => {}
    const waits = new Promise((resolve) => (done = resolve))
    api.chooseChatModel.mockReturnValue(waits)
    api.chooseChatMode.mockReturnValue(waits)
    api.getChatModes.mockResolvedValue({ modes: ['ask', 'plan', 'auto'], began: 'ask', now: 'auto', harness: 'claude' })
    await show()
    await openList()
    await click(screen.getByRole('radio', { name: new RegExp(`^${tapped}`) }))
    for (const name of [/^Opus 5.6/, /^Haiku/, /^extra high|^Changing/, /^Manual/]) {
      for (const item of screen.getAllByRole('radio', { name })) expect(item).toBeDisabled()
    }
    await act(async () => done({ outcome: 'changed', mode: 'plan' }))
    expect(screen.getByRole('dialog', { name: 'Model' })).toBeInTheDocument()
    expect(screen.getByRole('radio', { name: 'Manual' })).toBeEnabled()
    expect(screen.getByRole('radio', { name: /^Opus 5.6/ })).toBeEnabled()
    expect(screen.getByText('Applied.')).toBeInTheDocument()
  })

  it('closes with Escape', async () => {
    await show()
    await openList()
    await click(screen.getByRole('radio', { name: /Haiku/ }))
    await act(async () => void fireEvent.keyDown(screen.getByRole('dialog'), { key: 'Escape' }))
    expect(screen.queryByRole('dialog')).toBeNull()
  })

  it('changes the effort of the model that runs', async () => {
    await show()
    await openList()
    await click(screen.getByRole('radio', { name: 'extra high' }))
    expect(api.chooseChatModel).toHaveBeenCalledExactlyOnceWith(`m${n}`, 'opus', 'xhigh')
  })

  it.each([true, false])('keeps the efforts in sight below the models that scroll (touch: %s)', async (touch) => {
    mockTouch = touch
    api.getChatModels.mockResolvedValue([...MODELS, { id: 'sonnet', name: 'Sonnet 5.5', runs: 'Sonnet 5.5' }])
    await show()
    const button = screen.getByRole('button', { name: 'Model: Opus 5.6' })
    await (touch ? click(button) : act(async () => void fireEvent.keyDown(button, { key: 'Enter' })))
    const models = document.querySelector<HTMLElement>('[data-models]')!
    expect(within(models).getByRole(touch ? 'radio' : 'menuitemradio', { name: 'Sonnet 5.5' })).toBeInTheDocument()
    expect(models).toHaveClass('overflow-y-auto')
    expect(models).not.toContainElement(screen.getByRole('group', { name: 'Effort of Opus 5.6' }))
  })

  it('keeps the confirmed model after the live notice disappears', async () => {
    let confirm!: (result: { outcome: 'changed'; effort: string }) => void
    api.chooseChatModel.mockImplementationOnce(() => new Promise((resolve) => { confirm = resolve }))
    await show('running')
    await openList()
    await click(screen.getByRole('radio', { name: /Haiku/ }))
    api.getAgentScreen.mockResolvedValue({ hold: '', text: '', now: { model: 'Haiku 5.5', effort: 'low' }, began: {} })
    await act(() => vi.advanceTimersByTimeAsync(2100))
    expect(onSetup).toHaveBeenLastCalledWith(expect.objectContaining({ model: 'Haiku 5.5', effort: 'low' }))
    await act(async () => confirm({ outcome: 'changed', effort: 'low' }))
    api.getAgentScreen.mockResolvedValue({ hold: '', text: '', now: { mode: 'auto mode' }, began: {} })
    await act(() => vi.advanceTimersByTimeAsync(2100))
    await click(screen.getByRole('button', { name: 'Close' }))
    expect(screen.getByRole('button', { name: 'Model: Haiku 5.5' })).toBeInTheDocument()
    expect(onSetup).toHaveBeenLastCalledWith(expect.objectContaining({ model: 'Haiku 5.5', effort: 'low' }))
  })

  it('opens with /model while a message is edited, and gives the draft back', async () => {
    await show()
    fireEvent.change(screen.getByRole('textbox', { name: 'Message' }), { target: { value: 'my draft' } })
    await click(screen.getByRole('button', { name: 'Edit your message' }))
    fireEvent.change(screen.getByRole('textbox', { name: 'Message' }), { target: { value: '/model' } })
    await click(screen.getByRole('button', { name: 'Send' }))
    await click(within(screen.getByRole('dialog', { name: 'Model' })).getByRole('button', { name: 'Close' }))
    expect(screen.getByRole('textbox', { name: 'Message' })).toHaveValue('my draft')
    expect(screen.queryByText(/^Editing your message/)).toBeNull()
  })

  describe('a model that the menu of the agent is without', () => {
    const fast: AgentModel = { id: 'team/fast-1', name: 'Fast One', runs: 'Team/fast 1', efforts: ['low', 'high'], restart: true }
    beforeEach(() => api.getChatModels.mockResolvedValue([...MODELS, fast]))

    it('is chosen only after a yes to the restart', async () => {
      await show()
      await openList()
      await click(screen.getByRole('radio', { name: /Fast One.*Restarts the agent/ }))
      expect(screen.getByRole('alert')).toHaveTextContent('Fast One needs a restart of the agent: the conversation goes on, but commands still running end.')
      await click(screen.getByRole('radio', { name: 'Cancel' }))
      expect(screen.queryByRole('alert')).toBeNull()
      expect(api.chooseChatModel).not.toHaveBeenCalled()
      await click(screen.getByRole('radio', { name: /Fast One/ }))
      await click(screen.getByRole('radio', { name: 'Restart with Fast One' }))
      expect(api.chooseChatModel).toHaveBeenCalledExactlyOnceWith(`m${n}`, 'team/fast-1', undefined, true)
      expect(screen.queryByRole('alert')).toBeNull()
      expect(screen.getByRole('radio', { name: /Fast One/ })).toBeChecked()
      expect(screen.getByText('Fast One, in this session only.')).toBeInTheDocument()
    })

    it('keeps the effort that was chosen for it, and says why it was refused', async () => {
      api.chooseChatModel.mockResolvedValue({ outcome: 'refused', reason: 'draft' })
      await show('ended', 'running', { model: 'Team/fast 1', effort: 'low' })
      await openList()
      await click(screen.getByRole('radio', { name: 'high' }))
      expect(screen.getByRole('alert')).toHaveTextContent('Fast One with high effort needs a restart')
      await click(screen.getByRole('radio', { name: 'Restart with Fast One' }))
      expect(api.chooseChatModel).toHaveBeenCalledExactlyOnceWith(`m${n}`, 'team/fast-1', 'high', true)
      expect(within(screen.getByRole('dialog')).getByRole('status')).toHaveTextContent(/holds text that was not sent/)
    })
  })

  it.each([
    ['refused', 'draft', /holds text that was not sent/],
    ['refused', 'subagent', /shows a subagent/],
    ['refused', 'side-pane', /pane beside the conversation/],
    ['kept', undefined, /the choice was not found in it, so nothing was changed/],
    ['unopened', undefined, /did not open, so nothing was changed\. Try again/],
    ['typed', undefined, /may still be in the message box/],
    ['unconfirmed', undefined, /not known whether/],
    ['open', undefined, /may still be open in Terminal/],
  ])('says why nothing came of it: %s %s', async (outcome, reason, says) => {
    api.chooseChatModel.mockResolvedValue({ outcome, reason })
    await show()
    await openList()
    await click(screen.getByRole('radio', { name: /Haiku/ }))
    expect(within(screen.getByRole('dialog')).getByRole('status')).toHaveTextContent(says)
  })

  it('changes model, effort and permissions during a turn and holds restart-only choices', async () => {
    api.getChatModels.mockResolvedValue([...MODELS, { id: 'restart', name: 'Fast One', runs: 'Fast One', restart: true }])
    api.getChatModes.mockResolvedValue({ modes: ['ask', 'auto'], began: 'auto', now: 'auto', harness: 'claude' })
    api.chooseChatMode.mockResolvedValue({ outcome: 'changed', mode: 'ask' })
    await show('running')
    await openList()
    expect(screen.getByRole('radio', { name: /Fast One/ })).toBeDisabled()
    await click(screen.getByRole('radio', { name: /Haiku/ }))
    await click(screen.getByRole('radio', { name: 'low' }))
    await click(screen.getByRole('radio', { name: 'Manual' }))
    expect(api.chooseChatModel.mock.calls).toEqual([[`m${n}`, 'haiku', undefined], [`m${n}`, 'haiku', 'low']])
    expect(api.chooseChatMode).toHaveBeenCalledExactlyOnceWith(`m${n}`, 'ask', false)
    expect(onSetup).toHaveBeenLastCalledWith(expect.objectContaining({ model: 'Haiku 5.5', effort: 'low' }))
  })

  it('opens with /model and /effort too, which are not sent', async () => {
    await show()
    for (const text of ['/model', '/effort', '/Model ']) {
      fireEvent.change(screen.getByRole('textbox', { name: 'Message' }), { target: { value: text } })
      await click(screen.getByRole('button', { name: 'Send' }))
      expect(screen.getByRole('dialog', { name: 'Model' })).toBeInTheDocument()
      await click(screen.getByRole('button', { name: 'Close' }))
    }
    expect(screen.getByRole('textbox', { name: 'Message' })).toHaveValue('')
    expect(api.sendChatMessage).not.toHaveBeenCalled()
  })

  it('keeps a message that begins with /model, and says why it is not sent', async () => {
    await show()
    fireEvent.change(screen.getByRole('textbox', { name: 'Message' }), { target: { value: '/model is broken, please look' } })
    await click(screen.getByRole('button', { name: 'Send' }))
    expect(screen.getByRole('dialog', { name: 'Model' })).toBeInTheDocument()
    await click(screen.getByRole('button', { name: 'Close' }))
    expect(screen.getByRole('textbox', { name: 'Message' })).toHaveValue('/model is broken, please look')
    expect(screen.getByText(/can’t begin with \/model/)).toBeInTheDocument()
    expect(api.sendChatMessage).not.toHaveBeenCalled()
  })

  it('is a menu beside a mouse', async () => {
    mockTouch = false
    await show()
    fireEvent.keyDown(screen.getByRole('button', { name: 'Model: Opus 5.6' }), { key: 'Enter' })
    await act(() => vi.advanceTimersByTimeAsync(0))
    expect(screen.getByRole('menuitemradio', { name: /Opus 5.6/ })).toBeChecked()
    await click(screen.getByRole('menuitemradio', { name: /Haiku/ }))
    expect(api.chooseChatModel).toHaveBeenCalledOnce()
    expect(screen.getByRole('menuitemradio', { name: /Haiku/ })).toBeChecked()
  })
})

describe('the name of an agent', () => {
  it('is its own for one that the user configured, and that of the program for the built-in ones', () => {
    expect(setupLine({ model: 'Opus 5.6' }, 'claude', 'work')).toBe('work · Opus 5.6')
    expect(setupLine(null, 'codex', 'codex')).toBe('Codex')
    // A narrow line keeps its room for the model, and names the agent only while no model is known.
    expect(setupParts({ model: 'Opus 5.6' }, 'claude', 'work')).toEqual(['Opus 5.6'])
    expect(setupParts(null, 'claude', 'work')).toEqual(['work'])
    expect(setupParts(null, 'claude', 'claude')).toEqual(['Claude'])
  })
})
