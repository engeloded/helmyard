import { useEffect, useRef } from 'react'
import { Link } from '@tanstack/react-router'
import { ExternalLink, MoreHorizontal, X } from 'lucide-react'
import type { Pull, PullChecks } from '@/api/types'
import { Button, buttonVariants } from '@/components/ui/button'
import { DropdownMenu, DropdownMenuContent, DropdownMenuTrigger } from '@/components/ui/dropdown-menu'
import { Tip } from '@/components/ui/tip'
import { OpenInItems } from '@/components/workspace/OpenIn'
import { githubPullTarget, notesOf, stateWords } from '@/lib/pulls'
import { webUrl } from '@/lib/serverRef'
import { mayTakeFocus } from '@/lib/workspace/pane'
import { useCanSplit } from '@/lib/workspace/useCanSplit'
import { PullFailures } from './PullFailures'

function checkSummary(checks: PullChecks | undefined) {
  if (!checks) return 'Check summary unavailable'
  if (checks.total === 0) return 'No checks'
  const counts = [
    [checks.passed, 'passed'],
    [checks.failed, 'failed'],
    [checks.running, 'running'],
    [checks.stopped ?? 0, 'stopped'],
  ] as const
  const summary = counts.filter(([count]) => count > 0).map(([count, status]) => `${count} ${status}`).join(' · ')
  return checks.more ? `${summary} · More checks on GitHub` : summary
}

export function PullDetail({ pr, pull, loading }: { pr: string; pull: Pull | undefined; loading: boolean }) {
  const target = githubPullTarget(pr)
  const repo = pull?.repo ?? target?.repo
  const number = pull?.number ?? target?.number
  const identity = repo && `${repo} #${number}`
  const github = webUrl(pull?.url) ?? target?.url
  const canSplit = useCanSplit()
  const panel = useRef<HTMLElement>(null)
  const notes = pull ? notesOf(pull) : []

  useEffect(() => {
    if (!mayTakeFocus()) return
    panel.current?.focus({ preventScroll: true })
    panel.current?.scrollIntoView?.({ block: 'nearest' })
  }, [pr])

  return (
    <section
      ref={panel}
      aria-label="Pull request details"
      tabIndex={-1}
      className="glass min-w-0 scroll-m-3 space-y-5 rounded-[1.375rem] p-4 outline-none focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-ring @[46rem]:sticky @[46rem]:top-2 @[46rem]:col-start-2 @[46rem]:row-start-1 @[46rem]:p-5"
    >
      <div className="flex items-start gap-2">
        <div className="min-w-0 flex-1 space-y-1.5 [overflow-wrap:anywhere]">
          {pull && <p className="font-mono text-xs text-muted-foreground">{identity}</p>}
          <h2 className="text-xl font-semibold leading-tight tracking-[-0.02em]">{pull?.title ?? identity ?? 'Pull request'}</h2>
        </div>
        <Tip label="Close details">
          <Link to="/pulls" search={{}} activeOptions={{ exact: true }} aria-label="Close details" className={buttonVariants({ variant: 'ghost', size: 'icon', className: '-mr-1 -mt-1 shrink-0' })}>
            <X aria-hidden="true" className="h-4 w-4" />
          </Link>
        </Tip>
      </div>
      {pull ? (
        <dl className="space-y-3 border-t border-border pt-4 text-sm [overflow-wrap:anywhere]">
          <div>
            <dt className="font-medium">Branch</dt>
            <dd className="text-muted-foreground"><code>{pull.branch}</code> into <code>{pull.base}</code></dd>
          </div>
          <div>
            <dt className="font-medium">Status</dt>
            <dd className="text-muted-foreground">
              {pull.draft && pull.reason !== 'draft' && 'Draft · '}{stateWords(pull)}
              {notes.length > 0 && ` · ${notes.join(' · ')}`}
            </dd>
          </div>
          <div>
            <dt className="font-medium">Checks</dt>
            <dd className="text-muted-foreground">
              {checkSummary(pull.checks)}
              {pull.checks && <PullFailures checks={pull.checks} />}
            </dd>
          </div>
        </dl>
      ) : (
        <p role="status" className="text-sm text-muted-foreground">
          {loading ? 'Loading pull request details…' : 'SessionBay has no cached details for this pull request.'}
        </p>
      )}
      <div className="flex flex-wrap items-center gap-2">
        {github && (
          <a href={github} target="_blank" rel="noopener noreferrer" className={buttonVariants({ variant: 'outline', className: 'gap-2' })}>
            Open on GitHub <ExternalLink aria-hidden="true" className="h-3.5 w-3.5" />
          </a>
        )}
        {canSplit && (
          <DropdownMenu>
            <DropdownMenuTrigger asChild>
              <Tip label="Open pull request in workspace">
                <Button variant="ghost" size="icon" aria-label="Open pull request in workspace">
                  <MoreHorizontal aria-hidden="true" className="h-5 w-5" />
                </Button>
              </Tip>
            </DropdownMenuTrigger>
            <DropdownMenuContent align="start">
              <OpenInItems href={`/pulls?pr=${encodeURIComponent(pr)}`} />
            </DropdownMenuContent>
          </DropdownMenu>
        )}
      </div>
    </section>
  )
}
