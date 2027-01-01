import { fireEvent, render, screen } from '@testing-library/react'
import { createMemoryHistory, createRootRoute, createRoute, createRouter, RouterProvider } from '@tanstack/react-router'
import { describe, expect, it, vi } from 'vitest'
import { ServerFilter } from '../components/home/ServerFilter'
import { LiveNow } from '../components/LiveNow'
import { make, snapshotOf, waitOf } from './homeWorld'

const sessions = [make({ id: 'a', label: 'asker' }), make({ id: 'b', label: 'done' }), make({ id: 'c', label: 'done too' }), { ...make({ id: 'kf3x9a~d', label: 'far runner' }), activity: 'working' as const }]
const snapshot = snapshotOf([...sessions, make({ id: 'e', label: 'lonely' })], {
  groups: [{ key: 'g', kind: 'name', title: 'g', session_ids: ['a', 'b', 'c', 'kf3x9a~d'], live: 4, needs_you: 3, last_activity: null }],
  needs_you: [waitOf({ key: '1', ledger_id: 'a' }), waitOf({ key: '2', ledger_id: 'b', asks: 'message' }), waitOf({ key: '3', ledger_id: 'c', asks: 'message' })],
})

const shell = vi.hoisted(() => ({ state: 'online' }))
vi.mock('../routes/shellContext', () => ({ useShell: () => ({ snapshot, selfName: 'laptop', servers: [{ key: 'kf3x9a', name: 'my-vm', address: 'box', state: shell.state }] }) }))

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
    expect(await screen.findByRole('menuitem', { name: /^(?!End session ).*asker/ })).toHaveTextContent('needs you')
    expect(screen.getByRole('menuitem', { name: /^(?!End session ).*done too/ })).toHaveTextContent('finished')
  })

  it('has a title over those in no group', async () => {
    await show()
    fireEvent.pointerDown(screen.getByRole('button', { name: 'Live now, 1 waiting' }), { button: 0, ctrlKey: false, pointerType: 'mouse' })
    expect(await screen.findByRole('group', { name: 'Other sessions' })).toHaveTextContent('lonely')
  })

  it('does not call a session of a server that is away running', async () => {
    shell.state = 'offline'
    await show()
    fireEvent.pointerDown(screen.getByRole('button', { name: 'Live now, 1 waiting' }), { button: 0, ctrlKey: false, pointerType: 'mouse' })
    expect(await screen.findByRole('menuitem', { name: /^(?!End session ).*far runner/ })).toHaveTextContent('not known')
    shell.state = 'online'
  })
})
