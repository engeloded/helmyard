import { useId, useState } from 'react'
import { Link } from '@tanstack/react-router'
import { Button } from '@/components/ui/button'
import { ServerLabel } from '@/components/ServerLabel'
import { StateDot } from '@/components/StateDot'
import type { Wait } from '@/api/types'
import { answerView } from '@/lib/answerView'
import { formatElapsed } from '@/lib/relativeTime'
import { LOOKS } from '@/lib/sessionState'
import { cn } from '@/lib/utils'

/** How many waits a phone shows at first, so that the sessions stay on its first screen. */
const PHONE_WAITS = 2

/** The two kinds of what waits. Only the first is amber. */
const KINDS = {
  needs: { title: 'Needs you', view: 'needs_you', pane: 'glass-amber', time: 'text-warning-foreground', since: 'waiting for ' },
  finished: { title: 'Finished', view: 'finished', pane: 'glass', time: 'text-muted-foreground', since: 'finished ' },
} as const

/** What waits for the user, in the order of the server: what needs an answer, or what has finished.
 *  A session that the app did not start has no page, so its folder is shown instead. */
export function NeedsYouZone({ waits, kind = 'needs' }: { waits: Wait[]; kind?: keyof typeof KINDS }) {
  const { title, view, pane, time, since } = KINDS[kind]
  const [all, setAll] = useState(false)
  const listId = useId()
  if (waits.length === 0) return null

  const card = (wait: Wait) => (
    <div className={cn(pane, 'h-full space-y-1 rounded-[1.375rem] px-4 py-3.5')}>
      <div className="flex items-center gap-2.5" title={wait.name}>
        <StateDot {...LOOKS[view]} />
        <span className="min-w-0 truncate text-[17px] font-semibold tracking-[-0.01em]">{wait.name}</span>
        <span className={cn('ml-auto shrink-0 text-[13px]', time)}>
          <span className="sr-only">{since}</span>
          {formatElapsed(wait.since)}
        </span>
      </div>
      <div className="line-clamp-5 break-words text-[15px]">{wait.message}</div>
      <ServerLabel of={wait.key} />
      {wait.outside && <div className="break-all font-mono text-xs text-foreground">{wait.cwd}</div>}
    </div>
  )

  return (
    <section aria-label={title}>
      <h2 className="sr-only">{title} ({waits.length})</h2>
      <div id={listId} className="grid grid-cols-1 gap-3 md:grid-cols-2 xl:grid-cols-3">
        {waits.map((wait, i) => {
          const className = cn('block min-w-0', !all && i >= PHONE_WAITS && 'max-md:hidden')
          return wait.ledger_id && !wait.outside ? (
            <Link
              key={wait.key}
              to="/sessions/$sessionId"
              params={{ sessionId: wait.ledger_id }}
              search={answerView(wait)}
              className={cn(className, 'rounded-[1.375rem] outline-none hover:brightness-[1.03] focus-visible:ring-2 focus-visible:ring-ring')}
            >
              {card(wait)}
            </Link>
          ) : (
            <div key={wait.key} className={className}>
              {card(wait)}
            </div>
          )
        })}
      </div>
      {waits.length > PHONE_WAITS && (
        <Button
          size="sm"
          variant="outline"
          className="mt-2 w-full min-tap-44 md:hidden"
          aria-expanded={all}
          aria-controls={listId}
          onClick={() => setAll(!all)}
        >
          {all ? 'Show fewer' : `Show all ${waits.length}`}
        </Button>
      )}
    </section>
  )
}
