import { act, renderHook } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { ReactNode } from 'react'
import { useSidePanel } from '../hooks/useSidePanel'
import { SIDEBAR_PX, sidebarChoice, SidebarWidth, useSidebar } from '../lib/sidebar'
import { useWideScreen } from '../lib/useWideScreen'
import { useLayout, viewChoice } from '../lib/view'
import { stubScreen } from './screen'

beforeEach(() => {
  localStorage.clear()
  viewChoice.recall()
  sidebarChoice.recall()
})
afterEach(() => vi.unstubAllGlobals())

describe('the choice of the view', () => {
  it('is the full one until this browser chose, and is kept', () => {
    expect(viewChoice.get()).toBe('full')
    viewChoice.set('simple')
    viewChoice.recall()
    expect(viewChoice.get()).toBe('simple')
    localStorage.setItem('helmyard-view', 'other')
    viewChoice.recall()
    expect(viewChoice.get()).toBe('full')
  })

  it('holds for the page where the browser refuses its storage', () => {
    const refuse = vi.spyOn(Storage.prototype, 'setItem').mockImplementation(() => { throw new Error('no') })
    viewChoice.set('simple')
    expect(viewChoice.get()).toBe('simple')
    refuse.mockRestore()
  })

  it.each([
    [1440, false, 'sidebar'], [768, false, 'sidebar'], [767, false, 'list'], [1024, true, 'sidebar'], [1023, true, 'list'],
  ] as const)('at %i px, by touch %s, is a %s', (width, touch, layout) => {
    stubScreen(width, touch)
    const { result } = renderHook(useLayout)
    expect(result.current).toBe('full')
    act(() => viewChoice.set('simple'))
    expect(result.current).toBe(layout)
  })
})

describe('the panel of a session', () => {
  it.each([[1440, false], [800, true]] as const)('at %i px, by touch %s, is closed until it is asked for', (width, touch) => {
    stubScreen(width, touch)
    localStorage.setItem('helmyard-side-panel', 'open') // what an older version kept
    const { result, rerender } = renderHook(({ id }) => useSidePanel(id, touch), { initialProps: { id: 's1' } })
    expect(result.current.isOpen).toBe(false)
    act(() => result.current.setOpen(true))
    expect(result.current.isOpen).toBe(true)
    rerender({ id: 's2' })
    expect(result.current.isOpen).toBe(false)
  })

  it('does not cover the session when the window narrows under an open one', () => {
    const { resize } = stubScreen(1440)
    const { result } = renderHook(() => useSidePanel('s1', false))
    act(() => result.current.setOpen(true))
    resize(800)
    expect(result.current.isOpen).toBe(false)
    resize(1440)
    expect(result.current.isOpen).toBe(true)
  })
})

describe('the room beside the sidebar', () => {
  const inside = (width: number | null) => ({ children }: { children: ReactNode }) => <SidebarWidth.Provider value={width}>{children}</SidebarWidth.Provider>
  const beside = (taken: number | null) => renderHook(() => useSidePanel('s1', false).beside, { wrapper: inside(taken) }).result.current

  it('is what the panels go by, and the window without one', () => {
    stubScreen(1279)
    expect([beside(null), beside(SIDEBAR_PX.open), beside(SIDEBAR_PX.collapsed)]).toEqual([true, false, true])
    stubScreen(1280)
    expect(beside(SIDEBAR_PX.open)).toBe(true)
    stubScreen(1440)
    expect(renderHook(useWideScreen, { wrapper: inside(SIDEBAR_PX.open) }).result.current).toBe(true)
  })

  it('is too small for an open sidebar below 1024 px, whatever was chosen', () => {
    const { resize } = stubScreen(1100)
    const { result } = renderHook(useSidebar)
    expect(result.current).toEqual({ fits: true, isOpen: true })
    resize(900)
    expect(result.current).toEqual({ fits: false, isOpen: false })
    resize(1100)
    act(() => sidebarChoice.set('collapsed'))
    expect(result.current).toEqual({ fits: true, isOpen: false })
  })
})
