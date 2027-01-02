import { act, cleanup, fireEvent, render, screen, within } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { APIError, type ChatEntry, type ChatPage, type Wait } from '@/api/types'
import { MAX_NEAR } from '@/components/chat/chatWindow'
import { ChatView } from '@/components/chat/ChatView'

const api = vi.hoisted(() => ({ getChat: vi.fn(), getChatEntry: vi.fn(), getChatPhoto: vi.fn(), getTerminalScreen: vi.fn(),
  askChatAgent: vi.fn(), getChatResult: vi.fn(), forgetChatResult: vi.fn(async () => {}), sendChatMessage: vi.fn(), getChatMessage: vi.fn(), uploadChatPhoto: vi.fn(), getUploadedChatPhoto: vi.fn(), getChatCommands: vi.fn() }))
vi.mock('@/api/client', () => api)

const AT = '2026-01-01T12:00:00Z'
let line = 0
const entry = (kind: ChatEntry['kind'], more: Partial<ChatEntry> = {}): ChatEntry => ({ id: `${++line * 10}.0`, kind, at: AT, ...more })
const page = (entries: ChatEntry[], more: Partial<ChatPage> = {}): ChatPage => ({ conversation: 'c~1', entries, newer: `c~1~${line * 10 + 10}`, turn: 'running', ...more })
const nothing = () => ({ conversation: 'c~1', entries: [], newer: `c~1~${line * 10 + 10}` })
const waitFor = (asks: Wait['asks'], prompt = ''): Wait => ({ key: 'k', name: 's', session_id: 'c', cwd: '/w', outside: false, asks, prompt, message: '', since: AT })

const onTerminal = vi.fn()
const base = { sessionId: 's1', state: 'running' as const, canWrite: false, onTerminal }
const show = async (props: Partial<Parameters<typeof ChatView>[0]> = {}) => {
  const view = render(<ChatView {...base} {...props} />)
  await act(() => vi.advanceTimersByTimeAsync(0))
  return view
}
const log = () => within(screen.getByRole('log'))
const pass = (ms: number) => act(() => vi.advanceTimersByTimeAsync(ms))
const visible = (state: 'visible' | 'hidden') => {
  Object.defineProperty(document, 'visibilityState', { configurable: true, value: state })
  document.dispatchEvent(new Event('visibilitychange'))
}

beforeEach(() => {
  line = 0
  vi.useFakeTimers()
  vi.stubGlobal('ResizeObserver', class { observe() {} disconnect() {} })
  Object.values(api).forEach((f) => f.mockReset())
  onTerminal.mockReset()
})
afterEach(() => {
  cleanup()
  visible('visible')
  vi.useRealTimers()
  vi.unstubAllGlobals()
})

