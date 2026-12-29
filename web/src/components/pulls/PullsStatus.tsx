import { useEffect, useState } from 'react'
import { AlertCircle } from 'lucide-react'
import type { PullList } from '@/api/types'
import { Button } from '@/components/ui/button'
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
export function PullsStatus({ list, asking, onTryAgain }: { list: PullList; asking: boolean; onTryAgain: () => void }) {
  const { error, fetched_at: fetched } = list
  useRedrawAt(error?.retry_at)
  const next = error?.retry_at && Date.parse(error.retry_at) > Date.now() ? error.retry_at : undefined
  // A GitHub that limits requests is not asked before the time it named.
  const mustWait = Boolean(error?.must_wait) && next !== undefined
  return (
    <>
      {error && (
        <div role="alert" className="flex flex-wrap items-center gap-x-3 gap-y-2 rounded-2xl border border-destructive/50 bg-destructive/10 px-4 py-3 text-sm text-destructive-text">
          <AlertCircle aria-hidden="true" className="h-4 w-4 shrink-0" />
          <span className="min-w-0 flex-1 basis-56 break-words">
            {error.message.replace(/\.$/, '')}.{fetched && ` Showing what was read ${formatRelative(fetched)}.`}
            {next && ` Next try at ${new Date(next).toLocaleTimeString()}.`}
          </span>
          {!mustWait && (
            <Button size="sm" variant="outline" className="min-tap-44 text-foreground" disabled={asking || list.refreshing} onClick={onTryAgain}>
              {asking || list.refreshing ? 'Trying…' : 'Try again'}
            </Button>
          )}
        </div>
      )}
      {list.partial && <p className="px-1.5 text-sm text-muted-foreground">Some organizations did not answer. Their pull requests can be missing.</p>}
      {list.truncated && <p className="px-1.5 text-sm text-muted-foreground">Showing the 50 that changed last.</p>}
    </>
  )
}
