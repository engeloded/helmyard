import { createRootRoute, createRoute, createRouter, lazyRouteComponent, redirect } from '@tanstack/react-router'
import { RootLayout } from '../routes/RootLayout'
import { HomePage } from '../routes/pages/HomePage'
import { SessionsPage } from '../routes/pages/SessionsPage'
import { LoginPage } from '../routes/pages/LoginPage'
import { SessionDetailPage } from '../routes/pages/SessionDetailPage'
import { PageProblem, SessionProblem } from '../routes/pages/SessionProblem'
import { HistoryPage } from '../routes/pages/HistoryPage'
import { parseHistorySearch } from '../lib/historySearch'
import { parseTasksSearch } from '../lib/tasks/search'
import { movedToHistory } from '../lib/sessionsSearch'
import { NotFound } from '../routes/pages/NotFound'
import { TaskSettingsRoute, TasksRoute } from '../routes/pages/TasksRoute'
import { BrowserPage } from '../routes/pages/BrowserPage'
import { EditorPage } from '../routes/pages/EditorPage'
import { PullsRoute } from '../routes/pages/PullsRoute'
import type { Harness } from '../api/types'
import type { SessionView } from '../components/chat/sessionView'
import { AGENT_HOOKS, agentOf, isSectionId, MOVED } from '../lib/config/sections'
import { parseEditorSearch } from '../lib/editor'
import { pullSearch } from '../lib/pulls'

// The route tree, written by hand: no generation step.

const rootRoute = createRootRoute({ component: RootLayout })

function overviewSearch(raw: Record<string, unknown>): { server?: string } {
  return typeof raw.server === 'string' ? raw : { ...raw, server: undefined }
}

const homeRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/',
  component: HomePage,
  // The one server to show. The rest is for the redirect below.
  validateSearch: overviewSearch,
  // The search and the ended sessions had their place here before.
  beforeLoad: ({ search }) => {
    const moved = movedToHistory(search)
    if (moved) throw redirect({ to: '/history', search: moved, replace: true })
  },
})

const historyRoute = createRoute({ getParentRoute: () => rootRoute, path: '/history', component: HistoryPage, validateSearch: parseHistorySearch })

const loginRoute = createRoute({ getParentRoute: () => rootRoute, path: '/login', component: LoginPage })

const tasksRoute = createRoute({ getParentRoute: () => rootRoute, path: '/tasks', component: TasksRoute, validateSearch: parseTasksSearch })

const taskSettingsRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/tasks/settings',
  component: TaskSettingsRoute,
  validateSearch: (raw: Record<string, unknown>): { project?: string; board?: string } => {
    const { project, board } = parseTasksSearch(raw)
    return { ...(project && { project }), ...(board && { board }) }
  },
})

// Alerts and direct links can select a pull request.
const pullsRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/pulls',
  component: PullsRoute,
  validateSearch: pullSearch,
})

const editorRoute = createRoute({ getParentRoute: () => rootRoute, path: '/editor', component: EditorPage, validateSearch: parseEditorSearch })

const browserRoute = createRoute({ getParentRoute: () => rootRoute, path: '/browser', component: BrowserPage })

// Apart, for the YAML code that only this page needs.
const settingsRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/settings',
  component: lazyRouteComponent(() => import('../routes/pages/SettingsPage'), 'SettingsPage'),
})

// The page itself draws the section that the address names, and keeps unsaved changes between them.
const settingsIndexRoute = createRoute({
  getParentRoute: () => settingsRoute,
  path: '/',
  // The sections were places on one page before.
  beforeLoad: ({ location }) => {
    const moved = MOVED[location.hash]
    if (moved) throw redirect({ to: '/settings/$section', params: { section: moved.section }, hash: moved.hash, replace: true })
  },
})

const settingsSectionRoute = createRoute({
  getParentRoute: () => settingsRoute,
  path: '$section',
  validateSearch: (raw: Record<string, unknown>): { agent?: Harness } => {
    const agent = agentOf(raw)
    return agent ? { agent } : {}
  },
  beforeLoad: ({ params, location }) => {
    if (params.section === 'hooks') throw redirect({ to: '/settings/$section', params: { section: 'agents' }, hash: location.hash || AGENT_HOOKS, replace: true })
    if (params.section === 'network' && location.hash === 'servers') throw redirect({ to: '/settings/$section', params: { section: 'servers' }, replace: true })
    if (!isSectionId(params.section)) throw redirect({ to: '/settings', replace: true })
  },
})

const setupRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/setup',
  component: lazyRouteComponent(() => import('../routes/pages/SetupPage'), 'SetupPage'),
})

const sessionsRoute = createRoute({ getParentRoute: () => rootRoute, path: '/sessions' })

const sessionsIndexRoute = createRoute({
  getParentRoute: () => sessionsRoute,
  path: '/',
  component: SessionsPage,
  validateSearch: overviewSearch,
})

const sessionDetailRoute = createRoute({
  getParentRoute: () => sessionsRoute,
  path: '$sessionId',
  params: {
    parse: (raw: Record<string, unknown>) => {
      const sessionId = raw.sessionId
      if (typeof sessionId !== 'string' || sessionId.length === 0) {
        throw new Error('sessionId is required')
      }
      return { sessionId }
    },
  },
  // An alert about a question opens Chat. A pane always has its view here.
  validateSearch: (raw: Record<string, unknown>): { view?: SessionView } => (raw.view === 'chat' || raw.view === 'terminal' ? { view: raw.view } : {}),
  component: SessionDetailPage,
  errorComponent: SessionProblem,
})

const routeTree = rootRoute.addChildren([homeRoute, historyRoute, loginRoute, tasksRoute, taskSettingsRoute, pullsRoute, editorRoute, browserRoute, settingsRoute.addChildren([settingsIndexRoute, settingsSectionRoute]), setupRoute, sessionsRoute.addChildren([sessionsIndexRoute, sessionDetailRoute])])

export const router = createRouter({ routeTree, defaultPreload: 'intent', defaultNotFoundComponent: NotFound, defaultErrorComponent: PageProblem })

declare module '@tanstack/react-router' {
  interface Register {
    router: typeof router
  }
}
