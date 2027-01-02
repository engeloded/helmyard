import type { AgentSetup, ChatDraft, ChatEntry, ChatPage, ChatSetup } from '@/api/types'
import { addSetup } from './chatSetup'

/** The ordinary limit of the entries the page holds. Of a longer conversation the far end is let go, and read
 *  again when the user comes back to it. */
export const MAX_ENTRIES = 600
/** Calls in one closed group take a single line, so more than that can be near at once. */
export const MAX_NEAR = 3000
/** So many entries around what the user reads are never let go. */
const MARGIN = 20

/** The part of a conversation that the page holds. */
export interface ChatWindow {
  conversation: string
  entries: ChatEntry[]
  /** The cursor of what is before the first entry, undefined at the start of the conversation. */
  older?: string
  /** The last message of the user before the first entry, when that is known. */
  prompt?: ChatPage['prompt']
  newer: string
  /** The last entry is the last there is, as far as the page knows, and new ones are followed. */
  atEnd: boolean
  turn?: 'running' | 'ended'
  /** Since when the agent says that it waits for the user, as last read. */
  idleSince?: string
  /** The messages that the agent has yet to read, as last read, and null before that is known. */
  queued: string[] | null
  /** What the agent writes now, after the last entry. */
  draft?: ChatDraft
  /** The draft that an entry was before, by the entry's id. */
  drafted: ReadonlyMap<string, string>
  /** What the user stopped the agent in, by the id of the entry that says so. Not every agent
   *  keeps it, so the conversation may have nothing of it. */
  stopped: ReadonlyMap<string, ChatDraft>
  /** What the agent runs with, as far as the conversation tells. */
  setup?: ChatSetup
  /** What the agent itself said of that last. */
  reported?: AgentSetup
  /** When the agent was started. */
  started?: string
}

/** What the user reads now. */
export interface Reader {
  /** The first entry whose row is in sight, or so near that the page would read it again at
   *  once. */
  first: string
  /** The first entry of the row after those, undefined when there is none. */
  next?: string
  /** The user is at the end and stays there. */
  following: boolean
}

/** The cursor of the place where an entry's line starts. */
const cursorAt = (conversation: string, entry: ChatEntry) => `${conversation}~${lineOf(entry)}`

const lineOf = (entry: ChatEntry) => entry.id.split('.')[0]

export function openWindow(page: ChatPage): ChatWindow {
  return {
    conversation: page.conversation,
    entries: page.entries,
    older: page.older,
    prompt: page.prompt,
    newer: page.newer ?? '',
    atEnd: !page.more,
    turn: page.turn,
    idleSince: page.idle_since,
    queued: page.queued?.map((q) => q.text) ?? null,
    drafted: new Map(),
    stopped: new Map(),
    setup: page.setup,
    reported: page.reported,
    started: page.started,
  }
}

/** Agents and terminals change the white space of a text. */
export const bare = (text: string) => text.replace(/\s+/g, '')

/** What waits after a page. The daemon looks at the queue first, so a message that the agent reads
 *  meanwhile can be in both. */
function queuedOf(page: ChatPage, before: string[] | null): string[] | null {
  if (!page.queued) return before
  const queued = page.queued.map((q) => q.text)
  for (const e of page.entries) {
    const at = e.kind === 'user' ? queued.findIndex((text) => bare(text) === bare(e.text ?? '')) : -1
    if (at >= 0) queued.splice(at, 1)
  }
  return queued.join('\0') === before?.join('\0') ? before : queued
}

/** Whether the agent works, as far as the window tells. The conversation does not say it of a
 *  turn that was stopped before its first word, but the agent does. */
export function turnRuns({ turn, idleSince, entries }: ChatWindow): boolean {
  const last = Date.parse(entries.findLast((e) => e.at)?.at ?? '')
  return turn === 'running' && !(idleSince && Date.parse(idleSince) >= (last || 0))
}

const indexOf = (entries: ChatEntry[], id: string | undefined, missing: number) => {
  const at = entries.findIndex((e) => e.id === id)
  return at < 0 ? missing : at
}

/** How many entries there are up to the end of what the user is near. */
const nearUpTo = (entries: ChatEntry[], reader?: Reader | null) => (reader ? indexOf(entries, reader.next, entries.length) : 0)

/** addOlder puts a page before the first entry. It lets the end go, unless the user is near it. */
export function addOlder(window: ChatWindow, page: ChatPage, reader?: Reader | null): ChatWindow {
  const entries = [...page.entries, ...window.entries]
  const next = { ...window, entries, older: page.older, prompt: page.prompt }
  if (entries.length <= MAX_ENTRIES) return next
  // A line can hold several entries, so cut before its first entry.
  let end = MAX_ENTRIES
  if (nearUpTo(entries, reader) + MARGIN > end) {
    if (entries.length <= MAX_NEAR) return next
    end = MAX_NEAR
  }
  while (end > 0 && lineOf(entries[end]) === lineOf(entries[end - 1])) end--
  const resume = entries[end]
  // Resuming after an oversized record keeps its notice on this page.
  const keep = resume.kind === 'skipped' && resume.newer ? end + 1 : end
  return { ...next, entries: entries.slice(0, keep), newer: resume.newer ?? cursorAt(window.conversation, resume), atEnd: false }
}

/** addNewer puts a page after the last entry. It lets the start go, unless the user is near
 *  it: then it no longer follows an end that is far away. */
export function addNewer(window: ChatWindow, page: ChatPage, reader?: Reader | null, keepFollowing = false): ChatWindow {
  const next = { ...window, newer: page.newer ?? window.newer, atEnd: keepFollowing || !page.more, turn: page.turn ?? window.turn, idleSince: page.idle_since, queued: queuedOf(page, window.queued), setup: addSetup(window, page), reported: page.reported, started: page.started }
  if (page.entries.length === 0) return next
  const entries = [...window.entries, ...page.entries]
  if (entries.length <= MAX_ENTRIES) return { ...next, entries }
  let start = entries.length - MAX_ENTRIES
  if (indexOf(entries, reader?.first, entries.length) - MARGIN < start) {
    const nearEnd = nearUpTo(window.entries, reader) + MARGIN >= window.entries.length
    if (window.atEnd && !reader?.following && !(nearEnd && entries.length <= MAX_NEAR)) return { ...window, atEnd: false }
    if (entries.length <= MAX_NEAR) return { ...next, entries }
    start = entries.length - MAX_NEAR
  }
  while (start < entries.length && lineOf(entries[start]) === lineOf(entries[start - 1])) start++
  const first = entries[start]
  const gone = entries.slice(0, start).findLast((e) => e.kind === 'user' && !e.from)
  const prompt = gone ? { id: gone.id, text: (gone.text ?? '').slice(0, 200) } : window.prompt
  return { ...next, entries: entries.slice(start), older: first.older ?? cursorAt(window.conversation, first), prompt }
}

/** The cursor from which a page begins with that message. */
export const promptCursor = (window: ChatWindow, id: string) => `${window.conversation}~${id.split('.')[0]}`

/** openAt goes to a part of the conversation that the page does not hold: what comes after the
 *  cursor of one of its messages. */
export function openAt(window: ChatWindow, cursor: string, page: ChatPage): ChatWindow {
  return { ...window, entries: page.entries, older: cursor, prompt: undefined, newer: page.newer ?? cursor, atEnd: !page.more, draft: undefined }
}
