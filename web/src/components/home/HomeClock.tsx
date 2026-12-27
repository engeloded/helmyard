import { useEffect, useState } from 'react'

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

/** The time and the date, at the top of the home page. */
export function HomeClock() {
  const now = new Date(useMinute())
  return (
    <div className="flex flex-wrap items-center gap-x-4 gap-y-1 px-0.5 md:gap-x-5">
      <time data-clock dateTime={now.toISOString()} className="text-[3.5rem] font-light leading-none tracking-[-0.05em] tabular-nums md:text-[5rem]">
        {TIME.format(now)}
      </time>
      <p className="border-l-2 border-primary pl-4 text-base leading-tight md:text-xl">
        <span className="block font-semibold tracking-[-0.015em]">{WEEKDAY.format(now)}</span>{' '}
        <span className="block text-muted-foreground">{DAY.format(now)}</span>
      </p>
    </div>
  )
}
