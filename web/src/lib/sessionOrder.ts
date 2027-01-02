import type { Listed, ListedSession, OutsideWait } from '@/hooks/useSessionSource'
import { refOf, splitRef } from './serverRef'
import { isQuestion, viewOf, type SessionView } from './sessionState'

/** The parts of the list, the most urgent first. A session is in one by how it stands, a group by its most urgent one. */
export const SECTIONS = [
  { key: 'needs you', title: 'Needs you' },
  { key: 'finished', title: 'Finished' },
  { key: 'live', title: 'Live' },
  { key: 'idle', title: 'Idle' },
  { key: 'away', title: 'Out of reach' },
] as const

export type SectionKey = (typeof SECTIONS)[number]['key']

const SECTION_OF: Record<SessionView, SectionKey> = {
  needs_you: 'needs you', finished: 'finished', running: 'live', starting: 'live', stopping: 'live',
  idle: 'idle', open: 'idle', paused: 'idle', ended: 'idle', away: 'away',
}

/** One session, or a group of two and more, which never splits. */
export interface Block {
  /** No two blocks of a list have the same. */
  id: string
  /** Absent for a session on its own. */
  group?: NonNullable<ListedSession['group']>
  /** The ref of the session that started the others, while it is here. It is the first then. */
  lead?: string
  items: ListedSession[]
}

export interface ListSection {
  key: string
  title: string
  /** Its sessions wait for the user. */
  waits: boolean
  blocks: Block[]
  outside: OutsideWait[]
}

export const ARRIVALS = 'new sessions'

export const rosterView = ({ session, wait, stale }: ListedSession) => viewOf(session, session.state === 'dead' || session.agent_exited ? undefined : wait, stale)
export const sectionOf = (item: ListedSession): SectionKey => SECTION_OF[rosterView(item)]

const urgency = (key: SectionKey) => SECTIONS.findIndex((section) => section.key === key)
const mostUrgent = (items: ListedSession[]): SectionKey => SECTIONS[Math.min(...items.map((item) => urgency(sectionOf(item))))].key

/** Whether it waits for the user, as far as anybody knows. */
export const isWaiting = (item: ListedSession) => {
  const section = sectionOf(item)
  return section === 'needs you' || section === 'finished'
}
/** Whether its agent cannot go on, as opposed to one that finished its turn. */
export const isBlocked = (item: ListedSession) => sectionOf(item) === 'needs you'

const byStart = (a: ListedSession, b: ListedSession) => Date.parse(a.session.created_at) - Date.parse(b.session.created_at) || a.ref.localeCompare(b.ref)

/** Activity younger than this counts as now, so that agents that work side by side do not keep changing places. */
const JUST_NOW_MS = 60_000

/** When a session last did something, as far as that tells it from another. */
const activeAt = ({ session }: ListedSession, recent: number) => Math.min(Date.parse(session.last_activity ?? session.created_at), recent)
const lastActive = (items: ListedSession[], recent: number) => Math.max(...items.map((one) => activeAt(one, recent)))
const oldest = (items: ListedSession[]) => [...items].sort(byStart)[0]

/** The session at the top of those of its group that look after this one. */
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

/** Whether this session is the one whose helpers the group is. Its key names it. */
const isParentOfGroup = ({ ref, server, group }: ListedSession) => group?.kind === 'parent_session' && group.key === refOf(server, `parent_session:${splitRef(ref).id}`)

/** A group in the order it shows: the last active first, and a helper after its lead, in the order of its start. */
function groupBlock(members: ListedSession[], byRef: ReadonlyMap<string, ListedSession>, recent: number): Block {
  const group = members[0].group!
  const parent = members.find(isParentOfGroup)
  const units = new Map<ListedSession, ListedSession[]>()
  for (const item of [...members].sort(byStart)) {
    const lead = parent ?? leadOf(item, byRef)
    units.set(lead, item === lead ? [item, ...(units.get(lead) ?? [])] : [...(units.get(lead) ?? []), item])
  }
  const items = [...units.values()].sort((a, b) => lastActive(b, recent) - lastActive(a, recent) || byStart(a[0], b[0])).flat()
  return { id: group.key, group, lead: parent?.ref, items }
}

/** One that has no group, or none with another in it, stands on its own. */
function blocksOf(active: ListedSession[], recent: number): Block[] {
  const byRef = new Map(active.map((item) => [item.ref, item]))
  const groups = new Map<string, ListedSession[]>()
  for (const item of active) if (item.group) groups.set(item.group.key, [...(groups.get(item.group.key) ?? []), item])
  const together = [...groups.values()].filter((members) => members.length > 1)
  const grouped = new Set(together.flat())
  return [
    ...together.map((members) => groupBlock(members, byRef, recent)),
    ...active.filter((item) => !grouped.has(item)).map((item) => ({ id: item.ref, items: [item] })),
  ]
}

