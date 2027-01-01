import { act, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { Link, Outlet, RouterProvider, createBrowserHistory, createRootRoute, createRoute, createRouter } from '@tanstack/react-router'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { ToPane } from '@/lib/workspace/messages'
import { stubScreen } from '../screen'

// The other side: a page in a frame. Its parent is a window that only writes down what it is told.

const told: Record<string, unknown>[] = []
const parent = { location: { origin: window.location.origin }, postMessage: (message: Record<string, unknown>) => void told.push(message) }
let stop = () => {}

const hear = (message: ToPane) =>
  act(async () => void window.dispatchEvent(new MessageEvent('message', { data: { from: 'sessionbay', ...message }, origin: window.location.origin, source: parent as unknown as Window })))
const place = (others: string[], focused = true) => hear({ kind: 'place', many: true, enlarged: false, focused, shown: focused, idle: ['tab 7'], others })
const said = (kind: string) => told.filter((message) => message.kind === kind)

/** The modules as they are in a frame: they look at the window once, as they load. */
async function show(path = '/sessions/a') {
  const { usePane } = await import('@/hooks/usePane')
  const { BackButton, useSystemBack } = await import('@/routes/BackButton')
  function Shell() {
    usePane()
    useSystemBack()
    return (
      <>
        <BackButton />
        <Link to="/history">History</Link>
        <Link to="/sessions/$sessionId" params={{ sessionId: 'b' }}>Session b</Link>
        <Link to="/login">Login</Link>
        <Outlet />
      </>
    )
  }
  window.history.pushState(null, '', path)
  const root = createRootRoute({ component: Shell })
  const at = (to: string) => createRoute({ getParentRoute: () => root, path: to, component: () => <p>page {to}</p> })
  const history = createBrowserHistory()
  const router = createRouter({ routeTree: root.addChildren([at('/'), at('/history'), at('/login'), at('/sessions/$sessionId')]), history })
  const { unmount } = render(<RouterProvider router={router} />)
  stop = () => {
    unmount()
    history.destroy()
  }
  await screen.findByText(/^page/)
  return router
}

beforeEach(() => {
  vi.resetModules()
  told.length = 0
  stubScreen(500)
  window.name = 'sessionbay-pane-4'
  vi.spyOn(window, 'parent', 'get').mockReturnValue(parent as unknown as Window)
})
afterEach(() => {
  stop()
  stop = () => {}
  window.name = ''
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
})

describe('a page in a pane', () => {
  it('says that it is there and where it goes, and goes where it is sent', async () => {
    const router = await show()
    expect(said('ready')).toEqual([{ from: 'sessionbay', kind: 'ready', href: '/sessions/a' }])
    await act(async () => void fireEvent.click(screen.getByRole('link', { name: 'History' })))
    await waitFor(() => expect(said('at').at(-1)).toMatchObject({ href: '/history', stepped: false }))
    await hear({ kind: 'go', href: '/sessions/c?view=chat', replace: false })
    await waitFor(() => expect(router.state.location.href).toBe('/sessions/c?view=chat'))
    act(() => window.history.back())
    await waitFor(() => expect(said('at').at(-1)).toMatchObject({ href: '/history', stepped: true }))
  })

  it('leaves to the window what is open in another pane, and the login', async () => {
    const router = await show()
    await place(['/sessions/b?view=terminal'])
    await act(async () => void fireEvent.click(screen.getByRole('link', { name: 'Session b' })))
    expect(said('open')).toEqual([expect.objectContaining({ href: '/sessions/b', place: 'here' })])
    await act(async () => void fireEvent.click(screen.getByRole('link', { name: 'Login' })))
    expect(said('action')).toEqual([expect.objectContaining({ action: 'login' })])
    expect(router.state.location.href).toBe('/sessions/a')
  })

  it('steps back through the pane without going back in browser history', async () => {
    const router = await show()
    await hear({ kind: 'go', href: '/history', replace: false })
    await hear({ kind: 'go', href: '/sessions/b', replace: false })
    const browserBack = vi.spyOn(window.history, 'back')

    await act(async () => fireEvent.click(screen.getByRole('button', { name: 'Back' })))
    await waitFor(() => expect(router.state.location.href).toBe('/history'))
    await act(async () => fireEvent.click(screen.getByRole('button', { name: 'Back' })))
    await waitFor(() => expect(router.state.location.href).toBe('/sessions/a'))
    expect(browserBack).not.toHaveBeenCalled()
  })

  it('keeps the previous pane page when leaving is blocked', async () => {
    const router = await show()
    await hear({ kind: 'go', href: '/history', replace: false })
    const blocker = router.history.block({ blockerFn: () => true })

    await act(async () => fireEvent.click(screen.getByRole('button', { name: 'Back' })))
    expect(router.state.location.href).toBe('/history')
    blocker()

    await act(async () => fireEvent.click(screen.getByRole('button', { name: 'Back' })))
    await waitFor(() => expect(router.state.location.href).toBe('/sessions/a'))
  })

  it('skips a previous session that another pane now shows', async () => {
    const router = await show()
    await hear({ kind: 'go', href: '/history', replace: false })
    await hear({ kind: 'go', href: '/sessions/b', replace: false })
    await place(['/history', '/sessions/a'])

    await act(async () => fireEvent.click(screen.getByRole('button', { name: 'Back' })))
    await waitFor(() => expect(router.state.location.href).toBe('/history'))
    await act(async () => fireEvent.click(screen.getByRole('button', { name: 'Back' })))
    await waitFor(() => expect(router.state.location.href).toBe('/'))
    expect(said('open')).toEqual([])
  })

  it.each([
    ['chat', 'terminal'],
    ['terminal', 'chat'],
  ])('returns to the %s view when another pane shows the %s view', async (view, other) => {
    const session = `/sessions/a?view=${view}`
    const router = await show(session)
    await hear({ kind: 'go', href: '/history', replace: false })
    await place([`/sessions/a?view=${other}`])

    await act(async () => fireEvent.click(screen.getByRole('button', { name: 'Back' })))
    await waitFor(() => expect(router.state.location.href).toBe(session))
    expect(said('open')).toEqual([])
  })

  it('hands over the shortcuts, and says that the user is in it', async () => {
    await show()
    fireEvent.keyDown(window, { code: 'KeyD', key: 'D', altKey: true, shiftKey: true })
    expect(said('command')).toEqual([expect.objectContaining({ command: 'split right' })])
    // One that does nothing is the page's own: fireEvent tells whether nobody took it.
    await place([])
    expect(fireEvent.keyDown(window, { code: 'Digit7', key: '7', altKey: true, shiftKey: true })).toBe(true)
    expect(fireEvent.keyDown(window, { code: 'KeyT', key: 'T', altKey: true, shiftKey: true })).toBe(false)
    fireEvent.pointerDown(document.body)
    expect(said('focus')).toHaveLength(1)
    await act(async () => void fireEvent.click(screen.getByRole('link', { name: 'History' }), { ctrlKey: true }))
    expect(said('open')).toEqual([expect.objectContaining({ href: '/history', place: 'tab' })])
  })

  it('is no phone, however narrow, and takes the focus only while the user is in it', async () => {
    await show()
    const { useIsMobile } = await import('@/lib/useIsMobile')
    const { mayTakeFocus } = await import('@/lib/workspace/pane')
    const Size = () => <p>{useIsMobile() ? 'phone' : 'computer'}</p>
    render(<Size />)
    expect(screen.getByText('computer')).toBeInTheDocument()
    await place([], false)
    expect(mayTakeFocus()).toBe(false)
    await place([], true)
    expect(mayTakeFocus()).toBe(true)
  })

  it('says when somebody types into its terminal or its chat, and that it has changes', async () => {
    await show()
    const { useUnsaved } = await import('@/lib/workspace/edits')
    const Page = ({ isDirty }: { isDirty: boolean }) => {
      useUnsaved(isDirty, '/settings')
      return <div data-chat-box><textarea aria-label="Message" /></div>
    }
    const { rerender } = render(<Page isDirty />)
    expect(said('edits').at(-1)).toMatchObject({ within: '/settings' })
    rerender(<Page isDirty={false} />)
    expect(said('edits').at(-1)).toMatchObject({ within: null })
    vi.spyOn(document, 'hasFocus').mockReturnValue(true)
    act(() => screen.getByRole('textbox', { name: 'Message' }).focus())
    await waitFor(() => expect(said('typing').at(-1)).toMatchObject({ typing: true }))
    act(() => screen.getByRole('link', { name: 'History' }).focus())
    await waitFor(() => expect(said('typing').at(-1)).toMatchObject({ typing: false }))
  })

  it('hears only its own window', async () => {
    const router = await show()
    const go = { from: 'sessionbay', kind: 'go', href: '/history', replace: false }
    await act(async () => {
      window.dispatchEvent(new MessageEvent('message', { data: go, origin: 'https://elsewhere.example', source: parent as unknown as Window }))
      window.dispatchEvent(new MessageEvent('message', { data: go, origin: window.location.origin, source: window }))
      window.dispatchEvent(new MessageEvent('message', { data: { ...go, href: 'https://elsewhere.example' }, origin: window.location.origin, source: parent as unknown as Window }))
    })
    expect(router.state.location.href).toBe('/sessions/a')
  })
})

describe('the view of a session in a pane', () => {
  it('is that of its address, whatever was chosen elsewhere', async () => {
    const { useSessionView } = await import('@/components/chat/sessionView')
    localStorage.setItem('sessionbay-session-views', JSON.stringify([['a', 'terminal']]))
    const setAsked = vi.fn()
    let choose: (view: 'chat' | 'terminal') => void = () => {}
    const View = ({ asked }: { asked?: 'chat' | 'terminal' }) => {
      const shown = useSessionView({ sessionId: 'a', isKnown: true, canChat: true, asked, setAsked })
      choose = Object.values(shown).find((value) => typeof value === 'function') as typeof choose
      return <p>{String(Object.values(shown).find((value) => typeof value === 'string'))}</p>
    }
    const { rerender } = render(<View asked="chat" />)
    expect(screen.getByText('chat')).toBeInTheDocument()
    rerender(<View asked="terminal" />)
    expect(screen.getByText('terminal')).toBeInTheDocument()
    act(() => choose('chat'))
    expect(setAsked).toHaveBeenCalledWith('chat')
    // The next pane that opens it starts with this one.
    expect(localStorage.getItem('sessionbay-session-views')).toContain('chat')
    localStorage.clear()
  })
})
