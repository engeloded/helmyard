import { describe, expect, it } from 'vitest'
import { addPane, closePane, closeTab, currentTab, focusedPane, focusPane, graftTab, isSplit, moveTab, placePane, swapPanes, removePane, renameTab, reopen, selectTab, setHref, setRatio, startWith, stepPane, tabOf, toggleEnlarged, type Workspace } from '@/lib/workspace/state'
import { leavesOf } from '@/lib/workspace/tree'

/** Panes 2 | 3 in the first tab. */
const two = () => addPane(startWith('/a'), '/b', 'right', 2)
/** The same, and pane 4 in a second tab, 5. */
const withTab = () => addPane(two(), '/c', 'tab', 3)
const shape = (ws: Workspace) => ws.tabs.map((tab) => leavesOf(tab.tree))

describe('tabs and panes', () => {
  it('starts with one page, which is no split', () => {
    const ws = startWith('/a')
    expect(isSplit(ws)).toBe(false)
    expect(ws.panes[focusedPane(ws)]).toEqual({ href: '/a' })
  })

  it('opens beside a pane or in a new tab, and goes there', () => {
    expect(shape(two())).toEqual([[2, 3]])
    expect(focusedPane(two())).toBe(3)
    const ws = withTab()
    expect(shape(ws)).toEqual([[2, 3], [4]])
    expect(focusedPane(ws)).toBe(4)
    expect(isSplit(ws)).toBe(true)
    expect(new Set([...ws.tabs.map((tab) => tab.id), 2, 3, 4]).size).toBe(5)
  })

  it('changes nothing in the state it is given', () => {
    const ws = withTab()
    const before = structuredClone(ws)
    closePane(ws, 2)
    placePane(ws, 4, 'down', 2)
    setRatio(ws, 1, '', 0.3)
    closeTab(ws, 1)
    expect(ws).toEqual(before)
  })

  it('moves a pane between tabs, and a tab without panes goes', () => {
    const ws = placePane(withTab(), 4, 'down', 3)
    expect(shape(ws)).toEqual([[2, 3, 4]])
    expect(ws.current).toBe(1)
    const out = placePane(ws, 2, 'tab', 2)
    expect(shape(out)).toEqual([[3, 4], [2]])
    expect(focusedPane(out)).toBe(2)
    // One that is alone in its tab has nowhere to go.
    expect(placePane(out, 2, 'tab', 2)).toBe(out)
    expect(placePane(out, 3, 'right', 3).tabs).toEqual(focusPane(out, 3).tabs)
  })

  it('takes the place of another pane', () => {
    const ws = placePane(withTab(), 4, 'here', 3)
    expect(shape(ws)).toEqual([[2, 4]])
    expect(Object.keys(ws.panes)).toEqual(['2', '4'])
  })

  it('closes a pane and puts it back where it was', () => {
    const ws = setRatio(two(), 1, '', 0.3)
    const closed = closePane(ws, 3)
    expect(shape(closed)).toEqual([[2]])
    expect(closed.panes).toEqual({ 2: { href: '/a' } })
    expect(focusedPane(closed)).toBe(2)
    const back = reopen(closed)
    expect(back.tabs).toEqual(ws.tabs)
    expect(back.panes).toEqual(ws.panes)
    expect(reopen(back)).toBe(back)
  })

  it('puts a pane beside the focused one when its tab has changed meanwhile, or is gone', () => {
    const closed = closePane(two(), 3)
    expect(shape(reopen(addPane(closed, '/x', 'down', 2)))).toEqual([[2, 4, 3]])
    const elsewhere = closeTab(selectTab(addPane(closed, '/x', 'tab', 2), 1), 1)
    expect(shape(reopen({ ...elsewhere, closed: elsewhere.closed.slice(0, 1) }))).toEqual([[4, 3]])
  })

  it('closes a tab and puts it back between the others', () => {
    const ws = addPane(withTab(), '/d', 'tab', 4)
    const second = tabOf(ws, 4)!.id
    const closed = closeTab(selectTab(ws, second), second)
    expect(shape(closed)).toEqual([[2, 3], [6]])
    expect(focusedPane(closed)).toBe(6)
    expect(shape(reopen(closed))).toEqual([[2, 3], [4], [6]])
    expect(shape(closePane(ws, 6))).toEqual([[2, 3], [4]])
  })

  it('brings no page back that is shown by now', () => {
    expect(shape(reopen(closePane(two(), 3), (href) => href === '/b'))).toEqual([[2]])
    const closed = closeTab(selectTab(withTab(), 1), 1)
    expect(shape(reopen(closed, (href) => href === '/a'))).toEqual([[3], [4]])
    expect(shape(reopen(closed, () => true))).toEqual([[4]])
  })

  it('keeps the last pane and the last tab', () => {
    const ws = startWith('/a')
    expect(closePane(ws, 2)).toBe(ws)
    expect(removePane(ws, 2)).toBe(ws)
    expect(closeTab(two(), 1).tabs).toHaveLength(1)
  })

  it('remembers only the last few that were closed', () => {
    let ws = two()
    for (let i = 0; i < 15; i++) {
      ws = addPane(ws, `/${i}`, 'down', 2)
      ws = closePane(ws, focusedPane(ws))
    }
    expect(ws.closed).toHaveLength(10)
  })

  it('enlarges the pane in view, and not one that is alone', () => {
    const ws = toggleEnlarged(two(), 2)
    expect(currentTab(ws)).toMatchObject({ enlarged: true, focused: 2 })
    expect(currentTab(toggleEnlarged(ws, 2)).enlarged).toBe(false)
    expect(currentTab(closePane(ws, 3)).enlarged).toBe(false)
    const alone = startWith('/a')
    expect(toggleEnlarged(alone, 2)).toBe(alone)
  })

  it('goes to the pane on a side, and around', () => {
    const ws = two()
    expect(focusedPane(stepPane(ws, 'left'))).toBe(2)
    expect(stepPane(ws, 'right')).toBe(ws)
    expect(focusedPane(stepPane(ws, 'next'))).toBe(2)
    expect(focusedPane(stepPane(stepPane(ws, 'previous'), 'previous'))).toBe(3)
  })

  it('names a tab, and an empty name is none', () => {
    const ws = renameTab(two(), 1, ' Bakery ')
    expect(ws.tabs[0].name).toBe('Bakery')
    expect(renameTab(ws, 1, ' ').tabs[0]).not.toHaveProperty('name')
  })

  it('ignores what is not there', () => {
    const ws = two()
    expect(focusPane(ws, 99)).toBe(ws)
    expect(selectTab(ws, 99)).toBe(ws)
    expect(setHref(ws, 99, '/x')).toBe(ws)
    expect(setHref(ws, 2, '/a')).toBe(ws)
    expect(closeTab(ws, 99)).toBe(ws)
  })
})

