import { useEffect, useState, type ReactNode } from 'react'
import { Link } from '@tanstack/react-router'
import { AlertCircle, ChevronLeft, ChevronRight, Folder, Search, X } from 'lucide-react'
import { PastRow } from '@/components/PastRow'
import { Section } from '@/components/Section'
import { ServerSelect } from '@/components/ServerSelect'
import { useSessionDialogs } from '@/components/SessionDialogs'
import { Button, buttonVariants } from '@/components/ui/button'
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { PAGE_SIZE, useHistory, useHistorySearch } from '@/hooks/useHistory'
import { usePageTitle } from '@/hooks/usePageTitle'
import { useAgentsOf } from '@/hooks/useAgentsOf'
import { useAway } from '@/hooks/useAway'
import { useQuickStart } from '@/hooks/useQuickStart'
import { byDay } from '@/lib/days'
import { folderName } from '@/lib/folderName'
import { HISTORY_SHOWS, type HistorySearch, type HistoryShow } from '@/lib/historySearch'
import { plural } from '@/lib/plural'
import { ALL_ROSTER_SERVERS, SEARCH_MAX_LENGTH } from '@/lib/sessionsSearch'
import { cn } from '@/lib/utils'
import { viewOf, waitFor } from '@/lib/sessionState'
import { useShell } from '../shellContext'
import { Tip } from '@/components/ui/tip'
import { Alert } from '@/components/ui/alert'

const SHOWS: Record<HistoryShow, string> = { all: 'All', live: 'Live', ended: 'Ended' }

