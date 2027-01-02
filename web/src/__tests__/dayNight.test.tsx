import { execFileSync } from 'node:child_process'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { act, render, screen, fireEvent } from '@testing-library/react'
import { ThemeProvider, useTheme } from '@/components/ui/theme-provider'
import { modeByClock, nextSwitch } from '@/lib/dayNight'

const at = (hour: number, minute = 0, date = 15) => new Date(2027, 2, date, hour, minute)
const HOUR = 3_600_000

describe('day and night by the clock', () => {
  it('is day from 7:00 to 19:00', () => {
    const modes = [at(0), at(6, 59), at(7), at(18, 59), at(19), at(23, 59)].map(modeByClock)
    expect(modes).toEqual(['dark', 'dark', 'light', 'light', 'dark', 'dark'])
  })

  it('knows when it next changes, also around midnight', () => {
    expect(nextSwitch(at(23, 59))).toEqual(at(7, 0, 16))
    expect(nextSwitch(at(0))).toEqual(at(7))
    expect(nextSwitch(at(7))).toEqual(at(19))
    expect(nextSwitch(at(19))).toEqual(at(7, 0, 16))
  })

  // A process of its own: the zone of this one is fixed once it runs.
  it('goes by the calendar over a change to summer time', () => {
    const code = `import('./src/lib/dayNight.ts').then(({ nextSwitch }) => {
      const evening = new Date(2027, 2, 27, 19) // the clocks of London go forward that night
      const next = nextSwitch(evening)
      console.log(next.getDate(), next.getHours(), (next - evening) / 3600000)
    })`
    const said = execFileSync(process.execPath, ['-e', code], { env: { TZ: 'Europe/London' }, encoding: 'utf8' })
    expect(said.trim()).toBe('28 7 11')
  })
})

function Probe() {
  const { mode, setTheme, flip } = useTheme()
  return (
    <>
      <output>{mode}</output>
      <button onClick={() => setTheme('auto')}>auto</button>
      <button onClick={flip}>flip</button>
      <div data-chat-box><textarea aria-label="Message" /></div>
    </>
  )
}

describe('the theme "auto"', () => {
  const mode = () => screen.getByRole('status').textContent
  const pass = (ms: number) => act(() => void vi.advanceTimersByTime(ms))
  const start = (time: Date) => {
    vi.setSystemTime(time)
    render(<ThemeProvider storageKey="t"><Probe /></ThemeProvider>)
    fireEvent.click(screen.getByText('auto'))
  }

  beforeEach(() => {
    localStorage.clear()
    vi.useFakeTimers()
  })
  afterEach(() => vi.useRealTimers())

  it('is not the default', () => {
    vi.setSystemTime(at(12))
    render(<ThemeProvider storageKey="t"><Probe /></ThemeProvider>)
    expect(mode()).toBe('dark')
  })

  it('switches at 7:00 and at 19:00', () => {
    start(at(6, 59))
    expect(mode()).toBe('dark')
    pass(2 * 60_000)
    expect(mode()).toBe('light')
    pass(12 * HOUR)
    expect(mode()).toBe('dark')
    expect(document.documentElement.classList.contains('dark')).toBe(true)
  })

  it('catches up when a page that slept shows again', () => {
    start(at(12))
    vi.setSystemTime(at(22))
    act(() => void document.dispatchEvent(new Event('visibilitychange')))
    expect(mode()).toBe('dark')
  })

  it('holds a click of the quick toggle until the next switch only', () => {
    start(at(12))
    fireEvent.click(screen.getByText('flip'))
    expect(mode()).toBe('dark')
    pass(6 * HOUR)
    expect(mode()).toBe('dark')
    pass(HOUR + 60_000)
    expect(mode()).toBe('dark')
    pass(12 * HOUR)
    expect(mode()).toBe('light')
  })

  it('waits while a message is typed, until the box is left', () => {
    start(at(18, 59))
    screen.getByLabelText('Message').focus()
    pass(2 * 60_000)
    expect(mode()).toBe('light')
    act(() => screen.getByLabelText('Message').blur())
    pass(10)
    expect(mode()).toBe('dark')
  })

  it('does not wait more than a few minutes', () => {
    start(at(18, 59))
    screen.getByLabelText('Message').focus()
    pass(5 * 60_000)
    expect(mode()).toBe('dark')
  })
})
