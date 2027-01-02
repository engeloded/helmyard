import { describe, expect, it } from 'vitest'
import type { ChatEntry, ChatPage, ChatResult, ChatTool } from '@/api/types'
import { callMillis, formatDuration, groupMillis, parseDiff, runningAgents, summarize, toBlocks, type ChatCall } from '@/components/chat/chatBlocks'
import { addNewer, addOlder, MAX_ENTRIES, MAX_NEAR, openWindow } from '@/components/chat/chatWindow'

const at = (second: number) => new Date(Date.UTC(2026, 0, 1, 12, 0, second)).toISOString()
const call = (n: number, tool: Partial<ChatTool>, result?: ChatResult): ChatEntry => ({
  id: `${n}.0`, kind: 'tool', at: at(n), tool: { id: `t${n}`, verb: 'run', target: 'make', ...tool }, result,
})
const news = (n: number, result: ChatResult): ChatEntry => ({ id: `${n}.0`, kind: 'tool', at: at(n), result })
const text = (n: number, kind: ChatEntry['kind'] = 'text'): ChatEntry => ({ id: `${n}.0`, kind, at: at(n), text: `text ${n}` })
const calls = (entries: ChatEntry[]): ChatCall[] => toBlocks(entries).flatMap((b) => (b.type === 'calls' ? b.calls : []))

describe('toBlocks', () => {
  it('puts calls together until the agent says something', () => {
    const blocks = toBlocks([call(1, {}), news(2, { for: 't1', status: 'done' }), call(3, {}), text(4), call(5, {})])
    expect(blocks.map((b) => [b.type, b.id])).toEqual([['calls', '1.0'], ['entry', '4.0'], ['calls', '5.0']])
  })

  it('joins a call with its result, wherever that is', () => {
    const [first, second] = calls([call(1, {}), call(2, {}), news(3, { for: 't2', status: 'failed' }), news(9, { for: 't1', status: 'done', output: 'ok' })])
    expect(first).toMatchObject({ resultId: '9.0', result: { output: 'ok', status: 'done' } })
    expect(second.result?.status).toBe('failed')
    expect([callMillis(first), callMillis(second)]).toEqual([8000, 1000])
  })

  it('leaves out a result whose call is not here', () => {
    expect(toBlocks([news(3, { for: 't0', status: 'done' }), text(4)])).toHaveLength(1)
  })

  it('takes what the agent wrote without a call in between as one message, at its last text', () => {
    const messages = (entries: ChatEntry[]) => toBlocks(entries).flatMap((b) => (b.type === 'entry' && b.message ? [[b.id, b.message.map((e) => e.id)]] : []))
    expect(messages([text(1, 'user'), text(2), call(3, {}), text(4), news(5, { for: 't3', status: 'done' }), text(6), text(7, 'finished'), text(8, 'user')])).toEqual([
      ['2.0', ['2.0']],
      ['6.0', ['4.0', '6.0']],
    ])
  })

  it('counts an agent as running until the news of its end, by its call or by its task', () => {
    const entries = [
      call(1, { verb: 'agent' }), news(2, { for: 't1', task: 'a', status: 'running' }),
      call(3, { verb: 'agent' }), news(4, { for: 't3', task: 'b', status: 'running' }),
      call(5, { verb: 'agent' }, { for: 't5', task: 'c', status: 'running' }),
    ]
    expect(runningAgents(toBlocks(entries))).toBe(3)
    const later = [...entries, news(20, { task: 'a', status: 'done' }), news(21, { for: 't3', status: 'failed' }), news(22, { task: 'c', status: 'done' })]
    expect(runningAgents(toBlocks(later))).toBe(0)
    expect(calls(later).map((c) => [c.result?.status, callMillis(c)])).toEqual([['done', 19000], ['failed', 18000], ['done', 17000]])
  })

  it('keeps a question open until its answer or the next message', () => {
    const question = call(1, { verb: 'ask', questions: [{ text: 'Which?' }] })
    const open = (more: ChatEntry[]) => toBlocks([question, ...more]).map((b) => b.type === 'ask' && b.open)[0]
    expect(open([])).toBe(true)
    expect(open([text(2)])).toBe(true)
    expect(open([news(2, { for: 't1', status: 'done', answers: [{ question: 'Which?', answer: 'A' }] })])).toBe(false)
    expect(open([text(2, 'user')])).toBe(false)
    expect(open([text(2, 'interrupted')])).toBe(false)
  })

  it('closes a question that was asked before the agent was started', () => {
    const open = (tool: object, started?: string) => {
      const question = { ...call(1, { verb: 'ask', questions: [{ text: 'Which?' }], ...tool }), at: '2026-03-01T10:00:00Z' }
      return toBlocks([question], started).map((b) => b.type === 'ask' && b.open)[0]
    }
    expect(open({}, '2026-03-01T09:59:00Z')).toBe(true)
    expect(open({}, '2026-03-01T10:01:00Z')).toBe(false)
    expect(open({ async: true }, '2026-03-01T10:01:00Z')).toBe(true)
  })
})

