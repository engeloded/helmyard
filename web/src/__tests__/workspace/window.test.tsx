import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { Link, Outlet, RouterProvider, createBrowserHistory, createRootRoute, createRoute, createRouter } from '@tanstack/react-router'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { FromPane } from '@/lib/workspace/messages'
import { make, resetWorld, snapshotOf, waitOf, world } from '../homeWorld'
import { stubScreen } from '../screen'

// The window with its tabs and panes. The frames load nothing here, so the tests speak for them.

vi.mock('@/routes/shellContext', async () => {
  const { world } = await import('../homeWorld')
  return { useShell: () => ({ snapshot: world.snapshot, healthz: world.healthz, toast: world.toast, servers: [] }) }
})
vi.mock('@/pwa/registerSW', () => ({ onAlertAsked: (ask: (url: string) => boolean) => ((alerts.ask = ask), () => {}) }))
const alerts = vi.hoisted(() => ({ ask: (_: string): boolean => false }))

import { SidebarSplitMenu } from '@/components/workspace/TabButtons'
import { TabBar } from '@/components/workspace/TabBar'
import { Workspace } from '@/components/workspace/Workspace'
import { useWorkspace } from '@/hooks/useWorkspace'
import { AUTH_INVALID_EVENT } from '@/api/client'
import { PAGE, setEdits } from '@/lib/workspace/edits'
import { startWith } from '@/lib/workspace/state'
import { getWorkspace, setWorkspace } from '@/lib/workspace/store'

const calls = { palette: vi.fn(), resume: vi.fn(), onNew: vi.fn() }
let stop = () => {}

function Shell() {
  const { canSplit, isActive, desk, question } = useWorkspace({ toast: world.toast, openPalette: calls.palette, openResume: calls.resume })
  return (
    <>
      <nav>
        <Link to="/history">History</Link>
        <Link to="/sessions/$sessionId" params={{ sessionId: 'a' }}>Session a</Link>
      </nav>
      {question}
      {(isActive || canSplit) && <TabBar desk={desk} />}
      {isActive ? <Workspace desk={desk} onNew={calls.onNew} /> : <main id="main-content" tabIndex={-1}><SidebarSplitMenu /><Outlet /></main>}
    </>
  )
}

async function show(path = '/sessions/a') {
  window.history.pushState(null, '', path)
  const root = createRootRoute({ component: Shell })
  const at = (to: string) => createRoute({ getParentRoute: () => root, path: to, component: () => <p>page {to}</p> })
  const history = createBrowserHistory()
  const router = createRouter({ routeTree: root.addChildren([at('/'), at('/history'), at('/pulls'), at('/settings'), at('/settings/$section'), at('/login'), at('/sessions/$sessionId')]), history })
  const { unmount } = render(<RouterProvider router={router} />)
  stop = () => {
    unmount()
    history.destroy()
  }
  await screen.findByText(/^page/)
  return router
}

const key = (code: string, target: Element | Window = window) => fireEvent.keyDown(target, { code, key: code, altKey: true, shiftKey: true })
const frames = () => screen.queryAllByTitle(/.*/).filter((element): element is HTMLIFrameElement => element instanceof HTMLIFrameElement)
const names = () => frames().map((frame) => frame.title)
const paneId = (frame: HTMLIFrameElement) => Number(frame.name.split('-').at(-1))
const say = (frame: HTMLIFrameElement, message: FromPane) =>
  act(async () => void window.dispatchEvent(new MessageEvent('message', { data: { from: 'sessionbay', ...message }, origin: window.location.origin, source: frame.contentWindow })))
const picker = () => screen.getByRole('combobox')
const pick = async (words: string) => {
  fireEvent.change(picker(), { target: { value: words } })
  await act(async () => void fireEvent.keyDown(picker(), { key: 'Enter' }))
}
const told = () => world.toast.mock.calls.map(([message]) => (message as { title: string }).title)
const tabs = () => within(screen.getByRole('list', { name: 'Tabs' })).getAllByRole('listitem')

/** Session a on the left and b on the right. */
async function split() {
  const router = await show()
  key('KeyD')
  await screen.findByRole('combobox')
  await pick('boat')
  await waitFor(() => expect(names()).toEqual(['Photo import', 'Boat house']))
  return router
}

