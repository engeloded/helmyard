import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { Outlet, RouterProvider, createBrowserHistory, createRootRoute, createRoute, createRouter } from '@tanstack/react-router'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { ServerStatus } from '../api/servers'
import { adoptSnapshot, mergeSnapshots } from '../lib/serverRef'
import { groupOf, make, resetWorld, snapshotOf, waitOf, world } from './homeWorld'
import { stubScreen } from './screen'

// The simple view around a page: the sidebar and its collapsed form, the choice of the view, the way
// back to the list of a phone, and the palette.

vi.mock('../api/client', async () => {
  const { world } = await import('./homeWorld')
  return {
    getHome: () => Promise.resolve(world.home), getHistory: () => Promise.resolve(world.history({})), getAgents: () => Promise.resolve(world.agents),
    getAgentConfig: () => Promise.resolve(world.agentConfig), getRecovery: () => Promise.resolve({ items: world.recovery }), logOut: vi.fn(),
  }
})
const shell = vi.hoisted(() => ({ palette: vi.fn(), resume: vi.fn() }))
vi.mock('../routes/shellContext', async () => {
  const { useSyncExternalStore } = await import('react')
  const { world } = await import('./homeWorld')
  const { told } = await import('./told')
  return {
    useShell: () => ({
      snapshot: useSyncExternalStore(told.subscribe, () => world.snapshot), healthz: world.healthz, toast: world.toast, daemonStatus: 'up', usingPoll: false, openPalette: shell.palette, openResume: shell.resume, servers: world.servers,
    }),
  }
})

import { CommandPalette } from '../components/palette/CommandPalette'
import { Sidebar } from '../components/simple/Sidebar'
import { ToList } from '../components/simple/ToList'
import { ThemeProvider } from '../components/ui/theme-provider'
import { initials } from '../lib/initials'
import { sidebarChoice } from '../lib/sidebar'
import { useSidebarLayout } from '../lib/view'
import { HomePage } from '../routes/pages/HomePage'
import { SessionsPage } from '../routes/pages/SessionsPage'
import { told } from './told'

const onNew = vi.fn()
let stop = () => {}
const install = { available: false, onInstall: async () => {} }

async function show(path = '/', palette = false) {
  window.history.pushState(null, '', path)
  const Root = () => (
    <>
      {useSidebarLayout() && <Sidebar bell={<button>bell</button>} install={install} onNew={onNew} />}
      <main id="main-content" tabIndex={-1}><Outlet /></main>
      {palette && <CommandPalette onClose={() => {}} onNew={onNew} onResume={shell.resume} />}
    </>
  )
  const root = createRootRoute({ component: () => <ThemeProvider defaultTheme="dark" storageKey="t"><Root /></ThemeProvider> })
  const at = (to: string, component = () => <p>page</p>) => createRoute({ getParentRoute: () => root, path: to, component })
  const history = createBrowserHistory()
  const router = createRouter({
    routeTree: root.addChildren([at('/', HomePage), at('/history'), at('/settings'), at('/sessions', SessionsPage), at('/sessions/$sessionId', () => <ToList from="a" />)]), history,
  })
  stop = () => history.destroy()
  render(<RouterProvider router={router} />)
  await screen.findByRole('main', { hidden: true })
  return router
}

beforeEach(() => {
  Element.prototype.scrollIntoView = vi.fn()
  localStorage.clear()
  resetWorld()
  world.snapshot = snapshotOf([make({ id: 'a', label: 'Photo import' }), make({ id: 'b', label: 'Refund rounding' }), { ...make({ id: 'h', label: 'helper' }), helper_of: 'a' }], {
    groups: [groupOf('g', ['a', 'b', 'h'])], needs_you: [waitOf({ ledger_id: 'b', name: 'Refund rounding' })],
  })
  sidebarChoice.recall()
  onNew.mockReset()
  shell.resume.mockReset()
})
afterEach(() => {
  stop()
  vi.unstubAllGlobals()
})

