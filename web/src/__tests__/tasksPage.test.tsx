import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { screen, fireEvent, within, waitFor, act } from '@testing-library/react'
import type { ActionPrompt } from '../api/types'
import { ROWS_DRAWN } from '../components/tasks/TaskGroups'
import { calls, make, resetWorld, snapshotOf, world } from './homeWorld'
import { boardOf, boardsOf, detailOf, listOf, onScreen, projectOf, readOnly, serve, taskApi, taskOf } from './tasksWorld'
import { createBrowserHistory } from '@tanstack/react-router'
import { TasksPage } from '../routes/pages/TasksPage'
import { renderInRouter } from './renderInRouter'
import { openPage } from './tasksHarness'
import { LOADING_POLL_MS } from '../hooks/useTasks'
import { tellOrigin } from '../lib/tasks/origins'

vi.mock('../api/tasks', async () => (await import('./tasksWorld')).taskClient)
vi.mock('../api/client', async () => {
  const { world, calls } = await import('./homeWorld')
  const { taskClient } = await import('./tasksWorld')
  return {
    ...taskClient,
    getAgents: () => Promise.resolve(world.agents),
    getFolderChoices: () => world.choices(),
    getAgentConfig: () => Promise.resolve(world.agentConfig),
    getAgentModels: (agent: string) => world.modelsOf(agent),
    launchSession: (request: unknown) => calls.launch(request),
  }
})
vi.mock('../routes/shellContext', async () => {
  const { world } = await import('./homeWorld')
  return { useShell: () => ({ snapshot: world.snapshot, healthz: world.healthz, toast: world.toast }) }
})

const answer = (more: Partial<ActionPrompt> = {}): ActionPrompt => ({
  prompt: 'do PROJ-2', agent: 'work', cwd: '/w', label: 'PROJ-2 Build', uses: [], unfilled: [], ...more,
})

const epic = taskOf('PROJ-1', { title: 'Big thing', is_epic: true, actions: [{ name: 'plan', label: 'Plan' }] })
const child = taskOf('PROJ-2', {
  title: '<img src=x onerror=alert(1)>', parent: 'PROJ-1', status: 'Working', state: 'doing', session_ids: ['s1'], blocked_by: [{ key: 'PROJ-9', title: 'The ground' }],
  actions: [{ name: 'build', label: 'Build' }, { name: 'chat', label: 'Chat' }],
})
const loose = taskOf('PROJ-3', { title: 'Loose end', labels: ['red'] })

beforeEach(() => {
  resetWorld()
  calls.launch.mockReset()
  Object.values(taskApi).forEach((call) => call.mockReset())
  world.snapshot = snapshotOf([make({ id: 's1', label: 'worker' })])
  world.agents = {
    default: 'work', permission_mode: 'ask',
    items: [{ name: 'work', harness: 'claude', models: [] }, { name: 'other', harness: 'codex', models: [] }],
  }
  onScreen(true)
  serve([epic, child, loose])
})
afterEach(() => vi.unstubAllGlobals())

const row = (key: string) => document.querySelector<HTMLElement>(`[data-ticket="${key}"]`)!
const press = (key: string, more: object = {}) => fireEvent.keyDown(document.activeElement ?? document.body, { key, ...more })

describe('the projects', () => {
  const two = () => taskApi.projects.mockResolvedValue([projectOf('P'), projectOf('Q')])
  const chooser = () => screen.findByRole<HTMLSelectElement>('combobox', { name: 'Project' })
  beforeEach(() => window.localStorage.clear())

  it('have no chooser while there is only one', async () => {
    openPage()
    await screen.findByRole('region', { name: 'To do' })
    expect(screen.queryByRole('combobox', { name: 'Project' })).toBeNull()
  })

  it('each have boards of their own, and another one begins without the filters', async () => {
    two()
    openPage(`?project=P&board=b&where=${encodeURIComponent(JSON.stringify({ labels: ['red'] }))}`)
    await screen.findByRole('list', { name: 'Filtered by' })
    expect(taskApi.boards).not.toHaveBeenCalledWith('Q')
    fireEvent.change(await chooser(), { target: { value: 'Q' } })
    await waitFor(() => expect(taskApi.list).toHaveBeenLastCalledWith({ board: 'Q/b', closed: undefined, q: undefined }, false))
    expect(screen.queryByRole('list', { name: 'Filtered by' })).toBeNull()
  })

  it('the last one is shown again, and the address goes before it', async () => {
    two()
    const first = openPage('?project=Q')
    expect(await chooser()).toHaveValue('Q')
    first.unmount()
    const second = openPage()
    expect(await chooser()).toHaveValue('Q')
    second.unmount()
    openPage('?project=P')
    expect(await chooser()).toHaveValue('P')
  })

  it('leads on from one that is not there, and asks no source', async () => {
    two()
    openPage('?project=gone')
    fireEvent.click(await screen.findByRole('button', { name: 'Go to P' }))
    expect(await screen.findByRole('region', { name: 'To do' })).toBeInTheDocument()
    expect(taskApi.boards).not.toHaveBeenCalledWith('gone')
  })

  it('keeps what a link without a project names when its project is chosen above', async () => {
    two()
    openPage('?board=b&ticket=PROJ-3')
    fireEvent.change(await chooser(), { target: { value: 'Q' } })
    await waitFor(() => expect(taskApi.ticket).toHaveBeenCalledWith('Q/b', 'PROJ-3'))
  })

  it('asks which one a link without a project is for, and asks no source before', async () => {
    two()
    window.localStorage.setItem('tasks-project', 'Q')
    openPage('?board=b&ticket=PROJ-3')
    const choice = await screen.findByRole('button', { name: 'Open it in P' })
    expect(taskApi.boards).not.toHaveBeenCalled()
    fireEvent.click(choice)
    expect(await screen.findByRole('region', { name: 'Ticket PROJ-3' })).toBeInTheDocument()
    expect(taskApi.ticket).toHaveBeenCalledWith('b', 'PROJ-3')
    expect(taskApi.boards).not.toHaveBeenCalledWith('Q')
  })

  it('names the project in the links to its tickets', async () => {
    two()
    openPage('?project=Q')
    expect(await screen.findByRole('link', { name: 'Loose end' })).toHaveAttribute('href', expect.stringContaining('project=Q'))
  })
})

