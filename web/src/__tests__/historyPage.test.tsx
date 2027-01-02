import { beforeEach, describe, expect, it, vi } from 'vitest'
import { fireEvent, screen, waitFor, within } from '@testing-library/react'
import type { PastSession, SessionListQuery } from '../api/types'
import { calls, historyOf, make, renderHome, resetWorld, snapshotOf, waitOf, world } from './homeHarness'

const there = vi.hoisted((): unknown[] => [])
vi.mock('../api/client', async () => {
  const { calls, world } = await import('./homeWorld')
  return {
    getHome: () => Promise.resolve(world.home),
    getFolderChoices: () => world.choices(),
    getHistory: (query: SessionListQuery, server = '') => {
      calls.history(query, ...(server ? [server] : []))
      return Promise.resolve(world.history(query))
    },
    getAgents: (server = '') => Promise.resolve(server ? { ...world.agents, items: [{ name: 'theirs', harness: 'claude', models: [] }] } : world.agents),
    getAgentConfig: () => Promise.resolve(world.agentConfig),
    getAgentModels: (agent: string) => world.modelsOf(agent),
    resumeSession: (id: string) => calls.resume(id),
  }
})
vi.mock('../routes/shellContext', async () => {
  const { world } = await import('./homeWorld')
  return { useShell: () => ({ snapshot: world.snapshot, healthz: world.healthz, toast: world.toast, error: null, servers: there, selfName: 'laptop' }) }
})

beforeEach(() => {
  resetWorld()
  there.length = 0
  Object.values(calls).forEach((call) => call.mockReset())
})

const past = (id: string, more: Partial<PastSession> = {}): PastSession => ({ ...make({ id, label: id, state: 'dead' }), ...more })
const daysAgo = (days: number) => new Date(Date.now() - days * 86_400_000).toISOString()
const last = () => calls.history.mock.lastCall?.[0]

describe('HistoryPage', () => {
  it('identifies a direct terminated link and offers a way back to the active roster', async () => {
    there.push({ key: 'kf3x9a', name: 'my-vm', address: 'box', state: 'online' })
    world.history = () => historyOf([past('kf3x9a~closed')], 27)
    renderHome('/history?show=ended&server=kf3x9a&page=2')
    expect(await screen.findByRole('heading', { level: 1, name: 'Terminated sessions' })).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Active sessions' })).toHaveAttribute('href', '/sessions?server=kf3x9a')
    await waitFor(() => expect(calls.history).toHaveBeenLastCalledWith({ state: 'dead', order: 'changed', page: 2, limit: 25 }, 'kf3x9a'))
    expect(screen.getByRole('button', { name: 'Previous page' })).toBeEnabled()
  })

  it('returns to the usual active roster when the terminated link did not specify a server', async () => {
    there.push({ key: 'kf3x9a', name: 'my-vm', address: 'box', state: 'online' })
    renderHome('/history?show=ended')
    expect(await screen.findByRole('link', { name: 'Active sessions' })).toHaveAttribute('href', '/sessions?server=all')
  })

  it('keeps an explicit local-server choice when returning to the active roster', async () => {
    there.push({ key: 'kf3x9a', name: 'my-vm', address: 'box', state: 'online' })
    renderHome('/history?show=ended&server=')
    expect(await screen.findByRole('link', { name: 'Active sessions' })).toHaveAttribute('href', '/sessions?server=')
  })

  it('has all sessions by day, 25 a page', async () => {
    world.history = () =>
      historyOf([past('new', { end: { outcome: 'finished', at: daysAgo(0) } }), past('old', { end: { outcome: 'stopped', at: daysAgo(1) }, last_message: 'I am done.' })], 60)
    const { router } = renderHome('/history')
    const today = await screen.findByRole('region', { name: 'Today' })
    expect(within(today).getByRole('link', { name: 'Open session new' })).toBeInTheDocument()
    const yesterday = screen.getByRole('region', { name: 'Yesterday' })
    expect(yesterday).toHaveTextContent('I am done.')
    expect(yesterday).toHaveTextContent('Stopped')
    expect(last()).toEqual({ include_dead: true, order: 'changed', page: 1, limit: 25 })
    fireEvent.click(screen.getByRole('button', { name: 'Next page' }))
    await waitFor(() => expect(router.state.location.search).toEqual({ page: 2 }))
    expect(last()).toMatchObject({ page: 2 })
  })

  it('searches once typing pauses, keeps it in the address, and marks what matched', async () => {
    world.history = ({ q }) => historyOf(q ? [past('fix the build')] : [])
    const { router } = renderHome('/history?page=3')
    fireEvent.change(await screen.findByRole('searchbox', { name: 'Search sessions' }), { target: { value: 'the b' } })
    const found = await screen.findByRole('link', { name: 'Open session fix the build' })
    expect(found.querySelector('mark')).toHaveTextContent('the b')
    // A search begins at its first page.
    expect(router.state.location.search).toEqual({ q: 'the b' })
    expect(last()).toMatchObject({ q: 'the b', page: 1 })
  })

  it('shows the live, the ended, those of one agent or of one folder', async () => {
    const { router } = renderHome('/history?folder=/w/app')
    await screen.findByText('No session matches.')
    expect(last()).toMatchObject({ cwd: '/w/app' })
    fireEvent.mouseDown(screen.getByRole('tab', { name: 'Ended' }), { button: 0 })
    await waitFor(() => expect(last()).toMatchObject({ state: 'dead', cwd: '/w/app' }))
    fireEvent.change(screen.getByRole('combobox', { name: 'Agent' }), { target: { value: 'claude' } })
    await waitFor(() => expect(last()).toMatchObject({ state: 'dead', agent: 'claude' }))
    fireEvent.click(screen.getByRole('button', { name: /Only in \/w\/app/ }))
    await waitFor(() => expect(router.state.location.search).toEqual({ show: 'ended', agent: 'claude' }))
    fireEvent.mouseDown(screen.getByRole('tab', { name: 'Live' }), { button: 0 })
    await waitFor(() => expect(last()).toEqual({ agent: 'claude', order: 'changed', page: 1, limit: 25 }))
  })

  it('says which one waits for the user', async () => {
    world.snapshot = snapshotOf([], { needs_you: [waitOf({ ledger_id: 'a' })] })
    world.history = () => historyOf([past('a', { state: 'running' })])
    renderHome('/history')
    expect(await screen.findByText('needs you')).toBeInTheDocument()
  })
})

