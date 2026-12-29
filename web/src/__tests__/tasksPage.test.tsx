import { describe, it, expect, vi, beforeEach } from 'vitest'
import { screen, fireEvent, within, waitFor, act } from '@testing-library/react'
import type { ActionPrompt, Ticket, TicketList } from '../api/types'
import { TasksPage } from '../routes/pages/TasksPage'
import { calls, make, resetWorld, snapshotOf, world } from './homeWorld'
import { renderInRouter } from './renderInRouter'

const api = vi.hoisted(() => ({ tickets: vi.fn(), refresh: vi.fn(), prompt: vi.fn() }))

vi.mock('../api/client', async () => {
  const { world, calls } = await import('./homeWorld')
  return {
    listSessions: () => Promise.resolve({ items: [], page: 1, limit: 100, total: 0 }),
    getAgents: () => Promise.resolve(world.agents),
    getAgentConfig: () => Promise.resolve(world.agentConfig),
    getAgentModels: (agent: string) => world.modelsOf(agent),
    launchSession: (request: unknown) => calls.launch(request),
    getTickets: api.tickets,
    refreshTickets: api.refresh,
    getActionPrompt: api.prompt,
  }
})
vi.mock('../routes/shellContext', async () => {
  const { world } = await import('./homeWorld')
  return { useShell: () => ({ snapshot: world.snapshot, healthz: world.healthz, toast: world.toast }) }
})

const ticket = (key: string, more: Partial<Ticket> = {}): Ticket => ({
  key, project: 'PROJ', labels: [], is_epic: false, mine: true, missing: false, session_ids: [], actions: [], ...more,
})
const list = (items: Ticket[], more: Partial<TicketList> = {}): TicketList => ({
  mode: 'jira', items, fetched_at: new Date(Date.now() - 2 * 3600_000).toISOString(), stale: false, refreshing: false, truncated: false, hidden: 0, ...more,
})
const answer = (more: Partial<ActionPrompt> = {}): ActionPrompt => ({
  prompt: 'do PROJ-2', agent: 'work', cwd: '/w', label: 'PROJ-2 Build', uses: [], unfilled: [], ...more,
})

const epic = ticket('PROJ-1', { title: 'Big thing', is_epic: true, status: 'Open', actions: [{ name: 'plan', label: 'Plan' }] })
const child = ticket('PROJ-2', {
  title: '<img src=x onerror=alert(1)>', epic_key: 'PROJ-1', url: 'https://site.example/browse/PROJ-2',
  actions: [{ name: 'build', label: 'Build' }, { name: 'chat', label: 'Chat' }], session_ids: ['s1'],
})
const loose = ticket('PROJ-3', { title: 'Loose end', mine: false })

beforeEach(() => {
  resetWorld()
  calls.launch.mockReset()
  Object.values(api).forEach((call) => call.mockReset())
  world.snapshot = snapshotOf([make({ id: 's1', label: 'worker' })])
  world.agents = {
    default: 'work', permission_mode: 'ask',
    items: [{ name: 'work', harness: 'claude', models: [] }, { name: 'other', harness: 'codex', models: [] }],
  }
  api.tickets.mockResolvedValue(list([epic, child, loose]))
})

const page = () => renderInRouter(TasksPage, '/tasks')

