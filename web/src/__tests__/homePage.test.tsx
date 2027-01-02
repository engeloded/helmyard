import { describe, it, expect, vi, afterEach, beforeEach } from 'vitest'
import { screen, fireEvent, within, waitFor } from '@testing-library/react'
import type { SessionListQuery } from '../api/types'
import { stubScreen } from './screen'
import { summarize } from '../components/YardSummary'
import { filterChoice } from '../hooks/useServerFilter'
import { calls, groupOf, historyOf, homeOf, make, renderHome, resetWorld, snapshotOf, waitOf, world } from './homeHarness'

const overviewErrors = vi.hoisted(() => ({ snapshot: null as string | null, home: '' }))
vi.mock('../api/client', async () => {
  const { world } = await import('./homeWorld')
  const { calls } = await import('./homeWorld')
  return {
    getHome: () => overviewErrors.home ? Promise.reject(new Error(overviewErrors.home)) : Promise.resolve(world.home),
    getRemote: () => Promise.reject(new Error('no remote access')),
    getFolderChoices: () => world.choices(),
    getHistory: (query: SessionListQuery, server?: string) => { calls.history(query, server); return Promise.resolve(world.history(query)) },
    listRecovery: () => Promise.resolve(world.recovery),
    getAgents: () => Promise.resolve(world.agents),
    getAgentConfig: () => Promise.resolve(world.agentConfig),
    getAgentModels: (agent: string) => world.modelsOf(agent),
    resumeSession: (id: string) => calls.resume(id),
    killSession: (id: string) => calls.kill(id),
    deleteSession: (id: string) => calls.remove(id),
    launchSession: (request: unknown, server?: string) => (server ? calls.launch(request, server) : calls.launch(request)),
    dropProgress: (progress: unknown) => calls.dropProgress(progress),
  }
})
vi.mock('../routes/shellContext', async () => {
  const { calls, world } = await import('./homeWorld')
  return {
    useShell: () => ({ servers: world.servers, selfName: 'laptop', snapshot: world.snapshot, healthz: world.healthz, toast: world.toast, error: overviewErrors.snapshot, loading: false, openPalette: calls.palette }),
  }
})

beforeEach(() => {
  localStorage.clear()
  filterChoice.recall()
  resetWorld()
  overviewErrors.snapshot = null
  overviewErrors.home = ''
  Object.values(calls).forEach((call) => call.mockReset())
})

afterEach(() => vi.unstubAllGlobals())

function renderSessions() {
  stubScreen(1440)
  return renderHome('/sessions')
}

it('leaves quota out of session cards', async () => {
  const session = make({ id: 'a', label: 'Bakery dispatch', harness: 'codex' })
  world.snapshot = snapshotOf([{ ...session, quota: [{ window: 'weekly', used_percent: 61 }] }], {
    groups: [groupOf('bakery', ['a'])],
    needs_you: [waitOf({ ledger_id: 'a', name: 'Bakery dispatch' })],
  })
  const { container } = renderHome()
  await screen.findByRole('link', { name: 'Open session Bakery dispatch' })
  expect(container.querySelector('[data-quota]')).toBeNull()
})

const rows = (region: HTMLElement) => within(region).getAllByRole('link', { name: /^Open session / }).map((link) => (link.querySelector(':scope > span:last-child') ?? link).textContent)

