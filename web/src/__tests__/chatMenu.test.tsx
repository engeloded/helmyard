import { act, cleanup, fireEvent, render, screen, within } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { ChatCommand, ServersPage } from '@/api/types'
import { ChatView } from '@/components/chat/ChatView'

const api = vi.hoisted(() => ({
  getChat: vi.fn(), getChatEntry: vi.fn(), getAgentScreen: vi.fn(), sendChatMessage: vi.fn(), getChatCommands: vi.fn(), pressChatKey: vi.fn(), getContextLimit: vi.fn(),
}))
vi.mock('@/api/client', () => api)
let mockTouch = true
vi.mock('@/lib/useCoarsePointer', () => ({ useCoarsePointer: () => mockTouch }))

const COMMANDS: ChatCommand[] = [
  { name: '/mcp', description: 'Manage MCP servers', rule: 'first', shows: true },
  { name: '/compact', description: 'Summarize the conversation', hint: '[what to keep]', rule: 'first', loses: true },
  { name: '/hooks', description: 'View hooks', shows: true },
  { name: '/init', description: 'Write a guide to this folder' },
  { name: '/fast', description: 'Toggle fast mode', rule: 'default' },
  { name: '/model', description: 'Switch model', rule: 'model' },
  { name: '/effort', description: 'Set the effort', rule: 'model' },
  { name: '/fork', description: 'Copy this conversation into a new session', rule: 'ask' },
  { name: '/diff', description: 'show git diff', rule: 'elsewhere' },
  { name: '/exit', description: 'Exit the CLI', rule: 'terminal' },
  { name: '/ship', description: 'Ship it', skill: true },
]
const PAGE = '\n────────\n  Version 2.1\n────\n  1. No choice\n\n────────\n'
const nothing = { hold: '', text: '' }
let n = 0
const show = async () => {
  api.getChat.mockResolvedValue({ conversation: 'c~1', entries: [{ id: '1.0', kind: 'user', at: '2026-01-01T12:00:00Z', text: 'go' }], newer: 'c~1~20', turn: 'ended' })
  render(<ChatView sessionId={`menu${++n}`} state="running" canWrite onTerminal={() => {}} />)
  await act(() => vi.advanceTimersByTimeAsync(0))
}
const click = (el: HTMLElement) => act(async () => void fireEvent.click(el))
const button = (name: string | RegExp) => screen.getByRole('button', { name })
const box = () => screen.getByRole<HTMLTextAreaElement>('textbox', { name: 'Message' })
const write = (text: string) => act(async () => void fireEvent.change(box(), { target: { value: text, selectionStart: text.length } }))
const names = () => within(screen.getByRole('dialog')).getAllByRole('button').map((b) => b.textContent ?? '')

beforeEach(() => {
  mockTouch = true
  vi.useFakeTimers()
  vi.stubGlobal('ResizeObserver', class { observe() {} unobserve() {} disconnect() {} })
  Object.values(api).forEach((f) => f.mockReset())
  api.getAgentScreen.mockResolvedValue(nothing)
  api.getChatCommands.mockResolvedValue({ commands: COMMANDS })
  api.sendChatMessage.mockResolvedValue({ id: '', outcome: 'delivered' })
})
afterEach(() => {
  cleanup()
  localStorage.clear()
  vi.useRealTimers()
  vi.unstubAllGlobals()
})

