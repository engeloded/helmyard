import { cleanup, render } from '@testing-library/react'
import { useLayoutEffect, useRef } from 'react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { Reader } from '@/components/chat/chatWindow'
import { BeforeChange, useReadingPosition } from '@/components/chat/useReadingPosition'

const ROW = 100
const ROOM = 300
/** What the message box leaves of the room. */
let room = ROOM

/** The list with rows of the same height. jsdom has no layout, so this is all there is of one. */
function List({ rows, clampedTo }: { rows: string[]; clampedTo?: number }) {
  const list = useRef<HTMLDivElement>(null)
  const content = useRef<HTMLDivElement>(null)
  const reader = useRef<Reader | null>(null)
  const { onScroll, beforeChange } = useReadingPosition(list, content, true, reader)
  return (
    <div ref={list} data-testid="list" onScroll={onScroll}>
      <BeforeChange look={beforeChange} />
      <div ref={content}>{rows.map((id) => <div key={id} data-row={id} />)}</div>
      <Clamp to={clampedTo} />
    </div>
  )
}

/** What WebKit does while something in the list is replaced: for a moment the list is shorter. */
function Clamp({ to }: { to?: number }) {
  const at = useRef<HTMLSpanElement>(null)
  useLayoutEffect(() => {
    const list = at.current?.parentElement
    if (list && to !== undefined) list.scrollTop = to
  })
  return <span ref={at} />
}

const rows = (from: number, to: number) => Array.from({ length: to - from }, (_, i) => `r${from + i}`)

beforeEach(() => {
  room = ROOM
  vi.stubGlobal('ResizeObserver', class { observe() {} disconnect() {} })
  vi.spyOn(HTMLElement.prototype, 'clientHeight', 'get').mockImplementation(() => room)
  vi.spyOn(HTMLElement.prototype, 'scrollHeight', 'get').mockImplementation(function (this: HTMLElement) {
    return this.querySelectorAll('[data-row]').length * ROW
  })
  const tops = new WeakMap<Element, number>()
  vi.spyOn(Element.prototype, 'scrollTop', 'get').mockImplementation(function (this: Element) { return Math.max(0, Math.min(tops.get(this) ?? 0, this.scrollHeight - room)) })
  vi.spyOn(Element.prototype, 'scrollTop', 'set').mockImplementation(function (this: Element, top: number) {
    tops.set(this, Math.max(0, Math.min(top, this.scrollHeight - room)))
  })
  vi.spyOn(Element.prototype, 'getBoundingClientRect').mockImplementation(function (this: Element) {
    const list = this.closest('[data-testid=list]')
    if (!list || this === list) return new DOMRect(0, 0, 100, ROOM)
    return new DOMRect(0, [...list.querySelectorAll('[data-row]')].indexOf(this) * ROW - list.scrollTop, 100, ROW)
  })
})
afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
})

describe('a scroll that the browser has not told of yet', () => {
  const start = () => {
    const { getByTestId, rerender } = render(<List rows={rows(0, 20)} />)
    const el = getByTestId('list')
    expect(el.scrollTop).toBe(1700) // it follows the end
    return { el, show: (from: number, to: number, clampedTo?: number) => rerender(<List rows={rows(from, to)} clampedTo={clampedTo} />) }
  }

  it('is not undone when the list is drawn anew meanwhile', () => {
    const { el, show } = start()
    el.scrollTop -= 80 // leaves the end
    show(0, 21)
    expect(el.scrollTop).toBe(1620)
    el.scrollTop -= 80
    show(0, 21)
    expect(el.scrollTop).toBe(1540)
  })

  it('counts beside what comes in above', () => {
    const { el, show } = start()
    el.scrollTop -= 80
    show(0, 20)
    el.scrollTop -= 80
    show(-5, 20)
    expect(el.scrollTop).toBe(1540 + 5 * ROW)
  })

  it('leaves who is at the end there', () => {
    const { el, show } = start()
    show(0, 25)
    expect(el.scrollTop).toBe(2200)
    show(0, 10) // it became shorter by itself
    expect(el.scrollTop).toBe(700)
    show(0, 12)
    expect(el.scrollTop).toBe(900)
  })

  // Set to where it is, WebKit forgets a scroll of the wheel that has just begun.
  it('is not stopped by a list that is at its end already', () => {
    const { show } = start()
    const set = vi.spyOn(Element.prototype, 'scrollTop', 'set').mockClear()
    show(0, 20)
    expect(set).not.toHaveBeenCalled()
    show(0, 21)
    expect(set).toHaveBeenCalled()
  })

  // WebKit moves the list up at once when it gets more room, before what else is new is there.
  it('is not what the browser does when a card takes the place of the message box', () => {
    const { el, show } = start()
    const grow = () => {
      room = ROOM + 90
      el.scrollTop = 20 * ROW - room
    }
    grow()
    show(0, 26)
    expect(el.scrollTop).toBe(26 * ROW - room)
  })

  it('is not what the browser does while a card is replaced', () => {
    const { el, show } = start()
    show(0, 22, 1100)
    expect(el.scrollTop).toBe(1900)
    el.scrollTop -= 80 // and a scroll of the user still counts
    show(0, 22, 1100)
    expect(el.scrollTop).toBe(1820)
  })

  it('leaves who reads near the end where that was', () => {
    const { el, show } = start()
    el.scrollTop -= 50
    show(0, 20)
    room = ROOM + 90
    el.scrollTop = 20 * ROW - room
    show(0, 26)
    expect(el.scrollTop).toBe(1650)
  })

  // The keyboard of a phone closes while the finger scrolls up.
  it('counts while the list gets more room', () => {
    const { el, show } = start()
    el.scrollTop -= 400
    show(0, 20)
    el.scrollTop -= 80
    room = ROOM + 90
    show(0, 20)
    expect(el.scrollTop).toBe(1220)
  })
})
