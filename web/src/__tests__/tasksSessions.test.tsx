import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { screen, fireEvent, within, waitFor } from '@testing-library/react'
import type { About } from '../api/types'
import { SessionTicket } from '../components/tasks/SessionTicket'
import { make, resetWorld, snapshotOf, world } from './homeWorld'
import { renderInRouter } from './renderInRouter'
import { boardOf, onScreen, serve, taskApi, taskOf } from './tasksWorld'
import { openPage } from './tasksHarness'
import type { LiveSession } from '../api/types'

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
  world.snapshot = snapshotOf([make({ id: 's1', label: 'worker', ticket_key: 'T-2' }), make({ id: 's2', label: 'free one' }), { ...make({ id: 's3', label: 'a helper' }), helper_of: 's2' } satisfies LiveSession])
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
    await waitFor(() => expect(taskApi.link).toHaveBeenCalledWith('s2', { board: 'b', key: 'T-2' }))
    taskApi.link.mockRejectedValue(new Error('It works elsewhere.'))
    await waitFor(() => expect(within(sessions).getByRole('button', { name: 'Unlink worker' })).toBeEnabled())
    fireEvent.click(within(sessions).getByRole('button', { name: 'Unlink worker' }))
    expect(await within(sessions).findByRole('alert')).toHaveTextContent('It works elsewhere.')
    expect(taskApi.link).toHaveBeenLastCalledWith('s1', null)
  })

  it('shows the way up, and the dates', async () => {
    openPage('?ticket=T-3')
    const way = await screen.findByRole('navigation', { name: 'Part of' })
    expect(within(way).getAllByRole('link').map((one) => one.textContent)).toEqual([expect.stringContaining('Whole'), expect.stringContaining('Double refunds')])
    expect(screen.getByText('Created 2026-03-01, changed 2026-03-04')).toBeInTheDocument()
  })
})

describe('the ticket of a session', () => {
  const onLinked = vi.fn()
  const session = make({ id: 's2', label: 'Stop double refunds' })
  const show = (ticket?: About['ticket']) => renderInRouter(() => <SessionTicket session={session} ticket={ticket} stamp="1" onLinked={onLinked} />)
  beforeEach(() => onLinked.mockReset())

  it('leads to the ticket, changes its status and lets go of it', async () => {
    taskApi.change.mockResolvedValue([{ key: 'T-2', done: true }])
    show({ key: 'T-2', title: 'Double refunds', board: 'b' })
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
    fireEvent.change(within(dialog).getByRole('searchbox', { name: 'Find a ticket' }), { target: { value: 'twice' } })
    expect(await offered()).toHaveLength(1)
    fireEvent.click(within(dialog).getByRole('button', { name: /Refund twice/ }))
    await waitFor(() => expect(taskApi.link).toHaveBeenCalledWith('s2', { board: 'b', key: 'T-3' }))
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
  })

  it('makes a new ticket and links it', async () => {
    taskApi.create.mockResolvedValue({ ticket: taskOf('T-9'), lost: [] })
    show()
    fireEvent.click(await screen.findByRole('button', { name: 'Link a ticket' }))
    fireEvent.click(await screen.findByRole('button', { name: 'New ticket from this session' }))
    expect(await screen.findByLabelText('Title')).toHaveValue('Stop double refunds')
    fireEvent.click(screen.getByRole('button', { name: 'Create' }))
    await waitFor(() => expect(taskApi.link).toHaveBeenCalledWith('s2', { board: 'b', key: 'T-9' }))
  })

  it('offers nothing where no board can be used', async () => {
    serve([], boardOf({ problem: 'Broken.' }))
    show()
    expect(await screen.findByText('No ticket is linked.')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Link a ticket' })).toBeNull()
  })
})
