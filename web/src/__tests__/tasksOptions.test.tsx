import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { screen, fireEvent, within, waitFor } from '@testing-library/react'
import type { TaskField, TaskLook } from '../api/tasks'
import { resetWorld } from './homeWorld'
import { boardOf, detailOf, field, onScreen, serve, taskApi, taskOf } from './tasksWorld'
import { openPage } from './tasksHarness'
import { valueOf } from '../lib/tasks/fields'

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

// Jira's way: a value is an id, and the user reads its label.
const options = (...pairs: [string, string][]) => pairs.map(([value, label]) => ({ value, label }))
const withOptions = (id: string, kind: TaskField['kind'], pairs: [string, string][], more: Partial<TaskField> = {}) =>
  field(id, kind, { values: pairs.map(([, label]) => label), options: options(...pairs), ...more })

const plain = boardOf()
const board = boardOf({
  can: { ...plain.can, order: true, bulk: 'together' },
  types: [{ id: '10', name: 'Task', level: 0 }, { id: '20', name: 'Initiative', level: 1 }],
  fields: [
    ...plain.fields.filter(({ id }) => id !== 'labels'),
    withOptions('type', 'choice', [['10', 'Task'], ['20', 'Initiative']], { new: true, required: true }),
    withOptions('area', 'choice', [['a1', 'web'], ['a2', 'web'], ['a3', 'core']], { new: true, bulk: true }),
    withOptions('team', 'list', [['t1', 'Red'], ['t2', 'Blue']], { new: true, bulk: true }),
  ],
})
const one = taskOf('A-1', { title: 'First', extra: { area: ['web'], team: ['Red'] }, seen: { area: 'a2' }, names: { team: { Red: 't1' } } })
const three = taskOf('A-3', { title: 'Third' })

beforeEach(() => {
  resetWorld()
  Object.values(taskApi).forEach((call) => call.mockReset())
  onScreen(true)
  vi.stubGlobal('ResizeObserver', class { observe() {} unobserve() {} disconnect() {} })
  serve([one, three], board)
  taskApi.create.mockResolvedValue({ ticket: taskOf('A-20', { title: 'New' }), lost: [] })
  taskApi.change.mockImplementation((_board: string, changes: { key: string }[]) => Promise.resolve(changes.map(({ key }) => ({ key, done: true }))))
  taskApi.look.mockResolvedValue({ code: 'c1', done: false, created: [], closed: [], changed: [], holders: [], active: [], notes: [], problems: [] } satisfies TaskLook)
})
afterEach(() => vi.unstubAllGlobals())

const words = (select: HTMLElement) => within(select).getAllByRole('option').map((option) => option.textContent)
const dialog = () => screen.findByRole('dialog')
const add = (where: HTMLElement, to: string, value: string) => {
  const input = within(where).getByRole('combobox', { name: `Add to ${to}` })
  fireEvent.change(input, { target: { value } })
  fireEvent.keyDown(input, { key: 'Enter' })
}
const create = (where: HTMLElement) => {
  fireEvent.change(within(where).getByLabelText('Title'), { target: { value: 'New' } })
  fireEvent.click(within(where).getByRole('button', { name: 'Create' }))
}

