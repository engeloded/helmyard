import { act, cleanup, fireEvent, render, screen, within } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { APIError } from '@/api/types'
import type { ChatPage, Wait } from '@/api/types'
import { ChatView } from '@/components/chat/ChatView'

const api = vi.hoisted(() => ({
  getChat: vi.fn(), getChatEntry: vi.fn(), getChatPhoto: vi.fn(), getAgentScreen: vi.fn(), pressChatKey: vi.fn(), chooseChatLine: vi.fn(), askChatAgent: vi.fn(), getChatResult: vi.fn(), forgetChatResult: vi.fn(async () => {}),
  sendChatMessage: vi.fn(), getChatMessage: vi.fn(), uploadChatPhoto: vi.fn(), getChatCommands: vi.fn(), getUploadedChatPhoto: vi.fn(),
}))
vi.mock('@/api/client', () => api)
let mockTouch = false
vi.mock('@/lib/useCoarsePointer', () => ({ useCoarsePointer: () => mockTouch }))

const AT = '2026-01-01T12:00:00Z'
const onTerminal = vi.fn()
// Each test has its own session, since a draft outlives the view.
let n = 0
const base = () => ({ sessionId: `w${n}`, state: 'running' as const, canWrite: true, onTerminal })
const waitFor = (asks: Wait['asks']): Wait => ({ key: 'k', name: 's', session_id: 'c', cwd: '/w', outside: false, asks, prompt: '', message: '', since: AT })
const show = async (turn: ChatPage['turn'], props: Partial<Parameters<typeof ChatView>[0]> = {}, more: Partial<ChatPage> = {}) => {
  api.getChat
    .mockResolvedValueOnce({ conversation: 'c~1', entries: [{ id: '1.0', kind: 'user', at: AT, text: 'go' }], newer: 'c~1~20', turn, ...more })
    .mockImplementation(async () => ({ conversation: 'c~1', entries: [], newer: 'c~1~20', idle_since: more.idle_since }))
  const view = render(<ChatView {...base()} {...props} />)
  await act(() => vi.advanceTimersByTimeAsync(0))
  return view
}
const input = () => screen.getByRole('textbox', { name: 'Message' })
const write = (value: string) => fireEvent.change(input(), { target: { value } })
const press = async (name: string) => {
  await act(async () => void fireEvent.click(screen.getByRole('button', { name })))
}
const key = async (init: object) => {
  let passed = true
  await act(async () => void (passed = fireEvent.keyDown(input(), { key: 'Enter', ...init })))
  return passed
}

beforeEach(() => {
  n++
  mockTouch = false
  vi.useFakeTimers()
  vi.stubGlobal('ResizeObserver', class { observe() {} disconnect() {} })
  vi.stubGlobal('URL', Object.assign(URL, { createObjectURL: () => 'blob:x', revokeObjectURL: () => {} }))
  Object.values(api).forEach((f) => f.mockReset())
  onTerminal.mockReset()
  api.getAgentScreen.mockResolvedValue({ hold: '', text: '' })
  api.sendChatMessage.mockResolvedValue({ id: 'x', outcome: 'delivered' })
  api.getUploadedChatPhoto.mockResolvedValue(new Blob())
  api.getChatCommands.mockResolvedValue({ commands: [] })
})
afterEach(() => {
  cleanup()
  vi.useRealTimers()
  vi.unstubAllGlobals()
})

describe('keys', () => {
  it('sends with Enter, and breaks the line with Shift+Enter', async () => {
    await show('ended')
    write('hi')
    expect(await key({ shiftKey: true })).toBe(true)
    expect(await key({ isComposing: true })).toBe(true)
    expect(api.sendChatMessage).not.toHaveBeenCalled()
    expect(await key({})).toBe(false)
    expect(api.sendChatMessage).toHaveBeenCalledWith(`w${n}`, expect.objectContaining({ text: 'hi' }))
    expect(input()).toHaveValue('')
  })

  it('breaks the line with Enter on a touch screen, where Send sends', async () => {
    mockTouch = true
    await show('ended')
    write('hi')
    expect(await key({})).toBe(true)
    expect(api.sendChatMessage).not.toHaveBeenCalled()
    // WebKit gives no click for a tap whose pointerdown was cancelled.
    expect(fireEvent.pointerDown(screen.getByRole('button', { name: 'Send' }))).toBe(true)
    await press('Send')
    expect(api.sendChatMessage).toHaveBeenCalledOnce()
  })
})

