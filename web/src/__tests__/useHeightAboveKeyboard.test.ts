import { act, renderHook, waitFor } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { closeKeyboard, useHeightAboveKeyboard } from '@/lib/useHeightAboveKeyboard'
import { setTyping } from '@/lib/workspace/frames'
import { frameName } from '@/lib/workspace/pane'

class FakeViewport extends EventTarget {
  height = 800
  offsetTop = 0
  scale = 1
}

describe('useHeightAboveKeyboard', () => {
  let viewport: FakeViewport
  const input = (id: string) => document.getElementById(id) as HTMLInputElement
  beforeEach(() => {
    viewport = new FakeViewport()
    vi.stubGlobal('visualViewport', viewport)
    vi.spyOn(document.documentElement, 'clientHeight', 'get').mockReturnValue(800)
    document.body.innerHTML = '<input id="name"><div class="terminal"><input id="command"><input id="other"></div>'
    input('command').focus()
  })
  afterEach(() => {
    vi.unstubAllGlobals()
    vi.restoreAllMocks()
  })
  const change = (next: Partial<FakeViewport>, event = 'resize') =>
    act(() => {
      Object.assign(viewport, next)
      viewport.dispatchEvent(new Event(event))
    })

  it('follows the keyboard as it opens, pans the page and closes', () => {
    const { result } = renderHook(() => useHeightAboveKeyboard('.terminal'))
    expect(result.current).toBeNull()
    change({ height: 450 })
    expect(result.current).toBe(450)
    change({ offsetTop: 100 }, 'scroll')
    expect(result.current).toBe(550)
    change({ height: 800, offsetTop: 0 })
    expect(result.current).toBeNull()
  })

  it('ends above the keyboard that types into a pane', async () => {
    document.body.innerHTML = `<iframe name="${frameName(7)}"></iframe><iframe name="${frameName(8)}"></iframe>`
    const [pane, other] = [...document.querySelectorAll('iframe')]
    const { result } = renderHook(() => useHeightAboveKeyboard('.terminal'))
    act(() => pane.focus())
    change({ height: 450 })
    // The box in it for a search is not covered.
    expect(result.current).toBeNull()
    act(() => setTyping(7, true))
    await waitFor(() => expect(result.current).toBe(450))
    // The user goes on in another pane, which says nothing of a terminal.
    other.focus()
    act(() => setTyping(7, false))
    await waitFor(() => expect(result.current).toBeNull())
  })

  it('takes neither browser bars nor a pinch zoom for a keyboard', () => {
    const { result } = renderHook(() => useHeightAboveKeyboard('.terminal'))
    change({ height: 730 })
    expect(result.current).toBeNull()
    change({ height: 400, scale: 2 })
    expect(result.current).toBeNull()
  })

  it('sees the keyboard through the zoom iOS applies to a small input', () => {
    const { result } = renderHook(() => useHeightAboveKeyboard('.terminal'))
    change({ height: 400, scale: 1.125, offsetTop: 90 })
    expect(result.current).toBe(450)
  })

  it('counts only while the keyboard types into the owner', async () => {
    const { result } = renderHook(() => useHeightAboveKeyboard('.terminal'))
    const focus = async (id: string) => {
      input(id).focus()
      await act(async () => new Promise((resolve) => setTimeout(resolve)))
    }
    const seen: (number | null)[] = []
    change({ height: 450 })
    await focus('other')
    seen.push(result.current)
    await focus('name')
    seen.push(result.current)
    await focus('command')
    seen.push(result.current)
    expect(seen).toEqual([450, null, 450])
  })

  it('stops listening when it unmounts', () => {
    const remove = vi.spyOn(viewport, 'removeEventListener')
    renderHook(() => useHeightAboveKeyboard('.terminal')).unmount()
    expect(remove.mock.calls.map(([type]) => type)).toEqual(['resize', 'scroll'])
  })

  it('is closed for the owner only, and only when it is open', () => {
    closeKeyboard('.terminal')
    expect(document.activeElement).toBe(input('command')) // an attached keyboard goes on typing
    change({ height: 450 })
    closeKeyboard('.chat')
    expect(document.activeElement).toBe(input('command'))
    closeKeyboard('.terminal')
    expect(document.activeElement).toBe(document.body)
  })
})
