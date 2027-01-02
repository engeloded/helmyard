import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { Outlet, RouterProvider, createMemoryHistory, createRootRoute, createRoute, createRouter } from '@tanstack/react-router'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { SessionSource } from '../hooks/useSessionSource'
import type { ServerStatus } from '../api/servers'
import type { Snapshot } from '../api/types'
import { adoptSnapshot, mergeSnapshots } from '../lib/serverRef'
import { calls, groupOf, make, resetWorld, snapshotOf, waitOf, world } from './homeWorld'

// The list of the simple view: its groups and rows, the keys, the order that holds still, and what
// more than one server adds.

const more = vi.hoisted(() => ({ source: null as Partial<SessionSource> | null }))
const retry = vi.hoisted(() => vi.fn())
vi.mock('../api/client', async () => {
  const { calls } = await import('./homeWorld')
  return { moveSession: calls.move, killSession: calls.kill }
})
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
import { foldChoice } from '../hooks/useFolds'
import { filterChoice, projectChoice } from '../hooks/useServerFilter'
import { STILL_MS, TAP_MS } from '../hooks/useStill'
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
// The rows of each section, without the lines that only fold.
const ROWS = '[data-item]:not([data-item*=" "])'
const names = (list: HTMLElement) => [...list.querySelectorAll(':scope > section')].map((section) => [section.getAttribute('aria-label'), ...[...section.querySelectorAll(ROWS)].map((row) => row.getAttribute('data-name'))])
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
  projectChoice.recall()
  foldChoice.recall()
  resetWorld()
  more.source = null
  onNew.mockReset()
  calls.move.mockReset()
  calls.kill.mockReset()
  world.snapshot = usual()
})
afterEach(() => vi.useRealTimers())

/** Opens the menu of the filter, which is named after what it shows. */
async function openFilter(label: string) {
  fireEvent.keyDown(screen.getByRole('button', { name: `Filter: ${label}` }), { key: 'Enter' })
  await screen.findByRole('menu')
}

const onTwo = (online = true): Partial<SessionSource> => ({
  servers: [{ key: '', name: 'workshop', online: true, listed: true }, { key: 'k1', name: 'attic', online, listed: true, lastSeen: '2026-06-27T12:00:00Z' }],
  sessions: listedOf(usual()).sessions.map((item) => (item.ref === 'gamma' || item.ref === 'delta' ? { ...item, ref: `k1~${item.ref}`, server: 'k1', stale: !online } : item)),
  retry: vi.fn(),
})

