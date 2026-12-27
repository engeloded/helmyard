import { render } from '@testing-library/react'
import { createMemoryHistory, createRootRoute, createRoute, createRouter, Outlet, RouterProvider } from '@tanstack/react-router'
import { SettingsPage } from '../routes/pages/SettingsPage'

/** The Settings with an address for each section, and a page to leave to. */
export function renderSettings(entry = '/settings') {
  const root = createRootRoute({ component: Outlet })
  const settings = createRoute({ getParentRoute: () => root, path: '/settings', component: SettingsPage })
  const sections = [createRoute({ getParentRoute: () => settings, path: '/' }), createRoute({ getParentRoute: () => settings, path: '$section' })]
  const elsewhere = createRoute({ getParentRoute: () => root, path: '/', component: () => <p>elsewhere</p> })
  const router = createRouter({ routeTree: root.addChildren([elsewhere, settings.addChildren(sections)]), history: createMemoryHistory({ initialEntries: [entry] }) })
  render(<RouterProvider router={router} />)
  return router
}
