import { fireEvent, screen } from '@testing-library/react'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { APIError } from '../api/types'
import { make, renderDetail, resetWorld, world } from './detailHarness'

vi.mock('../components/chat/ChatView', () => ({
  ChatView: (): never => {
    throw new Error('Chat is broken')
  },
}))
vi.mock('../components/advanced/WebTerminal', () => ({ WebTerminal: () => <div data-testid="stub-web-terminal" /> }))
vi.mock('../api/client', () => ({
  listMessages: async () => [],
  getEditorFolder: () => Promise.reject(new APIError('not asked', 404)),
  getSession: () => Promise.resolve(world.session),
  terminalSubprotocol: 'terminal',
  terminalUrl: (id: string) => `ws://localhost:7171/api/sessions/${id}/terminal`,
}))
vi.mock('../routes/shellContext', () => ({
  useShell: () => ({ servers: [], selfName: 'laptop', snapshot: null, toast: world.toast, aroundTerminal: 'page', healthz: null }),
}))

beforeEach(() => {
  resetWorld()
  window.localStorage.clear()
  vi.spyOn(console, 'error').mockImplementation(() => {})
})
afterEach(() => vi.restoreAllMocks())

it('keeps the page and the way to the terminal when Chat cannot be drawn', async () => {
  world.session = make({})
  renderDetail()
  expect(await screen.findByRole('alert')).toHaveTextContent('Chat cannot show this conversation')
  expect(screen.getByRole('heading', { level: 1 })).toBeInTheDocument()
  fireEvent.click(screen.getByRole('button', { name: 'Open Terminal' }))
  expect(await screen.findByTestId('stub-web-terminal')).toBeInTheDocument()
})
