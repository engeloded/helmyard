import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { Outlet, RouterProvider, createMemoryHistory, createRootRoute, createRoute, createRouter } from '@tanstack/react-router'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { SessionSource } from '../hooks/useSessionSource'
import type { ServerStatus } from '../api/servers'
import type { Snapshot } from '../api/types'
import { adoptSnapshot, mergeSnapshots } from '../lib/serverRef'
import { groupOf, make, resetWorld, snapshotOf, waitOf, world } from './homeWorld'

// The list of the simple view: its groups and rows, the keys, the order that holds still, and what
// more than one server adds.

const more = vi.hoisted(() => ({ source: null as Partial<SessionSource> | null }))
const retry = vi.hoisted(() => vi.fn())
vi.mock('../api/client', () => ({}))
vi.mock('../routes/shellContext', async () => {
  const { useSyncExternalStore } = await import('react')
  const { world } = await import('./homeWorld')
  const { told } = await import('./told')
  return { useShell: () => ({ snapshot: useSyncExternalStore(told.subscribe, () => world.snapshot), healthz: world.healthz, toast: world.toast, daemonStatus: 'up', servers: world.servers, selfName: 'workshop', retryServer: retry }) }
})
vi.mock('../hooks/useSessionSource', async (original) => {
  const real = await original<typeof import('../hooks/useSessionSource')>()
  return { ...real, useSessionSource: () => ({ ...real.useSessionSource(), ...more.source }) }
})

import { SessionList } from '../components/simple/SessionList'
import { filterChoice } from '../hooks/useServerFilter'
import { STILL_MS } from '../hooks/useStill'
import { listedOf } from '../hooks/useSessionSource'
import { told } from './told'

const onNew = vi.fn()
async function show(entry = '/') {
  const root = createRootRoute({ component: () => <><SessionList onNew={onNew} /><main id="main-content" tabIndex={-1}><Outlet /></main></> })
  const page = (path: string) => createRoute({ getParentRoute: () => root, path, component: () => null })
  const router = createRouter({ routeTree: root.addChildren([page('/'), page('/sessions/$sessionId')]), history: createMemoryHistory({ initialEntries: [entry] }) })
  render(<RouterProvider router={router} />)
  return { router, list: await screen.findByRole('navigation', { name: 'Sessions' }) }
}
const snapshotNow = (snapshot: Snapshot) => act(() => { world.snapshot = snapshot; told.tell() })
const names = (list: HTMLElement) => [...list.querySelectorAll(':scope > section')].map((group) => [group.getAttribute('aria-label'), ...[...group.querySelectorAll('[data-item]')].map((row) => row.getAttribute('data-name'))])
const row = (list: HTMLElement, name: string) => list.querySelector<HTMLElement>(`[data-name="${name}"]`)!

// The lower the minute, the more lately it was active, so the list shows them in that order.
const session = (id: string, minute: number, extra = {}) => ({ ...make({ id, name: id, created_at: `2026-06-27T12:${String(minute).padStart(2, '0')}:00Z` }), last_activity: `2026-06-27T13:${String(59 - minute).padStart(2, '0')}:00Z`, ...extra })
const usual = () =>
  snapshotOf([session('alpha', 1), session('beta', 2, { latest: { verb: 'edit', text: 'queue.py' } }), session('gamma', 3), session('delta', 4, { paused: { since: '' } })], {
    groups: [groupOf('photos', ['alpha', 'beta']), groupOf('one', ['gamma']), groupOf('two', ['delta'])],
    needs_you: [waitOf({ ledger_id: 'gamma', message: 'Question: Which rounding?', prompt: 'Which rounding?' })],
  })

beforeEach(() => {
  localStorage.clear()
  filterChoice.recall()
  resetWorld()
  more.source = null
  onNew.mockReset()
  world.snapshot = usual()
})
afterEach(() => vi.useRealTimers())

