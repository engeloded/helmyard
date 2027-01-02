import { useState } from 'react'
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { screen, fireEvent, within, waitFor } from '@testing-library/react'
import type { About } from '../api/types'
import { SessionTicket } from '../components/tasks/SessionTicket'
import { make, resetWorld, snapshotOf, world } from './homeWorld'
import { renderInRouter } from './renderInRouter'
import { boardOf, boardsOf, detailOf, field, listOf, onScreen, serve, taskApi, taskOf } from './tasksWorld'
import { openPage } from './tasksHarness'
import type { LiveSession } from '../api/types'

vi.mock('../api/tasks', async () => (await import('./tasksWorld')).taskClient)
vi.mock('../api/client', async () => (await import('./tasksWorld')).taskClient)
vi.mock('../routes/shellContext', async () => {
  const { world } = await import('./homeWorld')
  return { useShell: () => ({ snapshot: world.snapshot, healthz: world.healthz, toast: world.toast }) }
})

const top = taskOf('T-1', { title: 'Whole', is_epic: true })
const middle = taskOf('T-2', { title: 'Double refunds', parent: 'T-1', session_ids: ['s1'] })
const low = taskOf('T-3', { title: 'Refund twice', parent: 'T-2', created: '2026-03-01T10:00:00Z', updated: '2026-03-04' })

beforeEach(() => {
  resetWorld()
  Object.values(taskApi).forEach((call) => call.mockReset())
  const live: LiveSession[] = [
    { ...make({ id: 's1', label: 'worker', ticket_key: 'T-2' }), board_project: 'P' }, { ...make({ id: 's2', label: 'free one' }), board_project: 'P' }, { ...make({ id: 's3', label: 'a helper' }), board_project: 'P', helper_of: 's2' },
    { ...make({ id: 's4', label: 'of another project' }), board_project: 'Q' }, make({ id: 's5', label: 'of none' }),
  ]
  world.snapshot = snapshotOf(live)
  onScreen(true)
  serve([top, middle, low])
  taskApi.link.mockResolvedValue({})
})
afterEach(() => vi.unstubAllGlobals())

describe('the sessions of a ticket', () => {
  it('links one that has none, and unlinks', async () => {
    openPage('?ticket=T-2')
    const sessions = await screen.findByRole('region', { name: 'Sessions' })
    const choice = within(sessions).getByRole('combobox', { name: 'Link a session' })
    expect(within(choice).getAllByRole('option').map((one) => one.textContent)).toEqual(['Link a session…', 'free one'])
    fireEvent.change(choice, { target: { value: 's2' } })
    await waitFor(() => expect(taskApi.link).toHaveBeenCalledWith('s2', { project: 'P', board: 'b', origin: 'seen', key: 'T-2' }))
    taskApi.link.mockRejectedValue(new Error('It works elsewhere.'))
    await waitFor(() => expect(within(sessions).getByRole('button', { name: 'Unlink worker' })).toBeEnabled())
    fireEvent.click(within(sessions).getByRole('button', { name: 'Unlink worker' }))
    expect(await within(sessions).findByRole('alert')).toHaveTextContent('It works elsewhere.')
    expect(taskApi.link).toHaveBeenLastCalledWith('s1', null)
  })

  it('links none while the arrow keys go through the list', async () => {
    openPage('?ticket=T-3')
    const choice = await screen.findByRole('combobox', { name: 'Link a session' })
    const arrow = () => {
      fireEvent.keyDown(choice, { key: 'ArrowDown' })
      fireEvent.change(choice, { target: { value: 's2' } })
    }
    arrow()
    expect(choice).toHaveAccessibleDescription('Press Enter to save, or Escape to leave it.')
    fireEvent.keyDown(choice, { key: 'Escape' })
    expect(choice).toHaveValue('')
    expect(taskApi.link).not.toHaveBeenCalled()
    arrow()
    fireEvent.keyDown(choice, { key: 'Enter' })
    await waitFor(() => expect(taskApi.link).toHaveBeenCalledWith('s2', { project: 'P', board: 'b', origin: 'seen', key: 'T-3' }))
  })

  it('offers no session of another server, whose tickets are not these', async () => {
    world.snapshot = snapshotOf([{ ...make({ id: 's2', label: 'free one' }), board_project: 'P' }, { ...make({ id: 'abcdef~s9', label: 'far one' }), board_project: 'P' }])
    openPage('?ticket=T-3')
    const choice = await screen.findByRole('combobox', { name: 'Link a session' })
    expect(within(choice).getAllByRole('option').map((one) => one.textContent)).toEqual(['Link a session…', 'free one'])
  })

  it('shows the way up, and the dates', async () => {
    openPage('?ticket=T-3')
    const way = await screen.findByRole('navigation', { name: 'Part of' })
    expect(within(way).getAllByRole('link').map((one) => one.textContent)).toEqual([expect.stringContaining('Whole'), expect.stringContaining('Double refunds')])
    expect(screen.getByText('Created 2026-03-01, changed 2026-03-04')).toBeInTheDocument()
  })

  it('has no link to what may be on another board, and shows the notes beside related keys', async () => {
    taskApi.ticket.mockResolvedValue(detailOf({ ...low, parent: 'X-7' }, { related: [{ key: 'T-2', title: 'Double refunds', entry: 'T-2 (the same cause)' }] }))
    openPage('?ticket=T-3')
    const way = await screen.findByRole('navigation', { name: 'Part of' })
    expect(way).toHaveTextContent('X-7')
    expect(within(way).queryByRole('link')).toBeNull()
    expect(screen.getByRole('region', { name: 'Related' })).toHaveTextContent('(the same cause)')
  })
})

