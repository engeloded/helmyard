import { ExternalLink } from 'lucide-react'
import type { ServerStatus } from '@/api/servers'
import type { ReactNode } from 'react'
import { Fold } from '@/components/Fold'
import { OpenShell } from '@/components/OpenShell'
import { ProgressPanel } from '@/components/ProgressPanel'
import { SessionRow } from '@/components/SessionRow'
import type { ActionsOf } from '@/components/SessionDialogs'
import type { Group, GroupInfo, LiveSession, Session, Snapshot } from '@/api/types'
import { plural } from '@/lib/plural'
import { formatRelative } from '@/lib/relativeTime'
import { serverOf } from '@/lib/serverRef'
import { sessionLabel } from '@/lib/sessionName'
import { finishedOf, isAway, questionsOf, viewOf, waitFor } from '@/lib/sessionState'

/** The folders of some sessions, that of the most sessions first. */
function foldersOf(sessions: Pick<Session, 'cwd'>[]): string[] {
  const count = new Map<string, number>()
  for (const { cwd } of sessions) count.set(cwd, (count.get(cwd) ?? 0) + 1)
  return [...count].sort((a, b) => b[1] - a[1]).map(([cwd]) => cwd)
}

/** The groups side by side. */
const GRID = 'grid items-start gap-x-5 gap-y-5 md:grid-cols-2'

/** How many helpers hang under a session before the others are folded. One that waits always shows. */
const HELPERS_SHOWN = 3

/** GroupCard has the panes of one group under its name. */
function GroupCard({ group, server = '', note, folders, children }: { group: GroupInfo; server?: string; note?: ReactNode; folders: string[]; children: ReactNode }) {
  const where = { ticket_key: group.ticket_key, group: group.kind === 'name' ? group.title : undefined }
  return (
    <section aria-label={group.title} className="min-w-0">
      <div className="mb-1.5 flex min-h-8 flex-wrap items-center gap-x-3 px-1.5 text-muted-foreground">
        <h3 className="min-w-0 break-words text-sm font-medium">{group.title}</h3>
        {!group.url && group.ticket_key && group.ticket_key !== group.title && <span className="text-xs">{group.ticket_key}</span>}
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
        <span className="ml-auto flex flex-wrap items-center gap-x-3 text-xs">
          {note}
          <OpenShell folders={folders} place={group.title} server={server} {...where} />
        </span>
      </div>
      <div className="space-y-3">{children}</div>
    </section>
  )
}

/** The live sessions in the groups of the server, in its order. A helper hangs under the
 *  session it helps, where that one is in the same group. */
export function LiveGroups({ snapshot, servers, ...context }: { snapshot: Snapshot; servers?: ServerStatus[]; actionsOf: ActionsOf }) {
  const byId = new Map(snapshot.sessions.map((s) => [s.id, s]))
  const questions = questionsOf(snapshot)
  const finished = finishedOf(snapshot)
  const grouped = new Set(snapshot.groups.flatMap((g) => g.session_ids))
  const alone = snapshot.sessions.filter((s) => !grouped.has(s.id))

  const rows = (ids: string[]) => {
    const inside = ids.flatMap((id) => byId.get(id) ?? [])
    const here = new Set(ids)
    const folded = (s: LiveSession) => Boolean(s.helper_of && here.has(s.helper_of))
    const row = (s: LiveSession, under = false) => {
      const lead = !folded(s) && s.helper_of ? byId.get(s.helper_of) : undefined
      return (
        <SessionRow
          key={s.id}
          session={s}
          view={viewOf(s, waitFor(snapshot, s.id), isAway(s.id, servers))}
          helperOf={lead && sessionLabel(lead)}
          under={under}
          {...context.actionsOf(s)}
        />
      )
    }
    return inside
      .filter((s) => !folded(s))
      .map((s) => {
        const helpers = inside.filter((h) => h.helper_of === s.id)
        const urgent = [...helpers.filter((h) => questions.has(h.id)), ...helpers.filter((h) => finished.has(h.id))]
        const quiet = helpers.filter((h) => !urgent.includes(h))
        const room = Math.max(0, HELPERS_SHOWN - urgent.length)
        const folded = quiet.slice(room)
        return (
          <div key={s.id}>
            {row(s)}
            {[...urgent, ...quiet.slice(0, room)].map((h) => row(h, true))}
            {folded.length > 0 && (
              <div className="ml-8 mr-3">
                <Fold label={`${plural(folded.length, 'more helper')}`}>{() => <div className="-ml-8 -mr-3">{folded.map((h) => row(h, true))}</div>}</Fold>
              </div>
            )}
          </div>
        )
      })
  }

  // A report is of the group's work, so it stands above its sessions.
  const reports = (key: string) =>
    snapshot.progress
      .filter((p) => p.group_key === key)
      .map((p, _, all) => {
        const session = p.session ? byId.get(p.session) : undefined
        return (
          <ProgressPanel
            key={p.session ?? key}
            progress={p}
            from={session && all.length > 1 ? sessionLabel(session) : undefined}
            ended={Boolean(p.session) && !session}
          />
        )
      })

  // Counted here: an older server counts finished turns among what waits in a group.
  const head = (group: Group) => {
    const asking = group.session_ids.filter((id) => questions.has(id)).length
    const done = group.session_ids.filter((id) => finished.has(id)).length
    return (
      <>
        {asking > 0 && <span className="font-medium text-warning-foreground">{asking} waiting</span>}
        {done > 0 && <span className="font-medium text-news-text">{done} finished</span>}
        {group.last_activity && <span>active {formatRelative(group.last_activity)}</span>}
      </>
    )
  }

  return (
    <div className={GRID}>
      {snapshot.groups.map((group) => (
        <GroupCard key={group.key} group={group} server={serverOf(group.key)} note={head(group)} folders={foldersOf(group.session_ids.flatMap((id) => byId.get(id) ?? []))}>
          {reports(group.key)}
          {rows(group.session_ids)}
        </GroupCard>
      ))}
      {/* The configuration can leave sessions without a group. */}
      {alone.length > 0 && <GroupCard group={{ title: 'Other sessions', kind: 'folder' }} folders={foldersOf(alone)}>{reports('')}{rows(alone.map((s) => s.id))}</GroupCard>}
    </div>
  )
}