describe('the sidebar', () => {
  it('has the pages, the sessions and what the header has otherwise', async () => {
    stubScreen(1440)
    world.healthz = { ...world.healthz!, tasks: 'jira', editor: { installed: true, running: true } }
    await show('/sessions/a')
    const pages = await screen.findByRole('navigation', { name: 'Primary' })
    expect(within(pages).getAllByRole('link').map((link) => link.textContent)).toEqual(['Overview', 'History', 'Tasks', 'Editor', 'Browser'])
    expect(within(pages).queryByRole('link', { current: 'page' })).toBeNull()
    expect(screen.getByRole('link', { name: 'Settings' })).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'New session' }))
    expect(onNew).toHaveBeenCalled()
    fireEvent.click(screen.getByRole('button', { name: 'Resume a conversation' }))
    expect(shell.resume).toHaveBeenCalled()
    fireEvent.keyDown(screen.getByRole('button', { name: 'More' }), { key: 'Enter' })
    expect(await screen.findByRole('menuitem', { name: 'Log out' })).toBeInTheDocument()
    expect(screen.getByText('daemon up')).toBeInTheDocument()
  })

  it('collapses to tiles, which is remembered, with helpers left out', async () => {
    stubScreen(1440)
    await show('/sessions/a')
    fireEvent.click(await screen.findByRole('button', { name: 'Collapse the sidebar' }))
    const tiles = within(screen.getByRole('navigation', { name: 'Sessions' })).getAllByRole('link')
    expect(tiles.map((tile) => tile.getAttribute('aria-label')!.replace(/,.*/, ''))).toEqual(['Refund rounding', 'Photo import'])
    expect(tiles[0]).toHaveTextContent('RR')
    expect(localStorage.getItem('helmyard-sidebar')).toBe('collapsed')
    fireEvent.click(screen.getByRole('button', { name: 'Open the sidebar' }))
    expect(screen.getByRole('navigation', { name: 'Primary' })).toBeInTheDocument()
  })

  it('opens over the page in a narrow window, and closes where a session is chosen', async () => {
    stubScreen(900)
    await show('/history')
    fireEvent.click(await screen.findByRole('button', { name: 'Open the sidebar' }))
    const over = await screen.findByRole('dialog', { name: 'Sidebar' })
    fireEvent.click(within(over).getByRole('link', { name: /Photo import/ }))
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
    expect(window.location.pathname).toBe('/sessions/a')
    await waitFor(() => expect(document.activeElement).toBe(screen.getByRole('main')))
    expect(localStorage.getItem('helmyard-sidebar')).toBeNull()
  })

  it('closes over the page also where the open session is chosen', async () => {
    stubScreen(900)
    await show('/sessions/a')
    fireEvent.click(await screen.findByRole('button', { name: 'Open the sidebar' }))
    fireEvent.click(within(await screen.findByRole('dialog', { name: 'Sidebar' })).getByRole('link', { name: /Photo import/ }))
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
  })

  it('collapsed, has the open session in view once the sessions are there', async () => {
    stubScreen(900)
    const now = world.snapshot
    world.snapshot = null
    await show('/sessions/a')
    await screen.findByRole('navigation', { name: 'Sessions' })
    const scroll = vi.mocked(Element.prototype.scrollIntoView)
    expect(scroll).not.toHaveBeenCalled()
    act(() => {
      world.snapshot = now
      told.tell()
    })
    expect(scroll.mock.contexts.map((tile) => (tile as HTMLElement).dataset.item)).toEqual(['a'])
  })

  it('over the page, closes with one Escape from anywhere in it, and gives the focus back', async () => {
    stubScreen(900)
    await show('/sessions/a')
    const open = async () => {
      const button = await screen.findByRole('button', { name: 'Open the sidebar' })
      act(() => button.focus())
      fireEvent.click(button)
      return screen.findByRole('dialog', { name: 'Sidebar' })
    }
    const escape = async () => {
      fireEvent.keyDown(document.activeElement!, { key: 'Escape' })
      await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
      await waitFor(() => expect(document.activeElement).toHaveAccessibleName('Open the sidebar'))
    }
    await open()
    await escape()
    const over = await open()
    act(() => within(over).getByRole('link', { name: /Photo import/ }).focus())
    await escape()
    // A menu that is open in it takes the first one.
    fireEvent.keyDown(within(await open()).getByRole('button', { name: 'More' }), { key: 'Enter' })
    fireEvent.keyDown(await screen.findByRole('menu'), { key: 'Escape' })
    await waitFor(() => expect(screen.queryByRole('menu')).toBeNull())
    expect(screen.getByRole('dialog', { name: 'Sidebar' })).toBeInTheDocument()
  })

  it('collapsed, shows a wait of an agent from outside', async () => {
    stubScreen(900)
    world.snapshot = { ...world.snapshot!, needs_you: [waitOf({ name: 'elsewhere', outside: true })] }
    await show('/history')
    fireEvent.click(await screen.findByRole('button', { name: /^elsewhere, needs you/ }))
    expect(await screen.findByRole('dialog', { name: 'Sidebar' })).toHaveTextContent('elsewhere')
  })

  it('collapsed, never calls a helper that goes on ended', async () => {
    stubScreen(900)
    const now = world.snapshot!
    world.snapshot = { ...now, needs_you: [waitOf({ ledger_id: 'h' })] }
    await show('/history')
    const tiles = await screen.findByRole('navigation', { name: 'Sessions' })
    fireEvent.pointerMove(tiles, { pointerType: 'mouse' })
    act(() => {
      world.snapshot = { ...now, needs_you: [] }
      told.tell()
    })
    expect(within(tiles).getByRole('link', { name: /^helper/ })).toHaveAccessibleName(/open/)
  })

  it('leaves the focus on the button that does the opposite', async () => {
    stubScreen(1440)
    await show('/history')
    const press = async (name: string) => {
      const button = await screen.findByRole('button', { name })
      act(() => button.focus())
      fireEvent.click(button)
    }
    const focused = (name: string) => waitFor(() => expect(document.activeElement).toHaveAccessibleName(name))
    await press('Collapse the sidebar')
    await focused('Open the sidebar')
    await press('Open the sidebar')
    await focused('Collapse the sidebar')
  })

  it('is reached and left with F6, which a terminal keeps for itself', async () => {
    stubScreen(1440)
    await show('/sessions/a')
    const main = screen.getByRole('main')
    await screen.findByRole('navigation', { name: 'Sessions' })
    act(() => main.focus())
    fireEvent.keyDown(main, { key: 'F6' })
    expect(document.activeElement).toHaveAttribute('data-item', 'a')
    fireEvent.keyDown(document.activeElement!, { key: 'F6' })
    expect(document.activeElement).toBe(main)
    main.setAttribute('data-terminal', '')
    fireEvent.keyDown(main, { key: 'F6' })
    expect(document.activeElement).toBe(main)
  })

  it('tells a screen reader of a session that begins to wait, and not of those that did already', async () => {
    stubScreen(1440)
    await show('/history')
    await screen.findByRole('navigation', { name: 'Sessions' })
    const news = document.querySelector('[data-wait-news]')!
    expect(news).toBeEmptyDOMElement()
    act(() => {
      world.snapshot = { ...world.snapshot!, needs_you: [...world.snapshot!.needs_you, waitOf({ key: 'w2', ledger_id: 'a', asks: 'message' })] }
      told.tell()
    })
    expect(news).toHaveTextContent('Photo import has finished.')
    // The same words once more are news only as another element.
    const said = news.firstElementChild
    const asks = (key: string) => act(() => {
      world.snapshot = { ...world.snapshot!, needs_you: [waitOf({ key, ledger_id: 'a', asks: 'message' })] }
      told.tell()
    })
    asks('w3')
    expect(news).toHaveTextContent('Photo import has finished.')
    expect(news.firstElementChild).not.toBe(said)
  })

  it('takes what waited on a server before it came into the list for no news', async () => {
    stubScreen(1440)
    const KEY = 'kf3x9a'
    const now = (state: ServerStatus['state'], listed: boolean, waits: string[]) => act(() => {
      world.servers = [{ key: KEY, name: 'attic', address: 'box', state, listed }]
      world.snapshot = mergeSnapshots(snapshotOf([make({ id: 'a' })]), listed ? [adoptSnapshot(KEY, snapshotOf([make({ id: 'b', label: 'Far away' })], { needs_you: waits.map((key) => waitOf({ key, ledger_id: 'b' })) }))] : [])
      told.tell()
    })
    await show('/history')
    await screen.findByRole('navigation', { name: 'Sessions' })
    const news = document.querySelector('[data-wait-news]')!
    now('connecting', false, [])
    now('online', true, ['w1'])
    expect(news).toBeEmptyDOMElement()
    // Nor is it when the server was away for a moment.
    now('offline', true, ['w1'])
    now('online', true, ['w1'])
    expect(news).toBeEmptyDOMElement()
    now('online', true, ['w2'])
    expect(news).toHaveTextContent('Far away needs you.')
  })
})

