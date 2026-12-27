import { describe, it, expect, afterEach, vi } from 'vitest'
import { act, cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { Outlet, RouterProvider, createBrowserHistory, createRootRoute, createRoute, createRouter } from '@tanstack/react-router'
import { BackButton, parentOf } from '../routes/BackButton'
import { followHashLink } from '../lib/hashLink'

// Real browser history, with a page of another site's visit before the app: Back must never reach it.
const OUTSIDE = '/outside'
const PATHS = ['/', '/sessions/$sessionId']

let stop = () => {}
async function enterAt(path: string) {
  window.history.pushState(null, '', OUTSIDE)
  window.history.pushState(null, '', path)
  const root = createRootRoute({ component: () => <><BackButton /><a href="#below" onClick={followHashLink}>Jump</a><Outlet /></>, notFoundComponent: () => <p>Not Found</p> })
  const history = createBrowserHistory()
  const router = createRouter({
    routeTree: root.addChildren(PATHS.map((p) => createRoute({ getParentRoute: () => root, path: p, component: () => <p>page</p> }))),
    history,
  })
  stop = () => history.destroy()
  render(<RouterProvider router={router} />)
  await screen.findByText(/^(page|Not Found)$/)
  const go = (href: string, replace = false) => act(() => router.navigate({ href, replace }))
  return { go }
}
const button = () => screen.queryByRole('button', { name: 'Back' })
const press = () => fireEvent.click(screen.getByRole('button', { name: 'Back' }))
const at = (href: string) => waitFor(() => expect(window.location.pathname + window.location.search).toBe(href))

afterEach(() => {
  cleanup()
  stop()
})

describe('BackButton', () => {
  it('goes back through the screens in the order they were visited, and hides at the start', async () => {
    const { go } = await enterAt('/')
    expect(button()).toBeNull()
    await go('/?tab=ended')
    await go('/sessions/s1')
    await go('/sessions/s2')
    press()
    await at('/sessions/s1')
    press()
    await at('/?tab=ended')
    press()
    await at('/')
    await waitFor(() => expect(button()).toBeNull())
  })

  it.each(['/sessions/s1', '/nowhere/at/all'])('climbs from the deep link %s to the home page, without leaving the app', async (link) => {
    await enterAt(link)
    press()
    await at('/')
    await waitFor(() => expect(button()).toBeNull())
  })

  it('does not step out of the app when pressed twice in a row', async () => {
    const { go } = await enterAt('/')
    await go('/sessions/s1')
    press()
    press()
    await at('/')
    await act(() => new Promise((r) => setTimeout(r, 50)))
    await at('/')
  })

  it('skips an address that stands twice in a row, as after closing a dialog of its own', async () => {
    const { go } = await enterAt('/')
    await go('/sessions/s1')
    await go('/sessions/s1?open=1')
    await go('/sessions/s1', true)
    press()
    await at('/')
  })

  it('opens the parent when the whole history is that one address', async () => {
    const { go } = await enterAt('/sessions/s1')
    await go('/sessions/s1?open=1')
    await go('/sessions/s1', true)
    press()
    await at('/')
    await waitFor(() => expect(button()).toBeNull())
  })
})

describe('BackButton in a long or jumpy visit', () => {
  it('still goes to the previous screen after a # link within the page', async () => {
    const { go } = await enterAt('/')
    await go('/sessions/s1')
    await go('/sessions/s2')
    fireEvent.click(screen.getByRole('link', { name: 'Jump' }))
    expect(window.location.hash).toBe('')
    press()
    await at('/sessions/s1')
  })

  it('opens the parent, then hides, once the browser has dropped the older screens', async () => {
    const { go } = await enterAt('/')
    await go('/sessions/s1')
    await go('/sessions/s2')
    // What a browser does at the oldest entry it kept: nothing, and it sends no event.
    const back = vi.spyOn(window.history, 'back').mockImplementation(() => {})
    try {
      press()
      await waitFor(() => expect(window.location.pathname).toBe('/'), { timeout: 3000 })
      await waitFor(() => expect(button()).toBeNull())
    } finally {
      back.mockRestore()
    }
    // A screen opened from there can be left again.
    await go('/sessions/s1')
    press()
    await at('/')
  })
})

describe('parentOf', () => {
  it('knows the home page above a session, and nothing above the home page', () => {
    expect(parentOf('/sessions/s1/')).toBe('/')
    expect(parentOf('/sessions/')).toBe('/')
    expect(parentOf('/settings/agents')).toBe('/settings')
    expect(parentOf('/')).toBeUndefined()
  })
})
