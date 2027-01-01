import { useEffect, useState } from 'react'
import { AlertCircle } from 'lucide-react'
import { Button } from '@/components/ui/button'
import type { TaskListing } from '@/api/tasks'
import { formatRelative } from '@/lib/relativeTime'

/** Draws again when that time has come, since nothing else may change then. */
function useRedrawAt(time: string | undefined) {
  const [, setDrawn] = useState(0)
  useEffect(() => {
    const wait = time ? Date.parse(time) - Date.now() : 0
    if (!(wait > 0)) return
    const timer = setTimeout(() => setDrawn((n) => n + 1), wait)
    return () => clearTimeout(timer)
  }, [time])
}

/** What is wrong with the list, if anything: it stays usable below. */
export function TaskNotes({ list, asking, onTryAgain }: { list: TaskListing; asking: boolean; onTryAgain: () => void }) {
  const { problem, fetched_at: fetched } = list
  useRedrawAt(problem?.retry_at)
  const next = problem?.retry_at && Date.parse(problem.retry_at) > Date.now() ? problem.retry_at : undefined
  // A source that limits requests is not asked before the time it named.
  const mustWait = problem?.reason === 'rate_limited' && next !== undefined
  const busy = asking || list.loading
  return (
    <>
      {problem && (
        <div role="alert" className="flex flex-wrap items-center gap-x-3 gap-y-2 rounded-2xl border border-destructive/50 bg-destructive/10 px-3.5 py-2 text-sm text-destructive-text">
          <AlertCircle aria-hidden="true" className="h-4 w-4 shrink-0" />
          <span className="min-w-0 flex-1 break-words">
            {problem.message.replace(/\.$/, '')}.{fetched && ` Showing tickets from ${formatRelative(fetched)}.`}
            {next && ` Next try at ${new Date(next).toLocaleTimeString()}.`}
          </span>
          {!mustWait && (
            <Button size="sm" variant="outline" className="min-tap-44" disabled={busy} onClick={onTryAgain}>
              {busy ? 'Trying…' : 'Try again'}
            </Button>
          )}
        </div>
      )}
      {list.truncated && <p className="text-sm text-muted-foreground">The list is cut short: not all tickets are shown.</p>}
    </>
  )
}