describe('the project filter', () => {
  const projects = [{ name: 'shop', folder: '/w/shop' }, { name: 'site', folder: '/w/site' }]
  const two = (more = {}) =>
    snapshotOf([session('alpha', 1, { project: 'shop' }), session('beta', 2, { project: 'shop' }), session('gamma', 3, { project: 'site' }), session('delta', 4)], {
      projects, groups: [groupOf('photos', ['alpha', 'beta'])], needs_you: [waitOf({ ledger_id: 'gamma' })], ...more,
    })

  it('shows one project, its groups whole, says what it hides, and is remembered', async () => {
    world.snapshot = two()
    const { list } = await show()
    await openFilter('All sessions')
    expect(screen.getByRole('menuitemradio', { name: /^site\s*1\s*1\s*needs you$/ })).toBeInTheDocument()
    fireEvent.click(screen.getByRole('menuitemradio', { name: /shop/ }))
    expect(names(list)).toEqual([['Idle', 'alpha', 'beta']])
    expect(localStorage.getItem('sessionbay-project-filter')).toBe('shop')
    expect(screen.getByText('1 more needs you')).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Show all' }))
    expect(names(list)).toEqual([['Needs you', 'gamma'], ['Idle', 'alpha', 'beta', 'delta']])
  })

  it('shows the total muted, and beside it how many of them need the user', async () => {
    world.snapshot = two({ needs_you: [waitOf({ ledger_id: 'alpha' })] })
    await show()
    await openFilter('All sessions')
    const option = screen.getByRole('menuitemradio', { name: /^shop/ })
    expect(within(option).getByText('2').closest('.text-muted-foreground')).not.toBeNull()
    expect(within(option).getByText('1').closest('.text-warning-foreground')).not.toBeNull()
    // A project with nothing that waits has no mark.
    expect(screen.getByRole('menuitemradio', { name: /^site/ }).querySelector('.text-warning-foreground')).toBeNull()
  })

  it('shows those of no project, also what waits from outside the app', async () => {
    world.snapshot = two({ needs_you: [waitOf({ ledger_id: 'gamma' }), waitOf({ key: 'y', name: 'by hand', outside: true })] })
    const { list } = await show()
    await openFilter('All sessions')
    const option = screen.getByRole('menuitemradio', { name: /^No project\s*2\s*1\s*needs you$/ })
    // All is the sum of the projects and of none.
    expect(screen.getByRole('menuitemradio', { name: /^All\s*5\s*2\s*need you$/ })).toBeInTheDocument()
    fireEvent.click(option)
    expect(list).toHaveTextContent('delta')
    expect(list).toHaveTextContent('by hand')
    expect(list).not.toHaveTextContent('alpha')
    expect(list).not.toHaveTextContent('gamma')
    expect(screen.getByRole('button', { name: 'Filter: No project' })).toBeInTheDocument()
    expect(localStorage.getItem('sessionbay-project-filter')).toBe('')
  })

  it('offers "No project" only while something is in it', async () => {
    world.snapshot = two({ needs_you: [] })
    world.snapshot.sessions = world.snapshot.sessions.filter(({ project }) => project)
    await show()
    await openFilter('All sessions')
    expect(screen.queryByRole('menuitemradio', { name: /^No project/ })).toBeNull()
  })

  it('a chosen "No project" that has drained says so, and offers all again', async () => {
    projectChoice.set('')
    world.snapshot = two({ needs_you: [] })
    world.snapshot.sessions = world.snapshot.sessions.filter(({ project }) => project)
    const { list } = await show()
    expect(screen.getByRole('button', { name: 'Filter: No project' })).toBeInTheDocument()
    expect(list).toHaveTextContent('Nothing runs outside a project.')
  })

  it('a remembered project that is gone means all', async () => {
    projectChoice.set('gone')
    world.snapshot = two()
    const { list } = await show()
    expect(screen.getByRole('button', { name: 'Filter: All sessions' })).toBeInTheDocument()
    expect(names(list)).toHaveLength(2)
  })

  it('is no part of anything with fewer than two projects', async () => {
    projectChoice.set('shop')
    world.snapshot = two({ projects: projects.slice(0, 1) })
    const { list } = await show()
    expect(screen.queryByRole('button', { name: /^Filter/ })).toBeNull()
    expect(names(list)).toHaveLength(2)
  })

  it('goes together with the server, and X clears both', async () => {
    const source = onTwo()
    more.source = { ...source, sessions: source.sessions!.map((one) => ({ ...one, session: { ...one.session, project: one.ref.endsWith('alpha') ? 'shop' : 'site' } })) }
    world.snapshot = snapshotOf([], { projects })
    const { list } = await show()
    await openFilter('All sessions')
    fireEvent.click(screen.getByRole('menuitemradio', { name: /^shop/ }))
    await openFilter('shop')
    fireEvent.click(screen.getByRole('menuitemradio', { name: /attic/ }))
    expect(screen.getByRole('button', { name: 'Filter: shop on attic' })).toBeInTheDocument()
    expect(list).toHaveTextContent('Nothing runs in shop on attic.')
    expect(screen.getByText('1 more needs you')).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Show all sessions' }))
    expect(screen.getByRole('button', { name: 'Filter: All sessions' })).toBeInTheDocument()
  })
})

