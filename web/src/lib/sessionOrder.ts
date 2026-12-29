import type { Listed, ListedSession, OutsideWait } from '@/hooks/useSessionSource'
import { isQuestion } from './sessionState'

/** A session with the helpers that hang under it. */
export interface Block {
  item: ListedSession
  helpers: ListedSession[]
}

export interface ListGroup {
  key: string
  title: string
  /** Its sessions wait for the user. */
  waits: boolean
  blocks: Block[]
  outside: OutsideWait[]
}

/** Whether it waits for the user, as far as anybody knows. */
export const isWaiting = ({ wait, stale }: ListedSession) => Boolean(wait) && !stale
/** Whether its agent cannot go on, as opposed to one that finished its turn. */
export const isBlocked = (item: ListedSession) => isWaiting(item) && isQuestion(item.wait)

const OTHERS = 'others'
const byStart = (a: ListedSession, b: ListedSession) => Date.parse(a.session.created_at) - Date.parse(b.session.created_at) || a.ref.localeCompare(b.ref)
const byWait = (a: ListedSession, b: ListedSession) => Date.parse(a.wait!.since) - Date.parse(b.wait!.since) || a.ref.localeCompare(b.ref)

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

/** The sessions of one group in the order of their start, a helper with its lead. */
function blocksOf(members: ListedSession[], byRef: ReadonlyMap<string, ListedSession>): Block[] {
  const here = new Set(members.map((item) => item.ref))
  const lead = (item: ListedSession) => leadOf(item, byRef)
  // The helpers of a session that has moved up stay where they were: in its place.
  const roots = members.filter((item) => lead(item) === item || !here.has(lead(item).ref))
  return roots
    .sort((a, b) => byStart(lead(a), lead(b)) || byStart(a, b))
    .map((item) => ({ item, helpers: members.filter((other) => other !== item && lead(other) === item).sort(byStart) }))
}

/** arrange puts the sessions in the groups of the list. What waits stands on top. The rest is sorted by
 *  its start, which never changes, and not by its last activity: rows would jump under the pointer. */
export function arrange({ sessions, outside }: Listed): ListGroup[] {
  const byRef = new Map(sessions.map((item) => [item.ref, item]))
  const waiting = (key: string, title: string, found: ListedSession[], others: OutsideWait[]): ListGroup => ({
    key, title, waits: true, blocks: found.sort(byWait).map((item) => ({ item, helpers: [] })), outside: others,
  })
  const blocked = sessions.filter(isBlocked)
  const finished = sessions.filter((item) => isWaiting(item) && !isBlocked(item))
  const asksNothing = (other: OutsideWait) => !asksOutside(other)

  // One that waits still counts as part of its group, so that the others stay in their place.
  const groups = new Map<string, ListedSession[]>()
  for (const item of [...sessions].sort(byStart)) if (item.group) groups.set(item.group.key, [...(groups.get(item.group.key) ?? []), item])
  const own = [...groups].filter(([, members]) => members.length > 1)
  const grouped = new Set(own.map(([key]) => key))
  const quiet = (members: ListedSession[]) => members.filter((item) => !isWaiting(item))

  return [
    waiting('needs you', 'Needs you', blocked, outside.filter((o) => !asksNothing(o))),
    waiting('finished', 'Finished', finished, outside.filter(asksNothing)),
    ...own.map(([key, members]): ListGroup => ({ key: `group ${key}`, title: members[0].group!.title, waits: false, blocks: blocksOf(quiet(members), byRef), outside: [] })),
    { key: OTHERS, title: 'Other sessions', waits: false, blocks: blocksOf(quiet(sessions.filter((item) => !item.group || !grouped.has(item.group.key))), byRef), outside: [] },
  ].filter(({ blocks, outside: others }) => blocks.length + others.length > 0)
}

export const inOrder = (groups: ListGroup[]): ListedSession[] => groups.flatMap(({ blocks }) => blocks.flatMap(({ item, helpers }) => [item, ...helpers]))

/** keepOrder leaves every row in its place, with the news of its session. One that is gone has ended. */
export function keepOrder(groups: ListGroup[], sessions: ListedSession[]): ListGroup[] {
  const now = new Map(sessions.map((item) => [item.ref, item]))
  const news = (item: ListedSession): ListedSession => now.get(item.ref) ?? { ...item, wait: undefined, session: { ...item.session, state: 'dead' } }
  return groups.map((group) => ({ ...group, blocks: group.blocks.map(({ item, helpers }) => ({ item: news(item), helpers: helpers.map(news) })) }))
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
