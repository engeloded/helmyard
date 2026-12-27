import { Component, useCallback, useEffect, useLayoutEffect, useRef, useState, type RefObject } from 'react'
import type { Reader } from './chatWindow'
import { isSelecting } from './isSelecting'

/** Who comes this close to the end is taken there. */
const END_PX = 40
/** Browsers round. */
const EXACT_PX = 2
const FAR_PX = 240
/** The room above a card, where the user's pinned message can be. */
const CARD_TOP_PX = 52
/** So far from either end, the page reads on. */
export const READ_ON_PX = 1200

/** What the user opened can still be loading. It grows later, so its place is held until then. */
const isLoading = (el: HTMLElement) => el.querySelector('[aria-busy="true"]') !== null

const toGo = (el: HTMLElement) => el.scrollHeight - el.scrollTop - el.clientHeight

interface Place {
  id: string
  top: number
}

/** BeforeChange calls `look` right before each change of the page that comes with it. Hooks only
 *  run after, when the browser may have moved the list by itself. */
export class BeforeChange extends Component<{ look: () => void }> {
  getSnapshotBeforeUpdate() {
    this.props.look()
    return null
  }

  componentDidUpdate() {
    // React wants it beside the above.
  }

  render() {
    return null
  }
}

export interface ReadingPosition {
  /** The end is far away. */
  far: boolean
  /** Where the user went last. Only there does the page read on: at the most it can hold, what
   *  comes in at one end goes at the other, and both ends can be near. */
  heading: RefObject<'up' | 'down'>
  /** For a BeforeChange that is drawn with the list. */
  beforeChange: () => void
  /** Call it when the list was scrolled. */
  onScroll: () => void
  toEnd: () => void
  /** Call it before something in the list opens or closes: that stays under the finger, also at
   *  the end. What has to load for it says aria-busy meanwhile. */
  hold: () => void
}

/**
 * useReadingPosition keeps what the user reads where it is while the list grows or shrinks at
 * either end, and follows the end while the user is there. The browser's own scroll anchoring
 * does not exist everywhere, so the list turns it off. Each row carries its id as data-row, and
 * its parts, like what else can fill the list, a name as data-anchor. A part of a row with several
 * entries says as data-entry which one it is of.
 * `atEnd` says that the list has the end of the conversation: the end of a part of it is no
 * place to follow. A card that asks something has data-asks. `reader` gets what is in sight or near.
 */
