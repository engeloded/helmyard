import { describe, it, expect, vi, afterEach } from 'vitest'
import { act, render } from '@testing-library/react'
import { Profiler } from 'react'
import { HomeClock } from '../components/home/HomeClock'

const at = (h: number, m: number, s = 0, day = 27) => new Date(2026, 11, day, h, m, s)
const said = (options: Intl.DateTimeFormatOptions, date: Date) => new Intl.DateTimeFormat(undefined, options).format(date)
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
})