describe('the list of sessions', () => {
  it('shows what waits on top with its question, then paused and open sessions', async () => {
    const { list } = await show('/sessions/beta')
    expect(names(list)).toEqual([['Needs you', 'gamma'], ['Paused', 'delta'], ['Open', 'alpha', 'beta']])
    expect(row(list, 'gamma')).toHaveTextContent(/^needs you.*Which rounding\?$/)
    expect(row(list, 'gamma')).toHaveAttribute('href', '/sessions/gamma?view=chat')
    expect(row(list, 'beta')).toHaveTextContent('Edit queue.py')
    expect(row(list, 'beta')).toHaveAttribute('aria-current', 'page')
    expect(row(list, 'delta')).toHaveTextContent('paused')
    const open = within(list).getByRole('region', { name: 'Open' })
    expect(within(open).getByRole('region', { name: 'photos' })).toContainElement(row(list, 'alpha'))
    expect(within(list).queryByText(/^on/)).toBeNull()
    expect(screen.queryByRole('radiogroup')).toBeNull()
  })

  it('says that a rate limit stopped a session', async () => {
    world.snapshot = snapshotOf([session('alpha', 1, { paused: { rate: true, since: '' } })])
    const { list } = await show('/sessions/alpha')
    expect(row(list, 'alpha')).toHaveTextContent('stopped by a rate limit')
    expect(row(list, 'alpha')).not.toHaveTextContent('paused')
  })

  it('calls a finished turn finished', async () => {
    world.snapshot = snapshotOf([session('alpha', 1)], { needs_you: [waitOf({ ledger_id: 'alpha', asks: 'message', message: 'All done.' })] })
    const { list } = await show()
    expect(names(list)).toEqual([['Finished', 'alpha']])
    expect(row(list, 'alpha')).toHaveTextContent('All done.')
  })

  it('folds helpers from the fourth on', async () => {
    world.snapshot = snapshotOf(['lead', 'h1', 'h2', 'h3', 'h4'].map((id, i) => session(id, i, i ? { helper_of: 'lead' } : {})), { groups: [groupOf('g', ['lead', 'h1', 'h2', 'h3', 'h4'])] })
    const { list } = await show()
    expect(row(list, 'h4')).toBeNull()
    fireEvent.click(screen.getByRole('button', { name: '1 more helper' }))
    expect(row(list, 'h4')).toBeInTheDocument()
  })

  it('shows a wait of an agent from outside, with its folder', async () => {
    world.snapshot = snapshotOf([], { needs_you: [waitOf({ name: 'elsewhere', cwd: '/home/u/far', outside: true })] })
    const { list } = await show()
    expect(within(list).getByRole('region', { name: 'Needs you' })).toHaveTextContent('/home/u/far')
  })

  it('says that nothing is running', async () => {
    world.snapshot = snapshotOf([])
    const { list } = await show()
    expect(list).toHaveTextContent('Nothing is running.')
  })

  it('has the actions of a session in a menu', async () => {
    const { list } = await show()
    fireEvent.keyDown(within(list).getByRole('button', { name: 'Actions for alpha' }), { key: 'Enter' })
    fireEvent.click(await screen.findByRole('menuitem', { name: 'End session' }))
    expect(await screen.findByRole('dialog')).toHaveTextContent('alpha')
  })

  const paused = () => {
    const next = usual()
    return { ...next, sessions: next.sessions.map((one) => (one.id === 'alpha' ? { ...one, paused: { since: '' } } : one)) }
  }
  const opened = {
    'its button': (list: HTMLElement) => fireEvent.keyDown(within(list).getByRole('button', { name: 'Actions for alpha' }), { key: 'Enter' }),
    'a right-click': (list: HTMLElement) => fireEvent.contextMenu(row(list, 'alpha'), { clientX: 10, clientY: 20 }),
  }

  it.each(Object.entries(opened))('keeps the menu of a row that was opened by %s while the row moves to another group', async (by, openMenu) => {
    const { list } = await show()
    openMenu(list)
    await screen.findByRole('menu')
    const before = row(list, 'alpha')
    snapshotNow(paused())
    expect(names(list)).toContainEqual(['Paused', 'alpha', 'delta'])
    expect(row(list, 'alpha')).not.toBe(before)
    fireEvent.keyDown(screen.getByRole('menu'), { key: 'Escape' })
    const target = by === 'its button' ? within(list).getByRole('button', { name: 'Actions for alpha' }) : row(list, 'alpha')
    await waitFor(() => expect(target).toHaveFocus())

    openMenu(list)
    snapshotNow(usual())
    fireEvent.click(await screen.findByRole('menuitem', { name: 'End session' }))
    expect(await screen.findByRole('dialog')).toHaveTextContent('alpha')
  })

  it('closes the menu when its session leaves the list', async () => {
    const { list } = await show()
    opened['its button'](list)
    await screen.findByRole('menu')
    snapshotNow(snapshotOf([session('beta', 2)]))
    await waitFor(() => expect(screen.queryByRole('menu')).toBeNull())
    snapshotNow(usual())
    expect(screen.queryByRole('menu')).toBeNull()
  })
})