/** Since when a block waits: its longest waiting member of that section. */
const waitsSince = ({ items }: Block, section: SectionKey) => Math.min(...items.filter((item) => sectionOf(item) === section).map((item) => Date.parse(item.wait!.since)))

const asksOutside = ({ wait }: OutsideWait) => isQuestion(wait)

/** Every group is in one section, that of its most urgent member. What waits is in the order of the wait,
 *  all else with the last active first. */
export function arrange({ sessions, outside }: Listed, now = Date.now()): ListSection[] {
  const recent = now - JUST_NOW_MS
  const blocks = blocksOf(sessions.filter(({ session }) => session.state !== 'dead'), recent).map((block) => ({ block, section: mostUrgent(block.items) }))
  return SECTIONS.map(({ key, title }): ListSection => {
    const waits = key === 'needs you' || key === 'finished'
    const order = (a: Block, b: Block) =>
      (waits ? waitsSince(a, key) - waitsSince(b, key) : lastActive(b.items, recent) - lastActive(a.items, recent)) || byStart(oldest(a.items), oldest(b.items))
    return {
      key, title, waits,
      blocks: blocks.filter(({ section }) => section === key).map(({ block }) => block).sort(order),
      outside: outside.filter((item) => waits && asksOutside(item) === (key === 'needs you')),
    }
  }).filter((section) => section.blocks.length + section.outside.length > 0)
}

export const inOrder = (sections: ListSection[]): ListedSession[] => sections.flatMap(({ blocks }) => blocks.flatMap(({ items }) => items))

/** Whether a row stands in a section that is not its own, with its group. */
export const isDimmed = (item: ListedSession, section: string) => section !== ARRIVALS && sectionOf(item) !== section

/** How many the title of a section says: those that stand in it for their own sake, and those alone. */
export const countOf = ({ key, blocks, outside }: ListSection): number =>
  outside.length + blocks.reduce((sum, { group, items }) => sum + (group ? items.filter((item) => !isDimmed(item, key)).length : items.length), 0)

export interface Mark {
  section: SectionKey
  count: number
}

/** What a folded group has inside, the most urgent first. */
export const marksOf = (items: ListedSession[]): Mark[] =>
  SECTIONS.map(({ key }) => ({ section: key, count: items.filter((item) => sectionOf(item) === key).length })).filter(({ count }) => count > 0)

const MARK_WORDS: Record<SectionKey, string> = { 'needs you': 'need you', finished: 'finished', live: 'live', idle: 'idle', away: 'out of reach' }
export const marksText = (marks: Mark[]) =>
  marks.map(({ section, count }) => `${count} ${section === 'needs you' && count === 1 ? 'needs you' : MARK_WORDS[section]}`).join(', ')

/** Keep the surviving rows in order while still showing their current state. */
export function keepOrder(sections: ListSection[], sessions: ListedSession[]): ListSection[] {
  const now = new Map(sessions.filter(({ session }) => session.state !== 'dead').map((item) => [item.ref, item]))
  return sections.map((section) => ({
    ...section,
    blocks: section.blocks.flatMap((block) => {
      const items = block.items.flatMap(({ ref }) => now.get(ref) ?? [])
      return items.length > 0 ? [{ ...block, items, lead: items.some(({ ref }) => ref === block.lead) ? block.lead : undefined }] : []
    }),
  })).filter(({ blocks, outside }) => blocks.length + outside.length > 0)
}

/** Names everything that waits, each wait on its own. */
export const waitKeys = ({ sessions, outside }: Listed): string[] => [
  ...sessions.filter(isWaiting).map(({ ref, wait }) => `${ref} ${wait!.key}`),
  ...outside.map(({ server, wait }) => `outside ${server} ${wait.key}`),
]

/** How many need an answer, those from outside the app included, but for the session that is open. */
export const waitCount = ({ sessions, outside }: Listed, open?: string) => sessions.filter((item) => item.ref !== open && isBlocked(item)).length + outside.filter(asksOutside).length

/** How many need an answer and are hidden: in the whole list, and not in what is shown of it. */
export const hiddenWaits = (whole: Listed, shown: Listed): number => waitCount(whole) - waitCount(shown)

export const onServer = <T extends Listed>(listed: T, filter: string | null): Listed =>
  filter === null ? listed : { sessions: listed.sessions.filter(({ server }) => server === filter), outside: listed.outside.filter(({ server }) => server === filter) }

/** The choice of those that are of no project. No project has an empty name. */
export const NO_PROJECT = ''

/** Those of a project or of none, null for all. One that the app did not start is of none. */
export const onProject = <T extends Listed>(listed: T, project: string | null): Listed =>
  project === null ? listed : {
    sessions: listed.sessions.filter(({ session }) => (session.project ?? NO_PROJECT) === project),
    outside: project === NO_PROJECT ? listed.outside : [],
  }

/** Whether something needs an answer on a server. */
export const waitsOn = (listed: Listed, server: string) => {
  const { sessions, outside } = onServer(listed, server)
  return sessions.some(isBlocked) || outside.some(asksOutside)
}