describe('waiting to send', () => {
  describe('while the agent works', () => {
    const queue = () => screen.queryByRole('region', { name: 'Queued messages' })
    const page = (more: Partial<ChatPage>) => api.getChat.mockResolvedValue({ conversation: 'c~1', entries: [], newer: 'c~1~20', ...more })
    const second = () => act(() => vi.advanceTimersByTimeAsync(1000))

    it('is queued, shown at once, and moves into the conversation', async () => {
      api.sendChatMessage.mockResolvedValue({ id: 'x', outcome: 'delivered', queued: true })
      await show('running')
      write('next')
      await key({})
      expect(queue()).toHaveTextContent('nextQueued')
      expect(input()).toHaveValue('')
      page({ queued: [{ text: 'next' }] })
      await second()
      expect(queue()).toHaveTextContent('nextQueued')
      expect(screen.getAllByText('next')).toHaveLength(1)
      expect(api.getChat).toHaveBeenLastCalledWith(`w${n}`, { after: 'c~1~20' }, true, '')
      // The agent read it while the page was made, so it is in both.
      api.getChat.mockResolvedValueOnce({ conversation: 'c~1', entries: [{ id: '20.0', kind: 'user', at: AT, text: 'next' }], newer: 'c~1~40', turn: 'running', queued: [{ text: 'next' }] })
      page({ newer: 'c~1~40', queued: [] })
      await second()
      expect(queue()).toBeNull()
      expect(screen.getAllByText('next', { selector: '[data-user-text] *, [data-user-text]' }).length).toBeGreaterThan(0)
      expect(api.askChatAgent).not.toHaveBeenCalled()
    })

    it('is read at once with Cmd or Ctrl and Enter', async () => {
      api.sendChatMessage.mockResolvedValue({ id: 'x', outcome: 'delivered', queued: true })
      api.askChatAgent.mockResolvedValue({ outcome: 'done', returned: [] })
      await show('running')
      write('stop that')
      await key({ ctrlKey: true })
      expect(api.askChatAgent).toHaveBeenCalledExactlyOnceWith(`w${n}`, expect.any(String), 'send', [{ text: 'stop that', photos: [] }])
    })

    it('says when nobody can tell whether it was read', async () => {
      localStorage.setItem(`sessionbay-chat-draft:w${n}`, JSON.stringify({ queued: [{ text: 'next', photos: [] }] }))
      await show('running', {})
      expect(screen.getByText('Queued messages can’t be read now.')).toBeInTheDocument()
      page({ queued: [] })
      await act(() => vi.advanceTimersByTimeAsync(2000))
      expect(screen.queryByText('Queued messages can’t be read now.')).toBeNull()
    })

    it('shows what was queued elsewhere, sends it all or takes it back', async () => {
      api.askChatAgent.mockResolvedValue({ outcome: 'done', returned: [{ text: 'a', photos: [] }, { text: 'b', photos: [] }] })
      await show('running', {}, { queued: [{ text: 'a' }, { text: 'b' }] })
      expect(queue()).toHaveTextContent('aQueuedbQueued')
      await key({ ctrlKey: true })
      expect(api.askChatAgent).toHaveBeenCalledExactlyOnceWith(`w${n}`, expect.any(String), 'send', [])
      write('')
      await press('Take all back')
      expect(input()).toHaveValue('a\n\nb')
    })
  })

  it('leaves the room to a question, unless something is written', async () => {
    const { rerender } = await show('ended', { wait: waitFor('question') })
    expect(screen.queryByRole('textbox')).toBeNull()
    rerender(<ChatView {...base()} />)
    write('hi')
    rerender(<ChatView {...base()} wait={waitFor('question')} />)
    expect(input()).toHaveValue('hi')
    expect(screen.getByText('You can send this when the agent has your answer.')).toBeInTheDocument()
    rerender(<ChatView {...base()} state="dead" />)
    expect(input()).toHaveValue('hi')
    expect(screen.getByRole('button', { name: 'Send' })).toBeDisabled()
  })

  it('believes the agent that it waits, when the conversation does not say so', async () => {
    await show('running', {}, { idle_since: '2026-01-01T12:00:01Z' })
    expect(screen.queryByText('Working')).toBeNull()
    cleanup()
    await show('running', {}, { idle_since: '2026-01-01T11:59:59Z' })
    expect(screen.getByText('Working')).toBeInTheDocument()
  })
})

