import { beforeEach, describe, expect, it, vi } from 'vitest'
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { Outlet, RouterProvider, createMemoryHistory, createRootRoute, createRoute, createRouter } from '@tanstack/react-router'
import type { SessionListQuery } from '../api/types'
import { calls, groupOf, historyOf, homeOf, make, resetWorld, snapshotOf, waitOf, world } from './homeWorld'

vi.mock('../api/client', async () => {
  const { calls, world } = await import('./homeWorld')
  return {
    getHome: () => Promise.resolve(world.home),
    getFolderChoices: () => world.choices(),
    getHistory: (query: SessionListQuery) => {
      calls.history(query)
      return Promise.resolve(world.history(query))
    },
    getAgents: () => Promise.resolve(world.agents),
    getAgentConfig: () => Promise.resolve(world.agentConfig),
    getAgentModels: (agent: string) => world.modelsOf(agent),
    launchSession: (request: unknown) => calls.launch(request),
  }
})
vi.mock('../routes/shellContext', async () => {
  const { world } = await import('./homeWorld')
  return { useShell: () => ({ snapshot: world.snapshot, healthz: world.healthz, toast: world.toast }) }
})

import { CommandPalette } from '../components/palette/CommandPalette'
import { usePaletteKey } from '../hooks/usePaletteKey'

const onNew = vi.fn()
const onResume = vi.fn()

function Shell() {
  const palette = usePaletteKey()
  return (
    <>
      <input aria-label="a box" />
      <div data-terminal>
        <input aria-label="terminal" />
      </div>
      {palette.isOpen && <CommandPalette onClose={palette.close} onNew={onNew} onResume={onResume} />}
      <Outlet />
    </>
  )
}

async function setUp() {
  const root = createRootRoute({ component: Shell })
  const at = (path: string) => createRoute({ getParentRoute: () => root, path, component: () => null })
  const router = createRouter({ routeTree: root.addChildren([at('/'), at('/history'), at('/settings'), at('/settings/$section'), at('/sessions/$sessionId')]), history: createMemoryHistory() })
  render(<RouterProvider router={router} />)
  const box = await screen.findByLabelText('a box')
  const open = async () => {
    fireEvent.keyDown(box, { key: 'k', ctrlKey: true })
    return screen.findByRole('combobox')
  }
  return { router, open }
}
const type = (input: HTMLElement, value: string) => fireEvent.change(input, { target: { value } })
const labels = () => screen.queryAllByRole('option').map((o) => o.querySelector('span')?.textContent)

beforeEach(() => {
  Element.prototype.scrollIntoView = vi.fn() // jsdom has none
  resetWorld()
  onNew.mockReset()
  Object.values(calls).forEach((call) => call.mockReset())
  world.snapshot = snapshotOf([make({ id: 'a', label: 'alpha' }), make({ id: 'b', label: 'beta', ticket_key: 'PROJ-9' })], {
    groups: [groupOf('g', ['a', 'b'])],
    needs_you: [waitOf({ ledger_id: 'a', name: 'alpha' })],
  })
  world.home = homeOf({ projects: [{ folder: '/w/app', name: 'app', sessions: 1, live: 0 }] })
})

