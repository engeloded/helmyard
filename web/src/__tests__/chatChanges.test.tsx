import { act, cleanup, fireEvent, render, screen, within } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { ChatChange, ChatEntry, ChatPage, ChatTool } from '@/api/types'
import { CHANGE_LINES, CHANGES_OPEN } from '@/components/chat/ChatCalls'
import { DIFF_LINES_SHOWN } from '@/components/chat/ChatChange'
import { ChatView } from '@/components/chat/ChatView'

const api = vi.hoisted(() => ({ getChat: vi.fn(), getChatEntry: vi.fn(), getChatPhoto: vi.fn(), getTerminalScreen: vi.fn(),
  askChatAgent: vi.fn(), getChatResult: vi.fn(), forgetChatResult: vi.fn(async () => {}), sendChatMessage: vi.fn(), getChatMessage: vi.fn(), uploadChatPhoto: vi.fn(), getUploadedChatPhoto: vi.fn() }))
vi.mock('@/api/client', () => api)

let n = 1000
const call = (tool: Partial<ChatTool>, changes?: ChatChange[], more: Partial<ChatEntry['result']> = {}): ChatEntry => {
  const id = `t${++n}`
  return { id: `${n}.0`, kind: 'tool', at: '2026-01-01T12:00:00Z', tool: { id, verb: 'run', target: 'make', ...tool }, result: { for: id, status: 'done', changes, ...more } }
}
const lines = (count: number, from = 1) => Array.from({ length: count }, (_, i) => `+line ${from + i}\n`).join('')
const added = (path: string, count: number, has = count): ChatChange => ({ path, kind: 'new', added: count, lines: count, diff: has ? `@@ -0,0 +1,${count} @@\n${lines(has)}` : undefined })
const text = (words: string): ChatEntry => ({ id: `${++n}.0`, kind: 'text', text: words })
const page = (entries: ChatEntry[], more: Partial<ChatPage> = {}): ChatPage => ({ conversation: 'c~1', entries, newer: 'c~1~9', turn: 'running', ...more })

/** What the page before the first one holds, once it is there. */
let older: ChatEntry[] | null = null
const show = async (entries: ChatEntry[], more: Partial<ChatPage> = {}) => {
  api.getChat.mockResolvedValueOnce(page(entries, more)).mockImplementation(async (_: string, at?: { before?: string }) => {
    if (at?.before && !older) throw new Error('not yet')
    return page(at?.before ? (older ?? []) : [])
  })
  const view = render(<ChatView sessionId="s1" state="running" canWrite={false} onTerminal={() => {}} />)
  await act(() => vi.advanceTimersByTimeAsync(0))
  return view
}
const pass = (ms: number) => act(() => vi.advanceTimersByTimeAsync(ms))
const row = (name: RegExp) => screen.getByRole('button', { name })
const shown = (container: HTMLElement) => container.querySelectorAll('[data-line]').length

beforeEach(() => {
  older = null
  vi.useFakeTimers()
  vi.stubGlobal('ResizeObserver', class { observe() {} disconnect() {} })
  Object.values(api).forEach((f) => f.mockReset())
})
afterEach(() => {
  cleanup()
  vi.useRealTimers()
  vi.unstubAllGlobals()
})