/** Every session there has been, by day, with a search over all of them. */
export function HistoryPage() {
  const { snapshot, toast, servers = [] } = useShell()
  const { search, searchText, setSearchText, update } = useHistorySearch()
  const [changes, setChanges] = useState(0)
  const { data, error } = useHistory(search, snapshot, changes)
  const { actionsOf, dialog } = useSessionDialogs(toast, () => setChanges((n) => n + 1), servers)
  const quick = useQuickStart()
  const agents = useAgentsOf(search.server ?? '').agents
  const live = new Map(snapshot?.sessions.map((s) => [s.id, s]))
  const isAway = useAway()
  const terminated = search.show === 'ended'
  const title = terminated ? 'Terminated sessions' : 'History'
  usePageTitle(title)

  const page = search.page ?? 1
  const pages = data ? Math.max(1, Math.ceil(data.total / PAGE_SIZE)) : 0
  // The list can shrink while its last page is open.
  useEffect(() => {
    if (pages && page > pages) update({ page: pages }, true)
    // `update` is made anew on every render.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [pages, page])

  const filtered = Boolean(search.q || search.agent || search.folder || search.show)
  const names = [...(agents?.items.map((a) => a.name) ?? []), 'shell']
  return (
    <div className="mx-auto max-w-4xl space-y-5">
      <div className="flex flex-wrap items-center justify-between gap-x-3 gap-y-0.5">
        <h1 className="text-[1.75rem] font-display font-normal leading-[1.08] tracking-[-0.02em] md:pt-2 md:text-[2.625rem]">{title}</h1>
        {terminated && (
          <Link to="/sessions" search={{ server: search.server ?? ALL_ROSTER_SERVERS }} className={buttonVariants({ variant: 'outline', size: 'sm' })}>
            Active sessions
          </Link>
        )}
      </div>

      <div className="space-y-2.5">
        <label className="relative block">
          <Search aria-hidden="true" className="absolute left-4 top-1/2 h-4 w-4 -translate-y-1/2 text-muted-foreground" />
          <input
            type="search"
            aria-label="Search sessions"
            placeholder="Name, ticket, folder, agent, model or id"
            className="h-12 w-full rounded-full border border-input bg-card/80 pl-11 pr-4 text-base outline-none placeholder:text-muted-foreground focus-visible:ring-2 focus-visible:ring-ring md:text-sm"
            value={searchText}
            maxLength={SEARCH_MAX_LENGTH}
            onChange={(e) => setSearchText(e.target.value)}
          />
        </label>
        <div className="flex flex-wrap items-center gap-2">
          <Tabs value={search.show ?? 'all'} onValueChange={(next) => update({ show: next === 'all' ? undefined : (next as HistorySearch['show']) })}>
            <TabsList aria-label="Which sessions" className="w-auto">
              {HISTORY_SHOWS.map((show) => (
                <TabsTrigger key={show} value={show}>
                  {SHOWS[show]}
                </TabsTrigger>
              ))}
            </TabsList>
          </Tabs>
          {(servers.length > 0 || search.server) && (
            <ServerSelect
              className="min-tap-44 h-10 max-w-full rounded-full border border-input bg-card/80 px-3.5 text-sm outline-none focus-visible:ring-2 focus-visible:ring-ring"
              value={search.server ?? ''}
              onChoose={(server) => update({ server: terminated && servers.length > 0 ? server : server || undefined, agent: undefined, folder: undefined })}
            />
          )}
          <select
            aria-label="Agent"
            className={cn('min-tap-44 h-10 rounded-full border border-input bg-card/80 px-3.5 text-sm outline-none focus-visible:ring-2 focus-visible:ring-ring', !search.agent && 'text-muted-foreground')}
            value={search.agent ?? ''}
            onChange={(e) => update({ agent: e.target.value || undefined })}
          >
            <option value="">Any agent</option>
            {/* One that is no longer configured can still be asked for. */}
            {[...new Set([...names, ...(search.agent ? [search.agent] : [])])].map((name) => (
              <option key={name}>{name}</option>
            ))}
          </select>
          {search.folder && (
            <Button variant="outline" className="min-w-0 max-w-full gap-2" title={search.folder} aria-label={`Only in ${search.folder}. Show all folders`} onClick={() => update({ folder: undefined })}>
              <Folder aria-hidden="true" className="h-4 w-4 shrink-0" />
              <span className="truncate">{folderName(search.folder)}</span>
              <X aria-hidden="true" className="h-3.5 w-3.5 shrink-0" />
            </Button>
          )}
          {data && (
            <span role="status" className="ml-auto px-1.5 text-xs tabular-nums text-muted-foreground">
              {plural(data.total, 'session')}
            </span>
          )}
        </div>
      </div>

      {error && (
        <Alert className="flex items-center gap-2">
          <AlertCircle aria-hidden="true" className="h-4 w-4 shrink-0" />
          {error}
        </Alert>
      )}
      {!data && !error && <Quiet className="animate-pulse">Loading…</Quiet>}
      {data?.total === 0 && <Quiet>{filtered ? 'No session matches.' : 'There are no sessions yet.'}</Quiet>}

      {data?.left_out ? (
        <p className="px-1.5 text-sm text-muted-foreground">
          {plural(data.left_out, 'session')} on this page {data.left_out === 1 ? 'is' : 'are'} of a kind that this SessionBay does not know. Update this one to see{' '}
          {data.left_out === 1 ? 'it' : 'them'}.
        </p>
      ) : null}
      {data &&
        byDay(data.items, (s) => (s.state === 'dead' ? (s.end?.at ?? s.updated_at) : s.updated_at)).map(({ day, items }, i) => (
          <Section key={`${day} ${i}`} title={day}>
            <ul className="glass divide-y divide-border rounded-[1.375rem]">
              {items.map((session) => (
                <PastRow
                  key={session.id}
                  session={session}
                  view={viewOf(live.get(session.id) ?? session, waitFor(snapshot, session.id), isAway(session.id) && session.state !== 'dead')}
                  query={search.q}
                  {...actionsOf(session)}
                  onResume={() => void quick.resume(session)}
                />
              ))}
            </ul>
          </Section>
        ))}

      {pages > 1 && (
        <div className="flex items-center justify-between px-1.5">
          <span className="text-xs text-muted-foreground">
            Page {Math.min(page, pages)} of {pages}
          </span>
          <div className="flex gap-1.5">
            <Tip label="Previous page">
              <Button size="sm" variant="outline" aria-label="Previous page" disabled={page <= 1} onClick={() => update({ page: page - 1 })}>
                <ChevronLeft aria-hidden="true" className="h-4 w-4" />
              </Button>
            </Tip>
            <Tip label="Next page">
              <Button size="sm" variant="outline" aria-label="Next page" disabled={page >= pages} onClick={() => update({ page: page + 1 })}>
                <ChevronRight aria-hidden="true" className="h-4 w-4" />
              </Button>
            </Tip>
          </div>
        </div>
      )}
      {dialog}
    </div>
  )
}

const Quiet = ({ className, children }: { className?: string; children: ReactNode }) => (
  <p className={cn('py-10 text-center text-sm text-muted-foreground', className)}>{children}</p>
)