describe('what became of it', () => {
  it('says that a message may not have arrived, and leaves it to the user', async () => {
    api.sendChatMessage.mockResolvedValue({ id: 'x', outcome: 'unconfirmed' })
    await show('ended')
    write('hi')
    await press('Send')
    expect(screen.getByRole('region', { name: 'A message may not have arrived' })).toHaveTextContent('hi')
    await press('Open Terminal')
    expect(onTerminal).toHaveBeenCalledOnce()
    await press('Edit')
    expect(input()).toHaveValue('hi')
    expect(screen.queryByRole('region')).toBeNull()
  })

  it('knows a message that was in the conversation before its answer was lost', async () => {
    let answer = (_: object) => {}
    api.sendChatMessage.mockReturnValue(new Promise((done) => (answer = done)))
    await show('ended')
    write('hello')
    await press('Send')
    api.getChat.mockResolvedValueOnce({ conversation: 'c~1', entries: [{ id: '9.0', kind: 'user', at: '2026-01-01T12:00:09Z', text: 'hello' }], newer: 'c~1~30' })
    api.getChatMessage.mockResolvedValue({ id: 'x', outcome: 'delivered' }) // the daemon has seen it too
    await act(() => vi.advanceTimersByTimeAsync(3000))
    await act(async () => answer({ id: 'x', outcome: 'unconfirmed' }))
    expect(screen.queryByText('This message may not have arrived')).toBeNull()
  })

  it('shows the menu that a command opened until it is gone', async () => {
    api.sendChatMessage.mockResolvedValue({ id: 'x', outcome: 'delivered', opened_menu: true })
    await show('ended')
    api.getAgentScreen.mockResolvedValue({ hold: 'menu', text: `${'▔'.repeat(80)}\n  Settings\n\n  ❯ 1. Opus\n    2. Haiku\n\n  esc to cancel` })
    write('/config')
    await press('Send')
    expect(onTerminal).not.toHaveBeenCalled()
    const menu = screen.getByRole('region', { name: '/config' })
    expect(within(menu).getByRole('button', { name: '2. Haiku' })).toBeInTheDocument()
    expect(screen.queryByText('This message may not have arrived')).toBeNull()
    api.pressChatKey.mockResolvedValue({ pressed: true })
    await act(() => vi.advanceTimersByTimeAsync(1100))
    api.getAgentScreen.mockResolvedValue({ hold: '', text: '' })
    await act(async () => void fireEvent.click(within(menu).getByRole('button', { name: 'Close' })))
    expect(api.pressChatKey).toHaveBeenCalledExactlyOnceWith(`w${n}`, 'Escape', expect.objectContaining({ seen: expect.stringContaining('Settings') }))
    await act(() => vi.advanceTimersByTimeAsync(3000))
    expect(screen.queryByRole('region', { name: '/config' })).toBeNull()
    expect(screen.getByRole('textbox')).toHaveValue('')
    // What comes later has nothing to do with that command.
    api.getAgentScreen.mockResolvedValue({ hold: 'unknown', text: `${'─'.repeat(80)}\n  Trust it?\n\n  ❯ 1. Yes\n    2. No` })
    await act(() => vi.advanceTimersByTimeAsync(4100))
    expect(screen.getByRole('region', { name: 'Waiting on the agent’s screen' })).toBeInTheDocument()
  })

  it('never takes a request for the menu that a command opened before', async () => {
    api.sendChatMessage.mockResolvedValue({ id: 'x', outcome: 'delivered', opened_menu: true })
    await show('ended')
    api.getAgentScreen.mockResolvedValue({ hold: 'menu', text: `${'─'.repeat(80)}\n  Permissions\n\n› 1. Ask\n  2. All\n\n  esc back`, reading: 'r.1' })
    write('/permissions')
    await press('Send')
    expect(screen.getByRole('region', { name: '/permissions' })).toBeInTheDocument()
    // Closed in Terminal. What asks next has its beginning out of sight.
    api.getAgentScreen.mockResolvedValue({ hold: 'unknown', text: '    && rm -r build\n\n› 1. Yes, proceed\n  2. No\n\n  enter to confirm · esc to cancel', reading: 'r.2' })
    for (let i = 0; i < 3; i++) {
      await act(() => vi.advanceTimersByTimeAsync(2100))
      expect(screen.queryByRole('region', { name: '/permissions' })).toBeNull()
      expect(screen.getByText(/Read the rest in Terminal and answer there/)).toBeInTheDocument()
      expect(screen.queryByRole('button', { name: /Yes/ })).toBeNull()
    }
    fireEvent.keyDown(document.body, { key: '1' })
    await act(() => vi.advanceTimersByTimeAsync(0))
    expect(api.pressChatKey).not.toHaveBeenCalled()
    // Nor does its name come back for another menu.
    api.getAgentScreen.mockResolvedValue({ hold: 'menu', text: `${'─'.repeat(80)}\n  Hooks\n\n› 1. One\n  2. Two\n\n  esc back`, reading: 'r.3' })
    await act(() => vi.advanceTimersByTimeAsync(3000))
    expect(screen.queryByRole('region', { name: '/permissions' })).toBeNull()
    expect(screen.getByRole('region', { name: 'Open on the agent’s screen' })).toBeInTheDocument()
  })
})