describe('the overview', () => {
  it('is an overview beside the sidebar, without the live sessions', async () => {
    stubScreen(1440)
    await show()
    expect(await screen.findByRole('heading', { level: 1, name: 'Overview' })).toBeInTheDocument()
    expect(screen.queryByRole('region', { name: 'Live' })).toBeNull()
    expect(within(screen.getByRole('main')).getByRole('region', { name: 'Needs you now' })).toBeInTheDocument()
  })

  it('keeps the reports of the sessions', async () => {
    stubScreen(1440)
    world.snapshot = { ...world.snapshot!, progress: [{ group_key: 'g', session: 'a', title: 'the import', updated_at: '2026-06-27T12:00:00Z' }] }
    await show()
    expect(await screen.findByRole('group', { name: 'Progress: the import' })).toHaveTextContent('Photo import')
  })

  it('offers the same overview on a phone and links to its full live session list', async () => {
    stubScreen(390, true)
    await show()
    const main = screen.getByRole('main')
    expect(await within(main).findByRole('heading', { name: 'Overview' })).toBeInTheDocument()
    expect(within(main).queryByRole('region', { name: 'Live' })).toBeNull()
    expect(within(main).queryByRole('link', { name: /Photo import/ })).toBeNull()
    fireEvent.click(within(main).getByRole('link', { name: 'Session list' }))
    const list = await within(main).findByRole('navigation', { name: 'Sessions' })
    expect(within(list).getByRole('link', { name: /Photo import/ })).toBeInTheDocument()
    expect(within(list).getByRole('link', { name: /Refund rounding/ })).toBeInTheDocument()
  })

  it('folds each section independently and keeps the counts in view', async () => {
    stubScreen(1440)
    world.snapshot = {
      ...world.snapshot!,
      needs_you: [...world.snapshot!.needs_you, waitOf({ key: 'done', ledger_id: 'a', name: 'Photo import', asks: 'message' })],
      progress: [{ group_key: 'g', session: 'a', title: 'the import', updated_at: '2026-06-27T12:00:00Z' }],
    }
    await show()
    const main = within(screen.getByRole('main'))
    const needs = within(main.getByRole('region', { name: 'Needs you now' }))
    const finished = within(main.getByRole('region', { name: 'Finished' }))
    const progress = within(main.getByRole('region', { name: 'Progress' }))
    const needButton = needs.getByRole('button', { name: 'Needs you now' })
    expect(needButton).toHaveAttribute('aria-expanded', 'true')
    fireEvent.click(needButton)
    expect(needButton).toHaveAttribute('aria-expanded', 'false')
    expect(needs.getByText('1')).toBeVisible()
    expect(needs.queryByRole('link', { name: /Refund rounding/ })).toBeNull()
    expect(needs.getByRole('link', { name: 'Session list' })).toBeVisible()
    expect(finished.getByRole('link', { name: /Photo import/ })).toBeInTheDocument()
    const progressButton = progress.getByRole('button', { name: 'Progress' })
    fireEvent.click(progressButton)
    expect(progress.queryByRole('group')).toBeNull()
    fireEvent.click(needButton)
    expect(needs.getByRole('link', { name: /Refund rounding/ })).toBeInTheDocument()
  })

  it('offers the rest on a phone while nothing runs', async () => {
    stubScreen(390, true)
    world.snapshot = snapshotOf([])
    await show()
    expect(await screen.findByText(/^No session is running/)).toBeInTheDocument()
    expect(screen.queryByText('Nothing is running.')).toBeNull()
    expect(await screen.findByRole('region', { name: 'At a glance' })).toBeInTheDocument()
  })
})

