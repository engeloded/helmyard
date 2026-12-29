import { render } from '@testing-library/react'
import { Outlet, RouterProvider, createMemoryHistory, createRootRoute, createRoute, createRouter } from '@tanstack/react-router'
import { HomePage } from '../routes/pages/HomePage'
import { HistoryPage } from '../routes/pages/HistoryPage'
import { SessionsPage } from '../routes/pages/SessionsPage'
import { parseHistorySearch } from '../lib/historySearch'

export * from './homeWorld'

export function renderHome(entry = '/') {
  const root = createRootRoute({ component: () => <Outlet /> })
  const home = createRoute({ getParentRoute: () => root, path: '/', component: HomePage })
  const sessions = createRoute({ getParentRoute: () => root, path: '/sessions', component: SessionsPage })
  const history = createRoute({ getParentRoute: () => root, path: '/history', component: HistoryPage, validateSearch: parseHistorySearch })
  const settings = createRoute({ getParentRoute: () => root, path: '/settings', component: () => <p>settings page</p> })
  const detail = createRoute({ getParentRoute: () => root, path: '/sessions/$sessionId', component: () => <p>detail page</p> })
  const router = createRouter({
    routeTree: root.addChildren([home, sessions, history, settings, detail]),
    history: createMemoryHistory({ initialEntries: [entry] }),
    defaultPreload: false,
  })
  return { ...render(<RouterProvider router={router} />), router }
}
