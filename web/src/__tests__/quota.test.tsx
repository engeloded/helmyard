import { render, screen } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import { QuotaUsed } from '../components/QuotaUsed'
import { quotaParts } from '../lib/quota'
import { isSnapshot } from '../lib/remoteShape'
import { snapshotWords } from '../lib/newWords'
import { make, snapshotOf } from './homeWorld'

const now = new Date('2026-06-28T12:00:00Z')
const later = '2999-01-01T00:00:00Z'
const five = { window: 'five_hour' as const, used_percent: 42.6, until: later }
const week = { window: 'weekly' as const, used_percent: 99.7, until: later }

describe('quota', () => {
  it('names each window and never rounds up to all of it', () => {
    expect(quotaParts([five, week], now)).toEqual(['5h 42%', 'week 99%'])
    expect(quotaParts([{ used_percent: 3 }], now)).toEqual(['quota 3%'])
  })

  it('leaves out a window that has started anew since', () => {
    expect(quotaParts([{ ...five, until: '2026-06-28T11:00:00Z' }, week], now)).toEqual(['week 99%'])
    expect(quotaParts(undefined, now)).toEqual([])
  })

  it('shows all windows, or only the fullest where there is little room', () => {
    const { rerender, container } = render(<QuotaUsed quota={[five, week]} />)
    expect(screen.getByText(/5h 42% · week 99%/).textContent).toBe('Codex used: 5h 42% · week 99%')
    rerender(<QuotaUsed quota={[five, week]} short />)
    expect(container.textContent).toBe('Codex used: week 99%')
    rerender(<QuotaUsed />)
    expect(container.textContent).toBe('')
  })

  it('is accepted from another server, also with a window that is new here', () => {
    const of = (window: string) => snapshotOf([{ ...make({ id: 'a' }), quota: [{ window: window as 'weekly', used_percent: 1 }] }])
    expect(isSnapshot(of('weekly'))).toBe(true)
    expect(isSnapshot(of('monthly'))).toBe(false)
    expect(snapshotWords(of('monthly')).snapshot.sessions[0].quota).toEqual([{ window: undefined, used_percent: 1 }])
  })
})
