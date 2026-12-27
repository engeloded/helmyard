import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { screen, waitFor, fireEvent } from '@testing-library/react'
import { APIError } from '../api/types'
import { make, openDetails, renderDetail, resetWorld, world } from './detailHarness'

const renameMock = vi.fn()

vi.mock('../components/advanced/WebTerminal', () => ({
  WebTerminal: (props: { connectUrl: string; subprotocols?: string[] }) => {
    world.wire = props
    return <div data-testid="stub-web-terminal">terminal</div>
  },
}))
vi.mock('../api/client', () => ({
  listMessages: async () => [],
  getChat: () => Promise.reject(new APIError('Not started yet.', 409, { reason: 'no_conversation' })),
  getSession: (id: string) => {
    world.reads += 1
    return world.read ? world.read(id) : Promise.resolve(world.session)
  },
  terminalSubprotocol: 'terminal',
  resolveWsBase: () => 'ws://localhost:7171/api',
  checkTerminal: () => Promise.resolve(),
  resumeSession: vi.fn(async () => ({ session: { id: 's1' }, attach_command: 'tmux attach' })),
  killSession: vi.fn(async () => ({ session: { name: 's1', state: 'dead' }, outcome: 'completed' })),
  deleteSession: vi.fn(async () => ({ deleted: true, id: 's1' })),
  updateSessionLabel: (...args: unknown[]) => renameMock(...args),
}))
vi.mock('../routes/shellContext', () => ({
  useShell: () => ({ snapshot: world.snapshot, toast: world.toast, aroundTerminal: 'page', healthz: world.healthz }),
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
    for (const value of ['/home/u/s1', 'opus', 'PROJ-1', 'helmyard-s1']) expect(screen.getByText(value)).toBeInTheDocument()
    expect(world.reads).toBe(1)
  })

  it('opens its folder in the editor only where VS Code is installed', async () => {
    world.session = make({ cwd: '/home/u/a b' })
    const first = renderDetail()
    await screen.findByRole('button', { name: 'Kill' })
    expect(screen.queryByRole('link', { name: 'Open in editor' })).not.toBeInTheDocument()
    first.unmount()
    world.healthz = { status: 'ok', editor: { installed: true, running: true } }
    renderDetail()
    expect(await screen.findByRole('link', { name: 'Open in editor' })).toHaveAttribute('href', '/editor?folder=%2Fhome%2Fu%2Fa+b')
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

  it('says that there is no such session', async () => {
    renderDetail()
    expect(await screen.findByText('Session not found. It may have been removed.')).toBeInTheDocument()
    expect(world.wire).toBeNull()
  })

  it('offers Attach and Kill on a running session, and Resume once its agent has ended', async () => {
    world.session = make({ agent_exited: true, exit_code: 1, resumable: true })
    renderDetail()
    expect(await screen.findByRole('button', { name: 'Attach' })).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Kill' })).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Resume' })).toBeInTheDocument()
    expect(screen.getByText('agent ended, status 1')).toBeInTheDocument()
    expect(screen.queryByText('running')).toBeNull()
  })

  it('lets a pending session be killed, the only way out of a stuck start', async () => {
    world.session = make({ state: 'pending' })
    renderDetail()
    expect(await screen.findByRole('button', { name: 'Kill' })).toBeEnabled()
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
      world.session = make({ state: 'running', tmux_session: 'Helmyard-s1' })
      fireEvent.click(screen.getByRole('button', { name: 'Resume' }))
      await waitFor(() => {
        expect(world.reads).toBe(2)
      })
      await waitFor(() => {
        expect(world.wire).not.toBeNull()
      })
    })

    it('refetches metadata after a successful Kill (refreshKey bump)', async () => {
      // F2' regression guard: KillDialog's onSuccess must bump refreshKey so
      // the metadata effect re-runs and the state Badge updates to dead.
      world.session = make({ state: 'running' })
      renderDetail()
      await waitFor(() => {
        expect(screen.getByTitle('Kill session')).toBeInTheDocument()
      })
      expect(world.reads).toBe(1)
      fireEvent.click(screen.getByTitle('Kill session'))
      await waitFor(() => {
        expect(screen.getByRole('button', { name: 'Kill' })).toBeInTheDocument()
      })
      fireEvent.click(screen.getByRole('button', { name: 'Kill' }))
      await waitFor(() => {
        expect(world.reads).toBe(2)
      })
    })

    it('shows Delete (not Kill) for a dead session and navigates back to /sessions after a successful delete', async () => {
      // The regression this fixes: a dead session previously offered only a
      // disabled "Kill session" button and no way to actually remove it.
      world.session = make({ state: 'dead', resumable: true })
      const { router } = renderDetail()
      await waitFor(() => {
        expect(screen.getByTitle('Delete session')).toBeInTheDocument()
      })
      expect(screen.queryByTitle('Kill session')).not.toBeInTheDocument()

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
    window.localStorage.setItem('helmyard-session-views', JSON.stringify([['s1', 'chat']]))
    world.session = make({ agent: 'shell', harness: 'shell', session_id: '' })
    renderDetail()
    expect(await screen.findByTestId('stub-web-terminal')).toBeInTheDocument()
    expect(screen.queryByRole('group', { name: 'View' })).toBeNull()
    expect(screen.getByRole('button', { name: 'Details: shell' })).toBeInTheDocument()
    expect(screen.getByText('Plain terminal')).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Kill' }))
    expect(await screen.findByRole('dialog')).toHaveTextContent(/End the shell and all that runs in/)
    window.localStorage.clear()
  })

  it('says what Resume does with an ended one', async () => {
    world.session = make({ agent: 'shell', harness: 'shell', state: 'dead', resumable: true })
    renderDetail()
    expect(await screen.findByText(/new shell in the same folder/)).toBeInTheDocument()
  })
})
