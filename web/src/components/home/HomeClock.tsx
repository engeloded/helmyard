import { useEffect, useState } from 'react'
import { HelmDial } from './HelmDial'

const MINUTE_MS = 60_000
const minuteNow = () => Math.floor(Date.now() / MINUTE_MS) * MINUTE_MS

/** The browser's own locale says how each is written. */
const TIME = new Intl.DateTimeFormat(undefined, { hour: 'numeric', minute: '2-digit' })
const WEEKDAY = new Intl.DateTimeFormat(undefined, { weekday: 'long' })
const DAY = new Intl.DateTimeFormat(undefined, { day: 'numeric', month: 'long' })

/** The minute it is, which changes as the next one begins. */
function useMinute() {
  const [minute, setMinute] = useState(minuteNow)
  useEffect(() => {
    let timer: ReturnType<typeof setTimeout>
    // Also when the page shows again: timers stand still while a device sleeps.
    const tick = () => {
      clearTimeout(timer)
      setMinute(minuteNow())
      timer = setTimeout(tick, MINUTE_MS - (Date.now() % MINUTE_MS))
    }
    tick()
    document.addEventListener('visibilitychange', tick)
    return () => {
      clearTimeout(timer)
      document.removeEventListener('visibilitychange', tick)
    }
  }, [])
  return minute
}

/** The time and the date beside a ship's wheel that shows it too, at the top of the home page. */
export function HomeClock() {
  const now = new Date(useMinute())
  return (
    <div className="flex items-center gap-4 px-0.5 md:gap-6">
      <HelmDial hours={now.getHours()} minutes={now.getMinutes()} className="h-24 w-24 shrink-0 md:h-32 md:w-32" />
      <div className="min-w-0">
        <time data-clock dateTime={now.toISOString()} className="-ml-0.5 block text-5xl font-light leading-none tracking-[-0.04em] tabular-nums md:text-7xl">
          {TIME.formatToParts(now).map(({ type, value }) =>
            type === 'dayPeriod' ? (
              <span key={type} className="text-[0.42em] font-normal tracking-normal text-muted-foreground">
                {value}
              </span>
            ) : (
              value
            ),
          )}
        </time>
        <p className="mt-2 text-base leading-tight md:mt-2.5 md:text-xl">
          <span className="font-semibold tracking-[-0.015em]">{WEEKDAY.format(now)}</span>{' '}
          <span className="text-muted-foreground">{DAY.format(now)}</span>
        </p>
      </div>
    </div>
  )
}
