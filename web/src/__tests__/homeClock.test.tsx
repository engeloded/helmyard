import { describe, it, expect, vi, afterEach } from 'vitest'
import { act, render } from '@testing-library/react'
import { Profiler } from 'react'
import { HomeClock } from '../components/home/HomeClock'

const at = (h: number, m: number, s = 0, day = 27) => new Date(2026, 11, day, h, m, s)
const said = (options: Intl.DateTimeFormatOptions, date: Date) => new Intl.DateTimeFormat(undefined, options).format(date)
const turn = (container: HTMLElement, hand: string) => container.querySelector(`[data-hand="${hand}"]`)?.getAttribute('transform')
const time = (date: Date) => said({ hour: 'numeric', minute: '2-digit' }, date)

afterEach(() => {
  vi.useRealTimers()
})

describe('HomeClock', () => {
  it('says the time and the date as the locale writes them', () => {
    vi.useFakeTimers({ now: at(9, 5) })
    const { container } = render(<HomeClock />)
    expect(container.querySelector('time')).toHaveTextContent(time(at(9, 5)))
    expect(container).toHaveTextContent(said({ weekday: 'long' }, at(9, 5)))
    expect(container).toHaveTextContent(said({ day: 'numeric', month: 'long' }, at(9, 5)))
  })

  it('changes on the minute, and renders only then', () => {
    vi.useFakeTimers({ now: at(23, 59, 30) })
    const rendered = vi.fn()
    const { container, unmount } = render(
      <Profiler id="clock" onRender={rendered}>
        <HomeClock />
      </Profiler>,
    )
    act(() => vi.advanceTimersByTime(29_999))
    expect(rendered).toHaveBeenCalledTimes(1)
    act(() => vi.advanceTimersByTime(1))
    expect(rendered).toHaveBeenCalledTimes(2)
    expect(container.querySelector('time')).toHaveTextContent(time(at(0, 0, 0, 28)))
    expect(container).toHaveTextContent(said({ weekday: 'long' }, at(0, 0, 0, 28)))
    act(() => vi.advanceTimersByTime(60_000))
    expect(rendered).toHaveBeenCalledTimes(3)
    unmount()
    expect(vi.getTimerCount()).toBe(0)
  })

  it('is right at once when the page is looked at again', () => {
    vi.useFakeTimers({ now: at(9, 5) })
    const { container } = render(<HomeClock />)
    vi.setSystemTime(at(11, 30))
    act(() => void document.dispatchEvent(new Event('visibilitychange')))
    expect(container.querySelector('time')).toHaveTextContent(time(at(11, 30)))
  })

  it('turns the hands of the wheel to the time, which only the words tell a screen reader', () => {
    vi.useFakeTimers({ now: at(15, 42) })
    const { container } = render(<HomeClock />)
    expect(container.querySelector('svg')).toHaveAttribute('aria-hidden', 'true')
    expect(turn(container, 'hour')).toBe('rotate(111)')
    expect(turn(container, 'minute')).toBe('rotate(252)')
    act(() => vi.advanceTimersByTime(60_000))
    expect(turn(container, 'hour')).toBe('rotate(111.5)')
    expect(turn(container, 'minute')).toBe('rotate(258)')
  })

  it('points both hands up at midnight', () => {
    vi.useFakeTimers({ now: at(0, 0) })
    const { container } = render(<HomeClock />)
    expect(turn(container, 'hour')).toBe('rotate(0)')
    expect(turn(container, 'minute')).toBe('rotate(0)')
  })
})