describe('Overview hierarchy', () => {
  it('puts welcome and urgent requests before the two columns, including when the clock is disabled', async () => {
    const at = '2026-06-27T12:00:00Z'
    world.healthz = { ...world.healthz!, clock: false }
    const ask = make({ id: 'a', label: 'checkout work' })
    const done = make({ id: 'b', label: 'email work' })
    const past = make({ id: 'c', label: 'previous work', state: 'dead' })
    world.snapshot = snapshotOf([ask, done], {
      groups: [groupOf('checkout', ['a'], { title: 'Checkout' })],
      needs_you: [
        waitOf({ ledger_id: 'a', name: 'checkout work', asks: 'plan', message: 'Review this plan', prompt: 'Plan details' }),
        waitOf({ key: 'done', ledger_id: 'b', name: 'email work', asks: 'message' }),
      ],
      progress: [{ group_key: 'checkout', session: 'a', title: 'Checkout progress', updated_at: at }],
      recovery_count: 1,
    })
    world.home = homeOf({
      recent: [past],
      projects: [{ folder: '/w/shop', name: 'Shop', live: 1, sessions: 2 }],
      activity: [{ what: 'started', name: 'Checkout', at }],
    })
    const { container } = renderHome()
    await screen.findByRole('region', { name: 'At a glance' })
    const headings = [...container.querySelectorAll('h1, section > div > h2')]
    expect(headings.map((el) => el.textContent)).toEqual([
      'Overview', 'Needs you now', 'Progress', 'Finished', 'To recover', 'Recent work', 'Projects', 'Activity', 'At a glance',
    ])
    expect(screen.getByText('Welcome back.')).toBeInTheDocument()
    expect(container.querySelector('time[data-clock]')).toBeNull()
    const needs = within(screen.getByRole('region', { name: 'Needs you now' }))
    expect(needs.getByText('Plan to review')).toBeInTheDocument()
    expect(needs.getByText('Plan details')).toBeInTheDocument()
    expect(needs.getByRole('link', { name: 'Open session checkout work' })).toHaveAttribute('href', '/sessions/a?view=chat')
  })

  it('keeps first-session setup actionable below welcome', async () => {
    world.home = homeOf({ sessions: 0 })
    renderHome()
    const action = await screen.findByRole('button', { name: 'Choose the folder, the model and the first message' })
    const welcome = screen.getByText('Welcome to SessionBay.')
    expect(welcome.compareDocumentPosition(action) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
  })

  it('shows configured pull requests before the first session', async () => {
    world.home = homeOf({ sessions: 0 })
    world.snapshot = snapshotOf([], { pulls: { ready: 0, failed: 1, running: 0, waiting: 0, review: 1, updated_at: '' } })
    renderHome()
    await screen.findByText('Welcome to SessionBay.')
    expect(within(screen.getByRole('region', { name: 'Progress' })).getByRole('link', { name: /Pull requests: 1 failed/ })).toBeInTheDocument()
  })

  it.each([null, 'Sessions could not be read.'])('keeps welcome without a snapshot (%s)', async (error) => {
    world.snapshot = null
    overviewErrors.snapshot = error
    overviewErrors.home = 'Overview details could not be read.'
    renderHome()
    expect(await screen.findByText('Welcome back.')).toBeInTheDocument()
    expect(screen.queryByText('Nothing needs your attention.')).toBeNull()
    expect(await screen.findByText(overviewErrors.home)).toHaveAttribute('role', 'alert')
    if (error) expect(screen.getByText(error)).toHaveAttribute('role', 'alert')
    else expect(screen.getByText('Loading…')).toHaveAttribute('role', 'status')
  })

  it('names an untyped dialog without assuming that it asks for permission', async () => {
    world.snapshot = snapshotOf([make({ id: 'a' })], {
      needs_you: [waitOf({ ledger_id: 'a', asks: 'dialog', prompt: 'Deliver or decline a held message?' })],
    })
    renderHome()
    const needs = within(await screen.findByRole('region', { name: 'Needs you now' }))
    expect(needs.getByText('Response needed')).toBeInTheDocument()
    expect(needs.getByText('Deliver or decline a held message?')).toBeInTheDocument()
  })

  it('keeps the hub recovery count out of a remote Overview', async () => {
    world.servers = [{ key: 'kf3x9a', name: 'my-vm', address: 'box', state: 'online' }]
    world.snapshot = snapshotOf([{ ...make({ id: 'kf3x9a~a' }), activity: 'working' }], { recovery_count: 1 })
    renderHome('/?server=kf3x9a')
    await screen.findByText('Welcome back.')
    expect(screen.getByText('1 running')).toBeInTheDocument()
    expect(screen.queryByRole('region', { name: 'To recover' })).toBeNull()
  })

  it('shows an unavailable server as unknown on Overview', async () => {
    world.servers = [{ key: 'kf3x9a', name: 'my-vm', address: 'box', state: 'offline' }]
    world.snapshot = snapshotOf([{ ...make({ id: 'kf3x9a~a' }), activity: 'working' }], {
      needs_you: [waitOf({ key: 'kf3x9a~wa', ledger_id: 'kf3x9a~a' })],
    })
    renderHome('/?server=kf3x9a')
    expect(await screen.findByText('1 out of reach')).toBeInTheDocument()
    expect(screen.getByText('Waiting status is unavailable on this server.')).toBeInTheDocument()
    expect(screen.queryByText('Nothing needs your attention.')).toBeNull()
  })

  it('links to History with the selected server from the detailed roster', async () => {
    stubScreen(1440)
    world.servers = [{ key: 'kf3x9a', name: 'my-vm', address: 'box', state: 'online' }]
    renderHome('/sessions?server=kf3x9a')
    expect(await screen.findByRole('link', { name: 'Session history' })).toHaveAttribute('href', '/history?server=kf3x9a')
    expect(screen.queryByRole('link', { name: /^Terminated$/ })).not.toBeInTheDocument()
  })
})

describe('HomePage: progress and pauses', () => {
  const at = '2026-06-27T12:00:00Z'

  it('shows the reports in a section, as text, and removes one', async () => {
    world.snapshot = snapshotOf([make({ id: 'a', label: 'alpha' }), make({ id: 'b', label: 'beta' })], {
      groups: [groupOf('g', ['a']), groupOf('h', ['b'])],
      progress: [
        {
          session: 'a', group_key: 'g', title: 'Build <b>it</b>', steps: ['plan', 'code', 'test'], current: 2, status: 'half way',
          blocker: 'CI is red', links: [{ label: 'the PR', url: 'https://x.example/1' }], updated_at: at,
        },
        { session: 'gone', group_key: 'g', title: 'Older work', updated_at: at },
      ],
    })
    calls.dropProgress.mockRejectedValue(new Error('no daemon'))
    renderHome()
    const section = await screen.findByRole('region', { name: 'Progress' })
    expect(screen.queryByRole('link', { name: 'Open session beta' })).toBeNull()
    const panel = within(section).getByRole('group', { name: 'Progress: Build <b>it</b>' })
    for (const text of ['2 of 3', 'code', 'half way', 'CI is red', /, reported/]) expect(within(panel).getByText(text)).toBeInTheDocument()
    expect(within(panel).getByRole('link', { name: 'alpha' })).toHaveAttribute('href', '/sessions/a')
    expect(panel.querySelectorAll('[data-step]')).toHaveLength(1)
    expect(within(panel).getByRole('link', { name: 'the PR' })).toHaveAttribute('rel', 'noreferrer')
    fireEvent.click(within(panel).getByRole('button', { name: 'All steps' }))
    expect(within(panel).getAllByRole('listitem').map((li) => li.getAttribute('aria-current'))).toEqual([null, 'step', null])
    expect(within(section).getByText(/Its session has ended/)).toBeInTheDocument()

    fireEvent.click(within(panel).getByRole('button', { name: /^Remove the progress/ }))
    expect(await within(panel).findByRole('alert')).toHaveTextContent('no daemon')
    expect(calls.dropProgress).toHaveBeenCalledWith(expect.objectContaining({ session: 'a', group_key: 'g' }))
  })

  it('says that a usage limit paused a session, and counts it apart', async () => {
    const paused = { window: 'weekly' as const, until: '2999-01-01T00:00:00Z', since: at }
    world.snapshot = snapshotOf([{ ...make({ id: 'a', label: 'alpha' }), paused }, make({ id: 'b' })], { groups: [groupOf('g', ['a', 'b'])] })
    renderSessions()
    expect(await screen.findByText(/^Paused by its weekly usage limit until /)).toBeInTheDocument()
    expect(screen.getByText('One is paused. One is open.')).toBeInTheDocument()
  })
})

describe('HomePage: live', () => {
  it('leads to a ticket of this server only', async () => {
    const more = { kind: 'ticket' as const, ticket_key: 'AB-1', board: 'shop' }
    world.snapshot = snapshotOf([make({ id: 'a' }), make({ id: 'abcdef~b' })], {
      groups: [groupOf('ticket:AB-1', ['a'], { ...more, title: 'Here' }), groupOf('abcdef~ticket:AB-1', ['abcdef~b'], { ...more, title: 'There' })],
    })
    renderSessions()
    expect(within(await screen.findByRole('region', { name: 'Here' })).getByRole('link', { name: 'Open ticket AB-1' })).toHaveAttribute('href', expect.stringContaining('/tasks?'))
    const there = screen.getByRole('region', { name: 'There' })
    expect(there).toHaveTextContent('AB-1')
    expect(within(there).queryByRole('link', { name: 'Open ticket AB-1' })).toBeNull()
  })

  it('shows the groups and their sessions in the order of the server', async () => {
    const one = make({ id: 'a', label: 'alpha' })
    const two = make({ id: 'b', label: 'beta' })
    const three = make({ id: 'c', label: 'gamma' })
    world.snapshot = snapshotOf([one, two, three], {
      groups: [
        groupOf('ticket:PROJ-2', ['c', 'b'], { kind: 'ticket', title: 'PROJ-2', ticket_key: 'PROJ-2', url: 'https://x.example/PROJ-2' }),
        groupOf('folder:/w', ['a'], { title: '/w' }),
      ],
    })
    renderSessions()
    const first = await screen.findByRole('region', { name: 'PROJ-2' })
    expect(rows(first)).toEqual(['gamma', 'beta'])
    expect(within(first).getByRole('link', { name: 'Open ticket PROJ-2' })).toHaveAttribute('href', 'https://x.example/PROJ-2')
    const live = screen.getByRole('region', { name: 'Live' })
    expect(within(live).getAllByRole('region').map((r) => r.getAttribute('aria-label'))).toEqual(['PROJ-2', '/w'])
    expect(within(live).getByText('3 sessions')).toBeInTheDocument()
  })

  it('hangs the helpers under their session, folds those beyond three, and leaves one that waits to its card', async () => {
    const helper = (id: string) => make({ id, label: `helper ${id}`, helper_of: 'a' } as never)
    const sessions = [make({ id: 'a', label: 'lead' }), ...['b', 'c', 'd', 'e', 'f'].map(helper)]
    world.snapshot = snapshotOf(sessions, {
      groups: [groupOf('g', ['b', 'a', 'c', 'd', 'e', 'f'])],
      needs_you: [waitOf({ ledger_id: 'f', name: 'helper f' })],
    })
    renderSessions()
    const group = await screen.findByRole('region', { name: 'g' })
    expect(rows(group)).toEqual(['lead', 'helper b', 'helper c', 'helper d'])
    fireEvent.click(within(group).getByRole('button', { name: '1 more helper' }))
    expect(rows(group)).toEqual(['lead', 'helper b', 'helper c', 'helper d', 'helper e'])
    expect(within(screen.getByRole('region', { name: 'Needs you' })).getByText('helper of lead')).toBeInTheDocument()
  })

  it('has each helper below its own session, indented twice at most and with its level', async () => {
    const one = (id: string, under: string | undefined, minute: number) => make({ id, label: id, under, parent_id: under, created_at: `2026-06-27T12:0${minute}:00Z` } as never)
    world.snapshot = snapshotOf([one('top', undefined, 0), one('a', 'top', 1), one('b', 'top', 2), one('a1', 'a', 3), one('a11', 'a1', 4)], {
      groups: [groupOf('parent_session:top', ['top', 'a', 'b', 'a1', 'a11'], { kind: 'parent_session', title: 'top' })],
    })
    renderSessions()
    const group = await screen.findByRole('region', { name: 'top' })
    expect(rows(group)).toEqual(['top', 'a', 'a1', 'a11'])
    fireEvent.click(within(group).getByRole('button', { name: '1 more helper' }))
    expect(rows(group)).toEqual(['top', 'a', 'a1', 'a11', 'b'])
    const pane = (id: string) => group.querySelector(`[data-session="${id}"]`)!
    expect(pane('a')).toHaveClass('ml-8')
    expect(pane('a1')).toHaveClass('ml-14')
    expect(pane('a11')).toHaveClass('ml-14')
    expect(group.querySelectorAll('[data-depth]')).toHaveLength(1)
    const mark = pane('a11').querySelector('[data-depth="3"]')!
    expect(mark).toHaveAttribute('title', 'top › a › a1 › a11')
    // The mark is a part of the link, above what covers the pane, and the link says the level too.
    const link = within(group).getByRole('link', { name: 'Open session a11, level 3, started by a1' })
    expect(link).toContainElement(mark as HTMLElement)
    expect(mark).toHaveClass('relative', 'z-[1]')
  })

  it('counts the level of a mark as the indent does where a group has no lead', async () => {
    const one = (id: string, under?: string) => make({ id, label: id, under, parent_id: under } as never)
    world.snapshot = snapshotOf([one('a'), one('b', 'a'), one('c', 'b'), one('d', 'c')], { groups: [groupOf('g', ['a', 'b', 'c', 'd'])] })
    renderSessions()
    const group = await screen.findByRole('region', { name: 'g' })
    expect([...group.querySelectorAll('[data-depth]')].map((mark) => `${mark.closest('[data-session]')!.getAttribute('data-session')} ${mark.getAttribute('data-depth')}`)).toEqual(['d 3'])
  })

  it('keeps what hangs under the top together, before what fell from one that waits', async () => {
    const one = (id: string, minute: number, under?: string) => make({ id, label: id, under, created_at: `2026-06-27T12:0${minute}:00Z` } as never)
    const sessions = [one('top', 0), one('mid', 1, 'top'), one('b', 2, 'top'), one('low', 3, 'mid'), one('lower', 4, 'low'), one('b1', 5, 'b')]
    const ids = sessions.map(({ id }) => id)
    const groups = [groupOf('parent_session:top', ids, { kind: 'parent_session', title: 'top' })]
    world.snapshot = snapshotOf(sessions, { groups, needs_you: [waitOf({ ledger_id: 'mid', name: 'mid' })] })
    const first = renderSessions()
    let group = await screen.findByRole('region', { name: 'top' })
    fireEvent.click(within(group).getByRole('button', { name: '1 more helper' }))
    expect(rows(group)).toEqual(['top', 'b', 'b1', 'low', 'lower'])
    first.unmount()
    // Where the top itself waits, each part that fell from it stays together too.
    world.snapshot = snapshotOf(sessions, { groups, needs_you: [waitOf({ ledger_id: 'top', name: 'top' })] })
    renderSessions()
    group = await screen.findByRole('region', { name: 'top' })
    fireEvent.click(within(group).getByRole('button', { name: '2 more helpers' }))
    expect(rows(group)).toEqual(['mid', 'low', 'lower', 'b', 'b1'])
  })

  it('keeps one below the top where the one between them is of another group, and names only who started it', async () => {
    const one = (id: string, under?: string) => make({ id, label: id, under, parent_id: under } as never)
    world.snapshot = snapshotOf([one('top'), one('mid', 'top'), one('low', 'mid')], {
      groups: [groupOf('parent_session:top', ['top', 'low'], { kind: 'parent_session', title: 'top' }), groupOf('other', ['mid'])],
    })
    renderSessions()
    const group = await screen.findByRole('region', { name: 'top' })
    expect(group.querySelector('[data-session="low"]')).toHaveClass('ml-8')
  })

  it('keeps the helpers of one that waits in the middle, which say whom they help', async () => {
    const one = (id: string, under?: string) => make({ id, label: id, under } as never)
    world.snapshot = snapshotOf([one('top'), one('mid', 'top'), one('low', 'mid'), one('lower', 'low')], {
      groups: [groupOf('parent_session:top', ['top', 'mid', 'low', 'lower'], { kind: 'parent_session', title: 'top' })],
      needs_you: [waitOf({ ledger_id: 'mid', name: 'mid' })],
    })
    renderSessions()
    const group = await screen.findByRole('region', { name: 'top' })
    expect(rows(group)).toEqual(['top', 'low', 'lower'])
    expect(group.querySelector('[data-session="low"]')).toHaveTextContent('helper of mid')
    expect(group.querySelector('[data-session="low"]')).not.toHaveClass('ml-8')
    expect(group.querySelector('[data-session="lower"]')).toHaveClass('ml-8')
  })

  it('shows only the sessions that need attention or finished', async () => {
    world.snapshot = snapshotOf([
      make({ id: 'a', label: 'asks' }), { ...make({ id: 'b', label: 'works' }), activity: 'working' },
      { ...make({ id: 'c', label: 'rests' }), activity: 'idle' }, make({ id: 'd', label: 'finished' }),
    ], {
      groups: [groupOf('g', ['a', 'b', 'c', 'd'])],
      needs_you: [waitOf({ key: 'w1', ledger_id: 'a', name: 'asks' }), waitOf({ key: 'w2', ledger_id: 'd', name: 'finished', asks: 'message' })],
    })
    renderHome()
    const needs = await screen.findByRole('region', { name: 'Needs you now' })
    const finished = screen.getByRole('region', { name: 'Finished' })
    expect(needs.compareDocumentPosition(finished) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
    expect(rows(needs)).toEqual(['asks'])
    expect(rows(finished)).toEqual(['finished'])
    expect(screen.queryByRole('link', { name: /Open session (works|rests)/ })).toBeNull()
    expect(screen.queryByRole('region', { name: 'Progress' })).toBeNull()
  })

  it('does not claim that nothing runs while every session waits', async () => {
    world.snapshot = snapshotOf([make({ id: 'a' })], { groups: [groupOf('g', ['a'])], needs_you: [waitOf({ ledger_id: 'a' })] })
    renderHome()
    await screen.findByRole('region', { name: 'Needs you now' })
    expect(screen.queryByRole('region', { name: 'Live' })).toBeNull()
    expect(screen.queryByText(/No session is running/)).toBeNull()
  })

  it('keeps the helpers of a session that waits in its group, as its helpers', async () => {
    const helper = (id: string) => make({ id, label: `helper ${id}`, helper_of: 'a' } as never)
    world.snapshot = snapshotOf([make({ id: 'a', label: 'lead' }), ...['b', 'c', 'd', 'e'].map(helper)], {
      groups: [groupOf('g', ['a', 'b', 'c', 'd', 'e'])], needs_you: [waitOf({ ledger_id: 'a', name: 'lead' })],
    })
    renderSessions()
    const group = await screen.findByRole('region', { name: 'g' })
    expect(rows(group)).toEqual(['helper b', 'helper c', 'helper d'])
    expect(within(group).getAllByText('helper of lead')).toHaveLength(3)
    expect(within(group).getByRole('button', { name: '1 more helper' })).toBeInTheDocument()
  })

  it('has the actions of a session that waits on its card, which do not open it', async () => {
    world.snapshot = snapshotOf([make({ id: 'a', label: 'asks' })], { groups: [groupOf('g', ['a'])], needs_you: [waitOf({ ledger_id: 'a', name: 'asks' })] })
    const { router } = renderHome()
    const menu = await screen.findByRole('button', { name: 'Actions for asks' })
    expect(menu.closest('a')).toBeNull()
    fireEvent.keyDown(menu, { key: 'Enter' })
    fireEvent.click(await screen.findByRole('menuitem', { name: 'End session' }))
    expect(await screen.findByRole('dialog')).toBeInTheDocument()
    expect(router.state.location.pathname).toBe('/')
  })

  it('shows the latest output of a session, only ever as text', async () => {
    world.snapshot = snapshotOf(
      [
        make({ id: 'a', label: 'ran', latest: { verb: 'run', text: 'npm test' } } as never),
        make({ id: 'b', label: 'said', latest: { text: '<img src=x> done' } } as never),
        make({ id: 'c', label: 'silent' }),
      ],
      { groups: [groupOf('g', ['a', 'b', 'c'])] },
    )
    const { container } = renderSessions()
    await screen.findByRole('region', { name: 'g' })
    expect([...container.querySelectorAll('[data-latest]')].map((p) => p.textContent)).toEqual(['Run npm test', '<img src=x> done'])
    expect(container.querySelector('img')).toBeNull()
  })

  it('says first what needs the user', () => {
    const live = (count: number) => Array.from({ length: count }, (_, i) => make({ id: `${i}` }))
    const said = (count: number, ...waits: string[]) =>
      summarize({ sessions: live(count), needs_you: waits.map((id) => waitOf({ key: id, ledger_id: id })) }).join(' ')
    expect(said(7, '0', '1')).toBe('Two sessions need you. Five are open.')
    expect(said(2, '0')).toBe('One session needs you. One is open.')
    expect(said(1, '0', '0')).toBe('One session needs you. ')
    expect(said(12)).toBe('Nothing needs you. 12 are open.')
    expect(said(0)).toBe('Nothing needs you. No session is live.')
  })

  it('says how the others stand', () => {
    const sessions = [
      make({ id: 'ask' }), make({ id: 'done' }), make({ id: 'done too' }), { ...make({ id: 'runs' }), activity: 'working' as const },
      { ...make({ id: 'rests' }), activity: 'idle' as const }, make({ id: 'shell' }),
    ]
    const waits = [waitOf({ key: '1', ledger_id: 'ask' }), waitOf({ key: '2', ledger_id: 'done', asks: 'message' }), waitOf({ key: '3', ledger_id: 'done too', asks: 'message' })]
    expect(summarize({ sessions, needs_you: waits })).toEqual(['One session needs you.', 'Two have finished. One is running. One is idle. One is open.'])
    expect(summarize({ sessions: [], needs_you: [waitOf({ key: 'far', asks: 'message', outside: true })] })).toEqual(['Nothing needs you.', 'One has finished.'])
  })

  it('calls nothing running on a server that is away', async () => {
    world.servers = [{ key: 'kf3x9a', name: 'my-vm', address: 'box', state: 'offline' }]
    world.snapshot = snapshotOf([{ ...make({ id: 'kf3x9a~s1', label: 'far' }), activity: 'working' }], { groups: [groupOf('g', ['kf3x9a~s1'])] })
    renderSessions()
    const group = await screen.findByRole('region', { name: 'g' })
    expect(within(group).getByTitle('not known')).toBeInTheDocument()
    expect(within(group).queryByTitle('running')).toBeNull()
    expect(screen.getByText('One is out of reach.')).toBeInTheDocument()
  })

  it('counts questions alone as waiting, and keeps what finished apart', async () => {
    const sessions = [make({ id: 'ask', label: 'asker' }), make({ id: 'd1', label: 'one' }), make({ id: 'd2', label: 'two' }), make({ id: 'idle', label: 'idle' })]
    world.snapshot = snapshotOf(sessions, {
      // An older server counts the finished ones too.
      groups: [groupOf('g', ['ask', 'd1', 'd2', 'idle'], { needs_you: 3 })],
      needs_you: [
        waitOf({ key: '1', ledger_id: 'ask', name: 'asker' }),
        waitOf({ key: '2', ledger_id: 'd1', name: 'one', asks: 'message' }),
        waitOf({ key: '3', ledger_id: 'd2', name: 'two', asks: 'message' }),
        waitOf({ key: '4', ledger_id: 'ask', name: 'asker', asks: 'message' }),
      ],
    })
    renderHome()
    expect(within(await screen.findByRole('region', { name: 'Needs you now' })).getByText('1')).toBeInTheDocument()
    expect(within(screen.getByRole('region', { name: 'Finished' })).getByText('2 unseen')).toBeInTheDocument()
    expect(document.title).toMatch(/^\(1\) /)
  })

  it('never calls a session live or fine whose agent has ended', () => {
    const over = (id: string, exit_code?: number) => make({ id, agent_exited: true, exit_code })
    const said = (sessions: ReturnType<typeof make>[], ...waits: string[]) => summarize({ sessions, needs_you: waits.map((id) => waitOf({ key: id, ledger_id: id })) }).join(' ')
    expect(said([over('a', 1)])).toBe('One agent has failed. No session is live.')
    expect(said([over('a', 1), make({ id: 'b' })])).toBe('One agent has failed. One is open.')
    expect(said([over('a', 1), make({ id: 'b' }), make({ id: 'c' })], 'b')).toBe('One session needs you. One has failed. One is open.')
    expect(said([over('a', 0), over('b', 130), over('c')])).toBe('Nothing needs you. Three have ended.')
  })

  it('shows in its list that an agent ended, and with what', async () => {
    world.snapshot = snapshotOf([make({ id: 'a', label: 'broken', agent_exited: true, exit_code: 3 })], { groups: [groupOf('g', ['a'])] })
    renderSessions()
    const region = await screen.findByRole('region', { name: 'g' })
    expect(within(region).getByText('agent ended, status 3')).toBeInTheDocument()
    expect(within(region).queryByTitle('running')).toBeNull()
    expect(screen.getByText('1 ended')).toBeInTheDocument()
  })

  it('shows a helper whose session is in another group as a row of its own', async () => {
    const lead = make({ id: 'a', label: 'lead' })
    const help = make({ id: 'b', label: 'helping', helper_of: 'a' } as never)
    world.snapshot = snapshotOf([lead, help], { groups: [groupOf('one', ['a']), groupOf('two', ['b'])] })
    renderSessions()
    const two = await screen.findByRole('region', { name: 'two' })
    expect(rows(two)).toEqual(['helping'])
    expect(within(two).getByText('helper of lead')).toBeInTheDocument()
  })

  it('links a wait to its session, and shows the folder of one from outside', async () => {
    world.snapshot = snapshotOf([], {
      needs_you: [
        waitOf({ key: 'in', name: 'inside', ledger_id: 'a' }),
        waitOf({ key: 'start', name: 'starting', ledger_id: 'b', asks: 'dialog', in_terminal: true }),
        waitOf({ key: 'out', name: 'elsewhere', cwd: '/srv/other', outside: true }),
      ],
    })
    renderHome()
    const zone = await screen.findByRole('region', { name: 'Needs you now' })
    expect(within(zone).getByRole('link', { name: /inside/ })).toHaveAttribute('href', '/sessions/a?view=chat')
    // Chat cannot take this answer.
    expect(within(zone).getByRole('link', { name: /starting/ })).toHaveAttribute('href', '/sessions/b')
    expect(within(zone).queryByRole('link', { name: /elsewhere/ })).toBeNull()
    expect(within(zone).getByText('/srv/other')).toBeInTheDocument()
  })

  it('says what to do when nothing runs, and how to install missing hooks', async () => {
    world.healthz = { status: 'ok', hooks: { claude: false, codex: false } }
    renderHome()
    expect(await screen.findByText(/No session is running/)).toBeInTheDocument()
    const warning = await screen.findByText(/are not installed/)
    expect(warning).toHaveTextContent('claude')
    expect(warning).toHaveTextContent('Install them in the Settings')
    expect(warning).not.toHaveTextContent('codex')
  })
})

describe('HomePage: work that ended', () => {
  const past = (more: object) => ({ ...make({ id: 'd', label: 'done', state: 'dead', resumable: true }), ...more })

  it('shows how each ended with its last message, and resumes one with a click', async () => {
    calls.resume.mockResolvedValue({ session: { id: 'd' } })
    world.home = homeOf({ recent: [past({ last_message: '<b>All</b> done.', end: { outcome: 'crashed', exit_code: 1, at: new Date().toISOString() } })] })
    const { router } = renderHome()
    const recent = await screen.findByRole('region', { name: 'Recent work' })
    expect(within(recent).getByText('<b>All</b> done.')).toBeInTheDocument()
    expect(within(recent).getByText('Crashed')).toBeInTheDocument()
    fireEvent.click(within(recent).getByRole('button', { name: 'Resume' }))
    await waitFor(() => expect(router.state.location.pathname).toBe('/sessions/d'))
    expect(calls.resume).toHaveBeenCalledWith('d')
  })

  it('says why a session was not resumed, and stays', async () => {
    calls.resume.mockRejectedValue(new Error('the conversation is open'))
    world.home = homeOf({ recent: [past({})] })
    const { router } = renderHome()
    fireEvent.click(await screen.findByRole('button', { name: 'Resume' }))
    await waitFor(() => expect(world.toast).toHaveBeenCalledWith(expect.objectContaining({ title: 'done was not resumed', description: 'the conversation is open' })))
    expect(router.state.location.pathname).toBe('/')
  })

  it('offers Resume and Dismiss where something waits to be recovered, with the reason', async () => {
    const session = make({ id: 'r', label: 'broken', state: 'dead', resumable: true })
    world.recovery = [{ session, waiting: false, after_reboot: false, reason: 'its terminal disappeared' }]
    world.snapshot = snapshotOf([], { recovery_count: 1 })
    calls.kill.mockResolvedValue({ session, outcome: 'completed' })
    renderHome()
    expect(await screen.findByText('its terminal disappeared')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Resume' })).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Dismiss' }))
    await waitFor(() => expect(calls.kill).toHaveBeenCalledWith('r'))
  })

  it('says why a recovery action failed', async () => {
    const session = make({ id: 'r', state: 'dead', resumable: true })
    world.recovery = [{ session, waiting: false, after_reboot: true, reason: 'x' }]
    world.snapshot = snapshotOf([], { recovery_count: 1 })
    calls.resume.mockRejectedValue(new Error('the conversation is open'))
    renderHome()
    fireEvent.click(await screen.findByRole('button', { name: 'Resume' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('the conversation is open')
  })
})

describe('HomePage: shells', () => {
  const shell = (more = {}) => make({ id: 'sh', label: 'my shell', agent: 'shell', harness: 'shell', permission_mode: 'ask', model: '', cwd: '/w', ...more })

  it('shows a shell as one, and an agent that is only named so as an agent', async () => {
    world.snapshot = snapshotOf([shell(), make({ id: 'a', label: 'named so', agent: 'shell', cwd: '/w' })], { groups: [groupOf('folder:/w', ['sh', 'a'], { title: 'w' })] })
    renderSessions()
    const region = await screen.findByRole('region', { name: 'w' })
    const [first, second] = [...region.querySelectorAll('[data-session]')]
    expect(first.querySelector('[data-shell]')).not.toBeNull()
    expect(first).not.toHaveTextContent('ask')
    expect(second.querySelector('[data-shell]')).toBeNull()
    expect(second).toHaveTextContent('shell, Manual')
  })

  it('opens one with a click where a group has one folder, with its ticket', async () => {
    calls.launch.mockResolvedValue({ session: shell({ id: 'new' }), attach_command: '' })
    world.snapshot = snapshotOf([make({ id: 'a', cwd: '/w' })], { groups: [groupOf('ticket:P-1', ['a'], { kind: 'ticket', title: 'P-1', ticket_key: 'P-1' })] })
    const { router } = renderSessions()
    fireEvent.click(await screen.findByRole('button', { name: 'Open a shell in P-1' }))
    await waitFor(() => expect(router.state.location.pathname).toBe('/sessions/new'))
    expect(calls.launch).toHaveBeenCalledWith({ shell: true, cwd: '/w', ticket_key: 'P-1', group: undefined })
  })

  it('asks for the folder where a group has several, and says why one did not start', async () => {
    calls.launch.mockRejectedValue(new Error('no such folder'))
    world.snapshot = snapshotOf([make({ id: 'a', cwd: '/x' }), make({ id: 'b', cwd: '/y' }), make({ id: 'c', cwd: '/y' })], {
      groups: [groupOf('name:night', ['a', 'b', 'c'], { kind: 'name', title: 'night' })],
    })
    renderSessions()
    fireEvent.click(await screen.findByRole('button', { name: 'Open a shell in night' }))
    const dialog = await screen.findByRole('dialog')
    expect(within(dialog).getByLabelText('Folder')).toHaveValue('/y')
    fireEvent.click(within(dialog).getByRole('button', { name: 'Open shell' }))
    expect(await within(dialog).findByText(/no such folder/)).toBeInTheDocument()
    expect(calls.launch).toHaveBeenCalledWith({ shell: true, cwd: '/y', group: 'night' })
  })
})

describe('HomePage: where to start', () => {
  it('starts the default agent of each program, or a shell, in a project with one click', async () => {
    world.agents = {
      default: 'mine', permission_mode: 'ask',
      items: [{ name: 'claude', harness: 'claude', models: [] }, { name: 'mine', harness: 'claude', models: [] }, { name: 'codex', harness: 'codex', models: [] }],
    }
    world.home = homeOf({ projects: [{ folder: '/w/app', name: 'app', branch: 'main', sessions: 2, live: 1, last_used: new Date().toISOString() }] })
    calls.launch.mockResolvedValue({ session: { id: 'new' } })
    const { router } = renderHome()
    const project = await screen.findByRole('listitem', { name: 'app' })
    expect(within(project).getByText('main')).toBeInTheDocument()
    fireEvent.click(await within(project).findByRole('button', { name: 'Start Claude in app' }))
    await waitFor(() => expect(router.state.location.pathname).toBe('/sessions/new'))
    expect(calls.launch).toHaveBeenCalledWith({ by_user: true, agent: 'mine', cwd: '/w/app' })
  })

  it('tells two projects of one name apart', async () => {
    const at = (folder: string) => ({ folder, name: 'app', sessions: 0, live: 0 })
    world.home = homeOf({ projects: [at('/one/app'), at('/two/app')] })
    renderHome()
    expect(await screen.findByRole('button', { name: 'Start Shell in /two/app' })).toBeInTheDocument()
  })

  it('names the tickets to who has them', async () => {
    world.home = homeOf({ sessions: 0 })
    world.healthz = { status: 'ok', default_cwd: '/home/u', tasks: 'on' } as never
    renderHome()
    const setup = await screen.findByRole('region', { name: 'Your setup' })
    expect(await within(setup).findByText('Your tickets are under Tasks.')).toBeInTheDocument()
  })

  it('welcomes who has no session yet, with what is left to set up', async () => {
    world.home = homeOf({ sessions: 0 })
    world.healthz = { status: 'ok', default_cwd: '/home/u', hooks: { claude: false, codex: false }, tasks: 'off' } as never
    renderHome()
    const start = await screen.findByRole('region', { name: 'Start your first session' })
    expect(await within(start).findByRole('button', { name: 'Start Claude in /home/u' })).toBeInTheDocument()
    const setup = screen.getByRole('region', { name: 'Your setup' })
    expect(setup).toHaveTextContent('The hooks of claude are not installed')
    expect(within(setup).getByRole('link', { name: 'Install them in the setup' })).toHaveAttribute('href', '/setup')
    expect(within(setup).getByRole('link', { name: 'Turn on ntfy or web push in the settings' })).toHaveAttribute('href', '/settings/notifications')
    // Who has no tickets hears nothing of them.
    expect(setup).not.toHaveTextContent(/ticket|Jira/)
    expect(screen.queryByRole('region', { name: 'Live' })).toBeNull()
  })
})

describe('HomePage: what happened', () => {
  it('tells it in words, and shows the rest on demand', async () => {
    const at = new Date().toISOString()
    world.home = homeOf({
      activity: [
        { at, what: 'crashed', session_id: 'a', name: 'alpha', exit_code: 2 },
        { at, what: 'asked', name: 'session in w', message: 'May I?' },
        ...Array.from({ length: 10 }, (_, i) => ({ at, what: 'finished' as const, session_id: `s${i}`, name: `job ${i}` })),
      ],
    })
    renderHome()
    const feed = await screen.findByRole('region', { name: 'Activity' })
    expect(within(feed).getByRole('link', { name: /alpha crashed with status 2/ })).toHaveAttribute('href', '/sessions/a')
    // One from outside the app has no page.
    expect(within(feed).queryByRole('link', { name: /session in w/ })).toBeNull()
    expect(within(feed).getAllByRole('listitem')).toHaveLength(10)
    fireEvent.click(within(feed).getByRole('button', { name: 'Show 2 more' }))
    expect(within(feed).getAllByRole('listitem')).toHaveLength(12)
  })

  it('shows how busy the machine is, and leaves out what is not known', async () => {
    const GB = 1024 ** 3
    world.home = homeOf({ host: { load: [2, 1, 1], cpus: 4, memory_used: 15 * GB, memory_total: 16 * GB, disk_used: 0, disk_total: 0, uptime_seconds: 1 } })
    renderHome()
    expect(await screen.findByRole('meter', { name: 'Processors' })).toHaveAttribute('aria-valuenow', '50')
    expect(screen.getByRole('meter', { name: 'Memory' })).toHaveAttribute('aria-valuetext', '15 GB of 16 GB')
    expect(screen.queryByRole('meter', { name: 'Disk' })).toBeNull()
  })

  it('says that records could not be read', async () => {
    world.snapshot = snapshotOf([], { unparseable_count: 2 })
    renderHome()
    expect(await screen.findByText(/2 records of your agents could not be read/)).toBeInTheDocument()
  })
})

describe('HomePage: the clock', () => {
  it('is offered, unless theme.clock turns it off', async () => {
    const first = renderHome()
    await screen.findByRole('region', { name: 'Live sessions' })
    expect(first.container.querySelector('time[data-clock]')).toBeInTheDocument()
    first.unmount()

    world.healthz = { ...world.healthz!, clock: false }
    const second = renderHome()
    await screen.findByRole('region', { name: 'Live sessions' })
    expect(second.container.querySelector('time[data-clock]')).not.toBeInTheDocument()
  })
})

describe('HomePage with other servers', () => {
  const there = { key: 'kf3x9a', name: 'my-vm', address: 'my-vm', state: 'online' as const }
  const both = () =>
    snapshotOf([make({ id: 'a', label: 'alpha' }), make({ id: 'kf3x9a~b', label: 'beta', cwd: '/srv/b' })], {
      groups: [groupOf('g', ['a']), groupOf('kf3x9a~g', ['kf3x9a~b'], { title: 'there' })],
      needs_you: [waitOf({ key: 'kf3x9a~w', ledger_id: 'kf3x9a~b', name: 'beta' })],
    })

  it('says nothing of servers while there is only this one', async () => {
    world.snapshot = snapshotOf([make({ id: 'a', label: 'alpha' })], { groups: [groupOf('g', ['a'])] })
    const { container } = renderHome()
    await screen.findByRole('heading', { name: 'Overview' })
    expect(container.querySelector('[data-server]')).toBeNull()
    expect(screen.queryByRole('group', { name: 'Servers' })).toBeNull()
  })

  it('names the server of each session, and links to it there', async () => {
    world.snapshot = both()
    world.servers = [there]
    const { container } = renderSessions()
    await screen.findByRole('region', { name: 'g' })
    const label = (id: string) => container.querySelector(`[data-session="${id}"] [data-server]`)
    expect(label('a')).toHaveTextContent('on laptop')
    expect(label('kf3x9a~b')).toHaveTextContent('on my-vm')
    expect(screen.getByRole('link', { name: 'Open session beta' })).toHaveAttribute('href', '/sessions/kf3x9a~b?view=chat')
  })

  it('narrows to one server in the address, and still counts what waits on the others', async () => {
    world.snapshot = both()
    world.servers = [there]
    const { router } = renderHome()
    const filter = within(await screen.findByRole('group', { name: 'Servers' }))
    fireEvent.click(filter.getByRole('button', { name: 'laptop' }))
    await waitFor(() => expect(screen.queryByRole('link', { name: 'Open session beta' })).toBeNull())
    expect(router.state.location.search).toEqual({ server: '' })
    expect(screen.getByText('Nothing needs your attention.')).toBeInTheDocument()
    expect(filter.getByRole('button', { name: 'my-vm 1 waiting' })).toBeInTheDocument()
    fireEvent.click(filter.getByRole('button', { name: /my-vm/ }))
    expect(await screen.findByRole('link', { name: 'Open session beta' })).toBeInTheDocument()
    expect(screen.queryByRole('link', { name: 'Open session alpha' })).toBeNull()
    fireEvent.click(filter.getByRole('button', { name: 'All' }))
    expect(await screen.findByRole('link', { name: 'Open session beta' })).toBeInTheDocument()
    expect(filter.getByRole('button', { name: 'All' })).toHaveAttribute('aria-pressed', 'true')
  })

  it('shows all for a server that is gone', async () => {
    world.snapshot = both()
    world.servers = [there]
    renderHome('/?server=zzzzzz')
    expect(await screen.findByRole('link', { name: 'Open session beta' })).toBeInTheDocument()
  })

  it('claims nothing of how those of a server that is away stand', async () => {
    world.snapshot = both()
    world.snapshot = { ...world.snapshot, groups: world.snapshot.groups.map((group) => ({ ...group, needs_you: 1 })), sessions: world.snapshot.sessions.map((s) => (s.id === 'a' ? s : { ...s, paused: { since: '2026-06-27T10:00:00Z' } })) }
    world.servers = [{ ...there, state: 'offline' }]
    const { container } = renderSessions()
    await screen.findByRole('region', { name: 'there' })
    expect(screen.getByText('One is open. One is out of reach.')).toBeInTheDocument()
    expect(screen.queryByRole('region', { name: 'Needs you' })).toBeNull()
    expect(within(screen.getByRole('region', { name: 'there' })).queryByText(/waiting/)).toBeNull()
    expect(screen.queryByText(/usage limit/)).toBeNull()
    const far = container.querySelector<HTMLElement>('[data-session="kf3x9a~b"]')!
    expect(within(far).getByText('not known')).toBeInTheDocument()
    expect(within(far).queryByText('needs you')).toBeNull()
  })

  it('keeps the last known sessions of a server that is away', async () => {
    world.snapshot = both()
    world.servers = [{ ...there, state: 'attention', problem: 'the key was refused' }]
    renderSessions()
    expect(within(await screen.findByRole('region', { name: 'there' })).getByText('(offline)')).toBeInTheDocument()
  })

  it('has the recent work of all servers that can be asked, the latest first', async () => {
    const ended = (id: string, label: string, at: string) => ({ ...make({ id, label, state: 'dead' }), end: { outcome: 'finished' as const, at } })
    world.snapshot = both()
    world.servers = [there, { ...there, key: 'zzzzz1', name: 'old', update: 'there' }, { ...there, key: 'zzzzz2', name: 'away', state: 'offline' }]
    world.home = homeOf({ recent: [ended('r1', 'here first', '2026-06-27T10:00:00Z'), ended('r2', 'here last', '2026-06-27T08:00:00Z')] })
    world.history = () => historyOf([ended('kf3x9a~r', 'far', '2026-06-27T09:00:00Z')])
    renderHome()
    const recent = await screen.findByRole('region', { name: 'Recent work' })
    await waitFor(() => expect(rows(recent)).toEqual(['here first', 'far', 'here last']))
    expect(within(recent).getByText('my-vm')).toBeInTheDocument()
    expect(new Set(calls.history.mock.calls.map(([, server]) => server))).toEqual(new Set(['kf3x9a']))
    fireEvent.click(within(screen.getByRole('group', { name: 'Servers' })).getByRole('button', { name: /my-vm/ }))
    await waitFor(() => expect(rows(screen.getByRole('region', { name: 'Recent work' }))).toEqual(['far']))
  })

  it('opens a shell on the server of the group', async () => {
    world.snapshot = { ...both(), needs_you: [] }
    world.servers = [there]
    calls.launch.mockResolvedValue({ session: make({ id: 'kf3x9a~n' }) })
    renderSessions()
    fireEvent.click(await screen.findByRole('button', { name: 'Open a shell in there' }))
    await waitFor(() => expect(calls.launch).toHaveBeenCalledWith(expect.objectContaining({ shell: true, cwd: '/srv/b' }), 'kf3x9a'))
  })
})
