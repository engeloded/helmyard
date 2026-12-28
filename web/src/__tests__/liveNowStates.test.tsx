import { fireEvent, render, screen } from '@testing-library/react'
import { createMemoryHistory, createRootRoute, createRoute, createRouter, RouterProvider } from '@tanstack/react-router'
import { describe, expect, it, vi } from 'vitest'
import { ServerFilter } from '../components/home/ServerFilter'
import { LiveNow } from '../components/LiveNow'
import { make, snapshotOf, waitOf } from './homeWorld'

const sessions = [make({ id: 'a', label: 'asker' }), make({ id: 'b', label: 'done' }), make({ id: 'c', label: 'done too' })]
const snapshot = snapshotOf(sessions, {
  groups: [{ key: 'g', kind: 'folder', title: 'g', session_ids: ['a', 'b', 'c'], live: 3, needs_you: 3, last_activity: null }],
  needs_you: [waitOf({ key: '1', ledger_id: 'a' }), waitOf({ key: '2', ledger_id: 'b', asks: 'message' }), waitOf({ key: '3', ledger_id: 'c', asks: 'message' })],
})

vi.mock('../routes/shellContext', () => ({ useShell: () => ({ snapshot, selfName: 'laptop', servers: [{ key: 'far', name: 'my-vm', address: 'box', state: 'online' }] }) }))

async function show() {
  const root = createRootRoute({ component: () => <><LiveNow side="bottom" /><ServerFilter only={null} onOnly={() => {}} /></> })
  const router = createRouter({ routeTree: root.addChildren([createRoute({ getParentRoute: () => root, path: '/' })]), history: createMemoryHistory() })
  render(<RouterProvider router={router} />)
  await screen.findByRole('group', { name: 'Servers' })
}

describe('one question and two finished turns', () => {
  it('counts one as waiting at Live now and at the server filter', async () => {
    await show()
    expect(screen.getByRole('button', { name: 'laptop 1 waiting' })).toBeInTheDocument()
    const live = screen.getByRole('button', { name: 'Live now, 1 waiting' })
    fireEvent.pointerDown(live, { button: 0, ctrlKey: false, pointerType: 'mouse' })
    expect(await screen.findByRole('menuitem', { name: /asker/ })).toHaveTextContent('needs you')
    expect(screen.getByRole('menuitem', { name: /done too/ })).toHaveTextContent('finished')
  })
})