describe('a field whose values have labels', () => {
  it('shows labels in a new ticket, and sends values', async () => {
    openPage()
    fireEvent.click(await screen.findByRole('button', { name: 'New ticket' }))
    const form = await dialog()
    expect(words(within(form).getByLabelText('Type'))).toEqual(['Task', 'Initiative'])
    expect(within(form).getByLabelText('Type')).toHaveValue('10')
    fireEvent.change(within(form).getByLabelText('Area'), { target: { value: 'a3' } })
    add(form, 'team', 'Blue')
    expect(within(form).getByRole('button', { name: 'Remove Blue from team' })).toBeInTheDocument()
    create(form)
    await waitFor(() => expect(taskApi.create).toHaveBeenCalledWith('b', { title: ['New'], type: ['10'], area: ['a3'], team: ['t2'] }))
  })

  it('marks what one ticket has by its value, and changes it by values', async () => {
    taskApi.ticket.mockResolvedValue(detailOf(one, { editable: ['area', 'team'] }))
    openPage('?ticket=A-1')
    const panel = await screen.findByRole('region', { name: 'Ticket A-1' })
    const area = await within(panel).findByRole('combobox', { name: 'Area' })
    // Two options are called "web": the one that the ticket says is marked.
    expect(area).toHaveValue('a2')
    expect(words(area)).toEqual(['None', 'web', 'web', 'core'])
    fireEvent.change(area, { target: { value: 'a1' } })
    await waitFor(() => expect(taskApi.change).toHaveBeenLastCalledWith('b', [{ key: 'A-1', field: 'area', from: 'a2', to: 'a1' }], []))
    add(panel, 'team', 'Blue')
    await waitFor(() => expect(taskApi.change).toHaveBeenLastCalledWith('b', [{ key: 'A-1', field: 'team', add: 't2' }], []))
    await waitFor(() => expect(within(panel).getByRole('button', { name: 'Remove Red from team' })).toHaveAttribute('aria-disabled', 'false'))
    fireEvent.click(within(panel).getByRole('button', { name: 'Remove Red from team' }))
    await waitFor(() => expect(taskApi.change).toHaveBeenLastCalledWith('b', [{ key: 'A-1', field: 'team', remove: 't1' }], []))
  })

  const many = async (name: string) => {
    openPage()
    for (const key of ['A-1', 'A-3']) fireEvent.click(await screen.findByRole('checkbox', { name: `Select ${key}` }))
    const bar = screen.getByRole('toolbar', { name: 'Selected tickets' })
    const button = within(bar).queryByRole('button', { name })
    if (button) fireEvent.click(button)
    else {
      fireEvent.keyDown(within(bar).getByRole('button', { name: 'More…' }), { key: 'Enter' })
      fireEvent.click(await screen.findByRole('menuitem', { name: `${name}…` }))
    }
    return dialog()
  }
  const send = async (where: HTMLElement) => {
    const button = within(where).getByRole('button', { name: /^Change \d/ })
    await waitFor(() => expect(button).toBeEnabled())
    fireEvent.click(button)
  }

  it('changes many tickets to a value, and leaves those that have it', async () => {
    const form = await many('Area')
    const area = within(form).getByRole('combobox', { name: 'Area' })
    expect(words(area)).toEqual(['Choose…', 'web', 'web', 'core'])
    fireEvent.change(area, { target: { value: 'a2' } })
    expect(within(form).getByText(/1 is that way already/)).toBeInTheDocument()
    await send(form)
    await waitFor(() => expect(taskApi.change).toHaveBeenCalledWith('b', [{ key: 'A-3', field: 'area', from: '', to: 'a2' }]))
  })

  it('adds to many tickets the value of the label that is typed', async () => {
    const form = await many('Team')
    fireEvent.change(within(form).getByRole('combobox', { name: 'Team' }), { target: { value: 'Blue' } })
    await send(form)
    await waitFor(() => expect(taskApi.change).toHaveBeenCalledWith('b', [{ key: 'A-1', field: 'team', add: 't2' }, { key: 'A-3', field: 'team', add: 't2' }]))
  })

  it('makes a holder of level 1 for the selected tickets, whatever it is called', async () => {
    openPage()
    for (const key of ['A-1', 'A-3']) fireEvent.click(await screen.findByRole('checkbox', { name: `Select ${key}` }))
    fireEvent.keyDown(within(screen.getByRole('toolbar', { name: 'Selected tickets' })).getByRole('button', { name: 'More…' }), { key: 'Enter' })
    fireEvent.click(await screen.findByRole('menuitem', { name: 'New epic of these…' }))
    const form = await dialog()
    expect(words(within(form).getByLabelText('Type'))).toEqual(['Initiative'])
    create(form)
    await waitFor(() => expect(taskApi.create).toHaveBeenCalledWith('b', { title: ['New'], type: ['20'] }))
  })
})

