import { beforeEach, describe, expect, it, vi } from 'vitest'
import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { Outlet, RouterProvider, createMemoryHistory, createRootRoute, createRoute, createRouter } from '@tanstack/react-router'
import type { Agents, Conversation, ConversationList } from '../api/types'

const there = vi.hoisted((): unknown[] => [])
const api = vi.hoisted(() => ({ agents: vi.fn(), config: vi.fn(), models: vi.fn(), find: vi.fn(), resume: vi.fn(), toast: vi.fn() }))
vi.mock('../api/client', () => ({ getAgents: api.agents, getAgentConfig: api.config, getAgentModels: api.models, findConversations: api.find, resumeConversation: api.resume }))
vi.mock('../routes/shellContext', () => ({ useShell: () => ({ toast: api.toast, servers: there, selfName: 'laptop' }) }))

import { offeredOf, settingsOf } from './homeWorld'
import { ResumePicker } from '../components/ResumePicker'

const both: Agents = {
  default: 'claude', permission_mode: 'ask',
  items: [{ name: 'codex', harness: 'codex', models: [] }, { name: 'claude', harness: 'claude', models: [] }],
}
const one = (id: string, more: Partial<Conversation> = {}): Conversation => ({ id, title: `title ${id}`, first: `first ${id}`, last: `last ${id}`, cwd: `/w/${id}`, branch: 'main', updated_at: new Date().toISOString(), ...more })
const listOf = (items: Conversation[], more: Partial<ConversationList> = {}): ConversationList => ({ agent: 'claude', items, more: false, unread: 0, ...more })
const onClose = vi.fn()

function open() {
  const root = createRootRoute({ component: () => <Outlet /> })
  const routes = [
    createRoute({ getParentRoute: () => root, path: '/', component: () => <ResumePicker onClose={onClose} /> }),
    createRoute({ getParentRoute: () => root, path: '/sessions/$sessionId', component: () => <p>detail page</p> }),
  ]
  const router = createRouter({ routeTree: root.addChildren(routes), history: createMemoryHistory() })
  render(<RouterProvider router={router} />)
  return router
}
const row = (id: string) => screen.findByRole('button', { name: new RegExp(`title ${id}`) })

beforeEach(() => {
  Object.values(api).forEach((mock) => mock.mockReset())
  onClose.mockReset()
  there.length = 0
  api.agents.mockResolvedValue(both)
  api.config.mockResolvedValue({ agents: [settingsOf('claude'), settingsOf('codex')], fields: [] })
  api.models.mockImplementation((agent: string) => Promise.resolve(offeredOf(agent === 'claude' ? 'fable' : 'sol')))
  api.find.mockResolvedValue(listOf([one('a')]))
  api.resume.mockResolvedValue({ session: { id: 's1' }, attach_command: 'tmux attach' })
})