beforeEach(() => {
  stubScreen(1440)
  // Nothing has a size here, and a pane without one has no room for another.
  vi.spyOn(Element.prototype, 'clientWidth', 'get').mockReturnValue(1400)
  vi.spyOn(Element.prototype, 'clientHeight', 'get').mockReturnValue(900)
  sessionStorage.clear()
  resetWorld()
  setWorkspace(startWith('/'))
  world.healthz = { ...world.healthz!, editor: { installed: true, running: true } }
  world.snapshot = snapshotOf([make({ id: 'a', label: 'Photo import' }), make({ id: 'b', label: 'Boat house' }), make({ id: 'c', label: 'Third' })])
  Object.values(calls).forEach((call) => call.mockReset())
})
afterEach(() => {
  stop()
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
})

describe('a window with tabs and panes', () => {
  it('is the page by itself until the first split', async () => {
    await show()
    expect(frames()).toHaveLength(0)
    expect(within(tabs()[0]).getByRole('button', { name: 'Tab 1' })).toHaveAttribute('aria-current', 'true')
    fireEvent.pointerDown(screen.getByRole('button', { name: 'Split this view' }), { button: 0 })
    fireEvent.click(await screen.findByRole('menuitem', { name: /Split down/ }))
    expect(await screen.findByRole('combobox')).toBeInTheDocument()
    expect(screen.queryByText(/^page/)).toBeNull()
    expect(frames().map((frame) => frame.getAttribute('src'))).toEqual(['/sessions/a'])
    expect(sessionStorage.getItem('sessionbay-workspace')).toContain('/sessions/a')
  })

  it('asks in a new pane, those that wait first, and opens what is chosen', async () => {
    world.snapshot = { ...world.snapshot!, needs_you: [waitOf({ ledger_id: 'c', name: 'Third' })] }
    await show()
    key('KeyD')
    await screen.findByRole('combobox')
    expect(screen.getAllByRole('option').map((option) => option.textContent)).toEqual([
      expect.stringContaining('Third'), expect.stringMatching(/Photo import.*Open, moves here/), expect.stringContaining('Boat house'),
      expect.stringContaining('Overview'), 'History', expect.stringContaining('Editor'), 'Settings', 'New session',
    ])
    expect(screen.getAllByRole('option')[0]).toHaveTextContent('Needs you')
    fireEvent.keyDown(picker(), { key: 'ArrowUp' })
    expect(screen.getByRole('option', { selected: true })).toHaveTextContent('New session')
    fireEvent.keyDown(picker(), { key: 'Enter' })
    expect(calls.onNew).toHaveBeenCalledTimes(1)
    fireEvent.change(picker(), { target: { value: 'zzz' } })
    expect(screen.getByText('Nothing has that name.')).toBeInTheDocument()
    fireEvent.change(picker(), { target: { value: '' } })
    await act(async () => void fireEvent.click(screen.getByRole('option', { name: /Third/ })))
    // Where its question is answered.
    expect(frames()[1].getAttribute('src')).toBe('/sessions/c?view=chat')
  })

  it.each([
    ['settings', '/settings'],
    ['pull requests', '/pulls'],
    ['tasks', '/tasks'],
    ['history', '/history'],
    ['editor', '/editor?folder=%2Fhome%2Fu'],
  ])('opens %s in the new pane with tools enabled', async (name, href) => {
    world.healthz = { ...world.healthz!, github: 'on', tasks: 'jira' }
    await show()
    key('KeyD')
    await screen.findByRole('combobox')
    await pick(name)
    expect(frames().map((frame) => frame.getAttribute('src'))).toEqual(['/sessions/a', href])
  })

  it('omits unavailable tools even when searched for', async () => {
    world.healthz = { ...world.healthz!, github: 'off', editor: { installed: false, running: false } }
    await show()
    key('KeyD')
    await screen.findByRole('combobox')
    for (const name of ['Pull requests', 'Tasks', 'Editor']) {
      fireEvent.change(picker(), { target: { value: name } })
      expect(screen.queryByRole('option')).toBeNull()
    }
  })

  it('has the address and the title of the pane in use, and sends it where a link leads', async () => {
    const router = await split()
    expect(router.state.location.href).toBe('/sessions/b')
    await say(frames()[1], { kind: 'title', title: 'Boat house' })
    await waitFor(() => expect(document.title).toBe('Boat house · SessionBay'))
    const post = vi.spyOn(frames()[1].contentWindow!, 'postMessage')
    await act(async () => void fireEvent.click(screen.getByRole('link', { name: 'History' })))
    expect(post).toHaveBeenCalledWith({ from: 'sessionbay', kind: 'go', href: '/history', replace: false }, window.location.origin)
    await waitFor(() => expect(router.state.location.href).toBe('/history'))
    await waitFor(() => expect(names()).toEqual(['Photo import', 'History']))
    expect(tabs()[0]).toHaveTextContent('Tab 12 panes')
    // Code of the app that goes somewhere is sent there too.
    await act(async () => router.history.push('/sessions/c'))
    expect(post).toHaveBeenLastCalledWith(expect.objectContaining({ kind: 'go', href: '/sessions/c' }), window.location.origin)
    // One that is open already is gone to.
    await act(async () => void fireEvent.click(screen.getByRole('link', { name: 'Session a' })))
    await waitFor(() => expect(router.state.location.href).toBe('/sessions/a'))
    expect(names()).toEqual(['Photo import', 'Third'])
  })

  it('hears its panes: where they are, what they open and what they ask of it', async () => {
    const router = await split()
    const [left, right] = frames()
    await say(left, { kind: 'focus' })
    await waitFor(() => expect(router.state.location.href).toBe('/sessions/a'))
    expect(tabs()[0]).toHaveTextContent('Tab 12 panes')
    await say(left, { kind: 'at', href: '/sessions/a?view=chat', stepped: false })
    await waitFor(() => expect(router.state.location.href).toBe('/sessions/a?view=chat'))
    await say(right, { kind: 'at', href: '/history', stepped: true })
    await waitFor(() => expect(router.state.location.href).toBe('/history'))
    await say(right, { kind: 'open', href: '/sessions/c', place: 'tab' })
    expect(tabs()).toHaveLength(2)
    await say(right, { kind: 'action', action: 'palette' })
    await say(right, { kind: 'action', action: 'resume' })
    expect([calls.palette.mock.calls.length, calls.resume.mock.calls.length]).toEqual([1, 1])
    const login = vi.fn()
    window.addEventListener(AUTH_INVALID_EVENT, login, { once: true })
    await say(right, { kind: 'action', action: 'login' })
    expect(login).toHaveBeenCalledTimes(1)
    expect(alerts.ask('/sessions/c')).toBe(true)
    expect(alerts.ask('/sessions/z')).toBe(false)
  })

  it('tells a page that has loaded its place, and where it belongs', async () => {
    await split()
    const [left, right] = frames()
    const post = vi.spyOn(right.contentWindow!, 'postMessage')
    await say(right, { kind: 'ready', href: '/history' })
    expect(post).toHaveBeenCalledWith({ from: 'sessionbay', kind: 'place', many: true, enlarged: false, focused: true, shown: true, idle: expect.arrayContaining(['right', 'tab 2']), others: ['/sessions/a'] }, window.location.origin)
    expect(post).toHaveBeenCalledWith({ from: 'sessionbay', kind: 'go', href: '/sessions/b', replace: true }, window.location.origin)
    await say(left, { kind: 'command', command: 'enlarge' })
    expect(post).toHaveBeenLastCalledWith(expect.objectContaining({ kind: 'place', focused: false }), window.location.origin)
  })

  it('never has the same view of a session twice', async () => {
    await split()
    const [left, right] = frames()
    await say(left, { kind: 'at', href: '/sessions/a?view=terminal', stepped: false })
    const post = vi.spyOn(right.contentWindow!, 'postMessage')
    await say(right, { kind: 'at', href: '/sessions/a?view=terminal', stepped: true })
    expect(post).toHaveBeenCalledWith(expect.objectContaining({ kind: 'go', href: '/', replace: true }), window.location.origin)
    expect(getWorkspace().panes[paneId(right)].href).toBe('/')
  })

  it('closes and brings back, and never moves a frame in the page', async () => {
    await split()
    const [left] = frames()
    key('KeyW')
    // The one that is left goes on as it is: put elsewhere, it would load anew.
    await waitFor(() => expect(names()).toEqual(['Photo import']))
    expect(frames()[0]).toBe(left)
    expect(screen.queryByRole('button', { name: /^Close the tab/ })).toBeNull()
    expect(sessionStorage.getItem('sessionbay-workspace')).toBeNull()
    expect(told()).toContain('Pane closed. The session keeps running.')
    const undo = world.toast.mock.calls.at(-1)![0] as { action: { onClick: () => void } }
    await act(async () => undo.action.onClick())
    await waitFor(() => expect(names()).toEqual(['Photo import', 'Boat house']))
    // Nothing is left to reopen, and the key is the page's.
    expect(key('KeyZ')).toBe(true)

    const [again] = frames()
    await say(again, { kind: 'command', command: 'to a new tab' })
    expect(tabs()).toHaveLength(2)
    expect(frames()[0]).toBe(again)
    expect(again.isConnected).toBe(true)
  })

  it('opens another window, and gives up the pane for it', async () => {
    const open = vi.fn()
    vi.stubGlobal('open', open)
    await split()
    await say(frames()[1], { kind: 'command', command: 'to a new window' })
    expect(open).toHaveBeenCalledWith('/sessions/b', '_blank', 'noopener')
    await waitFor(() => expect(names()).toEqual(['Photo import']))
    await say(frames()[0], { kind: 'command', command: 'to a new window' })
    await waitFor(() => expect(names()).toEqual(['Overview']))
  })

  it('closes every pane of an ended session, whichever is in use, and brings none back', async () => {
    await split()
    const [left, right] = frames()
    await say(left, { kind: 'focus' })
    await say(left, { kind: 'ended', href: '/sessions/b' })
    await waitFor(() => expect(frames()).toEqual([left]))
    expect(right.isConnected).toBe(false)
    expect(told()).toEqual([])
    // Nothing is there to reopen, so the key is the page's.
    expect(key('KeyZ')).toBe(true)
  })

  it('closes the tab of an ended session that is not in view, and the last pane shows Overview', async () => {
    await split()
    const [left, right] = frames()
    await say(right, { kind: 'command', command: 'to a new tab' })
    await waitFor(() => expect(tabs()).toHaveLength(2))
    fireEvent.click(within(tabs()[0]).getByRole('button', { name: /^Tab 1/ }))
    await say(left, { kind: 'ended', href: '/sessions/b' })
    await waitFor(() => expect(frames()).toEqual([left]))
    await say(left, { kind: 'ended', href: '/sessions/a' })
    await waitFor(() => expect(names()).toEqual(['Overview']))
  })

  it('has tabs with names, a count and a dot, which close', async () => {
    const router = await split()
    fireEvent.click(screen.getByRole('button', { name: 'New tab' }))
    await waitFor(() => expect(tabs()).toHaveLength(2))
    expect(tabs()[0]).toHaveTextContent('Tab 12 panes')
    expect(tabs()[1]).toHaveTextContent('Tab 2')
    fireEvent.doubleClick(within(tabs()[0]).getByRole('button', { name: /^Tab 1/ }))
    const box = screen.getByRole('textbox', { name: 'Name of the tab' })
    fireEvent.change(box, { target: { value: 'Evening' } })
    fireEvent.keyDown(box, { key: 'Enter' })
    expect(tabs()[0]).toHaveTextContent('Evening')
    fireEvent.doubleClick(within(tabs()[0]).getByRole('button', { name: /^Evening/ }))
    fireEvent.keyDown(screen.getByRole('textbox', { name: 'Name of the tab' }), { key: 'Escape' })
    expect(tabs()[0]).toHaveTextContent('Evening')

    fireEvent.doubleClick(within(tabs()[0]).getByRole('button', { name: /^Evening/ }))
    const clear = screen.getByRole('textbox', { name: 'Name of the tab' })
    fireEvent.change(clear, { target: { value: ' ' } })
    fireEvent.blur(clear)
    expect(tabs()[0]).toHaveTextContent('Tab 1')

    key('Digit1')
    await waitFor(() => expect(router.state.location.href).toBe('/sessions/b'))
    key('Digit9')
    fireEvent.click(within(tabs()[1]).getByRole('button', { name: 'Close the tab Tab 2' }))
    await waitFor(() => expect(tabs()).toHaveLength(1))
    expect(told()).toContain('Tab closed. Its sessions keep running.')
    fireEvent(tabs()[0], new MouseEvent('auxclick', { button: 1, bubbles: true }))
    expect(told()).toContain('This is the last tab.')
  })

  it('moves the line between panes by its keys and by the pointer', async () => {
    await split()
    const line = screen.getByRole('separator', { name: 'Width of the panes' })
    fireEvent.keyDown(line, { key: 'ArrowRight' })
    expect(line).toHaveAttribute('aria-valuenow', '53')
    fireEvent.keyDown(line, { key: 'ArrowUp' })
    fireEvent.keyDown(line, { key: 'ArrowRight', shiftKey: true })
    expect(line).toHaveAttribute('aria-valuenow', '53')
    fireEvent.doubleClick(line)
    expect(line).toHaveAttribute('aria-valuenow', '50')
    line.setPointerCapture = vi.fn()
    Object.defineProperty(line.parentElement!, 'clientWidth', { value: 1000, configurable: true })
    fireEvent.pointerDown(line, { button: 0, clientX: 500, pointerId: 1 })
    fireEvent.pointerMove(line, { clientX: 700, pointerId: 1 })
    expect(line).toHaveAttribute('aria-valuenow', '70')
    expect(getWorkspace().tabs[0].tree).toMatchObject({ ratio: 0.5 })
    fireEvent.pointerUp(line, { pointerId: 1 })
    expect(getWorkspace().tabs[0].tree).toMatchObject({ ratio: 0.7 })
  })

  it('says when there is no room for more', async () => {
    await split()
    const stage = document.querySelector('[data-stage]')!
    Object.defineProperty(stage, 'clientWidth', { value: 800 })
    Object.defineProperty(stage, 'clientHeight', { value: 300 })
    key('KeyD')
    expect(told()).toContain('There is no room for another pane here.')
  })

  it('opens a tab or a window from a click with a key', async () => {
    await show('/')
    await act(async () => void fireEvent.click(screen.getByRole('link', { name: 'Session a' }), { ctrlKey: true }))
    expect(tabs()).toHaveLength(2)
    expect(getWorkspace().panes[getWorkspace().tabs[1].focused].href).toBe('/sessions/a')
    // The browser opens the window, and the pane here gives it up.
    await act(async () => void fireEvent.click(screen.getByRole('link', { name: 'Session a' }), { shiftKey: true }))
    await waitFor(() => expect(names()).toEqual(['Overview']))
  })

  it('goes with a narrow window, and comes back with a wide one', async () => {
    stop()
    const wide = stubScreen(1440)
    await split()
    wide.resize(600)
    await screen.findByText(/^page/)
    expect(frames()).toHaveLength(0)
    expect(screen.queryByRole('button', { name: /^New tab$/ })).toBeNull()
    key('KeyD')
    expect(Object.keys(getWorkspace().panes)).toHaveLength(2)
  })

  it('renames a tab by the keys, and from its menu', async () => {
    await split()
    key('KeyT')
    const button = () => within(tabs()[0]).getAllByRole('button')[0]
    button().focus()
    fireEvent.keyDown(button(), { key: 'F2' })
    const box = screen.getByRole('textbox', { name: 'Name of the tab' })
    fireEvent.change(box, { target: { value: 'Evening' } })
    fireEvent.keyDown(box, { key: 'Enter' })
    expect(tabs()[0]).toHaveTextContent('Evening')
    expect(button()).toHaveFocus()
    fireEvent.contextMenu(button())
    fireEvent.click(await screen.findByRole('menuitem', { name: /Rename/ }))
    expect(await screen.findByRole('textbox', { name: 'Name of the tab' })).toHaveFocus()
    fireEvent.keyDown(screen.getByRole('textbox', { name: 'Name of the tab' }), { key: 'Escape' })
    fireEvent.contextMenu(button())
    fireEvent.click(await screen.findByRole('menuitem', { name: 'Close' }))
    await waitFor(() => expect(tabs()).toHaveLength(1))
    // The last one stays.
    fireEvent.contextMenu(button())
    await screen.findByRole('menuitem', { name: /Rename/ })
    expect(screen.queryByRole('menuitem', { name: 'Close' })).toBeNull()
  })

  it('goes to Overview in a new pane, though the address was home while it asked', async () => {
    const router = await show()
    key('KeyD')
    await screen.findByRole('combobox')
    await waitFor(() => expect(router.state.location.href).toBe('/#new-pane'))
    await act(async () => void router.navigate({ to: '/' }))
    await waitFor(() => expect(names()).toEqual(['Photo import', 'Overview']))
    expect(router.state.location.href).toBe('/')
  })

  it('steps back in the pane that got the page of the window', async () => {
    const router = await show('/')
    await act(async () => void fireEvent.click(screen.getByRole('link', { name: 'Session a' })))
    await waitFor(() => expect(router.state.location.href).toBe('/sessions/a'))
    key('KeyD')
    await screen.findByRole('combobox')
    await pick('boat')
    await waitFor(() => expect(names()).toEqual(['Photo import', 'Boat house']))
    act(() => window.history.back())
    await waitFor(() => expect(names()).toEqual(['Overview', 'Boat house']))
  })
})