describe('reading', () => {
  it('follows all pending pages from the live end', async () => {
    api.getChat
      .mockResolvedValueOnce(page([entry('text', { text: 'At the end' })]))
      .mockResolvedValueOnce(page([entry('text', { text: 'First batch' })], { more: true }))
      .mockResolvedValueOnce(page([entry('text', { text: 'Second batch' })]))
      .mockImplementation(async () => nothing())
    await show()
    await pass(1000)
    await pass(1)
    expect(log().getByText('First batch')).toBeInTheDocument()
    expect(log().getByText('Second batch')).toBeInTheDocument()
  })

  it('shows text as text, and only links that are safe', async () => {
    api.getChat.mockResolvedValueOnce(page([
      entry('user', { text: '<b>hi</b> **x**' }),
      entry('text', { text: '<script>1</script> <img src=x onerror=1>\n\n[ok](https://example.com) [bad](javascript:alert(1)) ![pic](https://example.com/p.png)' }),
    ])).mockImplementation(async () => nothing())
    const { container } = await show()
    expect(log().getByText('<b>hi</b> **x**')).toBeInTheDocument()
    expect(container.querySelector('script, img, b')).toBeNull()
    expect(screen.getByRole('link', { name: 'ok' })).toHaveAttribute('rel', expect.stringContaining('noopener'))
    expect(screen.queryByRole('link', { name: 'bad' })).toBeNull()
  })

  it('shows the HTML an agent writes as the text it is', async () => {
    api.getChat.mockResolvedValueOnce(page([entry('text', { text: 'Use <Foo a="1"> here.\n\n<details>\n<summary>More</summary>\n\ninside\n\n</details>\n\n<Bar>\n  <Baz />\n</Bar>' })])).mockImplementation(async () => nothing())
    const { container } = await show()
    expect(screen.getByText('Use <Foo a="1"> here.')).toBeInTheDocument()
    for (const text of ['<details>', '<summary>More</summary>', '</details>', '<Baz />', '</Bar>']) expect(screen.getByRole('log')).toHaveTextContent(text)
    expect(container.querySelector('details, summary')).toBeNull()
  })

  it('leads to the terminal where SessionBay cannot type', async () => {
    api.getChat.mockResolvedValueOnce(page([entry('user', { text: 'hi' })])).mockImplementation(async () => nothing())
    await show()
    expect(screen.queryByRole('textbox')).toBeNull()
    expect(screen.queryByRole('button', { name: /stop|send/i })).toBeNull()
    fireEvent.click(screen.getByRole('button', { name: 'Write in Terminal' }))
    expect(onTerminal).toHaveBeenCalledOnce()
  })

  it('offers no terminal to write in when the agent takes no messages', async () => {
    api.getChat.mockResolvedValueOnce(page([entry('user', { text: 'hi' })])).mockImplementation(async () => nothing())
    await show({ headless: true })
    expect(log().getByText('hi')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Write in Terminal' })).toBeNull()
  })

  it('goes to the message before all that it holds', async () => {
    api.getChat.mockImplementation(async (_: string, at?: { before?: string; after?: string }) => {
      if (at?.after === 'c~1~5') return page([entry('user', { id: '5.0', text: 'Build it' }), entry('text', { id: '7.0', text: 'Starting' })], { more: true })
      const more = { older: 'c~1~900', prompt: { id: '5.0', text: 'Build it' } }
      if (at) return { ...nothing(), ...(at.before && more) }
      return page([entry('text', { id: '900.0', text: 'Still at it' })], more)
    })
    // Nothing has a height here, so the page must not read on by itself.
    await show()
    fireEvent.click(screen.getByRole('button', { name: 'Back to your message: Build it' }))
    await pass(0)
    expect(log().getByText('Build it')).toBeInTheDocument()
    expect(log().getByText('Starting')).toBeInTheDocument()
    expect(log().queryByText('Still at it')).toBeNull()
  })

  it('drops a message that it opens too late, after the user went to the end', async () => {
    let answer = (_: ChatPage) => {}
    api.getChat.mockImplementation(async (_: string, at?: { before?: string; after?: string }) => {
      if (at?.after === 'c~1~5') return new Promise<ChatPage>((resolve) => { answer = resolve })
      const more = { older: 'c~1~900', prompt: { id: '5.0', text: 'Build it' } }
      if (at) return { ...nothing(), ...(at.before && more) }
      return page([entry('text', { id: '900.0', text: 'Still at it' })], more)
    })
    const view = await show()
    const place = vi.spyOn(Element.prototype, 'scrollHeight', 'get').mockReturnValue(5000)
    fireEvent.click(screen.getByRole('button', { name: 'Back to your message: Build it' }))
    fireEvent.scroll(screen.getByRole('log'))
    view.container.querySelector<HTMLElement>('[role=log]')!.scrollTop = 0
    fireEvent.scroll(screen.getByRole('log'))
    await pass(0)
    fireEvent.click(screen.getByRole('button', { name: 'Go to the latest message' }))
    await act(async () => answer(page([entry('user', { id: '5.0', text: 'Build it' })], { more: true })))
    expect(log().getByText('Still at it')).toBeInTheDocument()
    expect(log().queryByText('Build it')).toBeNull()
    place.mockRestore()
  })

  it('fills the screen by itself, up to a limit', async () => {
    let before = 100_000
    let asked = 0
    api.getChat.mockImplementation(async (_: string, at?: { before?: string; after?: string }) => {
      if (at?.after) return nothing()
      asked++
      before -= 60
      return page(Array.from({ length: 60 }, (_, n) => entry('tool', { id: `${before + n}.0`, tool: { id: `t${before + n}`, verb: 'run', target: 'make' } })), {
        older: `c~1~${before}`,
        ...(at?.before && { newer: undefined }),
      })
    })
    await show()
    await pass(20_000)
    expect(asked).toBe(Math.ceil((MAX_NEAR - 200) / 60)) // nothing has a height here
    expect(screen.getByRole('button', { name: 'Load older messages' })).toBeInTheDocument()
  })

  it('leaves it to the user to go on when pages bring nothing to show', async () => {
    let before = 1000
    api.getChat.mockImplementation(async (_: string, at?: { before?: string; after?: string }) => {
      if (at?.after) return nothing()
      if (at?.before) return page([], { newer: undefined, older: `c~1~${--before}` })
      return page([entry('text', { text: 'the end' })], { older: 'c~1~1000' })
    })
    await show()
    await pass(5000)
    const asked = 1000 - before
    expect(asked).toBeLessThanOrEqual(5)
    fireEvent.click(screen.getByRole('button', { name: 'Load older messages' }))
    await pass(1000)
    expect(1000 - before).toBeGreaterThan(asked)
  })

  it('keeps calls open when older ones join them', async () => {
    const calls = [1, 2].map(() => entry('tool', { tool: { id: `t${line}`, verb: 'run', target: `make ${line}` } }))
    api.getChat
      .mockResolvedValueOnce(page([calls[1]], { older: 'c~1~20' }))
      .mockImplementation(async (_: string, at: { before?: string }) => (at.before ? page([calls[0]], { newer: undefined }) : nothing()))
    // The page is empty enough to read on by itself.
    await show()
    fireEvent.click(screen.getByRole('button', { name: /commands?/ }))
    expect(screen.getByText('make 1')).toBeInTheDocument()
    expect(screen.getByText('make 0')).toBeInTheDocument()
  })
})

describe('following', () => {
  it('asks for what is new once a second, and not while hidden', async () => {
    api.getChat.mockResolvedValueOnce(page([entry('user', { text: 'one' })])).mockImplementation(async () => nothing())
    await show()
    await pass(3000)
    const calls = api.getChat.mock.calls.length
    expect(calls).toBeGreaterThanOrEqual(3)
    expect(calls).toBeLessThanOrEqual(5)
    visible('hidden')
    await pass(60_000)
    expect(api.getChat.mock.calls.length).toBeLessThanOrEqual(calls + 1)
    api.getChat.mockResolvedValueOnce(page([entry('text', { text: 'meanwhile' })]))
    visible('visible')
    await pass(0)
    expect(screen.getByText('meanwhile')).toBeInTheDocument()
  })

  it('shows a message while it is written, in the row that keeps it', async () => {
    const draft = (text: string) => ({ id: 'd1', text, at: AT })
    const asked = page([entry('user', { text: 'one' })])
    api.getChat.mockResolvedValueOnce(asked).mockImplementation(async () => ({ ...nothing(), draft: draft('# Title') }))
    await show()
    await pass(1000)
    const row = screen.getByRole('heading', { name: 'Title' }).closest('[data-row]')
    const calls = api.getChat.mock.calls.length
    api.getChat.mockImplementation(async () => ({ ...nothing(), draft: draft('# Title\n\nBody') }))
    await pass(1000)
    expect(api.getChat.mock.calls.length - calls).toBeGreaterThanOrEqual(2)
    expect(row).toContainElement(screen.getByText('Body'))
    api.getChat.mockResolvedValueOnce(page([entry('text', { text: '# Title\n\nBody\n\nEnd' })], { draft: draft('# Title\n\nBody') }))
    await pass(400)
    expect(screen.getAllByRole('heading')).toHaveLength(1)
    expect(row).toContainElement(screen.getByText('End'))
    // By the row's name its place is held, so that stays too.
    expect(row).toHaveAttribute('data-row', 'd1')
    expect(row).toHaveAttribute('data-entry', `${line * 10}.0`)
  })

  it('says that it lost the connection, keeps what it has and goes on', async () => {
    api.getChat.mockResolvedValueOnce(page([entry('user', { text: 'one' })])).mockRejectedValue(new TypeError('no net'))
    await show()
    await pass(1000)
    expect(screen.getByText(/Not up to date/)).toBeInTheDocument()
    expect(log().getByText('one')).toBeInTheDocument()
    const before = api.getChat.mock.calls.length
    await pass(60_000)
    expect(api.getChat.mock.calls.length - before).toBeLessThan(15)
    api.getChat.mockReset().mockResolvedValueOnce(page([entry('text', { text: 'two' })])).mockImplementation(async () => nothing())
    act(() => void window.dispatchEvent(new Event('online')))
    await pass(0)
    expect(screen.getByText('two')).toBeInTheDocument()
    expect(screen.queryByText(/Not up to date/)).toBeNull()
  })

  it('starts again in a new conversation', async () => {
    api.getChat
      .mockResolvedValueOnce(page([entry('user', { text: 'old' })]))
      .mockRejectedValueOnce(new APIError('x', 409, { error: 'x', reason: 'start_again' }))
      .mockResolvedValueOnce(page([entry('user', { text: 'new' })], { conversation: 'd~2' }))
      .mockImplementation(async () => nothing())
    await show()
    await pass(1100)
    expect(screen.queryByText('old')).toBeNull()
    expect(log().getByText('new')).toBeInTheDocument()
  })

  it('says why there is nothing to read, stays, and shows the conversation once there is one', async () => {
    api.getChat
      .mockResolvedValueOnce(page([entry('user', { text: 'before the clear' })]))
      .mockRejectedValue(new APIError('Not started yet.', 409, { error: 'Not started yet.', reason: 'no_conversation' }))
    await show()
    await pass(1000)
    expect(log().getByText(/Not started yet/)).toBeInTheDocument()
    expect(screen.queryByText('before the clear')).toBeNull()
    expect(screen.queryByText(/Waiting for|Working/)).toBeNull()
    await pass(10_000)
    expect(onTerminal).not.toHaveBeenCalled()
    fireEvent.click(screen.getByRole('button', { name: 'Open Terminal' }))
    expect(onTerminal).toHaveBeenCalledOnce()
    api.getChat.mockReset().mockResolvedValueOnce(page([entry('user', { text: 'the first' })], { conversation: 'd~2' })).mockImplementation(async () => nothing())
    await pass(2000)
    expect(log().getByText('the first')).toBeInTheDocument()
    expect(screen.queryByText(/Not started yet/)).toBeNull()
  })

  it('forgets a lost connection also while there is no conversation', async () => {
    const none = new APIError('Not started yet.', 409, { error: 'Not started yet.', reason: 'no_conversation' })
    api.getChat.mockRejectedValueOnce(none).mockRejectedValueOnce(new TypeError('Failed to fetch')).mockRejectedValue(none)
    await show()
    await pass(2000)
    expect(screen.getByText(/Trying again/)).toBeInTheDocument()
    await pass(2000)
    expect(screen.queryByText(/Trying again/)).toBeNull()
    expect(screen.getByText('Not started yet.')).toBeInTheDocument()
  })

  it('does not say what the agent does while the end is not loaded', async () => {
    api.getChat.mockResolvedValueOnce(page([entry('user', { text: 'go' })], { more: true })).mockImplementation(() => new Promise(() => {}))
    const { rerender } = await show()
    expect(screen.getByText('The latest messages are not loaded')).toBeInTheDocument()
    expect(screen.queryByText(/Waiting for|Working/)).toBeNull()
    rerender(<ChatView {...base} wait={waitFor('question')} />)
    expect(screen.getByText('Waiting for your answer')).toBeInTheDocument()
  })
})

describe('waiting', () => {
  const question = { verb: 'ask' as const, target: '', questions: [{ text: 'Which?', options: [{ label: 'Left', description: 'short' }] }] }

  it('shows an open question once and leads to the terminal', async () => {
    api.getChat.mockResolvedValueOnce(page([entry('tool', { tool: { id: 'q', ...question } })])).mockImplementation(async () => nothing())
    await show({ wait: waitFor('question', 'Which?') })
    const card = screen.getByRole('region', { name: 'Waiting for your choice' })
    expect(within(card).getByText('Left')).toBeInTheDocument()
    expect(screen.getAllByText('Which?')).toHaveLength(1)
    expect(screen.queryByText('Working')).toBeNull()
    fireEvent.click(within(card).getByRole('button', { name: 'Answer in Terminal' }))
    expect(onTerminal).toHaveBeenCalledOnce()
  })

  it('shows a permission request with the screen that has it', async () => {
    api.getChat.mockResolvedValueOnce(page([entry('user', { text: 'go' })])).mockImplementation(async () => nothing())
    api.getTerminalScreen.mockResolvedValue({ text: `rm x\n${'─'.repeat(80)}\nProceed?` })
    await show({ wait: waitFor('dialog', 'Claude needs your permission') })
    const card = screen.getByRole('region', { name: 'Permission request' })
    expect(within(card).getByLabelText("The agent's screen")).toHaveTextContent(/^Proceed\?$/)
    api.getTerminalScreen.mockRejectedValue(new Error('gone'))
    await pass(2000)
    expect(within(card).queryByLabelText("The agent's screen")).toBeNull()
  })

  it('does not say Working when the agent waits for a message or has ended', async () => {
    api.getChat.mockResolvedValueOnce(page([entry('user', { text: 'go' })])).mockImplementation(async () => nothing())
    const { rerender } = await show()
    expect(screen.getByText('Working')).toBeInTheDocument()
    rerender(<ChatView {...base} wait={waitFor('message')} />)
    expect(screen.getByText('Waiting for your next message')).toBeInTheDocument()
    rerender(<ChatView {...base} state="dead" />)
    expect(screen.getByText('This session has ended')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: /Terminal/ })).toBeNull()
  })
})

