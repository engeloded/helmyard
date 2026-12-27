import type { Terminal } from '@xterm/xterm'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { attachTerminalScroll, BATCH_INTERVAL_MS, MAX_BATCH_ROWS, MAX_WAITING_ROWS, TOUCH_SCROLL_THRESHOLD_PX } from '../components/advanced/terminalScroll'

// The distance rule of terminalScroll.ts, on a screen of 80 by 24 cells of 10 by 20 px.
// jsdom has no layout and no touch: the screen's box is stubbed, and touches are plain events.

const ROW = 20
const SETTLED_MS = 5000

let host: HTMLDivElement
let screen: HTMLDivElement
let dispose: () => void
let term: { cols: number; rows: number; modes: { mouseTrackingMode: string; applicationCursorKeysMode: boolean }; buffer: { active: { type: string } }; input: ReturnType<typeof vi.fn>; scrollLines: ReturnType<typeof vi.fn> }

beforeEach(() => {
  vi.useFakeTimers()
  host = document.createElement('div')
  screen = document.createElement('div')
  screen.className = 'xterm-screen'
  screen.getBoundingClientRect = () => new DOMRect(0, 0, 800, 24 * ROW)
  host.append(screen)
  document.body.append(host)
  term = {
    cols: 80,
    rows: 24,
    modes: { mouseTrackingMode: 'any', applicationCursorKeysMode: false },
    buffer: { active: { type: 'alternate' } },
    input: vi.fn(),
    scrollLines: vi.fn(),
  }
  dispose = attachTerminalScroll(host, term as unknown as Terminal)
})
afterEach(() => {
  dispose()
  host.remove()
  vi.useRealTimers()
})

function wheel(deltaY: number, init: WheelEventInit = {}) {
  const event = new WheelEvent('wheel', { deltaY, clientX: 105, clientY: 45, bubbles: true, cancelable: true, ...init })
  Object.defineProperty(event, 'timeStamp', { value: performance.now() })
  screen.dispatchEvent(event)
  return event
}
function touch(type: string, ys: number[], x = 105) {
  const event = new Event(type, { bubbles: true, cancelable: true })
  Object.defineProperties(event, {
    touches: { value: ys.map((clientY) => ({ clientX: x, clientY })) },
    timeStamp: { value: performance.now() },
  })
  screen.dispatchEvent(event)
  return event
}
/** Moves a finger in steps of 16 ms. */
function drag(from: number, to: number, steps: number) {
  touch('touchstart', [from])
  for (let step = 1; step <= steps; step++) {
    vi.advanceTimersByTime(16)
    touch('touchmove', [from + ((to - from) * step) / steps])
  }
}

