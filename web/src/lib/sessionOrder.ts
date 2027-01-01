import type { Listed, ListedSession, OutsideWait } from '@/hooks/useSessionSource'
import { isQuestion, viewOf, type SessionView } from './sessionState'

/** A session with the helpers that hang under it. */
export interface Block {
  item: ListedSession
  helpers: ListedSession[]
  project?: NonNullable<ListedSession['group']>
}

export interface ListGroup {
  key: string
  title: string
  /** Its sessions wait for the user. */
  waits: boolean
  blocks: Block[]
  outside: OutsideWait[]
}

export const ARRIVALS = 'new sessions'

/** Whether it waits for the user, as far as anybody knows. */
export const isWaiting = (item: ListedSession) => {
  const view = rosterView(item)
  return view === 'needs_you' || view === 'finished'
}
/** Whether its agent cannot go on, as opposed to one that finished its turn. */
export const isBlocked = (item: ListedSession) => rosterView(item) === 'needs_you'

const rosterView = ({ session, wait, stale }: ListedSession) => viewOf(session, session.state === 'dead' || session.agent_exited ? undefined : wait, stale)
const byStart = (a: ListedSession, b: ListedSession) => Date.parse(a.session.created_at) - Date.parse(b.session.created_at) || a.ref.localeCompare(b.ref)
const byWait = (a: ListedSession, b: ListedSession) => Date.parse(a.wait!.since) - Date.parse(b.wait!.since) || a.ref.localeCompare(b.ref)

/** Activity younger than this counts as now, so that agents that work side by side do not keep changing places. */
const JUST_NOW_MS = 60_000

/** When a session last did something, as far as that tells it from another. */
const activeAt = ({ session }: ListedSession, recent: number) => Math.min(Date.parse(session.last_activity ?? session.created_at), recent)
const blockActiveAt = ({ item, helpers }: Block, recent: number) => Math.max(...[item, ...helpers].map((one) => activeAt(one, recent)))

/** The session at the top of those that look after this one. */
function leadOf(item: ListedSession, byRef: ReadonlyMap<string, ListedSession>): ListedSession {
  const seen = new Set<string>()
  let lead = item
  while (lead.helperOf && !seen.has(lead.ref)) {
    seen.add(lead.ref)
    const next = byRef.get(lead.helperOf)
    if (!next || next.group?.key !== item.group?.key) break
    lead = next
  }
  return lead
}

/** The sessions of one group, the last active first. A helper stands with its lead, in the order of its start. */
function blocksOf(members: ListedSession[], byRef: ReadonlyMap<string, ListedSession>, recent: number, project?: Block['project']): Block[] {
  const here = new Set(members.map((item) => item.ref))
  const lead = (item: ListedSession) => leadOf(item, byRef)
  // The helpers of a session that has moved up stay where they were: in its place.
  const roots = members.filter((item) => lead(item) === item || !here.has(lead(item).ref))
  return roots
    .map((item) => ({ item, project, helpers: members.filter((other) => other !== item && lead(other) === item).sort(byStart) }))
    .sort((a, b) => blockActiveAt(b, recent) - blockActiveAt(a, recent) || byStart(lead(a.item), lead(b.item)) || byStart(a.item, b.item))
}

const STATUSES: { key: string; title: string; views: SessionView[] }[] = [
  { key: 'live', title: 'Live', views: ['running'] },
  { key: 'paused', title: 'Paused', views: ['paused'] },
  { key: 'idle', title: 'Idle', views: ['idle'] },
  { key: 'transition', title: 'Starting or stopping', views: ['starting', 'stopping'] },
  { key: 'open', title: 'Open', views: ['open'] },
  { key: 'away', title: 'Out of reach', views: ['away'] },
  // The agent exited, but there is still a terminal to open or close.
  { key: 'exited', title: 'Agent exited', views: ['ended'] },
]

/** Status takes priority across projects. Within a status, the last active project and session come first,
 *  and those without a project last. */