describe('the menu of commands', () => {
  it.each([[[]], [[{ name: '/ship', skill: true }]]])('says so when the commands of the agent itself are not known', async (commands) => {
    api.getChatCommands.mockResolvedValue({ commands })
    await show()
    await click(button('Commands'))
    expect(screen.getByText(/own commands could not be read/)).toBeInTheDocument()
  })

  it('has the common ones on top, the others folded, and none that is not for Chat', async () => {
    await show()
    expect(api.getChatCommands).not.toHaveBeenCalled()
    await click(button('Commands'))
    expect(names().slice(0, 4).map((t) => t.replace(/[A-Z].*/, ''))).toEqual(['/mcp', '/compact', '', ''])
    expect(screen.queryByText('/hooks')).toBeNull()
    await click(button(/^Commands ?3$/))
    expect(screen.getByText('/hooks')).toBeInTheDocument()
    for (const name of ['/exit', '/fork', '/diff', '/model', '/effort']) expect(screen.queryByText(name)).toBeNull()
    fireEvent.change(screen.getByRole('searchbox'), { target: { value: 'ship' } })
    expect(screen.getByText('/ship')).toBeInTheDocument()
    expect(screen.queryByText('/mcp')).toBeNull()
    expect(api.sendChatMessage).not.toHaveBeenCalled()
  })

  it('shows the skills while the others are being read, and then all', async () => {
    api.getChatCommands.mockResolvedValue({ commands: COMMANDS.filter((c) => c.skill), loading: true })
    await show()
    await click(button('Commands'))
    expect(screen.getByText('Loading commands…')).toBeInTheDocument()
    expect(button(/^Skills/)).toBeInTheDocument()
    api.getChatCommands.mockResolvedValue({ commands: COMMANDS })
    await act(() => vi.advanceTimersByTimeAsync(2000))
    expect(screen.queryByText('Loading commands…')).toBeNull()
    expect(screen.getByText('/mcp')).toBeInTheDocument()
    await act(() => vi.advanceTimersByTimeAsync(10_000))
    expect(api.getChatCommands).toHaveBeenCalledTimes(2)
  })

  it('runs one, and leaves what is written in the box', async () => {
    await show()
    await write('half a thought')
    await click(button('Commands'))
    await click(button(/^\/mcp/))
    expect(api.sendChatMessage).toHaveBeenCalledExactlyOnceWith(`menu${n}`, { id: expect.any(String), text: '/mcp', photos: [] })
    expect(box()).toHaveValue('half a thought')
    expect(screen.queryByRole('dialog')).toBeNull()
  })

  it('asks before one that gives something up, and says that it uses tokens', async () => {
    await show()
    await click(button('Commands'))
    await click(button(/^\/compact/))
    expect(api.sendChatMessage).not.toHaveBeenCalled()
    expect(screen.getByText(/uses tokens/)).toBeInTheDocument()
    await click(button('Run /compact'))
    expect(api.sendChatMessage).toHaveBeenCalledOnce()
  })

  it.each(['/init', '/ship'])('leaves it to the user to send %s, which can start a turn', async (name) => {
    await show()
    await click(button('Commands'))
    fireEvent.change(screen.getByRole('searchbox'), { target: { value: name } })
    await click(button(new RegExp(`^${name}`)))
    await act(() => vi.advanceTimersByTimeAsync(500))
    expect(screen.queryByRole('dialog')).toBeNull()
    expect(box()).toHaveValue(`${name} `)
    expect(box()).toHaveFocus()
    expect(api.sendChatMessage).not.toHaveBeenCalled()
  })

  it('says of one that it counts for new sessions too, and sends it when the user is sure', async () => {
    await show()
    await click(button('Commands'))
    fireEvent.change(screen.getByRole('searchbox'), { target: { value: 'fast' } })
    await click(button(/^\/fast/))
    expect(api.sendChatMessage).not.toHaveBeenCalled()
    expect(screen.getByText('This also counts for new sessions, not only for this one.')).toBeInTheDocument()
    await click(button('Run /fast'))
    expect(api.sendChatMessage).toHaveBeenCalledExactlyOnceWith(`menu${n}`, { id: expect.any(String), text: '/fast', photos: [], sure: true })
  })

  it('sends nothing while the agent works', async () => {
    await show()
    await click(button('Commands'))
    await click(button(/^\/compact/))
    api.getChat.mockResolvedValue({ conversation: 'c~1', entries: [{ id: '2.0', kind: 'user', at: '2026-01-01T12:01:00Z', text: 'more' }], newer: 'c~1~30', turn: 'running' })
    await act(() => vi.advanceTimersByTimeAsync(5000))
    expect(button('Run /compact')).toBeDisabled()
    await click(button('Back'))
    for (const name of [/^\/compact/, /^\/mcp/]) expect(button(name)).toBeDisabled()
    fireEvent.change(screen.getByRole('searchbox'), { target: { value: '/' } })
    expect(button(/^\/fast/)).toBeDisabled()
    expect(button(/^\/ship/)).toBeEnabled() // it only goes into the box
  })

  it('puts a skill before the text in the box', async () => {
    await show()
    await write('the bike fix')
    await click(button('Commands'))
    await click(button(/^Skills/))
    await click(button(/^\/ship/))
    expect(box()).toHaveValue('/ship the bike fix')
    expect(api.sendChatMessage).not.toHaveBeenCalled()
  })

  it('is used with the keys alone', async () => {
    mockTouch = false
    await show()
    const open = async () => {
      fireEvent.keyDown(button('Commands'), { key: 'Enter' })
      await act(() => vi.advanceTimersByTimeAsync(0))
      fireEvent.change(screen.getByRole('searchbox'), { target: { value: 'fast' } })
      act(() => screen.getByRole('searchbox').focus())
    }
    const key = (name: string, shiftKey = false) => act(async () => void fireEvent.keyDown(document.activeElement!, { key: name, shiftKey }))
    const item = (name: RegExp) => screen.getByRole('menuitem', { name })
    await open()
    fireEvent.change(screen.getByRole('searchbox'), { target: { value: 'hook' } })
    for (const [down, up] of [['ArrowDown', 'ArrowUp'], ['Tab', 'Tab'], ['Enter', 'ArrowUp']]) {
      await key(down)
      expect(item(/hooks/)).toHaveFocus()
      await key(up, up === 'Tab')
      expect(screen.getByRole('searchbox')).toHaveFocus()
    }
    fireEvent.change(screen.getByRole('searchbox'), { target: { value: 'mode' } })
    await key('ArrowDown')
    await key('Enter')
    expect(button('Back')).toHaveFocus() // a key that is held down confirms nothing
    await key('ArrowUp')
    expect(button('Run /fast')).toHaveFocus()
    expect(api.sendChatMessage).not.toHaveBeenCalled()

    await key('Escape')
    await act(() => vi.advanceTimersByTimeAsync(500))
    expect(screen.queryByRole('menu')).toBeNull()
    expect(button('Commands')).toHaveFocus()

    await open()
    fireEvent.change(screen.getByRole('searchbox'), { target: { value: 'hook' } })
    await key('ArrowDown')
    await key('Enter')
    expect(api.sendChatMessage).toHaveBeenCalledOnce()
    await act(() => vi.advanceTimersByTimeAsync(500))

    await open()
    fireEvent.change(screen.getByRole('searchbox'), { target: { value: 'ship' } })
    await key('ArrowDown')
    await key('Enter')
    await act(() => vi.advanceTimersByTimeAsync(500))
    expect(box()).toHaveFocus()
    expect(box()).toHaveValue('/ship ')
  })
})

