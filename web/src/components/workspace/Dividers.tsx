import { useRef, type KeyboardEvent, type PointerEvent } from 'react'
import { clampRatio, type Divider, type Path } from '@/lib/workspace/tree'
import { cn } from '@/lib/utils'

/** What an arrow key moves a line by. */
const STEP = 0.03
const INSET_PX = 8

interface Props {
  dividers: Divider[]
  /** The line is at `ratio` now, while it is dragged. */
  onDrag: (path: Path, ratio: number) => void
  /** It stays there. */
  onSet: (path: Path, ratio: number) => void
  onDrop: () => void
}

/** Dividers are the lines between the panes of a tab, which the pointer and the arrow keys move. */
export function Dividers({ dividers, ...on }: Props) {
  return dividers.map((divider) => <Line key={`${divider.path} ${divider.dir}`} divider={divider} {...on} />)
}

function Line({ divider: { x, y, w, h, path, dir, ratio }, onDrag, onSet, onDrop }: Omit<Props, 'dividers'> & { divider: Divider }) {
  const isRow = dir === 'row'
  const drag = useRef<{ start: number; length: number; from: number } | null>(null)
  const at = (event: PointerEvent) => (isRow ? event.clientX : event.clientY)

  const onPointerDown = (event: PointerEvent<HTMLDivElement>) => {
    if (event.button !== 0) return
    const stage = event.currentTarget.parentElement!
    const length = isRow ? (stage.clientWidth * w) / 100 : (stage.clientHeight * h) / 100
    drag.current = { start: at(event), length, from: ratio }
    // The pointer stays with the line also over a frame, which would take its events otherwise.
    event.currentTarget.setPointerCapture(event.pointerId)
  }
  const onPointerMove = (event: PointerEvent) => {
    const { current: from } = drag
    if (from && from.length > 0) onDrag(path, clampRatio(from.from + (at(event) - from.start) / from.length))
  }
  const end = () => {
    if (!drag.current) return
    drag.current = null
    onDrop()
  }
  const onKeyDown = (event: KeyboardEvent) => {
    if (event.altKey || event.ctrlKey || event.metaKey || event.shiftKey) return
    const step = event.key === (isRow ? 'ArrowRight' : 'ArrowDown') ? STEP : event.key === (isRow ? 'ArrowLeft' : 'ArrowUp') ? -STEP : 0
    if (!step) return
    event.preventDefault()
    onSet(path, ratio + step)
  }

  // It ends before the lines that it meets, so that those can be taken there.
  const along = (start: number, length: number) => [`calc(${start}% + ${INSET_PX}px)`, `calc(${length}% - ${2 * INSET_PX}px)`]
  const [start, size] = isRow ? along(y, h) : along(x, w)
  const style = isRow ? { left: `${x + w * ratio}%`, top: start, height: size } : { top: `${y + h * ratio}%`, left: start, width: size }
  return (
    <div
      role="separator"
      tabIndex={0}
      aria-label={isRow ? 'Width of the panes' : 'Height of the panes'}
      aria-orientation={isRow ? 'vertical' : 'horizontal'}
      aria-valuenow={Math.round(ratio * 100)}
      aria-valuemin={15}
      aria-valuemax={85}
      title="Drag to resize. Double-click for equal halves."
      onPointerDown={onPointerDown}
      onPointerMove={onPointerMove}
      onPointerUp={end}
      onPointerCancel={end}
      onDoubleClick={() => onSet(path, 0.5)}
      onKeyDown={onKeyDown}
      style={style}
      className={cn(
        'group/line absolute z-[3] flex touch-none items-center justify-center outline-none',
        isRow ? 'w-2.5 -translate-x-1/2 cursor-col-resize pointer-coarse:w-5' : 'h-2.5 -translate-y-1/2 cursor-row-resize pointer-coarse:h-5',
      )}
    >
      <span
        aria-hidden="true"
        className={cn('rounded-full bg-muted-foreground/40 group-hover/line:bg-primary group-focus-visible/line:bg-primary group-focus-visible/line:ring-2 group-focus-visible/line:ring-ring', isRow ? 'h-9 w-[3px]' : 'h-[3px] w-9')}
      />
    </div>
  )
}
