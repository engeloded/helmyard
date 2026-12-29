import { act, screen } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { make, renderDetail, resetWorld, world } from './detailHarness'

// What Chat reads of the agent's setup is drawn in the page's header, outside Chat's boundary.

const api = vi.hoisted(() => ({ setup: {} as object }))
vi.mock('../api/client', async (original) => ({
  ...(await original<typeof import('../api/client')>()),
  listMessages: async () => [],
  getSession: () => Promise.resolve(world.session),
  getChat: () => Promise.resolve({ conversation: 'c~1', entries: [], newer: 'c~1~1', turn: 'done', setup: api.setup }),
  getTerminalScreen: () => new Promise(() => {}),
}))
vi.mock('../routes/shellContext', () => ({
  useShell: () => ({ servers: [], selfName: 'laptop', snapshot: null, toast: world.toast, aroundTerminal: 'nothing', healthz: null }),
}))

beforeEach(() => {
  resetWorld()
  window.localStorage.clear()
  vi.stubGlobal('ResizeObserver', class { observe() {} disconnect() {} })
  vi.stubGlobal('fetch', () => new Promise(() => {}))
  vi.spyOn(console, 'error').mockImplementation(() => {})
})
afterEach(() => {
  vi.unstubAllGlobals()
  vi.restoreAllMocks()
})

describe('the compact header', () => {
  it.each([
    ['a mode', { mode: { x: 1 } }, 'running'],
    ['an effort', { effort: { x: 1 } }, 'running'],
    ['a model', { model: { x: 1 } }, 'dead'],
  ] as const)('stays when %s is not words', async (_, setup, state) => {
    api.setup = setup
    world.session = make({ state })
    renderDetail()
    await screen.findByRole('log')
    await act(() => new Promise((done) => setTimeout(done, 50)))
    expect(screen.getByRole('heading', { level: 1 })).toBeInTheDocument()
    expect(screen.queryByText(/object Object|Something went wrong/)).toBeNull()
    expect(screen.queryByText('Chat cannot show this conversation')).toBeNull()
    expect(screen.getByRole('button', { name: 'Terminal' })).toBeInTheDocument()
  })
})
