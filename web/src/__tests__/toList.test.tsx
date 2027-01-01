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
