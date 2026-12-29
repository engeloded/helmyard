import { describe, expect, it } from 'vitest'
import { listedOf } from '@/hooks/useSessionSource'
import { clockOrDate } from '@/lib/relativeTime'
import { snapshotOf, waitOf } from './homeHarness'

describe('what is known of a server that is away', () => {
  it('leaves out the waits of agents there that the app did not start', () => {
    const snapshot = snapshotOf([], { needs_you: [waitOf({ key: 'kf3x9a~far' }), waitOf({ key: 'near' })].map((wait) => ({ ...wait, ledger_id: undefined })) })
    expect(listedOf(snapshot, new Set(['kf3x9a'])).outside.map(({ wait }) => wait.key)).toEqual(['near'])
    expect(listedOf(snapshot).outside).toHaveLength(2)
  })

  it('says the day it was last seen, unless that is today', () => {
    const now = new Date(2026, 5, 27, 12, 0)
    expect(clockOrDate(new Date(2026, 5, 27, 9, 29).toISOString(), now)).not.toMatch(/Jun|27/)
    expect(clockOrDate(new Date(2026, 5, 25, 9, 29).toISOString(), now)).toMatch(/25/)
  })
})
