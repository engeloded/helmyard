import { AlertCircle } from 'lucide-react'
import { useEffect, useState } from 'react'
import { Button } from '@/components/ui/button'
import type { TicketList } from '@/api/types'
import { plural } from '@/lib/plural'
import { formatRelative } from '@/lib/relativeTime'

const clock = (iso: string) => new Date(iso).toLocaleTimeString()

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
export function TicketsStatus({ list, asking, onTryAgain }: { list: TicketList; asking: boolean; onTryAgain: () => void }) {
  const { error, fetched_at: fetched } = list
  useRedrawAt(error?.retry_at)
  const next = error?.retry_at && Date.parse(error.retry_at) > Date.now() ? error.retry_at : undefined
  // A site that limits requests, or named a time, is not asked before it.
  const mustWait = Boolean(error?.must_wait) && next !== undefined
  return (
    <>
      {error && (
        <div role="alert" className="flex flex-wrap items-center gap-x-3 gap-y-2 rounded-md border border-destructive/50 bg-destructive/10 px-3 py-2 text-sm text-destructive-text">
          <AlertCircle aria-hidden="true" className="h-4 w-4 shrink-0" />
          <span className="min-w-0 flex-1 break-words">
            {error.message.replace(/\.$/, '')}.{fetched && ` Showing tickets from ${formatRelative(fetched)}.`}
            {next && ` Next try at ${clock(next)}.`}
          </span>
          {!mustWait && (
            <Button size="sm" variant="outline" className="min-tap-44" disabled={asking || list.refreshing} onClick={onTryAgain}>
              {asking || list.refreshing ? 'Trying…' : 'Try again'}
            </Button>
          )}
        </div>
      )}
      {!error && list.stale && fetched && <p className="text-sm text-muted-foreground">Showing tickets from {formatRelative(fetched)}.</p>}
      {list.truncated && <p className="text-sm text-muted-foreground">The list is cut short: not all of your tickets are shown.</p>}
      {list.hidden > 0 && (
        <p className="text-sm text-muted-foreground">
          {plural(list.hidden, 'ticket')} of yours cannot be started and {list.hidden === 1 ? 'is' : 'are'} not shown: the key does not match
          ticket_pattern.
        </p>
      )}
    </>
  )
}
