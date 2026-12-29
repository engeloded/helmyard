import { afterEach, describe, expect, it, vi } from 'vitest'
import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { Outlet, RouterProvider, createMemoryHistory, createRootRoute, createRoute, createRouter, useRouterState } from '@tanstack/react-router'
import { LiveNow } from '../components/LiveNow'
import type { Snapshot } from '../api/types'
import { make } from './sessionFixture'
import { stubScreen } from './screen'

const kill = vi.fn(async (..._: unknown[]) => ({ session: { name: 's2', state: 'dead' }, outcome: 'completed' }))
vi.mock('../api/client', () => ({ killSession: (...args: unknown[]) => kill(...args) }))

const sessions = [make({ label: 'first one' }), make({ id: 's2', name: 'second one' })]
const snapshot: Snapshot = {
  sessions, needs_you: [], groups: [{ key: 'folder:/w', kind: 'folder', title: 'w', session_ids: ['s1', 's2'], live: 2, needs_you: 0, last_activity: null }],
  progress: [], recovery_count: 0, unparseable_count: 0, updated_at: '',
}
const shell = { snapshot, servers: [], toast: vi.fn() }
vi.mock('../routes/shellContext', () => ({ useShell: () => shell }))
afterEach(() => {
  vi.clearAllMocks()
  vi.unstubAllGlobals()
  shell.snapshot = snapshot
})

function Page() {
  useRouterState({ select: (state) => state.location.pathname })
  return <><LiveNow side="bottom" /><Outlet /></>
}

function renderAt(path: string) {
  const root = createRootRoute({ component: Page })
  const router = createRouter({
    routeTree: root.addChildren([
      createRoute({ getParentRoute: () => root, path: '/', component: () => null }),
      createRoute({ getParentRoute: () => root, path: '/sessions/$sessionId', component: () => null }),
    ]),
    history: createMemoryHistory({ initialEntries: [path] }),
  })
  render(<RouterProvider router={router} />)
  return router
}

const closeFromMenu = async (name: string) => {
  fireEvent.keyDown(await screen.findByRole('button', { name: /^Live now/ }), { key: 'Enter' })
  fireEvent.click(await screen.findByRole('menuitem', { name: `End session ${name}` }))
  const dialog = await screen.findByRole('dialog')
  expect(dialog).toHaveTextContent(name)
  fireEvent.click(within(dialog).getByRole('button', { name: 'End session' }))
}

describe('Live now', () => {
  it('closes another session and leaves the user where they are', async () => {
    const router = renderAt('/sessions/s1')
    await closeFromMenu('second one')
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
    expect(kill).toHaveBeenCalledWith('s2')
    expect(router.state.location.pathname).toBe('/sessions/s1')
  })

  it('leaves the page of the session that it closes', async () => {
    stubScreen(1440)
    const router = renderAt('/sessions/s1')
    await closeFromMenu('first one')
    await waitFor(() => expect(router.state.location.pathname).toBe('/'))
    expect(kill).toHaveBeenCalledWith('s1')
  })

  it('keeps the question and the running kill when the last session goes meanwhile', async () => {
    kill.mockReturnValueOnce(new Promise(() => {}))
    const router = renderAt('/sessions/s1')
    await closeFromMenu('second one')
    shell.snapshot = { ...snapshot, sessions: [], groups: [] }
    // Any new render of the menu, as a snapshot of the daemon gives.
    await act(() => router.navigate({ to: '/sessions/$sessionId', params: { sessionId: 's9' } }))
    expect(within(screen.getByRole('dialog')).getByRole('button', { name: 'Ending…' })).toBeDisabled()
  })

  it('gives the focus back to its button after Cancel', async () => {
    renderAt('/sessions/s1')
    const trigger = await screen.findByRole('button', { name: /^Live now/ })
    fireEvent.keyDown(trigger, { key: 'Enter' })
    fireEvent.click(await screen.findByRole('menuitem', { name: 'End session second one' }))
    fireEvent.click(within(await screen.findByRole('dialog')).getByRole('button', { name: 'Cancel' }))
    await waitFor(() => expect(trigger).toHaveFocus())
  })
})
