import { act, fireEvent, render, renderHook, screen } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { ReactNode } from 'react'
import { SidebarEdge } from '../components/simple/SidebarEdge'
import { useSidePanel } from '../hooks/useSidePanel'
import { SIDEBAR_PX, sidebarChoice, SidebarWidth, useSidebar, useSidebarWidth, widthChoice } from '../lib/sidebar'
import { useWideScreen } from '../lib/useWideScreen'
import { useSidebarLayout } from '../lib/view'
import { stubScreen } from './screen'

beforeEach(() => {
  localStorage.clear()
  sidebarChoice.recall()
  widthChoice.recall()
})
afterEach(() => vi.unstubAllGlobals())

describe('the responsive layout', () => {
  it.each([
    [1440, false, true], [768, false, true], [767, false, false], [1024, true, true], [1023, true, false],
  ] as const)('at %i px, by touch %s, shows a sidebar: %s', (width, touch, sidebar) => {
    localStorage.setItem('sessionbay-view', 'full') // saved by an earlier version
    stubScreen(width, touch)
    const { result } = renderHook(useSidebarLayout)
    expect(result.current).toBe(sidebar)
  })
})

describe('the panel of a session', () => {
  it.each([[1440, false], [800, true]] as const)('at %i px, by touch %s, is closed until it is asked for', (width, touch) => {
    stubScreen(width, touch)
    localStorage.setItem('sessionbay-side-panel', 'open') // what an older version kept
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

describe('the edge of the sidebar', () => {
  const window_ = (width: number) => {
    stubScreen(width)
    vi.stubGlobal('innerWidth', width)
  }
  const edge = () => screen.getByRole('separator', { name: 'Width of the sidebar' })
  const now = () => Number(edge().getAttribute('aria-valuenow'))
  const kept = () => localStorage.getItem('sessionbay-sidebar-width')

  it('moves by the arrow keys within its range, and Home and a double-click reset it', () => {
    window_(1440)
    render(<SidebarEdge />)
    expect(now()).toBe(288)
    fireEvent.keyDown(edge(), { key: 'ArrowRight' })
    expect([now(), kept()]).toEqual([304, '304'])
    for (let i = 0; i < 20; i++) fireEvent.keyDown(edge(), { key: 'ArrowRight' })
    expect(now()).toBe(480)
    for (let i = 0; i < 20; i++) fireEvent.keyDown(edge(), { key: 'ArrowLeft' })
    expect(now()).toBe(220)
    fireEvent.keyDown(edge(), { key: 'Home' })
    expect([now(), kept()]).toEqual([288, ''])
    fireEvent.keyDown(edge(), { key: 'ArrowLeft' })
    fireEvent.doubleClick(edge())
    expect(now()).toBe(288)
  })

  it('keeps the new width only at the end of a drag', () => {
    window_(1440)
    render(<SidebarEdge />)
    edge().setPointerCapture = vi.fn()
    fireEvent.pointerDown(edge(), { button: 0, clientX: 288, pointerId: 1 })
    fireEvent.pointerMove(edge(), { clientX: 388, pointerId: 1 })
    expect([now(), kept()]).toEqual([388, null])
    fireEvent.pointerUp(edge(), { clientX: 400, pointerId: 1 })
    expect([now(), kept()]).toEqual([400, '400'])
  })

  it('leaves room to the page in a smaller window, without forgetting the width', () => {
    window_(1440)
    localStorage.setItem('sessionbay-sidebar-width', '460')
    const { result } = renderHook(useSidebarWidth)
    expect(result.current).toEqual({ custom: 460, width: 460, max: 480 })
    vi.stubGlobal('innerWidth', 1024)
    act(() => void window.dispatchEvent(new Event('resize')))
    expect(result.current).toEqual({ custom: 384, width: 384, max: 384 })
    expect(kept()).toBe('460')
  })
})
