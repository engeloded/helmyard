import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { renderHook, act } from '@testing-library/react'
import { useToast } from '@/hooks/useToast'

describe('useToast', () => {
  beforeEach(() => {
    vi.useFakeTimers()
  })
  afterEach(() => {
    vi.useRealTimers()
  })

  it('auto-dismisses a normal toast after 5s (default, unchanged behavior)', () => {
    const { result } = renderHook(() => useToast())
    act(() => {
      result.current.toast({ title: 'hi' })
    })
    expect(result.current.toasts).toHaveLength(1)
    act(() => {
      vi.advanceTimersByTime(5000)
    })
    expect(result.current.toasts).toHaveLength(0)
  })

  it('a sticky toast is NOT auto-dismissed (the PWA update prompt relies on this)', () => {
    const { result } = renderHook(() => useToast())
    act(() => {
      result.current.toast({ title: 'Update available', sticky: true })
    })
    expect(result.current.toasts).toHaveLength(1)
    act(() => {
      vi.advanceTimersByTime(60_000)
    })
    expect(result.current.toasts).toHaveLength(1)
  })

  it('keeps an error until the user dismisses it', () => {
    const { result } = renderHook(() => useToast())
    act(() => {
      result.current.toast({ title: 'Resume failed', variant: 'destructive' })
    })
    act(() => {
      vi.advanceTimersByTime(60_000)
    })
    expect(result.current.toasts).toHaveLength(1)
  })

  it('a sticky toast is still removable via dismiss()', () => {
    const { result } = renderHook(() => useToast())
    act(() => {
      result.current.toast({ title: 'Update available', sticky: true })
    })
    const id = result.current.toasts[0].id
    act(() => {
      result.current.dismiss(id)
    })
    expect(result.current.toasts).toHaveLength(0)
  })

  it('carries an optional action through to the toast entry', () => {
    const { result } = renderHook(() => useToast())
    const onClick = vi.fn()
    act(() => {
      result.current.toast({ title: 'Update available', sticky: true, action: { label: 'Reload', onClick } })
    })
    expect(result.current.toasts[0].action).toEqual({ label: 'Reload', onClick })
  })
})

describe('useToast with a key', () => {
  it('has one toast for one key, however often it is said', () => {
    const { result } = renderHook(() => useToast())
    act(() => result.current.toast({ key: 'sw-update', title: 'Update available', sticky: true }))
    act(() => result.current.toast({ key: 'sw-update', title: 'Update available', sticky: true }))
    expect(result.current.toasts).toHaveLength(1)
  })
})