export function arrange({ sessions, outside }: Listed, now = Date.now()): ListGroup[] {
  const recent = now - JUST_NOW_MS
  const active = sessions.filter(({ session }) => session.state !== 'dead')
  const byRef = new Map(active.map((item) => [item.ref, item]))
  const waiting = (key: string, title: string, found: ListedSession[], others: OutsideWait[]): ListGroup => ({
    key, title, waits: true, blocks: found.sort(byWait).map((item) => ({ item, helpers: [] })), outside: others,
  })
  const views = new Map(active.map((item) => [item, rosterView(item)]))
  const blocked = active.filter((item) => views.get(item) === 'needs_you')
  const finished = active.filter((item) => views.get(item) === 'finished')

  // One that waits still counts as part of its group, so that the others stay in their place.
  const groups = new Map<string, ListedSession[]>()
  for (const item of [...active].sort(byStart)) if (item.group) groups.set(item.group.key, [...(groups.get(item.group.key) ?? []), item])
  const own = [...groups].filter(([, members]) => members.length > 1)
  const grouped = new Set(own.map(([key]) => key))
  const projects = own.map(([, members]) => ({ members, project: members[0].group }))
  const alone = active.filter((item) => !item.group || !grouped.has(item.group.key))

  return [
    waiting('needs you', 'Needs you', blocked, outside.filter(asksOutside)),
    waiting('finished', 'Finished', finished, outside.filter((item) => !asksOutside(item))),
    ...STATUSES.map(({ key, title, views: statuses }): ListGroup => {
      const blocksIn = (members: ListedSession[], project?: Block['project']) =>
        blocksOf(members.filter((item) => statuses.includes(views.get(item)!)), byRef, recent, project)
      // The first block of a project is its last active one. The sort keeps ties in the order of their start.
      const inProjects = projects
        .map(({ members, project }) => blocksIn(members, project))
        .filter((blocks) => blocks.length > 0)
        .sort((a, b) => blockActiveAt(b[0], recent) - blockActiveAt(a[0], recent))
      return { key, title, waits: false, outside: [], blocks: [...inProjects.flat(), ...blocksIn(alone)] }
    }),
  ].filter(({ blocks, outside: others }) => blocks.length + others.length > 0)
}

export const inOrder = (groups: ListGroup[]): ListedSession[] => groups.flatMap(({ blocks }) => blocks.flatMap(({ item, helpers }) => [item, ...helpers]))

/** Keep the surviving rows in order while still showing their current state. */
export function keepOrder(groups: ListGroup[], sessions: ListedSession[]): ListGroup[] {
  const now = new Map(sessions.filter(({ session }) => session.state !== 'dead').map((item) => [item.ref, item]))
  return groups.map((group) => ({
    ...group,
    blocks: group.blocks.flatMap(({ item, helpers, project }) => {
      const lead = now.get(item.ref)
      const stillHere = helpers.flatMap(({ ref }) => now.get(ref) ?? [])
      return lead ? [{ item: lead, helpers: stillHere, project }] : stillHere.map((helper) => ({ item: helper, helpers: [], project }))
    }),
  })).filter(({ blocks, outside }) => blocks.length + outside.length > 0)
}

/** Names everything that waits, each wait on its own. */
export const waitKeys = ({ sessions, outside }: Listed): string[] => [
  ...sessions.filter(isWaiting).map(({ ref, wait }) => `${ref} ${wait!.key}`),
  ...outside.map(({ server, wait }) => `outside ${server} ${wait.key}`),
]

const asksOutside = ({ wait }: OutsideWait) => isQuestion(wait)

/** How many need an answer, those from outside the app included, but for the session that is open. */
export const waitCount = ({ sessions, outside }: Listed, open?: string) => sessions.filter((item) => item.ref !== open && isBlocked(item)).length + outside.filter(asksOutside).length

/** What needs an answer on the servers that a filter hides. */
export function hiddenWaits({ sessions, outside }: Listed, filter: string | null): { count: number; servers: string[] } {
  if (filter === null) return { count: 0, servers: [] }
  const hidden = [...sessions.filter(isBlocked), ...outside.filter(asksOutside)].filter(({ server }) => server !== filter)
  return { count: hidden.length, servers: [...new Set(hidden.map(({ server }) => server))] }
}

export const onServer = <T extends Listed>(listed: T, filter: string | null): Listed =>
  filter === null ? listed : { sessions: listed.sessions.filter(({ server }) => server === filter), outside: listed.outside.filter(({ server }) => server === filter) }

/** Whether something needs an answer on a server. */
export const waitsOn = (listed: Listed, server: string) => {
  const { sessions, outside } = onServer(listed, server)
  return sessions.some(isBlocked) || outside.some(asksOutside)
}