describe('TasksPage', () => {
  it('lists by epic, with text shown only as text, and filters', async () => {
    const { container } = page()
    const section = await screen.findByRole('region', { name: 'Big thing' })
    expect(within(section).getByText('<img src=x onerror=alert(1)>')).toBeInTheDocument()
    expect(container.querySelector('img')).toBeNull()
    const link = within(section).getByRole('link', { name: 'PROJ-2' })
    expect(link).toHaveAttribute('rel', 'noopener noreferrer')
    expect(link).toHaveAttribute('target', '_blank')
    expect(within(section).getByRole('link', { name: /worker/ })).toHaveAttribute('href', '/sessions/s1')
    expect(within(section).getByRole('button', { name: 'Plan' })).toBeInTheDocument()
    const none = screen.getByRole('region', { name: 'No epic' })
    expect(within(none).queryByRole('button')).toBeNull()

    fireEvent.click(screen.getByRole('checkbox', { name: 'Mine' }))
    expect(screen.queryByRole('region', { name: 'No epic' })).toBeNull()
    fireEvent.change(screen.getByRole('searchbox', { name: 'Filter tickets' }), { target: { value: 'nothing such' } })
    expect(screen.getByText('No ticket matches the filter.')).toBeInTheDocument()
  })

  it('says why the list is old, and tries again', async () => {
    api.tickets.mockResolvedValue(list([child], { stale: true, error: { reason: 'auth', message: 'Jira refused the login.', since: '' } }))
    api.refresh.mockResolvedValue(list([child]))
    page()
    expect(await screen.findByRole('alert')).toHaveTextContent('Jira refused the login. Showing tickets from 2h ago.')
    expect(screen.getByRole('button', { name: 'Build' })).toBeEnabled()
    fireEvent.click(screen.getByRole('button', { name: 'Try again' }))
    await waitFor(() => expect(screen.queryByRole('alert')).toBeNull())
  })

  it('offers no retry before the time a limiting site named', async () => {
    const retry_at = new Date(Date.now() + 3600_000).toISOString()
    api.tickets.mockResolvedValue(list([], { error: { reason: 'rate_limited', message: 'Jira limits requests', since: '', retry_at, must_wait: true } }))
    page()
    expect(await screen.findByRole('alert')).toHaveTextContent(/Next try at/)
    expect(screen.queryByRole('button', { name: 'Try again' })).toBeNull()
  })

  it('offers no retry while a named wait lasts, whatever its reason', async () => {
    const retry_at = new Date(Date.now() + 3600_000).toISOString()
    api.tickets.mockResolvedValue(
      list([], { error: { reason: 'server_error', message: 'Jira has an error of its own.', since: '', retry_at, must_wait: true } }),
    )
    page()
    expect(await screen.findByRole('alert')).toHaveTextContent(/Next try at/)
    expect(screen.queryByRole('button', { name: 'Try again' })).toBeNull()
  })

  it('tells loading, empty and hidden apart', async () => {
    api.tickets.mockResolvedValue(list([], { fetched_at: undefined, refreshing: true }))
    const first = page()
    expect(await screen.findByText('Loading tickets…')).toBeInTheDocument()
    first.unmount()
    api.tickets.mockResolvedValue(list([], { hidden: 2 }))
    page()
    expect(await screen.findByText(/No open tickets/)).toHaveTextContent('tasks.my_tickets')
    expect(screen.getByText(/2 tickets of yours cannot be started/)).toBeInTheDocument()
  })
})

async function openStart() {
  page()
  fireEvent.click(await screen.findByRole('button', { name: 'Build' }))
  const dialog = await screen.findByRole('dialog')
  const field = (name: string) => within(dialog).getByLabelText(name)
  await waitFor(() => expect(within(dialog).getByRole('button', { name: 'Launch' })).toBeEnabled())
  return { dialog, field }
}

describe('the sessions of a ticket', () => {
  it('does not call one ended that the live list does not have yet', async () => {
    world.snapshot = snapshotOf([])
    page()
    const link = await screen.findByRole('link', { name: /session/ })
    expect(link).toHaveAttribute('data-session', 's1')
    expect(link).toHaveTextContent('not known')
    expect(link).not.toHaveTextContent('ended')
  })
})

describe('starting a ticket action', () => {
  it('fills the dialog from the action and sends the edited text as it is', async () => {
    api.prompt.mockResolvedValue(answer())
    calls.launch.mockResolvedValue({ session: make({ id: 'new' }), attach_command: 'a' })
    const { dialog, field } = await openStart()
    expect(api.prompt).toHaveBeenCalledWith('build', 'PROJ-2', undefined)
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
      prompt: ' mine\nsecond ', ticket_key: 'PROJ-2', action: 'build', label: 'PROJ-2 Build', cwd: '/w', agent: 'work',
    })
  })

  it('reads another prompt for another agent only while it is untouched', async () => {
    api.prompt.mockImplementation((_a: string, _k: string, agent?: string) =>
      Promise.resolve(answer({ agent: agent ?? 'work', prompt: `for ${agent ?? 'work'}` })))
    const { dialog, field } = await openStart()
    fireEvent.change(field('Agent'), { target: { value: 'other' } })
    await waitFor(() => expect(field('Prompt')).toHaveValue('for other'))
    fireEvent.change(field('Prompt'), { target: { value: 'edited' } })
    fireEvent.change(field('Agent'), { target: { value: 'work' } })
    expect(field('Prompt')).toHaveValue('edited')
    expect(api.prompt).toHaveBeenCalledTimes(2)
    fireEvent.click(within(dialog).getByRole('button', { name: "Use the action's prompt" }))
    await waitFor(() => expect(field('Prompt')).toHaveValue('for work'))
  })

  it("keeps the notes of the prompt that was edited when another agent's arrives", async () => {
    let arrive = (_: ActionPrompt) => {}
    api.prompt.mockImplementation((_a: string, _k: string, agent?: string) =>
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

  it('warns of ticket text and of missing values, and needs a folder', async () => {
    api.prompt.mockResolvedValue(answer({ cwd: '', uses: ['title'], unfilled: ['type'] }))
    const { dialog, field } = await openStart()
    expect(dialog).toHaveTextContent('which other people can write')
    expect(dialog).toHaveTextContent('Nothing is known for {type}')
    expect(field('Folder')).toHaveValue('')
    expect(field('Folder')).toBeRequired()
  })
})
