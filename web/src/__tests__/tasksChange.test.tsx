import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { screen, fireEvent, within, waitFor, act } from '@testing-library/react'
import { createBrowserHistory } from '@tanstack/react-router'
import type { TaskOutcome } from '../api/tasks'
import { APIError } from '../api/types'
import { hasEdits, PAGE } from '../lib/workspace/edits'
import { resetWorld, snapshotOf, world } from './homeWorld'
import { boardOf, detailOf, field, onScreen, projectOf, serve, taskApi, taskOf } from './tasksWorld'
import { openPage, openPageIn } from './tasksHarness'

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

let history: ReturnType<typeof openPage>['history']
async function openTicket(key = 'A-1') {
  history = openPage(`?ticket=${key}`).history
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

  it('keeps a line open that is not written in yet, when the boards are read again', async () => {
    const panel = await openTicket()
    fireEvent.click(within(panel).getByRole('button', { name: 'Edit title' }))
    const read = taskApi.boards.mock.calls.length
    world.snapshot = snapshotOf([], { tickets_updated_at: '2026-01-02T03:04:05Z' })
    // The page draws itself anew, as it does for each message of the daemon.
    fireEvent.change(screen.getByRole('searchbox', { name: 'Filter tickets' }), { target: { value: 'F' } })
    await waitFor(() => expect(taskApi.boards.mock.calls.length).toBeGreaterThan(read))
    await act(async () => {})
    expect(within(panel).getByRole('textbox', { name: 'Title' })).toHaveValue('First')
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

  it('asks nothing after a write that could not be confirmed, and says what is there', async () => {
    const panel = await openTicket()
    answers([{ key: 'A-1', done: false, conflict, error: 'The change could not be confirmed.' }])
    fireEvent.change(within(panel).getByRole('combobox', { name: 'Status' }), { target: { value: 'Doing' } })
    expect(await within(panel).findByRole('alert')).toHaveTextContent('The change could not be confirmed. There now: "Shut".')
    expect(screen.queryByRole('button', { name: 'Keep what is there' })).toBeNull()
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

  it('loses nothing when a conflict is only closed, and asks again', async () => {
    const panel = await openTicket()
    fireEvent.click(within(panel).getByRole('button', { name: 'Edit' }))
    fireEvent.change(within(panel).getByRole('textbox', { name: 'Text' }), { target: { value: 'Long words' } })
    answers([{ key: 'A-1', done: false, conflict: { ...conflict, field: 'text', from: 'sha256:abc', now: 'Theirs' } }])
    fireEvent.click(within(panel).getByRole('button', { name: 'Save' }))
    const dialog = await screen.findByRole('dialog')
    expect(dialog).not.toHaveTextContent('sha256')
    fireEvent.keyDown(dialog, { key: 'Escape' })
    await waitFor(() => expect(within(panel).getByRole('alert')).toHaveTextContent('Not saved'))
    expect(within(panel).getByRole('textbox', { name: 'Text' })).toHaveValue('Long words')
  })

  it.each(['before', 'after', 'after coming back once'])('asks nothing about it on the board of another project, when the answer comes %s the page goes there', async (when) => {
    taskApi.projects.mockResolvedValue([projectOf('P'), projectOf('Q')])
    let answer = (_: TaskOutcome[]) => {}
    taskApi.change.mockReturnValue(new Promise<TaskOutcome[]>((resolve) => { answer = resolve }))
    openPage('?project=P&ticket=A-1')
    const panel = await screen.findByRole('region', { name: 'Ticket A-1' })
    await within(panel).findByLabelText('Status')
    fireEvent.change(within(panel).getByLabelText('Status'), { target: { value: 'Doing' } })
    const leave = () => fireEvent.change(screen.getByRole('combobox', { name: 'Project', hidden: true }), { target: { value: 'Q' } })
    const isThere = () => waitFor(() => expect(taskApi.boards).toHaveBeenCalledWith('Q'))
    if (when !== 'before') {
      leave()
      await isThere()
    }
    if (when === 'after coming back once') {
      const before = taskApi.boards.mock.calls.length
      fireEvent.change(screen.getByRole('combobox', { name: 'Project' }), { target: { value: 'P' } })
      await waitFor(() => expect(taskApi.boards.mock.calls.length).toBeGreaterThan(before))
    }
    await act(async () => answer([{ key: 'A-1', done: false, conflict }]))
    if (when === 'before') {
      expect(await screen.findByText('Somebody else changed this')).toBeInTheDocument()
      leave()
      await isThere()
    }
    await waitFor(() => expect(screen.queryByText('Somebody else changed this')).toBeNull())
    expect(taskApi.change).toHaveBeenCalledTimes(1)
  })

  it('asks one question after the other when two fields meet a conflict', async () => {
    const panel = await openTicket()
    const labelConflict = { field: 'status', from: 'Open', now: 'One', to: 'Doing', seen: 'x' }
    answers([{ key: 'A-1', done: false, conflict: { ...labelConflict, now: 'One' } }], [{ key: 'A-1', done: false, conflict: { ...labelConflict, field: 'title', now: 'Two' } }])
    fireEvent.change(within(panel).getByRole('combobox', { name: 'Status' }), { target: { value: 'Doing' } })
    fireEvent.click(within(panel).getByRole('button', { name: 'Edit title' }))
    const input = within(panel).getByRole('textbox', { name: 'Title' })
    fireEvent.change(input, { target: { value: 'Mine' } })
    fireEvent.keyDown(input, { key: 'Enter' })
    await waitFor(() => expect(taskApi.change).toHaveBeenCalledTimes(2))
    expect(await screen.findByText('One')).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Keep what is there' }))
    expect(await screen.findByText('Two')).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Keep what is there' }))
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
    await waitFor(() => expect(within(panel).getByRole('combobox', { name: 'Status' })).toBeEnabled())
  })

  it('begins with the exact title, and keeps one that was not saved for later', async () => {
    taskApi.ticket.mockImplementation((_b: string, key: string) => Promise.resolve(detailOf(key === 'A-1' ? { ...one, seen: { title: 'digest' } } : two, { exact: key === 'A-1' ? { title: 'First  \u26a0\ufe0f' } : undefined })))
    const panel = await openTicket()
    fireEvent.click(within(panel).getByRole('button', { name: 'Edit title' }))
    const input = within(panel).getByRole('textbox', { name: 'Title' })
    expect(input).toHaveValue('First  \u26a0\ufe0f')
    fireEvent.change(input, { target: { value: 'Better' } })
    answers([{ key: 'A-1', done: false, error: 'No.' }])
    fireEvent.blur(input)
    expect(await within(panel).findByRole('alert')).toHaveTextContent('No. Press Enter to try again')
    // It is not sent again by leaving the field.
    fireEvent.blur(input)
    fireEvent.click(screen.getByRole('link', { name: 'Second' }))
    await screen.findByRole('region', { name: 'Ticket A-2' })
    fireEvent.click(screen.getByRole('link', { name: 'First' }))
    const back = await within(await screen.findByRole('region', { name: 'Ticket A-1' })).findByRole('textbox', { name: 'Title' })
    expect(back).toHaveValue('Better')
    expect(taskApi.change).toHaveBeenCalledTimes(1)
    answers([done('A-1')])
    fireEvent.keyDown(back, { key: 'Enter' })
    await waitFor(() => expect(taskApi.change).toHaveBeenLastCalledWith('b', [{ key: 'A-1', field: 'title', from: 'digest', to: 'Better' }], []))
    await waitFor(() => expect(screen.queryByRole('textbox', { name: 'Title' })).toBeNull())
  })

  it('takes an answer that is not from the daemon for an open end', async () => {
    const panel = await openTicket()
    for (const [body, isOpen] of [[{}, true], [{ error: 'upstream timeout' }, true], [{ error: 'Too slow.', reason: 'timeout' }, false]] as const) {
      taskApi.change.mockRejectedValueOnce(new APIError('HTTP 504', 504, body))
      await waitFor(() => expect(within(panel).getByRole('combobox', { name: 'Status' })).toBeEnabled())
      fireEvent.change(within(panel).getByRole('combobox', { name: 'Status' }), { target: { value: 'Doing' } })
      await waitFor(() => expect(Boolean(within(panel).queryByRole('alert')?.textContent?.includes('it may have happened or not'))).toBe(isOpen))
    }
    await waitFor(() => expect(within(panel).getByRole('alert')).toHaveTextContent(/^HTTP 504$/))
  })

  it('removes the very label that was shown', async () => {
    serve([{ ...one, labels: ['stop'], names: { labels: { stop: 'stop\ufe0f' } } }, two])
    const panel = await openTicket()
    answers([done('A-1')])
    fireEvent.click(within(panel).getByRole('button', { name: 'Remove stop from labels' }))
    await waitFor(() => expect(taskApi.change).toHaveBeenLastCalledWith('b', [{ key: 'A-1', field: 'labels', remove: 'stop\ufe0f' }], []))
  })

  it('shows a title that is still being saved as such when the ticket is opened again', async () => {
    const panel = await openTicket()
    fireEvent.click(within(panel).getByRole('button', { name: 'Edit title' }))
    const input = within(panel).getByRole('textbox', { name: 'Title' })
    fireEvent.change(input, { target: { value: 'Better' } })
    let arrive = (_: TaskOutcome[]) => {}
    taskApi.change.mockReturnValueOnce(new Promise<TaskOutcome[]>((resolve) => (arrive = resolve)))
    fireEvent.blur(input)
    fireEvent.click(screen.getByRole('link', { name: 'Second' }))
    await screen.findByRole('region', { name: 'Ticket A-2' })
    fireEvent.click(screen.getByRole('link', { name: 'First' }))
    const again = await within(await screen.findByRole('region', { name: 'Ticket A-1' })).findByRole('textbox', { name: 'Title' })
    expect(again).toHaveValue('Better')
    expect(again).toHaveAttribute('readonly')
    fireEvent.keyDown(again, { key: 'Enter' })
    fireEvent.keyDown(again, { key: 'Escape' })
    expect(taskApi.change).toHaveBeenCalledTimes(1)
    await act(async () => arrive([{ key: 'A-1', done: false, error: 'No.' }]))
    expect(await screen.findByRole('alert')).toHaveTextContent('No. Press Enter')
    expect(screen.getByRole('textbox', { name: 'Title' })).not.toHaveAttribute('readonly')
  })

  it('keeps no line that was only looked at', async () => {
    const panel = await openTicket()
    fireEvent.click(within(panel).getByRole('button', { name: 'Edit title' }))
    fireEvent.click(screen.getByRole('link', { name: 'Second' }))
    await screen.findByRole('region', { name: 'Ticket A-2' })
    fireEvent.click(screen.getByRole('link', { name: 'First' }))
    expect(await within(await screen.findByRole('region', { name: 'Ticket A-1' })).findByRole('heading', { name: 'First' })).toBeInTheDocument()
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

  it('has the window know of it, which closes tabs and panes', async () => {
    const panel = await openTicket()
    const box = within(panel).getByRole('textbox', { name: 'New comment' })
    fireEvent.change(box, { target: { value: 'Half a' } })
    expect(hasEdits(PAGE)).toBe(true)
    fireEvent.change(box, { target: { value: '' } })
    expect(hasEdits(PAGE)).toBe(false)
  })

  it('has the window know of a line that was not saved, and of a new ticket that is not made', async () => {
    const panel = await openTicket()
    fireEvent.click(within(panel).getByRole('button', { name: 'Edit title' }))
    expect(hasEdits(PAGE)).toBe(false)
    const title = within(panel).getByRole('textbox', { name: 'Title' })
    fireEvent.change(title, { target: { value: 'Better' } })
    expect(hasEdits(PAGE)).toBe(true)
    answers([{ key: 'A-1', done: false, error: 'No answer.' }])
    fireEvent.keyDown(title, { key: 'Enter' })
    expect(await within(panel).findByText(/No answer/)).toBeInTheDocument()
    expect(hasEdits(PAGE)).toBe(true)
    fireEvent.keyDown(within(panel).getByRole('textbox', { name: 'Title' }), { key: 'Escape' })
    expect(hasEdits(PAGE)).toBe(false)

    fireEvent.click(screen.getByRole('button', { name: 'New ticket' }))
    fireEvent.change(within(await screen.findByRole('dialog')).getByLabelText('Title'), { target: { value: 'Half a' } })
    expect(hasEdits(PAGE)).toBe(true)
    fireEvent.click(screen.getByRole('button', { name: 'Cancel' }))
    expect(hasEdits(PAGE)).toBe(false)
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

  it('sends a comment once, and shows no other ticket when its answer comes late', async () => {
    const panel = await openTicket()
    taskApi.history.mockResolvedValue({ events: [], truncated: false })
    let arrive = () => {}
    taskApi.comment.mockReturnValue(new Promise<void>((resolve) => (arrive = resolve)))
    const tab = (name: RegExp) => fireEvent.mouseDown(within(panel).getByRole('tab', { name }), { button: 0 })
    fireEvent.change(within(panel).getByRole('textbox', { name: 'New comment' }), { target: { value: 'Once' } })
    fireEvent.click(within(panel).getByRole('button', { name: 'Comment' }))
    tab(/History/)
    tab(/Comments/)
    expect(within(panel).getByRole('button', { name: 'Sending…' })).toBeDisabled()
    expect(within(panel).getByRole('textbox', { name: 'New comment' })).toHaveAttribute('readonly')
    fireEvent.click(screen.getByRole('link', { name: 'Second' }))
    fireEvent.click(await screen.findByRole('button', { name: 'Leave' }))
    const other = await screen.findByRole('region', { name: 'Ticket A-2' })
    fireEvent.click(await within(other).findByRole('button', { name: 'Edit' }))
    fireEvent.change(within(other).getByRole('textbox', { name: 'Text' }), { target: { value: 'Of the second' } })
    await act(async () => arrive())
    expect(within(other).getByRole('textbox', { name: 'Text' })).toHaveValue('Of the second')
    expect(within(other).getByRole('heading', { name: 'Second' })).toBeInTheDocument()
    expect(taskApi.comment).toHaveBeenCalledTimes(1)
  })

  it('leads to a ticket of another board by its address', async () => {
    taskApi.ticket.mockResolvedValue(detailOf(one, { blocks: [{ key: 'Z-9', title: 'Far', url: 'https://x.example/Z-9', away: true }] }))
    const panel = await openTicket()
    expect(within(panel).getByRole('link', { name: /Far/ })).toHaveAttribute('href', 'https://x.example/Z-9')
  })

  it('leads to related tickets', async () => {
    taskApi.ticket.mockResolvedValue(detailOf(one, { epic: { key: 'A-9', title: 'The whole' }, blocks: [{ key: 'A-3', title: 'Third' }], replaced_by: [{ key: 'A-2' }] }))
    const panel = await openTicket()
    expect(within(within(panel).getByRole('navigation', { name: 'Part of' })).getByRole('link')).toHaveAttribute('href', expect.stringContaining('ticket=A-9'))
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
    expect(dialog).toHaveTextContent('2 tickets will be tried. 1 is that way already. Those that cannot go there are named afterwards.')
    answers([done('A-1'), { key: 'A-2', done: false, conflict: { field: 'status', from: 'Open', now: 'Doing', to: 'Shut', seen: 'Doing' } }])
    fireEvent.click(within(dialog).getByRole('button', { name: 'Change 2' }))
    await waitFor(() => expect(screen.getByRole('dialog')).toHaveTextContent('1 of 2 tickets changed'))
    expect(screen.getByRole('dialog')).toHaveTextContent('A-2 Somebody else changed it to "Doing".')
    expect(taskApi.change).toHaveBeenCalledWith('b', [
      { key: 'A-1', field: 'status', from: 'Open', to: 'Shut' }, { key: 'A-2', field: 'status', from: 'digest', to: 'Shut' },
    ])
    fireEvent.click(within(screen.getByRole('dialog')).getAllByRole('button', { name: 'Close' })[0])
    await waitFor(() => expect(screen.getByRole('toolbar')).toHaveTextContent('1 selected'))
    expect(screen.getByRole('checkbox', { name: 'Select A-2' })).toBeChecked()
  })

  it('names first those that the list knows to be unable, and leaves them out', async () => {
    serve([{ ...one, can_go: ['Shut'] }, { ...two, can_go: ['Doing'] }])
    openPage()
    await screen.findByRole('region', { name: 'To do' })
    select('A-1')
    select('A-2')
    fireEvent.click(within(screen.getByRole('toolbar')).getByRole('button', { name: 'Status' }))
    const dialog = await screen.findByRole('dialog')
    fireEvent.change(within(dialog).getByRole('combobox', { name: 'Status' }), { target: { value: 'Shut' } })
    expect(dialog).toHaveTextContent('1 ticket will change. 1 ticket cannot go there: A-2.')
    answers([done('A-1')])
    fireEvent.click(within(dialog).getByRole('button', { name: 'Change 1' }))
    await waitFor(() => expect(taskApi.change).toHaveBeenCalledWith('b', [expect.objectContaining({ key: 'A-1' })]))
    await waitFor(() => expect(screen.getByRole('dialog')).toHaveTextContent('1 of 2 tickets changed'))
    expect(screen.getByRole('dialog')).toHaveTextContent('1 cannot go there. These are still selected:A-2 It cannot go to Shut.')
  })

  it('says of each that nobody knows when the answer is lost', async () => {
    openPage()
    await screen.findByRole('region', { name: 'To do' })
    select('A-1')
    select('A-2')
    fireEvent.click(within(screen.getByRole('toolbar')).getByRole('button', { name: 'Labels' }))
    const dialog = await screen.findByRole('dialog')
    fireEvent.change(within(dialog).getByRole('combobox', { name: 'Labels' }), { target: { value: 'blue' } })
    taskApi.change.mockRejectedValueOnce(new TypeError('The line broke.'))
    fireEvent.click(within(dialog).getByRole('button', { name: 'Change 2' }))
    await waitFor(() => expect(screen.getByRole('dialog')).toHaveTextContent('0 of 2 tickets confirmed changed2 may have changed.'))
    expect(screen.getByRole('dialog')).toHaveTextContent(/A-2 The line broke\. No answer came, so it may have happened or not/)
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
  it('keeps the words when nobody knows what the source took', async () => {
    openPage()
    fireEvent.click(await screen.findByRole('button', { name: 'New ticket' }))
    let dialog = await screen.findByRole('dialog')
    fireEvent.change(within(dialog).getByLabelText('Title'), { target: { value: 'Fresh' } })
    let arrive = (_: unknown) => {}
    taskApi.create.mockReturnValue(new Promise((resolve) => (arrive = resolve)))
    fireEvent.click(within(dialog).getByRole('button', { name: 'Create' }))
    await waitFor(() => expect(within(dialog).getByLabelText('Title')).toBeDisabled())
    await act(async () => arrive({ ticket: taskOf('A-2'), lost: [], unread: true }))
    expect(world.toast).toHaveBeenCalledWith(expect.objectContaining({ description: expect.stringContaining('could not be read back') }))
    fireEvent.click(await screen.findByRole('button', { name: 'New ticket' }))
    dialog = await screen.findByRole('dialog')
    expect(within(dialog).getByLabelText('Title')).toHaveValue('Fresh')
  })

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

describe('a new ticket that left the board', () => {
  it('is said to be created elsewhere, is not opened, and stays in the form', async () => {
    serve([one, two])
    openPage()
    fireEvent.click(await screen.findByRole('button', { name: 'New ticket' }))
    fireEvent.change(within(await screen.findByRole('dialog')).getByLabelText('Title'), { target: { value: 'Fresh' } })
    taskApi.create.mockResolvedValue({ ticket: taskOf(''), lost: [], unread: true })
    fireEvent.click(screen.getByRole('button', { name: 'Create' }))
    await waitFor(() => expect(world.toast).toHaveBeenCalledWith(expect.objectContaining({ title: 'The ticket is created, but it is not on this board.', description: 'What you wrote is still in the form for a new ticket.' })))
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
    expect(screen.queryByRole('region', { name: /^Ticket/ })).toBeNull()
    expect(taskApi.ticket).not.toHaveBeenCalled()
    fireEvent.click(screen.getByRole('button', { name: 'New ticket' }))
    expect(within(await screen.findByRole('dialog')).getByLabelText('Title')).toHaveValue('Fresh')
  })
})

describe('leaving Tasks', () => {
  const typeTitle = (panel: HTMLElement) => {
    fireEvent.click(within(panel).getByRole('button', { name: 'Edit title' }))
    fireEvent.change(within(panel).getByRole('textbox', { name: 'Title' }), { target: { value: 'Better' } })
  }
  const leave = () => act(() => history.push('/elsewhere'))
  const isGone = () => waitFor(() => expect(screen.queryByRole('region', { name: /^Ticket/ })).toBeNull())

  it('saves the line that is being written, and asks nothing', async () => {
    const panel = await openTicket()
    typeTitle(panel)
    answers([done('A-1')])
    leave()
    await isGone()
    expect(taskApi.change).toHaveBeenCalledTimes(1)
    expect(screen.queryByRole('dialog')).toBeNull()
  })

  it('stays for the answer, and asks where the line was refused', async () => {
    const panel = await openTicket()
    typeTitle(panel)
    let arrive: (outcomes: TaskOutcome[]) => void = () => {}
    taskApi.change.mockReturnValueOnce(new Promise((resolve) => (arrive = resolve)))
    leave()
    await waitFor(() => expect(taskApi.change).toHaveBeenCalledTimes(1))
    expect(panel).toBeInTheDocument()
    // What a shortcut opened now would go with the page.
    fireEvent.keyDown(document.body, { key: 'c' })
    expect(screen.queryByRole('dialog')).toBeNull()
    await act(async () => arrive([{ key: 'A-1', done: false, error: 'Too long.' }]))
    expect(await screen.findByRole('dialog')).toHaveTextContent('Leave without saving?')
    fireEvent.click(screen.getByRole('button', { name: 'Stay' }))
    expect(await within(panel).findByText(/Too long/)).toBeInTheDocument()
    leave()
    fireEvent.click(await screen.findByRole('button', { name: 'Leave' }))
    await isGone()
    expect(taskApi.change).toHaveBeenCalledTimes(1)
  })

  it('still asks whether a ticket that somebody works on is changed', async () => {
    const panel = await openTicket()
    typeTitle(panel)
    answers([{ key: 'A-1', done: false, confirm: true }], [done('A-1')])
    leave()
    fireEvent.click(await screen.findByRole('button', { name: 'Change it anyway' }))
    await isGone()
    expect(taskApi.change).toHaveBeenCalledTimes(2)
  })

  it('keeps the address and the page together when a question comes up during Back', async () => {
    // Only the history of a browser asks before Back.
    const start = window.location.href
    window.history.pushState(null, '', '/elsewhere')
    const browser = createBrowserHistory()
    browser.push('/tasks?board=b&ticket=A-1')
    browser.flush()
    openPageIn(browser)
    const again = await screen.findByRole('region', { name: 'Ticket A-1' })
    await within(again).findByRole('combobox', { name: 'Status' })
    typeTitle(again)
    answers([{ key: 'A-1', done: false, confirm: true }])
    act(() => window.history.back())
    fireEvent.click(await screen.findByRole('button', { name: 'Leave it as it is' }))
    fireEvent.click(await screen.findByRole('button', { name: 'Stay' }))
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
    expect(again).toBeInTheDocument()
    await act(() => new Promise((resolve) => setTimeout(resolve, 200)))
    expect(window.location.pathname).toBe('/tasks')
    browser.destroy()
    window.history.pushState(null, '', start)
  })

  it('goes on by itself once the slow save came through after all', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true })
    try {
      const panel = await openTicket()
      typeTitle(panel)
      let arrive: (outcomes: TaskOutcome[]) => void = () => {}
      taskApi.change.mockReturnValueOnce(new Promise((resolve) => (arrive = resolve)))
      leave()
      await act(() => vi.advanceTimersByTimeAsync(11_000))
      expect(await screen.findByRole('dialog')).toHaveTextContent('Leave without saving?')
      await act(async () => arrive([done('A-1')]))
      await isGone()
      expect(screen.queryByRole('dialog')).toBeNull()
    } finally {
      vi.useRealTimers()
    }
  })

  it('says so when a question comes too late to be answered', async () => {
    const panel = await openTicket()
    let arrive: (outcomes: TaskOutcome[]) => void = () => {}
    taskApi.change.mockReturnValueOnce(new Promise((resolve) => (arrive = resolve)))
    fireEvent.change(within(panel).getByRole('combobox', { name: 'Status' }), { target: { value: 'Doing' } })
    leave()
    await isGone()
    await act(async () => arrive([{ key: 'A-1', done: false, confirm: true }]))
    await waitFor(() => expect(world.toast).toHaveBeenCalledWith(expect.objectContaining({ title: 'A-1 was not changed', description: 'Not changed: it is being worked on.' })))
  })

  it('asks for a new ticket that is begun while a line is saved', async () => {
    const panel = await openTicket()
    typeTitle(panel)
    let arrive: (outcomes: TaskOutcome[]) => void = () => {}
    taskApi.change.mockReturnValueOnce(new Promise((resolve) => (arrive = resolve)))
    leave()
    await waitFor(() => expect(taskApi.change).toHaveBeenCalledTimes(1))
    fireEvent.click(screen.getByRole('button', { name: 'New ticket' }))
    fireEvent.change(within(await screen.findByRole('dialog')).getByLabelText('Title'), { target: { value: 'Half a' } })
    fireEvent.keyDown(screen.getByRole('dialog'), { key: 'Escape' })
    await act(async () => arrive([done('A-1')]))
    expect(await screen.findByRole('button', { name: 'Leave' })).toBeInTheDocument()
  })

  it('asks once for a line and a comment together', async () => {
    const panel = await openTicket()
    typeTitle(panel)
    answers([{ key: 'A-1', done: false, error: 'Too long.' }])
    fireEvent.keyDown(within(panel).getByRole('textbox', { name: 'Title' }), { key: 'Enter' })
    await within(panel).findByText(/Too long/)
    fireEvent.change(within(panel).getByRole('textbox', { name: 'New comment' }), { target: { value: 'Half a' } })
    leave()
    fireEvent.click(await screen.findByRole('button', { name: 'Leave' }))
    await isGone()
    expect(screen.queryByRole('dialog')).toBeNull()
  })

  it('keeps a new ticket that is not made for its own board', async () => {
    const other = boardOf({ id: 'c', name: 'Other' })
    taskApi.boards.mockResolvedValue({ source: { id: 's', name: 'A source', none: '' }, boards: [boardOf(), other] })
    const title = async () => {
      fireEvent.click(await screen.findByRole('button', { name: 'New ticket' }))
      return within(await screen.findByRole('dialog')).getByLabelText('Title')
    }
    history = openPage('?board=b').history
    fireEvent.change(await title(), { target: { value: 'Half a' } })
    // Cancel would drop it. This is a slip.
    fireEvent.keyDown(screen.getByRole('dialog'), { key: 'Escape' })
    act(() => history.push('/tasks?board=c'))
    await waitFor(() => expect(taskApi.list).toHaveBeenLastCalledWith(expect.objectContaining({ board: 'c' }), expect.anything()))
    expect(await title()).toHaveValue('')
    fireEvent.click(screen.getByRole('button', { name: 'Cancel' }))
    act(() => history.push('/tasks?board=b'))
    await waitFor(() => expect(taskApi.list).toHaveBeenLastCalledWith(expect.objectContaining({ board: 'b' }), expect.anything()))
    expect(await title()).toHaveValue('Half a')
  })
})

describe('leaving the page while a title is on its way', () => {
  async function leave() {
    const history = openPage('?ticket=A-1').history
    const panel = await screen.findByRole('region', { name: 'Ticket A-1' })
    fireEvent.click(await within(panel).findByRole('button', { name: 'Edit title' }))
    const input = within(panel).getByRole('textbox', { name: 'Title' })
    fireEvent.change(input, { target: { value: 'Better' } })
    fireEvent.blur(input)
    act(() => history.push('/elsewhere'))
    return history
  }

  it('waits for the question and its answer, and then goes on', async () => {
    answers([{ key: 'A-1', done: false, confirm: true }], [done('A-1')])
    const history = await leave()
    const goOn = await screen.findByRole('button', { name: 'Change it anyway' })
    expect(document.querySelector('[data-task-panel]')!.closest('[inert]')).not.toBeNull()
    expect(goOn.closest('[inert]')).toBeNull()
    fireEvent.click(goOn)
    await waitFor(() => expect(history.location.pathname).toBe('/elsewhere'))
    expect(taskApi.change).toHaveBeenCalledTimes(2)
  })

  it('asks before a title that was not saved is lost', async () => {
    answers([{ key: 'A-1', done: false, error: 'No.' }])
    const history = await leave()
    fireEvent.click(await screen.findByRole('button', { name: 'Stay' }))
    expect(history.location.pathname).toBe('/tasks')
    expect(await screen.findByRole('textbox', { name: 'Title' })).toHaveValue('Better')
    expect(document.querySelector('[inert]')).toBeNull()
  })

  it('keeps a typed filter for Back while another title is not saved', async () => {
    answers([{ key: 'A-1', done: false, error: 'No.' }])
    window.history.replaceState(null, '', '/tasks?ticket=A-1')
    const history = createBrowserHistory()
    openPageIn(history)
    const panel = await screen.findByRole('region', { name: 'Ticket A-1' })
    fireEvent.click(await within(panel).findByRole('button', { name: 'Edit title' }))
    const input = within(panel).getByRole('textbox', { name: 'Title' })
    fireEvent.change(input, { target: { value: 'Better' } })
    fireEvent.keyDown(input, { key: 'Enter' })
    await within(panel).findByRole('alert')
    fireEvent.click(within(panel).getByRole('button', { name: 'Close the ticket' }))
    await waitFor(() => expect(window.location.search).not.toContain('ticket'))
    fireEvent.change(screen.getByRole('searchbox', { name: 'Filter tickets' }), { target: { value: 'second' } })
    const row = document.querySelector<HTMLElement>('[data-row="A-2"]')!
    act(() => row.focus())
    fireEvent.keyDown(row, { key: 'e' })
    await waitFor(() => expect(window.location.search).toContain('ticket=A-2'))
    act(() => window.history.back())
    await waitFor(() => expect(window.location.search).not.toContain('ticket'))
    expect(window.location.search).toContain('filter=second')
    history.destroy()
  })
})

describe('the focus while a change is saved', () => {
  /** A change that is on its way until it is let go. */
  const held = () => {
    let let_go = (_: TaskOutcome[]) => {}
    taskApi.change.mockReturnValueOnce(new Promise<TaskOutcome[]>((resolve) => (let_go = resolve)))
    return () => act(async () => let_go([done('A-1')]))
  }

  it('stays in the field that adds an entry, and on a choice', async () => {
    const panel = await openTicket()
    const finish = held()
    const input = within(panel).getByRole('combobox', { name: 'Add to labels' })
    input.focus()
    fireEvent.change(input, { target: { value: 'blue' } })
    fireEvent.keyDown(input, { key: 'Enter' })
    await waitFor(() => expect(input).toHaveAttribute('readonly'))
    // A disabled one would give the focus to the page, where letters are shortcuts.
    expect(input).toBeEnabled()
    expect(input).toHaveFocus()
    await finish()
    const end = held()
    const status = within(panel).getByRole('combobox', { name: 'Status' })
    status.focus()
    fireEvent.change(status, { target: { value: 'Doing' } })
    expect(status).toHaveAttribute('aria-disabled', 'true')
    expect(status).toBeEnabled()
    await end()
  })

  it('goes to the edit button after a title was saved with Enter', async () => {
    const panel = await openTicket()
    answers([done('A-1')])
    fireEvent.click(within(panel).getByRole('button', { name: 'Edit title' }))
    const input = within(panel).getByRole('textbox', { name: 'Title' })
    fireEvent.change(input, { target: { value: 'Better' } })
    fireEvent.keyDown(input, { key: 'Enter' })
    await waitFor(() => expect(within(panel).getByRole('button', { name: 'Edit title' })).toHaveFocus())
  })
})

describe('a line that was only opened', () => {
  it.each(['leaving the field', 'closing the ticket'])('writes nothing over another person\'s change, by %s', async (how) => {
    const panel = await openTicket()
    fireEvent.click(within(panel).getByRole('button', { name: 'Edit title' }))
    taskApi.ticket.mockImplementation(() => Promise.resolve(detailOf({ ...one, title: 'Theirs' })))
    world.snapshot = snapshotOf([], { tickets_updated_at: '2026-01-02T03:04:05Z' })
    const read = taskApi.ticket.mock.calls.length
    fireEvent.change(screen.getByRole('searchbox', { name: 'Filter tickets' }), { target: { value: 'F' } })
    await waitFor(() => expect(taskApi.ticket.mock.calls.length).toBeGreaterThan(read))
    await act(async () => {})
    if (how === 'leaving the field') fireEvent.blur(within(panel).getByRole('textbox', { name: 'Title' }))
    else fireEvent.click(within(panel).getByRole('button', { name: 'Close the ticket' }))
    await act(async () => {})
    if (how === 'closing the ticket') {
      // Nothing was typed, so no line is kept for it.
      fireEvent.click(screen.getByRole('link', { name: 'First' }))
      expect(await screen.findByRole('heading', { name: 'Theirs' })).toBeInTheDocument()
    }
    expect(taskApi.change).not.toHaveBeenCalled()
    expect(screen.queryByRole('dialog')).toBeNull()
  })
})

describe('a status chosen with the keys', () => {
  it('is written on Enter or on leaving, not with each arrow, and Escape takes it back', async () => {
    const panel = await openTicket()
    const status = within(panel).getByRole('combobox', { name: 'Status' })
    const arrow = () => {
      fireEvent.keyDown(status, { key: 'ArrowDown' })
      fireEvent.change(status, { target: { value: 'Doing' } })
    }
    arrow()
    // The hint is said once as it appears, and belongs to the field.
    expect(status).toHaveAccessibleDescription('Press Enter to save, or Escape to leave it.')
    expect(within(panel).getByText('Press Enter to save, or Escape to leave it.')).toHaveAttribute('aria-live', 'polite')
    expect(status).toHaveValue('Doing')
    expect(taskApi.change).not.toHaveBeenCalled()
    fireEvent.keyDown(status, { key: 'Escape' })
    expect(status).toHaveValue('Open')
    expect(within(panel).getByRole('combobox', { name: 'Status' })).toBeInTheDocument()
    answers([done('A-1')], [done('A-1')])
    arrow()
    fireEvent.keyDown(status, { key: 'Enter' })
    await waitFor(() => expect(taskApi.change).toHaveBeenCalledTimes(1))
    await act(async () => {})
    arrow()
    expect(taskApi.change).toHaveBeenCalledTimes(1)
    fireEvent.blur(status)
    await waitFor(() => expect(taskApi.change).toHaveBeenCalledTimes(2))
  })
})