describe('words and numbers', () => {
  it('sums up what was done', () => {
    const did = calls([call(1, { verb: 'read', target: 'a' }), call(2, { verb: 'read', target: 'a' }), call(3, { verb: 'read', target: 'b' }), call(4, {}), call(5, { verb: 'agent' })])
    expect(summarize(did)).toBe('Read 2 files, ran 1 command, started 1 agent')
  })

  it('counts what a call changed, whichever tool it was', () => {
    const did = calls([
      call(1, {}, { status: 'done', changes: [{ path: 'a.go', lines: 1 }, { path: 'b.go' }] }),
      call(2, { verb: 'edit', target: 'a.go' }, { status: 'done', changes: [{ lines: 2 }] }),
      call(3, {}, { status: 'done' }),
    ])
    expect(summarize(did)).toBe('Edited 2 files, ran 1 command')
    expect(summarize(calls([call(1, {}, { status: 'done', changes: [{ path: 'a.go' }], more_changes: 7 })]))).toBe('Edited 8 files')
  })

  it('times a group from its first start to its last end', () => {
    const group = [call(5, {}), news(6, { for: 't5', status: 'done' }), call(7, {}), news(43, { for: 't7', status: 'done' })]
    expect(groupMillis(calls(group))).toBe(38_000)
    expect(groupMillis(calls(group.slice(0, 3)))).toBeUndefined()
    // Codex writes a call only when it is done.
    expect(groupMillis(calls([call(10, {}, { for: 't10', status: 'done', ms: 8000 })]))).toBe(8000)
  })

  it.each([[0, '0.1s'], [840, '0.8s'], [1000, '1s'], [8400, '8.4s'], [59_600, '1m 00s'], [134_000, '2m 14s'], [3_840_000, '1h 04m']])('writes %d ms as %s', (ms, want) => {
    expect(formatDuration(ms)).toBe(want)
  })

  it('numbers the lines of a diff', () => {
    expect(parseDiff('@@ -4,3 +4,3 @@\n a\n-b\n+c\n d\n@@ -20 +20 @@\n-x\n\\ No newline at end of file\n')).toEqual([
      { sign: ' ', line: 4, text: 'a' }, { sign: '-', line: 5, text: 'b' }, { sign: '+', line: 5, text: 'c' }, { sign: ' ', line: 6, text: 'd' },
      { sign: '@', text: '' }, { sign: '-', line: 20, text: 'x' },
    ])
    expect(parseDiff('')).toEqual([])
  })
})

