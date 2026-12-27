import { describe, expect, it } from 'vitest'
import type { ChatDraft, ChatEntry, ChatPage } from '@/api/types'
import { toBlocks } from '@/components/chat/chatBlocks'
import { withDraft, withDraftBlock } from '@/components/chat/chatDraft'
import { openWindow } from '@/components/chat/chatWindow'

const at = (second: number) => new Date(Date.UTC(2026, 0, 1, 12, 0, second)).toISOString()
const entry = (n: number, kind: ChatEntry['kind'], text?: string): ChatEntry => ({ id: `${n}.0`, kind, at: at(n), text })
const draft = (text: string, more: Partial<ChatDraft> = {}): ChatDraft => ({ id: 'd1', text, at: at(20), ...more })
const windowOf = (entries: ChatEntry[], more: Partial<ChatPage> = {}) => openWindow({ conversation: 'c~1', entries, turn: 'running', ...more })
const shown = (w: ReturnType<typeof windowOf>) => withDraftBlock(toBlocks(w.entries), w).map((b) => b.id)
const asked = entry(10, 'user', 'go')

describe('what the agent writes now', () => {
  it('comes after all there is, and gives way to the entry that holds it', () => {
    let w = withDraft(windowOf([asked]), draft('One\nTwo'))
    expect(shown(w)).toEqual(['10.0', 'd1'])
    // The conversation has the whole of it before its last lines are reported.
    w = withDraft({ ...w, entries: [asked, entry(21, 'text', 'One\nTwo\nThree')] }, draft('One\nTwo'))
    expect(shown(w)).toEqual(['10.0', '21.0'])
    expect(w.drafted.get('21.0')).toBe('d1')
    w = withDraft(w, draft('One\nTwo\nThree'))
    expect(shown(w)).toEqual(['10.0', '21.0'])
    w = withDraft(w, draft('Next', { id: 'd2', at: at(22) }))
    expect(shown(w)).toEqual(['10.0', '21.0', 'd2'])
    expect(w.drafted.get('21.0')).toBe('d1')
  })

  it('knows the entry when the draft has gone meanwhile', () => {
    const w = withDraft(windowOf([asked]), draft('One'))
    const after = withDraft({ ...w, entries: [asked, entry(21, 'text', 'One\nTwo')] }, undefined)
    expect(shown(after)).toEqual(['10.0', '21.0'])
    expect(after.drafted.get('21.0')).toBe('d1')
  })

  it.each([
    ['a table', 'Sizes:\n\n| a | b |', 'Sizes:'],
    ['a table with its line', '| a | b |\n|---|---|', '| a | b |\n|---|---|'],
    ['only the head of a table', '| a | b |', undefined],
    ['a row', '| a | b |\n|---|---|\n| 1 | 2 |', '| a | b |\n|---|---|\n| 1 | 2 |'],
    ['an open code block', 'So:\n\n```go\nx := 1', 'So:\n\n```go\nx := 1'],
  ])('shows %s when it is one', (_, text, want) => {
    const w = withDraft(windowOf([asked]), draft(text))
    const last = withDraftBlock(toBlocks(w.entries), w).at(-1)
    expect(last?.type === 'entry' && last.id === 'd1' ? last.entry.text : undefined).toBe(want)
  })

  it('that has several texts gives way to them one by one', () => {
    let w = withDraft(windowOf([asked]), draft('One\n\nTw'))
    const rows = () => withDraftBlock(toBlocks(w.entries), w).map((b) => [w.drafted.get(b.id) ?? b.id, b.type === 'entry' ? b.entry.text : ''])
    expect(rows()).toEqual([['10.0', 'go'], ['d1', 'One\n\nTw']])
    w = withDraft({ ...w, entries: [asked, entry(21, 'text', 'One')] }, draft('One\n\nTwo'))
    expect(rows()).toEqual([['10.0', 'go'], ['d1', 'One'], ['d1/1', 'Two']])
    const both = [asked, entry(21, 'text', 'One'), entry(22, 'text', 'Two and more')]
    for (const later of [draft('One\n\nTwo'), undefined]) {
      const after = withDraft({ ...w, entries: both }, later)
      expect(shown(after)).toEqual(['10.0', '21.0', '22.0'])
      expect([after.drafted.get('21.0'), after.drafted.get('22.0')]).toEqual(['d1', 'd1/1'])
    }
  })

  it('does not take the message before it for its beginning', () => {
    let w = withDraft(windowOf([asked]), draft('Done.', { id: 'd0', at: at(18) }))
    w = withDraft({ ...w, entries: [asked, entry(19, 'text', 'Done.')] }, draft('Done. Now the rest'))
    expect(withDraftBlock(toBlocks(w.entries), w).at(-1)).toMatchObject({ id: 'd1', entry: { text: 'Done. Now the rest' } })
  })

  it('stays when nothing more is heard of it, until the conversation goes on', () => {
    const w = withDraft(withDraft(windowOf([asked]), draft('One')), undefined)
    expect(shown(w)).toEqual(['10.0', 'd1'])
    expect(shown(withDraft({ ...w, entries: [asked, entry(21, 'text', 'Other words')] }, undefined))).toEqual(['10.0', '21.0'])
    expect(shown(withDraft({ ...w, entries: [asked, entry(21, 'interrupted')] }, undefined))).toEqual(['10.0', 'd1', '21.0'])
  })

  it('is not taken for the same words of before', () => {
    const w = withDraft(windowOf([entry(2, 'text', 'Done.'), asked]), draft('Done.'))
    expect(shown(w)).toEqual(['2.0', '10.0', 'd1'])
  })

  it('is not shown twice after much work that followed', () => {
    const later = Array.from({ length: 50 }, (_, i): ChatEntry => ({ ...entry(22 + i, 'tool'), tool: { verb: 'run', target: 'make' } }))
    expect(withDraft(windowOf([asked, entry(21, 'text', 'One\nTwo'), ...later]), draft('One')).draft).toBeUndefined()
  })

  it.each(['interrupted', 'finished'] as const)('is gone when its turn is over (%s)', (kind) => {
    expect(withDraft(windowOf([asked, entry(21, kind), entry(22, 'user', 'again')]), draft('One')).draft).toBeUndefined()
  })

  it('is shown only at the end, while the turn runs', () => {
    const entries = [asked]
    expect(shown(withDraft(windowOf(entries, { turn: 'ended' }), draft('One')))).toEqual(['10.0'])
    expect(shown(withDraft(windowOf(entries, { more: true }), draft('One')))).toEqual(['10.0'])
    expect(shown(withDraft(windowOf(entries, { idle_since: at(30) }), draft('One')))).toEqual(['10.0'])
  })

  it('stays above the stop when the conversation has nothing of it', () => {
    const go = entry(30, 'user', 'go on')
    let w = withDraft(windowOf([asked]), draft('One'))
    w = withDraft({ ...w, entries: [asked, entry(25, 'interrupted')], turn: 'ended' }, draft('One\nTw'))
    expect(shown(w)).toEqual(['10.0', 'd1', '25.0'])
    expect(withDraftBlock(toBlocks(w.entries), w)[1]).toMatchObject({ entry: { kind: 'text', text: 'One\nTw' } })
    w = withDraft(w, undefined)
    w = withDraft({ ...w, entries: [...w.entries, go], turn: 'running' }, draft('Next', { id: 'd2', at: at(31) }))
    expect(shown(w)).toEqual(['10.0', 'd1', '25.0', '30.0', 'd2'])
    w = withDraft({ ...w, entries: [...w.entries, entry(35, 'interrupted')] }, undefined)
    expect(shown(w)).toEqual(['10.0', 'd1', '25.0', '30.0', 'd2', '35.0'])
  })

  it.each(['One\nTw', 'Another text'])('leaves a stopped message to the conversation when that has it (%s)', (text) => {
    let w = withDraft(windowOf([asked]), draft('One'))
    w = withDraft({ ...w, entries: [asked, entry(20, 'text', text), entry(25, 'interrupted')], turn: 'ended' }, draft('One\nTw'))
    expect(shown(w)).toEqual(['10.0', '20.0', '25.0'])
  })


  it('gives a stopped message to the conversation that stores it later', () => {
    const cut = withDraft(withDraft(windowOf([asked]), draft('One')), draft('One\nTw'))
    const stop = entry(25, 'interrupted')
    let w = withDraft({ ...cut, entries: [asked, stop], turn: 'ended' }, draft('One\nTw'))
    expect(shown(w)).toEqual(['10.0', 'd1', '25.0'])
    w = withDraft({ ...w, entries: [asked, stop, entry(26, 'text', 'One\nTw')] }, undefined)
    expect(shown(w)).toEqual(['10.0', '25.0', '26.0'])
    // The next turn can begin with the same words.
    w = withDraft({ ...cut, entries: [asked, stop, entry(30, 'user', 'again'), entry(31, 'text', 'One\nTwo')], turn: 'ended' }, undefined)
    expect(shown(w)).toEqual(['10.0', 'd1', '25.0', '30.0', '31.0'])
  })

})