it('has the history of another server, by its address', async () => {
  there.push({ key: 'kf3x9a', name: 'my-vm', address: 'box', state: 'online' })
  world.history = () => historyOf([past('kf3x9a~old')])
  const { router } = renderHome('/history?folder=/w/app&agent=claude&page=2')
  const servers = await screen.findByRole('combobox', { name: 'Server' })
  expect(servers).toHaveValue('')
  // Folders and agents are of one server.
  fireEvent.change(servers, { target: { value: 'kf3x9a' } })
  await waitFor(() => expect(router.state.location.search).toEqual({ server: 'kf3x9a' }))
  await waitFor(() => expect(calls.history).toHaveBeenLastCalledWith({ include_dead: true, order: 'changed', page: 1, limit: 25 }, 'kf3x9a'))
  expect(await screen.findByRole('link', { name: 'Open session kf3x9a~old' })).toHaveAttribute('href', '/sessions/kf3x9a~old')
  expect(await screen.findByRole('option', { name: 'theirs' })).toBeInTheDocument()
})

it('says how many it left out', async () => {
  world.history = () => ({ ...historyOf([past('a')], 3), left_out: 2 })
  renderHome('/history?server=kf3x9a')
  expect(await screen.findByText(/2 sessions on this page are of a kind that this SessionBay does not know/)).toBeInTheDocument()
})

it('names the server of a live row where its command is given, and before it is ended', async () => {
  there.push({ key: 'kf3x9a', name: 'the box', address: 'box', state: 'online' })
  world.history = () => historyOf([past('kf3x9a~far', { state: 'running', tmux_session: 'far', attach_command: 'tmux attach -t far' }), past('near', { state: 'running' })])
  renderHome('/history')
  const choose = async (name: string, action: string) => {
    fireEvent.keyDown(await screen.findByRole('button', { name: `Actions for ${name}` }), { key: 'Enter' })
    fireEvent.click(await screen.findByRole('menuitem', { name: action }))
    return screen.findByRole('dialog')
  }
  const close = async () => {
    fireEvent.keyDown(screen.getByRole('dialog'), { key: 'Escape' })
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
  }
  expect(await choose('kf3x9a~far', 'Attach')).toHaveTextContent('Run this command on the box')
  await close()
  expect(await choose('kf3x9a~far', 'End session')).toHaveTextContent(/ on the box —/)
  await close()
  expect(await choose('near', 'End session')).not.toHaveTextContent('the box')
})

it('has no choice of a server without others', async () => {
  renderHome('/history')
  await screen.findByRole('searchbox', { name: 'Search sessions' })
  expect(screen.queryByRole('combobox', { name: 'Server' })).toBeNull()
})

it('says of an old link that its server was removed, and leads back to this one', async () => {
  const { router } = renderHome('/history?server=kf3x9a')
  const servers = await screen.findByRole('combobox', { name: 'Server' })
  expect(servers).toHaveValue('kf3x9a')
  expect(screen.getByRole('option', { name: 'A server that was removed' })).toHaveProperty('selected', true)
  fireEvent.change(servers, { target: { value: '' } })
  await waitFor(() => expect(router.state.location.search).toEqual({}))
  await waitFor(() => expect(screen.queryByRole('combobox', { name: 'Server' })).toBeNull())
})

describe('a temporary session in the history', () => {
  it('is marked while it has not ended', async () => {
    world.history = () => historyOf([past('open', { temporary: true, state: 'running' }), past('over', { temporary: true })])
    renderHome('/history')
    const marks = await screen.findAllByText('Temporary')
    expect(marks).toHaveLength(1)
    expect(marks[0].closest('li')).toHaveAttribute('data-session', 'open')
  })
})
