import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { screen, fireEvent, within, waitFor } from '@testing-library/react'
import type { TaskOutcome } from '../api/tasks'
import { APIError } from '../api/types'
import { resetWorld, world } from './homeWorld'
import { boardOf, detailOf, field, onScreen, serve, taskApi, taskOf } from './tasksWorld'
import { openPage } from './tasksHarness'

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

const one = taskOf('A-1', { title: 'First', labels: ['red'] })
const two = taskOf('A-2', { title: 'Second', seen: { status: 'digest' } })
const three = taskOf('A-3', { title: 'Third', status: 'Shut', state: 'done' })

beforeEach(() => {
  resetWorld()
  Object.values(taskApi).forEach((call) => call.mockReset())
  onScreen(true)
  serve([one, two, three])
})
afterEach(() => vi.unstubAllGlobals())

const done = (key: string): TaskOutcome => ({ key, done: true })
const answers = (...outcomes: TaskOutcome[][]) => outcomes.forEach((next) => taskApi.change.mockResolvedValueOnce(next))

async function openTicket(key = 'A-1') {
  openPage(`?ticket=${key}`)
  const panel = await screen.findByRole('region', { name: `Ticket ${key}` })
  await within(panel).findByRole('combobox', { name: 'Status' })
  return panel
}

describe('changing one ticket', () => {
  it('sends one field, from what was seen, and shows the ticket anew', async () => {
    const panel = await openTicket('A-2')
    answers([done('A-2')])
    const read = taskApi.ticket.mock.calls.length
    fireEvent.change(within(panel).getByRole('combobox', { name: 'Status' }), { target: { value: 'Doing' } })
    await waitFor(() => expect(taskApi.change).toHaveBeenCalledWith('b', [{ key: 'A-2', field: 'status', from: 'digest', to: 'Doing' }], []))
    await waitFor(() => expect(taskApi.ticket.mock.calls.length).toBeGreaterThan(read))
  })

  it('offers only the moves and the fields that this ticket allows now', async () => {
    taskApi.ticket.mockResolvedValue(detailOf(one, { editable: ['status'], can_comment: false }))
    const panel = await openTicket()
    expect(within(within(panel).getByRole('combobox', { name: 'Status' })).getAllByRole('option').map((o) => o.textContent)).toEqual(['Open', 'Doing'])
    for (const name of [/Edit/, /Remove/]) expect(within(panel).queryByRole('button', { name })).toBeNull()
    expect(within(panel).queryByRole('textbox')).toBeNull()
  })

  it('takes a title back with Escape and saves it once on Enter', async () => {
    const panel = await openTicket()
    const edit = () => {
      fireEvent.click(within(panel).getByRole('button', { name: 'Edit title' }))
      return within(panel).getByRole('textbox', { name: 'Title' })
    }
    fireEvent.change(edit(), { target: { value: 'No' } })
    fireEvent.keyDown(within(panel).getByRole('textbox', { name: 'Title' }), { key: 'Escape' })
    expect(within(panel).getByRole('heading', { name: 'First' })).toBeInTheDocument()
    answers([done('A-1')])
    const input = edit()
    fireEvent.change(input, { target: { value: 'Better' } })
    fireEvent.keyDown(input, { key: 'Enter' })
    fireEvent.blur(input)
    await waitFor(() => expect(within(panel).queryByRole('textbox', { name: 'Title' })).toBeNull())
    expect(taskApi.change.mock.calls).toEqual([['b', [{ key: 'A-1', field: 'title', from: 'First', to: 'Better' }], []]])
  })

  it('adds and removes one label at a time', async () => {
    const panel = await openTicket()
    answers([done('A-1')], [{ key: 'A-1', done: false, error: 'That label is not known.' }])
    fireEvent.click(within(panel).getByRole('button', { name: 'Remove red from labels' }))
    await waitFor(() => expect(taskApi.change).toHaveBeenLastCalledWith('b', [{ key: 'A-1', field: 'labels', remove: 'red' }], []))
    const add = within(panel).getByRole('combobox', { name: 'Add to labels' })
    await waitFor(() => expect(add).toBeEnabled())
    fireEvent.change(add, { target: { value: 'green' } })
    fireEvent.keyDown(add, { key: 'Enter' })
    expect(await within(panel).findByRole('alert')).toHaveTextContent('That label is not known.')
    expect(add).toHaveValue('green')
  })

  const conflict = { field: 'status', from: 'Open', now: 'Shut', to: 'Doing', seen: 'now-digest' }

  it('shows a conflict, and writes over it only when told to', async () => {
    const panel = await openTicket()
    answers([{ key: 'A-1', done: false, conflict }], [done('A-1')])
    fireEvent.change(within(panel).getByRole('combobox', { name: 'Status' }), { target: { value: 'Doing' } })
    const dialog = await screen.findByRole('dialog')
    for (const text of ['Open', 'Shut', 'Doing']) expect(within(dialog).getByText(text)).toBeInTheDocument()
    fireEvent.click(within(dialog).getByRole('button', { name: 'Write mine' }))
    await waitFor(() => expect(taskApi.change).toHaveBeenLastCalledWith('b', [{ key: 'A-1', field: 'status', from: 'now-digest', to: 'Doing' }], []))
  })

  it('keeps what is there, and reads it', async () => {
    const panel = await openTicket()
    answers([{ key: 'A-1', done: false, conflict }])
    const read = taskApi.ticket.mock.calls.length
    fireEvent.change(within(panel).getByRole('combobox', { name: 'Status' }), { target: { value: 'Doing' } })
    fireEvent.click(await screen.findByRole('button', { name: 'Keep what is there' }))
    await waitFor(() => expect(taskApi.ticket.mock.calls.length).toBeGreaterThan(read))
    expect(taskApi.change).toHaveBeenCalledTimes(1)
    expect(within(panel).queryByRole('alert')).toBeNull()
  })

  it('asks before it changes a ticket that somebody works on', async () => {
    const panel = await openTicket()
    answers([{ key: 'A-1', done: false, confirm: true }], [done('A-1')])
    fireEvent.change(within(panel).getByRole('combobox', { name: 'Status' }), { target: { value: 'Doing' } })
    expect(await screen.findByRole('dialog')).toHaveTextContent('A-1 is being worked on')
    fireEvent.click(screen.getByRole('button', { name: 'Change it anyway' }))
    await waitFor(() => expect(taskApi.change).toHaveBeenLastCalledWith('b', [expect.objectContaining({ key: 'A-1' })], ['A-1']))
  })

  it('does not call a change failed when nobody knows', async () => {
    const panel = await openTicket()
    taskApi.change.mockRejectedValueOnce(new TypeError('The line broke.'))
    fireEvent.change(within(panel).getByRole('combobox', { name: 'Status' }), { target: { value: 'Doing' } })
    expect(await within(panel).findByRole('alert')).toHaveTextContent('it may have happened or not')
    await waitFor(() => expect(within(panel).getByRole('combobox', { name: 'Status' })).toBeEnabled())
    taskApi.change.mockRejectedValueOnce(new APIError('Not allowed.', 409, { error: 'Not allowed.' }))
    fireEvent.change(within(panel).getByRole('combobox', { name: 'Status' }), { target: { value: 'Doing' } })
    await waitFor(() => expect(within(panel).getByRole('alert')).toHaveTextContent(/^Not allowed\.$/))
  })
})

