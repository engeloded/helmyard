import { createMemoryHistory, createRootRoute, createRoute, createRouter, Outlet, RouterProvider } from '@tanstack/react-router'
import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { make } from './sessionFixture'
import { SessionDetailPage } from '../routes/pages/SessionDetailPage'

const session = make({ id: 's1', cwd: '/w/shop' })
const api = vi.hoisted(() => ({
  getSession: vi.fn(), getAbout: vi.fn(), listMessages: vi.fn(), getChat: vi.fn(), getChatBeside: vi.fn(), getFolderChanges: vi.fn(), getAgentScreen: vi.fn(), getChatCommands: vi.fn(), getContextLimit: vi.fn(),
  terminalSubprotocol: 'terminal', terminalUrl: () => 'ws://localhost/terminal', checkTerminal: () => Promise.resolve(),
}))
const pullAPI = vi.hoisted(() => ({ getSessionPull: vi.fn(), setSessionPull: vi.fn(), removeSessionPull: vi.fn() }))
vi.mock('@/api/client', () => api)
vi.mock('@/api/sessionPull', () => pullAPI)
vi.mock('../components/advanced/WebTerminal', () => ({ WebTerminal: () => null }))
vi.mock('../routes/shellContext', () => ({ useShell: () => ({ snapshot: null, toast: vi.fn(), aroundTerminal: 'page' }) }))

beforeEach(() => {
  vi.stubGlobal('ResizeObserver', class { observe() {} unobserve() {} disconnect() {} })
  vi.stubGlobal('matchMedia', (query: string) => ({ matches: query.includes('min-width'), addEventListener() {}, removeEventListener() {} }))
  api.getSession.mockResolvedValue(session)
  pullAPI.getSessionPull.mockResolvedValue({})
  api.getAbout.mockResolvedValue({ timeline: [], helpers: [], same_work: [], nearby: [] })
  api.listMessages.mockResolvedValue([])
  api.getChat.mockResolvedValue({ conversation: 'c~1', entries: [{ id: '1.0', kind: 'user', at: '2026-01-01T12:00:00Z', text: 'plan it' }], newer: 'c~1~9', turn: 'ended' })
  api.getChatBeside.mockResolvedValue({ version: 'v1', name: 'plan.md', title: 'Pay once', text: '1. Write the row', markdown: true, plan: true, waiting: true })
  api.getFolderChanges.mockResolvedValue({ folders: ['/w/shop'], folder: '', repository: { root: '/w/shop', branch: 'work', ahead: 0, behind: 0, added: 2, removed: 1, commits: [], files: [{ path: 'src/a.go', change: 'modified', added: 2, removed: 1 }] } })
  api.getAgentScreen.mockResolvedValue({ hold: '', text: '' })
  api.getChatCommands.mockResolvedValue({ commands: [] })
})
afterEach(() => {
  cleanup()
  localStorage.clear()
  vi.unstubAllGlobals()
})

it('has room for one panel beside Chat: what the agent shows covers the other, and a comment stays', async () => {
  const root = createRootRoute({ component: () => <Outlet /> })
  const page = createRoute({ getParentRoute: () => root, path: '/sessions/$sessionId', component: SessionDetailPage })
  render(<RouterProvider router={createRouter({ routeTree: root.addChildren([page]), history: createMemoryHistory({ initialEntries: ['/sessions/s1?view=chat'] }) })} />)
  const plan = () => screen.queryByRole('complementary', { name: 'Plan' })
  const side = () => screen.queryByRole('complementary', { name: 'Files and timeline' })

  // The first draw of the whole page takes its time on a busy host.
  fireEvent.click(await screen.findByRole('button', { name: 'Plan' }, { timeout: 4000 }))
  expect(side()).toBeNull()
  // One button opens that panel.
  expect(screen.queryByRole('button', { name: 'Files and timeline' })).toBeNull()
  // The number is on the button before the panel was ever opened.
  await screen.findByRole('button', { name: 'Git, 1 not committed' })
  fireEvent.change(within(plan()!).getByRole('textbox', { name: 'Comment' }), { target: { value: 'which key?' } })
  fireEvent.click(screen.getByRole('button', { name: /^Git/ }))
  await waitFor(() => expect(side()).toHaveTextContent('a.go'))
  expect(plan()).toBeNull()
  expect(screen.getByRole('button', { name: 'Git, 1 not committed' })).toHaveAttribute('aria-expanded', 'true')

  fireEvent.click(screen.getByRole('button', { name: 'Plan' }))
  expect(side()).toBeNull()
  expect(within(plan()!).getByRole('textbox', { name: 'Comment' })).toHaveValue('which key?')

  // What it covered is there again, and closes by the same button.
  fireEvent.click(within(plan()!).getByRole('button', { name: 'Close' }))
  expect(plan()).toBeNull()
  expect(side()).not.toBeNull()
  fireEvent.click(screen.getByRole('button', { name: /^Git/ }))
  expect(side()).toBeNull()
})

it('shows the PR in the Git panel and allows manual replacement and removal', async () => {
  const created = 'https://github.com/example/shop/pull/12'
  const replaced = 'https://github.com/example/shop/pull/13'
  pullAPI.getSessionPull.mockResolvedValue({ url: created, source: 'transcript' })
  pullAPI.setSessionPull.mockResolvedValue({ url: replaced, source: 'manual' })
  pullAPI.removeSessionPull.mockResolvedValue({})
  const root = createRootRoute({ component: () => <Outlet /> })
  const page = createRoute({ getParentRoute: () => root, path: '/sessions/$sessionId', component: SessionDetailPage })
  render(<RouterProvider router={createRouter({ routeTree: root.addChildren([page]), history: createMemoryHistory({ initialEntries: ['/sessions/s1?view=chat'] }) })} />)

  fireEvent.click(await screen.findByRole('button', { name: /^Git/ }))
  const external = () => screen.getByRole('link', { name: 'Open on GitHub' })
  await screen.findByRole('link', { name: 'Open on GitHub' })
  expect(external()).toHaveAttribute('href', created)
  expect(external()).toHaveAttribute('target', '_blank')
  expect(screen.getByRole('link', { name: 'Open in SessionBay' })).toHaveAttribute('href', `/pulls?pr=${encodeURIComponent(created)}`)
  fireEvent.click(screen.getByRole('button', { name: 'Replace PR' }))
  fireEvent.change(screen.getByRole('textbox', { name: 'GitHub PR URL' }), { target: { value: replaced } })
  fireEvent.click(screen.getByRole('button', { name: 'Save PR' }))
  await waitFor(() => expect(external()).toHaveAttribute('href', replaced))
  expect(pullAPI.setSessionPull).toHaveBeenCalledWith('s1', replaced)
  fireEvent.click(screen.getByRole('button', { name: 'Remove PR' }))
  expect(await screen.findByRole('button', { name: 'Attach PR' })).toBeVisible()
  expect(pullAPI.removeSessionPull).toHaveBeenCalledWith('s1')
  expect(screen.queryByRole('link', { name: 'Open on GitHub' })).toBeNull()
})
