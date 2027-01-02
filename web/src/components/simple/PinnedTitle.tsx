import { ChevronRight } from 'lucide-react'
import { useEffect, useLayoutEffect, useRef, useState, type RefObject } from 'react'
import { countOf, type ListSection } from '@/lib/sessionOrder'
import { useMediaQuery } from '@/lib/useMediaQuery'
import { cn } from '@/lib/utils'

/** What a section or a group of the list says about itself, for the title that stands in for its own. */
export const pinData = (fold: string, title: string, count: number, isShut: boolean, section: ListSection['key'], isNested = false, hasMenu = false) => ({
  'data-fold': fold,
  'data-title': title,
  'data-count': count,
  'data-section': section,
  'data-nested': isNested || undefined,
  'data-shut': isShut || undefined,
  'data-menu': hasMenu || undefined,
})

export const sectionPin = (section: ListSection, fold: string, isShut: boolean, hasMenu: boolean) => pinData(fold, section.title, countOf(section), isShut, section.key, false, hasMenu)

interface Pinned {
  fold: string
  title: string
  count: string
  section: string
  isNested: boolean
  /** Its own title has a menu after the count. */
  hasMenu: boolean
  /** How far the next section has pushed it out, as a negative number of pixels. */
  push: number
  height: number
}

/** The rows fade out under the title, so that it needs no ground of its own over the sidebar's. */
function fadeUnder(box: HTMLElement, line: number) {
  for (const section of box.querySelectorAll<HTMLElement>(':scope > section')) {
    const edge = line - section.getBoundingClientRect().top
    section.style.maskImage = edge > 0 ? `linear-gradient(to bottom, transparent ${edge - 2}px, black ${edge + 8}px)` : ''
  }
}

/** usePinnedTitle finds the deepest open section or group whose own title has scrolled away while its rows
 *  are at the top of the list, and folds it from there. */
export function usePinnedTitle(list: RefObject<HTMLElement | null>, isPhone: boolean, toggle: (fold: string) => void) {
  const [pinned, setPinned] = useState<Pinned | null>(null)
  // What a finger taps is 44 px high, on a wide touchscreen too.
  const isTouch = useMediaQuery('(pointer: coarse)')
  const bar = isPhone || isTouch ? 44 : 30
  // Two batches of arrivals of one group look alike, so which of them is meant is kept as the element.
  const source = useRef<HTMLElement>(undefined)
  const alike = (box: HTMLElement, { fold, section }: Pinned) => [...box.querySelectorAll<HTMLElement>('section[data-fold]')].filter((one) => one.dataset.fold === fold && one.dataset.section === section)
  const look = () => {
    const box = list.current
    if (!box) return
    const top = box.getBoundingClientRect().top
    let found: Pinned | null = null
    for (const one of box.querySelectorAll<HTMLElement>('section[data-fold]:not([data-shut])')) {
      const { bottom } = one.getBoundingClientRect()
      const head = one.firstElementChild!.getBoundingClientRect()
      const isNested = one.dataset.nested !== undefined
      // A section's title is taken over where the pinned one has its words, so that they do not jump.
      // A group's lies under its section's until then.
      const line = isNested ? head : one.firstElementChild!.firstElementChild!.getBoundingClientRect()
      const isGone = isNested ? head.bottom <= top + bar && bottom > top + bar : line.top + line.bottom < 2 * top + bar && bottom > top + 8
      if (!isGone) continue
      source.current = one
      const { fold, title, count, section } = one.dataset as Record<string, string>
      found = { fold, title, count, section, isNested, hasMenu: one.dataset.menu !== undefined, push: isNested ? 0 : Math.min(0, Math.round(bottom - top - bar)), height: bar }
    }
    fadeUnder(box, found ? top + found.height + found.push : 0)
    setPinned((was) => (JSON.stringify(was) === JSON.stringify(found) ? was : found))
  }

  const landing = useRef<{ to: Pinned; nth: number }>(undefined)
  const minimize = () => {
    if (!pinned || !list.current || !source.current) return
    landing.current = { to: pinned, nth: alike(list.current, pinned).indexOf(source.current) }
    toggle(pinned.fold)
  }
  // The rows change without a scroll too. What was folded lands where its pinned title was.
  useLayoutEffect(() => {
    const box = list.current
    if (box && landing.current) {
      const { to, nth } = landing.current
      landing.current = undefined
      const one = alike(box, to)[nth]
      if (one) {
        box.scrollTop += one.getBoundingClientRect().top - box.getBoundingClientRect().top - (to.isNested ? bar : 0)
        one.querySelector<HTMLElement>('[data-row-fold], button')?.focus({ preventScroll: true })
      }
    }
    look()
  })

  // A turned phone or a resized window moves the rows without a scroll or a render.
  const latest = useRef(look)
  latest.current = look
  useEffect(() => {
    if (!list.current || typeof ResizeObserver === 'undefined') return
    const watch = new ResizeObserver(() => latest.current())
    watch.observe(list.current)
    return () => watch.disconnect()
  }, [list])

  // Room for the title whenever a row is scrolled into view, also before it shows.
  return { pinned, look, minimize, style: { scrollPaddingTop: bar + 4 } }
}

const toneOf = (section: string) => (section === 'needs you' ? 'text-warning-foreground' : section === 'finished' ? 'text-news-text' : 'text-muted-foreground')

/** The title that stays at the top of the list. It is inside the list, so that the wheel and a swipe over it
 *  scroll, and the order holds while the pointer is on it. The list's keys go to the title itself, which is why this
 *  one is no stop of the Tab key beside a keyboard. */
export function PinnedTitle({ pinned, isPhone, onMinimize }: { pinned: Pinned; isPhone: boolean; onMinimize: () => void }) {
  return (
    <div className="sticky top-0 z-20 h-0">
      <div className="overflow-hidden" style={{ height: pinned.height + pinned.push }}>
        <button
          type="button"
          data-pinned-title
          tabIndex={isPhone ? 0 : -1}
          aria-label={`Minimize ${pinned.title}`}
          onClick={onMinimize}
          style={{ transform: `translateY(${pinned.push}px)`, height: pinned.height }}
          className={cn('group/pin flex w-full items-center gap-1.5 rounded-lg px-1 text-left font-medium outline-none hover:bg-foreground/5 hover:text-foreground focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-ring', isPhone ? 'text-[13px]' : 'text-xs', pinned.hasMenu && (isPhone ? 'pr-12' : 'pointer-coarse:pr-12'), toneOf(pinned.section))}
        >
          {/* Laid out as the title it stands for, so that nothing moves when it takes over. */}
          <ChevronRight aria-hidden="true" className="h-3.5 w-3.5 shrink-0 rotate-90" />
          <span className={cn('min-w-0 truncate', pinned.isNested && 'font-semibold')}>{pinned.title}</span>
          <span className={cn('ml-auto pr-1.5 tabular-nums pointer-fine:group-hover/pin:hidden', pinned.section !== 'needs you' && 'text-muted-foreground')}>{pinned.count}</span>
          <span className="ml-auto hidden pr-1.5 pointer-fine:group-hover/pin:inline">Minimize</span>
        </button>
      </div>
    </div>
  )
}
