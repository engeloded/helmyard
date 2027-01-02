import { Link } from '@tanstack/react-router'
import { ExternalLink } from 'lucide-react'
import type { ReactNode } from 'react'
import { Fold } from '@/components/Fold'
import { OpenShell } from '@/components/OpenShell'
import { SessionRow } from '@/components/SessionRow'
import type { ActionsOf } from '@/components/SessionDialogs'
import type { Group, GroupInfo, LiveSession, Session, Snapshot } from '@/api/types'
import { DEEPEST_INDENT, lineage } from '@/components/DepthMark'
import { plural } from '@/lib/plural'
import { formatRelative } from '@/lib/relativeTime'
import { serverOf } from '@/lib/serverRef'
import { leadsGroup } from '@/lib/sessionOrder'
import { sessionLabel } from '@/lib/sessionName'
import { finishedOf, questionsOf, viewOf } from '@/lib/sessionState'
import { byCreation, sessionTree, startersOf, type Place } from '@/lib/sessionTree'

/** The sessions that wait for the user. */
export const waitingIn = (snapshot: Snapshot | null): ReadonlySet<string> =>
  new Set(snapshot?.needs_you.flatMap((wait) => wait.ledger_id ?? []))

/** The folders of some sessions, that of the most sessions first. */
function foldersOf(sessions: Pick<Session, 'cwd'>[]): string[] {
  const count = new Map<string, number>()
  for (const { cwd } of sessions) count.set(cwd, (count.get(cwd) ?? 0) + 1)
  return [...count].sort((a, b) => b[1] - a[1]).map(([cwd]) => cwd)
}

/** The groups side by side. */
const GRID = 'grid items-start gap-x-5 gap-y-5 md:grid-cols-2'

/** How many helpers of a session show before the others are folded. */
const HELPERS_SHOWN = 3

/** GroupCard has the panes of one group under its name. */
function GroupCard({ group, server = '', note, folders, children }: { group: GroupInfo; server?: string; note?: ReactNode; folders: string[]; children: ReactNode }) {
  const where = { ticket_key: group.ticket_key, group: group.kind === 'name' ? group.title : undefined }
  return (
    <section aria-label={group.title} className="min-w-0">
      <div className="mb-1.5 flex min-h-8 flex-wrap items-center gap-x-3 px-1.5 text-muted-foreground">
        <h3 className="min-w-0 break-words text-sm font-medium">{group.title}</h3>
        {!group.url && (server || !group.board) && group.ticket_key && group.ticket_key !== group.title && <span className="text-xs">{group.ticket_key}</span>}
        {group.url && (
          <a
            href={group.url}
            target="_blank"
            rel="noreferrer"
            className="inline-flex min-tap-44 items-center gap-1 text-xs underline-offset-2 hover:text-foreground hover:underline"
            aria-label={`Open ticket ${group.ticket_key}`}
          >
            {/* A title from the tracker does not say which ticket it is. */}
            {group.ticket_key === group.title ? 'Ticket' : group.ticket_key}
            <ExternalLink aria-hidden="true" className="h-3 w-3" />
          </a>
        )}
        {/* The boards here are of this server. */}
        {!group.url && group.board && group.ticket_key && !server && (
          <Link
            to="/tasks"
            search={{ project: group.project, board: group.board, ticket: group.ticket_key }}
            className="inline-flex min-tap-44 items-center text-xs underline-offset-2 hover:text-foreground hover:underline"
            aria-label={`Open ticket ${group.ticket_key}`}
          >
            {group.ticket_key === group.title ? 'Ticket' : group.ticket_key}
          </Link>
        )}
        <span className="ml-auto flex flex-wrap items-center gap-x-3 text-xs">
          {note}
          <OpenShell folders={folders} place={group.title} server={server} {...where} />
        </span>
      </div>
      <div className="space-y-3">{children}</div>
    </section>
  )
}

/** The live sessions in the groups of the server, in its order, without those that wait: they have
 *  their cards at the top of the page. A helper hangs under the session it helps, where that one is
 *  in the same group, and says whom it helps where that one is elsewhere. */
