import { useEffect, useState, type ReactNode } from 'react'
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

/** A ship's wheel that tells the time, beside the time and date in words and what the page says under
 *  them. On a narrow page the wheel is small and stands beside the time alone. */
export function HomeClock({ children }: { children?: ReactNode }) {
  const now = new Date(useMinute())
  return (
    <div data-overview-clock className="grid min-w-0 grid-cols-[auto_minmax(0,1fr)] items-center gap-x-2.5 gap-y-2 @[40rem]:grid-rows-[auto_auto] @[40rem]:gap-x-5 @[40rem]:gap-y-1">
      <HelmDial hours={now.getHours()} minutes={now.getMinutes()} className="h-11 w-11 @[40rem]:row-span-2 @[40rem]:h-[4.75rem] @[40rem]:w-[4.75rem]" />
      <div className="flex min-w-0 flex-wrap items-baseline gap-x-3">
        <time data-clock dateTime={now.toISOString()} className="font-display text-[clamp(1.375rem,2.6cqw,1.75rem)] leading-none tracking-[-0.01em] tabular-nums">
          {TIME.formatToParts(now).map(({ type, value }) =>
            type === 'dayPeriod' ? (
              <span key={type} className="font-sans text-[0.5em] tracking-normal text-muted-foreground">
                {value}
              </span>
            ) : (
              value
            ),
          )}
        </time>
        <p className="text-sm leading-tight text-muted-foreground">
          {WEEKDAY.format(now)}, {DAY.format(now)}
        </p>
      </div>
      <div className="col-span-2 min-w-0 @[40rem]:col-span-1">{children}</div>
    </div>
  )
}
