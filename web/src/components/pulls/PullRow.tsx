import { useRef } from 'react'
import { Link } from '@tanstack/react-router'
import { CircleCheck, CircleX, Clock, Eye, GitPullRequestDraft, LoaderCircle } from 'lucide-react'
import type { Pull, PullChecks } from '@/api/types'
import { Badge } from '@/components/ui/badge'
import { OpenInItems, usePointMenu } from '@/components/workspace/OpenIn'
import { PullFailures } from './PullFailures'
import { githubPullTarget, notesOf, sectionOf, stateWords, type PullSection } from '@/lib/pulls'
import { formatRelative, formatTime } from '@/lib/relativeTime'
import { cn } from '@/lib/utils'

// Each state has an icon of its own besides its colour, and its words stand next to it. Amber is not
// among them: it marks what waits for the user in a session.
const LOOKS: Record<PullSection, { icon: typeof Clock; tile: string; words: string }> = {
  failed: { icon: CircleX, tile: 'bg-destructive-soft text-destructive-text', words: 'text-destructive-text' },
  ready: { icon: CircleCheck, tile: 'bg-success-soft text-success', words: 'text-success' },
  running: { icon: LoaderCircle, tile: 'bg-primary/10 text-primary', words: 'text-foreground' },
  waiting: { icon: Clock, tile: 'bg-muted text-muted-foreground', words: 'text-muted-foreground' },
  review: { icon: Eye, tile: 'bg-primary/10 text-primary', words: 'text-muted-foreground' },
}

/** One pull request. The row opens its details and a failed check opens its own page. */
export function PullRow({ pull, chosen, compact }: { pull: Pull; chosen: boolean; compact: boolean }) {
  const section = sectionOf(pull)
  const { icon, tile, words } = LOOKS[section]
  const Icon = pull.draft && section === 'waiting' ? GitPullRequestDraft : icon
  const pr = githubPullTarget(pull.url)?.url ?? pull.id
  const href = `/pulls?pr=${encodeURIComponent(pr)}`
  const point = usePointMenu(<OpenInItems href={href} />, (event) => {
    event.preventDefault()
    rowLink.current?.focus()
  })
  const rowLink = useRef<HTMLAnchorElement>(null)
  const notes = compact ? [] : notesOf(pull)

  return (
    <li
      data-pull={pull.id}
      data-chosen={chosen || undefined}
      onContextMenu={(event) => {
        if ((event.target as Element).closest('a[target="_blank"]')) return
        point.onContextMenu(event)
      }}
      className={cn(
        'group relative flex gap-3 px-4 py-3.5 outline-none first:rounded-t-[1.375rem] last:rounded-b-[1.375rem] md:gap-4',
        // In light a row lifts toward white: a darker tint over the red of a failed one looks muddy.
        'hover:bg-card/70 dark:hover:bg-foreground/[0.04]',
        chosen && 'bg-card/80 ring-2 ring-inset ring-ring dark:bg-primary/10',
      )}
    >
      <span aria-hidden="true" className={cn('mt-0.5 flex h-8 w-8 shrink-0 items-center justify-center rounded-full', tile)}>
        <Icon className={cn('h-4 w-4', section === 'running' && 'motion-safe:animate-spin motion-safe:[animation-duration:2.5s]')} />
      </span>
      <div className={cn('min-w-0 flex-1', !compact && 'md:flex md:items-start md:gap-6')}>
        <div className="min-w-0 flex-1">
          <p className={cn('break-words font-semibold leading-snug tracking-[-0.01em] [overflow-wrap:anywhere]', compact ? 'text-sm' : 'text-[17px]')}>
            <Link
              ref={rowLink}
              to="/pulls"
              search={{ pr }}
              activeOptions={{ exact: true }}
              aria-current={chosen ? 'page' : undefined}
              className="outline-none after:absolute after:inset-0 after:rounded-[1.25rem] focus-visible:after:ring-2 focus-visible:after:ring-inset focus-visible:after:ring-ring"
            >
              {pull.title}
            </Link>
          </p>
          <p className="mt-1 flex min-w-0 flex-wrap items-center gap-x-2.5 gap-y-1 text-xs text-muted-foreground">
            <span className="min-w-0 font-mono text-foreground/80 [overflow-wrap:anywhere]">
              {pull.repo} #{pull.number}
            </span>
            <span className="min-w-0 max-w-full truncate font-mono" title={`${pull.branch} into ${pull.base}`}>
              {pull.branch}
            </span>
            {pull.draft && pull.reason !== 'draft' && <Badge variant="muted">Draft</Badge>}
          </p>
          <p className={cn('mt-1.5 text-sm', !compact && 'md:hidden')}>
            <span className={cn('font-medium', words)}>{stateWords(pull)}</span>
            <span className="text-xs text-muted-foreground" title={formatTime(pull.updated_at)}>
              {' · '}
              {formatRelative(pull.updated_at)}
            </span>
          </p>
          {!compact && (section === 'failed' || section === 'running') && pull.checks && pull.checks.total > 1 && <Meter checks={pull.checks} />}
          {!compact && section === 'failed' && pull.checks && <PullFailures checks={pull.checks} />}
          {notes.length > 0 && <p className="mt-1.5 text-xs text-muted-foreground">{notes.join(' · ')}</p>}
        </div>
        {!compact && <div className="hidden w-60 shrink-0 text-balance text-right md:block">
          <p className={cn('text-sm font-medium', words)}>{stateWords(pull)}</p>
          <p className="mt-0.5 text-xs text-muted-foreground" title={formatTime(pull.updated_at)}>
            Updated {formatRelative(pull.updated_at)}
          </p>
        </div>}
      </div>
      {point.menu}
    </li>
  )
}

/** How far the checks are, at a glance. The words beside it say the same. */
function Meter({ checks }: { checks: PullChecks }) {
  const parts = [
    ['passed', checks.passed, 'bg-success'],
    ['failed', checks.failed, 'bg-destructive'],
    ['stopped', checks.stopped ?? 0, 'bg-muted-foreground'],
    ['running', checks.running, 'bg-primary/35 motion-safe:animate-pulse'],
  ] as const
  return (
    <div aria-hidden="true" data-meter className="mt-2 flex h-1.5 max-w-xs gap-0.5 overflow-hidden rounded-full bg-muted">
      {parts
        .filter(([, count]) => count > 0)
        .map(([name, count, color]) => (
          <span key={name} className={cn('h-full', color)} style={{ flex: `${count} 1 0%` }} />
        ))}
    </div>
  )
}