describe('the list of tickets', () => {
  it('groups by state, with the text of others only as text', async () => {
    const { container } = openPage()
    const doing = await screen.findByRole('region', { name: 'In progress' })
    expect(within(doing).getByText('<img src=x onerror=alert(1)>')).toBeInTheDocument()
    expect(container.querySelector('img')).toBeNull()
    expect(within(doing).getByRole('link', { name: /worker/ })).toHaveAttribute('href', '/sessions/s1')
    expect(within(doing).getByText('Blocked')).toHaveAttribute('title', 'Waits for The ground')
    expect(within(doing).getByText('Big thing')).toBeInTheDocument()
    fireEvent.click(within(doing).getByRole('button', { name: /In progress/ }))
    expect(row('PROJ-2')).toBeNull()
  })

  it('has a tree with what each ticket holds below it, and folds it by key and by button', async () => {
    serve([{ ...epic, parts: { total: 4, closed: 3 } }, child, taskOf('PROJ-4', { title: 'Piece', parent: 'PROJ-2' }), loose])
    openPage('?view=tree')
    const tree = await screen.findByRole('region', { name: 'Tree' })
    const keys = () => [...tree.querySelectorAll<HTMLElement>('[data-row]')].map((one) => one.dataset.row)
    expect(keys()).toEqual(['PROJ-1', 'PROJ-2', 'PROJ-4'])
    expect(row('PROJ-1')).toHaveTextContent('3 of 4 closed')
    expect(row('PROJ-2')).toHaveTextContent('holds 1')
    expect(within(screen.getByRole('region', { name: 'In no epic' })).getByText('Loose end')).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Tickets in PROJ-2' }))
    expect(keys()).toEqual(['PROJ-1', 'PROJ-2'])
    act(() => tree.querySelector<HTMLElement>('[data-row="PROJ-1"]')!.focus())
    press('ArrowLeft')
    expect(keys()).toEqual(['PROJ-1'])
    press('ArrowLeft')
    expect(keys()).toEqual(['PROJ-1'])
    press('ArrowRight')
    expect(keys()).toEqual(['PROJ-1', 'PROJ-2'])
  })

  it('selects nothing that is in the tree only for what is below it', async () => {
    openPage('?view=tree&filter=alert')
    await screen.findByRole('region', { name: 'Tree' })
    expect(screen.queryByRole('checkbox', { name: 'Select PROJ-1' })).toBeNull()
    fireEvent.click(screen.getByRole('checkbox', { name: 'Select PROJ-2' }))
    expect(screen.getByRole('toolbar')).toHaveTextContent('1 selected')
    expect(screen.queryByRole('button', { name: /^All \d/ })).toBeNull()
  })

  it('says in which order the tickets can be worked on', async () => {
    serve([taskOf('PROJ-5', { title: 'Ground' }), taskOf('PROJ-6', { title: 'House', blocked_by: [{ key: 'PROJ-5', title: 'Ground' }] }), taskOf('PROJ-7', { more: ['depends_on'] })])
    openPage()
    await screen.findByRole('region', { name: 'To do' })
    fireEvent.click(screen.getByRole('radio', { name: 'Order' }))
    expect(await screen.findByRole('region', { name: 'Ready to start' })).toHaveTextContent('1 ticket waits for it')
    expect(screen.getByRole('region', { name: 'After those' })).toHaveTextContent('after Ground')
    expect(screen.getByText(/Not every ticket or dependency is known/)).toBeInTheDocument()
    expect(screen.queryByRole('combobox', { name: 'Group' })).toBeNull()
  })

  it('filters by what the tickets have, keeps that in the address, and takes it back', async () => {
    openPage()
    await screen.findByRole('region', { name: 'To do' })
    press('f')
    const choice = await screen.findByRole('dialog', { name: 'Filter' })
    // Not lower than a finger needs, and no zoom of the browser on a phone.
    expect(within(choice).getByRole('searchbox', { name: 'Find a value' })).toHaveClass('min-tap-44', 'text-base', 'md:text-sm')
    fireEvent.change(within(choice).getByRole('searchbox', { name: 'Find a value' }), { target: { value: 're' } })
    expect(within(choice).queryByRole('button', { name: /Open/ })).toBeNull()
    fireEvent.click(within(choice).getByRole('button', { name: /^red/ }))
    await waitFor(() => expect(row('PROJ-2')).toBeNull())
    expect(row('PROJ-3')).not.toBeNull()
    expect(within(choice).getByRole('button', { name: /^red/ })).toHaveAttribute('aria-pressed', 'true')
    fireEvent.keyDown(choice, { key: 'Escape' })
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
    expect(screen.getByRole('button', { name: 'Filter · 1' })).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Do not filter by Labels: red' }))
    await waitFor(() => expect(row('PROJ-2')).not.toBeNull())
  })

  it('groups and sorts by what is chosen, and another board begins without the filters', async () => {
    serve([taskOf('PROJ-1', { type: 'Bug', created: '2026-01-01' }), taskOf('PROJ-2', { type: 'Task', created: '2026-02-01' }), taskOf('PROJ-3', { type: 'Bug', created: '2026-03-01' })])
    taskApi.boards.mockResolvedValue(boardsOf(boardOf(), boardOf({ id: 'c', name: 'Other' })))
    openPage(`?where=${encodeURIComponent(JSON.stringify({ type: ['Bug'] }))}`)
    await screen.findByRole('region', { name: 'To do' })
    fireEvent.change(screen.getByRole('combobox', { name: 'Group' }), { target: { value: 'type' } })
    expect(await screen.findByRole('region', { name: 'Bug' })).toBeInTheDocument()
    fireEvent.change(screen.getByRole('combobox', { name: 'Sort' }), { target: { value: 'newest' } })
    const keys = () => [...document.querySelectorAll<HTMLElement>('[data-row]')].map((one) => one.dataset.row)
    await waitFor(() => expect(keys()).toEqual(['PROJ-3', 'PROJ-1']))
    fireEvent.change(screen.getByRole('combobox', { name: 'Board' }), { target: { value: 'c' } })
    await waitFor(() => expect(keys()).toEqual(['PROJ-3', 'PROJ-2', 'PROJ-1']))
    expect(screen.queryByRole('list', { name: 'Filtered by' })).toBeNull()
  })

  it('has groups, sorting and filters in one sheet on a phone, and takes all labels or any', async () => {
    onScreen(false)
    serve([taskOf('PROJ-1', { labels: ['red', 'blue'] }), taskOf('PROJ-2', { labels: ['red'] })])
    openPage()
    await screen.findByRole('region', { name: 'To do' })
    fireEvent.click(screen.getByRole('button', { name: 'Filter' }))
    const sheet = await screen.findByRole('dialog', { name: 'Filter' })
    expect(within(sheet).getByRole('combobox', { name: 'Group' })).toBeInTheDocument()
    fireEvent.change(within(sheet).getByRole('combobox', { name: 'Sort' }), { target: { value: 'number' } })
    fireEvent.click(within(sheet).getByRole('button', { name: /^red/ }))
    fireEvent.click(await within(sheet).findByRole('button', { name: /^blue/ }))
    fireEvent.click(await within(sheet).findByRole('button', { name: /Change to all/ }))
    await waitFor(() => expect(row('PROJ-2')).toBeNull())
    expect(row('PROJ-1')).not.toBeNull()
  })

  it('selects nothing by a range or a key that is there only for what is below it', async () => {
    serve([taskOf('PROJ-1', { title: 'Alert one' }), epic, taskOf('PROJ-2', { title: 'Alert two', parent: 'PROJ-1' }), taskOf('PROJ-5', { title: 'Plain', is_epic: true }), taskOf('PROJ-6', { title: 'Alert three', parent: 'PROJ-5' })].filter((one) => one !== epic))
    openPage('?view=tree&filter=alert&sort=number')
    fireEvent.click(await screen.findByRole('checkbox', { name: 'Select PROJ-2' }))
    act(() => document.querySelector<HTMLElement>('[data-row="PROJ-5"]')!.focus())
    press('x')
    fireEvent.click(screen.getByRole('checkbox', { name: 'Select PROJ-6' }), { shiftKey: true })
    fireEvent.change(screen.getByRole('searchbox', { name: 'Filter tickets' }), { target: { value: '' } })
    await waitFor(() => expect(screen.getByRole('checkbox', { name: 'Select PROJ-5' })).not.toBeChecked())
    expect(screen.getByRole('toolbar')).toHaveTextContent('2 selected')
  })

  it('keeps a filter that was just typed for Back', async () => {
    window.history.replaceState(null, '', '/tasks')
    const history = createBrowserHistory()
    renderInRouter(TasksPage, '/tasks', '/tasks', history)
    await screen.findByRole('region', { name: 'To do' })
    fireEvent.change(screen.getByRole('searchbox', { name: 'Filter tickets' }), { target: { value: 'loose' } })
    act(() => document.querySelector<HTMLElement>('[data-row="PROJ-3"]')!.focus())
    press('e')
    await waitFor(() => expect(window.location.search).toContain('ticket=PROJ-3'))
    act(() => window.history.back())
    await waitFor(() => expect(window.location.search).not.toContain('ticket'))
    expect(window.location.search).toContain('filter=loose')
    history.destroy()
  })

  it('shows all again when nothing matches', async () => {
    openPage(`?filter=nothing&where=${encodeURIComponent(JSON.stringify({ labels: ['red'] }))}`)
    fireEvent.click(await screen.findByRole('button', { name: 'Show all' }))
    await waitFor(() => expect(document.querySelectorAll('[data-row]')).toHaveLength(3))
    expect(screen.getByRole('searchbox', { name: 'Filter tickets' })).toHaveValue('')
  })

  it('asks for closed tickets when a closed status is chosen', async () => {
    openPage(`?where=${encodeURIComponent(JSON.stringify({ status: ['Shut'] }))}`)
    await waitFor(() => expect(taskApi.list).toHaveBeenLastCalledWith({ board: 'b', closed: true, q: undefined }, false))
    expect(await screen.findByText(/No ticket matches the filter/)).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Clear' }))
    await waitFor(() => expect(taskApi.list).toHaveBeenLastCalledWith({ board: 'b', closed: undefined, q: undefined }, false))
  })

  it('filters by words, and asks the source for what no row shows', async () => {
    openPage('?group=gone')
    await screen.findByRole('region', { name: 'To do' })
    const filter = screen.getByRole('searchbox', { name: 'Filter tickets' })
    fireEvent.change(filter, { target: { value: 'loose RED' } })
    expect(row('PROJ-2')).toBeNull()
    fireEvent.change(filter, { target: { value: 'nothing such' } })
    expect(screen.getByText(/No ticket matches the filter/)).toBeInTheDocument()
    fireEvent.keyDown(filter, { key: 'Enter' })
    await waitFor(() => expect(taskApi.list).toHaveBeenLastCalledWith({ board: 'b', closed: undefined, q: 'nothing such' }, false))
  })

  it('asks the source without hiding what it finds, and keeps the filter in the address', async () => {
    openPage('?filter=loose')
    await screen.findByRole('region', { name: 'To do' })
    expect(row('PROJ-2')).toBeNull()
    const filter = screen.getByRole('searchbox', { name: 'Filter tickets' })
    expect(filter).toHaveValue('loose')
    fireEvent.change(filter, { target: { value: 'only in a text' } })
    await waitFor(() => expect(row('PROJ-3')).toBeNull())
    fireEvent.click(screen.getByRole('button', { name: 'Search all texts' }))
    await waitFor(() => expect(taskApi.list).toHaveBeenLastCalledWith({ board: 'b', closed: undefined, q: 'only in a text' }, false))
    await waitFor(() => expect(row('PROJ-3')).not.toBeNull())
    expect(filter).toHaveValue('')
  })

  it('reaches nothing in a group that is folded', async () => {
    openPage()
    const doing = await screen.findByRole('region', { name: 'In progress' })
    fireEvent.click(screen.getByRole('checkbox', { name: 'Select PROJ-3' }))
    expect(screen.getByRole('button', { name: 'All 3 shown' })).toBeInTheDocument()
    fireEvent.click(within(doing).getByRole('button', { name: /In progress/ }))
    expect(screen.getByRole('button', { name: 'All 2 shown' })).toBeInTheDocument()
    expect([...document.querySelectorAll<HTMLElement>('[data-row]')].filter((one) => one.tabIndex === 0)).toHaveLength(1)
  })

  it('says why the list is old, and tries again', async () => {
    taskApi.list.mockResolvedValue(listOf([child], { problem: { reason: 'auth', message: 'The login was refused.' } }))
    openPage()
    expect(await screen.findByRole('alert')).toHaveTextContent('The login was refused. Showing tickets from 2h ago.')
    expect(screen.getByRole('button', { name: 'Build' })).toBeEnabled()
    taskApi.list.mockResolvedValue(listOf([child]))
    fireEvent.click(screen.getByRole('button', { name: 'Try again' }))
    await waitFor(() => expect(screen.queryByRole('alert')).toBeNull())
    expect(taskApi.list).toHaveBeenLastCalledWith(expect.anything(), true)
  })

  it('offers no retry before the time that a limiting source named', async () => {
    const retry_at = new Date(Date.now() + 3600_000).toISOString()
    taskApi.list.mockResolvedValue(listOf([], { problem: { reason: 'rate_limited', message: 'Too many requests', retry_at } }))
    openPage()
    expect(await screen.findByRole('alert')).toHaveTextContent(/Next try at/)
    expect(screen.queryByRole('button', { name: 'Try again' })).toBeNull()
  })

  it('tells loading, an empty board, no board and a broken one apart', async () => {
    taskApi.list.mockResolvedValue(listOf([], { fetched_at: undefined, loading: true }))
    const first = openPage()
    expect(await screen.findByText('Loading tickets…')).toBeInTheDocument()
    first.unmount()
    taskApi.list.mockResolvedValue(listOf([]))
    const second = openPage()
    expect(await screen.findByText(/No tickets here\./)).toBeInTheDocument()
    second.unmount()
    taskApi.boards.mockResolvedValue(boardsOf(boardOf({ problem: 'The board is broken.' })))
    const third = openPage()
    expect(await screen.findByRole('alert')).toHaveTextContent('The board is broken.')
    third.unmount()
    taskApi.boards.mockResolvedValue(boardsOf())
    openPage()
    expect(await screen.findByText('make-a-board')).toHaveClass('font-mono')
    expect(screen.getByText(/There is no board yet/)).not.toHaveTextContent('`')
  })

  it('offers only what the board can do', async () => {
    serve([child, loose], readOnly())
    openPage('?ticket=PROJ-3')
    expect(await screen.findByText('Turn on writing to change them.')).toBeInTheDocument()
    await screen.findByRole('region', { name: 'In progress' })
    for (const name of ['New ticket', 'Search all texts']) expect(screen.queryByRole('button', { name })).toBeNull()
    expect(screen.queryByRole('checkbox')).toBeNull()
    expect(screen.queryByRole('tab')).toBeNull()
  })

  it('draws the rest of a large group on demand', async () => {
    serve(Array.from({ length: ROWS_DRAWN + 5 }, (_, i) => taskOf(`PROJ-${i + 1}`)))
    openPage()
    await screen.findByRole('region', { name: 'To do' })
    expect(document.querySelectorAll('[data-row]')).toHaveLength(ROWS_DRAWN)
    fireEvent.click(screen.getByRole('button', { name: /Show 5 more/ }))
    expect(document.querySelectorAll('[data-row]')).toHaveLength(ROWS_DRAWN + 5)
  })

  it('asks a board only for what it can give', async () => {
    const plain = boardOf({ id: 'c', name: 'Other', can: { ...boardOf().can, closed: false, search: false } })
    taskApi.boards.mockResolvedValue(boardsOf(boardOf(), plain))
    openPage('?closed=true')
    await waitFor(() => expect(taskApi.list).toHaveBeenLastCalledWith({ board: 'b', closed: true, q: undefined }, false))
    fireEvent.change(await screen.findByRole('combobox', { name: 'Board' }), { target: { value: 'c' } })
    await waitFor(() => expect(taskApi.list).toHaveBeenLastCalledWith({ board: 'c', closed: undefined, q: undefined }, false))
  })

  it('names the board in the link to a ticket', async () => {
    openPage()
    expect(await screen.findByRole('link', { name: 'Loose end' })).toHaveAttribute('href', expect.stringContaining('board=b'))
  })

  it('changes the board, and leaves the selection behind', async () => {
    taskApi.boards.mockResolvedValue(boardsOf(boardOf(), boardOf({ id: 'c', name: 'Other' })))
    openPage()
    fireEvent.click(await screen.findByRole('checkbox', { name: 'Select PROJ-3' }))
    expect(screen.getByRole('toolbar')).toHaveTextContent('1 selected')
    fireEvent.change(screen.getByRole('combobox', { name: 'Board' }), { target: { value: 'c' } })
    await waitFor(() => expect(taskApi.list).toHaveBeenLastCalledWith({ board: 'c', closed: undefined, q: undefined }, false))
    await waitFor(() => expect(screen.queryByRole('toolbar')).toBeNull())
  })
})

