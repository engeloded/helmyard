import { describe, it, expect } from 'vitest'
import { parseHistorySearch } from '../lib/historySearch'
import { movedToHistory, SEARCH_MAX_LENGTH } from '../lib/sessionsSearch'
import { splitMatches } from '../lib/marks'
import { byDay, dayName } from '../lib/days'
import { opensPalette } from '../lib/shortcut'
import { paletteSections, type PaletteItem } from '../lib/paletteItems'

describe('the address of the history', () => {
  it('keeps what is valid and drops the rest', () => {
    expect(parseHistorySearch({ q: ' x ', page: 3, show: 'ended', agent: 'codex', folder: '/w' })).toEqual({ q: 'x', page: 3, show: 'ended', agent: 'codex', folder: '/w' })
    expect(parseHistorySearch({ q: 12, page: '1', show: 'all', folder: 'w' })).toEqual({ q: '12' })
    expect(parseHistorySearch({ q: {}, page: 1.5, agent: null })).toEqual({})
    expect(parseHistorySearch({ q: 'a'.repeat(500) }).q).toHaveLength(SEARCH_MAX_LENGTH)
  })

  it('takes over the addresses that the home page had', () => {
    expect(movedToHistory({ q: 'x', tab: 'live' })).toEqual({ q: 'x' })
    expect(movedToHistory({ tab: 'ended' })).toEqual({ show: 'ended' })
    expect(movedToHistory({ tab: 'recovery' })).toBeUndefined()
    expect(movedToHistory({})).toBeUndefined()
  })
})

describe('splitMatches', () => {
  it('finds the search as it stands, whatever is in it', () => {
    expect(splitMatches('Fix a.b in A.B', 'a.b')).toEqual(['Fix ', 'a.b', ' in ', 'A.B', ''])
    expect(splitMatches('axb', 'a.b')).toEqual(['axb'])
    expect(splitMatches('a b', ' ')).toEqual(['a b'])
  })
})

describe('the days', () => {
  const now = new Date(2026, 5, 27, 9)
  const at = (day: number, hour = 23) => new Date(2026, 5, day, hour).toISOString()

  it('are named as people do', () => {
    expect([at(27, 1), at(26), at(25)].map((iso) => dayName(iso, now))).toEqual(['Today', 'Yesterday', new Date(2026, 5, 25).toLocaleDateString(undefined, { weekday: 'long' })])
    expect(dayName(new Date(2025, 5, 1).toISOString(), now)).toContain('2025')
    expect(dayName('?', now)).toBe('?')
  })

  it('hold their items in order', () => {
    const days = byDay(['2020-01-02T12:00:00', '2020-01-02T11:00:00', '2020-01-01T12:00:00'], (iso) => iso)
    expect(days.map((d) => d.items.length)).toEqual([2, 1])
  })
})

describe('opensPalette', () => {
  const key = (more: object) => ({ key: 'k', ctrlKey: false, metaKey: false, altKey: false, shiftKey: false, ...more })
  it('leaves the Ctrl+K of a shell and of a Mac alone', () => {
    expect(opensPalette(key({ ctrlKey: true }), false, false)).toBe(true)
    expect(opensPalette(key({ ctrlKey: true }), true, false)).toBe(false)
    expect(opensPalette(key({ ctrlKey: true, shiftKey: true, key: 'K' }), true, false)).toBe(true)
    expect(opensPalette(key({ metaKey: true }), true, true)).toBe(true)
    expect(opensPalette(key({ ctrlKey: true }), false, true)).toBe(false)
    expect(opensPalette(key({}), false, false)).toBe(false)
  })
})

describe('paletteSections', () => {
  const item = (section: string, label: string, more: Partial<PaletteItem> = {}): PaletteItem => ({ id: label, section, label, icon: (() => null) as never, run: () => {}, ...more })
  const items = [item('Live', 'fix the alerts', { words: 'PROJ-7' }), item('Live', 'alerts'), item('Settings', 'Alerts', { hidden: true }), item('Ended', 'old', { found: true }), item('Go to', 'Tasks')]
  const found = (query: string) => paletteSections(items, query).map((s) => `${s.title}: ${s.items.map((i) => i.label).join(', ')}`)

  it('hides what only a search brings', () => {
    expect(found('')).toEqual(['Live: fix the alerts, alerts', 'Ended: old', 'Go to: Tasks'])
  })
  it('puts the best first, and keeps what the daemon found', () => {
    expect(found('ale')).toEqual(['Live: alerts, fix the alerts', 'Settings: Alerts', 'Ended: old'])
    expect(found('fix proj')).toEqual(['Live: fix the alerts', 'Ended: old'])
  })
})
