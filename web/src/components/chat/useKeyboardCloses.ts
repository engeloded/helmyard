import { useEffect, type RefObject } from 'react'
import { closeKeyboard } from '@/lib/useHeightAboveKeyboard'
import { isSelecting } from './isSelecting'

/** How far the finger and the list both go before it counts. Less is a tap. */
const SCROLL_PX = 10
/** A short flick can be over before the browser tells of its scroll. */
const FLICK_MS = 200

/** Where the finger last turned towards older messages, and when it last moved. */
interface Way {
  y: number
  top: number
  movedAt: number
}

/**
 * useKeyboardCloses closes the phone's keyboard, open for the message box, when a finger scrolls
 * the conversation to older messages. The list itself has to move with the finger: neither a
 * scroll of the page's own counts nor one inside a card. While some of the conversation is selected
 * the keyboard stays: a browser may drop the selection with it, and the user is about to copy.
 */
export function useKeyboardCloses(list: RefObject<HTMLElement | null>): void {
  useEffect(() => {
    const el = list.current
    if (!el) return
    let way: Way | null = null
    let y = 0

    const look = (at: number) => {
      if (!way || at - way.movedAt > FLICK_MS) return
      // The list follows a moment after the finger, so it can still go down when that has turned.
      way = { ...way, top: Math.max(way.top, el.scrollTop) }
      if (y - way.y < SCROLL_PX || way.top - el.scrollTop < SCROLL_PX) return
      if (isSelecting(el)) return
      way = null
      closeKeyboard('[data-chat-box]')
    }
    const onStart = (e: TouchEvent) => {
      y = e.touches[0].clientY
      // Two fingers zoom.
      way = e.touches.length === 1 ? { y, top: el.scrollTop, movedAt: e.timeStamp } : null
    }
    const onMove = (e: TouchEvent) => {
      if (!way) return
      y = e.touches[0].clientY
      way = y < way.y ? { y, top: el.scrollTop, movedAt: e.timeStamp } : { ...way, movedAt: e.timeStamp }
      look(e.timeStamp)
    }
    const onScroll = (e: Event) => look(e.timeStamp)

    el.addEventListener('touchstart', onStart, { passive: true })
    el.addEventListener('touchmove', onMove, { passive: true })
    el.addEventListener('scroll', onScroll, { passive: true })
    return () => {
      el.removeEventListener('touchstart', onStart)
      el.removeEventListener('touchmove', onMove)
      el.removeEventListener('scroll', onScroll)
    }
  }, [list])
}