describe('the keys', () => {
  it('has one row in the tab order, and goes through the rows, opens and closes', async () => {
    openPage()
    await screen.findByRole('region', { name: 'In progress' })
    const inTab = () => [...document.querySelectorAll<HTMLElement>('[data-row]')].filter((one) => one.tabIndex === 0).map((one) => one.dataset.row)
    expect(inTab()).toEqual(['PROJ-2'])
    press('j')
    press('ArrowDown')
    expect(document.activeElement).toHaveAttribute('data-row', 'PROJ-1')
    expect(inTab()).toEqual(['PROJ-1'])
    press('k')
    expect(document.activeElement).toHaveAttribute('data-row', 'PROJ-2')
    press('x')
    expect(screen.getByRole('checkbox', { name: 'Select PROJ-2' })).toBeChecked()
    fireEvent.click(document.activeElement!)
    expect(await screen.findByRole('region', { name: 'Ticket PROJ-2' })).toBeInTheDocument()
    press('Escape')
    await waitFor(() => expect(screen.queryByRole('region', { name: 'Ticket PROJ-2' })).toBeNull())
    expect(screen.getByRole('toolbar')).toBeInTheDocument()
    press('Escape')
    expect(screen.queryByRole('toolbar')).toBeNull()
  })

  it('does nothing while a field or a dialog has the focus, or with a modifier', async () => {
    openPage()
    await screen.findByRole('region', { name: 'In progress' })
    press('/')
    const filter = screen.getByRole('searchbox', { name: 'Filter tickets' })
    expect(filter).toHaveFocus()
    press('c')
    expect(screen.queryByRole('dialog')).toBeNull()
    filter.blur()
    press('c', { ctrlKey: true })
    expect(screen.queryByRole('dialog')).toBeNull()
    press('?')
    expect(await screen.findByRole('dialog')).toHaveTextContent('Change the status')
    press('x')
    expect(document.querySelector('[role="checkbox"][data-state="checked"]')).toBeNull()
  })

  it('edits the title and the status of the row that has the focus', async () => {
    openPage()
    await screen.findByRole('region', { name: 'In progress' })
    press('e')
    expect(await screen.findByRole('textbox', { name: 'Title' })).toHaveValue('<img src=x onerror=alert(1)>')
    fireEvent.keyDown(screen.getByRole('textbox', { name: 'Title' }), { key: 'Escape' })
    expect(screen.queryByRole('textbox', { name: 'Title' })).toBeNull()
    expect(screen.getByRole('region', { name: 'Ticket PROJ-2' })).toBeInTheDocument()
    press('s')
    await waitFor(() => expect(screen.getByRole('combobox', { name: 'Status' })).toHaveFocus())
  })
})

