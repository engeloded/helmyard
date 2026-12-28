import { Link } from '@tanstack/react-router'
import type { Happening } from '@/api/types'
import { lookOf, wordsOf } from '@/lib/happenings'
import { formatElapsed, formatRelative, formatTime } from '@/lib/relativeTime'
import { cn } from '@/lib/utils'

interface ActivityFeedProps {
  items: Happening[]
  /** Leaves the names out, where all of it is one session's. */
  ofOne?: boolean
  onFollow?: () => void
}

/** ActivityFeed is what happened, the newest first. */
export function ActivityFeed({ items, ofOne, onFollow }: ActivityFeedProps) {
  return (
    <ol className="space-y-0.5">
      {/* A page that the service worker kept can be older than the daemon: what it has no look for is left out. */}
      {items.filter((item) => lookOf(item.what)).map((item, i) => {
        const { icon: Icon, tone } = lookOf(item.what)
        const words = wordsOf(item)
        const body = (
          <>
            <Icon aria-hidden="true" className={cn('mt-0.5 h-4 w-4 shrink-0', tone)} />
            <span className="min-w-0 flex-1">
              <span className="line-clamp-2 break-words text-sm leading-snug">
                {!ofOne && <span className="font-medium">{item.name}</span>}{' '}
                <span className={cn(!ofOne && 'text-muted-foreground')}>{ofOne ? words[0].toUpperCase() + words.slice(1) : words}</span>
              </span>
              {item.message && <span className="line-clamp-2 break-words text-xs text-muted-foreground">{item.message}</span>}
            </span>
            <time dateTime={item.at} title={formatTime(item.at)} className="shrink-0 text-xs leading-5 tabular-nums text-muted-foreground">
              <span className="sr-only">{formatRelative(item.at)}</span>
              <span aria-hidden="true">{formatElapsed(item.at)}</span>
            </time>
          </>
        )
        const row = 'flex w-full min-w-0 gap-2.5 rounded-xl px-2 py-1.5'
        return (
          <li key={`${item.at} ${item.session_id} ${item.what} ${i}`}>
            {item.session_id && !ofOne ? (
              <Link
                to="/sessions/$sessionId"
                params={{ sessionId: item.session_id }}
                onClick={onFollow}
                className={cn(row, 'min-tap-44 outline-none hover:bg-foreground/[0.04] focus-visible:ring-2 focus-visible:ring-ring')}
              >
                {body}
              </Link>
            ) : (
              <div className={row}>{body}</div>
            )}
          </li>
        )
      })}
    </ol>
  )
}