describe('the button for photos', () => {
  const asPhone = (width: number) => vi.stubGlobal('matchMedia', (query: string) => ({ matches: width <= Number(/max-width: (\d+)/.exec(query)?.[1] ?? 0), addEventListener() {}, removeEventListener() {} }))
  const buttons = () => within(box().parentElement!).getAllByRole('button').map((b) => b.getAttribute('aria-label') ?? b.textContent)

  it('is in the menu on a phone, and beside the model once the text has a row of its own', async () => {
    asPhone(390)
    await show()
    expect(screen.queryByRole('button', { name: 'Add a photo' })).toBeNull()
    const [menu, model, send] = buttons()
    await write('L')
    expect(buttons()).toEqual([menu, model, 'Add a photo', send])
    const picker = vi.spyOn(screen.getByLabelText<HTMLInputElement>('Photos'), 'click')
    await click(button('Add a photo'))
    expect(picker).toHaveBeenCalledOnce()
    await write('')
    expect(buttons()).toEqual([menu, model, send])
    await click(button('Commands'))
    expect(button('Add a photo')).toBeInTheDocument()
  })

  it('stays first where there is room', async () => {
    asPhone(1200)
    await show()
    const before = buttons()
    expect(before[0]).toBe('Add a photo')
    await write('L')
    expect(buttons()).toEqual(before)
  })
})

