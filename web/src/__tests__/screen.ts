import { act } from '@testing-library/react'
import { vi } from 'vitest'

/** A window of a given width, with a mouse or a finger, for what asks matchMedia. */
export function stubScreen(width: number, touch = false) {
  const screen = { width, touch }
  const listeners = new Map<(event: { matches: boolean }) => void, string>()
  const matches = (query: string) => {
    const min = /min-width: (\d+)px/.exec(query)
    const max = /max-width: (\d+)px/.exec(query)
    if (min) return screen.width >= Number(min[1])
    if (max) return screen.width <= Number(max[1])
    return (query === '(pointer: coarse)' || query === '(hover: none)') && screen.touch
  }
  vi.stubGlobal('matchMedia', (query: string) => ({
    get matches() { return matches(query) }, media: query,
    addEventListener: (_: string, told: () => void) => listeners.set(told, query), removeEventListener: (_: string, told: () => void) => listeners.delete(told),
  }))
  return { resize: (to: number) => act(() => { screen.width = to; listeners.forEach((query, told) => told({ matches: matches(query) })) }) }
}