describe('the list of sessions', () => {
  it('shows what waits on top with its question, then what rests, groups together', async () => {
    const { list } = await show('/sessions/beta')
    expect(names(list)).toEqual([['Needs you', 'gamma'], ['Idle', 'alpha', 'beta', 'delta']])
    expect(row(list, 'gamma')).toHaveTextContent(/^needs you.*Which rounding\?$/)
    expect(row(list, 'gamma')).toHaveAttribute('href', '/sessions/gamma?view=chat')
    expect(row(list, 'beta')).toHaveTextContent('Edit queue.py')
    expect(row(list, 'beta')).toHaveAttribute('aria-current', 'page')
    expect(row(list, 'delta')).toHaveTextContent('paused')
    const open = within(list).getByRole('region', { name: 'Idle' })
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

  const asking = () => {
    const next = usual()
    return { ...next, needs_you: [...next.needs_you, waitOf({ key: 'alpha asks', ledger_id: 'alpha' })] }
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
    snapshotNow(asking())
    expect(row(list, 'alpha').closest('section[aria-label="Needs you"]')).not.toBeNull()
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

describe('folding', () => {
  const KEY = 'sessionbay-folds'
  const chevron = (name: string) => screen.getByRole('button', { name: new RegExp(`^(Minimize|Expand) ${name}$`) })
  const led = (more = {}) =>
    snapshotOf([session('lead', 1), session('h1', 2, { helper_of: 'lead' }), session('h2', 3, { helper_of: 'lead', activity: 'working' })], {
      groups: [groupOf('parent_session:lead', ['lead', 'h1', 'h2'], { kind: 'parent_session', title: 'lead' })], ...more,
    })
  it('folds a section, keeps its count, and remembers it', async () => {
    const { list } = await show()
    const title = within(list).getByRole('button', { name: /^Idle\s*3$/ })
    fireEvent.click(title)
    expect(title).toHaveAttribute('aria-expanded', 'false')
    expect(title).toHaveTextContent('Idle3')
    expect(names(list)).toEqual([['Needs you', 'gamma'], ['Idle']])
    expect(JSON.parse(localStorage.getItem(KEY)!)).toEqual(['section idle'])
  })

  it('makes one line of a group, with what is inside, and the open look where the open session is', async () => {
    const { list } = await show('/sessions/beta')
    fireEvent.click(within(list).getByRole('button', { name: 'photos' }))
    const line = within(list).getByRole('button', { name: /^photos.*2 idle/ })
    expect(line).toHaveClass('bg-accent')
    expect(row(list, 'alpha')).toBeNull()
    expect(within(line).getByTitle('2 idle')).toBeInTheDocument()
    expect(JSON.parse(localStorage.getItem(KEY)!)).toEqual(['group photos'])
  })

  it('has a lead with a chevron and those it started under it, dimmed where their state is another', async () => {
    world.snapshot = led()
    const { list } = await show()
    expect(within(list).queryByRole('button', { name: 'lead' })).toBeNull()
    expect(names(list)).toEqual([['Live', 'lead', 'h1', 'h2']])
    const dimmed = [...list.querySelectorAll('[data-dimmed]')].map((el) => el.getAttribute('data-session'))
    expect(dimmed).toEqual(['lead', 'h1'])
    expect(row(list, 'h1').closest('[data-row]')).toHaveClass('ml-9')
    act(() => chevron('lead').focus())
    fireEvent.click(chevron('lead'))
    expect(row(list, 'h1')).toBeNull()
    expect(row(list, 'lead')).toHaveAttribute('href', '/sessions/lead')
    expect(row(list, 'lead').closest('[data-row]')).toHaveTextContent('1 live, 2 idle')
    expect(chevron('lead')).toHaveAttribute('aria-expanded', 'false')
    expect(chevron('lead')).toHaveFocus()
  })

  it('stays folded when the group moves to another section, which is amber then', async () => {
    world.snapshot = led()
    const { list } = await show()
    fireEvent.click(chevron('lead'))
    snapshotNow(led({ needs_you: [waitOf({ ledger_id: 'h1' })] }))
    const needs = within(list).getByRole('region', { name: 'Needs you' })
    expect(within(needs).getByRole('link', { name: /lead/ }).closest('[data-row]')).toHaveClass('bg-warning-soft')
    expect(row(list, 'h1')).toBeNull()
  })

  it('goes with the arrows from a row to its chevron and back, and to its menu', async () => {
    world.snapshot = led()
    const { list } = await show()
    const key = (name: string) => fireEvent.keyDown(document.activeElement!, { key: name })
    expect(list.querySelectorAll('[tabindex="0"]')).toHaveLength(1)
    act(() => row(list, 'lead').focus())
    key('ArrowLeft')
    expect(chevron('lead')).toHaveFocus()
    key('ArrowRight')
    expect(row(list, 'lead')).toHaveFocus()
    key('ArrowRight')
    expect(document.activeElement).toHaveAccessibleName('Actions for lead')
    key('ArrowLeft')
    expect(row(list, 'lead')).toHaveFocus()
    key('ArrowDown')
    expect(row(list, 'h1')).toHaveFocus()
  })

  it('indents two levels, and says the level of what is deeper', async () => {
    const below = (id: string, minute: number, under: string) => session(id, minute, { under, parent_id: under })
    const chain = [session('lead', 1), below('worker', 2, 'lead'), below('deep', 3, 'worker'), below('deeper', 4, 'deep')]
    world.snapshot = snapshotOf(chain, { groups: [groupOf('parent_session:lead', ['lead', 'worker', 'deep', 'deeper'], { kind: 'parent_session', title: 'lead' })] })
    const { list } = await show()
    const indent = (id: string) => row(list, id).closest('[data-row]')!.className.match(/\bml-\S+/)?.[0]
    expect(['lead', 'worker', 'deep', 'deeper'].map(indent)).toEqual([undefined, 'ml-9', 'ml-[3.125rem]', 'ml-[3.125rem]'])
    expect(list.querySelectorAll('[data-depth]')).toHaveLength(1)
    const mark = row(list, 'deeper').querySelector('[data-depth="3"]')!
    expect(mark).toHaveTextContent('↳3level 3, started by deep,')
    expect(mark).toHaveAttribute('title', 'lead › worker › deep › deeper')
    expect(row(list, 'deeper')).toHaveAccessibleName(/level 3, started by deep/)
  })

  it('hangs one whose starter is not of the group below the lead, and names only who started it', async () => {
    const below = (id: string, minute: number, under?: string, parent_id = under) => session(id, minute, { under, parent_id })
    // `other` is of no group, and `own` was started by one that has ended: the nearest live one above it is `deep`.
    const chain = [below('lead', 1), below('other', 2, 'lead'), below('deep', 3, 'other'), below('low', 4, 'deep'), below('own', 5, 'low', 'ended')]
    world.snapshot = snapshotOf(chain, { groups: [groupOf('parent_session:lead', ['lead', 'deep', 'low', 'own'], { kind: 'parent_session', title: 'lead' })] })
    const { list } = await show()
    const indent = (id: string) => row(list, id).closest('[data-row]')!.className.match(/\bml-\S+/)?.[0]
    expect(['deep', 'low', 'own'].map(indent)).toEqual(['ml-9', 'ml-[3.125rem]', 'ml-[3.125rem]'])
    const mark = row(list, 'own').querySelector('[data-depth="3"]')!
    expect(mark).toHaveAttribute('title', 'lead › other › deep › low › own')
    expect(mark).toHaveTextContent(/level 3,$/)
  })

  it('has a heading for the others of a lead that has ended', async () => {
    world.snapshot = snapshotOf([session('h1', 2), session('h2', 3)], { groups: [groupOf('parent_session:lead', ['h1', 'h2'], { kind: 'parent_session', title: 'the lead' })] })
    const { list } = await show()
    expect(within(list).getByRole('button', { name: 'the lead' })).toHaveAttribute('aria-expanded', 'true')
  })
})

describe('the title that stays at the top', () => {
  /** jsdom lays nothing out: the list starts at 0, and each section and title where it is said to. */
  function layOut(places: Record<string, { top: number; bottom: number; head?: number }>) {
    vi.spyOn(HTMLElement.prototype, 'getBoundingClientRect').mockImplementation(function (this: HTMLElement) {
      const own = places[this.dataset.title ?? '']
      const parent = places[this.closest<HTMLElement>('[data-title]')?.dataset.title ?? '']
      // A section's title button has room above it.
      const top = own?.top ?? (parent ? parent.top + (this.tagName === 'BUTTON' ? 8 : 0) : 0)
      const bottom = own?.bottom ?? (parent ? top + (parent.head ?? 24) : 0)
      return { top, bottom, left: 0, right: 0, x: 0, y: top, width: 0, height: bottom - top, toJSON: () => ({}) }
    })
  }
  const pinned = (list: HTMLElement) => list.querySelector<HTMLElement>('[data-pinned-title]')
  afterEach(() => vi.restoreAllMocks())

  it('is not there while the titles are in sight', async () => {
    const { list } = await show()
    layOut({ Idle: { top: 0, bottom: 500 } })
    fireEvent.scroll(list)
    expect(pinned(list)).toBeNull()
  })

  it('names the section whose title has left, and folds it', async () => {
    const { list } = await show()
    layOut({ Idle: { top: -100, bottom: 500 } })
    fireEvent.scroll(list)
    const title = pinned(list)!
    expect(title).toHaveAccessibleName('Minimize Idle')
    expect(title).toHaveAttribute('tabindex', '-1')
    fireEvent.click(title)
    expect(within(list).getByRole('button', { name: /^Idle/ })).toHaveAttribute('aria-expanded', 'false')
    expect(pinned(list)).toBeNull()
  })

  it('names the group inside it once the group\u2019s own line is covered, and folds only that', async () => {
    const { list } = await show()
    layOut({ Idle: { top: -200, bottom: 500 }, photos: { top: -100, bottom: 400 } })
    fireEvent.scroll(list)
    expect(pinned(list)).toHaveAccessibleName('Minimize photos')
    fireEvent.click(pinned(list)!)
    expect(within(list).getByRole('button', { name: /^photos/ })).toHaveAttribute('aria-expanded', 'false')
    expect(within(list).getByRole('button', { name: /^Idle/ })).toHaveAttribute('aria-expanded', 'true')
  })
})

describe('the pinned title of one of two batches', () => {
  afterEach(() => vi.restoreAllMocks())

  it('lands at the batch that it stood for', async () => {
    const initial = session('first', 0)
    world.snapshot = snapshotOf([initial])
    const { list } = await show()
    fireEvent.pointerMove(list, { pointerType: 'mouse' })
    const early = [session('one-a', 1), session('one-b', 2)]
    const late = [session('one-c', 3), session('one-d', 4)]
    snapshotNow(snapshotOf([initial, ...early], { groups: [groupOf('one', ['one-a', 'one-b'])] }))
    snapshotNow(snapshotOf([initial, ...early, ...late], { groups: [groupOf('one', ['one-a', 'one-b', 'one-c', 'one-d'])] }))
    const batches = () => within(list).getAllByRole('region', { name: 'one' })
    expect(batches()).toHaveLength(2)
    // Only the title of the second batch has left at the top.
    const second = batches()[1]
    vi.spyOn(HTMLElement.prototype, 'getBoundingClientRect').mockImplementation(function (this: HTMLElement) {
      const [top, bottom] = this === second ? [-100, 400] : this.parentElement === second ? [-100, -76] : [0, 0]
      return { top, bottom, left: 0, right: 0, x: 0, y: top, width: 0, height: bottom - top, toJSON: () => ({}) }
    })
    fireEvent.scroll(list)
    fireEvent.click(list.querySelector('[data-pinned-title]')!)
    expect(within(batches()[1]).getByRole('button', { name: /^one/ })).toHaveFocus()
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
    expect(at()).toBe('Idle')
    key('ArrowDown')
    expect(at()).toBe('photos')
    key('End')
    expect(at()).toBe('delta')
    key('ArrowUp')
    expect(at()).toBe('beta')
    key('b')
    expect(at()).toBe('beta')
    key('ArrowRight')
    expect(document.activeElement).toHaveAccessibleName('Actions for beta')
    key('ArrowLeft')
    expect(at()).toBe('beta')
    key('Home')
    expect(at()).toBe('Needs you')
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
  const before = [['Needs you', 'gamma'], ['Idle', 'alpha', 'beta', 'delta']]
  const moved = [['Needs you', 'gamma', 'alpha', 'beta'], ['Idle', 'delta']]

  it('shows new quiet sessions when a newer snapshot arrives under a stationary pointer', async () => {
    world.snapshot = snapshotOf([session('old', 1)])
    const { list } = await show()
    fireEvent.pointerMove(list, { pointerType: 'mouse' })
    snapshotNow(snapshotOf([session('new', 2)]))
    expect(names(list)).toEqual([['Idle', 'new']])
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
    fireEvent.pointerLeave(list, { pointerType: 'mouse' })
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
    expect(names(list)).toEqual([['Idle', 'first'], ['New sessions', 'one-a', 'one-b', 'two-a', 'two-b', 'one-c', 'one-d']])
  })

  it('waits with a move until the pointer leaves, and tells the news in place', async () => {
    world.snapshot = after()
    const { list } = await show()
    fireEvent.pointerMove(list, { pointerType: 'mouse' })
    snapshotNow(usual())
    expect(names(list)).toEqual(moved)
    expect(row(list, 'beta')).toHaveTextContent('Edit queue.py')
    fireEvent.pointerLeave(list, { pointerType: 'mouse' })
    expect(names(list)).toEqual(before)
  })

  it.each(['touch', 'pen'])('waits with a move until a tap by %s is over', async (pointerType) => {
    world.snapshot = after()
    const { list } = await show()
    vi.useFakeTimers()
    fireEvent.pointerDown(row(list, 'beta'), { pointerType })
    snapshotNow(usual())
    expect(names(list)).toEqual(moved)
    fireEvent.pointerLeave(list, { pointerType })
    expect(names(list)).toEqual(moved) // the click is still to come
    act(() => void vi.advanceTimersByTime(TAP_MS))
    expect(names(list)).toEqual(before)
  })

  it('moves at once when the finger scrolls instead', async () => {
    world.snapshot = after()
    const { list } = await show()
    fireEvent.pointerDown(row(list, 'beta'), { pointerType: 'touch' })
    snapshotNow(usual())
    expect(names(list)).toEqual(moved)
    fireEvent.pointerCancel(list, { pointerType: 'touch' })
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

  it('moves a folded group up for a new wait, without opening it', async () => {
    const all = ['lead', 'h1']
    const now = snapshotOf(all.map((id, i) => session(id, i, i ? { helper_of: 'lead' } : {})), { groups: [groupOf('g', all)] })
    world.snapshot = now
    const { list } = await show()
    fireEvent.click(within(list).getByRole('button', { name: /^g$/ }))
    fireEvent.pointerMove(list, { pointerType: 'mouse' })
    snapshotNow({ ...now, needs_you: [waitOf({ ledger_id: 'h1' })] })
    const needs = within(list).getByRole('region', { name: 'Needs you' })
    expect(within(needs).getByRole('button', { name: /^g.*1 needs you, 1 idle/ })).toHaveAttribute('aria-expanded', 'false')
    expect(row(list, 'h1')).toBeNull()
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

  it('a tap finds the row where the finger came down, also when the order is due to change', async () => {
    const start = Date.now()
    // What happened within the last minute is in the order of the start, and all else has the last active first.
    const young = (id: string, seconds: number) => make({ id, name: id, created_at: new Date(start - seconds * 1000).toISOString() })
    world.snapshot = snapshotOf([young('first', 50), young('second', 40)])
    const { list } = await show()
    vi.useFakeTimers({ now: start })
    expect(names(list)).toEqual([['Idle', 'first', 'second']])
    fireEvent.pointerDown(row(list, 'first'), { pointerType: 'touch', isPrimary: true })
    vi.setSystemTime(start + 30_000)
    fireEvent.pointerUp(row(list, 'first'), { pointerType: 'touch', isPrimary: true })
    fireEvent.pointerLeave(list, { pointerType: 'touch' })
    act(() => row(list, 'first').focus())
    expect(names(list)).toEqual([['Idle', 'first', 'second']])
    act(() => void vi.advanceTimersByTime(TAP_MS))
    expect(names(list)).toEqual([['Idle', 'second', 'first']])
  })

  it('a tap that takes the focus away does not let the rows move before its click', async () => {
    world.snapshot = after()
    const { list } = await show()
    vi.useFakeTimers()
    act(() => row(list, 'delta').focus())
    fireEvent.pointerDown(row(list, 'beta'), { pointerType: 'touch', isPrimary: true })
    act(() => row(list, 'delta').blur())
    snapshotNow(usual())
    expect(names(list)).toEqual(moved)
    fireEvent.pointerLeave(list, { pointerType: 'touch' })
    act(() => void vi.advanceTimersByTime(TAP_MS))
    expect(names(list)).toEqual(before)
  })
})

describe('with several servers', () => {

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
    expect(screen.queryByText('Active sessions')).toBeNull()
    await openFilter('All sessions')
    expect(screen.getByRole('menuitemradio', { name: /attic.*1\s*needs you/ })).toBeInTheDocument()
    fireEvent.click(screen.getByRole('menuitemradio', { name: /workshop/ }))
    expect(names(list)).toEqual([['Idle', 'alpha', 'beta']])
    expect(localStorage.getItem('sessionbay-server-filter')).toBe('')
    expect(screen.getByText('1 more needs you')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Filter: workshop' })).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Show all' }))
    expect(names(list)[0]).toEqual(['Needs you', 'gamma'])
  })

  it('a filter for a server that is gone hides nothing', async () => {
    filterChoice.set('k9')
    more.source = onTwo()
    const { list } = await show()
    expect(names(list)).toHaveLength(2)
  })

  it('the sessions of one that does not answer stay, without a claim to wait', async () => {
    more.source = onTwo(false)
    const { list } = await show()
    expect(names(list)).toEqual([['Idle', 'alpha', 'beta'], ['Out of reach', 'gamma', 'delta']])
    expect(row(list, 'gamma')).toHaveTextContent(/Last seen/)
  })

  it('the button marks one that is offline, and an empty one offers a start', async () => {
    more.source = { ...onTwo(), servers: ['', 'k1', 'k2', 'k3'].map((key, i) => ({ key, name: ['workshop', 'attic', 'garage', 'boathouse'][i], online: i < 3, listed: true })) }
    const { list } = await show()
    await openFilter('All sessions, a server is offline')
    expect(screen.getByRole('menuitemradio', { name: /boathouse.*offline/ })).toBeInTheDocument()
    fireEvent.click(screen.getByRole('menuitemradio', { name: /garage/ }))
    await waitFor(() => expect(list).toHaveTextContent('Nothing runs on garage.'))
    fireEvent.click(screen.getByRole('button', { name: 'Start one there' }))
    expect(onNew).toHaveBeenCalledWith('k2')
    fireEvent.click(screen.getByRole('button', { name: 'Show all sessions' }))
    expect(names(list)).toHaveLength(2)
  })
})

describe('with a connected server, as the shell tells of it', () => {
  const KEY = 'kf3x9a'
  const both = () => mergeSnapshots(usual(), [adoptSnapshot(KEY, snapshotOf([session('alpha', 5), session('faraway', 6), session('helper', 7, { helper_of: 'faraway' })], {
    groups: [groupOf('photos', ['alpha', 'faraway', 'helper'])], needs_you: [waitOf({ key: 'x', ledger_id: 'alpha' }), waitOf({ key: 'y', name: 'by hand', outside: true })],
  }))])
  const server = (more: Partial<ServerStatus> = {}): ServerStatus => ({ key: KEY, name: 'attic', address: 'box', state: 'online', listed: true, ...more })
  const item = (list: HTMLElement, ref: string) => list.querySelector<HTMLElement>(`[data-item="${ref}"]`)!
  const refs = (list: HTMLElement) => [...list.querySelectorAll<HTMLElement>(ROWS)].map((el) => el.dataset.item)
  beforeEach(() => {
    retry.mockReset()
    world.servers = [server()]
    world.snapshot = both()
  })

  it('has the sessions of both, each with its server, also where names and groups are the same', async () => {
    const { list } = await show(`/sessions/${KEY}~faraway`)
    expect(refs(list)).toEqual(['gamma', `${KEY}~alpha`, `${KEY}~faraway`, `${KEY}~helper`, 'alpha', 'beta', 'delta'])
    expect(item(list, 'alpha')).toHaveTextContent(/on workshop/)
    expect(item(list, `${KEY}~alpha`)).toHaveTextContent(/on attic/)
    expect(item(list, `${KEY}~alpha`)).toHaveAttribute('href', `/sessions/${KEY}~alpha?view=chat`)
    expect(item(list, `${KEY}~faraway`)).toHaveAttribute('aria-current', 'page')
    expect(within(list).getByText('by hand').closest('[title]')).toHaveTextContent(/on attic/)
  })

  it('is filtered by it', async () => {
    const { list } = await show()
    await openFilter('All sessions')
    fireEvent.click(screen.getByRole('menuitemradio', { name: /attic/ }))
    expect(refs(list)).toEqual([`${KEY}~alpha`, `${KEY}~faraway`, `${KEY}~helper`])
    expect(screen.getByText('1 more needs you')).toBeInTheDocument()
    await openFilter('attic')
    fireEvent.click(screen.getByRole('menuitemradio', { name: /workshop/ }))
    expect(refs(list)).toEqual(['gamma', 'alpha', 'beta', 'delta'])
  })

  it('claims nothing of what waits on a server that is away', async () => {
    world.servers = [server({ state: 'offline', problem: 'the key was refused' })]
    const { list } = await show()
    expect(names(list)[0]).toEqual(['Needs you', 'gamma'])
    expect(screen.queryByText(/refused/)).toBeNull() // not before that one is chosen
    await openFilter('All sessions, a server is offline')
    fireEvent.click(screen.getByRole('menuitemradio', { name: /attic/ }))
    expect(screen.getByText(/refused/)).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Try attic again' })).toBeInTheDocument()
  })

  it('tries a server again from the menu of the filter, which stays open', async () => {
    world.servers = [server({ state: 'offline' })]
    await show()
    await openFilter('All sessions, a server is offline')
    fireEvent.click(screen.getByRole('menuitem', { name: 'Try attic again' }))
    expect(retry).toHaveBeenCalledExactlyOnceWith('kf3x9a')
    expect(screen.getByRole('menu')).toBeInTheDocument()
    world.servers = [server({ state: 'connecting', problem: 'it does not answer' })]
    act(() => { world.snapshot = { ...world.snapshot! }; told.tell() })
    const trying = screen.getByRole('menuitem', { name: 'Trying attic…' })
    fireEvent.click(trying)
    expect(trying).toHaveAttribute('aria-disabled', 'true')
    expect(retry).toHaveBeenCalledOnce()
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

describe('the menu of a group', () => {
  const openMenu = async (list: HTMLElement, name: string) => {
    fireEvent.keyDown(within(list).getByRole('button', { name: `Actions for ${name}` }), { key: 'Enter' })
    return screen.findByRole('menu')
  }
  const items = (menu: HTMLElement) => within(menu).getAllByRole('menuitem').map((item) => item.textContent)
  const led = () =>
    snapshotOf([session('lead', 1), session('h1', 2, { helper_of: 'lead' })], {
      groups: [groupOf('parent_session:lead', ['lead', 'h1'], { kind: 'parent_session', title: 'lead' })],
    })

  it('starts a session there from the line of a group', async () => {
    const { list } = await show()
    fireEvent.click(within(await openMenu(list, 'photos')).getByRole('menuitem', { name: 'New session here' }))
    expect(onNew).toHaveBeenCalledWith('', 'photos')
  })

  it('is in the menu of the lead while its group is unfolded, and on the line once it is folded', async () => {
    world.snapshot = led()
    const { list } = await show()
    expect(within(list).getAllByRole('button', { name: 'Actions for lead' })).toHaveLength(1)
    const menu = await openMenu(list, 'lead')
    expect(items(menu)).toContain('End session')
    expect(items(menu)).toContain('New session here')
    fireEvent.keyDown(menu, { key: 'Escape' })
    await waitFor(() => expect(screen.queryByRole('menu')).toBeNull())
    fireEvent.click(screen.getByRole('button', { name: 'Minimize lead' }))
    expect(items(await openMenu(list, 'lead'))).not.toContain('End session')
    fireEvent.click(screen.getByRole('menuitem', { name: 'New session here' }))
    expect(onNew).toHaveBeenCalledWith('', 'parent_session:lead')
  })

  it('names the server of the group by its own key, and is gone while that does not answer', async () => {
    const there = () => mergeSnapshots(snapshotOf([]), [adoptSnapshot('kf3x9a', snapshotOf([session('a', 1), session('b', 2)], { groups: [groupOf('name:x', ['a', 'b'], { title: 'x' })] }))])
    world.servers = [{ key: 'kf3x9a', name: 'attic', address: 'box', state: 'online', listed: true }]
    world.snapshot = there()
    const { list } = await show()
    fireEvent.click(within(await openMenu(list, 'x')).getByRole('menuitem', { name: 'New session here' }))
    expect(onNew).toHaveBeenCalledWith('kf3x9a', 'name:x')
    world.servers = [{ key: 'kf3x9a', name: 'attic', address: 'box', state: 'offline', listed: true }]
    await snapshotNow(there())
    expect(within(list).queryByRole('button', { name: 'Actions for x' })).toBeNull()
  })

  it('moves a session to a group from its menu', async () => {
    calls.move.mockResolvedValue({})
    world.snapshot = snapshotOf([session('alpha', 1, { group_key: 'photos' }), session('beta', 2)], { groups: [groupOf('photos', ['alpha', 'beta'])] })
    const { list } = await show()
    fireEvent.click(within(await openMenu(list, 'alpha')).getByRole('menuitem', { name: 'Move to group...' }))
    const dialog = await screen.findByRole('dialog')
    expect(within(dialog).getByLabelText('Group')).toHaveValue('photos')
    fireEvent.change(within(dialog).getByLabelText('Group'), { target: { value: 'none' } })
    fireEvent.click(within(dialog).getByRole('button', { name: 'Move' }))
    await waitFor(() => expect(calls.move).toHaveBeenCalledWith('alpha', 'none'))
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
  })
})