describe('the way back to the list of a phone', () => {
  it('counts the others that wait, and is a step back from a row', async () => {
    stubScreen(390, true)
    await show('/sessions')
    fireEvent.click(await screen.findByRole('link', { name: /Photo import/ }))
    const back = vi.spyOn(window.history, 'back')
    fireEvent.click(await screen.findByRole('button', { name: 'All sessions, 1 waiting' }))
    expect(back).toHaveBeenCalled()
    await waitFor(() => expect(window.location.pathname).toBe('/sessions'))
    back.mockRestore()
  })

  it('leads to the list from a session that was opened beside another one', async () => {
    const window_ = stubScreen(1440)
    await show('/history')
    fireEvent.click(await screen.findByRole('link', { name: /Photo import/ }))
    await waitFor(() => expect(window.location.pathname).toBe('/sessions/a'))
    fireEvent.click(screen.getByRole('link', { name: /Refund rounding/ }))
    await waitFor(() => expect(window.location.pathname).toBe('/sessions/b'))
    window_.resize(390)
    fireEvent.click(await screen.findByRole('button', { name: /^All sessions/ }))
    await waitFor(() => expect(window.location.pathname).toBe('/sessions'))
  })

  it('counts what waits outside the app too', async () => {
    stubScreen(390, true)
    world.snapshot = { ...world.snapshot!, needs_you: [...world.snapshot!.needs_you, waitOf({ key: 'w2', outside: true })] }
    await show('/sessions/a')
    expect(await screen.findByRole('button', { name: 'All sessions, 2 waiting' })).toBeInTheDocument()
  })

  it('leads to the list also from a session that an alert opened', async () => {
    stubScreen(390, true)
    await show('/sessions/a')
    fireEvent.click(await screen.findByRole('button', { name: 'All sessions, 1 waiting' }))
    await waitFor(() => expect(window.location.pathname).toBe('/sessions'))
  })
})

