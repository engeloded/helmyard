import { createContext, useContext, useSyncExternalStore } from 'react'
import { browserChoice } from './browserChoice'
import { useMediaQuery } from './useMediaQuery'

export const sidebarChoice = browserChoice<'open' | 'collapsed'>('sessionbay-sidebar', 'open', (word) => word === 'open' || word === 'collapsed')

/** Below this there is no room for an open sidebar beside the page, so opening it covers the page. */
const FITS_OPEN = '(min-width: 1024px)'

export function useSidebar() {
  const fits = useMediaQuery(FITS_OPEN)
  const isOpen = sidebarChoice.use() === 'open' && fits
  return { fits, isOpen }
}

/** The width that the user dragged the open sidebar to, '' for the default. */
export const widthChoice = browserChoice<string>('sessionbay-sidebar-width', '', (word) => /^\d+$/.test(word))

export const SIDEBAR_RANGE = { min: 232, max: 480 } as const
/** Below this the sidebar shows its name and its main button without their pictures, to keep the words whole. */
export const NARROW_PX = 256
/** What a wider sidebar leaves to the page at least. */
const PAGE_MIN = 640

const widest = () => Math.max(SIDEBAR_RANGE.min, Math.min(SIDEBAR_RANGE.max, window.innerWidth - PAGE_MIN))
const onResize = (changed: () => void) => {
  window.addEventListener('resize', changed)
  return () => window.removeEventListener('resize', changed)
}

export const clampWidth = (width: number, max: number) => Math.round(Math.max(SIDEBAR_RANGE.min, Math.min(max, width)))

/** The width of the open sidebar: `custom` is the dragged one as far as the window allows it, null
 *  for the default, which the classes of the sidebar give. */
export function useSidebarWidth() {
  const kept = widthChoice.use()
  const max = useSyncExternalStore(onResize, widest)
  const isXl = useMediaQuery('(min-width: 1280px)')
  const custom = kept ? clampWidth(Number(kept), max) : null
  return { custom, width: custom ?? (isXl ? 288 : 264), max }
}

/** What an open and a collapsed sidebar take of the window's width at most, by default. */
export const SIDEBAR_PX = { open: 288, collapsed: 64 } as const

/** What the sidebar takes of the window's width, null without one. */
export const SidebarWidth = createContext<number | null>(null)

/** Whether a page has room for something beside it: a window of `alone` pixels without a sidebar, or
 *  `beside` pixels next to one. Those are fewer, for a window of the usual size to still do. */
export function useRoom({ alone, beside }: { alone: number; beside: number }): boolean {
  const taken = useContext(SidebarWidth)
  return useMediaQuery(`(min-width: ${taken === null ? alone : beside + taken}px)`)
}