describe('the window', () => {
  const page = (from: number, to: number, more: Partial<ChatPage> = {}): ChatPage => ({
    conversation: 'c~1', entries: Array.from({ length: to - from }, (_, i) => text(from + i)), ...more,
  })
  const ids = (entries: ChatEntry[]) => entries.map((e) => Number(e.id.split('.')[0]))
  const inOrder = (entries: ChatEntry[]) => ids(entries).every((id, i, all) => i === 0 || id === all[i - 1] + 1)

  it('grows at both ends without a gap', () => {
    let w = openWindow(page(100, 160, { older: 'c~1~100', newer: 'c~1~160', turn: 'running' }))
    w = addOlder(w, page(40, 100, { older: 'c~1~40' }))
    w = addNewer(w, page(160, 163, { newer: 'c~1~163', turn: 'ended' }))
    expect(w).toMatchObject({ older: 'c~1~40', newer: 'c~1~163', atEnd: true, turn: 'ended' })
    expect(inOrder(w.entries) && w.entries.length).toBe(123)
    expect(addNewer(w, page(163, 163, { newer: 'c~1~170' })).turn).toBe('ended')
  })

  it('lets the far end go and can read it again', () => {
    let w = openWindow(page(5000, 5060, { older: 'c~1~5000', newer: 'c~1~5060' }))
    for (let from = 4940; from >= 4000; from -= 60) w = addOlder(w, page(from, from + 60, { older: `c~1~${from}` }))
    expect(w.entries).toHaveLength(MAX_ENTRIES)
    expect(w).toMatchObject({ atEnd: false, older: `c~1~${ids(w.entries)[0]}`, newer: `c~1~${ids(w.entries)[MAX_ENTRIES - 1] + 1}` })
    const next = Number(w.newer.split('~')[2])
    w = addNewer(w, page(next, next + 60, { newer: `c~1~${next + 60}`, more: true }))
    expect(w.entries).toHaveLength(MAX_ENTRIES)
    expect(inOrder(w.entries)).toBe(true)
    expect(w).toMatchObject({ atEnd: false, older: `c~1~${ids(w.entries)[0]}` })
  })

  it('never lets go of what the user reads', () => {
    const full = openWindow(page(1000, 1590, { older: 'c~1~1000', newer: 'c~1~1590' }))
    const added = page(1590, 1650, { newer: 'c~1~1650' })
    const atStart = { first: '1000.0', next: '1011.0', following: false }
    const waits = addNewer(full, added, atStart)
    expect(waits).toMatchObject({ atEnd: false, newer: 'c~1~1590' })
    expect(ids(waits.entries)).toEqual(ids(full.entries))
    expect(addNewer(full, added, { first: '1580.0', following: true })).toMatchObject({ atEnd: true, older: 'c~1~1050' })

    // Everything is in sight, as in one closed group of calls.
    const all = { first: '1000.0', following: true }
    expect(addNewer(full, added, all).entries).toHaveLength(650)
    const older = addOlder(full, page(940, 1000, { older: 'c~1~940' }), all)
    expect(older.entries).toHaveLength(650)
    expect(older.atEnd).toBe(true)
    // Also when the user is not at the very end, up to a limit.
    const near = { ...all, following: false }
    expect(addNewer(full, added, near)).toMatchObject({ atEnd: true, older: 'c~1~1000' })
    const most = openWindow(page(1000, 1000 + MAX_NEAR, { older: 'c~1~1000', newer: 'c~1~4000' }))
    expect(addNewer(most, page(4000, 4060, { newer: 'c~1~4060' }), { ...near, next: undefined })).toMatchObject({ atEnd: false, newer: 'c~1~4000' })
  })

  it('never cuts through the entries of one line', () => {
    const triple = (line: number) => [0, 1, 2].map((n) => ({ ...text(line), id: `${line}.${n}` }))
    const lines = (from: number, to: number) => Array.from({ length: to - from }, (_, i) => triple(from + i)).flat()
    const full = openWindow({ conversation: 'c~1', entries: lines(1000, 1199), older: 'c~1~1000', newer: 'c~1~1199' })
    const older = addOlder(full, { conversation: 'c~1', entries: [text(990), ...lines(991, 1000)], older: 'c~1~990' })
    expect(older.entries.at(-1)?.id).toMatch(/\.2$/)
    expect(older.newer).toBe(`c~1~${Number(older.entries.at(-1)?.id.split('.')[0]) + 1}`)
    const newer = addNewer(full, { conversation: 'c~1', entries: [...lines(1199, 1203), text(1203)], newer: 'c~1~1204' })
    expect(newer.entries[0].id).toMatch(/\.0$/)
    expect(newer.older).toBe(`c~1~${newer.entries[0].id.split('.')[0]}`)
  })

  it('keeps a skipped record’s paging cursor when either end of the window is trimmed', () => {
    const skipped = { id: '600.0', kind: 'skipped' as const, older: 'c~1~600w', newer: 'c~1~601' }
    const newer = openWindow(page(600, 602, { entries: [skipped, text(601)] }))
    const back = addOlder(newer, page(0, MAX_ENTRIES))
    expect(back.newer).toBe(skipped.newer)
    expect(back.entries.at(-1)).toEqual(skipped)
    const forward = addNewer(back, page(601, 602))
    expect(forward.entries.slice(-2)).toEqual([skipped, text(601)])

    const older = openWindow(page(601, 1199, { entries: [text(599), skipped, ...page(601, 1199).entries] }))
    const trimmed = addNewer(older, page(1199, 1200))
    expect(trimmed.entries[0].id).toBe(skipped.id)
    expect(trimmed.older).toBe(skipped.older)
  })
})
