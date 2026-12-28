import { describe, expect, it } from 'vitest'
import { act, render, waitFor } from '@testing-library/react'
import { createMemoryHistory, createRootRoute, createRoute, createRouter, Outlet, RouterProvider } from '@tanstack/react-router'
import { useSetupOffer } from '../hooks/useSetupOffer'

/** The shell of a page that was loaded at `entry`, while the daemon says all the time that it is new. */
async function loadedAt(entry: string, isNew = true) {
  const root = createRootRoute({
    component: function Shell() {
      useSetupOffer(isNew)
      return <Outlet />
    },
  })
  const routes = ['/', '/setup', '/settings'].map((path) => createRoute({ getParentRoute: () => root, path, component: () => <p>{path}</p> }))
  const router = createRouter({ routeTree: root.addChildren(routes), history: createMemoryHistory({ initialEntries: [entry] }), defaultPreload: false })
  render(<RouterProvider router={router} />)
  await waitFor(() => expect(router.state.status).toBe('idle'))
  return { at: () => router.state.location.pathname, go: (to: string) => act(() => router.navigate({ to })) }
}

describe('useSetupOffer', () => {
  it('opens the setup of a new install once', async () => {
    const page = await loadedAt('/')
    await waitFor(() => expect(page.at()).toBe('/setup'))
    await page.go('/')
    expect(page.at()).toBe('/')
  })

  it('lets go whoever leaves a setup at which the page was loaded', async () => {
    const page = await loadedAt('/setup')
    await page.go('/')
    expect(page.at()).toBe('/')
  })

  it('opens nothing over another page, nor where it is not new', async () => {
    expect((await loadedAt('/settings')).at()).toBe('/settings')
    expect((await loadedAt('/', false)).at()).toBe('/')
  })
})