describe('a key beside an open ticket', () => {
  it('is for the row with the focus', async () => {
    openPage('?ticket=PROJ-2')
    await within(await screen.findByRole('region', { name: 'Ticket PROJ-2' })).findByRole('combobox', { name: 'Status' })
    screen.getByRole('link', { name: 'Loose end' }).focus()
    press('e')
    const panel = await screen.findByRole('region', { name: 'Ticket PROJ-3' })
    expect(await within(panel).findByRole('textbox', { name: 'Title' })).toHaveValue('Loose end')
  })
})

describe('on a phone', () => {
  beforeEach(() => onScreen(false))

  it('has a way back from a ticket whose board is gone or broken', async () => {
    const first = openPage('?board=gone&ticket=PROJ-3')
    fireEvent.click(await screen.findByRole('button', { name: 'Go to Board' }))
    expect(await screen.findByRole('link', { name: 'Loose end' })).toBeInTheDocument()
    first.unmount()
    taskApi.boards.mockResolvedValueOnce(boardsOf(boardOf({ problem: 'The board is broken.' })))
    openPage('?ticket=PROJ-3')
    expect(await screen.findByRole('alert')).toHaveTextContent('The board is broken.')
    fireEvent.click(screen.getByRole('button', { name: 'Try again' }))
    expect(await screen.findByRole('region', { name: 'Ticket PROJ-3' })).toBeInTheDocument()
  })

  it('keeps a filter that was typed right before a ticket was opened', async () => {
    openPage()
    await screen.findByRole('link', { name: 'Loose end' })
    fireEvent.change(screen.getByRole('searchbox', { name: 'Filter tickets' }), { target: { value: 'loose' } })
    fireEvent.click(screen.getByRole('link', { name: 'Loose end' }))
    const panel = await screen.findByRole('region', { name: 'Ticket PROJ-3' })
    // Longer than the page waits for the end of the typing.
    await act(() => new Promise((resolve) => setTimeout(resolve, 350)))
    fireEvent.click(within(panel).getByRole('button', { name: 'Tickets' }))
    await screen.findByRole('heading', { name: 'Tasks' })
    await act(() => new Promise((resolve) => setTimeout(resolve, 50)))
    expect(screen.getByRole('searchbox', { name: 'Filter tickets' })).toHaveValue('loose')
  })

  it('has the ticket in place of the list, and leads back to it', async () => {
    openPage()
    fireEvent.click(await screen.findByRole('link', { name: 'Loose end' }))
    const panel = await screen.findByRole('region', { name: 'Ticket PROJ-3' })
    expect(screen.queryByRole('heading', { name: 'Tasks' })).toBeNull()
    fireEvent.click(within(panel).getByRole('button', { name: 'Tickets' }))
    expect(await screen.findByRole('heading', { name: 'Tasks' })).toBeInTheDocument()
    expect(screen.queryByRole('region', { name: 'Ticket PROJ-3' })).toBeNull()
  })
})

