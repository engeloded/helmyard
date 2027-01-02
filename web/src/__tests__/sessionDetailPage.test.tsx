import { onBack } from '../lib/networkBack'
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { act, screen, waitFor, fireEvent } from '@testing-library/react'
import { APIError } from '../api/types'
import { keepSession, killSession } from '../api/client'
import { make, openDetails, renderDetail, resetWorld, world } from './detailHarness'
import { snapshotOf } from './homeWorld'

const renameMock = vi.fn()

vi.mock('../components/advanced/WebTerminal', () => ({
  WebTerminal: (props: { connectUrl: string; subprotocols?: string[] }) => {
    world.wire = props
    return <div data-testid="stub-web-terminal">terminal</div>
  },
}))
vi.mock('../api/client', () => ({
  listMessages: async () => [],
  getEditorFolder: () => (world.editorFolder ? Promise.resolve({ folder: world.editorFolder, chosen: false, worktrees: [] }) : Promise.reject(new APIError('not asked', 404))),
  getChat: () => Promise.reject(new APIError('Not started yet.', 409, { reason: 'no_conversation' })),
  getSession: (id: string) => {
    world.reads += 1
    return world.read ? world.read(id) : Promise.resolve(world.session)
  },
  terminalSubprotocol: 'terminal',
  terminalUrl: (id: string) => `ws://localhost:7171/api/sessions/${id}/terminal`,
  // An ended session has none, else its page would read it again.
  checkTerminal: () => (world.session?.state === 'dead' ? Promise.reject(new APIError('No terminal.', 409)) : Promise.resolve()),
  resumeSession: vi.fn(async () => ({ session: { id: 's1' }, attach_command: 'tmux attach' })),
  killSession: vi.fn(async () => ({ session: { name: 's1', state: 'dead' }, outcome: 'completed' })),
  deleteSession: vi.fn(async () => ({ deleted: true, id: 's1' })),
  updateSessionLabel: (...args: unknown[]) => renameMock(...args),
  keepSession: vi.fn(),
}))
vi.mock('../routes/shellContext', () => ({
  useShell: () => ({ servers: world.servers, selfName: 'laptop', snapshot: world.snapshot, toast: world.toast, aroundTerminal: 'page', healthz: world.healthz }),
}))

beforeEach(() => {
  resetWorld()
  renameMock.mockReset()
})
afterEach(() => vi.clearAllMocks())

