import { createMemoryHistory, createRootRoute, createRoute, createRouter, RouterProvider } from '@tanstack/react-router'
import { render, screen } from '@testing-library/react'
import { expect, it, vi } from 'vitest'
import type { Snapshot } from '../api/types'
import { finishedOf, viewOf, waitFor } from '../lib/sessionState'
import { PaneShell } from '../routes/PaneShell'
import { useShell } from '../routes/shellContext'
import { make, snapshotOf, waitOf } from './homeWorld'

const fleet = vi.hoisted(() => ({ snapshot: null as Snapshot | null }))
vi.mock('../hooks/useDaemonLiveness', () => ({ useDaemonLiveness: () => ({ status: 'up', healthz: null, lastContactAgo: 0 }) }))
vi.mock('../hooks/useSessionsDerived', () => ({ useSessionsDerived: () => ({ snapshot: null, loading: false, error: null, usingPoll: false }) }))
vi.mock('../hooks/useFleet', () => ({ useFleet: () => ({ snapshot: fleet.snapshot, servers: [], selfName: '' }) }))
vi.mock('../hooks/useBrowserRuntime', () => ({ useBrowserRuntime: () => undefined }))

/** What a page in the pane reads. */
function Page() {
  const { snapshot } = useShell()
  return <p>{snapshot?.sessions.map((s) => viewOf(s, waitFor(snapshot, s.id))).join()} {finishedOf(snapshot).size} finished</p>
}

it('shows a session that runs as running in a pane, as the sidebar does, whatever turn of it ended', async () => {
  fleet.snapshot = snapshotOf([{ ...make({ id: 'a' }), activity: 'working', left_running: true }], { needs_you: [waitOf({ ledger_id: 'a', asks: 'message' })] })
  const root = createRootRoute({ component: PaneShell })
  const page = createRoute({ getParentRoute: () => root, path: '/', component: Page })
  render(<RouterProvider router={createRouter({ routeTree: root.addChildren([page]), history: createMemoryHistory() })} />)
  expect(await screen.findByText('running 0 finished')).toBeTruthy()
})
