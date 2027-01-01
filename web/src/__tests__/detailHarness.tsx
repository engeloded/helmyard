import { fireEvent, render, screen } from '@testing-library/react'
import { Outlet, RouterProvider, createMemoryHistory, createRootRoute, createRoute, createRouter } from '@tanstack/react-router'
import { vi } from 'vitest'
import type { ServerStatus } from '../api/servers'
import type { Healthz, Session, Snapshot } from '../api/types'
import { SessionDetailPage } from '../routes/pages/SessionDetailPage'
import { make } from './sessionFixture'

export { make }

/** What the mocked daemon and shell answer; each test sets what it needs. */
export const world = {
  session: null as Session | null,
  snapshot: null as Snapshot | null,
  healthz: null as Healthz | null,
  servers: [] as ServerStatus[],
  reads: 0,
  read: null as ((id: string) => Promise<Session | null>) | null,
  toast: vi.fn(),
  wire: null as { connectUrl: string; subprotocols?: string[] } | null,
  editorFolder: null as string | null,
}

export function resetWorld() {
  // These tests are about the page beside its terminal, which this browser chose for the session.
  window.localStorage.setItem('sessionbay-session-views', '[["s1","terminal"]]')
  Object.assign(world, { session: null, snapshot: null, healthz: null, servers: [], reads: 0, read: null, wire: null, editorFolder: null })
  world.toast.mockReset()
}

export function renderDetail(id = 's1') {
  const root = createRootRoute({ component: () => <Outlet /> })
  const sessionsParent = createRoute({ getParentRoute: () => root, path: '/sessions' })
  const detail = createRoute({ getParentRoute: () => sessionsParent, path: '$sessionId', component: SessionDetailPage })
  const router = createRouter({
    routeTree: root.addChildren([sessionsParent.addChildren([detail])]),
    history: createMemoryHistory({ initialEntries: [`/sessions/${id}`] }),
    defaultPreload: false,
  })
  return { ...render(<RouterProvider router={router} />), router }
}

/** The metadata is in a fold that starts closed. */
export async function openDetails() {
  fireEvent.click(await screen.findByRole('button', { name: /^Details: / }))
}
