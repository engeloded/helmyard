import { lazy, Suspense, type ReactNode } from 'react'
import { hasTasks } from '../Nav'
import { useShell } from '../shellContext'
import { NotFound } from './NotFound'

// Read only when the page is opened, and never with tasks off.
const TasksPage = lazy(() => import('./TasksPage').then((m) => ({ default: m.TasksPage })))

const TaskSettingsPage = lazy(() => import('./TaskSettingsPage').then((m) => ({ default: m.TaskSettingsPage })))

const loading = <p className="animate-pulse py-10 text-center text-sm text-muted-foreground">Loading…</p>

/** A page about tickets: there is none unless the daemon says so. */
function WithTasks({ children }: { children: ReactNode }) {
  const { healthz } = useShell()
  if (!healthz) return loading
  if (!hasTasks(healthz)) return <NotFound />
  return (
    <Suspense fallback={loading}>{children}</Suspense>
  )
}

export const TasksRoute = () => (
  <WithTasks>
    <TasksPage />
  </WithTasks>
)

export const TaskSettingsRoute = () => (
  <WithTasks>
    <TaskSettingsPage />
  </WithTasks>
)
