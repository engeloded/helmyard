import { describe, expect, it, vi } from 'vitest'
import { dropInto, mayBeNewTab, planDrop, planOnTab, zoneAt } from '@/lib/workspace/drop'
import { addPane, startWith } from '@/lib/workspace/state'
import { layOut } from '@/lib/workspace/tree'

const ANY = { beside: true, below: true }
/** Panes 2 | 3 in the first tab, and pane 4 in a second one, 5, which is in view. */
const ws = () => addPane(addPane(startWith('/sessions/a'), '/history', 'right', 2), '/', 'tab', 3)
const panes = () => layOut(ws().tabs[0].tree).panes

describe('where something lands', () => {
  it('is the pane under the point, by its nearest side or in its middle', () => {
    const at = (x: number, y: number) => {
      const hit = zoneAt(panes(), x, y)
      return hit && [hit.box.id, hit.zone]
    }
    expect(at(2, 50)).toEqual([2, 'left'])
    expect(at(48, 50)).toEqual([2, 'right'])
    expect(at(75, 5)).toEqual([3, 'up'])
    expect(at(75, 95)).toEqual([3, 'down'])
    expect(at(75, 50)).toEqual([3, 'here'])
    expect(at(101, 50)).toBeNull()
  })

  it('opens a page, swaps a pane and takes a tab to a side alone', () => {
    expect(planDrop(ws(), { kind: 'page', href: '/pulls' }, 2, 'here', ANY)).toEqual({ place: 'here', label: 'Open here' })
    expect(planDrop(ws(), { kind: 'pane', id: 3 }, 2, 'here', ANY)).toEqual({ place: 'here', label: 'Swap' })
    expect(planDrop(ws(), { kind: 'tab', id: 5 }, 2, 'left', ANY)).toEqual({ place: 'left', label: 'Split left' })
    expect(planDrop(ws(), { kind: 'tab', id: 5 }, 2, 'here', ANY)).toBeNull()
  })

  it('is nowhere on itself, and where there is room', () => {
    expect(planDrop(ws(), { kind: 'pane', id: 2 }, 2, 'left', ANY)).toBeNull()
    expect(planDrop(ws(), { kind: 'page', href: '/sessions/a' }, 2, 'left', ANY)).toBeNull()
    expect(planDrop(ws(), { kind: 'tab', id: 1 }, 2, 'left', ANY)).toBeNull()
    expect(planDrop(ws(), { kind: 'page', href: '/' }, 2, 'left', { beside: false, below: true })?.place).toBe('down')
    expect(planDrop(ws(), { kind: 'page', href: '/' }, 2, 'left', { beside: false, below: false })).toBeNull()
  })

  it('on a tab is right of its pane in use, and beside the tabs a new one', () => {
    expect(planOnTab(ws(), { kind: 'pane', id: 4 }, 1, () => ANY)).toEqual({ pane: 3, place: 'right' })
    expect(planOnTab(ws(), { kind: 'tab', id: 5 }, 1, () => ANY)).toBeNull()
    expect(mayBeNewTab(ws(), { kind: 'pane', id: 2 })).toBe(true)
    expect(mayBeNewTab(ws(), { kind: 'pane', id: 4 })).toBe(false)
  })

  it('brings a session that is open elsewhere into the middle of a pane', () => {
    const [open, goTo] = [vi.fn(), vi.fn()]
    dropInto(ws(), { kind: 'page', href: '/sessions/a' }, { pane: 4, place: 'here' }, open, goTo)
    expect(goTo.mock.calls[0][0].tabs[1].tree).toBe(2)
    dropInto(ws(), { kind: 'page', href: '/pulls' }, 'new tab', open, goTo)
    expect(open).toHaveBeenCalledWith({ href: '/pulls', place: 'tab' })
  })
})
