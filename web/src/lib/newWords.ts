import { WORDS } from './remoteShape'

// A newer SessionBay can use words that this one does not know, such as a new state. That is no reason
// to drop everything it says. Where another word says enough, that one takes its place; what cannot
// be shown without knowing the word is left out by itself. All else is as it came: whether it has
// the right shape is looked at afterwards.

type Thing = Record<string, unknown>

const isThing = (value: unknown): value is Thing => typeof value === 'object' && value !== null && !Array.isArray(value)
const isNew = (value: unknown, known: readonly string[]) => typeof value === 'string' && !known.includes(value)

/** Puts another word in the place of one that is not known, and takes the field away without one. */
const inOldWords = (thing: Thing, name: string, known: readonly string[], instead?: string): Thing => (isNew(thing[name], known) ? { ...thing, [name]: instead } : thing)

const within = (thing: Thing, name: string, change: (inner: Thing) => Thing): Thing => {
  const inner = thing[name]
  return isThing(inner) ? { ...thing, [name]: change(inner) } : thing
}

/** Each thing of a list, without those that `change` gives back as null. */
const each = (thing: Thing, name: string, change: (item: Thing) => Thing | null): Thing => {
  const items = thing[name]
  return Array.isArray(items) ? { ...thing, [name]: items.map((item: unknown) => (isThing(item) ? change(item) : item)).filter((item) => item !== null) } : thing
}

const knownMessage = (message: Thing) => (isNew(message.kind, WORDS.mail) || isNew(message.state, WORDS.mailState) ? null : message)

/** The end is left out when it is of a new kind: another word would say what did not happen. */
const withEnd = (thing: Thing): Thing => (isThing(thing.end) && isNew(thing.end.outcome, WORDS.outcome) ? { ...thing, end: undefined } : thing)

const sessionInOldWords = (session: Thing): Thing | null => {
  if (isNew(session.harness, WORDS.harness) || isNew(session.state, WORDS.state)) return null
  const known = within(inOldWords(session, 'permission_mode', WORDS.mode, ''), 'latest', (latest) => inOldWords(latest, 'verb', WORDS.verb, 'other'))
  const told = inOldWords(known, 'activity', WORDS.activity)
  const paused = within(told, 'paused', (paused) => inOldWords(paused, 'window', WORDS.window))
  return withEnd(each(each(paused, 'quota', (one) => inOldWords(one, 'window', WORDS.window)), 'mail', knownMessage))
}

const changed = <T>(value: T, change: (thing: Thing) => Thing | null): T => (isThing(value) ? ((change(value) ?? value) as T) : value)

export const sessionWords = <T>(session: T): T => changed(session, sessionInOldWords)

export const historyWords = <T>(history: T): T => changed(history, (all) => each(all, 'items', sessionInOldWords))

export const aboutWords = <T>(about: T): T =>
  changed(about, (all) => {
    const related = (session: Thing) => (isNew(session.harness, WORDS.harness) || isNew(session.state, WORDS.state) ? null : withEnd(session))
    const happened = (item: Thing) => (isNew(item.what, WORDS.happening) ? null : inOldWords(item, 'harness', WORDS.harness))
    const lists = ['started_by', 'helpers', 'same_work', 'nearby'].reduce((thing, name) => each(thing, name, related), each(all, 'timeline', happened))
    return isThing(lists.parent) ? { ...lists, parent: related(lists.parent) ?? undefined } : lists
  })

/** The live list in words that are known here, and how many sessions it had to leave out. */
export function snapshotWords<T>(snapshot: T): { snapshot: T; leftOut: number } {
  const count = (value: unknown) => (isThing(value) && Array.isArray(value.sessions) ? value.sessions.length : 0)
  const known = changed(snapshot, (all) => {
    const gone = new Set((Array.isArray(all.sessions) ? all.sessions : []).flatMap((s: unknown) => (isThing(s) && sessionInOldWords(s) === null ? [s.id] : [])))
    const isGone = (wait: unknown): wait is Thing => isThing(wait) && wait.ledger_id !== undefined && gone.has(wait.ledger_id)
    const goneWaits = (Array.isArray(all.needs_you) ? all.needs_you : []).filter(isGone)
    const group = (one: Thing): Thing | null => {
      const ids = one.session_ids
      const left = Array.isArray(ids) ? ids.filter((id) => !gone.has(id)) : ids
      if (Array.isArray(ids) && ids.length > 0 && Array.isArray(left) && left.length === 0) return null
      const waits = one.needs_you
      const needsYou = typeof waits === 'number' ? Math.max(0, waits - goneWaits.filter((wait) => wait.group_key === one.key && wait.asks !== 'message').length) : waits
      return { ...inOldWords(one, 'kind', WORDS.group, 'folder'), session_ids: left, needs_you: needsYou }
    }
    // What a session that is left out waits for has no page to answer it on. Of what waits in a new way
    // it is only certain that it waits.
    const wait = (one: Thing): Thing | null => (isGone(one) ? null : inOldWords(one, 'asks', WORDS.asks, 'dialog'))
    return each(each(each(all, 'sessions', sessionInOldWords), 'needs_you', wait), 'groups', group)
  })
  return { snapshot: known, leftOut: count(snapshot) - count(known) }
}