async function openStart() {
  openPage()
  fireEvent.click(await screen.findByRole('button', { name: 'Build' }))
  const dialog = await screen.findByRole('dialog')
  const field = (name: string) => within(dialog).getByLabelText(name)
  await waitFor(() => expect(within(dialog).getByRole('button', { name: 'Launch' })).toBeEnabled())
  return { dialog, field }
}

describe('the sessions of a ticket', () => {
  it('does not call one ended that the live list does not have yet', async () => {
    world.snapshot = snapshotOf([])
    openPage()
    const link = await screen.findByRole('link', { name: /session/ })
    expect(link).toHaveAttribute('data-session', 's1')
    expect(link).toHaveTextContent('not known')
    expect(link).not.toHaveTextContent('ended')
  })
})

describe('starting a ticket action', () => {
  it('fills the dialog from the action and sends the edited text as it is', async () => {
    tellOrigin('P', 'seen')
    taskApi.prompt.mockResolvedValue(answer())
    calls.launch.mockResolvedValue({ session: make({ id: 'new' }), attach_command: 'a' })
    const { dialog, field } = await openStart()
    expect(taskApi.prompt).toHaveBeenCalledWith('build', { key: 'PROJ-2', board: 'b' }, undefined)
    expect(dialog).toHaveTextContent('Build: PROJ-2')
    expect(dialog).toHaveTextContent('has a running session')
    expect(field('Prompt')).toHaveFocus()
    expect(field('Prompt')).toHaveValue('do PROJ-2')
    expect(field('Folder')).toHaveValue('/w')
    expect(field('Name')).toHaveValue('PROJ-2 Build')
    fireEvent.change(field('Prompt'), { target: { value: ' mine\nsecond ' } })
    fireEvent.click(within(dialog).getByRole('button', { name: 'Launch' }))
    await waitFor(() => expect(calls.launch).toHaveBeenCalled())
    expect(calls.launch.mock.calls[0][0]).toMatchObject({
      prompt: ' mine\nsecond ', ticket_key: 'PROJ-2', ticket_project: 'P', ticket_board: 'b', origin: 'seen', action: 'build', label: 'PROJ-2 Build', cwd: '/w', agent: 'work',
    })
  })

  it.each([
    ['moved', () => Promise.resolve({ moved: true, status: 'In Progress' }), { title: 'PROJ-2 is now In Progress' }],
    ['left, with the reason', () => Promise.resolve({ moved: false, why: 'Turn it on.' }), { title: 'PROJ-2 was not moved', description: 'Turn it on.', variant: 'warning' }],
    ['left, as the source failed', () => Promise.reject(new Error('No answer.')), { title: 'PROJ-2 may not have been moved', description: 'No answer.', variant: 'warning' }],
    ['left without a word, with the setting off', () => Promise.resolve({ moved: false }), null],
  ])('tells once the session runs, and the ticket is %s', async (_what, done, told) => {
    taskApi.prompt.mockResolvedValue(answer())
    taskApi.started.mockImplementation(done)
    calls.launch.mockResolvedValue({ session: make({ id: 'new' }), attach_command: 'a' })
    const { dialog } = await openStart()
    expect(taskApi.started).not.toHaveBeenCalled()
    fireEvent.click(within(dialog).getByRole('button', { name: 'Launch' }))
    await waitFor(() => expect(taskApi.started).toHaveBeenCalledWith('b', 'PROJ-2'))
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
    if (told) await waitFor(() => expect(world.toast).toHaveBeenCalledWith(told))
    else expect(world.toast).not.toHaveBeenCalled()
  })

  it('moves no ticket when the session did not start', async () => {
    taskApi.prompt.mockResolvedValue(answer())
    calls.launch.mockRejectedValue(new Error('no tmux'))
    const { dialog } = await openStart()
    fireEvent.click(within(dialog).getByRole('button', { name: 'Launch' }))
    await waitFor(() => expect(dialog).toHaveTextContent('no tmux'))
    expect(taskApi.started).not.toHaveBeenCalled()
  })

  it('reads another prompt for another agent only while it is untouched', async () => {
    taskApi.prompt.mockImplementation((_a: string, _k: object, agent?: string) =>
      Promise.resolve(answer({ agent: agent ?? 'work', prompt: `for ${agent ?? 'work'}` })))
    const { dialog, field } = await openStart()
    fireEvent.change(field('Agent'), { target: { value: 'other' } })
    await waitFor(() => expect(field('Prompt')).toHaveValue('for other'))
    fireEvent.change(field('Prompt'), { target: { value: 'edited' } })
    fireEvent.change(field('Agent'), { target: { value: 'work' } })
    expect(field('Prompt')).toHaveValue('edited')
    expect(taskApi.prompt).toHaveBeenCalledTimes(2)
    fireEvent.click(within(dialog).getByRole('button', { name: "Use the action's prompt" }))
    await waitFor(() => expect(field('Prompt')).toHaveValue('for work'))
  })

  it("keeps the notes of the prompt that was edited when another agent's arrives", async () => {
    let arrive = (_: ActionPrompt) => {}
    taskApi.prompt.mockImplementation((_a: string, _k: object, agent?: string) =>
      agent === 'other'
        ? new Promise<ActionPrompt>((resolve) => (arrive = resolve))
        : Promise.resolve(answer({ prompt: 'do {type} Title', uses: ['title', 'type'], unfilled: ['type'] })))
    const { dialog, field } = await openStart()
    fireEvent.change(field('Agent'), { target: { value: 'other' } })
    fireEvent.change(field('Prompt'), { target: { value: 'do {type} Title, edited' } })
    await act(async () => arrive(answer({ agent: 'other', prompt: 'plain' })))
    expect(field('Prompt')).toHaveValue('do {type} Title, edited')
    expect(dialog).toHaveTextContent('which other people can write')
    expect(dialog).toHaveTextContent('Nothing is known for {type}')
    expect(within(dialog).getByRole('button', { name: "Use the action's prompt" })).toBeInTheDocument()
  })

  it.each([
    ['those of its project', [{ path: '/w', project: 'P' }, { path: '/w-api', project: 'P' }, { path: '/other', project: 'Q' }, { path: '/loose' }], ['/w', '/w-api']],
    ['all, where the server names no project', [{ path: '/w' }, { path: '/loose' }], ['/w', '/loose']],
  ])('offers as folders %s', async (_what, choices, offered) => {
    world.choices = () => Promise.resolve(choices)
    taskApi.prompt.mockResolvedValue(answer())
    const { dialog, field } = await openStart()
    fireEvent.click(field('Folder'))
    await waitFor(() => expect(within(dialog).getAllByRole('option').map((one) => one.getAttribute('title')).filter((title) => title?.startsWith('/')).sort()).toEqual([...offered].sort()))
  })

  it('keeps the home folder for short paths and for the project of a typed one', async () => {
    world.choices = () => Promise.resolve([{ path: '/h/u/w', project: 'P' }, { path: '/h/u/q', project: 'Q' }, { path: '/h/u', home: true }])
    taskApi.prompt.mockResolvedValue(answer())
    const { dialog, field } = await openStart()
    fireEvent.click(field('Folder'))
    await waitFor(() => expect(within(dialog).getByTitle('/h/u/w')).toHaveTextContent('~'))
    expect(within(dialog).queryByTitle('/h/u')).toBeNull()
    expect(within(dialog).queryByTitle('/h/u/q')).toBeNull()
    fireEvent.change(field('Folder'), { target: { value: '~/q' } })
    expect(dialog).toHaveTextContent('Project: Q')
  })

  it('warns of ticket text and of missing values, and needs a folder', async () => {
    taskApi.prompt.mockResolvedValue(answer({ cwd: '', uses: ['title'], unfilled: ['type'] }))
    const { dialog, field } = await openStart()
    expect(dialog).toHaveTextContent('which other people can write')
    expect(dialog).toHaveTextContent('Nothing is known for {type}')
    expect(field('Folder')).toHaveValue('')
    expect(field('Folder')).toBeRequired()
  })
})

