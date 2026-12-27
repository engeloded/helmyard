import { describe, it, expect } from 'vitest'
import { sessionLabel } from '../lib/sessionName'

// sessionLabel is the UI-only TS mirror of the daemon's
// store.Session.DisplayLabel(). The shared `label || name` core
// MUST match the Go precedence exactly (pinned below); the trailing `|| id`
// tier is a UI-only addition DisplayLabel does not have.

describe('sessionLabel — label||name core (parity with Go DisplayLabel)', () => {
  it('label wins when set, mirroring DisplayLabel({Label:"X", Name:"Y"}) === "X"', () => {
    expect(sessionLabel({ label: 'X', name: 'Y' })).toBe('X')
  })

  it('falls back to name when label is empty, mirroring DisplayLabel({Label:"", Name:"Y"}) === "Y"', () => {
    expect(sessionLabel({ label: '', name: 'Y' })).toBe('Y')
  })

  it('falls back to name when label is absent (undefined), same as empty', () => {
    expect(sessionLabel({ name: 'Y' })).toBe('Y')
  })

  it('yields "" when both label and name are empty/absent and no id is given, mirroring DisplayLabel({Label:"",Name:""}) === ""', () => {
    expect(sessionLabel({ label: '', name: '' })).toBe('')
    expect(sessionLabel({})).toBe('')
  })
})

describe('sessionLabel — UI-only id tail', () => {
  it('falls back to id when label AND name are both empty/absent (DisplayLabel has no such fallback)', () => {
    expect(sessionLabel({ label: '', name: '', id: 'abc-123' })).toBe('abc-123')
    expect(sessionLabel({ id: 'abc-123' })).toBe('abc-123')
  })

  it('label still wins over id when both are set', () => {
    expect(sessionLabel({ label: 'X', id: 'abc-123' })).toBe('X')
  })

  it('name still wins over id when label is unset', () => {
    expect(sessionLabel({ name: 'Y', id: 'abc-123' })).toBe('Y')
  })

  it('yields "" when label, name, and id are all empty/absent (DerivedSessionView shape with no ledger_id)', () => {
    expect(sessionLabel({})).toBe('')
  })
})
