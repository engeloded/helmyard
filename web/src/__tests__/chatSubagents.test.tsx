import { act, cleanup, fireEvent, render, screen, within } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { APIError, type ChatEntry, type ChatSubagent } from '@/api/types'
import { ChatView } from '@/components/chat/ChatView'

const api = vi.hoisted(() => ({ getChat: vi.fn(), getChatEntry: vi.fn(), getChatPhoto: vi.fn(), getTerminalScreen: vi.fn(), getAgentScreen: vi.fn(), pressChatKey: vi.fn(), getChatPlan: vi.fn(), answerChatPlan: vi.fn(), getChatBeside: vi.fn(), getChatSubagents: vi.fn(),
  getChatCommands: vi.fn(), askChatAgent: vi.fn(), getChatResult: vi.fn(), forgetChatResult: vi.fn(async () => {}), sendChatMessage: vi.fn(), getChatMessage: vi.fn(), uploadChatPhoto: vi.fn(), getUploadedChatPhoto: vi.fn() }))
vi.mock('@/api/client', () => api)

const AT = '2026-01-01T12:00:00Z'
const go: ChatEntry = { id: '10.0', kind: 'user', at: AT, text: 'Look at it' }
const calls: ChatEntry[] = [
  { id: '20.0', kind: 'tool', at: AT, tool: { id: 'old', verb: 'agent', target: 'Read the docs' }, result: { for: 'old', task: 'a0', status: 'done' } },
  { id: '30.0', kind: 'user', at: AT, text: 'And the tests' },
  { id: '40.0', kind: 'tool', at: AT, tool: { id: 'call1', verb: 'agent', target: 'Run the tests' } },
]
const RUNS: ChatSubagent = { id: 'a1', call: 'call1', title: 'Run the tests', state: 'running', started_at: AT }
const NESTED: ChatSubagent = { id: 'a2', call: 'call2', title: 'Find the test', state: 'done', depth: 1, started_at: AT, ended_at: '2026-01-01T12:00:05Z' }

let main: ChatEntry[]
let child: ChatEntry[]
let session = 0
const pass = (ms: number) => act(() => vi.advanceTimersByTimeAsync(ms))
const base = { state: 'running' as const, canWrite: true, onTerminal: vi.fn() }
const show = async (props: Partial<Parameters<typeof ChatView>[0]> = {}) => {
  const all = { ...base, sessionId: `g${++session}`, ...props }
  const view = render(<ChatView {...all} />)
  await pass(0)
  return { update: (more: Partial<Parameters<typeof ChatView>[0]>) => view.rerender(<ChatView {...all} {...more} />) }
}
const click = async (el: HTMLElement) => {
  fireEvent.click(el)
  await pass(0)
}
const listButton = () => screen.queryByRole('button', { name: /^\d agents?$/ })
const openList = async () => {
  await click(listButton()!)
  return within(screen.getByRole('region', { name: 'Agents' }))
}
const openTests = async () => click((await openList()).getByRole('button', { name: /Run the tests/ }))
const back = () => screen.getByRole('button', { name: 'Main agent' })

beforeEach(() => {
  vi.useFakeTimers({ now: Date.parse('2026-01-01T12:01:00Z') })
  vi.stubGlobal('ResizeObserver', class { observe() {} disconnect() {} })
  Object.values(api).forEach((f) => f.mockReset())
  main = [go, ...calls]
  child = [{ id: '5.0', kind: 'user', at: AT, text: 'Run them all' }, { id: '6.0', kind: 'text', at: AT, text: 'They run' }]
  api.getChat.mockImplementation(async (_, cursor, _queue, agent) => {
    const name = agent ? `${agent}~1` : 'c~1'
    return { conversation: name, entries: cursor ? [] : agent ? child : main, newer: `${name}~99`, turn: cursor ? undefined : 'running' }
  })
  api.getChatCommands.mockResolvedValue([])
  api.getAgentScreen.mockResolvedValue({ hold: '', text: '', reading: '', answered: false })
  api.getChatBeside.mockResolvedValue({ version: '' })
  api.getChatSubagents.mockResolvedValue([RUNS, NESTED])
})
afterEach(() => {
  cleanup()
  localStorage.clear()
  vi.restoreAllMocks()
  vi.useRealTimers()
  vi.unstubAllGlobals()
})