describe('the open session', () => {
  const scrolled = () => vi.mocked(Element.prototype.scrollIntoView).mock.contexts.map((row) => (row as HTMLElement).dataset.item)
  beforeEach(() => { Element.prototype.scrollIntoView = vi.fn() })

  it('comes into view once the list is there, and then leaves it to the user', async () => {
    world.snapshot = null
    await show('/sessions/delta')
    expect(scrolled()).toEqual([])
    snapshotNow(usual())
    expect(scrolled()).toEqual(['delta'])
    snapshotNow({ ...usual(), needs_you: [] })
    snapshotNow(snapshotOf([]))
    snapshotNow(usual())
    expect(scrolled()).toEqual(['delta'])
  })

  it('comes into view again when the sessions of a server have come in above it', async () => {
    const server = (listed: boolean): ServerStatus[] => [{ key: 'k1', name: 'attic', address: 'box', state: 'online', listed }]
    world.servers = undefined
    await show('/sessions/delta')
    expect(scrolled()).toEqual(['delta'])
    world.servers = server(false)
    snapshotNow(usual())
    expect(scrolled()).toEqual(['delta'])
    world.servers = server(true)
    snapshotNow(usual())
    expect(scrolled()).toEqual(['delta', 'delta'])
    world.servers = server(false)
    snapshotNow(usual())
    world.servers = server(true)
    snapshotNow(usual())
    expect(scrolled()).toEqual(['delta', 'delta'])
  })

  it('comes into view when another one is opened', async () => {
    const { router } = await show('/sessions/delta')
    await act(() => router.navigate({ to: '/sessions/$sessionId', params: { sessionId: 'alpha' } }))
    await act(() => router.navigate({ to: '/sessions/$sessionId', params: { sessionId: 'delta' } }))
    expect(scrolled()).toEqual(['delta', 'alpha', 'delta'])
  })
})

describe('the keys of the list', () => {
  const key = (name: string) => fireEvent.keyDown(document.activeElement!, { key: name })
  const at = () => document.activeElement?.getAttribute('data-name')

  it('make it one stop of Tab, at the open session', async () => {
    const { list } = await show('/sessions/beta')
    expect([...list.querySelectorAll('[tabindex="0"]')].map((item) => item.getAttribute('data-name'))).toEqual(['beta'])
  })

  it('go through the rows, to a name, to the menu, and back to the session', async () => {
    const { list } = await show()
    act(() => row(list, 'gamma').focus())
    key('ArrowDown')
    expect(at()).toBe('delta')
    key('End')
    expect(at()).toBe('beta')
    key('b')
    expect(at()).toBe('beta')
    key('ArrowRight')
    expect(document.activeElement).toHaveAccessibleName('Actions for beta')
    key('ArrowLeft')
    expect(at()).toBe('beta')
    key('Home')
    expect(at()).toBe('gamma')
    key('Escape')
    expect(document.activeElement).toBe(screen.getByRole('main'))
  })

  it('find a name with a space in it', async () => {
    world.snapshot = snapshotOf([session('photo alt', 1), session('photo import', 2), session('refunds', 3)])
    const { list } = await show()
    act(() => row(list, 'refunds').focus())
    // Without a word before it, the key is the page's, or the button's.
    expect(key(' ')).toBe(true)
    for (const letter of 'photo') key(letter)
    expect(at()).toBe('photo alt')
    expect(key(' ')).toBe(false)
    key('i')
    expect(at()).toBe('photo import')
    key('ArrowUp')
    expect(key(' ')).toBe(true)
  })
})