describe('what Chat cannot show', () => {
  it('says once, however many entries of it follow each other', async () => {
    api.getChat.mockResolvedValueOnce(page([entry('user', { text: 'hi' }), entry('unknown'), entry('unknown'), entry('text', { text: 'there' }), entry('unknown')])).mockImplementation(async () => nothing())
    await show()
    expect(log().getAllByText('Something here cannot be shown. See Terminal.')).toHaveLength(2)
  })
})

describe('a usage limit', () => {
  const later = () => new Date(Date.now() + 3_600_000).toISOString()

  it('clears a sent skill confirmation while the weekly limit remains visible', async () => {
    api.getChat.mockResolvedValueOnce(page([entry('user', { text: 'hi' })], { turn: 'ended' })).mockImplementation(async () => nothing())
    api.getChatCommands.mockResolvedValue({ commands: [] })
    api.sendChatMessage.mockResolvedValue({ id: 'sent', outcome: 'delivered' })
    await show({ sessionId: 'skill-pause', canWrite: true, paused: { since: AT, window: 'weekly', until: later() } })

    fireEvent.change(screen.getByRole('textbox', { name: 'Message' }), { target: { value: '/office-hours' } })
    fireEvent.click(screen.getByRole('button', { name: 'Send' }))
    await pass(0)
    expect(screen.getByText('/office-hours was sent.')).toBeInTheDocument()
    await pass(3000)
    expect(screen.queryByText('/office-hours was sent.')).toBeNull()
    expect(screen.getByText(/^Paused by its weekly usage limit until /)).toBeInTheDocument()
  })

  it('is said at the message box before anything is written, and sending stays possible', async () => {
    api.getChat.mockResolvedValueOnce(page([entry('user', { text: 'hi' })], { turn: 'ended' })).mockImplementation(async () => nothing())
    await show({ canWrite: true, state: 'running', paused: { since: AT, window: 'five_hour', until: later() } })
    expect(screen.getByText(/Paused by its 5-hour usage limit until .*\. The agent cannot answer before then\./)).toBeInTheDocument()
    fireEvent.change(screen.getByRole('textbox', { name: 'Message' }), { target: { value: 'go on' } })
    expect(screen.getByRole('button', { name: 'Send' })).toBeEnabled()
  })

  it('that has reset says to tell the agent to go on, and one without a time says less', async () => {
    api.getChat.mockResolvedValue(page([entry('user', { text: 'hi' })], { turn: 'ended' }))
    const view = await show({ canWrite: true, paused: { since: AT, until: AT } })
    expect(screen.getByText('Stopped by a usage limit, which has reset. Tell it to go on.')).toBeInTheDocument()
    view.rerender(<ChatView {...base} canWrite paused={{ since: AT }} />)
    expect(screen.getByText('Paused by a usage limit. The agent cannot answer until it resets.')).toBeInTheDocument()
  })
})
