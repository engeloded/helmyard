import { useEffect, useRef, type MouseEvent, type PointerEvent } from 'react'

const HOLD_MS = 500
const MOVE_LIMIT = 10

/** The row link stays a normal tap and scroll target until a touch hold opens its menu. */
export function useRowHold(enabled: boolean, open: () => void) {
  const pending = useRef<{ timer: number; id: number; x: number; y: number } | null>(null)
  const touch = useRef(false)
  const held = useRef(false)

  useEffect(() => () => {
    window.clearTimeout(pending.current?.timer)
    pending.current = null
  }, [enabled])

  const cancel = (event: PointerEvent) => {
    if (pending.current?.id !== event.pointerId) return
    window.clearTimeout(pending.current.timer)
    pending.current = null
  }

  return enabled ? {
    onPointerDown(event: PointerEvent) {
      if (!event.isPrimary) return
      window.clearTimeout(pending.current?.timer)
      pending.current = null
      touch.current = event.pointerType === 'touch'
      held.current = false
      if (!touch.current) return
      const timer = window.setTimeout(() => {
        pending.current = null
        held.current = true
        open()
      }, HOLD_MS)
      pending.current = { timer, id: event.pointerId, x: event.clientX, y: event.clientY }
    },
    onPointerMove(event: PointerEvent) {
      const start = pending.current
      if (start && Math.hypot(event.clientX - start.x, event.clientY - start.y) > MOVE_LIMIT) cancel(event)
    },
    onPointerUp: cancel,
    onPointerCancel: cancel,
    onLostPointerCapture: cancel,
    onKeyDown() {
      touch.current = false
    },
    onContextMenu(event: MouseEvent) {
      // Some browsers report a touch callout as a MouseEvent without a pointer type.
      const pointerType = (event.nativeEvent as Partial<globalThis.PointerEvent>).pointerType
      if (pointerType ? pointerType !== 'touch' : !touch.current) return
      event.preventDefault()
      event.stopPropagation()
    },
    onClickCapture(event: MouseEvent) {
      if (!held.current || event.detail === 0) return
      held.current = false
      event.preventDefault()
      event.stopPropagation()
    },
  } : {}
}
