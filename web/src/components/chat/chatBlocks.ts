import type { ChatChange, ChatEntry, ChatResult, ChatTool, ChatVerb } from '@/api/types'

/** A call with all that is known of what came of it. */
export interface ChatCall {
  /** The entry of the call. */
  id: string
  tool: ChatTool
  result?: ChatResult
  /** The entry that holds the result. */
  resultId?: string
  /** The result's texts are longer than what is here. */
  cut: boolean
  photos: number
  startedAt?: string
  endedAt?: string
}

/** What the page shows one below the other. */
export type ChatBlock =
  /** `message` is all that the agent wrote up to here without doing anything in between. */
  | { type: 'entry'; id: string; entry: ChatEntry; message?: ChatEntry[] }
  | { type: 'calls'; id: string; calls: ChatCall[] }
  | { type: 'ask'; id: string; call: ChatCall; open: boolean }

/** toBlocks joins each call with its result, and puts calls without words between them together.
 *  `started` is when the agent was started. */
export function toBlocks(entries: ChatEntry[], started?: string): ChatBlock[] {
  const outcomes = outcomesOf(entries)
  const lastOfUser = entries.reduce((last, e, i) => (ENDS_QUESTION.has(e.kind) ? i : last), -1)
  const blocks: ChatBlock[] = []
  entries.forEach((entry, i) => {
    if (entry.kind !== 'tool') {
      const before = blocks.at(-1)
      // Once says it for all that follow each other.
      if (entry.kind === 'unknown' && before?.type === 'entry' && before.entry.kind === 'unknown') return
      const block: ChatBlock = { type: 'entry', id: entry.id, entry }
      if (entry.kind === 'text') {
        block.message = [entry]
        if (before?.type === 'entry' && before.message) {
          block.message.unshift(...before.message)
          delete before.message
        }
      }
      blocks.push(block)
      return
    }
    if (!entry.tool) return // shown with its call
    const call = joined(entry, entry.tool, outcomes)
    const last = blocks.at(-1)
    if (entry.tool.verb === 'ask') {
      // A process that is gone took its dialog with it, and left no result. One that the agent did
      // not wait for is answered with a message, which a new process takes too.
      const isGone = !call.tool.async && Date.parse(entry.at ?? '') < Date.parse(started ?? '')
      blocks.push({ type: 'ask', id: entry.id, call, open: !call.result && i > lastOfUser && !isGone })
    } else if (last?.type === 'calls') {
      last.calls.push(call)
    } else {
      blocks.push({ type: 'calls', id: entry.id, calls: [call] })
    }
  })
  return blocks
}

/** After one of these, nobody waits for an answer any more. */
const ENDS_QUESTION = new Set<ChatEntry['kind']>(['user', 'interrupted'])

interface Outcome {
  entry: ChatEntry
  result: ChatResult
}

interface Outcomes {
  byCall: Map<string, Outcome[]>
  byTask: Map<string, Outcome[]>
}

function outcomesOf(entries: ChatEntry[]): Outcomes {
  const byCall = new Map<string, Outcome[]>()
  const byTask = new Map<string, Outcome[]>()
  const add = (map: Map<string, Outcome[]>, key: string | undefined, outcome: Outcome) => {
    if (key) map.set(key, [...(map.get(key) ?? []), outcome])
  }
  for (const entry of entries) {
    if (!entry.result) continue
    const outcome = { entry, result: entry.result }
    add(byCall, entry.result.for, outcome)
    add(byTask, entry.result.task, outcome)
  }
  return { byCall, byTask }
}

function joined(entry: ChatEntry, tool: ChatTool, { byCall, byTask }: Outcomes): ChatCall {
  const own = entry.result ? { entry, result: entry.result } : byCall.get(tool.id ?? '')?.[0]
  // Background work ends later, in news of its own.
  const news = [...(byCall.get(tool.id ?? '') ?? []), ...(byTask.get(own?.result.task ?? '') ?? [])]
  const last = own?.result.status === 'running' ? (news.find((o) => o.result.status !== 'running') ?? own) : own
  // Each of several questions can have a result of its own.
  const answers = news.flatMap((o) => o.result.answers ?? [])
  return {
    id: entry.id,
    tool,
    result: own && last && { ...own.result, ...(answers.length > 0 && { answers }), status: last.result.status },
    resultId: own?.entry.id,
    cut: Boolean(own?.entry.cut || entry.cut),
    photos: own?.entry.photos ?? 0,
    startedAt: entry.at,
    endedAt: last?.entry.at,
  }
}

/** How long a call took, undefined while it runs or when nobody knows. */
export function callMillis(call: ChatCall): number | undefined {
  if (!call.result || call.result.status === 'running') return undefined
  if (call.result.ms) return call.result.ms
  return between(call.startedAt, call.endedAt)
}

export function groupMillis(calls: ChatCall[]): number | undefined {
  if (calls.some((c) => !c.result || c.result.status === 'running')) return undefined
  const starts = calls.map((c) => Date.parse(c.startedAt ?? '') - (c.result?.ms ?? 0)).filter(Number.isFinite)
  const ends = calls.map((c) => Date.parse(c.endedAt ?? '')).filter(Number.isFinite)
  return starts.length && ends.length ? Math.max(0, Math.max(...ends) - Math.min(...starts)) : undefined
}

