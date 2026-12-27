import { afterEach, describe, expect, it, vi } from 'vitest'
import { act, cleanup, fireEvent, render, screen } from '@testing-library/react'
import { Tip } from '@/components/ui/tip'

const show = () =>
  render(
    <Tip label="Search">
      <button type="button" aria-label="Search or start anything" />
    </Tip>,
  )
const button = () => screen.getByRole('button', { name: 'Search or start anything' })

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
  vi.useRealTimers()
})

describe('Tip', () => {
  it('shows its words to a pointer that rests on the control', () => {
    vi.useFakeTimers()
    show()
    expect(screen.queryByRole('tooltip')).toBeNull()
    fireEvent.pointerMove(button(), { pointerType: 'mouse' })
    act(() => void vi.advanceTimersByTime(500))
    expect(screen.getByRole('tooltip')).toHaveTextContent('Search')
    // The control keeps its own name.
    expect(button()).toBeInTheDocument()
  })

  it('shows them on the focus of the keyboard', () => {
    show()
    const real = button().matches.bind(button())
    button().matches = ((selector: string) => selector === ':focus-visible' || real(selector)) as HTMLElement['matches']
    act(() => button().focus())
    expect(screen.getByRole('tooltip')).toHaveTextContent('Search')
  })

  it('shows none for a focus that is not from the keyboard', () => {
    show()
    const real = button().matches.bind(button())
    button().matches = ((selector: string) => selector !== ':focus-visible' && real(selector)) as HTMLElement['matches']
    act(() => button().focus())
    expect(screen.queryByRole('tooltip')).toBeNull()
  })

  it('shows none on a touch screen', () => {
    vi.stubGlobal('matchMedia', (query: string) => ({ matches: query === '(hover: none)', media: query, addEventListener: vi.fn(), removeEventListener: vi.fn() }))
    show()
    const real = button().matches.bind(button())
    button().matches = ((selector: string) => selector === ':focus-visible' || real(selector)) as HTMLElement['matches']
    act(() => button().focus())
    expect(screen.queryByRole('tooltip')).toBeNull()
  })
})