describe('the files that a call changed', () => {
  it('shows without a tap, whichever tool it was, with the command one tap away', async () => {
    const { container } = await show([
      call({ target: "sed -i 's/a/b/' src/a.go" }, [{ path: 'src/a.go', added: 1, removed: 1, lines: 3, diff: '@@ -4,2 +4,2 @@\n same\n-old\n+new\n' }], { output: 'done' }),
      call({ target: 'go test' }),
    ])
    expect(row(/Edited 1 file, ran 1 command/)).toHaveAttribute('aria-expanded', 'false')
    expect(row(/src\/a\.go/)).toHaveTextContent(/Edit.*\+1−1/)
    expect(Array.from(container.querySelectorAll('[data-line]'), (l) => [l.getAttribute('data-line'), l.textContent])).toEqual([['4', ' same'], ['5', '−old'], ['5', '+new']])
    expect(screen.queryByText(/sed -i/)).toBeNull()
    expect(screen.queryByText('go test')).toBeNull()
    fireEvent.click(row(/Edited 1 file/))
    expect(screen.getByText(/sed -i/)).toBeInTheDocument()
    expect(screen.getByText('go test')).toBeInTheDocument()
    expect(shown(container)).toBe(3)
  })

  it('has an edit once, and an edit that failed only when asked', async () => {
    await show([call({ verb: 'edit', target: 'a.go' }, [added('', 1)]), call({ verb: 'edit', target: 'b.go' }, undefined, { status: 'failed', output: 'no such file' })])
    expect(screen.queryByText('b.go')).toBeNull()
    fireEvent.click(row(/^Edited/))
    expect(screen.getAllByText('a.go')).toHaveLength(1)
    expect(row(/b\.go/)).toHaveTextContent('failed')
  })

  it('counts an edit that failed or was declined as that, and shows nothing of it as done', async () => {
    const { container } = await show([
      call({ verb: 'edit', target: 'a.go' }, [added('', 1)]),
      call({ verb: 'edit', target: 'b.go' }, undefined, { status: 'failed', output: 'declined' }),
      call({ target: 'go test' }),
    ])
    expect(row(/^Edited 1 file, 1 edit failed, ran 1 command/)).toBeInTheDocument()
    expect(shown(container)).toBe(1)
    cleanup()
    await show(['b.go', 'b.go'].map((target) => call({ verb: 'edit', target }, undefined, { status: 'failed' })))
    expect(row(/^2 edits failed/)).toBeInTheDocument()
    expect(screen.queryByText(/Edited/)).toBeNull()
  })

  it('stays closed when the user closes it while it loads', async () => {
    const mine = call({}, [added('a.go', 400, 25)])
    const { container } = await show([mine])
    let loaded = (_: ChatEntry) => {}
    api.getChatEntry.mockReturnValueOnce(new Promise((done) => { loaded = done }))
    fireEvent.click(row(/^Show all 400 lines$/))
    expect(row(/^Loading/)).toHaveAttribute('aria-busy', 'true')
    fireEvent.click(row(/a\.go/))
    loaded({ ...mine, result: { ...mine.result, changes: [added('a.go', 400)] } } as ChatEntry)
    await pass(0)
    expect(row(/a\.go/)).toHaveAttribute('aria-expanded', 'false')
    expect(shown(container)).toBe(0)
    fireEvent.click(row(/a\.go/))
    expect(shown(container)).toBe(400)
    expect(api.getChatEntry).toHaveBeenCalledTimes(1)
  })

  it('shows the characters that nobody sees, in a path, its folders and the lines', async () => {
    const { container } = await show([call({ target: 'rm a\u202Eb' }, [{ path: 'src/a\u202Eog.exe', lines: 1, added: 1, diff: '@@ -0,0 +1 @@\n+if a\u2066\u200B {\tx // 👩\u200D💻 ❤\uFE0F\n' }])])
    expect(row(/exe/)).toHaveTextContent('src/a[U+202E]og.exe')
    expect(container.querySelector('[data-line]')?.textContent).toBe('+if a[U+2066][U+200B] {\tx // 👩\u200D💻 ❤\uFE0F')
    expect(row(/exe/).querySelector('code')).toHaveAttribute('dir', 'ltr')
    fireEvent.click(row(/^Edited/))
    expect(screen.getByText('rm a[U+202E]b')).toBeInTheDocument()
    expect(container.innerHTML).not.toMatch(/[\u202E\u2066\u200B]/)
  })

  it.each([
    ['+a\r\n+b\r\n', 'CRLF line ends'],
    ['-a\n+a\r\n', 'Line ends changed from LF to CRLF'],
    ['-a\r\n+a\n', 'Line ends changed from CRLF to LF'],
    ['-a\r\n-b\r\n+a\r\n+c\r\n', 'CRLF line ends'],
  ])('says once how the lines end when that is not as usual', async (diff, says) => {
    const { container } = await show([call({}, [{ path: 'a.bat', lines: 2, diff: `@@ -1,1 +1,1 @@\n${diff}` }])])
    expect(screen.getAllByText(says)).toHaveLength(1)
    expect(container.textContent).not.toMatch(/U\+000D/)
  })

  it.each(['-a\n+a\n+b\r\n+c\n', ' x\r\n-a\r\n+a\n'])('says nothing of line ends that are mixed', async (diff) => {
    await show([call({}, [{ path: 'a.bat', lines: 4, diff: `@@ -1,1 +1,1 @@\n${diff}` }])])
    expect(screen.queryByText(/line ends/i)).toBeNull()
  })

  it('shows an output as a terminal does, and copies it as it is', async () => {
    const write = vi.fn(async (_: string) => {})
    vi.stubGlobal('navigator', { ...navigator, clipboard: { writeText: write } })
    const output = '\u001B[32mok\u001B[0m\r\n1%\r2%'
    await show([call({ target: 'make' }, undefined, { output })])
    fireEvent.click(row(/^Ran 1 command/))
    fireEvent.click(row(/make/))
    expect(screen.getByLabelText('Output').textContent).toBe('ok\n2%')
    fireEvent.click(row(/^Copy this output/))
    await pass(0)
    expect(write).toHaveBeenCalledWith(output)
  })

  it('stays closed when the user closed it, also when its row was drawn anew', async () => {
    const mine = call({}, [added('a.go', 2)])
    const { container } = await show([mine], { older: 'c~1~5' })
    expect(shown(container)).toBe(2)
    fireEvent.click(row(/a\.go/))
    expect(shown(container)).toBe(0)
    older = [call({ target: 'older' })] // it joins the group, which is another one by that
    fireEvent.click(row(/^Load older messages$/))
    await pass(5000)
    expect(row(/ran 1 command/i)).toBeInTheDocument()
    expect(shown(container)).toBe(0)
  })

  it('opens the first few, and has the others as rows', async () => {
    const { container } = await show([call({}, [1, 2, 3, 4, 5].map((i) => added(`f${i}.go`, 2)), { more_changes: 7 })])
    expect(row(/Edited 12 files/)).toBeInTheDocument()
    expect(shown(container)).toBe(CHANGES_OPEN * 2)
    expect(row(/f5\.go/)).toHaveTextContent('+2−0')
    expect(screen.getByText('7 more files changed, without a diff')).toBeInTheDocument()
    fireEvent.click(row(/f5\.go/))
    expect(shown(container)).toBe(CHANGES_OPEN * 2 + 2)
  })

  it('counts the files whose diff the agent did not keep, and names them when asked', async () => {
    await show([call({}, [{ path: 'gone.go', kind: 'deleted' }, { path: 'x.go' }, { path: 'empty.go', kind: 'new' }])])
    expect(screen.getByText('3 files changed, without a diff')).toBeInTheDocument()
    fireEvent.click(row(/^Edited 3 files/))
    expect(screen.queryByText(/without a diff/)).toBeNull()
    expect(screen.queryByRole('button', { name: /gone\.go/ })).toBeNull()
    expect(screen.getByText('gone.go').closest('[data-entry]')).toHaveTextContent('Deletedgone.gono diff kept')
    expect(screen.getAllByText('no diff kept')).toHaveLength(2)
  })

  it.each([['phone', true], ['computer', false]] as const)('cuts a long one on a %s, and has all of it without asking again', async (device, matches) => {
    vi.stubGlobal('matchMedia', () => ({ matches, addEventListener() {}, removeEventListener() {} }))
    const { container } = await show([call({}, [added('a.go', 30)])])
    expect(shown(container)).toBe(CHANGE_LINES[device])
    fireEvent.click(row(/^Show all 30 lines$/))
    expect(shown(container)).toBe(30)
    expect(api.getChatEntry).not.toHaveBeenCalled()
    expect(screen.queryByRole('button', { name: /^Show all/ })).toBeNull()
  })

  it('loads the rest of one that the page has in part only when asked, and says when that fails', async () => {
    const mine = call({}, [added('a.go', 1), added('b.go', 400, 25)])
    const { container } = await show([mine])
    expect(shown(container)).toBe(1 + CHANGE_LINES.computer)
    expect(api.getChatEntry).not.toHaveBeenCalled()
    api.getChatEntry.mockRejectedValueOnce(new Error('The daemon is away'))
    fireEvent.click(row(/^Show all 400 lines$/))
    await pass(0)
    expect(screen.getByRole('alert')).toHaveTextContent('The daemon is away')
    api.getChatEntry.mockResolvedValueOnce({ ...mine, result: { ...mine.result, changes: [added('a.go', 1), added('b.go', 400)] } })
    fireEvent.click(row(/^Show all 400 lines$/))
    await pass(0)
    expect(api.getChatEntry).toHaveBeenLastCalledWith('s1', 'c~1', mine.id, undefined)
    expect(shown(container)).toBe(401)
    expect(screen.queryByRole('alert')).toBeNull()
  })

  it('loads a short one that did not fit into the page when it is opened', async () => {
    const mine = call({}, [added('a.go', 5, 0)])
    const { container } = await show([mine])
    expect(row(/a\.go/)).toHaveAttribute('aria-expanded', 'false')
    api.getChatEntry.mockResolvedValueOnce({ ...mine, result: { ...mine.result, changes: [added('a.go', 5)] } })
    fireEvent.click(row(/a\.go/))
    await pass(0)
    expect(shown(container)).toBe(5)
  })

  it('draws only so much of a huge one, and says so', async () => {
    const { container } = await show([call({}, [added('big.txt', 30_000)])])
    fireEvent.click(row(/^Show all 30,000 lines$/))
    expect(shown(container)).toBe(DIFF_LINES_SHOWN)
    expect(screen.getByText('28,000 more lines are too many to show here.')).toBeInTheDocument()
  })

  it('leaves what the agent says between the calls where it is', async () => {
    await show([call({}, [added('a.go', 1)]), text('Now the tests.'), call({ target: 'go test' })])
    const log = within(screen.getByRole('log'))
    // The one without words copies the message.
    expect(log.getAllByRole('button').map((b) => b.textContent)).toEqual([expect.stringMatching(/^Edited 1 file/), expect.stringContaining('a.go'), '', expect.stringMatching(/^Ran 1 command/)])
  })
})