describe('SessionDetailPage', () => {
  it('shows the details of the session it reads by its id', async () => {
    world.session = make({ ticket_key: 'PROJ-1', recovery: 'ask' })
    renderDetail()
    await openDetails()
    for (const value of ['/home/u/s1', 'opus', 'PROJ-1', 'sessionbay-s1']) expect(screen.getByText(value)).toBeInTheDocument()
    expect(world.reads).toBe(1)
  })

  it('opens its folder in the editor only where VS Code is installed', async () => {
    world.session = make({ cwd: '/home/u/a b' })
    const first = renderDetail()
    await screen.findByRole('button', { name: 'End session' })
    expect(screen.queryByRole('link', { name: 'Open in editor' })).not.toBeInTheDocument()
    first.unmount()
    world.healthz = { status: 'ok', editor: { installed: true, running: true } }
    renderDetail()
    expect(await screen.findByRole('link', { name: 'Open in editor' })).toHaveAttribute('href', '/editor?folder=%2Fhome%2Fu%2Fa+b&session=s1')
  })

  it('names the folder that the editor opens where that is another one', async () => {
    world.session = make({ cwd: '/home/u/app' })
    world.healthz = { status: 'ok', editor: { installed: true, running: true } }
    world.editorFolder = '/home/u/feat-x'
    renderDetail()
    const link = await screen.findByRole('link', { name: 'Open in editor: feat-x' })
    expect(link).toHaveAttribute('href', '/editor?folder=%2Fhome%2Fu%2Ffeat-x&session=s1')
    expect(link).toHaveAttribute('title', 'Open /home/u/feat-x in VS Code')
  })

  it('names no id while it reads the session', async () => {
    world.read = () => new Promise(() => {})
    renderDetail()
    expect(await screen.findByRole('heading', { level: 1 })).toHaveTextContent(/^Session$/)
  })

  it('says beside the name of a terminal what its agent runs with, not its id', async () => {
    world.session = make({ effort: 'xhigh', name: 'refunds' })
    renderDetail()
    const title = await screen.findByRole('heading', { level: 1 })
    await waitFor(() => expect(title).toHaveTextContent('Claude · opus · extra high · Manual'))
    expect(title).not.toHaveTextContent('s1')
    expect(title.querySelector('[data-session-setup]')).not.toBeNull()
  })

  it("says how much of Codex's quota is used beside what its agent runs with", async () => {
    world.session = make({ harness: 'codex', agent: 'codex' })
    world.snapshot = { sessions: [{ ...world.session, quota: [{ window: 'weekly', used_percent: 61 }] }], needs_you: [], groups: [], progress: [], recovery_count: 0, unparseable_count: 0, updated_at: '' }
    renderDetail()
    expect(await screen.findByRole('heading', { level: 1 })).toHaveTextContent('Codex used: week 61%')
  })

  it('says that there is no such session', async () => {
    renderDetail()
    expect(await screen.findByText('Session not found. It may have been removed.')).toBeInTheDocument()
    expect(world.wire).toBeNull()
  })

  it('offers the tmux command and End session on a running session, and Resume once its agent has ended', async () => {
    world.session = make({ agent_exited: true, exit_code: 1, resumable: true })
    renderDetail()
    expect(await screen.findByRole('button', { name: 'tmux command' })).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'End session' })).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Resume' })).toBeInTheDocument()
    expect(screen.getByText('agent ended, status 1')).toBeInTheDocument()
    expect(screen.queryByText('running')).toBeNull()
  })

  it('lets a pending session be killed, the only way out of a stuck start', async () => {
    world.session = make({ state: 'pending' })
    renderDetail()
    expect(await screen.findByRole('button', { name: 'End session' })).toBeEnabled()
    expect(screen.queryByRole('button', { name: 'Resume' })).not.toBeInTheDocument()
    expect(await screen.findByText('The session is starting.')).toBeInTheDocument()
    expect(world.wire).toBeNull()
  })

  it('opens the terminal socket of a running session, with its protocol and no credential', async () => {
    world.session = make()
    renderDetail()
    await waitFor(() => expect(world.wire).not.toBeNull())
    expect(world.wire!.connectUrl).toBe('ws://localhost:7171/api/sessions/s1/terminal')
    expect(world.wire!.subprotocols).toEqual(['terminal'])
  })

  describe('lifecycle action refetch (F2\')', () => {
    it('refetches metadata after a successful Resume (refreshKey bump)', async () => {
      // F2' regression guard: ResumeDialog's onSuccess must bump refreshKey so
      // the metadata effect re-runs (the state Badge / runtime / timestamps go
      // stale otherwise — e.g. "dead" still showing after a resume).
      world.session = make({ state: 'dead', resumable: true })
      renderDetail()
      await waitFor(() => {
        expect(screen.getByTitle('Resume session')).toBeInTheDocument()
      })
      expect(world.reads).toBe(1)
      // Open the Resume dialog and confirm the mutation.
      fireEvent.click(screen.getByTitle('Resume session'))
      await waitFor(() => {
        expect(screen.getByRole('button', { name: 'Resume' })).toBeInTheDocument()
      })
      fireEvent.click(screen.getByRole('button', { name: 'Resume' }))
      // After the resume mutation resolves, onSuccess bumps refreshKey → the
      // metadata effect runs again.
      await waitFor(() => {
        expect(world.reads).toBe(2)
      })
    })

    it('opens the terminal after a successful Resume', async () => {
      world.session = make({ state: 'dead', resumable: true })
      renderDetail()
      await waitFor(() => {
        expect(screen.getByTitle('Resume session')).toBeInTheDocument()
      })
      fireEvent.click(screen.getByTitle('Resume session'))
      await waitFor(() => {
        expect(screen.getByRole('button', { name: 'Resume' })).toBeInTheDocument()
      })
      world.session = make({ state: 'running', tmux_session: 'SessionBay-s1' })
      fireEvent.click(screen.getByRole('button', { name: 'Resume' }))
      await waitFor(() => {
        expect(world.reads).toBe(2)
      })
      await waitFor(() => {
        expect(world.wire).not.toBeNull()
      })
    })

    it('refetches metadata after a Kill that is still pending (refreshKey bump)', async () => {
      // F2' regression guard: EndSessionDialog's onSuccess must bump refreshKey so
      // the metadata effect re-runs and the state Badge shows what became of it.
      // A Kill that ended the session leaves the page instead: closeSession.test.tsx.
      world.session = make({ state: 'running' })
      vi.mocked(killSession).mockResolvedValueOnce({ session: make({ state: 'stopping' }), outcome: 'accepted-pending', attach_command: '' })
      renderDetail()
      await waitFor(() => {
        expect(screen.getByTitle('End session')).toBeInTheDocument()
      })
      expect(world.reads).toBe(1)
      fireEvent.click(screen.getByTitle('End session'))
      await waitFor(() => {
        expect(screen.getByRole('button', { name: 'End session' })).toBeInTheDocument()
      })
      fireEvent.click(screen.getByRole('button', { name: 'End session' }))
      await waitFor(() => {
        expect(world.reads).toBe(2)
      })
    })

    it('shows Delete (not Kill) for a dead session and navigates back to /sessions after a successful delete', async () => {
      // The regression this fixes: a dead session previously offered only a
      // disabled "End session" button and no way to actually remove it.
      world.session = make({ state: 'dead', resumable: true })
      const { router } = renderDetail()
      await waitFor(() => {
        expect(screen.getByTitle('Delete session')).toBeInTheDocument()
      })
      expect(screen.queryByTitle('End session')).not.toBeInTheDocument()

      fireEvent.click(screen.getByTitle('Delete session'))
      await waitFor(() => {
        expect(screen.getByRole('button', { name: 'Delete' })).toBeInTheDocument()
      })
      fireEvent.click(screen.getByRole('button', { name: 'Delete' }))

      // Unlike Resume/Kill (which refetch in place), a successful Delete
      // removes the row entirely, so the page navigates back to /sessions
      // instead of refetching into a "not found" flash.
      await waitFor(() => {
        expect(router.state.location.pathname).toBe('/')
      })
      // In the place of the deleted session, so Back cannot return to it.
      expect(router.history.length).toBe(1)
    })
  })
})

