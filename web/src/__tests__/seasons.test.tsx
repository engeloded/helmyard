import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { currentPalette, dismissSeasonNote, seasonNote, setPalette, watchSeasons } from '../lib/palette'
import { seasonPalette } from '../lib/seasons'

const day = (month: number, date = 15, year = 2027) => new Date(year, month - 1, date, 12)

describe('the season', () => {
  it('begins on the first of December, March, June and September', () => {
    const at = (month: number, date: number) => seasonPalette(day(month, date), 'Europe/London')
    expect([at(11, 30), at(12, 1), at(2, 28), at(3, 1), at(5, 31), at(6, 1), at(8, 31), at(9, 1)]).toEqual(['lichen', 'iris', 'iris', 'fern', 'fern', 'lagoon', 'lagoon', 'lichen'])
  })

  it('is the other way round south of the equator', () => {
    for (const zone of ['Australia/Sydney', 'America/Argentina/Salta', 'Africa/Johannesburg', 'Pacific/Auckland']) {
      expect([1, 4, 7, 10].map((month) => seasonPalette(day(month), zone))).toEqual(['lagoon', 'lichen', 'iris', 'fern'])
    }
  })

  it('counts a time zone that it does not know as northern', () => {
    for (const zone of ['Mars/Olympus', 'UTC', '', undefined]) expect(seasonPalette(day(1), zone)).toBe('iris')
  })
})

describe('a theme that follows the seasons', () => {
  beforeEach(() => {
    localStorage.clear()
    vi.useFakeTimers()
  })
  afterEach(() => vi.useRealTimers())

  it('takes the palette of the season, with no note when it is switched on', () => {
    vi.setSystemTime(day(1))
    setPalette('bay')
    setPalette('seasons')
    expect(currentPalette()).toBe('iris')
    expect(seasonNote()).toBeNull()
  })

  it('changes at midnight while the page is open, and says so once', () => {
    vi.setSystemTime(new Date(2027, 1, 28, 23, 59))
    setPalette('seasons')
    const stop = watchSeasons()
    vi.advanceTimersByTime(2 * 60_000)
    expect(currentPalette()).toBe('fern')
    expect(seasonNote()).toBe('fern')
    dismissSeasonNote()
    setPalette('seasons')
    expect(seasonNote()).toBeNull()
    stop()
  })

  it('changes when a page that slept shows again', () => {
    vi.setSystemTime(day(5))
    setPalette('seasons')
    const stop = watchSeasons()
    vi.setSystemTime(day(7))
    document.dispatchEvent(new Event('visibilitychange'))
    expect(currentPalette()).toBe('lagoon')
    stop()
  })

  it('ends with the choice of one palette', () => {
    vi.setSystemTime(day(1))
    setPalette('seasons')
    vi.setSystemTime(day(4))
    setPalette('seasons')
    setPalette('paper')
    expect([currentPalette(), seasonNote()]).toEqual(['paper', null])
  })
})