describe('the text and the comments', () => {
  it('asks before a text that is not saved is lost', async () => {
    const panel = await openTicket()
    fireEvent.click(within(panel).getByRole('button', { name: 'Edit' }))
    const text = within(panel).getByRole('textbox', { name: 'Text' })
    expect(text).toHaveValue('Some *text*')
    fireEvent.change(text, { target: { value: 'New words' } })
    fireEvent.click(screen.getByRole('link', { name: 'Second' }))
    const ask = await screen.findByRole('dialog')
    expect(ask).toHaveTextContent('Leave without saving?')
    fireEvent.click(within(ask).getByRole('button', { name: 'Stay' }))
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
    expect(within(panel).getByRole('textbox', { name: 'Text' })).toHaveValue('New words')
    answers([done('A-1')])
    fireEvent.click(within(panel).getByRole('button', { name: 'Save' }))
    await waitFor(() => expect(taskApi.change).toHaveBeenCalledWith('b', [{ key: 'A-1', field: 'text', from: 'Some *text*', to: 'New words' }], []))
    await waitFor(() => expect(within(panel).queryByRole('textbox', { name: 'Text' })).toBeNull())
  })

  it('leaves it when told to', async () => {
    const panel = await openTicket()
    fireEvent.change(within(panel).getByRole('textbox', { name: 'New comment' }), { target: { value: 'Half a' } })
    fireEvent.click(screen.getByRole('link', { name: 'Second' }))
    fireEvent.click(await screen.findByRole('button', { name: 'Leave' }))
    expect(await screen.findByRole('region', { name: 'Ticket A-2' })).toBeInTheDocument()
  })

  it('comments, and shows the history', async () => {
    const panel = await openTicket()
    taskApi.comment.mockResolvedValue(undefined)
    taskApi.history.mockResolvedValue({ events: [{ at: '2026-01-02T03:04:05Z', who: 'Kim', what: 'Status', from: 'Open', to: 'Doing' }], truncated: false })
    const box = within(panel).getByRole('textbox', { name: 'New comment' })
    fireEvent.change(box, { target: { value: 'Well done' } })
    fireEvent.click(within(panel).getByRole('button', { name: 'Comment' }))
    await waitFor(() => expect(taskApi.comment).toHaveBeenCalledWith('b', 'A-1', 'Well done'))
    await waitFor(() => expect(box).toHaveValue(''))
    expect(taskApi.history).not.toHaveBeenCalled()
    fireEvent.mouseDown(within(panel).getByRole('tab', { name: 'History' }), { button: 0 })
    expect(await within(panel).findByText('Status: Open → Doing')).toBeInTheDocument()
  })

  it('leads to related tickets', async () => {
    taskApi.ticket.mockResolvedValue(detailOf(one, { epic: { key: 'A-9', title: 'The whole' }, blocks: [{ key: 'A-3', title: 'Third' }], replaced_by: [{ key: 'A-2' }] }))
    const panel = await openTicket()
    expect(within(within(panel).getByRole('region', { name: 'Epic' })).getByRole('link')).toHaveAttribute('href', expect.stringContaining('ticket=A-9'))
    expect(within(panel).getByRole('region', { name: 'Others wait for it' })).toHaveTextContent('Third')
    expect(within(panel).getByRole('region', { name: 'Replaced by' })).toHaveTextContent('A-2')
  })
})