describe('a screen that cannot be read', () => {
  const card = () => screen.queryByRole('region', { name: 'Waiting on the agent’s screen' })
  const look = (hold: string) => {
    api.getAgentScreen.mockResolvedValue({ hold, text: '' })
    return act(() => vi.advanceTimersByTimeAsync(2000))
  }

  it('is told of only when it stays so, with nothing to choose', async () => {
    api.getAgentScreen.mockResolvedValue({ hold: '', text: '' })
    await show('running')
    for (const hold of ['unknown', '', 'unknown', '']) {
      await look(hold)
      expect(card()).toBeNull()
    }
    await look('unknown')
    await look('unknown')
    expect(within(card()!).getAllByRole('button').map((b) => b.textContent)).toEqual(['Open Terminal'])
    await act(async () => void fireEvent.click(within(card()!).getByRole('button')))
    expect(onTerminal).toHaveBeenCalledOnce()
    expect(api.pressChatKey).not.toHaveBeenCalled()
    await look('')
    expect(card()).toBeNull()
  })
})

describe('commands', () => {
  const commands = [
    { name: '/autoplan', description: 'Review a plan' }, { name: '/compact', description: 'Free up context', hint: '<what to keep>' },
    { name: '/plan', description: 'Plan it' }, { name: '$plan', description: 'A skill' },
  ]
  const names = () => screen.queryAllByRole('option').map((o) => o.textContent)
  const start = async () => {
    api.getChatCommands.mockResolvedValue({ commands })
    await show('ended')
  }
  const type = (value: string) => act(async () => void fireEvent.change(input(), { target: { value, selectionStart: value.length } }))

  it('offers what the agent knows, asks for it once and only when it is wanted', async () => {
    await start()
    await type('see a/b')
    expect(api.getChatCommands).not.toHaveBeenCalled()
    await type('/pl')
    expect(names()).toEqual(['/planPlan it', '/autoplanReview a plan'])
    await type('/plan now')
    expect(names()).toEqual([])
    await type('use $p')
    expect(names()).toEqual(['$planA skill'])
    expect(api.getChatCommands).toHaveBeenCalledOnce()
  })

  it('goes by the keys', async () => {
    await start()
    await type('/pl')
    await key({ key: 'ArrowDown' })
    expect(screen.getByRole('option', { selected: true })).toHaveTextContent('/autoplan')
    await key({})
    expect(input()).toHaveValue('/autoplan ')
    expect(api.sendChatMessage).not.toHaveBeenCalled()
    await type('/com')
    await key({ key: 'Escape' })
    expect(names()).toEqual([])
    await key({})
    expect(api.sendChatMessage).toHaveBeenCalledWith(`w${n}`, expect.objectContaining({ text: '/com' }))
  })

  it('sends a name that is written in full', async () => {
    await start()
    await type('/plan')
    await key({})
    expect(api.sendChatMessage).toHaveBeenCalledWith(`w${n}`, expect.objectContaining({ text: '/plan' }))
  })

  it('goes by a finger, in the middle of a text', async () => {
    mockTouch = true
    await start()
    await type('use $pl')
    fireEvent.change(input(), { target: { value: 'use $pl for it', selectionStart: 7 } })
    ;(input() as HTMLTextAreaElement).setSelectionRange(7, 7)
    fireEvent.select(input())
    await act(async () => void fireEvent.click(screen.getByRole('option')))
    expect(input()).toHaveValue('use $plan for it')
    expect((input() as HTMLTextAreaElement).selectionStart).toBe(10)
  })

  it('does without a list', async () => {
    api.getChatCommands.mockRejectedValue(new Error('no'))
    await show('ended')
    await type('/plan')
    await key({})
    expect(api.sendChatMessage).toHaveBeenCalledOnce()
  })
})

