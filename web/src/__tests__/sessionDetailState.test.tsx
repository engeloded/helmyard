import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { act, cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { Outlet, RouterProvider, createMemoryHistory, createRootRoute, createRoute, createRouter } from '@tanstack/react-router'
import type { ReactNode } from 'react'
import { APIError, type Snapshot, type Session } from '../api/types'

let mockSession: Session
let mockAround: 'page' | 'name' | 'nothing' = 'page'
let mockSnapshot: Snapshot | null = null
const mockWires = new Set<string[]>()
/** Every component that reads the shell now. */
const mockReaders = new Set<() => void>()
const mockShellChanged = () => mockReaders.forEach((changed) => changed())
let mockCheck: () => Promise<void>
let mockRead: (id: string) => Promise<Session>
const mockToast = vi.fn()
let mockChat: () => Promise<unknown>

vi.mock('../components/advanced/WebTerminal', () => ({
  WebTerminal: ({ subprotocols, onNoTerminal, touchControl }: { subprotocols: string[]; onNoTerminal: () => void; touchControl?: ReactNode }) => {
    mockWires.add(subprotocols)
    return <><button onClick={onNoTerminal}>live terminal</button><div data-testid="keys">{touchControl}</div></>
  },
}))
vi.mock('../components/chat/ChatView', () => ({
  ChatView: ({ onTerminal, canWrite, wait }: { onTerminal: () => void; canWrite: boolean; wait?: { prompt?: string } }) => (
    <div>
      the chat {wait?.prompt}{canWrite ? 'can write' : 'only reads'}
      <button onClick={onTerminal}>to terminal</button>
    </div>
  ),
}))
vi.mock('../api/client', () => ({
  listMessages: async () => [],
  getChat: () => mockChat(),
  getSession: (id: string) => mockRead(id),
  checkTerminal: () => mockCheck(),
  terminalSubprotocol: 'terminal',
  terminalUrl: (id: string) => `ws://localhost:7171/sessions/${id}/terminal`,
}))
vi.mock('../routes/shellContext', async () => {
  const { useEffect, useReducer } = await import('react')
  return {
    useShell: () => {
      const changed = useReducer((n: number) => n + 1, 0)[1]
      useEffect(() => {
        mockReaders.add(changed)
        return () => void mockReaders.delete(changed)
      }, [changed])
      return { snapshot: mockSnapshot, toast: mockToast, aroundTerminal: mockAround }
    },
  }
})

import { SessionDetailPage } from '../routes/pages/SessionDetailPage'

const noConversation = () => new APIError('Not started yet.', 409, { reason: 'no_conversation' })
const makeSession = (more: Partial<Session> = {}): Session => ({
  id: 's1', name: 's1', agent: 'claude', harness: 'claude', model: '', permission_mode: 'yolo', cwd: '/home/u/s1',
  tmux_session: 'sessionbay-s1', attach_command: '', session_id: 'sid-s1', state: 'running', agent_exited: false,
  resumable: false, group_key: 'folder:/home/u/s1', created_at: '2026-06-27T12:00:00Z', updated_at: '2026-06-27T12:30:00Z', ...more,
})

const snapshot = (updated_at: string, more: Partial<Snapshot> = {}): Snapshot => ({
  sessions: [], needs_you: [], groups: [], progress: [], recovery_count: 0, unparseable_count: 0, updated_at, ...more,
})

const waitFor1 = (ledger_id: string) => ({
  key: ledger_id, name: ledger_id, ledger_id, session_id: 'sid-s1', cwd: '/w', asks: 'question' as const, message: '', since: '', outside: false,
})

function renderDetail(at = '/sessions/s1') {
  const root = createRootRoute({ component: () => <Outlet /> })
  const detail = createRoute({ getParentRoute: () => root, path: '/sessions/$sessionId', component: SessionDetailPage })
  const router = createRouter({
    routeTree: root.addChildren([detail]),
    history: createMemoryHistory({ initialEntries: [at] }),
  })
  return { ...render(<RouterProvider router={router} />), router }
}

describe('SessionDetailPage — state and actions', () => {
  beforeEach(() => {
    mockSnapshot = null
    // Most of these are about the page beside its terminal, which this browser chose for s1.
    localStorage.setItem('sessionbay-session-views', '[["s1","terminal"]]')
    mockAround = 'page'
    mockChat = () => Promise.reject(noConversation())
    mockRead = () => Promise.resolve(mockSession)
    mockCheck = () => Promise.reject(new Error('no terminal'))
  })
  afterEach(() => {
    cleanup()
    localStorage.clear()
  })

  it('says that it needs you only for its own wait', async () => {
    mockSnapshot = snapshot('', { needs_you: [waitFor1('s2')] })
    mockSession = makeSession({ state: 'dead' })
    const { unmount } = renderDetail()
    expect(await screen.findByText('ended')).toBeInTheDocument()
    expect(screen.queryByText('needs you')).not.toBeInTheDocument()
    unmount()
    mockSnapshot = snapshot('', { needs_you: [waitFor1('s1')] })
    mockSession = makeSession()
    renderDetail()
    expect(await screen.findByText('needs you')).toBeInTheDocument()
  })

  it('keeps the actions in view and the metadata in a closed fold beside them', async () => {
    mockSession = makeSession({ parent_id: 'p1', resumable: true })
    renderDetail()
    const fold = await screen.findByRole('button', { name: 'Details: claude, Bypass permissions' })
    expect(fold).toHaveAttribute('aria-expanded', 'false')
    expect(screen.getByRole('button', { name: 'Resume' })).toBeInTheDocument()
    expect(screen.queryByText('/home/u/s1')).not.toBeInTheDocument()
    fireEvent.click(fold)
    expect(screen.getByRole('link', { name: 'its parent session' })).toHaveAttribute('href', '/sessions/p1')
  })

  it.each(['page', 'name'] as const)('opens a conversation as Chat, and remembers that the user wants Terminal (%s)', async (around) => {
    localStorage.clear()
    mockAround = around
    mockChat = () => Promise.resolve({})
    mockSession = makeSession()
    const first = renderDetail()
    expect(await screen.findByText(/the chat.*can write/)).toBeInTheDocument()
    expect(screen.queryByText('live terminal')).not.toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Chat' })).toHaveAttribute('aria-pressed', 'true')
    fireEvent.click(screen.getByRole('button', { name: 'Session actions' }))
    expect(await screen.findByRole('dialog')).toBeInTheDocument()
    first.unmount()
    const second = renderDetail()
    fireEvent.click(await screen.findByRole('button', { name: 'Terminal' }))
    expect(screen.getByText('live terminal')).toBeInTheDocument()
    second.unmount()
    renderDetail()
    expect(await screen.findByText('live terminal')).toBeInTheDocument()
    expect(screen.queryByText(/the chat/)).not.toBeInTheDocument()
  })

  it('opens Chat from an alert, whatever was chosen, and leaves the choice as it is', async () => {
    localStorage.setItem('sessionbay-session-views', '[["s1","terminal"]]')
    mockChat = () => Promise.resolve({})
    mockSession = makeSession()
    const { router } = renderDetail('/sessions/s1?view=chat')
    expect(await screen.findByText(/the chat/)).toBeInTheDocument()
    expect(router.state.location.search).toEqual({})
    fireEvent.click(screen.getByRole('button', { name: 'to terminal' }))
    expect(screen.getByText('live terminal')).toBeInTheDocument()
    // The next alert, with the page still open.
    await act(async () => router.history.push('/sessions/s1?view=chat'))
    expect(await screen.findByText(/the chat/)).toBeInTheDocument()
    expect(localStorage.getItem('sessionbay-session-views')).toBe('[["s1","terminal"]]')
  })

  it('opens as Chat from the start, also without a conversation', async () => {
    localStorage.clear()
    mockSession = makeSession({ state: 'pending' })
    renderDetail()
    expect(await screen.findByText(/the chat/)).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Chat' })).toHaveAttribute('aria-pressed', 'true')
    expect(screen.queryByText('live terminal')).not.toBeInTheDocument()
  })

  it('names the page after the session', async () => {
    mockSession = makeSession({ name: 'my session' })
    renderDetail()
    await waitFor(() => expect(document.title).toBe('my session · SessionBay'))
  })

  it.each([
    [{ state: 'dead' as const, resumable: true }, 'This session has ended. Resume it to continue the conversation.'],
    [{ state: 'dead' as const }, 'This session has ended.'],
    [{ state: 'pending' as const }, 'The session is starting.'],
    [{ state: 'stopping' as const }, 'The session is stopping.'],
  ])('says why there is no terminal: %j', async (state, reason) => {
    mockSession = makeSession(state)
    renderDetail()
    expect(await screen.findByText(reason)).toBeInTheDocument()
  })

  it('reads its row again when the daemon has no terminal, and keeps a terminal that may come back', async () => {
    mockSession = makeSession()
    renderDetail()
    const terminal = await screen.findByRole('button', { name: 'live terminal' })
    mockSession = makeSession({ updated_at: '2026-06-27T13:00:00Z' }) // It was resumed meanwhile.
    await act(async () => fireEvent.click(terminal))
    expect(screen.getByRole('button', { name: 'live terminal' })).toBe(terminal)
    mockSession = makeSession({ state: 'dead' })
    await act(async () => fireEvent.click(terminal))
    expect(await screen.findByText('No attachable terminal')).toBeInTheDocument()
  })

  it('gives a live terminal the page on a phone, with the name above it and the actions among its keys', async () => {
    mockAround = 'name'
    mockRead = (id) => Promise.resolve(makeSession({ id, name: 'my agent' }))
    renderDetail()
    const open = await screen.findByRole('button', { name: 'Session actions' })
    expect(screen.getByRole('heading', { level: 1, name: 'my agent' })).toBeVisible()
    expect(screen.getByTestId('keys')).toContainElement(open)
    expect(screen.queryByRole('button', { name: 'End session' })).not.toBeInTheDocument()
    fireEvent.click(open)
    expect(await screen.findByRole('button', { name: 'End session' })).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Overview' })).toBeInTheDocument()
  })

  it('shows how the session stands in the header of the chat on a phone', async () => {
    mockAround = 'name'
    localStorage.setItem('sessionbay-session-views', '[["s1","chat"]]')
    mockChat = () => Promise.resolve({})
    mockSession = makeSession()
    mockSnapshot = { sessions: [{ ...makeSession(), activity: 'working' }], groups: [], needs_you: [] } as unknown as Snapshot
    renderDetail()
    await screen.findByText(/the chat/)
    const header = document.querySelector<HTMLElement>('[data-chat-header]')!
    expect(within(header).getByTitle('running')).toBeInTheDocument()
    // The dot is not part of the session's name.
    expect(within(header).getByRole('heading', { level: 1 })).not.toHaveTextContent('running')
  })

  it('colours the running badge as what the agent does, not as a good outcome', async () => {
    mockSession = makeSession()
    mockSnapshot = { sessions: [{ ...makeSession(), activity: 'working' }], groups: [], needs_you: [] } as unknown as Snapshot
    renderDetail()
    const badge = await screen.findByText('running')
    expect(badge).toHaveClass('bg-telemetry-soft', 'text-telemetry')
    expect(badge).not.toHaveClass('text-success')
  })

  it('keeps the name for a screen reader where there is no room for it', async () => {
    mockAround = 'nothing'
    mockSession = makeSession()
    renderDetail()
    const open = await screen.findByRole('button', { name: 'Session actions' })
    expect(screen.getByTestId('keys')).toContainElement(open)
    expect(screen.getByRole('heading', { level: 1 }).closest('.sr-only')).not.toBeNull()
  })

  it.each(['Chat', 'Terminal'])('closes the sheet when %s is chosen in it, and the focus goes to its button', async (view) => {
    mockAround = 'nothing'
    localStorage.setItem('homeos-dev-session-views', '[["s1","terminal"]]')
    mockChat = () => Promise.resolve({})
    mockSession = makeSession()
    renderDetail()
    fireEvent.click(await screen.findByRole('button', { name: 'Session actions' }))
    const sheet = await screen.findByRole('dialog', { name: 'Session actions' })
    fireEvent.click(await within(sheet).findByRole('button', { name: view }))
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
    expect(screen.getByText(view === 'Chat' ? /the chat/ : 'live terminal')).toBeInTheDocument()
    await waitFor(() => expect(screen.getByRole('button', { name: 'Session actions' })).toHaveFocus())
  })

  it('keeps the whole page around a session without a terminal, on a phone too', async () => {
    mockAround = 'name'
    mockSession = makeSession({ state: 'dead' })
    renderDetail()
    expect(await screen.findByRole('button', { name: 'Delete' })).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Session actions' })).not.toBeInTheDocument()
  })

  it('re-reads its row when the live view changes, without reconnecting the terminal', async () => {
    const view = (agent_exited: boolean) => snapshot(String(agent_exited), { sessions: [makeSession({ agent_exited })] })
    const read = vi.fn(() => Promise.resolve(makeSession()))
    mockRead = read
    mockSnapshot = view(false)
    mockWires.clear()
    renderDetail()
    expect(await screen.findByRole('button', { name: 'live terminal' })).toBeInTheDocument()
    await act(async () => {})
    expect(read).toHaveBeenCalledTimes(1)
    mockSnapshot = view(true)
    await act(async () => mockShellChanged())
    await waitFor(() => expect(read).toHaveBeenCalledTimes(2))
    await act(async () => {})
    expect(mockWires.size).toBe(1)
  })

  // The agent can be renamed, which renames the session.
  it('follows a new name in the live view, and leaves an open editor as the user has it', async () => {
    const view = (label: string) => snapshot(label, { sessions: [makeSession({ label })] })
    let label = 'old label'
    mockRead = async () => makeSession({ label })
    mockSnapshot = view(label)
    renderDetail()
    const header = () => screen.getByTitle(/^Click to edit label/)
    await waitFor(() => expect(header()).toHaveTextContent('old label'))
    const renamed = async (to: string) => {
      label = to
      mockSnapshot = view(to)
      await act(async () => mockShellChanged())
    }
    await renamed('renamed in the agent')
    await waitFor(() => expect(header()).toHaveTextContent('renamed in the agent'))

    fireEvent.click(header())
    fireEvent.change(screen.getByLabelText('Edit session label'), { target: { value: 'half typ' } })
    await renamed('renamed again')
    await act(async () => {})
    expect(screen.getByLabelText('Edit session label')).toHaveValue('half typ')
  })

  it('re-reads its row when the first live view is ahead of it already', async () => {
    let reads = 0
    mockRead = async () => makeSession({ agent_exited: ++reads > 1 })
    mockSnapshot = null
    renderDetail()
    await screen.findByText('live terminal')
    expect(reads).toBe(1)
    mockSnapshot = snapshot('1', { sessions: [makeSession({ agent_exited: true })] })
    act(mockShellChanged)
    await waitFor(() => expect(reads).toBe(2))
    expect((await screen.findAllByText('agent ended')).length).toBeGreaterThan(0)
    expect(reads).toBe(2)
  })

  it('follows a stopping session until it has ended, over a failed read', async () => {
    mockSnapshot = snapshot('1')
    mockSession = makeSession({ state: 'stopping' })
    renderDetail()
    expect(await screen.findByText('The session is stopping.')).toBeInTheDocument()
    const nextSnapshot = (updatedAt: string) => {
      mockSnapshot = snapshot(updatedAt)
      act(() => mockShellChanged())
    }
    mockRead = () => Promise.reject(new Error('daemon is restarting'))
    nextSnapshot('2')
    expect(await screen.findByText('daemon is restarting')).toBeInTheDocument()
    expect(screen.getByText('The session is stopping.')).toBeInTheDocument()
    mockRead = () => Promise.resolve(makeSession({ state: 'dead' }))
    nextSnapshot('3')
    expect(await screen.findByText(/^This session has ended/)).toBeInTheDocument()
    expect(screen.queryByText('daemon is restarting')).not.toBeInTheDocument()
  })

  it('shows the terminal of a session that was resumed elsewhere, and asks for it only while the page is visible', async () => {
    const nextSnapshot = async (updated_at: string) => {
      mockSnapshot = snapshot(updated_at)
      await act(async () => mockShellChanged())
    }
    const check = vi.fn(() => Promise.reject(new Error('no terminal')))
    mockCheck = check
    const read = vi.fn(() => Promise.resolve(mockSession))
    mockRead = read
    mockSession = makeSession({ state: 'dead' })
    renderDetail()
    expect(await screen.findByText('No attachable terminal')).toBeInTheDocument()
    await nextSnapshot('1')
    const asked = check.mock.calls.length
    expect(asked).toBeGreaterThan(0)
    expect(read).toHaveBeenCalledTimes(1)

    mockSession = makeSession()
    mockCheck = () => Promise.resolve()
    const hidden = vi.spyOn(document, 'hidden', 'get').mockReturnValue(true)
    await nextSnapshot('2')
    expect(read).toHaveBeenCalledTimes(1)
    hidden.mockRestore()
    await nextSnapshot('3')
    expect(await screen.findByRole('button', { name: 'live terminal' })).toBeInTheDocument()
    expect(read).toHaveBeenCalledTimes(2)
  })

  it('shows the pencil without a hover on a touch screen, and names the button', async () => {
    const show = async () => {
      mockSession = makeSession({ name: 'raw' })
      const { unmount } = renderDetail()
      const button = await screen.findByRole('button', { name: 'Rename session raw' })
      const hidden = button.querySelector('svg')!.classList.contains('opacity-0')
      unmount()
      return hidden
    }
    expect(await show()).toBe(true)
    vi.stubGlobal('matchMedia', (media: string) => ({ matches: media === '(pointer: coarse)', media, addEventListener: () => {}, removeEventListener: () => {} }))
    expect(await show()).toBe(false)
    vi.unstubAllGlobals()
  })
})