describe('changes that are not saved', () => {
  const stay = async () => act(async () => void fireEvent.click(await screen.findByRole('button', { name: 'Stay' })))
  const leave = async () => act(async () => void fireEvent.click(await screen.findByRole('button', { name: 'Leave' })))
  const isAsked = () => screen.queryByText('Leave without saving?') !== null
  /** Photo import on the left, and the settings with changes on the right. */
  async function withSettings() {
    await show()
    key('KeyD')
    await screen.findByRole('combobox')
    await pick('settings')
    expect(frames()[1].getAttribute('src')).toBe('/settings')
    await say(frames()[1], { kind: 'edits', within: '/settings' })
  }
  afterEach(() => act(() => [0, 2, 3, 4, 5].forEach((id) => setEdits(id, null))))

  it('are asked about before the first split and the second tab', async () => {
    await show('/history')
    act(() => setEdits(PAGE, '/settings'))
    key('KeyD')
    await stay()
    expect(frames()).toHaveLength(0)
    expect(screen.queryByRole('combobox')).toBeNull()
    key('KeyT')
    await leave()
    expect(tabs()).toHaveLength(2)
    expect(isAsked()).toBe(false)
  })

  it('are asked about before a link of the window takes their pane, but not within the settings', async () => {
    await withSettings()
    const post = vi.spyOn(frames()[1].contentWindow!, 'postMessage')
    const went = () => post.mock.calls.map(([message]) => message as { kind: string; href?: string }).filter(({ kind }) => kind === 'go').map(({ href }) => href)
    fireEvent.click(screen.getByRole('link', { name: 'History' }))
    await stay()
    expect(went()).toEqual([])
    expect(names()).toEqual(['Photo import', 'Settings'])
    await say(frames()[1], { kind: 'open', href: '/settings/agents', place: 'here' })
    expect(isAsked()).toBe(false)
    expect(went()).toEqual(['/settings/agents'])
    fireEvent.click(screen.getByRole('link', { name: 'History' }))
    await leave()
    expect(went()).toEqual(['/settings/agents', '/history'])
  })

  it('are asked about before their pane closes or goes to a window, and not when another does', async () => {
    const open = vi.fn()
    vi.stubGlobal('open', open)
    await withSettings()
    const [left, right] = frames()
    await say(right, { kind: 'command', command: 'close' })
    await stay()
    await say(right, { kind: 'command', command: 'to a new window' })
    await stay()
    expect(open).not.toHaveBeenCalled()
    expect(frames()).toEqual([left, right])
    await say(right, { kind: 'command', command: 'to a new tab' })
    expect(isAsked()).toBe(false)
    expect(right.isConnected).toBe(true)
    // The other pane goes, and with it nothing of this one.
    await say(left, { kind: 'command', command: 'close' })
    expect(isAsked()).toBe(false)
    expect(frames()).toEqual([right])
    await say(right, { kind: 'command', command: 'to a new window' })
    await leave()
    expect(open).toHaveBeenCalledTimes(1)
    await waitFor(() => expect(names()).toEqual(['Overview']))
  })

  it('closes only the Settings pane after discarding its changes', async () => {
    await withSettings()
    const [left, right] = frames()
    await say(right, { kind: 'command', command: 'close' })
    await leave()
    expect(frames()).toEqual([left])
    expect(right.isConnected).toBe(false)
  })

  it('are asked about before their tab closes, and hold the panes in a window that gets narrow', async () => {
    stop()
    const wide = stubScreen(1440)
    await withSettings()
    const [, right] = frames()
    await say(right, { kind: 'command', command: 'to a new tab' })
    fireEvent.click(within(tabs()[1]).getByRole('button', { name: /^Close the tab/ }))
    await stay()
    expect(tabs()).toHaveLength(2)
    wide.resize(600)
    expect(right.isConnected).toBe(true)
    expect(tabs()).toHaveLength(2)
    await say(right, { kind: 'edits', within: null })
    await screen.findByText(/^page/)
    expect(frames()).toHaveLength(0)
  })
})
