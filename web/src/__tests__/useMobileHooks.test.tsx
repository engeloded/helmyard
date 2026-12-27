import { describe, it, expect, vi, afterEach } from 'vitest'
import { renderHook, act } from '@testing-library/react'
import { useIsMobile } from '../lib/useIsMobile'
import { useCoarsePointer } from '../lib/useCoarsePointer'

// Canonical mobile/pointer predicates. The shell's responsive JS branches and
// the terminal adapted mode compose on these, so the contract is:
// (1) false when matchMedia is unavailable (desktop stays the default),
// (2) reflects the live matchMedia result, and (3) re-evaluates on a change
// event. useCoarsePointer must be `useIsMobile() || coarse` (composed on the
// single size predicate, not a second size check).

interface ControllableMql {
  matches: boolean
  media: string
  addEventListener: (type: 'change', cb: (e: MediaQueryListEvent) => void) => void
  removeEventListener: (type: 'change', cb: (e: MediaQueryListEvent) => void) => void
}

function installMatchMedia(initial: Record<string, boolean>) {
  const listeners = new Map<string, Set<(e: MediaQueryListEvent) => void>>()
  const state = new Map(Object.entries(initial))
  const matchMediaMock = vi.fn((query: string) => {
    const matches = state.get(query) ?? false
    const mql: ControllableMql = {
      matches,
      media: query,
      addEventListener: (_type, cb) => {
        let set = listeners.get(query)
        if (!set) {
          set = new Set()
          listeners.set(query, set)
        }
        set.add(cb)
      },
      removeEventListener: (_type, cb) => {
        listeners.get(query)?.delete(cb)
      },
    }
    return mql as unknown as MediaQueryList
  })
  vi.stubGlobal('matchMedia', matchMediaMock)
  return {
    setMatches(query: string, matches: boolean) {
      state.set(query, matches)
      act(() => {
        listeners.get(query)?.forEach((cb) => cb({ matches, media: query } as MediaQueryListEvent))
      })
    },
  }
}

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('useIsMobile', () => {
  it('returns false (desktop default) when matchMedia is unavailable', () => {
    // matchMedia not stubbed → undefined. The desktop layout must stay default.
    const { result } = renderHook(() => useIsMobile())
    expect(result.current).toBe(false)
  })

  it('reflects the live (max-width: 767px) match and re-evaluates on change', () => {
    const ctrl = installMatchMedia({ '(max-width: 767px)': true })
    const { result } = renderHook(() => useIsMobile())
    expect(result.current).toBe(true)
    ctrl.setMatches('(max-width: 767px)', false)
    expect(result.current).toBe(false)
    ctrl.setMatches('(max-width: 767px)', true)
    expect(result.current).toBe(true)
  })
})

describe('useCoarsePointer', () => {
  it('is true when the viewport is mobile even with a fine pointer', () => {
    installMatchMedia({ '(max-width: 767px)': true, '(pointer: coarse)': false })
    const { result } = renderHook(() => useCoarsePointer())
    expect(result.current).toBe(true)
  })

  it('is true when the pointer is coarse at any width', () => {
    installMatchMedia({ '(max-width: 767px)': false, '(pointer: coarse)': true })
    const { result } = renderHook(() => useCoarsePointer())
    expect(result.current).toBe(true)
  })

  it('is false on a desktop-width fine-pointer viewport', () => {
    installMatchMedia({ '(max-width: 767px)': false, '(pointer: coarse)': false })
    const { result } = renderHook(() => useCoarsePointer())
    expect(result.current).toBe(false)
  })

  it('re-evaluates when the coarse-pointer query flips', () => {
    const ctrl = installMatchMedia({ '(max-width: 767px)': false, '(pointer: coarse)': false })
    const { result } = renderHook(() => useCoarsePointer())
    expect(result.current).toBe(false)
    ctrl.setMatches('(pointer: coarse)', true)
    expect(result.current).toBe(true)
  })
})