describe('SessionDetailPage of a shell', () => {
  it('is its terminal: there is no Chat, also where this browser once chose it', async () => {
    window.localStorage.setItem('sessionbay-session-views', JSON.stringify([['s1', 'chat']]))
    world.session = make({ agent: 'shell', harness: 'shell', session_id: '' })
    renderDetail()
    expect(await screen.findByTestId('stub-web-terminal')).toBeInTheDocument()
    expect(screen.queryByRole('group', { name: 'View' })).toBeNull()
    expect(screen.getByRole('button', { name: 'Details: shell' })).toBeInTheDocument()
    expect(screen.getByText('Plain terminal')).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'End session' }))
    expect(await screen.findByRole('dialog')).toHaveTextContent(/End the shell and all that runs in/)
    window.localStorage.clear()
  })

  it('says what Resume does with an ended one', async () => {
    world.session = make({ agent: 'shell', harness: 'shell', state: 'dead', resumable: true })
    renderDetail()
    expect(await screen.findByText(/new shell in the same folder/)).toBeInTheDocument()
  })
})

describe('SessionDetailPage of a session on another server', () => {
  const there = { key: 'kf3x9a', name: 'my-vm', address: 'my-vm', state: 'online' as const }
  const id = 'kf3x9a~s1'

  it('does not call it running while its server is away', async () => {
    window.localStorage.setItem('sessionbay-session-views', `[["${id}","terminal"]]`)
    world.servers = [{ ...there, state: 'offline' }]
    world.session = make({ id })
    world.snapshot = snapshotOf([{ ...make({ id }), activity: 'working' }])
    renderDetail(id)
    const title = await screen.findByRole('heading', { level: 1, name: /my-vm/ })
    expect(title).not.toHaveTextContent('running')
  })

  it('names the server, connects the terminal through it, and offers no editor of this machine', async () => {
    window.localStorage.setItem('sessionbay-session-views', `[["${id}","terminal"]]`)
    world.healthz = { status: 'ok', editor: { installed: true, running: true } }
    world.servers = [there]
    world.session = make({ id })
    renderDetail(id)
    fireEvent.click(await screen.findByRole('button', { name: 'tmux command' }))
    expect(await screen.findByText('Run this command on my-vm to attach to the tmux session:')).toBeInTheDocument()
    expect(document.querySelector('h1 [data-server]')).toHaveTextContent('on my-vm')
    expect(world.wire?.connectUrl).toContain(id)
    expect(screen.queryByText('Open in editor')).toBeNull()
  })

  it.each(['online', 'offline', 'connecting'] as const)('shows the quota only while its server is there: %s', async (state) => {
    window.localStorage.setItem('sessionbay-session-views', `[["${id}","terminal"]]`)
    world.servers = [{ ...there, state }]
    world.session = make({ id, harness: 'codex', agent: 'codex' })
    world.snapshot = { sessions: [{ ...world.session, quota: [{ window: 'weekly', used_percent: 61 }] }], needs_you: [], groups: [], progress: [], recovery_count: 0, unparseable_count: 0, updated_at: '' }
    renderDetail(id)
    await screen.findByRole('button', { name: 'tmux command' })
    expect(document.querySelectorAll('[data-quota]').length > 0).toBe(state === 'online')
  })

  it('reads the session when its server is back, and wakes what had given up', async () => {
    const woken = vi.fn()
    const stop = onBack(woken)
    window.localStorage.setItem('sessionbay-session-views', `[["${id}","terminal"]]`)
    world.servers = [{ ...there, state: 'offline' }]
    world.read = () => Promise.reject(new Error('this server is not connected'))
    const { router } = renderDetail(id)
    expect(await screen.findByText('this server is not connected')).toBeInTheDocument()
    world.servers = [there]
    world.read = () => Promise.resolve(make({ id, label: 'back again' }))
    await act(() => router.navigate({ to: '.', search: { again: 1 } as never }))
    expect(await screen.findByText('back again')).toBeInTheDocument()
    expect(woken).toHaveBeenCalledTimes(1)
    stop()
  })
})

