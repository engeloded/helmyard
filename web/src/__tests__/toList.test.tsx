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

describe('a session that was killed in a split window', () => {
  const desk = { open: vi.fn(), command: vi.fn(), action: vi.fn(), isIdle: vi.fn() }
  let leave = () => {}
  beforeEach(() => {
    Object.values(desk).forEach((call) => call.mockReset())
    leave = takeDesk(desk)
  })
  afterEach(() => leave())

  it('takes its pane with it, and the address is left alone', () => {
    desk.isIdle.mockReturnValue(false)
    renderHook(() => useLeaveEnded()).result.current('a')
    expect(desk.isIdle).toHaveBeenCalledWith('close ended')
    expect(desk.command).toHaveBeenCalledWith('close ended')
    expect(router.navigate).not.toHaveBeenCalled()
    expect(router.history.back).not.toHaveBeenCalled()
  })

  it('leads to the list where there is no pane to close', () => {
    desk.isIdle.mockReturnValue(true)
    renderHook(() => useLeaveEnded()).result.current('a')
    expect(desk.command).not.toHaveBeenCalled()
    expect(router.history.back).toHaveBeenCalledOnce()
  })

  // From the menu of a row, the page in view is the list, or another session.
  it('closes no pane that shows something else', () => {
    desk.isIdle.mockReturnValue(false)
    for (const pathname of ['/', '/sessions/b']) {
      router.state.location.pathname = pathname
      renderHook(() => useLeaveEnded()).result.current('a')
    }
    router.state.location.pathname = '/sessions/a'
    expect(desk.command).not.toHaveBeenCalled()
    expect(router.navigate).not.toHaveBeenCalled()
  })
})
