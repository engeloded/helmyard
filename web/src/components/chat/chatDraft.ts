import type { ChatDraft, ChatEntry } from '@/api/types'
import type { ChatBlock } from './chatBlocks'
import { turnRuns, type ChatWindow } from './chatWindow'

/** The conversation dates a message by its first word, which comes before its first line. */
const BEFORE_FIRST_LINE_MS = 5000

/** A message can have several texts, which are entries of their own. Each has its row. */
const rowOf = (draft: ChatDraft, part: number) => (part === 0 ? draft.id : `${draft.id}/${part}`)
const isRowOf = (draft: ChatDraft, row: string) => row === draft.id || row.startsWith(`${draft.id}/`)

const timeOf = (e: { at?: string }) => Date.parse(e.at ?? '')

/** Finds the entries that a draft has become, each with the draft's row, and what is left of it.
 *  The agent gives the two no common name, but the entries have the very text of the draft. */
function written(draft: ChatDraft, entries: ChatEntry[], drafted: ReadonlyMap<string, string>): { rows: [entry: string, row: string][]; left?: ChatDraft } {
  const from = timeOf(draft) - BEFORE_FIRST_LINE_MS
  const rows: [string, string][] = []
  let text = draft.text
  for (const e of entries) {
    const row = drafted.get(e.id)
    if (e.kind !== 'text' || !e.text || !(timeOf(e) >= from) || (row !== undefined && !isRowOf(draft, row))) continue
    const isAll = e.text.startsWith(text)
    if (!isAll && !text.startsWith(e.text)) continue
    rows.push([e.id, rowOf(draft, rows.length)])
    text = isAll ? '' : text.slice(e.text.length).trimStart()
    if (text === '') return { rows }
  }
  return { rows, left: rows.length === 0 ? draft : { ...draft, id: rowOf(draft, rows.length), text } }
}

/** The entry that ended the turn of a message. */
const endOf = (draft: ChatDraft, entries: ChatEntry[]) => entries.find((e) => (e.kind === 'interrupted' || e.kind === 'finished') && timeOf(e) > timeOf(draft))

/** All up to the end of a turn, and what the agent still stores before the next one. */
function turnOf(end: ChatEntry, entries: ChatEntry[]): ChatEntry[] {
  const next = entries.findIndex((e, i) => i > entries.indexOf(end) && e.kind === 'user')
  return next < 0 ? entries : entries.slice(0, next)
}

/** The agent did something after it began the message, so the conversation has that. */
const isPast = (draft: ChatDraft, entries: ChatEntry[]) => entries.some((e) => e.kind !== 'user' && timeOf(e) > timeOf(draft))

/** withDraft puts what the agent writes now into the window. What the conversation has got
 *  meanwhile is no draft any more, and remembers which one it was. When nothing is heard of a
 *  draft any more, it stays as it is until the conversation goes on. */
export function withDraft(window: ChatWindow, now?: ChatDraft): ChatWindow {
  const { entries } = window
  const drafted = new Map(window.drafted)
  const stopped = new Map(window.stopped)
  const take = (draft: ChatDraft) => {
    const end = endOf(draft, entries)
    const turn = end ? turnOf(end, entries) : entries
    const { rows, left } = written(draft, turn, drafted)
    for (const [entry, row] of rows) if (!drafted.has(entry)) drafted.set(entry, row)
    if (end?.kind === 'interrupted') {
      const isStored = turn.some((e) => e.kind === 'text' && !drafted.has(e.id) && timeOf(e) >= timeOf(draft))
      if (left && !isStored) stopped.set(end.id, left)
      else stopped.delete(end.id)
    }
    return end ? undefined : left
  }
  // The conversation can get the text after the stop.
  for (const draft of window.stopped.values()) take(draft)
  const before = window.draft && !(now && isRowOf(now, window.draft.id)) ? take(window.draft) : undefined
  const draft = now ? take(now) : before && !isPast(before, entries) ? before : undefined
  return { ...window, draft, drafted: drafted.size > window.drafted.size ? drafted : window.drafted, stopped }
}

const isTableRow = (line?: string) => /^\s*\|/.test(line ?? '')

/** The first line of a table is only text until the next one makes it a table, so it waits. */
function withoutLoneRow(text: string): string {
  const lines = text.split('\n')
  return isTableRow(lines.at(-1)) && !isTableRow(lines.at(-2)) ? lines.slice(0, -1).join('\n').trimEnd() : text
}

const blockOf = (id: string, text: string): ChatBlock => ({ type: 'entry', id, entry: { id, kind: 'text', text } })

/** withDraftBlock shows the draft as the last message, while the agent's turn runs, and each
 *  message that was stopped right before the entry that says so. */
export function withDraftBlock(blocks: ChatBlock[], window: ChatWindow | null): ChatBlock[] {
  if (!window) return blocks
  const { draft, stopped } = window
  const all = stopped.size === 0 ? blocks : blocks.flatMap((b) => {
    const cut = stopped.get(b.id)
    return cut ? [blockOf(cut.id, cut.text), b] : [b]
  })
  const text = draft && window.atEnd && turnRuns(window) ? withoutLoneRow(draft.text) : ''
  return draft && text !== '' ? [...all, blockOf(draft.id, text)] : all
}
