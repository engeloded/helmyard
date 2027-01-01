import { describe, expect, it } from 'vitest'
import { layOut, leavesOf, neighbourOf, replaceLeaf, splitLeaf, withoutLeaf, withRatio, type Tree } from '@/lib/workspace/tree'

// 1 | 2
//   | 3
const three: Tree = { dir: 'row', ratio: 0.5, a: 1, b: { dir: 'col', ratio: 0.5, a: 2, b: 3 } }

describe('the tree of a tab', () => {
  it('splits on each side, in halves, and leaves the old tree alone', () => {
    const before = structuredClone(three)
    expect(splitLeaf(1, 1, 9, 'right')).toEqual({ dir: 'row', ratio: 0.5, a: 1, b: 9 })
    expect(splitLeaf(1, 1, 9, 'left')).toEqual({ dir: 'row', ratio: 0.5, a: 9, b: 1 })
    expect(splitLeaf(1, 1, 9, 'down')).toEqual({ dir: 'col', ratio: 0.5, a: 1, b: 9 })
    expect(splitLeaf(1, 1, 9, 'up')).toEqual({ dir: 'col', ratio: 0.5, a: 9, b: 1 })
    expect(leavesOf(splitLeaf(three, 3, 9, 'right'))).toEqual([1, 2, 3, 9])
    expect(three).toEqual(before)
  })

  it('gives the place of a pane that goes to its other half', () => {
    expect(withoutLeaf(three, 2)).toEqual({ dir: 'row', ratio: 0.5, a: 1, b: 3 })
    expect(withoutLeaf(three, 1)).toEqual({ dir: 'col', ratio: 0.5, a: 2, b: 3 })
    expect(withoutLeaf(1, 1)).toBeNull()
    expect(withoutLeaf(three, 7)).toEqual(three)
    expect(replaceLeaf(three, 3, 8)).toEqual({ dir: 'row', ratio: 0.5, a: 1, b: { dir: 'col', ratio: 0.5, a: 2, b: 8 } })
  })

  it('moves the one line that a path names, and never to the edge', () => {
    expect(withRatio(three, 'b', 0.7)).toMatchObject({ ratio: 0.5, b: { ratio: 0.7 } })
    expect(withRatio(three, '', 0.01)).toMatchObject({ ratio: 0.15 })
    expect(withRatio(three, '', 3)).toMatchObject({ ratio: 0.85 })
    expect(withRatio(three, 'a', 0.7)).toEqual(three)
  })

  it('tells where every pane and every line is', () => {
    const { panes, dividers } = layOut({ ...three, ratio: 0.25 })
    expect(panes).toEqual([{ id: 1, x: 0, y: 0, w: 25, h: 100 }, { id: 2, x: 25, y: 0, w: 75, h: 50 }, { id: 3, x: 25, y: 50, w: 75, h: 50 }])
    expect(dividers).toEqual([{ path: '', dir: 'row', ratio: 0.25, x: 0, y: 0, w: 100, h: 100 }, { path: 'b', dir: 'col', ratio: 0.5, x: 25, y: 0, w: 75, h: 100 }])
  })

  it('finds the pane on a side', () => {
    expect(neighbourOf(three, 2, 'left')).toBe(1)
    expect(neighbourOf(three, 2, 'down')).toBe(3)
    expect(neighbourOf(three, 3, 'up')).toBe(2)
    expect([2, 3]).toContain(neighbourOf(three, 1, 'right'))
    expect(neighbourOf(three, 1, 'left')).toBeUndefined()
    expect(neighbourOf(three, 9, 'left')).toBeUndefined()
  })
})