describe('changing many', () => {
  const select = (key: string, more: object = {}) => fireEvent.click(screen.getByRole('checkbox', { name: `Select ${key}` }), more)

  it('says first how many change, then which did not, and keeps those selected', async () => {
    openPage()
    await screen.findByRole('region', { name: 'To do' })
    select('A-1')
    select('A-3', { shiftKey: true })
    const bar = screen.getByRole('toolbar')
    expect(bar).toHaveTextContent('3 selected')
    fireEvent.click(within(bar).getByRole('button', { name: 'Status' }))
    const dialog = await screen.findByRole('dialog')
    fireEvent.change(within(dialog).getByRole('combobox', { name: 'Status' }), { target: { value: 'Shut' } })
    expect(dialog).toHaveTextContent('2 tickets will change. 1 is that way already.')
    answers([done('A-1'), { key: 'A-2', done: false, conflict: { field: 'status', from: 'Open', now: 'Doing', to: 'Shut', seen: 'Doing' } }])
    fireEvent.click(within(dialog).getByRole('button', { name: 'Change 2' }))
    await waitFor(() => expect(screen.getByRole('dialog')).toHaveTextContent('1 ticket not changed'))
    expect(screen.getByRole('dialog')).toHaveTextContent('A-2 Somebody else changed it to "Doing".')
    expect(taskApi.change).toHaveBeenCalledWith('b', [
      { key: 'A-1', field: 'status', from: 'Open', to: 'Shut' }, { key: 'A-2', field: 'status', from: 'digest', to: 'Shut' },
    ])
    fireEvent.click(within(screen.getByRole('dialog')).getAllByRole('button', { name: 'Close' })[0])
    await waitFor(() => expect(screen.getByRole('toolbar')).toHaveTextContent('1 selected'))
    expect(screen.getByRole('checkbox', { name: 'Select A-2' })).toBeChecked()
  })

  it('asks once about all that somebody works on, and sends only those again', async () => {
    openPage()
    await screen.findByRole('region', { name: 'To do' })
    select('A-1')
    fireEvent.click(screen.getByRole('button', { name: 'All 3 shown' }))
    fireEvent.click(within(screen.getByRole('toolbar')).getByRole('button', { name: 'Labels' }))
    const dialog = await screen.findByRole('dialog')
    fireEvent.change(within(dialog).getByRole('combobox', { name: 'Labels' }), { target: { value: 'blue' } })
    answers([done('A-1'), { key: 'A-2', done: false, confirm: true }, done('A-3')], [done('A-2')])
    fireEvent.click(within(dialog).getByRole('button', { name: 'Change 3' }))
    fireEvent.click(await screen.findByRole('button', { name: 'Change it anyway' }))
    expect(await screen.findByText('3 tickets changed')).toBeInTheDocument()
    expect(taskApi.change).toHaveBeenLastCalledWith('b', [{ key: 'A-2', field: 'labels', add: 'blue' }], ['A-2'])
  })
})

describe('a new ticket', () => {
  it('asks for what the board takes, keeps it after a slip, and opens the ticket', async () => {
    serve([one, two], boardOf({ fields: [...boardOf().fields, field('type', 'choice', { values: ['Bug', 'Task'], new: true, required: true })] }))
    openPage()
    fireEvent.click(await screen.findByRole('button', { name: 'New ticket' }))
    let dialog = await screen.findByRole('dialog')
    expect(within(dialog).queryByLabelText('Status')).toBeNull()
    fireEvent.change(within(dialog).getByLabelText('Title'), { target: { value: 'Fresh' } })
    fireEvent.keyDown(dialog, { key: 'Escape' })
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
    fireEvent.click(screen.getByRole('button', { name: 'New ticket' }))
    dialog = await screen.findByRole('dialog')
    expect(within(dialog).getByLabelText('Title')).toHaveValue('Fresh')
    taskApi.create.mockResolvedValue({ ticket: taskOf('A-2'), lost: ['Labels'] })
    fireEvent.click(within(dialog).getByRole('button', { name: 'Create' }))
    await waitFor(() => expect(taskApi.create).toHaveBeenCalledWith('b', { title: ['Fresh'], type: ['Bug'] }))
    expect(await screen.findByRole('region', { name: 'Ticket A-2' })).toBeInTheDocument()
    expect(world.toast).toHaveBeenCalledWith(expect.objectContaining({ title: 'A-2 is created', description: 'Not taken over: Labels.' }))
  })
})
