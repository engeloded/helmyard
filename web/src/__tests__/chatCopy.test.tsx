import { act, cleanup, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { ChatEntry, ChatPage } from '@/api/types'
import { ChatView } from '@/components/chat/ChatView'

const api = vi.hoisted(() => ({ getChat: vi.fn(), getChatEntry: vi.fn(), getChatPhoto: vi.fn(() => new Promise(() => {})), getTerminalScreen: vi.fn() }))
vi.mock('@/api/client', () => api)
const clipboard = vi.hoisted(() => ({ writeClipboardText: vi.fn(), writeClipboardLater: vi.fn() }))
vi.mock('@/lib/clipboard', () => clipboard)

let line = 0
const entry = (kind: ChatEntry['kind'], more: Partial<ChatEntry> = {}): ChatEntry => ({ id: `${++line * 10}.0`, kind, at: '2026-01-01T12:00:00Z', ...more })
const run = () => entry('tool', { tool: { id: `t${line}`, verb: 'run', target: 'make' } })
const show = async (entries: ChatEntry[], more: Partial<ChatPage> = {}) => {
  api.getChat.mockResolvedValueOnce({ conversation: 'c~1', entries, newer: 'c~1~999', turn: 'ended', ...more }).mockImplementation((_: string, at: { before?: string }) => (at.before ? new Promise(() => {}) : Promise.resolve({ conversation: 'c~1', entries: [], newer: 'c~1~999' })))
  render(<ChatView sessionId="s1" state="running" canWrite={false} onTerminal={() => {}} />)
  await pass(0)
}
const pass = (ms: number) => act(() => vi.advanceTimersByTimeAsync(ms))
const mine = () => screen.getAllByRole('button', { name: 'Copy your message' })
const agents = () => screen.getAllByRole('button', { name: 'Copy this message' })
const press = async (button: HTMLElement) => {
  fireEvent.click(button)
  await pass(0)
}

beforeEach(() => {
  line = 0
  vi.useFakeTimers()
  vi.stubGlobal('ResizeObserver', class { observe() {} disconnect() {} })
  Object.values({ ...api, ...clipboard }).forEach((f) => f.mockReset())
  clipboard.writeClipboardText.mockResolvedValue(true)
  clipboard.writeClipboardLater.mockImplementation((text: Promise<string>) => text.then(() => true, () => false))
})
afterEach(() => {
  cleanup()
  vi.useRealTimers()
  vi.unstubAllGlobals()
})

describe('copying a message', () => {
  it('copies what was written, not what is drawn, and says so for a moment', async () => {
    await show([entry('user', { text: 'Do **this**\n  please' }), entry('text', { text: '## Done\n\n- `a`' })])
    await press(mine()[0])
    expect(clipboard.writeClipboardText).toHaveBeenLastCalledWith('Do **this**\n  please')
    expect(screen.getByText('Copied')).toBeInTheDocument()
    await pass(3000)
    expect(screen.queryByText('Copied')).toBeNull()
    await press(agents()[0])
    expect(clipboard.writeClipboardText).toHaveBeenLastCalledWith('## Done\n\n- `a`')
  })

  it('takes the texts between two calls together, and leaves out the calls', async () => {
    await show([entry('user', { text: 'go' }), entry('text', { text: 'Looking.' }), run(), entry('text', { text: 'One.' }), entry('text', { text: 'Two.' })])
    expect(agents()).toHaveLength(2)
    await press(agents()[1])
    expect(clipboard.writeClipboardText).toHaveBeenLastCalledWith('One.\n\nTwo.')
  })

  it('says under a message when its last text was written, once for all its texts', async () => {
    await show([entry('text', { text: 'Looking.' }), run(), entry('text', { text: 'One.', at: '2026-01-01T12:01:00Z' }), entry('text', { text: 'Two.', at: '2026-01-01T12:02:00Z' })])
    const times = [...document.querySelectorAll('time')].map((t) => t.getAttribute('datetime'))
    expect(times).toEqual(['2026-01-01T12:00:00Z', '2026-01-01T12:02:00Z'])
  })

  it('shows a reply without a time as before, only without one', async () => {
    await show([entry('text', { text: 'Done.', at: undefined })])
    expect(screen.getByText('Done.')).toBeInTheDocument()
    expect(agents()).toHaveLength(1)
    expect(document.querySelector('time')).toBeNull()
  })

  it('offers a message only once the agent has written it to its end', async () => {
    const asked = entry('user', { text: 'go' })
    const draft = { id: 'd1', text: 'Half of', at: '2026-01-01T12:00:01Z' }
    api.getChat.mockResolvedValueOnce({ conversation: 'c~1', entries: [asked], newer: 'c~1~1', turn: 'running', draft }).mockResolvedValue({ conversation: 'c~1', entries: [], newer: 'c~1~1', turn: 'running', draft })
    render(<ChatView sessionId="s1" state="running" canWrite={false} onTerminal={() => {}} />)
    await pass(0)
    expect(screen.getByText('Half of')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Copy this message' })).toBeNull()
    api.getChat.mockResolvedValueOnce({ conversation: 'c~1', entries: [entry('text', { text: 'Half of it all', at: '2026-01-01T12:00:01Z' })], newer: 'c~1~2', turn: 'running' })
    await pass(1100)
    await press(agents()[0])
    expect(clipboard.writeClipboardText).toHaveBeenLastCalledWith('Half of it all')
  })

  it('offers nothing where there is no text, or where the message starts before what is loaded', async () => {
    await show([entry('text', { text: 'the rest' }), entry('user', { photos: 1 }), entry('text', { text: 'ok' })], { older: 'c~1~5' })
    expect(screen.queryByRole('button', { name: 'Copy your message' })).toBeNull()
    expect(agents()).toHaveLength(1)
  })

  it('loads the whole of a message first', async () => {
    api.getChatEntry.mockImplementation(async (_: string, __: string, id: string) => ({ id, kind: 'text', text: 'all of it' }))
    await show([entry('text', { text: 'short' }), entry('text', { text: 'all', cut: true })])
    await press(agents()[0])
    expect(await clipboard.writeClipboardLater.mock.calls[0][0]).toBe('short\n\nall of it')
    expect(screen.getByText('Copied')).toBeInTheDocument()
  })

  it('asks for a second tap where the browser takes no text after the first', async () => {
    clipboard.writeClipboardLater.mockResolvedValue(false)
    api.getChatEntry.mockResolvedValue({ id: '10.0', kind: 'user', text: 'all of it' })
    await show([entry('user', { text: 'all', cut: true })])
    await press(mine()[0])
    await pass(10_000)
    await press(screen.getByRole('button', { name: 'Copy now' }))
    expect(clipboard.writeClipboardText).toHaveBeenLastCalledWith('all of it')
    expect(api.getChatEntry).toHaveBeenCalledOnce()
    expect(screen.getByText('Copied')).toBeInTheDocument()
  })

  it('never says Copied when it is not, or not the whole', async () => {
    clipboard.writeClipboardText.mockResolvedValue(false)
    await show([entry('user', { text: 'hi' }), entry('text', { text: 'all', cut: true })])
    await press(mine()[0])
    expect(screen.getByText('Could not copy')).toBeInTheDocument()
    api.getChatEntry.mockResolvedValueOnce({ id: '20.0', kind: 'text', text: 'a lot', cut: true })
    await press(agents()[0])
    expect(screen.getByText('Too long to copy')).toBeInTheDocument()
    await pass(10_000)
    api.getChatEntry.mockRejectedValueOnce(new Error('offline'))
    await press(agents()[0])
    expect(screen.getByText('Could not load it')).toBeInTheDocument()
    expect(screen.queryByText('Copied')).toBeNull()
  })
})