describe('a command typed by hand', () => {
  it('is confirmed first, in the words of the agent', async () => {
    api.sendChatMessage.mockResolvedValueOnce({ id: '', outcome: 'refused', reason: 'unsure' })
    await show()
    await write('/fork now')
    await click(button('Send'))
    expect(screen.getByText('/fork: Copy this conversation into a new session')).toBeInTheDocument()
    expect(box()).toHaveValue('/fork now')
    await click(button('Run /fork'))
    expect(api.sendChatMessage).toHaveBeenLastCalledWith(`menu${n}`, { id: expect.any(String), text: '/fork now', photos: [], sure: true })
    expect(box()).toHaveValue('')
  })

  it('is confirmed first when it counts for new sessions too', async () => {
    api.sendChatMessage.mockResolvedValueOnce({ id: '', outcome: 'refused', reason: 'default' })
    await show()
    await write('/fast on')
    await click(button('Send'))
    expect(screen.getByText(/also counts for new sessions/)).toBeInTheDocument()
    await click(button('Run /fast'))
    expect(api.sendChatMessage).toHaveBeenLastCalledWith(`menu${n}`, { id: expect.any(String), text: '/fast on', photos: [], sure: true })
  })

  it('is not offered when it is for Terminal, and says so when it is sent', async () => {
    api.sendChatMessage.mockResolvedValueOnce({ id: '', outcome: 'refused', reason: 'terminal' })
    await show()
    await write('/e')
    expect(screen.queryByRole('option', { name: /exit/ })).toBeNull()
    await write('/exit')
    await click(button('Send'))
    expect(screen.getByText(/Use it in Terminal/)).toBeInTheDocument()
    expect(button('Open Terminal')).toBeInTheDocument()
  })
})

