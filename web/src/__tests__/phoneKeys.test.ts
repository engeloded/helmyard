import { describe, expect, it } from 'vitest'
import { HARNESS_KEYS } from '@/lib/harnessKeys'
import { terminalAgent } from '@/lib/sessionState'
import { DOUBLE_TAP_MS, OFF, cancel, consume, findInsertedChar, isActive, isGuarded, press, release, withModifiers, type Modifier } from '@/components/advanced/own/phoneKeys'
import { SPECIAL_KEYS, resolveKeyBytes } from '@/components/advanced/terminalKeys'
import type { Session } from '@/api/types'

const tap = (mod: Modifier, at: number) => release(press(mod), at)
const none = { ctrl: false, alt: false }
const ctrl = { ctrl: true, alt: false }
const alt = { ctrl: false, alt: true }
const key = (id: string) => SPECIAL_KEYS.find((each) => each.id === id)!

describe('Ctrl and Alt', () => {
  it('one tap arms the next key only', () => {
    const armed = tap(OFF, 0)
    expect(armed.arm).toBe('once')
    expect(consume(armed)).toEqual(OFF)
  })

  it('a second quick tap locks, and the next one lets go', () => {
    const locked = tap(tap(OFF, 0), DOUBLE_TAP_MS)
    expect(locked.arm).toBe('locked')
    expect(consume(consume(locked)).arm).toBe('locked')
    expect(isActive(tap(locked, 5000))).toBe(false)
  })

  it('a second slow tap lets go', () => {
    expect(isActive(tap(tap(OFF, 0), DOUBLE_TAP_MS + 1))).toBe(false)
  })

  it('held while keys are pressed, it counts for all of them and ends on release', () => {
    let mod = press(OFF)
    for (let i = 0; i < 3; i++) {
      expect(isActive(mod)).toBe(true)
      mod = consume(mod)
    }
    expect(isActive(release(mod, 100))).toBe(false)
  })

  it('a finger that is taken away leaves no tap behind', () => {
    expect(isActive(cancel(press(OFF)))).toBe(false)
    expect(cancel(press(tap(OFF, 0))).arm).toBe('once')
  })
})

describe('the bytes of a key', () => {
  it('follows the cursor key mode', () => {
    expect(withModifiers(resolveKeyBytes(key('arrow-up'), true), none)).toBe('\x1bOA')
    expect(withModifiers(resolveKeyBytes(key('arrow-up'), false), none)).toBe('\x1b[A')
    expect(withModifiers(resolveKeyBytes(key('page-down'), false), none)).toBe('\x1b[6~')
  })

  it('tells modifiers of an arrow and a page key in the sequence', () => {
    expect(withModifiers(resolveKeyBytes(key('arrow-left'), true), ctrl)).toBe('\x1b[1;5D')
    expect(withModifiers(resolveKeyBytes(key('end'), false), alt)).toBe('\x1b[1;3F')
    expect(withModifiers(resolveKeyBytes(key('page-up'), false), { ctrl: true, alt: true })).toBe('\x1b[5;7~')
  })

  it('makes control bytes of letters, and an escape prefix with Alt', () => {
    expect(withModifiers('c', ctrl)).toBe('\x03')
    expect(withModifiers('C', ctrl)).toBe('\x03')
    expect(withModifiers(' ', ctrl)).toBe('\0')
    expect(withModifiers('b', alt)).toBe('\x1bb')
    expect(withModifiers('b', { ctrl: true, alt: true })).toBe('\x1b\x02')
  })

  it('makes a new line of the keyboard’s Enter', () => {
    expect(withModifiers('\n', ctrl)).toBe('\n')
    expect(withModifiers('\n', alt)).toBe('\x1b\r')
    expect(withModifiers('\r', ctrl)).toBe('\n')
  })

  it('finds the one typed character anywhere, and nothing else', () => {
    expect(findInsertedChar('ab', 'acb')).toBe('c')
    expect(findInsertedChar('', 'c')).toBe('c')
    expect(findInsertedChar('ab', 'abcd')).toBeNull()
    expect(findInsertedChar('ab', 'a')).toBeNull()
    expect(findInsertedChar('ab', 'xyz')).toBeNull()
  })
})

describe('the guard', () => {
  it('is for Codex’s quit keys while it is known to be idle', () => {
    expect(isGuarded('\x03', HARNESS_KEYS.codex.quitsOn, true)).toBe(true)
    expect(isGuarded('\x04', HARNESS_KEYS.codex.quitsOn, true)).toBe(true)
    expect(isGuarded('\x03', HARNESS_KEYS.codex.quitsOn, false)).toBe(false)
    expect(isGuarded('\x1b', HARNESS_KEYS.codex.quitsOn, true)).toBe(false)
    expect(isGuarded('\x03', HARNESS_KEYS.claude.quitsOn, true)).toBe(false)
    expect(isGuarded('\x03', HARNESS_KEYS.shell.quitsOn, true)).toBe(false)
  })

  it('takes a session for idle only when something says so', () => {
    const session = { harness: 'codex', agent_exited: false } as Session
    expect(terminalAgent(session, 'idle').idle).toBe(true)
    expect(terminalAgent(session, 'finished').idle).toBe(true)
    expect(terminalAgent(session, undefined)).toEqual({ harness: 'codex', working: false, idle: false })
    expect(terminalAgent(session, 'needs_you').idle).toBe(false)
    expect(terminalAgent(session, 'working')).toEqual({ harness: 'codex', working: true, idle: false })
    // Work that was left running is no turn: Ctrl+C is guarded, and there is nothing to stop.
    expect(terminalAgent(session, 'working', undefined, false, false, true)).toEqual({ harness: 'codex', working: false, idle: true })
    expect(terminalAgent(session, 'idle', undefined, true).idle).toBe(false)
    expect(terminalAgent(session, 'idle', { asks: 'dialog' } as never).idle).toBe(false)
    expect(terminalAgent({ ...session, agent_exited: true }, 'idle').harness).toBe('shell')
    // A standing held from before tells nothing of now: every key passes. Stop stays where it was.
    expect(terminalAgent(session, 'idle', undefined, false, true).idle).toBe(false)
    expect(terminalAgent(session, 'working', undefined, false, true).working).toBe(true)
  })
})
