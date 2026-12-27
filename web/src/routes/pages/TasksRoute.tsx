import { lazy, Suspense } from 'react'
import { useShell } from '../shellContext'
import { NotFound } from './NotFound'

// Read only when the page is opened, and never with tasks off.
const TasksPage = lazy(() => import('./TasksPage').then((m) => ({ default: m.TasksPage })))

const loading = <p className="animate-pulse py-10 text-center text-sm text-muted-foreground">Loading…</p>

/** The address of the Tasks page: there is no such page unless the daemon says so. */
export function TasksRoute() {
  const { healthz } = useShell()
  if (!healthz) return loading
  if (healthz.tasks !== 'jira') return <NotFound />
  return (
    <Suspense fallback={loading}>
      <TasksPage />
    </Suspense>
  )
}
