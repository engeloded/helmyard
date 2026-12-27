import { describe, expect, it } from 'vitest'
import { layoutSelection, TOUCH_PX, type SelectionShape } from '../components/advanced/selectionLayout'

const ROW = 17
const place = (x: number, row: number) => ({ x, top: row * ROW, bottom: (row + 1) * ROW })
const shape = (width: number, height: number, start: [number, number], end: [number, number]): SelectionShape =>
  ({ start: place(...start), end: place(...end), width, height, moving: null })

interface Box { left: number; top: number; width: number; height: number }
const meet = (a: Box, b: Box) => a.left < b.left + b.width && b.left < a.left + a.width && a.top < b.top + b.height && b.top < a.top + a.height

describe('the handles and the bar', () => {
  it('stand around the text and cover none of it', () => {
    const { start, end, bar } = layoutSelection(shape(374, 480, [80, 12], [140, 12]))
    expect(start.top + start.height).toBe(12 * ROW)
    expect(end.top).toBe(13 * ROW)
    expect(bar.top + bar.height).toBeLessThanOrEqual(start.top)
  })

  const sizes = { 'the narrowest phone': [304, 320], sideways: [628, 206], 'above the keyboard': [304, 112], 'with hardly any room': [624, 56] }
  for (const [name, [width, height]] of Object.entries(sizes)) {
    it(`are apart and inside the terminal anywhere: ${name}`, () => {
      const rows = Math.floor(height / ROW)
      const wrong: string[] = []
      for (let from = 0; from < rows; from += 1) {
        for (let to = from; to < rows; to += 1) {
          for (const [x1, x2] of [[0, 8], [0, width], [width - 8, width], [100, 108], [150, 260], [260, 100], [width - 8, 8]]) {
            if (from === to && x1 >= x2) continue
            const { start, end, bar } = layoutSelection(shape(width, height, [x1, from], [x2, to]))
            const inside = [start, end, bar].every((box) => box.left >= 0 && box.top >= 0 && box.left + box.width <= width && box.top + box.height <= height)
            const isReachable = height < 2 * TOUCH_PX || (!meet(bar, start) && !meet(bar, end))
            if (!inside || meet(start, end) || !isReachable) wrong.push(`${from}:${x1} to ${to}:${x2}`)
          }
        }
      }
      expect(wrong).toEqual([])
    })
  }
})