describe('what a command leaves on the screen', () => {
  it('can be closed from the menu only where one key does it', async () => {
    api.sendChatMessage.mockResolvedValueOnce({ id: '', outcome: 'delivered', opened_menu: true })
    await show()
    await write('/mcp')
    const servers = (page: ServersPage) => api.getAgentScreen.mockResolvedValue({ hold: 'menu', text: JSON.stringify(page), reading: 'r1', servers: page })
    await click(button('Send'))
    await write('next')
    servers({ kind: 'server', title: 'docs' })
    await act(() => vi.advanceTimersByTimeAsync(3500))
    await click(button('Commands'))
    const menu = screen.getByRole('dialog')
    expect(within(menu).getByText('Close /mcp first.')).toBeInTheDocument()
    expect(within(menu).queryByRole('button', { name: 'Close it' })).toBeNull() // Esc would only go back there
    servers({ kind: 'list' })
    await act(() => vi.advanceTimersByTimeAsync(2100))
    expect(within(menu).getByRole('button', { name: 'Close it' })).toBeInTheDocument()
  })

  it('is a card to read and to close', async () => {
    api.sendChatMessage.mockResolvedValueOnce({ id: '', outcome: 'delivered', opened_menu: true })
    await show()
    await write('/status')
    api.getAgentScreen.mockResolvedValue({ hold: 'page', text: PAGE, reading: 'r1' })
    await click(button('Send'))
    await act(() => vi.advanceTimersByTimeAsync(3500))
    const card = screen.getByRole('region', { name: '/status' })
    expect(card).toHaveTextContent('Version 2.1')
    expect(card).toHaveTextContent('1. No choice')
    // The frame is left out, and a line within is cut instead of wrapped.
    expect(card.querySelectorAll('[data-rule]')).toHaveLength(1)
    expect(card.querySelector('[data-rule]')).toHaveClass('overflow-hidden', 'whitespace-pre')
    expect(within(card).getAllByRole('button').map((b) => b.textContent)).toEqual(['', '', '', '', 'CloseEsc', 'Open Terminal'])

    api.pressChatKey.mockResolvedValue({ pressed: false, reason: 'stays' })
    await click(within(card).getByRole('button', { name: 'Close' }))
    await act(() => vi.advanceTimersByTimeAsync(300))
    expect(api.pressChatKey).toHaveBeenCalledExactlyOnceWith(`menu${n}`, 'Escape', { seen: PAGE, reading: 'r1' }) // as the agent drew it
    expect(card).toHaveTextContent(/Close it in Terminal/)
    expect(within(card).queryByRole('button', { name: 'Close' })).toBeNull()
  })

  // As /usage does while it reads all sessions.
  it('keeps its buttons in use while the page draws itself anew, and closes it', async () => {
    const page = (n: number) => `${'▔'.repeat(80)}\n  Settings  Status  Usage\n\n  Scanning ${n}   ↓`
    let n = 0
    api.sendChatMessage.mockResolvedValueOnce({ id: '', outcome: 'delivered', opened_menu: true })
    api.pressChatKey.mockResolvedValue({ pressed: true })
    await show()
    await write('/usage')
    await click(button('Send'))
    await write('next')
    api.getAgentScreen.mockImplementation(async () => ({ hold: 'page', text: page(n++), reading: `r${n}` }))
    await act(() => vi.advanceTimersByTimeAsync(3500))
    const card = screen.getByRole('region', { name: '/usage' })
    for (let i = 0; i < 6; i++) {
      await act(() => vi.advanceTimersByTimeAsync(350))
      for (const name of ['Left, to switch', 'Right, to switch', 'Close']) expect(within(card).getByRole('button', { name })).toHaveAttribute('aria-disabled', 'false')
    }
    // The finger goes down on one look at the page, and up on the next.
    const right = within(card).getByRole('button', { name: 'Right, to switch' })
    fireEvent.pointerDown(right)
    await act(() => vi.advanceTimersByTimeAsync(700))
    await click(right)
    expect(api.pressChatKey).toHaveBeenLastCalledWith(expect.any(String), 'Right', expect.anything())
    await act(() => vi.advanceTimersByTimeAsync(300))

    // The menu is off meanwhile. It says why, and closes the page.
    await click(button('Commands'))
    const menu = screen.getByRole('dialog')
    expect(within(menu).getByText('Close /usage first.')).toBeInTheDocument()
    expect(within(menu).getByRole('button', { name: /^\/mcp/ })).toBeDisabled()
    await click(within(menu).getByRole('button', { name: 'Close it' }))
    expect(api.pressChatKey).toHaveBeenLastCalledWith(expect.any(String), 'Escape', expect.anything())
    api.getAgentScreen.mockResolvedValue(nothing)
    await act(() => vi.advanceTimersByTimeAsync(1000))
    expect(within(menu).getByRole('button', { name: /^\/mcp/ })).toBeEnabled()
    expect(within(menu).queryByText(/first\./)).toBeNull()
  })

  it('says beside a draft that the page has to be closed first', async () => {
    await show()
    await write('next')
    api.getAgentScreen.mockResolvedValue({ hold: 'page', text: 'Version 2.1', reading: 'r1' })
    await act(() => vi.advanceTimersByTimeAsync(6000))
    expect(screen.getByText('Close what is open on the agent’s screen first.')).toBeInTheDocument()
    expect(box()).toHaveValue('next')
  })

  it('shows text that is not in the conversation, until it is closed', async () => {
    api.getAgentScreen.mockResolvedValue({ ...nothing, said: { command: '/mcp', text: '• docs: connected', run: 'a' } })
    await show()
    const card = screen.getByRole('region', { name: '/mcp' })
    expect(card).toHaveTextContent('docs: connected')
    expect(box()).toBeInTheDocument()
    await click(within(card).getByRole('button', { name: 'Close' }))
    await act(() => vi.advanceTimersByTimeAsync(2100))
    expect(screen.queryByRole('region', { name: '/mcp' })).toBeNull()

    // The same answer to the same command, sent again.
    api.getAgentScreen.mockResolvedValue({ ...nothing, said: { command: '/mcp', text: '• docs: connected', run: 'b', cut: true } })
    await act(() => vi.advanceTimersByTimeAsync(2100))
    expect(screen.getByRole('region', { name: '/mcp' })).toHaveTextContent('Only the last part is shown')
  })
})