/** The rows of each batch, down for a positive number. */
const batches = () => term.input.mock.calls.map(([data]) => {
  const buttons = [...String(data).matchAll(/\x1b\[<(\d+);\d+;\d+M/g)].map(([, button]) => (button === '64' ? -1 : 1))
  return buttons.reduce((sum, one) => sum + one, 0)
})
const rows = () => batches().reduce((sum, batch) => sum + batch, 0)

describe('the wheel and the trackpad', () => {
  it('sends a report for each row of the distance, at the cell under the pointer', () => {
    wheel(100)
    vi.advanceTimersByTime(SETTLED_MS)
    expect(term.input.mock.calls).toEqual([['\x1b[<65;11;3M'.repeat(5)]])
  })

  it('adds up small moves', () => {
    for (let i = 0; i < 40; i++) {
      wheel(-4)
      vi.advanceTimersByTime(16)
    }
    vi.advanceTimersByTime(SETTLED_MS)
    expect(rows()).toBe(-8)
  })

  it('covers the whole distance of a trackpad swipe', () => {
    for (let i = 0; i < 40; i++) {
      wheel(40)
      vi.advanceTimersByTime(16)
    }
    vi.advanceTimersByTime(SETTLED_MS)
    expect(rows()).toBe(80)
  })

  it('keeps the batches apart and bounded, and ends soon after a hard flick', () => {
    const sent: number[] = []
    term.input.mockImplementation(() => sent.push(performance.now()))
    let last = 0
    for (let i = 0; i < 20; i++) {
      wheel(1000)
      last = performance.now()
      vi.advanceTimersByTime(16)
    }
    vi.advanceTimersByTime(SETTLED_MS)
    expect(Math.max(...batches())).toBe(MAX_BATCH_ROWS)
    sent.slice(1).forEach((at, i) => expect(at - sent[i]).toBeGreaterThanOrEqual(BATCH_INTERVAL_MS))
    expect(sent[sent.length - 1] - last).toBeLessThanOrEqual((MAX_WAITING_ROWS / MAX_BATCH_ROWS + 1) * (BATCH_INTERVAL_MS + 16))
  })

  it('turns at once', () => {
    for (let i = 0; i < 5; i++) wheel(1000)
    vi.advanceTimersByTime(16)
    wheel(-60)
    vi.advanceTimersByTime(SETTLED_MS)
    expect(batches()).toEqual([MAX_BATCH_ROWS, -3])
  })

  it('knows deltas in lines and pages', () => {
    wheel(3, { deltaMode: WheelEvent.DOM_DELTA_LINE })
    vi.advanceTimersByTime(SETTLED_MS)
    wheel(-1, { deltaMode: WheelEvent.DOM_DELTA_PAGE })
    vi.advanceTimersByTime(SETTLED_MS)
    expect(batches()).toEqual([3, -8, -8, -8])
  })

  it('keeps off the status line of tmux', () => {
    wheel(20, { clientY: 24 * ROW - 1 })
    vi.advanceTimersByTime(SETTLED_MS)
    expect(term.input).toHaveBeenCalledWith('\x1b[<65;11;23M')
  })

  it('counts every part of a row through small turns', () => {
    for (let i = 0; i < 100; i++) {
      wheel(i % 5 === 4 ? -1 : 2)
      vi.advanceTimersByTime(16)
    }
    vi.advanceTimersByTime(SETTLED_MS)
    expect(rows()).toBe(7) // 140 px
  })

  it('leaves zoom to the browser, and takes sideways moves without scrolling', () => {
    const reached = vi.fn()
    screen.addEventListener('wheel', reached)
    expect(wheel(100, { ctrlKey: true }).defaultPrevented).toBe(false)
    expect(wheel(100, { metaKey: true }).defaultPrevented).toBe(false)
    expect(reached).not.toHaveBeenCalled() // xterm would cancel it
    expect(wheel(5, { deltaX: 50 }).defaultPrevented).toBe(true)
    wheel(100, { shiftKey: true })
    expect(reached).not.toHaveBeenCalled() // xterm would scroll: see terminal-scroll.e2e.spec.ts
    vi.advanceTimersByTime(SETTLED_MS)
    expect(term.input).not.toHaveBeenCalled()
  })

  it('does not scroll while the button is held to select', () => {
    expect(wheel(100, { buttons: 1 }).defaultPrevented).toBe(true)
    vi.advanceTimersByTime(SETTLED_MS)
    expect(term.input).not.toHaveBeenCalled()
  })

  it('leaves the scrollback of xterm to xterm', () => {
    term.modes.mouseTrackingMode = 'none'
    term.buffer.active.type = 'normal'
    expect(wheel(100).defaultPrevented).toBe(false)
    vi.advanceTimersByTime(SETTLED_MS)
    expect(term.scrollLines).not.toHaveBeenCalled()
  })

  it('moves a full-screen program that does not track the mouse with the arrow keys', () => {
    term.modes.mouseTrackingMode = 'none'
    wheel(-40)
    vi.advanceTimersByTime(SETTLED_MS)
    term.modes.applicationCursorKeysMode = true
    wheel(20)
    vi.advanceTimersByTime(SETTLED_MS)
    expect(term.input.mock.calls).toEqual([['\x1b[A\x1b[A'], ['\x1bOB']])
  })
})

describe('a key during the momentum of a trackpad', () => {
  /** A swipe that slows down frame by frame, with a key after its first events. */
  function swipeAndType() {
    let delta = 60
    for (let i = 0; i < 30; i++, delta *= 0.93) {
      if (i === 5) window.dispatchEvent(new Event('keydown'))
      if (i === 5) term.input.mockClear()
      // A busy browser joins the events of three frames.
      const joined = i === 8 ? 3 : 1
      vi.advanceTimersByTime(16 * joined)
      wheel(-delta * joined)
    }
    return delta
  }

  it('ends the gesture, momentum included', () => {
    swipeAndType()
    vi.advanceTimersByTime(SETTLED_MS)
    expect(term.input).not.toHaveBeenCalled()
  })

  it('ends a gesture that has only just begun', () => {
    vi.advanceTimersByTime(SETTLED_MS)
    wheel(-60)
    window.dispatchEvent(new Event('keydown'))
    for (const delta of [-60, -50, -40]) {
      vi.advanceTimersByTime(16)
      wheel(delta)
    }
    vi.advanceTimersByTime(SETTLED_MS)
    expect(term.input).not.toHaveBeenCalled()
  })

  it.each([
    ['after a pause', 150, -20],
    ['the other way', 16, 20],
    ['faster', 16, -60],
  ])('a new gesture scrolls: %s', (_, pause, delta) => {
    swipeAndType()
    vi.advanceTimersByTime(pause)
    wheel(delta)
    vi.advanceTimersByTime(SETTLED_MS)
    expect(rows()).toBe(delta / ROW)
  })
})

describe('a finger', () => {
  it('takes the content along, row by row', () => {
    drag(100, 300, 20)
    vi.advanceTimersByTime(200) // it rests
    touch('touchend', [])
    vi.advanceTimersByTime(SETTLED_MS)
    expect(rows()).toBe(-10)
  })

  it('counts a slow drag with small turns', () => {
    let y = 100
    touch('touchstart', [y])
    for (let i = 0; i < 100; i++) {
      vi.advanceTimersByTime(16)
      touch('touchmove', [(y += i % 5 === 4 ? -1 : 2)])
    }
    vi.advanceTimersByTime(200)
    touch('touchend', [])
    vi.advanceTimersByTime(SETTLED_MS)
    expect(rows()).toBe(-7) // 140 px
  })

  it('brings the content back to where it started, also when fast', () => {
    drag(0, 1000, 5)
    for (let y = 800; y >= 0; y -= 200) {
      vi.advanceTimersByTime(16)
      touch('touchmove', [y])
    }
    vi.advanceTimersByTime(200)
    touch('touchend', [])
    vi.advanceTimersByTime(SETTLED_MS)
    expect(term.input).toHaveBeenCalled()
    expect(rows()).toBe(0)
  })

  it('flicks when a busy phone sends its moves 60 ms apart', () => {
    touch('touchstart', [100])
    for (const y of [160, 220]) {
      vi.advanceTimersByTime(60)
      touch('touchmove', [y])
    }
    vi.advanceTimersByTime(60)
    touch('touchend', [])
    vi.advanceTimersByTime(SETTLED_MS)
    expect(rows()).toBeLessThan(-6 - 5)
  })

  it('never goes backwards when a frame is older than the touch', () => {
    const frames: FrameRequestCallback[] = []
    vi.stubGlobal('requestAnimationFrame', (callback: FrameRequestCallback) => frames.push(callback))
    touch('touchstart', [300])
    vi.advanceTimersByTime(16)
    touch('touchmove', [281])
    touch('touchend', [])
    frames.shift()!(performance.now() - 500)
    vi.unstubAllGlobals()
    expect(term.input).not.toHaveBeenCalled()
  })

  it('does not flick for a user who wants less motion', () => {
    vi.stubGlobal('matchMedia', (query: string) => ({ matches: query === '(prefers-reduced-motion: reduce)' }))
    drag(300, 200, 6)
    touch('touchend', [])
    vi.advanceTimersByTime(SETTLED_MS)
    vi.unstubAllGlobals()
    expect(rows()).toBe(5)
  })

  it('scrolls the scrollback of xterm too', () => {
    term.modes.mouseTrackingMode = 'none'
    term.buffer.active.type = 'normal'
    drag(200, 100, 10)
    vi.advanceTimersByTime(200)
    touch('touchend', [])
    vi.advanceTimersByTime(SETTLED_MS)
    expect(term.scrollLines.mock.calls.reduce((sum, [lines]) => sum + lines, 0)).toBe(5)
  })

  it('goes on after a flick, slower and slower, and then stops', () => {
    drag(300, 200, 6)
    vi.advanceTimersByTime(8)
    touch('touchend', [])
    vi.advanceTimersByTime(SETTLED_MS)
    // About 1 px/ms, so 325 px or 16 rows beyond the 5 of the finger.
    expect(rows()).toBeGreaterThan(5 + 10)
    expect(rows()).toBeLessThan(5 + 18)
    const sent = term.input.mock.calls.length
    vi.advanceTimersByTime(SETTLED_MS)
    expect(term.input.mock.calls.length).toBe(sent)
    expect(Math.max(...batches().slice(0, 3))).toBeGreaterThan(batches()[batches().length - 1])
  })

  it.each([
    ['a touch', () => window.dispatchEvent(new Event('pointerdown'))],
    ['a key', () => window.dispatchEvent(new Event('keydown'))],
  ])('%s ends a flick', (_, stop) => {
    drag(400, 100, 6)
    touch('touchend', [])
    vi.advanceTimersByTime(100)
    stop()
    const sent = rows()
    vi.advanceTimersByTime(SETTLED_MS)
    expect(rows()).toBe(sent)
  })

  it('a hidden page ends a flick, which would jump on when the user returns', () => {
    drag(400, 100, 6)
    touch('touchend', [])
    vi.advanceTimersByTime(100)
    const hidden = vi.spyOn(document, 'visibilityState', 'get').mockReturnValue('hidden')
    document.dispatchEvent(new Event('visibilitychange'))
    hidden.mockRestore()
    const sent = rows()
    vi.advanceTimersByTime(SETTLED_MS)
    expect(rows()).toBe(sent)
  })

  it('does nothing below the threshold, sideways, or with a second finger', () => {
    touch('touchstart', [100])
    expect(touch('touchmove', [100 + TOUCH_SCROLL_THRESHOLD_PX - 1]).defaultPrevented).toBe(false)
    touch('touchend', [])
    touch('touchstart', [100])
    expect(touch('touchmove', [130], 205).defaultPrevented).toBe(false)
    touch('touchmove', [300], 205)
    touch('touchend', [])
    touch('touchstart', [100, 200])
    touch('touchmove', [10, 300])
    touch('touchend', [])
    vi.advanceTimersByTime(SETTLED_MS)
    expect(term.input).not.toHaveBeenCalled()
  })

  it('counts a slow start from where it touched, and keeps the page still', () => {
    touch('touchstart', [100])
    touch('touchmove', [103])
    expect(touch('touchmove', [120]).defaultPrevented).toBe(true)
    vi.advanceTimersByTime(200)
    expect(rows()).toBe(-1)
  })
})

it('leaves nothing behind', () => {
  drag(400, 100, 6)
  touch('touchend', [])
  dispose()
  wheel(100)
  drag(100, 300, 5)
  const sent = term.input.mock.calls.length
  vi.advanceTimersByTime(SETTLED_MS)
  expect(term.input.mock.calls.length).toBe(sent)
})

describe('the keyboard of a phone', () => {
  let input: HTMLInputElement
  beforeEach(() => {
    const terminal = document.createElement('section')
    terminal.dataset.terminal = ''
    input = document.createElement('input')
    host.replaceWith(terminal)
    terminal.append(host, input)
    input.focus()
    vi.stubGlobal('visualViewport', Object.assign(new EventTarget(), { height: 450, offsetTop: 0, scale: 1 }))
    vi.spyOn(document.documentElement, 'clientHeight', 'get').mockReturnValue(800)
  })
  afterEach(() => {
    input.parentElement?.remove()
    vi.unstubAllGlobals()
    vi.restoreAllMocks()
  })

  it('closes when the finger scrolls to older output', () => {
    drag(100, 160, 6)
    expect(document.activeElement).not.toBe(input)
  })

  it.each([
    ['newer output', () => drag(160, 100, 6)],
    ['a tap', () => drag(100, 100 + TOUCH_SCROLL_THRESHOLD_PX - 1, 2)],
    ['the wheel', () => void wheel(-100)],
  ])('stays open for %s', (_, act) => {
    act()
    vi.advanceTimersByTime(SETTLED_MS)
    expect(document.activeElement).toBe(input)
  })
})

describe('a page that is pinched larger', () => {
  const look = (offsetTop: number) => {
    vi.stubGlobal('visualViewport', Object.assign(new EventTarget(), { width: 200, height: 400, offsetLeft: 0, offsetTop, scale: 2 }))
    vi.spyOn(document.documentElement, 'clientWidth', 'get').mockReturnValue(400)
    vi.spyOn(document.documentElement, 'clientHeight', 'get').mockReturnValue(800)
  }
  afterEach(() => {
    vi.unstubAllGlobals()
    vi.restoreAllMocks()
  })

  it('moves first', () => {
    look(100)
    expect(wheel(100).defaultPrevented).toBe(false)
    drag(300, 200, 5)
    vi.advanceTimersByTime(SETTLED_MS)
    expect(term.input).not.toHaveBeenCalled()
  })

  it('leaves the rest to the terminal at its edge', () => {
    look(400)
    expect(wheel(100).defaultPrevented).toBe(true)
    vi.advanceTimersByTime(SETTLED_MS)
    expect(rows()).toBe(5)
  })
})
