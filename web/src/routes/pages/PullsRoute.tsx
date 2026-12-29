import { lazy, Suspense } from 'react'

// Read only when the page is opened.
const PullsPage = lazy(() => import('./PullsPage').then((m) => ({ default: m.PullsPage })))

/** The address of the pull requests. It is always there, so that an old link is no dead end. */
export function PullsRoute() {
  return (
    <Suspense fallback={<p className="animate-pulse py-10 text-center text-sm text-muted-foreground">Loading…</p>}>
      <PullsPage />
    </Suspense>
  )
}
