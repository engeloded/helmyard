import { act, cleanup, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import type { AgentScreen, ServersPage } from '../api/types'
import { ChatDialog, ChatSaid } from '../components/chat/ChatWaiting'
import { useAgentDialog } from '../components/chat/chatDialog'

const api = vi.hoisted(() => ({ getAgentScreen: vi.fn(), pressChatKey: vi.fn(), chooseChatLine: vi.fn(), enterSignInAddress: vi.fn() }))
vi.mock('@/api/client', () => api)

/** The text is what the daemon read of the page. */
const shows = (servers: ServersPage, answered = false): AgentScreen => ({ hold: 'menu', text: JSON.stringify(servers), reading: 'r.1', answered, servers })
const LIST: ServersPage = {
  kind: 'list',
  servers: [
    { name: 'broken', state: 'failed', group: 'User MCPs', line: '✘ broken' },
    { name: 'calendar', state: 'sign-in', group: 'User MCPs', line: '⚠ calendar   needs sign-in' },
    { name: 'docs', state: 'on', note: '3 tools', group: 'User MCPs', line: '✔ docs       3 tools' },
    { name: 'new', note: 'not approved', group: 'Project MCPs', line: '◯ new   not approved' },
  ],
  below: 4,
}
const SERVER: ServersPage = {
  kind: 'server', title: 'docs', facts: [{ name: 'Status', value: '✔ connected' }],
  actions: [{ line: 'View tools' }, { line: 'Clear authentication', reach: 'Counts for all sessions on this computer.', loses: true }, { line: 'Disable in this project', reach: 'Also counts for other sessions in this project.' }],
}
const SIGN_IN: ServersPage = { kind: 'sign-in', title: 'calendar', link: 'https://login.example/authorize?state=1', takes_address: true }

const menuGone = () => {}
function Chat({ sending = false }: { sending?: boolean }) {
  const dialog = useAgentDialog('s1', { active: true, canWrite: true, announced: false, menu: '/mcp', sending, onMenuGone: menuGone })
  return dialog.hold ? <ChatDialog menu="/mcp" screen={dialog} canWrite onTerminal={() => {}} /> : null
}

const passes = (ms: number) => act(() => vi.advanceTimersByTimeAsync(ms))
const button = (name: string | RegExp) => screen.getByRole('button', { name })
/** The page is there, and has been for long enough to be read. */
async function opens(page: ServersPage) {
  api.getAgentScreen.mockResolvedValue(shows(page))
  render(<Chat />)
  await passes(50) // it is drawn only after this
  await passes(1100)
}

beforeEach(() => {
  vi.useFakeTimers()
  for (const call of [api.pressChatKey, api.chooseChatLine, api.enterSignInAddress]) call.mockReset().mockResolvedValue({ pressed: true })
})
afterEach(() => {
  cleanup()
  vi.useRealTimers()
})

it('shows each server with its state, and a tap opens it without waiting again', async () => {
  await opens(LIST)
  expect(screen.getByRole('region', { name: 'MCP servers' })).toBeInTheDocument()
  expect(button(/^broken/)).toHaveTextContent('Failed')
  expect(button(/^calendar/)).toHaveTextContent('Needs sign-in')
  expect(button(/^docs/)).toHaveTextContent('Connected · 3 tools')
  expect(button(/^new/)).toHaveTextContent('newnot approved')
  expect(screen.getAllByText('User MCPs')).toHaveLength(1)

  fireEvent.click(button(/Show more/))
  expect(api.pressChatKey).toHaveBeenCalledWith('s1', 'PageDown', expect.objectContaining({ reading: 'r.1' }))
  await passes(300)

  api.getAgentScreen.mockResolvedValue(shows(SERVER))
  fireEvent.click(button(/^docs/))
  expect(api.chooseChatLine).toHaveBeenCalledWith('s1', '✔ docs       3 tools', expect.objectContaining({ reading: 'r.1' }))
  await passes(300)
  fireEvent.click(button('View tools'))
  expect(api.chooseChatLine).toHaveBeenLastCalledWith('s1', 'View tools', expect.anything())
})

it('says what counts for other sessions, and asks before a sign-in is given up', async () => {
  await opens(SERVER)
  expect(screen.getByText(/other sessions in this project/)).toBeInTheDocument()
  fireEvent.click(button('Clear authentication'))
  expect(api.chooseChatLine).not.toHaveBeenCalled()
  fireEvent.click(button('Keep it'))
  // A double tap: the second one comes down on the answer.
  fireEvent.click(button('Clear authentication'))
  fireEvent.click(button('Yes, clear authentication'))
  await passes(900)
  fireEvent.click(button('Yes, clear authentication'))
  expect(api.chooseChatLine).not.toHaveBeenCalled()
  await passes(200)
  fireEvent.click(button('Yes, clear authentication'))
  expect(api.chooseChatLine).toHaveBeenCalledWith('s1', 'Clear authentication', expect.anything())
})

it('leaves the choices to the buttons: of a keyboard only Esc counts', async () => {
  await opens(SERVER)
  for (const key of ['Enter', 'ArrowDown', '1']) fireEvent.keyDown(window, { key })
  expect(api.pressChatKey).not.toHaveBeenCalled()
  fireEvent.click(button(/^Back/))
  expect(api.pressChatKey).toHaveBeenCalledWith('s1', 'Escape', expect.anything())
})

it('leads to the sign-in, takes the address it ended at once, and keeps none of it', async () => {
  await opens(SIGN_IN)
  const link = screen.getByRole('link', { name: 'Open the sign-in page' })
  expect(link).toHaveAttribute('href', SIGN_IN.link)
  expect(link).toHaveAttribute('rel', 'noopener noreferrer')
  const field = screen.getByRole('textbox', { name: 'Address of the last page' })
  api.enterSignInAddress.mockResolvedValue({ pressed: false, reason: 'address' })
  fireEvent.change(field, { target: { value: ' http://localhost:1/callback?code=C ' } })
  fireEvent.submit(field.closest('form')!)
  expect(api.enterSignInAddress).toHaveBeenCalledWith('s1', 'http://localhost:1/callback?code=C', expect.anything())
  expect(field).toHaveValue('')
  await passes(300)
  expect(screen.getByText(/not where this sign-in ends/)).toBeInTheDocument()
})

it('says so when the terminal is too small for the page, or the link is not there yet', async () => {
  await opens({ kind: 'sign-in', title: 'calendar', link: SIGN_IN.link, cut: true })
  expect(screen.getByText(/terminal is too small/)).toBeInTheDocument()
  expect(screen.queryByRole('textbox')).toBeNull()
  cleanup()
  await opens({ kind: 'sign-in', title: 'calendar' })
  expect(screen.getByText(/Waiting for the link/)).toBeInTheDocument()
})

it('goes on in a page that is higher than the screen, and says when it cannot read it', async () => {
  await opens({ kind: 'server', notes: ['The name of the server is out of sight'], earlier: true, later: true })
  expect(screen.getByRole('region', { name: 'MCP server' })).toBeInTheDocument()
  fireEvent.click(button('Show more'))
  expect(api.pressChatKey).toHaveBeenLastCalledWith('s1', 'PageDown', expect.anything())
  api.getAgentScreen.mockResolvedValue(shows({ kind: 'unread', earlier: true }))
  await passes(300)
  expect(screen.getByText(/cannot read this page/)).toBeInTheDocument()
  expect(button('Open Terminal')).toBeInTheDocument()
  expect(screen.queryByRole('button', { name: 'Show more' })).toBeNull()
  fireEvent.click(button(/^Close/))
  expect(api.pressChatKey).toHaveBeenLastCalledWith('s1', 'Escape', expect.anything())
})

// The menu is in sight while the daemon still looks what became of /mcp, and refuses any key until then.
it('takes no tap while the command that opened the menu is on its way', async () => {
  api.getAgentScreen.mockResolvedValue(shows(LIST))
  const { rerender } = render(<Chat sending />)
  await passes(1100)
  const docs = () => button(/^docs/)
  expect(docs()).toHaveAttribute('aria-disabled', 'true')
  expect(button(/^Close/)).toHaveAttribute('aria-disabled', 'true')
  const says = screen.getByRole('status')
  expect(says).toHaveTextContent('Opening…')
  fireEvent.pointerDown(docs())
  fireEvent.click(docs())
  await passes(700)
  expect(says).toHaveTextContent('Opening…')
  rerender(<Chat />)
  expect(says).toBeEmptyDOMElement() // the same place, which stays
  await passes(700)
  expect(api.chooseChatLine).not.toHaveBeenCalled() // not later either
  expect(docs()).toHaveAttribute('aria-disabled', 'false')
  // As when another device sends something.
  api.chooseChatLine.mockResolvedValue({ pressed: false, reason: 'busy' })
  fireEvent.click(docs())
  await passes(300)
  expect(screen.getByText(/on its way to this session, so nothing was chosen/)).toBeInTheDocument()
})

it.each(['menu', 'page'] as const)('says why any other %s takes no tap yet', async (hold) => {
  const text = `${'▔'.repeat(80)}\n  Settings\n\n  ❯ 1. One\n    2. Two\n\n  esc to close`
  api.getAgentScreen.mockResolvedValue({ hold, text, reading: 'r.1' })
  const { rerender } = render(<Chat sending />)
  await passes(300)
  const says = screen.getAllByRole('status')[0]
  expect(says).toHaveTextContent('Opening…')
  fireEvent.click(button(/^Close/))
  // The command has arrived, but what is new still has its moment to be read.
  rerender(<Chat />)
  expect(button(/^Close/)).toHaveAttribute('aria-disabled', 'true')
  expect(says).toHaveTextContent('Opening…')
  expect(screen.queryByText(/This is new/)).toBeNull()
  await passes(900)
  expect(button(/^Close/)).toHaveAttribute('aria-disabled', 'false')
  expect(says).toBeEmptyDOMElement()
  expect(api.pressChatKey).not.toHaveBeenCalled()
})

// Without a connection a message can seem to be on its way for long after the daemon was done with it.
it('lets a request be answered while a message is on its way', async () => {
  api.getAgentScreen.mockResolvedValue({ hold: 'request', text: `● Bash(ls)\n${'─'.repeat(80)}\n  Do you want to proceed?\n  ❯ 1. Yes\n    2. No\n\n  Esc to cancel`, reading: 'r.1' })
  api.pressChatKey.mockResolvedValueOnce({ pressed: false, reason: 'busy' })
  render(<Chat sending />)
  await passes(1100)
  const usable = () => [/Yes$/, /No$/, /^Cancel/].forEach((name) => expect(button(name)).toHaveAttribute('aria-disabled', 'false'))
  usable()
  expect(screen.queryByText('Opening…')).toBeNull()
  fireEvent.click(button(/Yes$/))
  await passes(300)
  expect(screen.getByText(/on its way to this session, so nothing was chosen/)).toBeInTheDocument()
  usable()
  fireEvent.click(button(/Yes$/))
  await passes(300)
  expect(api.pressChatKey.mock.calls.map(([, key]) => key)).toEqual(['1', '1'])
  expect(screen.queryByText(/on its way to this session/)).toBeNull()
})

it('says that the agent waits behind the menu', async () => {
  api.getAgentScreen.mockResolvedValue({ ...shows(LIST), waits: true })
  render(<Chat />)
  await passes(1100)
  expect(screen.getByRole('region', { name: 'MCP servers' })).toHaveTextContent('waits for an answer behind this menu')
})

it('draws the servers again when only they changed, and opens none that looks like another', async () => {
  await opens(LIST)
  const text = shows(LIST).text
  api.getAgentScreen.mockResolvedValue({ ...shows(LIST), text, servers: { kind: 'list', servers: [{ name: 'a-long…', state: 'on' }, { name: 'a-long…', state: 'on' }], notes: ['Some names are cut off alike'] } })
  await passes(2100)
  expect(screen.getAllByText('a-long…')).toHaveLength(2)
  expect(screen.queryByRole('button', { name: /a-long/ })).toBeNull()
  expect(screen.getByText(/cut off alike/)).toBeInTheDocument()
})

it('shows an answer that has all servers, whose tools come with another command', () => {
  const run = vi.fn()
  const said = { command: '/mcp', text: 'MCP Tools', run: '1' }
  const answer = (servers: ServersPage, sending = false) => <ChatSaid said={{ ...said, servers }} outgoing={sending ? 'sending' : undefined} onRun={run} onClose={() => {}} onTerminal={() => {}} />
  const { rerender } = render(answer({ kind: 'list', servers: [{ name: 'docs', state: 'on', note: '3 tools' }], notes: ['Codex signs in with a browser'], more: '/mcp verbose' }))
  expect(screen.getByText('docs')).toBeInTheDocument()
  expect(screen.getByText(/signs in with a browser/)).toBeInTheDocument()
  const list: ServersPage = { kind: 'list', servers: [{ name: 'docs', state: 'on' }], more: '/mcp verbose' }
  // The answer is there before the page knows that /mcp has arrived, and until then nothing else is sent.
  rerender(answer(list, true))
  expect(button('Show tools')).toBeDisabled()
  expect(screen.getByRole('status')).toHaveTextContent('Opening…')
  rerender(answer(list))
  expect(screen.getByRole('status')).toBeEmptyDOMElement()
  fireEvent.click(button('Show tools'))
  expect(run).toHaveBeenCalledWith('/mcp verbose')
  rerender(answer({ kind: 'list', servers: [{ name: 'docs', state: 'on', note: '3 tools', tools: ['read_page'] }] }))
  expect(screen.queryByRole('button', { name: 'Show tools' })).toBeNull()
  expect(screen.getByText('read_page')).toBeInTheDocument()
})

it('says that the agent still asks its servers', () => {
  const said = { command: '/mcp', text: '', run: '1', servers: { kind: 'loading' } as ServersPage }
  render(<ChatSaid said={said} onRun={() => {}} onClose={() => {}} onTerminal={() => {}} />)
  expect(screen.getByRole('region', { name: 'MCP servers' })).toHaveTextContent('Waiting for the servers to answer')
  expect(screen.queryByRole('button', { name: 'Show tools' })).toBeNull()
  expect(button('Close')).toBeEnabled()
})

it('gives time to read what counts for other sessions, also after a tap that led there', async () => {
  await opens(LIST)
  api.getAgentScreen.mockResolvedValue(shows(SERVER))
  fireEvent.click(button(/^docs/))
  await passes(300)
  api.chooseChatLine.mockClear()
  expect(button('Disable in this project')).toHaveAttribute('aria-disabled', 'true')
  fireEvent.click(button('Disable in this project'))
  expect(api.chooseChatLine).not.toHaveBeenCalled()
  expect(button('View tools')).toHaveAttribute('aria-disabled', 'false')
  await passes(1000)
  fireEvent.click(button('Disable in this project'))
  expect(api.chooseChatLine).toHaveBeenCalledExactlyOnceWith('s1', 'Disable in this project', expect.anything())
})