describe('ResumePicker', () => {
  it('lists those of the default agent, and resumes one as a session', async () => {
    const router = open()
    const found = await row('a')
    expect(found).toHaveTextContent('First: first a')
    expect(found).toHaveTextContent('Last: last a')
    expect(found).toHaveTextContent('main')
    expect(api.find.mock.lastCall?.slice(0, 3)).toEqual(['claude', '', 30])
    fireEvent.change(screen.getByLabelText('Permission mode'), { target: { value: 'accept_edits' } })
    fireEvent.click(found)
    await waitFor(() => expect(router.state.location.pathname).toBe('/sessions/s1'))
    expect(api.resume).toHaveBeenCalledWith('a', { by_user: true, agent: 'claude', permission_mode: 'accept_edits' }, '')
    expect(onClose).toHaveBeenCalled()
  })

  it('goes on with a model of the chosen agent', async () => {
    open()
    await row('a')
    await screen.findByRole('option', { name: 'FABLE 5' })
    fireEvent.change(screen.getByLabelText('Model'), { target: { value: 'fable' } })
    fireEvent.click(screen.getByRole('button', { name: 'Codex' }))
    expect(await screen.findByRole('option', { name: 'SOL 5' })).toBeInTheDocument()
    expect(screen.getByLabelText('Model')).toHaveValue('')
    fireEvent.change(screen.getByLabelText('Model'), { target: { value: 'sol' } })
    fireEvent.click(await row('a'))
    await waitFor(() => expect(api.resume).toHaveBeenCalledWith('a', { by_user: true, agent: 'codex', model: 'sol' }, ''))
  })

  it('goes to the resumed session without a note', async () => {
    open()
    fireEvent.click(await row('a'))
    await waitFor(() => expect(api.resume).toHaveBeenCalled())
    await act(async () => {})
    expect(api.toast).not.toHaveBeenCalled()
  })

  it('goes on with an effort', async () => {
    api.models.mockResolvedValue([{ id: 'fable', name: 'Fable', runs: 'Fable', efforts: ['low', 'max'] }])
    open()
    await row('a')
    fireEvent.change(await screen.findByLabelText('Effort'), { target: { value: 'max' } })
    fireEvent.click(await row('a'))
    await waitFor(() => expect(api.resume).toHaveBeenCalledWith('a', { by_user: true, agent: 'claude', effort: 'max' }, ''))
  })

  it('searches those of the chosen program', async () => {
    open()
    await row('a')
    api.find.mockResolvedValue(listOf([one('b')], { agent: 'codex' }))
    fireEvent.click(screen.getByRole('button', { name: 'Codex' }))
    await row('b')
    expect(screen.queryByText('title a')).toBeNull()
    fireEvent.change(screen.getByRole('searchbox'), { target: { value: ' the b ' } })
    await waitFor(() => expect(api.find.mock.lastCall?.slice(0, 3)).toEqual(['codex', 'the b', 30]))
  })

  it('has only what is on the machine', async () => {
    api.agents.mockResolvedValue({ ...both, items: [both.items[0]] })
    open()
    await row('a')
    expect(within(screen.getByRole('group', { name: 'Whose conversations' })).getAllByRole('button')).toHaveLength(1)
    expect(api.find.mock.lastCall?.[0]).toBe('codex')
  })

  it('says when there is no agent', async () => {
    api.agents.mockResolvedValue({ ...both, items: [] })
    open()
    expect(await screen.findByText(/No agent is found/)).toBeInTheDocument()
    expect(api.find).not.toHaveBeenCalled()
  })

  it('asks again until the daemon has looked at all of them', async () => {
    api.find.mockResolvedValueOnce(listOf([], { unread: 9 }))
    open()
    expect(await screen.findByText('Looking through the conversations…')).toBeInTheDocument()
    await row('a')
    expect(api.find).toHaveBeenCalledTimes(2)
  })

  it('opens a live one, and does not touch one that is open elsewhere or without its folder', async () => {
    api.find.mockResolvedValue(listOf([one('a', { session: { id: 'live', name: 'n', live: true } }), one('b', { open_elsewhere: true }), one('c', { folder_gone: true })]))
    const router = open()
    expect(await row('b')).toBeDisabled()
    expect(await row('b')).toHaveTextContent('Open in another terminal')
    expect(await row('c')).toBeDisabled()
    fireEvent.click(await row('a'))
    await waitFor(() => expect(router.state.location.pathname).toBe('/sessions/live'))
    expect(api.resume).not.toHaveBeenCalled()
  })

  it('shows the mode that a session keeps, and never resumes it with another than was chosen', async () => {
    api.find.mockResolvedValue(listOf([one('a', { session: { id: 'old', name: 'n', live: false, keeps_mode: 'yolo' } })]))
    open()
    expect(await row('a')).toHaveTextContent('Resumes with Bypass permissions: runs commands and changes files without asking')
    fireEvent.change(screen.getByLabelText('Permission mode'), { target: { value: 'accept_edits' } })
    expect(await row('a')).toBeDisabled()
    expect(await row('a')).toHaveTextContent('Its session keeps the mode Bypass permissions.')
    fireEvent.change(screen.getByLabelText('Permission mode'), { target: { value: 'yolo' } })
    fireEvent.click(await row('a'))
    await waitFor(() => expect(api.resume).toHaveBeenCalledWith('a', { by_user: true, agent: 'claude', permission_mode: 'yolo' }, ''))
  })

  it('offers what the chosen program has', async () => {
    open()
    await row('a')
    const names = () => within(screen.getByLabelText('Permission mode')).getAllByRole('option').map((o) => o.textContent)
    expect(names()).toEqual(['Manual', 'Plan', 'Accept edits', 'Auto', 'Bypass permissions'])
    fireEvent.change(screen.getByLabelText('Permission mode'), { target: { value: 'plan' } })
    fireEvent.click(screen.getByRole('button', { name: 'Codex' }))
    expect(names()).toEqual(['Read only', 'Ask for approval', 'Approve for me', 'Full access'])
    expect(screen.getByLabelText('Permission mode')).toHaveValue('ask')
  })

  it('leaves the mode to the daemon when none was chosen', async () => {
    open()
    fireEvent.click(await row('a'))
    await waitFor(() => expect(api.resume).toHaveBeenCalledWith('a', { by_user: true, agent: 'claude' }, ''))
  })

  it('stays open and says why when it was refused', async () => {
    api.resume.mockRejectedValue(new Error('it is open'))
    open()
    fireEvent.click(await row('a'))
    expect(await screen.findByRole('alert')).toHaveTextContent('Not resumed: it is open')
    expect(onClose).not.toHaveBeenCalled()
  })
})

it('finds and resumes the conversations of another server there', async () => {
  there.push({ key: 'kf3x9a', name: 'my-vm', address: 'box', state: 'online' })
  api.resume.mockResolvedValue({ session: { id: 'kf3x9a~s1' }, attach_command: '' })
  const router = open()
  await row('a')
  api.find.mockResolvedValue(listOf([one('b')]))
  fireEvent.change(screen.getByLabelText('Server'), { target: { value: 'kf3x9a' } })
  expect(screen.queryByRole('button', { name: /title a/ })).toBeNull()
  fireEvent.click(await row('b'))
  await waitFor(() => expect(router.state.location.pathname).toBe('/sessions/kf3x9a~s1'))
  expect(api.agents).toHaveBeenLastCalledWith('kf3x9a')
  expect(api.find.mock.lastCall?.[4]).toBe('kf3x9a')
  expect(api.resume).toHaveBeenCalledWith('b', { by_user: true, agent: 'claude' }, 'kf3x9a')
})