describe('a temporary session', () => {
  it('says so, and Keep sends the change and reads the session again', async () => {
    world.session = make({ temporary: true })
    vi.mocked(keepSession).mockImplementationOnce(async () => {
      world.session = make({ temporary: false })
      return world.session
    })
    renderDetail()
    const keep = await screen.findByRole('button', { name: 'Keep this session' })
    expect(screen.getByText('Temporary')).toHaveAttribute('title', expect.stringContaining('Stops by itself'))
    fireEvent.click(keep)
    await waitFor(() => expect(screen.queryByText('Temporary')).not.toBeInTheDocument())
    expect(keepSession).toHaveBeenCalledWith('s1')
    expect(screen.queryByRole('button', { name: 'Keep this session' })).not.toBeInTheDocument()
  })

  it('shows why it could not be kept', async () => {
    world.session = make({ temporary: true })
    vi.mocked(keepSession).mockRejectedValueOnce(new APIError('It has ended.', 409))
    renderDetail()
    fireEvent.click(await screen.findByRole('button', { name: 'Keep this session' }))
    await waitFor(() => expect(world.toast).toHaveBeenCalledWith({ title: 'Could not keep the session', description: 'It has ended.', variant: 'destructive' }))
    expect(screen.getByText('Temporary')).toBeInTheDocument()
  })

  it.each([
    ['one that stays', make()],
    ['an ended one', make({ temporary: true, state: 'dead' })],
  ])('says nothing of %s', async (_, session) => {
    world.session = session
    renderDetail()
    await openDetails()
    expect(screen.queryByText('Temporary')).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Keep this session' })).not.toBeInTheDocument()
  })
})
