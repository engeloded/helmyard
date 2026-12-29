import { describe, expect, it } from 'vitest'
import { pausedText, pauseLabel, pauseText } from '../lib/pause'

const now = new Date(2026, 5, 24, 12, 0)
const limit = (until?: Date) => ({ window: 'five_hour' as const, since: now.toISOString(), until: until?.toISOString() })
const time = (at: Date) => at.toLocaleTimeString(undefined, { hour: '2-digit', minute: '2-digit' })

describe('a pause', () => {
  it('says until when, with the day when it is not today', () => {
    const today = new Date(2026, 5, 24, 15, 30)
    const tomorrow = new Date(2026, 5, 25, 9, 0)
    const far = new Date(2026, 6, 2, 9, 0)
    expect(pauseLabel(limit(today), now)).toBe(`paused until ${time(today)}`)
    expect(pauseLabel(limit(tomorrow), now)).toContain(tomorrow.toLocaleDateString(undefined, { weekday: 'short' }))
    expect(pauseLabel(limit(tomorrow), now)).not.toContain('25')
    expect(pauseLabel(limit(far), now)).toContain(far.toLocaleDateString(undefined, { month: 'short' }))
  })
  it('says of a rate limit only that it stopped the agent', () => {
    const rate = { rate: true, since: now.toISOString() }
    expect(pauseLabel(rate, now)).toBe('stopped by a rate limit')
    expect(pauseText(rate, now)).toBe('Stopped by a rate limit.')
    expect(pausedText(rate, now)).toBe('Stopped by a rate limit. Tell it to go on.')
  })
  it('says when the reset is not known, or has passed', () => {
    expect(pauseLabel(limit(), now)).toBe('paused by a usage limit')
    expect(pauseText(limit(), now)).toBe('Paused by its 5-hour usage limit.')
    const past = limit(new Date(2026, 5, 24, 11, 0))
    expect(pauseLabel(past, now)).toBe('usage limit has reset')
    expect(pauseText(past, now)).toBe('Stopped by its 5-hour usage limit, which has reset. Tell it to go on.')
  })
})