function between(from?: string, to?: string): number | undefined {
  const ms = Date.parse(to ?? '') - Date.parse(from ?? '')
  return Number.isFinite(ms) ? Math.max(0, ms) : undefined
}

const DID: Record<Exclude<ChatVerb, 'ask'> | 'failed', (n: number) => string> = {
  read: (n) => `read ${count(n, 'file')}`,
  edit: (n) => `edited ${count(n, 'file')}`,
  failed: (n) => `${count(n, 'edit')} failed`,
  run: (n) => `ran ${count(n, 'command')}`,
  search: (n) => (n === 1 ? 'searched' : `searched ${n} times`),
  fetch: (n) => `opened ${count(n, 'web page')}`,
  agent: (n) => `started ${count(n, 'agent')}`,
  other: (n) => `used ${count(n, 'tool')}`,
}

const count = (n: number, what: string) => `${n} ${what}${n === 1 ? '' : 's'}`

/** What a call changed counts as edits, whichever tool did it. */
export const changesOf = (call: ChatCall): ChatChange[] => call.result?.changes ?? []

export const pathOf = (call: ChatCall, change: ChatChange) => change.path || call.tool.target

/** "Read 4 files, ran 2 commands", in the order of their first call. */
export function summarize(calls: ChatCall[]): string {
  const targets = new Map<ChatVerb | 'failed', Set<string>>()
  let unnamed = 0
  const add = (verb: ChatVerb | 'failed', what: string) => targets.set(verb, (targets.get(verb) ?? new Set()).add(what))
  for (const call of calls) {
    const { id, tool } = call
    const changes = changesOf(call)
    unnamed += call.result?.more_changes ?? 0
    changes.forEach((change) => add('edit', pathOf(call, change)))
    // Reading a file twice is one file, but a command that ran twice ran twice.
    if (tool.verb === 'edit' && call.result?.status === 'failed') add('failed', id)
    else if (changes.length === 0) add(tool.verb, tool.verb === 'read' || tool.verb === 'edit' ? tool.target : id)
  }
  const text = [...targets].map(([verb, of]) => (verb === 'ask' ? '' : DID[verb](of.size + (verb === 'edit' ? unnamed : 0)))).join(', ')
  return text.charAt(0).toUpperCase() + text.slice(1)
}

/** Whether what is announced is the last question of the conversation, and that one has its answer.
 *  The words are those of the hook that announces it: see the daemon's marker package. */
export function isAnswered(blocks: ChatBlock[], wait: { asks: string; prompt?: string } | undefined): boolean {
  if (wait?.asks !== 'question' || !wait.prompt) return false
  const last = blocks.findLast((b) => b.type === 'ask')
  return Boolean(last?.call.result) && wait.prompt === (last?.call.tool.questions ?? []).map((q) => q.text).filter(Boolean).join(' | ')
}

export function runningAgents(blocks: ChatBlock[]): number {
  return blocks.flatMap((b) => (b.type === 'calls' ? b.calls : [])).filter((c) => c.tool.verb === 'agent' && c.result?.status === 'running').length
}

/** "2m 14s". */
export function formatDuration(ms: number): string {
  if (ms < 950) return `${Math.max(0.1, Math.round(ms / 100) / 10)}s`
  if (ms < 9950) return `${(ms / 1000).toFixed(1).replace(/\.0$/, '')}s`
  const seconds = Math.round(ms / 1000)
  if (seconds < 60) return `${seconds}s`
  const minutes = Math.floor(seconds / 60)
  if (minutes < 60) return `${minutes}m ${String(seconds % 60).padStart(2, '0')}s`
  return `${Math.floor(minutes / 60)}h ${String(minutes % 60).padStart(2, '0')}m`
}

export interface DiffRow {
  sign: ' ' | '+' | '-' | '@'
  /** The line in the new file, or in the old one for a removed line. */
  line?: number
  text: string
}

/** parseDiff numbers the lines of a unified diff of one file. */
export function parseDiff(diff: string): DiffRow[] {
  const rows: DiffRow[] = []
  let before = 0
  let after = 0
  if (!diff) return rows
  for (const line of diff.replace(/\n$/, '').split('\n')) {
    const hunk = /^@@ -(\d+)(?:,\d+)? \+(\d+)(?:,\d+)? @@/.exec(line)
    if (hunk) {
      before = Number(hunk[1])
      after = Number(hunk[2])
      // Between two parts of a file there is a gap.
      if (rows.length > 0) rows.push({ sign: '@', text: '' })
    } else if (line.startsWith('+')) {
      rows.push({ sign: '+', line: after++, text: line.slice(1) })
    } else if (line.startsWith('-')) {
      rows.push({ sign: '-', line: before++, text: line.slice(1) })
    } else if (!line.startsWith('\\')) {
      before++
      rows.push({ sign: ' ', line: after++, text: line.slice(1) })
    }
  }
  return rows
}

export const countOf = (agents: number) => `${agents} agent${agents === 1 ? '' : 's'}`
