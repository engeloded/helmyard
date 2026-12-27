import { act, cleanup, fireEvent, render, screen, within } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { ChatEntry, ChatSubagent, RunningCommand } from '@/api/types'
import { ChatView } from '@/components/chat/ChatView'

const api = vi.hoisted(() => ({ getChat: vi.fn(), getChatEntry: vi.fn(), getChatPhoto: vi.fn(), getTerminalScreen: vi.fn(), getAgentScreen: vi.fn(), pressChatKey: vi.fn(), getChatPlan: vi.fn(), answerChatPlan: vi.fn(), getChatBeside: vi.fn(), getChatSubagents: vi.fn(), getChatRunning: vi.fn(),
  getChatCommands: vi.fn(), askChatAgent: vi.fn(), getChatResult: vi.fn(), forgetChatResult: vi.fn(async () => {}), sendChatMessage: vi.fn(), getChatMessage: vi.fn(), uploadChatPhoto: vi.fn(), getUploadedChatPhoto: vi.fn() }))
vi.mock('@/api/client', () => api)

const AT = '2026-01-01T12:00:00Z'
const said: ChatEntry[] = [{ id: '10.0', kind: 'user', at: AT, text: 'Run it' }, { id: '20.0', kind: 'text', at: AT, text: 'It runs' }]
const DEV: RunningCommand = { id: 'b1', command: 'npm run dev', started_at: AT }
const TESTS: RunningCommand = { id: 'b2', command: 'go', name_only: true, started_at: AT, by_subagent: true, output_with: 'Codex' }
const AGENT: ChatSubagent = { id: 'a1', call: 'c1', title: 'Look', state: 'running', started_at: AT }

let session = 0
const pass = (ms: number) => act(() => vi.advanceTimersByTimeAsync(ms))
const show = async (props: Partial<Parameters<typeof ChatView>[0]> = {}) => {
  render(<ChatView state="running" canWrite onTerminal={vi.fn()} sessionId={`r${++session}`} {...props} />)
  await pass(0)
}
const button = () => screen.queryByRole('button', { name: /^\d running commands?$/ })
const list = () => screen.queryByRole('region', { name: 'Running commands' })
const press = async (what: HTMLElement) => {
  fireEvent.click(what)
  await pass(0)
}
const rows = () => within(list()!).getAllByRole('listitem').map((row) => row.textContent)

beforeEach(() => {
  vi.useFakeTimers({ now: Date.parse('2026-01-01T12:01:00Z') })
  vi.stubGlobal('ResizeObserver', class { observe() {} disconnect() {} })
  Object.values(api).forEach((f) => f.mockReset())
  api.getChat.mockImplementation(async (_, cursor) => ({ conversation: 'c~1', entries: cursor ? [] : said, newer: 'c~1~99', turn: cursor ? undefined : 'ended' }))
  api.getChatCommands.mockResolvedValue([])
  api.getAgentScreen.mockResolvedValue({ hold: '', text: '', reading: '', answered: false })
  api.getChatBeside.mockResolvedValue({ version: '' })
  api.getChatSubagents.mockResolvedValue([])
  api.getChatRunning.mockImplementation(async (_, withOutput) => [withOutput ? { ...DEV, output: '\x1b[32mready\x1b[0m' } : DEV, TESTS])
})
afterEach(() => {
  cleanup()
  localStorage.clear()
  vi.restoreAllMocks()
  vi.useRealTimers()
  vi.unstubAllGlobals()
})

describe('the commands that an agent has left running', () => {
  it('have a button only while there are some', async () => {
    api.getChatRunning.mockResolvedValue([])
    await show()
    expect(button()).toBeNull()
    api.getChatRunning.mockResolvedValue([DEV])
    await pass(3000)
    expect(button()).toHaveTextContent('1 running')
    expect(button()).toHaveAccessibleName('1 running command')
    api.getChatRunning.mockResolvedValue([])
    await pass(3000)
    expect(button()).toBeNull()
  })

  it('are listed with their start and the end of their output, which is asked for only then', async () => {
    await show()
    expect(api.getChatRunning).toHaveBeenLastCalledWith(expect.any(String), false)
    await press(button()!)
    expect(api.getChatRunning).toHaveBeenLastCalledWith(expect.any(String), true)
    expect(rows()).toEqual([expect.stringMatching(/^npm run devSince .+1m 00sready$/), expect.stringMatching(/^go …Its full command isn’t known\.Since .+By a subagentCodex shows its output when the command ends\.$/)])
    // One can be the user's own.
    expect(screen.queryByText(/\bagent\b/i)).toBeNull()
    expect(within(list()!).queryByRole('button')).toBeNull()
    await press(button()!)
    expect(list()).toBeNull()
    expect(api.getChatRunning).toHaveBeenLastCalledWith(expect.any(String), false)
  })

  it('say when there is nothing to show of the output', async () => {
    api.getChatRunning.mockResolvedValue([DEV, { ...DEV, id: 'b3', not_text: true }])
    await show()
    await press(button()!)
    expect(rows()).toEqual([expect.stringContaining('No output yet.'), expect.stringContaining('Its output is no text.')])
  })

  it('show only the last lines, and a huge one in part', async () => {
    const output = [...Array.from({ length: 20 }, (_, i) => `line ${i}`), 'z'.repeat(2000)].join('\n')
    api.getChatRunning.mockResolvedValue([{ ...DEV, output }])
    await show()
    await press(button()!)
    const lines = list()!.querySelector('pre')!.textContent!.split('\n')
    expect(lines).toHaveLength(8)
    expect(lines[0]).toBe('line 13')
    expect(lines[7]).toBe(`${'z'.repeat(300)}…`)
  })

  it('close the list with the last one, and it does not come back by itself', async () => {
    await show()
    button()!.focus()
    await press(button()!)
    api.getChatRunning.mockResolvedValue([])
    await pass(3000)
    expect(list()).toBeNull()
    expect(screen.getByRole('log')).toHaveFocus()
    api.getChatRunning.mockResolvedValue([DEV])
    await pass(3000)
    expect(button()).toHaveAttribute('aria-expanded', 'false')
    expect(list()).toBeNull()
  })

  it('share the room with the subagents, and close with Escape', async () => {
    api.getChatSubagents.mockResolvedValue([AGENT])
    await show()
    await press(button()!)
    await press(screen.getByRole('button', { name: '1 agent' }))
    expect(list()).toBeNull()
    expect(screen.getByRole('region', { name: 'Agents' })).toBeInTheDocument()
    button()!.focus()
    await press(button()!)
    expect(screen.queryByRole('region', { name: 'Agents' })).toBeNull()
    within(list()!).getByRole('list').focus()
    fireEvent.keyDown(within(list()!).getByRole('list'), { key: 'Escape' })
    expect(list()).toBeNull()
    expect(button()).toHaveFocus()
  })

  it('are not asked for when the session does not run, or nobody looks', async () => {
    await show({ state: 'dead' })
    await pass(6000)
    expect(api.getChatRunning).not.toHaveBeenCalled()
    cleanup()
    vi.spyOn(document, 'visibilityState', 'get').mockReturnValue('hidden')
    await show()
    await pass(6000)
    expect(api.getChatRunning).not.toHaveBeenCalled()
  })
})