describe('a reading of the list that failed', () => {
  afterEach(() => vi.useRealTimers())

  it('is asked again while the source is still being asked, and can be asked by hand', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true })
    taskApi.list.mockResolvedValueOnce(listOf([loose], { loading: true })).mockRejectedValueOnce(new Error('no line')).mockResolvedValue(listOf([loose], { loading: true }))
    openPage()
    await screen.findByRole('link', { name: 'Loose end' })
    await act(() => vi.advanceTimersByTimeAsync(LOADING_POLL_MS))
    expect(await screen.findByRole('alert')).toHaveTextContent('no line')
    expect(screen.getByRole('button', { name: 'Read again' })).toBeEnabled()
    expect(screen.getByRole('button', { name: 'Try again' })).toBeInTheDocument()
    await act(() => vi.advanceTimersByTimeAsync(LOADING_POLL_MS))
    await waitFor(() => expect(screen.queryByRole('alert')).toBeNull())
    expect(taskApi.list).toHaveBeenCalledTimes(3)
  })
})

describe('"Tickets" on a phone', () => {
  it('goes back to the list itself after a linked ticket, so that Back does not open the first again', async () => {
    onScreen(false)
    taskApi.ticket.mockImplementation((_b: string, key: string) =>
      Promise.resolve(detailOf(key === 'PROJ-3' ? loose : epic, key === 'PROJ-3' ? { related: [{ key: 'PROJ-1', title: 'Big thing' }] } : {})))
    const history = createBrowserHistory()
    window.history.replaceState(null, '', '/tasks')
    renderInRouter(TasksPage, '/tasks', '/tasks', history)
    const row = await screen.findByRole('link', { name: 'Loose end' })
    const list = history.location.state.__TSR_index
    fireEvent.click(row)
    const related = await screen.findByRole('region', { name: 'Related' })
    fireEvent.click(within(related).getByRole('link'))
    await screen.findByRole('region', { name: 'Ticket PROJ-1' })
    const steps = window.history.length
    fireEvent.click(screen.getByRole('button', { name: 'Tickets' }))
    await waitFor(() => expect(window.location.search).not.toContain('ticket='))
    // Gone back, and no step added: what was opened is still ahead.
    expect(window.history.length).toBe(steps)
    expect(history.location.state.__TSR_index).toBe(list)
  })
})

describe('the words on the scene', () => {
  it('say when the tickets were read on a surface of their own', async () => {
    openPage()
    expect(await screen.findByText(/^Read 2h/)).toHaveClass('glass')
  })
})
