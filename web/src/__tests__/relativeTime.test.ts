import { describe, expect, it, vi, afterEach } from 'vitest'
import { formatRelative } from '../lib/relativeTime'

describe('formatRelative', () => {
  afterEach(() => vi.useRealTimers())

  it.each([
    ['2026-01-10T11:59:30Z', '30s ago'],
    ['2026-01-10T11:15:00Z', '45m ago'],
    ['2026-01-08T13:00:00Z', '47h ago'],
    ['2026-01-08T12:00:00Z', '2d ago'],
    ['2026-01-10T12:00:05Z', '0s ago'],
    ['not a time', 'not a time'],
  ])('%s is %s', (iso, want) => {
    vi.useFakeTimers({ now: new Date('2026-01-10T12:00:00Z') })
    expect(formatRelative(iso)).toBe(want)
  })
})
