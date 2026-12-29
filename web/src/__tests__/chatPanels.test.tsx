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
vi.mock('@/api/client', () => api)
vi.mock('../components/advanced/WebTerminal', () => ({ WebTerminal: () => null }))
vi.mock('../routes/shellContext', () => ({ useShell: () => ({ snapshot: null, toast: vi.fn(), aroundTerminal: 'page' }) }))

beforeEach(() => {
  vi.stubGlobal('ResizeObserver', class { observe() {} unobserve() {} disconnect() {} })
  vi.stubGlobal('matchMedia', (query: string) => ({ matches: query.includes('min-width'), addEventListener() {}, removeEventListener() {} }))
  api.getSession.mockResolvedValue(session)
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
  // The number is on the button before the panel was ever opened.
  await screen.findByRole('button', { name: 'Changes, 1 not committed' })
  fireEvent.change(within(plan()!).getByRole('textbox', { name: 'Comment' }), { target: { value: 'which key?' } })
  fireEvent.click(screen.getByRole('button', { name: /^Changes/ }))
  await waitFor(() => expect(side()).toHaveTextContent('a.go'))
  expect(plan()).toBeNull()
  expect(screen.getByRole('button', { name: 'Changes, 1 not committed' })).toHaveAttribute('aria-expanded', 'true')

  fireEvent.click(screen.getByRole('button', { name: 'Plan' }))
  expect(side()).toBeNull()
  expect(within(plan()!).getByRole('textbox', { name: 'Comment' })).toHaveValue('which key?')

  // What it covered is there again, and closes by the same button.
  fireEvent.click(within(plan()!).getByRole('button', { name: 'Close' }))
  expect(plan()).toBeNull()
  expect(side()).not.toBeNull()
  fireEvent.click(screen.getByRole('button', { name: /^Changes/ }))
  expect(side()).toBeNull()
})
