import { useEffect, useRef, useState, type ReactNode } from 'react'
import { useSearch } from '@tanstack/react-router'
import { GitPullRequest, RefreshCw, Search } from 'lucide-react'
import { PullDetail } from '@/components/pulls/PullDetail'
import { PullRow } from '@/components/pulls/PullRow'
import { PullsStatus } from '@/components/pulls/PullsStatus'
import { ASKS_GITHUB, GitHubButton } from '@/components/pulls/TurnOn'
import { Section } from '@/components/Section'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Tip } from '@/components/ui/tip'
import { usePageTitle } from '@/hooks/usePageTitle'
import { usePulls } from '@/hooks/usePulls'
import { pullSearch, pullSections, selectedPull } from '@/lib/pulls'
import { formatRelative } from '@/lib/relativeTime'
import { cn } from '@/lib/utils'
import { useShell } from '../shellContext'

const Quiet = ({ className, children }: { className?: string; children: ReactNode }) => <p className={cn('py-10 text-center text-sm text-muted-foreground', className)}>{children}</p>

/** The user's open pull requests, by what can be done about them. */
export function PullsPage() {
  const { snapshot } = useShell()
  const { list, error, tryAgain, asking, take } = usePulls(snapshot?.pulls?.updated_at ?? '')
  const { pr } = useSearch({ strict: false, select: pullSearch })
  const [text, setText] = useState('')
  const heading = useRef<HTMLHeadingElement>(null)
  const rows = useRef<HTMLDivElement>(null)
  // Undefined means the list was already shown, null means details had no matching row.
  const previousId = useRef<string | null | undefined>(undefined)
  const pull = selectedPull(list?.items ?? [], pr)
  const selectedId = pull?.id
  usePageTitle('Pull requests')

  useEffect(() => {
    if (pr) {
      previousId.current = selectedId ?? null
      return
    }
    if (previousId.current === undefined) return
    const row = Array.from(rows.current?.querySelectorAll<HTMLLIElement>('[data-pull]') ?? [])
      .find((item) => item.dataset.pull === previousId.current)
    const target = row?.querySelector('a') ?? heading.current
    target?.focus()
    previousId.current = undefined
  }, [pr, selectedId])

  const on = list?.status === 'on'
  const sections = on ? pullSections(list.items, text) : []
  const isFirst = on && !list.fetched_at && !list.error
  const busy = asking || Boolean(list?.refreshing)
  return (
    <div className={cn('@container mx-auto space-y-5', pr ? 'max-w-6xl' : 'max-w-4xl')}>
      <div className="flex items-end gap-3">
        <div className="min-w-0 flex-1">
          <h1 ref={heading} tabIndex={-1} className="outline-none text-[1.75rem] font-display font-normal leading-[1.08] tracking-[-0.02em] md:pt-2 md:text-[2.625rem]">Pull requests</h1>
          {on && list.fetched_at && (
            <p className="mt-1 text-sm text-muted-foreground">
              {list.login && `${list.login} · `}read {formatRelative(list.fetched_at)}
            </p>
          )}
        </div>
        {on && (
          <Tip label="Read GitHub again">
            <Button size="icon" variant="outline" className="shrink-0" aria-label="Read GitHub again" disabled={busy || Boolean(list.error?.must_wait)} onClick={() => void tryAgain()}>
              <RefreshCw aria-hidden="true" className={cn('h-4 w-4', busy && 'motion-safe:animate-spin')} />
            </Button>
          </Tip>
        )}
      </div>

      <div className={cn('grid items-start gap-5', pr && '@[46rem]:grid-cols-[minmax(0,2fr)_minmax(0,3fr)]')}>
        {pr && <PullDetail pr={pr} pull={pull} loading={(!list && !error) || Boolean(isFirst)} />}
        <div ref={rows} className="min-w-0 space-y-5 @[46rem]:col-start-1 @[46rem]:row-start-1">
          {error && (
            <p role="alert" className="text-sm text-destructive-text">
              The pull requests could not be read: {error}
            </p>
          )}
          {!list && !error && <Quiet className="animate-pulse">Loading…</Quiet>}
          {list?.status === 'off' && (
            <Invite title="Your pull requests, at a glance">
              <p>{ASKS_GITHUB}</p>
              <GitHubButton on={false} take={take} />
            </Invite>
          )}
          {list?.status === 'missing' && (
            <Invite title="This needs the program gh">
              <p>
                SessionBay reads your pull requests with GitHub’s own program. Install{' '}
                <a href="https://cli.github.com" target="_blank" rel="noopener noreferrer" className="font-medium text-foreground underline underline-offset-2">
                  gh
                </a>{' '}
                on the machine that runs SessionBay and log in with <code className="font-mono text-foreground">gh auth login</code>.
              </p>
            </Invite>
          )}

          {on && (
            <>
              <PullsStatus list={list} asking={asking} onTryAgain={() => void tryAgain()} />
              {list.items.length > 0 && (
                <div className="relative">
                  <Search aria-hidden="true" className="pointer-events-none absolute left-4 top-1/2 h-4 w-4 -translate-y-1/2 text-muted-foreground" />
                  <Input
                    type="search"
                    value={text}
                    onChange={(e) => setText(e.target.value)}
                    placeholder="Title, repository, branch or number"
                    aria-label="Filter pull requests"
                    className="min-tap-44 h-11 rounded-full bg-card/80 pl-11"
                  />
                </div>
              )}
              {isFirst && <Quiet className="animate-pulse">Reading your pull requests…</Quiet>}
              {!isFirst && list.fetched_at && list.items.length === 0 && <Invite title="All clear">You have no open pull requests.</Invite>}
              {list.items.length > 0 && sections.length === 0 && <Quiet>No pull request matches the filter.</Quiet>}
              {sections.map(({ key, title, pulls }) => (
                <Section key={key} title={title} aside={<span className="tabular-nums">{pulls.length}</span>}>
                  <ul className="glass divide-y divide-border rounded-[1.375rem]">
                    {pulls.map((item) => (
                      <PullRow key={item.id} pull={item} chosen={item.id === selectedId} compact={Boolean(pr)} />
                    ))}
                  </ul>
                </Section>
              ))}
            </>
          )}
        </div>
      </div>
    </div>
  )
}

/** What stands in place of the list when there is nothing to list. */
function Invite({ title, children }: { title: string; children: ReactNode }) {
  return (
    <div className="glass flex flex-col items-center gap-3 rounded-[1.375rem] px-6 py-10 text-center">
      <span aria-hidden="true" className="flex h-12 w-12 items-center justify-center rounded-full bg-primary/10 text-primary">
        <GitPullRequest className="h-6 w-6" />
      </span>
      <h2 className="text-lg font-semibold tracking-[-0.01em]">{title}</h2>
      <div className="flex max-w-md flex-col items-center gap-4 text-sm text-muted-foreground">{children}</div>
    </div>
  )
}