describe('CommandPalette', () => {
  it('opens and closes by its keys, but not by those of a shell in the terminal', async () => {
    const { open } = await setUp()
    fireEvent.keyDown(screen.getByLabelText('terminal'), { key: 'k', ctrlKey: true })
    expect(screen.queryByRole('dialog')).toBeNull()
    const input = await open()
    fireEvent.keyDown(input, { key: 'k', ctrlKey: true })
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
  })

  it('leads to the past conversations', async () => {
    const { open } = await setUp()
    const input = await open()
    type(input, 'resume')
    expect(labels()[0]).toBe('Resume a conversation…')
    fireEvent.keyDown(input, { key: 'Enter' })
    expect(onResume).toHaveBeenCalledOnce()
  })

  it('has what finished after what asks, and not as urgent', async () => {
    world.snapshot = snapshotOf([make({ id: 'a', label: 'alpha' }), make({ id: 'b', label: 'beta' }), make({ id: 'c', label: 'gamma' })], {
      needs_you: [waitOf({ key: '1', ledger_id: 'b', name: 'beta', asks: 'message' }), waitOf({ key: '2', ledger_id: 'c', name: 'gamma', asks: 'message' }), waitOf({ key: '3', ledger_id: 'a', name: 'alpha' })],
    })
    const { open } = await setUp()
    await open()
    expect(labels().slice(0, 3)).toEqual(['alpha', 'beta', 'gamma'])
    expect(screen.getByText('Needs you')).toBeInTheDocument()
    expect(screen.getByText('Finished')).toBeInTheDocument()
    expect(labels().filter((label) => label === 'beta')).toHaveLength(1)
  })

  it('has each session under how it stands, as the sidebar does, and does not say it twice', async () => {
    world.snapshot = snapshotOf([
      { ...make({ id: 'i', label: 'dozes' }), activity: 'idle' },
      { ...make({ id: 'w', label: 'works' }), activity: 'working' },
      make({ id: 's', label: 'begins', state: 'pending' }),
      make({ id: 'd', label: 'gone', state: 'dead' }),
    ], { groups: [groupOf('g', ['i', 'w'])] })
    const { open } = await setUp()
    await open()
    const under = (name: string) => within(screen.getByRole('group', { name })).getAllByRole('option')
    expect(under('Live').map((o) => o.querySelector('span')?.textContent).sort()).toEqual(['begins', 'works'])
    expect(under('Idle').map((o) => o.querySelector('span')?.textContent)).toEqual(['dozes'])
    expect(screen.queryByRole('option', { name: /gone/ })).toBeNull()
    const row = (group: string, name: RegExp) => within(screen.getByRole('group', { name: group })).getByRole('option', { name })
    expect(row('Live', /begins/)).toHaveTextContent('starting')
    expect(row('Live', /works/)).not.toHaveTextContent('running')
    expect(row('Idle', /dozes/)).not.toHaveTextContent('idle')
  })

  it('keeps its rows in place while it is open, and finds a session by a state that only its heading says', async () => {
    const dozes = { ...make({ id: 'i', label: 'dozes' }), activity: 'idle' as const }
    const works = { ...make({ id: 'w', label: 'works' }), activity: 'working' as const }
    world.snapshot = snapshotOf([dozes, works])
    const { open } = await setUp()
    const input = await open()
    type(input, 'running')
    expect(labels()).toContain('works')
    expect(labels()).not.toContain('dozes')
    world.snapshot = snapshotOf([{ ...dozes, activity: 'working' }, { ...works, activity: 'idle' }])
    type(input, 's')
    const live = within(screen.getByRole('group', { name: 'Live' }))
    expect(live.getByRole('option', { name: /works/ })).toHaveTextContent('idle')
    expect(within(screen.getByRole('group', { name: 'Idle' })).getByRole('option', { name: /dozes/ })).toHaveTextContent('running')
  })

  it('begins with what waits, and goes to it on Enter', async () => {
    const { router, open } = await setUp()
    const input = await open()
    expect(labels()[0]).toBe('alpha')
    // One that waits is not told twice.
    expect(labels().filter((label) => label === 'alpha')).toHaveLength(1)
    fireEvent.keyDown(input, { key: 'Enter' })
    await waitFor(() => expect(router.state.location.href).toBe('/sessions/a?view=chat'))
    expect(screen.queryByRole('dialog')).toBeNull()
  })

  it('finds a session by its ticket, and moves with the arrows', async () => {
    const { router, open } = await setUp()
    const input = await open()
    type(input, 'proj-9')
    expect(labels()[0]).toBe('beta')
    fireEvent.keyDown(input, { key: 'ArrowDown' })
    fireEvent.keyDown(input, { key: 'ArrowUp' })
    expect(screen.getByRole('option', { selected: true })).toHaveTextContent('beta')
    fireEvent.keyDown(input, { key: 'Enter' })
    await waitFor(() => expect(router.state.location.pathname).toBe('/sessions/b'))
  })

  it('has the daemon search the ended ones, and starts an agent in a project', async () => {
    world.history = ({ q }) => historyOf(q ? [make({ id: 'old', label: 'long ago', state: 'dead' })] : [])
    calls.launch.mockResolvedValue({ session: { id: 'new' } })
    const { router, open } = await setUp()
    const input = await open()
    type(input, 'app')
    expect(await screen.findByRole('option', { name: /long ago/ })).toBeInTheDocument()
    expect(calls.history).toHaveBeenLastCalledWith({ state: 'dead', order: 'changed', limit: 6, q: 'app' })
    fireEvent.click(await screen.findByRole('option', { name: /Claude in app/ }))
    await waitFor(() => expect(router.state.location.pathname).toBe('/sessions/new'))
    expect(calls.launch).toHaveBeenCalledWith({ by_user: true, agent: 'claude', cwd: '/w/app' })
  })

  it('leads to a part of the settings and to a new session', async () => {
    const { router, open } = await setUp()
    type(await open(), 'alerts')
    fireEvent.click(screen.getByRole('option', { name: 'Notifications' }))
    await waitFor(() => expect(router.state.location.href).toBe('/settings/notifications'))
    type(await open(), 'mcp')
    fireEvent.click(screen.getByRole('option', { name: 'Agents’ own settings' }))
    await waitFor(() => expect(router.state.location.href).toBe('/settings/agents#own-settings'))
    type(await open(), 'new sess')
    fireEvent.click(screen.getByRole('option', { name: /New session/ }))
    expect(onNew).toHaveBeenCalled()
  })

  it('opens a new window of the app, or of the editor, with no session to pick', async () => {
    const opened = vi.spyOn(window, 'open').mockReturnValue(null)
    world.healthz = { ...world.healthz, status: 'ok', default_cwd: '/home/me', editor: { installed: true, running: true } }
    const { open } = await setUp()
    for (const [name, path] of [
      ['New SessionBay window', '/'],
      ['New editor window', '/editor?folder=%2Fhome%2Fme'],
    ]) {
      const input = await open()
      type(input, name)
      expect(labels()[0]).toBe(name)
      fireEvent.keyDown(input, { key: 'Enter' })
      expect(opened).toHaveBeenLastCalledWith(path, '_blank', 'noopener')
    }
    opened.mockRestore()
  })
})
