import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { act, fireEvent, screen, waitFor, within } from '@testing-library/react'
import { make, renderDetail, resetWorld, world } from './detailHarness'
import { stubScreen } from './screen'

const kill = vi.fn()

vi.mock('../components/advanced/WebTerminal', () => ({ WebTerminal: () => <div data-testid="stub-web-terminal" /> }))
vi.mock('../api/client', () => ({
  listMessages: async () => [],
  getSession: (id: string) => (world.read ? world.read(id) : Promise.resolve(world.session)),
  terminalSubprotocol: 'terminal',
  terminalUrl: (id: string) => `ws://localhost:7171/api/sessions/${id}/terminal`,
  checkTerminal: () => Promise.resolve(),
  killSession: (...args: unknown[]) => kill(...args),
}))
vi.mock('../routes/shellContext', () => ({
  useShell: () => ({ servers: world.servers, selfName: 'laptop', snapshot: world.snapshot, toast: world.toast, aroundTerminal: 'page', healthz: world.healthz }),
}))

beforeEach(() => {
  resetWorld()
  kill.mockReset().mockResolvedValue({ session: { name: 's1', state: 'dead' }, outcome: 'completed' })
})
afterEach(() => {
  vi.clearAllMocks()
  vi.unstubAllGlobals()
})

const close = async () => {
  fireEvent.click(await screen.findByRole('button', { name: 'End session' }))
  fireEvent.click(within(await screen.findByRole('dialog')).getByRole('button', { name: 'End session' }))
}

describe('closing the session from its page', () => {
  it('asks, kills it and leaves the page', async () => {
    stubScreen(1440)
    world.session = make()
    const { router } = renderDetail()
    fireEvent.click(await screen.findByRole('button', { name: 'End session' }))
    expect(kill).not.toHaveBeenCalled()
    fireEvent.click(within(await screen.findByRole('dialog')).getByRole('button', { name: 'End session' }))
    await waitFor(() => expect(router.state.location.pathname).toBe('/'))
    expect(kill).toHaveBeenCalledWith('s1')
  })

  it('stays and says why where the daemon has not ended it yet', async () => {
    world.session = make()
    kill.mockResolvedValue({ session: { name: 's1', state: 'stopping' }, outcome: 'accepted-pending', reason: 'tmux kept the session' })
    const { router } = renderDetail()
    await close()
    await waitFor(() => expect(world.toast).toHaveBeenCalledWith(expect.objectContaining({ variant: 'warning', description: expect.stringContaining('tmux kept the session') })))
    expect(router.state.location.pathname).toBe('/sessions/s1')
  })

  it('is not offered for a session that ended', async () => {
    world.session = make({ state: 'dead', resumable: true })
    renderDetail()
    await screen.findByRole('button', { name: 'Resume' })
    expect(screen.queryByRole('button', { name: 'End session' })).not.toBeInTheDocument()
  })

  it('gives the focus back to the button after Cancel', async () => {
    world.session = make()
    renderDetail()
    const button = await screen.findByRole('button', { name: 'End session' })
    button.focus()
    fireEvent.click(button)
    fireEvent.click(within(await screen.findByRole('dialog')).getByRole('button', { name: 'Cancel' }))
    await waitFor(() => expect(button).toHaveFocus())
  })

  it('keeps the question about another session when a kill is answered late', async () => {
    world.read = (id) => Promise.resolve(make({ id }))
    window.localStorage.setItem('sessionbay-session-views', '[["s1","terminal"],["s2","terminal"]]')
    let answer: (value: unknown) => void = () => {}
    kill.mockReturnValueOnce(new Promise((resolve) => { answer = resolve }))
    const { router } = renderDetail()
    await close()
    await act(() => router.navigate({ to: '/sessions/$sessionId', params: { sessionId: 's2' } }))
    fireEvent.click(await screen.findByRole('button', { name: 'End session' }))
    await screen.findByRole('dialog')
    await act(async () => answer({ session: { name: 's1', state: 'dead' }, outcome: 'completed' }))
    expect(world.toast).toHaveBeenCalled()
    expect(screen.getByRole('dialog')).toBeInTheDocument()
    expect(router.state.location.pathname).toBe('/sessions/s2')
  })

  it('keeps a newer question about the same session when a kill is answered late', async () => {
    world.read = (id) => Promise.resolve(make({ id }))
    window.localStorage.setItem('sessionbay-session-views', '[["s1","terminal"],["s2","terminal"]]')
    let answer: (value: unknown) => void = () => {}
    kill.mockReturnValueOnce(new Promise((resolve) => { answer = resolve }))
    const { router } = renderDetail()
    await close()
    await act(() => router.navigate({ to: '/sessions/$sessionId', params: { sessionId: 's2' } }))
    await act(() => router.navigate({ to: '/sessions/$sessionId', params: { sessionId: 's1' } }))
    fireEvent.click(await screen.findByRole('button', { name: 'End session' }))
    await screen.findByRole('dialog')
    await act(async () => answer({ session: { name: 's1', state: 'stopping' }, outcome: 'accepted-pending' }))
    expect(world.toast).toHaveBeenCalled()
    expect(screen.getByRole('dialog')).toBeInTheDocument()
  })

  it('does not ask again when the page comes back to the session', async () => {
    world.read = (id) => Promise.resolve(make({ id }))
    window.localStorage.setItem('sessionbay-session-views', '[["s1","terminal"],["s2","terminal"]]')
    const { router } = renderDetail()
    fireEvent.click(await screen.findByRole('button', { name: 'End session' }))
    await screen.findByRole('dialog')
    await act(() => router.navigate({ to: '/sessions/$sessionId', params: { sessionId: 's2' } }))
    await act(() => router.navigate({ to: '/sessions/$sessionId', params: { sessionId: 's1' } }))
    await screen.findByRole('button', { name: 'End session' })
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  })
})
