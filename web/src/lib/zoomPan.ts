// A page that is pinched larger, on a phone or a trackpad, shows a part of itself that the browser
// moves about. But whatever scrolls below the finger takes the swipe first, and the app is made of
// such lists: a long conversation would never let go of it, and its header and message box could not
// be reached. So while the page is larger they do not scroll by themselves. The page moves first, and
// once it is at its edge, the list below the finger goes on.

const ZOOMED = 1.01
const EDGE_PX = 1
const LINE_PX = 16

export const isZoomed = () => (window.visualViewport?.scale ?? 1) > ZOOMED

/** Whether the part in sight can still move that way, right and down for positive numbers. */
export function pansTowards(x: number, y: number): boolean {
  const view = window.visualViewport
  if (!view || !isZoomed()) return false
  const { clientWidth, clientHeight } = document.documentElement
  const room = (by: number, offset: number, shown: number, all: number) => (by < 0 ? offset > EDGE_PX : by > 0 && offset + shown < all - EDGE_PX)
  return Math.abs(x) > Math.abs(y) ? room(x, view.offsetLeft, view.width, clientWidth) : room(y, view.offsetTop, view.height, clientHeight)
}

const HELD = 'data-zoom-held'
const SCROLLS = /auto|scroll/

/** Marks an element that the user can scroll. A text field keeps its own ways, and so does the terminal. */
function hold(el: Element) {
  if (!(el instanceof HTMLElement) || el.hasAttribute(HELD) || el.matches('textarea, .terminal-shell *')) return
  if (el.scrollHeight <= el.clientHeight && el.scrollWidth <= el.clientWidth) return
  const { overflowX, overflowY, borderLeftWidth, borderRightWidth } = getComputedStyle(el)
  if (!SCROLLS.test(overflowX + overflowY)) return
  const bar = el.offsetWidth - el.clientWidth - parseFloat(borderLeftWidth) - parseFloat(borderRightWidth) > 1
  el.setAttribute(HELD, bar ? 'bar' : '')
}

function* above(target: EventTarget | null) {
  for (let el = target instanceof Element ? target : null; el; el = el.parentElement) yield el
}

/** Scrolls the nearest list that can go that way. */
function scrollBelow(target: EventTarget | null, x: number, y: number) {
  const sideways = Math.abs(x) > Math.abs(y)
  for (const el of above(target)) {
    if (!el.hasAttribute(HELD)) continue
    const before = sideways ? el.scrollLeft : el.scrollTop
    if (sideways) el.scrollLeft += x
    else el.scrollTop += y
    if ((sideways ? el.scrollLeft : el.scrollTop) !== before) return
  }
}

const inTerminal = (target: EventTarget | null) => target instanceof Element && target.closest('.terminal-shell') !== null

/** Has a swipe move the whole page while it is pinched larger. Returns what ends that. */
export function panWhenZoomed(): () => void {
  const view = window.visualViewport
  if (!view) return () => {}
  const root = document.documentElement
  let last: { x: number; y: number } | null = null

  const measure = () => {
    if (isZoomed() === root.hasAttribute('data-zoomed')) return
    if (isZoomed()) {
      document.querySelectorAll('body *').forEach(hold)
      root.setAttribute('data-zoomed', '')
    } else {
      root.removeAttribute('data-zoomed')
      document.querySelectorAll(`[${HELD}]`).forEach((el) => el.removeAttribute(HELD))
    }
  }
  /** What came to the page since. */
  const holdAbove = (target: EventTarget | null) => {
    for (const el of above(target)) hold(el)
  }

  const onWheel = (event: WheelEvent) => {
    if (!isZoomed() || event.ctrlKey || event.metaKey || inTerminal(event.target)) return
    holdAbove(event.target)
    event.stopPropagation() // a dialog would refuse what does not scroll it
    if (pansTowards(event.deltaX, event.deltaY)) return
    const unit = event.deltaMode === WheelEvent.DOM_DELTA_PIXEL ? 1 : LINE_PX
    scrollBelow(event.target, event.deltaX * unit, event.deltaY * unit)
  }
  const onTouchStart = (event: TouchEvent) => {
    const finger = event.touches[0]
    last = event.touches.length === 1 ? { x: finger.screenX, y: finger.screenY } : null
    if (isZoomed()) holdAbove(event.target)
  }
  const onTouchMove = (event: TouchEvent) => {
    if (event.touches.length !== 1) last = null
    if (!isZoomed() || !last || inTerminal(event.target)) return
    event.stopPropagation()
    const { screenX, screenY } = event.touches[0]
    const x = (last.x - screenX) / view.scale
    const y = (last.y - screenY) / view.scale
    last = { x: screenX, y: screenY }
    if (!pansTowards(x, y)) scrollBelow(event.target, x, y)
  }

  measure()
  view.addEventListener('resize', measure)
  const early = { capture: true, passive: true }
  window.addEventListener('wheel', onWheel, early)
  window.addEventListener('touchstart', onTouchStart, early)
  window.addEventListener('touchmove', onTouchMove, early)
  return () => {
    view.removeEventListener('resize', measure)
    window.removeEventListener('wheel', onWheel, early)
    window.removeEventListener('touchstart', onTouchStart, early)
    window.removeEventListener('touchmove', onTouchMove, early)
  }
}
