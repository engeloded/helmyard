import { useState } from 'react'
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { render, screen, fireEvent, waitFor, within, act } from '@testing-library/react'
import {
  RouterProvider,
  Outlet,
  createMemoryHistory,
  createRootRoute,
  createRoute,
  createRouter,
} from '@tanstack/react-router'
import { NotificationBell } from '../components/advanced/NotificationBell'
import type { Bell } from '../api/types'
import { renderInRouter } from './renderInRouter'
import type { PushSubscriptionState } from '../hooks/usePushSubscription'

// NotificationBell is the in-app notification center — these tests pin its
// behavior: the bell renders with an unread badge, the Sheet opens on click
// and lists the daemon's history, each item shows the prompt + deep-links to
// the right route (/sessions/$id when a ledger_id is set), dismiss removes the item, clear-all
// empties the list, and the empty state renders when the history is empty.
//
// The hook (useNotifications) is mocked per-test so the WS / fetch paths are
// not exercised here — they live in the hook's own unit test boundary.

interface MockState {
  items: Bell[]
  unread: number
  dismiss: (id: number) => Promise<void>
  clearAll: () => Promise<void>
}

let mockState: MockState
let mockPushState: PushSubscriptionState
const defaultDismiss = vi.fn(async (_id: number) => {})
const defaultClearAll = vi.fn(async () => {})
const defaultEnable = vi.fn(async () => {})
const defaultDisable = vi.fn(async () => {})

vi.mock('../hooks/useNotifications', () => ({
  useNotifications: () => mockState,
}))

const looks: unknown[] = []

const switches = vi.hoisted(() => ({ get: vi.fn() }))
vi.mock('../api/client', async (original) => ({ ...(await original<typeof import('../api/client')>()), getAlertSwitches: switches.get, setAlertSwitch: vi.fn() }))

const listOf = (...off: string[]) => ['question', 'dialog', 'plan', 'message', 'limit', 'undelivered'].map((kind) => ({ kind, on: !off.includes(kind) }))

vi.mock('../hooks/usePushSubscription', () => ({
  usePushSubscription: (opts: { look?: unknown }) => {
    looks.push(opts.look)
    return mockPushState
  },
}))

function makeItem(over: Partial<Bell> = {}): Bell {
  return {
    id: 1,
    timestamp: new Date(Date.now() - 60_000).toISOString(),
    edge: 'needs_human',
    title: '',
    session_id: '',
    cwd: '',
    asks: 'question',
    message: 'session waiting for you',
    ...over,
  }
}

// render + open is the common preamble. The router's initial transition is
// async (TanStack Router), so all queries that depend on the bell having
// painted must use `findBy*` (async). Returns the rendered container.
async function renderBellOpen() {
  renderInRouter(() => <NotificationBell />)
  const bell = await screen.findByRole('button', { name: 'Notifications' })
  fireEvent.click(bell)
  return bell
}