export function LiveGroups({ snapshot, actionsOf }: { snapshot: Snapshot; actionsOf: ActionsOf }) {
  const byId = new Map(snapshot.sessions.map((s) => [s.id, s]))
  const waiting = waitingIn(snapshot)
  const questions = questionsOf(snapshot)
  const finished = finishedOf(snapshot)
  const grouped = new Set(snapshot.groups.flatMap((g) => g.session_ids))
  const alone = snapshot.sessions.filter((s) => !grouped.has(s.id))
  const sessionsOf = (ids: string[]) => ids.flatMap((id) => byId.get(id) ?? [])
  const calm = (sessions: LiveSession[]) => sessions.filter((s) => !waiting.has(s.id))

  // A pane hangs under the one above it while that one shows: one that waits has its card at the top of
  // the page, so those it started stand by themselves and say whom they help.
  const rows = (inside: LiveSession[], group?: Group) => {
    const lead = group && inside.find((s) => leadsGroup(s.id, serverOf(s.id), group))
    const places = sessionTree(inside, { ref: (s) => s.id, above: (s) => startersOf(s, byId).map(({ id }) => id), compare: byCreation, lead })
    // Under one that waits, those it started fall out of the tree: this is the first of them.
    const fallen = ({ item, above }: Place<LiveSession>) => {
      const last = above.findLastIndex((one) => waiting.has(one.id))
      return last === -1 ? undefined : (above[last + 1] ?? item)
    }
    const row = ({ item: s, above }: Place<LiveSession>) => {
      const waits = [...above].reverse().findIndex((one) => waiting.has(one.id))
      const indent = Math.min(waits === -1 ? above.length : waits, DEEPEST_INDENT)
      const starters = startersOf(s, byId)
      const elsewhere = above.length === 0 ? starters[0] : undefined
      const helped = indent === 0 ? (above.at(-1) ?? elsewhere) : undefined
      const pane = <SessionRow key={s.id} session={s} view={viewOf(s)} helperOf={helped && sessionLabel(helped)} indent={indent} depth={above.length} {...lineage(s, starters)} {...actionsOf(s)} />
      return { pane, indent }
    }
    // One that stands by itself below others keeps its distance from the pane above it.
    const shown = (place: Place<LiveSession>) => {
      const { pane, indent } = row(place)
      return indent === 0 && place.above.length > 0 ? <div key={place.item.id} className="pt-3 first:pt-0">{pane}</div> : pane
    }
    return places
      .filter((place) => place.above.length === 0)
      .map(({ item: top }) => {
        const tree = places.filter(({ item, above }) => (above[0] ?? item) === top && !waiting.has(item.id))
        // What still hangs under the top comes first, and then each fallen part, kept together.
        const parts = new Map<LiveSession | undefined, Place<LiveSession>[]>([[undefined, []]])
        for (const place of tree) parts.set(fallen(place), [...(parts.get(fallen(place)) ?? []), place])
        const own = [...parts.values()].flat()
        if (own.length === 0) return null
        const helpers = own.filter(({ item }) => item !== top)
        const folded = helpers.slice(HELPERS_SHOWN)
        return (
          <div key={top.id}>
            {own.filter(({ item }) => item === top).map(shown)}
            {helpers.slice(0, HELPERS_SHOWN).map(shown)}
            {folded.length > 0 && (
              <div className="ml-8 mr-3">
                <Fold label={plural(folded.length, 'more helper')}>
                  {() => <div className="-ml-8 -mr-3">{folded.map(shown)}</div>}
                </Fold>
              </div>
            )}
          </div>
        )
      })
  }

  const head = (sessions: LiveSession[], group?: Group) => {
    const others = calm(sessions)
    const above = sessions.length - others.length
    const asking = sessions.filter((s) => questions.has(s.id)).length
    const done = sessions.filter((s) => finished.has(s.id)).length
    // What the group did last can be of a session that is not here.
    const active = above === 0 ? group?.last_activity : others.flatMap((s) => s.last_activity ?? []).sort((a, b) => Date.parse(b) - Date.parse(a))[0]
    return (
      <>
        {asking > 0 && <span className="font-medium text-warning-foreground">{asking} waiting above</span>}
        {done > 0 && <span className="font-medium text-news-text">{done} finished above</span>}
        {active && <span>active {formatRelative(active)}</span>}
      </>
    )
  }

  return (
    <div className={GRID}>
      {snapshot.groups.map((group) => {
        const sessions = sessionsOf(group.session_ids)
        if (calm(sessions).length === 0) return null
        return (
          <GroupCard key={group.key} group={group} server={serverOf(group.key)} note={head(sessions, group)} folders={foldersOf(sessions)}>
            {rows(sessions, group)}
          </GroupCard>
        )
      })}
      {/* The configuration can leave sessions without a group. */}
      {calm(alone).length > 0 && (
        <GroupCard group={{ title: 'Other sessions', kind: 'folder' }} note={head(alone)} folders={foldersOf(alone)}>
          {rows(alone)}
        </GroupCard>
      )}
    </div>
  )
}
