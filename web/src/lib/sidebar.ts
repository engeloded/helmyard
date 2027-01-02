import { createContext, useContext } from 'react'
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

/** What an open and a collapsed sidebar take of the window's width at most. */
export const SIDEBAR_PX = { open: 288, collapsed: 64 } as const

/** What the sidebar takes of the window's width, null without one. */
export const SidebarWidth = createContext<number | null>(null)

/** Whether a page has room for something beside it: a window of `alone` pixels without a sidebar, or
 *  `beside` pixels next to one. Those are fewer, for a window of the usual size to still do. */
export function useRoom({ alone, beside }: { alone: number; beside: number }): boolean {
  const taken = useContext(SidebarWidth)
  return useMediaQuery(`(min-width: ${taken === null ? alone : beside + taken}px)`)
}
