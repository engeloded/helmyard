// The state behind the phone's keys: Ctrl and Alt, and the guard against quitting by one tap.

import { useCallback, useRef, useState } from 'react'
import { HARNESS_KEYS } from '@/lib/harnessKeys'
import type { SessionHarness } from '@/api/types'
import { CONFIRM_MS, OFF, QUIT_KEY_NAMES, cancel, consume, isActive, isGuarded, press, release, withModifiers, type Held, type Modifier } from './phoneKeys'

export type ModifierName = 'ctrl' | 'alt'

/** What the page knows of the program in the terminal. */
export interface TerminalAgent {
  harness: SessionHarness
  /** It works now. Escape stops it. */
  working: boolean
  /** It is known to wait at its prompt. Not known counts as not. */
  idle: boolean
}

interface Options {
  agent: TerminalAgent
  send: (bytes: string) => void
  notify: (text: string) => void
}

const NONE = { ctrl: OFF, alt: OFF }

export function usePhoneKeys({ agent, send, notify }: Options) {
  const [mods, setMods] = useState<Record<ModifierName, Modifier>>(NONE)
  // Events follow each other faster than a render.
  const ref = useRef(mods)
  const confirming = useRef<{ bytes: string; until: number } | null>(null)

  const change = (next: Record<ModifierName, Modifier>) => {
    ref.current = next
    setMods(next)
  }
  const on = (name: ModifierName, act: (mod: Modifier) => Modifier) => change({ ...ref.current, [name]: act(ref.current[name]) })

  const held = (): Held => ({ ctrl: isActive(ref.current.ctrl), alt: isActive(ref.current.alt) })
  const used = () => change({ ctrl: consume(ref.current.ctrl), alt: consume(ref.current.alt) })

  /** Sends a key that is complete. The guard may ask for it again. */
  const emit = (bytes: string) => {
    if (isGuarded(bytes, HARNESS_KEYS[agent.harness].quitsOn, agent.idle)) {
      const asked = confirming.current
      if (asked?.bytes !== bytes || Date.now() > asked.until) {
        confirming.current = { bytes, until: Date.now() + CONFIRM_MS }
        notify(`Tap ${QUIT_KEY_NAMES[bytes]} again to send it. With an empty prompt it quits Codex.`)
        return
      }
    }
    confirming.current = null
    send(bytes)
  }

  /** A key of the row or of the phone's keyboard, with what is held. */
  const key = (bytes: string, extra: Partial<Held> = {}) => {
    const modifiers = held()
    used()
    emit(withModifiers(bytes, { ...modifiers, ...extra }))
  }

  return {
    mods,
    isCtrl: isActive(mods.ctrl),
    isAlt: isActive(mods.alt),
    /** Whether the next key typed is to be taken as a key and not as text. */
    isHeld: () => held().ctrl || held().alt,
    press: (name: ModifierName) => on(name, press),
    release: (name: ModifierName) => on(name, (mod) => release(mod, Date.now())),
    cancel: (name: ModifierName) => on(name, cancel),
    key,
    clear: useCallback(() => {
      ref.current = NONE
      setMods(NONE)
    }, []),
  }
}

export type PhoneKeys = ReturnType<typeof usePhoneKeys>