it('says that the terminal is too low, keeps the text and presses nothing', async () => {
  await show()
  await write('fix the door')
  api.getAgentScreen.mockResolvedValue({ hold: 'low', text: '' })
  await act(() => vi.advanceTimersByTimeAsync(4100))
  const card = within(screen.getByRole('region', { name: 'The terminal is too low' }))
  expect(card.getByText(/^A terminal that is open for this session has too few rows .* Make that terminal larger or close it\./)).toBeInTheDocument()
  expect(card.getAllByRole('button').map((b) => b.textContent)).toEqual(['Open Terminal'])
  expect(screen.getByText('The terminal is too low to show the agent’s message box. Make it larger or close it, then send.')).toBeInTheDocument()
  expect(box()).toHaveValue('fix the door')
  expect(button('Send')).toBeDisabled()
  for (const key of ['Escape', 'Enter', '1']) fireEvent.keyDown(document.body, { key })
  expect(api.pressChatKey).not.toHaveBeenCalled()
  api.getAgentScreen.mockResolvedValue(nothing)
  await act(() => vi.advanceTimersByTimeAsync(2100))
  expect(screen.queryByRole('region', { name: 'The terminal is too low' })).toBeNull()
  expect(button('Send')).toBeEnabled()
  expect(box()).toHaveValue('fix the door')
})

it('shows a request that it cannot read, without a button that could answer it', async () => {
  await show()
  api.getAgentScreen.mockResolvedValue({ hold: 'request', text: `${'─'.repeat(60)}\n  May it do this new thing?`, reading: 'r.1', cut: true, unread: true })
  await act(() => vi.advanceTimersByTimeAsync(4100))
  expect(screen.getByText('May it do this new thing?')).toBeInTheDocument()
  expect(screen.getByText('Chat does not know this kind of question, so it cannot answer it. Read it in Terminal and answer there.')).toBeInTheDocument()
  expect(button('Answer in Terminal')).toBeEnabled()
  for (const name of ['Close', 'Cancel']) expect(screen.queryByRole('button', { name })).toBeNull()
  for (const key of ['Escape', 'Enter', '1']) fireEvent.keyDown(document.body, { key })
  expect(api.pressChatKey).not.toHaveBeenCalled()
})

it('offers no key for a request of which nothing can be told', async () => {
  await show()
  api.getAgentScreen.mockResolvedValue({ hold: 'request', text: '' })
  await act(() => vi.advanceTimersByTimeAsync(4100))
  expect(screen.getByRole('button', { name: /Terminal$/ })).toBeEnabled()
  for (const name of ['Close', 'Cancel']) expect(screen.queryByRole('button', { name })).toBeNull()
  for (const key of ['Escape', 'Enter', '1']) fireEvent.keyDown(document.body, { key })
  expect(api.pressChatKey).not.toHaveBeenCalled()
})