describe('the palette', () => {
  const options = () => screen.getAllByRole('option').map((option) => option.querySelector('span')?.textContent)

  it('leaves out the open session, and offers the next one, the sidebar', async () => {
    stubScreen(1440)
    await show('/sessions/b', true)
    await screen.findByRole('combobox')
    expect(options()).not.toContain('Refund rounding')
    expect(options()).toEqual(expect.arrayContaining(['Photo import', 'Next session', 'Collapse the sidebar']))
    fireEvent.click(screen.getByRole('option', { name: /Next session/ }))
    await waitFor(() => expect(window.location.pathname).toBe('/sessions/a'))
  })

  it('offers the session list and no view switch on a phone', async () => {
    stubScreen(390, true)
    await show('/sessions/b', true)
    await screen.findByRole('combobox')
    expect(options()).toEqual(expect.arrayContaining(['Live sessions', 'Photo import', 'Next session']))
    expect(options()).not.toContain('Collapse the sidebar')
    expect(options()).not.toContain('Switch to the simple view')
    expect(options()).not.toContain('Switch to the full view')
  })
})

describe('initials', () => {
  it.each([['Nightly backup check', 'NB'], ['import', 'IM'], ['fix/the-bug', 'FT'], ['é', 'É'], ['—', '?']])('of %s are %s', (name, letters) => expect(initials(name)).toBe(letters))
})
