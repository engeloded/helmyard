import { render } from '@testing-library/react'
import {
  RouterProvider,
  Outlet,
  createMemoryHistory,
  createRootRoute,
  createRouter,
  createRoute,
  type RouterHistory,
} from '@tanstack/react-router'
import type { FunctionComponent, ReactNode } from 'react'

// Render a page component inside a minimal TanStack Router context so components
// that consume <Link>/useRouterState (the Tasks page's Graph link, the Sessions
// page's session-id Link to detail) render in isolation without needing the
// full RootLayout shell. The page is mounted at the given path and the memory
// history starts there.
//
// The root route renders <Outlet/> so the child route's component mounts (a
// root that returns null would swallow its children). This mirrors the
// shell.test.tsx pattern but skips RootLayout — the page's own data hooks are
// mocked per-test, and the shell's daemon/derived hooks are not part of what
// these page tests exercise. `entry` opens the page with search parameters.
export function renderInRouter(ui: FunctionComponent, path = '/', entry = path, history: RouterHistory = createMemoryHistory({ initialEntries: [entry] })): ReturnType<typeof render> {
  const rootRoute = createRootRoute({
    component: () => <Outlet />,
  })
  const indexRoute = createRoute({
    getParentRoute: () => rootRoute,
    path,
    component: ui,
  })
  const router = createRouter({
    routeTree: rootRoute.addChildren([indexRoute]),
    history,
    defaultPreload: false,
  })
  return render(<RouterProvider router={router} />)
}

// Re-export ReactNode for callers that build their own router-wrapped trees.
export type { ReactNode }


