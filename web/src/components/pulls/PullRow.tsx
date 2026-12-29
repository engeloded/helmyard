import { useEffect, useRef } from 'react'
import { CircleCheck, CircleX, Clock, ExternalLink, Eye, GitPullRequestDraft, LoaderCircle, X } from 'lucide-react'
import type { Pull, PullChecks } from '@/api/types'
import { Badge } from '@/components/ui/badge'
import { notesOf, sectionOf, stateWords, type PullSection } from '@/lib/pulls'
import { formatRelative, formatTime } from '@/lib/relativeTime'
import { webUrl } from '@/lib/serverRef'
import { cn } from '@/lib/utils'

// Each state has an icon of its own besides its colour, and its words stand next to it. Amber is not
// among them: it marks what waits for the user in a session.
const LOOKS: Record<PullSection, { icon: typeof Clock; tile: string; words: string }> = {
  failed: { icon: CircleX, tile: 'bg-destructive/10 text-destructive-text', words: 'text-destructive-text' },
  ready: { icon: CircleCheck, tile: 'bg-success-soft text-success', words: 'text-success' },
  running: { icon: LoaderCircle, tile: 'bg-primary/10 text-primary', words: 'text-foreground' },
  waiting: { icon: Clock, tile: 'bg-muted text-muted-foreground', words: 'text-muted-foreground' },
  review: { icon: Eye, tile: 'bg-primary/10 text-primary', words: 'text-muted-foreground' },
}

/** One pull request. All of the row opens it on GitHub; a failed check opens its own page. */
export function PullRow({ pull, chosen }: { pull: Pull; chosen?: boolean }) {
  const section = sectionOf(pull)
  const { icon, tile, words } = LOOKS[section]
  const Icon = pull.draft && section === 'waiting' ? GitPullRequestDraft : icon
  const url = webUrl(pull.url)
  const notes = notesOf(pull)
  const row = useRef<HTMLLIElement>(null)
  // An alert leads here: once.
  useEffect(() => {
    if (!chosen) return
    row.current?.scrollIntoView?.({ block: 'center' })
    row.current?.focus({ preventScroll: true })
  }, [chosen])

  return (
    <li
      ref={row}
      data-pull={pull.id}
      data-chosen={chosen || undefined}
      tabIndex={chosen ? -1 : undefined}
      className={cn(
        'group relative flex gap-3 px-4 py-3.5 outline-none first:rounded-t-[1.375rem] last:rounded-b-[1.375rem] md:gap-4',
        // In light a row lifts toward white: a darker tint over the red of a failed one looks muddy.
        url && 'hover:bg-card/70 dark:hover:bg-foreground/[0.04]',
        chosen && 'bg-card/80 ring-2 ring-inset ring-ring dark:bg-primary/10',
      )}
    >
      <span aria-hidden="true" className={cn('mt-0.5 flex h-8 w-8 shrink-0 items-center justify-center rounded-full', tile)}>
        <Icon className={cn('h-4 w-4', section === 'running' && 'motion-safe:animate-spin motion-safe:[animation-duration:2.5s]')} />
      </span>
      <div className="min-w-0 flex-1 md:flex md:items-start md:gap-6">
        <div className="min-w-0 flex-1">
          <p className="break-words text-[17px] font-semibold leading-snug tracking-[-0.01em] [overflow-wrap:anywhere]">
            {url ? (
              <a
                href={url}
                target="_blank"
                rel="noopener noreferrer"
                className="outline-none after:absolute after:inset-0 after:rounded-[1.25rem] focus-visible:after:ring-2 focus-visible:after:ring-inset focus-visible:after:ring-ring"
              >
                {pull.title}
              </a>
            ) : (
              pull.title
            )}
            {url && <ExternalLink aria-hidden="true" className="ml-1.5 inline h-3.5 w-3.5 align-[-0.1em] text-muted-foreground opacity-0 transition-opacity group-hover:opacity-100 pointer-coarse:hidden" />}
          </p>
          <p className="mt-1 flex min-w-0 flex-wrap items-center gap-x-2.5 gap-y-1 text-xs text-muted-foreground">
            <span className="whitespace-nowrap font-mono text-foreground/80">
              {pull.repo} #{pull.number}
            </span>
            <span className="min-w-0 max-w-full truncate font-mono" title={`${pull.branch} into ${pull.base}`}>
              {pull.branch}
            </span>
            {pull.draft && pull.reason !== 'draft' && <Badge variant="muted">Draft</Badge>}
          </p>
          <p className="mt-1.5 text-sm md:hidden">
            <span className={cn('font-medium', words)}>{stateWords(pull)}</span>
            <span className="text-xs text-muted-foreground" title={formatTime(pull.updated_at)}>
              {' · '}
              {formatRelative(pull.updated_at)}
            </span>
          </p>
          {(section === 'failed' || section === 'running') && pull.checks && pull.checks.total > 1 && <Meter checks={pull.checks} />}
          {pull.checks?.failures && section === 'failed' && (
            <ul aria-label="Failed checks" className="mt-2 flex flex-wrap gap-1.5">
              {pull.checks.failures.map((check, i) => (
                <li key={`${check.name} ${i}`} className="min-w-0 max-w-full">
                  <FailedCheck name={check.name} url={webUrl(check.url)} />
                </li>
              ))}
              {pull.checks.failed > pull.checks.failures.length && (
                <li className="self-center px-1 text-xs text-muted-foreground">and {pull.checks.failed - pull.checks.failures.length} more</li>
              )}
            </ul>
          )}
          {notes.length > 0 && <p className="mt-1.5 text-xs text-muted-foreground">{notes.join(' · ')}</p>}
        </div>
        <div className="hidden w-60 shrink-0 text-balance text-right md:block">
          <p className={cn('text-sm font-medium', words)}>{stateWords(pull)}</p>
          <p className="mt-0.5 text-xs text-muted-foreground" title={formatTime(pull.updated_at)}>
            Updated {formatRelative(pull.updated_at)}
          </p>
        </div>
      </div>
    </li>
  )
}

const CHIP = 'relative z-10 inline-flex min-h-7 min-tap-44 max-w-full items-center gap-1.5 rounded-full border border-destructive/40 bg-destructive/10 px-3 text-xs font-medium text-destructive-text'

function FailedCheck({ name, url }: { name: string; url?: string }) {
  const body = (
    <>
      <X aria-hidden="true" className="h-3 w-3 shrink-0" />
      <span className="min-w-0 truncate">{name}</span>
    </>
  )
  if (!url) return <span className={CHIP}>{body}</span>
  return (
    <a href={url} target="_blank" rel="noopener noreferrer" className={cn(CHIP, 'outline-none hover:bg-destructive/20 focus-visible:ring-2 focus-visible:ring-ring')}>
      {body}
    </a>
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