describe('the ticket of a session', () => {
  const onLinked = vi.fn()
  const session = make({ id: 's2', label: 'Stop double refunds' })
  const show = (ticket?: About['ticket']) => renderInRouter(() => <SessionTicket session={session} project="P" ticket={ticket} stamp="1" onLinked={onLinked} />)
  beforeEach(() => onLinked.mockReset())

  it('leads to the ticket, changes its status and lets go of it', async () => {
    taskApi.change.mockResolvedValue([{ key: 'T-2', done: true }])
    show({ key: 'T-2', title: 'Double refunds', project: 'P', board: 'b' })
    expect(await screen.findByRole('link', { name: 'Double refunds' })).toHaveAttribute('href', expect.stringContaining('ticket=T-2'))
    fireEvent.change(await screen.findByRole('combobox', { name: 'Status' }), { target: { value: 'Doing' } })
    await waitFor(() => expect(taskApi.change).toHaveBeenCalledWith('b', [{ key: 'T-2', field: 'status', from: 'Open', to: 'Doing' }], []))
    fireEvent.click(screen.getByRole('button', { name: 'Unlink' }))
    await waitFor(() => expect(onLinked).toHaveBeenCalled())
    expect(taskApi.link).toHaveBeenCalledWith('s2', null)
  })

  it('offers the likeliest ticket first, and links only what is chosen', async () => {
    show()
    fireEvent.click(await screen.findByRole('button', { name: 'Link a ticket' }))
    const dialog = await screen.findByRole('dialog')
    const offered = async () => (await within(dialog).findAllByRole('listitem')).map((one) => one.textContent)
    expect((await offered())[0]).toContain('T-2')
    expect(taskApi.link).not.toHaveBeenCalled()
    expect(within(dialog).getByRole('searchbox', { name: 'Find a ticket' })).toHaveClass('min-tap-44', 'text-base', 'md:text-sm')
    fireEvent.change(within(dialog).getByRole('searchbox', { name: 'Find a ticket' }), { target: { value: 'twice' } })
    expect(await offered()).toHaveLength(1)
    fireEvent.click(within(dialog).getByRole('button', { name: /Refund twice/ }))
    await waitFor(() => expect(taskApi.link).toHaveBeenCalledWith('s2', { project: 'P', board: 'b', origin: 'seen', key: 'T-3' }))
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
  })

  it('makes a new ticket and links it', async () => {
    taskApi.create.mockResolvedValue({ ticket: taskOf('T-9'), lost: [] })
    show()
    fireEvent.click(await screen.findByRole('button', { name: 'Link a ticket' }))
    fireEvent.click(await screen.findByRole('button', { name: 'New ticket from this session' }))
    expect(await screen.findByLabelText('Title')).toHaveValue('Stop double refunds')
    fireEvent.click(screen.getByRole('button', { name: 'Create' }))
    await waitFor(() => expect(taskApi.link).toHaveBeenCalledWith('s2', { project: 'P', board: 'b', origin: 'seen', key: 'T-9' }))
  })

  const makeOne = async () => {
    show()
    fireEvent.click(await screen.findByRole('button', { name: 'Link a ticket' }))
    fireEvent.click(await screen.findByRole('button', { name: 'New ticket from this session' }))
    fireEvent.change(await screen.findByLabelText(/^Text/), { target: { value: 'All the steps' } })
    fireEvent.click(screen.getByRole('button', { name: 'Create' }))
  }

  it('keeps what was written when the source did not take it over', async () => {
    taskApi.create.mockResolvedValue({ ticket: taskOf('T-9'), lost: ['Text'] })
    await makeOne()
    const dialog = await screen.findByRole('dialog', { name: 'T-9 is created' })
    await waitFor(() => expect(dialog).toHaveTextContent('The session is linked to it.'))
    expect(dialog).toHaveTextContent('Not taken over: Text.')
    expect(dialog).toHaveTextContent('All the steps')
    expect(dialog).not.toHaveTextContent('Title, as')
    // A slip asks first: the text is nowhere else.
    fireEvent.keyDown(dialog, { key: 'Escape' })
    fireEvent.click(await screen.findByRole('button', { name: 'Stay' }))
    await waitFor(() => expect(screen.queryByRole('button', { name: 'Stay' })).toBeNull())
    expect(dialog).toHaveTextContent('All the steps')
    fireEvent.click(within(dialog).getAllByRole('button', { name: 'Close' })[0])
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
  })

  it('tries only the link again when that failed, and makes no second ticket', async () => {
    taskApi.create.mockResolvedValue({ ticket: taskOf('T-9'), lost: [], unread: true })
    taskApi.link.mockRejectedValueOnce(new Error('No connection.'))
    await makeOne()
    const dialog = await screen.findByRole('dialog', { name: 'T-9 is created' })
    expect(await within(dialog).findByRole('alert')).toHaveTextContent('No connection.')
    expect(dialog).toHaveTextContent('look whether all is there')
    fireEvent.click(within(dialog).getByRole('button', { name: 'Link again' }))
    await waitFor(() => expect(dialog).toHaveTextContent('The session is linked to it.'))
    expect(taskApi.link).toHaveBeenLastCalledWith('s2', { project: 'P', board: 'b', origin: 'seen', key: 'T-9' })
    expect(taskApi.create).toHaveBeenCalledTimes(1)
  })

  it('links no session to a new ticket that is not on the board', async () => {
    taskApi.create.mockResolvedValue({ ticket: taskOf(''), lost: [], unread: true })
    await makeOne()
    const dialog = await screen.findByRole('dialog', { name: 'The ticket is created, but it is not on this board.' })
    expect(dialog).toHaveTextContent('The session is not linked to it.')
    expect(dialog).toHaveTextContent('All the steps')
    expect(dialog).not.toHaveTextContent('look whether all is there')
    expect(within(dialog).queryByRole('button', { name: 'Link again' })).toBeNull()
    expect(taskApi.link).not.toHaveBeenCalled()
  })

  it('says that it is linked when only the answer was lost', async () => {
    taskApi.create.mockResolvedValue({ ticket: taskOf('T-9'), lost: ['Text'] })
    taskApi.link.mockRejectedValue(new Error('The line broke.'))
    const Page = () => {
      const [key, setKey] = useState<string>()
      return <SessionTicket session={session} project="P" ticket={key ? { key, project: 'P', board: 'b' } : undefined} stamp="1" onLinked={() => setKey('T-9')} />
    }
    renderInRouter(Page)
    fireEvent.click(await screen.findByRole('button', { name: 'Link a ticket' }))
    fireEvent.click(await screen.findByRole('button', { name: 'New ticket from this session' }))
    fireEvent.click(await screen.findByRole('button', { name: 'Create' }))
    const dialog = await screen.findByRole('dialog', { name: 'T-9 is created' })
    await waitFor(() => expect(dialog).toHaveTextContent('The session is linked to it.'))
    expect(within(dialog).queryByRole('button', { name: 'Link again' })).toBeNull()
  })

  it('keeps what is written for each board apart', async () => {
    const typeOf = (...values: string[]) => [field('title', 'line', { new: true, required: true }), field('type', 'choice', { new: true, required: true, values })]
    taskApi.boards.mockResolvedValue(boardsOf(boardOf({ fields: typeOf('Task', 'Bug') }), boardOf({ id: 'c', name: 'Other', fields: typeOf('Chore') })))
    taskApi.create.mockResolvedValue({ ticket: taskOf('C-1'), lost: [] })
    show()
    const open = async () => {
      fireEvent.click(await screen.findByRole('button', { name: 'New ticket from this session' }))
      return screen.findByLabelText('Type')
    }
    fireEvent.click(await screen.findByRole('button', { name: 'Link a ticket' }))
    fireEvent.change(await open(), { target: { value: 'Bug' } })
    fireEvent.keyDown(screen.getByRole('dialog'), { key: 'Escape' })
    fireEvent.change(await screen.findByRole('combobox', { name: 'Board' }), { target: { value: 'c' } })
    expect(await open()).toHaveValue('Chore')
    fireEvent.keyDown(screen.getByRole('dialog'), { key: 'Escape' })
    fireEvent.change(await screen.findByRole('combobox', { name: 'Board' }), { target: { value: 'b' } })
    expect(await open()).toHaveValue('Bug')
  })

  it('finds a key at once, shows more when asked, and says when the list is not whole', async () => {
    taskApi.list.mockResolvedValue(listOf([...Array.from({ length: 30 }, (_, at) => taskOf(`T-${100 + at}`, { title: 'See T-9' })), taskOf('T-9')], { truncated: true, problem: { reason: 'unreachable', message: 'No answer.' } }))
    show()
    fireEvent.click(await screen.findByRole('button', { name: 'Link a ticket' }))
    const dialog = await screen.findByRole('dialog')
    expect(await within(dialog).findByText(/The list is cut short/)).toBeInTheDocument()
    expect(within(dialog).getByRole('alert')).toHaveTextContent('No answer.')
    fireEvent.click(within(dialog).getByRole('button', { name: /Show more/ }))
    expect(within(dialog).getAllByRole('listitem')).toHaveLength(31)
    const find = within(dialog).getByRole('searchbox', { name: 'Find a ticket' })
    fireEvent.change(find, { target: { value: 't-9' } })
    expect(within(dialog).getAllByRole('listitem')[0]).toHaveTextContent(/T-9$/)
    fireEvent.change(find, { target: { value: 'nowhere' } })
    expect(within(dialog).queryByText('No open ticket has that.')).toBeNull()
  })

  it('asks nobody where the session is in no project with tickets', async () => {
    renderInRouter(() => <SessionTicket session={session} stamp="1" onLinked={onLinked} />)
    expect(await screen.findByText('No ticket is linked.')).toBeInTheDocument()
    expect(taskApi.boards).not.toHaveBeenCalled()
  })

  it('offers nothing where no board can be used', async () => {
    serve([], boardOf({ problem: 'Broken.' }))
    show()
    expect(await screen.findByText('No ticket is linked.')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Link a ticket' })).toBeNull()
  })
})

describe('a text for a new ticket of a session', () => {
  it('is not lost with Escape twice or a reload without a question', async () => {
    renderInRouter(() => <SessionTicket session={make({ id: 's2', label: 'Stop double refunds' })} project="P" stamp="1" onLinked={() => {}} />)
    const reload = () => !window.dispatchEvent(new Event('beforeunload', { cancelable: true }))
    const escape = () => fireEvent.keyDown(document.activeElement ?? document.body, { key: 'Escape' })
    fireEvent.click(await screen.findByRole('button', { name: 'Link a ticket' }))
    fireEvent.click(await screen.findByRole('button', { name: 'New ticket from this session' }))
    expect(reload()).toBe(false)
    fireEvent.change(await screen.findByLabelText('Text (optional)'), { target: { value: 'A long story' } })
    expect(reload()).toBe(true)
    escape()
    await screen.findByRole('dialog', { name: 'Link a ticket' })
    escape()
    const asked = await screen.findByRole('dialog', { name: 'Leave without saving?' })
    fireEvent.click(within(asked).getByRole('button', { name: 'Stay' }))
    fireEvent.click(await screen.findByRole('button', { name: 'New ticket from this session' }))
    expect(await screen.findByLabelText('Text (optional)')).toHaveValue('A long story')
  })

  it('is not lost when a ticket that is there is chosen instead, without a question', async () => {
    renderInRouter(() => <SessionTicket session={make({ id: 's2', label: 'Stop double refunds' })} project="P" stamp="1" onLinked={() => {}} />)
    fireEvent.click(await screen.findByRole('button', { name: 'Link a ticket' }))
    fireEvent.click(await screen.findByRole('button', { name: 'New ticket from this session' }))
    fireEvent.change(await screen.findByLabelText('Text (optional)'), { target: { value: 'A long story' } })
    fireEvent.keyDown(document.activeElement ?? document.body, { key: 'Escape' })
    const choose = async () => fireEvent.click(await screen.findByRole('button', { name: /Refund twice/ }))
    await choose()
    const asked = await screen.findByRole('dialog', { name: 'Leave without saving?' })
    expect(taskApi.link).not.toHaveBeenCalled()
    fireEvent.click(within(asked).getByRole('button', { name: 'Stay' }))
    await choose()
    fireEvent.click(within(await screen.findByRole('dialog', { name: 'Leave without saving?' })).getByRole('button', { name: 'Leave' }))
    await waitFor(() => expect(taskApi.link).toHaveBeenCalledWith('s2', { project: 'P', board: 'b', origin: 'seen', key: 'T-3' }))
  })
})
