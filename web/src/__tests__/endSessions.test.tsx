import { act, cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { RouterProvider, createMemoryHistory, createRootRoute, createRouter } from '@tanstack/react-router'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { APIError, type Snapshot } from '../api/types'
import { calls, groupOf, make, resetWorld, snapshotOf, waitOf, world } from './homeWorld'

// Ending several sessions at once: what is ticked, and that nothing else is ever ended.

vi.mock('../api/client', async () => {
  const { calls } = await import('./homeWorld')
  return { killSession: calls.kill }
})
vi.mock('../routes/shellContext', async () => {
  const { useSyncExternalStore } = await import('react')
  const { world } = await import('./homeWorld')
  const { told } = await import('./told')
  return { useShell: () => ({ snapshot: useSyncExternalStore(told.subscribe, () => world.snapshot), healthz: world.healthz, toast: world.toast, daemonStatus: 'up', servers: world.servers, selfName: 'workshop' }) }
})

import { SessionList } from '../components/simple/SessionList'
import { foldChoice } from '../hooks/useFolds'
import { filterChoice } from '../hooks/useServerFilter'
import { told } from './told'

async function show() {
  const root = createRootRoute({ component: () => <SessionList onNew={vi.fn()} /> })
  const router = createRouter({ routeTree: root, history: createMemoryHistory() })
  render(<RouterProvider router={router} />)
  return screen.findByRole('navigation', { name: 'Sessions' })
}
const snapshotNow = (snapshot: Snapshot) => act(() => { world.snapshot = snapshot; told.tell() })
const session = (id: string, activity: string, extra = {}) => ({ ...make({ id, name: id }), activity: activity as 'idle', ...extra })
const all = (beta = 'idle') =>
  snapshotOf(
    [session('alpha', 'idle'), session('beta', beta), session('busy', 'working'), session('asks', 'working'), session('gone', 'idle', { agent_exited: true }), session('solo', 'idle')],
    { groups: [groupOf('g', ['alpha', 'beta', 'busy', 'asks', 'gone'], { title: 'work' })], needs_you: [waitOf({ ledger_id: 'asks' })] },
  )

async function ask(list: HTMLElement, name: string) {
  fireEvent.keyDown(within(list).getByRole('button', { name: `Actions for ${name}` }), { key: 'Enter' })
  fireEvent.click(await screen.findByRole('menuitem', { name: 'End sessions...' }))
  return screen.findByRole('dialog')
}
const box = (dialog: HTMLElement, name: string) => within(dialog).getByRole('checkbox', { name: new RegExp(`^\\s*${name}`) })
const button = (dialog: HTMLElement) => within(dialog).getByRole('button', { name: /^End \d/ })
const ended = () => calls.kill.mock.calls.map(([ref]) => ref).sort()
const done = { outcome: 'completed', session: { state: 'dead' } }

beforeEach(() => {
  localStorage.clear()
  filterChoice.recall()
  foldChoice.recall()
  resetWorld()
  calls.kill.mockReset()
  calls.kill.mockResolvedValue(done)
  world.snapshot = all()
})

// A dialog takes its step of the history back a moment after it is gone, which needs the page still there.
afterEach(async () => {
  cleanup()
  await new Promise((done) => setTimeout(done, 50))
})

describe('ending the sessions of a group', () => {
  it('ticks those that are done, and ends only what is ticked', async () => {
    const dialog = await ask(await show(), 'work')
    for (const name of ['alpha', 'beta', 'gone']) expect(box(dialog, name)).toBeChecked()
    for (const name of ['busy', 'asks']) expect(box(dialog, name)).not.toBeChecked()
    fireEvent.click(box(dialog, 'beta'))
    expect(button(dialog)).toHaveTextContent('End 2 sessions')
    fireEvent.click(button(dialog))
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
    expect(ended()).toEqual(['alpha', 'gone'])
    expect(world.toast).toHaveBeenCalledWith({ title: '2 sessions ended' })
  })

  it('unticks one that starts working meanwhile, says so, and does not tick it again', async () => {
    const dialog = await ask(await show(), 'work')
    await snapshotNow(all('working'))
    expect(box(dialog, 'beta')).not.toBeChecked()
    expect(dialog).toHaveTextContent('1 session started working, and is no longer ticked.')
    await snapshotNow(all())
    expect(box(dialog, 'beta')).not.toBeChecked()
    fireEvent.click(button(dialog))
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
    expect(ended()).toEqual(['alpha', 'gone'])
  })

  it('selects all, and none', async () => {
    const dialog = await ask(await show(), 'work')
    const every = within(dialog).getByRole('checkbox', { name: 'Select all' })
    fireEvent.click(every)
    expect(button(dialog)).toHaveTextContent('End 5 sessions')
    fireEvent.click(every)
    expect(button(dialog)).toHaveTextContent('End 0 sessions')
    expect(button(dialog)).toBeDisabled()
  })

  it('stays open with those that failed and why, while the others end', async () => {
    calls.kill.mockImplementation((ref: string) => (ref === 'beta' ? Promise.reject(new APIError('attic does not answer', 502)) : Promise.resolve(done)))
    const dialog = await ask(await show(), 'work')
    fireEvent.click(button(dialog))
    expect(await within(dialog).findByText('attic does not answer')).toBeInTheDocument()
    expect(ended()).toEqual(['alpha', 'beta', 'gone'])
    expect(within(dialog).queryByRole('checkbox', { name: /^\s*alpha/ })).toBeNull()
    expect(button(dialog)).toHaveTextContent('End 1 session')
    expect(world.toast).toHaveBeenCalledWith({ title: '2 sessions ended' })
    calls.kill.mockClear()
    calls.kill.mockResolvedValue(done)
    fireEvent.click(button(dialog))
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
    expect(ended()).toEqual(['beta'])
  })

  it('ends nothing when it is cancelled', async () => {
    const dialog = await ask(await show(), 'work')
    fireEvent.click(within(dialog).getByRole('button', { name: 'Cancel' }))
    expect(calls.kill).not.toHaveBeenCalled()
  })
})

describe('ending from the idle section', () => {
  it('lists only idle sessions, none ticked', async () => {
    const dialog = await ask(await show(), 'Idle')
    expect(within(dialog).getAllByRole('checkbox')).toHaveLength(2) // Select all, and solo
    expect(box(dialog, 'solo')).not.toBeChecked()
    expect(button(dialog)).toBeDisabled()
    fireEvent.click(box(dialog, 'solo'))
    fireEvent.click(button(dialog))
    await waitFor(() => expect(ended()).toEqual(['solo']))
  })
})
