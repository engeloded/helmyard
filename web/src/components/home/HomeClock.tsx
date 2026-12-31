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
    <div data-overview-clock className="flex min-w-0 items-center gap-2.5 @[40rem]:gap-4">
      <HelmDial hours={now.getHours()} minutes={now.getMinutes()} className="h-12 w-12 shrink-0 @[40rem]:h-[5.25rem] @[40rem]:w-[5.25rem]" />
      <div className="min-w-0">
        <time data-clock dateTime={now.toISOString()} className="block text-[2.125rem] font-light leading-none tracking-[-0.06em] tabular-nums @[40rem]:text-[clamp(2.5rem,5.4cqw,3.875rem)]">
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
        <p className="mt-1 text-xs leading-tight text-muted-foreground @[40rem]:mt-2 @[40rem]:text-[13px]">
          {WEEKDAY.format(now)}, {DAY.format(now)}
        </p>
      </div>
    </div>
  )
}