describe('NotificationBell', () => {
  const amber = () => document.querySelector('button[aria-label^="Notifications"] svg')!.getAttribute('class')!.includes('text-warning')

  it.each([
    ['two that finished', ['message', 'message'], false],
    ['a question beside two that finished', ['message', 'question', 'message'], true],
    ['a usage limit', ['limit'], true],
  ] as const)('is amber only for what needs the user: %s', async (_name, asks, is) => {
    mockState.items = asks.map((one, i) => makeItem({ id: i + 1, asks: one }))
    mockState.unread = asks.length
    renderInRouter(() => <NotificationBell />)
    await screen.findByRole('button', { name: /^Notifications \(/ })
    expect(amber()).toBe(is)
  })

  beforeEach(() => {
    defaultDismiss.mockClear()
    defaultClearAll.mockClear()
    defaultEnable.mockClear()
    defaultDisable.mockClear()
    switches.get.mockResolvedValue(listOf())
    mockState = {
      items: [],
      unread: 0,
      dismiss: (id: number) => {
        defaultDismiss(id)
        mockState.items = mockState.items.filter((n) => n.id !== id)
        return Promise.resolve()
      },
      clearAll: () => {
        defaultClearAll()
        mockState.items = []
        return Promise.resolve()
      },
    }
    // Default push state: unsupported (the affordance hides). Per-test can
    // override by mutating mockPushState before renderBellOpen().
    mockPushState = {
      status: 'unsupported',
      error: '',
      reason: '',
      available: false,
      test: () => Promise.resolve(),
      sent: '',
      lastError: '',
      enable: () => {
        defaultEnable()
        mockPushState = { ...mockPushState, status: 'subscribed' }
        return Promise.resolve()
      },
      disable: () => {
        defaultDisable()
        mockPushState = { ...mockPushState, status: 'unsubscribed' }
        return Promise.resolve()
      },
    }
  })
  afterEach(() => {
    vi.clearAllMocks()
  })

  it('renders the bell with no badge when there are no unread notifications', async () => {
    renderInRouter(() => <NotificationBell />)
    const bell = await screen.findByRole('button', { name: 'Notifications' })
    expect(bell).toBeInTheDocument()
    // No badge count when unread=0 — the badge span is conditional.
    expect(screen.queryByText(/^1$/)).not.toBeInTheDocument()
  })

  it('renders the unread count in a badge when unread > 0', async () => {
    mockState.unread = 3
    renderInRouter(() => <NotificationBell />)
    const bell = await screen.findByRole('button', { name: /Notifications \(3 unread\)/ })
    expect(bell).toBeInTheDocument()
    expect(screen.getByText('3')).toBeInTheDocument()
  })

  it('opens the Sheet on click and renders the empty state when history is empty', async () => {
    await renderBellOpen()
    expect(await screen.findByText('No notifications')).toBeInTheDocument()
  })

  it('breaks a long word such as a hash instead of cutting it off', async () => {
    mockState.items = [makeItem({ message: 'a'.repeat(64) })]
    await renderBellOpen()
    expect(await screen.findByText('a'.repeat(64))).toHaveClass('[overflow-wrap:anywhere]')
  })

  it('renders history items in the Sheet with the prompt as the body', async () => {
    mockState.items = [
      makeItem({
        id: 10,
        edge: 'needs_human',
        prompt: 'approve the G11 ship?',
      }),
    ]
    await renderBellOpen()
    // The prompt is the rendered body for needs-you events.
    expect(await screen.findByText('approve the G11 ship?')).toBeInTheDocument()
    // The NeedsYou label is shown.
    expect(screen.getByText('Needs you')).toBeInTheDocument()
  })

  it('names the session that waits', async () => {
    mockState.items = [makeItem({ title: 'fix the bell needs you', prompt: 'Merge it?', ledger_id: 'row' })]
    await renderBellOpen()
    expect(await screen.findByText('fix the bell needs you')).toBeInTheDocument()
    expect(screen.queryByText('Needs you')).not.toBeInTheDocument()
  })

  it('names the server of each, but only where there are others', async () => {
    mockState.items = [makeItem({ id: 1, ledger_id: 'kf3x9a~row', server: 'kf3x9a' }), makeItem({ id: 2, ledger_id: 'row' })]
    const servers = [{ key: 'kf3x9a', name: 'my-vm', address: 'box', state: 'offline' as const }]
    const { unmount } = renderInRouter(() => <NotificationBell servers={servers} selfName="laptop" />)
    fireEvent.click(await screen.findByRole('button', { name: 'Notifications' }))
    const [far, own] = await screen.findAllByRole('listitem')
    expect(far).toHaveTextContent('my-vm(offline)')
    expect(within(far).getByRole('link')).toHaveAttribute('href', '/sessions/kf3x9a~row?view=chat')
    expect(own).toHaveTextContent('laptop')
    unmount()
    await renderBellOpen()
    expect(document.querySelector('[data-server]')).toBeNull()
  })

  it('prefers the message when no prompt is set (a state that waits)', async () => {
    mockState.items = [
      makeItem({
        id: 20,
        edge: 'needs_human',
        prompt: '',
        message: 'Halted, it cannot go on without you',
      }),
    ]
    await renderBellOpen()
    expect(await screen.findByText('Halted, it cannot go on without you')).toBeInTheDocument()
    expect(screen.getByText('Needs you')).toBeInTheDocument()
  })

  it('deep-links to /sessions/$sessionId when ledger_id is set (the row the route resolves)', async () => {
    mockState.items = [
      makeItem({
        id: 30,
        edge: 'needs_human',
        prompt: 'resolve me?',
        // The daemon resolves ledger_id at edge time; session_id is the
        // agent UUID (NOT the link target — linking via it would not-found).
        ledger_id: 'row-30',
        session_id: 'sid-30',
      }),
    ]
    await renderBellOpen()
    const link = await screen.findByRole('link', { name: /Open session/ })
    expect(link).toHaveAttribute('href', '/sessions/row-30?view=chat')
  })

  it('renders inert (no link) without a ledger_id, although the agent has a conversation', async () => {
    mockState.items = [
      makeItem({ id: 50, edge: 'needs_human', message: 'Question', ledger_id: '', session_id: 'sid-50' }),
    ]
    await renderBellOpen()
    await screen.findByText('Question')
    // No link anywhere in the document.
    expect(screen.queryByRole('link')).not.toBeInTheDocument()
  })

  it('dismisses a single item via the row × button (calls the hook dismiss)', async () => {
    mockState.items = [
      makeItem({ id: 60, edge: 'needs_human', prompt: 'one', session_id: 's60' }),
      makeItem({ id: 61, edge: 'needs_human', message: 'two', session_id: '' }),
    ]
    await renderBellOpen()
    const dismissBtn = await screen.findByLabelText('Dismiss notification 60')
    fireEvent.click(dismissBtn)
    // The bell calls the hook's dismiss; the local list update is the hook's
    // responsibility (tested in the hook's own boundary). The bell's contract
    // is purely "the dismiss handler was invoked with the row's id".
    await waitFor(() => {
      expect(defaultDismiss).toHaveBeenCalledWith(60)
    })
  })

  it('clears all via the Clear all button (calls the hook clearAll)', async () => {
    mockState.items = [
      makeItem({ id: 70, edge: 'needs_human', prompt: 'a', session_id: 's70' }),
      makeItem({ id: 71, edge: 'needs_human', message: 'b', session_id: '' }),
    ]
    await renderBellOpen()
    const clearBtn = await screen.findByRole('button', { name: 'Clear all notifications' })
    fireEvent.click(clearBtn)
    await waitFor(() => {
      expect(defaultClearAll).toHaveBeenCalled()
    })
  })

  it('hides the Clear all button when history is empty', async () => {
    await renderBellOpen()
    expect(screen.queryByRole('button', { name: 'Clear all notifications' })).not.toBeInTheDocument()
  })

  it('shows the relative time for each item', async () => {
    mockState.items = [
      makeItem({
        id: 80,
        timestamp: new Date(Date.now() - 5 * 60_000).toISOString(),
        prompt: '5m ago item',
        session_id: 's80',
      }),
    ]
    await renderBellOpen()
    expect(await screen.findByText('5m ago')).toBeInTheDocument()
  })

  // --- Web push in the panel ------------------------------------------------
  //
  // The panel says nothing of push while it works. Only what needs the user takes one line with
  // one action. Turning it off, the test and the help are in the Settings.

  const noWordOfPush = () => {
    expect(screen.queryByText(/push/i)).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: /push|Enable|Disable|test/i })).not.toBeInTheDocument()
    expect(screen.queryByRole('link', { name: 'Fix in Settings' })).not.toBeInTheDocument()
  }

  it.each<[string, Partial<PushSubscriptionState>]>([
    ['is on and works', { status: 'subscribed', available: true }],
    ['is not known yet', { status: 'unknown', available: false }],
    ['is turned off in the settings', { status: 'unsupported', available: false, reason: 'Web push is turned off.' }],
    ['cannot be had in this browser', { status: 'unsupported', available: false, reason: 'This browser cannot do web push.' }],
  ])('says nothing of push when it %s', async (_, state) => {
    mockPushState = { ...mockPushState, ...state }
    await renderBellOpen()
    await screen.findByText('No notifications')
    noWordOfPush()
  })

  it('offers only Enable when push can be turned on and is not', async () => {
    mockPushState = { ...mockPushState, status: 'unsubscribed', available: true }
    await renderBellOpen()
    expect(screen.getByText('Push is off on this device.')).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Enable push notifications' }))
    expect(defaultEnable).toHaveBeenCalled()
    expect(screen.queryByRole('button', { name: /Disable|test/i })).not.toBeInTheDocument()
    expect(screen.queryByRole('link', { name: 'Fix in Settings' })).not.toBeInTheDocument()
  })

  it('keeps Enable, disabled, while subscribing', async () => {
    mockPushState = { ...mockPushState, status: 'subscribing', available: true }
    await renderBellOpen()
    expect(screen.getByRole('button', { name: 'Enable push notifications' })).toBeDisabled()
  })

  it('says why turning push on failed, with Enable to try again', async () => {
    mockPushState = { ...mockPushState, status: 'error', available: true, error: 'Push could not be turned on: refused' }
    await renderBellOpen()
    expect(screen.getByRole('alert')).toHaveTextContent('Push could not be turned on: refused')
    expect(screen.getByRole('button', { name: 'Enable push notifications' })).toBeEnabled()
  })

  it.each<[string, Partial<PushSubscriptionState>, string]>([
    ['is blocked', { status: 'unsupported', available: false, obstacle: 'blocked' }, 'Notifications are blocked for this site.'],
    ['needs a restart', { status: 'unsupported', available: false, obstacle: 'restart' }, 'Web push needs a restart.'],
    ['did not deliver', { status: 'subscribed', available: true, lastError: 'the push service answered 403' }, 'The last push to this device did not arrive.'],
  ])('leads to the settings when push %s', async (_, state, line) => {
    mockPushState = { ...mockPushState, ...state }
    await renderBellOpen()
    expect(screen.getByText(line)).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Fix in Settings' })).toHaveAttribute('href', '/settings/notifications')
    expect(screen.queryByRole('button', { name: /Enable|Disable|test/i })).not.toBeInTheDocument()
  })

  it('closes the sheet on Fix in Settings, also when the settings are already there', async () => {
    mockPushState = { ...mockPushState, obstacle: 'blocked' }
    await renderBellOpen()
    fireEvent.click(screen.getByRole('link', { name: 'Fix in Settings' }))
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
  })

  // --- the sheet stayed open over the destination route after a --------
  // deep-link nav. It must close itself on ANY navigation (not just a click
  // inside its own deep-links) — the same pathname-effect pattern RootLayout
  // uses for its own overlays. NotificationBell is mounted at the ROOT route
  // (persisting across the <Outlet/> child, exactly like RootLayout mounts it
  // once in the shell) so the SAME component instance — and its `open` state
  // — survives the navigation; a per-route instance would trivially "close"
  // by remounting, which would not exercise the effect at all.

  it('asks about push again when the daemon changes and when the bell opens', async () => {
    let change = (_: string) => {}
    function Shell() {
      const [daemon, setDaemon] = useState('0|false')
      change = setDaemon
      return <NotificationBell daemon={daemon} />
    }
    const rootRoute = createRootRoute({ component: Shell })
    const router = createRouter({ routeTree: rootRoute, history: createMemoryHistory({ initialEntries: ['/'] }) })
    render(<RouterProvider router={router} />)
    const bell = await screen.findByRole('button', { name: 'Notifications' })
    const first = looks.at(-1)
    act(() => change('1|true'))
    const restarted = looks.at(-1)
    expect(restarted).not.toBe(first)
    fireEvent.click(bell)
    expect(looks.at(-1)).not.toBe(restarted)
  })

  it('closes the sheet on navigation, even when the nav did not originate from inside the bell', async () => {
    const rootRoute = createRootRoute({
      component: () => (
        <>
          <NotificationBell />
          <Outlet />
        </>
      ),
    })
    const home = createRoute({ getParentRoute: () => rootRoute, path: '/', component: () => <div>home page</div> })
    // Path is a REAL member of the app's globally-registered route union (see
    // src/router/index.ts) — TanStack Router types `navigate({ to })` against
    // that global registration for every router instance, not just the app's
    // real one, so a made-up literal like '/other' fails to typecheck even on
    // a local, ad-hoc test router. The component here is this test's own
    // trivial stand-in, not a real page — no data-fetching side effects.
    const other = createRoute({ getParentRoute: () => rootRoute, path: '/sessions', component: () => <div>other page</div> })
    const router = createRouter({
      routeTree: rootRoute.addChildren([home, other]),
      history: createMemoryHistory({ initialEntries: ['/'] }),
      defaultPreload: false,
    })
    render(<RouterProvider router={router} />)

    const bell = await screen.findByRole('button', { name: 'Notifications' })
    fireEvent.click(bell)
    expect(await screen.findByRole('dialog', { name: 'Notifications' })).toBeInTheDocument()
    await screen.findByText('home page')

    await act(async () => {
      await router.navigate({ to: '/sessions' })
    })

    await waitFor(() => {
      expect(screen.queryByRole('dialog', { name: 'Notifications' })).not.toBeInTheDocument()
    })
    expect(screen.getByText('other page')).toBeInTheDocument()
  })

  it('says how much it tells about, and opens the choice from there', async () => {
    switches.get.mockResolvedValue(listOf('message', 'plan'))
    await renderBellOpen()
    const line = await screen.findByRole('button', { name: 'Notify me about: 4 of 6 kinds' })
    expect(line).toHaveAttribute('aria-expanded', 'false')
    expect(screen.queryByRole('switch')).toBeNull()
    fireEvent.click(line)
    expect(line).toHaveAttribute('aria-expanded', 'true')
    expect(screen.getAllByRole('switch')).toHaveLength(6)
  })

  it.each([
    [[], 'everything'],
    [['question', 'dialog', 'plan', 'message', 'limit', 'undelivered'], 'nothing'],
  ])('sums up %j as %s', async (off, words) => {
    switches.get.mockResolvedValue(listOf(...off))
    await renderBellOpen()
    expect(await screen.findByRole('button', { name: `Notify me about: ${words}` })).toBeInTheDocument()
  })

  it('starts with the choice closed each time, and clearing still works', async () => {
    mockState.items = [makeItem()]
    const bell = await renderBellOpen()
    fireEvent.click(await screen.findByRole('button', { name: /^Notify me about/ }))
    fireEvent.click(screen.getByRole('button', { name: 'Clear all notifications' }))
    expect(defaultClearAll).toHaveBeenCalled()
    fireEvent.click(screen.getByRole('button', { name: 'Close' }))
    fireEvent.click(bell)
    expect(await screen.findByRole('button', { name: /^Notify me about/ })).toHaveAttribute('aria-expanded', 'false')
  })

  it('says when the choice cannot be read', async () => {
    switches.get.mockRejectedValue(new Error('no'))
    await renderBellOpen()
    expect(await screen.findByText('The choice of alerts could not be read')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: /^Notify me about/ })).toBeNull()
  })

  it('does not say that a question shows here while questions are off', async () => {
    switches.get.mockResolvedValue(listOf('question'))
    await renderBellOpen()
    expect(await screen.findByText('Questions are turned off above.')).toBeInTheDocument()
    expect(screen.queryByText('A question shows here until it is answered.')).toBeNull()
  })

  it('has the pull request kinds only with GitHub on, else a way to turn it on', async () => {
    switches.get.mockResolvedValue([...listOf(), ...['pr_failed', 'pr_ready', 'pr_review'].map((kind) => ({ kind, on: true }))])
    renderInRouter(() => <NotificationBell github="off" />)
    fireEvent.click(await screen.findByRole('button', { name: 'Notifications' }))
    fireEvent.click(await screen.findByRole('button', { name: 'Notify me about: everything' }))
    expect(screen.getAllByRole('switch')).toHaveLength(6)
    expect(screen.getByRole('link', { name: 'turn GitHub on in Settings' })).toHaveAttribute('href', '/settings/general#github')
  })

  it('shows the three kinds with GitHub on', async () => {
    switches.get.mockResolvedValue([...listOf(), ...['pr_failed', 'pr_ready', 'pr_review'].map((kind) => ({ kind, on: kind !== 'pr_ready' }))])
    renderInRouter(() => <NotificationBell github="on" />)
    fireEvent.click(await screen.findByRole('button', { name: 'Notifications' }))
    fireEvent.click(await screen.findByRole('button', { name: 'Notify me about: 8 of 9 kinds' }))
    expect(screen.getByRole('switch', { name: 'Failed checks' })).toBeInTheDocument()
    expect(screen.queryByRole('link', { name: 'turn GitHub on in Settings' })).toBeNull()
  })

  it.each([
    ['pr_failed', 'lucide-circle-x'],
    ['pr_ready', 'lucide-circle-check'],
    ['pr_review', 'lucide-eye'],
  ] as const)('gives %s an icon of its own', async (asks, icon) => {
    mockState.items = [makeItem({ asks, title: 'About a pull request', page: '/pulls?pr=PR_abc', edge: 'pull' })]
    await renderBellOpen()
    const link = await screen.findByRole('link', { name: /About a pull request/ })
    expect(link.querySelector(`.${icon}`)).not.toBeNull()
  })

  it('opens a pull request from its own list and closes the sheet', async () => {
    mockState.items = [makeItem({ asks: 'pr_failed', title: 'Checks failed: acme/shop #12', message: 'Add a cart: test', page: '/pulls?pr=PR_abc', edge: 'pull' })]
    renderInRouter(() => <NotificationBell />, '/pulls')
    fireEvent.click(await screen.findByRole('button', { name: 'Notifications' }))
    const link = await screen.findByRole('link', { name: /Checks failed: acme\/shop #12/ })
    expect(link).toHaveAttribute('href', '/pulls?pr=PR_abc')
    expect(link).toHaveTextContent('Open pull request')
    expect(link.innerHTML).not.toContain('animate-pulse')
    fireEvent.click(link)
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
  })

  it('tells of a new device and leads to the list of them', async () => {
    mockState.items = [makeItem({ asks: 'new_device', edge: 'new_device', title: 'A new device logged in', message: 'Safari on iPhone' })]
    await renderBellOpen()
    const link = await screen.findByRole('link', { name: /A new device logged in/ })
    expect(link).toHaveAttribute('href', '/settings/remote')
    expect(link).toHaveTextContent('Safari on iPhone')
    expect(link).toHaveTextContent('Show devices')
  })

  it('shows the title that the daemon gives a browser that logged in again', async () => {
    mockState.items = [makeItem({ asks: 'new_device', edge: 'new_device', title: 'A device logged in again', message: 'Safari on iPhone' })]
    await renderBellOpen()
    expect(await screen.findByRole('link', { name: /A device logged in again/ })).toHaveAttribute('href', '/settings/remote')
    expect(screen.queryByText('A new device logged in')).toBeNull()
  })

  it('shows an entry of a newer daemon that asks what it does not know', async () => {
    mockState.items = [makeItem({ asks: 'from_the_future' as Bell['asks'], title: 'Something new', message: 'from later' })]
    await renderBellOpen()
    expect(await screen.findByText('from later')).toBeInTheDocument()
  })
})
