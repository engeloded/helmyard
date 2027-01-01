// The keys of the phone's input: what Ctrl and Alt make of the next key, and their bytes.

import { CTRL_C, CTRL_D, ESC, composeWithLatch, resolveKeyBytes, type TerminalKey } from '../terminalKeys'

/** Two taps within this lock a modifier. */
export const DOUBLE_TAP_MS = 400
/** How long the second tap of the guard has. */
export const CONFIRM_MS = 3000

export const SHIFT_TAB = '\x1b[Z'

export interface Modifier {
  /** What the taps left it at: once is for the next key. */
  arm: 'off' | 'once' | 'locked'
  /** A finger is on it. */
  down: boolean
  /** A key went while it was down, so its release ends the hold and is no tap. */
  used: boolean
  tappedAt: number
}

export const OFF: Modifier = { arm: 'off', down: false, used: false, tappedAt: 0 }

export const isActive = (mod: Modifier) => mod.down || mod.arm !== 'off'

export const press = (mod: Modifier): Modifier => ({ ...mod, down: true, used: false })

export function release(mod: Modifier, now: number): Modifier {
  if (!mod.down) return mod
  if (mod.used) return OFF
  if (mod.arm === 'off') return { ...OFF, arm: 'once', tappedAt: now }
  if (mod.arm === 'once' && now - mod.tappedAt <= DOUBLE_TAP_MS) return { ...OFF, arm: 'locked' }
  return OFF
}

/** The finger left without a tap, as when the browser takes it over. */
export const cancel = (mod: Modifier): Modifier => (mod.used ? OFF : { ...mod, down: false })

/** A key has gone. */
export function consume(mod: Modifier): Modifier {
  if (mod.down) return { ...mod, used: true }
  return mod.arm === 'once' ? OFF : mod
}

export interface Held {
  ctrl: boolean
  alt: boolean
}

/** Arrows, Home, End and the page keys tell their modifiers in the sequence itself. */
const SEQUENCE = /^\x1b(?:\[|O)([A-DHF])$|^\x1b\[([56])~$/ // eslint-disable-line no-control-regex

/** The bytes of a key with the modifiers that are held. A letter or sign comes as it was typed. */
export function withModifiers(bytes: string, { ctrl, alt }: Held): string {
  if (!ctrl && !alt) return bytes
  const sequence = SEQUENCE.exec(bytes)
  if (sequence) {
    const code = 1 + (alt ? 2 : 0) + (ctrl ? 4 : 0)
    return sequence[1] ? `\x1b[1;${code}${sequence[1]}` : `\x1b[${sequence[2]};${code}~`
  }
  // The keyboard's Enter arrives as a line feed, which is Ctrl+J already.
  let out = !ctrl && bytes === '\n' ? '\r' : bytes
  if (ctrl) out = out === ' ' ? '\0' : composeWithLatch('ctrl', out)!
  return alt ? ESC + out : out
}

export const keyBytes = (key: TerminalKey, applicationCursorKeys: boolean, held: Held) =>
  withModifiers(resolveKeyBytes(key, applicationCursorKeys), held)

/** Whether these bytes could make the program quit, so that they take a second tap. */
export const isGuarded = (bytes: string, quitsOn: readonly string[], isIdle: boolean) => isIdle && quitsOn.includes(bytes)

export const QUIT_KEY_NAMES: Record<string, string> = { [CTRL_C]: 'Ctrl+C', [CTRL_D]: 'Ctrl+D' }

/** The one character that `next` has more than `prev`, or null for any other change. */
export function findInsertedChar(prev: string, next: string): string | null {
  if (next.length !== prev.length + 1) return null
  let at = 0
  while (at < prev.length && prev[at] === next[at]) at++
  return prev.slice(at) === next.slice(at + 1) ? next[at] : null
}
