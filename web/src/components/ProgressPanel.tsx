import { useState } from 'react'
import { Link } from '@tanstack/react-router'
import { ExternalLink, X } from 'lucide-react'
import { dropProgress } from '@/api/client'
import type { Progress } from '@/api/types'
import { Button } from '@/components/ui/button'
import { Fold } from '@/components/Fold'
import { ServerLabel } from '@/components/ServerLabel'
import { errorMessage } from '@/lib/errorMessage'
import { formatRelative } from '@/lib/relativeTime'
import { serverOf } from '@/lib/serverRef'
import { cn } from '@/lib/utils'
import { Tip } from '@/components/ui/tip'
import { alertVariants } from '@/components/ui/alert'

interface ProgressPanelProps {
  progress: Progress
  /** The name of the session that reports, or else of its group. */
  from?: string
  /** The session that reports is no longer live, so nothing here will change. */
  ended?: boolean
  /** Its session is not beside it: the name leads there, and the server is named. */
  apart?: boolean
  compact?: boolean
}

/** ProgressPanel is how far the work of a group is, in the words of who reports it. None of them
 *  means anything to the app, so all of it is only text, and the links open elsewhere. */
export function ProgressPanel({ progress, from, ended, apart, compact }: ProgressPanelProps) {
  const { title, steps = [], current = 0, status, blocker, links = [], updated_at: updated } = progress
  const [error, setError] = useState('')
  const name = title || 'Progress'
  const remove = () => {
    setError('')
    // The next snapshot takes it away.
    dropProgress(progress).catch((e) => setError(errorMessage(e)))
  }
  const gauge = steps.length > 0 && (
    <div aria-hidden="true" className={cn('mt-1 flex', compact ? 'mt-2 overflow-hidden rounded-full bg-foreground/10' : 'gap-1')}>
      {steps.map((_, i) => (
        <span key={i} data-step={i + 1 === current ? 'current' : undefined} className={cn('flex-1', compact ? cn('h-1.5', i < current && 'bg-primary') : cn('h-1 rounded-full', i + 1 < current && 'bg-glow/50', i + 1 === current && 'bg-glow', i + 1 > current && 'bg-muted'))} />
      ))}
    </div>
  )
  return (
    <div role="group" aria-label={`Progress: ${name}`} data-progress className={cn(compact ? 'px-3.5 pb-2.5 pt-1.5' : 'glass rounded-[1.375rem] px-4 pb-3.5 pt-2')}>
      <div className="flex min-h-9 items-center gap-2.5">
        <h3 className="min-w-0 break-words text-[15px] font-semibold tracking-[-0.01em]">{name}</h3>
        <span className={cn('ml-auto flex shrink-0 items-center gap-1.5 text-[13px] tabular-nums', compact ? 'text-primary' : 'text-muted-foreground')}>
          {current > 0 && `${current} of ${steps.length}`}
          {/* Another server takes that only from its own pages. */}
          {!serverOf(progress.group_key) && <Tip label="Remove">
            <Button variant="ghost" size="sm" className="min-tap-44 h-8 w-8 p-0" aria-label={`Remove the progress ${name}`} onClick={remove}>
              <X aria-hidden="true" className="h-3.5 w-3.5" />
            </Button>
          </Tip>}
        </span>
      </div>
      {!compact && gauge}
      {compact ? (
        (current > 0 || status) && (
          <p className="break-words text-sm text-muted-foreground">
            {current > 0 && <span>{steps[current - 1]}</span>}
            {current > 0 && status && ' · '}
            {status && <span>{status}</span>}
          </p>
        )
      ) : (
        <>
          {current > 0 && <p className="mt-2 break-words text-[15px]">{steps[current - 1]}</p>}
          {status && <p className="mt-1 break-words text-sm text-muted-foreground">{status}</p>}
        </>
      )}
      {compact && gauge}
      {blocker && (
        <p className={cn(alertVariants({ variant: 'warning', size: 'compact' }), 'mt-2')}>
          <span className="font-medium">Blocked: </span>
          {blocker}
        </p>
      )}
      {links.length > 0 && (
        <p className="mt-1.5 flex flex-wrap gap-x-4 text-sm">
          {links.map((link, i) => (
            <a key={i} href={link.url} target="_blank" rel="noreferrer" title={link.url} className="inline-flex min-w-0 min-tap-44 items-center gap-1 underline underline-offset-2 hover:text-foreground">
              <span className="min-w-0 break-words">{link.label}</span>
              <ExternalLink aria-hidden="true" className="h-3 w-3 shrink-0" />
            </a>
          ))}
        </p>
      )}
      <div className={cn(compact && 'mt-0.5 flex flex-wrap items-baseline gap-x-3')}>
        {steps.length > 0 && (
          <div className={cn(compact ? '-ml-2' : '-ml-2 mt-1')}>
            <Fold label="All steps">
              {() => (
                <ol className="ml-2 list-inside list-decimal space-y-1 text-sm text-muted-foreground">
                  {steps.map((step, i) => (
                    <li key={i} aria-current={i + 1 === current ? 'step' : undefined} className={cn('break-words', i + 1 === current && 'font-medium text-foreground')}>
                      {step}
                    </li>
                  ))}
                </ol>
              )}
            </Fold>
          </div>
        )}
        <p className={cn('min-w-0 break-words text-xs text-muted-foreground', !compact && 'mt-1.5')}>
          {apart && <ServerLabel of={progress.group_key} className="mr-3 align-bottom" />}
          {from && apart && progress.session && !ended ? (
            <Link to="/sessions/$sessionId" params={{ sessionId: progress.session }} className="inline-flex min-tap-44 items-center underline underline-offset-2 hover:text-foreground">
              {from}
            </Link>
          ) : (
            from
          )}
          {from && ', '}
          {`reported ${formatRelative(updated)}`}
          {ended && '. Its session has ended.'}
        </p>
      </div>
      {error && <p role="alert" className="mt-1 text-xs text-destructive-text">{error}</p>}
    </div>
  )
}