describe('photos', () => {
  const picture = new File(['x'], 'a.png', { type: 'image/png' })
  const paste = (text: string) => fireEvent.paste(input(), { clipboardData: { files: [picture], getData: () => text } })

  it('adds a pasted one, shows it, and takes it away again', async () => {
    api.uploadChatPhoto.mockResolvedValue('p.png')
    await show('ended')
    expect(paste('copied from a table')).toBe(true)
    expect(api.uploadChatPhoto).not.toHaveBeenCalled()
    await act(async () => void paste(''))
    expect(screen.getByRole('img', { name: 'Photo to send' })).toBeInTheDocument()
    fireEvent.click(screen.getByRole('link', { name: 'Open the photo' }))
    expect(screen.getByRole('dialog', { name: 'Photo' })).toBeInTheDocument()
    await press('Close')
    await press('Send')
    expect(api.sendChatMessage).toHaveBeenCalledWith(`w${n}`, expect.objectContaining({ text: '', photos: ['p.png'] }))
    await act(async () => void fireEvent.change(screen.getByLabelText('Photos'), { target: { files: [picture] } }))
    await press('Remove the photo')
    expect(screen.queryByRole('img', { name: 'Photo to send' })).toBeNull()
    expect(screen.getByRole('button', { name: 'Send' })).toBeDisabled()
  })
})

describe('Stop', () => {
  it('asks once, and puts a message back that the agent had not begun', async () => {
    let answer = (_: object) => {}
    api.askChatAgent.mockReturnValue(new Promise((resolve) => (answer = resolve)))
    await show('running')
    write('later')
    await press('Stop')
    expect(screen.getByRole('button', { name: 'Stopping…' })).toBeDisabled()
    await act(async () => answer({ outcome: 'stopped', returned: [{ text: 'go', photos: [] }] }))
    expect(api.askChatAgent).toHaveBeenCalledOnce()
    expect(input()).toHaveValue('go\n\nlater')
  })

  it.each([
    [{ outcome: 'unconfirmed', returned: [] }, /asked to stop, but goes on/],
    [{ outcome: 'refused', reason: 'question', returned: [] }, /asks you something/],
    [{ outcome: 'refused', reason: 'question', returned: [{ text: 'a', photos: [] }] }, /asks you something.*Your message is back here/],
    [new APIError('It could not.', 500, {}), /It could not/],
  ])('says so when it did not work: %j', async (answer, text) => {
    api.askChatAgent.mockImplementation(() => (answer instanceof Error ? Promise.reject(answer) : Promise.resolve(answer)))
    await show('running')
    await press('Stop')
    expect(screen.getByText(text)).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Stop' })).toBeEnabled()
  })

  it('says that it did not work, also when the message arrives after that', async () => {
    let arrives = (_: object) => {}
    api.sendChatMessage.mockReturnValue(new Promise((resolve) => (arrives = resolve)))
    api.askChatAgent.mockResolvedValue({ outcome: 'refused', reason: 'busy', returned: [] })
    await show('running')
    write('next')
    await press('Send')
    await press('Stop')
    const note = () => screen.queryByText(/was not stopped: a message is on its way/)
    expect(note()).toBeInTheDocument()
    await act(async () => arrives({ id: 'x', outcome: 'delivered' }))
    expect(note()).toBeInTheDocument()
  })

  it('says that the agent goes on only as long as it does', async () => {
    const note = () => screen.queryByText(/asked to stop, but goes on/)
    const wait = () => act(() => vi.advanceTimersByTimeAsync(4100))
    api.askChatAgent.mockResolvedValue({ outcome: 'unconfirmed', returned: [] })
    api.getAgentScreen.mockResolvedValue({ hold: '', text: '', works: true })
    await show('running')
    await press('Stop')
    await wait()
    expect(note()).toBeInTheDocument()
    // The turn is over, and a command still runs.
    api.getChat.mockResolvedValue({ conversation: 'c~1', entries: [], newer: 'c~1~20', turn: 'ended' })
    await wait()
    expect(note()).toBeInTheDocument()
    api.getAgentScreen.mockResolvedValue({ hold: '', text: '' })
    await wait()
    expect(note()).toBeNull()
  })

  it('is there only while the agent works', async () => {
    await show('ended')
    expect(screen.queryByRole('button', { name: 'Stop' })).toBeNull()
  })
})