describe('the order while the pointer is in the list', () => {
  const after = () => ({ ...usual(), needs_you: [...usual().needs_you, waitOf({ key: 'w2', ledger_id: 'beta', message: 'May I?', since: '2026-06-27T12:05:00Z' })] })
  const before = [['Needs you', 'gamma'], ['Paused', 'delta'], ['Open', 'alpha', 'beta']]
  const moved = [['Needs you', 'gamma', 'beta'], ['Paused', 'delta'], ['Open', 'alpha']]

  it('shows new quiet sessions when a newer snapshot arrives under a stationary pointer', async () => {
    world.snapshot = snapshotOf([session('old', 1)])
    const { list } = await show()
    fireEvent.pointerMove(list, { pointerType: 'mouse' })
    snapshotNow(snapshotOf([session('new', 2)]))
    expect(names(list)).toEqual([['Open', 'new']])
  })

  it('shows arrivals without moving rows that are held in their previous status', async () => {
    world.snapshot = snapshotOf([session('working', 1, { activity: 'working' })])
    const { list } = await show()
    const working = row(list, 'working')
    act(() => working.focus())
    fireEvent.pointerMove(list, { pointerType: 'mouse' })
    snapshotNow(snapshotOf([session('working', 1, { activity: 'idle' }), session('recent', 2, { activity: 'working' })]))
    expect(within(list).getByRole('region', { name: 'Live' })).toContainElement(working)
    expect(working).toHaveFocus()
    expect(row(list, 'recent')).toBeInTheDocument()
    fireEvent.pointerLeave(list)
    expect(names(list)).toEqual([['Live', 'recent'], ['Idle', 'working']])
  })

  it('appends another batch of arrivals without moving an earlier batch by project', async () => {
    const initial = session('first', 0)
    world.snapshot = snapshotOf([initial])
    const { list } = await show()
    fireEvent.pointerMove(list, { pointerType: 'mouse' })
    const one = [session('one-a', 1), session('one-b', 2)]
    const two = [session('two-a', 3), session('two-b', 4)]
    snapshotNow(snapshotOf([initial, ...one, ...two], { groups: [groupOf('one', one.map(({ id }) => id)), groupOf('two', two.map(({ id }) => id))] }))
    const more = [session('one-c', 5), session('one-d', 6)]
    snapshotNow(snapshotOf([initial, ...one, ...two, ...more], { groups: [groupOf('one', [...one, ...more].map(({ id }) => id)), groupOf('two', two.map(({ id }) => id))] }))
    expect(names(list)).toEqual([['Open', 'first'], ['New sessions', 'one-a', 'one-b', 'two-a', 'two-b', 'one-c', 'one-d']])
  })

  it('waits with a move until the pointer leaves, and tells the news in place', async () => {
    world.snapshot = after()
    const { list } = await show()
    fireEvent.pointerMove(list, { pointerType: 'mouse' })
    snapshotNow(usual())
    expect(names(list)).toEqual(moved)
    expect(row(list, 'beta')).toHaveTextContent('Edit queue.py')
    fireEvent.pointerLeave(list)
    expect(names(list)).toEqual(before)
  })

  it('shows a new wait at once all the same', async () => {
    const { list } = await show()
    fireEvent.pointerMove(list, { pointerType: 'mouse' })
    snapshotNow(after())
    expect(names(list)).toEqual(moved)
  })

  it('shows a session that is new and waits, and a wait from outside', async () => {
    const { list } = await show()
    fireEvent.pointerMove(list, { pointerType: 'mouse' })
    const now = usual()
    const since = '2026-06-27T12:05:00Z'
    snapshotNow({ ...now, sessions: [...now.sessions, session('fresh', 9)], needs_you: [...now.needs_you, waitOf({ key: 'w2', ledger_id: 'fresh', since }), waitOf({ key: 'w3', name: 'elsewhere', outside: true, since })] })
    expect(names(list)[0]).toEqual(['Needs you', 'gamma', 'fresh'])
    expect(within(list).getByRole('region', { name: 'Needs you' })).toHaveTextContent('elsewhere')
  })

  it('shows a folded helper that begins to wait', async () => {
    const all = ['lead', 'h1', 'h2', 'h3', 'h4']
    const now = snapshotOf(all.map((id, i) => session(id, i, i ? { helper_of: 'lead' } : {})), { groups: [groupOf('g', all)] })
    world.snapshot = now
    const { list } = await show()
    fireEvent.pointerMove(list, { pointerType: 'mouse' })
    snapshotNow({ ...now, needs_you: [waitOf({ ledger_id: 'h4' })] })
    expect(names(list)[0]).toEqual(['Needs you', 'h4'])
  })

  it('a row that moves keeps the focus', async () => {
    const { list } = await show()
    act(() => row(list, 'beta').focus())
    snapshotNow(after())
    expect(names(list)).toEqual(moved)
    expect(document.activeElement).toBe(row(list, 'beta'))
    // One that the user left does not take it back.
    act(() => row(list, 'beta').blur())
    snapshotNow(usual())
    expect(document.activeElement).toBe(document.body)
  })

  it('does not wait for ever for a pointer that was left there', async () => {
    const { list } = await show()
    vi.useFakeTimers()
    snapshotNow(after())
    fireEvent.pointerMove(list, { pointerType: 'mouse' })
    snapshotNow(usual())
    expect(names(list)).toEqual(moved)
    act(() => void vi.advanceTimersByTime(STILL_MS))
    expect(names(list)).toEqual(before)
  })
})