describe('what a drag does to tabs and panes', () => {
  it('has two panes change places, also between tabs', () => {
    expect(shape(swapPanes(two(), 2, 3))).toEqual([[3, 2]])
    const ws = swapPanes(withTab(), 4, 2)
    expect(shape(ws)).toEqual([[4, 3], [2]])
    expect(focusedPane(ws)).toBe(4)
    expect(ws.tabs[1].focused).toBe(2)
    expect(swapPanes(two(), 2, 2)).toEqual(two())
  })

  it('puts a whole tab beside a pane of another, and the tab goes', () => {
    const ws = graftTab(selectTab(withTab(), 1), 5, 'left', 3)
    expect(shape(ws)).toEqual([[2, 4, 3]])
    expect(focusedPane(ws)).toBe(4)
    expect(Object.keys(ws.panes)).toEqual(['2', '3', '4'])
    const before = withTab()
    expect(graftTab(before, 5, 'left', 4)).toBe(before)
  })

  it('moves a tab before another one or to the end', () => {
    const ws = withTab()
    const ids = (next: Workspace) => next.tabs.map((tab) => tab.id)
    expect(ids(moveTab(ws, 5, 0))).toEqual([5, 1])
    expect(ids(moveTab(ws, 1, 2))).toEqual([5, 1])
    expect(moveTab(ws, 1, 1)).toBe(ws)
    expect(moveTab(ws, 5, 2)).toBe(ws)
  })
})
