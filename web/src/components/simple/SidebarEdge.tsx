import { useRef, useState, type KeyboardEvent, type PointerEvent } from 'react'
import { clampWidth, SIDEBAR_RANGE, useSidebarWidth, widthChoice } from '@/lib/sidebar'

/** What an arrow key moves the edge by. */
const STEP = 16

/** SidebarEdge is the right edge of the open sidebar, which the pointer and the arrow keys move. While
 *  it is dragged only a line moves: a terminal beside it gets its new size once, at the end. */
export function SidebarEdge() {
  const { width, max } = useSidebarWidth()
  const drag = useRef<{ start: number; from: number } | null>(null)
  const [draft, setDraft] = useState<number | null>(null)
  const set = (to: number) => widthChoice.set(String(clampWidth(to, max)))
  const reset = () => widthChoice.set('')
  const at = (event: PointerEvent) => clampWidth(drag.current!.from + event.clientX - drag.current!.start, max)

  const onPointerDown = (event: PointerEvent<HTMLDivElement>) => {
    if (event.button !== 0) return
    event.preventDefault()
    drag.current = { start: event.clientX, from: width }
    // The pointer stays with the edge also over a frame, which would take its events otherwise.
    event.currentTarget.setPointerCapture(event.pointerId)
  }
  const onPointerMove = (event: PointerEvent) => {
    if (drag.current) setDraft(at(event))
  }
  const onPointerUp = (event: PointerEvent) => {
    if (!drag.current) return
    // A press that does not move keeps the default, for a double-click.
    if (event.clientX !== drag.current.start) set(at(event))
    onPointerCancel()
  }
  const onPointerCancel = () => {
    drag.current = null
    setDraft(null)
  }
  const onKeyDown = (event: KeyboardEvent) => {
    if (event.altKey || event.ctrlKey || event.metaKey || event.shiftKey) return
    if (event.key === 'ArrowRight') set(width + STEP)
    else if (event.key === 'ArrowLeft') set(width - STEP)
    else if (event.key === 'Home') reset()
    else return
    event.preventDefault()
  }

  return (
    <div className="relative z-[3] w-0 shrink-0">
      <div
        role="separator"
        tabIndex={0}
        aria-label="Width of the sidebar"
        aria-orientation="vertical"
        aria-valuenow={draft ?? width}
        aria-valuemin={SIDEBAR_RANGE.min}
        aria-valuemax={max}
        title="Drag to resize. Double-click for the default width."
        onPointerDown={onPointerDown}
        onPointerMove={onPointerMove}
        onPointerUp={onPointerUp}
        onPointerCancel={onPointerCancel}
        onDoubleClick={reset}
        onKeyDown={onKeyDown}
        style={{ transform: `translateX(calc(-50% + ${draft === null ? 0 : draft - width}px))` }}
        className="group/edge absolute inset-y-0 left-0 flex w-2 touch-none cursor-col-resize justify-center outline-none pointer-coarse:w-5"
      >
        <span
          aria-hidden="true"
          data-dragged={draft !== null || undefined}
          className="h-full w-0.5 group-hover/edge:bg-primary group-focus-visible/edge:bg-primary data-[dragged]:bg-primary"
        />
      </div>
    </div>
  )
}