describe('with several servers', () => {
  const onTwo = (online = true): Partial<SessionSource> => ({
    servers: [{ key: '', name: 'workshop', online: true, listed: true }, { key: 'k1', name: 'attic', online, listed: true, lastSeen: '2026-06-27T12:00:00Z' }],
    sessions: listedOf(usual()).sessions.map((item) => (item.ref === 'gamma' || item.ref === 'delta' ? { ...item, ref: `k1~${item.ref}`, server: 'k1', stale: !online } : item)),
    retry: vi.fn(),
  })

  it('every row names its server, and its address has it too', async () => {
    more.source = onTwo()
    const { list } = await show()
    expect(row(list, 'gamma')).toHaveTextContent('attic')
    expect(row(list, 'gamma')).toHaveAttribute('href', '/sessions/k1~gamma?view=chat')
    expect(row(list, 'alpha')).toHaveTextContent('workshop')
  })

  it('the filter is kept, and tells of a wait that it hides', async () => {
    more.source = onTwo()
    const { list } = await show()
    expect(screen.getByRole('radio', { name: /attic.*something waits/ })).toBeInTheDocument()
    fireEvent.click(screen.getByRole('radio', { name: 'workshop' }))
    expect(names(list)).toEqual([['Open', 'alpha', 'beta']])
    expect(localStorage.getItem('sessionbay-server-filter')).toBe('')
    expect(screen.getByText('1 more on attic')).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Show all servers' }))
    expect(names(list)[0]).toEqual(['Needs you', 'gamma'])
  })

  it('a filter for a server that is gone hides nothing', async () => {
    filterChoice.set('k9')
    more.source = onTwo()
    const { list } = await show()
    expect(names(list)).toHaveLength(3)
  })

  it('the sessions of one that does not answer stay, without a claim to wait', async () => {
    more.source = onTwo(false)
    const { list } = await show()
    expect(names(list)).toEqual([['Open', 'alpha', 'beta'], ['Out of reach', 'gamma', 'delta']])
    expect(row(list, 'gamma')).toHaveTextContent(/Last seen/)
  })

  it('four of them are in a menu, and an empty one offers a start', async () => {
    more.source = { ...onTwo(), servers: ['', 'k1', 'k2', 'k3'].map((key, i) => ({ key, name: ['workshop', 'attic', 'garage', 'boathouse'][i], online: i < 3, listed: true })) }
    const { list } = await show()
    fireEvent.keyDown(screen.getByRole('button', { name: /All servers/ }), { key: 'Enter' })
    expect(await screen.findByRole('menuitem', { name: /boathouse.*offline/ })).toBeInTheDocument()
    fireEvent.click(screen.getByRole('menuitem', { name: /garage/ }))
    await waitFor(() => expect(list).toHaveTextContent('Nothing runs on garage.'))
    fireEvent.click(screen.getByRole('button', { name: 'Start one there' }))
    expect(onNew).toHaveBeenCalledWith('k2')
  })
})

