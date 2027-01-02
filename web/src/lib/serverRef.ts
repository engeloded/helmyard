import { isAbout, isConversations, isHistory, isMessage, isSession, isSnapshot } from './remoteShape'
import { aboutWords, historyWords, sessionWords, snapshotWords } from './newWords'
import type { About, Bell, ConversationList, Group, History, LiveSession, Progress, RelatedSession, Session, SessionMessage, Snapshot, Wait } from '@/api/types'

// A session on another server is called KEY~ID everywhere in the app: in addresses, in the storage
// of the browser and in lists. One of this server keeps its plain id. Only the API client takes the
// two apart, and what it reads from another server gets the key before any page sees it.

const REF = /^([a-z][a-z0-9]{5})~(.+)$/s

export function splitRef(ref: string): { server: string; id: string } {
  const [, server = '', id = ref] = REF.exec(ref) ?? []
  return { server, id }
}

export const isServerKey = (text: string) => /^[a-z][a-z0-9]{5}$/.test(text)

/** The key of the server that something belongs to, '' for this one. */
export const serverOf = (ref: string | undefined): string => (ref ? splitRef(ref).server : '')

export const refOf = (server: string, id: string): string => (server ? `${server}~${id}` : id)

/** Where a path of the API is for that server. */
export const serverPath = (server: string, path: string): string => (server ? `/servers/${server}/api${path}` : path)

/** What another server sent is taken only when it has the shape that the pages rely on. */
export function checked<T>(value: T, fits: (value: unknown) => boolean): T {
  if (!fits(value)) throw new Error('The other server gave an answer that this SessionBay does not understand.')
  return value
}

const optional = (server: string, id: string | undefined) => (id ? refOf(server, id) : undefined)

/** A link from another machine is followed only to a web page. */
export const webUrl = (url: string | undefined) => (url && /^https?:\/\//i.test(url) ? url : undefined)

const withRefs = (server: string, message: SessionMessage): SessionMessage => ({
  ...message, id: refOf(server, message.id), to: refOf(server, message.to), from: optional(server, message.from),
})

export const adoptMessage = (server: string, message: SessionMessage): SessionMessage =>
  server ? withRefs(server, checked(message, isMessage)) : message

export function adoptSession<T extends Session>(server: string, said: T): T {
  if (!server) return said
  const session = checked(sessionWords(said), isSession)
  return { ...session, id: refOf(server, session.id), parent_id: optional(server, session.parent_id), group_key: refOf(server, session.group_key) }
}

const adoptLive = (server: string, session: LiveSession): LiveSession => ({
  ...adoptSession(server, session),
  helper_of: optional(server, session.helper_of),
  under: optional(server, session.under),
  mail: session.mail?.map((message) => withRefs(server, message)),
})

const adoptWait = (server: string, wait: Wait): Wait => ({
  ...wait, key: refOf(server, wait.key), ledger_id: optional(server, wait.ledger_id), group_key: optional(server, wait.group_key),
})

/** A bell that the main server took over. Its key names the server already, its session does not. */
export const adoptBell = (bell: Bell): Bell => (bell.server ? { ...bell, ledger_id: optional(bell.server, bell.ledger_id) } : bell)

const adoptGroup = (server: string, group: Group): Group => ({
  ...group, key: refOf(server, group.key), url: webUrl(group.url), session_ids: group.session_ids.map((id) => refOf(server, id)),
})

const adoptProgress = (server: string, progress: Progress): Progress => ({
  ...progress, session: optional(server, progress.session), group_key: refOf(server, progress.group_key), links: progress.links?.filter((link) => webUrl(link.url)),
})

export const adoptConversations = (server: string, found: ConversationList): ConversationList =>
  server
    ? { ...checked(found, isConversations), items: found.items.map((one) => (one.session ? { ...one, session: { ...one.session, id: refOf(server, one.session.id) } } : one)) }
    : found

/** Without the groups, which no page shows of another server. */
export function adoptHistory(server: string, said: History): History {
  if (!server) return said
  const found = checked(historyWords(said), isHistory)
  return { ...found, groups: undefined, left_out: said.items.length - found.items.length, items: found.items.map((session) => adoptSession(server, session)) }
}

export function adoptSnapshot(server: string, said: Snapshot): Snapshot {
  if (!server) return said
  const { snapshot, leftOut } = snapshotWords(said)
  checked(snapshot, isSnapshot)
  return {
    ...snapshot,
    left_out: leftOut,
    sessions: snapshot.sessions.map((s) => adoptLive(server, s)),
    needs_you: snapshot.needs_you.map((wait) => adoptWait(server, wait)),
    // An older server also groups by folder, which is no group here.
    groups: snapshot.groups.filter((group) => group.kind !== 'folder').map((group) => adoptGroup(server, group)),
    progress: snapshot.progress.map((progress) => adoptProgress(server, progress)),
    projects: snapshot.projects?.map((project) => ({ ...project, server })),
  }
}

export function adoptAbout(server: string, said: About): About {
  if (!server) return said
  const about = checked(aboutWords(said), isAbout)
  const related = (session: RelatedSession) => ({ ...session, id: refOf(server, session.id) })
  return {
    timeline: about.timeline.map((item) => ({ ...item, session_id: optional(server, item.session_id) })),
    parent: about.parent && related(about.parent),
    started_by: about.started_by?.map(related),
    helpers: about.helpers.map(related),
    same_work: about.same_work.map(related),
    nearby: about.nearby.map(related),
    ticket: about.ticket && { ...about.ticket, url: webUrl(about.ticket.url) },
  }
}

/** One live list of this server and the others. What belongs to this server alone stays its own:
 *  the sessions to recover, the tickets and the moment. */
export function mergeSnapshots(own: Snapshot, others: Snapshot[]): Snapshot {
  if (others.length === 0) return own
  const all = [own, ...others]
  return {
    ...own,
    sessions: all.flatMap((s) => s.sessions),
    needs_you: all.flatMap((s) => s.needs_you).sort((a, b) => Date.parse(a.since) - Date.parse(b.since)),
    groups: all.flatMap((s) => s.groups),
    progress: all.flatMap((s) => s.progress),
    projects: all.flatMap((s) => s.projects ?? []),
  }
}

/** What of a merged list belongs to one server. */
export const onlyServer = (snapshot: Snapshot, server: string): Snapshot => ({
  ...snapshot,
  sessions: snapshot.sessions.filter((s) => serverOf(s.id) === server),
  needs_you: snapshot.needs_you.filter((wait) => serverOf(wait.key) === server),
  groups: snapshot.groups.filter((group) => serverOf(group.key) === server),
  progress: snapshot.progress.filter((progress) => serverOf(progress.group_key) === server),
})
