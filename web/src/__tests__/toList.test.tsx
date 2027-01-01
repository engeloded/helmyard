import { renderHook } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

const router = vi.hoisted(() => ({
  history: { location: { state: { fromList: true } }, back: vi.fn() },
  navigate: vi.fn(),
  state: { location: { pathname: '/sessions/a' } },
}))
vi.mock('@tanstack/react-router', async (original) => ({ ...(await original<object>()), useRouter: () => router }))

import { useLeaveEnded } from '@/hooks/useToList'
import { giveLayersEntries } from '@/lib/backLayers'
import { takeDesk } from '@/lib/workspace/ask'

beforeEach(() => {
  router.history.back.mockReset()
  router.navigate.mockReset()
})
afterEach(() => giveLayersEntries(true))

describe('leaving a session that ended', () => {
  it('steps back to the list that it was opened from', () => {
    renderHook(() => useLeaveEnded()).result.current('a')
    expect(router.history.back).toHaveBeenCalledOnce()
    expect(router.navigate).not.toHaveBeenCalled()
  })

  it('goes to the list by its address among panes, where a step back can be one of another pane', () => {
    giveLayersEntries(false)
    renderHook(() => useLeaveEnded()).result.current('a')
    expect(router.history.back).not.toHaveBeenCalled()
    expect(router.navigate).toHaveBeenCalledWith({ to: '/sessions', replace: true })
  })
})

describe('a session that was ended in a window with panes', () => {
  const desk = { open: vi.fn(), command: vi.fn(), action: vi.fn(), ended: vi.fn(), isIdle: vi.fn() }
  let leave = () => {}
  beforeEach(() => {
    leave = takeDesk(desk)
  })
  afterEach(() => leave())

  it('is left to the window, whatever page is in view', () => {
    desk.ended.mockReturnValue(true)
    renderHook(() => useLeaveEnded()).result.current('box~a')
    expect(desk.ended).toHaveBeenCalledWith('/sessions/box~a')
    renderHook(() => useLeaveEnded()).result.current('a')
    expect(router.navigate).not.toHaveBeenCalled()
    expect(router.history.back).not.toHaveBeenCalled()
  })

  it('leads to the list where there are no panes, and only from its own page', () => {
    desk.ended.mockReturnValue(false)
    renderHook(() => useLeaveEnded()).result.current('b')
    expect(router.history.back).not.toHaveBeenCalled()
    renderHook(() => useLeaveEnded()).result.current('a')
    expect(router.history.back).toHaveBeenCalledOnce()
  })
})
