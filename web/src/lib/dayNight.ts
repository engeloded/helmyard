// Day and night by the clock of the browser: day from 7:00 to 19:00.
const DAY_FROM = 7
const NIGHT_FROM = 19

export type Mode = 'dark' | 'light'

export const modeByClock = (now: Date): Mode => (now.getHours() >= DAY_FROM && now.getHours() < NIGHT_FROM ? 'light' : 'dark')

/** When the clock next says another mode. By the calendar, so that a change to or from summer time counts. */
export function nextSwitch(now: Date): Date {
  const at = (days: number, hour: number) => new Date(now.getFullYear(), now.getMonth(), now.getDate() + days, hour)
  return [at(0, DAY_FROM), at(0, NIGHT_FROM), at(1, DAY_FROM)].find((time) => time > now)!
}
