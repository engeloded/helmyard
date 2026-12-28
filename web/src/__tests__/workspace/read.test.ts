import { describe, expect, it } from 'vitest'
import { readWorkspace, writeWorkspace } from '@/lib/workspace/read'
import { addPane, closePane, renameTab, startWith } from '@/lib/workspace/state'

const ws = renameTab(addPane(addPane(startWith('/sessions/a?view=chat'), '', 'right', 2), '/history', 'tab', 2), 1, 'Work')
const changed = (change: (raw: any) => void) => {
  const raw = JSON.parse(writeWorkspace(ws)!)
  change(raw)
  return readWorkspace(JSON.stringify(raw))
}

describe('the layout in the storage of a window', () => {
  it('comes back as it was, without what was closed', () => {
    expect(readWorkspace(writeWorkspace(ws))).toEqual(ws)
    const closed = closePane(ws, 3)
    expect(readWorkspace(writeWorkspace(closed))).toMatchObject({ tabs: closed.tabs, closed: [] })
  })

  it('is not kept for a single page', () => {
    expect(writeWorkspace(startWith('/a'))).toBeNull()
  })

  it('holds addresses and names, and nothing else', () => {
    expect(Object.keys(JSON.parse(writeWorkspace(ws)!)).sort()).toEqual(['current', 'panes', 'tabs'])
  })

  it('is refused when it is broken', () => {
    for (const text of [null, '', '{', '[]', '{}', '{"tabs":[],"panes":{}}', '{"tabs":[3],"panes":{}}']) expect(readWorkspace(text)).toBeNull()
    expect(changed((raw) => (raw.panes[2].href = 'https://evil.example/'))).toBeNull()
    expect(changed((raw) => delete raw.panes[2])).toBeNull()
    expect(changed((raw) => (raw.tabs[1].tree = 2))).toBeNull()
    expect(changed((raw) => (raw.tabs[0].tree.dir = 'x'))).toBeNull()
    expect(changed((raw) => (raw.tabs[0].tree.a = 'x'))).toBeNull()
    expect(changed((raw) => (raw.tabs[0].id = 'x'))).toBeNull()
    let deep: unknown = 2
    for (let i = 0; i < 40; i++) deep = { dir: 'row', ratio: 0.5, a: deep, b: 100 + i }
    expect(changed((raw) => (raw.tabs[0].tree = deep))).toBeNull()
  })

  it('is mended where that is safe', () => {
    const mended = changed((raw) => {
      raw.current = 99
      raw.tabs[0].focused = 99
      raw.tabs[0].tree.ratio = 7
      raw.tabs[1].enlarged = true
    })
    expect(mended).toMatchObject({ current: 1, tabs: [{ focused: 2, tree: { ratio: 0.85 } }, { enlarged: false }] })
  })
})