export function useReadingPosition(
  list: RefObject<HTMLElement | null>,
  content: RefObject<HTMLElement | null>,
  atEnd: boolean,
  reader: RefObject<Reader | null>,
): ReadingPosition {
  const following = useRef(true)
  // The user asked for the end, which may have to be read first.
  const wantsEnd = useRef(true)
  const empty = useRef(true)
  const places = useRef<Place[]>([])
  const heading = useRef<'up' | 'down'>('down')
  const lastTop = useRef(0)
  const lastRoom = useRef(0)
  const lastToGo = useRef(0)
  /** Where the list was right before the change that is being drawn. */
  const topBefore = useRef<number | null>(null)
  const shownCard = useRef<Element | null>(null)
  const [far, setFar] = useState(false)

  const note = useCallback(() => {
    const el = list.current
    if (!el) return
    const { top, bottom } = el.getBoundingClientRect()
    lastTop.current = el.scrollTop
    lastRoom.current = el.clientHeight
    lastToGo.current = toGo(el)
    const all = Array.from(el.querySelectorAll<HTMLElement>('[data-row], [data-anchor]')).map((e) => ({ el: e, id: e.dataset.row ?? e.dataset.anchor ?? '', entry: e.dataset.entry ?? e.dataset.row, box: e.getBoundingClientRect() }))
    const isWithin = (px: number) => ({ box }: { box: DOMRect }) => box.bottom > top - px && box.top < bottom + px
    empty.current = all.length === 0
    // A row with parts can be much higher than the list, so what is in sight are its parts.
    const hasParts = new Set(all.map((e) => e.el.parentElement?.closest('[data-row]')))
    const inSight = all.filter(isWithin(0))
    places.current = [...inSight.filter((e) => !hasParts.has(e.el)), ...inSight.filter((e) => hasParts.has(e.el))].map(({ id, box }) => ({ id, top: box.top - top }))
    const entries = all.filter((e) => e.entry !== undefined && !hasParts.has(e.el))
    const near = entries.filter(isWithin(READ_ON_PX))
    const last = near.at(-1)
    reader.current = last ? { first: near[0].entry ?? '', next: entries.slice(entries.indexOf(last) + 1).find((e) => e.entry !== last.entry)?.entry, following: following.current } : null
    setFar(toGo(el) > FAR_PX)
  }, [list, reader])

  const beforeChange = useCallback(() => {
    topBefore.current = list.current?.scrollTop ?? null
  }, [list])

  const settle = useCallback(() => {
    const el = list.current
    if (!el) return
    // The browser tells of a scroll a moment after it. One that nobody told of yet is the user's,
    // unless the list had to move: it became short, or it got more room than there was below, as
    // when a card takes the place of the message box. WebKit does that at once, before what else
    // is new is there, also when something in the list is replaced: hence the position from before
    // the change.
    const by = (topBefore.current ?? el.scrollTop) - lastTop.current
    topBefore.current = null
    const scrolled = toGo(el) < EXACT_PX || (by < 0 && el.clientHeight - lastRoom.current > lastToGo.current) ? 0 : by
    if (scrolled <= -1) following.current = false
    if (Math.abs(scrolled) >= 1) heading.current = scrolled < 0 ? 'up' : 'down'
    // What comes into an empty list is read from its end.
    if (empty.current) wantsEnd.current = true
    if (atEnd && wantsEnd.current) {
      wantsEnd.current = false
      following.current = true
    }
    if (following.current && atEnd) {
      // Moving the text away would lose what the user is selecting. And WebKit forgets a scroll
      // that has just begun when the list is set to where it is.
      if (!isSelecting(el) && toGo(el) >= EXACT_PX) el.scrollTop = el.scrollHeight
      // A question that is higher than the list is read from its beginning, unless the user
      // is at it.
      const card = el.querySelector('[data-asks]')
      if (card && card !== shownCard.current && !card.contains(document.activeElement)) {
        const above = card.getBoundingClientRect().top - el.getBoundingClientRect().top - CARD_TOP_PX
        if (above < 0) {
          el.scrollTop += above
          following.current = false
          shownCard.current = card
        }
      }
    } else {
      const top = el.getBoundingClientRect().top
      for (const place of places.current) {
        const row = el.querySelector<HTMLElement>(`[data-row="${CSS.escape(place.id)}"], [data-anchor="${CSS.escape(place.id)}"]`)
        if (!row) continue
        const moved = row.getBoundingClientRect().top - top - (place.top - scrolled)
        if (Math.abs(moved) >= 1) el.scrollTop += moved
        break
      }
      following.current = atEnd && toGo(el) < EXACT_PX && !isLoading(el)
    }
    note()
  }, [atEnd, list, note])

  // After every change of the list, before it is painted.
  useLayoutEffect(settle)

  // A photo or another width changes the heights without a render.
  useEffect(() => {
    if (!content.current || !list.current) return
    const observer = new ResizeObserver(settle)
    observer.observe(content.current)
    observer.observe(list.current)
    return () => observer.disconnect()
  }, [content, list, settle])

  const onScroll = useCallback(() => {
    const el = list.current
    if (!el) return
    // Where the page itself scrolled to is noted already.
    const moved = el.scrollTop - lastTop.current
    if (moved !== 0) {
      // The first bit of the way up is meant too.
      following.current = atEnd && toGo(el) < (moved < 0 ? EXACT_PX : END_PX) && !isLoading(el)
    }
    if (Math.abs(moved) >= 1) heading.current = moved < 0 ? 'up' : 'down'
    note()
  }, [atEnd, list, note])

  const toEnd = useCallback(() => {
    following.current = atEnd
    wantsEnd.current = !atEnd
    heading.current = 'down'
    // Asked for, so also while something is selected.
    if (list.current) list.current.scrollTop = list.current.scrollHeight
    note()
  }, [atEnd, list, note])

  const hold = useCallback(() => {
    following.current = false
  }, [])

  return { far, heading, beforeChange, onScroll, toEnd, hold }
}