describe('with a connected server, as the shell tells of it', () => {
  const KEY = 'kf3x9a'
  const both = () => mergeSnapshots(usual(), [adoptSnapshot(KEY, snapshotOf([session('alpha', 5), session('faraway', 6), session('helper', 7, { helper_of: 'faraway' })], {
    groups: [groupOf('photos', ['alpha', 'faraway', 'helper'])], needs_you: [waitOf({ key: 'x', ledger_id: 'alpha' }), waitOf({ key: 'y', name: 'by hand', outside: true })],
  }))])
  const server = (more: Partial<ServerStatus> = {}): ServerStatus => ({ key: KEY, name: 'attic', address: 'box', state: 'online', listed: true, ...more })
  const item = (list: HTMLElement, ref: string) => list.querySelector<HTMLElement>(`[data-item="${ref}"]`)!
  const refs = (list: HTMLElement) => [...list.querySelectorAll<HTMLElement>('[data-item]')].map((el) => el.dataset.item)
  beforeEach(() => {
    retry.mockReset()
    world.servers = [server()]
    world.snapshot = both()
  })

  it('has the sessions of both, each with its server, also where names and groups are the same', async () => {
    const { list } = await show(`/sessions/${KEY}~faraway`)
    expect(refs(list)).toEqual(['gamma', `${KEY}~alpha`, 'delta', 'alpha', 'beta', `${KEY}~faraway`, `${KEY}~helper`])
    expect(item(list, 'alpha')).toHaveTextContent(/on workshop/)
    expect(item(list, `${KEY}~alpha`)).toHaveTextContent(/on attic/)
    expect(item(list, `${KEY}~alpha`)).toHaveAttribute('href', `/sessions/${KEY}~alpha?view=chat`)
    expect(item(list, `${KEY}~faraway`)).toHaveAttribute('aria-current', 'page')
    expect(within(list).getByText('by hand').closest('[title]')).toHaveTextContent(/on attic/)
  })

  it('is filtered by it', async () => {
    const { list } = await show()
    fireEvent.click(screen.getByRole('radio', { name: /attic/ }))
    expect(refs(list)).toEqual([`${KEY}~alpha`, `${KEY}~faraway`, `${KEY}~helper`])
    expect(screen.getByText('1 more on workshop')).toBeInTheDocument()
    fireEvent.click(screen.getByRole('radio', { name: /workshop/ }))
    expect(refs(list)).toEqual(['gamma', 'delta', 'alpha', 'beta'])
  })

  it('claims nothing of what waits on a server that is away', async () => {
    world.servers = [server({ state: 'offline', problem: 'the key was refused' })]
    const { list } = await show()
    expect(names(list)[0]).toEqual(['Needs you', 'gamma'])
    expect(screen.queryByText(/refused/)).toBeNull() // the shell says it, on every page
  })

  it('says how many sessions are of a kind that is not known here', async () => {
    world.servers = [server({ left_out: 1 })]
    await show()
    expect(screen.getByText(/attic has 1 session of a kind that this SessionBay does not know/)).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: /Try attic/ })).toBeNull()
  })
})

it('leaves quota out of session rows', async () => {
  world.snapshot = snapshotOf([session('alpha', 1, {
    harness: 'codex',
    latest: { verb: 'edit', text: 'queue.py' },
    quota: [{ window: 'five_hour', used_percent: 12 }, { window: 'weekly', used_percent: 61 }],
  })])
  const { list } = await show()
  expect(row(list, 'alpha')).toHaveTextContent('Edit queue.py')
  expect(row(list, 'alpha').querySelector('[data-quota]')).toBeNull()
})

describe('a temporary session in the list', () => {
  it('is marked, and an ended one is not', async () => {
    world.snapshot = snapshotOf([session('alpha', 1, { temporary: true }), session('beta', 2), session('gamma', 3, { temporary: true, state: 'dead' })])
    const { list } = await show()
    expect(within(row(list, 'alpha')).getByText('Temporary')).toBeInTheDocument()
    expect(within(list).getAllByText('Temporary')).toHaveLength(1)
  })
})