describe('the subagents of a session', () => {
  it('have a button only when there are some', async () => {
    api.getChatSubagents.mockResolvedValue([])
    await show()
    expect(listButton()).toBeNull()
    api.getChatSubagents.mockResolvedValue([RUNS, NESTED])
    await pass(3000)
    expect(listButton()).toHaveTextContent('1 agent')
    api.getChatSubagents.mockResolvedValue([{ ...RUNS, state: 'done' }, NESTED])
    await pass(3000)
    expect(listButton()).toHaveTextContent('2 agents')
  })

  it('are listed with their state, below the main agent', async () => {
    await show()
    const list = await openList()
    expect(list.getAllByRole('button').map((b) => b.textContent)).toEqual(['Main agent', 'Run the testsWorking 1m 00s', 'Find the testDone 5s'])
    expect(list.getByRole('button', { name: 'Main agent' })).toHaveAttribute('aria-current', 'true')
  })

  it('cannot be opened before their conversation begins', async () => {
    api.getChatSubagents.mockResolvedValue([{ ...RUNS, id: undefined }])
    await show()
    expect((await openList()).getByRole('button', { name: /Run the tests/ })).toBeDisabled()
  })

  it('open to read along, with nothing to write', async () => {
    await show()
    await openTests()
    expect(screen.getByText('They run')).toBeInTheDocument()
    expect(screen.getByText('You can read along here. Messages go to the main agent.')).toBeInTheDocument()
    expect(screen.getByText('Look at it').closest('[inert]')).not.toBeNull()
    expect(document.querySelectorAll('textarea')).toHaveLength(1)
    expect(document.querySelector('textarea')!.closest('[inert]')).not.toBeNull()
    expect(back()).toHaveFocus()
    await click(back())
    expect(screen.queryByText('They run')).toBeNull()
    expect(screen.getByText('Look at it').closest('[inert]')).toBeNull()
  })

  it('open from their line in the conversation, also an old one', async () => {
    await show()
    const groups = screen.getAllByRole('button', { name: /Started 1 agent/ })
    await click(groups[0])
    await click(screen.getByRole('button', { name: /Read the docs/ }))
    expect(screen.getByRole('heading', { name: 'Read the docs' })).toBeInTheDocument()
    expect(api.getChat).toHaveBeenLastCalledWith(expect.any(String), undefined, false, 'a0')
    await click(back())
    await click(groups[1])
    await click(screen.getByRole('button', { name: /Run the tests/ }))
    expect(api.getChat).toHaveBeenLastCalledWith(expect.any(String), undefined, false, 'a1')
  })

  it('stop counting when the open one leaves the list, and go on when it is back', async () => {
    await show()
    await openTests()
    api.getChatSubagents.mockResolvedValue([])
    await pass(3000)
    expect(screen.queryByText(/^Working/, { selector: '[data-chat]:not([inert]) *' })).toBeNull()
    expect(screen.getByText('Ended')).toBeInTheDocument()
    await pass(60_000)
    expect(screen.getByText('Ended')).toBeInTheDocument()
    api.getChatSubagents.mockResolvedValue([RUNS])
    await pass(3000)
    expect(screen.queryByText('Ended')).toBeNull()
  })

  it('keep how the open one ended', async () => {
    await show()
    await openTests()
    api.getChatSubagents.mockResolvedValue([{ ...RUNS, state: 'failed', ended_at: '2026-01-01T12:01:01Z' }])
    await pass(3000)
    api.getChatSubagents.mockResolvedValue([])
    await pass(3000)
    expect(screen.getByText('Failed or stopped 1m 01s')).toBeInTheDocument()
  })

  it('lead to one another and to the main agent', async () => {
    await show()
    await openTests()
    await click(screen.getAllByRole('button', { name: /^1 agent$/ }).find((b) => !b.closest('[inert]'))!)
    const list = within(screen.getByRole('region', { name: 'Agents' }))
    expect(list.getByRole('button', { name: /Run the tests/ })).toHaveAttribute('aria-current', 'true')
    await click(list.getByRole('button', { name: /Find the test/ }))
    expect(screen.getByRole('heading', { name: 'Find the test' })).toBeInTheDocument()
    await click(back())
    expect(screen.queryByRole('heading', { name: 'Find the test' })).toBeNull()
  })

  it('say when the main agent needs the user', async () => {
    const { update } = await show()
    await openTests()
    expect(screen.queryByText('The main agent needs you')).toBeNull()
    update({ wait: { key: 'k', name: 'n', message: '', since: AT, asks: 'dialog' } as Parameters<typeof ChatView>[0]['wait'] })
    await pass(0)
    await click(screen.getByRole('button', { name: 'Answer' }))
    expect(screen.queryByText('The main agent needs you')).toBeNull()
  })

  it('say when their task is not known', async () => {
    child = [{ id: '6.0', kind: 'text', at: AT, text: 'They run' }]
    await show()
    await openTests()
    expect(screen.getByText('What it was asked to do is not in its conversation.')).toBeInTheDocument()
  })

  it('close when the session goes on in another conversation', async () => {
    await show()
    await openTests()
    api.getChat.mockImplementation(async (_, cursor, _queue, agent) => {
      if (!agent && cursor) throw new APIError('It goes on elsewhere', 409, { reason: 'start_again' })
      return agent ? { conversation: 'a1~1', entries: [], newer: 'a1~1~99' } : { conversation: 'd~1', entries: [go], newer: 'd~1~99' }
    })
    await pass(1100)
    expect(screen.queryByText('You can read along here. Messages go to the main agent.')).toBeNull()
  })
})
