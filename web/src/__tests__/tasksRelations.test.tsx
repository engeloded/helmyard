import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { screen, fireEvent, within, waitFor } from '@testing-library/react'
import type { Task, TaskBoard, TaskDetail, TaskOutcome, TaskRef } from '../api/tasks'
import { facetsOf, groupings } from '../lib/tasks/facets'
import { bulkChanges, shownValue, shownValues } from '../lib/tasks/fields'
import { relate } from '../lib/tasks/relations'
import { resetWorld } from './homeWorld'
import { boardOf, detailOf, field, onScreen, serve, taskApi, taskOf } from './tasksWorld'
import { openPage } from './tasksHarness'

vi.mock('../api/tasks', async () => (await import('./tasksWorld')).taskClient)
vi.mock('../api/client', async () => {
  const { world, calls } = await import('./homeWorld')
  const { taskClient } = await import('./tasksWorld')
  return {
    ...taskClient,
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

/** A board whose tickets hold each other and have milestones. */
const board = (milestones: string[] = ['v1', 'v2']): TaskBoard => {
  const plain = boardOf({ parent: 'Parent issue' })
  const choice = milestones.length > 0
  return {
    ...plain,
    fields: [
      ...plain.fields,
      field('milestone', choice ? 'choice' : 'line', { name: 'Milestone', values: choice ? ['', ...milestones] : [], bulk: choice, new: choice }),
      field('parent', 'line', { name: 'Parent issue', new: true }),
      field('members', 'tickets', { name: 'Sub-issues' }),
      field('depends_on', 'tickets', { name: 'Blocked by' }),
    ],
  }
}

const one = taskOf('A-1', { title: 'First', extra: { milestone: ['v2'] } })
const two = taskOf('A-2', { title: 'Second', parent: 'A-1', extra: { milestone: ['v1'] } })
const three = taskOf('A-3', { title: 'Third' })
const all = [one, two, three]
const child: TaskRef = { key: 'A-2', title: 'Second', state: 'todo', status: 'Open' }
const far: TaskRef = { key: 'Z-9', title: 'Elsewhere', away: true, url: 'https://example.test/z9' }
const EDITABLE = ['title', 'status', 'milestone', 'parent', 'members', 'depends_on']

const details = (more: Record<string, Partial<TaskDetail>>) =>
  taskApi.ticket.mockImplementation((_board: string, key: string) => {
    const task = all.find((each) => each.key === key)!
    return Promise.resolve(detailOf(task, { editable: EDITABLE, ...more[key] }))
  })

beforeEach(() => {
  resetWorld()
  Object.values(taskApi).forEach((call) => call.mockReset())
  onScreen(true)
  serve(all, board())
  details({ 'A-1': { members: [child], depends_on: [far] }, 'A-2': { epic: { key: 'A-1', title: 'First' } } })
})
afterEach(() => vi.unstubAllGlobals())

const done: TaskOutcome[] = [{ key: 'A-1', done: true }]

async function openTicket(key = 'A-1') {
  openPage(`?ticket=${key}`)
  const panel = await screen.findByRole('region', { name: `Ticket ${key}` })
  await within(panel).findByRole('combobox', { name: 'Status' })
  return panel
}

const offered = (input: HTMLElement) => [...document.getElementById(input.getAttribute('list')!)!.querySelectorAll('option')].map((o) => [o.value, o.getAttribute('label')])
const sent = (change: object) => waitFor(() => expect(taskApi.change).toHaveBeenLastCalledWith('b', [change], []))
const enter = (input: HTMLElement, value: string) => {
  fireEvent.change(input, { target: { value } })
  fireEvent.keyDown(input, { key: 'Enter' })
}

describe('what the fields say', () => {
  it('knows the parent and the sub-issues', () => {
    expect(shownValue(two, 'parent')).toBe('A-1')
    expect(shownValue(one, 'parent')).toBe('')
    expect(shownValues(detailOf(one, { members: [child, { key: 'A-3', entry: 'A-3 later' }] }), 'members')).toEqual([
      { entry: 'A-2', label: 'A-2' },
      { entry: 'A-3 later', label: 'A-3' },
    ])
  })

  it('filters and groups by milestone in the order of the board, and by the parent once', () => {
    const facets = facetsOf(board(), all, relate(all))
    expect(facets.map((facet) => facet.id).filter((id) => ['parent', 'members', 'depends_on', 'milestone'].includes(id))).toEqual(['parent', 'milestone'])
    expect(groupings(facets).find((facet) => facet.id === 'milestone')?.values.map((value) => value.value)).toEqual(['v1', 'v2'])
  })

  it('takes a milestone away from many', () => {
    const milestone = board().fields.find((each) => each.id === 'milestone')!
    expect(bulkChanges(all as Task[], milestone, 'set', '')).toEqual([
      { key: 'A-1', field: 'milestone', from: 'v2', to: '' },
      { key: 'A-2', field: 'milestone', from: 'v1', to: '' },
    ])
  })
})

describe('a value that is not what it looks like', () => {
  const cleaned = taskOf('A-1', { title: 'First', extra: { milestone: ['v1'] }, seen: { milestone: 'sha256:aa' } })

  it('is not taken for the same in a change of many', () => {
    const milestone = board().fields.find((each) => each.id === 'milestone')!
    expect(bulkChanges([cleaned, two], milestone, 'set', 'v1')).toEqual([{ key: 'A-1', field: 'milestone', from: 'sha256:aa', to: 'v1' }])
  })

  it('can be changed to the one that looks the same', async () => {
    taskApi.change.mockResolvedValue(done)
    details({ 'A-1': cleaned })
    const panel = await openTicket()
    fireEvent.change(within(panel).getByRole('combobox', { name: 'Milestone' }), { target: { value: 'v1' } })
    await sent({ key: 'A-1', field: 'milestone', from: 'sha256:aa', to: 'v1' })
  })
})

describe('the relations of the open ticket', () => {
  it('shows what it holds once, with links, and changes it', async () => {
    const panel = await openTicket()
    const held = within(panel).getByRole('region', { name: 'Tickets in it' })
    expect(within(held).getByRole('link', { name: /A-2\s*Second/ })).toBeInTheDocument()
    expect(held).toHaveTextContent('0 of 1 closed')
    expect(within(panel).getAllByRole('link', { name: /A-2\s*Second/ })).toHaveLength(1)
    expect(within(panel).queryByText('Sub-issues')).toBeNull()

    taskApi.change.mockResolvedValue(done)
    const reads = { ticket: taskApi.ticket.mock.calls.length, list: taskApi.list.mock.calls.length }
    fireEvent.click(within(held).getByRole('button', { name: 'Remove A-2 from sub-issues' }))
    await sent({ key: 'A-1', field: 'members', remove: 'A-2' })
    // Progress, blocked marks and the tree come from both.
    await waitFor(() => expect(taskApi.ticket.mock.calls.length).toBeGreaterThan(reads.ticket))
    await waitFor(() => expect(taskApi.list.mock.calls.length).toBeGreaterThan(reads.list))

    const add = within(held).getByRole('combobox', { name: 'Add to sub-issues' })
    await waitFor(() => expect(add).toBeEnabled())
    expect(offered(add)).toEqual([['A-3', 'Third']])
    enter(add, 'A-3')
    await sent({ key: 'A-1', field: 'members', add: 'A-3' })
  })

  it('keeps what was typed when it is refused', async () => {
    const panel = await openTicket()
    taskApi.change.mockResolvedValue([{ key: 'A-1', done: false, error: 'A-3 is a part of A-9 already.' }])
    const add = within(panel).getByRole('combobox', { name: 'Add to sub-issues' })
    enter(add, 'A-3')
    expect(await within(panel).findByRole('alert')).toHaveTextContent('A-3 is a part of A-9 already.')
    expect(add).toHaveValue('A-3')
  })

  it('can add to a ticket that holds nothing', async () => {
    const panel = await openTicket('A-3')
    const held = within(panel).getByRole('region', { name: 'Tickets in it' })
    expect(within(held).queryByRole('list')).toBeNull()
    expect(within(held).getByRole('combobox', { name: 'Add to sub-issues' })).toBeInTheDocument()
  })

  it('only lists what cannot be changed', async () => {
    details({ 'A-1': { members: [child], editable: ['title', 'status'] } })
    const panel = await openTicket()
    const held = within(panel).getByRole('region', { name: 'Tickets in it' })
    expect(within(held).getByRole('link', { name: /A-2/ })).toBeInTheDocument()
    expect(within(panel).queryByRole('button', { name: /sub-issues/ })).toBeNull()
    expect(within(panel).queryByText('Sub-issues')).toBeNull()
  })

  it('links a blocker of another repository to its own page, once', async () => {
    const panel = await openTicket()
    const links = within(panel).getAllByRole('link', { name: /Z-9/ })
    expect(links).toHaveLength(1)
    expect(links[0]).toHaveAttribute('href', 'https://example.test/z9')
    expect(within(panel).queryByRole('region', { name: 'Waits for' })).toBeNull()
    taskApi.change.mockResolvedValue(done)
    fireEvent.click(within(panel).getByRole('button', { name: 'Remove Z-9 from blocked by' }))
    await sent({ key: 'A-1', field: 'depends_on', remove: 'Z-9' })
  })

  it('shows the parent as a link, and takes it away with an empty value', async () => {
    const panel = await openTicket('A-2')
    expect(within(panel).getByRole('navigation', { name: 'Part of' })).toHaveTextContent('A-1')
    expect(within(panel).getAllByText('Parent issue')).toHaveLength(1)
    // The way above and the field.
    expect(within(panel).getAllByRole('link', { name: /A-1\s*First/ })).toHaveLength(2)
    taskApi.change.mockResolvedValue([{ key: 'A-2', done: true }])
    fireEvent.click(within(panel).getByRole('button', { name: 'Edit parent issue' }))
    const input = within(panel).getByRole('combobox', { name: 'Parent issue' })
    expect(offered(input)).toEqual([['A-1', 'First'], ['A-3', 'Third']])
    enter(input, '')
    await sent({ key: 'A-2', field: 'parent', from: 'A-1', to: '' })
  })

  it('keeps a parent that is refused', async () => {
    const panel = await openTicket('A-3')
    taskApi.change.mockResolvedValue([{ key: 'A-3', done: false, error: 'GitHub refused this.' }])
    fireEvent.click(within(panel).getByRole('button', { name: 'Edit parent issue' }))
    const input = within(panel).getByRole('combobox', { name: 'Parent issue' })
    enter(input, 'A-2')
    expect(await within(panel).findByRole('alert')).toHaveTextContent('GitHub refused this.')
    expect(input).toHaveValue('A-2')
  })

  it('offers the milestones of the listed tickets where the board knows none', async () => {
    serve(all, board([]))
    details({})
    const panel = await openTicket('A-3')
    taskApi.change.mockResolvedValue([{ key: 'A-3', done: true }])
    fireEvent.click(within(panel).getByRole('button', { name: 'Edit milestone' }))
    const input = within(panel).getByRole('combobox', { name: 'Milestone' })
    expect(offered(input)).toEqual([['v1', null], ['v2', null]])
    enter(input, 'v1')
    await sent({ key: 'A-3', field: 'milestone', from: '', to: 'v1' })
  })
})

describe('many tickets and new ones', () => {
  it('offers the milestone with None, and none of the relations', async () => {
    openPage()
    fireEvent.click(await screen.findByRole('checkbox', { name: 'Select A-1' }))
    const bar = screen.getByRole('toolbar', { name: 'Selected tickets' })
    for (const name of [/Parent/, /Sub-issues/, /Blocked by/]) expect(within(bar).queryByRole('button', { name })).toBeNull()
    fireEvent.click(within(bar).getByRole('button', { name: 'Milestone' }))
    const dialog = await screen.findByRole('dialog')
    const choice = within(dialog).getByRole('combobox', { name: 'Milestone' })
    expect(within(choice).getAllByRole('option').map((o) => o.textContent)).toEqual(['Choose…', 'None', 'v1', 'v2'])
    taskApi.change.mockResolvedValue(done)
    fireEvent.change(choice, { target: { value: '' } })
    fireEvent.click(within(dialog).getByRole('button', { name: 'Change 1' }))
    await waitFor(() => expect(taskApi.change).toHaveBeenCalledWith('b', [{ key: 'A-1', field: 'milestone', from: 'v2', to: '' }]))
  })

  it('makes a ticket with a milestone and a parent', async () => {
    openPage()
    fireEvent.click(await screen.findByRole('button', { name: 'New ticket' }))
    const dialog = await screen.findByRole('dialog')
    taskApi.create.mockResolvedValue({ ticket: taskOf('A-4'), lost: [] })
    fireEvent.change(within(dialog).getByLabelText('Title'), { target: { value: 'New one' } })
    fireEvent.change(within(dialog).getByLabelText('Milestone'), { target: { value: 'v2' } })
    const parent = within(dialog).getByRole('combobox', { name: /Parent issue/ })
    expect(offered(parent)).toContainEqual(['A-1', 'First'])
    fireEvent.change(parent, { target: { value: 'A-1' } })
    fireEvent.click(within(dialog).getByRole('button', { name: 'Create' }))
    await waitFor(() => expect(taskApi.create).toHaveBeenCalledWith('b', { title: ['New one'], milestone: ['v2'], parent: ['A-1'] }))
  })
})

describe('lists that the source cut short', () => {
  it('says that there are more', async () => {
    details({ 'A-1': { editable: ['title', 'status'], members: [child], blocks: [far], more: ['members', 'blocks'] } })
    const panel = await openTicket()
    for (const name of ['Tickets in it', 'Others wait for it']) {
      expect(within(within(panel).getByRole('region', { name })).getByText('There are more than are shown here.')).toBeTruthy()
    }
  })
})