describe('a kind of field that the page does not write', () => {
  const assignee = (more: Partial<TaskField> = {}) => field('people', 'person', { name: 'Assignee', bulk: true, new: true, ...more })
  const taken = taskOf('A-1', { title: 'First', people: ['Ann'] })
  const dated = taskOf('A-3', { title: 'Third', extra: { due: ['2030-01-02'] } })
  const jira = (more: Partial<TaskField> = {}) => ({ ...board, types: undefined, fields: [...plain.fields, assignee(more), field('due', 'date', { bulk: true, new: true })] })

  it('is shown on a ticket, and cannot be typed into', async () => {
    serve([taken, dated], jira())
    taskApi.ticket.mockResolvedValue(detailOf(taken, { editable: ['people', 'due'] }))
    openPage('?ticket=A-1')
    const panel = await screen.findByRole('region', { name: 'Ticket A-1' })
    expect(await within(panel).findByText('Assignee')).toBeInTheDocument()
    expect(within(panel).getByText('Ann')).toBeInTheDocument()
    expect(within(panel).queryByRole('button', { name: 'Edit assignee' })).toBeNull()
    expect(within(panel).queryByLabelText(/assignee/i)).toBeNull()
  })

  it('is left out of the bar for many and of the new ticket', async () => {
    serve([taken, dated], jira())
    openPage()
    fireEvent.click(await screen.findByRole('checkbox', { name: 'Select A-1' }))
    const bar = screen.getByRole('toolbar', { name: 'Selected tickets' })
    expect(within(bar).getByRole('button', { name: 'Status' })).toBeInTheDocument()
    for (const name of ['Assignee', 'Due']) expect(within(bar).queryByRole('button', { name })).toBeNull()
    fireEvent.click(screen.getByRole('button', { name: 'New ticket' }))
    const form = await dialog()
    for (const name of [/Assignee/, /Due/]) expect(within(form).queryByLabelText(name)).toBeNull()
    create(form)
    await waitFor(() => expect(taskApi.create).toHaveBeenCalledWith('b', { title: ['New'] }))
  })

  it('says where a new ticket is made, when the field is required', async () => {
    serve([taken, dated], jira({ required: true }))
    openPage()
    fireEvent.click(await screen.findByRole('button', { name: 'New ticket' }))
    const form = await dialog()
    expect(within(form).getByText('Assignee has to be set in A source.')).toBeInTheDocument()
    expect(within(form).getByRole('button', { name: 'Create' })).toBeDisabled()
    fireEvent.change(within(form).getByLabelText('Title'), { target: { value: 'New' } })
    fireEvent.submit(within(form).getByRole('button', { name: 'Create' }).closest('form')!)
    expect(taskApi.create).not.toHaveBeenCalled()
  })

  it('leaves the assignees of a list as they were', async () => {
    serve([taken, dated], { ...board, types: undefined, fields: [...plain.fields, field('people', 'list', { name: 'Assignees', values: ['Ann', 'Bob'], bulk: true, new: true })] })
    taskApi.ticket.mockResolvedValue(detailOf(taken, { editable: ['people'] }))
    openPage('?ticket=A-1')
    const panel = await screen.findByRole('region', { name: 'Ticket A-1' })
    await within(panel).findByRole('combobox', { name: 'Add to assignees' })
    add(panel, 'assignees', 'Bob')
    await waitFor(() => expect(taskApi.change).toHaveBeenLastCalledWith('b', [{ key: 'A-1', field: 'people', add: 'Bob' }], []))
  })
})

describe('the value of a label', () => {
  it('is that of its option, and of none where two have the label', () => {
    const area = withOptions('area', 'choice', [['a1', 'web'], ['a2', 'web'], ['a3', 'core']])
    expect(valueOf(area, 'core')).toBe('a3')
    expect(valueOf(area, 'web')).toBe('web')
    expect(valueOf(area, 'new')).toBe('new')
  })
})

describe('a field without options', () => {
  it('shows and sends its values as before', async () => {
    serve([one, three], { ...board, types: undefined, fields: [...plain.fields, field('type', 'choice', { values: ['Task', 'Epic'], new: true, required: true })] })
    openPage()
    fireEvent.click(await screen.findByRole('button', { name: 'New ticket' }))
    const form = await dialog()
    expect(words(within(form).getByLabelText('Type'))).toEqual(['Task', 'Epic'])
    add(form, 'labels', 'red')
    create(form)
    await waitFor(() => expect(taskApi.create).toHaveBeenCalledWith('b', { title: ['New'], type: ['Task'], labels: ['red'] }))
  })
})
